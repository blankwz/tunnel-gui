package vps

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	v1 "github.com/fatedier/frp/pkg/config/v1"
	frpserver "github.com/fatedier/frp/server"
	"golang.org/x/crypto/ssh"
)

type mockSSHServer struct {
	addr           string
	port           int
	mu             sync.Mutex
	uploadedScript []byte
	commands       []string
	failOnCaddy    bool
}

func startMockSSHServer(t *testing.T, expectedUser, expectedPassword string, allowedPubKey ssh.PublicKey, failOnCaddy bool) *mockSSHServer {
	t.Helper()

	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate host key: %v", err)
	}
	hostSigner, err := ssh.NewSignerFromKey(hostPriv)
	if err != nil {
		t.Fatalf("host signer: %v", err)
	}

	cfg := &ssh.ServerConfig{
		PasswordCallback: func(conn ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			if expectedPassword != "" && conn.User() == expectedUser && string(password) == expectedPassword {
				return &ssh.Permissions{}, nil
			}
			return nil, fmt.Errorf("invalid password")
		},
		PublicKeyCallback: func(conn ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if allowedPubKey != nil && conn.User() == expectedUser && bytes.Equal(key.Marshal(), allowedPubKey.Marshal()) {
				return &ssh.Permissions{}, nil
			}
			return nil, fmt.Errorf("unknown public key")
		},
	}
	cfg.AddHostKey(hostSigner)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("ssh listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	srv := &mockSSHServer{
		addr:        ln.Addr().String(),
		port:        ln.Addr().(*net.TCPAddr).Port,
		failOnCaddy: failOnCaddy,
	}

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go srv.handleConn(conn, cfg)
		}
	}()
	return srv
}

func (s *mockSSHServer) handleConn(netConn net.Conn, cfg *ssh.ServerConfig) {
	defer netConn.Close()
	_, chans, reqs, err := ssh.NewServerConn(netConn, cfg)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)

	for newChan := range chans {
		if newChan.ChannelType() != "session" {
			_ = newChan.Reject(ssh.UnknownChannelType, "unknown channel")
			continue
		}
		ch, requests, err := newChan.Accept()
		if err != nil {
			continue
		}
		go s.handleSession(ch, requests)
	}
}

func (s *mockSSHServer) handleSession(ch ssh.Channel, in <-chan *ssh.Request) {
	defer ch.Close()
	for req := range in {
		if req.Type != "exec" {
			if req.WantReply {
				_ = req.Reply(false, nil)
			}
			continue
		}
		if len(req.Payload) < 4 {
			_ = req.Reply(false, nil)
			return
		}
		cmdLen := binary.BigEndian.Uint32(req.Payload[:4])
		cmd := string(req.Payload[4 : 4+cmdLen])
		_ = req.Reply(true, nil)

		s.mu.Lock()
		s.commands = append(s.commands, cmd)
		failOnCaddy := s.failOnCaddy
		s.mu.Unlock()

		exitCode := uint32(0)

		switch {
		case strings.Contains(cmd, "uname -srm"):
			_, _ = io.WriteString(ch, "Linux 6.1.0 x86_64\n0\nHAS_SUDO\n")
		case strings.HasPrefix(cmd, "cat > "):
			data, _ := io.ReadAll(ch)
			s.mu.Lock()
			s.uploadedScript = data
			s.mu.Unlock()
			_, _ = fmt.Fprintf(ch, "%d\n", len(data))
		case strings.Contains(cmd, "SB_STRUCTURED_STEPS=1"):
			_, _ = io.WriteString(ch, "@@SB_STEP:frps@@\n")
			_, _ = io.WriteString(ch, "\x1b[1;32m[✓]\x1b[0m frps 已安装并启动\n")
			_, _ = io.WriteString(ch, "@@SB_STEP:caddy@@\n")
			if failOnCaddy {
				_, _ = io.WriteString(ch.Stderr(), "[✗] Caddy 绑定 443 失败: address already in use\n")
				exitCode = 1
			} else {
				_, _ = io.WriteString(ch, "[✓] Caddy 已配置并启动\n")
				_, _ = io.WriteString(ch, "@@SB_STEP:verify_vps@@\n")
				_, _ = io.WriteString(ch, "[✓] sb-frps / sb-ask / caddy 均运行正常\n")
				_, _ = io.WriteString(ch, "认证 Token : leak-check-token-should-be-masked\n")
			}
		case strings.HasPrefix(cmd, "rm -f "):
			// cleanup ok
		}

		exitPayload := make([]byte, 4)
		binary.BigEndian.PutUint32(exitPayload, exitCode)
		_, _ = ch.SendRequest("exit-status", false, exitPayload)
		return
	}
}

func startLocalTestFRPS(t *testing.T, token, baseDomain string) int {
	t.Helper()
	ln1, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("alloc bindPort: %v", err)
	}
	bindPort := ln1.Addr().(*net.TCPAddr).Port
	_ = ln1.Close()

	ln2, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("alloc vhostPort: %v", err)
	}
	vhostPort := ln2.Addr().(*net.TCPAddr).Port
	_ = ln2.Close()

	cfg := &v1.ServerConfig{
		BindAddr:      "127.0.0.1",
		BindPort:      bindPort,
		ProxyBindAddr: "127.0.0.1",
		VhostHTTPPort: vhostPort,
		SubDomainHost: baseDomain,
		Auth: v1.AuthServerConfig{
			Method: v1.AuthMethodToken,
			Token:  token,
		},
	}
	cfg.Complete()

	svr, err := frpserver.NewService(cfg)
	if err != nil {
		t.Fatalf("frpserver.NewService: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		svr.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		_ = svr.Close()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	})

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", bindPort), 100*time.Millisecond)
		if err == nil {
			_ = c.Close()
			return bindPort
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("local frps did not listen in time")
	return 0
}

func waitDeployDone(t *testing.T, d *Deployer, timeout time.Duration) DeployState {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		st := d.State()
		if !st.Running && st.Completed {
			return st
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for deploy completion; state=%+v", d.State())
	return DeployState{}
}

func TestDeployerFullFlowWithPasswordAndRealFRPS(t *testing.T) {
	const (
		sshPass    = "SuperSecretSSHPass#99"
		frpToken   = "leak-check-token-should-be-masked"
		baseDomain = "t.example.com"
	)

	scriptBytes := []byte("#!/usr/bin/env bash\necho ok\n")
	sshSrv := startMockSSHServer(t, "root", sshPass, nil, false)
	frpPort := startLocalTestFRPS(t, frpToken, baseDomain)

	var (
		savedMu    sync.Mutex
		savedAddr  string
		savedPort  int
		savedDom   string
		savedToken string
	)
	deployer := NewDeployer(scriptBytes, nil, func(serverAddr string, port int, dom, tok string) {
		savedMu.Lock()
		savedAddr, savedPort, savedDom, savedToken = serverAddr, port, dom, tok
		savedMu.Unlock()
	})
	deployer.lookupHost = func(ctx context.Context, host string) ([]string, error) {
		return []string{"127.0.0.1"}, nil
	}

	if _, err := deployer.Start(DeployRequest{
		Host:       "127.0.0.1",
		SSHPort:    sshSrv.port,
		SSHUser:    "root",
		AuthType:   AuthPassword,
		Password:   sshPass,
		BaseDomain: baseDomain,
		FRPPort:    frpPort,
		Token:      frpToken,
	}); err != nil {
		t.Fatalf("deployer.Start failed: %v", err)
	}

	st := waitDeployDone(t, deployer, 10*time.Second)
	if !st.Success || !st.DNSReady {
		t.Fatalf("expected deploy success with DNSReady, got: %+v", st)
	}

	// Verify script upload matched exact bytes
	sshSrv.mu.Lock()
	uploaded := append([]byte(nil), sshSrv.uploadedScript...)
	sshSrv.mu.Unlock()
	if !bytes.Equal(uploaded, scriptBytes) {
		t.Fatalf("uploaded script mismatch: got %q want %q", string(uploaded), string(scriptBytes))
	}

	// Verify all 6 steps completed and NO secret leaked in any step log
	if len(st.Steps) != 6 {
		t.Fatalf("expected 6 steps, got %d", len(st.Steps))
	}
	for _, step := range st.Steps {
		if step.Status != StepDone {
			t.Errorf("expected step %s done, got %s (%s)", step.ID, step.Status, step.Summary)
		}
		for _, line := range step.Logs {
			if strings.Contains(line, sshPass) || strings.Contains(line, frpToken) {
				t.Errorf("secret leaked in step %s log: %q", step.ID, line)
			}
		}
	}

	savedMu.Lock()
	defer savedMu.Unlock()
	if savedAddr != "127.0.0.1" || savedPort != frpPort || savedDom != baseDomain || savedToken != frpToken {
		t.Fatalf("unexpected auto-saved config: addr=%s port=%d dom=%s tok=%s", savedAddr, savedPort, savedDom, savedToken)
	}
}

func TestDeployerPrivateKeyFileWithPassphraseAndMidStepFailure(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate ed25519: %v", err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatalf("NewPublicKey: %v", err)
	}

	const passphrase = "key-passphrase-2026"
	pemBlock, err := ssh.MarshalPrivateKeyWithPassphrase(priv, "", []byte(passphrase))
	if err != nil {
		t.Fatalf("MarshalPrivateKeyWithPassphrase: %v", err)
	}
	keyFile := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(pemBlock), 0o600); err != nil {
		t.Fatalf("write temp key: %v", err)
	}

	// Mock SSH server fails during step 4 (caddy)
	sshSrv := startMockSSHServer(t, "root", "", sshPub, true)
	deployer := NewDeployer([]byte("#!/bin/bash\n"), nil, nil)
	deployer.SkipFRPHandshake = true

	if _, err := deployer.Start(DeployRequest{
		Host:       "127.0.0.1",
		SSHPort:    sshSrv.port,
		SSHUser:    "root",
		AuthType:   AuthPrivateKey,
		KeyPath:    keyFile,
		Passphrase: passphrase,
		BaseDomain: "t.example.com",
		FRPPort:    7000,
	}); err != nil {
		t.Fatalf("deployer.Start failed: %v", err)
	}

	st := waitDeployDone(t, deployer, 8*time.Second)
	if st.Success {
		t.Fatalf("expected failure when caddy step exits non-zero, got: %+v", st)
	}
	if st.ActiveStepID != StepIDCaddy {
		t.Fatalf("expected ActiveStepID=%s, got %s", StepIDCaddy, st.ActiveStepID)
	}

	wantStatuses := map[string]string{
		StepIDConnect:   StepDone,
		StepIDUpload:    StepDone,
		StepIDFrps:      StepDone,
		StepIDCaddy:     StepError,
		StepIDVerifyVPS: StepPending,
		StepIDVerifyE2E: StepPending,
	}
	for _, step := range st.Steps {
		if step.Status != wantStatuses[step.ID] {
			t.Errorf("step %s: got status %s, want %s", step.ID, step.Status, wantStatuses[step.ID])
		}
	}
}

func TestDeployStateJSONNeverSerializesNullLogs(t *testing.T) {
	d := NewDeployer([]byte("#!/bin/bash\n"), nil, nil)
	raw, err := json.Marshal(d.State())
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	if strings.Contains(string(raw), `"logs":null`) {
		t.Fatalf("DeployState JSON must never contain \"logs\":null (causes React crash): %s", string(raw))
	}
}
