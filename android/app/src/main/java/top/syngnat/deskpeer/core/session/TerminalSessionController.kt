package top.syngnat.deskpeer.core.session

import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.flow.updateAndGet
import kotlinx.serialization.decodeFromString
import top.syngnat.deskpeer.core.model.ShellProfile
import top.syngnat.deskpeer.core.model.TerminalMessage
import top.syngnat.deskpeer.core.model.Wire
import kotlin.math.min

internal data class TerminalSessionState(
    val lines: List<String> = emptyList(),
    val shell: String = "",
    val shellId: String = "",
    val defaultShell: String = "",
    val shells: List<ShellProfile> = emptyList(),
    val canManageShells: Boolean = false,
    val requestId: String = "",
    val title: String = "",
    val ready: Boolean = false,
    val exited: Boolean = false,
    val exitCode: Int? = null,
    val error: String? = null,
    val appCursorKeys: Boolean = false,
)

/**
 * Only an active PTY (`ready` or non-empty terminal output) may promote a desktop session into
 * legacy headless terminal mode. Passive metadata pushes such as `shells` on `Wire.CHANNEL_TERMINAL`
 * must never hijack an active Remote Desktop session into Shell/CLI mode.
 */
internal fun shouldPromoteDesktopToHeadlessOnTerminalState(
    shellMode: Boolean,
    agentMode: Boolean,
    filesMode: Boolean,
    state: TerminalSessionState,
): Boolean = !shellMode && !agentMode && !filesMode && (state.ready || state.lines.isNotEmpty())

/**
 * Pure JVM state controller for Remote Shell (`session_kind="shell"`) and headless terminal
 * sessions over the `"terminal"` DataChannel. Tracks active `request_id` generations (L-054)
 * to drop stale `output`/`exit`/`ready` frames across shell switches and restarts, supports
 * multi-shell discovery/switching and owner-only `set_default`, and throttles VT snapshots.
 */
internal class TerminalSessionController(
    private val isClosed: () -> Boolean,
    private val isChannelOpen: () -> Boolean = { !isClosed() },
    private val sendRaw: (ByteArray) -> Boolean,
    private val postDelayedMain: (Long, () -> Unit) -> Unit,
    initialShellId: String? = null,
    initialCwd: String? = null,
    private val genericErrorMessage: () -> String = { "Remote terminal error." },
    private val resolveErrorCode: (String?) -> String? = { null },
    private val onStateChanged: (TerminalSessionState) -> Unit = {},
) {
    private val lock = Any()
    private val initialTrimmedShellId = initialShellId?.trim().orEmpty()
    private val initialTrimmedCwd = initialCwd?.trim().orEmpty()
    private val stateFlow = MutableStateFlow(
        TerminalSessionState(shellId = initialTrimmedShellId),
    )
    val state: StateFlow<TerminalSessionState> = stateFlow

    private val screen = TerminalScreen(initialCols = 80, initialRows = 28)
    private var cols = 80
    private var rows = 28
    private var openedCols = 80
    private var openedRows = 28
    private var openSent = false
    private var ready = false
    private var awaitingReady = false
    private var selectedShellId: String = initialTrimmedShellId
    private var activeRequestId: String? = null
    private var pendingSetDefaultRequestId: String? = null
    private var generation = 0L
    private var publishScheduledGen = -1L

    fun exportShellId(): String? = synchronized(lock) {
        selectedShellId.takeIf { it.isNotBlank() }
    }

    fun setShellHint(shellHint: String?) {
        val trimmed = shellHint?.trim().orEmpty()
        if (trimmed.isEmpty()) return
        publishState {
            if (it.shell.isEmpty()) it.copy(shell = trimmed) else it
        }
    }

    fun onChannelOpen() {
        if (isClosed() || !isChannelOpen()) return
        val params = synchronized(lock) {
            if (openSent) return
            openSent = true
            ready = false
            awaitingReady = false
            val reqId = Wire.newId()
            activeRequestId = reqId
            openedCols = cols
            openedRows = rows
            generation++
            publishScheduledGen = -1L
            OpenRequestParams(reqId = reqId, cols = cols, rows = rows, shellId = selectedShellId, gen = generation)
        }
        publishState {
            it.copy(
                requestId = params.reqId,
                exited = false,
                exitCode = null,
                error = null,
            )
        }
        val sent = sendMessage(
            TerminalMessage(
                type = Wire.TERMINAL_MSG_OPEN,
                requestId = params.reqId,
                cols = params.cols,
                rows = params.rows,
                shellId = params.shellId.ifBlank { null },
                cwd = initialTrimmedCwd.ifBlank { null },
            ),
        )
        if (!sent) {
            synchronized(lock) {
                if (generation == params.gen) {
                    openSent = false
                    ready = false
                    awaitingReady = false
                    activeRequestId = null
                    generation++
                    publishScheduledGen = -1L
                }
            }
        }
    }

    fun onChannelClosed() {
        synchronized(lock) {
            openSent = false
            ready = false
            awaitingReady = false
            activeRequestId = null
            pendingSetDefaultRequestId = null
            generation++
            publishScheduledGen = -1L
        }
        publishState { it.copy(ready = false, appCursorKeys = false) }
    }

    fun handleRawMessage(raw: String) {
        if (isClosed()) return
        val msg = runCatching {
            Wire.json.decodeFromString<TerminalMessage>(raw)
        }.getOrNull() ?: return

        when (msg.type.trim().lowercase()) {
            Wire.TERMINAL_MSG_SHELLS -> handleShellsMessage(msg)
            Wire.TERMINAL_MSG_READY -> handleReadyMessage(msg)
            Wire.TERMINAL_MSG_OUTPUT -> handleOutputMessage(msg)
            Wire.TERMINAL_MSG_EXIT -> handleExitMessage(msg)
            Wire.TERMINAL_MSG_ERROR -> handleErrorMessage(msg)
        }
    }

    fun sendText(text: String): Boolean {
        if (text.isEmpty()) return false
        return sendBytes(text.toByteArray(Charsets.UTF_8))
    }

    fun sendBytes(bytes: ByteArray): Boolean {
        if (isClosed() || bytes.isEmpty() || !isChannelOpen()) return false
        val (isReady, reqId) = synchronized(lock) {
            (ready && !awaitingReady) to activeRequestId
        }
        if (!isReady) return false
        var offset = 0
        val maxStep = min(16 * 1024, Wire.TERMINAL_MAX_CHUNK)
        while (offset < bytes.size) {
            val end = min(bytes.size, offset + maxStep)
            val slice = bytes.copyOfRange(offset, end)
            val sent = sendMessage(
                TerminalMessage(
                    type = Wire.TERMINAL_MSG_INPUT,
                    requestId = reqId,
                    data = TerminalMessage.encodeData(slice),
                ),
            )
            if (!sent) return false
            offset = end
        }
        return true
    }

    fun resize(newCols: Int, newRows: Int) {
        val (clampedCols, clampedRows) = TerminalMessage.clampSize(newCols, newRows)
        val (changed, shouldSend, reqId) = synchronized(lock) {
            val dimsChanged = cols != clampedCols || rows != clampedRows
            if (dimsChanged) {
                cols = clampedCols
                rows = clampedRows
            }
            Triple(dimsChanged, openSent && !awaitingReady, activeRequestId)
        }
        if (!changed) return
        screen.resize(clampedCols, clampedRows)
        val snap = screen.snapshot()
        publishState { it.copy(lines = snap.lines, title = snap.title, appCursorKeys = snap.appCursorKeys) }
        if (shouldSend && isChannelOpen()) {
            sendMessage(
                TerminalMessage(
                    type = Wire.TERMINAL_MSG_RESIZE,
                    requestId = reqId,
                    cols = clampedCols,
                    rows = clampedRows,
                ),
            )
        }
    }

    fun clear() {
        screen.clear()
        val snap = screen.snapshot()
        publishState { it.copy(lines = snap.lines, title = snap.title, appCursorKeys = snap.appCursorKeys) }
    }

    fun restart(): Boolean {
        val currentShellId = synchronized(lock) { selectedShellId }
        return switchShell(currentShellId)
    }

    fun switchShell(shellId: String): Boolean {
        if (isClosed()) return false
        val trimmed = shellId.trim()
        screen.reset()
        val params = synchronized(lock) {
            selectedShellId = trimmed
            val reqId = Wire.newId()
            activeRequestId = reqId
            openSent = true
            ready = false
            awaitingReady = true
            openedCols = cols
            openedRows = rows
            generation++
            publishScheduledGen = -1L
            OpenRequestParams(reqId = reqId, cols = cols, rows = rows, shellId = trimmed, gen = generation)
        }
        publishState { cur ->
            val matchedName = cur.shells.firstOrNull { it.id == trimmed }?.name?.takeIf { it.isNotBlank() }
            cur.copy(
                lines = emptyList(),
                title = "",
                ready = false,
                exited = false,
                exitCode = null,
                error = null,
                appCursorKeys = false,
                requestId = params.reqId,
                shellId = trimmed,
                shell = matchedName ?: trimmed.ifBlank { cur.shell },
            )
        }
        if (!isChannelOpen()) {
            synchronized(lock) {
                if (generation == params.gen) {
                    openSent = false
                    awaitingReady = false
                }
            }
            return false
        }
        val sent = sendMessage(
            TerminalMessage(
                type = Wire.TERMINAL_MSG_OPEN,
                requestId = params.reqId,
                cols = params.cols,
                rows = params.rows,
                shellId = trimmed.ifBlank { null },
                cwd = initialTrimmedCwd.ifBlank { null },
            ),
        )
        if (!sent) {
            synchronized(lock) {
                if (generation == params.gen) {
                    openSent = false
                    awaitingReady = false
                }
            }
        }
        return sent
    }

    fun setDefaultShell(shellId: String): Boolean {
        if (isClosed() || !isChannelOpen()) return false
        val trimmed = shellId.trim()
        if (trimmed.isEmpty() || !stateFlow.value.canManageShells) return false
        val reqId = Wire.newId()
        synchronized(lock) {
            pendingSetDefaultRequestId = reqId
        }
        val sent = sendMessage(
            TerminalMessage(
                type = Wire.TERMINAL_MSG_SET_DEFAULT,
                requestId = reqId,
                shellId = trimmed,
            ),
        )
        if (!sent) {
            synchronized(lock) {
                if (pendingSetDefaultRequestId == reqId) {
                    pendingSetDefaultRequestId = null
                }
            }
        }
        return sent
    }

    fun buildCloseFrameIfOpen(): ByteArray? {
        val reqId = synchronized(lock) {
            val wasOpen = openSent
            val req = activeRequestId
            openSent = false
            ready = false
            awaitingReady = false
            activeRequestId = null
            generation++
            publishScheduledGen = -1L
            if (wasOpen) req else return null
        }
        val encoded = Wire.json.encodeToString(
            TerminalMessage.serializer(),
            TerminalMessage(type = Wire.TERMINAL_MSG_CLOSE, requestId = reqId),
        )
        return encoded.toByteArray(Charsets.UTF_8)
    }

    private fun handleShellsMessage(msg: TerminalMessage) {
        val incomingReq = msg.requestId?.takeIf { it.isNotBlank() }
        val clearedError = synchronized(lock) {
            if (incomingReq != null && incomingReq == pendingSetDefaultRequestId) {
                pendingSetDefaultRequestId = null
                true
            } else {
                false
            }
        }
        publishState { cur ->
            val incomingShells = msg.shells
            val incomingDefault = msg.defaultShell?.trim()?.takeIf { it.isNotEmpty() }
                ?: incomingShells?.firstOrNull { it.isDefault }?.id?.takeIf { it.isNotBlank() }
                ?: cur.defaultShell
            val nextShells = when {
                incomingShells != null -> normalizeShellDefaults(incomingShells, incomingDefault)
                incomingDefault.isNotEmpty() -> normalizeShellDefaults(cur.shells, incomingDefault)
                else -> cur.shells
            }
            cur.copy(
                shells = nextShells,
                defaultShell = incomingDefault,
                canManageShells = msg.canManageShells ?: cur.canManageShells,
                error = if (clearedError) null else cur.error,
            )
        }
    }

    private fun handleReadyMessage(msg: TerminalMessage) {
        val deferredResize: Pair<Int, Int>?
        val activeReq: String?
        synchronized(lock) {
            val incomingReq = msg.requestId?.takeIf { it.isNotBlank() }
            if (incomingReq != null && activeRequestId != null && incomingReq != activeRequestId) {
                return
            }
            openSent = true
            ready = true
            awaitingReady = false
            msg.shellId?.trim()?.takeIf { it.isNotEmpty() }?.let { selectedShellId = it }
            activeReq = activeRequestId
            val readyCols = msg.cols?.takeIf { it > 0 } ?: openedCols
            val readyRows = msg.rows?.takeIf { it > 0 } ?: openedRows
            deferredResize = if (cols != readyCols || rows != readyRows) {
                cols to rows
            } else {
                null
            }
        }
        publishState { cur ->
            val incomingShell = msg.shell?.trim()?.takeIf { it.isNotEmpty() }
            val incomingShellId = msg.shellId?.trim()?.takeIf { it.isNotEmpty() }
            val incomingShells = msg.shells
            val incomingDefault = msg.defaultShell?.trim()?.takeIf { it.isNotEmpty() }
                ?: incomingShells?.firstOrNull { it.isDefault }?.id?.takeIf { it.isNotBlank() }
                ?: cur.defaultShell
            val nextShells = when {
                incomingShells != null -> normalizeShellDefaults(incomingShells, incomingDefault)
                incomingDefault.isNotEmpty() -> normalizeShellDefaults(cur.shells, incomingDefault)
                else -> cur.shells
            }
            cur.copy(
                ready = true,
                exited = false,
                exitCode = null,
                error = null,
                shell = incomingShell ?: cur.shell,
                shellId = incomingShellId ?: cur.shellId,
                defaultShell = incomingDefault,
                shells = nextShells,
                canManageShells = msg.canManageShells ?: cur.canManageShells,
            )
        }
        if (deferredResize != null && isChannelOpen()) {
            sendMessage(
                TerminalMessage(
                    type = Wire.TERMINAL_MSG_RESIZE,
                    requestId = activeReq,
                    cols = deferredResize.first,
                    rows = deferredResize.second,
                ),
            )
        }
    }

    private fun handleOutputMessage(msg: TerminalMessage) {
        val bytes = runCatching { TerminalMessage.decodeData(msg.data) }.getOrNull() ?: return
        if (bytes.isEmpty()) return
        val gen = synchronized(lock) {
            val incomingReq = msg.requestId?.takeIf { it.isNotBlank() }
            if (incomingReq != null && activeRequestId != null && incomingReq != activeRequestId) {
                return
            }
            if (awaitingReady && incomingReq == null) {
                return
            }
            generation
        }
        screen.write(bytes)
        scheduleSnapshotPublish(gen)
    }

    private fun handleExitMessage(msg: TerminalMessage) {
        synchronized(lock) {
            val incomingReq = msg.requestId?.takeIf { it.isNotBlank() }
            if (incomingReq != null && activeRequestId != null && incomingReq != activeRequestId) {
                return
            }
            if (awaitingReady && incomingReq == null) {
                return
            }
            openSent = false
            ready = false
            awaitingReady = false
            generation++
            publishScheduledGen = -1L
        }
        val code = msg.code ?: 0
        screen.write("\r\n[process exited with code $code]\r\n".toByteArray(Charsets.UTF_8))
        val snap = screen.snapshot()
        publishState {
            it.copy(
                lines = snap.lines,
                title = snap.title,
                ready = false,
                exited = true,
                exitCode = code,
                appCursorKeys = false,
            )
        }
    }

    private fun handleErrorMessage(msg: TerminalMessage) {
        val matchesActiveOpen: Boolean
        synchronized(lock) {
            val incomingReq = msg.requestId?.takeIf { it.isNotBlank() }
            val matchesSetDefault = incomingReq != null && incomingReq == pendingSetDefaultRequestId
            val matchesOpen = incomingReq != null && incomingReq == activeRequestId
            if (incomingReq != null && !matchesOpen && !matchesSetDefault && activeRequestId != null) {
                return
            }
            if (matchesSetDefault) {
                pendingSetDefaultRequestId = null
            }
            matchesActiveOpen = matchesOpen || (incomingReq == null && (awaitingReady || (openSent && !ready)))
            if (matchesActiveOpen) {
                openSent = false
                ready = false
                awaitingReady = false
                generation++
                publishScheduledGen = -1L
            }
        }
        val errText = resolveErrorCode(msg.errorCode)?.takeIf { it.isNotBlank() }
            ?: msg.error?.trim()?.takeIf { it.isNotEmpty() }
            ?: genericErrorMessage()
        publishState {
            it.copy(
                ready = if (matchesActiveOpen) false else it.ready,
                error = errText,
            )
        }
    }

    private fun scheduleSnapshotPublish(gen: Long) {
        val shouldSchedule = synchronized(lock) {
            if (generation != gen || publishScheduledGen == gen) {
                false
            } else {
                publishScheduledGen = gen
                true
            }
        }
        if (!shouldSchedule) return
        postDelayedMain(33L) {
            val stillCurrent = synchronized(lock) {
                if (publishScheduledGen == gen) {
                    publishScheduledGen = -1L
                }
                generation == gen
            }
            if (!stillCurrent || isClosed()) return@postDelayedMain
            val snap = screen.snapshot()
            publishState {
                it.copy(
                    ready = !it.exited,
                    lines = snap.lines,
                    title = snap.title,
                    appCursorKeys = snap.appCursorKeys,
                )
            }
        }
    }

    private fun sendMessage(msg: TerminalMessage): Boolean {
        if (isClosed() || !isChannelOpen()) return false
        val encoded = Wire.json.encodeToString(TerminalMessage.serializer(), msg)
        return sendRaw(encoded.toByteArray(Charsets.UTF_8))
    }

    private inline fun publishState(transform: (TerminalSessionState) -> TerminalSessionState) {
        val next = stateFlow.updateAndGet(transform)
        onStateChanged(next)
    }

    private fun normalizeShellDefaults(
        profiles: List<ShellProfile>,
        defaultId: String,
    ): List<ShellProfile> {
        if (defaultId.isEmpty() || profiles.isEmpty()) return profiles
        return profiles.map { p -> p.copy(isDefault = p.id == defaultId) }
    }

    private data class OpenRequestParams(
        val reqId: String,
        val cols: Int,
        val rows: Int,
        val shellId: String,
        val gen: Long,
    )
}
