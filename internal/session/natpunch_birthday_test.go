package session

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/pion/stun/v4"
	"github.com/pion/transport/v5"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/protocol"
)

type countingCloseNet struct {
	transport.Net
	mu     sync.Mutex
	opened int
	closed int
}

type countingCloseConn struct {
	transport.UDPConn
	parent *countingCloseNet
	once   sync.Once
}

func (n *countingCloseNet) ListenUDP(network string, locAddr *net.UDPAddr) (transport.UDPConn, error) {
	c, err := n.Net.ListenUDP(network, locAddr)
	if err != nil {
		return nil, err
	}
	n.mu.Lock()
	n.opened++
	n.mu.Unlock()
	return &countingCloseConn{UDPConn: c, parent: n}, nil
}

func (n *countingCloseNet) counts() (opened, closed int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.opened, n.closed
}

func (c *countingCloseConn) Close() error {
	c.once.Do(func() {
		c.parent.mu.Lock()
		c.parent.closed++
		c.parent.mu.Unlock()
	})
	return c.UDPConn.Close()
}

// natPunchIntegrationBudget is the ceiling for the simulated Cone <->
// Symmetric-Random P2P handshake tests below. These drive a real WebRTC stack over
// a simulated NAT switch, so the budget must absorb CI runner scheduling jitter on
// top of the punch waves themselves: 5 s timed out on 2026-12-11 ubuntu and 20 s
// timed out at exactly 20.00 s on 2026-12-16 windows-latest (CI run 49823459982,
// job 153512047250) while the same case takes ~0.6 s locally. Keep a generous
// headroom. This is an integration budget, not a pacing assertion (LESSONS
// L-108), so a fixed duration is correct here.
const natPunchIntegrationBudget = 60 * time.Second

func runSymmetricRandomVsConePair(
	t *testing.T,
	symIsOfferer bool,
	symOpts Options,
	coneOpts Options,
	waitBudget time.Duration,
) (connected bool, relay bool, pairSummary string, symNet *countingCloseNet) {
	t.Helper()

	sw := newSimNATSwitch(0)
	sw.nat4Random = true
	creds := client.ICECredentials{
		URLs: []string{"stun:192.0.2.1:3478"},
	}

	coneNet := &countingCloseNet{Net: sw.hostNet(simRoleNAT3)}
	coneOpts.P2POnly = true
	coneOpts.Net = coneNet
	coneOpts.DisableNATMap = true
	conePeer, err := NewWithOptions(creds, coneOpts)
	if err != nil {
		t.Fatal(err)
	}
	defer conePeer.Close()

	symNet = &countingCloseNet{Net: sw.hostNet(simRoleNAT4)}
	symOpts.P2POnly = true
	symOpts.Net = symNet
	symOpts.DisableNATMap = true
	symPeer, err := NewWithOptions(creds, symOpts)
	if err != nil {
		t.Fatal(err)
	}
	defer symPeer.Close()

	offerer, answerer := conePeer, symPeer
	if symIsOfferer {
		offerer, answerer = symPeer, conePeer
	}

	if err := offerer.AddVideoReceiver(protocol.VideoCodecVP8); err != nil {
		t.Fatal(err)
	}
	offerChans, err := offerer.OpenChannels()
	if err != nil {
		t.Fatal(err)
	}

	msgReceived := make(chan string, 1)
	answerer.OnDataChannel(func(dc *webrtc.DataChannel) {
		if dc.Label() != "control" {
			return
		}
		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			select {
			case msgReceived <- string(msg.Data):
			default:
			}
		})
	})

	coneStateCh := make(chan webrtc.PeerConnectionState, 16)
	symStateCh := make(chan webrtc.PeerConnectionState, 16)
	conePeer.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		select {
		case coneStateCh <- s:
		default:
		}
	})
	symPeer.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		select {
		case symStateCh <- s:
		default:
		}
	})

	coneCands := make(chan webrtc.ICECandidateInit, 32)
	symCands := make(chan webrtc.ICECandidateInit, 32)
	conePeer.OnICECandidate(candidateSink(coneCands))
	symPeer.OnICECandidate(candidateSink(symCands))

	ctx, cancel := context.WithTimeout(context.Background(), waitBudget)
	defer cancel()

	offer, err := offerer.CreateOffer(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := answerer.SetRemoteOffer(offer); err != nil {
		t.Fatal(err)
	}
	if _, _, err := answerer.AddVideoTrack(protocol.VideoCodecVP8); err != nil {
		t.Fatal(err)
	}
	answer, err := answerer.CreateAnswer(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := offerer.SetAnswer(answer); err != nil {
		t.Fatal(err)
	}

	go pumpCandidates(ctx, symCands, conePeer.AddICECandidate)
	go pumpCandidates(ctx, coneCands, symPeer.AddICECandidate)

	var coneOK, symOK bool
	for !coneOK || !symOK {
		select {
		case s := <-coneStateCh:
			if s == webrtc.PeerConnectionStateConnected {
				coneOK = true
			}
		case s := <-symStateCh:
			if s == webrtc.PeerConnectionStateConnected {
				symOK = true
			}
		case <-ctx.Done():
			// Keep the summary: on a loaded CI runner the punching waves simply
			// needed longer than the budget, and an empty summary makes that
			// indistinguishable from a real logic failure.
			return false, false, fmt.Sprintf("timed out waiting for P2P connect after %s", waitBudget), symNet
		}
	}

	// Verify DataChannel payload traverses the bridged birthday socket end-to-end.
	if err := offerChans.Control.SendText("ping-birthday"); err == nil {
		select {
		case got := <-msgReceived:
			if got != "ping-birthday" {
				t.Fatalf("unexpected DataChannel payload %q", got)
			}
		case <-time.After(1500 * time.Millisecond):
			t.Fatal("timed out waiting for DataChannel message after P2P connect")
		}
	}

	if pair, pErr := conePeer.SelectedCandidatePair(); pErr == nil && pair != nil && pair.Local != nil && pair.Remote != nil {
		isRelay := pair.Local.Typ == webrtc.ICECandidateTypeRelay || pair.Remote.Typ == webrtc.ICECandidateTypeRelay
		return true, isRelay, pair.Local.Typ.String() + "<->" + pair.Remote.Typ.String(), symNet
	}
	return true, false, "", symNet
}

func TestHardNATPunchConnectsSymmetricRandomControllerToConeAgent(t *testing.T) {
	fastSymCfg := PunchConfig{
		InitialDelay:    30 * time.Millisecond,
		Wave2Delay:      220 * time.Millisecond,
		Wave3Delay:      500 * time.Millisecond,
		Wave4Delay:      850 * time.Millisecond,
		Wave5Delay:      1250 * time.Millisecond,
		Wave6Delay:      1700 * time.Millisecond,
		PacketInterval:  200 * time.Microsecond,
		BirthdaySockets: 512,
	}
	fastConeCfg := PunchConfig{
		InitialDelay:   30 * time.Millisecond,
		Wave2Delay:     220 * time.Millisecond,
		Wave3Delay:     500 * time.Millisecond,
		Wave4Delay:     850 * time.Millisecond,
		Wave5Delay:     1250 * time.Millisecond,
		Wave6Delay:     1700 * time.Millisecond,
		PacketInterval: 200 * time.Microsecond,
	}

	t.Run("without_birthday_fails", func(t *testing.T) {
		var randMu sync.Mutex
		rng := rand.New(rand.NewPCG(1, 2))
		detRand := func(n int) int {
			randMu.Lock()
			defer randMu.Unlock()
			return rng.IntN(n)
		}

		noBD := fastSymCfg
		noBD.BirthdaySockets = -1
		noBD.RandIntN = detRand
		coneNoBD := fastConeCfg
		coneNoBD.RandIntN = detRand
		ok, _, _, _ := runSymmetricRandomVsConePair(t, true, Options{
			PunchConfig:  &noBD,
			LocalNATType: protocol.NATTypeSymmetricRandom,
			PeerNATType:  protocol.NATTypeCone,
		}, Options{
			PunchConfig:  &coneNoBD,
			LocalNATType: protocol.NATTypeCone,
			PeerNATType:  protocol.NATTypeSymmetricRandom,
		}, 1500*time.Millisecond)
		if ok {
			t.Fatal("expected Symmetric-Random <-> Port-Restricted Cone without birthday punching to fail, but it connected")
		}
	})

	t.Run("with_birthday_connects_p2p", func(t *testing.T) {
		ok, relay, summary, symNet := runSymmetricRandomVsConePair(t, true, Options{
			PunchConfig:  &fastSymCfg,
			LocalNATType: protocol.NATTypeSymmetricRandom,
			PeerNATType:  protocol.NATTypeCone,
		}, Options{
			PunchConfig:  &fastConeCfg,
			LocalNATType: protocol.NATTypeCone,
			PeerNATType:  protocol.NATTypeSymmetricRandom,
		}, natPunchIntegrationBudget)
		if !ok {
			t.Fatalf("expected Symmetric-Random controller <-> Cone agent with birthday punching to connect P2P: %s", summary)
		}
		if relay {
			t.Fatalf("expected pure P2P path, got relay (%s)", summary)
		}
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			opened, closed := symNet.counts()
			if opened >= 512 && closed >= opened-4 {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		opened, closed := symNet.counts()
		t.Fatalf("expected non-winning birthday sockets to close promptly, opened=%d closed=%d", opened, closed)
	})
}

func TestHardNATPunchConnectsConeControllerToSymmetricRandomAgent(t *testing.T) {
	fastSymCfg := PunchConfig{
		InitialDelay:    30 * time.Millisecond,
		Wave2Delay:      220 * time.Millisecond,
		Wave3Delay:      500 * time.Millisecond,
		Wave4Delay:      850 * time.Millisecond,
		Wave5Delay:      1250 * time.Millisecond,
		Wave6Delay:      1700 * time.Millisecond,
		PacketInterval:  200 * time.Microsecond,
		BirthdaySockets: 512,
	}
	fastConeCfg := PunchConfig{
		InitialDelay:   30 * time.Millisecond,
		Wave2Delay:     220 * time.Millisecond,
		Wave3Delay:     500 * time.Millisecond,
		Wave4Delay:     850 * time.Millisecond,
		Wave5Delay:     1250 * time.Millisecond,
		Wave6Delay:     1700 * time.Millisecond,
		PacketInterval: 200 * time.Microsecond,
	}

	ok, relay, summary, _ := runSymmetricRandomVsConePair(t, false, Options{
		PunchConfig:  &fastSymCfg,
		LocalNATType: protocol.NATTypeSymmetricRandom,
		PeerNATType:  protocol.NATTypeCone,
	}, Options{
		PunchConfig:  &fastConeCfg,
		LocalNATType: protocol.NATTypeCone,
		PeerNATType:  protocol.NATTypeSymmetricRandom,
	}, natPunchIntegrationBudget)
	if !ok {
		t.Fatalf("expected Cone controller <-> Symmetric-Random agent with birthday punching to connect P2P: %s", summary)
	}
	if relay {
		t.Fatalf("expected pure P2P path, got relay (%s)", summary)
	}
}

func TestSymmetricRandomScannerDeduplicatesAcrossWaves(t *testing.T) {
	probed := map[int]struct{}{40000: {}}
	hint := NATHint{
		LocalType: protocol.NATTypeCone,
		PeerType:  protocol.NATTypeSymmetricRandom,
	}
	total := 0
	allPorts := make(map[int]bool)
	for wave := 1; wave <= 6; wave++ {
		ports := buildPunchPortsForHintUnique(40000, wave, hint, probed)
		if len(ports) == 0 {
			t.Fatalf("wave %d returned 0 ports", wave)
		}
		for _, p := range ports {
			if p == 40000 || p < 1024 || p > 65535 {
				t.Fatalf("invalid port %d in wave %d", p, wave)
			}
			if allPorts[p] {
				t.Fatalf("duplicate port %d across waves (seen again in wave %d)", p, wave)
			}
			allPorts[p] = true
		}
		total += len(ports)
	}
	if total < 1536 {
		t.Fatalf("total unique scanned ports across 6 waves = %d, want >= 1536", total)
	}
}

func TestBirthdayDefaultCountAndShouldRunRules(t *testing.T) {
	h := newHardNATPuncher(nil, PunchConfig{}, NATHint{}, nil)
	if run, _, cnt := h.shouldRunBirthdayPunch(NATHint{LocalType: protocol.NATTypeSymmetricRandom, PeerType: protocol.NATTypeCone}); !run || cnt != defaultBirthdaySockets {
		t.Fatalf("SymmetricRandom->Cone got run=%v cnt=%d, want true/%d", run, cnt, defaultBirthdaySockets)
	}
	for _, peerType := range []string{protocol.NATTypeCone, protocol.NATTypeUnknown, ""} {
		if run, _, cnt := h.shouldRunBirthdayPunch(NATHint{LocalType: protocol.NATTypeSymmetricSequential, PeerType: peerType}); !run || cnt != 128 {
			t.Fatalf("SymmetricSequential->%q got run=%v cnt=%d, want true/128", peerType, run, cnt)
		}
	}
	if run, _, _ := h.shouldRunBirthdayPunch(NATHint{LocalType: protocol.NATTypeSymmetricSequential, PeerType: protocol.NATTypeSymmetricRandom}); run {
		t.Fatal("SymmetricSequential->SymmetricRandom should not open birthday sockets")
	}
	if run, _, _ := h.shouldRunBirthdayPunch(NATHint{LocalType: protocol.NATTypeCone, PeerType: protocol.NATTypeSymmetricRandom}); run {
		t.Fatal("Cone->SymmetricRandom should not open birthday sockets")
	}
	if run, _, _ := h.shouldRunBirthdayPunch(NATHint{LocalType: protocol.NATTypeSymmetricRandom, PeerType: protocol.NATTypeSymmetricRandom}); run {
		t.Fatal("SymmetricRandom->SymmetricRandom should not open birthday sockets")
	}
	hOff := newHardNATPuncher(nil, PunchConfig{BirthdaySockets: -1}, NATHint{}, nil)
	if run, _, _ := hOff.shouldRunBirthdayPunch(NATHint{LocalType: protocol.NATTypeSymmetricRandom, PeerType: protocol.NATTypeCone}); run {
		t.Fatal("BirthdaySockets=-1 should disable birthday punching")
	}
}

func TestTrackedUDPConnBridgeBidirectionalAndCleanClose(t *testing.T) {
	origRaw, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	winRaw, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		_ = origRaw.Close()
		t.Fatal(err)
	}
	peerRaw, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		_ = origRaw.Close()
		_ = winRaw.Close()
		t.Fatal(err)
	}
	defer peerRaw.Close()

	pn := newPunchNet(nil, nil, false, nil, nil)
	tc := &trackedUDPConn{
		UDPConn:  origRaw,
		net:      pn,
		port:     origRaw.LocalAddr().(*net.UDPAddr).Port,
		ip:       net.IPv4(127, 0, 0, 1),
		onClose:  pn.untrackConn,
		closedCh: make(chan struct{}),
	}

	type readResult struct {
		data string
		addr net.Addr
		err  error
	}
	firstCh := make(chan readResult, 1)
	go func() {
		buf := make([]byte, 256)
		n, addr, rErr := tc.ReadFrom(buf)
		firstCh <- readResult{data: string(buf[:n]), addr: addr, err: rErr}
	}()
	// Let the reader block on origRaw before bridging.
	time.Sleep(30 * time.Millisecond)

	peerAddr := peerRaw.LocalAddr().(*net.UDPAddr)
	if ok := tc.adoptBridge(peerAddr.IP, peerAddr.Port, winRaw, []byte("initial-stun-req"), peerAddr); !ok {
		t.Fatal("adoptBridge failed")
	}

	select {
	case res := <-firstCh:
		if res.err != nil {
			t.Fatalf("blocked ReadFrom failed after bridge: %v", res.err)
		}
		if res.data != "initial-stun-req" {
			t.Fatalf("first read = %q, want %q", res.data, "initial-stun-req")
		}
	case <-time.After(time.Second):
		t.Fatal("adoptBridge did not wake blocked ReadFrom")
	}

	// Outbound WriteToUDP to bridged peer must exit through winRaw, not origRaw.
	if _, err := tc.WriteToUDP([]byte("from-bridged"), peerAddr); err != nil {
		t.Fatalf("WriteToUDP failed: %v", err)
	}
	_ = peerRaw.SetReadDeadline(time.Now().Add(time.Second))
	pBuf := make([]byte, 128)
	pnBytes, fromAddr, err := peerRaw.ReadFromUDP(pBuf)
	if err != nil {
		t.Fatalf("peerRaw.ReadFromUDP failed: %v", err)
	}
	if string(pBuf[:pnBytes]) != "from-bridged" {
		t.Fatalf("peer received %q, want from-bridged", string(pBuf[:pnBytes]))
	}
	if fromAddr.Port != winRaw.LocalAddr().(*net.UDPAddr).Port {
		t.Fatalf("outbound packet came from port %d, want winRaw port %d", fromAddr.Port, winRaw.LocalAddr().(*net.UDPAddr).Port)
	}

	// Inbound packet on winRaw must be readable via tc.ReadFromUDP.
	if _, err := peerRaw.WriteToUDP([]byte("reply-to-win"), winRaw.LocalAddr().(*net.UDPAddr)); err != nil {
		t.Fatal(err)
	}
	_ = tc.SetReadDeadline(time.Now().Add(time.Second))
	rBuf := make([]byte, 128)
	rn, _, err := tc.ReadFromUDP(rBuf)
	if err != nil {
		t.Fatalf("tc.ReadFromUDP failed: %v", err)
	}
	if string(rBuf[:rn]) != "reply-to-win" {
		t.Fatalf("tc read %q, want reply-to-win", string(rBuf[:rn]))
	}

	// Verify Close closes both origRaw and winRaw cleanly.
	if err := tc.Close(); err != nil {
		t.Fatalf("tc.Close failed: %v", err)
	}
	if _, err := winRaw.WriteToUDP([]byte("after-close"), peerAddr); err == nil || !errors.Is(err, net.ErrClosed) {
		t.Fatalf("expected winRaw to be closed after tc.Close, got err=%v", err)
	}
}

func TestClassifyBirthdayInbound(t *testing.T) {
	localPwd := "localIcePassword123456"
	msg, err := stun.Build(
		stun.BindingRequest,
		stun.TransactionID,
		stun.NewUsername("localUfrag:remUfrag"),
		stun.NewShortTermIntegrity(localPwd),
		stun.Fingerprint,
	)
	if err != nil {
		t.Fatal(err)
	}
	matched, inject := classifyBirthdayInbound(msg.Raw, localPwd, nil)
	if !matched || !inject {
		t.Fatalf("valid STUN request got matched=%v inject=%v, want true/true", matched, inject)
	}
	matchedBadPwd, _ := classifyBirthdayInbound(msg.Raw, "wrongPassword", nil)
	if matchedBadPwd {
		t.Fatal("expected wrong ICE password to fail integrity check")
	}
	matchedEmptyPwd, _ := classifyBirthdayInbound(msg.Raw, "", nil)
	if matchedEmptyPwd {
		t.Fatal("expected empty ICE password to fail closed")
	}

	var txID [12]byte
	copy(txID[:], []byte("123456789012"))
	resp := buildFakeSTUNBindingSuccess(append([]byte{0x00, 0x01, 0x00, 0x00, 0x21, 0x12, 0xa4, 0x42}, txID[:]...), net.IPv4(203, 0, 113, 5), 3478)
	st := &birthdaySocketState{}
	if matched, _ := classifyBirthdayInbound(resp, localPwd, st); matched {
		t.Fatal("unexpected match for unknown txID")
	}
	st.recordTx(txID)
	matchedResp, injectResp := classifyBirthdayInbound(resp, localPwd, st)
	if !matchedResp || injectResp {
		t.Fatalf("matched STUN response got matched=%v inject=%v, want true/false", matchedResp, injectResp)
	}
}

func TestTrackedUDPConnSetReadDeadlineWakesBlockedReadBridged(t *testing.T) {
	origRaw, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	winRaw, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		origRaw.Close()
		t.Fatal(err)
	}
	peerRaw, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		origRaw.Close()
		winRaw.Close()
		t.Fatal(err)
	}
	defer peerRaw.Close()

	tc := &trackedUDPConn{
		UDPConn:        origRaw,
		port:           origRaw.LocalAddr().(*net.UDPAddr).Port,
		ip:             net.IPv4(127, 0, 0, 1),
		closedCh:       make(chan struct{}),
		deadlineNotify: make(chan struct{}, 1),
	}
	defer tc.Close()

	peerAddr := peerRaw.LocalAddr().(*net.UDPAddr)
	if !tc.adoptBridge(peerAddr.IP, peerAddr.Port, winRaw, nil, nil) {
		t.Fatal("adoptBridge returned false")
	}
	// Long initial deadline; shortening it must wake the blocked reader immediately.
	if err := tc.SetReadDeadline(time.Now().Add(30 * time.Second)); err != nil {
		t.Fatal(err)
	}
	errCh := make(chan error, 1)
	go func() {
		buf := make([]byte, 128)
		_, _, rErr := tc.ReadFromUDP(buf)
		errCh <- rErr
	}()
	time.Sleep(25 * time.Millisecond)
	start := time.Now()
	if err := tc.SetReadDeadline(time.Now().Add(10 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	select {
	case gotErr := <-errCh:
		if !isTimeoutErr(gotErr) {
			t.Fatalf("got err=%v, want deadline exceeded", gotErr)
		}
		if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
			t.Fatalf("SetReadDeadline took %s to wake readBridged, want <500ms", elapsed)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ReadFromUDP stayed blocked after shortening SetReadDeadline on bridged trackedUDPConn")
	}
}

func TestUnknownPeerScannerDeduplicatesAcrossWaves(t *testing.T) {
	seen := map[int]struct{}{40000: {}}
	rng := rand.New(rand.NewPCG(7, 19))
	hint := NATHint{LocalType: protocol.NATTypeCone, PeerType: protocol.NATTypeUnknown}
	allPorts := make(map[int]struct{})
	for wave := 1; wave <= 6; wave++ {
		ports := buildPunchPortsForHintUniqueWithRand(40000, wave, hint, seen, rng.IntN)
		if len(ports) == 0 {
			t.Fatalf("wave %d returned 0 ports", wave)
		}
		for _, p := range ports {
			if p == 40000 {
				t.Fatalf("wave %d included base port 40000", wave)
			}
			if _, dup := allPorts[p]; dup {
				t.Fatalf("wave %d repeated already-probed port %d", wave, p)
			}
			allPorts[p] = struct{}{}
		}
	}
}

func TestSelectPrimarySocketWithHintIsDeterministic(t *testing.T) {
	pn := &punchNet{
		conns: map[int]*trackedUDPConn{
			52001: {port: 52001, ip: net.IPv4(172, 16, 0, 10)},
			51002: {port: 51002, ip: net.IPv4(192, 168, 1, 50)},
			50003: {port: 50003, ip: net.IPv4(127, 0, 0, 1)},
		},
	}
	for i := 0; i < 20; i++ {
		got := pn.selectPrimarySocketWithHint(0, net.IPv4(192, 168, 1, 50))
		if got == nil || got.port != 51002 {
			t.Fatalf("iter %d: selectPrimarySocketWithHint = %#v, want port 51002", i, got)
		}
		gotPreferredPort := pn.selectPrimarySocketWithHint(52001, net.IPv4(192, 168, 1, 50))
		if gotPreferredPort == nil || gotPreferredPort.port != 52001 {
			t.Fatalf("iter %d: preferred port override = %#v, want port 52001", i, gotPreferredPort)
		}
		gotFallback := pn.selectPrimarySocketWithHint(0, nil)
		if gotFallback == nil || gotFallback.port != 51002 {
			t.Fatalf("iter %d: nil preferredIP fallback = %#v, want non-loopback lowest port 51002", i, gotFallback)
		}
	}
}

func TestSelectPrimarySocketWithCandidatesMultiNIC(t *testing.T) {
	pn := &punchNet{
		conns: map[int]*trackedUDPConn{
			52001: {port: 52001, ip: net.IPv4(198, 18, 0, 2)},   // proxy/virtual adapter reported first
			51002: {port: 51002, ip: net.IPv4(192, 168, 1, 50)}, // actual default LAN adapter
			51099: {port: 51099, ip: net.IPv4(192, 168, 1, 50)},
		},
	}
	candidates := map[int]struct{}{
		52001: {},
		51002: {},
	}
	got := pn.selectPrimarySocketWithCandidates(52001, net.IPv4(192, 168, 1, 50), candidates)
	if got == nil || got.port != 51002 {
		t.Fatalf("multi-NIC selectPrimarySocketWithCandidates = %#v, want port 51002 matching both preferredIP and localSrflxPorts", got)
	}
}

func TestReserveBirthdaySocketCountCapsSecondaryTargets(t *testing.T) {
	h := newHardNATPuncher(nil, PunchConfig{}, NATHint{}, nil)
	hint := NATHint{LocalType: protocol.NATTypeSymmetricRandom, PeerType: protocol.NATTypeCone}

	ok1, _, cnt1 := h.reserveBirthdaySocketCount(hint)
	if !ok1 || cnt1 != defaultBirthdaySockets {
		t.Fatalf("1st birthday reservation = (%v, %d), want (true, %d)", ok1, cnt1, defaultBirthdaySockets)
	}
	ok2, _, cnt2 := h.reserveBirthdaySocketCount(hint)
	if !ok2 || cnt2 != 128 {
		t.Fatalf("2nd birthday reservation = (%v, %d), want (true, 128)", ok2, cnt2)
	}
	ok3, _, _ := h.reserveBirthdaySocketCount(hint)
	if ok3 {
		t.Fatal("3rd distinct birthday reservation should be skipped")
	}

	h.RecordLocalSrflx(51002)
	h.RecordLocalSrflx(52001)
	ports := h.localSrflxPortsSnapshot()
	if len(ports) != 2 {
		t.Fatalf("localSrflxPorts count = %d, want 2", len(ports))
	}
}

func TestRecordLocalSrflxWithIPDeduplicatesSingleWANAndPreservesDualWAN(t *testing.T) {
	hSingle := newHardNATPuncher(nil, PunchConfig{}, NATHint{}, nil)
	wan1 := net.IPv4(198, 51, 100, 10)
	hSingle.RecordLocalSrflxWithIP(wan1, 51001)
	hSingle.RecordLocalSrflxWithIP(wan1, 51002)
	hSingle.RecordLocalSrflxWithIP(wan1, 51003)
	hSingle.RecordLocalSrflxWithIP(wan1, 51004)
	singlePorts := hSingle.localSrflxPortsSnapshot()
	if len(singlePorts) != 1 {
		t.Fatalf("single-WAN snapshot len = %d, want 1 (%v)", len(singlePorts), singlePorts)
	}
	if _, ok := singlePorts[51001]; !ok {
		t.Fatalf("single-WAN snapshot missing primary socket 51001: %v", singlePorts)
	}

	hDual := newHardNATPuncher(nil, PunchConfig{}, NATHint{}, nil)
	wan2 := net.IPv4(203, 0, 113, 20)
	hDual.RecordLocalSrflxWithIP(wan1, 51001)
	hDual.RecordLocalSrflxWithIP(wan1, 51002)
	hDual.RecordLocalSrflxWithIP(wan2, 51003)
	hDual.RecordLocalSrflxWithIP(wan2, 51004)
	dualPorts := hDual.localSrflxPortsSnapshot()
	if len(dualPorts) != 2 {
		t.Fatalf("dual-WAN snapshot len = %d, want 2 (%v)", len(dualPorts), dualPorts)
	}
	if _, ok := dualPorts[51001]; !ok {
		t.Fatalf("dual-WAN snapshot missing WAN1 socket 51001: %v", dualPorts)
	}
	if _, ok := dualPorts[51003]; !ok {
		t.Fatalf("dual-WAN snapshot missing WAN2 socket 51003: %v", dualPorts)
	}
}

func TestObserveRemoteSrflxReservesSlotsAcrossDistinctWANIPs(t *testing.T) {
	pn := newPunchNet(nil, nil, false, nil, nil)
	cfg := PunchConfig{
		InitialDelay:    5 * time.Second,
		BirthdaySockets: -1,
	}
	h := newHardNATPuncher(pn, cfg, NATHint{LocalType: protocol.NATTypeCone, PeerType: protocol.NATTypeSymmetricRandom}, nil)
	defer h.Stop()

	wan1 := net.IPv4(198, 51, 100, 10)
	wan2 := net.IPv4(203, 0, 113, 20)
	// Four ports on WAN1 arrive before any WAN2 candidate.
	for _, port := range []int{40001, 40002, 40003, 40004} {
		h.ObserveRemoteSrflx(wan1, port)
	}
	// Two ports on WAN2 arrive later and must not be starved by WAN1.
	h.ObserveRemoteSrflx(wan2, 50001)
	h.ObserveRemoteSrflx(wan2, 50002)

	h.mu.Lock()
	wan1Count := h.seenTargetIPCounts[wan1.String()]
	wan2Count := h.seenTargetIPCounts[wan2.String()]
	_, hasWAN2First := h.seenTargets[wan2.String()+":50001"]
	_, hasWAN2Second := h.seenTargets[wan2.String()+":50002"]
	h.mu.Unlock()

	if wan1Count != maxPunchTargetsPerIP {
		t.Fatalf("WAN1 target count = %d, want %d", wan1Count, maxPunchTargetsPerIP)
	}
	if wan2Count != 2 || !hasWAN2First || !hasWAN2Second {
		t.Fatalf("WAN2 targets starved: count=%d has1=%v has2=%v", wan2Count, hasWAN2First, hasWAN2Second)
	}
}

func TestReserveBirthdaySocketCountForIPNeverStarvesSecondWANIP(t *testing.T) {
	h := newHardNATPuncher(nil, PunchConfig{}, NATHint{}, nil)
	hint := NATHint{LocalType: protocol.NATTypeSymmetricRandom, PeerType: protocol.NATTypeCone}

	ok1, _, cnt1 := h.reserveBirthdaySocketCountForIP(hint, "198.51.100.10")
	if !ok1 || cnt1 != defaultBirthdaySockets {
		t.Fatalf("WAN1 #1 = (%v, %d), want (true, %d)", ok1, cnt1, defaultBirthdaySockets)
	}
	ok2, _, cnt2 := h.reserveBirthdaySocketCountForIP(hint, "198.51.100.10")
	if !ok2 || cnt2 != 128 {
		t.Fatalf("WAN1 #2 = (%v, %d), want (true, 128)", ok2, cnt2)
	}
	ok3, _, _ := h.reserveBirthdaySocketCountForIP(hint, "198.51.100.10")
	if ok3 {
		t.Fatal("WAN1 #3 should be rejected to preserve capacity for a second WAN IP")
	}
	okWAN2, _, cntWAN2 := h.reserveBirthdaySocketCountForIP(hint, "203.0.113.20")
	if !okWAN2 || cntWAN2 != 192 {
		t.Fatalf("WAN2 #1 = (%v, %d), want (true, 192)", okWAN2, cntWAN2)
	}
	okExtra, _, _ := h.reserveBirthdaySocketCountForIP(hint, "203.0.113.20")
	if okExtra {
		t.Fatal("4th total birthday launch should be rejected")
	}
}
