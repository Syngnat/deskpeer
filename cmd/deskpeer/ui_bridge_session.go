package main

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"

	uin4 "syngnat.top/deskpeer/cmd/deskpeer/ui_n4"
	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/audio"
	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/protocol"
)

func (a *app) renderN4SessionView(c *ui.Context) {
	cs := a.session
	stageStatus := buildSessionStageStatus(cs, a.status, a.err)
	st := a.buildN4SessionState(c, cs, stageStatus)
	act := a.buildN4SessionActions(cs)

	a.registerSessionWindowShortcuts(c, cs)

	uin4.RenderSessionWindow(c, st, act, func() {
		if cs != nil && cs.bitmap != nil {
			imageView := ui.Image(c, cs.bitmap).
				Fill().
				Fit(ui.Contain).
				Bind(&cs.screen)
			if !stageStatus.Visible {
				imageView = imageView.
					Focusable().
					AutoFocus().
					TextCaret(ui.Rect{X: 0, Y: 0, W: 1, H: 16})
				if cursor, ok := cs.activePointerCursor(); ok {
					imageView = imageView.Cursor(cursor)
				}
				imageView.HandleInput(func(ev ui.InputEvent) bool {
					return cs.handleInput(c, ev)
				})
			}
		}
	})
}

func (a *app) buildN4SessionState(c *ui.Context, cs *controllerSession, stage sessionStageStatus) uibridge.SessionState {
	st := uibridge.SessionState{
		Dark:          a.resolveDarkMode(c),
		HighContrast:  c.Preferences().HighContrast,
		ReduceMotion:  c.Preferences().ReduceMotion,
		DeviceName:    tr("Remote session"),
		StatusText:    stage.Title,
		HasVideoFrame: !stage.Visible,
	}
	if cs == nil {
		return st
	}
	st.DeviceName = cs.targetName
	if strings.TrimSpace(st.DeviceName) == "" {
		st.DeviceName = tr("Remote desktop")
	}
	st.CompactMeta = compactSessionMeta(cs)
	st.Connected = cs.mediaConnected.Load()
	st.ForceRelay = cs.forceRelay
	access := cs.permissionSnapshot()
	st.Terminal = cs.terminalSnapshot()
	st.Agent = cs.agentSnapshot()
	st.Files = cs.fileManagerSnapshot()
	st.ViewOnly = !st.Terminal.Active && !st.Agent.Active && !st.Files.Standalone && !access.Mouse && !access.Keyboard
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
	st.SwapCmdCtrlVisible = runtime.GOOS == "darwin" || strings.EqualFold(cs.targetPlatform, "darwin") || cs.swapCmdCtrl
	st.SwapCmdCtrl = cs.swapCmdCtrl

	for _, m := range cs.monitors {
		lbl := fmt.Sprintf("%s %d (%dx%d)", tr("Display"), m.ID+1, m.Width, m.Height)
		st.Monitors = append(st.Monitors, uibridge.MonitorOption{
			Index:  m.ID,
			Label:  lbl,
			Active: m.ID == cs.selectedMonitor,
		})
	}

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

	choices := cs.videoCodecChoicesSnapshot()
	if len(choices) > 0 {
		st.CodecOptions = make([]string, len(choices))
		for i, codec := range choices {
			if codec == protocol.VideoCodecAuto {
				st.CodecOptions[i] = tr("Auto")
			} else {
				st.CodecOptions[i] = strings.ToUpper(string(codec))
			}
		}
		st.SelectedCodecIdx = cs.clampedVideoCodecIndex(len(choices))
		st.ActiveCodec = st.CodecOptions[st.SelectedCodecIdx]
	}
	st.EncoderSpeedOptions = desktopEncoderSpeedOptionLabels()
	st.SelectedEncoderSpeedIdx = desktopEncoderSpeedIndex(cs.encoderSpeed)
	if cs.encoderSpeed == "" {
		st.ActiveEncoderSpeedLabel = cs.activeEncoderSpeedLabel()
	}
	decoderChoices := cs.decoderModeChoicesForActiveCodec()
	st.DecoderOptions = make([]string, len(decoderChoices))
	for index, choice := range decoderChoices {
		st.DecoderOptions[index] = desktopDecoderModeLabel(choice)
	}
	st.SelectedDecoderIdx = desktopDecoderModeChoiceIndex(cs.decoderModeSnapshot(), decoderChoices)
	st.PreferredTURNNode, st.TURNNodes, st.ActiveTURNLabel, st.TURNProbeBusy = a.buildBridgeTURNNodes()

	curMbps, minMbps, maxMbps, midMbps, isAuto, linkLbl := cs.bitrateDisplaySnapshot()
	st.BitrateMbps = curMbps
	st.BitrateAuto = isAuto
	st.MinBitrateMbps = minMbps
	st.MaxBitrateMbps = maxMbps
	st.MidBitrateMbps = midMbps
	st.LinkSpeedLabel = linkLbl
	relaySharp := cs.sharpTextDisabledForRelay()
	st.SharpText444 = cs.sharpText444 && !relaySharp
	st.SharpTextDisabled = relaySharp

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
	lossPct := 0.0
	if total := float64(tel.PacketsReceived) + float64(tel.PacketsLost); total > 0 {
		lossPct = float64(tel.PacketsLost) * 100.0 / total
	}
	st.Diagnostics = uibridge.SessionDiagnosticsState{
		Open:        cs.diagnosticsOpen.Load(),
		RTTMs:       tel.RTTMs,
		FPS:         fpsVal,
		PacketLoss:  lossPct,
		BitrateMbps: bitrate,
		CodecLabel:  strings.ToUpper(string(cs.currentVideoCodecPreference())),
		Resolution:  resLbl,
		PathLabel:   pathLbl,
		DecodeMode:  cs.decoderModeDiagnostic(),
		RTTHistory:  rttHist,
	}

	ft := cs.fileTransferSnapshot()
	st.FileTransfer = uibridge.FileTransferCardState{
		Visible:    ft.visible,
		Active:     ft.active,
		Direction:  ft.direction,
		FileName:   ft.name,
		Detail:     ft.detail,
		SentBytes:  ft.sent,
		TotalBytes: ft.total,
		Tone:       mapBadgeTone(ft.tone),
	}

	st.ToastText = cs.sessionToastText
	st.ToastTone = mapBadgeTone(cs.sessionToastTone)
	return st
}

func (a *app) buildN4SessionActions(cs *controllerSession) uibridge.SessionActions {
	return uibridge.SessionActions{
		Tr: tr,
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
		},
		ClosePopovers: func() {
			if cs != nil {
				cs.closeAllSessionPopovers()
			}
		},
		SelectMonitor: func(idx int) {
			if cs != nil {
				cs.selectMonitor(idx)
				cs.closeAllSessionPopovers()
			}
		},
		SetQualityPreset: func(preset int) {
			if cs == nil {
				return
			}
			if preset >= 0 && preset < len(cs.resolutionPresets) {
				cs.videoResolutionIndex = preset
				cs.status = fmt.Sprintf(tr("Resolution: %s"), cs.resolutionPresets[preset].Name)
				cs.sendVideoSettings()
			}
		},
		SetFPSIdx: func(idx int) {
			if cs == nil || idx < 0 || idx >= len(protocol.VideoFPSOptions) {
				return
			}
			cs.videoFPSIndex = idx
			cs.status = fmt.Sprintf(tr("Frame rate: %d fps"), protocol.VideoFPSOptions[idx])
			cs.sendVideoSettings()
		},
		SetResolutionIdx: func(idx int) {
			if cs == nil || idx < 0 || idx >= len(cs.resolutionPresets) {
				return
			}
			if cs.videoResolutionIndex != idx {
				cs.videoResolutionIndex = idx
				cs.status = fmt.Sprintf(tr("Resolution: %s"), cs.resolutionPresets[idx].Name)
				cs.sendVideoSettings()
			}
		},
		SetCodecIdx: func(idx int) {
			if cs != nil {
				cs.applyVideoCodecChoice(idx)
			}
		},
		SetEncoderSpeedIdx: func(idx int) {
			if cs != nil {
				cs.applyEncoderSpeedChoice(idx)
			}
		},
		SetDecoderIdx: func(idx int) {
			if cs != nil {
				cs.applyDecoderModeChoice(idx)
			}
		},
		SelectTURNNode: func(host string) {
			if cs != nil {
				cs.closeAllSessionPopovers()
			}
			a.setPreferredTURNNode(host, true)
		},
		RefreshTURNNodes: func() {
			a.refreshTURNNodesAsync(true)
		},
		ChangeBitrate: func(v int) {
			minMbps, maxMbps := desktopBitrateMinMbps, a.effectiveMaxBitrateMbps()
			if cs != nil {
				_, minMbps, maxMbps, _, _, _ = cs.bitrateDisplaySnapshot()
			}
			a.settingsBitrateMbps = clampInt(v, minMbps, maxMbps)
			a.bitrateSliderDirty = true
		},
		CommitBitrate: func(v int) {
			if cs != nil {
				cs.applyBitrateCapMbps(v)
			}
		},
		ResetBitrateAuto: func() {
			if cs != nil {
				cs.applyBitrateCapMbps(0)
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
		ToggleSwapCmdCtrl: func(on bool) {
			if cs != nil && cs.swapCmdCtrl != on {
				cs.toggleSwapCmdCtrl()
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
			}
		},
		ToggleDiagnostics: func() {
			if cs != nil {
				cs.diagnosticsOpen.Store(!cs.diagnosticsOpen.Load())
			}
		},
		CopyDiagnostics: func() {
			if cs != nil {
				tel, _, br := cs.telemetrySnapshot()
				lossPct := 0.0
				if total := float64(tel.PacketsReceived) + float64(tel.PacketsLost); total > 0 {
					lossPct = float64(tel.PacketsLost) * 100.0 / total
				}
				summary := fmt.Sprintf("Device=%s RTT=%.1fms Jitter=%.2fms Loss=%.2f%% Bitrate=%.2fMbps Codec=%s",
					cs.targetName, tel.RTTMs, tel.JitterMs, lossPct, br, string(cs.currentVideoCodecPreference()))
				_ = clipboard.New().Write(clipboard.KindText, []byte(summary))
				cs.showSessionToast(tr("Diagnostics copied"), badgeSuccess)
			}
		},
		ToggleFullscreen: func() {
			if win := a.sessionWin.Load(); win != nil {
				win.SetFullScreen(!win.IsFullScreen())
			}
		},
		ReconnectTURN: a.reconnectSessionViaTURN,
		Disconnect:    a.closeSession,
		Files: uibridge.FileManagerActions{
			ToggleOpen: func() {
				if cs != nil {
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
			OpenLocalPath: openLocalPathInOS,
			QuickSendLegacy: func() {
				if cs != nil {
					cs.chooseAndSendFile()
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
	}
}

var _ = protocol.VideoCodecAuto
