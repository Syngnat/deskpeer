package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.Device
import top.syngnat.deskpeer.core.model.SessionKind
import top.syngnat.deskpeer.core.session.RemoteCodeFormatter
import top.syngnat.deskpeer.ui.design.components.Card as DesignCard
import top.syngnat.deskpeer.ui.design.components.Field as DesignField
import top.syngnat.deskpeer.ui.design.components.ToggleRow as DesignToggleRow
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant
import top.syngnat.deskpeer.ui.design.components.Chip as DesignChip
import top.syngnat.deskpeer.ui.design.components.Segmented as DesignSegmented
import top.syngnat.deskpeer.ui.design.components.SegmentItem

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun N4ConnectionPrepSheet(
    device: Device,
    wolGateways: List<Device> = emptyList(),
    latestHostVersion: String = "",
    updateBusy: Boolean = false,
    forceTurn: Boolean,
    defaultPointerMode: String,
    onSetForceTurn: (Boolean) -> Unit,
    onSetDefaultPointerMode: (String) -> Unit,
    onDismiss: () -> Unit,
    onWake: (String?) -> Unit = {},
    onTriggerUpdate: () -> Unit = {},
    onConnect: (pin: String?, sessionKind: String) -> Unit,
) {
    val n4 = LocalN4Palette.current
    var pin by rememberSaveable(device.id) { mutableStateOf("") }
    var pinError by remember { mutableStateOf(false) }
    var sessionKind by rememberSaveable(device.id) { mutableStateOf(SessionKind.DESKTOP) }
    var selectedRelayId by rememberSaveable(device.id) { mutableStateOf<String?>(null) }
    val isDesktop = sessionKind == SessionKind.DESKTOP
    val isFiles = sessionKind == SessionKind.FILES
    val isAgentCli = sessionKind == SessionKind.AGENT
    val isRemoteShell = sessionKind == SessionKind.SHELL

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = n4.heroStart,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = N4TokensGen.SpaceS5, vertical = N4TokensGen.SpaceS3),
            verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS3),
        ) {
            Text(
                text = if (device.isWoLRelay) device.name else stringResource(R.string.connection_sheet_title, device.name),
                color = n4.textPrimary,
                fontSize = N4TokensGen.TextLg,
                fontWeight = FontWeight.Bold,
            )
            if (device.isWoLRelay) {
                val verPart = device.appVersion.takeIf { it.isNotBlank() }?.let { " · v$it" }.orEmpty()
                val statusLabel = stringResource(if (device.online) R.string.device_online else R.string.device_offline)
                Text(
                    text = "${device.platform.uppercase()}$verPart · $statusLabel",
                    color = n4.textMuted,
                    fontSize = N4TokensGen.TextXs,
                    fontFamily = FontFamily.Monospace,
                )
                Text(
                    text = stringResource(R.string.wol_gateway_notice),
                    color = n4.textSecondary,
                    fontSize = N4TokensGen.TextSm,
                )
                N4ConnectionSheetRemoteUpdateCard(
                    device = device,
                    latestHostVersion = latestHostVersion,
                    busy = updateBusy,
                    onTriggerUpdate = onTriggerUpdate,
                )
                Spacer(Modifier.height(N4TokensGen.SpaceS5))
                return@Column
            }
            if (device.deviceCode.isNotBlank()) {
                Text(
                    text = stringResource(R.string.device_code_label, RemoteCodeFormatter.format(device.deviceCode)),
                    color = n4.textSecondary,
                    fontSize = N4TokensGen.TextSm,
                    fontFamily = FontFamily.Monospace,
                )
            }
            N4ConnectionSheetRemoteUpdateCard(
                device = device,
                latestHostVersion = latestHostVersion,
                busy = updateBusy,
                onTriggerUpdate = onTriggerUpdate,
            )

            if (!device.online && device.macAddress.isNotBlank()) {
                DesignCard(padding = N4TokensGen.SpaceS4, gap = 0.dp) {
                    Column(
                        modifier = Modifier.fillMaxWidth(),
                        verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
                    ) {
                        Text(
                            text = stringResource(R.string.wol_offline_wake_hint),
                            color = n4.textSecondary,
                            fontSize = N4TokensGen.TextSm,
                        )
                        Text(
                            text = "MAC · ${device.macAddress}",
                            color = n4.textMuted,
                            fontSize = N4TokensGen.TextXs,
                            fontFamily = FontFamily.Monospace,
                        )
                        if (device.isSelectedMacWireless) {
                            Text(
                                text = stringResource(R.string.wol_wireless_mac_warning),
                                color = n4.warning,
                                fontSize = N4TokensGen.TextXs,
                            )
                        }
                    }
                }
                if (wolGateways.isNotEmpty()) {
                    Text(
                        text = stringResource(R.string.wol_gateway_picker_label),
                        color = n4.textSecondary,
                        fontSize = N4TokensGen.TextXs,
                        fontWeight = FontWeight.SemiBold,
                    )
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .horizontalScroll(rememberScrollState()),
                        horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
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
                }
                DesignButton(
                    label = stringResource(R.string.action_wake_pc),
                    onClick = { onWake(selectedRelayId) },
                    disabled = false,
                    variant = DesignButtonVariant.Primary,
                )
                Spacer(Modifier.height(N4TokensGen.SpaceS4))
                return@Column
            }

            Text(
                text = stringResource(R.string.session_kind_label),
                color = n4.textSecondary,
                fontSize = N4TokensGen.TextXs,
                fontWeight = FontWeight.SemiBold,
            )
            N4SessionKindGrid(
                selectedKind = sessionKind,
                onSelect = { sessionKind = it },
            )

            AnimatedVisibility(
                visible = !isDesktop,
                enter = fadeIn() + expandVertically(),
                exit = fadeOut() + shrinkVertically(),
            ) {
                N4SessionKindHintBanner(sessionKind = sessionKind)
            }

            DesignField(
                value = pin,
                onChange = { next ->
                    pin = next.filter(Char::isDigit).take(6)
                    pinError = false
                },
                label = stringResource(R.string.label_unattended_pin),
                placeholder = stringResource(R.string.helper_unattended_pin),
                hasError = pinError,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.NumberPassword),
            )
            if (pinError) {
                Text(stringResource(R.string.error_pin_length), color = n4.danger, fontSize = N4TokensGen.TextXs)
            }

            AnimatedVisibility(
                visible = isDesktop,
                enter = fadeIn() + expandVertically(),
                exit = fadeOut() + shrinkVertically(),
            ) {
                Column(verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2)) {
                    Text(
                        text = stringResource(R.string.settings_default_pointer_mode),
                        color = n4.textSecondary,
                        fontSize = N4TokensGen.TextXs,
                        fontWeight = FontWeight.SemiBold,
                    )
                    DesignSegmented(
                        items = listOf(
                            SegmentItem(label = stringResource(R.string.control_mode_virtual_mouse)),
                            SegmentItem(label = stringResource(R.string.control_mode_direct)),
                        ),
                        selectedIndex = if (defaultPointerMode == "virtual_mouse") 0 else 1,
                        onSelect = { idx -> onSetDefaultPointerMode(if (idx == 0) "virtual_mouse" else "direct_touch") },
                    )
                }
            }

            DesignToggleRow(
                title = stringResource(R.string.settings_use_turn),
                subtitle = stringResource(R.string.settings_use_turn_hint),
                checked = forceTurn,
                onCheckedChange = onSetForceTurn,
            )

            val buttonRes = when {
                isFiles && pin.isNotEmpty() -> R.string.connect_file_transfer_unattended
                isFiles -> R.string.connect_file_transfer
                isAgentCli && pin.isNotEmpty() -> R.string.connect_agent_cli_unattended
                isAgentCli -> R.string.connect_agent_cli
                isRemoteShell && pin.isNotEmpty() -> R.string.connect_remote_shell_unattended
                isRemoteShell -> R.string.connect_remote_shell
                pin.isNotEmpty() -> R.string.connect_unattended
                else -> R.string.connect_direct
            }
            DesignButton(
                label = stringResource(buttonRes),
                onClick = {
                    if (pin.isNotEmpty() && pin.length != 6) {
                        pinError = true
                    } else {
                        onConnect(pin.ifEmpty { null }, sessionKind)
                    }
                },
                disabled = !(device.online),
                icon = sessionKindSubmitIcon(sessionKind),
                variant = DesignButtonVariant.Primary,
            )
            Spacer(Modifier.height(N4TokensGen.SpaceS4))
        }
    }
}
