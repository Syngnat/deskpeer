package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

const legacySidebarDefaultSessions = 5

func (cs *controllerSession) renderLegacyAgentProjectSidebar(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	groups := uibridge.BuildAgentProjectTree(
		st.SelectedAgentID,
		st.CurrentCwd,
		st.DiscoveredWorkspaces,
		st.AllowedRoots,
		st.RecentSessions,
		st.HistoryOrigin,
		st.SidebarQuery,
		uibridge.AgentProjectTreeOptions{
			ArchiveFilter: st.ArchiveFilter,
			HideEmpty:     st.SidebarHideEmpty,
			ActiveCwds:    uibridge.ActiveWorkspaceCwdsFromState(st),
		},
	)
	histStats := uibridge.FilterAgentHistory(st.RecentSessions, st.SelectedAgentID, st.CurrentCwd, true, "", "", st.ArchiveFilter)
	showOrigin := strings.EqualFold(st.SelectedAgentID, "agy") ||
		histStats.ClientCount > 0 ||
		(histStats.CLICount > 0 && histStats.ClientCount > 0)

	ui.Column(c).Key("legacy-agent-sidebar").
		Fill().
		Background(p.SurfaceSubtle).
		Padding(10, 10, 10, 12).
		Gap(8).
		Children(func() {
			legacyAgentIconButton(c, p, icons.Plus, tr("New Conversation"), agentBtnSubtle, false, 30, cs.startNewAgentChat).WidthPercent(100)

			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(4).Padding(2, 2, 0, 2).Shrink(0).Children(func() {
				tText(c, "Projects").FontSize(11.5).FontWeight(700).TextColor(p.TextMuted).Grow(1)
				if st.CanManageRoots {
					legacyAgentIconOnlyButton(c, p, icons.FolderPlus, tr("Add workspace directory"), st.SidebarAddRootOpen, false, 24, cs.toggleAgentSidebarAddRoot)
				}
				legacyAgentIconOnlyButton(c, p, icons.Folder, tr("Browse workspaces"), false, false, 24, cs.toggleAgentDirPicker)
				legacyAgentIconOnlyButton(c, p, icons.Refresh, tr("Refresh catalog"), false, false, 24, cs.refreshAgentCatalog)
				showEmpty := !st.SidebarHideEmpty
				emptyIcon := icons.Eye
				emptyTip := tr("Hide empty workspaces")
				if st.SidebarHideEmpty {
					emptyIcon = icons.EyeOff
					emptyTip = tr("Show empty workspaces")
				}
				legacyAgentIconOnlyButton(c, p, emptyIcon, emptyTip, st.SidebarHideEmpty, false, 24, func() {
					cs.setAgentSidebarShowEmpty(!showEmpty)
				})
			})

			if st.CanManageRoots && st.SidebarAddRootOpen {
				cs.renderLegacySidebarAddRootRow(c, p, st)
			}

			q := st.SidebarQuery
			ui.Box(c).Key("legacy-sb-search").WidthPercent(100).Shrink(0).Children(func() {
				textInputField(c, p, &q, textInputOptions{
					Placeholder: "Search projects & sessions…",
					Height:      28,
					OnChange:    func() { cs.setAgentSidebarQuery(q) },
				}).WidthPercent(100)
			})

			renderLegacyAgentSidebarFilters(c, p, st, cs)

			if showOrigin {
				ui.Row(c).WidthPercent(100).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
					origins := []struct {
						val   string
						label string
					}{
						{"", tr("All")},
						{"cli", fmt.Sprintf("CLI (%d)", histStats.CLICount)},
						{"client", fmt.Sprintf("%s (%d)", tr("Client"), histStats.ClientCount)},
					}
					for _, o := range origins {
						v := o.val
						vr := agentBtnSubtle
						if strings.EqualFold(st.HistoryOrigin, v) {
							vr = agentBtnSolidAccent
						}
						legacyAgentIconButton(c, p, 0, o.label, vr, false, 22, func() { cs.setAgentHistoryOrigin(v) })
					}
				})
			}

			nowSec := time.Now().Unix()
			ui.Scroll(c).Key("legacy-sb-tree-scroll").WidthPercent(100).Grow(1).MinHeight(0).
				KeepScrollbars(true).
				ScrollbarStyle(p.scrollbarStyle(false)).
				Children(func() {
					ui.Column(c).WidthPercent(100).Gap(6).Padding(2, 14, 8, 0).Children(func() {
						if len(groups) == 0 {
							if st.SidebarHideEmpty || uibridge.NormalizeAgentArchiveFilter(st.ArchiveFilter) != "active" || strings.TrimSpace(st.SidebarQuery) != "" {
								tText(c, "No matching workspaces.").FontSize(11.5).LineHeight(1.4).TextColor(p.TextMuted).Padding(6, 4)
								legacyAgentIconButton(c, p, 0, tr("Reset filters"), agentBtnSubtle, false, 26, func() {
									cs.setAgentSidebarShowEmpty(true)
									cs.setAgentArchiveFilter("active")
									cs.setAgentSidebarQuery("")
								})
								return
							}
							tText(c, "No workspaces yet. Click + above to add a folder.").FontSize(11.5).LineHeight(1.4).TextColor(p.TextMuted).Padding(6, 4)
							return
						}
						for _, grp := range groups {
							cs.renderLegacySidebarProjectGroup(c, p, st, grp, nowSec)
						}
					})
				})
		})
}

func (cs *controllerSession) renderLegacySidebarAddRootRow(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	draft := st.RemoteRootDraft
	ui.Column(c).Key("legacy-sb-add-root").WidthPercent(100).Gap(6).Padding(8, 8).Radius(8).
		Background(p.SurfaceSubtle).Border(1, p.Border).Shrink(0).Children(func() {
		textInputField(c, p, &draft, textInputOptions{
			Placeholder: "Path (e.g. ~/Projects/app)",
			Height:      28,
			OnChange:    func() { cs.setAgentRemoteRootDraft(draft) },
			OnSubmit: func() {
				if strings.TrimSpace(draft) != "" {
					cs.authorizeAgentRoot(draft)
				}
			},
		}).WidthPercent(100)
		ui.Row(c).WidthPercent(100).Gap(6).Children(func() {
			legacyAgentIconButton(c, p, icons.Plus, tr("Add & Use"), agentBtnSolidAccent, strings.TrimSpace(draft) == "", 24, func() {
				cs.authorizeAgentRoot(draft)
			})
			legacyAgentIconButton(c, p, 0, tr("Cancel"), agentBtnGhost, false, 24, cs.toggleAgentSidebarAddRoot)
		})
	})
}

func (cs *controllerSession) renderLegacySidebarProjectGroup(c *ui.Context, p palette, st uibridge.AgentSessionState, grp uibridge.AgentProjectGroup, nowSec int64) {
	collapsed := st.SidebarCollapsedGroups[grp.Path]
	expandedAll := st.SidebarExpandedAll[grp.Path]
	chev := icons.ChevronDown
	if collapsed {
		chev = icons.ChevronRight
	}
	fg := p.TextMuted
	if grp.IsCurrent {
		fg = p.Text
	}

	ui.Column(c).Key("legacy-sb-grp-" + grp.Path).WidthPercent(100).Gap(2).Children(func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(2).Children(func() {
			hdr := ui.ButtonBase(c).
				Key("legacy-sb-hdr-"+grp.Path).
				Label(grp.Name).
				Tooltip(grp.Path).
				Grow(1).MinWidth(0).Height(25).Padding(0, 4).Gap(5).Radius(6).AlignItems(ui.Center)
			if hdr.Hovered() {
				hdr.Background(p.SurfaceHover)
			}
			hdr.Children(func() {
				ui.Icon(c, icons.SVG(chev)).Size(12, 12).TextColor(p.TextMuted).Shrink(0)
				ui.Icon(c, icons.SVG(icons.Folder)).Size(13, 13).TextColor(fg).Shrink(0)
				ui.Text(c, grp.Name).FontSize(12).FontWeight(650).TextColor(fg).Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
				if grp.HasActiveTask {
					ui.Box(c).Width(6).Height(6).Radius(3).Background(p.Accent).Shrink(0)
				}
			})
			if hdr.Clicked() {
				if len(grp.Sessions) > 0 || grp.IsCurrent {
					cs.toggleAgentSidebarGroup(grp.Path)
				} else if grp.Allowed {
					cs.selectAgentCwd(grp.Path)
				} else if st.CanManageRoots {
					cs.authorizeAgentRoot(grp.Path)
				}
			}

			addBtn := ui.ButtonBase(c).
				Key("legacy-sb-new-" + grp.Path).
				Label(tr("New conversation in workspace")).
				Tooltip(tr("New conversation in workspace")).
				Width(22).Height(22).Radius(6).Center().Shrink(0)
			if addBtn.Hovered() {
				addBtn.Background(p.SurfaceHover)
			}
			addBtn.Children(func() {
				ui.Icon(c, icons.SVG(icons.Plus)).Size(12, 12).TextColor(p.TextMuted)
			})
			if addBtn.Clicked() {
				if grp.Allowed {
					cs.startNewAgentChatInWorkspace(grp.Path)
				} else if st.CanManageRoots {
					cs.authorizeAgentRoot(grp.Path)
				}
			}
		})

		if collapsed {
			return
		}
		visible := grp.Sessions
		hasOverflow := len(visible) > legacySidebarDefaultSessions
		if hasOverflow && !expandedAll {
			visible = visible[:legacySidebarDefaultSessions]
		}
		for _, item := range visible {
			h := item
			active := st.ConversationID != "" && st.ConversationID == h.ConversationID &&
				(h.AgentID == "" || st.SelectedAgentID == "" || st.SelectedAgentID == h.AgentID)
			title := uibridge.FormatAgentSessionTitle(h.Title, h.ConversationID, tr)
			liveStatus := h.LiveStatus
			if liveStatus == "" && st.ConversationStatuses != nil {
				liveStatus = st.ConversationStatuses[h.ConversationID]
			}
			tooltip := title
			if h.Archived {
				tooltip = title + " · " + tr("Archived")
			}
			age := uibridge.FormatRelativeAge(h.UpdatedAt, nowSec)
			if age == "" {
				age = h.UpdatedLabel
			}
			bg := ui.Transparent
			rowFG := p.TextMuted
			weight := 400
			if active {
				bg = p.AccentSoft
				rowFG = p.Text
				weight = 650
			} else if liveStatus == "unread_done" {
				rowFG = p.Text
				weight = 650
			}
			ui.Row(c).Key("legacy-sb-sess-wrap-"+h.AgentID+"-"+h.ConversationID).WidthPercent(100).Gap(2).AlignItems(ui.Center).Children(func() {
				row := ui.ButtonBase(c).
					Key("legacy-sb-sess-"+h.AgentID+"-"+h.ConversationID).
					Label(title).
					Tooltip(tooltip).
					Grow(1).MinWidth(0).Height(25).Padding(0, 6, 0, 22).Gap(5).Radius(6).Background(bg).AlignItems(ui.Center)
				if !active && row.Hovered() {
					row.Background(p.SurfaceHover)
				}
				row.Children(func() {
					if liveStatus == "running" {
						ui.Box(c).Width(7).Height(7).Radius(4).Background(p.Accent).Shrink(0).Tooltip(tr("Running"))
					} else if liveStatus == "unread_done" {
						ui.Box(c).Width(7).Height(7).Radius(4).Background(p.Success).Shrink(0).Tooltip(tr("Completed"))
					}
					if h.Pinned {
						ui.Icon(c, icons.SVG(icons.StarFilled)).Size(10, 10).TextColor(p.Accent).Shrink(0)
					}
					ui.Text(c, title).FontSize(12).FontWeight(weight).TextColor(rowFG).Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
					switch liveStatus {
					case "awaiting_approval":
						pillBadge(c, p, tr("Needs Approval"), badgeWarning)
					case "awaiting_input":
						pillBadge(c, p, tr("Needs Input"), badgeWarning)
					}
					if h.Archived {
						ui.Icon(c, icons.SVG(icons.FileArchive)).Size(11, 11).TextColor(p.TextMuted).Shrink(0)
					}
					if age != "" && liveStatus != "awaiting_approval" && liveStatus != "awaiting_input" {
						ui.Text(c, age).FontSize(11).TextColor(p.TextMuted).Shrink(0)
					}
				})
				if row.Clicked() {
					cs.selectAgentHistoryFor(h.AgentID, h.ConversationID)
				}
				pinIcon := icons.Star
				if h.Pinned {
					pinIcon = icons.StarFilled
				}
				agID := nonEmptyString(h.AgentID, st.SelectedAgentID)
				legacyAgentIconOnlyButton(c, p, pinIcon, tr("Pin"), h.Pinned, false, 20, func() {
					uAct := cs.upgradeActions12T()
					if uAct.TogglePinSession != nil {
						uAct.TogglePinSession(agID, h.ConversationID, !h.Pinned)
					}
				})
				delArmed := uibridge.ConfirmKeyDeleteSession(agID, h.ConversationID) == st.Cockpit.ArmedConfirmKey
				delLbl := tr("Delete")
				if delArmed {
					delLbl = tr("Click again to confirm")
				}
				legacyAgentIconOnlyButton(c, p, icons.Trash, delLbl, delArmed, false, 20, func() {
					uAct := cs.upgradeActions12T()
					if uAct.DeleteSession != nil {
						uAct.DeleteSession(agID, h.ConversationID)
					}
				})
			})
		}
		if hasOverflow {
			lbl := tr("Show more")
			if expandedAll {
				lbl = tr("Show less")
			}
			moreBtn := ui.ButtonBase(c).Key("legacy-sb-more-"+grp.Path).Label(lbl).WidthPercent(100).Height(22).Padding(0, 8, 0, 22).Radius(6).AlignItems(ui.Center)
			if moreBtn.Hovered() {
				moreBtn.Background(p.SurfaceHover)
			}
			moreBtn.Children(func() {
				ui.Text(c, lbl).FontSize(11).TextColor(p.TextMuted)
			})
			if moreBtn.Clicked() {
				cs.toggleAgentSidebarShowAll(grp.Path)
			}
		}
	})
}
