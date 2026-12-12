import DeskPeerCore
import SwiftUI

/// Settings card that switches the app UI language. The choice is persisted locally and synced with the account.
struct N4LanguageSection: View {
    @EnvironmentObject private var vm: AppViewModel
    @Environment(\.n4Palette) private var n4

    private let options: [AppLanguage] = [.system, .zhHans, .english]

    var body: some View {
        DeskPeerCard(padding: N4TokensGen.spaceS4) {
            DeskPeerSectionLabel(text: L10n.t("界面语言（账号同步）"))
            DeskPeerSegmented(
                items: [L10n.t("跟随系统"), L10n.t("简体中文"), "English"]
                    .map { DeskPeerSegmentItem($0) },
                selected: options.firstIndex(of: vm.appLanguage) ?? 0
            ) { idx in
                guard options.indices.contains(idx) else { return }
                Task { await vm.setAppLanguage(options[idx]) }
            }
            Spacer().frame(height: N4TokensGen.spaceS2)
            Text(L10n.t("修改后立即生效，并与同账号的桌面端、安卓端保持一致。"))
                .font(.system(size: N4TokensGen.textXs))
                .foregroundStyle(n4.textMuted)
        }
    }
}
