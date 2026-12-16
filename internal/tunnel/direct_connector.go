package tunnel

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"strconv"
	"sync"
	"time"

	frpclient "github.com/fatedier/frp/client"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/fatedier/frp/pkg/transport"
	netpkg "github.com/fatedier/frp/pkg/util/net"
	fmux "github.com/hashicorp/yamux"
	"github.com/samber/lo"

	"tunnel-gui/internal/netutil"
)

// directTCPConnector dials frps directly over the physical network interface when a local TUN proxy is active,
// falling back seamlessly to the default OS route if direct dialing fails.
type directTCPConnector struct {
	ctx context.Context
	cfg *v1.ClientCommonConfig

	muxSession *fmux.Session
	closeOnce  sync.Once
}

func newSmartConnector(ctx context.Context, cfg *v1.ClientCommonConfig) frpclient.Connector {
	if cfg != nil &&
		(cfg.Transport.Protocol == "tcp" || cfg.Transport.Protocol == "wss") &&
		lo.FromPtr(cfg.Transport.TCPMux) &&
		!netutil.IsLoopbackHost(cfg.ServerAddr) &&
		netutil.HasActiveTUN() {
		return &directTCPConnector{ctx: ctx, cfg: cfg}
	}
	return frpclient.NewConnector(ctx, cfg)
}

func (c *directTCPConnector) Open() error {
	addr := net.JoinHostPort(c.cfg.ServerAddr, strconv.Itoa(c.cfg.ServerPort))
	timeout := time.Duration(c.cfg.Transport.DialServerTimeout) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}

	rawConn, _, err := netutil.DialSmartContext(c.ctx, "tcp", addr, timeout)
	if err != nil {
		return err
	}

	conn := rawConn
	isWSS := c.cfg.Transport.Protocol == "wss"
	tlsEnable := lo.FromPtr(c.cfg.Transport.TLS.Enable) || isWSS
	sn := c.cfg.Transport.TLS.ServerName
	if sn == "" {
		sn = c.cfg.ServerAddr
	}
	if tlsEnable {
		tlsCfg, err := transport.NewClientTLSConfig(
			c.cfg.Transport.TLS.CertFile,
			c.cfg.Transport.TLS.KeyFile,
			c.cfg.Transport.TLS.TrustedCaFile,
			sn,
		)
		if err != nil {
			_ = rawConn.Close()
			return err
		}
		if isWSS {
			// Caddy WebSocket upgrade requires HTTP/1.1 over TLS
			tlsCfg.NextProtos = []string{"http/1.1"}
		}
		tlsConn := tls.Client(rawConn, tlsCfg)
		if err := tlsConn.HandshakeContext(c.ctx); err != nil {
			_ = rawConn.Close()
			return err
		}
		conn = tlsConn
	}
	if isWSS {
		_, wsConn, err := netpkg.DialHookWebsocket("tcp", sn)(c.ctx, conn, addr)
		if err != nil {
			_ = conn.Close()
			return err
		}
		conn = wsConn
	}

	fmuxCfg := fmux.DefaultConfig()
	fmuxCfg.KeepAliveInterval = time.Duration(c.cfg.Transport.TCPMuxKeepaliveInterval) * time.Second
	fmuxCfg.LogOutput = io.Discard
	fmuxCfg.MaxStreamWindowSize = 6 * 1024 * 1024
	session, err := fmux.Client(conn, fmuxCfg)
	if err != nil {
		_ = conn.Close()
		return err
	}
	c.muxSession = session
	return nil
}

func (c *directTCPConnector) Connect() (net.Conn, error) {
	return c.muxSession.OpenStream()
}

func (c *directTCPConnector) Close() error {
	c.closeOnce.Do(func() {
		if c.muxSession != nil {
			_ = c.muxSession.Close()
		}
	})
	return nil
}
