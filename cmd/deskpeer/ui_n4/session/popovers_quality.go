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

func renderSessionCodecSection(c *ui.Context, tok styles.Tokens, st uibridge.SessionState, act uibridge.SessionActions, reduceMotion bool) {
	ui.Column(c).WidthPercent(100).Gap(4).Children(func() {
		ui.Text(c, act.Translate("Codec")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextSecondary)
		items := make([]kit.SegmentItem, len(st.CodecOptions))
		for i, name := range st.CodecOptions {
			disabled := i < len(st.CodecDisabled) && st.CodecDisabled[i]
			tip := ""
			if i < len(st.CodecTooltips) {
				tip = st.CodecTooltips[i]
			}
			items[i] = kit.SegmentItem{Label: name, Disabled: disabled, Tooltip: tip}
		}
		kit.SegmentedGroove(c, tok, items, st.SelectedCodecIdx, true, false, reduceMotion, act.SetCodecIdx)
		// A single muted line only when the running codec differs from the saved
		// preference or an option is unavailable; per-option reasons live in tooltips.
		if st.CodecHint != "" {
			ui.Text(c, st.CodecHint).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).LineHeight(1.35)
		}
		if st.CodecRecommendHEVC && st.CodecRecommendText != "" {
			recWrap := ui.Column(c).WidthPercent(100)
			motion.ApplyCollapseTransition(recWrap, "n4-codec-sw-recommend", reduceMotion).Children(func() {
				kit.Groove(c, tok, 8, 10, 8, styles.RadiusMD, func() {
					ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Start).Children(func() {
						ui.Icon(c, icons.SVG(icons.Alert)).Size(14, 14).TextColor(styles.ResolveTone(tok, styles.ToneWarning).FG).Shrink(0)
						ui.Text(c, st.CodecRecommendText).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).LineHeight(1.35).Grow(1).Shrink(1)
					})
					kit.PrimaryButton(c, tok, act.Translate("Switch to hardware HEVC"), kit.ButtonOpts{
						Key:          "n4-codec-switch-hevc",
						Height:       28,
						FullWidth:    true,
						ReduceMotion: reduceMotion,
					}, act.SwitchToHardwareHEVC)
				})
			})
		}
	})
}

func renderSessionDecoderSection(c *ui.Context, tok styles.Tokens, st uibridge.SessionState, act uibridge.SessionActions, reduceMotion bool) {
	ui.Column(c).WidthPercent(100).Gap(4).Children(func() {
		ui.Text(c, act.Translate("Decoder")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextSecondary)
		items := make([]kit.SegmentItem, len(st.DecoderOptions))
		for i, name := range st.DecoderOptions {
			disabled := i < len(st.DecoderDisabled) && st.DecoderDisabled[i]
			tip := ""
			if i < len(st.DecoderTooltips) {
				tip = st.DecoderTooltips[i]
			}
			items[i] = kit.SegmentItem{Label: name, Disabled: disabled, Tooltip: tip}
		}
		kit.SegmentedGroove(c, tok, items, st.SelectedDecoderIdx, true, false, reduceMotion, act.SetDecoderIdx)
		if st.DecoderHint != "" {
			ui.Text(c, st.DecoderHint).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).LineHeight(1.35)
		}
	})
}

func renderSessionTURNNodeSection(c *ui.Context, tok styles.Tokens, st uibridge.SessionState, act uibridge.SessionActions, reduceMotion bool) {
	if len(st.TURNNodes) == 0 && !st.ForceRelay {
		return
	}
	kit.Groove(c, tok, 10, 12, 6, styles.RadiusMD, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, act.Translate("TURN relay node")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary)
			ui.Box(c).Grow(1)
			if st.TURNProbeBusy {
				kit.StatusPill(c, tok, act.Translate("Probing…"), styles.ToneNeutral, false)
			} else if st.ActiveTURNLabel != "" && st.ForceRelay {
				kit.StatusPill(c, tok, st.ActiveTURNLabel, styles.ToneNeutral, false)
			}
			kit.IconKeycap(c, tok, icons.Refresh, act.Translate("Probe TURN nodes"), 24, true, false, reduceMotion, act.RefreshTURNNodes)
		})

		autoSelected := st.PreferredTURNNode == ""
		kit.ListRow(c, tok, act.Translate("Auto (lowest latency)"), autoSelected, func() {
			act.SelectTURNNode("")
		}, func() {
			ui.Text(c, act.Translate("Auto (lowest latency)")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1)
			if autoSelected {
				ui.Icon(c, icons.SVG(icons.Check)).Size(13, 13).TextColor(tok.ColorSuccess)
			}
		})

		for _, item := range st.TURNNodes {
			node := item
			kit.ListRow(c, tok, node.Label, node.Selected, func() {
				act.SelectTURNNode(node.Host)
			}, func() {
				ui.Text(c, node.Label).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1).SingleLine()
				if node.Probed {
					if node.Reachable {
						kit.StatusPill(c, tok, fmt.Sprintf("%d ms", node.RTTMs), styles.ToneSuccess, false)
					} else {
						kit.StatusPill(c, tok, act.Translate("Unavailable"), styles.ToneDanger, false)
					}
				}
				if node.Selected {
					ui.Icon(c, icons.SVG(icons.Check)).Size(13, 13).TextColor(tok.ColorSuccess)
				}
			})
		}

		ui.Text(c, act.Translate("Selecting a node reconnects this session via TURN.")).
			FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary)
	})
}

func renderSessionBitrateGroove(c *ui.Context, tok styles.Tokens, st uibridge.SessionState, act uibridge.SessionActions, reduceMotion bool) {
	minVal := st.MinBitrateMbps
	maxVal := st.MaxBitrateMbps
	midVal := st.MidBitrateMbps
	curVal := st.BitrateMbps
	if minVal <= 0 {
		minVal = 1
	}
	if maxVal < minVal {
		maxVal = max(minVal, 100)
	}
	if midVal < minVal || midVal > maxVal {
		midVal = min(16, maxVal)
	}
	if curVal < minVal {
		curVal = midVal
	}

	kit.Groove(c, tok, 10, 12, 8, styles.RadiusMD, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, act.Translate("Bitrate cap")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary)
			if st.LinkSpeedLabel != "" {
				kit.StatusPill(c, tok, st.LinkSpeedLabel, styles.ToneNeutral, false)
			}
			kit.IconKeycap(c, tok, icons.Refresh, act.Translate("Re-detect link bandwidth"), 24, true, false, reduceMotion, act.RefreshLinkSpeed)
			ui.Box(c).Grow(1)
			valText := fmt.Sprintf("%d Mbps", curVal)
			if st.BitrateAuto {
				valText = fmt.Sprintf("%s · %dM", act.Translate("Auto"), curVal)
			}
			ui.Text(c, valText).FontSize(styles.TextSM).FontWeight(700).TextColor(tok.ColorTextPrimary)
		})

		kit.BitrateSlider(c, tok, act.Translate("Bitrate cap"), curVal, minVal, maxVal, midVal, act.ChangeBitrate, act.CommitBitrate)

		type preset struct {
			mbps  int
			label string
			auto  bool
		}
		candidates := []preset{{mbps: 0, label: act.Translate("Auto"), auto: true}}
		var steps []int
		switch {
		case maxVal <= 4:
			for m := minVal; m <= maxVal; m++ {
				steps = append(steps, m)
			}
		case maxVal <= 16:
			steps = []int{4, 8, maxVal}
		default:
			steps = []int{8, 24, 50, maxVal}
		}
		for _, m := range steps {
			if m < minVal || m > maxVal {
				continue
			}
			candidates = append(candidates, preset{mbps: m, label: fmt.Sprintf("%dM", m)})
		}
		ui.Row(c).WidthPercent(100).Gap(6).Children(func() {
			seen := map[int]bool{}
			for _, item := range candidates {
				if !item.auto && seen[item.mbps] {
					continue
				}
				if !item.auto {
					seen[item.mbps] = true
				}
				p := item
				selected := (p.auto && st.BitrateAuto) || (!p.auto && !st.BitrateAuto && curVal == p.mbps)
				if selected {
					kit.PrimaryButton(c, tok, p.label, kit.ButtonOpts{Height: 26, ReduceMotion: reduceMotion}, func() {
						if p.auto {
							act.ResetBitrateAuto()
						} else {
							act.CommitBitrate(p.mbps)
						}
					}).Grow(1)
				} else {
					kit.KeycapButton(c, tok, p.label, kit.ButtonOpts{Height: 26, ReduceMotion: reduceMotion}, func() {
						if p.auto {
							act.ResetBitrateAuto()
						} else {
							act.CommitBitrate(p.mbps)
						}
					}).Grow(1)
				}
			}
		})
	})
}
