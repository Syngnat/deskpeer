package top.syngnat.deskpeer.ui.n4.screens

import android.text.format.Formatter
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.OpenInNew
import androidx.compose.material.icons.outlined.Download
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Settings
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
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.update.UpdateErrorGuide
import top.syngnat.deskpeer.core.update.UpdateUiState
import top.syngnat.deskpeer.core.update.classifyUpdateError
import top.syngnat.deskpeer.ui.design.components.Card as DesignCard
import top.syngnat.deskpeer.ui.n4.motion.N4Motion
import top.syngnat.deskpeer.ui.n4.motion.rememberN4ReducedMotion
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import kotlin.math.roundToInt
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant
import top.syngnat.deskpeer.ui.design.components.SectionLabel as DesignSectionLabel
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill

@Composable
fun N4UpdateSection(
    updateState: UpdateUiState,
    onCheckUpdate: () -> Unit,
    onOpenUpdateDialog: () -> Unit,
    onDownloadAndInstallUpdate: () -> Unit,
    onCancelUpdateDownload: () -> Unit,
    onInstallUpdate: () -> Unit,
    onOpenInstallSettings: () -> Unit,
    onOpenReleases: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val n4 = LocalN4Palette.current
    val reduced = rememberN4ReducedMotion()
    val errorGuide = updateState.error?.let {
        classifyUpdateError(it, updateState.errorDetail, hasAvailableRelease = updateState.available != null, sourceMode = updateState.sourceMode)
    }
    val expandAnim = fadeIn(N4Motion.feedbackTween(reduced)) + expandVertically(N4Motion.softSpring(reduced))
    val collapseAnim = fadeOut(N4Motion.feedbackTween(reduced)) + shrinkVertically(N4Motion.softSpring(reduced))

    val statusPill = when {
        errorGuide != null -> Triple(stringResource(R.string.update_error_badge), n4.danger, n4.dangerSoft)
        updateState.checking -> Triple(stringResource(R.string.update_checking), n4.focusRing, n4.focusRing.copy(alpha = 0.14f))
        updateState.downloading -> Triple(
            stringResource(R.string.update_progress_format, ((updateState.downloadProgress ?: 0f) * 100f).roundToInt()),
            n4.focusRing,
            n4.focusRing.copy(alpha = 0.14f),
        )
        updateState.downloaded -> Triple(stringResource(R.string.update_downloaded), n4.success, n4.successSoft)
        updateState.available != null -> Triple(
            stringResource(R.string.update_available, updateState.available.version),
            n4.focusRing,
            n4.focusRing.copy(alpha = 0.14f),
        )
        updateState.checked -> Triple(stringResource(R.string.update_latest), n4.success, n4.successSoft)
        else -> null
    }

    DesignCard(modifier = modifier, padding = N4TokensGen.SpaceS4, gap = 0.dp) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            DesignSectionLabel(
                text = stringResource(R.string.update_title),
                modifier = Modifier.weight(1f),
            )
            if (statusPill != null) {
                DesignStatusPill(
                    text = statusPill.first,
                    foregroundColor = statusPill.second,
                    backgroundColor = statusPill.third,
                    dot = false,
                )
            }
        }
        val subtitle = if (updateState.available != null && updateState.available.size > 0L) {
            val sizeLabel = Formatter.formatShortFileSize(LocalContext.current, updateState.available.size)
            stringResource(
                R.string.update_version_transition_size,
                updateState.currentVersion,
                updateState.available.version,
                sizeLabel,
            )
        } else {
            stringResource(R.string.update_current_version, updateState.currentVersion)
        }
        Text(text = subtitle, color = n4.textMuted, fontSize = N4TokensGen.TextXs)

        if (updateState.downloading) {
            Spacer(Modifier.height(N4TokensGen.SpaceS2))
            val progress = updateState.downloadProgress ?: 0f
            val progressLabel = stringResource(R.string.update_progress_accessibility)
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

        if (updateState.needsInstallPermission) {
            Spacer(Modifier.height(N4TokensGen.SpaceS2))
            val permShape = RoundedCornerShape(N4TokensGen.RadiusMd)
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(permShape)
                    .background(n4.dangerSoft, permShape)
                    .border(1.dp, n4.danger.copy(alpha = 0.30f), permShape)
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

        AnimatedVisibility(visible = errorGuide != null, enter = expandAnim, exit = collapseAnim) {
            if (errorGuide != null) {
                Column(modifier = Modifier.fillMaxWidth()) {
                    Spacer(Modifier.height(N4TokensGen.SpaceS3))
                    N4UpdateErrorPanel(guide = errorGuide)
                }
            }
        }

        Spacer(Modifier.height(N4TokensGen.SpaceS3))
        N4UpdateActionButtons(
            updateState = updateState,
            errorGuide = errorGuide,
            onCheckUpdate = onCheckUpdate,
            onOpenUpdateDialog = onOpenUpdateDialog,
            onDownloadAndInstallUpdate = onDownloadAndInstallUpdate,
            onCancelUpdateDownload = onCancelUpdateDownload,
            onInstallUpdate = onInstallUpdate,
            onOpenReleases = onOpenReleases,
        )
    }
}

@Composable
private fun N4UpdateActionButtons(
    updateState: UpdateUiState,
    errorGuide: UpdateErrorGuide?,
    onCheckUpdate: () -> Unit,
    onOpenUpdateDialog: () -> Unit,
    onDownloadAndInstallUpdate: () -> Unit,
    onCancelUpdateDownload: () -> Unit,
    onInstallUpdate: () -> Unit,
    onOpenReleases: () -> Unit,
) {
    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
    ) {
        when {
            updateState.downloaded -> {
                DesignButton(
                    label = stringResource(R.string.update_install),
                    onClick = onInstallUpdate,
                    icon = Icons.Outlined.Download,
                    variant = DesignButtonVariant.Primary,
                )
            }
            updateState.downloading -> {
                DesignButton(
                    label = stringResource(R.string.update_cancel_download),
                    onClick = onCancelUpdateDownload,
                    variant = DesignButtonVariant.Danger,
                )
            }
            errorGuide != null && !updateState.checking -> {
                if (errorGuide.showRetry) {
                    DesignButton(
                        label = stringResource(R.string.update_retry),
                        onClick = if (updateState.available != null) onDownloadAndInstallUpdate else onCheckUpdate,
                        icon = Icons.Outlined.Refresh,
                        variant = DesignButtonVariant.Primary,
                    )
                }
                if (errorGuide.showGitHubDownload) {
                    DesignButton(
                        label = stringResource(R.string.update_download_github),
                        onClick = onOpenReleases,
                        icon = Icons.AutoMirrored.Outlined.OpenInNew,
                        variant = DesignButtonVariant.Secondary,
                    )
                }
            }
            updateState.available != null -> {
                DesignButton(
                    label = stringResource(R.string.update_view_details),
                    onClick = onOpenUpdateDialog,
                    icon = Icons.Outlined.Download,
                    variant = DesignButtonVariant.Primary,
                )
            }
            else -> {
                DesignButton(
                    label = stringResource(if (updateState.checking) R.string.update_checking else R.string.update_check),
                    onClick = onCheckUpdate,
                    disabled = updateState.checking,
                    icon = Icons.Outlined.Download,
                    variant = DesignButtonVariant.Secondary,
                )
            }
        }
    }
}
