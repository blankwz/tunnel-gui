package tunnel

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	frpclient "github.com/fatedier/frp/client"
	"github.com/fatedier/frp/client/proxy"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/fatedier/frp/pkg/config/v1/validation"
	"github.com/samber/lo"

	"tunnel-gui/internal/config"
	"tunnel-gui/internal/netutil"
)

const (
	maxFRPAutoRestarts      = 5
	frpHealthyResetDuration = 60 * time.Second
)

type frpProxyBinding struct {
	nodeID     string
	proxyName  string
	subdomain  string
	remotePort int
	scheme     string
	publicURL  string
	ready      bool
	failed     bool
}

// FRPProvider runs embedded fatedier/frp/client for both frp-https (multi-subdomain HTTPS)
// and frp-tcp (multi-port TCP direct) over a single multiplexed VPS connection.
type FRPProvider struct {
	providerID string // config.ProviderFRPHTTPS or config.ProviderFRPTCP

	mu           sync.Mutex
	cancel       context.CancelFunc
	svr          *frpclient.Service
	doneCh       chan struct{}
	stopCh       chan struct{}
	stopping     bool
	unhookLog    func()
	restartCount int

	activeCfg       config.Config
	activeCB        ProviderCallbacks
	activeBindings  map[string]*frpProxyBinding
	activeProxyCfgs map[string]v1.ProxyConfigurer
	runningNodes    map[string]config.LocalNode
}

// NewFRPProvider creates an FRP provider for the given mode ("frp-https" or "frp-tcp").
func NewFRPProvider(providerID string) *FRPProvider {
	return &FRPProvider{
		providerID:      providerID,
		activeBindings:  make(map[string]*frpProxyBinding),
		activeProxyCfgs: make(map[string]v1.ProxyConfigurer),
		runningNodes:    make(map[string]config.LocalNode),
	}
}

func (p *FRPProvider) ID() string {
	return p.providerID
}

func (p *FRPProvider) Start(cfg config.Config, cb ProviderCallbacks) error {
	p.mu.Lock()
	if p.cancel != nil {
		p.mu.Unlock()
		return errors.New("FRP 隧道正在运行中")
	}
	p.stopping = false
	p.restartCount = 0
	p.stopCh = make(chan struct{})
	p.mu.Unlock()

	return p.startInternal(cfg, cb, true)
}

func (p *FRPProvider) startInternal(cfg config.Config, cb ProviderCallbacks, runPrecheck bool) error {
	cfg.Normalize()
	isHTTPS := p.providerID == config.ProviderFRPHTTPS

	if isHTTPS {
		if !cfg.IsVPSConfigured() {
			return errors.New("请先点击中间「隧道节点」配置 VPS 地址、基础域名和 Token（或一键部署 VPS）")
		}
	} else {
		if !cfg.IsVPSTCPConfigured() {
			return errors.New("请先点击中间「隧道节点」配置 VPS 地址和 Token")
		}
		if cfg.Protocol == config.ProtocolWSS {
			return errors.New("WSS 协议依赖基础域名与 Caddy 443 HTTPS，无域名直连模式请使用 TCP 或 QUIC")
		}
	}

	nodes := cfg.EnabledNodes()
	if len(nodes) == 0 {
		return errors.New("请至少启用一个本机端口节点")
	}

	// Optional precheck for all enabled local nodes
	if runPrecheck && cfg.PrecheckLocalPort {
		for _, node := range nodes {
			if err := ProbeLocalTarget(node.Host, node.Port, 800*time.Millisecond); err != nil {
				hint := &ErrorHint{
					Code:     "local_port_unreachable",
					Segment:  SegmentLocal,
					Title:    fmt.Sprintf("本机 %s:%d 未检测到监听服务", node.Host, node.Port),
					Detail:   "启动前连通预检失败。请先启动本地服务，或点击「跳过检查直接启动」。",
					QuickFix: "ignore_precheck",
				}
				cb.UpdateNode(NodeStatus{
					NodeID:    node.ID,
					State:     StateError,
					Error:     err.Error(),
					ErrorHint: hint,
				})
				cb.UpdateGlobal(StateError, err.Error(), hint)
				cb.EmitLog("system", err.Error())
				return err
			}
		}
	}

	commonCfg, proxyCfgs, bindings, err := BuildMultiFRPConfigs(cfg, nodes, isHTTPS)
	if err != nil {
		return err
	}

	if warnings, err := validation.ValidateAllClientConfig(commonCfg, proxyCfgs, nil); err != nil {
		return fmt.Errorf("frp 参数校验失败: %w", err)
	} else if warnings != nil {
		cb.EmitLog("system", fmt.Sprintf("配置提示: %v", warnings))
	}

	svr, err := frpclient.NewService(frpclient.ServiceOptions{
		Common:           commonCfg,
		ProxyCfgs:        proxyCfgs,
		ConnectorCreator: newSmartConnector,
	})
	if err != nil {
		return fmt.Errorf("初始化内嵌 frp 客户端失败: %w", err)
	}

	tunBypassed := (commonCfg.Transport.Protocol == "tcp" || commonCfg.Transport.Protocol == "wss") &&
		!netutil.IsLoopbackHost(commonCfg.ServerAddr) &&
		netutil.HasActiveTUN()

	p.mu.Lock()
	if p.stopping {
		p.mu.Unlock()
		svr.Close()
		return nil
	}
	if p.cancel != nil {
		p.mu.Unlock()
		svr.Close()
		return errors.New("FRP 隧道正在运行中")
	}
	ctx, cancel := context.WithCancel(context.Background())
	doneCh := make(chan struct{})
	p.cancel = cancel
	p.svr = svr
	p.doneCh = doneCh
	p.activeCfg = cfg
	p.activeCB = cb
	p.activeBindings = make(map[string]*frpProxyBinding, len(bindings))
	p.activeProxyCfgs = make(map[string]v1.ProxyConfigurer, len(bindings))
	p.runningNodes = make(map[string]config.LocalNode, len(nodes))
	for _, n := range nodes {
		p.runningNodes[n.ID] = n
	}
	for i, b := range bindings {
		p.activeBindings[b.nodeID] = b
		p.activeProxyCfgs[b.nodeID] = proxyCfgs[i]
	}
	reconnCount := p.restartCount

	var lastHint *ErrorHint
	var hintMu sync.Mutex
	serverAddrMatch := strings.ToLower(strings.TrimSpace(commonCfg.ServerAddr))
	p.unhookLog = registerFrpLogSink(func(line string) {
		if !p.lineBelongsToSelf(line, serverAddrMatch) {
			return
		}
		cb.EmitLog("frpc", line)
		if h := DiagnoseFRPError(line, cfg.Protocol); h != nil {
			hintMu.Lock()
			changed := lastHint == nil || lastHint.Code != h.Code
			lastHint = h
			hintMu.Unlock()
			if changed {
				cb.UpdateGlobal(StateStarting, "", h)
			}
		}
	})
	p.mu.Unlock()

	if cb.UpdateTunnelMeta != nil {
		cb.UpdateTunnelMeta(commonCfg.Transport.Protocol, tunBypassed, reconnCount)
	}
	cb.SetSecrets([]string{cfg.Token})
	for _, b := range bindings {
		cb.UpdateNode(NodeStatus{
			NodeID:         b.nodeID,
			State:          StateStarting,
			Subdomain:      b.subdomain,
			RemotePort:     b.remotePort,
			ReconnectCount: reconnCount,
		})
	}
	bypassTag := ""
	if tunBypassed {
		bypassTag = ", tun-bypass=on"
	}
	cb.EmitLog("system", fmt.Sprintf(
		"正在连接 VPS %s:%d (mode=%s, protocol=%s%s, nodes=%d, token=***)",
		commonCfg.ServerAddr, commonCfg.ServerPort, p.providerID, cfg.Protocol, bypassTag, len(bindings),
	))

	runErrCh := make(chan error, 1)
	go func() {
		runErrCh <- svr.Run(ctx)
	}()

	go p.watchLifecycle(ctx, cancel, svr, doneCh, runErrCh, cb, &hintMu, &lastHint, commonCfg.Transport.Protocol, tunBypassed)
	return nil
}

// lineBelongsToSelf avoids cross-tunnel log pollution when multiple FRP tunnels run concurrently.
func (p *FRPProvider) lineBelongsToSelf(line, serverAddrLower string) bool {
	if activeFrpLogSinkCount() <= 1 {
		return true
	}
	lower := strings.ToLower(line)
	if serverAddrLower != "" && strings.Contains(lower, serverAddrLower) {
		return true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, b := range p.activeBindings {
		if b.proxyName != "" && strings.Contains(line, b.proxyName) {
			return true
		}
	}
	// If line mentions another proxy name (tg-...), filter it out; otherwise keep generic frpc errors.
	if strings.Contains(line, "[tg-") {
		return false
	}
	return true
}

// StartNode starts a single LocalNode: if frpc is already running, hot-adds it via UpdateAllConfigurer;
// otherwise starts frpc with just that single node.
func (p *FRPProvider) StartNode(cfg config.Config, nodeID string, cb ProviderCallbacks) error {
	cfg.Normalize()
	var target *config.LocalNode
	for i := range cfg.Nodes {
		if cfg.Nodes[i].ID == nodeID {
			n := cfg.Nodes[i]
			n.Enabled = true
			target = &n
			break
		}
	}
	if target == nil {
		return fmt.Errorf("未找到节点: %s", nodeID)
	}

	p.mu.Lock()
	svr := p.svr
	_, alreadyRunning := p.activeBindings[nodeID]
	p.mu.Unlock()

	if alreadyRunning {
		return nil
	}

	// If frpc is not running yet, start frpc with just this single node
	if svr == nil {
		singleCfg := cfg
		singleCfg.Nodes = []config.LocalNode{*target}
		return p.Start(singleCfg, cb)
	}

	// Optional precheck for the newly added node
	if cfg.PrecheckLocalPort {
		if err := ProbeLocalTarget(target.Host, target.Port, 800*time.Millisecond); err != nil {
			hint := &ErrorHint{
				Code:     "local_port_unreachable",
				Segment:  SegmentLocal,
				Title:    fmt.Sprintf("本机 %s:%d 未检测到监听服务", target.Host, target.Port),
				Detail:   "启动前连通预检失败。请先启动本地服务，或点击「跳过检查直接启动」。",
				QuickFix: "ignore_precheck",
			}
			cb.UpdateNode(NodeStatus{NodeID: nodeID, State: StateError, Error: err.Error(), ErrorHint: hint})
			return err
		}
	}

	isHTTPS := p.providerID == config.ProviderFRPHTTPS
	_, newProxies, newBindings, err := BuildMultiFRPConfigs(cfg, []config.LocalNode{*target}, isHTTPS)
	if err != nil {
		return err
	}

	p.mu.Lock()
	if p.svr == nil {
		p.mu.Unlock()
		singleCfg := cfg
		singleCfg.Nodes = []config.LocalNode{*target}
		return p.Start(singleCfg, cb)
	}
	p.activeBindings[nodeID] = newBindings[0]
	p.activeProxyCfgs[nodeID] = newProxies[0]
	p.runningNodes[nodeID] = *target
	allProxies := make([]v1.ProxyConfigurer, 0, len(p.activeProxyCfgs))
	for _, pc := range p.activeProxyCfgs {
		allProxies = append(allProxies, pc)
	}
	svr = p.svr
	p.mu.Unlock()

	cb.UpdateNode(NodeStatus{
		NodeID:     nodeID,
		State:      StateStarting,
		Subdomain:  newBindings[0].subdomain,
		RemotePort: newBindings[0].remotePort,
	})
	if err := svr.UpdateAllConfigurer(allProxies, nil); err != nil {
		p.mu.Lock()
		delete(p.activeBindings, nodeID)
		delete(p.activeProxyCfgs, nodeID)
		delete(p.runningNodes, nodeID)
		p.mu.Unlock()
		cb.UpdateNode(NodeStatus{NodeID: nodeID, State: StateError, Error: err.Error()})
		return err
	}
	cb.EmitLog("system", fmt.Sprintf("热加载新线路 [:%d] → %s", target.Port, newBindings[0].publicURL))
	return nil
}

// StopNode hot-removes a single LocalNode from the live frpc service; stops frpc if it was the last node.
func (p *FRPProvider) StopNode(nodeID string) error {
	p.mu.Lock()
	if p.svr == nil {
		p.mu.Unlock()
		return nil
	}
	if _, exists := p.activeBindings[nodeID]; !exists {
		p.mu.Unlock()
		return nil
	}
	delete(p.activeBindings, nodeID)
	delete(p.activeProxyCfgs, nodeID)
	delete(p.runningNodes, nodeID)
	remaining := len(p.activeProxyCfgs)
	allProxies := make([]v1.ProxyConfigurer, 0, remaining)
	for _, pc := range p.activeProxyCfgs {
		allProxies = append(allProxies, pc)
	}
	svr := p.svr
	cb := p.activeCB
	p.mu.Unlock()

	if remaining == 0 {
		return p.Stop()
	}

	if err := svr.UpdateAllConfigurer(allProxies, nil); err != nil {
		return err
	}
	cb.UpdateNode(NodeStatus{NodeID: nodeID, State: StateStopped})
	cb.EmitLog("system", fmt.Sprintf("已热停用单条线路 [%s]", nodeID))
	return nil
}

func (p *FRPProvider) scheduleReconnect(lastErr string, lastHint *ErrorHint, protocol string, tunBypassed bool) bool {
	// Do not auto-reconnect on fatal config/auth/conflict errors
	if lastHint != nil && (lastHint.Code == "invalid_token" || lastHint.Code == "server_vhost_disabled" || lastHint.Code == "subdomain_conflict") {
		return false
	}

	p.mu.Lock()
	if p.stopping || p.restartCount >= maxFRPAutoRestarts || len(p.runningNodes) == 0 {
		p.mu.Unlock()
		return false
	}
	p.restartCount++
	attempt := p.restartCount
	stopCh := p.stopCh
	nextCfg := p.activeCfg
	nodes := make([]config.LocalNode, 0, len(p.runningNodes))
	for _, n := range p.runningNodes {
		n.Enabled = true
		nodes = append(nodes, n)
	}
	nextCfg.Nodes = nodes
	cb := p.activeCB
	p.mu.Unlock()

	// Clear cached physical NIC before reconnecting in case Wi-Fi/TUN changed
	netutil.ClearPreferredIfaceCache()

	backoffs := []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second, 15 * time.Second, 20 * time.Second}
	backoff := backoffs[len(backoffs)-1]
	if attempt-1 < len(backoffs) {
		backoff = backoffs[attempt-1]
	}

	cb.EmitLog("system", fmt.Sprintf("⚠ FRP 隧道连接中断（%s），%v 后自动第 %d/%d 次重连...", lastErr, backoff, attempt, maxFRPAutoRestarts))
	if cb.UpdateTunnelMeta != nil {
		cb.UpdateTunnelMeta(protocol, tunBypassed, attempt)
	}
	cb.UpdateGlobal(StateStarting, "", lastHint)

	go func() {
		select {
		case <-stopCh:
			return
		case <-time.After(backoff):
		}

		p.mu.Lock()
		if p.stopping {
			p.mu.Unlock()
			return
		}
		p.mu.Unlock()

		if err := p.startInternal(nextCfg, cb, false); err != nil {
			cb.EmitLog("system", "FRP 自动重连失败: "+err.Error())
			cb.UpdateGlobal(StateError, err.Error(), lastHint)
		}
	}()
	return true
}

func (p *FRPProvider) watchLifecycle(
	ctx context.Context,
	cancel context.CancelFunc,
	svr *frpclient.Service,
	doneCh chan struct{},
	runErrCh chan error,
	cb ProviderCallbacks,
	hintMu *sync.Mutex,
	lastHint **ErrorHint,
	activeProto string,
	tunBypassed bool,
) {
	exporter := svr.StatusExporter()
	ticker := time.NewTicker(80 * time.Millisecond)
	defer ticker.Stop()

	var finalErr error
	globalMarkedRunning := false
	var runningSince time.Time
	resetDone := false

loop:
	for {
		select {
		case err := <-runErrCh:
			finalErr = err
			break loop
		case <-ticker.C:
			p.mu.Lock()
			bindings := make([]*frpProxyBinding, 0, len(p.activeBindings))
			for _, b := range p.activeBindings {
				bindings = append(bindings, b)
			}
			reconnCount := p.restartCount
			p.mu.Unlock()

			allReady := len(bindings) > 0
			anyReady := false
			failedCount := 0
			var lastNodeErr string
			for _, b := range bindings {
				ws, ok := exporter.GetProxyStatus(b.proxyName)
				if !ok || ws == nil {
					allReady = false
					continue
				}
				switch ws.Phase {
				case proxy.ProxyPhaseRunning:
					anyReady = true
					if !b.ready {
						b.ready = true
						b.failed = false
						pubURL := b.publicURL
						remotePort := b.remotePort
						// For FRP TCP with auto-allocated remote port, parse port from ws.RemoteAddr
						// and ALWAYS combine with ServerAddr + scheme (frps often returns ":41235" with empty host).
						if p.providerID == config.ProviderFRPTCP && ws.RemoteAddr != "" {
							if _, portStr, err := net.SplitHostPort(ws.RemoteAddr); err == nil {
								if rp, perr := strconv.Atoi(portStr); perr == nil && rp > 0 {
									remotePort = rp
									p.mu.Lock()
									host := p.activeCfg.ServerAddr
									p.mu.Unlock()
									prefix := ""
									if b.scheme == config.SchemeHTTP || b.scheme == config.SchemeHTTPS {
										prefix = b.scheme + "://"
									}
									pubURL = fmt.Sprintf("%s%s:%d", prefix, host, rp)
								}
							}
						}
						cb.UpdateNode(NodeStatus{
							NodeID:         b.nodeID,
							State:          StateRunning,
							PublicURL:      pubURL,
							Subdomain:      b.subdomain,
							RemotePort:     remotePort,
							ReconnectCount: reconnCount,
						})
						cb.EmitLog("system", fmt.Sprintf("节点已上线 → %s", pubURL))
					}
				case proxy.ProxyPhaseStartErr:
					failedCount++
					allReady = false
					errMsg := strings.TrimSpace(ws.Err)
					if errMsg == "" {
						errMsg = "代理注册失败"
					}
					lastNodeErr = errMsg
					if !b.failed {
						b.failed = true
						hint := DiagnoseFRPError(errMsg, p.activeCfg.Protocol)
						cb.UpdateNode(NodeStatus{
							NodeID:    b.nodeID,
							State:     StateError,
							Error:     errMsg,
							ErrorHint: hint,
						})
						cb.EmitLog("system", fmt.Sprintf("单条线路 [%s] 注册失败: %s（不影响其他健康线路）", b.nodeID, errMsg))
					}
				default:
					allReady = false
				}
			}

			// Only tear down the whole FRP tunnel if EVERY active binding failed.
			if len(bindings) > 0 && failedCount == len(bindings) {
				finalErr = errors.New(lastNodeErr)
				cancel()
				select {
				case <-runErrCh:
				case <-time.After(2 * time.Second):
				}
				break loop
			}

			if (allReady || anyReady) && !globalMarkedRunning {
				globalMarkedRunning = true
				runningSince = time.Now()
				cb.UpdateGlobal(StateRunning, "", nil)
			}
			// Reset reconnect counter after sustained healthy runtime (60s)
			if globalMarkedRunning && !resetDone && reconnCount > 0 && time.Since(runningSince) >= frpHealthyResetDuration {
				resetDone = true
				p.mu.Lock()
				p.restartCount = 0
				p.mu.Unlock()
				if cb.UpdateTunnelMeta != nil {
					cb.UpdateTunnelMeta(activeProto, tunBypassed, 0)
				}
			}
		}
	}

	p.mu.Lock()
	wasStopping := p.stopping
	if p.unhookLog != nil {
		p.unhookLog()
		p.unhookLog = nil
	}
	finalBindings := make([]*frpProxyBinding, 0, len(p.activeBindings))
	for _, b := range p.activeBindings {
		finalBindings = append(finalBindings, b)
	}
	p.cancel = nil
	p.svr = nil
	p.activeBindings = make(map[string]*frpProxyBinding)
	p.activeProxyCfgs = make(map[string]v1.ProxyConfigurer)
	p.mu.Unlock()

	if wasStopping || (errors.Is(ctx.Err(), context.Canceled) && finalErr == nil) {
		p.mu.Lock()
		p.stopping = false
		p.runningNodes = make(map[string]config.LocalNode)
		p.mu.Unlock()
		for _, b := range finalBindings {
			cb.UpdateNode(NodeStatus{NodeID: b.nodeID, State: StateStopped})
		}
		cb.UpdateGlobal(StateStopped, "", nil)
		cb.EmitLog("system", "FRP 隧道已停止")
	} else {
		errMsg := "FRP 隧道意外退出"
		if finalErr != nil {
			errMsg = strings.TrimSpace(finalErr.Error())
		}
		hintMu.Lock()
		h := *lastHint
		hintMu.Unlock()
		if h == nil {
			h = DiagnoseFRPError(errMsg, p.activeCfg.Protocol)
		}
		if !p.scheduleReconnect(errMsg, h, activeProto, tunBypassed) {
			p.mu.Lock()
			p.runningNodes = make(map[string]config.LocalNode)
			p.mu.Unlock()
			for _, b := range finalBindings {
				if !b.failed {
					cb.UpdateNode(NodeStatus{
						NodeID:    b.nodeID,
						State:     StateError,
						Error:     errMsg,
						ErrorHint: h,
					})
				}
			}
			cb.UpdateGlobal(StateError, errMsg, h)
			cb.EmitLog("system", "隧道异常退出: "+errMsg)
		}
	}

	close(doneCh)
}

func (p *FRPProvider) Stop() error {
	p.mu.Lock()
	p.stopping = true
	if p.stopCh != nil {
		select {
		case <-p.stopCh:
		default:
			close(p.stopCh)
		}
	}
	if p.cancel == nil {
		p.runningNodes = make(map[string]config.LocalNode)
		p.mu.Unlock()
		return nil
	}
	cancel := p.cancel
	svr := p.svr
	doneCh := p.doneCh
	p.mu.Unlock()

	cancel()
	select {
	case <-doneCh:
		return nil
	case <-time.After(2 * time.Second):
	}
	if svr != nil {
		svr.Close()
	}
	select {
	case <-doneCh:
	case <-time.After(1 * time.Second):
	}
	return nil
}

func makeUniqueProxyName(prefix string) (string, error) {
	buf := make([]byte, 3)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return fmt.Sprintf("tg-%s-%s", prefix, hex.EncodeToString(buf)), nil
}

// BuildMultiFRPConfigs converts unified Config + enabled LocalNodes into embedded frp v1 configs.
func BuildMultiFRPConfigs(cfg config.Config, nodes []config.LocalNode, isHTTPS bool) (*v1.ClientCommonConfig, []v1.ProxyConfigurer, []*frpProxyBinding, error) {
	cfg.Normalize()

	transportProto := cfg.Protocol
	if transportProto == "" {
		transportProto = config.ProtocolTCP
	}
	tlsEnable := transportProto != config.ProtocolWSS

	// WSS tunnels through Caddy on HTTPS :443 at BaseDomain (/~!frp),
	// whereas TCP/QUIC connect directly to frps on ServerAddr:ServerPort (default 7000).
	// Keep cfg.ServerAddr (often a real VPS IP) so we avoid local Fake-IP TUN DNS hijacking,
	// while passing BaseDomain via TLS.ServerName for TLS SNI and WebSocket Host header.
	serverAddr := cfg.ServerAddr
	serverPort := cfg.ServerPort
	if transportProto == config.ProtocolWSS {
		if serverAddr == "" && cfg.BaseDomain != "" {
			serverAddr = cfg.BaseDomain
		}
		if serverPort == config.DefaultServerPort || serverPort <= 0 {
			serverPort = 443
		}
	}

	common := &v1.ClientCommonConfig{
		ServerAddr:    serverAddr,
		ServerPort:    serverPort,
		LoginFailExit: lo.ToPtr(true),
		Auth: v1.AuthClientConfig{
			Method: v1.AuthMethodToken,
			Token:  cfg.Token,
		},
		Transport: v1.ClientTransportConfig{
			Protocol:          transportProto,
			DialServerTimeout: 10,
			HeartbeatInterval: 15,
			HeartbeatTimeout:  45,
			TCPMux:            lo.ToPtr(true),
			TLS: v1.TLSClientConfig{
				Enable:                    lo.ToPtr(tlsEnable),
				DisableCustomTLSFirstByte: lo.ToPtr(true),
			},
		},
	}
	if transportProto == config.ProtocolWSS && cfg.BaseDomain != "" {
		common.Transport.TLS.ServerName = cfg.BaseDomain
	}
	common.Complete()

	proxyCfgs := make([]v1.ProxyConfigurer, 0, len(nodes))
	bindings := make([]*frpProxyBinding, 0, len(nodes))

	for _, node := range nodes {
		if isHTTPS {
			sub := config.CleanSubdomainInput(node.Subdomain, cfg.BaseDomain)
			if sub == "" {
				var err error
				sub, err = GenerateRandomSubdomain()
				if err != nil {
					return nil, nil, nil, err
				}
			} else if err := ValidateSubdomain(sub); err != nil {
				return nil, nil, nil, fmt.Errorf("节点 :%d 子域名无效: %w", node.Port, err)
			}

			proxyName, err := makeUniqueProxyName(sub)
			if err != nil {
				return nil, nil, nil, err
			}

			hostHeaderRewrite := ""
			if cfg.RewriteHostHeader {
				hostHeaderRewrite = net.JoinHostPort(node.Host, strconv.Itoa(node.Port))
			}

			publicHost := fmt.Sprintf("%s.%s", sub, cfg.BaseDomain)
			forwardedHeaders := v1.HeaderOperations{
				Set: map[string]string{
					"X-Forwarded-Proto": "https",
					"X-Forwarded-Host":  publicHost,
				},
			}

			httpCfg := &v1.HTTPProxyConfig{
				ProxyBaseConfig: v1.ProxyBaseConfig{
					Name: proxyName,
					Type: string(v1.ProxyTypeHTTP),
					Transport: v1.ProxyTransport{
						UseCompression: cfg.UseCompression,
					},
				},
				DomainConfig: v1.DomainConfig{
					SubDomain: sub,
				},
			}
			if node.Scheme == config.SchemeHTTPS {
				httpCfg.Plugin = v1.TypedClientPluginOptions{
					Type: v1.PluginHTTP2HTTPS,
					ClientPluginOptions: &v1.HTTP2HTTPSPluginOptions{
						Type:              v1.PluginHTTP2HTTPS,
						LocalAddr:         net.JoinHostPort(node.Host, strconv.Itoa(node.Port)),
						HostHeaderRewrite: hostHeaderRewrite,
						RequestHeaders:    forwardedHeaders,
					},
				}
			} else {
				httpCfg.LocalIP = node.Host
				httpCfg.LocalPort = node.Port
				httpCfg.HostHeaderRewrite = hostHeaderRewrite
				httpCfg.RequestHeaders = forwardedHeaders
			}
			httpCfg.Complete("")

			proxyCfgs = append(proxyCfgs, httpCfg)
			bindings = append(bindings, &frpProxyBinding{
				nodeID:    node.ID,
				proxyName: proxyName,
				subdomain: sub,
				publicURL: fmt.Sprintf("https://%s", publicHost),
			})
		} else {
			// FRP TCP direct mode (no domain required)
			proxyName, err := makeUniqueProxyName(fmt.Sprintf("tcp%d", node.Port))
			if err != nil {
				return nil, nil, nil, err
			}
			remotePort := node.RemotePort
			tcpCfg := &v1.TCPProxyConfig{
				ProxyBaseConfig: v1.ProxyBaseConfig{
					Name: proxyName,
					Type: string(v1.ProxyTypeTCP),
					ProxyBackend: v1.ProxyBackend{
						LocalIP:   node.Host,
						LocalPort: node.Port,
					},
					Transport: v1.ProxyTransport{
						UseCompression: cfg.UseCompression,
					},
				},
				RemotePort: remotePort,
			}
			tcpCfg.Complete("")

			pubURL := ""
			if remotePort > 0 {
				schemePrefix := ""
				if node.Scheme == config.SchemeHTTP || node.Scheme == config.SchemeHTTPS {
					schemePrefix = node.Scheme + "://"
				}
				pubURL = fmt.Sprintf("%s%s:%d", schemePrefix, cfg.ServerAddr, remotePort)
			}

			proxyCfgs = append(proxyCfgs, tcpCfg)
			bindings = append(bindings, &frpProxyBinding{
				nodeID:     node.ID,
				proxyName:  proxyName,
				remotePort: remotePort,
				scheme:     node.Scheme,
				publicURL:  pubURL,
			})
		}
	}

	return common, proxyCfgs, bindings, nil
}
