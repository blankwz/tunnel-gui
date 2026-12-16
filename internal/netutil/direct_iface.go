package netutil

import (
	"context"
	"fmt"
	"net"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

// PhysicalInterface describes an active non-virtual local network interface.
type PhysicalInterface struct {
	Index int
	Name  string
	IP    net.IP
}

var (
	preferredMu       sync.RWMutex
	preferredIface    string
	preferredCachedAt time.Time
)

var virtualIfaceKeywords = []string{
	"utun", "tun", "tap", "ppp", "wg", "tailscale", "bridge",
	"awdl", "llw", "anpi", "gif", "stf", "docker", "br-", "veth",
	"virbr", "vmnet", "vmware", "wintun", "clash", "mihomo", "meta",
	"sing-box", "vethernet", "loopback", "virtual", "zerotier",
	"hamachi", "radmin", "npcap", "vbox", "hyper-v", "bluetooth",
	"wsl", "isatap", "teredo",
}

var tunIfaceKeywords = []string{
	"utun", "wintun", "clash", "mihomo", "meta", "sing-box", "singbox",
	"surge", "shadowrocket", "loon", "tun", "tailscale", "wg",
}

// IsFakeIPRange reports whether ip falls inside 198.18.0.0/15 (commonly used by TUN proxies).
func IsFakeIPRange(ip net.IP) bool {
	v4 := ip.To4()
	if v4 == nil {
		return false
	}
	return v4[0] == 198 && (v4[1] == 18 || v4[1] == 19)
}

func isVirtualName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	for _, kw := range virtualIfaceKeywords {
		if strings.HasPrefix(lower, kw) || strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

// HasActiveTUN reports whether a local TUN / fake-IP virtual interface appears to be active.
func HasActiveTUN() bool {
	ifaces, err := net.Interfaces()
	if err != nil {
		return false
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		lower := strings.ToLower(iface.Name)
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok || ipNet.IP == nil {
				continue
			}
			if IsFakeIPRange(ipNet.IP) {
				return true
			}
			if iface.Flags&net.FlagPointToPoint != 0 && ipNet.IP.To4() != nil && !ipNet.IP.IsLoopback() && !ipNet.IP.IsLinkLocalUnicast() {
				for _, kw := range tunIfaceKeywords {
					if strings.Contains(lower, kw) {
						return true
					}
				}
			}
		}
	}
	return false
}

func getCachedPreferredIface() string {
	preferredMu.RLock()
	defer preferredMu.RUnlock()
	if preferredIface != "" && time.Since(preferredCachedAt) < 2*time.Minute {
		return preferredIface
	}
	return ""
}

func setCachedPreferredIface(name string) {
	if name == "" || name == "loopback" || name == "default" {
		return
	}
	preferredMu.Lock()
	preferredIface = name
	preferredCachedAt = time.Now()
	preferredMu.Unlock()
}

// ClearPreferredIfaceCache invalidates the cached physical NIC so the next dial re-evaluates routes
// (useful after network switches, sleep/wake, or tunnel reconnects).
func ClearPreferredIfaceCache() {
	preferredMu.Lock()
	preferredIface = ""
	preferredCachedAt = time.Time{}
	preferredMu.Unlock()
}

// PhysicalInterfaces returns active physical IPv4-capable interfaces ordered with the cached/default-route interface first.
func PhysicalInterfaces() []PhysicalInterface {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}

	prefName := getCachedPreferredIface()
	defName := defaultRouteInterface()
	var out []PhysicalInterface

	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		if iface.Flags&net.FlagLoopback != 0 || iface.Flags&net.FlagPointToPoint != 0 {
			continue
		}
		if isVirtualName(iface.Name) {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok || ipNet.IP == nil {
				continue
			}
			v4 := ipNet.IP.To4()
			if v4 == nil || v4.IsLoopback() || v4.IsLinkLocalUnicast() || IsFakeIPRange(v4) {
				continue
			}
			out = append(out, PhysicalInterface{
				Index: iface.Index,
				Name:  iface.Name,
				IP:    v4,
			})
			break
		}
	}

	rank := func(name string) int {
		if prefName != "" && name == prefName {
			return 0
		}
		if defName != "" && name == defName {
			return 1
		}
		return 2
	}

	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := rank(out[i].Name), rank(out[j].Name)
		if ri != rj {
			return ri < rj
		}
		return out[i].Index < out[j].Index
	})
	return out
}

// IsLoopbackHost reports whether host is localhost or a loopback IP address.
func IsLoopbackHost(host string) bool {
	h := strings.TrimSpace(strings.ToLower(host))
	if h == "localhost" {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

func dialOnInterface(ctx context.Context, network, addr string, iface PhysicalInterface, timeout time.Duration) (net.Conn, error) {
	dialNet := network
	switch dialNet {
	case "tcp":
		dialNet = "tcp4"
	case "udp":
		dialNet = "udp4"
	}

	var localAddr net.Addr
	if strings.HasPrefix(dialNet, "tcp") {
		localAddr = &net.TCPAddr{IP: iface.IP}
	} else if strings.HasPrefix(dialNet, "udp") {
		localAddr = &net.UDPAddr{IP: iface.IP}
	}

	idx := iface.Index
	name := iface.Name
	d := &net.Dialer{
		Timeout:   timeout,
		LocalAddr: localAddr,
		Control: func(netw, address string, c syscall.RawConn) error {
			return bindSocketToInterface(netw, c, idx, name)
		},
	}
	return d.DialContext(ctx, dialNet, addr)
}

// DialDirectContext dials addr directly over physical network interfaces (bypassing local TUN/utun routes).
// Multiple candidate interfaces are raced in parallel so disconnected/secondary NICs never cause serial timeouts.
func DialDirectContext(ctx context.Context, network, addr string, timeout time.Duration) (net.Conn, string, error) {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	host, port, err := net.SplitHostPort(addr)
	if err == nil && IsLoopbackHost(host) {
		d := &net.Dialer{Timeout: timeout}
		conn, err := d.DialContext(ctx, network, addr)
		return conn, "loopback", err
	}

	// If addr uses a domain name (not an IP) while TUN is active, resolve its real IPv4
	// via public DNS over the physical NIC first so we never dial a Fake-IP (198.18.0.0/15).
	dialAddr := addr
	if err == nil && host != "" && net.ParseIP(host) == nil && HasActiveTUN() {
		if addrs, rErr := LookupHostDirect(ctx, host); rErr == nil {
			for _, a := range addrs {
				if ip := net.ParseIP(a); ip != nil && ip.To4() != nil && !IsFakeIPRange(ip) {
					dialAddr = net.JoinHostPort(ip.String(), port)
					break
				}
			}
		}
	}

	ifaces := PhysicalInterfaces()
	if len(ifaces) == 0 {
		return nil, "", fmt.Errorf("未找到可用的物理网卡接口")
	}

	if len(ifaces) == 1 {
		conn, err := dialOnInterface(ctx, network, dialAddr, ifaces[0], timeout)
		if err != nil {
			ClearPreferredIfaceCache()
			return nil, "", fmt.Errorf("物理网卡直连失败 (%s): %w", ifaces[0].Name, err)
		}
		setCachedPreferredIface(ifaces[0].Name)
		return conn, ifaces[0].Name, nil
	}

	raceCtx, cancelRace := context.WithTimeout(ctx, timeout)
	defer cancelRace()

	type dialRes struct {
		conn  net.Conn
		iface string
		err   error
	}
	ch := make(chan dialRes, len(ifaces))

	for i, iface := range ifaces {
		i, iface := i, iface
		go func() {
			// Give the top-ranked (cached / default-route) interface a brief 120ms head start.
			if i > 0 {
				select {
				case <-raceCtx.Done():
					ch <- dialRes{iface: iface.Name, err: raceCtx.Err()}
					return
				case <-time.After(120 * time.Millisecond):
				}
			}
			conn, err := dialOnInterface(raceCtx, network, dialAddr, iface, timeout)
			ch <- dialRes{conn: conn, iface: iface.Name, err: err}
		}()
	}

	var (
		winner  *dialRes
		lastErr error
	)
	for i := range ifaces {
		res := <-ch
		if res.err == nil && winner == nil {
			winner = &res
			cancelRace()
			setCachedPreferredIface(res.iface)
			// Close any late winners asynchronously so we return immediately.
			remaining := len(ifaces) - 1 - i
			if remaining > 0 {
				go func(n int) {
					for j := 0; j < n; j++ {
						late := <-ch
						if late.conn != nil {
							_ = late.conn.Close()
						}
					}
				}(remaining)
			}
			break
		}
		if res.conn != nil {
			_ = res.conn.Close()
		}
		if res.err != nil {
			lastErr = fmt.Errorf("%s: %w", res.iface, res.err)
		}
	}

	if winner != nil {
		return winner.conn, winner.iface, nil
	}
	ClearPreferredIfaceCache()
	return nil, "", fmt.Errorf("物理网卡直连失败: %w", lastErr)
}

// DialSmartContext prefers direct physical-interface dialing when a local TUN interface is active,
// falling back automatically to the OS default dialer (and vice versa).
func DialSmartContext(ctx context.Context, network, addr string, timeout time.Duration) (net.Conn, string, error) {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	host, _, _ := net.SplitHostPort(addr)
	if IsLoopbackHost(host) {
		d := &net.Dialer{Timeout: timeout}
		conn, err := d.DialContext(ctx, network, addr)
		return conn, "loopback", err
	}

	if HasActiveTUN() {
		if conn, ifaceName, err := DialDirectContext(ctx, network, addr, timeout); err == nil {
			return conn, ifaceName, nil
		}
	}

	d := &net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, network, addr)
	if err == nil {
		return conn, "default", nil
	}

	if !HasActiveTUN() {
		if dConn, ifaceName, dErr := DialDirectContext(ctx, network, addr, timeout); dErr == nil {
			return dConn, ifaceName, nil
		}
	}
	return nil, "", err
}

// LookupHostDirect resolves host while bypassing TUN Fake-IP DNS hijacking (198.18.0.0/15).
// When TUN is active (or system DNS returns a Fake-IP), it queries public DNS resolvers directly via the physical NIC.
func LookupHostDirect(ctx context.Context, host string) ([]string, error) {
	if !HasActiveTUN() {
		addrs, err := net.DefaultResolver.LookupHost(ctx, host)
		if err == nil && len(addrs) > 0 && !allFakeIPs(addrs) {
			return addrs, nil
		}
	}

	// Query public DNS directly via physical NIC (bypassing TUN port-53 hijack).
	dnsServers := []string{"223.5.5.5:53", "119.29.29.29:53", "1.1.1.1:53"}
	dnsCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	type dnsRes struct {
		addrs []string
		err   error
	}
	ch := make(chan dnsRes, len(dnsServers))
	for _, srv := range dnsServers {
		srv := srv
		go func() {
			r := &net.Resolver{
				PreferGo: true,
				Dial: func(dCtx context.Context, network, address string) (net.Conn, error) {
					conn, _, err := DialDirectContext(dCtx, "udp4", srv, 3*time.Second)
					return conn, err
				},
			}
			addrs, err := r.LookupHost(dnsCtx, host)
			ch <- dnsRes{addrs: addrs, err: err}
		}()
	}

	var lastErr error
	for range dnsServers {
		res := <-ch
		if res.err == nil && len(res.addrs) > 0 && !allFakeIPs(res.addrs) {
			cancel()
			return res.addrs, nil
		}
		if res.err != nil {
			lastErr = res.err
		}
	}

	// Fallback to system resolver as last resort.
	addrs, err := net.DefaultResolver.LookupHost(ctx, host)
	if err == nil && len(addrs) > 0 {
		return addrs, nil
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, err
}

func allFakeIPs(addrs []string) bool {
	if len(addrs) == 0 {
		return false
	}
	for _, a := range addrs {
		ip := net.ParseIP(a)
		if ip == nil || !IsFakeIPRange(ip) {
			return false
		}
	}
	return true
}
