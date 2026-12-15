import DeskPeerCore
import SwiftUI

struct N4UpdateProxyCard: View {
    @EnvironmentObject private var vm: AppViewModel
    @Environment(\.n4Palette) private var n4

    @State private var mode: String = UpdateProxyConfig.modeSystem
    @State private var scheme: String = UpdateProxyConfig.schemeHTTP
    @State private var address: String = ""
    @State private var username: String = ""
    @State private var password: String = ""
    @State private var showPassword = false
    @FocusState private var focusedField: Field?

    private enum Field { case address, username, password }

    private let modes = [
        UpdateProxyConfig.modeSystem,
        UpdateProxyConfig.modeDirect,
        UpdateProxyConfig.modeManual,
    ]
    private let schemes = [
        UpdateProxyConfig.schemeHTTP,
        UpdateProxyConfig.schemeSOCKS5,
    ]

    private func loadFromSaved() {
        let cfg = vm.updateProxy.normalized()
        mode = cfg.mode
        scheme = cfg.scheme
        address = cfg.address
        username = cfg.username
        password = cfg.password
    }

    private func draft() -> UpdateProxyConfig {
        UpdateProxyConfig(
            mode: mode,
            scheme: scheme,
            address: address,
            username: username,
            password: password
        )
    }

    private var savedBadgeText: String {
        switch vm.updateProxy.mode {
        case UpdateProxyConfig.modeDirect:
            return L10n.t("直连")
        case UpdateProxyConfig.modeManual:
            return vm.updateProxy.displaySummary()
        default:
            return L10n.t("跟随系统")
        }
    }

    private var modeHintText: String {
        switch mode {
        case UpdateProxyConfig.modeDirect:
            return L10n.t("强制直连 GitHub 获取更新，忽略系统代理设置。")
        case UpdateProxyConfig.modeManual:
            return L10n.t("仅将更新检查与 IPA 下载经下方代理转发（仅保存在本机钥匙串）。")
        default:
            return L10n.t("自动跟随系统代理进行更新检查与下载。")
        }
    }

    var body: some View {
        DeskPeerCard(padding: N4TokensGen.spaceS4) {
            headerSection
            N4UpdateSourceBlock()
            proxyModeSection
            if mode == UpdateProxyConfig.modeManual {
                manualProxyFieldsSection
            }
            feedbackAndActionsSection
        }
        .onAppear { loadFromSaved() }
        .onChange(of: vm.updateProxy) { _ in loadFromSaved() }
    }

    @ViewBuilder
    private var headerSection: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 8) {
                DeskPeerSectionLabel(text: L10n.t("更新下载源与代理"))
                Spacer(minLength: 6)
                DeskPeerStatusPill(
                    label: savedBadgeText,
                    showDot: false,
                    foreground: vm.updateProxy.mode == UpdateProxyConfig.modeManual ? n4.focusRing : n4.textMuted,
                    background: n4.grooveStart
                )
            }
            Text(L10n.t("仅用于检查更新与下载安装包，不影响信令与远控连接。"))
                .font(.system(size: N4TokensGen.textXs))
                .foregroundStyle(n4.textMuted)
            Spacer().frame(height: N4TokensGen.spaceS3)
        }
    }

    @ViewBuilder
    private var proxyModeSection: some View {
        VStack(alignment: .leading, spacing: 0) {
            Spacer().frame(height: N4TokensGen.spaceS3)
            DeskPeerSegmented(
                items: [L10n.t("跟随系统"), L10n.t("直连"), L10n.t("手动代理")]
                    .map { DeskPeerSegmentItem($0) },
                selected: modes.firstIndex(of: mode) ?? 0
            ) { idx in
                guard modes.indices.contains(idx) else { return }
                mode = modes[idx]
                if mode != UpdateProxyConfig.modeManual {
                    vm.saveUpdateProxy(draft())
                }
            }
            Spacer().frame(height: N4TokensGen.spaceS2)
            Text(modeHintText)
                .font(.system(size: N4TokensGen.textXs))
                .foregroundStyle(n4.textSecondary)
        }
    }

    @ViewBuilder
    private var manualProxyFieldsSection: some View {
        VStack(alignment: .leading, spacing: N4TokensGen.spaceS2) {
            DeskPeerSegmented(
                items: ["HTTP", "SOCKS5"].map { DeskPeerSegmentItem($0) },
                selected: schemes.firstIndex(of: scheme) ?? 0
            ) { idx in
                guard schemes.indices.contains(idx) else { return }
                scheme = schemes[idx]
            }
            DeskPeerFieldChrome(label: L10n.t("代理地址（主机:端口）"), focused: focusedField == .address) {
                TextField("127.0.0.1:7890", text: $address)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .keyboardType(.URL)
                    .focused($focusedField, equals: .address)
            }
            DeskPeerFieldChrome(label: L10n.t("用户名（可选）"), focused: focusedField == .username) {
                TextField(L10n.t("用户名（可选）"), text: $username)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .focused($focusedField, equals: .username)
            }
            DeskPeerFieldChrome(label: L10n.t("密码（可选）"), focused: focusedField == .password) {
                HStack(spacing: 6) {
                    Group {
                        if showPassword {
                            TextField(L10n.t("密码（可选）"), text: $password)
                        } else {
                            SecureField(L10n.t("密码（可选）"), text: $password)
                        }
                    }
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .focused($focusedField, equals: .password)
                    Button {
                        showPassword.toggle()
                    } label: {
                        Image(systemName: showPassword ? "eye.slash" : "eye")
                            .foregroundStyle(n4.textMuted)
                    }
                    .buttonStyle(.plain)
                }
            }
        }
        .padding(.top, N4TokensGen.spaceS3)
    }

    @ViewBuilder
    private var feedbackAndActionsSection: some View {
        VStack(alignment: .leading, spacing: 0) {
            if let err = vm.updateProxyError, !err.isEmpty {
                Spacer().frame(height: N4TokensGen.spaceS2)
                Text(err)
                    .font(.system(size: N4TokensGen.textXs, weight: .medium))
                    .foregroundStyle(n4.danger)
            } else if let notice = vm.updateProxyNotice, !notice.isEmpty {
                Spacer().frame(height: N4TokensGen.spaceS2)
                Text(notice)
                    .font(.system(size: N4TokensGen.textXs, weight: .medium))
                    .foregroundStyle(n4.success)
            }

            Spacer().frame(height: N4TokensGen.spaceS3)
            HStack(spacing: N4TokensGen.spaceS2) {
                DeskPeerButton(
                    label: vm.updateProxyTesting ? L10n.t("测试中…") : L10n.t("测试代理"),
                    variant: .secondary,
                    disabled: vm.updateProxyTesting
                ) {
                    vm.testUpdateProxy(draft())
                }
                if mode == UpdateProxyConfig.modeManual {
                    DeskPeerButton(
                        label: L10n.t("保存代理"),
                        disabled: vm.updateProxyTesting
                    ) {
                        vm.saveUpdateProxy(draft())
                    }
                }
                if mode != UpdateProxyConfig.modeSystem || vm.updateProxy.mode != UpdateProxyConfig.modeSystem || !address.isEmpty {
                    DeskPeerButton(label: L10n.t("恢复默认"), variant: .secondary, disabled: vm.updateProxyTesting) {
                        vm.resetUpdateProxy()
                        loadFromSaved()
                    }
                }
            }
        }
    }
}
