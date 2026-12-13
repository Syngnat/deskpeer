package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Download
import androidx.compose.material.icons.outlined.SystemUpdate
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.AppUiState
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.Device
import top.syngnat.deskpeer.core.model.DeviceUpdateStatus
import top.syngnat.deskpeer.core.update.isRemoteHostOutdated
import top.syngnat.deskpeer.core.update.summarizeRemoteUpdateFleet
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant
import top.syngnat.deskpeer.ui.design.components.Card as DesignCard
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@Composable
internal fun remoteUpdatePhaseLabel(status: DeviceUpdateStatus): String = when (status.phase.trim().lowercase()) {
    "queued" -> stringResource(R.string.remote_update_phase_queued)
    "checking" -> stringResource(R.string.remote_update_phase_checking)
    "downloading" -> if (status.progress > 0) {
        stringResource(R.string.remote_update_phase_downloading_pct, status.progress)
    } else {
        stringResource(R.string.remote_update_phase_downloading)
    }
    "installing" -> stringResource(R.string.remote_update_phase_installing)
    "restarting" -> stringResource(R.string.remote_update_phase_restarting)
    "up_to_date" -> stringResource(R.string.remote_update_phase_up_to_date)
    "skipped" -> stringResource(R.string.remote_update_phase_skipped)
    "failed" -> stringResource(R.string.remote_update_phase_failed)
    else -> ""
}

@Composable
fun N4RemoteUpdateFleetBanner(
    uiState: AppUiState,
    onUpdateAll: () -> Unit,
) {
    val summary = summarizeRemoteUpdateFleet(uiState.devices, uiState.latestKnownHostVersion)
    if (summary.outdatedCount == 0 && summary.updatingCount == 0) return
    val n4 = LocalN4Palette.current

    DesignCard(padding = N4TokensGen.SpaceS4, gap = N4TokensGen.SpaceS3) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS3),
        ) {
            Icon(
                imageVector = Icons.Outlined.SystemUpdate,
                contentDescription = null,
                tint = n4.warning,
                modifier = Modifier.size(22.dp),
            )
            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                val title = when {
                    summary.outdatedCount > 0 && summary.targetVersion.isNotEmpty() ->
                        stringResource(R.string.remote_update_banner_title_version, summary.outdatedCount, summary.targetVersion)
                    summary.outdatedCount > 0 ->
                        stringResource(R.string.remote_update_banner_title, summary.outdatedCount)
                    else ->
                        stringResource(R.string.remote_update_banner_updating_title, summary.updatingCount)
                }
                val subtitle = when {
                    summary.updatingCount > 0 && summary.updatableOnlineCount > 0 ->
                        stringResource(R.string.remote_update_banner_sub_mixed, summary.updatingCount, summary.updatableOnlineCount)
                    summary.updatingCount > 0 ->
                        stringResource(R.string.remote_update_banner_sub_reconnecting)
                    summary.updatableOnlineCount < summary.outdatedCount ->
                        stringResource(R.string.remote_update_banner_sub_partial, summary.updatableOnlineCount)
                    else ->
                        stringResource(R.string.remote_update_banner_sub_all_ready)
                }
                Text(
                    text = title,
                    color = n4.textPrimary,
                    fontSize = N4TokensGen.TextSm,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(
                    text = subtitle,
                    color = n4.textSecondary,
                    fontSize = N4TokensGen.TextXs,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        if (summary.updatableOnlineCount > 0) {
            val actionLabel = if (uiState.remoteUpdateAllBusy) {
                stringResource(R.string.remote_update_action_sending)
            } else {
                stringResource(R.string.remote_update_action_all, summary.updatableOnlineCount)
            }
            DesignButton(
                label = actionLabel,
                onClick = onUpdateAll,
                disabled = uiState.remoteUpdateAllBusy,
                icon = Icons.Outlined.Download,
                variant = DesignButtonVariant.Primary,
            )
        } else if (summary.updatingCount > 0) {
            DesignStatusPill(
                text = stringResource(R.string.remote_update_pill_updating_count, summary.updatingCount),
                foregroundColor = n4.warning,
                backgroundColor = n4.warningSoft,
                dotColor = n4.warning,
            )
        }
    }
}

@Composable
fun N4DeviceUpdateBadge(
    device: Device,
    latestHostVersion: String,
) {
    if (!device.isOwnedRemoteUpdateTarget) return
    val n4 = LocalN4Palette.current
    val status = device.updateStatus
    if (status != null) {
        val label = remoteUpdatePhaseLabel(status)
        if (label.isNotEmpty()) {
            val phase = status.phase.trim().lowercase()
            val fg = when (phase) {
                "failed" -> n4.danger
                "up_to_date" -> n4.success
                else -> n4.warning
            }
            val bg = when (phase) {
                "failed" -> n4.dangerSoft
                "up_to_date" -> n4.successSoft
                else -> n4.warningSoft
            }
            DesignStatusPill(
                text = label,
                foregroundColor = fg,
                backgroundColor = bg,
                dotColor = if (status.isInFlight) fg else null,
            )
            return
        }
    }
    if (isRemoteHostOutdated(device.appVersion, latestHostVersion)) {
        val ready = device.online && device.remoteUpdateCapable
        DesignStatusPill(
            text = stringResource(if (ready) R.string.remote_update_pill_available else R.string.remote_update_pill_outdated),
            foregroundColor = if (ready) n4.warning else n4.textMuted,
            backgroundColor = if (ready) n4.warningSoft else n4.grooveStart,
            dotColor = if (ready) n4.warning else null,
        )
    }
}

@Composable
fun N4ConnectionSheetRemoteUpdateCard(
    device: Device,
    latestHostVersion: String,
    busy: Boolean,
    onTriggerUpdate: () -> Unit,
) {
    if (!device.isOwnedRemoteUpdateTarget) return
    val n4 = LocalN4Palette.current
    val status = device.updateStatus
    val inFlight = status?.isInFlight == true
    val outdated = isRemoteHostOutdated(device.appVersion, latestHostVersion)
    if (!outdated && status == null) return

    DesignCard(padding = N4TokensGen.SpaceS3, gap = N4TokensGen.SpaceS2) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            val verText = if (device.appVersion.isNotBlank()) {
                "v${device.appVersion}"
            } else {
                stringResource(R.string.remote_update_host_version_legacy)
            }
            val summaryText = if (outdated && latestHostVersion.isNotBlank()) {
                "$verText → v$latestHostVersion"
            } else {
                verText
            }
            Text(
                text = "${stringResource(R.string.remote_update_host_version_label)} · $summaryText",
                color = n4.textPrimary,
                fontSize = N4TokensGen.TextXs,
                fontWeight = FontWeight.SemiBold,
                modifier = Modifier.weight(1f),
            )
            N4DeviceUpdateBadge(device = device, latestHostVersion = latestHostVersion)
        }
        val errMsg = status?.error?.trim().orEmpty()
        if (errMsg.isNotEmpty() && status?.phase?.lowercase() in setOf("failed", "skipped")) {
            Text(text = errMsg, color = n4.danger, fontSize = N4TokensGen.TextXs)
        } else if (outdated && device.online && !device.remoteUpdateCapable && !inFlight) {
            Text(
                text = stringResource(R.string.remote_update_needs_local_hint),
                color = n4.textMuted,
                fontSize = N4TokensGen.TextXs,
            )
        }
        if (outdated && device.online && device.remoteUpdateCapable && !inFlight) {
            val btnLabel = if (latestHostVersion.isNotBlank()) {
                stringResource(R.string.remote_update_action_single_version, latestHostVersion)
            } else {
                stringResource(R.string.remote_update_action_single)
            }
            DesignButton(
                label = if (busy) stringResource(R.string.remote_update_action_sending) else btnLabel,
                onClick = onTriggerUpdate,
                disabled = busy,
                icon = Icons.Outlined.Download,
                variant = DesignButtonVariant.Secondary,
            )
        }
    }
}
