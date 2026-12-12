package top.syngnat.deskpeer.ui.design.components

import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.ui.design.SurfaceRole
import top.syngnat.deskpeer.ui.design.ThemeStyle

@Composable
fun ListRow(
    title: String,
    theme: ThemeStyle,
    modifier: Modifier = Modifier,
    subtitle: String? = null,
    leading: (@Composable () -> Unit)? = null,
    trailing: (@Composable () -> Unit)? = null,
    selected: Boolean = false,
    disabled: Boolean = false,
    onClick: (() -> Unit)? = null,
) {
    val interaction = remember { MutableInteractionSource() }
    val state = rememberInteractionUiState(interaction)
    val surface = if (selected) theme.surface(SurfaceRole.Thumb) else theme.surface(SurfaceRole.ListRow)
    var row = modifier
        .fillMaxWidth()
        .defaultMinSize(minHeight = 52.dp)
        .alpha(if (disabled) DISABLED_ALPHA else 1f)
        .themeSurface(
            style = surface,
            theme = theme,
            hovered = state.hovered && !disabled && onClick != null,
            pressed = state.pressed && !disabled && onClick != null,
            focused = state.focused && !disabled && onClick != null,
            cornerRadius = surface.radius,
        )
    if (onClick != null) {
        row = row.clickable(
            interactionSource = interaction,
            indication = null,
            enabled = !disabled,
            role = Role.Button,
            onClick = onClick,
        )
    }
    Row(
        modifier = row.padding(horizontal = theme.spacing.md, vertical = theme.spacing.sm),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(theme.spacing.md),
    ) {
        if (leading != null) {
            leading()
        }
        Column(
            modifier = Modifier.weight(1f),
            verticalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            Text(
                text = title,
                color = theme.colors.textPrimary,
                fontSize = theme.text.body.size,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (subtitle != null) {
                Text(
                    text = subtitle,
                    color = theme.colors.textMuted,
                    fontSize = theme.text.caption.size,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        if (trailing != null) {
            trailing()
        }
    }
}
