//go:build linux

package sysinfo

import (
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
)

// sysIOUringSetup is Linux __NR_io_uring_setup (425 on both amd64 and arm64).
const sysIOUringSetup uintptr = 425

var ioProbeSeq atomic.Uint64

func probeIOBackendOS(spillDir string) string {
	oDirectOK := probeODirectInDir(spillDir)
	sysctlDisabled := 0
	if raw, err := os.ReadFile("/proc/sys/kernel/io_uring_disabled"); err == nil {
		sysctlDisabled = parseIoUringDisabledSysctl(raw)
	}
	_, _, errno := syscall.RawSyscall(sysIOUringSetup, 0, 0, 0)
	uringBlocked := errno == syscall.ENOSYS || errno == syscall.EPERM || errno == syscall.EACCES
	return resolveIOBackendMode(oDirectOK, sysctlDisabled, os.Geteuid() == 0, uringBlocked)
}

func probeODirectInDir(spillDir string) bool {
	if spillDir == "" {
		return false
	}
	dir, err := resolveExistingAncestry(spillDir, os.Stat)
	if err != nil {
		return false
	}
	seq := ioProbeSeq.Add(1)
	probePath := filepath.Join(dir, fmt.Sprintf(".fibtitan_io_probe_%d_%d.tmp", os.Getpid(), seq))
	flags := syscall.O_RDWR | syscall.O_CREAT | syscall.O_EXCL | syscall.O_CLOEXEC | syscall.O_DIRECT
	fd, openErr := syscall.Open(probePath, flags, 0o600)
	if openErr != nil {
		return false
	}
	_ = syscall.Close(fd)
	_ = os.Remove(probePath)
	return true
}
