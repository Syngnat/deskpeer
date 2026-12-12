package top.syngnat.deskpeer.ui.design.components

import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import top.syngnat.deskpeer.ui.design.LocalThemeStyle
import top.syngnat.deskpeer.ui.design.ThemeStyle

/** Muted group heading used above settings cards and list sections. */
@Composable
fun SectionLabel(
    text: String,
    theme: ThemeStyle = LocalThemeStyle.current,
    modifier: Modifier = Modifier,
) {
    val recipe = theme.components.sectionLabel
    val role = recipe.textStyle ?: theme.text.caption
    Text(
        text = text,
        color = theme.colors.textMuted,
        fontSize = role.size,
        fontWeight = recipe.textStyle?.weight ?: FontWeight.SemiBold,
        modifier = modifier.padding(
            start = recipe.paddingStart,
            bottom = recipe.paddingBottom ?: theme.spacing.sm,
        ),
    )
}
