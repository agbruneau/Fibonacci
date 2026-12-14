//go:build windows

package sysinfo

import (
	"errors"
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

func probeHostMemory() memStats {
	var ms winMemoryStatusEx
	ms.Length = uint32(unsafe.Sizeof(ms))
	r1, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms)))
	if r1 == 0 {
		return memStats{}
	}
	return memStats{
		totalBytes:     ms.TotalPhys,
		availableBytes: ms.AvailPhys,
	}
}

func probeCPUModel() string {
	subKey, err := syscall.UTF16PtrFromString(`HARDWARE\DESCRIPTION\System\CentralProcessor\0`)
	if err == nil {
		var hKey syscall.Handle
		if oErr := syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, subKey, 0, syscall.KEY_READ, &hKey); oErr == nil {
			defer func() { _ = syscall.RegCloseKey(hKey) }()
			valName, vErr := syscall.UTF16PtrFromString("ProcessorNameString")
			if vErr == nil {
				var typ uint32
				var buf [256]uint16
				bufLen := uint32(len(buf) * 2)
				if qErr := syscall.RegQueryValueEx(hKey, valName, nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &bufLen); qErr == nil && bufLen >= 2 {
					nWords := int(bufLen / 2)
					if nWords > len(buf) {
						nWords = len(buf)
					}
					if name := strings.TrimSpace(syscall.UTF16ToString(buf[:nWords])); name != "" {
						return name
					}
				}
			}
		}
	}
	if env := strings.TrimSpace(os.Getenv("PROCESSOR_IDENTIFIER")); env != "" {
		return env
	}
	return "unknown-cpu"
}

func probeVolumeOS(path string) (volumeInfo, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = filepath.Clean(path)
	}
	vol := filepath.VolumeName(abs)
	existing := nearestExistingDir(abs)
	if existing == "" && vol != "" {
		existing = vol + `\`
	}
	if existing == "" {
		existing = "."
	}

	ptr, pErr := syscall.UTF16PtrFromString(existing)
	if pErr != nil {
		return volumeInfo{}, pErr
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
			return volumeInfo{MountOrDrive: vol}, callErr
		}
		return volumeInfo{MountOrDrive: vol}, errors.New("GetDiskFreeSpaceExW failed")
	}

	fsType := queryVolumeFSType(vol, existing)
	return volumeInfo{
		FreeBytes:    freeBytesAvail,
		FSType:       fsType,
		MountOrDrive: vol,
		IsFAT32:      isFAT32FSType(fsType),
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
