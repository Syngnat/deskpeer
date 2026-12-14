import DeskPeerCore
import SwiftUI

struct N4WelcomeView: View {
    @EnvironmentObject private var vm: AppViewModel
    @Environment(\.n4Palette) private var n4
    @Environment(\.accessibilityReduceMotion) private var reducedMotion
    let onOpenGuest: () -> Void

    @State private var modeIndex = 0 // 0=Login, 1=Register (top-anchored per L-022)
    @State private var email = ""
    @State private var password = ""
    @State private var confirm = ""
    @State private var verifyCode = ""
    @State private var showPassword = false
    @State private var localError: String?
    @State private var showServerSheet = false
    @State private var showForgotPassword = false
    @State private var serverInput = ""
    @FocusState private var focusedField: Field?

    private enum Field { case email, password, confirm }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: N4TokensGen.spaceS4) {
                HStack {
                    HStack(spacing: N4TokensGen.spaceS3) {
                        N4BrandMark(size: 38)
                        VStack(alignment: .leading, spacing: 2) {
                            Text("DeskPeer")
                                .font(.system(size: N4TokensGen.textLg, weight: .bold))
                                .foregroundStyle(n4.textPrimary)
                            Text(L10n.t("自托管 · P2P 加密"))
                                .font(.system(size: N4TokensGen.textXs))
                                .foregroundStyle(n4.textMuted)
                        }
                    }
                    Spacer()
                    let rttLabel = vm.signalRTTMs.map { ApiClient.formatRttBadge(rttMs: $0, edgePop: vm.signalEdgePop) } ?? L10n.t("未连接")
                    Button {
                        serverInput = ApiClient.editableServerURL(vm.serverURL)
                        showServerSheet = true
                    } label: {
                        DeskPeerStatusPill(
                            label: rttLabel,
                            showDot: true,
                            foreground: vm.signalRTTMs != nil ? n4.success : n4.textMuted,
                            background: vm.signalRTTMs != nil ? n4.successSoft : n4.grooveStart,
                            dotColor: vm.signalRTTMs != nil ? n4.successIndicator : n4.textMuted
                        )
                    }
                    .buttonStyle(.plain)
                }

                // Top-anchored auth card (L-022)
                DeskPeerCard(variant: .hero, padding: N4TokensGen.spaceS5) {
                    Text(modeIndex == 0 ? L10n.t("欢迎回来") : L10n.t("创建账号"))
                        .font(.system(size: N4TokensGen.textXl, weight: .bold))
                        .foregroundStyle(n4.textPrimary)
                    Spacer().frame(height: 4)
                    Text(L10n.t("登录后管理你的受控电脑，或直接使用远控码协助他人。"))
                        .font(.system(size: N4TokensGen.textSm))
                        .foregroundStyle(n4.textSecondary)
                    Spacer().frame(height: N4TokensGen.spaceS4)

                    DeskPeerSegmented(
                        items: [L10n.t("登录"), L10n.t("注册账号")].map { DeskPeerSegmentItem($0) },
                        selected: modeIndex
                    ) { idx in
                        withAnimation(N4Motion.soft(reduced: reducedMotion)) {
                            modeIndex = idx
                            localError = nil
                        }
                    }
                    Spacer().frame(height: N4TokensGen.spaceS4)

                    VStack(spacing: N4TokensGen.spaceS3) {
                        DeskPeerFieldChrome(label: L10n.t("邮箱"), focused: focusedField == .email) {
                            TextField("name@example.com", text: $email)
                                .textInputAutocapitalization(.never)
                                .keyboardType(.emailAddress)
                                .autocorrectionDisabled()
                                .focused($focusedField, equals: .email)
                        }

                        DeskPeerFieldChrome(label: L10n.t("密码"), focused: focusedField == .password) {
                            HStack {
                                if showPassword {
                                    TextField(L10n.t("至少 6 位，不含空格"), text: $password)
                                        .textInputAutocapitalization(.never)
                                        .autocorrectionDisabled()
                                        .focused($focusedField, equals: .password)
                                } else {
                                    SecureField(L10n.t("至少 6 位，不含空格"), text: $password)
                                        .focused($focusedField, equals: .password)
                                }
                                Button {
                                    showPassword.toggle()
                                } label: {
                                    Image(systemName: showPassword ? "eye.slash" : "eye")
                                        .foregroundStyle(n4.textMuted)
                                }
                                .buttonStyle(.plain)
                            }
                        }

                        if modeIndex == 0 {
                            HStack {
                                Spacer()
                                Button {
                                    showForgotPassword = true
                                } label: {
                                    Text(L10n.t("忘记密码？"))
                                        .font(.system(size: N4TokensGen.textXs, weight: .medium))
                                        .foregroundStyle(n4.focusRing)
                                }
                                .buttonStyle(.plain)
                                .disabled(vm.isBusy)
                            }
                        }

                        if modeIndex == 1 {
                            DeskPeerFieldChrome(label: L10n.t("确认密码"), focused: focusedField == .confirm) {
                                SecureField(L10n.t("再次输入密码"), text: $confirm)
                                    .focused($focusedField, equals: .confirm)
                            }
                            .transition(.move(edge: .top).combined(with: .opacity))
                            if vm.registerCodeRequired {
                                RegistrationCodeFieldRow(code: $verifyCode) {
                                    sendRegisterCode()
                                }
                                .transition(.move(edge: .top).combined(with: .opacity))
                            }
                        }
                    }
                    .animation(N4Motion.soft(reduced: reducedMotion), value: modeIndex)

                    if let err = localError ?? vm.errorMessage, !err.isEmpty {
                        Spacer().frame(height: N4TokensGen.spaceS2)
                        Text(err)
                            .font(.system(size: N4TokensGen.textXs, weight: .medium))
                            .foregroundStyle(n4.danger)
                    }

                    Spacer().frame(height: N4TokensGen.spaceS4)
                    DeskPeerButton(
                        label: modeIndex == 0 ? L10n.t("登录") : L10n.t("创建账号"),
                        icon: "arrow.right",
                        loading: vm.isBusy
                    ) {
                        submit()
                    }
                }

                DeskPeerCard(padding: N4TokensGen.spaceS4) {
                    Text(L10n.t("已有远控码？"))
                        .font(.system(size: N4TokensGen.textMd, weight: .semibold))
                        .foregroundStyle(n4.textPrimary)
                    Spacer().frame(height: 4)
                    Text(L10n.t("无需账号即可通过 9 位远控码或固定设备码发起远程协助。"))
                        .font(.system(size: N4TokensGen.textSm))
                        .foregroundStyle(n4.textSecondary)
                    Spacer().frame(height: N4TokensGen.spaceS3)
                    DeskPeerButton(label: L10n.t("使用远控码连接"), variant: .secondary, icon: "qrcode.viewfinder", action: onOpenGuest)
                }
            }
            .padding(.horizontal, N4TokensGen.spaceS4)
            .padding(.vertical, N4TokensGen.spaceS3)
        }
        .background(n4.canvasBg.ignoresSafeArea())
        .onAppear {
            if email.isEmpty { email = vm.lastEmail }
        }
        .sheet(isPresented: $showServerSheet) {
            serverConfigSheet
                .presentationDetents([.medium])
        }
        .sheet(isPresented: $showForgotPassword) {
            ForgotPasswordSheet(initialEmail: email.trimmingCharacters(in: .whitespacesAndNewlines))
                .environmentObject(vm)
        }
    }

    private func sendRegisterCode() {
        let trimmed = email.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed.contains("@"), trimmed.contains(".") else {
            localError = L10n.t("请输入有效的邮箱地址。")
            return
        }
        localError = nil
        Task { await vm.sendRegistrationCode(email: trimmed) }
    }

    private func submit() {
        let trimmed = email.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed.contains("@"), trimmed.contains(".") else {
            localError = L10n.t("请输入有效的邮箱地址。")
            return
        }
        guard !password.isEmpty else {
            localError = L10n.t("请输入密码。")
            return
        }
        if modeIndex == 1 {
            if password.contains(where: { $0.isWhitespace }) {
                localError = L10n.t("密码不能包含空格。")
                return
            }
            if password.count < 6 {
                localError = L10n.t("密码至少需要 6 个字符。")
                return
            }
            if confirm != password {
                localError = L10n.t("两次输入的密码不一致。")
                return
            }
            if vm.registerCodeRequired && verifyCode.count != 6 {
                localError = L10n.t("请输入完整的 6 位数字验证码。")
                return
            }
        }
        localError = nil
        let code = (modeIndex == 1 && vm.registerCodeRequired) ? verifyCode : ""
        Task { await vm.signIn(email: trimmed, password: password, isRegister: modeIndex == 1, code: code) }
    }

    private var serverConfigSheet: some View {
        VStack(alignment: .leading, spacing: N4TokensGen.spaceS3) {
            Text(L10n.t("信令服务器地址"))
                .font(.system(size: N4TokensGen.textLg, weight: .bold))
                .foregroundStyle(n4.textPrimary)
            Text(L10n.t("留空使用默认官方节点，或填写你的自建 HTTPS 端点。"))
                .font(.system(size: N4TokensGen.textSm))
                .foregroundStyle(n4.textSecondary)
            DeskPeerFieldChrome(label: L10n.t("服务器地址"), focused: true) {
                TextField("https://signal.example.com:8443", text: $serverInput)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
            }
            HStack(spacing: N4TokensGen.spaceS2) {
                DeskPeerButton(label: L10n.t("测速"), variant: .secondary) {
                    Task { await vm.pingServer(manual: true) }
                }
                DeskPeerButton(label: L10n.t("保存")) {
                    Task {
                        await vm.updateServerURL(serverInput)
                        showServerSheet = false
                    }
                }
            }
            Spacer()
        }
        .padding(N4TokensGen.spaceS5)
        .background(n4.canvasBg.ignoresSafeArea())
    }
}
