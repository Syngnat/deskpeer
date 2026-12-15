package session

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderSoftwareAV1PromptModal(c *ui.Context, tok styles.Tokens, st uibridge.SessionState, act uibridge.SessionActions, reduceMotion bool) {
	if !st.SoftwareAV1PromptOpen {
		return
	}
	title := act.Translate("AV1 software encoding at high load")
	kit.ModalOverlay(c, tok, title, true, act.DismissSoftwareAV1Prompt, func() {
		ui.Box(c).Width(420).MaxWidthPercent(90).Children(func() {
			kit.HeroCard(c, tok, 22, 22, 14, func() {
				ui.Row(c).WidthPercent(100).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icons.SVG(icons.Alert)).Size(20, 20).TextColor(tok.ColorWarning)
					ui.Text(c, title).FontSize(styles.TextMD).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1)
				})
				ui.Text(c, st.SoftwareAV1PromptDetail).
					FontSize(styles.TextSM).TextColor(tok.ColorTextSecondary).LineHeight(1.45)
				ui.Row(c).WidthPercent(100).Gap(8).Justify(ui.End).Children(func() {
					kit.KeycapButton(c, tok, act.Translate("Keep AV1 software"), kit.ButtonOpts{Height: 34, ReduceMotion: reduceMotion}, act.DismissSoftwareAV1Prompt)
					kit.PrimaryButton(c, tok, act.Translate("Switch to hardware HEVC"), kit.ButtonOpts{Height: 34, ReduceMotion: reduceMotion}, act.SwitchToHardwareHEVC)
				})
			})
		})
	})
}
