package session

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// renderDesktopDiagToggle draws the merged telemetry + diagnostics keycap and
// paints the trailing "RTT 14ms" segment with the latency health tone, so a
// relay detour or congested uplink reads at a glance (L-029: same font size,
// same weight as the rest of the label; only the color changes).
func renderDesktopDiagToggle(c *ui.Context, tok styles.Tokens, label string, st uibridge.SessionState, act uibridge.SessionActions, reduceMotion bool) {
	main, rtt := splitCompactMetaLabel(label)
	active := st.Diagnostics.Open
	kind := styles.SurfaceKeycap
	fg := tok.ColorTextPrimary
	if active {
		kind = styles.SurfacePrimary
		fg = tok.ColorTextOnPrimary
	}
	if rtt == "" {
		sessionTooltip(c, tok, act, renderToolbarToggleButton(c, tok, act, label, icons.Activity, 0, active, false, reduceMotion, act.ToggleDiagnostics).
			Label(act.Translate("Diagnostics")), act.Translate("Diagnostics"))
		return
	}

	btn := ui.ButtonBase(c).
		Label(act.Translate("Diagnostics")).
		Height(28).
		Padding(0, 12).
		Gap(6).
		Radius(styles.RadiusSM).
		Center().
		Shrink(0)
	if !active {
		motion.ApplyTactilePose(btn, btn.Hovered(), btn.Pressed(), reduceMotion)
		motion.ApplySurfaceTransition(btn, reduceMotion)
	}
	sessionTooltip(c, tok, act, btn, act.Translate("Diagnostics"))
	styles.ApplySurface(btn, tok, kind, btn.Hovered() && !active, btn.Focused()).Children(func() {
		ui.Icon(c, icons.SVG(icons.Activity)).Size(float32(icons.SizeSM), float32(icons.SizeSM)).TextColor(fg)
		motion.ApplyNumericTransition(ui.Text(c, main).FontSize(styles.TextSM).FontWeight(500).TextColor(fg).SingleLine(), reduceMotion)
		ui.Text(c, "·").FontSize(styles.TextSM).FontWeight(500).TextColor(fg).SingleLine()
		// The keycap ticks resolution/FPS/path every second: roll the changing
		// characters the same way the drawer's metric wells do, so the two read
		// as one instrument (LESSONS L-028: only glyphs move, the keycap keeps
		// its width).
		motion.ApplyNumericTransition(ui.Text(c, localizedN4RTTLabel(act, rtt)).FontSize(styles.TextSM).FontWeight(600).TextColor(compactRTTStyleTone(tok, st.CompactRTTRange, active)).SingleLine(), reduceMotion)
	})
	if btn.Clicked() && act.ToggleDiagnostics != nil {
		act.ToggleDiagnostics()
	}
}

// localizedN4RTTLabel replaces only the ASCII "RTT" word so the number and unit
// stay identical while the label follows the session locale.
func localizedN4RTTLabel(act uibridge.SessionActions, segment string) string {
	value := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(segment), "RTT"))
	if value == "" {
		return act.Translate("RTT")
	}
	return act.Translate("RTT") + " " + value
}

// splitCompactMetaLabel cuts "1440p · 30fps · P2P · RTT 14ms" into the transport
// prefix and the latency segment for two-tone rendering.
func splitCompactMetaLabel(label string) (main, rtt string) {
	const sep = " · RTT "
	idx := strings.LastIndex(label, sep)
	if idx < 0 {
		return label, ""
	}
	main = label[:idx]
	rtt = "RTT " + strings.TrimSpace(label[idx+len(sep):])
	return main, rtt
}

// compactRTTStyleTone maps the bridge's latency bucket to N4 tokens. The active
// (pressed) keycap keeps the on-primary color for contrast.
func compactRTTStyleTone(tok styles.Tokens, rttRange uint8, active bool) ui.Color {
	if active {
		return tok.ColorTextOnPrimary
	}
	switch rttRange {
	case 1:
		return styles.ResolveTone(tok, styles.ToneSuccess).FG
	case 2:
		return styles.ResolveTone(tok, styles.ToneWarning).FG
	case 3:
		return styles.ResolveTone(tok, styles.ToneDanger).FG
	default:
		return tok.ColorTextPrimary
	}
}
