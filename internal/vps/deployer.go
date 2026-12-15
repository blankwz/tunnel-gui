package vps

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"tunnel-gui/internal/config"
	"tunnel-gui/internal/netutil"
	"tunnel-gui/internal/tunnel"
)

const (
	EventDeployState = "vps:deploy:state"
	EventDeployLog   = "vps:deploy:log"

	AuthPassword   = "password"
	AuthPrivateKey = "key"

	StepPending = "pending"
	StepRunning = "running"
	StepDone    = "done"
	StepWarning = "warning"
	StepError   = "error"

	StepIDConnect   = "connect"
	StepIDUpload    = "upload"
	StepIDFrps      = "frps"
	StepIDCaddy     = "caddy"
	StepIDVerifyVPS = "verify_vps"
	StepIDVerifyE2E = "verify_e2e"

	maxLogsPerStep = 250
)

var (
	ansiRegex   = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]`)
	markerRegex = regexp.MustCompile(`^@@SB_STEP:([a-z0-9_]+)@@$`)
)

// Emitter abstracts Wails runtime.EventsEmit for decoupled testing.
type Emitter interface {
	Emit(eventName string, data ...interface{})
}

type noopEmitter struct{}

func (noopEmitter) Emit(string, ...interface{}) {}

// DeployRequest holds user-supplied SSH + VPS parameters for one-click remote deployment.
// Secrets (Password, PrivateKey, Passphrase) are used strictly in memory and never persisted.
type DeployRequest struct {
	Host       string `json:"host"`
	SSHPort    int    `json:"sshPort"`
	SSHUser    string `json:"sshUser"`
	AuthType   string `json:"authType"` // "password" | "key"
	Password   string `json:"password"`
	PrivateKey string `json:"privateKey"`
	KeyPath    string `json:"keyPath"`
	Passphrase string `json:"passphrase"`
	BaseDomain string `json:"baseDomain"`
	FRPPort    int    `json:"frpPort"`
	Token      string `json:"token"`
	Email      string `json:"email"`
}

// DeployStep tracks one collapsible step in the deployment wizard.
type DeployStep struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Status     string   `json:"status"`
	Summary    string   `json:"summary"`
	StartedAt  int64    `json:"startedAt"`
	FinishedAt int64    `json:"finishedAt"`
	Logs       []string `json:"logs"`
}

// DeployState is the full snapshot emitted whenever a step or deployment status changes.
type DeployState struct {
	Seq           uint64       `json:"seq"`
	Running       bool         `json:"running"`
	Completed     bool         `json:"completed"`
	Success       bool         `json:"success"`
	ActiveStepID  string       `json:"activeStepId"`
	Steps         []DeployStep `json:"steps"`
	Error         string       `json:"error"`
	BaseDomain    string       `json:"baseDomain"`
	ServerAddr    string       `json:"serverAddr"`
	FRPPort       int          `json:"frpPort"`
	Token         string       `json:"token"`
	ConnectionURI string       `json:"connectionUri"`
	DNSReady      bool         `json:"dnsReady"`
	DNSMessage    string       `json:"dnsMessage"`
}

// DeployLogEvent streams a single sanitized log line for a step.
type DeployLogEvent struct {
	StepID string `json:"stepId"`
	Line   string `json:"line"`
}

// Deployer orchestrates SSH upload, remote execution, and E2E verification of a VPS.
type Deployer struct {
	script  []byte
	emitter Emitter

	// Optional hook invoked on successful VPS deployment to persist client config.
	onConfigReady func(serverAddr string, frpPort int, baseDomain, token string)

	// Optional test override for DNS lookup (defaults to net.DefaultResolver.LookupHost).
	lookupHost func(ctx context.Context, host string) ([]string, error)

	// SkipFRPHandshake can be set in unit tests that only mock SSH without starting frps.
	SkipFRPHandshake bool

	mu     sync.Mutex
	cancel context.CancelFunc
	state  DeployState
}

// NewDeployer constructs a Deployer with the embedded install-vps.sh payload.
func NewDeployer(script []byte, emitter Emitter, onConfigReady func(serverAddr string, frpPort int, baseDomain, token string)) *Deployer {
	if emitter == nil {
		emitter = noopEmitter{}
	}
	return &Deployer{
		script:        script,
		emitter:       emitter,
		onConfigReady: onConfigReady,
		lookupHost:    netutil.LookupHostDirect,
		state:         initialDeployState(),
	}
}

// SetEmitter updates the event emitter once Wails starts.
func (d *Deployer) SetEmitter(emitter Emitter) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if emitter == nil {
		emitter = noopEmitter{}
	}
	d.emitter = emitter
}

// State returns a deep copy of the current DeployState.
func (d *Deployer) State() DeployState {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.snapshotLocked()
}

// Cancel aborts an in-flight deployment if one is running.
func (d *Deployer) Cancel() {
	d.mu.Lock()
	cancel := d.cancel
	d.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Start launches the automated VPS deployment asynchronously and returns the initial state.
func (d *Deployer) Start(req DeployRequest) (DeployState, error) {
	normReq, err := normalizeDeployRequest(req)
	if err != nil {
		return d.State(), err
	}
	if len(d.script) == 0 {
		return d.State(), errors.New("未找到内嵌的 install-vps.sh 安装脚本")
	}

	d.mu.Lock()
	if d.state.Running {
		snap := d.snapshotLocked()
		d.mu.Unlock()
		return snap, errors.New("已有部署任务正在运行中，请先等待完成或取消")
	}

	ctx, cancel := context.WithCancel(context.Background())
	d.cancel = cancel
	nextSeq := d.state.Seq + 1
	d.state = initialDeployState()
	d.state.Seq = nextSeq
	d.state.Running = true
	d.state.ActiveStepID = StepIDConnect
	d.state.Steps[0].Status = StepRunning
	d.state.Steps[0].Summary = fmt.Sprintf("正在连接 %s@%s:%d ...", normReq.SSHUser, normReq.Host, normReq.SSHPort)
	d.state.Steps[0].StartedAt = time.Now().UnixMilli()
	d.state.BaseDomain = normReq.BaseDomain
	d.state.ServerAddr = normReq.Host
	d.state.FRPPort = normReq.FRPPort
	d.state.Token = normReq.Token
	snap := d.snapshotLocked()
	em := d.emitter
	d.mu.Unlock()

	em.Emit(EventDeployState, snap)
	go d.run(ctx, normReq)
	return snap, nil
}

func initialDeployState() DeployState {
	return DeployState{
		Steps: []DeployStep{
			{ID: StepIDConnect, Title: "1. 连接 VPS 与环境检查", Status: StepPending, Logs: []string{}},
			{ID: StepIDUpload, Title: "2. 上传一键部署脚本", Status: StepPending, Logs: []string{}},
			{ID: StepIDFrps, Title: "3. 安装依赖与 frps 服务端", Status: StepPending, Logs: []string{}},
			{ID: StepIDCaddy, Title: "4. 配置 Caddy 自动 HTTPS 与防火墙", Status: StepPending, Logs: []string{}},
			{ID: StepIDVerifyVPS, Title: "5. VPS 服务端运行自检", Status: StepPending, Logs: []string{}},
			{ID: StepIDVerifyE2E, Title: "6. 客户端连通性与登录测试", Status: StepPending, Logs: []string{}},
		},
	}
}

func normalizeDeployRequest(req DeployRequest) (DeployRequest, error) {
	out := req
	out.Host = config.CleanHostInput(req.Host)
	if out.Host == "" {
		return out, errors.New("请填写 VPS 的 IP 地址或主机名")
	}
	if out.SSHPort <= 0 {
		out.SSHPort = 22
	}
	if out.SSHPort < 1 || out.SSHPort > 65535 {
		return out, fmt.Errorf("SSH 端口无效: %d", out.SSHPort)
	}
	out.SSHUser = strings.TrimSpace(req.SSHUser)
	if out.SSHUser == "" {
		out.SSHUser = "root"
	}

	out.AuthType = strings.ToLower(strings.TrimSpace(req.AuthType))
	if out.AuthType != AuthPrivateKey {
		out.AuthType = AuthPassword
	}
	if out.AuthType == AuthPassword {
		if req.Password == "" {
			return out, errors.New("请填写 VPS 的 SSH 登录密码")
		}
	} else {
		if strings.TrimSpace(req.PrivateKey) == "" && strings.TrimSpace(req.KeyPath) == "" {
			return out, errors.New("请粘贴 SSH 私钥内容或选择本地私钥文件")
		}
	}

	out.BaseDomain = config.CleanHostInput(req.BaseDomain)
	if out.BaseDomain == "" || !domainHostRegex.MatchString(out.BaseDomain) {
		return out, errors.New("请填写有效的基础域名（例如 t.example.com）")
	}

	if out.FRPPort <= 0 {
		out.FRPPort = config.DefaultServerPort
	}
	if out.FRPPort < 1 || out.FRPPort > 65535 {
		return out, fmt.Errorf("frps 控制端口无效: %d", out.FRPPort)
	}

	out.Token = strings.TrimSpace(req.Token)
	if out.Token == "" {
		tok, err := tunnel.GenerateRandomToken(16)
		if err != nil {
			return out, fmt.Errorf("生成随机 Token 失败: %w", err)
		}
		out.Token = tok
	}
	if strings.ContainsAny(out.Token, "\r\n\x00 \t") {
		return out, errors.New("认证 Token 不能包含空格或换行符")
	}

	out.Email = strings.TrimSpace(req.Email)
	if strings.ContainsAny(out.Email, "\r\n\x00 \t") {
		return out, errors.New("邮箱格式无效")
	}
	return out, nil
}

func (d *Deployer) run(ctx context.Context, req DeployRequest) {
	secrets := []string{req.Token, req.Password, req.Passphrase}
	defer func() {
		d.mu.Lock()
		d.cancel = nil
		d.mu.Unlock()
	}()

	// ── Step 1: SSH Connect & Environment Probe ─────────────────────
	d.startStep(StepIDConnect, fmt.Sprintf("正在连接 %s@%s:%d ...", req.SSHUser, req.Host, req.SSHPort))
	client, needSudo, err := d.connectAndProbe(ctx, req, secrets)
	if err != nil {
		d.failDeployment(StepIDConnect, err, secrets)
		return
	}
	defer func() { _ = client.Close() }()
	d.finishStep(StepIDConnect, StepDone, "SSH 连接成功，环境就绪")

	// ── Step 2: Upload install-vps.sh ───────────────────────────────
	d.startStep(StepIDUpload, "正在上传 install-vps.sh ...")
	remotePath, err := d.uploadScript(ctx, client, secrets)
	if err != nil {
		d.failDeployment(StepIDUpload, err, secrets)
		return
	}
	defer func() {
		// Best-effort cleanup of remote temp script
		cleanCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = runSSHCommand(cleanCtx, client, fmt.Sprintf("rm -f %s", shellQuote(remotePath)), nil, nil)
	}()
	d.finishStep(StepIDUpload, StepDone, fmt.Sprintf("已上传 %d 字节并校验完成", len(d.script)))

	// ── Steps 3, 4, 5: Execute install-vps.sh with live step markers ─
	d.startStep(StepIDFrps, "正在安装依赖并部署 frps ...")
	activeStep, err := d.executeInstallScript(ctx, client, remotePath, needSudo, req, secrets)
	if err != nil {
		d.failDeployment(activeStep, err, secrets)
		return
	}
	d.ensureStepsDoneThrough(StepIDVerifyVPS)

	// Persist client configuration as soon as VPS installation succeeds.
	cfg := config.Config{
		ServerAddr: req.Host,
		ServerPort: req.FRPPort,
		BaseDomain: req.BaseDomain,
		Token:      req.Token,
		Protocol:   config.ProtocolTCP,
	}
	connURI := cfg.BuildConnectionURI(false)
	if d.onConfigReady != nil {
		d.onConfigReady(req.Host, req.FRPPort, req.BaseDomain, req.Token)
	}

	// ── Step 6: Client-side End-to-End Connectivity & Auth Test ─────
	d.startStep(StepIDVerifyE2E, "正在从本机测试 VPS 端口、Token 认证与泛域名解析 ...")
	stepStatus, summary, dnsReady, dnsMsg := d.runClientE2EChecks(ctx, req, secrets)
	d.finishStep(StepIDVerifyE2E, stepStatus, summary)

	d.mu.Lock()
	d.state.Seq++
	d.state.Running = false
	d.state.Completed = true
	d.state.Success = true
	d.state.ConnectionURI = connURI
	d.state.DNSReady = dnsReady
	d.state.DNSMessage = dnsMsg
	snap := d.snapshotLocked()
	em := d.emitter
	d.mu.Unlock()

	em.Emit(EventDeployState, snap)
}

func (d *Deployer) connectAndProbe(ctx context.Context, req DeployRequest, secrets []string) (*ssh.Client, bool, error) {
	authMethods, err := buildSSHAuthMethods(req)
	if err != nil {
		return nil, false, err
	}

	var hostFingerprint string
	sshCfg := &ssh.ClientConfig{
		User: req.SSHUser,
		Auth: authMethods,
		HostKeyCallback: func(hostname string, remote net.Addr, key ssh.PublicKey) error {
			hostFingerprint = ssh.FingerprintSHA256(key)
			return nil
		},
		Timeout: 15 * time.Second,
	}

	addr := net.JoinHostPort(req.Host, strconv.Itoa(req.SSHPort))
	d.appendStepLog(StepIDConnect, fmt.Sprintf("连接目标: %s (用户: %s, 认证: %s)", addr, req.SSHUser, req.AuthType), secrets)

	client, usedRoute, err := d.dialSSHWithTUNBypass(ctx, req.Host, addr, sshCfg, secrets)
	if err != nil {
		return nil, false, err
	}
	if hostFingerprint != "" {
		d.appendStepLog(StepIDConnect, fmt.Sprintf("SSH 握手成功 (链路: %s)，主机指纹: %s", usedRoute, hostFingerprint), secrets)
	}

	out, err := runSSHCommand(ctx, client, `uname -srm && id -u && (command -v sudo >/dev/null 2>&1 && echo HAS_SUDO || echo NO_SUDO)`, nil, nil)
	if err != nil {
		_ = client.Close()
		return nil, false, fmt.Errorf("远端环境探测失败: %w", err)
	}

	lines := nonEmptyLines(out)
	sysInfo := ""
	uid := ""
	hasSudo := false
	if len(lines) >= 1 {
		sysInfo = lines[0]
	}
	if len(lines) >= 2 {
		uid = lines[1]
	}
	if len(lines) >= 3 && lines[2] == "HAS_SUDO" {
		hasSudo = true
	}

	d.appendStepLog(StepIDConnect, fmt.Sprintf("远端系统: %s (uid=%s)", sysInfo, uid), secrets)

	needSudo := uid != "0"
	if needSudo && !hasSudo {
		_ = client.Close()
		return nil, false, errors.New("当前 SSH 用户不是 root 且系统未安装 sudo，请改用 root 登录")
	}
	if needSudo {
		d.appendStepLog(StepIDConnect, "检测到非 root 用户，后续步骤将自动通过 sudo 提权执行", secrets)
	}
	return client, needSudo, nil
}

func (d *Deployer) dialSSHWithTUNBypass(
	ctx context.Context,
	host, addr string,
	sshCfg *ssh.ClientConfig,
	secrets []string,
) (*ssh.Client, string, error) {
	tryHandshake := func(rawConn net.Conn) (*ssh.Client, error) {
		stopWatch := context.AfterFunc(ctx, func() {
			_ = rawConn.Close()
		})
		c, chans, reqs, err := ssh.NewClientConn(rawConn, addr, sshCfg)
		stopWatch()
		if err != nil {
			_ = rawConn.Close()
			return nil, err
		}
		return ssh.NewClient(c, chans, reqs), nil
	}

	tryDirect := func() (*ssh.Client, string, error) {
		rawConn, ifaceName, err := netutil.DialDirectContext(ctx, "tcp", addr, 15*time.Second)
		if err != nil {
			return nil, "", err
		}
		cli, err := tryHandshake(rawConn)
		if err != nil {
			return nil, ifaceName, err
		}
		return cli, "物理网卡 " + ifaceName + " 直连", nil
	}

	tryDefault := func() (*ssh.Client, string, error) {
		dialer := &net.Dialer{Timeout: 15 * time.Second}
		rawConn, err := dialer.DialContext(ctx, "tcp", addr)
		if err != nil {
			return nil, "", fmt.Errorf("无法连接 SSH %s: %w（请检查 VPS IP、SSH 端口及安全组）", addr, err)
		}
		cli, err := tryHandshake(rawConn)
		if err != nil {
			return nil, "默认路由", err
		}
		return cli, "默认路由", nil
	}

	isLoopback := netutil.IsLoopbackHost(host)
	tunActive := !isLoopback && netutil.HasActiveTUN()

	if tunActive {
		d.appendStepLog(StepIDConnect, "检测到本机开启了 TUN 代理模式，自动切换物理网卡直连 VPS（无需关闭代理）...", secrets)
		cli, route, err := tryDirect()
		if err == nil {
			return cli, route, nil
		}
		if ctx.Err() != nil {
			return nil, "", errors.New("用户已取消部署")
		}
		if isAuthRejectedErr(err) {
			return nil, "", formatSSHHandshakeError(addr, err)
		}
		d.appendStepLog(StepIDConnect, fmt.Sprintf("物理网卡直连未通 (%v)，回退默认路由重试...", err), secrets)
		cli2, route2, err2 := tryDefault()
		if err2 == nil {
			return cli2, route2, nil
		}
		if ctx.Err() != nil {
			return nil, "", errors.New("用户已取消部署")
		}
		return nil, "", formatSSHHandshakeError(addr, err2)
	}

	cli, route, err := tryDefault()
	if err == nil {
		return cli, route, nil
	}
	if ctx.Err() != nil {
		return nil, "", errors.New("用户已取消部署")
	}

	// If default route was dropped mid-handshake (e.g. undetected TUN/proxy), auto-retry over physical NIC.
	if !isLoopback && !isAuthRejectedErr(err) {
		d.appendStepLog(StepIDConnect, "默认路由握手异常，自动尝试通过物理网卡直连 VPS...", secrets)
		if cli2, route2, err2 := tryDirect(); err2 == nil {
			return cli2, route2, nil
		}
	}
	return nil, "", formatSSHHandshakeError(addr, err)
}

func isAuthRejectedErr(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "unable to authenticate")
}

func formatSSHHandshakeError(addr string, err error) error {
	msg := err.Error()
	lower := strings.ToLower(msg)
	if strings.Contains(lower, "handshake failed: eof") ||
		strings.Contains(lower, "connection reset") ||
		strings.Contains(lower, "closed by remote host") {
		return fmt.Errorf(
			"SSH 握手被远端直接断开 (%s: %v)。连接在进入密码/密钥验证之前就被关闭了，常见原因：1) 本机代理/VPN/TUN 接管了该连接（请把 VPS IP 加入直连或暂时关闭代理）；2) VPS 端 fail2ban / hosts.deny / 云主机安全拦截了当前出口 IP；3) 实际 SSH 端口不是填写的端口",
			addr, err,
		)
	}
	if strings.Contains(lower, "unable to authenticate") {
		return fmt.Errorf("SSH 认证被拒绝 (%s): 用户名、密码或私钥未被服务器接受（请确认用户名为 root 还是 ubuntu/centos，以及密钥是否已写入 authorized_keys）", addr)
	}
	return fmt.Errorf("SSH 握手失败 (%s): %w", addr, err)
}

func buildSSHAuthMethods(req DeployRequest) ([]ssh.AuthMethod, error) {
	if req.AuthType == AuthPassword {
		pwd := req.Password
		return []ssh.AuthMethod{
			ssh.Password(pwd),
			ssh.KeyboardInteractive(func(user, instruction string, questions []string, echos []bool) ([]string, error) {
				answers := make([]string, len(questions))
				for i := range questions {
					answers[i] = pwd
				}
				return answers, nil
			}),
		}, nil
	}

	var keyBytes []byte
	if strings.TrimSpace(req.PrivateKey) != "" {
		keyBytes = []byte(req.PrivateKey)
	} else {
		var err error
		keyBytes, err = os.ReadFile(strings.TrimSpace(req.KeyPath))
		if err != nil {
			return nil, fmt.Errorf("读取本地私钥文件失败: %w", err)
		}
	}

	var signer ssh.Signer
	var err error
	if req.Passphrase != "" {
		signer, err = ssh.ParsePrivateKeyWithPassphrase(keyBytes, []byte(req.Passphrase))
	} else {
		signer, err = ssh.ParsePrivateKey(keyBytes)
	}
	if err != nil {
		return nil, fmt.Errorf("解析 SSH 私钥失败: %w（若私钥加密请填写私钥口令）", err)
	}
	return []ssh.AuthMethod{ssh.PublicKeys(signer)}, nil
}

func (d *Deployer) uploadScript(ctx context.Context, client *ssh.Client, secrets []string) (string, error) {
	randBuf := make([]byte, 4)
	_, _ = rand.Read(randBuf)
	remotePath := fmt.Sprintf("/tmp/sb-install-vps-%s.sh", hex.EncodeToString(randBuf))

	// Normalize CRLF -> LF so Windows-built binaries never upload broken bash line endings.
	payload := bytes.ReplaceAll(d.script, []byte("\r\n"), []byte("\n"))

	cmd := fmt.Sprintf("cat > %s && chmod 700 %s && wc -c < %s", shellQuote(remotePath), shellQuote(remotePath), shellQuote(remotePath))
	d.appendStepLog(StepIDUpload, fmt.Sprintf("正在上传脚本到 %s (%d 字节)...", remotePath, len(payload)), secrets)

	out, err := runSSHCommand(ctx, client, cmd, bytes.NewReader(payload), nil)
	if err != nil {
		return "", fmt.Errorf("上传安装脚本失败: %w", err)
	}

	uploadedSize, convErr := strconv.Atoi(strings.TrimSpace(out))
	if convErr == nil && uploadedSize != len(payload) {
		return "", fmt.Errorf("上传字节数校验不匹配: 远端 %d != 本地 %d", uploadedSize, len(payload))
	}
	d.appendStepLog(StepIDUpload, fmt.Sprintf("上传并校验成功 (%s)", remotePath), secrets)
	return remotePath, nil
}

func (d *Deployer) executeInstallScript(
	ctx context.Context,
	client *ssh.Client,
	remotePath string,
	needSudo bool,
	req DeployRequest,
	secrets []string,
) (string, error) {
	args := []string{
		"--domain", shellQuote(req.BaseDomain),
		"--token", shellQuote(req.Token),
		"--frp-port", fmt.Sprintf("%d", req.FRPPort),
		"--server-host", shellQuote(req.Host),
	}
	if req.Email != "" {
		args = append(args, "--email", shellQuote(req.Email))
	}
	baseCmd := fmt.Sprintf("SB_STRUCTURED_STEPS=1 bash %s %s", shellQuote(remotePath), strings.Join(args, " "))

	var stdin io.Reader
	fullCmd := baseCmd
	if needSudo {
		if req.AuthType == AuthPassword && req.Password != "" {
			fullCmd = fmt.Sprintf("sudo -S -p '' env %s", baseCmd)
			stdin = strings.NewReader(req.Password + "\n")
		} else {
			fullCmd = fmt.Sprintf("sudo -n env %s", baseCmd)
		}
	}

	var stepMu sync.Mutex
	activeStep := StepIDFrps
	onLine := func(rawLine string) {
		clean := strings.TrimSpace(ansiRegex.ReplaceAllString(rawLine, ""))
		if clean == "" {
			return
		}
		if m := markerRegex.FindStringSubmatch(clean); len(m) == 2 {
			nextID := m[1]
			stepMu.Lock()
			prevStep := activeStep
			changed := nextID != activeStep && d.hasStep(nextID)
			if changed {
				activeStep = nextID
			}
			stepMu.Unlock()
			if changed {
				d.finishStep(prevStep, StepDone, "已完成")
				d.startStep(nextID, "执行中...")
			}
			return
		}
		stepMu.Lock()
		curStep := activeStep
		stepMu.Unlock()
		d.appendStepLog(curStep, clean, secrets)
	}

	_, err := runSSHCommand(ctx, client, fullCmd, stdin, onLine)
	stepMu.Lock()
	finalStep := activeStep
	stepMu.Unlock()
	if err != nil {
		if ctx.Err() != nil {
			return finalStep, errors.New("用户已取消部署")
		}
		return finalStep, fmt.Errorf("远端安装脚本执行失败: %w", err)
	}
	return finalStep, nil
}

func (d *Deployer) runClientE2EChecks(ctx context.Context, req DeployRequest, secrets []string) (status, summary string, dnsReady bool, dnsMsg string) {
	// 1. TCP reachability check to VPS frpPort
	frpAddr := net.JoinHostPort(req.Host, strconv.Itoa(req.FRPPort))
	d.appendStepLog(StepIDVerifyE2E, fmt.Sprintf("1/3 检测本机到 VPS 控制端口 %s 的 TCP 连通性...", frpAddr), secrets)

	conn, usedRoute, err := netutil.DialSmartContext(ctx, "tcp", frpAddr, 5*time.Second)
	if err != nil {
		d.appendStepLog(StepIDVerifyE2E, fmt.Sprintf("⚠ 无法连接 %s: %v", frpAddr, err), secrets)
		d.appendStepLog(StepIDVerifyE2E, fmt.Sprintf("提示：VPS 服务已装好，请在云控制台【安全组】放行 TCP 80、443、%d 后直接使用。", req.FRPPort), secrets)
		dnsReady, dnsMsg = d.checkWildcardDNS(ctx, req, secrets)
		return StepWarning, fmt.Sprintf("VPS 已装好，但本机暂无法访问 %s（请检查云安全组）", frpAddr), dnsReady, dnsMsg
	}
	_ = conn.Close()
	d.appendStepLog(StepIDVerifyE2E, fmt.Sprintf("✓ TCP %s 连通正常 (链路: %s)", frpAddr, usedRoute), secrets)

	// 2. Real embedded frpc login + proxy registration handshake test
	if !d.SkipFRPHandshake {
		d.appendStepLog(StepIDVerifyE2E, "2/3 执行内嵌 frpc 认证与子域名注册握手测试...", secrets)
		if err := d.probeFRPHandshake(ctx, req); err != nil {
			d.appendStepLog(StepIDVerifyE2E, fmt.Sprintf("⚠ frpc 握手测试未通过: %v", err), secrets)
			dnsReady, dnsMsg = d.checkWildcardDNS(ctx, req, secrets)
			return StepWarning, "VPS 已装好，但 frpc 握手测试异常（请查看日志）", dnsReady, dnsMsg
		}
		d.appendStepLog(StepIDVerifyE2E, "✓ frpc Token 认证与隧道注册握手成功", secrets)
	} else {
		d.appendStepLog(StepIDVerifyE2E, "2/3 已跳过 frpc 握手实测（测试模式）", secrets)
	}

	// 3. Wildcard DNS check
	dnsReady, dnsMsg = d.checkWildcardDNS(ctx, req, secrets)
	if !dnsReady {
		return StepWarning, "VPS 与隧道握手均通过；待补泛域名 DNS 解析", dnsReady, dnsMsg
	}
	return StepDone, "端口连通、Token 握手与泛域名解析全部通过！", dnsReady, dnsMsg
}

func (d *Deployer) probeFRPHandshake(ctx context.Context, req DeployRequest) error {
	mgr := tunnel.NewManager(nil)
	defer func() { _ = mgr.Stop() }()

	probeCfg := config.Config{
		Provider:   config.ProviderFRPHTTPS,
		ServerAddr: req.Host,
		ServerPort: req.FRPPort,
		BaseDomain: req.BaseDomain,
		Token:      req.Token,
		Nodes: []config.LocalNode{
			{
				ID:      "probe-1",
				Host:    "127.0.0.1",
				Port:    8787,
				Scheme:  config.SchemeHTTP,
				Enabled: true,
			},
		},
		PrecheckLocalPort: false,
		Protocol:          config.ProtocolTCP,
	}
	if err := mgr.Start(probeCfg, ""); err != nil {
		return err
	}

	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		st := mgr.Status()
		if st.State == tunnel.StateRunning {
			return nil
		}
		if st.State == tunnel.StateError {
			if st.Error != "" {
				return errors.New(st.Error)
			}
			return errors.New("frpc 连接返回错误状态")
		}
		time.Sleep(80 * time.Millisecond)
	}
	return errors.New("等待 frpc 注册就绪超时")
}

func (d *Deployer) checkWildcardDNS(ctx context.Context, req DeployRequest, secrets []string) (bool, string) {
	probeHost := "sb-check." + req.BaseDomain
	d.appendStepLog(StepIDVerifyE2E, fmt.Sprintf("3/3 检测泛域名解析 %s ...", probeHost), secrets)

	dnsCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	addrs, err := d.lookupHost(dnsCtx, probeHost)
	if err != nil || len(addrs) == 0 {
		msg := fmt.Sprintf("未检测到 *.%s 的 A 记录，请在域名服务商添加 *.%s -> %s", req.BaseDomain, req.BaseDomain, req.Host)
		d.appendStepLog(StepIDVerifyE2E, "⚠ "+msg, secrets)
		return false, msg
	}

	if net.ParseIP(req.Host) != nil {
		matched := false
		for _, a := range addrs {
			if a == req.Host {
				matched = true
				break
			}
		}
		if !matched {
			msg := fmt.Sprintf("*.%s 当前解析到 %s，与 VPS IP (%s) 不一致，请确认未开启 CDN 代理", req.BaseDomain, strings.Join(addrs, ", "), req.Host)
			d.appendStepLog(StepIDVerifyE2E, "⚠ "+msg, secrets)
			return false, msg
		}
	}

	msg := fmt.Sprintf("泛域名 *.%s 已正确解析至 %s", req.BaseDomain, strings.Join(addrs, ", "))
	d.appendStepLog(StepIDVerifyE2E, "✓ "+msg, secrets)
	return true, msg
}

func runSSHCommand(ctx context.Context, client *ssh.Client, command string, stdin io.Reader, onLine func(string)) (string, error) {
	session, err := client.NewSession()
	if err != nil {
		return "", err
	}
	defer func() { _ = session.Close() }()

	if stdin != nil {
		session.Stdin = stdin
	}

	if onLine == nil {
		stopWatch := context.AfterFunc(ctx, func() {
			_ = session.Close()
		})
		out, err := session.CombinedOutput(command)
		stopWatch()
		return string(out), err
	}

	stdout, err := session.StdoutPipe()
	if err != nil {
		return "", err
	}
	stderr, err := session.StderrPipe()
	if err != nil {
		return "", err
	}

	if err := session.Start(command); err != nil {
		return "", err
	}

	stopWatch := context.AfterFunc(ctx, func() {
		_ = session.Close()
	})
	defer stopWatch()

	var (
		wg  sync.WaitGroup
		mu  sync.Mutex
		buf bytes.Buffer
	)
	readPipe := func(r io.Reader) {
		defer wg.Done()
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 0, 64*1024), 256*1024)
		for sc.Scan() {
			line := sc.Text()
			mu.Lock()
			buf.WriteString(line)
			buf.WriteByte('\n')
			mu.Unlock()
			onLine(line)
		}
	}

	wg.Add(2)
	go readPipe(stdout)
	go readPipe(stderr)
	wg.Wait()

	err = session.Wait()
	return buf.String(), err
}

func (d *Deployer) hasStep(id string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, s := range d.state.Steps {
		if s.ID == id {
			return true
		}
	}
	return false
}

func (d *Deployer) startStep(id, summary string) {
	now := time.Now().UnixMilli()
	d.mu.Lock()
	d.state.Seq++
	d.state.ActiveStepID = id
	for i := range d.state.Steps {
		if d.state.Steps[i].ID == id {
			d.state.Steps[i].Status = StepRunning
			d.state.Steps[i].Summary = summary
			if d.state.Steps[i].StartedAt == 0 {
				d.state.Steps[i].StartedAt = now
			}
			break
		}
	}
	snap := d.snapshotLocked()
	em := d.emitter
	d.mu.Unlock()
	em.Emit(EventDeployState, snap)
}

func (d *Deployer) finishStep(id, status, summary string) {
	now := time.Now().UnixMilli()
	d.mu.Lock()
	d.state.Seq++
	for i := range d.state.Steps {
		if d.state.Steps[i].ID == id {
			d.state.Steps[i].Status = status
			if summary != "" {
				d.state.Steps[i].Summary = summary
			}
			d.state.Steps[i].FinishedAt = now
			break
		}
	}
	snap := d.snapshotLocked()
	em := d.emitter
	d.mu.Unlock()
	em.Emit(EventDeployState, snap)
}

func (d *Deployer) ensureStepsDoneThrough(lastID string) {
	now := time.Now().UnixMilli()
	d.mu.Lock()
	d.state.Seq++
	for i := range d.state.Steps {
		if d.state.Steps[i].Status == StepRunning || d.state.Steps[i].Status == StepPending {
			d.state.Steps[i].Status = StepDone
			if d.state.Steps[i].Summary == "" || d.state.Steps[i].Summary == "执行中..." {
				d.state.Steps[i].Summary = "已完成"
			}
			if d.state.Steps[i].FinishedAt == 0 {
				d.state.Steps[i].FinishedAt = now
			}
		}
		if d.state.Steps[i].ID == lastID {
			break
		}
	}
	snap := d.snapshotLocked()
	em := d.emitter
	d.mu.Unlock()
	em.Emit(EventDeployState, snap)
}

func (d *Deployer) failDeployment(stepID string, err error, secrets []string) {
	cleanErr := tunnel.SanitizeLogLine(err.Error(), secrets...)
	now := time.Now().UnixMilli()

	d.mu.Lock()
	d.state.Seq++
	d.state.Running = false
	d.state.Completed = true
	d.state.Success = false
	d.state.ActiveStepID = stepID
	d.state.Error = cleanErr
	for i := range d.state.Steps {
		if d.state.Steps[i].ID == stepID {
			d.state.Steps[i].Status = StepError
			d.state.Steps[i].Summary = cleanErr
			d.state.Steps[i].FinishedAt = now
			d.state.Steps[i].Logs = appendBounded(d.state.Steps[i].Logs, "[错误] "+cleanErr, maxLogsPerStep)
			break
		}
	}
	snap := d.snapshotLocked()
	em := d.emitter
	d.mu.Unlock()

	em.Emit(EventDeployState, snap)
}

func (d *Deployer) appendStepLog(stepID, line string, secrets []string) {
	clean := tunnel.SanitizeLogLine(line, secrets...)
	d.mu.Lock()
	for i := range d.state.Steps {
		if d.state.Steps[i].ID == stepID {
			d.state.Steps[i].Logs = appendBounded(d.state.Steps[i].Logs, clean, maxLogsPerStep)
			break
		}
	}
	em := d.emitter
	d.mu.Unlock()

	em.Emit(EventDeployLog, DeployLogEvent{StepID: stepID, Line: clean})
}

// VPSHealthResult summarizes a live connectivity + frp auth + DNS check against an existing VPS.
type VPSHealthResult struct {
	OK         bool   `json:"ok"`
	TCPReady   bool   `json:"tcpReady"`
	AuthReady  bool   `json:"authReady"`
	DNSReady   bool   `json:"dnsReady"`
	Summary    string `json:"summary"`
	DNSMessage string `json:"dnsMessage"`
}

// CheckVPSHealth verifies an already-configured VPS by testing TCP port reachability,
// real embedded frpc token authentication, and wildcard DNS resolution.
func (d *Deployer) CheckVPSHealth(ctx context.Context, cfg config.Config) VPSHealthResult {
	cfg.Normalize()
	if !cfg.IsVPSConfigured() {
		return VPSHealthResult{
			OK:      false,
			Summary: "请先填写基础域名、VPS 地址与认证 Token",
		}
	}

	req := DeployRequest{
		Host:       cfg.ServerAddr,
		FRPPort:    cfg.ServerPort,
		BaseDomain: cfg.BaseDomain,
		Token:      cfg.Token,
	}

	res := VPSHealthResult{}
	frpAddr := net.JoinHostPort(cfg.ServerAddr, strconv.Itoa(cfg.ServerPort))

	conn, _, err := netutil.DialSmartContext(ctx, "tcp", frpAddr, 5*time.Second)
	if err != nil {
		res.DNSReady, res.DNSMessage = d.checkWildcardDNSQuiet(ctx, req)
		res.Summary = fmt.Sprintf("无法连接 %s（请确认 VPS 已部署且云安全组已放行 TCP %d）", frpAddr, cfg.ServerPort)
		return res
	}
	_ = conn.Close()
	res.TCPReady = true

	if err := d.probeFRPHandshake(ctx, req); err != nil {
		res.DNSReady, res.DNSMessage = d.checkWildcardDNSQuiet(ctx, req)
		res.Summary = fmt.Sprintf("端口 %s 可达，但 Token 认证或注册失败: %v", frpAddr, err)
		return res
	}
	res.AuthReady = true
	res.OK = true

	res.DNSReady, res.DNSMessage = d.checkWildcardDNSQuiet(ctx, req)
	if res.DNSReady {
		res.Summary = fmt.Sprintf("VPS 部署正常！%s 端口连通、Token 握手与 *.%s 解析全部通过", frpAddr, cfg.BaseDomain)
	} else {
		res.Summary = fmt.Sprintf("VPS 部署成功（%s 端口与 Token 握手均通过），但泛域名 DNS 尚未生效", frpAddr)
	}
	return res
}

func (d *Deployer) checkWildcardDNSQuiet(ctx context.Context, req DeployRequest) (bool, string) {
	probeHost := "sb-check." + req.BaseDomain
	// Use an independent short timeout so an earlier timeout does not poison DNS check.
	dnsCtx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	_ = ctx
	addrs, err := d.lookupHost(dnsCtx, probeHost)
	if err != nil || len(addrs) == 0 {
		return false, fmt.Sprintf("未检测到 *.%s 的 A 记录，请在域名服务商添加 *.%s -> %s", req.BaseDomain, req.BaseDomain, req.Host)
	}
	if net.ParseIP(req.Host) != nil {
		matched := false
		for _, a := range addrs {
			if a == req.Host {
				matched = true
				break
			}
		}
		if !matched {
			return false, fmt.Sprintf("*.%s 当前解析到 %s，与 VPS IP (%s) 不一致", req.BaseDomain, strings.Join(addrs, ", "), req.Host)
		}
	}
	return true, fmt.Sprintf("泛域名 *.%s 已正确解析至 %s", req.BaseDomain, strings.Join(addrs, ", "))
}

func (d *Deployer) snapshotLocked() DeployState {
	out := d.state
	out.Steps = make([]DeployStep, len(d.state.Steps))
	for i, s := range d.state.Steps {
		cp := s
		cp.Logs = make([]string, len(s.Logs))
		copy(cp.Logs, s.Logs)
		out.Steps[i] = cp
	}
	return out
}

func appendBounded(slice []string, item string, limit int) []string {
	if len(slice) >= limit {
		copy(slice, slice[1:])
		slice[len(slice)-1] = item
		return slice
	}
	return append(slice, item)
}

func nonEmptyLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}
