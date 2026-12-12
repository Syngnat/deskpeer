import DeskPeerCore
import SwiftUI

struct N4CustomIceSection: View {
    @EnvironmentObject private var vm: AppViewModel
    @Environment(\.n4Palette) private var n4

    @State private var syncedSnapshot: CustomIceResponse? = nil
    @State private var mode: String = CustomIceRequest.modeOff
    @State private var stunInput: String = ""
    @State private var draftNodes: [CustomTurnNodeDraft] = []
    @State private var editor = CustomIceEditorState()
    @State private var localError: String? = nil
    @FocusState private var focusedField: Field?

    private enum Field { case address, label, secret, username, password, maxMbps, stun }

    private let modes = [
        CustomIceRequest.modeOff,
        CustomIceRequest.modeCustomOnly,
        CustomIceRequest.modeMerge,
    ]

    private var activeError: String? {
        if let localError, !localError.isEmpty { return localError }
        if let err = vm.customIceError, !err.isEmpty { return err }
        return nil
    }

    private var syncedMode: String {
        let raw = (syncedSnapshot ?? vm.customIce).mode.trimmingCharacters(in: .whitespacesAndNewlines)
        return raw.isEmpty ? CustomIceRequest.modeOff : raw
    }

    private var showConfigFields: Bool {
        mode != CustomIceRequest.modeOff
    }

    private var showActions: Bool {
        mode != CustomIceRequest.modeOff || syncedMode != CustomIceRequest.modeOff
    }

    private var modeExplanation: String {
        switch mode {
        case CustomIceRequest.modeCustomOnly:
            return L10n.t("屏蔽官方默认中继节点，仅使用下方你自建的 TURN 节点（需填写必填项）。")
        case CustomIceRequest.modeMerge:
            return L10n.t("将下方自建节点与官方默认节点合并测速，自动选择延迟最低的可用节点。")
        default:
            return L10n.t("自动使用默认官方 STUN / TURN 中继，无需填写任何配置。")
        }
    }

    var body: some View {
        DeskPeerCard(padding: N4TokensGen.spaceS4) {
            DeskPeerSectionLabel(text: L10n.t("自建 STUN / TURN 中继（账号同步）"))

            Text(L10n.t("按账号加密保存自建中继节点，支持仅用自建或与官方节点合并测速。"))
                .font(.system(size: N4TokensGen.textXs))
                .foregroundStyle(n4.textMuted)

            Spacer().frame(height: N4TokensGen.spaceS2)
            DeskPeerSegmented(
                items: [L10n.t("默认"), L10n.t("仅用自建"), L10n.t("合并自建与官方")]
                    .map { DeskPeerSegmentItem($0) },
                selected: modes.firstIndex(of: mode) ?? 0
            ) { idx in
                mode = modes[idx]
                localError = nil
                vm.clearCustomIceFeedback()
            }

            Spacer().frame(height: N4TokensGen.spaceS2)
            Text(modeExplanation)
                .font(.system(size: N4TokensGen.textXs))
                .foregroundStyle(mode == CustomIceRequest.modeOff ? n4.textMuted : n4.textSecondary)
                .fixedSize(horizontal: false, vertical: true)

            if let err = activeError {
                Spacer().frame(height: N4TokensGen.spaceS2)
                banner(text: err, fg: n4.danger, bg: n4.dangerSoft)
            } else if let notice = vm.customIceNotice, !notice.isEmpty {
                Spacer().frame(height: N4TokensGen.spaceS2)
                banner(text: notice, fg: n4.success, bg: n4.successSoft)
            }

            if showConfigFields {
                if !draftNodes.isEmpty {
                    Spacer().frame(height: N4TokensGen.spaceS3)
                    Text(L10n.f("已配置自建节点（%ld）", draftNodes.count))
                        .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                        .foregroundStyle(n4.textSecondary)
                    Spacer().frame(height: N4TokensGen.spaceS2)
                    VStack(spacing: N4TokensGen.spaceS2) {
                        ForEach(draftNodes) { node in
                            nodeRow(node)
                        }
                    }
                }

                Spacer().frame(height: N4TokensGen.spaceS3)
                nodeEditorBox

                Spacer().frame(height: N4TokensGen.spaceS3)
                DeskPeerFieldChrome(label: L10n.t("自建 STUN 地址（可选，逗号分隔，留空自动推导）"), focused: focusedField == .stun) {
                    TextField("stun:203.0.113.50:3478", text: $stunInput)
                        .textInputAutocapitalization(.never)
                        .keyboardType(.URL)
                        .autocorrectionDisabled()
                        .focused($focusedField, equals: .stun)
                }
            }

            if showActions {
                Spacer().frame(height: N4TokensGen.spaceS3)
                HStack(spacing: N4TokensGen.spaceS2) {
                    DeskPeerButton(label: L10n.t("恢复默认"), variant: .secondary, disabled: vm.customIceSaving) {
                        localError = nil
                        focusedField = nil
                        Task {
                            if await vm.resetCustomIce() { syncFromServer(vm.customIce) }
                        }
                    }
                    DeskPeerButton(
                        label: vm.customIceSaving ? L10n.t("保存并测速…") : L10n.t("保存并测速"),
                        loading: vm.customIceSaving,
                        disabled: vm.customIceSaving
                    ) {
                        submitCustomIce()
                    }
                }
            }
        }
        .onAppear {
            if syncedSnapshot != vm.customIce { syncFromServer(vm.customIce) }
        }
        .onChange(of: vm.customIce) { updated in
            if updated != syncedSnapshot { syncFromServer(updated) }
        }
    }

    private func banner(text: String, fg: Color, bg: Color) -> some View {
        Text(text)
            .font(.system(size: N4TokensGen.textXs, weight: .medium))
            .foregroundStyle(fg)
            .padding(N4TokensGen.spaceS2)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(bg, in: RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous))
    }

    private func nodeRow(_ node: CustomTurnNodeDraft) -> some View {
        let isEditing = editor.editingNodeId == node.id
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        var meta = [node.displayHost, node.authSummary]
        if let bw = CustomIceFormHelper.formatBandwidthSummary(maxKbps: node.maxKbps) {
            meta.append(bw)
        }

        return HStack(spacing: N4TokensGen.spaceS2) {
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: N4TokensGen.spaceS1) {
                    Text(node.displayTitle)
                        .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                        .foregroundStyle(n4.textPrimary)
                        .lineLimit(1)
                    if isEditing {
                        Text(L10n.t("编辑中"))
                            .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                            .foregroundStyle(n4.focusRing)
                            .padding(.horizontal, N4TokensGen.spaceS2)
                            .padding(.vertical, 2)
                            .background(n4.grooveStart, in: Capsule())
                    }
                }
                Text(meta.joined(separator: " · "))
                    .font(.system(size: N4TokensGen.textXs))
                    .foregroundStyle(n4.textMuted)
                    .lineLimit(2)
            }
            Spacer(minLength: N4TokensGen.spaceS1)
            compactAction(L10n.t("编辑"), fg: n4.focusRing, bg: n4.raisedStart) {
                editor.load(from: node)
                localError = nil
                vm.clearCustomIceFeedback()
            }
            compactAction(L10n.t("移除"), fg: n4.danger, bg: n4.dangerSoft) {
                draftNodes.removeAll { $0.id == node.id }
                if editor.editingNodeId == node.id { editor.reset() }
                localError = nil
                vm.clearCustomIceFeedback()
            }
        }
        .padding(N4TokensGen.spaceS3)
        .background(n4.grooveStart, in: shape)
        .overlay(shape.stroke(isEditing ? n4.focusRing : n4.divider, lineWidth: 1))
    }

    private func compactAction(_ title: String, fg: Color, bg: Color, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(title)
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(fg)
                .padding(.horizontal, N4TokensGen.spaceS2)
                .frame(minHeight: 30)
                .background(bg, in: Capsule())
                .overlay(Capsule().stroke(n4.divider, lineWidth: 1))
                .contentShape(Capsule())
        }
        .buttonStyle(.plain)
    }

    private var nodeEditorBox: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        return VStack(alignment: .leading, spacing: N4TokensGen.spaceS2) {
            HStack {
                Text(editor.isEditing ? L10n.t("编辑自建 TURN 节点") : L10n.t("添加自建 TURN 节点"))
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    .foregroundStyle(n4.textSecondary)
                Spacer()
                if editor.isEditing {
                    Button(L10n.t("取消编辑")) { editor.reset() }
                        .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                        .foregroundStyle(n4.textMuted)
                        .buttonStyle(.plain)
                }
            }

            DeskPeerFieldChrome(label: L10n.t("TURN 服务器地址（必填）"), focused: focusedField == .address) {
                TextField("203.0.113.50:3478", text: $editor.address)
                    .textInputAutocapitalization(.never)
                    .keyboardType(.URL)
                    .autocorrectionDisabled()
                    .focused($focusedField, equals: .address)
            }
            Text(L10n.t("填公网 IP:端口 或域名:端口，自动生成 UDP/TCP 地址；也支持完整 turn: URL。"))
                .font(.system(size: N4TokensGen.textXs))
                .foregroundStyle(n4.textMuted)
                .fixedSize(horizontal: false, vertical: true)

            DeskPeerFieldChrome(label: L10n.t("节点名称（可选）"), focused: focusedField == .label) {
                TextField(L10n.t("如：香港自建 200M"), text: $editor.label)
                    .autocorrectionDisabled()
                    .focused($focusedField, equals: .label)
            }

            Text(L10n.t("认证方式"))
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(n4.textSecondary)
            DeskPeerSegmented(
                items: ["Shared Secret", L10n.t("用户名/密码")]
                    .map { DeskPeerSegmentItem($0) },
                selected: editor.authType == CustomIceRequest.authTypeStatic ? 1 : 0
            ) { idx in
                editor.authType = idx == 1 ? CustomIceRequest.authTypeStatic : CustomIceRequest.authTypeSecret
                localError = nil
            }

            if editor.authType == CustomIceRequest.authTypeStatic {
                DeskPeerFieldChrome(label: L10n.t("用户名（必填）"), focused: focusedField == .username) {
                    TextField(L10n.t("coturn 静态用户名"), text: $editor.username)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .focused($focusedField, equals: .username)
                }
                DeskPeerFieldChrome(label: L10n.t("密码（必填）"), focused: focusedField == .password) {
                    SecureField(editor.canPreservePassword ? L10n.t("已保存，留空保持不变") : L10n.t("请输入密码"), text: $editor.password)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .focused($focusedField, equals: .password)
                }
            } else {
                DeskPeerFieldChrome(label: L10n.t("共享密钥 static-auth-secret（必填）"), focused: focusedField == .secret) {
                    SecureField(editor.canPreserveSecret ? L10n.t("已保存，留空保持不变") : L10n.t("至少 8 位密钥"), text: $editor.secret)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .focused($focusedField, equals: .secret)
                }
            }

            DeskPeerFieldChrome(label: L10n.t("单会话带宽上限 Mbps（可选，留空不限速）"), focused: focusedField == .maxMbps) {
                TextField(L10n.t("如：20、200"), text: $editor.maxMbps)
                    .keyboardType(.decimalPad)
                    .autocorrectionDisabled()
                    .focused($focusedField, equals: .maxMbps)
            }

            DeskPeerButton(
                label: editor.isEditing ? L10n.t("更新该节点") : L10n.t("添加到节点列表"),
                variant: .secondary,
                icon: editor.isEditing ? "checkmark.circle" : "plus.circle",
                disabled: vm.customIceSaving || !editor.hasAddressInput
            ) {
                _ = commitEditorNode()
            }
        }
        .padding(N4TokensGen.spaceS3)
        .background(n4.grooveStart, in: shape)
        .overlay(shape.stroke(n4.divider, lineWidth: 1))
    }

    private func syncFromServer(_ cfg: CustomIceResponse) {
        syncedSnapshot = cfg
        mode = cfg.mode.isEmpty ? CustomIceRequest.modeOff : cfg.mode
        stunInput = cfg.stunUrls.joined(separator: ", ")
        draftNodes = CustomIceFormHelper.drafts(from: cfg.turnNodes)
        editor.reset()
        localError = nil
    }

    private func commitEditorNode() -> Bool {
        localError = nil
        vm.clearCustomIceFeedback()
        switch editor.commit(into: &draftNodes) {
        case .success:
            return true
        case .failure(let err):
            localError = err.message
            return false
        }
    }

    private func submitCustomIce() {
        focusedField = nil
        localError = nil
        vm.clearCustomIceFeedback()
        if mode != CustomIceRequest.modeOff && editor.hasAddressInput {
            guard commitEditorNode() else { return }
        }
        switch CustomIceFormHelper.buildRequest(mode: mode, stunInput: stunInput, nodes: draftNodes) {
        case .failure(let err):
            localError = err.message
        case .success(let req):
            Task {
                if await vm.saveCustomIce(req) { syncFromServer(vm.customIce) }
            }
        }
    }
}
