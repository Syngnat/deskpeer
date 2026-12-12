package top.syngnat.deskpeer.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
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
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Switch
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
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.syngnat.deskpeer.AppUiState
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.SessionKind
import top.syngnat.deskpeer.core.session.RemoteCodeFormatter
import top.syngnat.deskpeer.ui.design.components.Field as DesignField
import top.syngnat.deskpeer.ui.design.components.ScreenBackground as DesignScreenBackground
import top.syngnat.deskpeer.ui.design.components.Card as DesignCard
import top.syngnat.deskpeer.ui.design.components.SectionLabel as DesignSectionLabel
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill
import top.syngnat.deskpeer.ui.components.TopBackBar
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton

// GuestCodeScreen implements A03 (Controller-only 12T 3x3 optical code display + native numeric inputs + TURN + Recent Dial History).
@Composable
fun GuestCodeScreen(
    uiState: AppUiState,
    onBack: (() -> Unit)? = null,
    onSetForceTurn: (Boolean) -> Unit = {},
    onClearError: () -> Unit = {},
    onConnect: (String, Int, String, Boolean, String) -> Unit,
    applyBottomInsets: Boolean = true,
) {
    val p = LocalDeskPeerPalette.current
    val keyboardController = LocalSoftwareKeyboardController.current
    val codeFocusRequester = remember { FocusRequester() }
    val pinFocusRequester = remember { FocusRequester() }
    var digits by rememberSaveable { mutableStateOf("") }
    var connectMode by rememberSaveable { mutableIntStateOf(0) } // 0=Manual approval, 1=Unattended (permanent device code + PIN)
    var sessionKind by rememberSaveable { mutableStateOf(SessionKind.DESKTOP) }
    val isDesktop = sessionKind == SessionKind.DESKTOP
    val isFiles = sessionKind == SessionKind.FILES
    val isAgentCli = sessionKind == SessionKind.AGENT
    val isRemoteShell = sessionKind == SessionKind.SHELL
    var unattendedPin by rememberSaveable { mutableStateOf("") }
    var showPin by rememberSaveable { mutableStateOf(false) }
    var permissionMode by rememberSaveable { mutableIntStateOf(0) } // 0=Full, 1=View, 2=Files

    DesignScreenBackground(applyBottomInsets = applyBottomInsets) {
        Column(
            Modifier
                .fillMaxWidth()
                .weight(1f)
                .verticalScroll(rememberScrollState())
                .imePadding()
                .padding(horizontal = 20.dp),
        ) {
            Spacer(Modifier.height(6.dp))
            TopBackBar(title = "", onBack = onBack, trailing = {
                DesignStatusPill(
                    text = stringResource(if (connectMode == 0) R.string.guest_eyebrow else R.string.guest_eyebrow_unattended),
                    tint = p.accent,
                )
            })
            Text(stringResource(R.string.guest_title), color = p.textPrimary, style = MaterialTheme.typography.displayMedium)
            Spacer(Modifier.height(4.dp))
            Text(stringResource(R.string.guest_subtitle), color = p.textSecondary, style = MaterialTheme.typography.bodyMedium)
            Spacer(Modifier.height(16.dp))

            // Mode Switch + 3x3 Segmented 9-digit Optical Display + Native Numeric Inputs
            DesignCard(
                padding = 16.dp,
                fill = p.surfaceAlt,
                borderColor = p.accentBorder,
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth().height(IntrinsicSize.Min),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    ModeChip(stringResource(R.string.guest_mode_manual), connectMode == 0, Modifier.weight(1f).fillMaxHeight()) {
                        connectMode = 0
                        onClearError()
                    }
                    ModeChip(stringResource(R.string.guest_mode_unattended), connectMode == 1, Modifier.weight(1f).fillMaxHeight()) {
                        connectMode = 1
                        onClearError()
                    }
                }
                Spacer(Modifier.height(6.dp))
                Text(
                    stringResource(if (connectMode == 0) R.string.guest_mode_manual_hint else R.string.guest_mode_unattended_hint),
                    color = p.textMuted,
                    style = MaterialTheme.typography.bodyMedium,
                )
                Spacer(Modifier.height(12.dp))
                Row(
                    Modifier
                        .fillMaxWidth()
                        .clickable(enabled = !uiState.busy) { codeFocusRequester.requestFocus() },
                    horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally),
                ) {
                    repeat(3) { group ->
                        Row(
                            modifier = Modifier
                                .weight(1f)
                                .clip(RoundedCornerShape(12.dp))
                                .background(p.surface)
                                .border(1.dp, p.border, RoundedCornerShape(12.dp))
                                .padding(horizontal = 6.dp, vertical = 10.dp),
                            horizontalArrangement = Arrangement.spacedBy(4.dp, Alignment.CenterHorizontally),
                        ) {
                            repeat(3) { pos ->
                                val idx = group * 3 + pos
                                val ch = if (idx < digits.length) digits[idx].toString() else "•"
                                val filled = idx < digits.length
                                Box(
                                    Modifier
                                        .weight(1f)
                                        .height(38.dp)
                                        .clip(RoundedCornerShape(8.dp))
                                        .background(if (filled) p.accentSoft else p.surfaceAlt)
                                        .border(1.dp, if (filled) p.accentBorder else p.border, RoundedCornerShape(8.dp)),
                                    contentAlignment = Alignment.Center,
                                ) {
                                    Text(
                                        text = ch,
                                        color = if (filled) p.accent else p.textMuted,
                                        fontFamily = FontFamily.Monospace,
                                        fontWeight = FontWeight.Bold,
                                        fontSize = 20.sp,
                                    )
                                }
                            }
                        }
                    }
                }
                Spacer(Modifier.height(10.dp))
                DesignField(
                    value = digits,
                    onChange = { raw -> digits = RemoteCodeFormatter.normalize(raw) },
                    label = stringResource(if (connectMode == 0) R.string.label_remote_code else R.string.label_permanent_device_code),
                    disabled = uiState.busy,
                    modifier = Modifier
                        .testTag("remote_code_field")
                        .focusRequester(codeFocusRequester),
                    keyboardOptions = KeyboardOptions(
                        keyboardType = KeyboardType.Number,
                        imeAction = if (connectMode == 1) ImeAction.Next else ImeAction.Done,
                    ),
                    keyboardActions = KeyboardActions(
                        onNext = { pinFocusRequester.requestFocus() },
                        onDone = { keyboardController?.hide() },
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
                    Spacer(Modifier.height(12.dp))
                    Text(
                        stringResource(R.string.guest_pin_hint),
                        color = p.textMuted,
                        style = MaterialTheme.typography.bodyMedium,
                    )
                    Spacer(Modifier.height(6.dp))
                    DesignField(
                        value = unattendedPin,
                        onChange = { raw -> unattendedPin = raw.filter(Char::isDigit).take(6) },
                        label = stringResource(R.string.guest_pin_label),
                        disabled = uiState.busy,
                        modifier = Modifier
                            .testTag("guest_pin_field")
                            .focusRequester(pinFocusRequester),
                        keyboardOptions = KeyboardOptions(
                            keyboardType = KeyboardType.NumberPassword,
                            imeAction = ImeAction.Done,
                        ),
                        keyboardActions = KeyboardActions(
                            onDone = { keyboardController?.hide() },
                        ),
                        visualTransformation = if (showPin) VisualTransformation.None else PasswordVisualTransformation(),
                        trailingIcon = {
                            IconButton(onClick = { showPin = !showPin }) {
                                Icon(
                                    if (showPin) Icons.Outlined.VisibilityOff else Icons.Outlined.Visibility,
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
                // Session Kind Switcher (2x2: Remote Desktop | File Transfer | Agent CLI | Remote Shell)
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Row(
                        modifier = Modifier.fillMaxWidth().height(IntrinsicSize.Min),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        ModeChip(stringResource(R.string.session_kind_desktop), isDesktop, Modifier.weight(1f).fillMaxHeight()) {
                            sessionKind = SessionKind.DESKTOP
                            onClearError()
                        }
                        ModeChip(stringResource(R.string.session_kind_files), isFiles, Modifier.weight(1f).fillMaxHeight()) {
                            sessionKind = SessionKind.FILES
                            onClearError()
                        }
                    }
                    Row(
                        modifier = Modifier.fillMaxWidth().height(IntrinsicSize.Min),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        ModeChip(stringResource(R.string.session_kind_agent), isAgentCli, Modifier.weight(1f).fillMaxHeight()) {
                            sessionKind = SessionKind.AGENT
                            onClearError()
                        }
                        ModeChip(stringResource(R.string.session_kind_shell), isRemoteShell, Modifier.weight(1f).fillMaxHeight()) {
                            sessionKind = SessionKind.SHELL
                            onClearError()
                        }
                    }
                }
                if (!isDesktop) {
                    Spacer(Modifier.height(8.dp))
                    Row(
                        Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(12.dp))
                            .background(p.surface)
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
                } else {
                    Spacer(Modifier.height(10.dp))
                    // Permission Mode Chips
                    Row(
                        modifier = Modifier.fillMaxWidth().height(IntrinsicSize.Min),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        ModeChip(stringResource(R.string.perm_mode_full), permissionMode == 0, Modifier.weight(1f).fillMaxHeight()) { permissionMode = 0 }
                        ModeChip(stringResource(R.string.perm_mode_view), permissionMode == 1, Modifier.weight(1f).fillMaxHeight()) { permissionMode = 1 }
                        ModeChip(stringResource(R.string.perm_mode_files), permissionMode == 2, Modifier.weight(1f).fillMaxHeight()) { permissionMode = 2 }
                    }
                }
                Spacer(Modifier.height(10.dp))
                Row(
                    Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(12.dp))
                        .background(p.surface)
                        .border(1.dp, p.border, RoundedCornerShape(12.dp))
                        .padding(horizontal = 12.dp, vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Column(Modifier.weight(1f)) {
                        Text(stringResource(R.string.settings_use_turn), color = p.textPrimary, style = MaterialTheme.typography.labelLarge)
                        Spacer(Modifier.height(2.dp))
                        Text(stringResource(R.string.settings_use_turn_hint), color = p.textMuted, style = MaterialTheme.typography.labelMedium)
                    }
                    Spacer(Modifier.size(14.dp))
                    Switch(checked = uiState.forceTurn, onCheckedChange = onSetForceTurn)
                }

                Spacer(Modifier.height(14.dp))
                val connectButtonRes = when {
                    isFiles && connectMode == 1 -> R.string.connect_file_transfer_unattended
                    isFiles -> R.string.connect_file_transfer
                    isAgentCli && connectMode == 1 -> R.string.connect_agent_cli_unattended
                    isAgentCli -> R.string.connect_agent_cli
                    isRemoteShell && connectMode == 1 -> R.string.connect_remote_shell_unattended
                    isRemoteShell -> R.string.connect_remote_shell
                    connectMode == 1 -> R.string.button_connect_unattended
                    else -> R.string.button_connect_manual
                }
                DesignButton(
                    modifier = Modifier.testTag("connect_now"),
                    label = stringResource(connectButtonRes),
                    onClick = {
                        keyboardController?.hide()
                        onConnect(digits, permissionMode, if (connectMode == 1) unattendedPin else "", connectMode == 1, sessionKind)
                    },
                    disabled = !(!uiState.busy && digits.length == 9 && (connectMode == 0 || unattendedPin.length == 6)),
                    loading = uiState.busy,
                    icon = when {
                        isFiles -> Icons.Outlined.FolderCopy
                        !isDesktop -> Icons.Outlined.Terminal
                        else -> Icons.AutoMirrored.Outlined.ArrowForward
                    },
                )
            }

            if (uiState.recentGuestCodes.isNotEmpty()) {
                Spacer(Modifier.height(16.dp))
                DesignSectionLabel(stringResource(R.string.recent_codes_title), modifier = Modifier.padding(start = 4.dp, bottom = 8.dp))
                Row(
                    modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    uiState.recentGuestCodes.forEach { code ->
                        Box(
                            Modifier
                                .clip(CircleShape)
                                .background(p.surface)
                                .border(1.dp, p.border, CircleShape)
                                .clickable { digits = code }
                                .padding(horizontal = 13.dp, vertical = 8.dp),
                        ) {
                            Text(
                                RemoteCodeFormatter.format(code),
                                color = p.accent,
                                fontFamily = FontFamily.Monospace,
                                style = MaterialTheme.typography.labelLarge,
                            )
                        }
                    }
                }
            }

            Spacer(Modifier.height(16.dp))
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(p.surface, RoundedCornerShape(14.dp))
                    .border(1.dp, p.border, RoundedCornerShape(14.dp))
                    .padding(horizontal = 14.dp, vertical = 10.dp),
                horizontalArrangement = Arrangement.Center,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Icon(Icons.Outlined.Lock, contentDescription = null, tint = p.textMuted, modifier = Modifier.size(14.dp))
                Spacer(Modifier.size(7.dp))
                Text(
                    stringResource(if (connectMode == 0) R.string.guest_privacy else R.string.guest_privacy_unattended),
                    color = p.textMuted,
                    style = MaterialTheme.typography.bodyMedium,
                    textAlign = TextAlign.Center,
                )
            }
            Spacer(Modifier.height(30.dp))
        }
    }
}

@Composable
private fun ModeChip(text: String, selected: Boolean, modifier: Modifier = Modifier, onClick: () -> Unit) {
    val p = LocalDeskPeerPalette.current
    Box(
        modifier = modifier
            .defaultMinSize(minHeight = 44.dp)
            .clip(CircleShape)
            .background(if (selected) p.accentSoft else p.surface)
            .border(1.dp, if (selected) p.accentBorder else p.border, CircleShape)
            .clickable(onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 10.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = text,
            color = if (selected) p.accent else p.textSecondary,
            style = MaterialTheme.typography.labelMedium,
            textAlign = TextAlign.Center,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}
