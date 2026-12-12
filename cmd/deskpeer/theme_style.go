package main

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// themeStyle adapts the legacy 12T/minimal palette to the shared ThemeStyle
// contract so leaf components can move to kit/theme without a preset branch.
func (p palette) themeStyle(presetID string) styles.ThemeStyle {
	return styles.NewFlatTheme(styles.FlatThemeSpec{
		ID:   presetID,
		Dark: p.Dark,
		Colors: map[styles.ColorRole]ui.Color{
			styles.ColorCanvas:          p.OpaqueBG,
			styles.ColorSurface:         p.CardBG,
			styles.ColorSurfaceAlt:      p.SurfaceSubtle,
			styles.ColorSurfaceHover:    p.SurfaceHover,
			styles.ColorBorder:          p.Border,
			styles.ColorControlBorder:   p.ControlBorder,
			styles.ColorTextPrimary:     p.Text,
			styles.ColorTextSecondary:   p.TextMuted,
			styles.ColorTextMuted:       p.TextMuted,
			styles.ColorTextOnPrimary:   p.AccentText,
			styles.ColorAccent:          p.Accent,
			styles.ColorAccentSoft:      p.AccentSoft,
			styles.ColorAccentBorder:    p.AccentBorder,
			styles.ColorAccentText:      p.AccentText,
			styles.ColorDanger:          p.Danger,
			styles.ColorDangerSoft:      p.DangerSoft,
			styles.ColorSuccess:         p.Success,
			styles.ColorSuccessSoft:     p.SuccessSoft,
			styles.ColorWarning:         p.Warning,
			styles.ColorWarningSoft:     p.WarningSoft,
			styles.ColorFocusRing:       p.AccentOnSurface,
			styles.ColorDivider:         p.Border,
			styles.ColorStageBG:         p.StageBG,
			styles.ColorStageSurface:    p.CardBG,
			styles.ColorStageBorder:     p.Border,
			styles.ColorStageText:       p.Text,
			styles.ColorStageMuted:      p.TextMuted,
			styles.ColorStageAccent:     p.Accent,
			styles.ColorStageAccentText: p.AccentText,
			styles.ColorVideoCanvas:     p.StageBG,
			styles.ColorKeycap:          p.FlatButtonBG,
			styles.ColorPrimaryFill:     p.Accent,
			styles.ColorSwitchKnob:      p.CardBG,
		},
		FontSizes: map[styles.TextRole]float32{
			styles.TextRoleTitle:   16,
			styles.TextRoleBody:    13,
			styles.TextRoleLabel:   12,
			styles.TextRoleCaption: 11,
			styles.TextRoleMono:    12,
		},
		FontWeights: map[styles.TextRole]int{
			styles.TextRoleTitle:   600,
			styles.TextRoleBody:    400,
			styles.TextRoleLabel:   500,
			styles.TextRoleCaption: 400,
			styles.TextRoleMono:    400,
		},
		Spacing: map[styles.SpaceRole]float32{
			styles.SpaceRoleXS: 4,
			styles.SpaceRoleSM: 8,
			styles.SpaceRoleMD: 12,
			styles.SpaceRoleLG: 16,
			styles.SpaceRoleXL: 24,
		},
		Radii: map[styles.RadiusRole]float32{
			styles.RadiusRoleXS:   6,
			styles.RadiusRoleSM:   8,
			styles.RadiusRoleMD:   10,
			styles.RadiusRoleLG:   12,
			styles.RadiusRoleXL:   16,
			styles.RadiusRolePill: 999,
		},
		Surfaces: p.themeSurfaces(),
		Tones:    p.themeTones(),
	})
}

func (p palette) themeSurfaces() map[styles.SurfaceRole]styles.FlatSurfaceStyle {
	cardShadow := []styles.ShadowToken{{Y: 1, Blur: 3, Color: p.CardShadow}}
	if p.Dark {
		cardShadow = append(cardShadow, styles.ShadowToken{Inset: true, Y: 1, Color: ui.RGBA(255, 255, 255, 0.05)})
	} else {
		cardShadow = append(cardShadow, styles.ShadowToken{Inset: true, Y: 1, Color: ui.RGBA(255, 255, 255, 0.35)})
	}
	return map[styles.SurfaceRole]styles.FlatSurfaceStyle{
		styles.RolePrimary: {
			Background:        p.Accent,
			HoverBackground:   p.AccentHover,
			PressedBackground: p.AccentPressed,
			Border:            p.Accent,
		},
		styles.RoleKeycap: {
			Background:        p.FlatButtonBG,
			HoverBackground:   p.FlatButtonHoverBG,
			PressedBackground: p.SurfacePressed,
			Border:            p.Border,
			BorderWidth:       1,
		},
		styles.RoleSecondary: {
			Background:        p.secondaryButtonBG(),
			HoverBackground:   p.FlatButtonHoverBG,
			PressedBackground: p.SurfacePressed,
			Border:            p.Border,
			BorderWidth:       1,
		},
		styles.RoleGhost: {
			HoverBackground:   p.FlatNavHoverBG,
			PressedBackground: p.SurfacePressed,
		},
		styles.RoleDanger: {
			Background:  p.DangerSoft,
			Border:      p.DangerBorder,
			BorderWidth: 1,
		},
		styles.RoleDangerSolid: {
			Background:  p.Danger,
			Border:      p.DangerBorder,
			BorderWidth: 1,
		},
		styles.RoleCard: {
			Background:  p.CardBG,
			Border:      p.Border,
			BorderWidth: 1,
			Shadows:     cardShadow,
		},
		styles.RoleHero: {
			Background:  p.CardBG,
			Border:      p.Border,
			BorderWidth: 1,
			Shadows:     cardShadow,
		},
		styles.RoleListRow: {
			Background:      p.CardBG,
			HoverBackground: p.SurfaceHover,
			Border:          p.Border,
			BorderWidth:     1,
		},
		styles.RoleGroove: {
			Background:  p.SurfaceSubtle,
			Border:      p.Border,
			BorderWidth: 1,
		},
		styles.RoleThumb: {
			Background:  p.FlatThumbBG,
			Border:      p.Border,
			BorderWidth: 1,
		},
		styles.RoleStage: {
			Background:  p.StageBG,
			Border:      p.Border,
			BorderWidth: 1,
		},
		styles.RoleModal: {
			Background:  p.CardBG,
			Border:      p.Border,
			BorderWidth: 1,
			Shadows:     cardShadow,
		},
	}
}

func (p palette) secondaryButtonBG() ui.Color {
	if !p.Dark {
		return p.CardBG
	}
	return p.FlatButtonBG
}

func (p palette) themeTones() map[styles.Tone]styles.TonePalette {
	return map[styles.Tone]styles.TonePalette{
		styles.ToneNeutral: {BG: p.NeutralBadgeBG, Border: p.NeutralBadgeBorder, FG: p.TextMuted, Dot: p.TextMuted},
		styles.ToneSuccess: {BG: p.SuccessSoft, Border: p.SuccessBorder, FG: p.Success, Dot: p.Success},
		styles.ToneWarning: {BG: p.WarningSoft, Border: p.WarningBorder, FG: p.Warning, Dot: p.Warning},
		styles.ToneDanger:  {BG: p.DangerSoft, Border: p.DangerBorder, FG: p.Danger, Dot: p.Danger},
		styles.ToneAccent:  {BG: p.AccentSoft, Border: p.AccentSoftBorder, FG: p.AccentOnSurface, Dot: p.AccentOnSurface},
	}
}

// currentThemeStyle resolves the active preset to one semantic theme instance.
// N4 keeps its ceramic renderer; 12T/minimal use the palette adapter above.
func (a *app) currentThemeStyle(c *ui.Context, mica bool) styles.ThemeStyle {
	preset := ResolveThemePreset(a.accountPrefs.ThemePreset)
	if preset.ID == PresetIDN4 {
		dark := a.appearance == appearanceDark
		if a.appearance == appearanceSystem {
			if base := c.Theme(); base != nil {
				dark = base.Dark
			}
		}
		return styles.N4Theme(styles.Resolve(dark, c.Preferences().HighContrast))
	}
	p := a.resolvePalette(c, mica)
	return p.themeStyle(preset.ID)
}
