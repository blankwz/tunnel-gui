//go:build !windows && !darwin

package system

// TrayCallbacks defines actions invoked from the system tray icon menu.
type TrayCallbacks struct {
	IconData    []byte
	PNGIconData []byte
	OnShow      func()
	OnCopyURL   func()
	OnQuit      func()
}

// Tray is a no-op stub on platforms without a native tray implementation.
type Tray struct{}

func NewTray(cb TrayCallbacks) *Tray      { return &Tray{} }
func (t *Tray) Start()                    {}
func (t *Tray) Stop()                     {}
func (t *Tray) Notify(title, msg string)  {}
