package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateContentSize
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.ContentPaste
import androidx.compose.material.icons.outlined.Lock
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material.icons.outlined.VisibilityOff
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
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
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.AppUiState
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.SessionKind
import top.syngnat.deskpeer.core.session.RemoteCodeFormatter
import top.syngnat.deskpeer.ui.design.components.Card as DesignCard
import top.syngnat.deskpeer.ui.design.components.CardVariant as DesignCardVariant
import top.syngnat.deskpeer.ui.design.components.ScreenBackground as DesignScreenBackground
import top.syngnat.deskpeer.ui.design.components.Field as DesignField
import top.syngnat.deskpeer.ui.design.components.ToggleSwitch as DesignToggleSwitch
import top.syngnat.deskpeer.ui.n4.motion.N4Motion
import top.syngnat.deskpeer.ui.n4.motion.rememberN4ReducedMotion
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant
import top.syngnat.deskpeer.ui.design.components.SectionLabel as DesignSectionLabel
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill
import top.syngnat.deskpeer.ui.design.components.Segmented as DesignSegmented
import top.syngnat.deskpeer.ui.design.components.SegmentItem

/**
 * M01-3: Native OS numeric keyboard input + 3x3 ceramic code slots + 1-tap Paste/Clear +
 * real Permission Preset chips (Full / View / Files) + Manual TURN toggle + recent dials.
 */
@Composable
fun N4GuestCodeScreen(
    uiState: AppUiState,
    onSetForceTurn: (Boolean) -> Unit,
    onClearError: () -> Unit,
    onConnect: (code: String, permissionMode: Int, pin: String, unattendedMode: Boolean, sessionKind: String) -> Unit,
    applyBottomInsets: Boolean = false,
) {
    val n4 = LocalN4Palette.current
    val reduced = rememberN4ReducedMotion()
    val clipboard = LocalClipboardManager.current
    val keyboard = LocalSoftwareKeyboardController.current
    var digits by rememberSaveable { mutableStateOf("") }
    var connectMode by rememberSaveable { mutableIntStateOf(0) } // 0=Manual, 1=Unattended
    var sessionKind by rememberSaveable { mutableStateOf(SessionKind.DESKTOP) }
    val isDesktop = sessionKind == SessionKind.DESKTOP
    val isFiles = sessionKind == SessionKind.FILES
    val isAgentCli = sessionKind == SessionKind.AGENT
    val isRemoteShell = sessionKind == SessionKind.SHELL
    var unattendedPin by rememberSaveable { mutableStateOf("") }
    var showPin by rememberSaveable { mutableStateOf(false) }
    var permissionMode by rememberSaveable { mutableIntStateOf(0) } // 0=Full, 1=View, 2=Files

    val canSubmit = digits.length == 9 && (connectMode == 0 || unattendedPin.length == 6) && !uiState.busy

    DesignScreenBackground(applyBottomInsets = applyBottomInsets) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .weight(1f)
                .verticalScroll(rememberScrollState())
                .imePadding()
                .padding(horizontal = N4TokensGen.SpaceS4, vertical = N4TokensGen.SpaceS3),
            verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS3),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = stringResource(R.string.guest_title),
                    color = n4.textPrimary,
                    fontSize = N4TokensGen.TextLg,
                    fontWeight = FontWeight.Bold,
                )
                DesignStatusPill(
                    text = stringResource(if (connectMode == 0) R.string.guest_eyebrow else R.string.guest_eyebrow_unattended),
                    foregroundColor = n4.textPrimary,
                    backgroundColor = n4.keycapStart,
                    dot = false,
                )
            }
            Text(
                text = stringResource(if (connectMode == 0) R.string.guest_mode_manual_hint else R.string.guest_mode_unattended_hint),
                color = n4.textSecondary,
                fontSize = N4TokensGen.TextSm,
            )

            DesignCard(
                variant = DesignCardVariant.Hero,
                padding = N4TokensGen.SpaceS4,
                gap = 0.dp,
                contentModifier = Modifier.animateContentSize(N4Motion.softSpring(reduced)),
            ) {
                DesignSegmented(
                    items = listOf(
                        SegmentItem(label = stringResource(R.string.guest_mode_manual)),
                        SegmentItem(label = stringResource(R.string.guest_mode_unattended)),
                    ),
                    selectedIndex = connectMode,
                    onSelect = {
                        connectMode = it
                        onClearError()
                    },
                )
                Spacer(Modifier.height(N4TokensGen.SpaceS3))

                // 3x3 ceramic code display slots
                N4CodeSlotRow(digits = digits)
                Spacer(Modifier.height(N4TokensGen.SpaceS3))

                DesignField(
                    value = digits,
                    onChange = { raw ->
                        digits = raw.filter(Char::isDigit).take(9)
                        onClearError()
                    },
                    label = stringResource(if (connectMode == 0) R.string.label_remote_code else R.string.label_permanent_device_code),
                    placeholder = stringResource(R.string.remote_code_placeholder),
                    keyboardOptions = KeyboardOptions(
                        keyboardType = KeyboardType.Number,
                        imeAction = if (connectMode == 0) ImeAction.Done else ImeAction.Next,
                    ),
                    keyboardActions = KeyboardActions(onDone = {
                        if (canSubmit) {
                            keyboard?.hide()
                            onConnect(digits, permissionMode, if (connectMode == 1) unattendedPin else "", connectMode == 1, sessionKind)
                        }
                    }),
                    modifier = Modifier.testTag("guest_code_input"),
                )
                Spacer(Modifier.height(N4TokensGen.SpaceS2))

                // 1-tap Paste / Clear row
                Row(horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2)) {
                    DesignButton(
                        label = stringResource(R.string.action_paste),
                        onClick = {
                            val pasted = clipboard.getText()?.text.orEmpty().filter(Char::isDigit).take(9)
                            if (pasted.isNotEmpty()) {
                                digits = pasted
                                onClearError()
                            }
                        },
                        modifier = Modifier.weight(1f),
                        icon = Icons.Outlined.ContentPaste,
                        variant = DesignButtonVariant.Secondary,
                    )
                    DesignButton(
                        label = stringResource(R.string.keypad_clear),
                        onClick = {
                            digits = ""
                            unattendedPin = ""
                            onClearError()
                        },
                        modifier = Modifier.weight(1f),
                        disabled = !(digits.isNotEmpty() || unattendedPin.isNotEmpty()),
                        icon = Icons.Outlined.Close,
                        variant = DesignButtonVariant.Secondary,
                    )
                }

                AnimatedVisibility(
                    visible = connectMode == 1,
                    enter = expandVertically(N4Motion.softSpring(reduced)) + fadeIn(N4Motion.feedbackTween(reduced)),
                    exit = shrinkVertically(N4Motion.softSpring(reduced)) + fadeOut(N4Motion.feedbackTween(reduced)),
                ) {
                    Column {
                        Spacer(Modifier.height(N4TokensGen.SpaceS3))
                        DesignField(
                            value = unattendedPin,
                            onChange = { raw ->
                                unattendedPin = raw.filter(Char::isDigit).take(6)
                                onClearError()
                            },
                            label = stringResource(R.string.guest_pin_label),
                            placeholder = stringResource(R.string.helper_unattended_pin),
                            visualTransformation = if (showPin) VisualTransformation.None else PasswordVisualTransformation(),
                            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.NumberPassword, imeAction = ImeAction.Done),
                            keyboardActions = KeyboardActions(onDone = {
                                if (canSubmit) {
                                    keyboard?.hide()
                                    onConnect(digits, permissionMode, if (connectMode == 1) unattendedPin else "", connectMode == 1, sessionKind)
                                }
                            }),
                            trailingIcon = {
                                IconButton(onClick = { showPin = !showPin }) {
                                    Icon(
                                        if (showPin) Icons.Outlined.VisibilityOff else Icons.Outlined.Visibility,
                                        contentDescription = null,
                                        tint = n4.textMuted,
                                    )
                                }
                            },
                            modifier = Modifier.testTag("guest_pin_input"),
                        )
                    }
                }

                Spacer(Modifier.height(N4TokensGen.SpaceS3))
                N4SessionKindGrid(
                    selectedKind = sessionKind,
                    onSelect = {
                        sessionKind = it
                        onClearError()
                    },
                )

                AnimatedVisibility(
                    visible = !isDesktop,
                    enter = expandVertically(N4Motion.softSpring(reduced)) + fadeIn(N4Motion.feedbackTween(reduced)),
                    exit = shrinkVertically(N4Motion.softSpring(reduced)) + fadeOut(N4Motion.feedbackTween(reduced)),
                ) {
                    Column {
                        Spacer(Modifier.height(N4TokensGen.SpaceS2))
                        N4SessionKindHintBanner(sessionKind = sessionKind)
                    }
                }

                AnimatedVisibility(
                    visible = isDesktop,
                    enter = expandVertically(N4Motion.softSpring(reduced)) + fadeIn(N4Motion.feedbackTween(reduced)),
                    exit = shrinkVertically(N4Motion.softSpring(reduced)) + fadeOut(N4Motion.feedbackTween(reduced)),
                ) {
                    Column {
                        Spacer(Modifier.height(N4TokensGen.SpaceS3))
                        DesignSegmented(
                            items = listOf(
                                SegmentItem(label = stringResource(R.string.perm_mode_full)),
                                SegmentItem(label = stringResource(R.string.perm_mode_view)),
                                SegmentItem(label = stringResource(R.string.perm_mode_files)),
                            ),
                            selectedIndex = permissionMode,
                            onSelect = { permissionMode = it },
                        )
                    }
                }

                Spacer(Modifier.height(N4TokensGen.SpaceS3))
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    Text(
                        text = stringResource(R.string.settings_use_turn),
                        color = n4.textPrimary,
                        fontSize = N4TokensGen.TextBase,
                        fontWeight = FontWeight.Medium,
                    )
                    DesignToggleSwitch(checked = uiState.forceTurn, onCheckedChange = onSetForceTurn)
                }

                Spacer(Modifier.height(N4TokensGen.SpaceS3))
                val submitLabel = when {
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
                    label = stringResource(submitLabel),
                    onClick = {
                        keyboard?.hide()
                        onConnect(digits, permissionMode, if (connectMode == 1) unattendedPin else "", connectMode == 1, sessionKind)
                    },
                    disabled = !(canSubmit),
                    loading = uiState.busy,
                    icon = sessionKindSubmitIcon(sessionKind),
                    variant = DesignButtonVariant.Primary,
                )
            }

            if (uiState.recentGuestCodes.isNotEmpty()) {
                DesignCard(padding = N4TokensGen.SpaceS4, gap = 0.dp) {
                    DesignSectionLabel(
                        text = stringResource(R.string.recent_codes_title),
                    )
                    Row(
                        modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                        horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
                    ) {
                        val chipShape = RoundedCornerShape(N4TokensGen.RadiusSm)
                        uiState.recentGuestCodes.forEach { recent ->
                            Box(
                                modifier = Modifier
                                    .clip(chipShape)
                                    .background(n4.keycapBrush(), chipShape)
                                    .border(BorderStroke(n4.rimWidth, n4.chamferBrush(n4.chamferKeycap)), chipShape)
                                    .clickable { digits = recent.filter(Char::isDigit).take(9) }
                                    .padding(horizontal = N4TokensGen.SpaceS3, vertical = N4TokensGen.SpaceS2),
                            ) {
                                Text(
                                    text = RemoteCodeFormatter.format(recent),
                                    color = n4.textPrimary,
                                    fontSize = N4TokensGen.TextSm,
                                    fontFamily = FontFamily.Monospace,
                                    fontWeight = FontWeight.SemiBold,
                                )
                            }
                        }
                    }
                }
            }

            Row(
                modifier = Modifier.fillMaxWidth().padding(horizontal = N4TokensGen.SpaceS1),
                verticalAlignment = Alignment.Top,
                horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
            ) {
                Icon(Icons.Outlined.Lock, contentDescription = null, tint = n4.textMuted, modifier = Modifier.size(16.dp))
                Text(
                    text = stringResource(if (connectMode == 0) R.string.guest_privacy else R.string.guest_privacy_unattended),
                    color = n4.textMuted,
                    fontSize = N4TokensGen.TextXs,
                )
            }
        }
    }
}
