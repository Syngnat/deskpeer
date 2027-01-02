package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.ErrorOutline
import androidx.compose.material.icons.outlined.KeyboardArrowDown
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.AgentArtifact
import top.syngnat.deskpeer.core.model.AgentHistoryItem
import top.syngnat.deskpeer.core.model.AgentQuestionAnswerItem
import top.syngnat.deskpeer.core.session.AgentMessageRole
import top.syngnat.deskpeer.core.session.AgentSessionState
import top.syngnat.deskpeer.core.session.currentAgentConversationTitle
import top.syngnat.deskpeer.core.session.findBackgroundNeedsYouConversation
import top.syngnat.deskpeer.core.session.sanitizeAgentConversationTitle
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill

private fun isChatListNearBottom(listState: LazyListState): Boolean {
    val info = listState.layoutInfo
    val total = info.totalItemsCount
    if (total <= 1) return true
    val lastVisible = info.visibleItemsInfo.lastOrNull() ?: return true
    return lastVisible.index >= total - 1 ||
        (lastVisible.index == total - 2 && lastVisible.offset + lastVisible.size <= info.viewportEndOffset + 72)
}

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
    onSwitchConversation: (AgentHistoryItem) -> Unit = {},
    modifier: Modifier = Modifier,
) {
    val n4 = LocalN4Palette.current
    val listState = rememberLazyListState()
    val scrollScope = rememberCoroutineScope()
    val defaultLabel = stringResource(R.string.agent_default_label)
    val agentLabel = agentState.selectedAgent?.name?.ifBlank { agentState.selectedAgentId }
        ?: agentState.selectedAgentId.ifBlank { defaultLabel }

    val bgNeedsYou = remember(
        agentState.tasks,
        agentState.detachedRuns,
        agentState.history,
        agentState.conversationId,
    ) {
        findBackgroundNeedsYouConversation(agentState)
    }

    var autoFollowBottom by remember(agentState.conversationId) { mutableStateOf(true) }
    val latestUserMsgId = agentState.messages.lastOrNull { it.role == AgentMessageRole.USER }?.id.orEmpty()
    var seenUserMsgId by remember(agentState.conversationId) { mutableStateOf(latestUserMsgId) }

    LaunchedEffect(latestUserMsgId) {
        if (latestUserMsgId.isNotEmpty() && latestUserMsgId != seenUserMsgId) {
            seenUserMsgId = latestUserMsgId
            autoFollowBottom = true
            if (agentState.messages.isNotEmpty()) {
                listState.scrollToItem(agentState.messages.size)
            }
        }
    }

    val nestedScrollConnection = remember(agentState.conversationId) {
        object : NestedScrollConnection {
            override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
                if (source == NestedScrollSource.UserInput && available.y > 1f) {
                    autoFollowBottom = false
                }
                return Offset.Zero
            }
        }
    }

    LaunchedEffect(listState, agentState.conversationId) {
        var prevIdx = listState.firstVisibleItemIndex
        var prevOff = listState.firstVisibleItemScrollOffset
        snapshotFlow {
            Triple(
                listState.isScrollInProgress,
                listState.firstVisibleItemIndex,
                listState.firstVisibleItemScrollOffset,
            )
        }.collect { (inProgress, idx, off) ->
            if (inProgress) {
                val movedUp = idx < prevIdx || (idx == prevIdx && off < prevOff - 4)
                val movedDown = idx > prevIdx || (idx == prevIdx && off > prevOff + 4)
                if (movedUp && !isChatListNearBottom(listState)) {
                    autoFollowBottom = false
                } else if (movedDown && isChatListNearBottom(listState)) {
                    autoFollowBottom = true
                }
            }
            prevIdx = idx
            prevOff = off
        }
    }

    val lastMsg = agentState.messages.lastOrNull()
    val lastToolSig = lastMsg?.tools?.fold(0) { acc, t -> 31 * acc + t.output.length + t.status.ordinal } ?: 0
    val scrollSignal = "${agentState.messages.size}:${lastMsg?.blocks?.size ?: 0}:${lastMsg?.text?.length ?: 0}:${lastMsg?.tools?.size ?: 0}:$lastToolSig:${lastMsg?.thinking?.length ?: 0}:${lastMsg?.pendingApproval?.id}:${lastMsg?.pendingQuestion?.id}:${lastMsg?.streaming}"
    LaunchedEffect(scrollSignal, autoFollowBottom) {
        if (agentState.messages.isNotEmpty() && autoFollowBottom && !listState.isScrollInProgress) {
            listState.scrollToItem(agentState.messages.size)
        }
    }

    Column(modifier = modifier.fillMaxWidth()) {
        bgNeedsYou?.let { item ->
            N4AgentBackgroundNeedsYouBanner(
                item = item,
                onSwitch = { onSwitchConversation(item.toHistoryItem()) },
            )
        }

        if (agentState.messages.isEmpty()) {
            val resumeTitle = remember(agentState.conversationId, agentState.history, agentState.messages) {
                sanitizeAgentConversationTitle(currentAgentConversationTitle(agentState))
            }
            Box(modifier = Modifier.weight(1f).fillMaxWidth().padding(N4TokensGen.SpaceS5), contentAlignment = Alignment.Center) {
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
                    if (agentState.conversationId.isNotBlank() && resumeTitle.isNotBlank()) {
                        Spacer(Modifier.height(4.dp))
                        DesignStatusPill(
                            text = stringResource(R.string.agent_resuming_conversation, resumeTitle),
                            foregroundColor = n4.stageAccent,
                            backgroundColor = n4.stageAccent.copy(alpha = 0.16f),
                            dot = false,
                        )
                    }
                }
            }
            return@Column
        }

        Box(
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth()
                .nestedScroll(nestedScrollConnection),
        ) {
            LazyColumn(
                state = listState,
                modifier = Modifier.fillMaxSize(),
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

            if (!autoFollowBottom && agentState.messages.isNotEmpty()) {
                val jumpDesc = stringResource(R.string.agent_scroll_to_bottom_desc)
                Box(
                    modifier = Modifier
                        .align(Alignment.BottomEnd)
                        .padding(end = 14.dp, bottom = 14.dp)
                        .size(38.dp)
                        .clip(CircleShape)
                        .background(n4.stageRaised, CircleShape)
                        .border(1.dp, n4.stageAccent.copy(alpha = 0.55f), CircleShape)
                        .clickable(role = Role.Button) {
                            autoFollowBottom = true
                            scrollScope.launch {
                                listState.animateScrollToItem(agentState.messages.size)
                            }
                        }
                        .semantics { contentDescription = jumpDesc },
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        imageVector = Icons.Outlined.KeyboardArrowDown,
                        contentDescription = null,
                        tint = n4.stageAccent,
                        modifier = Modifier.size(22.dp),
                    )
                }
            }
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
