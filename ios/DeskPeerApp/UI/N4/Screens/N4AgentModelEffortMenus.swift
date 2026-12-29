import DeskPeerCore
import SwiftUI

enum N4AgentModelLabelHelper {
    static func chipLabel(agent: AgentDescriptor?, selectedModel: String) -> String {
        let models = agent?.effectiveModels ?? []
        func lookup(_ id: String) -> String {
            let trimmed = id.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !trimmed.isEmpty else { return "" }
            if let match = models.first(where: { $0.id.caseInsensitiveCompare(trimmed) == .orderedSame }) {
                let lbl = match.label.trimmingCharacters(in: .whitespacesAndNewlines)
                return lbl.isEmpty ? match.id : lbl
            }
            return trimmed
        }
        let chosen = lookup(selectedModel)
        if !chosen.isEmpty { return chosen }
        let def = lookup(agent?.defaultModel ?? "")
        if !def.isEmpty { return def }
        return L10n.t("默认模型")
    }

    static func efforts(for agent: AgentDescriptor?, modelId: String) -> ([String], String) {
        agent?.effectiveEfforts(for: modelId) ?? ([], "")
    }
}

struct N4AgentModelEffortPill: View {
    @Environment(\.n4Palette) private var n4
    let agentState: AgentSessionState
    let disabled: Bool
    let onTap: () -> Void

    var body: some View {
        let agent = agentState.selectedAgent
        let modelLabel = N4AgentModelLabelHelper.chipLabel(agent: agent, selectedModel: agentState.selectedModel)
        let efforts = agentState.effectiveReasoningEfforts
        let activeEffort = agentState.selectedEffort.isEmpty ? agentState.effectiveDefaultEffort : agentState.selectedEffort
        let hasOverride = !agentState.selectedModel.isEmpty || !agentState.selectedEffort.isEmpty
        let combinedLabel = efforts.isEmpty
            ? modelLabel
            : "\(modelLabel) · \(AgentEffortLabel.localized(for: activeEffort))"

        Button(action: onTap) {
            HStack(spacing: 5) {
                Image(systemName: "cpu")
                    .font(.system(size: 11, weight: .semibold))
                Text(combinedLabel)
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    .lineLimit(1)
                    .truncationMode(.tail)
                Image(systemName: "chevron.down")
                    .font(.system(size: 9, weight: .semibold))
                    .foregroundStyle(hasOverride ? n4.stageAccent : n4.stageMuted)
            }
            .foregroundStyle(hasOverride ? n4.stageAccent : n4.stageText)
            .padding(.horizontal, 10)
            .padding(.vertical, 6)
            .background(hasOverride ? n4.stageAccent.opacity(0.16) : n4.stageRaised, in: Capsule())
            .overlay(Capsule().strokeBorder(hasOverride ? n4.stageAccent : n4.stageBorder, lineWidth: 1))
        }
        .buttonStyle(.plain)
        .disabled(disabled)
        .opacity(disabled ? 0.45 : 1)
    }
}

struct N4AgentComposerConfigRow: View {
    let agentState: AgentSessionState
    let modes: [String]
    let selectedMode: String
    let disabled: Bool
    let onOpenModelSheet: () -> Void
    let onSelectMode: (String) -> Void

    var body: some View {
        if agentState.selectedAgent != nil {
            HStack(spacing: 8) {
                N4AgentModelEffortPill(
                    agentState: agentState,
                    disabled: disabled,
                    onTap: onOpenModelSheet
                )
                Spacer(minLength: 0)
                N4AgentModePickerButton(
                    modes: modes,
                    selectedMode: selectedMode,
                    disabled: disabled,
                    onSelectMode: onSelectMode
                )
                .layoutPriority(1)
            }
        }
    }
}

struct N4AgentModelEffortSheet: View {
    @Environment(\.n4Palette) private var n4
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var agentStore: SessionAgentStore
    @State private var query: String = ""
    @State private var expandedModelKey: String = ""

    private var st: AgentSessionState { agentStore.state }

    var body: some View {
        let agent = st.selectedAgent
        let trimmedQuery = query.trimmingCharacters(in: .whitespacesAndNewlines)
        let lowerQuery = trimmedQuery.lowercased()
        let allModels = agent?.effectiveModels ?? []
        let filteredModels = lowerQuery.isEmpty ? allModels : allModels.filter {
            $0.id.lowercased().contains(lowerQuery) ||
                $0.label.lowercased().contains(lowerQuery) ||
                $0.description.lowercased().contains(lowerQuery)
        }

        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: N4TokensGen.spaceS3) {
                    modelSection(
                        agent: agent,
                        trimmedQuery: trimmedQuery,
                        lowerQuery: lowerQuery,
                        filteredModels: filteredModels
                    )
                }
                .padding(N4TokensGen.spaceS4)
            }
            .background(n4.stageBg)
            .navigationTitle(L10n.t("模型与推理强度"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(L10n.t("关闭")) { dismiss() }
                }
            }
            .onAppear {
                expandedModelKey = st.selectedModel.trimmingCharacters(in: .whitespacesAndNewlines)
                if expandedModelKey.isEmpty { expandedModelKey = "__default__" }
            }
        }
        .preferredColorScheme(n4.dark ? .dark : .light)
    }

    private func modelSection(
        agent: AgentDescriptor?,
        trimmedQuery: String,
        lowerQuery: String,
        filteredModels: [AgentModelOption]
    ) -> some View {
        let fieldShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        return VStack(alignment: .leading, spacing: N4TokensGen.spaceS2) {
            Text(L10n.t("模型"))
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(n4.stageMuted)

            HStack(spacing: 8) {
                HStack(spacing: 6) {
                    Image(systemName: "magnifyingglass")
                        .font(.system(size: 13))
                        .foregroundStyle(n4.stageMuted)
                    TextField(L10n.t("搜索模型或输入自定义模型 ID…"), text: $query)
                        .font(.system(size: N4TokensGen.textSm))
                        .foregroundStyle(n4.stageText)
                        .autocorrectionDisabled(true)
                        .textInputAutocapitalization(.never)
                }
                .padding(.horizontal, 10)
                .padding(.vertical, 9)
                .background(n4.stageRaised, in: fieldShape)
                .overlay(fieldShape.strokeBorder(n4.stageBorder, lineWidth: 1))

                if !trimmedQuery.isEmpty {
                    Button {
                        agentStore.selectModel(trimmedQuery)
                        dismiss()
                    } label: {
                        Text(L10n.t("应用"))
                            .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                            .foregroundStyle(n4.stageAccentText)
                            .padding(.horizontal, 12)
                            .padding(.vertical, 9)
                            .background(n4.stageAccent, in: fieldShape)
                    }
                    .buttonStyle(.plain)
                }
            }

            VStack(spacing: 6) {
                if lowerQuery.isEmpty {
                    let (defEfforts, defDefaultEff) = N4AgentModelLabelHelper.efforts(for: agent, modelId: "")
                    let sub = (agent?.defaultModel.isEmpty == false)
                        ? L10n.f("跟随远程默认（%@）", agent!.defaultModel)
                        : L10n.t("跟随远程主机默认配置")
                    expandableModelRow(
                        key: "__default__",
                        title: L10n.t("跟随 Agent 默认"),
                        monoId: "",
                        subtitle: sub,
                        selected: st.selectedModel.isEmpty,
                        efforts: defEfforts,
                        defaultEffort: defDefaultEff,
                        onDirectSelect: {
                            agentStore.selectModel("")
                            dismiss()
                        },
                        onPickEffort: { eff in
                            agentStore.selectModel("")
                            agentStore.selectEffort(eff)
                            dismiss()
                        }
                    )
                }
                ForEach(filteredModels) { item in
                    let title = item.label.isEmpty ? item.id : item.label
                    let mono = title.caseInsensitiveCompare(item.id) == .orderedSame ? "" : item.id
                    let (efforts, defEff) = N4AgentModelLabelHelper.efforts(for: agent, modelId: item.id)
                    let isSelected = st.selectedModel.caseInsensitiveCompare(item.id) == .orderedSame
                    expandableModelRow(
                        key: item.id,
                        title: title,
                        monoId: mono,
                        subtitle: item.description,
                        selected: isSelected,
                        efforts: efforts,
                        defaultEffort: defEff,
                        onDirectSelect: {
                            agentStore.selectModel(item.id)
                            dismiss()
                        },
                        onPickEffort: { eff in
                            agentStore.selectModel(item.id)
                            agentStore.selectEffort(eff)
                            dismiss()
                        }
                    )
                }
            }
        }
    }

    private func expandableModelRow(
        key: String,
        title: String,
        monoId: String,
        subtitle: String,
        selected: Bool,
        efforts: [String],
        defaultEffort: String,
        onDirectSelect: @escaping () -> Void,
        onPickEffort: @escaping (String) -> Void
    ) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        let expanded = !efforts.isEmpty && expandedModelKey.caseInsensitiveCompare(key) == .orderedSame
        let trailingEffort: String = {
            guard !efforts.isEmpty else { return "" }
            if selected && !st.selectedEffort.isEmpty {
                return AgentEffortLabel.localized(for: st.selectedEffort)
            }
            if !defaultEffort.isEmpty {
                return AgentEffortLabel.localized(for: defaultEffort)
            }
            return ""
        }()

        return VStack(alignment: .leading, spacing: 0) {
            Button {
                if !efforts.isEmpty {
                    expandedModelKey = expanded ? "" : key
                } else {
                    onDirectSelect()
                }
            } label: {
                HStack(spacing: 8) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(title)
                            .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                            .foregroundStyle(n4.stageText)
                            .lineLimit(1)
                        if !monoId.isEmpty {
                            Text(monoId)
                                .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                                .foregroundStyle(n4.stageMuted)
                                .lineLimit(1)
                        }
                        if !subtitle.isEmpty {
                            Text(subtitle)
                                .font(.system(size: N4TokensGen.textXs))
                                .foregroundStyle(n4.stageMuted)
                                .lineLimit(2)
                        }
                    }
                    Spacer(minLength: 4)
                    if !trailingEffort.isEmpty {
                        Text(trailingEffort)
                            .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                            .foregroundStyle(selected ? n4.stageAccent : n4.stageMuted)
                            .lineLimit(1)
                            .padding(.horizontal, 8)
                            .padding(.vertical, 3)
                            .background(selected ? n4.stageAccent.opacity(0.16) : n4.stageSurface, in: Capsule())
                            .fixedSize()
                    }
                    if !efforts.isEmpty {
                        Image(systemName: expanded ? "chevron.down" : "chevron.right")
                            .font(.system(size: 11, weight: .semibold))
                            .foregroundStyle(n4.stageMuted)
                    } else if selected {
                        Image(systemName: "checkmark")
                            .font(.system(size: 13, weight: .bold))
                            .foregroundStyle(n4.stageAccent)
                    }
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 10)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            if expanded {
                Rectangle().fill(n4.stageBorder.opacity(0.5)).frame(height: 1)
                VStack(alignment: .leading, spacing: 8) {
                    Text(L10n.t("推理强度"))
                        .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                        .foregroundStyle(n4.stageMuted)
                    N4AgentWrapLayout(spacing: 6, lineSpacing: 6) {
                        let defLbl = defaultEffort.isEmpty
                            ? L10n.t("跟随 Agent 默认")
                            : L10n.f("默认（%@）", AgentEffortLabel.localized(for: defaultEffort))
                        effortPill(label: defLbl, active: selected && st.selectedEffort.isEmpty) {
                            onPickEffort("")
                        }
                        ForEach(efforts, id: \.self) { eff in
                            effortPill(
                                label: AgentEffortLabel.localized(for: eff),
                                active: selected && st.selectedEffort.caseInsensitiveCompare(eff) == .orderedSame
                            ) {
                                onPickEffort(eff)
                            }
                        }
                    }
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 10)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(n4.stageBg.opacity(0.6))
            }
        }
        .background(selected ? n4.stageAccent.opacity(0.14) : n4.stageRaised, in: shape)
        .clipShape(shape)
        .overlay(shape.strokeBorder((selected || expanded) ? n4.stageAccent : n4.stageBorder, lineWidth: 1))
    }

    private func effortPill(label: String, active: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(label)
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(active ? n4.stageAccentText : n4.stageText)
                .padding(.horizontal, 12)
                .padding(.vertical, 6)
                .background(active ? n4.stageAccent : n4.stageRaised, in: Capsule())
                .overlay(Capsule().strokeBorder(active ? n4.stageAccent : n4.stageBorder, lineWidth: 1))
        }
        .buttonStyle(.plain)
    }
}
