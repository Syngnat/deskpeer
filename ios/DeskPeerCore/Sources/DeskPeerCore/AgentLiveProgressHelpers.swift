import Foundation

public enum AgentLiveProgressHelper {
    public static func unwrapShellCommand(_ raw: String) -> String {
        let s = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !s.isEmpty, let (exe, rest) = splitLeadingToken(s) else { return s }
        var base = lastPathComponentLower(exe)
        var args = rest
        if base == "env" {
            guard let (nextExe, nextRest) = splitLeadingToken(args) else { return s }
            base = lastPathComponentLower(nextExe)
            args = nextRest
        }
        switch base {
        case "pwsh", "pwsh.exe", "powershell", "powershell.exe":
            return extractPowerShellCommand(args) ?? s
        case "cmd", "cmd.exe":
            return extractWindowsCmdCommand(args) ?? s
        case "sh", "bash", "zsh", "fish", "dash", "ksh", "ash":
            return extractUnixShellCommand(args) ?? s
        default:
            return s
        }
    }

    public static func displayTool(_ tool: AgentToolItem) -> (name: String, summary: String) {
        let rawName = tool.name.trimmingCharacters(in: .whitespacesAndNewlines)
        let norm = rawName.lowercased()
        let displayName: String
        switch norm {
        case "commandexecution", "command_execution":
            displayName = "Shell"
        case "filechange", "file_change":
            displayName = "Edit"
        case "mcptoolcall", "mcp_tool_call":
            displayName = "MCP"
        case "websearch", "web_search":
            displayName = "Web Search"
        case "collabagenttoolcall", "collab_agent_tool_call":
            displayName = "Sub-agent"
        case "imageview", "image_view":
            displayName = "View Image"
        case "contextcompaction", "context_compaction":
            displayName = "Context"
        default:
            displayName = rawName.isEmpty ? "Tool" : rawName
        }
        let rawSummary = tool.summary.trimmingCharacters(in: .whitespacesAndNewlines)
        let isShellLike = norm.contains("bash") || norm.contains("exec") || norm.contains("run") ||
            norm.contains("shell") || norm.contains("cmd") || norm.contains("command")
        let displaySummary = (!rawSummary.isEmpty && isShellLike) ? unwrapShellCommand(rawSummary) : rawSummary
        return (displayName, displaySummary)
    }

    public static func liveTailPreview(_ raw: String, maxLines: Int = 5, maxChars: Int = 360) -> String {
        let norm = raw.replacingOccurrences(of: "\r\n", with: "\n")
            .trimmingCharacters(in: .whitespacesAndNewlines)
        guard !norm.isEmpty else { return "" }
        let lineLimit = maxLines > 0 ? maxLines : 5
        let charLimit = maxChars > 0 ? maxChars : 360
        let lines = norm.split(separator: "\n", omittingEmptySubsequences: false)
        var truncated = false
        let tailSlice: ArraySlice<Substring>
        if lines.count > lineLimit {
            tailSlice = lines.suffix(lineLimit)
            truncated = true
        } else {
            tailSlice = lines[...]
        }
        var joined = tailSlice.joined(separator: "\n").trimmingCharacters(in: .whitespacesAndNewlines)
        if joined.count > charLimit {
            joined = String(joined.suffix(charLimit)).trimmingCharacters(in: .whitespacesAndNewlines)
            truncated = true
        }
        if truncated && !joined.hasPrefix("…") {
            return "… " + joined
        }
        return joined
    }

    public static func formatElapsed(seconds: Int) -> String {
        guard seconds >= 1 else { return "" }
        if seconds < 60 {
            return "\(seconds)s"
        }
        let mins = seconds / 60
        let remSecs = seconds % 60
        if mins < 60 {
            return String(format: "%dm %02ds", mins, remSecs)
        }
        let hours = mins / 60
        let remMins = mins % 60
        return String(format: "%dh %02dm", hours, remMins)
    }

    public static func liveActivityText(for message: AgentChatMessage) -> String {
        if let ap = message.approval,
           ap.decision.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            let base = CoreL10n.t("等待审批确认")
            let title = ap.title.trimmingCharacters(in: .whitespacesAndNewlines)
            return title.isEmpty ? base : "\(base) · \(title)"
        }
        if let q = message.question {
            let st = q.status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            if st.isEmpty || st == "pending" {
                return CoreL10n.t("等待你的回答")
            }
        }
        if let runningTool = message.tools.last(where: { $0.status == .running }) {
            let disp = displayTool(runningTool)
            let detail = disp.summary.isEmpty ? disp.name : disp.summary
            return CoreL10n.f("正在执行：%@", detail)
        }
        if message.activePhase == "thinking" {
            return CoreL10n.t("思考中…")
        }
        if message.activePhase == "text" && !message.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            return CoreL10n.t("生成中…")
        }
        let st = message.statusText.trimmingCharacters(in: .whitespacesAndNewlines)
        if !st.isEmpty {
            return st
        }
        if !message.thinking.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty &&
            message.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            return CoreL10n.t("思考中…")
        }
        if !message.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            return CoreL10n.t("生成中…")
        }
        return CoreL10n.t("正在等待 Agent 响应…")
    }

    private static func lastPathComponentLower(_ raw: String) -> String {
        let normalized = raw.replacingOccurrences(of: "\\", with: "/")
        return (normalized.split(separator: "/").last.map(String.init) ?? normalized).lowercased()
    }

    private static func splitLeadingToken(_ raw: String) -> (String, String)? {
        let trimmed = raw.drop(while: { $0 == " " || $0 == "\t" })
        guard let first = trimmed.first else { return nil }
        if first == "\"" || first == "'" {
            var idx = trimmed.index(after: trimmed.startIndex)
            while idx < trimmed.endIndex {
                let ch = trimmed[idx]
                if ch == "\\" && first == "\"" {
                    let nextIdx = trimmed.index(after: idx)
                    if nextIdx < trimmed.endIndex {
                        idx = trimmed.index(after: nextIdx)
                        continue
                    }
                }
                if ch == first {
                    let tok = String(trimmed[trimmed.index(after: trimmed.startIndex)..<idx])
                    let rest = String(trimmed[trimmed.index(after: idx)...].drop(while: { $0 == " " || $0 == "\t" }))
                    return (tok, rest)
                }
                idx = trimmed.index(after: idx)
            }
            return nil
        }
        if let spaceIdx = trimmed.firstIndex(where: { $0 == " " || $0 == "\t" }) {
            let tok = String(trimmed[..<spaceIdx])
            let rest = String(trimmed[spaceIdx...].drop(while: { $0 == " " || $0 == "\t" }))
            return (tok, rest)
        }
        return (String(trimmed), "")
    }

    private static func trimOuterQuotes(_ raw: String) -> String {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed.count >= 2, let first = trimmed.first, let last = trimmed.last else { return trimmed }
        if (first == "'" && last == "'") || (first == "\"" && last == "\"") {
            let inner = String(trimmed.dropFirst().dropLast()).trimmingCharacters(in: .whitespacesAndNewlines)
            if !inner.isEmpty {
                return first == "\""
                    ? inner.replacingOccurrences(of: "\\\"", with: "\"")
                    : inner.replacingOccurrences(of: "''", with: "'")
            }
        }
        return trimmed
    }

    private static func extractPowerShellCommand(_ rest: String) -> String? {
        var cur = rest
        while !cur.isEmpty {
            guard let (tok, next) = splitLeadingToken(cur) else { return nil }
            switch tok.lowercased() {
            case "-command", "-c":
                let inner = trimOuterQuotes(next)
                return (!inner.isEmpty && inner != "-") ? inner : nil
            case "-nologo", "-noprofile", "-noninteractive", "-sta", "-mta", "-nop", "-nol", "-noni":
                cur = next
            case "-executionpolicy", "-ep", "-windowstyle", "-w", "-inputformat", "-outputformat", "-workingdirectory":
                guard let (_, next2) = splitLeadingToken(next) else { return nil }
                cur = next2
            default:
                return nil
            }
        }
        return nil
    }

    private static func extractWindowsCmdCommand(_ rest: String) -> String? {
        var cur = rest
        while !cur.isEmpty {
            guard let (tok, next) = splitLeadingToken(cur) else { return nil }
            switch tok.lowercased() {
            case "/c", "/k":
                let inner = trimOuterQuotes(next)
                return inner.isEmpty ? nil : inner
            case "/s", "/d", "/q", "/u", "/a", "/v:on", "/v:off", "/e:on", "/e:off":
                cur = next
            default:
                return nil
            }
        }
        return nil
    }

    private static func extractUnixShellCommand(_ rest: String) -> String? {
        var cur = rest
        while !cur.isEmpty {
            guard let (tok, next) = splitLeadingToken(cur) else { return nil }
            switch tok {
            case "-c", "-lc", "-cl", "-ic", "-ci", "-ec", "-ce", "-lce", "-elc":
                let inner = trimOuterQuotes(next)
                return inner.isEmpty ? nil : inner
            case "-l", "-i", "-e", "-u", "-x", "--login", "--noprofile", "--norc":
                cur = next
            default:
                return nil
            }
        }
        return nil
    }
}
