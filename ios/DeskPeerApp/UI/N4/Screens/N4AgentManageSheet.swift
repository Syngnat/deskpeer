import DeskPeerCore
import SwiftUI

struct N4AgentManageSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.n4Palette) private var n4
    @ObservedObject var agentStore: SessionAgentStore

    @State private var showAddForm = false
    @State private var draftName = ""
    @State private var draftBinary = ""
    @State private var draftArgs = ""
    @State private var draftMode = "acp"

    private var st: AgentSessionState { agentStore.state }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: N4TokensGen.spaceS3) {
                    statusBanners
                    guestToggleRow
                    agentListSection
                    customAgentSection
                }
                .padding(N4TokensGen.spaceS4)
            }
            .background(n4.canvasBg.ignoresSafeArea())
            .navigationTitle(L10n.t("管理远端主机 AI Agent"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button {
                        agentStore.manageRedetect()
                    } label: {
                        Text(L10n.t("重新检测"))
                            .foregroundStyle(n4.focusRing)
                    }
                    .disabled(st.manageBusy)
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(L10n.t("关闭")) { dismiss() }
                        .foregroundStyle(n4.textPrimary)
                }
            }
        }
        .preferredColorScheme(n4.dark ? .dark : .light)
    }

    @ViewBuilder
    private var statusBanners: some View {
        if let err = st.manageError, !err.isEmpty {
            Text(err)
                .font(.system(size: N4TokensGen.textXs))
                .foregroundStyle(n4.danger)
        }
        if !st.manageStatus.isEmpty {
            Text(st.manageStatus)
                .font(.system(size: N4TokensGen.textXs))
                .foregroundStyle(n4.success)
        }
    }

    private var guestToggleRow: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return Toggle(isOn: Binding(
            get: { st.allowExternalGuest },
            set: { agentStore.manageSetExternalGuest($0) }
        )) {
            Text(L10n.t("允许外部访客使用 AI Agent"))
                .font(.system(size: N4TokensGen.textSm))
                .foregroundStyle(n4.textPrimary)
        }
        .disabled(st.manageBusy)
        .padding(N4TokensGen.spaceS3)
        .background(n4.raisedGradient, in: shape)
        .overlay(shape.strokeBorder(n4.divider, lineWidth: 1))
    }

    private var agentListSection: some View {
        VStack(spacing: 8) {
            ForEach(st.agents, id: \.id) { agent in
                agentRow(agent)
            }
        }
    }

    private func agentRow(_ agent: AgentDescriptor) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return HStack(spacing: 8) {
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text(agent.name.isEmpty ? agent.id : agent.name)
                        .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                        .foregroundStyle(n4.textPrimary)
                        .lineLimit(1)
                    if agent.available {
                        Text(agent.version.isEmpty ? L10n.t("可用") : agent.version)
                            .font(.system(size: 10, weight: .semibold))
                            .foregroundStyle(n4.success)
                            .padding(.horizontal, 6)
                            .padding(.vertical, 2)
                            .background(n4.successSoft, in: Capsule())
                    } else {
                        Text(L10n.t("不可用"))
                            .font(.system(size: 10, weight: .medium))
                            .foregroundStyle(n4.textMuted)
                            .padding(.horizontal, 6)
                            .padding(.vertical, 2)
                            .background(n4.grooveStart, in: Capsule())
                    }
                    if agent.supportsAcp {
                        Text("ACP")
                            .font(.system(size: 10, weight: .semibold))
                            .foregroundStyle(n4.focusRing)
                            .padding(.horizontal, 6)
                            .padding(.vertical, 2)
                            .background(n4.grooveStart, in: Capsule())
                    }
                }
                if !agent.binaryPath.isEmpty {
                    Text(agent.binaryPath)
                        .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                        .foregroundStyle(n4.textMuted)
                        .lineLimit(1)
                        .truncationMode(.middle)
                }
            }
            Spacer(minLength: 4)
            if agent.custom {
                Button(role: .destructive) {
                    agentStore.manageRemoveCustomAgent(agent.id)
                } label: {
                    Image(systemName: "trash")
                        .font(.system(size: 14))
                        .foregroundStyle(n4.danger)
                }
                .buttonStyle(.plain)
                .disabled(st.manageBusy)
                .accessibilityLabel(L10n.t("移除"))
            }
            Toggle("", isOn: Binding(
                get: { !agent.disabled },
                set: { agentStore.manageToggleAgent(agent.id, enabled: $0) }
            ))
            .labelsHidden()
            .disabled(st.manageBusy || (!agent.available && agent.disabled && !agent.custom))
        }
        .padding(N4TokensGen.spaceS3)
        .background(n4.raisedGradient, in: shape)
        .overlay(shape.strokeBorder(n4.divider, lineWidth: 1))
    }

    private var customAgentSection: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return VStack(alignment: .leading, spacing: 8) {
            Button {
                showAddForm.toggle()
            } label: {
                Label(L10n.t("添加自定义 Agent"), systemImage: showAddForm ? "chevron.up" : "plus.circle")
                    .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                    .foregroundStyle(n4.focusRing)
            }
            .buttonStyle(.plain)

            if showAddForm {
                VStack(alignment: .leading, spacing: 8) {
                    TextField(L10n.t("显示名称"), text: $draftName)
                        .textFieldStyle(.roundedBorder)
                    TextField(L10n.t("可执行文件路径"), text: $draftBinary)
                        .textFieldStyle(.roundedBorder)
                        .autocorrectionDisabled()
                        .textInputAutocapitalization(.never)
                    Picker("", selection: $draftMode) {
                        Text("ACP").tag("acp")
                        Text(L10n.t("参数流式")).tag("prompt_flag")
                        Text(L10n.t("仅 PTY")).tag("pty_only")
                    }
                    .pickerStyle(.segmented)
                    TextField(L10n.t("启动参数（可选）"), text: $draftArgs)
                        .textFieldStyle(.roundedBorder)
                        .autocorrectionDisabled()
                        .textInputAutocapitalization(.never)
                    Button {
                        agentStore.manageAddCustomAgent(
                            name: draftName,
                            binaryPath: draftBinary,
                            mode: draftMode,
                            argsRaw: draftArgs
                        )
                        draftName = ""
                        draftBinary = ""
                        draftArgs = ""
                        showAddForm = false
                    } label: {
                        Text(L10n.t("添加 Agent"))
                            .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                            .foregroundStyle(n4.textOnPrimary)
                            .frame(maxWidth: .infinity)
                            .padding(.vertical, 10)
                            .background(n4.primaryStart, in: shape)
                    }
                    .buttonStyle(.plain)
                    .disabled(st.manageBusy || draftName.trimmingCharacters(in: .whitespaces).isEmpty || draftBinary.trimmingCharacters(in: .whitespaces).isEmpty)
                }
                .padding(N4TokensGen.spaceS3)
                .background(n4.raisedGradient, in: shape)
                .overlay(shape.strokeBorder(n4.divider, lineWidth: 1))
            }
        }
    }
}
