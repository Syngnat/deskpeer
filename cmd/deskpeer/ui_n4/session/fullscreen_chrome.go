package session

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func n4HandleChevronIcon(edge uint8) icons.Name {
	switch edge {
	case uibridge.FullscreenHandleEdgeLeft:
		return icons.ChevronRight
	case uibridge.FullscreenHandleEdgeRight:
		return icons.ChevronLeft
	default:
		return icons.ChevronDown
	}
}

func renderFullscreenGrabHandle(c *ui.Context, tok styles.Tokens, st uibridge.SessionState, act uibridge.SessionActions) {
	winW, winH := c.Size()
	x, y, w, h := uibridge.FullscreenHandleRect(st.FullscreenHandleEdge, st.FullscreenHandlePos, winW, winH)
	if st.FullscreenHandleDragging {
		x = st.FullscreenHandleDragX
		y = st.FullscreenHandleDragY
	}
	cursor := ui.CursorGrab
	if st.FullscreenHandleDragging {
		cursor = ui.CursorGrabbing
	}

	ui.Box(c).Absolute().Fill().PassThrough().Children(func() {
		// Floating capsule dockable to Top, Left, or Right
		// (never Bottom). The native video layer is punched through at this
		// rectangle by the presenter, so the pill stays visible over live video.
		// Drag to reposition along Top/Left/Right; click to reveal floating controls (L-068: no Tooltip).
		btn := ui.ButtonBase(c).
			Key("n4-fs-chrome-handle").
			Label(act.Translate("Show top bar")).
			Absolute().
			Left(x).
			Top(y).
			Width(w).
			Height(h).
			Radius(min(w, h) / 2).
			Cursor(cursor).
			AlignItems(ui.Center).
			Justify(ui.Center)
		bg := tok.ColorStageSurface
		border := tok.ColorStageBorder
		fg := tok.ColorStageMuted
		if btn.Hovered() || btn.Pressed() || st.FullscreenHandleDragging {
			bg = tok.ColorStageAccent
			border = tok.ColorStageAccent
			fg = tok.ColorTextOnPrimary
		}
		btn.Background(bg).Border(1, border).Children(func() {
			ui.Icon(c, icons.SVG(n4HandleChevronIcon(st.FullscreenHandleEdge))).Size(11, 11).TextColor(fg)
		})
		dx, dy, held := btn.Dragged()
		wasDragged := false
		if held {
			act.DragFullscreenHandle(dx, dy, winW, winH)
		} else {
			wasDragged = act.EndFullscreenHandleDrag(winW, winH, btn.PressCanceled())
		}
		if btn.Clicked() && !wasDragged {
			act.SetFullscreenChromePeek(true)
		}
	})
}

func renderFullscreenFloatingChrome(
	c *ui.Context,
	tok styles.Tokens,
	st uibridge.SessionState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	if st.FullscreenHandleEdge == uibridge.FullscreenHandleEdgeLeft || st.FullscreenHandleEdge == uibridge.FullscreenHandleEdgeRight {
		renderFullscreenSideCapsule(c, tok, st, act, reduceMotion)
		return
	}
	ui.Column(c).Absolute().Top(6).Left(0).Right(0).AlignItems(ui.Center).ZIndex(11).PassThrough().Children(func() {
		capsule := ui.Row(c).
			Key("n4-fs-floating-capsule").
			Height(38).
			Padding(0, 10).
			Gap(6).
			AlignItems(ui.Center).
			Radius(styles.RadiusMD).
			OnClick(func() {})
		styles.ApplySurface(capsule, tok, styles.SurfaceModal, false, false).Children(func() {
			if len(st.Tabs.Items) > 1 {
				ui.ScrollHorizontal(c).Shrink(1).MinWidth(0).MaxWidth(320).Height(28).Scrollbars(false).Children(func() {
					ui.Row(c).Gap(5).AlignItems(ui.Center).Height(28).Children(func() {
						for _, tab := range st.Tabs.Items {
							renderN4SessionTabPill(c, tok, tab, act, reduceMotion)
						}
					})
				})
				kit.VerticalDivider(c, tok, 18)
			} else if st.DeviceName != "" {
				dotColor := tok.ColorSuccess
				if !st.Connected {
					dotColor = tok.ColorStageAccent
				}
				ui.Row(c).Gap(6).Padding(0, 4, 0, 2).AlignItems(ui.Center).Shrink(0).Children(func() {
					ui.Box(c).Width(6).Height(6).Radius(3).Background(dotColor).Shrink(0)
					ui.Text(c, st.DeviceName).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary).SingleLine().TruncateMiddle().MaxWidth(112)
				})
			}
			renderSessionControls(c, tok, st, act, reduceMotion, true)
		})
	})
}

func renderFullscreenSideCapsule(
	c *ui.Context,
	tok styles.Tokens,
	st uibridge.SessionState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	_, winH := c.Size()
	const estHeight float32 = 368
	topY := uibridge.FullscreenSideCapsuleTop(st.FullscreenHandlePos, winH, estHeight)
	sideArrow := icons.ChevronRight
	collapseIc := icons.ChevronLeft
	if st.FullscreenHandleEdge == uibridge.FullscreenHandleEdgeRight {
		sideArrow = icons.ChevronLeft
		collapseIc = icons.ChevronRight
	}

	dock := ui.Column(c).
		Key("n4-fs-side-capsule").
		Absolute().
		Top(topY).
		Width(236).
		Padding(10, 10).
		Gap(6).
		Radius(styles.RadiusMD).
		ZIndex(11).
		OnClick(func() {})
	if st.FullscreenHandleEdge == uibridge.FullscreenHandleEdgeLeft {
		dock.Left(6)
	} else {
		dock.Right(6)
	}
	styles.ApplySurface(dock, tok, styles.SurfaceModal, false, false).Children(func() {
		// Header: status dot + device name + collapse button
		ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
			dotColor := tok.ColorSuccess
			if !st.Connected {
				dotColor = tok.ColorStageAccent
			}
			title := st.DeviceName
			if title == "" {
				title = act.Translate("Remote session")
			}
			ui.Box(c).Width(7).Height(7).Radius(3.5).Background(dotColor).Shrink(0)
			ui.Text(c, title).FontSize(styles.TextXS).FontWeight(650).TextColor(tok.ColorTextPrimary).SingleLine().TruncateMiddle().Grow(1)
			kit.IconKeycap(c, tok, collapseIc, act.Translate("Collapse"), 26, false, false, reduceMotion, func() {
				act.ClosePopovers()
				act.SetFullscreenChromePeek(false)
			}).Tooltip(act.Translate("Collapse"))
		})

		if len(st.Tabs.Items) > 1 {
			ui.Column(c).WidthPercent(100).Gap(4).Children(func() {
				for _, tab := range st.Tabs.Items {
					tabID := tab.ID
					renderN4SideMenuButton(c, tok, tab.Title, tab.Title, n4TabKindIcon(tab.Kind), 0, tab.Active, false, reduceMotion, func() {
						act.Tabs.SelectTab(tabID)
					})
				}
			})
		}

		diagText := st.CompactMeta
		if diagText == "" {
			diagText = act.Translate("Diagnostics")
		}
		renderN4SideMenuButton(c, tok, diagText, act.Translate("Diagnostics"), icons.Activity, 0, st.Diagnostics.Open, false, reduceMotion, act.ToggleDiagnostics).
			Tooltip(act.Translate("Diagnostics"))

		ui.Box(c).WidthPercent(100).Height(1).Background(tok.ColorDivider).Shrink(0)

		if !st.Terminal.Active {
			renderN4SideMenuButton(c, tok, act.Translate("Display"), act.Translate("Display"), icons.Monitor, sideArrow, st.OpenPopover == "display", false, reduceMotion, func() { act.TogglePopover("display") })
			renderN4SideMenuButton(c, tok, act.Translate("Actions"), act.Translate("Actions"), icons.Sliders, sideArrow, st.OpenPopover == "actions", false, reduceMotion, func() { act.TogglePopover("actions") })

			audioIc := icons.Volume
			if !st.AudioEnabled {
				audioIc = icons.VolumeOff
			}
			renderN4SideMenuButton(c, tok, act.Translate("Audio"), act.Translate("Audio"), audioIc, sideArrow, st.OpenPopover == "audio", false, reduceMotion, func() { act.TogglePopover("audio") })
		}

		filesText := act.Translate("File Transfer")
		if st.Files.ActiveTaskCount > 0 {
			filesText = fmt.Sprintf("%s (%d)", filesText, st.Files.ActiveTaskCount)
		}
		renderN4SideMenuButton(c, tok, filesText, act.Translate("File Transfer"), icons.Folder, 0, st.Files.Open, st.FilesDisabled, reduceMotion, act.Files.ToggleOpen)

		ui.Box(c).WidthPercent(100).Height(1).Background(tok.ColorDivider).Shrink(0)

		renderN4SideMenuButton(c, tok, act.Translate("Pin top bar"), act.Translate("Pin top bar"), icons.ChevronDown, 0, false, false, reduceMotion, act.ToggleFullscreenChromeHidden)
		renderN4SideMenuButton(c, tok, act.Translate("Exit fullscreen"), act.Translate("Exit fullscreen"), icons.Maximize, 0, false, false, reduceMotion, act.ToggleFullscreen)

		kit.DangerButton(c, tok, act.Translate("Disconnect"), true, kit.ButtonOpts{
			Icon:         icons.Power,
			Height:       28,
			FullWidth:    true,
			ReduceMotion: reduceMotion,
		}, act.Disconnect)
	})
}

func renderN4SideMenuButton(c *ui.Context, tok styles.Tokens, text, a11yLabel string, icon, trailing icons.Name, active, disabled, reduceMotion bool, onClick func()) ui.Element {
	btn := ui.ButtonBase(c).
		Label(a11yLabel).
		WidthPercent(100).
		Height(28).
		Padding(0, 9).
		Gap(7).
		Radius(styles.RadiusSM).
		AlignItems(ui.Center).
		Disabled(disabled)
	if disabled {
		btn.Opacity(motion.DisabledOpacity)
	} else {
		motion.ApplyTactilePose(btn, btn.Hovered(), btn.Pressed(), reduceMotion)
		motion.ApplySurfaceTransition(btn, reduceMotion)
	}
	kind := styles.SurfaceKeycap
	fg := tok.ColorTextPrimary
	trailFG := tok.ColorTextMuted
	if active {
		kind = styles.SurfacePrimary
		fg = tok.ColorTextOnPrimary
		trailFG = tok.ColorTextOnPrimary
	}
	styles.ApplySurface(btn, tok, kind, btn.Hovered() && !disabled, btn.Focused()).Children(func() {
		if icon != 0 {
			ui.Icon(c, icons.SVG(icon)).Size(float32(icons.SizeSM), float32(icons.SizeSM)).TextColor(fg).Shrink(0)
		}
		// The diagnostics row carries the live "1440p · 30fps · P2P · RTT 14ms"
		// telemetry, whose digits change every second: roll them like the drawer's
		// metric wells. Action rows (Display, Files, Exit) keep still text so
		// pressing them never animates (LESSONS L-028).
		label := ui.Text(c, text).FontSize(styles.TextXS).FontWeight(500).TextColor(fg).SingleLine().TruncateMiddle().Grow(1)
		if n4MenuShowsTelemetry(text) {
			motion.ApplyNumericTransition(label, reduceMotion)
		}
		if trailing != 0 {
			ui.Icon(c, icons.SVG(trailing)).Size(float32(icons.SizeXS), float32(icons.SizeXS)).TextColor(trailFG).Shrink(0)
		}
	})
	if btn.Clicked() && !disabled && onClick != nil {
		onClick()
	}
	return btn
}

// n4MenuShowsTelemetry reports whether a side-menu row carries the live
// telemetry string ("1440p · 30fps · P2P · RTT 14ms") rather than a static
// action label, so only the ticking row gets the odometer roll.
func n4MenuShowsTelemetry(text string) bool {
	return strings.Contains(text, " · ")
}
