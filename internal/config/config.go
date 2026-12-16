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
	"sync"
)

const (
	AppDirName     = "tunnel-gui"
	ConfigFileName = "config.json"

	ProviderCFQuick     = "cf-quick"
	ProviderCFZeroTrust = "cf-zt"
	ProviderFRPHTTPS    = "frp-https"
	ProviderFRPTCP      = "frp-tcp"

	ViewModeTopology = "topology"
	ViewModePort     = "port"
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

// TunnelProfile represents an independent tunnel engine configuration (CF or FRP)
// that can run concurrently alongside other TunnelProfiles.
type TunnelProfile struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Provider string `json:"provider"` // "cf-quick" | "cf-zt" | "frp-https" | "frp-tcp"

	// FRP / VPS settings
	ServerAddr     string `json:"serverAddr"`
	ServerPort     int    `json:"serverPort"`
	BaseDomain     string `json:"baseDomain"`
	Token          string `json:"token"`
	Protocol       string `json:"protocol"` // "tcp" | "quic" | "wss"
	UseCompression bool   `json:"useCompression"`

	// Cloudflare settings
	CFToken       string `json:"cfToken"`
	CFProtocol    string `json:"cfProtocol"` // "http2" | "auto" | "quic"
	CFNoTLSVerify bool   `json:"cfNoTlsVerify"`
	CFExtraArgs   string `json:"cfExtraArgs"`
}

// LocalNode represents one local host:port endpoint routed through a specific TunnelProfile.
type LocalNode struct {
	ID         string `json:"id"`
	TunnelID   string `json:"tunnelId"` // References TunnelProfile.ID
	Name       string `json:"name"`
	Host       string `json:"host"`
	Port       int    `json:"port"`
	Scheme     string `json:"scheme"`
	Enabled    bool   `json:"enabled"`
	Subdomain  string `json:"subdomain"`  // FRP-HTTPS: empty => random quick subdomain; non-empty => fixed subdomain
	RemotePort int    `json:"remotePort"` // FRP-TCP: remote port on VPS (0 => auto-assign)
	PathSuffix string `json:"pathSuffix"` // Optional path suffix for quick copy (e.g. "/mcp")
	PublicHint string `json:"publicHint"` // CF Zero Trust: optional public hostname note for quick copy
}

// Config holds all user-persisted settings for tunnel-gui.
type Config struct {
	Provider  string          `json:"provider"` // Kept in sync with Tunnels[0] for backwards compatibility
	ViewMode  string          `json:"viewMode"`
	HasGuided bool            `json:"hasGuided"`
	Tunnels   []TunnelProfile `json:"tunnels"`
	Nodes     []LocalNode     `json:"nodes"`

	// Legacy top-level fields (kept in sync with Tunnels[0] for VPS deployer & backwards compatibility)
	ServerAddr     string `json:"serverAddr"`
	ServerPort     int    `json:"serverPort"`
	BaseDomain     string `json:"baseDomain"`
	Token          string `json:"token"`
	Subdomain      string `json:"subdomain"`
	Protocol       string `json:"protocol"`
	UseCompression bool   `json:"useCompression"`

	CFToken       string `json:"cfToken"`
	CFProtocol    string `json:"cfProtocol"`
	CFNoTLSVerify bool   `json:"cfNoTlsVerify"`
	CFExtraArgs   string `json:"cfExtraArgs"`

	// Common & system settings
	RewriteHostHeader  bool `json:"rewriteHostHeader"`
	PrecheckLocalPort  bool `json:"precheckLocalPort"`
	MinimizeToTray     bool `json:"minimizeToTray"`
	MinimizeToTrayInit bool `json:"minimizeToTrayInit"`
	AutoStart          bool `json:"autoStart"`
}

// DefaultTunnelName returns a friendly Chinese label for a provider type.
func DefaultTunnelName(provider string) string {
	switch provider {
	case ProviderCFQuick:
		return "CF 快速隧道"
	case ProviderCFZeroTrust:
		return "CF 固定域名"
	case ProviderFRPHTTPS:
		return "自建 FRP · HTTPS"
	case ProviderFRPTCP:
		return "自建 FRP · TCP"
	default:
		return "默认隧道"
	}
}

// DefaultConfig returns sensible out-of-the-box defaults.
func DefaultConfig() Config {
	return Config{
		Provider:  ProviderCFQuick,
		ViewMode:  ViewModeTopology,
		HasGuided: false,
		Tunnels: []TunnelProfile{
			{
				ID:         "tun-1",
				Name:       DefaultTunnelName(ProviderCFQuick),
				Provider:   ProviderCFQuick,
				ServerPort: DefaultServerPort,
				Protocol:   ProtocolTCP,
				CFProtocol: CFProtocolHTTP2,
			},
		},
		Nodes: []LocalNode{
			{
				ID:       "node-1",
				TunnelID: "tun-1",
				Name:     "默认服务",
				Host:     "127.0.0.1",
				Port:     DefaultLocalPort,
				Scheme:   SchemeHTTP,
				Enabled:  true,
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
		RewriteHostHeader:  true,
		PrecheckLocalPort:  true,
		MinimizeToTray:     true,
		MinimizeToTrayInit: true,
		AutoStart:          false,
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

// Normalize clamps and cleans a single TunnelProfile.
func (t *TunnelProfile) Normalize(fallbackID string) {
	t.ID = strings.TrimSpace(t.ID)
	if t.ID == "" {
		t.ID = fallbackID
	}
	if !IsValidProvider(t.Provider) {
		t.Provider = ProviderCFQuick
	}
	t.Name = strings.TrimSpace(t.Name)
	if t.Name == "" {
		t.Name = DefaultTunnelName(t.Provider)
	}

	rawServer := CleanHostInput(t.ServerAddr)
	if host, portStr, err := net.SplitHostPort(rawServer); err == nil && host != "" {
		rawServer = host
		if p, perr := strconv.Atoi(portStr); perr == nil && p >= 1 && p <= 65535 && (t.ServerPort < 1 || t.ServerPort > 65535 || t.ServerPort == DefaultServerPort) {
			t.ServerPort = p
		}
	}
	t.ServerAddr = rawServer
	t.BaseDomain = CleanHostInput(t.BaseDomain)

	if t.BaseDomain != "" && t.ServerAddr == "" {
		t.ServerAddr = t.BaseDomain
	} else if t.ServerAddr != "" && t.BaseDomain == "" && net.ParseIP(t.ServerAddr) == nil {
		t.BaseDomain = t.ServerAddr
	}
	if t.ServerPort < 1 || t.ServerPort > 65535 {
		t.ServerPort = DefaultServerPort
	}
	t.Token = strings.TrimSpace(t.Token)

	switch strings.ToLower(strings.TrimSpace(t.Protocol)) {
	case ProtocolTCP, ProtocolQUIC, ProtocolWSS:
		t.Protocol = strings.ToLower(strings.TrimSpace(t.Protocol))
	default:
		t.Protocol = ProtocolTCP
	}

	t.CFToken = strings.TrimSpace(t.CFToken)
	switch strings.ToLower(strings.TrimSpace(t.CFProtocol)) {
	case CFProtocolAuto, CFProtocolHTTP2, CFProtocolQUIC:
		t.CFProtocol = strings.ToLower(strings.TrimSpace(t.CFProtocol))
	default:
		t.CFProtocol = CFProtocolHTTP2
	}
	t.CFExtraArgs = strings.TrimSpace(t.CFExtraArgs)
}

// Normalize clamps or fills invalid/empty fields with safe defaults, and migrates legacy single-tunnel configs.
func (c *Config) Normalize() {
	if c.ViewMode != ViewModeTopology && c.ViewMode != ViewModePort && c.ViewMode != ViewModeList {
		c.ViewMode = ViewModeTopology
	}
	if !c.MinimizeToTrayInit {
		c.MinimizeToTray = true
		c.MinimizeToTrayInit = true
	}

	// Seamless migration from legacy single-tunnel config.json -> Tunnels[0]
	if len(c.Tunnels) == 0 {
		p := c.Provider
		if !IsValidProvider(p) {
			p = ProviderCFQuick
		}
		c.Tunnels = []TunnelProfile{
			{
				ID:             "tun-1",
				Name:           DefaultTunnelName(p),
				Provider:       p,
				ServerAddr:     c.ServerAddr,
				ServerPort:     c.ServerPort,
				BaseDomain:     c.BaseDomain,
				Token:          c.Token,
				Protocol:       c.Protocol,
				UseCompression: c.UseCompression,
				CFToken:        c.CFToken,
				CFProtocol:     c.CFProtocol,
				CFNoTLSVerify:  c.CFNoTLSVerify,
				CFExtraArgs:    c.CFExtraArgs,
			},
		}
	}

	// If a legacy caller mutated top-level fields on a single-tunnel default config,
	// absorb those fields into Tunnels[0] before normalizing.
	if len(c.Tunnels) == 1 {
		t0 := &c.Tunnels[0]
		if t0.ServerAddr == "" && c.ServerAddr != "" {
			t0.ServerAddr = c.ServerAddr
		}
		if t0.BaseDomain == "" && c.BaseDomain != "" {
			t0.BaseDomain = c.BaseDomain
		}
		if t0.Token == "" && c.Token != "" {
			t0.Token = c.Token
		}
		if t0.ServerPort == DefaultServerPort && c.ServerPort > 0 && c.ServerPort != DefaultServerPort {
			t0.ServerPort = c.ServerPort
		}
		if t0.Protocol == ProtocolTCP && c.Protocol != "" && c.Protocol != ProtocolTCP {
			t0.Protocol = c.Protocol
		}
		if t0.Provider == ProviderCFQuick && IsValidProvider(c.Provider) && c.Provider != ProviderCFQuick {
			t0.Provider = c.Provider
		}
		if t0.CFToken == "" && c.CFToken != "" {
			t0.CFToken = c.CFToken
		}
	}

	seenTunnels := make(map[string]TunnelProfile, len(c.Tunnels))
	for i := range c.Tunnels {
		t := &c.Tunnels[i]
		fallbackID := fmt.Sprintf("tun-%d", i+1)
		t.Normalize(fallbackID)
		for _, dup := seenTunnels[t.ID]; dup; _, dup = seenTunnels[t.ID] {
			t.ID += "x"
		}
		seenTunnels[t.ID] = *t
	}

	// Keep legacy top-level fields mirrored from Tunnels[0] for backwards compatibility
	primary := c.Tunnels[0]
	c.Provider = primary.Provider
	c.ServerAddr = primary.ServerAddr
	c.ServerPort = primary.ServerPort
	c.BaseDomain = primary.BaseDomain
	c.Token = primary.Token
	c.Protocol = primary.Protocol
	c.UseCompression = primary.UseCompression
	c.CFToken = primary.CFToken
	c.CFProtocol = primary.CFProtocol
	c.CFNoTLSVerify = primary.CFNoTLSVerify
	c.CFExtraArgs = primary.CFExtraArgs
	c.Subdomain = CleanSubdomainInput(c.Subdomain, primary.BaseDomain)

	// Normalize local nodes (guarantee at least 1 valid node)
	if len(c.Nodes) == 0 {
		c.Nodes = []LocalNode{
			{
				ID:       "node-1",
				TunnelID: primary.ID,
				Name:     "默认服务",
				Host:     "127.0.0.1",
				Port:     DefaultLocalPort,
				Scheme:   SchemeHTTP,
				Enabled:  true,
			},
		}
	}
	seenNodeIDs := make(map[string]bool, len(c.Nodes))
	for i := range c.Nodes {
		n := &c.Nodes[i]
		n.ID = strings.TrimSpace(n.ID)
		if n.ID == "" || seenNodeIDs[n.ID] {
			n.ID = fmt.Sprintf("node-%d", i+1)
			for seenNodeIDs[n.ID] {
				n.ID += "x"
			}
		}
		seenNodeIDs[n.ID] = true

		n.TunnelID = strings.TrimSpace(n.TunnelID)
		tun, ok := seenTunnels[n.TunnelID]
		if !ok {
			n.TunnelID = primary.ID
			tun = primary
		}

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
		n.Subdomain = CleanSubdomainInput(n.Subdomain, tun.BaseDomain)
		if n.RemotePort < 0 || n.RemotePort > 65535 {
			n.RemotePort = 0
		}
		n.PathSuffix = strings.TrimSpace(n.PathSuffix)
		n.PublicHint = strings.TrimSpace(n.PublicHint)
	}
}

// FindTunnel returns a copy of the TunnelProfile with the given ID.
func (c Config) FindTunnel(tunnelID string) (TunnelProfile, bool) {
	for _, t := range c.Tunnels {
		if t.ID == tunnelID {
			return t, true
		}
	}
	return TunnelProfile{}, false
}

// ConfigForTunnel builds a single-tunnel Config view containing only the given TunnelProfile's
// settings and the LocalNodes bound to it, so existing Providers run unmodified per tunnel.
func (c Config) ConfigForTunnel(tunnelID string) (Config, TunnelProfile, bool) {
	c.Normalize()
	t, ok := c.FindTunnel(tunnelID)
	if !ok {
		return Config{}, TunnelProfile{}, false
	}
	nodes := make([]LocalNode, 0, len(c.Nodes))
	for _, n := range c.Nodes {
		if n.TunnelID == tunnelID {
			nodes = append(nodes, n)
		}
	}
	sub := Config{
		Provider:          t.Provider,
		ViewMode:          c.ViewMode,
		HasGuided:         c.HasGuided,
		Tunnels:           []TunnelProfile{t},
		Nodes:             nodes,
		ServerAddr:        t.ServerAddr,
		ServerPort:        t.ServerPort,
		BaseDomain:        t.BaseDomain,
		Token:             t.Token,
		Protocol:          t.Protocol,
		UseCompression:    t.UseCompression,
		CFToken:           t.CFToken,
		CFProtocol:        t.CFProtocol,
		CFNoTLSVerify:     t.CFNoTLSVerify,
		CFExtraArgs:       t.CFExtraArgs,
		RewriteHostHeader: c.RewriteHostHeader,
		PrecheckLocalPort: c.PrecheckLocalPort,
		MinimizeToTray:    c.MinimizeToTray,
		AutoStart:         c.AutoStart,
	}
	return sub, t, true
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

// Store manages reading and atomically writing Config JSON files with concurrency protection and .bak recovery.
type Store struct {
	mu   sync.Mutex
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
// If config.json is corrupted, it automatically attempts recovery from config.json.bak.
func (s *Store) Load() (Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cfg, err := loadConfigFile(s.path)
	if err == nil {
		return cfg, nil
	}
	// Attempt automatic fallback from .bak if primary file is corrupted
	if bakCfg, bakErr := loadConfigFile(s.path + ".bak"); bakErr == nil {
		return bakCfg, nil
	}
	return DefaultConfig(), err
}

func loadConfigFile(p string) (Config, error) {
	cfg := DefaultConfig()
	data, err := os.ReadFile(p)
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

// Save atomically persists Config to disk using a mutex-protected unique temporary file + fsync + rename,
// keeping a .bak copy of the previous valid config for crash recovery.
func (s *Store) Save(cfg Config) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	cfg.Normalize()
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	// Backup existing valid config before overwriting
	if existing, rErr := os.ReadFile(s.path); rErr == nil && len(existing) > 2 && json.Valid(existing) {
		_ = os.WriteFile(s.path+".bak", existing, 0o600)
	}

	tmpFile, err := os.CreateTemp(dir, "config-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	_ = tmpFile.Sync()
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	_ = os.Chmod(tmpPath, 0o600)

	if err := os.Rename(tmpPath, s.path); err != nil {
		_ = os.Remove(s.path)
		if err2 := os.Rename(tmpPath, s.path); err2 != nil {
			_ = os.Remove(tmpPath)
			return err2
		}
	}
	return nil
}
