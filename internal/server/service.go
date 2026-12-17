package server

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"time"

	"tunnel-gui/internal/config"
	"tunnel-gui/internal/downloader"
	"tunnel-gui/internal/tunnel"
	"tunnel-gui/internal/vps"
)

const (
	EventConfigUpdated    = "config:updated"
	EventDownloadProgress = "downloader:progress"
)

// Service is the headless, Wails-free backend service powering both the HTTP Sidecar
// and CLI subcommands. It shares the exact same config/tunnel/downloader/vps engines
// as the desktop GUI while supporting isolated --data-dir storage.
type Service struct {
	dataDir    string
	store      *config.Store
	downloader *downloader.Downloader
	manager    *tunnel.Manager
	deployer   *vps.Deployer
	broker     *EventBroker

	mu          sync.Mutex
	cfg         config.Config
	downloading bool
	cancelDL    context.CancelFunc
}

// ServiceOptions configures a headless Service instance.
type ServiceOptions struct {
	DataDir          string
	InstallVPSScript []byte
}

// NewService creates a headless Service with optional isolated dataDir.
func NewService(opts ServiceOptions) (*Service, error) {
	var storePath string
	dataDir := strings.TrimSpace(opts.DataDir)
	if dataDir != "" {
		abs, err := filepath.Abs(dataDir)
		if err != nil {
			return nil, fmt.Errorf("无效的数据目录 %q: %w", dataDir, err)
		}
		dataDir = abs
		storePath = filepath.Join(dataDir, config.ConfigFileName)
	}

	store, err := config.NewStore(storePath)
	if err != nil {
		return nil, fmt.Errorf("初始化配置存储失败: %w", err)
	}
	if dataDir == "" {
		dataDir = filepath.Dir(store.Path())
	}

	cfg, err := store.Load()
	if err != nil {
		cfg = config.DefaultConfig()
	}

	broker := NewEventBroker()
	dl := downloader.New()
	mgr := tunnel.NewManager(broker)
	mgr.SetLogFile(filepath.Join(dataDir, "tunnel-gui.log"))

	svc := &Service{
		dataDir:    dataDir,
		store:      store,
		downloader: dl,
		manager:    mgr,
		broker:     broker,
		cfg:        cfg,
	}

	svc.deployer = vps.NewDeployer(opts.InstallVPSScript, broker, func(serverAddr string, frpPort int, baseDomain, token string) {
		svc.mu.Lock()
		next := svc.cfg
		next.Normalize()
		targetIdx := 0
		for i, t := range next.Tunnels {
			if t.Provider == config.ProviderFRPHTTPS || t.Provider == config.ProviderFRPTCP {
				targetIdx = i
				break
			}
		}
		if len(next.Tunnels) > targetIdx {
			next.Tunnels[targetIdx].ServerAddr = serverAddr
			next.Tunnels[targetIdx].ServerPort = frpPort
			next.Tunnels[targetIdx].BaseDomain = baseDomain
			next.Tunnels[targetIdx].Token = token
			if baseDomain != "" {
				next.Tunnels[targetIdx].Provider = config.ProviderFRPHTTPS
			}
		}
		svc.mu.Unlock()

		if saved, err := svc.SaveConfig(next); err == nil {
			svc.broker.Emit(EventConfigUpdated, saved)
		}
	})

	return svc, nil
}

// DataDir returns the resolved data directory holding config.json and tunnel-gui.log.
func (s *Service) DataDir() string {
	return s.dataDir
}

// Broker returns the SSE event broker.
func (s *Service) Broker() *EventBroker {
	return s.broker
}

// Manager returns the underlying tunnel Manager.
func (s *Service) Manager() *tunnel.Manager {
	return s.manager
}

// Shutdown cleanly stops all downloads, deployments, tunnels, and SSE connections.
func (s *Service) Shutdown() {
	s.mu.Lock()
	if s.cancelDL != nil {
		s.cancelDL()
	}
	s.mu.Unlock()

	s.deployer.Cancel()
	_ = s.manager.Stop()
	s.broker.Close()
}

func (s *Service) GetConfig() config.Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

func (s *Service) SaveConfig(cfg config.Config) (config.Config, error) {
	cfg.Normalize()
	s.mu.Lock()
	s.cfg = cfg
	s.mu.Unlock()

	if s.store != nil {
		if err := s.store.Save(cfg); err != nil {
			return cfg, err
		}
	}
	s.broker.Emit(EventConfigUpdated, cfg)
	return cfg, nil
}

func (s *Service) GetCFBinaryStatus() downloader.BinaryStatus {
	return s.downloader.Detect()
}

func (s *Service) DownloadCloudflared() (downloader.BinaryStatus, error) {
	s.mu.Lock()
	if s.downloading {
		s.mu.Unlock()
		return s.downloader.Detect(), fmt.Errorf("正在下载中，请稍候")
	}
	dlCtx, cancel := context.WithCancel(context.Background())
	s.downloading = true
	s.cancelDL = cancel
	s.mu.Unlock()

	defer func() {
		cancel()
		s.mu.Lock()
		s.downloading = false
		s.cancelDL = nil
		s.mu.Unlock()
	}()

	_, err := s.downloader.Download(dlCtx, func(p downloader.Progress) {
		s.broker.Emit(EventDownloadProgress, p)
	})
	if err != nil {
		s.broker.Emit(EventDownloadProgress, downloader.Progress{
			Status:  "error",
			Message: err.Error(),
		})
		return s.downloader.Detect(), err
	}
	return s.downloader.Detect(), nil
}

func (s *Service) StartTunnel(cfg config.Config) (tunnel.StatusSnapshot, error) {
	saved, err := s.SaveConfig(cfg)
	if err != nil {
		return s.manager.Status(), err
	}
	cfBinPath := ""
	for _, t := range saved.Tunnels {
		if t.Provider == config.ProviderCFQuick || t.Provider == config.ProviderCFZeroTrust {
			if bin := s.downloader.Detect(); bin.Installed {
				cfBinPath = bin.Path
			}
			break
		}
	}
	if err := s.manager.Start(saved, cfBinPath); err != nil {
		return s.manager.Status(), err
	}
	return s.manager.Status(), nil
}

func (s *Service) StopTunnel() (tunnel.StatusSnapshot, error) {
	err := s.manager.Stop()
	return s.manager.Status(), err
}

func (s *Service) StartTunnelByID(cfg config.Config, tunnelID string) (tunnel.StatusSnapshot, error) {
	saved, err := s.SaveConfig(cfg)
	if err != nil {
		return s.manager.Status(), err
	}
	cfBinPath := ""
	if prof, ok := saved.FindTunnel(tunnelID); ok &&
		(prof.Provider == config.ProviderCFQuick || prof.Provider == config.ProviderCFZeroTrust) {
		bin := s.downloader.Detect()
		if !bin.Installed {
			return s.manager.Status(), fmt.Errorf("未检测到 cloudflared，请先点击该隧道卡片一键下载")
		}
		cfBinPath = bin.Path
	}
	if err := s.manager.StartTunnelByID(saved, tunnelID, cfBinPath); err != nil {
		return s.manager.Status(), err
	}
	return s.manager.Status(), nil
}

func (s *Service) StopTunnelByID(tunnelID string) (tunnel.StatusSnapshot, error) {
	err := s.manager.StopTunnelByID(tunnelID)
	return s.manager.Status(), err
}

func (s *Service) StartNode(cfg config.Config, nodeID string) (tunnel.StatusSnapshot, error) {
	saved, err := s.SaveConfig(cfg)
	if err != nil {
		return s.manager.Status(), err
	}
	cfBinPath := ""
	for _, n := range saved.Nodes {
		if n.ID == nodeID {
			if prof, ok := saved.FindTunnel(n.TunnelID); ok &&
				(prof.Provider == config.ProviderCFQuick || prof.Provider == config.ProviderCFZeroTrust) {
				bin := s.downloader.Detect()
				if !bin.Installed {
					return s.manager.Status(), fmt.Errorf("未检测到 cloudflared，请先点击隧道节点一键下载")
				}
				cfBinPath = bin.Path
			}
			break
		}
	}
	if err := s.manager.StartNode(saved, nodeID, cfBinPath); err != nil {
		return s.manager.Status(), err
	}
	return s.manager.Status(), nil
}

func (s *Service) StopNode(nodeID string) (tunnel.StatusSnapshot, error) {
	err := s.manager.StopNode(nodeID)
	return s.manager.Status(), err
}

func (s *Service) GetTunnelStatus() tunnel.StatusSnapshot {
	return s.manager.Status()
}

func (s *Service) GetLogs() []tunnel.LogEntry {
	return s.manager.Logs()
}

func (s *Service) ClearLogs() {
	s.manager.ClearLogs()
}

func (s *Service) GetLogFilePath() string {
	return s.manager.LogFilePath()
}

func (s *Service) OpenLogDir() error {
	logPath := s.manager.LogFilePath()
	if logPath == "" {
		return nil
	}
	dir := filepath.Dir(logPath)
	switch goruntime.GOOS {
	case "darwin":
		return exec.Command("open", dir).Start()
	case "windows":
		return exec.Command("explorer", dir).Start()
	default:
		return exec.Command("xdg-open", dir).Start()
	}
}

func (s *Service) CheckLocalTarget(host string, port int) tunnel.LocalTargetStatus {
	return tunnel.CheckLocalTarget(host, port)
}

func (s *Service) CheckAllLocalTargets(nodes []config.LocalNode) map[string]tunnel.LocalTargetStatus {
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

func (s *Service) TestPublicEndpoint(publicURL, provider, serverAddr string, remotePort int) tunnel.PublicProbeResult {
	return tunnel.ProbePublicEndpoint(publicURL, provider, serverAddr, remotePort)
}

func (s *Service) ParseConnectionInput(raw string) (*tunnel.ParsedConnection, error) {
	return tunnel.ParseConnectionInput(raw)
}

func (s *Service) BuildConnectionURI(cfg config.Config, includeSubdomain bool) string {
	return cfg.BuildConnectionURI(includeSubdomain)
}

func (s *Service) GenerateRandomToken() (string, error) {
	return tunnel.GenerateRandomToken(16)
}

func (s *Service) GenerateVPSInstallCommand(script []byte, req vps.InstallRequest) (vps.InstallResult, error) {
	return vps.GenerateInstallCommand(script, req)
}

func (s *Service) StartVPSDeploy(req vps.DeployRequest) (vps.DeployState, error) {
	return s.deployer.Start(req)
}

func (s *Service) CancelVPSDeploy() {
	s.deployer.Cancel()
}

func (s *Service) GetVPSDeployState() vps.DeployState {
	return s.deployer.State()
}

func (s *Service) TestVPSConnection(cfg config.Config) vps.VPSHealthResult {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return s.deployer.CheckVPSHealth(ctx, cfg)
}
