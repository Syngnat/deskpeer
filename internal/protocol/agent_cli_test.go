package protocol

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestAgentMessageCatalogAndStreamRoundTrip(t *testing.T) {
	toolOK := true
	toolFail := false

	cases := []struct {
		name string
		msg  AgentMessage
	}{
		{
			name: "catalog_request",
			msg: AgentMessage{
				Type:      AgentMsgCatalog,
				RequestID: "req-1",
			},
		},
		{
			name: "catalog_request_refresh",
			msg: AgentMessage{
				Type:      AgentMsgCatalog,
				RequestID: "req-1-refresh",
				Refresh:   true,
			},
		},
		{
			name: "add_root",
			msg: AgentMessage{
				Type:      AgentMsgAddRoot,
				RequestID: "req-add-root",
				Cwd:       "/Users/alice/Workspace/new-proj",
			},
		},
		{
			name: "catalog_response",
			msg: AgentMessage{
				Type:      AgentMsgCatalog,
				RequestID: "req-1",
				Catalog: &AgentCatalog{
					Agents: []AgentDescriptor{
						{
							ID:             "agy",
							Name:           "Antigravity CLI",
							Kind:           "builtin",
							Version:        "0.2.1",
							Available:      true,
							SupportsStream: true,
							SupportsPty:    true,
							Modes:          []string{"accept-edits", "plan", "auto"},
							DefaultMode:    "accept-edits",
							Models: []AgentModelOption{
								{
									ID:               "gemini-4-neon",
									Label:            "Gemini 4 Neon",
									SupportedEfforts: []string{"low", "medium", "high", "xhigh"},
									DefaultEffort:    "high",
								},
							},
							DefaultModel:     "gemini-4-neon",
							ReasoningEfforts: []string{"none", "low", "medium", "high", "xhigh", "max"},
							DefaultEffort:    "high",
						},
						{
							ID:             "codex",
							Name:           "OpenAI Codex CLI",
							Kind:           "codex",
							Available:      true,
							Disabled:       true,
							StatusReason:   "Disabled in host settings",
							SupportsStream: true,
							SupportsPty:    true,
						},
					},
					AllowedRoots:   []string{"/Users/alice/Workspace"},
					DefaultAgentID: "agy",
					DefaultCwd:     "/Users/alice/Workspace/deskpeer",
					RecentSessions: []AgentHistoryItem{
						{
							AgentID:        "agy",
							Cwd:            "/Users/alice/Workspace/deskpeer",
							ConversationID: "conv-123",
							Title:          "Fix terminal scroll",
							UpdatedAt:      1765000000,
							Source:         "deskpeer",
						},
					},
					DiscoveredWorkspaces: []AgentDiscoveredWorkspace{
						{
							Path:         "/Users/alice/Workspace/deskpeer",
							AgentIDs:     []string{"claude", "codex"},
							Allowed:      true,
							SessionCount: 4,
							LastUsedAt:   1765000000,
						},
					},
					CanManageRoots: true,
				},
			},
		},
		{
			name: "list_dirs_and_dirs",
			msg: AgentMessage{
				Type:      AgentMsgDirs,
				RequestID: "req-dirs",
				Cwd:       "/Users/alice/Workspace",
				Dirs: []AgentDirEntry{
					{Name: "deskpeer", Path: "/Users/alice/Workspace/deskpeer", HasChildren: true},
					{Name: "notes", Path: "/Users/alice/Workspace/notes", HasChildren: false},
				},
			},
		},
		{
			name: "run",
			msg: AgentMessage{
				Type:            AgentMsgRun,
				RequestID:       "req-run",
				RunID:           "run-1",
				AgentID:         "codex",
				Cwd:             "/Users/alice/Workspace/deskpeer",
				Prompt:          "list tests",
				ConversationID:  "conv-123",
				Mode:            "plan",
				Model:           "o4-mini",
				ReasoningEffort: "high",
			},
		},
		{
			name: "event_tool_end_true",
			msg: AgentMessage{
				Type:  AgentMsgEvent,
				RunID: "run-1",
				Event: &AgentStreamEvent{
					Kind:           AgentEventToolEnd,
					ConversationID: "conv-123",
					Model:          "claude-sonnet",
					ToolID:         "tool-7",
					ToolName:       "run_command",
					ToolSummary:    "go test ./...",
					ToolOutput:     "ok syngnat.top/deskpeer/internal/protocol",
					ToolSuccess:    &toolOK,
					DurationMs:     412,
					InputTokens:    120,
					OutputTokens:   45,
				},
			},
		},
		{
			name: "event_tool_end_false",
			msg: AgentMessage{
				Type:  AgentMsgEvent,
				RunID: "run-1",
				Event: &AgentStreamEvent{
					Kind:        AgentEventToolEnd,
					ToolID:      "tool-8",
					ToolName:    "edit_file",
					ToolSuccess: &toolFail,
					ExitCode:    1,
					Error:       "target mismatch",
				},
			},
		},
		{
			name: "history",
			msg: AgentMessage{
				Type:      AgentMsgHistory,
				RequestID: "req-h",
				Sessions: []AgentHistoryItem{
					{AgentID: "claude", Cwd: "/repo", ConversationID: "c-1", Title: "Refactor", UpdatedAt: 1765001111},
				},
			},
		},
		{
			name: "pty_open_resize_exit",
			msg: AgentMessage{
				Type:           AgentMsgPtyOpen,
				AgentID:        "agy",
				Cwd:            "/repo",
				ConversationID: "conv-123",
				Cols:           120,
				Rows:           40,
			},
		},
		{
			name: "pty_resize",
			msg: AgentMessage{
				Type: AgentMsgPtyResize,
				Cols: 100,
				Rows: 30,
			},
		},
		{
			name: "pty_exit",
			msg: AgentMessage{
				Type:     AgentMsgPtyExit,
				ExitCode: 130,
			},
		},
		{
			name: "error",
			msg: AgentMessage{
				Type:      AgentMsgError,
				RequestID: "req-err",
				RunID:     "run-1",
				Error:     "workspace outside allowed roots",
				ErrorCode: string(ErrorCodeAgentCLI),
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wire, err := MarshalAgentMessage(tc.msg)
			if err != nil {
				t.Fatalf("MarshalAgentMessage failed: %v", err)
			}
			got, err := UnmarshalAgentMessage(wire)
			if err != nil {
				t.Fatalf("UnmarshalAgentMessage failed: %v", err)
			}
			if got.Type != tc.msg.Type {
				t.Fatalf("type = %q, want %q", got.Type, tc.msg.Type)
			}
			// Verify explicit false ToolSuccess survives JSON round-trip.
			if tc.msg.Event != nil && tc.msg.Event.ToolSuccess != nil {
				if got.Event == nil || got.Event.ToolSuccess == nil {
					t.Fatalf("ToolSuccess was lost on round-trip: %s", wire)
				}
				if *got.Event.ToolSuccess != *tc.msg.Event.ToolSuccess {
					t.Fatalf("ToolSuccess = %v, want %v", *got.Event.ToolSuccess, *tc.msg.Event.ToolSuccess)
				}
			}
		})
	}
}

func TestAgentMessageJSONFieldNamesContract(t *testing.T) {
	toolSuccess := false
	msg := AgentMessage{
		Type:           AgentMsgEvent,
		RequestID:      "r1",
		RunID:          "run1",
		AgentID:        "agy",
		Cwd:            "/work",
		Prompt:         "hi",
		ConversationID: "conv1",
		Mode:           "plan",
		Model:          "m1",
		Refresh:        true,
		Catalog: &AgentCatalog{
			Agents: []AgentDescriptor{
				{
					ID:             "agy",
					Name:           "Antigravity",
					Kind:           "builtin",
					Version:        "1.0",
					Available:      true,
					Disabled:       true,
					StatusReason:   "Disabled in host settings",
					SupportsStream: true,
					SupportsPty:    true,
					Modes:          []string{"plan"},
					DefaultMode:    "plan",
				},
			},
			AllowedRoots:   []string{"/work"},
			DefaultAgentID: "agy",
			DefaultCwd:     "/work",
			RecentSessions: []AgentHistoryItem{
				{AgentID: "agy", Cwd: "/work", ConversationID: "conv1", Title: "T", UpdatedAt: 42, Source: "native"},
			},
			DiscoveredWorkspaces: []AgentDiscoveredWorkspace{
				{Path: "/work", AgentIDs: []string{"claude"}, Allowed: true, SessionCount: 2, LastUsedAt: 42},
			},
			CanManageRoots: true,
		},
		Dirs: []AgentDirEntry{
			{Name: "sub", Path: "/work/sub", HasChildren: true},
		},
		Event: &AgentStreamEvent{
			Kind:           AgentEventTurnDone,
			Text:           "done",
			ConversationID: "conv1",
			Model:          "m1",
			ToolID:         "t1",
			ToolName:       "bash",
			ToolSummary:    "ls",
			ToolOutput:     "ok",
			ToolSuccess:    &toolSuccess,
			Status:         "completed",
			DurationMs:     123,
			InputTokens:    10,
			OutputTokens:   20,
			ExitCode:       2,
			Error:          "none",
		},
		Sessions: []AgentHistoryItem{
			{AgentID: "agy", Cwd: "/work", ConversationID: "conv1", Title: "T", UpdatedAt: 42},
		},
		Data:      EncodeAgentPtyData([]byte("abc")),
		Cols:      80,
		Rows:      24,
		ExitCode:  3,
		Error:     "err",
		ErrorCode: "code",
	}

	raw, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	var top map[string]any
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatal(err)
	}

	for _, key := range []string{
		"type", "request_id", "run_id", "agent_id", "cwd", "prompt",
		"conversation_id", "mode", "model", "refresh", "catalog", "dirs", "event",
		"sessions", "data", "cols", "rows", "exit_code", "error", "error_code",
	} {
		if _, ok := top[key]; !ok {
			t.Fatalf("missing top-level JSON key %q in %s", key, raw)
		}
	}

	evMap := top["event"].(map[string]any)
	for _, key := range []string{
		"kind", "text", "conversation_id", "model", "tool_id", "tool_name",
		"tool_summary", "tool_output", "tool_success", "status", "duration_ms",
		"input_tokens", "output_tokens", "exit_code", "error",
	} {
		if _, ok := evMap[key]; !ok {
			t.Fatalf("missing event JSON key %q in %s", key, raw)
		}
	}

	catMap := top["catalog"].(map[string]any)
	for _, key := range []string{
		"agents", "allowed_roots", "default_agent_id", "default_cwd",
		"recent_sessions", "discovered_workspaces", "can_manage_roots",
	} {
		if _, ok := catMap[key]; !ok {
			t.Fatalf("missing catalog JSON key %q in %s", key, raw)
		}
	}

	agentMap := catMap["agents"].([]any)[0].(map[string]any)
	for _, key := range []string{
		"id", "name", "kind", "version", "available", "disabled", "status_reason",
		"supports_stream", "supports_pty", "modes", "default_mode",
	} {
		if _, ok := agentMap[key]; !ok {
			t.Fatalf("missing descriptor JSON key %q in %s", key, raw)
		}
	}

	wsMap := catMap["discovered_workspaces"].([]any)[0].(map[string]any)
	for _, key := range []string{"path", "agent_ids", "allowed", "session_count", "last_used_at"} {
		if _, ok := wsMap[key]; !ok {
			t.Fatalf("missing discovered workspace JSON key %q in %s", key, raw)
		}
	}

	histMap := catMap["recent_sessions"].([]any)[0].(map[string]any)
	if _, ok := histMap["source"]; !ok {
		t.Fatalf("missing history item JSON key \"source\" in %s", raw)
	}

	// Backward compatibility: older host payloads omitting "disabled" decode with Disabled=false.
	var legacyDesc AgentDescriptor
	if err := json.Unmarshal([]byte(`{"id":"claude","name":"Claude","available":true,"supports_stream":true,"supports_pty":true}`), &legacyDesc); err != nil {
		t.Fatalf("legacy descriptor decode failed: %v", err)
	}
	if legacyDesc.Disabled || legacyDesc.StatusReason != "" || !legacyDesc.Available {
		t.Fatalf("unexpected legacy descriptor defaults: %+v", legacyDesc)
	}
}

func TestAgentPtyDataEncodingAndFrameLimit(t *testing.T) {
	raw := []byte("\x1b[?1049h\x1b[32magent tui\x1b[0m\r\n")
	encoded := EncodeAgentPtyData(raw)
	got, err := DecodeAgentPtyData(encoded)
	if err != nil {
		t.Fatalf("DecodeAgentPtyData failed: %v", err)
	}
	if !bytes.Equal(got, raw) {
		t.Fatalf("decoded = %q, want %q", got, raw)
	}

	// Maximum allowed raw PTY chunk must fit strictly inside AgentMaxMessageBytes (< 64 KiB).
	maxRaw := bytes.Repeat([]byte("A"), AgentMaxPtyChunk)
	maxMsg := AgentMessage{
		Type:    AgentMsgPtyOutput,
		AgentID: "agy",
		Data:    EncodeAgentPtyData(maxRaw),
	}
	wire, err := MarshalAgentMessage(maxMsg)
	if err != nil {
		t.Fatalf("max-chunk MarshalAgentMessage failed: %v", err)
	}
	if len(wire) > AgentMaxMessageBytes || len(wire) >= 64*1024 {
		t.Fatalf("wire frame size %d exceeds safe limit %d (< 64 KiB)", len(wire), AgentMaxMessageBytes)
	}

	// Oversized PTY chunk must be rejected.
	tooBig := EncodeAgentPtyData(make([]byte, AgentMaxPtyChunk+1))
	if _, err := DecodeAgentPtyData(tooBig); err == nil {
		t.Fatal("expected error decoding oversized agent pty chunk")
	}
	if err := ValidateAgentMessage(AgentMessage{Type: AgentMsgPtyInput, Data: tooBig}); err == nil {
		t.Fatal("expected ValidateAgentMessage error for oversized pty_input")
	}

	// Invalid base64 must be rejected.
	if _, err := DecodeAgentPtyData("!!!not-base64!!!"); err == nil {
		t.Fatal("expected error for invalid base64")
	}
}

func TestValidateAgentMessageRejectsInvalidPayloads(t *testing.T) {
	invalid := []struct {
		name string
		msg  AgentMessage
	}{
		{name: "unknown_type", msg: AgentMessage{Type: "shell"}},
		{name: "add_root_missing_cwd", msg: AgentMessage{Type: AgentMsgAddRoot}},
		{name: "run_missing_agent", msg: AgentMessage{Type: AgentMsgRun, Prompt: "hi"}},
		{name: "run_missing_prompt", msg: AgentMessage{Type: AgentMsgRun, AgentID: "agy"}},
		{name: "event_nil", msg: AgentMessage{Type: AgentMsgEvent}},
		{name: "event_bad_kind", msg: AgentMessage{Type: AgentMsgEvent, Event: &AgentStreamEvent{Kind: "bogus"}}},
		{name: "pty_open_missing_agent", msg: AgentMessage{Type: AgentMsgPtyOpen}},
		{name: "pty_resize_zero", msg: AgentMessage{Type: AgentMsgPtyResize, Cols: 0, Rows: 24}},
		{name: "pty_negative_cols", msg: AgentMessage{Type: AgentMsgPtyOpen, AgentID: "agy", Cols: -1}},
		{name: "oversized_prompt", msg: AgentMessage{Type: AgentMsgRun, AgentID: "agy", Prompt: strings.Repeat("x", AgentMaxMessageBytes+1)}},
	}

	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateAgentMessage(tc.msg); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}

	// Frame size enforcement on Marshal/Unmarshal.
	almostMax := AgentMessage{
		Type:    AgentMsgRun,
		AgentID: "agy",
		Prompt:  strings.Repeat("x", AgentMaxMessageBytes-10),
	}
	if _, err := MarshalAgentMessage(almostMax); err == nil {
		t.Fatal("expected MarshalAgentMessage to reject serialized frame > AgentMaxMessageBytes")
	}
	if _, err := UnmarshalAgentMessage(make([]byte, AgentMaxMessageBytes+1)); err == nil {
		t.Fatal("expected UnmarshalAgentMessage to reject oversized frame")
	}
	if _, err := UnmarshalAgentMessage(nil); err == nil {
		t.Fatal("expected UnmarshalAgentMessage to reject empty frame")
	}
}

func TestAgentProtocolBaselineAdditions(t *testing.T) {
	if NormalizeSessionKind("agent") != SessionKindAgent {
		t.Fatalf("NormalizeSessionKind(agent) != %q", SessionKindAgent)
	}
	if NormalizeSessionKind("AGENT") != SessionKindAgent {
		t.Fatalf("NormalizeSessionKind(AGENT) != %q", SessionKindAgent)
	}
	if NormalizeSessionKind("") != SessionKindDesktop {
		t.Fatalf("NormalizeSessionKind(empty) != %q", SessionKindDesktop)
	}

	perms := AgentOnlyPermissions()
	if !perms.AgentCLI || perms.Screen || perms.Mouse || perms.Keyboard ||
		perms.Clipboard || perms.ClipboardFiles || perms.Files ||
		perms.AudioSystem || perms.AudioMic || perms.Terminal {
		t.Fatalf("AgentOnlyPermissions leaked non-agent permission: %+v", perms)
	}
}

func TestAgentAttachmentUploadMessagesRoundTripAndValidation(t *testing.T) {
	chunk := bytes.Repeat([]byte{0x89, 'P', 'N', 'G'}, AgentMaxUploadChunk/4)
	valid := []AgentMessage{
		{
			Type:      AgentMsgUploadStart,
			RequestID: "req-up-1",
			UploadID:  "up-1",
			Cwd:       "/work/repo",
			FileName:  "screenshot.png",
			MimeType:  "image/png",
			Size:      int64(len(chunk)),
		},
		{
			Type:     AgentMsgUploadChunk,
			UploadID: "up-1",
			Offset:   0,
			Data:     EncodeAgentUploadData(chunk),
		},
		{
			Type:      AgentMsgUploadFinish,
			RequestID: "req-fin-1",
			UploadID:  "up-1",
			Sha256:    "0123456789abcdef",
		},
		{
			Type:      AgentMsgUploadAck,
			RequestID: "req-fin-1",
			UploadID:  "up-1",
			Attachment: &AgentAttachment{
				ID:       "up-1",
				Name:     "screenshot.png",
				MimeType: "image/png",
				Size:     int64(len(chunk)),
				IsImage:  true,
				RelPath:  ".deskpeer-attachments/up-1_screenshot.png",
			},
		},
		{
			Type:     AgentMsgUploadCancel,
			UploadID: "up-1",
		},
		{
			Type:          AgentMsgRun,
			RunID:         "run-att-only",
			AgentID:       "codex",
			Cwd:           "/work/repo",
			AttachmentIDs: []string{"up-1"},
		},
	}

	for _, msg := range valid {
		wire, err := MarshalAgentMessage(msg)
		if err != nil {
			t.Fatalf("MarshalAgentMessage(%s) failed: %v", msg.Type, err)
		}
		if len(wire) >= 64*1024 || len(wire) > AgentMaxMessageBytes {
			t.Fatalf("wire size %d exceeds safe limit for %s", len(wire), msg.Type)
		}
		got, err := UnmarshalAgentMessage(wire)
		if err != nil {
			t.Fatalf("UnmarshalAgentMessage(%s) failed: %v", msg.Type, err)
		}
		if got.Type != msg.Type {
			t.Fatalf("got type %q, want %q", got.Type, msg.Type)
		}
	}

	invalid := []AgentMessage{
		{Type: AgentMsgUploadStart, FileName: "a.png"},
		{Type: AgentMsgUploadStart, UploadID: "u1"},
		{Type: AgentMsgUploadStart, UploadID: "u1", FileName: "a.png", Size: AgentMaxAttachmentBytes + 1},
		{Type: AgentMsgUploadChunk, UploadID: "u1", Data: EncodeAgentUploadData(make([]byte, AgentMaxUploadChunk+1))},
		{Type: AgentMsgUploadFinish},
		{Type: AgentMsgUploadAck, UploadID: "u1"},
		{Type: AgentMsgRun, AgentID: "codex", AttachmentIDs: []string{"1", "2", "3", "4", "5", "6", "7", "8", "9"}},
	}
	for i, msg := range invalid {
		if err := ValidateAgentMessage(msg); err == nil {
			t.Fatalf("invalid case %d (%s) unexpectedly passed validation", i, msg.Type)
		}
	}
}

func TestAgentHistoryLoadMessagesRoundTripAndValidation(t *testing.T) {
	valid := []AgentMessage{
		{
			Type:           AgentMsgHistoryLoad,
			RequestID:      "req-hl-1",
			AgentID:        "agy",
			Cwd:            "/work/deskpeer",
			ConversationID: "b659fc32-debe-49d6-8224-c9370d6d9068",
			Limit:          40,
		},
		{
			Type:           AgentMsgHistoryMessages,
			RequestID:      "req-hl-1",
			Refresh:        true,
			AgentID:        "agy",
			Cwd:            "/work/deskpeer",
			ConversationID: "b659fc32-debe-49d6-8224-c9370d6d9068",
			HasMore:        true,
			TotalMessages:  12,
			InProgress:     true,
			Messages: []AgentHistoryMessage{
				{
					Role:      "user",
					Text:      "Pull code and install deskpeer",
					Timestamp: 1797221900,
				},
				{
					Role:       "assistant",
					Text:       "Pulled latest main and installed DeskPeer.",
					Thinking:   "Checking git status first.",
					Model:      "gemini-4",
					Timestamp:  1797221950,
					InProgress: true,
					Tools: []AgentHistoryToolItem{
						{Name: "run_command", Summary: "git pull", Status: "running"},
					},
				},
			},
		},
	}

	for _, msg := range valid {
		wire, err := MarshalAgentMessage(msg)
		if err != nil {
			t.Fatalf("MarshalAgentMessage(%s) failed: %v", msg.Type, err)
		}
		got, err := UnmarshalAgentMessage(wire)
		if err != nil {
			t.Fatalf("UnmarshalAgentMessage(%s) failed: %v", msg.Type, err)
		}
		if got.Type != msg.Type || got.ConversationID != msg.ConversationID {
			t.Fatalf("round-trip mismatch: got %+v, want %+v", got, msg)
		}
		if msg.Type == AgentMsgHistoryMessages {
			if len(got.Messages) != 2 || !got.HasMore || got.TotalMessages != 12 || !got.InProgress || !got.Refresh {
				t.Fatalf("history_messages fields mismatch: %+v", got)
			}
			if !got.Messages[1].InProgress || len(got.Messages[1].Tools) != 1 || got.Messages[1].Tools[0].Name != "run_command" || got.Messages[1].Tools[0].Status != "running" {
				t.Fatalf("history tool mismatch: %+v", got.Messages[1])
			}
		}
	}

	invalid := []AgentMessage{
		{Type: AgentMsgHistoryLoad, RequestID: "missing-conv"},
		{Type: AgentMsgHistoryMessages, TotalMessages: -1},
	}
	for i, msg := range invalid {
		if err := ValidateAgentMessage(msg); err == nil {
			t.Fatalf("invalid history_load case %d unexpectedly passed validation", i)
		}
	}
}

func TestAgentHistoryItemArchivedJSONCompatibility(t *testing.T) {
	var legacy AgentHistoryItem
	if err := json.Unmarshal([]byte(`{"agent_id":"codex","cwd":"/work","conversation_id":"old"}`), &legacy); err != nil {
		t.Fatalf("decode legacy history item: %v", err)
	}
	if legacy.Archived {
		t.Fatalf("legacy history item defaulted Archived=true: %+v", legacy)
	}

	archivedWire, err := MarshalAgentMessage(AgentMessage{
		Type: AgentMsgHistory,
		Sessions: []AgentHistoryItem{{
			AgentID:        "codex",
			Cwd:            "/work",
			ConversationID: "archived-1",
			Archived:       true,
		}},
	})
	if err != nil {
		t.Fatalf("marshal archived history: %v", err)
	}
	if !strings.Contains(string(archivedWire), `"archived":true`) {
		t.Fatalf("archived=true missing from wire payload: %s", archivedWire)
	}
	decoded, err := UnmarshalAgentMessage(archivedWire)
	if err != nil {
		t.Fatalf("unmarshal archived history: %v", err)
	}
	if len(decoded.Sessions) != 1 || !decoded.Sessions[0].Archived {
		t.Fatalf("decoded archived history = %+v", decoded.Sessions)
	}

	activeWire, err := MarshalAgentMessage(AgentMessage{
		Type: AgentMsgHistory,
		Sessions: []AgentHistoryItem{{
			AgentID:        "codex",
			Cwd:            "/work",
			ConversationID: "active-1",
		}},
	})
	if err != nil {
		t.Fatalf("marshal active history: %v", err)
	}
	if strings.Contains(string(activeWire), `"archived"`) {
		t.Fatalf("archived=false should be omitted from wire payload: %s", activeWire)
	}
}

func TestAgentHistoryMessageTotalToolsWireAndValidation(t *testing.T) {
	wire, err := MarshalAgentMessage(AgentMessage{
		Type: AgentMsgHistoryMessages,
		Messages: []AgentHistoryMessage{
			{
				Role: "user",
				Text: "run checks",
			},
			{
				Role:       "assistant",
				Text:       "done",
				TotalTools: 105,
				Tools: []AgentHistoryToolItem{
					{Name: "shell", Summary: "go test ./...", Status: "success"},
				},
			},
		},
		TotalMessages: 2,
	})
	if err != nil {
		t.Fatalf("MarshalAgentMessage with TotalTools: %v", err)
	}
	if !strings.Contains(string(wire), `"total_tools":105`) {
		t.Fatalf("expected total_tools=105 in wire JSON: %s", wire)
	}
	// User message with TotalTools==0 should omit total_tools via omitempty.
	decoded, err := UnmarshalAgentMessage(wire)
	if err != nil {
		t.Fatalf("UnmarshalAgentMessage: %v", err)
	}
	if len(decoded.Messages) != 2 || decoded.Messages[0].TotalTools != 0 || decoded.Messages[1].TotalTools != 105 {
		t.Fatalf("unexpected decoded Messages: %+v", decoded.Messages)
	}

	// Negative TotalTools must fail validation.
	if err := ValidateAgentMessage(AgentMessage{
		Type: AgentMsgHistoryMessages,
		Messages: []AgentHistoryMessage{
			{Role: "assistant", TotalTools: -1},
		},
	}); err == nil {
		t.Fatal("expected negative TotalTools to fail ValidateAgentMessage")
	}
}
