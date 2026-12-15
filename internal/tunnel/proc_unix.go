//go:build !windows

package tunnel

import (
	"os/exec"
	"syscall"
)

func configureHiddenProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
	}
}

type processGuard struct {
	pid int
}

func attachProcessGuard(pid int) *processGuard {
	return &processGuard{pid: pid}
}

func (g *processGuard) Terminate() {
	if g == nil || g.pid <= 0 {
		return
	}
	// Kill the entire process group on Unix systems.
	_ = syscall.Kill(-g.pid, syscall.SIGKILL)
}
