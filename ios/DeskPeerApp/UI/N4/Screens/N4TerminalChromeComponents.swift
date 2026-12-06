import DeskPeerCore
import SwiftUI
import UIKit

enum TerminalViewportMetrics {
    static func measureGrid(
        size: CGSize,
        fontSize: CGFloat,
        lineSpacing: CGFloat,
        horizontalPadding: CGFloat,
        verticalPadding: CGFloat
    ) -> (cols: Int, rows: Int)? {
        guard size.width > 80, size.height > 80 else { return nil }
        let font = UIFont.monospacedSystemFont(ofSize: fontSize, weight: .regular)
        let charWidth = max(6.0, ("W" as NSString).size(withAttributes: [.font: font]).width)
        let rowHeight = max(12.0, ceil(font.lineHeight) + lineSpacing)
        let availW = max(0, size.width - horizontalPadding)
        let availH = max(0, size.height - verticalPadding)
        let cols = max(TerminalPolicy.minCols, min(TerminalPolicy.maxCols, Int(floor(availW / charWidth))))
        let rows = max(TerminalPolicy.minRows, min(TerminalPolicy.maxRows, Int(floor(availH / rowHeight))))
        return (cols, rows)
    }
}

struct TerminalSoftKeyItem: Identifiable {
    let id: String
    let label: String
    let sequence: String
    let isDanger: Bool

    static let defaults: [TerminalSoftKeyItem] = [
        TerminalSoftKeyItem(id: "esc", label: "Esc", sequence: "\u{1B}", isDanger: false),
        TerminalSoftKeyItem(id: "tab", label: "Tab", sequence: "\t", isDanger: false),
        TerminalSoftKeyItem(id: "shift-tab", label: "Shift+Tab", sequence: "\u{1B}[Z", isDanger: false),
        TerminalSoftKeyItem(id: "backspace", label: "⌫", sequence: "\u{7F}", isDanger: false),
        TerminalSoftKeyItem(id: "ctrl-c", label: "Ctrl+C", sequence: "\u{03}", isDanger: true),
        TerminalSoftKeyItem(id: "ctrl-d", label: "Ctrl+D", sequence: "\u{04}", isDanger: false),
        TerminalSoftKeyItem(id: "up", label: "↑", sequence: "\u{1B}[A", isDanger: false),
        TerminalSoftKeyItem(id: "down", label: "↓", sequence: "\u{1B}[B", isDanger: false),
        TerminalSoftKeyItem(id: "left", label: "←", sequence: "\u{1B}[D", isDanger: false),
        TerminalSoftKeyItem(id: "right", label: "→", sequence: "\u{1B}[C", isDanger: false),
    ]
}

struct N4TerminalSoftKeyStrip<ExtraButtons: View>: View {
    @Environment(\.n4Palette) private var n4
    @Binding var ctrlLatched: Bool
    let inputDisabled: Bool
    let onSendSequence: (String) -> Void
    @ViewBuilder let extraButtons: () -> ExtraButtons

    init(
        ctrlLatched: Binding<Bool>,
        inputDisabled: Bool,
        onSendSequence: @escaping (String) -> Void,
        @ViewBuilder extraButtons: @escaping () -> ExtraButtons = { EmptyView() }
    ) {
        self._ctrlLatched = ctrlLatched
        self.inputDisabled = inputDisabled
        self.onSendSequence = onSendSequence
        self.extraButtons = extraButtons
    }

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 6) {
                Button {
                    ctrlLatched.toggle()
                } label: {
                    Text("Ctrl")
                        .font(.system(size: N4TokensGen.textXs, weight: .bold, design: .monospaced))
                        .foregroundStyle(ctrlLatched ? n4.stageAccentText : n4.stageText)
                        .padding(.horizontal, 11)
                        .frame(minWidth: 44, minHeight: 36)
                        .background(ctrlLatched ? n4.stageAccent : n4.stageRaised, in: shape)
                        .overlay(shape.stroke(ctrlLatched ? n4.stageAccent : n4.stageBorder, lineWidth: 1))
                }
                .buttonStyle(.plain)
                .disabled(inputDisabled)
                .opacity(inputDisabled ? 0.45 : 1.0)
                .accessibilityAddTraits(ctrlLatched ? .isSelected : [])

                ForEach(TerminalSoftKeyItem.defaults) { key in
                    Button {
                        ctrlLatched = false
                        onSendSequence(key.sequence)
                    } label: {
                        Text(key.label)
                            .font(.system(size: N4TokensGen.textXs, weight: .semibold, design: .monospaced))
                            .foregroundStyle(key.isDanger ? n4.stageDanger : n4.stageText)
                            .padding(.horizontal, 11)
                            .frame(minWidth: 44, minHeight: 36)
                            .background(n4.stageRaised, in: shape)
                            .overlay(shape.stroke(key.isDanger ? n4.stageDanger.opacity(0.45) : n4.stageBorder, lineWidth: 1))
                    }
                    .buttonStyle(.plain)
                    .disabled(inputDisabled)
                    .opacity(inputDisabled ? 0.45 : 1.0)
                }

                extraButtons()
            }
            .padding(.horizontal, N4TokensGen.spaceS3)
            .padding(.vertical, N4TokensGen.spaceS2)
        }
        .background(n4.stageSurface)
        .overlay(alignment: .top) {
            Rectangle().fill(n4.stageBorder).frame(height: 1)
        }
    }
}

struct N4TerminalJumpToBottomButton: View {
    @Environment(\.n4Palette) private var n4
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: "arrow.down")
                .font(.system(size: 13, weight: .bold))
                .foregroundStyle(n4.stageAccentText)
                .frame(width: 34, height: 34)
                .background(n4.stageAccent, in: Circle())
        }
        .buttonStyle(.plain)
        .padding(N4TokensGen.spaceS3)
        .accessibilityLabel(L10n.t("滚动到底部"))
    }
}

struct N4TerminalPillBadge: View {
    let text: String
    let fg: Color
    let bg: Color

    var body: some View {
        Text(text)
            .font(.system(size: N4TokensGen.textXs, weight: .semibold, design: .monospaced))
            .foregroundStyle(fg)
            .padding(.horizontal, 7)
            .padding(.vertical, 2)
            .background(bg, in: Capsule())
    }
}

struct N4TerminalHeaderAction: View {
    @Environment(\.n4Palette) private var n4
    let icon: String
    let label: String
    let tint: Color
    var danger: Bool = false
    let action: () -> Void

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        Button(action: action) {
            HStack(spacing: 4) {
                Image(systemName: icon).font(.system(size: 12, weight: .semibold))
                Text(label).font(.system(size: N4TokensGen.textXs, weight: .semibold))
            }
            .foregroundStyle(tint)
            .padding(.horizontal, N4TokensGen.spaceS2)
            .frame(minHeight: 36)
            .background(danger ? n4.stageDanger.opacity(0.18) : n4.stageRaised, in: shape)
            .overlay(shape.stroke(danger ? n4.stageDanger.opacity(0.4) : n4.stageBorder, lineWidth: 1))
        }
        .buttonStyle(.plain)
    }
}

struct N4TerminalBannerBar: View {
    @Environment(\.n4Palette) private var n4
    let icon: String
    let text: String
    let tint: Color
    var actionTitle: String? = nil
    var action: (() -> Void)? = nil
    var onDismiss: (() -> Void)? = nil

    var body: some View {
        HStack(spacing: N4TokensGen.spaceS2) {
            Image(systemName: icon)
                .font(.system(size: 13, weight: .semibold))
                .foregroundStyle(tint)
            Text(text)
                .font(.system(size: N4TokensGen.textXs, weight: .medium))
                .foregroundStyle(n4.stageText)
                .lineLimit(2)
            Spacer(minLength: 4)
            if let actionTitle, let action {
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
            if let onDismiss {
                Button(action: onDismiss) {
                    Image(systemName: "xmark")
                        .font(.system(size: 11, weight: .bold))
                        .foregroundStyle(n4.stageMuted)
                        .frame(width: 28, height: 28)
                }
                .buttonStyle(.plain)
                .accessibilityLabel(L10n.t("关闭"))
            }
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, N4TokensGen.spaceS2)
        .background(n4.stageRaised)
        .overlay(alignment: .bottom) {
            Rectangle().fill(n4.stageBorder).frame(height: 1)
        }
    }
}
