import DeskPeerCore
import SwiftUI

struct N4UpdateErrorCard: View {
    @Environment(\.n4Palette) private var n4
    @Environment(\.openURL) private var openURL

    let guide: UpdateErrorGuide
    var retrying: Bool = false
    let onRetry: () -> Void
    var onCopyDetail: ((String) -> Void)? = nil

    var body: some View {
        let cardShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        let detailShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)

        VStack(alignment: .leading, spacing: N4TokensGen.spaceS2) {
            HStack(alignment: .top, spacing: N4TokensGen.spaceS2) {
                Image(systemName: "exclamationmark.triangle.fill")
                    .font(.system(size: 15, weight: .semibold))
                    .foregroundStyle(n4.danger)
                    .padding(.top, 1)
                VStack(alignment: .leading, spacing: 3) {
                    Text(guide.title)
                        .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                        .foregroundStyle(n4.danger)
                        .fixedSize(horizontal: false, vertical: true)
                    Text(guide.summary)
                        .font(.system(size: N4TokensGen.textXs))
                        .foregroundStyle(n4.textSecondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }

            if !guide.steps.isEmpty {
                VStack(alignment: .leading, spacing: 5) {
                    Text(L10n.t("建议解决步骤"))
                        .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                        .foregroundStyle(n4.textSecondary)
                    ForEach(Array(guide.steps.enumerated()), id: \.offset) { index, step in
                        HStack(alignment: .top, spacing: 6) {
                            Text("\(index + 1).")
                                .font(.system(size: N4TokensGen.textXs, weight: .semibold, design: .monospaced))
                                .foregroundStyle(n4.textMuted)
                            Text(step)
                                .font(.system(size: N4TokensGen.textXs))
                                .foregroundStyle(n4.textPrimary)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                    }
                }
                .padding(.top, 2)
            }

            if !guide.technicalDetail.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    HStack {
                        Text(L10n.t("技术详情"))
                            .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                            .foregroundStyle(n4.textMuted)
                        Spacer()
                        if let onCopyDetail {
                            Button {
                                onCopyDetail(guide.technicalDetail)
                            } label: {
                                Text(L10n.t("复制"))
                                    .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                                    .foregroundStyle(n4.focusRing)
                                    .padding(.horizontal, N4TokensGen.spaceS2)
                                    .padding(.vertical, 3)
                                    .background(n4.raisedStart, in: Capsule())
                                    .overlay(Capsule().stroke(n4.divider, lineWidth: 1))
                            }
                            .buttonStyle(.plain)
                        }
                    }
                    Text(guide.technicalDetail)
                        .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                        .foregroundStyle(n4.textMuted)
                        .textSelection(.enabled)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .padding(N4TokensGen.spaceS2)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(n4.grooveStart, in: detailShape)
                .overlay(detailShape.stroke(n4.divider, lineWidth: 1))
            }

            VStack(spacing: N4TokensGen.spaceS2) {
                DeskPeerButton(
                    label: L10n.t("重试"),
                    icon: "arrow.clockwise",
                    loading: retrying,
                    disabled: retrying,
                    action: onRetry
                )
                DeskPeerButton(
                    label: L10n.t("前往 GitHub 手动下载"),
                    variant: .secondary,
                    icon: "safari"
                ) {
                    openURL(guide.manualDownloadURL)
                }
            }
            .padding(.top, 2)
        }
        .padding(N4TokensGen.spaceS3)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(n4.dangerSoft, in: cardShape)
        .overlay(cardShape.stroke(n4.danger.opacity(0.35), lineWidth: 1))
    }
}
