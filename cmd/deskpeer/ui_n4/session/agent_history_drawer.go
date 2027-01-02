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

func renderAgentHistoryDrawer(c *ui.Context, tok styles.Tokens, ag uibridge.AgentSessionState, act uibridge.SessionActions, reduceMotion bool) {
	aAct := act.Agent
	opt, hasOpt := activeAgentOption(ag)
	agentLabel := ag.SelectedAgentID
	if hasOpt && strings.TrimSpace(opt.Name) != "" {
		agentLabel = opt.Name
	}

	allWorkspaces := ag.HistoryScope == 1 || strings.TrimSpace(ag.CurrentCwd) == ""
	filtered := uibridge.FilterAgentHistory(
		ag.RecentSessions,
		ag.SelectedAgentID,
		ag.CurrentCwd,
		allWorkspaces,
		ag.HistoryOrigin,
		ag.HistoryQuery,
		ag.ArchiveFilter,
	)
	archiveStats := uibridge.FilterAgentHistory(
		ag.RecentSessions,
		ag.SelectedAgentID,
		ag.CurrentCwd,
		true,
		"",
		"",
		ag.ArchiveFilter,
	)

	kit.SideDrawerOverlay(c, tok, act.Translate("Recent sessions"), 440, aAct.ToggleHistory, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, act.Translate("Recent sessions")).FontSize(styles.TextMD).FontWeight(600).TextColor(tok.ColorTextPrimary)
			if agentLabel != "" {
				kit.StatusPill(c, tok, agentLabel, styles.ToneAccent, false)
			}
			ui.Box(c).Grow(1)
			kit.PrimaryButton(c, tok, act.Translate("New Chat"), kit.ButtonOpts{
				Icon:         icons.Plus,
				Height:       28,
				ReduceMotion: reduceMotion,
			}, aAct.NewChat)
			kit.IconKeycap(c, tok, icons.Close, act.Translate("Close"), 28, true, false, reduceMotion, aAct.ToggleHistory)
		})

		if strings.TrimSpace(ag.CurrentCwd) != "" {
			curLabel := fmt.Sprintf("%s (%d)", act.Translate("Current workspace"), filtered.WorkspaceCount)
			allLabel := fmt.Sprintf("%s (%d)", act.Translate("All workspaces"), filtered.AllCount)
			kit.SegmentedGroove(c, tok, []kit.SegmentItem{
				{Label: curLabel},
				{Label: allLabel},
			}, ag.HistoryScope, true, true, reduceMotion, aAct.SetHistoryScope)
		}

		if archiveStats.ArchivedCount > 0 || uibridge.NormalizeAgentArchiveFilter(ag.ArchiveFilter) != "active" {
			renderAgentHistoryArchiveFilter(c, tok, ag, filtered, act, reduceMotion)
		}

		showOriginFilters := strings.EqualFold(ag.SelectedAgentID, "agy") ||
			filtered.ClientCount > 0 ||
			(filtered.CLICount > 0 && filtered.ClientCount > 0)
		if showOriginFilters {
			renderAgentHistoryOriginBar(c, tok, ag, filtered, act, reduceMotion)
		}

		q := ag.HistoryQuery
		ui.Box(c).Key("n4-hist-search-box").WidthPercent(100).Children(func() {
			kit.TextField(c, tok, q, kit.TextFieldOpts{
				Placeholder: act.Translate("Search sessions…"),
				Icon:        icons.Search,
				Height:      30,
				OnChange:    aAct.ChangeHistoryQuery,
			}).WidthPercent(100)
		})

		if ag.ErrorText != "" {
			kit.Banner(c, tok, icons.ShieldAlert, act.Translate("AI Agent error"), ag.ErrorText, styles.ToneDanger, nil)
		} else if strings.TrimSpace(ag.StatusBanner) != "" {
			kit.Banner(c, tok, icons.Info, act.Translate("Status"), ag.StatusBanner, styles.ToneNeutral, nil)
		}

		ui.Scroll(c).Key("n4-hist-list-scroll").WidthPercent(100).Grow(1).MinHeight(0).
			KeepScrollbars(true).
			ScrollbarStyle(styles.ScrollbarStyle(tok, false)).
			Children(func() {
				ui.Column(c).WidthPercent(100).Gap(8).Children(func() {
					if len(filtered.Items) == 0 {
						renderAgentHistoryEmpty(c, tok, ag, agentLabel, filtered, act, reduceMotion)
						return
					}
					for _, item := range filtered.Items {
						renderAgentHistoryRow(c, tok, ag, item, act)
					}
				})
			})
	})
}

func renderAgentHistoryOriginBar(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	filtered uibridge.AgentHistoryFilterResult,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	aAct := act.Agent
	type pillDef struct {
		key   string
		val   string
		label string
	}
	pills := []pillDef{
		{key: "all", val: "", label: act.Translate("All")},
		{key: "cli", val: "cli", label: fmt.Sprintf("CLI (%d)", filtered.CLICount)},
		{key: "client", val: "client", label: fmt.Sprintf("%s (%d)", act.Translate("Client"), filtered.ClientCount)},
	}
	ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
		for _, p := range pills {
			val := p.val
			active := strings.EqualFold(ag.HistoryOrigin, val)
			opts := kit.ButtonOpts{
				Key:          "hist-origin-" + p.key,
				Height:       24,
				Radius:       styles.RadiusPill,
				ReduceMotion: reduceMotion,
			}
			if active {
				kit.PrimaryButton(c, tok, p.label, opts, func() { aAct.SetHistoryOrigin(val) })
			} else {
				kit.KeycapButton(c, tok, p.label, opts, func() { aAct.SetHistoryOrigin(val) })
			}
		}
	})
}

func renderAgentHistoryEmpty(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	agentLabel string,
	filtered uibridge.AgentHistoryFilterResult,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	aAct := act.Agent
	ui.Column(c).WidthPercent(100).Gap(10).Padding(16, 6).Children(func() {
		if ag.HistoryScope == 0 && strings.TrimSpace(ag.CurrentCwd) != "" && filtered.WorkspaceCount == 0 && filtered.AllCount > 0 {
			msg := act.Translate("No sessions in the current workspace yet.")
			if agentLabel != "" {
				msg = fmt.Sprintf(act.Translate("No %s sessions in the current workspace yet."), agentLabel)
			}
			ui.Text(c, msg).FontSize(styles.TextSM).TextColor(tok.ColorTextMuted)
			kit.PrimaryButton(c, tok, fmt.Sprintf("%s (%d)", act.Translate("Show all workspaces"), filtered.AllCount), kit.ButtonOpts{
				Key:          "hist-show-all-ws",
				Height:       30,
				ReduceMotion: reduceMotion,
			}, func() { aAct.SetHistoryScope(1) })
			return
		}
		if ag.HistoryOrigin != "" || strings.TrimSpace(ag.HistoryQuery) != "" || uibridge.NormalizeAgentArchiveFilter(ag.ArchiveFilter) != "active" {
			ui.Text(c, act.Translate("No matching sessions.")).FontSize(styles.TextSM).TextColor(tok.ColorTextMuted)
			kit.KeycapButton(c, tok, act.Translate("Reset filters"), kit.ButtonOpts{
				Key:          "hist-reset-filters",
				Height:       28,
				ReduceMotion: reduceMotion,
			}, func() {
				aAct.SetHistoryOrigin("")
				aAct.SetArchiveFilter("active")
				aAct.ChangeHistoryQuery("")
			})
			return
		}
		ui.Text(c, act.Translate("No recent AI Agent conversations on this host yet.")).FontSize(styles.TextSM).TextColor(tok.ColorTextMuted)
	})
}

func renderAgentHistoryRow(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	h uibridge.AgentHistoryOption,
	act uibridge.SessionActions,
) {
	aAct := act.Agent
	active := ag.ConversationID != "" && ag.ConversationID == h.ConversationID &&
		(h.AgentID == "" || ag.SelectedAgentID == "" || ag.SelectedAgentID == h.AgentID)
	title := uibridge.FormatAgentSessionTitle(h.Title, h.ConversationID, act.Translate)
	liveStatus := h.LiveStatus
	if liveStatus == "" && ag.ConversationStatuses != nil {
		liveStatus = ag.ConversationStatuses[h.ConversationID]
	}
	origin := uibridge.NormalizeHistoryOrigin(h.Origin, h.Source)
	originLabel := uibridge.HistoryOriginBadgeLabel(h.Origin, h.Source, act.Translate)
	originTone := styles.ToneNeutral
	if origin == "cli" {
		originTone = styles.ToneAccent
	} else if origin == "client" {
		originTone = styles.ToneSuccess
	}

	effAgentID := nonEmptyString(h.AgentID, ag.SelectedAgentID)
	ui.Box(c).Key("hist-" + effAgentID + "-" + h.ConversationID).WidthPercent(100).Children(func() {
		uAct := aAct.Cockpit.Upgrade
		kit.ListRow(c, tok, title, active, func() {
			aAct.SelectHistory(effAgentID, h.ConversationID)
		}, func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, title).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1).SingleLine().TruncateMiddle()
					if liveStatus != "" {
						renderAgentSessionLiveBadge(c, tok, liveStatus, false, act.Translate)
					}
					if h.Pinned {
						kit.StatusPill(c, tok, act.Translate("Pinned"), styles.ToneAccent, false)
					}
					if h.Archived {
						kit.StatusPill(c, tok, act.Translate("Archived"), styles.ToneNeutral, false)
					}
					kit.StatusPill(c, tok, originLabel, originTone, false)
					pinIcon := icons.Star
					pinLbl := act.Translate("Pin session")
					if h.Pinned {
						pinIcon = icons.StarFilled
						pinLbl = act.Translate("Unpin session")
					}
					kit.IconKeycap(c, tok, pinIcon, pinLbl, 22, true, h.Pinned, false, func() {
						uAct.TogglePinSession(effAgentID, h.ConversationID, !h.Pinned)
					})
					delArmed := uibridge.ConfirmKeyDeleteSession(effAgentID, h.ConversationID) == ag.Cockpit.ArmedConfirmKey
					delLbl := act.Translate("Delete")
					if delArmed {
						delLbl = act.Translate("Click again to confirm")
					}
					c.Key("n4-hist-del-" + effAgentID + "-" + h.ConversationID)
					kit.IconKeycap(c, tok, icons.Trash, delLbl, 22, true, delArmed, false, func() {
						uAct.DeleteSession(effAgentID, h.ConversationID)
					}).Tooltip(delLbl)
				})
				meta := uibridge.ShortPathLabel(h.Cwd)
				if h.UpdatedLabel != "" {
					if meta != "" {
						meta += " · " + h.UpdatedLabel
					} else {
						meta = h.UpdatedLabel
					}
				}
				ui.Text(c, meta).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine().TruncateMiddle()
			})
		})
	})
}
