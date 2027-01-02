import DeskPeerCore
import SwiftUI

struct MinimalConnectionSheet: View {
    @EnvironmentObject private var vm: AppViewModel
    @Environment(\.deskPeerPalette) private var p
    let device: Device
    let wolGateways: [Device]
    let onWake: (_ relayDeviceId: String?) -> Void
    let onConnect: (_ pin: String?, _ forceTurn: Bool, _ sessionKind: SessionKind) -> Void

    @State private var sessionKind: SessionKind = .desktop
    @State private var pin = ""
    @State private var forceTurn = false
    @State private var pinError = false
    @State private var selectedRelayId: String? = nil
    @FocusState private var pinFocused: Bool

    private var canWakeOffline: Bool {
        !device.online && !device.macAddress.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    private var connectTitle: String {
        switch sessionKind {
        case .files: return L10n.t("连接文件传输")
        case .agent: return L10n.t("连接 AI Agent")
        case .shell: return L10n.t("连接远程 Shell")
        case .desktop, .portForward: return pin.isEmpty ? L10n.t("立即连接") : L10n.t("使用 PIN 直连")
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
                Text(device.isWoLRelay ? device.name : L10n.f("连接 “%@”", device.name))
                    .font(.system(size: 20, weight: .bold))
                    .foregroundStyle(p.textPrimary)
                if device.isWoLRelay {
                    let verPart = device.appVersion.isEmpty ? "" : " · v\(device.appVersion)"
                    let statusLabel = device.online ? L10n.t("在线") : L10n.t("离线")
                    Text("\(device.platform.uppercased())\(verPart) · \(statusLabel)")
                        .font(.system(size: 12, design: .monospaced))
                        .foregroundStyle(p.textMuted)
                    hintRow(icon: "network", text: L10n.t("唤醒中继节点 · 仅用于跨公网唤醒局域网设备"))
                } else if !device.deviceCode.isEmpty {
                    Text(L10n.f("固定设备码：%@", RemoteCodeFormatter.format(device.deviceCode)))
                        .font(.system(size: 12, design: .monospaced))
                        .foregroundStyle(p.textMuted)
                }
                ConnectionSheetRemoteUpdateCard(deviceId: device.id, fallbackDevice: device)

                if !device.isWoLRelay {
                Text(L10n.t("会话模式"))
                    .font(.system(size: 12, weight: .semibold))
                    .foregroundStyle(p.textSecondary)
                    .padding(.top, 2)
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

                if sessionKind == .files {
                    hintRow(icon: "folder.badge.gearshape", text: L10n.t("零画面纯加密文件通道，支持双向浏览、文件夹上传下载与实时传输队列。"))
                } else if sessionKind == .agent {
                    hintRow(icon: "terminal", text: L10n.t("零画面纯加密通道，仅可调用白名单 AI Agent 与允许目录。"))
                } else if sessionKind == .shell {
                    hintRow(icon: "terminal", text: L10n.t("零画面远程命令行通道，支持切换主机 Shell 环境并收发剪贴板。"))
                }

                DeskPeerCard(variant: .inset, padding: 14, radius: 16) {
                    DeskPeerToggleRow(
                        isOn: $forceTurn,
                        title: L10n.t("强制使用 TURN 中继"),
                        subtitle: L10n.t("默认 P2P 直连，复杂网络下可开启手动中继。"),
                        variant: .native
                    )
                }

                VStack(alignment: .leading, spacing: 6) {
                    Text(L10n.t("无人值守 PIN（可选 6 位数字）"))
                        .font(.system(size: 12, weight: .semibold))
                        .foregroundStyle(p.textSecondary)
                    DeskPeerFieldChrome(focused: pinFocused) {
                        SecureField(L10n.t("留空直接免确认连接同账号设备"), text: $pin)
                            .keyboardType(.numberPad)
                            .focused($pinFocused)
                            .onChange(of: pin) { value in
                                pin = String(value.filter { $0 >= "0" && $0 <= "9" }.prefix(6))
                                pinError = false
                            }
                    }
                    if pinError {
                        Text(L10n.t("无人值守 PIN 必须为 6 位数字。"))
                            .font(.system(size: 12))
                            .foregroundStyle(p.danger)
                    }
                }

                if canWakeOffline {
                    if device.isSelectedMacWireless {
                        Text(L10n.t("当前绑定的是无线网卡 MAC，大部分电脑关机后仅支持有线网口唤醒。"))
                            .font(.system(size: 12))
                            .foregroundStyle(p.warning)
                    }
                    if !wolGateways.isEmpty {
                        VStack(alignment: .leading, spacing: 6) {
                            Text(L10n.t("唤醒网关"))
                                .font(.system(size: 12, weight: .semibold))
                                .foregroundStyle(p.textSecondary)
                            ScrollView(.horizontal, showsIndicators: false) {
                                HStack(spacing: 8) {
                                    DeskPeerChip(label: L10n.t("自动"), selected: selectedRelayId == nil, fullWidth: false) {
                                        selectedRelayId = nil
                                    }
                                    ForEach(wolGateways) { gw in
                                        let status = gw.online ? L10n.t("在线") : L10n.t("离线")
                                        DeskPeerChip(label: "\(gw.name) · \(status)", selected: selectedRelayId == gw.id, fullWidth: false) {
                                            selectedRelayId = gw.id
                                        }
                                    }
                                }
                            }
                        }
                    }
                    DeskPeerButton(
                        label: L10n.t("远程唤醒电脑"),
                        variant: .secondary,
                        icon: "power",
                        fullWidth: true
                    ) {
                        onWake(selectedRelayId)
                    }
                }

                DeskPeerButton(
                    label: connectTitle,
                    icon: connectIcon,
                    disabled: !device.online,
                    fullWidth: true
                ) {
                    if !pin.isEmpty && pin.count != 6 {
                        pinError = true
                    } else {
                        onConnect(pin.isEmpty ? nil : pin, forceTurn, sessionKind)
                    }
                }
                }
            }
            .padding(20)
        }
        .background(p.bg.ignoresSafeArea())
        .onAppear { forceTurn = vm.defaultTurn }
        .onChange(of: forceTurn) { newValue in
            if newValue != vm.defaultTurn {
                Task { await vm.setDefaultTurn(newValue) }
            }
        }
    }

    private func hintRow(icon: String, text: String) -> some View {
        HStack(spacing: 8) {
            Image(systemName: icon)
                .font(.system(size: 13, weight: .medium))
                .foregroundStyle(p.accent)
            Text(text)
                .font(.system(size: 12))
                .foregroundStyle(p.textSecondary)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 9)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(p.surfaceAlt, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
    }
}
