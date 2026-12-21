package top.syngnat.deskpeer.core.session

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import top.syngnat.deskpeer.R

class RemoteErrorTextTest {
    @Test
    fun mapsPermissionErrorsToLocalizedResources() {
        assertEquals(
            R.string.session_error_screen_permission,
            remoteErrorStringRes("screen_permission_required"),
        )
        assertEquals(
            R.string.session_error_accessibility_permission,
            remoteErrorStringRes("accessibility_permission_required"),
        )
        assertEquals(
            R.string.session_error_input_privilege,
            remoteErrorStringRes("input_privilege_required"),
        )
        assertEquals(
            R.string.session_error_input_secure_desktop,
            remoteErrorStringRes(ERROR_CODE_INPUT_SECURE_DESKTOP),
        )
        assertEquals(
            R.string.session_error_input_secure_input,
            remoteErrorStringRes(ERROR_CODE_INPUT_SECURE_INPUT),
        )
        assertFalse(isFatalRemoteError(ERROR_CODE_INPUT_SECURE_INPUT, "secure keyboard entry"))
        assertEquals(
            R.string.session_error_input_secure_desktop,
            remoteErrorStringRes(
                "input_privilege_required",
                message = "Remote PC is on the Windows lock screen or UAC prompt. Enable DeskPeer System Service in Settings.",
            ),
        )
        assertTrue(isSecureDesktopBlockedError(ERROR_CODE_INPUT_SECURE_DESKTOP, null))
        assertTrue(isSecureDesktopBlockedError("input_privilege_required", "Remote PC background service is not running"))
        assertFalse(isSecureDesktopBlockedError("input_privilege_required", "Administrator window active (UIPI)"))
        assertTrue(shouldShowRemoteScreenLockPrompt(remoteScreenLocked = true, keyboardAllowed = true, keyboardOpen = false, secureDesktopBlocked = false))
        assertFalse(shouldShowRemoteScreenLockPrompt(remoteScreenLocked = true, keyboardAllowed = true, keyboardOpen = false, secureDesktopBlocked = true))
        assertFalse(shouldShowRemoteScreenLockPrompt(remoteScreenLocked = true, keyboardAllowed = true, keyboardOpen = true, secureDesktopBlocked = false))
    }

    @Test
    fun ctrlAltDeleteRefusalShowsSystemServiceHint() {
        assertEquals(
            R.string.session_error_sas_requires_service,
            remoteErrorStringRes(ERROR_CODE_INPUT_SAS_SERVICE),
        )
        assertEquals(
            R.string.session_error_sas_requires_service,
            remoteErrorStringRes("input_privilege_required", msSinceSasRequest = 400),
        )
        assertEquals(
            R.string.session_error_input_privilege,
            remoteErrorStringRes("input_privilege_required", msSinceSasRequest = SAS_ERROR_ATTRIBUTION_WINDOW_MS + 1),
        )
        assertEquals(
            R.string.session_error_input_privilege,
            remoteErrorStringRes("input_privilege_required", msSinceSasRequest = null),
        )
        assertTrue(isSecureAttentionShortcut(listOf("ctrl", "alt"), "delete"))
        assertFalse(isSecureAttentionShortcut(listOf("win", "alt"), "escape"))
        assertFalse(isSecureAttentionShortcut(listOf("ctrl"), "delete"))
    }

    @Test
    fun transientDesktopUnavailableIsNonFatalAndMapsToLocalizedString() {
        val transientMsg = "Remote desktop is temporarily unavailable (UAC or lock screen). Waiting to resume..."
        assertFalse(isFatalRemoteError(ERROR_CODE_DESKTOP_UNAVAILABLE, transientMsg))
        assertTrue(isTransientDesktopUnavailableError(ERROR_CODE_DESKTOP_UNAVAILABLE, transientMsg))
        assertEquals(
            R.string.session_error_desktop_unavailable,
            remoteErrorStringRes(ERROR_CODE_DESKTOP_UNAVAILABLE, message = transientMsg),
        )

        // Backward compatibility: v0.0.55 agents emitted the transient warning under "video_failed".
        assertFalse(isFatalRemoteError("video_failed", transientMsg))
        assertTrue(isTransientDesktopUnavailableError("video_failed", transientMsg))
        assertEquals(
            R.string.session_error_desktop_unavailable,
            remoteErrorStringRes("video_failed", message = transientMsg),
        )

        // Genuine fatal video errors still terminate the session.
        assertTrue(isFatalRemoteError("video_failed", "RTP screen video failed: encoder crashed"))
        assertTrue(isFatalRemoteError("screen_capture_failed", "capture failed"))
        assertTrue(isFatalRemoteError("screen_permission_required", "permission denied"))
        assertFalse(isFatalRemoteError(ERROR_CODE_INPUT_SAS_SERVICE, "Ctrl+Alt+Del requires service"))
    }

    @Test
    fun leavesUnknownErrorsForFallbackMessage() {
        assertNull(remoteErrorStringRes("unknown_error"))
        assertNull(remoteErrorStringRes(null))
    }

    @Test
    fun agentAndTerminalErrorCodesMapToDistinctLocalizedStrings() {
        // 2.5: host frame_too_large must use its own string, distinct from local prompt_too_large
        assertEquals(R.string.agent_error_code_frame_too_large, agentErrorStringRes("frame_too_large"))
        assertTrue(R.string.agent_error_code_frame_too_large != R.string.agent_error_prompt_too_large)

        // All newly mapped host error codes
        assertEquals(R.string.agent_error_code_invalid_workspace, agentErrorStringRes("invalid_workspace"))
        assertEquals(R.string.agent_error_code_too_many_requests, agentErrorStringRes("too_many_requests"))
        assertEquals(R.string.agent_error_code_policy_error, agentErrorStringRes("policy_error"))
        assertEquals(R.string.agent_error_code_agent_not_enabled, agentErrorStringRes("agent_not_enabled"))
        assertEquals(R.string.agent_error_code_invalid_message, agentErrorStringRes("invalid_message"))
        assertEquals(R.string.agent_error_code_pty_resize_failed, agentErrorStringRes("pty_resize_failed"))
        assertEquals(R.string.agent_error_code_invalid_pty_input, agentErrorStringRes("invalid_pty_input"))

        // Remote Shell terminal error codes
        assertEquals(R.string.terminal_error_code_forbidden, terminalErrorStringRes("forbidden"))
        assertEquals(R.string.terminal_error_code_invalid_shell, terminalErrorStringRes("invalid_shell"))
        assertEquals(R.string.terminal_error_code_invalid_shell, terminalErrorStringRes("shell_not_found"))
        assertEquals(R.string.terminal_error_code_disabled, terminalErrorStringRes("terminal_disabled"))
        assertEquals(R.string.terminal_error_code_disabled, terminalErrorStringRes("disabled"))
        assertEquals(R.string.terminal_error_code_unsupported, terminalErrorStringRes("terminal_unsupported"))
        assertEquals(R.string.terminal_error_code_too_many_requests, terminalErrorStringRes("too_many_requests"))
        assertEquals(R.string.terminal_error_code_policy_error, terminalErrorStringRes("policy_error"))
        assertEquals(R.string.terminal_error_code_not_active, terminalErrorStringRes("terminal_not_active"))
        assertEquals(R.string.terminal_error_code_no_active_console_user, terminalErrorStringRes("no_active_console_user"))
        assertNull(terminalErrorStringRes("unknown_terminal_code"))
    }

    @Test
    fun allFileManagerErrorCodesMapToLocalizedStringResources() {
        for (code in FileManagerErrorCode.entries) {
            val resId = fileManagerErrorStringRes(code, hasArg = false)
            assertTrue("expected valid string resource for $code", resId != 0)
        }
        assertEquals(R.string.files_error_file_too_large_item, fileManagerErrorStringRes(FileManagerErrorCode.FILE_TOO_LARGE, hasArg = true))
        assertEquals(R.string.files_error_read_file_failed_item, fileManagerErrorStringRes(FileManagerErrorCode.READ_FILE_FAILED, hasArg = true))
        assertEquals(R.string.files_error_delete_failed_item, fileManagerErrorStringRes(FileManagerErrorCode.DELETE_FAILED, hasArg = true))
        assertEquals(R.string.files_error_file_not_found_item, fileManagerErrorStringRes(FileManagerErrorCode.FILE_NOT_FOUND, hasArg = true))
        assertEquals(R.string.files_permission_disabled, fileManagerErrorStringRes(FileManagerErrorCode.PERMISSION_DISABLED, hasArg = false))
    }
}
