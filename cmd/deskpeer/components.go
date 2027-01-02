package main

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/kit/theme"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

type badgeTone int

const (
	badgeNeutral badgeTone = iota
	badgeSuccess
	badgeAccent
	badgeDanger
	badgeWarning
)

type textInputOptions struct {
	Label       string
	Placeholder string
	Icon        *ui.SVG
	Height      float32
	MaxLength   int
	Format      func(value string, caret int) (string, int)
	Selection   *textInputSelection
	Autofill    ui.AutofillKind
	AutoFocus   bool
	Disabled    bool
	HasError    bool
	OnSubmit    func()
	OnChange    func()
}

type textInputSelection struct {
	Caret   int
	Pending bool
}

type passwordInputOptions struct {
	Label       string
	Placeholder string
	ShowLabel   string
	HideLabel   string
	Show        *bool
	Height      float32
	MaxLength   int
	Autofill    ui.AutofillKind
	HasError    bool
	OnSubmit    func()
	OnChange    func()
}

func deskpeerMark(c *ui.Context, p palette, size float32) {
	if p.PresetID == PresetIDN4 {
		legacyDeskpeerMark(c, p, size)
		return
	}
	theme.BrandMark(c, p.themeStyle(p.PresetID), size, theme.BrandMarkOpts{
		Image:       deskpeerBrandSVG,
		Background:  p.BrandSurface,
		BorderColor: p.BrandBorder,
		InsetShadow: ui.RGBA(255, 255, 255, 0.55),
	})
}

func elevatedCard(c *ui.Context, p palette, padV, padH, gap float32, build func()) ui.Element {
	return theme.Card(c, p.themeStyle(p.PresetID), theme.CardBase, theme.CardOpts{
		PadV:   padV,
		PadH:   padH,
		Gap:    gap,
		Radius: 10,
	}, build)
}

func iconWell(c *ui.Context, p palette, icon *ui.SVG, size float32, accent bool) {
	if p.PresetID == PresetIDN4 {
		legacyIconWell(c, p, icon, size, accent)
		return
	}
	border := p.Border
	if accent {
		border = p.AccentSoftBorder
	}
	theme.IconWell(c, p.themeStyle(p.PresetID), icon, size, accent, theme.IconWellOpts{
		BorderColor: border,
	})
}

func primaryButton(c *ui.Context, p palette, label string, icon *ui.SVG, disabled bool, onClick func()) ui.Element {
	return theme.Button(c, p.themeStyle(p.PresetID), tr(label), theme.ButtonPrimary, theme.ButtonOpts{
		Height:            36,
		PadX:              16,
		Radius:            8,
		FontSize:          12.5,
		IconSVG:           icon,
		IconSize:          15,
		Disabled:          disabled,
		NoHoverPose:       true,
		NoDisabledOpacity: true,
	}, onClick)
}

func secondaryButton(c *ui.Context, p palette, label string, icon *ui.SVG, disabled bool, onClick func()) ui.Element {
	return theme.Button(c, p.themeStyle(p.PresetID), tr(label), theme.ButtonSecondary, theme.ButtonOpts{
		Height:            34,
		PadX:              13,
		Radius:            8,
		FontSize:          12.5,
		IconSVG:           icon,
		IconSize:          15,
		Disabled:          disabled,
		NoHoverPose:       true,
		NoDisabledOpacity: true,
	}, onClick)
}

func toolbarButton(c *ui.Context, p palette, label string, onClick func()) ui.Element {
	return theme.Button(c, p.themeStyle(p.PresetID), tr(label), theme.ButtonGhost, theme.ButtonOpts{
		Height:          28,
		PadX:            10,
		Radius:          8,
		FontSize:        12,
		Foreground:      p.TextMuted,
		HoverForeground: p.Text,
		NoHoverPose:     true,
	}, onClick)
}

func toolbarIconButton(c *ui.Context, p palette, icon *ui.SVG, label string, onClick func()) ui.Element {
	return theme.Button(c, p.themeStyle(p.PresetID), tr(label), theme.ButtonGhost, theme.ButtonOpts{
		Height:          28,
		PadX:            10,
		Radius:          8,
		FontSize:        12,
		IconSVG:         icon,
		IconSize:        15,
		Foreground:      p.TextMuted,
		HoverForeground: p.Text,
		NoHoverPose:     true,
	}, onClick)
}

func updateBadgeButton(c *ui.Context, p palette, label string, highlight bool, onClick func()) ui.Element {
	if p.PresetID == PresetIDN4 {
		return legacyUpdateBadgeButton(c, p, label, highlight, onClick)
	}
	borderWidth := float32(0)
	if c.Preferences().HighContrast {
		borderWidth = 1
	}
	if highlight {
		halo := ui.RGBA(180, 83, 9, 0.20)
		if p.Dark {
			halo = ui.RGBA(251, 191, 36, 0.24)
		}
		return theme.Button(c, p.themeStyle(p.PresetID), label, theme.ButtonGhost, theme.ButtonOpts{
			Height:            26,
			PadX:              10,
			Gap:               6,
			Radius:            999,
			FontSize:          11.5,
			FontWeight:        600,
			Foreground:        p.Warning,
			HoverForeground:   p.Warning,
			Background:        p.WarningSoft,
			HoverBackground:   p.WarningHover,
			PressedBackground: p.WarningHover,
			BorderColor:       p.WarningBorder,
			BorderWidth:       borderWidth,
			Tooltip:           label,
			Leading: func(cc *ui.Context) {
				ui.Column(cc).Width(10).Height(10).Radius(5).Background(halo).Center().Shrink(0).Children(func() {
					ui.Box(cc).Width(5).Height(5).Radius(3).Background(p.Warning)
				})
			},
			NoHoverPose:       true,
			NoDisabledOpacity: true,
		}, onClick)
	}
	return theme.Button(c, p.themeStyle(p.PresetID), label, theme.ButtonGhost, theme.ButtonOpts{
		Height:            26,
		PadX:              10,
		Gap:               6,
		Radius:            999,
		FontSize:          11.5,
		FontWeight:        500,
		IconSVG:           refreshSVG,
		IconSize:          13.5,
		Foreground:        p.TextMuted,
		HoverForeground:   p.Text,
		Background:        p.FlatTrackBG,
		HoverBackground:   p.FlatButtonHoverBG,
		PressedBackground: p.SurfacePressed,
		BorderColor:       p.ControlBorder,
		BorderWidth:       borderWidth,
		NoHoverPose:       true,
		NoDisabledOpacity: true,
	}, onClick)
}

func sessionToolButton(c *ui.Context, p palette, label string, active, danger, disabled bool, onClick func()) ui.Element {
	if p.PresetID == PresetIDN4 {
		return legacySessionToolButton(c, p, label, active, danger, disabled, onClick)
	}
	fg := p.Text
	border := p.Border
	if active {
		fg = p.AccentText
		border = p.AccentBorder
	}
	if danger {
		fg = p.Danger
		border = p.DangerBorder
	}
	return theme.Button(c, p.themeStyle(p.PresetID), tr(label), theme.ButtonTool, theme.ButtonOpts{
		Height:            26,
		PadX:              9,
		Radius:            7,
		FontSize:          11.5,
		Foreground:        fg,
		PressedBackground: p.SurfacePressed,
		BorderColor:       border,
		BorderWidth:       1,
		Active:            active,
		Danger:            danger,
		Disabled:          disabled,
		NoHoverPose:       true,
		NoHoverSurface:    active || danger,
		NoDisabledOpacity: true,
	}, onClick)
}

func badgeColors(p palette, tone badgeTone) (bg, fg, border ui.Color) {
	bg = p.NeutralBadgeBG
	border = p.NeutralBadgeBorder
	fg = p.TextMuted
	switch tone {
	case badgeSuccess:
		bg = p.SuccessSoft
		border = p.SuccessBorder
		fg = p.Success
	case badgeAccent:
		bg = p.AccentSoft
		border = p.AccentSoftBorder
		fg = p.AccentOnSurface
	case badgeDanger:
		bg = p.DangerSoft
		border = p.DangerBorder
		fg = p.Danger
	case badgeWarning:
		bg = p.WarningSoft
		border = p.WarningBorder
		fg = p.Warning
	}
	return bg, fg, border
}

func pillBadge(c *ui.Context, p palette, text string, tone badgeTone) {
	if p.PresetID == PresetIDN4 {
		legacyPillBadge(c, p, text, tone)
		return
	}
	bg, fg, border := badgeColors(p, tone)
	borderWidth := float32(0)
	if c.Preferences().HighContrast {
		borderWidth = 1
	}
	theme.Badge(c, p.themeStyle(p.PresetID), tr(text), theme.BadgeOpts{
		Background:   bg,
		TextColor:    fg,
		BorderColor:  border,
		BorderWidth:  borderWidth,
		FontSize:     11,
		FontWeight:   600,
		ReduceMotion: reduceMotion12T(c),
	})
}

func rawPillBadge(c *ui.Context, p palette, text string, tone badgeTone) {
	if p.PresetID == PresetIDN4 {
		legacyRawPillBadge(c, p, text, tone)
		return
	}
	rawPillBadgeOpts(c, p, text, tone, 120, true)
}

func rawPillBadgeFull(c *ui.Context, p palette, text string, tone badgeTone) {
	rawPillBadgeOpts(c, p, text, tone, 0, false)
}

func rawPillBadgeOpts(c *ui.Context, p palette, text string, tone badgeTone, maxWidth float32, truncateMiddle bool) {
	bg, fg, border := badgeColors(p, tone)
	borderWidth := float32(0)
	if c.Preferences().HighContrast {
		borderWidth = 1
	}
	theme.Badge(c, p.themeStyle(p.PresetID), text, theme.BadgeOpts{
		Background:     bg,
		TextColor:      fg,
		BorderColor:    border,
		BorderWidth:    borderWidth,
		FontSize:       11,
		FontWeight:     600,
		MaxWidth:       maxWidth,
		SingleLine:     true,
		TruncateMiddle: truncateMiddle,
		ReduceMotion:   reduceMotion12T(c),
	})
}

func ringStatusBadge(c *ui.Context, p palette, text string, positive bool) {
	if p.PresetID == PresetIDN4 {
		legacyRingStatusBadge(c, p, text, positive)
		return
	}
	bg := p.NeutralBadgeBG
	border := p.NeutralBadgeBorder
	fg := p.TextMuted
	halo := ui.RGBA(120, 130, 148, 0.20)
	dot := p.TextMuted
	if positive {
		bg = p.SuccessSoft
		border = p.SuccessBorder
		fg = p.Success
		halo = ui.RGBA(21, 128, 61, 0.22)
		if p.Dark {
			halo = ui.RGBA(74, 222, 128, 0.24)
		}
		dot = p.Success
	}
	borderWidth := float32(0)
	if c.Preferences().HighContrast {
		borderWidth = 1
	}
	theme.Badge(c, p.themeStyle(p.PresetID), tr(text), theme.BadgeOpts{
		Background:   bg,
		TextColor:    fg,
		BorderColor:  border,
		BorderWidth:  borderWidth,
		PadV:         3,
		PadLeft:      7,
		PadRight:     10,
		Gap:          6,
		FontSize:     11,
		FontWeight:   600,
		ReduceMotion: reduceMotion12T(c),
		Leading: func(cc *ui.Context) {
			ui.Column(cc).Width(10).Height(10).Radius(5).Background(halo).Center().Shrink(0).Children(func() {
				ui.Box(cc).Width(5).Height(5).Radius(3).Background(dot)
			})
		},
	})
}

func topNavTab(c *ui.Context, p palette, icon *ui.SVG, label, badgeText string, active bool, onClick func()) ui.Element {
	if p.PresetID == PresetIDN4 {
		return legacyTopNavTab(c, p, icon, label, badgeText, active, onClick)
	}
	thumbBorder := ui.Color{}
	if c.Preferences().HighContrast {
		thumbBorder = p.ControlBorder
	}
	return theme.NavTab(c, p.themeStyle(p.PresetID), theme.NavTabOpts{
		Label:                 tr(label),
		IconSVG:               icon,
		Badge:                 badgeText,
		Active:                active,
		ShowThumb:             true,
		ThumbKey:              "12t-thumb:12t-top-nav",
		GroupKey:              "12t-top-nav",
		ReduceMotion:          reduceMotion12T(c),
		Height:                32,
		PadX:                  11,
		Radius:                8,
		Gap:                   6,
		FontSize:              12.5,
		FontWeight:            600,
		IconSize:              15,
		InactiveColor:         p.TextMuted,
		ActiveColor:           p.Text,
		ActiveIconColor:       p.AccentOnSurface,
		HoverBackground:       p.FlatNavHoverBG,
		PressedBackground:     p.SurfacePressed,
		ThumbBackground:       p.FlatNavActiveBG,
		ThumbBorderColor:      thumbBorder,
		BadgeBackground:       p.FlatTrackBG,
		BadgeTextColor:        p.TextMuted,
		BadgeActiveBackground: p.AccentSoft,
		BadgeActiveTextColor:  p.AccentOnSurface,
		OnClick:               onClick,
	})
}

func craftedSegmented(c *ui.Context, p palette, selected *int, accessibleLabel string, labels ...string) bool {
	return flatSegmented(c, p, selected, accessibleLabel, false, labels...)
}

func craftedSegmentedFull(c *ui.Context, p palette, selected *int, accessibleLabel string, labels ...string) bool {
	return flatSegmented(c, p, selected, accessibleLabel, true, labels...)
}

func flatSegmented(c *ui.Context, p palette, selected *int, accessibleLabel string, fullWidth bool, labels ...string) bool {
	if p.PresetID == PresetIDN4 {
		return legacyFlatSegmented(c, p, selected, accessibleLabel, fullWidth, labels...)
	}
	changed := false
	hc := c.Preferences().HighContrast
	items := make([]theme.SegmentItem, len(labels))
	for i, raw := range labels {
		label := tr(raw)
		items[i] = theme.SegmentItem{
			Label:     label,
			A11yLabel: accessibleLabel + " · " + label,
		}
	}
	opts := theme.SegmentedOpts{
		FullWidth:         fullWidth,
		MinWidthZero:      true,
		AutoHeight:        true,
		PadV:              4,
		PadH:              4,
		Gap:               4,
		ItemHeight:        28,
		ItemPadX:          12,
		ItemRadius:        7,
		TrackRadius:       10,
		FontSize:          12,
		FontWeight:        600,
		InactiveColor:     p.TextMuted,
		TrackBackground:   p.FlatTrackBG,
		HoverBackground:   p.FlatNavHoverBG,
		PressedBackground: p.SurfacePressed,
		ThumbBorderColor:  p.Border,
		NoTrackBorder:     !hc,
		ReduceMotion:      reduceMotion12T(c),
	}
	if fullWidth {
		opts.ItemHeight = 32
	}
	if hc {
		opts.TrackBorderColor = p.ControlBorder
		opts.ThumbBorderColor = p.ControlBorder
	}
	opts.OnSelect = func(i int) {
		if *selected != i {
			*selected = i
			changed = true
		}
	}
	theme.Segmented(c, p.themeStyle(p.PresetID), items, *selected, opts)
	return changed
}

func textInputField(c *ui.Context, p palette, value *string, opts textInputOptions) ui.Element {
	if p.PresetID == PresetIDN4 {
		return legacyTextInputField(c, p, value, opts)
	}
	h := opts.Height
	if h <= 0 {
		h = 40
	}
	fieldOpts := theme.TextFieldOpts{
		Label:            tr(opts.Label),
		Placeholder:      tr(opts.Placeholder),
		IconSVG:          opts.Icon,
		Height:           h,
		Radius:           8,
		PadLeft:          10,
		PadRight:         10,
		MaxLength:        opts.MaxLength,
		AutoFocus:        opts.AutoFocus,
		Disabled:         opts.Disabled,
		HasError:         opts.HasError,
		Autofill:         opts.Autofill,
		Background:       p.InputBG,
		BorderColor:      p.ControlBorder,
		FocusBorderColor: p.AccentOnSurface,
		FocusGlow:        p.AccentGlow,
		ErrorBorderColor: p.Danger,
		ErrorGlow:        ui.RGBA(185, 28, 28, 0.18),
		IconSize:         15,
		IconColor:        p.TextMuted,
		IconFocusColor:   p.AccentOnSurface,
		PlaceholderColor: p.TextMuted,
		ReduceMotion:     reduceMotion12T(c),
		Value:            value,
	}
	if opts.Format != nil {
		fieldOpts.AfterChange = func(in ui.Element, v *string) {
			formatTextInputValue(in, v, opts.Format, opts.Selection)
		}
	}
	if opts.Selection != nil {
		fieldOpts.SelectionCaret = &opts.Selection.Caret
		fieldOpts.SelectionPending = &opts.Selection.Pending
	}
	if opts.OnChange != nil {
		fieldOpts.OnChange = func(string) { opts.OnChange() }
	}
	fieldOpts.OnSubmit = opts.OnSubmit
	return theme.Field(c, p.themeStyle(p.PresetID), "", fieldOpts)
}

func formatTextInputValue(in ui.Element, value *string, format func(string, int) (string, int), selection *textInputSelection) {
	_, caret := in.TextSelection()
	formatted, nextCaret := format(*value, caret)
	if formatted == *value {
		return
	}
	*value = formatted
	if selection != nil {
		selection.Caret = nextCaret
		selection.Pending = true
	}
}

func passwordInputField(c *ui.Context, p palette, value *string, opts passwordInputOptions) ui.Element {
	if p.PresetID == PresetIDN4 {
		return legacyPasswordInputField(c, p, value, opts)
	}
	h := opts.Height
	if h <= 0 {
		h = 40
	}
	showLabel := opts.ShowLabel
	if showLabel == "" {
		showLabel = "Show password"
	}
	hideLabel := opts.HideLabel
	if hideLabel == "" {
		hideLabel = "Hide password"
	}
	fieldOpts := theme.TextFieldOpts{
		Label:              tr(opts.Label),
		Placeholder:        tr(opts.Placeholder),
		IconSVG:            lockSVG,
		Height:             h,
		Radius:             8,
		PadLeft:            10,
		PadRight:           6,
		Password:           opts.Show != nil,
		ShowSecret:         opts.Show,
		ShowToggle:         true,
		MaxLength:          opts.MaxLength,
		Disabled:           false,
		HasError:           opts.HasError,
		Autofill:           opts.Autofill,
		Background:         p.InputBG,
		BorderColor:        p.ControlBorder,
		FocusBorderColor:   p.AccentOnSurface,
		FocusGlow:          p.AccentGlow,
		ErrorBorderColor:   p.Danger,
		ErrorGlow:          ui.RGBA(185, 28, 28, 0.18),
		IconSize:           15,
		IconColor:          p.TextMuted,
		IconFocusColor:     p.AccentOnSurface,
		PlaceholderColor:   p.TextMuted,
		ReduceMotion:       reduceMotion12T(c),
		ToggleSize:         28,
		ToggleRadius:       6,
		ToggleIconSize:     15,
		ToggleShowLabel:    tr(showLabel),
		ToggleHideLabel:    tr(hideLabel),
		ToggleForeground:   p.TextMuted,
		ToggleCompactPress: true,
		Value:              value,
	}
	if opts.OnChange != nil {
		fieldOpts.OnChange = func(string) { opts.OnChange() }
	}
	fieldOpts.OnSubmit = opts.OnSubmit
	return theme.Field(c, p.themeStyle(p.PresetID), "", fieldOpts)
}

func craftedSearchField(c *ui.Context, p palette, query *string, label, placeholder string) ui.Element {
	return craftedSearchFieldFocus(c, p, query, label, placeholder, false)
}

func craftedSearchFieldFocus(c *ui.Context, p palette, query *string, label, placeholder string, autoFocus bool) ui.Element {
	if p.PresetID == PresetIDN4 {
		return legacyCraftedSearchFieldFocus(c, p, query, label, placeholder, autoFocus)
	}
	fieldOpts := theme.TextFieldOpts{
		Label:            tr(label),
		Placeholder:      tr(placeholder),
		IconSVG:          searchSVG,
		Height:           34,
		Radius:           8,
		PadLeft:          10,
		PadRight:         6,
		Gap:              7,
		AutoFocus:        autoFocus,
		Background:       p.InputBG,
		BorderColor:      p.ControlBorder,
		FocusBorderColor: p.AccentOnSurface,
		FocusGlow:        p.AccentGlow,
		IconSize:         15,
		IconColor:        p.TextMuted,
		IconFocusColor:   p.AccentOnSurface,
		PlaceholderColor: p.TextMuted,
		ReduceMotion:     reduceMotion12T(c),
		Value:            query,
	}
	if *query != "" {
		fieldOpts.Trailing = func(cc *ui.Context) {
			theme.Button(cc, p.themeStyle(p.PresetID), tr("Clear search"), theme.ButtonGhost, theme.ButtonOpts{
				Width:        22,
				Height:       22,
				Radius:       5,
				IconSVG:      closeSVG,
				IconSize:     13,
				IconOnly:     true,
				Foreground:   p.TextMuted,
				Tooltip:      tr("Clear search"),
				NoPadding:    true,
				CompactPress: true,
				ReduceMotion: reduceMotion12T(cc),
				NoHoverPose:  true,
			}, func() {
				*query = ""
			})
		}
	}
	return theme.Field(c, p.themeStyle(p.PresetID), "", fieldOpts)
}

func errorBanner(c *ui.Context, p palette, title, message string) {
	if p.PresetID == PresetIDN4 {
		legacyErrorBanner(c, p, title, message)
		return
	}
	st := p.themeStyle(p.PresetID)
	fg := st.Color(styles.ColorDanger)
	theme.Card(c, st, theme.CardDanger, theme.CardOpts{
		Row:        true,
		PadV:       10,
		PadH:       12,
		Gap:        8,
		Radius:     8,
		AlignStart: true,
	}, func() {
		ui.Icon(c, alertSVG).Size(15, 15).TextColor(fg)
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			if title != "" {
				tText(c, title).FontSize(12).FontWeight(600).TextColor(fg)
			}
			tText(c, message).FontSize(11.5).LineHeight(1.4).TextColor(fg)
		})
	})
}

func dangerButton(c *ui.Context, p palette, label string, icon *ui.SVG, disabled bool, onClick func()) ui.Element {
	if p.PresetID == PresetIDN4 {
		return legacyDangerButton(c, p, label, icon, disabled, onClick)
	}
	return theme.Button(c, p.themeStyle(p.PresetID), tr(label), theme.ButtonDanger, theme.ButtonOpts{
		Height:            34,
		PadX:              14,
		Radius:            8,
		FontSize:          12,
		IconSVG:           icon,
		IconSize:          14,
		Disabled:          disabled,
		NoHoverPose:       true,
		NoDisabledOpacity: true,
	}, onClick)
}

func filterChip(c *ui.Context, p palette, label string, active bool, onClick func()) ui.Element {
	if p.PresetID == PresetIDN4 {
		return legacyFilterChip(c, p, label, active, onClick)
	}
	fg := p.TextMuted
	border := p.Border
	if active {
		fg = p.AccentText
		border = p.AccentBorder
	}
	return theme.Button(c, p.themeStyle(p.PresetID), tr(label), theme.ButtonChip, theme.ButtonOpts{
		Height:            25,
		PadX:              10,
		Radius:            999,
		FontSize:          11,
		Foreground:        fg,
		HoverForeground:   p.Text,
		BorderColor:       border,
		BorderWidth:       1,
		Active:            active,
		NoHoverPose:       true,
		NoHoverSurface:    active,
		NoPressedSurface:  true,
		NoDisabledOpacity: true,
	}, onClick)
}

func compactToggleRow(c *ui.Context, p palette, title, subtitle string, on *bool, onToggle func(bool)) {
	compactToggleRowDisabled(c, p, title, subtitle, on, false, onToggle)
}

// togglePill renders the 12T switch pill shared by compact toggle rows.
func togglePill(c *ui.Context, p palette, on, disabled bool) {
	if p.PresetID == PresetIDN4 {
		legacyTogglePill(c, p, on, disabled)
		return
	}
	knobOff := p.CardBG
	if p.Dark {
		knobOff = p.TextMuted
	}
	theme.SwitchPill(c, p.themeStyle(p.PresetID), on, disabled, false, theme.SwitchPillOpts{
		OnBackground:  p.Accent,
		OnBorder:      p.AccentBorder,
		OffBackground: p.Border,
		OffBorder:     p.ControlBorder,
		KnobOn:        p.AccentText,
		KnobOff:       knobOff,
		NoKnobBorder:  true,
		DisabledAsOff: true,
		ReduceMotion:  reduceMotion12T(c),
	})
}

func (a *app) toastOverlay(c *ui.Context, p palette) {
	if p.PresetID == PresetIDN4 {
		a.legacyToastOverlay(c, p)
		return
	}
	if a.toastText == "" {
		return
	}
	bg := p.CardBG
	border := p.AccentBorder
	dot := p.AccentOnSurface
	switch a.toastTone {
	case badgeSuccess:
		bg = p.SuccessSoft
		border = p.SuccessBorder
		dot = p.Success
	case badgeDanger:
		bg = p.DangerSoft
		border = p.DangerBorder
		dot = p.Danger
	}
	theme.Toast(c, p.themeStyle(p.PresetID), a.toastText, theme.ToastOpts{
		Key:         "12t-toast:" + a.toastText,
		Top:         max(c.TitleBar().Height, float32(42)) + 10,
		MaxWidth:    420,
		PadV:        8,
		PadH:        14,
		Gap:         8,
		Radius:      10,
		NoSurface:   true,
		Background:  bg,
		BorderColor: border,
		BorderWidth: 1,
		ShadowY:     6,
		ShadowBlur:  18,
		ShadowColor: p.CardShadow,
		DotColor:    dot,
		DotRadius:   4,
		TextColor:   p.Text,
		FontSize:    12,
		FontWeight:  600,
	})
}
