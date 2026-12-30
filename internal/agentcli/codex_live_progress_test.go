package agentcli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestUnwrapShellCommandAndCodexSummaries(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{
			in:   `"C:\Program Files\PowerShell\7\pwsh.exe" -Command 'git rev-parse --short HEAD'`,
			want: `git rev-parse --short HEAD`,
		},
		{
			in:   `powershell.exe -NoLogo -NoProfile -ExecutionPolicy Bypass -Command "go test ./internal/agentcli"`,
			want: `go test ./internal/agentcli`,
		},
		{
			in:   `cmd.exe /d /s /c "dir /b src"`,
			want: `dir /b src`,
		},
		{
			in:   `/bin/zsh -lc 'git status --short'`,
			want: `git status --short`,
		},
		{
			in:   `/usr/bin/env bash -c "echo hello"`,
			want: `echo hello`,
		},
		{
			in:   `git diff --stat`,
			want: `git diff --stat`,
		},
	}
	for _, tc := range cases {
		if got := UnwrapShellCommand(tc.in); got != tc.want {
			t.Errorf("UnwrapShellCommand(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// formatCodexCommandSummary prefers commandActions when present, else unwraps command.
	cmdItem := map[string]any{
		"type":    "commandExecution",
		"command": `"C:\Program Files\PowerShell\7\pwsh.exe" -Command 'Get-Content README.md'`,
		"commandActions": []any{
			map[string]any{"type": "read", "path": "README.md"},
			map[string]any{"type": "search", "query": "codex", "path": "internal/agentcli"},
		},
	}
	if got := formatCodexCommandSummary(cmdItem); got != "README.md && codex (internal/agentcli)" {
		t.Fatalf("formatCodexCommandSummary(actions) = %q", got)
	}
	cmdItemFallback := map[string]any{
		"type":    "commandExecution",
		"command": `"C:\Program Files\PowerShell\7\pwsh.exe" -Command 'git rev-parse --short HEAD'`,
	}
	if got := formatCodexCommandSummary(cmdItemFallback); got != "git rev-parse --short HEAD" {
		t.Fatalf("formatCodexCommandSummary(fallback) = %q", got)
	}

	// formatCodexFileChangeSummary renders clean file path list instead of dumping raw JSON diffs.
	fcSummary := formatCodexFileChangeSummary([]any{
		map[string]any{"path": "internal/agentcli/interactive_codex.go", "kind": "update", "diff": "@@ -1,3 +1,5 @@ huge raw diff"},
		map[string]any{"path": "cmd/deskpeer/session_agent.go", "kind": "update", "diff": "@@ -10 +10 @@"},
	})
	if strings.Contains(fcSummary, "huge raw diff") || !strings.Contains(fcSummary, "interactive_codex.go") || !strings.Contains(fcSummary, "session_agent.go") {
		t.Fatalf("formatCodexFileChangeSummary = %q", fcSummary)
	}

	// formatCodexToolNameAndSummary handles new Codex v2 item types cleanly.
	if name, sum := formatCodexToolNameAndSummary(map[string]any{"tool": "spawn_agent", "prompt": "inspect tests"}, "collabAgentToolCall"); name != "spawn_agent" || sum != "inspect tests" {
		t.Fatalf("collabAgentToolCall = (%q, %q)", name, sum)
	}
	if name, sum := formatCodexToolNameAndSummary(map[string]any{"path": "docs/arch.png"}, "imageView"); name != "view_file" || sum != "docs/arch.png" {
		t.Fatalf("imageView = (%q, %q)", name, sum)
	}
	if name, sum := formatCodexToolNameAndSummary(map[string]any{}, "contextCompaction"); name != "contextCompaction" || sum != "Compact conversation context" {
		t.Fatalf("contextCompaction = (%q, %q)", name, sum)
	}

	// formatCodexPlanStatus reports in-progress step + progress count.
	planStatus := formatCodexPlanStatus(map[string]any{
		"plan": []any{
			map[string]any{"step": "Read files", "status": "completed"},
			map[string]any{"step": "Run unit tests", "status": "inProgress"},
			map[string]any{"step": "Summarize", "status": "pending"},
		},
	})
	if planStatus != "Step 2/3: Run unit tests" {
		t.Fatalf("formatCodexPlanStatus = %q, want 'Step 2/3: Run unit tests'", planStatus)
	}
}

func TestCodexAppServerStreamStateLiveProgress(t *testing.T) {
	st := newCodexAppServerStreamState()

	// 1. turn/started and pre-content MCP startup notice emit live status.
	evs, _, _, _ := st.parseNotification("turn/started", map[string]any{})
	if len(evs) != 1 || evs[0].Kind != protocol.AgentEventStatus || evs[0].Status != "Running…" {
		t.Fatalf("turn/started = %+v", evs)
	}
	evs, _, _, _ = st.parseNotification("mcpServer/startupStatus/updated", map[string]any{"name": "deskpeer", "status": "starting"})
	if len(evs) != 1 || evs[0].Kind != protocol.AgentEventStatus || !strings.Contains(evs[0].Status, "deskpeer") {
		t.Fatalf("mcpServer startup = %+v", evs)
	}

	// 2. item/started(reasoning) emits Thinking…; multiple reasoning items and summaryPartAdded insert \n\n.
	evs, _, _, _ = st.parseNotification("item/started", map[string]any{
		"item": map[string]any{"id": "rs_1", "type": "reasoning"},
	})
	if len(evs) != 1 || evs[0].Kind != protocol.AgentEventStatus || evs[0].Status != "Thinking…" {
		t.Fatalf("item/started reasoning = %+v", evs)
	}
	// Once turn content has started, late MCP startup notifications must not overwrite live status.
	if lateMCP, _, _, _ := st.parseNotification("mcpServer/startupStatus/updated", map[string]any{"name": "late", "status": "starting"}); len(lateMCP) != 0 {
		t.Fatalf("expected late MCP startup suppressed after turn content, got %+v", lateMCP)
	}

	var thinking strings.Builder
	for _, call := range []struct {
		method string
		params map[string]any
	}{
		{"item/reasoning/summaryTextDelta", map[string]any{"itemId": "rs_1", "delta": "First thought"}},
		{"item/reasoning/summaryPartAdded", map[string]any{"itemId": "rs_1", "summaryIndex": 1}},
		{"item/reasoning/summaryTextDelta", map[string]any{"itemId": "rs_1", "delta": "Second part"}},
		{"item/reasoning/summaryTextDelta", map[string]any{"itemId": "rs_2", "delta": "Next reasoning block"}},
	} {
		out, _, _, _ := st.parseNotification(call.method, call.params)
		for _, ev := range out {
			if ev.Kind == protocol.AgentEventThinkingDelta {
				thinking.WriteString(ev.Text)
			}
		}
	}
	wantThinking := "First thought\n\nSecond part\n\nNext reasoning block"
	if thinking.String() != wantThinking {
		t.Fatalf("thinking = %q, want %q", thinking.String(), wantThinking)
	}

	// 3. commandExecution unwraps pwsh wrapper, streams outputDelta & terminalInteraction, and completes cleanly.
	evs, _, _, _ = st.parseNotification("item/started", map[string]any{
		"item": map[string]any{
			"id":      "cmd_1",
			"type":    "commandExecution",
			"command": `"C:\Program Files\PowerShell\7\pwsh.exe" -Command 'git status'`,
		},
	})
	if len(evs) != 1 || evs[0].Kind != protocol.AgentEventToolStart || evs[0].ToolSummary != "git status" {
		t.Fatalf("commandExecution start = %+v", evs)
	}
	evs, _, _, _ = st.parseNotification("item/commandExecution/outputDelta", map[string]any{"itemId": "cmd_1", "delta": "M main.go\n"})
	if len(evs) != 1 || evs[0].Kind != protocol.AgentEventToolUpdate || evs[0].ToolOutput != "M main.go\n" {
		t.Fatalf("commandExecution outputDelta = %+v", evs)
	}
	evs, _, _, _ = st.parseNotification("item/commandExecution/terminalInteraction", map[string]any{"itemId": "cmd_1", "stdin": "y"})
	if len(evs) != 1 || evs[0].Kind != protocol.AgentEventToolUpdate || !strings.Contains(evs[0].ToolOutput, "> y") {
		t.Fatalf("terminalInteraction = %+v", evs)
	}

	// 4. fileChange patchUpdated, mcpToolCall progress, turn/plan/updated, autoApprovalReview.
	evs, _, _, _ = st.parseNotification("item/fileChange/patchUpdated", map[string]any{
		"itemId":  "fc_1",
		"changes": []any{map[string]any{"path": "a.go", "diff": "raw"}},
	})
	if len(evs) != 1 || evs[0].ToolSummary != "a.go" {
		t.Fatalf("patchUpdated = %+v", evs)
	}
	evs, _, _, _ = st.parseNotification("item/mcpToolCall/progress", map[string]any{"itemId": "mcp_1", "message": "Indexing workspace"})
	if len(evs) != 2 || evs[0].Kind != protocol.AgentEventToolUpdate || evs[1].Kind != protocol.AgentEventStatus {
		t.Fatalf("mcpToolCall/progress = %+v", evs)
	}
	evs, _, _, _ = st.parseNotification("turn/plan/updated", map[string]any{
		"plan": []any{map[string]any{"step": "Verify fix", "status": "inProgress"}},
	})
	if len(evs) != 1 || !strings.Contains(evs[0].Status, "Verify fix") {
		t.Fatalf("turn/plan/updated = %+v", evs)
	}
	evs, _, _, _ = st.parseNotification("item/autoApprovalReview/started", map[string]any{})
	if len(evs) != 1 || evs[0].Status != "Reviewing action approval…" {
		t.Fatalf("autoApprovalReview = %+v", evs)
	}

	// 5. Retryable vs fatal error notifications & failed turn fallback to lastNonRetryError.
	evs, _, _, _ = st.parseNotification("error", map[string]any{"message": "rate limited", "willRetry": true})
	if len(evs) != 1 || evs[0].Status != "Retrying: rate limited" || st.lastNonRetryError() != "" {
		t.Fatalf("retryable error = %+v lastNonRetry=%q", evs, st.lastNonRetryError())
	}
	evs, _, _, _ = st.parseNotification("error", map[string]any{"message": "auth expired", "willRetry": false})
	if len(evs) != 1 || st.lastNonRetryError() != "auth expired" {
		t.Fatalf("fatal error = %+v lastNonRetry=%q", evs, st.lastNonRetryError())
	}
	_, _, _, comp := st.parseNotification("turn/completed", map[string]any{"turn": map[string]any{"status": "failed"}})
	if comp == nil || comp.errMsg != "auth expired" {
		t.Fatalf("turn/completed failed = %+v, want errMsg='auth expired'", comp)
	}
}

func TestCodexExecParserMultiReasoningUnwrapAndBenignWarningFilter(t *testing.T) {
	p := NewStreamParser(KindCodex)
	lines := []string{
		`{"type":"thread.started","thread_id":"th-exec-1"}`,
		`{"type":"item.completed","item":{"id":"w0","type":"error","message":"Codex is ignoring 2 unrecognized configuration settings"}}`,
		`{"type":"item.started","item":{"id":"r1","type":"reasoning"}}`,
		`{"type":"item.completed","item":{"id":"r1","type":"reasoning","text":"Check git status first."}}`,
		`{"type":"item.started","item":{"id":"c1","type":"command_execution","command":"\"C:\\Program Files\\PowerShell\\7\\pwsh.exe\" -Command 'git status'"}}`,
		`{"type":"item.completed","item":{"id":"c1","type":"command_execution","command":"\"C:\\Program Files\\PowerShell\\7\\pwsh.exe\" -Command 'git status'","aggregated_output":"clean\n","exit_code":0}}`,
		`{"type":"item.completed","item":{"id":"r2","type":"reasoning","text":"Everything is clean."}}`,
		`{"type":"item.completed","item":{"id":"m1","type":"agent_message","text":"Repository is clean."}}`,
		`{"type":"turn.completed","usage":{"input_tokens":11,"output_tokens":7}}`,
	}

	var thinking strings.Builder
	var sawBenignWarning bool
	var sawThinkingStatus bool
	var cmdStartSummary string
	for _, line := range lines {
		for _, ev := range p.ParseLine(line) {
			switch ev.Kind {
			case protocol.AgentEventStatus:
				if strings.Contains(strings.ToLower(ev.Status), "unrecognized configuration") {
					sawBenignWarning = true
				}
				if ev.Status == "Thinking…" {
					sawThinkingStatus = true
				}
			case protocol.AgentEventThinkingDelta:
				thinking.WriteString(ev.Text)
			case protocol.AgentEventToolStart:
				cmdStartSummary = ev.ToolSummary
			}
		}
	}
	if sawBenignWarning {
		t.Fatal("expected benign unrecognized configuration warning to be filtered")
	}
	if !sawThinkingStatus {
		t.Fatal("expected item.started(reasoning) to emit Thinking… status")
	}
	if want := "Check git status first.\n\nEverything is clean."; thinking.String() != want {
		t.Fatalf("exec reasoning = %q, want %q", thinking.String(), want)
	}
	if cmdStartSummary != "git status" {
		t.Fatalf("exec command summary = %q, want 'git status'", cmdStartSummary)
	}
}

func buildFakeCodexBinary(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "main.go")
	binName := "codex"
	if runtime.GOOS == "windows" {
		binName = "codex.exe"
	}
	binPath := filepath.Join(dir, binName)
	const src = `package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"time"
)

func main() {
	args := os.Args[1:]
	for _, a := range args {
		if a == "--stdio" {
			fmt.Fprintln(os.Stderr, "error: unexpected argument '--stdio' found")
			os.Exit(2)
		}
	}
	if len(args) >= 2 && args[0] == "exec" && args[1] == "--help" {
		fmt.Println("Usage: codex exec [OPTIONS]\n  --full-auto")
		return
	}
	if len(args) >= 1 && args[0] == "--help" {
		if os.Getenv("FAKE_CODEX_SLOW_ROOT_HELP") == "1" {
			time.Sleep(5 * time.Second)
		}
		fmt.Println("Commands:\n  exec\n  app-server  Start JSON-RPC app server")
		return
	}
	if len(args) >= 1 && args[0] == "app-server" {
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			var req map[string]any
			if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
				continue
			}
			method, _ := req["method"].(string)
			id := req["id"]
			switch method {
			case "initialize":
				out, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"userAgent": "codex-0.130"}})
				fmt.Println(string(out))
			case "thread/start":
				out, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"thread": map[string]any{"id": "th-no-stdio-1"}}})
				fmt.Println(string(out))
			case "turn/start":
				out, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"turn": map[string]any{"id": "turn-1"}}})
				fmt.Println(string(out))
				fmt.Println(` + "`" + `{"jsonrpc":"2.0","method":"turn/started","params":{}}` + "`" + `)
				fmt.Println(` + "`" + `{"jsonrpc":"2.0","method":"item/started","params":{"item":{"id":"rs1","type":"reasoning"}}}` + "`" + `)
				fmt.Println(` + "`" + `{"jsonrpc":"2.0","method":"item/reasoning/summaryTextDelta","params":{"itemId":"rs1","delta":"Checking repo"}}` + "`" + `)
				fmt.Println(` + "`" + `{"jsonrpc":"2.0","method":"item/started","params":{"item":{"id":"c1","type":"commandExecution","command":"\"C:\\Program Files\\PowerShell\\7\\pwsh.exe\" -Command 'git status'"}}}` + "`" + `)
				fmt.Println(` + "`" + `{"jsonrpc":"2.0","method":"item/commandExecution/outputDelta","params":{"itemId":"c1","delta":"On branch main\n"}}` + "`" + `)
				fmt.Println(` + "`" + `{"jsonrpc":"2.0","method":"item/completed","params":{"item":{"id":"c1","type":"commandExecution","command":"\"C:\\Program Files\\PowerShell\\7\\pwsh.exe\" -Command 'git status'","aggregatedOutput":"On branch main\n","exitCode":0,"status":"completed"}}}` + "`" + `)
				fmt.Println(` + "`" + `{"jsonrpc":"2.0","method":"item/agentMessage/delta","params":{"itemId":"m1","delta":"All clean."}}` + "`" + `)
				fmt.Println(` + "`" + `{"jsonrpc":"2.0","method":"turn/completed","params":{"turn":{"id":"turn-1","status":"completed"}}}` + "`" + `)
			}
		}
		return
	}
	os.Exit(1)
}
`
	if err := os.WriteFile(srcPath, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "build", "-o", binPath, srcPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fake codex binary: %v\n%s", err, string(out))
	}
	return binPath
}

func TestCodexAppServerOmitsStdioAndReprobesIncompleteDiscoveryCaps(t *testing.T) {
	ClearCapabilitiesCache()
	t.Cleanup(ClearCapabilitiesCache)

	binPath := buildFakeCodexBinary(t)
	cwd := t.TempDir()
	// Warm up freshly built binary so Windows Defender scan doesn't eat the short probe timeout.
	_, _ = exec.Command(binPath, "exec", "--help").CombinedOutput()

	// 1. Simulate discovery sub-budget expiring after `codex exec --help` succeeds
	//    but before root `codex --help` completes: cache MUST NOT be poisoned!
	t.Setenv("FAKE_CODEX_SLOW_ROOT_HELP", "1")
	shortCtx, shortCancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
	partialCaps := probeAgentCapabilitiesInDirs(shortCtx, KindCodex, binPath, nil, runtime.GOOS)
	shortCancel()
	if !partialCaps.Probed || partialCaps.CodexAppServer || partialCaps.CodexRootHelpProbed {
		t.Fatalf("expected partial discovery caps without CodexRootHelpProbed, got %+v", partialCaps)
	}

	// 2. When an interactive run starts with full budget, ensureAgentCapabilitiesForRequest
	//    MUST re-probe root `--help` and discover CodexAppServer=true.
	t.Setenv("FAKE_CODEX_SLOW_ROOT_HELP", "")
	agent := DetectedAgent{
		ID:             KindCodex,
		Kind:           KindCodex,
		Name:           "Codex",
		BinaryPath:     binPath,
		Available:      true,
		Enabled:        true,
		SupportsStream: true,
		Capabilities:   partialCaps,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	ensureAgentCapabilitiesForRequest(ctx, &agent, "", true)
	if !agent.Capabilities.CodexAppServer || !agent.Capabilities.CodexRootHelpProbed {
		t.Fatalf("expected CodexAppServer + CodexRootHelpProbed after re-probe, got %+v", agent.Capabilities)
	}

	// 3. RunStream against strict fake codex that rejects `--stdio` with exit code 2.
	runner := NewRunner()
	var (
		gotThinking strings.Builder
		gotText     strings.Builder
		cmdSummary  string
		cmdDelta    string
	)
	res, err := runner.RunStream(ctx, StreamRunRequest{
		Agent:        agent,
		Cwd:          cwd,
		AllowedRoots: []string{cwd},
		Prompt:       "check git status",
		OnApproval: func(_ context.Context, _ protocol.AgentApprovalRequest) (string, string, error) {
			return protocol.AgentApprovalAllowOnce, "", nil
		},
		OnEvent: func(ev protocol.AgentStreamEvent) {
			switch ev.Kind {
			case protocol.AgentEventThinkingDelta:
				gotThinking.WriteString(ev.Text)
			case protocol.AgentEventTextDelta:
				gotText.WriteString(ev.Text)
			case protocol.AgentEventToolStart:
				cmdSummary = ev.ToolSummary
			case protocol.AgentEventToolUpdate:
				cmdDelta += ev.ToolOutput
			}
		},
	})
	if err != nil {
		t.Fatalf("RunStream failed (did codex app-server pass --stdio?): %v", err)
	}
	if res.ConversationID != "th-no-stdio-1" {
		t.Fatalf("ConversationID = %q, want th-no-stdio-1", res.ConversationID)
	}
	if gotThinking.String() != "Checking repo" {
		t.Fatalf("thinking = %q, want 'Checking repo'", gotThinking.String())
	}
	if cmdSummary != "git status" {
		t.Fatalf("tool summary = %q, want 'git status'", cmdSummary)
	}
	if !strings.Contains(cmdDelta, "On branch main") {
		t.Fatalf("expected incremental command output delta, got %q", cmdDelta)
	}
	if gotText.String() != "All clean." {
		t.Fatalf("text = %q, want 'All clean.'", gotText.String())
	}
}

func TestCodexExecStreamParserHandlesPlanCollabImageViewAndCompaction(t *testing.T) {
	p := NewStreamParser(KindCodex)

	// 1. plan item started (empty text -> Planning… status) and completed (text -> ThinkingDelta).
	evs := p.ParseLine(`{"type":"item.started","item":{"id":"pl1","type":"plan"}}`)
	if len(evs) != 1 || evs[0].Kind != protocol.AgentEventStatus || evs[0].Status != "Planning…" {
		t.Fatalf("plan started = %+v, want Planning… status", evs)
	}
	evs = p.ParseLine(`{"type":"item.completed","item":{"id":"pl1","type":"plan","text":"1. Inspect files"}}`)
	if len(evs) != 1 || evs[0].Kind != protocol.AgentEventThinkingDelta || evs[0].Text != "1. Inspect files" {
		t.Fatalf("plan completed = %+v, want ThinkingDelta", evs)
	}

	// 2. collab_agent_tool_call, image_view, and context_compaction emit structured tool events.
	cases := []string{
		`{"type":"item.started","item":{"id":"ca1","type":"collab_agent_tool_call","tool":"spawn_agent"}}`,
		`{"type":"item.started","item":{"id":"iv1","type":"image_view","path":"shot.png"}}`,
		`{"type":"item.completed","item":{"id":"cc1","type":"context_compaction"}}`,
	}
	for _, line := range cases {
		evs := p.ParseLine(line)
		if len(evs) == 0 || evs[0].Kind != protocol.AgentEventToolStart {
			t.Fatalf("ParseLine(%s) = %+v, want ToolStart", line, evs)
		}
		if evs[0].ToolName == "" {
			t.Fatalf("ParseLine(%s) emitted empty ToolName: %+v", line, evs[0])
		}
	}
}

