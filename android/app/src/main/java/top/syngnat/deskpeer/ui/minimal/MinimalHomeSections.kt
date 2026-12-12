package top.syngnat.deskpeer.ui.minimal

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.outlined.Link
import androidx.compose.material.icons.outlined.PlayArrow
import androidx.compose.material.icons.outlined.QrCodeScanner
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.syngnat.deskpeer.AppUiState
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.Device
import top.syngnat.deskpeer.ui.components.QrScannerDialog
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant
import top.syngnat.deskpeer.ui.design.components.Card as DesignCard
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette

@Composable
internal fun MinimalHero(device: Device, onClick: () -> Unit) {
    val p = LocalDeskPeerPalette.current
    val shape = RoundedCornerShape(18.dp)
    val controllable = device.isRemoteControllable
    val active = controllable && device.online
    Box(
        Modifier
            .fillMaxWidth()
            .height(184.dp)
            .clip(shape)
            .background(p.accentSoft)
            .border(1.dp, p.accentBorder, shape)
            .clickable(onClick = onClick),
    ) {
        Icon(
            imageVector = minimalDeviceIcon(device),
            contentDescription = null,
            tint = p.accent.copy(alpha = 0.16f),
            modifier = Modifier.align(Alignment.CenterEnd).size(116.dp).offset(x = 14.dp),
        )
        DesignStatusPill(
            text = when {
                !controllable -> stringResource(R.string.minimal_controller)
                device.online -> stringResource(R.string.device_online)
                else -> stringResource(R.string.device_offline)
            },
            modifier = Modifier.align(Alignment.TopStart).padding(14.dp),
            dotColor = if (device.online) p.success else p.textMuted,
            backgroundColor = p.surface,
            borderColor = p.border,
            foregroundColor = p.textPrimary,
        )
        Column(
            Modifier
                .align(Alignment.BottomStart)
                .padding(start = 16.dp, end = 78.dp, bottom = 16.dp),
            verticalArrangement = Arrangement.spacedBy(3.dp),
        ) {
            Text(
                text = device.name,
                color = p.textPrimary,
                fontSize = 21.sp,
                fontWeight = FontWeight.Bold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                text = minimalDeviceMeta(device),
                color = p.textSecondary,
                fontSize = 12.sp,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        Box(
            Modifier
                .align(Alignment.BottomEnd)
                .padding(16.dp)
                .size(46.dp)
                .clip(CircleShape)
                .background(if (active) p.accent else p.surface)
                .border(1.dp, if (active) p.accent else p.border, CircleShape)
                .clickable(onClick = onClick),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector = if (controllable) Icons.Outlined.PlayArrow else Icons.Outlined.Info,
                contentDescription = stringResource(
                    if (controllable) R.string.minimal_enter_desktop else R.string.minimal_manage_device,
                ),
                tint = if (active) p.accentText else p.textMuted,
                modifier = Modifier.size(23.dp),
            )
        }
    }
}

@Composable
internal fun MinimalEmptyHero(onOpenAssist: () -> Unit, onRefresh: () -> Unit) {
    val p = LocalDeskPeerPalette.current
    DesignCard(modifier = Modifier.fillMaxWidth(), padding = 24.dp) {
        Text(
            text = stringResource(R.string.minimal_empty_hero_title),
            color = p.textPrimary,
            fontSize = 21.sp,
            fontWeight = FontWeight.Bold,
        )
        Spacer(Modifier.size(6.dp))
        Text(
            text = stringResource(R.string.devices_empty_body),
            color = p.textSecondary,
            fontSize = 12.sp,
            lineHeight = 19.sp,
        )
        Spacer(Modifier.size(16.dp))
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            DesignButton(
                label = stringResource(R.string.quick_code_title),
                icon = Icons.Outlined.Link,
                onClick = onOpenAssist,
            )
            DesignButton(
                label = stringResource(R.string.action_refresh),
                variant = DesignButtonVariant.Secondary,
                icon = Icons.Outlined.Refresh,
                onClick = onRefresh,
            )
        }
    }
}
