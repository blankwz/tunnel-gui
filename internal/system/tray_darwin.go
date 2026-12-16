//go:build darwin

package system

/*
#cgo LDFLAGS: -framework Cocoa
void macTrayInit(const void *pngBytes, int pngLen);
void macTrayDestroy(void);
*/
import "C"

import (
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"unsafe"
)

// TrayCallbacks defines actions invoked from the macOS menu bar tray icon.
type TrayCallbacks struct {
	IconData    []byte
	PNGIconData []byte
	OnShow      func()
	OnCopyURL   func()
	OnQuit      func()
}

// Tray manages a native macOS NSStatusBar menu bar icon.
type Tray struct {
	mu      sync.Mutex
	started bool
	cb      TrayCallbacks
}

var (
	macTrayMu sync.RWMutex
	macTray   *Tray
)

// NewTray creates a macOS menu bar tray controller.
func NewTray(cb TrayCallbacks) *Tray {
	return &Tray{cb: cb}
}

// Start installs the Tunnel GUI status item in the macOS top menu bar.
func (t *Tray) Start() {
	t.mu.Lock()
	if t.started {
		t.mu.Unlock()
		return
	}
	t.started = true
	t.mu.Unlock()

	macTrayMu.Lock()
	macTray = t
	macTrayMu.Unlock()

	if len(t.cb.PNGIconData) > 0 {
		C.macTrayInit(unsafe.Pointer(&t.cb.PNGIconData[0]), C.int(len(t.cb.PNGIconData)))
	} else {
		C.macTrayInit(nil, 0)
	}
}

// Stop removes the status item from the macOS top menu bar.
func (t *Tray) Stop() {
	t.mu.Lock()
	if !t.started {
		t.mu.Unlock()
		return
	}
	t.started = false
	t.mu.Unlock()

	C.macTrayDestroy()
}

// Notify displays a native macOS desktop notification banner.
func (t *Tray) Notify(title, message string) {
	esc := func(s string) string {
		s = strings.ReplaceAll(s, `\`, `\\`)
		s = strings.ReplaceAll(s, `"`, `\"`)
		return s
	}
	script := fmt.Sprintf(`display notification "%s" with title "%s"`, esc(message), esc(title))
	go func() {
		_ = exec.Command("osascript", "-e", script).Run()
	}()
}

//export goMacTrayOnShow
func goMacTrayOnShow() {
	macTrayMu.RLock()
	t := macTray
	macTrayMu.RUnlock()
	if t != nil && t.cb.OnShow != nil {
		go t.cb.OnShow()
	}
}

//export goMacTrayOnCopyURL
func goMacTrayOnCopyURL() {
	macTrayMu.RLock()
	t := macTray
	macTrayMu.RUnlock()
	if t != nil && t.cb.OnCopyURL != nil {
		go t.cb.OnCopyURL()
	}
}

//export goMacTrayOnQuit
func goMacTrayOnQuit() {
	macTrayMu.RLock()
	t := macTray
	macTrayMu.RUnlock()
	if t != nil && t.cb.OnQuit != nil {
		go t.cb.OnQuit()
	}
}
