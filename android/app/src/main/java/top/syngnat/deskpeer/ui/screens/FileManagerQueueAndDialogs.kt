package top.syngnat.deskpeer.ui.screens

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.FileDownload
import androidx.compose.material.icons.outlined.FileUpload
import androidx.compose.material.icons.outlined.KeyboardArrowDown
import androidx.compose.material.icons.outlined.KeyboardArrowUp
import androidx.compose.material.icons.outlined.PlayArrow
import androidx.compose.material.icons.outlined.SwapVert
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.FileTransferPaths
import top.syngnat.deskpeer.core.model.FsRoot
import top.syngnat.deskpeer.core.session.TransferDirection
import top.syngnat.deskpeer.core.session.TransferStatus
import top.syngnat.deskpeer.core.session.TransferTask
import top.syngnat.deskpeer.ui.design.components.Field as DesignField
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant

internal sealed interface ClassicFileDialogState {
    data object None : ClassicFileDialogState
    data class NewFolder(val isRemote: Boolean) : ClassicFileDialogState
    data class Rename(val isRemote: Boolean, val path: String, val currentName: String) : ClassicFileDialogState
    data class DeleteConfirm(val isRemote: Boolean, val count: Int) : ClassicFileDialogState
}

@Composable
internal fun classicLocalizedRootLabel(root: FsRoot): String = when (root.id) {
    "all_disks" -> stringResource(R.string.files_root_all)
    "internal" -> stringResource(R.string.files_root_internal)
    "desktop" -> stringResource(R.string.files_root_desktop)
    "downloads" -> stringResource(R.string.files_root_downloads)
    "dcim" -> stringResource(R.string.files_root_dcim)
    "documents" -> stringResource(R.string.files_root_documents)
    "pictures" -> stringResource(R.string.files_root_pictures)
    "home" -> stringResource(R.string.files_root_home)
    "deskpeer_downloads" -> stringResource(R.string.files_root_deskpeer)
    else -> root.label.ifBlank { root.path }
}

@Composable
internal fun ClassicFileTransferQueueBar(
    transfers: List<TransferTask>,
    expanded: Boolean,
    canResume: Boolean = true,
    onToggleExpanded: () -> Unit,
    onCancelTransfer: (String) -> Unit,
    onResumeTransfer: (String) -> Unit = {},
    onResumeAll: () -> Unit = {},
    onClearCompleted: () -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    val activeCount = transfers.count { it.isActiveOrQueued }
    val resumableCount = transfers.count { it.canResume }
    val hasTerminal = transfers.any { it.isTerminal }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .background(p.surface)
            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom + WindowInsetsSides.Horizontal)),
    ) {
        HorizontalDivider(color = p.border, thickness = 1.dp)
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .clickable(role = Role.Button, onClick = onToggleExpanded)
                .padding(horizontal = 12.dp, vertical = 9.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Icon(
                imageVector = Icons.Outlined.SwapVert,
                contentDescription = null,
                tint = if (activeCount > 0) p.accent else p.textMuted,
                modifier = Modifier.size(16.dp),
            )
            Text(
                text = stringResource(R.string.files_queue_title),
                color = p.textPrimary,
                style = MaterialTheme.typography.labelLarge,
            )
            val summary = when {
                transfers.isEmpty() -> stringResource(R.string.files_queue_empty)
                activeCount > 0 -> stringResource(R.string.files_queue_summary_active, activeCount, transfers.size)
                resumableCount > 0 -> stringResource(R.string.files_queue_summary_paused, resumableCount, transfers.size)
                else -> stringResource(R.string.files_queue_summary_done, transfers.size)
            }
            Text(
                text = summary,
                color = if (activeCount > 0 || resumableCount > 0) p.accent else p.textMuted,
                style = MaterialTheme.typography.labelMedium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            if (resumableCount > 0) {
                Row(
                    modifier = Modifier
                        .clip(CircleShape)
                        .background(if (canResume) p.accent else p.surfaceAlt)
                        .border(1.dp, if (canResume) p.accentBorder else p.border, CircleShape)
                        .clickable(enabled = canResume, role = Role.Button, onClick = onResumeAll)
                        .padding(horizontal = 9.dp, vertical = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.PlayArrow,
                        contentDescription = null,
                        tint = if (canResume) p.accentText else p.textMuted,
                        modifier = Modifier.size(14.dp),
                    )
                    Text(
                        text = stringResource(R.string.files_queue_resume_all),
                        color = if (canResume) p.accentText else p.textMuted,
                        style = MaterialTheme.typography.labelMedium,
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            }
            if (hasTerminal) {
                Text(
                    text = stringResource(R.string.files_queue_clear_done),
                    color = p.textSecondary,
                    style = MaterialTheme.typography.labelMedium,
                    modifier = Modifier
                        .clip(CircleShape)
                        .background(p.surfaceAlt)
                        .border(1.dp, p.border, CircleShape)
                        .clickable(role = Role.Button, onClick = onClearCompleted)
                        .padding(horizontal = 9.dp, vertical = 4.dp),
                )
            }
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = stringResource(if (expanded) R.string.files_queue_collapse else R.string.files_queue_expand),
                    color = p.textSecondary,
                    style = MaterialTheme.typography.labelMedium,
                )
                Icon(
                    imageVector = if (expanded) Icons.Outlined.KeyboardArrowDown else Icons.Outlined.KeyboardArrowUp,
                    contentDescription = null,
                    tint = p.textSecondary,
                    modifier = Modifier.size(16.dp),
                )
            }
        }

        AnimatedVisibility(
            visible = expanded,
            enter = expandVertically() + fadeIn(),
            exit = shrinkVertically() + fadeOut(),
        ) {
            if (transfers.isEmpty()) {
                Text(
                    text = stringResource(R.string.files_queue_empty),
                    color = p.textMuted,
                    style = MaterialTheme.typography.labelMedium,
                    modifier = Modifier.padding(horizontal = 14.dp, vertical = 12.dp),
                )
            } else {
                LazyColumn(
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(max = 220.dp)
                        .padding(horizontal = 12.dp, vertical = 6.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    items(transfers, key = { it.id }) { task ->
                        ClassicTransferTaskRow(
                            task = task,
                            canResume = canResume,
                            onCancel = { onCancelTransfer(task.id) },
                            onResume = { onResumeTransfer(task.id) },
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun ClassicTransferTaskRow(
    task: TransferTask,
    canResume: Boolean,
    onCancel: () -> Unit,
    onResume: () -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    val shape = RoundedCornerShape(12.dp)
    val (statusRes, statusColor) = when (task.status) {
        TransferStatus.QUEUED -> R.string.files_queue_status_queued to p.textMuted
        TransferStatus.ACTIVE -> R.string.files_queue_status_active to p.accent
        TransferStatus.COMPLETED -> R.string.files_queue_status_done to p.success
        TransferStatus.CANCELED -> R.string.files_queue_status_canceled to p.warning
        TransferStatus.FAILED -> R.string.files_queue_status_failed to p.danger
    }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(p.surfaceAlt)
            .border(1.dp, p.border, shape)
            .padding(horizontal = 12.dp, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Icon(
                imageVector = if (task.direction == TransferDirection.UPLOAD) Icons.Outlined.FileUpload else Icons.Outlined.FileDownload,
                contentDescription = null,
                tint = if (task.status == TransferStatus.FAILED) p.danger else p.accent,
                modifier = Modifier.size(16.dp),
            )
            Text(
                text = task.title,
                color = p.textPrimary,
                style = MaterialTheme.typography.bodyMedium,
                fontWeight = FontWeight.Medium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            DesignStatusPill(text = stringResource(statusRes), tint = statusColor)
            if (task.canResume && canResume) {
                Row(
                    modifier = Modifier
                        .clip(CircleShape)
                        .background(p.accentSoft)
                        .border(1.dp, p.accentBorder, CircleShape)
                        .clickable(role = Role.Button, onClick = onResume)
                        .padding(horizontal = 8.dp, vertical = 3.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.PlayArrow,
                        contentDescription = null,
                        tint = p.accent,
                        modifier = Modifier.size(14.dp),
                    )
                    Text(
                        text = stringResource(R.string.files_queue_resume),
                        color = p.accent,
                        style = MaterialTheme.typography.labelMedium,
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            }
            if (task.isActiveOrQueued) {
                Icon(
                    imageVector = Icons.Outlined.Close,
                    contentDescription = stringResource(R.string.files_queue_cancel),
                    tint = p.textMuted,
                    modifier = Modifier
                        .size(20.dp)
                        .clip(CircleShape)
                        .clickable(role = Role.Button, onClick = onCancel),
                )
            }
        }
        if (task.isActiveOrQueued) {
            LinearProgressIndicator(
                progress = { task.progressFraction },
                modifier = Modifier.fillMaxWidth().height(4.dp).clip(CircleShape),
                color = p.accent,
                trackColor = p.surface,
            )
        }
        val filesCountText = if (task.fileCount > 1) {
            stringResource(R.string.files_queue_files_progress, task.completedFiles, task.fileCount)
        } else {
            ""
        }
        val meta = buildString {
            if (task.totalBytes > 0L || task.bytesTransferred > 0L) {
                append(FileTransferPaths.formatTransferBytes(task.bytesTransferred))
                if (task.totalBytes > 0L) {
                    append(" / ")
                    append(FileTransferPaths.formatTransferBytes(task.totalBytes))
                }
            }
            if (filesCountText.isNotEmpty()) {
                if (isNotEmpty()) append(" · ")
                append(filesCountText)
            }
        }
        val info = task.error?.takeIf { it.isNotBlank() } ?: meta.ifEmpty { task.detail }
        if (info.isNotBlank()) {
            Text(
                text = info,
                color = if (task.status == TransferStatus.FAILED) p.danger else p.textMuted,
                style = MaterialTheme.typography.labelMedium,
                fontFamily = if (task.status == TransferStatus.FAILED) FontFamily.Default else FontFamily.Monospace,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
internal fun ClassicFileManagerDialogHost(
    dialog: ClassicFileDialogState,
    onDismiss: () -> Unit,
    onCreateFolder: (isRemote: Boolean, name: String) -> Unit,
    onRename: (isRemote: Boolean, path: String, newName: String) -> Unit,
    onConfirmDelete: (isRemote: Boolean) -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    val shape = RoundedCornerShape(18.dp)
    when (dialog) {
        ClassicFileDialogState.None -> Unit
        is ClassicFileDialogState.NewFolder -> {
            var name by remember(dialog) { mutableStateOf("") }
            AlertDialog(
                onDismissRequest = onDismiss,
                shape = shape,
                containerColor = p.surface,
                title = { Text(stringResource(R.string.files_dialog_new_folder_title), color = p.textPrimary) },
                text = {
                    DesignField(
                        value = name,
                        onChange = { name = it },
                        label = stringResource(R.string.files_dialog_folder_name_label),
                    )
                },
                confirmButton = {
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        DesignButton(variant = DesignButtonVariant.Secondary, label = stringResource(R.string.files_dialog_cancel), onClick = onDismiss, modifier = Modifier.weight(1f))
                        DesignButton(
                            label = stringResource(R.string.files_dialog_create),
                            disabled = !(name.trim().isNotEmpty()),
                            onClick = { onCreateFolder(dialog.isRemote, name.trim()); onDismiss() },
                            modifier = Modifier.weight(1f),
                        )
                    }
                },
            )
        }
        is ClassicFileDialogState.Rename -> {
            var name by remember(dialog) { mutableStateOf(dialog.currentName) }
            AlertDialog(
                onDismissRequest = onDismiss,
                shape = shape,
                containerColor = p.surface,
                title = { Text(stringResource(R.string.files_dialog_rename_title), color = p.textPrimary) },
                text = {
                    DesignField(
                        value = name,
                        onChange = { name = it },
                        label = stringResource(R.string.files_dialog_new_name_label),
                    )
                },
                confirmButton = {
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        DesignButton(variant = DesignButtonVariant.Secondary, label = stringResource(R.string.files_dialog_cancel), onClick = onDismiss, modifier = Modifier.weight(1f))
                        DesignButton(
                            label = stringResource(R.string.files_dialog_confirm),
                            disabled = !(name.trim().isNotEmpty() && name.trim() != dialog.currentName),
                            onClick = { onRename(dialog.isRemote, dialog.path, name.trim()); onDismiss() },
                            modifier = Modifier.weight(1f),
                        )
                    }
                },
            )
        }
        is ClassicFileDialogState.DeleteConfirm -> {
            AlertDialog(
                onDismissRequest = onDismiss,
                shape = shape,
                containerColor = p.surface,
                title = { Text(stringResource(R.string.files_dialog_delete_title), color = p.textPrimary) },
                text = {
                    Text(
                        stringResource(R.string.files_dialog_delete_body, dialog.count),
                        color = p.textSecondary,
                        style = MaterialTheme.typography.bodyMedium,
                    )
                },
                confirmButton = {
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        DesignButton(variant = DesignButtonVariant.Secondary, label = stringResource(R.string.files_dialog_cancel), onClick = onDismiss, modifier = Modifier.weight(1f))
                        DesignButton(
                            label = stringResource(R.string.files_dialog_delete_confirm),
                            onClick = { onConfirmDelete(dialog.isRemote); onDismiss() },
                            modifier = Modifier.weight(1f),
                        )
                    }
                },
            )
        }
    }
}
