package theme

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// Field renders a themed recessed text input with focus and error states.
func Field(c *ui.Context, st styles.ThemeStyle, value string, opts TextFieldOpts) ui.Element {
	h := opts.Height
	if h <= 0 {
		h = 38
	}
	padL, padR, gap := float32(10), float32(10), float32(8)
	if opts.PadLeft > 0 {
		padL = opts.PadLeft
	}
	if opts.PadRight > 0 {
		padR = opts.PadRight
	}
	if opts.Gap > 0 {
		gap = opts.Gap
	}
	r := st.Radius(styles.RadiusRoleSM)
	if opts.Radius > 0 {
		r = opts.Radius
	}
	buf := value
	target := &buf
	if opts.Value != nil {
		target = opts.Value
	}
	box := ui.Row(c).
		WidthPercent(100).
		Height(h).
		Padding(0, padR, 0, padL).
		Gap(gap).
		Radius(r).
		AlignItems(ui.Center)
	focused := box.FocusWithin()
	motion.ApplySurfaceTransition(box, opts.ReduceMotion)
	box = st.ApplySurface(box, styles.RoleGroove, styles.SurfaceState{Focused: focused})
	applyFieldSurface(box, st, focused, opts)
	box.Children(func() {
		fieldIcon(c, st, focused, opts)
		in := fieldInput(c, st, target, opts)
		if opts.AfterChange != nil && in.Changed() {
			opts.AfterChange(in, target)
		}
		if in.Changed() && opts.OnChange != nil {
			opts.OnChange(*target)
		}
		if in.Submitted() && opts.OnSubmit != nil {
			opts.OnSubmit()
		}
		if opts.ShowToggle || (opts.Password && opts.ShowSecret != nil) {
			fieldPasswordToggle(c, st, opts)
		}
		if opts.Trailing != nil {
			opts.Trailing(c)
		}
	})
	return box
}

func applyFieldSurface(box ui.Element, st styles.ThemeStyle, focused bool, opts TextFieldOpts) {
	if opts.Background != (ui.Color{}) {
		box.Background(opts.Background)
	}
	if opts.BorderColor == (ui.Color{}) {
		if opts.HasError && !focused {
			box.Border(2, st.Color(styles.ColorDanger))
		}
		return
	}
	border := opts.BorderColor
	if opts.HasError && opts.ErrorBorderColor != (ui.Color{}) {
		border = opts.ErrorBorderColor
	} else if focused && opts.FocusBorderColor != (ui.Color{}) {
		border = opts.FocusBorderColor
	}
	width := opts.BorderWidth
	if width <= 0 {
		width = 1
	}
	box.Border(width, border)
	if !focused {
		return
	}
	if opts.HasError {
		if opts.ErrorGlow != (ui.Color{}) {
			box.Shadow(0, 0, 0, 3, opts.ErrorGlow)
		}
		return
	}
	if opts.FocusGlow != (ui.Color{}) {
		box.Shadow(0, 0, 0, 3, opts.FocusGlow)
	}
}

func fieldIcon(c *ui.Context, st styles.ThemeStyle, focused bool, opts TextFieldOpts) {
	svg := opts.IconSVG
	if svg == nil && opts.Icon != 0 {
		svg = icons.SVG(opts.Icon)
	}
	if svg == nil {
		return
	}
	col := st.Color(styles.ColorTextMuted)
	if opts.IconColor != (ui.Color{}) {
		col = opts.IconColor
	}
	if focused && opts.IconFocusColor != (ui.Color{}) {
		col = opts.IconFocusColor
	}
	size := float32(icons.SizeSM)
	if opts.IconSize > 0 {
		size = opts.IconSize
	}
	ui.Icon(c, svg).Size(size, size).TextColor(col)
}

func fieldInput(c *ui.Context, st styles.ThemeStyle, buf *string, opts TextFieldOpts) ui.Element {
	in := ui.TextInputBase(c, buf).
		Grow(1).
		HeightPercent(100).
		FocusRing(false).
		FontSize(st.FontSize(styles.TextRoleBody)).
		TextColor(st.Color(styles.ColorTextPrimary)).
		PlaceholderColor(st.Color(styles.ColorTextMuted)).
		Disabled(opts.Disabled)
	if opts.FontSize > 0 {
		in.FontSize(opts.FontSize)
	}
	if opts.TextColor != (ui.Color{}) {
		in.TextColor(opts.TextColor)
	}
	if opts.PlaceholderColor != (ui.Color{}) {
		in.PlaceholderColor(opts.PlaceholderColor)
	}
	if opts.Label != "" {
		in.Label(opts.Label)
	}
	if opts.Placeholder != "" {
		in.Placeholder(opts.Placeholder)
	}
	if opts.Autofill != 0 {
		in.Autofill(opts.Autofill)
	}
	if opts.MaxLength > 0 {
		in.MaxLength(opts.MaxLength)
	}
	if opts.AutoFocus {
		in.AutoFocus()
	}
	if opts.SelectionCaret != nil && opts.SelectionPending != nil && *opts.SelectionPending {
		in.SetTextSelection(*opts.SelectionCaret, *opts.SelectionCaret)
		*opts.SelectionPending = false
	}
	if opts.Password && (opts.ShowSecret == nil || !*opts.ShowSecret) {
		in.Password()
	}
	return in
}

func fieldPasswordToggle(c *ui.Context, st styles.ThemeStyle, opts TextFieldOpts) {
	eyeIc := icons.Eye
	label := opts.ToggleShowLabel
	if opts.ShowSecret != nil && *opts.ShowSecret {
		eyeIc = icons.EyeOff
		label = opts.ToggleHideLabel
	}
	if label == "" {
		label = "Toggle visibility"
	}
	if opts.ToggleSize > 0 {
		iconSize := float32(icons.SizeSM)
		if opts.ToggleIconSize > 0 {
			iconSize = opts.ToggleIconSize
		}
		Button(c, st, label, ButtonGhost, ButtonOpts{
			Width:             opts.ToggleSize,
			Height:            opts.ToggleSize,
			Radius:            opts.ToggleRadius,
			Icon:              eyeIc,
			IconSize:          iconSize,
			IconOnly:          true,
			Foreground:        opts.ToggleForeground,
			Tooltip:           label,
			NoPadding:         true,
			CompactPress:      opts.ToggleCompactPress,
			ReduceMotion:      opts.ReduceMotion,
			NoHoverPose:       true,
			NoDisabledOpacity: true,
		}, func() {
			if opts.ShowSecret != nil {
				*opts.ShowSecret = !*opts.ShowSecret
			}
		})
		return
	}
	toggle := ui.ButtonBase(c).Label("Toggle visibility").Width(24).Height(24).Radius(st.Radius(styles.RadiusRoleXS)).Center().Shrink(0)
	motion.ApplyCompactPressPose(toggle, toggle.Pressed(), false)
	toggle.Children(func() {
		ui.Icon(c, icons.SVG(eyeIc)).Size(float32(icons.SizeSM), float32(icons.SizeSM)).TextColor(st.Color(styles.ColorTextMuted))
	})
	if toggle.Clicked() && opts.ShowSecret != nil {
		*opts.ShowSecret = !*opts.ShowSecret
	}
}
