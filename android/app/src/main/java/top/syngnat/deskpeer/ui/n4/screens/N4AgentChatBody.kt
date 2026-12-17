package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.ErrorOutline
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.AgentArtifact
import top.syngnat.deskpeer.core.model.AgentQuestionAnswerItem
import top.syngnat.deskpeer.core.session.AgentSessionState
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill

@Composable
internal fun N4AgentChatBody(
    agentState: AgentSessionState,
    onCopyText: (String) -> Unit,
    onRetryMessage: (String) -> Unit,
    onApprovalDecision: (String, String, String?) -> Unit,
    onQuestionAnswer: (String, List<AgentQuestionAnswerItem>, Boolean) -> Unit,
    onUndoCheckpoint: (String) -> Unit,
    onOpenDiff: () -> Unit,
    onOpenFile: (String, Int) -> Unit,
    onDownloadArtifact: (AgentArtifact) -> Unit,
    onSaveArtifact: (AgentArtifact, ByteArray) -> Unit,
    onEscalate: (String, String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val n4 = LocalN4Palette.current
    val listState = rememberLazyListState()
    val defaultLabel = stringResource(R.string.agent_default_label)
    val agentLabel = agentState.selectedAgent?.name?.ifBlank { agentState.selectedAgentId }
        ?: agentState.selectedAgentId.ifBlank { defaultLabel }

    val atBottom by remember {
        derivedStateOf {
            val info = listState.layoutInfo
            val total = info.totalItemsCount
            if (total == 0) return@derivedStateOf true
            val lastVisible = info.visibleItemsInfo.lastOrNull() ?: return@derivedStateOf true
            lastVisible.index >= total - 1 ||
                (lastVisible.index == total - 2 && lastVisible.offset + lastVisible.size <= info.viewportEndOffset + 96)
        }
    }
    val lastMsg = agentState.messages.lastOrNull()
    val lastToolOutLen = lastMsg?.tools?.sumOf { it.output.length } ?: 0
    val scrollSignal = "${agentState.messages.size}:${lastMsg?.text?.length ?: 0}:${lastMsg?.tools?.size ?: 0}:$lastToolOutLen:${lastMsg?.thinking?.length ?: 0}:${lastMsg?.pendingApproval?.id}:${lastMsg?.pendingQuestion?.id}:${lastMsg?.streaming}"
    LaunchedEffect(scrollSignal) {
        if (agentState.messages.isNotEmpty() && atBottom && !listState.isScrollInProgress) {
            listState.scrollToItem(agentState.messages.size)
        }
    }

    if (agentState.messages.isEmpty()) {
        Box(modifier = modifier.fillMaxWidth().padding(N4TokensGen.SpaceS5), contentAlignment = Alignment.Center) {
            Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2)) {
                Icon(Icons.Outlined.Terminal, contentDescription = null, tint = n4.stageAccent, modifier = Modifier.size(32.dp))
                Text(
                    text = stringResource(R.string.agent_empty_chat_title, agentLabel),
                    color = n4.stageText,
                    fontSize = N4TokensGen.TextMd,
                    fontWeight = FontWeight.SemiBold,
                    textAlign = TextAlign.Center,
                )
                if (agentState.selectedCwd.isNotBlank()) {
                    Text(
                        text = stringResource(R.string.agent_empty_chat_body, agentState.selectedCwd),
                        color = n4.stageMuted,
                        fontSize = N4TokensGen.TextSm,
                        textAlign = TextAlign.Center,
                    )
                }
                if (agentState.conversationId.isNotBlank()) {
                    Spacer(Modifier.height(4.dp))
                    DesignStatusPill(
                        text = stringResource(R.string.agent_resuming_conversation, agentState.conversationId.take(12)),
                        foregroundColor = n4.stageAccent,
                        backgroundColor = n4.stageAccent.copy(alpha = 0.16f),
                        dot = false,
                    )
                }
            }
        }
        return
    }

    LazyColumn(
        state = listState,
        modifier = modifier.fillMaxWidth(),
        contentPadding = PaddingValues(horizontal = N4TokensGen.SpaceS3, vertical = N4TokensGen.SpaceS3),
        verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS3),
    ) {
        items(agentState.messages, key = { it.id }) { msg ->
            N4AgentMessageItem(
                message = msg,
                agentLabel = agentLabel,
                canRetry = !agentState.isRunning && agentState.canSend,
                rollingBackCheckpointId = agentState.rollingBackCheckpointId,
                downloadedArtifacts = agentState.downloadedArtifacts,
                onCopyText = onCopyText,
                onRetry = { onRetryMessage(msg.id) },
                onApprovalDecision = onApprovalDecision,
                onQuestionAnswer = onQuestionAnswer,
                onUndoCheckpoint = onUndoCheckpoint,
                onOpenDiff = onOpenDiff,
                onOpenFile = onOpenFile,
                onDownloadArtifact = onDownloadArtifact,
                onSaveArtifact = onSaveArtifact,
                onEscalate = onEscalate,
            )
        }
        item(key = "__agent_chat_bottom_anchor__") {
            Spacer(Modifier.height(1.dp))
        }
    }
}

@Composable
internal fun N4AgentCatalogLoadingPane(
    agentState: AgentSessionState,
    onRetry: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val n4 = LocalN4Palette.current
    Box(modifier = modifier.fillMaxWidth().padding(N4TokensGen.SpaceS5), contentAlignment = Alignment.Center) {
        val catalogErr = agentState.catalogError?.takeIf { it.isNotBlank() }
        if (catalogErr != null && !agentState.catalogLoading) {
            Column(
                modifier = Modifier.widthIn(max = 340.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS3),
            ) {
                Icon(Icons.Outlined.ErrorOutline, contentDescription = null, tint = n4.stageDanger, modifier = Modifier.size(34.dp))
                Text(stringResource(R.string.agent_catalog_load_failed), color = n4.stageText, fontSize = N4TokensGen.TextMd, fontWeight = FontWeight.SemiBold, textAlign = TextAlign.Center)
                Text(catalogErr, color = n4.stageMuted, fontSize = N4TokensGen.TextSm, textAlign = TextAlign.Center)
                DesignButton(
                    label = stringResource(R.string.agent_catalog_retry),
                    onClick = onRetry,
                    icon = Icons.Outlined.Refresh,
                    variant = DesignButtonVariant.Primary,
                )
            }
        } else {
            Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS3)) {
                CircularProgressIndicator(color = n4.stageAccent, strokeWidth = 2.5.dp, modifier = Modifier.size(28.dp))
                Text(stringResource(R.string.agent_loading_catalog), color = n4.stageMuted, fontSize = N4TokensGen.TextSm)
            }
        }
    }
}

@Composable
internal fun N4AgentNoAgentsPane(
    catalogLoading: Boolean,
    onRefresh: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val n4 = LocalN4Palette.current
    Box(modifier = modifier.fillMaxWidth().padding(N4TokensGen.SpaceS5), contentAlignment = Alignment.Center) {
        Column(
            modifier = Modifier.widthIn(max = 340.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
        ) {
            Icon(Icons.Outlined.Terminal, contentDescription = null, tint = n4.stageMuted, modifier = Modifier.size(34.dp))
            Text(stringResource(R.string.agent_no_agents_title), color = n4.stageText, fontSize = N4TokensGen.TextMd, fontWeight = FontWeight.SemiBold)
            Text(stringResource(R.string.agent_no_agents_body), color = n4.stageMuted, fontSize = N4TokensGen.TextSm, textAlign = TextAlign.Center)
            Spacer(Modifier.height(N4TokensGen.SpaceS2))
            DesignButton(
                label = stringResource(R.string.agent_refresh_catalog),
                onClick = onRefresh,
                disabled = catalogLoading,
                icon = Icons.Outlined.Refresh,
                variant = DesignButtonVariant.Secondary,
            )
        }
    }
}
