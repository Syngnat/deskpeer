package devices

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func isUpdatePhaseInFlight(phase string) bool {
	switch strings.ToLower(strings.TrimSpace(phase)) {
	case "queued", "checking", "downloading", "installing", "restarting":
		return true
	default:
		return false
	}
}

func deviceUpdatePillVisual(dev uibridge.DeviceSummary, act uibridge.Actions) (label string, tone styles.Tone, show bool) {
	phase := strings.ToLower(strings.TrimSpace(dev.UpdatePhase))
	switch phase {
	case "queued":
		return act.Translate("Queued…"), styles.ToneAccent, true
	case "checking":
		return act.Translate("Checking…"), styles.ToneAccent, true
	case "downloading":
		if dev.UpdateProgress > 0 {
			return fmt.Sprintf("%s %d%%", act.Translate("Updating"), dev.UpdateProgress), styles.ToneAccent, true
		}
		return act.Translate("Downloading…"), styles.ToneAccent, true
	case "installing":
		return act.Translate("Installing…"), styles.ToneAccent, true
	case "restarting":
		return act.Translate("Restarting…"), styles.ToneAccent, true
	case "skipped":
		return act.Translate("Busy (in session)"), styles.ToneWarning, true
	case "failed":
		return act.Translate("Update failed"), styles.ToneDanger, true
	}
	if dev.Outdated {
		if dev.Online && dev.RemoteUpdateCapable {
			return act.Translate("Update available"), styles.ToneWarning, true
		}
		return act.Translate("Outdated"), styles.ToneNeutral, true
	}
	return "", styles.ToneNeutral, false
}

func renderRemoteUpdateBanner(c *ui.Context, tok styles.Tokens, st uibridge.AppState, act uibridge.Actions, reduceMotion bool) {
	f := st.RemoteUpdateFleet
	if f.OutdatedCount == 0 && f.UpdatingCount == 0 {
		return
	}
	ui.Row(c).WidthPercent(100).Justify(ui.Center).Padding(4, 20, 4, 20).Shrink(0).Children(func() {
		ui.Row(c).WidthPercent(100).MaxWidth(1160).Children(func() {
			kit.Card(c, tok, 10, 14, 10, func() {
				ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(10).Children(func() {
					ui.Icon(c, icons.SVG(icons.Download)).Size(float32(icons.SizeMD), float32(icons.SizeMD)).TextColor(tok.ColorWarning).Shrink(0)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						var title string
						if f.OutdatedCount > 0 && f.TargetVersion != "" {
							title = fmt.Sprintf(act.Translate("%d target hosts have a newer version (v%s)"), f.OutdatedCount, f.TargetVersion)
						} else if f.OutdatedCount > 0 {
							title = fmt.Sprintf(act.Translate("%d target hosts have a newer version"), f.OutdatedCount)
						} else {
							title = fmt.Sprintf(act.Translate("Updating %d target hosts…"), f.UpdatingCount)
						}
						ui.Text(c, title).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary).SingleLine().TruncateMiddle()

						var sub string
						if f.UpdatingCount > 0 && f.UpdatableOnlineCount > 0 {
							sub = fmt.Sprintf(act.Translate("%d updating · %d online ready for one-click update"), f.UpdatingCount, f.UpdatableOnlineCount)
						} else if f.UpdatingCount > 0 {
							sub = act.Translate("Hosts will reconnect automatically after applying the verified update.")
						} else if f.UpdatableOnlineCount < f.OutdatedCount {
							sub = fmt.Sprintf(act.Translate("%d online ready now; offline or package-managed hosts can update later."), f.UpdatableOnlineCount)
						} else {
							sub = act.Translate("All outdated hosts are online and ready for signed one-click update.")
						}
						ui.Text(c, sub).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine().TruncateMiddle()
					})

					if f.UpdatableOnlineCount > 0 {
						lbl := fmt.Sprintf(act.Translate("Update all (%d)"), f.UpdatableOnlineCount)
						if f.Busy {
							lbl = act.Translate("Sending…")
						}
						kit.PrimaryButton(c, tok, lbl, kit.ButtonOpts{
							Icon:         icons.Download,
							Height:       34,
							Radius:       styles.RadiusSM,
							Disabled:     f.Busy,
							ReduceMotion: reduceMotion,
						}, act.UpdateAllRemoteDevices)
					} else if f.UpdatingCount > 0 {
						kit.StatusPill(c, tok, fmt.Sprintf(act.Translate("Updating (%d)"), f.UpdatingCount), styles.ToneAccent, true)
					}
				})
			}).WidthPercent(100)
		})
	})
}

func renderInspectorRemoteUpdateStrip(c *ui.Context, tok styles.Tokens, st uibridge.AppState, dev uibridge.DeviceSummary, act uibridge.Actions, reduceMotion bool) {
	if dev.IsLocal || dev.IsExternal || (!dev.Controllable && !dev.IsWoLRelay) {
		return
	}
	pillLbl, pillTone, showPill := deviceUpdatePillVisual(dev, act)
	inFlight := isUpdatePhaseInFlight(dev.UpdatePhase)
	canTrigger := dev.Outdated && dev.Online && dev.RemoteUpdateCapable && !inFlight && !dev.UpdateBusy
	if !showPill && !canTrigger {
		return
	}
	kit.Groove(c, tok, 8, 12, 8, styles.RadiusMD, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				verLine := act.Translate("Host version")
				if dev.AppVersion != "" {
					verLine = fmt.Sprintf("v%s", dev.AppVersion)
				}
				if target := st.RemoteUpdateFleet.TargetVersion; target != "" && dev.Outdated {
					verLine = fmt.Sprintf("%s → v%s", verLine, target)
				}
				ui.Text(c, verLine).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary).SingleLine()
				if dev.UpdateError != "" && (dev.UpdatePhase == "failed" || dev.UpdatePhase == "skipped") {
					ui.Text(c, dev.UpdateError).FontSize(styles.TextXS).TextColor(tok.ColorDanger).LineHeight(1.35)
				} else if dev.Outdated && dev.Online && !dev.RemoteUpdateCapable {
					ui.Text(c, act.Translate("Needs one local update before remote one-click update is available.")).
						FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).LineHeight(1.35)
				}
			})
			if canTrigger {
				btnLbl := act.Translate("Update host")
				if target := st.RemoteUpdateFleet.TargetVersion; target != "" {
					btnLbl = fmt.Sprintf(act.Translate("Update to v%s"), target)
				}
				kit.KeycapButton(c, tok, btnLbl, kit.ButtonOpts{
					Icon:         icons.Download,
					Height:       32,
					Disabled:     dev.UpdateBusy,
					ReduceMotion: reduceMotion,
				}, func() {
					act.UpdateRemoteDevice(dev.ID)
				})
			} else if showPill {
				kit.StatusPill(c, tok, pillLbl, pillTone, inFlight)
			}
		})
	})
}

func formatDeviceVersionField(dev uibridge.DeviceSummary, act uibridge.Actions) string {
	if strings.TrimSpace(dev.AppVersion) != "" {
		return "v" + strings.TrimSpace(dev.AppVersion)
	}
	if dev.Online && !dev.IsLocal && !dev.IsExternal && (dev.Controllable || dev.IsWoLRelay) {
		return act.Translate("Legacy")
	}
	return "—"
}
