package tunnel

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"

	"tunnel-gui/internal/config"
)

const (
	quicFallbackThreshold   = 3
	quicFallbackWindow      = 45 * time.Second
	maxCFAutoRestarts       = 3
	cfHealthyResetDuration  = 60 * time.Second
)

type cfInstance struct {
	nodeID string
	node   config.LocalNode
	cmd    *exec.Cmd
	guard  *processGuard
	doneCh chan struct{}
}

// isQUICTimeoutLine detects the classic cloudflared UDP/QUIC stall/timeout errors.
func isQUICTimeoutLine(line string) bool {
	lower := strings.ToLower(line)
	return strings.Contains(lower, "failed to accept quic stream") ||
		strings.Contains(lower, "failed to dial a quic connection") ||
		strings.Contains(lower, "failed to dial to edge with quic") ||
		(strings.Contains(lower, "quic") && strings.Contains(lower, "no recent network activity"))
}

// quicFailureTracker records recent QUIC timeout events within a sliding time window.
type quicFailureTracker struct {
	mu    sync.Mutex
	times []time.Time
}

func (q *quicFailureTracker) Record(now time.Time) int {
	q.mu.Lock()
	defer q.mu.Unlock()
	cutoff := now.Add(-quicFallbackWindow)
	kept := q.times[:0]
	for _, ts := range q.times {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	kept = append(kept, now)
	q.times = kept
	return len(q.times)
}

// CFProvider manages cloudflared subprocesses for both cf-quick (one process per enabled LocalNode)
// and cf-zt (single Zero Trust token process), protected by Windows Job Objects, with automatic
// QUIC -> HTTP/2 self-healing fallback and transient-exit backoff reconnect.
type CFProvider struct {
	providerID string // config.ProviderCFQuick or config.ProviderCFZeroTrust

	mu           sync.Mutex
	instances    []*cfInstance
	stopping     bool
	stopCh       chan struct{}
	fallbackOnce bool
	restartCount int
	nodeRestarts map[string]int
	pendingReconn int
	activeCfg    config.Config
	activeCB     ProviderCallbacks
	manualStopID map[string]bool
	runningNodes map[string]config.LocalNode
}

// NewCFProvider creates a Cloudflare provider for the given mode ("cf-quick" or "cf-zt").
func NewCFProvider(providerID string) *CFProvider {
	return &CFProvider{
		providerID:   providerID,
		manualStopID: make(map[string]bool),
		nodeRestarts: make(map[string]int),
		runningNodes: make(map[string]config.LocalNode),
	}
}

func (p *CFProvider) ID() string {
	return p.providerID
}

func (p *CFProvider) Start(cfg config.Config, cb ProviderCallbacks) error {
	cfg.Normalize()
	if strings.TrimSpace(cb.BinaryPath) == "" {
		return errors.New("未检测到 cloudflared，请先点击中间「隧道节点」一键下载")
	}

	p.mu.Lock()
	if len(p.instances) > 0 {
		p.mu.Unlock()
		return errors.New("Cloudflare 隧道正在运行中")
	}
	p.stopping = false
	p.fallbackOnce = false
	p.restartCount = 0
	p.pendingReconn = 0
	p.nodeRestarts = make(map[string]int)
	p.manualStopID = make(map[string]bool)
	p.runningNodes = make(map[string]config.LocalNode)
	p.stopCh = make(chan struct{})
	p.activeCfg = cfg
	p.activeCB = cb
	p.mu.Unlock()

	return p.launch(cfg, cb, true)
}

// StartNode launches a single LocalNode's cloudflared process without affecting other running nodes.
func (p *CFProvider) StartNode(cfg config.Config, nodeID string, cb ProviderCallbacks) error {
	cfg.Normalize()
	if strings.TrimSpace(cb.BinaryPath) == "" {
		return errors.New("未检测到 cloudflared，请先点击中间「隧道节点」一键下载")
	}
	if p.providerID == config.ProviderCFZeroTrust {
		return p.Start(cfg, cb)
	}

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
	for _, inst := range p.instances {
		if inst.nodeID == nodeID {
			p.mu.Unlock()
			return nil // already running
		}
	}
	p.stopping = false
	delete(p.manualStopID, nodeID)
	if p.stopCh == nil {
		p.stopCh = make(chan struct{})
	} else {
		select {
		case <-p.stopCh:
			p.stopCh = make(chan struct{})
		default:
		}
	}
	p.activeCfg = cfg
	p.activeCB = cb
	p.mu.Unlock()

	singleCfg := cfg
	singleCfg.Nodes = []config.LocalNode{*target}
	return p.startQuick(singleCfg, cb, true)
}

// StopNode stops a single LocalNode's cloudflared process while keeping other lines alive.
func (p *CFProvider) StopNode(nodeID string) error {
	if p.providerID == config.ProviderCFZeroTrust {
		return p.Stop()
	}

	p.mu.Lock()
	var target *cfInstance
	kept := make([]*cfInstance, 0, len(p.instances))
	for _, inst := range p.instances {
		if inst.nodeID == nodeID {
			target = inst
		} else {
			kept = append(kept, inst)
		}
	}
	if target == nil {
		p.mu.Unlock()
		return nil
	}
	p.instances = kept
	p.manualStopID[nodeID] = true
	delete(p.runningNodes, nodeID)
	delete(p.nodeRestarts, nodeID)
	noMore := len(kept) == 0 && p.pendingReconn == 0
	cb := p.activeCB
	p.mu.Unlock()

	if target.guard != nil {
		target.guard.Terminate()
	} else if target.cmd != nil && target.cmd.Process != nil {
		_ = target.cmd.Process.Kill()
	}
	select {
	case <-target.doneCh:
	case <-time.After(2 * time.Second):
	}

	cb.UpdateNode(NodeStatus{NodeID: nodeID, State: StateStopped})
	cb.EmitLog("system", fmt.Sprintf("已停止单条线路 [%s]", nodeID))
	if noMore {
		cb.UpdateGlobal(StateStopped, "", nil)
	}
	return nil
}

func (p *CFProvider) launch(cfg config.Config, cb ProviderCallbacks, runPrecheck bool) error {
	if p.providerID == config.ProviderCFQuick {
		return p.startQuick(cfg, cb, runPrecheck)
	}
	return p.startZeroTrust(cfg, cb)
}

// triggerHTTP2Fallback stops the current QUIC-stalled instance(s) and restarts with --protocol http2.
func (p *CFProvider) triggerHTTP2Fallback() {
	p.mu.Lock()
	if p.stopping || p.fallbackOnce || p.activeCfg.CFProtocol == config.CFProtocolHTTP2 {
		p.mu.Unlock()
		return
	}
	p.fallbackOnce = true
	nextCfg := p.activeCfg
	nextCfg.CFProtocol = config.CFProtocolHTTP2
	if p.providerID == config.ProviderCFQuick && len(p.runningNodes) > 0 {
		nodes := make([]config.LocalNode, 0, len(p.runningNodes))
		for _, n := range p.runningNodes {
			n.Enabled = true
			nodes = append(nodes, n)
		}
		nextCfg.Nodes = nodes
	}
	p.activeCfg = nextCfg
	cb := p.activeCB
	insts := append([]*cfInstance(nil), p.instances...)
	p.instances = nil
	p.mu.Unlock()

	cb.EmitLog("system", "⚡ 检测到 QUIC/UDP 连续超时，正在自动切换为更稳定的 HTTP/2 (TCP 443) 协议重连...")
	if cb.UpdateTunnelMeta != nil {
		cb.UpdateTunnelMeta(config.CFProtocolHTTP2, false, -1)
	}
	cb.UpdateGlobal(StateStarting, "", nil)

	// Terminate stalled QUIC processes
	for _, inst := range insts {
		if inst.guard != nil {
			inst.guard.Terminate()
		} else if inst.cmd != nil && inst.cmd.Process != nil {
			_ = inst.cmd.Process.Kill()
		}
	}
	for _, inst := range insts {
		select {
		case <-inst.doneCh:
		case <-time.After(2 * time.Second):
		}
	}

	p.mu.Lock()
	if p.stopping {
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()

	if err := p.launch(nextCfg, cb, false); err != nil {
		cb.EmitLog("system", "自动切换 HTTP/2 重连失败: "+err.Error())
		cb.UpdateGlobal(StateError, err.Error(), nil)
	}
}

func (p *CFProvider) scheduleReconnect(lastErr string, lastHint *ErrorHint) bool {
	// Never auto-reconnect on fatal auth/rate-limit errors
	if lastHint != nil && (lastHint.Code == "invalid_cf_token" || lastHint.Code == "rate_limit_429") {
		return false
	}

	p.mu.Lock()
	if p.stopping || p.restartCount >= maxCFAutoRestarts {
		p.mu.Unlock()
		return false
	}
	p.restartCount++
	attempt := p.restartCount
	stopCh := p.stopCh
	nextCfg := p.activeCfg
	// If we're retrying after a crash/network drop, prefer HTTP/2 for resilience
	if nextCfg.CFProtocol != config.CFProtocolHTTP2 {
		nextCfg.CFProtocol = config.CFProtocolHTTP2
		p.activeCfg = nextCfg
	}
	cb := p.activeCB
	p.mu.Unlock()

	backoff := time.Duration(attempt*attempt+1) * time.Second // 2s, 5s, 10s
	cb.EmitLog("system", fmt.Sprintf("⚠ 隧道连接中断（%s），%v 后自动第 %d/%d 次重连（HTTP/2）...", lastErr, backoff, attempt, maxCFAutoRestarts))
	if cb.UpdateTunnelMeta != nil {
		cb.UpdateTunnelMeta(config.CFProtocolHTTP2, false, attempt)
	}
	cb.UpdateGlobal(StateStarting, "", nil)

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

		if err := p.launch(nextCfg, cb, false); err != nil {
			cb.EmitLog("system", "自动重连失败: "+err.Error())
			cb.UpdateGlobal(StateError, err.Error(), lastHint)
		}
	}()
	return true
}

// scheduleNodeReconnect restarts only the single failed CF Quick node without interrupting other healthy lines.
func (p *CFProvider) scheduleNodeReconnect(node config.LocalNode, lastErr string, lastHint *ErrorHint) bool {
	if lastHint != nil && (lastHint.Code == "invalid_cf_token" || lastHint.Code == "rate_limit_429") {
		return false
	}

	p.mu.Lock()
	if p.stopping || p.manualStopID[node.ID] {
		p.mu.Unlock()
		return false
	}
	if p.nodeRestarts[node.ID] >= maxCFAutoRestarts {
		p.mu.Unlock()
		return false
	}
	p.nodeRestarts[node.ID]++
	attempt := p.nodeRestarts[node.ID]
	p.pendingReconn++
	stopCh := p.stopCh
	nextCfg := p.activeCfg
	nextCfg.CFProtocol = config.CFProtocolHTTP2
	node.Enabled = true
	nextCfg.Nodes = []config.LocalNode{node}
	cb := p.activeCB
	totalReconn := p.maxNodeRestartsLocked()
	p.mu.Unlock()

	backoff := time.Duration(attempt*attempt+1) * time.Second // 2s, 5s, 10s
	cb.EmitLog("system", fmt.Sprintf("⚠ 节点 :%d 连接中断（%s），%v 后自动第 %d/%d 次重连（HTTP/2）...", node.Port, lastErr, backoff, attempt, maxCFAutoRestarts))
	cb.UpdateNode(NodeStatus{
		NodeID:         node.ID,
		State:          StateStarting,
		ReconnectCount: attempt,
		ErrorHint:      lastHint,
	})
	if cb.UpdateTunnelMeta != nil {
		cb.UpdateTunnelMeta(config.CFProtocolHTTP2, false, totalReconn)
	}

	go func() {
		defer func() {
			p.mu.Lock()
			if p.pendingReconn > 0 {
				p.pendingReconn--
			}
			p.mu.Unlock()
		}()

		select {
		case <-stopCh:
			return
		case <-time.After(backoff):
		}

		p.mu.Lock()
		if p.stopping || p.manualStopID[node.ID] {
			p.mu.Unlock()
			return
		}
		p.mu.Unlock()

		if err := p.startQuick(nextCfg, cb, false); err != nil {
			cb.EmitLog("system", fmt.Sprintf("节点 :%d 自动重连失败: %s", node.Port, err.Error()))
			cb.UpdateNode(NodeStatus{
				NodeID:         node.ID,
				State:          StateError,
				ReconnectCount: attempt,
				Error:          err.Error(),
				ErrorHint:      lastHint,
			})
		}
	}()
	return true
}

func (p *CFProvider) maxNodeRestartsLocked() int {
	best := p.restartCount
	for _, c := range p.nodeRestarts {
		if c > best {
			best = c
		}
	}
	return best
}

func (p *CFProvider) startQuick(cfg config.Config, cb ProviderCallbacks, runPrecheck bool) error {
	nodes := cfg.EnabledNodes()
	if len(nodes) == 0 {
		return errors.New("请至少启用一个本机端口节点")
	}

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

	var activeCount int
	var countMu sync.Mutex
	var globalRunning bool
	quicTracker := &quicFailureTracker{}
	sessionGen := time.Now().UnixNano()

	for _, node := range nodes {
		args, err := BuildCFQuickArgs(cfg, node)
		if err != nil {
			_ = p.Stop()
			return err
		}

		inst, stdout, stderr, err := spawnCloudflared(cb.BinaryPath, args, node.ID)
		if err != nil {
			_ = p.Stop()
			return err
		}
		inst.node = node

		p.mu.Lock()
		p.instances = append(p.instances, inst)
		p.runningNodes[node.ID] = node
		nodeAttempt := p.nodeRestarts[node.ID]
		totalReconn := p.maxNodeRestartsLocked()
		p.mu.Unlock()

		countMu.Lock()
		activeCount++
		countMu.Unlock()

		if cb.UpdateTunnelMeta != nil {
			cb.UpdateTunnelMeta(cfg.CFProtocol, false, totalReconn)
		}
		cb.UpdateNode(NodeStatus{NodeID: node.ID, State: StateStarting, ReconnectCount: nodeAttempt})
		cb.EmitLog("system", fmt.Sprintf("启动 Cloudflare Quick Tunnel [:%d] (protocol=%s, PID %d)", node.Port, cfg.CFProtocol, inst.cmd.Process.Pid))

		go func(inst *cfInstance, node config.LocalNode, outPipe, errPipe io.ReadCloser, gen int64) {
			var wg sync.WaitGroup
			var lastHint *ErrorHint
			var hintMu sync.Mutex
			nodeReady := false

			scan := func(r io.Reader) {
				defer wg.Done()
				sc := bufio.NewScanner(r)
				sc.Buffer(make([]byte, 0, 64*1024), 512*1024)
				for sc.Scan() {
					line := sc.Text()
					cb.EmitLog("cloudflared", fmt.Sprintf("[:%d] %s", node.Port, line))
					if u := ExtractQuickTunnelURL(line); u != "" && !nodeReady {
						nodeReady = true
						p.mu.Lock()
						curReconn := p.nodeRestarts[node.ID]
						p.mu.Unlock()
						cb.UpdateNode(NodeStatus{
							NodeID:         node.ID,
							State:          StateRunning,
							PublicURL:      u,
							ReconnectCount: curReconn,
						})
						cb.EmitLog("system", fmt.Sprintf("节点 :%d 已上线 → %s", node.Port, u))
						countMu.Lock()
						if !globalRunning {
							globalRunning = true
							cb.UpdateGlobal(StateRunning, "", nil)
						}
						countMu.Unlock()

						// Reset per-node reconnect backoff counter after sustained healthy runtime (60s)
						if curReconn > 0 {
							go func(nID string, done <-chan struct{}) {
								select {
								case <-done:
									return
								case <-time.After(cfHealthyResetDuration):
									p.mu.Lock()
									p.nodeRestarts[nID] = 0
									rem := p.maxNodeRestartsLocked()
									p.mu.Unlock()
									if cb.UpdateTunnelMeta != nil {
										cb.UpdateTunnelMeta(cfg.CFProtocol, false, rem)
									}
								}
							}(node.ID, inst.doneCh)
						}
					}
					if isQUICTimeoutLine(line) && cfg.CFProtocol != config.CFProtocolHTTP2 {
						if quicTracker.Record(time.Now()) >= quicFallbackThreshold {
							go p.triggerHTTP2Fallback()
						}
					}
					if h := DiagnoseCFError(line); h != nil {
						hintMu.Lock()
						lastHint = h
						hintMu.Unlock()
					}
				}
			}

			wg.Add(2)
			go scan(outPipe)
			go scan(errPipe)
			wg.Wait()

			waitErr := inst.cmd.Wait()
			if inst.guard != nil {
				inst.guard.Terminate()
			}

			p.mu.Lock()
			wasStopping := p.stopping || p.manualStopID[node.ID]
			isFallback := p.fallbackOnce && cfg.CFProtocol != config.CFProtocolHTTP2
			// Remove this exited instance from p.instances
			nextInsts := make([]*cfInstance, 0, len(p.instances))
			for _, cur := range p.instances {
				if cur != inst {
					nextInsts = append(nextInsts, cur)
				}
			}
			p.instances = nextInsts
			globalRemaining := len(p.instances)
			pendingReconn := p.pendingReconn
			p.mu.Unlock()

			close(inst.doneCh)

			reconnecting := false
			if wasStopping || isFallback {
				if wasStopping {
					cb.UpdateNode(NodeStatus{NodeID: node.ID, State: StateStopped})
				}
			} else {
				errMsg := "cloudflared 进程已退出"
				if waitErr != nil {
					errMsg = waitErr.Error()
				}
				hintMu.Lock()
				h := lastHint
				hintMu.Unlock()
				if p.scheduleNodeReconnect(node, errMsg, h) {
					reconnecting = true
				} else {
					p.mu.Lock()
					delete(p.runningNodes, node.ID)
					p.mu.Unlock()
					cb.UpdateNode(NodeStatus{
						NodeID:    node.ID,
						State:     StateError,
						Error:     errMsg,
						ErrorHint: h,
					})
					cb.EmitLog("system", fmt.Sprintf("节点 :%d 异常退出: %s", node.Port, errMsg))
				}
			}

			countMu.Lock()
			activeCount--
			countMu.Unlock()

			if globalRemaining == 0 && !isFallback && !reconnecting && pendingReconn == 0 {
				p.mu.Lock()
				wasStop := p.stopping || p.manualStopID[node.ID]
				stillPending := p.pendingReconn > 0
				p.mu.Unlock()

				if stillPending {
					// Another node is already scheduled to reconnect
				} else if wasStop {
					cb.UpdateGlobal(StateStopped, "", nil)
				} else {
					hintMu.Lock()
					h := lastHint
					hintMu.Unlock()
					errMsg := "Cloudflare 隧道已退出"
					if waitErr != nil {
						errMsg = waitErr.Error()
					}
					cb.UpdateGlobal(StateError, errMsg, h)
				}
			}
			_ = gen
		}(inst, node, stdout, stderr, sessionGen)
	}

	return nil
}

func (p *CFProvider) startZeroTrust(cfg config.Config, cb ProviderCallbacks) error {
	args, token, err := BuildCFZeroTrustArgs(cfg)
	if err != nil {
		return err
	}

	cb.SetSecrets([]string{token})

	inst, stdout, stderr, err := spawnCloudflared(cb.BinaryPath, args, "zt-main")
	if err != nil {
		return err
	}

	p.mu.Lock()
	p.instances = []*cfInstance{inst}
	reconnCount := p.restartCount
	p.mu.Unlock()

	if cb.UpdateTunnelMeta != nil {
		cb.UpdateTunnelMeta(cfg.CFProtocol, false, reconnCount)
	}
	nodes := cfg.EnabledNodes()
	for _, n := range nodes {
		cb.UpdateNode(NodeStatus{
			NodeID:         n.ID,
			State:          StateStarting,
			PublicURL:      n.PublicHint,
			ReconnectCount: reconnCount,
		})
	}
	cb.EmitLog("system", fmt.Sprintf("启动 Cloudflare Zero Trust Tunnel (protocol=%s, PID %d)", cfg.CFProtocol, inst.cmd.Process.Pid))

	quicTracker := &quicFailureTracker{}

	go func() {
		var wg sync.WaitGroup
		var lastHint *ErrorHint
		var hintMu sync.Mutex
		connected := false

		scan := func(r io.Reader) {
			defer wg.Done()
			sc := bufio.NewScanner(r)
			sc.Buffer(make([]byte, 0, 64*1024), 512*1024)
			for sc.Scan() {
				line := sc.Text()
				cb.EmitLog("cloudflared", line)
				if !connected && IsZeroTrustConnected(line) {
					connected = true
					p.mu.Lock()
					p.restartCount = 0 // reset backoff counter once healthy
					p.mu.Unlock()
					if cb.UpdateTunnelMeta != nil {
						cb.UpdateTunnelMeta(cfg.CFProtocol, false, 0)
					}
					for _, n := range nodes {
						cb.UpdateNode(NodeStatus{
							NodeID:    n.ID,
							State:     StateRunning,
							PublicURL: n.PublicHint,
						})
					}
					cb.UpdateGlobal(StateRunning, "", nil)
					cb.EmitLog("system", "Cloudflare Zero Trust 边缘隧道已建立连接")
				}
				if isQUICTimeoutLine(line) && cfg.CFProtocol != config.CFProtocolHTTP2 {
					if quicTracker.Record(time.Now()) >= quicFallbackThreshold {
						go p.triggerHTTP2Fallback()
					}
				}
				if h := DiagnoseCFError(line); h != nil {
					hintMu.Lock()
					lastHint = h
					hintMu.Unlock()
					if !connected {
						cb.UpdateGlobal(StateStarting, "", h)
					}
				}
			}
		}

		wg.Add(2)
		go scan(stdout)
		go scan(stderr)
		wg.Wait()

		waitErr := inst.cmd.Wait()
		if inst.guard != nil {
			inst.guard.Terminate()
		}

		p.mu.Lock()
		wasStopping := p.stopping
		isFallback := p.fallbackOnce && cfg.CFProtocol != config.CFProtocolHTTP2
		if !isFallback {
			p.instances = nil
		}
		p.mu.Unlock()

		close(inst.doneCh)

		if isFallback {
			return
		}

		if wasStopping {
			for _, n := range nodes {
				cb.UpdateNode(NodeStatus{NodeID: n.ID, State: StateStopped})
			}
			cb.UpdateGlobal(StateStopped, "", nil)
			cb.EmitLog("system", "Cloudflare Zero Trust 隧道已停止")
		} else {
			errMsg := "cloudflared 进程意外退出"
			if waitErr != nil {
				errMsg = waitErr.Error()
			}
			hintMu.Lock()
			h := lastHint
			hintMu.Unlock()
			if !p.scheduleReconnect(errMsg, h) {
				for _, n := range nodes {
					cb.UpdateNode(NodeStatus{NodeID: n.ID, State: StateError, Error: errMsg, ErrorHint: h})
				}
				cb.UpdateGlobal(StateError, errMsg, h)
				cb.EmitLog("system", "Zero Trust 隧道异常退出: "+errMsg)
			}
		}
	}()

	return nil
}

func (p *CFProvider) Stop() error {
	p.mu.Lock()
	if p.stopping && len(p.instances) == 0 {
		p.mu.Unlock()
		return nil
	}
	p.stopping = true
	if p.stopCh != nil {
		select {
		case <-p.stopCh:
		default:
			close(p.stopCh)
		}
	}
	insts := append([]*cfInstance(nil), p.instances...)
	p.instances = nil
	p.runningNodes = make(map[string]config.LocalNode)
	p.nodeRestarts = make(map[string]int)
	p.mu.Unlock()

	for _, inst := range insts {
		if inst.guard != nil {
			inst.guard.Terminate()
		} else if inst.cmd != nil && inst.cmd.Process != nil {
			_ = inst.cmd.Process.Kill()
		}
	}
	for _, inst := range insts {
		select {
		case <-inst.doneCh:
		case <-time.After(3 * time.Second):
		}
	}
	return nil
}

func spawnCloudflared(binaryPath string, args []string, nodeID string) (*cfInstance, io.ReadCloser, io.ReadCloser, error) {
	cmd := exec.Command(binaryPath, args...)
	configureHiddenProcess(cmd)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("创建 stdout 管道失败: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("创建 stderr 管道失败: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, nil, fmt.Errorf("启动 cloudflared 失败: %w", err)
	}

	guard := attachProcessGuard(cmd.Process.Pid)
	return &cfInstance{
		nodeID: nodeID,
		cmd:    cmd,
		guard:  guard,
		doneCh: make(chan struct{}),
	}, stdout, stderr, nil
}
