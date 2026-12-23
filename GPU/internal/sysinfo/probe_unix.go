//go:build unix

package sysinfo

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

func probeRAMOS() (totalBytes, availBytes uint64, err error) {
	data, rErr := os.ReadFile("/proc/meminfo")
	if rErr != nil {
		return 0, 0, fmt.Errorf("read /proc/meminfo: %w", rErr)
	}
	return parseProcMeminfo(data)
}

func probeVolumeOS(path string) (volumeProbeResult, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = filepath.Clean(path)
	}
	existing, aErr := resolveExistingAncestry(abs, os.Stat)
	if aErr != nil {
		return volumeProbeResult{}, aErr
	}

	var fsType string
	if mounts, mErr := os.ReadFile("/proc/mounts"); mErr == nil {
		_, fsType = parseMountsForPath(existing, mounts)
	}

	isWSL2 := false
	if ver, vErr := os.ReadFile("/proc/version"); vErr == nil {
		isWSL2 = isWSL2KernelVersion(ver)
	}

	diskFree, mntCFree, dErr := resolveWSL2DiskFree(existing, fsType, isWSL2, statfsFreeBytes)
	if dErr != nil {
		return volumeProbeResult{}, dErr
	}
	return volumeProbeResult{
		fsType:       fsType,
		diskFree:     diskFree,
		isWSL2:       isWSL2,
		wslMntCFree:  mntCFree,
		resolvedPath: existing,
	}, nil
}

func statfsFreeBytes(path string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, err
	}
	if st.Bsize <= 0 {
		return 0, fmt.Errorf("statfs(%s) returned non-positive block size %d", path, st.Bsize)
	}
	return satMul64(st.Bavail, uint64(st.Bsize)), nil
}
