package main

import (
	"strings"
	"testing"
)

// Source-level guard for the round-1 perf fix: the per-frame isVideoStageOccluded
// hot path must read the atomic mirrors (fileTransferVisible, sessionToastSnapshot)
// instead of fileTransferSnapshot() (fileTransfer.mu + struct copy) and the plain
// sessionToastText string (UI-thread field), and activeRemoteWarning must consult
// hasRemoteWarningAtomic BEFORE taking cs.mu.
func TestIsVideoStageOccludedUsesAtomicMirrors(t *testing.T) {
	source := readRepoSource(t, "cmd", "deskpeer", "video_presenter_bridge.go")
	start := strings.Index(source, "func isVideoStageOccluded(")
	if start < 0 {
		t.Fatal("isVideoStageOccluded not found")
	}
	end := strings.Index(source[start:], "\n}")
	body := source[start : start+end]
	if strings.Contains(body, "fileTransferSnapshot()") {
		t.Fatalf("isVideoStageOccluded still calls fileTransferSnapshot() (takes fileTransfer.mu per frame):\n%s", body)
	}
	if !strings.Contains(body, "fileTransferVisible.Load()") {
		t.Fatalf("isVideoStageOccluded must read the fileTransferVisible atomic:\n%s", body)
	}
	if !strings.Contains(body, "sessionToastSnapshot()") {
		t.Fatalf("isVideoStageOccluded must read the toast via sessionToastSnapshot():\n%s", body)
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
