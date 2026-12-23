package main

import (
	"fmt"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

func (cs *controllerSession) updateHostVideoStats(stats *protocol.HostVideoStats) {
	if cs == nil || stats == nil {
		return
	}
	prev := cs.hostVideoStats.Load()
	cp := *stats
	cs.hostVideoStats.Store(&cp)
	cs.hostVideoStatsAt.Store(time.Now().UnixNano())
	if prev == nil || prev.Encoder != cp.Encoder {
		cs.markUIStateDirty()
	}
	if isSoftwareAV1EncoderName(cp.Encoder) && !cs.codecPrompt.promptedOrDismissed.Load() {
		if isSoftwareAV1Starving(&cp) || !cs.codecPrompt.startupChecked.Swap(true) {
			cs.updateSessionUI(cs.maybeOpenSoftwareAV1Prompt)
		}
	}
}

func (cs *controllerSession) clearHostVideoStats() {
	if cs == nil {
		return
	}
	cs.hostVideoStats.Store(nil)
	cs.hostVideoStatsAt.Store(0)
}

func (cs *controllerSession) hostVideoStatsDiagnosticLine(now time.Time) string {
	if cs == nil {
		return ""
	}
	stats := cs.hostVideoStats.Load()
	if stats == nil || (stats.Encoder == "" && stats.EncodeFPS == 0) {
		return ""
	}
	var age time.Duration
	if ts := cs.hostVideoStatsAt.Load(); ts > 0 {
		age = now.Sub(time.Unix(0, ts))
		if age < 0 {
			age = 0
		}
	}
	return formatHostVideoStatsLine(stats, age)
}

func formatHostVideoStatsLine(stats *protocol.HostVideoStats, age time.Duration) string {
	if stats == nil || (stats.Encoder == "" && stats.EncodeFPS == 0) {
		return ""
	}
	var parts []string
	enc := stats.Encoder
	if enc == "" {
		enc = "unknown"
	}
	header := fmt.Sprintf("`%s`", enc)
	if stats.Capture != "" {
		if stats.Serialized {
			header += fmt.Sprintf(" (`%s`, serialized)", stats.Capture)
		} else {
			header += fmt.Sprintf(" (`%s`)", stats.Capture)
		}
	} else if stats.Serialized {
		header += " (serialized)"
	}
	parts = append(parts, header)

	if stats.EncodeFPS > 0 || stats.CaptureFPS > 0 || stats.RepeatFPS > 0 {
		fpsPart := fmt.Sprintf("%.1f fps", stats.EncodeFPS)
		if stats.TargetFPS > 0 {
			fpsPart += fmt.Sprintf(" / %d target", stats.TargetFPS)
		}
		if stats.CaptureFPS > 0 || stats.RepeatFPS > 0 || stats.EmptyPackets > 0 {
			fpsPart += fmt.Sprintf(" (fresh %.1f / repeat %.1f, empty %d", stats.CaptureFPS, stats.RepeatFPS, stats.EmptyPackets)
			if stats.PipeDropped > 0 {
				fpsPart += fmt.Sprintf(", pipeDrop %d", stats.PipeDropped)
			}
			fpsPart += ")"
		} else if stats.PipeDropped > 0 {
			fpsPart += fmt.Sprintf(" (pipeDrop %d)", stats.PipeDropped)
		}
		parts = append(parts, fpsPart)
	}
	if stats.EncodeMeanMs > 0 || stats.EncodeP95Ms > 0 {
		parts = append(parts, fmt.Sprintf("encode %.1f / %.1f ms (mean / p95)", stats.EncodeMeanMs, stats.EncodeP95Ms))
	}
	if stats.CaptureMeanMs > 0 {
		parts = append(parts, fmt.Sprintf("capture %.1f ms", stats.CaptureMeanMs))
	}
	if stats.BitrateKbps > 0 {
		parts = append(parts, fmt.Sprintf("target %.1f Mbps", float64(stats.BitrateKbps)/1000.0))
	}
	line := "- **Host Encoder**: " + strings.Join(parts, " · ")
	if age >= 8*time.Second {
		line += fmt.Sprintf(" (updated %s ago)", age.Round(time.Second))
	}
	return line
}

func (cs *controllerSession) hostCaptureDiagnosticHint() string {
	if cs == nil {
		return ""
	}
	return hostCaptureDiagnosticHintForStats(cs.hostVideoStats.Load())
}

func hostCaptureDiagnosticHintForStats(stats *protocol.HostVideoStats) string {
	if stats == nil {
		return ""
	}
	capMode := strings.ToLower(strings.TrimSpace(stats.Capture))
	if capMode == "" {
		return ""
	}
	if capMode == "gdi" || strings.HasPrefix(capMode, "gdi-") || capMode == "gdigrab" {
		return tr("Host DXGI GPU capture is unavailable and fell back to GDI CPU compatibility capture (2K/4K real FPS is limited by Windows BitBlt). Reset the display driver (Win+Ctrl+Shift+B), reboot the remote PC, or install the DeskPeer Virtual Display Driver to restore 60+ fps GPU zero-copy.")
	}
	return ""
}
