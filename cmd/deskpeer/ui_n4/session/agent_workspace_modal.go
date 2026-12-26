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

func renderAgentDirPickerModal(c *ui.Context, tok styles.Tokens, ag uibridge.AgentSessionState, act uibridge.SessionActions, reduceMotion bool) {
	aAct := act.Agent
	opt, hasOpt := activeAgentOption(ag)
	agentLabel := ag.SelectedAgentID
	if hasOpt && strings.TrimSpace(opt.Name) != "" {
		agentLabel = opt.Name
	}

	kit.ModalOverlay(c, tok, act.Translate("Select workspace directory"), true, aAct.ToggleDirPicker, func() {
		kit.HeroCard(c, tok, 20, 22, 12, func() {
			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Icon(c, icons.SVG(icons.Folder)).Size(18, 18).TextColor(tok.ColorTextPrimary)
				ui.Text(c, act.Translate("Select workspace directory")).FontSize(styles.TextMD).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1)
				if agentLabel != "" {
					kit.StatusPill(c, tok, agentLabel, styles.ToneAccent, false)
				}
				kit.IconKeycap(c, tok, icons.Refresh, act.Translate("Refresh catalog"), 28, true, false, reduceMotion, aAct.RefreshCatalog)
				kit.IconKeycap(c, tok, icons.Close, act.Translate("Close"), 28, true, false, reduceMotion, aAct.ToggleDirPicker)
			})

			if strings.TrimSpace(ag.CurrentCwd) != "" {
				kit.GrooveRow(c, tok, 8, 10, 8, styles.RadiusSM, func() {
					kit.StatusPill(c, tok, act.Translate("Current workspace"), styles.ToneSuccess, true)
					ui.Text(c, ag.CurrentCwd).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextPrimary).Grow(1).SingleLine().TruncateMiddle()
				})
			}

			wsQuery := ag.WorkspaceQuery
			ui.Box(c).Key("n4-ws-search-box").WidthPercent(100).Children(func() {
				kit.TextField(c, tok, wsQuery, kit.TextFieldOpts{
					Placeholder: act.Translate("Search workspaces…"),
					Icon:        icons.Search,
					Height:      32,
					OnChange:    aAct.ChangeWorkspaceQuery,
				}).WidthPercent(100)
			})

			if ag.ErrorText != "" {
				kit.Banner(c, tok, icons.ShieldAlert, act.Translate("AI Agent error"), ag.ErrorText, styles.ToneDanger, nil)
			} else if ag.StatusBanner != "" {
				kit.Banner(c, tok, icons.Info, act.Translate("Status"), ag.StatusBanner, styles.ToneNeutral, nil)
			}

			ui.Scroll(c).Key("n4-ws-modal-scroll").WidthPercent(100).MaxHeight(460).
				KeepScrollbars(true).
				ScrollbarStyle(styles.ScrollbarStyle(tok, false)).
				Children(func() {
					ui.Column(c).WidthPercent(100).Gap(10).Children(func() {
						if len(ag.DiscoveredWorkspaces) > 0 {
							renderAgentDiscoveredWorkspaces(c, tok, ag, agentLabel, act, reduceMotion)
						}
						if len(ag.AllowedRoots) == 0 {
							desc := act.Translate("Add at least one workspace directory in DeskPeer Settings on the remote host.")
							if ag.CanManageRoots {
								desc = act.Translate("Authorize a discovered workspace or add one in DeskPeer Settings on the remote host.")
							}
							kit.Banner(c, tok, icons.Alert, act.Translate("No allowed directories on host"), desc, styles.ToneWarning, nil)
						} else {
							renderAgentAllowedRootsSection(c, tok, ag, act, reduceMotion)
						}
						if ag.CanManageRoots {
							renderAgentRemoteRootForm(c, tok, ag, act, reduceMotion)
						}
					})
				})
		}).Width(660).MaxWidthPercent(94)
	})
}

func renderAgentWorkspaceRow(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	ws uibridge.AgentDiscoveredWorkspaceOption,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	aAct := act.Agent
	shortName := uibridge.ShortPathLabel(ws.Path)
	if shortName == "" {
		shortName = ws.Path
	}
	ui.Box(c).Key("disc-ws-" + ws.Path).WidthPercent(100).Children(func() {
		kit.GrooveRow(c, tok, 8, 10, 8, styles.RadiusSM, func() {
			ui.Icon(c, icons.SVG(icons.Folder)).Size(15, 15).TextColor(tok.ColorTextSecondary).Shrink(0)
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, shortName).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary).SingleLine().TruncateMiddle()
					for _, aid := range ws.AgentIDs {
						tone := styles.ToneNeutral
						if strings.EqualFold(aid, ag.SelectedAgentID) {
							tone = styles.ToneAccent
						}
						kit.StatusPill(c, tok, aid, tone, false)
					}
					if ws.SessionCount == 1 {
						ui.Text(c, act.Translate("1 session")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
					} else if ws.SessionCount > 1 {
						ui.Text(c, fmt.Sprintf(act.Translate("%d sessions"), ws.SessionCount)).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
					}
				})
				ui.Text(c, ws.Path).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine().TruncateMiddle()
			})
			if ws.Allowed {
				if ag.CurrentCwd == ws.Path {
					kit.StatusPill(c, tok, act.Translate("Current"), styles.ToneSuccess, true)
				} else {
					kit.PrimaryButton(c, tok, act.Translate("Select"), kit.ButtonOpts{
						Key:          "disc-sel-" + ws.Path,
						Height:       26,
						ReduceMotion: reduceMotion,
					}, func() { aAct.SelectCwd(ws.Path) })
				}
			} else if ag.CanManageRoots {
				kit.PrimaryButton(c, tok, act.Translate("Authorize & Use"), kit.ButtonOpts{
					Key:          "disc-auth-" + ws.Path,
					Height:       26,
					ReduceMotion: reduceMotion,
				}, func() { aAct.AuthorizeRoot(ws.Path) })
			} else {
				kit.StatusPill(c, tok, act.Translate("Not allowed"), styles.ToneNeutral, false)
			}
		})
	})
}

func renderAgentDiscoveredWorkspaces(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	agentLabel string,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	matching, others := uibridge.SortAndFilterWorkspaces(ag.DiscoveredWorkspaces, ag.SelectedAgentID, ag.WorkspaceQuery)
	if len(matching) == 0 && len(others) == 0 {
		ui.Text(c, act.Translate("No matching workspaces.")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
		return
	}
	if len(matching) > 0 {
		ui.Column(c).WidthPercent(100).Gap(2).Children(func() {
			ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, act.Translate("Discovered Agent Workspaces")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary)
				if agentLabel != "" {
					kit.StatusPill(c, tok, agentLabel, styles.ToneAccent, false)
				}
			})
			ui.Text(c, act.Translate("Detected from Claude Code, Codex, and Antigravity metadata on the host.")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
		})
		ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
			for _, ws := range matching {
				renderAgentWorkspaceRow(c, tok, ag, ws, act, reduceMotion)
			}
		})
	}
	if len(others) > 0 {
		kit.Divider(c, tok)
		ui.Text(c, act.Translate("Other Agent Workspaces")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextMuted)
		ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
			for _, ws := range others {
				renderAgentWorkspaceRow(c, tok, ag, ws, act, reduceMotion)
			}
		})
	}
}

func renderAgentAllowedRootsSection(c *ui.Context, tok styles.Tokens, ag uibridge.AgentSessionState, act uibridge.SessionActions, reduceMotion bool) {
	aAct := act.Agent
	needle := strings.ToLower(strings.TrimSpace(ag.WorkspaceQuery))
	if len(ag.DiscoveredWorkspaces) > 0 {
		kit.Divider(c, tok)
	}
	ui.Text(c, act.Translate("Host drives & folders")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextMuted)
	ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
		for _, root := range ag.AllowedRoots {
			r := root
			if needle != "" && !strings.Contains(strings.ToLower(r), needle) {
				continue
			}
			selected := ag.CurrentCwd == r
			ui.Box(c).Key("allowed-root-" + r).WidthPercent(100).Children(func() {
				kit.GrooveRow(c, tok, 8, 10, 8, styles.RadiusSM, func() {
					ui.Icon(c, icons.SVG(icons.Folder)).Size(14, 14).TextColor(tok.ColorTextSecondary).Shrink(0)
					ui.Text(c, r).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextPrimary).Grow(1).SingleLine().TruncateMiddle()
					kit.KeycapButton(c, tok, act.Translate("Browse"), kit.ButtonOpts{Height: 26, ReduceMotion: reduceMotion}, func() {
						aAct.BrowseSubdir(r)
					})
					if selected {
						kit.StatusPill(c, tok, act.Translate("Current"), styles.ToneSuccess, true)
					} else {
						kit.PrimaryButton(c, tok, act.Translate("Select"), kit.ButtonOpts{Height: 26, ReduceMotion: reduceMotion}, func() {
							aAct.SelectCwd(r)
						})
					}
				})
			})
		}
	})

	if strings.TrimSpace(ag.BrowseDir) == "" {
		return
	}
	kit.Divider(c, tok)
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, ag.BrowseDir).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).Grow(1).SingleLine().TruncateMiddle()
		if parent, ok := uibridge.ParentDirWithinRoots(ag.BrowseDir, ag.AllowedRoots); ok {
			kit.KeycapButton(c, tok, act.Translate("Up"), kit.ButtonOpts{Height: 26, ReduceMotion: reduceMotion}, func() {
				aAct.BrowseSubdir(parent)
			})
		}
		kit.PrimaryButton(c, tok, act.Translate("Use this folder"), kit.ButtonOpts{Height: 26, ReduceMotion: reduceMotion}, func() {
			aAct.SelectCwd(ag.BrowseDir)
		})
	})
	ui.Scroll(c).WidthPercent(100).MaxHeight(180).
		KeepScrollbars(true).
		ScrollbarStyle(styles.ScrollbarStyle(tok, false)).
		Children(func() {
			ui.Column(c).WidthPercent(100).Gap(5).Children(func() {
				if len(ag.DirEntries) == 0 {
					ui.Text(c, act.Translate("No subdirectories in this folder.")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).Padding(8, 4)
				}
				for _, entry := range ag.DirEntries {
					e := entry
					ui.Box(c).Key("dir-entry-" + e.Path).WidthPercent(100).Children(func() {
						kit.GrooveRow(c, tok, 7, 10, 8, styles.RadiusSM, func() {
							ui.Icon(c, icons.SVG(icons.Folder)).Size(14, 14).TextColor(tok.ColorTextSecondary).Shrink(0)
							ui.Text(c, e.Name).FontSize(styles.TextSM).TextColor(tok.ColorTextPrimary).Grow(1).SingleLine().TruncateMiddle()
							if e.HasChildren {
								kit.KeycapButton(c, tok, act.Translate("Open"), kit.ButtonOpts{Height: 24, ReduceMotion: reduceMotion}, func() {
									aAct.BrowseSubdir(e.Path)
								})
							}
							kit.KeycapButton(c, tok, act.Translate("Select"), kit.ButtonOpts{Height: 24, ReduceMotion: reduceMotion}, func() {
								aAct.SelectCwd(e.Path)
							})
						})
					})
				}
			})
		})
}

func renderAgentRemoteRootForm(c *ui.Context, tok styles.Tokens, ag uibridge.AgentSessionState, act uibridge.SessionActions, reduceMotion bool) {
	aAct := act.Agent
	kit.Divider(c, tok)
	ui.Text(c, act.Translate("Authorize a directory on the remote host")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary)
	remoteDraft := ag.RemoteRootDraft
	ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Key("n4-remote-root-box").Grow(1).Children(func() {
			kit.TextField(c, tok, remoteDraft, kit.TextFieldOpts{
				Placeholder: act.Translate("Enter workspace path (e.g. ~/Projects/app)"),
				Icon:        icons.Folder,
				Height:      32,
				OnChange: func(v string) {
					remoteDraft = v
					aAct.ChangeRemoteRoot(v)
				},
				OnSubmit: func() {
					if strings.TrimSpace(remoteDraft) != "" {
						aAct.AuthorizeRoot(remoteDraft)
					}
				},
			}).WidthPercent(100)
		})
		kit.PrimaryButton(c, tok, act.Translate("Authorize & Use"), kit.ButtonOpts{
			Key:          "remote-root-auth",
			Height:       32,
			Disabled:     strings.TrimSpace(remoteDraft) == "",
			ReduceMotion: reduceMotion,
		}, func() {
			aAct.AuthorizeRoot(remoteDraft)
		})
	})
}
