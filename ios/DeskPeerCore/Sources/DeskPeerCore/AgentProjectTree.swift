import Foundation

public struct AgentProjectGroup: Equatable, Identifiable, Sendable {
    public var id: String { path }
    public var path: String
    public var name: String
    public var allowed: Bool
    public var isCurrent: Bool
    public var lastUsedAt: Int64
    public var sessionCount: Int
    public var sessions: [AgentHistoryItem]

    public init(
        path: String,
        name: String,
        allowed: Bool,
        isCurrent: Bool,
        lastUsedAt: Int64,
        sessionCount: Int,
        sessions: [AgentHistoryItem]
    ) {
        self.path = path
        self.name = name
        self.allowed = allowed
        self.isCurrent = isCurrent
        self.lastUsedAt = lastUsedAt
        self.sessionCount = sessionCount
        self.sessions = sessions
    }
}

public enum AgentProjectTreeBuilder {
    private final class Accum {
        let path: String
        let name: String
        var allowed: Bool
        let isCurrent: Bool
        var lastUsedAt: Int64
        var sessionCount: Int
        var sessions: [AgentHistoryItem] = []
        var seenIds: Set<String> = []

        init(
            path: String,
            name: String,
            allowed: Bool,
            isCurrent: Bool,
            lastUsedAt: Int64,
            sessionCount: Int
        ) {
            self.path = path
            self.name = name
            self.allowed = allowed
            self.isCurrent = isCurrent
            self.lastUsedAt = lastUsedAt
            self.sessionCount = sessionCount
        }
    }

    public static func build(
        state: AgentSessionState,
        originFilter: String = "",
        query: String = "",
        archiveFilter: String = "active",
        hideEmptyWorkspaces: Bool = false
    ) -> [AgentProjectGroup] {
        let agentId = state.selectedAgentId.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let origin = originFilter.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let needle = query.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let archive = normalizeArchiveFilter(archiveFilter)

        var byKey: [String: Accum] = [:]
        var orderedKeys: [String] = []
        var hasAgentProjects = false

        @discardableResult
        func ensure(
            rawPath: String,
            allowed: Bool,
            lastUsedAt: Int64,
            sessionCount: Int
        ) -> Accum? {
            let trimmed = rawPath.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !trimmed.isEmpty else { return nil }
            let key = AgentPathHelper.normalizedKey(trimmed)
            guard !key.isEmpty else { return nil }
            if let existing = byKey[key] {
                if allowed { existing.allowed = true }
                if lastUsedAt > existing.lastUsedAt { existing.lastUsedAt = lastUsedAt }
                if sessionCount > existing.sessionCount { existing.sessionCount = sessionCount }
                return existing
            }
            let last = AgentPathHelper.lastComponent(of: trimmed)
            let created = Accum(
                path: trimmed,
                name: last.isEmpty ? trimmed : last,
                allowed: allowed,
                isCurrent: AgentPathHelper.pathsEqual(trimmed, state.selectedCwd),
                lastUsedAt: lastUsedAt,
                sessionCount: sessionCount
            )
            byKey[key] = created
            orderedKeys.append(key)
            return created
        }

        let selectedCwd = state.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines)
        if archive != "archived" {
            for ws in state.discoveredWorkspaces {
                if !ws.allowed && !state.canManageRoots { continue }
                if isBareFilesystemRootPath(ws.path) && ws.sessionCount <= 0 && !AgentPathHelper.pathsEqual(ws.path, selectedCwd) {
                    continue
                }
                let match = agentId.isEmpty || ws.agentIds.isEmpty || ws.agentIds.contains {
                    $0.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == agentId
                }
                if !agentId.isEmpty && !match { continue }
                if ensure(
                    rawPath: ws.path,
                    allowed: ws.allowed,
                    lastUsedAt: ws.lastUsedAt,
                    sessionCount: ws.sessionCount
                ) != nil {
                    hasAgentProjects = true
                }
            }
            if !selectedCwd.isEmpty {
                ensure(rawPath: selectedCwd, allowed: true, lastUsedAt: 0, sessionCount: 0)
            }
            for task in state.tasks where AgentBackgroundReattach.isActiveTaskStatus(task.status) {
                guard task.crewRole.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() != "worker" else { continue }
                let tAgent = task.agentId.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
                if !agentId.isEmpty && !tAgent.isEmpty && tAgent != agentId { continue }
                let tCwd = task.cwd.trimmingCharacters(in: .whitespacesAndNewlines)
                guard !tCwd.isEmpty else { continue }
                let itemAllowed = state.allowedRoots.isEmpty ||
                    state.allowedRoots.contains(where: { AgentPathHelper.isPath(tCwd, withinRoot: $0) })
                guard itemAllowed || state.canManageRoots else { continue }
                if ensure(rawPath: tCwd, allowed: itemAllowed, lastUsedAt: max(task.updatedAt, task.createdAt), sessionCount: 0) != nil {
                    hasAgentProjects = true
                }
            }
        }

        for item in state.recentSessions {
            let hAgent = item.agentId.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            if !agentId.isEmpty && !hAgent.isEmpty && hAgent != agentId { continue }
            if !matchesArchiveFilter(item.archived, archive) { continue }
            if !origin.isEmpty && item.effectiveOrigin != origin { continue }
            let rawCwd = item.cwd.trimmingCharacters(in: .whitespacesAndNewlines)
            let cwd = rawCwd.isEmpty ? selectedCwd : rawCwd
            let itemAllowed = state.allowedRoots.isEmpty ||
                state.allowedRoots.contains(where: { AgentPathHelper.isPath(cwd, withinRoot: $0) })
            if !itemAllowed && !state.canManageRoots { continue }
            guard let acc = ensure(
                rawPath: cwd,
                allowed: itemAllowed,
                lastUsedAt: item.updatedAt,
                sessionCount: 0
            ) else { continue }
            hasAgentProjects = true
            let cid = item.conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !cid.isEmpty, acc.seenIds.insert(cid).inserted else { continue }
            acc.sessions.append(item)
            if item.updatedAt > acc.lastUsedAt {
                acc.lastUsedAt = item.updatedAt
            }
        }
        if archive != "archived" && !hasAgentProjects && state.discoveredWorkspaces.isEmpty {
            for root in state.allowedRoots where !isBareFilesystemRootPath(root) {
                ensure(rawPath: root, allowed: true, lastUsedAt: 0, sessionCount: 0)
            }
        }

        let allAccums = orderedKeys.compactMap { byKey[$0] }
        let hasChildWorkspaces = allAccums.contains { !$0.sessions.isEmpty || $0.sessionCount > 0 }
        let anyNonEmptyWorkspace = allAccums.contains {
            !$0.sessions.isEmpty ||
                $0.sessionCount > 0 ||
                AgentBackgroundStatusHelper.hasActiveTask(inWorkspace: $0.path, agentId: agentId, in: state)
        }
        let allPaths = allAccums.map(\.path)

        var groups: [AgentProjectGroup] = []
        groups.reserveCapacity(allAccums.count)
        for acc in allAccums {
            let sortedSessions = acc.sessions.sorted {
                if $0.pinned != $1.pinned { return $0.pinned }
                return $0.updatedAt > $1.updatedAt
            }
            let count = max(sortedSessions.count, acc.sessionCount)
            if isBareFilesystemRootPath(acc.path) && count == 0 && !acc.isCurrent {
                continue
            }
            if hasChildWorkspaces && !acc.isCurrent && sortedSessions.isEmpty && count == 0 && needle.isEmpty {
                if hasAnyChildProjectPath(parentPath: acc.path, allPaths: allPaths) {
                    continue
                }
            }
            let filteredSessions: [AgentHistoryItem]
            if needle.isEmpty {
                filteredSessions = sortedSessions
            } else {
                let nameMatch = acc.name.lowercased().contains(needle) || acc.path.lowercased().contains(needle)
                if nameMatch {
                    filteredSessions = sortedSessions
                } else {
                    let matched = sortedSessions.filter {
                        let clean = AgentTitleSanitizer.sanitize($0.title, conversationId: $0.conversationId)
                        return clean.lowercased().contains(needle) ||
                            $0.title.lowercased().contains(needle) ||
                            $0.conversationId.lowercased().contains(needle)
                    }
                    if matched.isEmpty { continue }
                    filteredSessions = matched
                }
            }
            let hasLiveTask = AgentBackgroundStatusHelper.hasActiveTask(inWorkspace: acc.path, agentId: agentId, in: state)
            if hideEmptyWorkspaces && anyNonEmptyWorkspace && count == 0 && !acc.isCurrent && !hasLiveTask {
                continue
            }
            groups.append(AgentProjectGroup(
                path: acc.path,
                name: acc.name,
                allowed: acc.allowed,
                isCurrent: acc.isCurrent,
                lastUsedAt: acc.lastUsedAt,
                sessionCount: count,
                sessions: filteredSessions
            ))
        }

        return groups.sorted { lhs, rhs in
            if lhs.isCurrent != rhs.isCurrent { return lhs.isCurrent }
            let lhsActive = AgentBackgroundStatusHelper.hasActiveTask(inWorkspace: lhs.path, agentId: agentId, in: state)
            let rhsActive = AgentBackgroundStatusHelper.hasActiveTask(inWorkspace: rhs.path, agentId: agentId, in: state)
            if lhsActive != rhsActive { return lhsActive }
            let lhsHas = !lhs.sessions.isEmpty || lhs.sessionCount > 0
            let rhsHas = !rhs.sessions.isEmpty || rhs.sessionCount > 0
            if lhsHas != rhsHas { return lhsHas }
            if lhs.lastUsedAt != rhs.lastUsedAt { return lhs.lastUsedAt > rhs.lastUsedAt }
            if lhs.sessionCount != rhs.sessionCount { return lhs.sessionCount > rhs.sessionCount }
            return lhs.name.lowercased() < rhs.name.lowercased()
        }
    }

    public static func currentConversationTitle(state: AgentSessionState) -> String {
        let cid = state.conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
        if !cid.isEmpty,
           let found = state.recentSessions.first(where: { $0.conversationId == cid }) {
            let clean = AgentTitleSanitizer.sanitize(found.title, conversationId: cid)
            if !clean.isEmpty {
                return clean
            }
        }
        if let firstUser = state.messages.first(where: {
            $0.role == .user && !$0.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        }) {
            let clean = AgentTitleSanitizer.sanitize(firstUser.text, conversationId: cid, maxChars: 42)
            if !clean.isEmpty {
                return clean
            }
        }
        let last = AgentPathHelper.lastComponent(of: state.selectedCwd)
        return last.isEmpty ? state.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines) : last
    }

    public static func currentTopBarSubtitle(state: AgentSessionState) -> String {
        let agentName = state.selectedAgent?.name.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let agentId = state.selectedAgentId.trimmingCharacters(in: .whitespacesAndNewlines)
        let agentLabel = agentName.isEmpty ? agentId : agentName
        let cwd = state.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines)
        let last = AgentPathHelper.lastComponent(of: cwd)
        let workspaceLabel = last.isEmpty ? cwd : last
        let title = currentConversationTitle(state: state).trimmingCharacters(in: .whitespacesAndNewlines)
        if !agentLabel.isEmpty && !workspaceLabel.isEmpty {
            return "\(agentLabel) · \(workspaceLabel)"
        }
        if !agentLabel.isEmpty && !title.isEmpty && agentLabel.caseInsensitiveCompare(title) != .orderedSame {
            return agentLabel
        }
        if !workspaceLabel.isEmpty && workspaceLabel.caseInsensitiveCompare(title) != .orderedSame {
            return workspaceLabel
        }
        return ""
    }

    public static func formatRelativeAge(
        unixSec: Int64,
        nowSec: Int64 = Int64(Date().timeIntervalSince1970)
    ) -> String {
        guard unixSec > 0 else { return "" }
        let diff = max(0, nowSec - unixSec)
        if diff < 60 { return "now" }
        if diff < 3600 { return "\(diff / 60)m" }
        if diff < 86400 { return "\(diff / 3600)h" }
        if diff < 86400 * 30 { return "\(diff / 86400)d" }
        return "\(diff / (86400 * 7))w"
    }

    private static func normalizeArchiveFilter(_ raw: String) -> String {
        switch raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "archived": return "archived"
        case "all": return "all"
        default: return "active"
        }
    }

    private static func matchesArchiveFilter(_ archived: Bool, _ filter: String) -> Bool {
        switch filter {
        case "archived": return archived
        case "all": return true
        default: return !archived
        }
    }

    private static func isBareFilesystemRootPath(_ raw: String) -> Bool {
        AgentPathHelper.isBareFilesystemRoot(raw)
    }

    private static func hasAnyChildProjectPath(parentPath: String, allPaths: [String]) -> Bool {
        let parentKey = AgentPathHelper.normalizedKey(parentPath)
        guard !parentKey.isEmpty else { return false }
        return allPaths.contains { candidate in
            let candKey = AgentPathHelper.normalizedKey(candidate)
            return !candKey.isEmpty && candKey != parentKey && AgentPathHelper.isPath(candidate, withinRoot: parentPath)
        }
    }
}
