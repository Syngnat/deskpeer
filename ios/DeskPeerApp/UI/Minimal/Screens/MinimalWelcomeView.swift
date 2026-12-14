import DeskPeerCore
import SwiftUI

struct MinimalWelcomeView: View {
    @EnvironmentObject private var vm: AppViewModel
    @Environment(\.deskPeerPalette) private var p
    let onOpenAssist: () -> Void

    @State private var modeIndex = 0 // 0=Login, 1=Register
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

    private var serverHostDisplay: String {
        if ApiClient.isDefaultServerURL(vm.serverURL) {
            return L10n.t("默认服务器")
        }
        let trimmed = vm.serverURL
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .replacingOccurrences(of: "https://", with: "")
            .replacingOccurrences(of: "http://", with: "")
        return trimmed.split(separator: "/").first.map(String.init) ?? vm.serverURL
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                HStack(spacing: 8) {
                    DeskPeerMark(size: 30)
                    Text("DeskPeer")
                        .font(.system(size: 17, weight: .bold))
                        .foregroundStyle(p.textPrimary)
                    Text("Minimal")
                        .font(.system(size: 12, weight: .bold))
                        .foregroundStyle(p.accent)
                        .padding(.horizontal, 7)
                        .padding(.vertical, 2)
                        .background(p.accentSoft, in: Capsule())
                        .overlay(Capsule().stroke(p.accentBorder, lineWidth: 1))
                    Spacer(minLength: 0)
                    Button {
                        serverInput = ApiClient.editableServerURL(vm.serverURL)
                        Task { await vm.pingServer(manual: true) }
                        showServerSheet = true
                    } label: {
                        HStack(spacing: 5) {
                            Circle()
                                .fill(vm.signalRTTMs != nil ? p.success : p.warning)
                                .frame(width: 6, height: 6)
                            Text(serverHostDisplay)
                                .font(.system(size: 12, weight: .medium))
                                .foregroundStyle(p.textSecondary)
                                .lineLimit(1)
                        }
                        .padding(.horizontal, 11)
                        .frame(minHeight: 30)
                        .background(p.surface, in: Capsule())
                        .overlay(Capsule().stroke(p.border, lineWidth: 1))
                    }
                    .buttonStyle(.plain)
                }
                .padding(.top, 10)

                Text(L10n.t("登录 DeskPeer"))
                    .font(.system(size: 26, weight: .bold))
                    .foregroundStyle(p.textPrimary)
                    .padding(.top, 28)
                Text(L10n.t("登录后自动同步你的电脑，或直接使用 9 位远控码协助他人。"))
                    .font(.system(size: 12))
                    .foregroundStyle(p.textMuted)
                    .padding(.top, 5)

                DeskPeerCard(padding: 18, radius: 16) {
                    HStack(spacing: 6) {
                        DeskPeerChip(label: L10n.t("登录"), selected: modeIndex == 0) {
                            modeIndex = 0
                            localError = nil
                        }
                        DeskPeerChip(label: L10n.t("注册账号"), selected: modeIndex == 1) {
                            modeIndex = 1
                            localError = nil
                        }
                    }

                    DeskPeerFieldChrome(focused: focusedField == .email) {
                        TextField(L10n.t("邮箱"), text: $email)
                            .textInputAutocapitalization(.never)
                            .keyboardType(.emailAddress)
                            .autocorrectionDisabled()
                            .focused($focusedField, equals: .email)
                            .onChange(of: email) { _ in localError = nil }
                    }
                    .padding(.top, 14)

                    DeskPeerFieldChrome(focused: focusedField == .password) {
                        HStack(spacing: 8) {
                            Group {
                                if showPassword {
                                    TextField(L10n.t("密码"), text: $password)
                                        .textInputAutocapitalization(.never)
                                        .autocorrectionDisabled()
                                } else {
                                    SecureField(L10n.t("密码"), text: $password)
                                }
                            }
                            .focused($focusedField, equals: .password)
                            .onChange(of: password) { _ in localError = nil }
                            Button {
                                showPassword.toggle()
                            } label: {
                                Image(systemName: showPassword ? "eye.slash" : "eye")
                                    .foregroundStyle(p.textMuted)
                            }
                            .buttonStyle(.plain)
                        }
                    }
                    .padding(.top, 10)

                    if modeIndex == 0 {
                        HStack {
                            Spacer()
                            Button {
                                showForgotPassword = true
                            } label: {
                                Text(L10n.t("忘记密码？"))
                                    .font(.system(size: 12, weight: .medium))
                                    .foregroundStyle(p.accent)
                            }
                            .buttonStyle(.plain)
                            .disabled(vm.isBusy)
                        }
                        .padding(.top, 8)
                    }

                    if modeIndex == 1 {
                        Text(L10n.t("密码至少 6 个字符，不能包含空格。"))
                            .font(.system(size: 12))
                            .foregroundStyle(p.textMuted)
                            .padding(.top, 6)
                        DeskPeerFieldChrome(focused: focusedField == .confirm) {
                            SecureField(L10n.t("确认密码"), text: $confirm)
                                .focused($focusedField, equals: .confirm)
                                .onChange(of: confirm) { _ in localError = nil }
                        }
                        .padding(.top, 10)
                        if vm.registerCodeRequired {
                            RegistrationCodeFieldRow(code: $verifyCode, showLabel: false) {
                                sendRegisterCode()
                            }
                            .onChange(of: verifyCode) { _ in localError = nil }
                            .padding(.top, 10)
                        }
                    }

                    if let err = localError ?? vm.errorMessage, !err.isEmpty {
                        Text(err)
                            .font(.system(size: 12, weight: .medium))
                            .foregroundStyle(p.danger)
                            .padding(.top, 10)
                    }

                    DeskPeerButton(
                        label: modeIndex == 0 ? L10n.t("登录") : L10n.t("创建账号"),
                        loading: vm.isBusy,
                        disabled: vm.isBusy,
                        fullWidth: true
                    ) {
                        submit()
                    }
                    .padding(.top, 16)
                }
                .padding(.top, 18)

                DeskPeerCard(padding: 16, radius: 16) {
                    HStack(spacing: 10) {
                        VStack(alignment: .leading, spacing: 3) {
                            Text(L10n.t("有远控码？"))
                                .font(.system(size: 15, weight: .semibold))
                                .foregroundStyle(p.textPrimary)
                            Text(L10n.t("无需账号也能连接，电脑端仍需确认。"))
                                .font(.system(size: 12))
                                .foregroundStyle(p.textSecondary)
                        }
                        Spacer(minLength: 0)
                        Image(systemName: "arrow.right")
                            .font(.system(size: 16, weight: .semibold))
                            .foregroundStyle(p.accent)
                    }
                }
                .padding(.top, 12)
                .onTapGesture(perform: onOpenAssist)

                Text("DeskPeer v\(vm.currentAppVersion) · Minimal")
                    .font(.system(size: 12))
                    .foregroundStyle(p.textMuted)
                    .frame(maxWidth: .infinity)
                    .padding(.top, 22)
            }
            .padding(.horizontal, 20)
            .padding(.bottom, 26)
        }
        .background(p.bg.ignoresSafeArea())
        .onAppear {
            if email.isEmpty { email = vm.lastEmail }
        }
        .sheet(isPresented: $showServerSheet) {
            serverSheet
                .presentationDetents([.medium])
        }
        .sheet(isPresented: $showForgotPassword) {
            ForgotPasswordSheet(initialEmail: email.trimmingCharacters(in: .whitespacesAndNewlines))
                .environmentObject(vm)
                .environment(\.deskPeerPalette, p)
        }
    }

    private var serverSheet: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(L10n.t("信令服务器地址"))
                .font(.system(size: 18, weight: .bold))
                .foregroundStyle(p.textPrimary)
            Text(L10n.t("留空使用默认官方节点，或填写你的自建 HTTPS 端点。"))
                .font(.system(size: 12))
                .foregroundStyle(p.textSecondary)
            DeskPeerFieldChrome(focused: true) {
                TextField("https://signal.example.com:8443", text: $serverInput)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
            }
            HStack(spacing: 8) {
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
            Spacer(minLength: 0)
        }
        .padding(20)
        .background(p.bg.ignoresSafeArea())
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
}
