package kit

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit/theme"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// PrimaryButton renders the signature N4 obsidian-metallic primary CTA button.
func PrimaryButton(c *ui.Context, tok styles.Tokens, label string, opts ButtonOpts, onClick func()) ui.Element {
	return theme.Button(c, styles.N4Theme(tok), label, theme.ButtonPrimary, opts, onClick)
}

// KeycapButton renders a sculpted light ceramic keycap button.
func KeycapButton(c *ui.Context, tok styles.Tokens, label string, opts ButtonOpts, onClick func()) ui.Element {
	return theme.Button(c, styles.N4Theme(tok), label, theme.ButtonSecondary, opts, onClick)
}

// DangerButton renders a semantic destructive/stop CTA button (solid or soft-outline ceramic).
func DangerButton(c *ui.Context, tok styles.Tokens, label string, solid bool, opts ButtonOpts, onClick func()) ui.Element {
	variant := theme.ButtonDanger
	if solid {
		variant = theme.ButtonDangerSolid
	}
	return theme.Button(c, styles.N4Theme(tok), label, variant, opts, onClick)
}

// IconKeycap renders a square or circular sculpted ceramic icon button with spring lift & press feedback.
func IconKeycap(c *ui.Context, tok styles.Tokens, ic icons.Name, label string, size float32, circular, active, reduceMotion bool, onClick func()) ui.Element {
	if size <= 0 {
		size = 34
	}
	r := styles.RadiusSM
	if circular {
		r = styles.RadiusPill
	}
	btn := ui.ButtonBase(c).
		Label(label).
		Width(size).
		Height(size).
		Radius(r).
		Center().
		Shrink(0)
	motion.ApplyCompactPressPose(btn, btn.Pressed(), reduceMotion)
	motion.ApplySurfaceTransition(btn, reduceMotion)
	kind := styles.SurfaceKeycap
	fg := tok.ColorTextSecondary
	if active {
		kind = styles.SurfacePrimary
		fg = tok.ColorTextOnPrimary
	}
	styles.ApplySurface(btn, tok, kind, btn.Hovered(), btn.Focused()).Children(func() {
		ui.Icon(c, icons.SVG(ic)).Size(float32(icons.SizeSM), float32(icons.SizeSM)).TextColor(fg)
	})
	if btn.Clicked() && onClick != nil {
		onClick()
	}
	return btn
}

// SegmentedGroove renders the recessed groove track with a matched-geometry thumb.
func SegmentedGroove(
	c *ui.Context,
	tok styles.Tokens,
	items []SegmentItem,
	activeIdx int,
	fullWidth bool,
	pill bool,
	reduceMotion bool,
	onSelect func(int),
) ui.Element {
	return theme.Segmented(c, styles.N4Theme(tok), items, activeIdx, theme.SegmentedOpts{
		FullWidth:    fullWidth,
		Pill:         pill,
		ReduceMotion: reduceMotion,
		OnSelect:     onSelect,
	})
}

// SegmentedGrooveCompact renders a denser segmented control for narrow
// sidebars while preserving the same groove/thumb surface language.
func SegmentedGrooveCompact(
	c *ui.Context,
	tok styles.Tokens,
	items []SegmentItem,
	activeIdx int,
	fullWidth bool,
	pill bool,
	reduceMotion bool,
	onSelect func(int),
) ui.Element {
	return theme.Segmented(c, styles.N4Theme(tok), items, activeIdx, theme.SegmentedOpts{
		FullWidth:    fullWidth,
		Pill:         pill,
		MinWidthZero: true,
		ReduceMotion: reduceMotion,
		PadH:         2,
		Gap:          2,
		ItemPadX:     4,
		FontSize:     styles.TextXS,
		OnSelect:     onSelect,
	})
}

// SegmentedGrooveDense renders a compact multi-tab segmented control whose items
// keep natural content proportions so longer labels stay unclipped alongside
// shorter labels inside medium-width cards (L-027 / L-029).
func SegmentedGrooveDense(
	c *ui.Context,
	tok styles.Tokens,
	items []SegmentItem,
	activeIdx int,
	fullWidth bool,
	pill bool,
	reduceMotion bool,
	onSelect func(int),
) ui.Element {
	return theme.Segmented(c, styles.N4Theme(tok), items, activeIdx, theme.SegmentedOpts{
		FullWidth:    fullWidth,
		Pill:         pill,
		MinWidthZero: false,
		ReduceMotion: reduceMotion,
		PadH:         3,
		Gap:          2,
		ItemPadX:     6,
		FontSize:     styles.TextXS,
		OnSelect:     onSelect,
	})
}
