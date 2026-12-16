import DeskPeerCore
import SwiftUI

struct WelcomeView: View {
    @Environment(\.deskPeerPalette) private var p
    @EnvironmentObject private var vm: AppViewModel

    var onOpenGuest: (() -> Void)? = nil

    @State private var isRegister = false
    @State private var email = ""
    @State private var password = ""
    @State private var confirmPassword = ""
    @State private var verifyCode = ""
    @State private var showPassword = false
    @State private var emailError: String?
    @State private var passwordError: String?
    @State private var confirmError: String?
    @State private var codeError: String?
    @State private var showServerSheet = false
    @State private var showGuestSheet = false
    @State private var showForgotPassword = false
    @State private var serverInput = ""

    private var serverHostDisplay: String {
        if ApiClient.isDefaultServerURL(vm.serverURL) {
            return "默认服务器"
        }
        let trimmed = vm.serverURL.trimmingCharacters(in: .whitespacesAndNewlines).replacingOccurrences(of: "https://", with: "").replacingOccurrences(of: "http://", with: "")
        return trimmed.split(separator: "/").first.map(String.init) ?? vm.serverURL
    }

    var body: some View {
        ScrollView {
            // Grouped into <= 8-child blocks for iOS 16 TupleView stack safety (L-166, L-169).
            VStack(alignment: .leading, spacing: 0) {
                Group {
                    // Header: BrandLockup + compact ServerSelector pill
                HStack(spacing: 10) {
                    BrandLockup(compact: false)
                    Spacer()
                    Button {
                        serverInput = ApiClient.editableServerURL(vm.serverURL)
                        Task { await vm.pingServer(manual: true) }
                        showServerSheet = true
                    } label: {
                        HStack(spacing: 6) {
                            Circle()
                                .fill(vm.signalRTTMs != nil ? p.success : p.warning)
                                .frame(width: 6, height: 6)
                            Text(
                                vm.signalRTTMs.map { rtt in
                                    vm.signalEdgePop.map { "\(serverHostDisplay) · \(rtt)ms · \($0)" } ?? "\(serverHostDisplay) · \(rtt)ms"
                                } ?? "服务器"
                            )
                                .font(.caption.weight(.medium))
                                .foregroundStyle(p.textSecondary)
                                .lineLimit(1)
                                .truncationMode(.middle)
                            Image(systemName: "pencil")
                                .font(.caption2)
                                .foregroundStyle(p.textMuted)
                        }
                        .padding(.horizontal, 12)
                        .frame(minHeight: 40)
                        .frame(maxWidth: 195)
                        .background(p.surface)
                        .clipShape(Capsule())
                        .overlay(Capsule().stroke(p.border, lineWidth: 1))
                    }
                    .buttonStyle(.plain)
                }
                .padding(.top, 8)

                Spacer().frame(height: 20)
                DeskPeerStatusPill(label: "自托管 · P2P 加密", tint: p.accent)
                Spacer().frame(height: 10)
                Text("欢迎回来")
                    .font(.system(size: 26, weight: .semibold))
                    .foregroundStyle(p.textPrimary)
                Spacer().frame(height: 6)
                Text("登录后管理你的电脑，或使用远控码临时连接。")
                    .font(.subheadline)
                    .foregroundStyle(p.textSecondary)
                }

                Group {
                    Spacer().frame(height: 18)

                    // Auth Card
                DeskPeerCard(padding: 18) {
                    HStack(spacing: 0) {
                        authModeTab(title: "登录", selected: !isRegister) {
                            isRegister = false
                            clearErrors()
                        }
                        authModeTab(title: "创建账号", selected: isRegister) {
                            isRegister = true
                            clearErrors()
                        }
                    }
                    .padding(4)
                    .background(p.surfaceAlt)
                    .clipShape(RoundedRectangle(cornerRadius: 15, style: .continuous))
                    .overlay(RoundedRectangle(cornerRadius: 15, style: .continuous).stroke(p.border, lineWidth: 1))

                    Spacer().frame(height: 18)

                    DeskPeerFieldChrome(label: "邮箱", error: emailError) {
                        TextField("name@example.com", text: $email)
                            .textInputAutocapitalization(.never)
                            .keyboardType(.emailAddress)
                            .autocorrectionDisabled()
                            .onChange(of: email) { _ in emailError = nil }
                    }

                    Spacer().frame(height: 12)

                    DeskPeerFieldChrome(label: "密码", error: passwordError) {
                        HStack(spacing: 8) {
                            Group {
                                if showPassword {
                                    TextField("输入密码", text: $password)
                                        .textInputAutocapitalization(.never)
                                        .autocorrectionDisabled()
                                } else {
                                    SecureField("输入密码", text: $password)
                                }
                            }
                            .onChange(of: password) { _ in passwordError = nil }
                            Button {
                                showPassword.toggle()
                            } label: {
                                Image(systemName: showPassword ? "eye.slash" : "eye")
                                    .foregroundStyle(p.textMuted)
                                    .frame(width: 32, height: 32)
                            }
                            .buttonStyle(.plain)
                        }
                    }

                    if !isRegister {
                        HStack {
                            Spacer()
                            Button {
                                showForgotPassword = true
                            } label: {
                                Text(L10n.t("忘记密码？"))
                                    .font(.caption.weight(.medium))
                                    .foregroundStyle(p.accent)
                            }
                            .buttonStyle(.plain)
                            .disabled(vm.isBusy)
                        }
                        .padding(.top, 8)
                    }

                    if isRegister {
                        Spacer().frame(height: 8)
                        Text("至少 6 个字符，不能包含空格")
                            .font(.caption)
                            .foregroundStyle(p.textMuted)
                        Spacer().frame(height: 12)
                        DeskPeerFieldChrome(label: "确认密码", error: confirmError) {
                            Group {
                                if showPassword {
                                    TextField("再次输入密码", text: $confirmPassword)
                                        .textInputAutocapitalization(.never)
                                        .autocorrectionDisabled()
                                } else {
                                    SecureField("再次输入密码", text: $confirmPassword)
                                }
                            }
                            .onChange(of: confirmPassword) { _ in confirmError = nil }
                        }
                        if vm.registerCodeRequired {
                            Spacer().frame(height: 12)
                            RegistrationCodeFieldRow(code: $verifyCode, error: codeError) {
                                sendRegisterCode()
                            }
                            .onChange(of: verifyCode) { _ in codeError = nil }
                        }
                    }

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

                    Spacer().frame(height: 18)
                    DeskPeerButton(
                        label: isRegister ? "创建账号" : "登录", variant: .primary,
                        loading: vm.isBusy,
                        disabled: vm.isBusy
                    ) {
                        submit()
                    }
                }

                Spacer().frame(height: 14)

                // Guest CTA card
                Button {
                    if let onOpenGuest {
                        onOpenGuest()
                    } else {
                        showGuestSheet = true
                    }
                } label: {
                    DeskPeerCard(padding: 0) {
                        HStack(spacing: 12) {
                            VStack(alignment: .leading, spacing: 3) {
                                Text("有远控码？")
                                    .font(.subheadline.weight(.semibold))
                                    .foregroundStyle(p.textPrimary)
                                Text("无需账号也能连接，电脑端仍需确认。")
                                    .font(.caption)
                                    .foregroundStyle(p.textSecondary)
                            }
                            Spacer()
                            Image(systemName: "arrow.right")
                                .font(.subheadline.weight(.semibold))
                                .foregroundStyle(p.accent)
                        }
                        .padding(.horizontal, 16)
                        .padding(.vertical, 15)
                    }
                }
                .buttonStyle(.plain)
                .disabled(vm.isBusy)

                Spacer().frame(height: 24)
                }
            }
            .padding(.horizontal, 20)
            .padding(.vertical, 14)
        }
        .background(p.bg.ignoresSafeArea())
        .onAppear {
            if email.isEmpty { email = vm.lastEmail }
        }
        .onChange(of: vm.activeSessionEngine != nil) { hasSession in
            if hasSession {
                showGuestSheet = false
                showServerSheet = false
            }
        }
        .sheet(isPresented: $showGuestSheet) {
            NavigationStack {
                GuestCodeView(onBack: { showGuestSheet = false })
                    .toolbar(.hidden, for: .navigationBar)
            }
            .environment(\.deskPeerPalette, p)
        }
        .sheet(isPresented: $showServerSheet) {
            serverSheet
        }
        .sheet(isPresented: $showForgotPassword) {
            ForgotPasswordSheet(initialEmail: email.trimmingCharacters(in: .whitespacesAndNewlines))
                .environmentObject(vm)
                .environment(\.deskPeerPalette, p)
        }
    }

    private var serverSheet: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    HStack(spacing: 12) {
                        ZStack {
                            RoundedRectangle(cornerRadius: 13, style: .continuous)
                                .fill(p.accentSoft)
                            Image(systemName: "server.rack")
                                .foregroundStyle(p.accent)
                        }
                        .frame(width: 40, height: 40)
                        VStack(alignment: .leading, spacing: 2) {
                            Text("服务器连接")
                                .font(.headline.bold())
                                .foregroundStyle(p.textPrimary)
                            Text("自托管控制面")
                                .font(.caption)
                                .foregroundStyle(p.textMuted)
                        }
                    }

                    Text("填写你的 DeskPeer 控制面地址。切换服务器会退出当前账号；访客远控码仍无需账号。")
                        .font(.caption)
                        .foregroundStyle(p.textSecondary)

                    DeskPeerFieldChrome(label: "服务器地址") {
                        TextField("留空使用默认服务器", text: $serverInput)
                            .textInputAutocapitalization(.never)
                            .keyboardType(.URL)
                            .autocorrectionDisabled()
                    }

                    Text("留空使用默认服务器，或填写自建地址（例如：https://signal.example.com:8443）")
                        .font(.caption)
                        .foregroundStyle(p.textMuted)

                    DeskPeerButton(label: "保存服务器", variant: .primary, disabled: vm.isBusy) {
                        Task {
                            await vm.updateServerURL(serverInput)
                            if vm.errorMessage == nil {
                                showServerSheet = false
                            }
                        }
                    }

                    DeskPeerButton(label: "取消", variant: .secondary) {
                        showServerSheet = false
                    }
                }
                .padding(22)
            }
            .background(p.surface.ignoresSafeArea())
        }
        .presentationDetents([.medium, .large])
        .environment(\.deskPeerPalette, p)
    }

    private func authModeTab(title: String, selected: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(title)
                .font(.subheadline.weight(.semibold))
                .lineLimit(1)
                .frame(maxWidth: .infinity, minHeight: 44)
                .background(selected ? p.accent : Color.clear)
                .foregroundStyle(selected ? p.accentText : p.textSecondary)
                .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
        }
        .buttonStyle(.plain)
    }

    private func clearErrors() {
        emailError = nil
        passwordError = nil
        confirmError = nil
        codeError = nil
    }

    private func sendRegisterCode() {
        let trimmedEmail = email.trimmingCharacters(in: .whitespacesAndNewlines)
        emailError = trimmedEmail.isEmpty ? "请输入邮箱。" : (!trimmedEmail.contains("@") ? "请输入有效邮箱。" : nil)
        guard emailError == nil else { return }
        Task { await vm.sendRegistrationCode(email: trimmedEmail) }
    }

    private func submit() {
        let trimmedEmail = email.trimmingCharacters(in: .whitespacesAndNewlines)
        emailError = trimmedEmail.isEmpty ? "请输入邮箱。" : (!trimmedEmail.contains("@") ? "请输入有效邮箱。" : nil)
        if password.isEmpty {
            passwordError = "请输入密码。"
        } else if isRegister && password.contains(where: { $0.isWhitespace }) {
            passwordError = "密码不能包含空格。"
        } else if isRegister && password.count < 6 {
            passwordError = "密码至少需要 6 个字符。"
        } else {
            passwordError = nil
        }
        confirmError = (isRegister && confirmPassword != password) ? "两次密码不一致。" : nil
        codeError = (isRegister && vm.registerCodeRequired && verifyCode.count != 6) ? L10n.t("请输入完整的 6 位数字验证码。") : nil
        guard emailError == nil, passwordError == nil, confirmError == nil, codeError == nil else { return }
        let code = (isRegister && vm.registerCodeRequired) ? verifyCode : ""
        Task { await vm.signIn(email: trimmedEmail, password: password, isRegister: isRegister, code: code) }
    }
}
