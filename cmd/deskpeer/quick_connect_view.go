package main

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/guestcode"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/unattended"
)

// quickConnectView implements D03: Stitch Dual-Wing Guest Share (STAGE-A) + Optical Bridge + Quick Dial (STAGE-B).
func (a *app) quickConnectView(c *ui.Context, p palette) {
	codePath := managedAgentGuestCodePath()
	policyPath := guestcode.PolicyPathFor(codePath)
	state := a.guestShare
	active := state.Code != "" && !state.Expired(time.Now())
	policy := guestcode.DefaultSharePolicy()
	if a.guestPolicyLoaded {
		policy = a.guestPolicy
	}
	savePolicy := func(next guestcode.SharePolicy) {
		a.guestPolicy = next
		a.guestPolicyLoaded = true
		if err := guestcode.SavePolicy(policyPath, next); err != nil {
			a.showToast(readableError(err), badgeDanger)
		} else {
			a.showToast(tr("Pre-connection guest policy updated"), badgeSuccess)
		}
	}

	remainingSec := int64(0)
	ttlSec := state.ExpiresAt - state.UpdatedAt
	if ttlSec <= 0 {
		ttlSec = 600
	}
	if active {
		remainingSec = state.ExpiresAt - time.Now().Unix()
		if remainingSec < 0 {
			remainingSec = 0
		}
	}
	ttlMins := max(1, int((ttlSec+30)/60))
	remainStr := fmt.Sprintf("%02d:%02d", remainingSec/60, remainingSec%60)

	localCodeDisplay := "•••  ·  •••  ·  •••"
	if active {
		raw := guestCodeDigits(state.Code)
		if len(raw) == 9 {
			localCodeDisplay = fmt.Sprintf("%s  ·  %s  ·  %s", raw[0:3], raw[3:6], raw[6:9])
		} else {
			localCodeDisplay = formatRemoteCode(state.Code)
		}
	}

	fp := "UNVERIFIED"
	if a.identity != nil {
		if pub, err := a.identity.PublicBundle(); err == nil && pub != "" {
			fp = client.FormatPublicKeyFingerprint(pub)
		}
	}
	digits := guestCodeDigits(a.guestCodeInput)

	recessedBG := p.StageBG
	if !p.Dark {
		recessedBG = p.SurfaceSubtle
	}

	ui.Column(c).Fill().Background(p.WindowBG).Children(func() {
		// 1. TOP D03 MESH TELEMETRY BAR (28px)
		ui.Row(c).WidthPercent(100).Height(28).Padding(0, 14).Gap(8).AlignItems(ui.Center).Background(p.SidebarBG).Shrink(0).Children(func() {
			meshDot := p.TextMuted
			meshLabel := tr("SIGNALING OFFLINE")
			if a.signalOnline {
				meshDot = p.Success
				meshLabel = tr("P2P MESH READY")
			}
			ui.Box(c).Width(6).Height(6).Radius(3).Background(meshDot)
			ui.Text(c, meshLabel).FontSize(10).FontWeight(700).TextColor(meshDot)
			ui.Box(c).Grow(1)
			lanBtn := ui.Button(c, tr("LAN Quick Share")).Height(22).Padding(0, 8).Radius(6).OnClick(a.openLANShareModal)
			if a.isLANShareRunning() {
				lanBtn.Border(1, p.Success)
			}
			ui.Text(c, tr("X25519 Ephemeral Key Valid")).FontSize(10).FontWeight(600).TextColor(p.Accent)
		})
		ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)

		// 2. DUAL-WING + CENTER OPTICAL BRIDGE
		ui.Row(c).Grow(1).WidthPercent(100).MinHeight(0).Children(func() {
			// LEFT WING (STAGE-A: SHARE THIS PC)
			ui.Column(c).Grow(1).HeightPercent(100).MinWidth(0).Children(func() {
				ui.Scroll(c).Grow(1).WidthPercent(100).Children(func() {
					ui.Column(c).WidthPercent(100).Padding(16, 16, 16, 18).Gap(12).Children(func() {
						// Wing Header
						ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(7).Children(func() {
							ui.Column(c).Grow(1).Gap(2).Children(func() {
								ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
									tText(c, "Share this PC").FontSize(15.5).FontWeight(700).TextColor(p.Text)
									ui.Box(c).Padding(2, 6).Radius(5).Background(p.AmethystSoft).Border(1, p.AmethystBorder).Children(func() {
										ui.Text(c, "STAGE-A").FontSize(9).FontWeight(700).TextColor(p.Amethyst)
									})
								})
								ui.Text(c, trf("This PC · %s", localHostName())).FontSize(10.5).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
							})
							waitTone := badgeNeutral
							waitLbl := "Not ready"
							if active {
								waitTone = badgeSuccess
								waitLbl = "Waiting"
							}
							pillBadge(c, p, waitLbl, waitTone)
						})

						// Fixed 9-Digit Device Code Card (for permanent device-code + unattended PIN)
						if fixedCode := a.localFixedDeviceCode(); len(fixedCode) == 9 {
							fixedDisplay := fmt.Sprintf("%s  ·  %s  ·  %s", fixedCode[0:3], fixedCode[3:6], fixedCode[6:9])
							elevatedCard(c, p, 14, 15, 10, func() {
								ui.Row(c).WidthPercent(100).MinHeight(shareCodeCardHeaderHeight).AlignItems(ui.Center).Gap(8).Children(func() {
									tText(c, "Permanent device code · Unattended").FontSize(11).FontWeight(650).TextColor(p.TextMuted)
									ui.Box(c).Grow(1)
									if !a.localUnattendedEnabled {
										pillBadge(c, p, "PIN off", badgeNeutral)
									} else if a.localUnattendedAllowExternal {
										pillBadge(c, p, "PIN · Anyone", badgeSuccess)
									} else {
										pillBadge(c, p, "PIN · Same account", badgeAccent)
									}
								})

								renderShareCodeWell(c, p, recessedBG, "Fixed device code well", fixedDisplay, p.Text)

								fixedHint := "Never changes. Set a 6-digit PIN in Security to connect without approval."
								if a.localUnattendedEnabled {
									if a.localUnattendedAllowExternal {
										fixedHint = "Never changes. Connect directly with your 6-digit PIN — no approval needed."
									} else {
										fixedHint = "Never changes. Only devices on your account can connect with the 6-digit PIN."
									}
								}
								ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
									tText(c, fixedHint).FontSize(10).LineHeight(1.3).TextColor(p.TextMuted).Grow(1)
									copyFixedLbl := "Copy device code"
									if a.fixedCodeCopied == fixedCode {
										copyFixedLbl = "Copied"
									}
									secondaryButton(c, p, copyFixedLbl, copySVG, false, func() {
										a.copyFixedDeviceCode(fixedCode)
									}).Height(29).PaddingX(11)
								})
							})
						} else {
							elevatedCard(c, p, 14, 15, 8, func() {
								ui.Row(c).WidthPercent(100).MinHeight(shareCodeCardHeaderHeight).AlignItems(ui.Center).Children(func() {
									tText(c, "Permanent device code · Unattended").FontSize(11).FontWeight(650).TextColor(p.TextMuted)
									ui.Box(c).Grow(1)
									if a.user.ID == "" {
										pillBadge(c, p, "Not signed in", badgeNeutral)
									} else {
										pillBadge(c, p, "Starting", badgeNeutral)
									}
								})
								if a.user.ID == "" {
									tText(c, "Sign in to get a permanent 9-digit device code for unattended access.").FontSize(10.5).LineHeight(1.35).TextColor(p.TextMuted)
								} else {
									tText(c, "Getting this PC's permanent device code…").FontSize(10.5).LineHeight(1.35).TextColor(p.TextMuted)
								}
							})
						}

						// Hero 9-Digit Guest Code Card
						elevatedCard(c, p, 14, 15, 10, func() {
							ui.Row(c).WidthPercent(100).MinHeight(shareCodeCardHeaderHeight).AlignItems(ui.Center).Children(func() {
								tText(c, "Temporary guest code · Approval needed").FontSize(11).FontWeight(650).TextColor(p.TextMuted)
								ui.Box(c).Grow(1)
								pillBadge(c, p, remainStr, badgeAccent)
							})

							renderShareCodeWell(c, p, recessedBG, "One-time guest handshake code well", localCodeDisplay, p.Accent)

							ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
								ui.Text(c, trf("Changes every %dm · Safe to share, you always approve first", ttlMins)).FontSize(10).LineHeight(1.3).TextColor(p.TextMuted).Grow(1)
								secondaryButton(c, p, "New code", refreshSVG, false, func() {
									if err := guestcode.RequestRotate(guestcode.RotateRequestPathFor(codePath)); err != nil {
										a.showToast(readableError(err), badgeDanger)
									} else {
										a.showToast(tr("Rotation requested"), badgeAccent)
									}
								}).Height(29).PaddingX(10)

								copyLbl := "Copy guest code"
								if a.guestCodeCopied == state.Code && state.Code != "" {
									copyLbl = "Copied"
								}
								primaryButton(c, p, copyLbl, copySVG, !active, func() {
									if !active {
										return
									}
									if err := clipboard.New().Write(clipboard.KindText, []byte(state.Code)); err != nil {
										a.showToast(tr("Copy failed"), badgeDanger)
										return
									}
									a.guestCodeCopySeq++
									seq := a.guestCodeCopySeq
									a.guestCodeCopied = state.Code
									a.showToast(tr("Remote code copied"), badgeSuccess)
									go func() {
										time.Sleep(2 * time.Second)
										a.update(func() {
											if a.guestCodeCopySeq == seq {
												a.guestCodeCopied = ""
											}
										})
									}()
								}).Height(29).PaddingX(11)
							})
						})

						// Guest Permission Presets (2x2 Grid wired to guestcode.SharePolicy)
						elevatedCard(c, p, 14, 15, 10, func() {
							ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
								tText(c, "Allowed for guests").FontSize(11.5).FontWeight(700).TextColor(p.Text)
								ui.Box(c).Grow(1)
							})

							origInput := policy.DefaultPermissions.Mouse && policy.DefaultPermissions.Keyboard
							allowInput := origInput
							allowClip := policy.DefaultPermissions.Clipboard
							allowFiles := policy.DefaultPermissions.Files
							allowAudio := policy.DefaultPermissions.AudioSystem

							ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
								ui.Column(c).Grow(1).Padding(8, 10).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
									tCheckbox(c, &allowInput, "Remote Input")
								})
								ui.Column(c).Grow(1).Padding(8, 10).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
									tCheckbox(c, &allowClip, "Clipboard")
								})
							})
							ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
								ui.Column(c).Grow(1).Padding(8, 10).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
									tCheckbox(c, &allowFiles, "File transfer")
								})
								ui.Column(c).Grow(1).Padding(8, 10).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
									tCheckbox(c, &allowAudio, "Audio")
								})
							})

							if allowInput != origInput || allowClip != policy.DefaultPermissions.Clipboard || allowFiles != policy.DefaultPermissions.Files || allowAudio != policy.DefaultPermissions.AudioSystem {
								next := policy
								next.DefaultPermissions.Mouse = allowInput
								next.DefaultPermissions.Keyboard = allowInput
								next.DefaultPermissions.Clipboard = allowClip
								next.DefaultPermissions.Files = allowFiles
								next.DefaultPermissions.AudioSystem = allowAudio
								savePolicy(next)
							}

							ui.Row(c).WidthPercent(100).Padding(8, 10).Radius(8).Background(p.AccentSoft).Border(1, p.AccentSoftBorder).Gap(7).AlignItems(ui.Center).Children(func() {
								ui.Icon(c, shieldSVG).Size(14, 14).TextColor(p.Accent)
								tText(c, "Anyone connecting with a code must wait for you to click Approve.").FontSize(10.5).LineHeight(1.35).TextColor(p.TextMuted).Grow(1)
							})
						})
					})
				})
			})

			// CENTER OPTICAL BRIDGE (174px, Stitch D03)
			ui.Box(c).Width(1).HeightPercent(100).Background(p.Border)
			a.quickCodeOpticalBridge(c, p, 174)
			ui.Box(c).Width(1).HeightPercent(100).Background(p.Border)

			// RIGHT WING (STAGE-B: QUICK CONNECT TO REMOTE CODE)
			ui.Column(c).Grow(1).HeightPercent(100).MinWidth(0).Children(func() {
				ui.Scroll(c).Grow(1).WidthPercent(100).Children(func() {
					ui.Column(c).WidthPercent(100).Padding(16, 18, 16, 16).Gap(12).Children(func() {
						// Wing Header
						ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(7).Children(func() {
							ui.Column(c).Grow(1).Gap(2).Children(func() {
								ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
									tText(c, "Connect to another PC").FontSize(15.5).FontWeight(700).TextColor(p.Text)
									ui.Box(c).Padding(2, 6).Radius(5).Background(p.AmethystSoft).Border(1, p.AmethystBorder).Children(func() {
										ui.Text(c, "STAGE-B").FontSize(9).FontWeight(700).TextColor(p.Amethyst)
									})
								})
								tText(c, "Ask approval for quick help, or use Unattended with a permanent code + PIN").FontSize(10.5).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
							})
							pillBadge(c, p, "CLIENT READY", badgeNeutral)
						})

						if a.err != "" {
							errorBanner(c, p, "Unable to connect", a.err)
						}

						pinErr := a.err == tr("Enter the 6-digit unattended PIN, or switch to Manual approval.") ||
							a.err == tr("Unattended PIN must be exactly 6 digits.") ||
							a.err == tr("External unattended access is disabled on this device.") ||
							a.err == tr("Too many unattended PIN attempts. Please wait and try again.") ||
							a.err == tr("Unattended access is not enabled or the PIN is incorrect.") ||
							a.err == tr("That is a temporary guest code and does not support PIN. Use their permanent device code, or switch to Manual approval.")
						codeErr := a.err != "" && !pinErr

						// 3-Group Large Display + Connection Mode Switch + Synchronized Input
						elevatedCard(c, p, 14, 15, 10, func() {
							ui.Row(c).WidthPercent(100).MinHeight(shareCodeCardHeaderHeight).AlignItems(ui.Center).Gap(8).Children(func() {
								codeHeader := "Target 9-digit code"
								if a.quickConnectMode == 1 {
									codeHeader = "Target permanent device code"
								}
								tText(c, codeHeader).FontSize(11).FontWeight(650).TextColor(p.TextMuted)
								ui.Box(c).Grow(1)
								if compactSegmented(c, p, &a.quickConnectMode, tr("Connection mode"), "Manual approval", "Unattended mode") {
									a.err = ""
								}
							})

							// 3 Big Recessed Digit Boxes (SEG-1 | SEG-2 | SEG-3)
							ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
								for g := range 3 {
									seg := ""
									hasAny := false
									for i := range 3 {
										idx := g*3 + i
										if idx < len(digits) {
											seg += string(digits[idx])
											hasAny = true
										} else {
											seg += "•"
										}
									}
									boxBorder := p.Border
									textFG := p.TextMuted
									if hasAny {
										boxBorder = p.AccentSoftBorder
										textFG = p.Text
									}
									segBox := ui.Column(c).Label(fmt.Sprintf("Remote code segment %d", g+1)).Grow(1).Height(shareCodeWellHeight).Radius(10).Background(recessedBG).Border(1, boxBorder).Padding(8, 10).Center().Gap(2)
									apply12TSurfaceMotion(c, segBox)
									segBox.Children(func() {
										ui.Text(c, seg).FontSize(shareCodeFontSize).FontWeight(700).LetterSpacing(shareCodeLetterSpacing).TextColor(textFG)
										ui.Text(c, fmt.Sprintf("SEG-%d", g+1)).FontSize(8.5).TextColor(p.TextMuted)
									})
								}
							})

							ui.Column(c).WidthPercent(100).Gap(4).Children(func() {
								codeInputHint := "Enter their temporary guest code or permanent code (paste supported)"
								if a.quickConnectMode == 1 {
									codeInputHint = "Enter their permanent device code (not a 10-min guest code)"
								}
								ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
									motion.ApplyTextSwap(tText(c, codeInputHint).FontSize(10).TextColor(p.TextMuted).SingleLine().TruncateMiddle().Grow(1), reduceMotion12T(c))
									if len(digits) > 0 {
										clearBtn := ui.ButtonBase(c).Label(tr("Clear")).Height(20).Padding(0, 7).Radius(6).Background(p.FlatButtonBG).Border(1, p.Border).Shrink(0)
										apply12TButtonMotion(c, clearBtn, false)
										clearBtn.Children(func() {
											ui.Text(c, tr("Clear")).FontSize(9.5).FontWeight(600).TextColor(p.TextMuted)
										})
										if clearBtn.Clicked() {
											a.guestCodeInput = ""
											a.err = ""
										}
									}
								})
								textInputField(c, p, &a.guestCodeInput, textInputOptions{
									Label:       "Remote code",
									Placeholder: "123 456 789",
									Icon:        linkSVG,
									Height:      36,
									MaxLength:   11,
									Format:      formatGuestCodeInputWithCaret,
									Selection:   &a.guestCodeSelection,
									Autofill:    ui.AutofillOneTimeCode,
									HasError:    codeErr,
									OnSubmit:    a.connectGuestCode,
									OnChange: func() {
										if a.err != "" {
											a.err = ""
										}
									},
								})
							})

							if a.quickConnectMode == 1 {
								pinWrap := ui.Column(c).WidthPercent(100).Gap(4)
								motion.ApplyCollapseTransition(pinWrap, "12t-qc-pin", reduceMotion12T(c)).Children(func() {
									tText(c, "Target 6-digit unattended PIN").FontSize(11).FontWeight(650).TextColor(p.TextMuted)
									tText(c, "Set in the target PC's Security settings. Connects directly without a popup.").FontSize(10).LineHeight(1.3).TextColor(p.TextMuted)
									passwordInputField(c, p, &a.guestUnattendedPIN, passwordInputOptions{
										Label:       "Target 6-digit unattended PIN",
										Placeholder: "Enter 6-digit PIN",
										ShowLabel:   "Show unattended PIN",
										HideLabel:   "Hide unattended PIN",
										Show:        &a.showGuestUnattendedPIN,
										Height:      36,
										Autofill:    ui.AutofillPassword,
										HasError:    pinErr,
										OnSubmit:    a.connectGuestCode,
										OnChange: func() {
											if pin := unattended.NormalizePIN(a.guestUnattendedPIN); pin != a.guestUnattendedPIN {
												a.guestUnattendedPIN = pin
											}
											if a.err != "" {
												a.err = ""
											}
										},
									})
								})
							}

							a.renderLegacyQuickConnectSessionControls(c, p, fp)
						})

						// Recent Dial History (Stitch D03 compact list with Fill button)
						elevatedCard(c, p, 12, 15, 8, func() {
							ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
								tText(c, "Recent codes").FontSize(11).FontWeight(700).TextColor(p.Text)
								ui.Box(c).Grow(1)
								if len(a.localPrefs.RecentDialCodes) > 0 {
									pillBadge(c, p, fmt.Sprintf("%d", len(a.localPrefs.RecentDialCodes)), badgeNeutral)
								}
							})
							if len(a.localPrefs.RecentDialCodes) == 0 {
								tText(c, "No recent remote codes yet.").FontSize(10.5).TextColor(p.TextMuted)
								return
							}
							for _, item := range a.localPrefs.RecentDialCodes {
								entry := item
								btn := ui.ButtonBase(c).
									Label(formatRemoteCode(entry.Code)).
									WidthPercent(100).
									Padding(7, 10).
									Radius(8).
									Background(p.SurfaceSubtle).
									Border(1, p.Border)
								if btn.Hovered() {
									btn.Background(p.SurfaceHover)
								}
								btn.Children(func() {
									ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
										ui.Box(c).Width(6).Height(6).Radius(3).Background(p.Success)
										name := entry.TargetName
										if name == "" {
											name = time.Unix(entry.LastUsedUnix, 0).Local().Format("01-02 15:04")
										}
										ui.Text(c, name).FontSize(11).FontWeight(650).TextColor(p.Text).SingleLine().TruncateMiddle().Grow(1)
										ui.Text(c, formatRemoteCode(entry.Code)).FontSize(11).FontWeight(700).TextColor(p.Accent)
										ui.Text(c, tr("Fill ↵")).FontSize(10).FontWeight(650).TextColor(p.Accent)
									})
								})
								if btn.Clicked() {
									a.guestCodeInput = formatRemoteCode(entry.Code)
									a.err = ""
								}
							}
						})
					})
				})
			})
		})

		// Unified bottom dual-port footer bar across Left Wing / Optical Bridge / Right Wing
		ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)
		ui.Row(c).WidthPercent(100).Height(28).Background(p.SidebarBG).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Row(c).Grow(1).HeightPercent(100).Padding(0, 16).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Width(6).Height(6).Radius(3).Background(localAgentDot(p, active)).Shrink(0)
				tText(c, "OUT Port · Local sender ready").FontSize(10).TextColor(p.TextMuted).SingleLine()
				ui.Box(c).Grow(1)
				ui.Text(c, "E2EE · AES-GCM").FontSize(9.5).TextColor(p.TextMuted).Shrink(0)
			})
			ui.Box(c).Width(1).HeightPercent(100).Background(p.Border)
			ui.Row(c).Grow(1).HeightPercent(100).Padding(0, 16).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Width(6).Height(6).Radius(3).Background(p.Amethyst).Shrink(0)
				tText(c, "IN Port · Receiver ready").FontSize(10).TextColor(p.TextMuted).SingleLine()
				ui.Box(c).Grow(1)
				ui.Text(c, "DTLS BIND").FontSize(9.5).TextColor(p.TextMuted).Shrink(0)
			})
		})
	})
}

func (a *app) quickCodeOpticalBridge(c *ui.Context, p palette, width float32) {
	turnOn := a.transportMode == 1
	reduceMotion := c.Preferences().ReduceMotion
	bridgeBG := p.StageBG
	if !p.Dark {
		bridgeBG = p.SidebarBG
	}
	ui.Column(c).Width(width).HeightPercent(100).Shrink(0).Background(bridgeBG).Padding(12, 0).AlignItems(ui.Center).Children(func() {
		ui.Column(c).WidthPercent(100).Padding(0, 10).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Padding(3, 8).Radius(6).Background(p.CardBG).Border(1, p.Border).Children(func() {
				ui.Text(c, "OPTICAL_BRIDGE").FontSize(9.5).FontWeight(700).LetterSpacing(0.8).TextColor(p.TextMuted)
			})
			if a.signalOnline && a.signalRTTMs > 0 {
				ui.Box(c).Height(4)
				sigBadge := trf("Signaling %d ms · P2P", a.signalRTTMs)
				sigColor := p.Success
				if turnOn {
					sigBadge = trf("Signaling %d ms · TURN", a.signalRTTMs)
					sigColor = p.Warning
				}
				ui.Text(c, sigBadge).FontSize(9.5).FontWeight(650).TextColor(sigColor)
			}
		})

		ui.Box(c).WidthPercent(100).Grow(1).MinHeight(140).Draw(func(painter *ui.Painter, rect ui.Rect) {
			dotColor := ui.RGBA(246, 239, 250, 0.04)
			if !p.Dark {
				dotColor = ui.RGBA(20, 17, 23, 0.05)
			}
			for gx := rect.X + 12; gx < rect.X+rect.W-8; gx += 16 {
				for gy := rect.Y + 14; gy < rect.Y+rect.H-14; gy += 16 {
					painter.Fill(ui.Rect{X: gx, Y: gy, W: 1.2, H: 1.2}, dotColor, 1)
				}
			}

			// Symmetric Horizontal Dual-Port E2EE Optical Coupler + Vertical Telemetry Spine
			cx := rect.X + rect.W*0.5
			cy := rect.Y + clampF32(rect.H*0.34, 84, 155)
			leftX := rect.X + 1
			rightX := rect.X + rect.W - 1
			leftEnd := max(leftX+10, cx-24)
			rightStart := min(rightX-10, cx+24)

			rightColor := p.Amethyst
			if turnOn {
				rightColor = p.Warning
			}
			coreColor := p.Accent
			if a.signalOnline {
				coreColor = p.Success
			}

			// Vertical telemetry spine linking coupler to DTLS/TURN stack below
			spine := &ui.Path{}
			spine.MoveTo(cx, cy+26)
			spine.LineTo(cx, rect.Y+rect.H-6)
			spine.Dash(0, 3, 4).Cap(ui.RoundCap)
			painter.StrokePath(spine, 1.0, withAlpha(p.BorderStrong, 0.55))

			auraAlpha, sheathAlpha := float32(0.08), float32(0.18)
			if p.Dark {
				auraAlpha, sheathAlpha = 0.14, 0.25
			}
			drawHBeam := func(xA, xB float32, col ui.Color) {
				beam := &ui.Path{}
				beam.MoveTo(xA, cy)
				beam.LineTo(xB, cy)
				beam.Cap(ui.RoundCap)
				painter.StrokePath(beam, 5.0, withAlpha(col, auraAlpha))
				painter.StrokePath(beam, 2.2, withAlpha(col, sheathAlpha))
				painter.StrokePath(beam, 1.5, col)

				// Subtle right-pointing directional micro-chevron midway along beam
				mx := (xA + xB) * 0.5
				chev := &ui.Path{}
				chev.MoveTo(mx-2.5, cy-3)
				chev.LineTo(mx+1.5, cy)
				chev.LineTo(mx-2.5, cy+3)
				chev.Cap(ui.RoundCap)
				painter.StrokePath(chev, 1.2, withAlpha(col, 0.72))
			}

			// Left beam (STAGE-A OUT -> coupler) and Right beam (coupler -> STAGE-B IN)
			drawHBeam(leftX, leftEnd, p.Accent)
			drawHBeam(rightStart, rightX, rightColor)

			// Gentle comet gliding OUT -> coupler -> IN (paused during active remote sessions or ReduceMotion)
			if !reduceMotion && a.shouldAnimateBackgroundOptical() {
				painter.AnimationFrameRate(60)
				sec := float32(painter.Now().Sub(photonEpoch).Seconds())
				phase := float32(math.Mod(float64(sec*0.35), 1.0))
				var bx float32
				var col ui.Color
				var fade float32
				if phase < 0.45 {
					t := phase / 0.45
					bx = leftX + (leftEnd-leftX)*t
					col = p.Accent
					fade = min(clampF32(t/0.15, 0, 1), clampF32((1-t)/0.15, 0, 1))
				} else if phase > 0.55 {
					t := (phase - 0.55) / 0.45
					bx = rightStart + (rightX-rightStart)*t
					col = rightColor
					fade = min(clampF32(t/0.15, 0, 1), clampF32((1-t)/0.15, 0, 1))
				}
				if fade > 0.01 {
					painter.Fill(ui.Rect{X: bx - 4.5, Y: cy - 4.5, W: 9, H: 9}, withAlpha(col, 0.25*fade), 4.5)
					painter.Fill(ui.Rect{X: bx - 2.2, Y: cy - 2.2, W: 4.4, H: 4.4}, withAlpha(ui.Hex("#FFFFFF"), 0.92*fade), 2.2)
				}
			}

			// Flush side-wing socket bezels
			drawFlushSocket(painter, leftX, cy, p.Accent, p.CardBG)
			drawFlushSocket(painter, rightX, cy, rightColor, p.CardBG)

			// Central E2EE Coupler Medallion
			painter.Fill(ui.Rect{X: cx - 28, Y: cy - 28, W: 56, H: 56}, withAlpha(coreColor, 0.06), 28)
			painter.Stroke(ui.Rect{X: cx - 22, Y: cy - 22, W: 44, H: 44}, withAlpha(p.BorderStrong, 0.65), 22, 1.0)
			// 4 compass reticle ticks
			painter.Fill(ui.Rect{X: cx - 0.6, Y: cy - 24, W: 1.2, H: 3}, withAlpha(p.BorderStrong, 0.7), 0.6)
			painter.Fill(ui.Rect{X: cx - 0.6, Y: cy + 21, W: 1.2, H: 3}, withAlpha(p.BorderStrong, 0.7), 0.6)
			painter.Fill(ui.Rect{X: cx - 24, Y: cy - 0.6, W: 3, H: 1.2}, withAlpha(p.BorderStrong, 0.7), 0.6)
			painter.Fill(ui.Rect{X: cx + 21, Y: cy - 0.6, W: 3, H: 1.2}, withAlpha(p.BorderStrong, 0.7), 0.6)

			// Inner lens & interlocked E2EE peer rings
			painter.Fill(ui.Rect{X: cx - 14, Y: cy - 14, W: 28, H: 28}, p.CardBG, 14)
			painter.Stroke(ui.Rect{X: cx - 14, Y: cy - 14, W: 28, H: 28}, coreColor, 14, 1.6)
			painter.Stroke(ui.Rect{X: cx - 7.5, Y: cy - 4.5, W: 9, H: 9}, p.Accent, 4.5, 1.4)
			painter.Stroke(ui.Rect{X: cx - 1.5, Y: cy - 4.5, W: 9, H: 9}, rightColor, 4.5, 1.4)
		})

		ui.Column(c).WidthPercent(100).Padding(0, 10).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Column(c).WidthPercent(100).Padding(7, 8).Radius(8).Background(p.CardBG).Border(1, p.Border).Gap(2).Center().Children(func() {
				ui.Text(c, "WebRTC P2P").FontSize(10).FontWeight(700).TextColor(p.Success)
				ui.Text(c, "DTLS 1.3 · X25519").FontSize(9).TextColor(p.TextMuted)
			})
			turnLbl := tr("TURN · Off")
			turnBG := p.NeutralBadgeBG
			turnFG := p.TextMuted
			turnBorder := p.NeutralBadgeBorder
			turnDot := p.TextMuted
			if turnOn {
				turnLbl = tr("TURN · On")
				turnBG = p.WarningSoft
				turnFG = p.Warning
				turnBorder = p.WarningBorder
				turnDot = p.Warning
			}
			turnBtn := ui.ButtonBase(c).
				Label(tr("TURN relay fallback")).
				WidthPercent(100).
				Height(28).
				Padding(0, 10).
				Radius(8).
				Gap(6).
				Center().
				Background(turnBG).
				Border(1, turnBorder)
			turnBtn.Children(func() {
				ui.Box(c).Width(5.5).Height(5.5).Radius(3).Background(turnDot).Shrink(0)
				ui.Text(c, turnLbl).FontSize(10).FontWeight(650).TextColor(turnFG).SingleLine()
			})
			if turnBtn.Clicked() {
				a.setUserTransportMode(a.transportMode == 0)
			}
		})
	})
}

const (
	shareCodeFontSize         = 26
	shareCodeLetterSpacing    = 2.2
	shareCodeCardHeaderHeight = 28
	shareCodeWellHeight       = 68
)

func renderShareCodeWell(c *ui.Context, p palette, bg ui.Color, label, display string, textColor ui.Color) {
	ui.Column(c).Label(label).WidthPercent(100).Height(shareCodeWellHeight).Padding(0, 12).Radius(10).Background(bg).Border(1, p.Border).Center().Children(func() {
		ui.Text(c, display).FontSize(shareCodeFontSize).FontWeight(700).LetterSpacing(shareCodeLetterSpacing).TextColor(textColor)
	})
}

func compactSegmented(c *ui.Context, p palette, selected *int, accessibleLabel string, labels ...string) bool {
	changed := false
	hc := c.Preferences().HighContrast
	track := ui.Row(c).
		Height(28).
		Background(p.FlatTrackBG).
		Radius(8).
		Padding(2).
		Gap(2).
		Shrink(0)
	if hc {
		track.Border(1, p.ControlBorder)
	}
	track.Children(func() {
		for idx, raw := range labels {
			idx := idx
			label := tr(raw)
			active := *selected == idx
			item := ui.ButtonBase(c).Label(accessibleLabel + " · " + label).Height(24).PaddingX(9).Radius(6).Center().Shrink(0)
			textColor := p.TextMuted
			weight := 500
			if active {
				item.Background(p.FlatThumbBG)
				if hc {
					item.Border(1, p.ControlBorder)
				} else {
					item.Border(1, p.Border)
				}
				textColor = p.Text
				weight = 650
			} else if item.Pressed() {
				item.Background(p.SurfacePressed)
				textColor = p.Text
			} else if item.Hovered() {
				item.Background(p.FlatNavHoverBG)
				textColor = p.Text
			}
			item.Children(func() {
				ui.Text(c, label).FontSize(10.5).FontWeight(weight).TextColor(textColor).SingleLine()
			})
			if item.Clicked() && *selected != idx {
				*selected = idx
				changed = true
			}
		}
	})
	return changed
}
