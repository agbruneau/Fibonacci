//go:build darwin

package cli

import (
	"math"

	"golang.org/x/sys/unix"
)

func defaultHostAvailableMemory(_ uint64) (uint64, error) {
	return unix.SysctlUint64("hw.memsize")
}

func defaultAvailableDiskSpace(dir string) (uint64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, err
	}
	if st.Bsize <= 0 {
		return 0, nil
	}
	bsize := uint64(st.Bsize)
	if st.Bavail > math.MaxUint64/bsize {
		return math.MaxUint64, nil
	}
	return st.Bavail * bsize, nil
}

func defaultSameVolume(dirA, dirB string) bool {
	var sA, sB unix.Stat_t
	if errA := unix.Stat(dirA, &sA); errA == nil {
		if errB := unix.Stat(dirB, &sB); errB == nil {
			return sA.Dev == sB.Dev
		}
	}
	return dirA == dirB
}
