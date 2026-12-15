import DeskPeerCore
import SwiftUI

struct MinimalMeView: View {
    @EnvironmentObject private var vm: AppViewModel
    @Environment(\.deskPeerPalette) private var p
    @Environment(\.n4Palette) private var n4
    @Environment(\.deskPeerThemeStyle) private var themeStyle
    let onOpenSignIn: () -> Void
    let onOpenAssist: () -> Void
    let onSignedOut: () -> Void

    @State private var activeSheet: ActiveSheet?
    @State private var showSettings = false
    @State private var pendingChangePassword = false

    private enum ActiveSheet: Identifiable {
        case account
        case changePassword
        case qrScanner

        var id: String {
            switch self {
            case .account: return "account"
            case .changePassword: return "changePassword"
            case .qrScanner: return "qrScanner"
            }
        }
    }

    private var loggedIn: Bool { vm.user != nil }
    private var deviceCount: Int { vm.devices.count }
    private var onlineCount: Int { vm.devices.filter(\.online).count }
    private var favoriteCount: Int { vm.devices.filter(\.favorite).count }
    private var initial: String {
        guard let email = vm.user?.email, let first = email.first else { return "G" }
        return String(first).uppercased()
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                Text(L10n.t("我的"))
                    .font(.system(size: 26, weight: .bold))
                    .foregroundStyle(p.textPrimary)
                    .padding(.top, 4)

                accountCard
                statsCard
                menuCard

                Text("DeskPeer v\(vm.currentAppVersion) · Minimal")
                    .font(.system(size: 12))
                    .foregroundStyle(p.textMuted)
                    .frame(maxWidth: .infinity)
                    .padding(.top, 12)
            }
            .padding(.horizontal, 20)
            .padding(.top, 6)
            .padding(.bottom, 26)
        }
        .background(p.bg.ignoresSafeArea())
        .sheet(item: $activeSheet, onDismiss: {
            if pendingChangePassword {
                pendingChangePassword = false
                activeSheet = .changePassword
            }
        }) { sheet in
            switch sheet {
            case .account:
                accountSheet
                    .presentationDetents([.medium])
            case .changePassword:
                ChangePasswordSheet()
                    .environmentObject(vm)
                    .environment(\.deskPeerPalette, p)
                    .environment(\.deskPeerThemeStyle, themeStyle)
            case .qrScanner:
                QrScannerSheet { payload in
                    Task { await vm.approveQr(codeOrUri: payload) }
                }
                .environment(\.deskPeerPalette, p)
                .environment(\.deskPeerThemeStyle, themeStyle)
            }
        }
        .fullScreenCover(isPresented: $showSettings) {
            SettingsView(
                onBack: { showSettings = false },
                onOpenSignIn: {
                    showSettings = false
                    onOpenSignIn()
                },
                onSignedOut: {
                    showSettings = false
                    onSignedOut()
                }
            )
            .environmentObject(vm)
            .environment(\.deskPeerPalette, p)
            .environment(\.n4Palette, n4)
            .environment(\.deskPeerThemeStyle, themeStyle)
        }
    }

    private var accountCard: some View {
        DeskPeerCard(
            padding: 16,
            radius: 16,
            interactive: true,
            onTap: {
                if loggedIn {
                    activeSheet = .account
                } else {
                    onOpenSignIn()
                }
            }
        ) {
            HStack(spacing: 12) {
                MinimalAvatar(label: initial, size: 54)
                VStack(alignment: .leading, spacing: 3) {
                    Text(vm.user?.email ?? L10n.t("登录 / 创建账号"))
                        .font(.system(size: 16, weight: .semibold))
                        .foregroundStyle(p.textPrimary)
                        .lineLimit(1)
                        .truncationMode(.tail)
                    Text(
                        loggedIn
                            ? L10n.f("已登录 · %ld 台设备 · %ld 台在线", deviceCount, onlineCount)
                            : L10n.t("登录后自动同步你的电脑")
                    )
                    .font(.system(size: 12))
                    .foregroundStyle(p.textMuted)
                    .lineLimit(1)
                }
                Spacer(minLength: 0)
                Image(systemName: "chevron.right")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(p.textMuted)
            }
        }
    }

    private var statsCard: some View {
        DeskPeerCard(padding: 16, radius: 16) {
            HStack(spacing: 0) {
                stat(value: deviceCount, label: L10n.t("设备"))
                Rectangle().fill(p.border).frame(width: 1, height: 28)
                stat(value: onlineCount, label: L10n.t("在线"))
                Rectangle().fill(p.border).frame(width: 1, height: 28)
                stat(value: favoriteCount, label: L10n.t("收藏"))
            }
        }
    }

    private func stat(value: Int, label: String) -> some View {
        VStack(spacing: 2) {
            Text("\(value)")
                .font(.system(size: 20, weight: .bold))
                .foregroundStyle(p.textPrimary)
            Text(label)
                .font(.system(size: 12))
                .foregroundStyle(p.textMuted)
        }
        .frame(maxWidth: .infinity)
    }

    private var menuCard: some View {
        VStack(spacing: 0) {
            if loggedIn {
                menuRow(icon: "qrcode.viewfinder", label: L10n.t("扫码登录确认"), showDivider: false) {
                    activeSheet = .qrScanner
                }
                menuRow(icon: "key.horizontal", label: L10n.t("修改密码"), showDivider: true) {
                    activeSheet = .changePassword
                }
            }
            menuRow(icon: "link", label: L10n.t("远程协助"), showDivider: loggedIn) {
                onOpenAssist()
            }
            menuRow(icon: "gearshape", label: L10n.t("设置"), showDivider: true) {
                showSettings = true
            }
            menuRow(icon: "info.circle", label: L10n.t("关于 DeskPeer"), showDivider: true) {
                vm.showToast("DeskPeer v\(vm.currentAppVersion)")
            }
        }
        .background(p.surface, in: RoundedRectangle(cornerRadius: 16, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 16, style: .continuous).stroke(p.border, lineWidth: 1))
    }

    private func menuRow(icon: String, label: String, showDivider: Bool, action: @escaping () -> Void) -> some View {
        VStack(spacing: 0) {
            if showDivider {
                Rectangle()
                    .fill(p.border)
                    .frame(height: 1)
                    .padding(.leading, 52)
                    .padding(.trailing, 16)
            }
            Button(action: action) {
                HStack(spacing: 14) {
                    Image(systemName: icon)
                        .font(.system(size: 17, weight: .medium))
                        .foregroundStyle(p.textPrimary)
                        .frame(width: 21)
                    Text(label)
                        .font(.system(size: 14, weight: .medium))
                        .foregroundStyle(p.textPrimary)
                    Spacer(minLength: 0)
                    Image(systemName: "chevron.right")
                        .font(.system(size: 13, weight: .semibold))
                        .foregroundStyle(p.textMuted)
                }
                .padding(.horizontal, 16)
                .frame(minHeight: 50)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
        }
    }

    private var accountSheet: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 12) {
                MinimalAvatar(label: initial, size: 48)
                VStack(alignment: .leading, spacing: 2) {
                    Text(vm.user?.email ?? "")
                        .font(.system(size: 15, weight: .semibold))
                        .foregroundStyle(p.textPrimary)
                        .lineLimit(1)
                    Text(L10n.t("我的账号"))
                        .font(.system(size: 12))
                        .foregroundStyle(p.textMuted)
                }
                Spacer(minLength: 0)
            }
            .padding(.top, 8)

            sheetButton(icon: "arrow.clockwise", label: L10n.t("刷新"), foreground: p.accent, background: p.surfaceAlt) {
                activeSheet = nil
                Task { await vm.refreshDevicesAndPreferences() }
            }
            .padding(.top, 18)

            sheetButton(icon: "key.horizontal", label: L10n.t("修改密码"), foreground: p.accent, background: p.surfaceAlt) {
                pendingChangePassword = true
                activeSheet = nil
            }
            .padding(.top, 10)

            sheetButton(icon: "rectangle.portrait.and.arrow.right", label: L10n.t("退出登录"), foreground: p.danger, background: p.dangerSoft) {
                activeSheet = nil
                Task {
                    await vm.signOut()
                    onSignedOut()
                }
            }
            .padding(.top, 10)

            DeskPeerButton(label: L10n.t("取消"), variant: .secondary, fullWidth: true) {
                activeSheet = nil
            }
            .padding(.top, 12)

            Spacer(minLength: 0)
        }
        .padding(.horizontal, 20)
        .padding(.bottom, 16)
        .background(p.bg.ignoresSafeArea())
    }

    private func sheetButton(
        icon: String,
        label: String,
        foreground: Color,
        background: Color,
        action: @escaping () -> Void
    ) -> some View {
        Button(action: action) {
            HStack(spacing: 12) {
                Image(systemName: icon)
                    .font(.system(size: 16, weight: .medium))
                    .foregroundStyle(foreground)
                Text(label)
                    .font(.system(size: 14, weight: .semibold))
                    .foregroundStyle(foreground)
                Spacer(minLength: 0)
            }
            .padding(.horizontal, 14)
            .frame(minHeight: 48)
            .background(background, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
            .contentShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
        }
        .buttonStyle(.plain)
    }
}
