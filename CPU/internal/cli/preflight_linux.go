//go:build linux

package cli

import (
	"bufio"
	"math"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

func defaultHostAvailableMemory(_ uint64) (uint64, error) {
	root, err := os.OpenRoot("/proc")
	if err != nil {
		return 0, err
	}
	defer func() { _ = root.Close() }()

	f, err := root.Open("meminfo")
	if err != nil {
		return 0, err
	}
	defer func() { _ = f.Close() }()

	var memAvail, memTotal uint64
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "MemAvailable:"):
			if v, ok := parseProcMeminfoKiB(line); ok {
				memAvail = v
			}
		case strings.HasPrefix(line, "MemTotal:"):
			if v, ok := parseProcMeminfoKiB(line); ok {
				memTotal = v
			}
		}
		if memAvail > 0 {
			return memAvail, nil
		}
	}
	if err := sc.Err(); err != nil {
		return 0, err
	}
	return memTotal, nil
}

func parseProcMeminfoKiB(line string) (uint64, bool) {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return 0, false
	}
	kib, err := strconv.ParseUint(fields[1], 10, 64)
	if err != nil {
		return 0, false
	}
	if kib > math.MaxUint64/1024 {
		return math.MaxUint64, true
	}
	return kib * 1024, true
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
