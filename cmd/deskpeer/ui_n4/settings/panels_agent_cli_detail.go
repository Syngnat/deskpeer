package settings

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderLabeledAgentField(c *ui.Context, tok styles.Tokens, label string, grow float32, body func()) {
	col := ui.Column(c).Gap(4).MinWidth(0)
	if grow > 0 {
		col.Grow(grow)
	} else {
		col.WidthPercent(100)
	}
	col.Children(func() {
		if label != "" {
			ui.Text(c, label).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextSecondary)
		}
		body()
	})
}

func renderAgentConfigEditor(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentCLISettingsState,
	item uibridge.AgentCLISettingsItem,
	act uibridge.Actions,
	aAct uibridge.AgentCLISettingsActions,
	reduceMotion bool,
) {
	if item.Custom || ag.EditCustom {
		renderCustomAgentConfigEditor(c, tok, ag, item, act, aAct, reduceMotion)
		return
	}
	editBin := ag.EditBinaryPath
	editModel := ag.EditDefaultModel
	editExtra := ag.EditExtraArgs

	kit.Groove(c, tok, 12, 14, 10, styles.RadiusMD, func() {
		ui.Text(c, act.Translate("Configure")+" · "+item.Name).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary)
		ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.End).Children(func() {
			renderLabeledAgentField(c, tok, act.Translate("Binary path override (optional)"), 1, func() {
				kit.TextField(c, tok, editBin, kit.TextFieldOpts{
					Label:       act.Translate("Binary path override (optional)"),
					Placeholder: act.Translate("Leave blank to auto-detect in PATH"),
					Icon:        icons.Cpu,
					Height:      36,
					OnChange: func(v string) {
						editBin = v
						aAct.SetEditBinaryPath(v)
					},
				})
			})
			kit.KeycapButton(c, tok, act.Translate("Browse…"), kit.ButtonOpts{
				Icon:         icons.Folder,
				Height:       36,
				ReduceMotion: reduceMotion,
			}, aAct.PickEditBinaryPath)
		})
		ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
			renderLabeledAgentField(c, tok, act.Translate("Default model (optional)"), 1, func() {
				kit.TextField(c, tok, editModel, kit.TextFieldOpts{
					Label:       act.Translate("Default model (optional)"),
					Placeholder: "claude-sonnet-4-5 / o3 / gemini-2.5-pro",
					Height:      36,
					OnChange: func(v string) {
						editModel = v
						aAct.SetEditDefaultModel(v)
					},
				})
			})
			renderLabeledAgentField(c, tok, act.Translate("Extra arguments (optional)"), 1, func() {
				kit.TextField(c, tok, editExtra, kit.TextFieldOpts{
					Label:       act.Translate("Extra arguments (optional)"),
					Placeholder: "--verbose",
					Height:      36,
					OnChange: func(v string) {
						editExtra = v
						aAct.SetEditExtraArgs(v)
					},
				})
			})
		})
		ui.Row(c).WidthPercent(100).Gap(8).Justify(ui.End).Children(func() {
			kit.KeycapButton(c, tok, act.Translate("Cancel"), kit.ButtonOpts{
				Height:       30,
				ReduceMotion: reduceMotion,
			}, aAct.CancelEditAgent)
			kit.PrimaryButton(c, tok, act.Translate("Save"), kit.ButtonOpts{
				Icon:         icons.Check,
				Height:       30,
				ReduceMotion: reduceMotion,
			}, aAct.SaveAgentConfig)
		})
	})
}

func renderCustomAgentConfigEditor(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentCLISettingsState,
	item uibridge.AgentCLISettingsItem,
	act uibridge.Actions,
	aAct uibridge.AgentCLISettingsActions,
	reduceMotion bool,
) {
	editName := ag.EditName
	editBin := ag.EditBinaryPath
	editMode := ag.EditCustomMode
	editPromptArgs := ag.EditPromptArgs
	editPtyArgs := ag.EditPtyArgs
	editExtra := ag.EditExtraArgs

	kit.Groove(c, tok, 12, 14, 10, styles.RadiusMD, func() {
		ui.Text(c, act.Translate("Configure")+" · "+item.Name).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary)
		ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.End).Children(func() {
			renderLabeledAgentField(c, tok, act.Translate("Display name"), 1, func() {
				kit.TextField(c, tok, editName, kit.TextFieldOpts{
					Label:       act.Translate("Display name"),
					Placeholder: "My Custom Agent",
					Height:      36,
					OnChange: func(v string) {
						editName = v
						aAct.SetEditName(v)
					},
				})
			})
			renderLabeledAgentField(c, tok, act.Translate("Binary path"), 2, func() {
				kit.TextField(c, tok, editBin, kit.TextFieldOpts{
					Label:       act.Translate("Binary path"),
					Placeholder: "/usr/local/bin/my-agent",
					Icon:        icons.Cpu,
					Height:      36,
					OnChange: func(v string) {
						editBin = v
						aAct.SetEditBinaryPath(v)
					},
				})
			})
			kit.KeycapButton(c, tok, act.Translate("Browse…"), kit.ButtonOpts{
				Icon:         icons.Folder,
				Height:       36,
				ReduceMotion: reduceMotion,
			}, aAct.PickEditBinaryPath)
		})
		ui.Row(c).WidthPercent(100).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, act.Translate("Execution mode")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextSecondary)
			kit.SegmentedGroove(c, tok, []kit.SegmentItem{
				{Label: act.Translate("PTY only")},
				{Label: act.Translate("Prompt flag")},
				{Label: act.Translate("ACP")},
			}, editMode, false, true, reduceMotion, func(m int) {
				editMode = m
				aAct.SetEditCustomMode(m)
			})
		})
		if editMode == 1 || editMode == 2 {
			lbl := act.Translate("Prompt arguments")
			ph := "-p {{prompt}} --output-format stream-json"
			if editMode == 2 {
				lbl = act.Translate("ACP arguments (optional)")
				ph = "acp"
			}
			renderLabeledAgentField(c, tok, lbl, 0, func() {
				kit.TextField(c, tok, editPromptArgs, kit.TextFieldOpts{
					Label:       lbl,
					Placeholder: ph,
					Height:      36,
					OnChange: func(v string) {
						editPromptArgs = v
						aAct.SetEditPromptArgs(v)
					},
				})
			})
		}
		ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
			renderLabeledAgentField(c, tok, act.Translate("PTY arguments (optional)"), 1, func() {
				kit.TextField(c, tok, editPtyArgs, kit.TextFieldOpts{
					Label:       act.Translate("PTY arguments (optional)"),
					Placeholder: "--interactive",
					Height:      36,
					OnChange: func(v string) {
						editPtyArgs = v
						aAct.SetEditPtyArgs(v)
					},
				})
			})
			renderLabeledAgentField(c, tok, act.Translate("Extra arguments (optional)"), 1, func() {
				kit.TextField(c, tok, editExtra, kit.TextFieldOpts{
					Label:       act.Translate("Extra arguments (optional)"),
					Placeholder: "--verbose",
					Height:      36,
					OnChange: func(v string) {
						editExtra = v
						aAct.SetEditExtraArgs(v)
					},
				})
			})
		})
		ui.Row(c).WidthPercent(100).Gap(8).Justify(ui.End).Children(func() {
			kit.KeycapButton(c, tok, act.Translate("Cancel"), kit.ButtonOpts{
				Height:       30,
				ReduceMotion: reduceMotion,
			}, aAct.CancelEditAgent)
			kit.PrimaryButton(c, tok, act.Translate("Save"), kit.ButtonOpts{
				Icon:         icons.Check,
				Height:       30,
				Disabled:     strings.TrimSpace(editBin) == "",
				ReduceMotion: reduceMotion,
			}, aAct.SaveAgentConfig)
		})
	})
}

func renderAgentCustomForm(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentCLISettingsState,
	act uibridge.Actions,
	aAct uibridge.AgentCLISettingsActions,
	reduceMotion bool,
) {
	draftName := ag.DraftName
	draftBinary := ag.DraftBinary
	draftMode := ag.DraftMode
	draftPromptArgs := ag.DraftPromptArgs
	draftPtyArgs := ag.DraftPtyArgs

	kit.Groove(c, tok, 12, 14, 10, styles.RadiusMD, func() {
		ui.Text(c, act.Translate("Add custom AI Agent")).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary)
		ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.End).Children(func() {
			renderLabeledAgentField(c, tok, act.Translate("Display name"), 1, func() {
				kit.TextField(c, tok, draftName, kit.TextFieldOpts{
					Label:       act.Translate("Display name"),
					Placeholder: "My Custom Agent",
					Height:      36,
					OnChange: func(v string) {
						draftName = v
						aAct.SetDraftName(v)
					},
				})
			})
			renderLabeledAgentField(c, tok, act.Translate("Binary path"), 2, func() {
				kit.TextField(c, tok, draftBinary, kit.TextFieldOpts{
					Label:       act.Translate("Binary path"),
					Placeholder: "/usr/local/bin/my-agent",
					Icon:        icons.Cpu,
					Height:      36,
					OnChange: func(v string) {
						draftBinary = v
						aAct.SetDraftBinary(v)
					},
				})
			})
			kit.KeycapButton(c, tok, act.Translate("Browse…"), kit.ButtonOpts{
				Icon:         icons.Folder,
				Height:       36,
				ReduceMotion: reduceMotion,
			}, aAct.PickDraftBinary)
		})

		ui.Row(c).WidthPercent(100).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, act.Translate("Execution mode")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextSecondary)
			kit.SegmentedGroove(c, tok, []kit.SegmentItem{
				{Label: act.Translate("PTY only")},
				{Label: act.Translate("Prompt flag")},
				{Label: act.Translate("ACP")},
			}, draftMode, false, true, reduceMotion, func(m int) {
				draftMode = m
				aAct.SetDraftMode(m)
			})
		})

		if draftMode == 1 || draftMode == 2 {
			lbl := act.Translate("Prompt arguments")
			ph := "-p {{prompt}} --output-format stream-json"
			if draftMode == 2 {
				lbl = act.Translate("ACP arguments (optional)")
				ph = "acp"
			}
			renderLabeledAgentField(c, tok, lbl, 0, func() {
				kit.TextField(c, tok, draftPromptArgs, kit.TextFieldOpts{
					Label:       lbl,
					Placeholder: ph,
					Height:      36,
					OnChange: func(v string) {
						draftPromptArgs = v
						aAct.SetDraftPromptArgs(v)
					},
				})
			})
		}

		renderLabeledAgentField(c, tok, act.Translate("PTY arguments (optional)"), 0, func() {
			kit.TextField(c, tok, draftPtyArgs, kit.TextFieldOpts{
				Label:       act.Translate("PTY arguments (optional)"),
				Placeholder: "--interactive",
				Height:      36,
				OnChange: func(v string) {
					draftPtyArgs = v
					aAct.SetDraftPtyArgs(v)
				},
			})
		})

		ui.Row(c).WidthPercent(100).Gap(8).Justify(ui.End).Children(func() {
			kit.KeycapButton(c, tok, act.Translate("Cancel"), kit.ButtonOpts{
				Height:       32,
				ReduceMotion: reduceMotion,
			}, func() {
				aAct.SetAddFormOpen(false)
			})
			kit.PrimaryButton(c, tok, act.Translate("Add Agent"), kit.ButtonOpts{
				Icon:         icons.Plus,
				Height:       32,
				Disabled:     strings.TrimSpace(draftName) == "" || strings.TrimSpace(draftBinary) == "",
				ReduceMotion: reduceMotion,
			}, aAct.AddCustomAgent)
		})
	})
}
