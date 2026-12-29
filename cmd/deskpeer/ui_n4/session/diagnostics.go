package session

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderDiagnosticsDrawer(c *ui.Context, tok styles.Tokens, d uibridge.SessionDiagnosticsState, act uibridge.SessionActions, reduceMotion bool) {
	drawer := ui.Column(c).Width(368).HeightPercent(100).Shrink(0)
	motion.ApplyDrawerTransition(drawer, "session-diag-drawer", reduceMotion).Children(func() {
		kit.HeroCard(c, tok, 18, 18, 12, func() {
			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
				ui.Text(c, act.Translate("Live diagnostics")).FontSize(styles.TextMD).FontWeight(700).TextColor(tok.ColorTextPrimary).Grow(1)
				kit.StatusPill(c, tok, d.PathLabel, styles.ToneSuccess, true)
				kit.IconKeycap(c, tok, icons.Close, act.Translate("Close"), 26, true, false, reduceMotion, act.ToggleDiagnostics)
			})
			ui.Scroll(c).Grow(1).WidthPercent(100).MinHeight(0).Children(func() {
				ui.Column(c).WidthPercent(100).Gap(12).Children(func() {
					ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
						metricWell(c, tok, act.Translate("RTT"), fmt.Sprintf("%.1f ms", d.RTTMs), styles.ToneSuccess, reduceMotion)
						metricWell(c, tok, act.Translate("FPS"), fmt.Sprintf("%.0f fps", d.FPS), styles.ToneNeutral, reduceMotion)
					})
					ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
						metricWell(c, tok, act.Translate("Loss"), fmt.Sprintf("%.2f%%", d.PacketLoss), styles.ToneNeutral, reduceMotion)
						metricWell(c, tok, act.Translate("Bitrate"), fmt.Sprintf("%.1f Mbps", d.BitrateMbps), styles.ToneAccent, reduceMotion)
					})
					if d.CursorHint != "" {
						cursorWrap := ui.Column(c).WidthPercent(100)
						motion.ApplyCollapseTransition(cursorWrap, "n4-diag-cursor-hint", reduceMotion).Children(func() {
							kit.Groove(c, tok, 10, 12, 8, styles.RadiusMD, func() {
								ui.Text(c, act.Translate("Local cursor is off")).FontSize(styles.TextXS).FontWeight(700).TextColor(styles.ResolveTone(tok, styles.ToneWarning).FG)
								ui.Text(c, d.CursorHint).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).LineHeight(1.4)
								kit.PrimaryButton(c, tok, act.Translate("Enable local cursor"), kit.ButtonOpts{
									Key:          "n4-diag-enable-local-cursor-btn",
									Height:       30,
									FullWidth:    true,
									ReduceMotion: reduceMotion,
								}, act.EnableLocalCursor)
							})
						})
					}
					kit.Groove(c, tok, 12, 12, 8, styles.RadiusMD, func() {
						ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
							ui.Text(c, act.Translate("RTT jitter trend")).FontSize(styles.TextXS).FontWeight(700).TextColor(tok.ColorTextSecondary).Grow(1)
							ui.Text(c, "60s").FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
						})
						kit.SparklineBars(c, tok, d.RTTHistory, 56)
					})
					kit.Groove(c, tok, 10, 12, 6, styles.RadiusMD, func() {
						diagLine(c, tok, act.Translate("Codec"), d.CodecLabel)
						diagLine(c, tok, act.Translate("Resolution"), d.Resolution)
						if d.RefreshLabel != "" {
							diagLine(c, tok, act.Translate("Refresh rate"), d.RefreshLabel)
						}
						if d.ScaleLabel != "" {
							diagLine(c, tok, act.Translate("Display scale"), d.ScaleLabel)
						}
						diagLine(c, tok, act.Translate("Decoder"), d.DecodeMode)
					})
					if d.ClarityHint != "" {
						hintWrap := ui.Column(c).WidthPercent(100)
						motion.ApplyCollapseTransition(hintWrap, "n4-diag-clarity-hint", reduceMotion).Children(func() {
							kit.Groove(c, tok, 10, 12, 4, styles.RadiusMD, func() {
								ui.Text(c, act.Translate("Clarity hint")).FontSize(styles.TextXS).FontWeight(700).TextColor(styles.ResolveTone(tok, styles.ToneWarning).FG)
								ui.Text(c, d.ClarityHint).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).LineHeight(1.4)
							})
						})
					}
				})
			})
			kit.PrimaryButton(c, tok, act.Translate("Copy diagnostics"), kit.ButtonOpts{
				Key:          "n4-diag-copy-btn",
				Icon:         icons.Copy,
				Height:       36,
				FullWidth:    true,
				ReduceMotion: reduceMotion,
			}, act.CopyDiagnostics)
		}).Fill()
	})
}

func metricWell(c *ui.Context, tok styles.Tokens, label, val string, tone styles.Tone, reduceMotion bool) {
	ui.Box(c).Grow(1).Children(func() {
		kit.Groove(c, tok, 10, 12, 3, styles.RadiusMD, func() {
			ui.Text(c, label).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextMuted)
			fg := tok.ColorTextPrimary
			if tone != styles.ToneNeutral {
				fg = styles.ResolveTone(tok, tone).FG
			}
			txt := ui.Text(c, val).FontSize(styles.TextMD).FontWeight(700).TextColor(fg)
			motion.ApplyNumericTransition(txt, reduceMotion)
		})
	})
}

func diagLine(c *ui.Context, tok styles.Tokens, k, v string) {
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
		ui.Text(c, k).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).Grow(1)
		ui.Text(c, v).FontSize(styles.TextXS).FontWeight(700).TextColor(tok.ColorTextPrimary)
	})
}
