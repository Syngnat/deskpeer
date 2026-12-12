package top.syngnat.deskpeer.ui.design.components

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import top.syngnat.deskpeer.ui.design.SurfaceRole
import top.syngnat.deskpeer.ui.design.ThemeStyle

@Composable
fun Modal(
    theme: ThemeStyle,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
    title: String? = null,
    dismissOnBackdrop: Boolean = true,
    actions: (@Composable RowScope.() -> Unit)? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    val scrim = theme.colors.stageBg.copy(alpha = if (theme.dark) 0.68f else 0.42f)
    val backdropInteraction = remember { MutableInteractionSource() }
    Dialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(
            usePlatformDefaultWidth = false,
            dismissOnClickOutside = dismissOnBackdrop,
        ),
    ) {
        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(scrim)
                .clickable(
                    interactionSource = backdropInteraction,
                    indication = null,
                    onClick = { if (dismissOnBackdrop) onDismiss() },
                ),
            contentAlignment = Alignment.Center,
        ) {
            val panel = theme.surface(SurfaceRole.Modal)
            val panelInteraction = remember { MutableInteractionSource() }
            Column(
                modifier = modifier
                    .fillMaxWidth(0.92f)
                    .themeSurface(style = panel, theme = theme, cornerRadius = panel.radius)
                    .clickable(interactionSource = panelInteraction, indication = null) { }
                    .padding(theme.spacing.lg),
                verticalArrangement = Arrangement.spacedBy(theme.spacing.md),
            ) {
                if (title != null) {
                    Text(
                        text = title,
                        color = theme.colors.textPrimary,
                        fontSize = theme.text.title.size,
                        fontWeight = FontWeight.SemiBold,
                    )
                }
                content()
                if (actions != null) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(theme.spacing.sm, Alignment.End),
                        verticalAlignment = Alignment.CenterVertically,
                        content = actions,
                    )
                }
            }
        }
    }
}
