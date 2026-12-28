package main

import (
	"context"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/updatecache"
)

func TestUpdateProgressClamps(t *testing.T) {
	a := &app{}
	a.updates.downloaded = 5
	a.updates.total = 10
	if got := a.updateProgress(); got != 0.5 {
		t.Fatalf("updateProgress() = %v, want 0.5", got)
	}
	a.updates.downloaded = 20
	if got := a.updateProgress(); got != 1 {
		t.Fatalf("updateProgress() = %v, want 1", got)
	}
	a.updates.total = 0
	if got := a.updateProgress(); got != 0 {
		t.Fatalf("updateProgress() = %v, want 0 for unknown total", got)
	}
}

func TestUpdateSize(t *testing.T) {
	if got := updateSize(0); got != "—" {
		t.Fatalf("updateSize(0) = %q", got)
	}
	if got := updateSize(1024 * 1024); got != "1.0 MB" {
		t.Fatalf("updateSize(1MiB) = %q", got)
	}
}

func TestSelectLocalizedReleaseNotes(t *testing.T) {
	bilingual := `### 中文

- 修复隐私黑屏恢复问题
- 优化连接稳定性

### English

- Fix blackout curtain restoration
- Improve connection stability`

	if got := selectLocalizedReleaseNotes(bilingual, "zh-Hans"); got != "- 修复隐私黑屏恢复问题\n- 优化连接稳定性" {
		t.Fatalf("zh-Hans got = %q", got)
	}
	if got := selectLocalizedReleaseNotes(bilingual, "zh-CN"); got != "- 修复隐私黑屏恢复问题\n- 优化连接稳定性" {
		t.Fatalf("zh-CN got = %q", got)
	}
	if got := selectLocalizedReleaseNotes(bilingual, "en"); got != "- Fix blackout curtain restoration\n- Improve connection stability" {
		t.Fatalf("en got = %q", got)
	}
	if got := selectLocalizedReleaseNotes(bilingual, ""); got != "- Fix blackout curtain restoration\n- Improve connection stability" {
		t.Fatalf("empty locale got = %q", got)
	}

	withDownloads := "## Downloads\n\nDownload installer links\n\n" + bilingual
	if got := selectLocalizedReleaseNotes(withDownloads, "zh-Hans"); got != "- 修复隐私黑屏恢复问题\n- 优化连接稳定性" {
		t.Fatalf("withDownloads zh-Hans got = %q", got)
	}
	if got := selectLocalizedReleaseNotes(withDownloads, "en-US"); got != "- Fix blackout curtain restoration\n- Improve connection stability" {
		t.Fatalf("withDownloads en-US got = %q", got)
	}

	legacy := "- Fix crash\n- Improve speed"
	if got := selectLocalizedReleaseNotes(legacy, "zh-Hans"); got != legacy {
		t.Fatalf("legacy passthrough got = %q", got)
	}

	zhOnly := "### 中文\n\n- 仅中文说明"
	if got := selectLocalizedReleaseNotes(zhOnly, "en"); got != "- 仅中文说明" {
		t.Fatalf("zhOnly fallback got = %q", got)
	}

	enOnly := "### English\n\n- English only note"
	if got := selectLocalizedReleaseNotes(enOnly, "zh-Hans"); got != "- English only note" {
		t.Fatalf("enOnly fallback got = %q", got)
	}
}

func TestRecordUpdateProgressDoesNotSpikeSpeedDuringResumedPrefix(t *testing.T) {
	payload := make([]byte, 1000)
	srvDrop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") == "bytes=900-" {
			w.Header().Set("Content-Range", "bytes 900-999/1000")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(payload[900:])
			return
		}
		w.Header().Set("Content-Length", "1000")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload[:900])
		if hj, ok := w.(http.Hijacker); ok {
			if conn, _, err := hj.Hijack(); err == nil {
				_ = conn.Close()
			}
		}
	}))
	defer srvDrop.Close()

	cacheDir := filepath.Join(t.TempDir(), "updates")
	src := updatecache.NewResumableSource(updatecache.Options{
		CacheDir:         cacheDir,
		Client:           srvDrop.Client(),
		DisableAutoRetry: true,
	})

	rc1, err := src.Open(t.Context(), srvDrop.URL+"/pkg.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 2048)
	for {
		_, rerr := rc1.Read(buf)
		if rerr != nil {
			break
		}
	}
	_ = rc1.Close()

	rc2, err := src.Open(t.Context(), srvDrop.URL+"/pkg.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer rc2.Close()

	a := &app{}
	a.updates.source.Store(src)
	a.updates.downloadSeq = 1
	a.updates.phase = updateDownloading

	a.recordUpdateProgress(1, 900, 1000)
	if got := a.updateProgress(); got != 0.9 {
		t.Fatalf("updateProgress at resumed offset = %v, want 0.9", got)
	}
	if a.updates.speed != 0 {
		t.Fatalf("expected speed == 0 during resumed prefix replay, got %v", a.updates.speed)
	}

	// Simulate first live bytes arriving after the resumed prefix, then 300ms later.
	a.recordUpdateProgress(1, 910, 1000)
	a.updates.sampledAt = a.updates.sampledAt.Add(-500 * time.Millisecond)
	a.recordUpdateProgress(1, 960, 1000)
	if a.updates.speed <= 0 {
		t.Fatalf("expected positive download speed after resumed prefix, got %v", a.updates.speed)
	}
}

func TestUpdateControllerStallPreservesPartAndSetsError(t *testing.T) {
	payload := make([]byte, 32*1024)
	for i := range payload {
		payload[i] = byte((i*19 + 3) & 0xff)
	}
	partial := 16 * 1024
	var attempt atomic.Int32
	unblockStall := make(chan struct{})
	defer close(unblockStall)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempt.Add(1) == 1 {
			w.Header().Set("ETag", `"ctrl-stall"`)
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload[:partial])
			if fl, ok := w.(http.Flusher); ok {
				fl.Flush()
			}
			select {
			case <-r.Context().Done():
			case <-unblockStall:
			}
			return
		}
		w.Header().Set("ETag", `"ctrl-stall"`)
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", partial, len(payload)-1, len(payload)))
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)-partial))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(payload[partial:])
	}))
	defer srv.Close()

	cacheDir := filepath.Join(t.TempDir(), "updates")
	src := updatecache.NewResumableSource(updatecache.Options{
		CacheDir:         cacheDir,
		Client:           srv.Client(),
		StallTimeout:     80 * time.Millisecond,
		DisableAutoRetry: true,
	})

	var uiMu sync.Mutex
	phaseChanged := make(chan updatePhase, 8)
	a := &app{}
	a.updates.source.Store(src)
	a.updates.release = &mygo.Update{Version: "0.0.53"}
	a.updates.phase = updateAvailable
	a.updates.dispatchUI = func(fn func()) {
		uiMu.Lock()
		fn()
		p := a.updates.phase
		uiMu.Unlock()
		select {
		case phaseChanged <- p:
		default:
		}
	}
	a.updates.installRelease = func(ctx context.Context, _ *mygo.Update, onProgress func(downloaded, total int64)) error {
		rc, err := src.Open(ctx, srv.URL+"/pkg.tar.gz")
		if err != nil {
			return err
		}
		defer rc.Close()
		var total int64
		buf := make([]byte, 4096)
		for {
			n, rerr := rc.Read(buf)
			if n > 0 {
				total += int64(n)
				onProgress(total, int64(len(payload)))
			}
			if errors.Is(rerr, io.EOF) {
				return nil
			}
			if rerr != nil {
				return rerr
			}
		}
	}

	uiMu.Lock()
	a.downloadUpdate()
	uiMu.Unlock()

	deadline := time.After(5 * time.Second)
	for {
		select {
		case p := <-phaseChanged:
			if p == updateError {
				goto stalled
			}
			if p == updateAvailable {
				t.Fatal("stall erroneously reset phase to updateAvailable as if user canceled")
			}
		case <-deadline:
			t.Fatal("timed out waiting for stall to transition to updateError")
		}
	}

stalled:
	uiMu.Lock()
	errText := a.updates.errorText
	uiMu.Unlock()
	if !strings.Contains(errText, updatecache.ErrDownloadStalled.Error()) {
		t.Fatalf("errorText = %q, want stall error", errText)
	}
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		t.Fatalf("ReadDir cacheDir: %v", err)
	}
	hasPart := false
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".part") {
			hasPart = true
		}
	}
	if !hasPart {
		t.Fatal("expected .part file preserved after stall timeout")
	}

	// Retrying after stall resumes from .part and completes to updateReady.
	uiMu.Lock()
	a.retryUpdate()
	uiMu.Unlock()

	deadline = time.After(5 * time.Second)
	for {
		select {
		case p := <-phaseChanged:
			if p == updateReady {
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for retry after stall to reach updateReady")
		}
	}
}

func TestUpdateControllerCancelAndImmediateRestartSerializesInstallAndPurge(t *testing.T) {
	cacheDir := filepath.Join(t.TempDir(), "updates")
	src := updatecache.NewResumableSource(updatecache.Options{CacheDir: cacheDir})
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		t.Fatal(err)
	}

	var uiMu sync.Mutex
	var inFlight atomic.Int32
	var maxConcurrent atomic.Int32
	firstStarted := make(chan struct{})
	firstExited := atomic.Bool{}
	secondReady := make(chan struct{})
	var installCount atomic.Int32

	a := &app{}
	a.updates.source.Store(src)
	a.updates.release = &mygo.Update{Version: "0.0.53"}
	a.updates.phase = updateAvailable
	a.updates.dispatchUI = func(fn func()) {
		uiMu.Lock()
		fn()
		p := a.updates.phase
		uiMu.Unlock()
		if p == updateReady {
			select {
			case secondReady <- struct{}{}:
			default:
			}
		}
	}
	a.updates.installRelease = func(ctx context.Context, _ *mygo.Update, onProgress func(downloaded, total int64)) error {
		cur := inFlight.Add(1)
		defer inFlight.Add(-1)
		for {
			prev := maxConcurrent.Load()
			if cur <= prev || maxConcurrent.CompareAndSwap(prev, cur) {
				break
			}
		}

		n := installCount.Add(1)
		if n == 1 {
			_ = os.WriteFile(filepath.Join(cacheDir, "first.part"), []byte("partial1"), 0o600)
			close(firstStarted)
			<-ctx.Done()
			// Simulate wind-down latency before Install returns.
			time.Sleep(40 * time.Millisecond)
			firstExited.Store(true)
			return ctx.Err()
		}

		// Second download MUST NOT start until first exited AND its cancel purge completed!
		if !firstExited.Load() {
			return errors.New("second install started before first exited")
		}
		if _, err := os.Stat(filepath.Join(cacheDir, "first.part")); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("stale first.part still existed when second install started: %v", err)
		}
		secondPart := filepath.Join(cacheDir, "second.part")
		if err := os.WriteFile(secondPart, []byte("partial2"), 0o600); err != nil {
			return err
		}
		time.Sleep(30 * time.Millisecond)
		if _, err := os.Stat(secondPart); err != nil {
			return fmt.Errorf("second.part was clobbered by canceled first download purge: %v", err)
		}
		onProgress(100, 100)
		return nil
	}

	uiMu.Lock()
	a.downloadUpdate()
	uiMu.Unlock()

	<-firstStarted

	// Immediately cancel and restart on the UI thread.
	uiMu.Lock()
	a.cancelUpdateDownload()
	a.downloadUpdate()
	uiMu.Unlock()

	select {
	case <-secondReady:
	case <-time.After(5 * time.Second):
		uiMu.Lock()
		p, errText := a.updates.phase, a.updates.errorText
		uiMu.Unlock()
		t.Fatalf("timed out waiting for restarted download: phase=%v err=%q", p, errText)
	}

	if maxConcurrent.Load() != 1 {
		t.Fatalf("max concurrent installs = %d, want 1", maxConcurrent.Load())
	}
	if installCount.Load() != 2 {
		t.Fatalf("installCount = %d, want 2", installCount.Load())
	}
}

func TestRecordUpdateProgressMonotonicAndN4StateShowsSpeedAndActions(t *testing.T) {
	origLocale, origVersion, origIsDev := appLocale, appVersion, appIsDev
	appLocale = func() string { return "en" }
	appVersion = func() string { return "0.0.56" }
	appIsDev = func() bool { return false }
	t.Cleanup(func() {
		appLocale = origLocale
		appVersion = origVersion
		appIsDev = origIsDev
	})

	a := &app{}
	a.updates.downloadSeq = 3
	a.updates.phase = updateDownloading

	// Parallel network progress reports 6 MiB downloaded ahead of sequential copy (2 MiB).
	a.recordUpdateProgress(3, 6*1024*1024, 26*1024*1024)
	a.updates.sampledAt = a.updates.sampledAt.Add(-time.Second)
	a.recordUpdateProgress(3, 12*1024*1024, 26*1024*1024)
	// Stale lower sequential callback must NOT regress progress.
	a.recordUpdateProgress(3, 4*1024*1024, 26*1024*1024)
	if a.updates.downloaded != 12*1024*1024 {
		t.Fatalf("downloaded regressed to %d, want %d", a.updates.downloaded, 12*1024*1024)
	}
	if a.updates.speed <= 0 {
		t.Fatalf("expected positive speed, got %v", a.updates.speed)
	}

	st := a.buildN4UpdateState()
	if !strings.Contains(st.ProgressDetail, "MB/s") {
		t.Fatalf("N4 ProgressDetail = %q, want speed included", st.ProgressDetail)
	}
	acts := a.buildN4UpdateActions()
	if acts.Retry == nil || acts.Cancel == nil || acts.OpenURL == nil {
		t.Fatalf("expected N4 UpdateActions Retry/Cancel/OpenURL wired, got %+v", acts)
	}
}

func TestUpdateProgressCardUsesRingWithoutHorizontalBar(t *testing.T) {
	origLocale, origVersion, origIsDev := appLocale, appVersion, appIsDev
	appLocale = func() string { return "zh-CN" }
	appVersion = func() string { return "0.0.59" }
	appIsDev = func() bool { return false }
	t.Cleanup(func() {
		appLocale = origLocale
		appVersion = origVersion
		appIsDev = origIsDev
	})

	cases := []struct {
		name      string
		phase     updatePhase
		wantTexts []string
	}{
		{
			name:      "downloading",
			phase:     updateDownloading,
			wantTexts: []string{"5%", "下载进度 5%"},
		},
		{
			name:      "installing",
			phase:     updateInstalling,
			wantTexts: []string{"…", "正在安装更新…"},
		},
		{
			name:      "ready",
			phase:     updateReady,
			wantTexts: []string{"100%", "可以重启安装"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := &app{}
			a.updates.open = true
			a.updates.phase = tc.phase
			a.updates.release = &mygo.Update{
				Version: "0.0.61",
				Notes:   "### 中文\n\n- 修复自动解锁问题",
			}
			a.updates.downloaded = 1258291
			a.updates.total = 27472691
			a.updates.speed = 524288
			p := lightPalette(false, false)

			tt := ui.NewTester(func(c *ui.Context) {
				a.updateProgressCard(c, p)
			}, 520, 200)

			for _, want := range tc.wantTexts {
				if !tt.HasText(want) {
					t.Fatalf("expected ring/card text %q in rendered updateProgressCard, got texts: %v", want, tt.Texts())
				}
			}
			for _, acc := range tt.AccessAll() {
				if acc.Role == ui.RoleProgress {
					t.Fatalf("unexpected duplicate horizontal progress bar in updateProgressCard: %+v", acc)
				}
			}

			if tc.phase != updateInstalling {
				ttDrawer := ui.NewTester(func(c *ui.Context) {
					a.updateDrawerPanel(c, p)
				}, 560, 760)
				for _, want := range tc.wantTexts {
					if !ttDrawer.HasText(want) {
						t.Fatalf("expected %q in rendered updateDrawerPanel, got texts: %v", want, ttDrawer.Texts())
					}
				}
				for _, acc := range ttDrawer.AccessAll() {
					if acc.Role == ui.RoleProgress {
						t.Fatalf("unexpected duplicate horizontal progress bar in updateDrawerPanel: %+v", acc)
					}
				}
			}
		})
	}
}

func TestUpdateErrorDrawerGuidedUXClassicAndN4(t *testing.T) {
	setupSettingsTestLocale(t, "zh-Hans")
	isolateThemeHooksForTest(t)

	rawErr := `mygo: checking for updates: Get "https://github.com/Syngnat/deskpeer-updates/releases/latest/download/update-windows-amd64.json": context deadline exceeded`

	// 1. Classic 12T: localized header subtitle (NO duplicate raw English dump!), guided steps, technical details, Download on GitHub button.
	aClassic := newSettingsTestApp(appearanceDark)
	aClassic.accountPrefs.ThemePreset = "12t"
	aClassic.updates.open = true
	aClassic.updates.phase = updateError
	aClassic.updates.errorText = rawErr

	_, hdrTitle, hdrDetail := aClassic.updateDrawerCopy()
	if hdrTitle != "更新失败" || hdrDetail != "连接 GitHub 超时" {
		t.Fatalf("Classic header copy = (%q, %q), want (更新失败, 连接 GitHub 超时)", hdrTitle, hdrDetail)
	}
	if strings.Contains(hdrDetail, "context deadline exceeded") {
		t.Fatalf("Classic header subtitle must not dump raw English error: %q", hdrDetail)
	}

	pDark := darkPalette(false, false)
	ttClassic := ui.NewTester(func(c *ui.Context) {
		ui.Themed(c, pDark.uiTheme(c.Preferences())).Fill().Children(func() {
			aClassic.updateDrawerPanel(c, pDark)
		})
	}, 560, 760)

	for _, want := range []string{
		"更新失败",
		"连接 GitHub 超时",
		"建议解决步骤",
		"技术详情（反馈问题时可复制）",
		"context deadline exceeded",
		"前往 GitHub 下载",
		"重试",
		"关闭",
	} {
		if !ttClassic.HasText(want) {
			t.Fatalf("Classic error drawer missing %q; texts=%v", want, ttClassic.Texts())
		}
	}
	rawCount := 0
	for _, txt := range ttClassic.Texts() {
		if strings.Contains(txt, "context deadline exceeded") {
			rawCount++
		}
	}
	if rawCount != 1 {
		t.Fatalf("expected raw technical error to appear exactly once in Classic error drawer, got %d", rawCount)
	}

	// 2. N4: structured UpdateState + guided drawer with numbered steps, technical details, Copy, and Download on GitHub.
	aN4 := newSettingsTestApp(appearanceLight)
	aN4.accountPrefs.ThemePreset = PresetIDN4
	aN4.user = client.User{ID: "u-upd", Email: "dev@syngnat.top"}
	aN4.updates.open = true
	aN4.updates.phase = updateError
	aN4.updates.errorText = rawErr

	st := aN4.buildN4UpdateState()
	if st.Phase != uibridge.UpdatePhaseError || st.ErrorTitle != "连接 GitHub 超时" || len(st.ErrorSteps) < 2 || st.ErrorDetail != rawErr {
		t.Fatalf("unexpected N4 UpdateState: %+v", st)
	}
	acts := aN4.buildN4UpdateActions()
	if acts.CopyErrorDetail == nil || acts.OpenURL == nil || acts.Retry == nil {
		t.Fatalf("expected CopyErrorDetail, OpenURL, Retry wired on N4 UpdateActions")
	}

	ttN4 := ui.NewTester(func(c *ui.Context) {
		aN4.renderN4View(c)
	}, 1280, 800)
	for _, want := range []string{
		"更新失败",
		"连接 GitHub 超时",
		"建议解决步骤",
		"技术详情（反馈问题时可复制）",
		"context deadline exceeded",
		"前往 GitHub 下载",
		"重试",
		"关闭",
	} {
		if !ttN4.HasText(want) {
			t.Fatalf("N4 error drawer missing %q; texts=%v", want, ttN4.Texts())
		}
	}
}

func TestDumpUpdateErrorScreenshots(t *testing.T) {
	dumpDir := strings.TrimSpace(os.Getenv("DESKPEER_DUMP_UPDATE_ERR_PNG_DIR"))
	if dumpDir == "" {
		t.Skip("set DESKPEER_DUMP_UPDATE_ERR_PNG_DIR to export update error preview PNGs")
	}
	setupSettingsTestLocale(t, "zh-Hans")
	isolateThemeHooksForTest(t)
	origVersion := appVersion
	appVersion = func() string { return "0.0.60" }
	t.Cleanup(func() { appVersion = origVersion })

	rawErr := `mygo: checking for updates: Get "https://github.com/Syngnat/deskpeer-updates/releases/latest/download/update-windows-amd64.json": context deadline exceeded`

	savePNG := func(name string, view func(*ui.Context), w, h int) {
		img := ui.Render(view, w, h, 2)
		if img == nil || img.Bounds().Dx() == 0 || img.Bounds().Dy() == 0 {
			t.Fatalf("empty render for %s", name)
		}
		_ = os.MkdirAll(dumpDir, 0o755)
		outPath := filepath.Join(dumpDir, name+".png")
		f, err := os.Create(outPath)
		if err != nil {
			t.Fatalf("create %s: %v", outPath, err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatalf("encode %s: %v", outPath, err)
		}
	}

	makeApp := func(preset string, appearance int) *app {
		a := newSettingsTestApp(appearance)
		a.accountPrefs.ThemePreset = preset
		a.user = client.User{ID: "u-upd-preview", Email: "dev@syngnat.top"}
		a.signalOnline = true
		a.signalRTTMs = 18
		a.activeNav = navSettings
		a.settingsCategory = settingsCatNetwork
		a.updates.open = true
		a.updates.phase = updateError
		a.updates.errorText = rawErr
		return a
	}

	// 1. Classic 12T dark theme with update error drawer open
	classicDark := makeApp("12t", appearanceDark)
	savePNG("classic_update_error_dark", func(c *ui.Context) {
		classicDark.view(c)
	}, 1280, 800)

	// 2. N4 light theme with update error drawer open
	n4Light := makeApp(PresetIDN4, appearanceLight)
	savePNG("n4_update_error_light", func(c *ui.Context) {
		n4Light.renderN4View(c)
	}, 1280, 800)

	// 3. N4 dark theme with update error drawer open
	n4Dark := makeApp(PresetIDN4, appearanceDark)
	savePNG("n4_update_error_dark", func(c *ui.Context) {
		n4Dark.renderN4View(c)
	}, 1280, 800)
}

func TestParseReleaseNotesUserFacingAndTechnicalSeparation(t *testing.T) {
	legacyVerbose := `## Downloads
- [Installer](https://example.com/setup.exe)

### 中文

- 优化 P2P 移动鼠标时的画面流畅度与清晰度：
  - **被控端零拷贝跳过**：` + "`rawFramePacer`" + ` 收紧为 ` + "`cap = 3`" + ` 并消除 ` + "`ScreenCaptureKit`" + ` 锁争用；
  - **控制端非阻塞上屏**：桌面控制端视频展示循环改为非阻塞最新帧合并上屏，并缓存 N4 会话 UI 视图快照与独立深拷贝后台预览帧，防止高频鼠标阻塞渲染线程；
- 修复 Windows 11 隐私黑屏后无法点击的问题：
  - 补齐 ` + "`WS_DISABLED`" + ` 与 ` + "`input_windows.go`" + ` 在 ` + "`ERROR_BUSY`" + ` 时自动重建输入线程；
- **新增**：支持在同窗口内通过多标签同时控制多台电脑。

#### 技术细节
- 内部重构 ` + "`rtpSendQueue`" + ` 并添加回归单测。

### English

- Improved: Smoother P2P frame pacing when moving the mouse.
- Fixed: Windows 11 privacy curtain blocking clicks.
- New: **Multi-tab control**: Connect to multiple computers side-by-side in one window.

#### Technical Details
- Refactored ` + "`rtpSendQueue`" + ` and added unit tests.`

	zh := parseReleaseNotes(legacyVerbose, "zh-Hans")
	if len(zh.Items) != 3 {
		t.Fatalf("zh items count = %d, want 3: %+v", len(zh.Items), zh.Items)
	}
	if zh.Items[0].Category != uibridge.ReleaseNoteImprove || strings.HasSuffix(zh.Items[0].Body, "：") {
		t.Fatalf("item[0] = %+v", zh.Items[0])
	}
	if zh.Items[1].Category != uibridge.ReleaseNoteFix {
		t.Fatalf("item[1] = %+v, want fix category", zh.Items[1])
	}
	if zh.Items[2].Category != uibridge.ReleaseNoteFeature || zh.Items[2].Title != "" || strings.Contains(zh.Items[2].Body, "**") || strings.Contains(zh.Items[2].Body, "新增") {
		t.Fatalf("item[2] = %+v", zh.Items[2])
	}
	for _, leaked := range []string{"rawFramePacer", "cap = 3", "WS_DISABLED", "input_windows.go", "rtpSendQueue", "Downloads", "Installer", "English"} {
		if strings.Contains(zh.PlainText, leaked) {
			t.Fatalf("user-facing zh plain text leaked developer/other-locale token %q:\n%s", leaked, zh.PlainText)
		}
	}
	if !strings.Contains(zh.TechnicalNotes, "rawFramePacer") || !strings.Contains(zh.TechnicalNotes, "rtpSendQueue") {
		t.Fatalf("expected technical details to preserve folded & explicit dev notes, got:\n%s", zh.TechnicalNotes)
	}

	en := parseReleaseNotes(legacyVerbose, "en-US")
	if len(en.Items) != 3 {
		t.Fatalf("en items count = %d, want 3: %+v", len(en.Items), en.Items)
	}
	if en.Items[0].Category != uibridge.ReleaseNoteImprove || en.Items[1].Category != uibridge.ReleaseNoteFix || en.Items[2].Category != uibridge.ReleaseNoteFeature {
		t.Fatalf("en categories = %+v", en.Items)
	}
	if en.Items[2].Title != "Multi-tab control" || en.Items[2].Body != "Connect to multiple computers side-by-side in one window." {
		t.Fatalf("en bold lead-in parse failed: %+v", en.Items[2])
	}
	if strings.Contains(en.PlainText, "rtpSendQueue") || strings.Contains(en.PlainText, "中文") {
		t.Fatalf("en plain text leaked dev/zh text:\n%s", en.PlainText)
	}
	if !strings.Contains(en.TechnicalNotes, "rtpSendQueue") {
		t.Fatalf("en technical notes missing explicit technical section: %q", en.TechnicalNotes)
	}

	// Inline Markdown bold and code should produce structured RichText spans without raw markers.
	inline := parseReleaseNotes("### 中文\n\n- 新增：支持在 **OpenWrt / iStoreOS** 部署并运行 `deskpeer-wol` 唤醒服务。", "zh-Hans")
	if len(inline.Items) != 1 || len(inline.Items[0].BodySpans) < 4 {
		t.Fatalf("expected inline rich spans, got %+v", inline.Items)
	}
	foundBold := false
	foundCode := false
	for _, sp := range inline.Items[0].BodySpans {
		if sp.Bold && sp.Text == "OpenWrt / iStoreOS" {
			foundBold = true
		}
		if sp.Code && sp.Text == "deskpeer-wol" {
			foundCode = true
		}
		if strings.Contains(sp.Text, "**") || strings.Contains(sp.Text, "`") {
			t.Fatalf("raw markdown marker leaked into span: %+v", sp)
		}
	}
	if !foundBold || !foundCode {
		t.Fatalf("expected both bold and code spans parsed, got %+v", inline.Items[0].BodySpans)
	}
}

func TestUpdateDrawerN4And12THideRawMarkdownAndOtherLocale(t *testing.T) {
	setupSettingsTestLocale(t, "zh-Hans")
	isolateThemeHooksForTest(t)

	rawNotes := `### 中文

- 新增：**跨公网远程开机**：支持在软路由一键部署唤醒网关，出门也能唤醒家中电脑。
  - 内部通过 ` + "`AF_PACKET`" + ` 与 ` + "`internal/wol/l2_linux.go`" + ` 发送二层魔术帧。

### English

- New: Cross-network Wake-on-LAN gateway for OpenWrt routers.`

	for _, preset := range []string{"12t", PresetIDN4} {
		t.Run(preset, func(t *testing.T) {
			a := newSettingsTestApp(appearanceDark)
			a.accountPrefs.ThemePreset = preset
			a.user = client.User{ID: "u-notes", Email: "u@example.com"}
			a.updates.open = true
			a.updates.phase = updateAvailable
			a.updates.release = &mygo.Update{Version: "0.0.66", Notes: rawNotes}
			a.availableUpdateVersion = "v0.0.66"

			tt := ui.NewTesterWith(func(c *ui.Context) {
				if preset == PresetIDN4 {
					a.renderN4View(c)
				} else {
					a.view(c)
				}
			}, 1280, 800, ui.TesterOptions{})

			if !tt.HasText("跨公网远程开机") {
				t.Fatalf("%s: expected user-facing Chinese title in update drawer", preset)
			}
			if !tt.HasText("查看技术细节") {
				t.Fatalf("%s: expected collapsed technical details toggle button", preset)
			}
			for _, forbidden := range []string{"### 中文", "### English", "Cross-network Wake-on-LAN", "AF_PACKET", "internal/wol/l2_linux.go", "**", "vv0.0.66"} {
				if tt.HasText(forbidden) {
					t.Fatalf("%s: update drawer leaked raw markdown / other locale / dev token / double-v %q", preset, forbidden)
				}
			}
			if preset == PresetIDN4 {
				if !tt.HasText("v0.0.66") {
					t.Fatalf("n4: expected single-v update badge v0.0.66, texts=%v", tt.Texts())
				}
				a.updates.phase = updateDownloading
				ttDL := ui.NewTesterWith(func(c *ui.Context) { a.renderN4View(c) }, 1280, 800, ui.TesterOptions{})
				if ttDL.HasText("vv0.0.66") || !ttDL.HasText("v0.0.66") {
					t.Fatalf("n4 downloading: expected single-v v0.0.66 without vv0.0.66, texts=%v", ttDL.Texts())
				}
				a.updates.phase = updateAvailable
			}

			// Expanding technical details should reveal them on demand.
			tt.Click("查看技术细节")
			if !tt.HasText("AF_PACKET") {
				t.Fatalf("%s: expected technical details after clicking toggle", preset)
			}
			if !tt.HasText("收起技术细节") {
				t.Fatalf("%s: expected hide toggle label after expanding", preset)
			}
		})
	}
}
