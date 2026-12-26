import DeskPeerCore
import SwiftUI

struct N4AgentManualRootSection: View {
    @Environment(\.n4Palette) private var n4
    @ObservedObject var agentStore: SessionAgentStore

    @State private var manualPath: String = ""
    @State private var submittedPath: String? = nil
    @FocusState private var pathFocused: Bool

    private var st: AgentSessionState { agentStore.state }

    private var trimmedPath: String {
        manualPath.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    private var isSubmittingThisPath: Bool {
        guard let adding = st.addingRootPath, let submitted = submittedPath else { return false }
        return AgentPathHelper.pathsEqual(adding, submitted)
    }

    var body: some View {
        if st.canManageRoots {
            VStack(alignment: .leading, spacing: N4TokensGen.spaceS2) {
                DeskPeerSectionLabel(text: L10n.t("打开远端目录路径"))
                DeskPeerFieldChrome(label: L10n.t("输入远端目录绝对路径"), focused: pathFocused) {
                    TextField(L10n.t("例如 /Users/name/repo 或 C:\\work\\repo"), text: $manualPath)
                        .font(.system(size: N4TokensGen.textSm, design: .monospaced))
                        .autocorrectionDisabled(true)
                        .textInputAutocapitalization(.never)
                        .submitLabel(.done)
                        .focused($pathFocused)
                        .onSubmit {
                            submitManualRoot()
                        }
                }
                HStack(spacing: N4TokensGen.spaceS2) {
                    Text(L10n.t("直接切换至远端主机上的指定目录，无需在电脑端预先配置白名单。"))
                        .font(.system(size: N4TokensGen.textXs))
                        .foregroundStyle(n4.textMuted)
                        .lineLimit(2)
                    Spacer(minLength: 4)
                    Button {
                        submitManualRoot()
                    } label: {
                        if isSubmittingThisPath {
                            ProgressView()
                                .controlSize(.small)
                                .tint(n4.textOnPrimary)
                                .padding(.horizontal, 12)
                                .frame(minHeight: 34)
                        } else {
                            Text(L10n.t("打开目录"))
                                .font(.system(size: N4TokensGen.textXs, weight: .bold))
                                .foregroundStyle(n4.textOnPrimary)
                                .lineLimit(1)
                                .fixedSize()
                                .padding(.horizontal, 12)
                                .frame(minHeight: 34)
                        }
                    }
                    .background(n4.primaryStart, in: Capsule())
                    .buttonStyle(.plain)
                    .disabled(trimmedPath.isEmpty || st.addingRootPath != nil)
                    .opacity((trimmedPath.isEmpty || st.addingRootPath != nil) ? 0.45 : 1.0)
                }
            }
            .onChange(of: st.addingRootPath) { newVal in
                if newVal == nil, submittedPath != nil, st.errorBanner == nil {
                    manualPath = ""
                    submittedPath = nil
                } else if newVal == nil {
                    submittedPath = nil
                }
            }
        }
    }

    private func submitManualRoot() {
        let path = trimmedPath
        guard !path.isEmpty, st.addingRootPath == nil else { return }
        pathFocused = false
        submittedPath = path
        agentStore.addRoot(path)
    }
}
