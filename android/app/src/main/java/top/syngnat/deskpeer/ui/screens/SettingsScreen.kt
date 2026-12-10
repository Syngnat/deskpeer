package top.syngnat.deskpeer.ui.screens

import android.text.format.Formatter
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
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
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.Download
import androidx.compose.material.icons.automirrored.outlined.Logout
import androidx.compose.material.icons.automirrored.outlined.OpenInNew
import androidx.compose.material.icons.outlined.Palette
import androidx.compose.material.icons.outlined.Person
import androidx.compose.material.icons.outlined.QrCodeScanner
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.Shield
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Slider
import androidx.compose.material3.SliderDefaults
import androidx.compose.material3.Switch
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
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.AppUiState
import top.syngnat.deskpeer.BuildConfig
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.AccountPreferences
import top.syngnat.deskpeer.core.model.CustomIceRequest
import top.syngnat.deskpeer.core.net.ApiClient
import top.syngnat.deskpeer.core.update.UpdateProxyConfig
import top.syngnat.deskpeer.core.update.UpdateUiState
import top.syngnat.deskpeer.core.update.classifyUpdateError
import top.syngnat.deskpeer.ui.components.CustomIceCard
import top.syngnat.deskpeer.ui.components.DecoderModeSelector
import top.syngnat.deskpeer.ui.components.DeskPeerMark
import top.syngnat.deskpeer.ui.components.DeskPeerTextField
import top.syngnat.deskpeer.ui.components.PaperBackground
import top.syngnat.deskpeer.ui.components.PaperPanel
import top.syngnat.deskpeer.ui.components.PrimaryActionButton
import top.syngnat.deskpeer.ui.components.QrScannerDialog
import top.syngnat.deskpeer.ui.components.SecondaryActionButton
import top.syngnat.deskpeer.ui.components.SectionLabel
import top.syngnat.deskpeer.ui.components.StatusPill
import top.syngnat.deskpeer.ui.components.TopBackBar
import top.syngnat.deskpeer.ui.components.UpdateDialog
import top.syngnat.deskpeer.ui.components.UpdateErrorGuideCard
import top.syngnat.deskpeer.ui.components.UpdateProxyCard
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette
import top.syngnat.deskpeer.core.session.DecoderMode
import kotlin.math.roundToInt

// SettingsScreen implements A05: 12T Account Theme Preset Sync, Desktop QR Login Approver, Touch/Security & Updater.
@Composable
fun SettingsScreen(
    uiState: AppUiState,
    onBack: (() -> Unit)? = null,
    onSaveServer: (String) -> Unit,
    onSetForceTurn: (Boolean) -> Unit,
    onSetDecoderMode: (DecoderMode) -> Unit,
    onSelectTurnNode: (String) -> Unit = {},
    onRefreshTurnNodes: () -> Unit = {},
    onSaveCustomIce: (CustomIceRequest) -> Unit = {},
    onResetCustomIce: () -> Unit = {},
    onSaveUpdateProxy: (UpdateProxyConfig) -> Unit = {},
    onTestUpdateProxy: (UpdateProxyConfig) -> Unit = {},
    onResetUpdateProxy: () -> Unit = {},
    onUpdatePreferences: (AccountPreferences) -> Unit = {},
    onUpdateTouchSettings: (Float, Boolean, Boolean) -> Unit = { _, _, _ -> },
    onApproveQrLogin: (String, (Boolean) -> Unit) -> Unit = { _, _ -> },
    onPingServer: () -> Unit = {},
    onSignIn: () -> Unit = {},
    onSignOut: () -> Unit,
    updateState: UpdateUiState = UpdateUiState(currentVersion = BuildConfig.ANDROID_VERSION_NAME),
    onCheckUpdate: () -> Unit = {},
    onDownloadUpdate: () -> Unit = {},
    onDownloadAndInstallUpdate: () -> Unit = onDownloadUpdate,
    onCancelUpdateDownload: () -> Unit = {},
    onOpenUpdateDialog: () -> Unit = {},
    onDismissUpdateDialog: () -> Unit = {},
    onInstallUpdate: () -> Unit = {},
    onOpenUpdateInstallSettings: () -> Unit = {},
    onOpenUpdateReleases: () -> Unit = {},
    applyBottomInsets: Boolean = true,
) {
    val p = LocalDeskPeerPalette.current
    var server by rememberSaveable(uiState.serverUrl) { mutableStateOf(ApiClient.editableServerUrl(uiState.serverUrl)) }
    var qrInput by rememberSaveable { mutableStateOf("") }
    var showQrScanner by rememberSaveable { mutableStateOf(false) }
    val prefs = uiState.accountPreferences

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
        UpdateDialog(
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

    PaperBackground(applyBottomInsets = applyBottomInsets) {
        Column(
            Modifier.fillMaxWidth().weight(1f).verticalScroll(rememberScrollState()).padding(horizontal = 20.dp).imePadding(),
        ) {
            Spacer(Modifier.height(8.dp))
            TopBackBar(stringResource(R.string.settings_title), onBack)
            Text(stringResource(R.string.settings_subtitle), color = p.textSecondary, style = MaterialTheme.typography.bodyLarge)
            Spacer(Modifier.height(18.dp))

            // 1. Account Identity Card
            SectionLabel(stringResource(R.string.settings_account), Modifier.padding(start = 4.dp, bottom = 8.dp))
            PaperPanel(padding = 16.dp) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Box(
                        Modifier.size(44.dp).clip(RoundedCornerShape(14.dp)).background(p.accentSoft),
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(Icons.Outlined.Person, contentDescription = null, tint = p.accent, modifier = Modifier.size(22.dp))
                    }
                    Spacer(Modifier.size(12.dp))
                    Column(Modifier.weight(1f)) {
                        Text(
                            uiState.user?.email ?: stringResource(R.string.settings_not_signed_in),
                            color = p.textPrimary,
                            style = MaterialTheme.typography.titleMedium,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        Spacer(Modifier.height(3.dp))
                        Text(roleLabel(uiState.user?.role), color = p.textMuted, style = MaterialTheme.typography.labelMedium)
                    }
                    Spacer(Modifier.size(10.dp))
                    StatusPill(
                        text = if (uiState.loggedIn) stringResource(R.string.settings_signed_in) else stringResource(R.string.settings_not_signed_in),
                        color = if (uiState.loggedIn) p.success else p.textMuted,
                    )
                }
                if (!uiState.loggedIn) {
                    Spacer(Modifier.height(12.dp))
                    PrimaryActionButton(
                        text = stringResource(R.string.settings_sign_in_cta),
                        onClick = onSignIn,
                        icon = Icons.Outlined.Person,
                    )
                }
            }

            // 2. Account Theme & Layout Preset Sync Card
            Spacer(Modifier.height(18.dp))
            SectionLabel(stringResource(R.string.settings_theme_sync_title), Modifier.padding(start = 4.dp, bottom = 8.dp))
            PaperPanel(padding = 16.dp, highlighted = true) {
                val activePreset = when (prefs.themePreset.trim().lowercase()) {
                    "n4" -> "n4"
                    "minimal" -> "minimal"
                    else -> "12t"
                }
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Icon(Icons.Outlined.Palette, contentDescription = null, tint = p.accent, modifier = Modifier.size(18.dp))
                    Spacer(Modifier.size(8.dp))
                    Text(
                        text = stringResource(
                            when (activePreset) {
                                "n4" -> R.string.settings_preset_n4
                                "minimal" -> R.string.settings_preset_minimal
                                else -> R.string.settings_preset_12t
                            }
                        ),
                        color = p.textPrimary,
                        style = MaterialTheme.typography.titleMedium,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                }
                Spacer(Modifier.height(4.dp))
                Text(stringResource(R.string.settings_theme_sync_hint), color = p.textMuted, style = MaterialTheme.typography.bodyMedium)
                Spacer(Modifier.height(12.dp))
                Row(Modifier.fillMaxWidth().height(IntrinsicSize.Min), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    ThemeOptionChip(stringResource(R.string.settings_preset_n4), activePreset == "n4", Modifier.weight(1f).fillMaxHeight()) {
                        onUpdatePreferences(prefs.copy(themePreset = "n4"))
                    }
                    ThemeOptionChip(stringResource(R.string.settings_preset_12t), activePreset == "12t", Modifier.weight(1f).fillMaxHeight()) {
                        onUpdatePreferences(prefs.copy(themePreset = "12t"))
                    }
                    ThemeOptionChip(stringResource(R.string.settings_preset_minimal), activePreset == "minimal", Modifier.weight(1f).fillMaxHeight()) {
                        onUpdatePreferences(prefs.copy(themePreset = "minimal"))
                    }
                }
                Spacer(Modifier.height(10.dp))
                Row(Modifier.fillMaxWidth().height(IntrinsicSize.Min), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    ThemeOptionChip(stringResource(R.string.settings_color_dark), prefs.colorMode == "dark", Modifier.weight(1f).fillMaxHeight()) {
                        onUpdatePreferences(prefs.copy(colorMode = "dark"))
                    }
                    ThemeOptionChip(stringResource(R.string.settings_color_light), prefs.colorMode == "light", Modifier.weight(1f).fillMaxHeight()) {
                        onUpdatePreferences(prefs.copy(colorMode = "light"))
                    }
                    ThemeOptionChip(stringResource(R.string.settings_color_system), prefs.colorMode == "system", Modifier.weight(1f).fillMaxHeight()) {
                        onUpdatePreferences(prefs.copy(colorMode = "system"))
                    }
                }
            }

            // 3. Desktop QR Login Approver (when signed in)
            if (uiState.loggedIn) {
                Spacer(Modifier.height(18.dp))
                SectionLabel(stringResource(R.string.settings_qr_approve_title), Modifier.padding(start = 4.dp, bottom = 8.dp))
                PaperPanel(padding = 16.dp) {
                    Row(verticalAlignment = Alignment.Top) {
                        Icon(
                            Icons.Outlined.QrCodeScanner,
                            contentDescription = null,
                            tint = p.accent,
                            modifier = Modifier.padding(top = 2.dp).size(18.dp),
                        )
                        Spacer(Modifier.size(9.dp))
                        Text(
                            stringResource(R.string.settings_qr_approve_body),
                            color = p.textMuted,
                            style = MaterialTheme.typography.bodyMedium,
                            modifier = Modifier.weight(1f),
                        )
                    }
                    Spacer(Modifier.height(12.dp))
                    PrimaryActionButton(
                        text = stringResource(R.string.settings_qr_scan_cta),
                        enabled = !uiState.busy,
                        icon = Icons.Outlined.QrCodeScanner,
                        onClick = { showQrScanner = true },
                    )
                    Spacer(Modifier.height(12.dp))
                    DeskPeerTextField(
                        value = qrInput,
                        onValueChange = { qrInput = it },
                        label = stringResource(R.string.settings_qr_approve_hint),
                        enabled = !uiState.busy,
                    )
                    Spacer(Modifier.height(10.dp))
                    SecondaryActionButton(
                        text = stringResource(R.string.settings_qr_approve_cta),
                        enabled = !uiState.busy && qrInput.isNotBlank(),
                        onClick = {
                            onApproveQrLogin(qrInput) { ok -> if (ok) qrInput = "" }
                        },
                    )
                }
            }

            // 4. Touch Sensitivity, Haptics & Biometric Security
            Spacer(Modifier.height(18.dp))
            SectionLabel(stringResource(R.string.settings_touch_title), Modifier.padding(start = 4.dp, bottom = 8.dp))
            PaperPanel(padding = 16.dp) {
                var sliderValue by remember(uiState.trackpadSensitivity) { mutableFloatStateOf(uiState.trackpadSensitivity) }
                Text(
                    stringResource(R.string.settings_trackpad_sensitivity, sliderValue),
                    color = p.textPrimary,
                    style = MaterialTheme.typography.titleMedium,
                )
                Slider(
                    value = sliderValue,
                    onValueChange = { next -> sliderValue = next },
                    onValueChangeFinished = {
                        onUpdateTouchSettings(sliderValue, uiState.hapticFeedback, uiState.biometricLock)
                    },
                    valueRange = 0.5f..2.5f,
                    colors = SliderDefaults.colors(
                        thumbColor = p.accent,
                        activeTrackColor = p.accent,
                        inactiveTrackColor = p.border,
                    ),
                )
                Spacer(Modifier.height(8.dp))
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        Text(stringResource(R.string.settings_haptic_feedback), color = p.textPrimary, style = MaterialTheme.typography.titleMedium)
                        Spacer(Modifier.height(3.dp))
                        Text(stringResource(R.string.settings_haptic_feedback_hint), color = p.textMuted, style = MaterialTheme.typography.bodyMedium)
                    }
                    Spacer(Modifier.size(14.dp))
                    Switch(
                        checked = uiState.hapticFeedback,
                        onCheckedChange = { onUpdateTouchSettings(uiState.trackpadSensitivity, it, uiState.biometricLock) },
                    )
                }
                Spacer(Modifier.height(12.dp))
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        Text(stringResource(R.string.settings_biometric_lock), color = p.textPrimary, style = MaterialTheme.typography.titleMedium)
                        Spacer(Modifier.height(3.dp))
                        Text(stringResource(R.string.settings_biometric_lock_hint), color = p.textMuted, style = MaterialTheme.typography.bodyMedium)
                    }
                    Spacer(Modifier.size(14.dp))
                    Switch(
                        checked = uiState.biometricLock,
                        onCheckedChange = { onUpdateTouchSettings(uiState.trackpadSensitivity, uiState.hapticFeedback, it) },
                    )
                }
            }

            // 5. Signaling Server & Latency Ping
            Spacer(Modifier.height(18.dp))
            SectionLabel(stringResource(R.string.settings_server), Modifier.padding(start = 4.dp, bottom = 8.dp))
            PaperPanel(padding = 16.dp) {
                Row(verticalAlignment = Alignment.Top) {
                    Icon(
                        Icons.Outlined.Dns,
                        contentDescription = null,
                        tint = p.accent,
                        modifier = Modifier.padding(top = 2.dp).size(18.dp),
                    )
                    Spacer(Modifier.size(9.dp))
                    Text(stringResource(R.string.settings_server_hint), color = p.textMuted, style = MaterialTheme.typography.bodyMedium, modifier = Modifier.weight(1f))
                    uiState.signalRttMs?.let { rtt ->
                        val pop = uiState.signalEdgePop
                        Spacer(Modifier.size(10.dp))
                        StatusPill(
                            text = if (!pop.isNullOrBlank()) {
                                stringResource(R.string.settings_rtt_ms_pop, rtt, pop)
                            } else {
                                stringResource(R.string.settings_rtt_ms, rtt)
                            },
                            color = p.success,
                        )
                    }
                }
                Spacer(Modifier.height(12.dp))
                DeskPeerTextField(server, { server = it }, stringResource(R.string.label_server_url), enabled = !uiState.busy)
                Spacer(Modifier.height(12.dp))
                Row(
                    Modifier.fillMaxWidth().height(IntrinsicSize.Min),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    SecondaryActionButton(
                        text = stringResource(R.string.settings_ping_test),
                        onClick = onPingServer,
                        modifier = Modifier.weight(1f).fillMaxHeight(),
                    )
                    PrimaryActionButton(
                        text = stringResource(R.string.action_save),
                        onClick = { onSaveServer(server) },
                        enabled = !uiState.busy && ApiClient.editableServerUrl(server) != ApiClient.editableServerUrl(uiState.serverUrl),
                        modifier = Modifier.weight(1f).fillMaxHeight(),
                    )
                }
            }

            // 6. Media Decoder
            Spacer(Modifier.height(18.dp))
            SectionLabel(stringResource(R.string.settings_connection), Modifier.padding(start = 4.dp, bottom = 8.dp))
            PaperPanel(padding = 16.dp) {
                DecoderModeSelector(uiState = uiState, onSelect = onSetDecoderMode)
            }

            if (uiState.loggedIn) {
                Spacer(Modifier.height(18.dp))
                SectionLabel(stringResource(R.string.custom_ice_title), Modifier.padding(start = 4.dp, bottom = 8.dp))
                CustomIceCard(
                    customIce = uiState.customIce,
                    saving = uiState.customIceSaving,
                    error = uiState.customIceError,
                    notice = uiState.customIceNotice,
                    onSave = onSaveCustomIce,
                    onReset = onResetCustomIce,
                )
            }

            // 7. About & Updater
            Spacer(Modifier.height(18.dp))
            SectionLabel(stringResource(R.string.settings_about), Modifier.padding(start = 4.dp, bottom = 8.dp))
            PaperPanel(padding = 16.dp) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    DeskPeerMark(44.dp)
                    Spacer(Modifier.size(12.dp))
                    Column {
                        Text(
                            stringResource(R.string.settings_version, BuildConfig.ANDROID_VERSION_NAME + if (BuildConfig.IS_DEV) " · dev" else ""),
                            color = p.textPrimary,
                            style = MaterialTheme.typography.titleMedium,
                        )
                        Spacer(Modifier.height(3.dp))
                        Text(stringResource(R.string.settings_build), color = p.textMuted, style = MaterialTheme.typography.bodyMedium)
                    }
                }
                Spacer(Modifier.height(14.dp))
                Row(
                    Modifier.fillMaxWidth().background(p.surfaceAlt, RoundedCornerShape(14.dp)).padding(12.dp),
                    verticalAlignment = Alignment.Top,
                ) {
                    Icon(
                        Icons.Outlined.Shield,
                        contentDescription = null,
                        tint = p.accent,
                        modifier = Modifier.padding(top = 2.dp).size(18.dp),
                    )
                    Spacer(Modifier.size(9.dp))
                    Text(
                        stringResource(R.string.security_note),
                        color = p.textSecondary,
                        style = MaterialTheme.typography.bodyMedium,
                        modifier = Modifier.weight(1f),
                    )
                }
            }

            Spacer(Modifier.height(18.dp))
            SectionLabel(stringResource(R.string.update_proxy_title), Modifier.padding(start = 4.dp, bottom = 8.dp))
            UpdateProxyCard(
                savedConfig = uiState.updateProxy,
                testing = uiState.updateProxyTesting,
                error = uiState.updateProxyError,
                notice = uiState.updateProxyNotice,
                onSave = onSaveUpdateProxy,
                onTest = onTestUpdateProxy,
                onReset = onResetUpdateProxy,
            )

            Spacer(Modifier.height(18.dp))
            UpdateCard(
                state = updateState,
                onCheck = onCheckUpdate,
                onOpenDialog = onOpenUpdateDialog,
                onDownloadAndInstall = onDownloadAndInstallUpdate,
                onCancelDownload = onCancelUpdateDownload,
                onInstall = onInstallUpdate,
                onOpenInstallSettings = onOpenUpdateInstallSettings,
                onOpenReleases = onOpenUpdateReleases,
            )

            if (uiState.loggedIn) {
                Spacer(Modifier.height(18.dp))
                SecondaryActionButton(stringResource(R.string.action_sign_out), onSignOut, icon = Icons.AutoMirrored.Outlined.Logout)
            }
            Spacer(Modifier.height(38.dp))
        }
    }
}

@Composable
private fun ThemeOptionChip(label: String, selected: Boolean, modifier: Modifier = Modifier, onClick: () -> Unit) {
    val p = LocalDeskPeerPalette.current
    Box(
        modifier = modifier
            .defaultMinSize(minHeight = 44.dp)
            .clip(CircleShape)
            .background(if (selected) p.accent else p.surface)
            .border(1.dp, if (selected) p.accent else p.border, CircleShape)
            .clickable(onClick = onClick)
            .padding(horizontal = 12.dp, vertical = 10.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = label,
            color = if (selected) p.accentText else p.textSecondary,
            style = MaterialTheme.typography.labelMedium,
            textAlign = TextAlign.Center,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun roleLabel(role: String?): String = when (role?.lowercase()) {
    "admin" -> stringResource(R.string.settings_role_admin)
    "user" -> stringResource(R.string.settings_role_user)
    "guest" -> stringResource(R.string.settings_role_guest)
    else -> "DeskPeer"
}

@Composable
private fun UpdateCard(
    state: UpdateUiState,
    onCheck: () -> Unit,
    onOpenDialog: () -> Unit,
    onDownloadAndInstall: () -> Unit,
    onCancelDownload: () -> Unit,
    onInstall: () -> Unit,
    onOpenInstallSettings: () -> Unit,
    onOpenReleases: () -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    val errorGuide = state.error?.let {
        classifyUpdateError(it, state.errorDetail, hasAvailableRelease = state.available != null)
    }
    PaperPanel(padding = 16.dp) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Box(
                Modifier.size(44.dp).clip(RoundedCornerShape(14.dp)).background(p.accentSoft),
                contentAlignment = Alignment.Center,
            ) {
                Icon(Icons.Outlined.Download, contentDescription = null, tint = p.accent, modifier = Modifier.size(22.dp))
            }
            Spacer(Modifier.size(12.dp))
            Column(Modifier.weight(1f)) {
                Text(stringResource(R.string.update_title), color = p.textPrimary, style = MaterialTheme.typography.titleMedium)
                Spacer(Modifier.height(3.dp))
                Text(stringResource(R.string.update_current_version, state.currentVersion), color = p.textMuted, style = MaterialTheme.typography.bodyMedium)
            }
            if (state.checking) {
                CircularProgressIndicator(modifier = Modifier.size(20.dp), color = p.accent, strokeWidth = 2.dp)
            }
        }
        Spacer(Modifier.height(12.dp))
        if (errorGuide != null) {
            UpdateErrorGuideCard(guide = errorGuide)
        } else {
            val status = when {
                state.installing -> stringResource(R.string.update_installing)
                state.downloading -> stringResource(R.string.update_downloading)
                state.downloaded -> stringResource(R.string.update_downloaded)
                state.available != null -> stringResource(R.string.update_available, state.available.version)
                state.checked -> stringResource(R.string.update_latest)
                else -> stringResource(R.string.update_current_version, state.currentVersion)
            }
            Text(
                status,
                color = p.textSecondary,
                style = MaterialTheme.typography.bodyMedium,
            )
        }
        if (state.available != null && !state.downloading && !state.downloaded) {
            Spacer(Modifier.height(5.dp))
            Text(
                Formatter.formatShortFileSize(LocalContext.current, state.available.size),
                color = p.textMuted,
                style = MaterialTheme.typography.labelMedium,
            )
        }
        if (state.downloading) {
            Spacer(Modifier.height(10.dp))
            val progress = state.downloadProgress ?: 0f
            val progressLabel = stringResource(R.string.update_progress_accessibility)
            LinearProgressIndicator(
                progress = { progress },
                modifier = Modifier.fillMaxWidth().height(6.dp).semantics { contentDescription = progressLabel },
                color = p.accent,
                trackColor = p.surfaceAlt,
            )
            Spacer(Modifier.height(5.dp))
            Text(
                stringResource(R.string.update_progress_format, (progress * 100).roundToInt()),
                color = p.textMuted,
                style = MaterialTheme.typography.labelMedium,
            )
        }
        if (state.needsInstallPermission) {
            Spacer(Modifier.height(8.dp))
            Text(stringResource(R.string.update_permission), color = p.danger, style = MaterialTheme.typography.bodyMedium)
        }
        Spacer(Modifier.height(14.dp))
        when {
            state.downloaded -> PrimaryActionButton(text = stringResource(R.string.update_install), onClick = onInstall)
            state.downloading -> SecondaryActionButton(text = stringResource(R.string.update_cancel_download), onClick = onCancelDownload)
            errorGuide != null && !state.checking -> {
                if (errorGuide.showRetry) {
                    PrimaryActionButton(
                        text = stringResource(R.string.update_retry),
                        icon = Icons.Outlined.Refresh,
                        onClick = if (state.available != null) onDownloadAndInstall else onCheck,
                    )
                    Spacer(Modifier.height(8.dp))
                }
                if (errorGuide.showGitHubDownload) {
                    SecondaryActionButton(
                        text = stringResource(R.string.update_download_github),
                        icon = Icons.AutoMirrored.Outlined.OpenInNew,
                        onClick = onOpenReleases,
                    )
                }
            }
            state.available != null -> PrimaryActionButton(text = stringResource(R.string.update_view_details), onClick = onOpenDialog)
            !state.checking -> PrimaryActionButton(text = stringResource(R.string.update_check), onClick = onCheck)
        }
        if (state.needsInstallPermission) {
            Spacer(Modifier.height(8.dp))
            SecondaryActionButton(
                text = stringResource(R.string.update_open_settings),
                onClick = onOpenInstallSettings,
                icon = Icons.Outlined.Settings,
            )
        }
    }
}
