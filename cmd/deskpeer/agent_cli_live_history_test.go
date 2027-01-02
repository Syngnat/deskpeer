package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestAgentHistoryLiveRefreshAndToolBreakdownInN4And12T(t *testing.T) {
	for _, tc := range []struct {
		name   string
		preset string
	}{
		{name: "N4", preset: PresetIDN4},
		{name: "12T", preset: PresetID12T},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, cs, sent := setupAgentUXFixture(t, tc.preset)
			setupSettingsTestLocale(t, "zh-CN")

			cs.selectAgentHistoryFor("agy", "agy-cli-1")
			var loadReqID string
			for i := range *sent {
				if (*sent)[i].Type == protocol.AgentMsgHistoryLoad {
					loadReqID = (*sent)[i].RequestID
				}
			}
			if loadReqID == "" {
				t.Fatalf("expected initial history_load request")
			}

			// Build 5 edited files + 14 commands (last one still running) while turn is InProgress.
			tools := make([]protocol.AgentHistoryToolItem, 0, 19)
			for i := 1; i <= 5; i++ {
				tools = append(tools, protocol.AgentHistoryToolItem{
					Name:    "file_change",
					Summary: fmt.Sprintf("pkg/file%d.go", i),
					Status:  "success",
				})
			}
			for i := 1; i <= 13; i++ {
				tools = append(tools, protocol.AgentHistoryToolItem{
					Name:    "shell",
					Summary: fmt.Sprintf("go test ./pkg%d", i),
					Status:  "success",
				})
			}
			tools = append(tools, protocol.AgentHistoryToolItem{
				Name:    "shell",
				Summary: "go test -race ./...",
				Status:  "running",
			})

			initWire, err := protocol.MarshalAgentMessage(protocol.AgentMessage{
				Type:           protocol.AgentMsgHistoryMessages,
				RequestID:      loadReqID,
				AgentID:        "agy",
				ConversationID: "agy-cli-1",
				InProgress:     true,
				Messages: []protocol.AgentHistoryMessage{
					{Role: "user", Text: "Run long PR merge task"},
					{
						Role:       "assistant",
						Text:       "Merged #1735, running tests…",
						Thinking:   "Checking merge strategy",
						Tools:      tools,
						InProgress: true,
					},
				},
			})
			if err != nil {
				t.Fatalf("marshal init history_messages: %v", err)
			}
			cs.handleAgentMessage(initWire)

			snap := cs.agentSnapshot()
			if len(snap.Messages) != 2 || !snap.Messages[1].Streaming {
				t.Fatalf("expected active restored assistant message streaming=true, got %+v", snap.Messages)
			}
			if snap.Messages[1].Tools[18].Status != "running" {
				t.Fatalf("expected last command to remain running (not clobbered to success), got %+v", snap.Messages[1].Tools[18])
			}

			tt := ui.NewTester(a.sessionView, 1280, 820)
			tt.Frame()
			joined := strings.Join(tt.Texts(), "\n")
			if !strings.Contains(joined, "输出中…") {
				t.Fatalf("expected active streaming badge in %s, texts=%v", tc.name, tt.Texts())
			}
			if !strings.Contains(joined, "运行中") || !strings.Contains(joined, "已编辑 5 个文件") || !strings.Contains(joined, "已运行 14 条命令") {
				t.Fatalf("expected running tool breakdown (5 files, 14 commands) in %s, texts=%v", tc.name, tt.Texts())
			}
			if strings.Contains(joined, "已完成 19 项操作") {
				t.Fatalf("must NOT show completed header while turn is still running; texts=%v", tt.Texts())
			}

			// Streaming history opens with tools auto-expanded so live commands are visible (L-242).
			if !snap.Messages[1].ToolsExpanded || snap.Messages[1].ThinkingExpanded {
				t.Fatalf("expected streaming history ToolsExpanded=true and ThinkingExpanded=false on open, got tools=%v thinking=%v", snap.Messages[1].ToolsExpanded, snap.Messages[1].ThinkingExpanded)
			}

			// User expands thinking & manually toggles tools group -> live refresh must preserve both and update text in-place!
			asstID := snap.Messages[1].ID
			cs.toggleAgentThinking(asstID)
			cs.toggleAgentToolsGroup(asstID) // manual collapse -> false
			cs.toggleAgentToolsGroup(asstID) // manual re-expand -> true (ToolsUserToggled=true)
			// Render expanded running tools in both N4 and 12T to ensure running tool card renders cleanly.
			tt.Frame()

			// Refresh push for a different conversation must be ignored!
			wrongConvWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
				Type:           protocol.AgentMsgHistoryMessages,
				Refresh:        true,
				AgentID:        "agy",
				ConversationID: "other-conv-999",
				InProgress:     false,
				Messages:       []protocol.AgentHistoryMessage{{Role: "user", Text: "wrong conv"}},
			})
			cs.handleAgentMessage(wrongConvWire)
			if len(cs.agentSnapshot().Messages) != 2 || !cs.agentSnapshot().Messages[1].Streaming {
				t.Fatalf("mismatched conversation refresh leaked into active conversation")
			}

			tools[18].Status = "success"
			tools = append(tools, protocol.AgentHistoryToolItem{
				Name:    "shell",
				Summary: "git push origin dev",
				Status:  "running",
			})
			refreshWire, err := protocol.MarshalAgentMessage(protocol.AgentMessage{
				Type:           protocol.AgentMsgHistoryMessages,
				Refresh:        true,
				AgentID:        "agy",
				ConversationID: "agy-cli-1",
				TotalMessages:  2,
				InProgress:     true,
				Messages: []protocol.AgentHistoryMessage{
					{Role: "user", Text: "Run long PR merge task"},
					{
						Role:       "assistant",
						Text:       "Merged #1735, all tests passed, pushing…",
						Thinking:   "Checking merge strategy",
						Tools:      tools,
						InProgress: true,
					},
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			cs.handleAgentMessage(refreshWire)

			snap2 := cs.agentSnapshot()
			if snap2.Messages[1].ID != asstID {
				t.Fatalf("expected stable message ID across refresh (L-028), got %q != %q", snap2.Messages[1].ID, asstID)
			}
			if !snap2.Messages[1].ThinkingExpanded || !snap2.Messages[1].ToolsExpanded {
				t.Fatalf("expected disclosure state preserved across live refresh, got thinking=%v tools=%v", snap2.Messages[1].ThinkingExpanded, snap2.Messages[1].ToolsExpanded)
			}
			if !strings.Contains(snap2.Messages[1].Text, "all tests passed") || len(snap2.Messages[1].Tools) != 20 {
				t.Fatalf("expected live refresh text & tools updated, got text=%q tools=%d", snap2.Messages[1].Text, len(snap2.Messages[1].Tools))
			}

			// Rolling window shift (TotalMessages=3, Messages has 2 tail items) must preserve disclosure state of hist-2!
			windowShiftWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
				Type:           protocol.AgentMsgHistoryMessages,
				Refresh:        true,
				AgentID:        "agy",
				ConversationID: "agy-cli-1",
				TotalMessages:  3,
				HasMore:        true,
				InProgress:     true,
				Messages: []protocol.AgentHistoryMessage{
					{
						Role:       "assistant",
						Text:       "Merged #1735, all tests passed, pushing…",
						Thinking:   "Checking merge strategy",
						Tools:      tools,
						InProgress: false,
					},
					{Role: "user", Text: "Follow up while running"},
				},
			})
			cs.handleAgentMessage(windowShiftWire)
			snapWin := cs.agentSnapshot()
			// Prefix hist-1 is retained across windowed refresh, hist-2 keeps expanded flags, and trailing user with InProgress=true synthesizes hist-live placeholder.
			if len(snapWin.Messages) != 4 || snapWin.Messages[0].ID != "hist-1" || snapWin.Messages[1].ID != asstID || !snapWin.Messages[1].ToolsExpanded || snapWin.Messages[3].ID != "hist-live" || !snapWin.Messages[3].Streaming {
				t.Fatalf("expected prefix retention + rolling window ID preservation + hist-live placeholder, got %+v", snapWin.Messages)
			}

			// Active DeskPeer run (activeRunID != "") must reject incoming refresh pushes!
			as := cs.ensureAgentState()
			as.mu.Lock()
			as.activeRunID = "active-run-1"
			as.mu.Unlock()
			cs.handleAgentMessage(refreshWire)
			if len(cs.agentSnapshot().Messages) != 4 {
				t.Fatalf("refresh push clobbered active DeskPeer run")
			}
			as.mu.Lock()
			as.activeRunID = ""
			as.mu.Unlock()

			// Final completion push settles Streaming=false and shows edited files + commands run.
			tools[19].Status = "success"
			doneWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
				Type:           protocol.AgentMsgHistoryMessages,
				Refresh:        true,
				AgentID:        "agy",
				ConversationID: "agy-cli-1",
				InProgress:     false,
				Messages: []protocol.AgentHistoryMessage{
					{Role: "user", Text: "Run long PR merge task"},
					{
						Role:       "assistant",
						Text:       "All done.",
						Tools:      tools,
						InProgress: false,
					},
				},
			})
			cs.handleAgentMessage(doneWire)
			snap3 := cs.agentSnapshot()
			if snap3.Messages[1].Streaming {
				t.Fatalf("expected streaming=false after completion push")
			}
			tt.Frame()
			joinedDone := strings.Join(tt.Texts(), "\n")
			if !strings.Contains(joinedDone, "已编辑 5 个文件") || !strings.Contains(joinedDone, "已运行 15 条命令") {
				t.Fatalf("expected final breakdown (5 files, 15 commands) in %s, texts=%v", tc.name, tt.Texts())
			}

			// Starting a new chat clears conversationID; a stale refresh push for old convID must be ignored.
			cs.startNewAgentChat()
			cs.handleAgentMessage(refreshWire)
			if len(cs.agentSnapshot().Messages) != 0 {
				t.Fatalf("stale refresh push leaked into blank New Chat canvas: %+v", cs.agentSnapshot().Messages)
			}
		})
	}
}

func TestUIBridgeToolClassificationAndActivitySummaryAcrossAllAgents(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{"commandExecution", "run"},
		{"exec_command", "run"},
		{"local_shell_call", "run"},
		{"Bash", "run"},
		{"run_command", "run"},
		{"fileChange", "edit"},
		{"file_change", "edit"},
		{"apply_patch", "edit"},
		{"Edit", "edit"},
		{"Write", "edit"},
		{"write_to_file", "edit"},
		{"NotebookEdit", "edit"},
		{"Read", "read"},
		{"view_image", "read"},
		{"web_search_call", "search"},
		{"Grep", "search"},
	}
	for _, c := range cases {
		if got := uibridge.ClassifyAgentToolKind(c.name); got != c.want {
			t.Errorf("ClassifyAgentToolKind(%q) = %q, want %q", c.name, got, c.want)
		}
	}

	// Streaming message where all tools so far finished must still report Running (never "completed").
	summary := uibridge.SummarizeToolsActivity([]uibridge.AgentToolCardState{
		{Name: "fileChange", Summary: "a.go", Status: "success"},
		{Name: "commandExecution", Summary: "go test ./...", Status: "success"},
	}, true, nil)
	if !strings.HasPrefix(summary, "Running") || strings.Contains(strings.ToLower(summary), "completed") {
		t.Fatalf("streaming activity summary must stay Running, got %q", summary)
	}
	if !strings.Contains(summary, "Edited 1 file") || !strings.Contains(summary, "Ran 1 command") {
		t.Fatalf("expected file edit and command breakdown, got %q", summary)
	}

	// Multi-file comma-joined live fileChange summary counts each distinct file & is not treated as a single file preview path.
	multiTool := uibridge.AgentToolCardState{Name: "fileChange", Summary: "a.go, b.go", Status: "success"}
	multiSummary := uibridge.SummarizeToolsActivity([]uibridge.AgentToolCardState{multiTool}, false, nil)
	if multiSummary != "Edited 2 files" {
		t.Fatalf("expected 'Edited 2 files' for comma-joined multi-file edit, got %q", multiSummary)
	}
	if gotPath := uibridge.ExtractToolFilePath(multiTool, "/repo"); gotPath != "" {
		t.Fatalf("comma-joined multi-file summary must not return single preview path, got %q", gotPath)
	}
}
