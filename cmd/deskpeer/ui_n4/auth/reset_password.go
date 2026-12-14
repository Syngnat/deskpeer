package auth

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderResetPasswordBody(c *ui.Context, tok styles.Tokens, a uibridge.AuthState, act uibridge.Actions, reduceMotion bool) {
	renderAuthError(c, tok, "reset-error", act.Translate("Unable to reset password"), a.ResetError, reduceMotion)
	if a.ResetError == "" && a.ResetInfo != "" {
		infoWrap := ui.Column(c).WidthPercent(100)
		motion.ApplyCollapseTransition(infoWrap, "reset-info", reduceMotion).Children(func() {
			kit.Banner(c, tok, icons.Check, act.Translate("Verification code sent"), a.ResetInfo, styles.ToneSuccess, nil)
		})
	}

	hasErr := a.ResetError != ""
	showPwd := a.ShowPassword
	fields := ui.Column(c).Key("reset-fields").WidthPercent(100).Gap(10)
	motion.ApplyLayoutFollow(fields, reduceMotion).Children(func() {
		ui.Column(c).Key("reset-email").WidthPercent(100).Gap(5).Children(func() {
			ui.Text(c, act.Translate("Email")).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextSecondary)
			kit.TextField(c, tok, a.Email, kit.TextFieldOpts{
				Label:       act.Translate("Email"),
				Placeholder: "you@example.com",
				Icon:        icons.Mail,
				Height:      40,
				HasError:    hasErr,
				OnChange:    act.SetAuthEmail,
				OnSubmit:    act.SendPasswordResetCode,
			})
		})

		ui.Column(c).Key("reset-code").WidthPercent(100).Gap(5).Children(func() {
			ui.Text(c, act.Translate("Verification code")).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextSecondary)
			ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
				kit.TextField(c, tok, a.ResetCode, kit.TextFieldOpts{
					Label:       act.Translate("Verification code"),
					Placeholder: act.Translate("6-digit code"),
					Icon:        icons.Key,
					Height:      40,
					MaxLength:   6,
					HasError:    hasErr,
					OnChange:    act.SetResetCode,
					OnSubmit:    act.SubmitPasswordReset,
				}).Grow(1)
				sendLbl := act.Translate("Send code")
				if a.ResetSendingCode {
					sendLbl = act.Translate("Sending…")
				} else if a.ResetCooldownSec > 0 {
					sendLbl = fmt.Sprintf(act.Translate("Resend (%ds)"), a.ResetCooldownSec)
				}
				kit.KeycapButton(c, tok, sendLbl, kit.ButtonOpts{
					Icon:         icons.Mail,
					Height:       40,
					Disabled:     a.ResetSendingCode || a.ResetBusy || a.ResetCooldownSec > 0,
					ReduceMotion: reduceMotion,
				}, act.SendPasswordResetCode)
			})
		})

		ui.Column(c).Key("reset-new-password").WidthPercent(100).Gap(5).Children(func() {
			ui.Text(c, act.Translate("New password")).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextSecondary)
			kit.TextField(c, tok, a.ResetNewPassword, kit.TextFieldOpts{
				Label:       act.Translate("New password"),
				Placeholder: act.Translate("At least 6 characters, no spaces."),
				Icon:        icons.Lock,
				Height:      40,
				Password:    true,
				ShowSecret:  &showPwd,
				HasError:    hasErr,
				OnChange:    act.SetResetNewPassword,
				OnSubmit:    act.SubmitPasswordReset,
			})
		})

		ui.Column(c).Key("reset-confirm-password").WidthPercent(100).Gap(5).Children(func() {
			ui.Text(c, act.Translate("Confirm new password")).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextSecondary)
			kit.TextField(c, tok, a.ResetConfirmPassword, kit.TextFieldOpts{
				Label:       act.Translate("Confirm new password"),
				Placeholder: act.Translate("Repeat your password"),
				Icon:        icons.Lock,
				Height:      40,
				Password:    true,
				ShowSecret:  &showPwd,
				HasError:    hasErr,
				OnChange:    act.SetResetConfirmPassword,
				OnSubmit:    act.SubmitPasswordReset,
			})
		})
	})
	if showPwd != a.ShowPassword {
		act.SetAuthShowPassword(showPwd)
	}

	ctaLabel := act.Translate("Reset password")
	if a.ResetBusy {
		ctaLabel = act.Translate("Resetting password…")
	}
	cta := ui.Column(c).Key("reset-cta").WidthPercent(100).Gap(8)
	motion.ApplyLayoutFollow(cta, reduceMotion).Children(func() {
		kit.PrimaryButton(c, tok, ctaLabel, kit.ButtonOpts{
			TrailingIcon: icons.Check,
			Height:       42,
			Radius:       styles.RadiusMD,
			Disabled:     a.ResetBusy,
			FullWidth:    true,
			ReduceMotion: reduceMotion,
		}, act.SubmitPasswordReset)
		kit.KeycapButton(c, tok, act.Translate("Back to sign in"), kit.ButtonOpts{
			Height:       36,
			FullWidth:    true,
			ReduceMotion: reduceMotion,
		}, act.ClosePasswordReset)
	})
}

func renderRegisterCodeField(c *ui.Context, tok styles.Tokens, a uibridge.AuthState, act uibridge.Actions, hasErr, reduceMotion bool) {
	if !a.RegisterCodeRequired {
		return
	}
	regCode := ui.Column(c).WidthPercent(100).Gap(5)
	motion.ApplyCollapseTransition(regCode, "auth-reg-code", reduceMotion).Children(func() {
		ui.Text(c, act.Translate("Verification code")).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextSecondary)
		ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
			kit.TextField(c, tok, a.RegisterCode, kit.TextFieldOpts{
				Label:       act.Translate("Verification code"),
				Placeholder: act.Translate("6-digit code"),
				Icon:        icons.Key,
				Height:      40,
				MaxLength:   6,
				HasError:    hasErr,
				OnChange:    act.SetRegisterCode,
				OnSubmit:    act.SubmitAuth,
			}).Grow(1)
			sendLbl := act.Translate("Send code")
			if a.RegisterCodeSending {
				sendLbl = act.Translate("Sending…")
			} else if a.RegisterCodeCooldownSec > 0 {
				sendLbl = fmt.Sprintf(act.Translate("Resend (%ds)"), a.RegisterCodeCooldownSec)
			}
			kit.KeycapButton(c, tok, sendLbl, kit.ButtonOpts{
				Icon:         icons.Mail,
				Height:       40,
				Disabled:     a.RegisterCodeSending || a.Busy || a.RegisterCodeCooldownSec > 0,
				ReduceMotion: reduceMotion,
			}, act.SendRegistrationCode)
		})
	})
}
