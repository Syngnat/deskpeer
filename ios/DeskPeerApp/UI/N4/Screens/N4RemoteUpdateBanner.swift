import DeskPeerCore
import SwiftUI

func remoteUpdatePhaseLabel(_ status: DeviceUpdateStatus) -> String {
    switch status.phase.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
    case "queued":
        return L10n.t("排队中…")
    case "checking":
        return L10n.t("检查更新…")
    case "downloading":
        if status.progress > 0 {
            return L10n.f("更新中 %ld%%", status.progress)
        }
        return L10n.t("下载中…")
    case "installing":
        return L10n.t("安装中…")
    case "restarting":
        return L10n.t("重启中…")
    case "up_to_date":
        return L10n.t("已是最新")
    case "skipped":
        return L10n.t("会话中已跳过")
    case "failed":
        return L10n.t("更新失败")
    default:
        return ""
    }
}

struct N4RemoteUpdateFleetBanner: View {
    @EnvironmentObject private var vm: AppViewModel
    @Environment(\.n4Palette) private var n4

    var body: some View {
        let summary = RemoteHostUpdatePolicy.summarize(
            devices: vm.devices,
            latestVersion: vm.latestKnownHostVersion
        )
        if summary.outdatedCount > 0 || summary.updatingCount > 0 {
            DeskPeerCard(padding: N4TokensGen.spaceS4) {
                VStack(alignment: .leading, spacing: N4TokensGen.spaceS3) {
                    HStack(alignment: .center, spacing: N4TokensGen.spaceS3) {
                        Image(systemName: "arrow.down.circle.fill")
                            .font(.system(size: 20, weight: .semibold))
                            .foregroundStyle(n4.warning)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(bannerTitle(summary))
                                .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                                .foregroundStyle(n4.textPrimary)
                                .fixedSize(horizontal: false, vertical: true)
                            Text(bannerSubtitle(summary))
                                .font(.system(size: N4TokensGen.textXs))
                                .foregroundStyle(n4.textSecondary)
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
                            showDot: true,
                            foreground: n4.warning,
                            background: n4.warningSoft,
                            dotColor: n4.warning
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

struct N4DeviceUpdateBadge: View {
    @Environment(\.n4Palette) private var n4
    let device: Device
    let latestHostVersion: String

    var body: some View {
        if device.isOwnedRemoteUpdateTarget {
            if let status = device.updateStatus {
                let label = remoteUpdatePhaseLabel(status)
                if !label.isEmpty {
                    let phase = status.phase.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
                    let fg = phase == "failed" ? n4.danger : (phase == "up_to_date" ? n4.success : n4.warning)
                    let bg = phase == "failed" ? n4.dangerSoft : (phase == "up_to_date" ? n4.successSoft : n4.warningSoft)
                    DeskPeerStatusPill(
                        label: label,
                        showDot: status.isInFlight,
                        foreground: fg,
                        background: bg,
                        dotColor: status.isInFlight ? fg : nil
                    )
                }
            } else if RemoteHostUpdatePolicy.isOutdated(hostVersion: device.appVersion, latestVersion: latestHostVersion) {
                let ready = device.online && device.remoteUpdateCapable
                DeskPeerStatusPill(
                    label: ready ? L10n.t("可更新") : L10n.t("有新版本"),
                    showDot: ready,
                    foreground: ready ? n4.warning : n4.textMuted,
                    background: ready ? n4.warningSoft : n4.grooveStart,
                    dotColor: ready ? n4.warning : nil
                )
            }
        }
    }
}

struct N4ConnectionSheetRemoteUpdateCard: View {
    @EnvironmentObject private var vm: AppViewModel
    @Environment(\.n4Palette) private var n4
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
            DeskPeerCard(padding: N4TokensGen.spaceS3) {
                VStack(alignment: .leading, spacing: N4TokensGen.spaceS2) {
                    HStack(spacing: N4TokensGen.spaceS2) {
                        let verText = device.appVersion.isEmpty ? L10n.t("旧版") : "v\(device.appVersion)"
                        let summary = (outdated && !latest.isEmpty) ? "\(verText) → v\(latest)" : verText
                        Text(L10n.f("被控端版本 · %@", summary))
                            .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                            .foregroundStyle(n4.textPrimary)
                        Spacer(minLength: 0)
                        N4DeviceUpdateBadge(device: device, latestHostVersion: latest)
                    }
                    let errMsg = (status?.error ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
                    let phase = (status?.phase ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
                    if !errMsg.isEmpty && (phase == "failed" || phase == "skipped") {
                        Text(errMsg)
                            .font(.system(size: N4TokensGen.textXs))
                            .foregroundStyle(n4.danger)
                    } else if outdated && device.online && !device.remoteUpdateCapable && !inFlight {
                        Text(L10n.t("该被控端暂不支持远程一键更新，请先在其本机升级一次。"))
                            .font(.system(size: N4TokensGen.textXs))
                            .foregroundStyle(n4.textMuted)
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
            }
        }
    }
}
