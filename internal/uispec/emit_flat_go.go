package uispec

import (
	"bytes"
	"fmt"
	"go/format"
	"strings"
)

type flatColorBinding struct {
	key  string
	role string
}

type flatSurfaceBinding struct {
	key  string
	role string
}

// Keep the generated maps in a stable, readable order that mirrors the
// semantic roles declared in internal/ui/desktop/styles/theme.go.
var flatColorBindings = []flatColorBinding{
	{"canvasBg", "ColorCanvas"},
	{"surface", "ColorSurface"},
	{"surfaceAlt", "ColorSurfaceAlt"},
	{"surfaceHover", "ColorSurfaceHover"},
	{"border", "ColorBorder"},
	{"controlBorder", "ColorControlBorder"},
	{"textPrimary", "ColorTextPrimary"},
	{"textSecondary", "ColorTextSecondary"},
	{"textMuted", "ColorTextMuted"},
	{"textOnPrimary", "ColorTextOnPrimary"},
	{"accent", "ColorAccent"},
	{"accentSoft", "ColorAccentSoft"},
	{"accentBorder", "ColorAccentBorder"},
	{"accentText", "ColorAccentText"},
	{"danger", "ColorDanger"},
	{"dangerSoft", "ColorDangerSoft"},
	{"success", "ColorSuccess"},
	{"successSoft", "ColorSuccessSoft"},
	{"warning", "ColorWarning"},
	{"warningSoft", "ColorWarningSoft"},
	{"focusRingSolid", "ColorFocusRing"},
	{"divider", "ColorDivider"},
	{"stageBg", "ColorStageBG"},
	{"stageSurface", "ColorStageSurface"},
	{"stageBorder", "ColorStageBorder"},
	{"stageText", "ColorStageText"},
	{"stageMuted", "ColorStageMuted"},
	{"stageAccent", "ColorStageAccent"},
	{"stageAccentText", "ColorStageAccentText"},
	{"videoCanvasBg", "ColorVideoCanvas"},
	{"keycap", "ColorKeycap"},
	{"primaryFill", "ColorPrimaryFill"},
	{"switchKnobOff", "ColorSwitchKnob"},
}

var flatSurfaceBindings = []flatSurfaceBinding{
	{"primary", "RolePrimary"},
	{"keycap", "RoleKeycap"},
	{"secondary", "RoleSecondary"},
	{"ghost", "RoleGhost"},
	{"danger", "RoleDanger"},
	{"dangerSolid", "RoleDangerSolid"},
	{"card", "RoleCard"},
	{"hero", "RoleHero"},
	{"listRow", "RoleListRow"},
	{"groove", "RoleGroove"},
	{"thumb", "RoleThumb"},
	{"stage", "RoleStage"},
	{"modal", "RoleModal"},
}

var flatTextRoles = []struct {
	key    string
	role   string
	size   float32
	weight int
}{
	{"title", "TextRoleTitle", 20, 600},
	{"body", "TextRoleBody", 14, 400},
	{"label", "TextRoleLabel", 13, 500},
	{"caption", "TextRoleCaption", 12, 400},
	{"mono", "TextRoleMono", 12, 400},
}

var flatSpaceRoles = []struct{ key, role string }{
	{"xs", "SpaceRoleXS"},
	{"sm", "SpaceRoleSM"},
	{"md", "SpaceRoleMD"},
	{"lg", "SpaceRoleLG"},
	{"xl", "SpaceRoleXL"},
}

var flatRadiusRoles = []struct{ key, role string }{
	{"xs", "RadiusRoleXS"},
	{"sm", "RadiusRoleSM"},
	{"md", "RadiusRoleMD"},
	{"lg", "RadiusRoleLG"},
	{"xl", "RadiusRoleXL"},
	{"pill", "RadiusRolePill"},
}

// EmitDesktopGoFlatStyles emits one Go file with a ThemeStyle constructor for a
// flat preset (12T or minimal). N4 remains on the ceramic emitter, so both
// materials share the same component boundary without changing N4 output.
func EmitDesktopGoFlatStyles(s *StyleSpec) ([]byte, error) {
	ident := flatPresetIdent(s.PresetID)
	lower := lowerFirst(ident)

	var buf bytes.Buffer
	buf.WriteString(genBannerGo)
	buf.WriteString("package styles\n\n")
	buf.WriteString("import \"github.com/egoist/mygo/ui\"\n\n")

	fmt.Fprintf(&buf, "// %sTheme returns the %s flat theme.\n", ident, s.PresetID)
	fmt.Fprintf(&buf, "func %sTheme(dark, highContrast bool) ThemeStyle {\n", ident)
	fmt.Fprintf(&buf, "\tcolors := %sColors(false)\n\tsurfaces := %sSurfaces(false)\n", lower, lower)
	fmt.Fprintf(&buf, "\tif dark {\n\t\tcolors = %sColors(true)\n\t\tsurfaces = %sSurfaces(true)\n\t}\n", lower, lower)
	writeHighContrastOverrides(&buf, s)
	fmt.Fprintf(&buf, `	return NewFlatTheme(FlatThemeSpec{
		ID: %q,
		Dark: dark,
		Colors: colors,
		Surfaces: surfaces,
		FontSizes: %sFontSizes(),
		FontWeights: %sFontWeights(),
		Spacing: %sSpacing(),
		Radii: %sRadii(),
	})
}

`, s.PresetID, lower, lower, lower, lower)

	writeFlatColors(&buf, s, lower)
	writeFlatSurfaces(&buf, s, lower)
	writeFlatText(&buf, s, lower)
	writeFlatSpacing(&buf, s, lower)
	writeFlatRadii(&buf, s, lower)

	return format.Source(buf.Bytes())
}

func flatPresetIdent(presetID string) string {
	switch strings.ToLower(presetID) {
	case "12t":
		return "TwelveT"
	default:
		return exportIdent(presetID)
	}
}

func lowerFirst(s string) string {
	if s == "" {
		return ""
	}
	return strings.ToLower(s[:1]) + s[1:]
}

func writeHighContrastOverrides(buf *bytes.Buffer, s *StyleSpec) {
	hasLight, hasDark := false, false
	for _, b := range flatColorBindings {
		c, ok := s.Colors[b.key]
		if !ok {
			continue
		}
		hasLight = hasLight || c.HighContrastLight != ""
		hasDark = hasDark || c.HighContrastDark != ""
	}
	if !hasLight && !hasDark {
		return
	}
	buf.WriteString("\tif highContrast {\n")
	if hasDark {
		buf.WriteString("\t\tif dark {\n")
		for _, b := range flatColorBindings {
			if c, ok := s.Colors[b.key]; ok && c.HighContrastDark != "" {
				fmt.Fprintf(buf, "\t\t\tcolors[%s] = ui.Hex(%q)\n", b.role, c.HighContrastDark)
			}
		}
		buf.WriteString("\t\t}\n")
	}
	if hasLight {
		buf.WriteString("\t\tif !dark {\n")
		for _, b := range flatColorBindings {
			if c, ok := s.Colors[b.key]; ok && c.HighContrastLight != "" {
				fmt.Fprintf(buf, "\t\t\tcolors[%s] = ui.Hex(%q)\n", b.role, c.HighContrastLight)
			}
		}
		buf.WriteString("\t\t}\n")
	}
	buf.WriteString("\t}\n")
}

func writeFlatColors(buf *bytes.Buffer, s *StyleSpec, lower string) {
	fmt.Fprintf(buf, "func %sColors(dark bool) map[ColorRole]ui.Color {\n", lower)
	for _, dark := range []bool{true, false} {
		if dark {
			buf.WriteString("\tif dark {\n")
		}
		buf.WriteString("\t\treturn map[ColorRole]ui.Color{\n")
		for _, b := range flatColorBindings {
			c, ok := s.Colors[b.key]
			if !ok {
				continue
			}
			val := c.Light
			if dark {
				val = c.Dark
			}
			fmt.Fprintf(buf, "\t\t\t%s: ui.Hex(%q),\n", b.role, val)
		}
		buf.WriteString("\t\t}\n")
		if dark {
			buf.WriteString("\t}\n")
		}
	}
	buf.WriteString("}\n\n")
}

func writeFlatSurfaces(buf *bytes.Buffer, s *StyleSpec, lower string) {
	fmt.Fprintf(buf, "func %sSurfaces(dark bool) map[SurfaceRole]FlatSurfaceStyle {\n", lower)
	for _, dark := range []bool{true, false} {
		if dark {
			buf.WriteString("\tif dark {\n")
		}
		buf.WriteString("\t\treturn map[SurfaceRole]FlatSurfaceStyle{\n")
		for _, b := range flatSurfaceBindings {
			sf, ok := s.FlatSurfaces[b.key]
			if !ok {
				continue
			}
			c := sf.Light
			if dark {
				c = sf.Dark
			}
			fmt.Fprintf(buf, "\t\t\t%s: {", b.role)
			if c.Fill != "" {
				fmt.Fprintf(buf, "Background: ui.Hex(%q)", c.Fill)
			} else {
				buf.WriteString("Background: ui.Color{}")
			}
			if c.HoverFill != "" {
				fmt.Fprintf(buf, ", HoverBackground: ui.Hex(%q)", c.HoverFill)
			}
			if c.Border != "" {
				fmt.Fprintf(buf, ", Border: ui.Hex(%q)", c.Border)
			}
			if c.HoverBorder != "" {
				fmt.Fprintf(buf, ", HoverBorder: ui.Hex(%q)", c.HoverBorder)
			}
			if c.PressedFill != "" {
				fmt.Fprintf(buf, ", PressedBackground: ui.Hex(%q)", c.PressedFill)
			}
			if c.PressedBorder != "" {
				fmt.Fprintf(buf, ", PressedBorder: ui.Hex(%q)", c.PressedBorder)
			}
			if sf.BorderWidth > 0 {
				fmt.Fprintf(buf, ", BorderWidth: %v", sf.BorderWidth)
			}
			buf.WriteString("},\n")
		}
		buf.WriteString("\t\t}\n")
		if dark {
			buf.WriteString("\t}\n")
		}
	}
	buf.WriteString("}\n\n")
}

func writeFlatText(buf *bytes.Buffer, s *StyleSpec, lower string) {
	fmt.Fprintf(buf, "func %sFontSizes() map[TextRole]float32 {\n\treturn map[TextRole]float32{\n", lower)
	for _, tr := range flatTextRoles {
		size := tr.size
		if st, ok := s.Typography.Styles[tr.key]; ok && st.Size > 0 {
			size = st.Size
		}
		fmt.Fprintf(buf, "\t\t%s: %v,\n", tr.role, size)
	}
	buf.WriteString("\t}\n}\n\n")

	fmt.Fprintf(buf, "func %sFontWeights() map[TextRole]int {\n\treturn map[TextRole]int{\n", lower)
	for _, tr := range flatTextRoles {
		weight := tr.weight
		if st, ok := s.Typography.Styles[tr.key]; ok && st.Weight > 0 {
			weight = st.Weight
		}
		fmt.Fprintf(buf, "\t\t%s: %d,\n", tr.role, weight)
	}
	buf.WriteString("\t}\n}\n\n")
}

func writeFlatSpacing(buf *bytes.Buffer, s *StyleSpec, lower string) {
	fmt.Fprintf(buf, "func %sSpacing() map[SpaceRole]float32 {\n\treturn map[SpaceRole]float32{\n", lower)
	for _, r := range flatSpaceRoles {
		if v, ok := s.Spacing[r.key]; ok {
			fmt.Fprintf(buf, "\t\t%s: %v,\n", r.role, v)
		}
	}
	buf.WriteString("\t}\n}\n\n")
}

func writeFlatRadii(buf *bytes.Buffer, s *StyleSpec, lower string) {
	fmt.Fprintf(buf, "func %sRadii() map[RadiusRole]float32 {\n\treturn map[RadiusRole]float32{\n", lower)
	for _, r := range flatRadiusRoles {
		if v, ok := s.Radii[r.key]; ok {
			fmt.Fprintf(buf, "\t\t%s: %v,\n", r.role, v)
		}
	}
	buf.WriteString("\t}\n}\n")
}
