package main

import (
	"fmt"
	"math"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/privacycurtain"
	"syngnat.top/deskpeer/internal/ui/desktop/kit/theme"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

const (
	hostSessionDockWidth          = 52
	hostSessionDockHeight         = 104
	hostSessionPanelWidth         = 396
	hostSessionPanelCompactHeight = 172
	hostSessionPanelShieldHeight  = 464
	hostSessionEdgeMargin         = 8
	hostSessionPanelMargin        = 12
	hostSessionDefaultYFraction   = 0.42
)

// hostOverlayAnchor tracks which horizontal screen edge the host side dock
// clings to and its relative vertical position within the screen work area.
type hostOverlayAnchor struct {
	OnRight   bool
	YFraction float64
}

func defaultHostOverlayAnchor() hostOverlayAnchor {
	return hostOverlayAnchor{
		OnRight:   true,
		YFraction: hostSessionDefaultYFraction,
	}
}

func hostOverlayWindowCornerRadiusForOS(goos string) int {
	switch goos {
	case "darwin":
		return 14
	case "windows":
		// Match Windows 11 DWM DWMWCP_ROUND (8 DIPs) so inner borders align
		// flush with the native frame instead of exposing pale corner wedges.
		return 8
	default:
		return 0
	}
}

func hostOverlayWindowCornerRadius() int {
	return hostOverlayWindowCornerRadiusForOS(runtime.GOOS)
}

func hostOverlayContentRadius(win *mygo.Window) float32 {
	if win != nil {
		return float32(win.CornerRadius())
	}
	return float32(hostOverlayWindowCornerRadius())
}

func hostOverlaySize(expanded, shieldExpanded bool) (w, h int) {
	if !expanded {
		return hostSessionDockWidth, hostSessionDockHeight
	}
	if shieldExpanded {
		return hostSessionPanelWidth, hostSessionPanelShieldHeight
	}
	return hostSessionPanelWidth, hostSessionPanelCompactHeight
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// hostOverlayBounds computes the viewport-aware native overlay window bounds
// anchored to the active screen edge without clipping outside workArea.
func hostOverlayBounds(workArea mygo.Rectangle, anchor hostOverlayAnchor, expanded, shieldExpanded bool) mygo.Rectangle {
	w, h := hostOverlaySize(expanded, shieldExpanded)
	if workArea.Width <= 0 || workArea.Height <= 0 {
		return mygo.Rectangle{Width: w, Height: h}
	}

	yFrac := clamp01(anchor.YFraction)
	margin := hostSessionEdgeMargin
	if expanded {
		margin = hostSessionPanelMargin
	}

	dockAvailH := max(0, workArea.Height-2*hostSessionEdgeMargin-hostSessionDockHeight)
	dockCenterY := workArea.Y + hostSessionEdgeMargin + int(math.Round(yFrac*float64(dockAvailH))) + hostSessionDockHeight/2

	x := workArea.X + margin
	if anchor.OnRight {
		x = workArea.X + workArea.Width - w - margin
	}
	x = clampInt(x, workArea.X, workArea.X+max(0, workArea.Width-w))

	y := dockCenterY - h/2
	if workArea.Height >= h+2*margin {
		y = clampInt(y, workArea.Y+margin, workArea.Y+workArea.Height-h-margin)
	} else {
		y = clampInt(y, workArea.Y, workArea.Y+max(0, workArea.Height-h))
	}

	return mygo.Rectangle{X: x, Y: y, Width: w, Height: h}
}

// hostOverlayAnchorFromBounds derives the side edge and vertical fraction from
// a user-dragged overlay window rectangle.
func hostOverlayAnchorFromBounds(workArea, bounds mygo.Rectangle) hostOverlayAnchor {
	if workArea.Width <= 0 || workArea.Height <= 0 {
		return defaultHostOverlayAnchor()
	}
	onRight := bounds.X+bounds.Width/2 >= workArea.X+workArea.Width/2
	dockAvailH := workArea.Height - 2*hostSessionEdgeMargin - hostSessionDockHeight
	yFrac := hostSessionDefaultYFraction
	if dockAvailH > 0 {
		centerY := bounds.Y + bounds.Height/2
		minCenterY := workArea.Y + hostSessionEdgeMargin + hostSessionDockHeight/2
		yFrac = clamp01(float64(centerY-minCenterY) / float64(dockAvailH))
	}
	return hostOverlayAnchor{OnRight: onRight, YFraction: yFrac}
}

func (a *app) currentHostOverlayAnchor() hostOverlayAnchor {
	if a.hostDockAnchorSet {
		return a.hostDockAnchor
	}
	return defaultHostOverlayAnchor()
}

func (a *app) hostOverlayWorkArea() mygo.Rectangle {
	if a.hostSessionWin != nil {
		if d := mygo.Screen.DisplayMatching(a.hostSessionWin.Bounds()); d.WorkArea.Width > 0 && d.WorkArea.Height > 0 {
			return d.WorkArea
		}
	}
	return mygo.Screen.PrimaryDisplay().WorkArea
}

func (a *app) applyHostOverlayBounds() {
	if a.hostSessionWin == nil {
		return
	}
	r := hostOverlayBounds(a.hostOverlayWorkArea(), a.currentHostOverlayAnchor(), a.hostOverlayExpanded, a.hostShieldExpanded)
	a.hostOverlayResizing = true
	if r.Width > 0 && r.Height > 0 {
		a.hostSessionWin.SetBounds(r)
	}
	a.hostSessionWin.Update(func() {})
	a.hostOverlayResizing = false
}

func (a *app) expandHostSessionOverlay() {
	a.hostOverlayExpanded = true
	a.applyHostOverlayBounds()
	if a.hostSessionWin != nil {
		a.hostSessionWin.Focus()
	}
}

func (a *app) collapseHostSessionOverlay() {
	a.hostOverlayExpanded = false
	a.hostShieldExpanded = false
	a.applyHostOverlayBounds()
}

func (a *app) toggleHostShieldExpanded() {
	if a.hostSession.IsAgentCLI() || a.hostSession.IsShell() || a.hostSession.IsFiles() || a.hostSession.IsPortForward() {
		a.hostShieldExpanded = false
		return
	}
	a.hostShieldExpanded = !a.hostShieldExpanded
	a.applyHostOverlayBounds()
}

func (a *app) handleHostOverlayMoved() {
	if a.hostOverlayResizing || a.hostSessionWin == nil {
		return
	}
	bounds := a.hostSessionWin.Bounds()
	workArea := mygo.Screen.DisplayMatching(bounds).WorkArea
	if workArea.Width <= 0 || workArea.Height <= 0 {
		workArea = mygo.Screen.PrimaryDisplay().WorkArea
	}
	a.hostDockAnchor = hostOverlayAnchorFromBounds(workArea, bounds)
	a.hostDockAnchorSet = true
}

func (a *app) handleHostOverlayBlur() {
	if a.hostOverlayResizing || a.hostFilePickerOpen || !a.hostOverlayExpanded {
		return
	}
	a.collapseHostSessionOverlay()
}

func (a *app) ensureHostSessionOverlayWindow() {
	if a.hostSessionWin != nil {
		return
	}
	initial := hostOverlayBounds(mygo.Screen.PrimaryDisplay().WorkArea, a.currentHostOverlayAnchor(), a.hostOverlayExpanded, a.hostShieldExpanded)
	opts := mygo.WindowOptions{
		Title:             "DeskPeer remote session",
		Width:             initial.Width,
		Height:            initial.Height,
		X:                 initial.X,
		Y:                 initial.Y,
		MinWidth:          hostSessionDockWidth,
		MaxWidth:          hostSessionPanelWidth,
		MinHeight:         hostSessionDockHeight,
		MaxHeight:         hostSessionPanelShieldHeight,
		Hidden:            true,
		Frameless:         true,
		Panel:             true,
		AlwaysOnTop:       true,
		SkipTaskbar:       true,
		DisableResize:     true,
		DisableMinimize:   true,
		DisableMaximize:   true,
		DisableClose:      true,
		DisableFullScreen: true,
		CornerRadius:      hostOverlayWindowCornerRadius(),
		BackgroundColor:   a.hostOverlayWindowBackgroundColor(),
		Content:           ui.View(a.hostSessionOverlayView),
	}
	win := mygo.NewWindow(opts)
	win.OnMove(func() {
		a.handleHostOverlayMoved()
	})
	win.OnBlur(func() {
		a.handleHostOverlayBlur()
	})
	win.OnFileDrop(func(e *mygo.FileDropEvent) {
		if e == nil || len(e.Paths) == 0 {
			return
		}
		a.handleHostOverlayDroppedFiles(e.Paths)
	})
	a.hostSessionWin = win
}

func (a *app) hostOverlayWindowBackgroundColor() string {
	lightHex, darkHex := "#FFFFFF", "#1D1821"
	if a != nil && a.isN4Active() {
		lightHex, darkHex = "#FFFFFF", "#21252E"
	}
	if a == nil {
		return fmt.Sprintf("light-dark(%s, %s)", lightHex, darkHex)
	}
	switch a.appearance {
	case appearanceLight:
		return lightHex
	case appearanceDark:
		return darkHex
	default:
		return fmt.Sprintf("light-dark(%s, %s)", lightHex, darkHex)
	}
}

func (a *app) syncHostOverlayWindowTheme() {
	if a == nil || a.hostSessionWin == nil {
		return
	}
	_ = a.hostSessionWin.SetBackgroundColor(a.hostOverlayWindowBackgroundColor())
	a.hostSessionWin.Update(func() {})
}

func n4HostOverlayPalette(tok styles.Tokens) palette {
	borderStrong := tok.ChamferHoverCard.Gradient.Stops[0].Color
	if tok.Dark {
		borderStrong = tok.ChamferHeroCard.Gradient.Stops[0].Color
	}
	accentSoft := tok.SurfaceGrooveRecessed.From
	accentSoftBorder := tok.ChamferHoverCard.Gradient.Stops[0].Color
	surfaceHover := tok.SurfaceKeycapLight.To
	surfacePressed := tok.SurfaceGrooveRecessed.From
	if tok.Dark {
		accentSoft = tok.SurfaceActiveThumb.From
		surfaceHover = tok.SurfaceActiveThumb.From
		surfacePressed = tok.SurfaceActiveThumb.To
	}
	cardBG := tok.SurfaceHeroCard.From
	accent := tok.SurfacePrimaryObsidian.From
	accentBorder := tok.ChamferDarkMetallic.Gradient.Stops[1].Color
	controlBorder := tok.ColorTextMuted
	if tok.HighContrast {
		borderStrong = tok.ColorTextMuted
		controlBorder = tok.ColorTextPrimary
	}
	danger := tok.ColorDanger
	if !tok.Dark {
		danger = tok.ColorDanger.Mix(tok.ColorTextPrimary, 0.10)
	}
	return palette{
		Dark:               tok.Dark,
		OpaqueBG:           tok.ColorCanvasBG,
		WindowBG:           cardBG,
		CardBG:             cardBG,
		Surface:            tok.SurfaceRaisedCard.From,
		SurfaceSubtle:      tok.SurfaceListRowIdle.From,
		SurfaceHover:       surfaceHover,
		SurfacePressed:     surfacePressed,
		FlatTrackBG:        tok.SurfaceGrooveRecessed.From,
		FlatButtonBG:       tok.SurfaceKeycapLight.From,
		FlatButtonHoverBG:  surfaceHover,
		Border:             tok.ColorDivider,
		BorderStrong:       borderStrong,
		ControlBorder:      controlBorder,
		Text:               tok.ColorTextPrimary,
		TextMuted:          tok.ColorTextMuted,
		Accent:             accent,
		AccentTop:          tok.SurfacePrimaryObsidian.From,
		AccentBottom:       tok.SurfacePrimaryObsidian.To,
		AccentBorder:       accentBorder,
		AccentHover:        tok.SurfacePrimaryObsidian.To,
		AccentPressed:      tok.SurfacePrimaryObsidian.To,
		AccentText:         tok.ColorTextOnPrimary,
		AccentOnSurface:    tok.ColorTextPrimary,
		AccentSoft:         accentSoft,
		AccentSoftBorder:   accentSoftBorder,
		Success:            tok.ColorSuccess,
		SuccessSoft:        tok.ColorSuccessSoft,
		SuccessBorder:      tok.ColorSuccess.Alpha(0.32),
		Warning:            tok.ColorWarning,
		WarningSoft:        tok.ColorWarningSoft,
		WarningBorder:      tok.ColorWarning.Alpha(0.32),
		Danger:             danger,
		DangerSoft:         tok.ColorDangerSoft,
		DangerBorder:       danger.Alpha(0.36),
		NeutralBadgeBG:     tok.SurfaceGrooveRecessed.From,
		NeutralBadgeBorder: tok.ColorDivider,
	}
}

func (a *app) hostOverlayPalette(c *ui.Context) palette {
	dark := false
	if a != nil {
		dark = a.resolveDarkMode(c)
	} else if c != nil && c.Theme() != nil {
		dark = c.Theme().Dark
	}
	hc := c != nil && c.Preferences().HighContrast
	if a != nil && a.isN4Active() {
		return n4HostOverlayPalette(styles.Resolve(dark, hc))
	}
	if dark {
		return darkPalette(hc, false)
	}
	return lightPalette(hc, false)
}

func (a *app) hostOverlayStatusVisual(p palette, highContrast bool) (dot, dotHalo, iconColor, borderColor, badgeBG, badgeBorder ui.Color) {
	if a.hostSessionDisconnecting {
		border := p.DangerBorder
		if highContrast {
			border = p.Danger
		}
		return p.Danger, p.Danger.Alpha(0.24), p.Danger, border, p.DangerSoft, p.DangerBorder
	}
	if a.hostSession.Paused {
		border := p.WarningBorder
		if highContrast {
			border = p.Warning
		}
		return p.Warning, p.Warning.Alpha(0.24), p.Warning, border, p.WarningSoft, p.WarningBorder
	}
	border := p.BorderStrong
	if highContrast {
		border = p.ControlBorder
	}
	return p.Success, p.Success.Alpha(0.24), p.Success, border, p.SuccessSoft, p.SuccessBorder
}

// hostSessionOverlayView renders either the compact side-edge floating dock
// (default) or the on-demand expanded session/shield control panel.
func (a *app) hostSessionOverlayView(c *ui.Context) {
	a.registerHostInputPauseShortcut(c)
	if a.hostOverlayExpanded && c.Shortcut(0, ui.KeyEscape) {
		a.collapseHostSessionOverlay()
	}
	p := a.hostOverlayPalette(c)
	radius := hostOverlayContentRadius(a.hostSessionWin)
	ui.Themed(c, p.uiTheme(c.Preferences())).Fill().Background(p.CardBG).Children(func() {
		if a.hostOverlayExpanded {
			a.hostSessionExpandedView(c, p, radius)
			return
		}
		a.hostSessionDockView(c, p, radius)
	})
}

func (a *app) hostSessionDockView(c *ui.Context, p palette, radius float32) {
	hc := c.Preferences().HighContrast
	dot, dotHalo, iconColor, borderColor, badgeBG, badgeBorder := a.hostOverlayStatusVisual(p, hc)
	gripDotColor := p.TextMuted.Alpha(0.55)
	if hc {
		gripDotColor = p.TextMuted
	}

	ui.Column(c).
		Fill().
		Radius(radius).
		Background(p.CardBG).
		Border(1, borderColor).
		Padding(8, 6).
		Gap(4).
		AlignItems(ui.Center).
		Children(func() {
			ui.Row(c).
				Width(40).
				Height(12).
				Center().
				Gap(4).
				DragWindow().
				Children(func() {
					for range 3 {
						ui.Box(c).Width(4).Height(4).Radius(2).Background(gripDotColor)
					}
				})

			btn := ui.ButtonBase(c).
				Label(tr("Open remote session controls")).
				Width(40).
				Grow(1).
				Radius(10).
				Center()
			bg := ui.Transparent
			if btn.Pressed() {
				bg = p.SurfacePressed
			} else if btn.Hovered() {
				bg = p.SurfaceHover
			}
			btn.Background(bg).Children(func() {
				ui.Column(c).Fill().Center().Gap(8).Children(func() {
					ui.Column(c).
						Width(34).
						Height(34).
						Radius(10).
						Background(badgeBG).
						Border(1, badgeBorder).
						Center().
						Children(func() {
							ui.Icon(c, deskpeerLogoSVG).Size(20, 20).TextColor(iconColor)
						})
					ui.Box(c).Width(14).Height(14).Radius(7).Background(dotHalo).Center().Children(func() {
						ui.Box(c).Width(8).Height(8).Radius(4).Background(dot)
					})
				})
			})
			if btn.Clicked() {
				a.expandHostSessionOverlay()
			}
		})
}

func (a *app) hostSessionExpandedView(c *ui.Context, p palette, radius float32) {
	caller := a.hostSession.ControllerName
	if caller == "" {
		caller = approvalShortID(a.hostSession.ControllerID)
	}
	elapsed := hostSessionElapsed(a.hostSession)
	statusText := formatHostOverlayStatusLine(caller, elapsed, a.hostSession.RTTMs)

	hc := c.Preferences().HighContrast
	isAgent := a.hostSession.IsAgentCLI()
	isShell := a.hostSession.IsShell()
	isFiles := a.hostSession.IsFiles()
	isPF := a.hostSession.IsPortForward()
	nonDesktop := isAgent || isShell || isFiles || isPF
	isAIMCP := !nonDesktop && a.hostIsAIMCP()
	dot, _, iconColor, borderColor, badgeBG, badgeBorder := a.hostOverlayStatusVisual(p, hc)
	if isAIMCP && !a.hostSession.Paused && !a.hostSessionDisconnecting {
		dot, iconColor = p.Danger, p.Danger
		badgeBG, badgeBorder = p.DangerSoft, p.DangerBorder
		if hc {
			borderColor = p.Danger
		} else {
			borderColor = p.DangerBorder
		}
	}
	titleKey := "Remote session active"
	if isAgent {
		titleKey = "Remote AI Agent active"
	} else if isShell {
		titleKey = "Remote Shell active"
	} else if isFiles {
		titleKey = "Remote File Transfer active"
	} else if isPF {
		titleKey = "Port Forwarding active"
	} else if a.hostSession.Paused {
		titleKey = "Remote mouse & keyboard input paused"
	}

	anchor := a.currentHostOverlayAnchor()
	collapseChevron := chevronRightSVG
	if !anchor.OnRight {
		collapseChevron = chevronLeftSVG
	}

	ui.Column(c).Fill().Radius(radius).Background(p.CardBG).Border(1, borderColor).Children(func() {
		if isAIMCP {
			a.renderHostExpandedHeaderAI(c, p, dot, iconColor, badgeBG, badgeBorder, statusText, collapseChevron)
		} else {
			// Header row: draggable session status + collapse & hide controls.
			ui.Row(c).WidthPercent(100).Padding(12, 14).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Row(c).Grow(1).MinWidth(0).Gap(10).AlignItems(ui.Center).DragWindow().Children(func() {
					ui.Column(c).Width(36).Height(36).Radius(10).Background(badgeBG).Border(1, badgeBorder).Center().Shrink(0).Children(func() {
						ui.Icon(c, deskpeerLogoSVG).Size(20, 20).TextColor(iconColor)
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
						tText(c, titleKey).FontSize(14).FontWeight(700).TextColor(p.Text).SingleLine()
						ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Box(c).Width(8).Height(8).Radius(4).Background(dot).Shrink(0)
							ui.Text(c, statusText).FontSize(12).TextColor(p.TextMuted).SingleLine().TruncateMiddle().Grow(1).MinWidth(0)
						})
					})
				})

				hostOverlayIconButton(c, p, collapseChevron, "Collapse to side edge", a.collapseHostSessionOverlay)
				hostOverlayIconButton(c, p, eyeOffSVG, "Hide floating dock", func() {
					a.hideCurrentHostSessionOverlay()
					a.showToast(tr("Side dock hidden. Restore it anytime from the tray menu."), badgeNeutral)
				})
			})
		}

		ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)

		// Action toolbar rows
		toolbarPadV := float32(12)
		toolbarGap := float32(10)
		btnH := float32(36)
		if isAIMCP {
			toolbarPadV = 9
			toolbarGap = 8
			btnH = 34
		}
		ui.Column(c).WidthPercent(100).Padding(toolbarPadV, 14).Gap(toolbarGap).Children(func() {
			if nonDesktop {
				scopeDesc := "Whitelisted AI Agents in allowed workspaces · No screen/input/shell"
				if isShell {
					scopeDesc = "Interactive command-line shell · No screen/mouse/keyboard/files"
				} else if isFiles {
					scopeDesc = "Browse and transfer files · No screen/mouse/keyboard/shell"
				}
				tText(c, scopeDesc).FontSize(12).LineHeight(1.4).TextColor(p.TextMuted)
				ui.Row(c).WidthPercent(100).Gap(10).Children(func() {
					hostOverlayActionButton(c, p, a.hostSessionDisconnectLabel(), false, true, a.hostSessionDisconnecting, a.disconnectHostSession).
						Grow(1).Basis(0).MinWidth(0)
				})
				return
			}
			pauseLabel := "Pause Remote Input"
			if a.hostSession.Paused {
				pauseLabel = "Resume Remote Input"
			}
			ui.Row(c).WidthPercent(100).Gap(10).Children(func() {
				hostOverlayActionButton(c, p, pauseLabel, a.hostSession.Paused, false, a.hostSessionDisconnecting, func() {
					a.toggleHostInputPause(!a.hostSession.Paused)
				}).Height(btnH).Tooltip(a.hostPauseButtonTooltip()).Grow(1).Basis(0).MinWidth(0)
				hostOverlayActionButton(c, p, "Send file…", false, false, a.hostSessionDisconnecting, a.chooseHostFileToSend).
					Height(btnH).Grow(1).Basis(0).MinWidth(0)
			})

			shieldBtnLabel := "Expand Shield"
			if a.hostShieldExpanded {
				shieldBtnLabel = "Collapse Shield"
			}
			ui.Row(c).WidthPercent(100).Gap(10).Children(func() {
				hostOverlayActionButton(c, p, shieldBtnLabel, a.hostShieldExpanded, false, false, a.toggleHostShieldExpanded).
					Height(btnH).Grow(1).Basis(0).MinWidth(0)
				hostOverlayActionButton(c, p, a.hostSessionDisconnectLabel(), false, true, a.hostSessionDisconnecting, a.disconnectHostSession).
					Height(btnH).Grow(1).Basis(0).MinWidth(0)
			})
		})

		// On-demand Shield Panel (Privacy Curtain, Local Input Priority, Permissions, Audit Feed)
		if !nonDesktop && a.hostShieldExpanded {
			ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)
			ui.Column(c).Grow(1).WidthPercent(100).Padding(12, 14).Gap(8).Children(func() {
				if privacycurtain.Supported() {
					curtainOn := a.hostSession.PrivacyCurtain
					compactToggleRow(c, p, "Privacy Curtain", "Cover local displays in black while controlled (Ctrl+Alt+P to exit).", &curtainOn, func(v bool) {
						a.toggleHostPrivacyCurtain(v)
					})
				}
				prioOn := a.hostSession.LocalInputPriority
				compactToggleRow(c, p, "Local Input Priority", "Yield remote pointer whenever local mouse/keys move.", &prioOn, func(v bool) {
					a.toggleHostLocalPriority(v)
				})
				tText(c, "Allowed permissions").FontSize(12).FontWeight(700).TextColor(p.TextMuted)
				perms := a.hostSession.Permissions
				ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
					filterChip(c, p, "Mouse control", perms.Mouse, func() {
						perms.Mouse = !perms.Mouse
						a.updateHostLivePermissions(perms)
					})
					filterChip(c, p, "Keyboard input", perms.Keyboard, func() {
						perms.Keyboard = !perms.Keyboard
						a.updateHostLivePermissions(perms)
					})
				})
				ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
					filterChip(c, p, "Clipboard", perms.Clipboard, func() {
						perms.Clipboard = !perms.Clipboard
						a.updateHostLivePermissions(perms)
					})
					filterChip(c, p, "File transfer", perms.Files, func() {
						perms.Files = !perms.Files
						a.updateHostLivePermissions(perms)
					})
					filterChip(c, p, "System audio", perms.AudioSystem, func() {
						perms.AudioSystem = !perms.AudioSystem
						a.updateHostLivePermissions(perms)
					})
				})
				tText(c, "Audit Feed").FontSize(12).FontWeight(700).TextColor(p.TextMuted)
				if len(a.hostSession.AuditEvents) == 0 {
					tText(c, "Session monitored · E2EE active").FontSize(12).TextColor(p.TextMuted)
				} else {
					ev := a.hostSession.AuditEvents[0]
					ui.Text(c, time.Unix(ev.Timestamp, 0).Local().Format("15:04:05")+" · "+ev.Kind+" · "+ev.Summary).FontSize(12).TextColor(p.AccentOnSurface).SingleLine().TruncateMiddle()
				}
			})
		}
	})
}

func hostOverlayActionButton(c *ui.Context, p palette, label string, active, danger, disabled bool, onClick func()) ui.Element {
	if p.PresetID == PresetIDN4 {
		return legacyHostOverlayActionButton(c, p, label, active, danger, disabled, onClick)
	}
	fg := p.Text
	border := p.Border
	pressed := ui.Color{}
	if active {
		fg = p.AccentText
		border = p.AccentBorder
	}
	if danger {
		fg = p.Danger
		border = p.DangerBorder
		pressed = p.SurfacePressed
	}
	if c.Preferences().HighContrast {
		border = p.ControlBorder
		if active {
			border = p.AccentBorder
		} else if danger {
			border = p.Danger
		}
	}
	return theme.Button(c, p.themeStyle(p.PresetID), tr(label), theme.ButtonTool, theme.ButtonOpts{
		Height:            36,
		PadX:              12,
		Radius:            9,
		FontSize:          13,
		FontWeight:        600,
		Foreground:        fg,
		PressedBackground: pressed,
		BorderColor:       border,
		BorderWidth:       1,
		Active:            active,
		Danger:            danger,
		Disabled:          disabled,
		NoHoverSurface:    danger,
		NoPressPose:       true,
		NoDisabledOpacity: true,
	}, onClick)
}

func legacyHostOverlayActionButton(c *ui.Context, p palette, label string, active, danger, disabled bool, onClick func()) ui.Element {
	translated := tr(label)
	btn := ui.ButtonBase(c).
		Label(translated).
		Height(36).
		PaddingX(12).
		Radius(9).
		AlignItems(ui.Center).
		Justify(ui.Center).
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
			if active {
				bg = p.AccentPressed
			} else {
				bg = p.SurfacePressed
			}
		} else if btn.Hovered() {
			if active {
				bg = p.AccentHover
			} else if !danger {
				bg = p.FlatButtonHoverBG
			}
		}
	}
	if c.Preferences().HighContrast {
		border = p.ControlBorder
		if active {
			border = p.AccentBorder
		} else if danger {
			border = p.Danger
		}
	}
	btn.Background(bg).Border(1, border)
	btn.Children(func() {
		ui.Text(c, translated).FontSize(13).FontWeight(600).TextColor(fg).SingleLine()
	})
	if btn.Clicked() && !disabled && onClick != nil {
		onClick()
	}
	return btn
}

func hostOverlayIconButton(c *ui.Context, p palette, icon *ui.SVG, label string, onClick func()) {
	if p.PresetID == PresetIDN4 {
		legacyHostOverlayIconButton(c, p, icon, label, onClick)
		return
	}
	border := p.Border
	if c.Preferences().HighContrast {
		border = p.ControlBorder
	}
	theme.Button(c, p.themeStyle(p.PresetID), tr(label), theme.ButtonTool, theme.ButtonOpts{
		Height:            32,
		Width:             32,
		NoPadding:         true,
		Radius:            8,
		IconSVG:           icon,
		IconSize:          16,
		IconOnly:          true,
		Foreground:        p.TextMuted,
		HoverForeground:   p.Text,
		BorderColor:       border,
		BorderWidth:       1,
		NoHoverPose:       true,
		NoPressPose:       true,
		NoDisabledOpacity: true,
	}, onClick)
}

func legacyHostOverlayIconButton(c *ui.Context, p palette, icon *ui.SVG, label string, onClick func()) {
	translated := tr(label)
	btn := ui.ButtonBase(c).
		Label(translated).
		Tooltip(translated).
		Width(32).
		Height(32).
		Radius(8).
		Center().
		Shrink(0)
	fg := p.TextMuted
	border := p.Border
	if btn.Pressed() {
		btn.Background(p.SurfacePressed)
		fg = p.Text
	} else if btn.Hovered() {
		btn.Background(p.FlatButtonHoverBG)
		fg = p.Text
	} else {
		btn.Background(p.FlatButtonBG)
	}
	if c.Preferences().HighContrast {
		border = p.ControlBorder
	}
	btn.Border(1, border)
	btn.Children(func() {
		ui.Icon(c, icon).Size(16, 16).TextColor(fg)
	})
	if btn.Clicked() && onClick != nil {
		onClick()
	}
}
