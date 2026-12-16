//go:build windows

package system

import (
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

const (
	wmUser          = 0x0400
	wmTrayCallback  = wmUser + 1
	wmDestroy       = 0x0002
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004
	nifInfo    = 0x00000010

	niifInfo = 0x00000001

	mfString    = 0x00000000
	mfSeparator = 0x00000800
	tpmBottom   = 0x0020
	tpmLeft     = 0x0000
	tpmReturn   = 0x0100

	idiApplication = 32512

	menuIDShow = 1001
	menuIDCopy = 1002
	menuIDQuit = 1003
)

var (
	user32                  = syscall.NewLazyDLL("user32.dll")
	shell32                 = syscall.NewLazyDLL("shell32.dll")
	kernel32Mod             = syscall.NewLazyDLL("kernel32.dll")
	procRegisterClassExW    = user32.NewProc("RegisterClassExW")
	procCreateWindowExW     = user32.NewProc("CreateWindowExW")
	procDestroyWindow       = user32.NewProc("DestroyWindow")
	procDefWindowProcW      = user32.NewProc("DefWindowProcW")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessageW    = user32.NewProc("DispatchMessageW")
	procPostMessageW        = user32.NewProc("PostMessageW")
	procPostQuitMessage     = user32.NewProc("PostQuitMessage")
	procLoadIconW           = user32.NewProc("LoadIconW")
	procCreatePopupMenu     = user32.NewProc("CreatePopupMenu")
	procAppendMenuW         = user32.NewProc("AppendMenuW")
	procDestroyMenu         = user32.NewProc("DestroyMenu")
	procGetCursorPos        = user32.NewProc("GetCursorPos")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procTrackPopupMenu      = user32.NewProc("TrackPopupMenu")
	procShellNotifyIconW    = shell32.NewProc("Shell_NotifyIconW")
	procGetModuleHandleW    = kernel32Mod.NewProc("GetModuleHandleW")
)

type wndClassExW struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type point struct {
	X int32
	Y int32
}

type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type notifyIconDataW struct {
	Size             uint32
	Hwnd             uintptr
	ID               uint32
	Flags            uint32
	CallbackMessage  uint32
	Icon             uintptr
	Tip              [128]uint16
	State            uint32
	StateMask        uint32
	Info             [256]uint16
	TimeoutOrVersion uint32
	InfoTitle        [64]uint16
	InfoFlags        uint32
}

// TrayCallbacks defines actions invoked from the Windows system tray icon menu.
type TrayCallbacks struct {
	IconData    []byte
	PNGIconData []byte
	OnShow      func()
	OnCopyURL   func()
	OnQuit      func()
}

// Tray manages a lightweight native Win32 system tray icon (zero CGO).
type Tray struct {
	mu      sync.Mutex
	hwnd    uintptr
	started bool
	cb      TrayCallbacks
}

var (
	activeTrayMu sync.RWMutex
	activeTray   *Tray
)

// NewTray creates a Windows system tray controller.
func NewTray(cb TrayCallbacks) *Tray {
	return &Tray{cb: cb}
}

// Start creates the hidden Win32 message window and adds the tray icon.
func (t *Tray) Start() {
	t.mu.Lock()
	if t.started {
		t.mu.Unlock()
		return
	}
	t.started = true
	t.mu.Unlock()

	activeTrayMu.Lock()
	activeTray = t
	activeTrayMu.Unlock()

	go t.runLoop()
}

// Stop removes the tray icon and exits the Win32 message loop.
func (t *Tray) Stop() {
	t.mu.Lock()
	hwnd := t.hwnd
	t.started = false
	t.mu.Unlock()

	if hwnd != 0 {
		t.removeIcon(hwnd)
		_, _, _ = procPostMessageW.Call(hwnd, wmDestroy, 0, 0)
	}
}

// Notify shows a native Windows tray balloon/toast notification.
func (t *Tray) Notify(title, message string) {
	t.mu.Lock()
	hwnd := t.hwnd
	t.mu.Unlock()
	if hwnd == 0 {
		return
	}
	var nid notifyIconDataW
	nid.Size = uint32(unsafe.Sizeof(nid))
	nid.Hwnd = hwnd
	nid.ID = 1
	nid.Flags = nifInfo
	nid.InfoFlags = niifInfo
	if titleUTF16, err := syscall.UTF16FromString(title); err == nil {
		copy(nid.InfoTitle[:], titleUTF16)
	}
	if msgUTF16, err := syscall.UTF16FromString(message); err == nil {
		copy(nid.Info[:], msgUTF16)
	}
	_, _, _ = procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func (t *Tray) runLoop() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hInst, _, _ := procGetModuleHandleW.Call(0)
	className, _ := syscall.UTF16PtrFromString("TunnelGUITrayWindow")
	wndProc := syscall.NewCallback(trayWndProc)

	wc := wndClassExW{
		Size:      uint32(unsafe.Sizeof(wndClassExW{})),
		WndProc:   wndProc,
		Instance:  hInst,
		ClassName: className,
	}
	_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(className)),
		0,
		0, 0, 0, 0,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return
	}

	t.mu.Lock()
	t.hwnd = hwnd
	t.mu.Unlock()

	t.addIcon(hInst, hwnd, "Tunnel GUI")

	var m msg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}

	t.removeIcon(hwnd)
	_, _, _ = procDestroyWindow.Call(hwnd)
}

func (t *Tray) addIcon(hInst, hwnd uintptr, tooltip string) {
	var icon uintptr
	if len(t.cb.IconData) > 0 {
		icon = CreateIconFromICO(t.cb.IconData, 32)
	}
	if icon == 0 {
		icon, _, _ = procLoadIconW.Call(hInst, 1)
	}
	if icon == 0 {
		icon, _, _ = procLoadIconW.Call(0, idiApplication)
	}
	var nid notifyIconDataW
	nid.Size = uint32(unsafe.Sizeof(nid))
	nid.Hwnd = hwnd
	nid.ID = 1
	nid.Flags = nifMessage | nifIcon | nifTip
	nid.CallbackMessage = wmTrayCallback
	nid.Icon = icon

	if tipUTF16, err := syscall.UTF16FromString(tooltip); err == nil {
		copy(nid.Tip[:], tipUTF16)
	}
	_, _, _ = procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
}

func (t *Tray) removeIcon(hwnd uintptr) {
	var nid notifyIconDataW
	nid.Size = uint32(unsafe.Sizeof(nid))
	nid.Hwnd = hwnd
	nid.ID = 1
	_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
}

func (t *Tray) showContextMenu(hwnd uintptr) {
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	showText, _ := syscall.UTF16PtrFromString("显示主窗口")
	copyText, _ := syscall.UTF16PtrFromString("复制公网 URL")
	quitText, _ := syscall.UTF16PtrFromString("退出 Tunnel GUI")

	_, _, _ = procAppendMenuW.Call(hMenu, mfString, menuIDShow, uintptr(unsafe.Pointer(showText)))
	_, _, _ = procAppendMenuW.Call(hMenu, mfString, menuIDCopy, uintptr(unsafe.Pointer(copyText)))
	_, _, _ = procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
	_, _, _ = procAppendMenuW.Call(hMenu, mfString, menuIDQuit, uintptr(unsafe.Pointer(quitText)))

	var pt point
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = procSetForegroundWindow.Call(hwnd)

	cmd, _, _ := procTrackPopupMenu.Call(
		hMenu,
		tpmLeft|tpmBottom|tpmReturn,
		uintptr(pt.X),
		uintptr(pt.Y),
		0,
		hwnd,
		0,
	)

	switch cmd {
	case menuIDShow:
		if t.cb.OnShow != nil {
			go t.cb.OnShow()
		}
	case menuIDCopy:
		if t.cb.OnCopyURL != nil {
			go t.cb.OnCopyURL()
		}
	case menuIDQuit:
		if t.cb.OnQuit != nil {
			go t.cb.OnQuit()
		}
	}
}

func trayWndProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	activeTrayMu.RLock()
	t := activeTray
	activeTrayMu.RUnlock()

	switch message {
	case wmTrayCallback:
		if t != nil {
			switch lParam {
			case wmLButtonDblClk:
				if t.cb.OnShow != nil {
					go t.cb.OnShow()
				}
			case wmRButtonUp:
				t.showContextMenu(hwnd)
			}
		}
		return 0
	case wmDestroy:
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(message), wParam, lParam)
	return ret
}
