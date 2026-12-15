package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	AppDirName     = "tunnel-gui"
	ConfigFileName = "config.json"

	ProviderCFQuick     = "cf-quick"
	ProviderCFZeroTrust = "cf-zt"
	ProviderFRPHTTPS    = "frp-https"
	ProviderFRPTCP      = "frp-tcp"

	ViewModeTopology = "topology"
	ViewModeList     = "list"

	SchemeHTTP  = "http"
	SchemeHTTPS = "https"

	ProtocolTCP  = "tcp"
	ProtocolQUIC = "quic"
	ProtocolWSS  = "wss"

	CFProtocolAuto  = "auto"
	CFProtocolHTTP2 = "http2"
	CFProtocolQUIC  = "quic"

	DefaultServerPort = 7000
	DefaultLocalPort  = 8787
)

// LocalNode represents one local host:port endpoint to expose through the active tunnel provider.
type LocalNode struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Host       string `json:"host"`
	Port       int    `json:"port"`
	Scheme     string `json:"scheme"`
	Enabled    bool   `json:"enabled"`
	Subdomain  string `json:"subdomain"`  // FRP-HTTPS: empty => random quick subdomain; non-empty => fixed subdomain
	RemotePort int    `json:"remotePort"` // FRP-TCP: remote port on VPS (0 => auto-assign / fallback)
	PathSuffix string `json:"pathSuffix"` // Optional path suffix for quick copy (e.g. "/mcp")
	PublicHint string `json:"publicHint"` // CF Zero Trust: optional public hostname note for quick copy
}

// Config holds all user-persisted settings for tunnel-gui.
type Config struct {
	Provider  string      `json:"provider"`
	ViewMode  string      `json:"viewMode"`
	HasGuided bool        `json:"hasGuided"`
	Nodes     []LocalNode `json:"nodes"`

	// FRP / VPS settings
	ServerAddr     string `json:"serverAddr"`
	ServerPort     int    `json:"serverPort"`
	BaseDomain     string `json:"baseDomain"`
	Token          string `json:"token"`
	Subdomain      string `json:"subdomain"` // Legacy / connection URI compatibility
	Protocol       string `json:"protocol"`  // "tcp" | "quic" | "wss"
	UseCompression bool   `json:"useCompression"`

	// Cloudflare settings
	CFToken       string `json:"cfToken"`
	CFProtocol    string `json:"cfProtocol"` // "auto" | "http2" | "quic"
	CFNoTLSVerify bool   `json:"cfNoTlsVerify"`
	CFExtraArgs   string `json:"cfExtraArgs"`

	// Common & system settings
	RewriteHostHeader bool `json:"rewriteHostHeader"`
	PrecheckLocalPort bool `json:"precheckLocalPort"`
	MinimizeToTray    bool `json:"minimizeToTray"`
	AutoStart         bool `json:"autoStart"`
}

// DefaultConfig returns sensible out-of-the-box defaults.
func DefaultConfig() Config {
	return Config{
		Provider:  ProviderCFQuick,
		ViewMode:  ViewModeTopology,
		HasGuided: false,
		Nodes: []LocalNode{
			{
				ID:      "node-1",
				Name:    "默认服务",
				Host:    "127.0.0.1",
				Port:    DefaultLocalPort,
				Scheme:  SchemeHTTP,
				Enabled: true,
			},
		},
		ServerAddr:        "",
		ServerPort:        DefaultServerPort,
		BaseDomain:        "",
		Token:             "",
		Subdomain:         "",
		Protocol:          ProtocolTCP,
		UseCompression:    false,
		CFToken:           "",
		CFProtocol:        CFProtocolHTTP2,
		CFNoTLSVerify:     false,
		CFExtraArgs:       "",
		RewriteHostHeader: true,
		PrecheckLocalPort: true,
		MinimizeToTray:    false,
		AutoStart:         false,
	}
}

// IsValidProvider reports whether p is a supported tunnel engine identifier.
func IsValidProvider(p string) bool {
	switch p {
	case ProviderCFQuick, ProviderCFZeroTrust, ProviderFRPHTTPS, ProviderFRPTCP:
		return true
	default:
		return false
	}
}

// CleanHostInput strips accidental URL schemes, trailing paths, and whitespace from a domain/host input.
func CleanHostInput(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil && u.Host != "" {
			s = u.Host
		}
	}
	if idx := strings.IndexByte(s, '/'); idx >= 0 {
		s = s[:idx]
	}
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), "."))
}

// CleanSubdomainInput normalizes a fixed subdomain label, stripping any trailing baseDomain suffix.
func CleanSubdomainInput(raw, baseDomain string) string {
	s := CleanHostInput(raw)
	if s == "" {
		return ""
	}
	base := CleanHostInput(baseDomain)
	if base != "" {
		suffix := "." + base
		s = strings.TrimSuffix(s, suffix)
	}
	return strings.Trim(s, ".")
}

// Normalize clamps or fills invalid/empty fields with safe defaults.
func (c *Config) Normalize() {
	if !IsValidProvider(c.Provider) {
		c.Provider = ProviderCFQuick
	}
	if c.ViewMode != ViewModeTopology && c.ViewMode != ViewModeList {
		c.ViewMode = ViewModeTopology
	}

	rawServer := CleanHostInput(c.ServerAddr)
	if host, portStr, err := net.SplitHostPort(rawServer); err == nil && host != "" {
		rawServer = host
		if p, perr := strconv.Atoi(portStr); perr == nil && p >= 1 && p <= 65535 && (c.ServerPort < 1 || c.ServerPort > 65535 || c.ServerPort == DefaultServerPort) {
			c.ServerPort = p
		}
	}
	c.ServerAddr = rawServer
	c.BaseDomain = CleanHostInput(c.BaseDomain)

	if c.BaseDomain != "" && c.ServerAddr == "" {
		c.ServerAddr = c.BaseDomain
	} else if c.ServerAddr != "" && c.BaseDomain == "" && net.ParseIP(c.ServerAddr) == nil {
		c.BaseDomain = c.ServerAddr
	}

	if c.ServerPort < 1 || c.ServerPort > 65535 {
		c.ServerPort = DefaultServerPort
	}

	c.Token = strings.TrimSpace(c.Token)
	c.Subdomain = CleanSubdomainInput(c.Subdomain, c.BaseDomain)

	switch strings.ToLower(strings.TrimSpace(c.Protocol)) {
	case ProtocolTCP, ProtocolQUIC, ProtocolWSS:
		c.Protocol = strings.ToLower(strings.TrimSpace(c.Protocol))
	default:
		c.Protocol = ProtocolTCP
	}

	c.CFToken = strings.TrimSpace(c.CFToken)
	switch strings.ToLower(strings.TrimSpace(c.CFProtocol)) {
	case CFProtocolAuto, CFProtocolHTTP2, CFProtocolQUIC:
		c.CFProtocol = strings.ToLower(strings.TrimSpace(c.CFProtocol))
	default:
		c.CFProtocol = CFProtocolHTTP2
	}
	c.CFExtraArgs = strings.TrimSpace(c.CFExtraArgs)

	// Normalize local nodes (guarantee at least 1 valid node)
	if len(c.Nodes) == 0 {
		c.Nodes = []LocalNode{
			{
				ID:      "node-1",
				Name:    "默认服务",
				Host:    "127.0.0.1",
				Port:    DefaultLocalPort,
				Scheme:  SchemeHTTP,
				Enabled: true,
			},
		}
	}
	seenIDs := make(map[string]bool, len(c.Nodes))
	for i := range c.Nodes {
		n := &c.Nodes[i]
		n.ID = strings.TrimSpace(n.ID)
		if n.ID == "" || seenIDs[n.ID] {
			n.ID = fmt.Sprintf("node-%d", i+1)
			for seenIDs[n.ID] {
				n.ID += "x"
			}
		}
		seenIDs[n.ID] = true

		n.Name = strings.TrimSpace(n.Name)
		n.Host = strings.TrimSpace(n.Host)
		if n.Host == "" {
			n.Host = "127.0.0.1"
		}
		if n.Port < 1 || n.Port > 65535 {
			n.Port = DefaultLocalPort
		}
		if n.Scheme != SchemeHTTP && n.Scheme != SchemeHTTPS {
			n.Scheme = SchemeHTTP
		}
		n.Subdomain = CleanSubdomainInput(n.Subdomain, c.BaseDomain)
		if n.RemotePort < 0 || n.RemotePort > 65535 {
			n.RemotePort = 0
		}
		n.PathSuffix = strings.TrimSpace(n.PathSuffix)
		n.PublicHint = strings.TrimSpace(n.PublicHint)
	}
}

// EnabledNodes returns the slice of enabled LocalNodes.
func (c Config) EnabledNodes() []LocalNode {
	out := make([]LocalNode, 0, len(c.Nodes))
	for _, n := range c.Nodes {
		if n.Enabled {
			out = append(out, n)
		}
	}
	return out
}

// IsVPSConfigured reports whether minimum VPS HTTPS fields (server + domain + token) are present.
func (c Config) IsVPSConfigured() bool {
	return strings.TrimSpace(c.ServerAddr) != "" &&
		strings.TrimSpace(c.BaseDomain) != "" &&
		strings.TrimSpace(c.Token) != "" &&
		c.ServerPort >= 1 && c.ServerPort <= 65535
}

// IsVPSTCPConfigured reports whether minimum VPS TCP fields (server + token) are present.
func (c Config) IsVPSTCPConfigured() bool {
	return strings.TrimSpace(c.ServerAddr) != "" &&
		strings.TrimSpace(c.Token) != "" &&
		c.ServerPort >= 1 && c.ServerPort <= 65535
}

// BuildConnectionURI builds an sb-tunnel:// connection string from the current config.
func (c Config) BuildConnectionURI(includeSubdomain bool) string {
	copyCfg := c
	copyCfg.Normalize()
	if !copyCfg.IsVPSTCPConfigured() {
		return ""
	}
	host := copyCfg.ServerAddr
	if copyCfg.ServerPort != DefaultServerPort {
		host = net.JoinHostPort(copyCfg.ServerAddr, fmt.Sprintf("%d", copyCfg.ServerPort))
	}
	u := &url.URL{
		Scheme: "sb-tunnel",
		User:   url.User(copyCfg.Token),
		Host:   host,
	}
	q := url.Values{}
	if copyCfg.BaseDomain != "" && copyCfg.BaseDomain != copyCfg.ServerAddr {
		q.Set("domain", copyCfg.BaseDomain)
	}
	if includeSubdomain && copyCfg.Subdomain != "" {
		q.Set("sub", copyCfg.Subdomain)
	}
	if copyCfg.Protocol != "" && copyCfg.Protocol != ProtocolTCP {
		q.Set("proto", copyCfg.Protocol)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// DefaultConfigPath resolves %AppData%\tunnel-gui\config.json on Windows
// (or os.UserConfigDir()/tunnel-gui/config.json on other platforms).
func DefaultConfigPath() (string, error) {
	if appData := os.Getenv("APPDATA"); appData != "" {
		return filepath.Join(appData, AppDirName, ConfigFileName), nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, AppDirName, ConfigFileName), nil
}

// Store manages reading and atomically writing Config JSON files.
type Store struct {
	path string
}

// NewStore creates a Store bound to a specific path. If path is empty,
// DefaultConfigPath() is used.
func NewStore(path string) (*Store, error) {
	if path == "" {
		var err error
		path, err = DefaultConfigPath()
		if err != nil {
			return nil, err
		}
	}
	return &Store{path: path}, nil
}

// Path returns the resolved config.json path.
func (s *Store) Path() string {
	return s.path
}

// Load reads config.json from disk. If the file does not exist, DefaultConfig is returned without error.
func (s *Store) Load() (Config, error) {
	cfg := DefaultConfig()
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return cfg, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return cfg, nil
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return DefaultConfig(), err
	}
	cfg.Normalize()
	return cfg, nil
}

// Save atomically persists Config to disk using a temporary file + rename.
func (s *Store) Save(cfg Config) error {
	cfg.Normalize()
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmpPath := s.path + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		_ = os.Remove(s.path)
		if err2 := os.Rename(tmpPath, s.path); err2 != nil {
			_ = os.Remove(tmpPath)
			return err2
		}
	}
	return nil
}
