package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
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
import androidx.compose.runtime.LaunchedEffect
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
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.session.AgentSessionState
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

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
    val firstFilePath = diff?.files?.firstOrNull()?.path
    var expandedFiles by remember(firstFilePath) {
        mutableStateOf(if (firstFilePath != null) setOf(firstFilePath) else emptySet())
    }
    var showAllLinesFiles by remember(firstFilePath) { mutableStateOf(emptySet<String>()) }
    var armedRevertPath by remember { mutableStateOf<String?>(null) }
    var armedHeaderUndo by remember(latestCheckpoint) { mutableStateOf(false) }

    LaunchedEffect(armedRevertPath) {
        if (armedRevertPath != null) {
            delay(3_000L)
            armedRevertPath = null
        }
    }
    LaunchedEffect(armedHeaderUndo) {
        if (armedHeaderUndo) {
            delay(3_000L)
            armedHeaderUndo = false
        }
    }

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
                        val undoAccent = if (armedHeaderUndo) n4.stageDanger else n4.warning
                        Row(
                            modifier = Modifier
                                .clip(cpShape)
                                .background(undoAccent.copy(alpha = 0.16f), cpShape)
                                .border(1.dp, undoAccent.copy(alpha = 0.50f), cpShape)
                                .clickable(enabled = state.rollingBackCheckpointId == null, role = Role.Button) {
                                    if (armedHeaderUndo) {
                                        armedHeaderUndo = false
                                        onRollbackCheckpoint(latestCheckpoint)
                                    } else {
                                        armedHeaderUndo = true
                                    }
                                }
                                .padding(horizontal = 8.dp, vertical = 5.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            Icon(Icons.Outlined.Undo, contentDescription = null, tint = undoAccent, modifier = Modifier.size(14.dp))
                            Text(
                                text = stringResource(
                                    if (armedHeaderUndo) R.string.agent_confirm_tap_again else R.string.agent_checkpoint_undo,
                                ),
                                color = undoAccent,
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
                    val stagedSet = remember(state.gitStatus?.stagedFiles) {
                        state.gitStatus?.stagedFiles?.toSet().orEmpty()
                    }
                    val virtualRows = remember(diff.files, expandedFiles, showAllLinesFiles, stagedSet) {
                        buildVirtualDiffRows(
                            files = diff.files,
                            expandedFiles = expandedFiles,
                            showAllLinesFiles = showAllLinesFiles,
                            stagedFiles = stagedSet,
                        )
                    }
                    LazyColumn(
                        modifier = Modifier.fillMaxWidth().heightIn(max = 380.dp),
                    ) {
                        items(
                            items = virtualRows,
                            key = { it.key },
                            contentType = { it.contentType },
                        ) { row ->
                            when (row) {
                                is N4VirtualDiffRow.FileHeader -> {
                                    Box(modifier = Modifier.padding(top = 6.dp)) {
                                        N4AgentDiffFileHeaderRow(
                                            row = row,
                                            reverting = state.revertingPath == row.file.path,
                                            armedRevert = armedRevertPath == row.file.path,
                                            gitBusy = state.gitActionBusy,
                                            onToggleExpand = {
                                                expandedFiles = if (row.expanded) {
                                                    expandedFiles - row.file.path
                                                } else {
                                                    expandedFiles + row.file.path
                                                }
                                            },
                                            onOpenFile = { onOpenFile(row.file.path) },
                                            onToggleStage = { onStageFile(row.file.path, !row.isStaged) },
                                            onTapRevert = {
                                                if (armedRevertPath == row.file.path) {
                                                    armedRevertPath = null
                                                    onRevertFile(row.file.path)
                                                } else {
                                                    armedRevertPath = row.file.path
                                                }
                                            },
                                        )
                                    }
                                }
                                is N4VirtualDiffRow.BinaryNotice -> {
                                    Text(
                                        text = stringResource(R.string.agent_diff_binary),
                                        color = n4.stageMuted,
                                        fontSize = N4TokensGen.TextXs,
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .background(n4.stageBg)
                                            .padding(10.dp),
                                    )
                                }
                                is N4VirtualDiffRow.HunkHeader -> {
                                    N4AgentDiffCodeLineRow(text = row.header, isHunkHeader = true)
                                }
                                is N4VirtualDiffRow.DiffLine -> {
                                    N4AgentDiffCodeLineRow(text = row.text, isHunkHeader = false)
                                }
                                is N4VirtualDiffRow.ShowAllLinesToggle -> {
                                    Text(
                                        text = stringResource(R.string.agent_diff_show_all_lines, row.totalLines),
                                        color = n4.stageAccent,
                                        fontSize = N4TokensGen.TextXs,
                                        fontWeight = FontWeight.SemiBold,
                                        textAlign = TextAlign.Center,
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .background(n4.stageSurface)
                                            .clickable(role = Role.Button) {
                                                showAllLinesFiles = showAllLinesFiles + row.filePath
                                            }
                                            .padding(vertical = 7.dp),
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}
