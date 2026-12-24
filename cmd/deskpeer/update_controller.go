package main

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/netproxy"
	"syngnat.top/deskpeer/internal/updatecache"
)

func init() {
	// Keep OS proxy auto-detection (Windows WPAD, macOS, Linux GIO) in the
	// desktop binary without pulling mygo/netproxy -> purego into the static
	// Linux/OpenWrt standalone deskpeer-agent build.
	updatecache.SetSystemProxyFunc(netproxy.Proxy)
}

type updatePhase uint8

const (
	updateIdle updatePhase = iota
	updateChecking
	updateAvailable
	updateDownloading
	updateInstalling
	updateReady
	updateUpToDate
	updateError
	updateDisabled
)

type updateState struct {
	checkInFlight   atomic.Bool
	busyPhase       atomic.Bool
	source          atomic.Pointer[updatecache.ResumableSource]
	installMu       sync.Mutex
	activeSeq       atomic.Uint64
	purgeThroughSeq atomic.Uint64
	purgedSeq       uint64

	// Optional test hooks; nil in production.
	installRelease func(ctx context.Context, release *mygo.Update, onProgress func(downloaded, total int64)) error
	dispatchUI     func(fn func())

	open               bool
	showTechnicalNotes bool
	phase              updatePhase
	release            *mygo.Update
	signedManifest     *updatecache.SignedManifest
	errorText          string

	downloaded  int64
	total       int64
	speed       float64
	startedAt   time.Time
	sampledAt   time.Time
	lastBytes   int64
	downloadSeq uint64

	cancel context.CancelFunc
}

func (a *app) ensureUpdateSource() *updatecache.ResumableSource {
	if src := a.updates.source.Load(); src != nil {
		return src
	}
	src := updatecache.NewResumableSource(updatecache.Options{
		Proxy:      a.localPrefs.UpdateProxy,
		SourceMode: a.localPrefs.UpdateSource,
		// Self-hosters can point at their own mirror without rebuilding.
		MirrorBase: strings.TrimSpace(os.Getenv("DESKPEER_UPDATE_MIRROR")),
		OnProgress: func(downloaded, total int64) {
			seq := a.updates.activeSeq.Load()
			if seq == 0 {
				return
			}
			a.dispatchUpdateUI(func() { a.recordUpdateProgress(seq, downloaded, total) })
		},
	})
	if a.updates.source.CompareAndSwap(nil, src) {
		mygo.Updater.SetSource(src)
		return src
	}
	return a.updates.source.Load()
}

// setUpdateSourceMode persists the download-source preference (mirror first with
// GitHub fallback / mirror only / GitHub only) and applies it to the live source.
func (a *app) setUpdateSourceMode(mode string) {
	norm := updatecache.NormalizeSourceMode(mode)
	a.localPrefs.UpdateSource = norm
	_ = saveLocalPrefs(a.localPrefs)
	if src := a.updates.source.Load(); src != nil {
		src.SetSourceMode(norm)
	}
	a.showToast(tr("Download source updated."), badgeSuccess)
}

func (a *app) applyUpdateProxyConfig(cfg updatecache.ProxyConfig) error {
	norm := cfg.Normalize()
	if err := norm.Validate(); err != nil {
		return err
	}
	a.localPrefs.UpdateProxy = norm
	if err := saveLocalPrefs(a.localPrefs); err != nil {
		return err
	}
	if src := a.updates.source.Load(); src != nil {
		return src.SetProxy(norm)
	}
	return nil
}

func (a *app) resumedUpdateBytes() int64 {
	if src := a.updates.source.Load(); src != nil {
		return src.ActiveResumedBytes()
	}
	return 0
}

func (a *app) purgeUpdateCache() {
	if src := a.updates.source.Load(); src != nil {
		_ = src.PurgeAll()
	}
}

func (a *app) dispatchUpdateUI(fn func()) {
	if a.updates.dispatchUI != nil {
		a.updates.dispatchUI(fn)
		return
	}
	a.update(fn)
}

func (a *app) applyPendingUpdatePurgeLocked() {
	target := a.updates.purgeThroughSeq.Load()
	if target > a.updates.purgedSeq {
		a.purgeUpdateCache()
		a.updates.purgedSeq = target
	}
}

func (a *app) startUpdateChecks() {
	if a.applyUpdatePreview() {
		return
	}
	a.ensureUpdateSource()
	go func() {
		cleanDesktopUpdateLeftoversAsync()
		if canMoveMacAppToApplications() {
			a.update(func() {
				if !a.hostApprovalOpen {
					a.macInstallPromptOpen = true
				}
			})
		}
		if !a.desktopUpdaterEnabled() {
			return
		}
		time.Sleep(10 * time.Second)
		a.checkForUpdates(false)
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			a.checkForUpdates(false)
		}
	}()
}

func (a *app) openUpdateDrawer() {
	a.updates.open = true
	a.updates.showTechnicalNotes = false
	switch a.updates.phase {
	case updateChecking, updateAvailable, updateDownloading, updateInstalling, updateReady, updateError, updateDisabled:
		return
	default:
		a.checkForUpdates(true)
	}
}

func (a *app) checkForUpdates(show bool) {
	a.ensureUpdateSource()
	if !show && a.updates.busyPhase.Load() {
		return
	}
	if !a.updates.checkInFlight.CompareAndSwap(false, true) {
		if show {
			a.update(func() { a.updates.open = true })
		}
		return
	}
	proceed := true
	a.update(func() {
		if show {
			a.updates.open = true
		}
		if a.updates.phase == updateDownloading || a.updates.phase == updateInstalling || a.updates.phase == updateReady {
			proceed = false
			return
		}
		a.updates.phase = updateChecking
		a.updates.errorText = ""
	})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		release, manifest, err := a.checkDesktopUpdate(ctx)
		a.updates.checkInFlight.Store(false)
		a.update(func() {
			if !proceed || a.updates.phase == updateDownloading || a.updates.phase == updateInstalling || a.updates.phase == updateReady {
				return
			}
			a.applyUpdateCheckWithManifest(release, manifest, err)
		})
	}()
}

func (a *app) applyUpdateCheck(release *mygo.Update, err error) {
	a.applyUpdateCheckWithManifest(release, nil, err)
}

func (a *app) applyUpdateCheckWithManifest(release *mygo.Update, manifest *updatecache.SignedManifest, err error) {
	switch {
	case errors.Is(err, mygo.ErrUpdatesDisabled):
		a.updates.phase = updateDisabled
		a.updates.release = nil
		a.updates.signedManifest = nil
		a.updates.errorText = disabledUpdateMessage(currentInstallIssue())
		a.availableUpdateVersion = ""
	case err != nil:
		a.updates.phase = updateError
		a.updates.release = nil
		a.updates.signedManifest = nil
		a.updates.errorText = err.Error()
		a.availableUpdateVersion = ""
	case release == nil:
		a.updates.phase = updateUpToDate
		a.updates.release = nil
		a.updates.signedManifest = nil
		a.updates.errorText = ""
		a.availableUpdateVersion = ""
	default:
		a.updates.phase = updateAvailable
		a.updates.release = release
		a.updates.signedManifest = manifest
		a.updates.errorText = ""
		a.availableUpdateVersion = "v" + strings.TrimPrefix(strings.TrimSpace(release.Version), "v")
	}
}

func (a *app) updateBadgeState() (string, bool) {
	switch a.updates.phase {
	case updateChecking:
		return tr("Checking for updates…"), false
	case updateAvailable:
		if a.availableUpdateVersion != "" {
			return trf("Update available: %s", a.availableUpdateVersion), true
		}
	case updateDownloading:
		return trf("Downloading update %d%%", int(a.updateProgress()*100)), true
	case updateInstalling:
		return tr("Installing update…"), true
	case updateReady:
		return tr("Restart to update"), true
	}
	if a.availableUpdateVersion != "" {
		return trf("Update available: %s", a.availableUpdateVersion), true
	}
	return tr("Check for updates"), false
}

func (a *app) updateProgress() float64 {
	if a.updates.total <= 0 || a.updates.downloaded <= 0 {
		return 0
	}
	value := float64(a.updates.downloaded) / float64(a.updates.total)
	if value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return value
}

func (a *app) downloadUpdate() {
	if a.updates.release == nil {
		return
	}
	if a.updates.phase != updateAvailable && a.updates.phase != updateError {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	release := a.updates.release
	manifest := a.updates.signedManifest
	a.updates.downloadSeq++
	seq := a.updates.downloadSeq
	a.updates.activeSeq.Store(seq)
	a.updates.phase = updateDownloading
	a.updates.busyPhase.Store(true)
	a.updates.errorText = ""
	a.updates.downloaded = 0
	a.updates.total = 0
	a.updates.speed = 0
	a.updates.startedAt = time.Now()
	a.updates.sampledAt = time.Time{}
	a.updates.lastBytes = 0
	a.updates.cancel = cancel

	go func() {
		a.updates.installMu.Lock()
		defer a.updates.installMu.Unlock()

		a.applyPendingUpdatePurgeLocked()
		if ctx.Err() != nil || a.updates.activeSeq.Load() != seq {
			return
		}

		err := a.installDesktopUpdate(ctx, release, manifest, func(downloaded, total int64) {
			a.dispatchUpdateUI(func() { a.recordUpdateProgress(seq, downloaded, total) })
		})
		userCanceled := ctx.Err() != nil
		switch {
		case userCanceled:
			if target := a.updates.purgeThroughSeq.Load(); target > a.updates.purgedSeq {
				a.purgeUpdateCache()
				a.updates.purgedSeq = target
			} else {
				a.purgeUpdateCache()
			}
		case err == nil:
			a.purgeUpdateCache()
		default:
			var dlErr *updatecache.DownloadError
			if !errors.As(err, &dlErr) {
				a.purgeUpdateCache()
			}
		}
		a.dispatchUpdateUI(func() {
			if a.updates.downloadSeq != seq {
				return
			}
			a.updates.cancel = nil
			switch {
			case userCanceled:
				a.updates.phase = updateAvailable
				a.updates.busyPhase.Store(false)
				a.updates.errorText = ""
				a.updates.downloaded = 0
				a.updates.total = 0
				a.updates.speed = 0
			case err != nil:
				a.updates.phase = updateError
				a.updates.busyPhase.Store(false)
				a.updates.errorText = err.Error()
			default:
				a.updates.phase = updateReady
				a.updates.busyPhase.Store(true)
				if a.updates.total > 0 {
					a.updates.downloaded = a.updates.total
				}
			}
		})
	}()
}

func (a *app) recordUpdateProgress(seq uint64, downloaded, total int64) {
	if a.updates.downloadSeq != seq || (a.updates.phase != updateDownloading && a.updates.phase != updateInstalling) {
		return
	}
	// Parallel multi-range downloads report aggregate network progress ahead of
	// mygo's sequential io.Copy reader; keep displayed progress monotonic.
	if downloaded < a.updates.downloaded && (total <= 0 || a.updates.total <= 0 || total == a.updates.total) {
		downloaded = a.updates.downloaded
	}
	now := time.Now()
	if a.updates.startedAt.IsZero() {
		a.updates.startedAt = now
	}
	resumed := a.resumedUpdateBytes()
	if resumed > 0 && downloaded <= resumed {
		a.updates.sampledAt = time.Time{}
		a.updates.lastBytes = downloaded
		a.updates.speed = 0
	} else if a.updates.sampledAt.IsZero() {
		a.updates.sampledAt = now
		a.updates.lastBytes = downloaded
	} else if elapsed := now.Sub(a.updates.sampledAt).Seconds(); elapsed >= 0.25 {
		rate := float64(downloaded-a.updates.lastBytes) / elapsed
		if rate < 0 {
			rate = 0
		}
		if a.updates.speed > 0 {
			a.updates.speed = a.updates.speed*0.7 + rate*0.3
		} else {
			a.updates.speed = rate
		}
		a.updates.sampledAt = now
		a.updates.lastBytes = downloaded
	}
	a.updates.downloaded = downloaded
	if total > 0 {
		a.updates.total = total
	}
	if total > 0 && downloaded >= total {
		a.updates.phase = updateInstalling
		a.updates.busyPhase.Store(true)
	}
}

func (a *app) retryUpdate() {
	if a.updates.release != nil {
		a.downloadUpdate()
		return
	}
	a.checkForUpdates(true)
}

func (a *app) openUpdateReleasesPage() {
	go func() {
		_ = mygo.Shell.OpenExternal("https://github.com/Syngnat/deskpeer/releases/latest")
	}()
}

func (a *app) cancelUpdateDownload() {
	a.updates.downloadSeq++
	cancelSeq := a.updates.downloadSeq
	a.updates.activeSeq.Store(cancelSeq)
	a.updates.purgeThroughSeq.Store(cancelSeq)
	if a.updates.cancel != nil {
		a.updates.cancel()
		a.updates.cancel = nil
	}
	a.updates.phase = updateAvailable
	a.updates.busyPhase.Store(false)
	a.updates.errorText = ""
	a.updates.downloaded = 0
	a.updates.total = 0
	a.updates.speed = 0

	go func() {
		a.updates.installMu.Lock()
		defer a.updates.installMu.Unlock()
		a.applyPendingUpdatePurgeLocked()
	}()
}

func (a *app) restartForUpdate() {
	if a.updates.phase != updateReady {
		return
	}
	if recovered, verr := verifyInstalledDesktopExecutable(); verr != nil {
		a.updates.phase = updateError
		a.updates.busyPhase.Store(false)
		a.updates.errorText = verr.Error()
		return
	} else if recovered {
		a.updates.phase = updateError
		a.updates.busyPhase.Store(false)
		a.updates.errorText = "updated DeskPeer executable vanished (likely quarantined by antivirus); restored previous executable — add DeskPeer install folder to antivirus exclusions and retry"
		return
	}
	a.closeSession()
	a.stopManagedAgentAndWait()
	if a.relaunchMacAfterUpdate() {
		return
	}
	mygo.App.Relaunch()
}

func (a *app) moveMacAppToApplications() {
	if a.macInstallBusy || !canMoveMacAppToApplications() {
		return
	}
	a.macInstallBusy = true
	a.macInstallError = ""
	go func() {
		a.closeSession()
		a.stopManagedAgentAndWait()
		_, err := installMacAppToApplications()
		a.update(func() {
			a.macInstallBusy = false
			if err != nil {
				a.macInstallError = err.Error()
				if a.updates.phase == updateDisabled {
					a.updates.errorText = disabledUpdateMessage(currentInstallIssue()) + "\n\n" + err.Error()
				}
				return
			}
			a.macInstallPromptOpen = false
			a.quitFromTray()
		})
	}()
}

func (a *app) applyUpdatePreview() bool {
	if !mygo.IsDev() {
		return false
	}
	mode := strings.ToLower(strings.TrimSpace(os.Getenv("DESKPEER_UPDATE_PREVIEW")))
	if mode == "" {
		return false
	}
	const notes = "- 安装包保持精简，下载和更新更快。\n- VP9/VP8 连接更稳，改善丢包恢复和控制端解码。\n- 文件剪贴板支持双向复制粘贴与传输回执。"
	release := &mygo.Update{Version: "0.0.9", Notes: notes}
	a.update(func() {
		a.updates.release = release
		a.availableUpdateVersion = "v0.0.9"
		a.updates.open = true
		switch mode {
		case "available":
			a.updates.phase = updateAvailable
		case "downloading":
			a.updates.phase = updateDownloading
			a.updates.downloaded = 11_200_000
			a.updates.total = 16_600_000
			a.updates.speed = 1.8 * 1024 * 1024
		case "ready":
			a.updates.phase = updateReady
			a.updates.downloaded = 16_600_000
			a.updates.total = 16_600_000
		default:
			a.updates.phase = updateAvailable
		}
	})
	return true
}
