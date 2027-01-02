package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestAgentBatchCTotalToolsAnchorsDisclosureIDsPast80Tools(t *testing.T) {
	_, cs, _, _ := setupBatchAAgentFixture(t, PresetIDN4)
	as := cs.ensureAgentState()
	as.mu.Lock()
	as.ready.Store(true)
	as.conversationID = "conv-80-tools"
	as.mu.Unlock()
	defer func() {
		as.mu.Lock()
		as.stopElapsedTickerLocked()
		as.mu.Unlock()
	}()

	makeWindowedTools := func(startNum, count int) []protocol.AgentHistoryToolItem {
		out := make([]protocol.AgentHistoryToolItem, 0, count)
		for i := 0; i < count; i++ {
			num := startNum + i
			out = append(out, protocol.AgentHistoryToolItem{
				Name:    "bash",
				Summary: fmt.Sprintf("step-%d", num),
				Output:  fmt.Sprintf("output-%d", num),
				Status:  "success",
			})
		}
		return out
	}

	// First window: TotalTools=85, tail 80 tools (#6..#85 -> toolBaseOffset=5).
	cs.handleAgentHistoryMessages(protocol.AgentMessage{
		Type:           protocol.AgentMsgHistoryMessages,
		ConversationID: "conv-80-tools",
		InProgress:     true,
		TotalMessages:  2,
		Messages: []protocol.AgentHistoryMessage{
			{Role: "user", Text: "run 90 tools"},
			{
				Role:       "assistant",
				InProgress: true,
				TotalTools: 85,
				Tools:      makeWindowedTools(6, 80),
			},
		},
	})

	// User expands tool #60 (ht-2-60, currently at slice index 54).
	cs.toggleAgentToolCard("hist-2", "ht-2-60")
	snap1 := cs.agentSnapshot()
	if snap1.Messages[1].Tools[54].ID != "ht-2-60" || !snap1.Messages[1].Tools[54].Expanded {
		t.Fatalf("expected tool #60 (index 54) expanded before shift, got %+v", snap1.Messages[1].Tools[54])
	}

	// Second window: 5 more tools arrive -> TotalTools=90, tail 80 tools (#11..#90 -> toolBaseOffset=10).
	// Tool #60 shifts to slice index 49 and MUST keep ID "ht-2-60" and Expanded=true!
	cs.handleAgentHistoryMessages(protocol.AgentMessage{
		Type:           protocol.AgentMsgHistoryMessages,
		ConversationID: "conv-80-tools",
		Refresh:        true,
		InProgress:     true,
		TotalMessages:  2,
		Messages: []protocol.AgentHistoryMessage{
			{Role: "user", Text: "run 90 tools"},
			{
				Role:       "assistant",
				InProgress: true,
				TotalTools: 90,
				Tools:      makeWindowedTools(11, 80),
			},
		},
	})
	snap2 := cs.agentSnapshot()
	got60 := snap2.Messages[1].Tools[49]
	if got60.ID != "ht-2-60" || got60.Summary != "step-60" || !got60.Expanded || !got60.UserToggled {
		t.Fatalf("expected tool #60 at index 49 to keep ID ht-2-60 & Expanded=true, got %+v", got60)
	}
	if snap2.Messages[1].Tools[48].Expanded || snap2.Messages[1].Tools[50].Expanded {
		t.Fatalf("adjacent tools unexpectedly inherited Expanded=true: prev=%+v next=%+v", snap2.Messages[1].Tools[48], snap2.Messages[1].Tools[50])
	}
}

func TestAgentBatchCMemoizedMarkdownAndFileRefsBackwardTailPreviewAndBoundedBitmapCache(t *testing.T) {
	for _, preset := range []string{"12t", PresetIDN4} {
		a, cs, _, _ := setupBatchAAgentFixture(t, preset)
		as := cs.ensureAgentState()
		as.mu.Lock()
		as.ready.Store(true)
		for i := 1; i <= 10; i++ {
			as.messages = append(as.messages, &agentChatMessage{
				id:   fmt.Sprintf("a-%d", i),
				role: "assistant",
				text: fmt.Sprintf("## Heading %d\nUpdated `cmd/deskpeer/file_%d.go:42`:\n```go\nfunc f%d() {}\n```", i, i, i),
			})
		}
		as.mu.Unlock()

		uibridge.ResetMarkdownParseCacheForTest()
		uibridge.ResetFileRefsCacheForTest()

		var tt *ui.Tester
		if preset == PresetIDN4 {
			tt = ui.NewTester(a.renderN4SessionView, 1280, 900)
		} else {
			tt = ui.NewTester(a.sessionView, 1280, 900)
		}
		_, mdMiss1 := uibridge.MarkdownParseCacheStats()
		_, refMiss1 := uibridge.FileRefsCacheStats()
		if mdMiss1 == 0 || refMiss1 == 0 {
			t.Fatalf("preset=%s: expected initial cache population, got mdMiss=%d refMiss=%d", preset, mdMiss1, refMiss1)
		}

		// Re-render 4 more frames (simulating 1 Hz elapsed ticks) with unchanged messages -> zero new misses!
		for range 4 {
			if preset == PresetIDN4 {
				tt = ui.NewTester(a.renderN4SessionView, 1280, 900)
			} else {
				tt = ui.NewTester(a.sessionView, 1280, 900)
			}
			_ = tt
		}
		mdHits, mdMissAfter := uibridge.MarkdownParseCacheStats()
		refHits, refMissAfter := uibridge.FileRefsCacheStats()
		if mdMissAfter != mdMiss1 || mdHits == 0 {
			t.Fatalf("preset=%s: unchanged markdown re-parsed on redraws: hits=%d misses=%d->%d", preset, mdHits, mdMiss1, mdMissAfter)
		}
		if refMissAfter != refMiss1 || refHits == 0 {
			t.Fatalf("preset=%s: unchanged file refs re-parsed on redraws: hits=%d misses=%d->%d", preset, refHits, refMiss1, refMissAfter)
		}
	}

	// Backward-scanning LiveToolOutputPreview handles 70 KiB UTF-8 CRLF buffers accurately.
	var bigBuf strings.Builder
	for i := 1; i <= 1600; i++ {
		fmt.Fprintf(&bigBuf, "输出行-%04d: building package module_%04d\r\n", i, i)
	}
	tail := uibridge.LiveToolOutputPreview(bigBuf.String(), 4, 300)
	if !strings.HasPrefix(tail, "… ") || !strings.Contains(tail, "输出行-1600") || strings.Contains(tail, "输出行-1590") {
		t.Fatalf("unexpected backward tail preview: %q", tail)
	}

	// Bounded 32-entry bitmap cache + session close artifact cache cleanup.
	uibridge.ClearAgentImageBitmapCache()
	for i := 0; i < 40; i++ {
		img := image.NewRGBA(image.Rect(0, 0, 1, 1))
		img.Set(0, 0, color.RGBA{R: uint8(i), G: 10, B: 20, A: 255})
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		if bmp := uibridge.DecodeCachedImageBitmap(fmt.Sprintf("img-%d", i), buf.Bytes()); bmp == nil {
			t.Fatalf("expected non-nil decoded bitmap for img-%d", i)
		}
	}
	if got := uibridge.AgentImageBitmapCacheLen(); got != uibridge.MaxAgentImageBitmapCacheEntries {
		t.Fatalf("bitmap cache len = %d, want bounded cap %d", got, uibridge.MaxAgentImageBitmapCacheEntries)
	}

	_, csClean, _, _ := setupBatchAAgentFixture(t, PresetIDN4)
	asClean := csClean.ensureAgentState()
	asClean.mu.Lock()
	ckClean := asClean.ensureCockpitLocked()
	ckClean.artifactsByID["big-art"] = &agentArtifactDownload{buf: make([]byte, 4096)}
	ckClean.latestSnapshot = &uibridge.AgentArtifactState{ID: "snap-1"}
	ckClean.previewArtifactID = "big-art"
	asClean.mu.Unlock()

	csClean.cleanupAgentTimers()
	asClean.mu.Lock()
	remArts := len(ckClean.artifactsByID)
	remSnap := ckClean.latestSnapshot
	remPrev := ckClean.previewArtifactID
	asClean.mu.Unlock()
	if remArts != 0 || remSnap != nil || remPrev != "" {
		t.Fatalf("expected cleanupAgentTimers to release artifact buffers: arts=%d snap=%+v prev=%q", remArts, remSnap, remPrev)
	}
}

func TestAgentBatchCDiffLineCappingIn12TAndN4(t *testing.T) {
	lines := make([]string, 0, 260)
	for i := 1; i <= 260; i++ {
		lines = append(lines, fmt.Sprintf("+added-diff-line-%03d", i))
	}

	for _, preset := range []string{"12t", PresetIDN4} {
		a, cs, _, _ := setupBatchAAgentFixture(t, preset)
		as := cs.ensureAgentState()
		as.mu.Lock()
		as.ready.Store(true)
		ck := as.ensureCockpitLocked()
		ck.diffOpen = true
		ck.diff = &protocol.AgentGitDiff{
			TotalFiles:     1,
			TotalAdditions: 260,
			Files: []protocol.AgentGitFileDiff{{
				Path:      "large.go",
				Status:    "M",
				Additions: 260,
				Hunks:     []protocol.AgentGitDiffHunk{{Header: "@@ -1,1 +1,260 @@", Lines: lines}},
			}},
		}
		as.mu.Unlock()

		render := a.sessionView
		if preset == PresetIDN4 {
			render = a.renderN4SessionView
		}
		tt := ui.NewTester(render, 1400, 900)
		if !tt.HasText("+added-diff-line-001") || !tt.HasText("+added-diff-line-200") {
			t.Fatalf("preset=%s: expected first 200 diff lines rendered", preset)
		}
		if tt.HasText("+added-diff-line-201") || tt.HasText("+added-diff-line-260") {
			t.Fatalf("preset=%s: diff lines past 200 must be capped initially", preset)
		}
		if !tt.HasText("Show all 260 lines") {
			t.Fatalf("preset=%s: missing 'Show all 260 lines' button", preset)
		}

		if err := tt.Click("Show all 260 lines"); err != nil {
			t.Fatalf("preset=%s: click Show all 260 lines: %v", preset, err)
		}
		tt = ui.NewTester(render, 1400, 900)
		if !tt.HasText("+added-diff-line-260") || !tt.HasText("Show fewer lines") {
			t.Fatalf("preset=%s: expected all 260 diff lines and 'Show fewer lines' after expand", preset)
		}
	}
}

func TestAgentBatchCDragAndDropLocalFilesIntoAgentComposer(t *testing.T) {
	for _, preset := range []string{"12t", PresetIDN4} {
		a, cs, snapshotSent, clearSent := setupBatchAAgentFixture(t, preset)
		as := cs.ensureAgentState()
		as.mu.Lock()
		as.ready.Store(true)
		as.mu.Unlock()

		if !cs.canAcceptDroppedFiles() {
			t.Fatalf("preset=%s: canAcceptDroppedFiles must be true in Agent mode", preset)
		}
		localFile := filepath.Join(t.TempDir(), "dropped-spec.md")
		if err := os.WriteFile(localFile, []byte("# Dropped Spec\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		clearSent()
		cs.handleDroppedLocalPaths([]string{localFile}, "")

		deadline := time.Now().Add(2 * time.Second)
		foundUpload := false
		for time.Now().Before(deadline) {
			for _, m := range snapshotSent() {
				if m.Type == protocol.AgentMsgUploadStart && m.FileName == "dropped-spec.md" {
					foundUpload = true
					break
				}
			}
			if foundUpload {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if !foundUpload {
			t.Fatalf("preset=%s: expected handleDroppedLocalPaths in Agent mode to upload dropped-spec.md, sent=%+v", preset, snapshotSent())
		}

		// Also verify UI-level DropFiles directly onto the composer card!
		localFile2 := filepath.Join(t.TempDir(), "composer-drop.txt")
		if err := os.WriteFile(localFile2, []byte("hello composer"), 0o600); err != nil {
			t.Fatal(err)
		}
		clearSent()
		render := a.sessionView
		if preset == PresetIDN4 {
			render = a.renderN4SessionView
		}
		tt := ui.NewTester(render, 1280, 820)
		tt.Frame()
		promptRect, ok := tt.Find("Prompt")
		if !ok {
			t.Fatalf("preset=%s: could not locate Prompt bounds", preset)
		}
		if !tt.DropFiles(promptRect.X+20, promptRect.Y+10, localFile2) {
			t.Fatalf("preset=%s: expected composer to accept UI DropFiles", preset)
		}
		deadline = time.Now().Add(2 * time.Second)
		foundUpload2 := false
		for time.Now().Before(deadline) {
			for _, m := range snapshotSent() {
				if m.Type == protocol.AgentMsgUploadStart && m.FileName == "composer-drop.txt" {
					foundUpload2 = true
					break
				}
			}
			if foundUpload2 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if !foundUpload2 {
			t.Fatalf("preset=%s: expected UI DropFiles onto composer to upload composer-drop.txt, sent=%+v", preset, snapshotSent())
		}
	}
}

func TestAgentBatchCKeyboardNavigationForSlashAndAtMenusIn12TAndN4(t *testing.T) {
	for _, preset := range []string{"12t", PresetIDN4} {
		a, cs, _, _ := setupBatchAAgentFixture(t, preset)
		as := cs.ensureAgentState()
		as.mu.Lock()
		as.ready.Store(true)
		as.mu.Unlock()

		render := a.sessionView
		if preset == PresetIDN4 {
			render = a.renderN4SessionView
		}
		tt := ui.NewTester(render, 1280, 820)
		tt.Frame()
		if err := tt.Click("Prompt"); err != nil {
			t.Fatalf("preset=%s: click Prompt: %v", preset, err)
		}

		// 1. Slash menu keyboard navigation: '/' -> Down -> Down ('/boost') -> Enter completes '/boost '.
		tt.Type("/")
		tt.Frame()
		if !cs.agentSnapshot().Cockpit.SlashMenuOpen || cs.agentSnapshot().Cockpit.ActiveMenuIndex != 0 {
			t.Fatalf("preset=%s: expected slash menu open at index 0", preset)
		}
		tt.Key(0, ui.KeyDown)
		tt.Frame()
		tt.Key(0, ui.KeyDown)
		tt.Frame()
		if got := cs.agentSnapshot().Cockpit.ActiveMenuIndex; got != 2 {
			t.Fatalf("preset=%s: expected ActiveMenuIndex=2 after 2x KeyDown, got %d", preset, got)
		}
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if got := cs.agentSnapshot().Draft; got != "/boost " {
			t.Fatalf("preset=%s: expected Enter on highlighted CLI slash item to complete '/boost ', got %q", preset, got)
		}

		// 2. @-file autocomplete keyboard navigation: type '@' -> results -> Down -> Enter completes '@pkg/second.go '.
		tt.Type("@")
		tt.Frame()
		cs.handleSearchFilesResult(protocol.AgentMessage{
			Type: protocol.AgentMsgSearchFilesResult,
			Files: []protocol.AgentFileMatch{
				{Path: "pkg/first.go", Name: "first.go"},
				{Path: "pkg/second.go", Name: "second.go"},
				{Path: "pkg/third.go", Name: "third.go"},
			},
		})
		tt.Frame()
		tt.Key(0, ui.KeyDown)
		tt.Frame()
		if got := cs.agentSnapshot().Cockpit.ActiveMenuIndex; got != 1 {
			t.Fatalf("preset=%s: expected @ menu ActiveMenuIndex=1, got %d", preset, got)
		}
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if got := cs.agentSnapshot().Draft; got != "/boost @pkg/second.go " {
			t.Fatalf("preset=%s: expected Enter on @ match to complete '/boost @pkg/second.go ', got %q", preset, got)
		}
	}
}

func TestAgentBatchCTwoClickDestructiveConfirmationWithVirtualClockIn12TAndN4(t *testing.T) {
	for _, preset := range []string{"12t", PresetIDN4} {
		a, cs, snapshotSent, clearSent := setupBatchAAgentFixture(t, preset)
		as := cs.ensureAgentState()

		now := time.Unix(1_800_000_000, 0)
		as.mu.Lock()
		as.ready.Store(true)
		as.sidebarOpen = true
		as.messages = []*agentChatMessage{{
			id:           "a-cp",
			role:         "assistant",
			text:         "Edited main.go",
			checkpointID: "cp-confirm-1",
			changedFiles: 1,
		}}
		ck := as.ensureCockpitLocked()
		ck.confirmNowFn = func() time.Time { return now }
		ck.diffOpen = true
		ck.diff = &protocol.AgentGitDiff{
			TotalFiles:     1,
			TotalAdditions: 5,
			Files:          []protocol.AgentGitFileDiff{{Path: "main.go", Status: "M", Additions: 5}},
		}
		as.mu.Unlock()

		render := a.sessionView
		if preset == PresetIDN4 {
			render = a.renderN4SessionView
		}

		// 1. Diff Revert: 1st click arms ("Click again to confirm") without sending git_revert_file.
		clearSent()
		tt := ui.NewTester(render, 1440, 860)
		if err := tt.Click("Revert"); err != nil {
			t.Fatalf("preset=%s: 1st click Revert: %v", preset, err)
		}
		for _, m := range snapshotSent() {
			if m.Type == protocol.AgentMsgGitRevertFile {
				t.Fatalf("preset=%s: 1st click on Revert must arm, not immediately revert", preset)
			}
		}
		tt = ui.NewTester(render, 1440, 860)
		if !tt.HasText("Click again to confirm") {
			t.Fatalf("preset=%s: expected 'Click again to confirm' after 1st Revert click", preset)
		}

		// Virtual clock advances 4s (> 3s TTL) -> armed state expires!
		now = now.Add(4 * time.Second)
		tt = ui.NewTester(render, 1440, 860)
		if tt.HasText("Click again to confirm") {
			t.Fatalf("preset=%s: armed confirmation should expire after 3s virtual clock advance", preset)
		}

		// Re-arm and confirm within 1s -> emits git_revert_file!
		if err := tt.Click("Revert"); err != nil {
			t.Fatalf("preset=%s: re-arm click Revert: %v", preset, err)
		}
		now = now.Add(1 * time.Second)
		tt = ui.NewTester(render, 1440, 860)
		if err := tt.Click("Click again to confirm"); err != nil {
			t.Fatalf("preset=%s: 2nd confirm click Revert: %v", preset, err)
		}
		sawRevert := false
		for _, m := range snapshotSent() {
			if m.Type == protocol.AgentMsgGitRevertFile && m.Path == "main.go" {
				sawRevert = true
			}
		}
		if !sawRevert {
			t.Fatalf("preset=%s: expected 2nd click within 3s to emit git_revert_file, sent=%+v", preset, snapshotSent())
		}

		// 2. Undo Turn: 1st click arms, 2nd click within 3s emits rollback_checkpoint!
		clearSent()
		tt = ui.NewTester(render, 1440, 860)
		if err := tt.Click("Undo Turn"); err != nil {
			t.Fatalf("preset=%s: 1st click Undo Turn: %v", preset, err)
		}
		if len(snapshotSent()) != 0 {
			t.Fatalf("preset=%s: 1st click Undo Turn must arm only, sent=%+v", preset, snapshotSent())
		}
		now = now.Add(1 * time.Second)
		tt = ui.NewTester(render, 1440, 860)
		if err := tt.Click("Click again to confirm"); err != nil {
			t.Fatalf("preset=%s: 2nd click Undo Turn: %v", preset, err)
		}
		sawRollback := false
		for _, m := range snapshotSent() {
			if m.Type == protocol.AgentMsgRollbackCheckpoint && m.CheckpointID == "cp-confirm-1" {
				sawRollback = true
			}
		}
		if !sawRollback {
			t.Fatalf("preset=%s: expected 2nd Undo Turn click to emit rollback_checkpoint, sent=%+v", preset, snapshotSent())
		}

		// 3. Delete Session: 1st click arms, 2nd click within 3s emits session_meta_update(Deleted=true)!
		cs.closeAgentDiffDrawer()
		clearSent()
		tt = ui.NewTester(render, 1440, 860)
		delInfo, ok := tt.AccessByRole(ui.RoleButton, "Delete")
		if !ok {
			t.Fatalf("preset=%s: Delete session button not found", preset)
		}
		tt.ClickAt(delInfo.Bounds.X+delInfo.Bounds.W/2, delInfo.Bounds.Y+delInfo.Bounds.H/2)
		for _, m := range snapshotSent() {
			if m.Type == protocol.AgentMsgSessionMetaUpdate && m.Deleted != nil && *m.Deleted {
				t.Fatalf("preset=%s: 1st Delete session click must arm, not delete", preset)
			}
		}
		now = now.Add(1 * time.Second)
		tt = ui.NewTester(render, 1440, 860)
		confirmInfo, ok := tt.AccessByRole(ui.RoleButton, "Click again to confirm")
		if !ok {
			t.Fatalf("preset=%s: armed 'Click again to confirm' Delete button not found", preset)
		}
		tt.ClickAt(confirmInfo.Bounds.X+confirmInfo.Bounds.W/2, confirmInfo.Bounds.Y+confirmInfo.Bounds.H/2)
		sawDelete := false
		for _, m := range snapshotSent() {
			if m.Type == protocol.AgentMsgSessionMetaUpdate && m.Deleted != nil && *m.Deleted {
				sawDelete = true
			}
		}
		if !sawDelete {
			t.Fatalf("preset=%s: expected 2nd Delete session click to emit session_meta_update(Deleted=true), sent=%+v", preset, snapshotSent())
		}
	}
}
