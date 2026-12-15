package main

import (
	"strings"
	"testing"
)

// Source-level guard for the round-1/round-2 perf fix: the per-frame hot-path
// verdict stageOccludedHot must never read plain UI-thread bools directly — it
// combines isVideoStageOccludedAtomicOnly (atomic mirrors only) with the
// UI-redraw-refreshed occludedUIPart cache. The atomic part must use
// fileTransferVisible / sessionToastSnapshot, and activeRemoteWarning must
// consult its atomic before cs.mu.
func TestIsVideoStageOccludedUsesAtomicMirrors(t *testing.T) {
	source := readRepoSource(t, "cmd", "deskpeer", "video_presenter_bridge.go")
	start := strings.Index(source, "func isVideoStageOccludedAtomicOnly(")
	if start < 0 {
		t.Fatal("isVideoStageOccludedAtomicOnly not found")
	}
	end := strings.Index(source[start:], "func occlusionUIPart(")
	if end < 0 {
		t.Fatal("occlusionUIPart not found")
	}
	atomicBody := source[start : start+end]
	if strings.Contains(atomicBody, "fileTransferSnapshot()") {
		t.Fatalf("atomic occlusion path must not call fileTransferSnapshot() (takes fileTransfer.mu per frame):\n%s", atomicBody)
	}
	if !strings.Contains(atomicBody, "fileTransferVisible.Load()") {
		t.Fatalf("atomic occlusion path must read the fileTransferVisible atomic:\n%s", atomicBody)
	}
	if !strings.Contains(atomicBody, "sessionToastSnapshot()") {
		t.Fatalf("atomic occlusion path must read the toast via sessionToastSnapshot():\n%s", atomicBody)
	}

	hot := strings.Index(source, "func (cs *controllerSession) stageOccludedHot(")
	if hot < 0 {
		t.Fatal("stageOccludedHot not found")
	}
	hotEnd := strings.Index(source[hot:], "\n}")
	hotBody := source[hot : hot+hotEnd]
	for _, plain := range []string{"displayPopoverOpen", "audioPopoverOpen", "actionsPopoverOpen", "codecPrompt", "fullscreenChromePeek", "fullscreenHandleDragging", "sessionClosePromptOpen"} {
		if strings.Contains(hotBody, plain) {
			t.Fatalf("hot-path stageOccludedHot must not read plain bool %q (data race):\n%s", plain, hotBody)
		}
	}
	if !strings.Contains(hotBody, "occludedUIPart.Load()") {
		t.Fatalf("stageOccludedHot must use the UI-refreshed occludedUIPart cache:\n%s", hotBody)
	}

	ctrl := readRepoSource(t, "cmd", "deskpeer", "session_controller.go")
	ws := strings.Index(ctrl, "func (cs *controllerSession) activeRemoteWarning()")
	if ws < 0 {
		t.Fatal("activeRemoteWarning not found")
	}
	we := strings.Index(ctrl[ws:], "cs.mu.Lock()")
	head := ctrl[ws : ws+we]
	// The bound+atomic fast path must stay ahead of cs.mu.Lock(): once the
	// warning subsystem is bound, a false atomic means no warning and no lock.
	if !strings.Contains(head, "remoteWarningBound.Load()") || !strings.Contains(head, "hasRemoteWarningAtomic.Load()") {
		t.Fatalf("activeRemoteWarning lost the bound+atomic fast path before cs.mu.Lock() on the hot path:\n%s", head)
	}
}

// Behavioral guard: occlusion decisions are unchanged, and the clean hot path
// allocates nothing (all-atomic reads).
func TestIsVideoStageOccludedHotPath(t *testing.T) {
	cs := &controllerSession{}
	cs.firstFrameReady.Store(true)
	if isVideoStageOccluded(cs) {
		t.Fatal("bare active session must not be occluded")
	}
	allocs := testing.AllocsPerRun(500, func() {
		if isVideoStageOccluded(cs) {
			t.Error("clean session occluded")
		}
	})
	if allocs != 0 {
		t.Fatalf("isVideoStageOccluded on the clean hot path allocated %v times per run, want 0", allocs)
	}

	cs.fileTransferVisible.Store(true)
	if !isVideoStageOccluded(cs) {
		t.Fatal("visible file transfer card must occlude the stage")
	}
	cs.fileTransferVisible.Store(false)

	cs.hasRemoteWarningAtomic.Store(true)
	cs.mu.Lock()
	cs.remoteWarning = "desktop_unavailable"
	cs.mu.Unlock()
	if !isVideoStageOccluded(cs) {
		t.Fatal("active remote warning must occlude the stage")
	}
	cs.mu.Lock()
	cs.clearRemoteWarningLocked()
	cs.mu.Unlock()
	if isVideoStageOccluded(cs) {
		t.Fatal("cleared warning must not occlude the stage")
	}
}
