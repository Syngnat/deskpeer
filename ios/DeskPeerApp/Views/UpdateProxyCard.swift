import DeskPeerCore
import SwiftUI

struct UpdateProxyCard: View {
    @EnvironmentObject private var vm: AppViewModel
    @Environment(\.deskPeerPalette) private var p

    @State private var mode: String = UpdateProxyConfig.modeSystem
    @State private var scheme: String = UpdateProxyConfig.schemeHTTP
    @State private var address: String = ""
    @State private var username: String = ""
    @State private var password: String = ""
    @State private var showPassword = false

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
        DeskPeerCard(padding: 16) {
            headerSection
            UpdateSourceBlock()
            proxyModeSection
            if mode == UpdateProxyConfig.modeManual {
                manualProxyFieldsSection
            }
            feedbackAndActionsSection
        }
        .onAppear { loadFromSaved() }
        .onChange(of: vm.updateProxy) { _ in loadFromSaved() }
    }

    private var headerSection: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 8) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(L10n.t("更新下载源与代理"))
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(p.textPrimary)
                    Text(L10n.t("仅用于检查更新与下载安装包，不影响信令与远控连接。"))
                        .font(.caption)
                        .foregroundStyle(p.textMuted)
                }
                Spacer(minLength: 6)
                DeskPeerStatusPill(
                    label: savedBadgeText,
                    tint: vm.updateProxy.mode == UpdateProxyConfig.modeManual ? p.accent : p.textMuted
                )
            }
            Spacer().frame(height: 12)
        }
    }

    private var proxyModeSection: some View {
        VStack(alignment: .leading, spacing: 0) {
            Spacer().frame(height: 12)
            HStack(spacing: 8) {
                DeskPeerChip(label: L10n.t("跟随系统"), selected: mode == UpdateProxyConfig.modeSystem, style: .filled) {
                    mode = UpdateProxyConfig.modeSystem
                    vm.saveUpdateProxy(draft())
                }
                DeskPeerChip(label: L10n.t("直连"), selected: mode == UpdateProxyConfig.modeDirect, style: .filled) {
                    mode = UpdateProxyConfig.modeDirect
                    vm.saveUpdateProxy(draft())
                }
                DeskPeerChip(label: L10n.t("手动代理"), selected: mode == UpdateProxyConfig.modeManual, style: .filled) {
                    mode = UpdateProxyConfig.modeManual
                }
            }
            Spacer().frame(height: 8)
            Text(modeHintText)
                .font(.caption)
                .foregroundStyle(p.textMuted)
        }
    }

    private var manualProxyFieldsSection: some View {
        VStack(alignment: .leading, spacing: 0) {
            Spacer().frame(height: 12)
            HStack(spacing: 8) {
                DeskPeerChip(label: "HTTP", selected: scheme == UpdateProxyConfig.schemeHTTP, style: .filled) {
                    scheme = UpdateProxyConfig.schemeHTTP
                }
                DeskPeerChip(label: "SOCKS5", selected: scheme == UpdateProxyConfig.schemeSOCKS5, style: .filled) {
                    scheme = UpdateProxyConfig.schemeSOCKS5
                }
            }
            Spacer().frame(height: 10)
            VStack(spacing: 8) {
                TextField("127.0.0.1:7890", text: $address)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .keyboardType(.URL)
                    .padding(10)
                    .background(p.surfaceAlt)
                    .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
                TextField(L10n.t("用户名（可选）"), text: $username)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .padding(10)
                    .background(p.surfaceAlt)
                    .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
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
                    Button {
                        showPassword.toggle()
                    } label: {
                        Image(systemName: showPassword ? "eye.slash" : "eye")
                            .foregroundStyle(p.textMuted)
                    }
                    .buttonStyle(.plain)
                }
                .padding(10)
                .background(p.surfaceAlt)
                .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
            }
        }
    }

    private var feedbackAndActionsSection: some View {
        VStack(alignment: .leading, spacing: 0) {
            if let err = vm.updateProxyError, !err.isEmpty {
                Spacer().frame(height: 8)
                Text(err)
                    .font(.caption)
                    .foregroundStyle(p.danger)
            } else if let notice = vm.updateProxyNotice, !notice.isEmpty {
                Spacer().frame(height: 8)
                Text(notice)
                    .font(.caption)
                    .foregroundStyle(p.success)
            }

            Spacer().frame(height: 12)
            HStack(spacing: 8) {
                DeskPeerButton(
                    label: vm.updateProxyTesting ? L10n.t("测试中…") : L10n.t("测试代理"), variant: .secondary,
                    disabled: vm.updateProxyTesting
                ) {
                    vm.testUpdateProxy(draft())
                }
                if mode == UpdateProxyConfig.modeManual {
                    DeskPeerButton(
                        label: L10n.t("保存代理"), variant: .primary,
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
