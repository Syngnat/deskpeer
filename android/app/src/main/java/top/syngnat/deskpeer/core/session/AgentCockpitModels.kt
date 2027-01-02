package top.syngnat.deskpeer.core.session

import top.syngnat.deskpeer.core.model.AgentArtifact
import top.syngnat.deskpeer.core.model.AgentAttachment
import top.syngnat.deskpeer.core.model.AgentReviewFinding
import top.syngnat.deskpeer.core.model.AgentSlashCommandInfo
import top.syngnat.deskpeer.core.model.Wire
import java.util.Locale

data class AgentArtifactDownload(
    val artifact: AgentArtifact,
    val attachment: AgentAttachment? = null,
    val bytes: ByteArray = ByteArray(0),
    val downloading: Boolean = false,
    val error: String? = null,
) {
    override fun equals(other: Any?): Boolean {
        if (this === other) return true
        if (other !is AgentArtifactDownload) return false
        return artifact == other.artifact &&
            attachment == other.attachment &&
            bytes.contentEquals(other.bytes) &&
            downloading == other.downloading &&
            error == other.error
    }

    override fun hashCode(): Int {
        var result = artifact.hashCode()
        result = 31 * result + (attachment?.hashCode() ?: 0)
        result = 31 * result + bytes.contentHashCode()
        result = 31 * result + downloading.hashCode()
        result = 31 * result + (error?.hashCode() ?: 0)
        return result
    }
}

data class AgentSlashSuggestion(
    val command: String,
    val description: String = "",
    val isCli: Boolean = false,
    val builtIn: AgentSlashCommand? = null,
)

enum class AgentSlashCommand(
    val command: String,
    val isLocalAction: Boolean,
) {
    DIFF("/diff", true),
    TEST("/test", false),
    UNDO("/undo", true),
    STATUS("/status", true),
    SCREENSHOT("/screenshot", true),
    REVIEW("/review", true),
    HANDOFF("/handoff", true),
    CREW("/crew", true),
    ;

    companion object {
        fun normalizeSlashInput(prefix: String): String {
            val trimmed = prefix.trimStart()
            if (trimmed.isEmpty()) return ""
            return when (trimmed[0]) {
                '／', '、' -> "/" + trimmed.substring(1)
                else -> trimmed
            }
        }

        fun matching(prefix: String): List<AgentSlashCommand> {
            val clean = normalizeSlashInput(prefix).lowercase()
            if (!clean.startsWith("/") || clean.contains('\n')) return emptyList()
            if (clean.contains(' ')) return emptyList()
            return entries.filter { it.command.startsWith(clean) }
        }

        fun matchingAll(
            prefix: String,
            cliCommands: List<AgentSlashCommandInfo>,
        ): List<AgentSlashSuggestion> {
            val clean = normalizeSlashInput(prefix).lowercase()
            if (!clean.startsWith("/") || clean.contains('\n')) return emptyList()
            if (clean.contains(' ')) return emptyList()

            val out = ArrayList<AgentSlashSuggestion>(cliCommands.size + entries.size)
            val seen = HashSet<String>()
            for (cli in cliCommands) {
                var cmd = cli.command.trim()
                if (cmd.isEmpty()) continue
                if (!cmd.startsWith("/")) cmd = "/$cmd"
                val key = cmd.lowercase()
                if (key.startsWith(clean) && seen.add(key)) {
                    out += AgentSlashSuggestion(
                        command = cmd,
                        description = cli.description.trim(),
                        isCli = true,
                        builtIn = null,
                    )
                }
            }
            for (item in entries) {
                val key = item.command.lowercase()
                if (key.startsWith(clean) && seen.add(key)) {
                    out += AgentSlashSuggestion(
                        command = item.command,
                        description = "",
                        isCli = false,
                        builtIn = item,
                    )
                }
            }
            return out
        }
    }
}

enum class AgentToolCategory {
    READ,
    EDIT,
    RUN,
    SEARCH,
    OTHER,
}

data class AgentToolGroup(
    val id: String,
    val category: AgentToolCategory,
    val tools: List<AgentToolCard>,
) {
    val isRunning: Boolean
        get() = tools.any { it.status == AgentToolStatus.RUNNING }

    val hasError: Boolean
        get() = tools.any { it.status == AgentToolStatus.ERROR }
}

fun classifyAgentToolKind(rawName: String): AgentToolCategory =
    when (rawName.trim().lowercase()) {
        "create", "edit", "edit_file", "write", "write_file", "write_to_file",
        "replace_file_content", "multi_replace_file_content",
        "multiedit", "notebookedit", "file_change", "filechange",
        "apply_patch", "patch", "str_replace_editor", "str_replace",
        "create_file", "delete_file", "save_file", "update_file", "modify_file" ->
            AgentToolCategory.EDIT
        "bash", "shell", "run_command", "exec", "execute",
        "command_execution", "commandexecution", "exec_command", "shell_command",
        "local_shell", "local_shell_call", "run_shell_command", "execute_command",
        "terminal", "write_stdin", "command", "cmd" ->
            AgentToolCategory.RUN
        "read", "read_file", "view_file", "view_file_outline", "view_code_item",
        "open_file", "view_image", "imageview", "cat", "get_file" ->
            AgentToolCategory.READ
        "grep", "grep_search", "search", "find_by_name", "glob", "list_dir",
        "ls", "list_files", "listfiles", "web_search", "websearch", "web_search_call",
        "webfetch", "fetch", "search_web" ->
            AgentToolCategory.SEARCH
        else -> AgentToolCategory.OTHER
    }

fun classifyAgentTool(tool: AgentToolCard): AgentToolCategory =
    classifyAgentToolKind(tool.name)

fun unwrapAgentShellCommand(raw: String): String {
    val s = raw.trim()
    if (s.isEmpty()) return ""
    val (exe, rest) = splitLeadingCmdToken(s) ?: return s
    var base = exe.replace('\\', '/').substringAfterLast('/').lowercase()
    var args = rest
    if (base == "env") {
        val (nextExe, nextRest) = splitLeadingCmdToken(args) ?: return s
        base = nextExe.replace('\\', '/').substringAfterLast('/').lowercase()
        args = nextRest
    }
    return when (base) {
        "pwsh", "pwsh.exe", "powershell", "powershell.exe" -> extractPowerShellCommand(args) ?: s
        "cmd", "cmd.exe" -> extractWindowsCmdCommand(args) ?: s
        "sh", "bash", "zsh", "fish", "dash", "ksh", "ash" -> extractUnixShellCommand(args) ?: s
        else -> s
    }
}

private fun splitLeadingCmdToken(s: String): Pair<String, String>? {
    val trimmed = s.trimStart(' ', '\t')
    if (trimmed.isEmpty()) return null
    val first = trimmed[0]
    if (first == '"' || first == '\'') {
        var i = 1
        while (i < trimmed.length) {
            if (trimmed[i] == '\\' && first == '"' && i + 1 < trimmed.length) {
                i += 2
                continue
            }
            if (trimmed[i] == first) {
                return trimmed.substring(1, i) to trimmed.substring(i + 1).trimStart(' ', '\t')
            }
            i++
        }
        return null
    }
    val idx = trimmed.indexOfFirst { it == ' ' || it == '\t' }
    if (idx < 0) return trimmed to ""
    return trimmed.substring(0, idx) to trimmed.substring(idx + 1).trimStart(' ', '\t')
}

private fun trimOuterShellQuotes(s: String): String {
    val trimmed = s.trim()
    if (trimmed.length < 2) return trimmed
    val first = trimmed.first()
    val last = trimmed.last()
    if ((first == '\'' && last == '\'') || (first == '"' && last == '"')) {
        val inner = trimmed.substring(1, trimmed.length - 1).trim()
        if (inner.isNotEmpty()) {
            return if (first == '"') inner.replace("\\\"", "\"") else inner.replace("''", "'")
        }
    }
    return trimmed
}

private fun extractPowerShellCommand(rest: String): String? {
    var cur = rest
    while (cur.isNotEmpty()) {
        val (tok, next) = splitLeadingCmdToken(cur) ?: return null
        when (tok.lowercase()) {
            "-command", "-c" -> {
                val inner = trimOuterShellQuotes(next)
                return if (inner.isNotEmpty() && inner != "-") inner else null
            }
            "-nologo", "-noprofile", "-noninteractive", "-sta", "-mta", "-nop", "-nol", "-noni" -> cur = next
            "-executionpolicy", "-ep", "-windowstyle", "-w", "-inputformat", "-outputformat", "-workingdirectory" -> {
                val (_, next2) = splitLeadingCmdToken(next) ?: return null
                cur = next2
            }
            else -> return null
        }
    }
    return null
}

private fun extractWindowsCmdCommand(rest: String): String? {
    var cur = rest
    while (cur.isNotEmpty()) {
        val (tok, next) = splitLeadingCmdToken(cur) ?: return null
        when (tok.lowercase()) {
            "/c", "/k" -> {
                val inner = trimOuterShellQuotes(next)
                return inner.ifEmpty { null }
            }
            "/s", "/d", "/q", "/u", "/a", "/v:on", "/v:off", "/e:on", "/e:off" -> cur = next
            else -> return null
        }
    }
    return null
}

private fun extractUnixShellCommand(rest: String): String? {
    var cur = rest
    while (cur.isNotEmpty()) {
        val (tok, next) = splitLeadingCmdToken(cur) ?: return null
        when (tok) {
            "-c", "-lc", "-cl", "-ic", "-ci", "-ec", "-ce", "-lce", "-elc" -> {
                val inner = trimOuterShellQuotes(next)
                return inner.ifEmpty { null }
            }
            "-l", "-i", "-e", "-u", "-x", "--login", "--noprofile", "--norc" -> cur = next
            else -> return null
        }
    }
    return null
}

fun formatAgentToolDisplay(tool: AgentToolCard, fallbackName: String = "Tool"): Pair<String, String> {
    val rawName = tool.name.trim()
    val normName = rawName.lowercase()
    val displayName = when (normName) {
        "commandexecution", "command_execution" -> "Shell"
        "filechange", "file_change" -> "Edit"
        "mcptoolcall", "mcp_tool_call" -> "MCP"
        "websearch", "web_search" -> "Web Search"
        "collabagenttoolcall", "collab_agent_tool_call" -> "Sub-agent"
        "imageview", "image_view" -> "View Image"
        "contextcompaction", "context_compaction" -> "Context"
        else -> rawName.ifBlank { fallbackName }
    }
    val cleanSummary = cleanAgentToolSummary(tool.summary)
    val displaySummary = if (cleanSummary.isNotEmpty() && classifyAgentTool(tool) == AgentToolCategory.RUN) {
        unwrapAgentShellCommand(cleanSummary)
    } else {
        cleanSummary
    }
    return displayName to displaySummary
}

fun liveTailPreview(raw: String, maxLines: Int = 5, maxChars: Int = 360): String {
    val norm = raw.replace("\r\n", "\n").trim()
    if (norm.isEmpty()) return ""
    val limitLines = if (maxLines > 0) maxLines else 5
    val limitChars = if (maxChars > 0) maxChars else 360
    val lines = norm.split('\n')
    var truncated = false
    val tailLines = if (lines.size > limitLines) {
        truncated = true
        lines.takeLast(limitLines)
    } else {
        lines
    }
    var joined = tailLines.joinToString("\n").trim()
    if (joined.length > limitChars) {
        joined = joined.takeLast(limitChars).trim()
        truncated = true
    }
    return if (truncated && !joined.startsWith("…")) "… $joined" else joined
}

fun formatAgentElapsed(elapsedMs: Long): String {
    if (elapsedMs < 1000L) return ""
    val secs = elapsedMs / 1000L
    if (secs < 60L) return "${secs}s"
    val mins = secs / 60L
    val remSecs = secs % 60L
    if (mins < 60L) return String.format(Locale.US, "%dm %02ds", mins, remSecs)
    val hours = mins / 60L
    val remMins = mins % 60L
    return String.format(Locale.US, "%dh %02dm", hours, remMins)
}

/**
 * Formats an elapsed millisecond counter as a fixed-width live clock (`00:05`, `01:24`, `1:02:05`)
 * for streaming assistant cards.
 */
fun formatAgentElapsedClock(elapsedMs: Long): String {
    val totalSecs = (elapsedMs.coerceAtLeast(0L)) / 1000L
    val hours = totalSecs / 3600L
    val mins = (totalSecs % 3600L) / 60L
    val secs = totalSecs % 60L
    return if (hours > 0L) {
        String.format(Locale.US, "%d:%02d:%02d", hours, mins, secs)
    } else {
        String.format(Locale.US, "%02d:%02d", mins, secs)
    }
}

data class AgentToolActivitySummary(
    val visibleCount: Int = 0,
    val editedFiles: Int = 0,
    val editActions: Int = 0,
    val commandsRun: Int = 0,
    val runningCount: Int = 0,
    val failedCount: Int = 0,
    val isActive: Boolean = false,
    val activeToolSummary: String = "",
    val activeToolName: String = "",
)

fun cleanAgentToolSummary(raw: String): String {
    var s = raw.trim()
    if (s.isEmpty()) return ""
    if (s.length >= 2 && s.startsWith("\"") && s.endsWith("\"") && !s.endsWith("…\"")) {
        s = s.substring(1, s.length - 1)
            .replace("\\\\", "\\")
            .replace("\\\"", "\"")
    } else if (s.startsWith("\"") && s.endsWith("…\"")) {
        val inner = s.substring(1, s.length - 2)
            .replace("\\\\", "\\")
            .replace("\\\"", "\"")
        s = "$inner…"
    } else if (s.startsWith("\"") && s.contains("\\\\")) {
        s = s.substring(1)
            .replace("\\\\", "\\")
            .replace("\\\"", "\"")
    }
    return s.replace('\r', ' ').replace('\n', ' ').trim()
}

data class AgentStatusTemplates(
    val startingMcp: (String) -> String,
    val mcpReady: (String) -> String,
    val retrying: (String) -> String,
    val planProgress: (String) -> String,
    val stepProgress: (String, String) -> String,
    val worktreeReady: (String) -> String,
    val thinking: String,
    val planning: String,
    val running: String,
    val waitingApproval: String,
    val waitingAnswer: String,
    val preparingCheckpoint: String = "Preparing workspace checkpoint…",
    val startingAgent: (String) -> String = { "Starting $it…" },
    val startingGeneric: String = "Starting…",
    val waitingModelResponse: String = "Waiting for model response…",
    val reconnectingTask: String = AgentStreamReducer.RECONNECTING_TASK_STATUS,
)

fun localizeAgentStatus(raw: String, templates: AgentStatusTemplates): String {
    val s = raw.trim()
    if (s.isEmpty()) return ""
    if (s.startsWith("Starting MCP server: ")) {
        return templates.startingMcp(s.removePrefix("Starting MCP server: ").trim())
    }
    if (s.startsWith("MCP ready: ")) {
        return templates.mcpReady(s.removePrefix("MCP ready: ").trim())
    }
    if (s.startsWith("Retrying: ")) {
        return templates.retrying(s.removePrefix("Retrying: ").trim())
    }
    if (s.startsWith("Plan progress: ")) {
        return templates.planProgress(s.removePrefix("Plan progress: ").trim())
    }
    if (s.startsWith("Isolated Git worktree ready: ")) {
        return templates.worktreeReady(s.removePrefix("Isolated Git worktree ready: ").trim())
    }
    if (s.startsWith("Step ")) {
        val rest = s.removePrefix("Step ")
        val sep = rest.indexOf(": ")
        if (sep > 0) {
            val frac = rest.substring(0, sep).trim()
            val step = rest.substring(sep + 2).trim()
            if (frac.contains('/')) {
                return templates.stepProgress(frac, step)
            }
        }
    }
    when (s.lowercase()) {
        "thinking…", "thinking..." -> return templates.thinking
        "planning…", "planning..." -> return templates.planning
        "running", "running…", "running..." -> return templates.running
        "waiting for approval" -> return templates.waitingApproval
        "waiting for your answer" -> return templates.waitingAnswer
        "preparing workspace checkpoint…",
        "preparing workspace checkpoint...",
        "preparing workspace checkpoint",
        -> return templates.preparingCheckpoint
        "waiting for model response…",
        "waiting for model response...",
        "waiting for model response",
        -> return templates.waitingModelResponse
        "starting…", "starting...", "starting …", "starting ..." -> return templates.startingGeneric
        "reconnecting — task continues on remote host…",
        "reconnecting — task continues on remote host...",
        "reconnecting - task continues on remote host…",
        "reconnecting - task continues on remote host...",
        -> return templates.reconnectingTask
    }
    if (s.startsWith("Starting ", ignoreCase = true)) {
        val target = s.substring("Starting ".length)
            .removeSuffix("…")
            .removeSuffix("...")
            .trim()
        return if (target.isEmpty()) templates.startingGeneric else templates.startingAgent(target)
    }
    return s
}

fun localizeAgentGitNotice(
    raw: String,
    staged: String,
    unstaged: String,
    removedWorktree: String,
    committed: (String) -> String,
    switchedBranch: (String) -> String,
): String {
    val s = raw.trim()
    if (s.isEmpty()) return ""
    return when {
        s == "Staged changes." -> staged
        s == "Unstaged changes." -> unstaged
        s == "Removed isolated worktree." -> removedWorktree
        s.startsWith("Committed ") -> committed(s.removePrefix("Committed ").trim())
        s.startsWith("Switched to branch ") -> switchedBranch(s.removePrefix("Switched to branch ").trim())
        else -> s
    }
}

fun summarizeAgentToolActivity(
    tools: List<AgentToolCard>,
    streaming: Boolean = false,
): AgentToolActivitySummary {
    val visible = tools.filterNot {
        val n = it.name.trim().lowercase()
        n == "update_focus" || n == "update_steps"
    }
    if (visible.isEmpty()) return AgentToolActivitySummary()
    var running = 0
    var failed = 0
    var commandsRun = 0
    var editActions = 0
    val editedFilesSet = HashSet<String>()
    var unlabelledEdits = 0
    var activeTool: AgentToolCard? = null

    for (tc in visible) {
        when (tc.status) {
            AgentToolStatus.RUNNING -> {
                running++
                activeTool = tc
            }
            AgentToolStatus.ERROR -> failed++
            AgentToolStatus.DONE -> Unit
        }
        when (classifyAgentTool(tc)) {
            AgentToolCategory.EDIT -> {
                editActions++
                val clean = cleanAgentToolSummary(tc.summary)
                if (clean.isNotEmpty()) {
                    var added = 0
                    for (part in clean.split(", ")) {
                        val p = part.trim()
                        if (p.isEmpty()) continue
                        editedFilesSet += p.replace('\\', '/').removePrefix("./").lowercase()
                        added++
                    }
                    if (added == 0) unlabelledEdits++
                } else {
                    unlabelledEdits++
                }
            }
            AgentToolCategory.RUN -> commandsRun++
            else -> Unit
        }
    }
    val activeSummary = activeTool?.let { tc ->
        val clean = cleanAgentToolSummary(tc.summary)
        if (classifyAgentTool(tc) == AgentToolCategory.RUN) unwrapAgentShellCommand(clean) else clean
    }.orEmpty()
    return AgentToolActivitySummary(
        visibleCount = visible.size,
        editedFiles = editedFilesSet.size + unlabelledEdits,
        editActions = editActions,
        commandsRun = commandsRun,
        runningCount = running,
        failedCount = failed,
        isActive = running > 0 || streaming,
        activeToolSummary = activeSummary,
        activeToolName = activeTool?.name?.trim().orEmpty(),
    )
}

fun groupAgentTools(tools: List<AgentToolCard>): List<AgentToolGroup> {
    val visible = tools.filterNot {
        val n = it.name.trim().lowercase()
        n == "update_focus" || n == "update_steps"
    }
    if (visible.isEmpty()) return emptyList()
    val groups = mutableListOf<AgentToolGroup>()
    var currentCategory: AgentToolCategory? = null
    val bucket = mutableListOf<AgentToolCard>()

    fun flush() {
        if (bucket.isEmpty()) return
        val cat = currentCategory ?: AgentToolCategory.OTHER
        groups += AgentToolGroup(
            id = "${cat.name}-${bucket.first().id}",
            category = cat,
            tools = bucket.toList(),
        )
        bucket.clear()
    }

    for (tool in visible) {
        val cat = classifyAgentTool(tool)
        if (cat != currentCategory && bucket.isNotEmpty()) {
            flush()
        }
        currentCategory = cat
        bucket += tool
    }
    flush()
    return groups
}

data class AgentFileRef(
    val raw: String,
    val path: String,
    val line: Int = 1,
)

private val MD_FILE_LINK_REGEX = Regex(
    """\[([^\]]+?)\]\((file://[^)\s]+)\)""",
)

private val TRUNCATED_MARKER_REGEX = Regex(
    """[^\s\[\]()]*\s*<truncated\s+\d+\s+bytes>\s*[^\s\[\]()]*""",
)

private val FILE_REF_REGEX = Regex(
    """(?:^|[\s(`"'\[])([A-Za-z0-9_.\-/\\]+?\.[A-Za-z0-9]{1,10})(?::(\d{1,6}))?(?=$|[\s)`"',.\]:;])""",
)

fun extractWorkspaceFileRefs(text: String): List<AgentFileRef> {
    if (text.isBlank()) return emptyList()
    val cleaned = TRUNCATED_MARKER_REGEX.replace(text, " ")
    val seen = LinkedHashSet<String>()
    val seenBase = HashSet<String>()
    val out = mutableListOf<AgentFileRef>()

    val masked = MD_FILE_LINK_REGEX.replace(cleaned) { match ->
        val rawLabel = match.groupValues[1].trim().trim('`')
        var urlPart = match.groupValues[2].trim()
        var line = 1
        val hashIdx = urlPart.indexOf('#')
        if (hashIdx >= 0) {
            val frag = urlPart.substring(hashIdx + 1).trim().removePrefix("L").removePrefix("l")
            val first = frag.substringBefore('-').toIntOrNull()
            if (first != null && first > 0) line = first
            urlPart = urlPart.substring(0, hashIdx)
        }
        var decoded = urlPart.removePrefix("file://").replace("%20", " ")
        if (decoded.length >= 3 && decoded[0] == '/' && decoded[1].isLetter() && decoded[2] == ':') {
            decoded = decoded.substring(1)
        }
        if (decoded.isNotBlank() && out.size < 12) {
            val base = decoded.substringAfterLast('/').substringAfterLast('\\')
            val display = if (rawLabel.isNotBlank() && !rawLabel.contains(' ')) rawLabel else base
            val raw = if (line > 1 && !display.contains(':')) "$display:$line" else display
            val key = "${decoded.lowercase()}:$line"
            if (seen.add(key)) {
                seenBase += base.lowercase()
                out += AgentFileRef(raw = raw, path = decoded, line = line)
            }
        }
        " "
    }

    for (match in FILE_REF_REGEX.findAll(masked)) {
        val path = match.groupValues[1].trim()
        if (path.startsWith("http://") || path.startsWith("https://") || path.startsWith("v0.")) continue
        if (!path.contains('/') && !path.contains('\\') && path.count { it == '.' } != 1) continue
        if (!path.contains('/') && !path.contains('\\') && seenBase.contains(path.lowercase())) continue
        val line = match.groupValues[2].toIntOrNull()?.coerceAtLeast(1) ?: 1
        val raw = if (match.groupValues[2].isNotEmpty()) "$path:$line" else path
        if (seen.add("${path.lowercase()}:$line")) {
            out += AgentFileRef(raw = raw, path = path, line = line)
        }
        if (out.size >= 12) break
    }
    return out
}

fun buildReviewFixPrompt(findings: List<AgentReviewFinding>): String {
    if (findings.isEmpty()) return ""
    return buildString {
        appendLine("Please fix the following code review findings in the current workspace:")
        findings.forEachIndexed { index, f ->
            val loc = buildString {
                if (f.file.isNotBlank()) {
                    append(f.file)
                    if (f.line > 0) append(":${f.line}")
                }
            }
            append("${index + 1}. [${f.severity.ifBlank { Wire.AGENT_REVIEW_SEVERITY_MEDIUM }}] ${f.title}")
            if (loc.isNotBlank()) append(" ($loc)")
            appendLine()
            if (f.detail.isNotBlank()) appendLine("   Detail: ${f.detail}")
            if (f.suggestion.isNotBlank()) appendLine("   Suggestion: ${f.suggestion}")
        }
    }.trim()
}

fun normalizeApprovalPolicy(raw: String?): String = when (raw?.trim()?.lowercase()) {
    Wire.AGENT_APPROVAL_POLICY_SAFE_AUTO -> Wire.AGENT_APPROVAL_POLICY_SAFE_AUTO
    Wire.AGENT_APPROVAL_POLICY_STRICT -> Wire.AGENT_APPROVAL_POLICY_STRICT
    else -> Wire.AGENT_APPROVAL_POLICY_BALANCED
}

fun formatAgentTranscriptMarkdown(state: AgentSessionState): String = buildString {
    val agentName = state.selectedAgent?.name?.ifBlank { state.selectedAgentId } ?: state.selectedAgentId
    appendLine("# DeskPeer AI Agent Transcript")
    appendLine()
    if (agentName.isNotBlank()) appendLine("- **Agent**: $agentName")
    if (state.selectedCwd.isNotBlank()) appendLine("- **Workspace**: `${state.selectedCwd}`")
    if (state.conversationId.isNotBlank()) appendLine("- **Conversation**: `${state.conversationId}`")
    appendLine()
    state.messages.forEach { msg ->
        when (msg.role) {
            AgentMessageRole.USER -> {
                appendLine("## User")
                appendLine()
                appendLine(msg.text.trim())
                appendLine()
            }
            AgentMessageRole.ASSISTANT -> {
                val label = msg.agentName.ifBlank { agentName.ifBlank { "Assistant" } }
                appendLine("## $label")
                appendLine()
                if (msg.thinking.isNotBlank()) {
                    appendLine("<details><summary>Thinking</summary>")
                    appendLine()
                    appendLine(msg.thinking.trim())
                    appendLine()
                    appendLine("</details>")
                    appendLine()
                }
                if (msg.text.isNotBlank()) {
                    appendLine(msg.text.trim())
                    appendLine()
                }
                if (msg.tools.isNotEmpty()) {
                    appendLine("### Tools")
                    msg.tools.forEach { t ->
                        append("- **${t.name}**")
                        if (t.summary.isNotBlank()) append(": ${t.summary}")
                        appendLine(" (${t.status.name.lowercase()})")
                    }
                    appendLine()
                }
                if (!msg.error.isNullOrBlank()) {
                    appendLine("> Error: ${msg.error}")
                    appendLine()
                }
            }
        }
    }
}.trim()

internal fun shouldKeepAgentScreenOn(state: AgentSessionState): Boolean =
    state.isRunning ||
        state.externalInProgress ||
        state.interactionMode == AgentInteractionMode.PTY ||
        AgentCrewReducer.isCrewComputeActive(state.activeCrew)

internal fun latestPendingPromptCueKey(state: AgentSessionState): String? {
    for (i in state.messages.lastIndex downTo 0) {
        val msg = state.messages[i]
        if (msg.role != AgentMessageRole.ASSISTANT) continue
        val pendingAp = msg.effectiveApprovals.lastOrNull { it.decision.isBlank() }
        if (pendingAp != null) {
            return "ap:${pendingAp.id.ifBlank { msg.id }}"
        }
        val pendingQ = msg.effectiveQuestions.lastOrNull {
            it.status.isBlank() || it.status.equals("pending", ignoreCase = true)
        }
        if (pendingQ != null) {
            return "q:${pendingQ.id.ifBlank { msg.id }}"
        }
    }
    return null
}
