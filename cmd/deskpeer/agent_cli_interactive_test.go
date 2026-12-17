package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestAgentInteractiveApprovalOptionsAndQuestionsDesktopUI(t *testing.T) {
	a, cs, drain, sentPtr, sentMu := newTestCockpitSession(t, "en", appearanceLight)
	cs.submitAgentDraft("Start DeskPeerService and ask confirmation")
	drain()

	var runID string
	sentMu.Lock()
	for _, m := range *sentPtr {
		if m.Type == protocol.AgentMsgRun {
			runID = m.RunID
		}
	}
	sentMu.Unlock()
	if runID == "" {
		t.Fatal("missing AgentMsgRun")
	}

	// Emit CLI-native 4-option approval + 2-item interactive question
	for _, ev := range []protocol.AgentStreamEvent{
		{
			Kind: protocol.AgentEventApprovalRequest,
			Seq:  1,
			Approval: &protocol.AgentApprovalRequest{
				ID:       "ap-cli-opts",
				Action:   "run_command",
				ToolName: "run_command",
				Title:    "Run shell command",
				Detail:   "sc.exe query DeskPeerService",
				Risk:     protocol.AgentRiskMedium,
				Options: []protocol.AgentApprovalOption{
					{ID: "opt-1", Label: "Yes, run command", Decision: protocol.AgentApprovalAllowOnce},
					{ID: "opt-2", Label: "Yes, allow in conversation", Decision: protocol.AgentApprovalAllowSession},
					{ID: "opt-3", Label: "Yes, always allow (Persist to settings.json)", Decision: protocol.AgentApprovalAllowAlways},
					{ID: "opt-4", Label: "No, cancel", Decision: protocol.AgentApprovalDeny},
				},
			},
		},
		{
			Kind: protocol.AgentEventQuestionRequest,
			Seq:  2,
			Question: &protocol.AgentQuestionRequest{
				ID:    "q-int-1",
				Title: "Confirm deployment options",
				Questions: []protocol.AgentQuestionItem{
					{
						ID:         "env",
						Header:     "Target",
						Question:   "Which environment should we deploy to?",
						AllowOther: true,
						Options: []protocol.AgentQuestionChoice{
							{ID: "staging", Label: "Staging cluster", Recommended: true},
							{ID: "prod", Label: "Production cluster"},
						},
					},
					{
						ID:          "checks",
						Header:      "Checks",
						Question:    "Which verification checks should run?",
						MultiSelect: true,
						Options: []protocol.AgentQuestionChoice{
							{ID: "lint", Label: "Static lint"},
							{ID: "race", Label: "Race tests"},
						},
					},
				},
			},
		},
	} {
		e := ev
		wire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
			Type:   protocol.AgentMsgEvent,
			TaskID: runID,
			RunID:  runID,
			Event:  &e,
		})
		cs.handleAgentMessage(wire)
	}
	drain()

	// Both N4 and 12T must display all 4 CLI permission options and the interactive question card
	for _, preset := range []string{PresetIDN4, "12t"} {
		a.accountPrefs.ThemePreset = preset
		tt := ui.NewTester(func(c *ui.Context) {
			drain()
			if preset == PresetIDN4 {
				a.renderN4SessionView(c)
			} else {
				a.sessionView(c)
			}
		}, 1280, 900)
		for _, want := range []string{
			"sc.exe query DeskPeerService",
			"Yes, run command",
			"Yes, always allow (Persist to settings.json)",
			"No, cancel",
			"Confirm deployment options",
			"Staging cluster",
			"Race tests",
			"Submit Answer",
		} {
			if !tt.HasText(want) {
				t.Fatalf("preset %s missing %q; texts=%v", preset, want, tt.Texts())
			}
		}
		if tt.HasText("Waiting for agent output…") || tt.HasText("Turn completed with no text output.") {
			t.Fatalf("preset %s must not show empty/waiting notice while interactive prompts are visible", preset)
		}
	}

	// Click option 3 ("allow_always" + "opt-3")
	cs.submitApprovalDecisionOption(runID, runID, "ap-cli-opts", protocol.AgentApprovalAllowAlways, "opt-3")
	drain()

	// Partially answer question -> CanSubmit must remain false until both items answered
	cs.toggleAgentQuestionChoice("q-int-1", "env", "staging")
	drain()
	snap := cs.agentSnapshot()
	if len(snap.Messages) < 2 || len(snap.Messages[1].Questions) != 1 {
		t.Fatalf("expected question on assistant message, got %+v", snap.Messages)
	}
	if uibridge.CanSubmitAgentQuestion(snap.Messages[1].Questions[0]) {
		t.Fatal("CanSubmitAgentQuestion should be false while second question is unanswered")
	}

	// Answer second multi-select question (both choices) and submit
	cs.toggleAgentQuestionChoice("q-int-1", "checks", "lint")
	cs.toggleAgentQuestionChoice("q-int-1", "checks", "race")
	drain()
	snap = cs.agentSnapshot()
	if !uibridge.CanSubmitAgentQuestion(snap.Messages[1].Questions[0]) {
		t.Fatal("CanSubmitAgentQuestion should be true once all items answered")
	}
	cs.submitAgentQuestionAnswer(runID, runID, "q-int-1")
	drain()

	// Verify outgoing protocol messages
	var sawApprovalOpt, sawQuestionAns bool
	sentMu.Lock()
	for _, m := range *sentPtr {
		if m.Type == protocol.AgentMsgApprovalDecision &&
			m.ApprovalID == "ap-cli-opts" &&
			m.Decision == protocol.AgentApprovalAllowAlways &&
			m.OptionID == "opt-3" {
			sawApprovalOpt = true
		}
		if m.Type == protocol.AgentMsgQuestionAnswer &&
			m.QuestionID == "q-int-1" &&
			!m.Cancelled &&
			len(m.Answers) == 2 &&
			len(m.Answers[1].Selected) == 2 {
			sawQuestionAns = true
		}
	}
	sentMu.Unlock()
	if !sawApprovalOpt || !sawQuestionAns {
		t.Fatalf("missing outgoing interactive messages: approvalOpt=%v questionAns=%v", sawApprovalOpt, sawQuestionAns)
	}

	// Resolved approval & question cards collapse to concise summaries in N4
	a.accountPrefs.ThemePreset = PresetIDN4
	ttResolved := ui.NewTester(func(c *ui.Context) {
		drain()
		a.renderN4SessionView(c)
	}, 1280, 900)
	if !ttResolved.HasText("Allowed always") || !ttResolved.HasText("Answered") {
		t.Fatalf("expected resolved badges in N4, texts=%v", ttResolved.Texts())
	}

	// Reconnect task_subscribe hydrates PendingQuestion and awaiting_input status
	subWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:    protocol.AgentMsgTaskSubscribed,
		TaskID:  "task-q-replay",
		LastSeq: 4,
		Task: &protocol.AgentTaskSummary{
			TaskID:  "task-q-replay",
			RunID:   "run-q-replay",
			AgentID: "codex",
			Cwd:     "/workspace/deskpeer",
			Status:  protocol.AgentTaskStatusAwaitingInput,
			PendingQuestion: &protocol.AgentQuestionRequest{
				ID:    "q-replay-1",
				Title: "Replayed question",
				Questions: []protocol.AgentQuestionItem{
					{ID: "p1", Question: "Continue?", AllowOther: true},
				},
			},
		},
	})
	cs.handleAgentMessage(subWire)
	drain()
	snap2 := cs.agentSnapshot()
	if !snap2.Running {
		t.Fatal("expected active run for awaiting_input subscribed task")
	}
	last := snap2.Messages[len(snap2.Messages)-1]
	if len(last.Questions) != 1 || last.Questions[0].ID != "q-replay-1" {
		t.Fatalf("expected hydrated PendingQuestion on task_subscribe, got %+v", last.Questions)
	}
	cs.cancelAgentQuestion("task-q-replay", "run-q-replay", "q-replay-1")
	drain()
	if cs.agentSnapshot().Messages[len(snap2.Messages)-1].Questions[0].Status != protocol.AgentQuestionStatusCancelled {
		t.Fatal("expected cancelled status after cancelAgentQuestion")
	}
}
