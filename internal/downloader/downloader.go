package downloader

import (
	"archive/tar"
	"compress/gzip"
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
	AppDirName     = "tunnel-gui"
	ReleaseBaseURL = "https://github.com/cloudflare/cloudflared/releases/latest/download"
)

// BinaryStatus represents the current availability of cloudflared.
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

// Downloader handles cross-platform detection and atomic downloading of cloudflared.
type Downloader struct {
	Client     *http.Client
	BaseURL    string
	OS         string // defaults to runtime.GOOS ("darwin" | "windows" | "linux")
	Arch       string // defaults to runtime.GOARCH
	ExeDir     string
	InstallDir string
}

// New creates a Downloader with platform-aware paths and architecture detection.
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
		OS:         runtime.GOOS,
		Arch:       runtime.GOARCH,
		ExeDir:     exeDir,
		InstallDir: DefaultBinDir(),
	}
}

func (d *Downloader) targetOS() string {
	if d.OS != "" {
		return d.OS
	}
	return runtime.GOOS
}

func (d *Downloader) targetArch() string {
	if d.Arch != "" {
		return d.Arch
	}
	return runtime.GOARCH
}

// BinaryName returns "cloudflared.exe" on Windows and "cloudflared" on macOS/Linux.
func (d *Downloader) BinaryName() string {
	if d.targetOS() == "windows" {
		return "cloudflared.exe"
	}
	return "cloudflared"
}

// DefaultBinDir returns %LocalAppData%\tunnel-gui\bin on Windows,
// or <UserCacheDir>/tunnel-gui/bin on macOS/Linux.
func DefaultBinDir() string {
	if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
		return filepath.Join(localAppData, AppDirName, "bin")
	}
	if cacheDir, err := os.UserCacheDir(); err == nil && cacheDir != "" {
		return filepath.Join(cacheDir, AppDirName, "bin")
	}
	return filepath.Join(".", "bin")
}

// TargetPath returns the default destination path where cloudflared will be saved.
func (d *Downloader) TargetPath() string {
	dir := d.InstallDir
	if dir == "" {
		dir = DefaultBinDir()
	}
	return filepath.Join(dir, d.BinaryName())
}

// CandidateURLs returns ordered Cloudflare GitHub release URLs for the detected OS and architecture.
func (d *Downloader) CandidateURLs() []string {
	base := strings.TrimRight(d.BaseURL, "/")
	if base == "" {
		base = ReleaseBaseURL
	}
	goos := d.targetOS()
	arch := d.targetArch()

	switch goos {
	case "darwin":
		if arch == "arm64" {
			return []string{
				base + "/cloudflared-darwin-arm64.tgz",
				base + "/cloudflared-darwin-amd64.tgz",
			}
		}
		return []string{
			base + "/cloudflared-darwin-amd64.tgz",
		}
	case "linux":
		switch arch {
		case "arm64":
			return []string{base + "/cloudflared-linux-arm64"}
		case "386":
			return []string{base + "/cloudflared-linux-386"}
		default:
			return []string{base + "/cloudflared-linux-amd64"}
		}
	default: // windows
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
}

// Detect searches for an existing native cloudflared binary in:
// 1. Same directory as the executable
// 2. Default cache/LocalAppData bin directory
// 3. System PATH (and common Homebrew paths on macOS)
func (d *Downloader) Detect() BinaryStatus {
	targetPath := d.TargetPath()
	binName := d.BinaryName()
	status := BinaryStatus{
		Installed:  false,
		TargetDir:  filepath.Dir(targetPath),
		TargetPath: targetPath,
		Arch:       d.targetArch(),
	}

	candidates := make([]string, 0, 5)
	if d.ExeDir != "" {
		candidates = append(candidates, filepath.Join(d.ExeDir, binName))
	}
	candidates = append(candidates, targetPath)
	if d.targetOS() == "darwin" {
		candidates = append(candidates, "/opt/homebrew/bin/cloudflared", "/usr/local/bin/cloudflared")
	}

	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() && info.Size() > 0 {
			status.Installed = true
			status.Path = p
			return status
		}
	}

	if found, err := exec.LookPath(binName); err == nil && found != "" {
		status.Installed = true
		status.Path = found
		return status
	}

	return status
}

// Download fetches cloudflared from Cloudflare GitHub Releases to TargetPath()
// (automatically extracting .tgz archives on macOS) using a .tmp staging file and atomic rename.
func (d *Downloader) Download(ctx context.Context, onProgress func(Progress)) (string, error) {
	targetPath := d.TargetPath()
	binName := d.BinaryName()
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return "", fmt.Errorf("创建目录失败 (%s): %w", filepath.Dir(targetPath), err)
	}

	client := d.Client
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Minute}
	}

	urls := d.CandidateURLs()
	var lastErr error
	const maxRetriesPerURL = 3

	for i, u := range urls {
		var urlErr error
		for attempt := 1; attempt <= maxRetriesPerURL; attempt++ {
			urlErr = d.downloadSingle(ctx, client, u, targetPath, onProgress)
			if urlErr == nil {
				return targetPath, nil
			}
			if errors.Is(urlErr, errNotFound) || ctx.Err() != nil {
				break
			}
			if attempt < maxRetriesPerURL {
				backoff := time.Duration(attempt) * time.Second
				if onProgress != nil {
					onProgress(Progress{
						Status:  "downloading",
						Message: fmt.Sprintf("下载波动，%v 后自动第 %d/%d 次重试...", backoff, attempt+1, maxRetriesPerURL),
					})
				}
				select {
				case <-ctx.Done():
					return "", fmt.Errorf("下载已取消: %w", ctx.Err())
				case <-time.After(backoff):
				}
			}
		}

		lastErr = urlErr
		if errors.Is(urlErr, errNotFound) && i < len(urls)-1 {
			continue
		}
		if ctx.Err() != nil {
			return "", fmt.Errorf("下载已取消: %w", ctx.Err())
		}
		return "", fmt.Errorf(
			"下载 %s 失败: %w。若网络受限，请手动下载并放置到: %s",
			binName, urlErr, targetPath,
		)
	}

	return "", fmt.Errorf(
		"下载 %s 失败: %v。请手动下载并放置到: %s",
		binName, lastErr, targetPath,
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

	isTgz := strings.HasSuffix(strings.ToLower(url), ".tgz")
	dlTmp := targetPath + ".download.tmp"
	f, err := os.OpenFile(dlTmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}

	cleanupTmp := func() {
		_ = f.Close()
		_ = os.Remove(dlTmp)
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

	emit("downloading", "正在下载 cloudflared...")

	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := f.Write(buf[:n]); wErr != nil {
				cleanupTmp()
				return wErr
			}
			downloaded += int64(n)
			if time.Since(lastEmit) >= 100*time.Millisecond {
				emit("downloading", "正在下载 cloudflared...")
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
		_ = os.Remove(dlTmp)
		return err
	}

	// Verify download completeness against Content-Length when provided by server
	if total > 0 && downloaded != total {
		_ = os.Remove(dlTmp)
		return fmt.Errorf("下载文件不完整 (已下载 %d / 预期 %d 字节)", downloaded, total)
	}
	if downloaded == 0 {
		_ = os.Remove(dlTmp)
		return errors.New("下载内容为空")
	}

	finalTmp := dlTmp
	if isTgz {
		emit("downloading", "正在解压 cloudflared...")
		extractedTmp := targetPath + ".extract.tmp"
		if err := extractCloudflaredFromTgz(dlTmp, extractedTmp); err != nil {
			_ = os.Remove(dlTmp)
			_ = os.Remove(extractedTmp)
			return fmt.Errorf("解压 macOS cloudflared.tgz 失败: %w", err)
		}
		_ = os.Remove(dlTmp)
		finalTmp = extractedTmp
	}

	_ = os.Chmod(finalTmp, 0o755)

	// Atomic replace (with Windows fallback if destination already exists).
	if err := os.Rename(finalTmp, targetPath); err != nil {
		_ = os.Remove(targetPath)
		if err2 := os.Rename(finalTmp, targetPath); err2 != nil {
			_ = os.Remove(finalTmp)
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
			Message:    "cloudflared 下载完成",
		})
	}
	return nil
}

func extractCloudflaredFromTgz(tgzPath, destPath string) error {
	f, err := os.Open(tgzPath)
	if err != nil {
		return err
	}
	defer f.Close()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		base := filepath.Base(hdr.Name)
		if base == "cloudflared" {
			out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				_ = out.Close()
				return err
			}
			if err := out.Sync(); err != nil {
				_ = out.Close()
				return err
			}
			return out.Close()
		}
	}
	return errors.New("压缩包中未找到 cloudflared 可执行文件")
}
