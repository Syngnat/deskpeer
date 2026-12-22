package top.syngnat.deskpeer.ui.minimal

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowForward
import androidx.compose.material.icons.outlined.FolderCopy
import androidx.compose.material.icons.outlined.Power
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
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
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.Device
import top.syngnat.deskpeer.core.model.SessionKind
import top.syngnat.deskpeer.core.session.RemoteCodeFormatter
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.components.ConnectionSheetRemoteUpdateCard
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant
import top.syngnat.deskpeer.ui.design.components.Chip as DesignChip
import top.syngnat.deskpeer.ui.design.components.Field as DesignField
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun MinimalConnectionSheet(
    device: Device,
    wolGateways: List<Device> = emptyList(),
    latestHostVersion: String = "",
    updateBusy: Boolean = false,
    forceTurn: Boolean,
    onSetForceTurn: (Boolean) -> Unit,
    onDismiss: () -> Unit,
    onWake: (String?) -> Unit,
    onTriggerUpdate: () -> Unit = {},
    onConnect: (Device, String?, String) -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    var sessionKind by rememberSaveable(device.id) { mutableStateOf(SessionKind.DESKTOP) }
    var pin by rememberSaveable(device.id) { mutableStateOf("") }
    var pinError by remember(device.id) { mutableStateOf(false) }
    var selectedRelayId by rememberSaveable(device.id) { mutableStateOf<String?>(null) }
    val isDesktop = sessionKind == SessionKind.DESKTOP
    val isFiles = sessionKind == SessionKind.FILES
    val isAgentCli = sessionKind == SessionKind.AGENT
    val isRemoteShell = sessionKind == SessionKind.SHELL
    val canWakeOffline = !device.online && device.macAddress.isNotBlank()
    val connectLabel = when {
        isFiles -> stringResource(R.string.connect_file_transfer)
        isAgentCli -> stringResource(R.string.connect_agent_cli)
        isRemoteShell -> stringResource(R.string.connect_remote_shell)
        pin.isNotEmpty() -> stringResource(R.string.connect_unattended)
        else -> stringResource(R.string.connect_direct)
    }
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = p.surface,
        contentColor = p.textPrimary,
        dragHandle = {
            Box(
                Modifier
                    .padding(top = 10.dp, bottom = 8.dp)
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
                .padding(horizontal = 20.dp)
                .padding(bottom = 28.dp),
        ) {
            Text(
                text = if (device.isWoLRelay) device.name else stringResource(R.string.connection_sheet_title, device.name),
                color = p.textPrimary,
                fontSize = 20.sp,
                fontWeight = FontWeight.Bold,
            )
            if (device.isWoLRelay) {
                val verPart = device.appVersion.takeIf { it.isNotBlank() }?.let { " · v$it" }.orEmpty()
                val statusLabel = stringResource(if (device.online) R.string.device_online else R.string.device_offline)
                Spacer(Modifier.height(3.dp))
                Text(
                    text = "${device.platform.uppercase()}$verPart · $statusLabel",
                    color = p.textMuted,
                    fontSize = 12.sp,
                    fontFamily = FontFamily.Monospace,
                )
                Spacer(Modifier.height(6.dp))
                Text(
                    text = stringResource(R.string.wol_gateway_notice),
                    color = p.textSecondary,
                    fontSize = 13.sp,
                )
                Spacer(Modifier.height(10.dp))
                ConnectionSheetRemoteUpdateCard(
                    device = device,
                    latestHostVersion = latestHostVersion,
                    busy = updateBusy,
                    onTriggerUpdate = onTriggerUpdate,
                )
                return@Column
            }
            val formattedCode = RemoteCodeFormatter.format(device.deviceCode)
            if (formattedCode.isNotBlank()) {
                Spacer(Modifier.height(3.dp))
                Text(
                    text = stringResource(R.string.device_code_label, formattedCode),
                    color = p.textMuted,
                    fontSize = 12.sp,
                    fontFamily = FontFamily.Monospace,
                )
            }
            Spacer(Modifier.height(10.dp))
            ConnectionSheetRemoteUpdateCard(
                device = device,
                latestHostVersion = latestHostVersion,
                busy = updateBusy,
                onTriggerUpdate = onTriggerUpdate,
            )
            Spacer(Modifier.height(14.dp))
            Text(
                text = stringResource(R.string.session_kind_label),
                color = p.textSecondary,
                fontSize = 12.sp,
                fontWeight = FontWeight.SemiBold,
            )
            Spacer(Modifier.height(8.dp))
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                DesignChip(
                    text = stringResource(R.string.session_kind_desktop),
                    selected = isDesktop,
                    modifier = Modifier.weight(1f),
                ) { sessionKind = SessionKind.DESKTOP }
                DesignChip(
                    text = stringResource(R.string.session_kind_files),
                    selected = isFiles,
                    modifier = Modifier.weight(1f),
                ) { sessionKind = SessionKind.FILES }
            }
            Spacer(Modifier.height(8.dp))
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                DesignChip(
                    text = stringResource(R.string.session_kind_agent),
                    selected = isAgentCli,
                    modifier = Modifier.weight(1f),
                ) { sessionKind = SessionKind.AGENT }
                DesignChip(
                    text = stringResource(R.string.session_kind_shell),
                    selected = isRemoteShell,
                    modifier = Modifier.weight(1f),
                ) { sessionKind = SessionKind.SHELL }
            }
            if (!isDesktop) {
                Spacer(Modifier.height(8.dp))
                Row(
                    Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(12.dp))
                        .background(p.surfaceAlt)
                        .padding(horizontal = 12.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Icon(
                        imageVector = if (isFiles) Icons.Outlined.FolderCopy else Icons.Outlined.Terminal,
                        contentDescription = null,
                        tint = p.accent,
                        modifier = Modifier.size(16.dp),
                    )
                    Text(
                        text = stringResource(
                            when {
                                isFiles -> R.string.session_kind_files_hint
                                isRemoteShell -> R.string.session_kind_shell_hint
                                else -> R.string.session_kind_agent_hint
                            },
                        ),
                        color = p.textSecondary,
                        fontSize = 12.sp,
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
                    Text(
                        text = stringResource(R.string.settings_use_turn),
                        color = p.textPrimary,
                        fontSize = 13.sp,
                        fontWeight = FontWeight.SemiBold,
                    )
                    Spacer(Modifier.height(2.dp))
                    Text(
                        text = stringResource(R.string.settings_use_turn_hint),
                        color = p.textMuted,
                        fontSize = 12.sp,
                    )
                }
                Spacer(Modifier.size(12.dp))
                Switch(checked = forceTurn, onCheckedChange = onSetForceTurn)
            }
            Spacer(Modifier.height(14.dp))
            Text(
                text = stringResource(R.string.label_unattended_pin),
                color = p.textSecondary,
                fontSize = 12.sp,
                fontWeight = FontWeight.SemiBold,
            )
            Spacer(Modifier.height(6.dp))
            DesignField(
                value = pin,
                onChange = { raw ->
                    pin = raw.filter(Char::isDigit).take(6)
                    pinError = false
                },
                placeholder = stringResource(R.string.helper_unattended_pin),
                hasError = pinError,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.NumberPassword),
            )
            if (pinError) {
                Spacer(Modifier.height(4.dp))
                Text(
                    text = stringResource(R.string.error_pin_length),
                    color = p.danger,
                    fontSize = 12.sp,
                )
            }
            if (canWakeOffline) {
                Spacer(Modifier.height(14.dp))
                if (device.isSelectedMacWireless) {
                    Text(
                        text = stringResource(R.string.wol_wireless_mac_warning),
                        color = p.warning,
                        fontSize = 12.sp,
                    )
                    Spacer(Modifier.height(8.dp))
                }
                if (wolGateways.isNotEmpty()) {
                    Text(
                        text = stringResource(R.string.wol_gateway_picker_label),
                        color = p.textSecondary,
                        fontSize = 12.sp,
                        fontWeight = FontWeight.SemiBold,
                    )
                    Spacer(Modifier.height(6.dp))
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .horizontalScroll(rememberScrollState()),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        DesignChip(
                            text = stringResource(R.string.wol_gateway_auto),
                            selected = selectedRelayId == null,
                            onClick = { selectedRelayId = null },
                        )
                        wolGateways.forEach { gw ->
                            val statusLabel = stringResource(if (gw.online) R.string.device_online else R.string.device_offline)
                            DesignChip(
                                text = "${gw.name} · $statusLabel",
                                selected = selectedRelayId == gw.id,
                                onClick = { selectedRelayId = gw.id },
                            )
                        }
                    }
                    Spacer(Modifier.height(10.dp))
                }
                DesignButton(
                    label = stringResource(R.string.action_wake_pc),
                    variant = DesignButtonVariant.Secondary,
                    icon = Icons.Outlined.Power,
                    modifier = Modifier.fillMaxWidth(),
                    onClick = { onWake(selectedRelayId) },
                )
            }
            Spacer(Modifier.height(14.dp))
            DesignButton(
                label = connectLabel,
                icon = when {
                    isFiles -> Icons.Outlined.FolderCopy
                    !isDesktop -> Icons.Outlined.Terminal
                    else -> Icons.AutoMirrored.Outlined.ArrowForward
                },
                disabled = !device.online,
                modifier = Modifier.fillMaxWidth().height(48.dp),
                onClick = {
                    if (pin.isNotEmpty() && pin.length != 6) {
                        pinError = true
                    } else {
                        onConnect(device, pin.ifEmpty { null }, sessionKind)
                    }
                },
            )
        }
    }
}
