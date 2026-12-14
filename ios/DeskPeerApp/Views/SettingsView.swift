import DeskPeerCore
import SwiftUI

struct SettingsView: View {
    @Environment(\.deskPeerPalette) private var p
    @Environment(\.openURL) private var openURL
    @EnvironmentObject private var vm: AppViewModel

    var onBack: (() -> Void)? = nil
    var onOpenSignIn: (() -> Void)? = nil
    var onSignedOut: (() -> Void)? = nil

    @State private var serverInput = ""
    @State private var qrInput = ""
    @State private var showQrSheet = false
    @State private var showChangePassword = false
    @State private var sensitivitySlider: Double = 1.0

    private var versionString: String {
        Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "0.0.43"
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                HStack(spacing: 4) {
                    if let onBack {
                        Button(action: onBack) {
                            Image(systemName: "chevron.left")
                                .font(.headline)
                                .foregroundStyle(p.textPrimary)
                                .frame(width: 40, height: 44)
                        }
                        .buttonStyle(.plain)
                    }
                    Text("设置")
                        .font(.title3.weight(.semibold))
                        .foregroundStyle(p.textPrimary)
                    Spacer()
                }
                .padding(.top, onBack == nil ? 12 : 4)

                Text("连接、账号与应用信息。")
                    .font(.subheadline)
                    .foregroundStyle(p.textSecondary)

                if let err = vm.errorMessage, !err.isEmpty {
                    Spacer().frame(height: 12)
                    Text(err)
                        .font(.caption)
                        .foregroundStyle(p.danger)
                        .padding(10)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(p.dangerSoft)
                        .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
                }

                // 1. Account Identity Card
                Spacer().frame(height: 18)
                DeskPeerSectionLabel(text: "账号")
                Spacer().frame(height: 8)
                DeskPeerCard(padding: 16) {
                    HStack(spacing: 12) {
                        ZStack {
                            RoundedRectangle(cornerRadius: 14, style: .continuous)
                                .fill(p.accentSoft)
                            Image(systemName: "person")
                                .font(.system(size: 20))
                                .foregroundStyle(p.accent)
                        }
                        .frame(width: 44, height: 44)

                        VStack(alignment: .leading, spacing: 3) {
                            Text(vm.user?.email ?? "访客会话")
                                .font(.subheadline.weight(.semibold))
                                .foregroundStyle(p.textPrimary)
                                .lineLimit(1)
                                .truncationMode(.middle)
                            Text(roleLabel(vm.user?.role))
                                .font(.caption)
                                .foregroundStyle(p.textMuted)
                        }
                        Spacer()
                        DeskPeerStatusPill(
                            label: vm.user != nil ? "已登录" : "未登录",
                            tint: vm.user != nil ? p.success : p.textMuted
                        )
                    }
                    if vm.user == nil, let onOpenSignIn {
                        Spacer().frame(height: 12)
                        DeskPeerButton(
                            label: "登录 / 创建账号", variant: .primary,
                            icon: "person.crop.circle",
                            action: onOpenSignIn
                        )
                    } else if vm.user != nil {
                        Spacer().frame(height: 12)
                        DeskPeerButton(
                            label: L10n.t("修改密码"), variant: .secondary,
                            icon: "key.horizontal"
                        ) {
                            showChangePassword = true
                        }
                    }
                }

                // 2. Account Theme & Layout Preset Sync Card
                Spacer().frame(height: 18)
                DeskPeerSectionLabel(text: "主题与布局预设（跟随账号同步）")
                Spacer().frame(height: 8)
                DeskPeerCard(highlighted: true, padding: 16) {
                    HStack(spacing: 8) {
                        Image(systemName: "paintpalette")
                            .foregroundStyle(p.accent)
                        Text(vm.themePreset == "n4" ? "N4 柔光陶瓷" : (vm.themePreset == "minimal" ? L10n.t("极简") : "12T 光学跳线台"))
                            .font(.subheadline.weight(.semibold))
                            .foregroundStyle(p.textPrimary)
                            .lineLimit(1)
                    }
                    Spacer().frame(height: 4)
                    Text("在桌面端或此处切换并保存后，同账号各端自动同步生效。")
                        .font(.caption)
                        .foregroundStyle(p.textMuted)
                    Spacer().frame(height: 12)
                    HStack(spacing: 8) {
                        DeskPeerChip(label: "N4 瓷感", selected: vm.themePreset == "n4", style: .filled) {
                            Task { await vm.setThemePreset("n4") }
                        }
                        DeskPeerChip(label: "12T", selected: vm.themePreset == "12t", style: .filled) {
                            Task { await vm.setThemePreset("12t") }
                        }
                        DeskPeerChip(label: L10n.t("极简"), selected: vm.themePreset == "minimal", style: .filled) {
                            Task { await vm.setThemePreset("minimal") }
                        }
                    }
                    Spacer().frame(height: 10)
                    HStack(spacing: 8) {
                        DeskPeerChip(label: "深色", selected: vm.colorMode == "dark", style: .filled) {
                            Task { await vm.setColorMode("dark") }
                        }
                        DeskPeerChip(label: "浅色", selected: vm.colorMode == "light", style: .filled) {
                            Task { await vm.setColorMode("light") }
                        }
                        DeskPeerChip(label: "跟随系统", selected: vm.colorMode == "system", style: .filled) {
                            Task { await vm.setColorMode("system") }
                        }
                    }
                }

                // 3. Desktop QR Login Approver
                if vm.user != nil {
                    Spacer().frame(height: 18)
                    DeskPeerSectionLabel(text: "桌面端扫码授权登录")
                    Spacer().frame(height: 8)
                    DeskPeerCard(padding: 16) {
                        HStack(alignment: .top, spacing: 9) {
                            Image(systemName: "qrcode.viewfinder")
                                .foregroundStyle(p.accent)
                                .padding(.top, 2)
                            Text("使用相机扫描桌面端登录页展示的二维码，或手动粘贴授权链接 / ID 一键批准登录。")
                                .font(.caption)
                                .foregroundStyle(p.textMuted)
                        }
                        Spacer().frame(height: 12)
                        DeskPeerButton(
                            label: "扫一扫授权登录", variant: .primary,
                            icon: "qrcode.viewfinder",
                            disabled: vm.isBusy
                        ) {
                            showQrSheet = true
                        }
                        Spacer().frame(height: 12)
                        DeskPeerFieldChrome(label: "授权链接或 ID") {
                            TextField("deskpeer://qr-approve?id=...", text: $qrInput)
                                .textInputAutocapitalization(.never)
                                .autocorrectionDisabled()
                        }
                        Spacer().frame(height: 10)
                        DeskPeerButton(
                            label: "批准桌面端登录", variant: .secondary,
                            disabled: vm.isBusy || qrInput.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                        ) {
                            let target = qrInput
                            Task {
                                await vm.approveQr(codeOrUri: target)
                                if vm.errorMessage == nil {
                                    qrInput = ""
                                }
                            }
                        }
                    }
                }

                // 4. Touch Sensitivity & Haptics
                Spacer().frame(height: 18)
                DeskPeerSectionLabel(text: "触控板与交互体验")
                Spacer().frame(height: 8)
                DeskPeerCard(padding: 16) {
                    Text(String(format: "触控板灵敏度（%.1fx）", sensitivitySlider))
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(p.textPrimary)
                    Slider(
                        value: $sensitivitySlider,
                        in: 0.5...2.5,
                        step: 0.1,
                        onEditingChanged: { editing in
                            if !editing {
                                vm.setTrackpadSensitivity(sensitivitySlider)
                            }
                        }
                    )
                    .tint(p.accent)

                    Spacer().frame(height: 8)
                    HStack(spacing: 12) {
                        VStack(alignment: .leading, spacing: 3) {
                            Text("触感振动反馈")
                                .font(.subheadline.weight(.semibold))
                                .foregroundStyle(p.textPrimary)
                            Text("拨号键盘与右键/长按交互时提供轻柔震动反馈。")
                                .font(.caption)
                                .foregroundStyle(p.textMuted)
                        }
                        Spacer()
                        Toggle("", isOn: Binding(
                            get: { vm.hapticFeedback },
                            set: { vm.setHapticFeedback($0) }
                        ))
                        .labelsHidden()
                        .tint(p.accent)
                    }
                }

                // 5. Signaling Server & RTT Ping
                Spacer().frame(height: 18)
                DeskPeerSectionLabel(text: "服务器")
                Spacer().frame(height: 8)
                DeskPeerCard(padding: 16) {
                    HStack(alignment: .top, spacing: 9) {
                        Image(systemName: "server.rack")
                            .foregroundStyle(p.accent)
                            .padding(.top, 2)
                        Text("留空使用默认服务器，或填写 HTTPS 自建地址；修改后会退出当前账号。")
                            .font(.caption)
                            .foregroundStyle(p.textMuted)
                        Spacer()
                        if let rtt = vm.signalRTTMs {
                            DeskPeerStatusPill(label: ApiClient.formatRttBadge(rttMs: rtt, edgePop: vm.signalEdgePop), tint: p.success)
                        }
                    }
                    Spacer().frame(height: 12)
                    DeskPeerFieldChrome(label: "服务器地址") {
                        TextField("留空使用默认服务器", text: $serverInput)
                            .textInputAutocapitalization(.never)
                            .keyboardType(.URL)
                            .autocorrectionDisabled()
                    }
                    Spacer().frame(height: 12)
                    HStack(spacing: 8) {
                        DeskPeerButton(label: "测速", variant: .secondary, disabled: vm.isBusy) {
                            Task { await vm.pingServer(manual: true) }
                        }
                        DeskPeerButton(
                            label: "保存", variant: .primary,
                            disabled: vm.isBusy || ApiClient.editableServerURL(serverInput) == ApiClient.editableServerURL(vm.serverURL)
                        ) {
                            Task { await vm.updateServerURL(serverInput) }
                        }
                    }
                }

                // 6. Media & P2P/TURN Transport Policy
                Spacer().frame(height: 18)
                DeskPeerSectionLabel(text: "连接方式")
                Spacer().frame(height: 8)
                DeskPeerCard(padding: 16) {
                    Text("解码方式")
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(p.textPrimary)
                    Text("默认启用硬件解码；若本机芯片对当前编码暂不支持 VideoToolbox 硬解，会自动使用软件解码。")
                        .font(.caption)
                        .foregroundStyle(p.textMuted)
                    Spacer().frame(height: 10)
                    HStack(spacing: 8) {
                        ForEach(vm.decoderModeChoices, id: \.rawValue) { mode in
                            let isDisabled = (mode == .hardware && vm.hardwareDecodeCodecs.isEmpty)
                            DeskPeerChip(
                                label: decoderModeLabel(mode),
                                selected: vm.decoderMode == mode && !isDisabled,
                                style: .filled,
                                disabled: isDisabled
                            ) {
                                vm.setDecoderMode(mode)
                            }
                        }
                    }
                    if vm.hardwareDecodeCodecs.isEmpty {
                        Spacer().frame(height: 6)
                        Text("本机未检测到可用的 VideoToolbox 硬件解码器，已置灰硬件解码并使用软件解码。")
                            .font(.caption)
                            .foregroundStyle(p.textMuted)
                    }
                }

                // 6b. Account-Scoped Custom STUN/TURN Relay
                if vm.user != nil {
                    Spacer().frame(height: 18)
                    DeskPeerSectionLabel(text: "自建 STUN / TURN 中继（跟随账号同步）")
                    Spacer().frame(height: 8)
                    CustomIceSectionView()
                }

                // 7. About & Security
                Spacer().frame(height: 18)
                DeskPeerSectionLabel(text: "关于")
                Spacer().frame(height: 8)
                DeskPeerCard(padding: 16) {
                    HStack(spacing: 12) {
                        DeskPeerMark(size: 44)
                        VStack(alignment: .leading, spacing: 3) {
                            Text("DeskPeer iOS \(versionString)")
                                .font(.subheadline.weight(.semibold))
                                .foregroundStyle(p.textPrimary)
                            Text("Ed25519 + X25519 Keychain · P2P-first")
                                .font(.caption)
                                .foregroundStyle(p.textMuted)
                        }
                    }
                    Spacer().frame(height: 14)
                    HStack(alignment: .top, spacing: 9) {
                        Image(systemName: "shield")
                            .foregroundStyle(p.accent)
                            .padding(.top, 2)
                        Text("TLS 信令 · DTLS-SRTP 媒体 · 不保存密码")
                            .font(.caption)
                            .foregroundStyle(p.textSecondary)
                        Spacer()
                    }
                    .padding(12)
                    .background(p.surfaceAlt)
                    .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
                }

                // 8. In-App Update Check
                Spacer().frame(height: 18)
                DeskPeerSectionLabel(text: "更新下载代理")
                Spacer().frame(height: 8)
                UpdateProxyCard()

                Spacer().frame(height: 18)
                DeskPeerSectionLabel(text: "应用更新")
                Spacer().frame(height: 8)
                DeskPeerCard(padding: 16) {
                    HStack(spacing: 12) {
                        ZStack {
                            RoundedRectangle(cornerRadius: 14, style: .continuous)
                                .fill(p.accentSoft)
                            Image(systemName: "arrow.down.circle")
                                .font(.system(size: 20))
                                .foregroundStyle(p.accent)
                        }
                        .frame(width: 44, height: 44)

                        VStack(alignment: .leading, spacing: 3) {
                            Text("应用更新")
                                .font(.subheadline.weight(.semibold))
                                .foregroundStyle(p.textPrimary)
                            Text(updateStatusText)
                                .font(.caption)
                                .foregroundStyle(vm.updateState.errorMessage != nil ? p.danger : p.textMuted)
                        }
                        Spacer()
                    }

                    if vm.updateState.downloading {
                        Spacer().frame(height: 12)
                        VStack(alignment: .leading, spacing: 6) {
                            ProgressView(value: vm.updateState.downloadProgress, total: 1.0)
                                .tint(p.accent)
                            Text("正在下载安装包（\(Int((vm.updateState.downloadProgress * 100).rounded()))%）")
                                .font(.caption2)
                                .foregroundStyle(p.textMuted)
                        }
                    }

                    if let guide = vm.updateState.errorGuide {
                        Spacer().frame(height: 12)
                        VStack(alignment: .leading, spacing: 6) {
                            Text(guide.summary)
                                .font(.caption)
                                .foregroundStyle(p.textSecondary)
                                .fixedSize(horizontal: false, vertical: true)
                            ForEach(Array(guide.steps.enumerated()), id: \.offset) { index, step in
                                HStack(alignment: .top, spacing: 6) {
                                    Text("\(index + 1).")
                                        .font(.caption.monospaced().weight(.semibold))
                                        .foregroundStyle(p.textMuted)
                                    Text(step)
                                        .font(.caption)
                                        .foregroundStyle(p.textPrimary)
                                        .fixedSize(horizontal: false, vertical: true)
                                }
                            }
                            if !guide.technicalDetail.isEmpty {
                                HStack {
                                    Text(L10n.t("技术详情"))
                                        .font(.caption2.weight(.semibold))
                                        .foregroundStyle(p.textMuted)
                                    Spacer()
                                    Button(L10n.t("复制")) {
                                        vm.copyUpdateErrorDetail(guide.technicalDetail)
                                    }
                                    .font(.caption2.weight(.semibold))
                                    .foregroundStyle(p.accent)
                                    .buttonStyle(.plain)
                                }
                                Text(guide.technicalDetail)
                                    .font(.caption2.monospaced())
                                    .foregroundStyle(p.textMuted)
                                    .textSelection(.enabled)
                                    .fixedSize(horizontal: false, vertical: true)
                            }
                        }
                        .padding(10)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(p.dangerSoft)
                        .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
                    }

                    Spacer().frame(height: 14)
                    if vm.updateState.downloading {
                        DeskPeerButton(label: "取消下载", variant: .secondary) {
                            vm.cancelUpdateDownload()
                        }
                    } else if let available = vm.updateState.available {
                        DeskPeerButton(
                            label: vm.updateState.downloadedFileURL != nil ? "查看更新并安装" : "查看新版本 v\(available.version)", variant: .primary,
                            icon: "arrow.down.circle"
                        ) {
                            vm.openUpdatePrompt()
                        }
                    } else if let guide = vm.updateState.errorGuide {
                        DeskPeerButton(
                            label: vm.updateState.checking ? "正在检查更新…" : L10n.t("重试"), variant: .primary,
                            icon: "arrow.clockwise",
                            loading: vm.updateState.checking,
                            disabled: vm.updateState.checking
                        ) {
                            Task { await vm.checkForUpdates() }
                        }
                        Spacer().frame(height: 8)
                        DeskPeerButton(
                            label: L10n.t("前往 GitHub 手动下载"), variant: .secondary,
                            icon: "safari"
                        ) {
                            openURL(guide.manualDownloadURL)
                        }
                    } else {
                        DeskPeerButton(
                            label: vm.updateState.checking ? "正在检查更新…" : "检查更新", variant: .primary,
                            icon: "arrow.clockwise",
                            loading: vm.updateState.checking,
                            disabled: vm.updateState.checking
                        ) {
                            Task { await vm.checkForUpdates() }
                        }
                    }
                }
                .sheet(isPresented: $vm.showUpdatePrompt) {
                    if let release = vm.updateState.available {
                        UpdatePromptSheet(release: release)
                            .environmentObject(vm)
                            .environment(\.deskPeerPalette, p)
                            .presentationDetents([.medium, .large])
                            .presentationDragIndicator(.visible)
                            .interactiveDismissDisabled(vm.updateState.downloading)
                    }
                }

                if vm.user != nil {
                    Spacer().frame(height: 18)
                    DeskPeerButton(label: "退出登录", variant: .secondary, icon: "rectangle.portrait.and.arrow.right") {
                        Task {
                            await vm.signOut()
                            onSignedOut?()
                        }
                    }
                }

                Spacer().frame(height: 36)
            }
            .padding(.horizontal, 20)
        }
        .background(p.bg.ignoresSafeArea())
        .onAppear {
            serverInput = ApiClient.editableServerURL(vm.serverURL)
            sensitivitySlider = vm.trackpadSensitivity
            Task {
                if vm.user != nil {
                    await vm.refreshCustomIce()
                }
                await vm.refreshTurnNodes(force: false)
            }
        }
        .onChange(of: vm.serverURL) { newValue in
            serverInput = ApiClient.editableServerURL(newValue)
        }
        .sheet(isPresented: $showQrSheet) {
            QrScannerSheet { payload in
                Task { await vm.approveQr(codeOrUri: payload) }
            }
            .environment(\.deskPeerPalette, p)
        }
        .sheet(isPresented: $showChangePassword) {
            ChangePasswordSheet()
                .environmentObject(vm)
                .environment(\.deskPeerPalette, p)
        }
    }

    private var updateStatusText: String {
        if let err = vm.updateState.errorMessage, !err.isEmpty {
            return err
        }
        if vm.updateState.downloading {
            return "正在下载新版本安装包…"
        }
        if vm.updateState.downloadedFileURL != nil, let available = vm.updateState.available {
            return "v\(available.version) 已下载，点击打开安装"
        }
        if let available = vm.updateState.available {
            return "发现新版本 v\(available.version)"
        }
        if vm.updateState.checked {
            return "当前已是最新版本（v\(vm.currentAppVersion)）"
        }
        return "当前版本 v\(vm.currentAppVersion)"
    }

    private func roleLabel(_ role: String?) -> String {
        switch role?.lowercased() {
        case "admin": return "管理员"
        case "user": return "用户"
        case "guest": return "访客"
        default: return "DeskPeer"
        }
    }
}

private func decoderModeLabel(_ mode: DecoderMode) -> String {
    switch mode {
    case .auto: return "自动"
    case .hardware: return "硬件"
    case .software: return "软件"
    }
}
