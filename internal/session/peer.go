package session

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/interceptor"
	"github.com/pion/interceptor/pkg/nack"
	"github.com/pion/rtcp"
	"github.com/pion/transport/v5"
	"github.com/pion/transport/v5/stdnet"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/natmap"
	"syngnat.top/deskpeer/internal/protocol"
)

type Options struct {
	ForceRelay            bool
	P2POnly               bool
	Logger                *slog.Logger
	Net                   transport.Net
	NATMapper             *natmap.Mapper
	DisableNATPunch       bool
	DisableNATMap         bool
	PunchConfig           *PunchConfig
	ICEMaxBindingRequests uint16
	LocalNATType          string
	PeerNATType           string
	PeerNATPortStep       int
}

const (
	defaultICEMaxBindingRequests   uint16 = 120
	defaultICEDisconnectedTimeout         = 12 * time.Second
	defaultICEFailedTimeout               = 18 * time.Second
	defaultICEKeepaliveInterval           = 2 * time.Second
	videoNACKGeneratorInterval            = 6 * time.Millisecond
	videoNACKRetryCooldown                = 30 * time.Millisecond
	videoNACKMinCooldown                  = 25 * time.Millisecond
	videoNACKMaxCooldown                  = 150 * time.Millisecond
	videoNACKCooldownHeadroom             = 10 * time.Millisecond
	videoNACKMaxSentPerPacket             = 14
	videoNACKPersistenceWindow            = 1000 * time.Millisecond
	videoNACKGeneratorMaxPerPacket        = 168
)

type nackSentRecord struct {
	firstSent time.Time
	lastSent  time.Time
	count     int
}

func nackCooldownForRTT(rtt time.Duration) time.Duration {
	if rtt <= 0 {
		return videoNACKRetryCooldown
	}
	cd := rtt + videoNACKCooldownHeadroom
	if cd < videoNACKMinCooldown {
		return videoNACKMinCooldown
	}
	if cd > videoNACKMaxCooldown {
		return videoNACKMaxCooldown
	}
	return cd
}

type nackPacerFactory struct {
	pacer *nackPacerInterceptor
}

func (f nackPacerFactory) NewInterceptor(_ string) (interceptor.Interceptor, error) {
	return f.pacer, nil
}

// nackPacerInterceptor sits below Pion's nack.Generator so the very first NACK
// for a newly missing sequence number goes out immediately on the 6ms tick
// (sub-frame LAN P2P recovery) while duplicate retries adapt to measured RTT
// (clamp(rtt+10ms, 25ms, 150ms)) across a 1000ms persistence window.
type nackPacerInterceptor struct {
	interceptor.NoOp
	mu             sync.Mutex
	cooldown       time.Duration
	maxSent        int
	maxPersistence time.Duration
	rttNs          atomic.Int64
	sent           map[uint32]map[uint16]nackSentRecord
	srSent         map[uint32]time.Time
	lastPrune      time.Time
}

func newNACKPacerInterceptor() *nackPacerInterceptor {
	return &nackPacerInterceptor{
		cooldown:       videoNACKRetryCooldown,
		maxSent:        videoNACKMaxSentPerPacket,
		maxPersistence: videoNACKPersistenceWindow,
		sent:           make(map[uint32]map[uint16]nackSentRecord),
		srSent:         make(map[uint32]time.Time),
	}
}

func (p *nackPacerInterceptor) UpdateRTT(rtt time.Duration) {
	if p == nil || rtt <= 0 || rtt > 5*time.Second {
		return
	}
	p.rttNs.Store(int64(rtt))
}

func (p *nackPacerInterceptor) effectiveCooldown() time.Duration {
	if p == nil {
		return videoNACKRetryCooldown
	}
	if rtt := time.Duration(p.rttNs.Load()); rtt > 0 {
		return nackCooldownForRTT(rtt)
	}
	if p.cooldown > 0 {
		return p.cooldown
	}
	return videoNACKRetryCooldown
}

func (p *nackPacerInterceptor) recordOutgoingSR(pkts []rtcp.Packet, now time.Time) {
	for _, pkt := range pkts {
		sr, ok := pkt.(*rtcp.SenderReport)
		if !ok || sr.NTPTime == 0 {
			continue
		}
		lsr := uint32((sr.NTPTime >> 16) & 0xffffffff)
		p.mu.Lock()
		if p.srSent == nil {
			p.srSent = make(map[uint32]time.Time)
		}
		if len(p.srSent) >= 16 {
			for k, ts := range p.srSent {
				if now.Sub(ts) > 10*time.Second {
					delete(p.srSent, k)
				}
			}
		}
		p.srSent[lsr] = now
		p.mu.Unlock()
	}
}

func (p *nackPacerInterceptor) observeIncomingRTCP(pkts []rtcp.Packet, now time.Time) {
	for _, pkt := range pkts {
		var reports []rtcp.ReceptionReport
		switch r := pkt.(type) {
		case *rtcp.ReceiverReport:
			reports = r.Reports
		case *rtcp.SenderReport:
			reports = r.Reports
		default:
			continue
		}
		for _, rep := range reports {
			if rep.LastSenderReport == 0 {
				continue
			}
			p.mu.Lock()
			sentAt, ok := p.srSent[rep.LastSenderReport]
			p.mu.Unlock()
			if !ok {
				continue
			}
			dlsr := time.Duration(uint64(rep.Delay) * uint64(time.Second) / 65536)
			rtt := now.Sub(sentAt) - dlsr
			if rtt > 0 && rtt < 5*time.Second {
				p.UpdateRTT(rtt)
			}
		}
	}
}

func (p *nackPacerInterceptor) BindRTCPReader(reader interceptor.RTCPReader) interceptor.RTCPReader {
	return interceptor.RTCPReaderFunc(func(b []byte, attributes interceptor.Attributes) (int, interceptor.Attributes, error) {
		n, attrs, err := reader.Read(b, attributes)
		if err != nil || n == 0 {
			return n, attrs, err
		}
		if pkts, uerr := rtcp.Unmarshal(b[:n]); uerr == nil {
			p.observeIncomingRTCP(pkts, time.Now())
		}
		return n, attrs, nil
	})
}

func (p *nackPacerInterceptor) BindRTCPWriter(writer interceptor.RTCPWriter) interceptor.RTCPWriter {
	return interceptor.RTCPWriterFunc(func(pkts []rtcp.Packet, attributes interceptor.Attributes) (int, error) {
		now := time.Now()
		p.recordOutgoingSR(pkts, now)
		filtered := p.filterPackets(pkts, now)
		if len(filtered) == 0 {
			return 0, nil
		}
		return writer.Write(filtered, attributes)
	})
}

func (p *nackPacerInterceptor) filterPackets(pkts []rtcp.Packet, now time.Time) []rtcp.Packet {
	var out []rtcp.Packet
	changed := false
	for idx, pkt := range pkts {
		nackPkt, ok := pkt.(*rtcp.TransportLayerNack)
		if !ok {
			if changed {
				out = append(out, pkt)
			}
			continue
		}
		allowed := p.filterNACK(nackPkt.MediaSSRC, nackPkt.Nacks, now)
		if len(allowed) == 0 {
			if !changed {
				changed = true
				out = append(out, pkts[:idx]...)
			}
			continue
		}
		if !changed {
			changed = true
			out = append(out, pkts[:idx]...)
		}
		out = append(out, &rtcp.TransportLayerNack{
			SenderSSRC: nackPkt.SenderSSRC,
			MediaSSRC:  nackPkt.MediaSSRC,
			Nacks:      rtcp.NackPairsFromSequenceNumbers(allowed),
		})
	}
	if !changed {
		return pkts
	}
	return out
}

func (p *nackPacerInterceptor) filterNACK(ssrc uint32, pairs []rtcp.NackPair, now time.Time) []uint16 {
	cooldown := p.effectiveCooldown()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.lastPrune.IsZero() || now.Sub(p.lastPrune) >= time.Second {
		p.lastPrune = now
		for s, m := range p.sent {
			for seq, rec := range m {
				if now.Sub(rec.lastSent) >= 2*time.Second {
					delete(m, seq)
				}
			}
			if len(m) == 0 {
				delete(p.sent, s)
			}
		}
	}
	bySeq := p.sent[ssrc]
	if bySeq == nil {
		bySeq = make(map[uint16]nackSentRecord)
		p.sent[ssrc] = bySeq
	}
	var allowed []uint16
	for i := range pairs {
		pairs[i].Range(func(seq uint16) bool {
			rec, ok := bySeq[seq]
			if ok && now.Sub(rec.lastSent) >= 2*time.Second {
				ok = false
			}
			if !ok {
				bySeq[seq] = nackSentRecord{firstSent: now, lastSent: now, count: 1}
				allowed = append(allowed, seq)
				return true
			}
			if p.maxPersistence > 0 && now.Sub(rec.firstSent) > p.maxPersistence {
				return true
			}
			if (p.maxSent > 0 && rec.count >= p.maxSent) || now.Sub(rec.lastSent) < cooldown {
				return true
			}
			rec.lastSent = now
			rec.count++
			bySeq[seq] = rec
			allowed = append(allowed, seq)
			return true
		})
	}
	return allowed
}

type Peer struct {
	pc          *webrtc.PeerConnection
	p2pOnly     bool
	relayOnly   bool
	punchNet    *punchNet
	puncher     *hardNATPuncher
	wireLimiter *videoWireRateLimiter
	nackPacer   *nackPacerInterceptor

	cbMu                  sync.Mutex
	iceCandFn             func(*webrtc.ICECandidate)
	extraCandFn           func(webrtc.ICECandidateInit)
	extraCands            []webrtc.ICECandidateInit
	connStateFn           func(webrtc.PeerConnectionState)
	iceStateFn            func(webrtc.ICEConnectionState)
	telemetryMu           sync.Mutex
	prevInboundVideoBytes map[webrtc.SSRC]uint64
}

func New(creds client.ICECredentials) (*Peer, error) {
	return NewWithOptions(creds, Options{})
}

func NewWithOptions(creds client.ICECredentials, options Options) (*Peer, error) {
	iceServers := buildICEServers(creds, options)
	settingEngine := webrtc.SettingEngine{}
	settingEngine.SetSCTPMaxMessageSize(16 << 20)
	// SCTP's receive window is shared by every stream of the association and
	// defaults to 1 MiB in pion; any single message larger than that (the
	// clipboard allows 8 MiB) wedges rwnd at 0 forever: input and control
	// streams then go silent while RTP video keeps flowing, with no error and
	// no closed channel (2026-12-12 field report, L-131). Keep the window well
	// above the largest single message until the clipboard is chunked.
	settingEngine.SetSCTPMaxReceiveBufferSize(16 << 20)
	settingEngine.SetSCTPRTOMax(400 * time.Millisecond)
	settingEngine.SetRelayAcceptanceMinWait(relayAcceptanceMinWaitForOptions(options.ForceRelay))
	// Match the 8192-packet NACK window so up to 100 Mbps 1440p60 keyframes
	// (~10,500 pkt/s, giving ~780 ms recovery headroom) retransmitted on the
	// primary SSRC are not silently rejected by RFC 3711's default 64-packet
	// SRTP replay window.
	settingEngine.SetSRTPReplayProtectionWindow(8192)
	maxBindingReqs := defaultICEMaxBindingRequests
	if options.ICEMaxBindingRequests > 0 {
		maxBindingReqs = options.ICEMaxBindingRequests
	}
	settingEngine.SetICETimeouts(defaultICEDisconnectedTimeout, defaultICEFailedTimeout, defaultICEKeepaliveInterval)
	settingEngine.SetICEMaxBindingRequests(maxBindingReqs)
	settingEngine.SetInterfaceFilter(allowICEInterface)
	settingEngine.SetIPFilter(allowICEIP)
	// DeskPeer uses native Go/Android/iOS clients that advertise IP candidates rather than
	// browser mDNS (.local) candidates. Disabling Pion's mDNS listener avoids binding port
	// 5353 multicast sockets (even in ForceRelay mode), prevents LAN Bonjour wakeups and
	// macOS Local Network prompts, and eliminates upstream pion/mdns/v2 non-backoff readLoop
	// CPU spins if a host/firewall returns persistent socket errors.
	settingEngine.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)

	var pn *punchNet
	var puncher *hardNATPuncher
	var p *Peer
	if !options.ForceRelay {
		baseNet := options.Net
		if baseNet == nil {
			stdNet, err := stdnet.NewNet()
			if err == nil {
				baseNet = stdNet
			}
		}
		if baseNet != nil {
			if hasLocalGlobalIPv6(baseNet) {
				settingEngine.SetHostAcceptanceMinWait(250 * time.Millisecond)
				settingEngine.SetSrflxAcceptanceMinWait(450 * time.Millisecond)
				settingEngine.SetPrflxAcceptanceMinWait(650 * time.Millisecond)
			}
			var mapper *natmap.Mapper
			if !options.DisableNATMap && !natMapDisabledByEnv() {
				mapper = options.NATMapper
				if mapper == nil {
					mapper = natmap.Default()
				}
			}
			pn = newPunchNet(baseNet, mapper, options.ForceRelay, options.Logger, nil)
			settingEngine.SetNet(pn)
			if !options.DisableNATPunch && !natPunchDisabledByEnv() {
				cfg := defaultPunchConfig()
				if options.PunchConfig != nil {
					cfg = *options.PunchConfig
				}
				hint := NATHint{
					LocalType:    options.LocalNATType,
					PeerType:     options.PeerNATType,
					PeerPortStep: options.PeerNATPortStep,
				}
				puncher = newHardNATPuncher(pn, cfg, hint, options.Logger)
			}
		}
	} else {
		baseNet := options.Net
		if baseNet == nil {
			stdNet, err := stdnet.NewNet()
			if err == nil {
				baseNet = stdNet
			}
		}
		if baseNet != nil {
			settingEngine.SetNet(&bufferedUDPNet{Net: baseNet})
		}
	}

	mediaEngine, err := newVideoMediaEngine()
	if err != nil {
		return nil, err
	}
	wireLimiter := newVideoWireRateLimiter()
	nackPacer := newNACKPacerInterceptor()
	interceptorRegistry := &interceptor.Registry{}
	interceptorRegistry.Add(nackPacerFactory{pacer: nackPacer})
	// Registered BEFORE RegisterDefaultInterceptorsWithOptions so BindLocalStream
	// wraps the underlying SRTP writer below nack.ResponderInterceptor, ensuring
	// NACK retransmissions share the TURN wire-rate ceiling with primary packets.
	interceptorRegistry.Add(videoWirePacerFactory{limiter: wireLimiter})
	if err := webrtc.RegisterDefaultInterceptorsWithOptions(
		mediaEngine,
		interceptorRegistry,
		webrtc.WithNackGeneratorOptions(
			nack.GeneratorInterval(videoNACKGeneratorInterval),
			nack.GeneratorSize(8192),
			nack.GeneratorSkipLastN(2),
			nack.GeneratorMaxNacksPerPacket(videoNACKGeneratorMaxPerPacket),
		),
		webrtc.WithNackResponderOptions(
			nack.ResponderSize(8192),
		),
	); err != nil {
		return nil, fmt.Errorf("register interceptors: %w", err)
	}
	api := webrtc.NewAPI(
		webrtc.WithMediaEngine(mediaEngine),
		webrtc.WithSettingEngine(settingEngine),
		webrtc.WithInterceptorRegistry(interceptorRegistry),
	)
	configuration := webrtc.Configuration{
		ICEServers:   iceServers,
		BundlePolicy: webrtc.BundlePolicyMaxBundle,
	}
	if options.ForceRelay {
		configuration.ICETransportPolicy = webrtc.ICETransportPolicyRelay
	}
	pc, err := api.NewPeerConnection(configuration)
	if err != nil {
		if pn != nil {
			pn.closeMappings()
		}
		return nil, fmt.Errorf("create peer connection: %w", err)
	}
	p = &Peer{
		pc:          pc,
		p2pOnly:     options.P2POnly && !options.ForceRelay,
		relayOnly:   options.ForceRelay,
		punchNet:    pn,
		puncher:     puncher,
		wireLimiter: wireLimiter,
		nackPacer:   nackPacer,
	}
	if pn != nil {
		pn.setOnMapped(func(mapping *natmap.Mapping, internalIP net.IP) {
			if init, ok := buildMappedSRFLXCandidate(mapping, internalIP); ok {
				p.emitExtraICECandidate(init)
			}
		})
	}
	if puncher != nil {
		puncher.SetOnDiscover(func(ip net.IP, port int) {
			init, ok := buildDiscoveredSRFLXCandidate(ip, port)
			if !ok {
				return
			}
			if options.Logger != nil {
				options.Logger.Info("hard-nat punch discovered remote endpoint", "remote_ip", ip.String(), "remote_port", port)
			}
			_ = p.pc.AddICECandidate(init)
		})
	}
	p.installPeerHooks()
	return p, nil
}

func buildICEServers(creds client.ICECredentials, options Options) []webrtc.ICEServer {
	urls := filterICEURLs(creds.URLs, options)
	var stunURLs, turnURLs []string
	turnURLSet := make(map[string]struct{}, len(urls))
	for _, raw := range urls {
		value := strings.ToLower(strings.TrimSpace(raw))
		if strings.HasPrefix(value, "turn:") || strings.HasPrefix(value, "turns:") {
			turnURLs = append(turnURLs, raw)
			turnURLSet[raw] = struct{}{}
		} else if strings.HasPrefix(value, "stun:") || strings.HasPrefix(value, "stuns:") {
			stunURLs = append(stunURLs, raw)
		}
	}
	servers := make([]webrtc.ICEServer, 0, len(creds.TurnNodes)+2)
	if len(stunURLs) > 0 {
		servers = append(servers, webrtc.ICEServer{URLs: stunURLs})
	}
	if len(turnURLs) == 0 {
		return servers
	}

	hasPerNodeCreds := false
	for _, node := range creds.TurnNodes {
		if node.Username != "" || node.Credential != "" {
			hasPerNodeCreds = true
			break
		}
	}
	if !hasPerNodeCreds {
		server := webrtc.ICEServer{URLs: turnURLs}
		if creds.Username != "" {
			server.Username = creds.Username
			server.Credential = creds.Credential
		}
		servers = append(servers, server)
		return servers
	}

	covered := make(map[string]struct{}, len(turnURLs))
	for _, node := range creds.TurnNodes {
		nodeURLs := make([]string, 0, len(node.URLs))
		for _, raw := range node.URLs {
			if _, ok := turnURLSet[raw]; !ok {
				continue
			}
			if _, dup := covered[raw]; dup {
				continue
			}
			covered[raw] = struct{}{}
			nodeURLs = append(nodeURLs, raw)
		}
		if len(nodeURLs) == 0 {
			continue
		}
		u, c := node.Username, node.Credential
		if u == "" && c == "" {
			u, c = creds.Username, creds.Credential
		}
		server := webrtc.ICEServer{URLs: nodeURLs}
		if u != "" {
			server.Username = u
			server.Credential = c
		}
		servers = append(servers, server)
	}
	remaining := make([]string, 0, len(turnURLs))
	for _, raw := range turnURLs {
		if _, ok := covered[raw]; !ok {
			remaining = append(remaining, raw)
		}
	}
	if len(remaining) > 0 {
		server := webrtc.ICEServer{URLs: remaining}
		if creds.Username != "" {
			server.Username = creds.Username
			server.Credential = creds.Credential
		}
		servers = append(servers, server)
	}
	return servers
}

func filterICEURLs(urls []string, options Options) []string {
	if !options.ForceRelay && !options.P2POnly {
		return append([]string(nil), urls...)
	}
	out := make([]string, 0, len(urls))
	for _, raw := range urls {
		value := strings.ToLower(strings.TrimSpace(raw))
		isTURN := strings.HasPrefix(value, "turn:") || strings.HasPrefix(value, "turns:")
		isSTUN := strings.HasPrefix(value, "stun:") || strings.HasPrefix(value, "stuns:")
		if options.ForceRelay && isTURN {
			out = append(out, raw)
		}
		if options.P2POnly && isSTUN {
			out = append(out, raw)
		}
	}
	if options.P2POnly {
		hasUDPStun := false
		var stunsDerived string
		for _, raw := range out {
			trimmed := strings.TrimSpace(raw)
			lower := strings.ToLower(trimmed)
			if strings.HasPrefix(lower, "stun:") {
				hasUDPStun = true
				break
			}
			if strings.HasPrefix(lower, "stuns:") && stunsDerived == "" {
				if host := extractICEURLHost(trimmed[len("stuns:"):]); host != "" {
					stunsDerived = "stun:" + net.JoinHostPort(host, "3478")
				}
			}
		}
		if !hasUDPStun && stunsDerived != "" {
			out = append(out, stunsDerived)
		}
		if len(out) == 0 {
			if derived := stunURLFromTURN(urls); derived != "" {
				out = append(out, derived)
			}
		}
	}
	return out
}

func extractICEURLHost(rest string) string {
	hostPort, _, _ := strings.Cut(rest, "?")
	hostPort = strings.TrimSpace(hostPort)
	if hostPort == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(hostPort); err == nil {
		return strings.Trim(host, "[]")
	}
	host := strings.Trim(hostPort, "[]")
	if strings.Contains(host, ":") {
		return ""
	}
	return host
}

func stunURLFromTURN(urls []string) string {
	for _, raw := range urls {
		value := strings.TrimSpace(raw)
		lower := strings.ToLower(value)
		var rest string
		switch {
		case strings.HasPrefix(lower, "turns:"):
			rest = value[len("turns:"):]
		case strings.HasPrefix(lower, "turn:"):
			rest = value[len("turn:"):]
		default:
			continue
		}
		host := extractICEURLHost(rest)
		if host == "" {
			continue
		}
		if net.ParseIP(host) == nil {
			lowerHost := strings.ToLower(host)
			if !strings.HasPrefix(lowerHost, "stun.") {
				host = "stun." + strings.TrimPrefix(lowerHost, "turn.")
			}
		}
		return "stun:" + net.JoinHostPort(host, "3478")
	}
	return ""
}

var ignoredICEInterfacePrefixes = []string{
	"docker",
	"veth",
	"br-",
	"virbr",
	"podman",
	"cni",
	"flannel",
	"kube",
	"utun",
	"tun",
	"tap",
	"tailscale",
	"zt",
	"wg",
	"vmnet",
	"vboxnet",
	"clash",
	"mihomo",
	"sing-",
	"wsl",
	"vethernet",
	"hyper-v",
	"npcap",
	"awdl",
	"llw",
	"anpi",
	"bridge",
}

var ignoredICEInterfaceSubstrings = []string{
	"vmware",
	"virtualbox",
	"zerotier",
	"radmin",
	"openvpn",
	"wireguard",
	"wintun",
	"tap-windows",
	"nordlynx",
	"hamachi",
	"clash",
	"mihomo",
	"sing-box",
	"tailscale",
	"vethernet",
	"hyper-v",
}

func allowICEInterface(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return true
	}
	switch lower {
	case "meta", "clash", "mihomo", "tailscale", "singbox":
		return false
	}
	for _, prefix := range ignoredICEInterfacePrefixes {
		if strings.HasPrefix(lower, prefix) {
			return false
		}
	}
	for _, sub := range ignoredICEInterfaceSubstrings {
		if strings.Contains(lower, sub) {
			return false
		}
	}
	return true
}

func allowICEIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return false
	}
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 198 && (ip4[1] == 18 || ip4[1] == 19) {
			return false
		}
		return true
	}
	return ip.IsLoopback() || isGlobalUnicastIPv6(ip)
}

func envBoolTrue(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func natPunchDisabledByEnv() bool {
	return envBoolTrue("DESKPEER_DISABLE_NAT_PUNCH")
}

func natMapDisabledByEnv() bool {
	return envBoolTrue("DESKPEER_DISABLE_NAT_MAP")
}

func relayAcceptanceMinWaitForOptions(forceRelay bool) time.Duration {
	// In ForceRelay (ICETransportPolicyRelay) mode, local non-relay candidates
	// cannot be gathered; waiting 1s for P2P candidates to arrive only stalls
	// TURN connection startup by a full second.
	if forceRelay {
		return 0
	}
	return relayAcceptanceMinWait()
}

func relayAcceptanceMinWait() time.Duration {
	const defaultWait = time.Second
	raw := strings.TrimSpace(os.Getenv("DESKPEER_RELAY_ACCEPTANCE_MS"))
	if raw == "" {
		return defaultWait
	}
	milliseconds, err := strconv.Atoi(raw)
	if err != nil || milliseconds < 0 || milliseconds > 10_000 {
		return defaultWait
	}
	return time.Duration(milliseconds) * time.Millisecond
}

func (p *Peer) recordLocalICECandidateForPunch(c *webrtc.ICECandidate) {
	if p == nil || p.puncher == nil || c == nil || c.Typ != webrtc.ICECandidateTypeSrflx || c.RelatedPort == 0 {
		return
	}
	if addr, ok := parseCandidateAddr(c.Address); ok && addr.Is4() {
		p.puncher.RecordLocalSrflxWithIP(net.IP(addr.AsSlice()), int(c.RelatedPort))
	}
}

func (p *Peer) observeRemoteCandidateForPunch(cand string) {
	if p == nil || p.puncher == nil {
		return
	}
	if typ, proto, ip, port, ok := parseCandidateEndpoint(cand); ok && proto == "udp" {
		if typ == "srflx" && ip.To4() != nil {
			p.puncher.ObserveRemoteSrflx(ip, port)
		} else if (typ == "host" || typ == "srflx") && isGlobalUnicastIPv6(ip) {
			p.puncher.ObserveRemoteIPv6(ip, port)
		}
	}
}

func (p *Peer) installPeerHooks() {
	p.pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		p.recordLocalICECandidateForPunch(c)
		p.cbMu.Lock()
		fn := p.iceCandFn
		p.cbMu.Unlock()
		if fn != nil {
			fn(c)
		}
	})
	p.pc.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		if p.puncher != nil {
			switch state {
			case webrtc.PeerConnectionStateConnected, webrtc.PeerConnectionStateFailed, webrtc.PeerConnectionStateClosed:
				p.puncher.Cancel()
			}
		}
		if state == webrtc.PeerConnectionStateConnected {
			go p.refreshICERTT()
		}
		p.cbMu.Lock()
		fn := p.connStateFn
		p.cbMu.Unlock()
		if fn != nil {
			fn(state)
		}
	})
	p.pc.OnICEConnectionStateChange(func(state webrtc.ICEConnectionState) {
		if p.puncher != nil {
			switch state {
			case webrtc.ICEConnectionStateConnected, webrtc.ICEConnectionStateCompleted, webrtc.ICEConnectionStateFailed, webrtc.ICEConnectionStateClosed:
				p.puncher.Cancel()
			}
		}
		p.cbMu.Lock()
		fn := p.iceStateFn
		p.cbMu.Unlock()
		if fn != nil {
			fn(state)
		}
	})
}

func (p *Peer) emitExtraICECandidate(init webrtc.ICECandidateInit) {
	p.cbMu.Lock()
	fn := p.extraCandFn
	if fn == nil {
		p.extraCands = append(p.extraCands, init)
		p.cbMu.Unlock()
		return
	}
	p.cbMu.Unlock()
	fn(init)
}

func (p *Peer) OnICECandidate(fn func(*webrtc.ICECandidate)) {
	p.cbMu.Lock()
	p.iceCandFn = fn
	p.cbMu.Unlock()
}

// OnExtraICECandidate registers a callback for supplementary candidates (such as UPnP/NAT-PMP mapped srflx).
func (p *Peer) OnExtraICECandidate(fn func(webrtc.ICECandidateInit)) {
	p.cbMu.Lock()
	p.extraCandFn = fn
	pending := append([]webrtc.ICECandidateInit(nil), p.extraCands...)
	p.extraCands = nil
	p.cbMu.Unlock()
	if fn != nil {
		for _, cand := range pending {
			fn(cand)
		}
	}
}

func (p *Peer) OnConnectionStateChange(fn func(webrtc.PeerConnectionState)) {
	p.cbMu.Lock()
	p.connStateFn = fn
	p.cbMu.Unlock()
}

func (p *Peer) OnICEConnectionStateChange(fn func(webrtc.ICEConnectionState)) {
	p.cbMu.Lock()
	p.iceStateFn = fn
	p.cbMu.Unlock()
}

// SummarizeICECandidate extracts non-sensitive transport metadata (type, protocol,
// address:port) from an SDP ICE candidate attribute value for diagnostic logging.
func SummarizeICECandidate(raw string) (typ, proto, addr string) {
	fields := strings.Fields(raw)
	if len(fields) >= 6 {
		proto = strings.ToLower(fields[2])
		addr = net.JoinHostPort(fields[4], fields[5])
	}
	for i := 0; i+1 < len(fields); i++ {
		if strings.EqualFold(fields[i], "typ") {
			typ = strings.ToLower(fields[i+1])
			break
		}
	}
	if typ == "" {
		typ = "unknown"
	}
	if proto == "" {
		proto = "unknown"
	}
	if addr == "" {
		addr = "unknown"
	}
	return typ, proto, addr
}

func (p *Peer) AddVideoReceiver(codec protocol.VideoCodec) error {
	parameters, err := VideoReceiverCodecParameters(codec)
	if err != nil {
		return err
	}
	transceiver, err := p.pc.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly})
	if err != nil {
		return fmt.Errorf("add video receiver: %w", err)
	}
	if err := transceiver.SetCodecPreferences(parameters); err != nil {
		_ = transceiver.Stop()
		return fmt.Errorf("set %s codec preference: %w", codec, err)
	}
	return nil
}

func (p *Peer) AddVideoTrack(codec protocol.VideoCodec) (*webrtc.TrackLocalStaticRTP, *webrtc.RTPSender, error) {
	return p.AddVideoTrackWithFmtp(codec, VideoCodecFmtp(codec))
}

// AddVideoTrackWithFmtp registers a local static RTP video track using the
// specified SDP fmtp profile line (or VideoCodecFmtp(codec) when fmtp is empty).
func (p *Peer) AddVideoTrackWithFmtp(codec protocol.VideoCodec, fmtp string) (*webrtc.TrackLocalStaticRTP, *webrtc.RTPSender, error) {
	mimeType := VideoCodecMime(codec)
	if mimeType == "" {
		return nil, nil, fmt.Errorf("unsupported video codec %q", codec)
	}
	fmtp = strings.TrimSpace(fmtp)
	if fmtp == "" {
		fmtp = VideoCodecFmtp(codec)
	}
	track, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{
		MimeType:    mimeType,
		ClockRate:   90000,
		SDPFmtpLine: fmtp,
	}, "screen-"+string(codec), "deskpeer")
	if err != nil {
		return nil, nil, fmt.Errorf("create %s track: %w", codec, err)
	}
	sender, err := p.pc.AddTrack(track)
	if err != nil {
		return nil, nil, fmt.Errorf("add %s track: %w", codec, err)
	}
	return track, sender, nil
}

func (p *Peer) RemoveTrack(sender *webrtc.RTPSender) error {
	if sender == nil {
		return nil
	}
	if err := p.pc.RemoveTrack(sender); err != nil {
		return fmt.Errorf("remove video track: %w", err)
	}
	return nil
}

func (p *Peer) OnTrack(fn func(*webrtc.TrackRemote, *webrtc.RTPReceiver)) {
	p.pc.OnTrack(fn)
}

func (p *Peer) SetRemoteOffer(offer webrtc.SessionDescription) error {
	sanitized := offer
	var embeddedCands []string
	// Remote SDP in ForceRelay mode is allowed to carry direct (host/srflx)
	// candidates alongside relay candidates: because this peer uses
	// ICETransportPolicyRelay (local relay-only), ICE can pick a single-leg
	// relay path (local relay <-> remote srflx) instead of hairpinning through
	// two TURN allocations, while falling back to relay <-> relay if needed.
	sanitized.SDP, embeddedCands = SanitizeAndPrioritizeSDP(offer.SDP, p.p2pOnly, false)
	if err := p.pc.SetRemoteDescription(sanitized); err != nil {
		return fmt.Errorf("set remote offer: %w", err)
	}
	if p.puncher != nil {
		ufrag, pwd := extractICECredentialsFromSDP(sanitized.SDP)
		p.puncher.SetRemoteICECredentials(ufrag, pwd)
		for _, cand := range embeddedCands {
			p.observeRemoteCandidateForPunch(cand)
		}
	}
	return nil
}

func (p *Peer) CreateAnswer(ctx context.Context) (webrtc.SessionDescription, error) {
	if err := ctx.Err(); err != nil {
		return webrtc.SessionDescription{}, err
	}
	answer, err := p.pc.CreateAnswer(nil)
	if err != nil {
		return webrtc.SessionDescription{}, fmt.Errorf("create answer: %w", err)
	}
	if err := p.pc.SetLocalDescription(answer); err != nil {
		return webrtc.SessionDescription{}, fmt.Errorf("set local answer: %w", err)
	}
	local := p.pc.LocalDescription()
	if local == nil {
		return webrtc.SessionDescription{}, fmt.Errorf("local answer is missing")
	}
	out := *local
	out.SDP, _ = SanitizeAndPrioritizeSDP(out.SDP, p.p2pOnly, p.relayOnly)
	if p.puncher != nil {
		p.puncher.SetControlling(false)
		ufrag, pwd := extractICECredentialsFromSDP(out.SDP)
		p.puncher.SetLocalICECredentials(ufrag, pwd)
	}
	return out, nil
}

func (p *Peer) CreateOffer(ctx context.Context) (webrtc.SessionDescription, error) {
	if err := ctx.Err(); err != nil {
		return webrtc.SessionDescription{}, err
	}
	offer, err := p.pc.CreateOffer(nil)
	if err != nil {
		return webrtc.SessionDescription{}, fmt.Errorf("create offer: %w", err)
	}
	if err := p.pc.SetLocalDescription(offer); err != nil {
		return webrtc.SessionDescription{}, fmt.Errorf("set local offer: %w", err)
	}
	local := p.pc.LocalDescription()
	if local == nil {
		return webrtc.SessionDescription{}, fmt.Errorf("local offer is missing")
	}
	out := *local
	out.SDP, _ = SanitizeAndPrioritizeSDP(out.SDP, p.p2pOnly, p.relayOnly)
	if p.puncher != nil {
		p.puncher.SetControlling(true)
		ufrag, pwd := extractICECredentialsFromSDP(out.SDP)
		p.puncher.SetLocalICECredentials(ufrag, pwd)
	}
	return out, nil
}

func (p *Peer) AcceptOffer(ctx context.Context, offer webrtc.SessionDescription) (webrtc.SessionDescription, error) {
	if err := p.SetRemoteOffer(offer); err != nil {
		return webrtc.SessionDescription{}, err
	}
	return p.CreateAnswer(ctx)
}
func (p *Peer) SetAnswer(answer webrtc.SessionDescription) error {
	sanitized := answer
	var embeddedCands []string
	sanitized.SDP, embeddedCands = SanitizeAndPrioritizeSDP(answer.SDP, p.p2pOnly, false)
	if err := p.pc.SetRemoteDescription(sanitized); err != nil {
		return fmt.Errorf("set remote answer: %w", err)
	}
	if p.puncher != nil {
		ufrag, pwd := extractICECredentialsFromSDP(sanitized.SDP)
		p.puncher.SetRemoteICECredentials(ufrag, pwd)
		for _, cand := range embeddedCands {
			p.observeRemoteCandidateForPunch(cand)
		}
	}
	return nil
}

func (p *Peer) AddICECandidate(candidate webrtc.ICECandidateInit) error {
	if !IsAllowedRemoteICECandidate(candidate.Candidate, p.p2pOnly, p.relayOnly) {
		return nil
	}
	candidate = PrioritizeICECandidateInit(candidate)
	p.observeRemoteCandidateForPunch(candidate.Candidate)
	if err := p.pc.AddICECandidate(candidate); err != nil {
		return fmt.Errorf("add ICE candidate: %w", err)
	}
	return nil
}

// IsAllowedRemoteICECandidate reports whether a remote ICE candidate attribute
// is permitted under the specified transport mode and IP filter policy.
// When forceRelay is true, local gathering is strictly relay-only
// (ICETransportPolicyRelay), so accepting non-relay remote candidates lets ICE
// use a single-leg TURN path (local relay <-> remote srflx) and halve TURN
// server bandwidth while keeping relay <-> relay as automatic fallback.
func IsAllowedRemoteICECandidate(raw string, p2pOnly, forceRelay bool) bool {
	return candidateAllowed(raw, p2pOnly && !forceRelay, false)
}

func candidateAllowed(raw string, p2pOnly, relayOnly bool) bool {
	if strings.TrimSpace(raw) == "" {
		return true
	}
	fields := strings.Fields(raw)
	if len(fields) >= 5 {
		if addr, ok := parseCandidateAddr(fields[4]); ok {
			if addr.Is4In6() {
				return false
			}
			ip := net.IP(addr.AsSlice())
			if !allowICEIP(ip) || ip.IsLoopback() || ip.IsUnspecified() {
				return false
			}
		}
	}
	isRelay := strings.Contains(strings.ToLower(raw), " typ relay")
	if p2pOnly && isRelay {
		return false
	}
	if relayOnly && !isRelay {
		return false
	}
	return true
}

func (p *Peer) CreateDataChannel(label string, options *webrtc.DataChannelInit) (*webrtc.DataChannel, error) {
	dc, err := p.pc.CreateDataChannel(label, options)
	if err != nil {
		return nil, fmt.Errorf("create data channel: %w", err)
	}
	return dc, nil
}

func (p *Peer) OnDataChannel(fn func(*webrtc.DataChannel)) {
	p.pc.OnDataChannel(fn)
}

func (p *Peer) ConnectionState() webrtc.PeerConnectionState {
	return p.pc.ConnectionState()
}

func (p *Peer) SetPeerNAT(natType string, portStep int) {
	if p == nil || p.puncher == nil {
		return
	}
	p.puncher.SetPeerNAT(natType, portStep)
}

func (p *Peer) SelectedCandidatePair() (*webrtc.ICECandidatePair, error) {
	sctp := p.pc.SCTP()
	if sctp == nil {
		return nil, nil
	}
	transport := sctp.Transport()
	if transport == nil || transport.ICETransport() == nil {
		return nil, nil
	}
	return transport.ICETransport().GetSelectedCandidatePair()
}

// SetVideoWireRateCap limits the combined outgoing video RTP wire rate
// (including NACK retransmissions) to bps. Pass 0 to disable pacing (P2P).
func (p *Peer) SetVideoWireRateCap(bps int) {
	if p == nil || p.wireLimiter == nil {
		return
	}
	p.wireLimiter.SetRateBps(bps)
}

// ShouldEmitVideoFEC reports whether FEC emission is permitted under the
// current TURN wire rate cap (> 6 Mbps or uncapped P2P).
func (p *Peer) ShouldEmitVideoFEC() bool {
	if p == nil || p.wireLimiter == nil {
		return true
	}
	return p.wireLimiter.ShouldEmitFEC()
}

// ResetVideoWirePacer clears accumulated wire pacing debt and wakes any
// goroutine waiting inside the wire pacer so encoder restarts never stall.
func (p *Peer) ResetVideoWirePacer() {
	if p == nil || p.wireLimiter == nil {
		return
	}
	p.wireLimiter.Reset()
}

// UpdateRTT feeds a live network RTT sample to the RTT-adaptive NACK pacer.
func (p *Peer) UpdateRTT(rtt time.Duration) {
	if p == nil || p.nackPacer == nil {
		return
	}
	p.nackPacer.UpdateRTT(rtt)
}

func (p *Peer) refreshICERTT() {
	if p == nil || p.pc == nil || p.pc.ConnectionState() != webrtc.PeerConnectionStateConnected {
		return
	}
	stats := p.pc.GetStats()
	var bestRTT float64
	for _, stat := range stats {
		cp, ok := stat.(webrtc.ICECandidatePairStats)
		if !ok || cp.CurrentRoundTripTime <= 0 {
			continue
		}
		if cp.Nominated {
			bestRTT = cp.CurrentRoundTripTime
			break
		}
		if cp.State == webrtc.StatsICECandidatePairStateSucceeded && bestRTT == 0 {
			bestRTT = cp.CurrentRoundTripTime
		}
	}
	if bestRTT > 0 {
		p.UpdateRTT(time.Duration(bestRTT * float64(time.Second)))
	}
}

func (p *Peer) Close() error {
	if p.wireLimiter != nil {
		p.wireLimiter.Close()
	}
	if p.puncher != nil {
		p.puncher.Stop()
	}
	err := p.pc.Close()
	if p.punchNet != nil {
		p.punchNet.closeMappings()
	}
	return err
}

// TelemetrySnapshot holds live WebRTC transport and inbound video statistics for diagnostics.
type TelemetrySnapshot struct {
	RTTMs           float64
	JitterMs        float64
	PacketsLost     uint32
	PacketsReceived uint32
	BytesReceived   uint64
	TURNRelayBytes  uint64
	LocalCandidate  string
	RemoteCandidate string
	RelayActive     bool
	State           string
}

// selectInboundVideoTelemetry aggregates all inbound video RTP tracks for a
// PeerConnection. Because DeskPeer negotiates separate tracks per codec
// (HEVC/AV1/H.264/VP9/VP8), summing BytesReceived across all video tracks keeps
// inbound bitrate monotonically accurate immediately after a codec switch or
// fallback (never stalling at 0.00 Mbps behind a higher-byte inactive track),
// while Jitter / PacketsLost / PacketsReceived follow the actively advancing SSRC.
func selectInboundVideoTelemetry(streams []webrtc.InboundRTPStreamStats, prevBytes map[webrtc.SSRC]uint64) (totalBytes uint64, selected webrtc.InboundRTPStreamStats, ok bool) {
	var (
		hasAdvancing   bool
		bestDelta      uint64
		advancingTrack webrtc.InboundRTPStreamStats
		fallbackTrack  webrtc.InboundRTPStreamStats
	)
	for _, s := range streams {
		if !strings.EqualFold(s.Kind, "video") {
			continue
		}
		totalBytes += s.BytesReceived
		if !ok || s.BytesReceived > fallbackTrack.BytesReceived {
			ok = true
			fallbackTrack = s
		}
		var delta uint64
		if prevBytes != nil {
			if prev, seen := prevBytes[s.SSRC]; seen {
				if s.BytesReceived > prev {
					delta = s.BytesReceived - prev
				}
			} else if s.BytesReceived > 0 {
				delta = s.BytesReceived
			}
			prevBytes[s.SSRC] = s.BytesReceived
		}
		if delta > 0 && (!hasAdvancing || delta > bestDelta || (delta == bestDelta && s.BytesReceived > advancingTrack.BytesReceived)) {
			hasAdvancing = true
			bestDelta = delta
			advancingTrack = s
		}
	}
	if !ok {
		return 0, webrtc.InboundRTPStreamStats{}, false
	}
	if hasAdvancing {
		return totalBytes, advancingTrack, true
	}
	return totalBytes, fallbackTrack, true
}

// CollectTelemetry reads a point-in-time WebRTC StatsReport plus the active ICE candidate pair.
func (p *Peer) CollectTelemetry() TelemetrySnapshot {
	var out TelemetrySnapshot
	if p == nil || p.pc == nil {
		return out
	}
	out.State = p.pc.ConnectionState().String()
	stats := p.pc.GetStats()
	var (
		videoStreams    []webrtc.InboundRTPStreamStats
		selectedID      string
		selectedPairRTT float64
		fallbackRTT     float64
	)
	selectedPair, selErr := p.SelectedCandidatePair()
	for _, stat := range stats {
		switch s := stat.(type) {
		case webrtc.ICECandidatePairStats:
			if s.Nominated || s.State == webrtc.StatsICECandidatePairStateSucceeded {
				rtt := s.CurrentRoundTripTime * 1000.0
				if selectedPair != nil && s.Nominated && s.BytesReceived+s.BytesSent > 0 {
					selectedID = s.ID
					if rtt > 0 {
						selectedPairRTT = rtt
					}
				} else if rtt > 0 && (fallbackRTT == 0 || s.Nominated) {
					fallbackRTT = rtt
				}
			}
		case webrtc.InboundRTPStreamStats:
			if !strings.EqualFold(s.Kind, "video") {
				continue
			}
			videoStreams = append(videoStreams, s)
		}
	}
	if selectedPairRTT > 0 {
		out.RTTMs = selectedPairRTT
	} else {
		out.RTTMs = fallbackRTT
	}
	if out.RTTMs > 0 {
		p.UpdateRTT(time.Duration(out.RTTMs * float64(time.Millisecond)))
	}
	p.telemetryMu.Lock()
	if p.prevInboundVideoBytes == nil {
		p.prevInboundVideoBytes = make(map[webrtc.SSRC]uint64, len(videoStreams))
	}
	totalVideoBytes, bestVideoStream, hasVideoStream := selectInboundVideoTelemetry(videoStreams, p.prevInboundVideoBytes)
	p.telemetryMu.Unlock()
	if hasVideoStream {
		if bestVideoStream.Jitter > 0 {
			out.JitterMs = bestVideoStream.Jitter * 1000.0
		}
		if bestVideoStream.PacketsLost > 0 {
			out.PacketsLost = uint32(bestVideoStream.PacketsLost)
		}
		out.PacketsReceived = bestVideoStream.PacketsReceived
		out.BytesReceived = totalVideoBytes
	}
	if selErr == nil && selectedPair != nil {
		if selectedPair.Local != nil {
			out.LocalCandidate = fmt.Sprintf("%s %s", selectedPair.Local.Typ.String(), net.JoinHostPort(selectedPair.Local.Address, strconv.Itoa(int(selectedPair.Local.Port))))
			if selectedPair.Local.Typ == webrtc.ICECandidateTypeRelay {
				out.RelayActive = true
			}
		}
		if selectedPair.Remote != nil {
			out.RemoteCandidate = fmt.Sprintf("%s %s", selectedPair.Remote.Typ.String(), net.JoinHostPort(selectedPair.Remote.Address, strconv.Itoa(int(selectedPair.Remote.Port))))
			if selectedPair.Remote.Typ == webrtc.ICECandidateTypeRelay {
				out.RelayActive = true
			}
		}
		if out.RelayActive {
			for _, stat := range stats {
				if cp, ok := stat.(webrtc.ICECandidatePairStats); ok && cp.Nominated && (selectedID == "" || cp.ID == selectedID) {
					out.TURNRelayBytes = cp.BytesReceived + cp.BytesSent
					break
				}
			}
		}
	}
	return out
}
