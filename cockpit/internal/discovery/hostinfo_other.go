//go:build !windows && !linux && !darwin

package discovery

import "runtime"

func probeHostHardware() (cpuModel string, cpuCores int, ramGiB float64) {
	return "", runtime.NumCPU(), 0
}
