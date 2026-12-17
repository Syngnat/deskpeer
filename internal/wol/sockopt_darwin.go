//go:build darwin

package wol

import (
	"errors"
	"net"
	"syscall"

	"golang.org/x/sys/unix"
)

const supportsInterfaceSocketBind = true

func bindUDPSocketToInterface(iface net.Interface) func(network, address string, c syscall.RawConn) error {
	if iface.Index <= 0 {
		return nil
	}
	return func(_, _ string, c syscall.RawConn) error {
		var sockErr error
		if err := c.Control(func(fd uintptr) {
			sockErr = unix.SetsockoptInt(int(fd), unix.IPPROTO_IP, unix.IP_BOUND_IF, iface.Index)
		}); err != nil {
			return err
		}
		if errors.Is(sockErr, syscall.EPERM) || errors.Is(sockErr, syscall.EACCES) {
			return errInterfaceBindPermission
		}
		return sockErr
	}
}
