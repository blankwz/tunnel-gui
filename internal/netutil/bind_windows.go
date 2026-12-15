//go:build windows

package netutil

import (
	"encoding/binary"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

const (
	ipUnicastIf   = 31 // IP_UNICAST_IF on Windows
	ipv6UnicastIf = 31 // IPV6_UNICAST_IF on Windows
)

func defaultRouteInterface() string {
	return ""
}

func htonl(v uint32) uint32 {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], v)
	return binary.LittleEndian.Uint32(b[:])
}

func bindSocketToInterface(network string, c syscall.RawConn, ifaceIndex int, _ string) error {
	var sockErr error
	err := c.Control(func(fd uintptr) {
		if strings.HasSuffix(network, "6") {
			sockErr = windows.SetsockoptInt(windows.Handle(fd), windows.IPPROTO_IPV6, ipv6UnicastIf, ifaceIndex)
		} else {
			// On Windows, IP_UNICAST_IF expects the interface index in network byte order (big-endian).
			sockErr = windows.SetsockoptInt(windows.Handle(fd), windows.IPPROTO_IP, ipUnicastIf, int(htonl(uint32(ifaceIndex))))
		}
	})
	if err != nil {
		return err
	}
	return sockErr
}
