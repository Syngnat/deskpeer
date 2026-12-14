package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Logout
import androidx.compose.material.icons.outlined.QrCodeScanner
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.AppUiState
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.AccountPreferences
import top.syngnat.deskpeer.core.model.CustomIceRequest
import top.syngnat.deskpeer.core.net.ApiClient
import top.syngnat.deskpeer.core.session.DecoderMode
import top.syngnat.deskpeer.core.update.UpdateProxyConfig
import top.syngnat.deskpeer.core.update.UpdateSourceMode
import top.syngnat.deskpeer.core.update.UpdateUiState
import top.syngnat.deskpeer.ui.components.QrScannerDialog
import top.syngnat.deskpeer.ui.design.components.Card as DesignCard
import top.syngnat.deskpeer.ui.design.components.CardVariant as DesignCardVariant
import top.syngnat.deskpeer.ui.design.components.ScreenBackground as DesignScreenBackground
import top.syngnat.deskpeer.ui.design.components.Slider as DesignSlider
import top.syngnat.deskpeer.ui.design.components.Field as DesignField
import top.syngnat.deskpeer.ui.design.components.ToggleRow as DesignToggleRow
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant
import top.syngnat.deskpeer.ui.design.components.SectionLabel as DesignSectionLabel
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill
import top.syngnat.deskpeer.ui.design.components.Segmented as DesignSegmented
import top.syngnat.deskpeer.ui.design.components.SegmentItem

/** N4 Ceramic Light/Dark Settings screen: theme/language sync, touch/decoder, QR login, server, updater, password. */
@Composable
fun N4SettingsScreen(
    uiState: AppUiState,
    updateState: UpdateUiState,
    onSaveServer: (String) -> Unit,
    onSetForceTurn: (Boolean) -> Unit,
    onSetDecoderMode: (DecoderMode) -> Unit,
    onSetDefaultPointerMode: (String) -> Unit,
    onSelectTurnNode: (String) -> Unit = {},
    onRefreshTurnNodes: () -> Unit = {},
    onSaveCustomIce: (CustomIceRequest) -> Unit = {},
    onResetCustomIce: () -> Unit = {},
    onSaveUpdateProxy: (UpdateProxyConfig) -> Unit = {},
    onTestUpdateProxy: (UpdateProxyConfig) -> Unit = {},
    onResetUpdateProxy: () -> Unit = {},
    onSetUpdateSourceMode: (UpdateSourceMode) -> Unit = {},
    onProbeUpdateSources: (Boolean) -> Unit = {},
    onUpdatePreferences: (AccountPreferences) -> Unit,
    onUpdateTouchSettings: (Float, Boolean, Boolean) -> Unit,
    onApproveQrLogin: (String, (Boolean) -> Unit) -> Unit,
    onPingServer: () -> Unit,
    onSignIn: () -> Unit,
    onSignOut: () -> Unit,
    onChangePassword: () -> Unit = {},
    onCheckUpdate: () -> Unit,
    onDownloadUpdate: () -> Unit,
    onDownloadAndInstallUpdate: () -> Unit,
    onCancelUpdateDownload: () -> Unit,
    onOpenUpdateDialog: () -> Unit,
    onDismissUpdateDialog: () -> Unit,
    onInstallUpdate: () -> Unit,
    onOpenUpdateInstallSettings: () -> Unit,
    onOpenUpdateReleases: () -> Unit = {},
    applyBottomInsets: Boolean = false,
) {
    val n4 = LocalN4Palette.current
    val prefs = uiState.accountPreferences
    var server by rememberSaveable(uiState.serverUrl) { mutableStateOf(ApiClient.editableServerUrl(uiState.serverUrl)) }
    var qrInput by rememberSaveable { mutableStateOf("") }
    var showQrScanner by rememberSaveable { mutableStateOf(false) }

    if (showQrScanner) {
        QrScannerDialog(
            onScanned = { scanned ->
                showQrScanner = false
                qrInput = scanned
                onApproveQrLogin(scanned) { ok -> if (ok) qrInput = "" }
            },
            onDismiss = { showQrScanner = false },
        )
    }
    val availableUpdate = updateState.available
    if (updateState.showDialog && availableUpdate != null) {
        N4UpdateDialog(
            state = updateState,
            available = availableUpdate,
            onDismiss = onDismissUpdateDialog,
            onDownloadAndInstall = onDownloadAndInstallUpdate,
            onCancelDownload = onCancelUpdateDownload,
            onInstall = onInstallUpdate,
            onOpenInstallSettings = onOpenUpdateInstallSettings,
            onOpenReleases = onOpenUpdateReleases,
        )
    }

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
            Text(
                text = stringResource(R.string.settings_title),
                color = n4.textPrimary,
                fontSize = N4TokensGen.TextLg,
                fontWeight = FontWeight.Bold,
            )

            // 1. Account Card
            DesignCard(
                variant = DesignCardVariant.Hero,
                padding = N4TokensGen.SpaceS4,
                gap = 0.dp,
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    Column(modifier = Modifier.weight(1f)) {
                        Text(
                            text = uiState.user?.email ?: stringResource(R.string.settings_not_signed_in),
                            color = n4.textPrimary,
                            fontSize = N4TokensGen.TextBase,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        Text(
                            text = stringResource(R.string.settings_version, updateState.currentVersion),
                            color = n4.textMuted,
                            fontSize = N4TokensGen.TextXs,
                        )
                    }
                    DesignStatusPill(
                        text = stringResource(if (uiState.loggedIn) R.string.settings_signed_in else R.string.settings_role_guest),
                        foregroundColor = if (uiState.loggedIn) n4.success else n4.textMuted,
                        backgroundColor = if (uiState.loggedIn) n4.successSoft else n4.grooveStart,
                        dot = false,
                    )
                }
                if (!uiState.loggedIn) {
                    Spacer(Modifier.height(N4TokensGen.SpaceS3))
                    DesignButton(label = stringResource(R.string.settings_sign_in_cta), onClick = onSignIn, variant = DesignButtonVariant.Primary)
                } else {
                    Spacer(Modifier.height(N4TokensGen.SpaceS3))
                    DesignButton(label = stringResource(R.string.change_password_title), onClick = onChangePassword, variant = DesignButtonVariant.Secondary)
                }
            }

            // 2. Theme & Color Mode Sync Card
            DesignCard(padding = N4TokensGen.SpaceS4, gap = 0.dp) {
                DesignSectionLabel(
                    text = stringResource(R.string.settings_theme_sync_title),
                )
                val presetKeys = listOf("n4", "12t", "minimal")
                val presetIndex = presetKeys.indexOf(prefs.themePreset.lowercase()).let { if (it >= 0) it else 1 }
                DesignSegmented(
                    items = listOf(
                        SegmentItem(label = stringResource(R.string.settings_preset_n4)),
                        SegmentItem(label = stringResource(R.string.settings_preset_12t)),
                        SegmentItem(label = stringResource(R.string.settings_preset_minimal)),
                    ),
                    selectedIndex = presetIndex,
                    onSelect = { idx -> onUpdatePreferences(prefs.copy(themePreset = presetKeys[idx])) },
                )
                Spacer(Modifier.height(N4TokensGen.SpaceS2))
                val modeKeys = listOf("light", "dark", "system")
                DesignSegmented(
                    items = listOf(
                        SegmentItem(label = stringResource(R.string.settings_color_light)),
                        SegmentItem(label = stringResource(R.string.settings_color_dark)),
                        SegmentItem(label = stringResource(R.string.settings_color_system)),
                    ),
                    selectedIndex = modeKeys.indexOf(prefs.colorMode.lowercase()).coerceAtLeast(0),
                    onSelect = { idx -> onUpdatePreferences(prefs.copy(colorMode = modeKeys[idx])) },
                )
            }

            N4LanguageSection(
                language = prefs.language,
                onSelect = { tag -> onUpdatePreferences(prefs.copy(language = tag)) },
            )

            // 3. Pointer, Video Codec & Connection Card
            DesignCard(padding = N4TokensGen.SpaceS4, gap = 0.dp) {
                DesignSectionLabel(
                    text = stringResource(R.string.settings_touch_title),
                )
                Text(
                    text = stringResource(R.string.settings_default_pointer_mode),
                    color = n4.textSecondary,
                    fontSize = N4TokensGen.TextXs,
                    fontWeight = FontWeight.SemiBold,
                )
                Spacer(Modifier.height(N4TokensGen.SpaceS1))
                DesignSegmented(
                    items = listOf(
                        SegmentItem(label = stringResource(R.string.control_mode_virtual_mouse)),
                        SegmentItem(label = stringResource(R.string.control_mode_direct)),
                    ),
                    selectedIndex = if (uiState.defaultPointerMode == "virtual_mouse") 0 else 1,
                    onSelect = { idx -> onSetDefaultPointerMode(if (idx == 0) "virtual_mouse" else "direct_touch") },
                )
                Spacer(Modifier.height(N4TokensGen.SpaceS3))

                var sliderValue by remember(uiState.trackpadSensitivity) { mutableFloatStateOf(uiState.trackpadSensitivity) }
                Text(
                    text = stringResource(R.string.settings_trackpad_sensitivity, sliderValue),
                    color = n4.textPrimary,
                    fontSize = N4TokensGen.TextSm,
                    fontWeight = FontWeight.Medium,
                )
                DesignSlider(
                    value = sliderValue,
                    onValueChange = { sliderValue = it },
                    onValueChangeFinished = {
                        onUpdateTouchSettings(sliderValue, uiState.hapticFeedback, uiState.biometricLock)
                    },
                    valueRange = 0.5f..2.5f,
                    midValue = 1.0f,
                )
                BoxWithConstraints(modifier = Modifier.fillMaxWidth()) {
                    val midX = 12.dp + (maxWidth - 24.dp) * 0.25f - 14.dp
                    Text("0.5x", color = n4.textMuted, fontSize = N4TokensGen.TextXs, modifier = Modifier.align(Alignment.CenterStart))
                    Text("1.0x", color = n4.textSecondary, fontSize = N4TokensGen.TextXs, fontWeight = FontWeight.SemiBold, modifier = Modifier.offset(x = midX))
                    Text("2.5x", color = n4.textMuted, fontSize = N4TokensGen.TextXs, modifier = Modifier.align(Alignment.CenterEnd))
                }
                Spacer(Modifier.height(N4TokensGen.SpaceS3))
                N4DecoderModeSection(uiState = uiState, onSelect = onSetDecoderMode)
                Spacer(Modifier.height(N4TokensGen.SpaceS2))
                DesignToggleRow(
                    title = stringResource(R.string.settings_haptic_feedback),
                    subtitle = stringResource(R.string.settings_haptic_feedback_hint),
                    checked = uiState.hapticFeedback,
                    onCheckedChange = { onUpdateTouchSettings(uiState.trackpadSensitivity, it, uiState.biometricLock) },
                )
                DesignToggleRow(
                    title = stringResource(R.string.settings_biometric_lock),
                    subtitle = stringResource(R.string.settings_biometric_lock_hint),
                    checked = uiState.biometricLock,
                    onCheckedChange = { onUpdateTouchSettings(uiState.trackpadSensitivity, uiState.hapticFeedback, it) },
                )
            }

            // 3b. Account-Scoped Custom STUN/TURN Relay
            if (uiState.loggedIn) {
                N4CustomIceSection(
                    customIce = uiState.customIce,
                    saving = uiState.customIceSaving,
                    error = uiState.customIceError,
                    notice = uiState.customIceNotice,
                    onSave = onSaveCustomIce,
                    onReset = onResetCustomIce,
                )
            }

            // 4. Desktop QR Sign-in Approver
            if (uiState.loggedIn) {
                DesignCard(padding = N4TokensGen.SpaceS4, gap = 0.dp) {
                    DesignSectionLabel(
                        text = stringResource(R.string.settings_qr_approve_title),
                    )
                    DesignButton(
                        label = stringResource(R.string.settings_qr_scan_cta),
                        onClick = { showQrScanner = true },
                        disabled = uiState.busy,
                        icon = Icons.Outlined.QrCodeScanner,
                        variant = DesignButtonVariant.Primary,
                    )
                    Spacer(Modifier.height(N4TokensGen.SpaceS2))
                    DesignField(
                        value = qrInput,
                        onChange = { qrInput = it },
                        label = stringResource(R.string.settings_qr_approve_hint),
                        disabled = uiState.busy,
                    )
                    Spacer(Modifier.height(N4TokensGen.SpaceS2))
                    DesignButton(
                        label = stringResource(R.string.settings_qr_approve_cta),
                        onClick = { onApproveQrLogin(qrInput) { ok -> if (ok) qrInput = "" } },
                        disabled = !(!uiState.busy && qrInput.isNotBlank()),
                        variant = DesignButtonVariant.Secondary,
                    )
                }
            }

            // 5. Server Card
            DesignCard(padding = N4TokensGen.SpaceS4, gap = 0.dp) {
                DesignSectionLabel(
                    text = stringResource(R.string.settings_server),
                )
                DesignField(
                    value = server,
                    onChange = { server = it },
                    label = stringResource(R.string.label_server_url),
                    placeholder = stringResource(R.string.default_server_label),
                )
                Spacer(Modifier.height(N4TokensGen.SpaceS2))
                Row(horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2)) {
                    DesignButton(
                        label = stringResource(R.string.settings_ping_test),
                        onClick = onPingServer,
                        modifier = Modifier.weight(1f),
                        variant = DesignButtonVariant.Secondary,
                    )
                    DesignButton(
                        label = stringResource(R.string.action_save),
                        onClick = { onSaveServer(server) },
                        modifier = Modifier.weight(1.2f),
                        variant = DesignButtonVariant.Primary,
                    )
                }
            }

            // 6. Update Download Proxy Card
            N4UpdateProxySection(
                savedConfig = uiState.updateProxy,
                testing = uiState.updateProxyTesting,
                error = uiState.updateProxyError,
                notice = uiState.updateProxyNotice,
                sourceMode = uiState.updateSourceMode,
                sourceProbing = uiState.updateSourceProbing,
                sourceProbe = uiState.updateSourceProbe,
                mirrorConfigured = uiState.updateMirrorConfigured,
                onSelectSourceMode = onSetUpdateSourceMode,
                onProbeSources = onProbeUpdateSources,
                onSave = onSaveUpdateProxy,
                onTest = onTestUpdateProxy,
                onReset = onResetUpdateProxy,
            )

            // 7. App Updates Card
            N4UpdateSection(
                updateState = updateState,
                onCheckUpdate = onCheckUpdate,
                onOpenUpdateDialog = onOpenUpdateDialog,
                onDownloadAndInstallUpdate = onDownloadAndInstallUpdate,
                onCancelUpdateDownload = onCancelUpdateDownload,
                onInstallUpdate = onInstallUpdate,
                onOpenInstallSettings = onOpenUpdateInstallSettings,
                onOpenReleases = onOpenUpdateReleases,
            )

            if (uiState.loggedIn) {
                DesignButton(
                    label = stringResource(R.string.action_sign_out),
                    onClick = onSignOut,
                    icon = Icons.AutoMirrored.Outlined.Logout,
                    variant = DesignButtonVariant.Danger,
                )
            }
        }
    }
}

