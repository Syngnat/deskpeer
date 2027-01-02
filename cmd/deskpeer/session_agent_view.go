package main

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func (cs *controllerSession) renderLegacyNonVideoStage(c *ui.Context, p palette) bool {
	if cs == nil {
		return false
	}
	if cs.isAgentMode() {
		cs.renderLegacyAgentStage(c, p)
		return true
	}
	if cs.isFileManagerOpen() {
		cs.renderLegacyFileManagerStage(c, p)
		return true
	}
	if cs.isHeadlessMode() || cs.isShellMode() {
		cs.renderLegacyTerminalStage(c, p)
		return true
	}
	return false
}

func (a *app) legacyConnectCTALabel() string {
	switch a.connectSessionKind {
	case 1:
		return "Connect AI Agent"
	case 2:
		return "Connect Remote Shell"
	case 3:
		return "Connect File Transfer"
	default:
		return "Connect Desktop"
	}
}

func (a *app) renderLegacyWorkbenchChannelsRow(c *ui.Context, p palette) {
	if a.connectSessionKind == 1 {
		tText(c, "AI Agent only — no screen sharing or free shell.").FontSize(10.5).TextColor(p.TextMuted).Shrink(0)
		return
	}
	if a.connectSessionKind == 2 {
		tText(c, "Remote Shell only — interactive command-line terminal, no screen video.").FontSize(10.5).TextColor(p.TextMuted).Shrink(0)
		return
	}
	if a.connectSessionKind == 3 {
		tText(c, "File Transfer only — dual-pane bidirectional browser, no screen video.").FontSize(10.5).TextColor(p.TextMuted).Shrink(0)
		return
	}
	tText(c, "Pre-connect Channels").FontSize(10.5).FontWeight(600).TextColor(p.TextMuted).Shrink(0)
	ui.Row(c).Gap(12).AlignItems(ui.Center).Shrink(0).Children(func() {
		prevInput := a.preConnectChannels.Input
		prevClip := a.preConnectChannels.Clipboard
		prevFiles := a.preConnectChannels.FileTransfer
		prevAudio := a.preConnectChannels.Audio
		tCheckbox(c, &a.preConnectChannels.Input, "Input")
		tCheckbox(c, &a.preConnectChannels.Clipboard, "Clipboard")
		tCheckbox(c, &a.preConnectChannels.FileTransfer, "Files")
		tCheckbox(c, &a.preConnectChannels.Audio, "Audio")
		if a.preConnectChannels.Input != prevInput || a.preConnectChannels.Audio != prevAudio ||
			a.preConnectChannels.Clipboard != prevClip || a.preConnectChannels.FileTransfer != prevFiles {
			a.localPrefs.DefaultChannels = a.preConnectChannels
			_ = saveLocalPrefs(a.localPrefs)
			if a.preConnectChannels.Clipboard != prevClip || a.preConnectChannels.FileTransfer != prevFiles {
				a.persistSettingsChange(func(next *client.AccountPreferences) {
					next.DefaultAllowClipboard = a.preConnectChannels.Clipboard
					next.DefaultAllowFiles = a.preConnectChannels.FileTransfer
				})
			}
		}
	})
}

func workbenchDockActionWidth() float32 {
	if strings.HasPrefix(strings.ToLower(appLocale()), "zh") {
		return 142
	}
	return 172
}

func (a *app) renderLegacyWorkbenchActionDock(c *ui.Context, p palette, device client.Device) {
	actionW := workbenchDockActionWidth()

	if !device.Online {
		ui.Row(c).WidthPercent(100).Height(34).Padding(0, 12).Gap(8).AlignItems(ui.Center).Background(p.SurfaceSubtle).Shrink(0).Children(func() {
			ui.Box(c).Width(6).Height(6).Radius(3).Background(p.TextMuted).Shrink(0)
			tText(c, "Device offline").FontSize(10.5).FontWeight(600).TextColor(p.TextMuted).SingleLine()
			ui.Box(c).Grow(1)
			if isRemoteControllableDevice(device) && strings.TrimSpace(device.MACAddress) != "" {
				secondaryButton(c, p, "Wake", playSVG, false, func() {
					a.wakeSingleDevice(device)
				}).Height(24).PaddingX(8)
			}
		})
		ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)
	}

	// Collapsible Advanced Connect Options (channels + P2P/TURN) — hidden by default so beginners
	// immediately focus on Mode + Connect Desktop without network/channel jargon.
	if a.workbenchOptionsOpen {
		ui.Row(c).WidthPercent(100).Height(38).Padding(0, 12).Gap(10).AlignItems(ui.Center).Background(p.SurfaceSubtle).Shrink(0).Children(func() {
			a.renderLegacyWorkbenchChannelsRow(c, p)
			ui.Box(c).Grow(1)
			if craftedSegmented(c, p, &a.transportMode, tr("Transport"), "P2P", "TURN") {
				a.setUserTransportMode(a.transportMode == 1)
			}
		})
		ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)
	}

	renderOptionsBtn := func() {
		optLabel := tr("Options")
		if a.transportMode == 1 {
			optLabel = tr("Options") + " · TURN"
		}
		optBG := p.FlatButtonBG
		optBorder := p.Border
		optFG := p.Text
		if a.workbenchOptionsOpen || a.transportMode == 1 {
			optBG = p.AccentSoft
			optBorder = p.AccentSoftBorder
			optFG = p.Accent
		}
		optBtn := ui.ButtonBase(c).
			Label(tr("Connect options")).
			Tooltip(tr("Channels & P2P / TURN transport")).
			Height(34).
			Padding(0, 10).
			Radius(7).
			Center().
			Shrink(0).
			Background(optBG).
			Border(1, optBorder)
		optBtn.Children(func() {
			ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.SVG(icons.Sliders)).Size(13, 13).TextColor(optFG)
				ui.Text(c, optLabel).FontSize(11.5).FontWeight(600).TextColor(optFG).SingleLine()
			})
		})
		if optBtn.Clicked() {
			a.workbenchOptionsOpen = !a.workbenchOptionsOpen
		}
	}

	renderPortForwardBtn := func() {
		if !isRemoteControllableDevice(device) || isMobilePlatform(device.Platform) || a.isLocalDevice(device) {
			return
		}
		activeCount := a.portForwardManagerIfCreated().activeRuleCountForDevice(device.ID)
		pfLabel := tr("Port forwarding")
		if activeCount > 0 {
			pfLabel = fmt.Sprintf("%s (%d)", pfLabel, activeCount)
		}
		bg := p.CardBG
		border := p.Border
		fg := p.Text
		if activeCount > 0 {
			bg = p.AccentSoft
			border = p.AccentSoftBorder
			fg = p.AccentOnSurface
		}
		pfBtn := ui.ButtonBase(c).
			Label(tr("Port forwarding")).
			Height(34).
			Padding(0, 10).
			Radius(7).
			Center().
			Shrink(0).
			Background(bg).
			Border(1, border)
		if pfBtn.Hovered() && activeCount == 0 {
			pfBtn.Background(p.SurfaceSubtle)
		}
		apply12TButtonMotion(c, pfBtn, false)
		pfBtn.Children(func() {
			ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.SVG(icons.PortForward)).Size(13, 13).TextColor(fg)
				ui.Text(c, pfLabel).FontSize(11.5).FontWeight(600).TextColor(fg).SingleLine()
			})
		})
		if pfBtn.Clicked() {
			a.openPortForwardModal(device)
		}
	}

	renderDetailsBtn := func() {
		secondaryButton(c, p, "Device details", serverSVG, false, func() {
			a.selected = device.ID
			a.selectNav(navFleet)
		}).Height(34).PaddingX(10).Shrink(0)
	}

	// Wide window (>=1240px): single clean 52px primary row.
	// Narrow window (<1240px, e.g. 1060px): tidy 2-row layout so all 4 mode tabs,
	// 1-click Port forwarding button, and primary CTA stay unclipped in ZH & EN (L-027).
	winW, _ := c.Size()
	if winW == 0 || winW >= 1240 {
		ui.Row(c).WidthPercent(100).Height(52).Padding(0, 12).Gap(8).AlignItems(ui.Center).Background(p.CardBG).Shrink(0).Children(func() {
			craftedSegmented(c, p, &a.connectSessionKind, tr("Session kind"), "Remote Desktop", "AI Agent", "Remote Shell", "File Transfer")
			ui.Box(c).Grow(1)
			renderOptionsBtn()
			renderPortForwardBtn()
			renderDetailsBtn()
			a.renderLegacyWorkbenchConnectControls(c, p, device, actionW)
		})
		return
	}

	ui.Row(c).WidthPercent(100).Height(44).Padding(0, 12).Gap(8).AlignItems(ui.Center).Background(p.CardBG).Shrink(0).Children(func() {
		craftedSegmented(c, p, &a.connectSessionKind, tr("Session kind"), "Remote Desktop", "AI Agent", "Remote Shell", "File Transfer")
		ui.Box(c).Grow(1)
		renderOptionsBtn()
	})
	ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)
	ui.Row(c).WidthPercent(100).Height(44).Padding(0, 12).Gap(8).AlignItems(ui.Center).Background(p.CardBG).Shrink(0).Children(func() {
		renderDetailsBtn()
		renderPortForwardBtn()
		ui.Box(c).Grow(1)
		a.renderLegacyWorkbenchConnectControls(c, p, device, actionW)
	})
}

func (a *app) renderLegacyWorkbenchConnectControls(c *ui.Context, p palette, device client.Device, width float32) {
	label := a.legacyConnectCTALabel()
	primaryButton(c, p, label, playSVG, a.busy || !device.Online, func() {
		a.connectWorkbenchDevice(device)
	}).Width(width).Height(36).PaddingX(10)
}

func (a *app) renderLegacyQuickConnectSessionControls(c *ui.Context, p palette, fp string) {
	ui.Column(c).WidthPercent(100).Gap(8).Children(func() {
		ui.Column(c).WidthPercent(100).Gap(5).Children(func() {
			tText(c, "Session kind").FontSize(10.5).FontWeight(700).TextColor(p.Text)
			craftedSegmentedFull(c, p, &a.quickConnectSessionKind, tr("Session kind"), "Remote Desktop", "AI Agent", "Remote Shell", "File Transfer")
		})
		if a.quickConnectSessionKind == 1 {
			ui.Row(c).WidthPercent(100).Padding(8, 10).Radius(8).Background(p.AccentSoft).Border(1, p.AccentSoftBorder).AlignItems(ui.Center).Gap(7).Children(func() {
				tText(c, "AI Agent only — no screen sharing or free shell.").FontSize(10.5).TextColor(p.Text).Grow(1)
			})
		} else if a.quickConnectSessionKind == 2 {
			ui.Row(c).WidthPercent(100).Padding(8, 10).Radius(8).Background(p.AccentSoft).Border(1, p.AccentSoftBorder).AlignItems(ui.Center).Gap(7).Children(func() {
				tText(c, "Remote Shell only — interactive command-line terminal, no screen video.").FontSize(10.5).TextColor(p.Text).Grow(1)
			})
		} else if a.quickConnectSessionKind == 3 {
			ui.Row(c).WidthPercent(100).Padding(8, 10).Radius(8).Background(p.AccentSoft).Border(1, p.AccentSoftBorder).AlignItems(ui.Center).Gap(7).Children(func() {
				tText(c, "File Transfer only — dual-pane bidirectional browser, no screen video.").FontSize(10.5).TextColor(p.Text).Grow(1)
			})
		} else {
			ui.Column(c).WidthPercent(100).Gap(5).Children(func() {
				tText(c, "Access level").FontSize(10.5).FontWeight(700).TextColor(p.Text)
				craftedSegmentedFull(c, p, &a.quickPermissionMode, tr("Access level"), "Full Control", "View only", "Files Only")
			})
		}
		ui.Row(c).WidthPercent(100).Padding(8, 10).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Gap(8).Children(func() {
			tText(c, "Handshake summary").FontSize(10.5).FontWeight(700).TextColor(p.TextMuted).Shrink(0)
			ui.Text(c, "X25519 · Ed25519").FontSize(10.5).FontWeight(650).TextColor(p.Success).Shrink(0)
			ui.Box(c).Grow(1)
			ui.Text(c, "FP: "+fp).FontSize(9.5).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
		})
	})

	connectLabel := "Request connection"
	if a.quickConnectSessionKind == 1 {
		connectLabel = "Connect AI Agent"
	} else if a.quickConnectSessionKind == 2 {
		connectLabel = "Connect Remote Shell"
	} else if a.quickConnectSessionKind == 3 {
		connectLabel = "Connect File Transfer"
	} else if a.quickConnectMode == 1 {
		connectLabel = "Connect without approval"
	}
	if a.busy {
		connectLabel = "Connecting…"
	}
	primaryButton(c, p, connectLabel, arrowRightSVG, a.busy, a.connectGuestCode).WidthPercent(100).Height(40)
}

func (cs *controllerSession) renderLegacyAgentStage(c *ui.Context, p palette) {
	st := cs.agentSnapshot()
	ui.Box(c).Fill().Background(p.CardBG).Children(func() {
		ui.Column(c).Fill().Padding(0).Gap(0).Children(func() {
			ui.Box(c).Key("legacy-agent-header").WidthPercent(100).Shrink(0).Children(func() {
				cs.renderLegacyAgentHeaderCard(c, p, st)
			})

			if st.CatalogLoaded && !legacyHasSelectableAgent(st.Agents) {
				ui.Row(c).Key("legacy-agent-unavail-banner").WidthPercent(100).Padding(8, 16).Gap(10).Background(p.WarningSoft).AlignItems(ui.Center).Shrink(0).Children(func() {
					ui.Icon(c, icons.SVG(icons.Alert)).Size(16, 16).TextColor(p.Warning)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						tText(c, "No enabled AI Agents available").FontSize(12).FontWeight(700).TextColor(p.Warning)
						ui.Text(c, legacyUnavailableAgentsSummary(st.Agents)).FontSize(12).TextColor(p.TextMuted)
					})
					legacyAgentIconButton(c, p, icons.Refresh, tr("Refresh"), agentBtnSubtle, false, 26, cs.refreshAgentCatalog)
				})
				ui.Box(c).WidthPercent(100).Height(1).Background(p.Border)
			}

			if st.CatalogLoaded && len(st.AllowedRoots) == 0 {
				emptyDesc := "Add a workspace directory from the sidebar or click below to select one."
				emptyBtn := tr("Select workspace")
				if st.CanManageRoots {
					emptyDesc = "Add a workspace directory from the sidebar or click below to add one on the remote host."
					emptyBtn = tr("Add workspace directory")
				}
				ui.Row(c).Key("legacy-agent-noroots-banner").WidthPercent(100).Padding(8, 16).Gap(10).Background(p.WarningSoft).AlignItems(ui.Center).Shrink(0).Children(func() {
					ui.Icon(c, icons.SVG(icons.Alert)).Size(16, 16).TextColor(p.Warning)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						tText(c, "No allowed directories on host").FontSize(12).FontWeight(700).TextColor(p.Warning)
						tText(c, emptyDesc).FontSize(12).TextColor(p.TextMuted)
					})
					legacyAgentIconButton(c, p, icons.Folder, emptyBtn, agentBtnSubtle, false, 26, cs.toggleAgentDirPicker)
				})
				ui.Box(c).WidthPercent(100).Height(1).Background(p.Border)
			}

			if st.ViewMode == 0 && !st.DirPickerOpen && !st.HistoryOpen {
				if ny, ok := uibridge.FirstBackgroundNeedsYou(st, tr); ok {
					ui.Row(c).Key("legacy-agent-bg-needs-you-"+ny.ConversationID).WidthPercent(100).Padding(8, 16).Gap(10).Background(p.WarningSoft).AlignItems(ui.Center).Shrink(0).Children(func() {
						ui.Icon(c, icons.SVG(icons.Bell)).Size(15, 15).TextColor(p.Warning)
						ui.Text(c, ny.BannerText).FontSize(12).FontWeight(600).TextColor(p.Warning).Grow(1).SingleLine().TruncateMiddle()
						legacyAgentIconButton(c, p, 0, tr("Switch"), agentBtnSolidAccent, false, 26, func() {
							cs.selectAgentHistoryFor(ny.AgentID, ny.ConversationID)
						})
					})
					ui.Box(c).WidthPercent(100).Height(1).Background(p.Border)
				}
			}

			if st.ErrorText != "" && !st.DirPickerOpen && !st.HistoryOpen {
				ui.Row(c).Key("legacy-agent-status-banner").WidthPercent(100).Padding(8, 16).Gap(8).Background(p.DangerSoft).AlignItems(ui.Center).Shrink(0).Children(func() {
					ui.Icon(c, icons.SVG(icons.ShieldAlert)).Size(16, 16).TextColor(p.Danger)
					ui.Text(c, st.ErrorText).FontSize(12).TextColor(p.Danger).Grow(1)
					legacyAgentIconOnlyButton(c, p, icons.Close, tr("Close"), false, false, 24, cs.dismissAgentError)
				})
				ui.Box(c).WidthPercent(100).Height(1).Background(p.Border)
			} else if (st.ViewMode == 1 && strings.TrimSpace(st.StatusBanner) != "" && !st.DirPickerOpen && !st.HistoryOpen) ||
				(st.ViewMode == 0 && uibridge.ShouldShowChatStatusBanner(st)) {
				ui.Row(c).Key("legacy-agent-status-banner").WidthPercent(100).Padding(6, 16).Gap(8).Background(p.SurfaceSubtle).AlignItems(ui.Center).Shrink(0).Children(func() {
					ui.Icon(c, icons.SVG(icons.Info)).Size(14, 14).TextColor(p.TextMuted)
					ui.Text(c, st.StatusBanner).FontSize(12).TextColor(p.TextMuted).Grow(1)
				})
				ui.Box(c).WidthPercent(100).Height(1).Background(p.Border)
			}

			if st.ViewMode == 1 {
				ui.Column(c).Key("legacy-agent-pty-stage").WidthPercent(100).Grow(1).MinHeight(0).Padding(10, 14, 12, 14).Gap(10).Background(p.OpaqueBG).Children(func() {
					cs.renderLegacyAgentPTYBody(c, p, st)
				})
			} else if st.SidebarOpen {
				chatReadyToDrop := legacyAgentReadyToSend(st)
				sbWidth := uibridge.ClampAgentSidebarWidth(st.SidebarWidth)
				c.Key("legacy-agent-split")
				sp := ui.Split(c, &sbWidth, func() {
					cs.renderLegacyAgentProjectSidebar(c, p, st)
				}, func() {
					mainPane := ui.Row(c).Key("legacy-agent-chat-main-pane").Fill().Background(p.CardBG)
					if chatReadyToDrop {
						if dropped := mainPane.DroppedFiles(); len(dropped) > 0 {
							cs.handleDroppedLocalPaths(dropped, "")
						}
					}
					mainPane.Children(func() {
						if len(st.Messages) > 0 {
							cs.renderLegacyAgentTimelineRail(c, p, st)
						}
						ui.Column(c).Grow(1).MinWidth(0).HeightPercent(100).Background(p.CardBG).Padding(8, 16, 12, 16).Gap(8).Children(func() {
							cs.renderLegacyAgentChatBody(c, p, st)
						})
						if st.OverviewOpen {
							cs.renderLegacyAgentOverviewPanel(c, p, st)
						}
					})
				}).WidthPercent(100).Grow(1).MinHeight(0).Background(p.CardBG).SplitReset(uibridge.DefaultAgentSidebarWidth)
				if sp.Changed() {
					cs.setAgentSidebarWidth(uibridge.ClampAgentSidebarWidth(sbWidth))
				}
			} else {
				chatReadyToDrop := legacyAgentReadyToSend(st)
				mainPane := ui.Row(c).Key("legacy-agent-chat-stage").WidthPercent(100).Grow(1).MinHeight(0).Background(p.CardBG)
				if chatReadyToDrop {
					if dropped := mainPane.DroppedFiles(); len(dropped) > 0 {
						cs.handleDroppedLocalPaths(dropped, "")
					}
				}
				mainPane.Children(func() {
					if len(st.Messages) > 0 {
						cs.renderLegacyAgentTimelineRail(c, p, st)
					}
					ui.Column(c).Grow(1).MinWidth(0).HeightPercent(100).Background(p.CardBG).Padding(8, 16, 12, 16).Gap(8).Children(func() {
						cs.renderLegacyAgentChatBody(c, p, st)
					})
					if st.OverviewOpen {
						cs.renderLegacyAgentOverviewPanel(c, p, st)
					}
				})
			}
		})

		cs.renderLegacyAgentCockpitPanels(c, p, st)
	})
}

func legacyAgentReadyToSend(st uibridge.AgentSessionState) bool {
	var activeOpt uibridge.AgentOption
	var hasOpt bool
	for _, opt := range st.Agents {
		if opt.ID == st.SelectedAgentID {
			activeOpt = opt
			hasOpt = true
			break
		}
	}
	return (!hasOpt || activeOpt.Selectable()) && st.SelectedAgentID != "" && st.CurrentCwd != ""
}

func legacySelectedAgentDisplayName(st uibridge.AgentSessionState) string {
	for _, opt := range st.Agents {
		if opt.ID == st.SelectedAgentID && strings.TrimSpace(opt.Name) != "" {
			return opt.Name
		}
	}
	return st.SelectedAgentID
}

func (cs *controllerSession) renderLegacyAgentDirPicker(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	agentName := legacySelectedAgentDisplayName(st)
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
		ui.Icon(c, icons.SVG(icons.Folder)).Size(16, 16).TextColor(p.Text)
		tText(c, "Select workspace directory").FontSize(15).FontWeight(700).TextColor(p.Text).Grow(1)
		if agentName != "" {
			pillBadge(c, p, agentName, badgeAccent)
		}
		legacyAgentIconOnlyButton(c, p, icons.Refresh, tr("Refresh"), false, false, 28, cs.refreshAgentCatalog)
		legacyAgentIconOnlyButton(c, p, icons.Close, tr("Close"), false, false, 28, cs.toggleAgentDirPicker)
	})
	if strings.TrimSpace(st.CurrentCwd) != "" {
		ui.Row(c).WidthPercent(100).Padding(6, 10).Gap(8).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Shrink(0).Children(func() {
			pillBadge(c, p, tr("Current workspace"), badgeSuccess)
			ui.Text(c, st.CurrentCwd).Font("monospace").FontSize(12).TextColor(p.Text).Grow(1).SingleLine().TruncateMiddle()
		})
	}
	wsQuery := st.WorkspaceQuery
	ui.Box(c).Key("legacy-ws-search-box").WidthPercent(100).Shrink(0).Children(func() {
		textInputField(c, p, &wsQuery, textInputOptions{
			Placeholder: "Search workspaces…",
			Height:      30,
			OnChange:    func() { cs.setAgentWorkspaceQuery(wsQuery) },
		}).WidthPercent(100)
	})
	if st.ErrorText != "" {
		ui.Text(c, st.ErrorText).FontSize(12).TextColor(p.Danger)
	} else if st.StatusBanner != "" {
		ui.Text(c, st.StatusBanner).FontSize(12).TextColor(p.TextMuted)
	}

	renderDiscoveredRow := func(ws uibridge.AgentDiscoveredWorkspaceOption) {
		shortName := nonEmptyString(uibridge.ShortPathLabel(ws.Path), ws.Path)
		ui.Row(c).Key("legacy-disc-"+ws.Path).WidthPercent(100).Padding(8, 10).Gap(8).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.SVG(icons.Folder)).Size(14, 14).TextColor(p.TextMuted)
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Row(c).WidthPercent(100).Gap(5).AlignItems(ui.Center).Children(func() {
					ui.Text(c, shortName).FontSize(12.5).FontWeight(600).TextColor(p.Text).SingleLine().TruncateMiddle()
					for _, aid := range ws.AgentIDs {
						tone := badgeNeutral
						if strings.EqualFold(aid, st.SelectedAgentID) {
							tone = badgeAccent
						}
						pillBadge(c, p, aid, tone)
					}
					if ws.SessionCount == 1 {
						tText(c, "1 session").FontSize(11.5).TextColor(p.TextMuted)
					} else if ws.SessionCount > 1 {
						ui.Text(c, trf("%d sessions", ws.SessionCount)).FontSize(11.5).TextColor(p.TextMuted)
					}
				})
				ui.Text(c, ws.Path).Font("monospace").FontSize(11.5).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
			})
			if ws.Allowed {
				selVar := agentBtnSubtle
				if ws.Path == st.CurrentCwd {
					selVar = agentBtnSolidAccent
				}
				legacyAgentIconButton(c, p, 0, tr("Select"), selVar, false, 24, func() { cs.selectAgentCwd(ws.Path) })
			} else if st.CanManageRoots {
				legacyAgentIconButton(c, p, icons.Plus, tr("Authorize & Use"), agentBtnSolidAccent, false, 24, func() { cs.authorizeAgentRoot(ws.Path) })
			} else {
				pillBadge(c, p, tr("Not allowed"), badgeNeutral)
			}
		})
	}

	ui.Scroll(c).Key("legacy-ws-scroll").WidthPercent(100).Grow(1).MinHeight(0).
		KeepScrollbars(true).ScrollbarStyle(p.scrollbarStyle(false)).
		Children(func() {
			ui.Column(c).WidthPercent(100).Gap(8).Children(func() {
				if len(st.DiscoveredWorkspaces) > 0 {
					matching, others := uibridge.SortAndFilterWorkspaces(st.DiscoveredWorkspaces, st.SelectedAgentID, st.WorkspaceQuery)
					if len(matching) == 0 && len(others) == 0 {
						tText(c, "No matching workspaces.").FontSize(12).TextColor(p.TextMuted)
					}
					if len(matching) > 0 {
						ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
							tText(c, "Discovered Agent Workspaces").FontSize(12).FontWeight(700).TextColor(p.Text)
							if agentName != "" {
								pillBadge(c, p, agentName, badgeAccent)
							}
						})
						for _, ws := range matching {
							renderDiscoveredRow(ws)
						}
					}
					if len(others) > 0 {
						ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)
						tText(c, "Other Agent Workspaces").FontSize(12).FontWeight(600).TextColor(p.TextMuted)
						for _, ws := range others {
							renderDiscoveredRow(ws)
						}
					}
					ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)
				}
				if len(st.AllowedRoots) == 0 {
					emptyDesc := "Add at least one workspace directory in DeskPeer Settings on the remote host."
					if st.CanManageRoots {
						emptyDesc = "Authorize a discovered workspace or add one in DeskPeer Settings on the remote host."
					}
					ui.Column(c).WidthPercent(100).Padding(10, 12).Gap(4).Radius(8).Background(p.WarningSoft).Border(1, p.WarningBorder).Children(func() {
						tText(c, "No allowed directories on host").FontSize(12).FontWeight(700).TextColor(p.Warning)
						tText(c, emptyDesc).FontSize(12).LineHeight(1.4).TextColor(p.TextMuted)
					})
				} else {
					tText(c, "Host drives & folders").FontSize(12).FontWeight(600).TextColor(p.TextMuted)
					needle := strings.ToLower(strings.TrimSpace(st.WorkspaceQuery))
					for _, root := range st.AllowedRoots {
						r := root
						if needle != "" && !strings.Contains(strings.ToLower(r), needle) {
							continue
						}
						selVar := agentBtnSubtle
						if r == st.CurrentCwd {
							selVar = agentBtnSolidAccent
						}
						ui.Row(c).Key("legacy-root-"+r).WidthPercent(100).Padding(8, 10).Gap(6).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
							ui.Text(c, r).Font("monospace").FontSize(12).TextColor(p.Text).Grow(1).SingleLine().TruncateMiddle()
							legacyAgentIconButton(c, p, 0, tr("Browse"), agentBtnGhost, false, 24, func() { cs.browseAgentSubdirs(r) })
							legacyAgentIconButton(c, p, 0, tr("Select"), selVar, false, 24, func() { cs.selectAgentCwd(r) })
						})
					}
					if strings.TrimSpace(st.BrowseDir) != "" {
						ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)
						ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Text(c, st.BrowseDir).Font("monospace").FontSize(12).TextColor(p.TextMuted).Grow(1).SingleLine().TruncateMiddle()
							if parent, ok := uibridge.ParentDirWithinRoots(st.BrowseDir, st.AllowedRoots); ok {
								legacyAgentIconButton(c, p, 0, tr("Up"), agentBtnSubtle, false, 24, func() { cs.browseAgentSubdirs(parent) })
							}
							useVar := agentBtnSubtle
							if st.BrowseDir == st.CurrentCwd {
								useVar = agentBtnSoftAccent
							}
							legacyAgentIconButton(c, p, 0, tr("Use this folder"), useVar, false, 24, func() { cs.selectAgentCwd(st.BrowseDir) })
						})
						for _, entry := range st.DirEntries {
							e := entry
							selVar := agentBtnSubtle
							if e.Path == st.CurrentCwd {
								selVar = agentBtnSolidAccent
							}
							ui.Row(c).Key("legacy-dir-"+e.Path).WidthPercent(100).Padding(5, 8).Gap(6).Radius(6).AlignItems(ui.Center).Children(func() {
								ui.Icon(c, icons.SVG(icons.Folder)).Size(13, 13).TextColor(p.TextMuted)
								ui.Text(c, e.Name).FontSize(12).TextColor(p.Text).Grow(1).SingleLine().TruncateMiddle()
								if e.HasChildren {
									legacyAgentIconButton(c, p, 0, tr("Open"), agentBtnGhost, false, 22, func() { cs.browseAgentSubdirs(e.Path) })
								}
								legacyAgentIconButton(c, p, 0, tr("Select"), selVar, false, 22, func() { cs.selectAgentCwd(e.Path) })
							})
						}
					}
				}
			})
		})
	if st.CanManageRoots {
		ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)
		tText(c, "Authorize a directory on the remote host").FontSize(12).FontWeight(600).TextColor(p.TextMuted)
		remoteDraft := st.RemoteRootDraft
		ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
			textInputField(c, p, &remoteDraft, textInputOptions{
				Placeholder: "Enter workspace path (e.g. ~/Projects/app)", Height: 30,
				OnChange: func() { cs.setAgentRemoteRootDraft(remoteDraft) },
				OnSubmit: func() {
					if strings.TrimSpace(remoteDraft) != "" {
						cs.authorizeAgentRoot(remoteDraft)
					}
				},
			}).Grow(1)
			legacyAgentIconButton(c, p, icons.Plus, tr("Authorize & Use"), agentBtnSolidAccent, strings.TrimSpace(remoteDraft) == "", 30, func() {
				cs.authorizeAgentRoot(remoteDraft)
			})
		})
	}
}

func (cs *controllerSession) renderLegacyAgentHistory(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	agentName := legacySelectedAgentDisplayName(st)
	allWorkspaces := st.HistoryScope == 1 || strings.TrimSpace(st.CurrentCwd) == ""
	filtered := uibridge.FilterAgentHistory(
		st.RecentSessions,
		st.SelectedAgentID,
		st.CurrentCwd,
		allWorkspaces,
		st.HistoryOrigin,
		st.HistoryQuery,
		st.ArchiveFilter,
	)
	archiveStats := uibridge.FilterAgentHistory(
		st.RecentSessions,
		st.SelectedAgentID,
		st.CurrentCwd,
		true,
		"",
		"",
		st.ArchiveFilter,
	)

	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
		ui.Icon(c, icons.SVG(icons.Clock)).Size(16, 16).TextColor(p.Text)
		tText(c, "Recent sessions").FontSize(15).FontWeight(700).TextColor(p.Text)
		if agentName != "" {
			pillBadge(c, p, agentName, badgeAccent)
		}
		ui.Box(c).Grow(1)
		legacyAgentIconButton(c, p, icons.Plus, tr("New Chat"), agentBtnSubtle, false, 26, cs.startNewAgentChat)
		legacyAgentIconOnlyButton(c, p, icons.Close, tr("Close"), false, false, 28, cs.toggleAgentHistory)
	})

	if strings.TrimSpace(st.CurrentCwd) != "" {
		scopeIdx := st.HistoryScope
		curLbl := fmt.Sprintf("%s (%d)", tr("Current workspace"), filtered.WorkspaceCount)
		allLbl := fmt.Sprintf("%s (%d)", tr("All workspaces"), filtered.AllCount)
		if craftedSegmentedFull(c, p, &scopeIdx, tr("Workspace scope"), curLbl, allLbl) {
			cs.setAgentHistoryScope(scopeIdx)
		}
	}

	if archiveStats.ArchivedCount > 0 || uibridge.NormalizeAgentArchiveFilter(st.ArchiveFilter) != "active" {
		renderLegacyAgentHistoryArchiveFilter(c, p, st, filtered, cs)
	}

	showOriginFilters := strings.EqualFold(st.SelectedAgentID, "agy") || filtered.ClientCount > 0
	if showOriginFilters {
		ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
			for _, item := range []struct{ val, label string }{
				{"", tr("All")},
				{"cli", fmt.Sprintf("CLI (%d)", filtered.CLICount)},
				{"client", fmt.Sprintf("%s (%d)", tr("Client"), filtered.ClientCount)},
			} {
				v := item.val
				variant := agentBtnSubtle
				if strings.EqualFold(st.HistoryOrigin, v) {
					variant = agentBtnSolidAccent
				}
				legacyAgentIconButton(c, p, 0, item.label, variant, false, 24, func() { cs.setAgentHistoryOrigin(v) })
			}
		})
	}

	q := st.HistoryQuery
	ui.Box(c).Key("legacy-hist-search-box").WidthPercent(100).Shrink(0).Children(func() {
		textInputField(c, p, &q, textInputOptions{
			Placeholder: "Search sessions…",
			Height:      28,
			OnChange:    func() { cs.setAgentHistoryQuery(q) },
		}).WidthPercent(100)
	})

	if st.ErrorText != "" {
		ui.Text(c, st.ErrorText).FontSize(12).TextColor(p.Danger)
	} else if st.StatusBanner != "" {
		ui.Text(c, st.StatusBanner).FontSize(12).TextColor(p.TextMuted)
	}

	ui.Scroll(c).Key("legacy-hist-scroll").WidthPercent(100).Grow(1).MinHeight(0).
		KeepScrollbars(true).ScrollbarStyle(p.scrollbarStyle(false)).
		Children(func() {
			ui.Column(c).WidthPercent(100).Gap(8).Children(func() {
				if len(filtered.Items) == 0 {
					if st.HistoryScope == 0 && strings.TrimSpace(st.CurrentCwd) != "" && filtered.WorkspaceCount == 0 && filtered.AllCount > 0 {
						msg := tr("No sessions in the current workspace yet.")
						if agentName != "" {
							msg = trf("No %s sessions in the current workspace yet.", agentName)
						}
						ui.Text(c, msg).FontSize(12.5).TextColor(p.TextMuted)
						legacyAgentIconButton(c, p, 0, fmt.Sprintf("%s (%d)", tr("Show all workspaces"), filtered.AllCount), agentBtnSolidAccent, false, 28, func() {
							cs.setAgentHistoryScope(1)
						})
						return
					}
					if st.HistoryOrigin != "" || strings.TrimSpace(st.HistoryQuery) != "" || uibridge.NormalizeAgentArchiveFilter(st.ArchiveFilter) != "active" {
						tText(c, "No matching sessions.").FontSize(12.5).TextColor(p.TextMuted)
						legacyAgentIconButton(c, p, 0, tr("Reset filters"), agentBtnSubtle, false, 26, func() {
							cs.setAgentHistoryOrigin("")
							cs.setAgentArchiveFilter("active")
							cs.setAgentHistoryQuery("")
							cs.updateSessionUI(func() {})
						})
						return
					}
					tText(c, "No recent AI Agent conversations on this host yet.").FontSize(13).TextColor(p.TextMuted)
					return
				}
				for _, item := range filtered.Items {
					h := item
					title := uibridge.FormatAgentSessionTitle(h.Title, h.ConversationID, tr)
					liveStatus := h.LiveStatus
					if liveStatus == "" && st.ConversationStatuses != nil {
						liveStatus = st.ConversationStatuses[h.ConversationID]
					}
					active := h.ConversationID == st.ConversationID && (h.AgentID == "" || st.SelectedAgentID == "" || h.AgentID == st.SelectedAgentID)
					resVar := agentBtnSubtle
					if active {
						resVar = agentBtnSolidAccent
					}
					origin := uibridge.NormalizeHistoryOrigin(h.Origin, h.Source)
					originLbl := uibridge.HistoryOriginBadgeLabel(h.Origin, h.Source, tr)
					originTone := badgeNeutral
					if origin == "cli" {
						originTone = badgeAccent
					} else if origin == "client" {
						originTone = badgeSuccess
					}
					meta := uibridge.ShortPathLabel(h.Cwd)
					if h.UpdatedLabel != "" {
						if meta != "" {
							meta += " · " + h.UpdatedLabel
						} else {
							meta = h.UpdatedLabel
						}
					}
					effAgentID := nonEmptyString(h.AgentID, st.SelectedAgentID)
					ui.Row(c).Key("legacy-hist-"+effAgentID+"-"+h.ConversationID).WidthPercent(100).Padding(8, 10).Gap(8).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
						ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
							ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
								ui.Text(c, title).FontSize(12.5).FontWeight(600).TextColor(p.Text).Grow(1).SingleLine().TruncateMiddle()
								switch liveStatus {
								case "awaiting_approval":
									pillBadge(c, p, tr("Needs Approval"), badgeWarning)
								case "awaiting_input":
									pillBadge(c, p, tr("Needs Input"), badgeWarning)
								case "running":
									pillBadge(c, p, tr("Running"), badgeAccent)
								case "unread_done":
									pillBadge(c, p, tr("Completed"), badgeSuccess)
								}
								if h.Pinned {
									pillBadge(c, p, tr("Pinned"), badgeAccent)
								}
								if h.Archived {
									pillBadge(c, p, tr("Archived"), badgeNeutral)
								}
								pillBadge(c, p, originLbl, originTone)
							})
							if meta != "" {
								ui.Text(c, meta).FontSize(11).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
							}
						})
						pinIcon := icons.Star
						pinLbl := tr("Pin session")
						if h.Pinned {
							pinIcon = icons.StarFilled
							pinLbl = tr("Unpin session")
						}
						legacyAgentIconOnlyButton(c, p, pinIcon, pinLbl, h.Pinned, false, 24, func() {
							nextPin := !h.Pinned
							cs.sendSessionMetaUpdate(effAgentID, h.ConversationID, &nextPin, nil, "")
						})
						delArmed := uibridge.ConfirmKeyDeleteSession(effAgentID, h.ConversationID) == st.Cockpit.ArmedConfirmKey
						delLbl := tr("Delete")
						if delArmed {
							delLbl = tr("Click again to confirm")
						}
						legacyAgentIconOnlyButton(c, p, icons.Trash, delLbl, delArmed, false, 24, func() {
							cs.confirmOrDeleteAgentSession(effAgentID, h.ConversationID)
						})
						legacyAgentIconButton(c, p, 0, tr("Resume"), resVar, false, 24, func() {
							cs.selectAgentHistoryFor(effAgentID, h.ConversationID)
						})
					})
				}
			})
		})
}

func (cs *controllerSession) renderLegacyAgentChatBody(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	cs.renderLegacyAgentCrewInspectBanner(c, p, st)
	if st.ScrollToMessageID == "" && st.ChatForceToBottom {
		uibridge.ApplyAutoScroll(st.ChatScroll, false, true)
	}
	scrollWrap := ui.Box(c).Key("legacy-agent-chat-scroll-wrap").WidthPercent(100).Grow(1).MinHeight(0)
	scrollWrap.Children(func() {
		chatScroll := ui.Scroll(c).Key("legacy-agent-chat-scroll").Fill().
			KeepScrollbars(true).ScrollbarStyle(p.scrollbarStyle(false))
		if st.ChatScroll != nil {
			chatScroll.TrackScroll(st.ChatScroll)
		}
		chatScroll.Children(func() {
			ui.Column(c).WidthPercent(100).AlignItems(ui.Center).Padding(8, 14, 18, 6).Children(func() {
				ui.Column(c).Width(780).MaxWidthPercent(100).Gap(16).Children(func() {
					for idx, msg := range st.Messages {
						m := msg
						if m.Role == "user" {
							topPad := float32(0)
							if idx > 0 {
								topPad = 10
							}
							row := ui.Row(c).Key("legacy-msg-"+m.ID).WidthPercent(100).Padding(topPad, 0, 0, 0).Justify(ui.End)
							if st.ScrollToMessageID != "" && st.ScrollToMessageID == m.ID {
								row.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
							}
							row.Children(func() {
								ui.Column(c).MaxWidthPercent(74).Padding(10, 14).Gap(6).Radius(14).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
									if len(m.Attachments) > 0 {
										ui.Row(c).WidthPercent(100).Gap(8).Wrap().Children(func() {
											for _, item := range m.Attachments {
												att := item
												if att.IsImage {
													if bmp := uibridge.DecodeCachedImageBitmap(att.ID, att.PreviewData); bmp != nil {
														btn := ui.ButtonBase(c).
															Key("legacy-uimg-"+att.ID).
															Label(att.Name).
															Tooltip(tr("Preview")+" · "+att.Name).
															Radius(10).
															Background(p.AccentBottom).
															Border(1, p.AccentSoftBorder).
															Clip()
														btn.Children(func() {
															ui.Column(c).Width(176).Gap(0).Children(func() {
																ui.Box(c).Width(176).Height(104).Background(p.CardBG).Center().Clip().Children(func() {
																	ui.Image(c, bmp).Width(176).Height(104).Fit(ui.Cover)
																})
																ui.Row(c).Width(176).Padding(4, 8).Gap(5).AlignItems(ui.Center).Children(func() {
																	ui.Icon(c, icons.SVG(icons.FileImage)).Size(12, 12).TextColor(p.AccentText)
																	ui.Text(c, att.Name).FontSize(12).TextColor(p.AccentText).Grow(1).SingleLine().TruncateMiddle()
																})
															})
														})
														if btn.Clicked() {
															cs.openArtifactPreview(att.ID)
														}
														continue
													}
												}
												ic := icons.File
												if att.IsImage {
													ic = icons.FileImage
												}
												btn := ui.ButtonBase(c).
													Key("legacy-uatt-"+att.ID).
													Label(att.Name).
													Padding(4, 9).
													Gap(5).
													Radius(999).
													Background(p.AccentBottom).
													Border(1, p.AccentSoftBorder).
													AlignItems(ui.Center)
												btn.Children(func() {
													ui.Icon(c, icons.SVG(ic)).Size(12, 12).TextColor(p.AccentText)
													ui.Text(c, att.Name).FontSize(12).TextColor(p.AccentText).SingleLine().TruncateMiddle().MaxWidth(200)
												})
												if btn.Clicked() && att.IsImage {
													cs.openArtifactPreview(att.ID)
												}
											}
										})
									}
									if strings.TrimSpace(m.Text) != "" {
										ui.Text(c, m.Text).FontSize(13).LineHeight(1.5).TextColor(p.Text).Selectable()
									}
								})
							})
							continue
						}
						cs.renderLegacyAssistantMessage(c, p, st, m)
					}
					cs.renderLegacyAgentCrewDock(c, p, st)
				})
			})
		})
		if !st.ChatAutoFollow && st.ChatScroll != nil && st.ChatScroll.MaxY > 48 {
			hasNew := st.ChatHasNewOutput || st.Running || st.ExternalInProgress
			lbl := tr("↓ Scroll to bottom")
			variant := agentBtnSubtle
			if hasNew {
				lbl = tr("↓ New output")
				variant = agentBtnSolidAccent
			}
			ui.Row(c).Key("legacy-agent-scroll-bottom-overlay").
				Absolute().Left(0).Right(0).Bottom(10).Justify(ui.Center).PassThrough().
				Children(func() {
					legacyAgentIconButton(c, p, 0, lbl, variant, false, 28, cs.scrollAgentChatToBottom).Radius(999)
				})
		}
	})

	// Unified elevated Composer Dock Card (centered to match chat column)
	var activeOpt uibridge.AgentOption
	var hasOpt bool
	for _, opt := range st.Agents {
		if opt.ID == st.SelectedAgentID {
			activeOpt = opt
			hasOpt = true
			break
		}
	}
	agentReadyToSend := (!hasOpt || activeOpt.Selectable()) && st.SelectedAgentID != "" && st.CurrentCwd != ""
	svc := c.Services()
	if agentReadyToSend && !st.DirPickerOpen && !st.HistoryOpen && !st.ModelPickerOpen && !st.EffortPickerOpen && !st.Cockpit.HostFilePicker.Open {
		c.OnShortcut(ui.Cmd, ui.KeyV, func() {
			_ = uibridge.TryPasteAgentClipboardMedia(svc, cs.attachAgentClipboardImageBytes, cs.attachAgentLocalFiles)
		})
	}
	var hasReadyAtt, hasBlockingAtt bool
	for _, att := range st.PendingAttachments {
		if att.Uploading || strings.TrimSpace(att.ErrorText) != "" || !att.Ready {
			hasBlockingAtt = true
			continue
		}
		hasReadyAtt = true
	}

	composerRoot := ui.Column(c).Key("legacy-agent-composer-root").WidthPercent(100).AlignItems(ui.Center).Shrink(0)
	composerRoot.Children(func() {
		ui.Column(c).Width(920).MaxWidthPercent(100).Padding(10, 14, 10, 14).Gap(8).Radius(14).
			Background(p.CardBG).Border(1, p.BorderStrong).Shadow(0, 4, 16, 0, p.CardShadow).Children(func() {
			cs.renderLegacyAgentComposerExtras(c, p, st)
			if st.ExternalInProgress && !st.Running {
				canSendNow := (strings.TrimSpace(st.Draft) != "" || hasReadyAtt) && !hasBlockingAtt && agentReadyToSend
				ui.Row(c).Key("legacy-agent-external-live-bar").WidthPercent(100).Padding(6, 10).Gap(8).Radius(8).
					Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Shrink(0).Children(func() {
					ui.Box(c).Width(7).Height(7).Radius(4).Background(p.Accent).Shrink(0)
					ui.Text(c, tr("External CLI is running — Send queues until current turn finishes")).
						FontSize(12).FontWeight(500).TextColor(p.TextMuted).Grow(1).SingleLine().TruncateMiddle()
					legacyAgentIconButton(c, p, icons.ArrowRight, tr("Send Now"), agentBtnSubtle, !canSendNow, 24, cs.sendAgentPromptNow)
				})
			}
			cs.renderLegacyAgentQueueStrip(c, p, st)
			cs.renderLegacyAgentModelEffortPanels(c, p, st, activeOpt, hasOpt)
			cs.renderLegacyAgentCrewPoolPanel(c, p, st)
			if len(st.PendingAttachments) > 0 {
				stripH := float32(34)
				for _, att := range st.PendingAttachments {
					if att.IsImage && len(att.PreviewData) > 0 {
						stripH = 54
						break
					}
				}
				ui.ScrollHorizontal(c).Key("legacy-agent-att-strip").WidthPercent(100).Height(stripH).Scrollbars(false).Shrink(0).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Height(stripH).Children(func() {
						for _, item := range st.PendingAttachments {
							att := item
							lbl := att.Name
							fg := p.Text
							if att.Uploading {
								lbl = fmt.Sprintf("%s · %d%%", att.Name, int(att.Progress*100))
								fg = p.TextMuted
							} else if att.ErrorText != "" {
								lbl = att.Name + " · " + tr("Failed")
								fg = p.Danger
							}
							var thumb *ui.Bitmap
							if att.IsImage {
								thumb = uibridge.DecodeCachedImageBitmap(att.ID, att.PreviewData)
							}
							if thumb != nil {
								ui.Row(c).Key("legacy-patt-"+att.ID).Height(48).Padding(4, 6, 4, 4).Gap(8).Radius(10).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Shrink(0).Children(func() {
									prevBtn := ui.ButtonBase(c).Label(tr("Preview") + " " + att.Name).Tooltip(tr("Preview") + " · " + att.Name).Width(40).Height(40).Radius(7).Clip().Background(p.CardBG)
									prevBtn.Children(func() {
										ui.Image(c, thumb).Width(40).Height(40).Fit(ui.Cover)
									})
									if prevBtn.Clicked() {
										cs.openArtifactPreview(att.ID)
									}
									ui.Text(c, lbl).FontSize(12).TextColor(fg).SingleLine().TruncateMiddle().MaxWidth(170)
									if att.ErrorText != "" && att.CanRetry {
										legacyAgentIconOnlyButton(c, p, icons.Refresh, tr("Retry attachment"), false, false, 20, func() { cs.retryAgentAttachment(att.ID) })
									}
									legacyAgentIconOnlyButton(c, p, icons.Close, tr("Remove attachment"), false, false, 20, func() { cs.removeAgentAttachment(att.ID) })
								})
								continue
							}
							ic := icons.File
							if att.IsImage {
								ic = icons.FileImage
							}
							ui.Row(c).Key("legacy-patt-"+att.ID).Height(28).Padding(0, 6, 0, 10).Gap(5).Radius(999).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Shrink(0).Children(func() {
								ui.Icon(c, icons.SVG(ic)).Size(12, 12).TextColor(fg)
								ui.Text(c, lbl).FontSize(12).TextColor(fg).SingleLine().TruncateMiddle().MaxWidth(190)
								if att.ErrorText != "" && att.CanRetry {
									legacyAgentIconOnlyButton(c, p, icons.Refresh, tr("Retry attachment"), false, false, 18, func() { cs.retryAgentAttachment(att.ID) })
								}
								legacyAgentIconOnlyButton(c, p, icons.Close, tr("Remove attachment"), false, false, 18, func() { cs.removeAgentAttachment(att.ID) })
							})
						}
					})
				})
			}

			draft := st.Draft
			syncPending := st.ComposerSyncPending
			if cs.agent != nil {
				cs.agent.mu.Lock()
				if cs.agent.composerSyncPending {
					draft = cs.agent.draft
					syncPending = true
					cs.agent.composerSyncPending = false
					cs.agent.composerFocusPending = false
				}
				cs.agent.mu.Unlock()
			}
			ui.Box(c).Key("legacy-agent-composer-box").WidthPercent(100).
				ObserveInput(cs.observeAgentComposerInput).
				Children(func() {
					ta := ui.TextAreaBase(c, &draft).
						Label(tr("Prompt")).
						Placeholder(tr("Ask the remote AI Agent… (/ for commands, @ for files)")).
						Lines(2, 5).
						WidthPercent(100).
						FocusRing(false).
						FontSize(13).
						TextColor(p.Text).
						PlaceholderColor(p.TextMuted).
						OnPaste(func(string) bool {
							if !agentReadyToSend {
								return false
							}
							return uibridge.TryPasteAgentClipboardMedia(svc, cs.attachAgentClipboardImageBytes, cs.attachAgentLocalFiles)
						}).
						OnTextKey(func(k ui.TextKey) bool {
							return cs.handleLegacyAgentComposerTextKey(k, st, agentReadyToSend, hasReadyAtt, hasBlockingAtt)
						})
					if st.ComposerHandle != nil {
						ta.Bind(st.ComposerHandle)
					}
					if syncPending {
						ta.ReplaceText(0, math.MaxInt, draft)
						ta.Focus(ui.FocusOptions{PreventScroll: true})
						end := utf8.RuneCountInString(draft)
						ta.SetTextSelection(end, end)
					} else if st.ComposerFocusRequested {
						ta.Focus(ui.FocusOptions{PreventScroll: true})
						end := utf8.RuneCountInString(draft)
						ta.SetTextSelection(end, end)
					} else if ta.Changed() {
						cs.setAgentDraft(draft)
					}
				})

			ui.Box(c).Key("legacy-agent-composer-divider").Height(1).WidthPercent(100).Background(p.Border)

			ui.Row(c).Key("legacy-agent-composer-actions").WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
				peekLbl := tr("Peek Host")
				if st.Cockpit.SnapshotLoading {
					peekLbl = tr("Capturing…")
				}
				cs.renderLegacyAgentAttachMenuButton(c, p, !agentReadyToSend)
				legacyAgentIconOnlyButton(c, p, icons.Camera, peekLbl, false, st.Cockpit.SnapshotLoading || !st.Ready, 26, cs.captureHostSnapshot)
				cs.renderLegacyAgentWorktreeToggle(c, p, st)
				cs.renderLegacyAgentCrewComposerChip(c, p, st)
				if hasOpt && (st.SelectedAgentID != "" || len(activeOpt.Modes) > 0) {
					ui.Box(c).Width(1).Height(16).Background(p.Border)
					cs.renderLegacyAgentModelEffortChips(c, p, st, activeOpt, hasOpt, 26, true)
					activeMode := st.SelectedMode
					if activeMode == "" && len(activeOpt.Modes) > 0 {
						activeMode = activeOpt.Modes[0]
					}
					activeTier := uibridge.NormalizeAgentModeTier(activeMode)
					modeLbl := uibridge.FormatAgentModeLabel(activeTier, tr)
					modeDisabled := !activeOpt.Selectable() || st.Running
					modeTip := tr("Agent mode")
					if st.Running {
						modeTip = tr("Available after current turn finishes")
					}
					modeBtn := ui.ButtonBase(c).
						Key("legacy-agent-mode-menu").
						Label(tr("Agent mode")+": "+modeLbl).
						Tooltip(modeTip).
						Height(26).Padding(0, 9).Gap(4).Radius(999).
						Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Shrink(0).
						Disabled(modeDisabled)
					if modeDisabled {
						modeBtn.Opacity(0.45)
					} else if modeBtn.Hovered() {
						modeBtn.Background(p.SurfaceHover)
					}
					lblColor := p.Text
					chevColor := p.TextMuted
					if activeTier == uibridge.AgentModeFullAccess {
						lblColor = p.Warning
						chevColor = p.Warning
					}
					modeBtn.Children(func() {
						ui.Text(c, modeLbl).FontSize(12).FontWeight(600).TextColor(lblColor).SingleLine()
						ui.Icon(c, icons.SVG(icons.ChevronDown)).Size(12, 12).TextColor(chevColor).Shrink(0)
					})
					modeOptions := uibridge.AgentPermissionModeOptions(tr)
					modeBtn.PopoverMenuButton(func(m *ui.Menu) {
						for _, item := range modeOptions {
							entry := item
							selected := activeTier == entry.ID
							wireVal := uibridge.ResolveAgentModeWireValue(entry.ID, activeOpt.Modes)
							mi := m.Item(entry.Title).Subtitle(entry.Description).Content(func(x ui.MenuItemContent) {
								titleColor := x.Text
								descColor := x.Muted
								checkColor := x.Text
								if entry.Dangerous && !x.Highlighted {
									titleColor = p.Warning
									descColor = p.Warning
									checkColor = p.Warning
								}
								ui.Row(x.Context).WidthPercent(100).AlignItems(ui.Center).Gap(12).Children(func() {
									ui.Column(x.Context).Grow(1).Gap(2).Children(func() {
										ui.Text(x.Context, entry.Title).FontSize(13).FontWeight(500).TextColor(titleColor)
										ui.Text(x.Context, entry.Description).FontSize(12).TextColor(descColor)
									})
									if selected {
										ui.Icon(x.Context, icons.SVG(icons.Check)).Size(14, 14).TextColor(checkColor).Shrink(0)
									}
								})
							})
							if mi.Chosen() {
								cs.selectAgentMode(wireVal)
							}
						}
					}, ui.PopoverMenuButtonOptions{
						At:   ui.AnchorTopStart,
						Self: ui.AnchorBottomStart,
						Panel: func(panel ui.Element) {
							panel.Padding(6, 6).Radius(12).MinWidth(320)
						},
						Item: func(item ui.Element) {
							item.Padding(8, 12).Radius(8)
						},
					})
				}
				ui.Box(c).Grow(1).MinWidth(6)
				ui.Text(c, tr("Enter to send · Shift+Enter for new line")).
					FontSize(11).TextColor(p.TextMuted).SingleLine().Shrink(1)

				if st.Running {
					uAct := cs.upgradeActions12T()
					if (strings.TrimSpace(draft) != "" || hasReadyAtt) && !hasBlockingAtt {
						legacyAgentIconButton(c, p, icons.Plus, tr("Queue"), agentBtnSubtle, false, 28, func() {
							if uAct.EnqueuePrompt != nil {
								uAct.EnqueuePrompt(draft)
							}
						})
						legacyAgentIconButton(c, p, icons.ArrowRight, tr("Steer"), agentBtnSoftAccent, false, 28, func() {
							if uAct.SteerPrompt != nil {
								uAct.SteerPrompt(draft)
							}
						})
					}
					legacyAgentIconButton(c, p, icons.Close, tr("Stop"), agentBtnDanger, false, 28, cs.cancelAgentRun)
				} else {
					disabled := (strings.TrimSpace(draft) == "" && !hasReadyAtt) || hasBlockingAtt || !agentReadyToSend
					legacyAgentIconButton(c, p, icons.ArrowRight, tr("Send"), agentBtnSolidAccent, disabled, 28, cs.sendAgentPrompt)
				}
			})
		})
	})
}

func (cs *controllerSession) renderLegacyAssistantMessage(c *ui.Context, p palette, st uibridge.AgentSessionState, m uibridge.AgentChatMessageState) {
	row := ui.Column(c).Key("legacy-msg-"+m.ID).WidthPercent(100).Padding(2, 2).Gap(10)
	if st.ScrollToMessageID != "" && st.ScrollToMessageID == m.ID {
		row.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
	}
	row.Children(func() {
		if m.Streaming || m.ErrorText != "" || m.Cancelled {
			ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
				if m.Streaming {
					pillBadge(c, p, tr("Streaming…"), badgeAccent)
				} else if m.ErrorText != "" {
					pillBadge(c, p, tr("Failed"), badgeDanger)
				} else if m.Cancelled {
					pillBadge(c, p, tr("Stopped"), badgeNeutral)
				}
			})
		}
		for itemIdx, item := range uibridge.BuildAgentMessageTimeline(m) {
			switch item.Kind {
			case "thinking":
				blockKey := nonEmptyString(item.BlockKey, nonEmptyString(item.GroupKey, m.ID+":think:1"))
				expanded, showLiveThinking := uibridge.ResolveTimelineThinkingState(m, item)
				chev := icons.ChevronRight
				if expanded {
					chev = icons.ChevronDown
				}
				ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
					btn := ui.ButtonBase(c).
						Key("legacy-think-btn-"+blockKey).
						Label(tr("Thinking")).
						Padding(3, 6, 3, 2).
						Gap(5).
						Radius(6).
						AlignItems(ui.Center)
					if btn.Hovered() {
						btn.Background(p.SurfaceHover)
					}
					btn.Children(func() {
						if m.Streaming && item.StreamingPhase {
							ui.Box(c).Width(6).Height(6).Radius(3).Background(p.Accent).Shrink(0)
						}
						ui.Text(c, tr("Thinking")).FontSize(12).FontWeight(500).TextColor(p.TextMuted)
						ui.Icon(c, icons.SVG(chev)).Size(12, 12).TextColor(p.TextMuted)
					})
					if btn.Clicked() {
						cs.toggleAgentTimelineGroup(m.ID, blockKey)
					}
				})
				if expanded {
					ui.Column(c).WidthPercent(100).Padding(4, 4, 8, 16).Gap(8).Children(func() {
						for _, para := range uibridge.SplitThinkingParagraphs(item.Text) {
							ui.Text(c, para).FontSize(12.5).LineHeight(1.55).TextColor(p.TextMuted).Selectable()
						}
					})
				} else if showLiveThinking {
					if preview := uibridge.LiveThinkingPreview(item.Text, 5, 420); preview != "" {
						ui.Column(c).Key("legacy-think-live-"+blockKey).WidthPercent(100).Padding(6, 10).Radius(8).
							Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
							ui.Text(c, preview).FontSize(12).LineHeight(1.5).TextColor(p.TextMuted).Selectable()
						})
					}
				}
			case "tool_group":
				cs.renderLegacyTimelineToolGroup(c, p, st.CurrentCwd, m, item)
			case "text":
				cs.renderLegacyAgentMarkdownBodyCached(c, p, fmt.Sprintf("%s:%d", m.ID, itemIdx), item.Text)
			case "approval":
				if item.Approval != nil {
					cs.renderLegacyAgentSingleApprovalCard(c, p, *item.Approval)
				}
			case "resolved_approvals":
				cs.renderLegacyAgentResolvedApprovalGroup(c, p, m, item.GroupKey, item.ResolvedApprovals)
			case "question":
				if item.Question != nil {
					cs.renderLegacyAgentSingleQuestionCard(c, p, *item.Question)
				}
			}
		}
		cs.renderLegacyAgentMessageExtras(c, p, st.CurrentCwd, st.Cockpit.ArmedConfirmKey, m)
		if m.Streaming {
			activity := uibridge.FormatAgentLiveActivity(m, tr)
			elapsed := uibridge.FormatAgentLiveTimer(m.ElapsedMs)
			ui.Row(c).Key("legacy-live-activity-"+m.ID).WidthPercent(100).Padding(6, 10).Gap(8).
				Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Width(7).Height(7).Radius(4).Background(p.Accent).Shrink(0)
				ui.Text(c, activity).FontSize(12).FontWeight(500).TextColor(p.Text).Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
				ui.Text(c, elapsed).Font("monospace").FontSize(11.5).TextColor(p.TextMuted).SingleLine().Shrink(0)
			})
		} else if strings.TrimSpace(m.StatusText) != "" && !m.Cancelled {
			ui.Text(c, m.StatusText).FontSize(12).TextColor(p.TextMuted)
		} else if !m.Streaming && strings.TrimSpace(m.Text) == "" && len(m.Tools) == 0 && strings.TrimSpace(m.ErrorText) == "" && !m.Cancelled && !uibridge.HasInteractivePrompt(m) && len(m.Artifacts) == 0 {
			cs.renderLegacyAgentEmptyReplyNotice(c, p, st, m)
		}
		if m.ErrorText != "" {
			ui.Column(c).WidthPercent(100).Padding(10, 12).Gap(8).Radius(8).Background(p.DangerSoft).Border(1, p.DangerBorder).Children(func() {
				ui.Text(c, m.ErrorText).FontSize(12).LineHeight(1.45).TextColor(p.Danger).Selectable()
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					legacyAgentIconButton(c, p, icons.Copy, tr("Copy"), agentBtnSubtle, false, 24, func() { cs.copyAgentText(m.ErrorText) })
					if !m.Streaming {
						legacyAgentIconButton(c, p, icons.Refresh, tr("Retry"), agentBtnSolidAccent, false, 24, func() { cs.retryAgentMessage(m.ID) })
					}
				})
			})
		}
		meta := formatLegacyAgentTurnFooter(m)
		if !m.Streaming {
			statusLbl, statusTone := uibridge.FormatAgentTerminalStatus(m, tr)
			if strings.TrimSpace(m.Text) != "" || meta != "" || statusLbl != "" {
				dotCol := p.Success
				if statusTone == "danger" {
					dotCol = p.Danger
				} else if statusTone == "neutral" {
					dotCol = p.TextMuted
				}
				ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Padding(2, 0, 0, 0).Children(func() {
					if strings.TrimSpace(m.Text) != "" {
						legacyAgentIconOnlyButton(c, p, icons.Copy, tr("Copy"), false, false, 24, func() { cs.copyAgentText(m.Text) })
					}
					if statusLbl != "" {
						ui.Row(c).Gap(5).AlignItems(ui.Center).Shrink(0).Children(func() {
							ui.Box(c).Width(6).Height(6).Radius(3).Background(dotCol).Shrink(0)
							ui.Text(c, statusLbl).FontSize(11.5).FontWeight(500).TextColor(p.TextMuted).SingleLine()
						})
					}
					if meta != "" {
						ui.Text(c, meta).FontSize(11.5).TextColor(p.TextMuted)
					}
				})
			}
		}
	})
}

func (cs *controllerSession) renderLegacyAgentToolCard(c *ui.Context, p palette, cwd, msgID string, tc uibridge.AgentToolCardState) {
	statusLbl := tr("Running")
	if tc.Status == "success" {
		statusLbl = tr("Done")
	} else if tc.Status == "error" {
		statusLbl = tr("Error")
	}
	chev := icons.ChevronRight
	if tc.Expanded {
		chev = icons.ChevronDown
	}
	verb, detail := uibridge.FormatAgentToolActivityHeader(tc, tr)
	tooltip := uibridge.AgentToolTooltip(tc)
	expandable := strings.TrimSpace(tc.Output) != ""
	fileTarget := ""
	if !expandable {
		fileTarget = uibridge.ExtractToolFilePath(tc, cwd)
	}

	ui.Column(c).Key("legacy-tool-" + msgID + "-" + tc.ID).WidthPercent(100).Gap(4).Children(func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
			if !expandable && fileTarget == "" {
				ui.Row(c).MaxWidthPercent(100).Padding(3, 6, 3, 2).Gap(6).AlignItems(ui.Center).Tooltip(tooltip).Children(func() {
					if tc.Status == "running" {
						ui.Box(c).Width(6).Height(6).Radius(3).Background(p.Accent).Shrink(0)
					} else if tc.Status == "error" {
						ui.Box(c).Width(6).Height(6).Radius(3).Background(p.Danger).Shrink(0)
					}
					ui.Text(c, verb).FontSize(12).FontWeight(500).TextColor(p.TextMuted).SingleLine().Shrink(0)
					if detail != "" {
						ui.Text(c, detail).FontSize(12).TextColor(p.Text).SingleLine().TruncateMiddle().MinWidth(0)
					}
					if tc.Status == "running" {
						ui.Text(c, "· "+tr("Running…")).FontSize(12).TextColor(p.AccentOnSurface).SingleLine().Shrink(0)
					} else if tc.Status == "error" {
						ui.Text(c, "· "+statusLbl).FontSize(12).TextColor(p.Danger).SingleLine().Shrink(0)
					}
				})
				return
			}
			hdr := ui.ButtonBase(c).
				Label(tc.Name).
				Tooltip(tooltip).
				MaxWidthPercent(100).
				Padding(3, 6, 3, 2).
				Gap(6).
				Radius(6).
				AlignItems(ui.Center)
			if hdr.Hovered() {
				hdr.Background(p.SurfaceHover)
			}
			hdr.Children(func() {
				if tc.Status == "running" {
					ui.Box(c).Width(6).Height(6).Radius(3).Background(p.Accent).Shrink(0)
				} else if tc.Status == "error" {
					ui.Box(c).Width(6).Height(6).Radius(3).Background(p.Danger).Shrink(0)
				}
				ui.Text(c, verb).FontSize(12).FontWeight(500).TextColor(p.TextMuted).SingleLine().Shrink(0)
				if detail != "" {
					ui.Text(c, detail).FontSize(12).TextColor(p.Text).SingleLine().TruncateMiddle().MinWidth(0)
				}
				if tc.Status == "running" {
					ui.Text(c, "· "+tr("Running…")).FontSize(12).TextColor(p.AccentOnSurface).SingleLine().Shrink(0)
				} else if tc.Status == "error" {
					ui.Text(c, "· "+statusLbl).FontSize(12).TextColor(p.Danger).SingleLine().Shrink(0)
				}
				if expandable {
					ui.Icon(c, icons.SVG(chev)).Size(11, 11).TextColor(p.TextMuted).Shrink(0)
				}
			})
			if hdr.Clicked() {
				if expandable {
					cs.toggleAgentToolCard(msgID, tc.ID)
				} else if fileTarget != "" {
					cs.openAgentFilePreview(fileTarget, 1)
				}
			}
		})
		if expandable && tc.Expanded {
			bodyText := strings.TrimSpace(tc.Output)
			displayText, _, canToggleFull := uibridge.CapToolOutputForDisplay(bodyText, tc.FullOutput)
			ui.Box(c).WidthPercent(100).Padding(2, 0, 4, 16).Children(func() {
				ui.Column(c).WidthPercent(100).Padding(8, 12).Gap(5).Radius(8).Background(p.SurfaceSubtle).Children(func() {
					ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, tr("Tool output")).FontSize(11.5).FontWeight(500).TextColor(p.TextMuted).Grow(1)
						if canToggleFull {
							toggleLbl := tr("Show full output")
							if tc.FullOutput {
								toggleLbl = tr("Show tail only")
							}
							legacyAgentIconButton(c, p, 0, toggleLbl, agentBtnSubtle, false, 22, func() {
								cs.toggleAgentToolFullOutput(msgID, tc.ID)
							})
						}
						legacyAgentIconOnlyButton(c, p, icons.Copy, tr("Copy"), false, false, 22, func() { cs.copyAgentText(bodyText) })
					})
					ui.Text(c, displayText).Font("monospace").FontSize(11.5).LineHeight(1.45).TextColor(p.TextMuted).Selectable()
				})
			})
		} else if tc.Status == "running" && expandable && !tc.UserToggled {
			if liveTail := uibridge.LiveToolOutputPreview(tc.Output, 8, 1200); liveTail != "" {
				ui.Box(c).Key("legacy-tool-live-"+msgID+"-"+tc.ID).WidthPercent(100).Padding(2, 0, 4, 16).Children(func() {
					ui.Column(c).WidthPercent(100).Padding(7, 10).Gap(4).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
						ui.Text(c, liveTail).Font("monospace").FontSize(11.5).LineHeight(1.45).TextColor(p.TextMuted).Selectable()
					})
				})
			}
		}
	})
}

func (cs *controllerSession) renderLegacyAgentPTYBody(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	supportsStream := true
	var activeOpt uibridge.AgentOption
	var hasOpt bool
	for _, opt := range st.Agents {
		if opt.ID == st.SelectedAgentID {
			supportsStream = opt.SupportsStream
			activeOpt = opt
			hasOpt = true
			break
		}
	}
	ptyInputDisabled := st.PtyExited || !st.PtyReady
	ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.ScrollHorizontal(c).Grow(1).MinWidth(0).Height(26).Scrollbars(false).Children(func() {
			ui.Row(c).Gap(5).AlignItems(ui.Center).Height(26).Children(func() {
				if hasOpt && st.SelectedAgentID != "" {
					cs.renderLegacyAgentModelEffortChips(c, p, st, activeOpt, hasOpt, 24, false)
					ui.Box(c).Width(1).Height(16).Background(p.Border)
				}
				for _, item := range []struct{ label, key string }{
					{"Esc", "esc"}, {"Tab", "tab"}, {"Shift+Tab", "shift+tab"},
					{"Ctrl+C", "ctrl+c"}, {"Ctrl+D", "ctrl+d"}, {"⌫", "backspace"},
					{"↑", "up"}, {"↓", "down"}, {"←", "left"}, {"→", "right"},
				} {
					k := item.key
					sessionToolButton(c, p, item.label, false, false, ptyInputDisabled, func() { cs.sendAgentPtySpecialKey(k) }).Height(24)
				}
				sessionToolButton(c, p, tr("Paste"), false, false, ptyInputDisabled, cs.pasteToAgentPty).Height(24)
				sessionToolButton(c, p, tr("Copy"), false, false, false, cs.copyAgentPtyOutput).Height(24)
				sessionToolButton(c, p, tr("Clear"), false, false, false, cs.clearAgentPtyScreen).Height(24)
			})
		})
		ui.Row(c).Gap(5).AlignItems(ui.Center).Shrink(0).Children(func() {
			if st.PtyMouseTracking && st.PtyReady && !st.PtyExited {
				ui.Box(c).Tooltip(tr("Interactive TUI mode — click or scroll directly; hold Shift to select text.")).Children(func() {
					pillBadge(c, p, tr("TUI Mouse"), badgeAccent)
				})
			}
			sessionToolButton(c, p, tr("Restart Agent"), false, false, false, cs.restartAgentPTY).Height(24)
			if st.PtyAlive {
				legacyAgentIconButton(c, p, icons.Close, tr("Exit Terminal"), agentBtnDanger, false, 24, cs.exitAgentPTY)
			}
			if supportsStream {
				sessionToolButton(c, p, tr("Back to Chat"), true, false, false, func() { cs.switchAgentViewMode(0) }).Height(24)
			}
		})
	})
	cs.renderLegacyAgentModelEffortPanels(c, p, st, activeOpt, hasOpt)
	if st.PtyAlive && (st.SelectedModel != st.PtyModel || st.SelectedEffort != st.PtyEffort) {
		ui.Row(c).WidthPercent(100).Padding(6, 10).Gap(8).Radius(8).Background(p.AccentSoft).Border(1, p.AccentSoftBorder).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Text(c, tr("Restart the Agent terminal to launch with the new model or reasoning effort.")).FontSize(12).TextColor(p.AccentOnSurface).Grow(1)
			legacyAgentIconButton(c, p, icons.Refresh, tr("Restart Agent"), agentBtnSolidAccent, false, 24, cs.restartAgentPTY)
		})
	}
	if st.PtyError != "" {
		ui.Text(c, st.PtyError).FontSize(11.5).TextColor(p.Danger)
	}
	uibridge.ApplyAutoScroll(st.PtyScroll, st.PtyScrollFollow, false)
	caretRect := uibridge.ComputeTerminalCaretRect(st.PtyCurRow, st.PtyCurCol, st.PtyScroll, 10, 10, 12.5, 1.4)
	ptyCursor := ui.CursorText
	if st.PtyMouseTracking {
		ptyCursor = ui.CursorPointer
	}
	ptyScroll := ui.Scroll(c).Key("legacy-agent-pty-scroll").WidthPercent(100).Grow(1).MinHeight(0).Padding(10).Radius(8).
		Background(p.CardBG).Border(1, p.Border).
		KeepScrollbars(true).
		ScrollbarStyle(p.scrollbarStyle(p.Dark)).
		Cursor(ptyCursor).
		Focusable().
		TextCaret(caretRect).
		ContextMenu(func(m *ui.Menu) {
			if m.Item(tr("Copy")).Chosen() {
				cs.copyAgentPtyOutput()
			}
			if m.Item(tr("Paste")).Disabled(ptyInputDisabled).Chosen() {
				cs.pasteToAgentPty()
			}
			m.Separator()
			if m.Item(tr("Select all")).Chosen() {
				cs.selectAllAgentPtyOutput()
			}
			if m.Item(tr("Clear")).Chosen() {
				cs.clearAgentPtyScreen()
			}
		}).
		HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputPointerDown || ev.Kind == ui.InputPointerMove || ev.Kind == ui.InputPointerUp || ev.Kind == ui.InputScroll {
				if ev.Kind == ui.InputPointerDown && st.PtyHandle != nil {
					st.PtyHandle.Focus(c)
				}
				return cs.handleAgentPtyPointer(ev, 10, 10, 12.5, 1.4)
			}
			return cs.handleAgentPtyInput(ev)
		})
	if st.PtyHandle != nil {
		ptyScroll.Bind(st.PtyHandle)
	}
	if st.PtyFocusRequested {
		ptyScroll.Focus(ui.FocusOptions{PreventScroll: true})
	}
	if st.PtyScroll != nil {
		ptyScroll.TrackScroll(st.PtyScroll)
	}
	if cols, rows, ok := uibridge.EstimateAgentPtySize(ptyScroll.Bounds(), 10, 10, 12.5, 1.4); ok {
		cs.updateAgentPtyViewport(cols, rows)
	}
	ptyScroll.Children(func() {
		spans := uibridge.BuildTerminalRichSpans(st.PtyStyledLines, st.PtyLines, st.PtyCurRow, st.PtyCurCol, st.PtyReady && !st.PtyExited, st.PtySelection, p.Dark, p.Text, p.CardBG)
		if len(spans) == 0 {
			ui.Text(c, tr("Waiting for CLI terminal…")).Font(styles.TerminalFontFamily).FontSize(12.5).LineHeight(1.4).TextColor(p.TextMuted)
		} else {
			ui.RichText(c, spans...).Font(styles.TerminalFontFamily).FontSize(12.5).LineHeight(1.4).TextColor(p.Text)
		}
	})
	draft := st.PtyDraft
	ui.Row(c).Key("legacy-agent-pty-input-row").WidthPercent(100).Gap(8).AlignItems(ui.End).Shrink(0).Children(func() {
		ui.Box(c).Key("legacy-agent-pty-input-box").Grow(1).MinWidth(0).MinHeight(34).Padding(6, 10).Radius(6).Background(p.CardBG).Border(1, p.Border).Children(func() {
			ta := ui.TextAreaBase(c, &draft).
				Label(tr("Send input to CLI terminal…")).
				Placeholder(tr("Send input to CLI terminal…")).
				Lines(1, 6).
				WidthPercent(100).
				FocusRing(false).
				Font(styles.TerminalFontFamily).
				FontSize(12.5).
				TextColor(p.Text).
				PlaceholderColor(p.TextMuted).
				Disabled(ptyInputDisabled).
				OnTextKey(func(k ui.TextKey) bool {
					if k.Key != ui.KeyEnter {
						return false
					}
					if k.Mods != 0 && k.Mods != ui.Ctrl && k.Mods != ui.Super {
						return false
					}
					if ptyInputDisabled {
						return true
					}
					cs.setAgentPtyDraft(k.Text())
					cs.submitAgentPtyDraft()
					k.SetText("")
					return true
				})
			if ta.Changed() {
				cs.setAgentPtyDraft(draft)
			}
		})
		primaryButton(c, p, "Send", nil, ptyInputDisabled, cs.submitAgentPtyDraft).Height(34)
	})
}

func formatLegacyAgentTurnFooter(m uibridge.AgentChatMessageState) string {
	if m.Streaming {
		return ""
	}
	var parts []string
	if strings.TrimSpace(m.Model) != "" {
		parts = append(parts, strings.TrimSpace(m.Model))
	}
	if m.DurationMs > 0 {
		parts = append(parts, fmt.Sprintf("%.1fs", float64(m.DurationMs)/1000.0))
	}
	if m.InputTokens > 0 || m.OutputTokens > 0 {
		parts = append(parts, fmt.Sprintf("%d/%d tokens", m.InputTokens, m.OutputTokens))
	}
	return strings.Join(parts, " · ")
}

func (cs *controllerSession) renderLegacyAgentMessageBody(c *ui.Context, p palette, text string) {
	cs.renderLegacyAgentMarkdownBody(c, p, text)
}

func (cs *controllerSession) renderLegacyTimelineToolGroup(
	c *ui.Context,
	p palette,
	cwd string,
	m uibridge.AgentChatMessageState,
	item uibridge.AgentTimelineItem,
) {
	if len(item.Tools) == 0 {
		return
	}
	if len(item.Tools) == 1 {
		cs.renderLegacyAgentToolCard(c, p, cwd, m.ID, item.Tools[0])
		return
	}
	groupKey := nonEmptyString(item.GroupKey, m.ID+":tgrp")
	allExpanded, explicitlyCollapsed, groupStreaming := uibridge.ResolveTimelineToolGroupState(m, item)
	summary := uibridge.SummarizeToolsActivity(item.Tools, groupStreaming, tr)
	chev := icons.ChevronRight
	if allExpanded {
		chev = icons.ChevronDown
	}
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
		btn := ui.ButtonBase(c).
			Key("legacy-toolgrp-" + groupKey).
			Label(summary).
			MaxWidthPercent(100).
			Padding(3, 6, 3, 2).
			Gap(5).
			Radius(6).
			AlignItems(ui.Center)
		if btn.Hovered() {
			btn.Background(p.SurfaceHover)
		}
		btn.Children(func() {
			if groupStreaming {
				ui.Box(c).Width(6).Height(6).Radius(3).Background(p.Accent).Shrink(0)
			}
			ui.Text(c, summary).FontSize(12).FontWeight(500).TextColor(p.TextMuted).SingleLine().TruncateMiddle().MinWidth(0)
			ui.Icon(c, icons.SVG(chev)).Size(12, 12).TextColor(p.TextMuted).Shrink(0)
		})
		if btn.Clicked() {
			cs.toggleAgentTimelineGroup(m.ID, groupKey)
		}
	})
	if allExpanded {
		ui.Column(c).WidthPercent(100).Padding(2, 0, 6, 14).Gap(3).Children(func() {
			for _, tool := range item.Tools {
				cs.renderLegacyAgentToolCard(c, p, cwd, m.ID, tool)
			}
		})
		return
	}
	if explicitlyCollapsed {
		return
	}
	var attentionTools []uibridge.AgentToolCardState
	for _, tc := range item.Tools {
		if tc.Status == "running" || tc.Status == "error" {
			attentionTools = append(attentionTools, tc)
		}
	}
	if len(attentionTools) > 0 {
		ui.Column(c).Key("legacy-toolgrp-auto-"+groupKey).WidthPercent(100).Padding(2, 0, 6, 14).Gap(3).Children(func() {
			for _, tc := range attentionTools {
				cs.renderLegacyAgentToolCard(c, p, cwd, m.ID, tc)
			}
		})
	}
}

func (cs *controllerSession) handleLegacyAgentComposerTextKey(
	k ui.TextKey,
	st uibridge.AgentSessionState,
	agentReadyToSend, hasReadyAtt, hasBlockingAtt bool,
) bool {
	if st.IMEComposing || cs.isAgentComposerIMEComposing() {
		switch k.Key {
		case ui.KeyEnter, ui.KeyUp, ui.KeyDown, ui.KeyTab, ui.KeyEscape:
			return false
		}
	}
	if k.Key == ui.KeyEnter && k.Mods&ui.Shift != 0 {
		return false
	}
	ck := st.Cockpit
	slashActive := ck.SlashMenuOpen && len(ck.SlashCommands) > 0
	atActive := ck.AtMenuOpen && len(ck.AtMatches) > 0
	clampIdx := func(idx, n int) int {
		if n <= 0 || idx < 0 || idx >= n {
			return 0
		}
		return idx
	}
	if k.Key == ui.KeyEscape && (ck.SlashMenuOpen || ck.AtMenuOpen || st.ModelPickerOpen || st.EffortPickerOpen || st.CrewPoolOpen) {
		cs.dismissAgentComposerMenus()
		return true
	}
	if k.Mods == 0 && (slashActive || atActive) {
		switch k.Key {
		case ui.KeyUp:
			cs.stepAgentComposerMenu(-1)
			return true
		case ui.KeyDown:
			cs.stepAgentComposerMenu(1)
			return true
		case ui.KeyTab:
			if slashActive {
				sel := ck.SlashCommands[clampIdx(ck.ActiveMenuIndex, len(ck.SlashCommands))]
				if uibridge.IsDeskPeerSlashShortcut(sel.Command) {
					cs.selectAgentSlashCommand(sel.Command)
					k.SetText("")
				} else {
					k.SetText(sel.Command + " ")
					cs.selectAgentSlashCommand(sel.Command)
				}
				return true
			}
			if atActive {
				sel := ck.AtMatches[clampIdx(ck.ActiveMenuIndex, len(ck.AtMatches))]
				k.SetText(uibridge.ApplyAtCompletion(k.Text(), sel.Path))
				cs.selectAgentAtFile(sel.Path)
				return true
			}
		case ui.KeyEnter:
			if atActive {
				sel := ck.AtMatches[clampIdx(ck.ActiveMenuIndex, len(ck.AtMatches))]
				k.SetText(uibridge.ApplyAtCompletion(k.Text(), sel.Path))
				cs.selectAgentAtFile(sel.Path)
				return true
			}
			if slashActive {
				idx := clampIdx(ck.ActiveMenuIndex, len(ck.SlashCommands))
				sel := ck.SlashCommands[idx]
				if uibridge.IsDeskPeerSlashShortcut(sel.Command) {
					cs.selectAgentSlashCommand(sel.Command)
					k.SetText("")
					return true
				}
				if idx > 0 || !strings.EqualFold(strings.TrimSpace(k.Text()), sel.Command) {
					k.SetText(sel.Command + " ")
					cs.selectAgentSlashCommand(sel.Command)
					return true
				}
			}
		}
	}
	if k.Key != ui.KeyEnter {
		return false
	}
	if k.Mods != 0 && k.Mods != ui.Ctrl && k.Mods != ui.Super {
		return false
	}
	if !agentReadyToSend || hasBlockingAtt || (strings.TrimSpace(k.Text()) == "" && !hasReadyAtt) {
		return true
	}
	if st.Running {
		if cs.enqueueAgentPromptResult(k.Text()) {
			k.SetText("")
		}
		return true
	}
	if cs.submitAgentDraft(k.Text()) {
		k.SetText("")
	}
	return true
}

func nonEmptyString(v, fallback string) string {
	if strings.TrimSpace(v) != "" {
		return v
	}
	return fallback
}

func legacyHasSelectableAgent(agents []uibridge.AgentOption) bool {
	for _, item := range agents {
		if item.Selectable() {
			return true
		}
	}
	return false
}

func legacyUnavailableAgentsSummary(agents []uibridge.AgentOption) string {
	parts := make([]string, 0, len(agents))
	for _, item := range agents {
		if item.Selectable() {
			continue
		}
		reason := strings.TrimSpace(item.StatusReason)
		if reason == "" {
			if item.Disabled {
				reason = tr("Disabled in host settings")
			} else {
				reason = tr("Not found in PATH")
			}
		}
		parts = append(parts, item.Name+": "+reason)
	}
	if len(parts) == 0 {
		return tr("Enable at least one detected AI Agent in DeskPeer Settings on the remote host, then click Refresh.")
	}
	return strings.Join(parts, " · ")
}
