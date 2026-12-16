package agentapp

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/sessionstore"
	"syngnat.top/deskpeer/internal/wol"
)

func TestRPCDListAndStatusAndActions(t *testing.T) {
	cfgDir := t.TempDir()
	rcDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "deskpeer-wol.log")

	var actions []string
	running := true
	var gotWake wol.WakeOptions
	var loginPassword string

	env := rpcdEnv{
		configDir: cfgDir,
		logFile:   logPath,
		rcDir:     rcDir,
		isProcUpFn: func() (bool, int) {
			if running {
				return true, 4321
			}
			return false, 0
		},
		runInitFn: func(action string) error {
			actions = append(actions, action)
			return nil
		},
		wakeFn: func(opts wol.WakeOptions) (wol.WakeResult, error) {
			gotWake = opts
			norm, err := wol.NormalizeMAC(opts.MACAddress)
			if err != nil {
				return wol.WakeResult{}, err
			}
			return wol.WakeResult{MACAddress: norm, Method: "l2+udp", SentUDP: 1, SentL2: 1}, nil
		},
		loginFn: func(args []string, configPath string, stdin io.Reader, stdout, stderr io.Writer) error {
			pw, _ := io.ReadAll(stdin)
			loginPassword = strings.TrimSpace(string(pw))
			return sessionstore.SaveSession(filepath.Join(cfgDir, "session.json"), sessionstore.Session{
				RefreshToken: "ref-tok-1",
			})
		},
	}

	// 1. list schema
	var listOut bytes.Buffer
	if err := runRPCDCommandWithEnv(env, []string{"list"}, strings.NewReader(""), &listOut); err != nil {
		t.Fatalf("rpcd list: %v", err)
	}
	var schema map[string]any
	if err := json.Unmarshal(listOut.Bytes(), &schema); err != nil {
		t.Fatalf("decode list schema: %v", err)
	}
	for _, m := range []string{"status", "logs", "interfaces", "save_config", "login", "logout", "service", "test_wake"} {
		if _, ok := schema[m]; !ok {
			t.Fatalf("rpcd list missing method %q", m)
		}
	}

	call := func(method string, body string) map[string]any {
		t.Helper()
		var out bytes.Buffer
		if err := runRPCDCommandWithEnv(env, []string{"call", method}, strings.NewReader(body), &out); err != nil {
			t.Fatalf("rpcd call %s: %v", method, err)
		}
		var m map[string]any
		if err := json.Unmarshal(out.Bytes(), &m); err != nil {
			t.Fatalf("decode %s output %q: %v", method, out.String(), err)
		}
		return m
	}

	// 2. login via stdin -> writes session, enables & restarts service
	loginResp := call("login", `{"email":"alice@example.com","password":"secret-pass","device_name":"iStoreOS-Home","wol_interface":"br-lan"}`)
	if loginResp["ok"] != true {
		t.Fatalf("login failed: %+v", loginResp)
	}
	if loginPassword != "secret-pass" {
		t.Fatalf("password passed to loginFn = %q, want secret-pass", loginPassword)
	}
	if !reflect.DeepEqual(actions, []string{"enable", "restart"}) {
		t.Fatalf("login init actions = %v, want [enable restart]", actions)
	}

	// 3. status reflects online log + enabled rc symlink + identity + session
	if err := os.WriteFile(filepath.Join(rcDir, "S95deskpeer-wol"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	id, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	id.DeviceID = "router-dev-1"
	if err := id.Save(filepath.Join(cfgDir, "identity.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logPath, []byte("time=1 level=INFO msg=\"starting agent\" url="+defaultServerURL+"\ntime=2 level=INFO msg=\"agent online\" device_id=router-dev-1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	st := call("status", `{}`)
	if st["running"] != true || st["online"] != true || st["enabled"] != true || st["logged_in"] != true {
		t.Fatalf("unexpected status: %+v", st)
	}
	if st["device_id"] != "router-dev-1" || st["wol_interface"] != "br-lan" {
		t.Fatalf("unexpected status ids: %+v", st)
	}
	if _, exposed := st["effective_url"]; exposed {
		t.Fatalf("status must not expose effective_url: %+v", st)
	}
	if st["using_custom_url"] != false {
		t.Fatalf("expected using_custom_url=false for official default, got %+v", st)
	}

	// 4. save_config updates agent.json and restarts running service
	actions = nil
	saveResp := call("save_config", `{"url":"https://signal.example.com","device_name":"HomeRouter","wol_interface":"eth0"}`)
	if saveResp["ok"] != true || saveResp["restarted"] != true {
		t.Fatalf("save_config = %+v", saveResp)
	}
	if !reflect.DeepEqual(actions, []string{"restart"}) {
		t.Fatalf("save_config actions = %v", actions)
	}

	// 5. test_wake dispatches using saved iface fallback when omitted, and respects explicit "" (auto)
	wakeResp := call("test_wake", `{"mac":"aa-bb-cc-dd-ee-ff"}`)
	if wakeResp["ok"] != true || wakeResp["method"] != "l2+udp" || wakeResp["mac"] != "AA:BB:CC:DD:EE:FF" {
		t.Fatalf("test_wake = %+v", wakeResp)
	}
	if gotWake.Interface != "eth0" {
		t.Fatalf("test_wake omitted iface = %q, want eth0", gotWake.Interface)
	}
	autoResp := call("test_wake", `{"mac":"aa-bb-cc-dd-ee-ff","iface":""}`)
	if autoResp["ok"] != true || gotWake.Interface != "" {
		t.Fatalf("test_wake explicit empty iface should use auto, got resp=%+v iface=%q", autoResp, gotWake.Interface)
	}

	// 5b. redactDefaultSignalURLs redacts wss:// and bare IP/host forms too
	if got := redactDefaultSignalURLs(`dial tcp 43.139.148.5:443: wss://43.139.148.5/ws signal.syngnat.top`); strings.Contains(got, "43.139.148.5") || strings.Contains(got, "signal.syngnat.top") {
		t.Fatalf("redactDefaultSignalURLs leaked host/IP: %q", got)
	}

	// 6. service rejects disallowed actions
	badSvc := call("service", `{"action":"restart; rm -rf /"}`)
	if badSvc["ok"] != false {
		t.Fatalf("expected invalid service action rejected, got %+v", badSvc)
	}

	// 7. logs returns tailed lines with default signaling URL redacted
	logResp := call("logs", `{"lines":10}`)
	logText, _ := logResp["text"].(string)
	if logResp["ok"] != true || !strings.Contains(logText, `agent online`) {
		t.Fatalf("logs = %+v", logResp)
	}
	if strings.Contains(logText, defaultServerURL) || !strings.Contains(logText, "url=<official>") {
		t.Fatalf("logs leaked default signaling URL: %q", logText)
	}

	// 8. logout stops service and removes session
	actions = nil
	logoutResp := call("logout", `{}`)
	if logoutResp["ok"] != true {
		t.Fatalf("logout = %+v", logoutResp)
	}
	if _, err := os.Stat(filepath.Join(cfgDir, "session.json")); !os.IsNotExist(err) {
		t.Fatalf("expected session.json removed after logout, err=%v", err)
	}
	if !reflect.DeepEqual(actions, []string{"stop"}) {
		t.Fatalf("logout actions = %v, want [stop]", actions)
	}
}
