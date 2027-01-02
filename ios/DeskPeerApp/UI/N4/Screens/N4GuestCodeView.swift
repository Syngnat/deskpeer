import DeskPeerCore
import SwiftUI
import UIKit

/// M01-3: Native OS numeric keyboard + 3x3 ceramic slots + 1-tap Paste/Clear +
/// real Permission Preset chips (Full / View / Files) + Manual TURN toggle + recent dials.
struct N4GuestCodeView: View {
    @EnvironmentObject private var vm: AppViewModel
    @Environment(\.n4Palette) private var n4
    @Environment(\.accessibilityReduceMotion) private var reducedMotion

    @State private var digits = ""
    @State private var connectMode = 0 // 0=Manual, 1=Unattended
    @State private var sessionKind: SessionKind = .desktop
    @State private var unattendedPin = ""
    @State private var showPin = false
    @State private var permissionMode = 0 // 0=Full, 1=View, 2=Files
    @State private var forceTurn = false
    @FocusState private var focusedField: Field?

    private enum Field { case code, pin }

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

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: N4TokensGen.spaceS3) {
                HStack {
                    Text(L10n.t("远控码连接"))
                        .font(.system(size: N4TokensGen.textLg, weight: .bold))
                        .foregroundStyle(n4.textPrimary)
                    Spacer()
                    DeskPeerStatusPill(
                        label: connectMode == 0 ? "REMOTE CODE" : "PERMANENT CODE",
                        showDot: false,
                        foreground: n4.textPrimary,
                        background: n4.keycapStart
                    )
                }
                Text(connectMode == 0 ? L10n.t("输入对方的 9 位临时远控码或固定设备码，对方确认后即可接入。") : L10n.t("输入对方的 9 位固定设备码与 6 位无人值守 PIN 直接连接。"))
                    .font(.system(size: N4TokensGen.textSm))
                    .foregroundStyle(n4.textSecondary)

                // Grouped into <= 8-child blocks for iOS 16 TupleView stack safety (L-166, L-169).
                DeskPeerCard(variant: .hero, padding: N4TokensGen.spaceS4) {
                    Group {
                        DeskPeerSegmented(
                        items: [L10n.t("人工确认"), L10n.t("无人值守 PIN")].map { DeskPeerSegmentItem($0) },
                        selected: connectMode
                    ) { idx in
                        withAnimation(N4Motion.soft(reduced: reducedMotion)) {
                            connectMode = idx
                        }
                    }
                    Spacer().frame(height: N4TokensGen.spaceS3)

                    codeSlotsRow
                    Spacer().frame(height: N4TokensGen.spaceS3)

                    DeskPeerFieldChrome(label: connectMode == 0 ? L10n.t("目标 9 位远控码") : L10n.t("目标 9 位固定设备码"), focused: focusedField == .code) {
                        TextField("000-000-000", text: $digits)
                            .keyboardType(.numberPad)
                            .focused($focusedField, equals: .code)
                            .onChange(of: digits) { val in
                                digits = RemoteCodeFormatter.normalize(val)
                            }
                    }
                    Spacer().frame(height: N4TokensGen.spaceS2)
                    }

                    Group {
                        HStack(spacing: N4TokensGen.spaceS2) {
                        DeskPeerButton(label: L10n.t("粘贴"), variant: .secondary, icon: "doc.on.clipboard") {
                            let raw = UIPasteboard.general.string ?? ""
                            let clean = RemoteCodeFormatter.normalize(raw)
                            if !clean.isEmpty { digits = clean }
                        }
                        DeskPeerButton(label: L10n.t("清空"), variant: .secondary, icon: "xmark.circle", disabled: digits.isEmpty && unattendedPin.isEmpty) {
                            digits = ""
                            unattendedPin = ""
                        }
                    }

                    if connectMode == 1 {
                        VStack(spacing: 0) {
                            Spacer().frame(height: N4TokensGen.spaceS3)
                            DeskPeerFieldChrome(label: L10n.t("6 位无人值守 PIN"), focused: focusedField == .pin) {
                                HStack {
                                    if showPin {
                                        TextField(L10n.t("6 位数字 PIN"), text: $unattendedPin)
                                            .keyboardType(.numberPad)
                                            .focused($focusedField, equals: .pin)
                                    } else {
                                        SecureField(L10n.t("6 位数字 PIN"), text: $unattendedPin)
                                            .keyboardType(.numberPad)
                                            .focused($focusedField, equals: .pin)
                                    }
                                    Button { showPin.toggle() } label: {
                                        Image(systemName: showPin ? "eye.slash" : "eye")
                                            .foregroundStyle(n4.textMuted)
                                    }
                                    .buttonStyle(.plain)
                                }
                                .onChange(of: unattendedPin) { val in
                                    unattendedPin = String(val.filter { $0 >= "0" && $0 <= "9" }.prefix(6))
                                }
                            }
                        }
                        .transition(.move(edge: .top).combined(with: .opacity))
                    }

                    Spacer().frame(height: N4TokensGen.spaceS3)
                    N4SessionKindPicker(selection: $sessionKind)

                    if sessionKind == .desktop {
                        Spacer().frame(height: N4TokensGen.spaceS2)
                        DeskPeerSegmented(
                            items: [L10n.t("完整控制"), L10n.t("仅观看"), L10n.t("文件传输")].map { DeskPeerSegmentItem($0) },
                            selected: permissionMode
                        ) { permissionMode = $0 }
                    } else if sessionKind == .files {
                        Spacer().frame(height: N4TokensGen.spaceS2)
                        Text(L10n.t("零画面纯加密文件通道，支持双向浏览、文件夹上传下载与实时传输队列。"))
                            .font(.system(size: N4TokensGen.textXs))
                            .foregroundStyle(n4.textSecondary)
                    } else if sessionKind == .agent {
                        Spacer().frame(height: N4TokensGen.spaceS2)
                        Text(L10n.t("零画面纯加密通道，仅可调用白名单 AI Agent 与允许目录。"))
                            .font(.system(size: N4TokensGen.textXs))
                            .foregroundStyle(n4.textSecondary)
                    } else {
                        Spacer().frame(height: N4TokensGen.spaceS2)
                        Text(L10n.t("零画面远程命令行通道，支持切换主机 Shell 环境并收发剪贴板。"))
                            .font(.system(size: N4TokensGen.textXs))
                            .foregroundStyle(n4.textSecondary)
                    }

                    Spacer().frame(height: N4TokensGen.spaceS3)
                    }

                    Group {
                        DeskPeerToggleRow(
                        isOn: $forceTurn,
                        title: L10n.t("强制使用 TURN 中继"),
                        variant: .plain,
                        accessibilityValueText: forceTurn ? L10n.t("开") : L10n.t("关")
                    )

                    if let err = vm.errorMessage, !err.isEmpty {
                        Spacer().frame(height: N4TokensGen.spaceS2)
                        Text(err)
                            .font(.system(size: N4TokensGen.textXs, weight: .medium))
                            .foregroundStyle(n4.danger)
                    }

                    Spacer().frame(height: N4TokensGen.spaceS3)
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
                        case .desktop: return permissionsForMode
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
                        label: primaryTitle,
                        icon: primaryIcon,
                        loading: vm.isBusy,
                        disabled: !canConnect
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
                    }
                }

                if !vm.recentCodes.isEmpty {
                    DeskPeerCard(padding: N4TokensGen.spaceS4) {
                        DeskPeerSectionLabel(text: L10n.t("最近拨号记录"))
                        ScrollView(.horizontal, showsIndicators: false) {
                            HStack(spacing: N4TokensGen.spaceS2) {
                                ForEach(vm.recentCodes, id: \.self) { recent in
                                    let chipShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
                                    Button {
                                        digits = RemoteCodeFormatter.normalize(recent)
                                    } label: {
                                        Text(RemoteCodeFormatter.format(recent))
                                            .font(.system(size: N4TokensGen.textSm, weight: .semibold, design: .monospaced))
                                            .foregroundStyle(n4.textPrimary)
                                            .padding(.horizontal, N4TokensGen.spaceS3)
                                            .padding(.vertical, N4TokensGen.spaceS2)
                                            .background(n4.keycapGradient, in: chipShape)
                                            .overlay(chipShape.stroke(n4.chamferGradient(n4.chamferKeycap), lineWidth: n4.rimWidth))
                                    }
                                    .buttonStyle(.plain)
                                }
                            }
                        }
                    }
                }

                HStack(alignment: .top, spacing: N4TokensGen.spaceS2) {
                    Image(systemName: "lock.fill")
                        .font(.system(size: 13))
                        .foregroundStyle(n4.textMuted)
                    Text(connectMode == 0 ? L10n.t("临时远控码 10 分钟后自动失效，全程 DTLS-SRTP 端到端加密，不共享账号权限。") : L10n.t("6 位 PIN 使用对方设备公钥端到端加密，服务器无法读取明文。"))
                        .font(.system(size: N4TokensGen.textXs))
                        .foregroundStyle(n4.textMuted)
                }
                .padding(.horizontal, 4)
            }
            .padding(.horizontal, N4TokensGen.spaceS4)
            .padding(.vertical, N4TokensGen.spaceS3)
        }
        .background(n4.canvasBg.ignoresSafeArea())
        .onAppear { forceTurn = vm.defaultTurn }
    }

    private var codeSlotsRow: some View {
        let chars = Array(digits)
        let activeGroup = min(chars.count / 3, 2)
        let slotShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        return HStack(spacing: N4TokensGen.spaceS2) {
            ForEach(0..<3, id: \.self) { group in
                let start = group * 3
                let chunk = (start..<(start + 3)).map { idx -> String in
                    idx < chars.count ? String(chars[idx]) : "·"
                }.joined()
                let filled = chars.count > start
                let active = (group == activeGroup) && chars.count < 9
                Text(chunk)
                    .font(.system(size: N4TokensGen.textLg, weight: .bold, design: .monospaced))
                    .foregroundStyle(filled ? n4.textPrimary : n4.textMuted)
                    .frame(maxWidth: .infinity, minHeight: 50)
                    .background(filled ? n4.thumbGradient : n4.grooveGradient, in: slotShape)
                    .overlay(alignment: .top) {
                        if !filled {
                            LinearGradient(colors: [n4.grooveInsetShadow, .clear], startPoint: .top, endPoint: .bottom)
                                .frame(height: 5)
                                .clipShape(slotShape)
                                .allowsHitTesting(false)
                        }
                    }
                    .overlay {
                        if active {
                            slotShape.stroke(n4.chamferGradient(n4.chamferFocus), lineWidth: n4.focusWidth)
                        } else {
                            slotShape.stroke(n4.chamferGradient(filled ? n4.chamferThumb : n4.chamferGroove), lineWidth: n4.rimWidth)
                        }
                    }
                    .shadow(color: filled ? n4.thumbDrop : .clear, radius: 3, x: 0, y: 1.5)
                    .scaleEffect(filled ? 1.0 : 0.985)
                    .animation(N4Motion.snappy(reduced: reducedMotion), value: filled)
                    .animation(N4Motion.snappy(reduced: reducedMotion), value: active)
            }
        }
    }
}
