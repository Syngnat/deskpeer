package kit_test

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// TestSnapshotN4Components is a manual visual-regression helper for the
// component refactor. It is skipped unless DESKPEER_UI_SNAPSHOT_DIR points at
// a directory; run it before and after a refactor and compare the PNGs.
func TestSnapshotN4Components(t *testing.T) {
	dir := os.Getenv("DESKPEER_UI_SNAPSHOT_DIR")
	if dir == "" {
		t.Skip("set DESKPEER_UI_SNAPSHOT_DIR to write component snapshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create snapshot dir: %v", err)
	}
	for _, dark := range []bool{false, true} {
		dark := dark
		tok := styles.Resolve(dark, false)
		view := func(c *ui.Context) {
			ui.Themed(c, styles.UITheme(tok, c.Preferences())).Fill().Background(tok.ColorCanvasBG).Padding(24).Gap(14).Children(func() {
				kit.PrimaryButton(c, tok, "Primary", kit.ButtonOpts{}, nil)
				kit.KeycapButton(c, tok, "Keycap", kit.ButtonOpts{}, nil)
				kit.DangerButton(c, tok, "Danger soft", false, kit.ButtonOpts{}, nil)
				kit.DangerButton(c, tok, "Danger solid", true, kit.ButtonOpts{}, nil)
				kit.Card(c, tok, 16, 16, 8, func() {
					ui.Text(c, "Card").FontSize(styles.TextBase).TextColor(tok.ColorTextPrimary)
				})
				kit.HeroCard(c, tok, 16, 16, 8, func() {
					ui.Text(c, "Hero card").FontSize(styles.TextBase).TextColor(tok.ColorTextPrimary)
				})
				kit.Groove(c, tok, 12, 12, 6, 0, func() {
					ui.Text(c, "Groove").FontSize(styles.TextBase).TextColor(tok.ColorTextPrimary)
				})
				kit.GrooveRow(c, tok, 8, 12, 8, 0, func() {
					ui.Text(c, "Groove row").FontSize(styles.TextBase).TextColor(tok.ColorTextPrimary)
				})
				kit.TextField(c, tok, "value", kit.TextFieldOpts{Label: "Field"})
				kit.SegmentedGroove(c, tok, []kit.SegmentItem{
					{Label: "One", Icon: icons.Monitor},
					{Label: "Two", Icon: icons.Settings, Badge: "2"},
					{Label: "Three", Disabled: true},
				}, 0, true, false, true, nil)
				kit.StatusPill(c, tok, "Online", styles.ToneSuccess, true)
				kit.StatusPill(c, tok, "Warning", styles.ToneWarning, false)
				kit.SidebarNavItem(c, tok, icons.Settings, "Settings", "3", styles.ToneAccent, true, true, nil)
				kit.SidebarNavItem(c, tok, icons.Monitor, "Devices", "", styles.ToneNeutral, false, true, nil)
			})
		}
		img := ui.Render(view, 900, 1000, 1)
		if img == nil {
			t.Fatalf("dark=%v: nil render", dark)
		}
		name := fmt.Sprintf("n4-light.png")
		if dark {
			name = "n4-dark.png"
		}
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
