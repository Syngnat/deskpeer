import DeskPeerCore
import SwiftUI

struct CustomIceSectionView: View {
    @Environment(\.deskPeerPalette) private var p
    @EnvironmentObject private var vm: AppViewModel

    @State private var syncedSnapshot: CustomIceResponse? = nil
    @State private var mode: String = CustomIceRequest.modeOff
    @State private var stunInput: String = ""
    @State private var draftNodes: [CustomTurnNodeDraft] = []
    @State private var editor = CustomIceEditorState()
    @State private var localError: String? = nil

    private var activeError: String? {
        if let localError, !localError.isEmpty { return localError }
        if let err = vm.customIceError, !err.isEmpty { return err }
        return nil
    }

    private var showConfigFields: Bool {
        mode != CustomIceRequest.modeOff || !draftNodes.isEmpty
    }

    var body: some View {
        DeskPeerCard(padding: 16) {
            HStack(alignment: .top, spacing: 9) {
                Image(systemName: "point.3.connected.trianglepath.dotted")
                    .foregroundStyle(p.accent)
                    .padding(.top, 2)
                Text("支持配置账号级自建 STUN / TURN 中继（密钥在服务端加密存储），保存后立即生效并重测节点。")
                    .font(.caption)
                    .foregroundStyle(p.textMuted)
            }

            Spacer().frame(height: 12)
            HStack(spacing: 8) {
                DeskPeerChip(label: "默认", selected: mode == CustomIceRequest.modeOff, style: .filled) {
                    setMode(CustomIceRequest.modeOff)
                }
                DeskPeerChip(label: "仅用自建", selected: mode == CustomIceRequest.modeCustomOnly, style: .filled) {
                    setMode(CustomIceRequest.modeCustomOnly)
                }
                DeskPeerChip(label: "合并自建与官方", selected: mode == CustomIceRequest.modeMerge, style: .filled) {
                    setMode(CustomIceRequest.modeMerge)
                }
            }

            if let err = activeError {
                Spacer().frame(height: 10)
                Text(err)
                    .font(.caption)
                    .foregroundStyle(p.danger)
                    .padding(10)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(p.dangerSoft, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
            } else if let notice = vm.customIceNotice, !notice.isEmpty {
                Spacer().frame(height: 10)
                Text(notice)
                    .font(.caption)
                    .foregroundStyle(p.success)
                    .padding(10)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(p.successSoft, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
            }

            if showConfigFields {
                if !draftNodes.isEmpty {
                    Spacer().frame(height: 14)
                    Text("已配置自建 TURN 节点（\(draftNodes.count)）")
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(p.textSecondary)
                    Spacer().frame(height: 8)
                    VStack(spacing: 8) {
                        ForEach(draftNodes) { node in
                            savedNodeRow(node)
                        }
                    }
                }

                Spacer().frame(height: 14)
                nodeEditorBox

                Spacer().frame(height: 12)
                DeskPeerFieldChrome(label: "自建 STUN 地址（可选，逗号分隔，留空自动推导）") {
                    TextField("stun:203.0.113.50:3478", text: $stunInput)
                        .textInputAutocapitalization(.never)
                        .keyboardType(.URL)
                        .autocorrectionDisabled()
                }
            } else {
                Spacer().frame(height: 10)
                Text("当前使用默认官方 STUN / TURN 节点；切换上方模式即可添加自建中继。")
                    .font(.caption)
                    .foregroundStyle(p.textMuted)
            }

            Spacer().frame(height: 14)
            HStack(spacing: 8) {
                DeskPeerButton(
                    label: "恢复默认", variant: .secondary,
                    disabled: vm.customIceSaving
                ) {
                    localError = nil
                    Task {
                        if await vm.resetCustomIce() { syncFromServer(vm.customIce) }
                    }
                }
                DeskPeerButton(
                    label: vm.customIceSaving ? "保存并测速中…" : "保存并测速", variant: .primary,
                    loading: vm.customIceSaving,
                    disabled: vm.customIceSaving
                ) {
                    submitCustomIce()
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

    private func savedNodeRow(_ node: CustomTurnNodeDraft) -> some View {
        let isEditing = editor.editingNodeId == node.id
        let shape = RoundedRectangle(cornerRadius: 12, style: .continuous)
        var metaParts = [node.displayHost, node.authSummary]
        if let bw = CustomIceFormHelper.formatBandwidthSummary(maxKbps: node.maxKbps) {
            metaParts.append(bw)
        }

        return HStack(spacing: 8) {
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text(node.displayTitle)
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(p.textPrimary)
                        .lineLimit(1)
                    if isEditing {
                        Text("编辑中")
                            .font(.caption.weight(.semibold))
                            .foregroundStyle(p.accent)
                            .padding(.horizontal, 7)
                            .padding(.vertical, 2)
                            .background(p.accentSoft, in: Capsule())
                    }
                }
                Text(metaParts.joined(separator: " · "))
                    .font(.caption)
                    .foregroundStyle(p.textMuted)
                    .lineLimit(2)
            }
            Spacer(minLength: 6)
            Button {
                editor.load(from: node)
                localError = nil
                vm.clearCustomIceFeedback()
            } label: {
                Text("编辑")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(p.accent)
                    .padding(.horizontal, 10)
                    .frame(minHeight: 32)
                    .background(p.surface, in: Capsule())
                    .overlay(Capsule().stroke(p.border, lineWidth: 1))
                    .contentShape(Capsule())
            }
            .buttonStyle(.plain)

            Button {
                draftNodes.removeAll { $0.id == node.id }
                if editor.editingNodeId == node.id { editor.reset() }
                localError = nil
                vm.clearCustomIceFeedback()
            } label: {
                Text("移除")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(p.danger)
                    .padding(.horizontal, 10)
                    .frame(minHeight: 32)
                    .background(p.dangerSoft, in: Capsule())
                    .contentShape(Capsule())
            }
            .buttonStyle(.plain)
        }
        .padding(12)
        .background(p.surfaceAlt, in: shape)
        .overlay(shape.stroke(isEditing ? p.accent : p.border, lineWidth: 1))
    }

    private var nodeEditorBox: some View {
        let shape = RoundedRectangle(cornerRadius: 14, style: .continuous)
        return VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text(editor.isEditing ? "编辑自建 TURN 节点" : "添加自建 TURN 节点")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(p.textSecondary)
                Spacer()
                if editor.isEditing {
                    Button("取消编辑") { editor.reset() }
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(p.textMuted)
                        .buttonStyle(.plain)
                }
            }

            DeskPeerFieldChrome(label: "TURN 地址（host[:port] 或逗号分隔 turn:/turns: URL）") {
                TextField("203.0.113.50:3478", text: $editor.address)
                    .textInputAutocapitalization(.never)
                    .keyboardType(.URL)
                    .autocorrectionDisabled()
            }

            DeskPeerFieldChrome(label: "节点标签（可选）") {
                TextField("如：香港自建 200M", text: $editor.label)
                    .autocorrectionDisabled()
            }

            VStack(alignment: .leading, spacing: 6) {
                Text("认证方式")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(p.textSecondary)
                HStack(spacing: 8) {
                    DeskPeerChip(
                        label: "Shared Secret",
                        selected: editor.authType != CustomIceRequest.authTypeStatic,
                        style: .filled
                    ) {
                        editor.authType = CustomIceRequest.authTypeSecret
                        localError = nil
                    }
                    DeskPeerChip(
                        label: "用户名/密码",
                        selected: editor.authType == CustomIceRequest.authTypeStatic,
                        style: .filled
                    ) {
                        editor.authType = CustomIceRequest.authTypeStatic
                        localError = nil
                    }
                }
            }

            if editor.authType == CustomIceRequest.authTypeStatic {
                DeskPeerFieldChrome(label: "用户名") {
                    TextField("coturn 静态用户名", text: $editor.username)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                }
                DeskPeerFieldChrome(label: "密码") {
                    SecureField(editor.canPreservePassword ? "已保存，留空保持不变" : "请输入密码", text: $editor.password)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                }
            } else {
                DeskPeerFieldChrome(label: "Shared Secret（static-auth-secret）") {
                    SecureField(editor.canPreserveSecret ? "已保存，留空保持不变" : "至少 8 位密钥", text: $editor.secret)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                }
            }

            DeskPeerFieldChrome(label: "单会话带宽上限 Mbps（可选，留空默认）") {
                TextField("如：20、200", text: $editor.maxMbps)
                    .keyboardType(.decimalPad)
                    .autocorrectionDisabled()
            }

            DeskPeerButton(
                label: editor.isEditing ? "更新该节点" : "添加到节点列表", variant: .secondary,
                icon: editor.isEditing ? "checkmark.circle" : "plus.circle",
                disabled: vm.customIceSaving || !editor.hasAddressInput
            ) {
                _ = commitEditorNode()
            }
        }
        .padding(12)
        .background(p.surface, in: shape)
        .overlay(shape.stroke(p.border, lineWidth: 1))
    }

    private func setMode(_ next: String) {
        mode = next
        localError = nil
        vm.clearCustomIceFeedback()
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
        localError = nil
        vm.clearCustomIceFeedback()
        if editor.hasAddressInput {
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
