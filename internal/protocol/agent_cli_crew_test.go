package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAgentCrewMessageTypesAndEnums(t *testing.T) {
	msgTypes := []string{
		AgentMsgCrewStart,
		AgentMsgCrewAction,
		AgentMsgCrewSend,
		AgentMsgCrewGateResolve,
		AgentMsgCrewSnapshot,
		AgentMsgCrewList,
		AgentMsgCrewListResult,
	}
	for _, mt := range msgTypes {
		if !IsValidAgentMessageType(mt) {
			t.Fatalf("expected message type %q to be valid", mt)
		}
	}

	statuses := []string{
		AgentCrewStatusPlanning,
		AgentCrewStatusWaitingWorkers,
		AgentCrewStatusWakingBrain,
		AgentCrewStatusReviewing,
		AgentCrewStatusNeedsYou,
		AgentCrewStatusReadyToApply,
		AgentCrewStatusApplied,
		AgentCrewStatusFailed,
		AgentCrewStatusCancelled,
	}
	for _, st := range statuses {
		if !IsValidAgentCrewStatus(st) {
			t.Fatalf("expected crew status %q to be valid", st)
		}
	}
	if IsValidAgentCrewStatus("bogus_status") {
		t.Fatal("expected bogus_status to be invalid")
	}

	for _, ts := range []string{
		AgentCrewTaskStatusPending,
		AgentCrewTaskStatusReady,
		AgentCrewTaskStatusDispatched,
		AgentCrewTaskStatusCompleted,
		AgentCrewTaskStatusFailed,
		AgentCrewTaskStatusBlocked,
	} {
		if !IsValidAgentCrewTaskStatus(ts) {
			t.Fatalf("expected task status %q to be valid", ts)
		}
	}
	if IsValidAgentCrewTaskStatus("unknown") {
		t.Fatal("expected unknown task status to be invalid")
	}

	for _, lc := range []string{
		AgentCrewWorkerLifecycleRunning,
		AgentCrewWorkerLifecycleDormant,
		AgentCrewWorkerLifecycleExited,
	} {
		if !IsValidAgentCrewWorkerLifecycle(lc) {
			t.Fatalf("expected worker lifecycle %q to be valid", lc)
		}
	}
	if IsValidAgentCrewWorkerLifecycle("zombie") {
		t.Fatal("expected zombie lifecycle to be invalid")
	}

	for _, act := range []string{
		AgentCrewActionCancel,
		AgentCrewActionStopWorker,
		AgentCrewActionKeepOpen,
		AgentCrewActionRelease,
		AgentCrewActionMergeCheck,
		AgentCrewActionApplyIntegration,
		AgentCrewActionDiscard,
	} {
		if !IsValidAgentCrewAction(act) {
			t.Fatalf("expected crew action %q to be valid", act)
		}
	}
	if IsValidAgentCrewAction("force_push") {
		t.Fatal("expected force_push action to be invalid")
	}
}

func TestAgentCrewWireRoundTripAndOmitempty(t *testing.T) {
	// Minimal zero-value optional fields must omit cleanly on the wire (L-002).
	minSnap := AgentMessage{
		Type: AgentMsgCrewSnapshot,
		Crew: &AgentCrewRunSummary{
			CrewID: "crew-min-1",
		},
	}
	rawMin, err := MarshalAgentMessage(minSnap)
	if err != nil {
		t.Fatalf("MarshalAgentMessage(minSnap): %v", err)
	}
	var rawMap map[string]any
	if err := json.Unmarshal(rawMin, &rawMap); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	crewObj, ok := rawMap["crew"].(map[string]any)
	if !ok {
		t.Fatalf("expected crew object in %s", string(rawMin))
	}
	for _, omittedKey := range []string{
		"merge_clean", "total_changed_files", "max_parallel", "needs_you_count",
		"tasks", "workers", "gates", "allowed_agents", "conflict_files", "error",
	} {
		if _, exists := crewObj[omittedKey]; exists {
			t.Fatalf("expected zero-value optional field %q to be omitted: %s", omittedKey, string(rawMin))
		}
	}

	// Full snapshot + catalog + task summary round-trip.
	fullMsg := AgentMessage{
		Type:      AgentMsgCrewSnapshot,
		RequestID: "req-crew-1",
		CrewID:    "crew-42",
		Crew: &AgentCrewRunSummary{
			CrewID:            "crew-42",
			Objective:         "Implement parallel auth + billing refactor",
			CoordinatorID:     "claude",
			CoordinatorName:   "Claude Code",
			CoordinatorTaskID: "task-coord-1",
			ConversationID:    "conv-99",
			AllowedAgents:     []string{"claude", "codex", "gemini"},
			Cwd:               "/repo",
			BaseRef:           "abc1234",
			IntegrationPath:   "/repo/.deskpeer-worktrees/crew-integration-1",
			IntegrationBranch: "deskpeer-wt/crew-integration-1",
			MergeClean:        true,
			TotalChangedFiles: 5,
			TotalAdditions:    140,
			TotalDeletions:    22,
			CheckpointID:      "cp-1",
			Status:            AgentCrewStatusReadyToApply,
			StatusNote:        "All workers merged cleanly and tests passed",
			MaxParallel:       4,
			NeedsYouCount:     1,
			CreatedAt:         1700000000,
			UpdatedAt:         1700000120,
			Tasks: []AgentCrewTask{
				{
					TaskID:             "t1",
					Title:              "Refactor token store",
					Spec:               "Extract token refresh logic",
					Deps:               []string{"t0"},
					AssignedDispatchID: "d1",
					AgentID:            "codex",
					Role:               AgentCrewRoleBuilder,
					Status:             AgentCrewTaskStatusCompleted,
					ProgressNote:       "Unit tests passing",
					Result:             "Refactored store.go",
					FailureCount:       1,
				},
			},
			Workers: []AgentCrewWorker{
				{
					DispatchID:       "d1",
					TaskID:           "t1",
					BackgroundTaskID: "bg-1",
					Label:            "token-store",
					Role:             AgentCrewRoleBuilder,
					AgentID:          "codex",
					AgentName:        "Codex",
					Model:            "gpt-5.4",
					WorktreeMode:     AgentCrewWorktreeNewChild,
					WorktreePath:     "/repo/.deskpeer-worktrees/codex-token-1",
					Branch:           "deskpeer-wt/codex-token-1",
					Lifecycle:        AgentCrewWorkerLifecycleExited,
					Outcome:          AgentCrewOutcomeSucceeded,
					KeepOpen:         true,
					ChangedFiles:     3,
					Additions:        95,
					Deletions:        12,
					ProgressNote:     "Done",
					LatestMail:       "Ready for merge",
					StartedAt:        1700000010,
					UpdatedAt:        1700000090,
					PendingApproval: &AgentApprovalRequest{
						ID:     "apr-1",
						Action: "cli_permission",
						Title:  "Run go test",
					},
				},
			},
			Gates: []AgentCrewGate{
				{
					GateID:      "gate-1",
					TaskID:      "t1",
					DispatchID:  "d1",
					WorkerLabel: "token-store",
					Question:    "Keep legacy v1 token fallback?",
					Options:     []string{"Keep fallback", "Drop v1"},
					Status:      AgentCrewGateStatusOpen,
					CreatedAt:   1700000050,
				},
			},
		},
	}

	wire, err := MarshalAgentMessage(fullMsg)
	if err != nil {
		t.Fatalf("MarshalAgentMessage(fullMsg): %v", err)
	}
	decoded, err := UnmarshalAgentMessage(wire)
	if err != nil {
		t.Fatalf("UnmarshalAgentMessage: %v", err)
	}
	if decoded.Crew == nil || decoded.Crew.CrewID != "crew-42" || !decoded.Crew.MergeClean {
		t.Fatalf("unexpected decoded crew: %+v", decoded.Crew)
	}
	if len(decoded.Crew.Tasks) != 1 || decoded.Crew.Tasks[0].AssignedDispatchID != "d1" {
		t.Fatalf("unexpected decoded tasks: %+v", decoded.Crew.Tasks)
	}
	if len(decoded.Crew.Workers) != 1 || decoded.Crew.Workers[0].PendingApproval == nil || decoded.Crew.Workers[0].PendingApproval.ID != "apr-1" {
		t.Fatalf("unexpected decoded workers: %+v", decoded.Crew.Workers)
	}
	if len(decoded.Crew.Gates) != 1 || decoded.Crew.Gates[0].GateID != "gate-1" {
		t.Fatalf("unexpected decoded gates: %+v", decoded.Crew.Gates)
	}

	catMsg := AgentMessage{
		Type: AgentMsgCatalog,
		Catalog: &AgentCatalog{
			SupportsCrew: true,
			ActiveCrews:  []AgentCrewRunSummary{*decoded.Crew},
			ActiveTasks: []AgentTaskSummary{
				{
					TaskID:     "bg-1",
					AgentID:    "codex",
					Cwd:        "/repo",
					Status:     AgentTaskStatusRunning,
					CrewID:     "crew-42",
					DispatchID: "d1",
					CrewRole:   AgentCrewRoleWorker,
				},
			},
		},
	}
	catWire, err := MarshalAgentMessage(catMsg)
	if err != nil {
		t.Fatalf("MarshalAgentMessage(catMsg): %v", err)
	}
	catDecoded, err := UnmarshalAgentMessage(catWire)
	if err != nil {
		t.Fatalf("UnmarshalAgentMessage(catWire): %v", err)
	}
	if !catDecoded.Catalog.SupportsCrew || len(catDecoded.Catalog.ActiveCrews) != 1 {
		t.Fatalf("expected SupportsCrew and 1 active crew, got %+v", catDecoded.Catalog)
	}
	if got := catDecoded.Catalog.ActiveTasks[0]; got.CrewID != "crew-42" || got.DispatchID != "d1" || got.CrewRole != AgentCrewRoleWorker {
		t.Fatalf("unexpected task crew tags: %+v", got)
	}
}

func TestValidateAgentCrewMessages(t *testing.T) {
	validCases := []AgentMessage{
		{
			Type:          AgentMsgCrewStart,
			AgentID:       "claude",
			Prompt:        "Build feature X",
			MaxParallel:   4,
			AllowedAgents: []string{"claude", "codex"},
		},
		{
			Type:          AgentMsgCrewStart,
			AgentID:       "claude",
			AttachmentIDs: []string{"att-1"},
			MaxParallel:   0,
		},
		{
			Type:       AgentMsgCrewAction,
			CrewID:     "crew-1",
			CrewAction: AgentCrewActionApplyIntegration,
		},
		{
			Type:       AgentMsgCrewSend,
			CrewID:     "crew-1",
			DispatchID: "d-1",
			Prompt:     "Focus on error handling",
			Interrupt:  true,
		},
		{
			Type:    AgentMsgCrewGateResolve,
			CrewID:  "crew-1",
			GateID:  "gate-1",
			Message: "Keep fallback",
		},
		{Type: AgentMsgCrewList},
		{
			Type:  AgentMsgCrewListResult,
			Crews: []AgentCrewRunSummary{{CrewID: "crew-1", Status: AgentCrewStatusPlanning}},
		},
	}
	for i, msg := range validCases {
		if err := ValidateAgentMessage(msg); err != nil {
			t.Fatalf("valid case #%d (%s) unexpectedly failed: %v", i, msg.Type, err)
		}
	}

	tooManyAgents := make([]string, AgentMaxCrewAllowedAgents+1)
	for i := range tooManyAgents {
		tooManyAgents[i] = "claude"
	}

	invalidCases := []struct {
		name string
		msg  AgentMessage
	}{
		{
			name: "crew_start missing agent_id",
			msg:  AgentMessage{Type: AgentMsgCrewStart, Prompt: "go"},
		},
		{
			name: "crew_start missing prompt and attachments",
			msg:  AgentMessage{Type: AgentMsgCrewStart, AgentID: "claude"},
		},
		{
			name: "crew_start negative max_parallel",
			msg:  AgentMessage{Type: AgentMsgCrewStart, AgentID: "claude", Prompt: "go", MaxParallel: -1},
		},
		{
			name: "crew_start max_parallel > 6",
			msg:  AgentMessage{Type: AgentMsgCrewStart, AgentID: "claude", Prompt: "go", MaxParallel: 7},
		},
		{
			name: "crew_start > 14 allowed_agents",
			msg:  AgentMessage{Type: AgentMsgCrewStart, AgentID: "claude", Prompt: "go", AllowedAgents: tooManyAgents},
		},
		{
			name: "crew_start empty allowed_agents item",
			msg:  AgentMessage{Type: AgentMsgCrewStart, AgentID: "claude", Prompt: "go", AllowedAgents: []string{"claude", " "}},
		},
		{
			name: "crew_action missing crew_id",
			msg:  AgentMessage{Type: AgentMsgCrewAction, CrewAction: AgentCrewActionCancel},
		},
		{
			name: "crew_action invalid verb",
			msg:  AgentMessage{Type: AgentMsgCrewAction, CrewID: "crew-1", CrewAction: "explode"},
		},
		{
			name: "crew_send missing crew_id",
			msg:  AgentMessage{Type: AgentMsgCrewSend, Prompt: "hi"},
		},
		{
			name: "crew_send empty prompt",
			msg:  AgentMessage{Type: AgentMsgCrewSend, CrewID: "crew-1", Prompt: "   "},
		},
		{
			name: "crew_gate_resolve missing crew_id",
			msg:  AgentMessage{Type: AgentMsgCrewGateResolve, GateID: "g1"},
		},
		{
			name: "crew_gate_resolve missing gate_id",
			msg:  AgentMessage{Type: AgentMsgCrewGateResolve, CrewID: "crew-1"},
		},
		{
			name: "crew_snapshot nil crew",
			msg:  AgentMessage{Type: AgentMsgCrewSnapshot},
		},
		{
			name: "oversized crew_id",
			msg:  AgentMessage{Type: AgentMsgCrewList, CrewID: strings.Repeat("a", 257)},
		},
		{
			name: "oversized worker progress_note",
			msg: AgentMessage{
				Type: AgentMsgCrewSnapshot,
				Crew: &AgentCrewRunSummary{
					CrewID: "crew-1",
					Workers: []AgentCrewWorker{
						{DispatchID: "d1", ProgressNote: strings.Repeat("x", AgentMaxCrewNoteBytes+1)},
					},
				},
			},
		},
	}
	for _, tc := range invalidCases {
		if err := ValidateAgentMessage(tc.msg); err == nil {
			t.Fatalf("expected %q to fail validation", tc.name)
		}
	}
}
