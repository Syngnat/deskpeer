package main

import (
	"runtime"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

// The Minimal theme uses a calmer workbench: a white rail, one clear
// canvas, and settings kept behind the gear at the bottom of the rail.

func (a *app) isMinimalActive() bool {
	return ResolveThemePreset(a.accountPrefs.ThemePreset).ID == PresetIDMinimal
}

func minimalClampF(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func minimalCard(c *ui.Context, p palette, padV, padH, gap float32, build func()) ui.Element {
	card := ui.Column(c).
		WidthPercent(100).
		Background(p.CardBG).
		Border(1, p.Border).
		Radius(14).
		Padding(padV, padH).
		Gap(gap).
		Shadow(0, 6, 18, 0, p.CardShadow)
	return card.Children(build)
}

func minimalSoftCard(c *ui.Context, p palette, padV, padH, gap float32, build func()) ui.Element {
	return ui.Column(c).
		WidthPercent(100).
		Background(p.SurfaceSubtle).
		Border(1, p.Border).
		Radius(12).
		Padding(padV, padH).
		Gap(gap).
		Children(build)
}

func minimalSectionLabel(c *ui.Context, p palette, label string, count int) {
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(6).Padding(2, 2).Children(func() {
		tText(c, label).FontSize(12).FontWeight(700).TextColor(p.TextMuted).SingleLine()
		if count >= 0 {
			ui.Box(c).Padding(1, 6).Radius(999).Background(p.NeutralBadgeBG).Children(func() {
				ui.Text(c, strconv.Itoa(count)).FontSize(12).FontWeight(700).TextColor(p.TextMuted)
			})
		}
	})
}

func minimalPillButton(c *ui.Context, p palette, label string, icon *ui.SVG, filled, disabled bool, onClick func()) ui.Element {
	text := tr(label)
	btn := ui.ButtonBase(c).
		Label(text).
		Height(34).
		PaddingX(14).
		Gap(6).
		Radius(999).
		Center().
		Shrink(0).
		Disabled(disabled)

	bg := p.CardBG
	fg := p.Text
	border := p.Border
	if filled {
		bg, fg, border = p.Accent, p.AccentText, p.Accent
	}
	if disabled {
		bg, fg, border = p.FlatButtonBG, p.Text, p.Border
	} else if btn.Pressed() {
		if filled {
			bg = p.AccentPressed
		} else {
			bg = p.SurfacePressed
		}
	} else if btn.Hovered() {
		if filled {
			bg = p.AccentHover
		} else {
			bg = p.FlatButtonHoverBG
		}
	}
	btn.Background(bg).Border(1, border)
	btn.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(14, 14).TextColor(fg)
		}
		ui.Text(c, text).FontSize(12).FontWeight(600).TextColor(fg).SingleLine()
	})
	if !disabled && btn.Clicked() && onClick != nil {
		onClick()
	}
	return btn
}

func minimalIconButton(c *ui.Context, p palette, icon *ui.SVG, label string, onClick func()) ui.Element {
	btn := ui.ButtonBase(c).
		Label(tr(label)).
		Tooltip(tr(label)).
		Width(34).
		Height(34).
		Radius(10).
		Center().
		Shrink(0)
	bg := ui.Transparent
	if btn.Pressed() {
		bg = p.SurfacePressed
	} else if btn.Hovered() {
		bg = p.FlatNavHoverBG
	}
	btn.Background(bg)
	btn.Children(func() {
		ui.Icon(c, icon).Size(16, 16).TextColor(p.TextMuted)
	})
	if btn.Clicked() && onClick != nil {
		onClick()
	}
	return btn
}

func minimalAvatar(c *ui.Context, p palette, email string, size float32) ui.Element {
	email = strings.TrimSpace(email)
	initial := "?"
	if email != "" {
		initial = strings.ToUpper(email[:1])
	}
	return ui.Column(c).
		Width(size).
		Height(size).
		Radius(size/2).
		Background(p.AccentSoft).
		Border(1, p.AccentSoftBorder).
		Center().
		Shrink(0).
		Children(func() {
			ui.Text(c, initial).FontSize(size * 0.42).FontWeight(700).TextColor(p.AccentOnSurface)
		})
}

func minimalStatusDot(c *ui.Context, p palette, online, strong bool) ui.Element {
	color := p.TextMuted
	if online {
		color = p.Success
	}
	size := float32(6)
	if strong {
		size = 7
	}
	return ui.Box(c).Width(size).Height(size).Radius(size / 2).Background(color).Shrink(0)
}

func minimalNavRow(c *ui.Context, p palette, icon *ui.SVG, label string, count int, active bool, onClick func()) {
	row := ui.ButtonBase(c).
		Label(tr(label)).
		WidthPercent(100).
		Height(34).
		Padding(0, 10).
		Gap(9).
		Radius(9).
		AlignItems(ui.Center)
	fg := p.Text
	if active {
		row.Background(p.AccentSoft)
		fg = p.AccentOnSurface
	} else if row.Hovered() {
		row.Background(p.FlatNavHoverBG)
	}
	row.Children(func() {
		ui.Icon(c, icon).Size(15, 15).TextColor(fg)
		ui.Text(c, tr(label)).FontSize(12).FontWeight(600).TextColor(fg).Grow(1).SingleLine()
		if count > 0 {
			ui.Text(c, strconv.Itoa(count)).FontSize(12).FontWeight(600).TextColor(p.TextMuted)
		}
	})
	if row.Clicked() && onClick != nil {
		onClick()
	}
}

func minimalActionChip(c *ui.Context, p palette, label string, icon *ui.SVG, disabled bool, onClick func()) ui.Element {
	btn := ui.ButtonBase(c).
		Label(tr(label)).
		Height(46).
		Padding(0, 10).
		Radius(12).
		Center().
		Disabled(disabled).
		Shadow(0, 3, 12, 0, p.CardShadow)
	bg := p.CardBG
	border := p.Border
	fg := p.Text
	iconColor := p.TextMuted
	if btn.Pressed() {
		bg = p.SurfacePressed
	} else if btn.Hovered() {
		bg = p.AccentSoft
		border = p.AccentSoftBorder
	}
	if disabled {
		bg = p.SurfaceSubtle
		fg = p.TextMuted
		iconColor = p.TextMuted
	}
	btn.Background(bg).Border(1, border)
	btn.Children(func() {
		ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icon).Size(18, 18).TextColor(iconColor).Shrink(0)
			ui.Text(c, tr(label)).FontSize(13).FontWeight(500).TextColor(fg).SingleLine().TruncateMiddle()
		})
	})
	if !disabled && btn.Clicked() && onClick != nil {
		onClick()
	}
	return btn
}

func minimalPageHint(c *ui.Context, p palette, icon *ui.SVG, title, body string) {
	minimalSoftCard(c, p, 22, 22, 8, func() {
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			well := ui.Column(c).Width(38).Height(38).Radius(11).Background(p.AccentSoft).Center().Shrink(0)
			well.Children(func() {
				ui.Icon(c, icon).Size(18, 18).TextColor(p.AccentOnSurface)
			})
			ui.Column(c).Grow(1).Gap(3).Children(func() {
				tText(c, title).FontSize(14).FontWeight(700).TextColor(p.Text)
				tText(c, body).FontSize(12).TextColor(p.TextMuted)
			})
		})
	})
}

func minimalChoiceChip(c *ui.Context, p palette, label string, active bool, onClick func()) ui.Element {
	btn := ui.ButtonBase(c).
		Label(tr(label)).
		Height(30).
		PaddingX(11).
		Radius(999).
		Center().
		Shrink(0)
	bg := p.CardBG
	fg := p.TextMuted
	border := p.Border
	if active {
		bg, fg, border = p.AccentSoft, p.AccentOnSurface, p.AccentSoftBorder
	} else if btn.Hovered() {
		bg = p.FlatNavHoverBG
	}
	btn.Background(bg).Border(1, border)
	btn.Children(func() {
		ui.Text(c, tr(label)).FontSize(12).FontWeight(600).TextColor(fg).SingleLine()
	})
	if btn.Clicked() && onClick != nil {
		onClick()
	}
	return btn
}

func minimalTextButton(c *ui.Context, p palette, label string, onClick func()) ui.Element {
	btn := ui.ButtonBase(c).
		Label(tr(label)).
		Height(26).
		PaddingX(8).
		Radius(7).
		Center().
		Shrink(0)
	if btn.Hovered() {
		btn.Background(p.FlatNavHoverBG)
	}
	btn.Children(func() {
		ui.Text(c, tr(label)).FontSize(12).FontWeight(600).TextColor(p.AccentOnSurface).SingleLine()
	})
	if btn.Clicked() && onClick != nil {
		onClick()
	}
	return btn
}

func minimalDivider(c *ui.Context, p palette) {
	ui.Box(c).WidthPercent(100).Height(1).Background(p.Border).Shrink(0)
}

// minimalSearchField keeps the minimal rail search look: a soft filled field with
// no heavy outline and a shortcut hint on the right.
func minimalSearchField(c *ui.Context, p palette, query *string, label, placeholder string, autoFocus bool) ui.Element {
	box := ui.Row(c).
		WidthPercent(100).
		Height(38).
		Padding(0, 10).
		Gap(8).
		Radius(10).
		AlignItems(ui.Center).
		Background(p.FlatButtonBG)
	focused := box.FocusWithin()
	if focused {
		box.Background(p.InputBG).Border(1, p.AccentSoftBorder)
	} else {
		box.Border(1, p.FlatButtonBG)
	}
	box.Children(func() {
		ui.Icon(c, icons.SVG(icons.Search)).Size(16, 16).TextColor(p.TextMuted)
		in := ui.TextInputBase(c, query).
			Label(tr(label)).
			Placeholder(tr(placeholder)).
			Grow(1).
			HeightPercent(100).
			FocusRing(false).
			PlaceholderColor(p.TextMuted)
		if autoFocus {
			in.Focus()
		}
		hint := "Ctrl K"
		if runtime.GOOS == "darwin" {
			hint = "⌘K"
		}
		ui.Box(c).Padding(1, 5).Radius(5).Background(p.CardBG).Shrink(0).Children(func() {
			ui.Text(c, hint).FontSize(12).FontWeight(600).TextColor(p.TextMuted)
		})
	})
	return box
}

func minimalCircleButton(c *ui.Context, p palette, icon *ui.SVG, label string, onClick func()) ui.Element {
	btn := ui.ButtonBase(c).
		Label(tr(label)).
		Tooltip(tr(label)).
		Width(36).
		Height(36).
		Radius(999).
		Center().
		Shrink(0)
	bg := p.CardBG
	if btn.Pressed() {
		bg = p.SurfacePressed
	} else if btn.Hovered() {
		bg = p.FlatNavHoverBG
	}
	btn.Background(bg).Border(1, p.Border)
	btn.Children(func() {
		ui.Icon(c, icon).Size(16, 16).TextColor(p.TextMuted)
	})
	if btn.Clicked() && onClick != nil {
		onClick()
	}
	return btn
}

func minimalPopoverPanel(panel ui.Element, p palette) ui.Element {
	return panel.
		Width(212).
		Padding(6).
		Radius(12).
		Background(p.CardBG).
		Border(1, p.Border).
		Shadow(0, 10, 26, 0, p.CardShadow)
}

func minimalMenuRow(c *ui.Context, p palette, icon *ui.SVG, label string, danger bool, onClick func()) ui.Element {
	btn := ui.ButtonBase(c).
		Label(tr(label)).
		WidthPercent(100).
		Height(34).
		Padding(0, 10).
		Gap(9).
		Radius(8).
		AlignItems(ui.Center)
	fg := p.Text
	if danger {
		fg = p.Danger
	}
	if btn.Hovered() {
		btn.Background(p.FlatNavHoverBG)
	}
	btn.Children(func() {
		ui.Icon(c, icon).Size(15, 15).TextColor(fg).Shrink(0)
		ui.Text(c, tr(label)).FontSize(12).FontWeight(500).TextColor(fg).SingleLine().Grow(1)
	})
	if btn.Clicked() && onClick != nil {
		onClick()
	}
	return btn
}

func minimalSectionTitle(c *ui.Context, p palette, label string) {
	ui.Text(c, tr(label)).FontSize(14).FontWeight(700).TextColor(p.Text).SingleLine()
}
