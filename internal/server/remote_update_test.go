package server

import (
	"context"
	"net/http"
	"testing"
	"time"

	dpclient "syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/store"
)

func TestRemoteHostUpdateVersionReportingDispatchBatchAndIsolation(t *testing.T) {
	env := newTestEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	owner := dpclient.New(env.http.URL)
	if _, err := owner.Login(ctx, "test@example.com", "correct-horse-battery-staple"); err != nil {
		t.Fatalf("owner login: %v", err)
	}
	other := dpclient.New(env.http.URL)
	if _, err := other.Register(ctx, "other@example.com", "correct-horse-battery-staple"); err != nil {
		t.Fatalf("other register: %v", err)
	}

	ctrl, err := owner.CreateDevice(ctx, "Mac-Controller", "darwin", "pub-ctrl", store.DeviceRoleController)
	if err != nil {
		t.Fatalf("create controller: %v", err)
	}
	hostOld, err := owner.CreateDevice(ctx, "Win-Old", "windows", "pub-old", store.DeviceRoleTarget)
	if err != nil {
		t.Fatalf("create hostOld: %v", err)
	}
	hostLatest, err := owner.CreateDevice(ctx, "Mac-Latest", "darwin", "pub-latest", store.DeviceRoleTarget)
	if err != nil {
		t.Fatalf("create hostLatest: %v", err)
	}
	hostLegacy, err := owner.CreateDevice(ctx, "Linux-Legacy", "linux", "pub-legacy", store.DeviceRoleTarget)
	if err != nil {
		t.Fatalf("create hostLegacy: %v", err)
	}

	// Connect controller WS to receive live device.update.status & presence.update broadcasts.
	ctrlWS, err := owner.DialSignal(ctx)
	if err != nil {
		t.Fatalf("dial ctrl ws: %v", err)
	}
	defer ctrlWS.Close()
	helloCtrl, _ := protocol.NewEnvelope(protocol.TypeClientHello, "", ctrl.ID, "", protocol.ClientHelloPayload{
		Platform:   "darwin",
		DeviceName: ctrl.Name,
		AppVersion: "0.1.19",
	})
	if err := ctrlWS.Send(ctx, helloCtrl); err != nil {
		t.Fatalf("send ctrl hello: %v", err)
	}

	// Connect hostOld (0.1.18, remote_update capable), hostLatest (0.1.19, capable), hostLegacy (0.1.17, NOT capable).
	hostOldWS, err := owner.DialSignal(ctx)
	if err != nil {
		t.Fatalf("dial hostOld ws: %v", err)
	}
	defer hostOldWS.Close()
	helloOld, _ := protocol.NewEnvelope(protocol.TypeClientHello, "", hostOld.ID, "", protocol.ClientHelloPayload{
		Platform:     "windows",
		DeviceName:   hostOld.Name,
		AppVersion:   "0.1.18",
		Capabilities: []string{"screen", protocol.CapabilityRemoteUpdate},
	})
	if err := hostOldWS.Send(ctx, helloOld); err != nil {
		t.Fatalf("send hostOld hello: %v", err)
	}

	hostLatestWS, err := owner.DialSignal(ctx)
	if err != nil {
		t.Fatalf("dial hostLatest ws: %v", err)
	}
	defer hostLatestWS.Close()
	helloLatest, _ := protocol.NewEnvelope(protocol.TypeClientHello, "", hostLatest.ID, "", protocol.ClientHelloPayload{
		Platform:     "darwin",
		DeviceName:   hostLatest.Name,
		AppVersion:   "0.1.19",
		Capabilities: []string{"screen", protocol.CapabilityRemoteUpdate},
	})
	if err := hostLatestWS.Send(ctx, helloLatest); err != nil {
		t.Fatalf("send hostLatest hello: %v", err)
	}

	hostLegacyWS, err := owner.DialSignal(ctx)
	if err != nil {
		t.Fatalf("dial hostLegacy ws: %v", err)
	}
	defer hostLegacyWS.Close()
	helloLegacy, _ := protocol.NewEnvelope(protocol.TypeClientHello, "", hostLegacy.ID, "", protocol.ClientHelloPayload{
		Platform:   "linux",
		DeviceName: hostLegacy.Name,
		AppVersion: "0.1.17",
	})
	if err := hostLegacyWS.Send(ctx, helloLegacy); err != nil {
		t.Fatalf("send hostLegacy hello: %v", err)
	}

	// Wait until all 3 hosts appear in hub.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok1 := env.server.hub.get(hostOld.ID); ok1 {
			if _, ok2 := env.server.hub.get(hostLatest.ID); ok2 {
				if _, ok3 := env.server.hub.get(hostLegacy.ID); ok3 {
					break
				}
			}
		}
		time.Sleep(15 * time.Millisecond)
	}

	// Verify GET /api/v1/devices exposes persisted app_version and live remote_update_capable.
	devs, err := owner.ListDevices(ctx)
	if err != nil {
		t.Fatalf("ListDevices: %v", err)
	}
	byID := make(map[string]dpclient.Device, len(devs))
	for _, d := range devs {
		byID[d.ID] = d
	}
	if byID[hostOld.ID].AppVersion != "0.1.18" || !byID[hostOld.ID].RemoteUpdateCapable {
		t.Fatalf("hostOld unexpected metadata: %+v", byID[hostOld.ID])
	}
	if byID[hostLatest.ID].AppVersion != "0.1.19" || !byID[hostLatest.ID].RemoteUpdateCapable {
		t.Fatalf("hostLatest unexpected metadata: %+v", byID[hostLatest.ID])
	}
	if byID[hostLegacy.ID].AppVersion != "0.1.17" || byID[hostLegacy.ID].RemoteUpdateCapable {
		t.Fatalf("hostLegacy unexpected metadata: %+v", byID[hostLegacy.ID])
	}

	// Cross-user isolation: another user must receive 404 when trying to update owner's device.
	status, _ := env.request(http.MethodPost, "/api/v1/devices/"+hostOld.ID+"/update", other.AccessToken(), remoteUpdateDeviceRequest{TargetVersion: "0.1.19"})
	if status != http.StatusNotFound {
		t.Fatalf("cross-user remote update status = %d, want 404", status)
	}

	// Spoofed client-originated device.update.request over WS must be rejected.
	spoof, _ := protocol.NewEnvelope(protocol.TypeDeviceUpdateRequest, "", ctrl.ID, hostOld.ID, protocol.DeviceUpdateRequestPayload{RequestID: "spoof-1"})
	if err := ctrlWS.Send(ctx, spoof); err != nil {
		t.Fatalf("send spoof: %v", err)
	}
	gotErr := false
	for i := 0; i < 10; i++ {
		recv, rerr := ctrlWS.Receive(ctx)
		if rerr != nil {
			t.Fatalf("receive after spoof: %v", rerr)
		}
		if recv.Type == protocol.TypeError {
			gotErr = true
			break
		}
	}
	if !gotErr {
		t.Fatal("expected error envelope for client-originated device.update.request")
	}

	// Host listener verifies receiving device.update.request and reports downloading progress.
	gotUpdateReq := make(chan protocol.DeviceUpdateRequestPayload, 1)
	go func() {
		for {
			recv, rerr := hostOldWS.Receive(ctx)
			if rerr != nil {
				return
			}
			if recv.Type == protocol.TypeDeviceUpdateRequest {
				var p protocol.DeviceUpdateRequestPayload
				if err := recv.DecodePayload(&p); err == nil {
					gotUpdateReq <- p
					st, _ := protocol.NewEnvelope(protocol.TypeDeviceUpdateStatus, "", hostOld.ID, "", protocol.DeviceUpdateStatusPayload{
						RequestID:      p.RequestID,
						DeviceID:       hostOld.ID,
						Phase:          protocol.RemoteUpdatePhaseDownloading,
						CurrentVersion: "0.1.18",
						TargetVersion:  "0.1.19",
						Progress:       65,
					})
					_ = hostOldWS.Send(ctx, st)
				}
				return
			}
		}
	}()

	// Batch update-all for target_version 0.1.19: should dispatch hostOld, skip hostLegacy (unsupported), and ignore hostLatest (already 0.1.19).
	batchResp, err := owner.TriggerUpdateAllDevices(ctx, dpclient.RemoteUpdateAllRequest{
		TargetVersion: "0.1.19",
	})
	if err != nil {
		t.Fatalf("TriggerUpdateAllDevices: %v", err)
	}
	if batchResp.Dispatched != 1 || batchResp.Skipped != 1 {
		t.Fatalf("batchResp = %+v, want Dispatched=1 Skipped=1", batchResp)
	}

	select {
	case req := <-gotUpdateReq:
		if req.TargetVersion != "0.1.19" || req.RequestID == "" {
			t.Fatalf("unexpected update request payload: %+v", req)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("hostOld did not receive device.update.request")
	}

	// Controller WS receives live downloading=65 status broadcast.
	sawDownloading := false
	for i := 0; i < 12; i++ {
		recv, rerr := ctrlWS.Receive(ctx)
		if rerr != nil {
			t.Fatalf("ctrlWS receive status: %v", rerr)
		}
		if recv.Type == protocol.TypeDeviceUpdateStatus {
			var p protocol.DeviceUpdateStatusPayload
			if err := recv.DecodePayload(&p); err == nil && p.DeviceID == hostOld.ID && p.Phase == protocol.RemoteUpdatePhaseDownloading && p.Progress == 65 {
				sawDownloading = true
				break
			}
		}
	}
	if !sawDownloading {
		t.Fatal("controller did not receive downloading=65 device.update.status")
	}

	// Second trigger while in-flight is rejected cleanly with already_updating.
	dupResp, err := owner.TriggerDeviceUpdate(ctx, hostOld.ID, dpclient.RemoteUpdateDeviceRequest{TargetVersion: "0.1.19"})
	if err != nil {
		t.Fatalf("duplicate TriggerDeviceUpdate: %v", err)
	}
	if dupResp.Accepted || dupResp.Reason != "already_updating" {
		t.Fatalf("dupResp = %+v, want accepted=false reason=already_updating", dupResp)
	}

	// Simulate hostOld restarting on 0.1.19 and reconnecting -> clears stale update_status & updates app_version!
	hostOldWS.Close()
	hostOldNewWS, err := owner.DialSignal(ctx)
	if err != nil {
		t.Fatalf("dial hostOldNewWS: %v", err)
	}
	defer hostOldNewWS.Close()
	helloUpdated, _ := protocol.NewEnvelope(protocol.TypeClientHello, "", hostOld.ID, "", protocol.ClientHelloPayload{
		Platform:     "windows",
		DeviceName:   hostOld.Name,
		AppVersion:   "0.1.19",
		Capabilities: []string{"screen", protocol.CapabilityRemoteUpdate},
	})
	if err := hostOldNewWS.Send(ctx, helloUpdated); err != nil {
		t.Fatalf("send hostOld updated hello: %v", err)
	}

	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		refreshed, err := owner.ListDevices(ctx)
		if err == nil {
			for _, d := range refreshed {
				if d.ID == hostOld.ID && d.AppVersion == "0.1.19" && d.UpdateStatus == nil {
					return
				}
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("hostOld did not clear update_status and reflect app_version=0.1.19 after reconnect")
}

func TestRemoteHostUpdateIncludesCapableWoLRelayAndSkipsLegacyWoLRelay(t *testing.T) {
	env := newTestEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	owner := dpclient.New(env.http.URL)
	if _, err := owner.Login(ctx, "test@example.com", "correct-horse-battery-staple"); err != nil {
		t.Fatalf("owner login: %v", err)
	}

	ctrl, err := owner.CreateDevice(ctx, "Mac-Ctrl", "darwin", "pub-ctrl-wol", store.DeviceRoleController)
	if err != nil {
		t.Fatalf("create controller: %v", err)
	}
	wolCapable, err := owner.CreateDevice(ctx, "iStoreOS-New", "linux", "pub-wol-new", store.DeviceRoleWoLRelay)
	if err != nil {
		t.Fatalf("create wolCapable: %v", err)
	}
	wolLegacy, err := owner.CreateDevice(ctx, "iStoreOS-Old", "linux", "pub-wol-old", store.DeviceRoleWoLRelay)
	if err != nil {
		t.Fatalf("create wolLegacy: %v", err)
	}

	ctrlWS, err := owner.DialSignal(ctx)
	if err != nil {
		t.Fatalf("dial ctrl ws: %v", err)
	}
	defer ctrlWS.Close()
	helloCtrl, _ := protocol.NewEnvelope(protocol.TypeClientHello, "", ctrl.ID, "", protocol.ClientHelloPayload{
		Platform:     "darwin",
		DeviceName:   ctrl.Name,
		AppVersion:   "0.1.43",
		Capabilities: []string{protocol.CapabilityRemoteUpdate},
	})
	if err := ctrlWS.Send(ctx, helloCtrl); err != nil {
		t.Fatalf("send ctrl hello: %v", err)
	}

	wolCapWS, err := owner.DialSignal(ctx)
	if err != nil {
		t.Fatalf("dial wolCapWS: %v", err)
	}
	defer wolCapWS.Close()
	helloWolCap, _ := protocol.NewEnvelope(protocol.TypeClientHello, "", wolCapable.ID, "", protocol.ClientHelloPayload{
		Platform:     "linux",
		DeviceName:   wolCapable.Name,
		AppVersion:   "0.1.42",
		Capabilities: []string{protocol.CapabilityWoLRelay, protocol.CapabilityRemoteUpdate},
	})
	if err := wolCapWS.Send(ctx, helloWolCap); err != nil {
		t.Fatalf("send wolCap hello: %v", err)
	}

	wolLegWS, err := owner.DialSignal(ctx)
	if err != nil {
		t.Fatalf("dial wolLegWS: %v", err)
	}
	defer wolLegWS.Close()
	helloWolLeg, _ := protocol.NewEnvelope(protocol.TypeClientHello, "", wolLegacy.ID, "", protocol.ClientHelloPayload{
		Platform:     "linux",
		DeviceName:   wolLegacy.Name,
		AppVersion:   "0.1.41",
		Capabilities: []string{protocol.CapabilityWoLRelay},
	})
	if err := wolLegWS.Send(ctx, helloWolLeg); err != nil {
		t.Fatalf("send wolLeg hello: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok1 := env.server.hub.get(wolCapable.ID); ok1 {
			if _, ok2 := env.server.hub.get(wolLegacy.ID); ok2 {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
	}

	devs, err := owner.ListDevices(ctx)
	if err != nil {
		t.Fatalf("ListDevices: %v", err)
	}
	byID := make(map[string]dpclient.Device, len(devs))
	for _, d := range devs {
		byID[d.ID] = d
	}
	if !byID[wolCapable.ID].RemoteUpdateCapable || byID[wolCapable.ID].AppVersion != "0.1.42" {
		t.Fatalf("wolCapable unexpected runtime metadata: %+v", byID[wolCapable.ID])
	}
	if byID[wolLegacy.ID].RemoteUpdateCapable || byID[wolLegacy.ID].AppVersion != "0.1.41" {
		t.Fatalf("wolLegacy unexpected runtime metadata: %+v", byID[wolLegacy.ID])
	}
	if byID[ctrl.ID].RemoteUpdateCapable {
		t.Fatalf("controller must never be marked RemoteUpdateCapable: %+v", byID[ctrl.ID])
	}

	// Controller role must still be rejected with 400.
	ctrlStatus, _ := env.request(http.MethodPost, "/api/v1/devices/"+ctrl.ID+"/update", owner.AccessToken(), remoteUpdateDeviceRequest{TargetVersion: "0.1.43"})
	if ctrlStatus != http.StatusBadRequest {
		t.Fatalf("controller single remote update status = %d, want 400", ctrlStatus)
	}

	gotReq := make(chan protocol.DeviceUpdateRequestPayload, 1)
	go func() {
		for {
			recv, rerr := wolCapWS.Receive(ctx)
			if rerr != nil {
				return
			}
			if recv.Type == protocol.TypeDeviceUpdateRequest {
				var p protocol.DeviceUpdateRequestPayload
				if err := recv.DecodePayload(&p); err == nil {
					gotReq <- p
					st, _ := protocol.NewEnvelope(protocol.TypeDeviceUpdateStatus, "", wolCapable.ID, "", protocol.DeviceUpdateStatusPayload{
						RequestID:      p.RequestID,
						DeviceID:       wolCapable.ID,
						Phase:          protocol.RemoteUpdatePhaseRestarting,
						CurrentVersion: "0.1.42",
						TargetVersion:  "0.1.43",
						Progress:       100,
					})
					_ = wolCapWS.Send(ctx, st)
				}
				return
			}
		}
	}()

	// Batch update-all must dispatch wolCapable and skip wolLegacy as unsupported.
	batchResp, err := owner.TriggerUpdateAllDevices(ctx, dpclient.RemoteUpdateAllRequest{
		TargetVersion: "0.1.43",
	})
	if err != nil {
		t.Fatalf("TriggerUpdateAllDevices: %v", err)
	}
	if batchResp.Dispatched != 1 || batchResp.Skipped != 1 {
		t.Fatalf("batchResp = %+v, want Dispatched=1 Skipped=1", batchResp)
	}
	select {
	case req := <-gotReq:
		if req.TargetVersion != "0.1.43" || req.RequestID == "" {
			t.Fatalf("unexpected wol update request: %+v", req)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("wolCapable did not receive device.update.request")
	}

	// Reconnect wolCapable on v0.1.43 and verify update_status clears and presence reports new version.
	wolCapWS.Close()
	wolCapNewWS, err := owner.DialSignal(ctx)
	if err != nil {
		t.Fatalf("dial wolCapNewWS: %v", err)
	}
	defer wolCapNewWS.Close()
	helloWolUpgraded, _ := protocol.NewEnvelope(protocol.TypeClientHello, "", wolCapable.ID, "", protocol.ClientHelloPayload{
		Platform:     "linux",
		DeviceName:   wolCapable.Name,
		AppVersion:   "0.1.43",
		Capabilities: []string{protocol.CapabilityWoLRelay, protocol.CapabilityRemoteUpdate},
	})
	if err := wolCapNewWS.Send(ctx, helloWolUpgraded); err != nil {
		t.Fatalf("send upgraded wolCap hello: %v", err)
	}

	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		refreshed, err := owner.ListDevices(ctx)
		if err == nil {
			for _, d := range refreshed {
				if d.ID == wolCapable.ID && d.AppVersion == "0.1.43" && d.UpdateStatus == nil && d.RemoteUpdateCapable {
					return
				}
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("wolCapable did not update app_version / clear update_status after reconnect")
}
