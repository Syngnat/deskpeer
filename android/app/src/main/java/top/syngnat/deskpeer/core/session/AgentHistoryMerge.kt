package top.syngnat.deskpeer.core.session

import top.syngnat.deskpeer.core.model.AgentHistoryItem

internal fun mergeCatalogHistory(
    catalogItems: List<AgentHistoryItem>,
    existing: List<AgentHistoryItem>,
): List<AgentHistoryItem> {
    if (existing.none { it.archived }) return catalogItems
    val out = ArrayList<AgentHistoryItem>(catalogItems.size + existing.count { it.archived })
    val seen = HashSet<String>(out.size)
    catalogItems.forEach { item ->
        out += item
        seen += historyMergeKey(item)
    }
    existing.forEach { item ->
        if (!item.archived) return@forEach
        val key = historyMergeKey(item)
        if (seen.add(key)) out += item
    }
    return out
}

private fun historyMergeKey(item: AgentHistoryItem): String =
    item.agentId.trim().lowercase() + "\u0000" + item.conversationId.trim()
