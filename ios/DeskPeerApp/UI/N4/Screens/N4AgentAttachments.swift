import DeskPeerCore
import PhotosUI
import SwiftUI
import UIKit

struct N4AgentPendingAttachmentStrip: View {
    @Environment(\.n4Palette) private var n4
    let attachments: [AgentAttachmentItem]
    let onRemove: (String) -> Void
    @State private var previewItem: AgentImagePreviewItem?

    var body: some View {
        if !attachments.isEmpty {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 6) {
                    ForEach(attachments) { att in
                        attachmentChip(att)
                    }
                }
            }
            .sheet(item: $previewItem) { item in
                N4AgentImageLightboxSheet(item: item)
            }
        }
    }

    private func attachmentChip(_ att: AgentAttachmentItem) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        let hasError = !(att.error?.isEmpty ?? true)
        let borderColor = hasError ? n4.stageDanger : (att.uploading ? n4.stageAccent : n4.stageBorder)
        let bgColor = hasError ? n4.stageDanger.opacity(0.14) : n4.stageRaised
        let thumb = att.isImage ? AgentAttachmentPreviewStore.shared.image(for: att.id) : nil

        return HStack(spacing: 6) {
            if att.uploading {
                ProgressView()
                    .tint(n4.stageAccent)
                    .controlSize(.mini)
            } else if hasError {
                Image(systemName: "exclamationmark.triangle.fill")
                    .font(.system(size: 12))
                    .foregroundStyle(n4.stageDanger)
            } else if let thumb {
                Button {
                    previewItem = AgentImagePreviewItem(id: att.id, name: att.name, image: thumb)
                } label: {
                    Image(uiImage: thumb)
                        .resizable()
                        .scaledToFill()
                        .frame(width: 34, height: 34)
                        .clipShape(RoundedRectangle(cornerRadius: N4TokensGen.radiusXs, style: .continuous))
                }
                .buttonStyle(.plain)
            } else {
                Image(systemName: att.isImage ? "photo" : "doc.text")
                    .font(.system(size: 12, weight: .semibold))
                    .foregroundStyle(n4.stageAccent)
            }

            VStack(alignment: .leading, spacing: 1) {
                Text(att.name)
                    .font(.system(size: N4TokensGen.textXs, weight: .medium))
                    .foregroundStyle(hasError ? n4.stageDanger : n4.stageText)
                    .lineLimit(1)
                    .frame(maxWidth: 148, alignment: .leading)
                Text(subtitle(for: att, hasError: hasError))
                    .font(.system(size: 10, design: .monospaced))
                    .foregroundStyle(hasError ? n4.stageDanger : n4.stageMuted)
                    .lineLimit(1)
                    .frame(maxWidth: 148, alignment: .leading)
            }

            Button {
                onRemove(att.id)
            } label: {
                Image(systemName: "xmark")
                    .font(.system(size: 10, weight: .bold))
                    .foregroundStyle(n4.stageMuted)
                    .frame(width: 20, height: 20)
            }
            .buttonStyle(.plain)
            .accessibilityLabel(L10n.t("移除附件"))
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 5)
        .background(bgColor, in: shape)
        .overlay(shape.strokeBorder(borderColor, lineWidth: 1))
    }

    private func subtitle(for att: AgentAttachmentItem, hasError: Bool) -> String {
        if hasError {
            return att.error ?? L10n.t("上传失败")
        }
        if att.uploading {
            let pct = Int((min(1.0, max(0.0, att.progress)) * 100.0).rounded())
            return "\(pct)%"
        }
        return AgentAttachmentHelper.formatCompactFileSize(att.size)
    }
}

struct N4AgentMessageAttachments: View {
    @Environment(\.n4Palette) private var n4
    let attachments: [AgentAttachmentItem]
    @State private var previewItem: AgentImagePreviewItem?

    var body: some View {
        if !attachments.isEmpty {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 6) {
                    ForEach(attachments) { att in
                        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
                        if att.isImage, let thumb = AgentAttachmentPreviewStore.shared.image(for: att.id) {
                            Button {
                                previewItem = AgentImagePreviewItem(id: att.id, name: att.name, image: thumb)
                            } label: {
                                VStack(alignment: .leading, spacing: 0) {
                                    Image(uiImage: thumb)
                                        .resizable()
                                        .scaledToFill()
                                        .frame(width: 144, height: 88)
                                        .clipped()
                                    Text(att.name)
                                        .font(.system(size: 11, weight: .medium))
                                        .foregroundStyle(n4.stageAccentText)
                                        .lineLimit(1)
                                        .frame(width: 132, alignment: .leading)
                                        .padding(.horizontal, 6)
                                        .padding(.vertical, 4)
                                }
                                .background(n4.stageBg.opacity(0.28), in: shape)
                                .clipShape(shape)
                            }
                            .buttonStyle(.plain)
                        } else {
                            HStack(spacing: 5) {
                                Image(systemName: att.isImage ? "photo" : "doc.text")
                                    .font(.system(size: 11, weight: .semibold))
                                    .foregroundStyle(n4.stageAccentText)
                                Text(att.name)
                                    .font(.system(size: N4TokensGen.textXs, weight: .medium))
                                    .foregroundStyle(n4.stageAccentText)
                                    .lineLimit(1)
                                    .frame(maxWidth: 140, alignment: .leading)
                                if att.size > 0 {
                                    Text(AgentAttachmentHelper.formatCompactFileSize(att.size))
                                        .font(.system(size: 10, design: .monospaced))
                                        .foregroundStyle(n4.stageAccentText.opacity(0.8))
                                }
                            }
                            .padding(.horizontal, 8)
                            .padding(.vertical, 4)
                            .background(n4.stageBg.opacity(0.22), in: shape)
                        }
                    }
                }
            }
            .sheet(item: $previewItem) { item in
                N4AgentImageLightboxSheet(item: item)
            }
        }
    }
}

struct N4AgentAttachButtons: View {
    @Environment(\.n4Palette) private var n4
    @Binding var photoItems: [PhotosPickerItem]
    let enabled: Bool
    let onOpenFileImporter: () -> Void

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        HStack(spacing: 6) {
            PhotosPicker(
                selection: $photoItems,
                maxSelectionCount: AgentPolicy.maxAttachmentsPerRun,
                matching: .images
            ) {
                Image(systemName: "photo.on.rectangle")
                    .font(.system(size: 15, weight: .semibold))
                    .foregroundStyle(enabled ? n4.stageText : n4.stageMuted)
                    .frame(width: 38, height: 42)
                    .background(n4.stageBg, in: shape)
                    .overlay(shape.strokeBorder(n4.stageBorder, lineWidth: 1))
            }
            .disabled(!enabled)
            .accessibilityLabel(L10n.t("相册图片 / 截图"))

            Button(action: onOpenFileImporter) {
                Image(systemName: "paperclip")
                    .font(.system(size: 15, weight: .semibold))
                    .foregroundStyle(enabled ? n4.stageText : n4.stageMuted)
                    .frame(width: 38, height: 42)
                    .background(n4.stageBg, in: shape)
                    .overlay(shape.strokeBorder(n4.stageBorder, lineWidth: 1))
            }
            .buttonStyle(.plain)
            .disabled(!enabled)
            .accessibilityLabel(L10n.t("选择文件"))
        }
    }
}

struct N4AgentErrorCard: View {
    @Environment(\.n4Palette) private var n4
    let errorText: String
    let canRetry: Bool
    let onRetry: () -> Void
    @State private var copied: Bool = false

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        let btnShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusXs, style: .continuous)
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .top, spacing: 6) {
                Image(systemName: "exclamationmark.triangle.fill")
                    .font(.system(size: 12))
                    .foregroundStyle(n4.stageDanger)
                Text(errorText)
                    .font(.system(size: N4TokensGen.textXs))
                    .foregroundStyle(n4.stageDanger)
                    .textSelection(.enabled)
            }
            HStack(spacing: 8) {
                if canRetry {
                    Button(action: onRetry) {
                        HStack(spacing: 4) {
                            Image(systemName: "arrow.clockwise").font(.system(size: 11, weight: .semibold))
                            Text(L10n.t("重试")).font(.system(size: N4TokensGen.textXs, weight: .semibold))
                        }
                        .foregroundStyle(n4.stageDanger)
                        .padding(.horizontal, 8)
                        .padding(.vertical, 4)
                        .background(n4.stageDanger.opacity(0.18), in: btnShape)
                        .overlay(btnShape.strokeBorder(n4.stageDanger.opacity(0.5), lineWidth: 1))
                    }
                    .buttonStyle(.plain)
                }
                Button {
                    UIPasteboard.general.string = errorText
                    copied = true
                    Task {
                        try? await Task.sleep(nanoseconds: 1_500_000_000)
                        await MainActor.run { copied = false }
                    }
                } label: {
                    HStack(spacing: 4) {
                        Image(systemName: copied ? "checkmark" : "doc.on.doc").font(.system(size: 11))
                        Text(copied ? L10n.t("已复制") : L10n.t("复制错误"))
                            .font(.system(size: N4TokensGen.textXs, weight: .medium))
                    }
                    .foregroundStyle(copied ? n4.stageAccent : n4.stageMuted)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 4)
                    .background(n4.stageRaised, in: btnShape)
                    .overlay(btnShape.strokeBorder(n4.stageBorder, lineWidth: 1))
                }
                .buttonStyle(.plain)
            }
        }
        .padding(N4TokensGen.spaceS2)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(n4.stageDanger.opacity(0.14), in: shape)
        .overlay(shape.strokeBorder(n4.stageDanger.opacity(0.45), lineWidth: 1))
    }
}
