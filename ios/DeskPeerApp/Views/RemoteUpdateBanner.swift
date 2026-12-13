import DeskPeerCore
import SwiftUI

struct RemoteUpdateFleetBanner: View {
    @EnvironmentObject private var vm: AppViewModel
    @Environment(\.deskPeerPalette) private var p

    var body: some View {
        let summary = RemoteHostUpdatePolicy.summarize(
            devices: vm.devices,
            latestVersion: vm.latestKnownHostVersion
        )
        if summary.outdatedCount > 0 || summary.updatingCount > 0 {
            DeskPeerCard(highlighted: true, padding: 14) {
                VStack(alignment: .leading, spacing: 10) {
                    HStack(alignment: .center, spacing: 10) {
                        Image(systemName: "arrow.down.circle.fill")
                            .font(.system(size: 20, weight: .semibold))
                            .foregroundStyle(p.accent)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(bannerTitle(summary))
                                .font(.subheadline.weight(.semibold))
                                .foregroundStyle(p.textPrimary)
                                .fixedSize(horizontal: false, vertical: true)
                            Text(bannerSubtitle(summary))
                                .font(.caption)
                                .foregroundStyle(p.textSecondary)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                        Spacer(minLength: 0)
                    }
                    if summary.updatableOnlineCount > 0 {
                        let label = vm.remoteUpdateAllBusy
                            ? L10n.t("正在下发…")
                            : L10n.f("一键更新全部 (%ld)", summary.updatableOnlineCount)
                        DeskPeerButton(
                            label: label,
                            variant: .primary,
                            icon: "arrow.down.circle",
                            disabled: vm.remoteUpdateAllBusy
                        ) {
                            Task { await vm.triggerRemoteUpdateAll() }
                        }
                    } else if summary.updatingCount > 0 {
                        DeskPeerStatusPill(
                            label: L10n.f("正在更新 (%ld)", summary.updatingCount),
                            tint: p.accent
                        )
                    }
                }
            }
        }
    }

    private func bannerTitle(_ summary: RemoteUpdateFleetSummary) -> String {
        if summary.outdatedCount > 0 && !summary.targetVersion.isEmpty {
            return L10n.f("发现 %ld 台被控端有新版本（可更新至 v%@）", summary.outdatedCount, summary.targetVersion)
        }
        if summary.outdatedCount > 0 {
            return L10n.f("发现 %ld 台被控端有新版本", summary.outdatedCount)
        }
        return L10n.f("正在更新 %ld 台被控端…", summary.updatingCount)
    }

    private func bannerSubtitle(_ summary: RemoteUpdateFleetSummary) -> String {
        if summary.updatingCount > 0 && summary.updatableOnlineCount > 0 {
            return L10n.f("%ld 台更新中 · %ld 台在线支持一键更新", summary.updatingCount, summary.updatableOnlineCount)
        }
        if summary.updatingCount > 0 {
            return L10n.t("被控端完成签名校验并安装后会自动重启重连。")
        }
        if summary.updatableOnlineCount < summary.outdatedCount {
            return L10n.f("当前 %ld 台在线可直接更新；离线或包管理器安装的设备可稍后升级。", summary.updatableOnlineCount)
        }
        return L10n.t("全部待更新被控端均在线，可直接发起签名校验一键更新。")
    }
}

struct DeviceUpdateStatusPill: View {
    @Environment(\.deskPeerPalette) private var p
    let device: Device
    let latestHostVersion: String

    var body: some View {
        if device.isOwnedRemoteUpdateTarget {
            if let status = device.updateStatus {
                let label = remoteUpdatePhaseLabel(status)
                if !label.isEmpty {
                    let phase = status.phase.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
                    let tint = phase == "failed" ? p.danger : (phase == "up_to_date" ? p.success : p.accent)
                    DeskPeerStatusPill(label: label, showDot: status.isInFlight, tint: tint)
                }
            } else if RemoteHostUpdatePolicy.isOutdated(hostVersion: device.appVersion, latestVersion: latestHostVersion) {
                let ready = device.online && device.remoteUpdateCapable
                DeskPeerStatusPill(
                    label: ready ? L10n.t("可更新") : L10n.t("有新版本"),
                    showDot: ready,
                    tint: ready ? p.warning : p.textMuted
                )
            }
        }
    }
}

struct ConnectionSheetRemoteUpdateCard: View {
    @EnvironmentObject private var vm: AppViewModel
    @Environment(\.deskPeerPalette) private var p
    let deviceId: String
    let fallbackDevice: Device

    private var liveDevice: Device {
        vm.devices.first(where: { $0.id == deviceId }) ?? fallbackDevice
    }

    var body: some View {
        let device = liveDevice
        let latest = vm.latestKnownHostVersion
        let status = device.updateStatus
        let inFlight = status?.isInFlight == true
        let outdated = RemoteHostUpdatePolicy.isOutdated(hostVersion: device.appVersion, latestVersion: latest)
        if device.isOwnedRemoteUpdateTarget && (outdated || status != nil) {
            VStack(alignment: .leading, spacing: 8) {
                HStack(spacing: 8) {
                    let verText = device.appVersion.isEmpty ? L10n.t("旧版") : "v\(device.appVersion)"
                    let summary = (outdated && !latest.isEmpty) ? "\(verText) → v\(latest)" : verText
                    Text(L10n.f("被控端版本 · %@", summary))
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(p.textPrimary)
                    Spacer(minLength: 0)
                    DeviceUpdateStatusPill(device: device, latestHostVersion: latest)
                }
                let errMsg = (status?.error ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
                let phase = (status?.phase ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
                if !errMsg.isEmpty && (phase == "failed" || phase == "skipped") {
                    Text(errMsg)
                        .font(.caption)
                        .foregroundStyle(p.danger)
                } else if outdated && device.online && !device.remoteUpdateCapable && !inFlight {
                    Text(L10n.t("该被控端暂不支持远程一键更新，请先在其本机升级一次。"))
                        .font(.caption)
                        .foregroundStyle(p.textMuted)
                }
                if outdated && device.online && device.remoteUpdateCapable && !inFlight {
                    let busy = vm.remoteUpdateDeviceBusyIds.contains(device.id)
                    let btnLabel = busy
                        ? L10n.t("正在下发…")
                        : (latest.isEmpty ? L10n.t("更新被控端") : L10n.f("更新至 v%@", latest))
                    DeskPeerButton(
                        label: btnLabel,
                        variant: .secondary,
                        icon: "arrow.down.circle",
                        disabled: busy
                    ) {
                        Task { await vm.triggerRemoteDeviceUpdate(device) }
                    }
                }
            }
            .padding(12)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(p.surfaceAlt, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: 12, style: .continuous).stroke(p.border, lineWidth: 1))
        }
    }
}
