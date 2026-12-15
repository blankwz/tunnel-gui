//go:build !windows

package system

// CreateIconFromICO is a no-op on non-Windows platforms.
func CreateIconFromICO(icoData []byte, desiredSize int) uintptr {
	return 0
}

// ApplyWindowIconFromICO is a no-op on non-Windows platforms.
func ApplyWindowIconFromICO(icoData []byte) {}
