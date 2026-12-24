package session

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderOpenPopover(c *ui.Context, tok styles.Tokens, st uibridge.SessionState, act uibridge.SessionActions, reduceMotion bool) {
	if st.OpenPopover == "" {
		return
	}
	dismissTop := float32(0)
	if !st.FullscreenChromeHidden {
		dismissTop = max(c.TitleBar().Height, float32(40)) + 1
		if st.Agent.Active {
			dismissTop += 46
		}
	}
	ui.Box(c).Key("session-pop-dismiss").Absolute().Left(0).Top(dismissTop).Right(0).Bottom(0).ZIndex(10).OnClick(act.ClosePopovers)
	width := float32(296)
	if st.OpenPopover == "display" {
		width = 372
	}
	renderPopBody := func(pop ui.Element) {
		motion.ApplyPopoverTransition(pop, "session-pop:"+st.OpenPopover, reduceMotion).Children(func() {
			kit.HeroCard(c, tok, 12, 14, 10, func() {
				switch st.OpenPopover {
				case "display":
					ui.Scroll(c).WidthPercent(100).MaxHeight(640).Children(func() {
						ui.Column(c).WidthPercent(100).Gap(8).Children(func() {
							renderDisplayPopover(c, tok, st, act, reduceMotion)
						})
					})
				case "audio":
					ui.Text(c, act.Translate("Audio & microphone")).FontSize(styles.TextSM).FontWeight(700).TextColor(tok.ColorTextPrimary)
					kit.ToggleRow(c, tok, act.Translate("Remote sound"), "", st.AudioEnabled, false, reduceMotion, act.ToggleAudio)
					kit.ToggleRow(c, tok, act.Translate("Microphone"), st.MicLabel, st.MicEnabled, !st.MicSupported, reduceMotion, act.ToggleMic)
				case "actions":
					ui.Scroll(c).WidthPercent(100).MaxHeight(640).Children(func() {
						ui.Column(c).WidthPercent(100).Gap(8).Children(func() {
							ui.Text(c, act.Translate("Remote actions")).FontSize(styles.TextSM).FontWeight(700).TextColor(tok.ColorTextPrimary)
							canKey := st.KeyboardAllowed && !st.LocalViewOnly
							if st.RemoteScreenLocked && !st.RemoteSecureDesktopBlocked {
								kit.PrimaryButton(c, tok, act.Translate("Show password box"), kit.ButtonOpts{Icon: icons.Key, FullWidth: true, Height: 34, Disabled: !canKey, ReduceMotion: reduceMotion}, act.SendRevealPasswordPrompt)
							}
							kit.KeycapButton(c, tok, act.Translate("Show All Windows"), kit.ButtonOpts{Icon: icons.AllWindows, FullWidth: true, Height: 34, Disabled: !canKey, ReduceMotion: reduceMotion}, act.SendShowAllWindows)
							kit.KeycapButton(c, tok, act.Translate("Show Desktop"), kit.ButtonOpts{Icon: icons.ShowDesktop, FullWidth: true, Height: 34, Disabled: !canKey, ReduceMotion: reduceMotion}, act.SendShowDesktop)
							kit.KeycapButton(c, tok, "Ctrl + Alt + Del", kit.ButtonOpts{Icon: icons.Keyboard, FullWidth: true, Height: 34, Disabled: !canKey, ReduceMotion: reduceMotion}, act.SendCtrlAltDel)
							kit.KeycapButton(c, tok, act.Translate("Lock remote screen"), kit.ButtonOpts{Icon: icons.Lock, FullWidth: true, Height: 34, Disabled: !canKey, ReduceMotion: reduceMotion}, act.SendLockScreen)
							kit.ToggleRow(c, tok, act.Translate("Clipboard sync"), "", st.ClipboardSync, false, reduceMotion, act.ToggleClipboardSync)
							kit.ToggleRow(c, tok, act.Translate("Local cursor"), act.Translate("Show the local pointer over the remote screen when the remote cursor is hidden."), st.LocalCursor, false, reduceMotion, act.ToggleLocalCursor)
							if st.SwapCmdCtrlVisible {
								kit.ToggleRow(c, tok, act.Translate("Cmd↔Ctrl"), act.Translate("Swap Command and Control keys across macOS and Windows/Linux."), st.SwapCmdCtrl, false, reduceMotion, act.ToggleSwapCmdCtrl)
							}
							kit.ToggleRow(c, tok, act.Translate("Remote IME"), act.Translate("Forward keys directly to the remote input method for native inline composition."), st.RemoteIME, false, reduceMotion, act.ToggleRemoteIME)
							if st.CanAddGuestDevice {
								addLbl := act.Translate("Add to My devices")
								if st.AddGuestBusy {
									addLbl = act.Translate("Waiting for host…")
								}
								kit.PrimaryButton(c, tok, addLbl, kit.ButtonOpts{
									Icon:         icons.Plus,
									Height:       32,
									FullWidth:    true,
									Disabled:     st.AddGuestBusy,
									ReduceMotion: reduceMotion,
								}, act.RequestAddGuestDevice)
								kit.Divider(c, tok)
							}
							lockScopeIdx := 0
							if st.LockOnDisconnectScope == "session" {
								lockScopeIdx = 1
							}
							lockSub := act.Translate("Global mode: syncs to Settings and all sessions.")
							if !st.KeyboardAllowed {
								lockSub = act.Translate("Permission off")
							} else if lockScopeIdx == 1 {
								lockSub = act.Translate("This session only: locks remote screen on disconnect.")
							}
							kit.ToggleRow(c, tok, act.Translate("Auto-lock on disconnect"), lockSub, st.LockOnDisconnect, !st.KeyboardAllowed, reduceMotion, act.ToggleLockOnDisconnect)
							kit.SegmentedGroove(c, tok, []kit.SegmentItem{
								{Label: act.Translate("Global"), Disabled: !st.KeyboardAllowed},
								{Label: act.Translate("This session"), Disabled: !st.KeyboardAllowed},
							}, lockScopeIdx, true, false, reduceMotion, func(idx int) {
								if !st.KeyboardAllowed {
									return
								}
								if idx == 1 {
									act.SetLockOnDisconnectScope("session")
								} else {
									act.SetLockOnDisconnectScope("global")
								}
							})
							if st.PrivacyAvail {
								kit.ToggleRow(c, tok, act.Translate("Privacy curtain"), "", st.PrivacyCurtain, false, reduceMotion, act.TogglePrivacy)
							}
							renderGamingControlsSection(c, tok, st, act, reduceMotion)
						})
					})
				}
			})
		})
	}
	if st.FullscreenChromeHidden && st.FullscreenChromePeek {
		_, winH := c.Size()
		switch st.FullscreenHandleEdge {
		case uibridge.FullscreenHandleEdgeLeft:
			topY := uibridge.FullscreenSideCapsuleTop(st.FullscreenHandlePos, winH, 368)
			renderPopBody(ui.Box(c).Absolute().Left(248).Top(topY).Width(width).ZIndex(12))
			return
		case uibridge.FullscreenHandleEdgeRight:
			topY := uibridge.FullscreenSideCapsuleTop(st.FullscreenHandlePos, winH, 368)
			renderPopBody(ui.Box(c).Absolute().Right(248).Top(topY).Width(width).ZIndex(12))
			return
		default:
			ui.Column(c).Absolute().Top(50).Left(0).Right(0).AlignItems(ui.Center).ZIndex(12).PassThrough().Children(func() {
				renderPopBody(ui.Box(c).Width(width))
			})
			return
		}
	}
	topOffset := float32(46)
	if st.Agent.Active {
		topOffset = 90
	}
	renderPopBody(ui.Box(c).Absolute().Top(topOffset).Right(14).Width(width).ZIndex(11))
}

func renderDisplayPopover(c *ui.Context, tok styles.Tokens, st uibridge.SessionState, act uibridge.SessionActions, reduceMotion bool) {
	ui.Text(c, act.Translate("Display & quality")).FontSize(styles.TextSM).FontWeight(700).TextColor(tok.ColorTextPrimary)

	renderSessionScalingSection(c, tok, st, act, reduceMotion)

	ui.Column(c).WidthPercent(100).Gap(4).Children(func() {
		ui.Text(c, act.Translate("Frame rate")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextSecondary)
		kit.SegmentedGroove(c, tok, []kit.SegmentItem{
			{Label: "30"}, {Label: "60"}, {Label: "90"}, {Label: "120"},
		}, st.SelectedFPSIdx, true, false, reduceMotion, act.SetFPSIdx)
	})

	if len(st.Resolutions) > 0 {
		ui.Column(c).WidthPercent(100).Gap(4).Children(func() {
			ui.Text(c, act.Translate("Resolution")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextSecondary)
			items := make([]kit.SegmentItem, len(st.Resolutions))
			for i, name := range st.Resolutions {
				items[i] = kit.SegmentItem{Label: name}
			}
			kit.SegmentedGroove(c, tok, items, st.SelectedResIdx, true, false, reduceMotion, act.SetResolutionIdx)
		})
	}

	if len(st.CodecOptions) > 0 {
		renderSessionCodecSection(c, tok, st, act, reduceMotion)
	}

	if len(st.DecoderOptions) > 0 {
		renderSessionDecoderSection(c, tok, st, act, reduceMotion)
	}

	renderSessionBitrateGroove(c, tok, st, act, reduceMotion)

	sharpSub := st.SharpTextSubtitle
	if sharpSub == "" {
		sharpSub = act.Translate("Full-chroma 4:4:4 for crisp text on HEVC or VP9.")
		if st.SharpTextDisabled {
			sharpSub = act.Translate("Disabled on TURN relay")
		}
	}
	kit.ToggleRow(c, tok, act.Translate("Sharp Text (4:4:4)"), sharpSub, st.SharpText444 && !st.SharpTextDisabled, st.SharpTextDisabled, reduceMotion, act.ToggleSharpText444)

	renderSessionTURNNodeSection(c, tok, st, act, reduceMotion)
}

func renderSessionScalingSection(c *ui.Context, tok styles.Tokens, st uibridge.SessionState, act uibridge.SessionActions, reduceMotion bool) {
	ui.Column(c).WidthPercent(100).Gap(4).Children(func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, act.Translate("Scaling")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextSecondary)
			ui.Box(c).Grow(1)
			kit.KeycapButton(c, tok, act.Translate("Fit window"), kit.ButtonOpts{
				Height:       24,
				ReduceMotion: reduceMotion,
			}, act.SnapWindowToAspect).Tooltip(act.Translate("Trim empty black bars by resizing the window to match the remote display aspect ratio."))
		})
		kit.SegmentedGroove(c, tok, []kit.SegmentItem{
			{Label: act.Translate("Fit")},
			{Label: act.Translate("Fill")},
			{Label: act.Translate("1:1")},
		}, st.FitMode, true, false, reduceMotion, act.SetFitMode)
	})
}
