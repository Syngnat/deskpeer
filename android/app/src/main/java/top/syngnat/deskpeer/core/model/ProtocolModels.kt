package top.syngnat.deskpeer.core.model

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.encodeToJsonElement
import java.security.MessageDigest
import java.security.SecureRandom
import java.util.Base64

object SessionKind {
    const val DESKTOP = "desktop"
    const val AGENT = "agent"
    const val SHELL = "shell"
    const val FILES = "files"
    const val PORT_FORWARD = "port_forward"

    fun normalize(value: String?): String = when {
        value?.trim().equals(AGENT, ignoreCase = true) -> AGENT
        value?.trim().equals(SHELL, ignoreCase = true) -> SHELL
        value?.trim().equals(FILES, ignoreCase = true) -> FILES
        value?.trim().equals(PORT_FORWARD, ignoreCase = true) -> PORT_FORWARD
        else -> DESKTOP
    }
}

object Wire {
    const val VERSION = 1
    const val SUBPROTOCOL = "deskpeer.v1"
    const val TYPE_CLIENT_HELLO = "client.hello"
    const val TYPE_SESSION_REQUEST = "session.request"
    const val TYPE_SESSION_ACCEPT = "session.accept"
    const val TYPE_SESSION_REJECT = "session.reject"
    const val TYPE_SIGNAL_OFFER = "signal.offer"
    const val TYPE_SIGNAL_ANSWER = "signal.answer"
    const val TYPE_SIGNAL_ICE = "signal.ice"
    const val TYPE_SESSION_END = "session.end"
    const val TYPE_PRESENCE_UPDATE = "presence.update"
    const val TYPE_PREFERENCES_UPDATE = "preferences.update"
    const val TYPE_DEVICE_UPDATE_REQUEST = "device.update.request"
    const val TYPE_DEVICE_UPDATE_STATUS = "device.update.status"
    const val TYPE_PING = "ping"
    const val TYPE_PONG = "pong"
    const val TYPE_ERROR = "error"

    const val MODE_ATTENDED = "attended"
    const val MODE_UNATTENDED = "unattended"
    const val MODE_TRUSTED = "trusted"

    const val SESSION_KIND_DESKTOP = SessionKind.DESKTOP
    const val SESSION_KIND_AGENT = SessionKind.AGENT
    const val SESSION_KIND_SHELL = SessionKind.SHELL
    const val SESSION_KIND_FILES = SessionKind.FILES
    const val SESSION_KIND_PORT_FORWARD = SessionKind.PORT_FORWARD
    const val CAPABILITY_AGENT_CLI = "agent_cli"
    const val CAPABILITY_SHELL = "shell"
    const val CAPABILITY_FILES = "files"
    const val CAPABILITY_PORT_FORWARD = "port_forward"
    const val CAPABILITY_REMOTE_UPDATE = "remote_update"

    const val CHANNEL_CONTROL = "control"
    const val CHANNEL_INPUT = "input"
    const val CHANNEL_POINTER = "pointer"
    const val CHANNEL_CLIPBOARD = "clipboard"
    const val CHANNEL_FILES = "files"
    const val CHANNEL_FS = "fs"
    const val CHANNEL_AUDIO_SYSTEM = "audio-system"
    const val CHANNEL_AUDIO_MIC = "audio-mic"
    const val CHANNEL_TERMINAL = "terminal"
    const val DATA_CHANNEL_TERMINAL = CHANNEL_TERMINAL
    const val CHANNEL_AGENT = "agent"
    const val CHANNEL_PORT_FORWARD = "port-forward"

    const val CONTROL_TERMINAL_MODE = "terminal.mode"
    const val CONTROL_AGENT_MODE = "agent.mode"
    const val CONTROL_FILES_MODE = "files.mode"
    const val CONTROL_PORT_FORWARD_MODE = "port_forward.mode"
    const val CONTROL_FILE_PROGRESS = "file.progress"
    const val CONTROL_CLIPBOARD_APPLIED = "clipboard.applied"
    const val CONTROL_CLIPBOARD_FILES_OFFER = "clipboard.files.offer"
    const val CONTROL_CLIPBOARD_FILES_PREPARE = "clipboard.files.prepare"
    const val CONTROL_CLIPBOARD_FILES_ACCEPT = "clipboard.files.accept"
    const val CONTROL_CLIPBOARD_FILES_READY = "clipboard.files.ready"
    const val CONTROL_CLIPBOARD_FILES_PULL = "clipboard.files.pull"
    const val CONTROL_MOUSE_LOCK = "mouse_lock"
    const val CONTROL_CURSOR_SHAPE = "cursor.shape"
    const val CONTROL_TEXT_INPUT_FOCUS = "input.text_focus"
    const val CONTROL_SCREEN_LOCK_STATE = "screen.lock_state"
    const val CONTROL_VIDEO_STATS = "video.stats"
    const val CONTROL_LOCK_ON_DISCONNECT = "session.lock_on_disconnect"
    const val CONTROL_SCREENSHOT_REQUEST = "screen.snapshot.request"
    const val CONTROL_SCREENSHOT_CHUNK = "screen.snapshot.chunk"
    const val CONTROL_SCREENSHOT_ERROR = "screen.snapshot.error"
    const val CONTROL_UI_WINDOWS_REQUEST = "ui.windows.request"
    const val CONTROL_UI_WINDOWS_RESULT = "ui.windows.result"
    const val CONTROL_UI_FOCUS_WINDOW = "ui.window.focus"
    const val CONTROL_UI_FOCUS_RESULT = "ui.window.focus.result"
    const val CONTROL_UI_MOVE_WINDOW = "ui.window.move"
    const val CONTROL_UI_MOVE_RESULT = "ui.window.move.result"
    const val CONTROL_UI_TREE_REQUEST = "ui.tree.request"
    const val CONTROL_UI_TREE_RESULT = "ui.tree.result"
    const val CONTROL_UI_ACTION_REQUEST = "ui.action.request"
    const val CONTROL_UI_ACTION_RESULT = "ui.action.result"
    const val CONTROL_OCR_REQUEST = "screen.ocr.request"
    const val CONTROL_OCR_RESULT = "screen.ocr.result"
    const val CONTROL_MOBILE_LIST_REQUEST = "mobile.devices.request"
    const val CONTROL_MOBILE_LIST_RESULT = "mobile.devices.result"
    const val CONTROL_MOBILE_ACTION_REQUEST = "mobile.action.request"
    const val CONTROL_MOBILE_ACTION_RESULT = "mobile.action.result"
    const val ERROR_CODE_AGENT_CLI = "agent_cli_failed"
    const val ERROR_CODE_FILE_TRANSFER = "file_transfer_failed"
    const val ERROR_CODE_PORT_FORWARD = "port_forward_failed"
    const val ERROR_CODE_POLICY_BLOCKED = "policy_blocked"

    const val AGENT_MAX_MESSAGE_BYTES = 58 * 1024
    const val AGENT_MAX_PTY_CHUNK = 42 * 1024
    const val AGENT_MAX_EVENT_TEXT_BYTES = 40 * 1024
    const val AGENT_MAX_UPLOAD_CHUNK = 32 * 1024
    const val AGENT_MAX_ATTACHMENT_BYTES = 20L * 1024L * 1024L
    const val AGENT_MAX_ATTACHMENTS_PER_RUN = 8
    const val AGENT_MAX_ARTIFACT_CHUNK = 32 * 1024
    const val AGENT_MAX_ARTIFACT_BYTES = 20L * 1024L * 1024L
    const val AGENT_MAX_FILE_PREVIEW_BYTES = 36 * 1024
    const val AGENT_MAX_FILE_PREVIEW_LINES = 400
    const val AGENT_MAX_SEARCH_FILES_LIMIT = 100

    const val AGENT_MSG_CATALOG = "catalog"
    const val AGENT_MSG_ADD_ROOT = "add_root"
    const val AGENT_MSG_LIST_DIRS = "list_dirs"
    const val AGENT_MSG_DIRS = "dirs"
    const val AGENT_MSG_RUN = "run"
    const val AGENT_MSG_CANCEL = "cancel"
    const val AGENT_MSG_EVENT = "event"
    const val AGENT_MSG_HISTORY_LIST = "history_list"
    const val AGENT_MSG_HISTORY = "history"
    const val AGENT_MSG_HISTORY_LOAD = "history_load"
    const val AGENT_MSG_HISTORY_MESSAGES = "history_messages"
    const val AGENT_MSG_PTY_OPEN = "pty_open"
    const val AGENT_MSG_PTY_READY = "pty_ready"
    const val AGENT_MSG_PTY_INPUT = "pty_input"
    const val AGENT_MSG_PTY_OUTPUT = "pty_output"
    const val AGENT_MSG_PTY_RESIZE = "pty_resize"
    const val AGENT_MSG_PTY_CLOSE = "pty_close"
    const val AGENT_MSG_PTY_EXIT = "pty_exit"
    const val AGENT_MSG_UPLOAD_START = "upload_start"
    const val AGENT_MSG_UPLOAD_CHUNK = "upload_chunk"
    const val AGENT_MSG_UPLOAD_FINISH = "upload_finish"
    const val AGENT_MSG_UPLOAD_ACK = "upload_ack"
    const val AGENT_MSG_UPLOAD_CANCEL = "upload_cancel"
    const val AGENT_MSG_GIT_DIFF = "git_diff"
    const val AGENT_MSG_GIT_DIFF_RESULT = "git_diff_result"
    const val AGENT_MSG_GIT_REVERT_FILE = "git_revert_file"
    const val AGENT_MSG_GIT_REVERT_RESULT = "git_revert_result"
    const val AGENT_MSG_READ_FILE = "read_file"
    const val AGENT_MSG_FILE_PREVIEW = "file_preview"
    const val AGENT_MSG_SEARCH_FILES = "search_files"
    const val AGENT_MSG_SEARCH_FILES_RESULT = "search_files_result"
    const val AGENT_MSG_HOST_SNAPSHOT = "host_snapshot"
    const val AGENT_MSG_DOWNLOAD_ARTIFACT = "download_artifact"
    const val AGENT_MSG_ARTIFACT_META = "artifact_meta"
    const val AGENT_MSG_ARTIFACT_CHUNK = "artifact_chunk"
    const val AGENT_MSG_ARTIFACT_DONE = "artifact_done"
    const val AGENT_MSG_APPROVAL_DECISION = "approval_decision"
    const val AGENT_MSG_QUESTION_ANSWER = "question_answer"
    const val AGENT_MSG_ROLLBACK_CHECKPOINT = "rollback_checkpoint"
    const val AGENT_MSG_ROLLBACK_RESULT = "rollback_result"
    const val AGENT_MSG_TASK_LIST = "task_list"
    const val AGENT_MSG_TASK_LIST_RESULT = "task_list_result"
    const val AGENT_MSG_TASK_SUBSCRIBE = "task_subscribe"
    const val AGENT_MSG_TASK_SUBSCRIBED = "task_subscribed"
    const val AGENT_MSG_TASK_CANCEL = "task_cancel"
    const val AGENT_MSG_TASK_DELETE = "task_delete"
    const val AGENT_MSG_TASK_UPDATE = "task_update"
    const val AGENT_MSG_HANDOFF = "agent_handoff"
    const val AGENT_MSG_HANDOFF_RESULT = "agent_handoff_result"
    const val AGENT_MSG_CROSS_REVIEW = "agent_cross_review"
    const val AGENT_MSG_REVIEW_RESULT = "review_result"
    const val AGENT_MSG_HOST_BROWSE = "host_browse"
    const val AGENT_MSG_HOST_BROWSE_RESULT = "host_browse_result"
    const val AGENT_MSG_ATTACH_HOST_FILE = "attach_host_file"
    const val AGENT_MSG_MANAGE_AGENT = "manage_agent"
    const val AGENT_MSG_MANAGE_AGENT_RESULT = "manage_agent_result"
    const val AGENT_MSG_GIT_STATUS = "git_status"
    const val AGENT_MSG_GIT_STATUS_RESULT = "git_status_result"
    const val AGENT_MSG_GIT_STAGE = "git_stage"
    const val AGENT_MSG_GIT_COMMIT = "git_commit"
    const val AGENT_MSG_GIT_CHECKOUT = "git_checkout"
    const val AGENT_MSG_GIT_ACTION_RESULT = "git_action_result"
    const val AGENT_MSG_ARENA_RUN = "arena_run"
    const val AGENT_MSG_ARENA_RESULT = "arena_result"
    const val AGENT_MSG_WORKTREE_LIST = "worktree_list"
    const val AGENT_MSG_WORKTREE_LIST_RESULT = "worktree_list_result"
    const val AGENT_MSG_WORKTREE_APPLY = "worktree_apply"
    const val AGENT_MSG_WORKTREE_REMOVE = "worktree_remove"
    const val AGENT_MSG_WORKTREE_ACTION_RESULT = "worktree_action_result"
    const val AGENT_MSG_WORKSPACE_CONTEXT = "workspace_context"
    const val AGENT_MSG_WORKSPACE_CONTEXT_RESULT = "workspace_context_result"
    const val AGENT_MSG_SESSION_META_UPDATE = "session_meta_update"
    const val AGENT_MSG_SESSION_META_RESULT = "session_meta_result"
    const val AGENT_MSG_CREW_START = "crew_start"
    const val AGENT_MSG_CREW_ACTION = "crew_action"
    const val AGENT_MSG_CREW_SEND = "crew_send"
    const val AGENT_MSG_CREW_GATE_RESOLVE = "crew_gate_resolve"
    const val AGENT_MSG_CREW_SNAPSHOT = "crew_snapshot"
    const val AGENT_MSG_CREW_LIST = "crew_list"
    const val AGENT_MSG_CREW_LIST_RESULT = "crew_list_result"
    const val AGENT_MSG_ERROR = "error"

    const val AGENT_CREW_STATUS_PLANNING = "planning"
    const val AGENT_CREW_STATUS_WAITING_WORKERS = "waiting_workers"
    const val AGENT_CREW_STATUS_WAKING_BRAIN = "waking_brain"
    const val AGENT_CREW_STATUS_REVIEWING = "reviewing"
    const val AGENT_CREW_STATUS_NEEDS_YOU = "needs_you"
    const val AGENT_CREW_STATUS_READY_TO_APPLY = "ready_to_apply"
    const val AGENT_CREW_STATUS_APPLIED = "applied"
    const val AGENT_CREW_STATUS_FAILED = "failed"
    const val AGENT_CREW_STATUS_CANCELLED = "cancelled"

    const val AGENT_CREW_TASK_PENDING = "pending"
    const val AGENT_CREW_TASK_READY = "ready"
    const val AGENT_CREW_TASK_DISPATCHED = "dispatched"
    const val AGENT_CREW_TASK_COMPLETED = "completed"
    const val AGENT_CREW_TASK_FAILED = "failed"
    const val AGENT_CREW_TASK_BLOCKED = "blocked"

    const val AGENT_CREW_WORKER_RUNNING = "running"
    const val AGENT_CREW_WORKER_DORMANT = "dormant"
    const val AGENT_CREW_WORKER_EXITED = "exited"

    const val AGENT_CREW_GATE_OPEN = "open"
    const val AGENT_CREW_GATE_RESOLVED = "resolved"

    const val AGENT_CREW_ACTION_CANCEL = "cancel"
    const val AGENT_CREW_ACTION_STOP_WORKER = "stop_worker"
    const val AGENT_CREW_ACTION_KEEP_OPEN = "keep_open"
    const val AGENT_CREW_ACTION_RELEASE = "release"
    const val AGENT_CREW_ACTION_MERGE_CHECK = "merge_check"
    const val AGENT_CREW_ACTION_APPLY_INTEGRATION = "apply_integration"
    const val AGENT_CREW_ACTION_DISCARD = "discard"

    const val AGENT_MANAGE_TOGGLE_AGENT = "toggle_agent"
    const val AGENT_MANAGE_UPSERT_OVERRIDE = "upsert_override"
    const val AGENT_MANAGE_UPSERT_CUSTOM = "upsert_custom"
    const val AGENT_MANAGE_REMOVE_CUSTOM = "remove_custom"
    const val AGENT_MANAGE_SET_POLICY = "set_policy"
    const val AGENT_MANAGE_REMOVE_ROOT = "remove_root"
    const val AGENT_MANAGE_REDETECT = "redetect"

    const val AGENT_EVENT_SESSION_INIT = "session_init"
    const val AGENT_EVENT_THINKING_DELTA = "thinking_delta"
    const val AGENT_EVENT_TEXT_DELTA = "text_delta"
    const val AGENT_EVENT_TOOL_START = "tool_start"
    const val AGENT_EVENT_TOOL_UPDATE = "tool_update"
    const val AGENT_EVENT_TOOL_END = "tool_end"
    const val AGENT_EVENT_STATUS = "status"
    const val AGENT_EVENT_APPROVAL_REQUEST = "approval_request"
    const val AGENT_EVENT_APPROVAL_RESOLVED = "approval_resolved"
    const val AGENT_EVENT_QUESTION_REQUEST = "question_request"
    const val AGENT_EVENT_QUESTION_RESOLVED = "question_resolved"
    const val AGENT_EVENT_TURN_DONE = "turn_done"
    const val AGENT_EVENT_ERROR = "error"

    const val AGENT_APPROVAL_POLICY_BALANCED = "balanced"
    const val AGENT_APPROVAL_POLICY_SAFE_AUTO = "safe_auto"
    const val AGENT_APPROVAL_POLICY_STRICT = "strict"

    const val AGENT_APPROVAL_ALLOW_ONCE = "allow_once"
    const val AGENT_APPROVAL_ALLOW_SESSION = "allow_session"
    const val AGENT_APPROVAL_ALLOW_ALWAYS = "allow_always"
    const val AGENT_APPROVAL_DENY = "deny"

    const val AGENT_QUESTION_STATUS_SUBMITTED = "submitted"
    const val AGENT_QUESTION_STATUS_CANCELLED = "cancelled"

    const val AGENT_RISK_LOW = "low"
    const val AGENT_RISK_MEDIUM = "medium"
    const val AGENT_RISK_HIGH = "high"

    const val AGENT_TASK_STATUS_RUNNING = "running"
    const val AGENT_TASK_STATUS_AWAITING_APPROVAL = "awaiting_approval"
    const val AGENT_TASK_STATUS_AWAITING_INPUT = "awaiting_input"
    const val AGENT_TASK_STATUS_DONE = "done"
    const val AGENT_TASK_STATUS_ERROR = "error"
    const val AGENT_TASK_STATUS_CANCELLED = "cancelled"

    const val AGENT_REVIEW_SEVERITY_CRITICAL = "critical"
    const val AGENT_REVIEW_SEVERITY_HIGH = "high"
    const val AGENT_REVIEW_SEVERITY_MEDIUM = "medium"
    const val AGENT_REVIEW_SEVERITY_LOW = "low"
    const val AGENT_REVIEW_SEVERITY_INFO = "info"

    const val AGENT_ESCALATE_DESKTOP = "desktop"
    const val AGENT_ESCALATE_FILES = "files"
    const val AGENT_ESCALATE_SHELL = "shell"

    const val TERMINAL_MSG_OPEN = "open"
    const val TERMINAL_MSG_READY = "ready"
    const val TERMINAL_MSG_INPUT = "input"
    const val TERMINAL_MSG_OUTPUT = "output"
    const val TERMINAL_MSG_RESIZE = "resize"
    const val TERMINAL_MSG_CLOSE = "close"
    const val TERMINAL_MSG_EXIT = "exit"
    const val TERMINAL_MSG_ERROR = "error"
    const val TERMINAL_MSG_SHELLS = "shells"
    const val TERMINAL_MSG_SET_DEFAULT = "set_default"

    const val TERMINAL_DEFAULT_COLS = 100
    const val TERMINAL_DEFAULT_ROWS = 30
    const val TERMINAL_MIN_COLS = 20
    const val TERMINAL_MAX_COLS = 300
    const val TERMINAL_MIN_ROWS = 5
    const val TERMINAL_MAX_ROWS = 120
    const val TERMINAL_MAX_CHUNK = 64 * 1024

    val json: Json = Json {
        ignoreUnknownKeys = true
        encodeDefaults = true
        explicitNulls = false
    }

    private val secureRandom = SecureRandom()

    fun newId(): String {
        val bytes = ByteArray(16)
        secureRandom.nextBytes(bytes)
        return bytes.joinToString("") { "%02x".format(it.toInt() and 0xff) }
    }

    fun nowSeconds(): Long = System.currentTimeMillis() / 1000L
}

@Serializable
data class Envelope(
    val v: Int = Wire.VERSION,
    val id: String = Wire.newId(),
    val type: String,
    val ts: Long = Wire.nowSeconds(),
    @SerialName("session_id") val sessionId: String? = null,
    @SerialName("device_id") val deviceId: String? = null,
    @SerialName("target_device_id") val targetDeviceId: String? = null,
    val payload: JsonElement? = null,
)

@Serializable
data class User(
    val id: String,
    val email: String,
    val role: String = "user",
    @SerialName("created_at") val createdAt: String? = null,
)

@Serializable
data class DeviceMACCandidate(
    val mac: String = "",
    @SerialName("interface") val iface: String = "",
    val ipv4: String = "",
    val wired: Boolean = false,
    val primary: Boolean = false,
)

@Serializable
data class DeviceUpdateStatus(
    @SerialName("request_id") val requestId: String = "",
    @SerialName("device_id") val deviceId: String = "",
    val phase: String = "",
    @SerialName("current_version") val currentVersion: String = "",
    @SerialName("target_version") val targetVersion: String = "",
    val progress: Int = 0,
    val error: String = "",
    @SerialName("updated_at") val updatedAt: Long = 0L,
) {
    val isInFlight: Boolean
        get() = phase.trim().lowercase() in setOf("queued", "checking", "downloading", "installing", "restarting")
}

@Serializable
data class Device(
    val id: String,
    val name: String,
    val platform: String = "unknown",
    @SerialName("public_key") val publicKey: String? = null,
    val role: String = "target",
    @SerialName("created_at") val createdAt: String? = null,
    @SerialName("last_seen_at") val lastSeenAt: String? = null,
    val online: Boolean = false,
    @SerialName("device_code") val deviceCode: String = "",
    @SerialName("group_name") val groupName: String = "",
    val favorite: Boolean = false,
    @SerialName("auth_policy") val authPolicy: String = "trusted",
    @SerialName("mac_address") val macAddress: String = "",
    @SerialName("mac_candidates") val macCandidates: List<DeviceMACCandidate> = emptyList(),
    @SerialName("last_ip") val lastIp: String = "",
    @SerialName("preferred_codec") val preferredCodec: String = "auto",
    val tags: String = "",
    @SerialName("app_version") val appVersion: String = "",
    @SerialName("remote_update_capable") val remoteUpdateCapable: Boolean = false,
    @SerialName("update_status") val updateStatus: DeviceUpdateStatus? = null,
    @SerialName("access_scope") val accessScope: String = "",
) {
    fun fingerprintShort(): String {
        val raw = publicKey?.trim().orEmpty()
        if (raw.isEmpty()) return "UNVERIFIED"
        val digest = MessageDigest.getInstance("SHA-256").digest(raw.toByteArray(Charsets.UTF_8))
        val hex = digest.take(8).joinToString("") { "%02X".format(it) }
        return "${hex.substring(0, 4)}·${hex.substring(4, 8)}·${hex.substring(8, 12)}·${hex.substring(12, 16)}"
    }

    val isMobilePlatform: Boolean
        get() = platform.trim().lowercase().let { it == "android" || it == "ios" }

    val isWoLRelay: Boolean
        get() = role.trim().equals("wol_relay", ignoreCase = true)

    val isRemoteControllable: Boolean
        get() = !role.trim().equals("controller", ignoreCase = true) && !isWoLRelay && !isMobilePlatform

    val isSelectedMacWireless: Boolean
        get() {
            val saved = macAddress.trim()
            if (saved.isEmpty() || macCandidates.isEmpty()) return false
            val match = macCandidates.firstOrNull { it.mac.trim().equals(saved, ignoreCase = true) }
            return match != null && !match.wired
        }

    val isExternal: Boolean
        get() = accessScope.trim().equals("external", ignoreCase = true)

    val isOwnedRemoteUpdateTarget: Boolean
        get() = (isRemoteControllable || isWoLRelay) && !isExternal

    fun isVisibleInDeviceList(selfControllerId: String?): Boolean {
        if (!selfControllerId.isNullOrBlank() && id == selfControllerId) {
            return false
        }
        return if (role.trim().equals("controller", ignoreCase = true)) {
            isMobilePlatform
        } else {
            true
        }
    }

    companion object {
        fun stripControllerSuffix(name: String): String {
            val trimmed = name.trim()
            val suffix = " (controller)"
            return if (trimmed.length > suffix.length && trimmed.endsWith(suffix, ignoreCase = true)) {
                trimmed.dropLast(suffix.length).trim()
            } else {
                trimmed
            }
        }

        fun filterVisibleDevices(list: List<Device>, selfControllerId: String?): List<Device> {
            val out = ArrayList<Device>(list.size)
            val mobileIdx = HashMap<String, Int>()
            for (raw in list) {
                if (!raw.isVisibleInDeviceList(selfControllerId)) continue
                if (raw.role.trim().equals("controller", ignoreCase = true) && raw.isMobilePlatform) {
                    val cleanName = stripControllerSuffix(raw.name)
                    val dev = if (cleanName.isNotEmpty()) raw.copy(name = cleanName) else raw
                    val key = "${dev.platform.trim().lowercase()}:${dev.name.trim().lowercase()}"
                    val prevIdx = mobileIdx[key]
                    if (prevIdx != null) {
                        val cur = out[prevIdx]
                        val devSeen = dev.lastSeenAt.orEmpty()
                        val curSeen = cur.lastSeenAt.orEmpty()
                        val devCreated = dev.createdAt.orEmpty()
                        val curCreated = cur.createdAt.orEmpty()
                        val prefer = when {
                            dev.online != cur.online -> dev.online
                            devSeen != curSeen -> devSeen > curSeen
                            devCreated != curCreated -> devCreated > curCreated
                            else -> !dev.publicKey.isNullOrBlank() && cur.publicKey.isNullOrBlank()
                        }
                        if (prefer) out[prevIdx] = dev
                        continue
                    }
                    mobileIdx[key] = out.size
                    out.add(dev)
                } else {
                    out.add(raw)
                }
            }
            return out
        }
    }
}

@Serializable
data class AccountPreferences(
    @SerialName("theme_preset") val themePreset: String = "12t",
    @SerialName("color_mode") val colorMode: String = "system",
    @SerialName("language") val language: String = "system",
    @SerialName("default_codec") val defaultCodec: String = "auto",
    @SerialName("bitrate_cap_mbps") val bitrateCapMbps: Int = 0,
    @SerialName("default_turn") val defaultTurn: Boolean = false,
    @SerialName("auto_lock_on_disconnect") val autoLockOnDisconnect: Boolean = false,
    @SerialName("default_allow_clipboard") val defaultAllowClipboard: Boolean = true,
    @SerialName("default_allow_files") val defaultAllowFiles: Boolean = true,
    @SerialName("updated_at") val updatedAt: String = "",
) {
    fun toUpdateRequest() = UpdatePreferencesRequest(
        themePreset = themePreset,
        colorMode = colorMode,
        language = language,
        defaultCodec = defaultCodec,
        bitrateCapMbps = bitrateCapMbps,
        defaultTurn = defaultTurn,
        autoLockOnDisconnect = null,
        defaultAllowClipboard = defaultAllowClipboard,
        defaultAllowFiles = defaultAllowFiles,
    )
}

@Serializable
data class UpdatePreferencesRequest(
    @SerialName("theme_preset") val themePreset: String = "12t",
    @SerialName("color_mode") val colorMode: String = "system",
    @SerialName("language") val language: String = "system",
    @SerialName("default_codec") val defaultCodec: String = "auto",
    @SerialName("bitrate_cap_mbps") val bitrateCapMbps: Int = 0,
    @SerialName("default_turn") val defaultTurn: Boolean = false,
    @SerialName("auto_lock_on_disconnect") val autoLockOnDisconnect: Boolean? = null,
    @SerialName("default_allow_clipboard") val defaultAllowClipboard: Boolean = true,
    @SerialName("default_allow_files") val defaultAllowFiles: Boolean = true,
)

@Serializable
data class ThemePresetDescriptor(
    val id: String,
    val name: String,
    val layout: String = "",
    val default: Boolean = false,
)

@Serializable
data class PreferencesResponse(
    val preferences: AccountPreferences = AccountPreferences(),
    @SerialName("available_presets") val availablePresets: List<ThemePresetDescriptor> = emptyList(),
)

@Serializable
data class PresencePayload(
    @SerialName("device_id") val deviceId: String = "",
    val online: Boolean = false,
    @SerialName("app_version") val appVersion: String = "",
    @SerialName("remote_update_capable") val remoteUpdateCapable: Boolean = false,
)

@Serializable
data class RemoteUpdateDeviceRequest(
    @SerialName("target_version") val targetVersion: String = "",
)

@Serializable
data class RemoteUpdateDeviceResult(
    @SerialName("request_id") val requestId: String = "",
    @SerialName("device_id") val deviceId: String = "",
    @SerialName("device_name") val deviceName: String = "",
    @SerialName("current_version") val currentVersion: String = "",
    val accepted: Boolean = false,
    val reason: String = "",
)

@Serializable
data class RemoteUpdateAllRequest(
    @SerialName("target_version") val targetVersion: String = "",
    @SerialName("exclude_device_id") val excludeDeviceId: String = "",
    @SerialName("device_ids") val deviceIds: List<String> = emptyList(),
)

@Serializable
data class RemoteUpdateAllResponse(
    @SerialName("request_id") val requestId: String = "",
    val dispatched: Int = 0,
    val skipped: Int = 0,
    val results: List<RemoteUpdateDeviceResult> = emptyList(),
)

@Serializable
data class DevicePatch(
    val name: String? = null,
    @SerialName("group_name") val groupName: String? = null,
    val favorite: Boolean? = null,
    @SerialName("auth_policy") val authPolicy: String? = null,
    @SerialName("mac_address") val macAddress: String? = null,
    @SerialName("last_ip") val lastIp: String? = null,
    @SerialName("preferred_codec") val preferredCodec: String? = null,
    val tags: String? = null,
)

@Serializable
data class WakeDeviceRequest(
    @SerialName("mac_address") val macAddress: String? = null,
    @SerialName("broadcast_addr") val broadcastAddr: String? = null,
    @SerialName("relay_device_id") val relayDeviceId: String? = null,
)

@Serializable
data class WakeRelayResult(
    @SerialName("relay_device_id") val relayDeviceId: String = "",
    @SerialName("relay_device_name") val relayDeviceName: String = "",
    @SerialName("relay_role") val relayRole: String = "",
    val ok: Boolean = false,
    val method: String = "",
    val error: String = "",
)

@Serializable
data class WakeDeviceResponse(
    @SerialName("target_device_id") val targetDeviceId: String = "",
    @SerialName("mac_address") val macAddress: String = "",
    @SerialName("relays_tried") val relaysTried: Int = 0,
    @SerialName("relays_succeeded") val relaysSucceeded: Int = 0,
    val results: List<WakeRelayResult> = emptyList(),
    @SerialName("offline_gateways") val offlineGateways: List<String> = emptyList(),
    @SerialName("target_mac_wired") val targetMacWired: Boolean? = null,
    @SerialName("wired_mac_available") val wiredMacAvailable: String = "",
)

@Serializable
data class QrApproveResponse(
    val approved: Boolean = true,
    @SerialName("qr_id") val qrId: String = "",
    val status: String = "approved",
)

@Serializable
data class AuthResponse(
    @SerialName("access_token") val accessToken: String,
    @SerialName("refresh_token") val refreshToken: String,
    @SerialName("token_type") val tokenType: String = "Bearer",
    @SerialName("expires_in") val expiresIn: Long,
    val user: User,
)

@Serializable
data class AuthCapabilitiesResponse(
    @SerialName("password_reset_enabled") val passwordResetEnabled: Boolean = false,
    @SerialName("register_email_verification_required") val registerEmailVerificationRequired: Boolean = false,
    @SerialName("registration_open") val registrationOpen: Boolean = true,
)

@Serializable
data class PasswordResetRequestBody(
    val email: String,
    val locale: String = "",
)

@Serializable
data class PasswordResetRequestResponse(
    val ok: Boolean = true,
    @SerialName("cooldown_sec") val cooldownSec: Int = 60,
    @SerialName("expires_in_sec") val expiresInSec: Int = 600,
)

@Serializable
data class PasswordResetConfirmBody(
    val email: String,
    val code: String,
    @SerialName("new_password") val newPassword: String,
)

@Serializable
data class ChangePasswordBody(
    @SerialName("current_password") val currentPassword: String,
    @SerialName("new_password") val newPassword: String,
)

@Serializable
data class ChangePasswordResponse(
    val ok: Boolean = true,
    @SerialName("access_token") val accessToken: String,
    @SerialName("refresh_token") val refreshToken: String,
    @SerialName("token_type") val tokenType: String = "Bearer",
    @SerialName("expires_in") val expiresIn: Long,
    val user: User,
) {
    fun toAuthResponse() = AuthResponse(
        accessToken = accessToken,
        refreshToken = refreshToken,
        tokenType = tokenType,
        expiresIn = expiresIn,
        user = user,
    )
}

@Serializable
data class DeviceListResponse(val devices: List<Device> = emptyList())

@Serializable
data class TurnNodeInfo(
    val host: String,
    val label: String = "",
    val urls: List<String> = emptyList(),
    @SerialName("max_kbps") val maxKbps: Int = 0,
    val username: String = "",
    val credential: String = "",
    val custom: Boolean = false,
) {
    fun displayName(): String = label.trim().ifEmpty { host.trim() }
}

@Serializable
data class IceCredentials(
    val urls: List<String>,
    val username: String,
    val credential: String,
    @SerialName("expires_at") val expiresAt: Long,
    @SerialName("turn_nodes") val turnNodes: List<TurnNodeInfo> = emptyList(),
)

object CustomIceConstants {
    const val MODE_OFF = "off"
    const val MODE_CUSTOM_ONLY = "custom_only"
    const val MODE_MERGE = "merge"

    const val AUTH_SECRET = "secret"
    const val AUTH_STATIC = "static"
}

@Serializable
data class CustomTurnNodeInput(
    val host: String = "",
    val label: String = "",
    val urls: List<String> = emptyList(),
    @SerialName("max_kbps") val maxKbps: Int = 0,
    @SerialName("auth_type") val authType: String = CustomIceConstants.AUTH_SECRET,
    @SerialName("auth_secret") val authSecret: String = "",
    val username: String = "",
    val password: String = "",
)

@Serializable
data class CustomIceRequest(
    val mode: String,
    @SerialName("stun_urls") val stunUrls: List<String> = emptyList(),
    @SerialName("turn_nodes") val turnNodes: List<CustomTurnNodeInput> = emptyList(),
)

@Serializable
data class CustomTurnNodeView(
    val host: String = "",
    val label: String = "",
    val urls: List<String> = emptyList(),
    @SerialName("max_kbps") val maxKbps: Int = 0,
    @SerialName("auth_type") val authType: String = CustomIceConstants.AUTH_SECRET,
    @SerialName("has_secret") val hasSecret: Boolean = false,
    val username: String = "",
    @SerialName("has_password") val hasPassword: Boolean = false,
) {
    fun displayName(): String = label.trim().ifEmpty { host.trim() }
}

@Serializable
data class CustomIceResponse(
    val mode: String = CustomIceConstants.MODE_OFF,
    @SerialName("stun_urls") val stunUrls: List<String> = emptyList(),
    @SerialName("turn_nodes") val turnNodes: List<CustomTurnNodeView> = emptyList(),
    @SerialName("updated_at") val updatedAt: String = "",
)

@Serializable
data class GuestJoinResponse(
    @SerialName("device_id") val deviceId: String,
    val token: String,
    @SerialName("expires_at") val expiresAt: Long,
    @SerialName("allow_unattended") val allowUnattended: Boolean = false,
    val target: Device,
)

@Serializable
data class CreateDeviceRequest(
    val name: String,
    val platform: String,
    @SerialName("public_key") val publicKey: String,
    val role: String,
)

@Serializable
data class ClientHelloPayload(
    val platform: String,
    @SerialName("device_name") val deviceName: String,
    @SerialName("app_version") val appVersion: String = "",
    val capabilities: List<String>,
)

@Serializable
data class VideoCodecCapabilities(
    @SerialName("hevc_444") val hevc444: Boolean = false,
    @SerialName("h264_high") val h264High: Boolean = false,
    val fec: Boolean = false,
    @SerialName("relative_mouse") val relativeMouse: Boolean = false,
    val gamepad: Boolean = false,
    @SerialName("hardware_encoders") val hardwareEncoders: List<String> = emptyList(),
)

@Serializable
data class SessionRequestPayload(
    val mode: String,
    @SerialName("session_kind") val sessionKind: String? = null,
    val unattended: String? = null,
    val capabilities: List<String>,
    @SerialName("video_codecs") val videoCodecs: List<String>? = null,
    @SerialName("video_codec") val videoCodec: String? = null,
    @SerialName("video_caps") val videoCaps: VideoCodecCapabilities? = null,
    val transport: String? = null,
    @SerialName("turn_host") val turnHost: String? = null,
    @SerialName("nat_type") val natType: String? = null,
    @SerialName("nat_port_step") val natPortStep: Int? = null,
    @SerialName("requested_permissions") val requestedPermissions: Permissions? = null,
    @SerialName("controller_name") val controllerName: String? = null,
    @SerialName("controller_os") val controllerOs: String? = null,
    @SerialName("initial_cwd") val initialCwd: String? = null,
)

@Serializable
data class SessionAcceptPayload(
    val accepted: Boolean,
    val reason: String? = null,
    val headless: Boolean = false,
    @SerialName("session_kind") val sessionKind: String? = null,
    @SerialName("video_codecs") val videoCodecs: List<String>? = null,
    @SerialName("video_codec") val videoCodec: String? = null,
    @SerialName("video_caps") val videoCaps: VideoCodecCapabilities? = null,
    @SerialName("nat_type") val natType: String? = null,
    @SerialName("nat_port_step") val natPortStep: Int? = null,
    @SerialName("initial_cwd") val initialCwd: String? = null,
    @SerialName("is_agent_session") val isAgentSession: Boolean? = null,
) {
    val isAgentKind: Boolean
        get() = isAgentSession == true || SessionKind.normalize(sessionKind) == SessionKind.AGENT

    val isShellSession: Boolean
        get() = SessionKind.normalize(sessionKind) == SessionKind.SHELL

    val isFilesSession: Boolean
        get() = SessionKind.normalize(sessionKind) == SessionKind.FILES
}

@Serializable
data class SignalPayload(
    val type: String,
    val sdp: String,
    @SerialName("fingerprint_signature") val fingerprintSignature: String? = null,
)

@Serializable
data class IcePayload(
    val candidate: String,
    @SerialName("sdp_mid") val sdpMid: String? = null,
    @SerialName("sdp_mline_index") val sdpMLineIndex: Int = 0,
)

@Serializable
data class SessionEndPayload(val reason: String? = null)

@Serializable
data class ErrorPayload(
    val code: String = "",
    val message: String,
)

@Serializable
data class PublicKeyBundle(
    val ed25519: String,
    val x25519: String,
)

@Serializable
data class EncryptedMessage(
    val version: Int = 1,
    val ephemeral: String,
    val nonce: String,
    val ciphertext: String,
)

@Serializable
data class MonitorInfo(
    val id: Int,
    val name: String,
    val width: Int,
    val height: Int,
    @SerialName("refresh_rate") val refreshRate: Int = 0,
    val primary: Boolean = false,
)

@Serializable
data class VideoSettings(
    val fps: Int,
    val width: Int,
    val height: Int,
    val codec: String? = null,
    @SerialName("max_bitrate_kbps") val maxBitrateKbps: Int? = null,
    @SerialName("hide_remote_cursor") val hideRemoteCursor: Boolean? = null,
    @SerialName("force_hide_remote_cursor") val forceHideRemoteCursor: Boolean? = null,
    @SerialName("encoder_speed") val encoderSpeed: String? = null,
    @SerialName("encoder_speed_active") val encoderSpeedActive: String? = null,
)

@Serializable
data class Permissions(
    val screen: Boolean = true,
    val mouse: Boolean = true,
    val keyboard: Boolean = true,
    val clipboard: Boolean = false,
    @SerialName("clipboard_files") val clipboardFiles: Boolean = false,
    val files: Boolean = false,
    @SerialName("audio_system") val audioSystem: Boolean = false,
    @SerialName("audio_mic") val audioMic: Boolean = false,
    val terminal: Boolean = false,
    @SerialName("agent_cli") val agentCli: Boolean = false,
    @SerialName("port_forward") val portForward: Boolean = false,
) {
    companion object {
        fun agentOnly(): Permissions = Permissions(
            screen = false,
            mouse = false,
            keyboard = false,
            agentCli = true,
        )

        fun shellOnly(): Permissions = Permissions(
            screen = false,
            mouse = false,
            keyboard = false,
            clipboard = true,
            clipboardFiles = false,
            files = false,
            audioSystem = false,
            audioMic = false,
            terminal = true,
            agentCli = false,
        )

        fun filesOnly(): Permissions = Permissions(
            screen = false,
            mouse = false,
            keyboard = false,
            clipboard = false,
            clipboardFiles = false,
            files = true,
            audioSystem = false,
            audioMic = false,
            terminal = false,
            agentCli = false,
        )

        fun portForwardOnly(): Permissions = Permissions(
            screen = false,
            mouse = false,
            keyboard = false,
            clipboard = false,
            clipboardFiles = false,
            files = false,
            audioSystem = false,
            audioMic = false,
            terminal = false,
            agentCli = false,
            portForward = true,
        )
    }
}

@Serializable
data class AgentModelOption(
    val id: String = "",
    val label: String = "",
    val description: String = "",
    @SerialName("supported_efforts") val supportedEfforts: List<String> = emptyList(),
    @SerialName("default_effort") val defaultEffort: String = "",
)

@Serializable
data class AgentSlashCommandInfo(
    val command: String = "",
    val description: String = "",
)

@Serializable
data class AgentDescriptor(
    val id: String = "",
    val name: String = "",
    val kind: String = "",
    val version: String = "",
    val available: Boolean = false,
    @SerialName("disabled") val disabled: Boolean = false,
    @SerialName("status_reason") val statusReason: String = "",
    @SerialName("supports_stream") val supportsStream: Boolean = false,
    @SerialName("supports_pty") val supportsPty: Boolean = false,
    @SerialName("supports_acp") val supportsAcp: Boolean = false,
    @SerialName("supports_images") val supportsImages: Boolean = false,
    @SerialName("install_hint") val installHint: String = "",
    val custom: Boolean = false,
    @SerialName("custom_mode") val customMode: String = "",
    @SerialName("binary_path") val binaryPath: String = "",
    @SerialName("prompt_args") val promptArgs: List<String> = emptyList(),
    @SerialName("pty_args") val ptyArgs: List<String> = emptyList(),
    @SerialName("acp_args") val acpArgs: List<String> = emptyList(),
    @SerialName("extra_args") val extraArgs: List<String> = emptyList(),
    val modes: List<String> = emptyList(),
    @SerialName("default_mode") val defaultMode: String = "",
    val models: List<AgentModelOption> = emptyList(),
    @SerialName("default_model") val defaultModel: String = "",
    @SerialName("reasoning_efforts") val reasoningEfforts: List<String> = emptyList(),
    @SerialName("default_effort") val defaultEffort: String = "",
    @SerialName("slash_commands") val slashCommands: List<AgentSlashCommandInfo> = emptyList(),
) {
    val isSelectable: Boolean
        get() = available && !disabled

    val effectiveModels: List<AgentModelOption>
        get() {
            if (models.isNotEmpty()) return models
            val k = kind.trim().lowercase().ifEmpty { id.trim().lowercase() }
            return when (k) {
                "agy", "antigravity" -> listOf(
                    AgentModelOption("gemini-4-neon", "Gemini 4 Neon", supportedEfforts = listOf("low", "medium", "high", "xhigh"), defaultEffort = "high"),
                    AgentModelOption("gemini-4-carbon", "Gemini 4 Carbon", supportedEfforts = listOf("low", "medium", "high"), defaultEffort = "medium"),
                    AgentModelOption("gemini-4-hydrogen", "Gemini 4 Hydrogen", supportedEfforts = listOf("low", "medium", "high", "xhigh"), defaultEffort = "high"),
                    AgentModelOption("gemini-pro-orchestrator-neon", "Orchestrator (Neon)"),
                    AgentModelOption("claude-opus-5-5", "Claude Opus 5.5", supportedEfforts = listOf("low", "medium", "high"), defaultEffort = "medium"),
                    AgentModelOption("claude-sonnet-5-5", "Claude Sonnet 5.5", supportedEfforts = listOf("low", "medium", "high"), defaultEffort = "medium"),
                )
                "codex" -> listOf(
                    AgentModelOption("gpt-5.4", "GPT-5.4", supportedEfforts = listOf("low", "medium", "high", "xhigh"), defaultEffort = "medium"),
                    AgentModelOption("gpt-5.3-codex", "GPT-5.3 Codex", supportedEfforts = listOf("low", "medium", "high", "xhigh"), defaultEffort = "medium"),
                    AgentModelOption("gpt-5.2-codex", "GPT-5.2 Codex", supportedEfforts = listOf("low", "medium", "high", "xhigh"), defaultEffort = "medium"),
                )
                "claude" -> listOf(
                    AgentModelOption("sonnet", "Claude Sonnet", supportedEfforts = listOf("low", "medium", "high", "max"), defaultEffort = "medium"),
                    AgentModelOption("opus", "Claude Opus", supportedEfforts = listOf("low", "medium", "high", "max"), defaultEffort = "high"),
                    AgentModelOption("haiku", "Claude Haiku", supportedEfforts = listOf("low", "medium", "high"), defaultEffort = "medium"),
                )
                "deepseek", "dsh" -> listOf(
                    AgentModelOption("deepseek-reasoner", "DeepSeek Reasoner", supportedEfforts = listOf("none", "low", "medium", "high", "max"), defaultEffort = "high"),
                    AgentModelOption("deepseek-chat", "DeepSeek Chat", supportedEfforts = listOf("none", "low", "medium", "high"), defaultEffort = "medium"),
                    AgentModelOption("deepseek-v4", "DeepSeek V4", supportedEfforts = listOf("none", "low", "medium", "high", "max"), defaultEffort = "high"),
                )
                "grok" -> listOf(
                    AgentModelOption("grok-4.7", "Grok 4.7"),
                    AgentModelOption("grok-4.6", "Grok 4.6"),
                    AgentModelOption("grok-4.5", "Grok 4.5"),
                    AgentModelOption("grok-4.20-reasoning", "Grok 4.20 Reasoning"),
                    AgentModelOption("grok-code-fast-1", "Grok Code Fast"),
                )
                "gemini" -> listOf(
                    AgentModelOption("gemini-2.5-pro", "Gemini 2.5 Pro"),
                    AgentModelOption("gemini-2.5-flash", "Gemini 2.5 Flash"),
                )
                else -> emptyList()
            }
        }

    fun effectiveEffortsFor(modelId: String): Pair<List<String>, String> {
        val list = effectiveModels
        val target = modelId.trim().ifEmpty { defaultModel.trim() }
        var efforts = reasoningEfforts
        if (efforts.isEmpty() && models.isEmpty()) {
            efforts = list.firstOrNull { it.supportedEfforts.isNotEmpty() }?.supportedEfforts.orEmpty()
        }
        var defEff = defaultEffort.trim()
        if (target.isNotEmpty()) {
            val match = list.firstOrNull { it.id.equals(target, ignoreCase = true) }
            if (match != null) {
                efforts = if (match.supportedEfforts.isNotEmpty()) match.supportedEfforts else if (models.isEmpty()) emptyList() else efforts
                if (match.defaultEffort.isNotBlank()) defEff = match.defaultEffort.trim()
            }
        }
        return efforts to defEff
    }
}

@Serializable
data class AgentDiscoveredWorkspace(
    val path: String = "",
    @SerialName("agent_ids") val agentIds: List<String> = emptyList(),
    val allowed: Boolean = false,
    @SerialName("session_count") val sessionCount: Int = 0,
    @SerialName("last_used_at") val lastUsedAt: Long = 0L,
)

@Serializable
data class AgentHistoryItem(
    @SerialName("agent_id") val agentId: String = "",
    val cwd: String = "",
    @SerialName("conversation_id") val conversationId: String = "",
    val title: String = "",
    @SerialName("updated_at") val updatedAt: Long = 0L,
    @SerialName("source") val source: String = "",
    @SerialName("origin") val origin: String = "",
    val archived: Boolean = false,
    val pinned: Boolean = false,
) {
    val effectiveOrigin: String
        get() = when (origin.trim().lowercase()) {
            "cli" -> "cli"
            "client" -> "client"
            "deskpeer" -> "deskpeer"
            else -> if (source.equals("native", ignoreCase = true)) "cli" else "deskpeer"
        }
}

@Serializable
data class AgentGitDiffHunk(
    val header: String = "",
    @SerialName("old_start") val oldStart: Int = 0,
    @SerialName("old_lines") val oldLines: Int = 0,
    @SerialName("new_start") val newStart: Int = 0,
    @SerialName("new_lines") val newLines: Int = 0,
    val lines: List<String> = emptyList(),
)

@Serializable
data class AgentGitFileDiff(
    val path: String = "",
    @SerialName("old_path") val oldPath: String = "",
    val status: String = "",
    val additions: Int = 0,
    val deletions: Int = 0,
    val binary: Boolean = false,
    val truncated: Boolean = false,
    val hunks: List<AgentGitDiffHunk> = emptyList(),
)

@Serializable
data class AgentGitDiff(
    @SerialName("is_git_repo") val isGitRepo: Boolean = false,
    val branch: String = "",
    @SerialName("head_sha") val headSha: String = "",
    @SerialName("total_files") val totalFiles: Int = 0,
    @SerialName("total_additions") val totalAdditions: Int = 0,
    @SerialName("total_deletions") val totalDeletions: Int = 0,
    val truncated: Boolean = false,
    val files: List<AgentGitFileDiff> = emptyList(),
)

@Serializable
data class AgentFilePreview(
    val path: String = "",
    val content: String = "",
    @SerialName("start_line") val startLine: Int = 0,
    @SerialName("end_line") val endLine: Int = 0,
    @SerialName("total_lines") val totalLines: Int = 0,
    val size: Long = 0L,
    val truncated: Boolean = false,
    val binary: Boolean = false,
    val language: String = "",
)

@Serializable
data class AgentFileMatch(
    val path: String = "",
    val name: String = "",
    val size: Long = 0L,
    val score: Int = 0,
)

@Serializable
data class AgentArtifact(
    val id: String = "",
    val name: String = "",
    @SerialName("mime_type") val mimeType: String = "",
    val size: Long = 0L,
    val sha256: String = "",
    @SerialName("is_image") val isImage: Boolean = false,
    @SerialName("rel_path") val relPath: String = "",
    val kind: String = "",
    val width: Int = 0,
    val height: Int = 0,
    @SerialName("attachment_id") val attachmentId: String = "",
)

@Serializable
data class AgentApprovalOption(
    val id: String = "",
    val label: String = "",
    val description: String = "",
    val decision: String = "",
)

@Serializable
data class AgentApprovalRequest(
    val id: String = "",
    val action: String = "",
    @SerialName("tool_name") val toolName: String = "",
    val title: String = "",
    val detail: String = "",
    val risk: String = "",
    val reason: String = "",
    @SerialName("expires_at") val expiresAt: Long = 0L,
    val decision: String = "",
    @SerialName("option_id") val optionId: String = "",
    val options: List<AgentApprovalOption> = emptyList(),
)

@Serializable
data class AgentQuestionChoice(
    val id: String = "",
    val label: String = "",
    val description: String = "",
    val recommended: Boolean = false,
)

@Serializable
data class AgentQuestionItem(
    val id: String = "",
    val header: String = "",
    val question: String = "",
    @SerialName("multi_select") val multiSelect: Boolean = false,
    @SerialName("allow_other") val allowOther: Boolean = false,
    val secret: Boolean = false,
    val options: List<AgentQuestionChoice> = emptyList(),
)

@Serializable
data class AgentQuestionAnswerItem(
    @SerialName("question_id") val questionId: String = "",
    val selected: List<String> = emptyList(),
    @SerialName("other_text") val otherText: String = "",
)

@Serializable
data class AgentQuestionRequest(
    val id: String = "",
    val title: String = "",
    val message: String = "",
    val questions: List<AgentQuestionItem> = emptyList(),
    @SerialName("expires_at") val expiresAt: Long = 0L,
    val status: String = "",
    val answers: List<AgentQuestionAnswerItem> = emptyList(),
)

@Serializable
data class AgentTaskSummary(
    @SerialName("task_id") val taskId: String = "",
    @SerialName("run_id") val runId: String = "",
    @SerialName("agent_id") val agentId: String = "",
    @SerialName("agent_name") val agentName: String = "",
    val cwd: String = "",
    @SerialName("conversation_id") val conversationId: String = "",
    val title: String = "",
    val status: String = "",
    val mode: String = "",
    @SerialName("approval_policy") val approvalPolicy: String = "",
    @SerialName("changed_files") val changedFiles: Int = 0,
    @SerialName("checkpoint_id") val checkpointId: String = "",
    @SerialName("last_seq") val lastSeq: Long = 0L,
    @SerialName("created_at") val createdAt: Long = 0L,
    @SerialName("updated_at") val updatedAt: Long = 0L,
    val error: String = "",
    @SerialName("pending_approval") val pendingApproval: AgentApprovalRequest? = null,
    @SerialName("pending_question") val pendingQuestion: AgentQuestionRequest? = null,
    @SerialName("crew_id") val crewId: String = "",
    @SerialName("dispatch_id") val dispatchId: String = "",
    @SerialName("crew_role") val crewRole: String = "",
)

@Serializable
data class AgentCrewTask(
    @SerialName("task_id") val taskId: String = "",
    val title: String = "",
    val spec: String = "",
    val deps: List<String> = emptyList(),
    @SerialName("assigned_dispatch_id") val assignedDispatchId: String = "",
    @SerialName("agent_id") val agentId: String = "",
    val role: String = "",
    val status: String = "",
    @SerialName("progress_note") val progressNote: String = "",
    val result: String = "",
    @SerialName("failure_count") val failureCount: Int = 0,
    @SerialName("circuit_broken") val circuitBroken: Boolean = false,
)

@Serializable
data class AgentCrewWorker(
    @SerialName("dispatch_id") val dispatchId: String = "",
    @SerialName("task_id") val taskId: String = "",
    @SerialName("background_task_id") val backgroundTaskId: String = "",
    val label: String = "",
    val role: String = "",
    @SerialName("agent_id") val agentId: String = "",
    @SerialName("agent_name") val agentName: String = "",
    val model: String = "",
    @SerialName("worktree_mode") val worktreeMode: String = "",
    @SerialName("worktree_path") val worktreePath: String = "",
    val branch: String = "",
    val lifecycle: String = "",
    val outcome: String = "",
    @SerialName("keep_open") val keepOpen: Boolean = false,
    @SerialName("changed_files") val changedFiles: Int = 0,
    val additions: Int = 0,
    val deletions: Int = 0,
    @SerialName("progress_note") val progressNote: String = "",
    @SerialName("latest_mail") val latestMail: String = "",
    @SerialName("started_at") val startedAt: Long = 0L,
    @SerialName("updated_at") val updatedAt: Long = 0L,
    val error: String = "",
    @SerialName("pending_approval") val pendingApproval: AgentApprovalRequest? = null,
    @SerialName("pending_question") val pendingQuestion: AgentQuestionRequest? = null,
)

@Serializable
data class AgentCrewGate(
    @SerialName("gate_id") val gateId: String = "",
    @SerialName("task_id") val taskId: String = "",
    @SerialName("dispatch_id") val dispatchId: String = "",
    @SerialName("worker_label") val workerLabel: String = "",
    val question: String = "",
    val options: List<String> = emptyList(),
    val status: String = "",
    val resolution: String = "",
    @SerialName("created_at") val createdAt: Long = 0L,
)

@Serializable
data class AgentCrewRunSummary(
    @SerialName("crew_id") val crewId: String = "",
    val objective: String = "",
    @SerialName("coordinator_id") val coordinatorId: String = "",
    @SerialName("coordinator_name") val coordinatorName: String = "",
    @SerialName("coordinator_task_id") val coordinatorTaskId: String = "",
    @SerialName("conversation_id") val conversationId: String = "",
    @SerialName("allowed_agents") val allowedAgents: List<String> = emptyList(),
    val cwd: String = "",
    @SerialName("base_ref") val baseRef: String = "",
    @SerialName("integration_path") val integrationPath: String = "",
    @SerialName("integration_branch") val integrationBranch: String = "",
    @SerialName("merge_clean") val mergeClean: Boolean = false,
    @SerialName("conflict_files") val conflictFiles: List<String> = emptyList(),
    @SerialName("total_changed_files") val totalChangedFiles: Int = 0,
    @SerialName("total_additions") val totalAdditions: Int = 0,
    @SerialName("total_deletions") val totalDeletions: Int = 0,
    @SerialName("checkpoint_id") val checkpointId: String = "",
    val status: String = "",
    @SerialName("status_note") val statusNote: String = "",
    @SerialName("max_parallel") val maxParallel: Int = 0,
    @SerialName("needs_you_count") val needsYouCount: Int = 0,
    val tasks: List<AgentCrewTask> = emptyList(),
    val workers: List<AgentCrewWorker> = emptyList(),
    val gates: List<AgentCrewGate> = emptyList(),
    @SerialName("created_at") val createdAt: Long = 0L,
    @SerialName("updated_at") val updatedAt: Long = 0L,
    val error: String = "",
)

@Serializable
data class AgentReviewFinding(
    val id: String = "",
    val severity: String = "",
    val file: String = "",
    val line: Int = 0,
    val title: String = "",
    val detail: String = "",
    val suggestion: String = "",
)

@Serializable
data class AgentReviewResult(
    @SerialName("reviewer_agent_id") val reviewerAgentId: String = "",
    @SerialName("reviewer_agent_name") val reviewerAgentName: String = "",
    val summary: String = "",
    @SerialName("raw_output") val rawOutput: String = "",
    @SerialName("duration_ms") val durationMs: Long = 0L,
    val findings: List<AgentReviewFinding> = emptyList(),
)

@Serializable
data class AgentEscalateHint(
    val target: String = "",
    val cwd: String = "",
    val reason: String = "",
)

@Serializable
data class AgentManagePayload(
    @SerialName("agent_id") val agentId: String = "",
    val name: String = "",
    val enabled: Boolean? = null,
    @SerialName("binary_path") val binaryPath: String = "",
    @SerialName("custom_mode") val customMode: String = "",
    @SerialName("prompt_args") val promptArgs: List<String> = emptyList(),
    @SerialName("pty_args") val ptyArgs: List<String> = emptyList(),
    @SerialName("acp_args") val acpArgs: List<String> = emptyList(),
    @SerialName("default_mode") val defaultMode: String = "",
    @SerialName("default_model") val defaultModel: String = "",
    @SerialName("extra_args") val extraArgs: List<String> = emptyList(),
    @SerialName("allow_external_guest") val allowExternalGuest: Boolean? = null,
    @SerialName("policy_enabled") val policyEnabled: Boolean? = null,
    @SerialName("root_path") val rootPath: String = "",
)

@Serializable
data class AgentGitStatus(
    @SerialName("is_git_repo") val isGitRepo: Boolean = false,
    val branch: String = "",
    @SerialName("head_sha") val headSha: String = "",
    val branches: List<String> = emptyList(),
    @SerialName("staged_files") val stagedFiles: List<String> = emptyList(),
    @SerialName("modified_files") val modifiedFiles: List<String> = emptyList(),
    @SerialName("untracked_files") val untrackedFiles: List<String> = emptyList(),
    val ahead: Int = 0,
    val behind: Int = 0,
    val dirty: Boolean = false,
)

@Serializable
data class AgentWorktreeInfo(
    val id: String = "",
    val path: String = "",
    val branch: String = "",
    @SerialName("agent_id") val agentId: String = "",
    @SerialName("created_at") val createdAt: Long = 0L,
    @SerialName("changed_files") val changedFiles: Int = 0,
    val additions: Int = 0,
    val deletions: Int = 0,
    val summary: String = "",
)

@Serializable
data class AgentArenaEntry(
    @SerialName("agent_id") val agentId: String = "",
    @SerialName("agent_name") val agentName: String = "",
    @SerialName("task_id") val taskId: String = "",
    @SerialName("run_id") val runId: String = "",
    @SerialName("worktree_path") val worktreePath: String = "",
    val branch: String = "",
    val status: String = "",
    val error: String = "",
)

@Serializable
data class AgentWorkspaceRuleFile(
    val name: String = "",
    @SerialName("rel_path") val relPath: String = "",
    val size: Long = 0L,
)

@Serializable
data class AgentWorkspaceContext(
    val cwd: String = "",
    @SerialName("is_git_repo") val isGitRepo: Boolean = false,
    val branch: String = "",
    @SerialName("head_sha") val headSha: String = "",
    val dirty: Boolean = false,
    @SerialName("rule_files") val ruleFiles: List<AgentWorkspaceRuleFile> = emptyList(),
    @SerialName("mcp_server_names") val mcpServerNames: List<String> = emptyList(),
    val skills: List<String> = emptyList(),
    @SerialName("slash_commands") val slashCommands: List<AgentSlashCommandInfo> = emptyList(),
)

@Serializable
data class AgentCatalog(
    val agents: List<AgentDescriptor> = emptyList(),
    @SerialName("allowed_roots") val allowedRoots: List<String> = emptyList(),
    @SerialName("default_agent_id") val defaultAgentId: String = "",
    @SerialName("default_cwd") val defaultCwd: String = "",
    @SerialName("recent_sessions") val recentSessions: List<AgentHistoryItem> = emptyList(),
    @SerialName("discovered_workspaces") val discoveredWorkspaces: List<AgentDiscoveredWorkspace> = emptyList(),
    @SerialName("can_manage_roots") val canManageRoots: Boolean = false,
    @SerialName("can_manage_agents") val canManageAgents: Boolean = false,
    @SerialName("allow_external_guest") val allowExternalGuest: Boolean = false,
    @SerialName("agent_enabled") val agentEnabled: Boolean = false,
    @SerialName("default_approval_policy") val defaultApprovalPolicy: String = "",
    @SerialName("supports_snapshot") val supportsSnapshot: Boolean = false,
    @SerialName("supports_tasks") val supportsTasks: Boolean = false,
    @SerialName("active_tasks") val activeTasks: List<AgentTaskSummary> = emptyList(),
    @SerialName("supports_crew") val supportsCrew: Boolean = false,
    @SerialName("active_crews") val activeCrews: List<AgentCrewRunSummary> = emptyList(),
)

@Serializable
data class AgentDirEntry(
    val name: String = "",
    val path: String = "",
    @SerialName("has_children") val hasChildren: Boolean = false,
)

@Serializable
data class AgentStreamEvent(
    val kind: String = "",
    val text: String = "",
    @SerialName("conversation_id") val conversationId: String = "",
    val model: String = "",
    @SerialName("tool_id") val toolId: String = "",
    @SerialName("tool_name") val toolName: String = "",
    @SerialName("tool_summary") val toolSummary: String = "",
    @SerialName("tool_output") val toolOutput: String = "",
    @SerialName("tool_success") val toolSuccess: Boolean? = null,
    val status: String = "",
    @SerialName("duration_ms") val durationMs: Long = 0L,
    @SerialName("input_tokens") val inputTokens: Int = 0,
    @SerialName("output_tokens") val outputTokens: Int = 0,
    @SerialName("exit_code") val exitCode: Int = 0,
    val error: String = "",
    val seq: Long = 0L,
    @SerialName("checkpoint_id") val checkpointId: String = "",
    @SerialName("changed_files") val changedFiles: Int = 0,
    val additions: Int = 0,
    val deletions: Int = 0,
    val approval: AgentApprovalRequest? = null,
    val question: AgentQuestionRequest? = null,
    val artifacts: List<AgentArtifact> = emptyList(),
    @SerialName("escalate_hint") val escalateHint: AgentEscalateHint? = null,
)

@Serializable
data class AgentAttachment(
    val id: String = "",
    val name: String = "",
    @SerialName("mime_type") val mimeType: String = "",
    val size: Long = 0L,
    @SerialName("is_image") val isImage: Boolean = false,
    @SerialName("rel_path") val relPath: String = "",
)

@Serializable
data class AgentHistoryToolItem(
    val id: String = "",
    val name: String = "",
    val summary: String = "",
    val output: String = "",
    val status: String = "",
)

@Serializable
data class AgentHistoryBlock(
    val kind: String = "",
    val text: String = "",
    @SerialName("tool_id") val toolId: String = "",
)

@Serializable
data class AgentHistoryMessage(
    val role: String = "",
    val text: String = "",
    val thinking: String = "",
    val model: String = "",
    val timestamp: Long = 0L,
    val tools: List<AgentHistoryToolItem> = emptyList(),
    val blocks: List<AgentHistoryBlock> = emptyList(),
    @SerialName("total_tools") val totalTools: Int = 0,
    @SerialName("in_progress") val inProgress: Boolean = false,
)

@Serializable
data class AgentHostRoot(
    val id: String = "",
    val label: String = "",
    val path: String = "",
    val kind: String = "",
)

@Serializable
data class AgentHostEntry(
    val name: String = "",
    val path: String = "",
    @SerialName("is_dir") val isDir: Boolean = false,
    val size: Long = 0L,
    @SerialName("mod_time") val modTime: Long = 0L,
    @SerialName("is_image") val isImage: Boolean = false,
    val hidden: Boolean = false,
)

@Serializable
data class AgentMessage(
    val type: String,
    @SerialName("request_id") val requestId: String? = null,
    @SerialName("run_id") val runId: String? = null,
    @SerialName("agent_id") val agentId: String? = null,
    val cwd: String? = null,
    val prompt: String? = null,
    @SerialName("conversation_id") val conversationId: String? = null,
    val mode: String? = null,
    val model: String? = null,
    @SerialName("reasoning_effort") val reasoningEffort: String? = null,
    val catalog: AgentCatalog? = null,
    val dirs: List<AgentDirEntry>? = null,
    val event: AgentStreamEvent? = null,
    val sessions: List<AgentHistoryItem>? = null,
    val messages: List<AgentHistoryMessage>? = null,
    @SerialName("has_more") val hasMore: Boolean? = null,
    @SerialName("total_messages") val totalMessages: Int? = null,
    val data: String? = null,
    val cols: Int? = null,
    val rows: Int? = null,
    @SerialName("exit_code") val exitCode: Int? = null,
    @SerialName("upload_id") val uploadId: String? = null,
    @SerialName("file_name") val fileName: String? = null,
    @SerialName("mime_type") val mimeType: String? = null,
    val size: Long? = null,
    val offset: Long? = null,
    val sha256: String? = null,
    val attachment: AgentAttachment? = null,
    @SerialName("attachment_ids") val attachmentIds: List<String>? = null,
    @SerialName("task_id") val taskId: String? = null,
    val seq: Long? = null,
    @SerialName("since_seq") val sinceSeq: Long? = null,
    val replay: Boolean? = null,
    val path: String? = null,
    @SerialName("parent_path") val parentPath: String? = null,
    val query: String? = null,
    @SerialName("start_line") val startLine: Int? = null,
    @SerialName("max_lines") val maxLines: Int? = null,
    val limit: Int? = null,
    @SerialName("monitor_id") val monitorId: Int? = null,
    @SerialName("max_width") val maxWidth: Int? = null,
    @SerialName("checkpoint_id") val checkpointId: String? = null,
    @SerialName("approval_policy") val approvalPolicy: String? = null,
    @SerialName("approval_id") val approvalId: String? = null,
    val decision: String? = null,
    @SerialName("option_id") val optionId: String? = null,
    @SerialName("question_id") val questionId: String? = null,
    val answers: List<AgentQuestionAnswerItem>? = null,
    val cancelled: Boolean? = null,
    @SerialName("artifact_id") val artifactId: String? = null,
    @SerialName("source_task_id") val sourceTaskId: String? = null,
    @SerialName("source_agent_id") val sourceAgentId: String? = null,
    val ok: Boolean? = null,
    val message: String? = null,
    val truncated: Boolean? = null,
    @SerialName("last_seq") val lastSeq: Long? = null,
    @SerialName("git_diff") val gitDiff: AgentGitDiff? = null,
    @SerialName("file_preview") val filePreview: AgentFilePreview? = null,
    val files: List<AgentFileMatch>? = null,
    @SerialName("host_roots") val hostRoots: List<AgentHostRoot>? = null,
    @SerialName("host_entries") val hostEntries: List<AgentHostEntry>? = null,
    val artifact: AgentArtifact? = null,
    val tasks: List<AgentTaskSummary>? = null,
    val task: AgentTaskSummary? = null,
    val review: AgentReviewResult? = null,
    @SerialName("restored_files") val restoredFiles: List<String>? = null,
    @SerialName("removed_files") val removedFiles: List<String>? = null,
    @SerialName("use_worktree") val useWorktree: Boolean? = null,
    @SerialName("agent_ids") val agentIds: List<String>? = null,
    @SerialName("manage_action") val manageAction: String? = null,
    @SerialName("manage_payload") val managePayload: AgentManagePayload? = null,
    val branch: String? = null,
    @SerialName("create_branch") val createBranch: Boolean? = null,
    val staged: Boolean? = null,
    @SerialName("commit_message") val commitMessage: String? = null,
    @SerialName("commit_sha") val commitSha: String? = null,
    @SerialName("git_status") val gitStatus: AgentGitStatus? = null,
    @SerialName("worktree_path") val worktreePath: String? = null,
    val worktrees: List<AgentWorktreeInfo>? = null,
    @SerialName("arena_id") val arenaId: String? = null,
    @SerialName("arena_entries") val arenaEntries: List<AgentArenaEntry>? = null,
    @SerialName("workspace_context") val workspaceContext: AgentWorkspaceContext? = null,
    val pinned: Boolean? = null,
    val deleted: Boolean? = null,
    val title: String? = null,
    val error: String? = null,
    @SerialName("error_code") val errorCode: String? = null,
    @SerialName("refresh") val refresh: Boolean? = null,
    @SerialName("in_progress") val inProgress: Boolean? = null,
    @SerialName("crew_id") val crewId: String? = null,
    @SerialName("dispatch_id") val dispatchId: String? = null,
    @SerialName("gate_id") val gateId: String? = null,
    @SerialName("crew_action") val crewAction: String? = null,
    @SerialName("allowed_agents") val allowedAgents: List<String>? = null,
    @SerialName("max_parallel") val maxParallel: Int? = null,
    val interrupt: Boolean? = null,
    val crew: AgentCrewRunSummary? = null,
    val crews: List<AgentCrewRunSummary>? = null,
) {
    companion object {
        fun encodePtyData(raw: ByteArray): String =
            if (raw.isEmpty()) "" else Base64.getEncoder().encodeToString(raw)

        fun encodeUploadData(raw: ByteArray): String =
            if (raw.isEmpty()) "" else Base64.getEncoder().encodeToString(raw)

        fun encodeArtifactData(raw: ByteArray): String =
            if (raw.isEmpty()) "" else Base64.getEncoder().encodeToString(raw)

        fun decodeArtifactData(encoded: String?): ByteArray {
            if (encoded.isNullOrEmpty()) return ByteArray(0)
            val approxDecoded = (encoded.length.toLong() * 3L) / 4L
            if (approxDecoded > Wire.AGENT_MAX_ARTIFACT_CHUNK + 4L) {
                throw IllegalArgumentException("agent artifact chunk exceeds ${Wire.AGENT_MAX_ARTIFACT_CHUNK} bytes")
            }
            val raw = Base64.getDecoder().decode(encoded)
            if (raw.size > Wire.AGENT_MAX_ARTIFACT_CHUNK) {
                throw IllegalArgumentException("agent artifact chunk exceeds ${Wire.AGENT_MAX_ARTIFACT_CHUNK} bytes")
            }
            return raw
        }

        fun decodePtyData(encoded: String?): ByteArray {
            if (encoded.isNullOrEmpty()) return ByteArray(0)
            val approxDecoded = (encoded.length.toLong() * 3L) / 4L
            if (approxDecoded > Wire.AGENT_MAX_PTY_CHUNK + 4L) {
                throw IllegalArgumentException("agent pty payload exceeds ${Wire.AGENT_MAX_PTY_CHUNK} bytes")
            }
            val raw = Base64.getDecoder().decode(encoded)
            if (raw.size > Wire.AGENT_MAX_PTY_CHUNK) {
                throw IllegalArgumentException("agent pty payload exceeds ${Wire.AGENT_MAX_PTY_CHUNK} bytes")
            }
            return raw
        }
    }
}

@Serializable
data class ShellProfile(
    val id: String = "",
    val name: String = "",
    val path: String = "",
    @SerialName("is_default") val isDefault: Boolean = false,
)

@Serializable
data class TerminalMessage(
    val type: String,
    @SerialName("request_id") val requestId: String? = null,
    val data: String? = null,
    val cols: Int? = null,
    val rows: Int? = null,
    val code: Int? = null,
    val shell: String? = null,
    @SerialName("shell_id") val shellId: String? = null,
    @SerialName("default_shell") val defaultShell: String? = null,
    val shells: List<ShellProfile>? = null,
    @SerialName("can_manage_shells") val canManageShells: Boolean? = null,
    val cwd: String? = null,
    val error: String? = null,
    @SerialName("error_code") val errorCode: String? = null,
) {
    companion object {
        const val MIN_COLS = Wire.TERMINAL_MIN_COLS
        const val MIN_ROWS = Wire.TERMINAL_MIN_ROWS

        fun clampSize(cols: Int, rows: Int): Pair<Int, Int> {
            val clampedCols = when {
                cols <= 0 -> Wire.TERMINAL_DEFAULT_COLS
                cols < Wire.TERMINAL_MIN_COLS -> Wire.TERMINAL_MIN_COLS
                cols > Wire.TERMINAL_MAX_COLS -> Wire.TERMINAL_MAX_COLS
                else -> cols
            }
            val clampedRows = when {
                rows <= 0 -> Wire.TERMINAL_DEFAULT_ROWS
                rows < Wire.TERMINAL_MIN_ROWS -> Wire.TERMINAL_MIN_ROWS
                rows > Wire.TERMINAL_MAX_ROWS -> Wire.TERMINAL_MAX_ROWS
                else -> rows
            }
            return clampedCols to clampedRows
        }

        fun encodeData(raw: ByteArray): String =
            if (raw.isEmpty()) "" else Base64.getEncoder().encodeToString(raw)

        fun decodeData(encoded: String?): ByteArray {
            if (encoded.isNullOrEmpty()) return ByteArray(0)
            val approxDecoded = (encoded.length.toLong() * 3L) / 4L
            if (approxDecoded > Wire.TERMINAL_MAX_CHUNK + 4L) {
                throw IllegalArgumentException("terminal payload exceeds ${Wire.TERMINAL_MAX_CHUNK} bytes")
            }
            val raw = Base64.getDecoder().decode(encoded)
            if (raw.size > Wire.TERMINAL_MAX_CHUNK) {
                throw IllegalArgumentException("terminal payload exceeds maximum chunk size")
            }
            return raw
        }
    }
}

@Serializable
data class ClipboardFileMeta(
    val name: String = "",
    val size: Long = 0L,
    @SerialName("is_dir") val isDir: Boolean = false,
)

@Serializable
data class HostVideoStats(
    val encoder: String = "",
    val capture: String = "",
    val serialized: Boolean = false,
    @SerialName("target_fps") val targetFps: Int = 0,
    @SerialName("encode_fps") val encodeFps: Double = 0.0,
    @SerialName("capture_fps") val captureFps: Double = 0.0,
    @SerialName("repeat_fps") val repeatFps: Double = 0.0,
    @SerialName("empty_packets") val emptyPackets: Long = 0L,
    @SerialName("pipe_dropped") val pipeDropped: Long = 0L,
    @SerialName("encode_mean_ms") val encodeMeanMs: Double = 0.0,
    @SerialName("encode_p95_ms") val encodeP95Ms: Double = 0.0,
    @SerialName("capture_mean_ms") val captureMeanMs: Double = 0.0,
    @SerialName("bitrate_kbps") val bitrateKbps: Int = 0,
)

@Serializable
data class UIWindowInfo(
    val id: String = "",
    val title: String = "",
    val app: String = "",
    val pid: Int = 0,
    val x: Int = 0,
    val y: Int = 0,
    val width: Int = 0,
    val height: Int = 0,
    val focused: Boolean = false,
    val minimized: Boolean = false,
)

@Serializable
data class UITreeNode(
    val id: String = "",
    val role: String = "",
    val name: String = "",
    val value: String = "",
    val x: Int = 0,
    val y: Int = 0,
    val width: Int = 0,
    val height: Int = 0,
    @SerialName("center_x") val centerX: Int = 0,
    @SerialName("center_y") val centerY: Int = 0,
    val enabled: Boolean = false,
    val focused: Boolean = false,
    val depth: Int = 0,
)

@Serializable
data class OCRTextBlock(
    val text: String = "",
    val x: Int = 0,
    val y: Int = 0,
    val width: Int = 0,
    val height: Int = 0,
    @SerialName("center_x") val centerX: Int = 0,
    @SerialName("center_y") val centerY: Int = 0,
    val confidence: Double = 0.0,
)

@Serializable
data class UIActionResult(
    val ok: Boolean = false,
    @SerialName("node_id") val nodeId: String = "",
    val action: String = "",
    val role: String = "",
    val name: String = "",
    val value: String = "",
    val background: Boolean = false,
    val message: String = "",
)

@Serializable
data class MobileDeviceInfo(
    val serial: String = "",
    val state: String = "",
    val model: String = "",
    val product: String = "",
    val device: String = "",
    val transport: String = "",
)

@Serializable
data class ControlMessage(
    val type: String,
    val monitors: List<MonitorInfo>? = null,
    @SerialName("monitor_id") val monitorId: Int? = null,
    val enabled: Boolean? = null,
    val locked: Boolean? = null,
    val video: VideoSettings? = null,
    @SerialName("video_caps") val videoCaps: VideoCodecCapabilities? = null,
    @SerialName("host_video_stats") val hostVideoStats: HostVideoStats? = null,
    val transport: String? = null,
    val codec: String? = null,
    val codecs: List<String>? = null,
    val message: String? = null,
    val code: String? = null,
    val permissions: Permissions? = null,
    val action: String? = null,
    @SerialName("system_actions") val systemActions: List<String>? = null,
    @SerialName("file_id") val fileId: String? = null,
    @SerialName("file_name") val fileName: String? = null,
    @SerialName("file_path") val filePath: String? = null,
    @SerialName("file_done") val fileDone: Boolean? = null,
    val sent: Long? = null,
    val total: Long? = null,
    @SerialName("file_count") val fileCount: Int? = null,
    @SerialName("clipboard_offer_id") val clipboardOfferId: String? = null,
    @SerialName("clipboard_batch_id") val clipboardBatchId: String? = null,
    @SerialName("clipboard_hash") val clipboardHash: String? = null,
    @SerialName("clipboard_files") val clipboardFiles: List<ClipboardFileMeta>? = null,
    val cursor: String? = null,
    @SerialName("request_id") val requestId: String? = null,
    @SerialName("max_width") val maxWidth: Int? = null,
    val quality: Int? = null,
    val width: Int? = null,
    val height: Int? = null,
    @SerialName("mime_type") val mimeType: String? = null,
    @SerialName("chunk_idx") val chunkIdx: Int? = null,
    @SerialName("chunk_cnt") val chunkCnt: Int? = null,
    val data: String? = null,
    @SerialName("crop_x") val cropX: Int? = null,
    @SerialName("crop_y") val cropY: Int? = null,
    @SerialName("crop_w") val cropW: Int? = null,
    @SerialName("crop_h") val cropH: Int? = null,
    @SerialName("draw_cursor") val drawCursor: Boolean? = null,
    @SerialName("diff_only") val diffOnly: Boolean? = null,
    val changed: Boolean? = null,
    @SerialName("change_ratio") val changeRatio: Double? = null,
    @SerialName("window_id") val windowId: String? = null,
    @SerialName("window_query") val windowQuery: String? = null,
    @SerialName("node_id") val nodeId: String? = null,
    @SerialName("ui_action") val uiAction: String? = null,
    @SerialName("ui_value") val uiValue: String? = null,
    @SerialName("ui_action_result") val uiActionResult: UIActionResult? = null,
    @SerialName("max_depth") val maxDepth: Int? = null,
    @SerialName("max_nodes") val maxNodes: Int? = null,
    @SerialName("interactive_only") val interactiveOnly: Boolean? = null,
    @SerialName("ui_windows") val uiWindows: List<UIWindowInfo>? = null,
    @SerialName("ui_nodes") val uiNodes: List<UITreeNode>? = null,
    @SerialName("ocr_language") val ocrLanguage: String? = null,
    @SerialName("ocr_blocks") val ocrBlocks: List<OCRTextBlock>? = null,
    @SerialName("mobile_serial") val mobileSerial: String? = null,
    @SerialName("mobile_devices") val mobileDevices: List<MobileDeviceInfo>? = null,
    @SerialName("mobile_payload") val mobilePayload: String? = null,
)

@Serializable
data class InputEvent(
    val type: String,
    val action: String? = null,
    val x: Double? = null,
    val y: Double? = null,
    val button: String? = null,
    val key: String? = null,
    val code: Long? = null,
    val text: String? = null,
    val delta: Int? = null,
    @SerialName("delta_x") val deltaX: Int? = null,
    val seq: Long? = null,
)

fun protocolEnvelope(
    type: String,
    sessionId: String? = null,
    deviceId: String? = null,
    targetDeviceId: String? = null,
    payload: JsonElement? = null,
): Envelope = Envelope(
    type = type,
    sessionId = sessionId,
    deviceId = deviceId,
    targetDeviceId = targetDeviceId,
    payload = payload,
)

inline fun <reified T> payloadOf(value: T): JsonElement = Wire.json.encodeToJsonElement(value)

fun Envelope.payloadObject(): JsonObject? = payload as? JsonObject
