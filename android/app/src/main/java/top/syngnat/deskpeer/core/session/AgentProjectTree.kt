package top.syngnat.deskpeer.core.session

import top.syngnat.deskpeer.core.model.AgentHistoryItem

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
                    it.title.lowercase().contains(needle) || it.conversationId.lowercase().contains(needle)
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
            .thenByDescending { it.sessions.isNotEmpty() }
            .thenByDescending { it.lastUsedAt }
            .thenByDescending { it.sessionCount }
            .thenBy { it.name.lowercase() },
    )
}

fun currentAgentConversationTitle(state: AgentSessionState): String {
    val cid = state.conversationId.trim()
    if (cid.isNotEmpty()) {
        val found = state.history.firstOrNull { it.conversationId == cid && it.title.isNotBlank() }
        if (found != null) return found.title.trim()
    }
    val firstUser = state.messages.firstOrNull { it.role == AgentMessageRole.USER && it.text.isNotBlank() }
    if (firstUser != null) {
        val single = firstUser.text.replace('\n', ' ').trim()
        return if (single.length > 42) single.take(42) + "…" else single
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

private fun isBareFilesystemRootPath(raw: String): Boolean {
    val s = raw.trim()
    if (s.isEmpty() || s == "/" || s == "\\") return true
    val isDrive = s.length >= 2 && s[1] == ':' && s[0].isLetter()
    if (s.length == 2 && isDrive) return true
    return s.length == 3 && isDrive && (s[2] == '\\' || s[2] == '/')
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
