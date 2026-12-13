package main

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"syngnat.top/deskpeer/internal/buildinfo"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/updatecache"
)

func (a *app) desktopSelfUpdateEnabled() bool {
	if a == nil {
		return false
	}
	if a.remoteHostCheckFn != nil {
		return true
	}
	return mygo.Updater.Enabled()
}

func (a *app) publishDesktopUpdaterState() {
	if a == nil {
		return
	}
	a.publishDesktopUpdaterStateWithBusy(a.updates.busyPhase.Load() || a.remoteHostUpdateBusy.Load())
}

func (a *app) publishDesktopUpdaterStateWithBusy(busy bool) {
	if a == nil || a.quitting.Load() {
		return
	}
	_ = hostsession.SaveDesktopUpdaterState(hostsession.DesktopUpdaterStatePath(), hostsession.DesktopUpdaterState{
		PID:        os.Getpid(),
		AppVersion: buildinfo.NormalizeVersion(appVersion()),
		Enabled:    a.desktopSelfUpdateEnabled(),
		Busy:       busy,
		UpdatedAt:  time.Now().UTC().Unix(),
	})
}

func (a *app) clearDesktopUpdaterState() {
	_ = hostsession.ClearDesktopUpdaterState(hostsession.DesktopUpdaterStatePath())
}

func (a *app) pollRemoteHostUpdateCommand() {
	if a == nil || a.quitting.Load() {
		return
	}
	cmd, err := hostsession.LoadRemoteUpdateCommand(hostsession.RemoteUpdateCommandPath())
	if err != nil || !cmd.Live(time.Now()) {
		return
	}
	a.remoteHostUpdateMu.Lock()
	if cmd.RequestID == a.remoteHostUpdateReqID {
		a.remoteHostUpdateMu.Unlock()
		return
	}
	a.remoteHostUpdateReqID = cmd.RequestID
	a.remoteHostUpdateMu.Unlock()

	_ = hostsession.ClearRemoteUpdateCommand(hostsession.RemoteUpdateCommandPath())
	if !a.remoteHostUpdateBusy.CompareAndSwap(false, true) {
		return
	}
	go a.executeRemoteHostUpdate(cmd)
}

func (a *app) writeRemoteHostUpdateStatus(reqID, phase, targetVersion string, progress int, errMsg string) {
	_ = hostsession.SaveRemoteUpdateStatus(hostsession.RemoteUpdateStatusPath(), hostsession.RemoteUpdateStatus{
		RequestID:      reqID,
		Phase:          phase,
		CurrentVersion: buildinfo.NormalizeVersion(appVersion()),
		TargetVersion:  buildinfo.NormalizeVersion(targetVersion),
		Progress:       progress,
		Error:          strings.TrimSpace(errMsg),
		UpdatedAt:      time.Now().UTC().Unix(),
	})
}

func (a *app) executeRemoteHostUpdate(cmd hostsession.RemoteUpdateCommand) {
	a.publishDesktopUpdaterStateWithBusy(true)
	defer func() {
		a.publishDesktopUpdaterStateWithBusy(a.updates.busyPhase.Load())
		a.remoteHostUpdateBusy.Store(false)
	}()

	// Refuse while actively being remote-controlled so an active operator is never dropped mid-session.
	if st, err := hostsession.LoadState(hostsession.StatePath()); err == nil && st.Live(time.Now()) {
		a.writeRemoteHostUpdateStatus(cmd.RequestID, protocol.RemoteUpdatePhaseSkipped, cmd.TargetVersion, 0, "设备正在远程会话中，请先断开再更新")
		return
	}
	if a.updates.busyPhase.Load() {
		a.writeRemoteHostUpdateStatus(cmd.RequestID, protocol.RemoteUpdatePhaseSkipped, cmd.TargetVersion, 0, "本机正在执行更新，请稍候")
		return
	}

	a.writeRemoteHostUpdateStatus(cmd.RequestID, protocol.RemoteUpdatePhaseChecking, cmd.TargetVersion, 0, "")
	a.ensureUpdateSource()

	checkFn := a.remoteHostCheckFn
	if checkFn == nil {
		checkFn = func(ctx context.Context) (*mygo.Update, error) {
			return mygo.Updater.Check(ctx)
		}
	}
	checkCtx, cancelCheck := context.WithTimeout(context.Background(), 45*time.Second)
	release, err := checkFn(checkCtx)
	cancelCheck()
	if err != nil {
		msg := err.Error()
		if errors.Is(err, mygo.ErrUpdatesDisabled) {
			msg = disabledUpdateMessage(currentInstallIssue())
		}
		a.writeRemoteHostUpdateStatus(cmd.RequestID, protocol.RemoteUpdatePhaseFailed, cmd.TargetVersion, 0, msg)
		return
	}
	if release == nil {
		a.writeRemoteHostUpdateStatus(cmd.RequestID, protocol.RemoteUpdatePhaseUpToDate, "", 100, "")
		return
	}

	targetVer := buildinfo.NormalizeVersion(release.Version)
	a.writeRemoteHostUpdateStatus(cmd.RequestID, protocol.RemoteUpdatePhaseDownloading, targetVer, 0, "")

	installFn := a.updates.installRelease
	if installFn == nil {
		installFn = func(ctx context.Context, rel *mygo.Update, onProgress func(downloaded, total int64)) error {
			return rel.Install(ctx, onProgress)
		}
	}

	a.updates.installMu.Lock()
	a.updates.busyPhase.Store(true)
	installCtx, cancelInstall := context.WithTimeout(context.Background(), 10*time.Minute)
	lastPct := -1
	lastEmit := time.Time{}
	installErr := installFn(installCtx, release, func(downloaded, total int64) {
		if total <= 0 {
			return
		}
		pct := int((downloaded * 100) / total)
		if pct < 0 {
			pct = 0
		} else if pct > 100 {
			pct = 100
		}
		if pct >= 100 {
			if lastPct < 100 {
				lastPct = 100
				a.writeRemoteHostUpdateStatus(cmd.RequestID, protocol.RemoteUpdatePhaseInstalling, targetVer, 100, "")
			}
			return
		}
		if pct-lastPct >= 5 || lastEmit.IsZero() || time.Since(lastEmit) >= time.Second {
			lastPct = pct
			lastEmit = time.Now()
			a.writeRemoteHostUpdateStatus(cmd.RequestID, protocol.RemoteUpdatePhaseDownloading, targetVer, pct, "")
		}
	})
	cancelInstall()

	if installErr != nil {
		var dlErr *updatecache.DownloadError
		if !errors.As(installErr, &dlErr) {
			a.purgeUpdateCache()
		}
		a.updates.busyPhase.Store(false)
		a.updates.installMu.Unlock()
		a.writeRemoteHostUpdateStatus(cmd.RequestID, protocol.RemoteUpdatePhaseFailed, targetVer, 0, installErr.Error())
		return
	}
	a.purgeUpdateCache()
	a.updates.installMu.Unlock()

	a.dispatchUpdateUI(func() {
		a.updates.release = release
		a.updates.phase = updateReady
		a.updates.busyPhase.Store(true)
		a.availableUpdateVersion = "v" + targetVer
	})

	a.writeRemoteHostUpdateStatus(cmd.RequestID, protocol.RemoteUpdatePhaseRestarting, targetVer, 100, "")
	if a.remoteHostRestartFn != nil {
		a.remoteHostRestartFn()
		return
	}
	// Give local deskpeer-agent time to relay the final "restarting" status frame over WS.
	time.Sleep(500 * time.Millisecond)
	a.dispatchUpdateUI(func() {
		a.restartForUpdate()
	})
}
