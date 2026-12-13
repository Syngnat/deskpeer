package top.syngnat.deskpeer.ui.n4.screens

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
import androidx.compose.material.icons.automirrored.outlined.OpenInNew
import androidx.compose.material.icons.outlined.Download
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.SystemUpdate
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.update.AvailableUpdate
import top.syngnat.deskpeer.core.update.UpdateErrorGuide
import top.syngnat.deskpeer.core.update.UpdateUiState
import top.syngnat.deskpeer.core.update.classifyUpdateError
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import kotlin.math.roundToInt
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill

@Composable
fun N4UpdateDialog(
    state: UpdateUiState,
    available: AvailableUpdate,
    onDismiss: () -> Unit,
    onDownloadAndInstall: () -> Unit,
    onCancelDownload: () -> Unit = {},
    onInstall: () -> Unit,
    onOpenInstallSettings: () -> Unit,
    onOpenReleases: () -> Unit = {},
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusXl)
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
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = N4TokensGen.SpaceS4)
                .widthIn(max = 420.dp)
                .heightIn(max = 640.dp)
                .clip(shape)
                .background(n4.heroBrush(), shape)
                .border(1.dp, n4.divider, shape)
                .padding(N4TokensGen.SpaceS5),
        ) {
            N4UpdateDialogHeader(
                version = available.version,
                versionLine = versionLine,
                hasError = errorGuide != null,
            )

            N4UpdateDialogBody(
                state = state,
                releaseNotes = available.releaseNotes,
                errorGuide = errorGuide,
                onOpenInstallSettings = onOpenInstallSettings,
                modifier = Modifier
                    .fillMaxWidth()
                    .weight(1f, fill = false),
            )

            Spacer(Modifier.height(N4TokensGen.SpaceS4))
            N4UpdateDialogFooter(
                state = state,
                errorGuide = errorGuide,
                onDismiss = onDismiss,
                onDownloadAndInstall = onDownloadAndInstall,
                onCancelDownload = onCancelDownload,
                onInstall = onInstall,
                onOpenReleases = onOpenReleases,
            )
        }
    }
}

@Composable
private fun N4UpdateDialogHeader(
    version: String,
    versionLine: String,
    hasError: Boolean,
) {
    val n4 = LocalN4Palette.current
    Row(verticalAlignment = Alignment.CenterVertically) {
        Box(
            modifier = Modifier
                .size(42.dp)
                .clip(RoundedCornerShape(N4TokensGen.RadiusMd))
                .background(n4.grooveStart)
                .border(1.dp, n4.divider, RoundedCornerShape(N4TokensGen.RadiusMd)),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector = Icons.Outlined.SystemUpdate,
                contentDescription = null,
                tint = n4.focusRing,
                modifier = Modifier.size(20.dp),
            )
        }
        Spacer(Modifier.size(N4TokensGen.SpaceS3))
        Column(modifier = Modifier.weight(1f)) {
            Text(
                text = stringResource(R.string.update_dialog_title, version),
                color = n4.textPrimary,
                fontSize = N4TokensGen.TextMd,
                fontWeight = FontWeight.Bold,
            )
            Text(text = versionLine, color = n4.textMuted, fontSize = N4TokensGen.TextXs)
        }
        if (hasError) {
            DesignStatusPill(
                text = stringResource(R.string.update_error_badge),
                foregroundColor = n4.danger,
                backgroundColor = n4.dangerSoft,
                dot = false,
            )
        }
    }
}

@Composable
private fun N4UpdateDialogBody(
    state: UpdateUiState,
    releaseNotes: String,
    errorGuide: UpdateErrorGuide?,
    onOpenInstallSettings: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val n4 = LocalN4Palette.current
    val grooveShape = RoundedCornerShape(N4TokensGen.RadiusMd)

    Column(modifier = modifier.verticalScroll(rememberScrollState())) {
        Spacer(Modifier.height(N4TokensGen.SpaceS4))
        Text(
            text = stringResource(R.string.update_release_notes_title),
            color = n4.textSecondary,
            fontSize = N4TokensGen.TextXs,
            fontWeight = FontWeight.SemiBold,
        )
        Spacer(Modifier.height(N4TokensGen.SpaceS2))
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(min = 60.dp, max = 180.dp)
                .clip(grooveShape)
                .background(n4.grooveStart, grooveShape)
                .border(1.dp, n4.divider, grooveShape)
                .verticalScroll(rememberScrollState())
                .padding(N4TokensGen.SpaceS3),
        ) {
            if (releaseNotes.isBlank()) {
                Text(
                    text = stringResource(R.string.update_release_notes_empty),
                    color = n4.textMuted,
                    fontSize = N4TokensGen.TextSm,
                )
            } else {
                Column(verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2)) {
                    releaseNotes.lines()
                        .map { it.trim() }
                        .filter { it.isNotEmpty() }
                        .forEach { line ->
                            if (line.startsWith("• ")) {
                                Row(
                                    horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
                                    verticalAlignment = Alignment.Top,
                                ) {
                                    Box(
                                        modifier = Modifier
                                            .padding(top = 7.dp)
                                            .size(5.dp)
                                            .clip(RoundedCornerShape(N4TokensGen.RadiusPill))
                                            .background(n4.focusRing),
                                    )
                                    Text(
                                        text = line.removePrefix("• ").trim(),
                                        color = n4.textPrimary,
                                        fontSize = N4TokensGen.TextSm,
                                    )
                                }
                            } else {
                                Text(
                                    text = line,
                                    color = n4.textPrimary,
                                    fontSize = N4TokensGen.TextSm,
                                    fontWeight = FontWeight.SemiBold,
                                )
                            }
                        }
                }
            }
        }

        if (state.downloading) {
            Spacer(Modifier.height(N4TokensGen.SpaceS3))
            val progress = state.downloadProgress ?: 0f
            val progressLabel = stringResource(R.string.update_progress_accessibility)
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(stringResource(R.string.update_downloading), color = n4.textSecondary, fontSize = N4TokensGen.TextXs)
                Text(
                    text = stringResource(R.string.update_progress_format, (progress * 100f).roundToInt()),
                    color = n4.focusRing,
                    fontSize = N4TokensGen.TextXs,
                    fontWeight = FontWeight.SemiBold,
                )
            }
            Spacer(Modifier.height(N4TokensGen.SpaceS1))
            LinearProgressIndicator(
                progress = { progress },
                modifier = Modifier
                    .fillMaxWidth()
                    .height(6.dp)
                    .clip(RoundedCornerShape(N4TokensGen.RadiusPill))
                    .semantics { contentDescription = progressLabel },
                color = n4.focusRing,
                trackColor = n4.grooveStart,
            )
        }

        if (state.needsInstallPermission) {
            Spacer(Modifier.height(N4TokensGen.SpaceS3))
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(grooveShape)
                    .background(n4.dangerSoft, grooveShape)
                    .border(1.dp, n4.danger.copy(alpha = 0.30f), grooveShape)
                    .padding(N4TokensGen.SpaceS3),
                verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
            ) {
                Text(stringResource(R.string.update_permission), color = n4.danger, fontSize = N4TokensGen.TextXs)
                DesignButton(
                    label = stringResource(R.string.update_open_settings),
                    onClick = onOpenInstallSettings,
                    icon = Icons.Outlined.Settings,
                    variant = DesignButtonVariant.Secondary,
                )
            }
        }

        if (errorGuide != null) {
            Spacer(Modifier.height(N4TokensGen.SpaceS3))
            N4UpdateErrorPanel(guide = errorGuide)
        }
    }
}

@Composable
private fun N4UpdateDialogFooter(
    state: UpdateUiState,
    errorGuide: UpdateErrorGuide?,
    onDismiss: () -> Unit,
    onDownloadAndInstall: () -> Unit,
    onCancelDownload: () -> Unit,
    onInstall: () -> Unit,
    onOpenReleases: () -> Unit,
) {
    if (errorGuide != null && errorGuide.showGitHubDownload && !state.downloading) {
        DesignButton(
            label = stringResource(R.string.update_download_github),
            onClick = onOpenReleases,
            icon = Icons.AutoMirrored.Outlined.OpenInNew,
            variant = DesignButtonVariant.Secondary,
        )
        Spacer(Modifier.height(N4TokensGen.SpaceS2))
    }
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
    ) {
        if (state.downloading) {
            DesignButton(
                label = stringResource(R.string.update_cancel_download),
                onClick = onCancelDownload,
                modifier = Modifier.weight(1f),
                variant = DesignButtonVariant.Danger,
            )
            DesignButton(
                label = stringResource(R.string.update_background_download),
                onClick = onDismiss,
                modifier = Modifier.weight(1.25f),
                icon = Icons.Outlined.Download,
                variant = DesignButtonVariant.Primary,
            )
        } else {
            DesignButton(
                label = stringResource(R.string.update_skip),
                onClick = onDismiss,
                modifier = Modifier.weight(1f),
                variant = DesignButtonVariant.Secondary,
            )
            if (state.downloaded) {
                DesignButton(
                    label = stringResource(R.string.update_install),
                    onClick = onInstall,
                    modifier = Modifier.weight(1.35f),
                    icon = Icons.Outlined.Download,
                    variant = DesignButtonVariant.Primary,
                )
            } else if (errorGuide != null && errorGuide.showRetry) {
                DesignButton(
                    label = stringResource(R.string.update_retry),
                    onClick = onDownloadAndInstall,
                    modifier = Modifier.weight(1.35f),
                    icon = Icons.Outlined.Refresh,
                    variant = DesignButtonVariant.Primary,
                )
            } else if (errorGuide == null) {
                DesignButton(
                    label = stringResource(R.string.update_download_and_install),
                    onClick = onDownloadAndInstall,
                    modifier = Modifier.weight(1.35f),
                    icon = Icons.Outlined.Download,
                    variant = DesignButtonVariant.Primary,
                )
            }
        }
    }
}
