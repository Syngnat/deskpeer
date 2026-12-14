package auth

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

const (
	// authTopInset anchors the card to the top (LESSONS L-020): a vertically
	// centered card jumps by half of every height change between modes.
	authTopInset float32 = 40
	// authSubtitleMinHeight reserves two subtitle lines so header height does
	// not change when the mode copy wraps differently.
	authSubtitleMinHeight = 2 * styles.TextSM * 1.35
)

// Render draws D06: top-anchored N4 Ceramic Authentication Hub (Sign in / Create account / Mobile QR Login).
func Render(c *ui.Context, tok styles.Tokens, st uibridge.AppState, act uibridge.Actions, reduceMotion bool) {
	a := st.Auth
	ui.Scroll(c).WidthPercent(100).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).WidthPercent(100).AlignItems(ui.Center).Padding(authTopInset, 24, 24, 24).Children(func() {
			ui.Column(c).WidthPercent(100).MaxWidth(452).Gap(12).Children(func() {
				card := kit.HeroCard(c, tok, 24, 26, 16, func() {
					renderHeader(c, tok, a, act, reduceMotion)

					// 3-Mode Recessed Groove Switcher
					kit.SegmentedGroove(c, tok, []kit.SegmentItem{
						{Label: act.Translate("Sign in")},
						{Label: act.Translate("Create account")},
						{Label: act.Translate("QR login"), Icon: icons.QrCode},
					}, int(a.Mode), true, false, reduceMotion, func(i int) {
						act.SetAuthMode(uibridge.AuthTab(i))
					})

					// Sign in and Create account share one keyed body so the shared
					// fields keep their identity; only QR and Reset swap content.
					bodyKind := "password"
					if a.ResetOpen {
						bodyKind = "reset"
					} else if a.Mode == uibridge.AuthTabQR {
						bodyKind = "qr"
					}
					authBody := ui.Column(c).WidthPercent(100).Gap(12)
					motion.ApplyContentSwap(authBody, bodyKind, reduceMotion).Children(func() {
						if a.ResetOpen {
							renderResetPasswordBody(c, tok, a, act, reduceMotion)
						} else if a.Mode == uibridge.AuthTabQR {
							renderQRBody(c, tok, a, act, reduceMotion)
						} else {
							renderPasswordBody(c, tok, a, act, reduceMotion)
						}
					})
				})
				motion.ApplyHeightFollow(card, reduceMotion)

				footer := ui.Column(c).Key("auth-footer").WidthPercent(100).Gap(12)
				motion.ApplyLayoutFollow(footer, reduceMotion).Children(func() {
					renderFooter(c, tok, a, act, reduceMotion)
				})
			})
		})
	})
}

func renderHeader(c *ui.Context, tok styles.Tokens, a uibridge.AuthState, act uibridge.Actions, reduceMotion bool) {
	ui.Row(c).WidthPercent(100).Gap(12).AlignItems(ui.Center).Children(func() {
		mark := ui.Column(c).Width(42).Height(42).Radius(styles.RadiusMD).Center().Shrink(0)
		styles.ApplySurface(mark, tok, styles.SurfacePrimary, false, false).Children(func() {
			ui.Image(c, icons.BrandGinkgoSVG(tok.Dark)).Size(28, 28).Fit(ui.Contain)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			title := act.Translate("Sign in to DeskPeer")
			sub := act.Translate("Direct encrypted access to all your trusted devices.")
			if a.ResetOpen {
				title = act.Translate("Reset your DeskPeer password")
				sub = act.Translate("Verify your account email with a 6-digit code to set a new password.")
			} else if a.Mode == uibridge.AuthTabRegister {
				title = act.Translate("Create your DeskPeer account")
				sub = act.Translate("Sync your devices, theme preset, and security policy.")
			} else if a.Mode == uibridge.AuthTabQR {
				title = act.Translate("Mobile QR Sign-in")
				sub = act.Translate("Scan with DeskPeer iOS or Android to authorize this PC.")
			}
			motion.ApplyTextSwap(ui.Text(c, title).FontSize(styles.TextLG).FontWeight(600).TextColor(tok.ColorTextPrimary).SingleLine(), reduceMotion)
			motion.ApplyTextSwap(ui.Text(c, sub).FontSize(styles.TextSM).TextColor(tok.ColorTextSecondary).LineHeight(1.35).MinHeight(authSubtitleMinHeight), reduceMotion)
		})
	})
}

func renderFooter(c *ui.Context, tok styles.Tokens, a uibridge.AuthState, act uibridge.Actions, reduceMotion bool) {
	// Prominent Guest Quick-Connect Card (no login required)
	kit.Card(c, tok, 14, 16, 10, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(12).Children(func() {
			badge := ui.Column(c).Width(34).Height(34).Radius(styles.RadiusMD).Center().Shrink(0)
			styles.ApplySurface(badge, tok, styles.SurfaceKeycap, false, false).Children(func() {
				ui.Icon(c, icons.SVG(icons.Link)).Size(float32(icons.SizeMD), float32(icons.SizeMD)).TextColor(tok.ColorTextPrimary)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, act.Translate("Just need a quick connection?")).
					FontSize(styles.TextBase).FontWeight(600).TextColor(tok.ColorTextPrimary)
				ui.Text(c, act.Translate("Connect or share this PC with a 9-digit Remote code — no login required.")).
					FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).LineHeight(1.35)
			})
			kit.KeycapButton(c, tok, act.Translate("Remote code"), kit.ButtonOpts{
				Height:       32,
				TrailingIcon: icons.ArrowRight,
				ReduceMotion: reduceMotion,
			}, func() {
				act.SelectTab(uibridge.TabRemoteCode)
			})
		})
	})

	ui.Row(c).WidthPercent(100).Gap(8).Justify(ui.Center).Children(func() {
		kit.KeycapButton(c, tok, act.Translate("Quick start guide"), kit.ButtonOpts{
			Icon:         icons.Help,
			Height:       32,
			ReduceMotion: reduceMotion,
		}, act.OpenOnboarding)
		if a.ShowMacPermsBtn {
			kit.KeycapButton(c, tok, act.Translate("macOS permissions"), kit.ButtonOpts{
				Icon:         icons.Shield,
				Height:       32,
				ReduceMotion: reduceMotion,
			}, act.OpenMacPermissions)
		}
	})
}

// renderAuthError expands/collapses an inline error banner without shifting
// keyed siblings out of identity.
func renderAuthError(c *ui.Context, tok styles.Tokens, key, title, detail string, reduceMotion bool) {
	if detail == "" {
		return
	}
	wrap := ui.Column(c).WidthPercent(100)
	motion.ApplyCollapseTransition(wrap, key, reduceMotion).Children(func() {
		kit.Banner(c, tok, icons.Alert, title, detail, styles.ToneDanger, nil)
	})
}

func renderPasswordBody(c *ui.Context, tok styles.Tokens, a uibridge.AuthState, act uibridge.Actions, reduceMotion bool) {
	registering := a.Mode == uibridge.AuthTabRegister

	errTitle := act.Translate("Unable to sign in")
	if registering {
		errTitle = act.Translate("Unable to create account")
	}
	renderAuthError(c, tok, "auth-error", errTitle, a.ErrorText, reduceMotion)
	if a.ErrorText == "" && a.NoticeText != "" && !registering {
		noticeWrap := ui.Column(c).WidthPercent(100)
		motion.ApplyCollapseTransition(noticeWrap, "auth-notice", reduceMotion).Children(func() {
			kit.Banner(c, tok, icons.Check, a.NoticeText, "", styles.ToneSuccess, nil)
		})
	} else if a.ErrorText == "" && a.RegisterCodeInfo != "" && registering {
		infoWrap := ui.Column(c).WidthPercent(100)
		motion.ApplyCollapseTransition(infoWrap, "auth-reg-info", reduceMotion).Children(func() {
			kit.Banner(c, tok, icons.Check, act.Translate("Verification code sent"), a.RegisterCodeInfo, styles.ToneSuccess, nil)
		})
	}

	fields := ui.Column(c).Key("auth-fields").WidthPercent(100).Gap(10)
	motion.ApplyLayoutFollow(fields, reduceMotion).Children(func() {
		renderPasswordFields(c, tok, a, act, registering, reduceMotion)
	})

	ctaLabel := act.Translate("Sign in to DeskPeer")
	if registering {
		ctaLabel = act.Translate("Create account")
	}
	if a.Busy {
		ctaLabel = act.Translate("Working…")
	}
	cta := ui.Column(c).Key("auth-cta").WidthPercent(100)
	motion.ApplyLayoutFollow(cta, reduceMotion).Children(func() {
		kit.PrimaryButton(c, tok, ctaLabel, kit.ButtonOpts{
			TrailingIcon: icons.ArrowRight,
			Height:       42,
			Radius:       styles.RadiusMD,
			Disabled:     a.Busy,
			FullWidth:    true,
			ReduceMotion: reduceMotion,
		}, act.SubmitAuth)
	})
}

func renderPasswordFields(c *ui.Context, tok styles.Tokens, a uibridge.AuthState, act uibridge.Actions, registering, reduceMotion bool) {
	hasErr := a.ErrorText != ""
	ui.Column(c).Key("auth-email").WidthPercent(100).Gap(5).Children(func() {
		ui.Text(c, act.Translate("Email")).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextSecondary)
		kit.TextField(c, tok, a.Email, kit.TextFieldOpts{
			Label:       act.Translate("Email"),
			Placeholder: "you@example.com",
			Icon:        icons.Mail,
			Height:      40,
			HasError:    hasErr,
			OnChange:    act.SetAuthEmail,
			OnSubmit:    act.SubmitAuth,
		})
	})

	showPwd := a.ShowPassword
	ui.Column(c).Key("auth-password").WidthPercent(100).Gap(5).Children(func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
			ui.Text(c, act.Translate("Password")).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextSecondary).Grow(1)
			if !registering {
				forgotBtn := ui.ButtonBase(c).Label(act.Translate("Forgot password?")).Radius(styles.RadiusSM).Padding(0, 4)
				forgotBtn.Children(func() {
					ui.Text(c, act.Translate("Forgot password?")).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextSecondary)
				})
				if forgotBtn.Clicked() {
					act.OpenPasswordReset()
				}
			}
		})
		kit.TextField(c, tok, a.Password, kit.TextFieldOpts{
			Label:       act.Translate("Password"),
			Placeholder: act.Translate("Enter your password"),
			Icon:        icons.Lock,
			Height:      40,
			Password:    true,
			ShowSecret:  &showPwd,
			HasError:    hasErr,
			OnChange:    act.SetAuthPassword,
			OnSubmit:    act.SubmitAuth,
		})
		if registering {
			hint := ui.Column(c).WidthPercent(100)
			motion.ApplyCollapseTransition(hint, "auth-password-hint", reduceMotion).Children(func() {
				ui.Text(c, act.Translate("At least 6 characters, no spaces.")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
			})
		}
	})

	if registering {
		confirm := ui.Column(c).WidthPercent(100).Gap(5)
		motion.ApplyCollapseTransition(confirm, "auth-confirm", reduceMotion).Children(func() {
			ui.Text(c, act.Translate("Confirm password")).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextSecondary)
			kit.TextField(c, tok, a.ConfirmPassword, kit.TextFieldOpts{
				Label:       act.Translate("Confirm password"),
				Placeholder: act.Translate("Repeat your password"),
				Icon:        icons.Lock,
				Height:      40,
				Password:    true,
				ShowSecret:  &showPwd,
				HasError:    hasErr,
				OnChange:    act.SetAuthConfirmPassword,
				OnSubmit:    act.SubmitAuth,
			})
		})
		renderRegisterCodeField(c, tok, a, act, hasErr, reduceMotion)
	}
	if showPwd != a.ShowPassword {
		act.SetAuthShowPassword(showPwd)
	}
}

func renderQRBody(c *ui.Context, tok styles.Tokens, a uibridge.AuthState, act uibridge.Actions, reduceMotion bool) {
	renderAuthError(c, tok, "qr-error", act.Translate("QR sign-in error"), a.QRError, reduceMotion)

	panel := ui.Column(c).Key("qr-panel").WidthPercent(100)
	motion.ApplyLayoutFollow(panel, reduceMotion).Children(func() {
		renderQRPanel(c, tok, a, act, reduceMotion)
	})
}

func renderQRPanel(c *ui.Context, tok styles.Tokens, a uibridge.AuthState, act uibridge.Actions, reduceMotion bool) {
	kit.Groove(c, tok, 18, 18, 12, styles.RadiusLG, func() {
		ui.Column(c).WidthPercent(100).AlignItems(ui.Center).Gap(12).Children(func() {
			if len(a.QRMatrix) > 0 {
				renderQRMatrix(c, tok, a.QRMatrix)
			} else {
				ui.Column(c).Width(176).Height(176).Radius(styles.RadiusMD).Center().Background(tok.SurfaceActiveThumb.From).Children(func() {
					ui.Icon(c, icons.SVG(icons.QrCode)).Size(48, 48).TextColor(tok.ColorTextMuted)
					ui.Text(c, act.Translate("Generating QR…")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
				})
			}

			statusText := act.Translate("Waiting for mobile scan")
			tone := styles.ToneSuccess
			if a.QRBusy {
				statusText = act.Translate("Preparing QR session…")
				tone = styles.ToneNeutral
			} else if a.QRScanned {
				statusText = act.Translate("Scanned · Confirm on phone")
				tone = styles.ToneAccent
			}
			if a.QRExpireLabel != "" {
				statusText += " · " + a.QRExpireLabel
			}
			kit.StatusPill(c, tok, statusText, tone, true)

			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				kit.KeycapButton(c, tok, act.Translate("Refresh QR"), kit.ButtonOpts{
					Icon:         icons.Refresh,
					Height:       32,
					ReduceMotion: reduceMotion,
				}, act.RefreshQRAuth)
				if a.QRURL != "" {
					kit.KeycapButton(c, tok, act.Translate("Copy link"), kit.ButtonOpts{
						Icon:         icons.Copy,
						Height:       32,
						ReduceMotion: reduceMotion,
					}, act.CopyQRURL)
				}
			})
		})
	})
}

func renderQRMatrix(c *ui.Context, tok styles.Tokens, matrix [][]bool) {
	n := len(matrix)
	if n == 0 {
		return
	}
	cell := float32(168) / float32(n)
	if cell < 3 {
		cell = 3
	}
	ui.Column(c).Padding(10).Radius(styles.RadiusMD).Background(tok.SurfaceHeroCard.From).Children(func() {
		for _, row := range matrix {
			ui.Row(c).Children(func() {
				for _, darkCell := range row {
					col := tok.SurfaceHeroCard.From
					if darkCell {
						col = tok.ColorStageBG
					}
					ui.Box(c).Width(cell).Height(cell).Background(col)
				}
			})
		}
	})
}
