package top.syngnat.deskpeer.ui.design.components

import androidx.compose.animation.core.FiniteAnimationSpec
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.foundation.LocalIndication
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.HorizontalDivider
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
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.ui.design.SurfaceStyle
import top.syngnat.deskpeer.ui.design.TextStyleRole
import top.syngnat.deskpeer.ui.design.ThemeStyle

@Immutable
internal data class BottomBarStyle(
    val iconSize: Dp,
    val labelStyle: TextStyleRole?,
    val selectedLabelWeight: FontWeight?,
    val unselectedLabelWeight: FontWeight?,
    val itemMinHeight: Dp?,
    val itemPaddingTop: Dp,
    val itemPaddingBottom: Dp,
    val itemPaddingHorizontal: Dp,
    val iconLabelGap: Dp?,
    val itemRipple: Boolean,
    val itemRadius: Dp?,
    val selectedColor: Color?,
    val inactiveColor: Color?,
    val showThumb: Boolean,
    val thumbSurface: SurfaceStyle,
)

@Composable
internal fun FloatingBottomBar(
    items: List<BottomBarItem>,
    selectedId: String,
    theme: ThemeStyle,
    style: BottomBarStyle,
    modifier: Modifier,
    activeIndex: Int,
    selectionSpec: FiniteAnimationSpec<Dp>,
    dock: SurfaceStyle,
    height: Dp,
    contentPadding: Dp,
    onItemClick: (BottomBarItem) -> Unit,
) {
    BoxWithConstraints(
        modifier = modifier
            .fillMaxWidth()
            .height(height)
            .themeSurface(style = dock, theme = theme, cornerRadius = dock.radius)
            .padding(contentPadding),
    ) {
        val slotWidth = maxWidth / items.size
        val thumbX by animateDpAsState(
            targetValue = slotWidth * activeIndex,
            animationSpec = selectionSpec,
            label = "bottom_bar_thumb",
        )
        if (style.showThumb) {
            Box(
                modifier = Modifier
                    .offset(x = thumbX)
                    .width(slotWidth)
                    .fillMaxHeight()
                    .themeSurface(
                        style = style.thumbSurface,
                        theme = theme,
                        cornerRadius = style.thumbSurface.radius,
                    ),
            )
        }
        Row(modifier = Modifier.fillMaxWidth().fillMaxHeight()) {
            items.forEach { item ->
                BottomBarCell(
                    item = item,
                    selected = item.id == selectedId,
                    theme = theme,
                    style = style,
                    floating = true,
                    onClick = { onItemClick(item) },
                )
            }
        }
    }
}

@Composable
internal fun FlatBottomBar(
    items: List<BottomBarItem>,
    selectedId: String,
    theme: ThemeStyle,
    style: BottomBarStyle,
    modifier: Modifier,
    activeIndex: Int,
    itemSpacing: Dp,
    selectionSpec: FiniteAnimationSpec<Dp>,
    containerColor: Color,
    dividerColor: Color,
    showDivider: Boolean,
    horizontalPadding: Dp,
    verticalPadding: Dp,
    showIndicator: Boolean,
    indicatorWidth: Dp,
    indicatorHeight: Dp,
    indicatorOffsetY: Dp,
    indicatorColor: Color,
    onItemClick: (BottomBarItem) -> Unit,
) {
    Column(
        modifier = modifier
            .fillMaxWidth()
            .background(containerColor),
    ) {
        if (showDivider) {
            HorizontalDivider(color = dividerColor, thickness = 1.dp)
        }
        BoxWithConstraints(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = horizontalPadding, vertical = verticalPadding),
        ) {
            if (showIndicator) {
                val slotWidth = ((maxWidth - itemSpacing * (items.size - 1)) / items.size)
                    .coerceAtLeast(0.dp)
                val targetX = (slotWidth + itemSpacing) * activeIndex +
                    ((slotWidth - indicatorWidth) / 2f).coerceAtLeast(0.dp)
                val indicatorX by animateDpAsState(
                    targetValue = targetX,
                    animationSpec = selectionSpec,
                    label = "bottom_bar_indicator",
                )
                Box(
                    modifier = Modifier
                        .offset(x = indicatorX, y = indicatorOffsetY)
                        .size(width = indicatorWidth, height = indicatorHeight)
                        .clip(RoundedCornerShape(theme.radii.pill))
                        .background(indicatorColor),
                )
            }
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(itemSpacing),
            ) {
                items.forEach { item ->
                    BottomBarCell(
                        item = item,
                        selected = item.id == selectedId,
                        theme = theme,
                        style = style,
                        floating = false,
                        onClick = { onItemClick(item) },
                    )
                }
            }
        }
    }
}

@Composable
private fun RowScope.BottomBarCell(
    item: BottomBarItem,
    selected: Boolean,
    theme: ThemeStyle,
    style: BottomBarStyle,
    floating: Boolean,
    onClick: () -> Unit,
) {
    val interaction = remember { MutableInteractionSource() }
    val state = rememberInteractionUiState(interaction)
    var cell = Modifier
        .weight(1f)
        .then(if (floating) Modifier.fillMaxHeight() else Modifier)
    if (!floating && style.itemMinHeight != null) {
        cell = cell.defaultMinSize(minHeight = style.itemMinHeight)
    }
    if (style.itemRadius != null) {
        cell = cell.clip(RoundedCornerShape(style.itemRadius))
    }
    if (selected && style.showThumb) {
        cell = cell.themeSurface(
            style = style.thumbSurface,
            theme = theme,
            hovered = state.hovered,
            cornerRadius = style.thumbSurface.radius,
        )
    }
    cell = cell
        .clickable(
            interactionSource = interaction,
            indication = if (style.itemRipple) LocalIndication.current else null,
            role = Role.Tab,
            onClick = onClick,
        )
        .semantics { this.selected = selected }
    val label = style.labelStyle ?: theme.text.caption
    val labelWeight = if (selected) {
        style.selectedLabelWeight ?: FontWeight.SemiBold
    } else {
        style.unselectedLabelWeight ?: FontWeight.SemiBold
    }
    val foreground = if (selected) {
        style.selectedColor ?: theme.colors.textPrimary
    } else {
        style.inactiveColor ?: theme.colors.textMuted
    }
    Column(
        modifier = cell.padding(
            start = style.itemPaddingHorizontal,
            end = style.itemPaddingHorizontal,
            top = style.itemPaddingTop,
            bottom = style.itemPaddingBottom,
        ),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = if (style.iconLabelGap != null) {
            Arrangement.spacedBy(style.iconLabelGap, Alignment.CenterVertically)
        } else {
            Arrangement.Center
        },
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Icon(
                imageVector = item.icon,
                contentDescription = null,
                tint = foreground,
                modifier = Modifier.size(style.iconSize),
            )
            if (item.badge != null) {
                Box(
                    modifier = Modifier
                        .padding(start = 2.dp)
                        .clip(RoundedCornerShape(theme.radii.pill))
                        .background(theme.colors.danger)
                        .padding(horizontal = theme.spacing.xs),
                ) {
                    Text(
                        text = item.badge,
                        color = theme.colors.textOnPrimary,
                        fontSize = theme.text.caption.size,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                    )
                }
            }
        }
        Text(
            text = item.label,
            color = foreground,
            fontSize = label.size,
            fontWeight = labelWeight,
            maxLines = 1,
            softWrap = false,
            overflow = TextOverflow.Ellipsis,
        )
    }
}
