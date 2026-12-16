package tunnel

import (
	"testing"
	"time"

	"tunnel-gui/internal/config"
)

func TestBuildMultiFRPConfigs(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Provider = config.ProviderFRPHTTPS
	cfg.ServerAddr = "1.2.3.4"
	cfg.BaseDomain = "t.example.com"
	cfg.Token = "tok123"
	cfg.Nodes = []config.LocalNode{
		{ID: "n1", Host: "127.0.0.1", Port: 8787, Scheme: "http", Enabled: true, Subdomain: "mcp"},
		{ID: "n2", Host: "127.0.0.1", Port: 3000, Scheme: "https", Enabled: true, Subdomain: ""},
	}

	common, proxies, bindings, err := BuildMultiFRPConfigs(cfg, cfg.EnabledNodes(), true)
	if err != nil {
		t.Fatalf("BuildMultiFRPConfigs HTTPS failed: %v", err)
	}
	if common.ServerAddr != "1.2.3.4" || len(proxies) != 2 || len(bindings) != 2 {
		t.Fatalf("unexpected HTTPS output: proxies=%d bindings=%d", len(proxies), len(bindings))
	}
	if bindings[0].publicURL != "https://mcp.t.example.com" {
		t.Fatalf("unexpected binding[0] URL: %q", bindings[0].publicURL)
	}
	if bindings[1].subdomain == "" {
		t.Fatalf("expected auto-generated subdomain for node 2")
	}

	// Test TCP mode
	cfg.Provider = config.ProviderFRPTCP
	cfg.Nodes[0].RemotePort = 18787
	_, tcpProxies, tcpBindings, err := BuildMultiFRPConfigs(cfg, cfg.EnabledNodes(), false)
	if err != nil {
		t.Fatalf("BuildMultiFRPConfigs TCP failed: %v", err)
	}
	if len(tcpProxies) != 2 || tcpBindings[0].publicURL != "http://1.2.3.4:18787" {
		t.Fatalf("unexpected TCP binding[0]: %+v", tcpBindings[0])
	}

	// Test WSS auto-routing to ServerAddr:443 with TLS.ServerName=BaseDomain (Caddy /~!frp)
	cfg.Provider = config.ProviderFRPHTTPS
	cfg.Protocol = config.ProtocolWSS
	cfg.ServerPort = config.DefaultServerPort
	wssCommon, _, _, err := BuildMultiFRPConfigs(cfg, cfg.EnabledNodes(), true)
	if err != nil {
		t.Fatalf("BuildMultiFRPConfigs WSS failed: %v", err)
	}
	if wssCommon.ServerAddr != "1.2.3.4" || wssCommon.ServerPort != 443 || wssCommon.Transport.TLS.ServerName != "t.example.com" {
		t.Fatalf("expected WSS to dial 1.2.3.4:443 (SNI=t.example.com), got %s:%d (SNI=%s)", wssCommon.ServerAddr, wssCommon.ServerPort, wssCommon.Transport.TLS.ServerName)
	}
}

func TestCFArgsAndTokenNormalization(t *testing.T) {
	tok := NormalizeCFToken("cloudflared.exe service install eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.testtoken")
	if tok != "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.testtoken" {
		t.Fatalf("unexpected normalized token: %q", tok)
	}

	cfg := config.DefaultConfig()
	cfg.CFProtocol = config.CFProtocolHTTP2
	cfg.CFNoTLSVerify = true
	args, err := BuildCFQuickArgs(cfg, cfg.Nodes[0])
	if err != nil {
		t.Fatalf("BuildCFQuickArgs failed: %v", err)
	}
	if len(args) < 4 || args[0] != "tunnel" || args[2] != "http://127.0.0.1:8787" {
		t.Fatalf("unexpected quick args: %v", args)
	}
}

func TestDiagnosticsSegments(t *testing.T) {
	h1 := DiagnoseFRPError("token in login doesn't match")
	if h1 == nil || h1.Segment != SegmentTunnel {
		t.Fatalf("expected tunnel segment hint, got %+v", h1)
	}
	h2 := DiagnoseCFError("status 429 Too Many Requests")
	if h2 == nil || h2.Segment != SegmentRemote {
		t.Fatalf("expected remote segment hint, got %+v", h2)
	}
	h3 := DiagnoseCFError("unable to reach the origin service: connection refused")
	if h3 == nil || h3.Segment != SegmentLocal {
		t.Fatalf("expected local segment hint, got %+v", h3)
	}
	// Protocol-aware FRP diagnosis: WSS failure must recommend switch_tcp, never switch_wss
	hWSS := DiagnoseFRPError("connect to server error: websocket: bad handshake", config.ProtocolWSS)
	if hWSS == nil || hWSS.QuickFix != "switch_tcp" {
		t.Fatalf("expected switch_tcp for WSS error, got %+v", hWSS)
	}
}

func TestQUICTimeoutDetectionAndSlidingWindow(t *testing.T) {
	samples := []string{
		`WRN Serve tunnel error error="accept stream listener error: failed to accept QUIC stream: timeout: no recent network activity" connIndex=2`,
		`WRN Failed to dial a quic connection error="failed to dial to edge with quic: timeout: no recent network activity" connIndex=2`,
		`WRN Connection terminated error="failed to dial to edge with quic: timeout: no recent network activity" connIndex=2`,
	}
	tracker := &quicFailureTracker{}
	base := time.Now()
	for i, s := range samples {
		if !isQUICTimeoutLine(s) {
			t.Fatalf("expected QUIC timeout detection for sample %d: %s", i, s)
		}
		count := tracker.Record(base.Add(time.Duration(i*5) * time.Second))
		if count != i+1 {
			t.Fatalf("expected count %d, got %d", i+1, count)
		}
	}
	// After window expires, old events are pruned
	if c := tracker.Record(base.Add(2 * time.Minute)); c != 1 {
		t.Fatalf("expected sliding window reset to 1, got %d", c)
	}
}
