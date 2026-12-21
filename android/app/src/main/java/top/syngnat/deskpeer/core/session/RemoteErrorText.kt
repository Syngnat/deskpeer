package top.syngnat.deskpeer.core.session

import top.syngnat.deskpeer.R

/** Dedicated agent error code for a refused Ctrl+Alt+Del (Secure Attention Sequence). */
internal const val ERROR_CODE_INPUT_SAS_SERVICE = "input_sas_service_required"

/** Dedicated agent error code for input blocked on a Windows lock screen / UAC secure desktop. */
internal const val ERROR_CODE_INPUT_SECURE_DESKTOP = "input_secure_desktop_required"

/** Dedicated agent error code for macOS Secure Event Input blocking synthesized keys/text. */
internal const val ERROR_CODE_INPUT_SECURE_INPUT = "input_secure_input"

/** Non-fatal agent error code for a transient desktop switch (UAC, lock screen, SAS). */
internal const val ERROR_CODE_DESKTOP_UNAVAILABLE = "desktop_unavailable"

/**
 * Window after a Ctrl+Alt+Del request in which a generic `input_privilege_required`
 * error is attributed to the SAS refusal (agents that predate the dedicated code
 * report it as a secure-desktop privilege error).
 */
internal const val SAS_ERROR_ATTRIBUTION_WINDOW_MS = 3_000L

private val BASE_FATAL_REMOTE_ERROR_CODES = setOf(
    "video_failed",
    "screen_permission_required",
    "screen_capture_failed",
)

internal fun isTransientDesktopUnavailableMessage(message: String?): Boolean {
    val lower = message?.trim()?.lowercase().orEmpty()
    if (lower.isEmpty()) return false
    return "temporarily unavailable" in lower || "waiting to resume" in lower
}

internal fun isTransientDesktopUnavailableError(code: String?, message: String?): Boolean {
    if (code == ERROR_CODE_DESKTOP_UNAVAILABLE) return true
    return code == "video_failed" && isTransientDesktopUnavailableMessage(message)
}

internal fun isFatalRemoteError(code: String?, message: String?): Boolean {
    if (isTransientDesktopUnavailableError(code, message)) return false
    return code in BASE_FATAL_REMOTE_ERROR_CODES
}

internal fun isSecureDesktopBlockedError(code: String?, message: String?): Boolean {
    if (code == ERROR_CODE_INPUT_SECURE_DESKTOP) return true
    if (code != "input_privilege_required") return false
    val lowerMsg = message?.trim()?.lowercase().orEmpty()
    return "lock screen" in lowerMsg ||
        "deskpeer system service" in lowerMsg ||
        "background service" in lowerMsg
}

internal fun shouldShowRemoteScreenLockPrompt(
    remoteScreenLocked: Boolean,
    keyboardAllowed: Boolean,
    keyboardOpen: Boolean,
    secureDesktopBlocked: Boolean,
): Boolean = remoteScreenLocked && keyboardAllowed && !keyboardOpen && !secureDesktopBlocked

internal fun remoteErrorStringRes(
    code: String?,
    msSinceSasRequest: Long? = null,
    message: String? = null,
): Int? {
    if (isTransientDesktopUnavailableError(code, message)) {
        return R.string.session_error_desktop_unavailable
    }
    return when (code) {
        ERROR_CODE_INPUT_SAS_SERVICE -> R.string.session_error_sas_requires_service
        ERROR_CODE_INPUT_SECURE_DESKTOP -> R.string.session_error_input_secure_desktop
        ERROR_CODE_INPUT_SECURE_INPUT -> R.string.session_error_input_secure_input
        "screen_permission_required" -> R.string.session_error_screen_permission
        "accessibility_permission_required" -> R.string.session_error_accessibility_permission
        "screen_capture_failed" -> R.string.session_error_screen_capture_failed
        "input_failed" -> R.string.session_error_input_failed
        "input_privilege_required" -> {
            when {
                msSinceSasRequest != null && msSinceSasRequest in 0..SAS_ERROR_ATTRIBUTION_WINDOW_MS ->
                    R.string.session_error_sas_requires_service
                isSecureDesktopBlockedError(code, message) ->
                    R.string.session_error_input_secure_desktop
                else -> R.string.session_error_input_privilege
            }
        }
        "audio_capture_failed" -> R.string.session_error_audio_capture_failed
        "file_transfer_failed" -> R.string.session_error_file_transfer_failed
        else -> null
    }
}

internal fun agentErrorStringRes(code: String?): Int? = when (code?.trim()?.lowercase()) {
    "disabled" -> R.string.agent_error_code_disabled
    "forbidden" -> R.string.agent_error_code_forbidden
    "frame_too_large" -> R.string.agent_error_code_frame_too_large
    "conversation_not_allowed" -> R.string.agent_error_code_conversation_not_allowed
    "pty_input_backpressure" -> R.string.agent_error_code_pty_backpressure
    "no_allowed_roots" -> R.string.agent_error_code_no_allowed_roots
    "workspace_not_allowed" -> R.string.agent_error_code_workspace_not_allowed
    "invalid_workspace" -> R.string.agent_error_code_invalid_workspace
    "agent_not_allowed" -> R.string.agent_error_code_agent_not_allowed
    "agent_not_enabled" -> R.string.agent_error_code_agent_not_enabled
    "stream_not_supported" -> R.string.agent_error_code_stream_not_supported
    "pty_not_supported" -> R.string.agent_error_code_pty_not_supported
    "run_already_active" -> R.string.agent_error_code_run_already_active
    "pty_not_active" -> R.string.agent_error_code_pty_not_active
    "pty_resize_failed" -> R.string.agent_error_code_pty_resize_failed
    "invalid_pty_input" -> R.string.agent_error_code_invalid_pty_input
    "too_many_requests" -> R.string.agent_error_code_too_many_requests
    "policy_error" -> R.string.agent_error_code_policy_error
    "invalid_message" -> R.string.agent_error_code_invalid_message
    "no_active_console_user" -> R.string.agent_error_code_no_active_console_user
    "attachment_too_large" -> R.string.agent_error_code_attachment_too_large
    "attachment_limit" -> R.string.agent_error_code_attachment_limit
    "attachment_not_found" -> R.string.agent_error_code_attachment_not_found
    "upload_failed" -> R.string.agent_error_code_upload_failed
    "upload_not_found" -> R.string.agent_error_code_upload_not_found
    "upload_exists" -> R.string.agent_error_code_upload_exists
    "not_git_repo" -> R.string.agent_error_code_not_git_repo
    "file_not_found" -> R.string.agent_error_code_file_not_found
    "file_too_large" -> R.string.agent_error_code_file_too_large
    "binary_file" -> R.string.agent_error_code_binary_file
    "snapshot_unavailable" -> R.string.agent_error_code_snapshot_unavailable
    "artifact_not_found" -> R.string.agent_error_code_artifact_not_found
    "checkpoint_not_found" -> R.string.agent_error_code_checkpoint_not_found
    "approval_not_found" -> R.string.agent_error_code_approval_not_found
    "task_not_found" -> R.string.agent_error_code_task_not_found
    "task_limit" -> R.string.agent_error_code_task_limit
    "no_reviewer_available" -> R.string.agent_error_code_no_reviewer_available
    "browse_failed" -> R.string.agent_error_code_browse_failed
    "path_forbidden" -> R.string.agent_error_code_path_forbidden
    "invalid_path" -> R.string.agent_error_code_invalid_path
    "host_browse_unsupported" -> R.string.agent_host_files_upgrade_required
    else -> null
}

internal fun terminalErrorStringRes(code: String?): Int? = when (code?.trim()?.lowercase()) {
    "forbidden" -> R.string.terminal_error_code_forbidden
    "invalid_shell", "shell_not_found" -> R.string.terminal_error_code_invalid_shell
    "terminal_disabled", "disabled" -> R.string.terminal_error_code_disabled
    "terminal_unsupported" -> R.string.terminal_error_code_unsupported
    "too_many_requests" -> R.string.terminal_error_code_too_many_requests
    "policy_error" -> R.string.terminal_error_code_policy_error
    "terminal_not_active" -> R.string.terminal_error_code_not_active
    "no_active_console_user" -> R.string.terminal_error_code_no_active_console_user
    else -> null
}

/** True when a shortcut is the Windows Secure Attention Sequence (Ctrl+Alt+Del). */
internal fun isSecureAttentionShortcut(modifiers: List<String>, key: String): Boolean {
    val mods = modifiers.map { it.trim().lowercase() }.toSet()
    val hasCtrl = "ctrl" in mods || "control" in mods
    return hasCtrl && "alt" in mods && key.trim().lowercase() == "delete"
}
