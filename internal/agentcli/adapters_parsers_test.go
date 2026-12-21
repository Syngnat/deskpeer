package agentcli

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestAdaptersZeroShellInjectionAndExactArgv(t *testing.T) {
	dir := t.TempDir()
	prompt := `; rm -rf / && $(whoami) "quoted" 'single' | cat /etc/passwd`
	binPath := filepath.Join(dir, "mock-bin")

	cases := []struct {
		name     string
		agent    DetectedAgent
		req      CommandRequest
		wantArgs []string
		wantPTY  []string
	}{
		{
			name:  "agy_new_with_mode_and_model",
			agent: DetectedAgent{ID: KindAgy, Kind: KindAgy, BinaryPath: binPath, Available: true, Enabled: true, DefaultMode: "accept-edits"},
			req:   CommandRequest{Cwd: dir, Prompt: prompt, ConversationID: "conv_123", Mode: "plan", Model: "gemini-2.5-pro"},
			wantArgs: []string{
				"--prompt=" + prompt, "--output-format", "stream-json",
				"--conversation", "conv_123", "--mode", "plan", "--model", "gemini-2.5-pro",
			},
			wantPTY: []string{"--conversation", "conv_123", "--mode", "plan", "--model", "gemini-2.5-pro"},
		},
		{
			name:     "codex_new",
			agent:    DetectedAgent{ID: KindCodex, Kind: KindCodex, BinaryPath: binPath, Available: true, Enabled: true},
			req:      CommandRequest{Cwd: dir, Prompt: prompt},
			wantArgs: []string{"exec", "--json", "--skip-git-repo-check", "-C", dir, "--", prompt},
			wantPTY:  []string{"-C", dir},
		},
		{
			name:     "codex_resume",
			agent:    DetectedAgent{ID: KindCodex, Kind: KindCodex, BinaryPath: binPath, Available: true, Enabled: true},
			req:      CommandRequest{Cwd: dir, Prompt: prompt, ConversationID: "thread-99"},
			wantArgs: []string{"exec", "--json", "--skip-git-repo-check", "-C", dir, "resume", "thread-99", "--", prompt},
			wantPTY:  []string{"-C", dir, "resume", "thread-99"},
		},
		{
			name:  "claude_resume",
			agent: DetectedAgent{ID: KindClaude, Kind: KindClaude, BinaryPath: binPath, Available: true, Enabled: true},
			req:   CommandRequest{Cwd: dir, Prompt: prompt, ConversationID: "sess-42"},
			wantArgs: []string{
				"-p", "--output-format", "stream-json", "--verbose", "--include-partial-messages",
				"--resume", "sess-42", "--", prompt,
			},
			wantPTY: []string{"--resume", "sess-42"},
		},
		{
			name:     "gemini_resume",
			agent:    DetectedAgent{ID: KindGemini, Kind: KindGemini, BinaryPath: binPath, Available: true, Enabled: true},
			req:      CommandRequest{Cwd: dir, Prompt: prompt, ConversationID: "gem-7"},
			wantArgs: []string{"--prompt=" + prompt, "--output-format", "stream-json", "--resume", "gem-7"},
			wantPTY:  []string{"--resume", "gem-7"},
		},
		{
			name: "custom_prompt_flag",
			agent: DetectedAgent{
				ID: "mycli", Kind: KindCustom, BinaryPath: binPath, Available: true, Enabled: true,
				Custom: true, CustomMode: CustomModePromptFlag,
				PromptArgs: []string{"ask", "--json", "{{prompt}}"},
				PTYArgs:    []string{"--tui"},
			},
			req:      CommandRequest{Cwd: dir, Prompt: prompt},
			wantArgs: []string{"ask", "--json", prompt},
			wantPTY:  []string{"--tui"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ad, err := AdapterFor(tc.agent)
			if err != nil {
				t.Fatalf("AdapterFor: %v", err)
			}
			gotBin, gotArgs, err := ad.BuildStreamCmd(tc.agent, tc.req)
			if err != nil {
				t.Fatalf("BuildStreamCmd: %v", err)
			}
			if gotBin != binPath {
				t.Fatalf("bin = %q, want %q", gotBin, binPath)
			}
			if !reflect.DeepEqual(gotArgs, tc.wantArgs) {
				t.Fatalf("stream args = %#v\nwant        = %#v", gotArgs, tc.wantArgs)
			}
			// Verify zero shell wrapper.
			for _, bad := range []string{"/bin/sh", "sh", "bash", "zsh", "cmd", "cmd.exe", "powershell"} {
				if strings.EqualFold(filepath.Base(gotBin), bad) {
					t.Fatalf("adapter unexpectedly invoked shell %q", gotBin)
				}
			}

			ptyBin, ptyArgs, err := ad.BuildPTYCmd(tc.agent, tc.req)
			if err != nil {
				t.Fatalf("BuildPTYCmd: %v", err)
			}
			if ptyBin != binPath || !reflect.DeepEqual(ptyArgs, tc.wantPTY) {
				t.Fatalf("pty = (%q, %#v), want (%q, %#v)", ptyBin, ptyArgs, binPath, tc.wantPTY)
			}
		})
	}

	// Reject flag injection via conversation_id or invalid agy mode.
	agy := DetectedAgent{ID: KindAgy, Kind: KindAgy, BinaryPath: binPath, Available: true, Enabled: true}
	ad, _ := AdapterFor(agy)
	if _, _, err := ad.BuildStreamCmd(agy, CommandRequest{Cwd: dir, Prompt: "hi", ConversationID: "--dangerously-skip-permissions"}); err == nil {
		t.Fatal("expected leading '-' conversation_id to be rejected")
	}
	if _, _, err := ad.BuildStreamCmd(agy, CommandRequest{Cwd: dir, Prompt: "hi", Mode: "unsafe-mode"}); err == nil {
		t.Fatal("expected unsupported agy mode to be rejected")
	}

	// Custom pty_only rejects stream mode.
	ptyOnly := DetectedAgent{ID: "tui", Kind: KindCustom, BinaryPath: binPath, Custom: true, CustomMode: CustomModePTYOnly}
	ptyAd, _ := AdapterFor(ptyOnly)
	if _, _, err := ptyAd.BuildStreamCmd(ptyOnly, CommandRequest{Cwd: dir, Prompt: "hi"}); err != ErrStreamNotSupported {
		t.Fatalf("pty_only stream err = %v, want ErrStreamNotSupported", err)
	}
}

func TestAdaptersBlockPromptOptionInjection(t *testing.T) {
	dir := t.TempDir()
	binPath := filepath.Join(dir, "mock-bin")
	flagPrompts := []string{
		"--dangerously-skip-permissions",
		"--yolo",
		"--include-directories=/etc",
		"-c approval_policy=never",
	}

	// Positional adapters (codex, claude) isolate prompt after "--".
	for _, kind := range []string{KindCodex, KindClaude} {
		ag := DetectedAgent{ID: kind, Kind: kind, BinaryPath: binPath, Available: true, Enabled: true}
		ad, err := AdapterFor(ag)
		if err != nil {
			t.Fatalf("AdapterFor(%s): %v", kind, err)
		}
		for _, p := range flagPrompts {
			_, args, err := ad.BuildStreamCmd(ag, CommandRequest{Cwd: dir, Prompt: p})
			if err != nil {
				t.Fatalf("%s BuildStreamCmd(%q): %v", kind, p, err)
			}
			if len(args) < 2 || args[len(args)-2] != "--" || args[len(args)-1] != p {
				t.Fatalf("%s failed to isolate flag-like prompt with '--': %#v", kind, args)
			}
		}
	}

	// Flag-bound adapters (agy, gemini) bind prompt via "--prompt=<prompt>" so
	// yargs/commander/clap never interpret leading '-' prompts as standalone flags.
	for _, kind := range []string{KindAgy, KindGemini} {
		ag := DetectedAgent{ID: kind, Kind: kind, BinaryPath: binPath, Available: true, Enabled: true}
		ad, err := AdapterFor(ag)
		if err != nil {
			t.Fatalf("AdapterFor(%s): %v", kind, err)
		}
		for _, p := range flagPrompts {
			_, args, err := ad.BuildStreamCmd(ag, CommandRequest{Cwd: dir, Prompt: p})
			if err != nil {
				t.Fatalf("%s BuildStreamCmd(%q): %v", kind, p, err)
			}
			if len(args) == 0 || args[0] != "--prompt="+p {
				t.Fatalf("%s failed to bind flag-like prompt with '--prompt=': %#v", kind, args)
			}
		}
	}

	// Custom adapter: supports --flag={{prompt}}, binds "--flag {{prompt}}" as
	// "--flag=<prompt>", isolates positional args with "--", and rejects unsafe
	// short-flag "-q {{prompt}}" when prompt starts with '-'.
	for _, tc := range []struct {
		name       string
		promptArgs []string
		wantCheck  func(args []string, p string) bool
		wantErr    bool
	}{
		{
			name:       "option_bound_template",
			promptArgs: []string{"run", "--prompt={{prompt}}"},
			wantCheck:  func(args []string, p string) bool { return reflect.DeepEqual(args, []string{"run", "--prompt=" + p}) },
		},
		{
			name:       "long_flag_auto_bound",
			promptArgs: []string{"--prompt", "{{prompt}}"},
			wantCheck:  func(args []string, p string) bool { return reflect.DeepEqual(args, []string{"--prompt=" + p}) },
		},
		{
			name:       "positional_auto_double_dash",
			promptArgs: []string{"ask", "{{prompt}}"},
			wantCheck:  func(args []string, p string) bool { return reflect.DeepEqual(args, []string{"ask", "--", p}) },
		},
		{
			name:       "short_flag_leading_dash_rejected",
			promptArgs: []string{"-q", "{{prompt}}"},
			wantErr:    true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ag := DetectedAgent{
				ID: "custom-x", Kind: KindCustom, BinaryPath: binPath,
				Available: true, Enabled: true, Custom: true,
				CustomMode: CustomModePromptFlag, PromptArgs: tc.promptArgs,
			}
			ad, _ := AdapterFor(ag)
			for _, p := range flagPrompts {
				_, args, err := ad.BuildStreamCmd(ag, CommandRequest{Cwd: dir, Prompt: p})
				if tc.wantErr {
					if err == nil {
						t.Fatalf("expected option injection error for %s with %q, got %#v", tc.name, p, args)
					}
					continue
				}
				if err != nil {
					t.Fatalf("%s BuildStreamCmd(%q): %v", tc.name, p, err)
				}
				if !tc.wantCheck(args, p) {
					t.Fatalf("%s args = %#v for prompt %q", tc.name, args, p)
				}
			}
		})
	}
}

func TestGeminiBlocksShortcutConversationIDs(t *testing.T) {
	dir := t.TempDir()
	ag := DetectedAgent{ID: KindGemini, Kind: KindGemini, BinaryPath: filepath.Join(dir, "gemini"), Available: true, Enabled: true}
	ad, _ := AdapterFor(ag)
	for _, bad := range []string{"latest", "LATEST", "0", "1", "42"} {
		if _, _, err := ad.BuildStreamCmd(ag, CommandRequest{Cwd: dir, Prompt: "hi", ConversationID: bad}); err == nil {
			t.Fatalf("gemini stream allowed shortcut conversation_id %q", bad)
		}
		if _, _, err := ad.BuildPTYCmd(ag, CommandRequest{Cwd: dir, ConversationID: bad}); err == nil {
			t.Fatalf("gemini PTY allowed shortcut conversation_id %q", bad)
		}
	}
	if _, args, err := ad.BuildStreamCmd(ag, CommandRequest{Cwd: dir, Prompt: "hi", ConversationID: "gem-uuid-123"}); err != nil || len(args) == 0 {
		t.Fatalf("valid gemini conversation_id rejected: %v", err)
	}
}

func TestParsersCRRegressions(t *testing.T) {
	t.Run("agy_step_update", func(t *testing.T) {
		p := NewStreamParser(KindAgy)
		ev1 := p.ParseLine(`{"type":"step_update","conversation_id":"agy-step-1","thinking_delta":"Analyzing","text_delta":"Working","tool_info":{"tool_id":"ti-1","tool_name":"bash","tool_summary":"ls","status":"running"}}`)
		ev2 := p.ParseLine(`{"type":"step_update","tool_info":{"tool_id":"ti-1","tool_name":"bash","output":"ok","status":"completed"}}`)
		var gotThink, gotText, gotStart, gotEnd bool
		for _, ev := range append(ev1, ev2...) {
			switch ev.Kind {
			case protocol.AgentEventThinkingDelta:
				gotThink = ev.Text == "Analyzing"
			case protocol.AgentEventTextDelta:
				gotText = ev.Text == "Working"
			case protocol.AgentEventToolStart:
				gotStart = ev.ToolID == "ti-1" && ev.ToolName == "bash"
			case protocol.AgentEventToolEnd:
				gotEnd = ev.ToolID == "ti-1" && ev.ToolOutput == "ok" && ev.ToolSuccess != nil && *ev.ToolSuccess
			}
		}
		if !gotThink || !gotText || !gotStart || !gotEnd {
			t.Fatalf("agy step_update missed events: think=%v text=%v start=%v end=%v", gotThink, gotText, gotStart, gotEnd)
		}
	})

	t.Run("claude_system_subtypes_and_input_json_delta", func(t *testing.T) {
		p := NewStreamParser(KindClaude)
		initEvs := p.ParseLine(`{"type":"system","subtype":"init","session_id":"c-1","model":"claude-sonnet-4-5"}`)
		if len(initEvs) != 1 || initEvs[0].Kind != protocol.AgentEventSessionInit || initEvs[0].Model != "claude-sonnet-4-5" {
			t.Fatalf("init system event mismatch: %+v", initEvs)
		}
		// Non-init system events must NOT emit spurious session_init.
		if evs := p.ParseLine(`{"type":"system","subtype":"hook_response","session_id":"c-1"}`); len(evs) != 0 {
			t.Fatalf("hook_response emitted spurious events: %+v", evs)
		}
		if evs := p.ParseLine(`{"type":"system","subtype":"compact_boundary","session_id":"c-1"}`); len(evs) != 0 {
			t.Fatalf("compact_boundary emitted spurious events: %+v", evs)
		}
		// input_json_delta must NOT pollute ToolOutput.
		_ = p.ParseLine(`{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"tu-1","name":"Bash","input":{}}}}`)
		if evs := p.ParseLine(`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"command\":\"ls\"}"}}}`); len(evs) != 0 {
			t.Fatalf("input_json_delta polluted stream with events: %+v", evs)
		}
	})

	t.Run("codex_array_reasoning_summary_and_utf8_delta", func(t *testing.T) {
		p := NewStreamParser(KindCodex)
		evs := p.ParseLine(`{"type":"item.completed","item":{"id":"r-arr","type":"reasoning","summary":[{"type":"summary_text","text":"First step"},{"type":"summary_text","text":"Second step"}]}}`)
		if len(evs) != 1 || evs[0].Kind != protocol.AgentEventThinkingDelta || !strings.Contains(evs[0].Text, "First step") || !strings.Contains(evs[0].Text, "Second step") {
			t.Fatalf("codex array reasoning.summary failed: %+v", evs)
		}
		// Verify codexDelta aligns to valid UTF-8 start even if prior length landed mid-rune.
		p.codexStreamedLen["m-utf8"] = 1 // mid-rune for 3-byte '你'
		delta := p.codexDelta("m-utf8", "你好世界")
		if !utf8.ValidString(delta) {
			t.Fatalf("codexDelta produced invalid UTF-8: %q", delta)
		}
	})

	t.Run("truncated_json_line_and_oversized_turn_done_error", func(t *testing.T) {
		p := NewStreamParser(KindAgy)
		_ = p.ParseLine(`{"type":"init","conversation_id":"c-1"}`)
		evs := p.ParseLineWithMeta(`{"type":"tool_end","tool_output":"`+strings.Repeat("x", 1024), true)
		if len(evs) != 1 || evs[0].Kind != protocol.AgentEventStatus {
			t.Fatalf("expected concise status warning for truncated JSON line, got %+v", evs)
		}

		// Oversized Error on turn_done must be clamped so turn_done still fits < 56 KiB.
		hugeErr := strings.Repeat("错误ERR", 20000)
		split := SplitStreamEvent(protocol.AgentStreamEvent{
			Kind:           protocol.AgentEventTurnDone,
			ConversationID: "c-1",
			Error:          hugeErr,
		}, safeEventChunkBytes)
		if len(split) != 1 || split[0].Kind != protocol.AgentEventTurnDone {
			t.Fatalf("expected single clamped turn_done, got %+v", split)
		}
		wire, err := protocol.MarshalAgentMessage(protocol.AgentMessage{
			Type:  protocol.AgentMsgEvent,
			RunID: "r-1",
			Event: &split[0],
		})
		if err != nil || len(wire) >= 56*1024 {
			t.Fatalf("clamped turn_done failed marshal or exceeded 56 KiB: len=%d err=%v", len(wire), err)
		}
	})
}

func TestAgentCLIAdaptersStreamParsers(t *testing.T) {
	t.Run("claude", func(t *testing.T) {
		p := NewStreamParser(KindClaude)
		lines := []string{
			`{"type":"system","subtype":"init","session_id":"claude-sess-1","model":"claude-sonnet-4-5"}`,
			`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Checking repo"}}}`,
			`{"type":"stream_event","event":{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_1","name":"Bash","input":{}}}}`,
			`{"type":"stream_event","event":{"type":"content_block_delta","index":2,"delta":{"type":"text_delta","text":"Hello "}}}`,
			`{"type":"stream_event","event":{"type":"content_block_delta","index":2,"delta":{"type":"text_delta","text":"world"}}}`,
			// Assistant summary repeats text already streamed; parser must NOT duplicate text, but SHOULD emit tool_update with summary.
			`{"type":"assistant","session_id":"claude-sess-1","message":{"content":[{"type":"thinking","thinking":"Checking repo"},{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"go test ./..."}},{"type":"text","text":"Hello world"}]}}`,
			`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"PASS","is_error":false}]}}`,
			`{"type":"result","subtype":"success","session_id":"claude-sess-1","duration_ms":850,"is_error":false,"usage":{"input_tokens":120,"output_tokens":45}}`,
		}
		var events []protocol.AgentStreamEvent
		for _, line := range lines {
			events = append(events, p.ParseLine(line)...)
		}
		if p.ConversationID() != "claude-sess-1" || !p.SawTurnDone() {
			t.Fatalf("conv=%q sawDone=%v", p.ConversationID(), p.SawTurnDone())
		}
		var text strings.Builder
		var gotInit, gotThink, gotToolStart, gotToolUpdate, gotToolEnd, gotDone bool
		for _, ev := range events {
			switch ev.Kind {
			case protocol.AgentEventSessionInit:
				gotInit = ev.ConversationID == "claude-sess-1" && ev.Model == "claude-sonnet-4-5"
			case protocol.AgentEventThinkingDelta:
				gotThink = gotThink || ev.Text == "Checking repo"
			case protocol.AgentEventTextDelta:
				text.WriteString(ev.Text)
			case protocol.AgentEventToolStart:
				gotToolStart = ev.ToolID == "toolu_1" && ev.ToolName == "Bash"
			case protocol.AgentEventToolUpdate:
				gotToolUpdate = ev.ToolID == "toolu_1" && ev.ToolSummary == "go test ./..."
			case protocol.AgentEventToolEnd:
				gotToolEnd = ev.ToolID == "toolu_1" && ev.ToolOutput == "PASS" && ev.ToolSuccess != nil && *ev.ToolSuccess
			case protocol.AgentEventTurnDone:
				gotDone = ev.DurationMs == 850 && ev.InputTokens == 120 && ev.OutputTokens == 45
			}
		}
		if text.String() != "Hello world" {
			t.Fatalf("claude accumulated text = %q, want %q (must not duplicate)", text.String(), "Hello world")
		}
		if !gotInit || !gotThink || !gotToolStart || !gotToolUpdate || !gotToolEnd || !gotDone {
			t.Fatalf("missing expected claude events: init=%v think=%v start=%v upd=%v end=%v done=%v", gotInit, gotThink, gotToolStart, gotToolUpdate, gotToolEnd, gotDone)
		}
	})

	t.Run("codex", func(t *testing.T) {
		p := NewStreamParser(KindCodex)
		lines := []string{
			`{"type":"thread.started","thread_id":"0199-codex-thread"}`,
			`{"type":"turn.started"}`,
			`{"type":"item.started","item":{"id":"cmd_1","type":"command_execution","command":"git status","status":"in_progress"}}`,
			`{"type":"item.completed","item":{"id":"cmd_1","type":"command_execution","command":"git status","aggregated_output":"clean","exit_code":0,"status":"completed"}}`,
			`{"type":"item.completed","item":{"id":"r_1","type":"reasoning","text":"Repo is clean"}}`,
			`{"type":"item.completed","item":{"id":"m_1","type":"agent_message","text":"All checks pass."}}`,
			`{"type":"turn.completed","usage":{"input_tokens":300,"output_tokens":90}}`,
		}
		var events []protocol.AgentStreamEvent
		for _, line := range lines {
			events = append(events, p.ParseLine(line)...)
		}
		if p.ConversationID() != "0199-codex-thread" || !p.SawTurnDone() {
			t.Fatalf("codex conv=%q sawDone=%v", p.ConversationID(), p.SawTurnDone())
		}
		var gotInit, gotToolStart, gotToolEnd, gotThink, gotText, gotDone bool
		for _, ev := range events {
			switch ev.Kind {
			case protocol.AgentEventSessionInit:
				gotInit = ev.ConversationID == "0199-codex-thread"
			case protocol.AgentEventToolStart:
				gotToolStart = ev.ToolID == "cmd_1" && ev.ToolSummary == "git status"
			case protocol.AgentEventToolEnd:
				gotToolEnd = ev.ToolID == "cmd_1" && ev.ToolOutput == "clean" && ev.ToolSuccess != nil && *ev.ToolSuccess
			case protocol.AgentEventThinkingDelta:
				gotThink = ev.Text == "Repo is clean"
			case protocol.AgentEventTextDelta:
				gotText = ev.Text == "All checks pass."
			case protocol.AgentEventTurnDone:
				gotDone = ev.InputTokens == 300 && ev.OutputTokens == 90 && ev.ConversationID == "0199-codex-thread"
			}
		}
		if !gotInit || !gotToolStart || !gotToolEnd || !gotThink || !gotText || !gotDone {
			t.Fatalf("missing codex events: init=%v start=%v end=%v think=%v text=%v done=%v", gotInit, gotToolStart, gotToolEnd, gotThink, gotText, gotDone)
		}
	})

	t.Run("agy", func(t *testing.T) {
		p := NewStreamParser(KindAgy)
		lines := []string{
			`{"type":"init","conversation_id":"agy-conv-7","model":"gemini-2.5-pro"}`,
			`{"type":"thinking_delta","text":"Planning edit"}`,
			`{"type":"tool_start","tool_id":"t1","tool_name":"read_file","tool_summary":"main.go"}`,
			`{"type":"tool_end","tool_id":"t1","tool_output":"package main","tool_success":true}`,
			`{"type":"text_delta","text":"Done!"}`,
			`{"type":"turn_done","conversation_id":"agy-conv-7","duration_ms":420,"usage":{"input_tokens":50,"output_tokens":20}}`,
		}
		var events []protocol.AgentStreamEvent
		for _, line := range lines {
			events = append(events, p.ParseLine(line)...)
		}
		if p.ConversationID() != "agy-conv-7" || !p.SawTurnDone() || len(events) != 6 {
			t.Fatalf("unexpected agy parse result: conv=%q done=%v count=%d events=%+v", p.ConversationID(), p.SawTurnDone(), len(events), events)
		}
	})

	t.Run("gemini", func(t *testing.T) {
		p := NewStreamParser(KindGemini)
		lines := []string{
			`{"type":"init","session_id":"gem-sess-9","model":"gemini-2.5-flash"}`,
			`{"type":"message","role":"user","content":"echo prompt should be ignored"}`,
			`{"type":"thought","content":"Inspecting files"}`,
			`{"type":"tool_use","tool_id":"call_1","tool_name":"list_dir","parameters":{"path":"."}}`,
			`{"type":"tool_result","tool_id":"call_1","status":"success","output":"a.go\nb.go"}`,
			`{"type":"message","role":"assistant","content":"Found 2 files.","delta":true}`,
			`{"type":"result","status":"success","stats":{"input_tokens":80,"output_tokens":30,"duration_ms":610}}`,
		}
		var events []protocol.AgentStreamEvent
		for _, line := range lines {
			events = append(events, p.ParseLine(line)...)
		}
		if p.ConversationID() != "gem-sess-9" || !p.SawTurnDone() {
			t.Fatalf("gemini conv=%q done=%v", p.ConversationID(), p.SawTurnDone())
		}
		for _, ev := range events {
			if ev.Kind == protocol.AgentEventTextDelta && strings.Contains(ev.Text, "should be ignored") {
				t.Fatalf("gemini parser leaked user prompt echo: %+v", ev)
			}
		}
		if len(events) != 6 {
			t.Fatalf("gemini events len = %d, want 6: %+v", len(events), events)
		}
	})

	t.Run("plain_text_fallback", func(t *testing.T) {
		p := NewStreamParser(KindAgy)
		ev1 := p.ParseLine("Plain warning line without JSON")
		ev2 := p.ParseLine("{not valid json")
		if len(ev1) != 1 || ev1[0].Kind != protocol.AgentEventTextDelta || !strings.Contains(ev1[0].Text, "Plain warning line") {
			t.Fatalf("plain line fallback failed: %+v", ev1)
		}
		if len(ev2) != 1 || ev2[0].Kind != protocol.AgentEventTextDelta || !strings.Contains(ev2[0].Text, "{not valid json") {
			t.Fatalf("broken json fallback failed: %+v", ev2)
		}
	})
}

func TestSplitStreamEventUTF8SafeUnderFrameLimit(t *testing.T) {
	huge := strings.Repeat("你好世界🚀\"\\test\n", 10000)
	parts := SplitStreamEvent(protocol.AgentStreamEvent{
		Kind: protocol.AgentEventTextDelta,
		Text: huge,
	}, safeEventChunkBytes)
	if len(parts) < 4 {
		t.Fatalf("expected multiple chunks, got %d", len(parts))
	}
	var rebuilt strings.Builder
	for i, part := range parts {
		if !utf8.ValidString(part.Text) {
			t.Fatalf("chunk %d split mid-UTF8 rune", i)
		}
		wire, err := protocol.MarshalAgentMessage(protocol.AgentMessage{
			Type:  protocol.AgentMsgEvent,
			RunID: "run-1",
			Event: &part,
		})
		if err != nil {
			t.Fatalf("chunk %d marshal failed: %v", i, err)
		}
		if len(wire) >= 56*1024 {
			t.Fatalf("chunk %d wire size %d >= 56 KiB", i, len(wire))
		}
		rebuilt.WriteString(part.Text)
	}
	if rebuilt.String() != huge {
		t.Fatal("rebuilt chunked text does not match original")
	}
}

func TestClaudeAndCodexModesAndPTYOverrides(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "cli")

	// Built-in specs expose Claude and Codex modes & defaults.
	specByID := make(map[string]builtInSpec)
	for _, s := range builtInSpecs {
		specByID[s.ID] = s
	}
	if claudeSpec := specByID[KindClaude]; claudeSpec.DefaultMode != ModeAsk ||
		!reflect.DeepEqual(claudeSpec.Modes, UnifiedAgentModes()) {
		t.Fatalf("unexpected claude builtInSpec: %+v", claudeSpec)
	}
	if codexSpec := specByID[KindCodex]; codexSpec.DefaultMode != ModeAsk ||
		!reflect.DeepEqual(codexSpec.Modes, UnifiedAgentModes()) {
		t.Fatalf("unexpected codex builtInSpec: %+v", codexSpec)
	}

	// Claude permission-mode (stream + PTY), skipping --permission-mode when mode=="default".
	claudeAgent := DetectedAgent{
		ID: KindClaude, Kind: KindClaude, BinaryPath: bin, Available: true, Enabled: true,
		DefaultMode: "acceptEdits", DefaultModel: "claude-sonnet-4-5", ExtraArgs: []string{"--max-turns", "5"},
	}
	claudeAd, _ := AdapterFor(claudeAgent)
	_, args, err := claudeAd.BuildStreamCmd(claudeAgent, CommandRequest{Cwd: dir, Prompt: "fix bug"})
	if err != nil {
		t.Fatalf("claude default mode stream: %v", err)
	}
	wantClaudeStream := []string{
		"-p", "--output-format", "stream-json", "--verbose", "--include-partial-messages",
		"--permission-mode", "acceptEdits", "--model", "claude-sonnet-4-5", "--max-turns", "5", "--", "fix bug",
	}
	if !reflect.DeepEqual(args, wantClaudeStream) {
		t.Fatalf("claude stream args = %#v\nwant               = %#v", args, wantClaudeStream)
	}
	_, defaultModeArgs, err := claudeAd.BuildStreamCmd(claudeAgent, CommandRequest{Cwd: dir, Prompt: "hi", Mode: "default"})
	if err != nil {
		t.Fatalf("claude mode=default stream: %v", err)
	}
	for _, a := range defaultModeArgs {
		if a == "--permission-mode" {
			t.Fatalf("claude mode=default must omit --permission-mode: %#v", defaultModeArgs)
		}
	}
	_, claudePTY, err := claudeAd.BuildPTYCmd(claudeAgent, CommandRequest{Cwd: dir, ConversationID: "s-1"})
	if err != nil {
		t.Fatalf("claude PTY: %v", err)
	}
	wantClaudePTY := []string{"--resume", "s-1", "--permission-mode", "acceptEdits", "--model", "claude-sonnet-4-5", "--max-turns", "5"}
	if !reflect.DeepEqual(claudePTY, wantClaudePTY) {
		t.Fatalf("claude PTY = %#v, want %#v", claudePTY, wantClaudePTY)
	}
	if _, _, err := claudeAd.BuildStreamCmd(claudeAgent, CommandRequest{Cwd: dir, Prompt: "hi", Mode: "bypassAll"}); err == nil {
		t.Fatal("expected unsupported claude mode to be rejected")
	}

	// Codex --skip-git-repo-check, mode mapping, resume ordering, and PTY -C retention.
	codexAgent := DetectedAgent{
		ID: KindCodex, Kind: KindCodex, BinaryPath: bin, Available: true, Enabled: true,
		DefaultMode: "workspace-write", DefaultModel: "gpt-5-codex", ExtraArgs: []string{"-c", "approval_policy=on-request"},
	}
	codexAd, _ := AdapterFor(codexAgent)
	for _, tc := range []struct {
		mode     string
		wantFlag []string
	}{
		{"read-only", []string{"--sandbox", "read-only"}},
		{"workspace-write", []string{"--sandbox", "workspace-write"}},
		{"full-auto", []string{"--full-auto"}},
	} {
		_, got, err := codexAd.BuildStreamCmd(codexAgent, CommandRequest{
			Cwd: dir, Prompt: "check", ConversationID: "thr-1", Mode: tc.mode,
		})
		if err != nil {
			t.Fatalf("codex mode %s stream: %v", tc.mode, err)
		}
		want := append([]string{"exec", "--json", "--skip-git-repo-check", "-C", dir}, tc.wantFlag...)
		want = append(want, "-m", "gpt-5-codex", "-c", "approval_policy=on-request", "resume", "thr-1", "--", "check")
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("codex mode %s stream =\n%#v\nwant =\n%#v", tc.mode, got, want)
		}
	}
	_, codexPTY, err := codexAd.BuildPTYCmd(codexAgent, CommandRequest{Cwd: dir, ConversationID: "thr-1"})
	if err != nil {
		t.Fatalf("codex PTY resume: %v", err)
	}
	wantCodexPTY := []string{"-C", dir, "--sandbox", "workspace-write", "-m", "gpt-5-codex", "-c", "approval_policy=on-request", "resume", "thr-1"}
	if !reflect.DeepEqual(codexPTY, wantCodexPTY) {
		t.Fatalf("codex PTY = %#v\nwant      = %#v", codexPTY, wantCodexPTY)
	}
	if _, _, err := codexAd.BuildStreamCmd(codexAgent, CommandRequest{Cwd: dir, Prompt: "hi", Mode: "danger-full-access"}); err == nil {
		t.Fatal("expected unsupported codex mode to be rejected")
	}

	// Gemini PTY honors DefaultModel and ExtraArgs.
	geminiAgent := DetectedAgent{
		ID: KindGemini, Kind: KindGemini, BinaryPath: bin, Available: true, Enabled: true,
		DefaultModel: "gemini-2.5-pro", ExtraArgs: []string{"--sandbox"},
	}
	geminiAd, _ := AdapterFor(geminiAgent)
	_, gemPTY, err := geminiAd.BuildPTYCmd(geminiAgent, CommandRequest{Cwd: dir, ConversationID: "gem-uuid-9"})
	if err != nil {
		t.Fatalf("gemini PTY: %v", err)
	}
	wantGemPTY := []string{"--resume", "gem-uuid-9", "--model", "gemini-2.5-pro", "--sandbox"}
	if !reflect.DeepEqual(gemPTY, wantGemPTY) {
		t.Fatalf("gemini PTY = %#v, want %#v", gemPTY, wantGemPTY)
	}
}

func TestCodexParserDeduplicatesCumulativeToolOutput(t *testing.T) {
	p := NewStreamParser(KindCodex)
	lines := []string{
		`{"type":"item.started","item":{"id":"cmd_1","type":"command_execution","command":"go test ./...","status":"in_progress"}}`,
		`{"type":"item.updated","item":{"id":"cmd_1","type":"command_execution","command":"go test ./...","aggregated_output":"line1\n"}}`,
		`{"type":"item.updated","item":{"id":"cmd_1","type":"command_execution","command":"go test ./...","aggregated_output":"line1\nline2\n"}}`,
		// Duplicate update with identical cumulative output must emit nothing.
		`{"type":"item.updated","item":{"id":"cmd_1","type":"command_execution","command":"go test ./...","aggregated_output":"line1\nline2\n"}}`,
		`{"type":"item.completed","item":{"id":"cmd_1","type":"command_execution","command":"go test ./...","aggregated_output":"line1\nline2\nline3\n","exit_code":0,"status":"completed"}}`,
	}
	var toolOut strings.Builder
	var updates, ends int
	for _, line := range lines {
		for _, ev := range p.ParseLine(line) {
			switch ev.Kind {
			case protocol.AgentEventToolUpdate:
				updates++
				toolOut.WriteString(ev.ToolOutput)
			case protocol.AgentEventToolEnd:
				ends++
				toolOut.WriteString(ev.ToolOutput)
			}
		}
	}
	if updates != 2 || ends != 1 {
		t.Fatalf("updates=%d ends=%d, want 2 updates and 1 end", updates, ends)
	}
	if got := toolOut.String(); got != "line1\nline2\nline3\n" {
		t.Fatalf("accumulated tool output = %q, want %q (must not duplicate)", got, "line1\nline2\nline3\n")
	}

	// Second tool whose item.completed repeats the exact output already sent by item.updated.
	_ = p.ParseLine(`{"type":"item.started","item":{"id":"cmd_2","type":"command_execution","command":"ls"}}`)
	u := p.ParseLine(`{"type":"item.updated","item":{"id":"cmd_2","type":"command_execution","command":"ls","aggregated_output":"a.go\n"}}`)
	c := p.ParseLine(`{"type":"item.completed","item":{"id":"cmd_2","type":"command_execution","command":"ls","aggregated_output":"a.go\n","exit_code":0,"status":"completed"}}`)
	if len(u) != 1 || u[0].ToolOutput != "a.go\n" {
		t.Fatalf("cmd_2 update = %+v, want a.go\\n", u)
	}
	if len(c) != 1 || c[0].Kind != protocol.AgentEventToolEnd || c[0].ToolOutput != "" {
		t.Fatalf("cmd_2 completed should emit empty delta output, got %+v", c)
	}
}
