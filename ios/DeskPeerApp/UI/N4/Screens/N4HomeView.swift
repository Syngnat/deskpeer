import DeskPeerCore
import SwiftUI

struct N4HomeView: View {
    @EnvironmentObject private var vm: AppViewModel
    @Environment(\.n4Palette) private var n4
    let onOpenGuest: () -> Void

    @State private var searchQuery = ""
    @State private var filterTab = 0
    @State private var selectedDevice: Device?
    @State private var showQrScanner = false
    @FocusState private var searchFocused: Bool

    private var filteredDevices: [Device] {
        let q = searchQuery.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return vm.devices.filter { d in
            let matchesFilter: Bool
            switch filterTab {
            case 1: matchesFilter = d.online
            case 2: matchesFilter = d.favorite
            default: matchesFilter = true
            }
            let matchesQuery = q.isEmpty ||
                d.name.lowercased().contains(q) ||
                d.deviceCode.lowercased().contains(q) ||
                d.groupName.lowercased().contains(q)
            return matchesFilter && matchesQuery
        }
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: N4TokensGen.spaceS3) {
                headerRow
                N4RemoteUpdateFleetBanner()
                DeskPeerFieldChrome(label: "", focused: searchFocused) {
                    HStack(spacing: N4TokensGen.spaceS2) {
                        Image(systemName: "magnifyingglass")
                            .font(.system(size: 14, weight: .medium))
                            .foregroundStyle(n4.textMuted)
                        TextField(L10n.t("搜索设备名、分组或 9 位设备码…"), text: $searchQuery)
                            .focused($searchFocused)
                    }
                }
                let onlineCount = vm.devices.filter { !$0.isWoLRelay && $0.online }.count
                let favCount = vm.devices.filter(\.favorite).count
                DeskPeerSegmented(
                    items: [L10n.f("全部 (%ld)", vm.devices.count), L10n.f("在线 (%ld)", onlineCount), L10n.f("常用 (%ld)", favCount)]
                        .map { DeskPeerSegmentItem($0) },
                    selected: filterTab
                ) { filterTab = $0 }

                if filteredDevices.isEmpty {
                    emptyStateCard
                } else {
                    LazyVStack(spacing: N4TokensGen.spaceS3) {
                        ForEach(filteredDevices) { device in
                            deviceCard(device)
                        }
                    }
                }
            }
            .padding(.horizontal, N4TokensGen.spaceS4)
            .padding(.vertical, N4TokensGen.spaceS3)
        }
        .refreshable {
            await vm.refreshDevicesAndPreferences()
        }
        .background(n4.canvasBg.ignoresSafeArea())
        .sheet(isPresented: $showQrScanner) {
            QrScannerSheet { payload in
                Task { await vm.approveQr(codeOrUri: payload) }
            }
        }
        .sheet(item: $selectedDevice) { device in
            N4ConnectionPrepSheet(
                device: device,
                wolGateways: vm.devices.filter { $0.isWoLRelay },
                onWake: { relayDeviceId in
                    selectedDevice = nil
                    Task { await vm.wakeDevice(device, relayDeviceId: relayDeviceId) }
                },
                onConnect: { pin, forceTurn, sessionKind in
                    selectedDevice = nil
                    Task {
                        await vm.connectToDevice(device, pin: pin, forceTurn: forceTurn, sessionKind: sessionKind)
                    }
                }
            )
            .presentationDetents([.medium, .large])
        }
    }

    private var headerRow: some View {
        HStack(spacing: N4TokensGen.spaceS2) {
            N4BrandMark(size: 34)
            Text(L10n.t("我的设备"))
                .font(.system(size: N4TokensGen.textLg, weight: .bold))
                .foregroundStyle(n4.textPrimary)
            Spacer()
            let rtt = vm.signalRTTMs.map { ApiClient.formatRttBadge(rttMs: $0, edgePop: vm.signalEdgePop) } ?? L10n.t("未连接")
            DeskPeerStatusPill(
                label: rtt,
                showDot: true,
                foreground: vm.signalRTTMs != nil ? n4.success : n4.textMuted,
                background: vm.signalRTTMs != nil ? n4.successSoft : n4.grooveStart,
                dotColor: vm.signalRTTMs != nil ? n4.successIndicator : n4.textMuted
            )
            Button { showQrScanner = true } label: {
                Image(systemName: "qrcode.viewfinder")
                    .font(.system(size: 17, weight: .medium))
                    .foregroundStyle(n4.textPrimary)
                    .frame(width: 34, height: 34)
            }
            .buttonStyle(.plain)
            Button {
                Task { await vm.refreshDevicesAndPreferences() }
            } label: {
                Image(systemName: "arrow.clockwise")
                    .font(.system(size: 16, weight: .medium))
                    .foregroundStyle(n4.textPrimary)
                    .frame(width: 34, height: 34)
            }
            .buttonStyle(.plain)
        }
    }

    private var emptyStateCard: some View {
        DeskPeerCard(variant: .hero, padding: N4TokensGen.spaceS5) {
            VStack(spacing: N4TokensGen.spaceS2) {
                Image(systemName: "desktopcomputer")
                    .font(.system(size: 32))
                    .foregroundStyle(n4.textMuted)
                Text(L10n.t("暂无可用电脑"))
                    .font(.system(size: N4TokensGen.textMd, weight: .semibold))
                    .foregroundStyle(n4.textPrimary)
                Text(L10n.t("在电脑端安装并登录同一个 DeskPeer 账号后，设备会自动出现在此处。"))
                    .font(.system(size: N4TokensGen.textSm))
                    .foregroundStyle(n4.textSecondary)
                    .multilineTextAlignment(.center)
                Spacer().frame(height: N4TokensGen.spaceS2)
                HStack(spacing: N4TokensGen.spaceS2) {
                    DeskPeerButton(label: L10n.t("刷新列表"), variant: .secondary) {
                        Task { await vm.refreshDevicesAndPreferences() }
                    }
                    DeskPeerButton(label: L10n.t("输入远控码"), action: onOpenGuest)
                }
            }
            .frame(maxWidth: .infinity)
        }
    }

    private func deviceCard(_ device: Device) -> some View {
        DeskPeerCard(padding: N4TokensGen.spaceS4) {
            HStack(spacing: N4TokensGen.spaceS3) {
                let badgeShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
                let iconName = device.isWoLRelay ? "network" : (device.isMobilePlatform ? "iphone" : "desktopcomputer")
                Image(systemName: iconName)
                    .font(.system(size: 18, weight: .medium))
                    .foregroundStyle(device.online ? n4.textPrimary : n4.textMuted)
                    .frame(width: 40, height: 40)
                    .background(n4.keycapGradient, in: badgeShape)
                    .overlay(badgeShape.stroke(n4.chamferGradient(n4.chamferKeycap), lineWidth: n4.rimWidth))

                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: 6) {
                        Circle()
                            .fill(device.online ? n4.successIndicator : n4.textMuted)
                            .frame(width: 8, height: 8)
                        Text(device.name)
                            .font(.system(size: N4TokensGen.textBase, weight: .semibold))
                            .foregroundStyle(n4.textPrimary)
                            .lineLimit(1)
                    }
                    let formatted = RemoteCodeFormatter.format(device.deviceCode)
                    let codeLabel = formatted.isEmpty ? L10n.t("已绑定") : formatted
                    let verPart = device.appVersion.isEmpty ? "" : " · v\(device.appVersion)"
                    Text("\(device.platform.uppercased())\(verPart) · \(codeLabel)")
                        .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                        .foregroundStyle(n4.textMuted)
                        .lineLimit(1)
                    N4DeviceUpdateBadge(device: device, latestHostVersion: vm.latestKnownHostVersion)
                }
                Spacer()
                Button {
                    Task { await vm.toggleFavorite(device) }
                } label: {
                    Image(systemName: device.favorite ? "star.fill" : "star")
                        .foregroundStyle(device.favorite ? n4.warning : n4.textMuted)
                        .frame(width: 32, height: 32)
                }
                .buttonStyle(.plain)

                let canWake = !device.online && device.isRemoteControllable && !device.macAddress.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                let pillTitle = device.isWoLRelay
                    ? L10n.t("WoL 网关")
                    : (!device.isRemoteControllable
                        ? (device.online ? L10n.t("在线") : L10n.t("离线"))
                        : (device.online ? L10n.t("连接") : (canWake ? L10n.t("唤醒") : L10n.t("离线"))))
                let pillActive = device.isRemoteControllable && (device.online || canWake)
                let passiveOnline = !device.isRemoteControllable && device.online
                DeskPeerStatusPill(
                    label: pillTitle,
                    showDot: passiveOnline,
                    foreground: pillActive ? n4.textOnPrimary : (passiveOnline ? n4.success : n4.textMuted),
                    background: pillActive ? n4.primaryStart : (passiveOnline ? n4.successSoft : n4.grooveStart),
                    dotColor: passiveOnline ? n4.successIndicator : nil
                )
            }
            .contentShape(Rectangle())
            .onTapGesture {
                if device.isWoLRelay || device.isRemoteControllable {
                    selectedDevice = device
                } else {
                    vm.showToast(L10n.t("暂不支持远程控制手机/平板端"))
                }
            }
        }
    }
}

private struct N4ConnectionPrepSheet: View {
    @EnvironmentObject private var vm: AppViewModel
    @Environment(\.n4Palette) private var n4
    let device: Device
    let wolGateways: [Device]
    let onWake: (_ relayDeviceId: String?) -> Void
    let onConnect: (_ pin: String?, _ forceTurn: Bool, _ sessionKind: SessionKind) -> Void

    @State private var sessionKind: SessionKind = .desktop
    @State private var pin = ""
    @State private var forceTurn = false
    @State private var pinError = false
    @FocusState private var pinFocused: Bool

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: N4TokensGen.spaceS3) {
                Text(device.isWoLRelay ? device.name : L10n.f("连接 “%@”", device.name))
                    .font(.system(size: N4TokensGen.textLg, weight: .bold))
                    .foregroundStyle(n4.textPrimary)
                if device.isWoLRelay {
                    let verPart = device.appVersion.isEmpty ? "" : " · v\(device.appVersion)"
                    let statusLabel = device.online ? L10n.t("在线") : L10n.t("离线")
                    Text("\(device.platform.uppercased())\(verPart) · \(statusLabel)")
                        .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                        .foregroundStyle(n4.textMuted)
                    Text(L10n.t("唤醒中继节点 · 仅用于跨公网唤醒局域网设备"))
                        .font(.system(size: N4TokensGen.textSm))
                        .foregroundStyle(n4.textSecondary)
                } else if !device.deviceCode.isEmpty {
                    Text(L10n.f("固定设备码：%@", RemoteCodeFormatter.format(device.deviceCode)))
                        .font(.system(size: N4TokensGen.textSm, design: .monospaced))
                        .foregroundStyle(n4.textSecondary)
                }
                N4ConnectionSheetRemoteUpdateCard(deviceId: device.id, fallbackDevice: device)

                let canWakeOffline = !device.online && !device.macAddress.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                if device.isWoLRelay {
                    EmptyView()
                } else if canWakeOffline {
                    N4OfflineWakeSection(
                        device: device,
                        wolGateways: wolGateways,
                        onWake: onWake
                    )
                } else {
                DeskPeerSectionLabel(text: L10n.t("会话模式"))
                N4SessionKindPicker(selection: $sessionKind)

                if sessionKind == .files {
                    Text(L10n.t("零画面纯加密文件通道，支持双向浏览、文件夹上传下载与实时传输队列。"))
                        .font(.system(size: N4TokensGen.textXs))
                        .foregroundStyle(n4.textSecondary)
                } else if sessionKind == .agent {
                    Text(L10n.t("零画面纯加密通道，仅可调用白名单 AI Agent 与允许目录。"))
                        .font(.system(size: N4TokensGen.textXs))
                        .foregroundStyle(n4.textSecondary)
                } else if sessionKind == .shell {
                    Text(L10n.t("零画面远程命令行通道，支持切换主机 Shell 环境并收发剪贴板。"))
                        .font(.system(size: N4TokensGen.textXs))
                        .foregroundStyle(n4.textSecondary)
                }

                DeskPeerFieldChrome(label: L10n.t("无人值守 PIN（可选 6 位数字）"), focused: pinFocused, isError: pinError) {
                    SecureField(L10n.t("留空直接免确认连接同账号设备"), text: $pin)
                        .keyboardType(.numberPad)
                        .focused($pinFocused)
                        .onChange(of: pin) { val in
                            pin = String(val.filter { $0 >= "0" && $0 <= "9" }.prefix(6))
                            pinError = false
                        }
                }
                if pinError {
                    Text(L10n.t("无人值守 PIN 必须为 6 位数字。"))
                        .font(.system(size: N4TokensGen.textXs))
                        .foregroundStyle(n4.danger)
                }

                if sessionKind == .desktop {
                    DeskPeerSectionLabel(text: L10n.t("默认指针模式"))
                    DeskPeerSegmented(
                        items: [L10n.t("虚拟鼠标指针"), L10n.t("屏幕直接触控")]
                            .map { DeskPeerSegmentItem($0) },
                        selected: vm.defaultPointerMode == "virtual_mouse" ? 0 : 1
                    ) { idx in
                        vm.setDefaultPointerMode(idx == 0 ? "virtual_mouse" : "direct_touch")
                    }
                }

                DeskPeerToggleRow(
                    isOn: $forceTurn,
                    title: L10n.t("强制使用 TURN 中继"),
                    subtitle: L10n.t("默认 P2P 直连，复杂网络下可开启手动中继。"),
                    variant: .plain,
                    accessibilityValueText: forceTurn ? L10n.t("开") : L10n.t("关")
                )

                let connectTitle: String = {
                    switch sessionKind {
                    case .files:
                        return L10n.t("连接文件传输")
                    case .agent:
                        return L10n.t("连接 AI Agent")
                    case .shell:
                        return L10n.t("连接远程 Shell")
                    case .desktop, .portForward:
                        return pin.isEmpty ? L10n.t("立即连接") : L10n.t("使用 PIN 直连")
                    }
                }()
                let connectIcon: String = {
                    switch sessionKind {
                    case .desktop, .portForward: return "arrow.right"
                    case .files: return "folder.badge.gearshape"
                    case .agent, .shell: return "terminal"
                    }
                }()
                DeskPeerButton(
                    label: connectTitle,
                    icon: connectIcon,
                    disabled: !device.online
                ) {
                    if !pin.isEmpty && pin.count != 6 {
                        pinError = true
                    } else {
                        onConnect(pin.isEmpty ? nil : pin, forceTurn, sessionKind)
                    }
                }
                }
            }
            .padding(N4TokensGen.spaceS5)
        }
        .background(n4.canvasBg.ignoresSafeArea())
        .onAppear { forceTurn = vm.defaultTurn }
        .onChange(of: forceTurn) { newValue in
            if newValue != vm.defaultTurn {
                Task { await vm.setDefaultTurn(newValue) }
            }
        }
    }
}
