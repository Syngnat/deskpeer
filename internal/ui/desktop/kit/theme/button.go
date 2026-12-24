package theme

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// Button renders a semantic button. The theme decides the material; the
// component only describes hierarchy (primary, secondary, danger).
func Button(c *ui.Context, st styles.ThemeStyle, label string, variant ButtonVariant, opts ButtonOpts, onClick func()) ui.Element {
	spec := buttonVariant(variant, opts)
	h, padX, gap := spec.h, spec.padX, spec.gap
	textRole, weight := spec.textRole, spec.weight
	fgRole, surfaceRole := spec.fgRole, spec.surfaceRole
	trailingSize, trailingRole := spec.trailingSize, spec.trailingRole
	defaultRadius := spec.defaultRadius

	if opts.Height > 0 {
		h = opts.Height
	}
	if opts.PadX > 0 {
		padX = opts.PadX
	}
	if opts.Gap > 0 {
		gap = opts.Gap
	}
	if opts.NoPadding {
		padX = 0
	}
	if opts.FontWeight > 0 {
		weight = opts.FontWeight
	}
	r := opts.Radius
	if r <= 0 {
		r = st.Radius(defaultRadius)
	}
	fontSize := st.FontSize(textRole)
	if opts.FontSize > 0 {
		fontSize = opts.FontSize
	}
	iconSize := float32(icons.SizeSM)
	if opts.IconSize > 0 {
		iconSize = opts.IconSize
	}
	if opts.Key != "" {
		c.Key(opts.Key)
	}
	btn := ui.ButtonBase(c).
		Label(label).
		Height(h).
		Padding(0, padX).
		Gap(gap).
		Radius(r).
		Center().
		Disabled(opts.Disabled)
	if opts.Width > 0 {
		btn.Width(opts.Width)
	}
	if opts.Tooltip != "" {
		btn.Tooltip(opts.Tooltip)
	}
	if opts.FullWidth {
		btn.WidthPercent(100)
	} else if opts.Width <= 0 {
		btn.Shrink(0)
	}
	if opts.Disabled {
		if !opts.NoDisabledOpacity {
			btn.Opacity(motion.DisabledOpacity)
		}
	} else {
		if !opts.NoPressPose {
			if opts.CompactPress {
				motion.ApplyCompactPressPose(btn, btn.Pressed(), opts.ReduceMotion)
			} else {
				hovered := btn.Hovered() && !opts.NoHoverPose
				motion.ApplyTactilePose(btn, hovered, btn.Pressed(), opts.ReduceMotion)
			}
		}
		motion.ApplySurfaceTransition(btn, opts.ReduceMotion)
	}

	fg := st.Color(fgRole)
	if opts.Foreground != (ui.Color{}) {
		fg = opts.Foreground
	}
	if opts.HoverForeground != (ui.Color{}) && (btn.Hovered() || btn.Pressed()) && !opts.Disabled {
		fg = opts.HoverForeground
	}
	if variant == ButtonDanger {
		fg = st.Tone(styles.ToneDanger).FG
	}
	btn = st.ApplySurface(btn, surfaceRole, styles.SurfaceState{
		Hovered: btn.Hovered() && !opts.Disabled && !opts.NoHoverSurface,
		Focused: btn.FocusVisible(),
		Pressed: btn.Pressed() && !opts.Disabled && !opts.NoPressedSurface,
	})
	if opts.Background != (ui.Color{}) {
		btn.Background(opts.Background)
	}
	if opts.HoverBackground != (ui.Color{}) && btn.Hovered() && !opts.Disabled && !opts.NoHoverSurface {
		btn.Background(opts.HoverBackground)
	}
	if opts.PressedBackground != (ui.Color{}) && btn.Pressed() && !opts.Disabled {
		btn.Background(opts.PressedBackground)
	}
	if opts.BorderWidth > 0 && opts.BorderColor != (ui.Color{}) {
		btn.Border(opts.BorderWidth, opts.BorderColor)
	}
	btn.Children(func() {
		if opts.Leading != nil {
			opts.Leading(c)
		}
		if opts.IconSVG != nil {
			ui.Icon(c, opts.IconSVG).Size(iconSize, iconSize).TextColor(fg)
		} else if opts.Icon != 0 {
			ui.Icon(c, icons.SVG(opts.Icon)).Size(iconSize, iconSize).TextColor(fg)
		}
		// Primary/danger always keep their label slot, matching the legacy
		// buttons even when the label is empty; keycaps only add text when set.
		if !opts.IconOnly && (label != "" || variant == ButtonPrimary || variant == ButtonDanger || variant == ButtonDangerSolid) {
			ui.Text(c, label).FontSize(fontSize).FontWeight(weight).TextColor(fg).SingleLine()
		}
		if opts.TrailingIcon != 0 && (variant == ButtonPrimary || variant == ButtonSecondary) {
			ui.Icon(c, icons.SVG(opts.TrailingIcon)).Size(trailingSize, trailingSize).TextColor(st.Color(trailingRole))
		}
	})
	if btn.Clicked() && !opts.Disabled && onClick != nil {
		onClick()
	}
	return btn
}

type buttonSpec struct {
	h, padX, gap  float32
	textRole      styles.TextRole
	weight        int
	fgRole        styles.ColorRole
	surfaceRole   styles.SurfaceRole
	trailingSize  float32
	trailingRole  styles.ColorRole
	defaultRadius styles.RadiusRole
}

func buttonVariant(variant ButtonVariant, opts ButtonOpts) buttonSpec {
	s := buttonSpec{
		h: 38, padX: 16, gap: 7,
		textRole: styles.TextRoleBody, weight: 600,
		fgRole: styles.ColorTextOnPrimary, surfaceRole: styles.RolePrimary,
		trailingSize: float32(icons.SizeSM), trailingRole: styles.ColorTextOnPrimary,
		defaultRadius: styles.RadiusRoleSM,
	}
	switch variant {
	case ButtonSecondary:
		s.h, s.padX, s.gap = 34, 12, 6
		s.textRole, s.weight = styles.TextRoleLabel, 500
		s.fgRole = styles.ColorTextPrimary
		s.surfaceRole = styles.RoleSecondary
		s.trailingSize = float32(icons.SizeXS)
		s.trailingRole = styles.ColorTextMuted
	case ButtonDanger:
		s.h, s.padX, s.gap = 34, 14, 6
		s.textRole, s.weight = styles.TextRoleLabel, 600
		s.surfaceRole = styles.RoleDanger
	case ButtonDangerSolid:
		s.h, s.padX, s.gap = 34, 14, 6
		s.textRole, s.weight = styles.TextRoleLabel, 600
		s.fgRole = styles.ColorStageText
		s.surfaceRole = styles.RoleDangerSolid
	case ButtonGhost:
		s.h, s.padX, s.gap = 28, 10, 5
		s.textRole, s.weight = styles.TextRoleLabel, 500
		s.fgRole = styles.ColorTextMuted
		s.surfaceRole = styles.RoleGhost
	case ButtonTool:
		s.h, s.padX, s.gap = 26, 9, 0
		s.textRole, s.weight = styles.TextRoleLabel, 500
		s.fgRole = styles.ColorTextPrimary
		s.surfaceRole = styles.RoleKeycap
		if opts.Active {
			s.surfaceRole = styles.RolePrimary
			s.fgRole = styles.ColorAccentText
		}
		if opts.Danger {
			s.surfaceRole = styles.RoleDanger
			s.fgRole = styles.ColorDanger
		}
	case ButtonChip:
		s.h, s.padX, s.gap = 25, 10, 0
		s.textRole, s.weight = styles.TextRoleLabel, 600
		s.fgRole = styles.ColorTextMuted
		s.surfaceRole = styles.RoleKeycap
		s.defaultRadius = styles.RadiusRolePill
		if opts.Active {
			s.surfaceRole = styles.RolePrimary
			s.fgRole = styles.ColorAccentText
		}
	}
	return s
}
