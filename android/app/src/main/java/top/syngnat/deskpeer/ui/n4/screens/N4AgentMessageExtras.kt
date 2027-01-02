package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.History
import androidx.compose.material.icons.outlined.OpenInNew
import androidx.compose.material.icons.outlined.Undo
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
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
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.delay
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.AgentEscalateHint
import top.syngnat.deskpeer.core.model.Wire
import top.syngnat.deskpeer.core.session.AgentFileRef
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@Composable
internal fun N4AgentFileRefStrip(
    refs: List<AgentFileRef>,
    onOpenFile: (String, Int) -> Unit,
) {
    if (refs.isEmpty()) return
    val n4 = LocalN4Palette.current
    val chipShape = RoundedCornerShape(N4TokensGen.RadiusSm)
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .horizontalScroll(rememberScrollState()),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        refs.forEach { ref ->
            Row(
                modifier = Modifier
                    .clip(chipShape)
                    .background(n4.stageRaised, chipShape)
                    .border(1.dp, n4.stageBorder, chipShape)
                    .clickable(role = Role.Button) { onOpenFile(ref.path, ref.line) }
                    .padding(horizontal = 7.dp, vertical = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Icon(Icons.Outlined.Description, contentDescription = null, tint = n4.stageAccent, modifier = Modifier.size(12.dp))
                Text(
                    text = ref.raw,
                    color = n4.stageAccent,
                    fontSize = N4TokensGen.TextXs,
                    fontFamily = FontFamily.Monospace,
                )
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun N4AgentCheckpointRow(
    checkpointId: String,
    changedFiles: Int,
    additions: Int,
    deletions: Int,
    rollingBack: Boolean,
    onUndoTurn: () -> Unit,
    onOpenDiff: () -> Unit,
) {
    if (checkpointId.isBlank() && changedFiles <= 0) return
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    var armedUndo by remember(checkpointId) { mutableStateOf(false) }
    LaunchedEffect(armedUndo) {
        if (armedUndo) {
            delay(3_000L)
            armedUndo = false
        }
    }
    FlowRow(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        if (changedFiles > 0) {
            Text(
                text = stringResource(R.string.agent_diff_summary, changedFiles, additions, deletions),
                color = n4.stageAccent,
                fontSize = N4TokensGen.TextXs,
                fontFamily = FontFamily.Monospace,
                modifier = Modifier
                    .clip(shape)
                    .background(n4.stageRaised, shape)
                    .border(1.dp, n4.stageBorder, shape)
                    .clickable(role = Role.Button, onClick = onOpenDiff)
                    .padding(horizontal = 7.dp, vertical = 4.dp),
            )
        }
        if (checkpointId.isNotBlank()) {
            Row(
                modifier = Modifier
                    .clip(shape)
                    .background(n4.stageRaised, shape)
                    .border(1.dp, n4.stageBorder, shape)
                    .padding(horizontal = 7.dp, vertical = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Icon(Icons.Outlined.History, contentDescription = null, tint = n4.stageMuted, modifier = Modifier.size(12.dp))
                Text(
                    text = stringResource(R.string.agent_checkpoint_chip, checkpointId.take(8)),
                    color = n4.stageMuted,
                    fontSize = N4TokensGen.TextXs,
                    fontFamily = FontFamily.Monospace,
                )
            }
            val undoColor = if (armedUndo) n4.stageDanger else n4.warning
            val undoLabelRes = when {
                rollingBack -> R.string.agent_checkpoint_undoing
                armedUndo -> R.string.agent_confirm_tap_again
                else -> R.string.agent_checkpoint_undo
            }
            Row(
                modifier = Modifier
                    .clip(shape)
                    .background(undoColor.copy(alpha = 0.16f), shape)
                    .border(1.dp, undoColor.copy(alpha = 0.48f), shape)
                    .clickable(enabled = !rollingBack, role = Role.Button) {
                        if (armedUndo) {
                            armedUndo = false
                            onUndoTurn()
                        } else {
                            armedUndo = true
                        }
                    }
                    .padding(horizontal = 7.dp, vertical = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Icon(Icons.Outlined.Undo, contentDescription = null, tint = undoColor, modifier = Modifier.size(12.dp))
                Text(
                    text = stringResource(undoLabelRes),
                    color = undoColor,
                    fontSize = N4TokensGen.TextXs,
                    fontWeight = FontWeight.SemiBold,
                )
            }
        }
    }
}

@Composable
internal fun N4AgentEscalateHintChip(
    hint: AgentEscalateHint,
    onEscalate: (String, String) -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val labelRes = when (hint.target.trim().lowercase()) {
        Wire.AGENT_ESCALATE_FILES -> R.string.agent_escalate_files
        Wire.AGENT_ESCALATE_SHELL -> R.string.agent_escalate_shell
        else -> R.string.agent_escalate_desktop
    }
    Row(
        modifier = Modifier
            .clip(shape)
            .background(n4.stageAccent.copy(alpha = 0.14f), shape)
            .border(1.dp, n4.stageAccent.copy(alpha = 0.45f), shape)
            .clickable(role = Role.Button) { onEscalate(hint.target, hint.cwd) }
            .padding(horizontal = 9.dp, vertical = 5.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        Icon(Icons.Outlined.OpenInNew, contentDescription = null, tint = n4.stageAccent, modifier = Modifier.size(13.dp))
        Text(
            text = stringResource(R.string.agent_escalate_hint_action, stringResource(labelRes)),
            color = n4.stageAccent,
            fontSize = N4TokensGen.TextXs,
            fontWeight = FontWeight.SemiBold,
        )
    }
}

@Composable
internal fun N4AgentCodeBlockView(
    language: String,
    code: String,
    onCopy: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(n4.stageBg, shape)
            .border(1.dp, n4.stageBorder, shape),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .background(n4.stageRaised)
                .padding(horizontal = N4TokensGen.SpaceS2, vertical = 5.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Text(
                text = language.ifBlank { stringResource(R.string.agent_code_block) },
                color = n4.stageMuted,
                fontSize = N4TokensGen.TextXs,
                fontFamily = FontFamily.Monospace,
            )
            N4AgentCopyButton(onClick = onCopy)
        }
        SelectionContainer {
            Text(
                text = code,
                color = n4.stageText,
                fontSize = N4TokensGen.TextXs,
                fontFamily = FontFamily.Monospace,
                lineHeight = 17.sp,
                modifier = Modifier
                    .fillMaxWidth()
                    .horizontalScroll(rememberScrollState())
                    .padding(N4TokensGen.SpaceS2),
            )
        }
    }
}

@Composable
internal fun N4AgentCopyButton(onClick: () -> Unit) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusXs)
    Row(
        modifier = Modifier
            .clip(shape)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 6.dp, vertical = 2.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Icon(Icons.Outlined.ContentCopy, contentDescription = null, tint = n4.stageMuted, modifier = Modifier.size(13.dp))
        Text(stringResource(R.string.agent_copy), color = n4.stageMuted, fontSize = N4TokensGen.TextXs)
    }
}
