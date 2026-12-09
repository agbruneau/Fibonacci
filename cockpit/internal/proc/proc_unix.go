//go:build !windows

package proc

import (
	"errors"
	"os/exec"
	"syscall"
	"time"
)

type processControl struct {
	cmd  *exec.Cmd
	pgid int
}

func configureProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
	}
}

func attachProcessControl(cmd *exec.Cmd) *processControl {
	pc := &processControl{cmd: cmd}
	if cmd != nil && cmd.Process != nil {
		pc.pgid = cmd.Process.Pid
	}
	return pc
}

func (pc *processControl) terminate(grace time.Duration, doneCh <-chan struct{}) {
	if pc == nil {
		return
	}
	if pc.pgid > 0 {
		_ = syscall.Kill(-pc.pgid, syscall.SIGINT)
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
	if pc.pgid > 0 {
		_ = syscall.Kill(-pc.pgid, syscall.SIGKILL)
	}
	if pc.cmd != nil && pc.cmd.Process != nil {
		_ = pc.cmd.Process.Kill()
	}
}

func (pc *processControl) close() {}

func isProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
