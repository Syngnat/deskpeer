import DeskPeerCore
import SwiftUI

struct HomeView: View {
    @Environment(\.deskPeerPalette) private var p
    @EnvironmentObject private var vm: AppViewModel

    let onOpenGuest: () -> Void
    let onOpenSettings: () -> Void

    @State private var query = ""
    @State private var filter = 0 // 0=all, 1=online, 2=favorites
    @State private var selectedDevice: Device?
    @State private var showQrSheet = false

    private var computerDevices: [Device] {
        vm.devices.filter { !$0.isWoLRelay }
    }

    private var onlineCount: Int {
        computerDevices.filter(\.online).count
    }

    private var filteredDevices: [Device] {
        let q = query.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return vm.devices
            .filter { dev in
                let matchesFilter: Bool
                switch filter {
                case 1: matchesFilter = dev.online
                case 2: matchesFilter = dev.favorite
                default: matchesFilter = true
                }
                let matchesQuery = q.isEmpty
                    || dev.name.lowercased().contains(q)
                    || dev.groupName.lowercased().contains(q)
                    || dev.platform.lowercased().contains(q)
                    || dev.id.lowercased().contains(q)
                    || dev.lastIp.lowercased().contains(q)
                return matchesFilter && matchesQuery
            }
            .sorted { a, b in
                if a.favorite != b.favorite { return a.favorite }
                if a.online != b.online { return a.online }
                return a.name.localizedCaseInsensitiveCompare(b.name) == .orderedAscending
            }
    }

    var body: some View {
        VStack(spacing: 0) {
            // Top bar matching Android 12T HomeScreen
            HStack(spacing: 6) {
                BrandLockup(compact: true)
                Spacer()
                if let rtt = vm.signalRTTMs {
                    DeskPeerStatusPill(label: ApiClient.formatRttBadge(rttMs: rtt, edgePop: vm.signalEdgePop), tint: p.success)
                } else {
                    DeskPeerStatusPill(label: L10n.t("未连接"), tint: p.textMuted)
                }
                if vm.user != nil {
                    Button {
                        showQrSheet = true
                    } label: {
                        Image(systemName: "qrcode.viewfinder")
                            .font(.system(size: 18))
                            .foregroundStyle(p.accent)
                            .frame(width: 42, height: 42)
                    }
                    .buttonStyle(.plain)
                    .disabled(vm.isBusy)
                }
                Button {
                    Task { await vm.refreshDevicesAndPreferences() }
                } label: {
                    Image(systemName: "arrow.clockwise")
                        .font(.system(size: 17))
                        .foregroundStyle(p.textSecondary)
                        .frame(width: 42, height: 42)
                }
                .buttonStyle(.plain)
                .disabled(vm.isBusy)
                Button(action: onOpenSettings) {
                    ZStack {
                        Circle()
                            .fill(p.accentSoft)
                            .overlay(Circle().stroke(p.accentBorder, lineWidth: 1))
                        Text(String((vm.user?.email.first ?? "G")).uppercased())
                            .font(.caption.bold())
                            .foregroundStyle(p.accent)
                    }
                    .frame(width: 32, height: 32)
                    .frame(width: 42, height: 42)
                }
                .buttonStyle(.plain)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 10)

            if vm.isBusy {
                ProgressView()
                    .progressViewStyle(.linear)
                    .tint(p.accent)
            }

            ScrollView {
                // Grouped into <= 8-child blocks for iOS 16 TupleView stack safety (L-166, L-169).
                VStack(alignment: .leading, spacing: 0) {
                    Group {
                        Text(L10n.t("我的设备"))
                        .font(.system(size: 26, weight: .semibold))
                        .foregroundStyle(p.textPrimary)
                    Spacer().frame(height: 4)
                    Text(computerDevices.isEmpty ? L10n.t("暂无可用电脑") : "\(onlineCount) / \(computerDevices.count)")
                        .font(.subheadline)
                        .foregroundStyle(p.textSecondary)

                    Spacer().frame(height: 16)

                    // Highlighted QuickCodePanel matching Android
                    Button(action: onOpenGuest) {
                        DeskPeerCard(highlighted: true, padding: 0) {
                            HStack(spacing: 11) {
                                ZStack {
                                    RoundedRectangle(cornerRadius: 11, style: .continuous)
                                        .fill(p.accentSoft)
                                        .overlay(RoundedRectangle(cornerRadius: 11, style: .continuous).stroke(p.accentBorder, lineWidth: 1))
                                    Image(systemName: "qrcode.viewfinder")
                                        .font(.system(size: 18))
                                        .foregroundStyle(p.accent)
                                }
                                .frame(width: 38, height: 38)
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(L10n.t("输入远控码"))
                                        .font(.subheadline.weight(.semibold))
                                        .foregroundStyle(p.textPrimary)
                                    Text(L10n.t("无需账号即可通过 9 位远控码或固定设备码发起远程协助。"))
                                        .font(.caption)
                                        .foregroundStyle(p.textSecondary)
                                        .lineLimit(1)
                                }
                                Spacer()
                                Image(systemName: "arrow.right")
                                    .font(.caption.weight(.semibold))
                                    .foregroundStyle(p.accent)
                            }
                            .padding(.horizontal, 14)
                            .padding(.vertical, 13)
                        }
                    }
                    .buttonStyle(.plain)

                    Spacer().frame(height: 12)
                    RemoteUpdateFleetBanner()
                    Spacer().frame(height: 12)
                    }

                    Group {
                        // Search field + Filter chips
                    DeskPeerFieldChrome(label: L10n.t("搜索设备名、分组或 9 位设备码…")) {
                        HStack(spacing: 8) {
                            Image(systemName: "magnifyingglass")
                                .foregroundStyle(p.textMuted)
                            TextField(L10n.t("搜索设备名、分组或 9 位设备码…"), text: $query)
                                .textInputAutocapitalization(.never)
                                .autocorrectionDisabled()
                        }
                    }

                    Spacer().frame(height: 10)

                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: 8) {
                            filterChip(title: L10n.f("全部 (%ld)", vm.devices.count), selected: filter == 0) { filter = 0 }
                            filterChip(title: L10n.f("在线 (%ld)", onlineCount), selected: filter == 1) { filter = 1 }
                            filterChip(title: L10n.f("常用 (%ld)", vm.devices.filter(\.favorite).count), selected: filter == 2) { filter = 2 }
                        }
                    }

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
                    }

                    Group {
                        HStack {
                        DeskPeerSectionLabel(text: L10n.t("我的设备"))
                        Spacer()
                        if !filteredDevices.isEmpty {
                            Text("\(filteredDevices.count)")
                                .font(.caption.weight(.medium))
                                .foregroundStyle(p.textMuted)
                        }
                    }

                    Spacer().frame(height: 8)

                    if filteredDevices.isEmpty {
                        DeskPeerCard(padding: 22) {
                            ZStack {
                                RoundedRectangle(cornerRadius: 14, style: .continuous)
                                    .fill(p.accentSoft)
                                Image(systemName: "desktopcomputer")
                                    .font(.title3)
                                    .foregroundStyle(p.accent)
                            }
                            .frame(width: 46, height: 46)
                            Spacer().frame(height: 16)
                            Text(L10n.t("暂无可用电脑"))
                                .font(.headline.bold())
                                .foregroundStyle(p.textPrimary)
                            Spacer().frame(height: 7)
                            Text(L10n.t("在电脑端安装并登录同一个 DeskPeer 账号后，设备会自动出现在此处。"))
                                .font(.subheadline)
                                .foregroundStyle(p.textSecondary)
                        }
                    } else {
                        DeskPeerCard(padding: 0) {
                            ForEach(Array(filteredDevices.enumerated()), id: \.element.id) { index, device in
                                deviceRow(device)
                                if index < filteredDevices.count - 1 {
                                    Rectangle()
                                        .fill(p.border)
                                        .frame(height: 1)
                                }
                            }
                        }
                    }

                    Spacer().frame(height: 20)
                    }
                }
                .padding(.horizontal, 20)
                .padding(.top, 8)
            }
            .refreshable {
                await vm.refreshDevicesAndPreferences()
            }
        }
        .background(p.bg.ignoresSafeArea())
        .sheet(item: $selectedDevice) { device in
            ConnectionSheetView(
                device: device,
                wolGateways: vm.devices.filter { $0.isWoLRelay },
                onWake: { target, relayDeviceId in
                    selectedDevice = nil
                    Task { await vm.wakeDevice(target, relayDeviceId: relayDeviceId) }
                },
                onConnect: { selected, pin, useTurn, kind in
                    selectedDevice = nil
                    Task {
                        await vm.connectToDevice(selected, pin: pin, forceTurn: useTurn, sessionKind: kind)
                    }
                }
            )
            .environment(\.deskPeerPalette, p)
            .environmentObject(vm)
        }
        .sheet(isPresented: $showQrSheet) {
            QrScannerSheet { payload in
                Task { await vm.approveQr(codeOrUri: payload) }
            }
            .environment(\.deskPeerPalette, p)
        }
    }

    private func filterChip(title: String, selected: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(title)
                .font(.caption.weight(.semibold))
                .lineLimit(1)
                .fixedSize(horizontal: true, vertical: false)
                .padding(.horizontal, 14)
                .frame(minHeight: 40)
                .background(selected ? p.accentSoft : p.surface)
                .foregroundStyle(selected ? p.accent : p.textSecondary)
                .clipShape(Capsule())
                .overlay(Capsule().stroke(selected ? p.accentBorder : p.border, lineWidth: 1))
        }
        .buttonStyle(.plain)
    }

    private func deviceRow(_ device: Device) -> some View {
        let online = device.online
        let fp = device.fingerprintShort()
        let fpDisplay = fp == "UNVERIFIED" ? fp : String(fp.prefix(9))
        let platformLabel = platformName(device.platform)
        let controllable = device.isRemoteControllable

        return HStack(spacing: 11) {
            ZStack {
                RoundedRectangle(cornerRadius: 11, style: .continuous)
                    .fill(online ? p.accentSoft : p.surfaceAlt)
                    .overlay(
                        RoundedRectangle(cornerRadius: 11, style: .continuous)
                            .stroke(online ? p.accentBorder : p.border, lineWidth: 1)
                    )
                Image(systemName: device.isWoLRelay ? "network" : (device.isMobilePlatform ? "iphone" : "desktopcomputer"))
                    .font(.system(size: 18))
                    .foregroundStyle(online ? p.accent : p.textMuted)
            }
            .frame(width: 40, height: 40)

            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text(device.name)
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(p.textPrimary)
                        .lineLimit(1)
                    if !device.groupName.isEmpty {
                        Text(device.groupName)
                            .font(.caption2.weight(.medium))
                            .foregroundStyle(p.amethyst)
                            .lineLimit(1)
                            .padding(.horizontal, 6)
                            .padding(.vertical, 2)
                            .background(p.amethystSoft)
                            .clipShape(Capsule())
                    }
                }
                HStack(spacing: 6) {
                    Circle()
                        .fill(online ? p.success : p.textMuted)
                        .frame(width: 6, height: 6)
                    let canWake = !online && controllable && !device.macAddress.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                    let statusText = device.isWoLRelay
                        ? L10n.t("WoL 网关")
                        : (!controllable
                            ? (online ? L10n.t("在线") : L10n.t("离线"))
                            : (online ? L10n.t("连接") : (canWake ? L10n.t("唤醒") : L10n.t("离线"))))
                    Text(statusText)
                        .font(.caption.weight(.medium))
                        .foregroundStyle(online ? p.success : (canWake ? p.accent : p.textMuted))
                    let verPart = device.appVersion.isEmpty ? "" : " · v\(device.appVersion)"
                    Text(device.isWoLRelay ? "· \(platformLabel)\(verPart)" : (controllable ? "· \(platformLabel)\(verPart) · \(fpDisplay)" : "· \(platformLabel) · \(L10n.t("不可用"))"))
                        .font(.caption)
                        .foregroundStyle(p.textMuted)
                        .lineLimit(1)
                }
                DeviceUpdateStatusPill(device: device, latestHostVersion: vm.latestKnownHostVersion)
            }
            .frame(maxWidth: .infinity, alignment: .leading)

            Button {
                Task { await vm.toggleFavorite(device) }
            } label: {
                Image(systemName: device.favorite ? "star.fill" : "star")
                    .font(.system(size: 18))
                    .foregroundStyle(device.favorite ? p.accent : p.textMuted)
                    .frame(width: 42, height: 42)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            if controllable {
                Image(systemName: "arrow.right")
                    .font(.caption)
                    .foregroundStyle(p.textMuted)
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 12)
        .contentShape(Rectangle())
        .onTapGesture {
            if device.isWoLRelay || controllable {
                selectedDevice = device
            } else {
                vm.showToast(L10n.t("手机/平板暂不支持被远程控制"))
            }
        }
    }

    private func platformName(_ raw: String) -> String {
        switch raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "windows": return "Windows"
        case "darwin", "macos": return "macOS"
        case "linux": return "Linux"
        case "android": return "Android"
        case "ios": return "iOS"
        default: return L10n.t("设备")
        }
    }
}

private struct ConnectionSheetView: View {
    @Environment(\.deskPeerPalette) private var p
    @EnvironmentObject private var vm: AppViewModel

    let device: Device
    let wolGateways: [Device]
    let onWake: (Device, String?) -> Void
    let onConnect: (Device, String?, Bool, SessionKind) -> Void

    @State private var sessionKind: SessionKind = .desktop
    @State private var pinMode = false
    @State private var pinInput = ""
    @State private var pinError: String?
    @State private var forceTurn = false
    @State private var selectedRelayId: String? = nil

    private var directConnectTitle: String {
        switch sessionKind {
        case .files: return L10n.t("连接文件传输")
        case .agent: return L10n.t("连接 AI Agent")
        case .shell: return L10n.t("连接远程 Shell")
        case .desktop, .portForward: return L10n.t("立即连接")
        }
    }

    private var directConnectIcon: String {
        switch sessionKind {
        case .desktop, .portForward: return "desktopcomputer"
        case .files: return "folder.badge.gearshape"
        case .agent, .shell: return "terminal"
        }
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                DeskPeerSectionLabel(text: device.isWoLRelay ? L10n.t("WoL 网关") : L10n.t("会话模式"))
                Text(device.isWoLRelay ? device.name : L10n.f("连接 “%@”", device.name))
                    .font(.title3.weight(.semibold))
                    .foregroundStyle(p.textPrimary)
                if device.isWoLRelay {
                    let verPart = device.appVersion.isEmpty ? "" : " · v\(device.appVersion)"
                    let statusLabel = device.online ? L10n.t("在线") : L10n.t("离线")
                    Text("\(device.platform.uppercased())\(verPart) · \(statusLabel)")
                        .font(.caption.monospaced())
                        .foregroundStyle(p.textMuted)
                    Text(L10n.t("唤醒中继节点 · 仅用于跨公网唤醒局域网设备"))
                        .font(.subheadline)
                        .foregroundStyle(p.textSecondary)
                } else {
                    let formattedDeviceCode = RemoteCodeFormatter.format(device.deviceCode)
                    if !formattedDeviceCode.isEmpty {
                        Text(L10n.f("固定设备码：%@", formattedDeviceCode))
                            .font(.caption.monospaced())
                            .foregroundStyle(p.textSecondary)
                    }
                }
                ConnectionSheetRemoteUpdateCard(deviceId: device.id, fallbackDevice: device)

                let canWakeOffline = !device.online && !device.macAddress.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                if device.isWoLRelay {
                    EmptyView()
                } else if canWakeOffline {
                    VStack(alignment: .leading, spacing: 6) {
                        Text(L10n.t("目标电脑当前处于离线状态，可通过已绑定的局域网唤醒网关远程开机。"))
                            .font(.subheadline)
                            .foregroundStyle(p.textSecondary)
                        Text("MAC · \(device.macAddress)")
                            .font(.caption.monospaced())
                            .foregroundStyle(p.textMuted)
                        if device.isSelectedMacWireless {
                            Text(L10n.t("当前绑定的是无线网卡 MAC，大部分电脑关机后仅支持有线网口唤醒。"))
                                .font(.caption)
                                .foregroundStyle(p.warning)
                        }
                    }
                    .padding(14)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(p.surfaceAlt)
                    .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
                    .overlay(RoundedRectangle(cornerRadius: 14, style: .continuous).stroke(p.border, lineWidth: 1))

                    if !wolGateways.isEmpty {
                        DeskPeerSectionLabel(text: L10n.t("唤醒网关"))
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

                    DeskPeerButton(label: L10n.t("远程唤醒电脑"), variant: .primary, icon: "power") {
                        onWake(device, selectedRelayId)
                    }
                } else {
                SessionKindGridPicker(selection: $sessionKind)
                if sessionKind == .files {
                    Text(L10n.t("零画面纯加密文件通道，支持双向浏览、文件夹上传下载与实时传输队列。"))
                        .font(.caption)
                        .foregroundStyle(p.textSecondary)
                } else if sessionKind == .agent {
                    Text(L10n.t("零画面纯加密通道，仅可调用白名单 AI Agent 与允许目录。"))
                        .font(.caption)
                        .foregroundStyle(p.textSecondary)
                } else if sessionKind == .shell {
                    Text(L10n.t("零画面远程命令行通道，支持切换主机 Shell 环境并收发剪贴板。"))
                        .font(.caption)
                        .foregroundStyle(p.textSecondary)
                }

                // TURN switch card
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
                .padding(.horizontal, 14)
                .padding(.vertical, 10)
                .background(p.surfaceAlt)
                .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
                .overlay(RoundedRectangle(cornerRadius: 14, style: .continuous).stroke(p.border, lineWidth: 1))

                connectionOption(
                    icon: directConnectIcon,
                    title: directConnectTitle,
                    bodyText: L10n.t("留空直接免确认连接同账号设备"),
                    actionTitle: directConnectTitle,
                    selected: false
                ) {
                    onConnect(device, nil, forceTurn, sessionKind)
                }
                .disabled(!device.online)
                .opacity(device.online ? 1 : 0.5)

                connectionOption(
                    icon: "key.fill",
                    title: L10n.t("无人值守 PIN"),
                    bodyText: L10n.t("无人值守 PIN（可选 6 位数字）"),
                    actionTitle: L10n.t("使用 PIN 直连"),
                    selected: pinMode
                ) {
                    pinMode = true
                }
                .disabled(!device.online)
                .opacity(device.online ? 1 : 0.5)

                if pinMode && device.online {
                    DeskPeerFieldChrome(label: L10n.t("无人值守 PIN"), error: pinError) {
                        SecureField(L10n.t("6 位数字 PIN"), text: $pinInput)
                            .keyboardType(.numberPad)
                            .onChange(of: pinInput) { newVal in
                                let filtered = String(newVal.filter { $0 >= "0" && $0 <= "9" }.prefix(6))
                                if filtered != newVal {
                                    pinInput = filtered
                                }
                                pinError = nil
                            }
                    }
                    Text(L10n.t("6 位 PIN 使用对方设备公钥端到端加密，服务器无法读取明文。"))
                        .font(.caption)
                        .foregroundStyle(p.textMuted)

                    DeskPeerButton(label: L10n.t("使用 PIN 直连"), variant: .primary) {
                        if pinInput.count != 6 {
                            pinError = L10n.t("无人值守 PIN 必须为 6 位数字。")
                        } else {
                            onConnect(device, pinInput, forceTurn, sessionKind)
                        }
                    }
                }
                }
            }
            .padding(22)
        }
        .background(p.surface.ignoresSafeArea())
        .onAppear {
            forceTurn = vm.defaultTurn
            if device.authPolicy.lowercased() == "pin" {
                pinMode = true
            }
        }
        .onChange(of: forceTurn) { newValue in
            if newValue != vm.defaultTurn {
                Task { await vm.setDefaultTurn(newValue) }
            }
        }
        .presentationDetents([.medium, .large])
    }

    private func connectionOption(
        icon: String,
        title: String,
        bodyText: String,
        actionTitle: String,
        selected: Bool,
        action: @escaping () -> Void
    ) -> some View {
        let shape = RoundedRectangle(cornerRadius: 16, style: .continuous)
        return Button(action: action) {
            HStack(spacing: 12) {
                ZStack {
                    RoundedRectangle(cornerRadius: 12, style: .continuous)
                        .fill(p.surface)
                    Image(systemName: icon)
                        .font(.system(size: 18))
                        .foregroundStyle(p.accent)
                }
                .frame(width: 38, height: 38)

                VStack(alignment: .leading, spacing: 4) {
                    Text(title)
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(p.textPrimary)
                    Text(bodyText)
                        .font(.caption)
                        .foregroundStyle(p.textSecondary)
                        .multilineTextAlignment(.leading)
                    Text(actionTitle)
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(p.accent)
                        .padding(.top, 2)
                }
                Spacer()
                Image(systemName: "arrow.right")
                    .font(.caption)
                    .foregroundStyle(p.textMuted)
            }
            .padding(15)
            .background(selected ? p.accentSoft : p.surfaceAlt)
            .clipShape(shape)
            .overlay(shape.stroke(selected ? p.accentBorder : p.border, lineWidth: 1))
        }
        .buttonStyle(.plain)
    }
}
