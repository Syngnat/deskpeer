import DeskPeerCore
import SwiftUI
import UIKit

struct N4AgentFilePreviewSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.n4Palette) private var n4
    @ObservedObject var agentStore: SessionAgentStore
    let targetPath: String
    let targetLine: Int

    private var st: AgentSessionState { agentStore.state }

    var body: some View {
        NavigationStack {
            VStack(spacing: 0) {
                if let err = st.filePreviewError, !err.isEmpty {
                    Text(err)
                        .font(.system(size: N4TokensGen.textSm))
                        .foregroundStyle(n4.danger)
                        .padding(N4TokensGen.spaceS3)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(n4.dangerSoft)
                }
                if st.isLoadingFilePreview {
                    Spacer()
                    ProgressView(L10n.t("正在读取文件内容…"))
                        .tint(n4.focusRing)
                    Spacer()
                } else if let preview = st.filePreview {
                    headerStrip(preview)
                    if preview.binary {
                        Spacer()
                        Text(L10n.t("二进制文件，无法以文本预览。"))
                            .font(.system(size: N4TokensGen.textSm))
                            .foregroundStyle(n4.textMuted)
                        Spacer()
                    } else {
                        codeLinesView(preview)
                    }
                } else {
                    Spacer()
                    Text(L10n.t("暂无文件内容"))
                        .font(.system(size: N4TokensGen.textSm))
                        .foregroundStyle(n4.textMuted)
                    Spacer()
                }
            }
            .background(n4.stageBg.ignoresSafeArea())
            .navigationTitle(AgentPathHelper.lastComponent(of: targetPath))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button(L10n.t("关闭")) { dismiss() }
                        .foregroundStyle(n4.stageText)
                }
            }
        }
        .preferredColorScheme(.dark)
        .onAppear {
            let start = max(1, targetLine - 30)
            agentStore.readWorkspaceFile(path: targetPath, startLine: start, maxLines: 200)
        }
    }

    private func headerStrip(_ preview: AgentFilePreview) -> some View {
        HStack(spacing: 8) {
            Text(preview.path)
                .font(.system(size: 11, design: .monospaced))
                .foregroundStyle(n4.stageMuted)
                .lineLimit(1)
                .truncationMode(.middle)
            Spacer()
            Text("L\(preview.startLine)-\(preview.endLine) / \(preview.totalLines)")
                .font(.system(size: 11, design: .monospaced))
                .foregroundStyle(n4.stageAccent)
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, 8)
        .background(n4.stageSurface)
        .overlay(alignment: .bottom) { Rectangle().fill(n4.stageBorder).frame(height: 1) }
    }

    private func codeLinesView(_ preview: AgentFilePreview) -> some View {
        let lines = preview.content.replacingOccurrences(of: "\r\n", with: "\n")
            .split(separator: "\n", omittingEmptySubsequences: false)
        return ScrollViewReader { proxy in
            ScrollView([.vertical, .horizontal], showsIndicators: true) {
                LazyVStack(alignment: .leading, spacing: 0) {
                    ForEach(Array(lines.enumerated()), id: \.offset) { idx, line in
                        let lineNo = preview.startLine + idx
                        let isHighlighted = (targetLine > 0 && lineNo == targetLine)
                        HStack(alignment: .top, spacing: 10) {
                            Text("\(lineNo)")
                                .font(.system(size: 11, design: .monospaced))
                                .foregroundStyle(isHighlighted ? n4.stageAccent : n4.stageMuted)
                                .frame(width: 42, alignment: .trailing)
                            Text(String(line))
                                .font(.system(size: 12, design: .monospaced))
                                .foregroundStyle(n4.stageText)
                                .textSelection(.enabled)
                        }
                        .padding(.horizontal, N4TokensGen.spaceS2)
                        .padding(.vertical, 2)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(isHighlighted ? n4.stageAccent.opacity(0.18) : Color.clear)
                        .id(lineNo)
                    }
                }
                .padding(.vertical, N4TokensGen.spaceS2)
            }
            .onAppear {
                if targetLine >= preview.startLine && targetLine <= preview.endLine {
                    DispatchQueue.main.asyncAfter(deadline: .now() + 0.1) {
                        proxy.scrollTo(targetLine, anchor: .center)
                    }
                }
            }
        }
    }
}

struct N4AgentCodeBlockCard: View {
    @Environment(\.n4Palette) private var n4
    let language: String
    let code: String
    @State private var copied: Bool = false

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text(language.isEmpty ? "code" : language)
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold, design: .monospaced))
                    .foregroundStyle(n4.stageMuted)
                Spacer()
                Button {
                    UIPasteboard.general.string = code
                    copied = true
                    Task {
                        try? await Task.sleep(nanoseconds: 1_500_000_000)
                        await MainActor.run { copied = false }
                    }
                } label: {
                    HStack(spacing: 4) {
                        Image(systemName: copied ? "checkmark" : "doc.on.doc").font(.system(size: 11))
                        Text(copied ? L10n.t("已复制") : L10n.t("复制")).font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    }
                    .foregroundStyle(copied ? n4.stageAccent : n4.stageText)
                }
                .buttonStyle(.plain)
            }
            .padding(.horizontal, N4TokensGen.spaceS2)
            .padding(.vertical, 6)
            .background(n4.stageRaised)

            ScrollView(.horizontal, showsIndicators: true) {
                Text(code)
                    .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                    .foregroundStyle(n4.stageText)
                    .textSelection(.enabled)
                    .padding(N4TokensGen.spaceS2)
            }
            .background(n4.stageBg)
        }
        .clipShape(shape)
        .overlay(shape.strokeBorder(n4.stageBorder, lineWidth: 1))
    }
}
