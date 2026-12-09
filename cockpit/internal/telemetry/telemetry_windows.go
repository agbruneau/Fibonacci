//go:build windows

package telemetry

import (
	"context"
	"sync"
	"syscall"
	"unsafe"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
)

var (
	kernel32Tel              = syscall.NewLazyDLL("kernel32.dll")
	procGetSystemTimes       = kernel32Tel.NewProc("GetSystemTimes")
	procGlobalMemoryStatusEx = kernel32Tel.NewProc("GlobalMemoryStatusEx")
)

type winFileTime struct {
	LowDateTime  uint32
	HighDateTime uint32
}

func (ft winFileTime) uint64() uint64 {
	return (uint64(ft.HighDateTime) << 32) | uint64(ft.LowDateTime)
}

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

type hostSampler struct {
	mu         sync.Mutex
	hasPrev    bool
	prevIdle   uint64
	prevKernel uint64
	prevUser   uint64
}

func newHostSampler() *hostSampler {
	return &hostSampler{}
}

func (h *hostSampler) Sample(_ context.Context) (HostSample, error) {
	var sample HostSample

	// 1. CPU percentage from GetSystemTimes delta.
	var idleFT, kernelFT, userFT winFileTime
	r1, _, _ := procGetSystemTimes.Call(
		uintptr(unsafe.Pointer(&idleFT)),
		uintptr(unsafe.Pointer(&kernelFT)),
		uintptr(unsafe.Pointer(&userFT)),
	)
	if r1 != 0 {
		idle := idleFT.uint64()
		kernel := kernelFT.uint64()
		user := userFT.uint64()

		h.mu.Lock()
		if h.hasPrev {
			dIdle := idle - h.prevIdle
			dKernel := kernel - h.prevKernel
			dUser := user - h.prevUser
			total := dKernel + dUser
			if total > 0 && total >= dIdle {
				sample.CPUPct = 100.0 * float64(total-dIdle) / float64(total)
			}
		}
		h.prevIdle = idle
		h.prevKernel = kernel
		h.prevUser = user
		h.hasPrev = true
		h.mu.Unlock()
	}

	// 2. Host RAM from GlobalMemoryStatusEx.
	var ms memoryStatusEx
	ms.Length = uint32(unsafe.Sizeof(ms))
	r2, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms)))
	if r2 != 0 && ms.TotalPhys >= ms.AvailPhys {
		used := ms.TotalPhys - ms.AvailPhys
		sample.RAMUsedBytes = config.FormatUint64Decimal(used)
		sample.RAMTotalBytes = config.FormatUint64Decimal(ms.TotalPhys)
	}

	return sample, nil
}
