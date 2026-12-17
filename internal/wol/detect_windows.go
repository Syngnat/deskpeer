//go:build windows

package wol

import (
	"net"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	winIfTypeEthernetCSMACD   = 6
	winIfTypeSoftwareLoopback = 24
	winIfTypeIEEE80211        = 71
	winIfTypeTunnel           = 131
	winIfOperStatusUp         = 1
)

func collectLocalInterfaceCandidates() ([]interfaceCandidate, error) {
	cands, err := collectWindowsAdapterCandidates()
	if err == nil && len(cands) > 0 {
		return cands, nil
	}
	return collectStdlibInterfaceCandidates()
}

func collectWindowsAdapterCandidates() ([]interfaceCandidate, error) {
	size := uint32(16 * 1024)
	var buf []byte
	for attempt := 0; attempt < 4; attempt++ {
		buf = make([]byte, size)
		aa := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
		err := windows.GetAdaptersAddresses(windows.AF_UNSPEC, windows.GAA_FLAG_INCLUDE_PREFIX, 0, aa, &size)
		if err == nil {
			break
		}
		if err != windows.ERROR_BUFFER_OVERFLOW {
			return nil, err
		}
		if attempt == 3 {
			return nil, err
		}
	}

	var out []interfaceCandidate
	for aa := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0])); aa != nil; aa = aa.Next {
		if aa.IfType == winIfTypeSoftwareLoopback || aa.IfType == winIfTypeTunnel {
			continue
		}
		if aa.PhysicalAddressLength != 6 {
			continue
		}
		hw := make(net.HardwareAddr, 6)
		copy(hw, aa.PhysicalAddress[:6])

		var flags net.Flags
		if aa.OperStatus == winIfOperStatusUp {
			flags |= net.FlagUp | net.FlagBroadcast
		}
		var ipv4s []net.IP
		for ua := aa.FirstUnicastAddress; ua != nil; ua = ua.Next {
			if ip := ua.Address.IP(); ip != nil {
				if ip4 := ip.To4(); ip4 != nil {
					cp := make(net.IP, 4)
					copy(cp, ip4)
					ipv4s = append(ipv4s, cp)
				}
			}
		}

		name := windows.UTF16PtrToString(aa.FriendlyName)
		desc := windows.UTF16PtrToString(aa.Description)
		out = append(out, interfaceCandidate{
			Name:           name,
			Description:    desc,
			IfType:         aa.IfType,
			Flags:          flags,
			HardwareAddr:   hw,
			IPv4s:          ipv4s,
			AllowDownWired: aa.IfType == winIfTypeEthernetCSMACD,
		})
	}
	return out, nil
}
