import DeskPeerCore
import SwiftUI

struct UpdateSourceBlock: View {
    @EnvironmentObject private var vm: AppViewModel
    @Environment(\.deskPeerPalette) private var p

    private struct PillVisual {
        let label: String
        let tint: Color
        let showDot: Bool
    }

    private func rttTint(ms: Int) -> Color {
        if ms <= 120 { return p.success }
        if ms <= 350 { return p.warning }
        return p.danger
    }

    private var autoPill: PillVisual? {
        let probe = vm.updateSourceProbe
        if vm.updateSourceProbing && probe == nil {
            return PillVisual(label: L10n.t("测速中…"), tint: p.textMuted, showDot: false)
        }
        guard let probe else { return nil }
        if vm.updateMirrorConfigured, probe.mirror.reachable, let ms = probe.mirror.rttMs {
            return PillVisual(label: L10n.f("首选 · %d ms", ms), tint: p.success, showDot: true)
        }
        if probe.github.reachable, let ms = probe.github.rttMs {
            return PillVisual(label: L10n.f("回退 · %d ms", ms), tint: p.warning, showDot: true)
        }
        return PillVisual(label: L10n.t("不可达"), tint: p.danger, showDot: true)
    }

    private var mirrorPill: PillVisual? {
        if !vm.updateMirrorConfigured {
            return PillVisual(label: L10n.t("未配置"), tint: p.textMuted, showDot: false)
        }
        let probe = vm.updateSourceProbe
        if vm.updateSourceProbing && probe == nil {
            return PillVisual(label: L10n.t("测速中…"), tint: p.textMuted, showDot: false)
        }
        guard let probe else { return nil }
        if probe.mirror.reachable, let ms = probe.mirror.rttMs {
            return PillVisual(label: "\(ms) ms", tint: rttTint(ms: ms), showDot: true)
        }
        return PillVisual(label: L10n.t("不可达"), tint: p.danger, showDot: true)
    }

    private var githubPill: PillVisual? {
        let probe = vm.updateSourceProbe
        if vm.updateSourceProbing && probe == nil {
            return PillVisual(label: L10n.t("测速中…"), tint: p.textMuted, showDot: false)
        }
        guard let probe else { return nil }
        if probe.github.reachable, let ms = probe.github.rttMs {
            return PillVisual(label: "\(ms) ms", tint: rttTint(ms: ms), showDot: true)
        }
        return PillVisual(label: L10n.t("不可达"), tint: p.danger, showDot: true)
    }

    var body: some View {
        let grooveShape = RoundedRectangle(cornerRadius: 12, style: .continuous)
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                Text(L10n.t("下载镜像源"))
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(p.textSecondary)
                Spacer(minLength: 6)
                Button {
                    vm.probeUpdateSources(force: true)
                } label: {
                    HStack(spacing: 4) {
                        Image(systemName: "arrow.clockwise")
                            .font(.caption.weight(.semibold))
                        Text(vm.updateSourceProbing ? L10n.t("测速中…") : L10n.t("重新测速"))
                            .font(.caption.weight(.semibold))
                    }
                    .foregroundStyle(vm.updateSourceProbing ? p.textMuted : p.accent)
                    .padding(.horizontal, 10)
                    .frame(minHeight: 28)
                    .background(p.surfaceAlt, in: Capsule())
                    .overlay(Capsule().stroke(p.border, lineWidth: 1))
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
                    vm.setUpdateSourceMode(.auto)
                }
                sourceRow(
                    title: L10n.t("阿里云深圳镜像"),
                    subtitle: vm.updateMirrorConfigured
                        ? L10n.t("国内高速直连节点")
                        : L10n.t("当前构建未内置镜像地址"),
                    pill: mirrorPill,
                    selected: vm.updateSourceMode == .mirror
                ) {
                    vm.setUpdateSourceMode(.mirror)
                }
                sourceRow(
                    title: L10n.t("GitHub 官方源"),
                    subtitle: "github.com/Syngnat/deskpeer",
                    pill: githubPill,
                    selected: vm.updateSourceMode == .github
                ) {
                    vm.setUpdateSourceMode(.github)
                }
            }
            .padding(6)
            .background(p.surfaceAlt, in: grooveShape)
            .overlay(grooveShape.stroke(p.border, lineWidth: 1))
        }
        .onAppear {
            vm.probeUpdateSources(force: false)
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
        let rowShape = RoundedRectangle(cornerRadius: 10, style: .continuous)
        Button(action: onTap) {
            HStack(spacing: 10) {
                ZStack {
                    if selected {
                        Circle()
                            .fill(p.accent)
                            .frame(width: 16, height: 16)
                        Image(systemName: "checkmark")
                            .font(.system(size: 9, weight: .bold))
                            .foregroundStyle(p.accentText)
                    } else {
                        Circle()
                            .stroke(p.border, lineWidth: 1.5)
                            .frame(width: 16, height: 16)
                    }
                }
                VStack(alignment: .leading, spacing: 2) {
                    Text(title)
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(p.textPrimary)
                        .lineLimit(1)
                    Text(subtitle)
                        .font(.caption)
                        .foregroundStyle(p.textMuted)
                        .lineLimit(2)
                        .multilineTextAlignment(.leading)
                }
                Spacer(minLength: 6)
                if let pill {
                    DeskPeerStatusPill(
                        label: pill.label,
                        showDot: pill.showDot,
                        tint: pill.tint
                    )
                }
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 9)
            .background(selected ? p.accentSoft : p.surface, in: rowShape)
            .overlay(rowShape.stroke(selected ? p.accentBorder : p.border, lineWidth: 1))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}
