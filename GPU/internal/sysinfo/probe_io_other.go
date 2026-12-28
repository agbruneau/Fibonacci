//go:build !linux

package sysinfo

func probeIOBackendOS(_ string) string {
	return IOBackendBufferedFadvise
}
