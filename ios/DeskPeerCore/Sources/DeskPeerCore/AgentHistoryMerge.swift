import Foundation

public enum AgentHistoryMerge {
    public static func mergeCatalog(
        _ catalogItems: [AgentHistoryItem],
        existing: [AgentHistoryItem]
    ) -> [AgentHistoryItem] {
        guard existing.contains(where: \.archived) else { return catalogItems }
        var out = catalogItems
        var seen = Set(catalogItems.map { historyKey($0) })
        for item in existing where item.archived {
            let key = historyKey(item)
            if seen.insert(key).inserted {
                out.append(item)
            }
        }
        return out
    }

    private static func historyKey(_ item: AgentHistoryItem) -> String {
        item.agentId.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() + "\u{0}" +
            item.conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
    }
}
