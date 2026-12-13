import DeskPeerCore
import SwiftUI
import UIKit

struct N4UpdateSourceBlock: View {
    @EnvironmentObject private var vm: AppViewModel
    @Environment(\.n4Palette) private var n4
    @Environment(\.accessibilityReduceMotion) private var reducedMotion

    private struct PillVisual {
        let label: String
        let foreground: Color
        let background: Color
        let showDot: Bool
    }

    private func rttColors(ms: Int) -> (Color, Color) {
        if ms <= 120 { return (n4.success, n4.successSoft) }
        if ms <= 350 { return (n4.warning, n4.warningSoft) }
        return (n4.danger, n4.dangerSoft)
    }

    private var autoPill: PillVisual? {
        let probe = vm.updateSourceProbe
        if vm.updateSourceProbing && probe == nil {
            return PillVisual(label: L10n.t("测速中…"), foreground: n4.textMuted, background: n4.grooveStart, showDot: false)
        }
        guard let probe else { return nil }
        if vm.updateMirrorConfigured, probe.mirror.reachable, let ms = probe.mirror.rttMs {
            return PillVisual(
                label: L10n.f("首选 · %d ms", ms),
                foreground: n4.success,
                background: n4.successSoft,
                showDot: true
            )
        }
        if probe.github.reachable, let ms = probe.github.rttMs {
            return PillVisual(
                label: L10n.f("回退 · %d ms", ms),
                foreground: n4.warning,
                background: n4.warningSoft,
                showDot: true
            )
        }
        return PillVisual(label: L10n.t("不可达"), foreground: n4.danger, background: n4.dangerSoft, showDot: true)
    }

    private var mirrorPill: PillVisual? {
        if !vm.updateMirrorConfigured {
            return PillVisual(label: L10n.t("未配置"), foreground: n4.textMuted, background: n4.grooveStart, showDot: false)
        }
        let probe = vm.updateSourceProbe
        if vm.updateSourceProbing && probe == nil {
            return PillVisual(label: L10n.t("测速中…"), foreground: n4.textMuted, background: n4.grooveStart, showDot: false)
        }
        guard let probe else { return nil }
        if probe.mirror.reachable, let ms = probe.mirror.rttMs {
            let (fg, bg) = rttColors(ms: ms)
            return PillVisual(label: "\(ms) ms", foreground: fg, background: bg, showDot: true)
        }
        return PillVisual(label: L10n.t("不可达"), foreground: n4.danger, background: n4.dangerSoft, showDot: true)
    }

    private var githubPill: PillVisual? {
        let probe = vm.updateSourceProbe
        if vm.updateSourceProbing && probe == nil {
            return PillVisual(label: L10n.t("测速中…"), foreground: n4.textMuted, background: n4.grooveStart, showDot: false)
        }
        guard let probe else { return nil }
        if probe.github.reachable, let ms = probe.github.rttMs {
            let (fg, bg) = rttColors(ms: ms)
            return PillVisual(label: "\(ms) ms", foreground: fg, background: bg, showDot: true)
        }
        return PillVisual(label: L10n.t("不可达"), foreground: n4.danger, background: n4.dangerSoft, showDot: true)
    }

    var body: some View {
        let grooveShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        VStack(alignment: .leading, spacing: N4TokensGen.spaceS2) {
            HStack(spacing: N4TokensGen.spaceS2) {
                Text(L10n.t("下载镜像源"))
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    .foregroundStyle(n4.textSecondary)
                Spacer(minLength: 6)
                Button {
                    vm.probeUpdateSources(force: true)
                } label: {
                    HStack(spacing: 4) {
                        Image(systemName: "arrow.clockwise")
                            .font(.system(size: 11, weight: .semibold))
                        Text(vm.updateSourceProbing ? L10n.t("测速中…") : L10n.t("重新测速"))
                            .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    }
                    .foregroundStyle(vm.updateSourceProbing ? n4.textMuted : n4.textPrimary)
                    .padding(.horizontal, 10)
                    .frame(minHeight: 28)
                    .background(n4.keycapGradient, in: Capsule())
                    .overlay(Capsule().stroke(n4.chamferGradient(n4.chamferKeycap), lineWidth: n4.rimWidth))
                }
                .buttonStyle(.plain)
                .disabled(vm.updateSourceProbing)
            }

            VStack(spacing: 6) {
                sourceRow(
                    title: L10n.t("自动（推荐）"),
                    subtitle: L10n.t("优先阿里云深圳镜像，异常时自动回退 GitHub"),
                    pill: autoPill,
                    selected: vm.updateSourceMode == .auto
                ) {
                    selectMode(.auto)
                }
                sourceRow(
                    title: L10n.t("阿里云深圳镜像"),
                    subtitle: vm.updateMirrorConfigured
                        ? L10n.t("国内高速直连节点")
                        : L10n.t("当前构建未内置镜像地址"),
                    pill: mirrorPill,
                    selected: vm.updateSourceMode == .mirror
                ) {
                    selectMode(.mirror)
                }
                sourceRow(
                    title: L10n.t("GitHub 官方源"),
                    subtitle: "github.com/Syngnat/deskpeer",
                    pill: githubPill,
                    selected: vm.updateSourceMode == .github
                ) {
                    selectMode(.github)
                }
            }
            .padding(6)
            .background(n4.grooveGradient, in: grooveShape)
            .overlay(grooveShape.stroke(n4.chamferGradient(n4.chamferGroove), lineWidth: n4.rimWidth))
        }
        .onAppear {
            vm.probeUpdateSources(force: false)
        }
    }

    private func selectMode(_ mode: UpdateSourceMode) {
        guard vm.updateSourceMode != mode else { return }
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        withAnimation(N4Motion.snappy(reduced: reducedMotion)) {
            vm.setUpdateSourceMode(mode)
        }
    }

    @ViewBuilder
    private func sourceRow(
        title: String,
        subtitle: String,
        pill: PillVisual?,
        selected: Bool,
        onTap: @escaping () -> Void
    ) -> some View {
        let rowShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        Button(action: onTap) {
            HStack(spacing: 10) {
                ZStack {
                    if selected {
                        Circle()
                            .fill(n4.focusRing)
                            .frame(width: 16, height: 16)
                        Image(systemName: "checkmark")
                            .font(.system(size: 9, weight: .bold))
                            .foregroundStyle(n4.textOnPrimary)
                    } else {
                        Circle()
                            .stroke(n4.divider, lineWidth: 1.5)
                            .frame(width: 16, height: 16)
                    }
                }
                VStack(alignment: .leading, spacing: 2) {
                    Text(title)
                        .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                        .foregroundStyle(n4.textPrimary)
                        .lineLimit(1)
                    Text(subtitle)
                        .font(.system(size: N4TokensGen.textXs))
                        .foregroundStyle(n4.textMuted)
                        .lineLimit(2)
                        .multilineTextAlignment(.leading)
                }
                Spacer(minLength: 6)
                if let pill {
                    DeskPeerStatusPill(
                        label: pill.label,
                        showDot: pill.showDot,
                        foreground: pill.foreground,
                        background: pill.background
                    )
                }
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 9)
            .background {
                if selected {
                    rowShape
                        .fill(n4.thumbGradient)
                        .overlay(rowShape.stroke(n4.focusRing, lineWidth: 1))
                        .shadow(color: n4.thumbDrop, radius: 2, x: 0, y: 1)
                } else {
                    rowShape
                        .fill(n4.raisedGradient)
                        .overlay(rowShape.stroke(n4.divider, lineWidth: 1))
                }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}
