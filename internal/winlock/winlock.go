package winlock

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const ServiceName = "DeskPeerService"

type ServiceStatus string

const (
	ServiceNotInstalled ServiceStatus = "not_installed"
	ServiceStopped      ServiceStatus = "stopped"
	ServiceStarting     ServiceStatus = "starting"
	ServiceRunning      ServiceStatus = "running"
	ServiceUnknown      ServiceStatus = "unknown"
)

type CredStatus struct {
	Configured bool
	Path       string
}

var (
	ErrUnsupported         = errors.New("Windows lock screen unlock is only supported on Windows")
	ErrNotLocked           = errors.New("Windows session is not on the lock screen")
	ErrSecureDesktopDenied = errors.New("Windows lock screen or UAC secure desktop requires DeskPeer System Service")
)

// ValidateCredential validates a local Windows sign-in password or PIN without
// altering internal whitespace or character composition.
func ValidateCredential(secret string) error {
	if secret == "" {
		return errors.New("Windows password or PIN cannot be empty")
	}
	if len(secret) > 256 {
		return errors.New("Windows password or PIN is too long")
	}
	return nil
}

// CredentialPath returns the local DPAPI-encrypted lock-screen credential path.
func CredentialPath() string {
	if path := strings.TrimSpace(os.Getenv("DESKPEER_UNLOCK_CRED_PATH")); path != "" {
		if absolute, err := filepath.Abs(path); err == nil {
			return absolute
		}
		return path
	}
	if runtime.GOOS == "windows" {
		if programData := strings.TrimSpace(os.Getenv("ProgramData")); programData != "" {
			dir := filepath.Join(programData, "DeskPeer")
			if dirAccessibleOrCreatable(dir) {
				return filepath.Join(dir, "unlock-cred.bin")
			}
		}
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "DeskPeer", "unlock-cred.bin")
}

// CandidateCredentialPaths returns a deduplicated search order covering the
// configured path, the shared ProgramData path, and the active console user's
// AppData path so credentials saved before or after installing DeskPeerService
// are always found.
func CandidateCredentialPaths(configuredPath, programData, activeConsoleHome string) []string {
	var raw []string
	if p := strings.TrimSpace(configuredPath); p != "" && !IsSystemProfileDir(p) {
		raw = append(raw, p)
	}
	joinWin := func(base string, elems ...string) string {
		base = strings.TrimSpace(base)
		if base == "" {
			return ""
		}
		sep := string(filepath.Separator)
		if strings.Contains(base, "\\") {
			sep = "\\"
		}
		out := strings.TrimRight(base, "\\/")
		for _, elem := range elems {
			out += sep + elem
		}
		return out
	}
	if pd := joinWin(programData, "DeskPeer", "unlock-cred.bin"); pd != "" {
		raw = append(raw, pd)
	}
	if userPath := joinWin(activeConsoleHome, "AppData", "Roaming", "DeskPeer", "unlock-cred.bin"); userPath != "" {
		raw = append(raw, userPath)
	}
	if p := strings.TrimSpace(configuredPath); p != "" && IsSystemProfileDir(p) {
		raw = append(raw, p)
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		key := strings.ToLower(strings.ReplaceAll(p, "\\", "/"))
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, p)
	}
	return out
}

// LoadCredentialFromPaths tries each candidate path in order and returns the
// first readable decrypted unlock credential along with the matched path.
func LoadCredentialFromPaths(paths []string) (string, string, error) {
	var firstErr error
	for _, path := range paths {
		if strings.TrimSpace(path) == "" {
			continue
		}
		secret, err := LoadCredential(path)
		if err == nil && secret != "" {
			return secret, path, nil
		}
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if firstErr == nil {
		firstErr = os.ErrNotExist
	}
	return "", "", firstErr
}

// ServiceDataDir returns the shared ProgramData directory used by DeskPeerService.
func ServiceDataDir() string {
	if runtime.GOOS == "windows" {
		if programData := strings.TrimSpace(os.Getenv("ProgramData")); programData != "" {
			return filepath.Join(programData, "DeskPeer")
		}
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "DeskPeer")
}

func ServiceConfigPath() string {
	return filepath.Join(ServiceDataDir(), "service-agent.json")
}

func ServiceSessionPath() string {
	return filepath.Join(ServiceDataDir(), "service-session.json")
}

func dirAccessibleOrCreatable(dir string) bool {
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		probe, err := os.CreateTemp(dir, ".dp-probe-*")
		if err != nil {
			return false
		}
		name := probe.Name()
		_ = probe.Close()
		_ = os.Remove(name)
		return true
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false
	}
	return true
}

// IsSystemProfileDir reports whether dir points to the Windows LocalSystem profile directory.
func IsSystemProfileDir(dir string) bool {
	normalized := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(dir)), "\\", "/")
	return strings.Contains(normalized, "/system32/config/systemprofile") ||
		strings.Contains(normalized, "/syswow64/config/systemprofile")
}

// buildLockedFileSDDL constructs a protected file DACL granting full access
// only to LocalSystem, Administrators, and (when provided) ownerSID.
func buildLockedFileSDDL(ownerSID string) string {
	sddl := "D:P(A;;FA;;;SY)(A;;FA;;;BA)"
	if owner := strings.TrimSpace(ownerSID); owner != "" {
		sddl += "(A;;FA;;;" + owner + ")"
	}
	return sddl
}
