package top.syngnat.deskpeer.ui.minimal

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowForward
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.FolderCopy
import androidx.compose.material.icons.outlined.Lock
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material.icons.outlined.VisibilityOff
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.syngnat.deskpeer.AppUiState
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.SessionKind
import top.syngnat.deskpeer.core.session.RemoteCodeFormatter
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.Card as DesignCard
import top.syngnat.deskpeer.ui.design.components.Chip as DesignChip
import top.syngnat.deskpeer.ui.design.components.Field as DesignField
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette

@Composable
fun MinimalAssistScreen(
    uiState: AppUiState,
    onSetForceTurn: (Boolean) -> Unit,
    onClearError: () -> Unit,
    onConnect: (String, Int, String, Boolean, String) -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    var digits by rememberSaveable { mutableStateOf("") }
    var connectMode by rememberSaveable { mutableIntStateOf(0) }
    var sessionKind by rememberSaveable { mutableStateOf(SessionKind.DESKTOP) }
    var unattendedPin by rememberSaveable { mutableStateOf("") }
    var showPin by rememberSaveable { mutableStateOf(false) }
    var permissionMode by rememberSaveable { mutableIntStateOf(0) }
    val isDesktop = sessionKind == SessionKind.DESKTOP
    val isFiles = sessionKind == SessionKind.FILES
    val isAgentCli = sessionKind == SessionKind.AGENT
    val isRemoteShell = sessionKind == SessionKind.SHELL
    val canConnect = !uiState.busy && digits.length == 9 &&
        (connectMode == 0 || unattendedPin.length == 6)
    val connectLabel = when {
        isFiles && connectMode == 1 -> stringResource(R.string.connect_file_transfer_unattended)
        isFiles -> stringResource(R.string.connect_file_transfer)
        isAgentCli && connectMode == 1 -> stringResource(R.string.connect_agent_cli_unattended)
        isAgentCli -> stringResource(R.string.connect_agent_cli)
        isRemoteShell && connectMode == 1 -> stringResource(R.string.connect_remote_shell_unattended)
        isRemoteShell -> stringResource(R.string.connect_remote_shell)
        connectMode == 1 -> stringResource(R.string.button_connect_unattended)
        else -> stringResource(R.string.button_connect_manual)
    }

    Column(
        Modifier
            .fillMaxSize()
            .background(p.bg)
            .windowInsetsPadding(WindowInsets.statusBars.only(WindowInsetsSides.Top))
            .verticalScroll(rememberScrollState())
            .imePadding()
            .padding(horizontal = 20.dp),
    ) {
        Spacer(Modifier.height(10.dp))
        Text(
            text = stringResource(R.string.minimal_assist_title),
            color = p.textPrimary,
            fontSize = 26.sp,
            fontWeight = FontWeight.Bold,
        )
        Spacer(Modifier.height(4.dp))
        Text(
            text = stringResource(R.string.minimal_assist_subtitle),
            color = p.textMuted,
            fontSize = 12.sp,
            lineHeight = 19.sp,
        )
        Spacer(Modifier.height(16.dp))

        DesignCard(modifier = Modifier.fillMaxWidth(), padding = 18.dp) {
            Text(
                text = stringResource(R.string.minimal_partner_title),
                color = p.textPrimary,
                fontSize = 18.sp,
                fontWeight = FontWeight.Bold,
            )
            Spacer(Modifier.height(6.dp))
            Text(
                text = stringResource(R.string.minimal_partner_body),
                color = p.textSecondary,
                fontSize = 12.sp,
                lineHeight = 18.sp,
            )
            Spacer(Modifier.height(14.dp))
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                DesignChip(
                    text = stringResource(R.string.guest_mode_manual),
                    selected = connectMode == 0,
                    modifier = Modifier.weight(1f),
                ) {
                    connectMode = 0
                    onClearError()
                }
                DesignChip(
                    text = stringResource(R.string.guest_mode_unattended),
                    selected = connectMode == 1,
                    modifier = Modifier.weight(1f),
                ) {
                    connectMode = 1
                    onClearError()
                }
            }
            Spacer(Modifier.height(12.dp))
            Text(
                text = stringResource(R.string.minimal_partner_label),
                color = p.textSecondary,
                fontSize = 12.sp,
                fontWeight = FontWeight.SemiBold,
            )
            Spacer(Modifier.height(6.dp))
            DesignField(
                value = digits,
                onChange = { raw -> digits = RemoteCodeFormatter.normalize(raw) },
                placeholder = "000 000 000",
                disabled = uiState.busy,
                keyboardOptions = KeyboardOptions(
                    keyboardType = KeyboardType.Number,
                    imeAction = if (connectMode == 1) ImeAction.Next else ImeAction.Done,
                ),
                trailingIcon = if (digits.isNotEmpty()) {
                    {
                        IconButton(onClick = { digits = "" }, enabled = !uiState.busy) {
                            Icon(
                                Icons.Outlined.Close,
                                contentDescription = stringResource(R.string.keypad_clear),
                                tint = p.textMuted,
                            )
                        }
                    }
                } else {
                    null
                },
            )
            if (connectMode == 1) {
                Spacer(Modifier.height(10.dp))
                Text(
                    text = stringResource(R.string.guest_pin_hint),
                    color = p.textMuted,
                    fontSize = 12.sp,
                )
                Spacer(Modifier.height(6.dp))
                DesignField(
                    value = unattendedPin,
                    onChange = { raw -> unattendedPin = raw.filter(Char::isDigit).take(6) },
                    placeholder = stringResource(R.string.guest_pin_label),
                    disabled = uiState.busy,
                    keyboardOptions = KeyboardOptions(
                        keyboardType = KeyboardType.NumberPassword,
                        imeAction = ImeAction.Done,
                    ),
                    visualTransformation = if (showPin) {
                        VisualTransformation.None
                    } else {
                        PasswordVisualTransformation()
                    },
                    trailingIcon = {
                        IconButton(onClick = { showPin = !showPin }) {
                            Icon(
                                imageVector = if (showPin) Icons.Outlined.VisibilityOff else Icons.Outlined.Visibility,
                                contentDescription = stringResource(
                                    if (showPin) R.string.accessibility_hide_pin else R.string.accessibility_show_pin,
                                ),
                                tint = p.textMuted,
                            )
                        }
                    },
                )
            }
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
                ) {
                    sessionKind = SessionKind.DESKTOP
                    onClearError()
                }
                DesignChip(
                    text = stringResource(R.string.session_kind_files),
                    selected = isFiles,
                    modifier = Modifier.weight(1f),
                ) {
                    sessionKind = SessionKind.FILES
                    onClearError()
                }
            }
            Spacer(Modifier.height(8.dp))
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                DesignChip(
                    text = stringResource(R.string.session_kind_agent),
                    selected = isAgentCli,
                    modifier = Modifier.weight(1f),
                ) {
                    sessionKind = SessionKind.AGENT
                    onClearError()
                }
                DesignChip(
                    text = stringResource(R.string.session_kind_shell),
                    selected = isRemoteShell,
                    modifier = Modifier.weight(1f),
                ) {
                    sessionKind = SessionKind.SHELL
                    onClearError()
                }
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
            } else {
                Spacer(Modifier.height(10.dp))
                Row(
                    Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    DesignChip(
                        text = stringResource(R.string.perm_mode_full),
                        selected = permissionMode == 0,
                    ) { permissionMode = 0 }
                    DesignChip(
                        text = stringResource(R.string.perm_mode_view),
                        selected = permissionMode == 1,
                    ) { permissionMode = 1 }
                    DesignChip(
                        text = stringResource(R.string.perm_mode_files),
                        selected = permissionMode == 2,
                    ) { permissionMode = 2 }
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
                Switch(checked = uiState.forceTurn, onCheckedChange = onSetForceTurn)
            }
            Spacer(Modifier.height(14.dp))
            DesignButton(
                label = connectLabel,
                icon = when {
                    isFiles -> Icons.Outlined.FolderCopy
                    !isDesktop -> Icons.Outlined.Terminal
                    else -> Icons.AutoMirrored.Outlined.ArrowForward
                },
                disabled = !canConnect,
                loading = uiState.busy,
                modifier = Modifier.fillMaxWidth().height(48.dp),
                onClick = {
                    onConnect(
                        digits,
                        permissionMode,
                        if (connectMode == 1) unattendedPin else "",
                        connectMode == 1,
                        sessionKind,
                    )
                },
            )
        }

        MinimalRecentCodesSection(codes = uiState.recentGuestCodes) { code ->
            digits = RemoteCodeFormatter.normalize(code)
        }

        Spacer(Modifier.height(16.dp))
        MinimalAssistPrivacyFooter(unattended = connectMode == 1)
        Spacer(Modifier.height(30.dp))
    }
}
