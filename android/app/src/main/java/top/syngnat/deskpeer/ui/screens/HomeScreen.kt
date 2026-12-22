package top.syngnat.deskpeer.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowForward
import androidx.compose.material.icons.outlined.Computer
import androidx.compose.material.icons.outlined.Devices
import androidx.compose.material.icons.outlined.FolderCopy
import androidx.compose.material.icons.outlined.Password
import androidx.compose.material.icons.outlined.Person
import androidx.compose.material.icons.outlined.QrCodeScanner
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.Smartphone
import androidx.compose.material.icons.outlined.Star
import androidx.compose.material.icons.outlined.StarOutline
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.SheetState
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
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
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.syngnat.deskpeer.AppUiState
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.Device
import top.syngnat.deskpeer.core.model.SessionKind
import top.syngnat.deskpeer.core.session.RemoteCodeFormatter
import top.syngnat.deskpeer.ui.MobileTab
import top.syngnat.deskpeer.ui.components.BrandLockup
import top.syngnat.deskpeer.ui.design.components.BottomBar as DesignBottomBar
import top.syngnat.deskpeer.ui.design.components.BottomBarItem
import top.syngnat.deskpeer.ui.design.components.Field as DesignField
import top.syngnat.deskpeer.ui.design.components.ScreenBackground as DesignScreenBackground
import top.syngnat.deskpeer.ui.design.components.Card as DesignCard
import top.syngnat.deskpeer.ui.components.ConnectionSheetRemoteUpdateCard
import top.syngnat.deskpeer.ui.components.DeviceUpdateStatusPill
import top.syngnat.deskpeer.ui.components.QrScannerDialog
import top.syngnat.deskpeer.ui.components.RemoteUpdateFleetBanner
import top.syngnat.deskpeer.ui.design.components.SectionLabel as DesignSectionLabel
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun HomeScreen(
    uiState: AppUiState,
    onRefresh: () -> Unit,
    onOpenGuest: () -> Unit,
    onOpenSettings: () -> Unit,
    onToggleFavorite: (Device) -> Unit = {},
    onSetForceTurn: (Boolean) -> Unit = {},
    onApproveQrLogin: (String, (Boolean) -> Unit) -> Unit = { _, _ -> },
    onShowNotice: (String) -> Unit = {},
    onWakeDevice: (Device, String?) -> Unit = { _, _ -> },
    onUpdateDevice: (Device) -> Unit = {},
    onUpdateAllDevices: () -> Unit = {},
    onConnect: (Device, String?, String) -> Unit,
    showBottomBar: Boolean = true,
    applyBottomInsets: Boolean = true,
) {
    val p = LocalDeskPeerPalette.current
    val unsupportedMobileNotice = stringResource(R.string.mobile_remote_control_unsupported)
    var selectedDeviceId by rememberSaveable { mutableStateOf<String?>(null) }
    val selectedDevice = selectedDeviceId?.let { id -> uiState.devices.firstOrNull { it.id == id } }
    var searchQuery by rememberSaveable { mutableStateOf("") }
    var filterTab by rememberSaveable { mutableIntStateOf(0) } // 0=All, 1=Online, 2=Favorites
    var showQrScanner by rememberSaveable { mutableStateOf(false) }
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val computerDevices = uiState.devices.filterNot { it.isWoLRelay }
    val onlineCount = computerDevices.count { it.online }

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
            val matchesFilter = when (filterTab) {
                1 -> d.online
                2 -> d.favorite
                else -> true
            }
            val matchesQuery = q.isEmpty() ||
                d.name.lowercase().contains(q) ||
                d.groupName.lowercase().contains(q) ||
                d.platform.lowercase().contains(q) ||
                d.id.lowercase().contains(q)
            matchesFilter && matchesQuery
        }.sortedWith(compareByDescending<Device> { it.favorite }.thenByDescending { it.online }.thenBy { it.name.lowercase() })
    }

    DesignScreenBackground(applyBottomInsets = applyBottomInsets) {
        Row(
            Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            BrandLockup(compact = true)
            Spacer(Modifier.weight(1f))
            val rtt = uiState.signalRttMs
            val pop = uiState.signalEdgePop
            if (rtt != null) {
                DesignStatusPill(
                    text = if (!pop.isNullOrBlank()) {
                        stringResource(R.string.settings_rtt_ms_pop, rtt, pop)
                    } else {
                        stringResource(R.string.settings_rtt_ms, rtt)
                    },
                    tint = p.success,
                )
            } else {
                DesignStatusPill(
                    text = stringResource(R.string.signal_offline),
                    tint = p.textMuted,
                )
            }
            Spacer(Modifier.size(4.dp))
            if (uiState.loggedIn) {
                IconButton(
                    onClick = { showQrScanner = true },
                    enabled = !uiState.busy,
                    modifier = Modifier.size(44.dp),
                ) {
                    Icon(
                        Icons.Outlined.QrCodeScanner,
                        contentDescription = stringResource(R.string.accessibility_qr_scan),
                        tint = p.accent,
                    )
                }
            }
            IconButton(
                onClick = onRefresh,
                enabled = !uiState.busy,
                modifier = Modifier.size(44.dp),
            ) {
                Icon(
                    Icons.Outlined.Refresh,
                    contentDescription = stringResource(R.string.accessibility_refresh),
                    tint = p.textSecondary,
                )
            }
            val openSettingsDesc = stringResource(R.string.accessibility_settings)
            Box(
                modifier = Modifier
                    .size(44.dp)
                    .clip(CircleShape)
                    .clickable(role = Role.Button, onClick = onOpenSettings)
                    .semantics { contentDescription = openSettingsDesc },
                contentAlignment = Alignment.Center,
            ) {
                Box(
                    modifier = Modifier
                        .size(32.dp)
                        .clip(CircleShape)
                        .background(p.accentSoft)
                        .border(1.dp, p.accentBorder, CircleShape),
                    contentAlignment = Alignment.Center,
                ) {
                    Text(
                        uiState.user?.email?.firstOrNull()?.uppercase() ?: "G",
                        color = p.accent,
                        fontWeight = FontWeight.Bold,
                        fontSize = 13.sp,
                    )
                }
            }
        }
        if (uiState.busy) {
            LinearProgressIndicator(
                Modifier.fillMaxWidth().height(2.dp),
                color = p.accent,
                trackColor = p.surfaceAlt,
            )
        }
        LazyColumn(
            modifier = Modifier.fillMaxWidth().weight(1f),
            contentPadding = PaddingValues(start = 20.dp, end = 20.dp, top = 8.dp, bottom = 20.dp),
            verticalArrangement = Arrangement.spacedBy(0.dp),
        ) {
            item {
                Text(
                    stringResource(R.string.home_greeting),
                    color = p.textPrimary,
                    style = MaterialTheme.typography.displayMedium,
                )
                Spacer(Modifier.height(4.dp))
                Text(
                    if (computerDevices.isEmpty()) {
                        stringResource(R.string.home_subtitle)
                    } else {
                        stringResource(R.string.home_online_summary, onlineCount, computerDevices.size)
                    },
                    color = p.textSecondary,
                    style = MaterialTheme.typography.bodyMedium,
                )
                Spacer(Modifier.height(16.dp))
                QuickCodePanel(onOpenGuest)
                RemoteUpdateFleetBanner(
                    uiState = uiState,
                    onUpdateAll = onUpdateAllDevices,
                    modifier = Modifier.padding(top = 12.dp),
                )
                Spacer(Modifier.height(16.dp))
                DesignField(
                    value = searchQuery,
                    onChange = { searchQuery = it },
                    label = stringResource(R.string.search_devices_hint),
                )
                Spacer(Modifier.height(10.dp))
                Row(
                    modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    FilterChipItem(stringResource(R.string.filter_all), filterTab == 0) { filterTab = 0 }
                    FilterChipItem(stringResource(R.string.filter_online), filterTab == 1) { filterTab = 1 }
                    FilterChipItem(stringResource(R.string.filter_favorites), filterTab == 2) { filterTab = 2 }
                }
                Spacer(Modifier.height(14.dp))
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    DesignSectionLabel(stringResource(R.string.label_computers))
                    Spacer(Modifier.weight(1f))
                    if (filteredDevices.isNotEmpty()) {
                        Text(
                            stringResource(R.string.devices_count, filteredDevices.size),
                            color = p.textMuted,
                            style = MaterialTheme.typography.labelMedium,
                        )
                    }
                }
                Spacer(Modifier.height(8.dp))
            }
            if (filteredDevices.isEmpty()) {
                item { EmptyComputersPanel() }
            } else {
                item {
                    DesignCard(modifier = Modifier.fillMaxWidth(), padding = 0.dp) {
                        filteredDevices.forEachIndexed { index, device ->
                            DeviceRow(
                                device = device,
                                latestHostVersion = uiState.latestKnownHostVersion,
                                onToggleFavorite = { onToggleFavorite(device) },
                                onClick = {
                                    if (device.isWoLRelay || device.isRemoteControllable) {
                                        selectedDeviceId = device.id
                                    } else {
                                        onShowNotice(unsupportedMobileNotice)
                                    }
                                },
                            )
                            if (index != filteredDevices.lastIndex) {
                                HorizontalDivider(color = p.border, thickness = 1.dp)
                            }
                        }
                    }
                }
            }
            item { Spacer(Modifier.height(20.dp)) }
        }
        if (showBottomBar) {
            DesignBottomBar(
                items = listOf(
                    BottomBarItem(
                        id = MobileTab.PRIMARY.name,
                        label = stringResource(if (uiState.loggedIn) R.string.bottom_devices else R.string.bottom_sign_in),
                        icon = if (uiState.loggedIn) Icons.Outlined.Devices else Icons.Outlined.Person,
                    ),
                    BottomBarItem(
                        id = MobileTab.GUEST.name,
                        label = stringResource(R.string.bottom_code),
                        icon = Icons.Outlined.QrCodeScanner,
                    ),
                    BottomBarItem(
                        id = MobileTab.SETTINGS.name,
                        label = stringResource(R.string.bottom_settings),
                        icon = Icons.Outlined.Settings,
                    ),
                ),
                selectedId = MobileTab.PRIMARY.name,
                onSelect = { id ->
                    when (MobileTab.valueOf(id)) {
                        MobileTab.GUEST -> onOpenGuest()
                        MobileTab.SETTINGS -> onOpenSettings()
                        MobileTab.PRIMARY -> Unit
                    }
                },
                modifier = Modifier.fillMaxWidth(),
            )
        }
    }

    selectedDevice?.let { device ->
        val wolGateways = uiState.devices.filter { it.isWoLRelay }
        ConnectionSheet(
            device = device,
            wolGateways = wolGateways,
            latestHostVersion = uiState.latestKnownHostVersion,
            updateBusy = device.id in uiState.remoteUpdateDeviceBusyIds,
            forceTurn = uiState.forceTurn,
            onSetForceTurn = onSetForceTurn,
            sheetState = sheetState,
            onDismiss = { selectedDeviceId = null },
            onWake = { relayDeviceId ->
                selectedDeviceId = null
                onWakeDevice(device, relayDeviceId)
            },
            onTriggerUpdate = { onUpdateDevice(device) },
            onConnect = { selected, pin, sessionKind ->
                selectedDeviceId = null
                onConnect(selected, pin, sessionKind)
            },
        )
    }
}

@Composable
private fun FilterChipItem(label: String, selected: Boolean, onClick: () -> Unit) {
    val p = LocalDeskPeerPalette.current
    Box(
        modifier = Modifier
            .defaultMinSize(minHeight = 40.dp)
            .clip(CircleShape)
            .background(if (selected) p.accentSoft else p.surface)
            .border(1.dp, if (selected) p.accentBorder else p.border, CircleShape)
            .clickable(onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 8.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = label,
            color = if (selected) p.accent else p.textSecondary,
            style = MaterialTheme.typography.labelLarge,
            textAlign = TextAlign.Center,
            maxLines = 1,
            softWrap = false,
        )
    }
}

@Composable
private fun QuickCodePanel(onClick: () -> Unit) {
    val p = LocalDeskPeerPalette.current
    DesignCard(
        modifier = Modifier.fillMaxWidth().clickable(onClick = onClick),
        fill = p.surfaceAlt,
        borderColor = p.accentBorder,
        padding = 0.dp,
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 14.dp, vertical = 13.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(
                Modifier.size(38.dp).clip(RoundedCornerShape(11.dp)).background(p.accentSoft).border(1.dp, p.accentBorder, RoundedCornerShape(11.dp)),
                contentAlignment = Alignment.Center,
            ) {
                Icon(Icons.Outlined.QrCodeScanner, contentDescription = null, tint = p.accent, modifier = Modifier.size(20.dp))
            }
            Spacer(Modifier.size(11.dp))
            Column(Modifier.weight(1f)) {
                Text(stringResource(R.string.quick_code_title), color = p.textPrimary, style = MaterialTheme.typography.titleMedium)
                Spacer(Modifier.height(2.dp))
                Text(stringResource(R.string.quick_code_body), color = p.textSecondary, style = MaterialTheme.typography.bodyMedium)
            }
            Spacer(Modifier.size(8.dp))
            Icon(Icons.AutoMirrored.Outlined.ArrowForward, contentDescription = null, tint = p.accent, modifier = Modifier.size(18.dp))
        }
    }
}

@Composable
private fun EmptyComputersPanel() {
    val p = LocalDeskPeerPalette.current
    DesignCard(modifier = Modifier.fillMaxWidth(), padding = 22.dp) {
        Box(
            Modifier.size(46.dp).clip(RoundedCornerShape(14.dp)).background(p.accentSoft),
            contentAlignment = Alignment.Center,
        ) {
            Icon(Icons.Outlined.Computer, contentDescription = null, tint = p.accent, modifier = Modifier.size(23.dp))
        }
        Spacer(Modifier.height(16.dp))
        Text(stringResource(R.string.devices_empty_title), color = p.textPrimary, style = MaterialTheme.typography.headlineMedium)
        Spacer(Modifier.height(7.dp))
        Text(stringResource(R.string.devices_empty_body), color = p.textSecondary, style = MaterialTheme.typography.bodyMedium)
    }
}

@Composable
private fun DeviceRow(device: Device, latestHostVersion: String, onToggleFavorite: () -> Unit, onClick: () -> Unit) {
    val p = LocalDeskPeerPalette.current
    val online = device.online
    val controllable = device.isRemoteControllable
    val platform = when (device.platform.trim().lowercase()) {
        "windows" -> stringResource(R.string.device_platform_windows)
        "darwin", "macos" -> stringResource(R.string.device_platform_macos)
        "linux" -> stringResource(R.string.device_platform_linux)
        "android" -> stringResource(R.string.device_platform_android)
        "ios" -> stringResource(R.string.device_platform_ios)
        else -> stringResource(R.string.device_platform_unknown)
    }
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            Modifier
                .size(40.dp)
                .clip(RoundedCornerShape(11.dp))
                .background(if (online) p.accentSoft else p.surfaceAlt)
                .border(1.dp, if (online) p.accentBorder else p.border, RoundedCornerShape(11.dp)),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                if (device.isMobilePlatform) Icons.Outlined.Smartphone else Icons.Outlined.Computer,
                contentDescription = null,
                tint = if (online) p.accent else p.textMuted,
                modifier = Modifier.size(20.dp),
            )
        }
        Spacer(Modifier.size(11.dp))
        Column(Modifier.weight(1f)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(
                    device.name,
                    color = p.textPrimary,
                    style = MaterialTheme.typography.titleMedium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
                if (device.groupName.isNotBlank()) {
                    Spacer(Modifier.size(6.dp))
                    Text(
                        device.groupName,
                        color = p.amethyst,
                        style = MaterialTheme.typography.labelMedium,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier
                            .clip(CircleShape)
                            .background(p.amethystSoft)
                            .padding(horizontal = 6.dp, vertical = 1.dp),
                    )
                }
            }
            Spacer(Modifier.height(3.dp))
            Row(verticalAlignment = Alignment.CenterVertically) {
                Box(
                    Modifier.size(6.dp).clip(CircleShape).background(if (online) p.success else p.textMuted),
                )
                Spacer(Modifier.size(6.dp))
                Text(
                    stringResource(if (online) R.string.device_online else R.string.device_offline),
                    color = if (online) p.success else p.textMuted,
                    style = MaterialTheme.typography.labelMedium,
                )
                val fp = device.fingerprintShort()
                val fpDisplay = if (fp == "UNVERIFIED") fp else fp.take(9)
                val verPart = device.appVersion.takeIf { it.isNotBlank() }?.let { " · v$it" }.orEmpty()
                val metaSuffix = when {
                    device.isWoLRelay -> " · $platform$verPart · ${stringResource(R.string.wol_gateway_label)}"
                    controllable -> " · $platform$verPart · $fpDisplay"
                    else -> " · $platform · ${stringResource(R.string.mobile_remote_control_unsupported)}"
                }
                Text(metaSuffix, color = p.textMuted, style = MaterialTheme.typography.labelMedium, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            Spacer(Modifier.height(4.dp))
            DeviceUpdateStatusPill(device = device, latestHostVersion = latestHostVersion)
        }
        IconButton(onClick = onToggleFavorite, modifier = Modifier.size(48.dp)) {
            Icon(
                if (device.favorite) Icons.Outlined.Star else Icons.Outlined.StarOutline,
                contentDescription = stringResource(R.string.accessibility_toggle_favorite),
                tint = if (device.favorite) p.accent else p.textMuted,
                modifier = Modifier.size(20.dp),
            )
        }
        if (controllable) {
            Icon(Icons.AutoMirrored.Outlined.ArrowForward, contentDescription = null, tint = p.textMuted, modifier = Modifier.size(16.dp))
        }
    }
}



@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ConnectionSheet(
    device: Device,
    wolGateways: List<Device> = emptyList(),
    latestHostVersion: String,
    updateBusy: Boolean,
    forceTurn: Boolean,
    onSetForceTurn: (Boolean) -> Unit,
    sheetState: SheetState,
    onDismiss: () -> Unit,
    onWake: (String?) -> Unit = {},
    onTriggerUpdate: () -> Unit = {},
    onConnect: (Device, String?, String) -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    var sessionKind by rememberSaveable(device.id) { mutableStateOf(SessionKind.DESKTOP) }
    var selectedRelayId by rememberSaveable(device.id) { mutableStateOf<String?>(null) }
    val isDesktop = sessionKind == SessionKind.DESKTOP
    val isFiles = sessionKind == SessionKind.FILES
    val isAgentCli = sessionKind == SessionKind.AGENT
    val isRemoteShell = sessionKind == SessionKind.SHELL
    var pinMode by remember(device.id) { mutableStateOf(false) }
    var pin by remember(device.id) { mutableStateOf("") }
    var pinError by remember(device.id) { mutableStateOf<String?>(null) }
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = p.surface,
        contentColor = p.textPrimary,
        dragHandle = {
            Box(
                Modifier.padding(top = 10.dp, bottom = 8.dp)
                    .size(width = 40.dp, height = 4.dp)
                    .clip(CircleShape)
                    .background(p.border),
            )
        },
    ) {
        Column(
            Modifier
                .fillMaxWidth()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 22.dp, vertical = 8.dp),
        ) {
            DesignSectionLabel(
                stringResource(if (device.isWoLRelay) R.string.wol_gateway_label else R.string.connection_sheet_eyebrow),
                modifier = Modifier.padding(bottom = 8.dp),
            )
            Text(
                if (device.isWoLRelay) device.name else stringResource(R.string.connection_sheet_title, device.name),
                color = p.textPrimary,
                style = MaterialTheme.typography.headlineMedium,
            )
            if (device.isWoLRelay) {
                val verPart = device.appVersion.takeIf { it.isNotBlank() }?.let { " · v$it" }.orEmpty()
                val statusLabel = stringResource(if (device.online) R.string.device_online else R.string.device_offline)
                Spacer(Modifier.height(4.dp))
                Text(
                    "${device.platform.uppercase()}$verPart · $statusLabel",
                    color = p.textMuted,
                    style = MaterialTheme.typography.labelMedium,
                )
                Spacer(Modifier.height(6.dp))
                Text(
                    stringResource(R.string.wol_gateway_notice),
                    color = p.textSecondary,
                    style = MaterialTheme.typography.bodyMedium,
                )
                Spacer(Modifier.height(10.dp))
                ConnectionSheetRemoteUpdateCard(
                    device = device,
                    latestHostVersion = latestHostVersion,
                    busy = updateBusy,
                    onTriggerUpdate = onTriggerUpdate,
                )
                Spacer(Modifier.height(24.dp))
                return@Column
            }
            val formattedDeviceCode = RemoteCodeFormatter.format(device.deviceCode)
            if (formattedDeviceCode.isNotEmpty()) {
                Spacer(Modifier.height(4.dp))
                Text(
                    stringResource(R.string.device_code_label, formattedDeviceCode),
                    color = p.textSecondary,
                    style = MaterialTheme.typography.bodyMedium,
                )
            }
            Spacer(Modifier.height(10.dp))
            ConnectionSheetRemoteUpdateCard(
                device = device,
                latestHostVersion = latestHostVersion,
                busy = updateBusy,
                onTriggerUpdate = onTriggerUpdate,
            )
            Spacer(Modifier.height(12.dp))
            DesignSectionLabel(stringResource(R.string.session_kind_label), modifier = Modifier.padding(bottom = 6.dp))
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    SessionKindChip(
                        label = stringResource(R.string.session_kind_desktop),
                        selected = isDesktop,
                        modifier = Modifier.weight(1f),
                    ) { sessionKind = SessionKind.DESKTOP }
                    SessionKindChip(
                        label = stringResource(R.string.session_kind_files),
                        selected = isFiles,
                        modifier = Modifier.weight(1f),
                    ) { sessionKind = SessionKind.FILES }
                }
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    SessionKindChip(
                        label = stringResource(R.string.session_kind_agent),
                        selected = isAgentCli,
                        modifier = Modifier.weight(1f),
                    ) { sessionKind = SessionKind.AGENT }
                    SessionKindChip(
                        label = stringResource(R.string.session_kind_shell),
                        selected = isRemoteShell,
                        modifier = Modifier.weight(1f),
                    ) { sessionKind = SessionKind.SHELL }
                }
            }
            if (!isDesktop) {
                Spacer(Modifier.height(8.dp))
                Row(
                    Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(12.dp))
                        .background(p.surfaceAlt)
                        .border(1.dp, p.border, RoundedCornerShape(12.dp))
                        .padding(horizontal = 12.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Icon(
                        if (isFiles) Icons.Outlined.FolderCopy else Icons.Outlined.Terminal,
                        contentDescription = null,
                        tint = p.accent,
                        modifier = Modifier.size(16.dp),
                    )
                    Text(
                        stringResource(
                            when {
                                isFiles -> R.string.session_kind_files_hint
                                isRemoteShell -> R.string.session_kind_shell_hint
                                else -> R.string.session_kind_agent_hint
                            },
                        ),
                        color = p.textSecondary,
                        style = MaterialTheme.typography.labelMedium,
                    )
                }
            }
            Spacer(Modifier.height(12.dp))
            Row(
                Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(14.dp))
                    .background(p.surfaceAlt)
                    .border(1.dp, p.border, RoundedCornerShape(14.dp))
                    .padding(horizontal = 14.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(Modifier.weight(1f)) {
                    Text(stringResource(R.string.settings_use_turn), color = p.textPrimary, style = MaterialTheme.typography.labelLarge)
                    Spacer(Modifier.height(2.dp))
                    Text(stringResource(R.string.settings_use_turn_hint), color = p.textMuted, style = MaterialTheme.typography.labelMedium)
                }
                Spacer(Modifier.size(14.dp))
                Switch(checked = forceTurn, onCheckedChange = onSetForceTurn)
            }
            Spacer(Modifier.height(12.dp))
            val directConnectRes = when {
                isFiles -> R.string.connect_file_transfer
                isAgentCli -> R.string.connect_agent_cli
                isRemoteShell -> R.string.connect_remote_shell
                else -> R.string.connect_direct
            }
            val unattendedConnectRes = when {
                isFiles -> R.string.connect_file_transfer_unattended
                isAgentCli -> R.string.connect_agent_cli_unattended
                isRemoteShell -> R.string.connect_remote_shell_unattended
                else -> R.string.connect_unattended
            }
            if (!device.online && device.macAddress.isNotBlank()) {
                if (device.isSelectedMacWireless) {
                    Text(
                        text = stringResource(R.string.wol_wireless_mac_warning),
                        color = p.warning,
                        style = MaterialTheme.typography.labelMedium,
                    )
                    Spacer(Modifier.height(8.dp))
                }
                if (wolGateways.isNotEmpty()) {
                    DesignSectionLabel(
                        stringResource(R.string.wol_gateway_picker_label),
                        modifier = Modifier.padding(bottom = 6.dp),
                    )
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .horizontalScroll(rememberScrollState()),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        FilterChipItem(
                            label = stringResource(R.string.wol_gateway_auto),
                            selected = selectedRelayId == null,
                            onClick = { selectedRelayId = null },
                        )
                        wolGateways.forEach { gw ->
                            val statusLabel = stringResource(if (gw.online) R.string.device_online else R.string.device_offline)
                            FilterChipItem(
                                label = "${gw.name} · $statusLabel",
                                selected = selectedRelayId == gw.id,
                                onClick = { selectedRelayId = gw.id },
                            )
                        }
                    }
                    Spacer(Modifier.height(10.dp))
                }
                DesignButton(
                    label = stringResource(R.string.action_wake_pc),
                    disabled = false,
                    onClick = { onWake(selectedRelayId) },
                )
                Spacer(Modifier.height(10.dp))
            }
            ConnectionOption(
                when {
                    isFiles -> Icons.Outlined.FolderCopy
                    !isDesktop -> Icons.Outlined.Terminal
                    else -> Icons.Outlined.Computer
                },
                stringResource(R.string.direct_option_title),
                stringResource(R.string.direct_option_body),
                stringResource(directConnectRes),
                enabled = device.online,
            ) { onConnect(device, null, sessionKind) }
            Spacer(Modifier.height(10.dp))
            ConnectionOption(
                Icons.Outlined.Password,
                stringResource(R.string.unattended_option_title),
                stringResource(R.string.unattended_option_body),
                stringResource(unattendedConnectRes),
                selected = pinMode,
                enabled = device.online,
            ) { pinMode = true }
            if (pinMode) {
                Spacer(Modifier.height(14.dp))
                DesignField(
                    value = pin,
                    onChange = { pin = it.filter(Char::isDigit).take(6); pinError = null },
                    label = stringResource(R.string.label_unattended_pin),
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.NumberPassword),
                    hasError = pinError != null,
                    error = pinError?.let { stringResource(R.string.error_pin_length) },
                )
                Spacer(Modifier.height(8.dp))
                Text(stringResource(R.string.helper_unattended_pin), color = p.textMuted, style = MaterialTheme.typography.bodyMedium)
                Spacer(Modifier.height(16.dp))
                DesignButton(
                    label = stringResource(unattendedConnectRes),
                    disabled = !(device.online),
                    onClick = {
                        if (pin.length != 6) pinError = "pin_length" else onConnect(device, pin, sessionKind)
                    },
                )
            }
            Spacer(Modifier.height(28.dp))
        }
    }
}

@Composable
private fun SessionKindChip(label: String, selected: Boolean, modifier: Modifier = Modifier, onClick: () -> Unit) {
    val p = LocalDeskPeerPalette.current
    Box(
        modifier = modifier
            .defaultMinSize(minHeight = 40.dp)
            .clip(CircleShape)
            .background(if (selected) p.accentSoft else p.surfaceAlt)
            .border(1.dp, if (selected) p.accentBorder else p.border, CircleShape)
            .clickable(role = Role.Tab, onClick = onClick)
            .padding(horizontal = 12.dp, vertical = 8.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = label,
            color = if (selected) p.accent else p.textSecondary,
            style = MaterialTheme.typography.labelLarge,
            textAlign = TextAlign.Center,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun ConnectionOption(
    icon: ImageVector,
    title: String,
    body: String,
    action: String,
    selected: Boolean = false,
    enabled: Boolean = true,
    onClick: () -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(16.dp))
            .background(if (selected && enabled) p.accentSoft else p.surfaceAlt)
            .border(1.dp, if (selected && enabled) p.accentBorder else p.border, RoundedCornerShape(16.dp))
            .clickable(enabled = enabled, onClick = onClick)
            .padding(15.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            Modifier.size(38.dp).clip(RoundedCornerShape(12.dp)).background(p.surface),
            contentAlignment = Alignment.Center,
        ) {
            Icon(icon, contentDescription = null, tint = if (enabled) p.accent else p.textMuted, modifier = Modifier.size(20.dp))
        }
        Spacer(Modifier.size(12.dp))
        Column(Modifier.weight(1f)) {
            Text(title, color = if (enabled) p.textPrimary else p.textMuted, style = MaterialTheme.typography.titleMedium)
            Spacer(Modifier.height(3.dp))
            Text(body, color = if (enabled) p.textSecondary else p.textMuted, style = MaterialTheme.typography.bodyMedium)
            Spacer(Modifier.height(7.dp))
            Text(action, color = if (enabled) p.accent else p.textMuted, style = MaterialTheme.typography.labelLarge)
        }
        Spacer(Modifier.size(8.dp))
        Icon(Icons.AutoMirrored.Outlined.ArrowForward, contentDescription = null, tint = p.textMuted, modifier = Modifier.size(17.dp))
    }
}
