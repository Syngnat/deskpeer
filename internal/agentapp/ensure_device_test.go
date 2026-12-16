package agentapp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/identity"
)

func TestResolveDefaultAgentIdentityPath(t *testing.T) {
	cfgDir := t.TempDir()
	deskDir := filepath.Join(cfgDir, "DeskPeer")
	if err := os.MkdirAll(deskDir, 0o700); err != nil {
		t.Fatal(err)
	}
	standalone := filepath.Join(deskDir, "agent-identity.json")
	managed := filepath.Join(deskDir, "managed-agent-identity.json")

	if got := resolveDefaultAgentIdentityPath(cfgDir); got != standalone {
		t.Fatalf("empty dir -> %q, want %q", got, standalone)
	}
	if err := os.WriteFile(managed, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := resolveDefaultAgentIdentityPath(cfgDir); got != managed {
		t.Fatalf("managed exists without standalone -> %q, want %q", got, managed)
	}
	if err := os.WriteFile(standalone, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := resolveDefaultAgentIdentityPath(cfgDir); got != standalone {
		t.Fatalf("both exist -> %q, want %q", got, standalone)
	}
}

func TestEnsureDeviceFailsClosedWhenListDevicesErrors(t *testing.T) {
	id, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	id.DeviceID = "existing-device-id"

	var created atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/devices":
			http.Error(w, `{"code":"internal","message":"db busy"}`, http.StatusInternalServerError)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/devices":
			created.Add(1)
			http.Error(w, "unexpected create", http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	a := &agent{client: client.New(srv.URL), identity: id}
	if _, err := a.ensureDevice(context.Background()); err == nil {
		t.Fatal("expected ensureDevice error when ListDevices fails")
	}
	if created.Load() != 0 {
		t.Fatalf("expected 0 CreateDevice calls when ListDevices failed, got %d", created.Load())
	}
}

func TestEnsureDeviceAdoptsExistingTargetMatchingPublicKey(t *testing.T) {
	id, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	pub, err := id.PublicBundle()
	if err != nil {
		t.Fatal(err)
	}
	idPath := filepath.Join(t.TempDir(), "agent-identity.json")
	t.Setenv("DESKPEER_IDENTITY_PATH", idPath)

	var created atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/devices":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"devices": []map[string]any{
					{
						"id":         "ctrl-same-key",
						"name":       "My Mac (controller)",
						"platform":   "darwin",
						"role":       "controller",
						"public_key": pub,
					},
					{
						"id":         "existing-target-id",
						"name":       "My Mac",
						"platform":   "darwin",
						"role":       "target",
						"public_key": pub,
					},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/devices":
			created.Add(1)
			http.Error(w, "unexpected duplicate create", http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	a := &agent{client: client.New(srv.URL), identity: id}
	gotID, err := a.ensureDevice(context.Background())
	if err != nil {
		t.Fatalf("ensureDevice failed: %v", err)
	}
	if gotID != "existing-target-id" {
		t.Fatalf("got device ID %q, want %q", gotID, "existing-target-id")
	}
	if created.Load() != 0 {
		t.Fatalf("expected 0 CreateDevice calls when public key already registered, got %d", created.Load())
	}
	saved, err := identity.Load(idPath)
	if err != nil || saved.DeviceID != "existing-target-id" {
		t.Fatalf("persisted DeviceID = %q (err=%v), want %q", saved.DeviceID, err, "existing-target-id")
	}
}
