import DeskPeerCore
import SwiftUI

struct RegistrationCodeFieldRow: View {
    @EnvironmentObject private var vm: AppViewModel
    @Environment(\.deskPeerPalette) private var p

    @Binding var code: String
    var showLabel: Bool = true
    var error: String? = nil
    let onSendCode: () -> Void

    private var sendLabel: String {
        if vm.registerCodeSending {
            return L10n.t("发送中…")
        }
        if vm.registerCodeCooldownSec > 0 {
            return L10n.f("%ld 秒后重发", vm.registerCodeCooldownSec)
        }
        return L10n.t("发送验证码")
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .bottom, spacing: 8) {
                DeskPeerFieldChrome(
                    label: showLabel ? L10n.t("6 位邮箱验证码") : nil,
                    error: error
                ) {
                    TextField(showLabel ? "000000" : L10n.t("6 位邮箱验证码"), text: $code)
                        .keyboardType(.numberPad)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .onChange(of: code) { next in
                            let digits = String(next.filter(\.isNumber).prefix(6))
                            if digits != next {
                                code = digits
                            }
                        }
                }
                .frame(maxWidth: .infinity)

                DeskPeerButton(
                    label: sendLabel,
                    variant: .secondary,
                    loading: vm.registerCodeSending,
                    disabled: vm.isBusy || vm.registerCodeSending || vm.registerCodeCooldownSec > 0,
                    fullWidth: false
                ) {
                    onSendCode()
                }
            }

            if let notice = vm.registerCodeNotice, !notice.isEmpty {
                Text(notice)
                    .font(.caption.weight(.medium))
                    .foregroundStyle(p.success)
            }
        }
    }
}
