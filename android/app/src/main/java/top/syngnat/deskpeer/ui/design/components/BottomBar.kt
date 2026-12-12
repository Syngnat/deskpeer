package top.syngnat.deskpeer.ui.design.components

import androidx.compose.animation.core.FiniteAnimationSpec
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.spring
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.ui.design.LocalThemeStyle
import top.syngnat.deskpeer.ui.design.SurfaceRole
import top.syngnat.deskpeer.ui.design.SurfaceStyle
import top.syngnat.deskpeer.ui.design.TextStyleRole
import top.syngnat.deskpeer.ui.design.ThemeStyle

@Immutable
data class BottomBarItem(
    val id: String,
    val label: String,
    val icon: ImageVector,
    val badge: String? = null,
)

/**
 * Navigation bar shared by every theme. [floating] renders the ceramic dock
 * with a spring-gliding thumb; the flat layout renders an attached bar with an
 * optional divider and underline indicator. Presets adjust colors, geometry
 * and label weights through the override parameters.
 */
@Composable
fun BottomBar(
    items: List<BottomBarItem>,
    selectedId: String,
    onSelect: (String) -> Unit,
    theme: ThemeStyle = LocalThemeStyle.current,
    modifier: Modifier = Modifier,
    floating: Boolean? = null,
    height: Dp? = null,
    containerStyle: SurfaceStyle? = null,
    thumbStyle: SurfaceStyle? = null,
    containerColor: Color? = null,
    dividerColor: Color? = null,
    selectedColor: Color? = null,
    inactiveColor: Color? = null,
    iconSize: Dp? = null,
    labelStyle: TextStyleRole? = null,
    selectedLabelWeight: FontWeight? = null,
    unselectedLabelWeight: FontWeight? = null,
    itemMinHeight: Dp? = null,
    itemPaddingVertical: Dp? = null,
    itemPaddingTop: Dp? = null,
    itemPaddingBottom: Dp? = null,
    itemPaddingHorizontal: Dp? = null,
    itemSpacing: Dp? = null,
    iconLabelGap: Dp? = null,
    itemRipple: Boolean? = null,
    itemRadius: Dp? = null,
    contentPadding: Dp? = null,
    horizontalPadding: Dp? = null,
    verticalPadding: Dp? = null,
    showDivider: Boolean? = null,
    showThumb: Boolean? = null,
    selectionIndicator: Boolean? = null,
    indicatorWidth: Dp? = null,
    indicatorHeight: Dp? = null,
    indicatorOffsetY: Dp? = null,
    indicatorColor: Color? = null,
    selectionAnimationSpec: FiniteAnimationSpec<Dp>? = null,
) {
    if (items.isEmpty()) return
    val recipe = theme.components.bottomBar
    val reduced = rememberReducedMotion()
    val haptic = LocalHapticFeedback.current
    val isFloating = floating ?: recipe.floating
    val activeIndex = items.indexOfFirst { it.id == selectedId }.coerceAtLeast(0)
    val itemPadding = itemPaddingVertical ?: recipe.itemPaddingVertical
        ?: if (isFloating) 0.dp else theme.spacing.xs
    val style = BottomBarStyle(
        iconSize = iconSize ?: recipe.iconSize ?: if (isFloating) 19.dp else 20.dp,
        labelStyle = labelStyle ?: recipe.labelStyle,
        selectedLabelWeight = selectedLabelWeight ?: recipe.selectedLabelWeight,
        unselectedLabelWeight = unselectedLabelWeight ?: recipe.unselectedLabelWeight,
        itemMinHeight = itemMinHeight ?: recipe.itemMinHeight,
        itemPaddingTop = itemPaddingTop ?: recipe.itemPaddingTop ?: itemPadding,
        itemPaddingBottom = itemPaddingBottom ?: recipe.itemPaddingBottom ?: itemPadding,
        itemPaddingHorizontal = itemPaddingHorizontal ?: recipe.itemPaddingHorizontal ?: 0.dp,
        iconLabelGap = iconLabelGap ?: recipe.iconLabelGap,
        itemRipple = itemRipple ?: recipe.itemRipple,
        itemRadius = itemRadius ?: recipe.itemRadius,
        selectedColor = selectedColor ?: recipe.selectedColor,
        inactiveColor = inactiveColor ?: recipe.inactiveColor,
        showThumb = showThumb ?: recipe.showThumb ?: true,
        thumbSurface = thumbStyle ?: recipe.thumbStyle ?: theme.surface(SurfaceRole.Thumb),
    )
    val itemSpacing = itemSpacing ?: recipe.itemSpacing ?: 0.dp
    val selectionSpec = selectionAnimationSpec
        ?: recipe.selectionStiffness?.let { pressSpec<Dp>(it, reduced) }
        ?: spring(stiffness = Spring.StiffnessMediumLow)
    val onItemClick: (BottomBarItem) -> Unit = { item ->
        if (item.id != selectedId) {
            if (recipe.hapticOnSelect) {
                haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
            }
            onSelect(item.id)
        }
    }
    if (isFloating) {
        FloatingBottomBar(
            items = items,
            selectedId = selectedId,
            theme = theme,
            style = style,
            modifier = modifier,
            activeIndex = activeIndex,
            selectionSpec = selectionSpec,
            dock = containerStyle ?: recipe.containerStyle ?: theme.surface(SurfaceRole.Hero),
            height = height ?: recipe.height ?: 60.dp,
            contentPadding = contentPadding ?: recipe.contentPadding ?: 5.dp,
            onItemClick = onItemClick,
        )
    } else {
        FlatBottomBar(
            items = items,
            selectedId = selectedId,
            theme = theme,
            style = style,
            modifier = modifier,
            activeIndex = activeIndex,
            itemSpacing = itemSpacing,
            selectionSpec = selectionSpec,
            containerColor = containerColor ?: recipe.containerColor ?: theme.colors.surface,
            dividerColor = dividerColor ?: recipe.dividerColor ?: theme.colors.border,
            showDivider = showDivider ?: recipe.showDivider ?: false,
            horizontalPadding = horizontalPadding ?: recipe.horizontalPadding ?: theme.spacing.xs,
            verticalPadding = verticalPadding ?: recipe.verticalPadding ?: theme.spacing.xs,
            showIndicator = selectionIndicator ?: recipe.selectionIndicator,
            indicatorWidth = indicatorWidth ?: recipe.indicatorWidth ?: 24.dp,
            indicatorHeight = indicatorHeight ?: recipe.indicatorHeight ?: 3.dp,
            indicatorOffsetY = indicatorOffsetY ?: recipe.indicatorOffsetY ?: 0.dp,
            indicatorColor = indicatorColor ?: recipe.indicatorColor ?: theme.colors.accent,
            onItemClick = onItemClick,
        )
    }
}
