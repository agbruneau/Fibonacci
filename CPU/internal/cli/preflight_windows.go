//go:build windows

package cli

import (
	"context"
	"math"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

const windowsLazyCIMThreshold uint64 = 4 << 30

func defaultHostAvailableMemory(estTotalBytes uint64) (uint64, error) {
	var goLimit uint64
	if limit := debug.SetMemoryLimit(-1); limit > 0 && limit < math.MaxInt64 {
		goLimit = uint64(limit & math.MaxInt64)
	}
	if estTotalBytes < windowsLazyCIMThreshold {
		return goLimit, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(
		ctx,
		"powershell.exe",
		"-NoProfile",
		"-NonInteractive",
		"-Command",
		"$m = Get-CimInstance Win32_OperatingSystem -Property FreePhysicalMemory,TotalVisibleMemorySize; if ($m.FreePhysicalMemory -gt 0) { $m.FreePhysicalMemory } else { $m.TotalVisibleMemorySize }",
	)
	out, err := cmd.Output()
	if err != nil {
		return goLimit, nil
	}
	kib, err := strconv.ParseUint(strings.TrimSpace(string(out)), 10, 64)
	if err != nil {
		return goLimit, nil
	}
	var avail uint64
	if kib > math.MaxUint64/1024 {
		avail = math.MaxUint64
	} else {
		avail = kib * 1024
	}
	if goLimit > 0 && goLimit < avail {
		return goLimit, nil
	}
	return avail, nil
}

func defaultAvailableDiskSpace(dir string) (uint64, error) {
	ptr, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var freeBytesAvail uint64
	if err := windows.GetDiskFreeSpaceEx(ptr, &freeBytesAvail, nil, nil); err != nil {
		return 0, err
	}
	return freeBytesAvail, nil
}

func defaultSameVolume(dirA, dirB string) bool {
	volA := filepath.VolumeName(dirA)
	volB := filepath.VolumeName(dirB)
	if volA != "" && volB != "" {
		return strings.EqualFold(volA, volB)
	}
	return strings.EqualFold(dirA, dirB)
}
