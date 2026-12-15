package vps

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"

	"tunnel-gui/internal/config"
	"tunnel-gui/internal/tunnel"
)

var domainHostRegex = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// InstallRequest defines inputs for generating a one-line VPS setup command.
type InstallRequest struct {
	BaseDomain string `json:"baseDomain"`
	ServerHost string `json:"serverHost"`
	FRPPort    int    `json:"frpPort"`
	Token      string `json:"token"`
	Email      string `json:"email"`
}

// InstallResult holds the generated VPS deployment commands and ready-to-import URI.
type InstallResult struct {
	BaseDomain    string `json:"baseDomain"`
	ServerHost    string `json:"serverHost"`
	FRPPort       int    `json:"frpPort"`
	Token         string `json:"token"`
	OneLineCmd    string `json:"oneLineCmd"`
	ScriptCmd     string `json:"scriptCmd"`
	ConnectionURI string `json:"connectionUri"`
}

// GenerateInstallCommand builds both a self-contained base64 one-liner (using embedded install-vps.sh)
// and a plain script invocation command, plus the matching sb-tunnel:// connection URI.
func GenerateInstallCommand(installScript []byte, req InstallRequest) (InstallResult, error) {
	if len(installScript) == 0 {
		return InstallResult{}, errors.New("未找到内嵌的 install-vps.sh 安装脚本")
	}

	baseDomain := config.CleanHostInput(req.BaseDomain)
	if baseDomain == "" || !domainHostRegex.MatchString(baseDomain) {
		return InstallResult{}, errors.New("请填写有效的基础域名（例如 t.example.com）")
	}

	serverHost := config.CleanHostInput(req.ServerHost)
	if serverHost == "" {
		serverHost = baseDomain
	} else if net.ParseIP(serverHost) == nil && !domainHostRegex.MatchString(serverHost) {
		return InstallResult{}, errors.New("VPS 地址必须是有效域名或 IP 地址")
	}

	frpPort := req.FRPPort
	if frpPort == 0 {
		frpPort = config.DefaultServerPort
	}
	if frpPort < 1 || frpPort > 65535 {
		return InstallResult{}, fmt.Errorf("frps 端口必须在 1~65535 之间，当前为 %d", frpPort)
	}

	token := strings.TrimSpace(req.Token)
	if token == "" {
		var err error
		token, err = tunnel.GenerateRandomToken(16)
		if err != nil {
			return InstallResult{}, fmt.Errorf("生成随机 Token 失败: %w", err)
		}
	}
	if strings.ContainsAny(token, "\r\n\x00 \t") {
		return InstallResult{}, errors.New("Token 不能包含空格或换行符")
	}

	email := strings.TrimSpace(req.Email)
	if strings.ContainsAny(email, "\r\n\x00 \t") {
		return InstallResult{}, errors.New("邮箱格式无效")
	}

	args := []string{
		"--domain", shellQuote(baseDomain),
		"--token", shellQuote(token),
		"--frp-port", fmt.Sprintf("%d", frpPort),
	}
	if serverHost != baseDomain {
		args = append(args, "--server-host", shellQuote(serverHost))
	}
	if email != "" {
		args = append(args, "--email", shellQuote(email))
	}
	argStr := strings.Join(args, " ")

	normalizedScript := strings.ReplaceAll(string(installScript), "\r\n", "\n")
	encoded := base64.StdEncoding.EncodeToString([]byte(normalizedScript))
	oneLineCmd := fmt.Sprintf("printf '%%s' %s | base64 -d | sudo bash -s -- %s", shellQuote(encoded), argStr)
	scriptCmd := fmt.Sprintf("sudo bash scripts/install-vps.sh %s", argStr)

	cfg := config.Config{
		ServerAddr: serverHost,
		ServerPort: frpPort,
		BaseDomain: baseDomain,
		Token:      token,
		Protocol:   config.ProtocolTCP,
	}
	connURI := cfg.BuildConnectionURI(false)
	if connURI == "" {
		// Fallback explicit construction
		u := &url.URL{
			Scheme: "sb-tunnel",
			User:   url.User(token),
			Host:   serverHost,
		}
		connURI = u.String()
	}

	return InstallResult{
		BaseDomain:    baseDomain,
		ServerHost:    serverHost,
		FRPPort:       frpPort,
		Token:         token,
		OneLineCmd:    oneLineCmd,
		ScriptCmd:     scriptCmd,
		ConnectionURI: connURI,
	}, nil
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
