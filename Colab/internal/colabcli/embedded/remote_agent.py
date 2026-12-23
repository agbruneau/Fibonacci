#!/usr/bin/env python3
"""FibColab remote stdlib agent (Python 3.10+, zero third-party deps).

Reads a base64-encoded JSON spec from FIBCOLAB_SPEC_B64, executes one of the
strictly allowlisted operations (exec, write_secret, probe, purge) with zero
shell interpolation, and frames JSON output between dedicated sentinels so
google-colab-cli [colab] update banners on stdout can never corrupt parsing.
"""

import base64
import ctypes
import json
import os
import shutil
import stat
import subprocess
import sys
import tempfile

BEGIN = "FIBCOLAB_AGENT_BEGIN_7F3A"
END = "FIBCOLAB_AGENT_END_7F3A"
FALLOC_FL_KEEP_SIZE = 0x01
FALLOC_FL_PUNCH_HOLE = 0x02


def emit(payload):
    sys.stdout.write(BEGIN + "\n")
    sys.stdout.write(json.dumps(payload, separators=(",", ":")) + "\n")
    sys.stdout.write(END + "\n")
    sys.stdout.flush()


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
    if not path or not path.startswith("/dev/shm/fibcolab-"):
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


def probe_punch_hole():
    try:
        libc = ctypes.CDLL("libc.so.6", use_errno=True)
        with tempfile.NamedTemporaryFile(dir="/tmp", prefix=".fibcolab_ph_", delete=True) as fh:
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


def op_probe():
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

    tmp_free_bytes = 0
    if os.path.isdir("/tmp"):
        st = os.statvfs("/tmp")
        tmp_free_bytes = st.f_bavail * st.f_frsize

    tmp_fs = ""
    rc, out, _ = run_capture(["stat", "-f", "-c", "%T", "/tmp"])
    if rc == 0:
        tmp_fs = out.strip()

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
        "nvcc_version": nvcc_ver,
        "nvcc_path": nvcc_path,
        "gxx_version": gxx_ver,
        "make_present": bool(shutil.which("make")),
        "objdump_present": bool(shutil.which("objdump")),
        "ldd_present": bool(shutil.which("ldd")),
        "nproc_count": nproc_count,
        "bash_present": bool(shutil.which("bash")),
        "avx2": "avx2" in flags,
        "bmi2": "bmi2" in flags,
        "dev_shm_bytes": dev_shm_bytes,
        "tmp_fs_type": tmp_fs,
        "tmp_free_bytes": tmp_free_bytes,
        "io_uring_ok": probe_io_uring(),
        "punch_hole_ok": probe_punch_hole(),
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


def op_purge(spec):
    allowed_prefixes = ("/tmp/fibcolab-", "/dev/shm/fibcolab-")
    for d in spec.get("shred_dirs") or []:
        if not any(d.startswith(p) for p in allowed_prefixes):
            continue
        if os.path.isdir(d):
            for root, _, files in os.walk(d):
                for name in files:
                    shred_file(os.path.join(root, name))
            shutil.rmtree(d, ignore_errors=True)
    for d in spec.get("dirs") or []:
        if not any(d.startswith(p) for p in allowed_prefixes):
            continue
        if os.path.exists(d):
            shutil.rmtree(d, ignore_errors=True)
    residual = 0
    for d in (spec.get("shred_dirs") or []) + (spec.get("dirs") or []):
        if os.path.exists(d):
            residual += 1
    return {"rc": 0, "residual_bytes": residual}


def main():
    raw_b64 = os.environ.get("FIBCOLAB_SPEC_B64", "")
    if not raw_b64:
        emit({"rc": 2, "error": "missing FIBCOLAB_SPEC_B64"})
        return
    try:
        spec = json.loads(base64.b64decode(raw_b64.encode("ascii")).decode("utf-8"))
    except Exception as exc:
        emit({"rc": 2, "error": f"invalid spec: {exc}"})
        return
    op = spec.get("op", "")
    if op == "exec":
        emit(op_exec(spec))
    elif op == "write_secret":
        emit(op_write_secret(spec))
    elif op == "probe":
        emit(op_probe())
    elif op == "purge":
        emit(op_purge(spec))
    else:
        emit({"rc": 2, "error": f"unknown op {op!r}"})


if __name__ == "__main__":
    main()
