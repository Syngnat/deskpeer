import DeskPeerCore
import SwiftUI

struct N4AgentQuestionCard: View {
    @Environment(\.n4Palette) private var n4
    let question: AgentQuestionRequest
    let onSubmit: ([AgentQuestionAnswerItem]) -> Void
    let onCancel: () -> Void

    @State private var selectedByItem: [String: [String]] = [:]
    @State private var otherByItem: [String: String] = [:]

    private var isResolved: Bool {
        let st = question.status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return !st.isEmpty && st != "pending"
    }

    private var canSubmit: Bool {
        guard !isResolved, !question.questions.isEmpty else { return false }
        return question.questions.allSatisfy { item in
            let sel = selectedByItem[item.id] ?? []
            let other = (otherByItem[item.id] ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            return !sel.isEmpty || !other.isEmpty
        }
    }

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        VStack(alignment: .leading, spacing: 9) {
            headerRow
            if isResolved {
                resolvedSummary
            } else {
                pendingContent
            }
        }
        .padding(N4TokensGen.spaceS2)
        .background(n4.stageRaised, in: shape)
        .overlay(shape.strokeBorder(isResolved ? n4.stageBorder : n4.stageAccent.opacity(0.50), lineWidth: 1))
        .onChange(of: question.id) { _ in
            selectedByItem = [:]
            otherByItem = [:]
        }
    }

    private var headerRow: some View {
        HStack(spacing: 6) {
            Image(systemName: isResolved ? "checkmark.circle.fill" : "questionmark.circle.fill")
                .font(.system(size: 13, weight: .semibold))
                .foregroundStyle(isResolved ? n4.stageMuted : n4.stageAccent)
            Text(question.title.isEmpty ? L10n.t("AI 提问确认") : question.title)
                .font(.system(size: N4TokensGen.textXs, weight: .bold))
                .foregroundStyle(n4.stageText)
            Spacer()
            Text(statusPillLabel)
                .font(.system(size: 10, weight: .bold))
                .foregroundStyle(isResolved ? n4.stageMuted : n4.stageAccent)
                .padding(.horizontal, 7)
                .padding(.vertical, 2)
                .background((isResolved ? n4.stageBg : n4.stageAccent.opacity(0.16)), in: Capsule())
        }
    }

    private var statusPillLabel: String {
        switch question.status.lowercased() {
        case AgentCockpitPolicy.questionStatusSubmitted:
            return L10n.t("已回答")
        case AgentCockpitPolicy.questionStatusCancelled:
            return L10n.t("已跳过")
        default:
            return L10n.t("待回复")
        }
    }

    private var pendingContent: some View {
        VStack(alignment: .leading, spacing: 10) {
            let intro = question.message.trimmingCharacters(in: .whitespacesAndNewlines)
            if !intro.isEmpty && (question.questions.isEmpty || intro != question.questions[0].question.trimmingCharacters(in: .whitespacesAndNewlines)) {
                Text(intro)
                    .font(.system(size: N4TokensGen.textXs))
                    .foregroundStyle(n4.stageMuted)
            }

            ForEach(question.questions) { item in
                questionItemView(item)
            }

            HStack(spacing: 8) {
                Spacer()
                Button(action: onCancel) {
                    Text(L10n.t("跳过"))
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(n4.stageMuted)
                        .padding(.horizontal, 12)
                        .padding(.vertical, 7)
                        .background(n4.stageBg, in: RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous))
                        .overlay(RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous).strokeBorder(n4.stageBorder, lineWidth: 1))
                }
                .buttonStyle(.plain)

                Button {
                    let answers = question.questions.map { item in
                        AgentQuestionAnswerItem(
                            questionId: item.id,
                            selected: selectedByItem[item.id] ?? [],
                            otherText: (otherByItem[item.id] ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
                        )
                    }
                    onSubmit(answers)
                } label: {
                    Text(L10n.t("提交回答"))
                        .font(.system(size: 11, weight: .bold))
                        .foregroundStyle(canSubmit ? n4.stageAccentText : n4.stageMuted)
                        .padding(.horizontal, 14)
                        .padding(.vertical, 7)
                        .background(canSubmit ? n4.stageAccent : n4.stageBg, in: RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous))
                }
                .buttonStyle(.plain)
                .disabled(!canSubmit)
            }
        }
    }

    private func questionItemView(_ item: AgentQuestionItem) -> some View {
        let selected = selectedByItem[item.id] ?? []
        return VStack(alignment: .leading, spacing: 6) {
            if !item.header.isEmpty || !item.options.isEmpty {
                HStack(spacing: 6) {
                    if !item.header.isEmpty {
                        Text(item.header)
                            .font(.system(size: 10, weight: .semibold))
                            .foregroundStyle(n4.stageMuted)
                            .padding(.horizontal, 6)
                            .padding(.vertical, 2)
                            .background(n4.stageBg, in: Capsule())
                    }
                    if !item.options.isEmpty {
                        Text(item.multiSelect ? L10n.t("多选") : L10n.t("单选"))
                            .font(.system(size: 10))
                            .foregroundStyle(n4.stageMuted)
                    }
                }
            }
            if !item.question.isEmpty {
                Text(item.question)
                    .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                    .foregroundStyle(n4.stageText)
            }
            ForEach(item.options) { choice in
                choiceRow(item: item, choice: choice, isSelected: selected.contains(choice.id))
            }
            if item.allowOther || item.options.isEmpty {
                otherInputField(item)
            }
        }
    }

    private func choiceRow(item: AgentQuestionItem, choice: AgentQuestionChoice, isSelected: Bool) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return Button {
            var cur = selectedByItem[item.id] ?? []
            if item.multiSelect {
                if let idx = cur.firstIndex(of: choice.id) {
                    cur.remove(at: idx)
                } else {
                    cur.append(choice.id)
                }
                selectedByItem[item.id] = cur
            } else {
                selectedByItem[item.id] = [choice.id]
                otherByItem[item.id] = ""
            }
        } label: {
            HStack(alignment: .top, spacing: 8) {
                indicatorView(multiSelect: item.multiSelect, selected: isSelected)
                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: 6) {
                        Text(choice.label)
                            .font(.system(size: N4TokensGen.textXs, weight: isSelected ? .semibold : .medium))
                            .foregroundStyle(n4.stageText)
                            .multilineTextAlignment(.leading)
                        if choice.recommended {
                            Text(L10n.t("推荐"))
                                .font(.system(size: 10, weight: .bold))
                                .foregroundStyle(n4.stageAccent)
                                .padding(.horizontal, 6)
                                .padding(.vertical, 2)
                                .background(n4.stageAccent.opacity(0.16), in: Capsule())
                        }
                    }
                    if !choice.description.isEmpty {
                        Text(choice.description)
                            .font(.system(size: 11))
                            .foregroundStyle(n4.stageMuted)
                            .multilineTextAlignment(.leading)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .padding(.horizontal, 9)
            .padding(.vertical, 7)
            .background(isSelected ? n4.stageAccent.opacity(0.14) : n4.stageBg, in: shape)
            .overlay(shape.strokeBorder(isSelected ? n4.stageAccent : n4.stageBorder, lineWidth: 1))
        }
        .buttonStyle(.plain)
    }

    private func indicatorView(multiSelect: Bool, selected: Bool) -> some View {
        let corner: CGFloat = multiSelect ? N4TokensGen.radiusXs : 8
        let shape = RoundedRectangle(cornerRadius: corner, style: .continuous)
        return ZStack {
            shape
                .fill(selected ? n4.stageAccent : n4.stageRaised)
                .frame(width: 16, height: 16)
                .overlay(shape.strokeBorder(selected ? n4.stageAccent : n4.stageBorder, lineWidth: 1))
            if selected {
                if multiSelect {
                    Image(systemName: "checkmark")
                        .font(.system(size: 9, weight: .bold))
                        .foregroundStyle(n4.stageAccentText)
                } else {
                    Circle()
                        .fill(n4.stageAccentText)
                        .frame(width: 6, height: 6)
                }
            }
        }
        .padding(.top, 1)
    }

    private func otherInputField(_ item: AgentQuestionItem) -> some View {
        let placeholder = item.options.isEmpty ? L10n.t("输入你的回答…") : L10n.t("其他（输入自定义回答…）")
        let binding = Binding<String>(
            get: { otherByItem[item.id] ?? "" },
            set: { newVal in
                otherByItem[item.id] = newVal
                if !item.multiSelect && !newVal.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                    selectedByItem[item.id] = []
                }
            }
        )
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return Group {
            if item.secret {
                SecureField(placeholder, text: binding)
            } else {
                TextField(placeholder, text: binding)
            }
        }
        .font(.system(size: N4TokensGen.textXs))
        .foregroundStyle(n4.stageText)
        .padding(.horizontal, 9)
        .padding(.vertical, 7)
        .background(n4.stageBg, in: shape)
        .overlay(shape.strokeBorder(n4.stageBorder, lineWidth: 1))
    }

    private var resolvedSummary: some View {
        VStack(alignment: .leading, spacing: 3) {
            if question.status.lowercased() == AgentCockpitPolicy.questionStatusCancelled {
                Text(L10n.t("已跳过该提问"))
                    .font(.system(size: N4TokensGen.textXs))
                    .foregroundStyle(n4.stageMuted)
            } else {
                ForEach(Array(summaryLines.enumerated()), id: \.offset) { _, line in
                    Text(line)
                        .font(.system(size: N4TokensGen.textXs))
                        .foregroundStyle(n4.stageMuted)
                }
            }
        }
    }

    private var summaryLines: [String] {
        var lines: [String] = []
        for ans in question.answers {
            let item = question.questions.first(where: { $0.id == ans.questionId })
            var parts = ans.selected.map { sid in
                item?.options.first(where: { $0.id == sid })?.label ?? sid
            }
            let other = ans.otherText.trimmingCharacters(in: .whitespacesAndNewlines)
            if !other.isEmpty { parts.append(other) }
            guard !parts.isEmpty else { continue }
            let joined = parts.joined(separator: ", ")
            if question.questions.count > 1, let hdr = item?.header, !hdr.isEmpty {
                lines.append("\(hdr): \(joined)")
            } else {
                lines.append(joined)
            }
        }
        return lines
    }
}
