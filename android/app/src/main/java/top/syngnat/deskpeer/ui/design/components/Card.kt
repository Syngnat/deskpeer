package top.syngnat.deskpeer.ui.design.components

import androidx.compose.animation.animateContentSize
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.spring
import androidx.compose.foundation.LocalIndication
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.Dp
import top.syngnat.deskpeer.ui.design.CardRecipe
import top.syngnat.deskpeer.ui.design.LocalThemeStyle
import top.syngnat.deskpeer.ui.design.SurfaceRole
import top.syngnat.deskpeer.ui.design.SurfaceStyle
import top.syngnat.deskpeer.ui.design.ThemeStyle

enum class CardVariant { Base, Hero, Inset }

private fun cardSurface(theme: ThemeStyle, variant: CardVariant): SurfaceStyle = when (variant) {
    CardVariant.Base -> theme.surface(SurfaceRole.Card)
    CardVariant.Hero -> theme.surface(SurfaceRole.Hero)
    CardVariant.Inset -> theme.surface(SurfaceRole.Groove)
}

private fun cardPadding(theme: ThemeStyle, variant: CardVariant): Dp = when (variant) {
    CardVariant.Base -> theme.spacing.lg
    CardVariant.Hero -> theme.spacing.xl
    CardVariant.Inset -> theme.spacing.md
}

/**
 * Themed container. [fill]/[borderColor] are migration overrides so legacy
 * wrappers can keep a palette color that predates the token surface; when both
 * are null the semantic surface recipe is used unchanged.
 */
@Composable
fun Card(
    theme: ThemeStyle = LocalThemeStyle.current,
    modifier: Modifier = Modifier,
    variant: CardVariant = CardVariant.Base,
    padding: Dp? = null,
    gap: Dp? = null,
    radius: Dp? = null,
    fill: Color? = null,
    borderColor: Color? = null,
    fillWidth: Boolean? = null,
    showRipple: Boolean? = null,
    showFocusRing: Boolean? = null,
    contentModifier: Modifier = Modifier,
    onClick: (() -> Unit)? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    val recipe = if (variant == CardVariant.Base) theme.components.cardBase else CardRecipe()
    val base = cardSurface(theme, variant)
    val resolvedFill = fill ?: recipe.fill
    val resolvedBorder = borderColor ?: recipe.borderColor
    val surface = if (resolvedFill == null && resolvedBorder == null) {
        base
    } else {
        base.copy(
            fill = resolvedFill ?: base.fill,
            fillEnd = resolvedFill ?: base.fillEnd,
            hoverFill = resolvedFill ?: base.hoverFill,
            hoverFillEnd = resolvedFill ?: base.hoverFillEnd,
            border = resolvedBorder ?: base.border,
            borderEnd = resolvedBorder ?: base.borderEnd,
            hoverBorder = resolvedBorder ?: base.hoverBorder,
            hoverBorderEnd = resolvedBorder ?: base.hoverBorderEnd,
            borderStops = if (resolvedBorder != null) emptyList() else base.borderStops,
            hoverBorderStops = if (resolvedBorder != null) emptyList() else base.hoverBorderStops,
        )
    }
    val resolvedFillWidth = fillWidth ?: recipe.fillWidth ?: true
    val resolvedRipple = showRipple ?: recipe.showRipple ?: false
    val resolvedFocusRing = showFocusRing ?: recipe.showFocusRing ?: true
    val interaction = remember { MutableInteractionSource() }
    val state = rememberInteractionUiState(interaction)
    var surfaceModifier = modifier
        .then(if (resolvedFillWidth) Modifier.fillMaxWidth() else Modifier)
        .themeSurface(
            style = surface,
            theme = theme,
            hovered = state.hovered && onClick != null,
            pressed = state.pressed && onClick != null,
            focused = resolvedFocusRing && state.focused && onClick != null,
            cornerRadius = radius ?: recipe.radius ?: surface.radius,
        )
    if (recipe.animateContent) {
        surfaceModifier = surfaceModifier.animateContentSize(
            animationSpec = spring(
                dampingRatio = Spring.DampingRatioNoBouncy,
                stiffness = recipe.contentStiffness ?: Spring.StiffnessMediumLow,
            ),
        )
    }
    if (onClick != null) {
        surfaceModifier = surfaceModifier.clickable(
            interactionSource = interaction,
            indication = if (resolvedRipple) LocalIndication.current else null,
            role = Role.Button,
            onClick = onClick,
        )
    }
    Column(
        modifier = surfaceModifier
            .then(contentModifier)
            .padding(padding ?: recipe.padding ?: cardPadding(theme, variant)),
        verticalArrangement = Arrangement.spacedBy(gap ?: recipe.gap ?: theme.spacing.sm),
        content = content,
    )
}
