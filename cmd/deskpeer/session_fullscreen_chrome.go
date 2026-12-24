package main

import (
	"fmt"
	"math"
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

const (
	fullscreenChromeHideThresholdPx     float32 = 64
	fullscreenChromeSidePanelWidthPx    float32 = 236
	fullscreenChromeSideHideThresholdPx float32 = 258
	fullscreenHandleDragThresholdPx     float32 = 5
)

func (a *app) fullscreenHandlePosValue() float32 {
	if a == nil || !a.fullscreenHandlePosInit {
		return 0.5
	}
	return a.fullscreenHandlePos
}

func (a *app) dragFullscreenHandle(cs *controllerSession, dx, dy, winW, winH float32) {
	if a == nil {
		return
	}
	if winW <= 0 {
		winW = 1280
	}
	if winH <= 0 {
		winH = 800
	}
	x0, y0, w, h := uibridge.FullscreenHandleRect(a.fullscreenHandleEdge, a.fullscreenHandlePosValue(), winW, winH)
	if !a.fullscreenHandleDragging {
		a.fullscreenHandleDragging = true
		a.fullscreenHandleDragMoved = false
		a.fullscreenHandleDragDist = 0
		a.fullscreenHandleDragX = x0
		a.fullscreenHandleDragY = y0
	}
	if dx == 0 && dy == 0 {
		return
	}
	a.fullscreenHandleDragDist += float32(math.Abs(float64(dx)) + math.Abs(float64(dy)))
	maxX := max(float32(0), winW-w)
	maxY := max(float32(0), winH-h-uibridge.FullscreenHandleMarginBottom)
	a.fullscreenHandleDragX = min(max(a.fullscreenHandleDragX+dx, 0), maxX)
	a.fullscreenHandleDragY = min(max(a.fullscreenHandleDragY+dy, 0), maxY)
	if a.fullscreenHandleDragDist >= fullscreenHandleDragThresholdPx {
		a.fullscreenHandleDragMoved = true
	}
	if cs != nil {
		cs.markUIStateDirty()
	}
	if win := a.sessionWin.Load(); win != nil {
		win.Invalidate()
	}
}

func (a *app) endFullscreenHandleDrag(cs *controllerSession, winW, winH float32, canceled bool) bool {
	if a == nil || !a.fullscreenHandleDragging {
		return false
	}
	wasDragged := a.fullscreenHandleDragMoved
	if !canceled && wasDragged {
		_, _, w, h := uibridge.FullscreenHandleRect(a.fullscreenHandleEdge, a.fullscreenHandlePosValue(), winW, winH)
		edge, pos := uibridge.SnapFullscreenHandle(a.fullscreenHandleDragX+w/2, a.fullscreenHandleDragY+h/2, winW, winH)
		a.fullscreenHandleEdge = edge
		a.fullscreenHandlePos = pos
		a.fullscreenHandlePosInit = true
	}
	a.fullscreenHandleDragging = false
	a.fullscreenHandleDragMoved = false
	a.fullscreenHandleDragDist = 0
	if cs != nil {
		cs.markUIStateDirty()
	}
	if win := a.sessionWin.Load(); win != nil {
		win.Invalidate()
	}
	return wasDragged
}

func isOutsideFullscreenPeek(edge uint8, x, y, winW float32) bool {
	switch edge {
	case uibridge.FullscreenHandleEdgeLeft:
		return x > fullscreenChromeSideHideThresholdPx
	case uibridge.FullscreenHandleEdgeRight:
		return winW > 0 && x < winW-fullscreenChromeSideHideThresholdPx
	default:
		return y > fullscreenChromeHideThresholdPx
	}
}

func (a *app) syncFullscreenChromeCollapsedAtomic(hidden, peek bool) {
	if a == nil {
		return
	}
	a.fullscreenChromeCollapsed.Store(hidden && !peek)
}

func (a *app) reconcileFullscreenChrome(isFullscreen bool) (hidden, peek bool) {
	if a == nil {
		return false, false
	}
	if !isFullscreen {
		a.fullscreenChromeWasFS = false
		a.fullscreenChromeHidden = false
		a.fullscreenChromePeek = false
		a.syncFullscreenChromeCollapsedAtomic(false, false)
		return false, false
	}
	if !a.fullscreenChromeWasFS {
		a.fullscreenChromeWasFS = true
		a.fullscreenChromeHidden = !a.fullscreenChromePinned
		a.fullscreenChromePeek = false
	}
	a.syncFullscreenChromeCollapsedAtomic(a.fullscreenChromeHidden, a.fullscreenChromePeek)
	return a.fullscreenChromeHidden, a.fullscreenChromePeek
}

func (a *app) canHideFullscreenChrome(cs *controllerSession, stageVisible bool, isFullscreen bool) bool {
	if a == nil || !isFullscreen || cs == nil {
		return false
	}
	if cs.ended.Load() || stageVisible || cs.isNonDesktopMode() || cs.isFileManagerOpen() || cs.codecPrompt.open || a.sessionClosePromptOpen || a.pfUI.openAtomic.Load() {
		return false
	}
	return true
}

func (a *app) fullscreenChromeKeepAlive(cs *controllerSession) bool {
	if a == nil || cs == nil {
		return false
	}
	return cs.displayPopoverOpen ||
		cs.audioPopoverOpen ||
		cs.actionsPopoverOpen ||
		cs.codecPrompt.open ||
		cs.diagnosticsOpen.Load() ||
		a.sessionClosePromptOpen ||
		a.pfUI.openAtomic.Load()
}

func (a *app) fullscreenChromeEffectiveState(cs *controllerSession, stageVisible bool, isFullscreen bool) (hidden, peek bool) {
	hidden, peek = a.reconcileFullscreenChrome(isFullscreen)
	if !a.canHideFullscreenChrome(cs, stageVisible, isFullscreen) {
		a.syncFullscreenChromeCollapsedAtomic(false, false)
		return false, false
	}
	if hidden && a.fullscreenChromeKeepAlive(cs) {
		peek = true
	}
	a.syncFullscreenChromeCollapsedAtomic(hidden, peek)
	return hidden, peek
}

func (a *app) setFullscreenChromeHidden(cs *controllerSession, hidden bool) {
	if a == nil {
		return
	}
	isFS := sessionWindowFullscreen(a, cs)
	if hidden && !isFS {
		hidden = false
	}
	if isFS {
		a.fullscreenChromeWasFS = true
		a.fullscreenChromePinned = !hidden
	}
	a.fullscreenChromeHidden = hidden
	a.fullscreenChromePeek = false
	a.syncFullscreenChromeCollapsedAtomic(a.fullscreenChromeHidden, a.fullscreenChromePeek)
	if cs != nil {
		if hidden {
			cs.closeAllSessionPopovers()
			hint := shortcutHintLabel(a.shortcutPrefs(), shortcutToggleFullscreen)
			if strings.TrimSpace(hint) != "" {
				cs.showSessionToast(fmt.Sprintf(tr("Top bar hidden — click the top handle to show, press %s to exit fullscreen"), hint), badgeNeutral)
			} else {
				cs.showSessionToast(tr("Top bar hidden — click the top handle to show"), badgeNeutral)
			}
		} else {
			cs.showSessionToast(tr("Top bar pinned"), badgeNeutral)
		}
		cs.markUIStateDirty()
	}
	if win := a.sessionWin.Load(); win != nil {
		win.Invalidate()
	}
}

func (a *app) toggleFullscreenChromeHidden(cs *controllerSession) {
	if a == nil {
		return
	}
	a.setFullscreenChromeHidden(cs, !a.fullscreenChromeHidden)
}

func (a *app) setFullscreenChromePeek(cs *controllerSession, peek bool) {
	if a == nil || !a.fullscreenChromeHidden {
		return
	}
	if !peek && a.fullscreenChromeKeepAlive(cs) {
		return
	}
	if a.fullscreenChromePeek == peek {
		return
	}
	a.fullscreenChromePeek = peek
	a.syncFullscreenChromeCollapsedAtomic(a.fullscreenChromeHidden, a.fullscreenChromePeek)
	if cs != nil {
		cs.markUIStateDirty()
	}
	if win := a.sessionWin.Load(); win != nil {
		win.Invalidate()
	}
}

func (a *app) handleFullscreenChromePointerMove(cs *controllerSession, x, y, winW float32, heldButton bool) {
	if a == nil || cs == nil || !a.fullscreenChromeHidden {
		return
	}
	if !sessionWindowFullscreen(a, cs) {
		a.reconcileFullscreenChrome(false)
		return
	}
	if heldButton {
		return
	}
	// Never auto-reveal on edge hover: users frequently click remote browser tabs
	// and window/sidebar controls along edges. Only auto-collapse the peeking capsule
	// once the pointer moves away from its docked edge.
	if a.fullscreenChromePeek && isOutsideFullscreenPeek(a.fullscreenHandleEdge, x, y, winW) {
		a.setFullscreenChromePeek(cs, false)
	}
}

func (a *app) handleFullscreenChromePointerDown(cs *controllerSession, x, y, winW float32) {
	if a == nil || cs == nil || !a.fullscreenChromeHidden || !a.fullscreenChromePeek {
		return
	}
	if isOutsideFullscreenPeek(a.fullscreenHandleEdge, x, y, winW) {
		a.setFullscreenChromePeek(cs, false)
	}
}

// syncFullscreenHandleHole mirrors the collapsed pull handle into the native
// video layer as a transparent, capsule-shaped cut-out. Without it the direct
// Metal layer (zPosition above every MyGo layer, L-085) covers the pill and
// users only discover it by hovering the exact hidden rectangle (L-090).
func (a *app) syncFullscreenHandleHole(c *ui.Context, cs *controllerSession, isFS, hidden, peek bool) {
	if cs == nil {
		return
	}
	if !isFS || !hidden || peek || cs.ended.Load() || cs.isNonDesktopMode() || cs.isFileManagerOpen() {
		cs.setStageHole(0, 0, 0, 0)
		return
	}
	winW, winH := c.Size()
	x, y, w, h := uibridge.FullscreenHandleRect(a.fullscreenHandleEdge, a.fullscreenHandlePosValue(), winW, winH)
	if a.fullscreenHandleDragging && a.fullscreenHandleDragMoved {
		x, y = a.fullscreenHandleDragX, a.fullscreenHandleDragY
	}
	cs.setStageHole(
		int(math.Round(float64(x))),
		int(math.Round(float64(y))),
		int(math.Round(float64(w))),
		int(math.Round(float64(h))),
	)
}

func fullscreenHandleChevronIcon(edge uint8) icons.Name {
	switch edge {
	case uibridge.FullscreenHandleEdgeLeft:
		return icons.ChevronRight
	case uibridge.FullscreenHandleEdgeRight:
		return icons.ChevronLeft
	default:
		return icons.ChevronDown
	}
}

func (a *app) render12TFullscreenGrabHandle(c *ui.Context, p palette, cs *controllerSession) {
	winW, winH := c.Size()
	x, y, w, h := uibridge.FullscreenHandleRect(a.fullscreenHandleEdge, a.fullscreenHandlePosValue(), winW, winH)
	dragging := a.fullscreenHandleDragging && a.fullscreenHandleDragMoved
	if dragging {
		x = a.fullscreenHandleDragX
		y = a.fullscreenHandleDragY
	}
	cursor := ui.CursorGrab
	if a.fullscreenHandleDragging {
		cursor = ui.CursorGrabbing
	}

	ui.Box(c).Absolute().Fill().PassThrough().Children(func() {
		// Floating capsule dockable to Top, Left, or Right
		// (never Bottom). The native video layer is punched through at this
		// rectangle by the presenter, so the pill stays visible over live
		// video instead of only appearing while hovered (L-090).
		// Drag to reposition along Top/Left/Right; click to open floating controls (L-068: no Tooltip).
		btn := ui.ButtonBase(c).
			Key("12t-fs-chrome-handle").
			Label(tr("Show top bar")).
			Absolute().
			Left(x).
			Top(y).
			Width(w).
			Height(h).
			Radius(min(w, h) / 2).
			Cursor(cursor).
			AlignItems(ui.Center).
			Justify(ui.Center)
		bg := p.TopBarBG
		border := p.BorderStrong
		fg := p.TextMuted
		if btn.Hovered() || btn.Pressed() || dragging {
			bg = p.Accent
			border = p.AccentBorder
			fg = p.AccentText
		}
		btn.Background(bg).Border(1, border).Children(func() {
			ui.Icon(c, icons.SVG(fullscreenHandleChevronIcon(a.fullscreenHandleEdge))).Size(13, 13).TextColor(fg)
		})
		dx, dy, held := btn.Dragged()
		wasDragged := false
		if held {
			a.dragFullscreenHandle(cs, dx, dy, winW, winH)
		} else if a.fullscreenHandleDragging {
			wasDragged = a.endFullscreenHandleDrag(cs, winW, winH, btn.PressCanceled())
		}
		if btn.Clicked() && !wasDragged {
			a.setFullscreenChromePeek(cs, true)
		}
	})
}

func (a *app) render12TFullscreenFloatingCapsule(c *ui.Context, p palette, cs *controllerSession, stageStatus sessionStageStatus) {
	if a.fullscreenHandleEdge == uibridge.FullscreenHandleEdgeLeft || a.fullscreenHandleEdge == uibridge.FullscreenHandleEdgeRight {
		a.render12TFullscreenSideCapsule(c, p, cs, stageStatus, a.fullscreenHandleEdge)
		return
	}
	tabs := a.buildSessionTabsState()
	shadowCol := ui.RGBA(24, 16, 36, 0.20)
	if p.Dark {
		shadowCol = ui.RGBA(0, 0, 0, 0.52)
	}
	ui.Column(c).Absolute().Top(6).Left(0).Right(0).AlignItems(ui.Center).PassThrough().Children(func() {
		ui.Row(c).
			Key("12t-fs-floating-capsule").
			Height(34).
			Padding(0, 8).
			Gap(5).
			AlignItems(ui.Center).
			Radius(10).
			Background(p.TopBarBG).
			Border(1, p.BorderStrong).
			Shadow(0, 8, 22, 0, shadowCol).
			OnClick(func() {}).
			Children(func() {
				if len(tabs.Items) > 1 {
					ui.ScrollHorizontal(c).Shrink(1).MinWidth(0).MaxWidth(320).Height(26).Scrollbars(false).Children(func() {
						ui.Row(c).Gap(4).AlignItems(ui.Center).Height(26).Children(func() {
							for _, tab := range tabs.Items {
								a.render12TSessionTabPill(c, p, tab)
							}
						})
					})
					ui.Box(c).Width(1).Height(16).Background(p.Border).Shrink(0)
				} else if cs != nil {
					title := strings.TrimSpace(cs.targetName)
					if title == "" {
						title = tr("Remote session")
					}
					dotColor := p.Success
					if !cs.mediaConnected.Load() {
						dotColor = p.Accent
					}
					ui.Row(c).Gap(5).Padding(0, 4, 0, 2).AlignItems(ui.Center).Shrink(0).Children(func() {
						ui.Box(c).Width(6).Height(6).Radius(3).Background(dotColor).Shrink(0)
						ui.Text(c, title).FontSize(12).FontWeight(600).TextColor(p.Text).SingleLine().TruncateMiddle().MaxWidth(112)
					})
				}
				a.render12TSessionControls(c, p, cs, stageStatus, true)
			})
	})
}

func sessionSideMenuButton(
	c *ui.Context,
	p palette,
	icon *ui.SVG,
	visibleLabel string,
	accessibleLabel string,
	trailing *ui.SVG,
	active bool,
	danger bool,
	disabled bool,
	onClick func(),
) ui.Element {
	translated := tr(visibleLabel)
	a11yLabel := translated
	if strings.TrimSpace(accessibleLabel) != "" {
		a11yLabel = tr(accessibleLabel)
	}
	btn := ui.ButtonBase(c).
		Label(a11yLabel).
		WidthPercent(100).
		Height(28).
		Padding(0, 9).
		Radius(7).
		Gap(7).
		AlignItems(ui.Center).
		Shrink(0).
		Disabled(disabled)
	bg := p.FlatButtonBG
	border := p.Border
	fg := p.Text
	if active {
		bg = p.Accent
		border = p.AccentBorder
		fg = p.AccentText
	}
	if danger {
		bg = p.DangerSoft
		border = p.DangerBorder
		fg = p.Danger
	}
	if !disabled {
		if btn.Pressed() {
			bg = p.SurfacePressed
		} else if btn.Hovered() && !active && !danger {
			bg = p.FlatButtonHoverBG
		}
	}
	btn.Background(bg).Border(1, border).Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(13, 13).TextColor(fg).Shrink(0)
		}
		rm := reduceMotion12T(c)
		if translated != "" {
			// Split the telemetry label so only the latency segment carries the
			// health tone; resolution/FPS/transport keep the neutral foreground.
			main, rtt, hasRTT := splitCompactRTT(translated)
			if main != "" {
				applyCompactMetaRoll(ui.Text(c, main).FontSize(12).FontWeight(500).TextColor(fg).SingleLine().TruncateMiddle().Grow(1), translated, rm)
			}
			if hasRTT {
				if main != "" {
					ui.Text(c, "·").FontSize(12).FontWeight(500).TextColor(fg).SingleLine()
				}
				applyCompactMetaRoll(ui.Text(c, localizedRTTLabel(rtt)).FontSize(12).FontWeight(600).TextColor(rttToneColor(p, parseCompactRTTMillis(rtt))).SingleLine(), translated, rm)
			}
		}
		if trailing != nil {
			ui.Icon(c, trailing).Size(11, 11).TextColor(fg).Shrink(0)
		}
	})
	if btn.Clicked() && !disabled && onClick != nil {
		onClick()
	}
	return btn
}

func (a *app) render12TFullscreenSideCapsule(c *ui.Context, p palette, cs *controllerSession, stageStatus sessionStageStatus, edge uint8) {
	_, winH := c.Size()
	const estHeight float32 = 348
	topY := uibridge.FullscreenSideCapsuleTop(a.fullscreenHandlePosValue(), winH, estHeight)
	shadowCol := ui.RGBA(24, 16, 36, 0.20)
	if p.Dark {
		shadowCol = ui.RGBA(0, 0, 0, 0.52)
	}
	tabs := a.buildSessionTabsState()
	sideArrow := icons.SVG(icons.ChevronRight)
	collapseIcon := icons.ChevronLeft
	if edge == uibridge.FullscreenHandleEdgeRight {
		sideArrow = icons.SVG(icons.ChevronLeft)
		collapseIcon = icons.ChevronRight
	}

	dock := ui.Column(c).
		Key("12t-fs-side-capsule").
		Absolute().
		Top(topY).
		Width(fullscreenChromeSidePanelWidthPx).
		Padding(10, 10).
		Gap(6).
		Radius(12).
		Background(p.TopBarBG).
		Border(1, p.BorderStrong).
		Shadow(0, 10, 26, 0, shadowCol).
		OnClick(func() {})
	if edge == uibridge.FullscreenHandleEdgeLeft {
		dock.Left(6)
	} else {
		dock.Right(6)
	}
	dock.Children(func() {
		scPrefs, filesTip, diagTip, disconnectTip := a.cachedToolbarShortcuts(cs)

		// Header: status dot + device name + collapse button
		ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
			dotColor := p.Success
			title := tr("Remote session")
			if cs != nil {
				if !cs.mediaConnected.Load() {
					dotColor = p.Accent
				}
				if t := strings.TrimSpace(cs.targetName); t != "" {
					title = t
				}
			}
			ui.Box(c).Width(7).Height(7).Radius(3.5).Background(dotColor).Shrink(0)
			ui.Text(c, title).FontSize(12).FontWeight(650).TextColor(p.Text).SingleLine().TruncateMiddle().Grow(1)
			sessionCompactPillButton(
				c, p, icons.SVG(collapseIcon), "", "Collapse", false, false, false, false,
				func() {
					if cs != nil {
						cs.closeAllSessionPopovers()
					}
					a.setFullscreenChromePeek(cs, false)
				},
			).Tooltip(tr("Collapse"))
		})

		if len(tabs.Items) > 1 {
			ui.Column(c).WidthPercent(100).Gap(4).Children(func() {
				for _, tab := range tabs.Items {
					tabID := tab.ID
					sessionSideMenuButton(c, p, icons.SVG(icons.Monitor), tab.Title, tab.Title, nil, tab.Active, false, false, func() {
						a.selectSessionTab(tabID)
					})
				}
			})
		}

		if cs != nil && !cs.isNonDesktopMode() {
			access := cs.permissionSnapshot()
			filesReady := cs.filesChannelReady()
			sysOn := cs.audioSystemOn.Load()
			micOn := cs.audioMicOn.Load()

			diagLabel := "Diagnostics"
			if !stageStatus.Visible {
				if meta := compactSessionMeta(cs); meta != "" {
					diagLabel = meta
				}
			}
			sessionSideMenuButton(
				c, p, activitySVG, diagLabel, "Diagnostics / PIN", nil, cs.diagnosticsOpen.Load(), false, false,
				func() {
					cs.closeAllSessionPopovers()
					cs.diagnosticsOpen.Store(!cs.diagnosticsOpen.Load())
				},
			).Tooltip(diagTip)

			ui.Box(c).WidthPercent(100).Height(1).Background(p.Border).Shrink(0)

			displayBtn := sessionSideMenuButton(
				c, p, monitorSVG, "Display", "Display settings", sideArrow, cs.displayPopoverOpen, false, false,
				func() {
					next := !cs.displayPopoverOpen
					cs.closeAllSessionPopovers()
					cs.displayPopoverOpen = next
				},
			).Tooltip(tr("Display settings"))
			ui.PopoverBase(c, displayBtn, &cs.displayPopoverOpen, func(panel ui.Element) {
				styleSessionPopoverPanelForEdge(c, p, panel, displayBtn, edge, "display")
				cs.renderDisplayPopoverContent(c, p)
			})

			actionsBtn := sessionSideMenuButton(
				c, p, slidersSVG, "Controls", "Control actions", sideArrow, cs.actionsPopoverOpen, false, false,
				func() {
					next := !cs.actionsPopoverOpen
					cs.closeAllSessionPopovers()
					cs.actionsPopoverOpen = next
				},
			).Tooltip(tr("Control actions"))
			ui.PopoverBase(c, actionsBtn, &cs.actionsPopoverOpen, func(panel ui.Element) {
				styleSessionPopoverPanelForEdge(c, p, panel, actionsBtn, edge, "actions")
				cs.renderActionsPopoverContent(c, p, access, scPrefs)
			})

			audioIcon := volumeSVG
			if !sysOn && !micOn {
				audioIcon = icons.SVG(icons.VolumeOff)
			}
			soundBtn := sessionSideMenuButton(
				c, p, audioIcon, "Sound", "Audio settings", sideArrow, cs.audioPopoverOpen, false, false,
				func() {
					next := !cs.audioPopoverOpen
					cs.closeAllSessionPopovers()
					cs.audioPopoverOpen = next
				},
			).Tooltip(tr("Audio settings"))
			ui.PopoverBase(c, soundBtn, &cs.audioPopoverOpen, func(panel ui.Element) {
				styleSessionPopoverPanelForEdge(c, p, panel, soundBtn, edge, "audio")
				cs.renderAudioPopoverContent(c, p, access, scPrefs, sysOn, micOn)
			})

			filesLabel := "Files"
			if cs.fileMgr != nil {
				if active := cs.fileMgr.activeTaskCount(); active > 0 {
					filesLabel = fmt.Sprintf("%s (%d)", tr("Files"), active)
				}
			}
			sessionSideMenuButton(
				c, p, fileUploadSVG, filesLabel, "File Transfer", nil, cs.isFileManagerOpen(), false, !filesReady || !access.Files,
				func() {
					cs.closeAllSessionPopovers()
					cs.toggleFileManager()
				},
			).Tooltip(filesTip)

			ui.Box(c).WidthPercent(100).Height(1).Background(p.Border).Shrink(0)

			sessionSideMenuButton(
				c, p, icons.SVG(icons.ChevronDown), "Pin top bar", "Pin top bar", nil, false, false, false,
				func() {
					a.setFullscreenChromeHidden(cs, false)
				},
			).Tooltip(tr("Pin top bar"))

			sessionSideMenuButton(
				c, p, icons.SVG(icons.Maximize), "Exit fullscreen", "Exit fullscreen", nil, false, false, false,
				func() {
					cs.executeSessionShortcut(shortcutToggleFullscreen)
				},
			).Tooltip(fullscreenToggleTooltip(scPrefs, true))
		}

		sessionSideMenuButton(
			c, p, icons.SVG(icons.Power), "Disconnect", "Disconnect", nil, false, true, false,
			func() {
				if cs != nil {
					cs.closeAllSessionPopovers()
				}
				a.closeSession()
			},
		).Tooltip(disconnectTip)
	})
}

func fullscreenToggleTooltip(prefs ShortcutPrefs, isFullscreen bool) string {
	label := "Fullscreen"
	if isFullscreen {
		label = "Exit fullscreen"
	}
	return formatSessionToolTipWithShortcut(label, "", prefs, shortcutToggleFullscreen, runtime.GOOS)
}
