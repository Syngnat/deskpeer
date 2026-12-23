import DeskPeerCore
import SwiftUI

struct SessionQualitySheet: View {
    let selectedCodec: VideoCodec
    let activeCodec: VideoCodec
    let negotiatedCodecs: [VideoCodec]
    var remoteHardwareEncoders: [VideoCodec] = []
    var localHardwareDecodeCodecs: Set<VideoCodec> = []
    let requestedFps: Int
    let resolutionPreset: ResolutionPreset
    let bitrateCapMbps: Int
    var relayBitrateCapMbps: Int = 0
    var activeTurnMaxKbps: Int = 0
    let pathLabel: String
    let rttMs: Int?
    let width: Int?
    let height: Int?
    let fps: Int?
    let decoderImplementation: String?
    let framesReceived: Int64?
    let framesDecoded: Int64?
    let framesDropped: Int64?
    let canRetryWithTurn: Bool
    var preferredTurnNode: String = ""
    var turnNodes: [TurnNodeInfo] = []
    var turnProbes: [String: TurnNodeProbeResult] = [:]
    var turnProbeBusy: Bool = false
    var activeTurnHost: String = ""
    let onSelectFps: (Int) -> Void
    let onSelectResolution: (ResolutionPreset) -> Void
    let onSelectCodec: (VideoCodec) -> Void
    let onSelectBitrateMbps: (Int) -> Void
    let onRetryWithTurn: () -> Void
    var onSelectTurnNode: (String) -> Void = { _ in }
    var onRefreshTurnNodes: () -> Void = {}
    var onAppearRefreshTurnNodes: () -> Void = {}

    @State private var bitrateSlider: Double = 16

    @Environment(\.deskPeerPalette) private var p
    @Environment(\.dismiss) private var dismiss

    private var codecs: [(VideoCodec, String)] {
        let all: [VideoCodec] = [.hevc, .av1, .h264, .vp9, .vp8]
        return all.map { ($0, codecLabel(for: $0)) }
    }

    private func codecLabel(for codec: VideoCodec) -> String {
        switch codec {
        case .hevc: return "HEVC 硬件高效"
        case .av1: return "AV1 极省带宽"
        case .h264: return "H.264 硬件低延迟"
        case .vp9: return "VP9 高压缩比"
        case .vp8: return "VP8 兼容性优先"
        case .auto: return "自动"
        }
    }

    private let fpsOptions: [Int] = VideoCodecNegotiation.supportedFpsOptions
    private let fpsColumns: [GridItem] = [
        GridItem(.adaptive(minimum: 132), spacing: 8)
    ]

    var body: some View {
        NavigationStack {
            ZStack {
                p.stageBlack.ignoresSafeArea()
                ScrollView {
                    // Grouped into <= 8-child blocks for iOS 16 TupleView stack safety (L-166, L-169).
                    VStack(alignment: .leading, spacing: 14) {
                        Group {
                            diagnosticsCard

                        sectionHeading("帧率偏好")
                        LazyVGrid(columns: fpsColumns, spacing: 8) {
                            ForEach(fpsOptions, id: \.self) { option in
                                choiceChip(
                                    title: "\(option) FPS",
                                    selected: requestedFps == option
                                ) {
                                    onSelectFps(option)
                                }
                            }
                        }

                        sectionHeading("分辨率")
                        VStack(spacing: 8) {
                            HStack(spacing: 8) {
                                ForEach([ResolutionPreset.p720, .p1080, .p1440], id: \.rawValue) { preset in
                                    choiceChip(
                                        title: preset.label,
                                        selected: resolutionPreset == preset
                                    ) {
                                        onSelectResolution(preset)
                                    }
                                }
                            }
                            HStack(spacing: 8) {
                                ForEach([ResolutionPreset.p2160, .native], id: \.rawValue) { preset in
                                    choiceChip(
                                        title: preset.label,
                                        selected: resolutionPreset == preset
                                    ) {
                                        onSelectResolution(preset)
                                    }
                                }
                            }
                        }
                        }

                        Group {
                            sectionHeading("编码格式")
                        let activeOrSelected = selectedCodec.isRtp ? selectedCodec : activeCodec
                        VStack(spacing: 8) {
                            ForEach(codecs, id: \.0.rawValue) { codec, label in
                                let available = negotiatedCodecs.isEmpty || negotiatedCodecs.contains(codec)
                                let selected = activeOrSelected == codec && available
                                Button {
                                    onSelectCodec(codec)
                                } label: {
                                    HStack {
                                        Text(label)
                                            .font(.subheadline.weight(selected ? .semibold : .regular))
                                            .foregroundColor(available ? p.stageText : p.stageMuted)
                                        Spacer()
                                        if selected {
                                            Image(systemName: "checkmark.circle.fill")
                                                .foregroundColor(p.stageAccent)
                                        }
                                    }
                                    .frame(minHeight: 44)
                                    .padding(.horizontal, 13)
                                    .padding(.vertical, 6)
                                    .background(
                                        RoundedRectangle(cornerRadius: 12, style: .continuous)
                                            .fill(p.stageSurface)
                                            .overlay(
                                                RoundedRectangle(cornerRadius: 12, style: .continuous)
                                                    .stroke(selected ? p.stageAccent : p.stageBorder, lineWidth: 1)
                                            )
                                    )
                                }
                                .buttonStyle(.plain)
                                .disabled(!available)
                                .opacity(available ? 1 : 0.45)
                                .accessibilityAddTraits(selected ? .isSelected : [])
                            }
                        }
                        if !negotiatedCodecs.isEmpty && codecs.contains(where: { !negotiatedCodecs.contains($0.0) }) {
                            Text("置灰的编码格式表示本机或远端被控设备暂不支持该硬件/编码能力。")
                                .font(.caption)
                                .foregroundColor(p.stageMuted)
                        }

                        codecRecommendationBanner

                        bitrateSection

                        if !turnNodes.isEmpty || isTurnPath {
                            TurnNodeSelectorView(
                                preferredHost: preferredTurnNode,
                                nodes: turnNodes,
                                probes: turnProbes,
                                probeBusy: turnProbeBusy,
                                activeHost: activeTurnHost,
                                isTurnActive: isTurnPath,
                                isSignedIn: true,
                                inSession: true,
                                onSelect: onSelectTurnNode,
                                onRefresh: onRefreshTurnNodes
                            )
                        }

                        if canRetryWithTurn && !isTurnPath {
                            Button(action: onRetryWithTurn) {
                                HStack {
                                    Image(systemName: "arrow.triangle.2.circlepath")
                                    Text("切换 TURN 中继重新连接")
                                }
                                .font(.subheadline.weight(.semibold))
                                .foregroundColor(p.stageAccentText)
                                .frame(maxWidth: .infinity, minHeight: 44)
                                .background(
                                    RoundedRectangle(cornerRadius: 12, style: .continuous)
                                        .fill(p.stageAccent)
                                )
                            }
                            .buttonStyle(.plain)
                        }
                        }
                    }
                    .padding(16)
                }
            }
            .navigationTitle("画质与编码")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("关闭") { dismiss() }
                        .foregroundColor(p.stageAccent)
                }
            }
        }
        .preferredColorScheme(p.dark ? .dark : .light)
        .presentationDetents([.medium, .large])
        .onAppear {
            syncBitrateSlider()
            onAppearRefreshTurnNodes()
        }
        .onChange(of: effectiveSelectedBitrateMbps) { _ in syncBitrateSlider() }
        .onChange(of: bitrateRange) { _ in syncBitrateSlider() }
    }

    private var bitrateRange: SessionBitrateRange {
        SessionMediaPolicy.bitrateRange(isTurn: isTurnPath, relayNodeMaxKbps: activeTurnMaxKbps)
    }

    private var effectiveSelectedBitrateMbps: Int {
        let range = bitrateRange
        if range.isLowBandwidthRelay {
            return SessionMediaPolicy.normalizeBitrateCapMbps(relayBitrateCapMbps, range: range)
        }
        return SessionMediaPolicy.normalizeBitrateCapMbps(bitrateCapMbps, range: range)
    }

    @ViewBuilder
    private var codecRecommendationBanner: some View {
        if let rec = VideoCodecNegotiation.resolveHostCodecRecommendation(
            selectedCodec: selectedCodec,
            activeCodec: activeCodec,
            negotiatedCodecs: negotiatedCodecs,
            remoteHardwareEncoders: remoteHardwareEncoders,
            localHardwareDecodeCodecs: localHardwareDecodeCodecs
        ) {
            VStack(alignment: .leading, spacing: 8) {
                HStack(alignment: .top, spacing: 8) {
                    Image(systemName: "exclamationmark.triangle.fill")
                        .font(.caption.weight(.semibold))
                        .foregroundColor(p.stageWarning)
                    Text(L10n.codecRecommendationMessage(rec))
                        .font(.caption)
                        .foregroundColor(p.stageText)
                        .fixedSize(horizontal: false, vertical: true)
                }
                Button {
                    onSelectCodec(.hevc)
                } label: {
                    Text(L10n.t("切换硬件 HEVC"))
                        .font(.caption.weight(.semibold))
                        .foregroundColor(p.stageAccentText)
                        .frame(maxWidth: .infinity, minHeight: 44)
                        .background(
                            RoundedRectangle(cornerRadius: 10, style: .continuous)
                                .fill(p.stageAccent)
                        )
                }
                .buttonStyle(.plain)
            }
            .padding(12)
            .background(
                RoundedRectangle(cornerRadius: 12, style: .continuous)
                    .fill(p.stageWarningSoft)
                    .overlay(
                        RoundedRectangle(cornerRadius: 12, style: .continuous)
                            .stroke(p.stageWarning.opacity(0.45), lineWidth: 1)
                    )
            )
        }
    }

    private var bitrateSection: some View {
        let range = bitrateRange
        let selectedMbps = effectiveSelectedBitrateMbps
        let isAuto = selectedMbps <= 0
        let rounded = min(max(Int(bitrateSlider.rounded()), range.minMbps), range.maxMbps)
        let valueLabel = (isAuto && rounded == range.autoMbps)
            ? "自动（\(range.autoMbps) Mbps）"
            : "\(rounded) Mbps"
        let clampedBinding = Binding<Double>(
            get: { min(max(bitrateSlider, Double(range.minMbps)), Double(range.maxMbps)) },
            set: { bitrateSlider = $0 }
        )
        return VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 6) {
                sectionHeading("码率上限")
                if let capLabel = range.capLabel {
                    Text(capLabel)
                        .font(.caption2.weight(.semibold).monospacedDigit())
                        .foregroundColor(p.stageText)
                        .lineLimit(1)
                        .padding(.horizontal, 7)
                        .padding(.vertical, 2)
                        .background(
                            Capsule()
                                .fill(p.stageSurface)
                                .overlay(Capsule().stroke(p.stageBorder, lineWidth: 1))
                        )
                }
                Spacer(minLength: 4)
                Text(valueLabel)
                    .font(.caption.weight(.semibold).monospacedDigit())
                    .foregroundColor(p.stageAccent)
                    .lineLimit(1)
            }
            if range.maxMbps > range.minMbps {
                Slider(
                    value: clampedBinding,
                    in: Double(range.minMbps)...Double(range.maxMbps),
                    step: 1,
                    onEditingChanged: { editing in
                        if !editing {
                            onSelectBitrateMbps(
                                SessionMediaPolicy.normalizeBitrateCapMbps(Int(bitrateSlider.rounded()), range: range)
                            )
                        }
                    }
                )
                .tint(p.stageAccent)
            }
            HStack(spacing: 8) {
                choiceChip(title: "自动", selected: isAuto) {
                    onSelectBitrateMbps(0)
                }
                ForEach(range.presets, id: \.self) { mbps in
                    choiceChip(title: "\(mbps)M", selected: !isAuto && selectedMbps == mbps) {
                        onSelectBitrateMbps(mbps)
                    }
                }
            }
        }
    }

    private func syncBitrateSlider() {
        let range = bitrateRange
        let selected = effectiveSelectedBitrateMbps
        bitrateSlider = Double(selected > 0 ? selected : range.autoMbps)
    }

    private var diagnosticsCard: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("当前媒体诊断")
                .font(.caption.weight(.semibold))
                .foregroundColor(p.stageMuted)

            diagnosticRow(
                label: "分辨率与实测帧率",
                value: streamSummary
            )
            diagnosticRow(
                label: "当前编码与链路",
                value: "\(activeCodec.hudLabel) · \(pathSummary)" + (rttMs.map { " (\($0)ms)" } ?? "")
            )
            diagnosticRow(
                label: "当前解码器",
                value: decoderImplementation ?? "协商中"
            )
            if framesDecoded != nil || framesReceived != nil || framesDropped != nil {
                diagnosticRow(
                    label: "已解码 / 丢帧",
                    value: "\(framesDecoded ?? 0) / \(framesReceived ?? (framesDecoded ?? 0))（丢帧 \(framesDropped ?? 0)）"
                )
            }
        }
        .padding(14)
        .background(
            RoundedRectangle(cornerRadius: 14, style: .continuous)
                .fill(p.stageSurface)
                .overlay(
                    RoundedRectangle(cornerRadius: 14, style: .continuous)
                        .stroke(p.stageBorder, lineWidth: 1)
                )
        )
    }

    private var isTurnPath: Bool {
        pathLabel.uppercased().contains("TURN")
    }

    private var pathSummary: String {
        let base = pathLabel.isEmpty ? "P2P" : pathLabel
        guard isTurnPath else { return base }
        let normActive = TurnNodeSelector.normalizeHost(activeTurnHost)
        guard !normActive.isEmpty else { return base }
        let label = turnNodes.first(where: { $0.host == normActive })?.displayName ?? normActive
        return "\(base) · \(label)"
    }

    private var streamSummary: String {
        if let w = width, let h = height, w > 0, h > 0 {
            let fpsText = fps.map { "\($0) FPS" } ?? "-- FPS"
            return "\(w)×\(h) @ \(fpsText)"
        }
        return fps.map { "\($0) FPS" } ?? "协商中"
    }

    private func diagnosticRow(label: String, value: String) -> some View {
        HStack {
            Text(label)
                .font(.subheadline)
                .foregroundColor(p.stageMuted)
            Spacer(minLength: 12)
            Text(value)
                .font(.subheadline.monospacedDigit())
                .foregroundColor(p.stageText)
                .lineLimit(1)
                .truncationMode(.middle)
        }
    }

    private func sectionHeading(_ title: String) -> some View {
        Text(title)
            .font(.caption.weight(.semibold))
            .foregroundColor(p.stageMuted)
            .accessibilityAddTraits(.isHeader)
    }

    private func choiceChip(title: String, selected: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: 5) {
                if selected {
                    Image(systemName: "checkmark")
                        .font(.caption.weight(.bold))
                        .foregroundColor(p.stageAccent)
                }
                Text(title)
                    .font(.subheadline.weight(selected ? .semibold : .regular))
                    .foregroundColor(selected ? p.stageAccent : p.stageText)
                    .lineLimit(1)
                    .minimumScaleFactor(0.8)
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 8)
            .frame(maxWidth: .infinity, minHeight: 44)
            .background(
                RoundedRectangle(cornerRadius: 12, style: .continuous)
                    .fill(selected ? p.stageAccent.opacity(0.14) : p.stageSurface)
                    .overlay(
                        RoundedRectangle(cornerRadius: 12, style: .continuous)
                            .stroke(selected ? p.stageAccent : p.stageBorder, lineWidth: selected ? 1.5 : 1)
                    )
            )
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}
