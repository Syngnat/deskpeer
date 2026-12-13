package top.syngnat.deskpeer.ui.minimal

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Computer
import androidx.compose.material.icons.outlined.Smartphone
import androidx.compose.material.icons.outlined.Star
import androidx.compose.material.icons.outlined.StarOutline
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.Device
import top.syngnat.deskpeer.core.session.RemoteCodeFormatter
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette

@Composable
fun MinimalAvatar(label: String, size: Dp = 56.dp) {
    val p = LocalDeskPeerPalette.current
    Box(
        Modifier
            .size(size)
            .clip(CircleShape)
            .background(p.accentSoft)
            .border(1.dp, p.accentBorder, CircleShape),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = label,
            color = p.accent,
            fontSize = 20.sp,
            fontWeight = FontWeight.Bold,
        )
    }
}

internal fun minimalDeviceIcon(device: Device): ImageVector = when {
    device.isMobilePlatform -> Icons.Outlined.Smartphone
    else -> Icons.Outlined.Computer
}

@Composable
internal fun minimalDeviceMeta(device: Device): String {
    val platform = when (device.platform.trim().lowercase()) {
        "windows" -> stringResource(R.string.device_platform_windows)
        "darwin", "macos" -> stringResource(R.string.device_platform_macos)
        "linux" -> stringResource(R.string.device_platform_linux)
        "android" -> stringResource(R.string.device_platform_android)
        "ios" -> stringResource(R.string.device_platform_ios)
        else -> stringResource(R.string.device_platform_unknown)
    }
    val status = when {
        device.isWoLRelay -> stringResource(R.string.wol_gateway_label)
        device.role.trim().equals("controller", ignoreCase = true) -> stringResource(R.string.minimal_controller)
        device.online -> stringResource(R.string.device_online)
        else -> stringResource(R.string.device_offline)
    }
    val verPart = device.appVersion.takeIf { it.isNotBlank() }?.let { " · v$it" }.orEmpty()
    val code = RemoteCodeFormatter.format(device.deviceCode)
    return if (code.isBlank()) "$platform$verPart · $status" else "$platform$verPart · $status · $code"
}

@Composable
fun MinimalDeviceRow(
    device: Device,
    modifier: Modifier = Modifier,
    latestHostVersion: String = "",
    onClick: () -> Unit,
    onToggleFavorite: () -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    val shape = RoundedCornerShape(14.dp)
    Row(
        modifier
            .fillMaxWidth()
            .clip(shape)
            .background(p.surface)
            .border(1.dp, p.border, shape)
            .clickable(onClick = onClick)
            .padding(horizontal = 12.dp, vertical = 11.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            Modifier
                .size(38.dp)
                .clip(RoundedCornerShape(11.dp))
                .background(if (device.online) p.accentSoft else p.surfaceAlt),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                minimalDeviceIcon(device),
                contentDescription = null,
                tint = if (device.online) p.accent else p.textMuted,
                modifier = Modifier.size(20.dp),
            )
        }
        Spacer(Modifier.size(11.dp))
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Text(
                text = device.name,
                color = p.textPrimary,
                fontSize = 15.sp,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                text = minimalDeviceMeta(device),
                color = p.textMuted,
                fontSize = 12.sp,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            top.syngnat.deskpeer.ui.components.DeviceUpdateStatusPill(
                device = device,
                latestHostVersion = latestHostVersion,
            )
        }
        Box(
            Modifier
                .size(36.dp)
                .clip(CircleShape)
                .clickable(onClick = onToggleFavorite),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector = if (device.favorite) Icons.Outlined.Star else Icons.Outlined.StarOutline,
                contentDescription = stringResource(R.string.accessibility_toggle_favorite),
                tint = if (device.favorite) p.warning else p.textMuted,
                modifier = Modifier.size(19.dp),
            )
        }
        Spacer(Modifier.size(2.dp))
        DesignStatusPill(
            text = if (device.online) stringResource(R.string.device_online) else stringResource(R.string.device_offline),
            dotColor = if (device.online) p.success else p.textMuted,
            backgroundColor = if (device.online) p.successSoft else p.surfaceAlt,
            borderColor = p.border,
            foregroundColor = if (device.online) p.success else p.textMuted,
        )
    }
}
