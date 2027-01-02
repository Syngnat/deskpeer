package top.syngnat.deskpeer.core.session

import kotlinx.serialization.Serializable
import kotlinx.serialization.decodeFromString
import kotlinx.serialization.encodeToString
import top.syngnat.deskpeer.core.model.AgentApprovalRequest
import top.syngnat.deskpeer.core.model.AgentQuestionRequest
import top.syngnat.deskpeer.core.model.Wire

data class AgentMessageBlock(
    val kind: String,
    val text: String = "",
    val toolId: String = "",
    val approvalId: String = "",
    val questionId: String = "",
) {
    companion object {
        const val KIND_THINKING = "thinking"
        const val KIND_TEXT = "text"
        const val KIND_TOOL = "tool"
        const val KIND_APPROVAL = "approval"
        const val KIND_QUESTION = "question"
    }
}

data class AgentTimelineItem(
    val id: String,
    val kind: String,
    val text: String = "",
    val tools: List<AgentToolCard> = emptyList(),
    val approval: AgentApprovalRequest? = null,
    val question: AgentQuestionRequest? = null,
) {
    companion object {
        const val KIND_THINKING = "thinking"
        const val KIND_TEXT = "text"
        const val KIND_TOOL_GROUP = "tool_group"
        const val KIND_APPROVAL = "approval"
        const val KIND_QUESTION = "question"
    }
}

fun isVisibleAgentToolName(rawName: String): Boolean {
    val norm = rawName.trim().lowercase()
    return norm != "update_focus" && norm != "update_steps"
}

/**
 * Builds the 1:1 chronological interleaved timeline for an assistant message,
 * grouping contiguous `"tool"` blocks into a single `"tool_group"` item while
 * keeping `"thinking"`, `"text"`, `"approval"`, and `"question"` in exact
 * execution order. Falls back to `thinking -> tools -> approvals -> questions -> text`
 * when `message.blocks` is empty.
 */
fun buildAgentMessageTimeline(message: AgentChatMessage): List<AgentTimelineItem> {
    val visibleTools = message.tools.filter { isVisibleAgentToolName(it.name) }
    val allApprovals = message.effectiveApprovals
    val allQuestions = message.effectiveQuestions

    if (message.blocks.isEmpty()) {
        val fallback = ArrayList<AgentTimelineItem>(5)
        if (message.thinking.isNotBlank()) {
            fallback += AgentTimelineItem(
                id = "${message.id}:think:0",
                kind = AgentTimelineItem.KIND_THINKING,
                text = message.thinking,
            )
        }
        if (visibleTools.isNotEmpty()) {
            fallback += AgentTimelineItem(
                id = "${message.id}:tg:${visibleTools.first().id}:0",
                kind = AgentTimelineItem.KIND_TOOL_GROUP,
                tools = visibleTools,
            )
        }
        allApprovals.forEachIndexed { idx, ap ->
            fallback += AgentTimelineItem(
                id = "${message.id}:ap:${ap.id.ifBlank { idx.toString() }}",
                kind = AgentTimelineItem.KIND_APPROVAL,
                approval = ap,
            )
        }
        allQuestions.forEachIndexed { idx, q ->
            fallback += AgentTimelineItem(
                id = "${message.id}:q:${q.id.ifBlank { idx.toString() }}",
                kind = AgentTimelineItem.KIND_QUESTION,
                question = q,
            )
        }
        if (message.text.isNotBlank()) {
            fallback += AgentTimelineItem(
                id = "${message.id}:txt:0",
                kind = AgentTimelineItem.KIND_TEXT,
                text = message.text,
            )
        }
        return fallback
    }

    val toolById = message.tools.associateBy { it.id }
    val approvalById = allApprovals.filter { it.id.isNotBlank() }.associateBy { it.id }
    val questionById = allQuestions.filter { it.id.isNotBlank() }.associateBy { it.id }

    val seenTools = HashSet<String>(message.tools.size)
    val seenApprovals = HashSet<String>(allApprovals.size)
    val seenQuestions = HashSet<String>(allQuestions.size)

    val items = ArrayList<AgentTimelineItem>(message.blocks.size)
    val pendingTools = ArrayList<AgentToolCard>()

    fun flushTools() {
        if (pendingTools.isEmpty()) return
        val groupTools = pendingTools.toList()
        items += AgentTimelineItem(
            id = "${message.id}:tg:${groupTools.first().id}:${items.size}",
            kind = AgentTimelineItem.KIND_TOOL_GROUP,
            tools = groupTools,
        )
        pendingTools.clear()
    }

    for (blk in message.blocks) {
        when (blk.kind.trim().lowercase()) {
            AgentMessageBlock.KIND_THINKING -> {
                if (blk.text.isBlank()) continue
                flushTools()
                val last = items.lastOrNull()
                if (last != null && last.kind == AgentTimelineItem.KIND_THINKING) {
                    val sep = if (last.text.endsWith("\n") || blk.text.startsWith("\n")) "" else "\n\n"
                    items[items.lastIndex] = last.copy(text = last.text + sep + blk.text)
                } else {
                    items += AgentTimelineItem(
                        id = "${message.id}:think:${items.size}",
                        kind = AgentTimelineItem.KIND_THINKING,
                        text = blk.text,
                    )
                }
            }
            AgentMessageBlock.KIND_TEXT -> {
                if (blk.text.isBlank()) continue
                flushTools()
                val last = items.lastOrNull()
                if (last != null && last.kind == AgentTimelineItem.KIND_TEXT) {
                    val sep = if (last.text.endsWith("\n") || blk.text.startsWith("\n")) "" else "\n\n"
                    items[items.lastIndex] = last.copy(text = last.text + sep + blk.text)
                } else {
                    items += AgentTimelineItem(
                        id = "${message.id}:txt:${items.size}",
                        kind = AgentTimelineItem.KIND_TEXT,
                        text = blk.text,
                    )
                }
            }
            AgentMessageBlock.KIND_TOOL -> {
                val tid = blk.toolId.trim()
                if (tid.isEmpty()) continue
                val tool = toolById[tid] ?: continue
                if (!seenTools.add(tid)) continue
                if (!isVisibleAgentToolName(tool.name)) continue
                pendingTools += tool
            }
            AgentMessageBlock.KIND_APPROVAL -> {
                val aid = blk.approvalId.trim()
                if (aid.isEmpty() || !seenApprovals.add(aid)) continue
                val ap = approvalById[aid] ?: continue
                flushTools()
                items += AgentTimelineItem(
                    id = "${message.id}:ap:$aid",
                    kind = AgentTimelineItem.KIND_APPROVAL,
                    approval = ap,
                )
            }
            AgentMessageBlock.KIND_QUESTION -> {
                val qid = blk.questionId.trim()
                if (qid.isEmpty() || !seenQuestions.add(qid)) continue
                val q = questionById[qid] ?: continue
                flushTools()
                items += AgentTimelineItem(
                    id = "${message.id}:q:$qid",
                    kind = AgentTimelineItem.KIND_QUESTION,
                    question = q,
                )
            }
        }
    }

    // Preserve any tools/approvals/questions hydrated without an explicit block entry.
    for (tool in visibleTools) {
        if (tool.id.isNotBlank() && seenTools.add(tool.id)) {
            pendingTools += tool
        }
    }
    flushTools()

    allApprovals.forEachIndexed { idx, ap ->
        val aid = ap.id.trim()
        if (aid.isEmpty() || seenApprovals.add(aid)) {
            items += AgentTimelineItem(
                id = "${message.id}:ap:${aid.ifEmpty { "orphan-$idx" }}",
                kind = AgentTimelineItem.KIND_APPROVAL,
                approval = ap,
            )
        }
    }
    allQuestions.forEachIndexed { idx, q ->
        val qid = q.id.trim()
        if (qid.isEmpty() || seenQuestions.add(qid)) {
            items += AgentTimelineItem(
                id = "${message.id}:q:${qid.ifEmpty { "orphan-$idx" }}",
                kind = AgentTimelineItem.KIND_QUESTION,
                question = q,
            )
        }
    }

    if (items.none { it.kind == AgentTimelineItem.KIND_THINKING } && message.thinking.isNotBlank()) {
        items.add(
            0,
            AgentTimelineItem(
                id = "${message.id}:think:fallback",
                kind = AgentTimelineItem.KIND_THINKING,
                text = message.thinking,
            ),
        )
    }
    if (items.none { it.kind == AgentTimelineItem.KIND_TEXT } && message.text.isNotBlank()) {
        items += AgentTimelineItem(
            id = "${message.id}:txt:fallback",
            kind = AgentTimelineItem.KIND_TEXT,
            text = message.text,
        )
    }
    return items
}

@Serializable
data class AgentPersistedSession(
    val cwd: String = "",
    val agentId: String = "",
    val conversationId: String = "",
) {
    val isMeaningful: Boolean
        get() = cwd.isNotBlank() || agentId.isNotBlank() || conversationId.isNotBlank()

    companion object {
        fun prefKey(deviceId: String): String = "agent_last_session_${deviceId.trim()}"

        fun encode(session: AgentPersistedSession): String =
            Wire.json.encodeToString(serializer(), session)

        fun decode(raw: String?): AgentPersistedSession? {
            if (raw.isNullOrBlank()) return null
            return runCatching { Wire.json.decodeFromString<AgentPersistedSession>(raw) }
                .getOrNull()
                ?.takeIf { it.isMeaningful }
        }
    }
}

data class AgentReconnectDecision(
    val shouldReconnect: Boolean,
    val nextAttempt: Int = 0,
    val forceTurn: Boolean = false,
    val delayMs: Long = 0L,
)

object AgentReconnectPolicy {
    const val MAX_ATTEMPTS = 3

    fun decide(
        isAgentMode: Boolean,
        userDisconnected: Boolean,
        remoteExplicitlyEnded: Boolean,
        everConnected: Boolean,
        attemptSoFar: Int,
        wasForceTurn: Boolean,
        isGuest: Boolean,
        hasPin: Boolean,
        turnUnavailableError: Boolean = false,
    ): AgentReconnectDecision {
        if (!isAgentMode || userDisconnected || remoteExplicitlyEnded) {
            return AgentReconnectDecision(shouldReconnect = false)
        }
        if (!everConnected && attemptSoFar <= 0) {
            return AgentReconnectDecision(shouldReconnect = false)
        }
        if (!SessionBackgroundPolicy.shouldAutoReconnect(isGuest = isGuest, hasPin = hasPin)) {
            return AgentReconnectDecision(shouldReconnect = false)
        }
        if (attemptSoFar >= MAX_ATTEMPTS) {
            return AgentReconnectDecision(shouldReconnect = false)
        }
        val nextAttempt = attemptSoFar + 1
        // Fall back to TURN relay when a P2P Agent session drops unexpectedly;
        // only revert to P2P if the server reported no TURN nodes available.
        val nextForceTurn = when {
            turnUnavailableError -> false
            !wasForceTurn -> true
            else -> true
        }
        val delayMs = when (nextAttempt) {
            1 -> 600L
            2 -> 1_500L
            else -> 3_000L
        }
        return AgentReconnectDecision(
            shouldReconnect = true,
            nextAttempt = nextAttempt,
            forceTurn = nextForceTurn,
            delayMs = delayMs,
        )
    }
}
