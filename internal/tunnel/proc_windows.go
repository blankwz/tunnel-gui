//go:build windows

package tunnel

import (
	"fmt"
	"os/exec"
	"syscall"
	"unsafe"
)

const (
	createNoWindow                 = 0x08000000
	jobObjectExtendedLimitInfo     = 9
	jobObjectLimitKillOnJobClose   = 0x00002000
	processSetQuota                = 0x0100
	processTerminate               = 0x0001
)

var (
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	procCreateJobObjectW     = kernel32.NewProc("CreateJobObjectW")
	procSetInfoJobObject     = kernel32.NewProc("SetInformationJobObject")
	procAssignProcToJob      = kernel32.NewProc("AssignProcessToJobObject")
	procOpenProcess          = kernel32.NewProc("OpenProcess")
	procCloseHandle          = kernel32.NewProc("CloseHandle")
)

type ioCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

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

type jobObjectExtendedLimitInformation struct {
	BasicLimitInformation jobObjectBasicLimitInformation
	IoInfo                ioCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

// configureHiddenProcess prevents Windows from spawning a black CMD console window.
func configureHiddenProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
}

// processGuard binds a child PID to a Windows Job Object configured with
// JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE so the OS automatically terminates
// cloudflared.exe even if the parent GUI crashes unexpectedly.
type processGuard struct {
	jobHandle syscall.Handle
	pid       int
}

func attachProcessGuard(pid int) *processGuard {
	g := &processGuard{pid: pid}
	job, _, _ := procCreateJobObjectW.Call(0, 0)
	if job == 0 {
		return g
	}

	var info jobObjectExtendedLimitInformation
	info.BasicLimitInformation.LimitFlags = jobObjectLimitKillOnJobClose

	ok, _, _ := procSetInfoJobObject.Call(
		job,
		jobObjectExtendedLimitInfo,
		uintptr(unsafe.Pointer(&info)),
		unsafe.Sizeof(info),
	)
	if ok == 0 {
		_, _, _ = procCloseHandle.Call(job)
		return g
	}

	hProc, _, _ := procOpenProcess.Call(processSetQuota|processTerminate, 0, uintptr(pid))
	if hProc == 0 {
		_, _, _ = procCloseHandle.Call(job)
		return g
	}
	defer procCloseHandle.Call(hProc)

	assigned, _, _ := procAssignProcToJob.Call(job, hProc)
	if assigned == 0 {
		_, _, _ = procCloseHandle.Call(job)
		return g
	}

	g.jobHandle = syscall.Handle(job)
	return g
}

// Terminate forcefully terminates the entire child process tree via both
// Windows Job Object closure and taskkill /F /T fallback.
func (g *processGuard) Terminate() {
	if g == nil {
		return
	}
	if g.jobHandle != 0 {
		_, _, _ = procCloseHandle.Call(uintptr(g.jobHandle))
		g.jobHandle = 0
	}
	if g.pid > 0 {
		killCmd := exec.Command("taskkill", "/F", "/T", "/PID", fmt.Sprintf("%d", g.pid))
		killCmd.SysProcAttr = &syscall.SysProcAttr{
			HideWindow:    true,
			CreationFlags: createNoWindow,
		}
		_ = killCmd.Run()
	}
}
