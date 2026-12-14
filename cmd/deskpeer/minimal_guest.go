package main

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

func (a *app) minimalGuestView(c *ui.Context, p palette) {
	switch a.activeNav {
	case navSettings:
		a.minimalSettingsPage(c, p)
		return
	case navQuickConnect:
		ui.Column(c).Fill().Background(p.WindowBG).Children(func() {
			a.minimalGuestBar(c, p, "Start assisting")
			ui.Column(c).Grow(1).WidthPercent(100).MinHeight(0).Children(func() {
				a.minimalAssistPage(c, p)
			})
		})
		return
	case navLocalHost:
		ui.Column(c).Fill().Background(p.WindowBG).Children(func() {
			a.minimalGuestBar(c, p, "Remote assistance")
			ui.Column(c).Grow(1).WidthPercent(100).MinHeight(0).Children(func() {
				a.minimalHostPage(c, p)
			})
		})
		return
	}
	a.minimalGuestAuth(c, p)
}

func (a *app) minimalGuestBar(c *ui.Context, p palette, title string) {
	bar := c.TitleBar()
	h := max(bar.Height, float32(44))
	ui.Row(c).
		Height(h).
		WidthPercent(100).
		Shrink(0).
		Padding(0, 18, 0, bar.Left+12).
		Gap(10).
		AlignItems(ui.Center).
		Background(p.WindowBG).
		Children(func() {
			back := ui.ButtonBase(c).Label(tr("Back")).Tooltip(tr("Back")).Width(30).Height(30).Radius(9).Center().Shrink(0)
			if back.Pressed() {
				back.Background(p.SurfacePressed)
			} else if back.Hovered() {
				back.Background(p.FlatNavHoverBG)
			}
			back.Children(func() {
				ui.Icon(c, icons.SVG(icons.ArrowLeft)).Size(16, 16).TextColor(p.Text)
			})
			if back.Clicked() {
				a.selectNav(navWorkspace)
			}
			deskpeerMark(c, p, 20)
			ui.Text(c, tr(title)).FontSize(13).FontWeight(700).TextColor(p.Text)
			ui.Box(c).Grow(1).HeightPercent(100).DragWindow()
			ui.Text(c, "v"+currentVersion()).FontSize(12).TextColor(p.TextMuted)
		})
	minimalDivider(c, p)
}

func (a *app) minimalGuestAuth(c *ui.Context, p palette) {
	if a.authMode == authModeQR {
		a.authMode = authModeSignIn
	}
	registering := a.authMode == authModeRegister

	ui.Row(c).Fill().Background(p.WindowBG).Children(func() {
		if w, _ := c.Size(); w == 0 || w >= 980 {
			a.minimalGuestBrandPanel(c, p)
		}
		ui.Column(c).Grow(1).HeightPercent(100).AlignItems(ui.Center).Justify(ui.Center).Padding(32, 34).Children(func() {
			ui.Box(c).Absolute().Left(0).Top(0).Right(0).Height(44).DragWindow()
			ui.Column(c).WidthPercent(100).MaxWidth(430).Gap(12).Children(func() {
				minimalCard(c, p, 24, 26, 14, func() {
					if a.authResetOpen {
						a.minimalResetPasswordCard(c, p)
						return
					}
					ui.Text(c, tr("Sign in to DeskPeer")).FontSize(24).FontWeight(700).TextColor(p.Text)
					ui.Text(c, tr("Sign in to sync your own computers, or use a 9-digit remote code without creating an account.")).
						FontSize(12).LineHeight(1.5).TextColor(p.TextMuted)

					ui.Row(c).Gap(6).Children(func() {
						minimalChoiceChip(c, p, "Sign in", !registering, func() {
							a.authMode = authModeSignIn
							a.err = ""
						})
						minimalChoiceChip(c, p, "Create account", registering, func() {
							a.authMode = authModeRegister
							a.err = ""
							a.refreshAuthCapabilitiesAsync()
						})
					})

					textInputField(c, p, &a.email, textInputOptions{
						Label:       "Email",
						Placeholder: "you@example.com",
						Icon:        icons.SVG(icons.Mail),
						Height:      42,
						Autofill:    ui.AutofillUsername,
						AutoFocus:   true,
						HasError:    a.err != "",
						OnSubmit:    a.submitAuth,
						OnChange: func() {
							if a.err != "" {
								a.err = ""
							}
						},
					})
					passwordInputField(c, p, &a.password, passwordInputOptions{
						Label:       "Password",
						Placeholder: "Enter your password",
						ShowLabel:   "Show password",
						HideLabel:   "Hide password",
						Show:        &a.showPassword,
						Height:      42,
						Autofill:    ui.AutofillPassword,
						HasError:    a.err != "",
						OnSubmit:    a.submitAuth,
						OnChange: func() {
							if a.err != "" {
								a.err = ""
							}
						},
					})
					if registering {
						ui.Text(c, tr("At least 6 characters, no spaces.")).FontSize(12).TextColor(p.TextMuted)
						passwordInputField(c, p, &a.confirmPassword, passwordInputOptions{
							Label:       "Confirm password",
							Placeholder: "Repeat your password",
							ShowLabel:   "Show password",
							HideLabel:   "Hide password",
							Show:        &a.showPassword,
							Height:      42,
							Autofill:    ui.AutofillPassword,
							HasError:    a.err != "",
							OnSubmit:    a.submitAuth,
						})
						a.registerCodeFieldMinimal(c, p)
					}
					if a.err != "" {
						ui.Text(c, a.err).FontSize(12).TextColor(p.Danger)
					} else if a.authNotice != "" && !registering {
						ui.Text(c, a.authNotice).FontSize(12).TextColor(p.Success)
					} else if a.authRegCodeInfo != "" && registering {
						ui.Text(c, a.authRegCodeInfo).FontSize(12).TextColor(p.Success)
					}
					if !registering {
						ui.Row(c).WidthPercent(100).Justify(ui.End).Children(func() {
							minimalTextButton(c, p, "Forgot password?", a.openPasswordReset)
						})
					}

					submitLabel := "Sign in"
					if registering {
						submitLabel = "Create account"
					}
					if a.busy {
						submitLabel = "Signing in…"
					}
					btn := minimalPillButton(c, p, submitLabel, icons.SVG(icons.ArrowRight), true, a.busy, a.submitAuth)
					btn.WidthPercent(100).Height(42)

					minimalDivider(c, p)
					ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Icon(c, icons.SVG(icons.Link)).Size(14, 14).TextColor(p.TextMuted)
						ui.Text(c, tr("No account needed for one-time assistance.")).FontSize(12).TextColor(p.TextMuted).Grow(1)
						minimalTextButton(c, p, "Start assisting", func() {
							a.selectNav(navQuickConnect)
						})
					})
				})
				ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "DeskPeer v"+currentVersion()).FontSize(12).TextColor(p.TextMuted)
					ui.Box(c).Grow(1)
					minimalTextButton(c, p, "Share this PC", func() {
						a.selectNav(navLocalHost)
					})
					minimalTextButton(c, p, "Settings", func() {
						a.selectNav(navSettings)
					})
				})
			})
		})
	})
}

func (a *app) minimalGuestBrandPanel(c *ui.Context, p palette) {
	bar := c.TitleBar()
	topH := max(bar.Height, float32(48))
	ui.Column(c).
		Width(400).
		HeightPercent(100).
		Shrink(0).
		Background(p.AccentSoft).
		Border(1, p.Border).
		Children(func() {
			ui.Row(c).
				Height(topH).
				WidthPercent(100).
				Shrink(0).
				Padding(0, 24, 0, bar.Left+20).
				Gap(9).
				AlignItems(ui.Center).
				DragWindow().
				Children(func() {
					deskpeerMark(c, p, 26)
					ui.Text(c, "DeskPeer").FontSize(15).FontWeight(700).TextColor(p.Text)
					ui.Box(c).Grow(1)
					ui.Box(c).Padding(1, 8).Radius(999).Background(p.CardBG).Border(1, p.AccentSoftBorder).Children(func() {
						ui.Text(c, "Minimal").FontSize(12).FontWeight(700).TextColor(p.AccentOnSurface)
					})
				})

			ui.Column(c).WidthPercent(100).Grow(1).Padding(10, 30, 26, 30).Gap(16).Children(func() {
				ui.Text(c, tr("Control any computer in seconds.")).FontSize(30).FontWeight(700).LineHeight(1.2).TextColor(p.Text)
				ui.Text(c, tr("Sign in to sync your own computers, or use a 9-digit remote code without creating an account.")).
					FontSize(12).LineHeight(1.55).TextColor(p.TextMuted)
				ui.Box(c).Height(4)

				minimalSoftCard(c, p, 14, 16, 8, func() {
					ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(9).Children(func() {
						onboardingStepBadge(c, p, "1", true)
						ui.Text(c, tr("Control your own computers")).FontSize(12).FontWeight(700).TextColor(p.Text)
					})
					ui.Text(c, tr("Sign in with the same account on multiple PCs for one-click connection & unattended access.")).
						FontSize(12).LineHeight(1.45).TextColor(p.TextMuted)
				})
				minimalSoftCard(c, p, 14, 16, 8, func() {
					ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(9).Children(func() {
						onboardingStepBadge(c, p, "2", false)
						ui.Text(c, tr("One-time remote assistance")).FontSize(12).FontWeight(700).TextColor(p.Text)
					})
					ui.Text(c, tr("No account needed — enter a partner's 9-digit Remote code to connect immediately.")).
						FontSize(12).LineHeight(1.45).TextColor(p.TextMuted)
				})

				ui.Box(c).Grow(1)
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icons.SVG(icons.Shield)).Size(14, 14).TextColor(p.TextMuted)
					ui.Text(c, tr("Remote Desktop · P2P Direct")).FontSize(12).FontWeight(600).TextColor(p.TextMuted)
					ui.Box(c).Grow(1)
					ui.Text(c, "v"+currentVersion()).FontSize(12).TextColor(p.TextMuted)
				})
			})
		})
}
