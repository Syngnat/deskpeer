package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Computer
import androidx.compose.material.icons.outlined.QrCodeScanner
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Smartphone
import androidx.compose.material.icons.outlined.Star
import androidx.compose.material.icons.outlined.StarOutline
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.AppUiState
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.Device
import top.syngnat.deskpeer.core.net.ApiClient
import top.syngnat.deskpeer.core.session.RemoteCodeFormatter
import top.syngnat.deskpeer.ui.components.QrScannerDialog
import top.syngnat.deskpeer.ui.design.components.Card as DesignCard
import top.syngnat.deskpeer.ui.design.components.CardVariant as DesignCardVariant
import top.syngnat.deskpeer.ui.design.components.ScreenBackground as DesignScreenBackground
import top.syngnat.deskpeer.ui.n4.kit.N4BrandMark
import top.syngnat.deskpeer.ui.design.components.Field as DesignField
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill
import top.syngnat.deskpeer.ui.design.components.Segmented as DesignSegmented
import top.syngnat.deskpeer.ui.design.components.SegmentItem

@Composable
fun N4HomeScreen(
    uiState: AppUiState,
    onRefresh: () -> Unit,
    onOpenGuest: () -> Unit,
    onToggleFavorite: (Device) -> Unit,
    onSetForceTurn: (Boolean) -> Unit,
    onSetDefaultPointerMode: (String) -> Unit,
    onApproveQrLogin: (String, (Boolean) -> Unit) -> Unit,
    onShowNotice: (String) -> Unit,
    onWakeDevice: (Device, String?) -> Unit = { _, _ -> },
    onUpdateDevice: (Device) -> Unit = {},
    onUpdateAllDevices: () -> Unit = {},
    onConnect: (Device, String?, String) -> Unit,
    applyBottomInsets: Boolean = false,
) {
    val n4 = LocalN4Palette.current
    val unsupportedMobileNotice = stringResource(R.string.mobile_remote_control_unsupported)
    val wolGatewayNotice = stringResource(R.string.wol_gateway_notice)
    var selectedDeviceId by rememberSaveable { mutableStateOf<String?>(null) }
    val selectedDevice = selectedDeviceId?.let { id -> uiState.devices.firstOrNull { it.id == id } }
    var searchQuery by rememberSaveable { mutableStateOf("") }
    var filterTab by rememberSaveable { mutableIntStateOf(0) }
    var showQrScanner by rememberSaveable { mutableStateOf(false) }

    if (showQrScanner) {
        QrScannerDialog(
            onScanned = { scanned ->
                showQrScanner = false
                onApproveQrLogin(scanned) { }
            },
            onDismiss = { showQrScanner = false },
        )
    }

    val filteredDevices = remember(uiState.devices, searchQuery, filterTab) {
        val q = searchQuery.trim().lowercase()
        uiState.devices.filter { d ->
            val okFilter = when (filterTab) {
                1 -> d.online
                2 -> d.favorite
                else -> true
            }
            val okQuery = q.isEmpty() ||
                d.name.lowercase().contains(q) ||
                d.deviceCode.lowercase().contains(q) ||
                d.groupName.lowercase().contains(q)
            okFilter && okQuery
        }
    }

    DesignScreenBackground(applyBottomInsets = applyBottomInsets) {
        LazyColumn(
            modifier = Modifier.fillMaxWidth().weight(1f),
            contentPadding = PaddingValues(horizontal = N4TokensGen.SpaceS4, vertical = N4TokensGen.SpaceS3),
            verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS3),
        ) {
            item {
                N4HomeHeader(
                    uiState = uiState,
                    onScanQr = { showQrScanner = true },
                    onRefresh = onRefresh,
                )
            }
            if (uiState.busy) {
                item {
                    LinearProgressIndicator(
                        modifier = Modifier.fillMaxWidth(),
                        color = n4.focusRing,
                        trackColor = n4.grooveStart,
                    )
                }
            }
            item {
                N4RemoteUpdateFleetBanner(uiState = uiState, onUpdateAll = onUpdateAllDevices)
            }
            item {
                DesignField(
                    value = searchQuery,
                    onChange = { searchQuery = it },
                    label = "",
                    placeholder = stringResource(R.string.search_devices_hint),
                )
            }
            item {
                val onlineCount = uiState.devices.count { !it.isWoLRelay && it.online }
                val favCount = uiState.devices.count { it.favorite }
                DesignSegmented(
                    items = listOf(
                        SegmentItem(label = "${stringResource(R.string.filter_all)} (${uiState.devices.size})"),
                        SegmentItem(label = "${stringResource(R.string.filter_online)} ($onlineCount)"),
                        SegmentItem(label = "${stringResource(R.string.filter_favorites)} ($favCount)"),
                    ),
                    selectedIndex = filterTab,
                    onSelect = { filterTab = it },
                )
            }
            if (filteredDevices.isEmpty()) {
                item {
                    DesignCard(
                        variant = DesignCardVariant.Hero,
                        padding = N4TokensGen.SpaceS5,
                        gap = 0.dp,
                    ) {
                        Column(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
                        ) {
                            Icon(Icons.Outlined.Computer, contentDescription = null, tint = n4.textMuted, modifier = Modifier.size(34.dp))
                            Text(
                                text = stringResource(R.string.devices_empty_title),
                                color = n4.textPrimary,
                                fontSize = N4TokensGen.TextMd,
                                fontWeight = FontWeight.SemiBold,
                            )
                            Text(
                                text = stringResource(R.string.devices_empty_body),
                                color = n4.textSecondary,
                                fontSize = N4TokensGen.TextSm,
                            )
                            Spacer(Modifier.height(N4TokensGen.SpaceS2))
                            Row(horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2)) {
                                DesignButton(
                                    label = stringResource(R.string.action_refresh),
                                    onClick = onRefresh,
                                    modifier = Modifier.weight(1f),
                                    variant = DesignButtonVariant.Secondary,
                                )
                                DesignButton(
                                    label = stringResource(R.string.bottom_code),
                                    onClick = onOpenGuest,
                                    modifier = Modifier.weight(1f),
                                    variant = DesignButtonVariant.Primary,
                                )
                            }
                        }
                    }
                }
            } else {
                items(filteredDevices, key = { it.id }) { device ->
                    N4DeviceRowCard(
                        device = device,
                        latestHostVersion = uiState.latestKnownHostVersion,
                        onToggleFavorite = { onToggleFavorite(device) },
                        onSelect = {
                            if (device.isWoLRelay) {
                                onShowNotice(wolGatewayNotice)
                            } else if (!device.isRemoteControllable) {
                                onShowNotice(unsupportedMobileNotice)
                            } else {
                                selectedDeviceId = device.id
                            }
                        },
                    )
                }
            }
        }
    }

    selectedDevice?.let { device ->
        N4ConnectionPrepSheet(
            device = device,
            wolGateways = uiState.devices.filter { it.isWoLRelay },
            latestHostVersion = uiState.latestKnownHostVersion,
            updateBusy = device.id in uiState.remoteUpdateDeviceBusyIds,
            forceTurn = uiState.forceTurn,
            defaultPointerMode = uiState.defaultPointerMode,
            onSetForceTurn = onSetForceTurn,
            onSetDefaultPointerMode = onSetDefaultPointerMode,
            onDismiss = { selectedDeviceId = null },
            onWake = { relayId ->
                selectedDeviceId = null
                onWakeDevice(device, relayId)
            },
            onTriggerUpdate = { onUpdateDevice(device) },
            onConnect = { pin, sessionKind ->
                selectedDeviceId = null
                onConnect(device, pin, sessionKind)
            },
        )
    }
}

@Composable
private fun N4HomeHeader(
    uiState: AppUiState,
    onScanQr: () -> Unit,
    onRefresh: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    Row(
        modifier = Modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.SpaceBetween,
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
        ) {
            N4BrandMark(34.dp)
            Text(
                text = stringResource(R.string.home_greeting),
                color = n4.textPrimary,
                fontSize = N4TokensGen.TextLg,
                fontWeight = FontWeight.Bold,
            )
        }
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            val rtt = uiState.signalRttMs?.let { ApiClient.formatRttBadge(it, uiState.signalEdgePop) }
                ?: stringResource(R.string.signal_offline)
            DesignStatusPill(
                text = rtt,
                foregroundColor = if (uiState.signalRttMs != null) n4.success else n4.textMuted,
                backgroundColor = if (uiState.signalRttMs != null) n4.successSoft else n4.grooveStart,
                dotColor = if (uiState.signalRttMs != null) n4.successIndicator else n4.textMuted,
            )
            IconButton(onClick = onScanQr) {
                Icon(Icons.Outlined.QrCodeScanner, contentDescription = stringResource(R.string.accessibility_qr_scan), tint = n4.textPrimary)
            }
            IconButton(onClick = onRefresh) {
                Icon(Icons.Outlined.Refresh, contentDescription = stringResource(R.string.accessibility_refresh), tint = n4.textPrimary)
            }
        }
    }
}

@Composable
private fun N4DeviceRowCard(
    device: Device,
    latestHostVersion: String,
    onToggleFavorite: () -> Unit,
    onSelect: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    DesignCard(
        modifier = Modifier.clickable(onClick = onSelect),
        padding = N4TokensGen.SpaceS4,
        gap = 0.dp,
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS3),
        ) {
            val badgeShape = RoundedCornerShape(N4TokensGen.RadiusMd)
            Box(
                modifier = Modifier
                    .size(40.dp)
                    .clip(badgeShape)
                    .background(n4.keycapBrush(), badgeShape)
                    .border(BorderStroke(n4.rimWidth, n4.chamferBrush(n4.chamferKeycap)), badgeShape),
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    imageVector = if (device.isMobilePlatform) Icons.Outlined.Smartphone else Icons.Outlined.Computer,
                    contentDescription = null,
                    tint = if (device.online) n4.textPrimary else n4.textMuted,
                    modifier = Modifier.size(20.dp),
                )
            }
            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    Box(
                        Modifier
                            .size(8.dp)
                            .clip(CircleShape)
                            .background(if (device.online) n4.successIndicator else n4.textMuted),
                    )
                    Text(
                        text = device.name,
                        color = n4.textPrimary,
                        fontSize = N4TokensGen.TextBase,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                val formattedCode = RemoteCodeFormatter.format(device.deviceCode)
                val verPart = device.appVersion.takeIf { it.isNotBlank() }?.let { " · v$it" }.orEmpty()
                val subtitle = when {
                    device.isWoLRelay -> "${device.platform.uppercase()} · ${stringResource(R.string.wol_gateway_label)}"
                    formattedCode.isNotBlank() -> "${device.platform.uppercase()}$verPart · $formattedCode"
                    else -> "${device.platform.uppercase()}$verPart"
                }
                Text(
                    text = subtitle,
                    color = n4.textMuted,
                    fontSize = N4TokensGen.TextXs,
                    fontFamily = FontFamily.Monospace,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                N4DeviceUpdateBadge(device = device, latestHostVersion = latestHostVersion)
            }
            IconButton(onClick = onToggleFavorite) {
                Icon(
                    imageVector = if (device.favorite) Icons.Outlined.Star else Icons.Outlined.StarOutline,
                    contentDescription = stringResource(R.string.accessibility_toggle_favorite),
                    tint = if (device.favorite) n4.warning else n4.textMuted,
                )
            }
            val pillText = when {
                device.isWoLRelay -> stringResource(R.string.wol_gateway_label)
                !device.isRemoteControllable -> stringResource(if (device.online) R.string.device_online else R.string.device_offline)
                device.online -> stringResource(R.string.action_connect)
                device.macAddress.isNotBlank() -> stringResource(R.string.action_wake)
                else -> stringResource(R.string.device_offline)
            }
            val pillActive = device.isRemoteControllable && (device.online || device.macAddress.isNotBlank())
            val passiveOnline = !device.isRemoteControllable && device.online
            DesignStatusPill(
                text = pillText,
                foregroundColor = when {
                    pillActive -> n4.textOnPrimary
                    passiveOnline -> n4.success
                    else -> n4.textMuted
                },
                backgroundColor = when {
                    pillActive -> n4.primaryStart
                    passiveOnline -> n4.successSoft
                    else -> n4.grooveStart
                },
                dotColor = if (passiveOnline) n4.successIndicator else null,
            )
        }
    }
}

