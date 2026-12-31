#!/usr/bin/env python3
"""FibColab remote stdlib agent (Python 3.10+, zero third-party deps).

Reads a JSON spec either from FIBCOLAB_SPEC_B64 (Colab exec, popped immediately
from os.environ) or from a bounded length-prefixed frame on stdin (SSH
python3 -I -c bootstrap), executes one of the strictly allowlisted operations
(exec, write_secret, probe, purge, upload_stream, download_stream) with zero
shell interpolation, and frames JSON output between dedicated (optionally
nonce-tagged) sentinel lines so banners on stdout can never corrupt parsing.
"""

import base64
import ctypes
import errno
import json
import mmap
import os
import platform
import re
import selectors
import shutil
import signal
import stat
import subprocess
import sys
import tempfile
import time

BEGIN = "FIBCOLAB_AGENT_BEGIN_7F3A"
END = "FIBCOLAB_AGENT_END_7F3A"
FALLOC_FL_KEEP_SIZE = 0x01
FALLOC_FL_PUNCH_HOLE = 0x02
CHUNK_BYTES = 65536
MAX_FRAME_LINE_BYTES = 64
MAX_SPEC_BYTES = 1024 * 1024
MAX_SPEC_B64_BYTES = 2 * 1024 * 1024
MAX_EXEC_OUTPUT_BYTES = 4 * 1024 * 1024
MAX_TIMEOUT_SEC = 24 * 3600

RUN_ID_RE = re.compile(r"^fibcolab-[a-z0-9-]+$")
NONCE_RE = re.compile(r"^[A-Za-z0-9_-]{1,64}$")
FORBIDDEN_EXACT_ROOTS = frozenset({"/", "/var"})
FORBIDDEN_PREFIX_ROOTS = (
    "/etc",
    "/usr",
    "/root",
    "/home",
    "/dev",
    "/proc",
    "/sys",
    "/boot",
    "/bin",
    "/sbin",
    "/lib",
    "/run",
    "/content/drive",
    "/mnt/g",
)


def format_sentinels(nonce=""):
    if isinstance(nonce, str) and nonce and NONCE_RE.match(nonce):
        return f"{BEGIN}:{nonce}", f"{END}:{nonce}"
    return BEGIN, END


def emit(payload, nonce=""):
    begin_mark, end_mark = format_sentinels(nonce)
    text = (
        begin_mark
        + "\n"
        + json.dumps(payload, separators=(",", ":"))
        + "\n"
        + end_mark
        + "\n"
    )
    buf = getattr(sys.stdout, "buffer", None)
    if buf is not None:
        buf.write(text.encode("utf-8"))
        buf.flush()
    else:
        sys.stdout.write(text)
        sys.stdout.flush()


def write_all(fd, data):
    view = memoryview(data)
    total = len(view)
    written = 0
    while written < total:
        n = os.write(fd, view[written:])
        if n <= 0:
            raise OSError(errno.EIO, "short write returned 0 bytes")
        written += n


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


def read_frame_length(stream, max_val=None):
    line = stream.readline(MAX_FRAME_LINE_BYTES)
    if not line:
        raise EOFError("missing frame length header on stdin")
    if not line.endswith(b"\n") and len(line) >= MAX_FRAME_LINE_BYTES:
        raise ValueError("frame length header exceeds maximum length")
    raw = line.decode("ascii").strip()
    if not raw.isdigit():
        raise ValueError(f"invalid frame length header: {raw!r}")
    val = int(raw)
    if max_val is not None and val > max_val:
        raise ValueError(f"frame length {val} exceeds limit {max_val}")
    return val


def run_capture(argv):
    try:
        proc = subprocess.run(
            argv,
            stdin=subprocess.DEVNULL,
            capture_output=True,
            text=True,
            errors="replace",
            check=False,
        )
        return proc.returncode, proc.stdout, proc.stderr
    except OSError as exc:
        return 127, "", str(exc)


def kill_process_group(proc):
    if proc is None or proc.poll() is not None:
        return
    try:
        os.killpg(proc.pid, signal.SIGTERM)
    except OSError:
        try:
            proc.terminate()
        except OSError:
            pass
    deadline = time.monotonic() + 2.0
    while proc.poll() is None and time.monotonic() < deadline:
        time.sleep(0.05)
    if proc.poll() is None:
        try:
            os.killpg(proc.pid, signal.SIGKILL)
        except OSError:
            try:
                proc.kill()
            except OSError:
                pass
        try:
            proc.wait(timeout=2.0)
        except Exception:
            pass


def append_bounded(buf, chunk, limit, truncated_flag):
    if not chunk:
        return truncated_flag
    avail = limit - len(buf)
    if avail > 0:
        buf.extend(chunk[:avail])
    if len(chunk) > avail:
        return True
    return truncated_flag


def op_exec(spec):
    argv = spec.get("argv") or []
    if not isinstance(argv, list) or not argv or not all(isinstance(x, str) for x in argv):
        return {"rc": 2, "error": "invalid argv"}
    cwd = spec.get("cwd") or None
    if cwd is not None and not isinstance(cwd, str):
        return {"rc": 2, "error": "invalid cwd"}

    timeout_sec = spec.get("timeout_sec")
    deadline = None
    if timeout_sec is not None:
        if not isinstance(timeout_sec, (int, float)) or isinstance(timeout_sec, bool) or timeout_sec <= 0:
            return {"rc": 2, "error": "invalid timeout_sec"}
        deadline = time.monotonic() + min(float(timeout_sec), float(MAX_TIMEOUT_SEC))

    active_proc = {"proc": None, "signaled": None}

    def on_signal(signum, _frame):
        active_proc["signaled"] = signum
        kill_process_group(active_proc["proc"])

    prev_handlers = {}
    for sig_name in ("SIGTERM", "SIGINT", "SIGHUP"):
        sig = getattr(signal, sig_name, None)
        if sig is not None:
            try:
                prev_handlers[sig] = signal.getsignal(sig)
                signal.signal(sig, on_signal)
            except (OSError, ValueError):
                pass

    try:
        try:
            proc = subprocess.Popen(
                argv,
                cwd=cwd,
                stdin=subprocess.DEVNULL,
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
                start_new_session=True,
            )
        except OSError as exc:
            return {"rc": 127, "stderr": str(exc), "error": str(exc)}
        active_proc["proc"] = proc

        out_buf = bytearray()
        err_buf = bytearray()
        out_trunc = False
        err_trunc = False
        timed_out = False

        sel = selectors.DefaultSelector()
        try:
            if proc.stdout is not None:
                sel.register(proc.stdout, selectors.EVENT_READ, "stdout")
            if proc.stderr is not None:
                sel.register(proc.stderr, selectors.EVENT_READ, "stderr")

            while sel.get_map():
                wait_s = None
                if deadline is not None:
                    wait_s = deadline - time.monotonic()
                    if wait_s <= 0:
                        timed_out = True
                        kill_process_group(proc)
                        break
                events = sel.select(timeout=wait_s)
                if not events:
                    if deadline is not None and time.monotonic() >= deadline:
                        timed_out = True
                        kill_process_group(proc)
                        break
                    continue
                for key, _ in events:
                    fd = key.fileobj.fileno()
                    try:
                        chunk = os.read(fd, CHUNK_BYTES)
                    except OSError:
                        chunk = b""
                    if not chunk:
                        sel.unregister(key.fileobj)
                        try:
                            key.fileobj.close()
                        except OSError:
                            pass
                        continue
                    if key.data == "stdout":
                        out_trunc = append_bounded(out_buf, chunk, MAX_EXEC_OUTPUT_BYTES, out_trunc)
                    else:
                        err_trunc = append_bounded(err_buf, chunk, MAX_EXEC_OUTPUT_BYTES, err_trunc)
        finally:
            for key in list(sel.get_map().values()):
                try:
                    sel.unregister(key.fileobj)
                except Exception:
                    pass
                try:
                    key.fileobj.close()
                except OSError:
                    pass
            sel.close()

        rc = proc.wait()
        stdout_str = out_buf.decode("utf-8", errors="replace")
        stderr_str = err_buf.decode("utf-8", errors="replace")
        if out_trunc:
            stdout_str += "\n[fibcolab: stdout truncated]\n"
        if err_trunc:
            stderr_str += "\n[fibcolab: stderr truncated]\n"
        if timed_out:
            return {"rc": 124, "stdout": stdout_str, "stderr": stderr_str, "error": "command timed out"}
        if active_proc["signaled"] is not None:
            sig_rc = 128 + int(active_proc["signaled"])
            return {"rc": sig_rc, "stdout": stdout_str, "stderr": stderr_str, "error": f"terminated by signal {active_proc['signaled']}"}
        return {"rc": rc, "stdout": stdout_str, "stderr": stderr_str}
    finally:
        kill_process_group(active_proc["proc"])
        for sig, handler in prev_handlers.items():
            try:
                signal.signal(sig, handler)
            except (OSError, ValueError):
                pass


def op_write_secret(spec):
    path = spec.get("path", "")
    data_b64 = spec.get("data_b64", "")
    spec["data_b64"] = ""
    if not isinstance(path, str) or not path.startswith("/dev/shm/") or "\x00" in path:
        return {"rc": 2, "error": "secret path must be /dev/shm/<fibcolab-id>/<filename>"}
    rel = path[len("/dev/shm/"):]
    parts = rel.split("/")
    if len(parts) != 2:
        return {"rc": 2, "error": "secret path must be /dev/shm/<fibcolab-id>/<filename>"}
    run_id, filename = parts[0], parts[1]
    if not RUN_ID_RE.match(run_id) or not filename or filename in (".", ".."):
        return {"rc": 2, "error": "secret path must reside under /dev/shm/fibcolab-<id>/<filename>"}
    if not isinstance(data_b64, str):
        return {"rc": 2, "error": "invalid data_b64"}
    try:
        raw = base64.b64decode(data_b64.encode("ascii"), validate=True)
    except Exception as exc:
        return {"rc": 2, "error": f"invalid base64 secret payload: {exc}"}

    parent = "/dev/shm/" + run_id
    try:
        os.mkdir(parent, 0o700)
    except FileExistsError:
        pass
    except OSError as exc:
        return {"rc": 1, "error": f"create secret dir: {exc}"}

    dir_flags = os.O_RDONLY
    if hasattr(os, "O_DIRECTORY"):
        dir_flags |= os.O_DIRECTORY
    if hasattr(os, "O_NOFOLLOW"):
        dir_flags |= os.O_NOFOLLOW
    try:
        dir_fd = os.open(parent, dir_flags)
    except OSError as exc:
        return {"rc": 1, "error": f"open secret dir safely: {exc}"}

    try:
        pst = os.fstat(dir_fd)
        if not stat.S_ISDIR(pst.st_mode):
            return {"rc": 2, "error": "secret parent is not a directory"}
        if pst.st_uid != os.getuid():
            return {"rc": 2, "error": "secret parent directory not owned by current user"}
        os.fchmod(dir_fd, 0o700)

        flags = os.O_WRONLY | os.O_CREAT | os.O_TRUNC
        if hasattr(os, "O_NOFOLLOW"):
            flags |= os.O_NOFOLLOW
        fd = os.open(filename, flags, 0o600, dir_fd=dir_fd)
        try:
            os.fchmod(fd, 0o600)
            write_all(fd, raw)
            os.fsync(fd)
        finally:
            os.close(fd)
    except OSError as exc:
        return {"rc": 1, "error": f"write secret failed: {exc}"}
    finally:
        os.close(dir_fd)
    return {"rc": 0}


def is_forbidden_work_root(real_path):
    if not real_path or real_path in FORBIDDEN_EXACT_ROOTS:
        return True
    low = real_path.rstrip("/").lower()
    if low in FORBIDDEN_EXACT_ROOTS:
        return True
    for pref in FORBIDDEN_PREFIX_ROOTS:
        if low == pref or low.startswith(pref + "/"):
            return True
    return False


def has_symlink_under_base(base_real, rel_parts):
    cur = base_real
    for part in rel_parts:
        cur = os.path.join(cur, part)
        if os.path.islink(cur):
            return True
    return False


def allowed_stream_bases(work_dir):
    bases = []
    for fixed in ("/tmp", "/content/fibcolab", "/var/tmp/fibcolab"):
        real_fixed = os.path.realpath(fixed)
        if real_fixed not in bases:
            bases.append(real_fixed)
    if isinstance(work_dir, str) and work_dir:
        if work_dir.startswith("/") and ".." not in work_dir.split("/") and "\x00" not in work_dir:
            real_work = os.path.realpath(work_dir)
            if not is_forbidden_work_root(real_work) and real_work not in bases:
                bases.append(real_work)
    return bases


def validate_stream_path(path, work_dir=""):
    if not isinstance(path, str) or not path or not path.startswith("/") or "\x00" in path:
        return False
    if ".." in path.split("/"):
        return False
    norm = os.path.normpath(path)
    if norm in FORBIDDEN_EXACT_ROOTS or norm == "/":
        return False

    # Special rule for /dev/shm: only under /dev/shm/fibcolab-<id>/...
    shm_real = os.path.realpath("/dev/shm")
    shm_prefix = shm_real.rstrip("/") + "/"
    if norm.startswith("/dev/shm/") or norm.startswith(shm_prefix):
        parent_real = os.path.realpath(os.path.dirname(norm))
        target_real = os.path.join(parent_real, os.path.basename(norm))
        if not target_real.startswith(shm_prefix):
            return False
        rel_parts = [p for p in target_real[len(shm_prefix):].split("/") if p]
        if len(rel_parts) < 2 or not RUN_ID_RE.match(rel_parts[0]):
            return False
        return not has_symlink_under_base(shm_real, rel_parts[:-1])

    bases = allowed_stream_bases(work_dir)
    parent_norm = os.path.dirname(norm)
    parent_real = os.path.realpath(parent_norm)
    target_real = os.path.join(parent_real, os.path.basename(norm))
    if is_forbidden_work_root(target_real):
        return False
    for base in bases:
        prefix = base.rstrip("/") + "/"
        if not target_real.startswith(prefix):
            continue
        rel_parts = [p for p in target_real[len(prefix):].split("/") if p]
        if not rel_parts:
            continue
        if has_symlink_under_base(base, rel_parts[:-1]):
            return False
        if norm.startswith(prefix):
            lit_parts = [p for p in norm[len(prefix):].split("/") if p]
            if not lit_parts or has_symlink_under_base(base, lit_parts[:-1]):
                return False
        return True
    return False


def op_upload_stream(spec):
    path = spec.get("path", "")
    work_dir = spec.get("work_dir", "")
    if not validate_stream_path(path, work_dir):
        return {"rc": 2, "error": f"invalid upload path: {path!r}"}
    mode = spec.get("mode", 0o600)
    if not isinstance(mode, int) or isinstance(mode, bool) or mode <= 0:
        mode = 0o600
    mode = mode & 0o777
    try:
        size = read_frame_length(sys.stdin.buffer)
    except Exception as exc:
        return {"rc": 2, "error": f"invalid upload frame: {exc}"}

    parent = os.path.dirname(os.path.normpath(path))
    is_shm = path.startswith("/dev/shm/fibcolab-")
    dir_mode = 0o700 if is_shm else 0o755
    os.makedirs(parent, mode=dir_mode, exist_ok=True)
    if os.path.islink(parent):
        return {"rc": 2, "error": f"upload parent is a symlink: {parent!r}"}
    if is_shm:
        os.chmod(parent, 0o700)

    fd, tmp_path = tempfile.mkstemp(prefix=".fibcolab-up-", dir=parent)
    ok = False
    try:
        os.fchmod(fd, mode)
        remaining = size
        while remaining > 0:
            chunk = sys.stdin.buffer.read(min(CHUNK_BYTES, remaining))
            if not chunk:
                raise EOFError("truncated upload stream")
            write_all(fd, chunk)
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


def op_download_stream(spec, nonce=""):
    if getattr(sys.stdout, "buffer", None) is None:
        emit({"rc": 2, "error": "download_stream requires binary stdout.buffer"}, nonce)
        return
    path = spec.get("path", "")
    work_dir = spec.get("work_dir", "")
    if not validate_stream_path(path, work_dir):
        emit({"rc": 2, "error": f"invalid download path: {path!r}"}, nonce)
        return
    max_bytes = spec.get("max_bytes", 0)
    if not isinstance(max_bytes, int) or isinstance(max_bytes, bool) or max_bytes < 0:
        emit({"rc": 2, "error": "invalid max_bytes"}, nonce)
        return
    flags = os.O_RDONLY
    if hasattr(os, "O_NOFOLLOW"):
        flags |= os.O_NOFOLLOW
    try:
        fd = os.open(path, flags)
    except OSError as exc:
        emit({"rc": 1, "error": str(exc)}, nonce)
        return
    try:
        st = os.fstat(fd)
        if not stat.S_ISREG(st.st_mode):
            emit({"rc": 2, "error": "download target is not a regular file"}, nonce)
            return
        size = st.st_size
        if max_bytes > 0 and size > max_bytes:
            emit({"rc": 4, "error": f"file size {size} exceeds max_bytes {max_bytes}"}, nonce)
            return
        emit({"rc": 0, "data": {"size": size}}, nonce)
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


def load_libc():
    try:
        return ctypes.CDLL(None, use_errno=True)
    except OSError:
        return ctypes.CDLL("libc.so.6", use_errno=True)


def probe_punch_hole(target_dir="/tmp"):
    probe_dir = nearest_existing_dir(target_dir)
    try:
        libc = load_libc()
        fallocate_fn = libc.fallocate
        fallocate_fn.restype = ctypes.c_int
        with tempfile.NamedTemporaryFile(dir=probe_dir, prefix=".fibcolab_ph_", delete=True) as fh:
            fh.write(b"\x00" * 4096)
            fh.flush()
            rc = fallocate_fn(
                ctypes.c_int(fh.fileno()),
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
        libc = load_libc()
        syscall_fn = libc.syscall
        syscall_fn.restype = ctypes.c_long
        params = ctypes.create_string_buffer(120)
        fd = syscall_fn(ctypes.c_long(425), ctypes.c_uint(2), params)
        if fd >= 0:
            os.close(fd)
            return True
        return False
    except Exception:
        return False


def probe_o_direct(target_dir="/tmp"):
    o_direct = getattr(os, "O_DIRECT", 0)
    if o_direct == 0:
        return False
    probe_dir = nearest_existing_dir(target_dir)
    probe_path = os.path.join(probe_dir, f".fibcolab_odir_{os.getpid()}.tmp")
    fd = -1
    try:
        flags = os.O_WRONLY | os.O_CREAT | os.O_EXCL | o_direct
        if hasattr(os, "O_NOFOLLOW"):
            flags |= os.O_NOFOLLOW
        fd = os.open(probe_path, flags, 0o600)
        with mmap.mmap(-1, 4096) as mm:
            write_all(fd, mm)
        return True
    except OSError:
        return False
    finally:
        if fd >= 0:
            try:
                os.close(fd)
            except OSError:
                pass
        try:
            os.unlink(probe_path)
        except OSError:
            pass


def probe_meminfo():
    total, avail = 0, 0
    try:
        with open("/proc/meminfo", "r", encoding="utf-8") as fh:
            for line in fh:
                if line.startswith("MemTotal:"):
                    total = int(line.split()[1]) * 1024
                elif line.startswith("MemAvailable:"):
                    avail = int(line.split()[1]) * 1024
    except (OSError, ValueError):
        pass
    return total, avail


def unescape_mount_path(raw):
    return re.sub(r"\\([0-7]{3})", lambda m: chr(int(m.group(1), 8)), raw)


def probe_mount_fstype(probe_dir):
    try:
        real_dir = os.path.realpath(probe_dir)
        best_len = -1
        best_fs = ""
        with open("/proc/mounts", "r", encoding="utf-8", errors="replace") as fh:
            for line in fh:
                parts = line.split()
                if len(parts) < 3:
                    continue
                mnt = unescape_mount_path(parts[1])
                fstype = parts[2]
                mnt_norm = "/" if mnt == "/" else mnt.rstrip("/")
                if mnt_norm == "/":
                    matched = real_dir.startswith("/")
                else:
                    matched = real_dir == mnt_norm or real_dir.startswith(mnt_norm + "/")
                if matched and len(mnt_norm) >= best_len:
                    best_len = len(mnt_norm)
                    best_fs = fstype
        if best_fs:
            return best_fs
    except OSError:
        pass
    rc, out, _ = run_capture(["stat", "-f", "-c", "%T", probe_dir])
    if rc == 0:
        return out.strip()
    return ""


def probe_dir_fs(target_dir):
    probe_dir = nearest_existing_dir(target_dir)
    free_bytes = 0
    if os.path.isdir(probe_dir):
        try:
            st = os.statvfs(probe_dir)
            free_bytes = st.f_bavail * st.f_frsize
        except OSError:
            free_bytes = 0
    fs_type = probe_mount_fstype(probe_dir)
    return fs_type, free_bytes


def parse_mib_int(raw):
    s = raw.strip()
    if s.isdigit():
        return int(s)
    try:
        val = float(s)
        if val >= 0:
            return int(val)
    except ValueError:
        pass
    return 0


def find_nvcc():
    found = shutil.which("nvcc")
    if found:
        return found
    for cand in ("/usr/local/cuda-13.0/bin/nvcc", "/usr/local/cuda/bin/nvcc"):
        if os.path.isfile(cand) and os.access(cand, os.X_OK):
            return cand
    return ""


def op_probe(spec):
    work_dir = spec.get("work_dir") or "/tmp"
    if not isinstance(work_dir, str) or not work_dir.startswith("/") or ".." in work_dir.split("/") or "\x00" in work_dir:
        work_dir = "/tmp"

    nvcc_path = find_nvcc()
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
        with open("/proc/cpuinfo", "r", encoding="utf-8", errors="replace") as fh:
            for line in fh:
                if line.startswith("flags"):
                    _, val = line.split(":", 1)
                    flags.update(val.split())
                    break
    except OSError:
        pass

    dev_shm_bytes = 0
    if os.path.isdir("/dev/shm"):
        try:
            st = os.statvfs("/dev/shm")
            dev_shm_bytes = st.f_bavail * st.f_frsize
        except OSError:
            dev_shm_bytes = 0

    tmp_fs, tmp_free_bytes = probe_dir_fs("/tmp")
    work_fs, work_free_bytes = probe_dir_fs(work_dir)
    io_uring_ok = probe_io_uring()
    o_direct_ok = probe_o_direct(work_dir)
    if o_direct_ok and io_uring_ok:
        io_backend_mode = "io_uring_direct"
    elif o_direct_ok:
        io_backend_mode = "pread_pool_direct"
    else:
        io_backend_mode = "buffered_fadvise"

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
                vram_tot = parse_mib_int(parts[2])
                vram_free = parse_mib_int(parts[3])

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
        "io_uring_ok": io_uring_ok,
        "io_backend_mode": io_backend_mode,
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
    except FileNotFoundError:
        return None
    except OSError as exc:
        return f"lstat {path}: {exc}"

    if stat.S_ISLNK(st.st_mode):
        try:
            os.unlink(path)
            return None
        except OSError as exc:
            return f"unlink symlink {path}: {exc}"

    if stat.S_ISREG(st.st_mode):
        flags = os.O_WRONLY
        if hasattr(os, "O_NOFOLLOW"):
            flags |= os.O_NOFOLLOW
        fd = -1
        try:
            try:
                fd = os.open(path, flags)
            except PermissionError:
                st2 = os.lstat(path)
                if stat.S_ISLNK(st2.st_mode):
                    os.unlink(path)
                    return None
                os.chmod(path, 0o600)
                fd = os.open(path, flags)
            fst = os.fstat(fd)
            if stat.S_ISREG(fst.st_mode) and fst.st_size > 0:
                zero_chunk = b"\x00" * CHUNK_BYTES
                remaining = fst.st_size
                while remaining > 0:
                    step = min(CHUNK_BYTES, remaining)
                    write_all(fd, zero_chunk[:step])
                    remaining -= step
                os.fsync(fd)
        except OSError as exc:
            return f"shred {path}: {exc}"
        finally:
            if fd >= 0:
                try:
                    os.close(fd)
                except OSError:
                    pass
    try:
        os.unlink(path)
    except FileNotFoundError:
        return None
    except OSError as exc:
        return f"unlink {path}: {exc}"
    return None


def resolve_allowed_purge_bases(work_dir):
    bases = []
    for fixed in ("/tmp", "/dev/shm"):
        bases.append(os.path.realpath(fixed))
    if isinstance(work_dir, str) and work_dir:
        if work_dir.startswith("/") and ".." not in work_dir.split("/") and "\x00" not in work_dir:
            real_work = os.path.realpath(work_dir)
            if not is_forbidden_work_root(real_work):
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
    if os.path.islink(stripped):
        return False

    norm_path = os.path.normpath(stripped)
    if os.path.islink(norm_path):
        return False
    real_target = os.path.realpath(norm_path)
    shm_real = os.path.realpath("/dev/shm")
    if real_target != shm_real and not real_target.startswith(shm_real.rstrip("/") + "/"):
        if is_forbidden_work_root(real_target):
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
        if norm_path.startswith(prefix):
            lit_parts = [p for p in norm_path[len(prefix):].split("/") if p]
            if not lit_parts or not RUN_ID_RE.match(lit_parts[0]):
                return False
            if has_symlink_under_base(base, lit_parts):
                return False
        return True
    return False


def remove_tree_checked(target, errors_out):
    if not os.path.lexists(target):
        return
    if os.path.islink(target):
        errors_out.append(f"refused symlink purge target: {target}")
        return
    if not os.path.isdir(target):
        try:
            os.unlink(target)
        except OSError as exc:
            errors_out.append(f"unlink {target}: {exc}")
        return

    for root, dirs, files in os.walk(target, topdown=False, followlinks=False):
        for name in files:
            p = os.path.join(root, name)
            try:
                os.unlink(p)
            except PermissionError:
                try:
                    if not os.path.islink(root):
                        os.chmod(root, 0o700)
                    os.unlink(p)
                except OSError as exc:
                    errors_out.append(f"unlink {p}: {exc}")
            except OSError as exc:
                errors_out.append(f"unlink {p}: {exc}")
        for name in dirs:
            p = os.path.join(root, name)
            try:
                if os.path.islink(p):
                    os.unlink(p)
                else:
                    os.rmdir(p)
            except PermissionError:
                try:
                    if not os.path.islink(root):
                        os.chmod(root, 0o700)
                    if not os.path.islink(p):
                        os.chmod(p, 0o700)
                    os.rmdir(p)
                except OSError as exc:
                    errors_out.append(f"rmdir {p}: {exc}")
            except OSError as exc:
                errors_out.append(f"rmdir {p}: {exc}")
    try:
        os.rmdir(target)
    except FileNotFoundError:
        pass
    except OSError as exc:
        errors_out.append(f"rmdir {target}: {exc}")


def op_purge(spec):
    allowed_bases = resolve_allowed_purge_bases(spec.get("work_dir", ""))
    shred_dirs = spec.get("shred_dirs") or []
    dirs = spec.get("dirs") or []
    if not isinstance(shred_dirs, list) or not isinstance(dirs, list):
        return {"rc": 2, "error": "invalid purge directory list"}

    for d in list(shred_dirs) + list(dirs):
        if not is_allowed_purge_target(d, allowed_bases):
            return {"rc": 2, "error": f"purge path rejected: {d!r}"}

    errors_out = []
    for d in shred_dirs:
        if os.path.isdir(d) and not os.path.islink(d):
            for root, _, files in os.walk(d, followlinks=False):
                for name in files:
                    err = shred_file(os.path.join(root, name))
                    if err:
                        errors_out.append(err)
            remove_tree_checked(d, errors_out)
        elif os.path.lexists(d):
            err = shred_file(d)
            if err:
                errors_out.append(err)

    for d in dirs:
        if os.path.lexists(d):
            remove_tree_checked(d, errors_out)

    residual = 0
    for d in list(shred_dirs) + list(dirs):
        if os.path.lexists(d):
            residual += 1
    if errors_out or residual > 0:
        msg = "; ".join(errors_out) if errors_out else f"{residual} residual path(s) remain"
        return {"rc": 1, "residual_bytes": residual, "error": msg}
    return {"rc": 0, "residual_bytes": 0}


def load_spec():
    raw_b64 = os.environ.pop("FIBCOLAB_SPEC_B64", "")
    if raw_b64:
        if len(raw_b64) > MAX_SPEC_B64_BYTES:
            raise ValueError("FIBCOLAB_SPEC_B64 exceeds maximum allowed length")
        return json.loads(base64.b64decode(raw_b64.encode("ascii"), validate=True).decode("utf-8"))
    size = read_frame_length(sys.stdin.buffer, max_val=MAX_SPEC_BYTES)
    if size <= 0:
        raise ValueError("empty spec frame")
    raw = read_exact(sys.stdin.buffer, size)
    return json.loads(raw.decode("utf-8"))


def main():
    nonce = ""
    try:
        try:
            spec = load_spec()
        except Exception as exc:
            emit({"rc": 2, "error": f"invalid spec: {exc}"})
            return
        if not isinstance(spec, dict):
            emit({"rc": 2, "error": "spec must be a JSON object"})
            return
        raw_nonce = spec.get("nonce", "")
        if isinstance(raw_nonce, str) and NONCE_RE.match(raw_nonce):
            nonce = raw_nonce
        op = spec.get("op", "")
        if op == "exec":
            emit(op_exec(spec), nonce)
        elif op == "write_secret":
            emit(op_write_secret(spec), nonce)
        elif op == "probe":
            emit(op_probe(spec), nonce)
        elif op == "purge":
            emit(op_purge(spec), nonce)
        elif op == "upload_stream":
            emit(op_upload_stream(spec), nonce)
        elif op == "download_stream":
            op_download_stream(spec, nonce)
        else:
            emit({"rc": 2, "error": f"unknown op {op!r}"}, nonce)
    except Exception as exc:
        emit({"rc": 1, "error": f"unhandled agent error: {exc}"}, nonce)


if __name__ == "__main__":
    main()
