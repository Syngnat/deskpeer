package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/protocol"
)

func Test12TActiveSessionTabRendersSingleAccentBorder(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	for _, tc := range []struct {
		name string
		p    palette
	}{
		{name: "12t_light", p: lightPalette(false, false)},
		{name: "12t_dark", p: darkPalette(false, false)},
		{name: "minimal_light", p: minimalLightPalette(false, false)},
		{name: "minimal_dark", p: minimalDarkPalette(false, false)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := tc.p
			a := &app{}
			tab := uibridge.SessionTabItem{
				ID:     "tab-single-border",
				Title:  "macmini.local",
				Kind:   protocol.SessionKindDesktop,
				Active: true,
				Status: uibridge.SessionTabConnected,
			}
			const pad = 20
			tt := ui.NewTesterWith(func(c *ui.Context) {
				ui.Themed(c, p.uiTheme(c.Preferences())).Fill().Children(func() {
					ui.Column(c).Fill().Background(p.TopBarBG).Padding(pad).AlignItems(ui.Start).Children(func() {
						a.render12TSessionTabPill(c, p, tab)
					})
				})
			}, 300, 90, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
			img := tt.Image()

			// The active pill starts at (pad, pad); sample the straight portion of its
			// top border away from the rounded corners. A single 1px soft accent border must
			// span exactly one pixel; a stacked matched-geometry thumb border makes it
			// two (the double-selection look).
			x := pad + 24
			accent := p.AccentSoftBorder
			run := 0
			started := false
			var seen []ui.Color
			for y := pad - 2; y <= pad+6; y++ {
				px := img.RGBAAt(x, y)
				if absChannel(int(px.R), int(accent.R)) <= 8 &&
					absChannel(int(px.G), int(accent.G)) <= 8 &&
					absChannel(int(px.B), int(accent.B)) <= 8 {
					run++
					started = true
					seen = append(seen, ui.RGB(px.R, px.G, px.B))
				} else if started {
					break
				}
			}
			if run == 0 {
				t.Fatalf("no accent border pixel found at x=%d near y=%d; accent=%v", x, pad, accent)
			}
			if run != 1 {
				t.Fatalf("active 12T session tab top border spans %dpx (want 1px single stroke); pixels=%v", run, seen)
			}

			// The active pill uses the 12T selected-chip soft accent fill, not a white
			// card with a heavy dark outline.
			fill := img.RGBAAt(pad+4, pad+13)
			if absChannel(int(fill.R), int(p.AccentSoft.R)) > 8 ||
				absChannel(int(fill.G), int(p.AccentSoft.G)) > 8 ||
				absChannel(int(fill.B), int(p.AccentSoft.B)) > 8 {
				t.Fatalf("active 12T session tab fill = %v, want AccentSoft %v", fill, p.AccentSoft)
			}
		})
	}
}

func absChannel(a, b int) int {
	if a < b {
		return b - a
	}
	return a - b
}
