package tunnel

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"tunnel-gui/internal/config"
)

var (
	sbTunnelURIRegex   = regexp.MustCompile(`sb-tunnel://[^\s"'<>]+`)
	dnsLabelRegex      = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	cliTokenFlagRegex  = regexp.MustCompile(`(?i)(--token(?:=|\s+))(?:"[^"]*"|'[^']*'|[^\s]+)`)
	kvTokenRegex       = regexp.MustCompile(`(?i)(\b(?:auth\.|sb_)?token\s*[=:]\s*)(?:"[^"]*"|'[^']*'|[^\s,;]+)`)
	jsonTokenRegex     = regexp.MustCompile(`(?i)("token"\s*:\s*")([^"]*)(")`)
	uriCredRegex       = regexp.MustCompile(`(sb-tunnel://)([^@\s]+)(@)`)
	base32Alphabet     = "abcdefghjkmnpqrstuvwxyz23456789"
)

// ParsedConnection holds connection settings extracted from a pasted URI, CLI command, or token.
type ParsedConnection struct {
	ServerAddr string `json:"serverAddr"`
	ServerPort int    `json:"serverPort"`
	BaseDomain string `json:"baseDomain"`
	Token      string `json:"token"`
	Subdomain  string `json:"subdomain"`
	Protocol   string `json:"protocol"`
	Extracted  bool   `json:"extracted"`
}

// ParseConnectionInput extracts VPS connection parameters from:
//   - sb-tunnel://<token>@<server>[:<port>][?domain=<baseDomain>&sub=<subdomain>&proto=<tcp|quic|wss>]
//   - CLI flags (--server ... --port ... --domain ... --token ... --sub ...)
//   - Key-value env blocks (SB_SERVER=... SB_DOMAIN=... SB_PORT=... SB_TOKEN=...)
//   - Raw token string
func ParseConnectionInput(raw string) (*ParsedConnection, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("连接内容不能为空")
	}

	// 1. Check for embedded sb-tunnel:// URI anywhere in pasted text.
	if uriStr := sbTunnelURIRegex.FindString(trimmed); uriStr != "" {
		return parseSBTunnelURI(uriStr)
	}

	// 2. Check for SB_* key=value pairs or CLI flags.
	if hasStructuredConnTokens(trimmed) {
		return parseStructuredFlagsOrKV(trimmed)
	}

	// 3. Fallback: raw single token (no whitespace).
	fields := strings.Fields(trimmed)
	if len(fields) == 1 {
		tok := strings.Trim(fields[0], `"'`)
		if tok == "" {
			return nil, errors.New("未识别到有效 Token")
		}
		return &ParsedConnection{
			Token:     tok,
			Extracted: false,
		}, nil
	}

	return nil, errors.New("无法识别连接串格式，请粘贴 sb-tunnel://... 或有效 Token")
}

func parseSBTunnelURI(rawURI string) (*ParsedConnection, error) {
	u, err := url.Parse(strings.TrimSpace(rawURI))
	if err != nil {
		return nil, fmt.Errorf("连接串 URL 解析失败: %w", err)
	}
	if !strings.EqualFold(u.Scheme, "sb-tunnel") {
		return nil, fmt.Errorf("不支持的协议头: %s", u.Scheme)
	}

	token := ""
	if u.User != nil {
		token = u.User.Username()
		if pwd, hasPwd := u.User.Password(); hasPwd && pwd != "" && token == "" {
			token = pwd
		}
	}
	if token == "" {
		token = strings.TrimSpace(u.Query().Get("token"))
	}

	host := config.CleanHostInput(u.Hostname())
	port := 0
	if portStr := u.Port(); portStr != "" {
		p, err := strconv.Atoi(portStr)
		if err != nil || p < 1 || p > 65535 {
			return nil, fmt.Errorf("连接串端口无效: %s", portStr)
		}
		port = p
	}

	q := u.Query()
	baseDomain := config.CleanHostInput(q.Get("domain"))
	if baseDomain == "" && host != "" && net.ParseIP(host) == nil {
		baseDomain = host
	}
	sub := config.CleanSubdomainInput(q.Get("sub"), baseDomain)
	proto := strings.ToLower(strings.TrimSpace(q.Get("proto")))
	if proto != config.ProtocolTCP && proto != config.ProtocolQUIC && proto != config.ProtocolWSS {
		proto = ""
	}

	if token == "" && host == "" {
		return nil, errors.New("连接串缺少 VPS 地址或 Token")
	}

	return &ParsedConnection{
		ServerAddr: host,
		ServerPort: port,
		BaseDomain: baseDomain,
		Token:      strings.TrimSpace(token),
		Subdomain:  sub,
		Protocol:   proto,
		Extracted:  true,
	}, nil
}

func hasStructuredConnTokens(s string) bool {
	lower := strings.ToLower(s)
	return strings.Contains(lower, "--token") ||
		strings.Contains(lower, "--server") ||
		strings.Contains(lower, "--domain") ||
		strings.Contains(lower, "sb_token=") ||
		strings.Contains(lower, "sb_server=") ||
		strings.Contains(lower, "sb_domain=") ||
		strings.Contains(lower, "token=")
}

func parseStructuredFlagsOrKV(raw string) (*ParsedConnection, error) {
	out := &ParsedConnection{Extracted: true}
	tokens := splitShellWords(raw)
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		// Handle KEY=VALUE style
		if eqIdx := strings.IndexByte(tok, '='); eqIdx > 0 {
			k := strings.ToLower(strings.TrimSpace(tok[:eqIdx]))
			v := strings.Trim(strings.TrimSpace(tok[eqIdx+1:]), `"'`)
			applyParsedField(out, k, v)
			continue
		}
		// Handle --flag value style
		if strings.HasPrefix(tok, "--") && i+1 < len(tokens) {
			k := strings.ToLower(strings.TrimPrefix(tok, "--"))
			v := strings.Trim(tokens[i+1], `"'`)
			if !strings.HasPrefix(v, "--") {
				applyParsedField(out, k, v)
				i++
			}
		}
	}

	if out.BaseDomain == "" && out.ServerAddr != "" && net.ParseIP(out.ServerAddr) == nil {
		out.BaseDomain = out.ServerAddr
	}
	if out.ServerAddr == "" && out.BaseDomain != "" {
		out.ServerAddr = out.BaseDomain
	}
	out.Subdomain = config.CleanSubdomainInput(out.Subdomain, out.BaseDomain)

	if out.Token == "" && out.ServerAddr == "" && out.BaseDomain == "" {
		return nil, errors.New("未能从命令中提取到有效的连接参数")
	}
	return out, nil
}

func applyParsedField(out *ParsedConnection, key, val string) {
	switch key {
	case "token", "sb_token", "auth.token":
		out.Token = val
	case "server", "server-addr", "sb_server", "vps", "host":
		clean := config.CleanHostInput(val)
		if h, pStr, err := net.SplitHostPort(clean); err == nil && h != "" {
			out.ServerAddr = h
			if p, err := strconv.Atoi(pStr); err == nil && p >= 1 && p <= 65535 {
				out.ServerPort = p
			}
		} else {
			out.ServerAddr = clean
		}
	case "port", "frp-port", "server-port", "sb_port":
		if p, err := strconv.Atoi(val); err == nil && p >= 1 && p <= 65535 {
			out.ServerPort = p
		}
	case "domain", "base-domain", "sb_domain":
		out.BaseDomain = config.CleanHostInput(val)
	case "sub", "subdomain", "sb_subdomain":
		out.Subdomain = val
	case "proto", "protocol", "sb_proto":
		p := strings.ToLower(val)
		if p == config.ProtocolTCP || p == config.ProtocolQUIC || p == config.ProtocolWSS {
			out.Protocol = p
		}
	}
}

func splitShellWords(raw string) []string {
	var parts []string
	var cur strings.Builder
	inSingle := false
	inDouble := false
	for _, r := range raw {
		switch {
		case r == '\'' && !inDouble:
			inSingle = !inSingle
		case r == '"' && !inSingle:
			inDouble = !inDouble
		case (r == ' ' || r == '\t' || r == '\n' || r == '\r') && !inSingle && !inDouble:
			if cur.Len() > 0 {
				parts = append(parts, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		parts = append(parts, cur.String())
	}
	return parts
}

// ValidateSubdomain verifies that sub is a valid single-label DNS subdomain without dots or wildcards.
func ValidateSubdomain(sub string) error {
	sub = strings.TrimSpace(strings.ToLower(sub))
	if sub == "" {
		return errors.New("固定子域名不能为空")
	}
	if strings.Contains(sub, ".") || strings.Contains(sub, "*") {
		return errors.New("子域名只能填写前缀标签（如 mcp），不能包含点号或通配符")
	}
	if !dnsLabelRegex.MatchString(sub) {
		return errors.New("子域名仅支持小写字母、数字和连字符（且不能以连字符开头或结尾，长度 1~63）")
	}
	return nil
}

// GenerateRandomSubdomain returns a DNS-safe random subdomain like "q-8k4m2p9x".
func GenerateRandomSubdomain() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	var b strings.Builder
	b.Grow(10)
	b.WriteString("q-")
	for _, v := range buf {
		b.WriteByte(base32Alphabet[int(v)%len(base32Alphabet)])
	}
	return b.String(), nil
}

// GenerateRandomToken generates a cryptographically random hex token of numBytes*2 chars.
func GenerateRandomToken(numBytes int) (string, error) {
	if numBytes <= 0 {
		numBytes = 16
	}
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// SanitizeLogLine redacts all secrets and token-bearing patterns from log lines.
func SanitizeLogLine(line string, secrets ...string) string {
	out := line
	for _, s := range secrets {
		s = strings.TrimSpace(s)
		if len(s) >= 4 {
			out = strings.ReplaceAll(out, s, "***")
		}
	}
	out = uriCredRegex.ReplaceAllString(out, "${1}***${3}")
	out = cliTokenFlagRegex.ReplaceAllString(out, "${1}***")
	out = kvTokenRegex.ReplaceAllString(out, "${1}***")
	out = jsonTokenRegex.ReplaceAllString(out, "${1}***${3}")
	return out
}

// BuildFullURL combines a base tunnel URL with an optional path suffix (e.g. "/mcp" or "mcp").
func BuildFullURL(baseURL, suffix string) string {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	suffix = strings.TrimSpace(suffix)
	if baseURL == "" || suffix == "" {
		return baseURL
	}
	if !strings.HasPrefix(suffix, "/") && !strings.HasPrefix(suffix, "?") && !strings.HasPrefix(suffix, "#") {
		suffix = "/" + suffix
	}
	return baseURL + suffix
}
