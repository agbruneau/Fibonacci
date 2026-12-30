//go:build windows

package cli

import (
	"math"
	"math/bits"
	"time"

	"golang.org/x/sys/windows"
)

const (
	windowsFiletimeFreq uint64 = 10_000_000
	nanosPerSecond      uint64 = 1_000_000_000
)

type clockStamp struct {
	ticks uint64
}

func nowStamp() clockStamp {
	var ft windows.Filetime
	windows.GetSystemTimePreciseAsFileTime(&ft)
	return clockStamp{
		ticks: uint64(ft.HighDateTime)<<32 | uint64(ft.LowDateTime),
	}
}

func (s clockStamp) since() time.Duration {
	now := nowStamp()
	if now.ticks <= s.ticks {
		return 0
	}
	delta := now.ticks - s.ticks
	hi, lo := bits.Mul64(delta, nanosPerSecond)
	q, _ := bits.Div64(hi, lo, windowsFiletimeFreq)
	if q > math.MaxInt64 {
		return math.MaxInt64
	}
	return time.Duration(q & math.MaxInt64)
}
