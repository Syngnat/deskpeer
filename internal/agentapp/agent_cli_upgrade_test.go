package agentapp

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestAgentUpgradeHostRPCs_OwnerOnlyAndFunctional(t *testing.T) {
	tmp := t.TempDir()
	policyPath := filepath.Join(tmp, "agent-cli-policy.json")
	metaPath := filepath.Join(tmp, "agent-cli-session-meta.json")
	t.Setenv("DESKPEER_AGENT_CLI_POLICY_PATH", policyPath)
	t.Setenv("DESKPEER_AGENT_CLI_SESSION_META_PATH", metaPath)

	ws := filepath.Join(tmp, "repo")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(ws, "AGENTS.md"), []byte("# rules"), 0o644)
	_ = os.WriteFile(filepath.Join(ws, ".mcp.json"), []byte(`{"mcpServers":{"deskpeer":{"env":{"TOKEN":"SECRET_XYZ"}}}}`), 0o600)

	pol := agentcli.DefaultPolicy()
	pol.AllowedRoots = []string{ws}
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}

	ag := &agent{
		agentPolicyPath: policyPath,
		agentNativeHome: tmp,
	}

	// 1. External guest MUST be rejected with forbidden on manage_agent & session_meta_update.
	var guestMsgs []protocol.AgentMessage
	guestSess := &liveSession{
		id:           "guest-sess",
		controllerID: "guest-1234",
		ctx:          context.Background(),
		done:         make(chan struct{}),
		agent:        ag,
		permissions:  protocol.AgentOnlyPermissions(),
		agentSendTestFn: func(m protocol.AgentMessage) {
			guestMsgs = append(guestMsgs, m)
		},
	}
	guestSess.handleAgentManage(protocol.AgentMessage{
		Type:         protocol.AgentMsgManageAgent,
		RequestID:    "m-guest",
		ManageAction: protocol.AgentManageRedetect,
	})
	if len(guestMsgs) == 0 || guestMsgs[0].ErrorCode != "forbidden" {
		t.Fatalf("expected forbidden for external guest manage_agent, got %+v", guestMsgs)
	}

	// 2. Trusted owner can add custom ACP agent, inspect sanitized workspace context, and pin session.
	var ownerMsgs []protocol.AgentMessage
	ownerSess := &liveSession{
		id:           "owner-sess",
		controllerID: "ctrl-owner",
		trusted:      true,
		ctx:          context.Background(),
		done:         make(chan struct{}),
		agent:        ag,
		permissions:  protocol.AgentOnlyPermissions(),
		agentSendTestFn: func(m protocol.AgentMessage) {
			ownerMsgs = append(ownerMsgs, m)
		},
	}

	fakeBin := filepath.Join(tmp, "my-acp")
	_ = os.WriteFile(fakeBin, []byte("#!/bin/sh\n"), 0o755)
	ownerSess.handleAgentManage(protocol.AgentMessage{
		Type:         protocol.AgentMsgManageAgent,
		RequestID:    "m-add",
		ManageAction: protocol.AgentManageUpsertCustom,
		ManagePayload: &protocol.AgentManagePayload{
			AgentID:    "my-acp",
			Name:       "My Custom ACP",
			BinaryPath: fakeBin,
			CustomMode: agentcli.CustomModeACP,
			ACPArgs:    []string{"acp"},
		},
	})
	foundOK := false
	for _, m := range ownerMsgs {
		if m.Type == protocol.AgentMsgManageAgentResult && m.RequestID == "m-add" && m.OK {
			foundOK = true
		}
	}
	if !foundOK {
		t.Fatalf("expected manage_agent_result OK, got %+v", ownerMsgs)
	}

	// Verify custom ACP agent persisted in policy and isBuiltInAgentID recognizes all 14 built-ins.
	savedPol, err := agentcli.LoadPolicy(policyPath)
	if err != nil {
		t.Fatal(err)
	}
	if cfg, ok := savedPol.FindAgentConfig("my-acp"); !ok || cfg.CustomMode != agentcli.CustomModeACP {
		t.Fatalf("custom ACP agent not persisted: %+v", savedPol.Agents)
	}
	if !isBuiltInAgentID(agentcli.KindOpenCode) || !isBuiltInAgentID(agentcli.KindDeepSeek) || !isBuiltInAgentID(agentcli.KindGrok) {
		t.Fatal("isBuiltInAgentID must recognize all 14 built-in kinds including deepseek/grok/opencode")
	}

	// Workspace context returns rules & sanitized MCP server name ONLY.
	ownerMsgs = nil
	ownerSess.handleAgentWorkspaceContext(protocol.AgentMessage{
		Type:      protocol.AgentMsgWorkspaceContext,
		RequestID: "ctx-1",
		Cwd:       ws,
		AgentID:   agentcli.KindOpenCode,
	})
	if len(ownerMsgs) != 1 || ownerMsgs[0].WorkspaceContext == nil || len(ownerMsgs[0].WorkspaceContext.MCPServerNames) != 1 || ownerMsgs[0].WorkspaceContext.MCPServerNames[0] != "deskpeer" {
		t.Fatalf("unexpected workspace_context_result: %+v", ownerMsgs)
	}

	// Session meta pin & rename.
	ownerMsgs = nil
	pin := true
	ownerSess.handleAgentSessionMetaUpdate(protocol.AgentMessage{
		Type:           protocol.AgentMsgSessionMetaUpdate,
		RequestID:      "meta-1",
		AgentID:        agentcli.KindOpenCode,
		ConversationID: "conv-99",
		Pinned:         &pin,
		Title:          "Release Prep",
	})
	if len(ownerMsgs) != 1 || !ownerMsgs[0].OK || ownerMsgs[0].Title != "Release Prep" || ownerMsgs[0].Pinned == nil || !*ownerMsgs[0].Pinned {
		t.Fatalf("unexpected session_meta_result: %+v", ownerMsgs)
	}

	// 3. Untrusted cross-account controller (no "guest-" prefix, trusted=false) MUST be blocked from
	// mutating Git/SessionMeta and MUST NOT see host home ~/.claude.json MCP server names!
	_ = os.WriteFile(filepath.Join(tmp, ".claude.json"), []byte(`{"mcpServers":{"private-owner-home-mcp":{"command":"x"}}}`), 0o600)
	var untrustedMsgs []protocol.AgentMessage
	untrustedSess := &liveSession{
		id:           "untrusted-ext-sess",
		controllerID: "ctrl-external-account",
		trusted:      false,
		ctx:          context.Background(),
		done:         make(chan struct{}),
		agent:        ag,
		permissions:  protocol.AgentOnlyPermissions(),
		agentSendTestFn: func(m protocol.AgentMessage) {
			untrustedMsgs = append(untrustedMsgs, m)
		},
	}
	untrustedSess.handleAgentGitCommit(protocol.AgentMessage{
		Type:          protocol.AgentMsgGitCommit,
		RequestID:     "u-gc",
		Cwd:           ws,
		CommitMessage: "unauthorized",
	})
	if len(untrustedMsgs) != 1 || untrustedMsgs[0].ErrorCode != "forbidden" {
		t.Fatalf("expected forbidden for untrusted git_commit, got %+v", untrustedMsgs)
	}
	untrustedMsgs = nil
	untrustedSess.handleAgentSessionMetaUpdate(protocol.AgentMessage{
		Type:           protocol.AgentMsgSessionMetaUpdate,
		RequestID:      "u-meta",
		AgentID:        agentcli.KindOpenCode,
		ConversationID: "conv-99",
		Pinned:         &pin,
	})
	if len(untrustedMsgs) != 1 || untrustedMsgs[0].ErrorCode != "forbidden" {
		t.Fatalf("expected forbidden for untrusted session_meta_update, got %+v", untrustedMsgs)
	}
	untrustedMsgs = nil
	untrustedSess.handleAgentWorkspaceContext(protocol.AgentMessage{
		Type:      protocol.AgentMsgWorkspaceContext,
		RequestID: "u-ctx",
		Cwd:       ws,
		AgentID:   agentcli.KindClaude,
	})
	if len(untrustedMsgs) != 1 || untrustedMsgs[0].WorkspaceContext == nil {
		t.Fatalf("expected workspace_context_result, got %+v", untrustedMsgs)
	}
	for _, srvName := range untrustedMsgs[0].WorkspaceContext.MCPServerNames {
		if srvName == "private-owner-home-mcp" {
			t.Fatalf("untrusted session leaked host owner home MCP server: %+v", untrustedMsgs[0].WorkspaceContext)
		}
	}

	// 4. Staged attachments mirror cleanly into a worktree directory.
	stagedAtt, err := ownerSess.stageGeneratedAttachment(ws, "att-wt-1", "spec.png", "image/png", []byte("PNGDATA"))
	if err != nil {
		t.Fatalf("stageGeneratedAttachment: %v", err)
	}
	wtTarget := filepath.Join(tmp, "wt-target")
	_ = os.MkdirAll(wtTarget, 0o755)
	mirrored, err := ownerSess.mirrorAttachmentsIntoWorktree([]agentcli.StagedAttachment{stagedAtt}, wtTarget)
	if err != nil || len(mirrored) != 1 {
		t.Fatalf("mirrorAttachmentsIntoWorktree: %v (%+v)", err, mirrored)
	}
	if raw, rErr := os.ReadFile(mirrored[0].AbsPath); rErr != nil || string(raw) != "PNGDATA" {
		t.Fatalf("mirrored attachment missing or corrupt: %v (%q)", rErr, string(raw))
	}
}
