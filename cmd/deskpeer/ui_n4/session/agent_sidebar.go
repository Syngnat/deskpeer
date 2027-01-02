package session

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

const sidebarDefaultSessionsPerProject = 5

func renderAgentProjectSidebar(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	aAct := act.Agent
	groups := uibridge.BuildAgentProjectTree(
		ag.SelectedAgentID,
		ag.CurrentCwd,
		ag.DiscoveredWorkspaces,
		ag.AllowedRoots,
		ag.RecentSessions,
		ag.HistoryOrigin,
		ag.SidebarQuery,
		uibridge.AgentProjectTreeOptions{
			ArchiveFilter: ag.ArchiveFilter,
			HideEmpty:     ag.SidebarHideEmpty,
		},
	)
	histStats := uibridge.FilterAgentHistory(ag.RecentSessions, ag.SelectedAgentID, ag.CurrentCwd, true, "", "", ag.ArchiveFilter)
	showOrigin := strings.EqualFold(ag.SelectedAgentID, "agy") ||
		histStats.ClientCount > 0 ||
		(histStats.CLICount > 0 && histStats.ClientCount > 0)

	ui.Column(c).Key("n4-agent-sidebar").
		Fill().
		Background(tok.ColorCanvasBG).
		Padding(10, 10, 10, 10).
		Gap(8).
		Children(func() {
			// Prominent New Conversation button (AGY style)
			kit.KeycapButton(c, tok, act.Translate("New Conversation"), kit.ButtonOpts{
				Key:          "n4-sb-new-conv",
				Icon:         icons.Plus,
				Height:       32,
				FullWidth:    true,
				ReduceMotion: reduceMotion,
			}, aAct.NewChat)

			// Projects header row with + Add directory & Refresh
			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(4).Padding(2, 2, 0, 2).Shrink(0).Children(func() {
				ui.Text(c, act.Translate("Projects")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextMuted).Grow(1)
				if ag.CanManageRoots {
					kit.IconKeycap(c, tok, icons.FolderPlus, act.Translate("Add workspace directory"), 24, true, ag.SidebarAddRootOpen, reduceMotion, aAct.ToggleSidebarAddRoot).
						Tooltip(act.Translate("Add workspace directory"))
				}
				kit.IconKeycap(c, tok, icons.Folder, act.Translate("Browse workspaces"), 24, true, false, reduceMotion, aAct.ToggleDirPicker).
					Tooltip(act.Translate("Browse workspaces"))
				kit.IconKeycap(c, tok, icons.Refresh, act.Translate("Refresh catalog"), 24, true, false, reduceMotion, aAct.RefreshCatalog).
					Tooltip(act.Translate("Refresh catalog"))
				renderAgentSidebarEmptyToggle(c, tok, ag, act, reduceMotion)
			})

			if ag.CanManageRoots && ag.SidebarAddRootOpen {
				renderAgentSidebarAddRootRow(c, tok, ag, act, reduceMotion)
			}

			// Compact search box
			q := ag.SidebarQuery
			ui.Box(c).Key("n4-sb-search-box").WidthPercent(100).Shrink(0).Children(func() {
				kit.TextField(c, tok, q, kit.TextFieldOpts{
					Placeholder: act.Translate("Search projects & sessions…"),
					Icon:        icons.Search,
					Height:      28,
					OnChange:    aAct.ChangeSidebarQuery,
				}).WidthPercent(100)
			})

			renderAgentSidebarFilters(c, tok, ag, histStats, act, reduceMotion)

			if showOrigin {
				renderAgentSidebarOriginPills(c, tok, ag, histStats, act, reduceMotion)
			}

			// Scrollable Projects -> Conversations Tree
			nowSec := time.Now().Unix()
			ui.Scroll(c).Key("n4-sb-tree-scroll").WidthPercent(100).Grow(1).MinHeight(0).
				KeepScrollbars(true).
				ScrollbarStyle(styles.ScrollbarStyle(tok, false)).
				Children(func() {
					ui.Column(c).WidthPercent(100).Gap(6).Padding(2, 14, 8, 0).Children(func() {
						if len(groups) == 0 {
							if ag.SidebarHideEmpty || uibridge.NormalizeAgentArchiveFilter(ag.ArchiveFilter) != "active" || strings.TrimSpace(ag.SidebarQuery) != "" {
								ui.Text(c, act.Translate("No matching workspaces.")).FontSize(styles.TextXS).LineHeight(1.45).TextColor(tok.ColorTextMuted).Padding(8, 4)
								kit.KeycapButton(c, tok, act.Translate("Reset filters"), kit.ButtonOpts{
									Key:          "n4-sb-reset-filters",
									Height:       26,
									ReduceMotion: reduceMotion,
								}, func() {
									aAct.SetSidebarShowEmpty(true)
									aAct.SetArchiveFilter("active")
									aAct.ChangeSidebarQuery("")
								})
								return
							}
							ui.Text(c, act.Translate("No workspaces yet. Click + above to add a folder.")).
								FontSize(styles.TextXS).LineHeight(1.45).TextColor(tok.ColorTextMuted).Padding(8, 4)
							return
						}
						for _, grp := range groups {
							renderAgentSidebarProjectGroup(c, tok, ag, grp, nowSec, act, reduceMotion)
						}
					})
				})
		})
}

func renderAgentSidebarAddRootRow(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	aAct := act.Agent
	draft := ag.RemoteRootDraft
	ui.Column(c).Key("n4-sb-add-root").WidthPercent(100).Gap(6).Padding(8, 8).Radius(styles.RadiusSM).
		Background(tok.ColorCanvasBG).Border(1, tok.ColorDivider).Shrink(0).Children(func() {
		ui.Box(c).Key("n4-sb-root-input").WidthPercent(100).Children(func() {
			kit.TextField(c, tok, draft, kit.TextFieldOpts{
				Placeholder: act.Translate("Path (e.g. ~/Projects/app)"),
				Height:      28,
				OnChange: func(v string) {
					draft = v
					aAct.ChangeRemoteRoot(v)
				},
				OnSubmit: func() {
					if strings.TrimSpace(draft) != "" {
						aAct.AuthorizeRoot(draft)
					}
				},
			}).WidthPercent(100)
		})
		ui.Row(c).WidthPercent(100).Gap(6).Children(func() {
			kit.PrimaryButton(c, tok, act.Translate("Add & Use"), kit.ButtonOpts{
				Key:          "n4-sb-root-submit",
				Height:       26,
				Disabled:     strings.TrimSpace(draft) == "",
				ReduceMotion: reduceMotion,
			}, func() { aAct.AuthorizeRoot(draft) })
			kit.KeycapButton(c, tok, act.Translate("Cancel"), kit.ButtonOpts{
				Key:          "n4-sb-root-cancel",
				Height:       26,
				ReduceMotion: reduceMotion,
			}, aAct.ToggleSidebarAddRoot)
		})
	})
}

func renderAgentSidebarProjectGroup(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	grp uibridge.AgentProjectGroup,
	nowSec int64,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	aAct := act.Agent
	collapsed := ag.SidebarCollapsedGroups[grp.Path]
	expandedAll := ag.SidebarExpandedAll[grp.Path]
	chev := icons.ChevronDown
	if collapsed {
		chev = icons.ChevronRight
	}
	nameColor := tok.ColorTextSecondary
	if grp.IsCurrent {
		nameColor = tok.ColorTextPrimary
	}

	ui.Column(c).Key("n4-sb-grp-" + grp.Path).WidthPercent(100).Gap(2).Children(func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(2).Children(func() {
			hdr := ui.ButtonBase(c).
				Key("n4-sb-hdr-"+grp.Path).
				Label(grp.Name).
				Tooltip(grp.Path).
				Grow(1).
				MinWidth(0).
				Height(26).
				Padding(0, 4).
				Gap(5).
				Radius(styles.RadiusXS).
				AlignItems(ui.Center)
			if hdr.Hovered() {
				hdr.Background(tok.SurfaceRaisedCard.From)
			}
			hdr.Children(func() {
				ui.Icon(c, icons.SVG(chev)).Size(12, 12).TextColor(tok.ColorTextMuted).Shrink(0)
				ui.Icon(c, icons.SVG(icons.Folder)).Size(13, 13).TextColor(nameColor).Shrink(0)
				ui.Text(c, grp.Name).FontSize(styles.TextXS).FontWeight(600).TextColor(nameColor).Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
			})
			if hdr.Clicked() {
				if len(grp.Sessions) > 0 || grp.IsCurrent {
					aAct.ToggleSidebarGroup(grp.Path)
				} else if grp.Allowed {
					aAct.SelectCwd(grp.Path)
				} else if ag.CanManageRoots {
					aAct.AuthorizeRoot(grp.Path)
				}
			}

			addBtn := ui.ButtonBase(c).
				Key("n4-sb-new-" + grp.Path).
				Label(act.Translate("New conversation in workspace")).
				Tooltip(act.Translate("New conversation in workspace")).
				Width(22).
				Height(22).
				Radius(styles.RadiusXS).
				Center().
				Shrink(0)
			if addBtn.Hovered() {
				addBtn.Background(tok.SurfaceRaisedCard.From)
			}
			addBtn.Children(func() {
				ui.Icon(c, icons.SVG(icons.Plus)).Size(12, 12).TextColor(tok.ColorTextMuted)
			})
			if addBtn.Clicked() {
				if grp.Allowed {
					aAct.NewChatInWorkspace(grp.Path)
				} else if ag.CanManageRoots {
					aAct.AuthorizeRoot(grp.Path)
				}
			}
		})

		if collapsed {
			return
		}
		visible := grp.Sessions
		hasOverflow := len(visible) > sidebarDefaultSessionsPerProject
		if hasOverflow && !expandedAll {
			visible = visible[:sidebarDefaultSessionsPerProject]
		}
		for _, item := range visible {
			renderAgentSidebarSessionRow(c, tok, ag, item, nowSec, act)
		}
		if hasOverflow {
			toggleLbl := act.Translate("Show more")
			if expandedAll {
				toggleLbl = act.Translate("Show less")
			}
			moreBtn := ui.ButtonBase(c).
				Key("n4-sb-more-"+grp.Path).
				Label(toggleLbl).
				WidthPercent(100).
				Height(22).
				Padding(0, 8, 0, 22).
				Radius(styles.RadiusXS).
				AlignItems(ui.Center)
			if moreBtn.Hovered() {
				moreBtn.Background(tok.SurfaceRaisedCard.From)
			}
			moreBtn.Children(func() {
				ui.Text(c, toggleLbl).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
			})
			if moreBtn.Clicked() {
				aAct.ToggleSidebarShowAll(grp.Path)
			}
		}
	})
}

func renderAgentSidebarSessionRow(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	h uibridge.AgentHistoryOption,
	nowSec int64,
	act uibridge.SessionActions,
) {
	effAgentID := nonEmptyString(h.AgentID, ag.SelectedAgentID)
	uAct := act.Agent.Cockpit.Upgrade
	active := ag.ConversationID != "" && ag.ConversationID == h.ConversationID &&
		(h.AgentID == "" || ag.SelectedAgentID == "" || ag.SelectedAgentID == h.AgentID)
	title := strings.TrimSpace(h.Title)
	if title == "" {
		title = h.ConversationID
	}
	tooltip := title
	if h.Archived {
		tooltip = title + " · " + act.Translate("Archived")
	}
	age := uibridge.FormatRelativeAge(h.UpdatedAt, nowSec)
	if age == "" {
		age = h.UpdatedLabel
	}
	bg := tok.ColorCanvasBG
	fg := tok.ColorTextSecondary
	weight := 400
	if active {
		bg = tok.SurfaceRaisedCard.From
		fg = tok.ColorTextPrimary
		weight = 600
	}
	ui.Row(c).Key("n4-sb-sess-wrap-"+effAgentID+"-"+h.ConversationID).WidthPercent(100).Gap(2).AlignItems(ui.Center).Children(func() {
		row := ui.ButtonBase(c).
			Key("n4-sb-sess-"+effAgentID+"-"+h.ConversationID).
			Label(title).
			Tooltip(tooltip).
			Grow(1).
			MinWidth(0).
			Height(26).
			Padding(0, 6, 0, 22).
			Gap(5).
			Radius(styles.RadiusXS).
			Background(bg).
			AlignItems(ui.Center)
		if !active && row.Hovered() {
			row.Background(tok.SurfaceRaisedCard.From)
		}
		row.Children(func() {
			ui.Text(c, title).FontSize(styles.TextXS).FontWeight(weight).TextColor(fg).Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
			if h.Archived {
				ui.Icon(c, icons.SVG(icons.FileArchive)).Size(11, 11).TextColor(tok.ColorTextMuted).Shrink(0)
			}
			if age != "" {
				ui.Text(c, age).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).Shrink(0)
			}
		})
		if row.Clicked() {
			act.Agent.SelectHistory(effAgentID, h.ConversationID)
		}

		pinIcon := icons.Star
		pinLbl := act.Translate("Pin session")
		if h.Pinned {
			pinIcon = icons.StarFilled
			pinLbl = act.Translate("Unpin session")
		}
		c.Key("n4-sb-pin-" + effAgentID + "-" + h.ConversationID)
		kit.IconKeycap(c, tok, pinIcon, pinLbl, 20, true, h.Pinned, false, func() {
			uAct.TogglePinSession(effAgentID, h.ConversationID, !h.Pinned)
		}).Tooltip(pinLbl)
		delArmed := uibridge.ConfirmKeyDeleteSession(effAgentID, h.ConversationID) == ag.Cockpit.ArmedConfirmKey
		delLbl := act.Translate("Delete")
		if delArmed {
			delLbl = act.Translate("Click again to confirm")
		}
		c.Key("n4-sb-del-" + effAgentID + "-" + h.ConversationID)
		kit.IconKeycap(c, tok, icons.Trash, delLbl, 20, true, delArmed, false, func() {
			uAct.DeleteSession(effAgentID, h.ConversationID)
		}).Tooltip(delLbl)
	})
}
