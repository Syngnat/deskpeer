package server

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/auth"
	dpclient "syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/store"
)

func TestWakeDeviceRelaysOverWebSocketAndEnforcesIsolation(t *testing.T) {
	env := newTestEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	c := dpclient.New(env.http.URL)
	if _, err := c.Login(ctx, "test@example.com", "correct-horse-battery-staple"); err != nil {
		t.Fatalf("login: %v", err)
	}

	// Create an offline target PC with MAC configured.
	pc, err := c.CreateDevice(ctx, "Home-WinPC", "windows", "pub-pc", store.DeviceRoleTarget)
	if err != nil {
		t.Fatalf("create target pc: %v", err)
	}
	mac := "aa-bb-cc-dd-ee-ff"
	pc, err = c.UpdateDevice(ctx, pc.ID, dpclient.DevicePatch{MACAddress: &mac})
	if err != nil {
		t.Fatalf("update target mac: %v", err)
	}

	// Create a dedicated wol_relay router device — must preserve role and have no device_code.
	router, err := c.CreateDevice(ctx, "iStoreOS-Router", "linux", "pub-router", store.DeviceRoleWoLRelay)
	if err != nil {
		t.Fatalf("create wol_relay: %v", err)
	}
	if router.Role != store.DeviceRoleWoLRelay {
		t.Fatalf("router role = %q, want %q", router.Role, store.DeviceRoleWoLRelay)
	}
	if router.DeviceCode != "" {
		t.Fatalf("wol_relay must not allocate device_code, got %q", router.DeviceCode)
	}

	// Without online relays, wake succeeds with relays_tried=0.
	noRelayResp, err := c.WakeDevice(ctx, pc.ID, dpclient.WakeDeviceRequest{})
	if err != nil {
		t.Fatalf("WakeDevice without relays: %v", err)
	}
	if noRelayResp.RelaysTried != 0 || noRelayResp.MACAddress != "AA:BB:CC:DD:EE:FF" {
		t.Fatalf("unexpected no-relay response: %+v", noRelayResp)
	}

	// Connect router over WS advertising CapabilityWoLRelay.
	routerWS, err := c.DialSignal(ctx)
	if err != nil {
		t.Fatalf("dial router ws: %v", err)
	}
	defer routerWS.Close()
	hello, err := protocol.NewEnvelope(protocol.TypeClientHello, "", router.ID, "", protocol.ClientHelloPayload{
		Platform:     "linux",
		DeviceName:   router.Name,
		Capabilities: []string{protocol.CapabilityWoLRelay},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := routerWS.Send(ctx, hello); err != nil {
		t.Fatalf("send router hello: %v", err)
	}

	// Wait until router is registered in hub.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(env.server.hub.onlineWoLRelays(env.user.ID, pc.ID)) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Router goroutine responds to wol.request with wol.result.
	gotReq := make(chan protocol.WoLRequestPayload, 1)
	go func() {
		for {
			recv, recvErr := routerWS.Receive(ctx)
			if recvErr != nil {
				return
			}
			if recv.Type != protocol.TypeWoLRequest {
				continue
			}
			var p protocol.WoLRequestPayload
			if err := recv.DecodePayload(&p); err != nil {
				return
			}
			gotReq <- p
			reply, _ := protocol.NewEnvelope(protocol.TypeWoLResult, "", router.ID, "", protocol.WoLResultPayload{
				RequestID:      p.RequestID,
				TargetDeviceID: p.TargetDeviceID,
				OK:             true,
				Method:         "l2+udp",
			})
			_ = routerWS.Send(ctx, reply)
			return
		}
	}()

	resp, err := c.WakeDevice(ctx, pc.ID, dpclient.WakeDeviceRequest{})
	if err != nil {
		t.Fatalf("WakeDevice with online router: %v", err)
	}
	if resp.RelaysTried != 1 || resp.RelaysSucceeded != 1 || len(resp.Results) != 1 {
		t.Fatalf("unexpected wake response: %+v", resp)
	}
	if resp.Results[0].RelayDeviceID != router.ID || resp.Results[0].RelayDeviceName != router.Name || !resp.Results[0].OK || resp.Results[0].Method != "l2+udp" {
		t.Fatalf("unexpected relay result: %+v", resp.Results[0])
	}
	select {
	case reqPayload := <-gotReq:
		if reqPayload.MACAddress != "AA:BB:CC:DD:EE:FF" || reqPayload.TargetDeviceID != pc.ID {
			t.Fatalf("unexpected dispatched WoLRequestPayload: %+v", reqPayload)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("router did not receive wol.request")
	}

	// Client-originated wol.request over WS must be rejected by server.
	spoof, _ := protocol.NewEnvelope(protocol.TypeWoLRequest, "", router.ID, pc.ID, protocol.WoLRequestPayload{
		RequestID:      "spoof-1",
		TargetDeviceID: pc.ID,
		MACAddress:     "AA:BB:CC:DD:EE:FF",
	})
	if err := routerWS.Send(ctx, spoof); err != nil {
		t.Fatalf("send spoof wol.request: %v", err)
	}
	errEnv, err := routerWS.Receive(ctx)
	if err != nil {
		t.Fatalf("expected error reply for spoofed wol.request: %v", err)
	}
	if errEnv.Type != protocol.TypeError {
		t.Fatalf("expected error envelope for client wol.request, got %q", errEnv.Type)
	}

	// Invalid broadcast_addr (hostname SSRF attempt) must be rejected with 400.
	status, _ := env.request(http.MethodPost, "/api/v1/devices/"+pc.ID+"/wake", c.AccessToken(), wakeDeviceRequest{
		BroadcastAddr: "evil.example.com:9",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("hostname broadcast_addr status = %d, want 400", status)
	}

	// Another user cannot wake this device (404).
	otherHash, err := auth.HashPassword("other-user-password-123")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.store.CreateUser(ctx, "other@example.com", otherHash, "user"); err != nil {
		t.Fatal(err)
	}
	otherClient := dpclient.New(env.http.URL)
	if _, err := otherClient.Login(ctx, "other@example.com", "other-user-password-123"); err != nil {
		t.Fatal(err)
	}
	status, body := env.request(http.MethodPost, "/api/v1/devices/"+pc.ID+"/wake", otherClient.AccessToken(), nil)
	if status != http.StatusNotFound {
		t.Fatalf("cross-account wake status = %d body=%s, want 404", status, string(body))
	}

	// Empty body works when MAC is stored, and missing MAC returns 400.
	noMacPC, err := c.CreateDevice(ctx, "NoMac-PC", "windows", "pub-nomac", store.DeviceRoleTarget)
	if err != nil {
		t.Fatal(err)
	}
	status, body = env.request(http.MethodPost, "/api/v1/devices/"+noMacPC.ID+"/wake", c.AccessToken(), nil)
	if status != http.StatusBadRequest {
		t.Fatalf("missing MAC status = %d body=%s, want 400", status, string(body))
	}
	var errResp struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &errResp)
	if errResp.Error.Code != "missing_mac_address" {
		t.Fatalf("missing MAC error code = %q (body=%s), want missing_mac_address", errResp.Error.Code, string(body))
	}
}

func TestWakeDevicePrioritizesDedicatedGatewaysExcludesSelfAndReportsDiagnostics(t *testing.T) {
	env := newTestEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	c := dpclient.New(env.http.URL)
	if _, err := c.Login(ctx, "test@example.com", "correct-horse-battery-staple"); err != nil {
		t.Fatalf("login: %v", err)
	}

	// Target PC currently bound to wireless MAC while a wired NIC candidate exists.
	pc, err := c.CreateDevice(ctx, "Home-WinPC", "windows", "pub-pc-2", store.DeviceRoleTarget)
	if err != nil {
		t.Fatal(err)
	}
	wifiMAC := "AC:DE:48:11:22:33"
	cands := []dpclient.DeviceMACCandidate{
		{MAC: "70:85:C2:11:22:33", Interface: "以太网", IPv4: "192.168.1.10", Wired: true, Primary: false},
		{MAC: wifiMAC, Interface: "WLAN", IPv4: "192.168.1.20", Wired: false, Primary: true},
	}
	if _, err := c.UpdateDevice(ctx, pc.ID, dpclient.DevicePatch{
		MACAddress:    &wifiMAC,
		MACCandidates: &cands,
	}); err != nil {
		t.Fatalf("update target mac_candidates: %v", err)
	}

	// Create two dedicated wol_relay gateways (one online, one offline) + one online peer PC.
	routerOnline, err := c.CreateDevice(ctx, "Router-Online", "linux", "pub-r-on", store.DeviceRoleWoLRelay)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateDevice(ctx, "Router-Offline", "linux", "pub-r-off", store.DeviceRoleWoLRelay); err != nil {
		t.Fatal(err)
	}
	peerPC, err := c.CreateDevice(ctx, "Mac-Peer", "darwin", "pub-peer", store.DeviceRoleTarget)
	if err != nil {
		t.Fatal(err)
	}

	connectRelay := func(dev dpclient.Device) *dpclient.SignalConn {
		t.Helper()
		ws, err := c.DialSignal(ctx)
		if err != nil {
			t.Fatalf("dial %s: %v", dev.Name, err)
		}
		hello, err := protocol.NewEnvelope(protocol.TypeClientHello, "", dev.ID, "", protocol.ClientHelloPayload{
			Platform:     dev.Platform,
			DeviceName:   dev.Name,
			Capabilities: []string{protocol.CapabilityWoLRelay},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := ws.Send(ctx, hello); err != nil {
			t.Fatalf("hello %s: %v", dev.Name, err)
		}
		return ws
	}

	routerWS := connectRelay(routerOnline)
	peerWS := connectRelay(peerPC)
	defer peerWS.Close()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(env.server.hub.onlineWoLRelays(env.user.ID, pc.ID)) >= 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	peerGotReq := make(chan bool, 1)
	go func() {
		for {
			recv, err := peerWS.Receive(ctx)
			if err != nil {
				return
			}
			if recv.Type != protocol.TypeWoLRequest {
				continue
			}
			var p protocol.WoLRequestPayload
			_ = recv.DecodePayload(&p)
			select {
			case peerGotReq <- true:
			default:
			}
			reply, _ := protocol.NewEnvelope(protocol.TypeWoLResult, "", peerPC.ID, "", protocol.WoLResultPayload{
				RequestID:      p.RequestID,
				TargetDeviceID: p.TargetDeviceID,
				OK:             true,
				Method:         "udp",
			})
			_ = peerWS.Send(ctx, reply)
		}
	}()

	go func() {
		for {
			recv, err := routerWS.Receive(ctx)
			if err != nil {
				return
			}
			if recv.Type != protocol.TypeWoLRequest {
				continue
			}
			var p protocol.WoLRequestPayload
			_ = recv.DecodePayload(&p)
			reply, _ := protocol.NewEnvelope(protocol.TypeWoLResult, "", routerOnline.ID, "", protocol.WoLResultPayload{
				RequestID:      p.RequestID,
				TargetDeviceID: p.TargetDeviceID,
				OK:             true,
				Method:         "l2+udp",
			})
			_ = routerWS.Send(ctx, reply)
			return
		}
	}()

	// 1. With an online dedicated wol_relay, server MUST prioritize it over peerPC and report diagnostics.
	resp, err := c.WakeDeviceWithLocalID(ctx, pc.ID, peerPC.ID, dpclient.WakeDeviceRequest{})
	if err != nil {
		t.Fatalf("WakeDeviceWithLocalID: %v", err)
	}
	if resp.RelaysTried != 1 || resp.RelaysSucceeded != 1 || len(resp.Results) != 1 {
		t.Fatalf("expected only dedicated gateway tried, got %+v", resp)
	}
	if resp.Results[0].RelayDeviceID != routerOnline.ID || resp.Results[0].RelayRole != store.DeviceRoleWoLRelay {
		t.Fatalf("expected Router-Online with wol_relay role, got %+v", resp.Results[0])
	}
	if len(resp.OfflineGateways) != 1 || resp.OfflineGateways[0] != "Router-Offline" {
		t.Fatalf("expected OfflineGateways=[Router-Offline], got %v", resp.OfflineGateways)
	}
	if resp.TargetMACWired == nil || *resp.TargetMACWired || resp.WiredMACAvailable != "70:85:C2:11:22:33" {
		t.Fatalf("expected wireless MAC diagnostic with wired alternative, got wired=%v alt=%q", resp.TargetMACWired, resp.WiredMACAvailable)
	}
	select {
	case <-peerGotReq:
		t.Fatal("unrelated peer PC must NOT be fanned out to while a dedicated wol_relay gateway is online")
	case <-time.After(100 * time.Millisecond):
	}

	// 2. Disconnect dedicated gateway; caller passing X-DeskPeer-Local-Device-ID=peerPC.ID must NOT self-echo.
	routerWS.Close()
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(env.server.hub.onlineWoLRelays(env.user.ID, pc.ID)) == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	selfExcludedResp, err := c.WakeDeviceWithLocalID(ctx, pc.ID, peerPC.ID, dpclient.WakeDeviceRequest{})
	if err != nil {
		t.Fatalf("WakeDeviceWithLocalID(self excluded): %v", err)
	}
	if selfExcludedResp.RelaysTried != 0 || selfExcludedResp.RelaysSucceeded != 0 {
		t.Fatalf("expected 0 relays when only caller's own same-machine agent is online, got %+v", selfExcludedResp)
	}
	if len(selfExcludedResp.OfflineGateways) != 2 {
		t.Fatalf("expected both dedicated gateways listed as offline, got %v", selfExcludedResp.OfflineGateways)
	}

	// 3. Another controller (without peerPC local ID) can still fall back to peerPC.
	peerFallbackResp, err := c.WakeDeviceWithLocalID(ctx, pc.ID, "other-controller", dpclient.WakeDeviceRequest{})
	if err != nil {
		t.Fatalf("WakeDeviceWithLocalID(peer fallback): %v", err)
	}
	if peerFallbackResp.RelaysTried != 1 || peerFallbackResp.RelaysSucceeded != 1 || peerFallbackResp.Results[0].RelayRole != store.DeviceRoleTarget {
		t.Fatalf("expected fallback to peerPC with target role, got %+v", peerFallbackResp)
	}
}
