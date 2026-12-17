package wol

import (
	"net"
	"sort"
	"strings"
)

const (
	maxDetectedMACs  = 8
	ifTypeEthernet   = 6
	ifTypeIEEE80211  = 71
	ifTypeTunnel     = 131
	ifTypeSWLoopback = 24
)

// DetectedMAC describes an auto-detected local network interface MAC candidate
// suitable for Wake-on-LAN selection.
type DetectedMAC struct {
	MAC       string `json:"mac"`
	Interface string `json:"interface,omitempty"`
	IPv4      string `json:"ipv4,omitempty"`
	Wired     bool   `json:"wired,omitempty"`
	Primary   bool   `json:"primary,omitempty"`
}

type interfaceCandidate struct {
	Name           string
	Description    string
	IfType         uint32
	Flags          net.Flags
	HardwareAddr   net.HardwareAddr
	IPv4s          []net.IP
	AllowDownWired bool
}

// IsDummyMAC reports whether mac is a known placeholder / non-routable hardware
// address (such as 00:00:00:00:00:00, 02:00:00:00:00:00, or FF:FF:FF:FF:FF:FF)
// that cannot wake a real network adapter.
func IsDummyMAC(mac string) bool {
	hw, err := net.ParseMAC(strings.TrimSpace(mac))
	if err != nil || len(hw) != 6 {
		return false
	}
	return isZeroMAC(hw) || isDummyPlaceholderMAC(hw) || hw[0]&0x01 != 0
}

// IsKnownVirtualMAC reports whether mac carries a well-known hypervisor,
// container, or virtual TAP adapter OUI that cannot wake a physical host.
func IsKnownVirtualMAC(mac string) bool {
	hw, err := net.ParseMAC(strings.TrimSpace(mac))
	if err != nil || len(hw) != 6 {
		return false
	}
	return isKnownVirtualOUI(hw)
}

func isDummyPlaceholderMAC(hw net.HardwareAddr) bool {
	if len(hw) != 6 {
		return false
	}
	return hw[0] == 0x02 && hw[1] == 0 && hw[2] == 0 && hw[3] == 0 && hw[4] == 0 && hw[5] == 0
}

func collectStdlibInterfaceCandidates() ([]interfaceCandidate, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	candidates := make([]interfaceCandidate, 0, len(ifaces))
	for _, iface := range ifaces {
		cand := interfaceCandidate{
			Name:         iface.Name,
			Flags:        iface.Flags,
			HardwareAddr: iface.HardwareAddr,
		}
		if addrs, err := iface.Addrs(); err == nil {
			for _, a := range addrs {
				ipNet, ok := a.(*net.IPNet)
				if !ok {
					continue
				}
				if ip4 := ipNet.IP.To4(); ip4 != nil {
					cand.IPv4s = append(cand.IPv4s, ip4)
				}
			}
		}
		candidates = append(candidates, cand)
	}
	return candidates, nil
}

// DetectMACAddresses inspects local network interfaces and returns ranked,
// deduplicated physical unicast NIC candidates in uppercase AA:BB:CC:DD:EE:FF
// format for automatic Wake-on-LAN registration and user selection.
func DetectMACAddresses() []DetectedMAC {
	candidates, err := collectLocalInterfaceCandidates()
	if err != nil || len(candidates) == 0 {
		return nil
	}
	return selectDetectedMACs(candidates, detectPreferredOutboundIPv4())
}

// DetectPrimaryMAC inspects local network interfaces and returns the best
// physical unicast Ethernet/NIC MAC address in uppercase AA:BB:CC:DD:EE:FF
// format, suitable for automatic Wake-on-LAN registration. Returns "" when no
// reliable physical interface can be identified.
func DetectPrimaryMAC() string {
	detected := DetectMACAddresses()
	if len(detected) == 0 {
		return ""
	}
	return detected[0].MAC
}

func detectPreferredOutboundIPv4() net.IP {
	// UDP dial does not transmit any network packet; it queries the OS routing table.
	conn, err := net.Dial("udp4", "1.1.1.1:80")
	if err != nil {
		return nil
	}
	defer conn.Close()
	udpAddr, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || udpAddr.IP == nil {
		return nil
	}
	ip4 := udpAddr.IP.To4()
	if ip4 == nil || ip4.IsLoopback() || isVPNFakeIP(ip4) || isLinkLocalIPv4(ip4) {
		return nil
	}
	return ip4
}

func selectPrimaryMAC(candidates []interfaceCandidate, preferredIP net.IP) string {
	detected := selectDetectedMACs(candidates, preferredIP)
	if len(detected) == 0 {
		return ""
	}
	return detected[0].MAC
}

func selectDetectedMACs(candidates []interfaceCandidate, preferredIP net.IP) []DetectedMAC {
	type scored struct {
		entry DetectedMAC
		score int
	}
	var ranked []scored
	for _, c := range candidates {
		if c.Flags&net.FlagLoopback != 0 || c.Flags&net.FlagPointToPoint != 0 {
			continue
		}
		if c.IfType == ifTypeSWLoopback || c.IfType == ifTypeTunnel {
			continue
		}
		hw := c.HardwareAddr
		if len(hw) != 6 || isZeroMAC(hw) || isDummyPlaceholderMAC(hw) || hw[0]&0x01 != 0 {
			continue
		}
		if isVirtualDetectInterface(c.Name) || isVirtualDetectDescription(c.Description) || isKnownVirtualOUI(hw) {
			continue
		}

		isUp := c.Flags&net.FlagUp != 0
		typeScore := candidateTypeScore(c)
		isPhysicalBurnedIn := hw[0]&0x02 == 0
		// Normally skip down interfaces, except unplugged physical wired Ethernet
		// adapters (reported via Windows IP Helper) so users can still select
		// their wired NIC in UI even while currently connected over Wi-Fi.
		if !isUp && !(c.AllowDownWired && typeScore > 0 && isPhysicalBurnedIn) {
			continue
		}

		score := 0
		if isPhysicalBurnedIn {
			// Globally unique OUI burned into physical hardware.
			score += 50
		} else {
			// Locally administered MAC (often virtual/randomized).
			score -= 40
		}

		hasActiveIPv4 := false
		matchesPreferred := false
		activeIP := ""
		if isUp {
			for _, ip := range c.IPv4s {
				ip4 := ip.To4()
				if ip4 == nil || ip4.IsLoopback() || isVPNFakeIP(ip4) || isLinkLocalIPv4(ip4) {
					continue
				}
				hasActiveIPv4 = true
				if activeIP == "" {
					activeIP = ip4.String()
				}
				if preferredIP != nil && ip4.Equal(preferredIP) {
					matchesPreferred = true
					activeIP = ip4.String()
				}
			}
		}
		if hasActiveIPv4 {
			score += 100
		}
		if matchesPreferred {
			score += 60
		}
		score += typeScore
		if !isUp {
			score -= 10
		}

		if !hasActiveIPv4 && !isPhysicalBurnedIn {
			continue
		}
		ranked = append(ranked, scored{
			entry: DetectedMAC{
				MAC:       strings.ToUpper(hw.String()),
				Interface: strings.TrimSpace(c.Name),
				IPv4:      activeIP,
				Wired:     typeScore > 0,
			},
			score: score,
		})
	}
	if len(ranked) == 0 {
		return nil
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score > ranked[j].score
		}
		return ranked[i].entry.Interface < ranked[j].entry.Interface
	})
	seen := make(map[string]struct{}, len(ranked))
	out := make([]DetectedMAC, 0, len(ranked))
	for _, r := range ranked {
		if _, dup := seen[r.entry.MAC]; dup {
			continue
		}
		seen[r.entry.MAC] = struct{}{}
		entry := r.entry
		entry.Primary = len(out) == 0
		out = append(out, entry)
		if len(out) >= maxDetectedMACs {
			break
		}
	}
	return out
}

func isZeroMAC(hw net.HardwareAddr) bool {
	for _, b := range hw {
		if b != 0 {
			return false
		}
	}
	return true
}

func isLinkLocalIPv4(ip4 net.IP) bool {
	return len(ip4) >= 2 && ip4[0] == 169 && ip4[1] == 254
}

func isDockerHashBridge(lower string) bool {
	if !strings.HasPrefix(lower, "br-") {
		return false
	}
	suffix := strings.TrimPrefix(lower, "br-")
	if len(suffix) != 12 {
		return false
	}
	for _, r := range suffix {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return false
		}
	}
	return true
}

func isVirtualDetectInterface(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" || isDockerHashBridge(lower) {
		return true
	}
	// Windows Microsoft Wi-Fi Direct Virtual Adapters are named
	// "Local Area Connection* 1" / "本地连接* 1" (with an asterisk).
	if strings.Contains(lower, "本地连接*") || strings.Contains(lower, "local area connection*") {
		return true
	}
	for _, token := range []string{
		"loopback", "环回", "utun", "tailscale", "zerotier", "docker", "veth",
		"virbr", "vmnet", "vboxnet", "vethernet", "hyper-v", "wsl",
		"clash", "mihomo", "sing-box", "singbox", "awdl", "llw", "anpi",
		"podman", "flannel", "kube", "teredo", "isatap", "hamachi",
		"radmin", "npcap", "bridge", "ap0", "ap1", "vmenet", "feth",
		"orbstack", "colima", "bluetooth", "蓝牙", "bnep",
		"wintun", "wireguard", "openvpn", "nordlynx", "surfshark", "mullvad",
		"netch", "tun2socks", "xray", "v2ray", "flclash", "verge", "nekoray",
		"hiddify", "nikki", "passwall", "daed", "easytier", "amnezia",
		"nebula", "gameviewer", "mumu", "oray", "sunlogin", "todesk", "parsec",
		"virtualbox", "vmware", "km-test", "ndiswan", "pppoe", "wi-fi direct",
	} {
		if strings.Contains(lower, token) {
			return true
		}
	}
	if lower == "lo" || lower == "lo0" {
		return true
	}
	for _, prefix := range []string{"tun", "tap", "wg", "zt", "cni", "meta", "p2p", "gif", "stf", "ipsec", "vnt", "n2n"} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func isVirtualDetectDescription(desc string) bool {
	lower := strings.ToLower(strings.TrimSpace(desc))
	if lower == "" {
		return false
	}
	for _, token := range []string{
		"virtual", "hyper-v", "vmware", "virtualbox", "tap-windows", "wintun",
		"wireguard", "openvpn", "wi-fi direct", "hosted network", "bluetooth",
		"wan miniport", "teredo", "isatap", "loopback", "npcap", "km-test",
		"gameviewer", "mumu", "oray", "sunlogin", "todesk", "parsec",
		"zerotier", "tailscale", "clash", "mihomo", "sing-box", "radmin",
		"hamachi", "kernel debug", "microsoft wi-fi direct", "vpn", "tunnel",
		"pseudo-interface", "6to4", "ndis",
	} {
		if strings.Contains(lower, token) {
			return true
		}
	}
	return false
}

func isKnownVirtualOUI(hw net.HardwareAddr) bool {
	if len(hw) != 6 {
		return false
	}
	switch {
	case hw[0] == 0x00 && hw[1] == 0x50 && hw[2] == 0x56: // VMware
		return true
	case hw[0] == 0x00 && hw[1] == 0x0C && hw[2] == 0x29: // VMware
		return true
	case hw[0] == 0x00 && hw[1] == 0x05 && hw[2] == 0x69: // VMware
		return true
	case hw[0] == 0x00 && hw[1] == 0x15 && hw[2] == 0x5D: // Hyper-V / WSL
		return true
	case hw[0] == 0x08 && hw[1] == 0x00 && hw[2] == 0x27: // VirtualBox
		return true
	case hw[0] == 0x0A && hw[1] == 0x00 && hw[2] == 0x27: // VirtualBox Host-Only
		return true
	case hw[0] == 0x52 && hw[1] == 0x54 && hw[2] == 0x00: // QEMU / KVM
		return true
	case hw[0] == 0x02 && hw[1] == 0x42 && hw[2] == 0xAC: // Docker
		return true
	case hw[0] == 0x00 && hw[1] == 0x1C && hw[2] == 0x42: // Parallels
		return true
	case hw[0] == 0x00 && hw[1] == 0x03 && hw[2] == 0xFF: // Microsoft Virtual PC
		return true
	case hw[0] == 0x00 && hw[1] == 0xFF: // TAP-Windows / OpenVPN virtual NIC
		return true
	default:
		return false
	}
}

func candidateTypeScore(c interfaceCandidate) int {
	switch c.IfType {
	case ifTypeIEEE80211:
		return -25
	case ifTypeEthernet:
		// Guard against wireless descriptions misreported as Ethernet.
		if isWirelessHint(c.Name) || isWirelessHint(c.Description) {
			return -25
		}
		return 40
	}
	return interfaceTypeScore(c.Name)
}

func isWirelessHint(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "" {
		return false
	}
	for _, wifi := range []string{"wi-fi", "wifi", "wlan", "wlp", "wlx", "wireless", "无线", "802.11"} {
		if strings.HasPrefix(lower, wifi) || strings.Contains(lower, wifi) {
			return true
		}
	}
	return false
}

func interfaceTypeScore(name string) int {
	lower := strings.ToLower(strings.TrimSpace(name))
	if isWirelessHint(lower) {
		return -25
	}
	for _, wired := range []string{"eth", "enp", "eno", "ens", "ethernet", "以太网", "本地连接", "local area connection"} {
		if strings.HasPrefix(lower, wired) || strings.Contains(lower, wired) {
			return 40
		}
	}
	return 0
}
