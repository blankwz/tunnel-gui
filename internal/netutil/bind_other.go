//go:build !darwin && !windows

package netutil

import "syscall"

func defaultRouteInterface() string {
	return ""
}

func bindSocketToInterface(_ string, _ syscall.RawConn, _ int, _ string) error {
	return nil
}
