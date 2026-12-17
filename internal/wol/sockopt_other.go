//go:build !linux && !darwin

package wol

import (
	"net"
	"syscall"
)

const supportsInterfaceSocketBind = false

func bindUDPSocketToInterface(_ net.Interface) func(network, address string, c syscall.RawConn) error {
	return nil
}
