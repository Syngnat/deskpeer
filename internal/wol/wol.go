package wol

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	defaultWakeBurstCount    = 3
	defaultWakeBurstInterval = 30 * time.Millisecond
)

var (
	errInterfaceBindPermission = errors.New("interface socket binding requires elevated privilege")
	wolSleepFn                 = time.Sleep
)

// WakeOptions configures a Wake-on-LAN dispatch.
type WakeOptions struct {
	MACAddress    string
	BroadcastAddr string
	Interface     string
}

// WakeResult summarizes how a Wake-on-LAN packet was dispatched.
type WakeResult struct {
	MACAddress string   `json:"mac_address"`
	Method     string   `json:"method"` // "l2+udp", "udp", or "l2"
	SentUDP    int      `json:"sent_udp"`
	SentL2     int      `json:"sent_l2"`
	Interfaces []string `json:"interfaces,omitempty"`
	Targets    []string `json:"targets,omitempty"`
	Warnings   []string `json:"warnings,omitempty"`
}

// NormalizeMAC validates a 6-byte Ethernet MAC address and returns canonical
// uppercase colon-separated form (AA:BB:CC:DD:EE:FF).
func NormalizeMAC(macAddr string) (string, error) {
	cleaned := strings.TrimSpace(macAddr)
	if cleaned == "" {
		return "", errors.New("MAC address is required")
	}
	hw, err := net.ParseMAC(cleaned)
	if err != nil {
		return "", fmt.Errorf("invalid MAC address %q: %w", macAddr, err)
	}
	if len(hw) != 6 {
		return "", fmt.Errorf("unsupported MAC length %d for Wake-on-LAN", len(hw))
	}
	return strings.ToUpper(hw.String()), nil
}

// BuildMagicPacket constructs a standard 102-byte Wake-on-LAN magic packet.
func BuildMagicPacket(macAddr string) ([]byte, error) {
	cleaned := strings.TrimSpace(macAddr)
	if cleaned == "" {
		return nil, errors.New("MAC address is required")
	}
	hw, err := net.ParseMAC(cleaned)
	if err != nil {
		return nil, fmt.Errorf("invalid MAC address %q: %w", macAddr, err)
	}
	if len(hw) != 6 {
		return nil, fmt.Errorf("unsupported MAC length %d for Wake-on-LAN", len(hw))
	}
	pkt := make([]byte, 102)
	for i := 0; i < 6; i++ {
		pkt[i] = 0xFF
	}
	for i := 0; i < 16; i++ {
		copy(pkt[6+i*6:], hw)
	}
	return pkt, nil
}

// BuildEthernetMagicFrame wraps a 102-byte Wake-on-LAN magic packet in a
// 116-byte Layer-2 Ethernet frame (dst ff:ff:ff:ff:ff:ff, EtherType 0x0842).
func BuildEthernetMagicFrame(srcMAC net.HardwareAddr, magicPacket []byte) ([]byte, error) {
	return BuildEthernetMagicFrameTo(net.HardwareAddr{0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF}, srcMAC, magicPacket)
}

// BuildEthernetMagicFrameTo wraps a 102-byte Wake-on-LAN magic packet in a
// 116-byte Layer-2 Ethernet frame addressed to dstMAC with EtherType 0x0842.
func BuildEthernetMagicFrameTo(dstMAC, srcMAC net.HardwareAddr, magicPacket []byte) ([]byte, error) {
	if len(dstMAC) != 6 {
		return nil, fmt.Errorf("invalid destination MAC length %d", len(dstMAC))
	}
	if len(srcMAC) != 6 {
		return nil, fmt.Errorf("invalid source MAC length %d", len(srcMAC))
	}
	if len(magicPacket) != 102 {
		return nil, fmt.Errorf("invalid magic packet length %d", len(magicPacket))
	}
	frame := make([]byte, 14+len(magicPacket))
	copy(frame[0:6], dstMAC)
	copy(frame[6:12], srcMAC)
	frame[12] = 0x08
	frame[13] = 0x42
	copy(frame[14:], magicPacket)
	return frame, nil
}

// Wake broadcasts a Wake-on-LAN magic packet. When broadcastAddr is empty, it
// sends directed IPv4 subnet broadcasts (UDP ports 9 & 7), interface-bound
// limited broadcasts (255.255.255.255:9/7 when supported) on active LAN
// interfaces (avoiding VPN/TUN/WAN interfaces), plus best-effort Layer-2
// EtherType 0x0842 frames (broadcast + target unicast) on Linux, spaced across
// multiple rounds.
func Wake(macAddr, broadcastAddr string) error {
	_, err := WakeWithOptions(WakeOptions{
		MACAddress:    macAddr,
		BroadcastAddr: broadcastAddr,
	})
	return err
}

// ValidateBroadcastAddr validates an explicit Wake-on-LAN target address.
// Only IPv4 literals (no hostnames/DNS) on standard WoL ports (7 or 9) targeting
// 255.255.255.255 or RFC1918/CGNAT private LAN addresses are accepted.
func ValidateBroadcastAddr(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if len(trimmed) > 64 {
		return "", errors.New("broadcast_addr exceeds maximum length")
	}
	host := trimmed
	port := 9
	if strings.Contains(trimmed, ":") {
		h, p, err := net.SplitHostPort(trimmed)
		if err != nil {
			return "", errors.New("invalid broadcast_addr format")
		}
		parsedPort, err := strconv.Atoi(p)
		if err != nil || (parsedPort != 7 && parsedPort != 9) {
			return "", errors.New("broadcast_addr port must be 7 or 9")
		}
		host = h
		port = parsedPort
	}
	addr, err := netip.ParseAddr(host)
	if err != nil || !addr.Is4() {
		return "", errors.New("broadcast_addr must be an IPv4 address")
	}
	b := addr.As4()
	isLimitedBroadcast := b == [4]byte{255, 255, 255, 255}
	if !isLimitedBroadcast {
		if addr.IsLoopback() || addr.IsUnspecified() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() {
			return "", errors.New("broadcast_addr must be a private LAN broadcast address")
		}
		if isVPNFakeIP(net.IP(b[:])) {
			return "", errors.New("broadcast_addr cannot target VPN fake-IP ranges")
		}
		if !isPrivateLANIPv4(b) {
			return "", errors.New("broadcast_addr must be 255.255.255.255 or a private LAN IPv4 address")
		}
	}
	return fmt.Sprintf("%s:%d", addr.String(), port), nil
}

func isPrivateLANIPv4(b [4]byte) bool {
	switch {
	case b[0] == 10:
		return true
	case b[0] == 172 && b[1] >= 16 && b[1] <= 31:
		return true
	case b[0] == 192 && b[1] == 168:
		return true
	case b[0] == 100 && b[1] >= 64 && b[1] <= 127:
		return true
	default:
		return false
	}
}

type wakeDispatcher struct {
	sendUDP       func(iface *net.Interface, localIP net.IP, remoteAddr string, pkt []byte, requireBind bool) (bound bool, err error)
	sendL2        func(iface net.Interface, targetMAC net.HardwareAddr, pkt []byte) error
	sleep         func(time.Duration)
	canBindSocket bool
}

func defaultWakeDispatcher() wakeDispatcher {
	return wakeDispatcher{
		sendUDP:       sendWoLPacketOnInterface,
		sendL2:        sendL2MagicPacket,
		sleep:         wolSleepFn,
		canBindSocket: supportsInterfaceSocketBind,
	}
}

// WakeWithOptions dispatches Wake-on-LAN packets using the provided options and
// reports which transport(s) succeeded.
func WakeWithOptions(opts WakeOptions) (WakeResult, error) {
	return wakeWithOptionsAndDispatcher(opts, defaultWakeDispatcher())
}

func wakeWithOptionsAndDispatcher(opts WakeOptions, disp wakeDispatcher) (WakeResult, error) {
	if disp.sendUDP == nil {
		disp.sendUDP = sendWoLPacketOnInterface
	}
	if disp.sendL2 == nil {
		disp.sendL2 = sendL2MagicPacket
	}
	if disp.sleep == nil {
		disp.sleep = wolSleepFn
	}

	normMAC, err := NormalizeMAC(opts.MACAddress)
	if err != nil {
		return WakeResult{}, err
	}
	targetHW, err := net.ParseMAC(normMAC)
	if err != nil || len(targetHW) != 6 {
		return WakeResult{}, fmt.Errorf("invalid MAC address %q", opts.MACAddress)
	}
	pkt, err := BuildMagicPacket(normMAC)
	if err != nil {
		return WakeResult{}, err
	}
	res := WakeResult{MACAddress: normMAC}

	ifaceName := strings.TrimSpace(opts.Interface)
	addr, err := ValidateBroadcastAddr(opts.BroadcastAddr)
	if err != nil {
		return res, err
	}

	var errs []error
	warnSet := map[string]struct{}{}
	addWarning := func(msg string) {
		msg = strings.TrimSpace(msg)
		if msg == "" {
			return
		}
		if _, exists := warnSet[msg]; exists {
			return
		}
		warnSet[msg] = struct{}{}
		res.Warnings = append(res.Warnings, msg)
	}
	addIface := func(name string) {
		if name != "" && !slices.Contains(res.Interfaces, name) {
			res.Interfaces = append(res.Interfaces, name)
		}
	}
	addTarget := func(label string) {
		if label != "" && !slices.Contains(res.Targets, label) {
			res.Targets = append(res.Targets, label)
		}
	}

	if addr != "" {
		var localIP net.IP
		var boundIface *net.Interface
		if ifaceName != "" {
			ifaces, ierr := wakeTargetInterfaces(ifaceName)
			if ierr != nil {
				return res, ierr
			}
			ifaceCopy := ifaces[0]
			boundIface = &ifaceCopy
			host, _, _ := net.SplitHostPort(addr)
			targets := directedBroadcastTargetsForInterface(ifaceCopy, map[string]struct{}{})
			matched := false
			for _, t := range targets {
				thost, _, _ := net.SplitHostPort(t.broadcast)
				if host == "255.255.255.255" || host == thost {
					localIP = t.localIP
					matched = true
					break
				}
			}
			if !matched && host == "255.255.255.255" && disp.canBindSocket {
				matched = true
			}
			if !matched {
				return res, fmt.Errorf("broadcast_addr %s is not on interface %q", addr, ifaceName)
			}
		}
		udpOK := false
		l2OK := false
		for round := 0; round < defaultWakeBurstCount; round++ {
			if round > 0 && disp.sleep != nil {
				disp.sleep(defaultWakeBurstInterval)
			}
			if _, sendErr := disp.sendUDP(boundIface, localIP, addr, pkt, false); sendErr != nil {
				errs = append(errs, sendErr)
				addWarning(sendErr.Error())
			} else {
				udpOK = true
			}
			if boundIface != nil && len(boundIface.HardwareAddr) == 6 {
				if l2Err := disp.sendL2(*boundIface, targetHW, pkt); l2Err == nil {
					l2OK = true
				} else if !errors.Is(l2Err, errL2Unsupported) {
					errs = append(errs, l2Err)
					addWarning(l2Err.Error())
				}
			}
		}
		if udpOK {
			res.SentUDP = 1
			if boundIface != nil {
				addIface(boundIface.Name)
				addTarget(boundIface.Name + "/" + addr)
			} else {
				addTarget(addr)
			}
		}
		if l2OK && boundIface != nil {
			res.SentL2 = 1
			addIface(boundIface.Name)
			addTarget(boundIface.Name + "/l2:0x0842")
		}
		return finalizeWakeResult(res, errs)
	}

	ifaces, err := wakeTargetInterfaces(ifaceName)
	if err != nil {
		return res, err
	}

	type ifacePlan struct {
		iface   net.Interface
		targets []broadcastTarget
	}
	seenUDP := map[string]struct{}{}
	plans := make([]ifacePlan, 0, len(ifaces))
	for _, iface := range ifaces {
		plans = append(plans, ifacePlan{
			iface:   iface,
			targets: directedBroadcastTargetsForInterface(iface, seenUDP),
		})
	}

	udpSuccessTargets := map[string]struct{}{}
	l2SuccessIfaces := map[string]struct{}{}
	// Track interfaces where socket-to-interface binding failed with permission
	// denied so we never retry unbound 255.255.255.255 broadcasts onto WAN/TUN.
	limitedDisallowed := make(map[string]bool, len(plans))

	for round := 0; round < defaultWakeBurstCount; round++ {
		if round > 0 && disp.sleep != nil {
			disp.sleep(defaultWakeBurstInterval)
		}
		for _, plan := range plans {
			iface := plan.iface
			ifaceCopy := iface
			for _, t := range plan.targets {
				_, sendErr := disp.sendUDP(&ifaceCopy, t.localIP, t.broadcast, pkt, false)
				if sendErr != nil {
					errs = append(errs, sendErr)
					addWarning(sendErr.Error())
					continue
				}
				key := iface.Name + "/" + t.broadcast
				udpSuccessTargets[key] = struct{}{}
				addIface(iface.Name)
				addTarget(key)
			}

			// When socket-to-interface binding is available (Linux root / OpenWrt SO_BINDTODEVICE
			// or macOS IP_BOUND_IF), also send limited broadcast 255.255.255.255:9 and :7 pinned
			// strictly to this LAN interface. This covers NICs/switches that drop directed subnet
			// broadcasts and pure-L2/unnumbered explicit bridges without leaking to WAN/TUN.
			wantLimited := disp.canBindSocket && (len(plan.targets) > 0 || ifaceName != "")
			if wantLimited && !limitedDisallowed[iface.Name] {
				var srcIP net.IP
				if len(plan.targets) > 0 {
					srcIP = plan.targets[0].localIP
				}
				for _, limitedAddr := range []string{"255.255.255.255:9", "255.255.255.255:7"} {
					bound, sendErr := disp.sendUDP(&ifaceCopy, srcIP, limitedAddr, pkt, true)
					if sendErr != nil {
						if errors.Is(sendErr, errInterfaceBindPermission) {
							limitedDisallowed[iface.Name] = true
						} else {
							errs = append(errs, sendErr)
							// Only surface warning if this interface has no other UDP success.
							if len(plan.targets) == 0 {
								addWarning(sendErr.Error())
							}
						}
						break
					}
					if bound {
						key := iface.Name + "/" + limitedAddr
						udpSuccessTargets[key] = struct{}{}
						addIface(iface.Name)
						addTarget(key)
					}
				}
			}

			if len(iface.HardwareAddr) == 6 {
				if l2Err := disp.sendL2(iface, targetHW, pkt); l2Err == nil {
					l2SuccessIfaces[iface.Name] = struct{}{}
					addIface(iface.Name)
					addTarget(iface.Name + "/l2:0x0842")
				} else if !errors.Is(l2Err, errL2Unsupported) {
					errs = append(errs, l2Err)
					addWarning(l2Err.Error())
				}
			}
		}
	}

	res.SentUDP = len(udpSuccessTargets)
	res.SentL2 = len(l2SuccessIfaces)

	if res.SentUDP == 0 && ifaceName == "" {
		fallbackOK := map[string]struct{}{}
		for round := 0; round < defaultWakeBurstCount; round++ {
			if round > 0 && disp.sleep != nil {
				disp.sleep(defaultWakeBurstInterval)
			}
			for _, limitedAddr := range []string{"255.255.255.255:9", "255.255.255.255:7"} {
				if _, sendErr := disp.sendUDP(nil, nil, limitedAddr, pkt, false); sendErr != nil {
					errs = append(errs, sendErr)
					addWarning(sendErr.Error())
				} else {
					fallbackOK[limitedAddr] = struct{}{}
					addTarget(limitedAddr)
				}
			}
		}
		res.SentUDP = len(fallbackOK)
	}

	return finalizeWakeResult(res, errs)
}

func finalizeWakeResult(res WakeResult, errs []error) (WakeResult, error) {
	switch {
	case res.SentL2 > 0 && res.SentUDP > 0:
		res.Method = "l2+udp"
		return res, nil
	case res.SentUDP > 0:
		res.Method = "udp"
		return res, nil
	case res.SentL2 > 0:
		res.Method = "l2"
		return res, nil
	default:
		if len(errs) == 0 {
			return res, errors.New("no active broadcast-capable network interface found")
		}
		return res, errors.Join(errs...)
	}
}

type broadcastTarget struct {
	localIP   net.IP
	broadcast string
}

func wakeTargetInterfaces(ifaceName string) ([]net.Interface, error) {
	if ifaceName != "" {
		iface, err := net.InterfaceByName(ifaceName)
		if err != nil {
			return nil, fmt.Errorf("interface %q: %w", ifaceName, err)
		}
		if iface.Flags&net.FlagUp == 0 {
			return nil, fmt.Errorf("interface %q is down", ifaceName)
		}
		return []net.Interface{*iface}, nil
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, nil
	}
	out := make([]net.Interface, 0, len(ifaces))
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 || iface.Flags&net.FlagBroadcast == 0 {
			continue
		}
		if isExcludedWakeInterface(iface.Name) {
			continue
		}
		out = append(out, iface)
	}
	return out, nil
}

func isWANInterfaceName(lower string) bool {
	if lower == "wan" || lower == "wan6" {
		return true
	}
	if strings.HasPrefix(lower, "ppp") || strings.HasPrefix(lower, "wan-") || strings.HasPrefix(lower, "wan_") ||
		strings.HasSuffix(lower, "-wan") || strings.HasSuffix(lower, "_wan") {
		return true
	}
	if strings.HasPrefix(lower, "wan") && len(lower) > 3 {
		rest := lower[3:]
		allDigits := true
		for _, r := range rest {
			if r < '0' || r > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			return true
		}
	}
	return false
}

func isExcludedWakeInterface(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return true
	}
	if isDockerHashBridge(lower) || isWANInterfaceName(lower) {
		return true
	}
	if lower == "lo" || lower == "lo0" {
		return true
	}
	for _, prefix := range []string{
		"utun", "tun", "tap", "wg", "tailscale", "zt",
		"docker", "veth", "virbr", "podman", "cni", "flannel", "kube",
		"awdl", "llw", "anpi", "clash", "openclash", "mihomo", "sing", "meta",
		"nikki", "passwall", "daed", "v2ray", "xray", "amnezia",
		"nebula", "easytier", "vnt", "n2n", "flclash", "nekoray",
		"hiddify", "wintun", "wireguard", "openvpn",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func directedBroadcastTargetsForInterface(iface net.Interface, seen map[string]struct{}) []broadcastTarget {
	addrs, err := iface.Addrs()
	if err != nil {
		return nil
	}
	var out []broadcastTarget
	for _, a := range addrs {
		ipNet, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip4 := ipNet.IP.To4()
		if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() || ip4.IsLinkLocalMulticast() || len(ipNet.Mask) != 4 {
			continue
		}
		ones, bits := ipNet.Mask.Size()
		if bits != 32 || ones >= 31 {
			continue
		}
		// Skip CGNAT benchmark / VPN fake-IP pools (e.g. 198.18.0.0/15).
		if isVPNFakeIP(ip4) {
			continue
		}
		bcast := make(net.IP, 4)
		for i := 0; i < 4; i++ {
			bcast[i] = ip4[i] | ^ipNet.Mask[i]
		}
		for _, port := range []string{"9", "7"} {
			target := bcast.String() + ":" + port
			key := iface.Name + "|" + ip4.String() + "->" + target
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, broadcastTarget{
				localIP:   ip4,
				broadcast: target,
			})
		}
	}
	return out
}

func isVPNFakeIP(ip4 net.IP) bool {
	return len(ip4) >= 2 && ip4[0] == 198 && (ip4[1] == 18 || ip4[1] == 19)
}

func sendWoLPacketOnInterface(iface *net.Interface, localIP net.IP, remoteAddr string, pkt []byte, requireBind bool) (bool, error) {
	ap, err := netip.ParseAddrPort(remoteAddr)
	if err != nil || !ap.Addr().Is4() {
		return false, fmt.Errorf("invalid IPv4 broadcast address %s", remoteAddr)
	}
	var laddr *net.UDPAddr
	if localIP != nil {
		laddr = &net.UDPAddr{IP: localIP}
	}

	if iface != nil {
		if ctrl := bindUDPSocketToInterface(*iface); ctrl != nil {
			dialer := net.Dialer{
				LocalAddr: laddr,
				Control:   ctrl,
			}
			conn, dialErr := dialer.Dial("udp4", ap.String())
			if dialErr == nil {
				defer conn.Close()
				if _, werr := conn.Write(pkt); werr != nil {
					return true, fmt.Errorf("send WoL packet (%s on %s): %w", remoteAddr, iface.Name, werr)
				}
				return true, nil
			}
			if !errors.Is(dialErr, errInterfaceBindPermission) {
				if requireBind {
					return false, fmt.Errorf("dial bound WoL socket (%s on %s): %w", remoteAddr, iface.Name, dialErr)
				}
			} else if requireBind {
				return false, errInterfaceBindPermission
			}
		} else if requireBind {
			return false, errInterfaceBindPermission
		}
	} else if requireBind {
		return false, errInterfaceBindPermission
	}

	if err := sendWoLPacket(localIP, remoteAddr, pkt); err != nil {
		return false, err
	}
	return false, nil
}

func sendWoLPacket(localIP net.IP, remoteAddr string, pkt []byte) error {
	ap, err := netip.ParseAddrPort(remoteAddr)
	if err != nil || !ap.Addr().Is4() {
		return fmt.Errorf("invalid IPv4 broadcast address %s", remoteAddr)
	}
	udpAddr := net.UDPAddrFromAddrPort(ap)
	var laddr *net.UDPAddr
	if localIP != nil {
		laddr = &net.UDPAddr{IP: localIP}
	}
	conn, err := net.DialUDP("udp4", laddr, udpAddr)
	if err != nil {
		return fmt.Errorf("dial WoL socket (%s): %w", remoteAddr, err)
	}
	defer conn.Close()
	if _, err := conn.Write(pkt); err != nil {
		return fmt.Errorf("send WoL packet (%s): %w", remoteAddr, err)
	}
	return nil
}
