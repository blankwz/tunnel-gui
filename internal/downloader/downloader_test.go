package downloader

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCandidateURLs(t *testing.T) {
	dWin := &Downloader{BaseURL: "https://example.com", OS: "windows", Arch: "arm64"}
	urls := dWin.CandidateURLs()
	if len(urls) != 2 || !strings.HasSuffix(urls[0], "cloudflared-windows-arm64.exe") {
		t.Fatalf("unexpected windows arm64 urls: %v", urls)
	}

	dMac := &Downloader{BaseURL: "https://example.com", OS: "darwin", Arch: "arm64"}
	macUrls := dMac.CandidateURLs()
	if len(macUrls) != 2 || !strings.HasSuffix(macUrls[0], "cloudflared-darwin-arm64.tgz") {
		t.Fatalf("unexpected darwin arm64 urls: %v", macUrls)
	}
}

func makeTestTgz(t *testing.T, payload []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gzw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gzw)
	if err := tw.WriteHeader(&tar.Header{
		Name: "cloudflared",
		Mode: 0o755,
		Size: int64(len(payload)),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(payload); err != nil {
		t.Fatal(err)
	}
	_ = tw.Close()
	_ = gzw.Close()
	return buf.Bytes()
}

func TestDownloadMacOSTgzExtraction(t *testing.T) {
	want := []byte("#!/bin/sh\necho fake-cloudflared\n")
	tgz := makeTestTgz(t, want)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "cloudflared-darwin-arm64.tgz") {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(tgz)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	dir := t.TempDir()
	d := &Downloader{
		Client:     srv.Client(),
		BaseURL:    srv.URL,
		OS:         "darwin",
		Arch:       "arm64",
		InstallDir: dir,
	}

	gotPath, err := d.Download(context.Background(), nil)
	if err != nil {
		t.Fatalf("Download macOS tgz failed: %v", err)
	}
	if filepath.Base(gotPath) != "cloudflared" {
		t.Fatalf("expected binary name 'cloudflared', got %q", gotPath)
	}
	got, err := os.ReadFile(gotPath)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("extracted binary mismatch: err=%v got=%q", err, string(got))
	}
}

func TestDownloadWindowsFallback(t *testing.T) {
	want := []byte("MZ-fake-exe")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "cloudflared-windows-amd64.exe") {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(want)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	dir := t.TempDir()
	d := &Downloader{
		Client:     srv.Client(),
		BaseURL:    srv.URL,
		OS:         "windows",
		Arch:       "arm64",
		InstallDir: dir,
	}

	gotPath, err := d.Download(context.Background(), nil)
	if err != nil {
		t.Fatalf("Download windows fallback failed: %v", err)
	}
	got, err := os.ReadFile(gotPath)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("downloaded exe mismatch: err=%v", err)
	}
}
