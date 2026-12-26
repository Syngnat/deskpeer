package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Undo
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.AgentGitDiff
import top.syngnat.deskpeer.core.model.AgentGitFileDiff
import top.syngnat.deskpeer.core.session.AgentSessionState
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun N4AgentDiffSheet(
    state: AgentSessionState,
    onRefresh: () -> Unit,
    onRevertFile: (String) -> Unit,
    onStageFile: (String, Boolean) -> Unit = { _, _ -> },
    onStageAll: () -> Unit = {},
    onUnstageAll: () -> Unit = {},
    onCommit: (String) -> Unit = {},
    onCheckoutBranch: (String, Boolean) -> Unit = { _, _ -> },
    onOpenFile: (String) -> Unit,
    onRollbackCheckpoint: (String) -> Unit,
    onDismiss: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val diff = state.gitDiff
    val latestCheckpoint = state.messages.lastOrNull { it.checkpointId.isNotBlank() }?.checkpointId.orEmpty()

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = n4.heroStart,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = N4TokensGen.SpaceS4, vertical = N4TokensGen.SpaceS2),
            verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS3),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        text = stringResource(R.string.agent_diff_title),
                        color = n4.textPrimary,
                        fontSize = N4TokensGen.TextLg,
                        fontWeight = FontWeight.Bold,
                    )
                    if (diff != null && diff.isGitRepo) {
                        val branch = diff.branch.ifBlank { "HEAD" }
                        val summary = stringResource(
                            R.string.agent_diff_summary,
                            diff.totalFiles,
                            diff.totalAdditions,
                            diff.totalDeletions,
                        )
                        Text(
                            text = "$branch · $summary",
                            color = n4.textMuted,
                            fontSize = N4TokensGen.TextXs,
                            fontFamily = FontFamily.Monospace,
                        )
                    }
                }
                Row(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    if (latestCheckpoint.isNotBlank()) {
                        val cpShape = RoundedCornerShape(N4TokensGen.RadiusSm)
                        Row(
                            modifier = Modifier
                                .clip(cpShape)
                                .background(n4.warningSoft, cpShape)
                                .border(1.dp, n4.warning.copy(alpha = 0.45f), cpShape)
                                .clickable(enabled = state.rollingBackCheckpointId == null, role = Role.Button) {
                                    onRollbackCheckpoint(latestCheckpoint)
                                }
                                .padding(horizontal = 8.dp, vertical = 5.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            Icon(Icons.Outlined.Undo, contentDescription = null, tint = n4.warning, modifier = Modifier.size(14.dp))
                            Text(
                                text = stringResource(R.string.agent_checkpoint_undo),
                                color = n4.warning,
                                fontSize = N4TokensGen.TextXs,
                                fontWeight = FontWeight.SemiBold,
                            )
                        }
                    }
                    if (state.gitDiffLoading) {
                        CircularProgressIndicator(modifier = Modifier.size(18.dp), strokeWidth = 2.dp, color = n4.focusRing)
                    } else {
                        Icon(
                            imageVector = Icons.Outlined.Refresh,
                            contentDescription = null,
                            tint = n4.textMuted,
                            modifier = Modifier
                                .size(22.dp)
                                .clickable(role = Role.Button, onClick = onRefresh),
                        )
                    }
                }
            }

            when {
                diff == null && state.gitDiffLoading -> {
                    Box(modifier = Modifier.fillMaxWidth().padding(N4TokensGen.SpaceS5), contentAlignment = Alignment.Center) {
                        CircularProgressIndicator(color = n4.focusRing, strokeWidth = 2.dp)
                    }
                }
                diff != null && !diff.isGitRepo -> {
                    Text(
                        text = stringResource(R.string.agent_diff_not_git),
                        color = n4.textMuted,
                        fontSize = N4TokensGen.TextSm,
                        modifier = Modifier.padding(bottom = N4TokensGen.SpaceS4),
                    )
                }
                diff == null || diff.files.isEmpty() -> {
                    Text(
                        text = stringResource(R.string.agent_diff_empty),
                        color = n4.textMuted,
                        fontSize = N4TokensGen.TextSm,
                        modifier = Modifier.padding(bottom = N4TokensGen.SpaceS4),
                    )
                }
                else -> {
                    if (diff.isGitRepo) {
                        N4AgentGitActionsPanel(
                            state = state,
                            onStageAll = onStageAll,
                            onUnstageAll = onUnstageAll,
                            onCommit = onCommit,
                            onCheckoutBranch = onCheckoutBranch,
                        )
                    }
                    LazyColumn(
                        modifier = Modifier.fillMaxWidth().heightIn(max = 360.dp),
                        verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
                    ) {
                        items(diff.files, key = { it.path }) { file ->
                            N4AgentDiffFileCard(
                                file = file,
                                reverting = state.revertingPath == file.path,
                                onStage = { onStageFile(file.path, true) },
                                onRevert = { onRevertFile(file.path) },
                                onOpenFile = { onOpenFile(file.path) },
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun N4AgentDiffFileCard(
    file: AgentGitFileDiff,
    reverting: Boolean,
    onStage: () -> Unit,
    onRevert: () -> Unit,
    onOpenFile: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val statusColor = when (file.status.uppercase()) {
        "A", "?" -> n4.success
        "D" -> n4.stageDanger
        else -> n4.warning
    }
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(n4.stageSurface, shape)
            .border(1.dp, n4.stageBorder, shape),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .background(n4.stageRaised)
                .padding(horizontal = 10.dp, vertical = 7.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            DesignStatusPill(
                text = file.status.ifBlank { "M" },
                foregroundColor = statusColor,
                backgroundColor = statusColor.copy(alpha = 0.16f),
                dot = false,
            )
            Text(
                text = file.path,
                color = n4.stageAccent,
                fontSize = N4TokensGen.TextXs,
                fontFamily = FontFamily.Monospace,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier
                    .weight(1f)
                    .clickable(role = Role.Button, onClick = onOpenFile),
            )
            Text(
                text = "+${file.additions} -${file.deletions}",
                color = n4.stageMuted,
                fontSize = N4TokensGen.TextXs,
                fontFamily = FontFamily.Monospace,
            )
            val revShape = RoundedCornerShape(N4TokensGen.RadiusXs)
            Text(
                text = stringResource(R.string.agent_git_stage_file),
                color = n4.stageAccent,
                fontSize = N4TokensGen.TextXs,
                fontWeight = FontWeight.Medium,
                modifier = Modifier
                    .clip(revShape)
                    .background(n4.stageAccent.copy(alpha = 0.14f), revShape)
                    .clickable(role = Role.Button, onClick = onStage)
                    .padding(horizontal = 6.dp, vertical = 3.dp),
            )
            Text(
                text = stringResource(if (reverting) R.string.agent_diff_reverting else R.string.agent_diff_revert),
                color = n4.stageDanger,
                fontSize = N4TokensGen.TextXs,
                fontWeight = FontWeight.Medium,
                modifier = Modifier
                    .clip(revShape)
                    .background(n4.stageDanger.copy(alpha = 0.14f), revShape)
                    .clickable(enabled = !reverting, role = Role.Button, onClick = onRevert)
                    .padding(horizontal = 6.dp, vertical = 3.dp),
            )
        }
        if (file.binary) {
            Text(
                text = stringResource(R.string.agent_diff_binary),
                color = n4.stageMuted,
                fontSize = N4TokensGen.TextXs,
                modifier = Modifier.padding(10.dp),
            )
        } else {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(n4.stageBg)
                    .horizontalScroll(rememberScrollState())
                    .padding(vertical = 6.dp),
            ) {
                file.hunks.forEach { hunk ->
                    if (hunk.header.isNotBlank()) {
                        Text(
                            text = hunk.header,
                            color = n4.stageAccent,
                            fontSize = N4TokensGen.TextXs,
                            fontFamily = FontFamily.Monospace,
                            modifier = Modifier.padding(horizontal = 8.dp, vertical = 2.dp),
                        )
                    }
                    hunk.lines.forEach { line ->
                        val bg = when {
                            line.startsWith("+") -> n4.success.copy(alpha = 0.16f)
                            line.startsWith("-") -> n4.stageDanger.copy(alpha = 0.16f)
                            else -> Color.Transparent
                        }
                        val fg = when {
                            line.startsWith("+") -> n4.success
                            line.startsWith("-") -> n4.stageDanger
                            else -> n4.stageText
                        }
                        Text(
                            text = line,
                            color = fg,
                            fontSize = N4TokensGen.TextXs,
                            fontFamily = FontFamily.Monospace,
                            lineHeight = 16.sp,
                            modifier = Modifier
                                .fillMaxWidth()
                                .background(bg)
                                .padding(horizontal = 8.dp, vertical = 1.dp),
                        )
                    }
                }
            }
        }
    }
}
