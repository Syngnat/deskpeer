package styles

import "github.com/egoist/mygo/ui"

// n4Theme adapts the generated N4 tokens to ThemeStyle. It delegates surface
// painting to the existing ApplySurface so N4 rendering stays byte-identical
// while shared components move onto semantic roles.
type n4Theme struct {
	tok Tokens
}

// N4Theme returns the ceramic/neumorphic ThemeStyle for the given tokens.
func N4Theme(tok Tokens) ThemeStyle {
	return n4Theme{tok: tok}
}

func (t n4Theme) ID() string { return PresetID }

func (t n4Theme) Dark() bool { return t.tok.Dark }

func (t n4Theme) Color(role ColorRole) ui.Color {
	switch role {
	case ColorCanvas:
		return t.tok.ColorCanvasBG
	case ColorSurface:
		return t.tok.SurfaceRaisedCard.To
	case ColorSurfaceAlt:
		return t.tok.SurfaceListRowIdle.From
	case ColorSurfaceHover:
		return t.tok.SurfaceKeycapLight.To
	case ColorBorder:
		return t.tok.ColorDivider
	case ColorControlBorder:
		return t.tok.ColorDivider
	case ColorTextPrimary:
		return t.tok.ColorTextPrimary
	case ColorTextSecondary:
		return t.tok.ColorTextSecondary
	case ColorTextMuted:
		return t.tok.ColorTextMuted
	case ColorTextOnPrimary:
		return t.tok.ColorTextOnPrimary
	case ColorAccent:
		return t.tok.SurfacePrimaryObsidian.From
	case ColorAccentSoft:
		return t.tok.SurfaceActiveThumb.From
	case ColorAccentBorder:
		return t.tok.ColorFocusRingSolid
	case ColorAccentText:
		return t.tok.ColorTextOnPrimary
	case ColorDanger:
		return t.tok.ColorDanger
	case ColorDangerSoft:
		return t.tok.ColorDangerSoft
	case ColorSuccess:
		return t.tok.ColorSuccess
	case ColorSuccessSoft:
		return t.tok.ColorSuccessSoft
	case ColorWarning:
		return t.tok.ColorWarning
	case ColorWarningSoft:
		return t.tok.ColorWarningSoft
	case ColorFocusRing:
		return t.tok.ColorFocusRingSolid
	case ColorDivider:
		return t.tok.ColorDivider
	case ColorStageBG:
		return t.tok.ColorStageBG
	case ColorStageSurface:
		return t.tok.ColorStageSurface
	case ColorStageBorder:
		return t.tok.ColorStageBorder
	case ColorStageText:
		return t.tok.ColorStageText
	case ColorStageMuted:
		return t.tok.ColorStageMuted
	case ColorStageAccent:
		return t.tok.ColorStageAccent
	case ColorStageAccentText:
		return t.tok.ColorStageText
	case ColorVideoCanvas:
		return t.tok.ColorStageBG
	case ColorKeycap:
		return t.tok.SurfaceKeycapLight.To
	case ColorPrimaryFill:
		return t.tok.SurfacePrimaryObsidian.From
	case ColorSwitchKnob:
		if t.tok.Dark {
			return t.tok.ColorTextMuted
		}
		return t.tok.SurfaceActiveThumb.From
	}
	return ui.Color{}
}

func (t n4Theme) FontSize(role TextRole) float32 {
	switch role {
	case TextRoleLabel:
		return TextSM
	case TextRoleCaption:
		return TextXS
	case TextRoleTitle:
		return TextMD
	case TextRoleMono:
		return TextXS
	}
	return TextBase
}

func (t n4Theme) FontWeight(role TextRole) int {
	switch role {
	case TextRoleLabel:
		return 500
	case TextRoleTitle:
		return 600
	}
	return 400
}

func (t n4Theme) Space(role SpaceRole) float32 {
	switch role {
	case SpaceRoleXS:
		return SpaceS1
	case SpaceRoleSM:
		return SpaceS2
	case SpaceRoleMD:
		return SpaceS3
	case SpaceRoleLG:
		return SpaceS4
	case SpaceRoleXL:
		return SpaceS6
	}
	return SpaceS2
}

func (t n4Theme) Radius(role RadiusRole) float32 {
	switch role {
	case RadiusRoleXS:
		return RadiusXS
	case RadiusRoleSM:
		return RadiusSM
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

func (t n4Theme) Tone(tone Tone) TonePalette { return ResolveTone(t.tok, tone) }

func (t n4Theme) ApplySurface(el ui.Element, role SurfaceRole, state SurfaceState) ui.Element {
	switch role {
	case RolePrimary:
		return ApplySurface(el, t.tok, SurfacePrimary, state.Hovered, state.Focused)
	case RoleKeycap, RoleSecondary:
		return ApplySurface(el, t.tok, SurfaceKeycap, state.Hovered, state.Focused)
	case RoleDanger:
		tp := ResolveTone(t.tok, ToneDanger)
		if state.Focused {
			return el.Background(tp.BG).Border(1, t.tok.ColorFocusRingSolid).FocusRingColor(t.tok.ColorFocusRingSolid)
		}
		return el.Background(tp.BG).Border(1, tp.Border)
	case RoleDangerSolid:
		tp := ResolveTone(t.tok, ToneDanger)
		if state.Focused {
			return el.Background(t.tok.ColorDanger).Border(1, t.tok.ColorFocusRingSolid).FocusRingColor(t.tok.ColorFocusRingSolid)
		}
		return el.Background(t.tok.ColorDanger).Border(1, tp.Border)
	case RoleCard:
		return ApplySurface(el, t.tok, SurfaceRaised, state.Hovered, state.Focused)
	case RoleHero:
		return ApplySurface(el, t.tok, SurfaceHero, state.Hovered, state.Focused)
	case RoleListRow:
		if state.Selected && !state.Focused {
			// Keep border width fixed at 1px when selected so toggling rows
			// never shifts sibling vertical geometry (L-028).
			return ApplyShadows(
				el.Background(t.tok.SurfaceActiveThumb.From).Border(1, t.tok.ColorFocusRingSolid),
				t.tok.ShadowThumbElevation,
			)
		}
		kind := SurfaceListRow
		if state.Selected {
			kind = SurfaceThumb
		}
		return ApplySurface(el, t.tok, kind, state.Hovered, state.Focused)
	case RoleGroove:
		return ApplySurface(el, t.tok, SurfaceGroove, state.Hovered, state.Focused)
	case RoleThumb:
		return ApplySurface(el, t.tok, SurfaceThumb, state.Hovered, state.Focused)
	case RoleStage:
		return ApplySurface(el, t.tok, SurfaceStage, false, state.Focused)
	case RoleModal:
		return ApplySurface(el, t.tok, SurfaceModal, false, state.Focused)
	case RoleGhost:
		return el
	}
	return el
}
