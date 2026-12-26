package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.session.AgentSessionState
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill

@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
internal fun N4AgentContextSheet(
    state: AgentSessionState,
    onRefresh: () -> Unit,
    onDismiss: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val ctx = state.workspaceContext

    LaunchedEffect(Unit) {
        onRefresh()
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
                Text(
                    text = stringResource(R.string.agent_context_title),
                    color = n4.textPrimary,
                    fontSize = N4TokensGen.TextLg,
                    fontWeight = FontWeight.Bold,
                )
                IconButton(onClick = onRefresh, enabled = !state.workspaceContextLoading) {
                    Icon(Icons.Outlined.Refresh, contentDescription = null, tint = n4.textMuted, modifier = Modifier.size(18.dp))
                }
            }

            when {
                state.workspaceContextLoading && ctx == null -> {
                    Box(modifier = Modifier.fillMaxWidth().padding(N4TokensGen.SpaceS4), contentAlignment = Alignment.Center) {
                        CircularProgressIndicator(color = n4.focusRing, strokeWidth = 2.dp)
                    }
                }
                ctx == null -> {
                    Text(
                        text = stringResource(R.string.agent_context_none),
                        color = n4.textMuted,
                        fontSize = N4TokensGen.TextSm,
                    )
                }
                else -> {
                    val cardShape = RoundedCornerShape(N4TokensGen.RadiusSm)
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(cardShape)
                            .background(n4.raisedStart, cardShape)
                            .border(1.dp, n4.divider, cardShape)
                            .padding(10.dp),
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        Text(
                            text = stringResource(R.string.agent_context_git_repo),
                            color = n4.textSecondary,
                            fontSize = N4TokensGen.TextXs,
                            fontWeight = FontWeight.SemiBold,
                        )
                        val gitLine = if (ctx.isGitRepo) {
                            "${ctx.branch.ifBlank { "HEAD" }} (${ctx.headSha.take(8)})${if (ctx.dirty) " · dirty" else ""}"
                        } else {
                            stringResource(R.string.agent_context_none)
                        }
                        Text(text = gitLine, color = n4.textPrimary, fontSize = N4TokensGen.TextXs, fontFamily = FontFamily.Monospace)
                    }

                    N4ContextChipSection(
                        title = stringResource(R.string.agent_context_rule_files),
                        items = ctx.ruleFiles.map { it.relPath.ifBlank { it.name } },
                    )
                    N4ContextChipSection(
                        title = stringResource(R.string.agent_context_mcp_servers),
                        items = ctx.mcpServerNames,
                    )
                    N4ContextChipSection(
                        title = stringResource(R.string.agent_context_skills),
                        items = ctx.skills,
                    )
                }
            }

            Spacer(Modifier.height(N4TokensGen.SpaceS4))
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun N4ContextChipSection(
    title: String,
    items: List<String>,
) {
    val n4 = LocalN4Palette.current
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Text(
            text = title,
            color = n4.textSecondary,
            fontSize = N4TokensGen.TextXs,
            fontWeight = FontWeight.SemiBold,
        )
        if (items.isEmpty()) {
            Text(text = stringResource(R.string.agent_context_none), color = n4.textMuted, fontSize = N4TokensGen.TextXs)
        } else {
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                items.forEach { item ->
                    DesignStatusPill(
                        text = item,
                        foregroundColor = n4.textPrimary,
                        backgroundColor = n4.grooveStart,
                        dot = false,
                    )
                }
            }
        }
    }
}
