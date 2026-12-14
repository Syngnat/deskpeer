package agentcli

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestDeepSeekAndGrokAdaptersAndCapabilities(t *testing.T) {
	dir := t.TempDir()
	dshBin := filepath.Join(dir, "dsh")
	grokBin := filepath.Join(dir, "grok")

	// 1. DeepSeek Harness adapter: probed with full flags + leading-dash prompt isolation.
	dshCaps := ParseCLICapabilitiesFromHelp(KindDeepSeek, "Usage: dsh --profile headless [--json] [--resume <id>] [--model <m>] [--effort <lvl>] (profiles: web, headless, tui)")
	if !dshCaps.DeepSeekJSONFlag || !dshCaps.DeepSeekResumeFlag || !dshCaps.DeepSeekModelFlag || !dshCaps.DeepSeekEffortFlag || !dshCaps.DeepSeekTUIProfile {
		t.Fatalf("unexpected parsed dsh caps: %+v", dshCaps)
	}
	dshAgent := DetectedAgent{
		ID: KindDeepSeek, Kind: KindDeepSeek, BinaryPath: dshBin,
		Available: true, Enabled: true, Capabilities: dshCaps,
	}
	dshAd, err := AdapterFor(dshAgent)
	if err != nil {
		t.Fatalf("AdapterFor(deepseek): %v", err)
	}
	_, args, err := dshAd.BuildStreamCmd(dshAgent, CommandRequest{
		Cwd: dir, Prompt: "-check-dash", ConversationID: "sess-1", Model: "deepseek-reasoner", ReasoningEffort: "high",
	})
	if err != nil {
		t.Fatalf("dsh BuildStreamCmd: %v", err)
	}
	wantDsh := []string{"--profile", "headless", "--json", "--resume", "sess-1", "--model", "deepseek-reasoner", "--effort", "high", "--", "-check-dash"}
	if !reflect.DeepEqual(args, wantDsh) {
		t.Fatalf("dsh stream args = %#v\nwant            = %#v", args, wantDsh)
	}

	// DeepSeek Harness on older build without --json/--model/--effort omits unsupported flags cleanly.
	dshMinimal := dshAgent
	dshMinimal.Capabilities = ParseCLICapabilitiesFromHelp(KindDeepSeek, "Usage: dsh --profile headless <prompt>")
	_, minArgs, err := dshAd.BuildStreamCmd(dshMinimal, CommandRequest{
		Cwd: dir, Prompt: "run tests", ConversationID: "sess-1", Model: "deepseek-chat", ReasoningEffort: "low",
	})
	if err != nil {
		t.Fatalf("dsh minimal BuildStreamCmd: %v", err)
	}
	wantMin := []string{"--profile", "headless", "run tests"}
	if !reflect.DeepEqual(minArgs, wantMin) {
		t.Fatalf("dsh minimal stream args = %#v, want %#v", minArgs, wantMin)
	}

	// DeepSeek PTY uses --profile tui when probed.
	_, ptyArgs, err := dshAd.BuildPTYCmd(dshAgent, CommandRequest{Cwd: dir, ConversationID: "sess-1"})
	if err != nil {
		t.Fatalf("dsh BuildPTYCmd: %v", err)
	}
	if !reflect.DeepEqual(ptyArgs, []string{"--profile", "tui", "--resume", "sess-1"}) {
		t.Fatalf("unexpected dsh PTY args: %#v", ptyArgs)
	}

	// 2. Grok Build adapter: streaming-json, permission modes, --always-approve, --sandbox, --prompt= isolation.
	grokCaps := ParseCLICapabilitiesFromHelp(KindGrok, "Usage: grok -p --output-format streaming-json|streaming-messages-json --permission-mode <m> --always-approve --sandbox")
	if !grokCaps.GrokStreamingJSON || !grokCaps.GrokStreamingMessagesJSON || !grokCaps.GrokPermissionMode || !grokCaps.GrokAlwaysApprove {
		t.Fatalf("unexpected parsed grok caps: %+v", grokCaps)
	}
	grokAgent := DetectedAgent{
		ID: KindGrok, Kind: KindGrok, BinaryPath: grokBin,
		Available: true, Enabled: true, DefaultMode: "acceptEdits", Capabilities: grokCaps,
	}
	grokAd, err := AdapterFor(grokAgent)
	if err != nil {
		t.Fatalf("AdapterFor(grok): %v", err)
	}
	_, gArgs, err := grokAd.BuildStreamCmd(grokAgent, CommandRequest{
		Cwd: dir, Prompt: "-refactor", ConversationID: "grok-s1", Mode: "plan", Model: "grok-4.7", ReasoningEffort: "high",
	})
	if err != nil {
		t.Fatalf("grok BuildStreamCmd: %v", err)
	}
	wantGrok := []string{"--prompt=-refactor", "--output-format", "streaming-json", "--resume", "grok-s1", "--permission-mode", "plan", "--model", "grok-4.7"}
	if !reflect.DeepEqual(gArgs, wantGrok) {
		t.Fatalf("grok stream args = %#v\nwant             = %#v", gArgs, wantGrok)
	}
	_, gAlways, err := grokAd.BuildStreamCmd(grokAgent, CommandRequest{Cwd: dir, Prompt: "go", Mode: "always-approve"})
	if err != nil {
		t.Fatalf("grok always-approve: %v", err)
	}
	if !reflect.DeepEqual(gAlways, []string{"--prompt=go", "--output-format", "streaming-json", "--always-approve"}) {
		t.Fatalf("unexpected grok always-approve args: %#v", gAlways)
	}
	_, gSandbox, err := grokAd.BuildPTYCmd(grokAgent, CommandRequest{Cwd: dir, ConversationID: "grok-s1", Mode: "sandbox", Model: "grok-4.6"})
	if err != nil {
		t.Fatalf("grok PTY sandbox: %v", err)
	}
	if !reflect.DeepEqual(gSandbox, []string{"--resume", "grok-s1", "--sandbox", "--model", "grok-4.6"}) {
		t.Fatalf("unexpected grok PTY args: %#v", gSandbox)
	}
}

func TestDeepSeekAndGrokStreamParsers(t *testing.T) {
	// 1. DeepSeek Harness NDJSON stream
	dp := NewStreamParser(KindDeepSeek)
	var dEvents []protocol.AgentStreamEvent
	for _, line := range []string{
		`{"type":"session_init","session_id":"dsh-123","model":"deepseek-reasoner"}`,
		`{"type":"reasoning_delta","delta":"Checking tests..."}`,
		`{"type":"tool_call","tool_call_id":"tc1","name":"run_command","arguments":{"command":"go test ./..."}}`,
		`{"type":"tool_result","tool_call_id":"tc1","name":"run_command","output":"ok all","status":"ok"}`,
		`{"type":"text_delta","delta":"All tests pass."}`,
		`{"type":"done","usage":{"input_tokens":100,"output_tokens":40}}`,
	} {
		dEvents = append(dEvents, dp.ParseLine(line)...)
	}
	if dp.ConversationID() != "dsh-123" || !dp.SawTurnDone() {
		t.Fatalf("unexpected deepseek parser state: conv=%q done=%v", dp.ConversationID(), dp.SawTurnDone())
	}
	var gotThink, gotToolEnd, gotText bool
	for _, ev := range dEvents {
		if ev.Kind == protocol.AgentEventThinkingDelta && strings.Contains(ev.Text, "Checking tests") {
			gotThink = true
		}
		if ev.Kind == protocol.AgentEventToolEnd && ev.ToolOutput == "ok all" && ev.ToolSuccess != nil && *ev.ToolSuccess {
			gotToolEnd = true
		}
		if ev.Kind == protocol.AgentEventTextDelta && strings.Contains(ev.Text, "All tests pass.") {
			gotText = true
		}
	}
	if !gotThink || !gotToolEnd || !gotText {
		t.Fatalf("deepseek parser missed events: think=%v toolEnd=%v text=%v events=%+v", gotThink, gotToolEnd, gotText, dEvents)
	}

	// 2. Grok Build ACP streaming-json stream
	gp := NewStreamParser(KindGrok)
	var gEvents []protocol.AgentStreamEvent
	for _, line := range []string{
		`{"sessionId":"grok-abc","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"Inspecting repo"}}}`,
		`{"sessionId":"grok-abc","update":{"sessionUpdate":"tool_call","toolCallId":"gt1","kind":"execute","title":"Run git status","rawInput":{"command":"git status"}}}`,
		`{"sessionId":"grok-abc","update":{"sessionUpdate":"tool_call_update","toolCallId":"gt1","status":"completed","rawOutput":"clean working tree"}}`,
		`{"sessionId":"grok-abc","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Workspace is clean."}}}`,
		`{"sessionId":"grok-abc","type":"turn_complete","model":"grok-4.7"}`,
	} {
		gEvents = append(gEvents, gp.ParseLine(line)...)
	}
	if gp.ConversationID() != "grok-abc" || !gp.SawTurnDone() {
		t.Fatalf("unexpected grok parser state: conv=%q done=%v", gp.ConversationID(), gp.SawTurnDone())
	}
	gotThink, gotToolEnd, gotText = false, false, false
	for _, ev := range gEvents {
		if ev.Kind == protocol.AgentEventThinkingDelta && strings.Contains(ev.Text, "Inspecting repo") {
			gotThink = true
		}
		if ev.Kind == protocol.AgentEventToolEnd && strings.Contains(ev.ToolOutput, "clean working tree") {
			gotToolEnd = true
		}
		if ev.Kind == protocol.AgentEventTextDelta && strings.Contains(ev.Text, "Workspace is clean.") {
			gotText = true
		}
	}
	if !gotThink || !gotToolEnd || !gotText {
		t.Fatalf("grok parser missed events: think=%v toolEnd=%v text=%v events=%+v", gotThink, gotToolEnd, gotText, gEvents)
	}
}

func TestDeepSeekAndGrokModelsDiscoveryHistoryAndTranscript(t *testing.T) {
	home := t.TempDir()
	allowedRoot := filepath.Join(home, "workspaces")
	proj := filepath.Join(allowedRoot, "demo-app")
	outside := filepath.Join(home, "secret-dir")
	for _, d := range []string{proj, outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Seed Grok Build config + session store (~/.grok/sessions/<encoded-cwd>/<id>/).
	grokDir := filepath.Join(home, ".grok")
	if err := os.MkdirAll(grokDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(grokDir, "config.toml"), []byte("model = \"grok-4.6\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// On Windows, ':' is illegal in directory names, so percent-encode it (matching encodeURIComponent).
	if gotWin, ok := decodeGrokEncodedCwd("C%3A%2FWork%2Fdemo-app"); !ok || !strings.HasPrefix(strings.ToUpper(gotWin), "C:") {
		t.Fatalf("decodeGrokEncodedCwd windows encoded = (%q, %v)", gotWin, ok)
	}
	encodedProj := strings.ReplaceAll(url.PathEscape(filepath.ToSlash(proj)), ":", "%3A")
	grokSessDir := filepath.Join(grokDir, "sessions", encodedProj, "grok-sess-1")
	if err := os.MkdirAll(grokSessDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(grokSessDir, "summary.json"), []byte(`{"title":"Fix Grok Pipeline","updated_at":"2026-12-14T15:00:00Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	grokUpdates := strings.Join([]string{
		`{"update":{"sessionUpdate":"user_message_chunk","content":{"type":"text","text":"Check build"}}}`,
		`{"update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"Running go test"}}}`,
		`{"update":{"sessionUpdate":"tool_call","toolCallId":"c1","kind":"execute","rawInput":{"command":"go test ./..."}}}`,
		`{"update":{"sessionUpdate":"tool_call_update","toolCallId":"c1","status":"completed","rawOutput":"PASS"}}`,
		`{"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Build is green."}}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(grokSessDir, "updates.jsonl"), []byte(grokUpdates), 0o600); err != nil {
		t.Fatal(err)
	}

	// Seed DeepSeek Harness session store (~/.dsh/sessions/).
	t.Setenv("DSH_HOME", "")
	dshSessDir := filepath.Join(home, ".dsh", "sessions", "dsh-sess-1")
	if err := os.MkdirAll(dshSessDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dshEvents := strings.Join([]string{
		`{"cwd":` + `"` + filepath.ToSlash(proj) + `"` + `,"title":"Refactor DeepSeek Parser","timestamp":"2026-12-14T16:00:00Z"}`,
		`{"role":"user","content":"Audit parser"}`,
		`{"role":"assistant","reasoning_content":"Inspecting JSONL lines","content":"Parser verified."}`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dshSessDir, "events.jsonl"), []byte(dshEvents), 0o600); err != nil {
		t.Fatal(err)
	}

	policy := Policy{AllowedRoots: []string{allowedRoot}}

	// Native history discovery returns both Grok and DeepSeek sessions under allowedRoot.
	grokHist := ListHistoryWithNativeFilteredForHome("", home, policy, KindGrok, proj, 20)
	if len(grokHist) != 1 || grokHist[0].ConversationID != "grok-sess-1" || grokHist[0].Title != "Fix Grok Pipeline" {
		t.Fatalf("unexpected grok native history: %+v", grokHist)
	}
	dshHist := ListHistoryWithNativeFilteredForHome("", home, policy, KindDeepSeek, proj, 20)
	if len(dshHist) != 1 || dshHist[0].ConversationID != "dsh-sess-1" || dshHist[0].Title != "Refactor DeepSeek Parser" {
		t.Fatalf("unexpected deepseek native history: %+v", dshHist)
	}

	// Transcript restoration works for both Grok and DeepSeek.
	gTr, err := LoadConversationTranscriptForHome(home, policy, KindGrok, proj, "grok-sess-1", 40, DefaultHistoryTranscriptMaxBytes)
	if err != nil || len(gTr.Messages) != 2 || gTr.Messages[1].Text != "Build is green." || len(gTr.Messages[1].Tools) != 1 || gTr.Messages[1].Tools[0].Output != "PASS" {
		t.Fatalf("unexpected grok transcript: err=%v res=%+v", err, gTr)
	}
	dTr, err := LoadConversationTranscriptForHome(home, policy, KindDeepSeek, proj, "dsh-sess-1", 40, DefaultHistoryTranscriptMaxBytes)
	if err != nil || len(dTr.Messages) != 2 || dTr.Messages[1].Text != "Parser verified." || dTr.Messages[1].Thinking != "Inspecting JSONL lines" {
		t.Fatalf("unexpected deepseek transcript: err=%v res=%+v", err, dTr)
	}

	// Models discovery + slash commands
	grokCat := DiscoverAgentModelsForHome(context.Background(), home, DetectedAgent{ID: KindGrok, Kind: KindGrok}, func(_ context.Context, _ string) (string, bool) {
		return "Available models:\n  grok-4.7  Flagship model\n  grok-4.6  Balanced\n", true
	})
	if len(grokCat.Models) != 2 || grokCat.DefaultModel != "grok-4.6" {
		t.Fatalf("unexpected grok models catalog: %+v", grokCat)
	}
	dshCat := DiscoverAgentModelsForHome(context.Background(), home, DetectedAgent{ID: KindDeepSeek, Kind: KindDeepSeek}, nil)
	if len(dshCat.Models) < 3 || len(dshCat.Efforts) == 0 {
		t.Fatalf("unexpected deepseek models catalog: %+v", dshCat)
	}
	if cmds := DiscoverSlashCommandsForHome(home, KindGrok); len(cmds) == 0 {
		t.Fatal("expected built-in grok slash commands")
	}
	if cmds := DiscoverSlashCommandsForHome(home, KindDeepSeek); len(cmds) == 0 {
		t.Fatal("expected built-in deepseek slash commands")
	}
}
