package session

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderAgentAttachMenuButton(
	c *ui.Context,
	tok styles.Tokens,
	disabled bool,
	act uibridge.SessionActions,
	_ bool,
) {
	label := act.Translate("Attach")
	btn := ui.ButtonBase(c).
		Key("agent-attach-btn").
		Label(label).
		Tooltip(label).
		Size(26, 26).
		Radius(styles.RadiusPill).
		Center().
		Shrink(0).
		Disabled(disabled)
	if disabled {
		btn.Opacity(0.45)
	}
	styles.ApplySurface(btn, tok, styles.SurfaceKeycap, btn.Hovered(), btn.Focused()).Children(func() {
		ui.Icon(c, icons.SVG(icons.FileUpload)).Size(14, 14).TextColor(tok.ColorTextSecondary)
	})
	localTitle := act.Translate("Local files (This device)")
	localDesc := act.Translate("Choose images or files from this computer to upload")
	remoteTitle := act.Translate("Remote PC files (Host)")
	remoteDesc := act.Translate("Browse and attach files already on the remote computer")
	btn.PopoverMenuButton(func(m *ui.Menu) {
		renderAttachMenuItem := func(ic icons.Name, title, desc string) bool {
			return m.Item(title).Subtitle(desc).Content(func(x ui.MenuItemContent) {
				ui.Row(x.Context).WidthPercent(100).AlignItems(ui.Center).Gap(10).Children(func() {
					ui.Icon(x.Context, icons.SVG(ic)).Size(15, 15).TextColor(x.Text).Shrink(0)
					ui.Column(x.Context).Grow(1).Gap(2).Children(func() {
						ui.Text(x.Context, title).FontSize(styles.TextSM).FontWeight(500).TextColor(x.Text)
						ui.Text(x.Context, desc).FontSize(styles.TextXS).TextColor(x.Muted)
					})
				})
			}).Chosen()
		}
		if renderAttachMenuItem(icons.Laptop, localTitle, localDesc) && !disabled {
			act.Agent.PickAttachments()
		}
		if renderAttachMenuItem(icons.Monitor, remoteTitle, remoteDesc) && !disabled {
			act.Agent.Cockpit.OpenHostFilePicker()
		}
	}, ui.PopoverMenuButtonOptions{
		At:   ui.AnchorTopStart,
		Self: ui.AnchorBottomStart,
		Panel: func(panel ui.Element) {
			panel.Padding(6, 6).Radius(styles.RadiusMD).MinWidth(300)
		},
		Item: func(item ui.Element) {
			item.Padding(8, 12).Radius(styles.RadiusSM)
		},
	})
}

func renderAgentComposerModeMenu(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	opt uibridge.AgentOption,
	act uibridge.SessionActions,
) {
	activeMode := ag.SelectedMode
	if activeMode == "" && len(opt.Modes) > 0 {
		activeMode = opt.Modes[0]
	}
	activeTier := uibridge.NormalizeAgentModeTier(activeMode)
	modeLabel := uibridge.FormatAgentModeLabel(activeTier, act.Translate)
	disabled := !opt.Selectable() || ag.Running
	tip := act.Translate("Agent mode")
	if ag.Running {
		tip = act.Translate("Available after current turn finishes")
	}
	btn := ui.ButtonBase(c).
		Key("agent-mode-menu").
		Label(act.Translate("Agent mode")+": "+modeLabel).
		Tooltip(tip).
		Height(26).
		Padding(0, 9).
		Gap(4).
		Radius(styles.RadiusPill).
		AlignItems(ui.Center).
		Shrink(0).
		Disabled(disabled)
	if disabled {
		btn.Opacity(0.45)
	}
	labelColor := tok.ColorTextPrimary
	chevColor := tok.ColorTextMuted
	if activeTier == uibridge.AgentModeFullAccess {
		labelColor = tok.ColorWarning
		chevColor = tok.ColorWarning
	}
	styles.ApplySurface(btn, tok, styles.SurfaceKeycap, btn.Hovered(), btn.Focused()).Children(func() {
		ui.Text(c, modeLabel).FontSize(styles.TextXS).FontWeight(600).TextColor(labelColor).SingleLine()
		ui.Icon(c, icons.SVG(icons.ChevronDown)).Size(12, 12).TextColor(chevColor).Shrink(0)
	})
	options := uibridge.AgentPermissionModeOptions(act.Translate)
	btn.PopoverMenuButton(func(m *ui.Menu) {
		for _, item := range options {
			entry := item
			selected := activeTier == entry.ID
			wireVal := uibridge.ResolveAgentModeWireValue(entry.ID, opt.Modes)
			mi := m.Item(entry.Title).Subtitle(entry.Description).Content(func(x ui.MenuItemContent) {
				titleColor := x.Text
				descColor := x.Muted
				checkColor := x.Text
				if entry.Dangerous && !x.Highlighted {
					titleColor = tok.ColorWarning
					descColor = tok.ColorWarning
					checkColor = tok.ColorWarning
				}
				ui.Row(x.Context).WidthPercent(100).AlignItems(ui.Center).Gap(12).Children(func() {
					ui.Column(x.Context).Grow(1).Gap(2).Children(func() {
						ui.Text(x.Context, entry.Title).FontSize(styles.TextSM).FontWeight(500).TextColor(titleColor)
						ui.Text(x.Context, entry.Description).FontSize(styles.TextXS).TextColor(descColor)
					})
					if selected {
						ui.Icon(x.Context, icons.SVG(icons.Check)).Size(14, 14).TextColor(checkColor).Shrink(0)
					}
				})
			})
			if mi.Chosen() {
				act.Agent.SelectMode(wireVal)
			}
		}
	}, ui.PopoverMenuButtonOptions{
		At:   ui.AnchorTopStart,
		Self: ui.AnchorBottomStart,
		Panel: func(panel ui.Element) {
			panel.Padding(6, 6).Radius(styles.RadiusMD).MinWidth(320)
		},
		Item: func(item ui.Element) {
			item.Padding(8, 12).Radius(styles.RadiusSM)
		},
	})
}
