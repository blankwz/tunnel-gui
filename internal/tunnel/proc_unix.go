//go:build !windows

package tunnel

import (
	"os/exec"
	"syscall"
	"time"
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
	// Send SIGTERM first so cloudflared can gracefully unregister its edge session.
	_ = syscall.Kill(-g.pid, syscall.SIGTERM)

	deadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(-g.pid, 0); err != nil {
			return // process group already exited
		}
		time.Sleep(50 * time.Millisecond)
	}
	// Force kill remaining processes in the group if graceful shutdown timed out.
	_ = syscall.Kill(-g.pid, syscall.SIGKILL)
}
