package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.height
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.i18n.AppLanguage
import top.syngnat.deskpeer.ui.design.components.Card as DesignCard
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.SectionLabel as DesignSectionLabel
import top.syngnat.deskpeer.ui.design.components.Segmented as DesignSegmented
import top.syngnat.deskpeer.ui.design.components.SegmentItem

/** Settings card that switches the app UI language; the choice is saved and synced with the account. */
@Composable
fun N4LanguageSection(
    language: String,
    onSelect: (String) -> Unit,
) {
    val n4 = LocalN4Palette.current
    val tags = listOf(AppLanguage.SYSTEM, AppLanguage.ZH_HANS, AppLanguage.EN)
    DesignCard(padding = N4TokensGen.SpaceS4, gap = 0.dp) {
        DesignSectionLabel(
            text = stringResource(R.string.settings_language_title),
        )
        DesignSegmented(
            items = listOf(
                SegmentItem(label = stringResource(R.string.settings_language_system)),
                SegmentItem(label = stringResource(R.string.settings_language_zh)),
                SegmentItem(label = stringResource(R.string.settings_language_en)),
            ),
            selectedIndex = tags.indexOf(AppLanguage.normalize(language)).coerceAtLeast(0),
            onSelect = { idx -> tags.getOrNull(idx)?.let(onSelect) },
        )
        Spacer(Modifier.height(N4TokensGen.SpaceS2))
        Text(
            text = stringResource(R.string.settings_language_hint),
            color = n4.textMuted,
            fontSize = N4TokensGen.TextXs,
        )
    }
}
