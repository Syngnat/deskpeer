package agentapp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/buildinfo"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/updatecache"
)

var agentStartExe, _ = os.Executable()

const (
	remoteUpdateDesktopTimeout = 10 * time.Minute
	remoteUpdatePollInterval   = 300 * time.Millisecond
)

func sameInstallDir(a, b string) bool {
	ca, cb := filepath.Clean(strings.TrimSpace(a)), filepath.Clean(strings.TrimSpace(b))
	if ca == "" || cb == "" {
		return false
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

func (a *agent) desktopUpdaterStatePath() string {
	if a != nil && strings.TrimSpace(a.hostStatePath) != "" {
		return filepath.Join(filepath.Dir(a.hostStatePath), "desktop-updater.json")
	}
	return hostsession.DesktopUpdaterStatePath()
}

func (a *agent) remoteUpdateCommandPath() string {
	if a != nil && strings.TrimSpace(a.hostStatePath) != "" {
		return filepath.Join(filepath.Dir(a.hostStatePath), "remote-update-command.json")
	}
	return hostsession.RemoteUpdateCommandPath()
}

func (a *agent) remoteUpdateStatusPath() string {
	if a != nil && strings.TrimSpace(a.hostStatePath) != "" {
		return filepath.Join(filepath.Dir(a.hostStatePath), "remote-update-status.json")
	}
	return hostsession.RemoteUpdateStatusPath()
}

func (a *agent) localUIPrefsPath() string {
	if custom := strings.TrimSpace(os.Getenv("DESKPEER_UI_PREFS_PATH")); custom != "" {
		return custom
	}
	if a != nil && strings.TrimSpace(a.hostStatePath) != "" {
		return filepath.Join(filepath.Dir(a.hostStatePath), "ui-prefs.json")
	}
	return filepath.Join(filepath.Dir(hostsession.StatePath()), "ui-prefs.json")
}

func (a *agent) liveDesktopUpdaterState() (hostsession.DesktopUpdaterState, bool) {
	st, err := hostsession.LoadDesktopUpdaterState(a.desktopUpdaterStatePath())
	if err != nil {
		return hostsession.DesktopUpdaterState{}, false
	}
	if !st.Live(time.Now()) {
		return hostsession.DesktopUpdaterState{}, false
	}
	return st, true
}

func (a *agent) windowsServiceInstallDir() (string, bool) {
	if a != nil && a.remoteUpdateDirFn != nil {
		return a.remoteUpdateDirFn()
	}
	if runtime.GOOS != "windows" {
		return "", false
	}
	exe := strings.TrimSpace(agentStartExe)
	if exe == "" {
		var err error
		exe, err = os.Executable()
		if err != nil || strings.TrimSpace(exe) == "" {
			return "", false
		}
	}
	if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil {
		exe = resolved
	}
	dir := filepath.Dir(exe)
	hasDesktop := false
	for _, sibling := range []string{"DeskPeer.exe", "deskpeer.exe", "deskpeer-service.exe"} {
		if info, err := os.Stat(filepath.Join(dir, sibling)); err == nil && !info.IsDir() {
			hasDesktop = true
			break
		}
	}
	if !hasDesktop {
		return "", false
	}
	if !updatecache.CanWriteInstallDir(dir) {
		return "", false
	}
	return dir, true
}

func cleanAgentUpdateLeftoversAsync() {
	if runtime.GOOS != "windows" {
		return
	}
	var dummy agent
	if dir, ok := dummy.windowsServiceInstallDir(); ok {
		updatecache.CleanStagingLeftoversAsync(dir)
	}
}

// canRemoteSelfUpdate reports whether this host can safely execute an
// Ed25519-verified remote self-update right now (via the running DeskPeer
// desktop app, unattended Windows DeskPeerService install dir, or a writable
// standalone Linux deskpeer-agent binary such as an OpenWrt WoL gateway).
func (a *agent) canRemoteSelfUpdate() bool {
	if a == nil {
		return false
	}
	if isWoLRelayMode() {
		_, ok := a.standaloneLinuxAgentExe()
		return ok
	}
	if st, ok := a.liveDesktopUpdaterState(); ok {
		return st.Enabled
	}
	if _, winOK := a.windowsServiceInstallDir(); winOK {
		return true
	}
	_, linuxOK := a.standaloneLinuxAgentExe()
	return linuxOK
}

func (a *agent) hasActiveRemoteSession() bool {
	if a == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.sessions) > 0 || a.current != nil
}

func (a *agent) sendDeviceUpdateStatus(payload protocol.DeviceUpdateStatusPayload) {
	if a == nil {
		return
	}
	if payload.DeviceID == "" {
		payload.DeviceID = a.localDeviceID()
	}
	if payload.CurrentVersion == "" {
		payload.CurrentVersion = buildinfo.AppVersion()
	}
	if payload.UpdatedAt <= 0 {
		payload.UpdatedAt = time.Now().UTC().Unix()
	}
	if a.remoteUpdateStatusSink != nil {
		a.remoteUpdateStatusSink(payload)
		return
	}
	if a.signalConn() == nil {
		return
	}
	env, err := protocol.NewEnvelope(protocol.TypeDeviceUpdateStatus, "", a.localDeviceID(), "", payload)
	if err != nil {
		return
	}
	_ = a.sendSignal(env)
}

func (a *agent) handleRemoteUpdateRequest(ctx context.Context, env protocol.Envelope) {
	if a == nil {
		return
	}
	var req protocol.DeviceUpdateRequestPayload
	if err := env.DecodePayload(&req); err != nil {
		if a.log != nil {
			a.log.Warn("invalid device.update.request payload", "err", err)
		}
		return
	}
	req.RequestID = strings.TrimSpace(req.RequestID)
	req.TargetVersion = buildinfo.NormalizeVersion(req.TargetVersion)
	if req.RequestID == "" {
		return
	}
	if !a.remoteUpdateBusy.CompareAndSwap(false, true) {
		return
	}
	defer a.remoteUpdateBusy.Store(false)

	if a.hasActiveRemoteSession() {
		a.sendDeviceUpdateStatus(protocol.DeviceUpdateStatusPayload{
			RequestID:     req.RequestID,
			Phase:         protocol.RemoteUpdatePhaseSkipped,
			TargetVersion: req.TargetVersion,
			Error:         "设备正在远程会话中，请先断开再更新",
		})
		return
	}

	if isWoLRelayMode() {
		if exePath, ok := a.standaloneLinuxAgentExe(); ok {
			a.runRemoteUpdateStandaloneLinux(ctx, req, exePath)
			return
		}
		a.sendDeviceUpdateStatus(protocol.DeviceUpdateStatusPayload{
			RequestID:     req.RequestID,
			Phase:         protocol.RemoteUpdatePhaseFailed,
			TargetVersion: req.TargetVersion,
			Error:         "当前安装方式不支持远程自动更新",
		})
		return
	}

	if st, ok := a.liveDesktopUpdaterState(); ok {
		if !st.Enabled {
			a.sendDeviceUpdateStatus(protocol.DeviceUpdateStatusPayload{
				RequestID:     req.RequestID,
				Phase:         protocol.RemoteUpdatePhaseFailed,
				TargetVersion: req.TargetVersion,
				Error:         "当前安装方式不支持自动更新（请使用安装包或包管理器升级）",
			})
			return
		}
		a.runRemoteUpdateViaDesktop(ctx, req)
		return
	}

	if installDir, ok := a.windowsServiceInstallDir(); ok {
		a.runRemoteUpdateHeadlessSigned(ctx, req, installDir)
		return
	}

	if exePath, ok := a.standaloneLinuxAgentExe(); ok {
		a.runRemoteUpdateStandaloneLinux(ctx, req, exePath)
		return
	}

	a.sendDeviceUpdateStatus(protocol.DeviceUpdateStatusPayload{
		RequestID:     req.RequestID,
		Phase:         protocol.RemoteUpdatePhaseFailed,
		TargetVersion: req.TargetVersion,
		Error:         "当前安装方式不支持远程自动更新",
	})
}

func (a *agent) runRemoteUpdateViaDesktop(ctx context.Context, req protocol.DeviceUpdateRequestPayload) {
	_ = hostsession.ClearRemoteUpdateStatus(a.remoteUpdateStatusPath())
	if err := hostsession.SaveRemoteUpdateCommand(a.remoteUpdateCommandPath(), hostsession.RemoteUpdateCommand{
		RequestID:     req.RequestID,
		TargetVersion: req.TargetVersion,
		RequestedAt:   time.Now().UTC().Unix(),
	}); err != nil {
		a.sendDeviceUpdateStatus(protocol.DeviceUpdateStatusPayload{
			RequestID:     req.RequestID,
			Phase:         protocol.RemoteUpdatePhaseFailed,
			TargetVersion: req.TargetVersion,
			Error:         "无法通知本机桌面端启动更新：" + err.Error(),
		})
		return
	}
	a.sendDeviceUpdateStatus(protocol.DeviceUpdateStatusPayload{
		RequestID:     req.RequestID,
		Phase:         protocol.RemoteUpdatePhaseChecking,
		TargetVersion: req.TargetVersion,
	})

	pollCtx, cancel := context.WithTimeout(ctx, remoteUpdateDesktopTimeout)
	defer cancel()
	ticker := time.NewTicker(remoteUpdatePollInterval)
	defer ticker.Stop()

	lastKey := ""
	for {
		select {
		case <-pollCtx.Done():
			a.sendDeviceUpdateStatus(protocol.DeviceUpdateStatusPayload{
				RequestID:     req.RequestID,
				Phase:         protocol.RemoteUpdatePhaseFailed,
				TargetVersion: req.TargetVersion,
				Error:         "等待本机桌面端更新超时",
			})
			return
		case <-ticker.C:
			st, err := hostsession.LoadRemoteUpdateStatus(a.remoteUpdateStatusPath())
			if err != nil || st.RequestID != req.RequestID {
				continue
			}
			key := st.Phase + "|" + st.TargetVersion + "|" + st.Error + "|" + string(rune(st.Progress))
			if key != lastKey {
				lastKey = key
				a.sendDeviceUpdateStatus(protocol.DeviceUpdateStatusPayload{
					RequestID:      st.RequestID,
					Phase:          st.Phase,
					CurrentVersion: st.CurrentVersion,
					TargetVersion:  st.TargetVersion,
					Progress:       st.Progress,
					Error:          st.Error,
					UpdatedAt:      st.UpdatedAt,
				})
			}
			switch st.Phase {
			case protocol.RemoteUpdatePhaseRestarting,
				protocol.RemoteUpdatePhaseUpToDate,
				protocol.RemoteUpdatePhaseFailed,
				protocol.RemoteUpdatePhaseSkipped:
				return
			}
		}
	}
}

func (a *agent) loadRemoteUpdatePreferences() (sourceMode string, proxy updatecache.ProxyConfig) {
	sourceMode = updatecache.SourceAuto
	data, err := os.ReadFile(a.localUIPrefsPath())
	if err != nil {
		return sourceMode, proxy
	}
	var raw struct {
		UpdateSource string                  `json:"update_source"`
		UpdateProxy  updatecache.ProxyConfig `json:"update_proxy"`
	}
	if json.Unmarshal(data, &raw) == nil {
		sourceMode = updatecache.NormalizeSourceMode(raw.UpdateSource)
		proxy = raw.UpdateProxy.Normalize()
	}
	return sourceMode, proxy
}

func (a *agent) runRemoteUpdateHeadlessSigned(ctx context.Context, req protocol.DeviceUpdateRequestPayload, installDir string) {
	a.sendDeviceUpdateStatus(protocol.DeviceUpdateStatusPayload{
		RequestID:     req.RequestID,
		Phase:         protocol.RemoteUpdatePhaseChecking,
		TargetVersion: req.TargetVersion,
	})

	updateCtx, cancel := context.WithTimeout(ctx, remoteUpdateDesktopTimeout)
	defer cancel()

	var src *updatecache.ResumableSource
	pubKey := updatecache.OfficialUpdatePublicKey
	curVer := buildinfo.AppVersion()
	if a.remoteUpdateSourceFn != nil {
		src, pubKey, curVer = a.remoteUpdateSourceFn()
	} else {
		sourceMode, proxy := a.loadRemoteUpdatePreferences()
		src = updatecache.NewResumableSource(updatecache.Options{
			Proxy:      proxy,
			SourceMode: sourceMode,
			MirrorBase: strings.TrimSpace(os.Getenv("DESKPEER_UPDATE_MIRROR")),
		})
	}

	manifest, err := updatecache.CheckSignedManifestForTarget(updateCtx, src, curVer, req.TargetVersion)
	if err != nil {
		a.sendDeviceUpdateStatus(protocol.DeviceUpdateStatusPayload{
			RequestID:      req.RequestID,
			Phase:          protocol.RemoteUpdatePhaseFailed,
			CurrentVersion: curVer,
			TargetVersion:  req.TargetVersion,
			Error:          "检查更新失败：" + err.Error(),
		})
		return
	}
	if manifest == nil {
		a.sendDeviceUpdateStatus(protocol.DeviceUpdateStatusPayload{
			RequestID:      req.RequestID,
			Phase:          protocol.RemoteUpdatePhaseUpToDate,
			CurrentVersion: curVer,
		})
		return
	}

	targetVer := manifest.Version
	a.sendDeviceUpdateStatus(protocol.DeviceUpdateStatusPayload{
		RequestID:      req.RequestID,
		Phase:          protocol.RemoteUpdatePhaseDownloading,
		CurrentVersion: curVer,
		TargetVersion:  targetVer,
		Progress:       0,
	})

	lastPct := -1
	lastEmit := time.Time{}
	err = updatecache.InstallSignedArchiveWithRunningExe(updateCtx, src, manifest, pubKey, installDir, agentStartExe, func(downloaded, total int64) {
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
				a.sendDeviceUpdateStatus(protocol.DeviceUpdateStatusPayload{
					RequestID:      req.RequestID,
					Phase:          protocol.RemoteUpdatePhaseInstalling,
					CurrentVersion: curVer,
					TargetVersion:  targetVer,
					Progress:       100,
				})
			}
			return
		}
		if pct-lastPct >= 5 || lastEmit.IsZero() || time.Since(lastEmit) >= time.Second {
			lastPct = pct
			lastEmit = time.Now()
			a.sendDeviceUpdateStatus(protocol.DeviceUpdateStatusPayload{
				RequestID:      req.RequestID,
				Phase:          protocol.RemoteUpdatePhaseDownloading,
				CurrentVersion: curVer,
				TargetVersion:  targetVer,
				Progress:       pct,
			})
		}
	})
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		var dlErr *updatecache.DownloadError
		if !errors.As(err, &dlErr) {
			_ = src.PurgeAll()
		}
		a.sendDeviceUpdateStatus(protocol.DeviceUpdateStatusPayload{
			RequestID:      req.RequestID,
			Phase:          protocol.RemoteUpdatePhaseFailed,
			CurrentVersion: curVer,
			TargetVersion:  targetVer,
			Error:          "安装更新失败：" + err.Error(),
		})
		return
	}
	_ = src.PurgeAll()

	expectedAgentExe := ""
	resolvedStartExe := strings.TrimSpace(agentStartExe)
	if resolvedStartExe != "" {
		if realStart, rerr := filepath.EvalSymlinks(resolvedStartExe); rerr == nil && strings.TrimSpace(realStart) != "" {
			resolvedStartExe = realStart
		}
	}
	if resolvedStartExe != "" && sameInstallDir(filepath.Dir(resolvedStartExe), installDir) {
		expectedAgentExe = filepath.Join(installDir, filepath.Base(resolvedStartExe))
	} else {
		desktopExe := filepath.Join(installDir, "DeskPeer.exe")
		winAgentExe := filepath.Join(installDir, "deskpeer-agent.exe")
		unixDesktopExe := filepath.Join(installDir, "deskpeer")
		unixExe := filepath.Join(installDir, "deskpeer-agent")
		if runtime.GOOS == "windows" {
			if _, serr := os.Stat(desktopExe); serr == nil {
				expectedAgentExe = desktopExe
			} else if _, serr := os.Stat(winAgentExe); serr == nil {
				expectedAgentExe = winAgentExe
			} else {
				expectedAgentExe = desktopExe
			}
		} else if _, serr := os.Stat(desktopExe); serr == nil {
			expectedAgentExe = desktopExe
		} else if _, serr := os.Stat(unixDesktopExe); serr == nil {
			expectedAgentExe = unixDesktopExe
		} else if _, serr := os.Stat(winAgentExe); serr == nil {
			expectedAgentExe = winAgentExe
		} else if _, serr := os.Stat(unixExe); serr == nil {
			expectedAgentExe = unixExe
		}
	}
	if expectedAgentExe != "" {
		if recovered, verr := updatecache.VerifyOrRecoverExecutable(installDir, expectedAgentExe); verr != nil || recovered {
			errMsg := "更新后主程序被安全软件拦截，已自动恢复旧版本，请将安装目录加入白名单后重试"
			if verr != nil {
				errMsg = "更新后程序校验失败：" + verr.Error()
			}
			a.sendDeviceUpdateStatus(protocol.DeviceUpdateStatusPayload{
				RequestID:      req.RequestID,
				Phase:          protocol.RemoteUpdatePhaseFailed,
				CurrentVersion: curVer,
				TargetVersion:  targetVer,
				Error:          errMsg,
			})
			return
		}
	}

	a.sendDeviceUpdateStatus(protocol.DeviceUpdateStatusPayload{
		RequestID:      req.RequestID,
		Phase:          protocol.RemoteUpdatePhaseRestarting,
		CurrentVersion: curVer,
		TargetVersion:  targetVer,
		Progress:       100,
	})
	if a.log != nil {
		a.log.Info("remote signed update installed; exiting for service auto-restart", "from", curVer, "to", targetVer, "dir", installDir)
	}
	if a.remoteUpdateExitFn != nil {
		a.remoteUpdateExitFn()
		return
	}
	time.Sleep(450 * time.Millisecond)
	os.Exit(0)
}
