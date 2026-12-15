//go:build windows

package system

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

const (
	hkeyCurrentUser = uintptr(0x80000001)
	keySetValue     = 0x0002
	keyQueryValue   = 0x0001
	regSZ           = 1
	runKeyPath      = `Software\Microsoft\Windows\CurrentVersion\Run`
	appRegValueName = "SBTunnelGUI"
)

var (
	advapi32            = syscall.NewLazyDLL("advapi32.dll")
	procRegOpenKeyExW   = advapi32.NewProc("RegOpenKeyExW")
	procRegSetValueExW  = advapi32.NewProc("RegSetValueExW")
	procRegDeleteValueW = advapi32.NewProc("RegDeleteValueW")
	procRegQueryValueEx = advapi32.NewProc("RegQueryValueExW")
	procRegCloseKey     = advapi32.NewProc("RegCloseKey")
)

// SetAutoStart enables or disables Windows startup launch for the current user via HKCU\...\Run.
func SetAutoStart(enabled bool) error {
	keyPtr, err := syscall.UTF16PtrFromString(runKeyPath)
	if err != nil {
		return err
	}
	var hKey uintptr
	r, _, _ := procRegOpenKeyExW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(keyPtr)),
		0,
		keySetValue,
		uintptr(unsafe.Pointer(&hKey)),
	)
	if r != 0 {
		return fmt.Errorf("打开 Windows 启动项注册表失败 (code=%d)", r)
	}
	defer procRegCloseKey.Call(hKey)

	valNamePtr, err := syscall.UTF16PtrFromString(appRegValueName)
	if err != nil {
		return err
	}

	if !enabled {
		// ERROR_FILE_NOT_FOUND (2) is fine when already disabled.
		r, _, _ := procRegDeleteValueW.Call(hKey, uintptr(unsafe.Pointer(valNamePtr)))
		if r != 0 && r != 2 {
			return fmt.Errorf("移除开机自启失败 (code=%d)", r)
		}
		return nil
	}

	exePath, err := os.Executable()
	if err != nil {
		return err
	}
	quoted := `"` + exePath + `"`
	utf16Val, err := syscall.UTF16FromString(quoted)
	if err != nil {
		return err
	}
	byteLen := uint32(len(utf16Val) * 2)
	r, _, _ = procRegSetValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(valNamePtr)),
		0,
		regSZ,
		uintptr(unsafe.Pointer(&utf16Val[0])),
		uintptr(byteLen),
	)
	if r != 0 {
		return fmt.Errorf("写入开机自启注册表失败 (code=%d)", r)
	}
	return nil
}

// IsAutoStartEnabled checks whether the HKCU Run entry currently exists.
func IsAutoStartEnabled() bool {
	keyPtr, err := syscall.UTF16PtrFromString(runKeyPath)
	if err != nil {
		return false
	}
	var hKey uintptr
	r, _, _ := procRegOpenKeyExW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(keyPtr)),
		0,
		keyQueryValue,
		uintptr(unsafe.Pointer(&hKey)),
	)
	if r != 0 {
		return false
	}
	defer procRegCloseKey.Call(hKey)

	valNamePtr, err := syscall.UTF16PtrFromString(appRegValueName)
	if err != nil {
		return false
	}
	r, _, _ = procRegQueryValueEx.Call(
		hKey,
		uintptr(unsafe.Pointer(valNamePtr)),
		0,
		0,
		0,
		0,
	)
	return r == 0
}
