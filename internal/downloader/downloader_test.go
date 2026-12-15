package downloader

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCandidateURLs(t *testing.T) {
	d := &Downloader{BaseURL: "https://example.com/dl", Arch: "amd64"}
	urls := d.CandidateURLs()
	if len(urls) != 1 || urls[0] != "https://example.com/dl/cloudflared-windows-amd64.exe" {
		t.Fatalf("unexpected amd64 urls: %v", urls)
	}

	d.Arch = "arm64"
	urls = d.CandidateURLs()
	if len(urls) != 2 || !strings.HasSuffix(urls[0], "arm64.exe") || !strings.HasSuffix(urls[1], "amd64.exe") {
		t.Fatalf("unexpected arm64 urls with fallback: %v", urls)
	}
}

func TestDownloadSuccessAndFallback(t *testing.T) {
	payload := bytes.Repeat([]byte("CF"), 64*1024) // 128 KB mock binary

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "arm64.exe") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if strings.HasSuffix(r.URL.Path, "amd64.exe") {
			w.Header().Set("Content-Length", "131072")
			_, _ = w.Write(payload)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	dir := t.TempDir()
	d := &Downloader{
		Client:     srv.Client(),
		BaseURL:    srv.URL,
		Arch:       "arm64", // tests 404 fallback to amd64
		InstallDir: dir,
		ExeDir:     filepath.Join(dir, "empty"),
	}

	var events []Progress
	outPath, err := d.Download(context.Background(), func(p Progress) {
		events = append(events, p)
	})
	if err != nil {
		t.Fatalf("Download failed: %v", err)
	}

	if outPath != filepath.Join(dir, BinaryName) {
		t.Fatalf("unexpected output path: %s", outPath)
	}
	got, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("downloaded bytes mismatch: got %d, want %d", len(got), len(payload))
	}
	if _, err := os.Stat(outPath + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("expected .tmp file to be renamed away")
	}
	if len(events) == 0 || events[len(events)-1].Percent != 100 || events[len(events)-1].Status != "done" {
		t.Fatalf("expected final progress 100%% done, got %+v", events)
	}

	status := d.Detect()
	if !status.Installed || status.Path != outPath {
		t.Fatalf("Detect did not find downloaded binary: %+v", status)
	}
}

func TestDownloadErrorIncludesManualPathHint(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	dir := t.TempDir()
	d := &Downloader{
		Client:     srv.Client(),
		BaseURL:    srv.URL,
		Arch:       "amd64",
		InstallDir: dir,
	}

	_, err := d.Download(context.Background(), nil)
	if err == nil {
		t.Fatal("expected error on HTTP 500")
	}
	if !strings.Contains(err.Error(), filepath.Join(dir, BinaryName)) {
		t.Fatalf("expected manual placement path in error message, got: %v", err)
	}
}
