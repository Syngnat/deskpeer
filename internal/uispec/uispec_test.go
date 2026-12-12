package uispec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadAndEmitAllTargets(t *testing.T) {
	root := filepath.Join("..", "..")
	bundle, err := LoadAndValidate(root)
	if err != nil {
		t.Fatalf("LoadAndValidate failed: %v", err)
	}
	if bundle.Styles.PresetID != "n4" {
		t.Fatalf("PresetID = %q, want n4", bundle.Styles.PresetID)
	}
	if len(bundle.Flat) != 2 || bundle.Flat[0].PresetID != "12t" || bundle.Flat[1].PresetID != "minimal" {
		t.Fatalf("flat presets = %v, want 12t + minimal", bundle.Flat)
	}

	arts, err := BuildArtifacts(bundle, TargetAll)
	if err != nil {
		t.Fatalf("BuildArtifacts(TargetAll) failed: %v", err)
	}
	if len(arts) != 12 {
		t.Fatalf("got %d artifacts, want 12 (Go + Android + iOS N4 styles/motion, 2 flat Go, 2 flat Kotlin, 2 flat Swift)", len(arts))
	}

	var sawIdleField, sawFlat12T, sawFlatMinimal, sawKotlinStyles, sawKotlinDock, sawSwiftStyles, sawSwiftDock bool
	var sawKotlinFlat, sawSwiftFlat bool
	for _, a := range arts {
		txt := string(a.Content)
		if strings.HasSuffix(a.RelPath, "tokens_gen.go") && strings.Contains(txt, "SurfaceListRowIdle") {
			sawIdleField = true
		}
		if strings.HasSuffix(a.RelPath, "tokens_12t_gen.go") {
			for _, sym := range []string{"func TwelveTTheme", "ColorCanvas", "RoleCard", "highContrast"} {
				if !strings.Contains(txt, sym) {
					t.Fatalf("tokens_12t_gen.go missing %q", sym)
				}
			}
			sawFlat12T = true
		}
		if strings.HasSuffix(a.RelPath, "tokens_minimal_gen.go") {
			for _, sym := range []string{"func MinimalTheme", "ColorPrimaryFill", "RoleStage"} {
				if !strings.Contains(txt, sym) {
					t.Fatalf("tokens_minimal_gen.go missing %q", sym)
				}
			}
			sawFlatMinimal = true
		}
		if strings.HasSuffix(a.RelPath, "TwelveTTokensGen.kt") || strings.HasSuffix(a.RelPath, "MinimalTokensGen.kt") {
			for _, sym := range []string{"package top.syngnat.deskpeer.ui.design.tokens", "LightCanvasBg", "SurfaceCardLightFill", "TextBodyWeight"} {
				if !strings.Contains(txt, sym) {
					t.Fatalf("%s missing %q", a.RelPath, sym)
				}
			}
			sawKotlinFlat = true
		}
		if strings.HasSuffix(a.RelPath, "TwelveTTokensGen.swift") || strings.HasSuffix(a.RelPath, "MinimalTokensGen.swift") {
			for _, sym := range []string{"enum ", "lightCanvasBg", "surfaceCardLightFill", "textBodyWeight"} {
				if !strings.Contains(txt, sym) {
					t.Fatalf("%s missing %q", a.RelPath, sym)
				}
			}
			sawSwiftFlat = true
		}
		if strings.HasSuffix(a.RelPath, "N4TokensGen.kt") {
			for _, sym := range []string{"HighContrastLightTextPrimary", "SurfaceHeroCardLightStart", "ChamferFocusRingWidth", "BrandGinkgoLightRight"} {
				if !strings.Contains(txt, sym) {
					t.Fatalf("N4TokensGen.kt missing %q", sym)
				}
			}
			sawKotlinStyles = true
		}
		if strings.HasSuffix(a.RelPath, "N4MotionTokensGen.kt") && strings.Contains(txt, "DOCK_SNAP_STIFFNESS") {
			for _, sym := range []string{"SOFT_STIFFNESS", "SIDE_SHEET_STIFFNESS", "VIRTUAL_MOUSE_PAD_DRAG_SNAP_MS"} {
				if !strings.Contains(txt, sym) {
					t.Fatalf("N4MotionTokensGen.kt missing %q", sym)
				}
			}
			sawKotlinDock = true
			if strings.Contains(txt, "CAROUSEL_") {
				t.Fatal("Android motion tokens must stay decoupled from desktop carousel constants")
			}
		}
		if strings.HasSuffix(a.RelPath, "N4TokensGen.swift") {
			for _, sym := range []string{"textBase", "highContrastLightTextPrimary", "surfaceHeroCardLightStart", "chamferFocusRingWidth", "brandGinkgoLightRight"} {
				if !strings.Contains(txt, sym) {
					t.Fatalf("N4TokensGen.swift missing %q", sym)
				}
			}
			sawSwiftStyles = true
		}
		if strings.HasSuffix(a.RelPath, "N4MotionTokensGen.swift") && strings.Contains(txt, "dockSnapStiffness") {
			for _, sym := range []string{"snappyStiffness", "softStiffness", "sideSheetStiffness", "virtualMousePadDragSnapSeconds"} {
				if !strings.Contains(txt, sym) {
					t.Fatalf("N4MotionTokensGen.swift missing %q", sym)
				}
			}
			sawSwiftDock = true
		}
	}
	if !sawIdleField || !sawFlat12T || !sawFlatMinimal || !sawKotlinStyles || !sawKotlinDock || !sawSwiftStyles || !sawSwiftDock || !sawKotlinFlat || !sawSwiftFlat {
		t.Fatalf("missing expected platform symbols: goIdle=%v flat12t=%v flatMinimal=%v ktStyles=%v ktDock=%v swiftStyles=%v swiftDock=%v ktFlat=%v swiftFlat=%v",
			sawIdleField, sawFlat12T, sawFlatMinimal, sawKotlinStyles, sawKotlinDock, sawSwiftStyles, sawSwiftDock, sawKotlinFlat, sawSwiftFlat)
	}
}

func TestFlatPresetsCoverSemanticRoles(t *testing.T) {
	bundle, err := LoadAndValidate(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("LoadAndValidate failed: %v", err)
	}
	for _, s := range bundle.Flat {
		for _, b := range flatColorBindings {
			if _, ok := s.Colors[b.key]; !ok {
				t.Errorf("%s missing colors.%s", s.PresetID, b.key)
			}
		}
		for _, b := range flatSurfaceBindings {
			if _, ok := s.FlatSurfaces[b.key]; !ok {
				t.Errorf("%s missing flatSurfaces.%s", s.PresetID, b.key)
			}
		}
	}
}

func TestStrictRejectsUnknownFieldOrBadHex(t *testing.T) {
	tmp := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tmp, "ui-spec", "styles"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(tmp, "ui-spec", "motion"), 0o755); err != nil {
		t.Fatal(err)
	}
	badJSON := `{"schemaVersion":1,"presetId":"n4","unknownExtraKey":true}`
	if err := os.WriteFile(filepath.Join(tmp, "ui-spec", "styles", "n4-tokens.json"), []byte(badJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadAndValidate(tmp); err == nil {
		t.Fatal("expected strict JSON decoder to reject unknownExtraKey")
	}
}
