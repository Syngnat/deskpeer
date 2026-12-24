package portforward

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const storeSchemaVersion = 1

type ruleFile struct {
	Version int    `json:"version"`
	Rules   []Rule `json:"rules"`
}

// DefaultStorePath resolves the persisted per-device port-forward rule file.
func DefaultStorePath() string {
	if custom := strings.TrimSpace(os.Getenv("DESKPEER_PORT_FORWARDS_PATH")); custom != "" {
		return custom
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "DeskPeer", "port-forwards.json")
}

// LoadRules reads all persisted port forwarding rules from path.
// Missing or unreadable files return an empty slice without error on NotExist.
func LoadRules(path string) ([]Rule, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("port forward store path is required")
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read port forward rules: %w", err)
	}
	var doc ruleFile
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("decode port forward rules: %w", err)
	}
	seen := make(map[string]bool, len(doc.Rules))
	out := make([]Rule, 0, len(doc.Rules))
	for _, r := range doc.Rules {
		r = NormalizeRule(r)
		if r.ID == "" || r.DeviceID == "" || seen[r.ID] {
			continue
		}
		if ValidateRule(r) != nil {
			continue
		}
		seen[r.ID] = true
		out = append(out, r)
	}
	return out, nil
}

// SaveRules atomically writes rules to path with 0600 permissions.
func SaveRules(path string, rules []Rule) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("port forward store path is required")
	}
	normalized := make([]Rule, 0, len(rules))
	for _, r := range rules {
		r = NormalizeRule(r)
		if r.ID == "" || r.DeviceID == "" {
			continue
		}
		normalized = append(normalized, r)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create port forward store dir: %w", err)
	}
	data, err := json.MarshalIndent(ruleFile{
		Version: storeSchemaVersion,
		Rules:   normalized,
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode port forward rules: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".port-forwards-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp port forward store: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	var renameErr error
	for attempt := 0; attempt < 5; attempt++ {
		renameErr = os.Rename(tmpName, path)
		if renameErr == nil {
			return nil
		}
		if attempt < 4 {
			time.Sleep(25 * time.Millisecond)
		}
	}
	return renameErr
}

// RulesForDevice returns a cloned slice of rules belonging to deviceID.
func RulesForDevice(all []Rule, deviceID string) []Rule {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return nil
	}
	var out []Rule
	for _, r := range all {
		if r.DeviceID == deviceID {
			out = append(out, r)
		}
	}
	return out
}

// DetectLocalPortConflict checks whether candidate collides with any other enabled
// forward rule on the same local port (across all devices).
func DetectLocalPortConflict(all []Rule, candidate Rule) (Rule, bool) {
	candidate = NormalizeRule(candidate)
	if candidate.Direction != DirectionForward || !candidate.Enabled {
		return Rule{}, false
	}
	for _, existing := range all {
		existing = NormalizeRule(existing)
		if existing.ID == candidate.ID || !existing.Enabled || existing.Direction != DirectionForward {
			continue
		}
		if existing.LocalPort != candidate.LocalPort {
			continue
		}
		if existing.LocalHost == candidate.LocalHost || IsWildcardBind(existing.LocalHost) || IsWildcardBind(candidate.LocalHost) {
			return existing, true
		}
	}
	return Rule{}, false
}

// DetectRemotePortConflict checks whether candidate collides with any other enabled
// reverse rule on the same device and remote port.
func DetectRemotePortConflict(all []Rule, candidate Rule) (Rule, bool) {
	candidate = NormalizeRule(candidate)
	if candidate.Direction != DirectionReverse || !candidate.Enabled {
		return Rule{}, false
	}
	for _, existing := range all {
		existing = NormalizeRule(existing)
		if existing.ID == candidate.ID || existing.DeviceID != candidate.DeviceID || !existing.Enabled || existing.Direction != DirectionReverse {
			continue
		}
		if existing.RemotePort != candidate.RemotePort {
			continue
		}
		if existing.RemoteHost == candidate.RemoteHost || IsWildcardBind(existing.RemoteHost) || IsWildcardBind(candidate.RemoteHost) {
			return existing, true
		}
	}
	return Rule{}, false
}
