package protocol

import (
	"encoding/json"
	"testing"
)

func TestAgentUpgradeWireMessagesRoundTripAndValidation(t *testing.T) {
	pin := true
	cases := []AgentMessage{
		{
			Type:         AgentMsgManageAgent,
			RequestID:    "m1",
			ManageAction: AgentManageUpsertCustom,
			ManagePayload: &AgentManagePayload{
				AgentID:    "my-acp",
				Name:       "My ACP",
				BinaryPath: "/usr/bin/my-acp",
				CustomMode: "acp",
				ACPArgs:    []string{"acp", "--stdio"},
			},
		},
		{
			Type:   AgentMsgGitStatusResult,
			Cwd:    "/repo",
			GitStatus: &AgentGitStatus{
				IsGitRepo:   true,
				Branch:      "main",
				HeadSHA:     "abc1234",
				StagedFiles: []string{"README.md"},
				Dirty:       true,
			},
		},
		{
			Type:          AgentMsgGitCommit,
			Cwd:           "/repo",
			CommitMessage: "feat: upgrade agent",
		},
		{
			Type:         AgentMsgGitCheckout,
			Cwd:          "/repo",
			Branch:       "feat/demo",
			CreateBranch: true,
		},
		{
			Type:     AgentMsgArenaRun,
			Cwd:      "/repo",
			Prompt:   "refactor module",
			AgentIDs: []string{"codex", "opencode"},
		},
		{
			Type: AgentMsgWorkspaceContextResult,
			WorkspaceContext: &AgentWorkspaceContext{
				Cwd:            "/repo",
				IsGitRepo:      true,
				Branch:         "main",
				MCPServerNames: []string{"deskpeer"},
				Skills:         []string{"deskpeer"},
			},
		},
		{
			Type:           AgentMsgSessionMetaUpdate,
			AgentID:        "codex",
			ConversationID: "conv-1",
			Pinned:         &pin,
			Title:          "Important Session",
		},
	}

	for _, msg := range cases {
		if err := ValidateAgentMessage(msg); err != nil {
			t.Fatalf("ValidateAgentMessage(%s): %v", msg.Type, err)
		}
		raw, err := json.Marshal(msg)
		if err != nil {
			t.Fatalf("marshal %s: %v", msg.Type, err)
		}
		var decoded AgentMessage
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatalf("unmarshal %s: %v", msg.Type, err)
		}
		if decoded.Type != msg.Type {
			t.Fatalf("round-trip type mismatch: got %q want %q", decoded.Type, msg.Type)
		}
	}

	// Verify ControlScreenshot round-trip with omitempty sparse JSON.
	rawShot, err := json.Marshal(ControlMessage{
		Type:      ControlScreenshotChunk,
		RequestID: "shot-1",
		Width:     1280,
		Height:    720,
		ChunkIdx:  0,
		ChunkCnt:  1,
		Data:      "AAAA",
	})
	if err != nil {
		t.Fatal(err)
	}
	var shot ControlMessage
	if err := json.Unmarshal(rawShot, &shot); err != nil || shot.Type != ControlScreenshotChunk || shot.Width != 1280 {
		t.Fatalf("ControlScreenshotChunk round-trip failed: %+v (%v)", shot, err)
	}

	invalidCases := []AgentMessage{
		{Type: AgentMsgManageAgent},
		{Type: AgentMsgGitCommit, Cwd: "/repo"},
		{Type: AgentMsgGitCheckout, Cwd: "/repo"},
		{Type: AgentMsgArenaRun, Cwd: "/repo", Prompt: "ok", AgentIDs: []string{"only-one"}},
		{Type: AgentMsgArenaRun, Cwd: "/repo", AgentIDs: []string{"codex", "claude"}},
		{Type: AgentMsgWorktreeApply, Cwd: "/repo"},
		{Type: AgentMsgWorktreeRemove, Cwd: "/repo"},
		{Type: AgentMsgSessionMetaUpdate, AgentID: "codex"},
	}
	for _, bad := range invalidCases {
		if err := ValidateAgentMessage(bad); err == nil {
			t.Fatalf("expected ValidateAgentMessage(%+v) to fail", bad)
		}
	}
}
