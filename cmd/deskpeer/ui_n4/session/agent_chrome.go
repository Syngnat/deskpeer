package session

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func hasSelectableAgent(agents []uibridge.AgentOption) bool {
	for _, item := range agents {
		if item.Selectable() {
			return true
		}
	}
	return false
}

func formatAgentOptionLabel(item uibridge.AgentOption, tr func(string) string) string {
	if item.Selectable() {
		return item.Name
	}
	if item.Disabled {
		return item.Name + " · " + tr("Disabled")
	}
	return item.Name + " · " + tr("Unavailable")
}

func agentOptionTooltip(item uibridge.AgentOption, tr func(string) string) string {
	if reason := strings.TrimSpace(item.StatusReason); reason != "" {
		return reason
	}
	if item.Disabled {
		return tr("Disabled in host settings")
	}
	if !item.Available {
		return tr("Not found in PATH")
	}
	return ""
}

func formatUnavailableAgentsSummary(agents []uibridge.AgentOption, tr func(string) string) string {
	parts := make([]string, 0, len(agents))
	for _, item := range agents {
		if item.Selectable() {
			continue
		}
		reason := agentOptionTooltip(item, tr)
		if reason != "" {
			parts = append(parts, item.Name+": "+reason)
		} else {
			parts = append(parts, item.Name)
		}
	}
	if len(parts) == 0 {
		return tr("Install at least one supported AI Agent (Antigravity, Codex, Claude Code, DeepSeek Harness, Grok Build, or Gemini CLI) on the remote host, then click Refresh.")
	}
	return strings.Join(parts, " · ")
}

func activeAgentOption(ag uibridge.AgentSessionState) (uibridge.AgentOption, bool) {
	for _, item := range ag.Agents {
		if item.ID == ag.SelectedAgentID {
			return item, true
		}
	}
	if len(ag.Agents) > 0 {
		return ag.Agents[0], true
	}
	return uibridge.AgentOption{}, false
}

func renderAgentTopBar(c *ui.Context, tok styles.Tokens, st uibridge.SessionState, act uibridge.SessionActions, reduceMotion bool) {
	ag := st.Agent
	aAct := act.Agent

	ui.Row(c).WidthPercent(100).Height(46).Padding(0, 14, 0, 14).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		kit.IconKeycap(c, tok, icons.ListInspector, act.Translate("Toggle sidebar"), 30, false, ag.SidebarOpen, reduceMotion, aAct.ToggleSidebar).
			Tooltip(act.Translate("Toggle sidebar"))

		ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).DragWindow().Children(func() {
			mark := ui.Column(c).Width(28).Height(28).Radius(styles.RadiusXS).Center()
			styles.ApplySurface(mark, tok, styles.SurfacePrimary, false, false).Children(func() {
				ui.Icon(c, icons.SVG(icons.Cpu)).Size(16, 16).TextColor(tok.ColorTextOnPrimary)
			})
			ui.Column(c).Gap(1).Children(func() {
				ui.Text(c, st.DeviceName).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary).SingleLine()
				convTitle := uibridge.CurrentConversationTitle(ag, act.Translate("Remote AI Agent"))
				ui.Text(c, convTitle).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine().TruncateMiddle().MaxWidth(220)
			})
		})

		renderAgentTopBarAgentPills(c, tok, ag, aAct, act.Translate, reduceMotion)
		renderAgentTopBarActions(c, tok, ag, aAct, act.Translate, reduceMotion)

		ui.Box(c).Grow(1).MinWidth(0).HeightPercent(100).DragWindow()

		kit.SegmentedGroove(c, tok, []kit.SegmentItem{
			{Label: act.Translate("Chat Stream")},
			{Label: act.Translate("Raw CLI Terminal")},
		}, ag.ViewMode, false, true, reduceMotion, aAct.SwitchViewMode)

		if ag.ViewMode == 0 {
			kit.IconKeycap(c, tok, icons.PanelRight, act.Translate("Toggle overview"), 30, false, ag.OverviewOpen, reduceMotion, aAct.ToggleOverview).
				Tooltip(act.Translate("Toggle overview"))
		}

		rttLabel := st.Diagnostics.PathLabel
		if rttLabel == "" {
			rttLabel = "P2P"
		}
		if st.Diagnostics.RTTMs > 0 {
			rttLabel = fmt.Sprintf("%.0f ms · %s", st.Diagnostics.RTTMs, rttLabel)
		}
		tone := styles.ToneNeutral
		if st.Connected || ag.Ready {
			tone = styles.ToneSuccess
		}
		kit.StatusPill(c, tok, rttLabel, tone, true)

		kit.DangerButton(c, tok, act.Translate("Disconnect"), true, kit.ButtonOpts{
			Height:       30,
			ReduceMotion: reduceMotion,
		}, act.Disconnect)
	})
	if ag.ViewMode == 0 {
		ui.Box(c).WidthPercent(100).Height(1).Background(tok.ColorDivider).Shrink(0)
	}
}

func renderAgentTopBarAgentPills(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	aAct uibridge.AgentSessionActions,
	tr func(string) string,
	reduceMotion bool,
) {
	if len(ag.Agents) == 0 {
		return
	}
	kit.VerticalDivider(c, tok, 22)
	var selectable []uibridge.AgentOption
	var unavailable []uibridge.AgentOption
	for _, opt := range ag.Agents {
		if opt.Selectable() {
			selectable = append(selectable, opt)
		} else {
			unavailable = append(unavailable, opt)
		}
	}
	ui.ScrollHorizontal(c).Shrink(1).MinWidth(0).MaxWidth(280).Height(32).Scrollbars(false).Children(func() {
		ui.Row(c).Gap(4).AlignItems(ui.Center).Height(32).Children(func() {
			for _, opt := range selectable {
				item := opt
				selected := item.ID == ag.SelectedAgentID
				btnOpts := kit.ButtonOpts{
					Key:          "agent-select-" + item.ID,
					Height:       28,
					Radius:       styles.RadiusPill,
					ReduceMotion: reduceMotion,
				}
				if selected {
					kit.PrimaryButton(c, tok, item.Name, btnOpts, func() { aAct.SelectAgent(item.ID) })
				} else {
					kit.KeycapButton(c, tok, item.Name, btnOpts, func() { aAct.SelectAgent(item.ID) })
				}
			}
			if len(unavailable) > 0 && len(selectable) > 0 {
				summary := formatUnavailableAgentsSummary(ag.Agents, tr)
				kit.StatusPill(c, tok, fmt.Sprintf(tr("Other %d unavailable"), len(unavailable)), styles.ToneNeutral, false).Tooltip(summary)
			} else if len(selectable) == 0 {
				for _, opt := range unavailable {
					item := opt
					kit.KeycapButton(c, tok, formatAgentOptionLabel(item, tr), kit.ButtonOpts{
						Key:          "agent-select-" + item.ID,
						Tooltip:      agentOptionTooltip(item, tr),
						Height:       28,
						Radius:       styles.RadiusPill,
						Disabled:     true,
						ReduceMotion: reduceMotion,
					}, nil)
				}
			}
		})
	})
}

func renderAgentTopBarActions(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	aAct uibridge.AgentSessionActions,
	tr func(string) string,
	reduceMotion bool,
) {
	if ag.ViewMode == 1 {
		cwdLabel := uibridge.ShortPathLabel(ag.CurrentCwd)
		if cwdLabel == "" {
			cwdLabel = tr("Select workspace")
		}
		kit.KeycapButton(c, tok, cwdLabel, kit.ButtonOpts{
			Icon:         icons.Folder,
			TrailingIcon: icons.ChevronDown,
			Height:       30,
			ReduceMotion: reduceMotion,
		}, aAct.ToggleDirPicker)
	}

	kit.IconKeycap(c, tok, icons.Refresh, tr("Refresh catalog"), 30, false, false, reduceMotion, aAct.RefreshCatalog).
		Tooltip(tr("Refresh catalog"))

	up := ag.Cockpit.Upgrade
	uAct := aAct.Cockpit.Upgrade
	if up.CanManageAgents {
		kit.IconKeycap(c, tok, icons.Sliders, tr("Manage Host AI Agents"), 30, false, up.ManageOpen, reduceMotion, uAct.OpenManager).
			Tooltip(tr("Manage Host AI Agents"))
	}
	if ag.ViewMode == 0 {
		kit.IconKeycap(c, tok, icons.Grid, tr("Multi-Agent Arena"), 30, false, up.ArenaOpen, reduceMotion, uAct.OpenArena).
			Tooltip(tr("Multi-Agent Arena"))
		kit.IconKeycap(c, tok, icons.FileCode, tr("Workspace Context"), 30, false, up.ContextOpen, reduceMotion, uAct.OpenContext).
			Tooltip(tr("Workspace Context"))
		kit.IconKeycap(c, tok, icons.Download, tr("Export Markdown"), 30, false, false, reduceMotion, uAct.ExportMarkdown).
			Tooltip(tr("Export Markdown"))
	}

	if ag.ViewMode == 1 {
		histTip := tr("History")
		histCount := uibridge.FilterAgentHistory(ag.RecentSessions, ag.SelectedAgentID, ag.CurrentCwd, true, "", "").AllCount
		if histCount > 0 {
			histTip = fmt.Sprintf("%s (%d)", histTip, histCount)
		}
		kit.IconKeycap(c, tok, icons.Clock, tr("History"), 30, false, ag.HistoryOpen, reduceMotion, aAct.ToggleHistory).
			Tooltip(histTip)
		kit.IconKeycap(c, tok, icons.Plus, tr("New Chat"), 30, false, false, reduceMotion, aAct.NewChat).
			Tooltip(tr("New Chat"))
	}
}
