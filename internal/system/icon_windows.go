//go:build windows

package system

import (
	"encoding/binary"
	"os"
	"syscall"
	"unsafe"
)

const (
	wmSetIcon      = 0x0080
	iconSmall      = 0
	iconBig        = 1
	lrDefaultColor = 0x00000000
	gclHIcon       = ^uintptr(13) // -14 (GCLP_HICON)
	gclHIconSm     = ^uintptr(33) // -34 (GCLP_HICONSM)
	gwOwner        = 4
)

var (
	procEnumWindows              = user32.NewProc("EnumWindows")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procGetWindow                = user32.NewProc("GetWindow")
	procGetWindowTextLengthW     = user32.NewProc("GetWindowTextLengthW")
	procSendMessageW             = user32.NewProc("SendMessageW")
	procSetClassLongPtrW         = user32.NewProc("SetClassLongPtrW")
	procCreateIconFromResourceEx = user32.NewProc("CreateIconFromResourceEx")
)

// CreateIconFromICO parses a standard Windows .ico byte slice and creates an HICON
// for the requested target size (e.g. 16, 32, 48, 256).
func CreateIconFromICO(icoData []byte, desiredSize int) uintptr {
	if len(icoData) < 6 {
		return 0
	}
	if binary.LittleEndian.Uint16(icoData[0:2]) != 0 || binary.LittleEndian.Uint16(icoData[2:4]) != 1 {
		return 0
	}
	count := int(binary.LittleEndian.Uint16(icoData[4:6]))
	if count == 0 || len(icoData) < 6+count*16 {
		return 0
	}

	bestIdx := -1
	bestDiff := 1 << 30
	for i := 0; i < count; i++ {
		off := 6 + i*16
		w := int(icoData[off])
		if w == 0 {
			w = 256
		}
		diff := w - desiredSize
		if diff < 0 {
			diff = -diff
		}
		if diff < bestDiff {
			bestDiff = diff
			bestIdx = i
		}
	}
	if bestIdx < 0 {
		return 0
	}

	entryOff := 6 + bestIdx*16
	bytesInRes := int(binary.LittleEndian.Uint32(icoData[entryOff+8 : entryOff+12]))
	imageOffset := int(binary.LittleEndian.Uint32(icoData[entryOff+12 : entryOff+16]))
	if imageOffset < 0 || bytesInRes <= 0 || imageOffset+bytesInRes > len(icoData) {
		return 0
	}

	frame := icoData[imageOffset : imageOffset+bytesInRes]
	hIcon, _, _ := procCreateIconFromResourceEx.Call(
		uintptr(unsafe.Pointer(&frame[0])),
		uintptr(len(frame)),
		1,          // fIcon = TRUE
		0x00030000, // dwVer
		uintptr(desiredSize),
		uintptr(desiredSize),
		lrDefaultColor,
	)
	return hIcon
}

// ApplyWindowIconFromICO finds top-level windows belonging to the current process
// (without requiring them to already be visible) and updates both WM_SETICON and
// window class HICON/HICONSM so titlebar, taskbar, and Alt+Tab icons always render.
func ApplyWindowIconFromICO(icoData []byte) {
	if len(icoData) == 0 {
		return
	}
	smallIcon := CreateIconFromICO(icoData, 16)
	if smallIcon == 0 {
		smallIcon = CreateIconFromICO(icoData, 32)
	}
	bigIcon := CreateIconFromICO(icoData, 48)
	if bigIcon == 0 {
		bigIcon = CreateIconFromICO(icoData, 256)
	}
	if smallIcon == 0 && bigIcon == 0 {
		return
	}
	if smallIcon == 0 {
		smallIcon = bigIcon
	}
	if bigIcon == 0 {
		bigIcon = smallIcon
	}

	currentPID := uint32(os.Getpid())
	cb := syscall.NewCallback(func(hwnd uintptr, lparam uintptr) uintptr {
		var pid uint32
		_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid == currentPID {
			owner, _, _ := procGetWindow.Call(hwnd, gwOwner)
			titleLen, _, _ := procGetWindowTextLengthW.Call(hwnd)
			// Target main top-level windows (no owner, or has a window title)
			if owner == 0 && titleLen > 0 {
				_, _, _ = procSetClassLongPtrW.Call(hwnd, gclHIcon, bigIcon)
				_, _, _ = procSetClassLongPtrW.Call(hwnd, gclHIconSm, smallIcon)
				_, _, _ = procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, smallIcon)
				_, _, _ = procSendMessageW.Call(hwnd, wmSetIcon, iconBig, bigIcon)
			}
		}
		return 1
	})
	_, _, _ = procEnumWindows.Call(cb, 0)
}
