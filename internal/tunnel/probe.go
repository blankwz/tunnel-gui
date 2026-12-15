package tunnel

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// LocalTargetStatus describes the TCP reachability check of the local service port.
type LocalTargetStatus struct {
	Reachable bool   `json:"reachable"`
	Address   string `json:"address"`
	Message   string `json:"message"`
}

// ProbeLocalTarget tests TCP connectivity to host:port within timeout.
func ProbeLocalTarget(host string, port int, timeout time.Duration) error {
	host = strings.TrimSpace(host)
	if host == "" {
		host = "127.0.0.1"
	}
	if port < 1 || port > 65535 {
		return fmt.Errorf("本地端口号无效: %d", port)
	}
	if timeout <= 0 {
		timeout = 800 * time.Millisecond
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return fmt.Errorf("本机 %s 未监听或无法连接: %w", addr, err)
	}
	_ = conn.Close()
	return nil
}

// CheckLocalTarget returns a structured reachability summary for the UI.
func CheckLocalTarget(host string, port int) LocalTargetStatus {
	cleanHost := strings.TrimSpace(host)
	if cleanHost == "" {
		cleanHost = "127.0.0.1"
	}
	addr := net.JoinHostPort(cleanHost, strconv.Itoa(port))
	if err := ProbeLocalTarget(cleanHost, port, 600*time.Millisecond); err != nil {
		return LocalTargetStatus{
			Reachable: false,
			Address:   addr,
			Message:   fmt.Sprintf("本机 %s 未检测到监听服务", addr),
		}
	}
	return LocalTargetStatus{
		Reachable: true,
		Address:   addr,
		Message:   fmt.Sprintf("本机 %s 服务在线", addr),
	}
}
