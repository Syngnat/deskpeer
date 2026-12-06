import DeskPeerCore
import SwiftUI
import UIKit

struct TerminalSessionView: View {
    let engine: WebRTCSessionEngine
    let state: SessionUiState
    @ObservedObject var terminalStore: SessionTerminalStore
    @ObservedObject var telemetry: SessionTelemetryStore
    let onDisconnect: () -> Void

    @Environment(\.deskPeerPalette) private var p
    @State private var commandText: String = ""
    @State private var copiedFeedback: Bool = false
    @State private var autoFollowBottom: Bool = true
    @State private var ctrlLatched: Bool = false
    @State private var showShellPicker: Bool = false
    @State private var lastMeasuredCols: Int = 0
    @State private var lastMeasuredRows: Int = 0
    @FocusState private var inputFocused: Bool

    private var activeShellLabel: String {
        TerminalFramePolicy.displayShellName(
            shells: terminalStore.shells,
            shellId: terminalStore.shellId,
            defaultShell: terminalStore.defaultShell,
            fallbackShell: terminalStore.shell
        )
    }

    private var subtitleText: String {
        let title = terminalStore.title.trimmingCharacters(in: .whitespacesAndNewlines)
        let shell = activeShellLabel.trimmingCharacters(in: .whitespacesAndNewlines)
        if !title.isEmpty && !shell.isEmpty && title != shell {
            return "\(title) · \(shell)"
        }
        if !title.isEmpty { return title }
        if !shell.isEmpty && shell != "Shell" { return shell }
        return terminalStore.ready ? L10n.t("远程命令行已就绪") : L10n.t("正在启动远程终端…")
    }

    private var renderedOutput: String {
        if terminalStore.lines.isEmpty {
            return ""
        }
        return terminalStore.lines.joined(separator: "\n")
    }

    private var scrollToken: String {
        "\(terminalStore.lines.count):\(terminalStore.lines.last ?? "")"
    }

    var body: some View {
        VStack(spacing: 0) {
            headerBar
            statusBanners
            terminalCanvas
            softKeyStrip
            commandBar
        }
        .background(p.stageBlack.ignoresSafeArea())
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
            .environment(\.n4Palette, N4Palette.resolve(dark: true))
            .presentationDetents([.medium, .large])
        }
        .onAppear {
            AppOrientationController.shared.resetToDefault()
        }
    }

    private var headerBar: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 6) {
                Circle()
                    .fill(terminalStore.exited ? p.stageWarning : (terminalStore.ready ? p.stageSuccess : p.stageAccent))
                    .frame(width: 8, height: 8)

                Text(state.targetName)
                    .font(.system(size: 15, weight: .bold))
                    .foregroundStyle(p.stageText)
                    .lineLimit(1)

                badge(text: terminalStore.shellMode ? "SHELL" : "CLI", fg: p.stageAccent, bg: p.stageAccent.opacity(0.18))
                let rtt = telemetry.rttMs.map { " \($0)ms" } ?? ""
                badge(text: "\(telemetry.pathLabel)\(rtt)", fg: p.stageText, bg: p.stageRaised)

                Spacer(minLength: 4)

                headerButton(icon: "power", label: L10n.t("断开"), tint: p.stageDanger, danger: true) {
                    onDisconnect()
                }
            }

            HStack(spacing: 6) {
                if !terminalStore.shells.isEmpty {
                    shellSwitcherButton
                } else {
                    Text(subtitleText)
                        .font(.system(size: 12, design: .monospaced))
                        .foregroundStyle(p.stageMuted)
                        .lineLimit(1)
                }

                Spacer(minLength: 4)

                headerButton(
                    icon: copiedFeedback ? "checkmark" : "doc.on.doc",
                    label: copiedFeedback ? L10n.t("已复制") : L10n.t("复制"),
                    tint: copiedFeedback ? p.stageSuccess : p.stageText
                ) {
                    copyOutput()
                }

                headerButton(icon: "trash", label: L10n.t("清空"), tint: p.stageText) {
                    autoFollowBottom = true
                    engine.clearTerminal()
                }

                if terminalStore.exited {
                    headerButton(icon: "arrow.clockwise", label: L10n.t("重启"), tint: p.stageAccent) {
                        autoFollowBottom = true
                        ctrlLatched = false
                        engine.restartTerminal()
                    }
                }
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 10)
        .background(p.stageSurface)
        .overlay(alignment: .bottom) {
            Rectangle().fill(p.stageBorder).frame(height: 1)
        }
    }

    private var shellSwitcherButton: some View {
        let shape = RoundedRectangle(cornerRadius: 8, style: .continuous)
        return Button {
            showShellPicker = true
        } label: {
            HStack(spacing: 5) {
                Image(systemName: "terminal")
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(p.stageAccent)
                Text(activeShellLabel)
                    .font(.system(size: 12, weight: .semibold, design: .monospaced))
                    .foregroundStyle(p.stageText)
                    .lineLimit(1)
                Image(systemName: "chevron.down")
                    .font(.system(size: 10, weight: .semibold))
                    .foregroundStyle(p.stageMuted)
            }
            .padding(.horizontal, 8)
            .frame(minHeight: 34)
            .background(p.stageRaised, in: shape)
            .overlay(shape.stroke(p.stageBorder, lineWidth: 1))
        }
        .buttonStyle(.plain)
    }

    @ViewBuilder
    private var statusBanners: some View {
        if let err = terminalStore.error, !err.isEmpty {
            let canRestart = !terminalStore.ready || terminalStore.exited
            bannerRow(
                icon: "exclamationmark.triangle.fill",
                text: err,
                fg: p.stageDanger,
                bg: p.stageDangerSoft,
                actionTitle: canRestart ? L10n.t("重试") : nil,
                action: canRestart ? { engine.restartTerminal() } : nil,
                onDismiss: { engine.clearTerminalError() }
            )
        } else if terminalStore.exited {
            let code = terminalStore.exitCode ?? 0
            bannerRow(
                icon: "terminal",
                text: L10n.f("终端进程已退出（退出码 %ld）", code),
                fg: p.stageWarning,
                bg: p.stageWarningSoft,
                actionTitle: L10n.t("重启终端"),
                action: { engine.restartTerminal() },
                onDismiss: nil
            )
        } else if let warning = state.warning, !warning.isEmpty {
            bannerRow(
                icon: "exclamationmark.circle",
                text: warning,
                fg: p.stageWarning,
                bg: p.stageWarningSoft,
                actionTitle: nil,
                action: nil,
                onDismiss: { engine.clearWarning() }
            )
        }
    }

    private var terminalCanvas: some View {
        ScrollViewReader { proxy in
            ZStack(alignment: .bottomTrailing) {
                ScrollView([.vertical, .horizontal], showsIndicators: true) {
                    VStack(alignment: .leading, spacing: 0) {
                        if renderedOutput.isEmpty {
                            Text(terminalStore.ready ? L10n.t("终端已连接，输入命令开始操作。") : L10n.t("正在等待远程主机终端输出…"))
                                .font(.system(size: 13, design: .monospaced))
                                .foregroundStyle(p.stageMuted)
                                .padding(.vertical, 4)
                        } else {
                            Text(renderedOutput)
                                .font(.system(size: 13, design: .monospaced))
                                .foregroundStyle(p.stageText)
                                .lineSpacing(3)
                                .textSelection(.enabled)
                                .fixedSize(horizontal: true, vertical: true)
                        }
                        Color.clear
                            .frame(height: 1)
                            .id("legacy-terminal-bottom")
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 12)
                    .padding(.vertical, 10)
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
                    proxy.scrollTo("legacy-terminal-bottom", anchor: .bottom)
                }

                if !autoFollowBottom && !renderedOutput.isEmpty {
                    Button {
                        autoFollowBottom = true
                        withAnimation(.easeOut(duration: 0.18)) {
                            proxy.scrollTo("legacy-terminal-bottom", anchor: .bottom)
                        }
                    } label: {
                        Image(systemName: "arrow.down")
                            .font(.system(size: 13, weight: .bold))
                            .foregroundStyle(p.stageAccentText)
                            .frame(width: 34, height: 34)
                            .background(p.stageAccent, in: Circle())
                    }
                    .buttonStyle(.plain)
                    .padding(12)
                    .accessibilityLabel(L10n.t("滚动到底部"))
                }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(p.stageBlack)
    }

    private var softKeyStrip: some View {
        let shape = RoundedRectangle(cornerRadius: 8, style: .continuous)
        return ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 6) {
                Button {
                    ctrlLatched.toggle()
                } label: {
                    Text("Ctrl")
                        .font(.system(size: 12, weight: .bold, design: .monospaced))
                        .foregroundStyle(ctrlLatched ? p.stageAccentText : p.stageText)
                        .padding(.horizontal, 11)
                        .frame(minWidth: 42, minHeight: 34)
                        .background(ctrlLatched ? p.stageAccent : p.stageRaised, in: shape)
                        .overlay(shape.stroke(ctrlLatched ? p.stageAccent : p.stageBorder, lineWidth: 1))
                }
                .buttonStyle(.plain)
                .disabled(terminalStore.exited)
                .opacity(terminalStore.exited ? 0.45 : 1.0)

                ForEach(TerminalSoftKeyItem.defaults) { key in
                    Button {
                        ctrlLatched = false
                        autoFollowBottom = true
                        engine.sendTerminalText(key.sequence)
                    } label: {
                        Text(key.label)
                            .font(.system(size: 12, weight: .semibold, design: .monospaced))
                            .foregroundStyle(key.isDanger ? p.stageDanger : p.stageText)
                            .padding(.horizontal, 11)
                            .frame(minWidth: 42, minHeight: 34)
                            .background(p.stageRaised, in: shape)
                            .overlay(shape.stroke(key.isDanger ? p.stageDanger.opacity(0.45) : p.stageBorder, lineWidth: 1))
                    }
                    .buttonStyle(.plain)
                    .disabled(terminalStore.exited)
                    .opacity(terminalStore.exited ? 0.45 : 1.0)
                }

                Button {
                    if let clip = UIPasteboard.general.string, !clip.isEmpty {
                        ctrlLatched = false
                        autoFollowBottom = true
                        engine.sendTerminalText(clip)
                    }
                } label: {
                    Text(L10n.t("粘贴"))
                        .font(.system(size: 12, weight: .semibold))
                        .foregroundStyle(p.stageText)
                        .padding(.horizontal, 11)
                        .frame(minWidth: 42, minHeight: 34)
                        .background(p.stageRaised, in: shape)
                        .overlay(shape.stroke(p.stageBorder, lineWidth: 1))
                }
                .buttonStyle(.plain)
                .disabled(terminalStore.exited)
                .opacity(terminalStore.exited ? 0.45 : 1.0)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 7)
        }
        .background(p.stageSurface)
        .overlay(alignment: .top) {
            Rectangle().fill(p.stageBorder).frame(height: 1)
        }
    }

    private var commandBar: some View {
        HStack(spacing: 8) {
            Text("$")
                .font(.system(size: 14, weight: .bold, design: .monospaced))
                .foregroundStyle(p.stageAccent)

            TextField(ctrlLatched ? L10n.t("Ctrl 已锁，输入单字母发送控制键…") : L10n.t("输入命令后回车发送…"), text: $commandText)
                .font(.system(size: 14, design: .monospaced))
                .foregroundStyle(p.stageText)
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
                .padding(.horizontal, 10)
                .frame(minHeight: 40)
                .background(p.stageBlack, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                .overlay(
                    RoundedRectangle(cornerRadius: 10, style: .continuous)
                        .stroke(inputFocused ? p.stageAccent : p.stageBorder, lineWidth: 1)
                )

            Button {
                submitCommand()
            } label: {
                Text(L10n.t("发送"))
                    .font(.system(size: 13, weight: .bold))
                    .foregroundStyle(p.stageAccentText)
                    .padding(.horizontal, 14)
                    .frame(minHeight: 40)
                    .background(p.stageAccent, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
            }
            .buttonStyle(.plain)
            .disabled(terminalStore.exited)
            .opacity(terminalStore.exited ? 0.45 : 1.0)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
        .background(p.stageSurface)
        .overlay(alignment: .top) {
            Rectangle().fill(p.stageBorder).frame(height: 1)
        }
    }

    private func badge(text: String, fg: Color, bg: Color) -> some View {
        Text(text)
            .font(.system(size: 12, weight: .semibold, design: .monospaced))
            .foregroundStyle(fg)
            .padding(.horizontal, 7)
            .padding(.vertical, 2)
            .background(bg, in: Capsule())
    }

    private func headerButton(
        icon: String,
        label: String,
        tint: Color,
        danger: Bool = false,
        action: @escaping () -> Void
    ) -> some View {
        Button(action: action) {
            HStack(spacing: 4) {
                Image(systemName: icon)
                    .font(.system(size: 12, weight: .semibold))
                Text(label)
                    .font(.system(size: 12, weight: .semibold))
            }
            .foregroundStyle(tint)
            .padding(.horizontal, 8)
            .frame(minHeight: 34)
            .background(
                danger ? p.stageDanger.opacity(0.18) : p.stageRaised,
                in: RoundedRectangle(cornerRadius: 8, style: .continuous)
            )
            .overlay(
                RoundedRectangle(cornerRadius: 8, style: .continuous)
                    .stroke(danger ? p.stageDanger.opacity(0.4) : p.stageBorder, lineWidth: 1)
            )
        }
        .buttonStyle(.plain)
    }

    private func bannerRow(
        icon: String,
        text: String,
        fg: Color,
        bg: Color,
        actionTitle: String?,
        action: (() -> Void)?,
        onDismiss: (() -> Void)? = nil
    ) -> some View {
        HStack(spacing: 8) {
            Image(systemName: icon)
                .font(.system(size: 13, weight: .semibold))
                .foregroundStyle(fg)
            Text(text)
                .font(.system(size: 12, weight: .medium))
                .foregroundStyle(p.stageText)
                .lineLimit(2)
            Spacer(minLength: 4)
            if let actionTitle, let action {
                Button(action: action) {
                    Text(actionTitle)
                        .font(.system(size: 12, weight: .bold))
                        .foregroundStyle(fg)
                        .padding(.horizontal, 10)
                        .padding(.vertical, 5)
                        .background(p.stageRaised, in: Capsule())
                }
                .buttonStyle(.plain)
            }
            if let onDismiss {
                Button(action: onDismiss) {
                    Image(systemName: "xmark")
                        .font(.system(size: 11, weight: .bold))
                        .foregroundStyle(p.stageMuted)
                        .frame(width: 28, height: 28)
                }
                .buttonStyle(.plain)
                .accessibilityLabel(L10n.t("关闭"))
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
        .background(bg)
        .overlay(alignment: .bottom) {
            Rectangle().fill(p.stageBorder).frame(height: 1)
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
            fontSize: 13,
            lineSpacing: 3,
            horizontalPadding: 24,
            verticalPadding: 20
        ) else { return }
        guard grid.cols != lastMeasuredCols || grid.rows != lastMeasuredRows else { return }
        lastMeasuredCols = grid.cols
        lastMeasuredRows = grid.rows
        engine.resizeTerminal(cols: grid.cols, rows: grid.rows)
    }
}
