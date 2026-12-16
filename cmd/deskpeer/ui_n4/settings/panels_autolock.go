package settings

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderAutoLockSection(c *ui.Context, tok styles.Tokens, s uibridge.SettingsState, act uibridge.Actions, reduceMotion bool) {
	isSessionScope := s.AutoLockScope == "session"
	scopeIdx := 0
	if isSessionScope {
		scopeIdx = 1
	}

	kit.GrooveRow(c, tok, 10, 14, 10, styles.RadiusMD, func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, act.Translate("Auto-lock scope")).FontSize(styles.TextSM).FontWeight(700).TextColor(tok.ColorTextPrimary)
			ui.Text(c, act.Translate("Choose whether auto-lock on disconnect applies globally or per session.")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
		})
		kit.SegmentedGroove(c, tok, []kit.SegmentItem{
			{Label: act.Translate("Global")},
			{Label: act.Translate("Per session")},
		}, scopeIdx, false, true, reduceMotion, func(idx int) {
			if idx == 1 {
				act.Settings.SetAutoLockScope("session")
			} else {
				act.Settings.SetAutoLockScope("global")
			}
		})
	})

	lockSub := act.Translate("Apply to all desktop sessions and local host disconnect.")
	if isSessionScope {
		lockSub = act.Translate("Choose per session in the remote Actions menu (off by default).")
	}
	kit.ToggleRow(c, tok,
		act.Translate("Auto-lock screen on disconnect"),
		lockSub,
		!isSessionScope && s.AutoLockOnDisconnect,
		isSessionScope,
		reduceMotion,
		act.Settings.SetAutoLockOnDisconnect,
	)
}
