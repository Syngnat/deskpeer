package main

import (
	"bytes"
	"io"
	"net"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/portforward"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestPortForwardManagerReusesActiveDesktopSessionAndDisconnectsCleanly(t *testing.T) {
	t.Setenv("DESKPEER_PORT_FORWARDS_PATH", filepath.Join(t.TempDir(), "port-forwards.json"))

	// Create a real Pion WebRTC PeerConnection pair simulating an active desktop session.
	pcCtrl, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pcCtrl.Close()
	pcHost, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pcHost.Close()

	ordered := true
	dcCtrl, err := pcCtrl.CreateDataChannel(protocol.DataChannelPortForward, &webrtc.DataChannelInit{Ordered: &ordered})
	if err != nil {
		t.Fatal(err)
	}

	dcCtrlOpen := make(chan struct{})
	hostReady := make(chan struct{})
	var hostMux *portforward.Mux

	pcHost.OnDataChannel(func(dc *webrtc.DataChannel) {
		if dc.Label() != protocol.DataChannelPortForward {
			return
		}
		hostMux = portforward.NewMux(portforward.MuxOptions{
			Role:           portforward.RoleHost,
			Transport:      portforward.DataChannelTransport{DC: dc},
			PolicyProvider: portforward.DefaultHostPolicy,
		})
		dc.OnOpen(func() {
			_ = hostMux.SendHello()
			close(hostReady)
		})
		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			hostMux.HandleMessage(msg.Data)
		})
	})

	a := &app{
		user: client.User{ID: "user-1", Email: "owner@example.com"},
		devices: []client.Device{{
			ID:       "dev-host-1",
			Name:     "Office PC",
			Platform: "windows",
			Online:   true,
			Role:     "target",
		}},
	}
	cs := &controllerSession{
		app:            a,
		id:             "sess-desktop-1",
		targetID:       "dev-host-1",
		targetName:     "Office PC",
		targetPlatform: "windows",
		permissions:    protocol.AllPermissions(),
	}
	cs.channels.PortForward = dcCtrl
	cs.bindPortForwardChannel()
	prevOnOpen := dcCtrl.OnOpen
	_ = prevOnOpen
	// Wrap dcCtrl readiness wait without overwriting bindPortForwardChannel's OnMessage.
	go func() {
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if dcCtrl.ReadyState() == webrtc.DataChannelStateOpen {
				close(dcCtrlOpen)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	a.session = cs
	a.sessions = []*controllerSession{cs}

	// Complete SDP exchange.
	offer, err := pcCtrl.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	gCtrl := webrtc.GatheringCompletePromise(pcCtrl)
	if err := pcCtrl.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	<-gCtrl
	if err := pcHost.SetRemoteDescription(*pcCtrl.LocalDescription()); err != nil {
		t.Fatal(err)
	}
	answer, err := pcHost.CreateAnswer(nil)
	if err != nil {
		t.Fatal(err)
	}
	gHost := webrtc.GatheringCompletePromise(pcHost)
	if err := pcHost.SetLocalDescription(answer); err != nil {
		t.Fatal(err)
	}
	<-gHost
	if err := pcCtrl.SetRemoteDescription(*pcHost.LocalDescription()); err != nil {
		t.Fatal(err)
	}

	select {
	case <-dcCtrlOpen:
	case <-time.After(10 * time.Second):
		t.Fatal("timeout waiting for controller port-forward DataChannel")
	}
	select {
	case <-hostReady:
	case <-time.After(10 * time.Second):
		t.Fatal("timeout waiting for host port-forward DataChannel")
	}
	defer hostMux.Close()

	// Spin up an echo server representing a service on the remote host.
	echoLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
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

	// Pick a free local port.
	tmpLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	localPort := tmpLn.Addr().(*net.TCPAddr).Port
	_ = tmpLn.Close()

	mgr := a.ensurePortForwardManager()
	dev := a.devices[0]
	// Connect should reuse the active desktop session rather than dialing a new one.
	mgr.connectDevice(dev, false, false)

	snap := mgr.snapshotForDevice(dev.ID)
	if snap.State != pfTunnelConnected || snap.Mode != pfModeReused {
		t.Fatalf("expected reused connected tunnel, got %+v", snap)
	}

	// Save & enable a forward rule and verify real TCP data flows through the reused desktop session.
	err = mgr.saveRule(dev, portforward.Rule{
		ID:         "rule-mysql",
		DeviceID:   dev.ID,
		Name:       "Test Echo",
		Direction:  portforward.DirectionForward,
		LocalHost:  "127.0.0.1",
		LocalPort:  localPort,
		RemoteHost: "127.0.0.1",
		RemotePort: echoLn.Addr().(*net.TCPAddr).Port,
		Enabled:    true,
	})
	if err != nil {
		t.Fatalf("saveRule: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	var boundAddr string
	for time.Now().Before(deadline) {
		st := mgr.snapshotForDevice(dev.ID).RuleStats["rule-mysql"]
		if st.State == portforward.RuleStateListening && st.BoundAddr != "" {
			boundAddr = st.BoundAddr
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if boundAddr == "" {
		t.Fatalf("rule never reached listening state: %+v", mgr.snapshotForDevice(dev.ID))
	}

	conn, err := net.DialTimeout("tcp", boundAddr, 3*time.Second)
	if err != nil {
		t.Fatalf("dial forwarded port: %v", err)
	}
	want := []byte("reused-desktop-tunnel-payload")
	_, _ = conn.Write(want)
	if cw, ok := conn.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
	got, err := io.ReadAll(conn)
	_ = conn.Close()
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("reused tunnel echo failed: got=%q err=%v", got, err)
	}

	// Duplicate local port conflict must be rejected before persisting.
	err = mgr.saveRule(dev, portforward.Rule{
		ID:         "rule-conflict",
		DeviceID:   dev.ID,
		Name:       "Conflict",
		Direction:  portforward.DirectionForward,
		LocalHost:  "127.0.0.1",
		LocalPort:  localPort,
		RemoteHost: "127.0.0.1",
		RemotePort: 8080,
		Enabled:    true,
	})
	if err == nil {
		t.Fatal("expected local port conflict error")
	}

	// Disconnect port forwarding must NOT close the underlying desktop session.
	mgr.disconnectDevice(dev.ID)
	if cs.closed.Load() || cs.ended.Load() {
		t.Fatal("disconnecting reused port forward must not close the desktop session")
	}
	if got := mgr.snapshotForDevice(dev.ID).State; got != pfTunnelDisconnected {
		t.Fatalf("expected disconnected after disconnectDevice, got %q", got)
	}
}

func TestPortForwardModalOccludesNativeVideoAndPersistsHostPolicy(t *testing.T) {
	policyPath := filepath.Join(t.TempDir(), "host-policy.json")
	t.Setenv("DESKPEER_HOST_POLICY_PATH", policyPath)

	a := &app{}
	a.loadLocalHostPolicy()
	if !a.hostPortForwardEnabled || a.hostPortForwardLoopbackOnly {
		t.Fatalf("unexpected default host policy flags: enabled=%v loopbackOnly=%v", a.hostPortForwardEnabled, a.hostPortForwardLoopbackOnly)
	}
	a.setPersistentHostPortForwardEnabled(false)
	a.setPersistentHostPortForwardLoopbackOnly(true)

	pol, err := hostsession.LoadPolicy(policyPath)
	if err != nil {
		t.Fatal(err)
	}
	if pol.EffectivePortForwardEnabled() || !pol.PortForwardLoopbackOnly {
		t.Fatalf("persisted host policy mismatch: %#v", pol)
	}

	cs := &controllerSession{app: a}
	cs.activeTab.Store(true)
	cs.firstFrameReady.Store(true)
	if isVideoStageOccludedAtomicOnly(cs) {
		t.Fatal("video stage should not be occluded while port-forward modal is closed")
	}
	a.pfUI.openAtomic.Store(true)
	if !isVideoStageOccludedAtomicOnly(cs) {
		t.Fatal("video stage MUST be occluded while port-forward modal is open")
	}
	a.pfUI.openAtomic.Store(false)
}

func TestPortForwardModalGuardsSessionInputAndChrome(t *testing.T) {
	a := &app{}
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	dc, err := pc.CreateDataChannel("input", nil)
	if err != nil {
		t.Fatal(err)
	}
	cs := &controllerSession{
		app:         a,
		permissions: protocol.AllPermissions(),
		done:        make(chan struct{}),
	}
	cs.activeTab.Store(true)
	cs.firstFrameReady.Store(true)
	cs.sessionWinFocused.Store(true)
	cs.mu.Lock()
	cs.channels.Input = dc
	cs.inputReady = true
	cs.mu.Unlock()
	if !cs.canCaptureWinKey() {
		t.Fatal("baseline session should capture Win-key shortcuts")
	}
	if cs.hasOpenSessionPopover() {
		t.Fatal("baseline session should not report an open popover")
	}
	if !a.canHideFullscreenChrome(cs, false, true) {
		t.Fatal("baseline fullscreen chrome should be hideable")
	}

	a.pfUI.openAtomic.Store(true)
	if cs.canCaptureWinKey() {
		t.Fatal("port-forward modal must block Win-key capture")
	}
	if !cs.hasOpenSessionPopover() {
		t.Fatal("port-forward modal must count as an open session modal")
	}
	if a.canHideFullscreenChrome(cs, false, true) {
		t.Fatal("port-forward modal must keep fullscreen chrome visible")
	}
	if !a.fullscreenChromeKeepAlive(cs) {
		t.Fatal("port-forward modal must keep fullscreen chrome alive")
	}
	if !occlusionUIPart(cs) {
		t.Fatal("port-forward modal must occlude the native video presenter")
	}
	a.pfUI.openAtomic.Store(false)
}

func TestPortForwardManagerTunnelTeardownAndDuplicateGuard(t *testing.T) {
	a := &app{user: client.User{ID: "u-1"}}
	mgr := &portForwardManager{app: a, tunnels: make(map[string]*pfDeviceTunnel)}
	var cancelCalls, closeCalls atomic.Int32
	old := &pfDeviceTunnel{
		deviceID:        "dev-1",
		state:           pfTunnelConnecting,
		mode:            pfModeStandalone,
		cancelDial:      func() { cancelCalls.Add(1) },
		closeStandalone: func() { closeCalls.Add(1) },
	}
	mgr.tunnels["dev-1"] = old
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			mgr.teardownTunnel(old)
		}()
	}
	wg.Wait()
	if cancelCalls.Load() != 1 || closeCalls.Load() != 1 {
		t.Fatalf("teardown calls = cancel:%d close:%d, want 1/1", cancelCalls.Load(), closeCalls.Load())
	}
	mgr.startStandaloneTunnel(client.Device{ID: "dev-1", Online: true}, false)
	mgr.mu.Lock()
	got := mgr.tunnels["dev-1"]
	mgr.mu.Unlock()
	if got != old {
		t.Fatal("duplicate connecting tunnel replaced the existing standalone tunnel")
	}
	a.pfUI.open = true
	a.pfUI.openAtomic.Store(true)
	a.pfUI.modalOwner = "session:sess-1"
	a.closeAllPortForwards()
	if a.pfUI.open || a.pfUI.openAtomic.Load() || a.pfUI.modalOwner != "" {
		t.Fatal("closeAllPortForwards must clear modal open state and owner")
	}
	if gotOwner := a.sessionPortForwardOwner(&controllerSession{id: "sess-abc"}); gotOwner != "session:sess-abc" {
		t.Fatalf("sessionPortForwardOwner = %q", gotOwner)
	}
	if gotOwner := a.sessionPortForwardOwner(nil); gotOwner != "main" {
		t.Fatalf("sessionPortForwardOwner(nil) = %q, want main", gotOwner)
	}
}

func TestFinalizeStandaloneTunnelClearsMuxAndState(t *testing.T) {
	mgr := &portForwardManager{tunnels: make(map[string]*pfDeviceTunnel)}
	mux := portforward.NewMux(portforward.MuxOptions{Role: portforward.RoleController})
	tunnel := &pfDeviceTunnel{
		deviceID: "dev-fin",
		state:    pfTunnelConnected,
		mux:      mux,
	}
	mgr.tunnels[tunnel.deviceID] = tunnel
	got := mgr.finalizeStandaloneTunnel(tunnel.deviceID, tunnel, pfTunnelError, "channel closed", true)
	if got != mux || tunnel.mux != nil {
		t.Fatalf("finalize mux = %v tunnel.mux=%v, want cleared active mux", got != nil, tunnel.mux != nil)
	}
	if tunnel.state != pfTunnelError || tunnel.errText != "channel closed" {
		t.Fatalf("finalize state = %q err=%q", tunnel.state, tunnel.errText)
	}
	if got := mgr.finalizeStandaloneTunnel(tunnel.deviceID, tunnel, pfTunnelDisconnected, "", true); got != nil {
		t.Fatalf("second finalize mux = %v, want nil", got)
	}
	if tunnel.state != pfTunnelError {
		t.Fatalf("onlyIfActive finalize overwrote terminal error state to %q", tunnel.state)
	}
	mux.Close()
	if !mux.Closed() {
		t.Fatal("finalized mux must be closable")
	}
}

func TestPortForwardModalClosesWhenSessionTabSwitchesOrCloses(t *testing.T) {
	a := &app{client: client.New(defaultServerURL), appearance: appearanceLight}
	csA := &controllerSession{
		app:         a,
		id:          "sess-A",
		targetID:    "dev-A",
		targetName:  "Host A",
		permissions: protocol.AllPermissions(),
		done:        make(chan struct{}),
	}
	csB := &controllerSession{
		app:         a,
		id:          "sess-B",
		targetID:    "dev-B",
		targetName:  "Host B",
		permissions: protocol.AllPermissions(),
		done:        make(chan struct{}),
	}
	a.sessions = []*controllerSession{csA, csB}
	a.session = csA
	a.activeSessionID = csA.id
	csA.activeTab.Store(true)
	t.Cleanup(func() {
		csA.close()
		csB.close()
	})
	openModal := func(owner, deviceID string) {
		a.pfUI.open = true
		a.pfUI.openAtomic.Store(true)
		a.pfUI.modalOwner = owner
		a.pfUI.deviceID = deviceID
		a.pfUI.openDeviceID.Store(deviceID)
	}
	openModal("session:sess-A", "dev-A")
	a.activateSessionTab("sess-B")
	if a.pfUI.open || a.pfUI.openAtomic.Load() || a.pfUI.modalOwner != "" {
		t.Fatalf("switching away from owning session left modal open=%v atomic=%v owner=%q",
			a.pfUI.open, a.pfUI.openAtomic.Load(), a.pfUI.modalOwner)
	}
	openModal("session:sess-B", "dev-B")
	a.closeSessionTab("sess-B")
	if a.pfUI.open || a.pfUI.openAtomic.Load() || a.pfUI.modalOwner != "" {
		t.Fatalf("closing owning session tab left modal open=%v atomic=%v owner=%q",
			a.pfUI.open, a.pfUI.openAtomic.Load(), a.pfUI.modalOwner)
	}
}
