package downloader

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestDownloadTransientRetrySucceeds(t *testing.T) {
	var attempts int32
	payload := []byte("fake-cloudflared-binary-payload-ok")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&attempts, 1)
		if n == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	dir := t.TempDir()
	d := &Downloader{
		Client:     srv.Client(),
		BaseURL:    srv.URL,
		OS:         "linux",
		Arch:       "amd64",
		InstallDir: dir,
	}

	path, err := d.Download(context.Background(), nil)
	if err != nil {
		t.Fatalf("expected retry to succeed, got error: %v", err)
	}
	if atomic.LoadInt32(&attempts) != 2 {
		t.Fatalf("expected 2 attempts, got %d", attempts)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != string(payload) {
		t.Fatalf("unexpected downloaded payload: err=%v got=%q", err, string(got))
	}
	if path != filepath.Join(dir, "cloudflared") {
		t.Fatalf("unexpected target path: %q", path)
	}
}
