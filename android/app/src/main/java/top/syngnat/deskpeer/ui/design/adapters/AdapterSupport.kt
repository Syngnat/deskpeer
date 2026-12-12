package top.syngnat.deskpeer.ui.design.adapters

import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.TextUnit
import top.syngnat.deskpeer.ui.design.ThemeColors
import top.syngnat.deskpeer.ui.design.ThemeText
import top.syngnat.deskpeer.ui.design.ThemeTones
import top.syngnat.deskpeer.ui.design.TextStyleRole
import top.syngnat.deskpeer.ui.design.ToneStyle

/** Builds the shared flat tone set from resolved semantic colors. */
internal fun flatTones(c: ThemeColors): ThemeTones = ThemeTones(
    neutral = ToneStyle(c.surfaceAlt, c.border, c.textSecondary, c.textMuted),
    success = ToneStyle(c.successSoft, c.success, c.success, c.success),
    warning = ToneStyle(c.warningSoft, c.warning, c.warning, c.warning),
    danger = ToneStyle(c.dangerSoft, c.danger, c.danger, c.danger),
    accent = ToneStyle(c.accentSoft, c.accentBorder, c.textPrimary, c.focusRing),
)

/** Builds a flat type scale from generated size/weight constants. */
internal fun flatText(
    titleSize: TextUnit,
    titleWeight: Int,
    bodySize: TextUnit,
    bodyWeight: Int,
    labelSize: TextUnit,
    labelWeight: Int,
    captionSize: TextUnit,
    captionWeight: Int,
    monoSize: TextUnit,
    monoWeight: Int,
): ThemeText = ThemeText(
    title = TextStyleRole(titleSize, FontWeight(titleWeight)),
    body = TextStyleRole(bodySize, FontWeight(bodyWeight)),
    label = TextStyleRole(labelSize, FontWeight(labelWeight)),
    caption = TextStyleRole(captionSize, FontWeight(captionWeight)),
    mono = TextStyleRole(monoSize, FontWeight(monoWeight)),
)
