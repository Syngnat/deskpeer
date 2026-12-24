package main

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/autostart"
	"syngnat.top/deskpeer/internal/buildinfo"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/netlink"
	"syngnat.top/deskpeer/internal/protocol"
)

func (a *app) apiClient() *client.Client {
	a.clientMu.RLock()
	c := a.client
	a.clientMu.RUnlock()
	return c
}

func (a *app) setAPIClient(c *client.Client) {
	a.clientMu.Lock()
	a.client = c
	a.clientMu.Unlock()
}

func (a *app) autostartSnapshot() (string, error) {
	a.autostartMu.Lock()
	loaded := a.autostartLoaded
	if !loaded {
		a.autostartLoaded = true
	}
	status := a.autostartStatus
	err := a.autostartErr
	a.autostartMu.Unlock()
	if !loaded {
		a.refreshAutostartStatusAsync()
	}
	return status, err
}

func extractAutostartConfigPath(command string) string {
	// Parse `"...\deskpeer-agent.exe" --config "<path>"` preserving custom paths.
	idx := strings.Index(strings.ToLower(command), "--config")
	if idx < 0 {
		return ""
	}
	rest := strings.TrimSpace(command[idx+len("--config"):])
	rest = strings.TrimPrefix(rest, "=")
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return ""
	}
	if rest[0] == '"' {
		end := strings.IndexByte(rest[1:], '"')
		if end > 0 {
			return strings.TrimSpace(rest[1 : 1+end])
		}
		return ""
	}
	fields := strings.Fields(rest)
	if len(fields) > 0 {
		return strings.TrimSpace(fields[0])
	}
	return ""
}

// legacyAutostartMigrationConfig checks whether an installed autostart entry on
// Windows, macOS, or Linux still points at a retired standalone deskpeer-agent
// binary (or DeskPeerAgent.app) and returns its config path for seamless
// migration to the unified DeskPeer desktop binary ("--agent").
func legacyAutostartMigrationConfig(goos, status, currentExe string) (string, bool) {
	status = strings.TrimSpace(status)
	if status == "" {
		return "", false
	}
	switch goos {
	case "windows":
		if !strings.Contains(strings.ToLower(status), "deskpeer-agent.exe") {
			return "", false
		}
		return extractAutostartConfigPath(status), true
	case "darwin":
		raw, err := os.ReadFile(status)
		if err != nil {
			return "", false
		}
		text := string(raw)
		isLegacyBinary := strings.Contains(text, "DeskPeerAgent.app") || strings.Contains(text, "/deskpeer-agent</string>")
		isUnhardenedUnified := strings.Contains(text, "/Contents/MacOS/DeskPeer</string>") && !strings.Contains(text, "DESKPEER_LAUNCHD_AGENT")
		if !isLegacyBinary && !isUnhardenedUnified {
			return "", false
		}
		return autostart.ExtractLaunchdConfigPath(text), true
	case "linux":
		raw, err := os.ReadFile(status)
		if err != nil {
			return "", false
		}
		unitText := string(raw)
		execStart := autostart.ExtractSystemdExecStart(unitText)
		if execStart == "" {
			return "", false
		}
		tokens := autostart.SplitCommandLine(execStart)
		if len(tokens) == 0 {
			return "", false
		}
		if autostart.IsEmbeddedAgentExecutable(tokens[0]) {
			if strings.Contains(unitText, "RestartPreventExitStatus=") {
				return "", false
			}
			return extractAutostartConfigPath(execStart), true
		}
		if !strings.EqualFold(filepath.Base(tokens[0]), "deskpeer-agent") {
			return "", false
		}
		// Migrate if the old deskpeer-agent lived in the same desktop install
		// directory or was already pruned during a desktop upgrade. Leave an
		// independent standalone headless /usr/local/bin/deskpeer-agent intact.
		oldExe := tokens[0]
		sameDir := currentExe != "" && filepath.Clean(filepath.Dir(oldExe)) == filepath.Clean(filepath.Dir(currentExe))
		_, statErr := os.Stat(oldExe)
		if !sameDir && !os.IsNotExist(statErr) {
			return "", false
		}
		return extractAutostartConfigPath(execStart), true
	default:
		return "", false
	}
}

func (a *app) refreshAutostartStatusAsync() {
	go func() {
		status, err := autostart.Status()
		// Silently migrate legacy Windows Run / macOS LaunchAgent / Linux
		// systemd entries off retired standalone deskpeer-agent / DeskPeerAgent.app
		// to the unified DeskPeer executable ("--agent").
		if err == nil {
			if exe, e := managedAgentExecutable(); e == nil && autostart.IsEmbeddedAgentExecutable(exe) {
				if cfgPath, migrate := legacyAutostartMigrationConfig(runtime.GOOS, status, exe); migrate {
					if cfgPath == "" {
						if dir, derr := os.UserConfigDir(); derr == nil {
							cfgPath = filepath.Join(dir, "DeskPeer", "agent.json")
						}
					}
					if cfgPath != "" {
						if _, serr := os.Stat(cfgPath); serr == nil {
							if autostart.Install(exe, cfgPath) == nil {
								status, err = autostart.Status()
							}
						}
					}
				}
			}
		}
		a.autostartMu.Lock()
		a.autostartStatus = status
		a.autostartErr = err
		a.autostartLoaded = true
		a.autostartMu.Unlock()
		a.update(func() {})
	}()
}

func (a *app) localLinkSnapshot() netlink.LinkInfo {
	a.localLinkMu.RLock()
	info := a.localLink
	a.localLinkMu.RUnlock()
	if info.SpeedMbps <= 0 {
		info.SpeedMbps = netlink.DefaultFallbackLinkMbps
	}
	return info
}

const (
	desktopBitrateMinMbps  = 4
	desktopBitrateAutoMbps = 16
	desktopBitrateMaxMbps  = 100
)

func (a *app) effectiveMaxBitrateMbps() int {
	linkMax := netlink.ClampLinkMbps(a.localLinkSnapshot().SpeedMbps)
	return clampInt(linkMax, desktopBitrateMinMbps, desktopBitrateMaxMbps)
}

func (a *app) effectiveAutoBitrateMbps() int {
	return min(desktopBitrateAutoMbps, a.effectiveMaxBitrateMbps())
}

func (a *app) effectiveBitrateForPref(prefMbps int) int {
	maxMbps := a.effectiveMaxBitrateMbps()
	if prefMbps <= 0 {
		return min(desktopBitrateAutoMbps, maxMbps)
	}
	return clampInt(prefMbps, desktopBitrateMinMbps, maxMbps)
}

func (a *app) refreshLocalLinkSpeedAsync() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		info := netlink.DetectActiveLink(ctx)
		a.localLinkMu.Lock()
		a.localLink = info
		a.localLinkLoaded = true
		a.localLinkMu.Unlock()
		a.update(func() {
			if !a.bitrateSliderDirty {
				a.settingsBitrateMbps = a.effectiveBitrateForPref(a.accountPrefs.BitrateCapMbps)
			}
			if a.session != nil {
				a.session.markUIStateDirty()
			}
			for _, s := range a.sessions {
				if s != nil {
					s.markUIStateDirty()
				}
			}
			a.invalidateSessionWindow()
		})
	}()
}

func (a *app) initLocalUIPrefs(envURL string) {
	prefs := loadLocalPrefs()
	if strings.TrimSpace(envURL) != "" {
		prefs.ServerURL = editableServerURL(envURL)
	}
	if envPreset := envPresetOverride(); envPreset != "" {
		resolved := ResolveThemePreset(envPreset)
		prefs.AccountPrefs.ThemePreset = resolved.ID
		prefs.AccountPrefs.ColorMode = resolved.DefaultAppearance
		a.presetOverrideActive = true
	}
	explicitAV1 := prefs.CodecExplicitlySet ||
		normalizePreferredCodecName(prefs.AccountPrefs.DefaultCodec) == string(protocol.VideoCodecAV1)
	prefs.CodecExplicitlySet = explicitAV1
	a.localPrefs = prefs
	a.codecExplicitlySet.Store(explicitAV1)
	a.accountPrefs = prefs.AccountPrefs
	a.releaseChannel = prefs.ReleaseChannel
	a.preConnectChannels = prefs.DefaultChannels
	a.settingsCodecIdx = codecIndex(prefs.AccountPrefs.DefaultCodec)
	a.settingsBitrateMbps = a.effectiveBitrateForPref(prefs.AccountPrefs.BitrateCapMbps)
	if !prefs.AccountPrefs.DefaultTurn {
		a.transportMode = 0
	} else {
		a.transportMode = 1
	}
	lang := prefs.Language
	if strings.TrimSpace(prefs.AccountPrefs.Language) != "" && strings.TrimSpace(prefs.AccountPrefs.Language) != "system" &&
		(strings.TrimSpace(lang) == "" || strings.TrimSpace(lang) == "system") {
		lang = prefs.AccountPrefs.Language
	}
	a.languageIdx = languageStringToIdx(lang)
	setLanguageByIndex(a.languageIdx)
	a.serverURLInput = editableServerURL(prefs.ServerURL)
	a.syncHostAutoLockPolicy(a.effectiveGlobalAutoLockOnDisconnect())
	if strings.TrimSpace(envURL) == "" {
		a.setAPIClient(client.New(effectiveServerURL(prefs.ServerURL)))
	}
}

func (a *app) showToast(msg string, tone badgeTone) {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return
	}
	a.update(func() {
		a.toastSeq++
		seq := a.toastSeq
		a.toastText = msg
		a.toastTone = tone
		go func() {
			time.Sleep(3200 * time.Millisecond)
			a.update(func() {
				if a.toastSeq == seq {
					a.toastText = ""
				}
			})
		}()
	})
}

func (a *app) setCodecExplicitPreference(codec string) {
	if a == nil {
		return
	}
	explicit := normalizePreferredCodecName(codec) == string(protocol.VideoCodecAV1)
	a.localPrefs.CodecExplicitlySet = explicit
	a.codecExplicitlySet.Store(explicit)
}

// envPresetOverride returns the theme preset forced by DESKPEER_UI_PRESET.
// The override wins over account sync so a developer can preview a preset
// without mutating the account's saved preferences.
func envPresetOverride() string {
	raw := strings.TrimSpace(os.Getenv("DESKPEER_UI_PRESET"))
	if raw == "" {
		return ""
	}
	resolved := ResolveThemePreset(raw)
	if !strings.EqualFold(resolved.ID, raw) {
		return ""
	}
	return resolved.ID
}

func (a *app) applyAccountPreferences(prefs client.AccountPreferences, persist bool) {
	if a.presetOverrideActive {
		if env := envPresetOverride(); env != "" {
			prefs.ThemePreset = env
			prefs.ColorMode = ResolveThemePreset(env).DefaultAppearance
		}
	}
	resolved := ResolveThemePreset(prefs.ThemePreset)
	prefs.ThemePreset = resolved.ID
	if prefs.BitrateCapMbps <= 0 {
		prefs.BitrateCapMbps = 0
	} else {
		prefs.BitrateCapMbps = clampInt(prefs.BitrateCapMbps, netlink.MinLinkMbps, netlink.MaxLinkMbps)
	}
	if strings.TrimSpace(prefs.ColorMode) == "" {
		prefs.ColorMode = resolved.DefaultAppearance
	}
	prefs.DefaultCodec = normalizePreferredCodecName(prefs.DefaultCodec)
	a.setCodecExplicitPreference(prefs.DefaultCodec)
	if strings.TrimSpace(prefs.Language) == "" {
		prefs.Language = normalizeLangTag(a.localPrefs.Language)
	} else {
		prefs.Language = normalizeLangTag(prefs.Language)
	}

	prevPreset := ResolveThemePreset(a.accountPrefs.ThemePreset).ID
	a.accountPrefs = prefs
	a.settingsBitrateMbps = a.effectiveBitrateForPref(prefs.BitrateCapMbps)
	a.settingsCodecIdx = codecIndex(prefs.DefaultCodec)
	a.localPrefs.AccountPrefs = prefs
	a.localPrefs.Language = prefs.Language
	a.localPrefs.AutoLockOnDisconnect = prefs.AutoLockOnDisconnect
	a.localPrefs.DefaultChannels.Clipboard = prefs.DefaultAllowClipboard
	a.localPrefs.DefaultChannels.FileTransfer = prefs.DefaultAllowFiles
	a.preConnectChannels.Clipboard = prefs.DefaultAllowClipboard
	a.preConnectChannels.FileTransfer = prefs.DefaultAllowFiles
	if prefs.DefaultTurn {
		a.transportMode = 1
	} else {
		a.transportMode = 0
	}

	desiredAppearance := appearanceStringToMode(prefs.ColorMode)
	if a.appearance != desiredAppearance {
		a.setAppearance(desiredAppearance)
	}
	if prevPreset != ResolveThemePreset(a.accountPrefs.ThemePreset).ID {
		a.syncSessionWindowTheme()
		a.invalidateSessionWindow()
		a.syncHostOverlayWindowTheme()
	}
	desiredLangIdx := languageStringToIdx(prefs.Language)
	if a.languageIdx != desiredLangIdx || currentLanguageIndex() != desiredLangIdx {
		a.languageIdx = desiredLangIdx
		setLanguageByIndex(a.languageIdx)
	}

	if persist {
		if err := saveLocalPrefs(a.localPrefs); err != nil {
			log.Printf("save local prefs: %v", err)
		}
	}
	a.syncHostAutoLockPolicy(a.effectiveGlobalAutoLockOnDisconnect())
	if a.autoLockScope() == autoLockScopeGlobal {
		a.syncActiveSessionsLockOnDisconnect(prefs.AutoLockOnDisconnect)
	}
	if a.win != nil {
		a.win.Invalidate()
	}
}

func preserveLegacyPreferences(incoming client.AccountPreferences, local LocalUIPrefs, available []client.ThemePresetDescriptor) client.AccountPreferences {
	if strings.TrimSpace(incoming.Language) == "" {
		if strings.TrimSpace(local.Language) != "" {
			incoming.Language = local.Language
		}
		if (incoming.BitrateCapMbps == 50 && local.AccountPrefs.BitrateCapMbps > 50) ||
			(incoming.BitrateCapMbps == 24 && local.AccountPrefs.BitrateCapMbps == 0) {
			incoming.BitrateCapMbps = local.AccountPrefs.BitrateCapMbps
		}
	}
	localPreset := ResolveThemePreset(local.AccountPrefs.ThemePreset).ID
	if (localPreset == PresetIDN4 || localPreset == PresetIDMinimal) &&
		ResolveThemePreset(incoming.ThemePreset).ID != localPreset && len(available) > 0 {
		serverSupportsPreset := false
		for _, p := range available {
			if strings.EqualFold(strings.TrimSpace(p.ID), localPreset) {
				serverSupportsPreset = true
				break
			}
		}
		if !serverSupportsPreset {
			incoming.ThemePreset = localPreset
		}
	}
	if !incoming.AutoLockKnown && (local.AccountPrefs.AutoLockOnDisconnect || local.AutoLockOnDisconnect) {
		incoming.AutoLockOnDisconnect = true
	}
	return incoming
}

func (a *app) syncAccountPreferences(expectedUserID string) {
	if expectedUserID == "" {
		return
	}
	var (
		hasPending bool
		userMatch  bool
	)
	doneCheck := make(chan struct{})
	a.update(func() {
		userMatch = a.user.ID == expectedUserID
		hasPending = a.localPrefs.PendingAccountSync
		if userMatch && hasPending {
			a.saveAccountPreferencesToServer(a.accountPrefs)
		}
		close(doneCheck)
	})
	select {
	case <-doneCheck:
	case <-time.After(2 * time.Second):
		return
	}
	if !userMatch || hasPending {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	c := a.apiClient()
	resp, err := c.GetPreferences(ctx)
	if err != nil {
		if sessionInvalid(err) {
			if refErr := a.refreshAccessToken(ctx); refErr == nil {
				resp, err = c.GetPreferences(ctx)
			}
		}
	}
	if err != nil {
		log.Printf("sync preferences: %v", err)
		return
	}
	a.update(func() {
		if a.user.ID != expectedUserID {
			return
		}
		a.availablePresets = resp.AvailablePresets
		if a.localPrefs.PendingAccountSync {
			a.saveAccountPreferencesToServer(a.accountPrefs)
			return
		}
		incoming := preserveLegacyPreferences(resp.Preferences, a.localPrefs, resp.AvailablePresets)
		a.applyAccountPreferences(incoming, true)
	})
}

func (a *app) setUserTransportMode(useTURN bool) {
	if a == nil {
		return
	}
	if useTURN {
		a.transportMode = 1
	} else {
		a.transportMode = 0
	}
	next := a.currentEditedAccountPrefs()
	next.DefaultTurn = useTURN
	a.saveAccountPreferencesToServerQuiet(next, true)
	if useTURN {
		a.showToast(tr("TURN relay enabled manually for next session"), badgeAccent)
	} else {
		a.showToast(tr("Switched back to P2P-first direct mode"), badgeSuccess)
	}
}

func (a *app) saveAccountPreferencesToServer(prefs client.AccountPreferences) {
	a.saveAccountPreferencesToServerQuiet(prefs, false)
}

func (a *app) saveAccountPreferencesToServerQuiet(prefs client.AccountPreferences, quietSuccess bool) {
	if strings.TrimSpace(prefs.UpdatedAt) == "" {
		prefs.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	a.prefsSaveMu.Lock()
	a.prefsSaveSeq++
	seq := a.prefsSaveSeq
	a.prefsSaveMu.Unlock()
	a.localPrefs.PendingAccountSync = a.user.ID != ""
	a.applyAccountPreferences(prefs, true)
	if a.user.ID == "" {
		if !quietSuccess {
			a.showToast(tr("Saved locally (sign in to sync across devices)"), badgeAccent)
		}
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		c := a.apiClient()
		resp, err := c.UpdatePreferences(ctx, prefs)
		if err != nil && sessionInvalid(err) {
			if refErr := a.refreshAccessToken(ctx); refErr == nil {
				resp, err = c.UpdatePreferences(ctx, prefs)
			}
		}
		a.update(func() {
			a.prefsSaveMu.Lock()
			stale := seq != a.prefsSaveSeq
			a.prefsSaveMu.Unlock()
			if stale {
				return
			}
			if err != nil {
				a.localPrefs.PendingAccountSync = true
				_ = saveLocalPrefs(a.localPrefs)
				a.showToast(tr("Saved locally; server sync failed"), badgeDanger)
				return
			}
			a.localPrefs.PendingAccountSync = false
			a.availablePresets = resp.AvailablePresets
			merged := preserveLegacyPreferences(resp.Preferences, a.localPrefs, resp.AvailablePresets)
			a.applyAccountPreferences(merged, true)
			if !quietSuccess {
				a.showToast(tr("Theme & layout synced to account"), badgeSuccess)
			}
		})
	}()
}

func formatSignalRTTBadge(rttMs int, edgePOP string) string {
	if pop := strings.TrimSpace(edgePOP); pop != "" {
		return fmt.Sprintf("%d ms · %s", rttMs, pop)
	}
	return fmt.Sprintf("%d ms", rttMs)
}

func (a *app) pingSignalingNow() {
	a.pingSignaling(false)
}

func (a *app) pingSignaling(manual bool) {
	c := a.apiClient()
	lastSec := a.lastSignalPingAt.Load()
	needsWarmUp := manual || !a.signalingPinged.Load() || lastSec == 0 || time.Since(time.Unix(lastSec, 0)) >= 60*time.Second
	warmSamples := 1
	timeout := 10 * time.Second
	if manual {
		warmSamples = 2
		timeout = 18 * time.Second
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		info, err := c.PingHealthInfo(ctx, needsWarmUp, warmSamples)
		cancel()
		a.update(func() {
			if a.apiClient() != c {
				return
			}
			a.signalingPinged.Store(true)
			if err != nil {
				a.signalOnline = false
				a.signalRTTMs = 0
				a.signalEdgePOP = ""
				if manual {
					a.showToast(tr("Signaling server unreachable"), badgeDanger)
				}
				return
			}
			a.signalOnline = true
			ms := int(info.RTT.Milliseconds())
			if ms < 1 {
				ms = 1
			}
			a.signalRTTMs = ms
			a.signalEdgePOP = info.EdgePOP
			a.lastSignalPingAt.Store(time.Now().Unix())
			if manual {
				a.showToast(trf("Signaling reachable · %s", formatSignalRTTBadge(ms, info.EdgePOP)), badgeSuccess)
			}
		})
	}()
}

func (a *app) startHealthMonitor() {
	a.pingSignalingNow()
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			if a.quitting.Load() {
				return
			}
			a.reconcileWindowsServiceAgentAsync()
			if !a.isUIVisible() {
				continue
			}
			a.refreshLocalHostHealthAsync()
			a.update(a.maybeAutoRecoverWindowsServiceOnResume)
			a.pingSignalingNow()
		}
	}()
}

func (a *app) startAccountSync() {
	if a.user.ID == "" || a.quitting.Load() {
		return
	}
	deviceID := a.currentIdentityDeviceID()
	if deviceID == "" {
		return
	}
	a.ensureSignalMux().Start(deviceID)
}

func (a *app) stopAccountSync() {
	_ = a.stopAccountSyncAsync()
}

func (a *app) stopAccountSyncAsync() chan struct{} {
	a.accountSyncMu.Lock()
	mux := a.signalMux
	a.accountSyncMu.Unlock()
	if mux != nil {
		return mux.StopAsync()
	}
	return nil
}

func (a *app) stopAccountSyncAndWait(timeout time.Duration) {
	a.accountSyncMu.Lock()
	mux := a.signalMux
	a.accountSyncMu.Unlock()
	if mux != nil {
		mux.StopAndWait(timeout)
	}
}

func samePreferencesContent(a, b client.AccountPreferences) bool {
	return a.ThemePreset == b.ThemePreset &&
		a.ColorMode == b.ColorMode &&
		normalizeLangTag(a.Language) == normalizeLangTag(b.Language) &&
		a.DefaultCodec == b.DefaultCodec &&
		a.BitrateCapMbps == b.BitrateCapMbps &&
		a.DefaultTurn == b.DefaultTurn &&
		a.AutoLockOnDisconnect == b.AutoLockOnDisconnect &&
		a.DefaultAllowClipboard == b.DefaultAllowClipboard &&
		a.DefaultAllowFiles == b.DefaultAllowFiles
}

func (a *app) handleAccountSyncEnvelope(env protocol.Envelope) {
	switch env.Type {
	case protocol.TypePreferencesUpdate:
		var payload protocol.PreferencesUpdatePayload
		if err := env.DecodePayload(&payload); err != nil {
			return
		}
		var rawAutoLock struct {
			AutoLock *bool `json:"auto_lock_on_disconnect"`
		}
		_ = env.DecodePayload(&rawAutoLock)
		prefs := client.AccountPreferences{
			ThemePreset:           payload.ThemePreset,
			ColorMode:             payload.ColorMode,
			Language:              payload.Language,
			DefaultCodec:          payload.DefaultCodec,
			BitrateCapMbps:        payload.BitrateCapMbps,
			DefaultTurn:           payload.DefaultTurn,
			AutoLockOnDisconnect:  payload.AutoLockOnDisconnect,
			AutoLockKnown:         rawAutoLock.AutoLock != nil,
			DefaultAllowClipboard: payload.DefaultAllowClipboard,
			DefaultAllowFiles:     payload.DefaultAllowFiles,
			UpdatedAt:             payload.UpdatedAt,
		}
		a.update(func() {
			if a.localPrefs.PendingAccountSync {
				return
			}
			prefs = preserveLegacyPreferences(prefs, a.localPrefs, a.availablePresets)
			if samePreferencesContent(a.accountPrefs, prefs) {
				a.accountPrefs.UpdatedAt = prefs.UpdatedAt
				a.localPrefs.AccountPrefs.UpdatedAt = prefs.UpdatedAt
				a.setCodecExplicitPreference(a.accountPrefs.DefaultCodec)
				return
			}
			a.applyAccountPreferences(prefs, true)
			a.showToast(tr("Account theme preferences updated"), badgeAccent)
		})
	case protocol.TypePresenceUpdate:
		var p protocol.PresencePayload
		if err := env.DecodePayload(&p); err != nil {
			return
		}
		var diskLocal *localAgentState
		if p.Online && strings.TrimSpace(p.DeviceID) != "" {
			loaded := loadLocalAgentState("")
			diskLocal = &loaded
		}
		a.update(func() {
			if diskLocal != nil && a.user.ID != "" {
				next := *diskLocal
				next.Email = strings.TrimSpace(a.user.Email)
				merged := mergeLocalAgentState(a.localAgent, next)
				if !a.localAgent.sameIdentityData(merged) {
					a.localAgent = merged
				}
			}
			found := false
			for i := range a.devices {
				if a.devices[i].ID == p.DeviceID {
					a.devices[i].Online = p.Online
					if p.Online {
						if ver := buildinfo.NormalizeVersion(p.AppVersion); ver != "" {
							a.devices[i].AppVersion = ver
						}
						a.devices[i].RemoteUpdateCapable = p.RemoteUpdateCapable
						if st := a.devices[i].UpdateStatus; st != nil {
							if st.Phase == protocol.RemoteUpdatePhaseRestarting ||
								(a.devices[i].AppVersion != "" && st.TargetVersion != "" && buildinfo.CompareVersions(a.devices[i].AppVersion, st.TargetVersion) >= 0) {
								a.devices[i].UpdateStatus = nil
								a.showToast(trf("%s updated to v%s", a.devices[i].Name, a.devices[i].AppVersion), badgeSuccess)
							}
						}
					} else {
						a.devices[i].RemoteUpdateCapable = false
						a.devices[i].LastSeenAt = time.Now().UTC().Format(time.RFC3339)
					}
					found = true
					break
				}
			}
			a.ensureNonLocalSelection()
			if !found && p.Online {
				a.requestDeviceRefresh()
			}
		})
	case protocol.TypeDeviceUpdateStatus:
		var st protocol.DeviceUpdateStatusPayload
		if err := env.DecodePayload(&st); err != nil {
			return
		}
		if strings.TrimSpace(st.DeviceID) == "" {
			return
		}
		a.update(func() {
			for i := range a.devices {
				if a.devices[i].ID == st.DeviceID {
					cp := st
					a.devices[i].UpdateStatus = &cp
					if ver := buildinfo.NormalizeVersion(st.CurrentVersion); ver != "" {
						a.devices[i].AppVersion = ver
					}
					if st.Phase == protocol.RemoteUpdatePhaseFailed && strings.TrimSpace(st.Error) != "" {
						a.showToast(trf("%s update failed: %s", a.devices[i].Name, st.Error), badgeDanger)
					} else if st.Phase == protocol.RemoteUpdatePhaseSkipped {
						a.showToast(trf("%s skipped update: device is in an active session", a.devices[i].Name), badgeAccent)
					}
					break
				}
			}
		})
	}
}

var legacyDefaultServerURLs = []string{
	"https://signal.syngnat.top:8443",
	"https://signal.syngnat.top",
	"https://signal-direct.syngnat.top:8443",
	"https://signal-direct.syngnat.top",
}

func isLegacyDefaultServerURL(raw string) bool {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	for _, legacy := range legacyDefaultServerURLs {
		if strings.EqualFold(trimmed, legacy) {
			return true
		}
	}
	return false
}

func isDefaultServerURL(raw string) bool {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	return trimmed == "" ||
		strings.EqualFold(trimmed, strings.TrimRight(defaultServerURL, "/")) ||
		isLegacyDefaultServerURL(trimmed)
}

func effectiveServerURL(raw string) string {
	if isDefaultServerURL(raw) {
		return defaultServerURL
	}
	return strings.TrimRight(strings.TrimSpace(raw), "/")
}

func editableServerURL(raw string) string {
	if isDefaultServerURL(raw) {
		return ""
	}
	return strings.TrimRight(strings.TrimSpace(raw), "/")
}

func (a *app) applyServerURL(raw string) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	isDefault := isDefaultServerURL(trimmed)
	target := effectiveServerURL(trimmed)
	stored := editableServerURL(trimmed)
	if !isDefault {
		parsed, err := url.Parse(target)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			a.showToast(tr("Enter a valid http:// or https:// server URL"), badgeDanger)
			return
		}
	}
	if a.apiClient().BaseURL() == target {
		a.localPrefs.ServerURL = stored
		a.serverURLInput = stored
		if err := saveLocalPrefs(a.localPrefs); err != nil {
			log.Printf("save server URL: %v", err)
		}
		a.pingSignaling(true)
		a.showToast(tr("Testing signaling latency…"), badgeNeutral)
		return
	}
	if a.user.ID != "" {
		a.signOut()
	}
	a.stopAccountSync()
	a.guestConnectSeq++
	a.clearGuestState()
	a.setAPIClient(client.New(target))
	a.guestClient = nil
	a.signalOnline = false
	a.signalRTTMs = 0
	a.signalEdgePOP = ""
	a.signalingPinged.Store(false)
	a.lastSignalPingAt.Store(0)
	a.localPrefs.ServerURL = stored
	a.serverURLInput = stored
	if err := saveLocalPrefs(a.localPrefs); err != nil {
		log.Printf("save server URL: %v", err)
	}
	a.restartManagedAgent()
	a.pingSignaling(true)
	if isDefault {
		a.showToast(tr("Using default signaling server"), badgeSuccess)
	} else {
		a.showToast(tr("Signaling endpoint updated"), badgeSuccess)
	}
}

func signalingHostLabel(baseURL string) string {
	if isDefaultServerURL(baseURL) {
		return tr("Default server")
	}
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || u.Host == "" {
		return tr("Default server")
	}
	return u.Host
}
