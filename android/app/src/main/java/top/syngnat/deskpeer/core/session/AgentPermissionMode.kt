package top.syngnat.deskpeer.core.session

/**
 * Canonical unified 3-tier approval modes shared across all Agent CLIs and platforms.
 *
 * The UI always renders the exact same three-tier shell ("Ask for approval",
 * "Approve for me", "Full access") while [resolveWireValue] maps the selection
 * onto the canonical value for modern hosts or the closest advertised legacy
 * CLI mode when talking to older hosts.
 */
object AgentPermissionMode {
    const val ASK = "ask"
    const val APPROVE_FOR_ME = "approve-for-me"
    const val FULL_ACCESS = "full-access"

    val ALL_TIERS: List<String> = listOf(ASK, APPROVE_FOR_ME, FULL_ACCESS)

    fun normalizeTier(raw: String): String = when (raw.trim().lowercase()) {
        FULL_ACCESS, "danger-full-access", "bypasspermissions", "always-approve", "yolo" -> FULL_ACCESS
        APPROVE_FOR_ME, "full-auto", "auto", "dontask" -> APPROVE_FOR_ME
        else -> ASK
    }

    fun isFullAccess(raw: String): Boolean = normalizeTier(raw) == FULL_ACCESS

    fun resolveWireValue(tier: String, advertisedModes: List<String>): String {
        val canon = normalizeTier(tier)
        if (advertisedModes.isEmpty()) return canon
        val hasCanonical = advertisedModes.any {
            val trimmed = it.trim()
            trimmed == ASK || trimmed == FULL_ACCESS
        }
        if (hasCanonical) return canon
        val prefs = when (canon) {
            FULL_ACCESS -> listOf(FULL_ACCESS, "always-approve", "yolo", "bypassPermissions", APPROVE_FOR_ME, "full-auto", "auto", "dontAsk")
            APPROVE_FOR_ME -> listOf(APPROVE_FOR_ME, "full-auto", "auto", "auto_edit", "dontAsk", "accept-edits", "acceptEdits", "workspace-write")
            else -> listOf(ASK, "workspace-write", "accept-edits", "acceptEdits", "default", "read-only")
        }
        for (want in prefs) {
            val hit = advertisedModes.firstOrNull { it.trim().equals(want, ignoreCase = true) }
            if (hit != null) return hit.trim()
        }
        return advertisedModes.first().trim()
    }
}
