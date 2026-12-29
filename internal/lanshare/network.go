package lanshare

import (
	"net"
	"net/netip"
	"sort"
	"strings"
)

type LANAddress struct {
	IP            string `json:"ip"`
	InterfaceName string `json:"interface_name"`
	Virtual       bool   `json:"virtual,omitempty"`
}

func ListLANAddresses() []LANAddress {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var raw []LANAddress
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		virtual := isLikelyVirtualInterface(iface.Name)
		for _, a := range addrs {
			ip := extractIPv4(a)
			if !ip.IsValid() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() {
				continue
			}
			raw = append(raw, LANAddress{
				IP:            ip.String(),
				InterfaceName: iface.Name,
				Virtual:       virtual,
			})
		}
	}
	return RankLANAddresses(raw)
}

func RankLANAddresses(in []LANAddress) []LANAddress {
	seen := make(map[string]struct{}, len(in))
	out := make([]LANAddress, 0, len(in))
	for _, item := range in {
		ip, err := netip.ParseAddr(strings.TrimSpace(item.IP))
		if err != nil || !ip.Is4() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() {
			continue
		}
		norm := ip.String()
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		item.IP = norm
		out = append(out, item)
	}
	sort.SliceStable(out, func(i, j int) bool {
		si := lanAddressScore(out[i])
		sj := lanAddressScore(out[j])
		if si != sj {
			return si > sj
		}
		return out[i].IP < out[j].IP
	})
	return out
}

func lanAddressScore(a LANAddress) int {
	score := 0
	if !a.Virtual {
		score += 100
	}
	ip, err := netip.ParseAddr(a.IP)
	if err != nil || !ip.Is4() {
		return score
	}
	b := ip.As4()
	switch {
	case b[0] == 192 && b[1] == 168:
		score += 40
	case b[0] == 10:
		score += 30
	case b[0] == 172 && b[1] >= 16 && b[1] <= 31:
		score += 20
	case b[0] == 100 && b[1] >= 64 && b[1] <= 127:
		score -= 20 // CGNAT / Tailscale-like overlay
	}
	return score
}

func isLikelyVirtualInterface(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	for _, token := range []string{
		"vethernet", "wsl", "docker", "br-", "veth", "virbr", "vmnet",
		"vbox", "hyper-v", "tailscale", "wg", "zerotier", "utun", "tun", "tap", "npcap", "loopback",
	} {
		if strings.Contains(lower, token) {
			return true
		}
	}
	return false
}

func extractIPv4(addr net.Addr) netip.Addr {
	switch v := addr.(type) {
	case *net.IPNet:
		if ip4 := v.IP.To4(); ip4 != nil {
			a, _ := netip.AddrFromSlice(ip4)
			return a
		}
	case *net.IPAddr:
		if ip4 := v.IP.To4(); ip4 != nil {
			a, _ := netip.AddrFromSlice(ip4)
			return a
		}
	}
	return netip.Addr{}
}
