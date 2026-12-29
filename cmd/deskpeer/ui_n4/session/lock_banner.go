package session

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderScreenLockBanner(c *ui.Context, tok styles.Tokens, st uibridge.SessionState, act uibridge.SessionActions, reduceMotion bool) {
	if !st.RemoteScreenLocked || st.RemoteSecureDesktopBlocked || st.EndOverlay.Visible || !st.HasVideoFrame || st.Agent.Active || st.Terminal.Active || st.Files.Open {
		return
	}
	wrap := ui.Column(c).WidthPercent(100).Padding(0, 12, 8, 12).Shrink(0)
	motion.ApplyCollapseTransition(wrap, "n4-remote-lock-banner", reduceMotion).Children(func() {
		kit.Banner(
			c,
			tok,
			icons.Lock,
			act.Translate("Remote screen is locked"),
			act.Translate("Press Enter or click to reveal the password box."),
			styles.ToneAccent,
			func() {
				kit.PrimaryButton(c, tok, act.Translate("Show password box"), kit.ButtonOpts{
					Key:          "n4-reveal-password-btn",
					Icon:         icons.Key,
					Height:       28,
					Disabled:     !st.KeyboardAllowed || st.LocalViewOnly,
					ReduceMotion: reduceMotion,
				}, act.SendRevealPasswordPrompt)
			},
		)
	})
}

func renderLocalCursorHintBanner(c *ui.Context, tok styles.Tokens, st uibridge.SessionState, act uibridge.SessionActions, reduceMotion bool) {
	if st.LocalCursorHintText == "" || st.LocalCursor || st.EndOverlay.Visible || !st.HasVideoFrame || st.Agent.Active || st.Terminal.Active || st.Files.Open {
		return
	}
	wrap := ui.Column(c).WidthPercent(100).Padding(0, 12, 8, 12).Shrink(0)
	motion.ApplyCollapseTransition(wrap, "n4-local-cursor-hint-banner", reduceMotion).Children(func() {
		kit.Banner(
			c,
			tok,
			icons.Alert,
			act.Translate("Local cursor is off"),
			st.LocalCursorHintText,
			styles.ToneWarning,
			func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					kit.PrimaryButton(c, tok, act.Translate("Enable local cursor"), kit.ButtonOpts{
						Key:          "n4-enable-local-cursor-btn",
						Height:       28,
						ReduceMotion: reduceMotion,
					}, act.EnableLocalCursor)
					kit.KeycapButton(c, tok, act.Translate("Dismiss"), kit.ButtonOpts{
						Key:          "n4-dismiss-local-cursor-hint-btn",
						Height:       28,
						ReduceMotion: reduceMotion,
					}, act.DismissLocalCursorHint)
				})
			},
		)
	})
}
