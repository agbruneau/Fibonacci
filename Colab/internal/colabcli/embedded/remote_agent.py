#!/usr/bin/env python3
"""FibColab remote stdlib agent (Python 3.10+, zero third-party deps).

Reads a JSON spec either from FIBCOLAB_SPEC_B64 (Colab exec) or from a
length-prefixed frame on stdin (SSH python3 -I -c bootstrap), executes one of
the strictly allowlisted operations (exec, write_secret, probe, purge,
upload_stream, download_stream) with zero shell interpolation, and frames JSON
output between dedicated sentinels so banners on stdout can never corrupt parsing.
"""

import base64
import ctypes
import json
import os
import platform
import re
import shutil
import stat
import subprocess
import sys
import tempfile

BEGIN = "FIBCOLAB_AGENT_BEGIN_7F3A"
END = "FIBCOLAB_AGENT_END_7F3A"
FALLOC_FL_KEEP_SIZE = 0x01
FALLOC_FL_PUNCH_HOLE = 0x02
CHUNK_BYTES = 65536
RUN_ID_RE = re.compile(r"^fibcolab-[a-z0-9-]+$")
FORBIDDEN_ROOTS = frozenset({"/", "/home", "/root", "/etc", "/usr", "/var", "/dev"})


def emit(payload):
    text = BEGIN + "\n" + json.dumps(payload, separators=(",", ":")) + "\n" + END + "\n"
    buf = getattr(sys.stdout, "buffer", None)
    if buf is not None:
        buf.write(text.encode("utf-8"))
        buf.flush()
    else:
        sys.stdout.write(text)
        sys.stdout.flush()


def read_exact(stream, size):
    buf = bytearray()
    remaining = size
    while remaining > 0:
        chunk = stream.read(min(CHUNK_BYTES, remaining))
        if not chunk:
            raise EOFError("unexpected EOF while reading framed payload")
        buf.extend(chunk)
        remaining -= len(chunk)
    return bytes(buf)


def read_frame_length(stream):
    line = stream.readline()
    if not line:
        raise EOFError("missing frame length header on stdin")
    raw = line.decode("ascii").strip()
    if not raw.isdigit():
        raise ValueError(f"invalid frame length header: {raw!r}")
    return int(raw)


def run_capture(argv):
    try:
        proc = subprocess.run(
            argv,
            stdin=subprocess.DEVNULL,
            capture_output=True,
            text=True,
            check=False,
        )
        return proc.returncode, proc.stdout, proc.stderr
    except OSError as exc:
        return 127, "", str(exc)


def op_exec(spec):
    argv = spec.get("argv") or []
    if not isinstance(argv, list) or not argv or not all(isinstance(x, str) for x in argv):
        return {"rc": 2, "error": "invalid argv"}
    cwd = spec.get("cwd") or None
    try:
        proc = subprocess.run(
            argv,
            cwd=cwd,
            stdin=subprocess.DEVNULL,
            capture_output=True,
            text=True,
            check=False,
        )
        return {"rc": proc.returncode, "stdout": proc.stdout, "stderr": proc.stderr}
    except OSError as exc:
        return {"rc": 127, "stderr": str(exc), "error": str(exc)}


def op_write_secret(spec):
    path = spec.get("path", "")
    data_b64 = spec.get("data_b64", "")
    if not isinstance(path, str) or not path.startswith("/dev/shm/fibcolab-") or ".." in path.split("/") or "\x00" in path:
        return {"rc": 2, "error": "secret path must reside under /dev/shm/fibcolab-"}
    raw = base64.b64decode(data_b64.encode("ascii"))
    parent = os.path.dirname(path)
    os.makedirs(parent, mode=0o700, exist_ok=True)
    os.chmod(parent, 0o700)
    flags = os.O_WRONLY | os.O_CREAT | os.O_TRUNC
    if hasattr(os, "O_NOFOLLOW"):
        flags |= os.O_NOFOLLOW
    fd = os.open(path, flags, 0o600)
    try:
        os.fchmod(fd, 0o600)
        os.write(fd, raw)
        os.fsync(fd)
    finally:
        os.close(fd)
    return {"rc": 0}


def validate_stream_path(path):
    if not isinstance(path, str) or not path or not path.startswith("/") or "\x00" in path:
        return False
    if ".." in path.split("/"):
        return False
    return path not in FORBIDDEN_ROOTS


def op_upload_stream(spec):
    path = spec.get("path", "")
    if not validate_stream_path(path):
        return {"rc": 2, "error": f"invalid upload path: {path!r}"}
    mode = spec.get("mode", 0o600)
    if not isinstance(mode, int) or mode <= 0:
        mode = 0o600
    mode = mode & 0o777
    try:
        size = read_frame_length(sys.stdin.buffer)
    except Exception as exc:
        return {"rc": 2, "error": f"invalid upload frame: {exc}"}

    parent = os.path.dirname(path)
    dir_mode = 0o700 if path.startswith("/dev/shm/fibcolab-") else 0o755
    os.makedirs(parent, mode=dir_mode, exist_ok=True)
    fd, tmp_path = tempfile.mkstemp(prefix=".fibcolab-up-", dir=parent)
    ok = False
    try:
        os.fchmod(fd, mode)
        remaining = size
        while remaining > 0:
            chunk = sys.stdin.buffer.read(min(CHUNK_BYTES, remaining))
            if not chunk:
                raise EOFError("truncated upload stream")
            os.write(fd, chunk)
            remaining -= len(chunk)
        os.fsync(fd)
        os.close(fd)
        fd = -1
        os.replace(tmp_path, path)
        ok = True
        return {"rc": 0, "data": {"bytes": size}}
    except Exception as exc:
        return {"rc": 1, "error": str(exc)}
    finally:
        if fd >= 0:
            try:
                os.close(fd)
            except OSError:
                pass
        if not ok:
            try:
                os.unlink(tmp_path)
            except OSError:
                pass


def op_download_stream(spec):
    path = spec.get("path", "")
    if not validate_stream_path(path):
        emit({"rc": 2, "error": f"invalid download path: {path!r}"})
        return
    max_bytes = spec.get("max_bytes", 0)
    if not isinstance(max_bytes, int) or max_bytes < 0:
        emit({"rc": 2, "error": "invalid max_bytes"})
        return
    flags = os.O_RDONLY
    if hasattr(os, "O_NOFOLLOW"):
        flags |= os.O_NOFOLLOW
    try:
        fd = os.open(path, flags)
    except OSError as exc:
        emit({"rc": 1, "error": str(exc)})
        return
    try:
        st = os.fstat(fd)
        if not stat.S_ISREG(st.st_mode):
            emit({"rc": 2, "error": "download target is not a regular file"})
            return
        size = st.st_size
        if max_bytes > 0 and size > max_bytes:
            emit({"rc": 4, "error": f"file size {size} exceeds max_bytes {max_bytes}"})
            return
        emit({"rc": 0, "data": {"size": size}})
        sys.stdout.buffer.write(f"{size}\n".encode("ascii"))
        remaining = size
        while remaining > 0:
            chunk = os.read(fd, min(CHUNK_BYTES, remaining))
            if not chunk:
                break
            sys.stdout.buffer.write(chunk)
            remaining -= len(chunk)
        sys.stdout.buffer.flush()
    finally:
        os.close(fd)


def nearest_existing_dir(path):
    cur = path
    while cur and cur != "/" and not os.path.isdir(cur):
        parent = os.path.dirname(cur)
        if parent == cur:
            break
        cur = parent
    return cur if os.path.isdir(cur) else "/tmp"


def probe_punch_hole(target_dir="/tmp"):
    probe_dir = nearest_existing_dir(target_dir)
    try:
        libc = ctypes.CDLL("libc.so.6", use_errno=True)
        with tempfile.NamedTemporaryFile(dir=probe_dir, prefix=".fibcolab_ph_", delete=True) as fh:
            fh.write(b"\x00" * 4096)
            fh.flush()
            rc = libc.fallocate(
                fh.fileno(),
                ctypes.c_int(FALLOC_FL_PUNCH_HOLE | FALLOC_FL_KEEP_SIZE),
                ctypes.c_longlong(0),
                ctypes.c_longlong(4096),
            )
            return rc == 0
    except Exception:
        return False


def probe_io_uring():
    try:
        disabled_path = "/proc/sys/kernel/io_uring_disabled"
        if os.path.exists(disabled_path):
            with open(disabled_path, "r", encoding="utf-8") as fh:
                if fh.read().strip() == "2":
                    return False
        libc = ctypes.CDLL("libc.so.6", use_errno=True)
        params = ctypes.create_string_buffer(120)
        fd = libc.syscall(ctypes.c_long(425), ctypes.c_uint(2), params)
        if fd >= 0:
            os.close(fd)
            return True
        return False
    except Exception:
        return False


def probe_meminfo():
    total, avail = 0, 0
    try:
        with open("/proc/meminfo", "r", encoding="utf-8") as fh:
            for line in fh:
                if line.startswith("MemTotal:"):
                    total = int(line.split()[1]) * 1024
                elif line.startswith("MemAvailable:"):
                    avail = int(line.split()[1]) * 1024
    except OSError:
        pass
    return total, avail


def probe_dir_fs(target_dir):
    probe_dir = nearest_existing_dir(target_dir)
    free_bytes = 0
    if os.path.isdir(probe_dir):
        st = os.statvfs(probe_dir)
        free_bytes = st.f_bavail * st.f_frsize
    fs_type = ""
    rc, out, _ = run_capture(["stat", "-f", "-c", "%T", probe_dir])
    if rc == 0:
        fs_type = out.strip()
    return fs_type, free_bytes


def op_probe(spec):
    work_dir = spec.get("work_dir") or "/tmp"
    if not isinstance(work_dir, str) or not work_dir.startswith("/") or ".." in work_dir.split("/"):
        work_dir = "/tmp"

    nvcc_path = shutil.which("nvcc") or ""
    if not nvcc_path and os.path.exists("/usr/local/cuda/bin/nvcc"):
        nvcc_path = "/usr/local/cuda/bin/nvcc"
    nvcc_ver = ""
    if nvcc_path:
        rc, out, _ = run_capture([nvcc_path, "--version"])
        if rc == 0:
            for line in out.splitlines():
                if "release" in line:
                    nvcc_ver = line.strip()
                    break
    gxx_ver = ""
    if shutil.which("g++"):
        rc, out, _ = run_capture(["g++", "--version"])
        if rc == 0 and out.splitlines():
            gxx_ver = out.splitlines()[0].strip()

    flags = set()
    try:
        with open("/proc/cpuinfo", "r", encoding="utf-8") as fh:
            for line in fh:
                if line.startswith("flags"):
                    _, val = line.split(":", 1)
                    flags.update(val.split())
                    break
    except OSError:
        pass

    dev_shm_bytes = 0
    if os.path.isdir("/dev/shm"):
        st = os.statvfs("/dev/shm")
        dev_shm_bytes = st.f_bavail * st.f_frsize

    tmp_fs, tmp_free_bytes = probe_dir_fs("/tmp")
    work_fs, work_free_bytes = probe_dir_fs(work_dir)

    gpu_name, gpu_cap, vram_tot, vram_free = "", "", 0, 0
    if shutil.which("nvidia-smi"):
        rc, out, _ = run_capture(
            [
                "nvidia-smi",
                "--query-gpu=name,compute_cap,memory.total,memory.free",
                "--format=csv,noheader,nounits",
            ]
        )
        if rc == 0 and out.strip():
            parts = [p.strip() for p in out.strip().splitlines()[0].split(",")]
            if len(parts) >= 4:
                gpu_name, gpu_cap = parts[0], parts[1]
                vram_tot = int(parts[2]) if parts[2].isdigit() else 0
                vram_free = int(parts[3]) if parts[3].isdigit() else 0

    ram_tot, ram_avail = probe_meminfo()
    nproc_count = os.cpu_count() or 0
    data = {
        "arch": platform.machine(),
        "work_dir": work_dir,
        "work_fs_type": work_fs,
        "work_free_bytes": work_free_bytes,
        "nvcc_version": nvcc_ver,
        "nvcc_path": nvcc_path,
        "gxx_version": gxx_ver,
        "make_present": bool(shutil.which("make")),
        "objdump_present": bool(shutil.which("objdump")),
        "readelf_present": bool(shutil.which("readelf")),
        "ldd_present": bool(shutil.which("ldd")),
        "nproc_count": nproc_count,
        "bash_present": bool(shutil.which("bash")),
        "avx2": "avx2" in flags,
        "bmi2": "bmi2" in flags,
        "dev_shm_bytes": dev_shm_bytes,
        "tmp_fs_type": tmp_fs,
        "tmp_free_bytes": tmp_free_bytes,
        "io_uring_ok": probe_io_uring(),
        "punch_hole_ok": probe_punch_hole(work_dir),
        "gpu_name": gpu_name,
        "gpu_compute_cap": gpu_cap,
        "gpu_vram_total_mib": vram_tot,
        "gpu_vram_free_mib": vram_free,
        "ram_total_bytes": ram_tot,
        "ram_avail_bytes": ram_avail,
    }
    return {"rc": 0, "data": data}


def shred_file(path):
    try:
        st = os.lstat(path)
        if stat.S_ISREG(st.st_mode) and st.st_size > 0:
            with open(path, "r+b") as fh:
                fh.write(b"\x00" * st.st_size)
                fh.flush()
                os.fsync(fh.fileno())
    except OSError:
        pass
    try:
        os.unlink(path)
    except OSError:
        pass


def has_symlink_under_base(base_real, rel_parts):
    cur = base_real
    for part in rel_parts:
        cur = os.path.join(cur, part)
        if os.path.islink(cur):
            return True
    return False


def resolve_allowed_purge_bases(work_dir):
    bases = []
    for fixed in ("/tmp", "/dev/shm"):
        bases.append(os.path.realpath(fixed))
    if isinstance(work_dir, str) and work_dir:
        if work_dir.startswith("/") and ".." not in work_dir.split("/") and "\x00" not in work_dir:
            real_work = os.path.realpath(work_dir)
            if real_work not in FORBIDDEN_ROOTS and not real_work.startswith("/home/"):
                if real_work not in bases:
                    bases.append(real_work)
    return bases


def is_allowed_purge_target(raw_path, allowed_bases):
    if not isinstance(raw_path, str) or not raw_path or not raw_path.startswith("/") or "\x00" in raw_path:
        return False
    stripped = raw_path.rstrip("/")
    if not stripped:
        return False
    parts = [p for p in stripped.split("/") if p]
    if not parts or ".." in stripped.split("/"):
        return False
    if stripped in FORBIDDEN_ROOTS or stripped == "/home" or stripped.startswith("/home/"):
        return False
    if os.path.islink(stripped):
        return False

    norm_path = os.path.normpath(stripped)
    if os.path.islink(norm_path):
        return False
    real_target = os.path.realpath(norm_path)
    if real_target in FORBIDDEN_ROOTS or real_target == "/home" or real_target.startswith("/home/"):
        return False

    for base in allowed_bases:
        prefix = base.rstrip("/") + "/"
        if not real_target.startswith(prefix):
            continue
        rel = real_target[len(prefix):]
        rel_parts = [p for p in rel.split("/") if p]
        if not rel_parts or not RUN_ID_RE.match(rel_parts[0]):
            continue
        if has_symlink_under_base(base, rel_parts):
            return False
        # Also verify the literal path does not traverse a symlink under base.
        if norm_path.startswith(prefix):
            lit_parts = [p for p in norm_path[len(prefix):].split("/") if p]
            if not lit_parts or not RUN_ID_RE.match(lit_parts[0]):
                return False
            if has_symlink_under_base(base, lit_parts):
                return False
        return True
    return False


def op_purge(spec):
    allowed_bases = resolve_allowed_purge_bases(spec.get("work_dir", ""))
    shred_dirs = spec.get("shred_dirs") or []
    dirs = spec.get("dirs") or []
    if not isinstance(shred_dirs, list) or not isinstance(dirs, list):
        return {"rc": 2, "error": "invalid purge directory list"}

    for d in list(shred_dirs) + list(dirs):
        if not is_allowed_purge_target(d, allowed_bases):
            return {"rc": 2, "error": f"purge path rejected: {d!r}"}

    for d in shred_dirs:
        if os.path.isdir(d) and not os.path.islink(d):
            for root, _, files in os.walk(d, followlinks=False):
                for name in files:
                    shred_file(os.path.join(root, name))
            shutil.rmtree(d, ignore_errors=True)
    for d in dirs:
        if os.path.exists(d) and not os.path.islink(d):
            shutil.rmtree(d, ignore_errors=True)

    residual = 0
    for d in list(shred_dirs) + list(dirs):
        if os.path.exists(d):
            residual += 1
    return {"rc": 0, "residual_bytes": residual}


def load_spec():
    raw_b64 = os.environ.get("FIBCOLAB_SPEC_B64", "")
    if raw_b64:
        return json.loads(base64.b64decode(raw_b64.encode("ascii")).decode("utf-8"))
    size = read_frame_length(sys.stdin.buffer)
    raw = read_exact(sys.stdin.buffer, size)
    return json.loads(raw.decode("utf-8"))


def main():
    try:
        spec = load_spec()
    except Exception as exc:
        emit({"rc": 2, "error": f"invalid spec: {exc}"})
        return
    if not isinstance(spec, dict):
        emit({"rc": 2, "error": "spec must be a JSON object"})
        return
    op = spec.get("op", "")
    if op == "exec":
        emit(op_exec(spec))
    elif op == "write_secret":
        emit(op_write_secret(spec))
    elif op == "probe":
        emit(op_probe(spec))
    elif op == "purge":
        emit(op_purge(spec))
    elif op == "upload_stream":
        emit(op_upload_stream(spec))
    elif op == "download_stream":
        op_download_stream(spec)
    else:
        emit({"rc": 2, "error": f"unknown op {op!r}"})


if __name__ == "__main__":
    main()
