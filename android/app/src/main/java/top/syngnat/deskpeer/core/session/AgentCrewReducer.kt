package top.syngnat.deskpeer.core.session

import top.syngnat.deskpeer.core.model.AgentCatalog
import top.syngnat.deskpeer.core.model.AgentCrewGate
import top.syngnat.deskpeer.core.model.AgentCrewRunSummary
import top.syngnat.deskpeer.core.model.AgentCrewWorker
import top.syngnat.deskpeer.core.model.AgentDescriptor
import top.syngnat.deskpeer.core.model.AgentMessage
import top.syngnat.deskpeer.core.model.AgentQuestionAnswerItem
import top.syngnat.deskpeer.core.model.Wire

internal object AgentCrewReducer {
    const val DEFAULT_MAX_PARALLEL = 4
    const val MIN_MAX_PARALLEL = 1
    const val MAX_MAX_PARALLEL = 6
    const val MAX_ALLOWED_AGENTS = 14
    const val MAX_CREW_HISTORY = 32
    const val TWO_TAP_CONFIRM_WINDOW_MS = 4000L

    private val COMPUTE_ACTIVE_STATUSES = setOf(
        Wire.AGENT_CREW_STATUS_PLANNING,
        Wire.AGENT_CREW_STATUS_WAITING_WORKERS,
        Wire.AGENT_CREW_STATUS_WAKING_BRAIN,
        Wire.AGENT_CREW_STATUS_REVIEWING,
    )

    private val TERMINAL_STATUSES = setOf(
        Wire.AGENT_CREW_STATUS_APPLIED,
        Wire.AGENT_CREW_STATUS_FAILED,
        Wire.AGENT_CREW_STATUS_CANCELLED,
    )

    fun clampMaxParallel(value: Int): Int =
        if (value <= 0) DEFAULT_MAX_PARALLEL else value.coerceIn(MIN_MAX_PARALLEL, MAX_MAX_PARALLEL)

    /**
     * Parses `/crew` or `/crew <goal>` (including full-width leading slash variants).
     * Returns `""` for bare `/crew`, the trimmed `<goal>` for `/crew <goal>`, or `null` otherwise.
     */
    fun parseCrewSlashGoal(rawPrompt: String): String? {
        val normalized = AgentSlashCommand.normalizeSlashInput(rawPrompt).trim()
        if (normalized.isEmpty()) return null
        if (normalized.equals("/crew", ignoreCase = true)) return ""
        if (normalized.length > 5 &&
            normalized.substring(0, 5).equals("/crew", ignoreCase = true) &&
            normalized[5].isWhitespace()
        ) {
            return normalized.substring(5).trim()
        }
        return null
    }

    fun isCrewComputeActive(crew: AgentCrewRunSummary?): Boolean {
        val st = crew?.status?.trim()?.lowercase().orEmpty()
        return st in COMPUTE_ACTIVE_STATUSES
    }

    fun isCrewTerminal(status: String?): Boolean {
        val st = status?.trim()?.lowercase().orEmpty()
        return st in TERMINAL_STATUSES
    }

    fun isCrewRunningOnThread(crew: AgentCrewRunSummary?): Boolean =
        crew != null && crew.crewId.isNotBlank() && !isCrewTerminal(crew.status)

    fun isCrewReadyToApply(crew: AgentCrewRunSummary?): Boolean {
        if (crew == null || isCrewTerminal(crew.status)) return false
        val st = crew.status.trim().lowercase()
        return st == Wire.AGENT_CREW_STATUS_READY_TO_APPLY ||
            (crew.mergeClean && crew.integrationPath.isNotBlank())
    }

    fun completedTaskCount(crew: AgentCrewRunSummary): Int =
        crew.tasks.count { it.status.trim().equals(Wire.AGENT_CREW_TASK_COMPLETED, ignoreCase = true) }

    fun openGates(crew: AgentCrewRunSummary?): List<AgentCrewGate> =
        crew?.gates?.filter {
            val st = it.status.trim().lowercase()
            it.gateId.isNotBlank() && (st.isEmpty() || st == Wire.AGENT_CREW_GATE_OPEN)
        }.orEmpty()

    fun workersWithPendingApproval(crew: AgentCrewRunSummary?): List<AgentCrewWorker> =
        crew?.workers?.filter { w ->
            val ap = w.pendingApproval
            ap != null && ap.id.isNotBlank() && ap.decision.isBlank()
        }.orEmpty()

    fun workersWithPendingQuestion(crew: AgentCrewRunSummary?): List<AgentCrewWorker> =
        crew?.workers?.filter { w ->
            val q = w.pendingQuestion
            val qSt = q?.status?.trim()?.lowercase().orEmpty()
            q != null && q.id.isNotBlank() && (qSt.isEmpty() || qSt == "pending")
        }.orEmpty()

    fun effectiveNeedsYouCount(crew: AgentCrewRunSummary?): Int {
        if (crew == null) return 0
        val computed = openGates(crew).size +
            workersWithPendingApproval(crew).size +
            workersWithPendingQuestion(crew).size
        return maxOf(crew.needsYouCount, computed)
    }

    fun shouldTriggerNeedsYouHaptic(prevCount: Int, nextCount: Int): Boolean =
        nextCount > 0 && nextCount > prevCount

    fun selectableStreamAgents(agents: List<AgentDescriptor>): List<AgentDescriptor> =
        agents.filter { it.isSelectable && it.supportsStream }

    fun sanitizeAllowedAgents(
        selected: List<String>,
        agents: List<AgentDescriptor>,
    ): List<String> {
        if (selected.isEmpty()) return emptyList()
        val allowedSet = if (agents.isEmpty()) {
            null
        } else {
            selectableStreamAgents(agents).map { it.id }.toSet()
        }
        val out = LinkedHashSet<String>()
        for (raw in selected) {
            val id = raw.trim()
            if (id.isEmpty()) continue
            if (allowedSet == null || id in allowedSet) {
                out += id
                if (out.size >= MAX_ALLOWED_AGENTS) break
            }
        }
        return out.toList()
    }

    fun reduceCrewMessage(
        state: AgentSessionState,
        message: AgentMessage,
    ): AgentSessionState? {
        return when (message.type.trim().lowercase()) {
        Wire.AGENT_MSG_CREW_SNAPSHOT -> {
            val summary = message.crew ?: return state
            if (summary.crewId.isBlank()) return state
            val nextHistory = upsertCrewList(state.crewHistory, listOf(summary))
            val shouldAdoptActive = state.activeCrew == null ||
                state.activeCrew.crewId == summary.crewId ||
                isCrewTerminal(state.activeCrew.status) ||
                matchesCrewContext(state, summary)
            val nextActive = if (shouldAdoptActive) summary else state.activeCrew
            val nextConvId = if (state.conversationId.isBlank() && summary.conversationId.isNotBlank() && shouldAdoptActive) {
                summary.conversationId
            } else {
                state.conversationId
            }
            val validSteer = state.steerTargetDispatchId?.takeIf { targetId ->
                nextActive?.workers?.any { it.dispatchId == targetId } == true
            }
            val statusChanged = state.activeCrew?.status != nextActive?.status
            val nextTaskId = if (
                shouldAdoptActive &&
                summary.coordinatorTaskId.isNotBlank() &&
                (state.activeTaskId.isBlank() || state.activeTaskId == state.activeRunId)
            ) {
                summary.coordinatorTaskId
            } else {
                state.activeTaskId
            }
            var next = state.copy(
                activeCrew = nextActive,
                crewHistory = nextHistory,
                conversationId = nextConvId,
                activeTaskId = nextTaskId,
                steerTargetDispatchId = validSteer,
                armedCrewAction = if (statusChanged) "" else state.armedCrewAction,
                armedCrewActionAtMs = if (statusChanged) 0L else state.armedCrewActionAtMs,
                error = null,
            )
            val brainParkedOrDone = isCrewTerminal(summary.status) ||
                summary.status.equals(Wire.AGENT_CREW_STATUS_WAITING_WORKERS, ignoreCase = true) ||
                summary.status.equals(Wire.AGENT_CREW_STATUS_NEEDS_YOU, ignoreCase = true) ||
                summary.status.equals(Wire.AGENT_CREW_STATUS_READY_TO_APPLY, ignoreCase = true)
            if (shouldAdoptActive && brainParkedOrDone && !next.activeRunId.isNullOrBlank()) {
                val activeRun = next.activeRunId.orEmpty()
                val belongsToCrew = state.crewModeEnabled ||
                    state.activeCrew?.crewId == summary.crewId ||
                    activeRun == summary.coordinatorTaskId ||
                    activeRun == summary.crewId ||
                    next.activeTaskId == summary.coordinatorTaskId
                if (belongsToCrew) {
                    val isCancelled = summary.status.equals(Wire.AGENT_CREW_STATUS_CANCELLED, ignoreCase = true)
                    val isFailed = summary.status.equals(Wire.AGENT_CREW_STATUS_FAILED, ignoreCase = true)
                    next = next.copy(
                        activeRunId = null,
                        messages = next.messages.map { msg ->
                            if (msg.role == AgentMessageRole.ASSISTANT && (msg.runId == activeRun || msg.streaming)) {
                                msg.copy(
                                    streaming = false,
                                    activePhase = "",
                                    statusText = "",
                                    cancelled = isCancelled || msg.cancelled,
                                    error = if (isFailed && summary.error.isNotBlank() && msg.error.isNullOrBlank()) summary.error else msg.error,
                                )
                            } else {
                                msg
                            }
                        },
                    )
                }
            }
            next
        }
        Wire.AGENT_MSG_CREW_LIST_RESULT -> {
            val incoming = message.crews.orEmpty().filter { it.crewId.isNotBlank() }
            val nextHistory = upsertCrewList(state.crewHistory, incoming)
            val nextActive = resolveActiveCrewFromList(state, incoming, nextHistory)
            val validSteer = state.steerTargetDispatchId?.takeIf { targetId ->
                nextActive?.workers?.any { it.dispatchId == targetId } == true
            }
            state.copy(
                activeCrew = nextActive,
                crewHistory = nextHistory,
                steerTargetDispatchId = validSteer,
            )
        }
        else -> null
        }
    }

    fun applyCatalogCrews(
        state: AgentSessionState,
        catalog: AgentCatalog,
    ): AgentSessionState {
        val cleanAllowed = sanitizeAllowedAgents(state.crewAllowedAgents, catalog.agents)
        val incoming = catalog.activeCrews.filter { it.crewId.isNotBlank() }
        val nextHistory = if (incoming.isNotEmpty()) {
            upsertCrewList(state.crewHistory, incoming)
        } else {
            state.crewHistory
        }
        val nextActive = if (incoming.isNotEmpty()) {
            resolveActiveCrewFromList(state, incoming, nextHistory)
        } else {
            state.activeCrew
        }
        return state.copy(
            supportsCrew = catalog.supportsCrew,
            crewAllowedAgents = cleanAllowed,
            crewHistory = nextHistory,
            activeCrew = nextActive,
        )
    }

    fun pickCrewForWorkspace(
        history: List<AgentCrewRunSummary>,
        cwd: String,
        conversationId: String = "",
    ): AgentCrewRunSummary? {
        val nonTerminal = history.filterNot { isCrewTerminal(it.status) }
        if (conversationId.isNotBlank()) {
            nonTerminal.firstOrNull { it.conversationId == conversationId }?.let { return it }
        }
        if (cwd.isNotBlank()) {
            nonTerminal.firstOrNull { it.cwd.isNotBlank() && pathsEqual(it.cwd, cwd) }?.let { return it }
        }
        return null
    }

    fun onGateResolvedOptimistic(
        state: AgentSessionState,
        crewId: String,
        gateId: String,
        resolution: String,
    ): AgentSessionState {
        fun patchCrew(crew: AgentCrewRunSummary): AgentCrewRunSummary {
            if (crewId.isNotBlank() && crew.crewId != crewId) return crew
            var changed = false
            val updatedGates = crew.gates.map { g ->
                if (g.gateId == gateId) {
                    changed = true
                    g.copy(status = Wire.AGENT_CREW_GATE_RESOLVED, resolution = resolution)
                } else {
                    g
                }
            }
            if (!changed) return crew
            return crew.copy(
                gates = updatedGates,
                needsYouCount = (crew.needsYouCount - 1).coerceAtLeast(0),
            )
        }
        return state.copy(
            activeCrew = state.activeCrew?.let(::patchCrew),
            crewHistory = state.crewHistory.map(::patchCrew),
        )
    }

    fun onWorkerApprovalResolvedOptimistic(
        state: AgentSessionState,
        approvalId: String,
        decision: String,
        optionId: String?,
    ): AgentSessionState {
        fun patchCrew(crew: AgentCrewRunSummary): AgentCrewRunSummary {
            var changed = false
            val updatedWorkers = crew.workers.map { w ->
                val ap = w.pendingApproval
                if (ap != null && ap.id == approvalId) {
                    changed = true
                    w.copy(
                        pendingApproval = ap.copy(
                            decision = decision,
                            optionId = optionId?.takeIf { it.isNotBlank() } ?: ap.optionId,
                        ),
                    )
                } else {
                    w
                }
            }
            if (!changed) return crew
            return crew.copy(
                workers = updatedWorkers,
                needsYouCount = (crew.needsYouCount - 1).coerceAtLeast(0),
            )
        }
        return state.copy(
            activeCrew = state.activeCrew?.let(::patchCrew),
            crewHistory = state.crewHistory.map(::patchCrew),
        )
    }

    fun onWorkerQuestionAnsweredOptimistic(
        state: AgentSessionState,
        questionId: String,
        answers: List<AgentQuestionAnswerItem>,
        cancelled: Boolean,
    ): AgentSessionState {
        val status = if (cancelled) Wire.AGENT_QUESTION_STATUS_CANCELLED else Wire.AGENT_QUESTION_STATUS_SUBMITTED
        fun patchCrew(crew: AgentCrewRunSummary): AgentCrewRunSummary {
            var changed = false
            val updatedWorkers = crew.workers.map { w ->
                val q = w.pendingQuestion
                if (q != null && q.id == questionId) {
                    changed = true
                    w.copy(
                        pendingQuestion = q.copy(
                            status = status,
                            answers = if (cancelled) emptyList() else answers,
                        ),
                    )
                } else {
                    w
                }
            }
            if (!changed) return crew
            return crew.copy(
                workers = updatedWorkers,
                needsYouCount = (crew.needsYouCount - 1).coerceAtLeast(0),
            )
        }
        return state.copy(
            activeCrew = state.activeCrew?.let(::patchCrew),
            crewHistory = state.crewHistory.map(::patchCrew),
        )
    }

    fun armOrConfirmTwoTapAction(
        state: AgentSessionState,
        action: String,
        nowMs: Long,
    ): Pair<AgentSessionState, Boolean> {
        val clean = action.trim().lowercase()
        if (clean.isEmpty()) return state to false
        val isConfirmed = state.armedCrewAction == clean &&
            state.armedCrewActionAtMs > 0L &&
            nowMs >= state.armedCrewActionAtMs &&
            (nowMs - state.armedCrewActionAtMs) <= TWO_TAP_CONFIRM_WINDOW_MS
        return if (isConfirmed) {
            state.copy(armedCrewAction = "", armedCrewActionAtMs = 0L) to true
        } else {
            state.copy(armedCrewAction = clean, armedCrewActionAtMs = nowMs) to false
        }
    }

    private fun resolveActiveCrewFromList(
        state: AgentSessionState,
        incoming: List<AgentCrewRunSummary>,
        mergedHistory: List<AgentCrewRunSummary>,
    ): AgentCrewRunSummary? {
        val cur = state.activeCrew
        if (cur != null && cur.crewId.isNotBlank()) {
            incoming.firstOrNull { it.crewId == cur.crewId }?.let { return it }
            if (!isCrewTerminal(cur.status)) return cur
        }
        val pool = if (incoming.isNotEmpty()) incoming else mergedHistory
        pickCrewForWorkspace(pool, state.selectedCwd, state.conversationId)?.let { return it }
        if (state.selectedCwd.isBlank()) {
            pool.firstOrNull { !isCrewTerminal(it.status) }?.let { return it }
        }
        return cur
    }

    private fun matchesCrewContext(
        state: AgentSessionState,
        summary: AgentCrewRunSummary,
    ): Boolean {
        if (state.conversationId.isNotBlank() && summary.conversationId == state.conversationId) {
            return true
        }
        if (state.selectedCwd.isBlank() || summary.cwd.isBlank()) {
            return true
        }
        return pathsEqual(state.selectedCwd, summary.cwd)
    }

    internal fun upsertCrewList(
        existing: List<AgentCrewRunSummary>,
        incoming: List<AgentCrewRunSummary>,
    ): List<AgentCrewRunSummary> {
        if (incoming.isEmpty()) return existing
        val byId = LinkedHashMap<String, AgentCrewRunSummary>()
        for (item in incoming) {
            if (item.crewId.isNotBlank()) byId[item.crewId] = item
        }
        for (old in existing) {
            if (old.crewId.isNotBlank() && !byId.containsKey(old.crewId)) {
                byId[old.crewId] = old
            }
        }
        return byId.values
            .sortedWith(
                compareByDescending<AgentCrewRunSummary> { !isCrewTerminal(it.status) }
                    .thenByDescending { maxOf(it.updatedAt, it.createdAt) },
            )
            .take(MAX_CREW_HISTORY)
    }
}
