package top.syngnat.deskpeer.ui.design.components

import androidx.compose.animation.core.FiniteAnimationSpec
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.ui.design.LocalThemeStyle
import top.syngnat.deskpeer.ui.design.ShadowStyle
import top.syngnat.deskpeer.ui.design.SurfaceRole
import top.syngnat.deskpeer.ui.design.SurfaceStyle
import top.syngnat.deskpeer.ui.design.TextStyleRole
import top.syngnat.deskpeer.ui.design.ThemeStyle

enum class ButtonVariant { Primary, Secondary, Danger, DangerSolid }

/** How a loading indicator relates to the label. */
enum class ButtonLoadingMode {
    /** Spinner centered over a width-preserving, hidden label. */
    Overlay,

    /** Spinner replaces the leading icon while the label stays visible. */
    Inline,
}

private data class ButtonLook(
    val surface: SurfaceStyle,
    val foreground: Color,
    val labelWeight: FontWeight,
)

private fun buttonLook(theme: ThemeStyle, variant: ButtonVariant): ButtonLook = when (variant) {
    ButtonVariant.Primary -> ButtonLook(
        surface = theme.surface(SurfaceRole.Primary),
        foreground = theme.surface(SurfaceRole.Primary).content,
        labelWeight = FontWeight.SemiBold,
    )
    ButtonVariant.Secondary -> ButtonLook(
        surface = theme.surface(SurfaceRole.Keycap),
        foreground = theme.colors.textPrimary,
        labelWeight = FontWeight.Medium,
    )
    ButtonVariant.Danger -> ButtonLook(
        surface = theme.surface(SurfaceRole.Danger),
        foreground = theme.colors.danger,
        labelWeight = FontWeight.SemiBold,
    )
    ButtonVariant.DangerSolid -> ButtonLook(
        surface = theme.surface(SurfaceRole.DangerSolid),
        foreground = theme.surface(SurfaceRole.DangerSolid).content,
        labelWeight = FontWeight.SemiBold,
    )
}

@Composable
fun Button(
    label: String,
    theme: ThemeStyle = LocalThemeStyle.current,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    variant: ButtonVariant = ButtonVariant.Primary,
    icon: ImageVector? = null,
    trailingIcon: ImageVector? = null,
    height: Dp? = null,
    /** When set, the button grows past this minimum instead of fixing [height]. */
    minHeight: Dp? = null,
    paddingHorizontal: Dp? = null,
    paddingVertical: Dp? = null,
    radius: Dp? = null,
    textStyle: TextStyleRole? = null,
    iconSize: Dp? = null,
    gap: Dp? = null,
    disabled: Boolean = false,
    loading: Boolean = false,
    loadingSize: Dp? = null,
    loadingMode: ButtonLoadingMode? = null,
    fullWidth: Boolean? = null,
    disabledAlpha: Float? = null,
    interactionSource: MutableInteractionSource? = null,
    pressedShadows: List<ShadowStyle>? = null,
    pressedShadowSpec: FiniteAnimationSpec<Float>? = null,
    shadowsEnabled: Boolean = true,
    focusRing: Boolean? = null,
    surfaceOverride: SurfaceStyle? = null,
    foregroundColor: Color? = null,
    contentDescription: String? = null,
    iconOnly: Boolean = false,
    role: Role = Role.Button,
    isSelected: Boolean? = null,
) {
    val recipe = theme.components.button(variant)
    val look = buttonLook(theme, variant)
    val recipeSurface = (if (disabled) recipe.disabledSurface else null) ?: recipe.surface ?: look.surface
    val baseSurface = surfaceOverride ?: recipeSurface
    val surface = if (disabled && recipe.disabledSurface == null && recipe.disabledFillAlpha != null) {
        val alpha = recipe.disabledFillAlpha
        baseSurface.copy(
            fill = baseSurface.fill.copy(alpha = baseSurface.fill.alpha * alpha),
            fillEnd = baseSurface.fillEnd.copy(alpha = baseSurface.fillEnd.alpha * alpha),
            hoverFill = baseSurface.hoverFill.copy(alpha = baseSurface.hoverFill.alpha * alpha),
            hoverFillEnd = baseSurface.hoverFillEnd.copy(alpha = baseSurface.hoverFillEnd.alpha * alpha),
        )
    } else {
        baseSurface
    }
    val baseForeground = foregroundColor ?: recipe.foreground ?: look.foreground
    val foreground = if (disabled) recipe.disabledForeground ?: baseForeground else baseForeground
    val iconTint = recipe.iconTint ?: foreground
    val resolvedInteraction = interactionSource ?: remember { MutableInteractionSource() }
    val state = rememberInteractionUiState(resolvedInteraction)
    val resolvedTextStyle = textStyle ?: recipe.textStyle
    val labelRole = resolvedTextStyle ?: if (variant == ButtonVariant.Primary || variant == ButtonVariant.Secondary) {
        theme.text.body
    } else {
        theme.text.label
    }
    val labelWeight = resolvedTextStyle?.weight ?: look.labelWeight
    val padH = paddingHorizontal ?: recipe.paddingHorizontal ?: theme.spacing.lg
    val padV = paddingVertical ?: recipe.paddingVertical ?: theme.spacing.sm
    val iconGap = gap ?: recipe.gap ?: theme.spacing.sm
    val resolvedIconSize = iconSize ?: recipe.iconSize ?: 18.dp
    val resolvedLoadingSize = loadingSize ?: recipe.loadingSize ?: 20.dp
    val resolvedLoadingMode = loadingMode ?: recipe.loadingMode ?: ButtonLoadingMode.Overlay
    val resolvedFullWidth = fullWidth ?: recipe.fullWidth
    val resolvedFocusRing = focusRing ?: recipe.focusRing ?: true
    val enabled = !disabled && !loading
    val reduced = rememberReducedMotion()
    val haptic = LocalHapticFeedback.current
    val activePress = state.pressed && enabled
    val springStiffness = recipe.pressStiffness ?: Spring.StiffnessMediumLow
    val pressScale by animateFloatAsState(
        targetValue = if (activePress) recipe.pressScale ?: 1f else 1f,
        animationSpec = pressSpec(springStiffness, reduced),
        label = "button_press_scale",
    )
    val pressDip by animateDpAsState(
        targetValue = if (activePress) recipe.pressDip ?: 0.dp else 0.dp,
        animationSpec = pressSpec(springStiffness, reduced),
        label = "button_press_dip",
    )
    val widthModifier = if (resolvedFullWidth) Modifier.fillMaxWidth() else Modifier
    var container = modifier.then(widthModifier)
    val resolvedMinHeight = minHeight ?: recipe.minHeight.takeIf { height == null }
    container = if (resolvedMinHeight != null) {
        container.defaultMinSize(minHeight = resolvedMinHeight)
    } else {
        container.height(height ?: recipe.height ?: 48.dp)
    }
    if (recipe.pressScale != null || recipe.pressDip != null) {
        container = container.graphicsLayer {
            scaleX = pressScale
            scaleY = pressScale
            translationY = pressDip.toPx()
        }
    }
    container = container
        .alpha(if (disabled) disabledAlpha ?: recipe.disabledAlpha ?: DISABLED_ALPHA else 1f)
        .themeSurface(
            style = surface,
            theme = theme,
            hovered = state.hovered,
            pressed = state.pressed,
            focused = state.focused && resolvedFocusRing,
            cornerRadius = radius ?: recipe.radius ?: surface.radius,
            pressedShadows = pressedShadows ?: recipe.pressedShadows,
            pressedShadowSpec = pressedShadowSpec ?: recipe.pressStiffness?.let { pressSpec<Float>(it, reduced) },
            shadowsEnabled = shadowsEnabled && !(recipe.hideShadowsWhenDisabled && disabled),
        )
        .clickable(
            interactionSource = resolvedInteraction,
            indication = null,
            enabled = enabled,
            role = role,
            onClick = {
                if (recipe.hapticOnClick) {
                    haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                }
                onClick()
            },
        )
        .padding(horizontal = padH, vertical = padV)
    val desc = contentDescription
    if (desc != null || isSelected != null) {
        container = container.semantics {
            if (desc != null) this.contentDescription = desc
            if (isSelected != null) this.selected = isSelected == true
        }
    }
    Box(
        modifier = container,
        contentAlignment = Alignment.Center,
    ) {
        Row(
            modifier = Modifier.alpha(if (loading && resolvedLoadingMode == ButtonLoadingMode.Overlay) 0f else 1f),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.Center,
        ) {
            if (loading && resolvedLoadingMode == ButtonLoadingMode.Inline) {
                CircularProgressIndicator(
                    modifier = Modifier.size(resolvedLoadingSize),
                    color = foreground,
                    strokeWidth = 2.dp,
                )
                Spacer(Modifier.size(iconGap))
            } else if (icon != null) {
                Icon(icon, contentDescription = null, tint = iconTint, modifier = Modifier.size(resolvedIconSize))
                Spacer(Modifier.size(iconGap))
            }
            if (!iconOnly) {
                Text(
                    text = label,
                    color = foreground,
                    fontSize = labelRole.size,
                    fontWeight = labelWeight,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            if (trailingIcon != null) {
                Spacer(Modifier.size(iconGap))
                Icon(
                    trailingIcon,
                    contentDescription = null,
                    tint = theme.colors.textMuted,
                    modifier = Modifier.size(resolvedIconSize - 2.dp),
                )
            }
        }
        if (loading && resolvedLoadingMode == ButtonLoadingMode.Overlay) {
            CircularProgressIndicator(
                modifier = Modifier.size(resolvedLoadingSize),
                color = foreground,
                strokeWidth = 2.dp,
            )
        }
    }
}
