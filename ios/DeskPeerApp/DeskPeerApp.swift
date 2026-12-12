import DeskPeerCore
import SwiftUI
import UIKit

enum AppTab: Hashable {
    case devices
    case guestCode
    case settings

    var navigationID: String {
        switch self {
        case .devices: return "devices"
        case .guestCode: return "guestCode"
        case .settings: return "settings"
        }
    }

    init?(navigationID: String) {
        switch navigationID {
        case "devices": self = .devices
        case "guestCode": self = .guestCode
        case "settings": self = .settings
        default: return nil
        }
    }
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

    private var useMinimal: Bool {
        vm.themePreset.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == "minimal"
    }

    private var p: DeskPeerPalette {
        DeskPeerPalette.resolve(preset: vm.themePreset, dark: isDarkMode)
    }

    private var n4: N4Palette {
        N4Palette.resolve(dark: isDarkMode)
    }

    private var themeStyle: DeskPeerThemeStyle {
        DeskPeerThemeStyle.resolve(preset: vm.themePreset, dark: isDarkMode)
    }

    private var hasActiveSession: Bool {
        vm.activeSessionEngine != nil
    }

    /// Manual visual-acceptance hook: open the component gallery with
    /// `--theme-gallery --gallery-preset <12t|n4|minimal> --gallery-dark 0|1`.
    private var galleryLaunch: (preset: String, dark: Bool, bottom: Bool, middle: Bool)? {
        let args = ProcessInfo.processInfo.arguments
        guard args.contains("--theme-gallery") else { return nil }
        func value(_ name: String) -> String? {
            guard let index = args.firstIndex(of: name), args.indices.contains(index + 1) else {
                return nil
            }
            return args[index + 1]
        }
        return (
            preset: value("--gallery-preset") ?? "12t",
            dark: value("--gallery-dark") == "1",
            bottom: args.contains("--gallery-bottom"),
            middle: args.contains("--gallery-middle")
        )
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
                            onEscalate: { kind, cwd in
                                Task { @MainActor in
                                    await vm.escalateActiveSession(to: kind, cwd: cwd)
                                }
                            },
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
                            onEscalate: { kind, cwd in
                                Task { @MainActor in
                                    await vm.escalateActiveSession(to: kind, cwd: cwd)
                                }
                            },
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
                        onEscalate: { kind, cwd in
                            Task { @MainActor in
                                await vm.escalateActiveSession(to: kind, cwd: cwd)
                            }
                        },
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
                    SessionView(
                        engine: engine,
                        chromeStore: vm.sessionChromeStore,
                        telemetry: vm.sessionTelemetry,
                        vm: vm,
                        initialSensitivity: vm.trackpadSensitivity,
                        initialHaptics: vm.hapticFeedback
                    )
                    .id(ObjectIdentifier(engine))
                }
            } else {
                VStack(spacing: 0) {
                    Group {
                        switch selectedTab {
                        case .devices:
                            if useMinimal {
                                if vm.user == nil {
                                    MinimalWelcomeView(onOpenAssist: { selectedTab = .guestCode })
                                } else {
                                    MinimalHomeView(onOpenAssist: { selectedTab = .guestCode })
                                }
                            } else if vm.user == nil {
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
                            if useMinimal {
                                MinimalAssistView()
                            } else if useN4 {
                                N4GuestCodeView()
                            } else {
                                GuestCodeView()
                            }
                        case .settings:
                            if useMinimal {
                                MinimalMeView(
                                    onOpenSignIn: { selectedTab = .devices },
                                    onOpenAssist: { selectedTab = .guestCode },
                                    onSignedOut: { selectedTab = .devices }
                                )
                            } else if useN4 {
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
                    .animation(N4Motion.soft(reduced: reducedMotion), value: selectedTab)

                    if useMinimal {
                        MinimalBottomBar(selectedTab: $selectedTab, isLoggedIn: vm.user != nil)
                    } else if useN4 {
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
                    .transition(.move(edge: .bottom).combined(with: .opacity))
            }
        }
        .animation(N4Motion.snappy(reduced: reducedMotion), value: vm.toastMessage)
        .overlay {
            if let gallery = galleryLaunch {
                ThemeGalleryView(
                    preset: gallery.preset,
                    dark: gallery.dark,
                    scrollToBottom: gallery.bottom,
                    scrollToMiddle: gallery.middle
                )
                .ignoresSafeArea()
            }
        }
        .environment(\.deskPeerPalette, p)
        .environment(\.n4Palette, n4)
        .environment(\.deskPeerThemeStyle, themeStyle)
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
    @Environment(\.accessibilityReduceMotion) private var reducedMotion
    @Binding var selectedTab: AppTab
    let isLoggedIn: Bool

    private var items: [DeskPeerBarItem] {
        [
            DeskPeerBarItem(
                id: AppTab.devices.navigationID,
                label: isLoggedIn ? L10n.t("设备") : L10n.t("登录"),
                icon: isLoggedIn ? "desktopcomputer" : "person.crop.circle"
            ),
            DeskPeerBarItem(id: AppTab.guestCode.navigationID, label: L10n.t("远控码"), icon: "qrcode.viewfinder"),
            DeskPeerBarItem(id: AppTab.settings.navigationID, label: L10n.t("设置"), icon: "gearshape"),
        ]
    }

    var body: some View {
        DeskPeerBottomBarView(
            items: items,
            selected: selectedTab.navigationID,
            selectionAnimation: N4Motion.snappy(reduced: reducedMotion),
            pressAnimation: N4Motion.snappy(reduced: reducedMotion)
        ) { id in
            if let tab = AppTab(navigationID: id) {
                selectedTab = tab
            }
        }
        .background(
            // The shared flat bar only paints its content; the shell keeps the
            // surface under the bottom safe area for the legacy 12T chrome.
            p.surface.ignoresSafeArea(edges: .bottom)
        )
    }
}
