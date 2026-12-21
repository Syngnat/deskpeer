package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestAgentAttachmentUploadSendOnlyAndRenderN4And12T(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	cs := &controllerSession{
		app:                    a,
		targetName:             "Dev Mac",
		agent:                  newSessionAgentStateForKind(protocol.SessionKindAgent),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
		done:                   make(chan struct{}),
	}
	cs.mediaConnected.Store(true)
	a.session = cs

	var (
		mu   sync.Mutex
		sent []protocol.AgentMessage
	)
	finishCh := make(chan protocol.AgentMessage, 4)
	cs.agent.sendFn = func(msg protocol.AgentMessage) error {
		mu.Lock()
		sent = append(sent, msg)
		mu.Unlock()
		if msg.Type == protocol.AgentMsgUploadFinish {
			finishCh <- msg
		}
		return nil
	}

	catWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "codex",
			DefaultCwd:     "/workspace/deskpeer",
			AllowedRoots:   []string{"/workspace/deskpeer"},
			Agents: []protocol.AgentDescriptor{
				{
					ID:             "codex",
					Name:           "OpenAI Codex CLI",
					Available:      true,
					SupportsStream: true,
					SupportsPty:    true,
					Modes:          []string{"approve-for-me", "read-only"},
					DefaultMode:    "approve-for-me",
				},
			},
		},
	})
	cs.handleAgentMessage(catWire)
	drain()

	payload := []byte("fake-png-bytes-for-test")
	expectedHash := sha256.Sum256(payload)
	cs.uploadAgentAttachmentBytes("bug report.png", "image/png", payload)

	var finishMsg protocol.AgentMessage
	select {
	case finishMsg = <-finishCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for AgentMsgUploadFinish")
	}
	if finishMsg.Sha256 != hex.EncodeToString(expectedHash[:]) {
		t.Fatalf("unexpected upload sha256: got %q want %q", finishMsg.Sha256, hex.EncodeToString(expectedHash[:]))
	}

	// Host acknowledges upload -> pending attachment becomes Ready.
	ackWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:     protocol.AgentMsgUploadAck,
		UploadID: finishMsg.UploadID,
		Attachment: &protocol.AgentAttachment{
			ID:       finishMsg.UploadID,
			Name:     "bug report.png",
			MimeType: "image/png",
			Size:     int64(len(payload)),
			IsImage:  true,
			RelPath:  ".deskpeer-attachments/abc_bug_report.png",
		},
	})
	cs.handleAgentMessage(ackWire)
	drain()

	st := cs.agentSnapshot()
	if len(st.PendingAttachments) != 1 || !st.PendingAttachments[0].Ready {
		t.Fatalf("expected 1 ready pending attachment, got %+v", st.PendingAttachments)
	}
	if !st.PendingAttachments[0].IsImage {
		t.Fatalf("expected IsImage=true, got %+v", st.PendingAttachments[0])
	}

	// Render N4 and verify pending attachment chip + friendly mode label appear.
	a.accountPrefs.ThemePreset = PresetIDN4
	ttN4 := ui.NewTester(func(c *ui.Context) {
		drain()
		a.renderN4SessionView(c)
	}, 1100, 760)
	if !ttN4.HasText("bug report.png") {
		t.Fatalf("N4 pending attachment chip missing; texts=%v", ttN4.Texts())
	}
	if !ttN4.HasText("Approve for me") {
		t.Fatalf("N4 friendly mode label missing; texts=%v", ttN4.Texts())
	}

	// Attachment-only send (empty text prompt) must succeed and emit AttachmentIDs.
	if !cs.submitAgentDraft("") {
		t.Fatal("submitAgentDraft(\"\") with ready attachment returned false")
	}
	drain()

	mu.Lock()
	var runMsg *protocol.AgentMessage
	for i := range sent {
		if sent[i].Type == protocol.AgentMsgRun {
			cp := sent[i]
			runMsg = &cp
		}
	}
	mu.Unlock()
	if runMsg == nil {
		t.Fatalf("expected AgentMsgRun for attachment-only send; sent=%+v", sent)
	}
	if len(runMsg.AttachmentIDs) != 1 || runMsg.AttachmentIDs[0] != finishMsg.UploadID {
		t.Fatalf("unexpected AttachmentIDs on run message: %+v", runMsg.AttachmentIDs)
	}

	st = cs.agentSnapshot()
	if len(st.PendingAttachments) != 0 {
		t.Fatalf("pending attachments should clear after send, got %+v", st.PendingAttachments)
	}
	if len(st.Messages) < 2 || len(st.Messages[0].Attachments) != 1 {
		t.Fatalf("user message should retain attached files, got %+v", st.Messages)
	}

	// 12T also renders the sent user attachment chip + friendly mode label without panic.
	a.accountPrefs.ThemePreset = "12t"
	tt12T := ui.NewTester(func(c *ui.Context) {
		drain()
		a.sessionView(c)
	}, 1100, 760)
	if !tt12T.HasText("bug report.png") {
		t.Fatalf("12T user bubble attachment missing; texts=%v", tt12T.Texts())
	}
	if !tt12T.HasText("Approve for me") {
		t.Fatalf("12T friendly mode label missing; texts=%v", tt12T.Texts())
	}
}

func TestAgentRunScopedErrorNotDuplicatedAndRetryWorks(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	cs := &controllerSession{
		app:                    a,
		targetName:             "Dev Mac",
		agent:                  newSessionAgentStateForKind(protocol.SessionKindAgent),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
		done:                   make(chan struct{}),
	}
	cs.mediaConnected.Store(true)
	a.session = cs

	var (
		mu      sync.Mutex
		runMsgs []protocol.AgentMessage
		cancels []string
	)
	cs.agent.sendFn = func(msg protocol.AgentMessage) error {
		mu.Lock()
		defer mu.Unlock()
		switch msg.Type {
		case protocol.AgentMsgRun:
			runMsgs = append(runMsgs, msg)
		case protocol.AgentMsgUploadCancel:
			cancels = append(cancels, msg.UploadID)
		}
		return nil
	}

	catWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "codex",
			DefaultCwd:     "/workspace/deskpeer",
			AllowedRoots:   []string{"/workspace/deskpeer"},
			Agents: []protocol.AgentDescriptor{
				{ID: "codex", Name: "OpenAI Codex CLI", Available: true, SupportsStream: true, SupportsPty: true},
			},
		},
	})
	cs.handleAgentMessage(catWire)
	drain()

	// Send prompt -> receive run-scoped error -> assistant card gets error, top banner stays empty!
	if !cs.submitAgentDraft("hello world") {
		t.Fatal("submitAgentDraft(\"hello world\") returned false")
	}
	drain()
	mu.Lock()
	if len(runMsgs) != 1 {
		mu.Unlock()
		t.Fatalf("expected 1 run msg, got %d", len(runMsgs))
	}
	firstRunID := runMsgs[0].RunID
	mu.Unlock()

	errEventWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:  protocol.AgentMsgEvent,
		RunID: firstRunID,
		Event: &protocol.AgentStreamEvent{
			Kind: protocol.AgentEventError,
			Text: "agent exited with code 2: unexpected flag",
		},
	})
	cs.handleAgentMessage(errEventWire)
	doneWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:  protocol.AgentMsgEvent,
		RunID: firstRunID,
		Event: &protocol.AgentStreamEvent{
			Kind:  protocol.AgentEventTurnDone,
			Error: "agent exited with code 2: unexpected flag",
		},
	})
	cs.handleAgentMessage(doneWire)
	drain()

	st := cs.agentSnapshot()
	if st.ErrorText != "" {
		t.Fatalf("run-scoped error must NOT duplicate into top ErrorText banner, got %q", st.ErrorText)
	}
	if len(st.Messages) < 2 || !strings.Contains(st.Messages[1].ErrorText, "unexpected flag") {
		t.Fatalf("assistant card missing run error: %+v", st.Messages)
	}

	// Render N4 and check error text appears only once and Retry button is visible.
	a.accountPrefs.ThemePreset = PresetIDN4
	ttN4 := ui.NewTester(func(c *ui.Context) {
		drain()
		a.renderN4SessionView(c)
	}, 1100, 760)
	occurrences := 0
	for _, txt := range ttN4.Texts() {
		if strings.Contains(txt, "unexpected flag") {
			occurrences++
		}
	}
	if occurrences != 1 {
		t.Fatalf("expected run error to appear once (not duplicated), got %d occurrences; texts=%v", occurrences, ttN4.Texts())
	}
	if !ttN4.HasText("Retry") {
		t.Fatalf("failed assistant card missing Retry button; texts=%v", ttN4.Texts())
	}

	// Trigger Retry -> sends a second AgentMsgRun with the original prompt.
	cs.retryAgentMessage(st.Messages[1].ID)
	drain()
	mu.Lock()
	if len(runMsgs) != 2 || runMsgs[1].Prompt != "hello world" {
		mu.Unlock()
		t.Fatalf("retry did not re-send prompt; runMsgs=%+v", runMsgs)
	}
	mu.Unlock()

	// Session-level error populates top banner and dismissAgentError clears it.
	sessErrWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:  protocol.AgentMsgError,
		Error: "workspace not found",
	})
	cs.handleAgentMessage(sessErrWire)
	drain()
	if got := cs.agentSnapshot().ErrorText; got != "workspace not found" {
		t.Fatalf("expected session error banner, got %q", got)
	}
	cs.dismissAgentError()
	drain()
	if got := cs.agentSnapshot().ErrorText; got != "" {
		t.Fatalf("dismissAgentError did not clear banner: %q", got)
	}

	// Removing a pending attachment sends AgentMsgUploadCancel.
	cs.agent.mu.Lock()
	cs.agent.pendingAttachments = append(cs.agent.pendingAttachments, &agentPendingAttachment{
		id: "up-cancel-1", name: "notes.txt", ready: true,
	})
	cs.agent.mu.Unlock()
	cs.removeAgentAttachment("up-cancel-1")
	drain()
	mu.Lock()
	if len(cancels) != 1 || cancels[0] != "up-cancel-1" {
		mu.Unlock()
		t.Fatalf("expected AgentMsgUploadCancel for up-cancel-1, got %v", cancels)
	}
	mu.Unlock()
	if len(cs.agentSnapshot().PendingAttachments) != 0 {
		t.Fatalf("pending attachment was not removed")
	}

	// Sanity check helper formatting for unified permission modes.
	if got := uibridge.FormatAgentModeLabel("full-auto", func(s string) string { return s }); got != "Approve for me" {
		t.Fatalf("unexpected friendly label for full-auto: %q", got)
	}
}

func TestAgentRetryPreservesAttachmentsAndComposerStateAndHandlesUploadError(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a, drain := makeTestAppWithUpdateQueue(t, appearanceDark)
	cs := &controllerSession{
		app:                    a,
		targetName:             "Dev Mac",
		agent:                  newSessionAgentStateForKind(protocol.SessionKindAgent),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
		done:                   make(chan struct{}),
	}
	cs.mediaConnected.Store(true)
	a.session = cs

	var (
		mu      sync.Mutex
		runMsgs []protocol.AgentMessage
		cancels []string
	)
	cs.agent.sendFn = func(msg protocol.AgentMessage) error {
		mu.Lock()
		defer mu.Unlock()
		switch msg.Type {
		case protocol.AgentMsgRun:
			runMsgs = append(runMsgs, msg)
		case protocol.AgentMsgUploadCancel:
			cancels = append(cancels, msg.UploadID)
		}
		return nil
	}

	catWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "codex",
			DefaultCwd:     "/workspace/repoA",
			AllowedRoots:   []string{"/workspace/repoA", "/workspace/repoB"},
			Agents: []protocol.AgentDescriptor{
				{ID: "codex", Name: "OpenAI Codex CLI", Available: true, SupportsStream: true, SupportsPty: true},
			},
		},
	})
	cs.handleAgentMessage(catWire)
	drain()

	// Seed a ready attachment and send an attachment-only message.
	cs.agent.mu.Lock()
	cs.agent.pendingAttachments = []*agentPendingAttachment{
		{id: "att-shot-1", name: "shot.png", isImage: true, size: 1024, ready: true},
	}
	cs.agent.mu.Unlock()
	if !cs.submitAgentDraft("") {
		t.Fatal("attachment-only send failed")
	}
	drain()
	mu.Lock()
	firstRunID := runMsgs[0].RunID
	mu.Unlock()

	// Turn fails.
	errWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:  protocol.AgentMsgEvent,
		RunID: firstRunID,
		Event: &protocol.AgentStreamEvent{Kind: protocol.AgentEventError, Error: "network timeout"},
	})
	cs.handleAgentMessage(errWire)
	drain()

	// User starts typing a new draft AND stages a new unrelated attachment, then clicks Retry on the failed attachment-only turn.
	cs.setAgentDraft("unrelated draft")
	cs.agent.mu.Lock()
	cs.agent.pendingAttachments = []*agentPendingAttachment{
		{id: "att-new-2", name: "other.log", size: 512, ready: true},
	}
	failedAssistantID := cs.agent.messages[1].id
	cs.agent.mu.Unlock()

	cs.retryAgentMessage(failedAssistantID)
	drain()

	mu.Lock()
	if len(runMsgs) != 2 {
		mu.Unlock()
		t.Fatalf("expected retry of attachment-only message to send 2nd run, got %d", len(runMsgs))
	}
	if runMsgs[1].Prompt != "" || len(runMsgs[1].AttachmentIDs) != 1 || runMsgs[1].AttachmentIDs[0] != "att-shot-1" {
		mu.Unlock()
		t.Fatalf("retry lost attachment or stole composer state: %+v", runMsgs[1])
	}
	mu.Unlock()

	st := cs.agentSnapshot()
	if st.Draft != "unrelated draft" {
		t.Fatalf("retry clobbered user draft: got %q", st.Draft)
	}
	if len(st.PendingAttachments) != 1 || st.PendingAttachments[0].ID != "att-new-2" {
		t.Fatalf("retry wiped unrelated pending attachment: %+v", st.PendingAttachments)
	}

	// Host upload error with UploadID marks uploading attachment failed (unblocking UI).
	cs.agent.mu.Lock()
	cs.agent.pendingAttachments = append(cs.agent.pendingAttachments, &agentPendingAttachment{
		id: "att-fail-3", name: "huge.bin", uploading: true,
	})
	cs.agent.mu.Unlock()
	upErrWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:      protocol.AgentMsgError,
		UploadID:  "att-fail-3",
		ErrorCode: "attachment_limit",
		Error:     "quota exceeded",
	})
	cs.handleAgentMessage(upErrWire)
	drain()
	st = cs.agentSnapshot()
	var failedAtt *uibridge.AgentAttachmentState
	for i := range st.PendingAttachments {
		if st.PendingAttachments[i].ID == "att-fail-3" {
			failedAtt = &st.PendingAttachments[i]
		}
	}
	if failedAtt == nil || failedAtt.Uploading || failedAtt.ErrorText == "" {
		t.Fatalf("expected upload error with UploadID to mark attachment failed, got %+v", failedAtt)
	}

	// N4 dark mode renders user attachment chips cleanly.
	a.accountPrefs.ThemePreset = PresetIDN4
	ttDark := ui.NewTester(func(c *ui.Context) {
		drain()
		a.renderN4SessionView(c)
	}, 1100, 760)
	if !ttDark.HasText("shot.png") {
		t.Fatalf("N4 dark mode missing user attachment chip; texts=%v", ttDark.Texts())
	}

	// Catalog update that changes cwd cancels & clears pending attachments.
	catWireB, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "codex",
			DefaultCwd:     "/workspace/repoB",
			AllowedRoots:   []string{"/workspace/repoB"},
			Agents: []protocol.AgentDescriptor{
				{ID: "codex", Name: "OpenAI Codex CLI", Available: true, SupportsStream: true, SupportsPty: true},
			},
		},
	})
	cs.handleAgentMessage(catWireB)
	drain()
	if len(cs.agentSnapshot().PendingAttachments) != 0 {
		t.Fatalf("expected catalog cwd change to clear pending attachments")
	}
	mu.Lock()
	if len(cancels) < 2 {
		mu.Unlock()
		t.Fatalf("expected upload_cancel sent for cleared pending attachments, got %v", cancels)
	}
	mu.Unlock()
}

func TestAgentComposerCmdVPastesImageAndFilesInN4And12T(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	for _, preset := range []string{PresetIDN4, "12t"} {
		t.Run(preset, func(t *testing.T) {
			a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
			a.accountPrefs.ThemePreset = preset
			cs := &controllerSession{
				app:                    a,
				targetName:             "Dev Mac",
				agent:                  newSessionAgentStateForKind(protocol.SessionKindAgent),
				heldKeys:               make(map[heldKey]bool),
				suppressedShortcutKeys: make(map[uint32]bool),
				done:                   make(chan struct{}),
			}
			cs.mediaConnected.Store(true)
			a.session = cs

			var (
				mu           sync.Mutex
				uploadStarts []protocol.AgentMessage
			)
			cs.agent.sendFn = func(msg protocol.AgentMessage) error {
				mu.Lock()
				if msg.Type == protocol.AgentMsgUploadStart {
					uploadStarts = append(uploadStarts, msg)
				}
				mu.Unlock()
				return nil
			}
			catWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
				Type: protocol.AgentMsgCatalog,
				Catalog: &protocol.AgentCatalog{
					DefaultAgentID: "codex",
					DefaultCwd:     "/workspace/deskpeer",
					AllowedRoots:   []string{"/workspace/deskpeer"},
					Agents: []protocol.AgentDescriptor{
						{ID: "codex", Name: "OpenAI Codex CLI", Available: true, SupportsStream: true, SupportsPty: true, Modes: []string{"workspace-write", "approve-for-me"}, DefaultMode: "workspace-write"},
					},
				},
			})
			cs.handleAgentMessage(catWire)
			drain()

			tt := ui.NewTester(func(c *ui.Context) {
				drain()
				if preset == PresetIDN4 {
					a.renderN4SessionView(c)
				} else {
					a.sessionView(c)
				}
			}, 1280, 860)

			// Focus composer TextArea
			tt.Click("Prompt")
			drain()
			tt.Frame()

			// 1. Plain text paste still works normally.
			tt.SetClipboard("plain paste text")
			tt.Key(ui.Cmd, ui.KeyV)
			drain()
			tt.Frame()
			if got := cs.agentSnapshot().Draft; got != "plain paste text" {
				t.Fatalf("preset %s plain text paste failed: draft=%q", preset, got)
			}

			// 2. Cmd+V / Ctrl+V with PNG image attaches a screenshot without modifying draft text.
			pngPayload := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 1}
			tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, pngPayload))))
			tt.Key(ui.Cmd, ui.KeyV)
			drain()
			tt.Frame()
			if got := cs.agentSnapshot().Draft; got != "plain paste text" {
				t.Fatalf("preset %s image paste altered draft: %q", preset, got)
			}
			if atts := cs.agentSnapshot().PendingAttachments; len(atts) != 1 || !atts[0].IsImage {
				t.Fatalf("preset %s expected 1 pasted PNG attachment, got %+v", preset, atts)
			}

			// 3. Pasting an image ALSO works while a turn is running (user drafting next message).
			cs.agent.mu.Lock()
			cs.agent.activeRunID = "run-busy-1"
			cs.agent.mu.Unlock()
			drain()
			tt.Frame()

			tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, pngPayload))))
			tt.Command("paste")
			drain()
			tt.Frame()
			if atts := cs.agentSnapshot().PendingAttachments; len(atts) != 2 {
				t.Fatalf("preset %s expected image paste while running to attach 2nd image, got %d", preset, len(atts))
			}

			// 4. Pasting a copied local image file attaches that file instead of inserting its filename.
			dir := t.TempDir()
			imgPath := filepath.Join(dir, "clip-photo.png")
			if err := os.WriteFile(imgPath, pngPayload, 0o600); err != nil {
				t.Fatal(err)
			}
			fileData, err := transfer.FileData(imgPath)
			if err != nil {
				t.Fatal(err)
			}
			tt.SetClipboardData(fileData)
			tt.Key(ui.Cmd, ui.KeyV)
			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				drain()
				if len(cs.agentSnapshot().PendingAttachments) >= 3 {
					break
				}
				time.Sleep(15 * time.Millisecond)
			}
			atts := cs.agentSnapshot().PendingAttachments
			if len(atts) != 3 || atts[2].Name != "clip-photo.png" {
				t.Fatalf("preset %s expected copied file clip-photo.png attached, got %+v", preset, atts)
			}

			// Wait briefly for async upload_start frames.
			deadline = time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				mu.Lock()
				n := len(uploadStarts)
				mu.Unlock()
				if n >= 3 {
					break
				}
				time.Sleep(15 * time.Millisecond)
			}
			mu.Lock()
			if len(uploadStarts) < 3 {
				mu.Unlock()
				t.Fatalf("preset %s expected >=3 AgentMsgUploadStart frames, got %d", preset, len(uploadStarts))
			}
			mu.Unlock()
		})
	}
}
