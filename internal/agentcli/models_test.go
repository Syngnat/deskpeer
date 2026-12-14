package agentcli

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestDiscoverAgyModelsAndResolveEffortVariants(t *testing.T) {
	home := t.TempDir()
	agyCfgDir := filepath.Join(home, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(agyCfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agyCfgDir, "settings.json"), []byte(`{"model":"Gemini 4 Neon (XHigh)"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	rawAgyOutput := `Fetching available models...
gemini-4-neon-high	Gemini 4 Neon (High)
gemini-4-neon-xhigh	Gemini 4 Neon (XHigh)
gemini-4-neon-medium	Gemini 4 Neon (Medium)
gemini-4-neon-low	Gemini 4 Neon (Low)
gemini-pro-orchestrator-neon	Orchestrator (Neon)
claude-opus-5-5-low	Claude Opus 5.5 (Low)
claude-opus-5-5-high	Claude Opus 5.5 (High)
`
	agent := DetectedAgent{
		ID:           KindAgy,
		Kind:         KindAgy,
		BinaryPath:   filepath.Join(home, "agy"),
		Available:    true,
		Enabled:      true,
		Capabilities: CLICapabilities{Probed: true, AgyEffortFlag: true},
	}
	cat := DiscoverAgentModelsForHome(context.Background(), home, agent, func(_ context.Context, _ string) (string, bool) {
		return rawAgyOutput, true
	})
	applyModelCatalogToAgent(&agent, cat)

	if len(agent.Models) != 3 {
		t.Fatalf("grouped agy models = %d (%+v), want 3", len(agent.Models), agent.Models)
	}
	if agent.DefaultModel != "gemini-4-neon" || agent.DefaultEffort != "xhigh" {
		t.Fatalf("agy defaults = (%q, %q), want (gemini-4-neon, xhigh)", agent.DefaultModel, agent.DefaultEffort)
	}
	wantNeonEfforts := []string{"low", "medium", "high", "xhigh"}
	if !reflect.DeepEqual(agent.Models[0].SupportedEfforts, wantNeonEfforts) {
		t.Fatalf("neon supported efforts = %v, want %v", agent.Models[0].SupportedEfforts, wantNeonEfforts)
	}

	ad := agyAdapter{}
	_, streamArgs, err := ad.BuildStreamCmd(agent, CommandRequest{
		Cwd:             home,
		Prompt:          "hello",
		Model:           "gemini-4-neon",
		ReasoningEffort: "xhigh",
	})
	if err != nil {
		t.Fatalf("agy BuildStreamCmd: %v", err)
	}
	wantStream := []string{"--prompt=hello", "--output-format", "stream-json", "--model", "gemini-4-neon-xhigh", "--effort", "xhigh"}
	if !reflect.DeepEqual(streamArgs, wantStream) {
		t.Fatalf("agy stream args = %#v, want %#v", streamArgs, wantStream)
	}

	_, ptyArgs, err := ad.BuildPTYCmd(agent, CommandRequest{
		Cwd:             home,
		Model:           "claude-opus-5-5",
		ReasoningEffort: "low",
	})
	if err != nil {
		t.Fatalf("agy BuildPTYCmd: %v", err)
	}
	wantPTY := []string{"--model", "claude-opus-5-5-low", "--effort", "low"}
	if !reflect.DeepEqual(ptyArgs, wantPTY) {
		t.Fatalf("agy pty args = %#v, want %#v", ptyArgs, wantPTY)
	}

	// Standalone model passes model ID + effort directly.
	_, orchArgs, err := ad.BuildStreamCmd(agent, CommandRequest{
		Cwd:             home,
		Prompt:          "plan",
		Model:           "gemini-pro-orchestrator-neon",
		ReasoningEffort: "high",
	})
	if err != nil {
		t.Fatalf("agy standalone model: %v", err)
	}
	wantOrch := []string{"--prompt=plan", "--output-format", "stream-json", "--model", "gemini-pro-orchestrator-neon", "--effort", "high"}
	if !reflect.DeepEqual(orchArgs, wantOrch) {
		t.Fatalf("agy orchestrator args = %#v, want %#v", orchArgs, wantOrch)
	}
}

func TestDiscoverCodexModelsAndAdapterReasoningEffort(t *testing.T) {
	home := t.TempDir()
	codexDir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	customCatalogPath := filepath.Join(codexDir, "custom-models.json")
	if err := os.WriteFile(customCatalogPath, []byte(`{
		"models": [
			{"slug":"hualong-ai/gpt-6.2-sol","display_name":"GPT-6.2 Sol","default_reasoning_level":"max","supported_reasoning_levels":[{"effort":"low"},{"effort":"high"},{"effort":"max"},{"effort":"ultra"}]}
		]
	}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codexDir, "models_cache.json"), []byte(`{
		"models": [
			{"slug":"gpt-6-luna","display_name":"GPT-6 Luna","default_reasoning_level":"medium","supported_reasoning_levels":[{"effort":"low"},{"effort":"medium"},{"effort":"high"}]}
		]
	}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codexDir, "config.toml"), []byte("model = \"hualong-ai/gpt-6.2-sol\"\nmodel_reasoning_effort = \"max\"\nmodel_catalog_json = \""+filepath.ToSlash(customCatalogPath)+"\"\n\n[projects.\"/tmp\"]\ntrust_level = \"trusted\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	agent := DetectedAgent{
		ID:         KindCodex,
		Kind:       KindCodex,
		BinaryPath: filepath.Join(home, "codex"),
		Available:  true,
		Enabled:    true,
	}
	cat := DiscoverAgentModelsForHome(context.Background(), home, agent, nil)
	applyModelCatalogToAgent(&agent, cat)

	if agent.DefaultModel != "hualong-ai/gpt-6.2-sol" || agent.DefaultEffort != "max" {
		t.Fatalf("codex defaults = (%q, %q)", agent.DefaultModel, agent.DefaultEffort)
	}
	if len(agent.Models) != 2 || agent.Models[0].ID != "hualong-ai/gpt-6.2-sol" || agent.Models[1].ID != "gpt-6-luna" {
		t.Fatalf("codex models = %+v", agent.Models)
	}

	ad := codexAdapter{}
	_, streamArgs, err := ad.BuildStreamCmd(agent, CommandRequest{
		Cwd:             home,
		Prompt:          "audit",
		ConversationID:  "thr-99",
		Mode:            "read-only",
		Model:           "gpt-6-luna",
		ReasoningEffort: "xhigh",
	})
	if err != nil {
		t.Fatalf("codex BuildStreamCmd: %v", err)
	}
	wantStream := []string{"exec", "--json", "--skip-git-repo-check", "-C", home, "--sandbox", "read-only", "-m", "gpt-6-luna", "-c", "model_reasoning_effort=xhigh", "resume", "thr-99", "--", "audit"}
	if !reflect.DeepEqual(streamArgs, wantStream) {
		t.Fatalf("codex stream args = %#v\nwant = %#v", streamArgs, wantStream)
	}

	_, ptyArgs, err := ad.BuildPTYCmd(agent, CommandRequest{
		Cwd:             home,
		Mode:            "workspace-write",
		Model:           "hualong-ai/gpt-6.2-sol",
		ReasoningEffort: "ultra",
	})
	if err != nil {
		t.Fatalf("codex BuildPTYCmd: %v", err)
	}
	wantPTY := []string{"-C", home, "--sandbox", "workspace-write", "-m", "hualong-ai/gpt-6.2-sol", "-c", "model_reasoning_effort=ultra"}
	if !reflect.DeepEqual(ptyArgs, wantPTY) {
		t.Fatalf("codex pty args = %#v\nwant = %#v", ptyArgs, wantPTY)
	}

	if _, _, err := ad.BuildStreamCmd(agent, CommandRequest{
		Cwd:             home,
		Prompt:          "audit",
		ReasoningEffort: "high;rm -rf /",
	}); err == nil {
		t.Fatal("expected unsafe reasoning effort to be rejected")
	}
}

func TestDiscoverClaudeModelsAndAdapterEffort(t *testing.T) {
	home := t.TempDir()
	claudeDir := filepath.Join(home, ".claude")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(claudeDir, "settings.json"), []byte(`{
		"model": "anyrouter/claude-opus-5-5[1m]",
		"effortLevel": "high",
		"modelPicker": {
			"options": [
				{"model": "anyrouter/claude-opus-5-5[1m]", "label": "Claude Opus 5.5", "description": "via magpie"},
				{"model": "ollama/deepseek-v4.1-flash:1017[1m]", "label": "DeepSeek V4.1 Flash", "description": "via magpie"}
			]
		}
	}`), 0o600); err != nil {
		t.Fatal(err)
	}

	agent := DetectedAgent{
		ID:           KindClaude,
		Kind:         KindClaude,
		BinaryPath:   filepath.Join(home, "claude"),
		Available:    true,
		Enabled:      true,
		Capabilities: CLICapabilities{Probed: true, ClaudeEffortFlag: true},
	}
	cat := DiscoverAgentModelsForHome(context.Background(), home, agent, nil)
	applyModelCatalogToAgent(&agent, cat)

	if agent.DefaultModel != "anyrouter/claude-opus-5-5[1m]" || agent.DefaultEffort != "high" {
		t.Fatalf("claude defaults = (%q, %q)", agent.DefaultModel, agent.DefaultEffort)
	}
	if len(agent.Models) != 2 {
		t.Fatalf("claude models = %+v", agent.Models)
	}

	ad := claudeAdapter{}
	_, args, err := ad.BuildStreamCmd(agent, CommandRequest{
		Cwd:             home,
		Prompt:          "check",
		Model:           "ollama/deepseek-v4.1-flash:1017[1m]",
		ReasoningEffort: "max",
	})
	if err != nil {
		t.Fatalf("claude BuildStreamCmd: %v", err)
	}
	want := []string{"-p", "--output-format", "stream-json", "--verbose", "--include-partial-messages", "--model", "ollama/deepseek-v4.1-flash:1017[1m]", "--effort", "max", "--", "check"}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("claude args = %#v\nwant = %#v", args, want)
	}
}

func TestDiscoverAgyModelsSpaceAlignedTTYAndProbeFailureFallback(t *testing.T) {
	home := t.TempDir()
	agent := DetectedAgent{
		ID:           KindAgy,
		Kind:         KindAgy,
		BinaryPath:   filepath.Join(home, "agy"),
		Available:    true,
		Enabled:      true,
		Capabilities: CLICapabilities{Probed: true, AgyEffortFlag: true},
	}

	// 1. Space-aligned TTY output with \r spinner frames parses cleanly.
	ttyOut := "\r⠋ Fetching available models...\rgemini-4-neon-high             Gemini 4 Neon (High)\r\ngemini-4-neon-xhigh            Gemini 4 Neon (XHigh)\r\nclaude-opus-5-5-medium         Claude Opus 5.5 (Medium)\r\n"
	cat := DiscoverAgentModelsForHome(context.Background(), home, agent, func(_ context.Context, _ string) (string, bool) {
		return ttyOut, true
	})
	if len(cat.Models) != 2 || cat.Models[0].ID != "gemini-4-neon" || len(cat.Models[0].SupportedEfforts) != 2 {
		t.Fatalf("expected 2 grouped models from space-aligned TTY output, got %+v", cat.Models)
	}
	if got := cat.EffortVariants["gemini-4-neon|xhigh"]; got != "gemini-4-neon-xhigh" {
		t.Fatalf("expected gemini-4-neon|xhigh variant, got %q", got)
	}

	// 2. When probe fails/times out, built-in catalog fallback provides real AGY models & variants.
	fallback := DiscoverAgentModelsForHome(context.Background(), home, agent, func(_ context.Context, _ string) (string, bool) {
		return "", false
	})
	if len(fallback.Models) < 5 || fallback.Models[0].ID != "gemini-4-neon" {
		t.Fatalf("expected built-in AGY fallback catalog on probe failure, got %+v", fallback.Models)
	}
	if got := fallback.EffortVariants["claude-opus-5-5|high"]; got != "claude-opus-5-5-high" {
		t.Fatalf("expected fallback claude-opus-5-5|high variant, got %q", got)
	}
}
