import DeskPeerCore
import SwiftUI

struct MinimalAssistView: View {
    @EnvironmentObject private var vm: AppViewModel
    @Environment(\.deskPeerPalette) private var p

    @State private var digits = ""
    @State private var connectMode = 0 // 0=Manual, 1=Unattended
    @State private var sessionKind: SessionKind = .desktop
    @State private var unattendedPin = ""
    @State private var showPin = false
    @State private var permissionMode = 0 // 0=Full, 1=View, 2=Files
    @State private var forceTurn = false
    @FocusState private var focusedField: Field?

    private enum Field { case code, pin }

    private var isDesktop: Bool { sessionKind == .desktop }
    private var isFiles: Bool { sessionKind == .files }

    private var canConnect: Bool {
        digits.count == 9 && (connectMode == 0 || unattendedPin.count == 6) && !vm.isBusy
    }

    private var permissionsForMode: Permissions {
        switch permissionMode {
        case 1:
            return Permissions(screen: true, mouse: false, keyboard: false)
        case 2:
            return Permissions(screen: true, mouse: false, keyboard: false, files: true)
        default:
            return Permissions(screen: true, mouse: true, keyboard: true, clipboard: true, clipboardFiles: true, files: true, audioSystem: true)
        }
    }

    private var resolvedPermissions: Permissions {
        switch sessionKind {
        case .files: return Permissions.filesOnly()
        case .agent: return Permissions.agentOnly()
        case .shell: return Permissions.shellOnly()
        case .portForward: return Permissions.portForwardOnly()
        case .desktop: return permissionsForMode
        }
    }

    private var connectTitle: String {
        switch sessionKind {
        case .files: return L10n.t("连接文件传输")
        case .agent: return L10n.t("连接 AI Agent")
        case .shell: return L10n.t("连接远程 Shell")
        case .desktop, .portForward: return connectMode == 0 ? L10n.t("发起连接请求") : L10n.t("PIN 免确认连接")
        }
    }

    private var connectIcon: String {
        switch sessionKind {
        case .desktop, .portForward: return "arrow.right"
        case .files: return "folder.badge.gearshape"
        case .agent, .shell: return "terminal"
        }
    }

    private let modes: [(kind: SessionKind, title: String, icon: String)] = [
        (.desktop, L10n.t("远程桌面"), "desktopcomputer"),
        (.files, L10n.t("文件管理"), "folder.badge.gearshape"),
        (.agent, "AI Agent", "sparkles"),
        (.shell, L10n.t("远程 Shell"), "terminal"),
    ]

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                VStack(alignment: .leading, spacing: 4) {
                    Text(L10n.t("远程协助"))
                        .font(.system(size: 26, weight: .bold))
                        .foregroundStyle(p.textPrimary)
                    Text(L10n.t("输入对方的远控码，或使用固定设备码 + PIN 免确认连接。"))
                        .font(.system(size: 12))
                        .foregroundStyle(p.textMuted)
                }

                // Grouped into <= 8-child blocks for iOS 16 TupleView stack safety (L-166, L-169).
                DeskPeerCard(padding: 18, radius: 16) {
                    Group {
                        Text(L10n.t("远程伙伴设备"))
                        .font(.system(size: 18, weight: .bold))
                        .foregroundStyle(p.textPrimary)
                    Text(L10n.t("输入对方的 9 位远控码即可发起远程会话。"))
                        .font(.system(size: 12))
                        .foregroundStyle(p.textSecondary)
                        .padding(.top, 6)

                    HStack(spacing: 6) {
                        DeskPeerChip(label: L10n.t("人工确认"), selected: connectMode == 0) {
                            connectMode = 0
                        }
                        DeskPeerChip(label: L10n.t("无人值守"), selected: connectMode == 1) {
                            connectMode = 1
                        }
                    }
                    .padding(.top, 14)

                    Text(L10n.t("对方设备码"))
                        .font(.system(size: 12, weight: .semibold))
                        .foregroundStyle(p.textSecondary)
                        .padding(.top, 12)

                    DeskPeerFieldChrome(focused: focusedField == .code) {
                        HStack(spacing: 8) {
                            TextField("000 000 000", text: $digits)
                                .keyboardType(.numberPad)
                                .focused($focusedField, equals: .code)
                                .onChange(of: digits) { value in
                                    digits = RemoteCodeFormatter.normalize(value)
                                }
                            if !digits.isEmpty {
                                Button {
                                    digits = ""
                                } label: {
                                    Image(systemName: "xmark.circle.fill")
                                        .foregroundStyle(p.textMuted)
                                }
                                .buttonStyle(.plain)
                                .accessibilityLabel(L10n.t("清空"))
                            }
                        }
                    }
                    .padding(.top, 6)

                    if connectMode == 1 {
                        Text(L10n.t("在对方电脑“设置 → 安全与托管”里设置，输入后免确认直接连入。"))
                            .font(.system(size: 12))
                            .foregroundStyle(p.textMuted)
                            .padding(.top, 8)
                        DeskPeerFieldChrome(focused: focusedField == .pin) {
                            HStack(spacing: 8) {
                                Group {
                                    if showPin {
                                        TextField(L10n.t("对方 6 位无人值守 PIN"), text: $unattendedPin)
                                    } else {
                                        SecureField(L10n.t("对方 6 位无人值守 PIN"), text: $unattendedPin)
                                    }
                                }
                                .keyboardType(.numberPad)
                                .focused($focusedField, equals: .pin)
                                .onChange(of: unattendedPin) { value in
                                    unattendedPin = String(value.filter { $0 >= "0" && $0 <= "9" }.prefix(6))
                                }
                                Button {
                                    showPin.toggle()
                                } label: {
                                    Image(systemName: showPin ? "eye.slash" : "eye")
                                        .foregroundStyle(p.textMuted)
                                }
                                .buttonStyle(.plain)
                            }
                        }
                        .padding(.top, 6)
                    }
                    }

                    Group {
                        Text(L10n.t("连接模式"))
                        .font(.system(size: 12, weight: .semibold))
                        .foregroundStyle(p.textSecondary)
                        .padding(.top, 14)
                    LazyVGrid(
                        columns: [GridItem(.flexible(), spacing: 8), GridItem(.flexible(), spacing: 8)],
                        spacing: 8
                    ) {
                        ForEach(modes, id: \.kind) { mode in
                            DeskPeerChip(label: mode.title, selected: sessionKind == mode.kind) {
                                sessionKind = mode.kind
                            }
                        }
                    }
                    .padding(.top, 8)

                    if !isDesktop {
                        HStack(spacing: 8) {
                            Image(systemName: isFiles ? "folder.badge.gearshape" : "terminal")
                                .font(.system(size: 13, weight: .medium))
                                .foregroundStyle(p.accent)
                            Text(sessionHint)
                                .font(.system(size: 12))
                                .foregroundStyle(p.textSecondary)
                        }
                        .padding(.horizontal, 12)
                        .padding(.vertical, 9)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(p.surfaceAlt, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                        .padding(.top, 8)
                    } else {
                        ScrollView(.horizontal, showsIndicators: false) {
                            HStack(spacing: 8) {
                                DeskPeerChip(label: L10n.t("完整控制"), selected: permissionMode == 0, fullWidth: false) {
                                    permissionMode = 0
                                }
                                DeskPeerChip(label: L10n.t("仅观看"), selected: permissionMode == 1, fullWidth: false) {
                                    permissionMode = 1
                                }
                                DeskPeerChip(label: L10n.t("文件传输"), selected: permissionMode == 2, fullWidth: false) {
                                    permissionMode = 2
                                }
                            }
                        }
                        .padding(.top, 10)
                    }

                    DeskPeerCard(variant: .inset, padding: 14, radius: 16) {
                        DeskPeerToggleRow(
                            isOn: $forceTurn,
                            title: L10n.t("使用 TURN 中继"),
                            subtitle: L10n.t("默认关闭，只走 P2P 直连；打开后新会话会手动走 TURN 中继。"),
                            variant: .native
                        )
                    }
                    .padding(.top, 12)

                    if let err = vm.errorMessage, !err.isEmpty {
                        Text(err)
                            .font(.system(size: 12, weight: .medium))
                            .foregroundStyle(p.danger)
                            .padding(.top, 10)
                    }

                    DeskPeerButton(
                        label: connectTitle,
                        icon: connectIcon,
                        loading: vm.isBusy,
                        disabled: !canConnect,
                        fullWidth: true
                    ) {
                        focusedField = nil
                        Task {
                            await vm.connectGuestCode(
                                digits,
                                pin: connectMode == 1 ? unattendedPin : nil,
                                requireUnattended: connectMode == 1,
                                forceTurn: forceTurn,
                                permissions: resolvedPermissions,
                                sessionKind: sessionKind
                            )
                        }
                    }
                    .padding(.top, 14)
                    }
                }

                if !vm.recentCodes.isEmpty {
                    VStack(alignment: .leading, spacing: 8) {
                        MinimalSectionHeader(title: L10n.t("最近使用"))
                        ScrollView(.horizontal, showsIndicators: false) {
                            HStack(spacing: 8) {
                                ForEach(vm.recentCodes, id: \.self) { recent in
                                    Button {
                                        digits = RemoteCodeFormatter.normalize(recent)
                                    } label: {
                                        Text(RemoteCodeFormatter.format(recent))
                                            .font(.system(size: 12, weight: .semibold, design: .monospaced))
                                            .foregroundStyle(p.accent)
                                            .padding(.horizontal, 13)
                                            .padding(.vertical, 8)
                                            .background(p.surface, in: Capsule())
                                            .overlay(Capsule().stroke(p.border, lineWidth: 1))
                                    }
                                    .buttonStyle(.plain)
                                }
                            }
                        }
                    }
                    .padding(.top, 2)
                }

                HStack(alignment: .top, spacing: 7) {
                    Image(systemName: "lock.fill")
                        .font(.system(size: 13))
                        .foregroundStyle(p.textMuted)
                    Text(
                        connectMode == 0
                            ? L10n.t("临时远控码每 10 分钟失效且不暴露固定设备码；此次连接不会获得对方账号权限。")
                            : L10n.t("6 位无人值守 PIN 使用目标电脑公钥端到端加密传输，服务端不可解密；此次连接不会获得对方账号权限。")
                    )
                    .font(.system(size: 12))
                    .foregroundStyle(p.textMuted)
                }
                .padding(.horizontal, 14)
                .padding(.vertical, 10)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(p.surface, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
                .overlay(RoundedRectangle(cornerRadius: 14, style: .continuous).stroke(p.border, lineWidth: 1))
            }
            .padding(.horizontal, 20)
            .padding(.top, 10)
            .padding(.bottom, 26)
        }
        .background(p.bg.ignoresSafeArea())
        .onAppear { forceTurn = vm.defaultTurn }
        .onChange(of: forceTurn) { value in
            if value != vm.defaultTurn {
                Task { await vm.setDefaultTurn(value) }
            }
        }
    }

    private var sessionHint: String {
        switch sessionKind {
        case .files: return L10n.t("无视频流 · 双向文件管理与高速传输")
        case .shell: return L10n.t("无视频流 · 直连宿主机命令行终端（PowerShell / CMD / Zsh / Bash）")
        default: return L10n.t("无视频流 · 仅限白名单 Agent 与授权工作目录")
        }
    }
}
