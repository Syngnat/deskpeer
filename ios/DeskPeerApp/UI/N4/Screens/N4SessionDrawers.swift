import DeskPeerCore
import SwiftUI

enum N4SessionDrawer: Equatable {
    case none
    case monitors
    case quality
    case gestures

    var title: String {
        switch self {
        case .none: return ""
        case .monitors: return L10n.t("选择显示器")
        case .quality: return L10n.t("画质与实时诊断")
        case .gestures: return L10n.t("控制模式与手势指南")
        }
    }
}

struct N4SessionDrawerHost: View {
    @Binding var activeDrawer: N4SessionDrawer
    let landscape: Bool
    let chrome: SessionChromeSnapshot
    let telemetry: SessionTelemetryStore
    @Binding var pointerMode: PointerControlMode
    @Binding var showMouseButtons: Bool
    @Binding var showEdgeMouseButtons: Bool
    @Binding var portraitSplitDeck: Bool
    @Binding var autoRotate: Bool
    @Binding var sensitivity: Double
    @Binding var hapticEnabled: Bool
    let onSelectMonitor: (Int) -> Void
    let onFps: (Int) -> Void
    let onResolution: (ResolutionPreset) -> Void
    let onCodec: (VideoCodec) -> Void
    let onBitrateMbps: (Int) -> Void
    let onRetryWithTurn: () -> Void
    let onSensitivityChange: (Double) -> Void
    let onHapticsChange: (Bool) -> Void

    var body: some View {
        N4StageAdaptiveDrawer(
            visible: activeDrawer != .none,
            landscape: landscape,
            title: activeDrawer.title,
            onDismiss: { activeDrawer = .none }
        ) {
            switch activeDrawer {
            case .monitors:
                N4MonitorDrawerContent(
                    monitors: chrome.monitors,
                    selectedMonitor: chrome.selectedMonitor,
                    onSelect: onSelectMonitor
                )
            case .quality:
                N4QualityDrawerContent(
                    telemetry: telemetry,
                    chrome: chrome,
                    onFps: onFps,
                    onResolution: onResolution,
                    onCodec: onCodec,
                    onBitrateMbps: onBitrateMbps,
                    onRetryWithTurn: onRetryWithTurn,
                    onDismiss: { activeDrawer = .none }
                )
            case .gestures:
                N4GesturesDrawerContent(
                    pointerMode: $pointerMode,
                    showMouseButtons: $showMouseButtons,
                    showEdgeMouseButtons: $showEdgeMouseButtons,
                    portraitSplitDeck: $portraitSplitDeck,
                    autoRotate: $autoRotate,
                    sensitivity: $sensitivity,
                    hapticEnabled: $hapticEnabled,
                    onSensitivityChange: onSensitivityChange,
                    onHapticsChange: onHapticsChange
                )
            case .none:
                EmptyView()
            }
        }
    }
}

struct N4MonitorDrawerContent: View {
    @Environment(\.n4Palette) private var n4
    let monitors: [MonitorInfo]
    let selectedMonitor: Int?
    let onSelect: (Int) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: N4TokensGen.spaceS3) {
            if monitors.count > 1 {
                let previewShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
                HStack(spacing: N4TokensGen.spaceS2) {
                    ForEach(Array(monitors.enumerated()), id: \.element.id) { idx, mon in
                        let active = mon.id == selectedMonitor
                        let tileShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
                        Button { onSelect(mon.id) } label: {
                            VStack(spacing: 3) {
                                Text("\(idx + 1)")
                                    .font(.system(size: N4TokensGen.textMd, weight: .bold))
                                    .foregroundStyle(active ? n4.stageAccent : n4.stageText)
                                Text("\(mon.width)×\(mon.height)")
                                    .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                                    .foregroundStyle(n4.stageMuted)
                            }
                            .frame(maxWidth: .infinity, minHeight: 62)
                            .background(active ? n4.stageAccent.opacity(0.2) : n4.stageRaised, in: tileShape)
                            .overlay(tileShape.stroke(active ? n4.stageAccent : n4.stageBorder, lineWidth: 1))
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(N4TokensGen.spaceS3)
                .background(n4.stageBg, in: previewShape)
                .overlay(previewShape.stroke(n4.stageBorder, lineWidth: 1))
            }

            ForEach(Array(monitors.enumerated()), id: \.element.id) { idx, mon in
                let active = mon.id == selectedMonitor
                let rowShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
                Button { onSelect(mon.id) } label: {
                    HStack(spacing: N4TokensGen.spaceS3) {
                        Image(systemName: "display")
                            .foregroundStyle(active ? n4.stageAccent : n4.stageMuted)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(mon.name.isEmpty ? L10n.f("显示器 %ld", idx + 1) : mon.name)
                                .font(.system(size: N4TokensGen.textBase, weight: .semibold))
                                .foregroundStyle(n4.stageText)
                                .lineLimit(1)
                            let hz = (mon.refreshRate ?? 0) > 0 ? " · \(mon.refreshRate ?? 0)Hz" : ""
                            let prim = (mon.primary ?? false) ? L10n.t(" · 主屏") : ""
                            Text("\(mon.width)×\(mon.height)\(hz)\(prim)")
                                .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                                .foregroundStyle(n4.stageMuted)
                        }
                        Spacer()
                        if active {
                            Image(systemName: "checkmark")
                                .font(.system(size: 14, weight: .bold))
                                .foregroundStyle(n4.stageAccent)
                        }
                    }
                    .padding(N4TokensGen.spaceS3)
                    .background(active ? n4.stageAccent.opacity(0.14) : n4.stageRaised, in: rowShape)
                    .overlay(rowShape.stroke(active ? n4.stageAccent : n4.stageBorder, lineWidth: 1))
                }
                .buttonStyle(.plain)
            }
        }
    }
}

struct N4GesturesDrawerContent: View {
    @Environment(\.n4Palette) private var n4
    @Binding var pointerMode: PointerControlMode
    @Binding var showMouseButtons: Bool
    @Binding var showEdgeMouseButtons: Bool
    @Binding var portraitSplitDeck: Bool
    @Binding var autoRotate: Bool
    @Binding var sensitivity: Double
    @Binding var hapticEnabled: Bool
    let onSensitivityChange: (Double) -> Void
    let onHapticsChange: (Bool) -> Void

    var body: some View {
        // Grouped into <= 8-child blocks for iOS 16 TupleView stack safety (L-166, L-169).
        VStack(alignment: .leading, spacing: N4TokensGen.spaceS3) {
            Group {
                Text(L10n.t("指针控制模式"))
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(n4.stageMuted)
            HStack(spacing: N4TokensGen.spaceS2) {
                N4StageChip(label: L10n.t("虚拟鼠标指针"), selected: pointerMode.isVirtualMouse) { pointerMode = .virtualMouse }
                N4StageChip(label: L10n.t("屏幕直接触控"), selected: !pointerMode.isVirtualMouse) { pointerMode = .directTouch }
            }

            stageToggleRow(L10n.t("显示悬浮虚拟鼠标按键"), isOn: $showMouseButtons)
            stageToggleRow(
                L10n.t("侧边黑边左右键"),
                subtitle: L10n.t("触控模式横屏时在左侧黑边显示按住左键与按住右键，开启指针模式时自动隐藏"),
                isOn: $showEdgeMouseButtons
            )
            stageToggleRow(L10n.t("竖屏单手分屏触控舱"), isOn: $portraitSplitDeck)
            stageToggleRow(
                L10n.t("自动旋转屏幕"),
                subtitle: L10n.t("跟随手机握持方向自动切换横屏与竖屏"),
                isOn: $autoRotate
            )
            stageToggleRow(L10n.t("触感振动反馈"), isOn: $hapticEnabled)
                .onChange(of: hapticEnabled) { onHapticsChange($0) }
            }

            Group {
                HStack {
                Text(L10n.t("指针灵敏度"))
                    .font(.system(size: N4TokensGen.textSm, weight: .medium))
                    .foregroundStyle(n4.stageText)
                Spacer()
                Text(String(format: "%.1fx", sensitivity))
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold, design: .monospaced))
                    .foregroundStyle(n4.stageAccent)
            }
            DeskPeerSlider(value: $sensitivity, range: 0.5...2.5, midValue: 1.0, variant: .stage)
                .onChange(of: sensitivity) { onSensitivityChange($0) }

            Rectangle().fill(n4.stageBorder).frame(height: 1)
            guideCard(L10n.t("点击与右键"), L10n.t("单指轻点左键；长按或双指轻点触发右键菜单。"))
            guideCard(L10n.t("滚动与缩放"), L10n.t("双指滑动滚轮；双指捏合最高 4x 缩放，或使用右下角步进器。"))
            guideCard(L10n.t("三指手势"), L10n.t("三指下滑显隐控制舱；三指上滑快速唤起系统输入法。"))
            }
        }
    }

    private func stageToggleRow(_ title: String, subtitle: String? = nil, isOn: Binding<Bool>) -> some View {
        HStack(spacing: N4TokensGen.spaceS3) {
            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                    .font(.system(size: N4TokensGen.textSm, weight: .medium))
                    .foregroundStyle(n4.stageText)
                if let subtitle, !subtitle.isEmpty {
                    Text(subtitle)
                        .font(.system(size: N4TokensGen.textXs))
                        .foregroundStyle(n4.stageMuted)
                }
            }
            Spacer()
            DeskPeerToggleSwitch(
                isOn: isOn,
                variant: .stage,
                accessibilityValueText: isOn.wrappedValue ? L10n.t("开") : L10n.t("关")
            )
        }
        .padding(.vertical, 2)
    }

    private func guideCard(_ title: String, _ desc: String) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        return VStack(alignment: .leading, spacing: 3) {
            Text(title)
                .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                .foregroundStyle(n4.stageText)
            Text(desc)
                .font(.system(size: N4TokensGen.textXs))
                .foregroundStyle(n4.stageMuted)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(N4TokensGen.spaceS3)
        .background(n4.stageRaised, in: shape)
        .overlay(shape.stroke(n4.stageBorder, lineWidth: 1))
    }
}
