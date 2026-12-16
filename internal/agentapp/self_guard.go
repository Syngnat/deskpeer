package agentapp

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/winlock"
)

const errSelfControlRejected = "Cannot remotely control this computer from itself."

func (a *agent) isSelfControlRequest(controllerDeviceID string) bool {
	if envFlag("DESKPEER_ALLOW_SELF_CONTROL") {
		return false
	}
	controllerID := strings.TrimSpace(controllerDeviceID)
	if controllerID == "" {
		return false
	}
	if localID := strings.TrimSpace(a.localDeviceID()); localID != "" && controllerID == localID {
		return true
	}
	for _, path := range localControllerIdentityPaths(identityPath()) {
		id, err := identity.Load(path)
		if err != nil {
			continue
		}
		if strings.TrimSpace(id.DeviceID) == controllerID {
			return true
		}
	}
	return false
}

func localControllerIdentityPaths(agentIdentityPath string) []string {
	var out []string
	seen := make(map[string]bool)
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		if seen[clean] {
			return
		}
		seen[clean] = true
		out = append(out, clean)
	}

	if explicit := strings.TrimSpace(os.Getenv("DESKPEER_CONTROLLER_IDENTITY_PATH")); explicit != "" {
		add(explicit)
	}
	cleanAgent := filepath.Clean(strings.TrimSpace(agentIdentityPath))
	if cleanAgent != "" && cleanAgent != "." && !strings.EqualFold(filepath.Base(cleanAgent), "identity.json") {
		if dir := filepath.Dir(cleanAgent); dir != "" && dir != "." {
			add(filepath.Join(dir, "identity.json"))
		}
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && strings.TrimSpace(cfgDir) != "" {
		add(filepath.Join(strings.TrimSpace(cfgDir), "DeskPeer", "identity.json"))
	}
	if runtime.GOOS == "windows" && winlock.IsRunningAsSystem() {
		if home, err := winlock.ActiveConsoleUserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
			add(filepath.Join(strings.TrimSpace(home), "AppData", "Roaming", "DeskPeer", "identity.json"))
		}
	}
	return out
}
