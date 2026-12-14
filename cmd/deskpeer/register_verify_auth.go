package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/motion"
)

func (a *app) registerCodeCooldownRemaining() int {
	if a.authRegCodeCooldownUntil.IsZero() {
		return 0
	}
	rem := time.Until(a.authRegCodeCooldownUntil)
	if rem <= 0 {
		return 0
	}
	return int((rem + time.Second - 1) / time.Second)
}

func (a *app) startRegisterCodeCooldown(sec int) {
	if sec <= 0 {
		sec = 60
	}
	a.authRegCodeCooldownUntil = time.Now().Add(time.Duration(sec) * time.Second)
	a.authRegCodeCooldownSeq++
	seq := a.authRegCodeCooldownSeq
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for range ticker.C {
			if a.quitting.Load() {
				return
			}
			stop := false
			a.update(func() {
				if a.authRegCodeCooldownSeq != seq || a.authMode != authModeRegister || a.registerCodeCooldownRemaining() <= 0 {
					stop = true
				}
			})
			if stop {
				return
			}
		}
	}()
}

func (a *app) registerCodeSendLabel() string {
	if a.authRegCodeSending {
		return tr("Sending…")
	}
	if rem := a.registerCodeCooldownRemaining(); rem > 0 {
		return fmt.Sprintf(tr("Resend (%ds)"), rem)
	}
	return tr("Send code")
}

// refreshAuthCapabilitiesAsync checks whether the configured signaling server
// requires an email verification code during registration (defaulting to
// required so SMTP-enabled servers show the code input with zero layout jump).
func (a *app) refreshAuthCapabilitiesAsync() {
	cli := a.apiClient()
	if cli == nil {
		return
	}
	baseURL := strings.TrimSpace(cli.BaseURL())
	if baseURL == "" || a.authCapsLoadedURL == baseURL {
		return
	}
	a.authCapsLoadedURL = baseURL
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		caps, err := cli.AuthCapabilities(ctx)
		if err != nil {
			return
		}
		a.update(func() {
			if strings.TrimSpace(a.apiClient().BaseURL()) != baseURL {
				return
			}
			a.authRegCodeOptional = !caps.RegisterEmailVerificationRequired
		})
	}()
}

func (a *app) sendRegistrationCode() {
	if a.authRegCodeSending || a.busy {
		return
	}
	if rem := a.registerCodeCooldownRemaining(); rem > 0 {
		return
	}
	email := strings.TrimSpace(a.email)
	if email == "" {
		a.err = tr("Enter your email address.")
		return
	}
	locale := a.currentAuthEmailLocale()
	a.authRegCodeSending = true
	a.err = ""
	a.authRegCodeInfo = ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		res, err := a.apiClient().RequestRegistrationCode(ctx, email, locale)
		a.update(func() {
			a.authRegCodeSending = false
			if err != nil {
				a.err = readableError(err)
				return
			}
			cooldown := res.CooldownSec
			if cooldown <= 0 {
				cooldown = 60
			}
			a.startRegisterCodeCooldown(cooldown)
			a.authRegCodeInfo = tr("A 6-digit verification code has been sent to your email (valid for 10 minutes).")
		})
	}()
}

func (a *app) registerCodeField12T(c *ui.Context, p palette, rm bool) {
	if a.authRegCodeOptional {
		return
	}
	wrap := ui.Column(c).WidthPercent(100)
	motion.ApplyCollapseTransition(wrap, "12t-auth-reg-code", rm).Children(func() {
		tField(c, "Verification code", func() {
			ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
				textInputField(c, p, &a.authRegCode, textInputOptions{
					Label:       "Verification code",
					Placeholder: "6-digit code",
					Icon:        keySVG,
					Height:      39,
					MaxLength:   6,
					HasError:    a.err != "",
					OnChange: func() {
						a.authRegCode = normalizeDigitsOnly(a.authRegCode, 6)
						a.err = ""
					},
					OnSubmit: a.signUp,
				}).Grow(1)
				sendDisabled := a.authRegCodeSending || a.busy || a.registerCodeCooldownRemaining() > 0
				secondaryButton(c, p, a.registerCodeSendLabel(), mailSVG, sendDisabled, a.sendRegistrationCode).Height(39).Shrink(0)
			})
		})
	})
}

func (a *app) registerCodeFieldMinimal(c *ui.Context, p palette) {
	if a.authRegCodeOptional {
		return
	}
	ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
		textInputField(c, p, &a.authRegCode, textInputOptions{
			Label:       "Verification code",
			Placeholder: "6-digit code",
			Icon:        keySVG,
			Height:      42,
			MaxLength:   6,
			HasError:    a.err != "",
			OnChange: func() {
				a.authRegCode = normalizeDigitsOnly(a.authRegCode, 6)
				a.err = ""
			},
			OnSubmit: a.signUp,
		}).Grow(1)
		sendDisabled := a.authRegCodeSending || a.busy || a.registerCodeCooldownRemaining() > 0
		minimalPillButton(c, p, a.registerCodeSendLabel(), nil, false, sendDisabled, a.sendRegistrationCode).Height(42).Shrink(0)
	})
}
