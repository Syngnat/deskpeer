package server

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/store"
)

func TestHandleShareICEUsesSignedInPeerCustomICE(t *testing.T) {
	env := newTestEnv(t)
	loginStatus, loginBody := env.request(http.MethodPost, "/api/v1/auth/login", "", loginRequest{
		Email: "test@example.com", Password: "correct-horse-battery-staple",
	})
	if loginStatus != http.StatusOK {
		t.Fatalf("login status=%d body=%s", loginStatus, loginBody)
	}
	var loginResp struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(loginBody, &loginResp); err != nil {
		t.Fatal(err)
	}
	env.access = loginResp.AccessToken

	// Configure custom_only high-bandwidth TURN for the signed-in controller user.
	status, body := env.request(http.MethodPut, "/api/v1/ice/custom", env.access, map[string]any{
		"mode":      store.CustomICEModeCustomOnly,
		"stun_urls": []string{"stun:custom-stun.example.com:3478"},
		"turn_nodes": []map[string]any{{
			"host":        "custom-turn.example.com",
			"label":       "Private 100M Relay",
			"urls":        []string{"turn:custom-turn.example.com:3478?transport=udp"},
			"auth_type":   store.CustomTURNAuthSecret,
			"auth_secret": "private-turn-secret-0123456789",
			"max_kbps":    100000,
		}},
	})
	if status != http.StatusOK {
		t.Fatalf("PUT /api/v1/ice/custom status=%d body=%s", status, body)
	}

	// Register an unlogged anonymous share target and connect it on /ws/share.
	status, body = env.request(http.MethodPost, "/api/v1/share/register", "", map[string]string{
		"name": "Unlogged Host", "platform": "windows", "public_key": "x25519-share-pub",
	})
	if status != http.StatusCreated {
		t.Fatalf("share register status=%d body=%s", status, body)
	}
	var share struct {
		DeviceID string `json:"device_id"`
		Token    string `json:"token"`
	}
	if err := json.Unmarshal(body, &share); err != nil {
		t.Fatal(err)
	}

	// Register a signed-in controller device and bring both peers online.
	status, body = env.request(http.MethodPost, "/api/v1/devices", env.access, map[string]string{
		"name": "SignedIn Controller", "platform": "windows", "public_key": "x25519-ctrl-pub", "role": "controller",
	})
	if status != http.StatusCreated {
		t.Fatalf("create controller device status=%d body=%s", status, body)
	}
	var ctrl struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &ctrl); err != nil {
		t.Fatal(err)
	}

	targetConn := dialShareWS(t, env.http.URL, share.Token)
	defer targetConn.Close(websocket.StatusNormalClosure, "bye")
	ctrlConn := dialWS(t, env.http.URL, env.access)
	defer ctrlConn.Close(websocket.StatusNormalClosure, "bye")

	writeEnvelope(t, targetConn, protocol.TypeClientHello, "", share.DeviceID, "", protocol.ClientHelloPayload{Platform: "windows", DeviceName: "Unlogged Host"})
	writeEnvelope(t, targetConn, protocol.TypePing, "", share.DeviceID, "", nil)
	readUntilType(t, targetConn, protocol.TypePong, 5*time.Second)

	writeEnvelope(t, ctrlConn, protocol.TypeClientHello, "", ctrl.ID, "", protocol.ClientHelloPayload{Platform: "windows", DeviceName: "SignedIn Controller"})
	writeEnvelope(t, ctrlConn, protocol.TypePing, "", ctrl.ID, "", nil)
	readUntilType(t, ctrlConn, protocol.TypePong, 5*time.Second)

	// Active session between signed-in controller and unlogged share host (e.g. via external grant):
	// /api/v1/share/ice MUST serve the controller's Custom ICE so both peers share the same TURN relay.
	sessionID := protocol.NewID()
	if err := env.server.hub.addSession(sessionID, ctrl.ID, share.DeviceID); err != nil {
		t.Fatalf("addSession: %v", err)
	}

	status, body = env.request(http.MethodGet, "/api/v1/share/ice", share.Token, nil)
	if status != http.StatusOK {
		t.Fatalf("GET /api/v1/share/ice status=%d body=%s", status, body)
	}
	var shareICE iceResponse
	if err := json.Unmarshal(body, &shareICE); err != nil {
		t.Fatal(err)
	}
	if len(shareICE.TurnNodes) != 1 || shareICE.TurnNodes[0].Host != "custom-turn.example.com" || !shareICE.TurnNodes[0].Custom || shareICE.TurnNodes[0].MaxKbps != 100000 {
		t.Fatalf("share host during signed-in peer session got non-custom ICE: %+v", shareICE)
	}

	// End signed-in session and verify an anonymous guest session still gets official ICE (no leakage).
	env.server.hub.removeSession(sessionID, ctrl.ID)

	status, body = env.request(http.MethodPost, "/api/v1/share/codes", share.Token, nil)
	if status != http.StatusOK {
		t.Fatalf("share code status=%d body=%s", status, body)
	}
	var codeResp struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(body, &codeResp); err != nil {
		t.Fatal(err)
	}
	status, body = env.request(http.MethodPost, "/api/v1/guest/join", "", map[string]string{"code": codeResp.Code})
	if status != http.StatusOK {
		t.Fatalf("guest join status=%d body=%s", status, body)
	}
	var guest struct {
		DeviceID string `json:"device_id"`
		Token    string `json:"token"`
	}
	if err := json.Unmarshal(body, &guest); err != nil {
		t.Fatal(err)
	}
	guestConn := dialGuestWS(t, env.http.URL, guest.Token)
	defer guestConn.Close(websocket.StatusNormalClosure, "bye")
	writeEnvelope(t, guestConn, protocol.TypeClientHello, "", guest.DeviceID, "", protocol.ClientHelloPayload{Platform: "windows", DeviceName: "Guest"})
	writeEnvelope(t, guestConn, protocol.TypePing, "", guest.DeviceID, "", nil)
	readUntilType(t, guestConn, protocol.TypePong, 5*time.Second)

	guestSessID := protocol.NewID()
	if err := env.server.hub.addSession(guestSessID, guest.DeviceID, share.DeviceID); err != nil {
		t.Fatalf("add guest session: %v", err)
	}
	status, body = env.request(http.MethodGet, "/api/v1/share/ice", share.Token, nil)
	if status != http.StatusOK {
		t.Fatalf("GET /api/v1/share/ice (guest) status=%d body=%s", status, body)
	}
	var guestShareICE iceResponse
	if err := json.Unmarshal(body, &guestShareICE); err != nil {
		t.Fatal(err)
	}
	for _, n := range guestShareICE.TurnNodes {
		if n.Custom || n.Host == "custom-turn.example.com" {
			t.Fatalf("anonymous guest session leaked custom ICE to share host: %+v", guestShareICE)
		}
	}
}
