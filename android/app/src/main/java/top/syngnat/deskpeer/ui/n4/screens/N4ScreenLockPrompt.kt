package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.ErrorOutline
import androidx.compose.material.icons.outlined.LockOpen
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@Composable
fun N4SessionTopAlerts(
    warning: String?,
    controlsVisible: Boolean,
    showLockPill: Boolean,
    onDismissWarning: () -> Unit,
    onRevealPasswordBox: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val warningText = warning?.takeIf { it.isNotBlank() }
    if (warningText == null && !showLockPill) return
    val n4 = LocalN4Palette.current
    Column(
        modifier = modifier
            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))
            .padding(top = if (controlsVisible) 58.dp else 14.dp, start = 16.dp, end = 16.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        if (warningText != null) {
            val shape = RoundedCornerShape(N4TokensGen.RadiusMd)
            Row(
                modifier = Modifier
                    .widthIn(max = 460.dp)
                    .clip(shape)
                    .background(n4.stageSurface.copy(alpha = 0.96f), shape)
                    .border(1.dp, n4.warning, shape)
                    .clickable(onClick = onDismissWarning)
                    .padding(horizontal = 12.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Icon(Icons.Outlined.ErrorOutline, contentDescription = null, tint = n4.warning, modifier = Modifier.size(16.dp))
                Text(
                    text = warningText,
                    color = n4.stageText,
                    fontSize = N4TokensGen.TextSm,
                    modifier = Modifier.weight(1f, fill = false),
                )
                Icon(Icons.Outlined.Close, contentDescription = null, tint = n4.stageMuted, modifier = Modifier.size(15.dp))
            }
        }
        if (showLockPill) {
            Row(
                modifier = Modifier
                    .clip(CircleShape)
                    .background(n4.stageSurface.copy(alpha = 0.96f), CircleShape)
                    .border(1.dp, n4.stageAccent, CircleShape)
                    .clickable(onClick = onRevealPasswordBox)
                    .padding(horizontal = 14.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Icon(Icons.Outlined.LockOpen, contentDescription = null, tint = n4.stageAccent, modifier = Modifier.size(16.dp))
                Text(
                    text = stringResource(R.string.session_reveal_password_box),
                    color = n4.stageText,
                    fontSize = N4TokensGen.TextSm,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                )
            }
        }
    }
}
