import DeskPeerCore
import SwiftUI
import UIKit

struct N4TerminalSessionView: View {
    let engine: WebRTCSessionEngine
    @ObservedObject var chromeStore: SessionChromeStore
    @ObservedObject var terminalStore: SessionTerminalStore
    @ObservedObject var telemetry: SessionTelemetryStore
    let onRetryWithTurn: () -> Void
    let onDisconnect: () -> Void

    @Environment(\.n4Palette) private var n4
    @Environment(\.scenePhase) private var scenePhase
    @State private var commandText: String = ""
    @State private var copiedFeedback: Bool = false
    @State private var autoFollowBottom: Bool = true
    @State private var ctrlLatched: Bool = false
    @State private var showShellPicker: Bool = false
    @State private var lastMeasuredCols: Int = 0
    @State private var lastMeasuredRows: Int = 0
    @FocusState private var inputFocused: Bool

    private var chrome: SessionChromeSnapshot {
        chromeStore.chrome ?? SessionChromeSnapshot(from: engine.state)
    }

    private var activeShellLabel: String {
        TerminalFramePolicy.displayShellName(
            shells: terminalStore.shells,
            shellId: terminalStore.shellId,
            defaultShell: terminalStore.defaultShell,
            fallbackShell: terminalStore.shell
        )
    }

    private var subtitleText: String {
        let t = terminalStore.title.trimmingCharacters(in: .whitespacesAndNewlines)
        let s = activeShellLabel.trimmingCharacters(in: .whitespacesAndNewlines)
        if !t.isEmpty && !s.isEmpty && t != s { return "\(t) · \(s)" }
        if !t.isEmpty { return t }
        if !s.isEmpty && s != "Shell" { return s }
        return terminalStore.ready ? L10n.t("远程命令行已就绪") : L10n.t("正在启动远程终端…")
    }

    private var renderedOutput: String { terminalStore.lines.joined(separator: "\n") }
    private var scrollToken: String { "\(terminalStore.lines.count):\(terminalStore.lines.last ?? "")" }

    var body: some View {
        let snapshot = chrome
        ZStack {
            n4.stageBg.ignoresSafeArea()
            if snapshot.phase == .connected {
                VStack(spacing: 0) {
                    headerBar(targetName: snapshot.targetName)
                    statusBanner(warning: snapshot.warning)
                    terminalCanvas
                    softKeyStrip
                    commandBar
                }
            } else {
                N4SessionLifecycleOverlay(
                    chrome: snapshot,
                    onRetryWithTurn: onRetryWithTurn,
                    onExit: onDisconnect
                )
            }
        }
        .preferredColorScheme(.dark)
        .sheet(isPresented: $showShellPicker) {
            N4TerminalShellPickerSheet(
                terminalStore: terminalStore,
                onSelectShell: { shellId in
                    autoFollowBottom = true
                    ctrlLatched = false
                    engine.switchTerminalShell(shellId: shellId)
                },
                onSetDefaultShell: { shellId in
                    engine.setDefaultTerminalShell(shellId: shellId)
                }
            )
            .presentationDetents([.medium, .large])
        }
        .onAppear {
            AppOrientationController.shared.resetToDefault()
        }
        .onDisappear {
            AppOrientationController.shared.resetToDefault()
        }
        .onChange(of: scenePhase) { newPhase in
            engine.setBackgrounded(newPhase != .active)
        }
    }

    private func headerBar(targetName: String) -> some View {
        VStack(alignment: .leading, spacing: N4TokensGen.spaceS2) {
            HStack(spacing: 6) {
                Circle()
                    .fill(terminalStore.exited ? n4.stageWarning : (terminalStore.ready ? n4.stageAccent : n4.stageMuted))
                    .frame(width: 8, height: 8)

                Text(targetName)
                    .font(.system(size: N4TokensGen.textBase, weight: .bold))
                    .foregroundStyle(n4.stageText)
                    .lineLimit(1)

                N4TerminalPillBadge(text: terminalStore.shellMode ? "SHELL" : "CLI", fg: n4.stageAccent, bg: n4.stageAccent.opacity(0.16))
                let rtt = telemetry.rttMs.map { " \($0)ms" } ?? ""
                N4TerminalPillBadge(text: "\(telemetry.pathLabel)\(rtt)", fg: n4.stageText, bg: n4.stageRaised)

                Spacer(minLength: 4)

                N4TerminalHeaderAction(icon: "power", label: L10n.t("断开"), tint: n4.stageDanger, danger: true) {
                    onDisconnect()
                }
            }

            HStack(spacing: 6) {
                if !terminalStore.shells.isEmpty {
                    shellSwitcherButton
                } else {
                    Text(subtitleText)
                        .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                        .foregroundStyle(n4.stageMuted)
                        .lineLimit(1)
                }

                Spacer(minLength: 4)

                N4TerminalHeaderAction(icon: copiedFeedback ? "checkmark" : "doc.on.doc", label: copiedFeedback ? L10n.t("已复制") : L10n.t("复制"), tint: copiedFeedback ? n4.stageAccent : n4.stageText) { copyOutput() }
                N4TerminalHeaderAction(icon: "trash", label: L10n.t("清空"), tint: n4.stageText) {
                    autoFollowBottom = true
                    engine.clearTerminal()
                }
                if terminalStore.exited {
                    N4TerminalHeaderAction(icon: "arrow.clockwise", label: L10n.t("重启"), tint: n4.stageAccent) {
                        autoFollowBottom = true
                        ctrlLatched = false
                        engine.restartTerminal()
                    }
                }
            }
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, N4TokensGen.spaceS2)
        .background(n4.stageSurface)
        .overlay(alignment: .bottom) {
            Rectangle().fill(n4.stageBorder).frame(height: 1)
        }
    }

    private var shellSwitcherButton: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return Button {
            showShellPicker = true
        } label: {
            HStack(spacing: 5) {
                Image(systemName: "terminal")
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(n4.stageAccent)
                Text(activeShellLabel)
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold, design: .monospaced))
                    .foregroundStyle(n4.stageText)
                    .lineLimit(1)
                Image(systemName: "chevron.down")
                    .font(.system(size: 10, weight: .semibold))
                    .foregroundStyle(n4.stageMuted)
            }
            .padding(.horizontal, N4TokensGen.spaceS2)
            .frame(minHeight: 34)
            .background(n4.stageRaised, in: shape)
            .overlay(shape.stroke(n4.stageBorder, lineWidth: 1))
        }
        .buttonStyle(.plain)
    }

    @ViewBuilder
    private func statusBanner(warning: String?) -> some View {
        if let err = terminalStore.error, !err.isEmpty {
            let canRestart = !terminalStore.ready || terminalStore.exited
            N4TerminalBannerBar(
                icon: "exclamationmark.triangle.fill",
                text: err,
                tint: n4.stageDanger,
                actionTitle: canRestart ? L10n.t("重试") : nil,
                action: canRestart ? { engine.restartTerminal() } : nil,
                onDismiss: { engine.clearTerminalError() }
            )
        } else if terminalStore.exited {
            N4TerminalBannerBar(icon: "terminal", text: L10n.f("终端进程已退出（退出码 %ld）", terminalStore.exitCode ?? 0), tint: n4.stageWarning, actionTitle: L10n.t("重启终端"), action: { engine.restartTerminal() })
        } else if let warning, !warning.isEmpty {
            N4TerminalBannerBar(icon: "exclamationmark.circle", text: warning, tint: n4.stageWarning, onDismiss: { engine.clearWarning() })
        }
    }

    private var terminalCanvas: some View {
        ScrollViewReader { proxy in
            ZStack(alignment: .bottomTrailing) {
                ScrollView([.vertical, .horizontal], showsIndicators: true) {
                    VStack(alignment: .leading, spacing: 0) {
                        if renderedOutput.isEmpty {
                            Text(terminalStore.ready ? L10n.t("终端已连接，输入命令开始操作。") : L10n.t("正在等待远程主机终端输出…"))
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
                            .id("n4-terminal-bottom")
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
                    proxy.scrollTo("n4-terminal-bottom", anchor: .bottom)
                }

                if !autoFollowBottom && !renderedOutput.isEmpty {
                    N4TerminalJumpToBottomButton {
                        autoFollowBottom = true
                        withAnimation(.easeOut(duration: 0.18)) {
                            proxy.scrollTo("n4-terminal-bottom", anchor: .bottom)
                        }
                    }
                }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(n4.stageBg)
    }

    private var softKeyStrip: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return N4TerminalSoftKeyStrip(
            ctrlLatched: $ctrlLatched,
            inputDisabled: terminalStore.exited,
            onSendSequence: { seq in
                autoFollowBottom = true
                engine.sendTerminalText(seq)
            }
        ) {
            Button {
                if let clip = UIPasteboard.general.string, !clip.isEmpty {
                    autoFollowBottom = true
                    ctrlLatched = false
                    engine.sendTerminalText(clip)
                }
            } label: {
                Text(L10n.t("粘贴"))
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    .foregroundStyle(n4.stageText)
                    .padding(.horizontal, 11)
                    .frame(minWidth: 44, minHeight: 36)
                    .background(n4.stageRaised, in: shape)
                    .overlay(shape.stroke(n4.stageBorder, lineWidth: 1))
            }
            .buttonStyle(.plain)
            .disabled(terminalStore.exited)
            .opacity(terminalStore.exited ? 0.45 : 1.0)
        }
    }

    private var commandBar: some View {
        let fieldShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        return HStack(spacing: N4TokensGen.spaceS2) {
            Text("$")
                .font(.system(size: N4TokensGen.textBase, weight: .bold, design: .monospaced))
                .foregroundStyle(n4.stageAccent)

            TextField(ctrlLatched ? L10n.t("Ctrl 已锁，输入单字母发送控制键…") : L10n.t("输入命令后回车发送…"), text: $commandText)
                .font(.system(size: N4TokensGen.textBase, design: .monospaced))
                .foregroundStyle(n4.stageText)
                .autocorrectionDisabled(true)
                .textInputAutocapitalization(.never)
                .submitLabel(.send)
                .focused($inputFocused)
                .disabled(terminalStore.exited)
                .onChange(of: commandText) { newValue in
                    guard ctrlLatched, !terminalStore.exited else { return }
                    if newValue.count == 1, let ctrlBytes = TerminalInputHelper.encodeCtrlText(newValue) {
                        ctrlLatched = false
                        commandText = ""
                        autoFollowBottom = true
                        engine.sendTerminalData(ctrlBytes)
                    }
                }
                .onSubmit {
                    submitCommand()
                }
                .padding(.horizontal, N4TokensGen.spaceS3)
                .frame(minHeight: 44)
                .background(n4.stageBg, in: fieldShape)
                .overlay(fieldShape.stroke(inputFocused ? n4.stageAccent : n4.stageBorder, lineWidth: 1))

            Button {
                submitCommand()
            } label: {
                Text(L10n.t("发送"))
                    .font(.system(size: N4TokensGen.textSm, weight: .bold))
                    .foregroundStyle(n4.stageAccentText)
                    .padding(.horizontal, N4TokensGen.spaceS4)
                    .frame(minHeight: 44)
                    .background(n4.stageAccent, in: fieldShape)
            }
            .buttonStyle(.plain)
            .disabled(terminalStore.exited)
            .opacity(terminalStore.exited ? 0.45 : 1.0)
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, N4TokensGen.spaceS2)
        .background(n4.stageSurface)
        .overlay(alignment: .top) {
            Rectangle().fill(n4.stageBorder).frame(height: 1)
        }
    }

    private func submitCommand() {
        guard !terminalStore.exited else { return }
        let payload = commandText
        commandText = ""
        autoFollowBottom = true
        if ctrlLatched, let ctrlBytes = TerminalInputHelper.encodeCtrlText(payload) {
            ctrlLatched = false
            engine.sendTerminalData(ctrlBytes)
            return
        }
        ctrlLatched = false
        engine.sendTerminalText(payload + "\r")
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
        engine.resizeTerminal(cols: grid.cols, rows: grid.rows)
    }
}
