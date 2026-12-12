package kit_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func TestN4WrappersKeepClickBehavior(t *testing.T) {
	tok := styles.Resolve(false, false)
	saved := false
	stopped := false
	menuClicks := 0
	showSecret := false

	view := func(c *ui.Context) {
		ui.Themed(c, styles.UITheme(tok, c.Preferences())).Fill().Background(tok.ColorCanvasBG).Padding(24).Gap(12).Children(func() {
			kit.PrimaryButton(c, tok, "Save", kit.ButtonOpts{}, func() {
				saved = true
			})
			kit.KeycapButton(c, tok, "Cancel", kit.ButtonOpts{}, nil)
			kit.DangerButton(c, tok, "Stop", false, kit.ButtonOpts{}, func() {
				stopped = true
			})
			kit.Card(c, tok, 12, 12, 6, func() {
				ui.Text(c, "Card body").FontSize(styles.TextBase).TextColor(tok.ColorTextPrimary)
			})
			kit.TextField(c, tok, "secret", kit.TextFieldOpts{
				Label:      "Password",
				Password:   true,
				ShowSecret: &showSecret,
			})
			kit.SegmentedGroove(c, tok, []kit.SegmentItem{
				{Label: "One"},
				{Label: "Two"},
			}, 0, true, false, true, nil)
			kit.StatusPill(c, tok, "Online", styles.ToneSuccess, true)
			kit.SidebarNavItem(c, tok, icons.Settings, "Settings", "", styles.ToneNeutral, false, true, func() {
				menuClicks++
			})
		})
	}

	tt := ui.NewTester(view, 700, 620)
	if err := tt.Click("Save"); err != nil {
		t.Fatalf("click Save: %v", err)
	}
	if err := tt.Click("Stop"); err != nil {
		t.Fatalf("click Stop: %v", err)
	}
	if err := tt.Click("Toggle visibility"); err != nil {
		t.Fatalf("click password toggle: %v", err)
	}
	if err := tt.Click("Settings"); err != nil {
		t.Fatalf("click Settings: %v", err)
	}
	if !saved {
		t.Fatal("primary wrapper did not fire")
	}
	if !stopped {
		t.Fatal("danger wrapper did not fire")
	}
	if !showSecret {
		t.Fatal("field wrapper password toggle did not fire")
	}
	if menuClicks != 1 {
		t.Fatalf("menu wrapper clicks = %d, want 1", menuClicks)
	}

	img := ui.Render(view, 700, 620, 1)
	if img == nil || img.Bounds().Dx() != 700 || img.Bounds().Dy() != 620 {
		t.Fatalf("unexpected render bounds: %v", img)
	}
}
