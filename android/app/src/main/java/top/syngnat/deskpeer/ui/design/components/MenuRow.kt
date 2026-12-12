package top.syngnat.deskpeer.ui.design.components

import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.ui.design.SurfaceRole
import top.syngnat.deskpeer.ui.design.ThemeStyle
import top.syngnat.deskpeer.ui.design.ToneRole

@Composable
fun MenuRow(
    label: String,
    theme: ThemeStyle,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    icon: ImageVector? = null,
    shortcut: String? = null,
    badge: String? = null,
    badgeTone: ToneRole = ToneRole.Neutral,
    active: Boolean = false,
    danger: Boolean = false,
    disabled: Boolean = false,
) {
    val interaction = remember { MutableInteractionSource() }
    val state = rememberInteractionUiState(interaction)
    val surface = if (active) theme.surface(SurfaceRole.Thumb) else theme.surface(SurfaceRole.ListRow)
    val foreground = when {
        disabled -> theme.colors.textMuted
        danger -> theme.colors.danger
        active -> theme.colors.textPrimary
        else -> theme.colors.textSecondary
    }
    Row(
        modifier = modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 40.dp)
            .alpha(if (disabled) DISABLED_ALPHA else 1f)
            .themeSurface(
                style = surface,
                theme = theme,
                hovered = state.hovered && !disabled,
                pressed = state.pressed && !disabled,
                focused = state.focused && !disabled,
                cornerRadius = theme.radii.sm,
            )
            .clickable(
                interactionSource = interaction,
                indication = null,
                enabled = !disabled,
                role = Role.Button,
                onClick = onClick,
            )
            .padding(horizontal = theme.spacing.sm, vertical = theme.spacing.xs),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(theme.spacing.sm),
    ) {
        if (icon != null) {
            Icon(
                imageVector = icon,
                contentDescription = null,
                tint = foreground,
                modifier = Modifier.size(18.dp),
            )
        }
        Text(
            text = label,
            color = foreground,
            fontSize = theme.text.label.size,
            fontWeight = FontWeight.Medium,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        if (shortcut != null) {
            Text(
                text = shortcut,
                color = theme.colors.textMuted,
                fontSize = theme.text.caption.size,
                maxLines = 1,
            )
        }
        if (badge != null) {
            StatusPill(text = badge, theme = theme, tone = badgeTone, dot = false)
        }
    }
}
