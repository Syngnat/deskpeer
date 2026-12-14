import DeskPeerCore
import SwiftUI

struct ForgotPasswordSheet: View {
    @EnvironmentObject private var vm: AppViewModel
    @Environment(\.deskPeerPalette) private var p
    @Environment(\.dismiss) private var dismiss

    let initialEmail: String

    @State private var email = ""
    @State private var code = ""
    @State private var newPassword = ""
    @State private var confirmPassword = ""
    @State private var showPassword = false
    @State private var localError: String?
    @FocusState private var focusedField: Field?

    private enum Field { case email, code, newPass, confirmPass }

    private var busy: Bool {
        vm.passwordResetSending || vm.passwordResetSubmitting
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    sheetHeader(
                        icon: "lock.rotation",
                        title: L10n.t("重置密码"),
                        subtitle: L10n.t("输入账号邮箱获取 6 位验证码（10 分钟内有效），验证后可设置新密码。")
                    )

                    if let notice = vm.passwordResetNotice, !notice.isEmpty {
                        feedbackBanner(text: notice, fg: p.success, bg: p.successSoft)
                    }
                    if let err = localError ?? vm.passwordResetError, !err.isEmpty {
                        feedbackBanner(text: err, fg: p.danger, bg: p.dangerSoft)
                    }

                    DeskPeerFieldChrome(label: L10n.t("邮箱"), focused: focusedField == .email) {
                        TextField("name@example.com", text: $email)
                            .textInputAutocapitalization(.never)
                            .keyboardType(.emailAddress)
                            .autocorrectionDisabled()
                            .focused($focusedField, equals: .email)
                            .onChange(of: email) { _ in localError = nil }
                    }

                    HStack(alignment: .bottom, spacing: 8) {
                        DeskPeerFieldChrome(label: L10n.t("6 位邮箱验证码"), focused: focusedField == .code) {
                            TextField("000000", text: $code)
                                .keyboardType(.numberPad)
                                .textInputAutocapitalization(.never)
                                .autocorrectionDisabled()
                                .focused($focusedField, equals: .code)
                                .onChange(of: code) { next in
                                    let digits = String(next.filter(\.isNumber).prefix(6))
                                    if digits != next { code = digits }
                                    localError = nil
                                }
                        }
                        .frame(maxWidth: .infinity)

                        DeskPeerButton(
                            label: sendCodeLabel,
                            variant: .secondary,
                            loading: vm.passwordResetSending,
                            disabled: busy || vm.passwordResetCooldownSec > 0,
                            fullWidth: false
                        ) {
                            sendCode()
                        }
                    }

                    DeskPeerFieldChrome(label: L10n.t("新密码"), focused: focusedField == .newPass) {
                        HStack(spacing: 8) {
                            Group {
                                if showPassword {
                                    TextField(L10n.t("至少 6 位，不含空格"), text: $newPassword)
                                        .textInputAutocapitalization(.never)
                                        .autocorrectionDisabled()
                                } else {
                                    SecureField(L10n.t("至少 6 位，不含空格"), text: $newPassword)
                                }
                            }
                            .focused($focusedField, equals: .newPass)
                            .onChange(of: newPassword) { _ in localError = nil }
                            Button {
                                showPassword.toggle()
                            } label: {
                                Image(systemName: showPassword ? "eye.slash" : "eye")
                                    .foregroundStyle(p.textMuted)
                            }
                            .buttonStyle(.plain)
                        }
                    }

                    Text(L10n.t("密码至少 6 个字符，不能包含空格。"))
                        .font(.caption)
                        .foregroundStyle(p.textMuted)

                    DeskPeerFieldChrome(label: L10n.t("确认新密码"), focused: focusedField == .confirmPass) {
                        Group {
                            if showPassword {
                                TextField(L10n.t("再次输入密码"), text: $confirmPassword)
                                    .textInputAutocapitalization(.never)
                                    .autocorrectionDisabled()
                            } else {
                                SecureField(L10n.t("再次输入密码"), text: $confirmPassword)
                            }
                        }
                        .focused($focusedField, equals: .confirmPass)
                        .onChange(of: confirmPassword) { _ in localError = nil }
                    }

                    DeskPeerButton(
                        label: L10n.t("确认重置密码"),
                        variant: .primary,
                        loading: vm.passwordResetSubmitting,
                        disabled: busy
                    ) {
                        submitReset()
                    }
                    .padding(.top, 4)

                    DeskPeerButton(
                        label: L10n.t("取消"),
                        variant: .secondary,
                        disabled: busy
                    ) {
                        dismiss()
                    }
                }
                .padding(22)
            }
            .background(p.surface.ignoresSafeArea())
        }
        .onAppear {
            if email.isEmpty {
                email = initialEmail.isEmpty ? vm.lastEmail : initialEmail
            }
            vm.resetPasswordSheetFeedback()
        }
        .interactiveDismissDisabled(busy)
    }

    private var sendCodeLabel: String {
        if vm.passwordResetSending {
            return L10n.t("发送中…")
        }
        if vm.passwordResetCooldownSec > 0 {
            return L10n.f("%ld 秒后重发", vm.passwordResetCooldownSec)
        }
        return L10n.t("发送验证码")
    }

    private func sendCode() {
        let trimmed = email.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed.contains("@"), trimmed.contains(".") else {
            localError = L10n.t("请输入有效的邮箱地址。")
            return
        }
        localError = nil
        Task { await vm.sendPasswordResetCode(email: trimmed) }
    }

    private func submitReset() {
        let trimmed = email.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed.contains("@"), trimmed.contains(".") else {
            localError = L10n.t("请输入有效的邮箱地址。")
            return
        }
        guard code.count == 6 else {
            localError = L10n.t("请输入完整的 6 位数字验证码。")
            return
        }
        guard !newPassword.isEmpty else {
            localError = L10n.t("请输入密码。")
            return
        }
        if newPassword.contains(where: { $0.isWhitespace }) {
            localError = L10n.t("密码不能包含空格。")
            return
        }
        if newPassword.count < 6 {
            localError = L10n.t("密码至少需要 6 个字符。")
            return
        }
        if confirmPassword != newPassword {
            localError = L10n.t("两次输入的密码不一致。")
            return
        }
        localError = nil
        Task {
            if await vm.confirmPasswordReset(email: trimmed, code: code, newPassword: newPassword) {
                dismiss()
            }
        }
    }

    private func sheetHeader(icon: String, title: String, subtitle: String) -> some View {
        HStack(spacing: 12) {
            ZStack {
                RoundedRectangle(cornerRadius: 13, style: .continuous)
                    .fill(p.accentSoft)
                Image(systemName: icon)
                    .foregroundStyle(p.accent)
            }
            .frame(width: 40, height: 40)
            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                    .font(.headline.bold())
                    .foregroundStyle(p.textPrimary)
                Text(subtitle)
                    .font(.caption)
                    .foregroundStyle(p.textSecondary)
            }
        }
    }

    private func feedbackBanner(text: String, fg: Color, bg: Color) -> some View {
        Text(text)
            .font(.caption.weight(.medium))
            .foregroundStyle(fg)
            .padding(10)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(bg)
            .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
    }
}

struct ChangePasswordSheet: View {
    @EnvironmentObject private var vm: AppViewModel
    @Environment(\.deskPeerPalette) private var p
    @Environment(\.dismiss) private var dismiss

    @State private var currentPassword = ""
    @State private var newPassword = ""
    @State private var confirmPassword = ""
    @State private var showPassword = false
    @State private var localError: String?
    @FocusState private var focusedField: Field?

    private enum Field { case current, newPass, confirmPass }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    HStack(spacing: 12) {
                        ZStack {
                            RoundedRectangle(cornerRadius: 13, style: .continuous)
                                .fill(p.accentSoft)
                            Image(systemName: "key.horizontal")
                                .foregroundStyle(p.accent)
                        }
                        .frame(width: 40, height: 40)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(L10n.t("修改密码"))
                                .font(.headline.bold())
                                .foregroundStyle(p.textPrimary)
                            Text(L10n.t("修改成功后其他设备的登录会话会自动失效，当前设备保持登录。"))
                                .font(.caption)
                                .foregroundStyle(p.textSecondary)
                        }
                    }

                    if let err = localError ?? vm.changePasswordError, !err.isEmpty {
                        Text(err)
                            .font(.caption.weight(.medium))
                            .foregroundStyle(p.danger)
                            .padding(10)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .background(p.dangerSoft)
                            .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
                    }

                    DeskPeerFieldChrome(label: L10n.t("当前密码"), focused: focusedField == .current) {
                        HStack(spacing: 8) {
                            Group {
                                if showPassword {
                                    TextField(L10n.t("请输入当前密码"), text: $currentPassword)
                                        .textInputAutocapitalization(.never)
                                        .autocorrectionDisabled()
                                } else {
                                    SecureField(L10n.t("请输入当前密码"), text: $currentPassword)
                                }
                            }
                            .focused($focusedField, equals: .current)
                            .onChange(of: currentPassword) { _ in localError = nil }
                            Button {
                                showPassword.toggle()
                            } label: {
                                Image(systemName: showPassword ? "eye.slash" : "eye")
                                    .foregroundStyle(p.textMuted)
                            }
                            .buttonStyle(.plain)
                        }
                    }

                    DeskPeerFieldChrome(label: L10n.t("新密码"), focused: focusedField == .newPass) {
                        Group {
                            if showPassword {
                                TextField(L10n.t("至少 6 位，不含空格"), text: $newPassword)
                                    .textInputAutocapitalization(.never)
                                    .autocorrectionDisabled()
                            } else {
                                SecureField(L10n.t("至少 6 位，不含空格"), text: $newPassword)
                            }
                        }
                        .focused($focusedField, equals: .newPass)
                        .onChange(of: newPassword) { _ in localError = nil }
                    }

                    Text(L10n.t("密码至少 6 个字符，不能包含空格。"))
                        .font(.caption)
                        .foregroundStyle(p.textMuted)

                    DeskPeerFieldChrome(label: L10n.t("确认新密码"), focused: focusedField == .confirmPass) {
                        Group {
                            if showPassword {
                                TextField(L10n.t("再次输入密码"), text: $confirmPassword)
                                    .textInputAutocapitalization(.never)
                                    .autocorrectionDisabled()
                            } else {
                                SecureField(L10n.t("再次输入密码"), text: $confirmPassword)
                            }
                        }
                        .focused($focusedField, equals: .confirmPass)
                        .onChange(of: confirmPassword) { _ in localError = nil }
                    }

                    DeskPeerButton(
                        label: L10n.t("更新密码"),
                        variant: .primary,
                        loading: vm.changePasswordBusy,
                        disabled: vm.changePasswordBusy
                    ) {
                        submit()
                    }
                    .padding(.top, 4)

                    DeskPeerButton(
                        label: L10n.t("取消"),
                        variant: .secondary,
                        disabled: vm.changePasswordBusy
                    ) {
                        dismiss()
                    }
                }
                .padding(22)
            }
            .background(p.surface.ignoresSafeArea())
        }
        .onAppear {
            vm.clearChangePasswordError()
        }
        .interactiveDismissDisabled(vm.changePasswordBusy)
    }

    private func submit() {
        guard !currentPassword.isEmpty else {
            localError = L10n.t("请输入当前密码。")
            return
        }
        guard !newPassword.isEmpty else {
            localError = L10n.t("请输入密码。")
            return
        }
        if newPassword.contains(where: { $0.isWhitespace }) {
            localError = L10n.t("密码不能包含空格。")
            return
        }
        if newPassword.count < 6 {
            localError = L10n.t("密码至少需要 6 个字符。")
            return
        }
        if newPassword == currentPassword {
            localError = L10n.t("新密码不能与当前密码相同。")
            return
        }
        if confirmPassword != newPassword {
            localError = L10n.t("两次输入的密码不一致。")
            return
        }
        localError = nil
        Task {
            if await vm.submitChangePassword(currentPassword: currentPassword, newPassword: newPassword) {
                dismiss()
            }
        }
    }
}
