package config

import (
	"path/filepath"
	"testing"
)

func TestDefaultConfigAndNormalize(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Provider != ProviderCFQuick {
		t.Fatalf("expected default provider %q, got %q", ProviderCFQuick, cfg.Provider)
	}
	if len(cfg.Nodes) != 1 || cfg.Nodes[0].Host != "127.0.0.1" || cfg.Nodes[0].Port != DefaultLocalPort {
		t.Fatalf("unexpected default nodes: %+v", cfg.Nodes)
	}

	cfg.Provider = "invalid-engine"
	cfg.ServerAddr = "https://t.example.com:7001/path"
	cfg.Nodes = []LocalNode{
		{ID: "", Host: "", Port: 99999, Scheme: "ftp", Subdomain: "mcp.t.example.com", Enabled: true},
		{ID: "node-1", Host: "192.168.1.5", Port: 3000, Scheme: "https", Enabled: true},
	}
	cfg.Normalize()

	if cfg.Provider != ProviderCFQuick {
		t.Fatalf("expected fallback provider, got %q", cfg.Provider)
	}
	if cfg.ServerAddr != "t.example.com" || cfg.ServerPort != 7001 || cfg.BaseDomain != "t.example.com" {
		t.Fatalf("unexpected server normalization: addr=%q port=%d domain=%q", cfg.ServerAddr, cfg.ServerPort, cfg.BaseDomain)
	}
	if cfg.Nodes[0].Host != "127.0.0.1" || cfg.Nodes[0].Port != DefaultLocalPort || cfg.Nodes[0].Scheme != SchemeHTTP {
		t.Fatalf("unexpected node[0] normalization: %+v", cfg.Nodes[0])
	}
	if cfg.Nodes[0].Subdomain != "mcp" {
		t.Fatalf("expected stripped subdomain 'mcp', got %q", cfg.Nodes[0].Subdomain)
	}
	if cfg.Nodes[0].ID == cfg.Nodes[1].ID {
		t.Fatalf("expected unique node IDs, got %q and %q", cfg.Nodes[0].ID, cfg.Nodes[1].ID)
	}
}

func TestStoreSaveAndLoad(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}

	cfg := DefaultConfig()
	cfg.Provider = ProviderFRPHTTPS
	cfg.HasGuided = true
	cfg.ServerAddr = "1.2.3.4"
	cfg.BaseDomain = "t.example.com"
	cfg.Token = "secret-token"
	cfg.Nodes = append(cfg.Nodes, LocalNode{
		ID:        "node-2",
		Name:      "Web",
		Host:      "127.0.0.1",
		Port:      3000,
		Scheme:    SchemeHTTP,
		Enabled:   true,
		Subdomain: "web",
	})

	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if loaded.Provider != ProviderFRPHTTPS || !loaded.HasGuided || len(loaded.Nodes) != 2 {
		t.Fatalf("unexpected loaded config: %+v", loaded)
	}
	if loaded.Nodes[1].Subdomain != "web" || loaded.Nodes[1].Port != 3000 {
		t.Fatalf("unexpected loaded node[1]: %+v", loaded.Nodes[1])
	}
}

func TestMultiTunnelPoolAndConfigForTunnel(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Tunnels = []TunnelProfile{
		{ID: "tun-frp", Name: "HK VPS", Provider: ProviderFRPHTTPS, ServerAddr: "1.2.3.4", BaseDomain: "vps.example.com", Token: "tok"},
		{ID: "tun-cf", Name: "CF Quick", Provider: ProviderCFQuick},
	}
	cfg.Nodes = []LocalNode{
		{ID: "n1", TunnelID: "tun-frp", Host: "127.0.0.1", Port: 8787, Scheme: "http", Enabled: true, Subdomain: "mcp"},
		{ID: "n2", TunnelID: "tun-cf", Host: "127.0.0.1", Port: 8787, Scheme: "http", Enabled: true},
	}
	cfg.Normalize()

	subFRP, profFRP, ok := cfg.ConfigForTunnel("tun-frp")
	if !ok || profFRP.Provider != ProviderFRPHTTPS || len(subFRP.Nodes) != 1 || subFRP.Nodes[0].ID != "n1" {
		t.Fatalf("unexpected subFRP: ok=%v prof=%+v nodes=%+v", ok, profFRP, subFRP.Nodes)
	}
	subCF, profCF, ok := cfg.ConfigForTunnel("tun-cf")
	if !ok || profCF.Provider != ProviderCFQuick || len(subCF.Nodes) != 1 || subCF.Nodes[0].ID != "n2" {
		t.Fatalf("unexpected subCF: ok=%v prof=%+v nodes=%+v", ok, profCF, subCF.Nodes)
	}
}
