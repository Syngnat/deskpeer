import DeskPeerCore
import SwiftUI

struct GuestCodeView: View {
    private enum Field: Hashable {
        case code
        case pin
    }

    @Environment(\.deskPeerPalette) private var p
    @EnvironmentObject private var vm: AppViewModel

    var onBack: (() -> Void)? = nil

    @FocusState private var focusedField: Field?
    @State private var digits = ""
    @State private var connectMode = 0 // 0=人工确认, 1=无人值守（固定设备码 + PIN）
    @State private var sessionKind: SessionKind = .desktop
    @State private var unattendedPin = ""
    @State private var showPin = false
    @State private var permMode = 0 // 0=full, 1=view, 2=files
    @State private var forceTurn = false

    private var selectedPermissions: Permissions {
        switch permMode {
        case 1:
            return Permissions(screen: true, mouse: false, keyboard: false, clipboard: false, files: false)
        case 2:
            return Permissions(screen: true, mouse: false, keyboard: false, clipboard: true, files: true)
        default:
            return Permissions(screen: true, mouse: true, keyboard: true, clipboard: true, clipboardFiles: true, files: true, audioSystem: true)
        }
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                HStack {
                    if let onBack {
                        Button(action: onBack) {
                            Image(systemName: "chevron.left")
                                .font(.headline)
                                .foregroundStyle(p.textPrimary)
                                .frame(width: 44, height: 44)
                        }
                        .buttonStyle(.plain)
                    }
                    Spacer()
                    DeskPeerStatusPill(label: connectMode == 0 ? L10n.t("远控码连接") : L10n.t("无人值守 PIN"), tint: p.accent)
                }
                .padding(.top, onBack == nil ? 12 : 4)

                Text(L10n.t("远控码连接"))
                    .font(.system(size: 26, weight: .semibold))
                    .foregroundStyle(p.textPrimary)
                Spacer().frame(height: 4)
                Text(connectMode == 0
                     ? L10n.t("输入对方的 9 位临时远控码或固定设备码，对方确认后即可接入。")
                     : L10n.t("输入对方的 9 位固定设备码与 6 位无人值守 PIN 直接连接。"))
                    .font(.subheadline)
                    .foregroundStyle(p.textSecondary)

                Spacer().frame(height: 16)

                // Mode Switch + 3x3 Segmented 9-slot Optical Display + Native Numeric Inputs
                // Grouped into <= 8-child blocks for iOS 16 TupleView stack safety (L-166, L-169).
                DeskPeerCard(highlighted: true, padding: 16) {
                    Group {
                        HStack(spacing: 8) {
                        DeskPeerChip(label: L10n.t("人工确认"), selected: connectMode == 0, style: .filled) {
                            connectMode = 0
                            vm.errorMessage = nil
                        }
                        DeskPeerChip(label: L10n.t("无人值守 PIN"), selected: connectMode == 1, style: .filled) {
                            connectMode = 1
                            vm.errorMessage = nil
                        }
                    }

                    Spacer().frame(height: 6)

                    Text(
                        connectMode == 0
                            ? L10n.t("输入对方的 9 位临时远控码或固定设备码，对方确认后即可接入。")
                            : L10n.t("输入对方的 9 位固定设备码与 6 位无人值守 PIN 直接连接。")
                    )
                    .font(.caption)
                    .foregroundStyle(p.textMuted)

                    Spacer().frame(height: 12)
                    HStack(spacing: 8) {
                        ForEach(0..<3, id: \.self) { group in
                            HStack(spacing: 4) {
                                ForEach(0..<3, id: \.self) { pos in
                                    let idx = group * 3 + pos
                                    let filled = idx < digits.count
                                    let ch: String = {
                                        guard filled else { return "•" }
                                        let i = digits.index(digits.startIndex, offsetBy: idx)
                                        return String(digits[i])
                                    }()
                                    ZStack {
                                        RoundedRectangle(cornerRadius: 8, style: .continuous)
                                            .fill(filled ? p.accentSoft : p.surfaceAlt)
                                            .overlay(
                                                RoundedRectangle(cornerRadius: 8, style: .continuous)
                                                    .stroke(filled ? p.accentBorder : p.border, lineWidth: 1)
                                            )
                                        Text(ch)
                                            .font(.system(size: 20, weight: .bold, design: .monospaced))
                                            .foregroundStyle(filled ? p.accent : p.textMuted)
                                    }
                                    .frame(maxWidth: .infinity, minHeight: 38, maxHeight: 38)
                                }
                            }
                            .padding(.horizontal, 6)
                            .padding(.vertical, 10)
                            .frame(maxWidth: .infinity)
                            .background(p.surface)
                            .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
                            .overlay(RoundedRectangle(cornerRadius: 12, style: .continuous).stroke(p.border, lineWidth: 1))
                        }
                    }
                    .contentShape(Rectangle())
                    .onTapGesture {
                        if !vm.isBusy {
                            focusedField = .code
                        }
                    }

                    Spacer().frame(height: 10)
                    }

                    Group {
                        DeskPeerFieldChrome(label: connectMode == 0 ? L10n.t("目标 9 位远控码") : L10n.t("目标 9 位固定设备码")) {
                        HStack(spacing: 8) {
                            TextField("123 456 789", text: $digits)
                                .keyboardType(.numberPad)
                                .focused($focusedField, equals: .code)
                                .disabled(vm.isBusy)
                                .onChange(of: digits) { newVal in
                                    let norm = RemoteCodeFormatter.normalize(newVal)
                                    if norm != newVal {
                                        digits = norm
                                    }
                                }
                            if !digits.isEmpty {
                                Button {
                                    digits = ""
                                } label: {
                                    Image(systemName: "xmark.circle.fill")
                                        .foregroundStyle(p.textMuted)
                                        .frame(width: 32, height: 32)
                                }
                                .buttonStyle(.plain)
                                .disabled(vm.isBusy)
                                .accessibilityLabel(L10n.t("清空"))
                            }
                        }
                    }

                    if connectMode == 1 {
                        Spacer().frame(height: 12)

                        VStack(alignment: .leading, spacing: 4) {
                            DeskPeerFieldChrome(label: L10n.t("6 位无人值守 PIN")) {
                                HStack(spacing: 8) {
                                    Group {
                                        if showPin {
                                            TextField(L10n.t("6 位数字 PIN"), text: $unattendedPin)
                                        } else {
                                            SecureField(L10n.t("6 位数字 PIN"), text: $unattendedPin)
                                        }
                                    }
                                    .keyboardType(.numberPad)
                                    .focused($focusedField, equals: .pin)
                                    .disabled(vm.isBusy)
                                    .onChange(of: unattendedPin) { newVal in
                                        let filtered = String(newVal.filter { $0 >= "0" && $0 <= "9" }.prefix(6))
                                        if filtered != newVal {
                                            unattendedPin = filtered
                                        }
                                    }
                                    Button {
                                        showPin.toggle()
                                    } label: {
                                        Image(systemName: showPin ? "eye.slash" : "eye")
                                            .foregroundStyle(p.textMuted)
                                            .frame(width: 32, height: 32)
                                    }
                                    .buttonStyle(.plain)
                                }
                            }
                        }
                    }

                    Spacer().frame(height: 14)

                    SessionKindGridPicker(selection: $sessionKind)

                    if sessionKind == .desktop {
                        Spacer().frame(height: 10)
                        HStack(spacing: 8) {
                            DeskPeerChip(label: L10n.t("完整控制"), selected: permMode == 0) { permMode = 0 }
                            DeskPeerChip(label: L10n.t("仅观看"), selected: permMode == 1) { permMode = 1 }
                            DeskPeerChip(label: L10n.t("文件传输"), selected: permMode == 2) { permMode = 2 }
                        }
                    } else if sessionKind == .files {
                        Spacer().frame(height: 6)
                        Text(L10n.t("零画面纯加密文件通道，支持双向浏览、文件夹上传下载与实时传输队列。"))
                            .font(.caption)
                            .foregroundStyle(p.textMuted)
                    } else if sessionKind == .agent {
                        Spacer().frame(height: 6)
                        Text(L10n.t("零画面纯加密通道，仅可调用白名单 AI Agent 与允许目录。"))
                            .font(.caption)
                            .foregroundStyle(p.textMuted)
                    } else {
                        Spacer().frame(height: 6)
                        Text(L10n.t("零画面远程命令行通道，支持切换主机 Shell 环境并收发剪贴板。"))
                            .font(.caption)
                            .foregroundStyle(p.textMuted)
                    }

                    Spacer().frame(height: 10)
                    }

                    Group {
                        HStack(spacing: 12) {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(L10n.t("强制使用 TURN 中继"))
                                .font(.subheadline.weight(.semibold))
                                .foregroundStyle(p.textPrimary)
                            Text(L10n.t("默认 P2P 直连，复杂网络下可开启手动中继。"))
                                .font(.caption)
                                .foregroundStyle(p.textMuted)
                        }
                        Spacer()
                        Toggle("", isOn: $forceTurn)
                            .labelsHidden()
                            .tint(p.accent)
                    }
                    .padding(.horizontal, 12)
                    .padding(.vertical, 10)
                    .background(p.surface)
                    .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
                    .overlay(RoundedRectangle(cornerRadius: 12, style: .continuous).stroke(p.border, lineWidth: 1))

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

                    Spacer().frame(height: 14)

                    let primaryTitle: String = {
                        switch sessionKind {
                        case .files: return L10n.t("连接文件传输")
                        case .agent: return L10n.t("连接 AI Agent")
                        case .shell: return L10n.t("连接远程 Shell")
                        case .desktop, .portForward: return connectMode == 0 ? L10n.t("发起连接请求") : L10n.t("PIN 免确认连接")
                        }
                    }()
                    let resolvedPermissions: Permissions = {
                        switch sessionKind {
                        case .files: return Permissions.filesOnly()
                        case .agent: return Permissions.agentOnly()
                        case .shell: return Permissions.shellOnly()
                        case .portForward: return Permissions.portForwardOnly()
                        case .desktop: return selectedPermissions
                        }
                    }()
                    let primaryIcon: String = {
                        switch sessionKind {
                        case .desktop, .portForward: return "arrow.right"
                        case .files: return "folder.badge.gearshape"
                        case .agent, .shell: return "terminal"
                        }
                    }()
                    DeskPeerButton(
                        label: primaryTitle, variant: .primary,
                        icon: primaryIcon,
                        loading: vm.isBusy,
                        disabled: vm.isBusy || digits.count != 9 || (connectMode == 1 && unattendedPin.count != 6)
                    ) {
                        focusedField = nil
                        Task {
                            await vm.connectGuestCode(
                                digits,
                                pin: connectMode == 1 ? unattendedPin : "",
                                requireUnattended: connectMode == 1,
                                forceTurn: forceTurn,
                                permissions: resolvedPermissions,
                                sessionKind: sessionKind
                            )
                        }
                    }
                    }
                }

                if !vm.recentCodes.isEmpty {
                    Spacer().frame(height: 16)
                    DeskPeerSectionLabel(text: L10n.t("最近拨号记录"))
                    Spacer().frame(height: 8)
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: 8) {
                            ForEach(vm.recentCodes, id: \.self) { code in
                                Button {
                                    digits = code
                                } label: {
                                    Text(RemoteCodeFormatter.format(code))
                                        .font(.caption.monospaced().weight(.semibold))
                                        .foregroundStyle(p.accent)
                                        .padding(.horizontal, 13)
                                        .padding(.vertical, 8)
                                        .background(p.surface)
                                        .clipShape(Capsule())
                                        .overlay(Capsule().stroke(p.border, lineWidth: 1))
                                }
                                .buttonStyle(.plain)
                            }
                        }
                    }
                }

                Spacer().frame(height: 16)

                HStack(spacing: 7) {
                    Image(systemName: "lock")
                        .font(.caption)
                        .foregroundStyle(p.textMuted)
                    Text(
                        connectMode == 0
                            ? L10n.t("临时远控码 10 分钟后自动失效，全程 DTLS-SRTP 端到端加密，不共享账号权限。")
                            : L10n.t("6 位 PIN 使用对方设备公钥端到端加密，服务器无法读取明文。")
                    )
                    .font(.caption)
                    .foregroundStyle(p.textMuted)
                }
                .frame(maxWidth: .infinity)
                .padding(.horizontal, 14)
                .padding(.vertical, 10)
                .background(p.surface)
                .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
                .overlay(RoundedRectangle(cornerRadius: 14, style: .continuous).stroke(p.border, lineWidth: 1))

                Spacer().frame(height: 24)
            }
            .padding(.horizontal, 20)
        }
        .background(p.bg.ignoresSafeArea())
        .toolbar {
            ToolbarItemGroup(placement: .keyboard) {
                if focusedField == .code && connectMode == 1 {
                    Button(L10n.t("无人值守 PIN")) {
                        focusedField = .pin
                    }
                }
                Spacer()
                Button(L10n.t("关闭")) {
                    focusedField = nil
                }
            }
        }
        .onAppear {
            forceTurn = vm.defaultTurn
        }
    }
}
