package agentapp

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

func newHostFileTestSession(t *testing.T, allowedRoots []string, homeDir string, guest bool) (*liveSession, func() []protocol.AgentMessage) {
	t.Helper()
	policyDir := t.TempDir()
	policyPath := filepath.Join(policyDir, "agent-cli-policy.json")
	pol := agentcli.Policy{
		Version:            agentcli.PolicyVersion,
		Enabled:            true,
		AllowExternalGuest: true,
		AllowedRoots:       allowedRoots,
	}
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatalf("SavePolicy: %v", err)
	}
	var (
		mu   sync.Mutex
		sent []protocol.AgentMessage
	)
	ag := &agent{
		agentPolicyPath: policyPath,
		agentNativeHome: homeDir,
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	sess := &liveSession{
		agent:        ag,
		id:           "sess-host-files",
		controllerID: "owner-1",
		trusted:      !guest,
		agentOnly:    true,
		permissions:  protocol.AgentOnlyPermissions(),
		ctx:          ctx,
		cancel:       cancel,
		done:         make(chan struct{}),
		agentSendTestFn: func(msg protocol.AgentMessage) {
			mu.Lock()
			sent = append(sent, msg)
			mu.Unlock()
		},
	}
	if guest {
		sess.controllerID = "guest-1"
	}
	return sess, func() []protocol.AgentMessage {
		mu.Lock()
		defer mu.Unlock()
		out := make([]protocol.AgentMessage, len(sent))
		copy(out, sent)
		sent = nil
		return out
	}
}

func TestAgentHostBrowseAndAttachWorkspaceAndExternalFilesSafety(t *testing.T) {
	homeDir := t.TempDir()
	wsDir := filepath.Join(homeDir, "repo")
	docsDir := filepath.Join(wsDir, "docs")
	desktopDir := filepath.Join(homeDir, "Desktop")
	if err := os.MkdirAll(docsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(desktopDir, 0o755); err != nil {
		t.Fatal(err)
	}
	wsFile := filepath.Join(docsDir, "spec.txt")
	wsPayload := []byte("workspace-file-must-never-be-deleted")
	if err := os.WriteFile(wsFile, wsPayload, 0o644); err != nil {
		t.Fatal(err)
	}
	extFile := filepath.Join(desktopDir, "capture.png")
	extPayload := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, []byte("external-desktop-image")...)
	if err := os.WriteFile(extFile, extPayload, 0o644); err != nil {
		t.Fatal(err)
	}

	sess, drain := newHostFileTestSession(t, []string{wsDir}, homeDir, false)

	// 1. Trusted owner browsing workspace gets quick roots (Workspace, All Disks, Desktop) and entries.
	sess.handleAgentHostBrowse(protocol.AgentMessage{
		Type:      protocol.AgentMsgHostBrowse,
		RequestID: "req-browse-ws",
		Cwd:       wsDir,
	})
	msgs := drain()
	if len(msgs) != 1 || msgs[0].Type != protocol.AgentMsgHostBrowseResult {
		t.Fatalf("expected 1 host_browse_result, got %+v", msgs)
	}
	var hasWorkspaceRoot, hasAllDisksRoot, hasDesktopRoot bool
	for _, r := range msgs[0].HostRoots {
		switch r.ID {
		case "workspace":
			hasWorkspaceRoot = true
		case "all_disks":
			hasAllDisksRoot = true
		case "desktop":
			hasDesktopRoot = true
		}
	}
	if !hasWorkspaceRoot || !hasAllDisksRoot || !hasDesktopRoot {
		t.Fatalf("expected workspace/all_disks/desktop roots, got %+v", msgs[0].HostRoots)
	}
	if wire, err := protocol.MarshalAgentMessage(msgs[0]); err != nil || len(wire) >= 58*1024 {
		t.Fatalf("browse reply must marshal under 58 KiB: err=%v len=%d", err, len(wire))
	}

	// 2. Attaching a file INSIDE workspace creates a direct notOwned reference and NEVER deletes it on cancel/cleanup.
	sess.handleAgentAttachHostFile(protocol.AgentMessage{
		Type:      protocol.AgentMsgAttachHostFile,
		RequestID: "req-att-ws",
		UploadID:  "up-ws-1",
		Cwd:       wsDir,
		Path:      wsFile,
	})
	msgs = drain()
	if len(msgs) != 1 || msgs[0].Type != protocol.AgentMsgUploadAck || msgs[0].Attachment == nil {
		t.Fatalf("expected upload_ack for workspace file, got %+v", msgs)
	}
	if msgs[0].Attachment.RelPath != "docs/spec.txt" {
		t.Fatalf("expected direct workspace RelPath docs/spec.txt, got %q", msgs[0].Attachment.RelPath)
	}
	resolved, err := sess.resolveStagedAttachments([]string{"up-ws-1"}, wsDir)
	if err != nil || len(resolved) != 1 || resolved[0].RelPath != "docs/spec.txt" {
		t.Fatalf("resolveStagedAttachments(ws) failed: err=%v resolved=%+v", err, resolved)
	}
	// Cancel and cleanup MUST NOT delete the user's real workspace file!
	sess.handleAgentUploadCancel(protocol.AgentMessage{Type: protocol.AgentMsgUploadCancel, UploadID: "up-ws-1"})
	sess.cleanupAgentUploads()
	if got, err := os.ReadFile(wsFile); err != nil || !bytes.Equal(got, wsPayload) {
		t.Fatalf("CRITICAL: workspace file was damaged or deleted by upload cancel/cleanup: err=%v", err)
	}

	// 3. Attaching a file OUTSIDE workspace copies it into .deskpeer-attachments/, and cleanup removes ONLY the staged copy.
	sess.handleAgentAttachHostFile(protocol.AgentMessage{
		Type:      protocol.AgentMsgAttachHostFile,
		RequestID: "req-att-ext",
		UploadID:  "up-ext-1",
		Cwd:       wsDir,
		Path:      extFile,
	})
	msgs = drain()
	if len(msgs) != 1 || msgs[0].Type != protocol.AgentMsgUploadAck || msgs[0].Attachment == nil {
		t.Fatalf("expected upload_ack for external host file, got %+v", msgs)
	}
	if !strings.HasPrefix(msgs[0].Attachment.RelPath, agentcli.AttachmentsDirName+"/") || !msgs[0].Attachment.IsImage {
		t.Fatalf("expected staged image under %s/, got %+v", agentcli.AttachmentsDirName, msgs[0].Attachment)
	}
	resolvedExt, err := sess.resolveStagedAttachments([]string{"up-ext-1"}, wsDir)
	if err != nil || len(resolvedExt) != 1 {
		t.Fatalf("resolveStagedAttachments(ext) failed: err=%v resolved=%+v", err, resolvedExt)
	}
	stagedAbs := resolvedExt[0].AbsPath
	if got, err := os.ReadFile(stagedAbs); err != nil || !bytes.Equal(got, extPayload) {
		t.Fatalf("staged external copy mismatch: err=%v", err)
	}
	// Cancel removes staged copy, leaves original Desktop file completely untouched.
	sess.handleAgentUploadCancel(protocol.AgentMessage{Type: protocol.AgentMsgUploadCancel, UploadID: "up-ext-1"})
	if _, err := os.Stat(stagedAbs); !os.IsNotExist(err) {
		t.Fatalf("expected staged external copy to be removed on cancel, err=%v", err)
	}
	if got, err := os.ReadFile(extFile); err != nil || !bytes.Equal(got, extPayload) {
		t.Fatalf("CRITICAL: original external host file was damaged or deleted on cancel: err=%v", err)
	}

	// 4. Directory attach must be rejected.
	sess.handleAgentAttachHostFile(protocol.AgentMessage{
		Type:      protocol.AgentMsgAttachHostFile,
		RequestID: "req-att-dir",
		UploadID:  "up-dir-1",
		Cwd:       wsDir,
		Path:      docsDir,
	})
	msgs = drain()
	if len(msgs) != 1 || msgs[0].Type != protocol.AgentMsgError || msgs[0].ErrorCode != "invalid_path" {
		t.Fatalf("expected invalid_path error when attaching a directory, got %+v", msgs)
	}
}

func TestAgentHostBrowseAndAttachGuestConfinedToAllowedRoots(t *testing.T) {
	homeDir := t.TempDir()
	wsDir := filepath.Join(homeDir, "allowed-repo")
	secretDir := filepath.Join(homeDir, "private-desktop")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(secretDir, 0o755); err != nil {
		t.Fatal(err)
	}
	allowedFile := filepath.Join(wsDir, "readme.md")
	secretFile := filepath.Join(secretDir, "keys.txt")
	if err := os.WriteFile(allowedFile, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secretFile, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	guestSess, drain := newHostFileTestSession(t, []string{wsDir}, homeDir, true)

	// Guest browsing allowed workspace succeeds and NEVER sees all_disks or host Desktop roots.
	guestSess.handleAgentHostBrowse(protocol.AgentMessage{
		Type:      protocol.AgentMsgHostBrowse,
		RequestID: "g-browse-ok",
		Cwd:       wsDir,
	})
	msgs := drain()
	if len(msgs) != 1 || msgs[0].Type != protocol.AgentMsgHostBrowseResult {
		t.Fatalf("expected guest browse result inside allowed root, got %+v", msgs)
	}
	for _, r := range msgs[0].HostRoots {
		if r.ID == "all_disks" || r.ID == "desktop" || r.Kind == "all" {
			t.Fatalf("guest must NEVER receive host-wide root %+v", r)
		}
	}

	// Guest browsing outside allowed roots is rejected.
	guestSess.handleAgentHostBrowse(protocol.AgentMessage{
		Type:      protocol.AgentMsgHostBrowse,
		RequestID: "g-browse-deny",
		Cwd:       wsDir,
		Path:      secretDir,
	})
	msgs = drain()
	if len(msgs) != 1 || msgs[0].Type != protocol.AgentMsgError {
		t.Fatalf("expected guest browse outside allowed roots to fail, got %+v", msgs)
	}

	// Guest attaching file outside allowed roots is rejected with workspace_not_allowed.
	guestSess.handleAgentAttachHostFile(protocol.AgentMessage{
		Type:      protocol.AgentMsgAttachHostFile,
		RequestID: "g-att-deny",
		UploadID:  "up-g-deny",
		Cwd:       wsDir,
		Path:      secretFile,
	})
	msgs = drain()
	if len(msgs) != 1 || msgs[0].Type != protocol.AgentMsgError || msgs[0].ErrorCode != "workspace_not_allowed" {
		t.Fatalf("expected workspace_not_allowed for guest external file attach, got %+v", msgs)
	}

	// Guest attaching file inside allowed roots succeeds.
	guestSess.handleAgentAttachHostFile(protocol.AgentMessage{
		Type:      protocol.AgentMsgAttachHostFile,
		RequestID: "g-att-ok",
		UploadID:  "up-g-ok",
		Cwd:       wsDir,
		Path:      allowedFile,
	})
	msgs = drain()
	if len(msgs) != 1 || msgs[0].Type != protocol.AgentMsgUploadAck || msgs[0].Attachment == nil {
		t.Fatalf("expected guest allowed file attach to succeed, got %+v", msgs)
	}
}
