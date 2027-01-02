package main

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	uin4 "syngnat.top/deskpeer/cmd/deskpeer/ui_n4"
	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/audio"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/protocol"
)

type parsedWindowShortcut struct {
	actionID string
	mods     ui.Modifiers
	key      ui.Key
	code     ui.KeyCode
}

type n4SessionCacheKey struct {
	version                    uint64
	telemetryVer               uint64
	dark                       bool
	highContrast               bool
	reduceMotion               bool
	fullscreen                 bool
	fullscreenChromeHidden     bool
	fullscreenChromePeek       bool
	fullscreenHandleEdge       uint8
	fullscreenHandlePos        int32
	fullscreenHandleDrag       bool
	fullscreenHandleDragX      int32
	fullscreenHandleDragY      int32
	locale                     string
	connected                  bool
	diagOpen                   bool
	openPopover                uint8
	audioSystem                bool
	audioMic                   bool
	clipboardSync              bool
	localCursor                bool
	localCursorHintDismissed   bool
	localCursorHintBanner      string
	localCursorHintDiag        string
	relayActive                bool
	chroma444                  bool
	sharpText444               bool
	swapCmdCtrl                bool
	remoteIME                  bool
	lockOnDisconnect           bool
	lockOnDisconnectScope      string
	renderedFPS                int32
	hasMeasuredFPS             bool
	status                     string
	toastText                  string
	toastTone                  badgeTone
	stageTitle                 string
	bitrateDirty               bool
	bitrateDraft               int
	fitMode                    int
	selectedMon                int
	videoFPSIdx                int
	videoResIdx                int
	localViewOnly              bool
	turnProbeBusy              bool
	preferredTURN              string
	tabsVersion                uint64
	fileDragOver               bool
	activeTabID                string
	closeAllPrompt             bool
	codecPromptOpen            bool
	codecRecommendHEVC         bool
	tabEnded                   bool
	viewportPhysW              int32
	viewportPhysH              int32
	fileTransferSeq            uint64
	relMouseLocked             bool
	gamepadOn                  bool
	directDisplay              bool
	remoteScreenLocked         bool
	remoteSecureDesktopBlocked bool
	fecEnabled                 bool
	nativeBackend              string
}

type n4SessionViewCache struct {
	valid           bool
	key             n4SessionCacheKey
	builtAt         time.Time
	state           uibridge.SessionState
	actionsValid    bool
	actions         uibridge.SessionActions
	shortcutsValid  bool
	shortcutEnabled bool
	shortcutRaw     [10]string
	parsedShortcuts []parsedWindowShortcut
	builds          int
	fullscreenFn    func() bool      // optional test hook overriding sessionWin.IsFullScreen
	nowFn           func() time.Time // optional test hook overriding time.Now
}

func sessionWindowFullscreen(a *app, cs *controllerSession) bool {
	if cs != nil && cs.n4Cache.fullscreenFn != nil {
		return cs.n4Cache.fullscreenFn()
	}
	if a != nil {
		if win := a.sessionWin.Load(); win != nil {
			return win.IsFullScreen()
		}
	}
	return false
}

func (cs *controllerSession) markUIStateDirty() {
	if cs != nil {
		cs.uiStateVersion.Add(1)
	}
}

func (a *app) renderN4SessionView(c *ui.Context) {
	cs := a.session
	cs.handleOccludedPresenterBeforeHide()
	hadChromeOcclusion := cs.beginSessionChromeOcclusionPass()
	stageStatus := buildSessionStageStatus(cs, a.status, a.err)
	isFS := sessionWindowFullscreen(a, cs)
	hidden, peek := a.fullscreenChromeEffectiveState(cs, stageStatus.Visible, isFS)
	a.syncFullscreenHandleHole(c, cs, isFS, hidden, peek)
	st := a.cachedN4SessionState(c, cs, stageStatus)
	act := a.cachedN4SessionActions(cs)

	a.registerSessionWindowShortcuts(c, cs)

	uin4.RenderSessionWindow(c, st, act, func() {
		if cs != nil && cs.bitmap != nil {
			cs.renderVideoStageImage(c, !stageStatus.Visible)
		}
	})
	cs.finishSessionChromeOcclusionPass(c, hadChromeOcclusion)
}

func (a *app) cachedN4SessionState(c *ui.Context, cs *controllerSession, stage sessionStageStatus) uibridge.SessionState {
	if cs == nil || stage.Visible || cs.isNonDesktopMode() || cs.isFileManagerOpen() || a.pfUI.open {
		if cs != nil {
			cs.n4Cache.valid = false
			cs.n4Cache.builds++
		}
		return a.buildN4SessionState(c, cs, stage)
	}
	var openPop uint8
	switch {
	case cs.displayPopoverOpen:
		openPop = 1
	case cs.audioPopoverOpen:
		openPop = 2
	case cs.actionsPopoverOpen:
		openPop = 3
	}
	diagOpen := cs.diagnosticsOpen.Load()
	var vpW, vpH int32
	if diagOpen {
		vpW = cs.viewportPhysW.Load()
		vpH = cs.viewportPhysH.Load()
	}
	isFS := sessionWindowFullscreen(a, cs)
	fsHidden, fsPeek := a.fullscreenChromeEffectiveState(cs, stage.Visible, isFS)
	var recommendHEVC bool
	if openPop == 1 {
		recommendHEVC, _ = cs.codecRecommendationState()
	}
	key := n4SessionCacheKey{
		version:                    cs.uiStateVersion.Load(),
		telemetryVer:               cs.telemetryVersion.Load(),
		dark:                       a.resolveDarkMode(c),
		highContrast:               c.Preferences().HighContrast,
		reduceMotion:               c.Preferences().ReduceMotion,
		fullscreen:                 isFS,
		fullscreenChromeHidden:     fsHidden,
		fullscreenChromePeek:       fsPeek,
		fullscreenHandleEdge:       a.fullscreenHandleEdge,
		fullscreenHandlePos:        int32(a.fullscreenHandlePosValue() * 1000),
		fullscreenHandleDrag:       a.fullscreenHandleDragging && a.fullscreenHandleDragMoved,
		fullscreenHandleDragX:      int32(a.fullscreenHandleDragX),
		fullscreenHandleDragY:      int32(a.fullscreenHandleDragY),
		locale:                     appLocale(),
		connected:                  cs.mediaConnected.Load(),
		diagOpen:                   diagOpen,
		openPopover:                openPop,
		audioSystem:                cs.audioSystemOn.Load(),
		audioMic:                   cs.audioMicOn.Load(),
		clipboardSync:              cs.clipboardSyncEnabled.Load(),
		localCursor:                cs.localCursorEnabled(),
		localCursorHintDismissed:   cs.localCursorHintDismissed.Load(),
		localCursorHintBanner:      cs.localCursorBannerHint(),
		localCursorHintDiag:        cs.localCursorDiagnosticHint(),
		relayActive:                cs.videoRelayActive.Load(),
		chroma444:                  cs.videoChroma444Active.Load(),
		sharpText444:               cs.sharpText444Enabled(),
		swapCmdCtrl:                cs.swapCmdCtrl,
		remoteIME:                  cs.useRemoteIME(),
		lockOnDisconnect:           cs.lockOnDisconnect.Load(),
		lockOnDisconnectScope:      a.autoLockScope(),
		renderedFPS:                cs.renderedFPS.Load(),
		hasMeasuredFPS:             cs.hasMeasuredFPS.Load(),
		status:                     cs.status,
		toastText:                  cs.sessionToastText,
		toastTone:                  cs.sessionToastTone,
		stageTitle:                 stage.Title,
		bitrateDirty:               cs.bitrateSliderDirty,
		bitrateDraft:               cs.bitrateSliderDraftMbps,
		fitMode:                    cs.fitMode,
		selectedMon:                cs.selectedMonitor,
		videoFPSIdx:                cs.videoFPSIndex,
		videoResIdx:                cs.videoResolutionIndex,
		localViewOnly:              cs.localViewOnly.Load(),
		turnProbeBusy:              a.isTURNProbeBusy(),
		preferredTURN:              a.preferredTURNNode(),
		fileDragOver:               cs.fileDragOver.Load(),
		tabsVersion:                a.tabsVersion.Load(),
		activeTabID:                a.activeSessionID,
		closeAllPrompt:             a.sessionClosePromptOpen,
		codecPromptOpen:            cs.codecPrompt.open,
		codecRecommendHEVC:         recommendHEVC,
		tabEnded:                   cs.ended.Load(),
		viewportPhysW:              vpW,
		viewportPhysH:              vpH,
		fileTransferSeq:            cs.fileTransferSeq(),
		relMouseLocked:             cs.isRelativeMouseLocked(),
		gamepadOn:                  cs.isGamepadPassthroughEnabled(),
		directDisplay:              cs.directDisplayActive(),
		remoteScreenLocked:         cs.isRemoteScreenLocked(),
		remoteSecureDesktopBlocked: cs.isRemoteSecureDesktopBlocked(),
		fecEnabled:                 cs.nativeMedia.fecEnabled.Load(),
		nativeBackend:              cs.nativeMediaBackendSnapshot(),
	}
	now := time.Now()
	if cs.n4Cache.nowFn != nil {
		now = cs.n4Cache.nowFn()
	}
	if cs.n4Cache.valid && cs.n4Cache.key == key && now.Sub(cs.n4Cache.builtAt) < time.Second {
		return cs.n4Cache.state
	}
	st := a.buildN4SessionState(c, cs, stage)
	cs.n4Cache.valid = true
	cs.n4Cache.key = key
	cs.n4Cache.builtAt = now
	cs.n4Cache.state = st
	cs.n4Cache.builds++
	return st
}

func (a *app) cachedN4SessionActions(cs *controllerSession) uibridge.SessionActions {
	if cs == nil {
		return a.buildN4SessionActions(nil)
	}
	if !cs.n4Cache.actionsValid {
		cs.n4Cache.actions = a.buildN4SessionActions(cs)
		cs.n4Cache.actionsValid = true
	}
	return cs.n4Cache.actions
}

func (a *app) registerCachedSessionWindowShortcuts(c *ui.Context, cs *controllerSession) {
	if a == nil || c == nil {
		return
	}
	a.registerTabNavigationShortcuts(c, cs)
	if cs != nil && cs.isRelativeMouseLocked() {
		c.OnWindowShortcut(0, ui.KeyEscape, func() {
			if c.ShortcutRepeated() {
				return
			}
			cs.suppressShortcutCode(uint32(ui.CodeEscape))
			cs.setRelativeMouseLocked(false)
			cs.markUIStateDirty()
		})
	}
	if cs != nil && (cs.isNonDesktopMode() || cs.isHeadlessMode() || cs.isFileManagerOpen() || cs.ended.Load()) {
		return
	}
	if cs != nil {
		c.OnWindowShortcut(ui.Ctrl|ui.Alt, ui.KeyG, func() {
			if c.ShortcutRepeated() || cs.isIMEComposing() {
				return
			}
			cs.suppressShortcutCode(uint32(ui.CodeKeyG))
			cs.releaseHeldKeys()
			cs.toggleRelativeMouse()
			cs.markUIStateDirty()
		})
	}
	rawPrefs := a.localPrefs.Shortcuts
	enabled := rawPrefs.Enabled == nil || *rawPrefs.Enabled
	if !enabled {
		if cs != nil {
			cs.n4Cache.shortcutsValid = true
			cs.n4Cache.shortcutEnabled = false
			cs.n4Cache.parsedShortcuts = cs.n4Cache.parsedShortcuts[:0]
		}
		return
	}
	var entries []parsedWindowShortcut
	if cs != nil && len(shortcutSpecs) <= len(cs.n4Cache.shortcutRaw) {
		var sig [10]string
		for i, spec := range shortcutSpecs {
			if rawPrefs.Bindings != nil {
				if v, ok := rawPrefs.Bindings[spec.ID]; ok {
					sig[i] = v
					continue
				}
			}
			sig[i] = spec.DefaultCombo
		}
		if cs.n4Cache.shortcutsValid && cs.n4Cache.shortcutEnabled && cs.n4Cache.shortcutRaw == sig {
			entries = cs.n4Cache.parsedShortcuts
		} else {
			prefs := a.shortcutPrefs()
			entries = make([]parsedWindowShortcut, 0, len(shortcutSpecs))
			for _, spec := range shortcutSpecs {
				binding := prefs.Binding(spec.ID)
				if binding == "" {
					continue
				}
				mods, key, code, ok := parseShortcutForMyGo(binding)
				if !ok {
					continue
				}
				entries = append(entries, parsedWindowShortcut{
					actionID: spec.ID,
					mods:     mods,
					key:      key,
					code:     code,
				})
			}
			cs.n4Cache.shortcutsValid = true
			cs.n4Cache.shortcutEnabled = true
			cs.n4Cache.shortcutRaw = sig
			cs.n4Cache.parsedShortcuts = entries
		}
	} else {
		prefs := a.shortcutPrefs()
		if !prefs.IsEnabled() {
			return
		}
		for _, spec := range shortcutSpecs {
			binding := prefs.Binding(spec.ID)
			if binding == "" {
				continue
			}
			mods, key, code, ok := parseShortcutForMyGo(binding)
			if !ok {
				continue
			}
			entries = append(entries, parsedWindowShortcut{
				actionID: spec.ID,
				mods:     mods,
				key:      key,
				code:     code,
			})
		}
	}
	for _, entry := range entries {
		actionID := entry.actionID
		code := entry.code
		c.OnWindowShortcut(entry.mods, entry.key, func() {
			if c.ShortcutRepeated() {
				return
			}
			if cs != nil {
				if cs.isIMEComposing() {
					return
				}
				cs.suppressShortcutCode(uint32(code))
				cs.releaseHeldKeys()
				cs.executeSessionShortcut(actionID)
				cs.markUIStateDirty()
				return
			}
			a.executePreSessionShortcut(actionID)
		})
	}
}

func (a *app) buildN4SessionState(c *ui.Context, cs *controllerSession, stage sessionStageStatus) uibridge.SessionState {
	st := uibridge.SessionState{
		Dark:          a.resolveDarkMode(c),
		HighContrast:  c.Preferences().HighContrast,
		ReduceMotion:  c.Preferences().ReduceMotion,
		DeviceName:    tr("Remote session"),
		StatusText:    stage.Title,
		StatusDetail:  stage.Detail,
		HasVideoFrame: !stage.Visible,
	}
	if cs == nil {
		return st
	}
	st.SessionID = cs.id
	st.DeviceName = cs.targetName
	if strings.TrimSpace(st.DeviceName) == "" {
		st.DeviceName = tr("Remote desktop")
	}
	st.CompactMeta = compactSessionMeta(cs)
	if _, rtt, ok := splitCompactRTT(st.CompactMeta); ok {
		st.CompactRTTRange = compactRTTRange(parseCompactRTTMillis(rtt))
	}
	st.Connected = cs.mediaConnected.Load()
	st.ForceRelay = cs.forceRelay
	st.FitMode = cs.fitMode
	access := cs.permissionSnapshot()
	st.Terminal = cs.terminalSnapshot()
	st.Agent = cs.agentSnapshot()
	st.Files = cs.fileManagerSnapshot()
	st.LocalViewOnly = !st.Terminal.Active && !st.Agent.Active && !st.Files.Standalone && cs.localViewOnly.Load()
	st.ViewOnly = !st.Terminal.Active && !st.Agent.Active && !st.Files.Standalone && ((!access.Mouse && !access.Keyboard) || st.LocalViewOnly)
	st.FilesDisabled = !cs.filesAvailable() || !access.Files || st.Agent.Active || st.Terminal.IsShellSession
	st.KeyboardAllowed = access.Keyboard || st.Terminal.Active || st.Agent.Active
	if !stage.Visible {
		if _, warn := cs.activeRemoteWarning(); warn != "" {
			st.UIPIWarningText = warn
		}
	}
	if cs.displayPopoverOpen {
		st.OpenPopover = "display"
	} else if cs.audioPopoverOpen {
		st.OpenPopover = "audio"
	} else if cs.actionsPopoverOpen {
		st.OpenPopover = "actions"
	}

	st.AudioEnabled = cs.audioSystemOn.Load()
	st.MicEnabled = cs.audioMicOn.Load()
	st.MicSupported = access.AudioMic
	st.ClipboardSync = access.Clipboard && cs.clipboardSyncEnabled.Load()
	st.LocalCursor = cs.localCursorEnabled()
	st.LocalCursorHintText = cs.localCursorBannerHint()
	st.SwapCmdCtrlVisible = runtime.GOOS == "darwin" || strings.EqualFold(cs.targetPlatform, "darwin") || cs.swapCmdCtrl
	st.SwapCmdCtrl = cs.swapCmdCtrl
	st.RemoteIME = cs.useRemoteIME()
	st.LockOnDisconnect = access.Keyboard && cs.lockOnDisconnect.Load()
	st.LockOnDisconnectScope = a.autoLockScope()
	st.RelativeMouseLocked = cs.isRelativeMouseLocked()
	st.GamepadPassthrough = cs.isGamepadPassthroughEnabled()
	st.DirectDisplayActive = cs.directDisplayActive()
	st.RemoteScreenLocked = cs.isRemoteScreenLocked()
	st.RemoteSecureDesktopBlocked = cs.isRemoteSecureDesktopBlocked()
	st.FECEnabled = cs.nativeMedia.fecEnabled.Load()
	st.NativeMediaBackend = cs.nativeMediaBackendSnapshot()
	st.FileDragOver = cs.fileDragOver.Load()
	st.SoftwareAV1PromptOpen = cs.codecPrompt.open
	if cs.codecPrompt.open {
		st.SoftwareAV1PromptDetail = cs.softwareAV1PromptDetail()
	}

	if st.OpenPopover == "display" {
		fpsIdx := cs.videoFPSIndex
		if fpsIdx < 0 || fpsIdx >= len(protocol.VideoFPSOptions) {
			fpsIdx = protocol.FPSIndex(60)
		}
		st.SelectedFPSIdx = fpsIdx

		if len(cs.resolutionPresets) > 0 {
			st.Resolutions = make([]string, len(cs.resolutionPresets))
			for i, preset := range cs.resolutionPresets {
				st.Resolutions[i] = preset.Name
			}
			st.SelectedResIdx = clampSegmentedIndex(cs.videoResolutionIndex, len(cs.resolutionPresets))
			st.QualityPreset = st.SelectedResIdx
		}

		codecOpts, _, selectedCodecIdx, codecHint := cs.codecUIState()
		if len(codecOpts) > 0 {
			st.CodecOptions = make([]string, len(codecOpts))
			st.CodecDisabled = make([]bool, len(codecOpts))
			st.CodecTooltips = make([]string, len(codecOpts))
			for i, opt := range codecOpts {
				st.CodecOptions[i] = opt.Label
				st.CodecDisabled[i] = opt.Disabled
				st.CodecTooltips[i] = opt.Tooltip
			}
			st.SelectedCodecIdx = selectedCodecIdx
			st.CodecHint = codecHint
			st.ActiveCodec = st.CodecOptions[st.SelectedCodecIdx]
		}
		st.CodecRecommendHEVC, st.CodecRecommendText = cs.codecRecommendationState()
		decoderOpts, selectedDecoderIdx, decoderHint := cs.decoderUIState()
		st.DecoderOptions = make([]string, len(decoderOpts))
		st.DecoderDisabled = make([]bool, len(decoderOpts))
		st.DecoderTooltips = make([]string, len(decoderOpts))
		for i, opt := range decoderOpts {
			st.DecoderOptions[i] = opt.Label
			st.DecoderDisabled[i] = opt.Disabled
			st.DecoderTooltips[i] = opt.Tooltip
		}
		st.SelectedDecoderIdx = selectedDecoderIdx
		st.DecoderHint = decoderHint
		st.PreferredTURNNode, st.TURNNodes, st.ActiveTURNLabel, st.TURNProbeBusy = a.buildBridgeTURNNodes()

		curMbps, minMbps, maxMbps, midMbps, isAuto, linkLbl := cs.bitrateDisplaySnapshot()
		st.BitrateMbps = curMbps
		st.BitrateAuto = isAuto
		st.MinBitrateMbps = minMbps
		st.MaxBitrateMbps = maxMbps
		st.MidBitrateMbps = midMbps
		st.LinkSpeedLabel = linkLbl
		sharpOn, sharpDisabled, sharpSub := cs.sharpText444UIState()
		st.SharpText444 = sharpOn
		st.SharpTextDisabled = sharpDisabled
		st.SharpTextSubtitle = sharpSub
	}
	st.Fullscreen = sessionWindowFullscreen(a, cs)
	st.FullscreenChromeHidden, st.FullscreenChromePeek = a.fullscreenChromeEffectiveState(cs, stage.Visible, st.Fullscreen)
	st.FullscreenHandleEdge = a.fullscreenHandleEdge
	st.FullscreenHandlePos = a.fullscreenHandlePosValue()
	st.FullscreenHandleDragging = a.fullscreenHandleDragging && a.fullscreenHandleDragMoved
	st.FullscreenHandleDragX = a.fullscreenHandleDragX
	st.FullscreenHandleDragY = a.fullscreenHandleDragY

	diagOpen := cs.diagnosticsOpen.Load()
	nonVideoSession := st.Agent.Active || st.Terminal.IsShellSession || st.Files.Standalone
	if nonVideoSession {
		tel, rttHist, _ := cs.telemetrySnapshot()
		pathLbl := "P2P"
		if cs.forceRelay || cs.videoRelayActive.Load() {
			pathLbl = "TURN"
		}
		st.Diagnostics = uibridge.SessionDiagnosticsState{
			RTTMs:      tel.RTTMs,
			PathLabel:  pathLbl,
			RTTHistory: rttHist,
		}
	} else if diagOpen {
		tel, rttHist, bitrate := cs.telemetrySnapshot()
		pathLbl := "P2P"
		if cs.forceRelay || cs.videoRelayActive.Load() {
			pathLbl = "TURN"
		}
		resLbl := "—"
		fpsVal := 0.0
		if vset, ok := cs.currentVideoSettings(); ok {
			if vset.Width > 0 && vset.Height > 0 {
				resLbl = fmt.Sprintf("%dx%d", vset.Width, vset.Height)
			}
			if vset.FPS > 0 {
				fpsVal = float64(vset.FPS)
			}
		}
		if cs.hasMeasuredFPS.Load() {
			fpsVal = float64(max(0, int(cs.renderedFPS.Load())))
		}
		lossPct := 0.0
		if total := float64(tel.PacketsReceived) + float64(tel.PacketsLost); total > 0 {
			lossPct = float64(tel.PacketsLost) * 100.0 / total
		}
		scalePct, drawW, drawH := cs.renderScaleSnapshot(c)
		st.Diagnostics = uibridge.SessionDiagnosticsState{
			Open:         diagOpen,
			RTTMs:        tel.RTTMs,
			FPS:          fpsVal,
			PacketLoss:   lossPct,
			BitrateMbps:  bitrate,
			CodecLabel:   cs.activeVideoCodecLabel(),
			Resolution:   resLbl,
			RefreshLabel: cs.displayRefreshDrawerLabel(),
			ScaleLabel:   formatRenderScaleLabel(scalePct, drawW, drawH),
			ClarityHint:  cs.clarityDiagnosticHint(scalePct),
			CursorHint:   cs.localCursorDiagnosticHint(),
			PathLabel:    pathLbl,
			DecodeMode:   cs.decoderModeDiagnostic(),
			RTTHistory:   rttHist,
		}
	}

	ft := cs.fileTransferSnapshot()
	st.FileTransfer = uibridge.FileTransferCardState{
		Visible:     ft.visible,
		Active:      ft.active,
		Direction:   ft.direction,
		FileName:    ft.name,
		Detail:      ft.detail,
		SentBytes:   ft.sent,
		TotalBytes:  ft.total,
		Tone:        mapBadgeTone(ft.tone),
		ActionLabel: ft.actionLabel,
		HasAction:   ft.hasAction,
	}

	st.ToastText = cs.sessionToastText
	st.ToastTone = mapBadgeTone(cs.sessionToastTone)
	st.CanAddGuestDevice = a.canRequestAddGuestSession(cs)
	st.AddGuestBusy = a.grantRequestBusy
	st.PortForwardDisabled = cs.isNonDesktopMode() || !cs.permissionSnapshot().PortForward
	st.ActivePortForwards = a.portForwardManagerIfCreated().activeRuleCountForDevice(cs.targetID)
	st.PortForward = a.buildBridgePortForwardState()
	st.Tabs = a.buildSessionTabsState()
	st.EndOverlay = buildSessionEndOverlayState(cs)
	return st
}

func (a *app) buildN4SessionActions(cs *controllerSession) uibridge.SessionActions {
	return uibridge.SessionActions{
		Tr: tr,
		MarkTooltipVisible: func() {
			if cs != nil {
				cs.chromeTooltipVisible = true
			}
		},
		MarkChromeButtonPressed: func() {
			if cs != nil {
				cs.chromeButtonPressed = true
			}
		},
		TogglePopover: func(name string) {
			if cs == nil {
				return
			}
			wasOpen := (name == "display" && cs.displayPopoverOpen) ||
				(name == "audio" && cs.audioPopoverOpen) ||
				(name == "actions" && cs.actionsPopoverOpen)
			cs.closeAllSessionPopovers()
			if !wasOpen {
				switch name {
				case "display":
					cs.displayPopoverOpen = true
					a.refreshTURNNodesAsync(false)
				case "audio":
					cs.audioPopoverOpen = true
				case "actions":
					cs.actionsPopoverOpen = true
				}
			}
			cs.markUIStateDirty()
		},
		ClosePopovers: func() {
			if cs != nil {
				cs.closeAllSessionPopovers()
				cs.markUIStateDirty()
			}
		},
		SetFitMode: func(mode int) {
			if cs != nil {
				cs.setFitMode(mode)
			}
		},
		SnapWindowToAspect: func() {
			if cs != nil {
				cs.snapWindowToRemoteAspect()
			}
		},
		SetQualityPreset: func(preset int) {
			if cs == nil {
				return
			}
			if preset >= 0 && preset < len(cs.resolutionPresets) {
				cs.applyVideoResolutionChoice(preset)
				cs.markUIStateDirty()
			}
		},
		SetFPSIdx: func(idx int) {
			if cs == nil || idx < 0 || idx >= len(protocol.VideoFPSOptions) {
				return
			}
			cs.applyVideoFPSChoice(idx)
			cs.markUIStateDirty()
		},
		SetResolutionIdx: func(idx int) {
			if cs == nil || idx < 0 || idx >= len(cs.resolutionPresets) {
				return
			}
			cs.applyVideoResolutionChoice(idx)
			cs.markUIStateDirty()
		},
		SetCodecIdx: func(idx int) {
			if cs != nil {
				cs.applyVideoCodecChoice(idx)
				cs.markUIStateDirty()
			}
		},
		SwitchToHardwareHEVC: func() {
			if cs != nil {
				cs.switchToHardwareHEVC()
			}
		},
		DismissSoftwareAV1Prompt: func() {
			if cs != nil {
				cs.dismissSoftwareAV1Prompt()
			}
		},
		SetDecoderIdx: func(idx int) {
			if cs != nil {
				cs.applyDecoderModeChoice(idx)
				cs.markUIStateDirty()
			}
		},
		SelectTURNNode: func(host string) {
			if cs != nil {
				cs.closeAllSessionPopovers()
				cs.markUIStateDirty()
			}
			a.setPreferredTURNNode(host, true)
		},
		RefreshTURNNodes: func() {
			if cs != nil {
				cs.markUIStateDirty()
			}
			a.refreshTURNNodesAsync(true)
		},
		ChangeBitrate: func(v int) {
			minMbps, maxMbps := desktopBitrateMinMbps, a.effectiveMaxBitrateMbps()
			if cs != nil {
				_, minMbps, maxMbps, _, _, _ = cs.bitrateDisplaySnapshot()
				draft := clampInt(v, minMbps, maxMbps)
				cs.bitrateSliderDraftMbps = draft
				cs.bitrateSliderDirty = true
				cs.markUIStateDirty()
				return
			}
			a.settingsBitrateMbps = clampInt(v, minMbps, maxMbps)
			a.bitrateSliderDirty = true
		},
		CommitBitrate: func(v int) {
			if cs != nil {
				cs.applyBitrateCapMbps(v)
				cs.markUIStateDirty()
			}
		},
		ResetBitrateAuto: func() {
			if cs != nil {
				cs.applyBitrateCapMbps(0)
				cs.markUIStateDirty()
			}
		},
		RefreshLinkSpeed: a.refreshLocalLinkSpeedAsync,
		ToggleSharpText444: func(_ bool) {
			if cs != nil {
				cs.toggleSharpText444()
			}
		},
		ToggleAudio: func(_ bool) {
			if cs != nil {
				cs.toggleAudio(audio.SourceSystem)
			}
		},
		ToggleMic: func(_ bool) {
			if cs != nil {
				cs.toggleAudio(audio.SourceMicrophone)
			}
		},
		ToggleClipboardSync: func(on bool) {
			if cs != nil {
				cs.setClipboardSyncEnabled(on)
			}
		},
		ToggleLocalCursor: func(on bool) {
			if cs != nil && cs.localCursorEnabled() != on {
				cs.toggleLocalCursor()
			}
		},
		EnableLocalCursor: func() {
			if cs != nil {
				cs.enableLocalCursorFromHint()
			}
		},
		DismissLocalCursorHint: func() {
			if cs != nil {
				cs.dismissLocalCursorHint()
			}
		},
		ToggleSwapCmdCtrl: func(on bool) {
			if cs != nil && cs.swapCmdCtrl != on {
				cs.toggleSwapCmdCtrl()
			}
		},
		ToggleRemoteIME: func(on bool) {
			if cs != nil && cs.useRemoteIME() != on {
				cs.setRemoteIME(on)
			}
		},
		ToggleLockOnDisconnect: func(on bool) {
			if cs != nil {
				cs.setLockOnDisconnect(on)
			}
		},
		SetLockOnDisconnectScope: func(scope string) {
			a.setAutoLockScope(scope, cs)
		},
		RequestAddGuestDevice: func() {
			if cs != nil && a.canRequestAddGuestSession(cs) {
				tok := ""
				if cs.guestClient != nil {
					tok = cs.guestClient.AccessToken()
				}
				cs.closeAllSessionPopovers()
				a.requestAddExternalGrant(cs.targetID, cs.targetName, tok, cs.showSessionToast)
			}
		},
		ToggleRelativeMouse: func(on bool) {
			if cs != nil {
				cs.setRelativeMouseLocked(on)
			}
		},
		ToggleGamepad: func(on bool) {
			if cs != nil {
				cs.setGamepadPassthrough(on)
			}
		},
		SendShowAllWindows: func() {
			if cs != nil {
				cs.sendShowAllWindows()
				cs.closeAllSessionPopovers()
			}
		},
		SendShowDesktop: func() {
			if cs != nil {
				cs.sendShowDesktop()
				cs.closeAllSessionPopovers()
			}
		},
		SendRevealPasswordPrompt: func() {
			if cs != nil {
				cs.sendRevealPasswordPrompt()
			}
		},
		SendCtrlAltDel: func() {
			if cs != nil {
				cs.sendCtrlAltDel()
				cs.closeAllSessionPopovers()
			}
		},
		SendLockScreen: func() {
			if cs != nil {
				cs.sendCtrlAltDel()
				cs.closeAllSessionPopovers()
			}
		},
		SendFile: func() {
			if cs != nil {
				cs.executeSessionShortcut(shortcutSendFile)
			}
		},
		DismissFileTransfer: func() {
			if cs != nil {
				cs.dismissFileTransferCard()
				cs.markUIStateDirty()
			}
		},
		TriggerFileTransferAction: func() {
			if cs != nil {
				cs.triggerFileTransferCardAction()
				cs.markUIStateDirty()
			}
		},
		ToggleDiagnostics: func() {
			if cs != nil {
				cs.closeAllSessionPopovers()
				cs.diagnosticsOpen.Store(!cs.diagnosticsOpen.Load())
				cs.markUIStateDirty()
			}
		},
		ClearLocalViewOnly: func() {
			if cs != nil {
				cs.clearLocalViewOnly()
			}
		},
		CopyDiagnostics: func() {
			if cs != nil {
				cs.copyDiagnosticsReport()
			}
		},
		ToggleFullscreen: func() {
			if cs != nil {
				cs.closeAllSessionPopovers()
				cs.markUIStateDirty()
			}
			if win := a.sessionWin.Load(); win != nil {
				nextFS := !win.IsFullScreen()
				if !nextFS {
					a.reconcileFullscreenChrome(false)
				}
				win.SetFullScreen(nextFS)
			}
		},
		ToggleFullscreenChromeHidden: func() {
			if cs != nil {
				cs.closeAllSessionPopovers()
			}
			a.toggleFullscreenChromeHidden(cs)
		},
		SetFullscreenChromePeek: func(peek bool) {
			a.setFullscreenChromePeek(cs, peek)
		},
		DragFullscreenHandle: func(dx, dy, winW, winH float32) {
			a.dragFullscreenHandle(cs, dx, dy, winW, winH)
		},
		EndFullscreenHandleDrag: func(winW, winH float32, canceled bool) bool {
			return a.endFullscreenHandleDrag(cs, winW, winH, canceled)
		},
		ReconnectTURN: a.reconnectSessionViaTURN,
		Disconnect: func() {
			if cs != nil {
				cs.closeAllSessionPopovers()
			}
			a.closeSession()
		},
		Files: uibridge.FileManagerActions{
			ToggleOpen: func() {
				if cs != nil {
					cs.closeAllSessionPopovers()
					cs.toggleFileManager()
				}
			},
			Close: func() {
				if cs != nil {
					cs.closeFileManager()
				}
			},
			SelectRoot: func(side, path string) {
				if cs != nil {
					cs.navigateFilePane(side, path)
				}
			},
			Navigate: func(side, path string) {
				if cs != nil {
					cs.navigateFilePane(side, path)
				}
			},
			GoUp: func(side string) {
				if cs != nil {
					cs.goUpFilePane(side)
				}
			},
			Refresh: func(side string) {
				if cs != nil {
					cs.refreshFilePane(side)
				}
			},
			SetFilter: func(side, query string) {
				if cs != nil {
					cs.setFilePaneFilter(side, query)
				}
			},
			ToggleSelect: func(side, path string) {
				if cs != nil {
					cs.toggleFilePaneSelect(side, path)
				}
			},
			ToggleSelectAll: func(side string) {
				if cs != nil {
					cs.toggleFilePaneSelectAll(side)
				}
			},
			ClickRow: func(side, path string, isDir bool) {
				if cs != nil {
					cs.clickFilePaneRow(side, path, isDir)
				}
			},
			OpenDir: func(side, path string) {
				if cs != nil {
					cs.navigateFilePane(side, path)
				}
			},
			UploadSelected: func() {
				if cs != nil {
					cs.startUploadSelectedFiles()
				}
			},
			DownloadSelected: func() {
				if cs != nil {
					cs.startDownloadSelectedFiles()
				}
			},
			OpenMkdir: func(side string) {
				if cs != nil {
					cs.openFileManagerModal("mkdir", side)
				}
			},
			OpenRename: func(side string) {
				if cs != nil {
					cs.openFileManagerModal("rename", side)
				}
			},
			OpenDelete: func(side string) {
				if cs != nil {
					cs.openFileManagerModal("delete", side)
				}
			},
			SetModalInput: func(v string) {
				if cs != nil {
					cs.setFileManagerModalInput(v)
				}
			},
			SubmitModal: func() {
				if cs != nil {
					cs.submitFileManagerModal()
				}
			},
			CloseModal: func() {
				if cs != nil {
					cs.closeFileManagerModal()
				}
			},
			ToggleQueue: func() {
				if cs != nil {
					cs.toggleFileTransferQueue()
				}
			},
			ClearCompleted: func() {
				if cs != nil {
					cs.clearCompletedFileTasks()
				}
			},
			CancelTask: func(id string) {
				if cs != nil {
					cs.cancelFileTask(id)
				}
			},
			ResumeTask: func(id string) {
				if cs != nil {
					cs.resumeFileTask(id)
				}
			},
			ResumeAllTasks: func() {
				if cs != nil {
					cs.resumeAllFileTasks()
				}
			},
			OpenLocalPath: openLocalPathInOS,
			QuickSendLegacy: func() {
				if cs != nil {
					cs.chooseAndSendFile()
				}
			},
			DropLocalFilesToRemote: func(paths []string) {
				if cs != nil {
					fm := cs.ensureFileManager()
					remoteDir := ""
					if fm != nil {
						fm.mu.Lock()
						remoteDir = fm.remote.currentPath
						fm.mu.Unlock()
					}
					cs.handleDroppedLocalPaths(paths, remoteDir)
				}
			},
			DragUploadFromLocal: func(path string) {
				if cs != nil {
					cs.dragUploadLocalEntry(path)
				}
			},
			DragDownloadFromRemote: func(path string) {
				if cs != nil {
					cs.dragDownloadRemoteEntry(path)
				}
			},
		},
		Terminal: uibridge.TerminalActions{
			ChangeDraft: func(v string) {
				if cs != nil {
					cs.setTerminalDraft(v)
				}
			},
			SubmitDraft: func() {
				if cs != nil {
					cs.submitTerminalDraft()
				}
			},
			SendKey: func(k string) {
				if cs != nil {
					cs.sendTerminalSpecialKey(k)
				}
			},
			SendInputEvent: func(ev ui.InputEvent) bool {
				if cs != nil {
					return cs.handleTerminalInput(ev)
				}
				return false
			},
			HandlePointer: func(ev ui.InputEvent, padX, padY, fontSize, lineHeight float32) bool {
				if cs != nil {
					return cs.handleTerminalPointer(ev, padX, padY, fontSize, lineHeight)
				}
				return false
			},
			Resize: func(cols, rows int) {
				if cs != nil {
					cs.updateTerminalViewport(cols, rows)
				}
			},
			Paste: func() {
				if cs != nil {
					cs.pasteToTerminal()
				}
			},
			CopyOutput: func() {
				if cs != nil {
					cs.copyTerminalOutput()
				}
			},
			SelectAll: func() {
				if cs != nil {
					cs.selectAllTerminalOutput()
				}
			},
			Clear: func() {
				if cs != nil {
					cs.clearTerminalScreen()
				}
			},
			Restart: func() {
				if cs != nil {
					cs.restartRemoteTerminal()
				}
			},
			SwitchShell: func(id string) {
				if cs != nil {
					cs.switchRemoteShell(id)
				}
			},
			SetDefault: func(id string) {
				if cs != nil {
					cs.setRemoteDefaultShell(id)
				}
			},
		},
		Agent: a.buildN4AgentSessionActions(cs),
		Tabs: uibridge.SessionTabActions{
			SelectTab: func(id string) {
				if cs != nil {
					cs.closeAllSessionPopovers()
				}
				a.selectSessionTab(id)
			},
			CloseTab: func(id string) {
				if cs != nil {
					cs.closeAllSessionPopovers()
				}
				a.closeSessionTab(id)
			},
			ToggleTabAudio: a.toggleSessionTabAudio,
			NewTab: func() {
				if cs != nil {
					cs.closeAllSessionPopovers()
				}
				a.focusWorkbenchForNewTab()
			},
			ReconnectActive: func() {
				if cur := a.session; cur != nil {
					a.reconnectSessionTab(cur, cur.forceRelay)
				}
			},
			ConfirmCloseAll: a.confirmCloseAllSessionTabs,
			CancelCloseAll:  a.cancelCloseAllSessionTabs,
		},
		PortForward: func() uibridge.PortForwardActions {
			pfAct := a.buildBridgePortForwardActions()
			pfAct.OpenForDevice = func(deviceID string) {
				if deviceID == "" && cs != nil {
					deviceID = cs.targetID
				}
				owner := a.sessionPortForwardOwner(cs)
				if owner != "main" {
					cs.closeAllSessionPopovers()
					cs.markUIStateDirty()
				}
				if dev, ok := a.selectedDeviceByID(deviceID); ok {
					a.openPortForwardModalWithOwner(dev, owner)
				} else if cs != nil {
					a.openPortForwardModalWithOwner(client.Device{
						ID:       cs.targetID,
						Name:     cs.targetName,
						Platform: cs.targetPlatform,
						Online:   true,
						Role:     "target",
					}, owner)
				}
			}
			return pfAct
		}(),
	}
}

var _ = protocol.VideoCodecAuto
