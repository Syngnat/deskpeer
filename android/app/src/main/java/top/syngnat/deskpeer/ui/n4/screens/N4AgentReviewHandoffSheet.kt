package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.AgentReviewFinding
import top.syngnat.deskpeer.core.model.Wire
import top.syngnat.deskpeer.core.session.AgentSessionState
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill
import top.syngnat.deskpeer.ui.design.components.Segmented as DesignSegmented
import top.syngnat.deskpeer.ui.design.components.SegmentItem

@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
internal fun N4AgentReviewHandoffSheet(
    state: AgentSessionState,
    initialTab: Int = 0,
    onHandoff: (String, String?) -> Unit,
    onCrossReview: (String?, String?) -> Unit,
    onFixSelected: (List<AgentReviewFinding>) -> Unit,
    onOpenFile: (String, Int) -> Unit,
    onDismiss: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    var activeTab by rememberSaveable(initialTab) { mutableIntStateOf(initialTab.coerceIn(0, 1)) }
    val selectableAgents = state.agents.filter { it.isSelectable }
    val otherAgents = selectableAgents.filter { it.id != state.selectedAgentId }
    var targetAgentId by rememberSaveable(state.selectedAgentId) {
        mutableStateOf(otherAgents.firstOrNull()?.id ?: selectableAgents.firstOrNull()?.id.orEmpty())
    }
    var handoffNote by rememberSaveable { mutableStateOf("") }
    var reviewerId by rememberSaveable { mutableStateOf("") }
    var reviewPrompt by rememberSaveable { mutableStateOf("") }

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
            Text(
                text = stringResource(R.string.agent_collab_title),
                color = n4.textPrimary,
                fontSize = N4TokensGen.TextLg,
                fontWeight = FontWeight.Bold,
            )
            DesignSegmented(
                items = listOf(
                    SegmentItem(label = stringResource(R.string.agent_collab_tab_handoff)),
                    SegmentItem(label = stringResource(R.string.agent_collab_tab_review)),
                ),
                selectedIndex = activeTab,
                onSelect = { activeTab = it },
            )

            if (activeTab == 0) {
                Text(stringResource(R.string.agent_handoff_target_label), color = n4.textMuted, fontSize = N4TokensGen.TextXs)
                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    (if (otherAgents.isNotEmpty()) otherAgents else selectableAgents).forEach { agent ->
                        val selected = agent.id == targetAgentId
                        val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(shape)
                                .background(if (selected) n4.stageAccent.copy(alpha = 0.14f) else n4.stageSurface, shape)
                                .border(1.dp, if (selected) n4.stageAccent else n4.stageBorder, shape)
                                .clickable { targetAgentId = agent.id }
                                .padding(horizontal = 12.dp, vertical = 9.dp),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(agent.name.ifBlank { agent.id }, color = n4.stageText, fontSize = N4TokensGen.TextSm, fontWeight = FontWeight.Medium)
                            if (agent.version.isNotBlank()) {
                                Text(agent.version, color = n4.stageMuted, fontSize = N4TokensGen.TextXs, fontFamily = FontFamily.Monospace)
                            }
                        }
                    }
                }
                OutlinedTextField(
                    value = handoffNote,
                    onValueChange = { handoffNote = it },
                    placeholder = { Text(stringResource(R.string.agent_handoff_note_placeholder), fontSize = N4TokensGen.TextSm) },
                    modifier = Modifier.fillMaxWidth(),
                    maxLines = 3,
                )
                DesignButton(
                    label = stringResource(R.string.agent_handoff_submit),
                    onClick = {
                        onHandoff(targetAgentId, handoffNote.ifBlank { null })
                        onDismiss()
                    },
                    modifier = Modifier.fillMaxWidth(),
                    disabled = !(targetAgentId.isNotBlank() && !state.handoffLoading),
                    variant = DesignButtonVariant.Primary,
                )
            } else {
                Text(stringResource(R.string.agent_review_reviewer_label), color = n4.textMuted, fontSize = N4TokensGen.TextXs)
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    val autoShape = RoundedCornerShape(N4TokensGen.RadiusSm)
                    val isAuto = reviewerId.isBlank()
                    Text(
                        text = stringResource(R.string.agent_review_auto_reviewer),
                        color = if (isAuto) n4.stageAccent else n4.stageText,
                        fontSize = N4TokensGen.TextXs,
                        modifier = Modifier
                            .clip(autoShape)
                            .background(if (isAuto) n4.stageAccent.copy(alpha = 0.16f) else n4.stageSurface, autoShape)
                            .border(1.dp, if (isAuto) n4.stageAccent else n4.stageBorder, autoShape)
                            .clickable { reviewerId = "" }
                            .padding(horizontal = 8.dp, vertical = 6.dp),
                    )
                    otherAgents.forEach { agent ->
                        val selected = reviewerId == agent.id
                        Text(
                            text = agent.name.ifBlank { agent.id },
                            color = if (selected) n4.stageAccent else n4.stageText,
                            fontSize = N4TokensGen.TextXs,
                            modifier = Modifier
                                .clip(autoShape)
                                .background(if (selected) n4.stageAccent.copy(alpha = 0.16f) else n4.stageSurface, autoShape)
                                .border(1.dp, if (selected) n4.stageAccent else n4.stageBorder, autoShape)
                                .clickable { reviewerId = agent.id }
                                .padding(horizontal = 8.dp, vertical = 6.dp),
                        )
                    }
                }
                OutlinedTextField(
                    value = reviewPrompt,
                    onValueChange = { reviewPrompt = it },
                    placeholder = { Text(stringResource(R.string.agent_review_prompt_placeholder), fontSize = N4TokensGen.TextSm) },
                    modifier = Modifier.fillMaxWidth(),
                    maxLines = 2,
                )
                DesignButton(
                    label = stringResource(if (state.reviewLoading) R.string.agent_review_running else R.string.agent_review_run),
                    onClick = { onCrossReview(reviewerId.ifBlank { null }, reviewPrompt.ifBlank { null }) },
                    modifier = Modifier.fillMaxWidth(),
                    disabled = state.reviewLoading,
                    variant = DesignButtonVariant.Primary,
                )
                if (state.reviewLoading) {
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                        CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp, color = n4.focusRing)
                        Text(stringResource(R.string.agent_review_running), color = n4.textMuted, fontSize = N4TokensGen.TextXs)
                    }
                }
                state.reviewResult?.let { review ->
                    N4ReviewFindingsSection(
                        findings = review.findings,
                        summary = review.summary,
                        onOpenFile = onOpenFile,
                        onFixSelected = { checked ->
                            onFixSelected(checked)
                            onDismiss()
                        },
                    )
                }
            }
        }
    }
}

@Composable
private fun N4ReviewFindingsSection(
    findings: List<AgentReviewFinding>,
    summary: String,
    onOpenFile: (String, Int) -> Unit,
    onFixSelected: (List<AgentReviewFinding>) -> Unit,
) {
    val n4 = LocalN4Palette.current
    val selectedIds = remember(findings) {
        mutableStateListOf<String>().apply { addAll(findings.map { it.id }) }
    }
    if (summary.isNotBlank()) {
        Text(summary, color = n4.textMuted, fontSize = N4TokensGen.TextXs)
    }
    if (findings.isEmpty()) {
        Text(stringResource(R.string.agent_review_empty), color = n4.textMuted, fontSize = N4TokensGen.TextSm)
        return
    }
    LazyColumn(
        modifier = Modifier.fillMaxWidth().heightIn(max = 260.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        items(findings, key = { it.id }) { finding ->
            val checked = finding.id in selectedIds
            val sevColor = when (finding.severity.lowercase()) {
                Wire.AGENT_REVIEW_SEVERITY_CRITICAL, Wire.AGENT_REVIEW_SEVERITY_HIGH -> n4.stageDanger
                Wire.AGENT_REVIEW_SEVERITY_MEDIUM -> n4.warning
                else -> n4.stageAccent
            }
            val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(shape)
                    .background(n4.stageSurface, shape)
                    .border(1.dp, n4.stageBorder, shape)
                    .clickable {
                        if (checked) selectedIds.remove(finding.id) else selectedIds.add(finding.id)
                    }
                    .padding(8.dp),
                verticalAlignment = Alignment.Top,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Checkbox(
                    checked = checked,
                    onCheckedChange = { on -> if (on) selectedIds.add(finding.id) else selectedIds.remove(finding.id) },
                )
                Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                        DesignStatusPill(
                            text = finding.severity.ifBlank { Wire.AGENT_REVIEW_SEVERITY_MEDIUM },
                            foregroundColor = sevColor,
                            backgroundColor = sevColor.copy(alpha = 0.16f),
                            dot = false,
                        )
                        Text(finding.title, color = n4.stageText, fontSize = N4TokensGen.TextXs, fontWeight = FontWeight.SemiBold)
                    }
                    if (finding.file.isNotBlank()) {
                        val loc = if (finding.line > 0) "${finding.file}:${finding.line}" else finding.file
                        Text(
                            text = loc,
                            color = n4.stageAccent,
                            fontSize = N4TokensGen.TextXs,
                            fontFamily = FontFamily.Monospace,
                            modifier = Modifier.clickable(role = Role.Button) {
                                onOpenFile(finding.file, finding.line.coerceAtLeast(1))
                            },
                        )
                    }
                    if (finding.detail.isNotBlank()) {
                        Text(finding.detail, color = n4.stageMuted, fontSize = N4TokensGen.TextXs)
                    }
                }
            }
        }
    }
    val checkedItems = findings.filter { it.id in selectedIds }
    DesignButton(
        label = stringResource(R.string.agent_review_fix_selected, checkedItems.size),
        onClick = { onFixSelected(checkedItems) },
        modifier = Modifier.fillMaxWidth(),
        disabled = !(checkedItems.isNotEmpty()),
        variant = DesignButtonVariant.Primary,
    )
}
