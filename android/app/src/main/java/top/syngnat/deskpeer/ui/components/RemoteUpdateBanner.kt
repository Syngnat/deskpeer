package top.syngnat.deskpeer.ui.components

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Download
import androidx.compose.material.icons.outlined.SystemUpdate
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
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
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette

@Composable
private fun phaseLabel(status: DeviceUpdateStatus): String = when (status.phase.trim().lowercase()) {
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
fun RemoteUpdateFleetBanner(
    uiState: AppUiState,
    onUpdateAll: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val summary = summarizeRemoteUpdateFleet(uiState.devices, uiState.latestKnownHostVersion)
    if (summary.outdatedCount == 0 && summary.updatingCount == 0) return
    val p = LocalDeskPeerPalette.current

    DesignCard(
        modifier = modifier.fillMaxWidth(),
        fill = p.surfaceAlt,
        borderColor = p.accentBorder,
        padding = 14.dp,
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Icon(
                imageVector = Icons.Outlined.SystemUpdate,
                contentDescription = null,
                tint = p.accent,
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
                    color = p.textPrimary,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(
                    text = subtitle,
                    color = p.textSecondary,
                    fontSize = 12.sp,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        Spacer(Modifier.height(10.dp))
        if (summary.updatableOnlineCount > 0) {
            val label = if (uiState.remoteUpdateAllBusy) {
                stringResource(R.string.remote_update_action_sending)
            } else {
                stringResource(R.string.remote_update_action_all, summary.updatableOnlineCount)
            }
            DesignButton(
                label = label,
                onClick = onUpdateAll,
                disabled = uiState.remoteUpdateAllBusy,
                icon = Icons.Outlined.Download,
                variant = DesignButtonVariant.Primary,
            )
        } else if (summary.updatingCount > 0) {
            DesignStatusPill(
                text = stringResource(R.string.remote_update_pill_updating_count, summary.updatingCount),
                tint = p.accent,
            )
        }
    }
}

@Composable
fun DeviceUpdateStatusPill(
    device: Device,
    latestHostVersion: String,
) {
    if (!device.isOwnedRemoteUpdateTarget) return
    val p = LocalDeskPeerPalette.current
    val status = device.updateStatus
    if (status != null) {
        val label = phaseLabel(status)
        if (label.isNotEmpty()) {
            val tint = when (status.phase.trim().lowercase()) {
                "failed" -> p.danger
                "up_to_date" -> p.success
                else -> p.accent
            }
            DesignStatusPill(text = label, tint = tint)
            return
        }
    }
    if (isRemoteHostOutdated(device.appVersion, latestHostVersion)) {
        val ready = device.online && device.remoteUpdateCapable
        DesignStatusPill(
            text = stringResource(if (ready) R.string.remote_update_pill_available else R.string.remote_update_pill_outdated),
            tint = if (ready) p.warning else p.textMuted,
        )
    }
}

@Composable
fun ConnectionSheetRemoteUpdateCard(
    device: Device,
    latestHostVersion: String,
    busy: Boolean,
    onTriggerUpdate: () -> Unit,
) {
    if (!device.isOwnedRemoteUpdateTarget) return
    val p = LocalDeskPeerPalette.current
    val status = device.updateStatus
    val inFlight = status?.isInFlight == true
    val outdated = isRemoteHostOutdated(device.appVersion, latestHostVersion)
    if (!outdated && status == null) return

    DesignCard(
        modifier = Modifier.fillMaxWidth(),
        fill = p.surfaceAlt,
        borderColor = p.border,
        padding = 12.dp,
    ) {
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
                color = p.textPrimary,
                fontSize = 12.sp,
                fontWeight = FontWeight.SemiBold,
                modifier = Modifier.weight(1f),
            )
            DeviceUpdateStatusPill(device = device, latestHostVersion = latestHostVersion)
        }
        val errMsg = status?.error?.trim().orEmpty()
        if (errMsg.isNotEmpty() && status?.phase?.lowercase() in setOf("failed", "skipped")) {
            Spacer(Modifier.height(6.dp))
            Text(text = errMsg, color = p.danger, fontSize = 12.sp)
        } else if (outdated && device.online && !device.remoteUpdateCapable && !inFlight) {
            Spacer(Modifier.height(6.dp))
            Text(
                text = stringResource(R.string.remote_update_needs_local_hint),
                color = p.textMuted,
                fontSize = 12.sp,
            )
        }
        if (outdated && device.online && device.remoteUpdateCapable && !inFlight) {
            Spacer(Modifier.height(8.dp))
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
