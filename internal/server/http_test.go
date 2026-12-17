package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"tunnel-gui/internal/config"
)

func TestHTTPServerSidecarFlow(t *testing.T) {
	dataDir := t.TempDir()
	svc, err := NewService(ServiceOptions{DataDir: dataDir})
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	defer svc.Shutdown()

	staticFS := fstest.MapFS{
		"index.html": &fstest.MapFile{
			Data: []byte("<!doctype html><html><body>tunnel-gui-embed</body></html>"),
		},
	}

	shutdownCalled := make(chan struct{}, 1)
	srv, err := NewHTTPServer(svc, HTTPServerOptions{
		Host:         "127.0.0.1",
		Port:         0,
		AllowOrigins: []string{"http://localhost:3000"},
		StaticFS:     staticFS,
		OnShutdown: func() {
			select {
			case shutdownCalled <- struct{}{}:
			default:
			}
		},
	})
	if err != nil {
		t.Fatalf("NewHTTPServer failed: %v", err)
	}

	info, err := srv.Start()
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	if !info.Ready || info.Port <= 0 || info.Token == "" {
		t.Fatalf("unexpected handshake info: %+v", info)
	}
	if !strings.Contains(info.EmbedURL, "embed=1") || !strings.Contains(info.EmbedURL, info.Token) {
		t.Fatalf("unexpected embedUrl: %q", info.EmbedURL)
	}

	client := &http.Client{Timeout: 5 * time.Second}

	// 1. Health endpoint works without auth
	resp, err := client.Get(info.APIBase + "/health")
	if err != nil {
		t.Fatalf("GET /health failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /health, got %d", resp.StatusCode)
	}

	// 2. Protected endpoint rejects unauthenticated calls
	resp, err = client.Get(info.APIBase + "/config")
	if err != nil {
		t.Fatalf("GET /config failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", resp.StatusCode)
	}

	// 3. Static embed page returns CSP frame-ancestors + HttpOnly cookie when ?token= is valid
	req, _ := http.NewRequest(http.MethodGet, info.EmbedURL, nil)
	req.Header.Set("Origin", "http://localhost:3000")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("GET embedUrl failed: %v", err)
	}
	csp := resp.Header.Get("Content-Security-Policy")
	cors := resp.Header.Get("Access-Control-Allow-Origin")
	cookies := resp.Cookies()
	_ = resp.Body.Close()

	if !strings.Contains(csp, "frame-ancestors 'self' http://localhost:3000") {
		t.Fatalf("unexpected CSP header: %q", csp)
	}
	if cors != "http://localhost:3000" {
		t.Fatalf("unexpected CORS header: %q", cors)
	}
	foundCookie := false
	for _, c := range cookies {
		if c.Name == tokenCookieName && c.Value == info.Token && c.HttpOnly {
			foundCookie = true
		}
	}
	if !foundCookie {
		t.Fatalf("expected HttpOnly %s cookie to be set on embed load", tokenCookieName)
	}

	// 4. SSE stream receives config:updated when config is saved via PUT /api/v1/config
	sseCtx, sseCancel := context.WithCancel(context.Background())
	defer sseCancel()
	sseReq, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, info.APIBase+"/events?token="+info.Token, nil)
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatalf("SSE connect failed: %v", err)
	}
	defer sseResp.Body.Close()

	sseEventCh := make(chan string, 4)
	go func() {
		sc := bufio.NewScanner(sseResp.Body)
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, "event: ") {
				sseEventCh <- strings.TrimPrefix(line, "event: ")
			}
		}
	}()

	// Wait briefly for SSE subscription registration, then PUT updated config
	time.Sleep(80 * time.Millisecond)
	cfg := config.DefaultConfig()
	cfg.Tunnels[0].Name = "Sidecar-Custom-Tunnel"
	body, _ := json.Marshal(cfg)
	putReq, _ := http.NewRequest(http.MethodPut, info.APIBase+"/config", bytes.NewReader(body))
	putReq.Header.Set("Authorization", "Bearer "+info.Token)
	putReq.Header.Set("Content-Type", "application/json")
	putResp, err := client.Do(putReq)
	if err != nil {
		t.Fatalf("PUT /config failed: %v", err)
	}
	var savedCfg config.Config
	_ = json.NewDecoder(putResp.Body).Decode(&savedCfg)
	_ = putResp.Body.Close()
	if putResp.StatusCode != http.StatusOK || savedCfg.Tunnels[0].Name != "Sidecar-Custom-Tunnel" {
		t.Fatalf("unexpected PUT /config result: status=%d name=%q", putResp.StatusCode, savedCfg.Tunnels[0].Name)
	}

	select {
	case ev := <-sseEventCh:
		if ev != EventConfigUpdated {
			t.Fatalf("expected SSE event %q, got %q", EventConfigUpdated, ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for SSE config:updated event")
	}

	// 5. Shutdown endpoint triggers OnShutdown callback
	shutReq, _ := http.NewRequest(http.MethodPost, info.APIBase+"/shutdown", nil)
	shutReq.Header.Set("Authorization", "Bearer "+info.Token)
	shutResp, err := client.Do(shutReq)
	if err != nil {
		t.Fatalf("POST /shutdown failed: %v", err)
	}
	_ = shutResp.Body.Close()
	select {
	case <-shutdownCalled:
	case <-time.After(1 * time.Second):
		t.Fatalf("expected OnShutdown callback to be invoked")
	}
}
