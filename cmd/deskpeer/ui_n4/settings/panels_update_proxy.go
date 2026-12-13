package settings

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func n4UpdateSourceRTTTone(ms int) styles.Tone {
	switch {
	case ms <= 0:
		return styles.ToneDanger
	case ms < 120:
		return styles.ToneSuccess
	case ms < 300:
		return styles.ToneWarning
	default:
		return styles.ToneDanger
	}
}

func renderN4UpdateSourceSelector(c *ui.Context, tok styles.Tokens, up uibridge.UpdateProxyState, uAct uibridge.UpdateProxyActions, act uibridge.Actions, reduceMotion bool) {
	autoPill, autoTone, autoDot := act.Translate("Shenzhen first"), styles.ToneNeutral, false
	mirrorPill, mirrorTone, mirrorDot := "", styles.ToneNeutral, false
	ghPill, ghTone, ghDot := "", styles.ToneNeutral, false

	switch {
	case up.SourceProbing:
		testing := act.Translate("Testing…")
		autoPill, mirrorPill, ghPill = testing, testing, testing
	case up.SourceProbed:
		if !up.MirrorConfigured {
			mirrorPill = act.Translate("Not configured")
		} else if up.MirrorReachable {
			mirrorPill = fmt.Sprintf("%d ms", up.MirrorRTTMs)
			mirrorTone, mirrorDot = n4UpdateSourceRTTTone(up.MirrorRTTMs), true
		} else {
			mirrorPill, mirrorTone, mirrorDot = act.Translate("Unreachable"), styles.ToneDanger, true
		}
		if up.GitHubReachable {
			ghPill = fmt.Sprintf("%d ms", up.GitHubRTTMs)
			ghTone, ghDot = n4UpdateSourceRTTTone(up.GitHubRTTMs), true
		} else {
			ghPill, ghTone, ghDot = act.Translate("Unreachable"), styles.ToneDanger, true
		}
		switch {
		case up.MirrorConfigured && up.MirrorReachable:
			autoPill = fmt.Sprintf(act.Translate("Preferred · %d ms"), up.MirrorRTTMs)
			autoTone, autoDot = n4UpdateSourceRTTTone(up.MirrorRTTMs), true
		case up.GitHubReachable:
			autoPill = fmt.Sprintf(act.Translate("Fallback · %d ms"), up.GitHubRTTMs)
			autoTone, autoDot = styles.ToneWarning, true
		default:
			autoPill, autoTone, autoDot = act.Translate("Unreachable"), styles.ToneDanger, true
		}
	}

	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, act.Translate("Download source")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextSecondary)
		ui.Box(c).Grow(1)
		retestLbl := act.Translate("Re-test")
		if up.SourceProbing {
			retestLbl = act.Translate("Testing…")
		}
		kit.KeycapButton(c, tok, retestLbl, kit.ButtonOpts{
			Icon:         icons.Refresh,
			Height:       26,
			Disabled:     up.SourceProbing,
			ReduceMotion: reduceMotion,
		}, uAct.ProbeSources)
	})

	renderRow := func(idx int, title, subtitle, pill string, tone styles.Tone, withDot bool) {
		selected := up.SourceMode == idx
		kit.ListRow(c, tok, title, selected, func() { uAct.SetSourceMode(idx) }, func() {
			radio := ui.Box(c).Width(16).Height(16).Radius(styles.RadiusPill).Center().Shrink(0)
			if selected {
				radio.Background(tok.ColorFocusRingSolid).Children(func() {
					ui.Icon(c, icons.SVG(icons.Check)).Size(10, 10).TextColor(tok.ColorTextOnPrimary)
				})
			} else {
				radio.Border(1.5, tok.ColorDivider)
			}
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, title).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary).SingleLine()
				ui.Text(c, subtitle).FontSize(styles.TextXS).LineHeight(1.35).TextColor(tok.ColorTextMuted)
			})
			if pill != "" {
				kit.StatusPill(c, tok, pill, tone, withDot)
			}
		})
	}

	kit.Groove(c, tok, 8, 8, 6, styles.RadiusMD, func() {
		renderRow(
			0,
			act.Translate("Auto (Recommended)"),
			act.Translate("Prefer AliCloud Shenzhen mirror; automatically fall back to GitHub when unreachable."),
			autoPill, autoTone, autoDot,
		)
		renderRow(
			1,
			act.Translate("AliCloud Shenzhen Mirror"),
			act.Translate("Direct acceleration in mainland China for installers and manifests."),
			mirrorPill, mirrorTone, mirrorDot,
		)
		renderRow(
			2,
			act.Translate("GitHub Official"),
			act.Translate("github.com · Global origin, works with the proxy below."),
			ghPill, ghTone, ghDot,
		)
	})
}

func renderUpdateProxyCard(c *ui.Context, tok styles.Tokens, s uibridge.SettingsState, act uibridge.Actions, reduceMotion bool) {
	up := s.UpdateProxy
	uAct := act.Settings.UpdateProxy

	kit.Card(c, tok, 20, 22, 12, func() {
		activeSrc := act.Translate("Active: Shenzhen Mirror")
		activeSrcTone := styles.ToneSuccess
		activeSrcDot := true
		if up.SourceMode == 2 || (up.SourceMode == 0 && up.SourceProbed && (!up.MirrorConfigured || !up.MirrorReachable)) {
			activeSrc = act.Translate("Active: GitHub")
			activeSrcTone = styles.ToneNeutral
			activeSrcDot = up.SourceProbed && up.GitHubReachable
			if activeSrcDot {
				activeSrcTone = n4UpdateSourceRTTTone(up.GitHubRTTMs)
			}
		}

		badge := act.Translate("Follow system")
		badgeTone := styles.ToneNeutral
		if up.SavedMode == 1 {
			badge = act.Translate("Direct (no proxy)")
		} else if up.SavedMode == 2 && up.Summary != "" {
			badge = up.Summary
			badgeTone = styles.ToneAccent
		}

		kit.SectionHeader(c, tok,
			act.Translate("Update Download Proxy"),
			act.Translate("Used only for update checks and installer downloads; signaling and remote sessions stay direct."),
			func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					kit.StatusPill(c, tok, activeSrc, activeSrcTone, activeSrcDot)
					kit.StatusPill(c, tok, badge, badgeTone, up.SavedMode == 2)
				})
			},
		)

		renderN4UpdateSourceSelector(c, tok, up, uAct, act, reduceMotion)
		kit.Divider(c, tok)

		kit.SegmentedGroove(c, tok, []kit.SegmentItem{
			{Label: act.Translate("Follow system")},
			{Label: act.Translate("Direct (no proxy)")},
			{Label: act.Translate("Manual proxy")},
		}, up.Mode, true, true, reduceMotion, uAct.SetMode)

		renderUpdateProxyModeHint(c, tok, up.Mode, act)

		if up.Mode == 2 {
			manualWrap := ui.Column(c).WidthPercent(100).Gap(10)
			motion.ApplyCollapseTransition(manualWrap, "update-proxy-manual", reduceMotion).Children(func() {
				ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
					kit.SegmentedGroove(c, tok, []kit.SegmentItem{
						{Label: "HTTP"},
						{Label: "HTTPS"},
						{Label: "SOCKS5"},
					}, up.Scheme, false, false, reduceMotion, uAct.SetScheme)
					kit.TextField(c, tok, up.Address, kit.TextFieldOpts{
						Label:       act.Translate("Proxy address"),
						Placeholder: "127.0.0.1:7890",
						Icon:        icons.Server,
						Height:      36,
						HasError:    up.Error != "",
						OnChange:    uAct.SetAddress,
						OnSubmit:    uAct.Save,
					}).Grow(1)
				})
				ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
					kit.TextField(c, tok, up.Username, kit.TextFieldOpts{
						Label:       act.Translate("Username (optional)"),
						Placeholder: act.Translate("Username (optional)"),
						Height:      36,
						OnChange:    uAct.SetUsername,
					}).Grow(1)
					showPw := up.ShowPassword
					kit.TextField(c, tok, up.Password, kit.TextFieldOpts{
						Label:       act.Translate("Password (optional)"),
						Placeholder: act.Translate("Password (optional)"),
						Height:      36,
						Password:    true,
						ShowSecret:  &showPw,
						OnChange:    uAct.SetPassword,
						OnSubmit:    uAct.Save,
					}).Grow(1)
					if showPw != up.ShowPassword {
						uAct.SetShowPassword(showPw)
					}
				})
			})
		}

		if up.Error != "" {
			kit.Banner(c, tok, icons.ShieldAlert, up.Error, "", styles.ToneDanger, nil)
		} else if up.Status != "" {
			kit.Banner(c, tok, icons.Check, up.Status, "", styles.ToneSuccess, nil)
		}

		ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
			testLbl := act.Translate("Test proxy")
			if up.Testing {
				testLbl = act.Translate("Testing…")
			}
			kit.KeycapButton(c, tok, testLbl, kit.ButtonOpts{
				Icon:         icons.Refresh,
				Height:       34,
				Disabled:     up.Testing,
				ReduceMotion: reduceMotion,
			}, uAct.Test)
			if up.Mode == 2 {
				kit.PrimaryButton(c, tok, act.Translate("Save proxy"), kit.ButtonOpts{
					Icon:         icons.Check,
					Height:       34,
					Disabled:     up.Testing,
					ReduceMotion: reduceMotion,
				}, uAct.Save)
			}
			if up.Mode != 0 || up.SavedMode != 0 || strings.TrimSpace(up.Address) != "" {
				kit.KeycapButton(c, tok, act.Translate("Reset"), kit.ButtonOpts{
					Height:       34,
					Disabled:     up.Testing,
					ReduceMotion: reduceMotion,
				}, uAct.Reset)
			}
		})
	})
}

func renderUpdateProxyModeHint(c *ui.Context, tok styles.Tokens, mode int, act uibridge.Actions) {
	desc := act.Translate("Uses your OS or environment proxy automatically for update checks and downloads.")
	dotColor := tok.ColorTextMuted
	if mode == 1 {
		desc = act.Translate("Connects directly to GitHub for updates and ignores system proxy settings.")
		dotColor = tok.ColorSuccessIndicator
	} else if mode == 2 {
		desc = act.Translate("Routes update checks and installer downloads through the proxy below (saved only on this device).")
		dotColor = tok.ColorFocusRingSolid
	}
	kit.GrooveRow(c, tok, 8, 12, 8, styles.RadiusSM, func() {
		ui.Box(c).Width(7).Height(7).Radius(styles.RadiusPill).Background(dotColor).Shrink(0)
		ui.Text(c, desc).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).LineHeight(1.4).Grow(1)
	})
}
