package mcpsrv

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestAgentBridgeMCPPermissionModeNormalizationAndPermsCheck(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"ask", agentcli.ModeAsk},
		{"approve-for-me", agentcli.ModeApproveForMe},
		{"auto_edit", agentcli.ModeApproveForMe},
		{"full-auto", agentcli.ModeApproveForMe},
		{"full-access", agentcli.ModeFullAccess},
		{"yolo", agentcli.ModeFullAccess},
		{"danger-full-access", agentcli.ModeFullAccess},
		{"plan", "plan"},
		{"read-only", "read-only"},
	}
	for _, tc := range cases {
		if got := normalizeMCPAgentPermissionMode(tc.in); got != tc.want {
			t.Fatalf("normalizeMCPAgentPermissionMode(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// Verify UTF-8 rune-safe truncateText never splits multi-byte CJK / emoji bytes.
	cjk := "远程智能体输出测试🚀🔥"
	for cut := 1; cut <= len(cjk)+2; cut++ {
		out := truncateText(cjk, cut)
		if !utf8.ValidString(out) {
			t.Fatalf("truncateText produced invalid UTF-8 at maxLen=%d: %x", cut, []byte(out))
		}
	}

	// Verify isCompatibleFor(protocol.SessionKindAgent) enforces perms.AgentCLI when permissions were received.
	sess := newTestSession(t, "sess-perm-1", client.Device{ID: "dev-p1", Name: "Box"}, SessionKindOmni, false)
	sess.agentSendFn = func(string) error { return nil }
	perms := protocol.DefaultAttendedPermissions()
	perms.AgentCLI = false
	sess.mu.Lock()
	sess.permissionsReceived = true
	sess.permissions = perms
	sess.mu.Unlock()
	if sess.isCompatibleFor(protocol.SessionKindAgent, false) {
		t.Fatal("expected session with permissions.AgentCLI=false to be incompatible for SessionKindAgent")
	}
	sess.mu.Lock()
	sess.permissions.AgentCLI = true
	sess.mu.Unlock()
	if !sess.isCompatibleFor(protocol.SessionKindAgent, false) {
		t.Fatal("expected session with permissions.AgentCLI=true to be compatible for SessionKindAgent")
	}
}

func TestAgentBridgeMCPInteractiveApprovalQuestionTurnDoneAndCatalogRefresh(t *testing.T) {
	be := newTestLiveBackend(t, false)
	sess := newTestSession(t, "sess-ag-b1", client.Device{ID: "dev-ag-1", Name: "AgentHost"}, protocol.SessionKindAgent, false)
	be.mu.Lock()
	be.sessions[sess.id] = sess
	be.mu.Unlock()

	ctx := context.Background()

	// 1. AgentList refreshes on explicit calls (even when s.agentCatalog was pre-populated) AND wakes immediately on AgentMsgError!
	sess.agentCatalog = &protocol.AgentCatalog{
		Agents: []protocol.AgentDescriptor{{ID: "stale-agent", Name: "Stale"}},
	}
	var catCalls atomic.Int32
	sess.agentSendFn = func(raw string) error {
		var am protocol.AgentMessage
		if err := json.Unmarshal([]byte(raw), &am); err != nil {
			return err
		}
		if am.Type == protocol.AgentMsgCatalog {
			n := catCalls.Add(1)
			go func() {
				if n == 1 {
					if !am.Refresh {
						t.Errorf("expected explicit AgentList to request Refresh=true")
					}
					wire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
						Type:      protocol.AgentMsgCatalog,
						RequestID: am.RequestID,
						Catalog: &protocol.AgentCatalog{
							Agents: []protocol.AgentDescriptor{{ID: "codex", Name: "Codex", Available: true}},
						},
					})
					sess.handleAgentMessage(wire)
					return
				}
				wire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
					Type:      protocol.AgentMsgError,
					RequestID: am.RequestID,
					ErrorCode: "disabled",
					Error:     "Remote Agent CLI mode is disabled on this device.",
				})
				sess.handleAgentMessage(wire)
			}()
		}
		return nil
	}

	listRes, err := be.AgentList(ctx, sess.id)
	if err != nil {
		t.Fatalf("AgentList refresh failed: %v", err)
	}
	cat, _ := listRes["catalog"].(protocol.AgentCatalog)
	if len(cat.Agents) != 1 || cat.Agents[0].ID != "codex" {
		t.Fatalf("AgentList returned stale catalog instead of refreshing: %+v", cat)
	}

	startErr := time.Now()
	if _, err := be.AgentList(ctx, sess.id); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("expected immediate catalog error wake, got %v", err)
	}
	if time.Since(startErr) > 2*time.Second {
		t.Fatalf("AgentList error took too long (%v); waiter was not woken by AgentMsgError", time.Since(startErr))
	}

	// 2. Under permission_mode="ask", AgentEventApprovalRequest denies + cancels immediately (<1s) with actionable error!
	var mu sync.Mutex
	var sentTypes []string
	var lastSentMode string
	var lastApprovalDecision string
	sess.agentSendFn = func(raw string) error {
		var am protocol.AgentMessage
		if err := json.Unmarshal([]byte(raw), &am); err != nil {
			return err
		}
		mu.Lock()
		sentTypes = append(sentTypes, am.Type)
		if am.Type == protocol.AgentMsgRun {
			lastSentMode = am.Mode
		}
		if am.Type == protocol.AgentMsgApprovalDecision {
			lastApprovalDecision = am.Decision
		}
		mu.Unlock()

		if am.Type == protocol.AgentMsgRun {
			go func() {
				aprWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
					Type:  protocol.AgentMsgEvent,
					RunID: am.RunID,
					Event: &protocol.AgentStreamEvent{
						Kind: protocol.AgentEventApprovalRequest,
						Approval: &protocol.AgentApprovalRequest{
							ID:     "apr-1",
							Action: "cli_permission",
							Title:  "Run npm test",
							Risk:   protocol.AgentRiskMedium,
						},
					},
				})
				sess.handleAgentMessage(aprWire)
			}()
		}
		return nil
	}

	t0 := time.Now()
	_, err = be.AgentRun(ctx, AgentRunRequest{
		SessionID:      sess.id,
		AgentID:        "codex",
		Prompt:         "run npm test",
		PermissionMode: "ask",
		TimeoutSec:     30,
	})
	if err == nil || !strings.Contains(err.Error(), "approve-for-me") {
		t.Fatalf("expected fast actionable approval error under mode=ask, got %v", err)
	}
	if time.Since(t0) > 2*time.Second {
		t.Fatalf("approval fail-fast hung for %v", time.Since(t0))
	}

	// 3. Legacy permission_mode="auto_edit" normalizes to "approve-for-me", auto-approves medium-risk cli_permission,
	// captures AgentEventStatus(ev.Status) and AgentEventToolUpdate, and succeeds!
	sess.agentSendFn = func(raw string) error {
		var am protocol.AgentMessage
		if err := json.Unmarshal([]byte(raw), &am); err != nil {
			return err
		}
		switch am.Type {
		case protocol.AgentMsgRun:
			mu.Lock()
			lastSentMode = am.Mode
			mu.Unlock()
			go func() {
				for _, ev := range []protocol.AgentStreamEvent{
					{Kind: protocol.AgentEventStatus, Status: "Preparing workspace"},
					{Kind: protocol.AgentEventToolStart, ToolID: "t-1", ToolName: "Bash", Status: "running", ToolSummary: "npm test"},
					{Kind: protocol.AgentEventToolUpdate, ToolID: "t-1", ToolName: "Bash", Status: "running", ToolOutput: "PASS suite 1"},
					{
						Kind: protocol.AgentEventApprovalRequest,
						Approval: &protocol.AgentApprovalRequest{
							ID:     "apr-auto-1",
							Action: "cli_permission",
							Title:  "Run command",
							Risk:   protocol.AgentRiskMedium,
							Options: []protocol.AgentApprovalOption{
								{ID: "opt-once", Decision: protocol.AgentApprovalAllowOnce},
							},
						},
					},
				} {
					evCopy := ev
					w, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
						Type:  protocol.AgentMsgEvent,
						RunID: am.RunID,
						Event: &evCopy,
					})
					sess.handleAgentMessage(w)
				}
			}()
		case protocol.AgentMsgApprovalDecision:
			mu.Lock()
			lastApprovalDecision = am.Decision
			mu.Unlock()
			go func() {
				for _, ev := range []protocol.AgentStreamEvent{
					{Kind: protocol.AgentEventTextDelta, Text: "Tests green"},
					{Kind: protocol.AgentEventTurnDone, ConversationID: "conv-ok", Status: "completed", ExitCode: 0},
				} {
					evCopy := ev
					w, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
						Type:  protocol.AgentMsgEvent,
						RunID: am.RunID,
						Event: &evCopy,
					})
					sess.handleAgentMessage(w)
				}
			}()
		}
		return nil
	}

	runRes, err := be.AgentRun(ctx, AgentRunRequest{
		SessionID:      sess.id,
		AgentID:        "codex",
		Prompt:         "run tests",
		PermissionMode: "auto_edit",
	})
	if err != nil {
		t.Fatalf("AgentRun with auto_edit failed: %v", err)
	}
	mu.Lock()
	gotMode := lastSentMode
	gotDec := lastApprovalDecision
	mu.Unlock()
	if gotMode != agentcli.ModeApproveForMe || gotDec != protocol.AgentApprovalAllowOnce {
		t.Fatalf("expected wire mode='approve-for-me' and decision='allow_once', got mode=%q dec=%q", gotMode, gotDec)
	}
	if runRes["output"] != "Tests green" {
		t.Fatalf("unexpected run output: %+v", runRes)
	}
	tools, _ := runRes["tools"].([]map[string]any)
	if len(tools) != 1 || tools[0]["output"] != "PASS suite 1" {
		t.Fatalf("expected AgentEventToolUpdate to update tool output in place, got %+v", tools)
	}

	// 4. AgentEventQuestionRequest fails fast instead of hanging!
	sess.agentSendFn = func(raw string) error {
		var am protocol.AgentMessage
		_ = json.Unmarshal([]byte(raw), &am)
		if am.Type == protocol.AgentMsgRun {
			go func() {
				w, mErr := protocol.MarshalAgentMessage(protocol.AgentMessage{
					Type:  protocol.AgentMsgEvent,
					RunID: am.RunID,
					Event: &protocol.AgentStreamEvent{
						Kind: protocol.AgentEventQuestionRequest,
						Question: &protocol.AgentQuestionRequest{
							ID:    "q-1",
							Title: "Which target database?",
							Questions: []protocol.AgentQuestionItem{
								{ID: "qi-1", Question: "Which target database?"},
							},
						},
					},
				})
				if mErr != nil {
					t.Errorf("marshal question_request: %v", mErr)
					return
				}
				sess.handleAgentMessage(w)
			}()
		}
		return nil
	}
	if _, err := be.AgentRun(ctx, AgentRunRequest{SessionID: sess.id, AgentID: "claude", Prompt: "migrate db"}); err == nil || !strings.Contains(err.Error(), "Which target database?") {
		t.Fatalf("expected fast question error, got %v", err)
	}

	// 5. AgentEventTurnDone with non-zero ExitCode, Status=="cancelled", or Error != "" MUST fail instead of returning ok:true!
	for _, failEv := range []protocol.AgentStreamEvent{
		{Kind: protocol.AgentEventTurnDone, ExitCode: 2},
		{Kind: protocol.AgentEventTurnDone, Status: "cancelled"},
		{Kind: protocol.AgentEventTurnDone, Error: "API rate limit exceeded"},
	} {
		evCopy := failEv
		sess.agentSendFn = func(raw string) error {
			var am protocol.AgentMessage
			_ = json.Unmarshal([]byte(raw), &am)
			if am.Type == protocol.AgentMsgRun {
				go func() {
					w, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
						Type:  protocol.AgentMsgEvent,
						RunID: am.RunID,
						Event: &evCopy,
					})
					sess.handleAgentMessage(w)
				}()
			}
			return nil
		}
		if res, fErr := be.AgentRun(ctx, AgentRunRequest{SessionID: sess.id, AgentID: "codex", Prompt: "fail test"}); fErr == nil {
			t.Fatalf("expected failure for turn_done %+v, but got ok response %+v", evCopy, res)
		}
	}
}

func TestAgentBridgeMCPReconnectTaskSubscribeReattachAndCancel(t *testing.T) {
	be := newTestLiveBackend(t, false)
	sess := newTestSession(t, "sess-ag-reattach", client.Device{ID: "dev-ag-2", Name: "AgentHost2"}, protocol.SessionKindAgent, false)
	be.mu.Lock()
	be.sessions[sess.id] = sess
	be.mu.Unlock()

	var cancelledTaskID atomic.Value
	sess.agentSendFn = func(raw string) error {
		var am protocol.AgentMessage
		if err := json.Unmarshal([]byte(raw), &am); err != nil {
			return err
		}
		switch am.Type {
		case protocol.AgentMsgRun:
			// Simulate host rejecting new run because detached owner task "task-bg-99" is still active on "conv-bg-99".
			go func() {
				errWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
					Type:      protocol.AgentMsgError,
					RequestID: am.RequestID,
					RunID:     am.RunID,
					ErrorCode: "run_already_active",
					Error:     "this conversation already has an active run in progress on the host",
				})
				sess.handleAgentMessage(errWire)
			}()
		case protocol.AgentMsgTaskList:
			go func() {
				tlWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
					Type:      protocol.AgentMsgTaskListResult,
					RequestID: am.RequestID,
					OK:        true,
					Tasks: []protocol.AgentTaskSummary{{
						TaskID:         "task-bg-99",
						RunID:          "run-bg-99",
						AgentID:        "codex",
						ConversationID: "conv-bg-99",
						Status:         protocol.AgentTaskStatusRunning,
						LastSeq:        1,
					}},
				})
				sess.handleAgentMessage(tlWire)
			}()
		case protocol.AgentMsgTaskSubscribe:
			go func() {
				subWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
					Type:      protocol.AgentMsgTaskSubscribed,
					RequestID: am.RequestID,
					TaskID:    "task-bg-99",
					LastSeq:   1,
					Task: &protocol.AgentTaskSummary{
						TaskID:         "task-bg-99",
						RunID:          "run-bg-99",
						AgentID:        "codex",
						ConversationID: "conv-bg-99",
						Status:         protocol.AgentTaskStatusRunning,
						LastSeq:        1,
					},
				})
				sess.handleAgentMessage(subWire)

				replayWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
					Type:   protocol.AgentMsgEvent,
					TaskID: "task-bg-99",
					RunID:  "run-bg-99",
					Seq:    1,
					Replay: true,
					Event:  &protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: "Part 1 + "},
				})
				sess.handleAgentMessage(replayWire)

				liveWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
					Type:   protocol.AgentMsgEvent,
					TaskID: "task-bg-99",
					RunID:  "run-bg-99",
					Seq:    2,
					Event:  &protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: "Part 2"},
				})
				sess.handleAgentMessage(liveWire)

				doneWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
					Type:   protocol.AgentMsgEvent,
					TaskID: "task-bg-99",
					RunID:  "run-bg-99",
					Seq:    3,
					Event: &protocol.AgentStreamEvent{
						Kind:           protocol.AgentEventTurnDone,
						ConversationID: "conv-bg-99",
						Status:         "completed",
						ExitCode:       0,
					},
				})
				sess.handleAgentMessage(doneWire)
			}()
		case protocol.AgentMsgTaskCancel:
			cancelledTaskID.Store(am.TaskID)
		}
		return nil
	}

	ctx := context.Background()
	res, err := be.AgentRun(ctx, AgentRunRequest{
		SessionID:       sess.id,
		AgentID:         "codex",
		RemoteSessionID: "conv-bg-99",
		Prompt:          "continue",
	})
	if err != nil {
		t.Fatalf("expected seamless task_subscribe re-attach instead of run_already_active failure, got: %v", err)
	}
	if reattached, _ := res["reattached"].(bool); !reattached || res["task_id"] != "task-bg-99" || res["output"] != "Part 1 + Part 2" {
		t.Fatalf("unexpected re-attach result: %+v", res)
	}

	// Verify cancel: true looks up active remote task by remote_session_id and sends AgentMsgTaskCancel!
	cancelRes, err := be.AgentRun(ctx, AgentRunRequest{
		SessionID:       sess.id,
		AgentID:         "codex",
		RemoteSessionID: "conv-bg-99",
		Cancel:          true,
	})
	if err != nil {
		t.Fatalf("AgentRun(Cancel=true) failed: %v", err)
	}
	if cancelled, _ := cancelRes["cancelled"].(bool); !cancelled || cancelledTaskID.Load() != "task-bg-99" {
		t.Fatalf("expected task-bg-99 to be cancelled, res=%+v cancelledTaskID=%v", cancelRes, cancelledTaskID.Load())
	}
}
