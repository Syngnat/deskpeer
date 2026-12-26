package settings

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// RenderAgentCLIPreview draws the full Settings chrome (sidebar + right pane) focused
// directly on the Remote Agent CLI card for headless preview rendering.
func RenderAgentCLIPreview(c *ui.Context, tok styles.Tokens, st uibridge.AppState, rawAct uibridge.Actions, reduceMotion bool) {
	act := rawAct.Safe()
	ui.Row(c).WidthPercent(100).Grow(1).MinHeight(0).Justify(ui.Center).Padding(12, 20, 16, 20).Children(func() {
		ui.Row(c).WidthPercent(100).MaxWidth(1160).HeightPercent(100).Gap(18).Children(func() {
			renderSidebar(c, tok, st, act, reduceMotion)
			ui.Scroll(c).Grow(1).MinWidth(0).HeightPercent(100).Children(func() {
				ui.Column(c).WidthPercent(100).Gap(16).Padding(0, 2, 12, 2).Children(func() {
					renderAgentCLICard(c, tok, st.Settings, act, reduceMotion)
				})
			})
		})
	})
}

func renderAgentCLICard(c *ui.Context, tok styles.Tokens, s uibridge.SettingsState, act uibridge.Actions, reduceMotion bool) {
	ag := s.AgentCLI
	aAct := act.Settings.AgentCLI

	kit.Card(c, tok, 20, 22, 14, func() {
		statusLbl := act.Translate("Disabled")
		statusTone := styles.ToneNeutral
		if ag.Enabled {
			statusLbl = act.Translate("Enabled")
			statusTone = styles.ToneSuccess
		}
		detectLbl := act.Translate("Re-detect")
		if ag.Detecting {
			detectLbl = act.Translate("Detecting…")
		}
		kit.SectionHeader(c, tok,
			act.Translate("Remote AI Agent"),
			act.Translate("Allow whitelisted AI Agents to run remotely with zero screen streaming and strict workspace boundaries."),
			func() {
				kit.StatusPill(c, tok, statusLbl, statusTone, ag.Enabled)
				kit.KeycapButton(c, tok, detectLbl, kit.ButtonOpts{
					Icon:         icons.Refresh,
					Height:       30,
					Disabled:     ag.Detecting,
					ReduceMotion: reduceMotion,
				}, aAct.Redetect)
			},
		)

		if ag.Error != "" {
			kit.Banner(c, tok, icons.ShieldAlert, act.Translate("AI Agent settings error"), ag.Error, styles.ToneDanger, nil)
		} else if ag.Status != "" {
			kit.Banner(c, tok, icons.Check, ag.Status, "", styles.ToneSuccess, nil)
		}

		kit.ToggleRow(c, tok,
			act.Translate("Enable Remote AI Agent"),
			act.Translate("Accept agent-only connections without screen capture, mouse/keyboard injection, or unrestricted shell access."),
			ag.Enabled, false, reduceMotion, aAct.SetEnabled,
		)
		kit.ToggleRow(c, tok,
			act.Translate("Allow external guest access"),
			act.Translate("When off, only trusted devices signed into your account or locally approved requests can run AI Agents."),
			ag.AllowExternalGuest, !ag.Enabled, reduceMotion, aAct.SetAllowExternalGuest,
		)

		if ag.Enabled && len(ag.AllowedRoots) == 0 {
			kit.Banner(c, tok, icons.Alert,
				act.Translate("Workspace directory required"),
				act.Translate("Remote AI Agent is enabled, but no workspace directories are configured yet. Add at least one directory below before connecting."),
				styles.ToneWarning,
				func() {
					kit.KeycapButton(c, tok, act.Translate("Add directory"), kit.ButtonOpts{
						Icon:         icons.Folder,
						Height:       28,
						ReduceMotion: reduceMotion,
					}, aAct.PickAllowedDir)
				},
			)
		}

		kit.Divider(c, tok)
		renderAgentCLIList(c, tok, ag, act, aAct, reduceMotion)

		kit.Divider(c, tok)
		renderAgentAllowedRoots(c, tok, ag, act, aAct, reduceMotion)
	})
}

func renderAgentCLIList(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentCLISettingsState,
	act uibridge.Actions,
	aAct uibridge.AgentCLISettingsActions,
	reduceMotion bool,
) {
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, act.Translate("Whitelisted AI Agents")).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary)
			ui.Text(c, act.Translate("Only enabled entries below can be launched in Remote AI Agent sessions.")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
		})
		addLbl := act.Translate("Add custom Agent")
		addIcon := icons.Plus
		if ag.AddFormOpen {
			addLbl = act.Translate("Cancel")
			addIcon = icons.Close
		}
		kit.KeycapButton(c, tok, addLbl, kit.ButtonOpts{
			Icon:         addIcon,
			Height:       30,
			ReduceMotion: reduceMotion,
		}, func() {
			aAct.SetAddFormOpen(!ag.AddFormOpen)
		})
	})

	if ag.AddFormOpen {
		formWrap := ui.Box(c).WidthPercent(100)
		motion.ApplyCollapseTransition(formWrap, "agent-cli-add-form", reduceMotion).Children(func() {
			renderAgentCustomForm(c, tok, ag, act, aAct, reduceMotion)
		})
	}

	if len(ag.Agents) == 0 {
		kit.Banner(c, tok, icons.Info, act.Translate("No AI Agents detected yet"), act.Translate("Install Antigravity, Codex, Claude Code, or Gemini CLI, or add a custom Agent above."), styles.ToneNeutral, nil)
		return
	}

	ui.Column(c).WidthPercent(100).Gap(8).Children(func() {
		for _, entry := range ag.Agents {
			item := entry
			editing := ag.EditingAgentID == item.ID
			ui.Column(c).Key("n4-agent-row-"+item.ID).WidthPercent(100).Gap(6).Children(func() {
				kit.GrooveRow(c, tok, 10, 12, 10, styles.RadiusSM, func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
						ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Text(c, item.Name).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary).SingleLine()
							if item.Detected {
								verLbl := act.Translate("Detected")
								if strings.TrimSpace(item.Version) != "" {
									verLbl = strings.TrimSpace(item.Version)
								}
								kit.StatusPill(c, tok, verLbl, styles.ToneSuccess, true)
							} else {
								kit.StatusPill(c, tok, act.Translate("Not found"), styles.ToneNeutral, false)
							}
							if item.Custom {
								kit.StatusPill(c, tok, act.Translate("Custom"), styles.ToneAccent, false)
							}
							if item.Enabled {
								kit.StatusPill(c, tok, act.Translate("Enabled"), styles.ToneSuccess, false)
							}
						})
						pathText := strings.TrimSpace(item.BinaryPath)
						if pathText == "" {
							pathText = strings.TrimSpace(item.ConfiguredBinaryPath)
						}
						if !item.Detected && strings.TrimSpace(item.StatusReason) != "" {
							if pathText != "" {
								pathText += " · " + strings.TrimSpace(item.StatusReason)
							} else {
								pathText = strings.TrimSpace(item.StatusReason)
							}
						} else if pathText == "" {
							pathText = act.Translate("Not detected in PATH")
						}
						if item.DefaultModel != "" {
							pathText += " · " + item.DefaultModel
						}
						ui.Text(c, pathText).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine().TruncateMiddle()
					})

					cfgLbl := act.Translate("Configure")
					if editing {
						cfgLbl = act.Translate("Cancel")
					}
					kit.KeycapButton(c, tok, cfgLbl, kit.ButtonOpts{
						Key:          "cfg-btn-" + item.ID,
						Icon:         icons.Sliders,
						Height:       28,
						ReduceMotion: reduceMotion,
					}, func() {
						aAct.StartEditAgent(item.ID)
					})
					if item.Custom {
						kit.IconKeycap(c, tok, icons.Trash, act.Translate("Remove"), 28, false, false, reduceMotion, func() {
							aAct.RemoveCustomAgent(item.ID)
						})
					}
					disableToggle := !item.Detected && !item.Enabled && !item.Custom
					kit.ToggleSwitch(c, tok, item.Name, item.Enabled, disableToggle, reduceMotion, func(on bool) {
						aAct.ToggleAgent(item.ID, on)
					})
				})

				if editing {
					editWrap := ui.Box(c).WidthPercent(100)
					motion.ApplyCollapseTransition(editWrap, "agent-cli-edit-"+item.ID, reduceMotion).Children(func() {
						renderAgentConfigEditor(c, tok, ag, item, act, aAct, reduceMotion)
					})
				}
			})
		}
	})
}
