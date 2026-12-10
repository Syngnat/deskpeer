package main

import (
	"fmt"
	"log"
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"
)

func (a *app) shortcutPrefs() ShortcutPrefs {
	if a == nil {
		return defaultShortcutPrefs()
	}
	return normalizeShortcutPrefs(a.localPrefs.Shortcuts)
}

func (a *app) saveShortcutPrefs(next ShortcutPrefs) {
	if a == nil {
		return
	}
	normalized := normalizeShortcutPrefs(next)
	a.localPrefs.Shortcuts = normalized
	if err := saveLocalPrefs(a.localPrefs); err != nil {
		log.Printf("save shortcut preferences: %v", err)
	}
	for _, cur := range a.activeSessionList() {
		if cur != nil {
			cur.swapCmdCtrl = resolveSwapCmdCtrl(normalized.CrossOSKeyMap, runtime.GOOS, cur.targetPlatform)
		}
	}
}

func (a *app) setShortcutsEnabled(enabled bool) {
	next := a.shortcutPrefs().Clone()
	next.Enabled = &enabled
	if !enabled {
		a.recordingShortcutID = ""
		a.shortcutEditErr = ""
	}
	a.saveShortcutPrefs(next)
	if enabled {
		a.showToast(tr("Session shortcuts enabled"), badgeSuccess)
	} else {
		a.showToast(tr("Session shortcuts disabled"), badgeNeutral)
	}
}

func (a *app) setCrossOSKeyMap(mode string) {
	next := a.shortcutPrefs().Clone()
	next.CrossOSKeyMap = normalizeCrossOSKeyMap(mode)
	a.saveShortcutPrefs(next)
	switch next.CrossOSKeyMap {
	case crossOSKeyMapOn:
		a.showToast(tr("Cross-OS Cmd ↔ Ctrl mapping always enabled"), badgeSuccess)
	case crossOSKeyMapOff:
		a.showToast(tr("Cross-OS Cmd ↔ Ctrl mapping disabled"), badgeNeutral)
	default:
		a.showToast(tr("Cross-OS Cmd ↔ Ctrl mapping set to Auto"), badgeNeutral)
	}
}

func (a *app) setShortcutBinding(actionID, combo string) {
	next := a.shortcutPrefs().Clone()
	if next.Bindings == nil {
		next.Bindings = make(map[string]string, len(shortcutSpecs))
	}
	trimmed := strings.TrimSpace(combo)
	if trimmed == "" {
		next.Bindings[actionID] = ""
		a.shortcutEditErr = ""
		a.saveShortcutPrefs(next)
		a.showToast(tr("Shortcut cleared"), badgeNeutral)
		return
	}
	canon, ok := canonicalizeShortcut(trimmed)
	if !ok {
		a.shortcutEditErr = tr("Use Ctrl, Alt, or Cmd with a key, or press F1–F12.")
		return
	}
	if _, conflictTitle := findShortcutConflict(next, actionID, canon); conflictTitle != "" {
		a.shortcutEditErr = trf("Shortcut %s is already used by %s.", formatShortcutDisplay(canon, runtime.GOOS), tr(conflictTitle))
		return
	}
	next.Bindings[actionID] = canon
	a.shortcutEditErr = ""
	a.saveShortcutPrefs(next)
	a.showToast(trf("Shortcut updated: %s", formatShortcutDisplay(canon, runtime.GOOS)), badgeSuccess)
}

func (a *app) resetShortcutsToDefault() {
	def := defaultShortcutPrefs()
	a.recordingShortcutID = ""
	a.shortcutEditErr = ""
	a.saveShortcutPrefs(def)
	a.showToast(tr("Shortcuts restored to defaults"), badgeSuccess)
}

func (a *app) handleShortcutRecordKey(actionID string, ev ui.InputEvent) bool {
	if ev.Kind != ui.InputKeyDown {
		return false
	}
	combo, isModOnly, isCancel, isClear, errMsg := shortcutFromInputEvent(ev)
	if isModOnly {
		return true
	}
	if isCancel {
		a.recordingShortcutID = ""
		a.shortcutEditErr = ""
		return true
	}
	if isClear {
		a.recordingShortcutID = ""
		a.setShortcutBinding(actionID, "")
		return true
	}
	if errMsg != "" {
		a.shortcutEditErr = tr(errMsg)
		return true
	}
	prefs := a.shortcutPrefs()
	if _, conflictTitle := findShortcutConflict(prefs, actionID, combo); conflictTitle != "" {
		a.shortcutEditErr = trf("Shortcut %s is already used by %s.", formatShortcutDisplay(combo, runtime.GOOS), tr(conflictTitle))
		return true
	}
	a.recordingShortcutID = ""
	a.setShortcutBinding(actionID, combo)
	return true
}

func (a *app) settingsShortcutsPanel(c *ui.Context, p palette) {
	prefs := a.shortcutPrefs()
	enabled := prefs.IsEnabled()

	// Card A: Keyboard & Interception Policy (mirrors the Minimal settings keyboard section)
	elevatedCard(c, p, 16, 18, 12, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
			tText(c, "Keyboard & Interception Policy").FontSize(13).FontWeight(700).TextColor(p.Text)
			ui.Box(c).Grow(1)
			if enabled {
				pillBadge(c, p, "Controller only", badgeSuccess)
			} else {
				pillBadge(c, p, "Pass-through", badgeNeutral)
			}
		})

		compactToggleRow(
			c,
			p,
			"Enable session shortcuts",
			"Intercept configured DeskPeer shortcuts locally during remote control instead of sending them to the remote computer.",
			&enabled,
			func(v bool) {
				a.setShortcutsEnabled(v)
			},
		)

		ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
			tText(c, "Cross-OS Cmd ↔ Ctrl mapping").FontSize(11).FontWeight(600).TextColor(p.TextMuted)
			mapIdx := crossOSKeyMapIndex(prefs.CrossOSKeyMap)
			if craftedSegmentedFull(c, p, &mapIdx, tr("Cross-OS Cmd ↔ Ctrl mapping"), "Auto", "Always on", "Off") {
				a.setCrossOSKeyMap(crossOSKeyMapFromIndex(mapIdx))
			}
			tText(c, "Auto swaps Cmd and Ctrl between macOS and Windows/Linux so Copy/Paste habits match.").
				FontSize(10).TextColor(p.TextMuted).LineHeight(1.35)
		})
	})

	// Card B: Customizable Remote Session Shortcuts
	elevatedCard(c, p, 16, 18, 10, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					tText(c, "Remote Session Shortcuts").FontSize(13).FontWeight(700).TextColor(p.Text)
					pillBadge(c, p, fmt.Sprintf("%d/%d", prefs.ActiveCount(), len(shortcutSpecs)), badgeAccent)
				})
				tText(c, "Click any shortcut pill to record a new combo. Changes save automatically and take effect in remote sessions.").
					FontSize(10).TextColor(p.TextMuted)
			})
			secondaryButton(c, p, "Reset Shortcuts", refreshSVG, false, func() {
				a.resetShortcutsToDefault()
			}).Height(30)
		})

		if strings.TrimSpace(a.shortcutEditErr) != "" {
			errBG, errFG, errBorder := badgeColors(p, badgeDanger)
			ui.Row(c).WidthPercent(100).Padding(9, 12).Radius(9).Background(errBG).Border(1, errBorder).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, alertSVG).Size(15, 15).TextColor(errFG).Shrink(0)
				ui.Text(c, a.shortcutEditErr).FontSize(11).FontWeight(550).TextColor(errFG).Grow(1).MinWidth(0).LineHeight(1.35)
				secondaryButton(c, p, "Dismiss", nil, false, func() {
					a.shortcutEditErr = ""
				}).Height(26).PaddingX(9)
			})
		}

		if a.recordingShortcutID != "" {
			infoBG, infoFG, infoBorder := badgeColors(p, badgeAccent)
			ui.Row(c).WidthPercent(100).Padding(8, 12).Radius(9).Background(infoBG).Border(1, infoBorder).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, keyboardSVG).Size(14, 14).TextColor(infoFG).Shrink(0)
				tText(c, "Recording shortcut — press a modifier combo (e.g. Ctrl+Alt+F), Esc to cancel, Backspace to clear.").
					FontSize(10.5).FontWeight(550).TextColor(infoFG).Grow(1).MinWidth(0).LineHeight(1.35)
			})
		}

		ui.Column(c).WidthPercent(100).Gap(7).Children(func() {
			for _, spec := range shortcutSpecs {
				a.shortcutBindingRow(c, p, spec, prefs)
			}
		})
	})
}

func (a *app) shortcutBindingRow(c *ui.Context, p palette, spec shortcutSpec, prefs ShortcutPrefs) {
	recording := a.recordingShortcutID == spec.ID
	bound := prefs.Binding(spec.ID)
	differsFromDefault := bound != spec.DefaultCombo
	dimmed := !prefs.IsEnabled()

	rowBorder := p.Border
	rowBG := p.SurfaceSubtle
	if recording {
		rowBorder = p.Accent
		rowBG = p.AccentSoft
	}

	ui.Row(c).
		WidthPercent(100).
		Padding(9, 12).
		Radius(9).
		Background(rowBG).
		Border(1, rowBorder).
		Gap(10).
		AlignItems(ui.Center).
		Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				titleColor := p.Text
				if dimmed {
					titleColor = p.TextMuted
				}
				tText(c, spec.Title).FontSize(12).FontWeight(600).TextColor(titleColor)
				tText(c, spec.Description).FontSize(10).TextColor(p.TextMuted).LineHeight(1.3)
			})

			ui.Row(c).Shrink(0).Gap(6).AlignItems(ui.Center).Children(func() {
				a.shortcutRecorderButton(c, p, spec, bound, recording, dimmed)
				if bound != "" {
					clearBtn := secondaryButton(c, p, "Clear", nil, false, func() {
						a.recordingShortcutID = ""
						a.setShortcutBinding(spec.ID, "")
					}).Height(30).PaddingX(9).Label(trf("Clear %s shortcut", tr(spec.Title)))
					_ = clearBtn
				}
				if differsFromDefault {
					resetBtn := secondaryButton(c, p, "Reset", nil, false, func() {
						a.recordingShortcutID = ""
						a.setShortcutBinding(spec.ID, spec.DefaultCombo)
					}).Height(30).PaddingX(9).Label(trf("Reset %s shortcut", tr(spec.Title)))
					_ = resetBtn
				}
			})
		})
}

func (a *app) shortcutRecorderButton(c *ui.Context, p palette, spec shortcutSpec, bound string, recording, dimmed bool) {
	displayText := tr("Not set")
	textColor := p.TextMuted
	pillBG := p.InputBG
	pillBorder := p.BorderStrong
	if c.Preferences().HighContrast {
		pillBorder = p.ControlBorder
	}
	if recording {
		displayText = tr("Press keys…")
		textColor = p.AccentText
		pillBG = p.Accent
		pillBorder = p.AccentBorder
	} else if bound != "" {
		displayText = formatShortcutDisplay(bound, runtime.GOOS)
		if dimmed {
			textColor = p.TextMuted
		} else {
			textColor = p.Text
		}
	}

	btn := ui.ButtonBase(c).
		Key("shortcut-rec-"+spec.ID).
		Label(trf("%s: %s", tr(spec.Title), displayText)).
		MinWidth(134).
		Height(30).
		PaddingX(11).
		Radius(7).
		Gap(6).
		Center().
		Focusable()

	if recording {
		btn = btn.AutoFocus().HandleInput(func(ev ui.InputEvent) bool {
			return a.handleShortcutRecordKey(spec.ID, ev)
		})
	} else {
		if btn.Pressed() {
			pillBG = p.SurfacePressed
		} else if btn.Hovered() {
			pillBG = p.SurfaceHover
			pillBorder = p.AccentSoftBorder
		}
	}

	btn.Background(pillBG).Border(1, pillBorder).Children(func() {
		if recording {
			ui.Icon(c, keyboardSVG).Size(12.5, 12.5).TextColor(textColor).Shrink(0)
		}
		ui.Text(c, displayText).
			FontSize(11).
			FontWeight(650).
			TextColor(textColor).
			SingleLine()
	})

	if btn.Clicked() {
		a.shortcutEditErr = ""
		if recording {
			a.recordingShortcutID = ""
		} else {
			a.recordingShortcutID = spec.ID
		}
	}
}
