package tunnel

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"tunnel-gui/internal/config"
)

var quickTunnelURLRegex = regexp.MustCompile(`https://[a-zA-Z0-9-]+\.trycloudflare\.com`)

// ExtractQuickTunnelURL extracts the first trycloudflare.com HTTPS URL from a log line.
func ExtractQuickTunnelURL(line string) string {
	return quickTunnelURLRegex.FindString(line)
}

// IsZeroTrustConnected checks whether a cloudflared log line indicates an established edge connection.
func IsZeroTrustConnected(line string) bool {
	return strings.Contains(line, "Registered tunnel connection")
}

// NormalizeCFToken extracts the raw Cloudflare Zero Trust token even if the user
// pastes an entire install command such as `cloudflared service install eyJ...`.
func NormalizeCFToken(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	fields := strings.Fields(s)
	if len(fields) == 1 {
		return strings.Trim(fields[0], `"'`)
	}
	for i, f := range fields {
		clean := strings.Trim(f, `"'`)
		if strings.HasPrefix(clean, "eyJ") && len(clean) > 20 {
			return clean
		}
		if (clean == "--token" || clean == "install") && i+1 < len(fields) {
			next := strings.Trim(fields[i+1], `"'`)
			if next != "" && !strings.HasPrefix(next, "-") {
				return next
			}
		}
	}
	return strings.Trim(fields[len(fields)-1], `"'`)
}

func hasFlag(args []string, flagName string) bool {
	prefix := flagName + "="
	for _, a := range args {
		if a == flagName || strings.HasPrefix(a, prefix) {
			return true
		}
	}
	return false
}

// BuildCFQuickArgs constructs CLI arguments for a single cloudflared Quick Tunnel targeting node.
func BuildCFQuickArgs(cfg config.Config, node config.LocalNode) ([]string, error) {
	extra, err := SplitCLIArgs(cfg.CFExtraArgs)
	if err != nil {
		return nil, fmt.Errorf("自定义 CLI 参数解析失败: %w", err)
	}
	host := strings.TrimSpace(node.Host)
	if host == "" {
		host = "127.0.0.1"
	}
	if node.Port < 1 || node.Port > 65535 {
		return nil, fmt.Errorf("端口号必须在 1 到 65535 之间，当前为 %d", node.Port)
	}
	scheme := node.Scheme
	if scheme != config.SchemeHTTP && scheme != config.SchemeHTTPS {
		scheme = config.SchemeHTTP
	}

	args := []string{
		"tunnel",
		"--url", fmt.Sprintf("%s://%s:%d", scheme, host, node.Port),
	}
	if cfg.RewriteHostHeader && !hasFlag(extra, "--http-host-header") {
		args = append(args, "--http-host-header", fmt.Sprintf("%s:%d", host, node.Port))
	}
	if cfg.CFNoTLSVerify && !hasFlag(extra, "--no-tls-verify") {
		args = append(args, "--no-tls-verify")
	}
	if (cfg.CFProtocol == config.CFProtocolHTTP2 || cfg.CFProtocol == config.CFProtocolQUIC) && !hasFlag(extra, "--protocol") {
		args = append(args, "--protocol", cfg.CFProtocol)
	}
	args = append(args, extra...)
	return args, nil
}

// BuildCFZeroTrustArgs constructs CLI arguments for cloudflared Zero Trust token mode.
func BuildCFZeroTrustArgs(cfg config.Config) ([]string, string, error) {
	extra, err := SplitCLIArgs(cfg.CFExtraArgs)
	if err != nil {
		return nil, "", fmt.Errorf("自定义 CLI 参数解析失败: %w", err)
	}
	token := NormalizeCFToken(cfg.CFToken)
	if token == "" {
		return nil, "", errors.New("请先填写 Cloudflare Zero Trust Tunnel Token")
	}
	args := []string{"tunnel"}
	if (cfg.CFProtocol == config.CFProtocolHTTP2 || cfg.CFProtocol == config.CFProtocolQUIC) && !hasFlag(extra, "--protocol") {
		args = append(args, "--protocol", cfg.CFProtocol)
	}
	args = append(args, "run", "--token", token)
	args = append(args, extra...)
	return args, token, nil
}

// SplitCLIArgs splits a shell-style argument string into tokens.
func SplitCLIArgs(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}

	var args []string
	var cur strings.Builder
	inSingle := false
	inDouble := false
	escaped := false
	hasToken := false

	for _, r := range raw {
		if escaped {
			cur.WriteRune(r)
			escaped = false
			hasToken = true
			continue
		}
		if r == '\\' && !inSingle {
			escaped = true
			hasToken = true
			continue
		}
		if r == '\'' && !inDouble {
			inSingle = !inSingle
			hasToken = true
			continue
		}
		if r == '"' && !inSingle {
			inDouble = !inDouble
			hasToken = true
			continue
		}
		if (r == ' ' || r == '\t' || r == '\n' || r == '\r') && !inSingle && !inDouble {
			if hasToken {
				args = append(args, cur.String())
				cur.Reset()
				hasToken = false
			}
			continue
		}
		cur.WriteRune(r)
		hasToken = true
	}

	if inSingle || inDouble {
		return nil, errors.New("存在未闭合的引号")
	}
	if escaped {
		cur.WriteRune('\\')
	}
	if hasToken {
		args = append(args, cur.String())
	}
	return args, nil
}
