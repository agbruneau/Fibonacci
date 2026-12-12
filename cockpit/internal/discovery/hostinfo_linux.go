//go:build linux

package discovery

import (
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
)

func probeHostHardware() (cpuModel string, cpuCores int, ramGiB float64) {
	cpuCores = runtime.NumCPU()

	if data, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			k, v, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			key := strings.TrimSpace(k)
			if key == "model name" || key == "Model" || key == "Hardware" {
				if val := strings.TrimSpace(v); val != "" {
					cpuModel = val
					break
				}
			}
		}
	}

	if data, err := os.ReadFile("/proc/meminfo"); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if !strings.HasPrefix(line, "MemTotal:") {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				if kb, parseErr := strconv.ParseUint(fields[1], 10, 64); parseErr == nil && kb > 0 {
					bytes := float64(kb) * 1024.0
					ramGiB = math.Round((bytes/float64(1<<30))*100) / 100
				}
			}
			break
		}
	}

	return cpuModel, cpuCores, ramGiB
}
