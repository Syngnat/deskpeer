package hostsession

import (
	"path/filepath"
	"testing"
)

func TestMCPGuardrailPolicyBlacklistWhitelistAndPersistence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mcp-guardrails.json")

	// Missing file returns default blacklist with sensitive apps blocked.
	pol, err := LoadMCPGuardrailPolicy(path)
	if err != nil {
		t.Fatalf("load default policy: %v", err)
	}
	if pol.EffectiveMode() != MCPGuardrailModeBlacklist {
		t.Fatalf("expected blacklist mode, got %q", pol.EffectiveMode())
	}
	if !pol.EffectiveAllowDestructiveFS() {
		t.Fatalf("expected AllowDestructiveFS default true")
	}
	if ok, rule := pol.CheckWindow("WeChat.exe", "微信"); ok || rule != "wechat" {
		t.Fatalf("expected WeChat blocked by default blacklist, got ok=%v rule=%q", ok, rule)
	}
	if ok, rule := pol.CheckWindow("1Password.exe", "Vault"); ok || rule != "1password" {
		t.Fatalf("expected 1Password blocked by default blacklist, got ok=%v rule=%q", ok, rule)
	}
	if ok, rule := pol.CheckWindow("Code.exe", "deskpeer - Visual Studio Code"); !ok || rule != "" {
		t.Fatalf("expected VS Code allowed in default blacklist, got ok=%v rule=%q", ok, rule)
	}

	// Switch to strict whitelist mode + custom rules + disable destructive FS.
	pol.Mode = MCPGuardrailModeWhitelist
	if !pol.AddAppRule(MCPGuardrailModeWhitelist, "Code.exe") {
		t.Fatalf("expected AddAppRule to add code")
	}
	if pol.AddAppRule(MCPGuardrailModeWhitelist, "code") {
		t.Fatalf("expected duplicate app rule ignored")
	}
	pol.SetAllowDestructiveFS(false)
	if err := SaveMCPGuardrailPolicy(path, pol); err != nil {
		t.Fatalf("save guardrail policy: %v", err)
	}

	reloaded, err := LoadMCPGuardrailPolicy(path)
	if err != nil {
		t.Fatalf("reload guardrail policy: %v", err)
	}
	if reloaded.EffectiveMode() != MCPGuardrailModeWhitelist || reloaded.EffectiveAllowDestructiveFS() {
		t.Fatalf("reloaded policy mismatch: %+v", reloaded)
	}
	if ok, rule := reloaded.CheckWindow("Code.exe", "Editor"); !ok || rule != "code" {
		t.Fatalf("expected Code.exe allowed in whitelist, got ok=%v rule=%q", ok, rule)
	}
	if ok, rule := reloaded.CheckWindow("notepad.exe", "Untitled"); ok || rule != "whitelist" {
		t.Fatalf("expected notepad blocked in whitelist, got ok=%v rule=%q", ok, rule)
	}
	if !reloaded.RemoveAppRule(MCPGuardrailModeWhitelist, "code") {
		t.Fatalf("expected RemoveAppRule true")
	}
	if ok, _ := reloaded.CheckWindow("Code.exe", "Editor"); ok {
		t.Fatalf("expected Code.exe blocked after removal from whitelist")
	}
}

func TestMCPAuditTimelineAppendRingBufferAndClear(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mcp-audit-timeline.json")

	for i := 0; i < MaxMCPAuditEntries+15; i++ {
		if err := AppendMCPAuditEntry(path, MCPAuditEntry{
			Timestamp: int64(1798300000 + i),
			Kind:      "ui",
			TargetApp: "Code.exe",
			Summary:   "MCP action entry",
			Blocked:   i%10 == 0,
		}); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}
	all, err := LoadMCPAuditTimeline(path, 0)
	if err != nil {
		t.Fatalf("load timeline: %v", err)
	}
	if len(all) != MaxMCPAuditEntries {
		t.Fatalf("expected capped %d entries, got %d", MaxMCPAuditEntries, len(all))
	}
	if all[0].Timestamp != int64(1798300000+MaxMCPAuditEntries+14) {
		t.Fatalf("expected newest entry first, got ts=%d", all[0].Timestamp)
	}
	top5, err := LoadMCPAuditTimeline(path, 5)
	if err != nil || len(top5) != 5 {
		t.Fatalf("expected top 5 entries, got %d err=%v", len(top5), err)
	}
	if err := ClearMCPAuditTimeline(path); err != nil {
		t.Fatalf("clear timeline: %v", err)
	}
	afterClear, err := LoadMCPAuditTimeline(path, 10)
	if err != nil || len(afterClear) != 0 {
		t.Fatalf("expected empty timeline after clear, got %d err=%v", len(afterClear), err)
	}
}
