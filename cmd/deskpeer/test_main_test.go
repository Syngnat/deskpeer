package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
)

// TestMain isolates all DeskPeer desktop tests from the real user configuration
// directory (such as ~/Library/Application Support/DeskPeer) and stubs MyGo
// main-thread runtime hooks so headless tests (and their background goroutines)
// never deadlock waiting on mygo.App.Run() or touch real user preferences.
func TestMain(m *testing.M) {
	tmpRoot, err := os.MkdirTemp("", "deskpeer-desktop-test-*")
	if err != nil {
		panic(err)
	}
	envDefaults := map[string]string{
		"DESKPEER_CONTROLLER_IDENTITY_PATH":       filepath.Join(tmpRoot, "controller-identity.json"),
		"DESKPEER_SESSION_PATH":                   filepath.Join(tmpRoot, "session.json"),
		"DESKPEER_UI_PREFS_PATH":                  filepath.Join(tmpRoot, "ui-prefs.json"),
		"DESKPEER_UNATTENDED_PATH":                filepath.Join(tmpRoot, "unattended.json"),
		"DESKPEER_HOST_POLICY_PATH":               filepath.Join(tmpRoot, "host-policy.json"),
		"DESKPEER_HOST_SESSION_PATH":              filepath.Join(tmpRoot, "host-session.json"),
		"DESKPEER_HOST_SESSION_COMMAND_PATH":      filepath.Join(tmpRoot, "host-session-command.json"),
		"DESKPEER_HOST_APPROVAL_PATH":             filepath.Join(tmpRoot, "host-approval.json"),
		"DESKPEER_HOST_APPROVAL_COMMAND_PATH":     filepath.Join(tmpRoot, "host-approval-command.json"),
		"DESKPEER_MANAGED_AGENT_IDENTITY_PATH":    filepath.Join(tmpRoot, "managed-agent-identity.json"),
		"DESKPEER_MANAGED_AGENT_GUEST_CODE_PATH":  filepath.Join(tmpRoot, "managed-guest-code.json"),
		"DESKPEER_MANAGED_AGENT_LOG_PATH":         filepath.Join(tmpRoot, "managed-agent.log"),
		"DESKPEER_CRASH_LOG_PATH":                 filepath.Join(tmpRoot, "deskpeer-crash.log"),
		"DESKPEER_AGENT_CRASH_LOG_PATH":           filepath.Join(tmpRoot, "agent-crash.log"),
		"DESKPEER_PERMISSION_STATUS_PATH":         filepath.Join(tmpRoot, "permission-status.json"),
		"DESKPEER_UNLOCK_CRED_PATH":               filepath.Join(tmpRoot, "unlock-cred.json"),
		"DESKPEER_AGENT_CLI_POLICY_PATH":          filepath.Join(tmpRoot, "agent-cli-policy.json"),
		"DESKPEER_AGENT_CLI_HISTORY_PATH":         filepath.Join(tmpRoot, "agent-cli-sessions.json"),
		"DESKPEER_PORT_FORWARDS_PATH":             filepath.Join(tmpRoot, "port-forwards.json"),
	}
	// Always isolate ProgramData so Windows tests never read or mutate the host's
	// real C:\ProgramData\DeskPeer\service-session.json.
	_ = os.Setenv("ProgramData", filepath.Join(tmpRoot, "programdata"))
	for k, v := range envDefaults {
		if os.Getenv(k) == "" {
			_ = os.Setenv(k, v)
		}
	}

	appLocale = func() string { return "en" }
	appChosenLocale = func() string { return "en" }
	appSetLocale = func(string) {}
	appVersion = func() string { return "0.0.0-test" }
	appSetThemeSource = func(mygo.ThemeSource) {}
	appSaveAppearance = func(int) error { return nil }
	appGetCloseToTrayPref = func(*bool) bool { return false }
	appSetCloseToTrayPref = func(bool) error { return nil }
	releaseSessionOSMemoryFn = func() {}
	releaseStartupOSMemoryFn = func() {}

	code := m.Run()
	_ = os.RemoveAll(tmpRoot)
	os.Exit(code)
}
