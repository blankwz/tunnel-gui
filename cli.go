package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"tunnel-gui/internal/config"
	"tunnel-gui/internal/server"
	"tunnel-gui/internal/tunnel"
)

const appVersion = "1.2.0"

// runCLI dispatches CLI / Sidecar subcommands. When no recognized subcommand is given
// (for example, double-clicking the desktop app or macOS -psn_* launch args), it returns handled=false
// so main() proceeds to launch the Wails desktop GUI.
func runCLI(args []string) (handled bool, exitCode int) {
	if len(args) == 0 {
		return false, 0
	}
	cmd := strings.ToLower(strings.TrimSpace(args[0]))
	switch cmd {
	case "serve":
		return true, runServeCmd(args[1:])
	case "start":
		return true, runStartCmd(args[1:])
	case "version", "-v", "--version":
		fmt.Printf("tunnel-gui v%s\n", appVersion)
		return true, 0
	case "help", "-h", "--help":
		printCLIUsage()
		return true, 0
	default:
		// Ignore OS launcher flags like macOS -psn_0_xxxxx and start desktop GUI
		if strings.HasPrefix(cmd, "-psn_") {
			return false, 0
		}
		fmt.Fprintf(os.Stderr, "未知子命令: %s\n\n", args[0])
		printCLIUsage()
		return true, 2
	}
}

func printCLIUsage() {
	fmt.Print(`Tunnel GUI — 可视化内网穿透 & 可嵌入本地边车服务 (v` + appVersion + `)

用法:
  tunnel-gui                       启动桌面 GUI 应用
  tunnel-gui serve [flags]         以 Sidecar 边车模式启动（提供 REST API + SSE + 可嵌入 iframe 设置页）
  tunnel-gui start [flags]         直接以前台 CLI 模式启动一条隧道并输出公网地址
  tunnel-gui version               显示版本号
  tunnel-gui help                  显示此帮助信息

常用示例:
  # 1) 供其他项目融合（动态端口 + 独立配置目录 + 父进程退出自动清理）
  tunnel-gui serve --port 0 --data-dir ./my-app-tunnel --parent-pid 12345

  # 2) 本地一键穿透 8787 端口（JSON 事件输出）
  tunnel-gui start --local 127.0.0.1:8787 --provider cf-quick --json

运行 "tunnel-gui serve --help" 或 "tunnel-gui start --help" 查看全部参数。
`)
}

func runServeCmd(args []string) int {
	fsFlags := flag.NewFlagSet("serve", flag.ContinueOnError)
	host := fsFlags.String("host", "127.0.0.1", "监听地址（默认 127.0.0.1，仅限本机访问）")
	port := fsFlags.Int("port", 0, "监听端口（默认 0 由系统分配空闲端口）")
	token := fsFlags.String("token", "", "API/嵌入页鉴权 Token（留空自动生成随机 32 位 hex）")
	noAuth := fsFlags.Bool("no-auth", false, "关闭 Token 鉴权（仅建议本地临时调试）")
	dataDir := fsFlags.String("data-dir", "", "独立数据目录（存放 config.json 与 tunnel-gui.log，不与桌面版冲突）")
	allowOrigin := fsFlags.String("allow-origin", "", "允许 CORS 与 iframe 嵌套的宿主源，逗号分隔或 *（留空默认允许 localhost/127.0.0.1/file/tauri）")
	noUI := fsFlags.Bool("no-ui", false, "仅开启 REST API + SSE，不托管内嵌设置页面")
	autoStart := fsFlags.Bool("auto-start", false, "边车就绪后自动启动已配置的启用隧道")
	parentPID := fsFlags.Int("parent-pid", 0, "宿主父进程 PID；检测到父进程退出时自动停止全部隧道并退出")
	watchStdin := fsFlags.Bool("watch-stdin", false, "监听 stdin EOF；宿主断开管道时自动停止全部隧道并退出")

	if err := fsFlags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	svc, err := server.NewService(server.ServiceOptions{
		DataDir:          *dataDir,
		InstallVPSScript: installVPSScript,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化服务失败: %v\n", err)
		return 1
	}

	var staticFS fs.FS
	if !*noUI {
		sub, err := fs.Sub(assets, "frontend/dist")
		if err != nil {
			fmt.Fprintf(os.Stderr, "加载内嵌前端资源失败: %v\n", err)
			return 1
		}
		staticFS = sub
	}

	var origins []string
	if strings.TrimSpace(*allowOrigin) != "" {
		for _, part := range strings.Split(*allowOrigin, ",") {
			if p := strings.TrimSpace(part); p != "" {
				origins = append(origins, p)
			}
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	var stopOnce sync.Once
	triggerStop := func(reason string) {
		stopOnce.Do(func() {
			if reason != "" {
				fmt.Fprintf(os.Stderr, "[tunnel-gui serve] 正在退出: %s\n", reason)
			}
			cancel()
		})
	}

	httpSrv, err := server.NewHTTPServer(svc, server.HTTPServerOptions{
		Host:             *host,
		Port:             *port,
		Token:            *token,
		NoAuth:           *noAuth,
		AllowOrigins:     origins,
		NoUI:             *noUI,
		StaticFS:         staticFS,
		InstallVPSScript: installVPSScript,
		OnShutdown:       func() { triggerStop("received HTTP /api/v1/shutdown") },
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "创建 HTTP 服务失败: %v\n", err)
		return 1
	}

	info, err := httpSrv.Start()
	if err != nil {
		fmt.Fprintf(os.Stderr, "启动 HTTP 服务失败: %v\n", err)
		return 1
	}

	// Emit single-line machine-readable JSON handshake to stdout immediately
	handshakeBytes, _ := json.Marshal(info)
	fmt.Println(string(handshakeBytes))
	_ = os.Stdout.Sync()

	if *autoStart {
		go func() {
			if _, err := svc.StartTunnel(svc.GetConfig()); err != nil {
				fmt.Fprintf(os.Stderr, "[tunnel-gui serve] 自动启动隧道失败: %v\n", err)
			}
		}()
	}

	// Signal + Parent/Stdin Watchdogs
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		select {
		case sig := <-sigCh:
			triggerStop("signal " + sig.String())
		case <-ctx.Done():
		}
	}()
	server.StartWatchdogs(ctx, *watchStdin, *parentPID, triggerStop)

	<-ctx.Done()

	shutCtx, shutCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer shutCancel()
	_ = httpSrv.Shutdown(shutCtx)
	svc.Shutdown()
	return 0
}

type cliEventEmitter struct {
	jsonMode bool
	mu       sync.Mutex
	lastURL  string
}

func (e *cliEventEmitter) Emit(eventName string, data ...interface{}) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.jsonMode {
		var payload interface{}
		if len(data) == 1 {
			payload = data[0]
		} else if len(data) > 1 {
			payload = data
		}
		line, err := json.Marshal(map[string]interface{}{
			"event": eventName,
			"data":  payload,
		})
		if err == nil {
			fmt.Println(string(line))
			_ = os.Stdout.Sync()
		}
		return
	}

	switch eventName {
	case tunnel.EventURL:
		if len(data) > 0 {
			if u, ok := data[0].(string); ok && u != "" && u != e.lastURL {
				e.lastURL = u
				fmt.Printf("✓ 公网地址已就绪: %s\n", u)
			}
		}
	case tunnel.EventStatus:
		if len(data) > 0 {
			if st, ok := data[0].(tunnel.StatusSnapshot); ok {
				if st.PublicURL != "" && st.PublicURL != e.lastURL {
					e.lastURL = st.PublicURL
					fmt.Printf("✓ 公网地址已就绪: %s\n", st.PublicURL)
				}
				if st.State == tunnel.StateError && st.Error != "" {
					fmt.Fprintf(os.Stderr, "✗ 隧道异常: %s\n", st.Error)
				}
			}
		}
	case tunnel.EventLog:
		if len(data) > 0 {
			if entry, ok := data[0].(tunnel.LogEntry); ok && entry.Stream == "system" {
				fmt.Fprintf(os.Stderr, "[%s] %s\n", entry.Timestamp, entry.Line)
			}
		}
	}
}

func runStartCmd(args []string) int {
	fsFlags := flag.NewFlagSet("start", flag.ContinueOnError)
	localTarget := fsFlags.String("local", "127.0.0.1:8787", "本机目标地址，格式 host:port 或 :port")
	provider := fsFlags.String("provider", config.ProviderCFQuick, "隧道引擎: cf-quick | cf-zt | frp-https | frp-tcp")
	scheme := fsFlags.String("scheme", config.SchemeHTTP, "本机服务协议: http | https")
	serverAddr := fsFlags.String("server", "", "FRP VPS 地址（IP 或域名）")
	serverPort := fsFlags.Int("server-port", config.DefaultServerPort, "FRP 服务端端口（默认 7000）")
	baseDomain := fsFlags.String("domain", "", "FRP HTTPS 基础域名")
	subdomain := fsFlags.String("subdomain", "", "FRP HTTPS 固定子域名（留空随机分配）")
	remotePort := fsFlags.Int("remote-port", 0, "FRP TCP 远程端口（0 表示自动分配）")
	token := fsFlags.String("token", "", "FRP 认证 Token")
	protocol := fsFlags.String("protocol", config.ProtocolTCP, "FRP 传输协议: tcp | wss | quic")
	cfToken := fsFlags.String("cf-token", "", "Cloudflare Zero Trust Token")
	cfProtocol := fsFlags.String("cf-protocol", config.CFProtocolHTTP2, "Cloudflare 传输协议: http2 | auto | quic")
	dataDir := fsFlags.String("data-dir", "", "可选数据目录（若未传 provider/local 等参数则沿用该目录 config.json）")
	noPrecheck := fsFlags.Bool("no-precheck", false, "跳过启动前本机端口预检")
	jsonMode := fsFlags.Bool("json", false, "以 NDJSON 格式逐行输出事件到 stdout")

	if err := fsFlags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	host, port, err := parseLocalTarget(*localTarget)
	if err != nil {
		fmt.Fprintf(os.Stderr, "无效的 --local 参数: %v\n", err)
		return 2
	}

	svc, err := server.NewService(server.ServiceOptions{
		DataDir:          *dataDir,
		InstallVPSScript: installVPSScript,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化失败: %v\n", err)
		return 1
	}

	emitter := &cliEventEmitter{jsonMode: *jsonMode}
	svc.Manager().SetEmitter(emitter)

	cfg := config.DefaultConfig()
	cfg.Provider = *provider
	cfg.PrecheckLocalPort = !*noPrecheck
	cfg.Tunnels = []config.TunnelProfile{
		{
			ID:         "tun-cli",
			Name:       config.DefaultTunnelName(*provider),
			Provider:   *provider,
			ServerAddr: *serverAddr,
			ServerPort: *serverPort,
			BaseDomain: *baseDomain,
			Token:      *token,
			Protocol:   *protocol,
			CFToken:    *cfToken,
			CFProtocol: *cfProtocol,
		},
	}
	cfg.Nodes = []config.LocalNode{
		{
			ID:         "node-cli",
			TunnelID:   "tun-cli",
			Name:       "CLI",
			Host:       host,
			Port:       port,
			Scheme:     *scheme,
			Enabled:    true,
			Subdomain:  *subdomain,
			RemotePort: *remotePort,
		},
	}
	cfg.Normalize()

	if (*provider == config.ProviderCFQuick || *provider == config.ProviderCFZeroTrust) && !svc.GetCFBinaryStatus().Installed {
		if !*jsonMode {
			fmt.Fprintln(os.Stderr, "未检测到 cloudflared，正在自动下载...")
		}
		if _, err := svc.DownloadCloudflared(); err != nil {
			fmt.Fprintf(os.Stderr, "下载 cloudflared 失败: %v\n", err)
			return 1
		}
	}

	if _, err := svc.StartTunnel(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "启动隧道失败: %v\n", err)
		return 1
	}

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	<-sigCh

	if !*jsonMode {
		fmt.Fprintln(os.Stderr, "\n正在停止隧道...")
	}
	svc.Shutdown()
	return 0
}

func parseLocalTarget(raw string) (string, int, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "127.0.0.1", config.DefaultLocalPort, nil
	}
	if strings.HasPrefix(s, ":") {
		s = "127.0.0.1" + s
	}
	if !strings.Contains(s, ":") {
		p, err := strconv.Atoi(s)
		if err != nil || p < 1 || p > 65535 {
			return "", 0, fmt.Errorf("端口号无效: %q", raw)
		}
		return "127.0.0.1", p, nil
	}
	h, pStr, err := net.SplitHostPort(s)
	if err != nil {
		return "", 0, err
	}
	p, err := strconv.Atoi(pStr)
	if err != nil || p < 1 || p > 65535 {
		return "", 0, fmt.Errorf("端口号超出范围 (1-65535): %q", pStr)
	}
	if h == "" {
		h = "127.0.0.1"
	}
	return h, p, nil
}
