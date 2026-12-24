//go:build windows

package adapters

import (
	"errors"
	"math"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"
)

const (
	winCreateNewProcessGroup       = 0x00000200
	winCtrlBreakEvent              = 1
	winJobObjectExtendedLimitClass = 9
	winJobObjectLimitKillOnClose   = 0x00002000
	winProcessSetQuotaAndTerminate = 0x0101
)

var (
	kernel32                    = syscall.NewLazyDLL("kernel32.dll")
	procCreateJobObjectW        = kernel32.NewProc("CreateJobObjectW")
	procSetInformationJobObject = kernel32.NewProc("SetInformationJobObject")
	procAssignProcessToJobObj   = kernel32.NewProc("AssignProcessToJobObject")
	procTerminateJobObject      = kernel32.NewProc("TerminateJobObject")
	procGenerateConsoleCtrlEvt  = kernel32.NewProc("GenerateConsoleCtrlEvent")
)

type winIOCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

type winJobObjectBasicLimitInfo struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
}

type winJobObjectExtendedLimitInfo struct {
	BasicLimitInformation winJobObjectBasicLimitInfo
	IOInfo                winIOCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

func configureLocalProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: winCreateNewProcessGroup,
	}
}

func configureColabProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: winCreateNewProcessGroup,
	}
}

func attachLocalJobObject(pid int) (terminate, release func(), err error) {
	if pid <= 0 || pid > math.MaxUint32 {
		return nil, nil, errors.New("adapters: invalid Windows process ID")
	}
	jobHandle, _, createErr := procCreateJobObjectW.Call(0, 0)
	if jobHandle == 0 {
		return nil, nil, createErr
	}
	var limitInfo winJobObjectExtendedLimitInfo
	limitInfo.BasicLimitInformation.LimitFlags = winJobObjectLimitKillOnClose
	r1, _, setErr := procSetInformationJobObject.Call(
		jobHandle,
		uintptr(winJobObjectExtendedLimitClass),
		uintptr(unsafe.Pointer(&limitInfo)),
		unsafe.Sizeof(limitInfo),
	)
	if r1 == 0 {
		_ = syscall.CloseHandle(syscall.Handle(jobHandle))
		return nil, nil, setErr
	}

	procHandle, openErr := syscall.OpenProcess(winProcessSetQuotaAndTerminate, false, uint32(pid))
	if openErr != nil {
		_ = syscall.CloseHandle(syscall.Handle(jobHandle))
		return nil, nil, openErr
	}
	r2, _, assignErr := procAssignProcessToJobObj.Call(jobHandle, uintptr(procHandle))
	_ = syscall.CloseHandle(procHandle)
	if r2 == 0 {
		_ = syscall.CloseHandle(syscall.Handle(jobHandle))
		return nil, nil, assignErr
	}

	var closeOnce sync.Once
	var termOnce sync.Once
	release = func() {
		closeOnce.Do(func() {
			_ = syscall.CloseHandle(syscall.Handle(jobHandle))
		})
	}
	terminate = func() {
		termOnce.Do(func() {
			_, _, _ = procTerminateJobObject.Call(jobHandle, 1)
		})
		release()
	}
	return terminate, release, nil
}

func signalColabBreak(pid int) error {
	if pid <= 0 || pid > math.MaxUint32 {
		return errors.New("adapters: invalid Windows process group ID")
	}
	r1, _, callErr := procGenerateConsoleCtrlEvt.Call(uintptr(winCtrlBreakEvent), uintptr(pid))
	if r1 == 0 {
		return callErr
	}
	return nil
}
