package agentapp

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDetectDisplayModeForLinuxAndOverrides(t *testing.T) {
	cases := []struct {
		name     string
		goos     string
		headless string
		display  string
		wayland  string
		want     string
	}{
		{"linux pure CLI", "linux", "", "", "", "headless"},
		{"linux X11", "linux", "", ":0", "", "x11"},
		{"linux Wayland", "linux", "", "", "wayland-0", "wayland"},
		{"linux force headless", "linux", "1", ":0", "wayland-0", "headless"},
		{"linux disable headless", "linux", "0", "", "", "x11"},
		{"darwin default", "darwin", "", "", "", "darwin"},
		{"darwin force headless", "darwin", "true", "", "", "headless"},
		{"windows default", "windows", "", "", "", "windows"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := detectDisplayModeFor(tc.goos, tc.headless, tc.display, tc.wayland); got != tc.want {
				t.Fatalf("detectDisplayModeFor = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAgentLoginAndStatusCLI(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DESKPEER_SESSION_PATH", filepath.Join(dir, "session.json"))
	t.Setenv("DESKPEER_IDENTITY_PATH", filepath.Join(dir, "identity.json"))
	t.Setenv("DESKPEER_GUEST_CODE_PATH", filepath.Join(dir, "guest-code.json"))
	t.Setenv("DESKPEER_UNATTENDED_PATH", filepath.Join(dir, "unattended.json"))
	t.Setenv("DESKPEER_HEADLESS", "1")
	t.Setenv("DESKPEER_EMAIL", "")
	t.Setenv("DESKPEER_PASSWORD", "")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/auth/login":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "acc-1",
				"refresh_token": "ref-1",
				"expires_in":    900,
				"user":          map[string]any{"id": "u1", "email": "ops@example.com"},
			})
		case "/api/v1/devices/enroll":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"enrollment_token": "enr-1",
				"expires_in":       600,
			})
		case "/api/v1/devices":
			if r.Method == http.MethodPost {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"id":          "dev-linux-1",
					"name":        "Prod-API-01",
					"platform":    "linux",
					"role":        "target",
					"device_code": "812345679",
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"devices": []map[string]any{{
					"id":          "dev-linux-1",
					"name":        "Prod-API-01",
					"platform":    "linux",
					"role":        "target",
					"device_code": "812345679",
				}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfgPath := filepath.Join(dir, "agent.json")
	var out, errBuf bytes.Buffer
	err := runLoginCommand(
		[]string{"--url", srv.URL, "--email", "ops@example.com", "--password-stdin", "--device-name", "Prod-API-01", "--write-config", cfgPath},
		"",
		strings.NewReader("super-secret-pass\n"),
		&out,
		&errBuf,
	)
	if err != nil {
		t.Fatalf("runLoginCommand failed: %v", err)
	}
	gotOut := out.String()
	if !strings.Contains(gotOut, "812-345-679") || !strings.Contains(gotOut, "dev-linux-1") {
		t.Fatalf("login output missing device code or id:\n%s", gotOut)
	}

	rawCfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read saved agent.json: %v", err)
	}
	if strings.Contains(string(rawCfg), "super-secret-pass") {
		t.Fatalf("saved agent.json must never contain password")
	}

	t.Setenv("DESKPEER_URL", srv.URL)
	var statusJSON bytes.Buffer
	if err := runStatusCommand([]string{"--json"}, &statusJSON); err != nil {
		t.Fatalf("runStatusCommand failed: %v", err)
	}
	var rep agentStatusReport
	if err := json.Unmarshal(statusJSON.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal status JSON: %v", err)
	}
	if !rep.Headless || !rep.SessionSaved || rep.DeviceCode != "812345679" || rep.DeviceID != "dev-linux-1" {
		t.Fatalf("unexpected status report: %+v", rep)
	}
}

func TestApplyAgentConfigPathAllowsMissingOnLoginOnly(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist.json")
	if err := applyAgentConfigPath(missing, true); err != nil {
		t.Fatalf("applyAgentConfigPath(allowMissing=true) unexpected err: %v", err)
	}
	if err := applyAgentConfigPath(missing, false); err == nil {
		t.Fatal("applyAgentConfigPath(allowMissing=false) expected error for missing config")
	}
}

func TestNewApprovalPrompterReturnsNilOnHeadlessWithoutOverride(t *testing.T) {
	t.Setenv("DESKPEER_HEADLESS", "1")
	t.Setenv("DESKPEER_AUTO_APPROVE_ATTENDED", "")
	t.Setenv("DESKPEER_HOST_APPROVAL_PATH", "")
	t.Setenv("DESKPEER_HOST_APPROVAL_COMMAND_PATH", "")
	if p := newApprovalPrompter(); p != nil {
		t.Fatalf("expected nil prompter on headless host without GUI/auto-approve, got %T", p)
	}
}
