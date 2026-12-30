package remotecode

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// Render draws D03: symmetric Dual-Wing Remote Code & Local Share page directly on the N4 canvas.
func Render(c *ui.Context, tok styles.Tokens, st uibridge.AppState, act uibridge.Actions, reduceMotion bool) {
	ui.Column(c).WidthPercent(100).Grow(1).MinHeight(0).AlignItems(ui.Center).Padding(4, 20, 16, 20).Gap(12).Children(func() {
		// Top compact mesh telemetry bar (matching D03)
		ui.Box(c).WidthPercent(100).MaxWidth(1160).Shrink(0).Children(func() {
			kit.GrooveRow(c, tok, 6, 14, 10, styles.RadiusPill, func() {
				tone := styles.ToneNeutral
				lbl := act.Translate("Signaling offline")
				if st.Signal.Online {
					tone = styles.ToneSuccess
					lbl = act.Translate("P2P Mesh Ready")
				}
				kit.StatusPill(c, tok, lbl, tone, true)
				ui.Box(c).Grow(1)
				if st.LANShare.Running {
					kit.PrimaryButton(c, tok, act.Translate("LAN Quick Share"), kit.ButtonOpts{
						Icon:         icons.QrCode,
						Height:       26,
						ReduceMotion: reduceMotion,
					}, act.LANShare.Open)
				} else {
					kit.KeycapButton(c, tok, act.Translate("LAN Quick Share"), kit.ButtonOpts{
						Icon:         icons.QrCode,
						Height:       26,
						ReduceMotion: reduceMotion,
					}, act.LANShare.Open)
				}
				ui.Icon(c, icons.SVG(icons.Shield)).Size(float32(icons.SizeXS), float32(icons.SizeXS)).TextColor(tok.ColorSuccess)
				ui.Text(c, fmt.Sprintf("X25519 · %s", nonEmpty(st.LocalShare.Fingerprint, "VERIFIED"))).
					FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextSecondary).SingleLine()
			})
		})

		// Symmetric Dual-Wing Grid
		ui.Row(c).WidthPercent(100).MaxWidth(1160).Grow(1).MinHeight(0).Gap(18).Children(func() {
			ui.Scroll(c).Grow(1).MinWidth(0).HeightPercent(100).Children(func() {
				renderShareLeftWing(c, tok, st, act, reduceMotion)
			})
			ui.Scroll(c).Grow(1).MinWidth(0).HeightPercent(100).Children(func() {
				renderDialRightWing(c, tok, st, act, reduceMotion)
			})
		})
	})
}

func renderShareLeftWing(c *ui.Context, tok styles.Tokens, st uibridge.AppState, act uibridge.Actions, reduceMotion bool) {
	sh := st.LocalShare
	kit.Card(c, tok, 20, 22, 14, func() {
		waitTone := styles.ToneNeutral
		waitLbl := act.Translate("Not ready")
		if sh.TempCodeActive {
			waitTone = styles.ToneSuccess
			waitLbl = act.Translate("Ready to accept")
		}
		kit.SectionHeader(c, tok, act.Translate("Share this PC"), fmt.Sprintf("%s · %s", act.Translate("This PC"), nonEmpty(sh.HostName, "Local Host")), func() {
			kit.StatusPill(c, tok, waitLbl, waitTone, true)
		})

		// Permanent 9-digit device code well
		kit.Groove(c, tok, 12, 14, 10, styles.RadiusMD, func() {
			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, act.Translate("Permanent device code")).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextSecondary)
				ui.Box(c).Grow(1)
				pinTone := styles.ToneNeutral
				pinLbl := act.Translate("PIN off")
				if sh.UnattendedEnabled {
					pinTone = styles.ToneSuccess
					if sh.AllowExternal {
						pinLbl = act.Translate("PIN · Anyone")
					} else {
						pinLbl = act.Translate("PIN · Same account")
					}
				}
				kit.StatusPill(c, tok, pinLbl, pinTone, sh.UnattendedEnabled)
			})

			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(10).Children(func() {
				codeText := nonEmpty(sh.FixedDeviceCode, "--- --- ---")
				ui.Text(c, codeText).FontSize(styles.TextCode).FontWeight(700).LetterSpacing(2).TextColor(tok.ColorTextPrimary).Grow(1).SingleLine()
				copyLbl := act.Translate("Copy")
				if sh.FixedCopied {
					copyLbl = act.Translate("Copied")
				}
				kit.KeycapButton(c, tok, copyLbl, kit.ButtonOpts{
					Icon:         icons.Copy,
					Height:       32,
					Disabled:     sh.FixedDeviceCode == "",
					ReduceMotion: reduceMotion,
				}, act.CopyFixedCode)
			})

			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, act.Translate("Never changes. Pair with your 6-digit PIN in Security for unattended access.")).
					FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).Grow(1).LineHeight(1.35)
				kit.KeycapButton(c, tok, act.Translate("Security"), kit.ButtonOpts{
					Icon:         icons.Shield,
					Height:       26,
					ReduceMotion: reduceMotion,
				}, act.OpenSecuritySettings)
			})
		})

		// Temporary Rotating Guest Code well
		kit.Groove(c, tok, 12, 14, 10, styles.RadiusMD, func() {
			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, act.Translate("Temporary share code")).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextSecondary)
				ui.Box(c).Grow(1)
				if sh.TempCodeActive && sh.TempRemainingStr != "" {
					kit.StatusPill(c, tok, fmt.Sprintf("%s %s", act.Translate("Expires in"), sh.TempRemainingStr), styles.ToneWarning, true)
				} else {
					kit.StatusPill(c, tok, act.Translate("Rotating…"), styles.ToneNeutral, false)
				}
			})

			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
				tempText := "--- --- ---"
				if sh.TempCodeActive && sh.TempGuestCode != "" {
					tempText = sh.TempGuestCode
				}
				ui.Text(c, tempText).FontSize(styles.TextCode).FontWeight(700).LetterSpacing(2).TextColor(tok.ColorTextPrimary).Grow(1).SingleLine()
				kit.IconKeycap(c, tok, icons.Refresh, act.Translate("Rotate code"), 32, false, false, reduceMotion, act.RotateTempCode)
				copyLbl := act.Translate("Copy")
				if sh.TempCopied {
					copyLbl = act.Translate("Copied")
				}
				kit.KeycapButton(c, tok, copyLbl, kit.ButtonOpts{
					Icon:         icons.Copy,
					Height:       32,
					Disabled:     !sh.TempCodeActive,
					ReduceMotion: reduceMotion,
				}, act.CopyTempCode)
			})

			if sh.TempCodeActive {
				kit.ProgressBar(c, tok, sh.TempProgress, styles.ToneSuccess)
			}
			ui.Text(c, act.Translate("Rotates automatically. Every guest request requires manual approval on this PC.")).
				FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).LineHeight(1.35)
		})

		// Pre-connection Permission Toggles (2x2 clean grid)
		ui.Column(c).WidthPercent(100).Gap(8).Children(func() {
			ui.Text(c, act.Translate("Default guest permissions")).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextSecondary)
			ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
				ui.Box(c).Grow(1).Children(func() {
					kit.ToggleRow(c, tok, act.Translate("Mouse & keyboard"), "", sh.AllowInput, false, reduceMotion, func(v bool) {
						act.SetSharePermission("input", v)
					})
				})
				ui.Box(c).Grow(1).Children(func() {
					kit.ToggleRow(c, tok, act.Translate("Clipboard sync"), "", sh.AllowClipboard, false, reduceMotion, func(v bool) {
						act.SetSharePermission("clipboard", v)
					})
				})
			})
			ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
				ui.Box(c).Grow(1).Children(func() {
					kit.ToggleRow(c, tok, act.Translate("System audio"), "", sh.AllowAudio, false, reduceMotion, func(v bool) {
						act.SetSharePermission("audio", v)
					})
				})
				ui.Box(c).Grow(1).Children(func() {
					kit.ToggleRow(c, tok, act.Translate("File transfer"), "", sh.AllowFiles, false, reduceMotion, func(v bool) {
						act.SetSharePermission("files", v)
					})
				})
			})
		})
	})
}

func renderDialRightWing(c *ui.Context, tok styles.Tokens, st uibridge.AppState, act uibridge.Actions, reduceMotion bool) {
	dial := st.RemoteDial
	kit.HeroCard(c, tok, 20, 22, 14, func() {
		ui.Row(c).WidthPercent(100).Gap(10).AlignItems(ui.Center).Children(func() {
			mark := ui.Column(c).Width(36).Height(36).Radius(styles.RadiusSM).Center().Shrink(0)
			styles.ApplySurface(mark, tok, styles.SurfacePrimary, false, false).Children(func() {
				ui.Icon(c, icons.SVG(icons.Link)).Size(float32(icons.SizeMD), float32(icons.SizeMD)).TextColor(tok.ColorTextOnPrimary)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, act.Translate("Connect to another computer")).FontSize(styles.TextMD).FontWeight(600).TextColor(tok.ColorTextPrimary).SingleLine()
				ui.Text(c, act.Translate("Enter a 9-digit temporary share code or permanent device code.")).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).SingleLine()
			})
		})

		// Mode Groove: Manual Approval vs Unattended PIN
		kit.SegmentedGroove(c, tok, []kit.SegmentItem{
			{Label: act.Translate("Manual approval"), Icon: icons.Shield},
			{Label: act.Translate("Unattended PIN"), Icon: icons.Key},
		}, dial.Mode, true, false, reduceMotion, act.SetDialMode)

		// 3-Block Visual Code Readout matching D03
		blocks := splitCodeBlocks(dial.CodeInput)
		ui.Row(c).WidthPercent(100).Gap(10).Children(func() {
			for _, blk := range blocks {
				ui.Box(c).Grow(1).Children(func() {
					kit.Groove(c, tok, 12, 10, 0, styles.RadiusMD, func() {
						ui.Column(c).WidthPercent(100).Center().Children(func() {
							ui.Text(c, blk).FontSize(styles.TextCode).FontWeight(700).LetterSpacing(3).TextColor(tok.ColorTextPrimary).SingleLine()
						})
					})
				})
			}
		})

		// Interactive Code Input Field
		ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
			ui.Text(c, act.Translate("9-digit remote code")).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextSecondary)
			kit.TextField(c, tok, dial.CodeInput, kit.TextFieldOpts{
				Label:       act.Translate("Remote code"),
				Placeholder: "309 418 220",
				Icon:        icons.Link,
				Height:      42,
				HasError:    dial.ErrorText != "",
				OnChange:    act.SetDialCode,
				OnSubmit:    act.ConnectRemoteCode,
			})
		})

		// Optional 6-digit PIN field when Unattended mode is selected
		if dial.Mode == 1 {
			showPIN := dial.ShowPIN
			ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
				ui.Text(c, act.Translate("6-digit unattended PIN")).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextSecondary)
				kit.TextField(c, tok, dial.PINInput, kit.TextFieldOpts{
					Label:       act.Translate("6-digit PIN"),
					Placeholder: act.Translate("Enter target device 6-digit PIN"),
					Icon:        icons.Key,
					Height:      40,
					Password:    true,
					ShowSecret:  &showPIN,
					MaxLength:   6,
					OnChange:    act.SetDialPIN,
					OnSubmit:    act.ConnectRemoteCode,
				})
				if showPIN != dial.ShowPIN {
					act.SetShowDialPIN(showPIN)
				}
			})
		}

		if dial.ErrorText != "" {
			kit.Banner(c, tok, icons.Alert, act.Translate("Connection failed"), dial.ErrorText, styles.ToneDanger, nil)
		}

		// Session Kind Groove: Remote Desktop vs AI Agent vs Remote Shell vs File Transfer
		kit.SegmentedGroove(c, tok, []kit.SegmentItem{
			{Label: act.Translate("Remote Desktop"), Icon: icons.Monitor},
			{Label: act.Translate("AI Agent"), Icon: icons.Cpu},
			{Label: act.Translate("Remote Shell"), Icon: icons.Terminal},
			{Label: act.Translate("File Transfer"), Icon: icons.Folder},
		}, dial.SessionKind, true, false, reduceMotion, act.SetDialSessionKind)

		renderDialAccessHint(c, tok, dial, act, reduceMotion)

		cta := dialCTALabel(dial, act)
		kit.PrimaryButton(c, tok, cta, kit.ButtonOpts{
			Icon:         icons.Play,
			TrailingIcon: icons.ArrowRight,
			Height:       44,
			Radius:       styles.RadiusMD,
			Disabled:     dial.Busy || countDigits(dial.CodeInput) < 9,
			FullWidth:    true,
			ReduceMotion: reduceMotion,
		}, act.ConnectRemoteCode)

		kit.GrooveRow(c, tok, 8, 12, 8, styles.RadiusSM, func() {
			ui.Icon(c, icons.SVG(icons.Lock)).Size(float32(icons.SizeXS), float32(icons.SizeXS)).TextColor(tok.ColorSuccess)
			ui.Text(c, act.Translate("End-to-end encrypted via DTLS + X25519 ephemeral session keys.")).
				FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).SingleLine().TruncateMiddle()
		})
	})
}

func renderDialAccessHint(c *ui.Context, tok styles.Tokens, dial uibridge.RemoteDialState, act uibridge.Actions, reduceMotion bool) {
	switch dial.SessionKind {
	case 1:
		kit.GrooveRow(c, tok, 8, 12, 8, styles.RadiusMD, func() {
			ui.Icon(c, icons.SVG(icons.Cpu)).Size(float32(icons.SizeXS), float32(icons.SizeXS)).TextColor(tok.ColorFocusRingSolid)
			ui.Text(c, act.Translate("AI Agent only — no screen sharing or free shell.")).
				FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).SingleLine().TruncateMiddle()
		})
	case 2:
		kit.GrooveRow(c, tok, 8, 12, 8, styles.RadiusMD, func() {
			ui.Icon(c, icons.SVG(icons.Terminal)).Size(float32(icons.SizeXS), float32(icons.SizeXS)).TextColor(tok.ColorFocusRingSolid)
			ui.Text(c, act.Translate("Remote Shell only — interactive command-line terminal, no screen video.")).
				FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).SingleLine().TruncateMiddle()
		})
	case 3:
		kit.GrooveRow(c, tok, 8, 12, 8, styles.RadiusMD, func() {
			ui.Icon(c, icons.SVG(icons.Folder)).Size(float32(icons.SizeXS), float32(icons.SizeXS)).TextColor(tok.ColorFocusRingSolid)
			ui.Text(c, act.Translate("File Transfer only — dual-pane remote file browser, no screen video or input.")).
				FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).SingleLine().TruncateMiddle()
		})
	default:
		kit.GrooveRow(c, tok, 8, 12, 10, styles.RadiusMD, func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				ui.Text(c, act.Translate("Requested access")).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextPrimary)
				ui.Text(c, act.Translate("Host can adjust permissions before accepting.")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine()
			})
			kit.SegmentedGroove(c, tok, []kit.SegmentItem{
				{Label: act.Translate("Full")},
				{Label: act.Translate("View")},
				{Label: act.Translate("Files")},
			}, dial.PermissionPreset, false, false, reduceMotion, act.SetDialPermission)
		})
	}
}

func dialCTALabel(dial uibridge.RemoteDialState, act uibridge.Actions) string {
	if dial.Busy {
		return act.Translate("Connecting…")
	}
	switch dial.SessionKind {
	case 1:
		return act.Translate("Connect AI Agent")
	case 2:
		return act.Translate("Connect Remote Shell")
	case 3:
		return act.Translate("Connect File Transfer")
	default:
		return act.Translate("Connect remote desktop")
	}
}

func splitCodeBlocks(raw string) [3]string {
	var digits []rune
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			digits = append(digits, r)
			if len(digits) == 9 {
				break
			}
		}
	}
	var out [3]string
	for b := 0; b < 3; b++ {
		var sb strings.Builder
		for i := 0; i < 3; i++ {
			idx := b*3 + i
			if idx < len(digits) {
				sb.WriteRune(digits[idx])
			} else {
				sb.WriteRune('·')
			}
		}
		out[b] = sb.String()
	}
	return out
}

func countDigits(raw string) int {
	n := 0
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			n++
		}
	}
	return n
}

func nonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) != "" {
		return v
	}
	return fallback
}
