package agentcli

import (
	"context"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestCodexCapabilitiesAdaptAcrossCLIVersions(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "codex")

	// Modern Codex CLI 0.174+: --full-auto was removed and replaced by --approve-for-me.
	modernHelp := `Usage: codex exec [OPTIONS] [PROMPT]
Options:
  -i, --image <FILE>...
  -s, --sandbox <SANDBOX_MODE>
      --approve-for-me
      --json`
	modernCaps := ParseCLICapabilitiesFromHelp(KindCodex, modernHelp)
	if !modernCaps.Probed || !modernCaps.CodexApproveForMe || modernCaps.CodexFullAuto || !modernCaps.CodexImageFlag {
		t.Fatalf("unexpected modern codex caps: %+v", modernCaps)
	}

	modernAgent := DetectedAgent{
		ID: KindCodex, Kind: KindCodex, BinaryPath: bin, Available: true, Enabled: true,
		Modes: []string{"workspace-write", "read-only", "full-auto"}, DefaultMode: "full-auto",
	}
	ApplyCLICapabilities(&modernAgent, modernCaps)
	if !reflect.DeepEqual(modernAgent.Modes, UnifiedAgentModes()) {
		t.Fatalf("modern codex modes = %#v", modernAgent.Modes)
	}
	if modernAgent.DefaultMode != ModeApproveForMe {
		t.Fatalf("modern codex default mode = %q, want approve-for-me", modernAgent.DefaultMode)
	}

	ad, err := AdapterFor(modernAgent)
	if err != nil {
		t.Fatalf("AdapterFor: %v", err)
	}
	// Even if an older client sends Mode="full-auto", modern Codex MUST receive --approve-for-me, NEVER --full-auto.
	for _, reqMode := range []string{"full-auto", "approve-for-me", ""} {
		_, args, err := ad.BuildStreamCmd(modernAgent, CommandRequest{Cwd: dir, Prompt: "你好", Mode: reqMode})
		if err != nil {
			t.Fatalf("BuildStreamCmd(mode=%q): %v", reqMode, err)
		}
		for _, a := range args {
			if a == "--full-auto" {
				t.Fatalf("modern codex stream unexpectedly passed --full-auto for mode=%q: %#v", reqMode, args)
			}
		}
		if !containsArg(args, "--approve-for-me") {
			t.Fatalf("modern codex stream missing --approve-for-me for mode=%q: %#v", reqMode, args)
		}
		_, ptyArgs, err := ad.BuildPTYCmd(modernAgent, CommandRequest{Cwd: dir, Mode: reqMode})
		if err != nil {
			t.Fatalf("BuildPTYCmd(mode=%q): %v", reqMode, err)
		}
		if !containsArg(ptyArgs, "--approve-for-me") || containsArg(ptyArgs, "--full-auto") {
			t.Fatalf("modern codex PTY args for mode=%q = %#v", reqMode, ptyArgs)
		}
	}

	// Legacy Codex CLI (<0.174): --full-auto exists, --approve-for-me does not.
	legacyHelp := `Usage: codex exec [OPTIONS] [PROMPT]
Options:
  -s, --sandbox <SANDBOX_MODE>
      --full-auto
      --json`
	legacyCaps := ParseCLICapabilitiesFromHelp(KindCodex, legacyHelp)
	legacyAgent := DetectedAgent{
		ID: KindCodex, Kind: KindCodex, BinaryPath: bin, Available: true, Enabled: true,
		Modes: []string{"workspace-write", "read-only", "full-auto"}, DefaultMode: "workspace-write",
	}
	ApplyCLICapabilities(&legacyAgent, legacyCaps)
	_, legacyArgs, err := ad.BuildStreamCmd(legacyAgent, CommandRequest{Cwd: dir, Prompt: "hi", Mode: "full-auto"})
	if err != nil {
		t.Fatalf("legacy codex stream: %v", err)
	}
	if !containsArg(legacyArgs, "--full-auto") {
		t.Fatalf("legacy codex stream missing --full-auto: %#v", legacyArgs)
	}

	// Minimal/future Codex without either auto flag falls back safely to --sandbox workspace-write.
	minimalCaps := ParseCLICapabilitiesFromHelp(KindCodex, "Usage: codex exec\n  -s, --sandbox <MODE>")
	minimalAgent := DetectedAgent{
		ID: KindCodex, Kind: KindCodex, BinaryPath: bin, Available: true, Enabled: true,
	}
	ApplyCLICapabilities(&minimalAgent, minimalCaps)
	_, minArgs, err := ad.BuildStreamCmd(minimalAgent, CommandRequest{Cwd: dir, Prompt: "hi", Mode: "full-auto"})
	if err != nil {
		t.Fatalf("minimal codex stream: %v", err)
	}
	if containsArg(minArgs, "--full-auto") || containsArg(minArgs, "--approve-for-me") || !containsArg(minArgs, "workspace-write") {
		t.Fatalf("minimal codex stream should fall back to --sandbox workspace-write, got %#v", minArgs)
	}
}

func TestCodexRealInstalledBinaryAvoidsUnsupportedFullAuto(t *testing.T) {
	codexBin, err := exec.LookPath("codex")
	if err != nil {
		t.Skip("codex CLI not installed in test environment")
	}
	ClearCapabilitiesCache()
	caps := probeAgentCapabilitiesInDirs(context.Background(), KindCodex, codexBin, candidateSearchDirs(), runtime.GOOS)
	if !caps.Probed {
		t.Fatalf("expected real codex binary %q to probe capabilities", codexBin)
	}
	agent := DetectedAgent{
		ID: KindCodex, Kind: KindCodex, BinaryPath: codexBin, Available: true, Enabled: true,
		DefaultMode: "full-auto",
	}
	ApplyCLICapabilities(&agent, caps)
	ad, _ := AdapterFor(agent)
	_, args, err := ad.BuildStreamCmd(agent, CommandRequest{Cwd: t.TempDir(), Prompt: "你好", Mode: "full-auto"})
	if err != nil {
		t.Fatalf("BuildStreamCmd: %v", err)
	}
	if !caps.CodexFullAuto && containsArg(args, "--full-auto") {
		t.Fatalf("real codex lacks --full-auto but adapter still emitted it: %#v", args)
	}
}

func TestAttachmentsFormattingAndCodexNativeImageFlags(t *testing.T) {
	if got := SanitizeAttachmentName(`../../etc/passwd`); got != "passwd" {
		t.Fatalf("SanitizeAttachmentName traversal = %q", got)
	}
	if got := SanitizeAttachmentName("CON.txt"); got != "file_CON.txt" {
		t.Fatalf("SanitizeAttachmentName reserved = %q", got)
	}
	if !IsImageAttachment("shot.PNG", "") || !IsImageAttachment("blob", "image/webp") || IsImageAttachment("app.log", "text/plain") {
		t.Fatal("IsImageAttachment classification mismatch")
	}

	dir := t.TempDir()
	bin := filepath.Join(dir, "codex")
	imgPath := filepath.Join(dir, AttachmentsDirName, "u1_screen.png")
	logPath := filepath.Join(dir, AttachmentsDirName, "u2_error.log")
	atts := []StagedAttachment{
		{ID: "u1", Name: "screen.png", MimeType: "image/png", Size: 2048, IsImage: true, AbsPath: imgPath, RelPath: AttachmentsDirName + "/u1_screen.png"},
		{ID: "u2", Name: "error.log", MimeType: "text/plain", Size: 512, IsImage: false, AbsPath: logPath, RelPath: AttachmentsDirName + "/u2_error.log"},
	}

	// Codex new thread places -i before -- and includes structured attachment references.
	codexAgent := DetectedAgent{
		ID: KindCodex, Kind: KindCodex, BinaryPath: bin, Available: true, Enabled: true,
		Capabilities: CLICapabilities{Probed: true, CodexApproveForMe: true, CodexImageFlag: true},
	}
	ad, _ := AdapterFor(codexAgent)
	_, args, err := ad.BuildStreamCmd(codexAgent, CommandRequest{Cwd: dir, Prompt: "", Mode: "approve-for-me", Attachments: atts})
	if err != nil {
		t.Fatalf("codex attachment-only run failed: %v", err)
	}
	sepIdx := indexOfArg(args, "--")
	imgIdx := indexOfArg(args, "-i")
	if sepIdx < 0 || imgIdx < 0 || imgIdx >= sepIdx || args[imgIdx+1] != imgPath {
		t.Fatalf("expected -i %q before '--', got %#v", imgPath, args)
	}
	if !strings.Contains(args[sepIdx+1], AttachmentsDirName+"/u1_screen.png") || !strings.Contains(args[sepIdx+1], AttachmentsDirName+"/u2_error.log") {
		t.Fatalf("codex prompt missing attachment refs: %q", args[sepIdx+1])
	}

	// Codex resume places -i AFTER resume and BEFORE convID.
	_, resArgs, err := ad.BuildStreamCmd(codexAgent, CommandRequest{Cwd: dir, Prompt: "check this", ConversationID: "thr-42", Attachments: atts})
	if err != nil {
		t.Fatalf("codex resume with attachments failed: %v", err)
	}
	resumeIdx := indexOfArg(resArgs, "resume")
	resImgIdx := indexOfArg(resArgs, "-i")
	convIdx := indexOfArg(resArgs, "thr-42")
	if resumeIdx < 0 || resImgIdx <= resumeIdx || convIdx <= resImgIdx {
		t.Fatalf("expected resume -i <imgPath> <convID>, got %#v", resArgs)
	}

	// Gemini formats attachment references with @ prefix and supports --approval-mode.
	gemAgent := DetectedAgent{ID: KindGemini, Kind: KindGemini, BinaryPath: filepath.Join(dir, "gemini"), Available: true, Enabled: true}
	gemAd, _ := AdapterFor(gemAgent)
	_, gemArgs, err := gemAd.BuildStreamCmd(gemAgent, CommandRequest{Cwd: dir, Prompt: "explain", Mode: "auto_edit", Attachments: atts})
	if err != nil {
		t.Fatalf("gemini stream with attachments: %v", err)
	}
	if !containsArg(gemArgs, "--approval-mode") || !containsArg(gemArgs, "auto_edit") {
		t.Fatalf("gemini missing --approval-mode auto_edit: %#v", gemArgs)
	}
	if !strings.Contains(gemArgs[0], "@"+AttachmentsDirName+"/u1_screen.png") {
		t.Fatalf("gemini prompt missing @ attachment ref: %q", gemArgs[0])
	}
}

func TestParsersHandleAgyClaudeCompatAndResultFallbacks(t *testing.T) {
	// Agy receiving Claude-compatible assistant + result + AGY_ERROR line.
	p := NewStreamParser(KindAgy)
	evs := p.ParseLine(`{"type":"assistant","session_id":"agy-1","message":{"content":[{"type":"text","text":"Hello from agy"}]}}`)
	if len(evs) < 2 || evs[len(evs)-1].Kind != protocol.AgentEventTextDelta || evs[len(evs)-1].Text != "Hello from agy" {
		t.Fatalf("agy claude-compat assistant failed: %+v", evs)
	}

	pErr := NewStreamParser(KindAgy)
	errEvs := pErr.ParseLine(`AGY_ERROR: {"short_error":"auth token expired","status":"UNAUTHENTICATED"}`)
	if len(errEvs) != 1 || errEvs[0].Kind != protocol.AgentEventError || errEvs[0].Error != "auth token expired" {
		t.Fatalf("AGY_ERROR parse failed: %+v", errEvs)
	}

	// Claude result fallback when no prior text_delta arrived + errors array.
	cp := NewStreamParser(KindClaude)
	cEvs := cp.ParseLine(`{"type":"result","subtype":"success","result":"Final answer","session_id":"cl-1"}`)
	if len(cEvs) != 2 || cEvs[0].Kind != protocol.AgentEventTextDelta || cEvs[0].Text != "Final answer" || cEvs[1].Kind != protocol.AgentEventTurnDone {
		t.Fatalf("claude result text fallback failed: %+v", cEvs)
	}

	cpErr := NewStreamParser(KindClaude)
	cErrEvs := cpErr.ParseLine(`{"type":"result","is_error":true,"errors":["permission denied"]}`)
	if len(cErrEvs) != 2 || cErrEvs[0].Kind != protocol.AgentEventError || cErrEvs[0].Error != "permission denied" {
		t.Fatalf("claude result errors array failed: %+v", cErrEvs)
	}

	// ANSI stripping & AGY_ERROR cleanup in formatStderrFailure.
	got := formatStderrFailure("\x1b[31merror:\x1b[0m bad flag", 2, nil)
	if strings.Contains(got, "\x1b") || !strings.Contains(got, "error: bad flag") {
		t.Fatalf("formatStderrFailure did not strip ANSI: %q", got)
	}
	gotAgy := formatStderrFailure("noise\nAGY_ERROR: {\"short_error\":\"model quota exceeded\"}\n", 1, nil)
	if gotAgy != "model quota exceeded" {
		t.Fatalf("formatStderrFailure AGY_ERROR = %q, want model quota exceeded", gotAgy)
	}
}

func TestRealAgyNestedEventStreamTranscript(t *testing.T) {
	// Replay actual NDJSON lines captured from real `agy 1.5.26 --output-format stream-json`.
	lines := []string{
		`{"event":"init","conversation_id":"7308da7c-202c-4b73-9912-5315f9a5ec39","init":{"cwd":"/workspace/deskpeer","tools":["run_command","view_file"],"permission_mode":"always-proceed"}}`,
		`{"event":"step_update","step_update":{"conversation_id":"7308da7c-202c-4b73-9912-5315f9a5ec39","step_index":0,"state":"DONE","step_type":"user_input"}}`,
		`{"event":"step_update","step_update":{"conversation_id":"7308da7c-202c-4b73-9912-5315f9a5ec39","step_index":1,"state":"DONE","step_type":"agent_response","duration_seconds":14.75}}`,
		`{"event":"step_update","step_update":{"conversation_id":"7308da7c-202c-4b73-9912-5315f9a5ec39","step_index":2,"state":"ACTIVE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"ls -la ."}}}}`,
		`{"event":"step_update","step_update":{"conversation_id":"7308da7c-202c-4b73-9912-5315f9a5ec39","step_index":2,"state":"DONE","step_type":"tool","tool_name":"run_command","duration_seconds":0.48,"tool_info":{"name":"run_command","parameters":{"CommandLine":"ls -la ."},"output":"README.md\n"}}}`,
		`{"event":"step_update","step_update":{"conversation_id":"7308da7c-202c-4b73-9912-5315f9a5ec39","step_index":5,"state":"ACTIVE","step_type":"agent_response","text_delta":"DONE"}}`,
		`{"event":"step_update","step_update":{"conversation_id":"7308da7c-202c-4b73-9912-5315f9a5ec39","step_index":5,"state":"DONE","step_type":"agent_response","text_delta":"\n"}}`,
		`{"event":"result","result":{"conversation_id":"7308da7c-202c-4b73-9912-5315f9a5ec39","status":"SUCCESS","response":"DONE\n","duration_seconds":33.832,"num_turns":1,"usage":{"input_tokens":7064,"output_tokens":2495}}}`,
	}
	p := NewStreamParser(KindAgy)
	var all []protocol.AgentStreamEvent
	for _, line := range lines {
		all = append(all, p.ParseLine(line)...)
	}

	var gotInit, gotToolStart, gotToolEnd, gotTurnDone bool
	var textBuf strings.Builder
	for _, ev := range all {
		switch ev.Kind {
		case protocol.AgentEventSessionInit:
			if ev.ConversationID == "7308da7c-202c-4b73-9912-5315f9a5ec39" {
				gotInit = true
			}
		case protocol.AgentEventToolStart:
			if ev.ToolID == "step-2" && ev.ToolName == "run_command" && ev.ToolSummary == "ls -la ." {
				gotToolStart = true
			}
		case protocol.AgentEventToolEnd:
			if ev.ToolID == "step-2" && ev.ToolOutput == "README.md\n" && ev.ToolSuccess != nil && *ev.ToolSuccess {
				gotToolEnd = true
			}
		case protocol.AgentEventTextDelta:
			textBuf.WriteString(ev.Text)
		case protocol.AgentEventTurnDone:
			if ev.DurationMs == 33832 && ev.InputTokens == 7064 && ev.OutputTokens == 2495 && ev.Error == "" {
				gotTurnDone = true
			}
		case protocol.AgentEventError:
			t.Fatalf("unexpected error event on successful agy transcript: %+v", ev)
		}
	}
	if !gotInit || !gotToolStart || !gotToolEnd || !gotTurnDone || textBuf.String() != "DONE\n" {
		t.Fatalf("real agy transcript parse incomplete: init=%v start=%v end=%v done=%v text=%q events=%+v",
			gotInit, gotToolStart, gotToolEnd, gotTurnDone, textBuf.String(), all)
	}

	// Replay real agy error result envelope.
	pErr := NewStreamParser(KindAgy)
	errEvs := pErr.ParseLine(`{"event":"result","result":{"conversation_id":"00000000-0000-0000-0000-000000000000","status":"ERROR","response":"","error":"conversation \"00000000-0000-0000-0000-000000000000\" not found","duration_seconds":0.001,"finished_reason":"error"}}`)
	if len(errEvs) != 2 || errEvs[0].Kind != protocol.AgentEventError || !strings.Contains(errEvs[0].Error, "not found") || errEvs[1].Kind != protocol.AgentEventTurnDone || !strings.Contains(errEvs[1].Error, "not found") {
		t.Fatalf("real agy error result parse failed: %+v", errEvs)
	}
}

func TestRealCodexWarningItemDoesNotAbortStream(t *testing.T) {
	// Replay actual JSONL lines captured from real `codex-cli 0.174.0`.
	lines := []string{
		`{"type":"thread.started","thread_id":"01a25448-8ae5-74b3-9c3e-125c47080391"}`,
		`{"type":"item.completed","item":{"id":"item_0","type":"error","message":"Under-development features enabled: chronicle, local_thread_store_compression. Under-development features are incomplete and may behave unpredictably. To suppress this warning, set ` + "`suppress_unstable_features_warning = true`" + ` in /Users/test/.codex/config.toml."}}`,
		`{"type":"turn.started"}`,
		`{"type":"item.completed","item":{"id":"item_1","type":"reasoning","text":"Thinking briefly."}}`,
		`{"type":"item.completed","item":{"id":"item_2","type":"agent_message","text":"你好！"}}`,
		`{"type":"turn.completed","usage":{"input_tokens":100,"output_tokens":12}}`,
	}
	p := NewStreamParser(KindCodex)
	var textBuf strings.Builder
	var sawTurnDone bool
	for _, line := range lines {
		for _, ev := range p.ParseLine(line) {
			if ev.Kind == protocol.AgentEventError {
				t.Fatalf("benign codex warning item must NOT emit fatal AgentEventError: %+v", ev)
			}
			if ev.Kind == protocol.AgentEventTextDelta {
				textBuf.WriteString(ev.Text)
			}
			if ev.Kind == protocol.AgentEventTurnDone {
				sawTurnDone = true
			}
		}
	}
	if !sawTurnDone || textBuf.String() != "你好！" {
		t.Fatalf("codex reply lost after warning item: done=%v text=%q", sawTurnDone, textBuf.String())
	}

	// Non-benign item.completed {type:"error"} emits transient status (not fatal error) and records LastNotice.
	p2 := NewStreamParser(KindCodex)
	noticeEvs := p2.ParseLine(`{"type":"item.completed","item":{"id":"item_9","type":"error","message":"image could not be read"}}`)
	if len(noticeEvs) != 1 || noticeEvs[0].Kind != protocol.AgentEventStatus || noticeEvs[0].Status != "image could not be read" {
		t.Fatalf("expected non-fatal AgentEventStatus for codex error item, got %+v", noticeEvs)
	}
	if p2.LastNotice() != "image could not be read" {
		t.Fatalf("expected LastNotice to record notice, got %q", p2.LastNotice())
	}
}

func TestClaudeRealInstalledBinaryProbesAutoMode(t *testing.T) {
	claudeBin, err := exec.LookPath("claude")
	if err != nil {
		t.Skip("claude CLI not installed in test environment")
	}
	ClearCapabilitiesCache()
	caps := probeAgentCapabilitiesInDirs(context.Background(), KindClaude, claudeBin, candidateSearchDirs(), runtime.GOOS)
	if !caps.Probed {
		t.Fatalf("expected real claude binary %q to probe capabilities", claudeBin)
	}
	agent := DetectedAgent{
		ID: KindClaude, Kind: KindClaude, BinaryPath: claudeBin, Available: true, Enabled: true,
		Modes: []string{"acceptEdits", "plan", "dontAsk", "default"}, DefaultMode: "acceptEdits",
	}
	ApplyCLICapabilities(&agent, caps)
	if !reflect.DeepEqual(agent.Modes, UnifiedAgentModes()) {
		t.Fatalf("expected claude modes to expose unified 3-tier shell, got %#v", agent.Modes)
	}
	ad, err := AdapterFor(agent)
	if err != nil {
		t.Fatalf("AdapterFor(claude): %v", err)
	}
	if caps.ClaudeAutoMode {
		_, args, err := ad.BuildStreamCmd(agent, CommandRequest{Cwd: t.TempDir(), Prompt: "hi", Mode: ModeApproveForMe})
		if err != nil {
			t.Fatalf("BuildStreamCmd(approve-for-me): %v", err)
		}
		if idx := indexOfArg(args, "--permission-mode"); idx < 0 || idx+1 >= len(args) || args[idx+1] != "auto" {
			t.Fatalf("expected approve-for-me to pass --permission-mode auto when probed, got %#v", args)
		}
	}
}

func containsArg(args []string, needle string) bool {
	return indexOfArg(args, needle) >= 0
}

func indexOfArg(args []string, needle string) int {
	for i, a := range args {
		if a == needle {
			return i
		}
	}
	return -1
}
