package theme_test

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit/theme"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// TestSnapshotFlatThemes is a manual visual-acceptance helper for the flat
// presets. It renders the shared desktop components for 12T and minimal in
// light/dark so the gallery matrix covers all three themes. It is skipped
// unless DESKPEER_UI_SNAPSHOT_DIR points at a directory.
func TestSnapshotFlatThemes(t *testing.T) {
	dir := os.Getenv("DESKPEER_UI_SNAPSHOT_DIR")
	if dir == "" {
		t.Skip("set DESKPEER_UI_SNAPSHOT_DIR to write component snapshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create snapshot dir: %v", err)
	}
	cases := []struct {
		name string
		dark bool
		st   styles.ThemeStyle
	}{
		{"12t-light", false, styles.TwelveTTheme(false, false)},
		{"12t-dark", true, styles.TwelveTTheme(true, false)},
		{"minimal-light", false, styles.MinimalTheme(false, false)},
		{"minimal-dark", true, styles.MinimalTheme(true, false)},
	}
	for _, tc := range cases {
		tc := tc
		st := tc.st
		showSecret := false
		view := func(c *ui.Context) {
			ui.Themed(c, styles.UITheme(styles.Resolve(tc.dark, false), c.Preferences())).
				Fill().
				Background(st.Color(styles.ColorCanvas)).
				Padding(24).
				Gap(14).
				Children(func() {
					theme.Button(c, st, "Primary", theme.ButtonPrimary, theme.ButtonOpts{}, nil)
					theme.Button(c, st, "Secondary", theme.ButtonSecondary, theme.ButtonOpts{}, nil)
					theme.Button(c, st, "Danger", theme.ButtonDanger, theme.ButtonOpts{}, nil)
					theme.Card(c, st, theme.CardBase, theme.CardOpts{PadV: 12, PadH: 12, Gap: 6}, func() {
						ui.Text(c, "Card").
							FontSize(st.FontSize(styles.TextRoleBody)).
							TextColor(st.Color(styles.ColorTextPrimary))
					})
					theme.Card(c, st, theme.CardHero, theme.CardOpts{PadV: 12, PadH: 12, Gap: 6}, func() {
						ui.Text(c, "Hero card").
							FontSize(st.FontSize(styles.TextRoleBody)).
							TextColor(st.Color(styles.ColorTextPrimary))
					})
					theme.Field(c, st, "desk-peer", theme.TextFieldOpts{Label: "Device name"})
					theme.Field(c, st, "", theme.TextFieldOpts{
						Label:      "Password",
						Password:   true,
						ShowSecret: &showSecret,
					})
					theme.Segmented(c, st, []theme.SegmentItem{
						{Label: "Nearby"},
						{Label: "Code", Badge: "2"},
						{Label: "Cloud", Disabled: true},
					}, 0, theme.SegmentedOpts{FullWidth: true, ReduceMotion: true})
					theme.StatusPill(c, st, "Online", styles.ToneSuccess, true)
					theme.StatusPill(c, st, "Warning", styles.ToneWarning, false)
					theme.MenuRow(c, st, theme.MenuRowOpts{
						ThumbKey:  "gallery-active-thumb",
						GroupKey:  "gallery-sidebar",
						Icon:      icons.Settings,
						Label:     "Settings",
						Active:    true,
						ShowThumb: true,
					})
				})
		}
		img := ui.Render(view, 900, 1000, 1)
		if img == nil {
			t.Fatalf("%s: nil render", tc.name)
		}
		name := fmt.Sprintf("%s.png", tc.name)
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		if err := png.Encode(f, img); err != nil {
			_ = f.Close()
			t.Fatalf("encode %s: %v", name, err)
		}
		if err := f.Close(); err != nil {
			t.Fatalf("close %s: %v", name, err)
		}
	}
}
