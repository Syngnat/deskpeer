import DeskPeerCore
import SwiftUI

struct N4OfflineWakeSection: View {
    @Environment(\.n4Palette) private var n4
    let device: Device
    let wolGateways: [Device]
    let onWake: (_ relayDeviceId: String?) -> Void

    @State private var selectedRelayId: String? = nil

    var body: some View {
        VStack(alignment: .leading, spacing: N4TokensGen.spaceS3) {
            DeskPeerCard(padding: N4TokensGen.spaceS4) {
                VStack(alignment: .leading, spacing: N4TokensGen.spaceS2) {
                    Text(L10n.t("目标电脑当前处于离线状态，可通过已绑定的局域网唤醒网关远程开机。"))
                        .font(.system(size: N4TokensGen.textSm))
                        .foregroundStyle(n4.textSecondary)
                    Text("MAC · \(device.macAddress)")
                        .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                        .foregroundStyle(n4.textMuted)
                    if device.isSelectedMacWireless {
                        Text(L10n.t("当前绑定的是无线网卡 MAC，大部分电脑关机后仅支持有线网口唤醒。"))
                            .font(.system(size: N4TokensGen.textXs))
                            .foregroundStyle(n4.warning)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }

            if !wolGateways.isEmpty {
                VStack(alignment: .leading, spacing: N4TokensGen.spaceS2) {
                    DeskPeerSectionLabel(text: L10n.t("唤醒网关"))
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: N4TokensGen.spaceS2) {
                            DeskPeerChip(
                                label: L10n.t("自动"),
                                selected: selectedRelayId == nil,
                                fullWidth: false
                            ) {
                                selectedRelayId = nil
                            }
                            ForEach(wolGateways) { gw in
                                let status = gw.online ? L10n.t("在线") : L10n.t("离线")
                                DeskPeerChip(
                                    label: "\(gw.name) · \(status)",
                                    selected: selectedRelayId == gw.id,
                                    fullWidth: false
                                ) {
                                    selectedRelayId = gw.id
                                }
                            }
                        }
                    }
                }
            }

            DeskPeerButton(
                label: L10n.t("远程唤醒电脑"),
                icon: "power",
                disabled: false
            ) {
                onWake(selectedRelayId)
            }
        }
    }
}
