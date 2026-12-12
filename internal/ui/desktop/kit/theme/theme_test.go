package theme_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit/theme"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func TestN4ThemeSemanticMapping(t *testing.T) {
	tok := styles.Resolve(true, false)
	st := styles.N4Theme(tok)

	if st.ID() != styles.PresetID {
		t.Fatalf("ID = %q, want %q", st.ID(), styles.PresetID)
	}
	if !st.Dark() {
		t.Fatal("N4 dark tokens should report Dark()")
	}

	colors := []struct {
		role styles.ColorRole
		want ui.Color
	}{
		{styles.ColorCanvas, tok.ColorCanvasBG},
		{styles.ColorSurface, tok.SurfaceRaisedCard.To},
		{styles.ColorTextPrimary, tok.ColorTextPrimary},
		{styles.ColorAccent, tok.SurfacePrimaryObsidian.From},
		{styles.ColorFocusRing, tok.ColorFocusRingSolid},
		{styles.ColorKeycap, tok.SurfaceKeycapLight.To},
		{styles.ColorPrimaryFill, tok.SurfacePrimaryObsidian.From},
		{styles.ColorStageAccentText, tok.ColorStageText},
	}
	for _, tc := range colors {
		if got := st.Color(tc.role); got != tc.want {
			t.Errorf("Color(%d) = %v, want %v", tc.role, got, tc.want)
		}
	}
	if got := st.Color(styles.ColorRole(255)); got != (ui.Color{}) {
		t.Errorf("unknown ColorRole = %v, want zero", got)
	}

	if got := st.FontSize(styles.TextRoleLabel); got != styles.TextSM {
		t.Errorf("label size = %v, want %v", got, styles.TextSM)
	}
	if got := st.FontWeight(styles.TextRoleTitle); got != 600 {
		t.Errorf("title weight = %v, want 600", got)
	}
	if got := st.Space(styles.SpaceRoleXL); got != styles.SpaceS6 {
		t.Errorf("XL space = %v, want %v", got, styles.SpaceS6)
	}
	if got := st.Radius(styles.RadiusRolePill); got != styles.RadiusPill {
		t.Errorf("pill radius = %v, want %v", got, styles.RadiusPill)
	}
	if got, want := st.Tone(styles.ToneDanger), styles.ResolveTone(tok, styles.ToneDanger); got != want {
		t.Errorf("danger tone = %+v, want %+v", got, want)
	}
}

func TestFlatThemeDefaultsAndTones(t *testing.T) {
	st := styles.NewFlatTheme(styles.FlatThemeSpec{})
	if st.ID() != "flat" {
		t.Fatalf("default ID = %q, want flat", st.ID())
	}
	if st.FontSize(styles.TextRoleBody) != styles.TextBase {
		t.Fatalf("default body size = %v, want %v", st.FontSize(styles.TextRoleBody), styles.TextBase)
	}
	if st.FontWeight(styles.TextRoleTitle) != 600 {
		t.Fatalf("default title weight = %v, want 600", st.FontWeight(styles.TextRoleTitle))
	}
	if st.Space(styles.SpaceRoleMD) != styles.SpaceS3 {
		t.Fatalf("default MD space = %v, want %v", st.Space(styles.SpaceRoleMD), styles.SpaceS3)
	}
	if st.Radius(styles.RadiusRoleSM) != styles.RadiusSM {
		t.Fatalf("default SM radius = %v, want %v", st.Radius(styles.RadiusRoleSM), styles.RadiusSM)
	}
	if got := st.Tone(styles.ToneNeutral); got != (styles.TonePalette{}) {
		t.Fatalf("neutral tone without colors = %+v, want zero", got)
	}
}

func TestGenericComponentsFlatThemeInteraction(t *testing.T) {
	tok := styles.Resolve(false, false)
	st := styles.NewFlatTheme(flatSpec("minimal-test", false))
	selected := 0
	primaryClicks := 0
	menuClicks := 0
	showSecret := false

	view := func(c *ui.Context) {
		ui.Themed(c, styles.UITheme(tok, c.Preferences())).Fill().Background(st.Color(styles.ColorCanvas)).Padding(24).Gap(12).Children(func() {
			theme.Button(c, st, "Primary", theme.ButtonPrimary, theme.ButtonOpts{}, func() {
				primaryClicks++
			})
			theme.Card(c, st, theme.CardBase, theme.CardOpts{PadV: 12, PadH: 12, Gap: 6}, func() {
				ui.Text(c, "Card").FontSize(st.FontSize(styles.TextRoleBody)).TextColor(st.Color(styles.ColorTextPrimary))
			})
			theme.Field(c, st, "secret", theme.TextFieldOpts{
				Label:      "Password",
				Password:   true,
				ShowSecret: &showSecret,
			})
			theme.Segmented(c, st, []theme.SegmentItem{
				{Label: "One"},
				{Label: "Two"},
			}, selected, theme.SegmentedOpts{
				FullWidth:    true,
				ReduceMotion: true,
				OnSelect: func(idx int) {
					selected = idx
				},
			})
			theme.StatusPill(c, st, "Online", styles.ToneSuccess, true)
			theme.MenuRow(c, st, theme.MenuRowOpts{
				ThumbKey:  "test-active-thumb",
				GroupKey:  "test-sidebar",
				Icon:      icons.Settings,
				Label:     "Settings",
				Active:    true,
				ShowThumb: true,
				OnClick: func() {
					menuClicks++
				},
			})
		})
	}

	tt := ui.NewTester(view, 700, 560)
	if err := tt.Click("Primary"); err != nil {
		t.Fatalf("click primary: %v", err)
	}
	if err := tt.Click("Two"); err != nil {
		t.Fatalf("click segment Two: %v", err)
	}
	if err := tt.Click("Toggle visibility"); err != nil {
		t.Fatalf("click password toggle: %v", err)
	}
	if err := tt.Click("Settings"); err != nil {
		t.Fatalf("click menu row: %v", err)
	}
	if primaryClicks != 1 {
		t.Fatalf("primary clicks = %d, want 1", primaryClicks)
	}
	if selected != 1 {
		t.Fatalf("selected = %d, want 1", selected)
	}
	if !showSecret {
		t.Fatal("password visibility should toggle on")
	}
	if menuClicks != 1 {
		t.Fatalf("menu clicks = %d, want 1", menuClicks)
	}

	img := ui.Render(view, 700, 560, 1)
	if img == nil || img.Bounds().Dx() != 700 || img.Bounds().Dy() != 560 {
		t.Fatalf("unexpected render bounds: %v", img)
	}
}

func flatSpec(id string, dark bool) styles.FlatThemeSpec {
	tok := styles.Resolve(dark, false)
	return styles.FlatThemeSpec{
		ID:   id,
		Dark: dark,
		Colors: map[styles.ColorRole]ui.Color{
			styles.ColorCanvas:          tok.ColorCanvasBG,
			styles.ColorSurface:         tok.SurfaceRaisedCard.From,
			styles.ColorSurfaceAlt:      tok.SurfaceGrooveRecessed.From,
			styles.ColorSurfaceHover:    tok.SurfaceKeycapLight.To,
			styles.ColorBorder:          tok.ColorDivider,
			styles.ColorControlBorder:   tok.ColorDivider,
			styles.ColorTextPrimary:     tok.ColorTextPrimary,
			styles.ColorTextSecondary:   tok.ColorTextSecondary,
			styles.ColorTextMuted:       tok.ColorTextMuted,
			styles.ColorTextOnPrimary:   tok.ColorTextOnPrimary,
			styles.ColorAccent:          tok.SurfacePrimaryObsidian.From,
			styles.ColorAccentSoft:      tok.SurfaceActiveThumb.From,
			styles.ColorAccentBorder:    tok.ColorFocusRingSolid,
			styles.ColorAccentText:      tok.ColorTextOnPrimary,
			styles.ColorDanger:          tok.ColorDanger,
			styles.ColorDangerSoft:      tok.ColorDangerSoft,
			styles.ColorSuccess:         tok.ColorSuccess,
			styles.ColorSuccessSoft:     tok.ColorSuccessSoft,
			styles.ColorWarning:         tok.ColorWarning,
			styles.ColorWarningSoft:     tok.ColorWarningSoft,
			styles.ColorFocusRing:       tok.ColorFocusRingSolid,
			styles.ColorDivider:         tok.ColorDivider,
			styles.ColorStageBG:         tok.ColorStageBG,
			styles.ColorStageSurface:    tok.ColorStageSurface,
			styles.ColorStageBorder:     tok.ColorStageBorder,
			styles.ColorStageText:       tok.ColorStageText,
			styles.ColorStageMuted:      tok.ColorStageMuted,
			styles.ColorStageAccent:     tok.ColorStageAccent,
			styles.ColorStageAccentText: tok.ColorStageText,
			styles.ColorVideoCanvas:     tok.ColorStageBG,
			styles.ColorKeycap:          tok.SurfaceKeycapLight.To,
			styles.ColorPrimaryFill:     tok.SurfacePrimaryObsidian.From,
			styles.ColorSwitchKnob:      tok.SurfaceActiveThumb.From,
		},
		FontSizes: map[styles.TextRole]float32{
			styles.TextRoleBody:    styles.TextBase,
			styles.TextRoleLabel:   styles.TextSM,
			styles.TextRoleCaption: styles.TextXS,
			styles.TextRoleTitle:   styles.TextMD,
			styles.TextRoleMono:    styles.TextXS,
		},
		FontWeights: map[styles.TextRole]int{
			styles.TextRoleBody:    400,
			styles.TextRoleLabel:   500,
			styles.TextRoleCaption: 400,
			styles.TextRoleTitle:   600,
			styles.TextRoleMono:    400,
		},
		Spacing: map[styles.SpaceRole]float32{
			styles.SpaceRoleXS: styles.SpaceS1,
			styles.SpaceRoleSM: styles.SpaceS2,
			styles.SpaceRoleMD: styles.SpaceS3,
			styles.SpaceRoleLG: styles.SpaceS4,
			styles.SpaceRoleXL: styles.SpaceS6,
		},
		Radii: map[styles.RadiusRole]float32{
			styles.RadiusRoleXS:   styles.RadiusXS,
			styles.RadiusRoleSM:   styles.RadiusSM,
			styles.RadiusRoleMD:   styles.RadiusMD,
			styles.RadiusRoleLG:   styles.RadiusLG,
			styles.RadiusRoleXL:   styles.RadiusXL,
			styles.RadiusRolePill: styles.RadiusPill,
		},
		Surfaces: map[styles.SurfaceRole]styles.FlatSurfaceStyle{
			styles.RolePrimary: {
				Background:      tok.SurfacePrimaryObsidian.From,
				HoverBackground: tok.SurfacePrimaryObsidian.To,
				Border:          tok.ColorDivider,
				BorderWidth:     1,
			},
			styles.RoleKeycap: {
				Background:      tok.SurfaceKeycapLight.From,
				HoverBackground: tok.SurfaceKeycapLight.To,
				Border:          tok.ColorDivider,
				BorderWidth:     1,
			},
			styles.RoleDanger: {
				Background:      tok.ColorDangerSoft,
				HoverBackground: tok.ColorDangerSoft,
				Border:          tok.ColorDanger,
				BorderWidth:     1,
			},
			styles.RoleDangerSolid: {
				Background:  tok.ColorDanger,
				Border:      tok.ColorDanger,
				BorderWidth: 1,
			},
			styles.RoleCard: {
				Background:  tok.SurfaceRaisedCard.To,
				Border:      tok.ColorDivider,
				BorderWidth: 1,
			},
			styles.RoleHero: {
				Background:  tok.SurfaceHeroCard.To,
				Border:      tok.ColorDivider,
				BorderWidth: 1,
			},
			styles.RoleListRow: {
				Background:      tok.SurfaceListRowIdle.From,
				HoverBackground: tok.SurfaceListRowIdle.To,
				Border:          tok.ColorDivider,
				BorderWidth:     1,
			},
			styles.RoleGroove: {
				Background:  tok.SurfaceGrooveRecessed.From,
				Border:      tok.ColorDivider,
				BorderWidth: 1,
			},
			styles.RoleThumb: {
				Background:  tok.SurfaceActiveThumb.From,
				Border:      tok.ColorDivider,
				BorderWidth: 1,
			},
			styles.RoleStage: {
				Background:  tok.ColorStageBG,
				Border:      tok.ColorStageBorder,
				BorderWidth: 1,
			},
			styles.RoleModal: {
				Background:  tok.SurfaceHeroCard.From,
				Border:      tok.ColorDivider,
				BorderWidth: 1,
			},
		},
	}
}
