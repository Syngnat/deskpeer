package hostsession

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/winlock"
)

const (
	MCPGuardrailVersion       = 1
	MCPGuardrailModeBlacklist = "blacklist"
	MCPGuardrailModeWhitelist = "whitelist"
)

// DefaultBlockedMCPApps is the built-in sensitive application blacklist applied
// when MCPGuardrailPolicy is in default blacklist mode. Users can add, remove,
// or reset entries from Settings -> AI Agent.
func DefaultBlockedMCPApps() []string {
	return []string{
		"1password",
		"bitwarden",
		"keepass",
		"keepassxc",
		"lastpass",
		"dashlane",
		"enpass",
		"keychain",
		"wechat",
		"weixin",
		"alipay",
		"telegram",
		"signal",
		"metamask",
		"ledger",
		"trezor",
		"bank",
		"wallet",
	}
}

// MCPGuardrailPolicy controls which host applications and destructive file
// operations external AI MCP clients are allowed to interact with.
type MCPGuardrailPolicy struct {
	Version            int      `json:"version"`
	Mode               string   `json:"mode"` // "blacklist" (default) | "whitelist"
	BlockedApps        []string `json:"blocked_apps,omitempty"`
	AllowedApps        []string `json:"allowed_apps,omitempty"`
	AllowDestructiveFS *bool    `json:"allow_destructive_fs,omitempty"`
	UpdatedAt          int64    `json:"updated_at,omitempty"`
}

// DefaultMCPGuardrailPolicy returns the recommended default policy: blacklist
// mode with built-in sensitive apps blocked and confirmed file deletion allowed.
func DefaultMCPGuardrailPolicy() MCPGuardrailPolicy {
	allowDel := true
	return MCPGuardrailPolicy{
		Version:            MCPGuardrailVersion,
		Mode:               MCPGuardrailModeBlacklist,
		BlockedApps:        DefaultBlockedMCPApps(),
		AllowDestructiveFS: &allowDel,
	}
}

// EffectiveMode returns a normalized guardrail mode ("blacklist" or "whitelist").
func (p MCPGuardrailPolicy) EffectiveMode() string {
	if strings.EqualFold(strings.TrimSpace(p.Mode), MCPGuardrailModeWhitelist) {
		return MCPGuardrailModeWhitelist
	}
	return MCPGuardrailModeBlacklist
}

// EffectiveAllowDestructiveFS reports whether confirmed destructive file
// operations (such as files_delete with confirm=true) are allowed.
func (p MCPGuardrailPolicy) EffectiveAllowDestructiveFS() bool {
	if p.AllowDestructiveFS == nil {
		return true
	}
	return *p.AllowDestructiveFS
}

// SetAllowDestructiveFS sets the explicit destructive-FS switch.
func (p *MCPGuardrailPolicy) SetAllowDestructiveFS(allow bool) {
	v := allow
	p.AllowDestructiveFS = &v
}

// Normalize sanitizes mode and deduplicates case-insensitively while preserving order.
func (p MCPGuardrailPolicy) Normalize() MCPGuardrailPolicy {
	out := p
	if out.Version < MCPGuardrailVersion {
		out.Version = MCPGuardrailVersion
	}
	out.Mode = out.EffectiveMode()
	out.BlockedApps = normalizeAppRules(out.BlockedApps)
	out.AllowedApps = normalizeAppRules(out.AllowedApps)
	if out.AllowDestructiveFS == nil {
		v := true
		out.AllowDestructiveFS = &v
	}
	return out
}

func normalizeAppRules(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		clean := normalizeAppRuleToken(item)
		if clean == "" {
			continue
		}
		if _, dup := seen[clean]; dup {
			continue
		}
		seen[clean] = struct{}{}
		out = append(out, clean)
		if len(out) >= 128 {
			break
		}
	}
	return out
}

func normalizeAppRuleToken(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.TrimSuffix(s, ".exe")
	s = strings.TrimSuffix(s, ".app")
	return strings.TrimSpace(s)
}

func matchesAppRule(rule, app, title string) bool {
	tok := normalizeAppRuleToken(rule)
	if tok == "" {
		return false
	}
	appNorm := normalizeAppRuleToken(app)
	titleLower := strings.ToLower(strings.TrimSpace(title))
	if appNorm != "" && (appNorm == tok || strings.Contains(appNorm, tok)) {
		return true
	}
	if titleLower != "" && strings.Contains(titleLower, tok) {
		return true
	}
	return false
}

// CheckWindow evaluates whether an AI MCP client may operate on a window with
// the given executable/application name and window title.
func (p MCPGuardrailPolicy) CheckWindow(app, title string) (allowed bool, matchedRule string) {
	norm := p.Normalize()
	if norm.Mode == MCPGuardrailModeWhitelist {
		for _, rule := range norm.AllowedApps {
			if matchesAppRule(rule, app, title) {
				return true, rule
			}
		}
		return false, "whitelist"
	}
	for _, rule := range norm.BlockedApps {
		if matchesAppRule(rule, app, title) {
			return false, rule
		}
	}
	return true, ""
}

// AddAppRule adds an app token to the currently active list (or explicit mode list).
func (p *MCPGuardrailPolicy) AddAppRule(mode, rule string) bool {
	tok := normalizeAppRuleToken(rule)
	if tok == "" {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(mode), MCPGuardrailModeWhitelist) {
		if slices.Contains(normalizeAppRules(p.AllowedApps), tok) {
			return false
		}
		p.AllowedApps = normalizeAppRules(append(p.AllowedApps, tok))
		return true
	}
	if slices.Contains(normalizeAppRules(p.BlockedApps), tok) {
		return false
	}
	p.BlockedApps = normalizeAppRules(append(p.BlockedApps, tok))
	return true
}

// RemoveAppRule removes an app token from the specified list.
func (p *MCPGuardrailPolicy) RemoveAppRule(mode, rule string) bool {
	tok := normalizeAppRuleToken(rule)
	if tok == "" {
		return false
	}
	filter := func(in []string) ([]string, bool) {
		out := make([]string, 0, len(in))
		removed := false
		for _, item := range in {
			if normalizeAppRuleToken(item) == tok {
				removed = true
				continue
			}
			out = append(out, item)
		}
		return out, removed
	}
	if strings.EqualFold(strings.TrimSpace(mode), MCPGuardrailModeWhitelist) {
		next, removed := filter(p.AllowedApps)
		p.AllowedApps = next
		return removed
	}
	next, removed := filter(p.BlockedApps)
	p.BlockedApps = next
	return removed
}

// MCPGuardrailPolicyPath returns the default per-user path for mcp-guardrails.json.
func MCPGuardrailPolicyPath() string {
	if path := strings.TrimSpace(os.Getenv("DESKPEER_MCP_GUARDRAILS_PATH")); path != "" {
		if abs, err := filepath.Abs(path); err == nil {
			return abs
		}
		return path
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "DeskPeer", "mcp-guardrails.json")
}

// EffectiveMCPGuardrailPolicyPath redirects LocalSystem paths to the active
// console user's Roaming AppData DeskPeer directory on Windows.
func EffectiveMCPGuardrailPolicyPath() string {
	configured := MCPGuardrailPolicyPath()
	if strings.TrimSpace(os.Getenv("DESKPEER_MCP_GUARDRAILS_PATH")) != "" {
		return configured
	}
	if !winlock.IsRunningAsSystem() {
		return configured
	}
	home, _ := winlock.ActiveConsoleUserHomeDir()
	return resolveConsoleConfigPath(configured, home, true, "mcp-guardrails.json")
}

func resolveConsoleConfigPath(configuredPath, activeConsoleHome string, isSystem bool, filename string) string {
	trimmed := strings.TrimSpace(configuredPath)
	home := strings.TrimSpace(activeConsoleHome)
	if !isSystem || home == "" {
		return trimmed
	}
	normalized := strings.ReplaceAll(strings.ToLower(trimmed), "\\", "/")
	inSystemProfile := trimmed == "" ||
		strings.Contains(normalized, "/system32/config/systemprofile") ||
		strings.Contains(normalized, "/syswow64/config/systemprofile")
	if !inSystemProfile {
		return trimmed
	}
	sep := string(filepath.Separator)
	if strings.Contains(home, "\\") {
		sep = "\\"
	}
	home = strings.TrimRight(home, "\\/")
	return home + sep + "AppData" + sep + "Roaming" + sep + "DeskPeer" + sep + filename
}

// LoadMCPGuardrailPolicy loads mcp-guardrails.json, returning defaults when absent.
func LoadMCPGuardrailPolicy(path string) (MCPGuardrailPolicy, error) {
	if strings.TrimSpace(path) == "" {
		return DefaultMCPGuardrailPolicy(), errors.New("mcp guardrail policy path is required")
	}
	var data []byte
	err := winlock.WithActiveConsoleUserFS(func() error {
		var rErr error
		data, rErr = os.ReadFile(path)
		return rErr
	})
	if errors.Is(err, os.ErrNotExist) {
		return DefaultMCPGuardrailPolicy(), nil
	}
	if err != nil {
		return DefaultMCPGuardrailPolicy(), fmt.Errorf("read mcp guardrail policy: %w", err)
	}
	var policy MCPGuardrailPolicy
	if err := json.Unmarshal(data, &policy); err != nil {
		return DefaultMCPGuardrailPolicy(), fmt.Errorf("decode mcp guardrail policy: %w", err)
	}
	return policy.Normalize(), nil
}

// SaveMCPGuardrailPolicy writes mcp-guardrails.json atomically with 0600 permissions.
func SaveMCPGuardrailPolicy(path string, policy MCPGuardrailPolicy) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("mcp guardrail policy path is required")
	}
	policy = policy.Normalize()
	policy.UpdatedAt = time.Now().UTC().Unix()
	raw, err := json.MarshalIndent(policy, "", "  ")
	if err != nil {
		return fmt.Errorf("encode mcp guardrail policy: %w", err)
	}
	raw = append(raw, '\n')
	return winlock.WithActiveConsoleUserFS(func() error {
		dir := filepath.Dir(path)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create mcp guardrail dir: %w", err)
		}
		tmp, err := os.CreateTemp(dir, ".mcp-guardrails-*.tmp")
		if err != nil {
			return fmt.Errorf("create temp guardrail file: %w", err)
		}
		tmpName := tmp.Name()
		if _, err := tmp.Write(raw); err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
			return err
		}
		if err := tmp.Chmod(0o600); err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
			return err
		}
		if err := tmp.Close(); err != nil {
			_ = os.Remove(tmpName)
			return err
		}
		if err := os.Rename(tmpName, path); err != nil {
			_ = os.Remove(tmpName)
			return err
		}
		return nil
	})
}
