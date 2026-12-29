package main

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
)

const maxRTTHistoryPoints = 60

func (cs *controllerSession) telemetryLoop() {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	prevRoundedRTT := -1
	for {
		select {
		case <-cs.done:
			return
		case now := <-ticker.C:
			if cs.closed.Load() || cs.peer == nil {
				return
			}
			// Track relay→P2P (or P2P→relay) transitions so the cold-start
			// reorder floor and diagnostics follow the pair actually carrying
			// media, not only the pair selected at connect time.
			if pair, err := cs.peer.SelectedCandidatePair(); err == nil && pair != nil {
				cs.wanDirectActive.Store(isWANDirectCandidatePair(pair))
			}
			snap := cs.peer.CollectTelemetry()
			cs.telemetryMu.Lock()
			if !cs.prevSampleAt.IsZero() && snap.BytesReceived >= cs.prevBytes {
				dt := now.Sub(cs.prevSampleAt).Seconds()
				if dt > 0 {
					cs.bitrateMbps = float64(snap.BytesReceived-cs.prevBytes) * 8.0 / dt / 1_000_000.0
				}
			}
			cs.prevBytes = snap.BytesReceived
			cs.prevSampleAt = now
			cs.telemetry = snap
			if snap.RTTMs > 0 {
				cs.measuredRTTMicros.Store(int64(snap.RTTMs * 1000))
				cs.rttHistory = append(cs.rttHistory, snap.RTTMs)
				if len(cs.rttHistory) > maxRTTHistoryPoints {
					cs.rttHistory = cs.rttHistory[len(cs.rttHistory)-maxRTTHistoryPoints:]
				}
			}
			if snap.JitterMs >= 0 && !math.IsInf(snap.JitterMs, 0) {
				cs.measuredJitterMicros.Store(int64(snap.JitterMs * 1000))
			}
			open := cs.diagnosticsOpen.Load()
			cs.telemetryMu.Unlock()
			cs.telemetryVersion.Add(1)

			// videoDisplayLoop is the single authoritative writer of paired
			// (decodedFPS, renderedFPS) while frames are flowing, preventing
			// split-window mismatches (e.g. 83 / 59 fps). Only zero both here
			// when the stream itself (decoded frames, not the UI presentation)
			// has genuinely stalled for >= 2s: an occluded/held window keeps
			// decoding and videoDisplayLoop already reports presented=0 then.
			fpsChanged := false
			statusText := ""
			if cs.videoDecodeStalled(now) {
				prevMeasured := cs.hasMeasuredFPS.Swap(true)
				prevFPS := cs.renderedFPS.Swap(0)
				cs.decodedFPS.Store(0)
				fpsChanged = !prevMeasured || prevFPS != 0
				cs.mu.Lock()
				codec := cs.activeVideoCodec
				width, height := cs.videoSettings.Width, cs.videoSettings.Height
				cs.mu.Unlock()
				if codec != protocol.VideoCodecAuto && width > 0 && height > 0 {
					statusText = fmt.Sprintf("%s stream: 0 fps · %dx%d", strings.ToUpper(string(codec)), width, height)
				}
			}
			curRoundedRTT := -1
			if snap.RTTMs > 0 {
				curRoundedRTT = int(math.Round(snap.RTTMs))
			}
			// The compact top-bar meta shows the same RTT, so a desktop session
			// must repaint when it changes even though its status line does not.
			rttChanged := curRoundedRTT > 0 && curRoundedRTT != prevRoundedRTT
			firstRTT := curRoundedRTT > 0 && prevRoundedRTT <= 0
			if statusText != "" {
				cs.statusStallOverwritten.Store(true)
				_ = cs.shouldRepaintDirectChrome(now, true, 0, curRoundedRTT)
				if curRoundedRTT > 0 {
					prevRoundedRTT = curRoundedRTT
				}
				cs.markUIStateDirty()
				cs.updateSessionUI(func() {
					if cs.app != nil && cs.app.hasSession(cs) {
						cs.status = statusText
					}
				})
			} else if cs.isActiveTab() && (open || fpsChanged || rttChanged || (curRoundedRTT > 0 && cs.directDisplayActive())) {
				if fpsChanged {
					cs.statusStallOverwritten.Store(true)
				}
				shouldPaint := false
				if open || fpsChanged || !cs.directDisplayActive() {
					if curRoundedRTT > 0 {
						_ = cs.shouldRepaintDirectChrome(now, true, -1, curRoundedRTT)
					}
					shouldPaint = true
				} else if curRoundedRTT > 0 {
					// On Route B direct display, evaluate against the last
					// actually painted RTT (not a prematurely-advanced
					// prevRoundedRTT) so first RTT renders immediately and any
					// throttled RTT jump converges once the 5s window opens.
					shouldPaint = cs.shouldRepaintDirectChrome(now, firstRTT, -1, curRoundedRTT)
				}
				if shouldPaint {
					if curRoundedRTT > 0 {
						prevRoundedRTT = curRoundedRTT
					}
					cs.updateSessionUI(func() {})
				}
			}
		}
	}
}

func (cs *controllerSession) telemetrySnapshot() (session.TelemetrySnapshot, []float64, float64) {
	cs.telemetryMu.Lock()
	defer cs.telemetryMu.Unlock()
	hist := make([]float64, len(cs.rttHistory))
	copy(hist, cs.rttHistory)
	return cs.telemetry, hist, cs.bitrateMbps
}

func (cs *controllerSession) showSessionToast(msg string, tone badgeTone) {
	msg = strings.TrimSpace(msg)
	if cs == nil || msg == "" {
		return
	}
	cs.updateSessionUI(func() {
		cs.sessionToastSeq++
		seq := cs.sessionToastSeq
		cs.sessionToastText = msg
		cs.sessionToastTextAtomic.Store(msg)
		cs.sessionToastTone = tone
		go func() {
			time.Sleep(3200 * time.Millisecond)
			cs.updateSessionUI(func() {
				if cs.sessionToastSeq == seq {
					cs.sessionToastText = ""
					cs.sessionToastTextAtomic.Store("")
				}
			})
		}()
	})
}

func (cs *controllerSession) sendCtrlAltDel() {
	if cs == nil {
		return
	}
	seq := []struct {
		action string
		key    string
		code   uint32
	}{
		{"down", "control", uint32(ui.CodeControlLeft)},
		{"down", "alt", uint32(ui.CodeAltLeft)},
		{"down", "delete", uint32(ui.CodeDelete)},
		{"up", "delete", uint32(ui.CodeDelete)},
		{"up", "alt", uint32(ui.CodeAltLeft)},
		{"up", "control", uint32(ui.CodeControlLeft)},
	}
	for _, ev := range seq {
		cs.sendInput(input.Event{
			Type:   "key",
			Action: ev.action,
			Key:    ev.key,
			Code:   ev.code,
		})
	}
	cs.showSessionToast(tr("Sent Ctrl+Alt+Del"), badgeAccent)
}

func (cs *controllerSession) activeVideoCodecLabel() string {
	if cs == nil {
		return "—"
	}
	cs.mu.Lock()
	codec := cs.activeVideoCodec
	cs.mu.Unlock()
	if codec == "" || codec == protocol.VideoCodecAuto {
		codec = cs.currentVideoCodecPreference()
	}
	label := strings.ToUpper(string(codec))
	if label == "" {
		return "—"
	}
	if cs.videoChroma444Active.Load() {
		label += " 4:4:4"
	}
	return label
}

func (cs *controllerSession) diagnosticsMarkdownReport() string {
	snap, _, mbps := cs.telemetrySnapshot()
	codecLabel := cs.activeVideoCodecLabel()
	lossPct := 0.0
	totalPkts := float64(snap.PacketsReceived) + float64(snap.PacketsLost)
	if totalPkts > 0 {
		lossPct = float64(snap.PacketsLost) * 100.0 / totalPkts
	}
	mode := "P2P Direct"
	if cs.forceRelay || snap.RelayActive {
		mode = "TURN Relay"
	}
	targetName := cs.targetName
	if targetName == "" {
		targetName = cs.targetID
	}
	fp := client.FormatPublicKeyFingerprint(cs.targetPublicKey)

	var b strings.Builder
	b.WriteString("# DeskPeer Session Diagnostics\n\n")
	b.WriteString(fmt.Sprintf("- **Session ID**: `%s`\n", cs.id))
	b.WriteString(fmt.Sprintf("- **Target**: %s (`%s`, `%s`)\n", targetName, cs.targetID, cs.targetPlatform))
	b.WriteString(fmt.Sprintf("- **Remote Ed25519 Fingerprint**: `%s`\n", fp))
	b.WriteString(fmt.Sprintf("- **Transport**: %s\n", mode))
	b.WriteString(fmt.Sprintf("- **Active Codec**: `%s`\n", codecLabel))
	if hostLine := cs.hostVideoStatsDiagnosticLine(time.Now()); hostLine != "" {
		b.WriteString(hostLine + "\n")
	}
	if capHint := cs.hostCaptureDiagnosticHint(); capHint != "" {
		b.WriteString(fmt.Sprintf("- **Capture Hint**: %s\n", capHint))
	}
	qOverflows, decErrs, lastDecErr := cs.nativeDecodeStats()
	if decErrs > 0 || qOverflows > 0 || lastDecErr != "" {
		decLine := fmt.Sprintf("- **Decoder**: `%s` (queueOverflow=%d, decErr=%d", cs.decoderModeDiagnostic(), qOverflows, decErrs)
		if lastDecErr != "" {
			decLine += fmt.Sprintf(", lastErr=%q", lastDecErr)
		}
		b.WriteString(decLine + ")\n")
	} else {
		b.WriteString(fmt.Sprintf("- **Decoder**: `%s`\n", cs.decoderModeDiagnostic()))
	}
	presStats, hasPresenter := cs.presenterStatsSnapshot()
	directLabel := "inactive"
	if cs.directDisplayActive() {
		directLabel = "active"
	}
	if hasPresenter && presStats.Backend != "" {
		b.WriteString(fmt.Sprintf("- **Direct Display**: %s (`%s`)\n", directLabel, presStats.Backend))
	} else {
		b.WriteString(fmt.Sprintf("- **Direct Display**: %s\n", directLabel))
	}
	if hasPresenter {
		pLine := fmt.Sprintf("- **Presenter Stats**: presented=%d, zeroCopy=%d, fallback=%d, dropped=%d",
			presStats.PresentedFrames, presStats.ZeroCopyFrames, presStats.FallbackFrames, presStats.DroppedFrames)
		if presStats.LastError != "" {
			pLine += fmt.Sprintf(" (lastErr=%q)", presStats.LastError)
		}
		b.WriteString(pLine + "\n")
	}
	if w, h := cs.remoteFrameSize(); w > 0 && h > 0 {
		if targetFPS := int(cs.targetVideoFPSAtomic.Load()); targetFPS > 0 {
			b.WriteString(fmt.Sprintf("- **Stream Resolution**: `%dx%d @ %d fps`\n", w, h, targetFPS))
		} else {
			b.WriteString(fmt.Sprintf("- **Stream Resolution**: `%dx%d`\n", w, h))
		}
	}
	if refreshLine := cs.displayRefreshDiagnosticLine(); refreshLine != "" {
		b.WriteString(refreshLine + "\n")
	}
	b.WriteString(fmt.Sprintf("- **Fit Mode**: `%s`\n", fitModeName(cs.fitMode)))
	b.WriteString(fmt.Sprintf("- **RTT / Jitter / Loss**: %.1f ms / %.2f ms / %.2f%%\n", snap.RTTMs, snap.JitterMs, lossPct))
	b.WriteString(fmt.Sprintf("- **Inbound Video Bitrate**: %.2f Mbps\n", mbps))
	if cs.hasMeasuredFPS.Load() {
		presFPS := max(0, int(cs.renderedFPS.Load()))
		decFPS := max(0, int(cs.decodedFPS.Load()))
		if decFPS > 0 {
			b.WriteString(fmt.Sprintf("- **Video FPS (Presented / Decoded)**: %d / %d fps\n", presFPS, decFPS))
		} else {
			b.WriteString(fmt.Sprintf("- **Video FPS**: %d fps\n", presFPS))
		}
	}
	// Stream/control health: separates "static desktop, encoder idle" (no
	// frames but everything else healthy) from a real stall (frames missing
	// while channels are wedged), the two very different 0 fps reports.
	nowReport := time.Now()
	if lastDec := cs.lastDecodedFrameAt.Load(); lastDec > 0 {
		age := nowReport.Sub(time.Unix(0, lastDec)).Round(100 * time.Millisecond)
		state := "flowing"
		if cs.videoDecodeStalled(nowReport) {
			state = "stalled"
		} else if age >= time.Second {
			state = "idle"
		}
		b.WriteString(fmt.Sprintf("- **Video Stream**: %s (last decoded frame %s ago)\n", state, age))
	}
	waitKF := cs.videoWaitingKeyframe.Load()
	waitReason := cs.videoWaitingKeyframeReasonSnapshot()
	if waitKF {
		waitDur := ""
		if since := cs.videoWaitingKeyframeSince.Load(); since > 0 {
			waitDur = nowReport.Sub(time.Unix(0, since)).Round(100 * time.Millisecond).String()
		}
		switch {
		case waitReason != "" && waitDur != "":
			b.WriteString(fmt.Sprintf("- **Waiting Keyframe**: true (reason=%s, waiting %s)\n", waitReason, waitDur))
		case waitReason != "":
			b.WriteString(fmt.Sprintf("- **Waiting Keyframe**: true (reason=%s)\n", waitReason))
		case waitDur != "":
			b.WriteString(fmt.Sprintf("- **Waiting Keyframe**: true (waiting %s)\n", waitDur))
		default:
			b.WriteString("- **Waiting Keyframe**: true\n")
		}
	} else if waitReason != "" {
		b.WriteString(fmt.Sprintf("- **Waiting Keyframe**: false (lastReason=%s)\n", waitReason))
	} else {
		b.WriteString("- **Waiting Keyframe**: false\n")
	}
	channelState := func(dc *webrtc.DataChannel) string {
		if dc == nil {
			return "nil"
		}
		return fmt.Sprintf("%s (%d B)", dc.ReadyState(), dc.BufferedAmount())
	}
	pongState := "never"
	if pongAt := cs.lastControlPongUnixNano.Load(); pongAt > 0 {
		pongState = nowReport.Sub(time.Unix(0, pongAt)).Round(100*time.Millisecond).String() + " ago"
	}
	b.WriteString(fmt.Sprintf("- **Input / Control Channel**: %s / %s; control pong %s\n",
		channelState(cs.channels.Input), channelState(cs.channels.Control), pongState))
	ptrCh, usePointer := cs.pointerMoveChannel()
	ptrBuf := uint64(0)
	if ptrCh != nil {
		ptrBuf = ptrCh.BufferedAmount()
	}
	ptrCadence := cs.currentPointerMoveInterval(usePointer, ptrBuf)
	if usePointer {
		b.WriteString(fmt.Sprintf("- **Pointer Channel**: %s (pointer, cadence %s)\n",
			channelState(ptrCh), ptrCadence))
	} else {
		rawPtr := cs.rawPointerDataChannel()
		b.WriteString(fmt.Sprintf("- **Pointer Channel**: %s (input-fallback via %s, cadence %s)\n",
			channelState(rawPtr), channelState(ptrCh), ptrCadence))
	}
	b.WriteString(fmt.Sprintf("- **Cursor Mode**: local=%t, remoteHidden=%t, relative=%t\n",
		cs.localCursorEnabled(), cs.remoteCursorHiddenSnapshot(), cs.isRelativeMouseLocked()))
	// P0: per-stage inbound latency, mean / p95. This is what turns "it feels
	// laggy" into a specific hop to attack.
	if timings := cs.videoTimings.snapshot(); timings.Samples > 0 {
		b.WriteString(fmt.Sprintf("- **Pipeline Latency (arrive → decode / decode → stage / stage → display)**: %s / %s / %s (mean / p95)\n",
			formatPipelineTiming(timings.DecodeMs, timings.DecodeP95Ms),
			formatPipelineTiming(timings.StageMs, timings.StageP95Ms),
			formatPipelineTiming(timings.DisplayMs, timings.DisplayP95Ms)))
		b.WriteString(fmt.Sprintf("- **Frame → Display**: %s (mean / p95)\n",
			formatPipelineTiming(timings.FrameToDisplayMs, timings.FrameToDisplayP95Ms)))
	}
	panel := cs.displayPanelInfo()
	if scalePct := int(cs.lastRenderScalePct.Load()); scalePct > 0 {
		if panel.IsVirtuallyDownscaled() {
			netPct := max(1, int(math.Round(float64(scalePct)*panel.VirtualDownscaleRatio())))
			b.WriteString(fmt.Sprintf("- **Display Scale**: %d%% (backing %dx%d -> native panel %dx%d, net %d%%)\n",
				scalePct, panel.BackingW, panel.BackingH, panel.NativeW, panel.NativeH, netPct))
		} else {
			b.WriteString(fmt.Sprintf("- **Display Scale**: %d%%\n", scalePct))
		}
	}
	if hint := cs.clarityDiagnosticHint(int(cs.lastRenderScalePct.Load())); hint != "" {
		b.WriteString(fmt.Sprintf("- **Clarity Hint**: %s\n", hint))
	}
	if hint := cs.localCursorDiagnosticHint(); hint != "" {
		b.WriteString(fmt.Sprintf("- **Cursor Hint**: %s\n", hint))
	}
	if snap.LocalCandidate != "" || snap.RemoteCandidate != "" {
		b.WriteString(fmt.Sprintf("- **Selected ICE Pair**: `%s` <-> `%s`\n", snap.LocalCandidate, snap.RemoteCandidate))
	}
	if snap.TURNRelayBytes > 0 {
		b.WriteString(fmt.Sprintf("- **TURN Relay Bytes**: %d\n", snap.TURNRelayBytes))
	}
	b.WriteString(fmt.Sprintf("- **Generated At**: %s\n", time.Now().Format(time.RFC3339)))
	return b.String()
}

func (cs *controllerSession) copyDiagnosticsReport() bool {
	if cs == nil {
		return false
	}
	report := cs.diagnosticsMarkdownReport()
	if err := cs.clipboardBackendOrDefault().Write(clipboard.KindText, []byte(report)); err != nil {
		cs.showSessionToast(tr("Copy failed"), badgeDanger)
		return false
	}
	cs.showSessionToast(tr("Diagnostics copied to clipboard"), badgeSuccess)
	return true
}

// renderScaleSnapshot computes the live physical viewport scale percentage and
// drawn physical pixel dimensions for the active video frame, accounting for
// HiDPI / Retina display backing scale factor (DPR).
func (cs *controllerSession) renderScaleSnapshot(c *ui.Context) (pct, drawW, drawH int) {
	if cs == nil || cs.bitmap == nil || c == nil {
		return 0, 0, 0
	}
	bounds := cs.screen.Bounds(c)
	w, h := cs.remoteFrameSize()
	if bounds.W <= 0 || bounds.H <= 0 || w <= 0 || h <= 0 {
		return 0, 0, 0
	}
	if cs.fitMode == sessionFitActual {
		cs.lastRenderScalePct.Store(100)
		return 100, w, h
	}
	dpr := cs.displayScaleFactor()
	physW := float64(bounds.W) * dpr
	physH := float64(bounds.H) * dpr
	scaleX := physW / float64(w)
	scaleY := physH / float64(h)
	scale := math.Min(scaleX, scaleY)
	pct = max(1, int(math.Round(scale*100)))
	if cs.fitMode == sessionFitFill {
		drawW = max(1, int(math.Round(physW)))
		drawH = max(1, int(math.Round(physH)))
	} else {
		drawW = max(1, int(math.Round(float64(w)*scale)))
		drawH = max(1, int(math.Round(float64(h)*scale)))
	}
	cs.lastRenderScalePct.Store(int32(pct))
	return pct, drawW, drawH
}

func formatRenderScaleLabel(pct, drawW, drawH int) string {
	if pct <= 0 {
		return "—"
	}
	if drawW > 0 && drawH > 0 {
		return fmt.Sprintf("%d%% (%dx%d)", pct, drawW, drawH)
	}
	return fmt.Sprintf("%d%%", pct)
}

func fitModeName(mode int) string {
	switch mode {
	case sessionFitActual:
		return "1:1 Actual"
	case sessionFitFill:
		return "Fill"
	default:
		return "Fit"
	}
}

func (cs *controllerSession) clarityDiagnosticHint(scalePct int) string {
	if cs == nil {
		return ""
	}
	narrowTURN := cs.sharpTextDisabledForRelay()
	return clarityDiagnosticHintForPanel(narrowTURN, cs.activeTURNBitrateCapKbps(), scalePct, cs.displayPanelInfo())
}

func clarityDiagnosticHintForState(narrowTURN bool, relayCapKbps, scalePct int) string {
	return clarityDiagnosticHintForPanel(narrowTURN, relayCapKbps, scalePct, capture.DisplayPanelInfo{})
}

func clarityDiagnosticHintForPanel(narrowTURN bool, relayCapKbps, scalePct int, panel capture.DisplayPanelInfo) string {
	scaledDown := scalePct > 0 && scalePct < 95
	scaledUp := scalePct > 115
	if narrowTURN {
		capMbps := float64(relayCapKbps) / 1000.0
		if scaledDown {
			if capMbps > 0 {
				return fmt.Sprintf(tr("TURN relay (%.1f Mbps cap, 4:4:4 off) and %d%% window scale reduce text sharpness. Switch to P2P or maximize."), capMbps, scalePct)
			}
			return fmt.Sprintf(tr("TURN relay (4:4:4 off) and %d%% window scale reduce text sharpness. Switch to P2P or maximize."), scalePct)
		}
		if capMbps > 0 {
			return fmt.Sprintf(tr("TURN relay caps bandwidth at %.1f Mbps and disables 4:4:4. Switch to P2P in Settings for sharper text."), capMbps)
		}
		return tr("TURN relay limits bandwidth and disables 4:4:4. Switch to P2P in Settings for sharper text.")
	}
	if panel.IsVirtuallyDownscaled() {
		return fmt.Sprintf(tr("macOS scaled HiDPI renders %dx%d and downscales to your %dx%d native panel (GPU sharp scaling active). Switch display to native %dx%d for 1:1 text clarity."),
			panel.BackingW, panel.BackingH, panel.NativeW, panel.NativeH, panel.NativeW, panel.NativeH)
	}
	if scaledDown {
		return fmt.Sprintf(tr("Window scaled to %d%% — maximize or enter fullscreen for 1:1 sharpness."), scalePct)
	}
	if scaledUp {
		return fmt.Sprintf(tr("Video upscaled to %d%% (GPU sharp scaling active) — match remote resolution or use 1:1 Actual for native pixels."), scalePct)
	}
	return ""
}

// diagnosticsDrawer renders D11: collapsible 368px live WebRTC telemetry, 60s RTT sparkline, fingerprint & export.
func (cs *controllerSession) diagnosticsDrawer(c *ui.Context, p palette) {
	if cs == nil || !cs.diagnosticsOpen.Load() {
		return
	}
	snap, hist, mbps := cs.telemetrySnapshot()
	scalePct, drawW, drawH := cs.renderScaleSnapshot(c)
	scaleLabel := formatRenderScaleLabel(scalePct, drawW, drawH)
	clarityHint := cs.clarityDiagnosticHint(scalePct)
	cursorHint := cs.localCursorDiagnosticHint()
	lossPct := 0.0
	if total := float64(snap.PacketsReceived) + float64(snap.PacketsLost); total > 0 {
		lossPct = float64(snap.PacketsLost) * 100.0 / total
	}
	fp := client.FormatPublicKeyFingerprint(cs.targetPublicKey)

	drawer := ui.Column(c).
		Width(368).
		HeightPercent(100).
		Shrink(0).
		Background(p.SidebarBG).
		Border(1, p.Border).
		Padding(14, 14).
		Gap(10)
	motion.ApplyDrawerTransition(drawer, "12t-diag-drawer", reduceMotion12T(c)).Children(func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
			tText(c, "Diagnostics / PIN").FontSize(13).FontWeight(700).TextColor(p.Text)
			ui.Box(c).Grow(1)
			if snap.RelayActive || cs.forceRelay {
				pillBadge(c, p, "TURN Relay", badgeNeutral)
			} else {
				pillBadge(c, p, "P2P Direct", badgeSuccess)
			}
		})
		ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)

		ui.Scroll(c).Grow(1).WidthPercent(100).Children(func() {
			ui.Column(c).WidthPercent(100).Gap(10).Children(func() {
				// 2x2 Metrics Grid
				ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
					diagMetricCard(c, p, "RTT", fmt.Sprintf("%.1f ms", snap.RTTMs), p.Accent)
					diagMetricCard(c, p, "Jitter", fmt.Sprintf("%.2f ms", snap.JitterMs), p.Text)
				})
				ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
					diagMetricCard(c, p, "Packet Loss", fmt.Sprintf("%.2f%%", lossPct), p.Text)
					diagMetricCard(c, p, "Bitrate", fmt.Sprintf("%.1f Mbps", mbps), p.Success)
				})
				if cursorHint != "" {
					cursorWrap := ui.Column(c).WidthPercent(100)
					motion.ApplyCollapseTransition(cursorWrap, "12t-diag-cursor-hint", reduceMotion12T(c)).Children(func() {
						elevatedCard(c, p, 10, 12, 6, func() {
							tText(c, "Local cursor is off").FontSize(12).FontWeight(700).TextColor(p.Warning)
							ui.Text(c, cursorHint).FontSize(12).LineHeight(1.4).TextColor(p.TextMuted)
							sessionToolButton(c, p, tr("Enable local cursor"), true, false, false, cs.enableLocalCursorFromHint).Height(28)
						})
					})
				}

				// 60s Live RTT Sparkline
				elevatedCard(c, p, 10, 12, 6, func() {
					tText(c, "Live 60s RTT Sparkline").FontSize(10.5).FontWeight(700).TextColor(p.TextMuted)
					ui.Box(c).WidthPercent(100).Height(72).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).Draw(func(painter *ui.Painter, rect ui.Rect) {
						if len(hist) < 2 {
							return
						}
						maxV := 20.0
						for _, v := range hist {
							if v > maxV {
								maxV = v
							}
						}
						pts := make([][2]float32, 0, len(hist))
						padX := float32(6)
						padY := float32(8)
						w := max(rect.W-padX*2, 1)
						h := max(rect.H-padY*2, 1)
						for i, v := range hist {
							x := rect.X + padX + float32(i)*w/float32(max(len(hist)-1, 1))
							y := rect.Y + rect.H - padY - float32(v/maxV)*h
							pts = append(pts, [2]float32{x, y})
						}
						painter.StrokePolyline(pts, 2.0, p.Accent)
					})
				})

				// P0 pipeline timings: where the milliseconds actually go between a
				// completed access unit and the pixels on screen. Mean / p95 per stage,
				// so a spike is visible without averaging it away.
				if timings := cs.videoTimings.snapshot(); timings.Samples > 0 {
					elevatedCard(c, p, 10, 12, 6, func() {
						tText(c, "Pipeline latency (mean / p95)").FontSize(10.5).FontWeight(700).TextColor(p.TextMuted)
						inspectorMeta(c, p, "Arrive → decode", formatPipelineTiming(timings.DecodeMs, timings.DecodeP95Ms))
						inspectorMeta(c, p, "Decode → stage", formatPipelineTiming(timings.StageMs, timings.StageP95Ms))
						inspectorMeta(c, p, "Stage → display", formatPipelineTiming(timings.DisplayMs, timings.DisplayP95Ms))
						inspectorMeta(c, p, "Frame → display", formatPipelineTiming(timings.FrameToDisplayMs, timings.FrameToDisplayP95Ms))
						// Note: the diagnostics drawer is a sibling of the video stage
						// and does not occlude it; UIThreadOnly means GPU direct
						// display has not handled any timing samples yet.
						if timings.UIThreadOnly {
							ui.Text(c, tr("Measured on the UI-thread fallback path; GPU direct display is currently inactive.")).
								FontSize(10).LineHeight(1.35).TextColor(p.Warning)
						}
					})
				}

				// Selected ICE Pair & Crypto Fingerprint
				elevatedCard(c, p, 10, 12, 6, func() {
					tText(c, "Security & ICE").FontSize(10.5).FontWeight(700).TextColor(p.TextMuted)
					inspectorMeta(c, p, "Decoder", cs.decoderModeDiagnostic())
					inspectorMeta(c, p, "Refresh rate", cs.displayRefreshDrawerLabel())
					inspectorMeta(c, p, "Display scale", scaleLabel)
					inspectorMeta(c, p, "Fingerprint", "Ed25519 "+fp)
					if snap.LocalCandidate != "" {
						inspectorMeta(c, p, "Local ICE", snap.LocalCandidate)
					}
					if snap.RemoteCandidate != "" {
						inspectorMeta(c, p, "Remote ICE", snap.RemoteCandidate)
					}
					if snap.TURNRelayBytes > 0 {
						inspectorMeta(c, p, "TURN Bytes", fmt.Sprintf("%d B", snap.TURNRelayBytes))
					}
				})
				if clarityHint != "" {
					hintWrap := ui.Column(c).WidthPercent(100)
					motion.ApplyCollapseTransition(hintWrap, "12t-diag-clarity-hint", reduceMotion12T(c)).Children(func() {
						elevatedCard(c, p, 10, 12, 4, func() {
							tText(c, "Clarity hint").FontSize(10.5).FontWeight(700).TextColor(p.Warning)
							ui.Text(c, clarityHint).FontSize(11).LineHeight(1.4).TextColor(p.TextMuted)
						})
					})
				}
			})
		})

		c.Key("12t-diag-copy-btn")
		primaryButton(c, p, "Copy diagnostics", copySVG, false, func() {
			cs.copyDiagnosticsReport()
		}).WidthPercent(100).Height(34)
	})
}

func diagMetricCard(c *ui.Context, p palette, label, value string, fg ui.Color) {
	rm := reduceMotion12T(c)
	card := ui.Column(c).Grow(1).Padding(9, 10).Radius(9).Background(p.CardBG).Border(1, p.Border).Gap(2)
	motion.ApplySurfaceTransition(card, rm)
	card.Children(func() {
		ui.Text(c, tr(label)).FontSize(10).TextColor(p.TextMuted)
		motion.ApplyNumericTransition(ui.Text(c, value).FontSize(14).FontWeight(700).TextColor(fg), rm)
	})
}
