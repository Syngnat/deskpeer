package main

import (
	"slices"
	"strings"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/protocol"
)

// desktopUIVideoCodecOrder lists all concrete video codecs shown in fixed
// hardware-first order across Desktop UI themes (HEVC is default; Auto is removed).
var desktopUIVideoCodecOrder = []protocol.VideoCodec{
	protocol.VideoCodecHEVC,
	protocol.VideoCodecAV1,
	protocol.VideoCodecH264,
	protocol.VideoCodecVP9,
	protocol.VideoCodecVP8,
}

type sessionChoiceOption struct {
	Label    string
	Disabled bool
	Tooltip  string
}

func allDesktopUIVideoCodecs() []protocol.VideoCodec {
	return append([]protocol.VideoCodec(nil), desktopUIVideoCodecOrder...)
}

func normalizePreferredCodecName(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "av1":
		return string(protocol.VideoCodecAV1)
	case "h264", "h.264", "avc":
		return string(protocol.VideoCodecH264)
	case "vp9":
		return string(protocol.VideoCodecVP9)
	case "vp8":
		return string(protocol.VideoCodecVP8)
	default:
		return string(protocol.VideoCodecHEVC)
	}
}

func normalizePreferredVideoCodec(codec protocol.VideoCodec) protocol.VideoCodec {
	return protocol.VideoCodec(normalizePreferredCodecName(string(codec)))
}

func codecDisplayLabel(codec protocol.VideoCodec) string {
	switch protocol.NormalizeVideoCodec(codec) {
	case protocol.VideoCodecAV1:
		return "AV1"
	case protocol.VideoCodecH264:
		return "H.264"
	case protocol.VideoCodecVP9:
		return "VP9"
	case protocol.VideoCodecVP8:
		return "VP8"
	default:
		return "HEVC"
	}
}

func uiVideoCodecIndex(codec protocol.VideoCodec) int {
	norm := normalizePreferredVideoCodec(codec)
	for i, c := range desktopUIVideoCodecOrder {
		if c == norm {
			return i
		}
	}
	return 0
}

func selectBestNegotiatedCodec(preferred protocol.VideoCodec, negotiated []protocol.VideoCodec) protocol.VideoCodec {
	pref := normalizePreferredVideoCodec(preferred)
	if protocol.VideoCodecSupported(pref, negotiated) {
		return pref
	}
	for _, c := range desktopUIVideoCodecOrder {
		if protocol.VideoCodecSupported(c, negotiated) {
			return c
		}
	}
	for _, c := range negotiated {
		if c != protocol.VideoCodecAuto && c != "" {
			return c
		}
	}
	return pref
}

// selectInitialSessionCodec chooses the initial video codec for a newly
// negotiated session after SessionAccept provides the host's codec list and
// hardware encoder capabilities.
//
// Explicit user choices (including an intentional AV1 selection) are always
// honored. When a fresh/unlogged client is still on the factory default "av1"
// (CodecExplicitlySet == false) and either the remote host only encodes AV1 on
// CPU software or this client lacks a hardware AV1 decoder (losing Route B
// zero-copy Direct Display), prefer a mutually negotiated hardware codec
// (HEVC, then H.264) for this session without overwriting the saved preference.
func (cs *controllerSession) selectInitialSessionCodec(preferred protocol.VideoCodec, negotiated []protocol.VideoCodec) protocol.VideoCodec {
	chosen := selectBestNegotiatedCodec(preferred, negotiated)
	if cs == nil || chosen != protocol.VideoCodecAV1 {
		return chosen
	}
	explicit := cs.codecPrompt.explicitChoice.Load()
	if !explicit && cs.app != nil {
		explicit = cs.app.codecExplicitlySet.Load()
	}
	if explicit {
		return chosen
	}
	hostAV1HW, hostAV1Known := cs.isHostCodecHardwareEncoded(protocol.VideoCodecAV1)
	localAV1Dev, localAV1OK := desktopHardwareDecodeDevice(protocol.VideoCodecAV1)
	localAV1HW := localAV1OK && strings.TrimSpace(localAV1Dev) != ""
	if !(hostAV1Known && !hostAV1HW) && localAV1HW {
		return chosen
	}
	for _, cand := range []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecH264} {
		if !protocol.VideoCodecSupported(cand, negotiated) || cs.isNativeDecodeBlocked(cand) {
			continue
		}
		candHostHW, candHostKnown := cs.isHostCodecHardwareEncoded(cand)
		if candHostKnown && !candHostHW {
			continue
		}
		if dev, ok := desktopHardwareDecodeDevice(cand); ok && strings.TrimSpace(dev) != "" {
			return cand
		}
	}
	return chosen
}

func isWANDirectCandidatePair(pair *webrtc.ICECandidatePair) bool {
	if pair == nil || pair.Local == nil || pair.Remote == nil {
		return false
	}
	if pair.Local.Typ == webrtc.ICECandidateTypeRelay || pair.Remote.Typ == webrtc.ICECandidateTypeRelay {
		return false
	}
	return pair.Local.Typ == webrtc.ICECandidateTypeSrflx ||
		pair.Local.Typ == webrtc.ICECandidateTypePrflx ||
		pair.Remote.Typ == webrtc.ICECandidateTypeSrflx ||
		pair.Remote.Typ == webrtc.ICECandidateTypePrflx
}

func (cs *controllerSession) effectiveNegotiatedCodecsLocked() []protocol.VideoCodec {
	if len(cs.negotiatedVideoCodecs) > 0 {
		return append([]protocol.VideoCodec(nil), cs.negotiatedVideoCodecs...)
	}
	var out []protocol.VideoCodec
	for _, c := range cs.videoCodecChoices {
		if c != "" && c != protocol.VideoCodecAuto && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

func (cs *controllerSession) selectBestUsableNegotiatedCodec(preferred protocol.VideoCodec, negotiated []protocol.VideoCodec) protocol.VideoCodec {
	if len(negotiated) == 0 {
		return normalizePreferredVideoCodec(preferred)
	}
	var unblocked []protocol.VideoCodec
	for _, c := range negotiated {
		if !cs.isNativeDecodeBlocked(c) {
			unblocked = append(unblocked, c)
		}
	}
	if len(unblocked) > 0 {
		return selectBestNegotiatedCodec(preferred, unblocked)
	}
	return selectBestNegotiatedCodec(preferred, negotiated)
}

func (cs *controllerSession) effectiveSelectedOrActiveCodec() protocol.VideoCodec {
	if cs == nil {
		return protocol.VideoCodecHEVC
	}
	cs.mu.Lock()
	active := cs.activeVideoCodec
	pref := cs.preferredVideoCodec
	idx := cs.videoCodecIndex
	choices := append([]protocol.VideoCodec(nil), cs.videoCodecChoices...)
	negotiated := cs.effectiveNegotiatedCodecsLocked()
	cs.mu.Unlock()
	if active != "" && active != protocol.VideoCodecAuto {
		return active
	}
	target := normalizePreferredVideoCodec(pref)
	if idx >= 0 && idx < len(choices) && choices[idx] != "" && choices[idx] != protocol.VideoCodecAuto {
		target = choices[idx]
	}
	if len(negotiated) > 0 && (!protocol.VideoCodecSupported(target, negotiated) || cs.isNativeDecodeBlocked(target)) {
		target = cs.selectBestUsableNegotiatedCodec(target, negotiated)
	}
	return target
}

func cachedLocalCodecSupportForUI(codec protocol.VideoCodec) (supported bool, known bool) {
	desktopVideoCodecsMu.Lock()
	loaded := desktopVideoCodecsLoaded
	list := append([]protocol.VideoCodec(nil), desktopVideoCodecsList...)
	desktopVideoCodecsMu.Unlock()
	if loaded {
		return protocol.VideoCodecSupported(codec, list), true
	}
	switch codec {
	case protocol.VideoCodecHEVC:
		_, ok := probeNativeDecoderFn(media.CodecHEVC, false)
		return ok, true
	case protocol.VideoCodecH264:
		_, ok := probeNativeDecoderFn(media.CodecH264, false)
		return ok, true
	default:
		return true, false
	}
}

func (cs *controllerSession) codecUnavailableReason(codec protocol.VideoCodec, negotiated, agentCodecs []protocol.VideoCodec) string {
	if len(negotiated) == 0 {
		return ""
	}
	blocked := cs.isNativeDecodeBlocked(codec)
	if protocol.VideoCodecSupported(codec, negotiated) && !blocked {
		return ""
	}
	label := codecDisplayLabel(codec)
	if blocked {
		return trf("%s native hardware decoding failed in this session.", label)
	}
	localHas, localKnown := cachedLocalCodecSupportForUI(codec)
	hasAgentList := len(agentCodecs) > 0
	remoteHas := !hasAgentList || protocol.VideoCodecSupported(codec, agentCodecs)
	isNativePatent := codec == protocol.VideoCodecHEVC || codec == protocol.VideoCodecH264

	switch {
	case localKnown && !localHas && hasAgentList && !remoteHas:
		return trf("Neither this device nor the remote host supports %s.", label)
	case localKnown && !localHas:
		if isNativePatent {
			return trf("This device does not have native %s hardware decoding enabled.", label)
		}
		return trf("This device does not have an %s decoder available.", label)
	case hasAgentList && !remoteHas:
		if isNativePatent {
			return trf("The remote host does not support %s hardware encoding.", label)
		}
		return trf("The remote host does not support %s encoding.", label)
	}
	// DeskPeer negotiates one RTP track per mutually supported codec during the
	// initial SDP Offer/Answer and does not perform mid-session SDP renegotiation.
	// Any codec absent from the negotiated set has no RTP track and cannot be
	// switched to live, so keep it disabled with a clear explanation.
	return trf("%s is not available in this session.", label)
}

func (cs *controllerSession) codecUIState() (options []sessionChoiceOption, codecs []protocol.VideoCodec, selectedIdx int, hint string) {
	if cs == nil {
		return nil, nil, 0, ""
	}
	cs.mu.Lock()
	negotiated := cs.effectiveNegotiatedCodecsLocked()
	agentCodecs := append([]protocol.VideoCodec(nil), cs.agentVideoCodecs...)
	active := cs.activeVideoCodec
	pref := cs.preferredVideoCodec
	curIdx := cs.videoCodecIndex
	rawChoices := append([]protocol.VideoCodec(nil), cs.videoCodecChoices...)
	cs.mu.Unlock()

	codecs = allDesktopUIVideoCodecs()
	target := normalizePreferredVideoCodec(pref)
	if active != "" && active != protocol.VideoCodecAuto {
		target = active
	} else if curIdx >= 0 && curIdx < len(rawChoices) && rawChoices[curIdx] != "" && rawChoices[curIdx] != protocol.VideoCodecAuto {
		target = rawChoices[curIdx]
	}
	if len(negotiated) > 0 && (!protocol.VideoCodecSupported(target, negotiated) || cs.isNativeDecodeBlocked(target)) {
		target = cs.selectBestUsableNegotiatedCodec(target, negotiated)
	}
	selectedIdx = uiVideoCodecIndex(target)

	options = make([]sessionChoiceOption, len(codecs))
	for i, c := range codecs {
		reason := cs.codecUnavailableReason(c, negotiated, agentCodecs)
		disabled := reason != ""
		tip := reason
		if tip == "" {
			hw, known := cs.isHostCodecHardwareEncoded(c)
			tip = formatCodecSoftwareTip(codecDisplayLabel(c), hw, known)
		}
		options[i] = sessionChoiceOption{
			Label:    codecDisplayLabel(c),
			Disabled: disabled,
			Tooltip:  tip,
		}
	}
	if prefNorm := normalizePreferredVideoCodec(pref); prefNorm != target {
		if r := cs.codecUnavailableReason(prefNorm, negotiated, agentCodecs); r != "" {
			hint = r
		}
	}
	if hint == "" && active != "" && active != protocol.VideoCodecAuto {
		activeNorm := normalizePreferredVideoCodec(active)
		prefNorm := normalizePreferredVideoCodec(pref)
		if prefNorm == protocol.VideoCodecAV1 && protocol.VideoCodecSupported(prefNorm, negotiated) &&
			(activeNorm == protocol.VideoCodecHEVC || activeNorm == protocol.VideoCodecH264) {
			hint = trf("Using %s hardware encoding for this session because AV1 software encoding cannot sustain the current resolution and frame rate.", codecDisplayLabel(activeNorm))
		}
	}
	// Unavailable options carry their own per-segment tooltip; do not join every
	// reason into one grey paragraph under the row (that wall of text, plus the
	// auto-dimmed segments, is what made the popover look broken).
	return options, codecs, selectedIdx, hint
}

func (cs *controllerSession) sharpText444Enabled() bool {
	if cs == nil {
		return false
	}
	cs.mu.Lock()
	on := cs.sharpText444
	cs.mu.Unlock()
	return on
}

func (cs *controllerSession) setSharpText444(on bool) (prev bool) {
	if cs == nil {
		return false
	}
	cs.mu.Lock()
	prev = cs.sharpText444
	cs.sharpText444 = on
	cs.mu.Unlock()
	return prev
}

func (cs *controllerSession) sharpText444UIState() (on bool, disabled bool, subtitle string) {
	if cs == nil {
		return false, true, ""
	}
	if cs.sharpTextDisabledForRelay() {
		return false, true, tr("Unavailable on standard TURN relay (requires P2P or ≥12 Mbps relay).")
	}
	codec := cs.effectiveSelectedOrActiveCodec()
	remoteCaps := cs.remoteVideoCapsSnapshot()
	remoteHEVC444 := remoteCaps != nil && remoteCaps.HEVC444
	localHEVC444 := desktopSupportsHEVC444()
	enabled := cs.sharpText444Enabled()

	switch codec {
	case protocol.VideoCodecHEVC:
		if localHEVC444 && remoteHEVC444 {
			return enabled, false, tr("Hardware-accelerated HEVC 4:4:4 full-chroma for crisp text.")
		}
		if !localHEVC444 {
			return false, true, tr("This GPU does not support HEVC 4:4:4 hardware decoding; switch codec to VP9 to use 4:4:4.")
		}
		return false, true, tr("The remote host does not support HEVC 4:4:4 hardware encoding; switch codec to VP9 to use 4:4:4.")
	case protocol.VideoCodecVP9:
		return enabled, false, tr("Full-chroma VP9 4:4:4 for crisp text (software codec; 4:2:0 recommended for 4K).")
	default:
		label := codecDisplayLabel(codec)
		if localHEVC444 && remoteHEVC444 {
			return false, true, trf("%s uses 4:2:0 chroma; switch codec to HEVC or VP9 to enable 4:4:4 Sharp Text.", label)
		}
		return false, true, trf("%s uses 4:2:0 chroma; switch codec to VP9 to enable 4:4:4 Sharp Text.", label)
	}
}
