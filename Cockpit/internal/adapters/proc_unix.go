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

// InitProcessSupervision is a no-op on POSIX where process groups provide isolation.
func InitProcessSupervision() error {
	return nil
}

type localJob struct {
	pid      int
	termOnce sync.Once
}

func newPreallocatedJobObject() (*localJob, error) {
	return &localJob{}, nil
}

func (j *localJob) attach(pid int) error {
	if pid <= 0 {
		return errors.New("adapters: invalid POSIX process ID")
	}
	j.pid = pid
	return nil
}

func (j *localJob) terminate() {
	if j == nil || j.pid <= 0 {
		return
	}
	j.termOnce.Do(func() {
		_ = syscall.Kill(-j.pid, syscall.SIGKILL)
	})
}

func (j *localJob) release() {}

func signalColabBreak(pid int) error {
	if pid <= 0 {
		return errors.New("adapters: invalid POSIX process group ID")
	}
	return syscall.Kill(-pid, syscall.SIGINT)
}
