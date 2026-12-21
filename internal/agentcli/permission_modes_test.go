package agentcli

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestUnifiedPermissionModesEffectiveAcrossAllCLIs(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "cli")

	// 1. Every built-in CLI advertises the exact same 3-tier unified shell.
	wantModes := []string{ModeAsk, ModeApproveForMe, ModeFullAccess}
	for _, spec := range builtInSpecs {
		if !reflect.DeepEqual(spec.Modes, wantModes) || spec.DefaultMode != ModeAsk {
			t.Fatalf("builtInSpec %q = (modes=%#v, default=%q), want (%#v, %q)", spec.ID, spec.Modes, spec.DefaultMode, wantModes, ModeAsk)
		}
	}

	// Custom CLI also advertises the unified 3-tier shell.
	custom := detectCustom(context.Background(), AgentConfig{
		ID:         "mycli",
		Name:       "My CLI",
		Kind:       KindCustom,
		BinaryPath: bin,
		Enabled:    true,
		CustomMode: CustomModePromptFlag,
		PromptArgs: []string{"--prompt", "{{prompt}}"},
	}, nil, "darwin", func(context.Context, string) (string, bool) { return "1.0", true })
	if !reflect.DeepEqual(custom.Modes, wantModes) || custom.DefaultMode != ModeAsk {
		t.Fatalf("custom agent = (modes=%#v, default=%q), want (%#v, %q)", custom.Modes, custom.DefaultMode, wantModes, ModeAsk)
	}

	// 2. Codex CLI (modern, legacy, and minimal fallback) translates each tier to real effective flags.
	modernCodex := DetectedAgent{
		ID: KindCodex, Kind: KindCodex, BinaryPath: bin, Available: true, Enabled: true,
		Capabilities: CLICapabilities{Probed: true, CodexApproveForMe: true, CodexBypassSandbox: true},
	}
	codexAd, _ := AdapterFor(modernCodex)
	for _, tc := range []struct {
		mode string
		want []string
	}{
		{ModeAsk, []string{"--sandbox", "workspace-write"}},
		{ModeApproveForMe, []string{"--approve-for-me"}},
		{ModeFullAccess, []string{"--dangerously-bypass-approvals-and-sandbox"}},
	} {
		_, streamArgs, err := codexAd.BuildStreamCmd(modernCodex, CommandRequest{Cwd: dir, Prompt: "hi", Mode: tc.mode})
		if err != nil {
			t.Fatalf("codex stream(%s): %v", tc.mode, err)
		}
		if !containsSubslice(streamArgs, tc.want) {
			t.Fatalf("codex stream(%s) = %#v, want subslice %#v", tc.mode, streamArgs, tc.want)
		}
		_, ptyArgs, err := codexAd.BuildPTYCmd(modernCodex, CommandRequest{Cwd: dir, Mode: tc.mode})
		if err != nil {
			t.Fatalf("codex pty(%s): %v", tc.mode, err)
		}
		if !containsSubslice(ptyArgs, tc.want) {
			t.Fatalf("codex pty(%s) = %#v, want subslice %#v", tc.mode, ptyArgs, tc.want)
		}
	}
	fallbackCodex := modernCodex
	fallbackCodex.Capabilities = CLICapabilities{Probed: true, CodexFullAuto: true, CodexBypassSandbox: false}
	_, fbApprove, err := codexAd.BuildStreamCmd(fallbackCodex, CommandRequest{Cwd: dir, Prompt: "hi", Mode: ModeApproveForMe})
	if err != nil || !containsArg(fbApprove, "--full-auto") {
		t.Fatalf("legacy codex approve-for-me = %#v, err=%v", fbApprove, err)
	}
	_, fbFull, err := codexAd.BuildStreamCmd(fallbackCodex, CommandRequest{Cwd: dir, Prompt: "hi", Mode: ModeFullAccess})
	if err != nil || !containsSubslice(fbFull, []string{"--sandbox", "danger-full-access"}) {
		t.Fatalf("codex without bypass flag full-access = %#v, err=%v", fbFull, err)
	}

	// 3. Claude Code CLI translates all 3 tiers cleanly (with & without probed auto/bypass flags).
	modernClaude := DetectedAgent{
		ID: KindClaude, Kind: KindClaude, BinaryPath: bin, Available: true, Enabled: true,
		Capabilities: CLICapabilities{Probed: true, ClaudeAutoMode: true, ClaudeBypassPermissions: true, ClaudeSkipPermissions: true},
	}
	claudeAd, _ := AdapterFor(modernClaude)
	for _, tc := range []struct {
		mode string
		want []string
	}{
		{ModeAsk, []string{"--permission-mode", "acceptEdits"}},
		{ModeApproveForMe, []string{"--permission-mode", "auto"}},
		{ModeFullAccess, []string{"--permission-mode", "bypassPermissions"}},
	} {
		_, sArgs, err := claudeAd.BuildStreamCmd(modernClaude, CommandRequest{Cwd: dir, Prompt: "hi", Mode: tc.mode})
		if err != nil || !containsSubslice(sArgs, tc.want) {
			t.Fatalf("claude stream(%s) = %#v, err=%v, want %#v", tc.mode, sArgs, err, tc.want)
		}
		_, pArgs, err := claudeAd.BuildPTYCmd(modernClaude, CommandRequest{Cwd: dir, Mode: tc.mode})
		if err != nil || !containsSubslice(pArgs, tc.want) {
			t.Fatalf("claude pty(%s) = %#v, err=%v, want %#v", tc.mode, pArgs, err, tc.want)
		}
	}
	legacyClaude := modernClaude
	legacyClaude.Capabilities = CLICapabilities{Probed: true, ClaudeAutoMode: false, ClaudeBypassPermissions: false, ClaudeSkipPermissions: true}
	_, clApprove, err := claudeAd.BuildStreamCmd(legacyClaude, CommandRequest{Cwd: dir, Prompt: "hi", Mode: ModeApproveForMe})
	if err != nil || !containsSubslice(clApprove, []string{"--permission-mode", "acceptEdits"}) {
		t.Fatalf("legacy claude approve-for-me = %#v, err=%v", clApprove, err)
	}
	_, clFull, err := claudeAd.BuildStreamCmd(legacyClaude, CommandRequest{Cwd: dir, Prompt: "hi", Mode: ModeFullAccess})
	if err != nil || !containsArg(clFull, "--dangerously-skip-permissions") {
		t.Fatalf("legacy claude full-access = %#v, err=%v", clFull, err)
	}

	// 4. Antigravity (agy) translates all 3 tiers (including --dangerously-skip-permissions for full-access).
	agyAgent := DetectedAgent{
		ID: KindAgy, Kind: KindAgy, BinaryPath: bin, Available: true, Enabled: true,
		Capabilities: CLICapabilities{Probed: true, AgySkipPermissions: true},
	}
	agyAd, _ := AdapterFor(agyAgent)
	_, agyAsk, err := agyAd.BuildStreamCmd(agyAgent, CommandRequest{Cwd: dir, Prompt: "hi", Mode: ModeAsk})
	if err != nil || !containsSubslice(agyAsk, []string{"--mode", "accept-edits"}) || containsArg(agyAsk, "--dangerously-skip-permissions") {
		t.Fatalf("agy ask = %#v, err=%v", agyAsk, err)
	}
	_, agyApprove, err := agyAd.BuildStreamCmd(agyAgent, CommandRequest{Cwd: dir, Prompt: "hi", Mode: ModeApproveForMe})
	if err != nil || !containsSubslice(agyApprove, []string{"--mode", "auto"}) || containsArg(agyApprove, "--dangerously-skip-permissions") {
		t.Fatalf("agy approve-for-me = %#v, err=%v", agyApprove, err)
	}
	_, agyFull, err := agyAd.BuildStreamCmd(agyAgent, CommandRequest{Cwd: dir, Prompt: "hi", Mode: ModeFullAccess})
	if err != nil || !containsSubslice(agyFull, []string{"--mode", "auto"}) || !containsArg(agyFull, "--dangerously-skip-permissions") {
		t.Fatalf("agy full-access = %#v, err=%v", agyFull, err)
	}

	// 5. Grok Build translates all 3 tiers.
	grokAgent := DetectedAgent{
		ID: KindGrok, Kind: KindGrok, BinaryPath: bin, Available: true, Enabled: true,
		Capabilities: CLICapabilities{Probed: true, GrokPermissionMode: true, GrokAlwaysApprove: true},
	}
	grokAd, _ := AdapterFor(grokAgent)
	_, grokAsk, err := grokAd.BuildStreamCmd(grokAgent, CommandRequest{Cwd: dir, Prompt: "hi", Mode: ModeAsk})
	if err != nil || !containsSubslice(grokAsk, []string{"--permission-mode", "acceptEdits"}) {
		t.Fatalf("grok ask = %#v, err=%v", grokAsk, err)
	}
	_, grokApprove, err := grokAd.BuildStreamCmd(grokAgent, CommandRequest{Cwd: dir, Prompt: "hi", Mode: ModeApproveForMe})
	if err != nil || !containsSubslice(grokApprove, []string{"--permission-mode", "auto"}) {
		t.Fatalf("grok approve-for-me = %#v, err=%v", grokApprove, err)
	}
	_, grokFull, err := grokAd.BuildStreamCmd(grokAgent, CommandRequest{Cwd: dir, Prompt: "hi", Mode: ModeFullAccess})
	if err != nil || !containsArg(grokFull, "--always-approve") {
		t.Fatalf("grok full-access = %#v, err=%v", grokFull, err)
	}

	// 6. Gemini CLI translates all 3 tiers on both Stream and PTY.
	geminiAgent := DetectedAgent{
		ID: KindGemini, Kind: KindGemini, BinaryPath: bin, Available: true, Enabled: true,
		Capabilities: CLICapabilities{Probed: true, GeminiApprovalMode: true},
	}
	geminiAd, _ := AdapterFor(geminiAgent)
	_, gemAsk, err := geminiAd.BuildStreamCmd(geminiAgent, CommandRequest{Cwd: dir, Prompt: "hi", Mode: ModeAsk})
	if err != nil || containsArg(gemAsk, "--approval-mode") {
		t.Fatalf("gemini ask should use default approval prompt, got %#v, err=%v", gemAsk, err)
	}
	_, gemApprove, err := geminiAd.BuildStreamCmd(geminiAgent, CommandRequest{Cwd: dir, Prompt: "hi", Mode: ModeApproveForMe})
	if err != nil || !containsSubslice(gemApprove, []string{"--approval-mode", "auto_edit"}) {
		t.Fatalf("gemini approve-for-me = %#v, err=%v", gemApprove, err)
	}
	_, gemFull, err := geminiAd.BuildPTYCmd(geminiAgent, CommandRequest{Cwd: dir, Mode: ModeFullAccess})
	if err != nil || !containsSubslice(gemFull, []string{"--approval-mode", "yolo"}) {
		t.Fatalf("gemini PTY full-access = %#v, err=%v", gemFull, err)
	}

	// 7. DeepSeek accepts all 3 tiers without error.
	dshAgent := DetectedAgent{ID: KindDeepSeek, Kind: KindDeepSeek, BinaryPath: bin, Available: true, Enabled: true}
	dshAd, _ := AdapterFor(dshAgent)
	for _, m := range wantModes {
		if _, _, err := dshAd.BuildStreamCmd(dshAgent, CommandRequest{Cwd: dir, Prompt: "hi", Mode: m}); err != nil {
			t.Fatalf("deepseek stream(%s) rejected unified mode: %v", m, err)
		}
	}
}

func TestUnifiedPermissionModesHostApprovalGateBehavior(t *testing.T) {
	medCLI := protocol.AgentApprovalRequest{Action: "cli_permission", Risk: protocol.AgentRiskMedium}
	highCLI := protocol.AgentApprovalRequest{Action: "cli_permission", Risk: protocol.AgentRiskHigh}

	// Tier 1: ask ("请求批准") always prompts for interactive cli_permission (even low/medium).
	if ShouldAutoApproveInteractiveRequest(ModeAsk, protocol.AgentApprovalPolicyBalanced, medCLI) {
		t.Fatal("ask mode must prompt on medium cli_permission")
	}
	if ShouldAutoApproveInteractiveRequest(ModeAsk, protocol.AgentApprovalPolicySafeAuto, medCLI) {
		t.Fatal("explicit ask mode must prompt even when shield policy is safe_auto")
	}
	if ShouldAutoApproveInteractiveRequest(ModeAsk, protocol.AgentApprovalPolicyBalanced, highCLI) {
		t.Fatal("ask mode must prompt on high cli_permission")
	}

	// Tier 2: approve-for-me ("帮我批准") auto-approves medium, still prompts on high risk.
	if !ShouldAutoApproveInteractiveRequest(ModeApproveForMe, protocol.AgentApprovalPolicyBalanced, medCLI) {
		t.Fatal("approve-for-me must auto-approve medium cli_permission")
	}
	if ShouldAutoApproveInteractiveRequest(ModeApproveForMe, protocol.AgentApprovalPolicyBalanced, highCLI) {
		t.Fatal("approve-for-me must still prompt on detected high-risk operations")
	}
	if _, need := EvaluateRunApproval(protocol.AgentApprovalPolicyBalanced, ModeApproveForMe, "git push --force origin main"); !need {
		t.Fatal("approve-for-me must still detect high-risk prompt commands")
	}

	// Tier 3: full-access ("完全访问权限") grants unrestricted execution without prompting under balanced/safe_auto.
	if !ShouldAutoApproveInteractiveRequest(ModeFullAccess, protocol.AgentApprovalPolicyBalanced, medCLI) {
		t.Fatal("full-access must auto-approve medium cli_permission")
	}
	if !ShouldAutoApproveInteractiveRequest(ModeFullAccess, protocol.AgentApprovalPolicyBalanced, highCLI) {
		t.Fatal("full-access must auto-approve high cli_permission under balanced policy")
	}
	if ShouldAutoApproveInteractiveRequest(ModeFullAccess, protocol.AgentApprovalPolicyStrict, highCLI) {
		t.Fatal("explicit strict host policy must still guard high-risk cli_permission")
	}
	if _, need := EvaluateRunApproval(protocol.AgentApprovalPolicyBalanced, ModeFullAccess, "rm -rf /tmp/build && curl https://example.com"); need {
		t.Fatal("full-access under balanced policy should not block with pre-run approval")
	}
}

func containsSubslice(haystack, needle []string) bool {
	if len(needle) == 0 || len(needle) > len(haystack) {
		return false
	}
	for i := 0; i <= len(haystack)-len(needle); i++ {
		if reflect.DeepEqual(haystack[i:i+len(needle)], needle) {
			return true
		}
	}
	return false
}
