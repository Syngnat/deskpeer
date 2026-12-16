package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

func (a *app) buildSessionTabsState() uibridge.SessionTabsState {
	list := a.activeSessionList()
	validSessions := make([]*controllerSession, 0, len(list))
	for _, s := range list {
		if s != nil {
			validSessions = append(validSessions, s)
		}
	}
	items := make([]uibridge.SessionTabItem, 0, len(validSessions))
	activeID := ""
	activeSessionID := ""
	sessionCount := len(validSessions)
	includeHost := sessionCount > 1
	for _, s := range validSessions {
		sessionActive := s == a.session
		sessionTabs := sessionTabItems(s, sessionActive, includeHost)
		if len(sessionTabs) == 0 {
			continue
		}
		items = append(items, sessionTabs...)
		if sessionActive {
			activeSessionID = s.id
			activeID = sessionTabs[0].ID
			for _, tab := range sessionTabs {
				if tab.Active {
					activeID = tab.ID
					break
				}
			}
		}
	}
	if activeID == "" && len(items) > 0 {
		activeID = items[0].ID
	}
	return uibridge.SessionTabsState{
		Items:              items,
		ActiveID:           activeID,
		ActiveSessionID:    activeSessionID,
		SessionCount:       sessionCount,
		CloseAllPromptOpen: a.sessionClosePromptOpen,
	}
}

func buildSessionTabItem(cs *controllerSession, active bool) uibridge.SessionTabItem {
	title := sessionTabHostTitle(cs)
	kind := cs.sessionKind()
	status := uibridge.SessionTabConnecting
	statusLabel := tr("Connecting")
	switch {
	case cs.ended.Load():
		status = uibridge.SessionTabEnded
		statusLabel = tr("Disconnected")
	case cs.bgVideoPaused.Load():
		status = uibridge.SessionTabPaused
		statusLabel = tr("Paused in background")
	case cs.mediaConnected.Load():
		status = uibridge.SessionTabConnected
		statusLabel = tr("Connected")
	}
	hasAudio := false
	audible := false
	bgMuted := false
	if kind == protocol.SessionKindDesktop && !cs.ended.Load() {
		perms := cs.permissionSnapshot()
		if (perms.AudioSystem && cs.audioSystemOn.Load()) || (perms.AudioMic && cs.audioMicOn.Load()) {
			hasAudio = true
			audible = cs.effectiveAudioAudible()
			bgMuted = !active && cs.tabAudioOverride.Load() == tabAudioModeAuto
		}
	}
	activeTransfers := 0
	if cs.fileMgr != nil {
		activeTransfers = cs.fileMgr.activeTaskCount()
	}
	if activeTransfers == 0 && cs.fileTransferSnapshot().active {
		activeTransfers = 1
	}
	return uibridge.SessionTabItem{
		ID:                  cs.id,
		SessionID:           cs.id,
		MonitorID:           -1,
		Title:               title,
		Kind:                kind,
		Active:              active,
		Status:              status,
		StatusLabel:         statusLabel,
		HasAudio:            hasAudio,
		AudioAudible:        audible,
		BackgroundMuted:     bgMuted,
		ActiveTransferCount: activeTransfers,
	}
}

func buildSessionEndOverlayState(cs *controllerSession) uibridge.SessionEndOverlayState {
	if cs == nil || !cs.ended.Load() {
		return uibridge.SessionEndOverlayState{}
	}
	title := strings.TrimSpace(cs.endTitle)
	if title == "" {
		title = tr("Session ended")
	}
	reason := strings.TrimSpace(cs.endReason)
	if reason == "" {
		reason = strings.TrimSpace(cs.status)
	}
	return uibridge.SessionEndOverlayState{
		Visible:      true,
		Title:        title,
		Reason:       reason,
		CanRetryTURN: cs.endCanRetryTURN,
	}
}

func (a *app) render12TSessionTabBar(c *ui.Context, p palette, right func()) {
	bar := c.TitleBar()
	h := max(bar.Height, float32(36))
	padLeft := max(bar.Left+10, float32(10))
	padRight := max(bar.Right+10, float32(10))
	tabs := a.buildSessionTabsState()

	ui.Column(c).WidthPercent(100).Shrink(0).Background(p.TopBarBG).Children(func() {
		ui.Row(c).
			WidthPercent(100).
			Height(h).
			Shrink(0).
			Padding(0, padRight, 0, padLeft).
			Gap(6).
			AlignItems(ui.Center).
			Children(func() {
				ui.ScrollHorizontal(c).Shrink(1).MinWidth(0).Height(28).Scrollbars(false).Children(func() {
					ui.Row(c).Gap(5).AlignItems(ui.Center).Height(28).Children(func() {
						for _, tab := range tabs.Items {
							a.render12TSessionTabPill(c, p, tab)
						}
					})
				})
				addBtn := ui.ButtonBase(c).
					Label(tr("New tab")).
					Width(26).Height(26).
					Radius(7).
					Background(p.FlatButtonBG).
					Border(1, p.Border).
					Center().Shrink(0)
				a.sessionChromeTooltip(c, p, a.session, addBtn, tr("Open another remote session"))
				if addBtn.Hovered() {
					addBtn.Background(p.FlatButtonHoverBG)
				}
				apply12TCompactButtonMotion(c, addBtn, false)
				addBtn.Children(func() {
					ui.Icon(c, plusSVG).Size(13, 13).TextColor(p.Text)
				})
				if addBtn.Clicked() {
					a.focusWorkbenchForNewTab()
				}
				ui.Box(c).Grow(1).MinWidth(16).HeightPercent(100).DragWindow()
				if right != nil {
					ui.Row(c).Gap(5).AlignItems(ui.Center).Shrink(0).Children(right)
				}
			})
		ui.Box(c).WidthPercent(100).Height(1).Background(p.Border)
	})
}

func (a *app) render12TSessionTabPill(c *ui.Context, p palette, tab uibridge.SessionTabItem) {
	tabID := tab.ID
	bg := p.SurfaceSubtle
	border := p.Border
	fg := p.TextMuted
	if tab.Active {
		bg = p.AccentSoft
		border = p.AccentSoftBorder
		if c.Preferences().HighContrast {
			border = p.ControlBorder
		}
		fg = p.AccentOnSurface
	}
	dotColor := p.Accent
	switch tab.Status {
	case uibridge.SessionTabConnected:
		dotColor = p.Success
	case uibridge.SessionTabPaused:
		dotColor = p.Warning
	case uibridge.SessionTabEnded:
		dotColor = p.Danger
	}
	kindIcon := icons.SVG(icons.Monitor)
	switch tab.Kind {
	case protocol.SessionKindShell:
		kindIcon = icons.SVG(icons.Terminal)
	case protocol.SessionKindAgent:
		kindIcon = icons.SVG(icons.Cpu)
	case protocol.SessionKindFiles:
		kindIcon = icons.SVG(icons.Folder)
	}

	pill := ui.Row(c).
		Key("12t-session-tab-"+tabID).
		Height(26).
		MinWidth(104).
		MaxWidth(196).
		Padding(0, 5, 0, 8).
		Gap(5).
		AlignItems(ui.Center).
		Radius(7).
		Background(bg).
		Border(1, border).
		Shrink(0)
	apply12TMatchedItemZ(pill, tab.Active)
	apply12TSurfaceMotion(c, pill)
	pill.Children(func() {
		if tab.Active {
			render12TMatchedThumb(c, "12t-session-tab-active", 7, p.AccentSoft, p.AccentSoftBorder, false)
		}
		ui.Row(c).Fill().Gap(6).AlignItems(ui.Center).ZIndex(1).Children(func() {
			selectBtn := ui.ButtonBase(c).
				Label(tab.Title).
				Grow(1).
				MinWidth(0).
				HeightPercent(100).
				AlignItems(ui.Center).
				Gap(5)
			selectBtn.Children(func() {
				ui.Box(c).Width(6).Height(6).Radius(3).Background(dotColor).Shrink(0)
				ui.Icon(c, kindIcon).Size(12, 12).TextColor(fg).Shrink(0)
				ui.Text(c, tab.Title).FontSize(11.5).FontWeight(500).TextColor(fg).SingleLine().TruncateMiddle().Grow(1)
				if tab.Status == uibridge.SessionTabPaused {
					ui.Text(c, tr("Paused")).FontSize(10).FontWeight(500).TextColor(p.Warning).SingleLine().Shrink(0)
				}
				if tab.ActiveTransferCount > 0 {
					ui.Text(c, fmt.Sprintf("↑%d", tab.ActiveTransferCount)).FontSize(10).FontWeight(500).TextColor(p.Accent).SingleLine().Shrink(0)
				}
			})
			if selectBtn.Clicked() {
				a.selectSessionTab(tabID)
			}

			if tab.HasAudio {
				audioIcon := icons.SVG(icons.Volume)
				audioColor := p.Success
				tip := tr("Mute tab")
				if !tab.AudioAudible {
					audioIcon = icons.SVG(icons.VolumeOff)
					audioColor = p.TextMuted
					if tab.BackgroundMuted {
						tip = tr("Muted in background — click to keep sound playing")
					} else {
						tip = tr("Unmute tab")
					}
				}
				audioLabel := tip
				if tab.IsMonitor {
					audioLabel = fmt.Sprintf("%s %s", tip, tab.Title)
				}
				audioBtn := ui.ButtonBase(c).
					Label(audioLabel).
					Width(20).Height(20).
					Radius(5).
					Center().Shrink(0)
				a.sessionChromeTooltip(c, p, a.session, audioBtn, tip)
				if audioBtn.Hovered() {
					audioBtn.Background(p.FlatButtonHoverBG)
				}
				apply12TCompactButtonMotion(c, audioBtn, false)
				audioBtn.Children(func() {
					ui.Icon(c, audioIcon).Size(11, 11).TextColor(audioColor)
				})
				if audioBtn.Clicked() {
					a.toggleSessionTabAudio(tabID)
				}
			}

			closeTip := tr("Close tab")
			if tab.IsMonitor {
				closeTip = tr("Close session")
			}
			closeBtn := ui.ButtonBase(c).
				Label(fmt.Sprintf("%s %s", closeTip, tab.Title)).
				Width(20).Height(20).
				Radius(5).
				Center().Shrink(0)
			a.sessionChromeTooltip(c, p, a.session, closeBtn, closeTip)
			if closeBtn.Hovered() {
				closeBtn.Background(p.DangerSoft)
			}
			apply12TCompactButtonMotion(c, closeBtn, false)
			closeBtn.Children(func() {
				fgClose := p.TextMuted
				if closeBtn.Hovered() {
					fgClose = p.Danger
				}
				ui.Icon(c, closeSVG).Size(11, 11).TextColor(fgClose)
			})
			if closeBtn.Clicked() {
				a.closeSessionTab(tabID)
			}
		})
	})
}

func (a *app) render12TTabEndOverlay(c *ui.Context, p palette, cs *controllerSession) {
	ov := buildSessionEndOverlayState(cs)
	if !ov.Visible {
		return
	}
	backdrop := ui.Column(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Center().Background(p.OverlayBG)
	backdrop.Children(func() {
		card := ui.Column(c).Width(420).MaxWidthPercent(90).Padding(22).Gap(12).Radius(14).
			Background(p.CardBG).Border(1, p.BorderStrong)
		apply12TDialogMotion(c, "tab-end:"+cs.id, backdrop, card)
		card.Children(func() {
			ui.Row(c).WidthPercent(100).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, alertSVG).Size(18, 18).TextColor(p.Danger)
				ui.Text(c, ov.Title).FontSize(14).FontWeight(650).TextColor(p.Text).Grow(1).SingleLine()
			})
			ui.Text(c, ov.Reason).FontSize(12).TextColor(p.TextMuted).LineHeight(1.45)
			ui.Row(c).WidthPercent(100).Gap(8).Justify(ui.End).Children(func() {
				sessionCompactPillButton(c, p, nil, "Close tab", "Close tab", false, false, false, false, func() {
					a.closeSessionTab(cs.id)
				}).Height(30)
				if ov.CanRetryTURN {
					sessionCompactPillButton(c, p, nil, "Retry via TURN", "Retry via TURN", false, false, false, false, func() {
						a.reconnectSessionTab(cs, true)
					}).Height(30)
				}
				sessionCompactPillButton(c, p, refreshSVG, "Reconnect", "Reconnect", false, true, false, false, func() {
					a.reconnectSessionTab(cs, cs.forceRelay)
				}).Height(30)
			})
		})
	})
}

func (a *app) render12TCloseAllTabsModal(c *ui.Context, p palette) {
	if !a.sessionClosePromptOpen {
		return
	}
	count := len(a.activeSessionList())
	backdrop := ui.Column(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Center().Background(p.OverlayBG)
	backdrop.Children(func() {
		card := ui.Column(c).Width(390).MaxWidthPercent(90).Padding(20).Gap(14).Radius(14).
			Background(p.CardBG).Border(1, p.BorderStrong)
		apply12TDialogMotion(c, "close-all-tabs", backdrop, card)
		card.Children(func() {
			ui.Row(c).WidthPercent(100).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, alertSVG).Size(18, 18).TextColor(p.Warning)
				ui.Text(c, tr("Close all active sessions?")).FontSize(14).FontWeight(650).TextColor(p.Text).Grow(1)
			})
			ui.Text(c, fmt.Sprintf(tr("You currently have %d open remote sessions. Closing this window will disconnect all of them."), count)).
				FontSize(12).TextColor(p.TextMuted).LineHeight(1.45)
			ui.Row(c).WidthPercent(100).Gap(8).Justify(ui.End).Children(func() {
				sessionCompactPillButton(c, p, nil, "Cancel", "Cancel", false, false, false, false, a.cancelCloseAllSessionTabs).Height(30)
				sessionCompactPillButton(c, p, nil, "Close all", "Close all", false, false, true, false, a.confirmCloseAllSessionTabs).Height(30)
			})
		})
	})
}

func (a *app) render12TActiveSessionsPill(c *ui.Context, p palette) {
	n := a.totalSessionCount()
	if n <= 0 {
		return
	}
	label := fmt.Sprintf("%s (%d)", tr("Sessions"), n)
	sessionCompactPillButton(c, p, monitorSVG, label, label, false, true, false, false, a.focusSessionWindow).Height(26)
}
