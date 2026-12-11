//go:build windows

package proc

import (
	"errors"
	"log/slog"
	"os/exec"
	"syscall"
	"time"
	"unsafe"
)

const (
	createNewProcessGroup           = 0x00000200
	ctrlBreakEvent                  = 1
	jobObjectExtendedLimitInfoClass = 9
	jobObjectLimitKillOnJobClose    = 0x00002000
	processSetQuota                 = 0x0100
	processTerminate                = 0x0001
	processQueryLimitedInformation  = 0x1000
	stillActiveExitCode             = 259
)

var (
	kernel32DLL                  = syscall.NewLazyDLL("kernel32.dll")
	procCreateJobObjectW         = kernel32DLL.NewProc("CreateJobObjectW")
	procSetInformationJobObject  = kernel32DLL.NewProc("SetInformationJobObject")
	procAssignProcessToJobObject = kernel32DLL.NewProc("AssignProcessToJobObject")
	procTerminateJobObject       = kernel32DLL.NewProc("TerminateJobObject")
	procGenerateConsoleCtrlEvent = kernel32DLL.NewProc("GenerateConsoleCtrlEvent")
	procOpenProcess              = kernel32DLL.NewProc("OpenProcess")
	procGetExitCodeProcess       = kernel32DLL.NewProc("GetExitCodeProcess")
	procCloseHandle              = kernel32DLL.NewProc("CloseHandle")
)

type jobObjectBasicLimitInformation struct {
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

type ioCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

type jobObjectExtendedLimitInformation struct {
	BasicLimitInformation jobObjectBasicLimitInformation
	IoInfo                ioCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

type processControl struct {
	cmd *exec.Cmd
	job uintptr
	pid uint32
}

func configureProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNewProcessGroup,
	}
}

func attachProcessControl(cmd *exec.Cmd) *processControl {
	pc := &processControl{cmd: cmd}
	if cmd == nil || cmd.Process == nil {
		return pc
	}
	pc.pid = uint32(cmd.Process.Pid)

	jobHandle, _, _ := procCreateJobObjectW.Call(0, 0)
	if jobHandle == 0 {
		return pc
	}

	var info jobObjectExtendedLimitInformation
	info.BasicLimitInformation.LimitFlags = jobObjectLimitKillOnJobClose
	r1, _, _ := procSetInformationJobObject.Call(
		jobHandle,
		uintptr(jobObjectExtendedLimitInfoClass),
		uintptr(unsafe.Pointer(&info)),
		unsafe.Sizeof(info),
	)
	if r1 == 0 {
		_, _, _ = procCloseHandle.Call(jobHandle)
		return pc
	}

	procHandle, _, _ := procOpenProcess.Call(
		uintptr(processSetQuota|processTerminate),
		0,
		uintptr(pc.pid),
	)
	if procHandle == 0 {
		_, _, _ = procCloseHandle.Call(jobHandle)
		return pc
	}
	defer func() { _, _, _ = procCloseHandle.Call(procHandle) }()

	r2, _, _ := procAssignProcessToJobObject.Call(jobHandle, procHandle)
	if r2 == 0 {
		_, _, _ = procCloseHandle.Call(jobHandle)
		return pc
	}

	pc.job = jobHandle
	return pc
}

// sendCtrlBreak is a package-internal seam for deterministic Windows CTRL_BREAK_EVENT error tests.
var sendCtrlBreak = generateConsoleCtrlBreak

func generateConsoleCtrlBreak(pid uint32) error {
	r1, _, callErr := procGenerateConsoleCtrlEvent.Call(uintptr(ctrlBreakEvent), uintptr(pid))
	if r1 != 0 {
		return nil
	}
	if callErr != nil && callErr != syscall.Errno(0) {
		return callErr
	}
	return errors.New("GenerateConsoleCtrlEvent failed")
}

func (pc *processControl) terminate(grace time.Duration, doneCh <-chan struct{}) {
	if pc == nil {
		return
	}
	if pc.pid > 0 {
		if err := sendCtrlBreak(pc.pid); err != nil {
			select {
			case <-doneCh:
				return
			default:
			}
			if isProcessAlive(int(pc.pid)) {
				slog.Warn("proc: GenerateConsoleCtrlEvent failed; falling back to immediate process tree termination",
					"pid", pc.pid,
					"err", err,
				)
				pc.forceKill()
			}
			return
		}
	}
	timer := time.NewTimer(grace)
	select {
	case <-doneCh:
		timer.Stop()
		return
	case <-timer.C:
	}
	pc.forceKill()
}

func (pc *processControl) forceKill() {
	if pc == nil {
		return
	}
	if pc.job != 0 {
		_, _, _ = procTerminateJobObject.Call(pc.job, 1)
	}
	if pc.cmd != nil && pc.cmd.Process != nil {
		_ = pc.cmd.Process.Kill()
	}
}

func (pc *processControl) close() {
	if pc == nil || pc.job == 0 {
		return
	}
	_, _, _ = procCloseHandle.Call(pc.job)
	pc.job = 0
}

func isProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, _, _ := procOpenProcess.Call(uintptr(processQueryLimitedInformation), 0, uintptr(uint32(pid)))
	if h == 0 {
		return false
	}
	defer func() { _, _, _ = procCloseHandle.Call(h) }()

	var code uint32
	r1, _, _ := procGetExitCodeProcess.Call(h, uintptr(unsafe.Pointer(&code)))
	if r1 == 0 {
		return false
	}
	return code == stillActiveExitCode
}
