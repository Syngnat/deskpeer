package main

import (
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestAgentConversationSwitchKeepsTaskRunningAndReattachesLiveStream(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	for _, preset := range []string{PresetIDN4, PresetID12T} {
		t.Run(preset, func(t *testing.T) {
			a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
			a.accountPrefs.ThemePreset = preset
			cs := &controllerSession{
				app:                    a,
				id:                     "sess-reattach-" + preset,
				targetID:               "dev-host",
				targetName:             "Dev Host",
				agent:                  newSessionAgentStateForKind(protocol.SessionKindAgent),
				heldKeys:               make(map[heldKey]bool),
				suppressedShortcutKeys: make(map[uint32]bool),
				done:                   make(chan struct{}),
			}
			cs.mediaConnected.Store(true)
			a.session = cs

			var sentMu sync.Mutex
			var sent []protocol.AgentMessage
			cs.agent.sendFn = func(msg protocol.AgentMessage) error {
				sentMu.Lock()
				sent = append(sent, msg)
				sentMu.Unlock()
				return nil
			}
			snapshotSent := func() []protocol.AgentMessage {
				sentMu.Lock()
				defer sentMu.Unlock()
				return append([]protocol.AgentMessage(nil), sent...)
			}
			feed := func(msg protocol.AgentMessage) {
				wire, err := protocol.MarshalAgentMessage(msg)
				if err != nil {
					t.Fatalf("MarshalAgentMessage(%s): %v", msg.Type, err)
				}
				cs.handleAgentMessage(wire)
			}

			feed(protocol.AgentMessage{
				Type: protocol.AgentMsgCatalog,
				Catalog: &protocol.AgentCatalog{
					DefaultAgentID: "agy",
					DefaultCwd:     "/workspace/repo",
					AllowedRoots:   []string{"/workspace/repo", "/workspace/other"},
					SupportsTasks:  true,
					Agents: []protocol.AgentDescriptor{
						{ID: "agy", Name: "Antigravity CLI", Kind: "agy", Available: true, SupportsStream: true, SupportsPty: true},
						{ID: "claude", Name: "Claude Code", Kind: "claude", Available: true, SupportsStream: true, SupportsPty: true},
					},
					RecentSessions: []protocol.AgentHistoryItem{
						{AgentID: "agy", Cwd: "/workspace/repo", ConversationID: "conv-A", Title: "Prior architecture chat", UpdatedAt: 1700000010},
					},
				},
			})
			drain()

			// Load existing Conv A with 1 settled turn first.
			cs.selectAgentHistoryFor("agy", "conv-A")
			drain()
			var initialLoadReqID string
			for _, m := range snapshotSent() {
				if m.Type == protocol.AgentMsgHistoryLoad && m.ConversationID == "conv-A" {
					initialLoadReqID = m.RequestID
				}
			}
			feed(protocol.AgentMessage{
				Type:           protocol.AgentMsgHistoryMessages,
				RequestID:      initialLoadReqID,
				AgentID:        "agy",
				ConversationID: "conv-A",
				TotalMessages:  2,
				Messages: []protocol.AgentHistoryMessage{
					{Role: "user", Text: "Prior user question"},
					{Role: "assistant", Text: "Prior assistant answer"},
				},
			})
			drain()

			// 1. Start Run A in Conv A.
			promptA := "Implement background task persistence"
			cs.setAgentDraft(promptA)
			cs.sendAgentPrompt()
			drain()

			var runA string
			for _, m := range snapshotSent() {
				if m.Type == protocol.AgentMsgRun && m.Prompt == promptA {
					runA = m.RunID
				}
			}
			if runA == "" {
				t.Fatalf("expected AgentMsgRun for Run A, sent=%+v", snapshotSent())
			}
			feed(protocol.AgentMessage{
				Type:   protocol.AgentMsgEvent,
				TaskID: runA,
				RunID:  runA,
				Seq:    1,
				Event:  &protocol.AgentStreamEvent{Kind: protocol.AgentEventSessionInit, ConversationID: "conv-A", Model: "gemini-3.1-pro"},
			})
			feed(protocol.AgentMessage{
				Type:   protocol.AgentMsgTaskUpdate,
				TaskID: runA,
				Task: &protocol.AgentTaskSummary{
					TaskID:         runA,
					RunID:          runA,
					AgentID:        "agy",
					AgentName:      "Antigravity CLI",
					Cwd:            "/workspace/repo",
					ConversationID: "conv-A",
					Title:          promptA,
					Status:         protocol.AgentTaskStatusRunning,
					LastSeq:        1,
				},
			})
			drain()

			// 2. Switch to New Chat mid-run -> MUST NOT send AgentMsgCancel, and Run A events MUST NOT leak into New Chat!
			cs.startNewAgentChat()
			drain()
			for _, m := range snapshotSent() {
				if m.Type == protocol.AgentMsgCancel {
					t.Fatalf("switching to New Chat sent unexpected AgentMsgCancel: %+v", m)
				}
			}
			feed(protocol.AgentMessage{
				Type:   protocol.AgentMsgEvent,
				TaskID: runA,
				RunID:  runA,
				Seq:    2,
				Event:  &protocol.AgentStreamEvent{Kind: protocol.AgentEventToolStart, ToolID: "t-a1", ToolName: "run_command", ToolSummary: "go test ./cmd/deskpeer"},
			})
			feed(protocol.AgentMessage{
				Type:   protocol.AgentMsgEvent,
				TaskID: runA,
				RunID:  runA,
				Seq:    3,
				Event:  &protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: "Analyzing session state... "},
			})
			drain()
			if st := cs.agentSnapshot(); st.Running || len(st.Messages) != 0 || st.ConversationID != "" {
				t.Fatalf("Run A background events leaked into New Chat: running=%v conv=%q msgs=%+v", st.Running, st.ConversationID, st.Messages)
			}

			// 3. Start Run B in parallel on New Chat, then navigate across workspace & agent -> ZERO AgentMsgCancel!
			promptB := "Parallel task in Conv B"
			cs.setAgentDraft(promptB)
			if !cs.sendAgentPromptResult() {
				t.Fatal("expected parallel Run B to start on New Chat while Run A runs in background")
			}
			drain()
			var runB string
			for _, m := range snapshotSent() {
				if m.Type == protocol.AgentMsgRun && m.Prompt == promptB {
					runB = m.RunID
				}
			}
			if runB == "" || runB == runA {
				t.Fatalf("expected distinct Run B ID, runA=%q runB=%q", runA, runB)
			}
			// Detach Run B BEFORE its session_init arrives by switching workspace, then let session_init & task_update arrive!
			cs.selectAgentCwd("/workspace/other")
			cs.selectAgent("claude")
			drain()
			feed(protocol.AgentMessage{
				Type:   protocol.AgentMsgEvent,
				TaskID: runB,
				RunID:  runB,
				Seq:    1,
				Event:  &protocol.AgentStreamEvent{Kind: protocol.AgentEventSessionInit, ConversationID: "conv-B"},
			})
			feed(protocol.AgentMessage{
				Type:   protocol.AgentMsgTaskUpdate,
				TaskID: runB,
				Task: &protocol.AgentTaskSummary{
					TaskID:         runB,
					RunID:          runB,
					AgentID:        "agy",
					AgentName:      "Antigravity CLI",
					Cwd:            "/workspace/repo",
					ConversationID: "conv-B",
					Title:          promptB,
					Status:         protocol.AgentTaskStatusRunning,
					LastSeq:        1,
				},
			})
			drain()
			for _, m := range snapshotSent() {
				if m.Type == protocol.AgentMsgCancel {
					t.Fatalf("workspace/agent switch sent unexpected AgentMsgCancel: %+v", m)
				}
			}
			// Brand-new background Conv B MUST appear in RecentSessions immediately!
			sawConvB := false
			for _, h := range cs.agentSnapshot().RecentSessions {
				if h.ConversationID == "conv-B" && h.AgentID == "agy" && strings.Contains(h.Title, promptB) {
					sawConvB = true
					break
				}
			}
			if !sawConvB {
				t.Fatalf("expected brand-new background conv-B in RecentSessions, got %+v", cs.agentSnapshot().RecentSessions)
			}

			// 4. Switch back to Conv A -> sends history_load AND task_subscribe(since_seq=0), restores prior turns + active prompt + live stream + Stop button!
			sentBeforeReattach := len(snapshotSent())
			cs.selectAgentHistoryFor("agy", "conv-A")
			drain()

			var reattachLoadReqID string
			var sawTaskSub bool
			for _, m := range snapshotSent()[sentBeforeReattach:] {
				if m.Type == protocol.AgentMsgCancel {
					t.Fatalf("switching back to Conv A must not send AgentMsgCancel: %+v", m)
				}
				if m.Type == protocol.AgentMsgHistoryLoad && m.ConversationID == "conv-A" {
					reattachLoadReqID = m.RequestID
				}
				if m.Type == protocol.AgentMsgTaskSubscribe && m.TaskID == runA && m.SinceSeq == 0 {
					sawTaskSub = true
				}
			}
			if reattachLoadReqID == "" || !sawTaskSub {
				t.Fatalf("expected both history_load and task_subscribe(since_seq=0) on Conv A reattach; loadReq=%q taskSub=%v sent=%+v",
					reattachLoadReqID, sawTaskSub, snapshotSent()[sentBeforeReattach:])
			}

			// Simulate host auto-replay on history_load + explicit task_subscribe replay AND history_messages
			// (including trailing duplicate active user prompt + partial InProgress assistant turn from disk).
			replayBatch := func() {
				feed(protocol.AgentMessage{
					Type:    protocol.AgentMsgTaskSubscribed,
					TaskID:  runA,
					LastSeq: 3,
					Task: &protocol.AgentTaskSummary{
						TaskID:         runA,
						RunID:          runA,
						AgentID:        "agy",
						AgentName:      "Antigravity CLI",
						Cwd:            "/workspace/repo",
						ConversationID: "conv-A",
						Title:          promptA,
						Status:         protocol.AgentTaskStatusRunning,
						LastSeq:        3,
					},
				})
				feed(protocol.AgentMessage{
					Type:   protocol.AgentMsgEvent,
					TaskID: runA,
					RunID:  runA,
					Seq:    1,
					Replay: true,
					Event:  &protocol.AgentStreamEvent{Kind: protocol.AgentEventSessionInit, ConversationID: "conv-A", Model: "gemini-3.1-pro"},
				})
				feed(protocol.AgentMessage{
					Type:   protocol.AgentMsgEvent,
					TaskID: runA,
					RunID:  runA,
					Seq:    2,
					Replay: true,
					Event:  &protocol.AgentStreamEvent{Kind: protocol.AgentEventToolStart, ToolID: "t-a1", ToolName: "run_command", ToolSummary: "go test ./cmd/deskpeer"},
				})
				feed(protocol.AgentMessage{
					Type:   protocol.AgentMsgEvent,
					TaskID: runA,
					RunID:  runA,
					Seq:    3,
					Replay: true,
					Event:  &protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: "Analyzing session state... "},
				})
			}
			replayBatch()
			// Second replay batch (when both history_load auto-subscribe and client task_subscribe reply) MUST deduplicate cleanly!
			replayBatch()

			feed(protocol.AgentMessage{
				Type:           protocol.AgentMsgHistoryMessages,
				RequestID:      reattachLoadReqID,
				AgentID:        "agy",
				ConversationID: "conv-A",
				TotalMessages:  4,
				Messages: []protocol.AgentHistoryMessage{
					{Role: "user", Text: "Prior user question"},
					{Role: "assistant", Text: "Prior assistant answer"},
					{Role: "user", Text: promptA},
					{Role: "assistant", Text: "Analyzing", InProgress: true},
				},
			})
			// Ongoing live event after re-attach!
			okTrue := true
			feed(protocol.AgentMessage{
				Type:   protocol.AgentMsgEvent,
				TaskID: runA,
				RunID:  runA,
				Seq:    4,
				Event:  &protocol.AgentStreamEvent{Kind: protocol.AgentEventToolEnd, ToolID: "t-a1", ToolName: "run_command", ToolSuccess: &okTrue},
			})
			feed(protocol.AgentMessage{
				Type:   protocol.AgentMsgEvent,
				TaskID: runA,
				RunID:  runA,
				Seq:    5,
				Event:  &protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: "Live streaming resumed!"},
			})
			drain()

			st := cs.agentSnapshot()
			if !st.Running || st.ConversationID != "conv-A" || st.SelectedAgentID != "agy" || st.CurrentCwd != "/workspace/repo" {
				t.Fatalf("expected active running state on Conv A reattach: running=%v conv=%q agent=%q cwd=%q",
					st.Running, st.ConversationID, st.SelectedAgentID, st.CurrentCwd)
			}
			if len(st.Messages) != 4 {
				t.Fatalf("expected exactly 4 bubbles (2 prior history + 1 active user + 1 live assistant), got %d: %+v", len(st.Messages), st.Messages)
			}
			if st.Messages[0].Role != "user" || st.Messages[0].Text != "Prior user question" ||
				st.Messages[1].Role != "assistant" || st.Messages[1].Text != "Prior assistant answer" || st.Messages[1].Streaming {
				t.Fatalf("unexpected settled history turns: [0]=%+v [1]=%+v", st.Messages[0], st.Messages[1])
			}
			if st.Messages[2].Role != "user" || st.Messages[2].Text != promptA {
				t.Fatalf("unexpected active user bubble: %+v", st.Messages[2])
			}
			liveAssistant := st.Messages[3]
			wantText := "Analyzing session state... \n\nLive streaming resumed!"
			if liveAssistant.Role != "assistant" || !liveAssistant.Streaming || liveAssistant.Text != wantText || len(liveAssistant.Tools) != 1 {
				t.Fatalf("unexpected reattached live assistant bubble: streaming=%v text=%q (want %q) tools=%+v",
					liveAssistant.Streaming, liveAssistant.Text, wantText, liveAssistant.Tools)
			}

			// Verify UI renders restored history, live stream, and functional Stop button in both N4 and 12T!
			rootView := a.sessionView
			if preset == PresetIDN4 {
				rootView = a.renderN4SessionView
			}
			tt := ui.NewTester(func(c *ui.Context) {
				drain()
				rootView(c)
			}, 1280, 900)
			for _, want := range []string{"Prior user question", "Prior assistant answer", promptA, "Live streaming resumed!", "Stop"} {
				if !tt.HasText(want) {
					t.Fatalf("%s: missing expected text %q after reattach; texts=%v", preset, want, tt.Texts())
				}
			}

			// 5. Clicking Stop MUST send AgentMsgCancel for Run A ONLY!
			if err := tt.Click("Stop"); err != nil {
				t.Fatalf("%s: click Stop failed: %v", preset, err)
			}
			drain()
			var cancelledRuns []string
			for _, m := range snapshotSent() {
				if m.Type == protocol.AgentMsgCancel {
					cancelledRuns = append(cancelledRuns, m.RunID)
				}
			}
			if len(cancelledRuns) != 1 || cancelledRuns[0] != runA {
				t.Fatalf("expected exactly 1 AgentMsgCancel for Run A (%q), got %+v", runA, cancelledRuns)
			}
		})
	}
}

func TestAgentReattachHistoryFirstOrderWhenTaskUnknownBeforeHistoryLoad(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	cs := &controllerSession{
		app:                    a,
		targetName:             "Reconnect Host",
		agent:                  newSessionAgentStateForKind(protocol.SessionKindAgent),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
	}
	var sent []protocol.AgentMessage
	cs.agent.sendFn = func(msg protocol.AgentMessage) error {
		sent = append(sent, msg)
		return nil
	}
	feed := func(msg protocol.AgentMessage) {
		wire, _ := protocol.MarshalAgentMessage(msg)
		cs.handleAgentMessage(wire)
	}

	// Simulate fresh session where Catalog has RecentSessions, and ActiveTasks was omitted/not yet fetched.
	feed(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "codex",
			DefaultCwd:     "/workspace/app",
			AllowedRoots:   []string{"/workspace/app"},
			SupportsTasks:  true,
			Agents: []protocol.AgentDescriptor{
				{ID: "codex", Name: "Codex CLI", Kind: "codex", Available: true, SupportsStream: true},
			},
			RecentSessions: []protocol.AgentHistoryItem{
				{AgentID: "codex", Cwd: "/workspace/app", ConversationID: "conv-running-on-host", Title: "Audit race conditions"},
			},
		},
	})
	drain()

	cs.selectAgentHistoryFor("codex", "conv-running-on-host")
	drain()
	var loadReqID string
	for _, m := range sent {
		if m.Type == protocol.AgentMsgHistoryLoad {
			loadReqID = m.RequestID
		}
	}

	// Host pushes history_messages FIRST, then auto-pushes task_subscribed + replay!
	feed(protocol.AgentMessage{
		Type:           protocol.AgentMsgHistoryMessages,
		RequestID:      loadReqID,
		AgentID:        "codex",
		ConversationID: "conv-running-on-host",
		TotalMessages:  3,
		Messages: []protocol.AgentHistoryMessage{
			{Role: "user", Text: "Turn 1 prompt"},
			{Role: "assistant", Text: "Turn 1 reply"},
			{Role: "user", Text: "Turn 2 active prompt from disk"},
		},
	})
	feed(protocol.AgentMessage{
		Type:    protocol.AgentMsgTaskSubscribed,
		TaskID:  "task-host-2",
		LastSeq: 2,
		Task: &protocol.AgentTaskSummary{
			TaskID:         "task-host-2",
			RunID:          "run-host-2",
			AgentID:        "codex",
			Cwd:            "/workspace/app",
			ConversationID: "conv-running-on-host",
			Title:          "Turn 2 active prompt from disk",
			Status:         protocol.AgentTaskStatusRunning,
			LastSeq:        2,
		},
	})
	feed(protocol.AgentMessage{
		Type:   protocol.AgentMsgEvent,
		TaskID: "task-host-2",
		RunID:  "run-host-2",
		Seq:    1,
		Replay: true,
		Event:  &protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: "Turn 2 streaming reply"},
	})
	drain()

	st := cs.agentSnapshot()
	if !st.Running || len(st.Messages) != 4 {
		t.Fatalf("expected Running=true and 4 merged messages in history-first order, got running=%v msgs=%+v", st.Running, st.Messages)
	}
	if st.Messages[2].Role != "user" || st.Messages[2].Text != "Turn 2 active prompt from disk" {
		t.Fatalf("expected deduplicated active user prompt at [2], got %+v", st.Messages[2])
	}
	if st.Messages[3].Role != "assistant" || !st.Messages[3].Streaming || st.Messages[3].Text != "Turn 2 streaming reply" {
		t.Fatalf("expected live streaming assistant bubble at [3], got %+v", st.Messages[3])
	}
}

func TestAgentRapidNavigationAndForeignStreamIsolationDoNotHijackForegroundView(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	cs := &controllerSession{
		app:                    a,
		targetName:             "Rapid Nav Host",
		agent:                  newSessionAgentStateForKind(protocol.SessionKindAgent),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
	}
	var sent []protocol.AgentMessage
	cs.agent.sendFn = func(msg protocol.AgentMessage) error {
		sent = append(sent, msg)
		return nil
	}
	feed := func(msg protocol.AgentMessage) {
		wire, _ := protocol.MarshalAgentMessage(msg)
		cs.handleAgentMessage(wire)
	}

	feed(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "agy",
			DefaultCwd:     "/workspace/repo",
			AllowedRoots:   []string{"/workspace/repo"},
			SupportsTasks:  true,
			Agents: []protocol.AgentDescriptor{
				{ID: "agy", Name: "Antigravity CLI", Kind: "agy", Available: true, SupportsStream: true},
			},
		},
	})
	drain()

	// Start Run A -> receive session_init("conv-A") + task_update -> switch to New Chat.
	cs.setAgentDraft("Run A long task")
	cs.sendAgentPrompt()
	drain()
	runA := sent[len(sent)-1].RunID
	feed(protocol.AgentMessage{
		Type:   protocol.AgentMsgEvent,
		TaskID: runA,
		RunID:  runA,
		Seq:    1,
		Event:  &protocol.AgentStreamEvent{Kind: protocol.AgentEventSessionInit, ConversationID: "conv-A"},
	})
	feed(protocol.AgentMessage{
		Type:   protocol.AgentMsgTaskUpdate,
		TaskID: runA,
		Task: &protocol.AgentTaskSummary{
			TaskID:         runA,
			RunID:          runA,
			AgentID:        "agy",
			Cwd:            "/workspace/repo",
			ConversationID: "conv-A",
			Title:          "Run A long task",
			Status:         protocol.AgentTaskStatusRunning,
			LastSeq:        1,
		},
	})
	cs.startNewAgentChat()
	drain()

	// Rapid click Conv A -> IMMEDIATELY click New Chat before host's task_subscribed(conv-A) arrives!
	cs.selectAgentHistoryFor("agy", "conv-A")
	cs.startNewAgentChat()
	drain()

	// Now in-flight task_subscribed(conv-A) + replay arrive late: MUST NOT hijack New Chat!
	feed(protocol.AgentMessage{
		Type:    protocol.AgentMsgTaskSubscribed,
		TaskID:  runA,
		LastSeq: 2,
		Task: &protocol.AgentTaskSummary{
			TaskID:         runA,
			RunID:          runA,
			AgentID:        "agy",
			Cwd:            "/workspace/repo",
			ConversationID: "conv-A",
			Title:          "Run A long task",
			Status:         protocol.AgentTaskStatusRunning,
			LastSeq:        2,
		},
	})
	feed(protocol.AgentMessage{
		Type:   protocol.AgentMsgEvent,
		TaskID: runA,
		RunID:  runA,
		Seq:    2,
		Replay: true,
		Event:  &protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: "late replay from A"},
	})
	drain()
	if st := cs.agentSnapshot(); st.Running || st.ConversationID != "" || len(st.Messages) != 0 {
		t.Fatalf("stale task_subscribed hijacked New Chat after rapid navigation: running=%v conv=%q msgs=%+v",
			st.Running, st.ConversationID, st.Messages)
	}

	// Start Run B on New Chat -> foreign non-discarded runID ("run-foreign-device") MUST NOT append ghost bubble or clobber conv-B!
	cs.setAgentDraft("Run B foreground task")
	cs.sendAgentPrompt()
	drain()
	runB := sent[len(sent)-1].RunID
	feed(protocol.AgentMessage{
		Type:   protocol.AgentMsgEvent,
		TaskID: runB,
		RunID:  runB,
		Seq:    1,
		Event:  &protocol.AgentStreamEvent{Kind: protocol.AgentEventSessionInit, ConversationID: "conv-B"},
	})
	feed(protocol.AgentMessage{
		Type:   protocol.AgentMsgEvent,
		TaskID: "task-foreign",
		RunID:  "run-foreign",
		Seq:    1,
		Event:  &protocol.AgentStreamEvent{Kind: protocol.AgentEventSessionInit, ConversationID: "conv-foreign"},
	})
	feed(protocol.AgentMessage{
		Type:   protocol.AgentMsgEvent,
		TaskID: "task-foreign",
		RunID:  "run-foreign",
		Seq:    2,
		Event:  &protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: "FOREIGN_LEAK"},
	})
	drain()

	st := cs.agentSnapshot()
	if st.ConversationID != "conv-B" || len(st.Messages) != 2 {
		t.Fatalf("foreign run event polluted active Conv B: conv=%q msgs=%+v", st.ConversationID, st.Messages)
	}
	for _, m := range st.Messages {
		if strings.Contains(m.Text, "FOREIGN_LEAK") {
			t.Fatalf("foreign text leaked into Conv B messages: %+v", st.Messages)
		}
	}
}

func TestAgentTaskBoardSubscribeLoadsPriorConversationHistoryAndSkipsCrewWorkers(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	cs := &controllerSession{
		app:                    a,
		targetName:             "Task Board Host",
		agent:                  newSessionAgentStateForKind(protocol.SessionKindAgent),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
		done:                   make(chan struct{}),
	}
	cs.mediaConnected.Store(true)
	a.session = cs

	var sentMu sync.Mutex
	var sent []protocol.AgentMessage
	cs.agent.sendFn = func(msg protocol.AgentMessage) error {
		sentMu.Lock()
		sent = append(sent, msg)
		sentMu.Unlock()
		return nil
	}
	snapshotSent := func() []protocol.AgentMessage {
		sentMu.Lock()
		defer sentMu.Unlock()
		return append([]protocol.AgentMessage(nil), sent...)
	}
	feed := func(msg protocol.AgentMessage) {
		wire, err := protocol.MarshalAgentMessage(msg)
		if err != nil {
			t.Fatalf("MarshalAgentMessage(%s): %v", msg.Type, err)
		}
		cs.handleAgentMessage(wire)
	}

	feed(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "agy",
			DefaultCwd:     "/workspace/repo",
			AllowedRoots:   []string{"/workspace/repo", "/workspace/other"},
			SupportsTasks:  true,
			Agents: []protocol.AgentDescriptor{
				{ID: "agy", Name: "Antigravity CLI", Kind: "agy", Available: true, SupportsStream: true, SupportsPty: true},
				{ID: "codex", Name: "Codex CLI", Kind: "codex", Available: true, SupportsStream: true, SupportsPty: true},
			},
			ActiveTasks: []protocol.AgentTaskSummary{
				{
					TaskID:         "task-bg-conv",
					RunID:          "run-bg-conv",
					AgentID:        "codex",
					AgentName:      "Codex CLI",
					Cwd:            "/workspace/other",
					ConversationID: "conv-multi-turn",
					Title:          "Turn 2 active task prompt",
					Status:         protocol.AgentTaskStatusRunning,
					LastSeq:        2,
				},
				{
					TaskID:         "task-crew-worker",
					RunID:          "run-crew-worker",
					AgentID:        "codex",
					AgentName:      "Codex CLI",
					Cwd:            "/workspace/repo/.deskpeer-worktrees/w1",
					ConversationID: "conv-worker-isolated",
					CrewID:         "crew-1",
					DispatchID:     "d-w1",
					CrewRole:       "worker",
					Title:          "Worker slice",
					Status:         protocol.AgentTaskStatusRunning,
					LastSeq:        3,
				},
			},
		},
	})
	drain()

	// Open Task Board drawer, then click non-worker task with non-empty ConversationID.
	cs.toggleAgentTasksDrawer()
	drain()
	if !cs.agentSnapshot().Cockpit.TasksOpen {
		t.Fatal("expected TasksOpen=true before subscribeAgentTask")
	}

	sentBefore := len(snapshotSent())
	cs.subscribeAgentTask("task-bg-conv")
	drain()

	if cs.agentSnapshot().Cockpit.TasksOpen {
		t.Fatal("expected TasksOpen=false after subscribeAgentTask")
	}

	var loadReqID string
	var sawTaskSub bool
	for _, m := range snapshotSent()[sentBefore:] {
		if m.Type == protocol.AgentMsgHistoryLoad &&
			m.ConversationID == "conv-multi-turn" &&
			m.AgentID == "codex" &&
			m.Cwd == "/workspace/other" {
			loadReqID = m.RequestID
		}
		if m.Type == protocol.AgentMsgTaskSubscribe && m.TaskID == "task-bg-conv" && m.SinceSeq == 0 {
			sawTaskSub = true
		}
	}
	if loadReqID == "" || !sawTaskSub {
		t.Fatalf("expected subscribeAgentTask to emit BOTH history_load and task_subscribe(since_seq=0); loadReq=%q taskSub=%v sent=%+v",
			loadReqID, sawTaskSub, snapshotSent()[sentBefore:])
	}

	// Deliver prior conversation history + live task replay -> prior turns AND live Turn 2 both render!
	feed(protocol.AgentMessage{
		Type:           protocol.AgentMsgHistoryMessages,
		RequestID:      loadReqID,
		AgentID:        "codex",
		ConversationID: "conv-multi-turn",
		TotalMessages:  3,
		Messages: []protocol.AgentHistoryMessage{
			{Role: "user", Text: "Turn 1 prior user question"},
			{Role: "assistant", Text: "Turn 1 prior assistant answer"},
			{Role: "user", Text: "Turn 2 active task prompt"},
		},
	})
	feed(protocol.AgentMessage{
		Type:    protocol.AgentMsgTaskSubscribed,
		TaskID:  "task-bg-conv",
		LastSeq: 2,
		Task: &protocol.AgentTaskSummary{
			TaskID:         "task-bg-conv",
			RunID:          "run-bg-conv",
			AgentID:        "codex",
			Cwd:            "/workspace/other",
			ConversationID: "conv-multi-turn",
			Title:          "Turn 2 active task prompt",
			Status:         protocol.AgentTaskStatusRunning,
			LastSeq:        2,
		},
	})
	feed(protocol.AgentMessage{
		Type:   protocol.AgentMsgEvent,
		TaskID: "task-bg-conv",
		RunID:  "run-bg-conv",
		Seq:    2,
		Replay: true,
		Event:  &protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: "Turn 2 live output"},
	})
	drain()

	st := cs.agentSnapshot()
	if !st.Running || st.SelectedAgentID != "codex" || st.CurrentCwd != "/workspace/other" || st.ConversationID != "conv-multi-turn" {
		t.Fatalf("unexpected state after Task Board reattach: running=%v agent=%q cwd=%q conv=%q",
			st.Running, st.SelectedAgentID, st.CurrentCwd, st.ConversationID)
	}
	if len(st.Messages) != 4 ||
		st.Messages[0].Text != "Turn 1 prior user question" ||
		st.Messages[1].Text != "Turn 1 prior assistant answer" ||
		st.Messages[2].Text != "Turn 2 active task prompt" ||
		st.Messages[3].Text != "Turn 2 live output" || !st.Messages[3].Streaming {
		t.Fatalf("expected prior conversation turns + live task bubble after Task Board subscribe, got %+v", st.Messages)
	}

	// Subscribing to a Crew worker task MUST NOT call history_load; it subscribes directly to the worker task stream.
	sentBeforeWorker := len(snapshotSent())
	cs.subscribeAgentTask("task-crew-worker")
	drain()
	var sawWorkerSub, sawWorkerHistoryLoad bool
	for _, m := range snapshotSent()[sentBeforeWorker:] {
		if m.Type == protocol.AgentMsgTaskSubscribe && m.TaskID == "task-crew-worker" {
			sawWorkerSub = true
		}
		if m.Type == protocol.AgentMsgHistoryLoad {
			sawWorkerHistoryLoad = true
		}
	}
	if !sawWorkerSub || sawWorkerHistoryLoad {
		t.Fatalf("expected Crew worker subscribe to emit task_subscribe without history_load; sub=%v histLoad=%v sent=%+v",
			sawWorkerSub, sawWorkerHistoryLoad, snapshotSent()[sentBeforeWorker:])
	}
}

func TestSelectAgentAndSelectCwdClearStaleMessagesAndStopTickerOnContextSwitch(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	cs := &controllerSession{
		app:                    a,
		targetName:             "Context Switch Host",
		agent:                  newSessionAgentStateForKind(protocol.SessionKindAgent),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
		done:                   make(chan struct{}),
	}
	cs.mediaConnected.Store(true)
	a.session = cs

	cs.agent.sendFn = func(msg protocol.AgentMessage) error { return nil }
	feed := func(msg protocol.AgentMessage) {
		wire, _ := protocol.MarshalAgentMessage(msg)
		cs.handleAgentMessage(wire)
	}

	feed(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "agy",
			DefaultCwd:     "/workspace/repo",
			AllowedRoots:   []string{"/workspace/repo", "/workspace/other"},
			Agents: []protocol.AgentDescriptor{
				{ID: "agy", Name: "Antigravity CLI", Kind: "agy", Available: true, SupportsStream: true},
				{ID: "claude", Name: "Claude Code", Kind: "claude", Available: true, SupportsStream: true},
			},
			RecentSessions: []protocol.AgentHistoryItem{
				{AgentID: "agy", Cwd: "/workspace/repo", ConversationID: "conv-settled", Title: "Settled chat"},
			},
		},
	})
	drain()

	populateVisibleTurn := func(runID, convID, prompt, reply string) {
		cs.agent.mu.Lock()
		cs.agent.conversationID = convID
		cs.agent.statusBanner = "External status banner"
		cs.agent.externalInProgress = true
		cs.agent.messages = []*agentChatMessage{
			{id: "u-10", runID: runID, role: "user", text: prompt},
			{id: "a-11", runID: runID, role: "assistant", agentID: cs.agent.selectedAgentID, text: reply},
			{id: "hist-live", role: "assistant", streaming: true},
		}
		cs.startAgentElapsedTickerLocked(cs.agent)
		cs.agent.mu.Unlock()
	}

	// 1. Same agent / same workspace no-op keeps messages intact.
	populateVisibleTurn("run-settled-1", "conv-settled", "Hello repo", "Settled reply")
	cs.selectAgent("agy")
	cs.selectAgentCwd("/workspace/repo")
	drain()
	if len(cs.agentSnapshot().Messages) != 3 {
		t.Fatalf("expected no-op selectAgent/selectAgentCwd to keep messages, got %d", len(cs.agentSnapshot().Messages))
	}

	// 2. Switching Agent (`changed == true`) clears stale bubbles, statusBanner, ticker, and discards old visible runIDs.
	cs.selectAgent("claude")
	drain()
	st := cs.agentSnapshot()
	cs.agent.mu.Lock()
	tickerRunningAfterAgent := cs.agent.elapsedTickerStop != nil
	run1Discarded := cs.agent.isRunDiscardedLocked("run-settled-1")
	cs.agent.mu.Unlock()
	if st.SelectedAgentID != "claude" || st.ConversationID != "" || len(st.Messages) != 0 ||
		st.StatusBanner != "" || st.ExternalInProgress || tickerRunningAfterAgent || !run1Discarded {
		t.Fatalf("selectAgent(claude) left stale state: conv=%q msgs=%d banner=%q ext=%v ticker=%v discarded=%v",
			st.ConversationID, len(st.Messages), st.StatusBanner, st.ExternalInProgress, tickerRunningAfterAgent, run1Discarded)
	}
	// Late event for discarded visible run MUST NOT resurrect bubble.
	feed(protocol.AgentMessage{
		Type:  protocol.AgentMsgEvent,
		RunID: "run-settled-1",
		Event: &protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: "ghost after agent switch"},
	})
	drain()
	if len(cs.agentSnapshot().Messages) != 0 {
		t.Fatalf("discarded run resurrected message after selectAgent: %+v", cs.agentSnapshot().Messages)
	}

	// 3. Switching Workspace (`changed == true`) clears stale bubbles, statusBanner, ticker, and discards old visible runIDs.
	populateVisibleTurn("run-settled-2", "conv-claude-1", "Inspect repo", "Repo summary")
	cs.selectAgentCwd("/workspace/other")
	drain()
	st = cs.agentSnapshot()
	cs.agent.mu.Lock()
	tickerRunningAfterCwd := cs.agent.elapsedTickerStop != nil
	run2Discarded := cs.agent.isRunDiscardedLocked("run-settled-2")
	cs.agent.mu.Unlock()
	if st.CurrentCwd != "/workspace/other" || st.ConversationID != "" || len(st.Messages) != 0 ||
		st.StatusBanner != "" || st.ExternalInProgress || tickerRunningAfterCwd || !run2Discarded {
		t.Fatalf("selectAgentCwd(/workspace/other) left stale state: cwd=%q conv=%q msgs=%d banner=%q ext=%v ticker=%v discarded=%v",
			st.CurrentCwd, st.ConversationID, len(st.Messages), st.StatusBanner, st.ExternalInProgress, tickerRunningAfterCwd, run2Discarded)
	}
	feed(protocol.AgentMessage{
		Type:  protocol.AgentMsgEvent,
		RunID: "run-settled-2",
		Event: &protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: "ghost after cwd switch"},
	})
	drain()
	if len(cs.agentSnapshot().Messages) != 0 {
		t.Fatalf("discarded run resurrected message after selectAgentCwd: %+v", cs.agentSnapshot().Messages)
	}
}

