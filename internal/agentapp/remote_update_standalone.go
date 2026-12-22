package agentapp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/buildinfo"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/updatecache"
)

var (
	agentStartArgs = append([]string(nil), os.Args...)
	agentStartEnv  = append([]string(nil), os.Environ()...)
)

// standaloneUpdateCacheDir places partial archive caches under os.TempDir()
// (RAM tmpfs /tmp on OpenWrt / iStoreOS) instead of os.UserCacheDir(), because
// openwrt-init.sh sets HOME=/etc/deskpeer on limited /overlay router flash.
func standaloneUpdateCacheDir() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(os.TempDir(), "deskpeer-agent-update-cache")
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("deskpeer-agent-update-cache-%d", os.Getuid()))
}

// standaloneLinuxAgentExe returns the resolved binary path when this process is
// a writable standalone Linux deskpeer-agent binary (e.g. OpenWrt/iStoreOS WoL
// gateway at /usr/bin/deskpeer-agent or headless Linux agent installed by
// install.sh). Desktop unified binaries (deskpeer --agent) never match.
func (a *agent) standaloneLinuxAgentExe() (string, bool) {
	if a != nil && a.remoteUpdateStandaloneExeFn != nil {
		return a.remoteUpdateStandaloneExeFn()
	}
	if envFlag("DESKPEER_DISABLE_REMOTE_UPDATE") {
		return "", false
	}
	if runtime.GOOS != "linux" {
		return "", false
	}
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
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
	if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil && strings.TrimSpace(resolved) != "" {
		exe = resolved
	}
	if filepath.Base(exe) != "deskpeer-agent" {
		return "", false
	}
	if !updatecache.CanWriteInstallDir(filepath.Dir(exe)) {
		return "", false
	}
	return exe, true
}

func (a *agent) runRemoteUpdateStandaloneLinux(ctx context.Context, req protocol.DeviceUpdateRequestPayload, exePath string) {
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
			ManifestURL: updatecache.DefaultAgentManifestURL("", runtime.GOOS, runtime.GOARCH),
			CacheDir:    standaloneUpdateCacheDir(),
			Proxy:       proxy,
			SourceMode:  sourceMode,
			MirrorBase:  strings.TrimSpace(os.Getenv("DESKPEER_UPDATE_MIRROR")),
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

	var luciPaths *updatecache.OpenWrtLuCIPaths
	if a.remoteUpdateLuCIPaths != nil {
		luciPaths = a.remoteUpdateLuCIPaths
	} else if isWoLRelayMode() {
		luciPaths = updatecache.DefaultOpenWrtLuCIPaths()
	}

	lastPct := -1
	lastEmit := time.Time{}
	err = updatecache.InstallSignedStandaloneBinary(updateCtx, src, manifest, pubKey, exePath, luciPaths, func(downloaded, total int64) {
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
		// Keep partial cache only for transient download errors so retry can resume;
		// purge immediately on signature, size, archive, ELF, or install failures.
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

	a.sendDeviceUpdateStatus(protocol.DeviceUpdateStatusPayload{
		RequestID:      req.RequestID,
		Phase:          protocol.RemoteUpdatePhaseRestarting,
		CurrentVersion: curVer,
		TargetVersion:  targetVer,
		Progress:       100,
	})
	if a.log != nil {
		a.log.Info("remote standalone agent update installed; restarting into new binary", "from", curVer, "to", targetVer, "exe", exePath)
	}
	if a.remoteUpdateExitFn != nil {
		a.remoteUpdateExitFn()
		return
	}
	time.Sleep(450 * time.Millisecond)
	a.restartingForUpdate.Store(true)
	if a.cancelRunFn != nil {
		a.cancelRunFn()
	}
	if sc := a.signalConn(); sc != nil {
		_ = sc.Close()
	}
	time.Sleep(50 * time.Millisecond)
	if a.releaseLockFn != nil {
		a.releaseLockFn()
	}
	argv := append([]string(nil), agentStartArgs...)
	if len(argv) == 0 {
		argv = []string{exePath}
	} else {
		argv[0] = exePath
	}
	envv := agentStartEnv
	if len(envv) == 0 {
		envv = os.Environ()
	}
	if err := reexecSelf(exePath, argv, envv); err != nil && a.log != nil {
		a.log.Warn("in-place exec restart failed; falling back to exit for service respawn", "exe", exePath, "err", err)
	}
	os.Exit(0)
}
