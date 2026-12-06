import DeskPeerCore
import SwiftUI
import UIKit

enum AppTab: Hashable {
    case devices
    case guestCode
    case settings
}

@main
struct DeskPeerApp: App {
    @UIApplicationDelegateAdaptor(DeskPeerAppDelegate.self) private var appDelegate
    @StateObject private var vm = AppViewModel()

    init() {
        CoreL10n.install { L10n.t($0) }
    }

    private var overriddenColorScheme: ColorScheme? {
        switch vm.colorMode.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "light":
            return .light
        case "dark":
            return .dark
        default:
            return nil
        }
    }

    var body: some Scene {
        WindowGroup {
            RootContentView()
                .environmentObject(vm)
                .preferredColorScheme(overriddenColorScheme)
                .task {
                    await vm.bootstrap()
                }
        }
    }
}

private struct RootContentView: View {
    @Environment(\.colorScheme) private var systemColorScheme
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.accessibilityReduceMotion) private var reducedMotion
    @EnvironmentObject private var vm: AppViewModel
    @State private var selectedTab: AppTab = .devices

    private var isDarkMode: Bool {
        switch vm.colorMode.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "light":
            return false
        case "dark":
            return true
        default:
            return systemColorScheme == .dark
        }
    }

    private var useN4: Bool {
        vm.themePreset.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == "n4"
    }

    private var p: DeskPeerPalette {
        DeskPeerPalette.resolve(preset: vm.themePreset, dark: isDarkMode)
    }

    private var n4: N4Palette {
        N4Palette.resolve(dark: isDarkMode)
    }

    private var hasActiveSession: Bool {
        vm.activeSessionEngine != nil
    }

    var body: some View {
        ZStack(alignment: .bottom) {
            if let engine = vm.activeSessionEngine {
                if useN4 {
                    if vm.isAgentSession {
                        N4AgentSessionView(
                            engine: engine,
                            chromeStore: vm.sessionChromeStore,
                            agentStore: vm.sessionAgentStore,
                            telemetry: vm.sessionTelemetry,
                            onRetryWithTurn: { Task { await vm.retrySessionWithTurn() } },
                            onDisconnect: { vm.disconnectSession() }
                        )
                        .id(ObjectIdentifier(engine))
                    } else if vm.isFilesSession {
                        N4FileManagerView(
                            presentation: .standalone,
                            engine: engine,
                            chromeStore: vm.sessionChromeStore,
                            fileStore: vm.sessionFileManagerStore,
                            telemetry: vm.sessionTelemetry,
                            onRetryWithTurn: { Task { await vm.retrySessionWithTurn() } },
                            onDisconnect: { vm.disconnectSession() }
                        )
                        .id(ObjectIdentifier(engine))
                    } else if vm.isTerminalSession {
                        N4TerminalSessionView(
                            engine: engine,
                            chromeStore: vm.sessionChromeStore,
                            terminalStore: vm.sessionTerminalStore,
                            telemetry: vm.sessionTelemetry,
                            onRetryWithTurn: { Task { await vm.retrySessionWithTurn() } },
                            onDisconnect: { vm.disconnectSession() }
                        )
                        .id(ObjectIdentifier(engine))
                    } else {
                        N4SessionView(
                            engine: engine,
                            chromeStore: vm.sessionChromeStore,
                            agentStore: vm.sessionAgentStore,
                            terminalStore: vm.sessionTerminalStore,
                            fileStore: vm.sessionFileManagerStore,
                            telemetry: vm.sessionTelemetry,
                            initialPointerMode: vm.defaultPointerMode,
                            initialSensitivity: vm.trackpadSensitivity,
                            initialHaptics: vm.hapticFeedback,
                            onSensitivityChange: { vm.setTrackpadSensitivity($0) },
                            onHapticsChange: { vm.setHapticFeedback($0) },
                            onCodecChange: { codec in Task { await vm.setPreferredCodec(codec.wireValue) } },
                            onEncoderSpeedChange: { speed in vm.setEncoderSpeed(speed) },
                            onBitrateChange: { mbps in Task { await vm.applySessionBitrateCapMbps(mbps) } },
                            onRetryWithTurn: { Task { await vm.retrySessionWithTurn() } },
                            onDisconnect: { vm.disconnectSession() }
                        )
                        .id(ObjectIdentifier(engine))
                    }
                } else if vm.isAgentSession {
                    N4AgentSessionView(
                        engine: engine,
                        chromeStore: vm.sessionChromeStore,
                        agentStore: vm.sessionAgentStore,
                        telemetry: vm.sessionTelemetry,
                        onRetryWithTurn: { Task { await vm.retrySessionWithTurn() } },
                        onDisconnect: { vm.disconnectSession() }
                    )
                    .id(ObjectIdentifier(engine))
                } else if vm.isFilesSession {
                    ClassicFileManagerView(
                        presentation: .standalone,
                        engine: engine,
                        chromeStore: vm.sessionChromeStore,
                        fileStore: vm.sessionFileManagerStore,
                        telemetry: vm.sessionTelemetry,
                        onRetryWithTurn: { Task { await vm.retrySessionWithTurn() } },
                        onDisconnect: { vm.disconnectSession() }
                    )
                    .id(ObjectIdentifier(engine))
                } else {
                    SessionView(engine: engine)
                        .id(ObjectIdentifier(engine))
                }
            } else {
                VStack(spacing: 0) {
                    Group {
                        switch selectedTab {
                        case .devices:
                            if vm.user == nil {
                                if useN4 {
                                    N4WelcomeView(onOpenGuest: { selectedTab = .guestCode })
                                } else {
                                    WelcomeView(onOpenGuest: { selectedTab = .guestCode })
                                }
                            } else {
                                if useN4 {
                                    N4HomeView(onOpenGuest: { selectedTab = .guestCode })
                                } else {
                                    HomeView(
                                        onOpenGuest: { selectedTab = .guestCode },
                                        onOpenSettings: { selectedTab = .settings }
                                    )
                                }
                            }
                        case .guestCode:
                            if useN4 {
                                N4GuestCodeView()
                            } else {
                                GuestCodeView()
                            }
                        case .settings:
                            if useN4 {
                                N4SettingsView(
                                    onOpenSignIn: { selectedTab = .devices },
                                    onSignedOut: { selectedTab = .devices }
                                )
                            } else {
                                SettingsView(
                                    onOpenSignIn: { selectedTab = .devices },
                                    onSignedOut: { selectedTab = .devices }
                                )
                            }
                        }
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .animation(useN4 ? N4Motion.soft(reduced: reducedMotion) : nil, value: selectedTab)

                    if useN4 {
                        N4BottomBar(selectedTab: $selectedTab, isLoggedIn: vm.user != nil)
                    } else {
                        DeskPeerBottomBar(selectedTab: $selectedTab, isLoggedIn: vm.user != nil)
                    }
                }
                .background((useN4 ? n4.canvasBg : p.bg).ignoresSafeArea())
                .id(vm.appLanguage)
            }

            if let toast = vm.toastMessage, !toast.isEmpty {
                Text(toast)
                    .font(.caption.bold())
                    .multilineTextAlignment(.center)
                    .padding(.horizontal, 16)
                    .padding(.vertical, 10)
                    .background(p.surface)
                    .foregroundStyle(p.textPrimary)
                    .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
                    .overlay(RoundedRectangle(cornerRadius: 14, style: .continuous).stroke(p.accentBorder, lineWidth: 1))
                    .padding(.horizontal, 16)
                    .padding(.bottom, vm.activeSessionEngine == nil ? 74 : 24)
                    .allowsHitTesting(false)
            }
        }
        .environment(\.deskPeerPalette, p)
        .environment(\.n4Palette, n4)
        .environment(\.locale, L10n.locale)
        .onAppear {
            UIApplication.shared.isIdleTimerDisabled = hasActiveSession
        }
        .onChange(of: hasActiveSession) { active in
            UIApplication.shared.isIdleTimerDisabled = active
        }
        .onDisappear {
            UIApplication.shared.isIdleTimerDisabled = false
        }
        .onChange(of: scenePhase) { phase in
            if phase == .active {
                UIApplication.shared.isIdleTimerDisabled = hasActiveSession
                vm.presentPendingInstallIfNeeded()
            }
        }
        .sheet(item: $vm.downloadedIpaShareItem) { item in
            ActivityShareView(fileURL: item.fileURL)
        }
    }
}

private struct DeskPeerBottomBar: View {
    @Environment(\.deskPeerPalette) private var p
    @Binding var selectedTab: AppTab
    let isLoggedIn: Bool

    var body: some View {
        VStack(spacing: 0) {
            Rectangle()
                .fill(p.border)
                .frame(height: 1)
            HStack(spacing: 4) {
                bottomItem(
                    title: isLoggedIn ? L10n.t("设备") : L10n.t("登录"),
                    icon: isLoggedIn ? "desktopcomputer" : "person.crop.circle",
                    tab: .devices
                )
                bottomItem(title: L10n.t("远控码"), icon: "qrcode.viewfinder", tab: .guestCode)
                bottomItem(title: L10n.t("设置"), icon: "gearshape", tab: .settings)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 6)
        }
        .background(p.surface.ignoresSafeArea(edges: .bottom))
    }

    private func bottomItem(title: String, icon: String, tab: AppTab) -> some View {
        let selected = (selectedTab == tab)
        return Button {
            selectedTab = tab
        } label: {
            VStack(spacing: 3) {
                Capsule()
                    .fill(selected ? p.accent : Color.clear)
                    .frame(width: 20, height: 3)
                Image(systemName: icon)
                    .font(.system(size: 18, weight: selected ? .semibold : .regular))
                Text(title)
                    .font(.caption2.weight(.medium))
                    .lineLimit(1)
            }
            .foregroundStyle(selected ? p.accent : p.textMuted)
            .frame(maxWidth: .infinity, minHeight: 46)
            .padding(.vertical, 4)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}
