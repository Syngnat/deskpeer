package settings

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderWindowsHelloCard(c *ui.Context, tok styles.Tokens, s uibridge.SettingsState, act uibridge.Actions, reduceMotion bool) {
	kit.Card(c, tok, 20, 22, 12, func() {
		tone := styles.ToneNeutral
		if s.BiometricUnlockEnabled && s.BiometricAvailable {
			tone = styles.ToneSuccess
		} else if s.BiometricAvailable {
			tone = styles.ToneAccent
		}
		kit.SectionHeader(c, tok,
			act.Translate("Windows Hello Face Unlock"),
			act.Translate("Use Windows Hello Face, Fingerprint, or PIN to unlock DeskPeer on startup and when reopening from the tray."),
			func() {
				kit.StatusPill(c, tok, s.BiometricStatusLabel, tone, s.BiometricAvailable)
			},
		)

		desc := act.Translate("Automatically lock DeskPeer when minimized to the tray and require Windows Hello before accessing your devices.")
		if !s.BiometricAvailable {
			desc = act.Translate("Set up Windows Hello (Face, Fingerprint, or PIN) in Windows Settings to enable app unlock.")
		}
		kit.ToggleRow(c, tok,
			act.Translate("Unlock DeskPeer with Windows Hello"),
			desc,
			s.BiometricUnlockEnabled,
			s.BiometricBusy,
			reduceMotion,
			act.Settings.SetBiometricUnlock,
		)

		if s.BiometricCanLockNow || !s.BiometricAvailable {
			ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
				if s.BiometricCanLockNow {
					kit.KeycapButton(c, tok, act.Translate("Lock now"), kit.ButtonOpts{
						Icon:         icons.Lock,
						Height:       32,
						Disabled:     s.BiometricBusy,
						ReduceMotion: reduceMotion,
					}, act.Settings.LockAppNow)
				}
				if !s.BiometricAvailable {
					kit.KeycapButton(c, tok, act.Translate("Refresh status"), kit.ButtonOpts{
						Icon:         icons.Refresh,
						Height:       32,
						Disabled:     s.BiometricBusy,
						ReduceMotion: reduceMotion,
					}, act.Settings.RefreshBiometricStatus)
				}
			})
		}
	})
}
