import DeskPeerCore
import SwiftUI

enum N4FileManagerPresentation {
    case standalone
    case overlay(onClose: () -> Void)

    var isStandalone: Bool {
        if case .standalone = self { return true }
        return false
    }
}

struct N4FileManagerShareItem: Identifiable {
    let id = UUID()
    let fileURL: URL
}

struct N4FileManagerNamePrompt: Identifiable {
    enum Action {
        case createLocalDir
        case createRemoteDir
        case renameLocal(path: String)
        case renameRemote(path: String)
    }

    let id = UUID()
    let action: Action
    let title: String
    let placeholder: String
    let initialValue: String
}

struct N4FileManagerDeletePrompt: Identifiable {
    let id = UUID()
    let isRemote: Bool
    let paths: [String]
}

enum FileManagerSheet: Identifiable {
    case name(N4FileManagerNamePrompt)
    case share(N4FileManagerShareItem)

    var id: UUID {
        switch self {
        case .name(let prompt): return prompt.id
        case .share(let item): return item.id
        }
    }
}

/// Dedicated top bar for N4 File Manager; leaf-observes SessionTelemetryStore so 1s RTT ticks never rebuild the file tables.
struct N4FileManagerTopBar: View {
    @Environment(\.n4Palette) private var n4
    @ObservedObject var telemetry: SessionTelemetryStore
    let targetName: String
    let presentation: N4FileManagerPresentation
    let onDisconnect: () -> Void

    var body: some View {
        HStack(spacing: N4TokensGen.spaceS2) {
            Circle()
                .fill(n4.stageAccent)
                .frame(width: 8, height: 8)

            Text(targetName.isEmpty ? L10n.t("远端设备") : targetName)
                .font(.system(size: N4TokensGen.textBase, weight: .bold))
                .foregroundStyle(n4.stageText)
                .lineLimit(1)

            pillBadge(text: L10n.t("文件管理"), fg: n4.stageAccent, bg: n4.stageAccent.opacity(0.16))

            let rtt = telemetry.rttMs.map { " \($0)ms" } ?? ""
            pillBadge(text: "\(telemetry.pathLabel)\(rtt)", fg: n4.stageText, bg: n4.stageRaised)

            Spacer(minLength: 4)

            switch presentation {
            case .standalone:
                actionButton(icon: "power", label: L10n.t("断开"), fg: n4.stageDanger, danger: true, action: onDisconnect)
            case .overlay(let onClose):
                actionButton(icon: "xmark", label: L10n.t("返回桌面"), fg: n4.stageText, danger: false, action: onClose)
            }
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, N4TokensGen.spaceS2)
        .background(n4.stageSurface)
        .overlay(alignment: .bottom) {
            Rectangle().fill(n4.stageBorder).frame(height: 1)
        }
    }

    private func pillBadge(text: String, fg: Color, bg: Color) -> some View {
        Text(text)
            .font(.system(size: N4TokensGen.textXs, weight: .semibold, design: .monospaced))
            .foregroundStyle(fg)
            .lineLimit(1)
            .padding(.horizontal, N4TokensGen.spaceS2)
            .padding(.vertical, 4)
            .background(bg, in: Capsule())
    }

    private func actionButton(icon: String, label: String, fg: Color, danger: Bool, action: @escaping () -> Void) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return Button(action: action) {
            HStack(spacing: 4) {
                Image(systemName: icon)
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                Text(label)
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    .lineLimit(1)
            }
            .foregroundStyle(fg)
            .padding(.horizontal, N4TokensGen.spaceS2)
            .frame(minHeight: 34)
            .background(danger ? n4.stageDanger.opacity(0.16) : n4.stageRaised, in: shape)
            .overlay(shape.stroke(danger ? n4.stageDanger.opacity(0.45) : n4.stageBorder, lineWidth: 1))
        }
        .buttonStyle(.plain)
    }
}

struct N4FileManagerNameSheet: View {
    @Environment(\.n4Palette) private var n4
    let prompt: N4FileManagerNamePrompt
    let onCancel: () -> Void
    let onSubmit: (String) -> Void

    @State private var text: String
    @State private var errorText: String?
    @FocusState private var fieldFocused: Bool

    init(
        prompt: N4FileManagerNamePrompt,
        onCancel: @escaping () -> Void,
        onSubmit: @escaping (String) -> Void
    ) {
        self.prompt = prompt
        self.onCancel = onCancel
        self.onSubmit = onSubmit
        self._text = State(initialValue: prompt.initialValue)
    }

    var body: some View {
        let fieldShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        let btnShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        VStack(alignment: .leading, spacing: N4TokensGen.spaceS3) {
            Text(prompt.title)
                .font(.system(size: N4TokensGen.textLg, weight: .bold))
                .foregroundStyle(n4.stageText)

            TextField(prompt.placeholder, text: $text)
                .font(.system(size: N4TokensGen.textBase))
                .foregroundStyle(n4.stageText)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled(true)
                .focused($fieldFocused)
                .submitLabel(.done)
                .onSubmit { submit() }
                .padding(.horizontal, N4TokensGen.spaceS3)
                .frame(minHeight: 44)
                .background(n4.stageBg, in: fieldShape)
                .overlay(
                    fieldShape.stroke(
                        errorText != nil ? n4.stageDanger : (fieldFocused ? n4.stageAccent : n4.stageBorder),
                        lineWidth: fieldFocused ? 2 : 1
                    )
                )

            if let errorText, !errorText.isEmpty {
                Text(errorText)
                    .font(.system(size: N4TokensGen.textXs, weight: .medium))
                    .foregroundStyle(n4.stageDanger)
            }

            HStack(spacing: N4TokensGen.spaceS2) {
                Button(action: onCancel) {
                    Text(L10n.t("取消"))
                        .font(.system(size: N4TokensGen.textBase, weight: .semibold))
                        .foregroundStyle(n4.stageText)
                        .frame(maxWidth: .infinity, minHeight: 44)
                        .background(n4.stageRaised, in: btnShape)
                        .overlay(btnShape.stroke(n4.stageBorder, lineWidth: 1))
                }
                .buttonStyle(.plain)

                Button(action: submit) {
                    Text(L10n.t("确认"))
                        .font(.system(size: N4TokensGen.textBase, weight: .bold))
                        .foregroundStyle(n4.stageAccentText)
                        .frame(maxWidth: .infinity, minHeight: 44)
                        .background(n4.stageAccent, in: btnShape)
                }
                .buttonStyle(.plain)
            }

            Spacer(minLength: 0)
        }
        .padding(N4TokensGen.spaceS5)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .background(n4.stageSurface.ignoresSafeArea())
        .preferredColorScheme(n4.dark ? .dark : .light)
        .onAppear {
            fieldFocused = true
        }
    }

    private func submit() {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard FileTransferSafety.safeName(trimmed) != nil else {
            errorText = FileManagerErrorText.invalidFileName
            return
        }
        errorText = nil
        onSubmit(trimmed)
    }
}

struct N4FileManagerToolLabel: View {
    @Environment(\.n4Palette) private var n4
    let title: String
    let icon: String
    var accent: Bool = false
    var danger: Bool = false
    var disabled: Bool = false

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        let fg: Color = danger ? n4.stageDanger : (accent ? n4.stageAccentText : n4.stageText)
        let bg: Color = danger ? n4.stageDanger.opacity(0.16) : (accent ? n4.stageAccent : n4.stageRaised)
        let border: Color = danger ? n4.stageDanger.opacity(0.45) : (accent ? n4.stageAccent : n4.stageBorder)
        HStack(spacing: 4) {
            Image(systemName: icon)
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
            Text(title)
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .lineLimit(1)
        }
        .foregroundStyle(fg)
        .padding(.horizontal, N4TokensGen.spaceS2)
        .frame(minHeight: 32)
        .background(bg, in: shape)
        .overlay(shape.stroke(border, lineWidth: 1))
        .opacity(disabled ? 0.42 : 1.0)
    }
}

struct N4FileManagerToolButton: View {
    let title: String
    let icon: String
    var accent: Bool = false
    var danger: Bool = false
    var disabled: Bool = false
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            N4FileManagerToolLabel(title: title, icon: icon, accent: accent, danger: danger, disabled: disabled)
        }
        .buttonStyle(.plain)
        .disabled(disabled)
    }
}

struct N4FileManagerEntryRow: View {
    @Environment(\.n4Palette) private var n4
    let side: FilePaneSide
    let entry: FSEntry
    let selected: Bool
    let isLocalRootView: Bool
    let canMutate: Bool
    let showModTime: Bool
    let onToggleSelection: () -> Void
    let onOpenDirectory: () -> Void
    let onRename: () -> Void
    let onDelete: () -> Void
    let onShare: (() -> Void)?

    var body: some View {
        HStack(spacing: N4TokensGen.spaceS2) {
            Button(action: onToggleSelection) {
                Image(systemName: selected ? "checkmark.square.fill" : "square")
                    .font(.system(size: 16))
                    .foregroundStyle(selected ? n4.stageAccent : n4.stageMuted)
                    .frame(width: 24, height: 36)
            }
            .buttonStyle(.plain)

            HStack(spacing: 8) {
                Image(systemName: entry.isDir ? "folder.fill" : "doc.text.fill")
                    .font(.system(size: 15))
                    .foregroundStyle(entry.isDir ? n4.stageWarning : n4.stageMuted)
                Text(entry.name)
                    .font(.system(size: N4TokensGen.textSm, weight: entry.isDir ? .semibold : .regular))
                    .foregroundStyle(n4.stageText)
                    .lineLimit(1)
                    .truncationMode(.middle)
            }
            .frame(maxWidth: .infinity, alignment: .leading)

            Text(FSPathHelper.formatSize(entry.size, isDir: entry.isDir))
                .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                .foregroundStyle(n4.stageMuted)
                .lineLimit(1)
                .frame(width: 68, alignment: .trailing)

            if showModTime {
                Text(FSPathHelper.formatModTime(entry.modTime))
                    .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                    .foregroundStyle(n4.stageMuted)
                    .lineLimit(1)
                    .frame(width: 86, alignment: .trailing)
            }
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, 6)
        .background(selected ? n4.stageAccent.opacity(0.14) : Color.clear)
        .contentShape(Rectangle())
        .onTapGesture {
            if entry.isDir { onOpenDirectory() } else { onToggleSelection() }
        }
        .contextMenu {
            if entry.isDir {
                Button(L10n.t("打开"), action: onOpenDirectory)
            }
            if side == .local && !entry.isDir, let onShare {
                Button(L10n.t("分享"), action: onShare)
            }
            if canMutate && !isLocalRootView {
                Button(L10n.t("重命名"), action: onRename)
                Button(L10n.t("删除"), role: .destructive, action: onDelete)
            }
        }
    }
}
