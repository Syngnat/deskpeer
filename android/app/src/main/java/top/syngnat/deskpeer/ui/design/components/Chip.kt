package top.syngnat.deskpeer.ui.design.components

import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.ui.design.LocalThemeStyle
import top.syngnat.deskpeer.ui.design.SurfaceRole
import top.syngnat.deskpeer.ui.design.TextStyleRole
import top.syngnat.deskpeer.ui.design.ThemeStyle

/**
 * Selectable pill chip. Colors and geometry come from the active theme's chip
 * recipe, falling back to semantic surface roles when the theme has none.
 */
@Composable
fun Chip(
    text: String,
    selected: Boolean,
    modifier: Modifier = Modifier,
    theme: ThemeStyle = LocalThemeStyle.current,
    onClick: () -> Unit,
) {
    val recipe = theme.components.chip
    val fill = (if (selected) recipe.selectedFill else recipe.unselectedFill)
        ?: if (selected) theme.colors.accentSoft else theme.colors.surfaceAlt
    val border = (if (selected) recipe.selectedBorder else recipe.unselectedBorder)
        ?: if (selected) theme.colors.accentBorder else theme.colors.border
    val foreground = (if (selected) recipe.selectedForeground else recipe.unselectedForeground)
        ?: if (selected) theme.colors.accent else theme.colors.textSecondary
    val borderWidth = recipe.borderWidth ?: 1.dp
    val base = theme.surface(SurfaceRole.Keycap)
    val surface = base.copy(
        fill = fill,
        fillEnd = fill,
        hoverFill = fill,
        hoverFillEnd = fill,
        border = border,
        borderEnd = border,
        hoverBorder = border,
        hoverBorderEnd = border,
        borderStops = emptyList(),
        hoverBorderStops = emptyList(),
        borderWidth = borderWidth,
        hoverBorderWidth = borderWidth,
        radius = recipe.radius ?: base.radius,
        content = foreground,
    )
    Button(
        label = text,
        theme = theme,
        onClick = onClick,
        modifier = modifier,
        variant = ButtonVariant.Secondary,
        minHeight = recipe.minHeight ?: 38.dp,
        paddingHorizontal = recipe.paddingHorizontal ?: theme.spacing.md,
        paddingVertical = recipe.paddingVertical ?: theme.spacing.sm,
        textStyle = recipe.textStyle ?: TextStyleRole(theme.text.caption.size, FontWeight.SemiBold),
        fullWidth = false,
        focusRing = false,
        surfaceOverride = surface,
        foregroundColor = foreground,
        role = Role.Tab,
        isSelected = selected,
    )
}
