package downloader

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	BinaryName     = "cloudflared.exe"
	AppDirName     = "tunnel-gui"
	ReleaseBaseURL = "https://github.com/cloudflare/cloudflared/releases/latest/download"
)

// BinaryStatus represents the current availability of cloudflared.exe.
type BinaryStatus struct {
	Installed  bool   `json:"installed"`
	Path       string `json:"path"`
	TargetDir  string `json:"targetDir"`
	TargetPath string `json:"targetPath"`
	Arch       string `json:"arch"`
	Version    string `json:"version"`
}

// Progress reports incremental download state to the UI.
type Progress struct {
	Downloaded int64   `json:"downloaded"`
	Total      int64   `json:"total"`
	Percent    float64 `json:"percent"`
	Status     string  `json:"status"` // "downloading" | "done" | "error"
	Message    string  `json:"message"`
}

// Downloader handles detection and atomic downloading of cloudflared.exe.
type Downloader struct {
	Client     *http.Client
	BaseURL    string
	Arch       string
	ExeDir     string
	InstallDir string
}

// New creates a Downloader with default Windows-aware paths and architecture detection.
func New() *Downloader {
	exeDir := ""
	if exe, err := os.Executable(); err == nil {
		exeDir = filepath.Dir(exe)
	}
	return &Downloader{
		Client: &http.Client{
			Timeout: 5 * time.Minute,
		},
		BaseURL:    ReleaseBaseURL,
		Arch:       runtime.GOARCH,
		ExeDir:     exeDir,
		InstallDir: DefaultBinDir(),
	}
}

// DefaultBinDir returns %LocalAppData%\zt-tunnel-gui\bin on Windows,
// or <UserCacheDir>/zt-tunnel-gui/bin on other platforms.
func DefaultBinDir() string {
	if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
		return filepath.Join(localAppData, AppDirName, "bin")
	}
	if cacheDir, err := os.UserCacheDir(); err == nil && cacheDir != "" {
		return filepath.Join(cacheDir, AppDirName, "bin")
	}
	return filepath.Join(".", "bin")
}

// TargetPath returns the default destination path where cloudflared.exe will be saved.
func (d *Downloader) TargetPath() string {
	dir := d.InstallDir
	if dir == "" {
		dir = DefaultBinDir()
	}
	return filepath.Join(dir, BinaryName)
}

// CandidateURLs returns ordered GitHub release URLs for the detected architecture.
// On arm64, it tries arm64 first and falls back to amd64 (Windows 11 ARM64 runs amd64 natively).
func (d *Downloader) CandidateURLs() []string {
	base := strings.TrimRight(d.BaseURL, "/")
	if base == "" {
		base = ReleaseBaseURL
	}
	arch := d.Arch
	if arch == "" {
		arch = runtime.GOARCH
	}
	switch arch {
	case "arm64":
		return []string{
			base + "/cloudflared-windows-arm64.exe",
			base + "/cloudflared-windows-amd64.exe",
		}
	case "386":
		return []string{
			base + "/cloudflared-windows-386.exe",
		}
	default:
		return []string{
			base + "/cloudflared-windows-amd64.exe",
		}
	}
}

// Detect searches for an existing cloudflared binary in:
// 1. Same directory as the executable
// 2. %LocalAppData%\zt-tunnel-gui\bin\cloudflared.exe
// 3. System PATH
func (d *Downloader) Detect() BinaryStatus {
	targetPath := d.TargetPath()
	status := BinaryStatus{
		Installed:  false,
		TargetDir:  filepath.Dir(targetPath),
		TargetPath: targetPath,
		Arch:       d.Arch,
	}

	candidates := make([]string, 0, 3)
	if d.ExeDir != "" {
		candidates = append(candidates, filepath.Join(d.ExeDir, BinaryName))
	}
	candidates = append(candidates, targetPath)

	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() && info.Size() > 0 {
			status.Installed = true
			status.Path = p
			return status
		}
	}

	if found, err := exec.LookPath("cloudflared"); err == nil && found != "" {
		status.Installed = true
		status.Path = found
		return status
	}

	return status
}

// Download fetches cloudflared.exe from Cloudflare GitHub Releases to TargetPath()
// using a .tmp staging file and atomic rename, reporting progress via onProgress.
func (d *Downloader) Download(ctx context.Context, onProgress func(Progress)) (string, error) {
	targetPath := d.TargetPath()
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return "", fmt.Errorf("创建目录失败 (%s): %w", filepath.Dir(targetPath), err)
	}

	client := d.Client
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Minute}
	}

	urls := d.CandidateURLs()
	var lastErr error

	for i, url := range urls {
		if err := d.downloadSingle(ctx, client, url, targetPath, onProgress); err != nil {
			lastErr = err
			// If a 404 occurred on arm64 and we have an amd64 fallback, continue cleanly.
			if errors.Is(err, errNotFound) && i < len(urls)-1 {
				continue
			}
			if ctx.Err() != nil {
				return "", fmt.Errorf("下载已取消: %w", ctx.Err())
			}
			return "", fmt.Errorf(
				"下载 cloudflared.exe 失败: %w。若网络受限，请手动下载并放置到: %s",
				err, targetPath,
			)
		}
		return targetPath, nil
	}

	return "", fmt.Errorf(
		"下载 cloudflared.exe 失败: %v。请手动下载并放置到: %s",
		lastErr, targetPath,
	)
}

var errNotFound = errors.New("HTTP 404 Not Found")

func (d *Downloader) downloadSingle(
	ctx context.Context,
	client *http.Client,
	url string,
	targetPath string,
	onProgress func(Progress),
) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "tunnel-gui/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return errNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP 状态异常: %s", resp.Status)
	}

	tmpPath := targetPath + ".tmp"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}

	cleanupTmp := func() {
		_ = f.Close()
		_ = os.Remove(tmpPath)
	}

	total := resp.ContentLength
	var downloaded int64
	buf := make([]byte, 32*1024)
	lastEmit := time.Time{}

	emit := func(status, msg string) {
		if onProgress == nil {
			return
		}
		pct := 0.0
		if total > 0 {
			pct = float64(downloaded) * 100.0 / float64(total)
			if pct > 100 {
				pct = 100
			}
		}
		onProgress(Progress{
			Downloaded: downloaded,
			Total:      total,
			Percent:    pct,
			Status:     status,
			Message:    msg,
		})
	}

	emit("downloading", "正在下载 cloudflared.exe...")

	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := f.Write(buf[:n]); wErr != nil {
				cleanupTmp()
				return wErr
			}
			downloaded += int64(n)
			if time.Since(lastEmit) >= 100*time.Millisecond {
				emit("downloading", "正在下载 cloudflared.exe...")
				lastEmit = time.Now()
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			cleanupTmp()
			return readErr
		}
	}

	if err := f.Sync(); err != nil {
		cleanupTmp()
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}

	// Atomic replace (with Windows fallback if destination already exists).
	if err := os.Rename(tmpPath, targetPath); err != nil {
		_ = os.Remove(targetPath)
		if err2 := os.Rename(tmpPath, targetPath); err2 != nil {
			_ = os.Remove(tmpPath)
			return err2
		}
	}

	if total <= 0 {
		total = downloaded
	}
	if onProgress != nil {
		onProgress(Progress{
			Downloaded: downloaded,
			Total:      total,
			Percent:    100,
			Status:     "done",
			Message:    "cloudflared.exe 下载完成",
		})
	}
	return nil
}
