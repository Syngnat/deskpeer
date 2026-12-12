package top.syngnat.deskpeer.ui.design.components

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material.icons.outlined.VisibilityOff
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.ui.design.TextStyleRole
import top.syngnat.deskpeer.ui.design.ThemeStyle

@Composable
internal fun GrooveFieldDecoration(
    theme: ThemeStyle,
    value: String,
    focused: Boolean,
    placeholder: String?,
    placeholderStyle: TextStyleRole,
    icon: ImageVector?,
    password: Boolean,
    secretVisible: Boolean,
    onToggleSecret: () -> Unit,
    trailingIcon: (@Composable () -> Unit)?,
    minHeight: Dp,
    contentPaddingHorizontal: Dp,
    contentPaddingVertical: Dp,
    innerTextField: @Composable () -> Unit,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = minHeight)
            .padding(
                horizontal = contentPaddingHorizontal,
                vertical = contentPaddingVertical,
            ),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (icon != null) {
            Icon(
                icon,
                contentDescription = null,
                tint = if (focused) theme.colors.focusRing else theme.colors.textMuted,
                modifier = Modifier.size(18.dp),
            )
            Spacer(Modifier.size(theme.spacing.sm))
        }
        Box(modifier = Modifier.weight(1f)) {
            if (value.isEmpty() && placeholder != null) {
                Text(
                    text = placeholder,
                    color = theme.colors.textMuted,
                    fontSize = placeholderStyle.size,
                    fontWeight = placeholderStyle.weight,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            innerTextField()
        }
        if (trailingIcon != null) {
            Spacer(Modifier.size(theme.spacing.sm))
            trailingIcon()
        }
        if (password) {
            Spacer(Modifier.size(theme.spacing.sm))
            Icon(
                imageVector = if (secretVisible) Icons.Outlined.VisibilityOff else Icons.Outlined.Visibility,
                contentDescription = null,
                tint = theme.colors.textMuted,
                modifier = Modifier
                    .size(30.dp)
                    .clickable(role = Role.Button, onClick = onToggleSecret),
            )
        }
    }
}
