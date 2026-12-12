package uispec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var hexColorRe = regexp.MustCompile(`^#([0-9A-Fa-f]{6}|[0-9A-Fa-f]{8})$`)

type Bundle struct {
	Styles StyleSpec
	Flat   []StyleSpec
	Motion MotionSpec
}

type StyleSpec struct {
	SchemaVersion int                      `json:"schemaVersion"`
	PresetID      string                   `json:"presetId"`
	NameZH        string                   `json:"nameZh"`
	NameEN        string                   `json:"nameEn"`
	Material      string                   `json:"material,omitempty"`
	Colors        map[string]ThemedColor   `json:"colors"`
	Surfaces      map[string]SurfaceGrad   `json:"surfaces,omitempty"`
	FlatSurfaces  map[string]FlatSurface   `json:"flatSurfaces,omitempty"`
	Chamfers      map[string]ChamferGrad   `json:"chamfers,omitempty"`
	Shadows       map[string][]ShadowLayer `json:"shadows,omitempty"`
	Radii         map[string]float32       `json:"radii"`
	Spacing       map[string]float32       `json:"spacing"`
	Typography    TypographySpec           `json:"typography"`
	BrandGinkgo   BrandGinkgoSpec          `json:"brandGinkgo,omitempty"`
}

type FlatSurface struct {
	Light       FlatSurfaceColors `json:"light"`
	Dark        FlatSurfaceColors `json:"dark"`
	BorderWidth float32           `json:"borderWidth,omitempty"`
	Radius      string            `json:"radius,omitempty"`
}

type FlatSurfaceColors struct {
	Fill          string `json:"fill"`
	Border        string `json:"border"`
	Content       string `json:"content,omitempty"`
	HoverFill     string `json:"hoverFill,omitempty"`
	HoverBorder   string `json:"hoverBorder,omitempty"`
	PressedFill   string `json:"pressedFill,omitempty"`
	PressedBorder string `json:"pressedBorder,omitempty"`
}

type ThemedColor struct {
	Light             string `json:"light"`
	Dark              string `json:"dark"`
	HighContrastLight string `json:"highContrastLight,omitempty"`
	HighContrastDark  string `json:"highContrastDark,omitempty"`
}

type SurfaceGrad struct {
	Angle float32   `json:"angle"`
	Light [2]string `json:"light"`
	Dark  [2]string `json:"dark"`
}

type ChamferStop struct {
	Color string  `json:"color"`
	At    float32 `json:"at"`
}

type ChamferGrad struct {
	Width float32       `json:"width"`
	Angle float32       `json:"angle"`
	Light []ChamferStop `json:"light"`
	Dark  []ChamferStop `json:"dark"`
}

type ShadowLayer struct {
	Inset  bool    `json:"inset"`
	X      float32 `json:"x"`
	Y      float32 `json:"y"`
	Blur   float32 `json:"blur"`
	Spread float32 `json:"spread"`
	Light  string  `json:"light"`
	Dark   string  `json:"dark"`
}

type TypographySpec struct {
	SansFamily string                   `json:"sansFamily"`
	MonoFamily string                   `json:"monoFamily"`
	Sizes      map[string]float32       `json:"sizes,omitempty"`
	Styles     map[string]TextStyleSpec `json:"styles,omitempty"`
}

type TextStyleSpec struct {
	Size       float32 `json:"size"`
	Weight     int     `json:"weight"`
	LineHeight float32 `json:"lineHeight,omitempty"`
}

type BrandGinkgoSpec struct {
	ViewBoxSize          int     `json:"viewBoxSize"`
	RightLobePath        string  `json:"rightLobePath"`
	LeftLobePath         string  `json:"leftLobePath"`
	StemX                float32 `json:"stemX"`
	StemY                float32 `json:"stemY"`
	StemWidth            float32 `json:"stemWidth"`
	StemHeight           float32 `json:"stemHeight"`
	StemRadius           float32 `json:"stemRadius"`
	LightKeycapRightFill string  `json:"lightKeycapRightFill"`
	LightKeycapLeftFill  string  `json:"lightKeycapLeftFill"`
	LightKeycapStemFill  string  `json:"lightKeycapStemFill"`
	DarkKeycapRightFill  string  `json:"darkKeycapRightFill"`
	DarkKeycapLeftFill   string  `json:"darkKeycapLeftFill"`
	DarkKeycapStemFill   string  `json:"darkKeycapStemFill"`
}

func LoadAndValidate(repoRoot string) (*Bundle, error) {
	styleDir := filepath.Join(repoRoot, "ui-spec", "styles")
	motionPath := filepath.Join(repoRoot, "ui-spec", "motion", "motion-tokens.json")

	entries, err := os.ReadDir(styleDir)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", styleDir, err)
	}
	var bundle Bundle
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, "-tokens.json") {
			continue
		}
		var spec StyleSpec
		if err := decodeStrictJSON(filepath.Join(styleDir, name), &spec); err != nil {
			return nil, err
		}
		if err := validateStyles(&spec); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if spec.Material == "ceramic" {
			if bundle.Styles.PresetID != "" {
				return nil, fmt.Errorf("%s: multiple ceramic presets", name)
			}
			bundle.Styles = spec
			continue
		}
		bundle.Flat = append(bundle.Flat, spec)
	}
	if bundle.Styles.PresetID == "" {
		return nil, fmt.Errorf("no ceramic n4 preset found in %s", styleDir)
	}
	slices.SortFunc(bundle.Flat, func(a, b StyleSpec) int {
		return strings.Compare(a.PresetID, b.PresetID)
	})

	var motion MotionSpec
	if err := decodeStrictJSON(motionPath, &motion); err != nil {
		return nil, err
	}
	if err := validateMotion(&motion); err != nil {
		return nil, fmt.Errorf("motion-tokens.json: %w", err)
	}
	bundle.Motion = motion
	return &bundle, nil
}

func decodeStrictJSON(path string, dst any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("decode %s: %w", path, err)
	}
	if dec.More() {
		return fmt.Errorf("decode %s: unexpected trailing JSON data", path)
	}
	return nil
}

func checkHex(ctx, val string) error {
	if !hexColorRe.MatchString(val) {
		return fmt.Errorf("%s invalid hex color %q", ctx, val)
	}
	return nil
}

func validateStyles(s *StyleSpec) error {
	if s.SchemaVersion != 1 && s.SchemaVersion != 2 {
		return fmt.Errorf("unsupported schemaVersion=%d", s.SchemaVersion)
	}
	if s.PresetID == "" {
		return fmt.Errorf("empty presetId")
	}
	if s.Material == "" {
		s.Material = "ceramic"
	}
	if s.Material != "ceramic" && s.Material != "flat" {
		return fmt.Errorf("unknown material %q", s.Material)
	}
	if len(s.Colors) == 0 {
		return fmt.Errorf("colors must be non-empty")
	}
	for k, c := range s.Colors {
		if err := checkHex("colors."+k+".light", c.Light); err != nil {
			return err
		}
		if err := checkHex("colors."+k+".dark", c.Dark); err != nil {
			return err
		}
		if c.HighContrastLight != "" {
			if err := checkHex("colors."+k+".highContrastLight", c.HighContrastLight); err != nil {
				return err
			}
		}
		if c.HighContrastDark != "" {
			if err := checkHex("colors."+k+".highContrastDark", c.HighContrastDark); err != nil {
				return err
			}
		}
	}
	if err := validateTypography(s); err != nil {
		return err
	}
	if s.Material == "flat" {
		return validateFlatStyles(s)
	}
	if len(s.Surfaces) == 0 || len(s.Chamfers) == 0 {
		return fmt.Errorf("surfaces and chamfers must be non-empty")
	}
	for k, sf := range s.Surfaces {
		for i := range 2 {
			if err := checkHex(fmt.Sprintf("surfaces.%s.light[%d]", k, i), sf.Light[i]); err != nil {
				return err
			}
			if err := checkHex(fmt.Sprintf("surfaces.%s.dark[%d]", k, i), sf.Dark[i]); err != nil {
				return err
			}
		}
	}
	for k, ch := range s.Chamfers {
		if ch.Width <= 0 || len(ch.Light) < 2 || len(ch.Light) != len(ch.Dark) {
			return fmt.Errorf("chamfers.%s invalid width or stop count", k)
		}
		for side, stops := range map[string][]ChamferStop{"light": ch.Light, "dark": ch.Dark} {
			prev := float32(-1)
			for i, st := range stops {
				if err := checkHex(fmt.Sprintf("chamfers.%s.%s[%d]", k, side, i), st.Color); err != nil {
					return err
				}
				if st.At < 0 || st.At > 1 || st.At <= prev {
					return fmt.Errorf("chamfers.%s.%s[%d] non-increasing stop %v", k, side, i, st.At)
				}
				prev = st.At
			}
		}
	}
	for k, layers := range s.Shadows {
		if len(layers) == 0 {
			return fmt.Errorf("shadows.%s must have at least one layer", k)
		}
		for i, l := range layers {
			if err := checkHex(fmt.Sprintf("shadows.%s[%d].light", k, i), l.Light); err != nil {
				return err
			}
			if err := checkHex(fmt.Sprintf("shadows.%s[%d].dark", k, i), l.Dark); err != nil {
				return err
			}
		}
	}
	for _, pair := range [][2]string{
		{"brandGinkgo.lightRight", s.BrandGinkgo.LightKeycapRightFill},
		{"brandGinkgo.lightLeft", s.BrandGinkgo.LightKeycapLeftFill},
		{"brandGinkgo.lightStem", s.BrandGinkgo.LightKeycapStemFill},
		{"brandGinkgo.darkRight", s.BrandGinkgo.DarkKeycapRightFill},
		{"brandGinkgo.darkLeft", s.BrandGinkgo.DarkKeycapLeftFill},
		{"brandGinkgo.darkStem", s.BrandGinkgo.DarkKeycapStemFill},
	} {
		if err := checkHex(pair[0], pair[1]); err != nil {
			return err
		}
	}
	if s.BrandGinkgo.RightLobePath == "" || s.BrandGinkgo.LeftLobePath == "" {
		return fmt.Errorf("brandGinkgo vector paths must not be empty")
	}
	return nil
}

func validateTypography(s *StyleSpec) error {
	for k, v := range s.Radii {
		if v <= 0 {
			return fmt.Errorf("radii.%s must be positive", k)
		}
	}
	for k, v := range s.Spacing {
		if v <= 0 {
			return fmt.Errorf("spacing.%s must be positive", k)
		}
	}
	for k, st := range s.Typography.Styles {
		if st.Size <= 0 || st.Weight <= 0 {
			return fmt.Errorf("typography.styles.%s invalid size or weight", k)
		}
	}
	return nil
}

func validateFlatStyles(s *StyleSpec) error {
	if len(s.FlatSurfaces) == 0 {
		return fmt.Errorf("flatSurfaces must be non-empty for material=flat")
	}
	if len(s.Surfaces) != 0 || len(s.Chamfers) != 0 || len(s.Shadows) != 0 {
		return fmt.Errorf("flat material must not define surfaces, chamfers, or shadows")
	}
	for k, sf := range s.FlatSurfaces {
		for side, c := range map[string]FlatSurfaceColors{"light": sf.Light, "dark": sf.Dark} {
			ctx := fmt.Sprintf("flatSurfaces.%s.%s", k, side)
			for name, val := range map[string]string{
				"fill":          c.Fill,
				"border":        c.Border,
				"content":       c.Content,
				"hoverFill":     c.HoverFill,
				"hoverBorder":   c.HoverBorder,
				"pressedFill":   c.PressedFill,
				"pressedBorder": c.PressedBorder,
			} {
				if val != "" {
					if err := checkHex(ctx+"."+name, val); err != nil {
						return err
					}
				}
			}
			if c.Fill == "" && c.HoverFill == "" && c.PressedFill == "" {
				return fmt.Errorf("%s needs fill, hoverFill, or pressedFill", ctx)
			}
		}
		if sf.BorderWidth < 0 {
			return fmt.Errorf("flatSurfaces.%s.borderWidth must not be negative", k)
		}
	}
	return nil
}
