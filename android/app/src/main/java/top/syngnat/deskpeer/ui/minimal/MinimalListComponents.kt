package top.syngnat.deskpeer.ui.minimal

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Computer
import androidx.compose.material.icons.outlined.Devices
import androidx.compose.material.icons.outlined.Person
import androidx.compose.material.icons.outlined.QrCodeScanner
import androidx.compose.material.icons.outlined.Smartphone
import androidx.compose.material.icons.outlined.Star
import androidx.compose.material.icons.outlined.StarOutline
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.Device
import top.syngnat.deskpeer.core.session.RemoteCodeFormatter
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette

@Composable
fun MinimalTextField(
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    isError: Boolean = false,
    keyboardOptions: KeyboardOptions = KeyboardOptions.Default,
    keyboardActions: KeyboardActions = KeyboardActions.Default,
    visualTransformation: VisualTransformation = VisualTransformation.None,
    trailingIcon: (@Composable () -> Unit)? = null,
    minLines: Int = 1,
    maxLines: Int = 1,
) {
    val p = LocalDeskPeerPalette.current
    OutlinedTextField(
        value = value,
        onValueChange = onValueChange,
        modifier = modifier.fillMaxWidth(),
        enabled = enabled,
        isError = isError,
        placeholder = {
            Text(placeholder, color = p.textMuted, fontSize = 14.sp)
        },
        singleLine = maxLines == 1,
        minLines = minLines,
        maxLines = maxLines,
        keyboardOptions = keyboardOptions,
        keyboardActions = keyboardActions,
        visualTransformation = visualTransformation,
        trailingIcon = trailingIcon,
        shape = RoundedCornerShape(12.dp),
        colors = OutlinedTextFieldDefaults.colors(
            focusedContainerColor = p.surfaceAlt,
            unfocusedContainerColor = p.surfaceAlt,
            disabledContainerColor = p.surfaceAlt,
            errorContainerColor = p.surfaceAlt,
            focusedBorderColor = p.accent,
            unfocusedBorderColor = Color.Transparent,
            disabledBorderColor = Color.Transparent,
            errorBorderColor = p.danger,
            cursorColor = p.accent,
            focusedTextColor = p.textPrimary,
            unfocusedTextColor = p.textPrimary,
            disabledTextColor = p.textMuted,
        ),
    )
}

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
    val code = RemoteCodeFormatter.format(device.deviceCode)
    return if (code.isBlank()) "$platform · $status" else "$platform · $status · $code"
}

@Composable
fun MinimalDeviceRow(
    device: Device,
    modifier: Modifier = Modifier,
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
        MinimalStatusPill(
            text = if (device.online) stringResource(R.string.device_online) else stringResource(R.string.device_offline),
            dotColor = if (device.online) p.success else p.textMuted,
            background = if (device.online) p.successSoft else p.surfaceAlt,
            foreground = if (device.online) p.success else p.textMuted,
        )
    }
}

@Composable
fun MinimalBottomBar(
    selected: MinimalTab,
    loggedIn: Boolean,
    onSelect: (MinimalTab) -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    val items = listOf(
        Triple(MinimalTab.DEVICES, stringResource(R.string.home_greeting), Icons.Outlined.Devices),
        Triple(MinimalTab.ASSIST, stringResource(R.string.minimal_tab_assist), Icons.Outlined.QrCodeScanner),
        Triple(MinimalTab.ME, stringResource(R.string.minimal_tab_me), Icons.Outlined.Person),
    )
    Column(Modifier.fillMaxWidth().background(p.surface)) {
        HorizontalDivider(color = p.border, thickness = 1.dp)
        Row(
            Modifier
                .fillMaxWidth()
                .windowInsetsPadding(WindowInsets.navigationBars.only(WindowInsetsSides.Bottom))
                .padding(horizontal = 8.dp, vertical = 4.dp),
        ) {
            items.forEach { (tab, label, icon) ->
                val active = tab == selected
                Column(
                    Modifier
                        .weight(1f)
                        .defaultMinSize(minHeight = 52.dp)
                        .clip(RoundedCornerShape(12.dp))
                        .clickable(role = Role.Tab) { onSelect(tab) }
                        .padding(vertical = 6.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.Center,
                ) {
                    Icon(
                        icon,
                        contentDescription = label,
                        tint = if (active) p.accent else p.textMuted,
                        modifier = Modifier.size(21.dp),
                    )
                    Spacer(Modifier.size(2.dp))
                    Text(
                        text = label,
                        color = if (active) p.accent else p.textMuted,
                        fontSize = 12.sp,
                        fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium,
                        maxLines = 1,
                    )
                }
            }
        }
    }
}
