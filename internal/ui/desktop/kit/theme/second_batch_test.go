package theme_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/kit/theme"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func TestSecondBatchFlatThemeInteraction(t *testing.T) {
	tok := styles.Resolve(false, false)
	st := styles.NewFlatTheme(flatSpec("minimal-second", false))
	toggled := 0
	switchClicks := 0
	rowClicks := 0

	view := func(c *ui.Context) {
		ui.Themed(c, styles.UITheme(tok, c.Preferences())).Fill().Background(st.Color(styles.ColorCanvas)).Padding(24).Gap(12).Children(func() {
			theme.ToggleRow(c, st, theme.ToggleRowOpts{
				Title:        "Wi-Fi",
				Subtitle:     "Connected",
				On:           true,
				ReduceMotion: true,
				OnToggle: func(on bool) {
					toggled++
					if on {
						t.Fatal("toggle row should switch off")
					}
				},
			})
			theme.ToggleSwitch(c, st, "Notifications", false, false, true, func(on bool) {
				switchClicks++
				if !on {
					t.Fatal("toggle switch should switch on")
				}
			})
			theme.ListRow(c, st, "Device", false, theme.ListRowOpts{ReduceMotion: true}, func() {
				rowClicks++
			}, func() {
				ui.Text(c, "Laptop").FontSize(st.FontSize(styles.TextRoleBody)).TextColor(st.Color(styles.ColorTextPrimary))
			})
			theme.BottomBar(c, st, theme.BottomBarOpts{MaxWidth: 420}, func() {
				ui.Text(c, "Dock").FontSize(st.FontSize(styles.TextRoleBody)).TextColor(st.Color(styles.ColorTextPrimary))
			})
			theme.Toast(c, st, "Saved", theme.ToastOpts{Tone: styles.ToneSuccess})
		})
	}

	tt := ui.NewTester(view, 700, 640)
	if err := tt.Click("Wi-Fi"); err != nil {
		t.Fatalf("click toggle row: %v", err)
	}
	if err := tt.Click("Notifications"); err != nil {
		t.Fatalf("click toggle switch: %v", err)
	}
	if err := tt.Click("Device"); err != nil {
		t.Fatalf("click list row: %v", err)
	}
	if toggled != 1 || switchClicks != 1 || rowClicks != 1 {
		t.Fatalf("callbacks = row:%d switch:%d list:%d, want 1/1/1", toggled, switchClicks, rowClicks)
	}
	img := ui.Render(view, 700, 640, 1)
	if img == nil || img.Bounds().Dx() != 700 || img.Bounds().Dy() != 640 {
		t.Fatalf("unexpected render bounds: %v", img)
	}
}

func TestSecondBatchN4ThemeRenders(t *testing.T) {
	tok := styles.Resolve(true, false)
	st := styles.N4Theme(tok)
	view := func(c *ui.Context) {
		ui.Themed(c, styles.UITheme(tok, c.Preferences())).Fill().Background(st.Color(styles.ColorCanvas)).Padding(24).Gap(12).Children(func() {
			theme.ToggleRow(c, st, theme.ToggleRowOpts{Title: "Wi-Fi", On: true, ReduceMotion: true})
			theme.ToggleSwitch(c, st, "Bluetooth", true, false, true, nil)
			theme.ListRow(c, st, "Device", true, theme.ListRowOpts{ReduceMotion: true}, nil, func() {
				ui.Text(c, "Laptop").FontSize(st.FontSize(styles.TextRoleBody)).TextColor(st.Color(styles.ColorTextPrimary))
			})
			theme.BottomBar(c, st, theme.BottomBarOpts{}, func() {
				ui.Text(c, "Dock").FontSize(st.FontSize(styles.TextRoleBody)).TextColor(st.Color(styles.ColorTextPrimary))
			})
			theme.Toast(c, st, "Saved", theme.ToastOpts{Tone: styles.ToneSuccess})
		})
	}
	img := ui.Render(view, 700, 520, 1)
	if img == nil || img.Bounds().Dx() != 700 || img.Bounds().Dy() != 520 {
		t.Fatalf("unexpected N4 render bounds: %v", img)
	}
}
