#!/usr/bin/env python3
"""Process-group supervisor for WSL2 black-box engine invocations.

Spawns the target binary inside its own POSIX session (os.setsid) and monitors
stdin for EOF. When Cockpit cancels a job or terminates unexpectedly, stdin
closes and the supervisor delivers SIGTERM to the entire process group, waits
up to 5 seconds, and escalates to SIGKILL so GPU VRAM and spill handles are
always released cleanly without using any shell.
"""

import datetime
import json
import math
import os
import re
import select
import shutil
import signal
import subprocess
import sys
import threading
import time

ALLOWED_CLEANUP_PREFIX = "/var/tmp/fibcockpit/"
WSL_CHECKPOINTS_DIR = "/var/tmp/fibcockpit/checkpoints"
MAX_CHECKPOINT_JSON_BYTES = 8192
ARTIFACT_ID_RE = re.compile(r"^[a-zA-Z0-9][a-zA-Z0-9._-]{0,95}$")
GRACE_SECONDS = 5.0
MIN_GRACE_SECONDS = 1.0
MAX_GRACE_SECONDS = 120.0


def parse_args(argv):
    ensure_dirs = []
    cleanup_dirs = []
    list_checkpoints = False
    cleanup_only = False
    grace_seconds = GRACE_SECONDS
    idx = 0
    while idx < len(argv):
        if argv[idx] == "--list-checkpoints":
            list_checkpoints = True
            idx += 1
            continue
        if argv[idx] == "--cleanup-only":
            cleanup_only = True
            idx += 1
            continue
        if argv[idx] == "--ensure-dir" and idx + 1 < len(argv):
            ensure_dirs.append(argv[idx + 1])
            idx += 2
            continue
        if argv[idx] == "--cleanup-dir" and idx + 1 < len(argv):
            cleanup_dirs.append(argv[idx + 1])
            idx += 2
            continue
        if argv[idx] == "--grace-seconds":
            if idx + 1 >= len(argv):
                raise ValueError("missing value for --grace-seconds")
            raw_grace = argv[idx + 1]
            try:
                val = float(raw_grace)
            except ValueError as exc:
                raise ValueError(f"invalid --grace-seconds {raw_grace!r}") from exc
            if not math.isfinite(val) or val < MIN_GRACE_SECONDS or val > MAX_GRACE_SECONDS:
                raise ValueError(
                    f"--grace-seconds must be finite within [{MIN_GRACE_SECONDS}, {MAX_GRACE_SECONDS}], got {raw_grace!r}"
                )
            grace_seconds = val
            idx += 2
            continue
        if argv[idx] == "--":
            idx += 1
            break
        break
    return ensure_dirs, cleanup_dirs, list_checkpoints, cleanup_only, grace_seconds, argv[idx:]


def is_allowed_cleanup_path(path):
    if not path or "\x00" in path or ".." in path.split("/"):
        return False
    norm = os.path.normpath(path)
    if not norm.startswith(ALLOWED_CLEANUP_PREFIX) or len(norm) <= len(ALLOWED_CLEANUP_PREFIX):
        return False
    base_dir = ALLOWED_CLEANUP_PREFIX.rstrip("/")
    if os.path.islink(base_dir):
        return False
    rel = norm[len(ALLOWED_CLEANUP_PREFIX):]
    cur = base_dir
    for part in rel.split("/"):
        if not part or part in (".", ".."):
            return False
        cur = cur + "/" + part
        if os.path.islink(cur):
            return False
    base_real = os.path.realpath(base_dir)
    target_real = os.path.realpath(norm)
    try:
        common = os.path.commonpath([base_real, target_real])
    except ValueError:
        return False
    return common == base_real and target_real != base_real


def safe_ensure_dirs(dirs):
    if not dirs:
        return []
    base_dir = ALLOWED_CLEANUP_PREFIX.rstrip("/")
    if os.path.islink(base_dir):
        return [f"wsl_supervisor: base directory {base_dir} is a symlink"]
    try:
        os.makedirs(base_dir, mode=0o700, exist_ok=True)
    except OSError as exc:
        return [f"wsl_supervisor: mkdir {base_dir}: {exc}"]
    errors = []
    for d in dirs:
        if not is_allowed_cleanup_path(d):
            errors.append(f"wsl_supervisor: disallowed ensure-dir {d}")
            continue
        norm = os.path.normpath(d)
        try:
            os.makedirs(norm, mode=0o700, exist_ok=True)
        except OSError as exc:
            errors.append(f"wsl_supervisor: mkdir {norm}: {exc}")
    return errors


def safe_cleanup(dirs):
    deleted = False
    errors = []
    for d in dirs:
        if not is_allowed_cleanup_path(d):
            continue
        norm = os.path.normpath(d)
        if not os.path.exists(norm):
            continue
        try:
            shutil.rmtree(norm)
        except OSError as exc:
            msg = f"wsl_supervisor: cleanup {norm}: {exc}"
            errors.append(msg)
            sys.stderr.write(msg + "\n")
        else:
            if not os.path.exists(norm):
                deleted = True
    return deleted, errors


def list_wsl_checkpoints():
    items = []
    base_dir = ALLOWED_CLEANUP_PREFIX.rstrip("/")
    if os.path.islink(base_dir) or not os.path.isdir(WSL_CHECKPOINTS_DIR) or os.path.islink(WSL_CHECKPOINTS_DIR):
        return items
    ckpts_real = os.path.realpath(WSL_CHECKPOINTS_DIR)
    for name in sorted(os.listdir(WSL_CHECKPOINTS_DIR)):
        if ".." in name or not ARTIFACT_ID_RE.match(name):
            continue
        entry_dir = os.path.join(WSL_CHECKPOINTS_DIR, name)
        if os.path.islink(entry_dir) or not os.path.isdir(entry_dir):
            continue
        entry_real = os.path.realpath(entry_dir)
        try:
            if os.path.commonpath([ckpts_real, entry_real]) != ckpts_real or entry_real == ckpts_real:
                continue
        except ValueError:
            continue
        manifest_path = os.path.join(entry_dir, "checkpoint.json")
        if os.path.islink(manifest_path) or not os.path.isfile(manifest_path):
            continue
        try:
            if os.path.commonpath([entry_real, os.path.realpath(manifest_path)]) != entry_real:
                continue
        except ValueError:
            continue
        try:
            st = os.stat(manifest_path)
            if st.st_size <= 0 or st.st_size > MAX_CHECKPOINT_JSON_BYTES:
                continue
            with open(manifest_path, "rb") as fh:
                raw = fh.read(MAX_CHECKPOINT_JSON_BYTES + 1)
            if len(raw) > MAX_CHECKPOINT_JSON_BYTES:
                continue
            manifest = json.loads(raw.decode("utf-8"))
        except Exception:
            continue
        if not isinstance(manifest, dict) or manifest.get("checkpoint_version") != "fibtitan-ckpt-v1":
            continue
        target_n = manifest.get("target_n")
        step_m = manifest.get("step_m")
        if not isinstance(target_n, int) or isinstance(target_n, bool) or target_n < 0:
            continue
        if not isinstance(step_m, int) or isinstance(step_m, bool) or step_m < 0:
            continue
        total_size = 0
        try:
            for child in os.listdir(entry_dir):
                child_path = os.path.join(entry_dir, child)
                if os.path.islink(child_path) or not os.path.isfile(child_path):
                    continue
                total_size += os.path.getsize(child_path)
        except Exception:
            pass
        created = datetime.datetime.fromtimestamp(
            st.st_mtime, tz=datetime.timezone.utc
        ).strftime("%Y-%m-%dT%H:%M:%SZ")
        signed = bool(manifest.get("ed25519_pubkey")) and bool(manifest.get("ed25519_sig"))
        items.append({
            "id": name,
            "target_n": target_n,
            "step_m": step_m,
            "size_bytes": total_size,
            "created_at": created,
            "signed_ed25519": signed,
        })
    return items


def terminate_group(pgid, proc, grace_seconds=GRACE_SECONDS):
    try:
        os.killpg(pgid, signal.SIGTERM)
    except ProcessLookupError:
        return
    deadline = time.monotonic() + grace_seconds
    while time.monotonic() < deadline:
        if proc.poll() is not None:
            return
        time.sleep(0.05)
    try:
        os.killpg(pgid, signal.SIGKILL)
    except ProcessLookupError:
        pass


def main():
    try:
        ensure_dirs, cleanup_dirs, list_checkpoints, cleanup_only, grace_seconds, cmd = parse_args(sys.argv[1:])
    except ValueError as exc:
        sys.stderr.write(f"wsl_supervisor: {exc}\n")
        return 2
    if list_checkpoints:
        sys.stdout.write(json.dumps(list_wsl_checkpoints()) + "\n")
        return 0
    if cleanup_only:
        deleted, errors = safe_cleanup(cleanup_dirs)
        sys.stdout.write(json.dumps({"deleted": deleted, "errors": errors}) + "\n")
        return 1 if errors else 0
    if not cmd:
        sys.stderr.write("wsl_supervisor: missing command\n")
        return 2

    ensure_errs = safe_ensure_dirs(ensure_dirs)
    if ensure_errs:
        for msg in ensure_errs:
            sys.stderr.write(msg + "\n")
        return 1

    proc = subprocess.Popen(
        cmd,
        stdin=subprocess.DEVNULL,
        start_new_session=True,
    )
    pgid = proc.pid
    stop_event = threading.Event()
    wake_r, wake_w = os.pipe()
    try:
        stdin_fd = sys.stdin.fileno()
    except Exception:
        stdin_fd = -1

    def watch_stdin():
        if stdin_fd < 0:
            return
        try:
            while not stop_event.is_set():
                readable, _, _ = select.select([stdin_fd, wake_r], [], [])
                if wake_r in readable or stop_event.is_set():
                    return
                if stdin_fd in readable:
                    chunk = os.read(stdin_fd, 1)
                    if not chunk:
                        terminate_group(pgid, proc, grace_seconds)
                        return
        except OSError:
            if not stop_event.is_set():
                terminate_group(pgid, proc, grace_seconds)

    def handle_signal(_signum, _frame):
        terminate_group(pgid, proc, grace_seconds)

    signal.signal(signal.SIGTERM, handle_signal)
    signal.signal(signal.SIGINT, handle_signal)

    watcher = threading.Thread(target=watch_stdin, daemon=False)
    watcher.start()

    try:
        rc = proc.wait()
    finally:
        stop_event.set()
        try:
            os.write(wake_w, b"x")
        except OSError:
            pass
        watcher.join(timeout=2.0)
        for fd in (wake_r, wake_w):
            try:
                os.close(fd)
            except OSError:
                pass
        safe_cleanup(cleanup_dirs)

    if rc < 0:
        return 128 + (-rc)
    return rc


if __name__ == "__main__":
    sys.exit(main())
