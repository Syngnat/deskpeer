package main

import (
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/protocol"
)

type sessionCodecPromptState struct {
	open                bool
	dismissed           bool
	width               int
	height              int
	fps                 int
	explicitChoice      atomic.Bool
	startupChecked      atomic.Bool
	promptedOrDismissed atomic.Bool
}

const (
	// High-load software AV1 threshold: 2560x1440 @ 90 fps (~331.8M px/s) or
	// 3840x2160 @ 60 fps (~497.7M px/s). Below this (e.g. 1080p60 or 2K60),
	// keep the subtle inline Display popover suggestion without interrupting.
	highLoadSoftwareAV1PixelRate = int64(2560) * 1440 * 90
)

func isHighLoadSoftwareAV1(width, height, fps int) bool {
	if width <= 0 || height <= 0 || fps <= 0 {
		return false
	}
	pixels := int64(width) * int64(height)
	if pixels >= 3840*2160 && fps >= 60 {
		return true
	}
	return pixels*int64(fps) >= highLoadSoftwareAV1PixelRate
}

func isSoftwareEncoderName(name string) bool {
	base := strings.ToLower(strings.TrimSpace(name))
	if idx := strings.IndexByte(base, '/'); idx >= 0 {
		base = base[:idx]
	}
	switch base {
	case "libsvtav1", "libaom-av1", "libvpx-vp9", "libvpx":
		return true
	default:
		return false
	}
}

func isSoftwareAV1EncoderName(name string) bool {
	base := strings.ToLower(strings.TrimSpace(name))
	if idx := strings.IndexByte(base, '/'); idx >= 0 {
		base = base[:idx]
	}
	switch base {
	case "libsvtav1", "libaom-av1":
		return true
	default:
		return false
	}
}

func isHardwareAV1EncoderName(name string) bool {
	base := strings.ToLower(strings.TrimSpace(name))
	if idx := strings.IndexByte(base, '/'); idx >= 0 {
		base = base[:idx]
	}
	switch base {
	case "av1_nvenc", "av1_qsv", "av1_amf", "av1_mf", "av1_vaapi":
		return true
	default:
		return false
	}
}

// isHostCodecHardwareEncoded reports whether the remote host encodes codec in
// hardware (hw=true) or CPU software (hw=false), along with whether the host's
// encoding backend for that codec is known. Legacy hosts that omit
// HardwareEncoders stay unknown for non-active AV1 so RTX 40/50 hosts are never
// mislabeled as software.
func (cs *controllerSession) isHostCodecHardwareEncoded(codec protocol.VideoCodec) (hw bool, known bool) {
	if cs == nil {
		return false, false
	}
	norm := protocol.NormalizeVideoCodec(codec)
	if norm == protocol.VideoCodecAuto {
		return false, false
	}
	if remoteCaps := cs.remoteVideoCapsSnapshot(); remoteCaps != nil && len(remoteCaps.HardwareEncoders) > 0 {
		return remoteCaps.HasHardwareEncoder(norm), true
	}
	switch norm {
	case protocol.VideoCodecHEVC, protocol.VideoCodecH264:
		// Route B enforces OS/GPU native hardware encoding on DeskPeer hosts.
		return true, true
	case protocol.VideoCodecVP9, protocol.VideoCodecVP8:
		return false, true
	case protocol.VideoCodecAV1:
		if stats := cs.hostVideoStats.Load(); stats != nil && stats.Encoder != "" {
			cs.mu.Lock()
			active := cs.activeVideoCodec
			cs.mu.Unlock()
			if active == protocol.VideoCodecAV1 {
				if isSoftwareAV1EncoderName(stats.Encoder) {
					return false, true
				}
				if isHardwareAV1EncoderName(stats.Encoder) {
					return true, true
				}
			}
		}
		return false, false
	default:
		return false, false
	}
}

func (cs *controllerSession) canSwitchToHardwareHEVC() bool {
	if cs == nil {
		return false
	}
	cs.mu.Lock()
	negotiated := cs.effectiveNegotiatedCodecsLocked()
	cs.mu.Unlock()
	if !protocol.VideoCodecSupported(protocol.VideoCodecHEVC, negotiated) || cs.isNativeDecodeBlocked(protocol.VideoCodecHEVC) {
		return false
	}
	hw, known := cs.isHostCodecHardwareEncoded(protocol.VideoCodecHEVC)
	return !known || hw
}

func (cs *controllerSession) codecRecommendationState() (recommendHEVC bool, message string) {
	if cs == nil {
		return false, ""
	}
	target := cs.effectiveSelectedOrActiveCodec()
	hw, known := cs.isHostCodecHardwareEncoded(target)
	if !known || hw || !cs.canSwitchToHardwareHEVC() {
		return false, ""
	}
	if target == protocol.VideoCodecAV1 {
		return true, tr("Remote host encodes AV1 on CPU (software), which can drop frames at high resolution or refresh rates. Hardware HEVC is available.")
	}
	return true, trf("Remote host encodes %s on CPU (software). Switch to hardware HEVC for smoother frame rates.", codecDisplayLabel(target))
}

func (cs *controllerSession) currentRequestedStreamMode() (codec protocol.VideoCodec, width, height, fps int) {
	if cs == nil {
		return protocol.VideoCodecAuto, 0, 0, 0
	}
	if settings, ok := cs.currentVideoSettings(); ok {
		codec = protocol.NormalizeVideoCodec(settings.Codec)
		if codec == protocol.VideoCodecAuto {
			codec = cs.effectiveSelectedOrActiveCodec()
		}
		return codec, settings.Width, settings.Height, settings.FPS
	}
	cs.mu.Lock()
	codec = protocol.NormalizeVideoCodec(cs.preferredVideoCodec)
	width, height, fps = cs.videoSettings.Width, cs.videoSettings.Height, cs.videoSettings.FPS
	cs.mu.Unlock()
	if codec == protocol.VideoCodecAuto {
		codec = cs.effectiveSelectedOrActiveCodec()
	}
	return codec, width, height, fps
}

func isSoftwareAV1Starving(stats *protocol.HostVideoStats) bool {
	if stats == nil || !isSoftwareAV1EncoderName(stats.Encoder) || stats.TargetFPS < 30 {
		return false
	}
	if stats.PipeDropped > 0 && (stats.EncodeFPS <= 0 || stats.EncodeFPS < float64(stats.TargetFPS)*0.85) {
		return true
	}
	threshold := float64(stats.TargetFPS) * 0.65
	if stats.CaptureFPS >= 10 && stats.EncodeFPS < threshold {
		return true
	}
	return stats.EncodeFPS >= 4 && stats.EncodeFPS < threshold
}

func (cs *controllerSession) shouldPromptSoftwareAV1Switch(codec protocol.VideoCodec, width, height, fps int) bool {
	if cs == nil || cs.codecPrompt.dismissed {
		return false
	}
	if protocol.NormalizeVideoCodec(codec) != protocol.VideoCodecAV1 {
		return false
	}
	highLoad := isHighLoadSoftwareAV1(width, height, fps)
	starving := isSoftwareAV1Starving(cs.hostVideoStats.Load())
	if !highLoad && !starving {
		return false
	}
	hw, known := cs.isHostCodecHardwareEncoded(protocol.VideoCodecAV1)
	if !known || hw {
		return false
	}
	return cs.canSwitchToHardwareHEVC()
}

func (cs *controllerSession) maybeOpenSoftwareAV1Prompt() {
	if cs == nil {
		return
	}
	codec, width, height, fps := cs.currentRequestedStreamMode()
	if !cs.shouldPromptSoftwareAV1Switch(codec, width, height, fps) {
		return
	}
	cs.closeAllSessionPopovers()
	cs.codecPrompt.open = true
	cs.codecPrompt.promptedOrDismissed.Store(true)
	cs.codecPrompt.width = width
	cs.codecPrompt.height = height
	cs.codecPrompt.fps = fps
	cs.markUIStateDirty()
}

func (cs *controllerSession) softwareAV1PromptDetail() string {
	if cs == nil {
		return ""
	}
	w, h, fps := cs.codecPrompt.width, cs.codecPrompt.height, cs.codecPrompt.fps
	if w <= 0 || h <= 0 || fps <= 0 {
		_, w, h, fps = cs.currentRequestedStreamMode()
	}
	if w > 0 && h > 0 && fps > 0 {
		return trf("The remote host does not have a hardware AV1 encoder and is encoding %dx%d @ %d fps on CPU. Switching to hardware HEVC avoids frame drops and high CPU load.", w, h, fps)
	}
	return tr("The remote host does not have a hardware AV1 encoder and is encoding AV1 on CPU. Switching to hardware HEVC avoids frame drops and high CPU load.")
}

func (cs *controllerSession) switchToHardwareHEVC() {
	if cs == nil {
		return
	}
	cs.codecPrompt.open = false
	cs.displayPopoverOpen = false
	if cs.canSwitchToHardwareHEVC() {
		cs.applyVideoCodecChoice(uiVideoCodecIndex(protocol.VideoCodecHEVC))
		cs.mu.Lock()
		switched := cs.preferredVideoCodec == protocol.VideoCodecHEVC
		cs.mu.Unlock()
		if switched {
			cs.showSessionToast(tr("Switched to hardware HEVC"), badgeSuccess)
		}
	}
	cs.markUIStateDirty()
}

func (cs *controllerSession) dismissSoftwareAV1Prompt() {
	if cs == nil {
		return
	}
	cs.codecPrompt.open = false
	cs.codecPrompt.dismissed = true
	cs.codecPrompt.promptedOrDismissed.Store(true)
	cs.markUIStateDirty()
}

func (cs *controllerSession) render12TCodecRecommendRow(c *ui.Context, p palette) {
	recommendHEVC, msg := cs.codecRecommendationState()
	if !recommendHEVC || msg == "" {
		return
	}
	ui.Column(c).
		Key("12t-codec-sw-recommend").
		WidthPercent(100).
		Padding(7, 9).
		Gap(6).
		Radius(8).
		Background(p.WarningSoft).
		Border(1, p.WarningBorder).
		Children(func() {
			ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Start).Children(func() {
				ui.Icon(c, alertSVG).Size(13, 13).TextColor(p.Warning).Shrink(0)
				ui.Text(c, msg).FontSize(11).LineHeight(1.35).TextColor(p.Text).Grow(1).Shrink(1)
			})
			ui.Row(c).WidthPercent(100).Justify(ui.End).Children(func() {
				sessionCompactPillButton(c, p, nil, "Switch to hardware HEVC", "Switch to hardware HEVC", false, true, false, false, cs.switchToHardwareHEVC).Height(24)
			})
		})
}

func (cs *controllerSession) render12TSoftwareAV1PromptModal(c *ui.Context, p palette) {
	if cs != nil && cs.app != nil {
		cs.app.portForwardModalForSession(c, p, cs.id)
	}
	if cs == nil || !cs.codecPrompt.open {
		return
	}
	open := true
	title := tr("AV1 software encoding at high load")
	detail := cs.softwareAV1PromptDetail()
	modal := ui.DialogBase(c, &open, func(backdrop, panel ui.Element) {
		backdrop.Background(p.OverlayBG)
		apply12TDialogMotion(c, "software-av1-prompt", backdrop, panel)
		panel.
			Width(420).
			MaxWidthPercent(90).
			Padding(20).
			Gap(14).
			Radius(14).
			Background(p.CardBG).
			Border(1, p.BorderStrong).
			Children(func() {
				ui.Row(c).WidthPercent(100).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, alertSVG).Size(18, 18).TextColor(p.Warning).Shrink(0)
					ui.Text(c, title).FontSize(14).FontWeight(650).TextColor(p.Text).Grow(1)
				})
				ui.Text(c, detail).FontSize(12).TextColor(p.TextMuted).LineHeight(1.45)
				ui.Row(c).WidthPercent(100).Gap(8).Justify(ui.End).Children(func() {
					sessionCompactPillButton(c, p, nil, "Keep AV1 software", "Keep AV1 software", false, false, false, false, cs.dismissSoftwareAV1Prompt).Height(30)
					sessionCompactPillButton(c, p, nil, "Switch to hardware HEVC", "Switch to hardware HEVC", false, true, false, false, cs.switchToHardwareHEVC).Height(30)
				})
			})
	})
	modal.Label(title)
	if !open || modal.Dismissed() {
		cs.dismissSoftwareAV1Prompt()
	}
}

func formatCodecSoftwareTip(label string, hw, known bool) string {
	if !known {
		return trf("Switch live video stream to %s.", label)
	}
	if hw {
		return trf("Switch live video stream to %s (remote host hardware encoding).", label)
	}
	return fmt.Sprintf(tr("Switch live video stream to %s (remote host CPU software encoding)."), label)
}
