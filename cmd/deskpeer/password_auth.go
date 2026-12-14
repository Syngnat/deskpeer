package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
)

func normalizeDigitsOnly(raw string, maxLen int) string {
	var b strings.Builder
	b.Grow(min(len(raw), maxLen))
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
			if maxLen > 0 && b.Len() >= maxLen {
				break
			}
		}
	}
	return b.String()
}

func (a *app) currentAuthEmailLocale() string {
	if strings.HasPrefix(strings.ToLower(appLocale()), "zh") {
		return "zh-Hans"
	}
	return "en"
}

func (a *app) passwordResetCooldownRemaining() int {
	if a.authResetCooldownUntil.IsZero() {
		return 0
	}
	rem := time.Until(a.authResetCooldownUntil)
	if rem <= 0 {
		return 0
	}
	return int((rem + time.Second - 1) / time.Second)
}

func (a *app) startPasswordResetCooldown(sec int) {
	if sec <= 0 {
		sec = 60
	}
	a.authResetCooldownUntil = time.Now().Add(time.Duration(sec) * time.Second)
	a.authResetCooldownSeq++
	seq := a.authResetCooldownSeq
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for range ticker.C {
			if a.quitting.Load() {
				return
			}
			stop := false
			a.update(func() {
				if a.authResetCooldownSeq != seq || !a.authResetOpen || a.passwordResetCooldownRemaining() <= 0 {
					stop = true
				}
			})
			if stop {
				return
			}
		}
	}()
}

func (a *app) openPasswordReset() {
	a.authResetOpen = true
	a.authResetErr = ""
	a.authResetInfo = ""
	a.authNotice = ""
	a.err = ""
	a.cancelQRPolling()
}

func (a *app) closePasswordReset() {
	a.authResetOpen = false
	a.authResetCode = ""
	a.authResetNewPassword = ""
	a.authResetConfirm = ""
	a.authResetErr = ""
	a.authResetInfo = ""
	a.authMode = authModeSignIn
}

func (a *app) sendPasswordResetCode() {
	if a.authResetSending || a.authResetBusy {
		return
	}
	if rem := a.passwordResetCooldownRemaining(); rem > 0 {
		return
	}
	email := strings.TrimSpace(a.email)
	if email == "" {
		a.authResetErr = tr("Enter your email address.")
		return
	}
	locale := a.currentAuthEmailLocale()
	a.authResetSending = true
	a.authResetErr = ""
	a.authResetInfo = ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		res, err := a.apiClient().RequestPasswordReset(ctx, email, locale)
		a.update(func() {
			a.authResetSending = false
			if err != nil {
				a.authResetErr = readableError(err)
				return
			}
			cooldown := res.CooldownSec
			if cooldown <= 0 {
				cooldown = 60
			}
			a.startPasswordResetCooldown(cooldown)
			a.authResetInfo = tr("If an account exists for this email, a 6-digit verification code has been sent (valid for 10 minutes).")
		})
	}()
}

func (a *app) submitPasswordReset() {
	if a.authResetBusy {
		return
	}
	email := strings.TrimSpace(a.email)
	if email == "" {
		a.authResetErr = tr("Enter your email address.")
		return
	}
	code := normalizeDigitsOnly(a.authResetCode, 6)
	if len(code) != 6 {
		a.authResetErr = tr("Enter the 6-digit verification code from your email.")
		return
	}
	if a.authResetNewPassword == "" {
		a.authResetErr = tr("Enter a new password.")
		return
	}
	if msg := validateRegistrationPassword(a.authResetNewPassword); msg != "" {
		a.authResetErr = msg
		return
	}
	if a.authResetConfirm == "" {
		a.authResetErr = tr("Enter your new password again.")
		return
	}
	if a.authResetNewPassword != a.authResetConfirm {
		a.authResetErr = tr("Passwords do not match.")
		return
	}

	newPassword := a.authResetNewPassword
	a.authResetBusy = true
	a.authResetErr = ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		err := a.apiClient().ConfirmPasswordReset(ctx, email, code, newPassword)
		a.update(func() {
			a.authResetBusy = false
			if err != nil {
				a.authResetErr = readableError(err)
				return
			}
			a.authResetOpen = false
			a.authResetCode = ""
			a.authResetNewPassword = ""
			a.authResetConfirm = ""
			a.authResetErr = ""
			a.authResetInfo = ""
			a.authMode = authModeSignIn
			a.password = ""
			a.err = ""
			a.authNotice = tr("Password updated. Sign in with your new password.")
			a.showToast(tr("Password updated"), badgeSuccess)
		})
	}()
}

func (a *app) submitChangePassword() {
	if a.changePwBusy || a.user.ID == "" {
		return
	}
	if a.changePwCurrent == "" {
		a.changePwErr = tr("Enter your current password.")
		a.changePwSuccess = ""
		return
	}
	if a.changePwNew == "" {
		a.changePwErr = tr("Enter a new password.")
		a.changePwSuccess = ""
		return
	}
	if msg := validateRegistrationPassword(a.changePwNew); msg != "" {
		a.changePwErr = msg
		a.changePwSuccess = ""
		return
	}
	if a.changePwConfirm == "" {
		a.changePwErr = tr("Enter your new password again.")
		a.changePwSuccess = ""
		return
	}
	if a.changePwNew != a.changePwConfirm {
		a.changePwErr = tr("Passwords do not match.")
		a.changePwSuccess = ""
		return
	}
	if a.changePwCurrent == a.changePwNew {
		a.changePwErr = tr("New password must be different from your current password.")
		a.changePwSuccess = ""
		return
	}

	cur := a.changePwCurrent
	next := a.changePwNew
	a.changePwBusy = true
	a.changePwErr = ""
	a.changePwSuccess = ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		c := a.apiClient()
		_, err := c.ChangePassword(ctx, cur, next)
		if err != nil {
			var httpErr *client.HTTPError
			if errors.As(err, &httpErr) && httpErr.Status == 401 && httpErr.Code != "invalid_current_password" {
				if refreshErr := c.Refresh(ctx); refreshErr == nil {
					_, err = c.ChangePassword(ctx, cur, next)
				}
			}
		}
		if err != nil {
			a.update(func() {
				a.changePwBusy = false
				a.changePwErr = readableError(err)
			})
			return
		}
		a.persistSessionWithForce(true)
		a.update(func() {
			a.changePwBusy = false
			a.changePwCurrent = ""
			a.changePwNew = ""
			a.changePwConfirm = ""
			a.changePwErr = ""
			a.changePwSuccess = tr("Password updated. Other sessions have been signed out.")
			a.showToast(tr("Password updated"), badgeSuccess)
			a.startManagedAgentWithReplaceMode("force")
			a.startAccountSync()
		})
	}()
}

func (a *app) resetCodeSendLabel() string {
	if a.authResetSending {
		return tr("Sending…")
	}
	if rem := a.passwordResetCooldownRemaining(); rem > 0 {
		return fmt.Sprintf(tr("Resend (%ds)"), rem)
	}
	return tr("Send code")
}

func (a *app) resetPasswordContent12T(c *ui.Context, p palette, rm bool) {
	if a.authResetErr != "" {
		wrap := ui.Column(c).WidthPercent(100)
		motion.ApplyCollapseTransition(wrap, "12t-reset-err", rm).Children(func() {
			errorBanner(c, p, "Unable to reset password", a.authResetErr)
		})
	} else if a.authResetInfo != "" {
		ui.Row(c).WidthPercent(100).Padding(9, 12).Radius(8).Background(p.SuccessSoft).Border(1, p.Success).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.SVG(icons.Check)).Size(14, 14).TextColor(p.Success).Shrink(0)
			ui.Text(c, a.authResetInfo).FontSize(11).LineHeight(1.4).TextColor(p.Text).Grow(1)
		})
	}

	tField(c, "Email", func() {
		textInputField(c, p, &a.email, textInputOptions{
			Label:       "Email",
			Placeholder: "you@example.com",
			Icon:        mailSVG,
			Height:      39,
			Autofill:    ui.AutofillUsername,
			HasError:    a.authResetErr != "",
			OnSubmit:    a.sendPasswordResetCode,
		})
	})

	tField(c, "Verification code", func() {
		ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
			textInputField(c, p, &a.authResetCode, textInputOptions{
				Label:       "Verification code",
				Placeholder: "6-digit code",
				Icon:        keySVG,
				Height:      39,
				MaxLength:   6,
				HasError:    a.authResetErr != "",
				OnChange: func() {
					a.authResetCode = normalizeDigitsOnly(a.authResetCode, 6)
					a.authResetErr = ""
				},
				OnSubmit: a.submitPasswordReset,
			}).Grow(1)
			sendDisabled := a.authResetSending || a.authResetBusy || a.passwordResetCooldownRemaining() > 0
			secondaryButton(c, p, a.resetCodeSendLabel(), mailSVG, sendDisabled, a.sendPasswordResetCode).Height(39).Shrink(0)
		})
	})

	tField(c, "New password", func() {
		passwordInputField(c, p, &a.authResetNewPassword, passwordInputOptions{
			Label:       "New password",
			Placeholder: "At least 6 characters, no spaces.",
			Show:        &a.showPassword,
			Height:      39,
			Autofill:    ui.AutofillNewPassword,
			HasError:    a.authResetErr != "",
			OnSubmit:    a.submitPasswordReset,
		})
	})

	tField(c, "Confirm new password", func() {
		passwordInputField(c, p, &a.authResetConfirm, passwordInputOptions{
			Label:       "Confirm new password",
			Placeholder: "Repeat your password",
			Show:        &a.showPassword,
			Height:      39,
			Autofill:    ui.AutofillNewPassword,
			HasError:    a.authResetErr != "",
			OnSubmit:    a.submitPasswordReset,
		})
	})

	submitLbl := "Reset password"
	if a.authResetBusy {
		submitLbl = "Resetting password…"
	}
	primaryButton(c, p, submitLbl, checkSVG, a.authResetBusy, a.submitPasswordReset).WidthPercent(100).Height(40)
	secondaryButton(c, p, "Back to sign in", nil, false, a.closePasswordReset).WidthPercent(100).Height(34)
}

func (a *app) minimalResetPasswordCard(c *ui.Context, p palette) {
	ui.Text(c, tr("Reset password")).FontSize(22).FontWeight(700).TextColor(p.Text)
	ui.Text(c, tr("We will send a 6-digit verification code to your account email.")).FontSize(12).LineHeight(1.5).TextColor(p.TextMuted)

	textInputField(c, p, &a.email, textInputOptions{
		Label:       "Email",
		Placeholder: "you@example.com",
		Icon:        icons.SVG(icons.Mail),
		Height:      40,
		HasError:    a.authResetErr != "",
		OnSubmit:    a.sendPasswordResetCode,
	})
	ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
		textInputField(c, p, &a.authResetCode, textInputOptions{
			Label:       "Verification code",
			Placeholder: "6-digit code",
			Icon:        icons.SVG(icons.Key),
			Height:      40,
			MaxLength:   6,
			HasError:    a.authResetErr != "",
			OnChange: func() {
				a.authResetCode = normalizeDigitsOnly(a.authResetCode, 6)
				a.authResetErr = ""
			},
			OnSubmit: a.submitPasswordReset,
		}).Grow(1)
		sendDisabled := a.authResetSending || a.authResetBusy || a.passwordResetCooldownRemaining() > 0
		minimalPillButton(c, p, a.resetCodeSendLabel(), nil, false, sendDisabled, a.sendPasswordResetCode).Height(40).Shrink(0)
	})
	passwordInputField(c, p, &a.authResetNewPassword, passwordInputOptions{
		Label:       "New password",
		Placeholder: "At least 6 characters, no spaces.",
		Show:        &a.showPassword,
		Height:      40,
		HasError:    a.authResetErr != "",
		OnSubmit:    a.submitPasswordReset,
	})
	passwordInputField(c, p, &a.authResetConfirm, passwordInputOptions{
		Label:       "Confirm new password",
		Placeholder: "Repeat your password",
		Show:        &a.showPassword,
		Height:      40,
		HasError:    a.authResetErr != "",
		OnSubmit:    a.submitPasswordReset,
	})
	if a.authResetErr != "" {
		ui.Text(c, a.authResetErr).FontSize(12).TextColor(p.Danger)
	} else if a.authResetInfo != "" {
		ui.Text(c, a.authResetInfo).FontSize(12).TextColor(p.Success)
	}
	submitLbl := "Reset password"
	if a.authResetBusy {
		submitLbl = "Resetting password…"
	}
	minimalPillButton(c, p, submitLbl, icons.SVG(icons.Check), true, a.authResetBusy, a.submitPasswordReset).WidthPercent(100).Height(42)
	ui.Row(c).WidthPercent(100).Justify(ui.Center).Children(func() {
		minimalTextButton(c, p, "Back to sign in", a.closePasswordReset)
	})
}

func (a *app) settingsChangePasswordCard12T(c *ui.Context, p palette) {
	if a.user.ID == "" {
		return
	}
	elevatedCard(c, p, 16, 18, 12, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				tText(c, "Account Password").FontSize(13).FontWeight(700).TextColor(p.Text)
				tText(c, "Update your DeskPeer account password. Changing it signs out other active sessions.").FontSize(11).TextColor(p.TextMuted)
			})
			pillBadge(c, p, a.user.Email, badgeNeutral)
		})

		if a.changePwErr != "" {
			errorBanner(c, p, "Unable to update password", a.changePwErr)
		} else if a.changePwSuccess != "" {
			ui.Row(c).WidthPercent(100).Padding(9, 12).Radius(8).Background(p.SuccessSoft).Border(1, p.Success).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.SVG(icons.Check)).Size(14, 14).TextColor(p.Success).Shrink(0)
				ui.Text(c, a.changePwSuccess).FontSize(11).TextColor(p.Text).Grow(1)
			})
		}

		tField(c, "Current password", func() {
			passwordInputField(c, p, &a.changePwCurrent, passwordInputOptions{
				Label:       "Current password",
				Placeholder: "Enter your current password",
				Show:        &a.showChangePw,
				Height:      35,
				HasError:    a.changePwErr != "",
				OnChange:    func() { a.changePwErr = ""; a.changePwSuccess = "" },
				OnSubmit:    a.submitChangePassword,
			})
		})
		tField(c, "New password", func() {
			passwordInputField(c, p, &a.changePwNew, passwordInputOptions{
				Label:       "New password",
				Placeholder: "At least 6 characters, no spaces.",
				Show:        &a.showChangePw,
				Height:      35,
				HasError:    a.changePwErr != "",
				OnChange:    func() { a.changePwErr = ""; a.changePwSuccess = "" },
				OnSubmit:    a.submitChangePassword,
			})
		})
		tField(c, "Confirm new password", func() {
			passwordInputField(c, p, &a.changePwConfirm, passwordInputOptions{
				Label:       "Confirm new password",
				Placeholder: "Repeat your password",
				Show:        &a.showChangePw,
				Height:      35,
				HasError:    a.changePwErr != "",
				OnChange:    func() { a.changePwErr = ""; a.changePwSuccess = "" },
				OnSubmit:    a.submitChangePassword,
			})
		})
		btnLbl := "Update password"
		if a.changePwBusy {
			btnLbl = "Updating password…"
		}
		ui.Row(c).WidthPercent(100).Justify(ui.End).Children(func() {
			primaryButton(c, p, btnLbl, checkSVG, a.changePwBusy, a.submitChangePassword).Height(34)
		})
	})
}
