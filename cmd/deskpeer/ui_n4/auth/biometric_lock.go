package auth

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// RenderBiometricLock draws the top-anchored N4 Windows Hello unlock gate shown
// on startup or after hiding to the tray when biometric unlock is enabled.
func RenderBiometricLock(c *ui.Context, tok styles.Tokens, st uibridge.AppState, act uibridge.Actions, reduceMotion bool) {
	bio := st.BiometricLock
	ui.Scroll(c).WidthPercent(100).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).WidthPercent(100).AlignItems(ui.Center).Padding(authTopInset, 24, 24, 24).Children(func() {
			ui.Column(c).WidthPercent(100).MaxWidth(452).Gap(12).Children(func() {
				kit.HeroCard(c, tok, 24, 26, 16, func() {
					ui.Row(c).WidthPercent(100).Gap(12).AlignItems(ui.Center).Children(func() {
						mark := ui.Column(c).Width(42).Height(42).Radius(styles.RadiusMD).Center().Shrink(0)
						styles.ApplySurface(mark, tok, styles.SurfacePrimary, false, false).Children(func() {
							ui.Image(c, icons.BrandGinkgoSVG(tok.Dark)).Size(28, 28).Fit(ui.Contain)
						})
						ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							ui.Text(c, act.Translate("Unlock DeskPeer with Windows Hello")).
								FontSize(styles.TextLG).FontWeight(600).TextColor(tok.ColorTextPrimary)
							sub := act.Translate("Verify with Windows Hello Face, Fingerprint, or PIN to access your devices.")
							if bio.Email != "" {
								sub = bio.Email
							}
							ui.Text(c, sub).FontSize(styles.TextSM).TextColor(tok.ColorTextSecondary).LineHeight(1.35)
						})
					})

					if bio.ErrorText != "" {
						kit.Banner(c, tok, icons.Alert, act.Translate("Verification required"), bio.ErrorText, styles.ToneDanger, nil)
					} else {
						desc := act.Translate("Verify with Windows Hello Face, Fingerprint, or PIN to access your devices.")
						if bio.HasFace {
							desc = act.Translate("Look at your laptop camera or use your Fingerprint / PIN to unlock DeskPeer.")
						}
						kit.Groove(c, tok, 14, 14, 8, styles.RadiusMD, func() {
							ui.Row(c).WidthPercent(100).Gap(10).AlignItems(ui.Center).Children(func() {
								ui.Icon(c, icons.SVG(icons.Shield)).Size(float32(icons.SizeMD), float32(icons.SizeMD)).TextColor(tok.ColorTextPrimary).Shrink(0)
								ui.Text(c, desc).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).LineHeight(1.4).Grow(1)
							})
						})
					}

					ctaLabel := act.Translate("Verify with Windows Hello")
					if bio.Busy {
						ctaLabel = act.Translate("Verifying…")
					}
					kit.PrimaryButton(c, tok, ctaLabel, kit.ButtonOpts{
						Icon:         icons.Shield,
						Height:       42,
						Radius:       styles.RadiusMD,
						Disabled:     bio.Busy,
						FullWidth:    true,
						ReduceMotion: reduceMotion,
					}, act.PromptBiometricUnlock)

					kit.KeycapButton(c, tok, act.Translate("Sign in with password instead"), kit.ButtonOpts{
						Icon:         icons.Key,
						Height:       36,
						Radius:       styles.RadiusMD,
						Disabled:     bio.Busy,
						FullWidth:    true,
						ReduceMotion: reduceMotion,
					}, act.FallbackBiometricPassword)
				})
			})
		})
	})
}
