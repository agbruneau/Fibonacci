#!/usr/bin/env python3
"""Process-group supervisor for WSL2 black-box engine invocations.

Spawns the target binary inside its own POSIX session (os.setsid) and monitors
stdin for EOF. When Cockpit cancels a job or terminates unexpectedly, stdin
closes and the supervisor delivers SIGTERM to the entire process group, waits
up to 5 seconds, and escalates to SIGKILL so GPU VRAM and spill handles are
always released cleanly without using any shell.
"""

import os
import shutil
import signal
import subprocess
import sys
import threading
import time

ALLOWED_CLEANUP_PREFIX = "/var/tmp/fibcockpit/"
GRACE_SECONDS = 5.0


def parse_args(argv):
    cleanup_dirs = []
    idx = 0
    while idx < len(argv):
        if argv[idx] == "--cleanup-dir" and idx + 1 < len(argv):
            cleanup_dirs.append(argv[idx + 1])
            idx += 2
            continue
        if argv[idx] == "--":
            idx += 1
            break
        break
    return cleanup_dirs, argv[idx:]


def safe_cleanup(dirs):
    for d in dirs:
        norm = os.path.normpath(d)
        if norm.startswith(ALLOWED_CLEANUP_PREFIX) and len(norm) > len(ALLOWED_CLEANUP_PREFIX):
            shutil.rmtree(norm, ignore_errors=True)


def terminate_group(pgid, proc):
    try:
        os.killpg(pgid, signal.SIGTERM)
    except ProcessLookupError:
        return
    deadline = time.monotonic() + GRACE_SECONDS
    while time.monotonic() < deadline:
        if proc.poll() is not None:
            return
        time.sleep(0.05)
    try:
        os.killpg(pgid, signal.SIGKILL)
    except ProcessLookupError:
        pass


def main():
    cleanup_dirs, cmd = parse_args(sys.argv[1:])
    if not cmd:
        sys.stderr.write("wsl_supervisor: missing command\n")
        return 2

    proc = subprocess.Popen(
        cmd,
        stdin=subprocess.DEVNULL,
        start_new_session=True,
    )
    pgid = proc.pid
    stop_event = threading.Event()

    def watch_stdin():
        try:
            while not stop_event.is_set():
                chunk = sys.stdin.buffer.read(1)
                if not chunk:
                    terminate_group(pgid, proc)
                    return
        except Exception:
            terminate_group(pgid, proc)

    def handle_signal(_signum, _frame):
        terminate_group(pgid, proc)

    signal.signal(signal.SIGTERM, handle_signal)
    signal.signal(signal.SIGINT, handle_signal)

    watcher = threading.Thread(target=watch_stdin, daemon=True)
    watcher.start()

    try:
        rc = proc.wait()
    finally:
        stop_event.set()
        safe_cleanup(cleanup_dirs)

    if rc < 0:
        return 128 + (-rc)
    return rc


if __name__ == "__main__":
    sys.exit(main())
