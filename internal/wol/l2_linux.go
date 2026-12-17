//go:build linux

package wol

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"syscall"
)

var errL2Unsupported = errors.New("layer-2 raw ethernet WoL is unsupported")

const etherTypeWoL uint16 = 0x0842

func htons(v uint16) uint16 {
	var b [2]byte
	binary.BigEndian.PutUint16(b[:], v)
	return binary.NativeEndian.Uint16(b[:])
}

func sendL2MagicPacket(iface net.Interface, targetMAC net.HardwareAddr, magicPacket []byte) error {
	broadcastMAC := net.HardwareAddr{0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF}
	bcastFrame, err := BuildEthernetMagicFrameTo(broadcastMAC, iface.HardwareAddr, magicPacket)
	if err != nil {
		return err
	}
	var unicastFrame []byte
	if len(targetMAC) == 6 {
		unicastFrame, _ = BuildEthernetMagicFrameTo(targetMAC, iface.HardwareAddr, magicPacket)
	}

	proto := htons(etherTypeWoL)
	fd, err := syscall.Socket(syscall.AF_PACKET, syscall.SOCK_RAW, int(proto))
	if err != nil {
		if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
			return errL2Unsupported
		}
		return fmt.Errorf("open AF_PACKET socket on %s: %w", iface.Name, err)
	}
	defer syscall.Close(fd)

	saBcast := &syscall.SockaddrLinklayer{
		Protocol: proto,
		Ifindex:  iface.Index,
		Halen:    6,
		Addr:     [8]byte{0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF},
	}
	if err := syscall.Sendto(fd, bcastFrame, 0, saBcast); err != nil {
		return fmt.Errorf("send L2 WoL on %s: %w", iface.Name, err)
	}
	// Also emit a unicast-addressed EtherType 0x0842 frame (matching OpenWrt
	// etherwake default behavior) for NICs/switches that prefer unicast L2 WoL.
	if len(unicastFrame) == len(bcastFrame) {
		var dstAddr [8]byte
		copy(dstAddr[:6], targetMAC)
		saUnicast := &syscall.SockaddrLinklayer{
			Protocol: proto,
			Ifindex:  iface.Index,
			Halen:    6,
			Addr:     dstAddr,
		}
		_ = syscall.Sendto(fd, unicastFrame, 0, saUnicast)
	}
	return nil
}
