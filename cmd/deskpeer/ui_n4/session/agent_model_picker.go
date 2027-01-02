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

func renderAgentModelEffortChips(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	opt uibridge.AgentOption,
	hasOpt bool,
	act uibridge.SessionActions,
	reduceMotion bool,
	openAbove bool,
) {
	if !hasOpt || ag.SelectedAgentID == "" {
		return
	}
	_ = reduceMotion
	aAct := act.Agent
	disabled := !opt.Selectable() || ag.Running
	pillLabel := uibridge.FormatAgentModelEffortPillLabel(opt, ag.SelectedModel, ag.SelectedEffort, act.Translate)
	hasOverride := strings.TrimSpace(ag.SelectedModel) != "" || strings.TrimSpace(ag.SelectedEffort) != ""

	btn := ui.ButtonBase(c).
		Key("agent-model-btn").
		Label(act.Translate("Model")+": "+pillLabel).
		Tooltip(act.Translate("Switch model")).
		Height(26).
		Padding(0, 9).
		Gap(5).
		Radius(styles.RadiusPill).
		AlignItems(ui.Center).
		Shrink(0).
		Disabled(disabled)
	if disabled {
		btn.Opacity(0.45)
	}
	kind := styles.SurfaceKeycap
	fg := tok.ColorTextPrimary
	iconFG := tok.ColorTextMuted
	if hasOverride {
		iconFG = tok.ColorFocusRingSolid
	}
	styles.ApplySurface(btn, tok, kind, btn.Hovered(), btn.Focused()).Children(func() {
		ui.Icon(c, icons.SVG(icons.Cpu)).Size(13, 13).TextColor(iconFG).Shrink(0)
		ui.Text(c, pillLabel).FontSize(styles.TextXS).FontWeight(600).TextColor(fg).SingleLine().TruncateMiddle().MaxWidth(210)
		ui.Icon(c, icons.SVG(icons.ChevronDown)).Size(12, 12).TextColor(tok.ColorTextMuted).Shrink(0)
	})

	popOpts := ui.PopoverMenuButtonOptions{
		At:   ui.AnchorBottomStart,
		Self: ui.AnchorTopStart,
	}
	if openAbove {
		popOpts = ui.PopoverMenuButtonOptions{
			At:   ui.AnchorTopStart,
			Self: ui.AnchorBottomStart,
		}
	}
	btn.PopoverMenuButton(func(m *ui.Menu) {
		uibridge.PopulateAgentModelEffortMenu(
			m,
			opt,
			ag.SelectedModel,
			ag.SelectedEffort,
			act.Translate,
			aAct.SelectModel,
			aAct.SelectEffort,
			aAct.ToggleModelPicker,
		)
	}, popOpts)
}

func renderAgentModelPickerPanel(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	opt uibridge.AgentOption,
	hasOpt bool,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	if !ag.ModelPickerOpen || !hasOpt {
		return
	}
	aAct := act.Agent
	query := strings.TrimSpace(ag.ModelQuery)
	lowerQuery := strings.ToLower(query)

	kit.Groove(c, tok, 8, 10, 6, styles.RadiusSM, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Icon(c, icons.SVG(icons.Cpu)).Size(13, 13).TextColor(tok.ColorFocusRingSolid)
			ui.Text(c, act.Translate("Model")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1)
			ui.Text(c, act.Translate("Esc to dismiss")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
			kit.KeycapButton(c, tok, act.Translate("Close"), kit.ButtonOpts{
				Key:          "agent-model-close",
				Height:       22,
				ReduceMotion: reduceMotion,
			}, aAct.ToggleModelPicker)
		})

		ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Key("agent-model-query-wrap").Grow(1).MinWidth(0).Children(func() {
				kit.TextField(c, tok, ag.ModelQuery, kit.TextFieldOpts{
					Label:       act.Translate("Model"),
					Placeholder: act.Translate("Search models or enter custom model ID…"),
					Height:      30,
					Icon:        icons.Search,
					OnChange:    aAct.ChangeModelQuery,
				}).WidthPercent(100)
			})
			if query != "" {
				kit.PrimaryButton(c, tok, act.Translate("Use"), kit.ButtonOpts{
					Key:          "agent-model-apply-custom",
					Height:       30,
					ReduceMotion: reduceMotion,
				}, func() {
					aAct.SelectModel(query)
				})
			}
		})

		ui.Scroll(c).WidthPercent(100).MaxHeight(200).KeepScrollbars(true).ScrollbarStyle(styles.ScrollbarStyle(tok, false)).Children(func() {
			renderAgentModelPickerList(c, tok, ag, opt, query, lowerQuery, act.Translate, aAct)
		})
	})
}

func renderAgentModelPickerList(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	opt uibridge.AgentOption,
	query, lowerQuery string,
	tr func(string) string,
	aAct uibridge.AgentSessionActions,
) {
	ui.Column(c).WidthPercent(100).Gap(3).Children(func() {
		if lowerQuery == "" || strings.Contains(strings.ToLower(tr("Agent Default")), lowerQuery) || strings.Contains("default", lowerQuery) {
			defSub := tr("Follow remote Agent default configuration")
			if strings.TrimSpace(opt.DefaultModel) != "" {
				defSub = fmt.Sprintf("%s · %s", tr("Agent Default"), opt.DefaultModel)
			}
			ui.Box(c).Key("agent-model-opt-default").WidthPercent(100).Children(func() {
				kit.ListRow(c, tok, tr("Agent Default"), ag.SelectedModel == "", func() {
					aAct.SelectModel("")
				}, func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
						ui.Text(c, tr("Agent Default")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary)
						ui.Text(c, defSub).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine().TruncateMiddle()
					})
					if ag.SelectedModel == "" {
						ui.Icon(c, icons.SVG(icons.Check)).Size(14, 14).TextColor(tok.ColorFocusRingSolid)
					}
				})
			})
		}

		selectedInCatalog := ag.SelectedModel == ""
		matchCount := 0
		models := uibridge.EffectiveAgentModels(opt)
		for _, item := range models {
			m := item
			if strings.EqualFold(m.ID, ag.SelectedModel) {
				selectedInCatalog = true
			}
			if lowerQuery != "" &&
				!strings.Contains(strings.ToLower(m.ID), lowerQuery) &&
				!strings.Contains(strings.ToLower(m.Label), lowerQuery) &&
				!strings.Contains(strings.ToLower(m.Description), lowerQuery) {
				continue
			}
			matchCount++
			renderAgentModelCatalogItem(c, tok, m, opt.DefaultModel, ag.SelectedModel, tr, aAct)
		}

		if !selectedInCatalog && strings.TrimSpace(ag.SelectedModel) != "" &&
			(lowerQuery == "" || strings.Contains(strings.ToLower(ag.SelectedModel), lowerQuery)) {
			cur := ag.SelectedModel
			matchCount++
			ui.Box(c).Key("agent-model-opt-custom").WidthPercent(100).Children(func() {
				kit.ListRow(c, tok, cur, true, func() {
					aAct.SelectModel(cur)
				}, func() {
					ui.Text(c, cur).Font(styles.FontMono).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1).SingleLine().TruncateMiddle()
					kit.StatusPill(c, tok, tr("Custom model"), styles.ToneAccent, false)
					ui.Icon(c, icons.SVG(icons.Check)).Size(14, 14).TextColor(tok.ColorFocusRingSolid)
				})
			})
		}

		if len(models) == 0 && query == "" {
			ui.Text(c, tr("No host model list discovered; enter any model ID above to override.")).
				FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
		} else if matchCount == 0 && query != "" {
			ui.Text(c, tr("No matching models — click Use to apply this custom model ID.")).
				FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
		}
	})
}

func renderAgentModelCatalogItem(
	c *ui.Context,
	tok styles.Tokens,
	m uibridge.AgentModelOption,
	defaultModel, selectedModel string,
	tr func(string) string,
	aAct uibridge.AgentSessionActions,
) {
	active := strings.EqualFold(selectedModel, m.ID)
	title := nonEmptyString(strings.TrimSpace(m.Label), m.ID)
	ui.Box(c).Key("agent-model-opt-" + m.ID).WidthPercent(100).Children(func() {
		kit.ListRow(c, tok, title, active, func() {
			aAct.SelectModel(m.ID)
		}, func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, title).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary).SingleLine().TruncateMiddle()
					if !strings.EqualFold(title, m.ID) {
						ui.Text(c, m.ID).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine().TruncateMiddle()
					}
				})
				if strings.TrimSpace(m.Description) != "" {
					ui.Text(c, m.Description).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine().TruncateMiddle()
				}
			})
			if strings.EqualFold(m.ID, defaultModel) {
				kit.StatusPill(c, tok, tr("Default"), styles.ToneNeutral, false)
			}
			if active {
				ui.Icon(c, icons.SVG(icons.Check)).Size(14, 14).TextColor(tok.ColorFocusRingSolid)
			}
		})
	})
}

func renderAgentEffortPickerPanel(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	opt uibridge.AgentOption,
	hasOpt bool,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	if !ag.EffortPickerOpen || !hasOpt {
		return
	}
	efforts, defEffort := uibridge.EffectiveAgentModelEfforts(opt, ag.SelectedModel)
	if len(efforts) == 0 {
		return
	}
	aAct := act.Agent

	kit.Groove(c, tok, 8, 10, 6, styles.RadiusSM, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Icon(c, icons.SVG(icons.Sliders)).Size(13, 13).TextColor(tok.ColorFocusRingSolid)
			ui.Text(c, act.Translate("Reasoning effort")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1)
			kit.KeycapButton(c, tok, act.Translate("Close"), kit.ButtonOpts{
				Key:          "agent-effort-close",
				Height:       22,
				ReduceMotion: reduceMotion,
			}, aAct.ToggleEffortPicker)
		})

		ui.Row(c).WidthPercent(100).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
			defLabel := act.Translate("Agent Default")
			if defEffort != "" {
				defLabel = fmt.Sprintf("%s (%s)", act.Translate("Default"), uibridge.FormatAgentEffortLabel(defEffort, act.Translate))
			}
			defOpts := kit.ButtonOpts{
				Key:          "agent-effort-opt-default",
				Height:       26,
				Radius:       styles.RadiusPill,
				ReduceMotion: reduceMotion,
			}
			if ag.SelectedEffort == "" {
				kit.PrimaryButton(c, tok, defLabel, defOpts, func() { aAct.SelectEffort("") })
			} else {
				kit.KeycapButton(c, tok, defLabel, defOpts, func() { aAct.SelectEffort("") })
			}

			for _, item := range efforts {
				eff := item
				lbl := uibridge.FormatAgentEffortLabel(eff, act.Translate)
				active := strings.EqualFold(ag.SelectedEffort, eff)
				opts := kit.ButtonOpts{
					Key:          "agent-effort-opt-" + eff,
					Height:       26,
					Radius:       styles.RadiusPill,
					ReduceMotion: reduceMotion,
				}
				if active {
					kit.PrimaryButton(c, tok, lbl, opts, func() { aAct.SelectEffort(eff) })
				} else {
					kit.KeycapButton(c, tok, lbl, opts, func() { aAct.SelectEffort(eff) })
				}
			}
		})
	})
}
