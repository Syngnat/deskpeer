package main

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/motion"
)

const (
	localCursorHintMinRTTMs   = 50.0
	localCursorToggleSubtitle = "Recommended: 0 ms local hardware pointer. Turning off adds link lag over relay."
)

// localCursorLagHintForState returns a user-facing hint when Local cursor is
// turned off on a relay or higher-latency (>= 50 ms RTT) interactive desktop
// session, where viewing the remote cursor baked into the video stream adds a
// full network RTT of pointer lag.
func localCursorLagHintForState(localCursor, mouseAllowed, localViewOnly, relativeLocked, relayActive bool, rttMs float64) string {
	if localCursor || !mouseAllowed || localViewOnly || relativeLocked {
		return ""
	}
	if !relayActive && rttMs < localCursorHintMinRTTMs {
		return ""
	}
	if rttMs >= 1 {
		return fmt.Sprintf(
			tr("Remote video cursor adds ~%d ms link lag over this connection. Enable Local cursor for 0 ms native hardware pointer feel."),
			int(math.Round(rttMs)),
		)
	}
	return tr("Remote video cursor feels sluggish over relay connections. Enable Local cursor for 0 ms native hardware pointer feel.")
}

func (cs *controllerSession) liveRTTMsForHint() float64 {
	if cs == nil {
		return 0
	}
	if us := cs.measuredRTTMicros.Load(); us > 0 {
		return float64(us) / 1000.0
	}
	snap, _, _ := cs.telemetrySnapshot()
	return snap.RTTMs
}

func (cs *controllerSession) localCursorDiagnosticHint() string {
	if cs == nil || cs.ended.Load() || !cs.firstFrameReady.Load() || cs.isNonDesktopMode() || cs.isFileManagerOpen() {
		return ""
	}
	relay := cs.forceRelay || cs.videoRelayActive.Load()
	return localCursorLagHintForState(
		cs.localCursorEnabled(),
		cs.permissionSnapshot().Mouse,
		cs.localViewOnly.Load(),
		cs.isRelativeMouseLocked(),
		relay,
		cs.liveRTTMsForHint(),
	)
}

func (cs *controllerSession) localCursorBannerHint() string {
	if cs == nil || cs.localCursorHintDismissed.Load() || cs.shouldShowRemoteScreenLockBanner() {
		return ""
	}
	return cs.localCursorDiagnosticHint()
}

func (cs *controllerSession) enableLocalCursorFromHint() {
	if cs == nil {
		return
	}
	cs.localCursorHintDismissed.Store(false)
	if !cs.localCursorEnabled() {
		cs.toggleLocalCursor()
	}
	cs.markUIStateDirty()
	cs.requestStageFocus()
	cs.showSessionToast(tr("Local cursor shown"), badgeSuccess)
}

func (cs *controllerSession) dismissLocalCursorHint() {
	if cs == nil {
		return
	}
	cs.localCursorHintDismissed.Store(true)
	cs.markUIStateDirty()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) render12TLocalCursorHintBanner(c *ui.Context, p palette, stageOverlayVisible bool) {
	if cs == nil || cs.ended.Load() || stageOverlayVisible || cs.isNonDesktopMode() || cs.isFileManagerOpen() {
		return
	}
	hint := cs.localCursorBannerHint()
	if hint == "" {
		return
	}
	wrap := ui.Column(c).WidthPercent(100).Shrink(0)
	motion.ApplyCollapseTransition(wrap, "12t-local-cursor-hint-banner", reduceMotion12T(c)).Children(func() {
		ui.Row(c).WidthPercent(100).Shrink(0).Padding(7, 12).Gap(8).AlignItems(ui.Center).Background(p.WarningSoft).Children(func() {
			ui.Icon(c, alertSVG).Size(15, 15).TextColor(p.Warning)
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, tr("Local cursor is off")+" · "+hint).
					FontSize(12).LineHeight(1.35).TextColor(p.Text)
			})
			sessionToolButton(c, p, tr("Enable local cursor"), true, false, false, cs.enableLocalCursorFromHint).Height(26)
			sessionToolButton(c, p, tr("Dismiss"), false, false, false, cs.dismissLocalCursorHint).Height(26)
		})
		ui.Box(c).Height(1).WidthPercent(100).Shrink(0).Background(p.WarningBorder)
	})
}
