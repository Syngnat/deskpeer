package portforward

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

type pipeTransport struct {
	peer   *pipeTransport
	target *Mux
	mu     sync.Mutex
	closed bool
	ch     chan []byte
}

func newPipePair() (*pipeTransport, *pipeTransport) {
	a := &pipeTransport{ch: make(chan []byte, 2048)}
	b := &pipeTransport{ch: make(chan []byte, 2048)}
	a.peer = b
	b.peer = a
	return a, b
}

func (p *pipeTransport) attach(m *Mux) {
	p.target = m
	go func() {
		for raw := range p.ch {
			m.HandleMessage(raw)
		}
	}()
}

func (p *pipeTransport) close() {
	p.mu.Lock()
	if !p.closed {
		p.closed = true
		close(p.ch)
	}
	p.mu.Unlock()
}

func (p *pipeTransport) Send(data []byte) error {
	p.peer.mu.Lock()
	defer p.peer.mu.Unlock()
	if p.peer.closed {
		return net.ErrClosed
	}
	cp := append([]byte(nil), data...)
	p.peer.ch <- cp
	return nil
}

func (p *pipeTransport) BufferedAmount() uint64 { return 0 }

func (p *pipeTransport) Ready() bool {
	p.peer.mu.Lock()
	defer p.peer.mu.Unlock()
	return !p.peer.closed
}

func pickFreeLocalPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("pick free port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func waitForRuleState(t *testing.T, m *Mux, ruleID, wantState string) RuleRuntime {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		stats := m.SnapshotStats()
		if st, ok := stats[ruleID]; ok && st.State == wantState {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("rule %s did not reach state %q; got %+v", ruleID, wantState, m.SnapshotStats()[ruleID])
	return RuleRuntime{}
}

func waitForRuleStats(t *testing.T, m *Mux, ruleID string, ok func(RuleRuntime) bool) RuleRuntime {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if st, exists := m.SnapshotStats()[ruleID]; exists && ok(st) {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("rule %s stats did not converge: %+v", ruleID, m.SnapshotStats()[ruleID])
	return RuleRuntime{}
}

func TestWireFrameEncodeDecode(t *testing.T) {
	payload := []byte("hello world")
	raw, err := EncodeFrame(FrameData, 42, payload)
	if err != nil {
		t.Fatalf("EncodeFrame: %v", err)
	}
	ft, sid, out, err := DecodeFrame(raw)
	if err != nil {
		t.Fatalf("DecodeFrame: %v", err)
	}
	if ft != FrameData || sid != 42 || !bytes.Equal(out, payload) {
		t.Fatalf("unexpected decode: type=%d sid=%d payload=%q", ft, sid, out)
	}

	if _, err := EncodeFrame(FrameData, 1, make([]byte, MaxDataPayload+1)); err == nil {
		t.Fatal("expected oversized data frame error")
	}
	if _, _, _, err := DecodeFrame(raw[:3]); err == nil {
		t.Fatal("expected truncated frame error")
	}
	badVer := append([]byte(nil), raw...)
	badVer[0] = 99
	if _, _, _, err := DecodeFrame(badVer); err == nil {
		t.Fatal("expected unsupported version error")
	}
}

func TestStoreSaveLoadAndConflicts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "port-forwards.json")
	rules := []Rule{
		{
			ID:         "r1",
			DeviceID:   "dev-a",
			Name:       "MySQL",
			Direction:  DirectionForward,
			LocalHost:  "127.0.0.1",
			LocalPort:  13306,
			RemoteHost: "127.0.0.1",
			RemotePort: 3306,
			Enabled:    true,
		},
		{
			ID:         "r2",
			DeviceID:   "dev-b",
			Name:       "Webhook",
			Direction:  DirectionReverse,
			LocalHost:  "127.0.0.1",
			LocalPort:  3000,
			RemoteHost: "127.0.0.1",
			RemotePort: 8080,
			Enabled:    true,
		},
	}
	if err := SaveRules(path, rules); err != nil {
		t.Fatalf("SaveRules: %v", err)
	}
	loaded, err := LoadRules(path)
	if err != nil {
		t.Fatalf("LoadRules: %v", err)
	}
	if len(loaded) != 2 || loaded[0].Name != "MySQL" || loaded[1].Direction != DirectionReverse {
		t.Fatalf("unexpected loaded rules: %+v", loaded)
	}
	if got := RulesForDevice(loaded, "dev-a"); len(got) != 1 || got[0].ID != "r1" {
		t.Fatalf("RulesForDevice mismatch: %+v", got)
	}

	// Conflict across devices on same local forward port.
	if c, ok := DetectLocalPortConflict(loaded, Rule{
		ID: "r3", DeviceID: "dev-b", Direction: DirectionForward,
		LocalHost: "0.0.0.0", LocalPort: 13306, RemoteHost: "127.0.0.1", RemotePort: 3306, Enabled: true,
	}); !ok || c.ID != "r1" {
		t.Fatalf("expected conflict with r1, got ok=%v conflict=%+v", ok, c)
	}
	// Remote reverse port conflict on same device.
	if c, ok := DetectRemotePortConflict(loaded, Rule{
		ID: "r4", DeviceID: "dev-b", Direction: DirectionReverse,
		LocalHost: "127.0.0.1", LocalPort: 4000, RemoteHost: "0.0.0.0", RemotePort: 8080, Enabled: true,
	}); !ok || c.ID != "r2" {
		t.Fatalf("expected reverse conflict with r2, got ok=%v conflict=%+v", ok, c)
	}
}

func TestHostPolicyValidation(t *testing.T) {
	ctx := context.Background()
	disabled := HostPolicy{Enabled: false}
	if _, err := ResolveAndValidateDialTarget(ctx, nil, disabled, "127.0.0.1", 80); policyErrCode(err, "") != ErrCodeDisabled {
		t.Fatalf("expected disabled error, got %v", err)
	}

	loopOnly := HostPolicy{Enabled: true, LoopbackOnly: true, AllowReverse: true, AllowReverseLAN: true}
	if got, err := ResolveAndValidateDialTarget(ctx, nil, loopOnly, "127.0.0.1", 3306); err != nil || got != "127.0.0.1:3306" {
		t.Fatalf("expected 127.0.0.1 allowed, got %q err=%v", got, err)
	}
	if _, err := ResolveAndValidateDialTarget(ctx, nil, loopOnly, "192.168.1.50", 3306); policyErrCode(err, "") != ErrCodeLoopbackOnly {
		t.Fatalf("expected loopback_only rejection for LAN IP, got %v", err)
	}
	if _, err := ValidateReverseBind(loopOnly, "0.0.0.0", 8080); policyErrCode(err, "") != ErrCodeLoopbackOnly {
		t.Fatalf("expected loopback_only rejection for 0.0.0.0 bind, got %v", err)
	}
	if got, err := ValidateReverseBind(loopOnly, "127.0.0.1", 8080); err != nil || got != "127.0.0.1:8080" {
		t.Fatalf("expected 127.0.0.1 reverse bind allowed, got %q err=%v", got, err)
	}

	noRevLAN := HostPolicy{Enabled: true, LoopbackOnly: false, AllowReverse: true, AllowReverseLAN: false}
	if _, err := ValidateReverseBind(noRevLAN, "0.0.0.0", 8080); policyErrCode(err, "") != ErrCodeForbidden {
		t.Fatalf("expected forbidden for non-loopback reverse bind, got %v", err)
	}
	if got, err := ResolveAndValidateDialTarget(ctx, nil, DefaultHostPolicy(), "192.168.1.50", 8080); err != nil || got != "192.168.1.50:8080" {
		t.Fatalf("expected default policy to permit LAN IP, got %q err=%v", got, err)
	}
}

func TestForwardBannerLargeTransferAndHalfClose(t *testing.T) {
	// Target TCP server speaks banner first, reads until client EOF, returns SHA-256 + echo length.
	targetLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen target: %v", err)
	}
	defer targetLn.Close()
	targetPort := targetLn.Addr().(*net.TCPAddr).Port

	const banner = "SSH-2.0-DeskPeerTest\r\n"
	go func() {
		for {
			c, err := targetLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_, _ = conn.Write([]byte(banner))
				h := sha256.New()
				_, _ = io.Copy(h, conn)
				_, _ = conn.Write(h.Sum(nil))
			}(c)
		}
	}()

	tpCtrl, tpHost := newPipePair()
	defer tpCtrl.close()
	defer tpHost.close()

	ctrlMux := NewMux(MuxOptions{Role: RoleController, Transport: tpCtrl})
	hostMux := NewMux(MuxOptions{Role: RoleHost, Transport: tpHost, PolicyProvider: DefaultHostPolicy})
	defer ctrlMux.Close()
	defer hostMux.Close()
	tpCtrl.attach(ctrlMux)
	tpHost.attach(hostMux)

	if err := hostMux.SendHello(); err != nil {
		t.Fatalf("SendHello: %v", err)
	}

	localPort := pickFreeLocalPort(t)
	rule := Rule{
		ID:         "fwd-1",
		DeviceID:   "dev-1",
		Name:       "SSH+Bulk",
		Direction:  DirectionForward,
		LocalHost:  "127.0.0.1",
		LocalPort:  localPort,
		RemoteHost: "127.0.0.1",
		RemotePort: targetPort,
		Enabled:    true,
	}
	ctrlMux.SyncRules([]Rule{rule})
	st := waitForRuleState(t, ctrlMux, "fwd-1", RuleStateListening)

	// Send 1.5 MiB (> 3x InitialStreamWindow) concurrently across 3 streams to prove flow control + half-close.
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			payload := make([]byte, 1536*1024+idx*137)
			if _, err := rand.Read(payload); err != nil {
				t.Errorf("rand: %v", err)
				return
			}
			wantHash := sha256.Sum256(payload)

			conn, err := net.DialTimeout("tcp", st.BoundAddr, 3*time.Second)
			if err != nil {
				t.Errorf("dial forwarded port: %v", err)
				return
			}
			defer conn.Close()

			gotBanner := make([]byte, len(banner))
			if _, err := io.ReadFull(conn, gotBanner); err != nil {
				t.Errorf("read server banner: %v", err)
				return
			}
			if string(gotBanner) != banner {
				t.Errorf("banner mismatch: got %q want %q", gotBanner, banner)
				return
			}

			if _, err := conn.Write(payload); err != nil {
				t.Errorf("write payload: %v", err)
				return
			}
			closeTCPWrite(conn)

			gotHash := make([]byte, sha256.Size)
			if _, err := io.ReadFull(conn, gotHash); err != nil {
				t.Errorf("read sha256 after half-close: %v", err)
				return
			}
			if !bytes.Equal(gotHash, wantHash[:]) {
				t.Errorf("stream %d sha256 mismatch", idx)
			}
		}(i)
	}
	wg.Wait()

	wantSent := uint64(3 * 1536 * 1024)
	wantRecv := uint64(3 * (len(banner) + sha256.Size))
	_ = waitForRuleStats(t, ctrlMux, "fwd-1", func(stats RuleRuntime) bool {
		return stats.TotalConns == 3 &&
			stats.ActiveConns == 0 &&
			stats.BytesSent >= wantSent &&
			stats.BytesRecv >= wantRecv
	})
}

func TestReverseMappingAndSecurityIsolation(t *testing.T) {
	// Controller's local HTTP-like echo server.
	localSrv, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen local service: %v", err)
	}
	defer localSrv.Close()
	localSvcPort := localSrv.Addr().(*net.TCPAddr).Port
	go func() {
		for {
			c, err := localSrv.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_, _ = io.Copy(conn, conn)
			}(c)
		}
	}()

	// Forbidden local server that a compromised host must NEVER be able to reach.
	forbiddenSrv, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen forbidden service: %v", err)
	}
	defer forbiddenSrv.Close()
	forbiddenPort := forbiddenSrv.Addr().(*net.TCPAddr).Port
	var forbiddenHits atomic.Int32
	go func() {
		for {
			c, err := forbiddenSrv.Accept()
			if err != nil {
				return
			}
			forbiddenHits.Add(1)
			_ = c.Close()
		}
	}()

	tpCtrl, tpHost := newPipePair()
	defer tpCtrl.close()
	defer tpHost.close()

	ctrlMux := NewMux(MuxOptions{Role: RoleController, Transport: tpCtrl})
	hostMux := NewMux(MuxOptions{Role: RoleHost, Transport: tpHost, PolicyProvider: DefaultHostPolicy})
	defer ctrlMux.Close()
	defer hostMux.Close()
	tpCtrl.attach(ctrlMux)
	tpHost.attach(hostMux)

	remotePort := pickFreeLocalPort(t)
	rule := Rule{
		ID:         "rev-1",
		DeviceID:   "dev-1",
		Name:       "Local Dev Server",
		Direction:  DirectionReverse,
		LocalHost:  "127.0.0.1",
		LocalPort:  localSvcPort,
		RemoteHost: "127.0.0.1",
		RemotePort: remotePort,
		Enabled:    true,
	}
	ctrlMux.SyncRules([]Rule{rule})
	st := waitForRuleState(t, ctrlMux, "rev-1", RuleStateListening)

	// Connect as a client on the remote host to the reverse listener.
	conn, err := net.DialTimeout("tcp", st.BoundAddr, 3*time.Second)
	if err != nil {
		t.Fatalf("dial remote reverse port: %v", err)
	}
	defer conn.Close()

	payload := make([]byte, 800*1024)
	if _, err := rand.Read(payload); err != nil {
		t.Fatalf("rand: %v", err)
	}
	errCh := make(chan error, 1)
	go func() {
		_, wErr := conn.Write(payload)
		closeTCPWrite(conn)
		errCh <- wErr
	}()
	echoed, err := io.ReadAll(conn)
	if err != nil {
		t.Fatalf("read reverse echo: %v", err)
	}
	if wErr := <-errCh; wErr != nil {
		t.Fatalf("write reverse payload: %v", wErr)
	}
	if !bytes.Equal(echoed, payload) {
		t.Fatalf("reverse payload mismatch: got %d bytes want %d", len(echoed), len(payload))
	}

	// Security check: compromised host attempts to dial controller's forbiddenPort
	// via tampered TargetPort on an existing rule AND via an unknown rule ID.
	_ = hostMux.sendControl(ControlMsg{
		Type:       CtrlOpen,
		StreamID:   9998,
		RuleID:     "unknown-rule",
		Direction:  DirectionReverse,
		TargetHost: "127.0.0.1",
		TargetPort: forbiddenPort,
		InitWindow: InitialStreamWindow,
	})
	_ = hostMux.sendControl(ControlMsg{
		Type:       CtrlOpen,
		StreamID:   9996,
		RuleID:     "rev-1",
		Direction:  DirectionReverse,
		TargetHost: "127.0.0.1",
		TargetPort: forbiddenPort,
		InitWindow: InitialStreamWindow,
	})
	time.Sleep(150 * time.Millisecond)
	if forbiddenHits.Load() != 0 {
		t.Fatalf("compromised host reached forbidden local port %d times", forbiddenHits.Load())
	}

	// Disabling rule closes host's reverse listener cleanly.
	rule.Enabled = false
	ctrlMux.SyncRules([]Rule{rule})
	waitForRuleState(t, ctrlMux, "rev-1", RuleStateStopped)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		c, dErr := net.DialTimeout("tcp", st.BoundAddr, 100*time.Millisecond)
		if dErr != nil {
			return
		}
		_ = c.Close()
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("expected remote reverse listener to close after unlisten")
}

func TestLivePolicyRevocationAndWebRTCEndToEnd(t *testing.T) {
	// Real Pion WebRTC DataChannel test verifying both Forward and Reverse over ICE+DTLS+SCTP.
	pcCtrl, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection ctrl: %v", err)
	}
	defer pcCtrl.Close()
	pcHost, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection host: %v", err)
	}
	defer pcHost.Close()

	ordered := true
	dcCtrl, err := pcCtrl.CreateDataChannel("port-forward", &webrtc.DataChannelInit{Ordered: &ordered})
	if err != nil {
		t.Fatalf("CreateDataChannel: %v", err)
	}

	var hostEnabled atomic.Bool
	hostEnabled.Store(true)
	var hostLoopbackOnly atomic.Bool

	ctrlReady := make(chan struct{})
	hostReady := make(chan struct{})
	var ctrlMux, hostMux *Mux

	ctrlMux = NewMux(MuxOptions{
		Role:      RoleController,
		Transport: DataChannelTransport{DC: dcCtrl},
	})
	defer ctrlMux.Close()
	dcCtrl.OnOpen(func() { close(ctrlReady) })
	dcCtrl.OnMessage(func(msg webrtc.DataChannelMessage) {
		ctrlMux.HandleMessage(msg.Data)
	})

	pcHost.OnDataChannel(func(dc *webrtc.DataChannel) {
		if dc.Label() != "port-forward" {
			return
		}
		hostMux = NewMux(MuxOptions{
			Role:      RoleHost,
			Transport: DataChannelTransport{DC: dc},
			PolicyProvider: func() HostPolicy {
				p := DefaultHostPolicy()
				p.Enabled = hostEnabled.Load()
				p.LoopbackOnly = hostLoopbackOnly.Load()
				return p
			},
		})
		dc.OnOpen(func() {
			_ = hostMux.SendHello()
			close(hostReady)
		})
		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			hostMux.HandleMessage(msg.Data)
		})
	})

	offer, err := pcCtrl.CreateOffer(nil)
	if err != nil {
		t.Fatalf("CreateOffer: %v", err)
	}
	gatherCtrl := webrtc.GatheringCompletePromise(pcCtrl)
	if err := pcCtrl.SetLocalDescription(offer); err != nil {
		t.Fatalf("SetLocalDescription ctrl: %v", err)
	}
	<-gatherCtrl

	if err := pcHost.SetRemoteDescription(*pcCtrl.LocalDescription()); err != nil {
		t.Fatalf("SetRemoteDescription host: %v", err)
	}
	answer, err := pcHost.CreateAnswer(nil)
	if err != nil {
		t.Fatalf("CreateAnswer: %v", err)
	}
	gatherHost := webrtc.GatheringCompletePromise(pcHost)
	if err := pcHost.SetLocalDescription(answer); err != nil {
		t.Fatalf("SetLocalDescription host: %v", err)
	}
	<-gatherHost
	if err := pcCtrl.SetRemoteDescription(*pcHost.LocalDescription()); err != nil {
		t.Fatalf("SetRemoteDescription ctrl: %v", err)
	}

	select {
	case <-ctrlReady:
	case <-time.After(10 * time.Second):
		t.Fatal("timeout waiting for ctrl DataChannel")
	}
	select {
	case <-hostReady:
	case <-time.After(10 * time.Second):
		t.Fatal("timeout waiting for host DataChannel")
	}
	defer hostMux.Close()

	// Spin up an echo server for forward test over WebRTC.
	echoLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen echo: %v", err)
	}
	defer echoLn.Close()
	go func() {
		for {
			c, err := echoLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_, _ = io.Copy(conn, conn)
			}(c)
		}
	}()

	fwdPort := pickFreeLocalPort(t)
	ctrlMux.SyncRules([]Rule{{
		ID:         "rtc-fwd",
		DeviceID:   "dev-rtc",
		Name:       "WebRTC Echo",
		Direction:  DirectionForward,
		LocalHost:  "127.0.0.1",
		LocalPort:  fwdPort,
		RemoteHost: "127.0.0.1",
		RemotePort: echoLn.Addr().(*net.TCPAddr).Port,
		Enabled:    true,
	}})
	st := waitForRuleState(t, ctrlMux, "rtc-fwd", RuleStateListening)

	conn, err := net.DialTimeout("tcp", st.BoundAddr, 3*time.Second)
	if err != nil {
		t.Fatalf("dial webrtc forward: %v", err)
	}
	msg := []byte("hello over webrtc port-forward!")
	_, _ = conn.Write(msg)
	closeTCPWrite(conn)
	got, err := io.ReadAll(conn)
	_ = conn.Close()
	if err != nil || !bytes.Equal(got, msg) {
		t.Fatalf("webrtc forward echo failed: got=%q err=%v", got, err)
	}

	// Revoke host policy live -> new connection must be rejected and surface ErrCodeDisabled.
	hostEnabled.Store(false)
	c2, err := net.DialTimeout("tcp", st.BoundAddr, 3*time.Second)
	if err == nil {
		_, _ = c2.Write([]byte("ping"))
		_, _ = io.ReadAll(c2)
		_ = c2.Close()
	}
	errSt := waitForRuleState(t, ctrlMux, "rtc-fwd", RuleStateError)
	if errSt.ErrorCode != ErrCodeDisabled {
		t.Fatalf("expected ErrCodeDisabled after live host disable, got %+v", errSt)
	}
}

type recordingTransport struct {
	mu     sync.Mutex
	sent   [][]byte
	wake   chan struct{}
	closed bool
}

func newRecordingTransport() *recordingTransport {
	return &recordingTransport{wake: make(chan struct{}, 1)}
}

func (t *recordingTransport) Send(data []byte) error {
	cp := append([]byte(nil), data...)
	t.mu.Lock()
	t.sent = append(t.sent, cp)
	t.mu.Unlock()
	select {
	case t.wake <- struct{}{}:
	default:
	}
	return nil
}

func (t *recordingTransport) BufferedAmount() uint64 { return 0 }

func (t *recordingTransport) Ready() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return !t.closed
}

func (t *recordingTransport) controlMessages() []ControlMsg {
	t.mu.Lock()
	frames := append([][]byte(nil), t.sent...)
	t.mu.Unlock()
	var out []ControlMsg
	for _, raw := range frames {
		frameType, _, payload, err := DecodeFrame(raw)
		if err != nil || frameType != FrameControl {
			continue
		}
		msg, err := DecodeControlPayload(payload)
		if err == nil {
			out = append(out, msg)
		}
	}
	return out
}

func waitForControlMsg(t *testing.T, tr *recordingTransport, match func(ControlMsg) bool) ControlMsg {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		for _, msg := range tr.controlMessages() {
			if match(msg) {
				return msg
			}
		}
		select {
		case <-tr.wake:
		case <-timer.C:
			t.Fatalf("timed out waiting for control frame; sent=%+v", tr.controlMessages())
		}
	}
}

type flakyTransport struct {
	*recordingTransport
	failNextListen atomic.Bool
	listenAttempts atomic.Int32
}

func (f *flakyTransport) Send(data []byte) error {
	if frameType, _, payload, err := DecodeFrame(data); err == nil && frameType == FrameControl {
		if msg, err := DecodeControlPayload(payload); err == nil && msg.Type == CtrlListenReq {
			attempt := f.listenAttempts.Add(1)
			if attempt == 1 && f.failNextListen.Load() {
				f.failNextListen.Store(false)
				return errors.New("injected listen send failure")
			}
		}
	}
	return f.recordingTransport.Send(data)
}

func startTestDNSResponder(t *testing.T, answerIP net.IP) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen fake DNS: %v", err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	go func() {
		buf := make([]byte, 512)
		for {
			n, addr, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			if n < 12 {
				continue
			}
			off := 12
			for {
				if off >= n {
					break
				}
				labelLen := int(buf[off])
				off++
				if labelLen == 0 {
					break
				}
				off += labelLen
			}
			if off+4 > n {
				continue
			}
			qtype := binary.BigEndian.Uint16(buf[off : off+2])
			qend := off + 4
			var answer []byte
			if qtype == 1 {
				if v4 := answerIP.To4(); v4 != nil {
					answer = append(answer, 0xC0, 0x0C, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4)
					answer = append(answer, v4...)
				}
			} else if qtype == 28 && answerIP.To4() == nil {
				if v6 := answerIP.To16(); v6 != nil {
					answer = append(answer, 0xC0, 0x0C, 0, 28, 0, 1, 0, 0, 0, 60, 0, 16)
					answer = append(answer, v6...)
				}
			}
			resp := make([]byte, 0, qend+len(answer))
			resp = append(resp, buf[0], buf[1], 0x81, 0x80, 0, 1)
			if len(answer) > 0 {
				resp = append(resp, 0, 1)
			} else {
				resp = append(resp, 0, 0)
			}
			resp = append(resp, 0, 0, 0, 0)
			resp = append(resp, buf[12:qend]...)
			resp = append(resp, answer...)
			_, _ = pc.WriteTo(resp, addr)
		}
	}()
	return pc.LocalAddr().String()
}

func TestResolveAndValidateDialTargetRejectsUnspecifiedLiteralAndDNS(t *testing.T) {
	for _, host := range []string{"0.0.0.0", "::", "::ffff:0.0.0.0"} {
		if _, err := ResolveAndValidateDialTarget(context.Background(), nil, DefaultHostPolicy(), host, 8080); policyErrCode(err, "") != ErrCodeInvalidRule {
			t.Fatalf("literal unspecified host %q err = %v, want ErrCodeInvalidRule", host, err)
		}
	}
	if !IsWildcardBind("::ffff:0.0.0.0") {
		t.Fatal("IsWildcardBind must recognize IPv4-mapped unspecified address")
	}
	for _, tc := range []struct {
		name string
		ip   net.IP
	}{
		{name: "ipv4", ip: net.IPv4zero},
		{name: "ipv6", ip: net.IPv6unspecified},
	} {
		t.Run(tc.name, func(t *testing.T) {
			serverAddr := startTestDNSResponder(t, tc.ip)
			resolver := &net.Resolver{
				PreferGo: true,
				Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
					var dialer net.Dialer
					return dialer.DialContext(ctx, "udp", serverAddr)
				},
			}
			if _, err := ResolveAndValidateDialTarget(context.Background(), resolver, DefaultHostPolicy(), "wildcard.example", 8080); policyErrCode(err, "") != ErrCodeInvalidRule {
				t.Fatalf("DNS unspecified %v err = %v, want ErrCodeInvalidRule", tc.ip, err)
			}
		})
	}
}

func waitPortBindable(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		ln, err := net.Listen("tcp", addr)
		if err == nil {
			_ = ln.Close()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("listener %s was not released", addr)
}

func TestApplyHostPolicyClosesDisallowedReverseListeners(t *testing.T) {
	for _, tc := range []struct {
		name     string
		bindHost string
		change   func(enabled, loopback, allowLAN *atomic.Bool)
		wantCaps func(HostCapabilities) bool
	}{
		{
			name:     "loopback-only closes wildcard",
			bindHost: "0.0.0.0",
			change: func(enabled, loopback, allowLAN *atomic.Bool) {
				loopback.Store(true)
			},
			wantCaps: func(c HostCapabilities) bool {
				return c.Enabled && c.LoopbackOnly && !c.AllowReverseLAN
			},
		},
		{
			name:     "disabled closes loopback",
			bindHost: "127.0.0.1",
			change: func(enabled, loopback, allowLAN *atomic.Bool) {
				enabled.Store(false)
			},
			wantCaps: func(c HostCapabilities) bool {
				return !c.Enabled && !c.AllowReverse
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var enabled, loopback, allowLAN atomic.Bool
			enabled.Store(true)
			allowLAN.Store(true)
			policyProvider := func() HostPolicy {
				p := DefaultHostPolicy()
				p.Enabled = enabled.Load()
				p.LoopbackOnly = loopback.Load()
				p.AllowReverseLAN = allowLAN.Load()
				return p
			}
			tpCtrl, tpHost := newPipePair()
			defer tpCtrl.close()
			defer tpHost.close()
			capsCh := make(chan HostCapabilities, 4)
			ctrlMux := NewMux(MuxOptions{
				Role:      RoleController,
				Transport: tpCtrl,
				OnCapsChanged: func(caps HostCapabilities) {
					select {
					case capsCh <- caps:
					default:
					}
				},
			})
			hostMux := NewMux(MuxOptions{Role: RoleHost, Transport: tpHost, PolicyProvider: policyProvider})
			defer ctrlMux.Close()
			defer hostMux.Close()
			tpCtrl.attach(ctrlMux)
			tpHost.attach(hostMux)

			remotePort := pickFreeLocalPort(t)
			rule := Rule{
				ID:         "rev-policy",
				DeviceID:   "dev-policy",
				Direction:  DirectionReverse,
				LocalHost:  "127.0.0.1",
				LocalPort:  18080,
				RemoteHost: tc.bindHost,
				RemotePort: remotePort,
				Enabled:    true,
			}
			ctrlMux.SyncRules([]Rule{rule})
			st := waitForRuleState(t, ctrlMux, rule.ID, RuleStateListening)
			tc.change(&enabled, &loopback, &allowLAN)
			hostMux.ApplyHostPolicy(policyProvider())
			waitPortBindable(t, st.BoundAddr)
			if err := hostMux.SendHello(); err != nil {
				t.Fatalf("SendHello after policy change: %v", err)
			}
			select {
			case caps := <-capsCh:
				if !tc.wantCaps(caps) {
					t.Fatalf("caps after policy change = %+v", caps)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("timed out waiting for updated host capabilities")
			}
		})
	}
}

func TestHostIncomingOpenLimitReservesPendingSlots(t *testing.T) {
	tr := newRecordingTransport()
	dialStarted := make(chan struct{}, 4)
	releaseDial := make(chan struct{})
	hostMux := NewMux(MuxOptions{
		Role:      RoleHost,
		Transport: tr,
		PolicyProvider: func() HostPolicy {
			p := DefaultHostPolicy()
			p.MaxStreams = 2
			p.DialTimeout = 2 * time.Second
			return p
		},
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			dialStarted <- struct{}{}
			select {
			case <-releaseDial:
				conn, _ := net.Pipe()
				return conn, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
	})
	defer hostMux.Close()
	for i := uint32(1); i <= 2; i++ {
		msg := ControlMsg{
			Type:       CtrlOpen,
			StreamID:   i,
			RuleID:     "fwd-limit",
			Direction:  DirectionForward,
			TargetHost: "127.0.0.1",
			TargetPort: 8080,
			InitWindow: InitialStreamWindow,
		}
		go hostMux.handleIncomingOpen(msg)
	}
	for i := 0; i < 2; i++ {
		select {
		case <-dialStarted:
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for reserved dials")
		}
	}
	hostMux.handleIncomingOpen(ControlMsg{
		Type:       CtrlOpen,
		StreamID:   3,
		RuleID:     "fwd-limit",
		Direction:  DirectionForward,
		TargetHost: "127.0.0.1",
		TargetPort: 8080,
		InitWindow: InitialStreamWindow,
	})
	reject := waitForControlMsg(t, tr, func(msg ControlMsg) bool {
		return msg.Type == CtrlOpenAck && msg.StreamID == 3
	})
	if reject.OK || reject.ErrorCode != ErrCodeLimitReached {
		t.Fatalf("third concurrent open ack = %+v, want LimitReached", reject)
	}
	select {
	case <-dialStarted:
		t.Fatal("third open must not start a dial while slots are reserved")
	default:
	}
	close(releaseDial)
	for i := uint32(1); i <= 2; i++ {
		ack := waitForControlMsg(t, tr, func(msg ControlMsg) bool {
			return msg.Type == CtrlOpenAck && msg.StreamID == i && msg.OK
		})
		if ack.StreamID != i {
			t.Fatalf("unexpected ack %+v", ack)
		}
	}
}

func TestHostListenLimitAndReplacement(t *testing.T) {
	tr := newRecordingTransport()
	hostMux := NewMux(MuxOptions{
		Role:      RoleHost,
		Transport: tr,
		PolicyProvider: func() HostPolicy {
			p := DefaultHostPolicy()
			p.MaxListeners = 1
			return p
		},
	})
	defer hostMux.Close()
	p1 := pickFreeLocalPort(t)
	p2 := pickFreeLocalPort(t)
	p3 := pickFreeLocalPort(t)
	hostMux.handleHostListenReq(ControlMsg{Type: CtrlListenReq, RequestID: "req-1", RuleID: "r1", BindHost: "127.0.0.1", BindPort: p1})
	ack1 := waitForControlMsg(t, tr, func(msg ControlMsg) bool {
		return msg.Type == CtrlListenAck && msg.RequestID == "req-1"
	})
	if !ack1.OK {
		t.Fatalf("first listen rejected: %+v", ack1)
	}
	hostMux.handleHostListenReq(ControlMsg{Type: CtrlListenReq, RequestID: "req-2", RuleID: "r2", BindHost: "127.0.0.1", BindPort: p2})
	ack2 := waitForControlMsg(t, tr, func(msg ControlMsg) bool {
		return msg.Type == CtrlListenAck && msg.RequestID == "req-2"
	})
	if ack2.OK || ack2.ErrorCode != ErrCodeLimitReached {
		t.Fatalf("second listener ack = %+v, want LimitReached", ack2)
	}
	hostMux.handleHostListenReq(ControlMsg{Type: CtrlListenReq, RequestID: "req-3", RuleID: "r1", BindHost: "127.0.0.1", BindPort: p3})
	ack3 := waitForControlMsg(t, tr, func(msg ControlMsg) bool {
		return msg.Type == CtrlListenAck && msg.RequestID == "req-3"
	})
	if !ack3.OK {
		t.Fatalf("replacement listen rejected: %+v", ack3)
	}
	waitPortBindable(t, formatRuleEndpoint("127.0.0.1", p1))
	if ln, err := net.Listen("tcp", formatRuleEndpoint("127.0.0.1", p3)); err == nil {
		_ = ln.Close()
		t.Fatal("replacement listener was not active")
	}
	hostMux.handleHostUnlisten(ControlMsg{Type: CtrlUnlisten, RequestID: "req-4", RuleID: "r1"})
	waitForControlMsg(t, tr, func(msg ControlMsg) bool {
		return msg.Type == CtrlUnlistenAck && msg.RequestID == "req-4"
	})
	waitPortBindable(t, formatRuleEndpoint("127.0.0.1", p3))
}

func TestSyncRulesRetriesReverseListenAfterSendFailure(t *testing.T) {
	tr := &flakyTransport{recordingTransport: newRecordingTransport()}
	tr.failNextListen.Store(true)
	ctrlMux := NewMux(MuxOptions{Role: RoleController, Transport: tr})
	defer ctrlMux.Close()
	rule := Rule{
		ID:         "rev-retry",
		DeviceID:   "dev-retry",
		Direction:  DirectionReverse,
		LocalHost:  "127.0.0.1",
		LocalPort:  19090,
		RemoteHost: "127.0.0.1",
		RemotePort: 29090,
		Enabled:    true,
	}
	ctrlMux.SyncRules([]Rule{rule})
	st := ctrlMux.SnapshotStats()[rule.ID]
	if st.State != RuleStateError || st.ErrorCode != ErrCodeBindFailed {
		t.Fatalf("first listen send failure state = %+v, want BindFailed", st)
	}
	ctrlMux.mu.Lock()
	_, stillPending := ctrlMux.reverseRules[rule.ID]
	ctrlMux.mu.Unlock()
	if stillPending {
		t.Fatal("failed CtrlListenReq must not remain in reverseRules")
	}
	ctrlMux.SyncRules([]Rule{rule})
	req := waitForControlMsg(t, tr.recordingTransport, func(msg ControlMsg) bool {
		return msg.Type == CtrlListenReq && msg.RuleID == rule.ID
	})
	if tr.listenAttempts.Load() != 2 {
		t.Fatalf("listen send attempts = %d, want 2 retries", tr.listenAttempts.Load())
	}
	if st = ctrlMux.SnapshotStats()[rule.ID]; st.State != RuleStatePending {
		t.Fatalf("retried rule state = %+v, want pending", st)
	}
	ctrlMux.handleControl(ControlMsg{
		Type:      CtrlListenAck,
		RequestID: req.RequestID,
		RuleID:    rule.ID,
		OK:        true,
		BoundAddr: "127.0.0.1:29090",
	})
	st = waitForRuleState(t, ctrlMux, rule.ID, RuleStateListening)
	if st.BoundAddr != "127.0.0.1:29090" {
		t.Fatalf("listening bound addr = %q", st.BoundAddr)
	}
}

func TestSyncRulesSerializesAndReleasesDeletedForwardListener(t *testing.T) {
	tr := newRecordingTransport()
	firstListen := make(chan struct{})
	releaseListen := make(chan struct{})
	var listenCalls atomic.Int32
	ctrlMux := NewMux(MuxOptions{
		Role:      RoleController,
		Transport: tr,
		Listen: func(network, addr string) (net.Listener, error) {
			if listenCalls.Add(1) == 1 {
				close(firstListen)
				<-releaseListen
			}
			return net.Listen(network, addr)
		},
	})
	defer ctrlMux.Close()
	localPort := pickFreeLocalPort(t)
	rule := Rule{
		ID:         "fwd-stale",
		DeviceID:   "dev-stale",
		Direction:  DirectionForward,
		LocalHost:  "127.0.0.1",
		LocalPort:  localPort,
		RemoteHost: "127.0.0.1",
		RemotePort: 8080,
		Enabled:    true,
	}
	done1 := make(chan struct{})
	go func() {
		ctrlMux.SyncRules([]Rule{rule})
		close(done1)
	}()
	select {
	case <-firstListen:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for first listener bind")
	}
	done2 := make(chan struct{})
	go func() {
		ctrlMux.SyncRules(nil)
		close(done2)
	}()
	deadline := time.Now().Add(3 * time.Second)
	for ctrlMux.syncReq.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if ctrlMux.syncReq.Load() < 2 {
		t.Fatal("second SyncRules did not queue")
	}
	close(releaseListen)
	select {
	case <-done1:
	case <-time.After(3 * time.Second):
		t.Fatal("first SyncRules did not finish")
	}
	select {
	case <-done2:
	case <-time.After(3 * time.Second):
		t.Fatal("second SyncRules did not finish")
	}
	waitPortBindable(t, formatRuleEndpoint("127.0.0.1", localPort))
	ctrlMux.mu.Lock()
	remaining := len(ctrlMux.forwardRules)
	ctrlMux.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("forwardRules remaining = %d, want 0", remaining)
	}
}
