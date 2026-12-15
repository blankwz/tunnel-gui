package vps

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"tunnel-gui/internal/tunnel"
)

func TestGenerateInstallCommandAndBase64RoundTrip(t *testing.T) {
	scriptPath := filepath.Join("..", "..", "scripts", "install-vps.sh")
	scriptBytes, err := os.ReadFile(scriptPath)
	if err != nil {
		t.Fatalf("read install-vps.sh: %v", err)
	}

	if cmd := exec.Command("bash", "-n", scriptPath); cmd != nil {
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("install-vps.sh bash -n failed: %v\n%s", err, string(out))
		}
	}

	res, err := GenerateInstallCommand(scriptBytes, InstallRequest{
		BaseDomain: "https://T.Example.com/",
		ServerHost: "203.0.113.10",
		FRPPort:    7443,
		Email:      "ops@example.com",
	})
	if err != nil {
		t.Fatalf("GenerateInstallCommand failed: %v", err)
	}

	if res.BaseDomain != "t.example.com" || res.ServerHost != "203.0.113.10" || res.FRPPort != 7443 {
		t.Fatalf("unexpected result fields: %+v", res)
	}
	if len(res.Token) != 32 {
		t.Fatalf("expected 32-char generated hex token, got %q", res.Token)
	}
	if !strings.Contains(res.OneLineCmd, "| base64 -d | sudo bash -s --") {
		t.Fatalf("unexpected one-line command: %s", res.OneLineCmd)
	}

	// Verify the generated ConnectionURI parses cleanly back into exact parameters!
	parsed, err := tunnel.ParseConnectionInput(res.ConnectionURI)
	if err != nil {
		t.Fatalf("ParseConnectionInput(%q) failed: %v", res.ConnectionURI, err)
	}
	if parsed.Token != res.Token || parsed.ServerAddr != "203.0.113.10" ||
		parsed.ServerPort != 7443 || parsed.BaseDomain != "t.example.com" {
		t.Fatalf("parsed URI mismatch: %+v", parsed)
	}

	// Verify embedded base64 payload decodes back to identical install-vps.sh bytes.
	start := strings.Index(res.OneLineCmd, "printf '%s' '") + len("printf '%s' '")
	end := strings.Index(res.OneLineCmd[start:], "'") + start
	decoded, err := base64.StdEncoding.DecodeString(res.OneLineCmd[start:end])
	if err != nil {
		t.Fatalf("base64 decode failed: %v", err)
	}
	if string(decoded) != string(scriptBytes) {
		t.Fatalf("decoded script mismatch")
	}
}

func TestGenerateInstallCommandRejectsInvalidDomain(t *testing.T) {
	if _, err := GenerateInstallCommand([]byte("#!/bin/bash\n"), InstallRequest{
		BaseDomain: "localhost",
	}); err == nil {
		t.Fatal("expected error for single-label domain")
	}
}
