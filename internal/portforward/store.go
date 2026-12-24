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

const (
	storeSchemaVersion = 2
	GlobalRuleIDPrefix = "global:"
)

// GlobalRuleOverride stores per-device overrides applied on top of a global
// template rule without mutating the shared global rule or other devices.
type GlobalRuleOverride struct {
	Enabled    *bool  `json:"enabled,omitempty"`
	LocalHost  string `json:"local_host,omitempty"`
	LocalPort  int    `json:"local_port,omitempty"`
	RemoteHost string `json:"remote_host,omitempty"`
	RemotePort int    `json:"remote_port,omitempty"`
}

// IsEmpty reports whether no override fields are set.
func (o GlobalRuleOverride) IsEmpty() bool {
	return o.Enabled == nil &&
		strings.TrimSpace(o.LocalHost) == "" &&
		o.LocalPort <= 0 &&
		strings.TrimSpace(o.RemoteHost) == "" &&
		o.RemotePort <= 0
}

// DeviceConfig controls how one device inherits and overrides global rules.
type DeviceConfig struct {
	InheritGlobal   *bool                         `json:"inherit_global,omitempty"`
	GlobalOverrides map[string]GlobalRuleOverride `json:"global_overrides,omitempty"`
}

// EffectiveInheritGlobal returns whether global rules are inherited (default true).
func (c DeviceConfig) EffectiveInheritGlobal() bool {
	return c.InheritGlobal == nil || *c.InheritGlobal
}

// StoreData is the two-layer port-forwarding persistence snapshot:
// global template rules + per-device dedicated rules + per-device inheritance/overrides.
type StoreData struct {
	Version       int                     `json:"version"`
	Rules         []Rule                  `json:"rules"`
	GlobalRules   []Rule                  `json:"global_rules,omitempty"`
	DeviceConfigs map[string]DeviceConfig `json:"device_configs,omitempty"`
}

// EffectiveRule represents one resolved rule ready to sync to a device's Mux.
type EffectiveRule struct {
	Rule         Rule
	IsGlobal     bool
	GlobalRuleID string
	Overridden   bool
}

// GlobalRuntimeRuleID builds the device-scoped runtime ID for an inherited global rule.
func GlobalRuntimeRuleID(globalID string) string {
	return GlobalRuleIDPrefix + strings.TrimSpace(globalID)
}

// ParseGlobalRuntimeRuleID extracts the underlying global template rule ID if prefixed.
func ParseGlobalRuntimeRuleID(ruleID string) (string, bool) {
	trimmed := strings.TrimSpace(ruleID)
	if !strings.HasPrefix(trimmed, GlobalRuleIDPrefix) {
		return "", false
	}
	gid := strings.TrimSpace(strings.TrimPrefix(trimmed, GlobalRuleIDPrefix))
	if gid == "" {
		return "", false
	}
	return gid, true
}

// DefaultStorePath resolves the persisted port-forward rule file.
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

// LoadStore reads the complete two-layer port-forwarding store from path.
// Missing files return an empty StoreData without error; v1 files without
// global_rules/device_configs decode cleanly.
func LoadStore(path string) (StoreData, error) {
	if strings.TrimSpace(path) == "" {
		return StoreData{}, errors.New("port forward store path is required")
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return StoreData{Version: storeSchemaVersion}, nil
	}
	if err != nil {
		return StoreData{}, fmt.Errorf("read port forward rules: %w", err)
	}
	var doc StoreData
	if err := json.Unmarshal(data, &doc); err != nil {
		return StoreData{}, fmt.Errorf("decode port forward rules: %w", err)
	}
	return normalizeStoreData(doc), nil
}

func normalizeStoreData(doc StoreData) StoreData {
	out := StoreData{
		Version: storeSchemaVersion,
	}

	seenDev := make(map[string]bool, len(doc.Rules))
	for _, r := range doc.Rules {
		r = NormalizeRule(r)
		if r.ID == "" || r.DeviceID == "" || strings.HasPrefix(r.ID, GlobalRuleIDPrefix) || seenDev[r.ID] {
			continue
		}
		if ValidateRule(r) != nil {
			continue
		}
		seenDev[r.ID] = true
		out.Rules = append(out.Rules, r)
	}

	seenGlobal := make(map[string]bool, len(doc.GlobalRules))
	for _, g := range doc.GlobalRules {
		g = NormalizeRule(g)
		g.DeviceID = ""
		if g.ID == "" || strings.HasPrefix(g.ID, GlobalRuleIDPrefix) || seenGlobal[g.ID] {
			continue
		}
		if ValidateRule(g) != nil {
			continue
		}
		seenGlobal[g.ID] = true
		out.GlobalRules = append(out.GlobalRules, g)
	}

	if len(doc.DeviceConfigs) > 0 {
		cfgs := make(map[string]DeviceConfig, len(doc.DeviceConfigs))
		for devID, cfg := range doc.DeviceConfigs {
			devID = strings.TrimSpace(devID)
			if devID == "" {
				continue
			}
			cleanCfg := DeviceConfig{InheritGlobal: cfg.InheritGlobal}
			if len(cfg.GlobalOverrides) > 0 {
				ovs := make(map[string]GlobalRuleOverride, len(cfg.GlobalOverrides))
				for gid, ov := range cfg.GlobalOverrides {
					gid = strings.TrimSpace(gid)
					if gid == "" || !seenGlobal[gid] {
						continue
					}
					ov.LocalHost = strings.TrimSpace(ov.LocalHost)
					ov.RemoteHost = strings.TrimSpace(ov.RemoteHost)
					if ov.LocalPort < 0 || ov.LocalPort > 65535 {
						ov.LocalPort = 0
					}
					if ov.RemotePort < 0 || ov.RemotePort > 65535 {
						ov.RemotePort = 0
					}
					if ov.IsEmpty() {
						continue
					}
					ovs[gid] = ov
				}
				if len(ovs) > 0 {
					cleanCfg.GlobalOverrides = ovs
				}
			}
			if cleanCfg.InheritGlobal != nil || len(cleanCfg.GlobalOverrides) > 0 {
				cfgs[devID] = cleanCfg
			}
		}
		if len(cfgs) > 0 {
			out.DeviceConfigs = cfgs
		}
	}
	return out
}

// SaveStore atomically writes the full two-layer store to path with 0600 permissions.
func SaveStore(path string, doc StoreData) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("port forward store path is required")
	}
	clean := normalizeStoreData(doc)
	if clean.Rules == nil {
		clean.Rules = []Rule{}
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create port forward store dir: %w", err)
	}
	data, err := json.MarshalIndent(clean, "", "  ")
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

// LoadRules reads all persisted per-device rules from path (backward-compatible helper).
func LoadRules(path string) ([]Rule, error) {
	doc, err := LoadStore(path)
	if err != nil {
		return nil, err
	}
	return doc.Rules, nil
}

// SaveRules atomically writes per-device rules while preserving existing global rules
// and device inheritance/override configs on disk.
func SaveRules(path string, rules []Rule) error {
	doc, err := LoadStore(path)
	if err != nil {
		doc = StoreData{Version: storeSchemaVersion}
	}
	doc.Rules = rules
	return SaveStore(path, doc)
}

// RulesForDevice returns a cloned slice of device-specific rules belonging to deviceID.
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

// ResolveEffectiveRules merges device-specific rules and (when enabled) inherited
// global template rules with any per-device overrides for deviceID.
func ResolveEffectiveRules(doc StoreData, deviceID string) []EffectiveRule {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return nil
	}
	devRules := RulesForDevice(doc.Rules, deviceID)
	cfg := doc.DeviceConfigs[deviceID]

	out := make([]EffectiveRule, 0, len(devRules)+len(doc.GlobalRules))
	for _, r := range devRules {
		out = append(out, EffectiveRule{
			Rule:     NormalizeRule(r),
			IsGlobal: false,
		})
	}
	if !cfg.EffectiveInheritGlobal() {
		return out
	}
	for _, g := range doc.GlobalRules {
		g = NormalizeRule(g)
		if g.ID == "" {
			continue
		}
		eff := g
		eff.ID = GlobalRuntimeRuleID(g.ID)
		eff.DeviceID = deviceID
		overridden := false
		if ov, ok := cfg.GlobalOverrides[g.ID]; ok {
			if ov.Enabled != nil {
				if *ov.Enabled != g.Enabled {
					overridden = true
				}
				eff.Enabled = *ov.Enabled
			}
			if ov.LocalPort > 0 && ov.LocalPort <= 65535 {
				if ov.LocalPort != g.LocalPort {
					overridden = true
				}
				eff.LocalPort = ov.LocalPort
			}
			if h := strings.TrimSpace(ov.LocalHost); h != "" {
				nh := NormalizeHost(h, g.LocalHost)
				if nh != g.LocalHost {
					overridden = true
				}
				eff.LocalHost = nh
			}
			if ov.RemotePort > 0 && ov.RemotePort <= 65535 {
				if ov.RemotePort != g.RemotePort {
					overridden = true
				}
				eff.RemotePort = ov.RemotePort
			}
			if h := strings.TrimSpace(ov.RemoteHost); h != "" {
				nh := NormalizeHost(h, g.RemoteHost)
				if nh != g.RemoteHost {
					overridden = true
				}
				eff.RemoteHost = nh
			}
		}
		out = append(out, EffectiveRule{
			Rule:         NormalizeRule(eff),
			IsGlobal:     true,
			GlobalRuleID: g.ID,
			Overridden:   overridden,
		})
	}
	return out
}

// EffectiveRulesToPlain extracts the plain Rule slice from EffectiveRules.
func EffectiveRulesToPlain(effective []EffectiveRule) []Rule {
	if len(effective) == 0 {
		return nil
	}
	out := make([]Rule, len(effective))
	for i, er := range effective {
		out[i] = er.Rule
	}
	return out
}

// DetectLocalPortConflict checks whether candidate collides with any other enabled
// forward rule on the same local port (across all provided rules).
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

// DetectGlobalTemplateConflict checks whether a global template rule collides
// with another enabled global template on local port (forward) or remote port (reverse).
func DetectGlobalTemplateConflict(globals []Rule, candidate Rule) (Rule, bool) {
	candidate = NormalizeRule(candidate)
	candidate.DeviceID = ""
	if !candidate.Enabled {
		return Rule{}, false
	}
	if candidate.Direction == DirectionForward {
		return DetectLocalPortConflict(globals, candidate)
	}
	return DetectRemotePortConflict(globals, candidate)
}
