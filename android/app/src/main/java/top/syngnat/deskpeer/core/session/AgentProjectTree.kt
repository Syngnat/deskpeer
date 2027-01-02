package top.syngnat.deskpeer.core.session

import top.syngnat.deskpeer.core.model.AgentDiscoveredWorkspace
import top.syngnat.deskpeer.core.model.AgentHistoryItem

private val USER_REQUEST_BLOCK_RE = Regex(
    """<\s*USER_REQUEST\b[^>]*>([\s\S]*?)<\s*/\s*USER_REQUEST\s*>""",
    RegexOption.IGNORE_CASE,
)
private val METADATA_XML_BLOCK_RE = Regex(
    """<\s*(system-reminder|environment_context|ide_opened_file|ide_selection|antigravity_context)\b[^>]*>[\s\S]*?<\s*/\s*\1\s*>""",
    RegexOption.IGNORE_CASE,
)
private val ANY_XML_TAG_RE = Regex("""<[/!?]?[A-Za-z_][A-Za-z0-9_.:-]*(?:\s[^<>]*)?>""")
private val TRAILING_TRUNCATED_XML_TAG_RE = Regex("""<[/!?]?[A-Za-z_][A-Za-z0-9_.:-]*(?:\s[^<>]*)?$""")
private val UUID_LIKE_RE = Regex(
    """^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$""",
    RegexOption.IGNORE_CASE,
)
private val BARE_HEX_ID_RE = Regex("""^[0-9a-f]{16,64}$""", RegexOption.IGNORE_CASE)
private val PREFIXED_OPAQUE_ID_RE = Regex(
    """^(?:conv|conversation|sess|session|thread|chat|run|task)[-_][0-9a-f-]{12,}$""",
    RegexOption.IGNORE_CASE,
)
private val TITLE_WHITESPACE_RE = Regex("""\s+""")

fun isRawOpaqueConversationId(raw: String): Boolean {
    val s = raw.trim()
    if (s.isEmpty()) return false
    return UUID_LIKE_RE.matches(s) || BARE_HEX_ID_RE.matches(s) || PREFIXED_OPAQUE_ID_RE.matches(s)
}

fun sanitizeAgentConversationTitle(
    rawTitle: String,
    fallback: String = "",
    maxChars: Int = 0,
): String {
    if (rawTitle.isBlank()) return fallback
    var working = rawTitle
    val userReqMatches = USER_REQUEST_BLOCK_RE.findAll(working).map { it.groupValues[1].trim() }.filter { it.isNotEmpty() }.toList()
    if (userReqMatches.isNotEmpty()) {
        working = userReqMatches.last()
    } else {
        val withoutMeta = METADATA_XML_BLOCK_RE.replace(working, " ")
        if (withoutMeta.isNotBlank()) {
            working = withoutMeta
        }
    }
    working = ANY_XML_TAG_RE.replace(working, " ")
    working = TRAILING_TRUNCATED_XML_TAG_RE.replace(working, " ")
    val collapsed = working.replace(TITLE_WHITESPACE_RE, " ").trim()
    if (collapsed.isEmpty() ||
        collapsed.equals("Agent task", ignoreCase = true) ||
        isRawOpaqueConversationId(collapsed)
    ) {
        return fallback
    }
    if (maxChars > 0 && collapsed.length > maxChars) {
        return collapsed.take(maxChars).trimEnd() + "…"
    }
    return collapsed
}

fun filterVisibleDiscoveredWorkspaces(state: AgentSessionState): List<AgentDiscoveredWorkspace> =
    state.discoveredWorkspaces
        .filter { ws ->
            (ws.allowed || state.canManageRoots) &&
                (!isBareFilesystemRootPath(ws.path) || ws.sessionCount > 0 || pathsEqual(ws.path, state.selectedCwd))
        }
        .sortedWith(
            compareByDescending<AgentDiscoveredWorkspace> { ws ->
                pathsEqual(ws.path, state.selectedCwd)
            }.thenByDescending { ws ->
                state.selectedAgentId.isNotBlank() && ws.agentIds.any { it.equals(state.selectedAgentId, ignoreCase = true) }
            }.thenByDescending { it.allowed }
                .thenByDescending { it.lastUsedAt }
                .thenByDescending { it.sessionCount },
        )

fun shouldEffectiveHideEmptyWorkspaces(
    state: AgentSessionState,
    hideEmptyRequested: Boolean,
    originFilter: String = "",
    query: String = "",
    archiveFilter: String = "active",
): Boolean {
    if (!hideEmptyRequested) return false
    if (query.isNotBlank() || originFilter.isNotBlank() || !archiveFilter.equals("active", ignoreCase = true)) {
        return true
    }
    val nonEmpty = buildAgentProjectTree(
        state = state,
        originFilter = originFilter,
        query = query,
        archiveFilter = archiveFilter,
        hideEmptyWorkspaces = true,
    )
    return nonEmpty.isNotEmpty()
}

data class AgentProjectGroup(
    val path: String,
    val name: String,
    val allowed: Boolean,
    val isCurrent: Boolean,
    val lastUsedAt: Long,
    val sessionCount: Int,
    val sessions: List<AgentHistoryItem>,
)

fun buildAgentProjectTree(
    state: AgentSessionState,
    originFilter: String = "",
    query: String = "",
    archiveFilter: String = "active",
    hideEmptyWorkspaces: Boolean = false,
): List<AgentProjectGroup> {
    val agentId = state.selectedAgentId.trim().lowercase()
    val origin = originFilter.trim().lowercase()
    val needle = query.trim().lowercase()
    val archive = normalizeArchiveFilter(archiveFilter)

    class Accum(
        val path: String,
        val name: String,
        var allowed: Boolean,
        val isCurrent: Boolean,
        var lastUsedAt: Long,
        var sessionCount: Int,
    ) {
        val sessions = mutableListOf<AgentHistoryItem>()
        val seenIds = HashSet<String>()
    }

    val byKey = LinkedHashMap<String, Accum>()
    var hasAgentProjects = false
    fun ensure(
        rawPath: String,
        allowed: Boolean,
        lastUsedAt: Long,
        sessionCount: Int,
    ): Accum? {
        val trimmed = rawPath.trim()
        if (trimmed.isEmpty()) return null
        val key = normalizeProjectPathKey(trimmed)
        if (key.isEmpty()) return null
        val existing = byKey[key]
        if (existing != null) {
            if (allowed) existing.allowed = true
            if (lastUsedAt > existing.lastUsedAt) existing.lastUsedAt = lastUsedAt
            if (sessionCount > existing.sessionCount) existing.sessionCount = sessionCount
            return existing
        }
        val label = shortPathLabel(trimmed).ifBlank { trimmed }
        val created = Accum(
            path = trimmed,
            name = label,
            allowed = allowed,
            isCurrent = pathsEqual(trimmed, state.selectedCwd),
            lastUsedAt = lastUsedAt,
            sessionCount = sessionCount,
        )
        byKey[key] = created
        return created
    }

    if (archive != "archived") {
        state.discoveredWorkspaces.forEach { ws ->
            if (!ws.allowed && !state.canManageRoots) return@forEach
            if (isBareFilesystemRootPath(ws.path) && ws.sessionCount <= 0 && !pathsEqual(ws.path, state.selectedCwd)) {
                return@forEach
            }
            val match = agentId.isEmpty() || ws.agentIds.isEmpty() ||
                ws.agentIds.any { it.trim().equals(agentId, ignoreCase = true) }
            if (agentId.isNotEmpty() && !match) return@forEach
            if (ensure(ws.path, ws.allowed, ws.lastUsedAt, ws.sessionCount) != null) {
                hasAgentProjects = true
            }
        }
        if (state.selectedCwd.isNotBlank()) {
            ensure(state.selectedCwd, allowed = true, lastUsedAt = 0L, sessionCount = 0)
        }
        state.tasks.forEach { task ->
            if (task.crewRole.equals("worker", ignoreCase = true)) return@forEach
            if (!AgentBackgroundReattach.isActiveTaskStatus(task.status)) return@forEach
            val tAgent = task.agentId.trim().lowercase()
            if (agentId.isNotEmpty() && tAgent.isNotEmpty() && tAgent != agentId) return@forEach
            val tCwd = task.cwd.trim()
            if (tCwd.isEmpty()) return@forEach
            val allowed = state.allowedRoots.isEmpty() || isPathWithinAnyRoot(tCwd, state.allowedRoots)
            if (!allowed && !state.canManageRoots) return@forEach
            if (ensure(tCwd, allowed = allowed, lastUsedAt = maxOf(task.updatedAt, task.createdAt), sessionCount = 1) != null) {
                hasAgentProjects = true
            }
        }
    }

    state.history.forEach { item ->
        val hAgent = item.agentId.trim().lowercase()
        if (agentId.isNotEmpty() && hAgent.isNotEmpty() && hAgent != agentId) return@forEach
        if (!matchesArchiveFilter(item.archived, archive)) return@forEach
        if (origin.isNotEmpty()) {
            val itemOrigin = normalizeHistoryOrigin(item.origin, item.source)
            if (itemOrigin != origin) return@forEach
        }
        val cwd = item.cwd.trim().ifBlank { state.selectedCwd.trim() }
        val itemAllowed = state.allowedRoots.isEmpty() ||
            isPathWithinAnyRoot(cwd, state.allowedRoots)
        if (!itemAllowed && !state.canManageRoots) return@forEach
        val acc = ensure(cwd, allowed = itemAllowed, lastUsedAt = item.updatedAt, sessionCount = 0)
            ?: return@forEach
        hasAgentProjects = true
        val cid = item.conversationId.trim()
        if (cid.isEmpty() || !acc.seenIds.add(cid)) return@forEach
        acc.sessions += item
        if (item.updatedAt > acc.lastUsedAt) acc.lastUsedAt = item.updatedAt
    }
    if (archive != "archived" && !hasAgentProjects && state.discoveredWorkspaces.isEmpty()) {
        state.allowedRoots.forEach { root ->
            if (!isBareFilesystemRootPath(root)) {
                ensure(root, allowed = true, lastUsedAt = 0L, sessionCount = 0)
            }
        }
    }

    val allAccums = byKey.values.toList()
    val hasChildWorkspaces = allAccums.any { it.sessions.isNotEmpty() || it.sessionCount > 0 }
    val allPaths = allAccums.map { it.path }

    return allAccums.mapNotNull { acc ->
        val sortedSessions = acc.sessions.sortedWith(
            compareByDescending<AgentHistoryItem> { it.pinned }
                .thenByDescending { it.updatedAt },
        )
        val count = maxOf(sortedSessions.size, acc.sessionCount)
        if (isBareFilesystemRootPath(acc.path) && count == 0 && !acc.isCurrent) {
            return@mapNotNull null
        }
        if (hasChildWorkspaces && !acc.isCurrent && sortedSessions.isEmpty() && count == 0 && needle.isEmpty()) {
            if (hasAnyChildProjectPath(acc.path, allPaths)) return@mapNotNull null
        }
        val filteredSessions = if (needle.isEmpty()) {
            sortedSessions
        } else {
            val nameMatch = acc.name.lowercase().contains(needle) || acc.path.lowercase().contains(needle)
            if (nameMatch) {
                sortedSessions
            } else {
                val matched = sortedSessions.filter {
                    val cleanTitle = sanitizeAgentConversationTitle(it.title)
                    cleanTitle.lowercase().contains(needle) ||
                        it.title.lowercase().contains(needle) ||
                        it.conversationId.lowercase().contains(needle)
                }
                if (matched.isEmpty()) return@mapNotNull null
                matched
            }
        }
        if (hideEmptyWorkspaces && count == 0 && !acc.isCurrent) {
            return@mapNotNull null
        }
        AgentProjectGroup(
            path = acc.path,
            name = acc.name,
            allowed = acc.allowed,
            isCurrent = acc.isCurrent,
            lastUsedAt = acc.lastUsedAt,
            sessionCount = count,
            sessions = filteredSessions,
        )
    }.sortedWith(
        compareByDescending<AgentProjectGroup> { it.isCurrent }
            .thenByDescending { grp -> hasActiveWorkspaceTask(state, grp.path) }
            .thenByDescending { it.sessions.isNotEmpty() || it.sessionCount > 0 }
            .thenByDescending { it.lastUsedAt }
            .thenByDescending { it.sessionCount }
            .thenBy { it.name.lowercase() },
    )
}

private fun hasActiveWorkspaceTask(state: AgentSessionState, workspacePath: String): Boolean {
    if (workspacePath.isBlank()) return false
    if (state.isRunning && pathsEqual(state.selectedCwd, workspacePath)) return true
    if (state.detachedRuns.values.any { pathsEqual(it.cwd, workspacePath) }) return true
    return state.tasks.any { task ->
        !task.crewRole.equals("worker", ignoreCase = true) &&
            AgentBackgroundReattach.isActiveTaskStatus(task.status) &&
            pathsEqual(task.cwd, workspacePath)
    }
}

fun currentAgentConversationTitle(state: AgentSessionState): String {
    val cid = state.conversationId.trim()
    if (cid.isNotEmpty()) {
        val found = state.history.firstOrNull { it.conversationId == cid }
        if (found != null) {
            val clean = sanitizeAgentConversationTitle(found.title)
            if (clean.isNotEmpty()) return clean
        }
        val activeTask = state.tasks.firstOrNull { it.conversationId.trim() == cid }
        if (activeTask != null) {
            val cleanTask = sanitizeAgentConversationTitle(activeTask.title, maxChars = 42)
            if (cleanTask.isNotEmpty()) return cleanTask
        }
    }
    val firstUser = state.messages.firstOrNull { it.role == AgentMessageRole.USER && it.text.isNotBlank() }
    if (firstUser != null) {
        val clean = sanitizeAgentConversationTitle(firstUser.text, maxChars = 42)
        if (clean.isNotEmpty()) return clean
    }
    return shortPathLabel(state.selectedCwd)
}

fun currentAgentTopBarSubtitle(state: AgentSessionState): String {
    val agentLabel = state.selectedAgent?.name?.trim()?.ifBlank { null }
        ?: state.selectedAgentId.trim().ifBlank { null }
        ?: ""
    val workspaceLabel = shortPathLabel(state.selectedCwd).trim()
    val title = currentAgentConversationTitle(state).trim()
    return when {
        agentLabel.isNotEmpty() && workspaceLabel.isNotEmpty() -> "$agentLabel · $workspaceLabel"
        agentLabel.isNotEmpty() && title.isNotEmpty() && !agentLabel.equals(title, ignoreCase = true) -> agentLabel
        workspaceLabel.isNotEmpty() && !workspaceLabel.equals(title, ignoreCase = true) -> workspaceLabel
        else -> ""
    }
}

fun formatRelativeAge(unixSec: Long, nowSec: Long = System.currentTimeMillis() / 1000L): String {
    if (unixSec <= 0L) return ""
    val diff = (nowSec - unixSec).coerceAtLeast(0L)
    return when {
        diff < 60L -> "now"
        diff < 3600L -> "${diff / 60L}m"
        diff < 86400L -> "${diff / 3600L}h"
        diff < 86400L * 30L -> "${diff / 86400L}d"
        else -> "${diff / (86400L * 7L)}w"
    }
}

private fun normalizeHistoryOrigin(origin: String, source: String): String {
    val o = origin.trim().lowercase()
    if (o == "cli" || o == "client" || o == "deskpeer") return o
    return if (source.equals("deskpeer", ignoreCase = true)) "deskpeer" else "cli"
}

private fun normalizeArchiveFilter(raw: String): String = when (raw.trim().lowercase()) {
    "archived" -> "archived"
    "all" -> "all"
    else -> "active"
}

internal fun isBareFilesystemRootPath(raw: String): Boolean {
    val s = raw.trim()
    if (s.isEmpty()) return true
    if (s.all { it == '/' || it == '\\' }) return true
    val isDrive = s.length >= 2 && s[1] == ':' && s[0].isLetter()
    if (!isDrive) return false
    if (s.length == 2) return true
    return s.substring(2).all { it == '\\' || it == '/' }
}

private fun matchesArchiveFilter(archived: Boolean, filter: String): Boolean = when (filter) {
    "archived" -> archived
    "all" -> true
    else -> !archived
}

private fun normalizeProjectPathKey(path: String): String {
    var s = path.trim()
    val win = s.length >= 2 && s[1] == ':' || s.contains('\\')
    if (win) s = s.replace('/', '\\')
    while (s.length > 1 && (s.endsWith('/') || s.endsWith('\\'))) {
        if (win && s.length == 3 && s[1] == ':') break
        s = s.dropLast(1)
    }
    return if (win) s.lowercase() else s
}

private fun hasAnyChildProjectPath(parentPath: String, allPaths: List<String>): Boolean {
    val pKey = normalizeProjectPathKey(parentPath)
    if (pKey.isEmpty()) return false
    val sep = if (pKey.contains('\\') || (pKey.length >= 2 && pKey[1] == ':')) "\\" else "/"
    val prefix = if (pKey.endsWith(sep)) pKey else pKey + sep
    return allPaths.any { candidate ->
        val k = normalizeProjectPathKey(candidate)
        k.isNotEmpty() && k != pKey && k.startsWith(prefix)
    }
}
