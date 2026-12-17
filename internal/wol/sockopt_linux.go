//go:build linux

package wol

import (
	"errors"
	"net"
	"syscall"
)

const supportsInterfaceSocketBind = true

func bindUDPSocketToInterface(iface net.Interface) func(network, address string, c syscall.RawConn) error {
	if iface.Name == "" {
		return nil
	}
	return func(_, _ string, c syscall.RawConn) error {
		var sockErr error
		if err := c.Control(func(fd uintptr) {
			sockErr = syscall.SetsockoptString(int(fd), syscall.SOL_SOCKET, syscall.SO_BINDTODEVICE, iface.Name)
		}); err != nil {
			return err
		}
		if errors.Is(sockErr, syscall.EPERM) || errors.Is(sockErr, syscall.EACCES) {
			return errInterfaceBindPermission
		}
		return sockErr
	}
}
