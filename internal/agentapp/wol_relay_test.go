package agentapp

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/wol"
)

func TestExtractWoLFlags(t *testing.T) {
	rest, relay, iface, err := extractWoLFlags([]string{"login", "--wol-relay", "--wol-iface", "br-lan", "--email", "u@example.com"})
	if err != nil {
		t.Fatalf("extractWoLFlags: %v", err)
	}
	if !relay || iface != "br-lan" {
		t.Fatalf("relay=%v iface=%q", relay, iface)
	}
	wantRest := []string{"login", "--email", "u@example.com"}
	if !reflect.DeepEqual(rest, wantRest) {
		t.Fatalf("rest = %#v, want %#v", rest, wantRest)
	}
	if _, _, _, err := extractWoLFlags([]string{"--wol-iface"}); err == nil {
		t.Fatal("expected error for missing --wol-iface value")
	}
}

func TestHelloCapabilitiesWoLRelayAndNormalModes(t *testing.T) {
	a := &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))}

	t.Setenv("DESKPEER_WOL_RELAY", "0")
	t.Setenv("DESKPEER_DISABLE_WOL_RELAY", "0")
	normalCaps := a.helloCapabilitiesForRun()
	if !slices.Contains(normalCaps, protocol.CapabilityWoLRelay) {
		t.Fatalf("normal agent caps missing %q: %v", protocol.CapabilityWoLRelay, normalCaps)
	}

	t.Setenv("DESKPEER_DISABLE_WOL_RELAY", "1")
	disabledCaps := a.helloCapabilitiesForRun()
	if slices.Contains(disabledCaps, protocol.CapabilityWoLRelay) {
		t.Fatalf("disabled wol relay should not advertise %q: %v", protocol.CapabilityWoLRelay, disabledCaps)
	}

	t.Setenv("DESKPEER_DISABLE_WOL_RELAY", "0")
	t.Setenv("DESKPEER_WOL_RELAY", "1")
	relayOnlyCaps := a.helloCapabilitiesForRun()
	if !reflect.DeepEqual(relayOnlyCaps, []string{protocol.CapabilityWoLRelay}) {
		t.Fatalf("wol-relay mode caps = %v, want [%s]", relayOnlyCaps, protocol.CapabilityWoLRelay)
	}
}

func TestWoLRelayModeCreatesWoLRelayRoleAndRejectsSessions(t *testing.T) {
	t.Setenv("DESKPEER_WOL_RELAY", "1")
	idPath := filepath.Join(t.TempDir(), "identity.json")
	t.Setenv("DESKPEER_IDENTITY_PATH", idPath)

	id, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}

	var gotRole string
	var patchCount int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/devices":
			_ = json.NewEncoder(w).Encode(map[string]any{"devices": []any{}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/devices":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			gotRole = body["role"]
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":         "router-1",
				"name":       body["name"],
				"platform":   body["platform"],
				"public_key": body["public_key"],
				"role":       body["role"],
			})
		case r.Method == http.MethodPatch:
			patchCount++
			http.Error(w, "unexpected patch", http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	a := &agent{
		client:      client.New(srv.URL),
		identity:    id,
		log:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		detectMACFn: func() string { return "70:85:C2:AA:BB:CC" },
	}
	devID, err := a.ensureDevice(context.Background())
	if err != nil {
		t.Fatalf("ensureDevice: %v", err)
	}
	if devID != "router-1" || gotRole != "wol_relay" {
		t.Fatalf("devID=%q role=%q, want router-1 / wol_relay", devID, gotRole)
	}
	if patchCount != 0 {
		t.Fatalf("wol_relay device must not auto-report MAC, got %d PATCH calls", patchCount)
	}

	reqEnv, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "sess-1", "ctrl-1", "router-1", protocol.SessionRequestPayload{
		Mode: protocol.SessionModeTrusted,
	})
	if err := a.handleRequest(reqEnv); err == nil {
		t.Fatal("wol_relay mode must reject session.request")
	}
}

func TestAutoReportMACPopulatesEmptyAndPreservesManualOverride(t *testing.T) {
	t.Setenv("DESKPEER_WOL_RELAY", "0")
	t.Setenv("DESKPEER_WOL_MAC", "")

	var mu sync.Mutex
	var patchedMACs []string
	var patchedCandidateCounts []int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPatch && r.URL.Path == "/api/v1/devices/dev-1" {
			var body struct {
				MACAddress    *string                     `json:"mac_address"`
				MACCandidates []client.DeviceMACCandidate `json:"mac_candidates"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			if body.MACAddress != nil {
				patchedMACs = append(patchedMACs, *body.MACAddress)
			}
			if body.MACCandidates != nil {
				patchedCandidateCounts = append(patchedCandidateCounts, len(body.MACCandidates))
			}
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			resp := map[string]any{"id": "dev-1"}
			if body.MACAddress != nil {
				resp["mac_address"] = *body.MACAddress
			}
			if body.MACCandidates != nil {
				resp["mac_candidates"] = body.MACCandidates
			}
			_ = json.NewEncoder(w).Encode(resp)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)

	a := &agent{
		client: client.New(srv.URL),
		log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		detectMACsFn: func() []wol.DetectedMAC {
			return []wol.DetectedMAC{
				{MAC: "70:85:C2:11:22:33", Interface: "en0", IPv4: "192.168.1.10", Wired: true, Primary: true},
				{MAC: "AC:DE:48:44:55:66", Interface: "en1", IPv4: "192.168.1.20", Wired: false, Primary: false},
			}
		},
	}

	// Empty MAC -> auto-reports primary physical MAC + all candidates.
	a.maybeAutoReportMAC(context.Background(), client.Device{ID: "dev-1", MACAddress: ""})
	// Dummy placeholder MAC (02:00:00:00:00:00) -> self-heals to primary physical MAC.
	a.maybeAutoReportMAC(context.Background(), client.Device{ID: "dev-1", MACAddress: "02:00:00:00:00:00"})
	// Manual MAC already saved -> MUST NOT overwrite MACAddress, still refreshes candidates.
	a.maybeAutoReportMAC(context.Background(), client.Device{ID: "dev-1", MACAddress: "AA:BB:CC:DD:EE:FF"})

	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(patchedMACs, []string{"70:85:C2:11:22:33", "70:85:C2:11:22:33"}) {
		t.Fatalf("patchedMACs = %#v, want [70:85:C2:11:22:33 70:85:C2:11:22:33]", patchedMACs)
	}
	if !reflect.DeepEqual(patchedCandidateCounts, []int{2, 2, 2}) {
		t.Fatalf("patchedCandidateCounts = %#v, want [2 2 2]", patchedCandidateCounts)
	}
}

func TestAutoReportMACFallsBackOnLegacyServer400(t *testing.T) {
	t.Setenv("DESKPEER_WOL_RELAY", "0")
	t.Setenv("DESKPEER_WOL_MAC", "")

	var mu sync.Mutex
	var calls int
	var fallbackMAC string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var raw map[string]any
		_ = json.NewDecoder(r.Body).Decode(&raw)
		mu.Lock()
		calls++
		mu.Unlock()
		if _, hasCands := raw["mac_candidates"]; hasCands {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": map[string]any{"code": "invalid_request", "message": "unknown field \"mac_candidates\""},
			})
			return
		}
		mu.Lock()
		if v, ok := raw["mac_address"].(string); ok {
			fallbackMAC = v
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "dev-1", "mac_address": raw["mac_address"]})
	}))
	t.Cleanup(srv.Close)

	a := &agent{
		client:      client.New(srv.URL),
		log:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		detectMACFn: func() string { return "70:85:C2:11:22:33" },
	}
	a.maybeAutoReportMAC(context.Background(), client.Device{ID: "dev-1", MACAddress: ""})

	mu.Lock()
	defer mu.Unlock()
	if calls != 2 || fallbackMAC != "70:85:C2:11:22:33" {
		t.Fatalf("expected legacy 400 fallback patch, calls=%d fallbackMAC=%q", calls, fallbackMAC)
	}
}

func TestHandleWoLRequestDispatchesAndRepliesOverWS(t *testing.T) {
	replyCh := make(chan protocol.Envelope, 1)
	wsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"deskpeer.v1"}})
		if err != nil {
			return
		}
		defer conn.Close(websocket.StatusNormalClosure, "")
		_, data, err := conn.Read(r.Context())
		if err != nil {
			return
		}
		var env protocol.Envelope
		if json.Unmarshal(data, &env) == nil {
			replyCh <- env
		}
	}))
	t.Cleanup(wsSrv.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c := client.New(wsSrv.URL)
	c.SetTokens("test-token", "")
	ws, err := c.DialSignal(ctx)
	if err != nil {
		t.Fatalf("DialSignal: %v", err)
	}
	defer ws.Close()

	var gotOpts wol.WakeOptions
	a := &agent{
		identity: &identity.Identity{DeviceID: "router-1"},
		log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		wolIface: "br-lan",
		wakeFn: func(opts wol.WakeOptions) (wol.WakeResult, error) {
			gotOpts = opts
			return wol.WakeResult{
				MACAddress: opts.MACAddress,
				Method:     "l2+udp",
				SentUDP:    1,
				SentL2:     1,
			}, nil
		},
	}
	a.setSignalConn(ws)

	reqEnv, err := protocol.NewEnvelope(protocol.TypeWoLRequest, "", "", "router-1", protocol.WoLRequestPayload{
		RequestID:      "req-42",
		TargetDeviceID: "pc-1",
		TargetName:     "Home-PC",
		MACAddress:     "AA:BB:CC:DD:EE:FF",
	})
	if err != nil {
		t.Fatal(err)
	}
	a.handleWoLRequest(reqEnv)

	if gotOpts.Interface != "br-lan" || gotOpts.MACAddress != "AA:BB:CC:DD:EE:FF" {
		t.Fatalf("wakeFn called with %+v", gotOpts)
	}
	select {
	case rep := <-replyCh:
		if rep.Type != protocol.TypeWoLResult {
			t.Fatalf("reply type = %q, want %q", rep.Type, protocol.TypeWoLResult)
		}
		var p protocol.WoLResultPayload
		if err := rep.DecodePayload(&p); err != nil {
			t.Fatalf("decode reply payload: %v", err)
		}
		if !p.OK || p.RequestID != "req-42" || p.TargetDeviceID != "pc-1" || p.Method != "l2+udp" {
			t.Fatalf("unexpected WoLResultPayload: %+v", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for wol.result over WS")
	}
}
