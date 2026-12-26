package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

const (
	hostAIMCPDefaultTrailKey = "End-to-end encrypted AI automation · Press Ctrl+Alt+P to pause input"
	hostAIMCPPausedTrailKey  = "Remote AI mouse & keyboard paused · Press Ctrl+Alt+P to resume"
)

func (a *app) isHostNonDesktopSession() bool {
	if a == nil {
		return false
	}
	return a.hostSession.IsAgentCLI() || a.hostSession.IsShell() || a.hostSession.IsFiles() || a.hostSession.IsPortForward()
}

// registerHostInputPauseShortcut wires Ctrl+Alt+P on the focused host overlay
// or main window so the local user can freeze or resume remote mouse/keyboard
// injection immediately during an active desktop or AI MCP session.
func (a *app) registerHostInputPauseShortcut(c *ui.Context) {
	if a == nil || c == nil || !a.hostSessionActive || a.hostSessionDisconnecting {
		return
	}
	if a.hostSession.SessionID == "" || a.isHostNonDesktopSession() || a.recordingShortcutID != "" {
		return
	}
	c.OnWindowShortcut(ui.Ctrl|ui.Alt, ui.KeyP, func() {
		if c.ShortcutRepeated() {
			return
		}
		a.toggleHostInputPause(!a.hostSession.Paused)
	})
}

func (a *app) hostPauseButtonTooltip() string {
	if a != nil && a.hostSession.Paused {
		return tr("Resume remote mouse & keyboard input (Ctrl+Alt+P)")
	}
	return tr("Pause remote mouse & keyboard input (Ctrl+Alt+P)")
}

func (a *app) hostAIMCPBannerCopy() (title, trail string) {
	paused := a != nil && a.hostSession.Paused
	if paused {
		title = tr("AI MCP input paused")
	} else {
		title = tr("AI MCP controlling")
	}
	trail = strings.TrimSpace(a.hostLatestAIActivity())
	if trail == "" {
		if paused {
			trail = tr(hostAIMCPPausedTrailKey)
		} else {
			trail = tr(hostAIMCPDefaultTrailKey)
		}
	}
	return title, trail
}

func hostAIMCPPill12T(c *ui.Context, p palette, paused bool) {
	bg := p.DangerSoft
	border := p.DangerBorder
	fg := p.Danger
	if paused {
		bg = p.WarningSoft
		border = p.WarningBorder
		fg = p.Warning
	}
	if c.Preferences().HighContrast {
		if paused {
			border = p.Warning
		} else {
			border = p.Danger
		}
	}
	ui.Row(c).
		Height(20).
		Padding(0, 8).
		Radius(999).
		AlignItems(ui.Center).
		Background(bg).
		Border(1, border).
		Shrink(0).
		Children(func() {
			ui.Text(c, tr("AI MCP")).FontSize(12).FontWeight(700).TextColor(fg).SingleLine()
		})
}

func (a *app) renderHostExpandedHeaderAI(
	c *ui.Context,
	p palette,
	dot, iconColor, badgeBG, badgeBorder ui.Color,
	statusText string,
	collapseChevron *ui.SVG,
) {
	title, trail := a.hostAIMCPBannerCopy()
	trailColor := p.TextMuted
	if a.hostSession.Paused {
		trailColor = p.Warning
	}
	ui.Row(c).WidthPercent(100).Padding(9, 14).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Grow(1).MinWidth(0).Gap(10).AlignItems(ui.Center).DragWindow().Children(func() {
			ui.Column(c).Width(36).Height(36).Radius(10).Background(badgeBG).Border(1, badgeBorder).Center().Shrink(0).Children(func() {
				ui.Icon(c, deskpeerLogoSVG).Size(20, 20).TextColor(iconColor)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).WidthPercent(100).Height(20).Gap(6).AlignItems(ui.Center).Children(func() {
					hostAIMCPPill12T(c, p, a.hostSession.Paused)
					ui.Text(c, title).FontSize(13).FontWeight(700).TextColor(p.Text).SingleLine().TruncateMiddle().Grow(1).MinWidth(0)
				})
				ui.Row(c).WidthPercent(100).Height(15).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Width(8).Height(8).Radius(4).Background(dot).Shrink(0)
					ui.Text(c, statusText).FontSize(12).TextColor(p.TextMuted).SingleLine().TruncateMiddle().Grow(1).MinWidth(0)
				})
				ui.Row(c).WidthPercent(100).Height(15).AlignItems(ui.Center).Children(func() {
					ui.Text(c, trail).FontSize(12).TextColor(trailColor).SingleLine().TruncateMiddle().Grow(1).MinWidth(0)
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

func formatHostOverlayStatusLine(caller, elapsed string, rttMs float64) string {
	statusText := caller + " · " + elapsed
	if rttMs > 0 {
		statusText += fmt.Sprintf(" · %.0fms", rttMs)
	}
	return statusText
}
