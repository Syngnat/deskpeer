package settings

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderAppearancePanel(c *ui.Context, tok styles.Tokens, st uibridge.AppState, act uibridge.Actions, reduceMotion bool) {
	// Card 1: Theme Preset & Account Sync (compact tactile SegmentedGroove with luminous white thumb!)
	kit.Card(c, tok, 20, 22, 14, func() {
		kit.SectionHeader(c, tok,
			act.Translate("Theme Preset & Account Sync"),
			act.Translate("Switch live between 12T Optical, N4 Ceramic, and Minimal surfaces."),
			func() {
				kit.StatusPill(c, tok, fmt.Sprintf("%s · %s", strings.ToUpper(st.ActivePresetID), act.Translate("Active")), styles.ToneSuccess, true)
			},
		)

		items := make([]kit.SegmentItem, 0, len(st.Presets))
		activeIdx := 0
		activeDesc := ""
		for i, opt := range st.Presets {
			items = append(items, kit.SegmentItem{Label: opt.Name})
			if opt.Active {
				activeIdx = i
				activeDesc = opt.Description
			}
		}
		ui.Row(c).WidthPercent(100).Children(func() {
			kit.SegmentedGroove(c, tok, items, activeIdx, false, true, reduceMotion, func(i int) {
				if i >= 0 && i < len(st.Presets) && !st.Presets[i].Active {
					act.SelectThemePreset(st.Presets[i].ID)
				}
			})
		})

		kit.GrooveRow(c, tok, 10, 14, 10, styles.RadiusMD, func() {
			ui.Box(c).Width(7).Height(7).Radius(styles.RadiusPill).Background(tok.ColorSuccessIndicator).Shrink(0)
			desc := activeDesc
			if desc == "" {
				desc = act.Translate("Account preferences automatically sync across your Desktop, Android, and iOS devices.")
			}
			ui.Text(c, desc).FontSize(styles.TextSM).TextColor(tok.ColorTextSecondary).Grow(1).LineHeight(1.4)
		})
	})

	// Card 2: Color Appearance & Display Language (compact right-aligned SegmentedGrooves matching D04!)
	kit.Card(c, tok, 20, 22, 14, func() {
		kit.SectionHeader(c, tok,
			act.Translate("Appearance & Display Language"),
			act.Translate("Follow OS dark/light mode or lock to a preferred surface tone."),
			nil,
		)

		kit.GrooveRow(c, tok, 10, 14, 12, styles.RadiusMD, func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, act.Translate("Color mode")).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary)
				ui.Text(c, act.Translate("Synced with your account preference.")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
			})
			kit.SegmentedGroove(c, tok, []kit.SegmentItem{
				{Label: act.Translate("Follow system")},
				{Label: act.Translate("Light")},
				{Label: act.Translate("Dark")},
			}, st.AppearanceMode, false, true, reduceMotion, act.SetAppearanceMode)
		})

		kit.GrooveRow(c, tok, 10, 14, 12, styles.RadiusMD, func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, act.Translate("Display language")).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary)
				ui.Text(c, act.Translate("Applies immediately across all panels.")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
			})
			kit.SegmentedGroove(c, tok, []kit.SegmentItem{
				{Label: act.Translate("Follow system")},
				{Label: "简体中文"},
				{Label: "English"},
			}, st.LanguageIdx, false, true, reduceMotion, act.SetLanguageIdx)
		})
	})
}

func renderNetworkPanel(c *ui.Context, tok styles.Tokens, st uibridge.AppState, act uibridge.Actions, reduceMotion bool) {
	s := st.Settings
	kit.Card(c, tok, 20, 22, 14, func() {
		sigTone := styles.ToneNeutral
		sigLbl := act.Translate("Offline")
		if st.Signal.Online {
			sigTone = styles.ToneSuccess
			sigLbl = fmt.Sprintf("%s · %dms", act.Translate("Connected"), st.Signal.RTTMs)
		}
		kit.SectionHeader(c, tok,
			act.Translate("Signaling Server"),
			act.Translate("Point to your self-hosted signaling endpoint or test latency."),
			func() {
				kit.StatusPill(c, tok, sigLbl, sigTone, true)
			},
		)

		ui.Column(c).WidthPercent(100).Gap(5).Children(func() {
			ui.Text(c, act.Translate("Signaling Server URL (Optional)")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary)
			ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
				kit.TextField(c, tok, s.ServerURLInput, kit.TextFieldOpts{
					Label:       act.Translate("Signaling Server URL (Optional)"),
					Placeholder: "https://signal.syngnat.top",
					Icon:        icons.Server,
					Height:      38,
					OnChange:    act.Settings.SetServerURLInput,
					OnSubmit:    act.Settings.ApplyServerURL,
				}).Grow(1)
				kit.KeycapButton(c, tok, act.Translate("Apply"), kit.ButtonOpts{Height: 38, ReduceMotion: reduceMotion}, act.Settings.ApplyServerURL)
				kit.KeycapButton(c, tok, act.Translate("Default"), kit.ButtonOpts{Height: 38, ReduceMotion: reduceMotion}, act.Settings.ResetDefaultServerURL)
			})
		})
	})

	renderCustomICECard(c, tok, s, act, reduceMotion)
	renderUpdateProxyCard(c, tok, s, act, reduceMotion)

	kit.Card(c, tok, 20, 22, 14, func() {
		kit.SectionHeader(c, tok,
			act.Translate("Window & System Tray Behavior"),
			act.Translate("Choose what happens when clicking the main window close button."),
			nil,
		)
		kit.GrooveRow(c, tok, 10, 14, 12, styles.RadiusMD, func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, act.Translate("Close button action")).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary)
				ui.Text(c, act.Translate("Minimize to tray keeps local unattended hosting available.")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
			})
			kit.SegmentedGroove(c, tok, []kit.SegmentItem{
				{Label: act.Translate("Hide to tray")},
				{Label: act.Translate("Quit app")},
			}, s.CloseBehavior, false, true, reduceMotion, act.Settings.SetCloseBehavior)
		})
	})
}
