package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

// readRepoSource reads a file relative to the module root from inside the
// cmd/deskpeer package tests.
func readRepoSource(t *testing.T, parts ...string) string {
	t.Helper()
	path := "../../" + strings.Join(parts, "/")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

// Regression guard for the 2026-12-11 0 fps report.
//
// The diagnostics drawer is a SIBLING of the video stage (ui.Row ->
// stage.Grow(1) + drawer.Width(368)), so it covers no video pixel. It used to be
// listed as a stage occluder, which silently disabled the GPU direct-present path
// exactly when a user opened the drawer to inspect fps — presenting through the
// UI-thread upload path instead, which measured ~26 ms stage->display on a
// HiDPI-scaled 2560x1440 panel and collapsed the session to 0 fps.
func TestDiagnosticsDrawerDoesNotOccludeVideoStage(t *testing.T) {
	source := readRepoSource(t, "cmd", "deskpeer", "video_presenter_bridge.go")

	start := strings.Index(source, "func isVideoStageOccludedAtomicOnly(")
	if start < 0 {
		t.Fatal("isVideoStageOccludedAtomicOnly not found in video_presenter_bridge.go")
	}
	end := strings.Index(source[start:], "func (cs *controllerSession) stageOccludedHot(")
	if end < 0 {
		t.Fatal("stageOccludedHot not found")
	}
	body := source[start : start+end]

	if strings.Contains(body, "diagnosticsOpen") {
		t.Fatalf("occlusion checks must not treat the diagnostics drawer as occlusion:\n%s", body)
	}
	// Popovers and the file manager DO cover the stage and must stay gated.
	for _, want := range []string{"displayPopoverOpen", "audioPopoverOpen", "actionsPopoverOpen", "isFileManagerOpen"} {
		if !strings.Contains(body, want) {
			t.Errorf("occlusion checks lost a real occluder check for %q", want)
		}
	}
}

// The drawer must tell the reader when its own numbers came from the slow path,
// so a fallback measurement is never mistaken for the healthy session.
func TestPipelineTimingSnapshotFlagsUIThreadOnly(t *testing.T) {
	var tm videoPipelineTimings
	base := time.Now()

	// A sample taken while the fast path was unavailable.
	tm.setFastPathProbe(false)
	tm.markStage(base)
	tm.markDisplay(base.Add(26 * time.Millisecond))

	snap := tm.snapshot()
	if snap.Samples != 1 {
		t.Fatalf("samples = %d, want 1", snap.Samples)
	}
	if snap.FastPathSamples != 0 {
		t.Fatalf("fastPathSamples = %d, want 0 for a fallback sample", snap.FastPathSamples)
	}
	if !snap.UIThreadOnly {
		t.Fatal("snapshot must be flagged UIThreadOnly when no sample saw the GPU path")
	}

	// One sample with the fast path available clears the flag.
	tm.setFastPathProbe(true)
	tm.markStage(base.Add(100 * time.Millisecond))
	tm.markDisplay(base.Add(102 * time.Millisecond))
	if snap := tm.snapshot(); snap.UIThreadOnly {
		t.Fatal("snapshot must not be UIThreadOnly once a fast-path sample exists")
	}
}
