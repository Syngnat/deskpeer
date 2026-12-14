package settings

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderAccountPasswordCard(c *ui.Context, tok styles.Tokens, st uibridge.AppState, act uibridge.Actions, reduceMotion bool) {
	if !st.SignedIn {
		return
	}
	s := st.Settings
	kit.Card(c, tok, 20, 22, 14, func() {
		kit.SectionHeader(c, tok,
			act.Translate("Account Password"),
			act.Translate("Update your DeskPeer account password. Changing it signs out other active sessions."),
			func() {
				if s.AccountEmail != "" {
					kit.StatusPill(c, tok, s.AccountEmail, styles.ToneNeutral, false)
				}
			},
		)

		if s.ChangePwError != "" {
			kit.Banner(c, tok, icons.Alert, act.Translate("Unable to update password"), s.ChangePwError, styles.ToneDanger, nil)
		} else if s.ChangePwSuccess != "" {
			kit.Banner(c, tok, icons.Check, s.ChangePwSuccess, "", styles.ToneSuccess, nil)
		}

		showPwd := s.ShowChangePw
		hasErr := s.ChangePwError != ""
		ui.Column(c).WidthPercent(100).Gap(10).Children(func() {
			ui.Column(c).WidthPercent(100).Gap(5).Children(func() {
				ui.Text(c, act.Translate("Current password")).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextSecondary)
				kit.TextField(c, tok, s.ChangePwCurrent, kit.TextFieldOpts{
					Label:       act.Translate("Current password"),
					Placeholder: act.Translate("Enter your current password"),
					Icon:        icons.Lock,
					Height:      38,
					Password:    true,
					ShowSecret:  &showPwd,
					HasError:    hasErr,
					OnChange:    act.Settings.SetChangePwCurrent,
					OnSubmit:    act.Settings.SubmitChangePassword,
				})
			})
			ui.Column(c).WidthPercent(100).Gap(5).Children(func() {
				ui.Text(c, act.Translate("New password")).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextSecondary)
				kit.TextField(c, tok, s.ChangePwNew, kit.TextFieldOpts{
					Label:       act.Translate("New password"),
					Placeholder: act.Translate("At least 6 characters, no spaces."),
					Icon:        icons.Lock,
					Height:      38,
					Password:    true,
					ShowSecret:  &showPwd,
					HasError:    hasErr,
					OnChange:    act.Settings.SetChangePwNew,
					OnSubmit:    act.Settings.SubmitChangePassword,
				})
			})
			ui.Column(c).WidthPercent(100).Gap(5).Children(func() {
				ui.Text(c, act.Translate("Confirm new password")).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextSecondary)
				kit.TextField(c, tok, s.ChangePwConfirm, kit.TextFieldOpts{
					Label:       act.Translate("Confirm new password"),
					Placeholder: act.Translate("Repeat your password"),
					Icon:        icons.Lock,
					Height:      38,
					Password:    true,
					ShowSecret:  &showPwd,
					HasError:    hasErr,
					OnChange:    act.Settings.SetChangePwConfirm,
					OnSubmit:    act.Settings.SubmitChangePassword,
				})
			})
		})
		if showPwd != s.ShowChangePw {
			act.Settings.SetShowChangePw(showPwd)
		}

		btnLbl := act.Translate("Update password")
		if s.ChangePwBusy {
			btnLbl = act.Translate("Updating password…")
		}
		ui.Row(c).WidthPercent(100).Justify(ui.End).Children(func() {
			kit.PrimaryButton(c, tok, btnLbl, kit.ButtonOpts{
				Icon:         icons.Check,
				Height:       36,
				Disabled:     s.ChangePwBusy,
				ReduceMotion: reduceMotion,
			}, act.Settings.SubmitChangePassword)
		})
	})
}
