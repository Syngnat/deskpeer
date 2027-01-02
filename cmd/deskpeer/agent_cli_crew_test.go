package main

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

func newTestCrewSession(t *testing.T, locale string, supportsCrew bool, activeCrews []protocol.AgentCrewRunSummary) (*app, *controllerSession, func(), func() []protocol.AgentMessage) {
	t.Helper()
	setupSettingsTestLocale(t, locale)
	isolateThemeHooksForTest(t)

	a, drain := makeTestAppWithUpdateQueue(t, 0)
	cs := &controllerSession{
		app:                    a,
		targetID:               "crew-host-1",
		targetName:             "Crew Mac",
		targetPlatform:         "darwin",
		agent:                  newSessionAgentStateForKind(protocol.SessionKindAgent),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
		done:                   make(chan struct{}),
	}
	cs.mediaConnected.Store(true)
	a.session = cs

	var mu sync.Mutex
	var sent []protocol.AgentMessage
	cs.agent.sendFn = func(msg protocol.AgentMessage) error {
		mu.Lock()
		sent = append(sent, msg)
		mu.Unlock()
		return nil
	}

	catWire, err := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID:        "claude",
			DefaultCwd:            "/workspace/deskpeer",
			AllowedRoots:          []string{"/workspace/deskpeer"},
			DefaultApprovalPolicy: protocol.AgentApprovalPolicyBalanced,
			SupportsSnapshot:      true,
			SupportsTasks:         true,
			SupportsCrew:          supportsCrew,
			ActiveCrews:           activeCrews,
			Agents: []protocol.AgentDescriptor{
				{ID: "claude", Name: "Claude Code", Available: true, SupportsStream: true, SupportsPty: true, Modes: []string{"approve-for-me"}, DefaultMode: "approve-for-me"},
				{ID: "codex", Name: "Codex CLI", Available: true, SupportsStream: true, SupportsPty: true},
				{ID: "gemini", Name: "Gemini CLI", Available: true, SupportsStream: true, SupportsPty: true},
			},
		},
	})
	if err != nil {
		t.Fatalf("MarshalAgentMessage(catalog): %v", err)
	}
	cs.handleAgentMessage(catWire)
	drain()

	snapshotSent := func() []protocol.AgentMessage {
		mu.Lock()
		defer mu.Unlock()
		out := make([]protocol.AgentMessage, len(sent))
		copy(out, sent)
		return out
	}
	return a, cs, drain, snapshotSent
}

func TestDesktopOrchCLIArgDispatch(t *testing.T) {
	if code, handled := runDesktopOrchArgDispatch(nil, nil, nil, nil); handled || code != 0 {
		t.Fatalf("empty args: got (%d, %v), want (0, false)", code, handled)
	}
	if code, handled := runDesktopOrchArgDispatch([]string{"--agent"}, nil, nil, nil); handled || code != 0 {
		t.Fatalf("--agent args: got (%d, %v), want (0, false)", code, handled)
	}

	for _, prefix := range []string{"--orch", "orch"} {
		var preAttachOut, attachedOut, attachedErr bytes.Buffer
		curOut := io.Writer(&preAttachOut)
		curErr := io.Writer(&preAttachOut)
		attachCalls := 0
		code, handled := runDesktopOrchArgDispatchWithAttach(
			[]string{prefix, "--help"},
			nil,
			func() {
				attachCalls++
				curOut = &attachedOut
				curErr = &attachedErr
			},
			func() (io.Writer, io.Writer) {
				return curOut, curErr
			},
		)
		if !handled || code != 0 {
			t.Fatalf("%s --help: got (%d, %v), stderr=%s", prefix, code, handled, attachedErr.String())
		}
		if attachCalls != 1 {
			t.Fatalf("%s --help: expected attachParentConsoleIfUnredirected once before stdio evaluation, got %d", prefix, attachCalls)
		}
		if preAttachOut.Len() != 0 || !strings.Contains(attachedOut.String(), "orch") {
			t.Fatalf("%s --help must write to post-attach console handle (pre=%q, post=%q)", prefix, preAttachOut.String(), attachedOut.String())
		}
	}

	nonOrchAttachCalls := 0
	if _, handled := runDesktopOrchArgDispatchWithAttach([]string{"--mcp"}, nil, func() { nonOrchAttachCalls++ }, nil); handled || nonOrchAttachCalls != 0 {
		t.Fatalf("expected --mcp not to trigger orch dispatch or console attach (handled=%v calls=%d)", handled, nonOrchAttachCalls)
	}
	for _, wantAttach := range [][]string{
		{"orch", "status"},
		{"--orch", "--help"},
		{"status"},
		{"mcp", "status"},
	} {
		if !shouldAttachConsoleForAgentSubargs(wantAttach) {
			t.Fatalf("expected shouldAttachConsoleForAgentSubargs(%v) = true", wantAttach)
		}
	}
	for _, wantNoAttach := range [][]string{
		nil,
		{},
		{"mcp"},
		{"daemon"},
	} {
		if shouldAttachConsoleForAgentSubargs(wantNoAttach) {
			t.Fatalf("expected shouldAttachConsoleForAgentSubargs(%v) = false", wantNoAttach)
		}
	}

	const wantToken = "cap-token-256bit-test"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(gotAuth), []byte(wantToken)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		var req agentcli.OrchRPCRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(agentcli.OrchRPCResponse{
			OK:     true,
			Action: req.Action,
			Crew: &protocol.AgentCrewRunSummary{
				CrewID: req.CrewID,
				Status: protocol.AgentCrewStatusWaitingWorkers,
			},
		})
	}))
	defer srv.Close()

	env := []string{
		agentcli.OrchEnvURL + "=" + srv.URL,
		agentcli.OrchEnvToken + "=" + wantToken,
		agentcli.OrchEnvCrewID + "=crew-cli-1",
		agentcli.OrchEnvRole + "=" + protocol.AgentCrewRoleCoordinator,
	}
	var out, errBuf bytes.Buffer
	code, handled := runDesktopOrchArgDispatch([]string{"--orch", "status", "--json"}, env, &out, &errBuf)
	if !handled || code != 0 {
		t.Fatalf("--orch status --json failed: code=%d handled=%v stderr=%s", code, handled, errBuf.String())
	}
	var resp agentcli.OrchRPCResponse
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal orch response: %v (%s)", err, out.String())
	}
	if !resp.OK || resp.Crew == nil || resp.Crew.CrewID != "crew-cli-1" {
		t.Fatalf("unexpected orch RPC response: %+v", resp)
	}
}

func TestAgentCrewStartSlashAndComposerMode(t *testing.T) {
	_, cs, drain, snapshotSent := newTestCrewSession(t, "en", true, nil)

	cmds := uibridge.FilterSlashCommands("/cr", tr)
	foundCrew := false
	for _, c := range cmds {
		if c.Command == "/crew" && c.Scope == "deskpeer" {
			foundCrew = true
			break
		}
	}
	if !foundCrew {
		t.Fatalf("expected /crew in slash menu, got %+v", cmds)
	}

	cs.selectAgentSlashCommand("/crew")
	drain()
	st := cs.agentSnapshot()
	if !st.CrewModeEnabled || st.Draft != "/crew " {
		t.Fatalf("selectAgentSlashCommand(/crew): CrewModeEnabled=%v Draft=%q", st.CrewModeEnabled, st.Draft)
	}

	cs.selectAgentModel("claude-sonnet-4-5")
	cs.selectAgentEffort("high")
	cs.selectApprovalPolicy(protocol.AgentApprovalPolicySafeAuto)
	if !cs.submitAgentDraft("/crew Refactor auth and billing in parallel") {
		t.Fatal("submitAgentDraft(/crew ...) returned false")
	}
	drain()

	sent := snapshotSent()
	if len(sent) != 1 || sent[0].Type != protocol.AgentMsgCrewStart {
		t.Fatalf("expected 1 crew_start message, got %+v", sent)
	}
	m0 := sent[0]
	if m0.AgentID != "claude" || m0.Cwd != "/workspace/deskpeer" ||
		m0.RunID == "" || m0.TaskID != m0.RunID ||
		m0.Prompt != "Refactor auth and billing in parallel" ||
		m0.MaxParallel != 4 || len(m0.AllowedAgents) != 0 ||
		m0.Model != "claude-sonnet-4-5" || m0.ReasoningEffort != "high" ||
		m0.ApprovalPolicy != protocol.AgentApprovalPolicySafeAuto {
		t.Fatalf("unexpected crew_start fields: %+v", m0)
	}
	st = cs.agentSnapshot()
	if !st.Running || len(st.Messages) != 2 ||
		st.Messages[0].Role != "user" ||
		st.Messages[1].Role != "assistant" || !st.Messages[1].Streaming || st.Messages[1].ActivePhase != "starting" {
		t.Fatalf("expected active run with user + streaming coordinator bubble after crew_start: running=%v msgs=%+v", st.Running, st.Messages)
	}

	// Switch to a fresh New Chat so the 1st Crew detaches to background, then test custom agent pool + max parallel + normal composer Send.
	cs.startNewAgentChat()
	cs.toggleAgentCrewPool()
	cs.toggleAgentCrewAllowedAgent("claude")
	cs.toggleAgentCrewAllowedAgent("codex")
	cs.setAgentCrewMaxParallel(5)
	drain()
	st = cs.agentSnapshot()
	if !st.CrewPoolOpen || st.CrewMaxParallel != 5 || len(st.CrewAllowedAgents) != 2 {
		t.Fatalf("unexpected pool state: %+v", st)
	}

	cs.setAgentDraft("Build cross-platform Crew views")
	cs.sendAgentPrompt()
	drain()

	sent = snapshotSent()
	if len(sent) != 2 || sent[1].Type != protocol.AgentMsgCrewStart {
		t.Fatalf("expected 2nd crew_start via normal Send on fresh New Chat, got %+v", sent)
	}
	if sent[1].Prompt != "Build cross-platform Crew views" ||
		sent[1].RunID == "" || sent[1].TaskID != sent[1].RunID || sent[1].RunID == m0.RunID ||
		sent[1].MaxParallel != 5 ||
		strings.Join(sent[1].AllowedAgents, ",") != "claude,codex" {
		t.Fatalf("unexpected 2nd crew_start payload: %+v", sent[1])
	}

	// Unsupported / non-owner session must block Crew start cleanly.
	_, csGuest, drainGuest, sentGuest := newTestCrewSession(t, "zh-Hans", false, nil)
	csGuest.toggleAgentCrewMode()
	drainGuest()
	if csGuest.agentSnapshot().CrewModeEnabled {
		t.Fatal("guest session without SupportsCrew must not enable CrewModeEnabled")
	}
	if csGuest.submitAgentDraft("/crew run unauthorized crew") {
		t.Fatal("expected /crew to fail when SupportsCrew is false")
	}
	drainGuest()
	if len(sentGuest()) != 0 {
		t.Fatalf("expected 0 wire messages on unsupported host, got %+v", sentGuest())
	}
	if !strings.Contains(csGuest.agentSnapshot().ErrorText, "不支持智脑协同") {
		t.Fatalf("expected localized zh-Hans error, got %q", csGuest.agentSnapshot().ErrorText)
	}
}

func TestAgentCrewRestoreInteractiveFlowsAndVirtualClockTwoClick(t *testing.T) {
	initialCrew := protocol.AgentCrewRunSummary{
		CrewID:            "crew-77",
		Objective:         "Parallel auth + UI refactor",
		CoordinatorID:     "claude",
		CoordinatorName:   "Claude Code",
		CoordinatorTaskID: "task-coord-77",
		Cwd:               "/workspace/deskpeer",
		Status:            protocol.AgentCrewStatusWaitingWorkers,
		StatusNote:        "Coordinator sleeping while 2 workers run",
		MaxParallel:       4,
		Tasks: []protocol.AgentCrewTask{
			{TaskID: "t1", Title: "Auth token store", Status: protocol.AgentCrewTaskStatusCompleted},
			{TaskID: "t2", Title: "Desktop Crew Dock", Status: protocol.AgentCrewTaskStatusDispatched, AssignedDispatchID: "d2"},
			{TaskID: "t3", Title: "E2E verification", Status: protocol.AgentCrewTaskStatusBlocked, Deps: []string{"t2"}},
		},
		Workers: []protocol.AgentCrewWorker{
			{
				DispatchID:       "d2",
				TaskID:           "t2",
				BackgroundTaskID: "bg-worker-2",
				Label:            "desktop-ui",
				Role:             protocol.AgentCrewRoleBuilder,
				AgentID:          "codex",
				AgentName:        "Codex CLI",
				WorktreePath:     "/workspace/deskpeer/.deskpeer-worktrees/codex-d2",
				Lifecycle:        protocol.AgentCrewWorkerLifecycleRunning,
				ChangedFiles:     3,
				Additions:        120,
				Deletions:        14,
				ProgressNote:     "Implementing Crew Dock card",
				PendingApproval: &protocol.AgentApprovalRequest{
					ID:       "apr-w2",
					Action:   "cli_permission",
					ToolName: "bash",
					Title:    "Run go test ./cmd/deskpeer",
					Risk:     "medium",
				},
				PendingQuestion: &protocol.AgentQuestionRequest{
					ID:    "q-w2",
					Title: "Choose layout density",
					Questions: []protocol.AgentQuestionItem{{
						ID:       "qi-1",
						Question: "Compact or spacious worker rows?",
						Options: []protocol.AgentQuestionChoice{
							{ID: "opt-compact", Label: "Compact"},
							{ID: "opt-spacious", Label: "Spacious"},
						},
					}},
				},
			},
		},
		Gates: []protocol.AgentCrewGate{
			{
				GateID:      "gate-1",
				TaskID:      "t2",
				DispatchID:  "d2",
				WorkerLabel: "desktop-ui",
				Question:    "Keep legacy 12T fallback parity?",
				Options:     []string{"Yes, full parity", "N4 only"},
				Status:      protocol.AgentCrewGateStatusOpen,
			},
		},
	}

	_, cs, drain, snapshotSent := newTestCrewSession(t, "zh-Hans", true, []protocol.AgentCrewRunSummary{initialCrew})

	// Inject virtual clock for deterministic 3s two-click tests (L-108).
	fakeNow := time.Date(2027, 1, 2, 16, 30, 0, 0, time.UTC)
	cs.agent.mu.Lock()
	cs.agent.ensureCockpitLocked().confirmNowFn = func() time.Time { return fakeNow }
	cs.agent.mu.Unlock()

	st := cs.agentSnapshot()
	if st.ActiveCrew == nil || st.ActiveCrew.CrewID != "crew-77" || st.CrewDockCollapsed {
		t.Fatalf("expected restored ActiveCrew crew-77 uncollapsed, got %+v", st.ActiveCrew)
	}
	if lbl, _ := uibridge.FormatCrewStatusBadge(st.ActiveCrew.Status, tr); lbl != "休眠等待子任务 (0 Token)" {
		t.Fatalf("unexpected zh-Hans waiting_workers label: %q", lbl)
	}
	if got := uibridge.EffectiveCrewNeedsYouCount(*st.ActiveCrew); got != 3 {
		t.Fatalf("EffectiveCrewNeedsYouCount = %d, want 3 (gate + approval + question)", got)
	}

	// 1. Resolve open Coordinator Gate.
	cs.resolveAgentCrewGate("crew-77", "gate-1", "Yes, full parity")
	drain()

	// 2. Approve bubbled worker PendingApproval directly from Crew Dock.
	ap := st.ActiveCrew.Workers[0].PendingApproval
	if ap == nil {
		t.Fatal("expected worker PendingApproval in snapshot")
	}
	cs.submitApprovalDecisionOption(ap.TaskID, ap.RunID, ap.ID, protocol.AgentApprovalAllowOnce, "")
	drain()

	// 3. Answer bubbled worker PendingQuestion directly from Crew Dock.
	wq := st.ActiveCrew.Workers[0].PendingQuestion
	if wq == nil {
		t.Fatal("expected worker PendingQuestion in snapshot")
	}
	cs.toggleAgentQuestionChoice(wq.ID, "qi-1", "opt-compact")
	cs.submitAgentQuestionAnswer(wq.TaskID, wq.RunID, wq.ID)
	drain()

	// 4. Mid-turn steer worker.
	cs.toggleAgentCrewWorkerSteer("d2")
	cs.setAgentCrewWorkerSteerDraft("d2", "Keep every file under 330 lines")
	cs.sendAgentCrewMessage("crew-77", "d2", "Keep every file under 330 lines", true)
	drain()

	// 5. Inspect worker stream & return to Coordinator + preview worker worktree diff.
	cs.inspectAgentCrewWorker("crew-77", "d2")
	drain()
	if cs.agentSnapshot().InspectingCrewWorker == nil || cs.agentSnapshot().InspectingCrewWorker.DispatchID != "d2" {
		t.Fatalf("expected InspectingCrewWorker d2, got %+v", cs.agentSnapshot().InspectingCrewWorker)
	}
	cs.previewAgentCrewDiff("/workspace/deskpeer/.deskpeer-worktrees/codex-d2")
	cs.exitAgentCrewWorkerInspect()
	drain()
	if cs.agentSnapshot().InspectingCrewWorker != nil {
		t.Fatal("expected InspectingCrewWorker cleared after ExitCrewWorkerInspect")
	}

	// 6. Push ReadyToApply snapshot and verify Preview Total Diff + 3s virtual-clock 2-click arming.
	readyCrew := initialCrew
	readyCrew.Status = protocol.AgentCrewStatusReadyToApply
	readyCrew.IntegrationPath = "/workspace/deskpeer/.deskpeer-worktrees/crew-77-integration"
	readyCrew.MergeClean = true
	readyCrew.TotalChangedFiles = 6
	readyCrew.TotalAdditions = 240
	readyCrew.TotalDeletions = 18
	snapWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCrewSnapshot,
		Crew: &readyCrew,
	})
	cs.handleAgentMessage(snapWire)
	drain()

	cs.previewAgentCrewDiff(readyCrew.IntegrationPath)
	drain()

	beforeApplyCount := len(snapshotSent())
	// First click arms confirm key without sending crew_action.
	cs.triggerAgentCrewAction("crew-77", protocol.AgentCrewActionApplyIntegration, "")
	drain()
	if len(snapshotSent()) != beforeApplyCount {
		t.Fatal("1st click on apply_integration must only arm confirm key, not send crew_action")
	}
	if cs.agentSnapshot().Cockpit.ArmedConfirmKey != uibridge.ConfirmKeyCrewApply("crew-77") {
		t.Fatalf("ArmedConfirmKey = %q, want crew_apply:crew-77", cs.agentSnapshot().Cockpit.ArmedConfirmKey)
	}

	// Advance virtual clock past 3s TTL -> next click must re-arm instead of firing!
	fakeNow = fakeNow.Add(3100 * time.Millisecond)
	if cs.agentSnapshot().Cockpit.ArmedConfirmKey != "" {
		t.Fatalf("expected ArmedConfirmKey expired at +3.1s, got %q", cs.agentSnapshot().Cockpit.ArmedConfirmKey)
	}
	cs.triggerAgentCrewAction("crew-77", protocol.AgentCrewActionApplyIntegration, "")
	drain()
	if len(snapshotSent()) != beforeApplyCount {
		t.Fatal("click after 3.1s expiry must re-arm, not fire")
	}

	// Second click within 2s fires apply_integration!
	fakeNow = fakeNow.Add(2 * time.Second)
	cs.triggerAgentCrewAction("crew-77", protocol.AgentCrewActionApplyIntegration, "")
	drain()

	sent := snapshotSent()
	var sawGate, sawApproval, sawQuestion, sawSteer, sawSubWorker, sawSubCoord, sawWorkerDiff, sawTotalDiff, sawApply bool
	for _, m := range sent {
		switch m.Type {
		case protocol.AgentMsgCrewGateResolve:
			if m.CrewID == "crew-77" && m.GateID == "gate-1" && m.Message == "Yes, full parity" {
				sawGate = true
			}
		case protocol.AgentMsgApprovalDecision:
			if m.TaskID == "bg-worker-2" && m.ApprovalID == "apr-w2" && m.Decision == protocol.AgentApprovalAllowOnce {
				sawApproval = true
			}
		case protocol.AgentMsgQuestionAnswer:
			if m.TaskID == "bg-worker-2" && m.QuestionID == "q-w2" && len(m.Answers) == 1 && m.Answers[0].Selected[0] == "opt-compact" {
				sawQuestion = true
			}
		case protocol.AgentMsgCrewSend:
			if m.CrewID == "crew-77" && m.DispatchID == "d2" && m.Interrupt && m.Prompt == "Keep every file under 330 lines" {
				sawSteer = true
			}
		case protocol.AgentMsgTaskSubscribe:
			if m.TaskID == "bg-worker-2" {
				sawSubWorker = true
			}
			if m.TaskID == "task-coord-77" {
				sawSubCoord = true
			}
		case protocol.AgentMsgGitDiff:
			if m.Cwd == "/workspace/deskpeer/.deskpeer-worktrees/codex-d2" {
				sawWorkerDiff = true
			}
			if m.Cwd == readyCrew.IntegrationPath {
				sawTotalDiff = true
			}
		case protocol.AgentMsgCrewAction:
			if m.CrewID == "crew-77" && m.CrewAction == protocol.AgentCrewActionApplyIntegration {
				sawApply = true
			}
		}
	}
	if !sawGate || !sawApproval || !sawQuestion || !sawSteer || !sawSubWorker || !sawSubCoord || !sawWorkerDiff || !sawTotalDiff || !sawApply {
		t.Fatalf("missing expected Crew wire flows: gate=%v ap=%v q=%v steer=%v subW=%v subC=%v wDiff=%v totalDiff=%v apply=%v",
			sawGate, sawApproval, sawQuestion, sawSteer, sawSubWorker, sawSubCoord, sawWorkerDiff, sawTotalDiff, sawApply)
	}
}

func TestAgentCrewDockRendersInN4And12T(t *testing.T) {
	crew := protocol.AgentCrewRunSummary{
		CrewID:            "crew-ui-1",
		Objective:         "Ship N4 & 12T Crew Dock",
		CoordinatorID:     "claude",
		CoordinatorName:   "Claude Code",
		CoordinatorTaskID: "task-coord-ui",
		Cwd:               "/workspace/deskpeer",
		IntegrationPath:   "/workspace/deskpeer/.deskpeer-worktrees/crew-ui-integration",
		MergeClean:        true,
		TotalChangedFiles: 4,
		TotalAdditions:    96,
		TotalDeletions:    11,
		Status:            protocol.AgentCrewStatusReadyToApply,
		Tasks: []protocol.AgentCrewTask{
			{TaskID: "t1", Title: "Protocol models", Status: protocol.AgentCrewTaskStatusCompleted},
			{TaskID: "t2", Title: "Verify suite", Status: protocol.AgentCrewTaskStatusPending},
		},
		Workers: []protocol.AgentCrewWorker{
			{
				DispatchID:       "d1",
				TaskID:           "t1",
				BackgroundTaskID: "bg-ui-1",
				Label:            "ui-worker",
				Role:             protocol.AgentCrewRoleBuilder,
				AgentID:          "codex",
				AgentName:        "Codex CLI",
				WorktreePath:     "/workspace/deskpeer/.deskpeer-worktrees/codex-ui-1",
				Lifecycle:        protocol.AgentCrewWorkerLifecycleRunning,
				Additions:        96,
				Deletions:        11,
				ProgressNote:     "All widgets aligned",
				PendingApproval: &protocol.AgentApprovalRequest{
					ID:    "apr-ui-1",
					Title: "Execute repoguard tests",
					Risk:  "low",
				},
			},
		},
		Gates: []protocol.AgentCrewGate{
			{
				GateID:      "g-ui-1",
				WorkerLabel: "ui-worker",
				Question:    "Proceed with pre-integration merge?",
				Options:     []string{"Proceed now"},
				Status:      protocol.AgentCrewGateStatusOpen,
			},
		},
	}

	a, cs, drain, _ := newTestCrewSession(t, "zh-Hans", true, []protocol.AgentCrewRunSummary{crew})
	cs.toggleAgentCrewMode()
	cs.toggleAgentCrewPool()
	cs.inspectAgentCrewWorker("crew-ui-1", "d1")
	drain()

	wantZh := []string{
		"✦ 智脑协同",
		"智脑协同编队与并发",
		"← 返回智脑主视图",
		"预集成就绪",
		"待你决策",
		"ui-worker · Codex CLI",
		"预览总 Diff",
		"一键应用到主工作区",
	}

	ttN4 := ui.NewTester(func(c *ui.Context) {
		drain()
		a.renderN4SessionView(c)
	}, 1280, 820)
	for _, want := range wantZh {
		if !ttN4.HasText(want) {
			t.Fatalf("N4 Crew view missing %q; texts=%v", want, ttN4.Texts())
		}
	}

	a.accountPrefs.ThemePreset = "12t"
	tt12T := ui.NewTester(func(c *ui.Context) {
		drain()
		a.sessionView(c)
	}, 1280, 820)
	for _, want := range wantZh {
		if !tt12T.HasText(want) {
			t.Fatalf("12T Crew view missing %q; texts=%v", want, tt12T.Texts())
		}
	}
}

func TestAgentCrewFollowUpRoutingSteerRollbackAndWorkspaceScoping(t *testing.T) {
	_, cs, drain, _ := newTestCrewSession(t, "en", true, nil)

	var mu sync.Mutex
	var sent []protocol.AgentMessage
	var failNextSend error
	cs.agent.sendFn = func(msg protocol.AgentMessage) error {
		mu.Lock()
		defer mu.Unlock()
		if failNextSend != nil {
			err := failNextSend
			failNextSend = nil
			return err
		}
		sent = append(sent, msg)
		return nil
	}
	snapshotSent := func() []protocol.AgentMessage {
		mu.Lock()
		defer mu.Unlock()
		return append([]protocol.AgentMessage(nil), sent...)
	}
	feed := func(msg protocol.AgentMessage) {
		wire, err := protocol.MarshalAgentMessage(msg)
		if err != nil {
			t.Fatalf("MarshalAgentMessage(%s): %v", msg.Type, err)
		}
		cs.handleAgentMessage(wire)
	}

	// Re-push catalog with two workspaces + two history conversations.
	feed(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "claude",
			DefaultCwd:     "/workspace/deskpeer",
			AllowedRoots:   []string{"/workspace/deskpeer", "/workspace/other"},
			SupportsTasks:  true,
			SupportsCrew:   true,
			Agents: []protocol.AgentDescriptor{
				{ID: "claude", Name: "Claude Code", Available: true, SupportsStream: true, SupportsPty: true},
				{ID: "codex", Name: "Codex CLI", Available: true, SupportsStream: true, SupportsPty: true},
			},
			RecentSessions: []protocol.AgentHistoryItem{
				{AgentID: "claude", Cwd: "/workspace/deskpeer", ConversationID: "conv-crew-1", Title: "Crew thread"},
				{AgentID: "claude", Cwd: "/workspace/deskpeer", ConversationID: "conv-plain-2", Title: "Unrelated thread"},
			},
		},
	})
	drain()

	// Load conv-crew-1 with 1 settled turn.
	cs.selectAgentHistoryFor("claude", "conv-crew-1")
	drain()
	var initLoadReq string
	for _, m := range snapshotSent() {
		if m.Type == protocol.AgentMsgHistoryLoad && m.ConversationID == "conv-crew-1" {
			initLoadReq = m.RequestID
		}
	}
	feed(protocol.AgentMessage{
		Type:           protocol.AgentMsgHistoryMessages,
		RequestID:      initLoadReq,
		AgentID:        "claude",
		ConversationID: "conv-crew-1",
		TotalMessages:  2,
		Messages: []protocol.AgentHistoryMessage{
			{Role: "user", Text: "Initial context question"},
			{Role: "assistant", Text: "Initial context answer"},
		},
	})
	cs.toggleAgentCrewMode()
	drain()

	// 1. Verify crew_start send failure cleanly rolls back activeRunID, draft, attachments, and bubbles.
	cs.agent.mu.Lock()
	cs.agent.pendingAttachments = []*agentPendingAttachment{
		{id: "att-crew-1", name: "spec.md", mimeType: "text/markdown", size: 64, ready: true, progress: 1},
	}
	cs.agent.mu.Unlock()
	mu.Lock()
	failNextSend = errors.New("simulated channel failure")
	mu.Unlock()

	cs.setAgentDraft("Launch parallel implementation")
	if cs.sendAgentPromptResult() {
		t.Fatal("expected sendAgentPromptResult to return false on send error")
	}
	drain()
	st := cs.agentSnapshot()
	if st.Running || len(st.Messages) != 2 || st.Draft != "Launch parallel implementation" || len(st.PendingAttachments) != 1 || st.ErrorText != "simulated channel failure" {
		t.Fatalf("crew_start send failure did not roll back cleanly: running=%v msgs=%d draft=%q atts=%d err=%q",
			st.Running, len(st.Messages), st.Draft, len(st.PendingAttachments), st.ErrorText)
	}

	// 2. Successful crew_start populates RunID, TaskID, ConversationID, and streaming Coordinator bubble.
	if !cs.sendAgentPromptResult() {
		t.Fatal("expected crew_start to succeed once channel is healthy")
	}
	drain()

	var startMsg *protocol.AgentMessage
	for i := range snapshotSent() {
		m := snapshotSent()[i]
		if m.Type == protocol.AgentMsgCrewStart {
			startMsg = &m
		}
	}
	if startMsg == nil || startMsg.RunID == "" || startMsg.TaskID != startMsg.RunID || startMsg.ConversationID != "conv-crew-1" ||
		len(startMsg.AttachmentIDs) != 1 || startMsg.AttachmentIDs[0] != "att-crew-1" {
		t.Fatalf("unexpected crew_start wire message: %+v", startMsg)
	}
	coordRunID := startMsg.RunID
	st = cs.agentSnapshot()
	if !st.Running || len(st.Messages) != 4 ||
		st.Messages[2].Role != "user" || st.Messages[2].Text != "Launch parallel implementation" ||
		st.Messages[3].Role != "assistant" || !st.Messages[3].Streaming || st.Messages[3].ActivePhase != "starting" {
		t.Fatalf("expected user + streaming Coordinator assistant bubble on crew_start: running=%v msgs=%+v", st.Running, st.Messages)
	}

	// Stream Coordinator delta + sleeping crew_snapshot(waiting_workers) -> Coordinator bubble receives text and settles.
	feed(protocol.AgentMessage{
		Type:   protocol.AgentMsgEvent,
		TaskID: coordRunID,
		RunID:  coordRunID,
		Seq:    1,
		Event:  &protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: "Dispatched 2 workers into isolated worktrees."},
	})
	crewAlpha := protocol.AgentCrewRunSummary{
		CrewID:            "crew-alpha",
		Objective:         "Launch parallel implementation",
		CoordinatorID:     "claude",
		CoordinatorName:   "Claude Code",
		CoordinatorTaskID: coordRunID,
		ConversationID:    "conv-crew-1",
		Cwd:               "/workspace/deskpeer",
		Status:            protocol.AgentCrewStatusWaitingWorkers,
		Workers: []protocol.AgentCrewWorker{
			{
				DispatchID:       "d-alpha",
				TaskID:           "t-alpha",
				BackgroundTaskID: "bg-alpha",
				Label:            "auth-worker",
				AgentID:          "codex",
				Lifecycle:        protocol.AgentCrewWorkerLifecycleRunning,
			},
		},
	}
	feed(protocol.AgentMessage{Type: protocol.AgentMsgCrewSnapshot, Crew: &crewAlpha})
	drain()

	st = cs.agentSnapshot()
	if st.Running || st.ActiveCrew == nil || st.ActiveCrew.CrewID != "crew-alpha" {
		t.Fatalf("expected ActiveCrew=crew-alpha and Running=false while Coordinator sleeps, got running=%v crew=%+v", st.Running, st.ActiveCrew)
	}
	if st.Messages[3].Streaming || !strings.Contains(st.Messages[3].Text, "Dispatched 2 workers") {
		t.Fatalf("expected settled Coordinator bubble with streamed text, got %+v", st.Messages[3])
	}

	// 3. Worker steer selected (`steerDispatchID != ""`) routes composer prompt via AgentMsgCrewSend(Interrupt: true) to worker.
	cs.toggleAgentCrewWorkerSteer("d-alpha")
	cs.setAgentDraft("Prioritize token expiry edge case")
	sentBeforeSteer := len(snapshotSent())
	if !cs.sendAgentPromptResult() {
		t.Fatal("expected worker steer via composer to return true")
	}
	drain()
	afterSteer := snapshotSent()[sentBeforeSteer:]
	if len(afterSteer) != 1 || afterSteer[0].Type != protocol.AgentMsgCrewSend ||
		afterSteer[0].CrewID != "crew-alpha" || afterSteer[0].DispatchID != "d-alpha" ||
		!afterSteer[0].Interrupt || afterSteer[0].Prompt != "Prioritize token expiry edge case" {
		t.Fatalf("expected worker steer AgentMsgCrewSend(Interrupt=true), got %+v", afterSteer)
	}
	st = cs.agentSnapshot()
	if st.Draft != "" || st.ActiveCrew.Workers[0].SteerOpen {
		t.Fatalf("expected composer draft & steerDispatchID cleared after worker steer, draft=%q steerOpen=%v",
			st.Draft, st.ActiveCrew.Workers[0].SteerOpen)
	}

	// 4. Follow-up prompt on active non-terminal Crew (including ready_to_apply) routes via AgentMsgCrewSend to Coordinator instead of duplicate crew_start.
	crewReady := crewAlpha
	crewReady.Status = protocol.AgentCrewStatusReadyToApply
	feed(protocol.AgentMessage{Type: protocol.AgentMsgCrewSnapshot, Crew: &crewReady})
	cs.agent.mu.Lock()
	cs.agent.pendingAttachments = []*agentPendingAttachment{
		{id: "att-followup-1", name: "notes.txt", mimeType: "text/plain", size: 32, ready: true, progress: 1},
	}
	cs.agent.mu.Unlock()
	cs.setAgentDraft("Run one extra lint pass before applying")
	sentBeforeFollowUp := len(snapshotSent())
	if !cs.sendAgentPromptResult() {
		t.Fatal("expected follow-up on active non-terminal Crew to succeed")
	}
	drain()
	afterFollowUp := snapshotSent()[sentBeforeFollowUp:]
	if len(afterFollowUp) != 1 || afterFollowUp[0].Type != protocol.AgentMsgCrewSend ||
		afterFollowUp[0].CrewID != "crew-alpha" || afterFollowUp[0].DispatchID != "" ||
		afterFollowUp[0].Prompt != "Run one extra lint pass before applying" ||
		len(afterFollowUp[0].AttachmentIDs) != 1 || afterFollowUp[0].AttachmentIDs[0] != "att-followup-1" {
		t.Fatalf("expected Coordinator follow-up AgentMsgCrewSend (not crew_start), got %+v", afterFollowUp)
	}
	st = cs.agentSnapshot()
	if st.Draft != "" || len(st.PendingAttachments) != 0 || st.Messages[len(st.Messages)-1].Text != "Run one extra lint pass before applying" {
		t.Fatalf("expected follow-up user bubble appended and composer cleared: draft=%q atts=%d lastMsg=%+v",
			st.Draft, len(st.PendingAttachments), st.Messages[len(st.Messages)-1])
	}

	// 5. Workspace switch, conversation switch, agent switch, and New Chat scope ActiveCrew and reset inspecting/steer targets.
	cs.inspectAgentCrewWorker("crew-alpha", "d-alpha")
	cs.toggleAgentCrewWorkerSteer("d-alpha")
	drain()
	if cs.agentSnapshot().InspectingCrewWorker == nil {
		t.Fatal("expected InspectingCrewWorker set before workspace switch")
	}

	// Switch to /workspace/other -> crew-alpha (/workspace/deskpeer) MUST NOT bleed across workspaces!
	cs.selectAgentCwd("/workspace/other")
	drain()
	st = cs.agentSnapshot()
	if st.ActiveCrew != nil || st.InspectingCrewWorker != nil || len(st.Crews) != 0 || len(st.Messages) != 0 {
		t.Fatalf("expected /workspace/deskpeer Crew & messages isolated from /workspace/other: activeCrew=%+v inspecting=%+v crews=%d msgs=%d",
			st.ActiveCrew, st.InspectingCrewWorker, len(st.Crews), len(st.Messages))
	}
	// Background snapshot for /workspace/deskpeer while viewing /workspace/other MUST NOT hijack /workspace/other!
	feed(protocol.AgentMessage{Type: protocol.AgentMsgCrewSnapshot, Crew: &crewAlpha})
	drain()
	if cs.agentSnapshot().ActiveCrew != nil {
		t.Fatalf("background snapshot from /workspace/deskpeer hijacked /workspace/other: %+v", cs.agentSnapshot().ActiveCrew)
	}

	// Switch back to /workspace/deskpeer -> re-pins non-terminal crew-alpha; switching to unrelated conv-plain-2 hides conv-crew-1's Crew!
	cs.selectAgentCwd("/workspace/deskpeer")
	drain()
	if cs.agentSnapshot().ActiveCrew == nil || cs.agentSnapshot().ActiveCrew.CrewID != "crew-alpha" {
		t.Fatalf("expected crew-alpha restored when returning to /workspace/deskpeer, got %+v", cs.agentSnapshot().ActiveCrew)
	}
	cs.selectAgentHistoryFor("claude", "conv-plain-2")
	drain()
	if cs.agentSnapshot().ActiveCrew != nil {
		t.Fatalf("expected conv-crew-1 Crew hidden when viewing unrelated conv-plain-2, got %+v", cs.agentSnapshot().ActiveCrew)
	}
	cs.selectAgentHistoryFor("claude", "conv-crew-1")
	drain()
	if cs.agentSnapshot().ActiveCrew == nil || cs.agentSnapshot().ActiveCrew.CrewID != "crew-alpha" {
		t.Fatalf("expected crew-alpha re-pinned on conv-crew-1, got %+v", cs.agentSnapshot().ActiveCrew)
	}

	// Agent switch resets inspecting/steer targets.
	cs.toggleAgentCrewWorkerSteer("d-alpha")
	cs.selectAgent("codex")
	drain()
	cs.agent.mu.Lock()
	leftoverSteer := cs.agent.ensureCrewLocked().steerDispatchID
	leftoverInspect := cs.agent.ensureCrewLocked().inspectingDispatchID
	cs.agent.mu.Unlock()
	if leftoverSteer != "" || leftoverInspect != "" {
		t.Fatalf("expected steer/inspect cleared on selectAgent, got steer=%q inspect=%q", leftoverSteer, leftoverInspect)
	}

	// Blank New Chat (`startNewAgentChat` and `startNewAgentChatInWorkspace`) suppresses old Crew even across periodic background snapshots/crew_list,
	// and submitting a prompt starts a fresh crew_start!
	cs.startNewAgentChat()
	feed(protocol.AgentMessage{Type: protocol.AgentMsgCrewSnapshot, Crew: &crewAlpha})
	feed(protocol.AgentMessage{Type: protocol.AgentMsgCrewListResult, Crews: []protocol.AgentCrewRunSummary{crewAlpha}})
	drain()
	if cs.agentSnapshot().ActiveCrew != nil {
		t.Fatalf("old background Crew re-pinned onto blank New Chat: %+v", cs.agentSnapshot().ActiveCrew)
	}
	cs.startNewAgentChatInWorkspace("/workspace/deskpeer")
	drain()
	if cs.agentSnapshot().ActiveCrew != nil {
		t.Fatalf("old background Crew re-pinned onto blank New Chat in workspace: %+v", cs.agentSnapshot().ActiveCrew)
	}
	cs.setAgentDraft("Brand new independent Crew on blank New Chat")
	sentBeforeNewCrew := len(snapshotSent())
	if !cs.sendAgentPromptResult() {
		t.Fatal("expected fresh crew_start on blank New Chat to succeed")
	}
	drain()
	var sawSecondStart bool
	for _, m := range snapshotSent()[sentBeforeNewCrew:] {
		if m.Type == protocol.AgentMsgCrewStart && m.Prompt == "Brand new independent Crew on blank New Chat" && m.ConversationID == "" {
			sawSecondStart = true
		}
		if m.Type == protocol.AgentMsgCrewSend {
			t.Fatalf("blank New Chat erroneously routed prompt via crew_send to old Crew: %+v", m)
		}
	}
	if !sawSecondStart {
		t.Fatalf("expected fresh AgentMsgCrewStart on blank New Chat, sent=%+v", snapshotSent()[sentBeforeNewCrew:])
	}
}
