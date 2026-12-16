package tunnel

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"tunnel-gui/internal/config"
	"tunnel-gui/internal/netutil"
)

// PublicProbeResult describes the live reachability and actionable advice for a tunnel's public endpoint.
type PublicProbeResult struct {
	OK         bool   `json:"ok"`
	StatusCode int    `json:"statusCode"`
	LatencyMs  int64  `json:"latencyMs"`
	Summary    string `json:"summary"`
	Advice     string `json:"advice,omitempty"`
}

// ProbePublicEndpoint tests whether a running tunnel's public URL / TCP port is actually reachable
// from the outside, returning clear Chinese troubleshooting guidance when blocked.
func ProbePublicEndpoint(publicURL, provider, serverAddr string, remotePort int) PublicProbeResult {
	publicURL = strings.TrimSpace(publicURL)
	if publicURL == "" {
		return PublicProbeResult{
			OK:      false,
			Summary: "暂无可测试的公网地址",
			Advice:  "请先启动隧道（Zero Trust 模式需先在右侧填入已绑定的公网域名）。",
		}
	}

	start := time.Now()

	// 1. FRP-TCP direct port probe (bypass local TUN proxy to test real public VPS port)
	if provider == config.ProviderFRPTCP {
		host := strings.TrimSpace(serverAddr)
		port := remotePort
		if u, err := url.Parse(publicURL); err == nil && u.Host != "" {
			if h, pStr, splitErr := net.SplitHostPort(u.Host); splitErr == nil {
				if h != "" {
					host = h
				}
				if p, convErr := strconv.Atoi(pStr); convErr == nil && p > 0 {
					port = p
				}
			}
		} else if h, pStr, splitErr := net.SplitHostPort(publicURL); splitErr == nil {
			if h != "" {
				host = h
			}
			if p, convErr := strconv.Atoi(pStr); convErr == nil && p > 0 {
				port = p
			}
		}

		if host == "" || port <= 0 {
			return PublicProbeResult{
				OK:      false,
				Summary: "无法解析公网 IP 与端口",
				Advice:  "请确认 VPS 地址与远程端口已正确配置。",
			}
		}

		target := net.JoinHostPort(host, strconv.Itoa(port))
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()

		conn, _, err := netutil.DialSmartContext(ctx, "tcp", target, 4*time.Second)
		elapsed := time.Since(start).Milliseconds()
		if err != nil {
			lower := strings.ToLower(err.Error())
			if strings.Contains(lower, "refused") {
				return PublicProbeResult{
					OK:        false,
					LatencyMs: elapsed,
					Summary:   fmt.Sprintf("公网端口 %s 连接被拒绝 (Connection Refused)", target),
					Advice:    fmt.Sprintf("常见原因：VPS 的 /opt/sb-tunnel/frps.toml 中 proxyBindAddr = \"127.0.0.1\"（仅监听本地回环，导致公网访问被拒）。请改为 proxyBindAddr = \"0.0.0.0\" 并执行 systemctl restart sb-frps，同时确认 VPS 防火墙放行 TCP %d。", port),
				}
			}
			return PublicProbeResult{
				OK:        false,
				LatencyMs: elapsed,
				Summary:   fmt.Sprintf("公网端口 %s 连接超时 (Timeout)", target),
				Advice:    fmt.Sprintf("请在云服务器控制台「安全组」及 VPS 系统防火墙（ufw/firewalld）放行入方向 TCP %d（建议给节点填固定远程端口，避免每次重启随机变更）。", port),
			}
		}
		_ = conn.Close()

		// TCP port is open! If it looks like HTTP/HTTPS, try a lightweight HTTP check too.
		if strings.HasPrefix(publicURL, "http://") || strings.HasPrefix(publicURL, "https://") {
			client := &http.Client{
				Timeout: 4 * time.Second,
				CheckRedirect: func(*http.Request, []*http.Request) error {
					return http.ErrUseLastResponse
				},
			}
			if resp, httpErr := client.Get(publicURL); httpErr == nil {
				_ = resp.Body.Close()
				return PublicProbeResult{
					OK:         resp.StatusCode < 500,
					StatusCode: resp.StatusCode,
					LatencyMs:  time.Since(start).Milliseconds(),
					Summary:    fmt.Sprintf("✓ 公网可达 · HTTP %d (%dms)", resp.StatusCode, time.Since(start).Milliseconds()),
				}
			}
		}

		return PublicProbeResult{
			OK:        true,
			LatencyMs: elapsed,
			Summary:   fmt.Sprintf("✓ 公网 TCP 端口已连通 (%dms)", elapsed),
		}
	}

	// 2. HTTPS / HTTP public URL probe (frp-https, cf-quick, cf-zt)
	probeURL := publicURL
	if !strings.HasPrefix(probeURL, "http://") && !strings.HasPrefix(probeURL, "https://") {
		probeURL = "https://" + probeURL
	}

	client := &http.Client{
		Timeout: 6 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Get(probeURL)
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		lower := strings.ToLower(err.Error())
		if strings.Contains(lower, "no such host") {
			return PublicProbeResult{
				OK:        false,
				LatencyMs: elapsed,
				Summary:   "公网域名 DNS 尚未解析生效",
				Advice:    "请确认泛域名 *.基础域名（或 Cloudflare 路由子域）已正确解析到目标地址，并等待 DNS 生效。",
			}
		}
		if strings.Contains(lower, "tls") || strings.Contains(lower, "x509") || strings.Contains(lower, "certificate") {
			return PublicProbeResult{
				OK:        false,
				LatencyMs: elapsed,
				Summary:   "HTTPS 证书正在签发或 TLS 握手失败",
				Advice:    "新子域首次访问时 Caddy 需 2~5 秒自动申请证书，请稍等几秒再点一次测试；若持续失败请检查 80/443 端口与 DNS。",
			}
		}
		return PublicProbeResult{
			OK:        false,
			LatencyMs: elapsed,
			Summary:   "公网地址暂不可达: " + err.Error(),
			Advice:    "请检查本地网络/代理设置，或确认隧道处于在线状态。",
		}
	}
	_ = resp.Body.Close()

	if resp.StatusCode == http.StatusBadGateway || resp.StatusCode == http.StatusServiceUnavailable {
		return PublicProbeResult{
			OK:         false,
			StatusCode: resp.StatusCode,
			LatencyMs:  elapsed,
			Summary:    fmt.Sprintf("公网已通但本地服务无响应 (HTTP %d · %dms)", resp.StatusCode, elapsed),
			Advice:     "隧道本身工作正常，但本机目标端口未启动或拒绝连接，请检查本地服务是否正在运行。",
		}
	}

	return PublicProbeResult{
		OK:         true,
		StatusCode: resp.StatusCode,
		LatencyMs:  elapsed,
		Summary:    fmt.Sprintf("✓ 公网可达 · HTTP %d (%dms)", resp.StatusCode, elapsed),
	}
}
