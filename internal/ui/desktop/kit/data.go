package kit

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit/theme"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// StatusPill renders a compact ceramic status badge with smooth numeric odometer transitions.
func StatusPill(c *ui.Context, tok styles.Tokens, text string, tone styles.Tone, withDot bool) ui.Element {
	return theme.StatusPill(c, styles.N4Theme(tok), text, tone, withDot)
}

// DevicePreviewOpts configures the obsidian desktop preview stage inside D01/D02 cards.
type DevicePreviewOpts struct {
	Bitmap      *ui.Bitmap
	Height      float32
	Online      bool
	StatusLabel string
	SpecLabel   string
	Caption     string
	Platform    string
	Compact     bool
}

// DevicePreviewStage renders a live cached desktop preview bitmap or an N4 obsidian workstation silhouette.
func DevicePreviewStage(c *ui.Context, tok styles.Tokens, opts DevicePreviewOpts) ui.Element {
	h := opts.Height
	if h <= 0 {
		h = 200
	}
	return DarkStage(c, tok, styles.RadiusMD, func() {
		ui.Box(c).WidthPercent(100).Height(h).Background(tok.ColorStageBG).Clip().Children(func() {
			if opts.Bitmap != nil {
				ui.Image(c, opts.Bitmap).Fill().Fit(ui.Cover)
			} else {
				renderObsidianWorkspaceMock(c, tok, opts)
			}
			ui.Row(c).Absolute().Left(10).Right(10).Top(10).AlignItems(ui.Center).Children(func() {
				dotCol := tok.ColorStageMuted
				if opts.Online {
					dotCol = tok.ColorStageAccent
				}
				ui.Row(c).Height(22).Padding(0, 9).Gap(5).Radius(styles.RadiusPill).
					Background(tok.ColorStageSurface.Alpha(0.88)).
					Border(1, tok.ColorStageBorder).
					AlignItems(ui.Center).Children(func() {
					ui.Box(c).Width(6).Height(6).Radius(styles.RadiusPill).Background(dotCol)
					txt := ui.Text(c, opts.StatusLabel).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorStageText).SingleLine()
					motion.ApplyNumericTransition(txt, false)
				})
				ui.Box(c).Grow(1)
				if opts.SpecLabel != "" {
					ui.Row(c).Height(22).Padding(0, 9).Radius(styles.RadiusPill).
						Background(tok.ColorStageSurface.Alpha(0.88)).
						Border(1, tok.ColorStageBorder).
						AlignItems(ui.Center).Children(func() {
						ui.Text(c, opts.SpecLabel).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorStageMuted).SingleLine()
					})
				}
			})
		})
	})
}

func renderObsidianWorkspaceMock(c *ui.Context, tok styles.Tokens, opts DevicePreviewOpts) {
	pad := float32(14)
	if opts.Compact {
		pad = 10
	}
	ui.Column(c).Fill().Padding(40, pad, pad, pad).Gap(8).Children(func() {
		ui.Column(c).WidthPercent(100).Grow(1).Padding(10, 12).Gap(6).Radius(styles.RadiusSM).
			Background(tok.ColorStageSurface).Border(1, tok.ColorStageBorder).Children(func() {
			ui.Row(c).WidthPercent(100).Gap(5).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Width(6).Height(6).Radius(styles.RadiusPill).Background(tok.ColorStageBorder)
				ui.Box(c).Width(6).Height(6).Radius(styles.RadiusPill).Background(tok.ColorStageBorder)
				ui.Box(c).Width(6).Height(6).Radius(styles.RadiusPill).Background(tok.ColorStageBorder)
				ui.Box(c).Grow(1)
				if opts.Platform != "" {
					ui.Text(c, opts.Platform).FontSize(styles.TextXS).FontWeight(650).TextColor(tok.ColorStageMuted)
				}
			})
			ui.Box(c).WidthPercent(72).Height(6).Radius(3).Background(tok.ColorStageRaised)
			ui.Box(c).WidthPercent(54).Height(6).Radius(3).Background(tok.ColorStageRaised)
			if !opts.Compact {
				ui.Box(c).WidthPercent(84).Height(6).Radius(3).Background(tok.ColorStageRaised)
				ui.Box(c).Grow(1)
				ui.Row(c).WidthPercent(100).Gap(4).AlignItems(ui.End).Children(func() {
					heights := []float32{10, 14, 18, 12, 22, 16, 14, 20, 12, 10}
					for i, bh := range heights {
						col := tok.ColorStageRaised
						if opts.Online && (i == 4 || i == 7) {
							col = tok.ColorStageAccent
						}
						ui.Box(c).Grow(1).Height(bh).Radius(2).Background(col)
					}
				})
			}
		})
		if opts.Caption != "" && !opts.Compact {
			ui.Text(c, opts.Caption).FontSize(styles.TextXS).TextColor(tok.ColorStageMuted).SingleLine()
		}
	})
}

// CarouselCardRenderer draws one card inside the D01 5-card Click-to-Center carousel.
type CarouselCardRenderer func(index int, pose motion.CarouselSlotPose)

// DeviceCarousel renders the D01 5-slot Click-to-Center spring carousel stage with GPU-composited
// spring horizontal glide, depth scale, magnetic wing hover lift, and elastic pagination pills.
func DeviceCarousel(
	c *ui.Context,
	tok styles.Tokens,
	count int,
	activeIndex int,
	reduceMotion bool,
	onSelect func(int),
	renderCard CarouselCardRenderer,
) {
	if count <= 0 {
		return
	}
	active := ((activeIndex % count) + count) % count
	stageH := float32(476)

	ui.Column(c).WidthPercent(100).Grow(1).MinHeight(stageH).AlignItems(ui.Center).Justify(ui.Center).Gap(12).Children(func() {
		stage := ui.Box(c).WidthPercent(100).MaxWidth(1240).Height(stageH).Clip()
		stage.Children(func() {
			for idx := 0; idx < count; idx++ {
				pose := motion.ComputeCarouselSlot(idx, active, count)
				if !pose.Visible {
					continue
				}
				cardIdx := idx
				cardW := pose.WidthPX
				cardH := float32(436)
				poseY := float32(0)
				poseScale := float32(1.0)
				poseFade := float32(0)
				switch pose.Role {
				case motion.SlotWingLeft, motion.SlotWingRight:
					cardH = 368
					poseY = 8
					poseScale = 0.96
					poseFade = 0.06
				case motion.SlotRearLeft, motion.SlotRearRight:
					cardH = 312
					poseY = 18
					poseScale = 0.88
					poseFade = 0.34
				}

				slot := ui.Box(c).
					Key(fmt.Sprintf("n4-carousel-slot-%d", cardIdx)).
					Absolute().
					LeftPercent(50).
					TopPercent(50).
					Width(cardW).
					Height(cardH).
					ZIndex(pose.ZOrder)

				if pose.Role != motion.SlotCenterHero && slot.Hovered() {
					poseFade = 0
				}

				if reduceMotion {
					slot.Translate(pose.OffsetX-cardW*0.5, -cardH*0.5+poseY).Scale(poseScale, poseScale).Opacity(1 - poseFade)
				} else {
					anim := motion.CarouselAnim()
					slot.Transition(ui.ElementTransition{
						Size:         true,
						ScaleContent: true,
						Animation:    &anim,
						Enter:        &ui.Motion{Scale: 0.86, Opacity: 0},
						Exit:         &ui.Motion{Scale: 0.86, Opacity: 0},
						ExitDuration: motion.DurationPopOut,
					})
					slot.AnimatePose(ui.Pose{
						X:        pose.OffsetX,
						Y:        poseY,
						XPercent: -50,
						YPercent: -50,
						Scale:    poseScale,
						Fade:     poseFade,
					}, anim)
				}
				slot.Children(func() {
					renderCard(cardIdx, pose)
				})
			}
		})

		if count > 1 {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Shrink(0).Children(func() {
				IconKeycap(c, tok, icons.ChevronLeft, "Previous device", 30, true, false, reduceMotion, func() {
					if onSelect != nil {
						onSelect((active - 1 + count) % count)
					}
				})
				dots := ui.Row(c).Shrink(0).Padding(8, 12).Gap(6).Radius(styles.RadiusPill).AlignItems(ui.Center)
				styles.ApplySurface(dots, tok, styles.SurfaceGroove, false, false).Children(func() {
					for i := 0; i < count; i++ {
						idx := i
						isCur := idx == active
						w := float32(7)
						bg := tok.ColorTextMuted.Alpha(0.45)
						if isCur {
							w = 24
							bg = tok.SurfacePrimaryObsidian.From
						}
						dot := ui.ButtonBase(c).
							Key(idx).
							Label(fmt.Sprintf("Device %d", idx+1)).
							Width(w).Height(7).Radius(styles.RadiusPill).
							Background(bg)
						motion.ApplyWidthTransition(dot, reduceMotion)
						if dot.Clicked() && onSelect != nil {
							onSelect(idx)
						}
					}
				})
				IconKeycap(c, tok, icons.ChevronRight, "Next device", 30, true, false, reduceMotion, func() {
					if onSelect != nil {
						onSelect((active + 1) % count)
					}
				})
			})
		}
	})
}

// SparklineBars renders a compact ceramic RTT jitter bar histogram with smooth height ripples.
func SparklineBars(c *ui.Context, tok styles.Tokens, values []float64, height float32) {
	if height <= 0 {
		height = 54
	}
	maxV := 20.0
	for _, v := range values {
		if v > maxV {
			maxV = v
		}
	}
	if len(values) == 0 {
		values = []float64{12, 14, 11, 15, 13, 18, 12, 14, 13, 12, 15, 11}
	}
	ui.Row(c).WidthPercent(100).Height(height).Gap(3).AlignItems(ui.End).Children(func() {
		for idx, v := range values {
			ratio := float32(v / maxV)
			if ratio < 0.14 {
				ratio = 0.14
			}
			if ratio > 1 {
				ratio = 1
			}
			col := tok.ColorTextMuted.Alpha(0.42)
			if idx == len(values)-1 || v >= maxV*0.85 {
				col = tok.SurfacePrimaryObsidian.From
			}
			bar := ui.Box(c).Key(idx).Grow(1).Height(height * ratio).Radius(2).Background(col)
			bar.Transition(ui.ElementTransition{Duration: motion.DurationFeedback, Ease: ui.EaseOut, Height: true, Colors: true})
		}
	})
}
