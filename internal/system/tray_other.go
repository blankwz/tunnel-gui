//go:build !windows

package system

// TrayCallbacks defines actions invoked from the system tray icon menu.
type TrayCallbacks struct {
	IconData  []byte
	OnShow    func()
	OnCopyURL func()
	OnQuit    func()
}

// Tray is a no-op stub on non-Windows platforms.
type Tray struct{}

func NewTray(cb TrayCallbacks) *Tray { return &Tray{} }
func (t *Tray) Start()               {}
func (t *Tray) Stop()                {}
