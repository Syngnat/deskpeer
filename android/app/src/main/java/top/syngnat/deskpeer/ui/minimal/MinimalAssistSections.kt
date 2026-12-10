package top.syngnat.deskpeer.ui.minimal

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Lock
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.session.RemoteCodeFormatter
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette

@Composable
internal fun MinimalRecentCodesSection(codes: List<String>, onPick: (String) -> Unit) {
    if (codes.isEmpty()) return
    val p = LocalDeskPeerPalette.current
    Spacer(Modifier.height(16.dp))
    MinimalSectionHeader(title = stringResource(R.string.minimal_recent_used))
    Spacer(Modifier.height(8.dp))
    Row(
        Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        codes.forEach { code ->
            Box(
                Modifier
                    .clip(CircleShape)
                    .background(p.surface)
                    .border(1.dp, p.border, CircleShape)
                    .clickable { onPick(code) }
                    .padding(horizontal = 13.dp, vertical = 8.dp),
            ) {
                Text(
                    text = RemoteCodeFormatter.format(code),
                    color = p.accent,
                    fontFamily = FontFamily.Monospace,
                    fontSize = 12.sp,
                    fontWeight = FontWeight.SemiBold,
                )
            }
        }
    }
}

@Composable
internal fun MinimalAssistPrivacyFooter(unattended: Boolean) {
    val p = LocalDeskPeerPalette.current
    Row(
        Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(14.dp))
            .background(p.surface)
            .border(1.dp, p.border, RoundedCornerShape(14.dp))
            .padding(horizontal = 14.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(7.dp),
    ) {
        Icon(
            Icons.Outlined.Lock,
            contentDescription = null,
            tint = p.textMuted,
            modifier = Modifier.size(14.dp),
        )
        Text(
            text = stringResource(
                if (unattended) R.string.guest_privacy_unattended else R.string.guest_privacy,
            ),
            color = p.textMuted,
            fontSize = 12.sp,
            lineHeight = 16.sp,
        )
    }
}
