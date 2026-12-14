//go:build !windows

package sysinfo

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

func probeHostMemory() memStats {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return memStats{}
	}
	total, avail := parseProcMeminfo(data)
	isWSL2 := false
	if rel, rErr := os.ReadFile("/proc/sys/kernel/osrelease"); rErr == nil {
		low := strings.ToLower(string(rel))
		isWSL2 = strings.Contains(low, "microsoft") || strings.Contains(low, "wsl")
	}
	return memStats{
		totalBytes:     total,
		availableBytes: avail,
		isWSL2:         isWSL2,
	}
}

func probeCPUModel() string {
	data, err := os.ReadFile("/proc/cpuinfo")
	if err == nil {
		for line := range strings.SplitSeq(string(data), "\n") {
			k, v, ok := strings.Cut(line, ":")
			if ok && strings.TrimSpace(k) == "model name" {
				if name := strings.TrimSpace(v); name != "" {
					return name
				}
			}
		}
	}
	return "unknown-cpu"
}

func probeVolumeOS(path string) (volumeInfo, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = filepath.Clean(path)
	}
	existing := nearestExistingDir(abs)
	if existing == "" {
		existing = "."
	}
	var st syscall.Statfs_t
	if sErr := syscall.Statfs(existing, &st); sErr != nil {
		return volumeInfo{}, sErr
	}
	bsize := uint64(0)
	if st.Bsize > 0 {
		bsize = uint64(st.Bsize)
	}
	free := satMul64(st.Bavail, bsize)
	mount, fsType := findMountForPath(existing)
	return volumeInfo{
		FreeBytes:    free,
		FSType:       fsType,
		MountOrDrive: mount,
		IsFAT32:      isFAT32FSType(fsType),
	}, nil
}

func findMountForPath(abs string) (mountPoint, fsType string) {
	data, err := os.ReadFile("/proc/mounts")
	if err != nil {
		return "/", ""
	}
	return parseMountsForPath(abs, data)
}

func parseMountsForPath(abs string, data []byte) (mountPoint, fsType string) {
	bestLen := -1
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		mp := unescapeMountField(fields[1])
		fs := fields[2]
		if !pathUnderMount(abs, mp) {
			continue
		}
		if len(mp) > bestLen {
			bestLen = len(mp)
			mountPoint = mp
			fsType = fs
		}
	}
	if mountPoint == "" {
		return "/", fsType
	}
	return mountPoint, fsType
}

func pathUnderMount(abs, mp string) bool {
	if mp == "/" {
		return true
	}
	return abs == mp || strings.HasPrefix(abs, mp+"/")
}

func unescapeMountField(s string) string {
	return strings.ReplaceAll(s, `\040`, " ")
}
