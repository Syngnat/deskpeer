package main

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
)

func TestDevicePreviewMaxResolutionCoversRetinaWorkbench(t *testing.T) {
	// Workbench hero preview pane spans ~780x520 pt (~1560x1040 physical px on
	// 2x Retina displays). Keeping preview bounds at >= 1600x1000 prevents
	// blurry upscaled text (L-029 / L-200).
	if devicePreviewMaxWidth < 1600 || devicePreviewMaxHeight < 1000 {
		t.Fatalf("device preview cap = %dx%d, want >= 1600x1000 for crisp Retina workbench preview",
			devicePreviewMaxWidth, devicePreviewMaxHeight)
	}
}

func TestPruneStaleDevicePreviewsKeepsCurrentAndRecentFiles(t *testing.T) {
	t.Setenv("DESKPEER_PREVIEW_DIR", t.TempDir())
	email := "user@example.com"
	now := time.Date(2026, 12, 23, 13, 0, 0, 0, time.UTC)

	dir, err := devicePreviewDir(email)
	if err != nil {
		t.Fatalf("devicePreviewDir: %v", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	writeDummy := func(name string, age time.Duration) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("jpg"), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		ts := now.Add(-age)
		if err := os.Chtimes(p, ts, ts); err != nil {
			t.Fatalf("chtimes %s: %v", name, err)
		}
		return p
	}

	activePath := writeDummy(devicePreviewFileName("dev-active"), 10*24*time.Hour)
	recentRemovedPath := writeDummy(devicePreviewFileName("dev-recent-guest"), 2*time.Hour)
	staleRemovedPath := writeDummy(devicePreviewFileName("dev-old-removed"), 48*time.Hour)
	nonJPGPath := writeDummy("notes.txt", 72*time.Hour)

	// Empty device list must never prune anything (e.g. offline/failed fetch).
	if got := pruneStaleDevicePreviews(email, nil, now); got != 0 {
		t.Fatalf("prune with empty device list removed %d files, want 0", got)
	}
	if _, err := os.Stat(staleRemovedPath); err != nil {
		t.Fatalf("stale file was deleted on empty device list: %v", err)
	}

	// Non-empty device list deletes only stale (>24h) unreferenced .jpg files.
	removed := pruneStaleDevicePreviews(email, []client.Device{{ID: "dev-active"}}, now)
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	for _, keepPath := range []string{activePath, recentRemovedPath, nonJPGPath} {
		if _, err := os.Stat(keepPath); err != nil {
			t.Fatalf("expected %s to be preserved: %v", filepath.Base(keepPath), err)
		}
	}
	if _, err := os.Stat(staleRemovedPath); !os.IsNotExist(err) {
		t.Fatalf("expected stale preview %s to be deleted, stat err=%v", filepath.Base(staleRemovedPath), err)
	}
}

func TestHideToTrayReleasesMainWindowPreviewsAndReopensCleanly(t *testing.T) {
	t.Setenv("DESKPEER_PREVIEW_DIR", t.TempDir())

	prevRelease := releaseSessionOSMemoryFn
	var releaseCalls atomic.Int32
	releaseSessionOSMemoryFn = func() { releaseCalls.Add(1) }
	t.Cleanup(func() { releaseSessionOSMemoryFn = prevRelease })

	email := "user@example.com"
	devID := "dev-workbench"
	img := image.NewRGBA(image.Rect(0, 0, 1600, 900))
	img.SetRGBA(10, 10, color.RGBA{R: 60, G: 120, B: 200, A: 255})
	previewPath, err := devicePreviewPath(email, devID)
	if err != nil {
		t.Fatalf("devicePreviewPath: %v", err)
	}
	if err := writeDevicePreview(previewPath, img); err != nil {
		t.Fatalf("writeDevicePreview: %v", err)
	}

	var (
		destroyCalls  int
		recreateCalls int
		reloadedCh    = make(chan struct{}, 1)
	)
	a := &app{
		user:        client.User{ID: "u1", Email: email},
		devices:     []client.Device{{ID: devID}},
		closeToTray: true,
		tray:        newFakeTray(""),
		devicePreviews: map[string]devicePreviewState{
			devID: {Bitmap: ui.NewBitmap(img), CapturedAt: time.Now()},
		},
		trayMainWinDestroyFn: func() { destroyCalls++ },
		createMainWindowFn: func() *mygo.Window {
			recreateCalls++
			return nil
		},
	}
	a.updateFn = func(fn func()) {
		fn()
		if len(a.devicePreviews) > 0 {
			select {
			case reloadedCh <- struct{}{}:
			default:
			}
		}
	}

	if !a.shouldKeepAliveWithoutWindows() {
		t.Fatal("shouldKeepAliveWithoutWindows = false while closeToTray && tray != nil, want true")
	}

	a.hideToTray()
	if !a.mainWinHidden.Load() {
		t.Fatal("mainWinHidden = false after hideToTray")
	}
	if destroyCalls != 1 {
		t.Fatalf("tray main window destroy calls = %d, want 1", destroyCalls)
	}
	if len(a.devicePreviews) != 0 {
		t.Fatalf("devicePreviews len = %d after hideToTray, want 0", len(a.devicePreviews))
	}
	if releaseCalls.Load() != 1 {
		t.Fatalf("releaseSessionOSMemory calls = %d, want 1", releaseCalls.Load())
	}

	// Store preview while hidden in tray: must persist to disk without
	// repopulating in-memory devicePreviews.
	a.storeDevicePreview(email, devID, img)
	if len(a.devicePreviews) != 0 {
		t.Fatalf("storeDevicePreview populated in-memory cache while hidden: len=%d", len(a.devicePreviews))
	}

	// Reopening via focusWorkbenchForNewTab / showMainWindow must invoke
	// recreation and asynchronously reload crisp 1600x900 previews from disk.
	a.focusWorkbenchForNewTab()
	if a.mainWinHidden.Load() {
		t.Fatal("mainWinHidden = true after focusWorkbenchForNewTab")
	}
	if recreateCalls != 1 {
		t.Fatalf("createMainWindowFn calls = %d, want 1", recreateCalls)
	}
	select {
	case <-reloadedCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for devicePreviews to reload after showMainWindow")
	}
	got, ok := a.devicePreview(devID)
	if !ok || got.Bitmap == nil {
		t.Fatal("expected reloaded preview bitmap after showMainWindow")
	}

	// With closeToTray disabled, OnWindowAllClosed must not keep app alive.
	a.closeToTray = false
	if a.shouldKeepAliveWithoutWindows() {
		t.Fatal("shouldKeepAliveWithoutWindows = true when closeToTray=false, want false")
	}
}

func TestMainUpdateQueuePreservesFIFOOnMainThreadWithoutWindow(t *testing.T) {
	a := &app{}
	var (
		mu      sync.Mutex
		order   []int
		ranMain atomic.Int32
	)
	doneCh := make(chan struct{})
	a.mainUpdates.start(func(fn func()) {
		ranMain.Add(1)
		fn()
	})
	t.Cleanup(a.mainUpdates.close)

	const n = 32
	for i := 0; i < n; i++ {
		idx := i
		a.update(func() {
			mu.Lock()
			order = append(order, idx)
			if len(order) == n {
				close(doneCh)
			}
			mu.Unlock()
		})
	}

	select {
	case <-doneCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for mainUpdateQueue to drain")
	}
	if ranMain.Load() != n {
		t.Fatalf("main thread runner invocations = %d, want %d", ranMain.Load(), n)
	}
	mu.Lock()
	defer mu.Unlock()
	for i := 0; i < n; i++ {
		if order[i] != i {
			t.Fatalf("FIFO order violated at index %d: got %d", i, order[i])
		}
	}
}
