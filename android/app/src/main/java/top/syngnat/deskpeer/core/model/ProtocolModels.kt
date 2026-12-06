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

    fun normalize(value: String?): String = when {
        value?.trim().equals(AGENT, ignoreCase = true) -> AGENT
        value?.trim().equals(SHELL, ignoreCase = true) -> SHELL
        value?.trim().equals(FILES, ignoreCase = true) -> FILES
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
    const val CAPABILITY_AGENT_CLI = "agent_cli"
    const val CAPABILITY_SHELL = "shell"
    const val CAPABILITY_FILES = "files"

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

    const val CONTROL_TERMINAL_MODE = "terminal.mode"
    const val CONTROL_AGENT_MODE = "agent.mode"
    const val CONTROL_FILES_MODE = "files.mode"
    const val CONTROL_FILE_PROGRESS = "file.progress"
    const val ERROR_CODE_AGENT_CLI = "agent_cli_failed"
    const val ERROR_CODE_FILE_TRANSFER = "file_transfer_failed"

    const val AGENT_MAX_MESSAGE_BYTES = 58 * 1024
    const val AGENT_MAX_PTY_CHUNK = 42 * 1024
    const val AGENT_MAX_EVENT_TEXT_BYTES = 40 * 1024

    const val AGENT_MSG_CATALOG = "catalog"
    const val AGENT_MSG_ADD_ROOT = "add_root"
    const val AGENT_MSG_LIST_DIRS = "list_dirs"
    const val AGENT_MSG_DIRS = "dirs"
    const val AGENT_MSG_RUN = "run"
    const val AGENT_MSG_CANCEL = "cancel"
    const val AGENT_MSG_EVENT = "event"
    const val AGENT_MSG_HISTORY_LIST = "history_list"
    const val AGENT_MSG_HISTORY = "history"
    const val AGENT_MSG_PTY_OPEN = "pty_open"
    const val AGENT_MSG_PTY_READY = "pty_ready"
    const val AGENT_MSG_PTY_INPUT = "pty_input"
    const val AGENT_MSG_PTY_OUTPUT = "pty_output"
    const val AGENT_MSG_PTY_RESIZE = "pty_resize"
    const val AGENT_MSG_PTY_CLOSE = "pty_close"
    const val AGENT_MSG_PTY_EXIT = "pty_exit"
    const val AGENT_MSG_ERROR = "error"

    const val AGENT_EVENT_SESSION_INIT = "session_init"
    const val AGENT_EVENT_THINKING_DELTA = "thinking_delta"
    const val AGENT_EVENT_TEXT_DELTA = "text_delta"
    const val AGENT_EVENT_TOOL_START = "tool_start"
    const val AGENT_EVENT_TOOL_UPDATE = "tool_update"
    const val AGENT_EVENT_TOOL_END = "tool_end"
    const val AGENT_EVENT_STATUS = "status"
    const val AGENT_EVENT_TURN_DONE = "turn_done"
    const val AGENT_EVENT_ERROR = "error"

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
    @SerialName("last_ip") val lastIp: String = "",
    @SerialName("preferred_codec") val preferredCodec: String = "auto",
    val tags: String = "",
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

    val isRemoteControllable: Boolean
        get() = !role.trim().equals("controller", ignoreCase = true) && !isMobilePlatform
}

@Serializable
data class AccountPreferences(
    @SerialName("theme_preset") val themePreset: String = "12t",
    @SerialName("color_mode") val colorMode: String = "dark",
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
    @SerialName("color_mode") val colorMode: String = "dark",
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
    val capabilities: List<String>,
)

@Serializable
data class SessionRequestPayload(
    val mode: String,
    @SerialName("session_kind") val sessionKind: String? = null,
    val unattended: String? = null,
    val capabilities: List<String>,
    @SerialName("video_codecs") val videoCodecs: List<String>? = null,
    @SerialName("video_codec") val videoCodec: String? = null,
    val transport: String? = null,
    @SerialName("turn_host") val turnHost: String? = null,
    @SerialName("nat_type") val natType: String? = null,
    @SerialName("nat_port_step") val natPortStep: Int? = null,
    @SerialName("requested_permissions") val requestedPermissions: Permissions? = null,
    @SerialName("controller_name") val controllerName: String? = null,
    @SerialName("controller_os") val controllerOs: String? = null,
)

@Serializable
data class SessionAcceptPayload(
    val accepted: Boolean,
    val reason: String? = null,
    val headless: Boolean = false,
    @SerialName("session_kind") val sessionKind: String? = null,
    @SerialName("video_codecs") val videoCodecs: List<String>? = null,
    @SerialName("video_codec") val videoCodec: String? = null,
    @SerialName("nat_type") val natType: String? = null,
    @SerialName("nat_port_step") val natPortStep: Int? = null,
) {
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
    }
}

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
    val modes: List<String> = emptyList(),
    @SerialName("default_mode") val defaultMode: String = "",
) {
    val isSelectable: Boolean
        get() = available && !disabled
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
    val catalog: AgentCatalog? = null,
    val dirs: List<AgentDirEntry>? = null,
    val event: AgentStreamEvent? = null,
    val sessions: List<AgentHistoryItem>? = null,
    val data: String? = null,
    val cols: Int? = null,
    val rows: Int? = null,
    @SerialName("exit_code") val exitCode: Int? = null,
    val error: String? = null,
    @SerialName("error_code") val errorCode: String? = null,
    @SerialName("refresh") val refresh: Boolean? = null,
) {
    companion object {
        fun encodePtyData(raw: ByteArray): String =
            if (raw.isEmpty()) "" else Base64.getEncoder().encodeToString(raw)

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
data class ControlMessage(
    val type: String,
    val monitors: List<MonitorInfo>? = null,
    @SerialName("monitor_id") val monitorId: Int? = null,
    val enabled: Boolean? = null,
    val video: VideoSettings? = null,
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
