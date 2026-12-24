package main

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/netlink"
	"syngnat.top/deskpeer/internal/protocol"
)

func (cs *controllerSession) applyVideoCodecChoice(idx int) {
	if cs == nil {
		return
	}
	opts, codecs, _, _ := cs.codecUIState()
	if idx < 0 || idx >= len(opts) || idx >= len(codecs) || opts[idx].Disabled {
		return
	}
	chosen := codecs[idx]
	cs.mu.Lock()
	prevChoices := append([]protocol.VideoCodec(nil), cs.videoCodecChoices...)
	prevIdx := cs.videoCodecIndex
	prevPref := cs.preferredVideoCodec
	cs.videoCodecChoices = allDesktopUIVideoCodecs()
	cs.videoCodecIndex = idx
	cs.preferredVideoCodec = chosen
	hasControl := cs.channels.Control != nil || cs.mediaConnected.Load()
	cs.mu.Unlock()
	if hasControl {
		if err := cs.sendVideoSettingsErr(); err != nil {
			cs.mu.Lock()
			cs.videoCodecChoices = prevChoices
			cs.videoCodecIndex = prevIdx
			cs.preferredVideoCodec = prevPref
			cs.mu.Unlock()
			msg := tr("Control channel not ready; setting not sent.")
			cs.status = msg
			cs.showSessionToast(msg, badgeDanger)
			return
		}
	}
	label := codecDisplayLabel(chosen)
	cs.status = tr("Codec: ") + label
	cs.codecPrompt.explicitChoice.Store(true)
	if cs.app != nil {
		codecName := string(chosen)
		cs.app.setCodecExplicitPreference(codecName)
		cs.app.settingsCodecIdx = codecIndex(codecName)
		cs.app.accountPrefs.DefaultCodec = codecName
		cs.app.persistSettingsChange(func(next *client.AccountPreferences) {
			next.DefaultCodec = codecName
		})
	}
	if chosen == protocol.VideoCodecAV1 {
		cs.maybeOpenSoftwareAV1Prompt()
	} else if cs.codecPrompt.open {
		cs.codecPrompt.open = false
		cs.markUIStateDirty()
	}
}

func (cs *controllerSession) applyVideoResolutionChoice(idx int) {
	if cs == nil || idx < 0 || idx >= len(cs.resolutionPresets) || cs.videoResolutionIndex == idx {
		return
	}
	prevIdx := cs.videoResolutionIndex
	cs.videoResolutionIndex = idx
	hasControl := cs.controlDataChannel() != nil || cs.mediaConnected.Load()
	if hasControl {
		if err := cs.sendVideoSettingsErr(); err != nil {
			cs.videoResolutionIndex = prevIdx
			msg := tr("Control channel not ready; setting not sent.")
			cs.status = msg
			cs.showSessionToast(msg, badgeDanger)
			return
		}
	}
	cs.status = fmt.Sprintf(tr("Resolution: %s"), cs.resolutionPresets[idx].Name)
	cs.maybeOpenSoftwareAV1Prompt()
}

func (cs *controllerSession) applyVideoFPSChoice(idx int) {
	if cs == nil {
		return
	}
	if idx < 0 || idx >= len(protocol.VideoFPSOptions) {
		idx = protocol.FPSIndex(60)
	}
	prevIdx := cs.videoFPSIndex
	cs.videoFPSIndex = idx
	hasControl := cs.controlDataChannel() != nil || cs.mediaConnected.Load()
	if hasControl {
		if err := cs.sendVideoSettingsErr(); err != nil {
			cs.videoFPSIndex = prevIdx
			msg := tr("Control channel not ready; setting not sent.")
			cs.status = msg
			cs.showSessionToast(msg, badgeDanger)
			return
		}
	}
	cs.status = fmt.Sprintf(tr("Frame rate: %d fps"), protocol.VideoFPSOptions[cs.videoFPSIndex])
	cs.maybeOpenSoftwareAV1Prompt()
}

const tightTURNRelayCapKbps = 6000

func turnVideoPayloadCapKbps(relayCapKbps int) int {
	if relayCapKbps > 0 && relayCapKbps <= tightTURNRelayCapKbps {
		return relayCapKbps * 85 / 100
	}
	return relayCapKbps
}

func sessionBitrateRange(relayCapKbps, p2pMaxMbps, p2pAutoMbps int) (minMbps, maxMbps, autoMbps int) {
	if p2pMaxMbps < desktopBitrateMinMbps {
		p2pMaxMbps = desktopBitrateMaxMbps
	}
	if relayCapKbps <= 0 {
		return desktopBitrateMinMbps, p2pMaxMbps, min(p2pAutoMbps, p2pMaxMbps)
	}
	relayMaxMbps := max(1, turnVideoPayloadCapKbps(relayCapKbps)/1000)
	maxMbps = min(p2pMaxMbps, min(desktopBitrateMaxMbps, relayMaxMbps))
	if maxMbps < 1 {
		maxMbps = 1
	}
	minMbps = desktopBitrateMinMbps
	if maxMbps <= minMbps {
		minMbps = 1
	}
	autoKbps := max(1000, relayCapKbps*7/8)
	autoMbps = clampInt((autoKbps+500)/1000, minMbps, maxMbps)
	if autoMbps > p2pAutoMbps {
		autoMbps = p2pAutoMbps
	}
	return minMbps, maxMbps, autoMbps
}

func formatTURNBitrateCapLabel(relayCapKbps, maxSliderMbps int) string {
	effectiveKbps := min(relayCapKbps, maxSliderMbps*1000)
	if relayCapKbps > 0 && (relayCapKbps <= tightTURNRelayCapKbps || relayCapKbps < maxSliderMbps*1000+1000) {
		effectiveKbps = relayCapKbps
	}
	if effectiveKbps%1000 == 0 {
		return fmt.Sprintf("TURN ≤ %d Mbps", effectiveKbps/1000)
	}
	return fmt.Sprintf("TURN ≤ %.1f Mbps", float64(effectiveKbps)/1000.0)
}

// formatFPSControlTooltip explains the frame-rate ceiling the user can
// actually expect: the relay node's own cap, and whether this device can
// hardware-decode the active codec. Without the second half, a 200 Mbps relay
// plus a 120 fps request looks broken on machines that only software-decode
// AV1 at 1440p.
func formatFPSControlTooltip(relayCapKbps int, nodeLabel string, hardwareDecode bool) string {
	var b string
	if relayCapKbps > 0 {
		maxFPS := 120
		if relayCapKbps < 16000 {
			maxFPS = 60
		}
		node := strings.TrimSpace(nodeLabel)
		if node == "" {
			node = tr("TURN relay")
		}
		b = trf("Current TURN relay %s (%s Mbps) supports up to %d fps.", node, formatRelayMbps(relayCapKbps), maxFPS)
	} else {
		b = tr("Up to 120 fps on P2P (60 fps default).")
	}
	if !hardwareDecode {
		b += " " + tr("This device has no hardware decoder for the active codec, so software decoding may not sustain 120 fps.")
	}
	b += " " + tr("Presented FPS is also capped by the local display refresh rate.")
	return b
}

func formatRelayMbps(kbps int) string {
	if kbps <= 0 {
		return "0"
	}
	if kbps%1000 == 0 {
		return fmt.Sprintf("%d", kbps/1000)
	}
	return fmt.Sprintf("%.1f", float64(kbps)/1000)
}

func (cs *controllerSession) fpsControlTooltip() string {
	if cs == nil {
		return tr("Up to 120 fps on P2P (60 fps default).")
	}
	relayCapKbps := cs.activeTURNBitrateCapKbps()
	node := ""
	if relayCapKbps > 0 && cs.app != nil {
		node = cs.app.turnNodeDisplayName(cs.turnHost)
	}
	return formatFPSControlTooltip(relayCapKbps, node, cs.activeCodecHardwareDecodeAvailable())
}

func (cs *controllerSession) activeCodecHardwareDecodeAvailable() bool {
	if cs == nil {
		return true
	}
	codec := cs.effectiveSelectedOrActiveCodec()
	if codec == protocol.VideoCodecAuto {
		return true
	}
	device, ok := desktopHardwareDecodeDevice(codec)
	return ok && strings.TrimSpace(device) != ""
}

func bitratePresetSteps(minMbps, maxSliderMbps int) []int {
	if maxSliderMbps < minMbps {
		return nil
	}
	var raw []int
	switch {
	case maxSliderMbps <= 4:
		for m := max(1, minMbps); m <= maxSliderMbps; m++ {
			raw = append(raw, m)
		}
	case maxSliderMbps <= 16:
		raw = []int{4, 8, maxSliderMbps}
	default:
		raw = []int{8, 24, 50, maxSliderMbps}
	}
	seen := make(map[int]bool, len(raw))
	out := make([]int, 0, len(raw))
	for _, m := range raw {
		if m < minMbps || m > maxSliderMbps || seen[m] {
			continue
		}
		seen[m] = true
		out = append(out, m)
	}
	return out
}

func (cs *controllerSession) effectiveSessionMaxBitrateKbps() int {
	if cs == nil || cs.app == nil {
		return 0
	}
	relayCapKbps := cs.activeTURNBitrateCapKbps()
	videoCapKbps := turnVideoPayloadCapKbps(relayCapKbps)
	if relayCapKbps > 0 && relayCapKbps <= desktopBitrateMinMbps*1000 {
		if cs.relayBitrateCapMbps > 0 {
			return min(cs.relayBitrateCapMbps*1000, videoCapKbps)
		}
		return 0
	}
	if cs.app.accountPrefs.BitrateCapMbps > 0 {
		kbps := cs.app.accountPrefs.BitrateCapMbps * 1000
		if videoCapKbps > 0 && kbps > videoCapKbps {
			return videoCapKbps
		}
		return kbps
	}
	return 0
}

func (cs *controllerSession) applyBitrateCapMbps(mbps int) {
	if cs == nil || cs.app == nil {
		return
	}
	a := cs.app
	relayCapKbps := cs.activeTURNBitrateCapKbps()
	minMbps, maxMbps, autoMbps := sessionBitrateRange(relayCapKbps, a.effectiveMaxBitrateMbps(), a.effectiveAutoBitrateMbps())
	cs.bitrateSliderDirty = false
	a.bitrateSliderDirty = false
	lowBWRelay := relayCapKbps > 0 && relayCapKbps <= desktopBitrateMinMbps*1000

	prevRelayCap := cs.relayBitrateCapMbps
	prevSettingsBitrate := a.settingsBitrateMbps
	prevPrefCap := a.accountPrefs.BitrateCapMbps

	var nextStatus string
	var persistVal int
	shouldPersist := !lowBWRelay
	if mbps <= 0 {
		cs.relayBitrateCapMbps = 0
		a.settingsBitrateMbps = autoMbps
		if !lowBWRelay {
			a.accountPrefs.BitrateCapMbps = 0
		}
		nextStatus = trf("Bitrate: Auto (%d Mbps)", autoMbps)
		persistVal = 0
	} else {
		clamped := clampInt(mbps, minMbps, maxMbps)
		a.settingsBitrateMbps = clamped
		if lowBWRelay {
			cs.relayBitrateCapMbps = clamped
		} else {
			a.accountPrefs.BitrateCapMbps = clamped
		}
		nextStatus = trf("Bitrate: %d Mbps", clamped)
		persistVal = clamped
	}

	hasControl := cs.controlDataChannel() != nil || cs.mediaConnected.Load()
	if hasControl {
		if err := cs.sendVideoSettingsErr(); err != nil {
			cs.relayBitrateCapMbps = prevRelayCap
			a.settingsBitrateMbps = prevSettingsBitrate
			a.accountPrefs.BitrateCapMbps = prevPrefCap
			msg := tr("Control channel not ready; setting not sent.")
			cs.status = msg
			cs.showSessionToast(msg, badgeDanger)
			return
		}
	}
	cs.status = nextStatus
	if shouldPersist {
		a.persistSettingsChange(func(next *client.AccountPreferences) {
			next.BitrateCapMbps = persistVal
		})
	}
}

func (cs *controllerSession) bitrateDisplaySnapshot() (curMbps, minMbps, maxMbps, midMbps int, isAuto bool, linkLabel string) {
	minMbps = desktopBitrateMinMbps
	maxMbps = desktopBitrateMaxMbps
	midMbps = desktopBitrateAutoMbps
	curMbps = desktopBitrateAutoMbps
	isAuto = true
	if cs == nil || cs.app == nil {
		return
	}
	a := cs.app
	linkInfo := a.localLinkSnapshot()
	detectedLinkMbps := netlink.ClampLinkMbps(linkInfo.SpeedMbps)
	p2pMaxMbps := a.effectiveMaxBitrateMbps()
	p2pAutoMbps := a.effectiveAutoBitrateMbps()
	relayCapKbps := cs.activeTURNBitrateCapKbps()
	minMbps, maxMbps, midMbps = sessionBitrateRange(relayCapKbps, p2pMaxMbps, p2pAutoMbps)

	if relayCapKbps > 0 {
		lowBWRelay := relayCapKbps <= desktopBitrateMinMbps*1000
		if lowBWRelay {
			isAuto = cs.relayBitrateCapMbps <= 0 && !cs.bitrateSliderDirty
			if cs.bitrateSliderDirty {
				curMbps = clampInt(cs.bitrateSliderDraftMbps, minMbps, maxMbps)
			} else if cs.relayBitrateCapMbps > 0 {
				curMbps = clampInt(cs.relayBitrateCapMbps, minMbps, maxMbps)
			} else {
				curMbps = midMbps
			}
		} else {
			isAuto = a.accountPrefs.BitrateCapMbps <= 0 && !cs.bitrateSliderDirty
			if cs.bitrateSliderDirty {
				curMbps = clampInt(cs.bitrateSliderDraftMbps, minMbps, maxMbps)
			} else if a.accountPrefs.BitrateCapMbps <= 0 {
				curMbps = midMbps
			} else {
				curMbps = clampInt(a.accountPrefs.BitrateCapMbps, minMbps, maxMbps)
			}
		}
		linkLabel = formatTURNBitrateCapLabel(relayCapKbps, maxMbps)
		return
	}

	isAuto = a.accountPrefs.BitrateCapMbps <= 0 && !cs.bitrateSliderDirty
	if !cs.bitrateSliderDirty {
		curMbps = a.effectiveBitrateForPref(a.accountPrefs.BitrateCapMbps)
	} else {
		curMbps = clampInt(cs.bitrateSliderDraftMbps, minMbps, maxMbps)
	}
	linkLabel = trf("Link %s", netlink.FormatSpeed(detectedLinkMbps))
	if strings.TrimSpace(linkInfo.Interface) != "" {
		linkLabel += " · " + linkInfo.Interface
	}
	return
}

func (cs *controllerSession) renderSessionBitrateSection(c *ui.Context, p palette) {
	if cs == nil || cs.app == nil {
		return
	}
	a := cs.app
	curMbps, minMbps, maxSliderMbps, autoBitrateMbps, isAuto, linkText := cs.bitrateDisplaySnapshot()
	ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
		ui.Row(c).WidthPercent(100).Gap(5).AlignItems(ui.Center).Children(func() {
			tText(c, "Bitrate Cap").FontSize(11).FontWeight(600).TextColor(p.TextMuted).SingleLine().Shrink(0)
			ui.Box(c).Padding(2, 6).Radius(999).Background(p.NeutralBadgeBG).Border(1, p.NeutralBadgeBorder).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, linkText).FontSize(9.5).FontWeight(600).TextColor(p.TextMuted).SingleLine()
			})
			headerIconButton(c, p, refreshSVG, "Re-detect link bandwidth", a.refreshLocalLinkSpeedAsync)
			ui.Box(c).Grow(1)
			ui.Text(c, fmt.Sprintf("%d Mbps", curMbps)).FontSize(11.5).FontWeight(700).TextColor(p.Accent).SingleLine().Shrink(0)
			if isAuto {
				ui.Box(c).Padding(2, 5).Radius(999).Background(p.AccentSoft).Border(1, p.AccentSoftBorder).Shrink(0).Children(func() {
					tText(c, "Auto").FontSize(9.5).FontWeight(600).TextColor(p.AccentOnSurface).SingleLine()
				})
			}
		})

		sliderVal := float64(curMbps)
		sliderEl := ui.SliderBase(c, &sliderVal, float64(minMbps), float64(maxSliderMbps)).
			Step(1).WidthPercent(100).Height(22).PaddingX(8).Label(tr("Bitrate Cap"))
		sliderEl.Draw(func(painter *ui.Painter, rect ui.Rect) {
			trackX := rect.X + 8
			trackW := max(rect.W-16, 1)
			trackY := rect.Y + rect.H*0.5 - 3
			span := max(float64(maxSliderMbps-minMbps), 1)
			ratio := clampF32(float32((sliderVal-float64(minMbps))/span), 0, 1)
			autoRatio := clampF32(float32((float64(autoBitrateMbps)-float64(minMbps))/span), 0, 1)
			thumbX, autoX := trackX+trackW*ratio, trackX+trackW*autoRatio

			painter.Fill(ui.Rect{X: trackX, Y: trackY, W: trackW, H: 6}, p.TrackBG, 3)
			painter.Stroke(ui.Rect{X: trackX, Y: trackY, W: trackW, H: 6}, p.BorderStrong, 3, 1)
			if fillW := thumbX - trackX; fillW > 0 {
				painter.Fill(ui.Rect{X: trackX, Y: trackY, W: fillW, H: 6}, p.Accent, 3)
			}
			painter.Fill(ui.Rect{X: autoX - 1, Y: trackY - 3, W: 2, H: 12}, p.BorderStrong, 1)
			thumbBG := p.CardBG
			if p.Dark {
				thumbBG = p.FlatThumbBG
			}
			painter.Fill(ui.Rect{X: thumbX - 7, Y: rect.Y + rect.H*0.5 - 7, W: 14, H: 14}, thumbBG, 7)
			painter.Stroke(ui.Rect{X: thumbX - 7, Y: rect.Y + rect.H*0.5 - 7, W: 14, H: 14}, p.Accent, 7, 2)
		})
		if sliderEl.Changed() {
			draft := clampInt(int(math.Round(sliderVal)), minMbps, maxSliderMbps)
			cs.bitrateSliderDraftMbps = draft
			cs.bitrateSliderDirty = true
		}
		if cs.bitrateSliderDirty && !sliderEl.Pressed() {
			cs.applyBitrateCapMbps(cs.bitrateSliderDraftMbps)
		}

		type bitratePreset struct {
			mbps  int
			label string
			auto  bool
		}
		presets := []bitratePreset{{mbps: 0, label: tr("Auto"), auto: true}}
		seen := map[int]bool{}
		for _, step := range bitratePresetSteps(minMbps, maxSliderMbps) {
			if seen[step] {
				continue
			}
			seen[step] = true
			presets = append(presets, bitratePreset{mbps: step, label: fmt.Sprintf("%dM", step)})
		}
		labels := make([]string, len(presets))
		selectedIdx := -1
		for idx, item := range presets {
			labels[idx] = item.label
			if (item.auto && isAuto) || (!item.auto && !isAuto && curMbps == item.mbps) {
				selectedIdx = idx
			}
		}
		ui.Row(c).WidthPercent(100).Children(func() {
			sessionChoiceBar(c, p, labels, selectedIdx, "", func(idx int) {
				if idx < 0 || idx >= len(presets) {
					return
				}
				if presets[idx].auto {
					cs.applyBitrateCapMbps(0)
				} else {
					cs.applyBitrateCapMbps(presets[idx].mbps)
				}
			})
		})
	})
}
