//go:build linux

package telemetry

import (
	"context"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
)

type hostSampler struct {
	mu        sync.Mutex
	hasPrev   bool
	prevIdle  uint64
	prevTotal uint64
}

func newHostSampler() *hostSampler {
	return &hostSampler{}
}

func (h *hostSampler) Sample(_ context.Context) (HostSample, error) {
	var sample HostSample

	// 1. CPU percentage from /proc/stat.
	if data, err := os.ReadFile("/proc/stat"); err == nil {
		if idle, total, ok := parseLinuxProcStat(string(data)); ok {
			h.mu.Lock()
			if h.hasPrev && total > h.prevTotal {
				dTotal := total - h.prevTotal
				dIdle := idle - h.prevIdle
				if dTotal >= dIdle {
					sample.CPUPct = 100.0 * float64(dTotal-dIdle) / float64(dTotal)
				}
			}
			h.prevIdle = idle
			h.prevTotal = total
			h.hasPrev = true
			h.mu.Unlock()
		}
	}

	// 2. RAM from /proc/meminfo.
	if data, err := os.ReadFile("/proc/meminfo"); err == nil {
		total, avail := parseLinuxMeminfo(string(data))
		if total > 0 {
			var used uint64
			if total >= avail {
				used = total - avail
			}
			sample.RAMUsedBytes = config.FormatUint64Decimal(used)
			sample.RAMTotalBytes = config.FormatUint64Decimal(total)
		}
	}

	return sample, nil
}

func parseLinuxProcStat(raw string) (idle, total uint64, ok bool) {
	for _, line := range strings.Split(raw, "\n") {
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			return 0, 0, false
		}
		var sum uint64
		var idleVal, iowaitVal uint64
		for i := 1; i < len(fields); i++ {
			v, err := strconv.ParseUint(fields[i], 10, 64)
			if err != nil {
				continue
			}
			sum += v
			if i == 4 {
				idleVal = v
			} else if i == 5 {
				iowaitVal = v
			}
		}
		return idleVal + iowaitVal, sum, true
	}
	return 0, 0, false
}

func parseLinuxMeminfo(raw string) (totalBytes, availBytes uint64) {
	var memFree, buffers, cached uint64
	var hasAvail bool
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		valKB, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			totalBytes = valKB * 1024
		case "MemAvailable:":
			availBytes = valKB * 1024
			hasAvail = true
		case "MemFree:":
			memFree = valKB * 1024
		case "Buffers:":
			buffers = valKB * 1024
		case "Cached:":
			cached = valKB * 1024
		}
	}
	if !hasAvail {
		availBytes = memFree + buffers + cached
	}
	return totalBytes, availBytes
}
