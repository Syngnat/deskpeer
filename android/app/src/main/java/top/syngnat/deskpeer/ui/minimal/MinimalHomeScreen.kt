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
import top.syngnat.deskpeer.ui.components.RemoteUpdateFleetBanner
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant
import top.syngnat.deskpeer.ui.design.components.Card as DesignCard
import top.syngnat.deskpeer.ui.design.components.Field as DesignField
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette

@Composable
fun MinimalHomeScreen(
    uiState: AppUiState,
    onRefresh: () -> Unit,
    onOpenAssist: () -> Unit,
    onApproveQrLogin: (String, (Boolean) -> Unit) -> Unit,
    onToggleFavorite: (Device) -> Unit,
    onSetForceTurn: (Boolean) -> Unit,
    onShowNotice: (String) -> Unit,
    onWakeDevice: (Device, String?) -> Unit,
    onUpdateDevice: (Device) -> Unit = {},
    onUpdateAllDevices: () -> Unit = {},
    onConnect: (Device, String?, String) -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    val wolGatewayNotice = stringResource(R.string.wol_gateway_notice)
    val unsupportedMobileNotice = stringResource(R.string.mobile_remote_control_unsupported)

    var searching by rememberSaveable { mutableStateOf(false) }
    var query by rememberSaveable { mutableStateOf("") }
    var favoritesCollapsed by rememberSaveable { mutableStateOf(false) }
    var onlineCollapsed by rememberSaveable { mutableStateOf(false) }
    var offlineCollapsed by rememberSaveable { mutableStateOf(false) }
    var selectedDeviceId by rememberSaveable { mutableStateOf<String?>(null) }
    val selectedDevice = selectedDeviceId?.let { id -> uiState.devices.firstOrNull { it.id == id } }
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

    val devices = uiState.devices
    val computers = remember(devices) { devices.filter { !it.isWoLRelay } }
    val onlineCount = computers.count { it.online }
    val favoriteDevices = remember(devices) {
        devices.filter { it.favorite }.sortedByDescending { it.online }
    }
    val onlineDevices = remember(devices) {
        devices.filter { it.online && !it.favorite }.sortedBy { it.name.lowercase() }
    }
    val offlineDevices = remember(devices) {
        devices.filter { !it.online && !it.favorite }.sortedBy { it.name.lowercase() }
    }
    val heroDevice = favoriteDevices.firstOrNull { it.online && it.isRemoteControllable }
        ?: onlineDevices.firstOrNull { it.isRemoteControllable }
        ?: devices.firstOrNull { it.isRemoteControllable }
        ?: devices.firstOrNull()

    val trimmedQuery = query.trim().lowercase()
    val queryMatches = remember(devices, trimmedQuery) {
        if (trimmedQuery.isEmpty()) {
            emptyList()
        } else {
            devices.filter { device ->
                device.name.lowercase().contains(trimmedQuery) ||
                    device.deviceCode.lowercase().contains(trimmedQuery) ||
                    device.groupName.lowercase().contains(trimmedQuery) ||
                    device.platform.lowercase().contains(trimmedQuery)
            }
        }
    }

    fun openDevice(device: Device) {
        when {
            device.isWoLRelay -> onShowNotice(wolGatewayNotice)
            device.isRemoteControllable -> selectedDeviceId = device.id
            else -> onShowNotice(unsupportedMobileNotice)
        }
    }

    LazyColumn(
        modifier = Modifier
            .fillMaxSize()
            .background(p.bg)
            .windowInsetsPadding(WindowInsets.statusBars.only(WindowInsetsSides.Top)),
        contentPadding = PaddingValues(start = 20.dp, end = 20.dp, top = 10.dp, bottom = 26.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        item {
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Text(
                        text = stringResource(R.string.home_greeting),
                        color = p.textPrimary,
                        fontSize = 26.sp,
                        fontWeight = FontWeight.Bold,
                        maxLines = 1,
                    )
                    Text(
                        text = stringResource(R.string.minimal_online_summary, onlineCount, computers.size),
                        color = p.textMuted,
                        fontSize = 12.sp,
                        maxLines = 1,
                    )
                }
                DesignButton(
                    label = "",
                    variant = DesignButtonVariant.Secondary,
                    icon = Icons.Outlined.Search,
                    height = 38.dp,
                    paddingHorizontal = 10.dp,
                    paddingVertical = 10.dp,
                    iconSize = 18.dp,
                    disabledAlpha = 1f,
                    iconOnly = true,
                    contentDescription = stringResource(R.string.search_devices_hint),
                    foregroundColor = p.textSecondary,
                    onClick = {
                        searching = !searching
                        if (!searching) {
                            query = ""
                        }
                    },
                )
                Spacer(Modifier.size(8.dp))
                DesignButton(
                    label = "",
                    variant = DesignButtonVariant.Secondary,
                    icon = Icons.Outlined.Refresh,
                    height = 38.dp,
                    paddingHorizontal = 10.dp,
                    paddingVertical = 10.dp,
                    iconSize = 18.dp,
                    disabledAlpha = 1f,
                    disabled = uiState.busy,
                    iconOnly = true,
                    contentDescription = stringResource(R.string.accessibility_refresh),
                    foregroundColor = p.textSecondary,
                    onClick = { onRefresh() },
                )
            }
        }

        if (searching) {
            item {
                DesignField(
                    value = query,
                    onChange = { query = it },
                    placeholder = stringResource(R.string.search_devices_hint),
                )
            }
        }

        if (!searching) {
            item {
                RemoteUpdateFleetBanner(uiState = uiState, onUpdateAll = onUpdateAllDevices)
            }
            item {
                if (heroDevice == null) {
                    MinimalEmptyHero(onOpenAssist = onOpenAssist, onRefresh = onRefresh)
                } else {
                    MinimalHero(device = heroDevice) { openDevice(heroDevice) }
                }
            }
            item {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    MinimalQuickChip(
                        icon = Icons.Outlined.Link,
                        label = stringResource(R.string.quick_code_title),
                        modifier = Modifier.weight(1f),
                    ) { onOpenAssist() }
                    MinimalQuickChip(
                        icon = Icons.Outlined.QrCodeScanner,
                        label = stringResource(R.string.minimal_scan_qr_login),
                        modifier = Modifier.weight(1f),
                    ) { showQrScanner = true }
                    MinimalQuickChip(
                        icon = Icons.Outlined.Refresh,
                        label = stringResource(R.string.action_refresh),
                        modifier = Modifier.weight(1f),
                    ) { onRefresh() }
                }
            }
        }

        if (searching && trimmedQuery.isNotEmpty()) {
            item {
                MinimalSectionHeader(
                    title = stringResource(R.string.minimal_search_results, queryMatches.size),
                )
            }
            if (queryMatches.isEmpty()) {
                item {
                    DesignCard(modifier = Modifier.fillMaxWidth(), padding = 22.dp) {
                        Text(
                            text = stringResource(R.string.minimal_no_matches),
                            color = p.textPrimary,
                            fontSize = 15.sp,
                            fontWeight = FontWeight.SemiBold,
                        )
                        Spacer(Modifier.size(4.dp))
                        Text(
                            text = stringResource(R.string.minimal_no_matches_hint),
                            color = p.textSecondary,
                            fontSize = 12.sp,
                        )
                    }
                }
            } else {
                items(queryMatches, key = { "search-${it.id}" }) { device ->
                    MinimalDeviceRow(
                        device = device,
                        latestHostVersion = uiState.latestKnownHostVersion,
                        onClick = { openDevice(device) },
                        onToggleFavorite = { onToggleFavorite(device) },
                    )
                }
            }
        }

        if (!searching || trimmedQuery.isEmpty()) {
            if (favoriteDevices.isNotEmpty()) {
                item {
                    MinimalSectionHeader(
                        title = stringResource(R.string.minimal_favorites),
                        count = favoriteDevices.size,
                        expanded = !favoritesCollapsed,
                        onClick = { favoritesCollapsed = !favoritesCollapsed },
                    )
                }
                if (!favoritesCollapsed) {
                    items(favoriteDevices, key = { "fav-${it.id}" }) { device ->
                        MinimalDeviceRow(
                            device = device,
                            latestHostVersion = uiState.latestKnownHostVersion,
                            onClick = { openDevice(device) },
                            onToggleFavorite = { onToggleFavorite(device) },
                        )
                    }
                }
            }
            if (onlineDevices.isNotEmpty()) {
                item {
                    MinimalSectionHeader(
                        title = stringResource(R.string.minimal_online_devices),
                        count = onlineDevices.size,
                        expanded = !onlineCollapsed,
                        onClick = { onlineCollapsed = !onlineCollapsed },
                    )
                }
                if (!onlineCollapsed) {
                    items(onlineDevices, key = { "online-${it.id}" }) { device ->
                        MinimalDeviceRow(
                            device = device,
                            latestHostVersion = uiState.latestKnownHostVersion,
                            onClick = { openDevice(device) },
                            onToggleFavorite = { onToggleFavorite(device) },
                        )
                    }
                }
            }
            if (offlineDevices.isNotEmpty()) {
                item {
                    MinimalSectionHeader(
                        title = stringResource(R.string.minimal_offline_devices),
                        count = offlineDevices.size,
                        expanded = !offlineCollapsed,
                        onClick = { offlineCollapsed = !offlineCollapsed },
                    )
                }
                if (!offlineCollapsed) {
                    items(offlineDevices, key = { "offline-${it.id}" }) { device ->
                        MinimalDeviceRow(
                            device = device,
                            latestHostVersion = uiState.latestKnownHostVersion,
                            onClick = { openDevice(device) },
                            onToggleFavorite = { onToggleFavorite(device) },
                        )
                    }
                }
            }
        }
    }

    selectedDevice?.let { device ->
        MinimalConnectionSheet(
            device = device,
            wolGateways = uiState.devices.filter { it.isWoLRelay },
            latestHostVersion = uiState.latestKnownHostVersion,
            updateBusy = device.id in uiState.remoteUpdateDeviceBusyIds,
            forceTurn = uiState.forceTurn,
            onSetForceTurn = onSetForceTurn,
            onDismiss = { selectedDeviceId = null },
            onWake = { relayId ->
                selectedDeviceId = null
                onWakeDevice(device, relayId)
            },
            onTriggerUpdate = { onUpdateDevice(device) },
            onConnect = { target, pin, sessionKind ->
                selectedDeviceId = null
                onConnect(target, pin, sessionKind)
            },
        )
    }
}

