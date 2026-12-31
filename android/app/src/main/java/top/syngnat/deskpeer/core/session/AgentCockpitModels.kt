package top.syngnat.deskpeer.core.session

import top.syngnat.deskpeer.core.model.AgentArtifact
import top.syngnat.deskpeer.core.model.AgentAttachment
import top.syngnat.deskpeer.core.model.AgentReviewFinding
import top.syngnat.deskpeer.core.model.AgentSlashCommandInfo
import top.syngnat.deskpeer.core.model.Wire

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

fun classifyAgentTool(tool: AgentToolCard): AgentToolCategory {
    val name = tool.name.trim().lowercase()
    return when {
        name == "write_stdin" || name == "terminal" ->
            AgentToolCategory.RUN
        name == "get_file" || name.contains("read") || name.contains("view") || name.contains("cat") || name.contains("open") ->
            AgentToolCategory.READ
        name.contains("edit") || name.contains("write") || name.contains("patch") || name.contains("replace") ||
            name == "file_change" || name == "filechange" ||
            name == "create_file" || name == "delete_file" || name == "save_file" ||
            name == "update_file" || name == "modify_file" ->
            AgentToolCategory.EDIT
        name.contains("grep") || name.contains("glob") || name.contains("search") || name.contains("find") ||
            name.contains("list") || name.contains("fetch") ->
            AgentToolCategory.SEARCH
        name.contains("bash") || name.contains("exec") || name.contains("run") || name.contains("shell") ||
            name.contains("test") || name.contains("cmd") || name.contains("command") ->
            AgentToolCategory.RUN
        else -> AgentToolCategory.OTHER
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
    if (s.length >= 2 && s.startsWith("\"") && s.endsWith("\"")) {
        s = s.substring(1, s.length - 1)
            .replace("\\\\", "\\")
            .replace("\\\"", "\"")
    }
    return s.replace('\r', ' ').replace('\n', ' ').trim()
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
    return AgentToolActivitySummary(
        visibleCount = visible.size,
        editedFiles = editedFilesSet.size + unlabelledEdits,
        editActions = editActions,
        commandsRun = commandsRun,
        runningCount = running,
        failedCount = failed,
        isActive = running > 0 || streaming,
        activeToolSummary = activeTool?.let { cleanAgentToolSummary(it.summary) }.orEmpty(),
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
