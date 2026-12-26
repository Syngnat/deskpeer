package main

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/kit/theme"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
)

func compactToggleSwitch(c *ui.Context, p palette, label string, on, disabled bool, onToggle func(bool)) ui.Element {
	btn := ui.ButtonBase(c).Label(tr(label)).Width(40).Height(22).Radius(999).Center().Disabled(disabled).Shrink(0)
	if disabled {
		btn.Opacity(0.55)
	}
	apply12TCompactButtonMotion(c, btn, disabled)
	btn.Children(func() {
		togglePill(c, p, on, disabled)
	})
	if btn.Clicked() && !disabled && onToggle != nil {
		onToggle(!on)
	}
	return btn
}

func compactToggleRowDisabled(c *ui.Context, p palette, title, subtitle string, on *bool, disabled bool, onToggle func(bool)) {
	if p.PresetID == PresetIDN4 {
		legacyCompactToggleRowDisabled(c, p, title, subtitle, on, disabled, onToggle)
		return
	}
	knobOff := p.CardBG
	if p.Dark {
		knobOff = p.TextMuted
	}
	theme.ToggleRow(c, p.themeStyle(p.PresetID), theme.ToggleRowOpts{
		Title:        tr(title),
		Subtitle:     tr(subtitle),
		On:           *on,
		Disabled:     disabled,
		ReduceMotion: reduceMotion12T(c),
		OnToggle: func(next bool) {
			*on = next
			if onToggle != nil {
				onToggle(next)
			}
		},
		PadV:               9,
		PadH:               11,
		Radius:             9,
		Background:         p.SurfaceSubtle,
		ActiveBackground:   p.AccentSoft,
		HoverBackground:    p.SurfaceHover,
		BorderColor:        p.Border,
		ActiveBorderColor:  p.AccentSoftBorder,
		BorderWidth:        1,
		TitleFontSize:      12,
		TitleWeight:        600,
		TitleColor:         p.Text,
		DisabledTitleColor: p.TextMuted,
		SubtitleFontSize:   10.5,
		SubtitleColor:      p.TextMuted,
		DisabledOpacity:    0.55,
		Switch: theme.SwitchPillOpts{
			OnBackground:  p.Accent,
			OnBorder:      p.AccentBorder,
			OffBackground: p.Border,
			OffBorder:     p.ControlBorder,
			KnobOn:        p.AccentText,
			KnobOff:       knobOff,
			NoKnobBorder:  true,
			DisabledAsOff: true,
		},
	})
}

func (a *app) renderLegacyAgentCLISettingsCard(c *ui.Context, p palette) {
	s := a.buildBridgeAgentCLISettingsState()
	act := a.buildBridgeAgentCLISettingsActions()

	elevatedCard(c, p, 16, 18, 12, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
			tText(c, "Remote AI Agent").FontSize(13).FontWeight(700).TextColor(p.Text)
			ui.Box(c).Grow(1)
			if s.Enabled {
				ringStatusBadge(c, p, "Enabled", true)
			} else {
				ringStatusBadge(c, p, "Disabled", false)
			}
			detLbl := "Re-detect"
			if s.Detecting {
				detLbl = "Detecting…"
			}
			secondaryButton(c, p, detLbl, refreshSVG, s.Detecting, act.Redetect).Height(26)
		})

		tText(c, "Allow whitelisted AI Agents to run remotely over an encrypted channel with zero screen streaming. Choose any host directory directly during a session.").
			FontSize(10.5).TextColor(p.TextMuted)

		if s.Error != "" {
			ui.Text(c, s.Error).FontSize(11).TextColor(p.Danger)
		} else if s.Status != "" {
			ui.Text(c, s.Status).FontSize(11).TextColor(p.Success)
		}

		enabled := s.Enabled
		compactToggleRowDisabled(c, p, "Enable Remote AI Agent",
			"Accept agent-only connections without screen capture, mouse/keyboard injection, or unrestricted shell access.",
			&enabled, false, act.SetEnabled)

		allowGuest := s.AllowExternalGuest
		compactToggleRowDisabled(c, p, "Allow external guest access",
			"When off, only trusted devices signed into your account or locally approved requests can run AI Agents.",
			&allowGuest, !s.Enabled, act.SetAllowExternalGuest)

		ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)

		// Whitelisted AI Agents
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
			tText(c, "Whitelisted AI Agents").FontSize(12).FontWeight(650).TextColor(p.Text).Grow(1)
			addLbl := "Add custom Agent"
			if s.AddFormOpen {
				addLbl = "Cancel"
			}
			secondaryButton(c, p, addLbl, nil, false, func() { act.SetAddFormOpen(!s.AddFormOpen) }).Height(26)
		})

		if s.AddFormOpen {
			a.renderLegacyAgentCustomForm(c, p, s, act)
		}

		for _, entry := range s.Agents {
			item := entry
			a.renderLegacyAgentCLIRow(c, p, s, item, act)
		}
	})
}

func (a *app) renderLegacyAgentCLIRow(c *ui.Context, p palette, s uibridge.AgentCLISettingsState, item uibridge.AgentCLISettingsItem, act uibridge.AgentCLISettingsActions) {
	editing := s.EditingAgentID == item.ID
	ui.Column(c).Key("legacy-cfg-" + item.ID).WidthPercent(100).Gap(6).Children(func() {
		ui.Row(c).WidthPercent(100).Padding(7, 10).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, item.Name).FontSize(11.5).FontWeight(650).TextColor(p.Text)
					if item.Detected {
						ver := tr("Detected")
						if strings.TrimSpace(item.Version) != "" {
							ver = item.Version
						}
						pillBadge(c, p, ver, badgeSuccess)
					} else {
						pillBadge(c, p, tr("Not found"), badgeNeutral)
					}
					if item.Custom {
						pillBadge(c, p, tr("Custom"), badgeAccent)
					}
					if item.Enabled {
						pillBadge(c, p, tr("Enabled"), badgeSuccess)
					}
				})
				pathStr := strings.TrimSpace(item.BinaryPath)
				if pathStr == "" {
					pathStr = strings.TrimSpace(item.ConfiguredBinaryPath)
				}
				if !item.Detected && strings.TrimSpace(item.StatusReason) != "" {
					if pathStr != "" {
						pathStr += " · " + strings.TrimSpace(item.StatusReason)
					} else {
						pathStr = strings.TrimSpace(item.StatusReason)
					}
				} else if pathStr == "" {
					pathStr = tr("Not detected in PATH")
				}
				if item.DefaultModel != "" {
					pathStr += " · " + item.DefaultModel
				}
				ui.Text(c, pathStr).Font("monospace").FontSize(10).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
			})
			cfgLbl := "Configure"
			if editing {
				cfgLbl = "Cancel"
			}
			secondaryButton(c, p, cfgLbl, nil, false, func() { act.StartEditAgent(item.ID) }).Height(24)
			if item.Custom {
				secondaryButton(c, p, "Remove", nil, false, func() { act.RemoveCustomAgent(item.ID) }).Height(24)
			}
			disableToggle := !item.Detected && !item.Enabled && !item.Custom
			compactToggleSwitch(c, p, item.Name, item.Enabled, disableToggle, func(next bool) {
				act.ToggleAgent(item.ID, next)
			})
		})
		if editing {
			editWrap := ui.Column(c).WidthPercent(100)
			motion.ApplyCollapseTransition(editWrap, "12t-agent-cli-edit-"+item.ID, reduceMotion12T(c)).Children(func() {
				a.renderLegacyAgentConfigEditor(c, p, s, item, act)
			})
		}
	})
}

func renderLegacyLabeledField(c *ui.Context, p palette, label string, grow float32, body func()) {
	col := ui.Column(c).Gap(3).MinWidth(0)
	if grow > 0 {
		col.Grow(grow)
	} else {
		col.WidthPercent(100)
	}
	col.Children(func() {
		if label != "" {
			tText(c, label).FontSize(10.5).FontWeight(650).TextColor(p.TextMuted)
		}
		body()
	})
}

func (a *app) renderLegacyAgentConfigEditor(c *ui.Context, p palette, s uibridge.AgentCLISettingsState, item uibridge.AgentCLISettingsItem, act uibridge.AgentCLISettingsActions) {
	if item.Custom || s.EditCustom {
		a.renderLegacyCustomAgentConfigEditor(c, p, s, act)
		return
	}
	bin := s.EditBinaryPath
	model := s.EditDefaultModel
	extra := s.EditExtraArgs

	ui.Column(c).WidthPercent(100).Padding(10, 12).Gap(8).Radius(8).Background(p.CardBG).Border(1, p.AccentSoftBorder).Children(func() {
		ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.End).Children(func() {
			renderLegacyLabeledField(c, p, "Binary path override (optional)", 1, func() {
				textInputField(c, p, &bin, textInputOptions{
					Label: "Binary path override (optional)", Placeholder: "Leave blank to auto-detect in PATH", Height: 30,
					OnChange: func() { act.SetEditBinaryPath(bin) },
				})
			})
			secondaryButton(c, p, "Browse…", nil, false, act.PickEditBinaryPath).Height(30)
		})
		ui.Row(c).WidthPercent(100).Gap(6).Children(func() {
			renderLegacyLabeledField(c, p, "Default model (optional)", 1, func() {
				textInputField(c, p, &model, textInputOptions{
					Label: "Default model (optional)", Placeholder: "claude-sonnet-4-5 / o3 / gemini-2.5-pro", Height: 30,
					OnChange: func() { act.SetEditDefaultModel(model) },
				})
			})
			renderLegacyLabeledField(c, p, "Extra arguments (optional)", 1, func() {
				textInputField(c, p, &extra, textInputOptions{
					Label: "Extra arguments (optional)", Placeholder: "--verbose", Height: 30,
					OnChange: func() { act.SetEditExtraArgs(extra) },
				})
			})
		})
		ui.Row(c).WidthPercent(100).Gap(8).Justify(ui.End).Children(func() {
			secondaryButton(c, p, "Cancel", nil, false, act.CancelEditAgent).Height(26)
			primaryButton(c, p, "Save", nil, false, act.SaveAgentConfig).Height(26)
		})
	})
}

func (a *app) renderLegacyCustomAgentConfigEditor(c *ui.Context, p palette, s uibridge.AgentCLISettingsState, act uibridge.AgentCLISettingsActions) {
	name := s.EditName
	bin := s.EditBinaryPath
	mode := s.EditCustomMode
	pArgs := s.EditPromptArgs
	ptyArgs := s.EditPtyArgs
	extra := s.EditExtraArgs

	ui.Column(c).WidthPercent(100).Padding(10, 12).Gap(8).Radius(8).Background(p.CardBG).Border(1, p.AccentSoftBorder).Children(func() {
		ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.End).Children(func() {
			renderLegacyLabeledField(c, p, "Display name", 1, func() {
				textInputField(c, p, &name, textInputOptions{
					Label: "Display name", Placeholder: "My Custom Agent", Height: 30,
					OnChange: func() { act.SetEditName(name) },
				})
			})
			renderLegacyLabeledField(c, p, "Binary path", 2, func() {
				textInputField(c, p, &bin, textInputOptions{
					Label: "Binary path", Placeholder: "/usr/local/bin/my-agent", Height: 30,
					OnChange: func() { act.SetEditBinaryPath(bin) },
				})
			})
			secondaryButton(c, p, "Browse…", nil, false, act.PickEditBinaryPath).Height(30)
		})
		tText(c, "Execution mode").FontSize(10.5).FontWeight(650).TextColor(p.TextMuted)
		if craftedSegmentedFull(c, p, &mode, tr("Execution mode"), "PTY only", "Prompt flag", "ACP") {
			act.SetEditCustomMode(mode)
		}
		if mode == 1 || mode == 2 {
			lbl := "Prompt arguments"
			ph := "-p {{prompt}} --output-format stream-json"
			if mode == 2 {
				lbl = "ACP arguments (optional)"
				ph = "acp"
			}
			renderLegacyLabeledField(c, p, lbl, 0, func() {
				textInputField(c, p, &pArgs, textInputOptions{
					Label: lbl, Placeholder: ph, Height: 30,
					OnChange: func() { act.SetEditPromptArgs(pArgs) },
				})
			})
		}
		ui.Row(c).WidthPercent(100).Gap(6).Children(func() {
			renderLegacyLabeledField(c, p, "PTY arguments (optional)", 1, func() {
				textInputField(c, p, &ptyArgs, textInputOptions{
					Label: "PTY arguments (optional)", Placeholder: "--interactive", Height: 30,
					OnChange: func() { act.SetEditPtyArgs(ptyArgs) },
				})
			})
			renderLegacyLabeledField(c, p, "Extra arguments (optional)", 1, func() {
				textInputField(c, p, &extra, textInputOptions{
					Label: "Extra arguments (optional)", Placeholder: "--verbose", Height: 30,
					OnChange: func() { act.SetEditExtraArgs(extra) },
				})
			})
		})
		ui.Row(c).WidthPercent(100).Gap(8).Justify(ui.End).Children(func() {
			secondaryButton(c, p, "Cancel", nil, false, act.CancelEditAgent).Height(26)
			primaryButton(c, p, "Save", nil, strings.TrimSpace(bin) == "", act.SaveAgentConfig).Height(26)
		})
	})
}

func (a *app) renderLegacyAgentCustomForm(c *ui.Context, p palette, s uibridge.AgentCLISettingsState, act uibridge.AgentCLISettingsActions) {
	name := s.DraftName
	bin := s.DraftBinary
	mode := s.DraftMode
	pArgs := s.DraftPromptArgs
	ptyArgs := s.DraftPtyArgs

	ui.Column(c).WidthPercent(100).Padding(10, 12).Gap(8).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
		ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.End).Children(func() {
			renderLegacyLabeledField(c, p, "Display name", 1, func() {
				textInputField(c, p, &name, textInputOptions{
					Label: "Display name", Placeholder: "My Custom Agent", Height: 30,
					OnChange: func() { act.SetDraftName(name) },
				})
			})
			renderLegacyLabeledField(c, p, "Binary path", 2, func() {
				textInputField(c, p, &bin, textInputOptions{
					Label: "Binary path", Placeholder: "/usr/local/bin/my-agent", Height: 30,
					OnChange: func() { act.SetDraftBinary(bin) },
				})
			})
			secondaryButton(c, p, "Browse…", nil, false, act.PickDraftBinary).Height(30)
		})
		tText(c, "Execution mode").FontSize(10.5).FontWeight(650).TextColor(p.TextMuted)
		if craftedSegmentedFull(c, p, &mode, tr("Execution mode"), "PTY only", "Prompt flag", "ACP") {
			act.SetDraftMode(mode)
		}
		if mode == 1 || mode == 2 {
			lbl := "Prompt arguments"
			ph := "-p {{prompt}} --output-format stream-json"
			if mode == 2 {
				lbl = "ACP arguments (optional)"
				ph = "acp"
			}
			renderLegacyLabeledField(c, p, lbl, 0, func() {
				textInputField(c, p, &pArgs, textInputOptions{
					Label: lbl, Placeholder: ph, Height: 30,
					OnChange: func() { act.SetDraftPromptArgs(pArgs) },
				})
			})
		}
		renderLegacyLabeledField(c, p, "PTY arguments (optional)", 0, func() {
			textInputField(c, p, &ptyArgs, textInputOptions{
				Label: "PTY arguments (optional)", Placeholder: "--interactive", Height: 30,
				OnChange: func() { act.SetDraftPtyArgs(ptyArgs) },
			})
		})
		ui.Row(c).WidthPercent(100).Gap(8).Justify(ui.End).Children(func() {
			secondaryButton(c, p, "Cancel", nil, false, func() { act.SetAddFormOpen(false) }).Height(28)
			primaryButton(c, p, "Add Agent", nil, strings.TrimSpace(name) == "" || strings.TrimSpace(bin) == "", act.AddCustomAgent).Height(28)
		})
	})
}
