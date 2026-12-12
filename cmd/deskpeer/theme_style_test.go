package main

import (
	"fmt"
	"image"
	"testing"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit/theme"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func TestFlatPaletteThemesRenderSharedComponents(t *testing.T) {
	cases := []struct {
		name string
		id   string
		p    palette
	}{
		{"12t-light", PresetID12T, lightPalette(false, false)},
		{"12t-dark", PresetID12T, darkPalette(false, false)},
		{"minimal-light", PresetIDMinimal, minimalLightPalette(false, false)},
		{"minimal-dark", PresetIDMinimal, minimalDarkPalette(false, false)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := tc.p.themeStyle(tc.id)
			if st.ID() != tc.id || st.Dark() != tc.p.Dark {
				t.Fatalf("theme identity = %q dark=%v", st.ID(), st.Dark())
			}
			selected := 0
			view := func(c *ui.Context) {
				ui.Themed(c, tc.p.uiTheme(c.Preferences())).Fill().Background(st.Color(styles.ColorCanvas)).Padding(20).Gap(10).Children(func() {
					theme.Button(c, st, "Primary", theme.ButtonPrimary, theme.ButtonOpts{Height: 36, Radius: 8}, nil)
					theme.Card(c, st, theme.CardBase, theme.CardOpts{PadV: 12, PadH: 12, Gap: 6, Radius: 10}, func() {
						ui.Text(c, "Card").FontSize(st.FontSize(styles.TextRoleBody)).TextColor(st.Color(styles.ColorTextPrimary))
					})
					theme.Field(c, st, "", theme.TextFieldOpts{Label: "Name", Placeholder: "Name"})
					theme.Segmented(c, st, []theme.SegmentItem{{Label: "One"}, {Label: "Two"}}, selected, theme.SegmentedOpts{ReduceMotion: true})
					theme.StatusPill(c, st, "Online", styles.ToneSuccess, true)
					theme.ToggleRow(c, st, theme.ToggleRowOpts{Title: "Wi-Fi", On: true, ReduceMotion: true})
					theme.ListRow(c, st, "Device", false, theme.ListRowOpts{ReduceMotion: true}, nil, func() {
						ui.Text(c, "Laptop").FontSize(st.FontSize(styles.TextRoleBody)).TextColor(st.Color(styles.ColorTextPrimary))
					})
					theme.BottomBar(c, st, theme.BottomBarOpts{MaxWidth: 520}, func() {
						ui.Text(c, "Dock").FontSize(st.FontSize(styles.TextRoleBody)).TextColor(st.Color(styles.ColorTextPrimary))
					})
					theme.MenuRow(c, st, theme.MenuRowOpts{Icon: icons.Settings, Label: "Settings", ShowThumb: true})
					theme.Button(c, st, "Fit", theme.ButtonTool, theme.ButtonOpts{
						Height: 26, PadX: 9, Radius: 7, FontSize: 11.5,
						BorderColor: st.Color(styles.ColorBorder), BorderWidth: 1,
					}, nil)
					theme.Button(c, st, "Active", theme.ButtonTool, theme.ButtonOpts{
						Height: 26, PadX: 9, Radius: 7, FontSize: 11.5, Active: true,
						PressedBackground: st.Color(styles.ColorSurfaceHover), NoHoverSurface: true,
					}, nil)
					theme.Card(c, st, theme.CardDanger, theme.CardOpts{
						Row: true, PadV: 10, PadH: 12, Gap: 8, Radius: 8, AlignStart: true,
					}, func() {
						ui.Text(c, "Error").FontSize(12).TextColor(st.Color(styles.ColorDanger))
					})
				})
			}
			img := ui.Render(view, 760, 760, 1)
			if img == nil || img.Bounds().Dx() != 760 || img.Bounds().Dy() != 760 {
				t.Fatalf("unexpected render bounds: %v", img)
			}
		})
	}
}

func TestRemainingFlatLeavesRender(t *testing.T) {
	cases := []struct {
		name string
		id   string
		p    palette
	}{
		{"12t-light", PresetID12T, lightPalette(false, false)},
		{"12t-dark", PresetID12T, darkPalette(false, false)},
		{"minimal-light", PresetIDMinimal, minimalLightPalette(false, false)},
		{"minimal-dark", PresetIDMinimal, minimalDarkPalette(false, false)},
		{"n4-legacy", PresetIDN4, lightPalette(false, false)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.p.PresetID = tc.id
			view := func(c *ui.Context) {
				ui.Themed(c, tc.p.uiTheme(c.Preferences())).Fill().Background(tc.p.OpaqueBG).Padding(20).Gap(10).Children(func() {
					sessionToolButton(c, tc.p, "Fit", false, false, false, nil)
					sessionToolButton(c, tc.p, "Active", true, false, false, nil)
					sessionToolButton(c, tc.p, "Stop", false, true, false, nil)
					dangerButton(c, tc.p, "Remove", nil, false, nil)
					errorBanner(c, tc.p, "Unable to connect", "Please try again.")
				})
			}
			img := ui.Render(view, 520, 320, 1)
			if img == nil || img.Bounds().Dx() != 520 || img.Bounds().Dy() != 320 {
				t.Fatalf("unexpected render bounds: %v", img)
			}
		})
	}
}

func TestFlatLeavesMatchLegacyRendering(t *testing.T) {
	p := lightPalette(false, false)
	p.PresetID = PresetID12T
	states := []struct {
		name                     string
		active, danger, disabled bool
	}{
		{"idle", false, false, false},
		{"active", true, false, false},
		{"danger", false, true, false},
		{"disabled", false, false, true},
	}
	for _, tc := range states {
		t.Run("tool-"+tc.name, func(t *testing.T) {
			current := renderLeaf(t, p, func(c *ui.Context) {
				sessionToolButton(c, p, "Fit", tc.active, tc.danger, tc.disabled, nil)
			})
			legacy := renderLeaf(t, p, func(c *ui.Context) {
				legacySessionToolButton(c, p, "Fit", tc.active, tc.danger, tc.disabled, nil)
			})
			assertSameImage(t, current, legacy)
		})
	}
	for _, disabled := range []bool{false, true} {
		t.Run(fmt.Sprintf("danger-button-disabled-%v", disabled), func(t *testing.T) {
			current := renderLeaf(t, p, func(c *ui.Context) {
				dangerButton(c, p, "Remove", nil, disabled, nil)
			})
			legacy := renderLeaf(t, p, func(c *ui.Context) {
				legacyDangerButton(c, p, "Remove", nil, disabled, nil)
			})
			assertSameImage(t, current, legacy)
		})
	}
	for _, tc := range states {
		t.Run("host-overlay-"+tc.name, func(t *testing.T) {
			current := renderLeaf(t, p, func(c *ui.Context) {
				hostOverlayActionButton(c, p, "Pause", tc.active, tc.danger, tc.disabled, nil)
			})
			legacy := renderLeaf(t, p, func(c *ui.Context) {
				legacyHostOverlayActionButton(c, p, "Pause", tc.active, tc.danger, tc.disabled, nil)
			})
			assertSameImage(t, current, legacy)
		})
	}
	for _, full := range []bool{false, true} {
		t.Run(fmt.Sprintf("segmented-full-%v", full), func(t *testing.T) {
			current := renderLeaf(t, p, func(c *ui.Context) {
				idx := 1
				flatSegmented(c, p, &idx, "Mode", full, "One", "Two", "Three")
			})
			legacy := renderLeaf(t, p, func(c *ui.Context) {
				idx := 1
				legacyFlatSegmented(c, p, &idx, "Mode", full, "One", "Two", "Three")
			})
			assertSameImage(t, current, legacy)
		})
	}
	t.Run("host-overlay-icon", func(t *testing.T) {
		current := renderLeaf(t, p, func(c *ui.Context) {
			hostOverlayIconButton(c, p, icons.SVG(icons.Settings), "Settings", nil)
		})
		legacy := renderLeaf(t, p, func(c *ui.Context) {
			legacyHostOverlayIconButton(c, p, icons.SVG(icons.Settings), "Settings", nil)
		})
		assertSameImage(t, current, legacy)
	})
	for _, active := range []bool{false, true} {
		t.Run(fmt.Sprintf("filter-chip-active-%v", active), func(t *testing.T) {
			current := renderLeaf(t, p, func(c *ui.Context) {
				filterChip(c, p, "Online 3", active, nil)
			})
			legacy := renderLeaf(t, p, func(c *ui.Context) {
				legacyFilterChip(c, p, "Online 3", active, nil)
			})
			assertSameImage(t, current, legacy)
		})
	}
	t.Run("error-banner", func(t *testing.T) {
		current := renderLeaf(t, p, func(c *ui.Context) {
			errorBanner(c, p, "Unable to connect", "Please try again.")
		})
		legacy := renderLeaf(t, p, func(c *ui.Context) {
			legacyErrorBanner(c, p, "Unable to connect", "Please try again.")
		})
		assertSameImage(t, current, legacy)
	})
	fields := []struct {
		name string
		opts textInputOptions
	}{
		{"text-input", textInputOptions{Label: "Email", Placeholder: "name@example.com", Icon: icons.SVG(icons.Mail)}},
		{"text-input-error", textInputOptions{Label: "Email", Placeholder: "name@example.com", HasError: true}},
		{"text-input-disabled", textInputOptions{Label: "Email", Placeholder: "name@example.com", Disabled: true}},
		{"text-input-focused", textInputOptions{Label: "Email", Placeholder: "name@example.com", AutoFocus: true}},
		{"text-input-error-focused", textInputOptions{Label: "Email", Placeholder: "name@example.com", HasError: true, AutoFocus: true}},
	}
	for _, tc := range fields {
		t.Run(tc.name, func(t *testing.T) {
			current := renderLeaf(t, p, func(c *ui.Context) {
				v := "alex@example.com"
				textInputField(c, p, &v, tc.opts)
			})
			legacy := renderLeaf(t, p, func(c *ui.Context) {
				v := "alex@example.com"
				legacyTextInputField(c, p, &v, tc.opts)
			})
			assertSameImage(t, current, legacy)
		})
	}
	passwords := []struct {
		name string
		show *bool
	}{
		{"password-hidden", nil},
		{"password-masked", boolPtr(false)},
		{"password-shown", boolPtr(true)},
	}
	for _, tc := range passwords {
		t.Run(tc.name, func(t *testing.T) {
			opts := passwordInputOptions{Label: "Password", Placeholder: "Password", Show: tc.show}
			current := renderLeaf(t, p, func(c *ui.Context) {
				v := "hunter2"
				passwordInputField(c, p, &v, opts)
			})
			legacy := renderLeaf(t, p, func(c *ui.Context) {
				v := "hunter2"
				legacyPasswordInputField(c, p, &v, opts)
			})
			assertSameImage(t, current, legacy)
		})
	}
	for _, query := range []string{"", "laptop"} {
		t.Run("search-"+query, func(t *testing.T) {
			current := renderLeaf(t, p, func(c *ui.Context) {
				q := query
				craftedSearchFieldFocus(c, p, &q, "Search devices", "Search devices…", true)
			})
			legacy := renderLeaf(t, p, func(c *ui.Context) {
				q := query
				legacyCraftedSearchFieldFocus(c, p, &q, "Search devices", "Search devices…", true)
			})
			assertSameImage(t, current, legacy)
		})
	}
	for _, tc := range []struct {
		name     string
		on       bool
		disabled bool
	}{
		{"toggle-off", false, false},
		{"toggle-on", true, false},
		{"toggle-disabled-off", false, true},
		{"toggle-disabled-on", true, true},
	} {
		t.Run("pill-"+tc.name, func(t *testing.T) {
			current := renderLeaf(t, p, func(c *ui.Context) {
				togglePill(c, p, tc.on, tc.disabled)
			})
			legacy := renderLeaf(t, p, func(c *ui.Context) {
				legacyTogglePill(c, p, tc.on, tc.disabled)
			})
			assertSameImage(t, current, legacy)
		})
		t.Run("row-"+tc.name, func(t *testing.T) {
			current := renderLeaf(t, p, func(c *ui.Context) {
				on := tc.on
				compactToggleRowDisabled(c, p, "Privacy Curtain", "Cover local displays while controlled.", &on, tc.disabled, nil)
			})
			legacy := renderLeaf(t, p, func(c *ui.Context) {
				on := tc.on
				legacyCompactToggleRowDisabled(c, p, "Privacy Curtain", "Cover local displays while controlled.", &on, tc.disabled, nil)
			})
			assertSameImage(t, current, legacy)
		})
	}
	for _, tone := range []badgeTone{badgeNeutral, badgeSuccess, badgeDanger} {
		t.Run(fmt.Sprintf("toast-%d", tone), func(t *testing.T) {
			current := renderLeaf(t, p, func(c *ui.Context) {
				a := &app{toastText: "Copied to clipboard", toastTone: tone}
				a.toastOverlay(c, p)
			})
			legacy := renderLeaf(t, p, func(c *ui.Context) {
				a := &app{toastText: "Copied to clipboard", toastTone: tone}
				a.legacyToastOverlay(c, p)
			})
			assertSameImage(t, current, legacy)
		})
	}
	for _, tone := range []badgeTone{badgeNeutral, badgeSuccess, badgeAccent, badgeDanger} {
		t.Run(fmt.Sprintf("pill-badge-%d", tone), func(t *testing.T) {
			current := renderLeaf(t, p, func(c *ui.Context) {
				pillBadge(c, p, "Online", tone)
			})
			legacy := renderLeaf(t, p, func(c *ui.Context) {
				legacyPillBadge(c, p, "Online", tone)
			})
			assertSameImage(t, current, legacy)
		})
		t.Run(fmt.Sprintf("pill-badge-dark-%d", tone), func(t *testing.T) {
			dp := darkPalette(false, false)
			dp.PresetID = PresetID12T
			current := renderLeaf(t, dp, func(c *ui.Context) {
				pillBadge(c, dp, "Online", tone)
			})
			legacy := renderLeaf(t, dp, func(c *ui.Context) {
				legacyPillBadge(c, dp, "Online", tone)
			})
			assertSameImage(t, current, legacy)
		})
	}
	t.Run("raw-pill-badge", func(t *testing.T) {
		text := "A very long device group name that must truncate"
		current := renderLeaf(t, p, func(c *ui.Context) {
			rawPillBadge(c, p, text, badgeAccent)
		})
		legacy := renderLeaf(t, p, func(c *ui.Context) {
			legacyRawPillBadge(c, p, text, badgeAccent)
		})
		assertSameImage(t, current, legacy)
	})
	for _, positive := range []bool{false, true} {
		t.Run(fmt.Sprintf("ring-badge-%v", positive), func(t *testing.T) {
			current := renderLeaf(t, p, func(c *ui.Context) {
				ringStatusBadge(c, p, "Enabled", positive)
			})
			legacy := renderLeaf(t, p, func(c *ui.Context) {
				legacyRingStatusBadge(c, p, "Enabled", positive)
			})
			assertSameImage(t, current, legacy)
		})
	}
	for _, highlight := range []bool{false, true} {
		t.Run(fmt.Sprintf("update-badge-%v", highlight), func(t *testing.T) {
			current := renderLeaf(t, p, func(c *ui.Context) {
				updateBadgeButton(c, p, "Update available", highlight, nil)
			})
			legacy := renderLeaf(t, p, func(c *ui.Context) {
				legacyUpdateBadgeButton(c, p, "Update available", highlight, nil)
			})
			assertSameImage(t, current, legacy)
		})
	}
	for _, tc := range []struct {
		name   string
		active bool
		badge  string
	}{
		{"nav-tab-idle", false, ""},
		{"nav-tab-active", true, ""},
		{"nav-tab-badge", false, "3"},
		{"nav-tab-active-badge", true, "3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			current := renderLeaf(t, p, func(c *ui.Context) {
				topNavTab(c, p, icons.SVG(icons.Monitor), "My devices", tc.badge, tc.active, nil)
			})
			legacy := renderLeaf(t, p, func(c *ui.Context) {
				legacyTopNavTab(c, p, icons.SVG(icons.Monitor), "My devices", tc.badge, tc.active, nil)
			})
			assertSameImage(t, current, legacy)
		})
	}
	dp := darkPalette(false, false)
	dp.PresetID = PresetID12T
	for _, tc := range []struct {
		name string
		pal  palette
		size float32
	}{
		{"brand-mark-small", p, 18},
		{"brand-mark-large", p, 34},
		{"brand-mark-dark", dp, 22},
	} {
		t.Run(tc.name, func(t *testing.T) {
			current := renderLeaf(t, tc.pal, func(c *ui.Context) {
				deskpeerMark(c, tc.pal, tc.size)
			})
			legacy := renderLeaf(t, tc.pal, func(c *ui.Context) {
				legacyDeskpeerMark(c, tc.pal, tc.size)
			})
			assertSameImage(t, current, legacy)
		})
	}
	for _, tc := range []struct {
		name   string
		pal    palette
		accent bool
		size   float32
	}{
		{"icon-well-light-muted", p, false, 34},
		{"icon-well-light-accent", p, true, 48},
		{"icon-well-dark-muted", dp, false, 28},
		{"icon-well-dark-accent", dp, true, 36},
	} {
		t.Run(tc.name, func(t *testing.T) {
			current := renderLeaf(t, tc.pal, func(c *ui.Context) {
				iconWell(c, tc.pal, icons.SVG(icons.Monitor), tc.size, tc.accent)
			})
			legacy := renderLeaf(t, tc.pal, func(c *ui.Context) {
				legacyIconWell(c, tc.pal, icons.SVG(icons.Monitor), tc.size, tc.accent)
			})
			assertSameImage(t, current, legacy)
		})
	}
}

func boolPtr(v bool) *bool { return &v }

func renderLeaf(t *testing.T, p palette, fn func(*ui.Context)) image.Image {
	t.Helper()
	return ui.Render(func(c *ui.Context) {
		ui.Themed(c, p.uiTheme(c.Preferences())).Fill().Background(p.OpaqueBG).Padding(20).Children(func() {
			fn(c)
		})
	}, 480, 160, 1)
}

func assertSameImage(t *testing.T, got, want image.Image) {
	t.Helper()
	if got.Bounds() != want.Bounds() {
		t.Fatalf("bounds = %v, want %v", got.Bounds(), want.Bounds())
	}
	var count int
	minX, minY := got.Bounds().Max.X, got.Bounds().Max.Y
	maxX, maxY := got.Bounds().Min.X, got.Bounds().Min.Y
	var firstX, firstY int
	for y := got.Bounds().Min.Y; y < got.Bounds().Max.Y; y++ {
		for x := got.Bounds().Min.X; x < got.Bounds().Max.X; x++ {
			gr, gg, gb, ga := got.At(x, y).RGBA()
			wr, wg, wb, wa := want.At(x, y).RGBA()
			if gr != wr || gg != wg || gb != wb || ga != wa {
				if count == 0 {
					firstX, firstY = x, y
				}
				count++
				minX, minY = min(minX, x), min(minY, y)
				maxX, maxY = max(maxX, x), max(maxY, y)
			}
		}
	}
	if count > 0 {
		gr, gg, gb, ga := got.At(firstX, firstY).RGBA()
		wr, wg, wb, wa := want.At(firstX, firstY).RGBA()
		t.Fatalf("%d pixels differ in [%d,%d]-[%d,%d]; first (%d,%d) = %04x%04x%04x%04x, want %04x%04x%04x%04x",
			count, minX, minY, maxX, maxY, firstX, firstY, gr, gg, gb, ga, wr, wg, wb, wa)
	}
}
