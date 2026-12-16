package tunnel

import (
	"strings"

	"tunnel-gui/internal/config"
)

// DiagnoseFRPError inspects an frpc log/error line and returns a structured, protocol-aware ErrorHint.
func DiagnoseFRPError(line string, currentProto ...string) *ErrorHint {
	lower := strings.ToLower(line)
	proto := config.ProtocolTCP
	if len(currentProto) > 0 && currentProto[0] != "" {
		proto = strings.ToLower(currentProto[0])
	}

	// 1. Invalid / mismatched frps auth token
	if strings.Contains(lower, "token in login doesn't match") ||
		strings.Contains(lower, "authorization failed") ||
		strings.Contains(lower, "token in heartbeat doesn't match") {
		return &ErrorHint{
			Code:     "invalid_token",
			Segment:  SegmentTunnel,
			Title:    "VPS 认证 Token 不匹配",
			Detail:   "客户端 Token 与 VPS 上 frps.toml 中的 auth.token 不一致。请核对或重新粘贴 sb-tunnel:// 连接串。",
			QuickFix: "open_engine_config",
		}
	}

	// 2. Subdomain or port already in use on frps
	if strings.Contains(lower, "router config conflict") ||
		(strings.Contains(lower, "proxy name") && strings.Contains(lower, "already in use")) ||
		strings.Contains(lower, "port already used") ||
		strings.Contains(lower, "already exists") {
		return &ErrorHint{
			Code:     "subdomain_conflict",
			Segment:  SegmentRemote,
			Title:    "远程子域或端口已被占用",
			Detail:   "VPS 上已存在同名的在线映射或端口占用。请更换子域/远程端口，或留空自动分配。",
			QuickFix: "retry_random_sub",
		}
	}

	// 3. Server missing subDomainHost or vhostHTTPPort
	if strings.Contains(lower, "subdomain is not supported") ||
		strings.Contains(lower, "vhost http port is not set") {
		return &ErrorHint{
			Code:     "server_vhost_disabled",
			Segment:  SegmentRemote,
			Title:    "VPS 端 frps 未启用 HTTP 泛域名路由",
			Detail:   "检测到 frps 未配置 vhostHTTPPort 或 subDomainHost。请使用内置的「一键自动部署 VPS」重新部署，或切换为 FRP TCP 模式。",
			QuickFix: "open_engine_config",
		}
	}

	// 4. QUIC / UDP blocked
	if strings.Contains(lower, "no recent network activity") ||
		(strings.Contains(lower, "quic") && (strings.Contains(lower, "timeout") || strings.Contains(lower, "handshake"))) {
		return &ErrorHint{
			Code:     "quic_blocked",
			Segment:  SegmentTunnel,
			Title:    "QUIC (UDP) 连接 VPS 超时",
			Detail:   "当前网络或云安全组可能拦截了 UDP 7000 流量。建议切换为默认 tcp 协议，或在 443 端口使用 wss 协议。",
			QuickFix: "switch_tcp",
		}
	}

	// 5. VPS unreachable / DNS failure / port closed / WSS handshake error
	if strings.Contains(lower, "no such host") ||
		strings.Contains(lower, "connect to server error") ||
		strings.Contains(lower, "connection refused") ||
		strings.Contains(lower, "connectex:") ||
		strings.Contains(lower, "i/o timeout") ||
		strings.Contains(lower, "dial tcp") ||
		strings.Contains(lower, "bad handshake") ||
		strings.Contains(lower, "websocket") ||
		strings.Contains(lower, "eof") ||
		strings.Contains(lower, "tls:") {
		if proto == config.ProtocolWSS {
			return &ErrorHint{
				Code:     "wss_unreachable",
				Segment:  SegmentTunnel,
				Title:    "WSS (443) 连接 VPS 失败",
				Detail:   "请确认基础域名主记录（非仅泛域名 *）已解析到 VPS 且 Caddy 443 正常签发证书；若 7000 端口可用，建议一键切回 TCP 模式。",
				QuickFix: "switch_tcp",
			}
		}
		if proto == config.ProtocolQUIC {
			return &ErrorHint{
				Code:     "quic_blocked",
				Segment:  SegmentTunnel,
				Title:    "QUIC (UDP 7000) 连接 VPS 失败",
				Detail:   "请确认云安全组已放行 UDP 7000 且本地网络未拦截 UDP 流量；建议一键切回更稳的 TCP 模式。",
				QuickFix: "switch_tcp",
			}
		}
		return &ErrorHint{
			Code:     "vps_unreachable",
			Segment:  SegmentTunnel,
			Title:    "无法连接到 VPS 服务端 (TCP)",
			Detail:   "请检查 VPS 地址与端口（默认 7000）是否正确，以及云安全组是否放行 TCP 7000；若仅放行 443 且已解析主域名，可尝试切换为 WSS 协议。",
			QuickFix: "switch_wss",
		}
	}

	return nil
}

// DiagnoseCFError inspects a cloudflared log/error line and returns a structured ErrorHint.
func DiagnoseCFError(line string) *ErrorHint {
	lower := strings.ToLower(line)

	// 1. Cloudflare Quick Tunnel HTTP 429 rate limit
	if strings.Contains(lower, "status 429") ||
		strings.Contains(lower, "tunnelstore request failed") ||
		strings.Contains(lower, "too many requests") {
		return &ErrorHint{
			Code:     "rate_limit_429",
			Segment:  SegmentRemote,
			Title:    "临时隧道触发 Cloudflare 限流 (HTTP 429)",
			Detail:   "当前出口 IP 短时间请求 trycloudflare.com 过于频繁。建议稍后重试，或切换为免限流的 Zero Trust / 自建 FRP 模式。",
			QuickFix: "switch_cf_zt",
			DocTitle: "查看 Quick Tunnel 限制说明",
			DocURL:   "https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/do-more-with-tunnels/trycloudflare/",
		}
	}

	// 2. Invalid or expired Zero Trust Tunnel Token
	if strings.Contains(lower, "provided tunnel token is not valid") ||
		strings.Contains(lower, "invalid tunnel token") ||
		strings.Contains(lower, "failed to parse token") ||
		(strings.Contains(lower, "token") && strings.Contains(lower, "unauthorized")) {
		return &ErrorHint{
			Code:     "invalid_cf_token",
			Segment:  SegmentTunnel,
			Title:    "Cloudflare Zero Trust Token 无效",
			Detail:   "请确认从 Cloudflare Zero Trust 控制台完整复制了 eyJ... 开头的 Token（支持直接粘贴整条安装命令）。",
			QuickFix: "open_engine_config",
			DocTitle: "查看 Zero Trust 创建教程",
			DocURL:   "https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/get-started/create-remote-tunnel/",
		}
	}

	// 3. QUIC / UDP blocked or edge connection timeout
	if strings.Contains(lower, "failed to dial a quic connection") ||
		strings.Contains(lower, "failed to accept quic stream") ||
		strings.Contains(lower, "no recent network activity") ||
		strings.Contains(lower, "tls handshake timeout") ||
		(strings.Contains(lower, "failed to dial") && strings.Contains(lower, "timeout")) {
		return &ErrorHint{
			Code:     "cf_network_quic",
			Segment:  SegmentTunnel,
			Title:    "连接 Cloudflare 边缘节点超时（QUIC 可能受限）",
			Detail:   "当前网络环境可能拦截了 QUIC (UDP 7844) 流量。建议一键将 Cloudflare 传输协议切换为 http2 后重试。",
			QuickFix: "switch_cf_http2",
			DocTitle: "查看防火墙与协议要求",
			DocURL:   "https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/deploy-tunnels/tunnel-with-firewall/",
		}
	}

	// 4. DNS resolution failure
	if strings.Contains(lower, "no such host") || strings.Contains(lower, "lookup api.trycloudflare.com") {
		return &ErrorHint{
			Code:     "dns_error",
			Segment:  SegmentTunnel,
			Title:    "无法解析 Cloudflare 域名 (DNS 异常)",
			Detail:   "请检查本机网络连接、DNS 配置或代理软件是否正常运行。",
			QuickFix: "",
		}
	}

	// 5. Local TLS certificate verification error
	if strings.Contains(lower, "x509:") ||
		strings.Contains(lower, "certificate signed by unknown authority") ||
		strings.Contains(lower, "first record does not look like a tls handshake") {
		return &ErrorHint{
			Code:     "tls_verify",
			Segment:  SegmentLocal,
			Title:    "本地服务 TLS / 协议不匹配",
			Detail:   "若本地端口运行自签 HTTPS 服务，请开启「跳过本地 TLS 证书校验」；若本地是 HTTP 服务，请将节点协议改为 http。",
			QuickFix: "enable_no_tls_verify",
		}
	}

	// 6. Local origin service not listening / connection refused
	if strings.Contains(lower, "unable to reach the origin service") ||
		strings.Contains(lower, "connection refused") ||
		strings.Contains(lower, "connectex: no connection could be made") {
		return &ErrorHint{
			Code:     "origin_refused",
			Segment:  SegmentLocal,
			Title:    "无法连接到本机目标端口",
			Detail:   "隧道已收到外部请求，但本机目标端口拒绝连接。请确认本地服务已启动并监听对应地址与端口。",
			QuickFix: "",
		}
	}

	return nil
}
