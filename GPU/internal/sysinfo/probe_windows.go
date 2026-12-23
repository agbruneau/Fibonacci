//go:build windows

package sysinfo

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	procGlobalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")
	procGetDiskFreeSpaceExW  = kernel32.NewProc("GetDiskFreeSpaceExW")
	procGetVolumeInfoW       = kernel32.NewProc("GetVolumeInformationW")
)

type winMemoryStatusEx struct {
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

func probeRAMOS() (totalBytes, availBytes uint64, err error) {
	var ms winMemoryStatusEx
	ms.Length = uint32(unsafe.Sizeof(ms))
	r1, _, callErr := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms)))
	if r1 == 0 {
		if callErr != nil && !errors.Is(callErr, syscall.Errno(0)) {
			return 0, 0, callErr
		}
		return 0, 0, errors.New("GlobalMemoryStatusEx failed")
	}
	if ms.TotalPhys == 0 {
		return 0, 0, errors.New("GlobalMemoryStatusEx returned 0 total memory")
	}
	return ms.TotalPhys, ms.AvailPhys, nil
}

func probeVolumeOS(path string) (volumeProbeResult, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = filepath.Clean(path)
	}
	existing, aErr := resolveExistingAncestry(abs, os.Stat)
	if aErr != nil {
		return volumeProbeResult{}, aErr
	}

	ptr, pErr := syscall.UTF16PtrFromString(existing)
	if pErr != nil {
		return volumeProbeResult{}, pErr
	}
	var freeBytesAvail, totalBytes, totalFree uint64
	r1, _, callErr := procGetDiskFreeSpaceExW.Call(
		uintptr(unsafe.Pointer(ptr)),
		uintptr(unsafe.Pointer(&freeBytesAvail)),
		uintptr(unsafe.Pointer(&totalBytes)),
		uintptr(unsafe.Pointer(&totalFree)),
	)
	if r1 == 0 {
		if callErr != nil && !errors.Is(callErr, syscall.Errno(0)) {
			return volumeProbeResult{}, fmt.Errorf("%w: GetDiskFreeSpaceExW(%s): %w", ErrInsufficientDiskBudget, existing, callErr)
		}
		return volumeProbeResult{}, fmt.Errorf("%w: GetDiskFreeSpaceExW(%s) failed", ErrInsufficientDiskBudget, existing)
	}
	if freeBytesAvail == 0 {
		return volumeProbeResult{}, fmt.Errorf("%w: volume %q reported 0 free bytes", ErrInsufficientDiskBudget, existing)
	}

	vol := filepath.VolumeName(existing)
	fsType := queryVolumeFSType(vol, existing)
	return volumeProbeResult{
		fsType:       fsType,
		diskFree:     freeBytesAvail,
		resolvedPath: existing,
	}, nil
}

func queryVolumeFSType(vol, fallbackDir string) string {
	root := fallbackDir
	if vol != "" {
		root = vol + `\`
	}
	rootPtr, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return ""
	}
	var fsNameBuf [64]uint16
	r1, _, _ := procGetVolumeInfoW.Call(
		uintptr(unsafe.Pointer(rootPtr)),
		0,
		0,
		0,
		0,
		0,
		uintptr(unsafe.Pointer(&fsNameBuf[0])),
		uintptr(len(fsNameBuf)),
	)
	if r1 == 0 {
		return ""
	}
	return strings.TrimSpace(syscall.UTF16ToString(fsNameBuf[:]))
}
