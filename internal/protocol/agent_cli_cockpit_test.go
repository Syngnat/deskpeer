package protocol

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestAgentCockpitMessagesRoundTripAndFrameLimits(t *testing.T) {
	chunk := bytes.Repeat([]byte{0xFF, 0xD8, 0xFF, 0xE0}, AgentMaxArtifactChunk/4)
	cases := []AgentMessage{
		{Type: AgentMsgGitDiff, RequestID: "r-diff", Cwd: "/repo", Path: "main.go", CheckpointID: "cp-1"},
		{
			Type:      AgentMsgGitDiffResult,
			RequestID: "r-diff",
			Cwd:       "/repo",
			GitDiff: &AgentGitDiff{
				IsGitRepo:      true,
				Branch:         "main",
				HeadSHA:        "abc1234",
				TotalFiles:     1,
				TotalAdditions: 2,
				TotalDeletions: 1,
				Files: []AgentGitFileDiff{
					{
						Path:      "main.go",
						Status:    "M",
						Additions: 2,
						Deletions: 1,
						Hunks: []AgentGitDiffHunk{
							{
								Header:   "@@ -1,3 +1,4 @@",
								OldStart: 1,
								OldLines: 3,
								NewStart: 1,
								NewLines: 4,
								Lines:    []string{" package main", "-old", "+new1", "+new2"},
							},
						},
					},
				},
			},
		},
		{Type: AgentMsgGitRevertFile, RequestID: "r-rev", Cwd: "/repo", Path: "main.go", CheckpointID: "cp-1"},
		{Type: AgentMsgGitRevertResult, RequestID: "r-rev", Cwd: "/repo", Path: "main.go", OK: true, Message: "reverted"},
		{Type: AgentMsgReadFile, RequestID: "r-read", Cwd: "/repo", Path: "main.go", StartLine: 10, MaxLines: 80},
		{
			Type:      AgentMsgFilePreview,
			RequestID: "r-read",
			Cwd:       "/repo",
			FilePreview: &AgentFilePreview{
				Path:       "main.go",
				Content:    "package main\nfunc main() {}\n",
				StartLine:  1,
				EndLine:    2,
				TotalLines: 2,
				Size:       28,
				Language:   "go",
			},
		},
		{Type: AgentMsgSearchFiles, RequestID: "r-search", Cwd: "/repo", Query: "agent", Limit: 25},
		{
			Type:      AgentMsgSearchFilesResult,
			RequestID: "r-search",
			Cwd:       "/repo",
			Query:     "agent",
			Files: []AgentFileMatch{
				{Path: "internal/protocol/agent_cli.go", Name: "agent_cli.go", Size: 16000, Score: 95},
			},
		},
		{Type: AgentMsgHostSnapshot, RequestID: "r-snap", Cwd: "/repo", MonitorID: 0, MaxWidth: 1280},
		{Type: AgentMsgDownloadArtifact, RequestID: "r-dl", Cwd: "/repo", Path: "out/chart.png"},
		{Type: AgentMsgDownloadArtifact, RequestID: "r-dl2", Cwd: "/repo", ArtifactID: "art-1"},
		{
			Type:       AgentMsgArtifactMeta,
			RequestID:  "r-snap",
			ArtifactID: "art-1",
			Artifact: &AgentArtifact{
				ID:           "art-1",
				Name:         "snapshot.jpg",
				MimeType:     "image/jpeg",
				Size:         int64(len(chunk)),
				Sha256:       "deadbeef",
				IsImage:      true,
				RelPath:      ".deskpeer-attachments/snap_snapshot.jpg",
				Kind:         "snapshot",
				Width:        1280,
				Height:       720,
				AttachmentID: "snap-1",
			},
			Attachment: &AgentAttachment{
				ID:       "snap-1",
				Name:     "snapshot.jpg",
				MimeType: "image/jpeg",
				Size:     int64(len(chunk)),
				IsImage:  true,
				RelPath:  ".deskpeer-attachments/snap_snapshot.jpg",
			},
		},
		{
			Type:       AgentMsgArtifactChunk,
			RequestID:  "r-snap",
			ArtifactID: "art-1",
			Offset:     0,
			Data:       EncodeAgentArtifactData(chunk),
		},
		{Type: AgentMsgArtifactDone, RequestID: "r-snap", ArtifactID: "art-1", Sha256: "deadbeef", Size: int64(len(chunk))},
		{
			Type:   AgentMsgEvent,
			RunID:  "run-1",
			TaskID: "run-1",
			Seq:    5,
			Event: &AgentStreamEvent{
				Kind: AgentEventApprovalRequest,
				Seq:  5,
				Approval: &AgentApprovalRequest{
					ID:        "apr-1",
					Action:    "run_command",
					Title:     "Force push to main",
					Detail:    "git push --force origin main",
					Risk:      AgentRiskHigh,
					Reason:    "force_push",
					ExpiresAt: 1765000600,
				},
			},
		},
		{
			Type:   AgentMsgEvent,
			RunID:  "run-1",
			TaskID: "run-1",
			Seq:    6,
			Event: &AgentStreamEvent{
				Kind: AgentEventApprovalResolved,
				Seq:  6,
				Approval: &AgentApprovalRequest{
					ID:       "apr-1",
					Action:   "run_command",
					Title:    "Force push to main",
					Decision: AgentApprovalAllowOnce,
				},
			},
		},
		{
			Type:       AgentMsgApprovalDecision,
			RequestID:  "r-apr",
			TaskID:     "run-1",
			RunID:      "run-1",
			ApprovalID: "apr-1",
			Decision:   AgentApprovalAllowOnce,
		},
		{
			Type:   AgentMsgEvent,
			RunID:  "run-1",
			TaskID: "run-1",
			Seq:    7,
			Event: &AgentStreamEvent{
				Kind:         AgentEventTurnDone,
				Seq:          7,
				Status:       "completed",
				CheckpointID: "cp-run-1",
				ChangedFiles: 2,
				Additions:    15,
				Deletions:    3,
				Artifacts: []AgentArtifact{
					{ID: "out-1", Name: "report.png", MimeType: "image/png", IsImage: true, RelPath: "report.png", Kind: "output"},
				},
				EscalateHint: &AgentEscalateHint{
					Target: AgentEscalateDesktop,
					Cwd:    "/repo",
					Reason: "OAuth browser sign-in required",
				},
			},
		},
		{Type: AgentMsgRollbackCheckpoint, RequestID: "r-rb", Cwd: "/repo", CheckpointID: "cp-run-1"},
		{
			Type:          AgentMsgRollbackResult,
			RequestID:     "r-rb",
			Cwd:           "/repo",
			CheckpointID:  "cp-run-1",
			OK:            true,
			RestoredFiles: []string{"main.go"},
			RemovedFiles:  []string{"new.go"},
			Message:       "rolled back",
		},
		{Type: AgentMsgTaskList, RequestID: "r-tl"},
		{
			Type:      AgentMsgTaskListResult,
			RequestID: "r-tl",
			Tasks: []AgentTaskSummary{
				{
					TaskID:         "task-1",
					RunID:          "task-1",
					AgentID:        "codex",
					AgentName:      "Codex",
					Cwd:            "/repo",
					ConversationID: "conv-1",
					Title:          "Fix tests",
					Status:         AgentTaskStatusRunning,
					Mode:           "accept-edits",
					ApprovalPolicy: AgentApprovalPolicyBalanced,
					ChangedFiles:   1,
					CheckpointID:   "cp-task-1",
					LastSeq:        12,
					CreatedAt:      1765000000,
					UpdatedAt:      1765000010,
				},
			},
		},
		{Type: AgentMsgTaskSubscribe, RequestID: "r-ts", TaskID: "task-1", SinceSeq: 4},
		{
			Type:      AgentMsgTaskSubscribed,
			RequestID: "r-ts",
			TaskID:    "task-1",
			LastSeq:   12,
			Truncated: false,
			Task: &AgentTaskSummary{
				TaskID:  "task-1",
				AgentID: "codex",
				Cwd:     "/repo",
				Status:  AgentTaskStatusRunning,
				LastSeq: 12,
			},
		},
		{Type: AgentMsgTaskCancel, RequestID: "r-tc", TaskID: "task-1"},
		{Type: AgentMsgTaskDelete, RequestID: "r-td", TaskID: "task-1"},
		{
			Type:   AgentMsgTaskUpdate,
			TaskID: "task-1",
			Task: &AgentTaskSummary{
				TaskID:  "task-1",
				AgentID: "codex",
				Cwd:     "/repo",
				Status:  AgentTaskStatusDone,
			},
		},
		{
			Type:           AgentMsgHandoff,
			RequestID:      "r-ho",
			AgentID:        "claude",
			SourceTaskID:   "task-1",
			SourceAgentID:  "codex",
			Cwd:            "/repo",
			Prompt:         "Continue fixing failing tests",
			ApprovalPolicy: AgentApprovalPolicyStrict,
		},
		{
			Type:      AgentMsgHandoffResult,
			RequestID: "r-ho",
			TaskID:    "task-2",
			RunID:     "task-2",
			AgentID:   "claude",
			Cwd:       "/repo",
			Prompt:    "Handoff summary",
			Task: &AgentTaskSummary{
				TaskID:  "task-2",
				AgentID: "claude",
				Cwd:     "/repo",
				Status:  AgentTaskStatusRunning,
			},
		},
		{
			Type:          AgentMsgCrossReview,
			RequestID:     "r-cr",
			Cwd:           "/repo",
			AgentID:       "claude",
			SourceAgentID: "codex",
			Prompt:        "Check concurrency",
		},
		{
			Type:      AgentMsgReviewResult,
			RequestID: "r-cr",
			Cwd:       "/repo",
			AgentID:   "claude",
			Review: &AgentReviewResult{
				ReviewerAgentID:   "claude",
				ReviewerAgentName: "Claude Code",
				Summary:           "1 high issue found",
				DurationMs:        2300,
				Findings: []AgentReviewFinding{
					{
						ID:         "f-1",
						Severity:   AgentReviewSeverityHigh,
						File:       "main.go",
						Line:       42,
						Title:      "Data race on map",
						Detail:     "map accessed without mutex",
						Suggestion: "guard with mu.Lock()",
					},
				},
			},
		},
		{
			Type:      AgentMsgHostBrowse,
			RequestID: "r-hb",
			Cwd:       "/repo",
			Path:      "/Users/alice/Desktop",
		},
		{
			Type:       AgentMsgHostBrowseResult,
			RequestID:  "r-hb",
			Cwd:        "/repo",
			Path:       "/Users/alice/Desktop",
			ParentPath: "/Users/alice",
			HostRoots: []AgentHostRoot{
				{ID: "workspace", Label: "Workspace", Path: "/repo", Kind: "workspace"},
				{ID: "all_disks", Label: "All Disks", Path: "", Kind: "all"},
			},
			HostEntries: []AgentHostEntry{
				{Name: "notes", Path: "/Users/alice/Desktop/notes", IsDir: true, ModTime: 1765000001},
				{Name: "shot.png", Path: "/Users/alice/Desktop/shot.png", IsDir: false, Size: 2048, ModTime: 1765000002, IsImage: true},
			},
		},
		{
			Type:      AgentMsgAttachHostFile,
			RequestID: "r-ahf",
			UploadID:  "up-host-1",
			Cwd:       "/repo",
			Path:      "/Users/alice/Desktop/shot.png",
		},
	}

	if _, err := MarshalAgentMessage(AgentMessage{Type: AgentMsgAttachHostFile, RequestID: "r-bad"}); err == nil {
		t.Fatal("expected attach_host_file with empty path to fail validation")
	}

	for _, msg := range cases {
		wire, err := MarshalAgentMessage(msg)
		if err != nil {
			t.Fatalf("MarshalAgentMessage(%s) failed: %v", msg.Type, err)
		}
		if len(wire) >= 56*1024 {
			t.Fatalf("wire frame size %d exceeds 56 KiB safety cap for %s", len(wire), msg.Type)
		}
		got, err := UnmarshalAgentMessage(wire)
		if err != nil {
			t.Fatalf("UnmarshalAgentMessage(%s) failed: %v", msg.Type, err)
		}
		if got.Type != msg.Type {
			t.Fatalf("round-trip type = %q, want %q", got.Type, msg.Type)
		}
	}
}

func TestAgentCockpitValidationRejectsInvalidPayloads(t *testing.T) {
	invalid := []struct {
		name string
		msg  AgentMessage
	}{
		{name: "revert_missing_path", msg: AgentMessage{Type: AgentMsgGitRevertFile}},
		{name: "read_missing_path", msg: AgentMessage{Type: AgentMsgReadFile}},
		{name: "download_missing_target", msg: AgentMessage{Type: AgentMsgDownloadArtifact}},
		{name: "artifact_meta_missing_artifact", msg: AgentMessage{Type: AgentMsgArtifactMeta, ArtifactID: "a1"}},
		{name: "artifact_chunk_oversized", msg: AgentMessage{Type: AgentMsgArtifactChunk, ArtifactID: "a1", Data: EncodeAgentArtifactData(make([]byte, AgentMaxArtifactChunk+1))}},
		{name: "artifact_done_missing_id", msg: AgentMessage{Type: AgentMsgArtifactDone}},
		{name: "approval_decision_missing_id", msg: AgentMessage{Type: AgentMsgApprovalDecision, Decision: AgentApprovalAllowOnce}},
		{name: "approval_decision_bad_value", msg: AgentMessage{Type: AgentMsgApprovalDecision, ApprovalID: "ap1", Decision: "yolo"}},
		{name: "rollback_missing_checkpoint", msg: AgentMessage{Type: AgentMsgRollbackCheckpoint}},
		{name: "task_subscribe_missing_id", msg: AgentMessage{Type: AgentMsgTaskSubscribe}},
		{name: "task_cancel_missing_id", msg: AgentMessage{Type: AgentMsgTaskCancel}},
		{name: "task_delete_missing_id", msg: AgentMessage{Type: AgentMsgTaskDelete}},
		{name: "handoff_missing_agent", msg: AgentMessage{Type: AgentMsgHandoff}},
		{name: "run_bad_policy", msg: AgentMessage{Type: AgentMsgRun, AgentID: "codex", Prompt: "hi", ApprovalPolicy: "unsafe"}},
		{name: "approval_event_missing_payload", msg: AgentMessage{Type: AgentMsgEvent, Event: &AgentStreamEvent{Kind: AgentEventApprovalRequest}}},
		{name: "negative_seq", msg: AgentMessage{Type: AgentMsgTaskSubscribe, TaskID: "t1", SinceSeq: -1}},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateAgentMessage(tc.msg); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestEscalationInitialCwdRoundTrip(t *testing.T) {
	req := SessionRequestPayload{
		Mode:        SessionModeTrusted,
		SessionKind: SessionKindShell,
		InitialCwd:  "/Users/alice/Workspace/deskpeer",
	}
	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"initial_cwd":"/Users/alice/Workspace/deskpeer"`) {
		t.Fatalf("missing initial_cwd in %s", raw)
	}
	var decoded SessionRequestPayload
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.InitialCwd != req.InitialCwd {
		t.Fatalf("InitialCwd = %q, want %q", decoded.InitialCwd, req.InitialCwd)
	}

	termMsg := TerminalMessage{
		Type:      TerminalMsgOpen,
		RequestID: "term-1",
		Cwd:       "/Users/alice/Workspace/deskpeer",
		Cols:      100,
		Rows:      30,
	}
	if err := ValidateTerminalMessage(termMsg); err != nil {
		t.Fatalf("ValidateTerminalMessage failed: %v", err)
	}
	if err := ValidateTerminalMessage(TerminalMessage{Type: TerminalMsgOpen, Cwd: "bad\x00path"}); err == nil {
		t.Fatal("expected ValidateTerminalMessage to reject NUL in Cwd")
	}
}

func TestAgentInteractiveApprovalOptionsAndQuestionsValidation(t *testing.T) {
	valid := []AgentMessage{
		{
			Type:   AgentMsgEvent,
			RunID:  "r-int-1",
			TaskID: "r-int-1",
			Seq:    1,
			Event: &AgentStreamEvent{
				Kind: AgentEventApprovalRequest,
				Seq:  1,
				Approval: &AgentApprovalRequest{
					ID:       "apr-opts-1",
					Action:   "run_command",
					ToolName: "run_command",
					Title:    "Run shell command",
					Detail:   "sc.exe query DeskPeerService",
					Risk:     AgentRiskMedium,
					Options: []AgentApprovalOption{
						{ID: "opt-1", Label: "Yes, run command", Decision: AgentApprovalAllowOnce},
						{ID: "opt-2", Label: "Yes, allow in conversation", Decision: AgentApprovalAllowSession},
						{ID: "opt-3", Label: "Yes, always allow (Persist)", Decision: AgentApprovalAllowAlways},
						{ID: "opt-4", Label: "No, cancel", Decision: AgentApprovalDeny},
					},
				},
			},
		},
		{
			Type:       AgentMsgApprovalDecision,
			RequestID:  "req-ap-1",
			TaskID:     "r-int-1",
			RunID:      "r-int-1",
			ApprovalID: "apr-opts-1",
			Decision:   AgentApprovalAllowAlways,
			OptionID:   "opt-3",
		},
		{
			Type:   AgentMsgEvent,
			RunID:  "r-int-1",
			TaskID: "r-int-1",
			Seq:    2,
			Event: &AgentStreamEvent{
				Kind: AgentEventQuestionRequest,
				Seq:  2,
				Question: &AgentQuestionRequest{
					ID:      "q-1",
					Title:   "Choose deployment target",
					Message: "Select target environment",
					Questions: []AgentQuestionItem{
						{
							ID:         "env",
							Header:     "Target",
							Question:   "Which environment?",
							AllowOther: true,
							Options: []AgentQuestionChoice{
								{ID: "staging", Label: "Staging", Recommended: true},
								{ID: "prod", Label: "Production", Description: "Live traffic"},
							},
						},
						{
							ID:          "checks",
							Header:      "Checks",
							Question:    "Run extra checks?",
							MultiSelect: true,
							Options: []AgentQuestionChoice{
								{ID: "lint", Label: "Lint"},
								{ID: "race", Label: "Race detector"},
							},
						},
					},
				},
			},
		},
		{
			Type:       AgentMsgQuestionAnswer,
			RequestID:  "req-q-1",
			TaskID:     "r-int-1",
			RunID:      "r-int-1",
			QuestionID: "q-1",
			Answers: []AgentQuestionAnswerItem{
				{QuestionID: "env", Selected: []string{"staging"}},
				{QuestionID: "checks", Selected: []string{"lint", "race"}, OtherText: "extra"},
			},
		},
		{
			Type:       AgentMsgQuestionAnswer,
			RequestID:  "req-q-cancel",
			TaskID:     "r-int-1",
			RunID:      "r-int-1",
			QuestionID: "q-1",
			Cancelled:  true,
		},
		{
			Type:   AgentMsgEvent,
			RunID:  "r-int-1",
			TaskID: "r-int-1",
			Seq:    3,
			Event: &AgentStreamEvent{
				Kind: AgentEventQuestionResolved,
				Seq:  3,
				Question: &AgentQuestionRequest{
					ID:     "q-1",
					Status: AgentQuestionStatusSubmitted,
					Answers: []AgentQuestionAnswerItem{
						{QuestionID: "env", Selected: []string{"staging"}},
					},
				},
			},
		},
		{
			Type:   AgentMsgTaskUpdate,
			TaskID: "r-int-1",
			Task: &AgentTaskSummary{
				TaskID:  "r-int-1",
				AgentID: "agy",
				Cwd:     "/repo",
				Status:  AgentTaskStatusAwaitingInput,
				PendingQuestion: &AgentQuestionRequest{
					ID: "q-1",
					Questions: []AgentQuestionItem{
						{ID: "env", Question: "Which environment?"},
					},
				},
			},
		},
	}

	for i, msg := range valid {
		raw, err := MarshalAgentMessage(msg)
		if err != nil {
			t.Fatalf("case %d (%s) marshal failed: %v", i, msg.Type, err)
		}
		got, err := UnmarshalAgentMessage(raw)
		if err != nil {
			t.Fatalf("case %d (%s) unmarshal failed: %v", i, msg.Type, err)
		}
		if got.Type != msg.Type {
			t.Fatalf("case %d type mismatch: %q != %q", i, got.Type, msg.Type)
		}
	}

	tooManyOpts := make([]AgentApprovalOption, AgentMaxApprovalOptions+1)
	for i := range tooManyOpts {
		tooManyOpts[i] = AgentApprovalOption{ID: "o", Label: "L"}
	}
	tooManyChoices := make([]AgentQuestionChoice, AgentMaxChoicesPerQuestion+1)
	for i := range tooManyChoices {
		tooManyChoices[i] = AgentQuestionChoice{ID: "c", Label: "C"}
	}

	invalid := []struct {
		name string
		msg  AgentMessage
	}{
		{
			name: "too_many_approval_options",
			msg: AgentMessage{
				Type: AgentMsgEvent,
				Event: &AgentStreamEvent{
					Kind: AgentEventApprovalRequest,
					Approval: &AgentApprovalRequest{
						ID: "a1", Action: "shell", Title: "Run", Options: tooManyOpts,
					},
				},
			},
		},
		{
			name: "question_event_nil_payload",
			msg:  AgentMessage{Type: AgentMsgEvent, Event: &AgentStreamEvent{Kind: AgentEventQuestionRequest}},
		},
		{
			name: "question_event_empty_questions",
			msg: AgentMessage{
				Type: AgentMsgEvent,
				Event: &AgentStreamEvent{
					Kind:     AgentEventQuestionRequest,
					Question: &AgentQuestionRequest{ID: "q1"},
				},
			},
		},
		{
			name: "question_event_too_many_choices",
			msg: AgentMessage{
				Type: AgentMsgEvent,
				Event: &AgentStreamEvent{
					Kind: AgentEventQuestionRequest,
					Question: &AgentQuestionRequest{
						ID: "q1",
						Questions: []AgentQuestionItem{
							{ID: "i1", Question: "Pick?", Options: tooManyChoices},
						},
					},
				},
			},
		},
		{
			name: "question_answer_missing_id",
			msg:  AgentMessage{Type: AgentMsgQuestionAnswer, Cancelled: true},
		},
		{
			name: "question_answer_empty_non_cancelled",
			msg:  AgentMessage{Type: AgentMsgQuestionAnswer, QuestionID: "q1"},
		},
		{
			name: "question_answer_missing_item_id",
			msg: AgentMessage{
				Type:       AgentMsgQuestionAnswer,
				QuestionID: "q1",
				Answers:    []AgentQuestionAnswerItem{{Selected: []string{"a"}}},
			},
		},
		{
			name: "question_answer_oversized_other",
			msg: AgentMessage{
				Type:       AgentMsgQuestionAnswer,
				QuestionID: "q1",
				Answers: []AgentQuestionAnswerItem{
					{QuestionID: "i1", OtherText: strings.Repeat("x", AgentMaxQuestionAnswerRunes+1)},
				},
			},
		},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateAgentMessage(tc.msg); err == nil {
				t.Fatalf("expected validation error for %s, got nil", tc.name)
			}
		})
	}
}
