package kit

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit/theme"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// TextField renders a tactile N4 recessed ceramic input well with smooth focus chamfer ring.
func TextField(c *ui.Context, tok styles.Tokens, value string, opts TextFieldOpts) ui.Element {
	return theme.Field(c, styles.N4Theme(tok), value, opts)
}

// SearchPill renders a compact recessed pill search input with smooth focus ring transition.
func SearchPill(c *ui.Context, tok styles.Tokens, value, placeholder string, width float32, onChange func(string)) ui.Element {
	if width <= 0 {
		width = 210
	}
	buf := value
	box := ui.Row(c).
		Width(width).
		Height(32).
		Padding(0, 10).
		Gap(6).
		Radius(styles.RadiusPill).
		AlignItems(ui.Center).
		Shrink(0)
	motion.ApplySurfaceTransition(box, false)
	styles.ApplySurface(box, tok, styles.SurfaceGroove, false, box.FocusWithin()).Children(func() {
		ui.Icon(c, icons.SVG(icons.Search)).Size(float32(icons.SizeXS), float32(icons.SizeXS)).TextColor(tok.ColorTextMuted)
		in := ui.TextInputBase(c, &buf).
			Grow(1).
			HeightPercent(100).
			FocusRing(false).
			FontSize(styles.TextSM).
			TextColor(tok.ColorTextPrimary).
			Placeholder(placeholder).
			PlaceholderColor(tok.ColorTextMuted).
			Label(placeholder)
		if in.Changed() && onChange != nil {
			onChange(buf)
		}
		if value != "" {
			clr := ui.ButtonBase(c).Label("Clear").Width(18).Height(18).Radius(styles.RadiusPill).Center().Shrink(0)
			motion.ApplyCompactPressPose(clr, clr.Pressed(), false)
			clr.Children(func() {
				ui.Icon(c, icons.SVG(icons.Close)).Size(12, 12).TextColor(tok.ColorTextMuted)
			})
			if clr.Clicked() && onChange != nil {
				onChange("")
			}
		}
	})
	return box
}

// ToggleSwitch renders a spring-animated tactile pill switch.
func ToggleSwitch(c *ui.Context, tok styles.Tokens, label string, on, disabled, reduceMotion bool, onToggle func(bool)) ui.Element {
	return theme.ToggleSwitch(c, styles.N4Theme(tok), label, on, disabled, reduceMotion, onToggle)
}

// ToggleRow renders a recessed row with a spring-animated pill switch.
func ToggleRow(c *ui.Context, tok styles.Tokens, title, subtitle string, on, disabled, reduceMotion bool, onToggle func(bool)) {
	theme.ToggleRow(c, styles.N4Theme(tok), theme.ToggleRowOpts{
		Title:        title,
		Subtitle:     subtitle,
		On:           on,
		Disabled:     disabled,
		ReduceMotion: reduceMotion,
		OnToggle:     onToggle,
	})
}

// BitrateSlider renders the D04 ceramic bitrate slider with midpoint notch and custom N4 thumb.
func BitrateSlider(
	c *ui.Context,
	tok styles.Tokens,
	label string,
	value, minVal, maxVal, midVal int,
	onChange func(int),
	onCommit func(int),
) {
	if maxVal <= minVal {
		maxVal = minVal + 1
	}
	valF := float64(value)
	el := ui.SliderBase(c, &valF, float64(minVal), float64(maxVal)).
		Step(1).WidthPercent(100).Height(28).PaddingX(10).Label(label)
	// Capture element state as plain values before Draw; MyGo may re-invoke Draw
	// on paint-only animation frames after el's build pass has expired.
	activeThumb := el.Hovered() || el.Pressed()
	drawnVal := valF
	el.Draw(func(painter *ui.Painter, rect ui.Rect) {
		trackX := rect.X + 10
		trackW := max(rect.W-20, 1)
		trackY := rect.Y + rect.H*0.5 - 3
		span := max(float64(maxVal-minVal), 1)
		ratio := clampF32(float32((drawnVal-float64(minVal))/span), 0, 1)
		midRatio := clampF32(float32((float64(midVal)-float64(minVal))/span), 0, 1)
		thumbX := trackX + trackW*ratio
		midX := trackX + trackW*midRatio

		painter.Fill(ui.Rect{X: trackX, Y: trackY, W: trackW, H: 6}, tok.SurfaceGrooveRecessed.From, 3)
		painter.Stroke(ui.Rect{X: trackX, Y: trackY, W: trackW, H: 6}, tok.ColorDivider, 3, 1)
		if fillW := thumbX - trackX; fillW > 0 {
			painter.Fill(ui.Rect{X: trackX, Y: trackY, W: fillW, H: 6}, tok.SurfacePrimaryObsidian.From, 3)
		}
		painter.Fill(ui.Rect{X: midX - 1, Y: trackY - 3, W: 2, H: 12}, tok.ColorTextMuted, 1)
		thumbR := float32(8)
		if activeThumb {
			thumbR = 9
		}
		painter.Fill(ui.Rect{X: thumbX - thumbR, Y: rect.Y + rect.H*0.5 - thumbR, W: thumbR * 2, H: thumbR * 2}, tok.SurfaceActiveThumb.From, thumbR)
		painter.Stroke(ui.Rect{X: thumbX - thumbR, Y: rect.Y + rect.H*0.5 - thumbR, W: thumbR * 2, H: thumbR * 2}, tok.ColorFocusRingSolid, thumbR, 2)
	})
	if el.Changed() && onChange != nil {
		onChange(int(math.Round(valF)))
	}
	if !el.Pressed() && el.Changed() && onCommit != nil {
		onCommit(int(math.Round(valF)))
	}
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
		ui.Text(c, fmt.Sprintf("%d Mbps", minVal)).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
		ui.Box(c).Grow(1)
		ui.Text(c, fmt.Sprintf("%d Mbps", midVal)).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextSecondary)
		ui.Box(c).Grow(1)
		ui.Text(c, fmt.Sprintf("%d Mbps", maxVal)).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
	})
}

func clampF32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
