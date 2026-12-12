package repoguard

import (
	"path/filepath"
	"testing"

	"syngnat.top/deskpeer/internal/uispec"
)

func TestUISpecPresetParity(t *testing.T) {
	bundle, err := uispec.LoadAndValidate(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("LoadAndValidate: %v", err)
	}
	colors := []string{
		"canvasBg", "surface", "surfaceAlt", "surfaceHover", "border", "controlBorder",
		"textPrimary", "textSecondary", "textMuted", "textOnPrimary",
		"accent", "accentSoft", "accentBorder", "accentText",
		"danger", "dangerSoft", "success", "successSoft", "warning", "warningSoft",
		"focusRingSolid", "divider", "stageBg", "stageSurface", "stageBorder", "stageText",
		"stageMuted", "stageAccent", "stageAccentText", "videoCanvasBg", "keycap", "primaryFill",
		"switchKnobOff",
	}
	surfaces := []string{
		"primary", "keycap", "danger", "dangerSolid", "card", "hero",
		"listRow", "groove", "thumb", "stage", "modal",
	}
	textRoles := []string{"title", "body", "label", "caption", "mono"}
	spacing := []string{"xs", "sm", "md", "lg", "xl"}
	radii := []string{"xs", "sm", "md", "lg", "xl", "pill"}

	for _, spec := range bundle.Flat {
		for _, key := range colors {
			if _, ok := spec.Colors[key]; !ok {
				t.Errorf("%s: missing colors.%s", spec.PresetID, key)
			}
		}
		for _, key := range surfaces {
			if _, ok := spec.FlatSurfaces[key]; !ok {
				t.Errorf("%s: missing flatSurfaces.%s", spec.PresetID, key)
			}
		}
		for _, key := range textRoles {
			if _, ok := spec.Typography.Styles[key]; !ok {
				t.Errorf("%s: missing typography.styles.%s", spec.PresetID, key)
			}
		}
		for _, key := range spacing {
			if _, ok := spec.Spacing[key]; !ok {
				t.Errorf("%s: missing spacing.%s", spec.PresetID, key)
			}
		}
		for _, key := range radii {
			if _, ok := spec.Radii[key]; !ok {
				t.Errorf("%s: missing radii.%s", spec.PresetID, key)
			}
		}
	}

	for _, key := range []string{"canvasBg", "textPrimary", "textMuted", "danger", "success", "warning", "focusRingSolid", "divider"} {
		if _, ok := bundle.Styles.Colors[key]; !ok {
			t.Errorf("n4: missing colors.%s", key)
		}
	}
}
