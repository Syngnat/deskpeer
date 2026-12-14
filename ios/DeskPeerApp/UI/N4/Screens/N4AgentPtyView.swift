import DeskPeerCore
import SwiftUI
import UIKit

struct N4AgentPtyView: View {
    @ObservedObject var agentStore: SessionAgentStore
    let activeAgentName: String
    let workspaceLabel: String
    let onOpenModelSheet: () -> Void

    @Environment(\.n4Palette) private var n4
    @State private var inputText: String = ""
    @State private var copiedFeedback: Bool = false
    @State private var autoFollowBottom: Bool = true
    @State private var ctrlLatched: Bool = false
    @State private var lastMeasuredCols: Int = 0
    @State private var lastMeasuredRows: Int = 0
    @FocusState private var inputFocused: Bool

    private var st: AgentSessionState { agentStore.state }
    private var inputDisabled: Bool { st.ptyExited || !st.ptyReady || st.ptyError != nil }
    private var renderedOutput: String { st.ptyLines.joined(separator: "\n") }
    private var scrollToken: String { "\(st.ptyLines.count):\(st.ptyLines.last ?? "")" }

    private var subtitleText: String {
        let t = st.ptyTitle.trimmingCharacters(in: .whitespacesAndNewlines)
        if !t.isEmpty { return t }
        if st.ptyReady {
            return "\(activeAgentName) · \(workspaceLabel)"
        }
        return L10n.t("正在启动远程 Agent 终端…")
    }

    var body: some View {
        VStack(spacing: 0) {
            subHeaderBar
            ptyBanner
            terminalCanvas
            ptySlashSuggestions
            softKeyStrip
            commandBar
        }
    }

    @ViewBuilder
    private var ptySlashSuggestions: some View {
        let matches = AgentSlashCommand.matchingAll(inputText, cliCommands: st.selectedAgent?.slashCommands ?? [])
            .filter { $0.isCli }
        if !matches.isEmpty && !inputDisabled {
            N4AgentSlashAtMenus(
                promptText: inputText,
                cliSlashCommands: st.selectedAgent?.slashCommands ?? [],
                fileMatches: [],
                isSearchingFiles: false,
                onSelectSlash: { item in
                    inputText = "\(item.command) "
                },
                onSelectFileMatch: { _ in }
            )
            .padding(.horizontal, N4TokensGen.spaceS3)
            .padding(.bottom, 4)
        }
    }

    private var subHeaderBar: some View {
        HStack(spacing: 6) {
            Text(subtitleText)
                .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                .foregroundStyle(n4.stageMuted)
                .lineLimit(1)

            Spacer(minLength: 4)

            if st.selectedAgent != nil {
                let modelChip = N4AgentModelLabelHelper.chipLabel(agent: st.selectedAgent, selectedModel: st.selectedModel)
                actionChip(
                    icon: "cpu",
                    label: modelChip,
                    tint: (!st.selectedModel.isEmpty || !st.selectedEffort.isEmpty) ? n4.stageAccent : n4.stageText,
                    action: onOpenModelSheet
                )
            }
            if st.canUseChat {
                actionChip(icon: "bubble.left.and.bubble.right", label: L10n.t("返回对话"), tint: n4.stageAccent) {
                    agentStore.switchMode(.chat)
                }
            }
            actionChip(icon: copiedFeedback ? "checkmark" : "doc.on.doc", label: copiedFeedback ? L10n.t("已复制") : L10n.t("复制"), tint: copiedFeedback ? n4.stageAccent : n4.stageText) {
                copyOutput()
            }
            actionChip(icon: "arrow.clockwise", label: L10n.t("重启"), tint: n4.stageText) {
                agentStore.restartPty()
            }
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, 6)
        .background(n4.stageSurface)
        .overlay(alignment: .bottom) {
            Rectangle().fill(n4.stageBorder).frame(height: 1)
        }
    }

    @ViewBuilder
    private var ptyBanner: some View {
        if st.ptyModelOrEffortChanged {
            ptyBannerRow(
                icon: "cpu",
                text: L10n.t("模型或推理强度已变更，重启终端即可生效。"),
                tint: n4.stageAccent,
                actionTitle: L10n.t("重启")
            ) {
                agentStore.restartPty()
            }
        }
        if let err = st.ptyError, !err.isEmpty {
            ptyBannerRow(icon: "exclamationmark.triangle.fill", text: err, tint: n4.stageDanger, actionTitle: L10n.t("重试")) {
                agentStore.restartPty()
            }
        } else if st.ptyExited {
            ptyBannerRow(
                icon: "terminal",
                text: L10n.f("Agent 进程已退出（退出码 %ld）", st.ptyExitCode ?? 0),
                tint: n4.stageWarning,
                actionTitle: L10n.t("重启 Agent")
            ) {
                agentStore.restartPty()
            }
        }
    }

    private func ptyBannerRow(icon: String, text: String, tint: Color, actionTitle: String, action: @escaping () -> Void) -> some View {
        HStack(spacing: N4TokensGen.spaceS2) {
            Image(systemName: icon)
                .font(.system(size: 13, weight: .semibold))
                .foregroundStyle(tint)
            Text(text)
                .font(.system(size: N4TokensGen.textXs, weight: .medium))
                .foregroundStyle(n4.stageText)
                .lineLimit(2)
            Spacer(minLength: 4)
            Button(action: action) {
                Text(actionTitle)
                    .font(.system(size: N4TokensGen.textXs, weight: .bold))
                    .foregroundStyle(tint)
                    .padding(.horizontal, 10)
                    .padding(.vertical, 6)
                    .background(n4.stageRaised, in: Capsule())
                    .overlay(Capsule().stroke(n4.stageBorder, lineWidth: 1))
            }
            .buttonStyle(.plain)
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, N4TokensGen.spaceS2)
        .background(n4.stageRaised)
        .overlay(alignment: .bottom) {
            Rectangle().fill(n4.stageBorder).frame(height: 1)
        }
    }

    private var terminalCanvas: some View {
        ScrollViewReader { proxy in
            ZStack(alignment: .bottomTrailing) {
                ScrollView([.vertical, .horizontal], showsIndicators: true) {
                    VStack(alignment: .leading, spacing: 0) {
                        if renderedOutput.isEmpty {
                            Text(st.ptyReady ? L10n.t("Agent 终端已连接，输入指令开始交互。") : L10n.t("正在等待远程 Agent 终端输出…"))
                                .font(.system(size: N4TokensGen.textSm, design: .monospaced))
                                .foregroundStyle(n4.stageMuted)
                                .padding(.vertical, N4TokensGen.spaceS1)
                        } else {
                            Text(renderedOutput)
                                .font(.system(size: N4TokensGen.textSm, design: .monospaced))
                                .foregroundStyle(n4.stageText)
                                .lineSpacing(3)
                                .textSelection(.enabled)
                                .fixedSize(horizontal: true, vertical: true)
                        }
                        Color.clear
                            .frame(height: 1)
                            .id("n4-agent-pty-bottom")
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, N4TokensGen.spaceS3)
                    .padding(.vertical, N4TokensGen.spaceS3)
                }
                .scrollDismissesKeyboard(.interactively)
                .simultaneousGesture(
                    DragGesture(minimumDistance: 8).onChanged { val in
                        if val.translation.height > 12 {
                            autoFollowBottom = false
                        }
                    }
                )
                .background(
                    GeometryReader { geo in
                        Color.clear
                            .onAppear { applyCanvasSize(geo.size) }
                            .onChange(of: geo.size) { newSize in
                                applyCanvasSize(newSize)
                            }
                    }
                )
                .onChange(of: scrollToken) { _ in
                    guard autoFollowBottom else { return }
                    proxy.scrollTo("n4-agent-pty-bottom", anchor: .bottom)
                }

                if !autoFollowBottom && !renderedOutput.isEmpty {
                    N4TerminalJumpToBottomButton {
                        autoFollowBottom = true
                        withAnimation(.easeOut(duration: 0.18)) {
                            proxy.scrollTo("n4-agent-pty-bottom", anchor: .bottom)
                        }
                    }
                }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(n4.stageBg)
    }

    private var softKeyStrip: some View {
        N4TerminalSoftKeyStrip(
            ctrlLatched: $ctrlLatched,
            inputDisabled: inputDisabled,
            onSendSequence: { seq in
                autoFollowBottom = true
                agentStore.sendPtyText(seq)
            }
        ) {
            softActionButton(label: L10n.t("粘贴"), disabled: inputDisabled) {
                if let clip = UIPasteboard.general.string, !clip.isEmpty {
                    autoFollowBottom = true
                    ctrlLatched = false
                    agentStore.sendPtyText(TerminalInputHelper.formatPasteInput(clip))
                }
            }
            softActionButton(label: L10n.t("清空"), disabled: false) {
                autoFollowBottom = true
                agentStore.clearPty()
            }
            softActionButton(label: L10n.t("重启"), disabled: false) {
                autoFollowBottom = true
                ctrlLatched = false
                agentStore.restartPty()
            }
        }
    }

    private func softActionButton(label: String, disabled: Bool, action: @escaping () -> Void) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return Button(action: action) {
            Text(label)
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(n4.stageText)
                .padding(.horizontal, 11)
                .frame(minWidth: 44, minHeight: 36)
                .background(n4.stageRaised, in: shape)
                .overlay(shape.stroke(n4.stageBorder, lineWidth: 1))
        }
        .buttonStyle(.plain)
        .disabled(disabled)
        .opacity(disabled ? 0.45 : 1.0)
    }

    private var commandBar: some View {
        let fieldShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        return HStack(spacing: N4TokensGen.spaceS2) {
            Text(">")
                .font(.system(size: N4TokensGen.textBase, weight: .bold, design: .monospaced))
                .foregroundStyle(n4.stageAccent)

            TextField(ctrlLatched ? L10n.t("Ctrl 已锁，输入单字母发送控制键…") : L10n.t("输入终端内容后回车发送…"), text: $inputText, axis: .vertical)
                .lineLimit(1...5)
                .font(.system(size: N4TokensGen.textBase, design: .monospaced))
                .foregroundStyle(n4.stageText)
                .autocorrectionDisabled(true)
                .textInputAutocapitalization(.never)
                .submitLabel(.send)
                .focused($inputFocused)
                .disabled(inputDisabled)
                .opacity(inputDisabled ? 0.55 : 1.0)
                .onChange(of: inputText) { newValue in
                    guard ctrlLatched, !inputDisabled else { return }
                    if newValue.count == 1, let ctrlBytes = TerminalInputHelper.encodeCtrlText(newValue) {
                        ctrlLatched = false
                        inputText = ""
                        autoFollowBottom = true
                        agentStore.sendPtyBytes(ctrlBytes)
                    }
                }
                .onSubmit {
                    submitLine()
                }
                .padding(.horizontal, N4TokensGen.spaceS3)
                .frame(minHeight: 44)
                .background(n4.stageBg, in: fieldShape)
                .overlay(fieldShape.stroke(inputFocused ? n4.stageAccent : n4.stageBorder, lineWidth: 1))

            Button {
                submitLine()
            } label: {
                Text(L10n.t("发送"))
                    .font(.system(size: N4TokensGen.textSm, weight: .bold))
                    .foregroundStyle(n4.stageAccentText)
                    .padding(.horizontal, N4TokensGen.spaceS4)
                    .frame(minHeight: 44)
                    .background(n4.stageAccent, in: fieldShape)
            }
            .buttonStyle(.plain)
            .disabled(inputDisabled)
            .opacity(inputDisabled ? 0.45 : 1.0)
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, N4TokensGen.spaceS2)
        .background(n4.stageSurface)
        .overlay(alignment: .top) {
            Rectangle().fill(n4.stageBorder).frame(height: 1)
        }
    }

    private func actionChip(icon: String, label: String, tint: Color, action: @escaping () -> Void) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return Button(action: action) {
            HStack(spacing: 4) {
                Image(systemName: icon).font(.system(size: 11, weight: .semibold))
                Text(label).font(.system(size: N4TokensGen.textXs, weight: .semibold))
            }
            .foregroundStyle(tint)
            .padding(.horizontal, 8)
            .frame(minHeight: 30)
            .background(n4.stageRaised, in: shape)
            .overlay(shape.stroke(n4.stageBorder, lineWidth: 1))
        }
        .buttonStyle(.plain)
    }

    private func submitLine() {
        guard !inputDisabled else { return }
        let payload = inputText
        inputText = ""
        autoFollowBottom = true
        if ctrlLatched, let ctrlBytes = TerminalInputHelper.encodeCtrlText(payload) {
            ctrlLatched = false
            agentStore.sendPtyBytes(ctrlBytes)
            return
        }
        ctrlLatched = false
        agentStore.sendPtyText(TerminalInputHelper.formatCommandInput(payload))
    }

    private func copyOutput() {
        let text = renderedOutput
        guard !text.isEmpty else { return }
        UIPasteboard.general.string = text
        copiedFeedback = true
        Task {
            try? await Task.sleep(nanoseconds: 1_500_000_000)
            copiedFeedback = false
        }
    }

    private func applyCanvasSize(_ size: CGSize) {
        guard let grid = TerminalViewportMetrics.measureGrid(
            size: size,
            fontSize: N4TokensGen.textSm,
            lineSpacing: 3,
            horizontalPadding: N4TokensGen.spaceS3 * 2,
            verticalPadding: N4TokensGen.spaceS3 * 2
        ) else { return }
        guard grid.cols != lastMeasuredCols || grid.rows != lastMeasuredRows else { return }
        lastMeasuredCols = grid.cols
        lastMeasuredRows = grid.rows
        agentStore.resizePty(cols: grid.cols, rows: grid.rows)
    }
}
