//go:build windows

package clock

import "golang.org/x/sys/windows"

// frequency is 10 MHz (100 ns ticks), the resolution of Windows FILETIME
// returned by GetSystemTimePreciseAsFileTime (QPC-interpolated, zero unsafe).
const frequency uint64 = 10_000_000

func ticks() int64 {
	var ft windows.Filetime
	windows.GetSystemTimePreciseAsFileTime(&ft)
	return int64(ft.HighDateTime)<<32 | int64(ft.LowDateTime)
}
