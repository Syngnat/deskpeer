package top.syngnat.deskpeer.ui.n4.screens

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
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.FileDownload
import androidx.compose.material.icons.outlined.FileUpload
import androidx.compose.material.icons.outlined.KeyboardArrowDown
import androidx.compose.material.icons.outlined.KeyboardArrowUp
import androidx.compose.material.icons.outlined.PlayArrow
import androidx.compose.material.icons.outlined.SwapVert
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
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
import top.syngnat.deskpeer.core.session.TransferDirection
import top.syngnat.deskpeer.core.session.TransferStatus
import top.syngnat.deskpeer.core.session.TransferTask
import top.syngnat.deskpeer.ui.n4.motion.N4Motion
import top.syngnat.deskpeer.ui.n4.motion.rememberN4ReducedMotion
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill

@Composable
internal fun N4FileTransferQueueBar(
    transfers: List<TransferTask>,
    expanded: Boolean,
    canResume: Boolean = true,
    onToggleExpanded: () -> Unit,
    onCancelTransfer: (String) -> Unit,
    onResumeTransfer: (String) -> Unit = {},
    onResumeAll: () -> Unit = {},
    onClearCompleted: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val reduced = rememberN4ReducedMotion()
    val activeCount = transfers.count { it.isActiveOrQueued }
    val resumableCount = transfers.count { it.canResume }
    val hasTerminal = transfers.any { it.isTerminal }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .background(n4.heroStart)
            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom + WindowInsetsSides.Horizontal)),
    ) {
        HorizontalDivider(color = n4.divider, thickness = 1.dp)
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .clickable(role = Role.Button, onClick = onToggleExpanded)
                .padding(horizontal = N4TokensGen.SpaceS3, vertical = N4TokensGen.SpaceS2),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
        ) {
            Icon(
                imageVector = Icons.Outlined.SwapVert,
                contentDescription = null,
                tint = if (activeCount > 0) n4.focusRing else n4.textMuted,
                modifier = Modifier.size(16.dp),
            )
            Text(
                text = stringResource(R.string.files_queue_title),
                color = n4.textPrimary,
                fontSize = N4TokensGen.TextSm,
                fontWeight = FontWeight.SemiBold,
            )
            val summary = when {
                transfers.isEmpty() -> stringResource(R.string.files_queue_empty)
                activeCount > 0 -> stringResource(R.string.files_queue_summary_active, activeCount, transfers.size)
                resumableCount > 0 -> stringResource(R.string.files_queue_summary_paused, resumableCount, transfers.size)
                else -> stringResource(R.string.files_queue_summary_done, transfers.size)
            }
            Text(
                text = summary,
                color = if (activeCount > 0 || resumableCount > 0) n4.focusRing else n4.textMuted,
                fontSize = N4TokensGen.TextXs,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            if (resumableCount > 0) {
                val resumeShape = RoundedCornerShape(N4TokensGen.RadiusSm)
                Row(
                    modifier = Modifier
                        .clip(resumeShape)
                        .background(if (canResume) n4.primaryStart else n4.grooveStart, resumeShape)
                        .border(1.dp, if (canResume) n4.primaryStart else n4.divider, resumeShape)
                        .clickable(enabled = canResume, role = Role.Button, onClick = onResumeAll)
                        .padding(horizontal = N4TokensGen.SpaceS2, vertical = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.PlayArrow,
                        contentDescription = null,
                        tint = if (canResume) n4.textOnPrimary else n4.textMuted,
                        modifier = Modifier.size(14.dp),
                    )
                    Text(
                        text = stringResource(R.string.files_queue_resume_all),
                        color = if (canResume) n4.textOnPrimary else n4.textMuted,
                        fontSize = N4TokensGen.TextXs,
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            }
            if (hasTerminal) {
                val pillShape = RoundedCornerShape(N4TokensGen.RadiusSm)
                Text(
                    text = stringResource(R.string.files_queue_clear_done),
                    color = n4.textSecondary,
                    fontSize = N4TokensGen.TextXs,
                    fontWeight = FontWeight.Medium,
                    modifier = Modifier
                        .clip(pillShape)
                        .background(n4.grooveStart, pillShape)
                        .border(1.dp, n4.divider, pillShape)
                        .clickable(role = Role.Button, onClick = onClearCompleted)
                        .padding(horizontal = N4TokensGen.SpaceS2, vertical = 4.dp),
                )
            }
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = stringResource(if (expanded) R.string.files_queue_collapse else R.string.files_queue_expand),
                    color = n4.textSecondary,
                    fontSize = N4TokensGen.TextXs,
                    fontWeight = FontWeight.Medium,
                )
                Icon(
                    imageVector = if (expanded) Icons.Outlined.KeyboardArrowDown else Icons.Outlined.KeyboardArrowUp,
                    contentDescription = null,
                    tint = n4.textSecondary,
                    modifier = Modifier.size(16.dp),
                )
            }
        }

        AnimatedVisibility(
            visible = expanded,
            enter = expandVertically(N4Motion.softSpring(reduced)) + fadeIn(N4Motion.feedbackTween(reduced)),
            exit = shrinkVertically(N4Motion.softSpring(reduced)) + fadeOut(N4Motion.feedbackTween(reduced)),
        ) {
            if (transfers.isEmpty()) {
                Text(
                    text = stringResource(R.string.files_queue_empty),
                    color = n4.textMuted,
                    fontSize = N4TokensGen.TextXs,
                    modifier = Modifier.padding(horizontal = N4TokensGen.SpaceS4, vertical = N4TokensGen.SpaceS3),
                )
            } else {
                LazyColumn(
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(max = 220.dp)
                        .padding(horizontal = N4TokensGen.SpaceS3, vertical = N4TokensGen.SpaceS1),
                    verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
                ) {
                    items(transfers, key = { it.id }) { task ->
                        N4TransferTaskRow(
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
private fun N4TransferTaskRow(
    task: TransferTask,
    canResume: Boolean,
    onCancel: () -> Unit,
    onResume: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val (statusLabelRes, statusFg, statusBg) = when (task.status) {
        TransferStatus.QUEUED -> Triple(R.string.files_queue_status_queued, n4.textSecondary, n4.grooveStart)
        TransferStatus.ACTIVE -> Triple(R.string.files_queue_status_active, n4.focusRing, n4.thumbStart)
        TransferStatus.COMPLETED -> Triple(R.string.files_queue_status_done, n4.success, n4.successSoft)
        TransferStatus.CANCELED -> Triple(R.string.files_queue_status_canceled, n4.warning, n4.warningSoft)
        TransferStatus.FAILED -> Triple(R.string.files_queue_status_failed, n4.danger, n4.dangerSoft)
    }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(n4.raisedStart, shape)
            .border(1.dp, n4.divider, shape)
            .padding(horizontal = N4TokensGen.SpaceS3, vertical = N4TokensGen.SpaceS2),
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
        ) {
            Icon(
                imageVector = if (task.direction == TransferDirection.UPLOAD) Icons.Outlined.FileUpload else Icons.Outlined.FileDownload,
                contentDescription = null,
                tint = if (task.status == TransferStatus.FAILED) n4.danger else n4.focusRing,
                modifier = Modifier.size(16.dp),
            )
            Text(
                text = task.title,
                color = n4.textPrimary,
                fontSize = N4TokensGen.TextSm,
                fontWeight = FontWeight.Medium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            DesignStatusPill(
                text = stringResource(statusLabelRes),
                foregroundColor = statusFg,
                backgroundColor = statusBg,
                dot = false,
            )
            if (task.canResume && canResume) {
                val btnShape = RoundedCornerShape(N4TokensGen.RadiusSm)
                Row(
                    modifier = Modifier
                        .clip(btnShape)
                        .background(n4.thumbStart, btnShape)
                        .border(1.dp, n4.focusRing, btnShape)
                        .clickable(role = Role.Button, onClick = onResume)
                        .padding(horizontal = N4TokensGen.SpaceS2, vertical = 3.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.PlayArrow,
                        contentDescription = null,
                        tint = n4.focusRing,
                        modifier = Modifier.size(14.dp),
                    )
                    Text(
                        text = stringResource(R.string.files_queue_resume),
                        color = n4.focusRing,
                        fontSize = N4TokensGen.TextXs,
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            }
            if (task.isActiveOrQueued) {
                Icon(
                    imageVector = Icons.Outlined.Close,
                    contentDescription = stringResource(R.string.files_queue_cancel),
                    tint = n4.textMuted,
                    modifier = Modifier
                        .size(20.dp)
                        .clip(RoundedCornerShape(N4TokensGen.RadiusXs))
                        .clickable(role = Role.Button, onClick = onCancel),
                )
            }
        }
        if (task.isActiveOrQueued) {
            LinearProgressIndicator(
                progress = { task.progressFraction },
                modifier = Modifier.fillMaxWidth().height(4.dp).clip(RoundedCornerShape(N4TokensGen.RadiusPill)),
                color = n4.focusRing,
                trackColor = n4.grooveStart,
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
        val errOrMeta = task.error?.takeIf { it.isNotBlank() } ?: meta.ifEmpty { task.detail }
        if (errOrMeta.isNotBlank()) {
            Text(
                text = errOrMeta,
                color = if (task.status == TransferStatus.FAILED) n4.danger else n4.textMuted,
                fontSize = N4TokensGen.TextXs,
                fontFamily = if (task.status == TransferStatus.FAILED) FontFamily.Default else FontFamily.Monospace,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}
