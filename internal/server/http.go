package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"tunnel-gui/internal/config"
	"tunnel-gui/internal/vps"
)

const tokenCookieName = "tunnel_gui_token"

// HTTPServerOptions configures the embedded Sidecar HTTP/SSE + UI server.
type HTTPServerOptions struct {
	Host             string   // Default: "127.0.0.1"
	Port             int      // Default: 0 (OS assigns an ephemeral free port)
	Token            string   // Empty => auto-generated 32-char random hex token (unless NoAuth is true)
	NoAuth           bool     // Disable token auth (local development only)
	AllowOrigins     []string // Allowed CORS & CSP frame-ancestors origins; empty => localhost/127.0.0.1/file/tauri defaults
	NoUI             bool     // Disable serving embedded React frontend
	StaticFS         fs.FS    // Sub-FS pointing directly to built frontend/dist contents (index.html at root)
	InstallVPSScript []byte
	OnShutdown       func()
}

// HandshakeInfo is printed as a single JSON line to stdout once the sidecar is listening and ready.
type HandshakeInfo struct {
	Ready    bool   `json:"ready"`
	PID      int    `json:"pid"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	URL      string `json:"url"`
	APIBase  string `json:"apiBase"`
	EmbedURL string `json:"embedUrl"`
	Token    string `json:"token,omitempty"`
	DataDir  string `json:"dataDir"`
}

// HTTPServer exposes Service over local HTTP REST API, SSE events, and optional embedded React UI.
type HTTPServer struct {
	svc  *Service
	opts HTTPServerOptions

	mu       sync.Mutex
	listener net.Listener
	srv      *http.Server
	addr     string
	port     int
	token    string
	closed   bool
}

// NewHTTPServer constructs an HTTPServer bound to svc.
func NewHTTPServer(svc *Service, opts HTTPServerOptions) (*HTTPServer, error) {
	if svc == nil {
		return nil, errors.New("service cannot be nil")
	}
	if strings.TrimSpace(opts.Host) == "" {
		opts.Host = "127.0.0.1"
	}
	token := strings.TrimSpace(opts.Token)
	if !opts.NoAuth && token == "" {
		buf := make([]byte, 16)
		if _, err := rand.Read(buf); err != nil {
			return nil, fmt.Errorf("生成会话 Token 失败: %w", err)
		}
		token = hex.EncodeToString(buf)
	}

	s := &HTTPServer{
		svc:   svc,
		opts:  opts,
		token: token,
	}
	return s, nil
}

// Start binds the TCP listener, launches the HTTP server in the background, and returns HandshakeInfo.
func (s *HTTPServer) Start() (HandshakeInfo, error) {
	bindAddr := fmt.Sprintf("%s:%d", s.opts.Host, s.opts.Port)
	ln, err := net.Listen("tcp", bindAddr)
	if err != nil {
		return HandshakeInfo{}, fmt.Errorf("监听 %s 失败: %w", bindAddr, err)
	}

	tcpAddr, _ := ln.Addr().(*net.TCPAddr)
	port := s.opts.Port
	if tcpAddr != nil {
		port = tcpAddr.Port
	}

	srv := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	s.mu.Lock()
	s.listener = ln
	s.srv = srv
	s.addr = ln.Addr().String()
	s.port = port
	s.mu.Unlock()

	go func() {
		_ = srv.Serve(ln)
	}()

	baseURL := fmt.Sprintf("http://%s:%d", s.opts.Host, port)
	embedURL := baseURL + "/?embed=1"
	if !s.opts.NoAuth && s.token != "" {
		embedURL = fmt.Sprintf("%s/?embed=1&token=%s", baseURL, url.QueryEscape(s.token))
	}

	return HandshakeInfo{
		Ready:    true,
		PID:      os.Getpid(),
		Host:     s.opts.Host,
		Port:     port,
		URL:      baseURL,
		APIBase:  baseURL + "/api/v1",
		EmbedURL: embedURL,
		Token:    s.token,
		DataDir:  s.svc.DataDir(),
	}, nil
}

// Shutdown gracefully stops the HTTP server.
func (s *HTTPServer) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	srv := s.srv
	s.mu.Unlock()

	if srv != nil {
		return srv.Shutdown(ctx)
	}
	return nil
}

// Token returns the active authentication token (empty if NoAuth is true).
func (s *HTTPServer) Token() string {
	return s.token
}

// Handler returns the root http.Handler (also usable directly with httptest.NewServer).
func (s *HTTPServer) Handler() http.Handler {
	mux := http.NewServeMux()

	// Health check (unauthenticated so host readiness probes work easily)
	mux.HandleFunc("/api/v1/health", s.handleHealth)

	// Authenticated API routes
	api := http.NewServeMux()
	api.Handle("/api/v1/events", s.svc.Broker())
	api.HandleFunc("/api/v1/config", s.handleConfig)
	api.HandleFunc("/api/v1/cf/binary", s.handleCFBinary)
	api.HandleFunc("/api/v1/cf/download", s.handleCFDownload)
	api.HandleFunc("/api/v1/status", s.handleStatus)
	api.HandleFunc("/api/v1/tunnels/start", s.handleStartAll)
	api.HandleFunc("/api/v1/tunnels/stop", s.handleStopAll)
	api.HandleFunc("/api/v1/tunnels/", s.handleTunnelByID)
	api.HandleFunc("/api/v1/nodes/", s.handleNodeByID)
	api.HandleFunc("/api/v1/logs", s.handleLogs)
	api.HandleFunc("/api/v1/logs/path", s.handleLogPath)
	api.HandleFunc("/api/v1/logs/open-dir", s.handleOpenLogDir)
	api.HandleFunc("/api/v1/probe/local", s.handleProbeLocal)
	api.HandleFunc("/api/v1/probe/local-batch", s.handleProbeLocalBatch)
	api.HandleFunc("/api/v1/probe/public", s.handleProbePublic)
	api.HandleFunc("/api/v1/utils/parse-connection", s.handleParseConnection)
	api.HandleFunc("/api/v1/utils/build-uri", s.handleBuildURI)
	api.HandleFunc("/api/v1/utils/random-token", s.handleRandomToken)
	api.HandleFunc("/api/v1/vps/install-command", s.handleVPSInstallCmd)
	api.HandleFunc("/api/v1/vps/deploy/start", s.handleVPSDeployStart)
	api.HandleFunc("/api/v1/vps/deploy/cancel", s.handleVPSDeployCancel)
	api.HandleFunc("/api/v1/vps/deploy/state", s.handleVPSDeployState)
	api.HandleFunc("/api/v1/vps/test", s.handleVPSTest)
	api.HandleFunc("/api/v1/shutdown", s.handleShutdown)

	mux.Handle("/api/v1/", s.withAuth(api))

	if !s.opts.NoUI && s.opts.StaticFS != nil {
		mux.Handle("/", s.staticSPAHandler(s.opts.StaticFS))
	} else {
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, map[string]interface{}{
				"service": "tunnel-gui-sidecar",
				"ui":      false,
				"apiBase": "/api/v1",
			})
		})
	}

	return s.withSecurityAndCORS(mux)
}

func (s *HTTPServer) withSecurityAndCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if origin != "" && s.isOriginAllowed(origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Tunnel-Token")
		}

		// Set CSP frame-ancestors so authorized host apps can embed via <iframe> safely
		w.Header().Set("Content-Security-Policy", "frame-ancestors "+s.frameAncestorsHeader())

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func (s *HTTPServer) isOriginAllowed(origin string) bool {
	if len(s.opts.AllowOrigins) == 0 {
		// Safe local-first default: allow localhost / 127.0.0.1 / Electron file: / Tauri
		lower := strings.ToLower(origin)
		return lower == "null" ||
			strings.HasPrefix(lower, "http://localhost") ||
			strings.HasPrefix(lower, "https://localhost") ||
			strings.HasPrefix(lower, "http://127.0.0.1") ||
			strings.HasPrefix(lower, "https://127.0.0.1") ||
			strings.HasPrefix(lower, "tauri://") ||
			strings.HasPrefix(lower, "app://") ||
			strings.HasPrefix(lower, "file://")
	}
	for _, allowed := range s.opts.AllowOrigins {
		a := strings.TrimSpace(allowed)
		if a == "*" || strings.EqualFold(a, origin) {
			return true
		}
	}
	return false
}

func (s *HTTPServer) frameAncestorsHeader() string {
	if len(s.opts.AllowOrigins) == 0 {
		return "'self' http://localhost:* https://localhost:* http://127.0.0.1:* https://127.0.0.1:* file: tauri: app:"
	}
	parts := make([]string, 0, len(s.opts.AllowOrigins)+1)
	parts = append(parts, "'self'")
	for _, a := range s.opts.AllowOrigins {
		a = strings.TrimSpace(a)
		if a == "*" {
			return "*"
		}
		if a != "" {
			parts = append(parts, a)
		}
	}
	return strings.Join(parts, " ")
}

func (s *HTTPServer) withAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.opts.NoAuth || s.token == "" {
			next.ServeHTTP(w, r)
			return
		}
		if s.isAuthorized(r) {
			next.ServeHTTP(w, r)
			return
		}
		writeError(w, http.StatusUnauthorized, "未授权访问：缺少或无效的会话 Token")
	})
}

func (s *HTTPServer) isAuthorized(r *http.Request) bool {
	candidates := make([]string, 0, 4)
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		candidates = append(candidates, strings.TrimSpace(auth[7:]))
	}
	if h := strings.TrimSpace(r.Header.Get("X-Tunnel-Token")); h != "" {
		candidates = append(candidates, h)
	}
	if q := strings.TrimSpace(r.URL.Query().Get("token")); q != "" {
		candidates = append(candidates, q)
	}
	if c, err := r.Cookie(tokenCookieName); err == nil && strings.TrimSpace(c.Value) != "" {
		candidates = append(candidates, strings.TrimSpace(c.Value))
	}

	expected := []byte(s.token)
	for _, cand := range candidates {
		if subtle.ConstantTimeCompare([]byte(cand), expected) == 1 {
			return true
		}
	}
	return false
}

func (s *HTTPServer) staticSPAHandler(staticFS fs.FS) http.Handler {
	fileServer := http.FileServer(http.FS(staticFS))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// If a valid ?token= is passed on initial page/iframe load, also set an HttpOnly cookie
		if !s.opts.NoAuth && s.token != "" {
			if qTok := strings.TrimSpace(r.URL.Query().Get("token")); qTok != "" &&
				subtle.ConstantTimeCompare([]byte(qTok), []byte(s.token)) == 1 {
				http.SetCookie(w, &http.Cookie{
					Name:     tokenCookieName,
					Value:    s.token,
					Path:     "/",
					HttpOnly: true,
					SameSite: http.SameSiteLaxMode,
				})
			}
		}

		cleanPath := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if cleanPath == "" || cleanPath == "." {
			cleanPath = "index.html"
		}
		if f, err := staticFS.Open(cleanPath); err == nil {
			_ = f.Close()
			fileServer.ServeHTTP(w, r)
			return
		}
		// Fallback to index.html for SPA routes
		indexBytes, err := fs.ReadFile(staticFS, "index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(indexBytes)
	})
}

// --- API Handlers ---

func (s *HTTPServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	st := s.svc.GetTunnelStatus()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":        true,
		"pid":       os.Getpid(),
		"state":     st.State,
		"publicUrl": st.PublicURL,
		"dataDir":   s.svc.DataDir(),
	})
}

func (s *HTTPServer) handleConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.svc.GetConfig())
	case http.MethodPut, http.MethodPost:
		var cfg config.Config
		if err := decodeJSON(r, &cfg); err != nil {
			writeError(w, http.StatusBadRequest, "无效的配置 JSON: "+err.Error())
			return
		}
		saved, err := s.svc.SaveConfig(cfg)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, saved)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *HTTPServer) handleCFBinary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, s.svc.GetCFBinaryStatus())
}

func (s *HTTPServer) handleCFDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	bin, err := s.svc.DownloadCloudflared()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, bin)
}

func (s *HTTPServer) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, s.svc.GetTunnelStatus())
}

func (s *HTTPServer) handleStartAll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	cfg := s.svc.GetConfig()
	if r.Body != nil {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 2<<20))
		if len(strings.TrimSpace(string(body))) > 0 {
			if err := json.Unmarshal(body, &cfg); err != nil {
				writeError(w, http.StatusBadRequest, "无效的配置 JSON: "+err.Error())
				return
			}
		}
	}
	st, err := s.svc.StartTunnel(cfg)
	if err != nil {
		writeErrorWithData(w, http.StatusBadRequest, err.Error(), st)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *HTTPServer) handleStopAll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	st, err := s.svc.StopTunnel()
	if err != nil {
		writeErrorWithData(w, http.StatusInternalServerError, err.Error(), st)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *HTTPServer) handleTunnelByID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/tunnels/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) != 2 {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	tunnelID, action := parts[0], parts[1]
	switch action {
	case "start":
		cfg := s.svc.GetConfig()
		if r.Body != nil {
			body, _ := io.ReadAll(io.LimitReader(r.Body, 2<<20))
			if len(strings.TrimSpace(string(body))) > 0 {
				if err := json.Unmarshal(body, &cfg); err != nil {
					writeError(w, http.StatusBadRequest, "无效的配置 JSON: "+err.Error())
					return
				}
			}
		}
		st, err := s.svc.StartTunnelByID(cfg, tunnelID)
		if err != nil {
			writeErrorWithData(w, http.StatusBadRequest, err.Error(), st)
			return
		}
		writeJSON(w, http.StatusOK, st)
	case "stop":
		st, err := s.svc.StopTunnelByID(tunnelID)
		if err != nil {
			writeErrorWithData(w, http.StatusInternalServerError, err.Error(), st)
			return
		}
		writeJSON(w, http.StatusOK, st)
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

func (s *HTTPServer) handleNodeByID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/nodes/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) != 2 {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	nodeID, action := parts[0], parts[1]
	switch action {
	case "start":
		cfg := s.svc.GetConfig()
		if r.Body != nil {
			body, _ := io.ReadAll(io.LimitReader(r.Body, 2<<20))
			if len(strings.TrimSpace(string(body))) > 0 {
				if err := json.Unmarshal(body, &cfg); err != nil {
					writeError(w, http.StatusBadRequest, "无效的配置 JSON: "+err.Error())
					return
				}
			}
		}
		st, err := s.svc.StartNode(cfg, nodeID)
		if err != nil {
			writeErrorWithData(w, http.StatusBadRequest, err.Error(), st)
			return
		}
		writeJSON(w, http.StatusOK, st)
	case "stop":
		st, err := s.svc.StopNode(nodeID)
		if err != nil {
			writeErrorWithData(w, http.StatusInternalServerError, err.Error(), st)
			return
		}
		writeJSON(w, http.StatusOK, st)
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

func (s *HTTPServer) handleLogs(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.svc.GetLogs())
	case http.MethodDelete:
		s.svc.ClearLogs()
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *HTTPServer) handleLogPath(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"path": s.svc.GetLogFilePath()})
}

func (s *HTTPServer) handleOpenLogDir(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if err := s.svc.OpenLogDir(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *HTTPServer) handleProbeLocal(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Host string `json:"host"`
		Port int    `json:"port"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.svc.CheckLocalTarget(req.Host, req.Port))
}

func (s *HTTPServer) handleProbeLocalBatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Nodes []config.LocalNode `json:"nodes"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.svc.CheckAllLocalTargets(req.Nodes))
}

func (s *HTTPServer) handleProbePublic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		PublicURL  string `json:"publicUrl"`
		Provider   string `json:"provider"`
		ServerAddr string `json:"serverAddr"`
		RemotePort int    `json:"remotePort"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.svc.TestPublicEndpoint(req.PublicURL, req.Provider, req.ServerAddr, req.RemotePort))
}

func (s *HTTPServer) handleParseConnection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Raw string `json:"raw"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	parsed, err := s.svc.ParseConnectionInput(req.Raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, parsed)
}

func (s *HTTPServer) handleBuildURI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Config           config.Config `json:"config"`
		IncludeSubdomain bool          `json:"includeSubdomain"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"uri": s.svc.BuildConnectionURI(req.Config, req.IncludeSubdomain),
	})
}

func (s *HTTPServer) handleRandomToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	tok, err := s.svc.GenerateRandomToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": tok})
}

func (s *HTTPServer) handleVPSInstallCmd(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req vps.InstallRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := s.svc.GenerateVPSInstallCommand(s.opts.InstallVPSScript, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *HTTPServer) handleVPSDeployStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req vps.DeployRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	st, err := s.svc.StartVPSDeploy(req)
	if err != nil {
		writeErrorWithData(w, http.StatusBadRequest, err.Error(), st)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *HTTPServer) handleVPSDeployCancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	s.svc.CancelVPSDeploy()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *HTTPServer) handleVPSDeployState(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, s.svc.GetVPSDeployState())
}

func (s *HTTPServer) handleVPSTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var cfg config.Config
	if err := decodeJSON(r, &cfg); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.svc.TestVPSConnection(cfg))
}

func (s *HTTPServer) handleShutdown(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"shuttingDown": true})
	if s.opts.OnShutdown != nil {
		go func() {
			time.Sleep(50 * time.Millisecond)
			s.opts.OnShutdown()
		}()
	}
}

func decodeJSON(r *http.Request, dst interface{}) error {
	if r.Body == nil {
		return errors.New("请求体为空")
	}
	defer r.Body.Close()
	return json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(dst)
}

func writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]interface{}{
		"error": msg,
	})
}

func writeErrorWithData(w http.ResponseWriter, status int, msg string, data interface{}) {
	writeJSON(w, status, map[string]interface{}{
		"error": msg,
		"data":  data,
	})
}
