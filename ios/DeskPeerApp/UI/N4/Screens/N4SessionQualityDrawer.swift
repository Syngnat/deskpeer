import DeskPeerCore
import SwiftUI

/// Leaf-subscribes to SessionTelemetryStore so live stats updates never rebuild N4SessionView (L-021).
struct N4QualityDrawerContent: View {
    @Environment(\.n4Palette) private var n4
    @EnvironmentObject private var vm: AppViewModel
    @ObservedObject var telemetry: SessionTelemetryStore
    let chrome: SessionChromeSnapshot
    let onFps: (Int) -> Void
    let onResolution: (ResolutionPreset) -> Void
    let onCodec: (VideoCodec) -> Void
    let onBitrateMbps: (Int) -> Void
    let onRetryWithTurn: () -> Void
    var onDismiss: () -> Void = {}

    @State private var bitrateSlider: Double = 16

    var body: some View {
        // Grouped into <= 8-child blocks for iOS 16 TupleView stack safety (L-166, L-169).
        VStack(alignment: .leading, spacing: N4TokensGen.spaceS3) {
            Group {
                let cardShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
            VStack(alignment: .leading, spacing: 6) {
                Text(L10n.t("实时媒体诊断"))
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    .foregroundStyle(n4.stageAccent)
                let stream = (chrome.frameWidth != nil && chrome.frameHeight != nil && telemetry.fps != nil)
                    ? "\(chrome.frameWidth!)×\(chrome.frameHeight!) · \(telemetry.fps!) fps"
                    : L10n.t("协商中…")
                statRow(L10n.t("分辨率与帧率"), stream)
                statRow(L10n.t("解码器实现"), telemetry.decoderImplementation ?? chrome.videoCodec.rawValue.uppercased())
                if let dec = telemetry.framesDecoded, let rec = telemetry.framesReceived {
                    statRow(L10n.t("解码 / 丢帧"), L10n.f("%lld / %lld（丢 %lld）", dec, rec, telemetry.framesDropped ?? 0))
                }
                let rtt = telemetry.rttMs.map { " · \($0) ms" } ?? ""
                statRow(L10n.t("传输路径"), "\(pathSummary)\(rtt)")
            }
            .padding(N4TokensGen.spaceS3)
            .background(n4.stageRaised, in: cardShape)
            .overlay(cardShape.stroke(n4.stageBorder, lineWidth: 1))

            Text(L10n.t("目标帧率"))
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(n4.stageMuted)
            HStack(spacing: N4TokensGen.spaceS2) {
                ForEach(VideoCodecNegotiation.supportedFpsOptions, id: \.self) { fps in
                    N4StageChip(label: "\(fps) fps", selected: chrome.requestedFps == fps) { onFps(fps) }
                }
            }

            Text(L10n.t("目标分辨率"))
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(n4.stageMuted)
            HStack(spacing: N4TokensGen.spaceS2) {
                N4StageChip(label: "720p", selected: chrome.resolutionPreset == .p720) { onResolution(.p720) }
                N4StageChip(label: "1080p", selected: chrome.resolutionPreset == .p1080) { onResolution(.p1080) }
                N4StageChip(label: "2K", selected: chrome.resolutionPreset == .p1440) { onResolution(.p1440) }
            }
            HStack(spacing: N4TokensGen.spaceS2) {
                N4StageChip(label: "4K", selected: chrome.resolutionPreset == .p2160) { onResolution(.p2160) }
                N4StageChip(label: L10n.t("原生"), selected: chrome.resolutionPreset == .native) { onResolution(.native) }
            }

            Text(L10n.t("视频编码格式"))
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(n4.stageMuted)
            }

            Group {
                let codecs: [VideoCodec] = [.hevc, .av1, .h264, .vp9, .vp8]
            let selectedCodec: VideoCodec = chrome.selectedCodecPreference.isRtp ? chrome.selectedCodecPreference : chrome.videoCodec
            HStack(spacing: N4TokensGen.spaceS2) {
                ForEach(codecs, id: \.self) { codec in
                    let available = chrome.negotiatedVideoCodecs.isEmpty || chrome.negotiatedVideoCodecs.contains(codec)
                    let label = codec == .h264 ? "H.264" : codec.rawValue.uppercased()
                    N4StageChip(label: label, selected: selectedCodec == codec && available, disabled: !available) {
                        onCodec(codec)
                    }
                }
            }
            if !chrome.negotiatedVideoCodecs.isEmpty && codecs.contains(where: { !chrome.negotiatedVideoCodecs.contains($0) }) {
                Text(L10n.t("置灰的编码格式表示本机或远端被控设备暂不支持该硬件/编码能力。"))
                    .font(.system(size: N4TokensGen.textXs))
                    .foregroundStyle(n4.stageMuted)
            }

            codecRecommendationBanner

            bitrateSection

            if !vm.displayTurnNodes.isEmpty || isTurnPath {
                N4TurnNodeSelector(
                    preferredHost: vm.preferredTurnNode,
                    nodes: vm.displayTurnNodes,
                    probes: vm.turnProbes,
                    probeBusy: vm.turnProbeBusy,
                    activeHost: vm.activeTurnHost,
                    isTurnActive: isTurnPath,
                    isSignedIn: vm.user != nil,
                    inSession: true,
                    onSelect: { host in
                        onDismiss()
                        vm.selectTurnNode(host, reconnectSession: true)
                    },
                    onRefresh: {
                        Task { await vm.refreshTurnNodes(force: true) }
                    }
                )
            }

            Rectangle().fill(n4.stageBorder).frame(height: 1)
            let turnShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
            Button(action: onRetryWithTurn) {
                HStack(spacing: N4TokensGen.spaceS2) {
                    Image(systemName: "arrow.triangle.2.circlepath")
                    Text(L10n.t("切换 TURN 中继重连"))
                        .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                }
                .foregroundStyle(n4.stageAccent)
                .frame(maxWidth: .infinity, minHeight: 44)
                .background(n4.stageAccent.opacity(0.16), in: turnShape)
                .overlay(turnShape.stroke(n4.stageAccent, lineWidth: 1))
            }
            .buttonStyle(.plain)
            }
        }
        .onAppear {
            syncBitrateSlider()
            Task { await vm.refreshTurnNodes(force: false) }
        }
        .onChange(of: effectiveSelectedBitrateMbps) { _ in syncBitrateSlider() }
        .onChange(of: bitrateRange) { _ in syncBitrateSlider() }
    }

    private var isTurnPath: Bool {
        telemetry.pathLabel.uppercased().contains("TURN")
    }

    private var pathSummary: String {
        guard isTurnPath else { return telemetry.pathLabel }
        let normActive = TurnNodeSelector.normalizeHost(vm.activeTurnHost)
        guard !normActive.isEmpty else { return telemetry.pathLabel }
        return "\(telemetry.pathLabel) · \(vm.turnNodeDisplayName(normActive))"
    }

    private var bitrateRange: SessionBitrateRange {
        let turnCap = isTurnPath ? vm.resolvedActiveTurnMaxKbps(fallback: chrome.activeTurnMaxKbps) : 0
        return SessionMediaPolicy.bitrateRange(isTurn: isTurnPath, relayNodeMaxKbps: turnCap)
    }

    private var effectiveSelectedBitrateMbps: Int {
        let range = bitrateRange
        if range.isLowBandwidthRelay {
            return SessionMediaPolicy.normalizeBitrateCapMbps(chrome.relayBitrateCapMbps, range: range)
        }
        return SessionMediaPolicy.normalizeBitrateCapMbps(chrome.bitrateCapMbps, range: range)
    }

    @ViewBuilder
    private var codecRecommendationBanner: some View {
        if let rec = VideoCodecNegotiation.resolveHostCodecRecommendation(
            selectedCodec: chrome.selectedCodecPreference,
            activeCodec: chrome.videoCodec,
            negotiatedCodecs: chrome.negotiatedVideoCodecs,
            remoteHardwareEncoders: chrome.remoteHardwareEncoders,
            localHardwareDecodeCodecs: vm.hardwareDecodeCodecs
        ) {
            let bannerShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
            let btnShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
            VStack(alignment: .leading, spacing: N4TokensGen.spaceS2) {
                HStack(alignment: .top, spacing: N4TokensGen.spaceS2) {
                    Image(systemName: "exclamationmark.triangle.fill")
                        .font(.system(size: N4TokensGen.textSm))
                        .foregroundStyle(n4.stageWarning)
                    Text(L10n.codecRecommendationMessage(rec))
                        .font(.system(size: N4TokensGen.textXs))
                        .foregroundStyle(n4.stageText)
                        .fixedSize(horizontal: false, vertical: true)
                }
                Button {
                    onCodec(.hevc)
                } label: {
                    Text(L10n.t("切换硬件 HEVC"))
                        .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                        .foregroundStyle(n4.stageAccentText)
                        .frame(maxWidth: .infinity, minHeight: 44)
                        .background(n4.stageAccent, in: btnShape)
                }
                .buttonStyle(.plain)
            }
            .padding(N4TokensGen.spaceS3)
            .background(n4.stageWarningSoft, in: bannerShape)
            .overlay(bannerShape.stroke(n4.stageWarning.opacity(0.45), lineWidth: 1))
        }
    }

    private var bitrateSection: some View {
        let range = bitrateRange
        let selectedMbps = effectiveSelectedBitrateMbps
        let isAuto = selectedMbps <= 0
        let rounded = min(max(Int(bitrateSlider.rounded()), range.minMbps), range.maxMbps)
        let display = (isAuto && rounded == range.autoMbps)
            ? L10n.f("自动（%ld Mbps）", range.autoMbps)
            : "\(rounded) Mbps"
        let clampedBinding = Binding<Double>(
            get: { min(max(bitrateSlider, Double(range.minMbps)), Double(range.maxMbps)) },
            set: { bitrateSlider = $0 }
        )
        return VStack(alignment: .leading, spacing: N4TokensGen.spaceS2) {
            HStack(spacing: N4TokensGen.spaceS2) {
                Text(L10n.t("码率上限"))
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    .foregroundStyle(n4.stageMuted)
                if let capLabel = range.capLabel {
                    Text(capLabel)
                        .font(.system(size: N4TokensGen.textXs, weight: .semibold, design: .monospaced))
                        .foregroundStyle(n4.stageText)
                        .lineLimit(1)
                        .padding(.horizontal, N4TokensGen.spaceS2)
                        .padding(.vertical, 2)
                        .background(n4.stageRaised, in: Capsule())
                        .overlay(Capsule().stroke(n4.stageBorder, lineWidth: 1))
                }
                Spacer(minLength: N4TokensGen.spaceS1)
                Text(display)
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold, design: .monospaced))
                    .foregroundStyle(n4.stageAccent)
                    .lineLimit(1)
            }
            if range.maxMbps > range.minMbps {
                DeskPeerSlider(
                    value: clampedBinding,
                    range: Double(range.minMbps)...Double(range.maxMbps),
                    midValue: Double(range.autoMbps),
                    step: 1,
                    variant: .stage,
                    onEditingFinished: {
                        onBitrateMbps(
                            SessionMediaPolicy.normalizeBitrateCapMbps(Int(bitrateSlider.rounded()), range: range)
                        )
                    }
                )
            }
            HStack(spacing: N4TokensGen.spaceS2) {
                N4StageChip(label: L10n.t("自动"), selected: isAuto) { onBitrateMbps(0) }
                ForEach(range.presets, id: \.self) { mbps in
                    N4StageChip(label: "\(mbps)M", selected: !isAuto && selectedMbps == mbps) { onBitrateMbps(mbps) }
                }
            }
        }
    }

    private func syncBitrateSlider() {
        let range = bitrateRange
        let selected = effectiveSelectedBitrateMbps
        bitrateSlider = Double(selected > 0 ? selected : range.autoMbps)
    }

    private func statRow(_ label: String, _ value: String) -> some View {
        HStack {
            Text(label)
                .font(.system(size: N4TokensGen.textXs))
                .foregroundStyle(n4.stageMuted)
            Spacer()
            Text(value)
                .font(.system(size: N4TokensGen.textXs, weight: .semibold, design: .monospaced))
                .foregroundStyle(n4.stageText)
        }
    }
}
