package main

import (
	"context"
	_ "embed"
	"fmt"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"tunnel-gui/internal/config"
	"tunnel-gui/internal/downloader"
	"tunnel-gui/internal/system"
	"tunnel-gui/internal/tunnel"
	"tunnel-gui/internal/vps"
)

//go:embed build/windows/icon.ico
var appIconICO []byte

//go:embed scripts/install-vps.sh
var installVPSScript []byte

const (
	EventConfigUpdated    = "config:updated"
	EventDownloadProgress = "downloader:progress"
)

type wailsEmitter struct {
	ctx context.Context
}

func (e wailsEmitter) Emit(eventName string, data ...interface{}) {
	if e.ctx == nil {
		return
	}
	runtime.EventsEmit(e.ctx, eventName, data...)
}

// App is the unified Wails-bound backend controller exposed to the React frontend.
type App struct {
	ctx        context.Context
	store      *config.Store
	downloader *downloader.Downloader
	manager    *tunnel.Manager
	deployer   *vps.Deployer
	tray       *system.Tray

	mu          sync.Mutex
	cfg         config.Config
	quitting    bool
	downloading bool
	cancelDL    context.CancelFunc
}

// NewApp constructs the unified application backend.
func NewApp() *App {
	store, err := config.NewStore("")
	var cfg config.Config
	if err == nil {
		cfg, _ = store.Load()
	} else {
		cfg = config.DefaultConfig()
	}

	app := &App{
		store:      store,
		downloader: downloader.New(),
		manager:    tunnel.NewManager(nil),
		cfg:        cfg,
	}
	app.deployer = vps.NewDeployer(installVPSScript, nil, func(serverAddr string, frpPort int, baseDomain, token string) {
		app.mu.Lock()
		next := app.cfg
		next.ServerAddr = serverAddr
		next.ServerPort = frpPort
		next.BaseDomain = baseDomain
		next.Token = token
		if baseDomain != "" {
			next.Provider = config.ProviderFRPHTTPS
		}
		app.mu.Unlock()

		saved, err := app.SaveConfig(next)
		if err == nil && app.ctx != nil {
			runtime.EventsEmit(app.ctx, EventConfigUpdated, saved)
		}
	})
	return app
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	em := wailsEmitter{ctx: ctx}
	a.manager.SetEmitter(em)
	a.deployer.SetEmitter(em)
	system.ApplyWindowIconFromICO(appIconICO)

	a.tray = system.NewTray(system.TrayCallbacks{
		IconData: appIconICO,
		OnShow: func() {
			if a.ctx != nil {
				runtime.WindowShow(a.ctx)
				runtime.WindowUnminimise(a.ctx)
				system.ApplyWindowIconFromICO(appIconICO)
			}
		},
		OnCopyURL: func() {
			a.copyActiveURLToClipboard()
		},
		OnQuit: func() {
			a.ForceQuit()
		},
	})
	a.tray.Start()
}

func (a *App) domReady(ctx context.Context) {
	system.ApplyWindowIconFromICO(appIconICO)
	go func() {
		time.Sleep(200 * time.Millisecond)
		system.ApplyWindowIconFromICO(appIconICO)
	}()
}

func (a *App) beforeClose(ctx context.Context) (prevent bool) {
	a.mu.Lock()
	quitting := a.quitting
	minToTray := a.cfg.MinimizeToTray
	a.mu.Unlock()

	if !quitting && minToTray {
		runtime.WindowHide(ctx)
		return true
	}
	return false
}

func (a *App) shutdown(ctx context.Context) {
	a.mu.Lock()
	if a.cancelDL != nil {
		a.cancelDL()
	}
	a.mu.Unlock()

	a.deployer.Cancel()
	_ = a.manager.Stop()
	if a.tray != nil {
		a.tray.Stop()
	}
}

// ForceQuit terminates the tunnel and exits the desktop app.
func (a *App) ForceQuit() {
	a.mu.Lock()
	a.quitting = true
	a.mu.Unlock()

	a.deployer.Cancel()
	_ = a.manager.Stop()
	if a.tray != nil {
		a.tray.Stop()
	}
	if a.ctx != nil {
		runtime.Quit(a.ctx)
	}
}

// GetConfig returns the persisted user configuration.
func (a *App) GetConfig() config.Config {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

// SaveConfig validates, applies system toggles, and persists configuration to disk.
func (a *App) SaveConfig(cfg config.Config) (config.Config, error) {
	cfg.Normalize()

	a.mu.Lock()
	prevAutoStart := a.cfg.AutoStart
	a.cfg = cfg
	a.mu.Unlock()

	if cfg.AutoStart != prevAutoStart {
		if err := system.SetAutoStart(cfg.AutoStart); err != nil {
			return cfg, err
		}
	}
	if a.store != nil {
		if err := a.store.Save(cfg); err != nil {
			return cfg, err
		}
	}
	return cfg, nil
}

// GetCFBinaryStatus checks whether cloudflared is installed locally.
func (a *App) GetCFBinaryStatus() downloader.BinaryStatus {
	return a.downloader.Detect()
}

// DownloadCloudflared downloads cloudflared with live Wails progress events.
func (a *App) DownloadCloudflared() (downloader.BinaryStatus, error) {
	a.mu.Lock()
	if a.downloading {
		a.mu.Unlock()
		return a.downloader.Detect(), fmt.Errorf("正在下载中，请稍候")
	}
	dlCtx, cancel := context.WithCancel(context.Background())
	a.downloading = true
	a.cancelDL = cancel
	a.mu.Unlock()

	defer func() {
		cancel()
		a.mu.Lock()
		a.downloading = false
		a.cancelDL = nil
		a.mu.Unlock()
	}()

	_, err := a.downloader.Download(dlCtx, func(p downloader.Progress) {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, EventDownloadProgress, p)
		}
	})
	if err != nil {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, EventDownloadProgress, downloader.Progress{
				Status:  "error",
				Message: err.Error(),
			})
		}
		return a.downloader.Detect(), err
	}
	return a.downloader.Detect(), nil
}

// StartTunnel persists config and launches the selected tunnel Provider.
func (a *App) StartTunnel(cfg config.Config) (tunnel.StatusSnapshot, error) {
	saved, err := a.SaveConfig(cfg)
	if err != nil {
		return a.manager.Status(), err
	}

	cfBinPath := ""
	if saved.Provider == config.ProviderCFQuick || saved.Provider == config.ProviderCFZeroTrust {
		bin := a.downloader.Detect()
		if !bin.Installed {
			return a.manager.Status(), fmt.Errorf("未检测到 cloudflared，请先点击中间「隧道节点」一键下载")
		}
		cfBinPath = bin.Path
	}

	if err := a.manager.Start(saved, cfBinPath); err != nil {
		return a.manager.Status(), err
	}
	return a.manager.Status(), nil
}

// StopTunnel stops the active tunnel cleanly.
func (a *App) StopTunnel() (tunnel.StatusSnapshot, error) {
	err := a.manager.Stop()
	return a.manager.Status(), err
}

// StartNode starts a single LocalNode independently (hot-adding if the provider is already running).
func (a *App) StartNode(cfg config.Config, nodeID string) (tunnel.StatusSnapshot, error) {
	saved, err := a.SaveConfig(cfg)
	if err != nil {
		return a.manager.Status(), err
	}
	cfBinPath := ""
	if saved.Provider == config.ProviderCFQuick || saved.Provider == config.ProviderCFZeroTrust {
		bin := a.downloader.Detect()
		if !bin.Installed {
			return a.manager.Status(), fmt.Errorf("未检测到 cloudflared，请先点击中间「隧道节点」一键下载")
		}
		cfBinPath = bin.Path
	}
	if err := a.manager.StartNode(saved, nodeID, cfBinPath); err != nil {
		return a.manager.Status(), err
	}
	return a.manager.Status(), nil
}

// StopNode stops a single LocalNode without interrupting other running lines.
func (a *App) StopNode(nodeID string) (tunnel.StatusSnapshot, error) {
	err := a.manager.StopNode(nodeID)
	return a.manager.Status(), err
}

// GetTunnelStatus returns the current tunnel state snapshot.
func (a *App) GetTunnelStatus() tunnel.StatusSnapshot {
	return a.manager.Status()
}

// GetLogs returns buffered tunnel logs.
func (a *App) GetLogs() []tunnel.LogEntry {
	return a.manager.Logs()
}

// ClearLogs clears the backend log buffer.
func (a *App) ClearLogs() {
	a.manager.ClearLogs()
}

// CheckLocalTarget probes a single local host:port.
func (a *App) CheckLocalTarget(host string, port int) tunnel.LocalTargetStatus {
	return tunnel.CheckLocalTarget(host, port)
}

// CheckAllLocalTargets probes a batch of local nodes in parallel.
func (a *App) CheckAllLocalTargets(nodes []config.LocalNode) map[string]tunnel.LocalTargetStatus {
	out := make(map[string]tunnel.LocalTargetStatus, len(nodes))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, n := range nodes {
		wg.Add(1)
		go func(node config.LocalNode) {
			defer wg.Done()
			res := tunnel.CheckLocalTarget(node.Host, node.Port)
			mu.Lock()
			out[node.ID] = res
			mu.Unlock()
		}(n)
	}
	wg.Wait()
	return out
}

// TestPublicEndpoint tests whether a running tunnel's public URL or TCP port is reachable externally.
func (a *App) TestPublicEndpoint(publicURL, provider, serverAddr string, remotePort int) tunnel.PublicProbeResult {
	return tunnel.ProbePublicEndpoint(publicURL, provider, serverAddr, remotePort)
}

// ParseConnectionInput extracts VPS server, domain, token, and optional subdomain from a pasted string.
func (a *App) ParseConnectionInput(raw string) (*tunnel.ParsedConnection, error) {
	return tunnel.ParseConnectionInput(raw)
}

// BuildConnectionURI builds an sb-tunnel:// sharing/import URI from cfg.
func (a *App) BuildConnectionURI(cfg config.Config, includeSubdomain bool) string {
	return cfg.BuildConnectionURI(includeSubdomain)
}

// GenerateRandomToken generates a cryptographically strong hex token for frps.
func (a *App) GenerateRandomToken() (string, error) {
	return tunnel.GenerateRandomToken(16)
}

// GenerateVPSInstallCommand generates the one-line Linux VPS install command and connection URI.
func (a *App) GenerateVPSInstallCommand(req vps.InstallRequest) (vps.InstallResult, error) {
	return vps.GenerateInstallCommand(installVPSScript, req)
}

// StartVPSDeploy uploads install-vps.sh over SSH, executes it, and verifies the VPS end-to-end.
func (a *App) StartVPSDeploy(req vps.DeployRequest) (vps.DeployState, error) {
	return a.deployer.Start(req)
}

// CancelVPSDeploy aborts an in-progress automated VPS deployment.
func (a *App) CancelVPSDeploy() {
	a.deployer.Cancel()
}

// GetVPSDeployState returns the latest automated VPS deployment snapshot.
func (a *App) GetVPSDeployState() vps.DeployState {
	return a.deployer.State()
}

// TestVPSConnection verifies whether an already-configured VPS is online, accepts the token, and has DNS ready.
func (a *App) TestVPSConnection(cfg config.Config) vps.VPSHealthResult {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return a.deployer.CheckVPSHealth(ctx, cfg)
}

// SelectSSHKeyFile opens a native file picker for choosing a local SSH private key file.
func (a *App) SelectSSHKeyFile() (string, error) {
	if a.ctx == nil {
		return "", nil
	}
	return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "选择 SSH 私钥文件（如 id_ed25519 / id_rsa / *.pem）",
	})
}

// OpenURL opens a URL in the user's default system browser.
func (a *App) OpenURL(url string) {
	if a.ctx != nil && url != "" {
		runtime.BrowserOpenURL(a.ctx, url)
	}
}

// CopyText copies text to the system clipboard via Wails runtime.
func (a *App) CopyText(text string) error {
	if a.ctx == nil {
		return nil
	}
	return runtime.ClipboardSetText(a.ctx, text)
}

// SetAlwaysOnTop pins or unpins the desktop window above other windows (useful for following step-by-step tutorials).
func (a *App) SetAlwaysOnTop(pinned bool) {
	if a.ctx != nil {
		runtime.WindowSetAlwaysOnTop(a.ctx, pinned)
	}
}

func (a *App) copyActiveURLToClipboard() {
	st := a.manager.Status()
	if st.PublicURL == "" {
		return
	}
	_ = a.CopyText(st.PublicURL)
}
