package agentcli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestInteractiveCapabilitiesDetectionAndBrokers(t *testing.T) {
	agyCaps := ParseCLICapabilitiesFromHelp(KindAgy, "Commands:\n  acp  Start ACP stdio bridge\n  --prompt  --effort\n")
	if !agyCaps.AgyACP || !agyCaps.AgyEffortFlag {
		t.Fatalf("expected AgyACP + AgyEffortFlag, got %+v", agyCaps)
	}
	claudeCaps := ParseCLICapabilitiesFromHelp(KindClaude, "Options:\n  --input-format <fmt>\n  --permission-prompt-tool <tool>\n  --effort <level>\n")
	if !claudeCaps.ClaudeInteractiveStream {
		t.Fatalf("expected ClaudeInteractiveStream, got %+v", claudeCaps)
	}
	codexCaps := ParseCLICapabilitiesFromHelp(KindCodex, "Commands:\n  exec\n  app-server  Start JSON-RPC app server\n")
	if !codexCaps.CodexAppServer {
		t.Fatalf("expected CodexAppServer, got %+v", codexCaps)
	}

	// Recommended label stripping
	lbl, rec := extractRecommendedChoice("Staging (Recommended)")
	if !rec || lbl != "Staging" {
		t.Fatalf("extractRecommendedChoice = (%q, %v)", lbl, rec)
	}
	lbl2, rec2 := extractRecommendedChoice("主方案（推荐）")
	if !rec2 || lbl2 != "主方案" {
		t.Fatalf("extractRecommendedChoice zh = (%q, %v)", lbl2, rec2)
	}

	// ApprovalBroker RequestWithOption + ResolveOption (does NOT auto-bypass non-agent_run)
	ab := NewApprovalBroker()
	req := protocol.AgentApprovalRequest{
		ID:     "ap-opt-1",
		Action: "run_command",
		Title:  "Run command",
		Reason: "tool_permission",
		Options: []protocol.AgentApprovalOption{
			{ID: "allow_once", Label: "Allow once", Decision: protocol.AgentApprovalAllowOnce},
			{ID: "allow_always", Label: "Always allow", Decision: protocol.AgentApprovalAllowAlways},
		},
	}
	go func() {
		time.Sleep(15 * time.Millisecond)
		if _, err := ab.ResolveOption("ap-opt-1", protocol.AgentApprovalAllowAlways, "allow_always"); err != nil {
			t.Errorf("ResolveOption returned error: %v", err)
		}
	}()
	dec, optID, err := ab.RequestWithOption(context.Background(), req, nil)
	if err != nil || dec != protocol.AgentApprovalAllowAlways || optID != "allow_always" {
		t.Fatalf("RequestWithOption = (%q, %q, %v)", dec, optID, err)
	}

	// QuestionBroker submit + cancel + not-found
	qb := NewQuestionBroker()
	qReq := protocol.AgentQuestionRequest{
		ID: "q-broker-1",
		Questions: []protocol.AgentQuestionItem{
			{ID: "q1", Question: "Pick one?"},
		},
	}
	go func() {
		time.Sleep(15 * time.Millisecond)
		if _, err := qb.Resolve("q-broker-1", []protocol.AgentQuestionAnswerItem{{QuestionID: "q1", Selected: []string{"1"}}}, false); err != nil {
			t.Errorf("QuestionBroker.Resolve submit returned error: %v", err)
		}
	}()
	ans, cancelled, err := qb.Request(context.Background(), qReq, nil)
	if err != nil || cancelled || len(ans) != 1 || ans[0].QuestionID != "q1" || len(ans[0].Selected) != 1 || ans[0].Selected[0] != "1" {
		t.Fatalf("QuestionBroker submit = (%+v, %v, %v)", ans, cancelled, err)
	}

	qReq2 := protocol.AgentQuestionRequest{
		ID:        "q-broker-2",
		Questions: []protocol.AgentQuestionItem{{ID: "q1", Question: "Skip?"}},
	}
	go func() {
		time.Sleep(15 * time.Millisecond)
		_, _ = qb.Resolve("q-broker-2", nil, true)
	}()
	if _, wasCancelled, err := qb.Request(context.Background(), qReq2, nil); !wasCancelled || !errors.Is(err, ErrQuestionCancelled) {
		t.Fatalf("expected ErrQuestionCancelled, got cancelled=%v err=%v", wasCancelled, err)
	}
	if _, err := qb.Resolve("does-not-exist", nil, false); !errors.Is(err, ErrQuestionNotFound) {
		t.Fatalf("expected ErrQuestionNotFound for unknown question ID, got %v", err)
	}
}

// writeFakeCLIWrapper creates a tiny executable wrapper invoking this test binary's
// TestInteractiveFakeCLIHelper subprocess so interactive stdin/stdout JSON-RPC drivers
// run end-to-end without external interpreters.
func writeFakeCLIWrapper(t *testing.T, name, mode string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell wrapper fake CLI test runs on Unix")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), name)
	body := fmt.Sprintf("#!/bin/sh\nexport DESKPEER_FAKE_CLI_MODE=%q\nexec %q -test.run=^TestInteractiveFakeCLIHelper$ -- \"$@\"\n", mode, exe)
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return script
}

func TestInteractiveAgyACPPermissionAndElicitation(t *testing.T) {
	wrapper := writeFakeCLIWrapper(t, "agy", "agy-acp-full")
	cwd := t.TempDir()
	runner := NewRunner()

	var mu sync.Mutex
	var events []protocol.AgentStreamEvent
	var gotApproval protocol.AgentApprovalRequest
	var gotQuestion protocol.AgentQuestionRequest

	res, err := runner.RunStream(context.Background(), StreamRunRequest{
		Agent: DetectedAgent{
			ID:             KindAgy,
			Kind:           KindAgy,
			Name:           "Antigravity",
			BinaryPath:     wrapper,
			Available:      true,
			Enabled:        true,
			SupportsStream: true,
			Capabilities:   CLICapabilities{Probed: true, AgyACP: true, AgyEffortFlag: true},
		},
		Cwd:             cwd,
		AllowedRoots:    []string{cwd},
		Prompt:          "Check DeskPeerService and ask confirmation",
		Mode:            "plan",
		Model:           "gemini-2.5-pro",
		ReasoningEffort: "high",
		OnEvent: func(ev protocol.AgentStreamEvent) {
			mu.Lock()
			events = append(events, ev)
			mu.Unlock()
		},
		OnApproval: func(_ context.Context, req protocol.AgentApprovalRequest) (string, string, error) {
			mu.Lock()
			gotApproval = req
			mu.Unlock()
			return protocol.AgentApprovalAllowAlways, "opt_always", nil
		},
		OnQuestion: func(_ context.Context, req protocol.AgentQuestionRequest) ([]protocol.AgentQuestionAnswerItem, bool, error) {
			mu.Lock()
			gotQuestion = req
			mu.Unlock()
			return []protocol.AgentQuestionAnswerItem{
				{QuestionID: "q1", Selected: []string{"1"}, OtherText: "extra-note"},
				{QuestionID: "q2", Selected: []string{"1", "2"}},
			}, false, nil
		},
	})
	if err != nil {
		t.Fatalf("agy acp RunStream failed: %v", err)
	}
	if res.ConversationID != "acp-sess-1" {
		t.Fatalf("ConversationID = %q, want acp-sess-1", res.ConversationID)
	}
	if len(gotApproval.Options) != 4 || gotApproval.Options[2].Decision != protocol.AgentApprovalAllowAlways {
		t.Fatalf("unexpected approval options: %+v", gotApproval.Options)
	}
	if len(gotQuestion.Questions) != 2 || !gotQuestion.Questions[0].AllowOther || !gotQuestion.Questions[1].MultiSelect {
		t.Fatalf("unexpected elicitation questions: %+v", gotQuestion.Questions)
	}
	if !gotQuestion.Questions[0].Options[0].Recommended || gotQuestion.Questions[0].Options[0].Label != "Staging" {
		t.Fatalf("expected recommended stripped from choice, got %+v", gotQuestion.Questions[0].Options[0])
	}
	var gotText, gotThinking string
	for _, ev := range events {
		switch ev.Kind {
		case protocol.AgentEventTextDelta:
			gotText += ev.Text
		case protocol.AgentEventThinkingDelta:
			gotThinking += ev.Text
		}
	}
	if !strings.Contains(gotThinking, "Planning check") || !strings.Contains(gotText, "ACP_DONE:opt_always:1:extra-note:1,2") {
		t.Fatalf("unexpected stream output thinking=%q text=%q", gotThinking, gotText)
	}
}

func TestInteractiveAgyACPFallsBackOnResumeNotFound(t *testing.T) {
	wrapper := writeFakeCLIWrapper(t, "agy", "agy-acp-fallback")
	cwd := t.TempDir()
	runner := NewRunner()

	var text strings.Builder
	res, err := runner.RunStream(context.Background(), StreamRunRequest{
		Agent: DetectedAgent{
			ID:             KindAgy,
			Kind:           KindAgy,
			Name:           "Antigravity",
			BinaryPath:     wrapper,
			Available:      true,
			Enabled:        true,
			SupportsStream: true,
			Capabilities:   CLICapabilities{Probed: true, AgyACP: true},
		},
		Cwd:            cwd,
		AllowedRoots:   []string{cwd},
		Prompt:         "Continue desktop conversation",
		ConversationID: "desktop-only-conv-1",
		OnEvent: func(ev protocol.AgentStreamEvent) {
			if ev.Kind == protocol.AgentEventTextDelta {
				text.WriteString(ev.Text)
			}
		},
		OnApproval: func(_ context.Context, _ protocol.AgentApprovalRequest) (string, string, error) {
			return protocol.AgentApprovalAllowOnce, "", nil
		},
	})
	if err != nil {
		t.Fatalf("expected automatic fallback to one-shot agy, got err=%v", err)
	}
	if !strings.Contains(text.String(), "FALLBACK_ONESHOT_OK") || res.ConversationID != "desktop-only-conv-1" {
		t.Fatalf("unexpected fallback result text=%q conv=%q", text.String(), res.ConversationID)
	}
}

func TestInteractiveClaudeStreamPermissionAndAskUserQuestion(t *testing.T) {
	wrapper := writeFakeCLIWrapper(t, "claude", "claude-interactive")
	cwd := t.TempDir()
	runner := NewRunner()

	var gotApproval protocol.AgentApprovalRequest
	var gotQuestion protocol.AgentQuestionRequest
	var text strings.Builder

	res, err := runner.RunStream(context.Background(), StreamRunRequest{
		Agent: DetectedAgent{
			ID:             KindClaude,
			Kind:           KindClaude,
			Name:           "Claude Code",
			BinaryPath:     wrapper,
			Available:      true,
			Enabled:        true,
			SupportsStream: true,
			Capabilities:   CLICapabilities{Probed: true, ClaudeInteractiveStream: true},
		},
		Cwd:          cwd,
		AllowedRoots: []string{cwd},
		Prompt: "Run tests and confirm choice",
		OnEvent: func(ev protocol.AgentStreamEvent) {
			if ev.Kind == protocol.AgentEventTextDelta {
				text.WriteString(ev.Text)
			}
		},
		OnApproval: func(_ context.Context, req protocol.AgentApprovalRequest) (string, string, error) {
			gotApproval = req
			return protocol.AgentApprovalAllowAlways, "allow_always", nil
		},
		OnQuestion: func(_ context.Context, req protocol.AgentQuestionRequest) ([]protocol.AgentQuestionAnswerItem, bool, error) {
			gotQuestion = req
			return []protocol.AgentQuestionAnswerItem{
				{QuestionID: req.Questions[0].ID, Selected: []string{req.Questions[0].Options[0].ID}},
			}, false, nil
		},
	})
	if err != nil {
		t.Fatalf("claude interactive RunStream failed: %v", err)
	}
	if len(gotApproval.Options) < 4 || gotApproval.ToolName != "Bash" {
		t.Fatalf("unexpected claude approval: %+v", gotApproval)
	}
	if len(gotQuestion.Questions) != 1 || gotQuestion.Questions[0].Header != "Auth" {
		t.Fatalf("unexpected claude AskUserQuestion: %+v", gotQuestion)
	}
	if !strings.Contains(text.String(), "CLAUDE_INTERACTIVE_OK:allow_always:OAuth") || res.ConversationID != "claude-sess-1" {
		t.Fatalf("unexpected claude output text=%q conv=%q", text.String(), res.ConversationID)
	}
}

func TestInteractiveCodexAppServerApprovalAndUserInput(t *testing.T) {
	wrapper := writeFakeCLIWrapper(t, "codex", "codex-app-server")
	cwd := t.TempDir()
	runner := NewRunner()

	var gotApproval protocol.AgentApprovalRequest
	var gotQuestion protocol.AgentQuestionRequest
	var text strings.Builder

	res, err := runner.RunStream(context.Background(), StreamRunRequest{
		Agent: DetectedAgent{
			ID:             KindCodex,
			Kind:           KindCodex,
			Name:           "Codex",
			BinaryPath:     wrapper,
			Available:      true,
			Enabled:        true,
			SupportsStream: true,
			Capabilities:   CLICapabilities{Probed: true, CodexAppServer: true},
		},
		Cwd:          cwd,
		AllowedRoots: []string{cwd},
		Prompt: "Run git status and confirm",
		OnEvent: func(ev protocol.AgentStreamEvent) {
			if ev.Kind == protocol.AgentEventTextDelta {
				text.WriteString(ev.Text)
			}
		},
		OnApproval: func(_ context.Context, req protocol.AgentApprovalRequest) (string, string, error) {
			gotApproval = req
			return protocol.AgentApprovalAllowAlways, "accept_amendment", nil
		},
		OnQuestion: func(_ context.Context, req protocol.AgentQuestionRequest) ([]protocol.AgentQuestionAnswerItem, bool, error) {
			gotQuestion = req
			return []protocol.AgentQuestionAnswerItem{
				{QuestionID: "env", Selected: []string{"Staging"}},
			}, false, nil
		},
	})
	if err != nil {
		t.Fatalf("codex app-server RunStream failed: %v", err)
	}
	if len(gotApproval.Options) < 4 {
		t.Fatalf("expected >=4 codex approval options, got %+v", gotApproval.Options)
	}
	if len(gotQuestion.Questions) != 1 || gotQuestion.Questions[0].ID != "env" {
		t.Fatalf("unexpected codex question: %+v", gotQuestion)
	}
	if !strings.Contains(text.String(), "CODEX_APP_SERVER_OK:amendment:Staging") || res.ConversationID != "thread-codex-1" {
		t.Fatalf("unexpected codex output text=%q conv=%q", text.String(), res.ConversationID)
	}
}

func TestInteractiveCodexAppServerUnifiedModePolicies(t *testing.T) {
	cases := []struct {
		mode        string
		wantSandbox string
		wantPolicy  string
	}{
		{mode: ModeAsk, wantSandbox: "workspace-write", wantPolicy: "on-request"},
		{mode: "workspace-write", wantSandbox: "workspace-write", wantPolicy: "on-request"},
		{mode: ModeApproveForMe, wantSandbox: "workspace-write", wantPolicy: "on-request"},
		{mode: "full-auto", wantSandbox: "workspace-write", wantPolicy: "on-request"},
		{mode: ModeFullAccess, wantSandbox: "danger-full-access", wantPolicy: "never"},
		{mode: "read-only", wantSandbox: "read-only", wantPolicy: "on-request"},
	}
	for _, tc := range cases {
		t.Run(tc.mode, func(t *testing.T) {
			sandbox, policy := mapCodexAppServerMode(tc.mode)
			if sandbox != tc.wantSandbox || policy != tc.wantPolicy {
				t.Fatalf("mapCodexAppServerMode(%q) = (%q, %q), want (%q, %q)", tc.mode, sandbox, policy, tc.wantSandbox, tc.wantPolicy)
			}

			wrapper := writeFakeCLIWrapper(t, "codex", "codex-app-server-auto")
			cwd := t.TempDir()
			runner := NewRunner()
			var text strings.Builder
			var approvalCalled bool
			_, err := runner.RunStream(context.Background(), StreamRunRequest{
				Agent: DetectedAgent{
					ID:             KindCodex,
					Kind:           KindCodex,
					Name:           "Codex",
					BinaryPath:     wrapper,
					Available:      true,
					Enabled:        true,
					SupportsStream: true,
					Capabilities:   CLICapabilities{Probed: true, CodexAppServer: true},
				},
				Cwd:          cwd,
				AllowedRoots: []string{cwd},
				Mode:         tc.mode,
				Prompt:       "Run check",
				OnEvent: func(ev protocol.AgentStreamEvent) {
					if ev.Kind == protocol.AgentEventTextDelta {
						text.WriteString(ev.Text)
					}
				},
				OnApproval: func(_ context.Context, _ protocol.AgentApprovalRequest) (string, string, error) {
					approvalCalled = true
					return protocol.AgentApprovalDeny, "", nil
				},
			})
			if err != nil {
				t.Fatalf("codex app-server %s RunStream failed: %v", tc.mode, err)
			}
			if approvalCalled {
				t.Fatalf("expected no manual approval request when fake server doesn't request one for mode=%q", tc.mode)
			}
			wantMarker := fmt.Sprintf("CODEX_AUTO_OK:%s:%s:%s", tc.wantPolicy, tc.wantPolicy, tc.wantSandbox)
			if !strings.Contains(text.String(), wantMarker) {
				t.Fatalf("expected %q, got %q", wantMarker, text.String())
			}
		})
	}
}

// TestInteractiveFakeCLIHelper acts as the fake agy/claude/codex subprocess when
// DESKPEER_FAKE_CLI_MODE is set.
func TestInteractiveFakeCLIHelper(t *testing.T) {
	mode := os.Getenv("DESKPEER_FAKE_CLI_MODE")
	if mode == "" {
		return
	}
	// Strip test flags up to "--" so CLI args mirror what Runner passed.
	var cliArgs []string
	for i, arg := range os.Args {
		if arg == "--" {
			cliArgs = os.Args[i+1:]
			break
		}
	}
	switch mode {
	case "agy-acp-full":
		runFakeAgyACP(false)
	case "agy-acp-fallback":
		if len(cliArgs) > 0 && cliArgs[0] == "acp" {
			runFakeAgyACP(true)
		} else {
			// Classic one-shot agy --prompt --output-format stream-json fallback
			fmt.Println(`{"type":"init","session_id":"desktop-only-conv-1","model":"gemini"}`)
			fmt.Println(`{"type":"message","role":"assistant","content":"FALLBACK_ONESHOT_OK","delta":true}`)
			fmt.Println(`{"type":"result","status":"success"}`)
		}
	case "claude-interactive":
		runFakeClaudeInteractive()
	case "codex-app-server":
		runFakeCodexAppServer()
	case "codex-app-server-auto":
		runFakeCodexAppServerAuto()
	}
	os.Exit(0)
}

func runFakeAgyACP(failResume bool) {
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	writeJSON := func(v any) {
		b, _ := json.Marshal(v)
		fmt.Println(string(b))
	}
	readObj := func() map[string]any {
		if !sc.Scan() {
			os.Exit(2)
		}
		var m map[string]any
		_ = json.Unmarshal(sc.Bytes(), &m)
		return m
	}

	// 1. initialize
	initReq := readObj()
	caps, _ := initReq["params"].(map[string]any)["clientCapabilities"].(map[string]any)
	if _, ok := caps["elicitation"]; !ok {
		os.Exit(11)
	}
	writeJSON(map[string]any{"jsonrpc": "2.0", "id": initReq["id"], "result": map[string]any{"protocolVersion": 1}})

	// 2. session/new or session/resume
	sessReq := readObj()
	if failResume && sessReq["method"] == "session/resume" {
		writeJSON(map[string]any{
			"jsonrpc": "2.0",
			"id":      sessReq["id"],
			"error":   map[string]any{"code": -32002, "message": "Resource not found"},
		})
		return
	}
	writeJSON(map[string]any{"jsonrpc": "2.0", "id": sessReq["id"], "result": map[string]any{"sessionId": "acp-sess-1"}})

	// 3. Optional config calls until session/prompt
	var promptID any
	for {
		msg := readObj()
		method, _ := msg["method"].(string)
		if method == "session/prompt" {
			promptID = msg["id"]
			break
		}
		writeJSON(map[string]any{"jsonrpc": "2.0", "id": msg["id"], "result": map[string]any{}})
	}

	// Emit thought chunk
	writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"method":  "session/update",
		"params": map[string]any{
			"sessionId": "acp-sess-1",
			"update": map[string]any{
				"sessionUpdate": "agent_thought_chunk",
				"content":       map[string]any{"type": "text", "text": "Planning check"},
			},
		},
	})

	// Request permission (4 CLI options)
	writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"id":      901,
		"method":  "session/request_permission",
		"params": map[string]any{
			"sessionId": "acp-sess-1",
			"toolCall": map[string]any{
				"toolCallId": "tc-1",
				"title":      "Run command",
				"kind":       "execute",
				"rawInput":   map[string]any{"command": "sc.exe query DeskPeerService"},
			},
			"options": []map[string]any{
				{"optionId": "opt_once", "name": "Yes, run command", "kind": "allow_once"},
				{"optionId": "opt_sess", "name": "Yes, and always allow in this conversation", "kind": "allow_session"},
				{"optionId": "opt_always", "name": "Yes, and always allow (Persist to settings.json)", "kind": "allow_always"},
				{"optionId": "opt_deny", "name": "No, cancel", "kind": "reject_once"},
			},
		},
	})
	permResp := readObj()
	chosenOpt := ""
	if res, ok := permResp["result"].(map[string]any); ok {
		if outcome, ok := res["outcome"].(map[string]any); ok {
			chosenOpt, _ = outcome["optionId"].(string)
		}
	}

	// Request elicitation/create (single + other + multi)
	writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"id":      902,
		"method":  "elicitation/create",
		"params": map[string]any{
			"sessionId": "acp-sess-1",
			"mode":      "form",
			"message":   "Confirm options",
			"requestedSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"q1": map[string]any{
						"type":  "string",
						"title": "Target environment?",
						"oneOf": []map[string]any{
							{"const": "1", "title": "Staging (Recommended)"},
							{"const": "2", "title": "Production"},
						},
					},
					"q1_other": map[string]any{"type": "string", "title": "Other"},
					"q2": map[string]any{
						"type":  "array",
						"title": "Select checks",
						"items": map[string]any{
							"anyOf": []map[string]any{
								{"const": "1", "title": "Lint"},
								{"const": "2", "title": "Tests"},
							},
						},
					},
				},
			},
		},
	})
	elicResp := readObj()
	q1Val, q1Other, q2Joined := "", "", ""
	if res, ok := elicResp["result"].(map[string]any); ok {
		if content, ok := res["content"].(map[string]any); ok {
			q1Val, _ = content["q1"].(string)
			q1Other, _ = content["q1_other"].(string)
			if arr, ok := content["q2"].([]any); ok {
				var ss []string
				for _, x := range arr {
					if s, ok := x.(string); ok {
						ss = append(ss, s)
					}
				}
				q2Joined = strings.Join(ss, ",")
			}
		}
	}

	// Emit final message chunk and complete prompt
	writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"method":  "session/update",
		"params": map[string]any{
			"sessionId": "acp-sess-1",
			"update": map[string]any{
				"sessionUpdate": "agent_message_chunk",
				"content":       map[string]any{"type": "text", "text": fmt.Sprintf("ACP_DONE:%s:%s:%s:%s", chosenOpt, q1Val, q1Other, q2Joined)},
			},
		},
	})
	writeJSON(map[string]any{"jsonrpc": "2.0", "id": promptID, "result": map[string]any{"stopReason": "end_turn"}})
}

func runFakeClaudeInteractive() {
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	writeJSON := func(v any) {
		b, _ := json.Marshal(v)
		fmt.Println(string(b))
	}
	readObj := func() map[string]any {
		if !sc.Scan() {
			os.Exit(2)
		}
		var m map[string]any
		_ = json.Unmarshal(sc.Bytes(), &m)
		return m
	}

	// 1. control_request initialize
	initMsg := readObj()
	if initMsg["type"] != "control_request" {
		os.Exit(21)
	}
	writeJSON(map[string]any{
		"type": "control_response",
		"response": map[string]any{
			"subtype":    "success",
			"request_id": initMsg["request_id"],
			"response":   map[string]any{},
		},
	})

	// 2. user prompt
	userMsg := readObj()
	if userMsg["type"] != "user" {
		os.Exit(22)
	}
	writeJSON(map[string]any{"type": "system", "subtype": "init", "session_id": "claude-sess-1", "model": "claude-sonnet"})

	// 3. can_use_tool for Bash
	writeJSON(map[string]any{
		"type":       "control_request",
		"request_id": "cr-bash-1",
		"request": map[string]any{
			"subtype":   "can_use_tool",
			"tool_name": "Bash",
			"input":     map[string]any{"command": "go test ./..."},
			"permission_suggestions": []map[string]any{
				{"type": "addRules", "behavior": "allow", "destination": "localSettings", "rules": []map[string]any{{"toolName": "Bash", "ruleContent": "go test:*"}}},
			},
		},
	})
	bashResp := readObj()
	permMode := "unknown"
	if outer, ok := bashResp["response"].(map[string]any); ok {
		if inner, ok := outer["response"].(map[string]any); ok {
			if inner["behavior"] == "allow" {
				if ups, ok := inner["updatedPermissions"].([]any); ok && len(ups) > 0 {
					permMode = "allow_always"
				} else {
					permMode = "allow_once"
				}
			}
		}
	}

	// 4. can_use_tool for AskUserQuestion
	writeJSON(map[string]any{
		"type":       "control_request",
		"request_id": "cr-ask-1",
		"request": map[string]any{
			"subtype":   "can_use_tool",
			"tool_name": "AskUserQuestion",
			"input": map[string]any{
				"questions": []map[string]any{
					{
						"header":      "Auth",
						"question":    "Which auth flow?",
						"multiSelect": false,
						"options": []map[string]any{
							{"label": "OAuth", "description": "Standard OAuth2"},
							{"label": "API Key", "description": "Static key"},
						},
					},
				},
			},
		},
	})
	askResp := readObj()
	chosenAuth := ""
	if outer, ok := askResp["response"].(map[string]any); ok {
		if inner, ok := outer["response"].(map[string]any); ok {
			if upd, ok := inner["updatedInput"].(map[string]any); ok {
				if ansMap, ok := upd["answers"].(map[string]any); ok {
					chosenAuth, _ = ansMap["Which auth flow?"].(string)
				}
			}
		}
	}

	writeJSON(map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"content": []map[string]any{
				{"type": "text", "text": fmt.Sprintf("CLAUDE_INTERACTIVE_OK:%s:%s", permMode, chosenAuth)},
			},
		},
	})
	writeJSON(map[string]any{"type": "result", "subtype": "success", "session_id": "claude-sess-1"})
}

func runFakeCodexAppServer() {
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	writeJSON := func(v any) {
		b, _ := json.Marshal(v)
		fmt.Println(string(b))
	}
	readObj := func() map[string]any {
		if !sc.Scan() {
			os.Exit(2)
		}
		var m map[string]any
		_ = json.Unmarshal(sc.Bytes(), &m)
		return m
	}

	// 1. initialize
	initReq := readObj()
	writeJSON(map[string]any{"id": initReq["id"], "result": map[string]any{"userAgent": "codex-test"}})
	// 2. initialized notification
	_ = readObj()
	// 3. thread/start
	thReq := readObj()
	writeJSON(map[string]any{"id": thReq["id"], "result": map[string]any{"thread": map[string]any{"id": "thread-codex-1"}, "model": "gpt-5-codex"}})
	// 4. turn/start
	turnReq := readObj()
	writeJSON(map[string]any{"id": turnReq["id"], "result": map[string]any{"turn": map[string]any{"id": "turn-1", "status": "inProgress"}}})

	// 5. commandExecution approval
	writeJSON(map[string]any{
		"id":     501,
		"method": "item/commandExecution/requestApproval",
		"params": map[string]any{
			"threadId":                   "thread-codex-1",
			"turnId":                     "turn-1",
			"itemId":                     "cmd-1",
			"command":                    "git status",
			"reason":                     "Inspect repository status",
			"proposedExecpolicyAmendment": []string{"git", "status"},
			"availableDecisions": []any{
				"accept",
				"acceptForSession",
				map[string]any{"acceptWithExecpolicyAmendment": map[string]any{"execpolicy_amendment": []string{"git", "status"}}},
				"decline",
			},
		},
	})
	apResp := readObj()
	apMode := "other"
	if res, ok := apResp["result"].(map[string]any); ok {
		if decMap, ok := res["decision"].(map[string]any); ok {
			if _, ok := decMap["acceptWithExecpolicyAmendment"]; ok {
				apMode = "amendment"
			}
		}
	}

	// 6. requestUserInput
	writeJSON(map[string]any{
		"id":     502,
		"method": "item/tool/requestUserInput",
		"params": map[string]any{
			"threadId": "thread-codex-1",
			"turnId":   "turn-1",
			"itemId":   "ask-1",
			"questions": []map[string]any{
				{
					"id":       "env",
					"header":   "Env",
					"question": "Which target?",
					"isOther":  true,
					"options": []map[string]any{
						{"label": "Staging", "description": "Test env"},
						{"label": "Prod", "description": "Production"},
					},
				},
			},
		},
	})
	qResp := readObj()
	envAns := ""
	if res, ok := qResp["result"].(map[string]any); ok {
		if ans, ok := res["answers"].(map[string]any); ok {
			if envObj, ok := ans["env"].(map[string]any); ok {
				if arr, ok := envObj["answers"].([]any); ok && len(arr) > 0 {
					envAns, _ = arr[0].(string)
				}
			}
		}
	}

	writeJSON(map[string]any{
		"method": "item/agentMessage/delta",
		"params": map[string]any{
			"threadId": "thread-codex-1",
			"turnId":   "turn-1",
			"itemId":   "msg-1",
			"delta":    fmt.Sprintf("CODEX_APP_SERVER_OK:%s:%s", apMode, envAns),
		},
	})
	writeJSON(map[string]any{
		"method": "turn/completed",
		"params": map[string]any{
			"threadId": "thread-codex-1",
			"turn":     map[string]any{"id": "turn-1", "status": "completed"},
		},
	})
}

func runFakeCodexAppServerAuto() {
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	writeJSON := func(v any) {
		b, _ := json.Marshal(v)
		fmt.Println(string(b))
	}
	readObj := func() map[string]any {
		if !sc.Scan() {
			os.Exit(2)
		}
		var m map[string]any
		_ = json.Unmarshal(sc.Bytes(), &m)
		return m
	}

	initReq := readObj()
	writeJSON(map[string]any{"id": initReq["id"], "result": map[string]any{"userAgent": "codex-test"}})
	_ = readObj() // initialized
	thReq := readObj()
	thParams, _ := thReq["params"].(map[string]any)
	thPolicy, _ := thParams["approvalPolicy"].(string)
	thSandbox, _ := thParams["sandbox"].(string)
	writeJSON(map[string]any{"id": thReq["id"], "result": map[string]any{"thread": map[string]any{"id": "thread-codex-auto"}}})

	turnReq := readObj()
	turnParams, _ := turnReq["params"].(map[string]any)
	turnPolicy, _ := turnParams["approvalPolicy"].(string)
	writeJSON(map[string]any{"id": turnReq["id"], "result": map[string]any{"turn": map[string]any{"id": "turn-auto", "status": "inProgress"}}})

	writeJSON(map[string]any{
		"method": "item/agentMessage/delta",
		"params": map[string]any{
			"threadId": "thread-codex-auto",
			"turnId":   "turn-auto",
			"itemId":   "msg-auto",
			"delta":    fmt.Sprintf("CODEX_AUTO_OK:%s:%s:%s", thPolicy, turnPolicy, thSandbox),
		},
	})
	writeJSON(map[string]any{
		"method": "turn/completed",
		"params": map[string]any{
			"threadId": "thread-codex-auto",
			"turn":     map[string]any{"id": "turn-auto", "status": "completed"},
		},
	})
}
