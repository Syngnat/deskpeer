package theme

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// ToggleSwitch renders a spring-animated pill switch. The theme decides the
// on/off surfaces; the component only owns the geometry and motion.
func ToggleSwitch(c *ui.Context, st styles.ThemeStyle, label string, on, disabled, reduceMotion bool, onToggle func(bool)) ui.Element {
	btn := ui.ButtonBase(c).
		Label(label).
		Width(40).
		Height(22).
		Radius(st.Radius(styles.RadiusRolePill)).
		Padding(3).
		AlignItems(ui.Center).
		Disabled(disabled).
		Shrink(0)
	if disabled {
		btn.Opacity(motion.DisabledOpacity)
	} else {
		motion.ApplySurfaceTransition(btn, reduceMotion)
	}
	if on {
		st.ApplySurface(btn, styles.RolePrimary, styles.SurfaceState{})
	} else {
		st.ApplySurface(btn, styles.RoleGroove, styles.SurfaceState{Hovered: btn.Hovered() && !disabled})
	}
	btn.Children(func() {
		knob := ui.Box(c).Width(16).Height(16).Radius(st.Radius(styles.RadiusRolePill))
		if on {
			knob.Background(st.Color(styles.ColorTextOnPrimary))
		} else {
			knob.Background(st.Color(styles.ColorSwitchKnob)).Border(1, st.Color(styles.ColorDivider))
		}
		targetX := float32(0)
		if on {
			targetX = 18
		}
		if reduceMotion {
			knob.Translate(targetX, 0)
		} else {
			knob.AnimatePose(ui.Pose{X: targetX, Scale: 1}, motion.SnappyAnim())
		}
	})
	if btn.Clicked() && !disabled && onToggle != nil {
		onToggle(!on)
	}
	return btn
}

// ToggleRow renders a recessed row with a switch and optional description.
func ToggleRow(c *ui.Context, st styles.ThemeStyle, opts ToggleRowOpts) {
	padV, padH, gap := float32(10), float32(12), float32(10)
	if opts.PadV > 0 {
		padV = opts.PadV
	}
	if opts.PadH > 0 {
		padH = opts.PadH
	}
	if opts.Gap > 0 {
		gap = opts.Gap
	}
	r := st.Radius(styles.RadiusRoleSM)
	if opts.Radius > 0 {
		r = opts.Radius
	}
	row := ui.ButtonBase(c).
		Label(opts.Title).
		WidthPercent(100).
		Padding(padV, padH).
		Gap(gap).
		Radius(r).
		AlignItems(ui.Center).
		Disabled(opts.Disabled)
	if opts.Disabled {
		opacity := float32(motion.DisabledOpacity)
		if opts.DisabledOpacity > 0 {
			opacity = opts.DisabledOpacity
		}
		row.Opacity(opacity)
	} else {
		motion.ApplySurfaceTransition(row, opts.ReduceMotion)
		motion.ApplyTactilePose(row, false, row.Pressed(), opts.ReduceMotion)
	}
	hovered := row.Hovered() && !opts.Disabled
	st.ApplySurface(row, styles.RoleListRow, styles.SurfaceState{
		Hovered:  hovered,
		Focused:  row.Focused(),
		Selected: opts.On && !opts.Disabled,
	})
	applyToggleRowSurface(row, hovered, opts)
	row.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			titleSize := st.FontSize(styles.TextRoleLabel)
			if opts.TitleFontSize > 0 {
				titleSize = opts.TitleFontSize
			}
			weight := 500
			if opts.TitleWeight > 0 {
				weight = opts.TitleWeight
			}
			titleCol := st.Color(styles.ColorTextPrimary)
			if opts.TitleColor != (ui.Color{}) {
				titleCol = opts.TitleColor
			}
			if opts.Disabled {
				titleCol = st.Color(styles.ColorTextMuted)
				if opts.DisabledTitleColor != (ui.Color{}) {
					titleCol = opts.DisabledTitleColor
				}
			}
			ui.Text(c, opts.Title).FontSize(titleSize).FontWeight(weight).TextColor(titleCol).SingleLine()
			if opts.Subtitle != "" {
				subSize := st.FontSize(styles.TextRoleCaption)
				if opts.SubtitleFontSize > 0 {
					subSize = opts.SubtitleFontSize
				}
				subCol := st.Color(styles.ColorTextMuted)
				if opts.SubtitleColor != (ui.Color{}) {
					subCol = opts.SubtitleColor
				}
				ui.Text(c, opts.Subtitle).FontSize(subSize).TextColor(subCol).LineHeight(1.35)
			}
		})
		switchOpts := opts.Switch
		switchOpts.ReduceMotion = opts.ReduceMotion
		SwitchPill(c, st, opts.On, opts.Disabled, hovered, switchOpts)
	})
	if row.Clicked() && !opts.Disabled && opts.OnToggle != nil {
		opts.OnToggle(!opts.On)
	}
}

func applyToggleRowSurface(row ui.Element, hovered bool, opts ToggleRowOpts) {
	if opts.BorderColor != (ui.Color{}) {
		width := opts.BorderWidth
		if width <= 0 {
			width = 1
		}
		row.Border(width, opts.BorderColor)
	}
	active := opts.On && !opts.Disabled
	switch {
	case active && opts.ActiveBackground != (ui.Color{}):
		row.Background(opts.ActiveBackground)
		if opts.ActiveBorderColor != (ui.Color{}) {
			row.Border(1, opts.ActiveBorderColor)
		}
	case hovered && opts.HoverBackground != (ui.Color{}):
		row.Background(opts.HoverBackground)
	case opts.Background != (ui.Color{}):
		row.Background(opts.Background)
	}
}

// SwitchPill paints the switch used inside rows and compact settings lists.
// opts overrides the theme surfaces while keeping the shared geometry/motion.
func SwitchPill(c *ui.Context, st styles.ThemeStyle, on, disabled, hovered bool, opts SwitchPillOpts) {
	pill := ui.Row(c).
		Width(40).
		Height(22).
		Radius(st.Radius(styles.RadiusRolePill)).
		Padding(3).
		AlignItems(ui.Center).
		Shrink(0)
	motion.ApplySurfaceTransition(pill, opts.ReduceMotion)
	active := on && (!disabled || !opts.DisabledAsOff)
	if active {
		st.ApplySurface(pill, styles.RolePrimary, styles.SurfaceState{})
		if opts.OnBackground != (ui.Color{}) {
			pill.Background(opts.OnBackground)
		}
		if opts.OnBorder != (ui.Color{}) {
			pill.Border(1, opts.OnBorder)
		}
	} else {
		st.ApplySurface(pill, styles.RoleGroove, styles.SurfaceState{Hovered: hovered})
		if opts.OffBackground != (ui.Color{}) {
			pill.Background(opts.OffBackground)
		}
		if opts.OffBorder != (ui.Color{}) {
			pill.Border(1, opts.OffBorder)
		}
	}
	pill.Children(func() {
		knob := ui.Box(c).Width(16).Height(16).Radius(st.Radius(styles.RadiusRolePill))
		motion.ApplySurfaceTransition(knob, opts.ReduceMotion)
		knobCol := st.Color(styles.ColorSwitchKnob)
		if active {
			knobCol = st.Color(styles.ColorTextOnPrimary)
			if opts.KnobOn != (ui.Color{}) {
				knobCol = opts.KnobOn
			}
		} else if opts.KnobOff != (ui.Color{}) {
			knobCol = opts.KnobOff
		}
		knob.Background(knobCol)
		if opts.KnobBorderWidth > 0 && opts.KnobBorder != (ui.Color{}) {
			knob.Border(opts.KnobBorderWidth, opts.KnobBorder)
		} else if !active && !opts.NoKnobBorder {
			knob.Border(1, st.Color(styles.ColorDivider))
		}
		targetX := float32(0)
		if on {
			targetX = 18
		}
		if opts.ReduceMotion {
			knob.Translate(targetX, 0)
		} else {
			knob.AnimatePose(ui.Pose{X: targetX, Scale: 1}, motion.SnappyAnim())
		}
	})
}
