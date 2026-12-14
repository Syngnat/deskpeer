package main

import (
	"context"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
)

const (
	authModeSignIn = iota
	authModeRegister
	authModeQR
)

// signInWorkspace implements D07: 12T 2-column Zero-Trust Enclave Login (Account / Register / Mobile QR).
func (a *app) signInWorkspace(c *ui.Context, p palette) {
	registering := a.authMode == authModeRegister
	qrMode := a.authMode == authModeQR

	ui.Row(c).Fill().Background(p.WindowBG).Children(func() {
		// LEFT HERO ENCLAVE
		if w, _ := c.Size(); w == 0 || w >= 920 {
			obsidianFrom := ui.Hex("#1E1724")
			obsidianTo := ui.Hex("#141117")
			if !p.Dark {
				obsidianFrom = ui.Hex("#EFE9F4")
				obsidianTo = ui.Hex("#E3D9ED")
			}
			ui.Column(c).
				Width(380).
				HeightPercent(100).
				Shrink(0).
				Padding(28, 28).
				Gap(16).
				LinearGradient(ui.LinearGradient{From: obsidianFrom, To: obsidianTo, Angle: 145, Oklab: true}).
				Border(1, p.Border).
				Children(func() {
					ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
						deskpeerMark(c, p, 34)
						ui.Column(c).Gap(1).Children(func() {
							ui.Text(c, "DeskPeer").FontSize(16).FontWeight(700).TextColor(p.Text)
							tText(c, "Remote Desktop · P2P Direct").FontSize(10.5).FontWeight(650).TextColor(p.Accent)
						})
					})

					ui.Box(c).Height(6)
					tText(c, "Control any computer in seconds.").FontSize(24).FontWeight(700).LineHeight(1.25).TextColor(p.Text)
					tText(c, "Sign in to sync your own computers, or use a 9-digit remote code without creating an account.").FontSize(12).LineHeight(1.5).TextColor(p.TextMuted)

					elevatedCard(c, p, 12, 14, 8, func() {
						ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
							onboardingStepBadge(c, p, "1", true)
							tText(c, "Control your own computers").FontSize(12).FontWeight(700).TextColor(p.Text)
						})
						tText(c, "Sign in with the same account on multiple PCs for one-click connection & unattended access.").FontSize(11).LineHeight(1.45).TextColor(p.TextMuted)
					})

					elevatedCard(c, p, 12, 14, 8, func() {
						ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
							onboardingStepBadge(c, p, "2", false)
							tText(c, "One-time remote assistance").FontSize(12).FontWeight(700).TextColor(p.Text)
						})
						tText(c, "No account needed — enter a partner's 9-digit Remote code to connect immediately.").FontSize(11).LineHeight(1.45).TextColor(p.TextMuted)
					})

					ui.Box(c).Grow(1)
					ui.Row(c).Gap(8).Children(func() {
						secondaryButton(c, p, "Quick start guide", icons.SVG(icons.Help), false, a.openOnboardingGuide).Height(32)
						if runtime.GOOS == "darwin" {
							secondaryButton(c, p, "macOS permissions", shieldSVG, false, func() {
								a.showMacPermissions = true
								a.selectNav(navSettings)
							}).Height(32)
						}
					})
				})
		}

		// RIGHT AUTH CARD
		rm := reduceMotion12T(c)
		ui.Scroll(c).Grow(1).HeightPercent(100).Children(func() {
			ui.Column(c).WidthPercent(100).AlignItems(ui.Center).Padding(26, 28).Children(func() {
				ui.Column(c).WidthPercent(100).MaxWidth(448).Gap(12).Children(func() {
					authCard := elevatedCard(c, p, 22, 24, 13, func() {
						if craftedSegmentedFull(c, p, &a.authMode, tr("Account access"), "Sign in", "Create account", "Mobile QR Login") {
							a.authResetOpen = false
							a.authResetErr = ""
							a.authResetInfo = ""
							a.authNotice = ""
							a.err = ""
							a.qrAuthErr = ""
							if a.authMode != authModeQR {
								a.cancelQRPolling()
							} else if a.qrAuthStart.QRID == "" && !a.qrAuthBusy {
								a.startQRAuthFlow()
							}
							if a.authMode == authModeRegister {
								a.refreshAuthCapabilitiesAsync()
							}
						}

						if a.err != "" && !qrMode && !a.authResetOpen {
							errTitle := "Unable to sign in"
							if registering {
								errTitle = "Unable to create account"
							}
							errWrap := ui.Column(c).WidthPercent(100)
							motion.ApplyCollapseTransition(errWrap, "12t-auth-err", rm).Children(func() {
								errorBanner(c, p, errTitle, a.err)
							})
						} else if a.authNotice != "" && !qrMode && !registering && !a.authResetOpen {
							noticeWrap := ui.Column(c).WidthPercent(100)
							motion.ApplyCollapseTransition(noticeWrap, "12t-auth-notice", rm).Children(func() {
								ui.Row(c).WidthPercent(100).Padding(9, 12).Radius(8).Background(p.SuccessSoft).Border(1, p.Success).Gap(8).AlignItems(ui.Center).Children(func() {
									ui.Icon(c, icons.SVG(icons.Check)).Size(14, 14).TextColor(p.Success).Shrink(0)
									ui.Text(c, a.authNotice).FontSize(11).TextColor(p.Text).Grow(1)
								})
							})
						} else if a.authRegCodeInfo != "" && !qrMode && registering && !a.authResetOpen {
							infoWrap := ui.Column(c).WidthPercent(100)
							motion.ApplyCollapseTransition(infoWrap, "12t-auth-reg-info", rm).Children(func() {
								ui.Row(c).WidthPercent(100).Padding(9, 12).Radius(8).Background(p.SuccessSoft).Border(1, p.Success).Gap(8).AlignItems(ui.Center).Children(func() {
									ui.Icon(c, icons.SVG(icons.Check)).Size(14, 14).TextColor(p.Success).Shrink(0)
									ui.Text(c, a.authRegCodeInfo).FontSize(11).LineHeight(1.4).TextColor(p.Text).Grow(1)
								})
							})
						}

						bodyKind := "credentials"
						if a.authResetOpen {
							bodyKind = "reset"
						} else if qrMode {
							bodyKind = "qr"
						}
						authBody := ui.Column(c).WidthPercent(100).Gap(13)
						motion.ApplyContentSwap(authBody, "12t-auth-body:"+bodyKind, rm).Children(func() {
							if a.authResetOpen {
								a.resetPasswordContent12T(c, p, rm)
								return
							}
							if qrMode {
								a.qrLoginTabContent(c, p)
								return
							}

							fields := ui.Column(c).WidthPercent(100).Gap(13)
							motion.ApplyLayoutFollow(fields, rm).Children(func() {
								tField(c, "Email", func() {
									textInputField(c, p, &a.email, textInputOptions{
										Label:       "Email",
										Placeholder: "you@example.com",
										Icon:        mailSVG,
										Height:      39,
										Autofill:    ui.AutofillUsername,
										AutoFocus:   true,
										HasError:    a.err != "",
										OnSubmit:    a.submitAuth,
									})
								})

								ui.Column(c).WidthPercent(100).Gap(5).Children(func() {
									ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
										tText(c, "Password").FontSize(11).FontWeight(600).TextColor(p.TextMuted).Grow(1)
										if !registering {
											fbtn := ui.ButtonBase(c).Label(tr("Forgot password?")).Radius(4).Padding(0, 4)
											fbtn.Children(func() {
												tText(c, "Forgot password?").FontSize(11).FontWeight(600).TextColor(p.Accent)
											})
											if fbtn.Clicked() {
												a.openPasswordReset()
											}
										}
									})
									passwordInputField(c, p, &a.password, passwordInputOptions{
										Label:       "Password",
										Placeholder: "Enter your password",
										Show:        &a.showPassword,
										Height:      39,
										Autofill:    ui.AutofillPassword,
										HasError:    a.err != "",
										OnSubmit:    a.submitAuth,
									})
								})
								if registering {
									hintWrap := ui.Column(c).WidthPercent(100)
									motion.ApplyCollapseTransition(hintWrap, "12t-auth-pw-hint", rm).Children(func() {
										tText(c, "At least 6 characters, no spaces.").FontSize(10.5).TextColor(p.TextMuted)
									})
								}

								if registering {
									confirmWrap := ui.Column(c).WidthPercent(100)
									motion.ApplyCollapseTransition(confirmWrap, "12t-auth-confirm", rm).Children(func() {
										tField(c, "Confirm password", func() {
											passwordInputField(c, p, &a.confirmPassword, passwordInputOptions{
												Label:       "Confirm password",
												Placeholder: "Repeat your password",
												Show:        &a.showPassword,
												Height:      39,
												Autofill:    ui.AutofillPassword,
												HasError:    a.err != "",
												OnSubmit:    a.signUp,
											})
										})
									})
									a.registerCodeField12T(c, p, rm)
								}
							})

							submitLabel := "Sign in"
							if registering {
								submitLabel = "Create account"
							}
							if a.busy {
								if registering {
									submitLabel = "Creating account…"
								} else {
									submitLabel = "Signing in…"
								}
							}
							ctaWrap := ui.Column(c).WidthPercent(100)
							motion.ApplyLayoutFollow(ctaWrap, rm).Children(func() {
								primaryButton(c, p, submitLabel, arrowRightSVG, a.busy, a.submitAuth).WidthPercent(100).Height(40)
							})
						})
					})
					motion.ApplyHeightFollow(authCard, rm)

					// Prominent Guest Remote-Code Shortcut Card (visible at all window widths)
					guestWrap := ui.Column(c).WidthPercent(100)
					motion.ApplyLayoutFollow(guestWrap, rm).Children(func() {
						elevatedCard(c, p, 12, 16, 8, func() {
							ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(10).Children(func() {
								iconWell(c, p, linkSVG, 34, true)
								ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
									tText(c, "Just need a quick connection?").FontSize(12.5).FontWeight(700).TextColor(p.Text)
									tText(c, "Connect or share this PC with a 9-digit Remote code — no login required.").FontSize(11).LineHeight(1.35).TextColor(p.TextMuted)
								})
								secondaryButton(c, p, "Remote code", arrowRightSVG, false, func() {
									a.selectNav(navQuickConnect)
								}).Height(32).Shrink(0)
							})
						})
					})

					// Collapsible Advanced Signaling Server Card (collapsed by default for beginners)
					sigWrap := ui.Column(c).WidthPercent(100)
					motion.ApplyLayoutFollow(sigWrap, rm).Children(func() {
						elevatedCard(c, p, 10, 14, 8, func() {
							toggle := ui.ButtonBase(c).Label(tr("Custom signaling server")).WidthPercent(100).Radius(6).Padding(2, 2).AlignItems(ui.Center)
							apply12TButtonMotion(c, toggle, false)
							toggle.Children(func() {
								ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
									tText(c, "Advanced: Custom signaling server").FontSize(11).FontWeight(600).TextColor(p.TextMuted)
									ui.Box(c).Grow(1)
									if a.signalOnline && a.signalRTTMs > 0 {
										pillBadge(c, p, formatSignalRTTBadge(a.signalRTTMs, a.signalEdgePOP), badgeSuccess)
									} else {
										pillBadge(c, p, "Offline", badgeNeutral)
									}
									chev := icons.ChevronDown
									if a.loginAdvancedOpen {
										chev = icons.ChevronUp
									}
									ui.Icon(c, icons.SVG(chev)).Size(13, 13).TextColor(p.TextMuted)
								})
							})
							if toggle.Clicked() {
								a.loginAdvancedOpen = !a.loginAdvancedOpen
							}
							if a.loginAdvancedOpen {
								advWrap := ui.Column(c).WidthPercent(100).Gap(8)
								motion.ApplyCollapseTransition(advWrap, "12t-login-adv-sig", rm).Children(func() {
									tText(c, "Leave blank to use the default server; enter a custom https:// URL to override.").FontSize(10).TextColor(p.TextMuted)
									ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
										textInputField(c, p, &a.serverURLInput, textInputOptions{
											Label:       "Signaling Server",
											Placeholder: "Leave blank for default server",
											Icon:        serverSVG,
											Height:      32,
											OnSubmit:    func() { a.applyServerURL(a.serverURLInput) },
										}).Grow(1)
										secondaryButton(c, p, "Test RTT", refreshSVG, false, func() {
											a.applyServerURL(a.serverURLInput)
										}).Height(32)
									})
								})
							}
						})
					})
				})
			})
		})
	})
}

func (a *app) qrLoginTabContent(c *ui.Context, p palette) {
	if a.qrAuthErr != "" {
		errorBanner(c, p, "", a.qrAuthErr)
	}
	ui.Column(c).WidthPercent(100).AlignItems(ui.Center).Gap(10).Padding(6, 0).Children(func() {
		tText(c, "Scan on DeskPeer Mobile").FontSize(12).FontWeight(600).TextColor(p.Text)
		if a.qrAuthStart.QRID != "" {
			payload := "deskpeer://qr-approve?id=" + a.qrAuthStart.QRID
			qrCodeWidget(c, p, payload, 176)
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				pillBadge(c, p, "ID: "+shortID(a.qrAuthStart.QRID), badgeAccent)
				secondaryButton(c, p, "Copy", copySVG, false, func() {
					if err := clipboard.New().Write(clipboard.KindText, []byte(a.qrAuthStart.QRID)); err != nil {
						a.showToast(tr("Copy failed"), badgeDanger)
					} else {
						a.showToast(tr("Copied"), badgeSuccess)
					}
				}).Height(26)
			})
		} else {
			ui.Column(c).Width(176).Height(176).Radius(12).Background(p.SurfaceSubtle).Border(1, p.Border).Center().Children(func() {
				tText(c, "Waiting for QR session…").FontSize(11).TextColor(p.TextMuted)
			})
		}
		secondaryButton(c, p, "Generate QR Session", refreshSVG, a.qrAuthBusy, a.startQRAuthFlow).Height(32)
	})
}

func (a *app) cancelQRPolling() {
	if a.qrAuthPollingCancel != nil {
		a.qrAuthPollingCancel()
		a.qrAuthPollingCancel = nil
	}
}

func (a *app) startQRAuthFlow() {
	a.cancelQRPolling()
	a.qrAuthBusy = true
	a.qrAuthErr = ""
	ctx, cancel := context.WithCancel(context.Background())
	a.qrAuthPollingCancel = cancel
	go func() {
		c := a.apiClient()
		reqCtx, reqCancel := context.WithTimeout(ctx, 10*time.Second)
		started, err := c.StartQRAuth(reqCtx)
		reqCancel()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			a.update(func() {
				a.qrAuthBusy = false
				a.qrAuthErr = readableError(err)
			})
			return
		}
		if strings.TrimSpace(started.Challenge) == "" {
			a.update(func() {
				a.qrAuthBusy = false
				a.qrAuthErr = tr("QR login session is invalid. Generate a new one.")
			})
			return
		}
		expiresAt, parseErr := time.Parse(time.RFC3339, started.ExpiresAt)
		a.update(func() {
			a.qrAuthBusy = false
			a.qrAuthStart = started
		})

		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		consecutiveErrs := 0
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if parseErr == nil && time.Now().After(expiresAt) {
					a.update(func() {
						a.qrAuthStart.QRID = ""
						a.qrAuthErr = tr("QR login session expired. Generate a new one.")
					})
					return
				}
				pollCtx, pollCancel := context.WithTimeout(ctx, 8*time.Second)
				res, err := c.PollQRAuth(pollCtx, started.QRID, started.Challenge)
				pollCancel()
				if err != nil {
					if ctx.Err() != nil {
						return
					}
					consecutiveErrs++
					if consecutiveErrs >= 5 {
						a.update(func() {
							a.qrAuthStart.QRID = ""
							a.qrAuthErr = readableError(err)
						})
						return
					}
					continue
				}
				consecutiveErrs = 0
				switch strings.ToLower(res.Status) {
				case "approved":
					if res.AccessToken != "" && res.User.ID != "" {
						exp := time.Now().Add(time.Duration(max(res.ExpiresIn, 900)) * time.Second)
						c.SetSession(res.AccessToken, res.RefreshToken, exp)
						a.update(func() {
							a.qrAuthStart.QRID = ""
							a.cancelQRPolling()
						})
						authCtx, authCancel := context.WithTimeout(context.Background(), 20*time.Second)
						a.finishInteractiveAuth(authCtx, res.User)
						authCancel()
					}
					return
				case "expired":
					a.update(func() {
						a.qrAuthStart.QRID = ""
						a.qrAuthErr = tr("QR login session expired. Generate a new one.")
					})
					return
				}
			}
		}
	}()
}

func (a *app) submitAuth() {
	if a.authMode == authModeRegister {
		a.signUp()
		return
	}
	if a.authMode == authModeSignIn {
		a.signIn()
	}
}
