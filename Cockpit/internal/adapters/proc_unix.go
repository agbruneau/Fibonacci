//go:build !windows

package adapters

import (
	"errors"
	"os/exec"
	"sync"
	"syscall"
)

func configureLocalProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
	}
}

func configureColabProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
	}
}

func attachLocalJobObject(pid int) (terminate, release func(), err error) {
	if pid <= 0 {
		return nil, nil, errors.New("adapters: invalid POSIX process ID")
	}
	var termOnce sync.Once
	terminate = func() {
		termOnce.Do(func() {
			_ = syscall.Kill(-pid, syscall.SIGKILL)
		})
	}
	release = func() {}
	return terminate, release, nil
}

func signalColabBreak(pid int) error {
	if pid <= 0 {
		return errors.New("adapters: invalid POSIX process group ID")
	}
	return syscall.Kill(-pid, syscall.SIGINT)
}
