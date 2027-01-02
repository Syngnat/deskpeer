package mcpsrv

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestMCPAgentRunCrewModeBackgroundPollSyncAndCancel(t *testing.T) {
	be := newTestLiveBackend(t, false)
	sess := newTestSession(t, "sess-mcp-crew", client.Device{ID: "dev-crew", Name: "CrewHost"}, protocol.SessionKindAgent, false)
	be.mu.Lock()
	be.sessions[sess.id] = sess
	be.mu.Unlock()

	var mu sync.Mutex
	var lastCrewStart protocol.AgentMessage
	var cancelledCrewID string
	var approvedApprovalID string
	activeSummary := protocol.AgentCrewRunSummary{
		CrewID:            "crew-bg-1",
		CoordinatorID:     "codex",
		CoordinatorTaskID: "coord-crew-bg-1",
		ConversationID:    "conv-crew-bg-1",
		Status:            protocol.AgentCrewStatusWaitingWorkers,
		Tasks: []protocol.AgentCrewTask{
			{TaskID: "t1", Title: "API", Status: protocol.AgentCrewTaskStatusCompleted},
			{TaskID: "t2", Title: "Tests", Status: protocol.AgentCrewTaskStatusDispatched},
		},
		TotalChangedFiles: 3,
		TotalAdditions:    84,
		TotalDeletions:    12,
	}

	sess.agentSendFn = func(raw string) error {
		var am protocol.AgentMessage
		if err := json.Unmarshal([]byte(raw), &am); err != nil {
			return err
		}
		switch am.Type {
		case protocol.AgentMsgCrewStart:
			mu.Lock()
			lastCrewStart = am
			mu.Unlock()

			if strings.Contains(am.Prompt, "BACKGROUND_CREW") {
				snap := activeSummary
				snap.CrewID = am.CrewID
				go func(reqID string, s protocol.AgentCrewRunSummary) {
					w, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
						Type:      protocol.AgentMsgCrewSnapshot,
						RequestID: reqID,
						CrewID:    s.CrewID,
						Crew:      &s,
					})
					sess.handleAgentMessage(w)
				}(am.RequestID, snap)
				return nil
			}

			if strings.Contains(am.Prompt, "NEEDS_YOU_GATE") {
				go func(reqID, cID string) {
					snap := protocol.AgentCrewRunSummary{
						CrewID:        cID,
						CoordinatorID: am.AgentID,
						Status:        protocol.AgentCrewStatusNeedsYou,
						NeedsYouCount: 1,
						Gates: []protocol.AgentCrewGate{{
							GateID:   "gate-db",
							Question: "Drop legacy column?",
							Options:  []string{"Yes", "No"},
							Status:   protocol.AgentCrewGateStatusOpen,
						}},
					}
					w, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
						Type:      protocol.AgentMsgCrewSnapshot,
						RequestID: reqID,
						CrewID:    cID,
						Crew:      &snap,
					})
					sess.handleAgentMessage(w)
				}(am.RequestID, am.CrewID)
				return nil
			}

			// Synchronous Crew run: first emits a low-risk worker PendingApproval (auto-approved under approve-for-me), then settles as ready_to_apply!
			go func(reqID, cID string) {
				snap1 := protocol.AgentCrewRunSummary{
					CrewID:        cID,
					CoordinatorID: am.AgentID,
					Status:        protocol.AgentCrewStatusNeedsYou,
					NeedsYouCount: 1,
					Workers: []protocol.AgentCrewWorker{{
						DispatchID:       "w1",
						BackgroundTaskID: cID + "-w1",
						Label:            "Builder",
						Lifecycle:        protocol.AgentCrewWorkerLifecycleRunning,
						PendingApproval: &protocol.AgentApprovalRequest{
							ID:     "apr-low-1",
							Action: "cli_permission",
							Title:  "Run go test",
							Risk:   protocol.AgentRiskLow,
						},
					}},
				}
				w, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
					Type:      protocol.AgentMsgCrewSnapshot,
					RequestID: reqID,
					CrewID:    cID,
					Crew:      &snap1,
				})
				sess.handleAgentMessage(w)
			}(am.RequestID, am.CrewID)

		case protocol.AgentMsgApprovalDecision:
			mu.Lock()
			approvedApprovalID = am.ApprovalID
			cID := lastCrewStart.CrewID
			mu.Unlock()
			go func(crewID string) {
				doneSnap := protocol.AgentCrewRunSummary{
					CrewID:            crewID,
					CoordinatorID:     "codex",
					ConversationID:    "conv-sync-done",
					Status:            protocol.AgentCrewStatusReadyToApply,
					StatusNote:        "All 2 worker branches merged cleanly.",
					IntegrationPath:   "/repo/.deskpeer-worktrees/crew-integration",
					MergeClean:        true,
					TotalChangedFiles: 4,
					TotalAdditions:    120,
					TotalDeletions:    15,
					Tasks: []protocol.AgentCrewTask{
						{TaskID: "t1", Status: protocol.AgentCrewTaskStatusCompleted},
						{TaskID: "t2", Status: protocol.AgentCrewTaskStatusCompleted},
					},
				}
				w, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
					Type:   protocol.AgentMsgCrewSnapshot,
					CrewID: crewID,
					Crew:   &doneSnap,
				})
				sess.handleAgentMessage(w)
			}(cID)

		case protocol.AgentMsgCrewList:
			mu.Lock()
			snap := activeSummary
			mu.Unlock()
			go func(reqID string, s protocol.AgentCrewRunSummary) {
				w, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
					Type:      protocol.AgentMsgCrewListResult,
					RequestID: reqID,
					OK:        true,
					Crews:     []protocol.AgentCrewRunSummary{s},
				})
				sess.handleAgentMessage(w)
			}(am.RequestID, snap)

		case protocol.AgentMsgCrewAction:
			if am.CrewAction == protocol.AgentCrewActionCancel {
				mu.Lock()
				cancelledCrewID = am.CrewID
				mu.Unlock()
			}
		}
		return nil
	}

	// 1. Background Crew launch with allowed_agents + max_parallel.
	bgResp, err := be.AgentRun(context.Background(), AgentRunRequest{
		SessionID:     sess.id,
		AgentID:       "codex",
		Cwd:           "/workspace/demo",
		Prompt:        "BACKGROUND_CREW refactor service",
		CrewMode:      true,
		AllowedAgents: []string{"codex", "claude", "codex"},
		MaxParallel:   3,
		Background:    true,
	})
	if err != nil {
		t.Fatalf("background crew launch failed: %v", err)
	}
	crewID, _ := bgResp["crew_id"].(string)
	if crewID == "" || bgResp["background"] != true || bgResp["crew_mode"] != true {
		t.Fatalf("unexpected background crew response: %+v", bgResp)
	}
	mu.Lock()
	if len(lastCrewStart.AllowedAgents) != 2 || lastCrewStart.MaxParallel != 3 {
		t.Fatalf("expected deduplicated AllowedAgents=[codex claude] & MaxParallel=3, got %+v", lastCrewStart)
	}
	activeSummary.CrewID = crewID
	mu.Unlock()

	// 2. Poll Crew status using BOTH crew_id and task_id (with prompt omitted).
	for _, pollReq := range []AgentRunRequest{
		{SessionID: sess.id, CrewID: crewID},
		{SessionID: sess.id, TaskID: crewID},
	} {
		pollResp, pErr := be.AgentRun(context.Background(), pollReq)
		if pErr != nil {
			t.Fatalf("poll crew status failed: %v", pErr)
		}
		if pollResp["status"] != protocol.AgentCrewStatusWaitingWorkers || pollResp["completed_tasks"] != 1 || pollResp["total_tasks"] != 2 {
			t.Fatalf("unexpected crew poll response: %+v", pollResp)
		}
	}

	// 3. Cancel Crew via cancel: true + task_id/crew_id.
	cancelResp, err := be.AgentRun(context.Background(), AgentRunRequest{
		SessionID: sess.id,
		TaskID:    crewID,
		Cancel:    true,
	})
	if err != nil || cancelResp["cancelled"] != true {
		t.Fatalf("cancel crew failed: err=%v resp=%+v", err, cancelResp)
	}
	mu.Lock()
	gotCancel := cancelledCrewID
	mu.Unlock()
	if gotCancel != crewID {
		t.Fatalf("expected cancel action for %q, got %q", crewID, gotCancel)
	}

	// 4. Synchronous Crew execution auto-approves low-risk worker approval under approve-for-me and settles on ready_to_apply!
	syncResp, err := be.AgentRun(context.Background(), AgentRunRequest{
		SessionID:      sess.id,
		AgentID:        "codex",
		Prompt:         "SYNC_CREW implement feature",
		PermissionMode: "approve-for-me",
		CrewMode:       true,
		TimeoutSec:     10,
	})
	if err != nil {
		t.Fatalf("sync crew execution failed: %v", err)
	}
	mu.Lock()
	gotApr := approvedApprovalID
	mu.Unlock()
	if gotApr != "apr-low-1" {
		t.Fatalf("expected MCP auto-approval of apr-low-1, got %q", gotApr)
	}
	if syncResp["status"] != protocol.AgentCrewStatusReadyToApply || syncResp["merge_clean"] != true || syncResp["changed_files"] != 4 {
		t.Fatalf("unexpected sync crew completion response: %+v", syncResp)
	}

	// 5. Synchronous headless Crew fails fast with actionable gate message when Coordinator opens a human decision gate.
	_, gateErr := be.AgentRun(context.Background(), AgentRunRequest{
		SessionID:  sess.id,
		AgentID:    "codex",
		Prompt:     "NEEDS_YOU_GATE dangerous migration",
		CrewMode:   true,
		TimeoutSec: 10,
	})
	if gateErr == nil || !strings.Contains(gateErr.Error(), "Drop legacy column?") {
		t.Fatalf("expected fast gate error mentioning question, got %v", gateErr)
	}
}
