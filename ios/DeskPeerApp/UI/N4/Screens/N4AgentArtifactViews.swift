import DeskPeerCore
import SwiftUI
import UIKit

struct N4AgentSnapshotCard: View {
    @Environment(\.n4Palette) private var n4
    let snapshot: AgentDownloadedArtifact
    let onAttachToPrompt: () -> Void
    @State private var showFullScreen: Bool = false

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 6) {
                Image(systemName: "camera.viewfinder")
                    .font(.system(size: 12, weight: .semibold))
                    .foregroundStyle(n4.stageAccent)
                Text(L10n.t("主机桌面快照"))
                    .font(.system(size: N4TokensGen.textXs, weight: .bold))
                    .foregroundStyle(n4.stageText)
                if snapshot.artifact.width > 0 && snapshot.artifact.height > 0 {
                    Text("\(snapshot.artifact.width)×\(snapshot.artifact.height)")
                        .font(.system(size: 11, design: .monospaced))
                        .foregroundStyle(n4.stageMuted)
                }
                Spacer()
                Button(action: onAttachToPrompt) {
                    Text(L10n.t("附加到提问"))
                        .font(.system(size: N4TokensGen.textXs, weight: .bold))
                        .foregroundStyle(n4.stageAccentText)
                        .padding(.horizontal, 10)
                        .padding(.vertical, 5)
                        .background(n4.stageAccent, in: Capsule())
                }
                .buttonStyle(.plain)
            }

            if let uiImage = AgentAttachmentPreviewStore.shared.image(forArtifactId: snapshot.id, data: snapshot.data) {
                Button {
                    showFullScreen = true
                } label: {
                    Image(uiImage: uiImage)
                        .resizable()
                        .aspectRatio(contentMode: .fit)
                        .frame(maxHeight: 160)
                        .clipShape(RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous))
                }
                .buttonStyle(.plain)
                .fullScreenCover(isPresented: $showFullScreen) {
                    N4AgentSnapshotZoomSheet(image: uiImage, title: snapshot.artifact.name)
                }
            }
        }
        .padding(N4TokensGen.spaceS2)
        .background(n4.stageRaised, in: shape)
        .overlay(shape.strokeBorder(n4.stageBorder, lineWidth: 1))
    }
}

private struct N4AgentSnapshotZoomSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.n4Palette) private var n4
    let image: UIImage
    let title: String
    @State private var scale: CGFloat = 1.0

    var body: some View {
        NavigationStack {
            ZStack {
                n4.stageBg.ignoresSafeArea()
                Image(uiImage: image)
                    .resizable()
                    .aspectRatio(contentMode: .fit)
                    .scaleEffect(scale)
                    .gesture(
                        MagnificationGesture()
                            .onChanged { val in scale = max(1.0, min(val, 5.0)) }
                    )
                    .onTapGesture(count: 2) {
                        scale = (scale > 1.2) ? 1.0 : 2.2
                    }
            }
            .navigationTitle(title.isEmpty ? L10n.t("主机桌面快照") : title)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button(L10n.t("关闭")) { dismiss() }
                        .foregroundStyle(n4.stageText)
                }
            }
        }
        .preferredColorScheme(.dark)
    }
}

struct N4AgentArtifactsStrip: View {
    @Environment(\.n4Palette) private var n4
    let artifacts: [AgentArtifact]
    let downloaded: [String: AgentDownloadedArtifact]
    let onDownload: (AgentArtifact) -> Void
    @State private var shareItem: DownloadedIpaShareItem? = nil

    var body: some View {
        if !artifacts.isEmpty {
            VStack(alignment: .leading, spacing: 6) {
                ForEach(artifacts) { art in
                    artifactRow(art)
                }
            }
            .sheet(item: $shareItem) { item in
                ActivityShareView(fileURL: item.fileURL)
            }
        }
    }

    private func artifactRow(_ art: AgentArtifact) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        let local = downloaded[art.id]
        return VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 8) {
                Image(systemName: art.isImage ? "photo" : "doc.badge.arrow.up")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(n4.stageAccent)
                VStack(alignment: .leading, spacing: 1) {
                    Text(art.name)
                        .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                        .foregroundStyle(n4.stageText)
                        .lineLimit(1)
                    if art.size > 0 {
                        Text(AgentAttachmentHelper.formatCompactFileSize(art.size))
                            .font(.system(size: 10, design: .monospaced))
                            .foregroundStyle(n4.stageMuted)
                    }
                }
                Spacer()
                if let local {
                    Button {
                        exportToShareSheet(local)
                    } label: {
                        Text(L10n.t("导出"))
                            .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                            .foregroundStyle(n4.stageAccent)
                            .padding(.horizontal, 8)
                            .padding(.vertical, 4)
                            .background(n4.stageAccent.opacity(0.16), in: Capsule())
                    }
                    .buttonStyle(.plain)
                } else {
                    Button {
                        onDownload(art)
                    } label: {
                        Text(L10n.t("下载预览"))
                            .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                            .foregroundStyle(n4.stageText)
                            .padding(.horizontal, 8)
                            .padding(.vertical, 4)
                            .background(n4.stageBg, in: Capsule())
                    }
                    .buttonStyle(.plain)
                }
            }

            if art.isImage, let local, let img = AgentAttachmentPreviewStore.shared.image(forArtifactId: art.id, data: local.data) {
                Image(uiImage: img)
                    .resizable()
                    .aspectRatio(contentMode: .fit)
                    .frame(maxHeight: 160)
                    .clipShape(RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous))
            }
        }
        .padding(N4TokensGen.spaceS2)
        .background(n4.stageRaised, in: shape)
        .overlay(shape.strokeBorder(n4.stageBorder, lineWidth: 1))
    }

    private func exportToShareSheet(_ item: AgentDownloadedArtifact) {
        let name = AgentAttachmentHelper.sanitizeFileName(item.artifact.name)
        let tmp = FileManager.default.temporaryDirectory.appendingPathComponent(name)
        do {
            try item.data.write(to: tmp, options: .atomic)
            shareItem = DownloadedIpaShareItem(fileURL: tmp)
        } catch {
            // ignore transient export error
        }
    }
}
