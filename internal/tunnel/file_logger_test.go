package tunnel

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRotatingLogWriterAndManagerSanitization(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "tunnel-gui.log")

	w := NewRotatingLogWriter(logPath, 128) // tiny threshold to trigger rotation quickly
	for i := 0; i < 10; i++ {
		w.WriteEntry(LogEntry{
			Timestamp: "12:00:00",
			Stream:    "system",
			Line:      "hello world line padding for rotation check 1234567890",
		})
	}

	if _, err := os.Stat(logPath); err != nil {
		t.Fatalf("expected active log file %s: %v", logPath, err)
	}
	if _, err := os.Stat(logPath + ".1"); err != nil {
		t.Fatalf("expected rotated backup log file %s.1: %v", logPath, err)
	}

	// Verify Manager writes sanitized entries to disk
	mgr := NewManager(nil)
	mgrLogPath := filepath.Join(dir, "mgr.log")
	mgr.SetLogFile(mgrLogPath)
	if mgr.LogFilePath() != mgrLogPath {
		t.Fatalf("unexpected log file path: %q", mgr.LogFilePath())
	}
	mgr.mu.Lock()
	mgr.runtimes["tun-1"] = &tunnelRuntime{tunnelID: "tun-1", secrets: []string{"super-secret-token-xyz"}}
	mgr.mu.Unlock()
	mgr.appendLog("tun-1", "frpc", "connecting with token=super-secret-token-xyz")

	data, err := os.ReadFile(mgrLogPath)
	if err != nil {
		t.Fatalf("read manager log: %v", err)
	}
	content := string(data)
	if strings.Contains(content, "super-secret-token-xyz") {
		t.Fatalf("expected secret to be redacted in disk log, got: %s", content)
	}
	if !strings.Contains(content, "connecting with token=") {
		t.Fatalf("expected sanitized message in disk log, got: %s", content)
	}
}
