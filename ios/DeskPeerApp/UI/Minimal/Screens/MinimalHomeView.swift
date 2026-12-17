import DeskPeerCore
import SwiftUI

struct MinimalHomeView: View {
    @EnvironmentObject private var vm: AppViewModel
    @Environment(\.deskPeerPalette) private var p
    let onOpenAssist: () -> Void

    @State private var searching = false
    @State private var query = ""
    @State private var favoritesCollapsed = false
    @State private var onlineCollapsed = false
    @State private var offlineCollapsed = false
    @State private var selectedDevice: Device?
    @State private var showQrScanner = false
    @FocusState private var searchFocused: Bool

    private var devices: [Device] { vm.devices }
    private var computers: [Device] { devices.filter { !$0.isWoLRelay } }
    private var onlineCount: Int { computers.filter(\.online).count }

    private var favoriteDevices: [Device] {
        devices.filter(\.favorite).sorted { lhs, rhs in
            if lhs.online != rhs.online { return lhs.online }
            return lhs.name.localizedCaseInsensitiveCompare(rhs.name) == .orderedAscending
        }
    }

    private var onlineDevices: [Device] {
        devices.filter { $0.online && !$0.favorite }
            .sorted { $0.name.localizedCaseInsensitiveCompare($1.name) == .orderedAscending }
    }

    private var offlineDevices: [Device] {
        devices.filter { !$0.online && !$0.favorite }
            .sorted { $0.name.localizedCaseInsensitiveCompare($1.name) == .orderedAscending }
    }

    private var heroDevice: Device? {
        favoriteDevices.first { $0.online && $0.isRemoteControllable }
            ?? onlineDevices.first { $0.isRemoteControllable }
            ?? devices.first { $0.isRemoteControllable }
            ?? devices.first
    }

    private var trimmedQuery: String {
        query.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    }

    private var queryMatches: [Device] {
        guard !trimmedQuery.isEmpty else { return [] }
        return devices.filter { device in
            device.name.lowercased().contains(trimmedQuery) ||
                device.deviceCode.lowercased().contains(trimmedQuery) ||
                device.groupName.lowercased().contains(trimmedQuery) ||
                device.platform.lowercased().contains(trimmedQuery)
        }
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                headerRow
                if searching {
                    DeskPeerFieldChrome(focused: searchFocused) {
                        HStack(spacing: 8) {
                            Image(systemName: "magnifyingglass")
                                .font(.system(size: 14, weight: .medium))
                                .foregroundStyle(p.textMuted)
                            TextField(L10n.t("搜索设备名、分组或 9 位设备码…"), text: $query)
                                .focused($searchFocused)
                                .autocorrectionDisabled()
                                .textInputAutocapitalization(.never)
                        }
                    }
                }
                if !searching {
                    RemoteUpdateFleetBanner()
                    heroSection
                    quickTools
                }
                if searching && !trimmedQuery.isEmpty {
                    searchResults
                }
                if !searching || trimmedQuery.isEmpty {
                    deviceSections
                }
            }
            .padding(.horizontal, 20)
            .padding(.top, 10)
            .padding(.bottom, 26)
        }
        .background(p.bg.ignoresSafeArea())
        .refreshable {
            await vm.refreshDevicesAndPreferences()
        }
        .sheet(isPresented: $showQrScanner) {
            QrScannerSheet { payload in
                Task { await vm.approveQr(codeOrUri: payload) }
            }
        }
        .sheet(item: $selectedDevice) { device in
            MinimalConnectionSheet(
                device: device,
                wolGateways: devices.filter { $0.isWoLRelay },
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
        HStack(alignment: .center, spacing: 8) {
            VStack(alignment: .leading, spacing: 2) {
                Text(L10n.t("我的设备"))
                    .font(.system(size: 26, weight: .bold))
                    .foregroundStyle(p.textPrimary)
                    .lineLimit(1)
                Text(L10n.f("%ld 台在线 · 共 %ld 台设备", onlineCount, computers.count))
                    .font(.system(size: 12))
                    .foregroundStyle(p.textMuted)
                    .lineLimit(1)
            }
            Spacer(minLength: 0)
            DeskPeerButton(label: "", variant: .icon, icon: "magnifyingglass", fullWidth: false) {
                searching.toggle()
                if !searching {
                    query = ""
                    searchFocused = false
                } else {
                    searchFocused = true
                }
            }
            .accessibilityLabel(Text(L10n.t("搜索设备")))
            DeskPeerButton(label: "", variant: .icon, icon: "arrow.clockwise", fullWidth: false) {
                Task { await vm.refreshDevicesAndPreferences() }
            }
            .accessibilityLabel(Text(L10n.t("刷新")))
        }
    }

    @ViewBuilder
    private var heroSection: some View {
        if let device = heroDevice {
            heroCard(device)
        } else {
            emptyHero
        }
    }

    private func heroCard(_ device: Device) -> some View {
        let controllable = device.isRemoteControllable
        let active = controllable && device.online
        let shape = RoundedRectangle(cornerRadius: 18, style: .continuous)
        return ZStack(alignment: .bottomLeading) {
            Image(systemName: device.isMobilePlatform ? "iphone" : "desktopcomputer")
                .font(.system(size: 100, weight: .regular))
                .foregroundStyle(p.accent.opacity(0.16))
                .frame(maxWidth: .infinity, alignment: .trailing)
                .offset(x: 14)
            VStack(alignment: .leading, spacing: 3) {
                Text(device.name)
                    .font(.system(size: 21, weight: .bold))
                    .foregroundStyle(p.textPrimary)
                    .lineLimit(1)
                Text(minimalDeviceMetaText(device))
                    .font(.system(size: 12))
                    .foregroundStyle(p.textSecondary)
                    .lineLimit(1)
            }
            .padding(.leading, 16)
            .padding(.trailing, 78)
            .padding(.bottom, 16)
        }
        .frame(maxWidth: .infinity)
        .frame(height: 184)
        .background(p.accentSoft, in: shape)
        .overlay(shape.stroke(p.accentBorder, lineWidth: 1))
        .overlay(alignment: .topLeading) {
            DeskPeerStatusPill(
                label: statusLabel(device, controllable: controllable),
                showDot: true,
                foreground: p.textPrimary,
                background: p.surface,
                borderColor: p.border,
                dotColor: device.online ? p.success : p.textMuted
            )
            .padding(14)
        }
        .overlay(alignment: .bottomTrailing) {
            Button {
                openDevice(device)
            } label: {
                Image(systemName: controllable ? "play.fill" : "info.circle")
                    .font(.system(size: 18, weight: .semibold))
                    .foregroundStyle(active ? p.accentText : p.textMuted)
                    .frame(width: 46, height: 46)
                    .background(active ? p.accent : p.surface, in: Circle())
                    .overlay(Circle().stroke(active ? p.accent : p.border, lineWidth: 1))
            }
            .buttonStyle(.plain)
            .padding(16)
            .accessibilityLabel(controllable ? L10n.t("进入桌面") : L10n.t("管理设备"))
        }
        .contentShape(shape)
        .onTapGesture { openDevice(device) }
    }

    private var emptyHero: some View {
        DeskPeerCard(padding: 24, radius: 16) {
            Text(L10n.t("开始远控"))
                .font(.system(size: 21, weight: .bold))
                .foregroundStyle(p.textPrimary)
            Text(L10n.t("在电脑端安装并登录同一个 DeskPeer 账号后，设备会自动出现在此处。"))
                .font(.system(size: 12))
                .foregroundStyle(p.textSecondary)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.top, 6)
            HStack(spacing: 8) {
                DeskPeerButton(label: L10n.t("输入远控码"), icon: "link", action: onOpenAssist)
                DeskPeerButton(
                    label: L10n.t("刷新列表"),
                    variant: .secondary,
                    icon: "arrow.clockwise"
                ) {
                    Task { await vm.refreshDevicesAndPreferences() }
                }
            }
            .padding(.top, 16)
        }
    }

    private var quickTools: some View {
        HStack(spacing: 10) {
            MinimalQuickChip(icon: "link", label: L10n.t("输入远控码"), action: onOpenAssist)
            MinimalQuickChip(icon: "qrcode.viewfinder", label: L10n.t("扫码登录确认")) {
                showQrScanner = true
            }
            MinimalQuickChip(icon: "arrow.clockwise", label: L10n.t("刷新列表")) {
                Task { await vm.refreshDevicesAndPreferences() }
            }
        }
    }

    @ViewBuilder
    private var searchResults: some View {
        MinimalSectionHeader(title: L10n.f("搜索结果（%ld）", queryMatches.count))
        if queryMatches.isEmpty {
            DeskPeerCard(padding: 22, radius: 16) {
                Text(L10n.t("没有匹配的设备"))
                    .font(.system(size: 15, weight: .semibold))
                    .foregroundStyle(p.textPrimary)
                Text(L10n.t("换个名称或设备码试试。"))
                    .font(.system(size: 12))
                    .foregroundStyle(p.textSecondary)
                    .padding(.top, 4)
            }
        } else {
            ForEach(queryMatches) { device in
                deviceRow(device)
            }
        }
    }

    @ViewBuilder
    private var deviceSections: some View {
        if !favoriteDevices.isEmpty {
            MinimalSectionHeader(
                title: L10n.t("收藏设备"),
                count: favoriteDevices.count,
                expanded: !favoritesCollapsed
            ) {
                favoritesCollapsed.toggle()
            }
            if !favoritesCollapsed {
                ForEach(favoriteDevices) { device in
                    deviceRow(device)
                }
            }
        }
        if !onlineDevices.isEmpty {
            MinimalSectionHeader(
                title: L10n.t("在线设备"),
                count: onlineDevices.count,
                expanded: !onlineCollapsed
            ) {
                onlineCollapsed.toggle()
            }
            if !onlineCollapsed {
                ForEach(onlineDevices) { device in
                    deviceRow(device)
                }
            }
        }
        if !offlineDevices.isEmpty {
            MinimalSectionHeader(
                title: L10n.t("离线设备"),
                count: offlineDevices.count,
                expanded: !offlineCollapsed
            ) {
                offlineCollapsed.toggle()
            }
            if !offlineCollapsed {
                ForEach(offlineDevices) { device in
                    deviceRow(device)
                }
            }
        }
    }

    private func deviceRow(_ device: Device) -> some View {
        MinimalDeviceRow(
            device: device,
            onTap: { openDevice(device) },
            onToggleFavorite: { Task { await vm.toggleFavorite(device) } }
        )
    }

    private func statusLabel(_ device: Device, controllable: Bool) -> String {
        if !controllable { return L10n.t("控制器") }
        return device.online ? L10n.t("在线") : L10n.t("离线")
    }

    private func openDevice(_ device: Device) {
        if device.isWoLRelay {
            vm.showToast(L10n.t("唤醒中继节点 · 仅用于跨公网唤醒局域网设备"))
        } else if !device.isRemoteControllable {
            vm.showToast(L10n.t("暂不支持远程控制手机/平板端"))
        } else {
            selectedDevice = device
        }
    }
}
