//go:build darwin

package netutil

import (
	"context"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

func defaultRouteInterface() string {
	ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "route", "-n", "get", "default").Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "interface:") {
			return strings.TrimSpace(strings.TrimPrefix(line, "interface:"))
		}
	}
	return ""
}

func bindSocketToInterface(network string, c syscall.RawConn, ifaceIndex int, _ string) error {
	var sockErr error
	err := c.Control(func(fd uintptr) {
		if strings.HasSuffix(network, "6") {
			sockErr = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IPV6, syscall.IPV6_BOUND_IF, ifaceIndex)
		} else {
			sockErr = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_BOUND_IF, ifaceIndex)
		}
	})
	if err != nil {
		return err
	}
	return sockErr
}
