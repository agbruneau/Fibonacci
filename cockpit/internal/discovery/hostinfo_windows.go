//go:build windows

package discovery

import (
	"math"
	"os"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var (
	kernel32Disc             = syscall.NewLazyDLL("kernel32.dll")
	procGlobalMemoryStatusEx = kernel32Disc.NewProc("GlobalMemoryStatusEx")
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

func probeHostHardware() (cpuModel string, cpuCores int, ramGiB float64) {
	cpuCores = runtime.NumCPU()
	cpuModel = readWindowsCPUModel()
	if cpuModel == "" {
		cpuModel = strings.TrimSpace(os.Getenv("PROCESSOR_IDENTIFIER"))
	}

	var ms winMemoryStatusEx
	ms.Length = uint32(unsafe.Sizeof(ms))
	r1, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms)))
	if r1 != 0 && ms.TotalPhys > 0 {
		ramGiB = math.Round((float64(ms.TotalPhys)/float64(1<<30))*100) / 100
	}
	return cpuModel, cpuCores, ramGiB
}

func readWindowsCPUModel() string {
	subkey, err := syscall.UTF16PtrFromString(`HARDWARE\DESCRIPTION\System\CentralProcessor\0`)
	if err != nil {
		return ""
	}
	var handle syscall.Handle
	if err := syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, subkey, 0, syscall.KEY_READ, &handle); err != nil {
		return ""
	}
	defer func() { _ = syscall.RegCloseKey(handle) }()

	valName, err := syscall.UTF16PtrFromString("ProcessorNameString")
	if err != nil {
		return ""
	}
	var valType uint32
	var bufLen uint32
	if err := syscall.RegQueryValueEx(handle, valName, nil, &valType, nil, &bufLen); err != nil || bufLen == 0 || bufLen > 4096 {
		return ""
	}
	buf := make([]uint16, (bufLen+1)/2)
	if err := syscall.RegQueryValueEx(handle, valName, nil, &valType, (*byte)(unsafe.Pointer(&buf[0])), &bufLen); err != nil {
		return ""
	}
	return strings.TrimSpace(syscall.UTF16ToString(buf))
}
