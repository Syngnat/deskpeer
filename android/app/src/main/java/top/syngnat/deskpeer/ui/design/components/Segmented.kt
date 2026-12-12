package top.syngnat.deskpeer.ui.design.components

import androidx.compose.animation.core.FiniteAnimationSpec
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.ui.design.LocalThemeStyle
import top.syngnat.deskpeer.ui.design.SurfaceRole
import top.syngnat.deskpeer.ui.design.ThemeStyle

@Immutable
data class SegmentItem(
    val label: String,
    val icon: ImageVector? = null,
    val badge: String? = null,
    val disabled: Boolean = false,
)

@Composable
fun Segmented(
    items: List<SegmentItem>,
    selectedIndex: Int,
    onSelect: (Int) -> Unit,
    theme: ThemeStyle = LocalThemeStyle.current,
    modifier: Modifier = Modifier,
    fullWidth: Boolean? = null,
    height: Dp? = null,
    disabled: Boolean = false,
    inactiveColor: Color? = null,
    thumbAnimationSpec: FiniteAnimationSpec<Dp>? = null,
) {
    if (items.isEmpty()) return
    val recipe = theme.components.segmented
    val track = theme.surface(SurfaceRole.Groove)
    val thumb = theme.surface(SurfaceRole.Thumb)
    val safeIndex = selectedIndex.coerceIn(0, items.lastIndex)
    val resolvedFullWidth = fullWidth ?: recipe.fullWidth
    val widthModifier = if (resolvedFullWidth) Modifier.fillMaxWidth() else Modifier
    val reduced = rememberReducedMotion()
    val haptic = LocalHapticFeedback.current
    val selectionSpec = thumbAnimationSpec
        ?: recipe.selectionStiffness?.let { pressSpec<Dp>(it, reduced) }
    val resolvedInactiveColor = inactiveColor ?: recipe.inactiveColor
    BoxWithConstraints(
        modifier = modifier
            .then(widthModifier)
            .height(height ?: recipe.height ?: 44.dp)
            .themeSurface(style = track, theme = theme, cornerRadius = track.radius)
            .padding(4.dp),
    ) {
        val slotWidth = maxWidth / items.size
        val thumbOffset by animateDpAsState(
            targetValue = slotWidth * safeIndex,
            animationSpec = selectionSpec ?: tween(durationMillis = 180),
            label = "segment_thumb",
        )
        Box(
            modifier = Modifier
                .offset(x = thumbOffset)
                .width(slotWidth)
                .fillMaxHeight()
                .themeSurface(style = thumb, theme = theme, cornerRadius = thumb.radius),
        )
        Row(modifier = Modifier.fillMaxSize()) {
            items.forEachIndexed { index, item ->
                SegmentCell(
                    item = item,
                    selected = index == safeIndex,
                    theme = theme,
                    enabled = !disabled,
                    inactiveColor = resolvedInactiveColor,
                    onClick = {
                        if (index != safeIndex) {
                            if (recipe.hapticOnSelect) {
                                haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                            }
                            onSelect(index)
                        }
                    },
                )
            }
        }
    }
}

@Composable
private fun RowScope.SegmentCell(
    item: SegmentItem,
    selected: Boolean,
    theme: ThemeStyle,
    enabled: Boolean,
    inactiveColor: Color?,
    onClick: () -> Unit,
) {
    val interaction = remember { MutableInteractionSource() }
    val state = rememberInteractionUiState(interaction)
    val itemEnabled = enabled && !item.disabled
    val hover = theme.surface(SurfaceRole.ListRow)
    var cell = Modifier
        .weight(1f)
        .fillMaxHeight()
    if (!selected && state.hovered && itemEnabled) {
        cell = cell.themeSurface(hover, theme, hovered = true, cornerRadius = theme.radii.sm)
    }
    cell = cell.clickable(
        interactionSource = interaction,
        indication = null,
        enabled = itemEnabled,
        role = Role.Tab,
        onClick = onClick,
    )
    Box(
        modifier = cell.padding(horizontal = theme.spacing.sm),
        contentAlignment = Alignment.Center,
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(theme.spacing.xs),
        ) {
            if (item.icon != null) {
                Icon(
                    imageVector = item.icon,
                    contentDescription = null,
                    tint = segmentForeground(theme, selected, state.hovered, itemEnabled, inactiveColor),
                    modifier = Modifier.size(16.dp),
                )
            }
            Text(
                text = item.label,
                color = segmentForeground(theme, selected, state.hovered, itemEnabled, inactiveColor),
                fontSize = theme.text.label.size,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (item.badge != null) {
                SegmentBadge(item.badge, selected, theme)
            }
        }
    }
}

private fun segmentForeground(
    theme: ThemeStyle,
    selected: Boolean,
    hovered: Boolean,
    enabled: Boolean,
    inactiveColor: Color?,
): Color = when {
    !enabled -> theme.colors.textMuted
    selected || hovered -> theme.colors.textPrimary
    else -> inactiveColor ?: theme.colors.textSecondary
}

@Composable
private fun SegmentBadge(text: String, selected: Boolean, theme: ThemeStyle) {
    Box(
        modifier = Modifier
            .clip(RoundedCornerShape(theme.radii.pill))
            .background(if (selected) theme.colors.primaryFill else theme.colors.keycap)
            .padding(PaddingValues(horizontal = theme.spacing.xs, vertical = 1.dp)),
    ) {
        Text(
            text = text,
            color = if (selected) theme.colors.textOnPrimary else theme.colors.textSecondary,
            fontSize = theme.text.caption.size,
            fontWeight = FontWeight.SemiBold,
            maxLines = 1,
        )
    }
}
