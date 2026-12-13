package top.syngnat.deskpeer.ui.components

import android.text.format.Formatter
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Download
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.SystemUpdate
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.update.AvailableUpdate
import top.syngnat.deskpeer.core.update.UpdateError
import top.syngnat.deskpeer.core.update.UpdateUiState
import top.syngnat.deskpeer.core.update.classifyUpdateError
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette
import kotlin.math.roundToInt
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant

@Composable
fun UpdateDialog(
    state: UpdateUiState,
    available: AvailableUpdate,
    onDismiss: () -> Unit,
    onDownloadAndInstall: () -> Unit,
    onCancelDownload: () -> Unit = {},
    onInstall: () -> Unit,
    onOpenInstallSettings: () -> Unit,
    onOpenReleases: () -> Unit = {},
) {
    val p = LocalDeskPeerPalette.current
    val shape = RoundedCornerShape(22.dp)
    val sizeLabel = if (available.size > 0L) {
        Formatter.formatShortFileSize(LocalContext.current, available.size)
    } else {
        ""
    }
    val versionLine = if (sizeLabel.isNotEmpty()) {
        stringResource(R.string.update_version_transition_size, state.currentVersion, available.version, sizeLabel)
    } else {
        stringResource(R.string.update_version_transition, state.currentVersion, available.version)
    }
    val errorGuide = state.error?.let {
        classifyUpdateError(it, state.errorDetail, hasAvailableRelease = true, sourceMode = state.sourceMode)
    }

    Dialog(
        onDismissRequest = { if (!state.downloading) onDismiss() },
        properties = DialogProperties(
            usePlatformDefaultWidth = false,
            dismissOnBackPress = !state.downloading,
            dismissOnClickOutside = !state.downloading,
        ),
    ) {
        Surface(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 20.dp)
                .widthIn(max = 420.dp)
                .heightIn(max = 640.dp)
                .border(1.dp, p.accentBorder, shape),
            shape = shape,
            color = p.surface,
            contentColor = p.textPrimary,
        ) {
            Column(modifier = Modifier.padding(20.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Box(
                        modifier = Modifier
                            .size(44.dp)
                            .clip(RoundedCornerShape(14.dp))
                            .background(p.accentSoft),
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.SystemUpdate,
                            contentDescription = null,
                            tint = p.accent,
                            modifier = Modifier.size(22.dp),
                        )
                    }
                    Spacer(Modifier.size(12.dp))
                    Column(modifier = Modifier.weight(1f)) {
                        Text(
                            text = stringResource(R.string.update_dialog_title, available.version),
                            color = p.textPrimary,
                            style = MaterialTheme.typography.titleMedium,
                        )
                        Spacer(Modifier.height(3.dp))
                        Text(
                            text = versionLine,
                            color = p.textMuted,
                            style = MaterialTheme.typography.bodySmall,
                        )
                    }
                }

                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .weight(1f, fill = false)
                        .verticalScroll(rememberScrollState()),
                ) {
                    Spacer(Modifier.height(16.dp))
                    Text(
                        text = stringResource(R.string.update_release_notes_title),
                        color = p.textSecondary,
                        style = MaterialTheme.typography.labelLarge,
                    )
                    Spacer(Modifier.height(8.dp))
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .heightIn(min = 64.dp, max = 180.dp)
                            .clip(RoundedCornerShape(14.dp))
                            .background(p.surfaceAlt)
                            .border(1.dp, p.border, RoundedCornerShape(14.dp))
                            .verticalScroll(rememberScrollState())
                            .padding(14.dp),
                    ) {
                        if (available.releaseNotes.isBlank()) {
                            Text(
                                text = stringResource(R.string.update_release_notes_empty),
                                color = p.textMuted,
                                style = MaterialTheme.typography.bodyMedium,
                            )
                        } else {
                            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                available.releaseNotes.lines()
                                    .map { it.trim() }
                                    .filter { it.isNotEmpty() }
                                    .forEach { line ->
                                        if (line.startsWith("• ")) {
                                            Row(
                                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                                                verticalAlignment = Alignment.Top,
                                            ) {
                                                Box(
                                                    modifier = Modifier
                                                        .padding(top = 7.dp)
                                                        .size(5.dp)
                                                        .clip(RoundedCornerShape(999.dp))
                                                        .background(p.accent),
                                                )
                                                Text(
                                                    text = line.removePrefix("• ").trim(),
                                                    color = p.textPrimary,
                                                    style = MaterialTheme.typography.bodyMedium,
                                                )
                                            }
                                        } else {
                                            Text(
                                                text = line,
                                                color = p.textPrimary,
                                                style = MaterialTheme.typography.labelLarge,
                                            )
                                        }
                                    }
                            }
                        }
                    }

                    if (state.downloading) {
                        Spacer(Modifier.height(14.dp))
                        val progress = state.downloadProgress ?: 0f
                        val progressLabel = stringResource(R.string.update_progress_accessibility)
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(
                                text = stringResource(R.string.update_downloading),
                                color = p.textSecondary,
                                style = MaterialTheme.typography.bodySmall,
                            )
                            Text(
                                text = stringResource(R.string.update_progress_format, (progress * 100).roundToInt()),
                                color = p.accent,
                                style = MaterialTheme.typography.labelMedium,
                            )
                        }
                        Spacer(Modifier.height(6.dp))
                        LinearProgressIndicator(
                            progress = { progress },
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(6.dp)
                                .clip(RoundedCornerShape(999.dp))
                                .semantics { contentDescription = progressLabel },
                            color = p.accent,
                            trackColor = p.surfaceAlt,
                        )
                    }

                    if (state.needsInstallPermission) {
                        Spacer(Modifier.height(12.dp))
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(12.dp))
                                .background(p.dangerSoft)
                                .border(1.dp, p.danger.copy(alpha = 0.35f), RoundedCornerShape(12.dp))
                                .padding(12.dp),
                        ) {
                            Text(
                                text = stringResource(R.string.update_permission),
                                color = p.danger,
                                style = MaterialTheme.typography.bodySmall,
                            )
                            Spacer(Modifier.height(8.dp))
                            DesignButton(variant = DesignButtonVariant.Secondary,
                                label = stringResource(R.string.update_open_settings),
                                onClick = onOpenInstallSettings,
                                icon = Icons.Outlined.Settings,
                            )
                        }
                    }

                    if (errorGuide != null) {
                        Spacer(Modifier.height(12.dp))
                        UpdateErrorGuideCard(
                            guide = errorGuide,
                            showGitHubButton = true,
                            onOpenReleases = onOpenReleases,
                        )
                    }
                }

                Spacer(Modifier.height(18.dp))
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    if (state.downloading) {
                        DesignButton(variant = DesignButtonVariant.Secondary,
                            label = stringResource(R.string.update_cancel_download),
                            onClick = onCancelDownload,
                            modifier = Modifier.weight(1f),
                        )
                        DesignButton(
                            label = stringResource(R.string.update_background_download),
                            onClick = onDismiss,
                            modifier = Modifier.weight(1.25f),
                            icon = Icons.Outlined.Download,
                        )
                    } else {
                        DesignButton(variant = DesignButtonVariant.Secondary,
                            label = stringResource(R.string.update_skip),
                            onClick = onDismiss,
                            modifier = Modifier.weight(1f),
                        )
                        if (state.downloaded) {
                            DesignButton(
                                label = stringResource(R.string.update_install),
                                onClick = onInstall,
                                modifier = Modifier.weight(1.35f),
                                icon = Icons.Outlined.Download,
                            )
                        } else if (errorGuide != null && errorGuide.showRetry) {
                            DesignButton(
                                label = stringResource(R.string.update_retry),
                                onClick = onDownloadAndInstall,
                                modifier = Modifier.weight(1.35f),
                                icon = Icons.Outlined.Refresh,
                            )
                        } else if (errorGuide == null) {
                            DesignButton(
                                label = stringResource(R.string.update_download_and_install),
                                onClick = onDownloadAndInstall,
                                modifier = Modifier.weight(1.35f),
                                icon = Icons.Outlined.Download,
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
internal fun updateErrorText(error: UpdateError, detail: String? = null): String =
    stringResource(classifyUpdateError(error, detail).titleRes)
