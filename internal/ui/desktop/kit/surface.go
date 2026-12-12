package kit

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/kit/theme"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// Card renders a raised N4 ceramic surface with 145° weighted-gray chamfer.
func Card(c *ui.Context, tok styles.Tokens, padV, padH, gap float32, fn func()) ui.Element {
	return theme.Card(c, styles.N4Theme(tok), theme.CardBase, theme.CardOpts{
		PadV: padV,
		PadH: padH,
		Gap:  gap,
	}, fn)
}

// HeroCard renders the elevated focal card used by the center carousel slot, auth card, and primary dialogs.
func HeroCard(c *ui.Context, tok styles.Tokens, padV, padH, gap float32, fn func()) ui.Element {
	return theme.Card(c, styles.N4Theme(tok), theme.CardHero, theme.CardOpts{
		PadV: padV,
		PadH: padH,
		Gap:  gap,
	}, fn)
}

// Groove renders a recessed tactile well for telemetry strips, code displays, and option rows.
func Groove(c *ui.Context, tok styles.Tokens, padV, padH, gap float32, radius float32, fn func()) ui.Element {
	return theme.Card(c, styles.N4Theme(tok), theme.CardInset, theme.CardOpts{
		PadV:   padV,
		PadH:   padH,
		Gap:    gap,
		Radius: radius,
	}, fn)
}

// GrooveRow renders a horizontal recessed tactile groove.
func GrooveRow(c *ui.Context, tok styles.Tokens, padV, padH, gap, radius float32, fn func()) ui.Element {
	return theme.Card(c, styles.N4Theme(tok), theme.CardInset, theme.CardOpts{
		PadV:   padV,
		PadH:   padH,
		Gap:    gap,
		Radius: radius,
		Row:    true,
	}, fn)
}

// ListRow renders an interactive N4 ceramic list row with smooth hover lift & shadow breathing.
func ListRow(c *ui.Context, tok styles.Tokens, label string, selected bool, onClick func(), fn func()) ui.Element {
	return theme.ListRow(c, styles.N4Theme(tok), label, selected, theme.ListRowOpts{
		ReduceMotion: c.Preferences().ReduceMotion,
	}, onClick, fn)
}

// DarkStage renders the high-contrast obsidian monitor preview / video frame recess.
func DarkStage(c *ui.Context, tok styles.Tokens, radius float32, fn func()) ui.Element {
	if radius <= 0 {
		radius = styles.RadiusMD
	}
	el := ui.Column(c).
		WidthPercent(100).
		Radius(radius).
		Clip()
	return styles.ApplySurface(el, tok, styles.SurfaceStage, false, false).Children(fn)
}

// Divider draws a crisp 1px horizontal ceramic divider line.
func Divider(c *ui.Context, tok styles.Tokens) ui.Element {
	return ui.Box(c).WidthPercent(100).Height(1).Background(tok.ColorDivider)
}

// VerticalDivider draws a subtle vertical separator inside toolbars or docks.
func VerticalDivider(c *ui.Context, tok styles.Tokens, height float32) ui.Element {
	if height <= 0 {
		height = 18
	}
	return ui.Box(c).Width(1).Height(height).Background(tok.ColorDivider).Shrink(0)
}

// SectionHeader renders a card header row with title, optional subtitle, and right-aligned accessory.
func SectionHeader(c *ui.Context, tok styles.Tokens, title, subtitle string, right func()) {
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(10).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(styles.TextMD).FontWeight(600).TextColor(tok.ColorTextPrimary).SingleLine()
			if subtitle != "" {
				ui.Text(c, subtitle).FontSize(styles.TextSM).TextColor(tok.ColorTextSecondary).LineHeight(1.35)
			}
		})
		if right != nil {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(right)
		}
	})
}

// KVItem represents a compact telemetry label/value cell inside a recessed strip or inspector grid.
type KVItem struct {
	Label string
	Value string
	Tone  styles.Tone
}

// TelemetryStrip renders a recessed horizontal 2-to-4 column key/value strip (matching D01 & D02).
func TelemetryStrip(c *ui.Context, tok styles.Tokens, items []KVItem) {
	if len(items) == 0 {
		return
	}
	GrooveRow(c, tok, 8, 12, 8, styles.RadiusSM, func() {
		for idx, it := range items {
			if idx > 0 {
				VerticalDivider(c, tok, 22)
			}
			valCol := tok.ColorTextPrimary
			if it.Tone != styles.ToneNeutral {
				valCol = styles.ResolveTone(tok, it.Tone).FG
			}
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, it.Label).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextMuted).SingleLine()
				ui.Text(c, it.Value).FontSize(styles.TextSM).FontWeight(600).TextColor(valCol).SingleLine().TruncateMiddle()
			})
		}
	})
}
