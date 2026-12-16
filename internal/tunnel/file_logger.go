package tunnel

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const defaultMaxLogFileBytes int64 = 2 * 1024 * 1024 // 2 MB per file (4 MB max with .1 backup)

// RotatingLogWriter persists sanitized tunnel logs to disk with automatic size-based rotation.
type RotatingLogWriter struct {
	mu       sync.Mutex
	path     string
	maxBytes int64
}

// NewRotatingLogWriter creates a rotating log writer targeting path.
func NewRotatingLogWriter(path string, maxBytes int64) *RotatingLogWriter {
	if maxBytes <= 0 {
		maxBytes = defaultMaxLogFileBytes
	}
	return &RotatingLogWriter{
		path:     path,
		maxBytes: maxBytes,
	}
}

// Path returns the active log file path.
func (w *RotatingLogWriter) Path() string {
	if w == nil {
		return ""
	}
	return w.path
}

// WriteEntry appends a single sanitized log entry to disk, rotating to .1 if maxBytes is exceeded.
func (w *RotatingLogWriter) WriteEntry(entry LogEntry) {
	if w == nil || w.path == "" {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()

	if err := os.MkdirAll(filepath.Dir(w.path), 0o755); err != nil {
		return
	}
	if info, err := os.Stat(w.path); err == nil && info.Size() >= w.maxBytes {
		backupPath := w.path + ".1"
		_ = os.Remove(backupPath)
		_ = os.Rename(w.path, backupPath)
	}

	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()

	datePrefix := time.Now().Format("2006-01-02")
	_, _ = fmt.Fprintf(f, "%s %s [%s] %s\n", datePrefix, entry.Timestamp, entry.Stream, entry.Line)
}
