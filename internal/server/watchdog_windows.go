//go:build windows

package server

import (
	"syscall"
	"unsafe"
)

const (
	processQueryLimitedInformation = 0x1000
	stillActive                    = 259
)

var (
	kernel32Watchdog    = syscall.NewLazyDLL("kernel32.dll")
	procOpenProcessWD   = kernel32Watchdog.NewProc("OpenProcess")
	procGetExitCodeWD   = kernel32Watchdog.NewProc("GetExitCodeProcess")
	procCloseHandleWD   = kernel32Watchdog.NewProc("CloseHandle")
)

func isProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, _, _ := procOpenProcessWD.Call(processQueryLimitedInformation, 0, uintptr(pid))
	if h == 0 {
		return false
	}
	defer procCloseHandleWD.Call(h)
	var code uint32
	ok, _, _ := procGetExitCodeWD.Call(h, uintptr(unsafe.Pointer(&code)))
	if ok == 0 {
		return false
	}
	return code == stillActive
}
