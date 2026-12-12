package top.syngnat.deskpeer.ui.design.components

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.ui.design.SurfaceRole
import top.syngnat.deskpeer.ui.design.ThemeStyle
import top.syngnat.deskpeer.ui.design.ToneRole

@Composable
fun Toast(
    message: String,
    theme: ThemeStyle,
    modifier: Modifier = Modifier,
    tone: ToneRole = ToneRole.Neutral,
    action: (@Composable RowScope.() -> Unit)? = null,
) {
    if (message.isEmpty()) return
    val palette = theme.tone(tone)
    val surface = theme.surface(SurfaceRole.Modal)
    Row(
        modifier = modifier
            .themeSurface(style = surface, theme = theme, cornerRadius = theme.radii.pill)
            .padding(horizontal = theme.spacing.lg, vertical = theme.spacing.sm),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(theme.spacing.sm),
    ) {
        Box(
            modifier = Modifier
                .size(7.dp)
                .clip(CircleShape)
                .background(palette.dot),
        )
        Text(
            text = message,
            color = theme.colors.textPrimary,
            fontSize = theme.text.label.size,
            fontWeight = FontWeight.Medium,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f, fill = false),
        )
        if (action != null) {
            action()
        }
    }
}
