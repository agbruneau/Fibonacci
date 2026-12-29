//go:build windows

package adapters

import (
	"errors"
	"fmt"
	"math"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"
)

const (
	winCreateNewProcessGroup         = 0x00000200
	winCtrlBreakEvent                = 1
	winJobObjectExtendedLimitClass   = 9
	winJobObjectLimitKillOnClose     = 0x00002000
	winProcessSetQuotaAndTerminate   = 0x0101
	winProcessQueryLimitedInfo       = 0x1000
	winProcessSetQuotaTerminateQuery = winProcessSetQuotaAndTerminate | winProcessQueryLimitedInfo
	winProcessStillActive            = 259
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

var (
	rootSupervisionOnce sync.Once
	rootSupervisionErr  error
	rootJobHandle       syscall.Handle
)

// InitProcessSupervision attaches the current process to a root Windows Job
// Object configured with JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE so descendants
// inherit crash cleanup on Windows 8+ nested jobs. The root handle is never
// closed while the process is alive because closing it terminates the caller.
func InitProcessSupervision() error {
	rootSupervisionOnce.Do(func() {
		job, err := newPreallocatedJobObject()
		if err != nil {
			rootSupervisionErr = err
			return
		}
		curProc, err := syscall.GetCurrentProcess()
		if err != nil {
			job.release()
			rootSupervisionErr = err
			return
		}
		r2, _, assignErr := procAssignProcessToJobObj.Call(uintptr(job.handle), uintptr(curProc))
		if r2 == 0 {
			job.release()
			rootSupervisionErr = assignErr
			return
		}
		rootJobHandle = job.handle
	})
	return rootSupervisionErr
}

func hasRootJobHandle() bool {
	return rootJobHandle != 0
}

type localJob struct {
	handle    syscall.Handle
	closeOnce sync.Once
	termOnce  sync.Once
}

func newPreallocatedJobObject() (*localJob, error) {
	jobHandle, _, createErr := procCreateJobObjectW.Call(0, 0)
	if jobHandle == 0 {
		return nil, createErr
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
		return nil, setErr
	}
	return &localJob{handle: syscall.Handle(jobHandle)}, nil
}

func (j *localJob) attach(pid int) error {
	if j == nil || j.handle == 0 {
		return errors.New("adapters: nil Windows job object")
	}
	if pid <= 0 || pid > math.MaxUint32 {
		return errors.New("adapters: invalid Windows process ID")
	}
	procHandle, openErr := syscall.OpenProcess(winProcessSetQuotaTerminateQuery, false, uint32(pid))
	if openErr != nil {
		return openErr
	}
	defer func() { _ = syscall.CloseHandle(procHandle) }()

	r2, _, assignErr := procAssignProcessToJobObj.Call(uintptr(j.handle), uintptr(procHandle))
	if r2 == 0 {
		return assignErr
	}
	var exitCode uint32
	if err := syscall.GetExitCodeProcess(procHandle, &exitCode); err != nil {
		return err
	}
	if exitCode != winProcessStillActive {
		return fmt.Errorf("adapters: process %d exited with code %d before job attach", pid, exitCode)
	}
	return nil
}

func (j *localJob) release() {
	if j == nil {
		return
	}
	j.closeOnce.Do(func() {
		if j.handle != 0 {
			_ = syscall.CloseHandle(j.handle)
		}
	})
}

func (j *localJob) terminate() {
	if j == nil {
		return
	}
	j.termOnce.Do(func() {
		if j.handle != 0 {
			_, _, _ = procTerminateJobObject.Call(uintptr(j.handle), 1)
		}
	})
	j.release()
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
