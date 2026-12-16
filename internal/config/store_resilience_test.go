package config

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestStoreConcurrentSaveAndBakRecovery(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	store, err := NewStore(cfgPath)
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}

	// 1. Concurrent saves should never race or fail on shared temp filenames.
	var wg sync.WaitGroup
	errCh := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			cfg := DefaultConfig()
			cfg.Tunnels[0].Name = fmt.Sprintf("Tunnel-%d", idx)
			if err := store.Save(cfg); err != nil {
				errCh <- err
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent Save failed: %v", err)
	}

	// Save a known good state so .bak also contains valid JSON
	known := DefaultConfig()
	known.Tunnels[0].Name = "KnownGood-Backup"
	if err := store.Save(known); err != nil {
		t.Fatalf("save known good 1: %v", err)
	}
	known2 := DefaultConfig()
	known2.Tunnels[0].Name = "KnownGood-Latest"
	if err := store.Save(known2); err != nil {
		t.Fatalf("save known good 2: %v", err)
	}

	// 2. Corrupt primary config.json and verify automatic recovery from .bak
	if err := os.WriteFile(cfgPath, []byte("{corrupted json"), 0o600); err != nil {
		t.Fatalf("corrupt config.json: %v", err)
	}
	recovered, err := store.Load()
	if err != nil {
		t.Fatalf("expected recovery from .bak without error, got: %v", err)
	}
	if recovered.Tunnels[0].Name != "KnownGood-Backup" {
		t.Fatalf("expected recovered name %q, got %q", "KnownGood-Backup", recovered.Tunnels[0].Name)
	}
}
