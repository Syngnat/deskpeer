package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

func (cs *controllerSession) renderLegacyAgentModelEffortChips(
	c *ui.Context,
	p palette,
	st uibridge.AgentSessionState,
	activeOpt uibridge.AgentOption,
	hasOpt bool,
	height float32,
	openAbove bool,
) {
	if !hasOpt || st.SelectedAgentID == "" {
		return
	}
	if height <= 0 {
		height = 26
	}
	disabled := !activeOpt.Selectable() || st.Running
	pillLabel := uibridge.FormatAgentModelEffortPillLabel(activeOpt, st.SelectedModel, st.SelectedEffort, tr)
	hasOverride := strings.TrimSpace(st.SelectedModel) != "" || strings.TrimSpace(st.SelectedEffort) != ""

	btn := ui.ButtonBase(c).
		Key("legacy-agent-model-btn").
		Label(tr("Model")+": "+pillLabel).
		Tooltip(tr("Switch model")).
		Height(height).
		Padding(0, 9).
		Gap(5).
		Radius(999).
		Background(p.SurfaceSubtle).
		Border(1, p.Border).
		AlignItems(ui.Center).
		Shrink(0).
		Disabled(disabled)
	if disabled {
		btn.Opacity(0.45)
	} else if btn.Hovered() {
		btn.Background(p.SurfaceHover)
	}
	iconColor := p.TextMuted
	if hasOverride {
		iconColor = p.AccentOnSurface
	}
	btn.Children(func() {
		ui.Icon(c, icons.SVG(icons.Cpu)).Size(13, 13).TextColor(iconColor).Shrink(0)
		ui.Text(c, pillLabel).FontSize(12).FontWeight(600).TextColor(p.Text).SingleLine().TruncateMiddle().MaxWidth(210)
		ui.Icon(c, icons.SVG(icons.ChevronDown)).Size(12, 12).TextColor(p.TextMuted).Shrink(0)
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
			activeOpt,
			st.SelectedModel,
			st.SelectedEffort,
			tr,
			cs.selectAgentModel,
			cs.selectAgentEffort,
			cs.toggleAgentModelPicker,
		)
	}, popOpts)
}

func (cs *controllerSession) renderLegacyAgentModelEffortPanels(
	c *ui.Context,
	p palette,
	st uibridge.AgentSessionState,
	activeOpt uibridge.AgentOption,
	hasOpt bool,
) {
	if !hasOpt {
		return
	}
	if st.ModelPickerOpen {
		cs.renderLegacyAgentModelPicker(c, p, st, activeOpt)
	}
	if st.EffortPickerOpen {
		cs.renderLegacyAgentEffortPicker(c, p, st, activeOpt)
	}
}

func (cs *controllerSession) renderLegacyAgentModelPicker(
	c *ui.Context,
	p palette,
	st uibridge.AgentSessionState,
	opt uibridge.AgentOption,
) {
	query := strings.TrimSpace(st.ModelQuery)
	lowerQuery := strings.ToLower(query)

	ui.Column(c).Key("legacy-agent-model-picker").WidthPercent(100).Padding(8, 10).Gap(6).Radius(10).
		Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Icon(c, icons.SVG(icons.Cpu)).Size(13, 13).TextColor(p.AccentOnSurface)
			ui.Text(c, tr("Model")).FontSize(12).FontWeight(600).TextColor(p.Text).Grow(1)
			legacyAgentIconButton(c, p, 0, tr("Close"), agentBtnGhost, false, 22, cs.toggleAgentModelPicker)
		})

		ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
			draft := st.ModelQuery
			ui.Box(c).Key("legacy-agent-model-query").Grow(1).MinWidth(0).Padding(4, 8).Radius(7).
				Background(p.CardBG).Border(1, p.Border).Children(func() {
				inp := ui.TextInputBase(c, &draft).
					Label(tr("Model")).
					Placeholder(tr("Search models or enter custom model ID…")).
					WidthPercent(100).
					FontSize(12).
					TextColor(p.Text).
					PlaceholderColor(p.TextMuted).
					FocusRing(false)
				if inp.Changed() {
					cs.setAgentModelQuery(draft)
				}
			})
			if query != "" {
				legacyAgentIconButton(c, p, 0, tr("Use"), agentBtnSolidAccent, false, 28, func() {
					cs.selectAgentModel(query)
				})
			}
		})

		ui.Scroll(c).WidthPercent(100).MaxHeight(190).KeepScrollbars(true).Children(func() {
			ui.Column(c).WidthPercent(100).Gap(3).Children(func() {
				if lowerQuery == "" || strings.Contains(strings.ToLower(tr("Agent Default")), lowerQuery) || strings.Contains("default", lowerQuery) {
					defSub := tr("Follow remote Agent default configuration")
					if strings.TrimSpace(opt.DefaultModel) != "" {
						defSub = fmt.Sprintf("%s · %s", tr("Agent Default"), opt.DefaultModel)
					}
					cs.renderLegacyModelOptionRow(c, p, "default", tr("Agent Default"), "", defSub, st.SelectedModel == "", false, func() {
						cs.selectAgentModel("")
					})
				}
				selectedInCatalog := st.SelectedModel == ""
				for _, item := range uibridge.EffectiveAgentModels(opt) {
					m := item
					if strings.EqualFold(m.ID, st.SelectedModel) {
						selectedInCatalog = true
					}
					if lowerQuery != "" &&
						!strings.Contains(strings.ToLower(m.ID), lowerQuery) &&
						!strings.Contains(strings.ToLower(m.Label), lowerQuery) &&
						!strings.Contains(strings.ToLower(m.Description), lowerQuery) {
						continue
					}
					title := nonEmptyString(m.Label, m.ID)
					idHint := ""
					if !strings.EqualFold(title, m.ID) {
						idHint = m.ID
					}
					cs.renderLegacyModelOptionRow(
						c, p, m.ID, title, idHint, m.Description,
						strings.EqualFold(st.SelectedModel, m.ID),
						strings.EqualFold(m.ID, opt.DefaultModel),
						func() { cs.selectAgentModel(m.ID) },
					)
				}
				if !selectedInCatalog && strings.TrimSpace(st.SelectedModel) != "" &&
					(lowerQuery == "" || strings.Contains(strings.ToLower(st.SelectedModel), lowerQuery)) {
					cur := st.SelectedModel
					cs.renderLegacyModelOptionRow(c, p, "custom", cur, "", tr("Custom model"), true, false, func() {
						cs.selectAgentModel(cur)
					})
				}
			})
		})
	})
}

func (cs *controllerSession) renderLegacyModelOptionRow(
	c *ui.Context,
	p palette,
	key string,
	title string,
	monoID string,
	subtitle string,
	selected bool,
	isDefault bool,
	onClick func(),
) {
	btn := ui.ButtonBase(c).Key("legacy-model-opt-"+key).Label(title).WidthPercent(100).Padding(6, 8).Gap(8).Radius(7).AlignItems(ui.Center)
	if selected {
		btn.Background(p.AccentSoft).Border(1, p.AccentSoftBorder)
	} else if btn.Hovered() {
		btn.Background(p.SurfaceHover)
	}
	btn.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, title).FontSize(12).FontWeight(600).TextColor(p.Text).SingleLine().TruncateMiddle()
				if monoID != "" {
					ui.Text(c, monoID).Font("monospace").FontSize(11).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
				}
			})
			if strings.TrimSpace(subtitle) != "" {
				ui.Text(c, subtitle).FontSize(11).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
			}
		})
		if isDefault {
			pillBadge(c, p, tr("Default"), badgeNeutral)
		}
		if selected {
			ui.Icon(c, icons.SVG(icons.Check)).Size(13, 13).TextColor(p.AccentOnSurface)
		}
	})
	if btn.Clicked() && onClick != nil {
		onClick()
	}
}

func (cs *controllerSession) renderLegacyAgentEffortPicker(
	c *ui.Context,
	p palette,
	st uibridge.AgentSessionState,
	opt uibridge.AgentOption,
) {
	efforts, defEffort := uibridge.EffectiveAgentModelEfforts(opt, st.SelectedModel)
	if len(efforts) == 0 {
		return
	}
	ui.Column(c).Key("legacy-agent-effort-picker").WidthPercent(100).Padding(8, 10).Gap(6).Radius(10).
		Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Icon(c, icons.SVG(icons.Sliders)).Size(13, 13).TextColor(p.AccentOnSurface)
			ui.Text(c, tr("Reasoning effort")).FontSize(12).FontWeight(600).TextColor(p.Text).Grow(1)
			legacyAgentIconButton(c, p, 0, tr("Close"), agentBtnGhost, false, 22, cs.toggleAgentEffortPicker)
		})
		ui.Row(c).WidthPercent(100).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
			defLabel := tr("Agent Default")
			if defEffort != "" {
				defLabel = fmt.Sprintf("%s (%s)", tr("Default"), uibridge.FormatAgentEffortLabel(defEffort, tr))
			}
			defVar := agentBtnSubtle
			if st.SelectedEffort == "" {
				defVar = agentBtnSoftAccent
			}
			legacyAgentIconButton(c, p, 0, defLabel, defVar, false, 26, func() { cs.selectAgentEffort("") })
			for _, item := range efforts {
				eff := item
				v := agentBtnSubtle
				if strings.EqualFold(st.SelectedEffort, eff) {
					v = agentBtnSoftAccent
				}
				legacyAgentIconButton(c, p, 0, uibridge.FormatAgentEffortLabel(eff, tr), v, false, 26, func() {
					cs.selectAgentEffort(eff)
				})
			}
		})
	})
}
