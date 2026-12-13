import DeskPeerCore
import SwiftUI
import UIKit

struct UpdatePromptSheet: View {
    @Environment(\.deskPeerPalette) private var p
    @Environment(\.openURL) private var openURL
    @EnvironmentObject private var vm: AppViewModel

    let release: AppReleaseInfo

    private var formattedSize: String {
        guard release.size > 0 else { return "" }
        return ByteCountFormatter.string(fromByteCount: release.size, countStyle: .file)
    }

    private var versionSubtitle: String {
        if formattedSize.isEmpty {
            return "v\(vm.currentAppVersion) → v\(release.version)"
        }
        return "v\(vm.currentAppVersion) → v\(release.version) · \(formattedSize)"
    }

    private var activeErrorGuide: UpdateErrorGuide? {
        if let guide = vm.updateState.errorGuide {
            return guide
        }
        if let err = vm.updateState.errorMessage, !err.isEmpty {
            return UpdateErrorGuide.classify(
                rawMessage: err,
                hasRelease: true,
                releaseURL: release.releaseUrl,
                sourceMode: vm.updateSourceMode
            )
        }
        return nil
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                HStack(spacing: 12) {
                    ZStack {
                        RoundedRectangle(cornerRadius: 14, style: .continuous)
                            .fill(p.accentSoft)
                        Image(systemName: "arrow.down.circle.fill")
                            .font(.system(size: 22))
                            .foregroundStyle(p.accent)
                    }
                    .frame(width: 44, height: 44)

                    VStack(alignment: .leading, spacing: 3) {
                        Text(L10n.f("发现新版本 v%@", release.version))
                            .font(.title3.weight(.semibold))
                            .foregroundStyle(p.textPrimary)
                        Text(versionSubtitle)
                            .font(.caption)
                            .foregroundStyle(p.textMuted)
                    }
                    Spacer()
                }

                Spacer().frame(height: 16)
                DeskPeerSectionLabel(text: L10n.t("更新内容"))
                Spacer().frame(height: 8)

                ScrollView {
                    if release.releaseNotes.isEmpty {
                        Text(L10n.t("此版本暂无更新说明。"))
                            .font(.subheadline)
                            .foregroundStyle(p.textMuted)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(14)
                    } else {
                        VStack(alignment: .leading, spacing: 8) {
                            let lines = release.releaseNotes
                                .components(separatedBy: "\n")
                                .map { $0.trimmingCharacters(in: .whitespaces) }
                                .filter { !$0.isEmpty }
                            ForEach(Array(lines.enumerated()), id: \.offset) { _, line in
                                if line.hasPrefix("• ") {
                                    let body = String(line.dropFirst(2))
                                    HStack(alignment: .top, spacing: 8) {
                                        Circle()
                                            .fill(p.accent)
                                            .frame(width: 5, height: 5)
                                            .padding(.top, 7)
                                        Text(body)
                                            .font(.subheadline)
                                            .foregroundStyle(p.textPrimary)
                                            .fixedSize(horizontal: false, vertical: true)
                                    }
                                } else {
                                    Text(line)
                                        .font(.subheadline.weight(.semibold))
                                        .foregroundStyle(p.textPrimary)
                                        .fixedSize(horizontal: false, vertical: true)
                                }
                            }
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(14)
                    }
                }
                .frame(minHeight: 88, maxHeight: activeErrorGuide == nil ? 240 : 150)
                .background(p.surfaceAlt)
                .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
                .overlay(RoundedRectangle(cornerRadius: 14, style: .continuous).stroke(p.border, lineWidth: 1))

                Spacer().frame(height: 10)
                Text(L10n.t("下载完成后将自动打开系统分享/安装菜单，可选择 TrollStore、AltStore、SideStore 或“存储到文件”安装。"))
                    .font(.caption)
                    .foregroundStyle(p.textMuted)

                if vm.updateState.downloading {
                    Spacer().frame(height: 12)
                    VStack(alignment: .leading, spacing: 6) {
                        HStack {
                            Text(L10n.t("正在下载安装包…"))
                                .font(.caption)
                                .foregroundStyle(p.textSecondary)
                            Spacer()
                            Text("\(Int((vm.updateState.downloadProgress * 100).rounded()))%")
                                .font(.caption.weight(.semibold))
                                .foregroundStyle(p.accent)
                        }
                        ProgressView(value: vm.updateState.downloadProgress, total: 1.0)
                            .tint(p.accent)
                    }
                }

                if let guide = activeErrorGuide {
                    Spacer().frame(height: 12)
                    guidedErrorBox(guide)
                }

                Spacer().frame(height: 18)
                if vm.updateState.downloading {
                    HStack(spacing: 10) {
                        DeskPeerButton(label: L10n.t("取消下载"), variant: .secondary) {
                            vm.cancelUpdateDownload()
                        }
                        .frame(maxWidth: 132)

                        DeskPeerButton(
                            label: L10n.t("后台下载"), variant: .primary,
                            icon: "arrow.down.circle"
                        ) {
                            vm.skipUpdate()
                        }
                    }
                } else if let guide = activeErrorGuide {
                    HStack(spacing: 10) {
                        DeskPeerButton(label: L10n.t("跳过"), variant: .secondary) {
                            vm.skipUpdate()
                        }
                        .frame(maxWidth: 112)

                        DeskPeerButton(
                            label: L10n.t("重试"), variant: .primary,
                            icon: "arrow.clockwise"
                        ) {
                            Task { await vm.downloadAndInstallUpdate() }
                        }
                    }
                    Spacer().frame(height: 10)
                    DeskPeerButton(
                        label: L10n.t("前往 GitHub 手动下载"), variant: .secondary,
                        icon: "safari"
                    ) {
                        openURL(guide.manualDownloadURL)
                    }
                } else {
                    HStack(spacing: 10) {
                        DeskPeerButton(label: L10n.t("跳过"), variant: .secondary) {
                            vm.skipUpdate()
                        }
                        .frame(maxWidth: 132)

                        DeskPeerButton(
                            label: vm.updateState.downloadedFileURL != nil ? L10n.t("打开安装包") : L10n.t("下载并安装"), variant: .primary,
                            icon: "arrow.down.circle"
                        ) {
                            Task { await vm.downloadAndInstallUpdate() }
                        }
                    }

                    if let releaseUrl = release.releaseUrl ?? URL(string: release.ipaUrl.absoluteString) {
                        Spacer().frame(height: 10)
                        Button {
                            openURL(releaseUrl)
                        } label: {
                            Text(L10n.t("在浏览器打开下载页"))
                                .font(.caption.weight(.medium))
                                .foregroundStyle(p.accent)
                                .frame(maxWidth: .infinity, minHeight: 32)
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
            .padding(20)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .background(p.bg.ignoresSafeArea())
    }

    private func guidedErrorBox(_ guide: UpdateErrorGuide) -> some View {
        let boxShape = RoundedRectangle(cornerRadius: 12, style: .continuous)
        let detailShape = RoundedRectangle(cornerRadius: 8, style: .continuous)
        return VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .top, spacing: 8) {
                Image(systemName: "exclamationmark.triangle.fill")
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(p.danger)
                    .padding(.top, 1)
                VStack(alignment: .leading, spacing: 3) {
                    Text(guide.title)
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(p.danger)
                        .fixedSize(horizontal: false, vertical: true)
                    Text(guide.summary)
                        .font(.caption)
                        .foregroundStyle(p.textSecondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }

            if !guide.steps.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    Text(L10n.t("建议解决步骤"))
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(p.textSecondary)
                    ForEach(Array(guide.steps.enumerated()), id: \.offset) { index, step in
                        HStack(alignment: .top, spacing: 6) {
                            Text("\(index + 1).")
                                .font(.caption.monospaced().weight(.semibold))
                                .foregroundStyle(p.textMuted)
                            Text(step)
                                .font(.caption)
                                .foregroundStyle(p.textPrimary)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                    }
                }
            }

            if !guide.technicalDetail.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    HStack {
                        Text(L10n.t("技术详情"))
                            .font(.caption2.weight(.semibold))
                            .foregroundStyle(p.textMuted)
                        Spacer()
                        Button {
                            vm.copyUpdateErrorDetail(guide.technicalDetail)
                        } label: {
                            Text(L10n.t("复制"))
                                .font(.caption2.weight(.semibold))
                                .foregroundStyle(p.accent)
                        }
                        .buttonStyle(.plain)
                    }
                    Text(guide.technicalDetail)
                        .font(.caption2.monospaced())
                        .foregroundStyle(p.textMuted)
                        .textSelection(.enabled)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .padding(8)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(p.surfaceAlt, in: detailShape)
                .overlay(detailShape.stroke(p.border, lineWidth: 1))
            }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(p.dangerSoft, in: boxShape)
        .overlay(boxShape.stroke(p.danger.opacity(0.35), lineWidth: 1))
    }
}

struct ActivityShareView: UIViewControllerRepresentable {
    let fileURL: URL

    func makeUIViewController(context: Context) -> UIActivityViewController {
        let controller = UIActivityViewController(activityItems: [fileURL], applicationActivities: nil)
        if let popover = controller.popoverPresentationController {
            let rootView = UIApplication.shared.connectedScenes
                .compactMap { $0 as? UIWindowScene }
                .flatMap { $0.windows }
                .first { $0.isKeyWindow }?
                .rootViewController?
                .view
            popover.sourceView = rootView
            if let rootView {
                popover.sourceRect = CGRect(x: rootView.bounds.midX, y: rootView.bounds.midY, width: 0, height: 0)
            }
            popover.permittedArrowDirections = []
        }
        return controller
    }

    func updateUIViewController(_ uiViewController: UIActivityViewController, context: Context) {}
}
