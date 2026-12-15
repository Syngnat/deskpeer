import DeskPeerCore
import SwiftUI

struct N4SettingsView: View {
    @EnvironmentObject private var vm: AppViewModel
    @Environment(\.n4Palette) private var n4
    @Environment(\.deskPeerPalette) private var p
    @Environment(\.deskPeerThemeStyle) private var themeStyle
    let onOpenSignIn: () -> Void
    let onSignedOut: () -> Void

    @State private var serverInput = ""
    @State private var qrInput = ""
    @State private var activeSheet: ActiveSheet?
    @FocusState private var focusedField: Field?

    private enum Field { case qr, server }

    private enum ActiveSheet: Identifiable {
        case qr
        case changePassword
        case update(AppReleaseInfo)

        var id: String {
            switch self {
            case .qr: return "qr"
            case .changePassword: return "changePassword"
            case .update(let rel): return "update-\(rel.version)"
            }
        }
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: N4TokensGen.spaceS3) {
                Text(L10n.t("我的与设置"))
                    .font(.system(size: N4TokensGen.textLg, weight: .bold))
                    .foregroundStyle(n4.textPrimary)

                accountCard
                appearanceCard
                N4LanguageSection()
                controlsCard
                networkAndUpdatesGroup
            }
            .padding(.horizontal, N4TokensGen.spaceS4)
            .padding(.vertical, N4TokensGen.spaceS3)
        }
        .background(n4.canvasBg.ignoresSafeArea())
        .onAppear {
            serverInput = ApiClient.editableServerURL(vm.serverURL)
            syncUpdatePromptSheet(vm.showUpdatePrompt)
            Task {
                if vm.user != nil {
                    await vm.refreshCustomIce()
                }
                await vm.refreshTurnNodes(force: false)
            }
        }
        .onChange(of: vm.showUpdatePrompt) { show in
            syncUpdatePromptSheet(show)
        }
        .sheet(item: $activeSheet) { sheet in
            switch sheet {
            case .qr:
                QrScannerSheet { payload in
                    Task { await vm.approveQr(codeOrUri: payload) }
                }
                .environment(\.deskPeerPalette, p)
                .environment(\.deskPeerThemeStyle, themeStyle)
            case .changePassword:
                ChangePasswordSheet()
                    .environmentObject(vm)
                    .environment(\.deskPeerPalette, p)
                    .environment(\.deskPeerThemeStyle, themeStyle)
            case .update(let release):
                UpdatePromptSheet(release: release)
                    .environmentObject(vm)
                    .environment(\.deskPeerPalette, p)
                    .environment(\.deskPeerThemeStyle, themeStyle)
                    .onDisappear {
                        if vm.showUpdatePrompt {
                            vm.showUpdatePrompt = false
                        }
                    }
            }
        }
    }

    private func syncUpdatePromptSheet(_ show: Bool) {
        if show, let release = vm.updateState.available {
            activeSheet = .update(release)
        } else if !show, case .update = activeSheet {
            activeSheet = nil
        }
    }

    private var accountCard: some View {
        DeskPeerCard(variant: .hero, padding: N4TokensGen.spaceS4) {
            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Text(vm.user?.email ?? L10n.t("访客会话"))
                        .font(.system(size: N4TokensGen.textBase, weight: .semibold))
                        .foregroundStyle(n4.textPrimary)
                        .lineLimit(1)
                    Text("DeskPeer iOS v\(vm.currentAppVersion)")
                        .font(.system(size: N4TokensGen.textXs))
                        .foregroundStyle(n4.textMuted)
                }
                Spacer()
                DeskPeerStatusPill(
                    label: vm.user != nil ? L10n.t("已登录") : L10n.t("未登录"),
                    showDot: false,
                    foreground: vm.user != nil ? n4.success : n4.textMuted,
                    background: vm.user != nil ? n4.successSoft : n4.grooveStart
                )
            }
            if vm.user == nil {
                Spacer().frame(height: N4TokensGen.spaceS3)
                DeskPeerButton(label: L10n.t("登录 / 注册账号"), action: onOpenSignIn)
            } else {
                Spacer().frame(height: N4TokensGen.spaceS3)
                DeskPeerButton(label: L10n.t("修改密码"), variant: .secondary, icon: "key.horizontal") {
                    activeSheet = .changePassword
                }
            }
        }
    }

    private var appearanceCard: some View {
        DeskPeerCard(padding: N4TokensGen.spaceS4) {
            DeskPeerSectionLabel(text: L10n.t("主题与外观模式（账号同步）"))
            let presets = ["n4", "12t", "minimal"]
            DeskPeerSegmented(
                items: [L10n.t("N4 瓷感"), "12T", L10n.t("极简")]
                    .map { DeskPeerSegmentItem($0) },
                selected: presets.firstIndex(of: vm.themePreset.lowercased()) ?? 1
            ) { idx in
                guard presets.indices.contains(idx) else { return }
                Task { await vm.setThemePreset(presets[idx]) }
            }
            Spacer().frame(height: N4TokensGen.spaceS2)
            let modes = ["light", "dark", "system"]
            DeskPeerSegmented(
                items: [L10n.t("浅色"), L10n.t("深色"), L10n.t("跟随系统")]
                    .map { DeskPeerSegmentItem($0) },
                selected: modes.firstIndex(of: vm.colorMode.lowercased()) ?? 0
            ) { idx in
                guard modes.indices.contains(idx) else { return }
                Task { await vm.setColorMode(modes[idx]) }
            }
        }
    }

    private var controlsCard: some View {
        DeskPeerCard(padding: N4TokensGen.spaceS4) {
            DeskPeerSectionLabel(text: L10n.t("控制与画质默认项"))
            pointerModeSection
            sensitivitySection
            decoderAndHapticsSection
        }
    }

    private var pointerModeSection: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(L10n.t("默认指针模式"))
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(n4.textSecondary)
            DeskPeerSegmented(
                items: [L10n.t("虚拟鼠标"), L10n.t("直接触控")]
                    .map { DeskPeerSegmentItem($0) },
                selected: vm.defaultPointerMode == "virtual_mouse" ? 0 : 1
            ) { idx in
                vm.setDefaultPointerMode(idx == 0 ? "virtual_mouse" : "direct_touch")
            }
        }
    }

    private var sensitivitySection: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text(L10n.t("触控板灵敏度"))
                    .font(.system(size: N4TokensGen.textSm, weight: .medium))
                    .foregroundStyle(n4.textPrimary)
                Spacer()
                Text(String(format: "%.1fx", vm.trackpadSensitivity))
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold, design: .monospaced))
                    .foregroundStyle(n4.textSecondary)
            }
            DeskPeerSlider(
                value: Binding(get: { vm.trackpadSensitivity }, set: { vm.setTrackpadSensitivity($0) }),
                range: 0.5...2.5,
                midValue: 1.0
            )
            GeometryReader { geo in
                let pad: CGFloat = 12
                let trackW = max(geo.size.width - pad * 2, 1)
                let midX = pad + trackW * 0.25
                ZStack(alignment: .leading) {
                    HStack {
                        Text("0.5x")
                        Spacer()
                        Text("2.5x")
                    }
                    Text("1.0x")
                        .fontWeight(.semibold)
                        .foregroundStyle(n4.textSecondary)
                        .position(x: midX, y: 8)
                }
            }
            .frame(height: 16)
            .font(.system(size: N4TokensGen.textXs, design: .monospaced))
            .foregroundStyle(n4.textMuted)
        }
        .padding(.top, N4TokensGen.spaceS3)
    }

    private var decoderAndHapticsSection: some View {
        let decoderModes = vm.decoderModeChoices
        let disabledDecoderIndices: Set<Int> = vm.hardwareDecodeCodecs.isEmpty ? [0] : []
        let effectiveDecoderMode: DecoderMode = (vm.decoderMode == .software || vm.hardwareDecodeCodecs.isEmpty) ? .software : .hardware
        return VStack(alignment: .leading, spacing: 0) {
            Text(L10n.t("解码方式"))
                .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                .foregroundStyle(n4.textPrimary)
            Text(L10n.t("默认启用硬件解码；对于本机芯片暂不支持硬解的编码格式将自动使用软件解码。"))
                .font(.system(size: N4TokensGen.textXs))
                .foregroundStyle(n4.textMuted)
            Spacer().frame(height: N4TokensGen.spaceS2)
            DeskPeerSegmented(
                items: decoderModes.map(decoderModeLabel).map { DeskPeerSegmentItem($0) },
                selected: decoderModes.firstIndex(of: effectiveDecoderMode) ?? 0,
                disabledIndices: disabledDecoderIndices
            ) { idx in
                guard decoderModes.indices.contains(idx) else { return }
                vm.setDecoderMode(decoderModes[idx])
            }
            if vm.hardwareDecodeCodecs.isEmpty {
                Text(L10n.t("本机未检测到可用的 VideoToolbox 硬件解码器，当前使用软件解码。"))
                    .font(.system(size: N4TokensGen.textXs))
                    .foregroundStyle(n4.textMuted)
            }
            Spacer().frame(height: N4TokensGen.spaceS2)
            DeskPeerToggleRow(
                isOn: Binding(get: { vm.hapticFeedback }, set: { vm.setHapticFeedback($0) }),
                title: L10n.t("触感振动反馈"),
                variant: .plain,
                accessibilityValueText: vm.hapticFeedback ? L10n.t("开") : L10n.t("关")
            )
        }
        .padding(.top, N4TokensGen.spaceS3)
    }

    @ViewBuilder
    private var networkAndUpdatesGroup: some View {
        Group {
            if vm.user != nil {
                N4CustomIceSection()
                qrApprovalCard
            }
            N4UpdateProxyCard()
            serverAndUpdatesCard
            if vm.user != nil {
                DeskPeerButton(label: L10n.t("退出登录"), variant: .danger, icon: "rectangle.portrait.and.arrow.right") {
                    Task {
                        await vm.signOut()
                        onSignedOut()
                    }
                }
            }
        }
    }

    private var qrApprovalCard: some View {
        DeskPeerCard(padding: N4TokensGen.spaceS4) {
            DeskPeerSectionLabel(text: L10n.t("桌面端扫码授权登录"))
            DeskPeerButton(label: L10n.t("扫一扫授权登录"), icon: "qrcode.viewfinder", disabled: vm.isBusy) {
                activeSheet = .qr
            }
            Spacer().frame(height: N4TokensGen.spaceS2)
            DeskPeerFieldChrome(label: L10n.t("或粘贴授权链接 / ID"), focused: focusedField == .qr) {
                TextField("deskpeer://qr-approve?id=…", text: $qrInput)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .focused($focusedField, equals: .qr)
            }
            Spacer().frame(height: N4TokensGen.spaceS2)
            DeskPeerButton(label: L10n.t("批准桌面端登录"), variant: .secondary, disabled: vm.isBusy || qrInput.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty) {
                let payload = qrInput
                Task {
                    await vm.approveQr(codeOrUri: payload)
                    if vm.errorMessage == nil {
                        qrInput = ""
                    }
                }
            }
        }
    }

    private var serverAndUpdatesCard: some View {
        let clampedProgress = UpdateMirrorPolicy.clampedProgress(vm.updateState.downloadProgress)
        let progressPercent = UpdateMirrorPolicy.progressPercent(vm.updateState.downloadProgress)
        return DeskPeerCard(padding: N4TokensGen.spaceS4) {
            DeskPeerSectionLabel(text: L10n.t("信令服务器与更新"))
            DeskPeerFieldChrome(label: L10n.t("服务器地址"), focused: focusedField == .server) {
                TextField(L10n.t("默认官方节点"), text: $serverInput)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .focused($focusedField, equals: .server)
            }
            Spacer().frame(height: N4TokensGen.spaceS2)
            HStack(spacing: N4TokensGen.spaceS2) {
                DeskPeerButton(label: L10n.t("测速"), variant: .secondary) {
                    Task { await vm.pingServer(manual: true) }
                }
                DeskPeerButton(label: L10n.t("保存")) {
                    Task { await vm.updateServerURL(serverInput) }
                }
            }
            Spacer().frame(height: N4TokensGen.spaceS3)
            if vm.updateState.downloading {
                VStack(alignment: .leading, spacing: 6) {
                    HStack {
                        Text(L10n.t("正在下载安装包…"))
                            .font(.system(size: N4TokensGen.textXs))
                            .foregroundStyle(n4.textSecondary)
                        Spacer()
                        Text("\(progressPercent)%")
                            .font(.system(size: N4TokensGen.textXs, weight: .semibold, design: .monospaced))
                            .foregroundStyle(n4.focusRing)
                    }
                    ProgressView(value: clampedProgress, total: 1.0)
                        .tint(n4.focusRing)
                }
                Spacer().frame(height: N4TokensGen.spaceS2)
            }
            if vm.updateState.available != nil || vm.updateState.errorGuide == nil {
                DeskPeerButton(
                    label: vm.updateState.available != nil ? L10n.t("查看新版本并安装") : (vm.updateState.checking ? L10n.t("检查更新中…") : L10n.t("检查更新")),
                    variant: .secondary,
                    icon: "arrow.down.circle",
                    disabled: vm.updateState.checking
                ) {
                    if vm.updateState.available != nil {
                        vm.openUpdatePrompt()
                    } else {
                        Task { await vm.checkForUpdates() }
                    }
                }
            }
            if let guide = vm.updateState.errorGuide {
                Spacer().frame(height: N4TokensGen.spaceS2)
                N4UpdateErrorCard(
                    guide: guide,
                    retrying: vm.updateState.checking || vm.updateState.downloading,
                    onRetry: {
                        if vm.updateState.available != nil {
                            Task { await vm.downloadAndInstallUpdate() }
                        } else {
                            Task { await vm.checkForUpdates() }
                        }
                    },
                    onCopyDetail: { vm.copyUpdateErrorDetail($0) }
                )
            }
        }
    }
}

private func decoderModeLabel(_ mode: DecoderMode) -> String {
    switch mode {
    case .auto: return L10n.t("自动")
    case .hardware: return L10n.t("硬件")
    case .software: return L10n.t("软件")
    }
}
