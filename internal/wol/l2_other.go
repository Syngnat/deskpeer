//go:build !linux

package wol

import (
	"errors"
	"net"
)

var errL2Unsupported = errors.New("layer-2 raw ethernet WoL is unsupported on this platform")

func sendL2MagicPacket(_ net.Interface, _ net.HardwareAddr, _ []byte) error {
	return errL2Unsupported
}
