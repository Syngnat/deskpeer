package styles

import "github.com/egoist/mygo/ui"

// FlatSurfaceStyle describes one flat-theme surface: a solid fill, an optional
// border, optional hover overrides and optional elevation. Flat themes never
// get gradients or chamfers from a token file; their depth comes from color
// steps and, where explicitly provided, a short shadow list.
type FlatSurfaceStyle struct {
	Background        ui.Color
	HoverBackground   ui.Color
	PressedBackground ui.Color
	Border            ui.Color
	HoverBorder       ui.Color
	PressedBorder     ui.Color
	BorderWidth       float32
	Shadows           []ShadowToken
}

// FlatThemeSpec is the data a flat preset supplies to the shared kit. Missing
// type-scale or spacing entries fall back to the 12T/minimal defaults.
type FlatThemeSpec struct {
	ID          string
	Dark        bool
	Colors      map[ColorRole]ui.Color
	FontSizes   map[TextRole]float32
	FontWeights map[TextRole]int
	Spacing     map[SpaceRole]float32
	Radii       map[RadiusRole]float32
	Surfaces    map[SurfaceRole]FlatSurfaceStyle
	Tones       map[Tone]TonePalette
}

type flatTheme struct {
	spec FlatThemeSpec
}

// NewFlatTheme returns a data-driven flat ThemeStyle for 12T and minimal.
func NewFlatTheme(spec FlatThemeSpec) ThemeStyle {
	return flatTheme{spec: spec}
}

func (f flatTheme) ID() string {
	if f.spec.ID != "" {
		return f.spec.ID
	}
	return "flat"
}

func (f flatTheme) Dark() bool { return f.spec.Dark }

func (f flatTheme) Color(role ColorRole) ui.Color { return f.spec.Colors[role] }

func (f flatTheme) FontSize(role TextRole) float32 {
	if v := f.spec.FontSizes[role]; v > 0 {
		return v
	}
	switch role {
	case TextRoleLabel:
		return TextSM
	case TextRoleCaption, TextRoleMono:
		return TextXS
	case TextRoleTitle:
		return TextMD
	}
	return TextBase
}

func (f flatTheme) FontWeight(role TextRole) int {
	if v := f.spec.FontWeights[role]; v > 0 {
		return v
	}
	switch role {
	case TextRoleLabel:
		return 500
	case TextRoleTitle:
		return 600
	}
	return 400
}

func (f flatTheme) Space(role SpaceRole) float32 {
	if v := f.spec.Spacing[role]; v > 0 {
		return v
	}
	switch role {
	case SpaceRoleXS:
		return SpaceS1
	case SpaceRoleMD:
		return SpaceS3
	case SpaceRoleLG:
		return SpaceS4
	case SpaceRoleXL:
		return SpaceS6
	}
	return SpaceS2
}

func (f flatTheme) Radius(role RadiusRole) float32 {
	if v := f.spec.Radii[role]; v > 0 {
		return v
	}
	switch role {
	case RadiusRoleXS:
		return RadiusXS
	case RadiusRoleMD:
		return RadiusMD
	case RadiusRoleLG:
		return RadiusLG
	case RadiusRoleXL:
		return RadiusXL
	case RadiusRolePill:
		return RadiusPill
	}
	return RadiusSM
}

func (f flatTheme) Tone(tone Tone) TonePalette {
	if tp, ok := f.spec.Tones[tone]; ok {
		return tp
	}
	switch tone {
	case ToneSuccess:
		return TonePalette{BG: f.Color(ColorSuccessSoft), Border: f.Color(ColorSuccess), FG: f.Color(ColorSuccess), Dot: f.Color(ColorSuccess)}
	case ToneWarning:
		return TonePalette{BG: f.Color(ColorWarningSoft), Border: f.Color(ColorWarning), FG: f.Color(ColorWarning), Dot: f.Color(ColorWarning)}
	case ToneDanger:
		return TonePalette{BG: f.Color(ColorDangerSoft), Border: f.Color(ColorDanger), FG: f.Color(ColorDanger), Dot: f.Color(ColorDanger)}
	case ToneAccent:
		return TonePalette{BG: f.Color(ColorAccentSoft), Border: f.Color(ColorAccentBorder), FG: f.Color(ColorTextPrimary), Dot: f.Color(ColorFocusRing)}
	}
	return TonePalette{BG: f.Color(ColorSurfaceAlt), Border: f.Color(ColorBorder), FG: f.Color(ColorTextSecondary), Dot: f.Color(ColorTextMuted)}
}

func (f flatTheme) ApplySurface(el ui.Element, role SurfaceRole, state SurfaceState) ui.Element {
	s, ok := f.spec.Surfaces[role]
	if !ok {
		return el
	}
	bg := s.Background
	border := s.Border
	if state.Pressed {
		if s.PressedBackground != (ui.Color{}) {
			bg = s.PressedBackground
		}
		if s.PressedBorder != (ui.Color{}) {
			border = s.PressedBorder
		}
	} else if state.Hovered {
		if s.HoverBackground != (ui.Color{}) {
			bg = s.HoverBackground
		}
		if s.HoverBorder != (ui.Color{}) {
			border = s.HoverBorder
		}
	}
	if bg != (ui.Color{}) {
		el = el.Background(bg)
	}
	// Keep layout BorderWidth invariant across focus changes so auto-sized buttons
	// never grow/shrink when focus enters or leaves (L-028). Paint-only FocusRingColor
	// renders the outer keyboard focus ring without shifting layout geometry.
	if s.BorderWidth > 0 && border != (ui.Color{}) {
		if state.Focused {
			border = f.Color(ColorFocusRing)
		}
		el = el.Border(s.BorderWidth, border)
	}
	if state.Focused {
		el = el.FocusRingColor(f.Color(ColorFocusRing))
	}
	return ApplyShadows(el, s.Shadows)
}
