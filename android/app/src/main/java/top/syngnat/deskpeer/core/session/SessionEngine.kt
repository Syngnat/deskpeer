package top.syngnat.deskpeer.core.session

import android.content.Context
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.util.Log
import top.syngnat.deskpeer.R
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.decodeFromString
import kotlinx.serialization.encodeToString
import org.webrtc.DataChannel
import org.webrtc.EglBase
import org.webrtc.IceCandidate
import org.webrtc.LowLatencyDefaultVideoDecoderFactory
import org.webrtc.LowLatencyHardwareOnlyVideoDecoderFactory
import org.webrtc.MediaConstraints
import org.webrtc.MediaStream
import org.webrtc.MediaStreamTrack
import org.webrtc.PeerConnection
import org.webrtc.PeerConnectionFactory
import org.webrtc.RTCStatsCollectorCallback
import org.webrtc.RTCStatsReport
import org.webrtc.RtpReceiver
import org.webrtc.RtpCapabilities
import org.webrtc.RtpTransceiver
import org.webrtc.SdpObserver
import org.webrtc.SessionDescription
import org.webrtc.SoftwareVideoDecoderFactory
import org.webrtc.SoftwareVideoEncoderFactory
import org.webrtc.VideoFrame
import org.webrtc.VideoSink
import org.webrtc.VideoTrack
import top.syngnat.deskpeer.ui.components.TextureViewRenderer
import top.syngnat.deskpeer.core.model.AgentHistoryItem
import top.syngnat.deskpeer.core.model.ClientHelloPayload
import top.syngnat.deskpeer.core.model.ControlMessage
import top.syngnat.deskpeer.core.model.Device
import top.syngnat.deskpeer.core.model.Envelope
import top.syngnat.deskpeer.core.model.ErrorPayload
import top.syngnat.deskpeer.core.model.FileTransferWire
import top.syngnat.deskpeer.core.model.IceCredentials
import top.syngnat.deskpeer.core.model.IcePayload
import top.syngnat.deskpeer.core.model.InputEvent
import top.syngnat.deskpeer.core.model.MonitorInfo
import top.syngnat.deskpeer.core.model.Permissions
import top.syngnat.deskpeer.core.model.SessionAcceptPayload
import top.syngnat.deskpeer.core.model.SessionEndPayload
import top.syngnat.deskpeer.core.model.SessionKind
import top.syngnat.deskpeer.core.model.SessionRequestPayload
import top.syngnat.deskpeer.core.model.ShellProfile
import top.syngnat.deskpeer.core.model.SignalPayload
import top.syngnat.deskpeer.core.model.TerminalMessage
import top.syngnat.deskpeer.core.model.TurnNodeInfo
import top.syngnat.deskpeer.core.model.VideoSettings
import top.syngnat.deskpeer.core.model.Wire
import top.syngnat.deskpeer.core.model.payloadOf
import top.syngnat.deskpeer.core.model.protocolEnvelope
import top.syngnat.deskpeer.core.net.ApiClient
import top.syngnat.deskpeer.core.net.NatProbe
import top.syngnat.deskpeer.core.net.NatProbeResult
import top.syngnat.deskpeer.core.net.SignalEvent
import top.syngnat.deskpeer.core.net.SignalSocket
import top.syngnat.deskpeer.core.security.IdentityManager
import java.nio.ByteBuffer
import java.util.concurrent.Executors
import java.util.concurrent.RejectedExecutionException
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicLong
import kotlin.math.max
import kotlin.math.min
import kotlin.math.roundToInt

enum class SessionPhase { CONNECTING, WAITING_APPROVAL, NEGOTIATING, CONNECTED, ENDED, ERROR }
enum class ResolutionPreset { P720, P1080, P1440, P2160, NATIVE }

data class SessionQuality(
    val fps: Int = 60,
    val resolution: ResolutionPreset = ResolutionPreset.NATIVE,
    val codec: VideoCodec = VideoCodec.AUTO,
    val maxBitrateMbps: Int = 0,
    val encoderSpeed: EncoderSpeed = EncoderSpeed.AUTO,
)

fun normalizeSessionBitrateCapMbps(mbps: Int): Int =
    if (mbps <= 0) 0 else mbps.coerceIn(4, 100)

data class SessionUiState(
    val targetName: String = "",
    val targetPlatform: String = "unknown",
    val phase: SessionPhase = SessionPhase.CONNECTING,
    val statusDetail: String = "",
    val warning: String? = null,
    val error: String? = null,
    val canRetryWithTurn: Boolean = false,
    val canAutoRetryP2P: Boolean = false,
    val permissions: Permissions = Permissions(screen = true, mouse = true, keyboard = true),
    val monitors: List<MonitorInfo> = emptyList(),
    val selectedMonitor: Int? = null,
    val videoCodec: VideoCodec = VideoCodec.AUTO,
    val negotiatedVideoCodecs: List<VideoCodec> = emptyList(),
    val remoteHardwareEncoders: List<VideoCodec> = emptyList(),
    val transport: String? = null,
    val fps: Int? = null,
    val frameWidth: Int? = null,
    val frameHeight: Int? = null,
    val videoFrameSeen: Boolean = false,
    /** Remote cursor shape pushed by the host; `"text"` means an editable field. */
    val remoteCursorShape: String = "",
    /** Monotonic pulse incremented whenever the host confirms an editable text field gained focus after a click. */
    val remoteTextInputFocusSeq: Long = 0L,
    val remoteScreenLocked: Boolean = false,
    val remoteSecureDesktopBlocked: Boolean = false,
    val packetsReceived: Long? = null,
    val framesReceived: Long? = null,
    val framesDecoded: Long? = null,
    val framesDropped: Long? = null,
    val decoderImplementation: String? = null,
    val rttMs: Int? = null,
    val pathLabel: String = "",
    val quality: SessionQuality = SessionQuality(),
    val activeEncoderSpeed: EncoderSpeed? = null,
    val activeTurnHost: String = "",
    val activeTurnMaxKbps: Int = 0,
    val relayBitrateCapMbps: Int = 0,
    val controlReady: Boolean = false,
    val inputReady: Boolean = false,
    val supportedSystemActions: Set<String> = emptySet(),
    val headlessMode: Boolean = false,
    val agentMode: Boolean = false,
    val shellMode: Boolean = false,
    val filesMode: Boolean = false,
    val everConnected: Boolean = false,
    val remoteExplicitlyEnded: Boolean = false,
    val reconnectingAgent: Boolean = false,
    val terminalLines: List<String> = emptyList(),
    val terminalShell: String = "",
    val terminalRequestId: String = "",
    val terminalShellId: String = "",
    val terminalDefaultShell: String = "",
    val terminalShells: List<ShellProfile> = emptyList(),
    val canManageShells: Boolean = false,
    val terminalTitle: String = "",
    val terminalReady: Boolean = false,
    val terminalExited: Boolean = false,
    val terminalExitCode: Int? = null,
    val terminalError: String? = null,
    val terminalAppCursorKeys: Boolean = false,
)

data class SessionChromeState(
    val targetName: String,
    val phase: SessionPhase,
    val statusDetail: String,
    val warning: String?,
    val error: String?,
    val canRetryWithTurn: Boolean,
    val permissions: Permissions,
    val monitors: List<MonitorInfo>,
    val selectedMonitor: Int?,
    val videoCodec: VideoCodec,
    val negotiatedVideoCodecs: List<VideoCodec>,
    val frameWidth: Int?,
    val frameHeight: Int?,
    val videoFrameSeen: Boolean,
    val quality: SessionQuality,
    /** Remote host cursor shape (`text` when the pointer is over an input field). */
    val remoteCursorShape: String = "",
    /** Monotonic pulse incremented when the host reports focused editable text input after a click. */
    val remoteTextInputFocusSeq: Long = 0L,
    val remoteScreenLocked: Boolean = false,
    val remoteSecureDesktopBlocked: Boolean = false,
    val headlessMode: Boolean = false,
    val agentMode: Boolean = false,
    val shellMode: Boolean = false,
    val filesMode: Boolean = false,
    val reconnectingAgent: Boolean = false,
)

fun SessionUiState.toChromeState() = SessionChromeState(
    targetName = targetName,
    phase = phase,
    statusDetail = statusDetail,
    warning = warning,
    error = error,
    canRetryWithTurn = canRetryWithTurn,
    permissions = permissions,
    monitors = monitors,
    selectedMonitor = selectedMonitor,
    videoCodec = videoCodec,
    negotiatedVideoCodecs = negotiatedVideoCodecs,
    frameWidth = frameWidth,
    frameHeight = frameHeight,
    videoFrameSeen = videoFrameSeen,
    quality = quality,
    remoteCursorShape = remoteCursorShape,
    remoteTextInputFocusSeq = remoteTextInputFocusSeq,
    remoteScreenLocked = remoteScreenLocked,
    remoteSecureDesktopBlocked = remoteSecureDesktopBlocked,
    headlessMode = headlessMode,
    agentMode = agentMode,
    shellMode = shellMode,
    filesMode = filesMode,
    reconnectingAgent = reconnectingAgent,
)

class SessionEngine(
    context: Context,
    private val api: ApiClient,
    private val identityManager: IdentityManager,
    private val target: Device,
    private val controllerName: String,
    private val pin: String?,
    private val guest: Boolean,
    private val forceTurn: Boolean = false,
    private val decoderMode: DecoderMode = DecoderMode.HARDWARE,
    private val requestedPermissions: Permissions? = null,
    private val sessionKind: String = SessionKind.DESKTOP,
    private val preferredCodec: VideoCodec = VideoCodec.HEVC,
    private val maxBitrateKbps: Int = 0,
    private val initialEncoderSpeed: EncoderSpeed = EncoderSpeed.AUTO,
    private val initialStatusDetail: String? = null,
    private val forceNatRefresh: Boolean = false,
    private val preferredTurnNode: String = "",
    private val initialTurnMaxKbps: Int = 0,
    private val cachedTurnProbes: List<TurnNodeProbeResult> = emptyList(),
    private val turnProbesFresh: Boolean = false,
    private val initialAgentSnapshot: AgentSessionSnapshot? = null,
    private val initialAgentPersistedSession: AgentPersistedSession? = null,
    private val initialTerminalShellId: String? = null,
    private val initialCwd: String? = null,
    private val onAgentApprovalRequested: ((top.syngnat.deskpeer.core.model.AgentApprovalRequest) -> Unit)? = null,
    private val onAgentContextChanged: ((AgentPersistedSession) -> Unit)? = null,
    private val onTurnNodesDiscovered: ((List<TurnNodeInfo>, List<TurnNodeProbeResult>?, String) -> Unit)? = null,
) {
    private val appContext = context.applicationContext
    private val mainHandler = Handler(Looper.getMainLooper())
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val webrtcExecutor = Executors.newSingleThreadExecutor { r ->
        Thread(r, "deskpeer-webrtc").apply { isDaemon = true }
    }
    private val closed = AtomicBoolean(false)
    private val userInitiatedClose = AtomicBoolean(false)
    private val preserveAgentCacheOnClose = AtomicBoolean(false)
    private val fatalHandled = AtomicBoolean(false)
    private val factoryDisposed = AtomicBoolean(false)
    private val sessionId = Wire.newId()
    private val normalizedSessionKind = SessionKind.normalize(sessionKind)
    private val isAgentRequested = normalizedSessionKind == SessionKind.AGENT
    private val isShellRequested = normalizedSessionKind == SessionKind.SHELL
    private val isFilesRequested = normalizedSessionKind == SessionKind.FILES
    private val stateFlow = MutableStateFlow(
        SessionUiState(
            targetName = target.name,
            targetPlatform = target.platform,
            statusDetail = initialStatusDetail.orEmpty(),
            permissions = when {
                isAgentRequested -> Permissions.agentOnly()
                isShellRequested -> Permissions.shellOnly()
                isFilesRequested -> Permissions.filesOnly()
                else -> requestedPermissions ?: Permissions(screen = true, mouse = true, keyboard = true, files = true, terminal = true)
            },
            quality = SessionQuality(
                codec = preferredCodec,
                maxBitrateMbps = if (maxBitrateKbps > 0) normalizeSessionBitrateCapMbps(maxBitrateKbps / 1000) else 0,
                encoderSpeed = initialEncoderSpeed,
            ),
            activeTurnMaxKbps = if (forceTurn) initialTurnMaxKbps else 0,
            relayBitrateCapMbps = 0,
            agentMode = isAgentRequested,
            shellMode = isShellRequested,
            filesMode = isFilesRequested,
            reconnectingAgent = isAgentRequested && initialAgentSnapshot != null,
            terminalShellId = initialTerminalShellId?.trim().orEmpty(),
        ),
    )
    val state: StateFlow<SessionUiState> = stateFlow

    /** Target host OS as reported by the device record ("windows" / "darwin" / "linux" / "unknown"). */
    val targetPlatform: String get() = target.platform

    /** Whether this session engine was started in TURN relay mode. */
    val isForceTurn: Boolean get() = forceTurn

    @Volatile
    private var selectedTurnHost: String = ""

    @Volatile
    private var lastIceCredentials: IceCredentials? = null

    @Volatile
    private var lastSasRequestAtMs: Long = 0L
    private val lastSystemActionAtMs = mutableMapOf<String, Long>()

    private val transientDesktopWarningActive = AtomicBoolean(false)

    @Volatile
    private var signal: SignalSocket? = null
    @Volatile
    private var peer: PeerConnection? = null
    @Volatile
    private var factory: PeerConnectionFactory? = null
    private var localVideoCodecs: List<VideoCodec> = emptyList()
    private var localVideoCapabilities: Map<VideoCodec, List<RtpCapabilities.CodecCapability>> = emptyMap()
    private var allVideoCapabilities: List<RtpCapabilities.CodecCapability> = emptyList()
    @Volatile
    private var localVideoProbeError: String? = null
    @Volatile
    private var lastTransceiverError: String? = null
    @Volatile
    private var lastAgentVideoCodecs: List<VideoCodec> = emptyList()
    @Volatile
    private var eglBase: EglBase? = null
    // Decoder OES textures and TextureViewRenderer must stay in one EGL share group.
    val eglBaseContext: EglBase.Context?
        get() = eglBase?.eglBaseContext
    @Volatile
    private var renderer: TextureViewRenderer? = null
    private val remoteVideoTracks = mutableMapOf<VideoCodec, VideoTrack>()
    private var activeVideoTrack: VideoTrack? = null
    @Volatile
    private var activeVideoTrackId: String? = null
    @Volatile
    private var activeRendererSink: RendererFrameSink? = null
    @Volatile
    private var activeVideoCodec = VideoCodec.AUTO
    @Volatile
    private var lastLoggedDecoder: String? = null
    @Volatile
    private var autoCodecRequested = (preferredCodec == VideoCodec.AUTO)
    @Volatile
    private var lastReportedVideoCodec: VideoCodec? = null
    @Volatile
    private var pendingCodecSwitch: VideoCodec? = null
    @Volatile
    private var pendingCodecSwitchPrevious: VideoCodec? = null
    @Volatile
    private var pendingCodecSwitchAtMs: Long = 0L
    @Volatile
    private var stickyWarning: Boolean = false
    @Volatile
    private var stickyWarningMessage: String? = null
    @Volatile
    private var warningIsSecureDesktop: Boolean = false
    @Volatile
    private var latestPeerState: PeerConnection.PeerConnectionState = PeerConnection.PeerConnectionState.NEW
    @Volatile
    private var latestIceState: PeerConnection.IceConnectionState = PeerConnection.IceConnectionState.NEW
    private val activeVideoGeneration = AtomicLong(0L)
    private var videoWatchdog: Runnable? = null
    private var videoWatchdogCodec = VideoCodec.AUTO
    private var videoWatchdogGeneration = 0L
    private var watchdogRetryCount = 0
    @Volatile
    private var hostPaused = false
    private var fallbackRequestedGeneration = -1L
    private var initialSettingsJob: Job? = null
    private var requestTimeoutJob: Job? = null
    private var negotiationTimeoutJob: Job? = null
    private var disconnectGraceJob: Job? = null
    private var p2pIceGraceJob: Job? = null
    private val peerPunchJobs = mutableListOf<Job>()
    private val punchedPeerIps = LinkedHashSet<String>()
    @Volatile
    private var localNatResult: NatProbeResult = NatProbeResult()
    @Volatile
    private var peerNatType: String = ""
    @Volatile
    private var peerNatPortStep: Int = 0
    private val localSrflxCount = AtomicLong(0L)
    private val remoteSrflxCount = AtomicLong(0L)
    @Volatile
    private var remoteDescriptionReadyAtMs: Long = 0L
    private val channels = mutableMapOf<String, DataChannel>()
    private var controlChannel: DataChannel? = null
    private var inputChannel: DataChannel? = null
    private var pointerChannel: DataChannel? = null
    @Volatile
    private var terminalChannel: DataChannel? = null
    @Volatile
    private var terminalChannelOpen = false
    @Volatile
    private var agentChannel: DataChannel? = null
    @Volatile
    private var agentChannelOpen = false
    @Volatile
    private var agentBufferedAmount = 0L
    @Volatile
    private var filesChannel: DataChannel? = null
    @Volatile
    private var filesChannelOpen = false
    @Volatile
    private var filesBufferedAmount = 0L
    @Volatile
    private var fsChannel: DataChannel? = null
    @Volatile
    private var fsChannelOpen = false
    @Volatile
    private var headlessMode = false
    @Volatile
    private var agentMode = isAgentRequested
    @Volatile
    private var shellMode = isShellRequested
    @Volatile
    private var filesMode = isFilesRequested
    @Volatile
    private var hideRemoteCursor = false
    private val fileManagerController = FileManagerController(
        localFs = AndroidLocalFsProvider(appContext),
        isClosed = { closed.get() },
        isFsOpen = { !closed.get() && fsChannelOpen && fsChannel != null },
        isFilesOpen = { !closed.get() && filesChannelOpen && filesChannel != null },
        sendFsRaw = ::sendFsRaw,
        sendFilesBinary = ::sendFilesBinary,
        filesBufferedAmount = { filesBufferedAmount },
        initialFilesPermission = isFilesRequested || (requestedPermissions?.files ?: true),
        initialCwd = initialCwd,
        resolveErrorText = { code, arg -> resolveFileManagerError(appContext, code, arg) },
    )
    val fileManagerState: StateFlow<FileManagerUiState>
        get() = fileManagerController.state

    fun fileManager(): FileManagerController = fileManagerController
    private val agentController = AgentSessionController(
        isClosed = { closed.get() },
        isChannelOpen = { !closed.get() && agentChannelOpen && agentChannel != null },
        sendRaw = ::sendAgentRaw,
        postDelayedMain = { delayMs, block -> mainHandler.postDelayed(block, delayMs) },
        initialSnapshot = initialAgentSnapshot,
        initialPersistedSession = initialAgentPersistedSession,
        genericErrorMessage = { appContext.getString(R.string.agent_error_generic) },
        channelClosedErrorMessage = { appContext.getString(R.string.agent_error_channel_closed) },
        reconnectingStatusMessage = { appContext.getString(R.string.agent_status_reconnecting_task) },
        promptTooLargeErrorMessage = { appContext.getString(R.string.agent_error_prompt_too_large) },
        workspaceRequiredErrorMessage = { appContext.getString(R.string.agent_error_workspace_required) },
        agentUnavailableErrorMessage = { appContext.getString(R.string.agent_error_agent_unavailable) },
        attachmentTooLargeErrorMessage = { appContext.getString(R.string.agent_error_attachment_too_large) },
        attachmentLimitErrorMessage = { appContext.getString(R.string.agent_error_attachment_limit) },
        attachmentsUploadingErrorMessage = { appContext.getString(R.string.agent_error_attachments_uploading) },
        agentBufferedAmount = { agentBufferedAmount },
        resolveErrorCode = { code -> agentErrorStringRes(code)?.let { appContext.getString(it) } },
        onApprovalRequested = onAgentApprovalRequested,
        onSessionContextChanged = onAgentContextChanged,
    )
    val agentState: StateFlow<AgentSessionState>
        get() = agentController.state
    private val terminalController = TerminalSessionController(
        isClosed = { closed.get() },
        isChannelOpen = { !closed.get() && terminalChannelOpen && terminalChannel != null },
        sendRaw = ::sendTerminalRaw,
        postDelayedMain = { delayMs, block -> mainHandler.postDelayed(block, delayMs) },
        initialShellId = initialTerminalShellId,
        initialCwd = initialCwd,
        genericErrorMessage = { appContext.getString(R.string.terminal_error_generic) },
        resolveErrorCode = { code -> terminalErrorStringRes(code)?.let { appContext.getString(it) } },
        onStateChanged = ::syncTerminalStateToUi,
    )
    @Volatile
    private var pointerReady = false
    @Volatile
    private var inputBufferedAmount = 0L
    @Volatile
    private var pointerBufferedAmount = 0L
    private val inputDrainCheckPending = AtomicBoolean(false)
    private val pointerDrainCheckPending = AtomicBoolean(false)
    private val pointerSeq = AtomicLong(0L)
    private val pointerMoveDeduplicator = PointerMoveDeduplicator()
    @Volatile
    private var localDeviceId: String = ""
    @Volatile
    private var requestMode: String = ""
    private val everConnected = AtomicBoolean(false)
    @Volatile
    var onForegroundReconnectNeeded: (() -> Unit)? = null
    private val backgroundPolicy = SessionBackgroundPolicy()

    private val lock = Any()
    private var negotiationStarted = false
    private var offerSent = false
    private var remoteDescriptionReady = false
    private val localIceQueue = mutableListOf<IceCandidate>()
    private val remoteIceQueue = mutableListOf<IceCandidate>()
    private var lastPointerX = 0.5
    private var lastPointerY = 0.5
    private var lastPointerSentAt = 0L
    private var pointerMoveScheduled = false
    private val pointerMoveRunnable = object : Runnable {
        override fun run() {
            pointerMoveScheduled = false
            if (closed.get()) return
            val buffered = activePointerBufferedAmount()
            if (buffered > POINTER_BACKPRESSURE_BYTES) {
                pointerMoveScheduled = true
                mainHandler.postDelayed(this, POINTER_MOVE_INTERVAL_MS)
                return
            }
            lastPointerSentAt = SystemClock.uptimeMillis()
            sendPointerMove(lastPointerX, lastPointerY)
        }
    }

    fun startAsync() {
        scope.launch { start() }
    }

    suspend fun start() {
        try {
            if (closed.get()) return
            val initialDetail = initialStatusDetail?.takeIf { it.isNotBlank() }
                ?: appContext.getString(R.string.session_status_preparing)
            stateFlow.update { it.copy(phase = SessionPhase.CONNECTING, statusDetail = initialDetail) }
            localDeviceId = api.signalDeviceId()
            if (closed.get()) return
            val rawCreds = api.ice()
            val repairedCreds = NatProbe.repairFakeIceCredentials(rawCreds)
            lastIceCredentials = repairedCreds
            if (closed.get()) return
            val discoveredNodes = extractTurnNodes(repairedCreds)
            val creds: IceCredentials
            if (forceTurn && discoveredNodes.isNotEmpty()) {
                val pref = normalizeTurnHost(preferredTurnNode)
                val effectiveManual = pref.isNotEmpty() && discoveredNodes.any { it.host == pref }
                val needProbe = !effectiveManual && discoveredNodes.size > 1 &&
                    (!turnProbesFresh || !hasProbeForAllTurnNodes(cachedTurnProbes, discoveredNodes))
                val freshProbes = if (needProbe) probeTurnNodes(discoveredNodes, timeoutMs = 900) else null
                if (closed.get()) return
                val (selectedCreds, chosenHost) = selectTurnCredentials(
                    creds = repairedCreds,
                    preferredHost = pref,
                    probes = freshProbes ?: cachedTurnProbes,
                )
                val turnMaxKbps = resolveActiveTurnMaxKbps(repairedCreds, chosenHost, pref)
                creds = selectedCreds
                selectedTurnHost = chosenHost
                stateFlow.update {
                    it.copy(
                        activeTurnHost = chosenHost,
                        activeTurnMaxKbps = turnMaxKbps,
                        relayBitrateCapMbps = 0,
                    )
                }
                onTurnNodesDiscovered?.invoke(discoveredNodes, freshProbes, chosenHost)
            } else {
                creds = repairedCreds
                selectedTurnHost = ""
                val turnMaxKbps = if (forceTurn) {
                    resolveActiveTurnMaxKbps(repairedCreds, "", normalizeTurnHost(preferredTurnNode))
                } else {
                    0
                }
                stateFlow.update {
                    it.copy(
                        activeTurnHost = "",
                        activeTurnMaxKbps = turnMaxKbps,
                        relayBitrateCapMbps = 0,
                    )
                }
                if (discoveredNodes.isNotEmpty()) {
                    onTurnNodesDiscovered?.invoke(discoveredNodes, null, "")
                }
            }
            if (closed.get()) return
            val natDeferred = natWarmupScope.async {
                if (forceTurn) NatProbeResult() else NatProbe.probeCached(creds.urls, forceRefresh = forceNatRefresh)
            }
            val token = api.signalToken()
            if (closed.get()) return

            val socket = SignalSocket.connect(api.signalUrl(), token, api.websocketClient())
            val accepted = synchronized(lock) {
                if (closed.get()) {
                    false
                } else {
                    signal = socket
                    true
                }
            }
            if (!accepted) {
                runCatching { socket.close() }
                return
            }
            socket.send(
                protocolEnvelope(
                    Wire.TYPE_CLIENT_HELLO,
                    deviceId = localDeviceId,
                    payload = payloadOf(
                        ClientHelloPayload(
                            platform = "android",
                            deviceName = if (guest) "DeskPeer Android Guest" else controllerName,
                            appVersion = top.syngnat.deskpeer.core.update.normalizeHostVersion(top.syngnat.deskpeer.BuildConfig.VERSION_NAME),
                            capabilities = InputMappings.keyboardCapabilities,
                        ),
                    ),
                ),
            )
            if (closed.get()) return

            runWebRtc {
                val videoFree = isAgentRequested || isShellRequested || isFilesRequested
                createPeer(creds, mode = if (videoFree) DecoderMode.SOFTWARE else decoderMode, videoFree = videoFree)
                if (!videoFree) {
                    probeVideoCapabilities()
                    if (localVideoCodecs.isEmpty() && decoderMode == DecoderMode.AUTO) {
                        Log.w(
                            "DeskPeerSession",
                            "DefaultVideoDecoderFactory reported no AV1/VP9/VP8 capabilities (err=$localVideoProbeError); retrying with SoftwareVideoDecoderFactory",
                        )
                        recreatePeerOnWebRtcThread(creds, mode = DecoderMode.SOFTWARE, videoFree = false)
                        probeVideoCapabilities()
                    }
                }
            }
            if (closed.get()) return
            scope.launch { receiveSignals(socket) }
            scope.launch { collectStats() }
            if (closed.get()) return
            val natResult = withTimeoutOrNull(1400L) { natDeferred.await() } ?: NatProbeResult()
            localNatResult = natResult
            Log.i("DeskPeerSession", "local NAT probe: type=${natResult.type} step=${natResult.portStep} multiIp=${natResult.isMultiIp}")
            sendSessionRequest(buildRequestPayload(natResult))
        } catch (error: CancellationException) {
            if (closed.get()) return
            throw error
        } catch (error: Throwable) {
            fail(error)
        }
    }

    fun clearWarning() {
        stickyWarning = false
        stickyWarningMessage = null
        warningIsSecureDesktop = false
        stateFlow.update { it.copy(warning = null) }
    }

    fun attachRenderer(view: TextureViewRenderer) {
        runOnMain {
            if (closed.get()) return@runOnMain
            renderer = view
            restartActiveRendererGeneration()
        }
    }

    fun onRendererFirstFrame() {
        mainHandler.post {
            if (closed.get()) return@post
            val codec = activeVideoCodec
            val generation = activeVideoGeneration.get()
            if (!codec.isRtp) return@post
            Log.i("DeskPeerSession", "renderer swapped first frame for ${codec.wireValue}")
            onVideoFrameSeen(codec, generation)
        }
    }

    fun onRendererResolutionChanged(width: Int, height: Int, rotation: Int) {
        if (width <= 0 || height <= 0 || closed.get()) return
        val swapped = ((rotation % 180) + 180) % 180 == 90
        val targetWidth = if (swapped) height else width
        val targetHeight = if (swapped) width else height
        stateFlow.update {
            if (it.frameWidth == targetWidth && it.frameHeight == targetHeight) {
                it
            } else {
                it.copy(frameWidth = targetWidth, frameHeight = targetHeight)
            }
        }
    }

    fun detachRenderer(view: TextureViewRenderer) {
        runOnMain {
            if (renderer !== view) return@runOnMain
            detachActiveRendererSink()
            renderer = null
            stateFlow.update { it.copy(videoFrameSeen = false) }
        }
    }

    fun releaseRenderer(view: TextureViewRenderer) {
        runOnMain {
            if (renderer === view) {
                detachActiveRendererSink()
                renderer = null
            }
            runCatching { view.release() }
            releaseEglBaseIfUnused()
        }
    }

    private fun runOnMain(block: () -> Unit) {
        if (Looper.myLooper() == Looper.getMainLooper()) {
            block()
        } else {
            mainHandler.post(block)
        }
    }

    private fun postWebRtc(block: () -> Unit) {
        if (closed.get()) return
        try {
            webrtcExecutor.execute {
                if (closed.get()) return@execute
                block()
            }
        } catch (_: RejectedExecutionException) {
        }
    }

    private suspend fun runWebRtc(block: () -> Unit) {
        if (closed.get()) return
        val deferred = CompletableDeferred<Unit>()
        try {
            webrtcExecutor.execute {
                if (closed.get()) {
                    deferred.complete(Unit)
                    return@execute
                }
                try {
                    block()
                    deferred.complete(Unit)
                } catch (error: Throwable) {
                    deferred.completeExceptionally(error)
                }
            }
        } catch (_: RejectedExecutionException) {
            return
        }
        deferred.await()
    }

    fun selectMonitor(monitorId: Int) {
        if (stateFlow.value.selectedMonitor == monitorId) return
        pointerMoveDeduplicator.reset()
        stateFlow.update { it.copy(selectedMonitor = monitorId) }
        sendControl(ControlMessage(type = "monitor.select", monitorId = monitorId))
        sendVideoSettings()
    }

    fun setQuality(
        fps: Int? = null,
        resolution: ResolutionPreset? = null,
        codec: VideoCodec? = null,
        maxBitrateMbps: Int? = null,
        encoderSpeed: EncoderSpeed? = null,
    ) {
        val currentState = stateFlow.value
        val current = currentState.quality
        if (codec != null && codec != VideoCodec.AUTO && codec !in currentState.negotiatedVideoCodecs) {
            return
        }
        if (codec != null) {
            autoCodecRequested = codec == VideoCodec.AUTO
            if (codec == VideoCodec.AUTO) {
                lastReportedVideoCodec = null
            }
        }
        val bitrateUpdate = maxBitrateMbps?.let { requested ->
            applySessionBitrateSelection(
                requestedMbps = requested,
                isTurn = forceTurn || currentState.pathLabel.equals("TURN", ignoreCase = true),
                relayNodeMaxKbps = currentState.activeTurnMaxKbps,
                currentP2pBitrateCapMbps = current.maxBitrateMbps,
            )
        }
        val next = current.copy(
            fps = fps?.let(::normalizeVideoFps) ?: current.fps,
            resolution = resolution ?: current.resolution,
            codec = codec ?: current.codec,
            maxBitrateMbps = bitrateUpdate?.p2pBitrateCapMbps ?: current.maxBitrateMbps,
            encoderSpeed = encoderSpeed ?: current.encoderSpeed,
        )
        val nextRelayBitrate = bitrateUpdate?.relayBitrateCapMbps ?: currentState.relayBitrateCapMbps
        if (codec != null) {
            stickyWarning = false
            stickyWarningMessage = null
            stateFlow.update { it.copy(quality = next, relayBitrateCapMbps = nextRelayBitrate, warning = null) }
        } else {
            stateFlow.update { it.copy(quality = next, relayBitrateCapMbps = nextRelayBitrate) }
        }
        when (codec) {
            VideoCodec.AUTO -> {
                val target = automaticVideoCodec(stateFlow.value.negotiatedVideoCodecs)
                if (target != null) {
                    pendingCodecSwitch = null
                    pendingCodecSwitchPrevious = null
                    if (!activeVideoCodec.isRtp) {
                        mainHandler.post { activateVideoCodec(target, forceNewGeneration = true) }
                    }
                    sendVideoSettings(codecOverride = VideoCodec.AUTO)
                } else {
                    mainHandler.post {
                        failMessage(buildNoRtpCodecMessage(lastAgentVideoCodecs, stateFlow.value.negotiatedVideoCodecs))
                    }
                }
            }
            null -> sendVideoSettings()
            else -> {
                pendingCodecSwitch = codec
                pendingCodecSwitchPrevious = activeVideoCodec
                pendingCodecSwitchAtMs = SystemClock.uptimeMillis()
                mainHandler.post { activateVideoCodec(codec, forceNewGeneration = true) }
                sendVideoSettings(codecOverride = codec)
            }
        }
    }

    /**
     * Applies a bitrate cap selection (0 = Auto, >0 = manual Mbps) obeying per-TURN-node limits.
     * Returns true if the caller should persist the value to P2P account preferences, or false
     * when it was stored as a session-local low-bandwidth TURN override.
     */
    fun setBitrateCapMbps(mbps: Int): Boolean {
        val currentState = stateFlow.value
        val update = applySessionBitrateSelection(
            requestedMbps = mbps,
            isTurn = forceTurn || currentState.pathLabel.equals("TURN", ignoreCase = true),
            relayNodeMaxKbps = currentState.activeTurnMaxKbps,
            currentP2pBitrateCapMbps = currentState.quality.maxBitrateMbps,
        )
        stateFlow.update {
            it.copy(
                quality = it.quality.copy(maxBitrateMbps = update.p2pBitrateCapMbps),
                relayBitrateCapMbps = update.relayBitrateCapMbps,
            )
        }
        sendVideoSettings()
        return update.persistP2PPreference
    }

    fun setHideRemoteCursor(hide: Boolean) {
        if (hideRemoteCursor == hide) return
        hideRemoteCursor = hide
        if (!closed.get() && stateFlow.value.controlReady) {
            sendVideoSettings()
        }
    }

    fun movePointerAbsolute(x: Double, y: Double) {
        if (!canMouse()) return
        lastPointerX = x.coerceIn(0.0, 1.0)
        lastPointerY = y.coerceIn(0.0, 1.0)
        queuePointerMove()
    }

    fun movePointerRelative(dx: Float, dy: Float, viewWidth: Float, viewHeight: Float, sensitivity: Float = 1.0f) {
        if (!canMouse() || viewWidth <= 0f || viewHeight <= 0f) return
        val base = min(viewWidth, viewHeight).coerceAtLeast(1f)
        lastPointerX = (lastPointerX + (dx / base) * sensitivity).coerceIn(0.0, 1.0)
        lastPointerY = (lastPointerY + (dy / base) * sensitivity).coerceIn(0.0, 1.0)
        queuePointerMove()
    }

    fun movePointerNormalizedDelta(dxNorm: Double, dyNorm: Double) {
        if (!canMouse()) return
        lastPointerX = (lastPointerX + dxNorm).coerceIn(0.0, 1.0)
        lastPointerY = (lastPointerY + dyNorm).coerceIn(0.0, 1.0)
        queuePointerMove()
    }

    fun currentPointer(): Pair<Double, Double> = lastPointerX to lastPointerY

    fun clickAt(x: Double? = null, y: Double? = null, button: String = "left") {
        if (!canMouse()) return
        if (x != null && y != null) {
            lastPointerX = x.coerceIn(0.0, 1.0)
            lastPointerY = y.coerceIn(0.0, 1.0)
            cancelPendingPointerMove()
            val (remoteW, remoteH) = currentRemoteDimensions()
            pointerMoveDeduplicator.recordSent(lastPointerX, lastPointerY, remoteW, remoteH)
            sendInput(
                InputEvent(
                    type = "mouse",
                    action = "move",
                    x = lastPointerX,
                    y = lastPointerY,
                    seq = pointerSeq.incrementAndGet(),
                ),
            )
        }
        sendMouseButton(button, down = true)
        sendMouseButton(button, down = false)
    }

    fun clickLast(button: String = "left") = clickAt(null, null, button)

    fun mouseDown(button: String = "left") {
        if (canMouse()) sendMouseButton(button, down = true)
    }

    fun mouseUp(button: String = "left") {
        if (canMouse()) sendMouseButton(button, down = false)
    }

    fun wheel(delta: Int, deltaX: Int = 0) {
        if (!canMouse() || (delta == 0 && deltaX == 0)) return
        sendInput(
            InputEvent(
                type = "mouse",
                action = "wheel",
                x = lastPointerX,
                y = lastPointerY,
                delta = delta.takeIf { it != 0 },
                deltaX = deltaX.takeIf { it != 0 },
                seq = pointerSeq.incrementAndGet(),
            ),
        )
    }

    fun wheelAt(x: Double, y: Double, delta: Int, deltaX: Int = 0) {
        if (!canMouse() || (delta == 0 && deltaX == 0)) return
        lastPointerX = x.coerceIn(0.0, 1.0)
        lastPointerY = y.coerceIn(0.0, 1.0)
        cancelPendingPointerMove()
        val (remoteW, remoteH) = currentRemoteDimensions()
        pointerMoveDeduplicator.recordSent(lastPointerX, lastPointerY, remoteW, remoteH)
        sendInput(
            InputEvent(
                type = "mouse",
                action = "wheel",
                x = lastPointerX,
                y = lastPointerY,
                delta = delta.takeIf { it != 0 },
                deltaX = deltaX.takeIf { it != 0 },
                seq = pointerSeq.incrementAndGet(),
            ),
        )
    }

    fun sendText(text: String) {
        if (!canKeyboard() || text.isEmpty()) return
        sendInput(InputEvent(type = "text", text = text))
    }

    fun sendSpecialKey(key: String) {
        if (!canKeyboard() || key.isBlank()) return
        sendKeyEvent(key, down = true)
        sendKeyEvent(key, down = false)
    }

    fun sendShortcut(modifiers: List<String>, key: String) {
        if (!canKeyboard()) return
        if (isSecureAttentionShortcut(modifiers, key)) {
            lastSasRequestAtMs = SystemClock.elapsedRealtime()
        }
        modifiers.forEach { sendKeyEvent(it, down = true) }
        sendKeyEvent(key, down = true)
        sendKeyEvent(key, down = false)
        modifiers.asReversed().forEach { sendKeyEvent(it, down = false) }
    }

    fun triggerSystemAction(action: String) {
        if (!canKeyboard()) return
        val normalized = action.trim().lowercase()
        if (normalized.isEmpty()) return
        val nowMs = SystemClock.elapsedRealtime()
        val allowed = synchronized(lock) {
            if (!InputMappings.shouldAllowSystemAction(lastSystemActionAtMs[normalized], nowMs)) {
                false
            } else {
                lastSystemActionAtMs[normalized] = nowMs
                true
            }
        }
        if (!allowed) return
        val snapshot = stateFlow.value
        if (
            InputMappings.resolveSystemActionDispatch(
                supportedActions = snapshot.supportedSystemActions,
                controlReady = snapshot.controlReady,
                action = normalized,
            ) == InputMappings.SystemActionDispatch.CONTROL_CHANNEL &&
            sendControl(ControlMessage(type = "system.action", action = normalized))
        ) {
            return
        }
        InputMappings.systemActionFallbackShortcut(target.platform, normalized)?.let { shortcut ->
            sendShortcut(shortcut.modifiers, shortcut.key)
        }
    }

    fun sendTerminalText(text: String): Boolean =
        terminalController.sendText(text)

    fun sendTerminalBytes(bytes: ByteArray): Boolean =
        terminalController.sendBytes(bytes)

    fun resizeTerminal(cols: Int, rows: Int) {
        terminalController.resize(cols, rows)
    }

    fun clearTerminal() {
        terminalController.clear()
    }

    fun restartTerminal() {
        terminalController.restart()
    }

    fun switchTerminalShell(shellId: String) {
        terminalController.switchShell(shellId)
    }

    fun setDefaultTerminalShell(shellId: String): Boolean =
        terminalController.setDefaultShell(shellId)

    fun exportTerminalShellId(): String? =
        if (shellMode || headlessMode) terminalController.exportShellId() else null

    fun selectAgent(agentId: String) = agentController.selectAgent(agentId)
    fun selectAgentMode(mode: String) = agentController.selectAgentMode(mode)
    fun selectAgentModel(model: String) = agentController.selectAgentModel(model)
    fun selectAgentEffort(effort: String) = agentController.selectAgentEffort(effort)
    fun selectAgentWorkspace(cwd: String) = agentController.selectAgentWorkspace(cwd)
    fun listAgentDirs(cwd: String) = agentController.listAgentDirs(cwd)
    fun refreshAgentCatalog(): Boolean = agentController.refreshCatalog()
    fun addAgentRoot(path: String): Boolean = agentController.addAgentRoot(path)
    fun clearAgentError() = agentController.clearError()
    fun refreshAgentHistory() = agentController.refreshHistory()
    fun sendAgentPrompt(prompt: String): Boolean = agentController.sendAgentPrompt(prompt)
    fun uploadAgentAttachment(name: String, mimeType: String, bytes: ByteArray): String? =
        agentController.uploadAgentAttachment(name, mimeType, bytes)
    fun removeAgentAttachment(uploadId: String) = agentController.removeAgentAttachment(uploadId)
    fun retryAgentMessage(messageId: String): Boolean = agentController.retryAgentMessage(messageId)
    fun cancelAgentRun() = agentController.cancelAgentRun()
    fun switchAgentMode(mode: AgentInteractionMode) = agentController.switchAgentMode(mode)
    fun openAgentConversation(item: AgentHistoryItem): Boolean = agentController.openAgentConversation(item)
    fun newAgentConversation() = agentController.newAgentConversation()
    fun sendAgentPtyText(text: String): Boolean = agentController.sendAgentPtyText(text)
    fun sendAgentPtyBytes(bytes: ByteArray): Boolean = agentController.sendAgentPtyBytes(bytes)
    fun resizeAgentPty(cols: Int, rows: Int) = agentController.resizeAgentPty(cols, rows)
    fun clearAgentPty() = agentController.clearAgentPty()
    fun restartAgentPty() = agentController.restartAgentPty()
    fun exportAgentSnapshot(): AgentSessionSnapshot? =
        if (agentMode) agentController.exportSnapshot() else null
    fun setAgentApprovalPolicy(policy: String) = agentController.setApprovalPolicy(policy)
    fun sendAgentApprovalDecision(
        approvalId: String,
        decision: String,
        taskId: String? = null,
        runId: String? = null,
        optionId: String? = null,
    ): Boolean = agentController.sendApprovalDecision(approvalId, decision, taskId, runId, optionId)
    fun sendAgentQuestionAnswer(
        questionId: String,
        answers: List<top.syngnat.deskpeer.core.model.AgentQuestionAnswerItem>,
        cancelled: Boolean = false,
        taskId: String? = null,
        runId: String? = null,
    ): Boolean = agentController.sendQuestionAnswer(questionId, answers, cancelled, taskId, runId)
    fun requestAgentGitDiff(
        path: String? = null,
        checkpointId: String? = null,
        cwdOverride: String? = null,
    ): Boolean = agentController.requestGitDiff(path, checkpointId, cwdOverride)
    fun clearAgentGitDiffOverride() = agentController.clearGitDiffOverride()
    fun revertAgentGitFile(path: String, checkpointId: String? = null): Boolean =
        agentController.revertGitFile(path, checkpointId)
    fun rollbackAgentCheckpoint(checkpointId: String): Boolean =
        agentController.rollbackCheckpoint(checkpointId)
    fun readAgentWorkspaceFile(path: String, startLine: Int = 1, maxLines: Int = 200): Boolean =
        agentController.readWorkspaceFile(path, startLine, maxLines)
    fun clearAgentFilePreview() = agentController.clearFilePreview()
    fun searchAgentWorkspaceFiles(query: String, limit: Int = 30): Boolean =
        agentController.searchWorkspaceFiles(query, limit)
    fun browseAgentHostFiles(path: String? = null, allDisks: Boolean = false): Boolean =
        agentController.browseHostFiles(path, allDisks)
    fun attachAgentHostFile(entry: top.syngnat.deskpeer.core.model.AgentHostEntry): Boolean =
        agentController.attachHostFile(entry)
    fun requestAgentHostSnapshot(monitorId: Int? = null, maxWidth: Int = 1280): Boolean =
        agentController.requestHostSnapshot(monitorId, maxWidth)
    fun downloadAgentArtifact(artifactId: String? = null, path: String? = null): Boolean =
        agentController.downloadArtifact(artifactId, path)
    fun attachAgentHostSnapshot(): Boolean = agentController.attachHostSnapshot()
    fun clearAgentPendingHostSnapshot() = agentController.clearPendingHostSnapshot()
    fun refreshAgentTasks(): Boolean = agentController.refreshTasks()
    fun subscribeAgentTask(taskId: String, sinceSeq: Long = 0L): Boolean =
        agentController.subscribeTask(taskId, sinceSeq)
    fun cancelAgentTask(taskId: String): Boolean = agentController.cancelTask(taskId)
    fun deleteAgentTask(taskId: String): Boolean = agentController.deleteTask(taskId)
    fun handoffAgent(targetAgentId: String, prompt: String? = null): Boolean =
        agentController.handoffAgent(targetAgentId, prompt)
    fun crossReviewAgent(reviewerAgentId: String? = null, prompt: String? = null): Boolean =
        agentController.crossReview(reviewerAgentId, prompt)
    fun clearAgentReviewResult() = agentController.clearReviewResult()
    fun fixAgentReviewFindings(findings: List<top.syngnat.deskpeer.core.model.AgentReviewFinding>): Boolean =
        agentController.fixReviewFindings(findings)
    fun enqueueAgentPrompt(prompt: String): Boolean = agentController.enqueuePrompt(prompt)
    fun sendAgentPromptNow(prompt: String): Boolean = agentController.sendAgentPromptNow(prompt)
    fun removeQueuedAgentPrompt(index: Int) = agentController.removeQueuedPrompt(index)
    fun clearQueuedAgentPrompts() = agentController.clearQueuedPrompts()
    fun steerAgentPrompt(prompt: String): Boolean = agentController.steerPrompt(prompt)
    fun setAgentUseWorktree(enabled: Boolean) = agentController.setUseWorktree(enabled)
    fun manageAgentToggle(agentId: String, enabled: Boolean): Boolean = agentController.manageToggleAgent(agentId, enabled)
    fun manageAgentAddCustom(name: String, binaryPath: String, mode: String, argsRaw: String): Boolean =
        agentController.manageAddCustomAgent(name, binaryPath, mode, argsRaw)
    fun manageAgentRemoveCustom(agentId: String): Boolean = agentController.manageRemoveCustomAgent(agentId)
    fun manageAgentSetExternalGuest(allow: Boolean): Boolean = agentController.manageSetExternalGuest(allow)
    fun manageAgentRedetect(): Boolean = agentController.manageRedetect()
    fun requestAgentGitStatus(): Boolean = agentController.requestGitStatus()
    fun stageAgentGitFile(path: String, staged: Boolean): Boolean = agentController.stageGitFile(path, staged)
    fun commitAgentGit(message: String): Boolean = agentController.commitGit(message)
    fun checkoutAgentGitBranch(branch: String, create: Boolean): Boolean = agentController.checkoutGitBranch(branch, create)
    fun launchAgentArena(agentIds: List<String>, prompt: String): Boolean = agentController.launchArena(agentIds, prompt)
    fun requestAgentWorktrees(): Boolean = agentController.requestWorktrees()
    fun applyAgentWorktree(path: String): Boolean = agentController.applyWorktree(path)
    fun removeAgentWorktree(path: String): Boolean = agentController.removeWorktree(path)
    fun requestAgentWorkspaceContext(): Boolean = agentController.requestWorkspaceContext()
    fun togglePinAgentSession(item: top.syngnat.deskpeer.core.model.AgentHistoryItem): Boolean =
        agentController.togglePinSession(item)
    fun deleteAgentSession(item: top.syngnat.deskpeer.core.model.AgentHistoryItem): Boolean =
        agentController.deleteSession(item)
    fun formatAgentTranscriptMarkdown(): String = agentController.formatTranscriptMarkdown()
    fun setAgentCrewModeEnabled(enabled: Boolean) = agentController.setCrewModeEnabled(enabled)
    fun setAgentCrewAllowedAgents(agentIds: List<String>) = agentController.setCrewAllowedAgents(agentIds)
    fun toggleAgentCrewAllowedAgent(agentId: String) = agentController.toggleCrewAllowedAgent(agentId)
    fun setAgentCrewMaxParallel(maxParallel: Int) = agentController.setCrewMaxParallel(maxParallel)
    fun setAgentCrewSheetOpen(open: Boolean) = agentController.setCrewSheetOpen(open)
    fun setAgentCrewSteerTarget(dispatchId: String?, interrupt: Boolean = true) =
        agentController.setSteerTarget(dispatchId, interrupt)
    fun selectActiveAgentCrew(crewId: String) = agentController.selectActiveCrew(crewId)
    fun dismissFinishedAgentCrew() = agentController.dismissFinishedCrew()
    fun requestAgentCrewList(): Boolean = agentController.requestCrewList()
    fun startAgentCrew(prompt: String, allowedAgents: List<String>? = null, maxParallel: Int? = null): Boolean =
        agentController.startCrew(prompt, allowedAgents, maxParallel)
    fun sendAgentCrewAction(crewAction: String, crewId: String? = null, dispatchId: String? = null): Boolean =
        agentController.sendCrewAction(crewAction, crewId, dispatchId)
    fun confirmOrArmAgentCrewAction(
        crewAction: String,
        crewId: String? = null,
        dispatchId: String? = null,
    ): Boolean = agentController.confirmOrArmCrewAction(crewAction, crewId, dispatchId)
    fun sendAgentCrewMessage(
        prompt: String,
        dispatchId: String? = null,
        interrupt: Boolean = true,
        crewId: String? = null,
    ): Boolean = agentController.sendCrewMessage(prompt, dispatchId, interrupt, crewId)
    fun resolveAgentCrewGate(gateId: String, resolution: String, crewId: String? = null): Boolean =
        agentController.resolveCrewGate(gateId, resolution, crewId)
    fun inspectAgentCrewWorkerStream(worker: top.syngnat.deskpeer.core.model.AgentCrewWorker): Boolean =
        agentController.inspectCrewWorkerStream(worker)
    fun inspectAgentCrewCoordinatorStream(): Boolean = agentController.inspectCrewCoordinatorStream()

    fun close(userInitiated: Boolean = true, preserveAgentCache: Boolean = false) {
        if (!closed.compareAndSet(false, true)) return
        userInitiatedClose.set(userInitiated)
        preserveAgentCacheOnClose.set(preserveAgentCache)
        if (!preserveAgentCache) {
            AgentAttachmentPreviewStore.clear()
        }
        val current = stateFlow.value
        if (userInitiated && current.phase != SessionPhase.ERROR) {
            stateFlow.update {
                it.copy(
                    phase = SessionPhase.ENDED,
                    reconnectingAgent = false,
                    statusDetail = appContext.getString(R.string.session_status_disconnected),
                )
            }
        }
        val socket = synchronized(lock) {
            initialSettingsJob?.cancel()
            initialSettingsJob = null
            requestTimeoutJob?.cancel()
            requestTimeoutJob = null
            negotiationTimeoutJob?.cancel()
            negotiationTimeoutJob = null
            disconnectGraceJob?.cancel()
            disconnectGraceJob = null
            p2pIceGraceJob?.cancel()
            p2pIceGraceJob = null
            peerPunchJobs.forEach { it.cancel() }
            peerPunchJobs.clear()
            punchedPeerIps.clear()
            val currentSignal = signal
            signal = null
            currentSignal
        }
        if (socket != null) {
            val deviceId = localDeviceId
            CoroutineScope(Dispatchers.IO + SupervisorJob()).launch {
                if (deviceId.isNotBlank()) {
                    runCatching {
                        socket.send(
                            protocolEnvelope(
                                Wire.TYPE_SESSION_END,
                                sessionId = sessionId,
                                deviceId = deviceId,
                                targetDeviceId = target.id,
                                payload = payloadOf(SessionEndPayload("controller closed")),
                            ),
                        )
                    }
                }
                socket.close()
            }
        }

        scope.cancel()
        fileManagerController.close()
        runOnMain {
            cancelPendingPointerMove()
            videoWatchdog?.let { mainHandler.removeCallbacks(it) }
            videoWatchdog = null
            detachActiveRendererSink()
            remoteVideoTracks.clear()
            activeVideoTrack = null
            activeVideoTrackId = null
            activeVideoCodec = VideoCodec.AUTO
            lastReportedVideoCodec = null
            disposeWebRtcResources()
        }
    }

    private fun disposeWebRtcResources() {
        try {
            webrtcExecutor.execute {
                if (agentMode) {
                    val shouldClosePty = userInitiatedClose.get() && !preserveAgentCacheOnClose.get()
                    val ac = agentChannel
                    val closeBytes = if (shouldClosePty) agentController.buildClosePtyFrameIfOpen() else null
                    if (ac != null && closeBytes != null && ac.state() == DataChannel.State.OPEN) {
                        runCatching { ac.send(DataChannel.Buffer(ByteBuffer.wrap(closeBytes), false)) }
                    }
                } else if (shellMode || headlessMode) {
                    val tc = terminalChannel
                    val closeBytes = terminalController.buildCloseFrameIfOpen()
                    if (tc != null && closeBytes != null && tc.state() == DataChannel.State.OPEN) {
                        runCatching { tc.send(DataChannel.Buffer(ByteBuffer.wrap(closeBytes), false)) }
                    }
                }
                channels.values.forEach { channel ->
                    runCatching { channel.unregisterObserver() }
                    runCatching { channel.close() }
                    runCatching { channel.dispose() }
                }
                channels.clear()
                controlChannel = null
                inputChannel = null
                pointerChannel = null
                terminalChannel = null
                terminalChannelOpen = false
                agentChannel = null
                agentChannelOpen = false
                agentBufferedAmount = 0L
                filesChannel = null
                filesChannelOpen = false
                filesBufferedAmount = 0L
                fsChannel = null
                fsChannelOpen = false
                agentController.onChannelClosed()
                terminalController.onChannelClosed()
                fileManagerController.onFsChannelClosed()
                fileManagerController.onFilesChannelClosed()
                pointerReady = false
                inputBufferedAmount = 0L
                pointerBufferedAmount = 0L
                runCatching { peer?.close() }
                runCatching { peer?.dispose() }
                peer = null
                runCatching { factory?.dispose() }
                factory = null
                factoryDisposed.set(true)
                webrtcExecutor.shutdown()
                mainHandler.post { releaseEglBaseIfUnused() }
            }
        } catch (_: RejectedExecutionException) {
            factoryDisposed.set(true)
            mainHandler.post { releaseEglBaseIfUnused() }
        }
    }
    private suspend fun receiveSignals(socket: SignalSocket) {
        for (event in socket.events) {
            when (event) {
                is SignalEvent.Message -> handleEnvelope(event.envelope)
                is SignalEvent.Closed -> {
                    if (!closed.get()) {
                        val connected = stateFlow.value.phase == SessionPhase.CONNECTED
                        if (connected) {
                            stateFlow.update { it.copy(warning = appContext.getString(R.string.session_status_signaling_offline)) }
                        } else {
                            failMessage(appContext.getString(R.string.session_error_signal_closed, event.code))
                        }
                    }
                    return
                }
                is SignalEvent.Failed -> {
                    if (!closed.get()) {
                        val connected = stateFlow.value.phase == SessionPhase.CONNECTED
                        if (connected) {
                            stateFlow.update { it.copy(warning = appContext.getString(R.string.session_status_signaling_failed)) }
                        } else {
                            fail(event.error)
                        }
                    }
                    return
                }
            }
        }
    }

    private fun handleEnvelope(envelope: Envelope) {
        if (closed.get()) return
        when (envelope.type) {
            Wire.TYPE_SIGNAL_ANSWER,
            Wire.TYPE_SIGNAL_ICE,
            Wire.TYPE_SESSION_ACCEPT,
            Wire.TYPE_SESSION_REJECT,
            Wire.TYPE_SESSION_END -> {
                if (envelope.sessionId != sessionId) return
            }
            Wire.TYPE_ERROR -> {
                if (!envelope.sessionId.isNullOrBlank() && envelope.sessionId != sessionId) return
            }
        }
        when (envelope.type) {
            Wire.TYPE_SIGNAL_ANSWER -> {
                val payload = decode<SignalPayload>(envelope) ?: return
                val targetKey = target.publicKey
                if (!guest && (targetKey.isNullOrBlank() || !identityManager.hasEd25519PublicKey(targetKey))) {
                    failMessage(appContext.getString(R.string.session_error_missing_key))
                    return
                }
                if (!targetKey.isNullOrBlank() && identityManager.hasEd25519PublicKey(targetKey)) {
                    val verified = identityManager.verifySdpFingerprint(
                        publicBundle = targetKey,
                        sessionId = sessionId,
                        fromDeviceId = target.id,
                        toDeviceId = localDeviceId,
                        role = "answer",
                        sdp = payload.sdp,
                        signature = payload.fingerprintSignature.orEmpty(),
                    )
                    if (!verified) {
                        failMessage(appContext.getString(R.string.session_error_signature_verification_failed))
                        return
                    }
                }
                postWebRtc {
                    val connection = peer ?: return@postWebRtc
                    stateFlow.update {
                        it.copy(
                            phase = SessionPhase.NEGOTIATING,
                            statusDetail = appContext.getString(R.string.session_status_remote_answer),
                        )
                    }
                    val sanitizedAnswerSdp = IceIpv6Policy.prioritizeAndFilterRemoteSdp(
                        sdp = payload.sdp,
                        p2pOnly = !forceTurn,
                    )
                    connection.setRemoteDescription(
                        simpleSdpObserver(
                            onSetSuccess = {
                                if (closed.get()) return@simpleSdpObserver
                                remoteDescriptionReadyAtMs = SystemClock.uptimeMillis()
                                val pending = synchronized(lock) {
                                    remoteDescriptionReady = true
                                    val copy = remoteIceQueue.toList()
                                    remoteIceQueue.clear()
                                    copy
                                }
                                if (pending.isNotEmpty()) {
                                    val ordered = pending.sortedByDescending { IceIpv6Policy.isGlobalIpv6Candidate(it.sdp) }
                                    postWebRtc {
                                        val activePeer = peer ?: return@postWebRtc
                                        ordered.forEach {
                                            activePeer.addIceCandidate(it)
                                            maybeSchedulePeerSequentialPunch(it.sdpMid, it.sdpMLineIndex, it.sdp)
                                        }
                                    }
                                }
                                stateFlow.update {
                                    it.copy(
                                        phase = SessionPhase.NEGOTIATING,
                                        statusDetail = appContext.getString(
                                            if (forceTurn) {
                                                R.string.session_status_connecting_turn
                                            } else {
                                                R.string.session_status_connecting_p2p
                                            },
                                        ),
                                    )
                                }
                            },
                            onSetFailure = { failMessage(appContext.getString(R.string.session_error_apply_answer, it)) },
                        ),
                        SessionDescription(SessionDescription.Type.ANSWER, sanitizedAnswerSdp),
                    )
                }
            }
            Wire.TYPE_SIGNAL_ICE -> {
                val payload = decode<IcePayload>(envelope) ?: return
                if (!isRemoteIceCandidateAllowed(payload.candidate, forceTurn)) {
                    Log.d("DeskPeerSession", "ignoring remote ICE candidate: ${payload.candidate}")
                    return
                }
                val prioritizedSdp = IceIpv6Policy.prioritizeIceCandidateSdp(payload.candidate)
                if (PeerNatPunchPlanner.isSrflxCandidate(prioritizedSdp)) {
                    remoteSrflxCount.incrementAndGet()
                }
                Log.i("DeskPeerSession", "remote ICE candidate: $prioritizedSdp")
                val candidate = IceCandidate(payload.sdpMid, payload.sdpMLineIndex, prioritizedSdp)
                val queued = synchronized(lock) {
                    if (!remoteDescriptionReady) {
                        remoteIceQueue += candidate
                        true
                    } else {
                        false
                    }
                }
                if (!queued) {
                    postWebRtc { peer?.addIceCandidate(candidate) }
                    maybeSchedulePeerSequentialPunch(candidate.sdpMid, candidate.sdpMLineIndex, candidate.sdp)
                }
            }
            Wire.TYPE_SESSION_ACCEPT -> {
                val payload = decode<SessionAcceptPayload>(envelope) ?: run {
                    failMessage(appContext.getString(R.string.session_error_remote_generic))
                    return
                }
                if (!payload.accepted) {
                    failMessage(appContext.getString(R.string.session_error_remote_declined))
                    return
                }
                peerNatType = payload.natType?.trim().orEmpty()
                peerNatPortStep = payload.natPortStep ?: 0
                val shouldNegotiate = synchronized(lock) {
                    requestTimeoutJob?.cancel()
                    requestTimeoutJob = null
                    if (negotiationStarted) {
                        false
                    } else {
                        negotiationStarted = true
                        true
                    }
                }
                if (!shouldNegotiate) return
                stateFlow.update { it.copy(phase = SessionPhase.NEGOTIATING, statusDetail = appContext.getString(R.string.session_status_approved)) }
                startNegotiationTimeout()
                beginOfferAfterAccept(payload)
            }
            Wire.TYPE_SESSION_REJECT -> {
                val payload = decode<SessionAcceptPayload>(envelope)
                failMessage(formatRemoteSessionError(payload?.reason, R.string.session_error_remote_declined))
            }
            Wire.TYPE_SESSION_END -> {
                decode<SessionEndPayload>(envelope)
                if (!closed.get()) {
                    stateFlow.update {
                        it.copy(
                            phase = SessionPhase.ENDED,
                            remoteExplicitlyEnded = true,
                            reconnectingAgent = false,
                            statusDetail = appContext.getString(R.string.session_status_remote_closed),
                        )
                    }
                    close(userInitiated = false)
                }
            }
            Wire.TYPE_ERROR -> {
                val payload = decode<ErrorPayload>(envelope)
                Log.w("DeskPeerSession", "signal error code=${payload?.code} message=${payload?.message}")
                if (stateFlow.value.phase != SessionPhase.CONNECTED) {
                    failMessage(formatRemoteSessionError(payload?.message, R.string.session_error_remote_generic))
                } else {
                    stateFlow.update { it.copy(warning = appContext.getString(R.string.session_warning_remote_error)) }
                }
            }
        }
    }

    private fun startRequestTimeout(delayMs: Long) {
        val job = scope.launch {
            delay(delayMs)
            val pending = synchronized(lock) { !closed.get() && !negotiationStarted }
            if (!pending) return@launch
            Log.w("DeskPeerSession", "session request timed out waiting for remote approval")
            failMessage(appContext.getString(R.string.session_error_request_timeout))
        }
        synchronized(lock) {
            requestTimeoutJob?.cancel()
            if (closed.get() || negotiationStarted) {
                job.cancel()
                requestTimeoutJob = null
            } else {
                requestTimeoutJob = job
            }
        }
    }

    private fun startNegotiationTimeout() {
        val job = scope.launch {
            delay(30_000)
            if (closed.get() || stateFlow.value.phase != SessionPhase.NEGOTIATING) return@launch
            val hasAnswer = synchronized(lock) { remoteDescriptionReady }
            val reasonRes = when {
                !hasAnswer -> R.string.session_error_answer_timeout
                !forceTurn -> R.string.session_error_p2p_ice_timeout
                else -> R.string.session_error_ice_timeout
            }
            val message = appContext.getString(reasonRes) + if (hasAnswer && !forceTurn) p2pDiagSuffix() else ""
            Log.w("DeskPeerSession", "media negotiation timed out (hasAnswer=$hasAnswer)")
            failMessage(message, canRetryWithTurn = hasAnswer && !forceTurn)
        }
        synchronized(lock) {
            negotiationTimeoutJob?.cancel()
            if (closed.get()) {
                job.cancel()
                negotiationTimeoutJob = null
            } else {
                negotiationTimeoutJob = job
            }
        }
    }

    private fun recreatePeerOnWebRtcThread(creds: IceCredentials, mode: DecoderMode, videoFree: Boolean = false) {
        channels.values.forEach { channel ->
            runCatching { channel.unregisterObserver() }
            runCatching { channel.close() }
            runCatching { channel.dispose() }
        }
        channels.clear()
        controlChannel = null
        inputChannel = null
        pointerChannel = null
        terminalChannel = null
        terminalChannelOpen = false
        agentChannel = null
        agentChannelOpen = false
        agentBufferedAmount = 0L
        filesChannel = null
        filesChannelOpen = false
        filesBufferedAmount = 0L
        fsChannel = null
        fsChannelOpen = false
        terminalController.onChannelClosed()
        agentController.onChannelClosed()
        fileManagerController.onFsChannelClosed()
        fileManagerController.onFilesChannelClosed()
        pointerReady = false
        inputBufferedAmount = 0L
        pointerBufferedAmount = 0L
        runCatching { peer?.close() }
        runCatching { peer?.dispose() }
        peer = null
        runCatching { factory?.dispose() }
        factory = null
        createPeer(creds, mode = mode, videoFree = videoFree)
    }

    private fun createPeer(
        creds: IceCredentials,
        mode: DecoderMode = decoderMode,
        videoFree: Boolean = isAgentRequested || isShellRequested || isFilesRequested,
    ) {
        WebRtcRuntime.initialize(appContext)
        val sharedEglContext = if (shouldInitializeEglBaseForSession(videoFree = videoFree, mode = mode)) {
            (eglBase ?: EglBase.create().also { eglBase = it }).eglBaseContext
        } else {
            null
        }
        val decoderFactory = when (mode) {
            DecoderMode.SOFTWARE -> SoftwareVideoDecoderFactory()
            DecoderMode.HARDWARE, DecoderMode.AUTO -> LowLatencyDefaultVideoDecoderFactory(sharedEglContext)
        }
        val connectionFactory = PeerConnectionFactory.builder()
            .setOptions(PeerConnectionFactory.Options())
            .setVideoEncoderFactory(SoftwareVideoEncoderFactory())
            .setVideoDecoderFactory(decoderFactory)
            .createPeerConnectionFactory()
        factory = connectionFactory

        val iceSpecs = buildIceServerSpecs(creds, forceTurn)
        if (forceTurn && iceSpecs.isEmpty()) {
            throw SessionSetupException(appContext.getString(R.string.session_error_turn_unavailable))
        }
        val iceServers = iceSpecs.map { spec ->
            val builder = PeerConnection.IceServer.builder(spec.urls)
            if (spec.username.isNotBlank()) {
                builder.setUsername(spec.username).setPassword(spec.credential)
            }
            builder.createIceServer()
        }
        val config = PeerConnection.RTCConfiguration(iceServers).apply {
            sdpSemantics = PeerConnection.SdpSemantics.UNIFIED_PLAN
            bundlePolicy = PeerConnection.BundlePolicy.MAXBUNDLE
            rtcpMuxPolicy = PeerConnection.RtcpMuxPolicy.REQUIRE
            continualGatheringPolicy = PeerConnection.ContinualGatheringPolicy.GATHER_CONTINUALLY
            disableIPv6OnWifi = false
            maxIPv6Networks = 8
            if (!forceTurn) {
                iceCheckMinInterval = 15
                iceCheckIntervalWeakConnectivityMs = 20
            }
            iceTransportsType = if (forceTurn) {
                PeerConnection.IceTransportsType.RELAY
            } else {
                PeerConnection.IceTransportsType.ALL
            }
        }
        val connection = connectionFactory.createPeerConnection(config, peerObserver)
            ?: throw IllegalStateException("WebRTC peer connection could not be created")
        peer = connection

        createChannels(connection)
    }

    private fun createChannels(connection: PeerConnection) {
        createChannel(connection, Wire.CHANNEL_CONTROL, ordered = true)
        if (isAgentRequested) {
            createChannel(connection, Wire.CHANNEL_AGENT, ordered = true)
            return
        }
        if (isShellRequested) {
            createChannel(connection, Wire.CHANNEL_TERMINAL, ordered = true)
            createChannel(connection, Wire.CHANNEL_CLIPBOARD, ordered = true)
            return
        }
        if (isFilesRequested) {
            createChannel(connection, Wire.CHANNEL_FILES, ordered = true)
            createChannel(connection, Wire.CHANNEL_FS, ordered = true)
            return
        }
        createChannel(connection, Wire.CHANNEL_INPUT, ordered = true)
        createChannel(connection, Wire.CHANNEL_POINTER, ordered = false, maxRetransmits = 0)
        createChannel(connection, Wire.CHANNEL_CLIPBOARD, ordered = true)
        createChannel(connection, Wire.CHANNEL_FILES, ordered = true)
        createChannel(connection, Wire.CHANNEL_FS, ordered = true)
        createChannel(connection, Wire.CHANNEL_AUDIO_SYSTEM, ordered = false, maxRetransmits = 0)
        createChannel(connection, Wire.CHANNEL_AUDIO_MIC, ordered = false, maxRetransmits = 0)
        createChannel(connection, Wire.CHANNEL_TERMINAL, ordered = true)
    }

    private fun createChannel(
        connection: PeerConnection,
        label: String,
        ordered: Boolean,
        maxRetransmits: Int? = null,
    ) {
        val init = DataChannel.Init().apply {
            this.ordered = ordered
            if (maxRetransmits != null) this.maxRetransmits = maxRetransmits
        }
        val channel = connection.createDataChannel(label, init) ?: return
        channels[label] = channel
        when (label) {
            Wire.CHANNEL_CONTROL -> controlChannel = channel
            Wire.CHANNEL_INPUT -> inputChannel = channel
            Wire.CHANNEL_POINTER -> pointerChannel = channel
            Wire.CHANNEL_TERMINAL -> terminalChannel = channel
            Wire.CHANNEL_AGENT -> agentChannel = channel
            Wire.CHANNEL_FILES -> filesChannel = channel
            Wire.CHANNEL_FS -> fsChannel = channel
        }
        channel.registerObserver(channelObserver(label, channel))
    }

    private fun channelObserver(label: String, channel: DataChannel): DataChannel.Observer {
        return object : DataChannel.Observer {
            override fun onBufferedAmountChange(previousAmount: Long) {
                if (closed.get()) return
                if (label == Wire.CHANNEL_INPUT) {
                    if (inputBufferedAmount > POINTER_BACKPRESSURE_BYTES && inputDrainCheckPending.compareAndSet(false, true)) {
                        postWebRtc {
                            inputDrainCheckPending.set(false)
                            val active = inputChannel ?: return@postWebRtc
                            inputBufferedAmount = runCatching { active.bufferedAmount() }.getOrDefault(0L)
                        }
                    }
                } else if (label == Wire.CHANNEL_POINTER) {
                    if (pointerBufferedAmount > POINTER_BACKPRESSURE_BYTES && pointerDrainCheckPending.compareAndSet(false, true)) {
                        postWebRtc {
                            pointerDrainCheckPending.set(false)
                            val active = pointerChannel ?: return@postWebRtc
                            pointerBufferedAmount = runCatching { active.bufferedAmount() }.getOrDefault(0L)
                        }
                    }
                } else if (label == Wire.CHANNEL_FILES) {
                    postWebRtc {
                        val active = filesChannel ?: return@postWebRtc
                        filesBufferedAmount = runCatching { active.bufferedAmount() }.getOrDefault(0L)
                    }
                } else if (label == Wire.CHANNEL_AGENT) {
                    postWebRtc {
                        val active = agentChannel ?: return@postWebRtc
                        agentBufferedAmount = runCatching { active.bufferedAmount() }.getOrDefault(0L)
                    }
                }
            }

            override fun onStateChange() {
                if (closed.get()) return
                postWebRtc {
                    if (closed.get()) return@postWebRtc
                    val active = channels[label]
                    if (active !== channel) return@postWebRtc
                    val open = runCatching { active.state() == DataChannel.State.OPEN }.getOrDefault(false)
                    handleChannelStateChange(label, active, open)
                }
            }

            override fun onMessage(buffer: DataChannel.Buffer) {
                if (closed.get()) return
                when (label) {
                    Wire.CHANNEL_CONTROL -> handleControl(String(copyBytes(buffer.data), Charsets.UTF_8))
                    Wire.CHANNEL_TERMINAL -> if (!agentMode && !filesMode) {
                        val bytes = copyBytesWithLimit(buffer.data, Wire.TERMINAL_MAX_CHUNK + 16 * 1024)
                        if (bytes != null) {
                            terminalController.handleRawMessage(String(bytes, Charsets.UTF_8))
                        }
                    }
                    Wire.CHANNEL_AGENT -> {
                        val bytes = copyBytesWithLimit(buffer.data, Wire.AGENT_MAX_MESSAGE_BYTES)
                        if (bytes != null) {
                            agentController.handleRawMessage(String(bytes, Charsets.UTF_8))
                        } else {
                            Log.w(
                                "DeskPeerSession",
                                "dropping oversized agent frame (${buffer.data.remaining()} bytes > ${Wire.AGENT_MAX_MESSAGE_BYTES})",
                            )
                        }
                    }
                    Wire.CHANNEL_FS -> if (!agentMode && !shellMode) {
                        val bytes = copyBytesWithLimit(buffer.data, FileTransferWire.MAX_FS_INCOMING_BYTES)
                        if (bytes != null) {
                            fileManagerController.handleFsRawMessage(bytes)
                        }
                    }
                    Wire.CHANNEL_FILES -> if (!agentMode && !shellMode) {
                        val bytes = copyBytesWithLimit(buffer.data, FileTransferWire.CHUNK_SIZE + 16 * 1024)
                        if (bytes != null) {
                            fileManagerController.handleFilesBinaryFrame(bytes)
                        }
                    }
                }
            }
        }
    }

    private fun handleChannelStateChange(label: String, active: DataChannel, open: Boolean) {
        when (label) {
            Wire.CHANNEL_CONTROL -> {
                stateFlow.update { it.copy(controlReady = open) }
                if (open && !headlessMode && !agentMode && !shellMode && !filesMode) {
                    synchronized(lock) {
                        initialSettingsJob?.cancel()
                        initialSettingsJob = scope.launch {
                            delay(1_000)
                            if (!closed.get() && !headlessMode && !agentMode && !shellMode && !filesMode && stateFlow.value.controlReady && stateFlow.value.monitors.isEmpty()) {
                                sendVideoSettings()
                            }
                        }
                    }
                    mainHandler.post { maybeArmVideoWatchdog() }
                }
            }
            Wire.CHANNEL_INPUT -> stateFlow.update { it.copy(inputReady = open) }
            Wire.CHANNEL_POINTER -> pointerReady = open
            Wire.CHANNEL_TERMINAL -> {
                terminalChannelOpen = open
                if (open) {
                    if ((headlessMode || shellMode) && !agentMode && !filesMode) {
                        terminalController.onChannelOpen()
                    }
                } else {
                    terminalController.onChannelClosed()
                }
            }
            Wire.CHANNEL_AGENT -> {
                agentChannelOpen = open
                if (open) {
                    agentController.onChannelOpen()
                } else {
                    agentController.onChannelClosed()
                    val dcClosed = runCatching { active.state() == DataChannel.State.CLOSED }.getOrDefault(false)
                    if (dcClosed && !closed.get() && agentMode && everConnected.get()) {
                        val msg = appContext.getString(
                            if (forceTurn) R.string.session_error_webrtc_failed else R.string.session_error_p2p_failed,
                        )
                        failMessage(msg, canRetryWithTurn = !forceTurn)
                    }
                }
            }
            Wire.CHANNEL_FILES -> {
                filesChannelOpen = open
                if (open) {
                    filesBufferedAmount = runCatching { active.bufferedAmount() }.getOrDefault(0L)
                    fileManagerController.onFilesChannelOpen()
                } else {
                    filesBufferedAmount = 0L
                    fileManagerController.onFilesChannelClosed()
                }
            }
            Wire.CHANNEL_FS -> {
                fsChannelOpen = open
                if (open) {
                    fileManagerController.onFsChannelOpen()
                } else {
                    fileManagerController.onFsChannelClosed()
                }
            }
        }
    }

    private suspend fun sendSessionRequest(requestPayload: SessionRequestPayload) {
        val socket = signal ?: throw SessionSetupException(appContext.getString(R.string.session_error_start_generic))
        requestMode = requestPayload.mode
        stateFlow.update {
            it.copy(
                phase = SessionPhase.WAITING_APPROVAL,
                statusDetail = appContext.getString(
                    when {
                        isAgentRequested -> R.string.session_status_waiting_remote_agent
                        isShellRequested -> R.string.session_status_waiting_remote_shell
                        isFilesRequested -> R.string.session_status_waiting_remote_files
                        else -> R.string.session_status_waiting_remote
                    },
                ),
            )
        }
        val sent = socket.send(
            protocolEnvelope(
                Wire.TYPE_SESSION_REQUEST,
                sessionId = sessionId,
                deviceId = localDeviceId,
                targetDeviceId = target.id,
                payload = payloadOf(requestPayload),
            ),
        )
        if (!sent) throw SessionSetupException(appContext.getString(R.string.session_error_start_generic))
        val timeoutMs = if (requestPayload.mode == Wire.MODE_ATTENDED) 45_000L else 20_000L
        startRequestTimeout(timeoutMs)
    }

    private fun probeVideoCapabilities() {
        localVideoProbeError = null
        val connectionFactory = factory ?: return
        val capabilities = runCatching {
            connectionFactory.getRtpReceiverCapabilities(MediaStreamTrack.MediaType.MEDIA_TYPE_VIDEO)
        }.getOrElse { error ->
            localVideoProbeError = error.message ?: error.javaClass.simpleName
            Log.w("DeskPeerSession", "could not query video receiver capabilities", error)
            return
        }
        allVideoCapabilities = capabilities.codecs.orEmpty()
        val grouped = LinkedHashMap<VideoCodec, MutableList<RtpCapabilities.CodecCapability>>()
        allVideoCapabilities.forEach { capability ->
            val codec = VideoCodec.fromRtpName(capability.name)
                ?: VideoCodec.fromRtpName(capability.mimeType)
                ?: return@forEach
            grouped.getOrPut(codec) { mutableListOf() }.add(capability)
        }
        localVideoCapabilities = grouped
        localVideoCodecs = listOf(VideoCodec.HEVC, VideoCodec.AV1, VideoCodec.H264, VideoCodec.VP9, VideoCodec.VP8).filter { codec ->
            grouped[codec].orEmpty().isNotEmpty()
        }
        Log.i(
            "DeskPeerSession",
            "Android video receive capabilities: ${localVideoCodecs.joinToString { it.wireValue }}",
        )
    }

    private fun beginOfferAfterAccept(payload: SessionAcceptPayload) {
        postWebRtc {
            val connection = peer ?: run {
                failMessage(appContext.getString(R.string.session_error_start_generic))
                return@postWebRtc
            }
            if (!isAgentAcceptCompatible(isAgentRequested, payload)) {
                Log.w("DeskPeerSession", "agent CLI requested but remote accept omitted session_kind=agent")
                failMessage(appContext.getString(R.string.agent_error_host_upgrade_required))
                return@postWebRtc
            }
            if (!isShellAcceptCompatible(isShellRequested, payload)) {
                Log.w("DeskPeerSession", "remote shell requested but remote accept omitted session_kind=shell and headless")
                failMessage(appContext.getString(R.string.shell_error_host_upgrade_required))
                return@postWebRtc
            }
            if (!isFilesAcceptCompatible(isFilesRequested, payload)) {
                Log.w("DeskPeerSession", "file transfer requested but remote accept omitted session_kind=files")
                failMessage(appContext.getString(R.string.files_error_host_upgrade_required))
                return@postWebRtc
            }
            if (isAgentRequested || SessionKind.normalize(payload.sessionKind) == SessionKind.AGENT) {
                enableAgentMode()
                Log.i("DeskPeerSession", "agent CLI target accepted; skipping video recv transceivers")
            } else if (isShellRequested || payload.isShellSession) {
                enableShellMode()
                Log.i("DeskPeerSession", "remote shell target accepted; skipping video recv transceivers")
            } else if (isFilesRequested || payload.isFilesSession) {
                enableFilesMode()
                Log.i("DeskPeerSession", "file transfer target accepted; skipping video recv transceivers")
            } else if (payload.headless) {
                enableHeadlessMode()
                Log.i("DeskPeerSession", "headless CLI target accepted; skipping video recv transceivers")
            } else {
                val agentCodecs = payload.videoCodecs.orEmpty()
                    .mapNotNull { VideoCodec.fromWire(it) }
                    .distinct()
                val remoteHwEncoders = payload.videoCaps?.hardwareEncoders.orEmpty()
                    .mapNotNull { VideoCodec.fromWire(it)?.takeIf { c -> c.isRtp } }
                    .distinct()
                lastAgentVideoCodecs = agentCodecs
                val negotiated = videoCodecNegotiationOrder(
                    local = localVideoCodecs,
                    remote = agentCodecs,
                )
                val added = addVideoTransceivers(connection, negotiated)
                if (added.isEmpty()) {
                    Log.w(
                        "DeskPeerSession",
                        "no compatible RTP video codec; agent=${agentCodecs.joinToString { it.wireValue }} " +
                            "local=${localVideoCodecs.joinToString { it.wireValue }} " +
                            "probeErr=$localVideoProbeError transceiverErr=$lastTransceiverError",
                    )
                    failMessage(buildNoRtpCodecMessage(agentCodecs, negotiated))
                    return@postWebRtc
                }
                val preferred = if (autoCodecRequested) VideoCodec.AUTO else stateFlow.value.quality.codec
                val initialCodec = when {
                    preferred == VideoCodec.AUTO -> automaticVideoCodec(added)
                    preferred in added -> preferred
                    else -> automaticVideoCodec(added)
                }
                val resolvedCodec = initialCodec ?: VideoCodec.AUTO
                activeVideoCodec = resolvedCodec
                stateFlow.update {
                    it.copy(
                        negotiatedVideoCodecs = added,
                        remoteHardwareEncoders = remoteHwEncoders.ifEmpty { it.remoteHardwareEncoders },
                        videoCodec = resolvedCodec,
                        transport = initialCodec?.transport,
                        quality = if (!autoCodecRequested && preferred !in added) {
                            it.quality.copy(codec = resolvedCodec)
                        } else {
                            it.quality
                        },
                    )
                }
                Log.i(
                    "DeskPeerSession",
                    "agent codecs=${agentCodecs.joinToString { it.wireValue }} " +
                        "negotiated=${added.joinToString { it.wireValue }}",
                )
            }
            connection.createOffer(
                simpleSdpObserver(
                    onCreateSuccess = { description ->
                        postWebRtc {
                            val activePeer = peer ?: return@postWebRtc
                            activePeer.setLocalDescription(
                                simpleSdpObserver(
                                    onSetSuccess = {
                                        scope.launch {
                                            val socket = synchronized(lock) { signal } ?: return@launch
                                            val outgoingOfferSdp = IceIpv6Policy.prioritizeAndFilterSdp(
                                                sdp = description.description,
                                                forceRelay = forceTurn,
                                                p2pOnly = !forceTurn,
                                            )
                                            val sig = if (!guest) {
                                                runCatching {
                                                    identityManager.signSdpFingerprint(
                                                        sessionId = sessionId,
                                                        fromDeviceId = localDeviceId,
                                                        toDeviceId = target.id,
                                                        role = "offer",
                                                        sdp = outgoingOfferSdp,
                                                    )
                                                }.getOrElse { err ->
                                                    failMessage(
                                                        formatRemoteSessionError(
                                                            err.message,
                                                            R.string.session_error_local_identity_invalid,
                                                        ),
                                                    )
                                                    return@launch
                                                }
                                            } else {
                                                null
                                            }
                                            val offerEnvelope = protocolEnvelope(
                                                Wire.TYPE_SIGNAL_OFFER,
                                                sessionId = sessionId,
                                                deviceId = localDeviceId,
                                                targetDeviceId = target.id,
                                                payload = payloadOf(SignalPayload("offer", outgoingOfferSdp, sig)),
                                            )
                                            if (!socket.send(offerEnvelope)) {
                                                failMessage(appContext.getString(R.string.session_error_create_offer, "send failed"))
                                                return@launch
                                            }
                                            val queued = synchronized(lock) {
                                                offerSent = true
                                                val copy = localIceQueue.toList()
                                                localIceQueue.clear()
                                                copy
                                            }
                                            queued.sortedByDescending { IceIpv6Policy.isGlobalIpv6Candidate(it.sdp) }.forEach(::sendIce)
                                        }
                                    },
                                    onSetFailure = { failMessage(appContext.getString(R.string.session_error_local_sdp, it)) },
                                ),
                                description,
                            )
                        }
                    },
                    onCreateFailure = { failMessage(appContext.getString(R.string.session_error_create_offer, it)) },
                ),
                MediaConstraints(),
            )
        }
    }

    private fun addVideoTransceivers(
        connection: PeerConnection,
        codecs: List<VideoCodec>,
    ): List<VideoCodec> {
        lastTransceiverError = null
        val added = mutableListOf<VideoCodec>()
        codecs.forEach { codec ->
            val primary = localVideoCapabilities[codec].orEmpty()
            if (primary.isEmpty()) {
                Log.w("DeskPeerSession", "no local receiver capability for ${codec.wireValue}; skipping m-line")
                return@forEach
            }
            val attempts = videoCodecPreferenceAttempts(primary, allVideoCapabilities)
            val transceiver = connection.addTransceiver(
                MediaStreamTrack.MediaType.MEDIA_TYPE_VIDEO,
                RtpTransceiver.RtpTransceiverInit(
                    RtpTransceiver.RtpTransceiverDirection.RECV_ONLY,
                    listOf("deskpeer"),
                ),
            )
            var appliedPreferences: List<RtpCapabilities.CodecCapability>? = null
            var lastErrorMessage: String? = null
            for ((index, attempt) in attempts.withIndex()) {
                val result = transceiver.setCodecPreferences(attempt)
                if (!result.isError) {
                    appliedPreferences = attempt
                    if (index > 0) {
                        Log.w(
                            "DeskPeerSession",
                            "set ${codec.wireValue} codec preferences succeeded on fallback attempt #${index + 1} (${attempt.size} capabilities)",
                        )
                    }
                    break
                }
                lastErrorMessage = result.error()?.message ?: "unknown setCodecPreferences error"
            }
            if (appliedPreferences == null) {
                lastTransceiverError = "${codec.wireValue}: $lastErrorMessage"
                Log.w(
                    "DeskPeerSession",
                    "set ${codec.wireValue} codec preferences failed across ${attempts.size} attempt(s): $lastErrorMessage",
                )
                transceiver.stop()
                return@forEach
            }
            added += codec
            val rtxCount = (appliedPreferences.size - primary.size).coerceAtLeast(0)
            Log.i(
                "DeskPeerSession",
                "video m-line ${added.size}: ${codec.wireValue} " +
                    "primary=${primary.map { it.preferredPayloadType }} " +
                    "rtxCount=$rtxCount",
            )
        }
        if (added.isEmpty() && codecs.isNotEmpty()) {
            Log.w(
                "DeskPeerSession",
                "all setCodecPreferences attempts failed ($lastTransceiverError); falling back to unconstrained RECV_ONLY video transceiver",
            )
            connection.addTransceiver(
                MediaStreamTrack.MediaType.MEDIA_TYPE_VIDEO,
                RtpTransceiver.RtpTransceiverInit(
                    RtpTransceiver.RtpTransceiverDirection.RECV_ONLY,
                    listOf("deskpeer"),
                ),
            )
            return listOf(codecs.first())
        }
        return added
    }

    private fun buildNoRtpCodecMessage(
        agentCodecs: List<VideoCodec>,
        negotiated: List<VideoCodec>,
    ): String {
        val none = appContext.getString(R.string.session_codec_none)
        val remoteSummary = formatVideoCodecSummary(agentCodecs, none)
        val localSummary = formatVideoCodecSummary(localVideoCodecs, none)
        return when (diagnoseVideoCodecFailure(localVideoCodecs, agentCodecs, negotiated)) {
            VideoCodecFailureReason.REMOTE_EMPTY -> appContext.getString(
                R.string.session_error_no_rtp_codec_remote_empty,
                remoteSummary,
                localSummary,
            )
            VideoCodecFailureReason.LOCAL_EMPTY -> appContext.getString(
                R.string.session_error_no_rtp_codec_local_empty,
                remoteSummary,
                localSummary,
            )
            VideoCodecFailureReason.NO_OVERLAP -> appContext.getString(
                R.string.session_error_no_rtp_codec_mismatch,
                remoteSummary,
                localSummary,
            )
            VideoCodecFailureReason.TRANSCEIVER_FAILED -> appContext.getString(
                R.string.session_error_no_rtp_codec_transceiver,
                remoteSummary,
                localSummary,
                lastTransceiverError ?: localVideoProbeError ?: "unknown",
            )
        }
    }

    private fun buildRequestPayload(natResult: NatProbeResult = NatProbeResult()): SessionRequestPayload {
        val capabilities = InputMappings.keyboardCapabilities
        val videoCodecs = localVideoCodecs.map { it.wireValue }
        val requestedCodec = stateFlow.value.quality.codec.takeIf {
            it != VideoCodec.AUTO && it in localVideoCodecs
        } ?: VideoCodec.AUTO
        val hintType = natResult.type.takeIf { it != NatProbeResult.TYPE_UNKNOWN }
        val hintStep = natResult.portStep.takeIf { it != 0 && hintType == NatProbeResult.TYPE_SYMMETRIC_SEQUENTIAL }
        val resolvedControllerName = Build.MODEL?.trim()?.takeIf { it.isNotEmpty() }
            ?: controllerName.removeSuffix(" (controller)").trim().takeIf { it.isNotEmpty() }
            ?: "Android"
        return buildSessionRequestPayload(
            guest = guest,
            pin = pin,
            target = target,
            sessionId = sessionId,
            localDeviceId = localDeviceId,
            capabilities = capabilities,
            videoCodecs = videoCodecs,
            videoCodec = requestedCodec.wireValue,
            transport = if (forceTurn) "turn" else "p2p",
            turnHost = if (forceTurn) selectedTurnHost.ifEmpty { null } else null,
            natType = hintType,
            natPortStep = hintStep,
            requestedPermissions = requestedPermissions,
            sessionKind = sessionKind,
            controllerName = resolvedControllerName,
            controllerOs = "android",
            initialCwd = initialCwd,
            encryptPin = { normalizedPin, targetKey, context ->
                identityManager.encryptUnattendedPin(normalizedPin, targetKey, context)
            },
            invalidPinMessage = { appContext.getString(R.string.session_error_pin_invalid) },
            missingKeyMessage = { appContext.getString(R.string.session_error_missing_key) },
        )
    }

    private fun handleControl(raw: String) {
        val message = runCatching {
            Wire.json.decodeFromString<ControlMessage>(raw)
        }.getOrNull() ?: return
        when (message.type) {
            "permissions" -> message.permissions?.let { permissions ->
                val actions = message.systemActions.orEmpty().map { it.trim().lowercase() }.filter { it.isNotEmpty() }.toSet()
                stateFlow.update { it.copy(permissions = permissions, supportedSystemActions = actions) }
                fileManagerController.onPermissionsChanged(permissions.files)
            }
            "monitors" -> {
                val monitors = message.monitors.orEmpty()
                val current = stateFlow.value
                val resolved = resolveSelectedMonitor(
                    monitors = monitors,
                    currentSelected = current.selectedMonitor,
                    reportedMonitorId = message.monitorId,
                )
                stateFlow.update {
                    it.copy(
                        monitors = monitors,
                        selectedMonitor = resolved.selectedId,
                    )
                }
                if (resolved.shouldRequestSelect && resolved.selectedId != null) {
                    sendControl(ControlMessage(type = "monitor.select", monitorId = resolved.selectedId))
                }
                if (monitors.isNotEmpty()) {
                    synchronized(lock) {
                        initialSettingsJob?.cancel()
                        initialSettingsJob = null
                    }
                    sendVideoSettings()
                }
            }
            "video.status" -> mainHandler.post { handleVideoStatus(message) }
            Wire.CONTROL_CURSOR_SHAPE -> {
                // The host pushes the remote OS cursor shape so a controller can
                // tell when the pointer sits on an editable field and raise its
                // own IME without the user toggling keyboard mode first.
                val shape = message.cursor.orEmpty()
                if (stateFlow.value.remoteCursorShape != shape) {
                    stateFlow.update { it.copy(remoteCursorShape = shape) }
                }
            }
            Wire.CONTROL_TEXT_INPUT_FOCUS -> {
                if (message.enabled == true) {
                    stateFlow.update { it.copy(remoteTextInputFocusSeq = it.remoteTextInputFocusSeq + 1L) }
                }
            }
            Wire.CONTROL_SCREEN_LOCK_STATE -> {
                val locked = message.locked == true
                if (!locked) {
                    val clearWarn = warningIsSecureDesktop
                    warningIsSecureDesktop = false
                    if (stateFlow.value.remoteScreenLocked || stateFlow.value.remoteSecureDesktopBlocked || clearWarn) {
                        stateFlow.update {
                            it.copy(
                                remoteScreenLocked = false,
                                remoteSecureDesktopBlocked = false,
                                warning = if (clearWarn) null else it.warning,
                            )
                        }
                    }
                } else if (!stateFlow.value.remoteScreenLocked) {
                    stateFlow.update { it.copy(remoteScreenLocked = true) }
                }
            }
            Wire.CONTROL_AGENT_MODE -> {
                if (message.enabled == true) {
                    enableAgentMode()
                }
            }
            Wire.CONTROL_FILES_MODE -> {
                if (message.enabled == true) {
                    enableFilesMode()
                }
            }
            Wire.CONTROL_FILE_PROGRESS -> {
                fileManagerController.handleControlFileProgress(message)
            }
            Wire.CONTROL_TERMINAL_MODE -> {
                if (message.enabled == true && !agentMode && !filesMode) {
                    if (shellMode) {
                        terminalController.setShellHint(message.message)
                        if (terminalChannelOpen && terminalChannel != null) {
                            terminalController.onChannelOpen()
                        }
                    } else {
                        enableHeadlessMode(shellHint = message.message)
                    }
                }
            }
            "error" -> {
                val errorText = remoteErrorMessage(message)
                if (isFatalRemoteError(message.code, message.message)) {
                    failMessage(errorText)
                } else {
                    if (isTransientDesktopUnavailableError(message.code, message.message)) {
                        transientDesktopWarningActive.set(true)
                    }
                    if (message.code == Wire.ERROR_CODE_FILE_TRANSFER) {
                        val fileErr = message.message?.trim()?.takeIf { it.isNotEmpty() } ?: errorText
                        fileManagerController.onControlFileTransferError(fileErr)
                    }
                    val isSec = isSecureDesktopBlockedError(message.code, message.message)
                    warningIsSecureDesktop = isSec
                    stateFlow.update {
                        it.copy(
                            warning = errorText,
                            remoteSecureDesktopBlocked = if (isSec) true else it.remoteSecureDesktopBlocked,
                        )
                    }
                }
            }
        }
    }

    private fun remoteErrorMessage(message: ControlMessage): String {
        val sasAt = lastSasRequestAtMs
        val sinceSas = if (sasAt > 0L) SystemClock.elapsedRealtime() - sasAt else null
        remoteErrorStringRes(message.code, sinceSas, message.message)?.let { return appContext.getString(it) }
        return message.message?.takeIf { it.isNotBlank() }
            ?: appContext.getString(R.string.session_error_remote_generic)
    }

    private fun sendControl(message: ControlMessage): Boolean {
        if (closed.get() || !stateFlow.value.controlReady) return false
        val json = Wire.json.encodeToString(ControlMessage.serializer(), message)
        val payload = json.toByteArray(Charsets.UTF_8)
        postWebRtc {
            val channel = controlChannel ?: return@postWebRtc
            if (channel.state() == DataChannel.State.OPEN) {
                channel.send(DataChannel.Buffer(ByteBuffer.wrap(payload), false))
            }
        }
        return true
    }

    private fun enableAgentMode() {
        agentMode = true
        headlessMode = false
        shellMode = false
        filesMode = false
        synchronized(lock) {
            initialSettingsJob?.cancel()
            initialSettingsJob = null
        }
        mainHandler.post {
            videoWatchdog?.let { mainHandler.removeCallbacks(it) }
            videoWatchdog = null
        }
        stateFlow.update {
            it.copy(
                agentMode = true,
                headlessMode = false,
                shellMode = false,
                filesMode = false,
            )
        }
        val ch = agentChannel
        if (agentChannelOpen && ch != null) {
            agentController.onChannelOpen()
        }
    }

    private fun enableShellMode(shellHint: String? = null) {
        shellMode = true
        headlessMode = false
        agentMode = false
        filesMode = false
        synchronized(lock) {
            initialSettingsJob?.cancel()
            initialSettingsJob = null
        }
        mainHandler.post {
            videoWatchdog?.let { mainHandler.removeCallbacks(it) }
            videoWatchdog = null
        }
        terminalController.setShellHint(shellHint)
        stateFlow.update {
            it.copy(
                shellMode = true,
                headlessMode = false,
                agentMode = false,
                filesMode = false,
                terminalShell = shellHint?.trim()?.takeIf(String::isNotEmpty) ?: it.terminalShell,
            )
        }
        if (terminalChannelOpen && terminalChannel != null) {
            terminalController.onChannelOpen()
        }
    }

    private fun enableFilesMode() {
        filesMode = true
        headlessMode = false
        agentMode = false
        shellMode = false
        synchronized(lock) {
            initialSettingsJob?.cancel()
            initialSettingsJob = null
        }
        mainHandler.post {
            videoWatchdog?.let { mainHandler.removeCallbacks(it) }
            videoWatchdog = null
        }
        stateFlow.update {
            it.copy(
                filesMode = true,
                headlessMode = false,
                agentMode = false,
                shellMode = false,
            )
        }
    }

    private fun sendFsRaw(payload: ByteArray): Boolean {
        if (closed.get() || !fsChannelOpen || fsChannel == null || payload.size > FileTransferWire.MAX_FS_FRAME_BYTES) {
            return false
        }
        return try {
            webrtcExecutor.execute {
                if (closed.get()) return@execute
                val channel = fsChannel
                val isOpen = channel != null && runCatching { channel.state() == DataChannel.State.OPEN }.getOrDefault(false)
                val sent = if (isOpen) {
                    runCatching { channel!!.send(DataChannel.Buffer(ByteBuffer.wrap(payload), false)) }.getOrDefault(false)
                } else {
                    false
                }
                if (!sent) {
                    val stillOpen = channel != null && runCatching { channel.state() == DataChannel.State.OPEN }.getOrDefault(false)
                    if (!stillOpen) {
                        fsChannelOpen = false
                        fileManagerController.onFsChannelClosed()
                    }
                }
            }
            true
        } catch (_: RejectedExecutionException) {
            fsChannelOpen = false
            fileManagerController.onFsChannelClosed()
            false
        }
    }

    private fun sendFilesBinary(payload: ByteArray): Boolean {
        if (closed.get() || !filesChannelOpen || filesChannel == null) return false
        return try {
            val future = webrtcExecutor.submit<Boolean> {
                if (closed.get()) return@submit false
                val channel = filesChannel ?: return@submit false
                if (runCatching { channel.state() != DataChannel.State.OPEN }.getOrDefault(true)) {
                    filesChannelOpen = false
                    filesBufferedAmount = 0L
                    fileManagerController.onFilesChannelClosed()
                    return@submit false
                }
                val sent = runCatching {
                    channel.send(DataChannel.Buffer(ByteBuffer.wrap(payload), true))
                }.getOrDefault(false)
                filesBufferedAmount = runCatching { channel.bufferedAmount() }.getOrDefault(0L)
                sent
            }
            future.get()
        } catch (_: Throwable) {
            false
        }
    }

    private fun sendAgentRaw(payload: ByteArray): Boolean {
        if (closed.get() || !agentChannelOpen || agentChannel == null || payload.size > Wire.AGENT_MAX_MESSAGE_BYTES) {
            return false
        }
        return try {
            webrtcExecutor.execute {
                if (closed.get()) return@execute
                val channel = agentChannel
                val isOpen = channel != null && runCatching { channel.state() == DataChannel.State.OPEN }.getOrDefault(false)
                val sent = if (isOpen) {
                    runCatching { channel!!.send(DataChannel.Buffer(ByteBuffer.wrap(payload), false)) }.getOrDefault(false)
                } else {
                    false
                }
                if (sent && channel != null) {
                    agentBufferedAmount = runCatching { channel.bufferedAmount() }.getOrDefault(0L)
                }
                if (!sent) {
                    val stillOpen = channel != null && runCatching { channel.state() == DataChannel.State.OPEN }.getOrDefault(false)
                    if (!stillOpen) {
                        agentChannelOpen = false
                        agentBufferedAmount = 0L
                    }
                    agentController.onSendFailed(payload, channelClosed = !stillOpen)
                }
            }
            true
        } catch (_: RejectedExecutionException) {
            agentChannelOpen = false
            agentController.onChannelClosed()
            false
        }
    }

    private fun enableHeadlessMode(shellHint: String? = null) {
        headlessMode = true
        agentMode = false
        shellMode = false
        filesMode = false
        synchronized(lock) {
            initialSettingsJob?.cancel()
            initialSettingsJob = null
        }
        mainHandler.post {
            videoWatchdog?.let { mainHandler.removeCallbacks(it) }
            videoWatchdog = null
        }
        terminalController.setShellHint(shellHint)
        stateFlow.update {
            it.copy(
                headlessMode = true,
                agentMode = false,
                shellMode = false,
                filesMode = false,
                terminalShell = shellHint?.trim()?.takeIf(String::isNotEmpty) ?: it.terminalShell,
            )
        }
        if (terminalChannelOpen && terminalChannel != null) {
            terminalController.onChannelOpen()
        }
    }

    private fun sendTerminalRaw(payload: ByteArray): Boolean {
        if (closed.get() || !terminalChannelOpen || terminalChannel == null) return false
        return try {
            webrtcExecutor.execute {
                if (closed.get()) return@execute
                val channel = terminalChannel
                val isOpen = channel != null && runCatching { channel.state() == DataChannel.State.OPEN }.getOrDefault(false)
                val sent = if (isOpen) {
                    runCatching { channel!!.send(DataChannel.Buffer(ByteBuffer.wrap(payload), false)) }.getOrDefault(false)
                } else {
                    false
                }
                if (!sent) {
                    val stillOpen = channel != null && runCatching { channel.state() == DataChannel.State.OPEN }.getOrDefault(false)
                    if (!stillOpen) {
                        terminalChannelOpen = false
                        terminalController.onChannelClosed()
                    }
                }
            }
            true
        } catch (_: RejectedExecutionException) {
            terminalChannelOpen = false
            terminalController.onChannelClosed()
            false
        }
    }

    private fun syncTerminalStateToUi(tState: TerminalSessionState) {
        val promoteHeadless = shouldPromoteDesktopToHeadlessOnTerminalState(
            shellMode = shellMode,
            agentMode = agentMode,
            filesMode = filesMode,
            state = tState,
        )
        if (promoteHeadless && !headlessMode) {
            headlessMode = true
        }
        stateFlow.update {
            it.copy(
                headlessMode = if (promoteHeadless) true else it.headlessMode,
                terminalLines = tState.lines,
                terminalShell = tState.shell,
                terminalRequestId = tState.requestId,
                terminalShellId = tState.shellId,
                terminalDefaultShell = tState.defaultShell,
                terminalShells = tState.shells,
                canManageShells = tState.canManageShells,
                terminalTitle = tState.title,
                terminalReady = tState.ready,
                terminalExited = tState.exited,
                terminalExitCode = tState.exitCode,
                terminalError = tState.error,
                terminalAppCursorKeys = tState.appCursorKeys,
            )
        }
    }

    private fun sendVideoSettings(codecOverride: VideoCodec? = null) {
        if (headlessMode || agentMode || shellMode || filesMode) return
        val state = stateFlow.value
        val monitor = state.monitors.firstOrNull { it.id == state.selectedMonitor }
        val selectedHeight = when (state.quality.resolution) {
            ResolutionPreset.P720 -> 720
            ResolutionPreset.P1080 -> 1080
            ResolutionPreset.P1440 -> 1440
            ResolutionPreset.P2160 -> 2160
            ResolutionPreset.NATIVE -> monitor?.height ?: 1080
        }
        val nativeHeight = monitor?.height?.takeIf { it > 0 } ?: 1080
        val nativeWidth = monitor?.width?.takeIf { it > 0 } ?: 1920
        val height = min(selectedHeight, nativeHeight)
        val width = computeScaledVideoWidth(nativeWidth, nativeHeight, height)
        val codec = resolveOutgoingVideoSettingsCodec(
            codecOverride = codecOverride,
            preferredCodec = state.quality.codec,
        )
        if (codec == VideoCodec.AUTO && automaticVideoCodec(state.negotiatedVideoCodecs) == null) {
            Log.w("DeskPeerSession", "auto video requested without a VP9/VP8 RTP codec")
            return
        }
        val isTurnActive = forceTurn || state.pathLabel.equals("TURN", ignoreCase = true)
        val effectiveBitrateKbps = resolveEffectiveMaxBitrateKbps(
            isTurn = isTurnActive,
            relayNodeMaxKbps = state.activeTurnMaxKbps,
            p2pBitrateCapMbps = state.quality.maxBitrateMbps,
            relayBitrateCapMbps = state.relayBitrateCapMbps,
        )
        sendControl(
            ControlMessage(
                type = "video.settings",
                video = VideoSettings(
                    fps = state.quality.fps,
                    width = width,
                    height = height,
                    codec = codec.wireValue,
                    maxBitrateKbps = effectiveBitrateKbps.takeIf { it > 0 },
                    hideRemoteCursor = if (hideRemoteCursor) true else null,
                    forceHideRemoteCursor = if (hideRemoteCursor) true else null,
                    encoderSpeed = state.quality.encoderSpeed.wireValue,
                ),
            ),
        )
    }

    private fun sendInput(event: InputEvent): Boolean {
        if (closed.get() || !stateFlow.value.inputReady) return false
        val json = Wire.json.encodeToString(InputEvent.serializer(), event)
        val payload = json.toByteArray(Charsets.UTF_8)
        postWebRtc {
            val channel = inputChannel ?: return@postWebRtc
            if (channel.state() == DataChannel.State.OPEN) {
                channel.send(DataChannel.Buffer(ByteBuffer.wrap(payload), false))
                inputBufferedAmount = channel.bufferedAmount()
            }
        }
        return true
    }

    private fun activePointerBufferedAmount(): Long {
        return if (pointerReady) pointerBufferedAmount else inputBufferedAmount
    }

    private fun currentRemoteDimensions(): Pair<Int, Int> {
        val state = stateFlow.value
        val monitor = state.monitors.firstOrNull { it.id == state.selectedMonitor }
        val w = (state.frameWidth ?: monitor?.width ?: 1920).coerceAtLeast(1)
        val h = (state.frameHeight ?: monitor?.height ?: 1080).coerceAtLeast(1)
        return w to h
    }

    private fun sendPointerMove(x: Double, y: Double) {
        if (closed.get() || !stateFlow.value.inputReady) return
        val (remoteW, remoteH) = currentRemoteDimensions()
        if (!pointerMoveDeduplicator.shouldSend(x, y, remoteW, remoteH)) return
        val seq = pointerSeq.incrementAndGet()
        val event = InputEvent(type = "mouse", action = "move", x = x, y = y, seq = seq)
        val payload = Wire.json.encodeToString(InputEvent.serializer(), event).toByteArray(Charsets.UTF_8)
        postWebRtc {
            val ptr = pointerChannel
            val target = if (ptr != null && ptr.state() == DataChannel.State.OPEN) ptr else inputChannel
            if (target != null && target.state() == DataChannel.State.OPEN) {
                target.send(DataChannel.Buffer(ByteBuffer.wrap(payload), false))
                if (target === ptr) {
                    pointerBufferedAmount = target.bufferedAmount()
                } else {
                    inputBufferedAmount = target.bufferedAmount()
                }
            }
        }
    }

    private fun cancelPendingPointerMove() {
        pointerMoveScheduled = false
        mainHandler.removeCallbacks(pointerMoveRunnable)
    }

    private fun queuePointerMove() {
        val now = SystemClock.uptimeMillis()
        val buffered = activePointerBufferedAmount()
        val waitMs = max(0L, POINTER_MOVE_INTERVAL_MS - (now - lastPointerSentAt))
        if (waitMs == 0L && buffered <= POINTER_BACKPRESSURE_BYTES) {
            cancelPendingPointerMove()
            lastPointerSentAt = now
            sendPointerMove(lastPointerX, lastPointerY)
            return
        }
        if (pointerMoveScheduled) return
        pointerMoveScheduled = true
        val delayMs = if (buffered > POINTER_BACKPRESSURE_BYTES) POINTER_MOVE_INTERVAL_MS else waitMs
        mainHandler.postDelayed(pointerMoveRunnable, delayMs)
    }
    private fun sendMouseButton(button: String, down: Boolean) {
        cancelPendingPointerMove()
        val (remoteW, remoteH) = currentRemoteDimensions()
        pointerMoveDeduplicator.recordSent(lastPointerX, lastPointerY, remoteW, remoteH)
        sendInput(
            InputEvent(
                type = "mouse",
                action = if (down) "down" else "up",
                x = lastPointerX,
                y = lastPointerY,
                button = button,
                seq = pointerSeq.incrementAndGet(),
            ),
        )
    }

    private fun sendKeyEvent(key: String, down: Boolean) {
        sendInput(InputEvent(type = "key", action = if (down) "down" else "up", key = key))
    }

    private fun sendIce(candidate: IceCandidate) {
        scope.launch {
            signal?.send(
                protocolEnvelope(
                    Wire.TYPE_SIGNAL_ICE,
                    sessionId = sessionId,
                    deviceId = localDeviceId,
                    targetDeviceId = target.id,
                    payload = payloadOf(
                        IcePayload(
                            candidate = candidate.sdp,
                            sdpMid = candidate.sdpMid,
                            sdpMLineIndex = candidate.sdpMLineIndex,
                        ),
                    ),
                ),
            )
        }
    }

    private fun collectStats() {
        scope.launch {
            var tick = 0
            while (isActive && !closed.get()) {
                delay(1_000)
                if (closed.get()) break
                tick++
                val periodicLog = tick % 10 == 0
                val statsGen = activeVideoGeneration.get()
                val currentTrackId = activeVideoTrackId
                postWebRtc {
                    val connection = peer ?: return@postWebRtc
                    connection.getStats(object : RTCStatsCollectorCallback {
                        override fun onStatsDelivered(report: RTCStatsReport) {
                            if (closed.get()) return
                            val flattened = report.statsMap.mapValues { (_, stats) ->
                                buildMap(stats.members.size + 2) {
                                    putAll(stats.members)
                                    put("type", stats.type)
                                    put("id", stats.id)
                                }
                            }
                            val parsed = WebRtcStatsParser.parse(flattened, preferredTrackId = currentTrackId)
                            val videoStatsCurrent = !agentMode && !headlessMode && !shellMode && !filesMode && activeVideoGeneration.get() == statsGen
                            if (videoStatsCurrent) {
                                val decoderLabel = VideoStatsPolicy.shortDecoderLabel(parsed.decoderImplementation)
                                if (decoderLabel != null && decoderLabel != lastLoggedDecoder) {
                                    lastLoggedDecoder = decoderLabel
                                    Log.i(
                                        "DeskPeerSession",
                                        "video decoder active codec=${activeVideoCodec.wireValue} track=$currentTrackId decoder=$decoderLabel",
                                    )
                                }
                                if (!stateFlow.value.videoFrameSeen || periodicLog) {
                                    Log.i(
                                        "DeskPeerSession",
                                        "video stats codec=${activeVideoCodec.wireValue} packets=${parsed.packetsReceived} received=${parsed.framesReceived} " +
                                            "decoded=${parsed.framesDecoded} key=${parsed.keyFramesDecoded} " +
                                            "dropped=${parsed.framesDropped} fps=${parsed.fps} res=${parsed.width}x${parsed.height} decoder=$decoderLabel",
                                    )
                                }
                            }
                            val resolvedPathLabel = if (parsed.selectedCandidatePair == null) {
                                if (forceTurn) "TURN" else "P2P"
                            } else {
                                parsed.pathLabel
                            }
                            val resolvedTurnMaxKbps = if (resolvedPathLabel == "TURN" && stateFlow.value.activeTurnMaxKbps == 0) {
                                lastIceCredentials?.let {
                                    resolveActiveTurnMaxKbps(it, selectedTurnHost, preferredTurnNode)
                                } ?: 0
                            } else {
                                stateFlow.value.activeTurnMaxKbps
                            }
                            stateFlow.update {
                                if (!videoStatsCurrent || activeVideoGeneration.get() != statsGen) {
                                    it.copy(
                                        rttMs = parsed.rttMs ?: it.rttMs,
                                        pathLabel = resolvedPathLabel,
                                        activeTurnMaxKbps = if (resolvedPathLabel == "TURN" && it.activeTurnMaxKbps == 0) resolvedTurnMaxKbps else it.activeTurnMaxKbps,
                                    )
                                } else {
                                    val decoderLabel = VideoStatsPolicy.shortDecoderLabel(parsed.decoderImplementation)
                                    val nextFps = parsed.fps?.takeIf { f -> it.videoFrameSeen || f > 0 } ?: it.fps
                                    it.copy(
                                        fps = nextFps,
                                        frameWidth = parsed.width?.takeIf { w -> w > 0 } ?: it.frameWidth,
                                        frameHeight = parsed.height?.takeIf { h -> h > 0 } ?: it.frameHeight,
                                        packetsReceived = parsed.packetsReceived ?: it.packetsReceived,
                                        framesReceived = parsed.framesReceived ?: it.framesReceived,
                                        framesDecoded = parsed.framesDecoded ?: it.framesDecoded,
                                        framesDropped = parsed.framesDropped ?: it.framesDropped,
                                        decoderImplementation = decoderLabel ?: it.decoderImplementation,
                                        rttMs = parsed.rttMs ?: it.rttMs,
                                        pathLabel = resolvedPathLabel,
                                        activeTurnMaxKbps = if (resolvedPathLabel == "TURN" && it.activeTurnMaxKbps == 0) resolvedTurnMaxKbps else it.activeTurnMaxKbps,
                                    )
                                }
                            }
                        }
                    })
                }
            }
        }
    }

    private fun handleRemoteVideoTrack(receiver: RtpReceiver?, track: MediaStreamTrack?) {
        val video = track as? VideoTrack ?: return
        val receiverCodec = receiver?.parameters?.codecs.orEmpty()
            .firstNotNullOfOrNull { VideoCodec.fromRtpName(it.name) }
        val trackCodec = VideoCodec.fromWire(video.id().removePrefix("screen-"))
        val codec = trackCodec ?: receiverCodec ?: return
        Log.i(
            "DeskPeerSession",
            "remote track id=${video.id()} receiverCodecs=" +
                receiver?.parameters?.codecs.orEmpty().joinToString { it.name.orEmpty() } +
                " resolved=${codec.wireValue}",
        )
        mainHandler.post {
            if (closed.get()) return@post
            val existing = remoteVideoTracks[codec]
            if (existing != null && existing.id() == video.id()) return@post
            if (existing != null) {
                if (activeVideoTrack === existing) {
                    detachActiveRendererSink()
                    activeVideoTrack = null
                    activeVideoTrackId = null
                }
            }
            remoteVideoTracks[codec] = video
            Log.i("DeskPeerSession", "remote ${codec.wireValue} track ready")
            val attachUnconstrainedFallback = activeVideoTrack == null &&
                activeVideoCodec !in remoteVideoTracks &&
                stateFlow.value.negotiatedVideoCodecs.size == 1
            if (attachUnconstrainedFallback) {
                stateFlow.update { current ->
                    if (codec in current.negotiatedVideoCodecs) {
                        current
                    } else {
                        current.copy(negotiatedVideoCodecs = listOf(codec))
                    }
                }
            }
            if (activeVideoCodec == codec || attachUnconstrainedFallback) {
                activateVideoCodec(codec, forceNewGeneration = true)
            }
        }
    }

    private fun handleVideoStatus(message: ControlMessage) {
        if (closed.get()) return
        val unsupportedCodec = listOfNotNull(message.codec, message.video?.codec)
            .firstOrNull { value ->
                value.isNotBlank() &&
                    !value.equals("auto", ignoreCase = true) &&
                    VideoCodec.fromWire(value) == null
            }
        val unsupportedTransport = message.transport?.takeIf { value ->
            value.isNotBlank() && VideoCodec.fromTransport(value) == null
        }
        if (unsupportedCodec != null || unsupportedTransport != null) {
            Log.w(
                "DeskPeerSession",
                "agent reported unsupported video codec=$unsupportedCodec transport=$unsupportedTransport",
            )
            failMessage(appContext.getString(R.string.session_error_unsupported_video_transport))
            return
        }
        val statusCodecs = message.codecs.orEmpty()
            .mapNotNull { VideoCodec.fromWire(it) }
            .filter { it in localVideoCodecs }
            .distinct()
        val reported = (
            VideoCodec.fromWire(message.codec)?.takeIf { it != VideoCodec.AUTO }
                ?: VideoCodec.fromTransport(message.transport)?.takeIf { it != VideoCodec.AUTO }
                ?: VideoCodec.fromWire(message.video?.codec)?.takeIf { it != VideoCodec.AUTO }
            )
        val statusHwEncoders = message.videoCaps?.hardwareEncoders.orEmpty()
            .mapNotNull { VideoCodec.fromWire(it)?.takeIf { c -> c.isRtp } }
            .distinct()
        stateFlow.update {
            val base = it.copy(
                negotiatedVideoCodecs = statusCodecs.ifEmpty { it.negotiatedVideoCodecs },
                remoteHardwareEncoders = statusHwEncoders.ifEmpty { it.remoteHardwareEncoders },
                transport = reported?.transport ?: it.transport,
                activeEncoderSpeed = EncoderSpeed.fromWireActive(message.video?.encoderSpeedActive),
            )
            VideoStatsPolicy.mergeVideoStatusMetrics(
                current = base,
                reportedFps = message.video?.fps,
                reportedWidth = message.video?.width,
                reportedHeight = message.video?.height,
            )
        }
        if (reported != null) {
            if (autoCodecRequested) {
                val decision = resolveAutoVideoStatusDecision(
                    reported = reported,
                    negotiated = stateFlow.value.negotiatedVideoCodecs,
                )
                if (decision == null) {
                    failMessage(buildNoRtpCodecMessage(lastAgentVideoCodecs, stateFlow.value.negotiatedVideoCodecs))
                    return
                }
                lastReportedVideoCodec = reported
                pendingCodecSwitch = null
                pendingCodecSwitchPrevious = null
                val targetCodec = decision.activateCodec
                activateVideoCodec(
                    targetCodec,
                    forceNewGeneration = targetCodec != activeVideoCodec || (targetCodec.isRtp && activeVideoTrack == null),
                )
            } else {
                lastReportedVideoCodec = reported
                val pending = pendingCodecSwitch
                if (pending != null) {
                    if (reported == pending) {
                        pendingCodecSwitch = null
                        pendingCodecSwitchPrevious = null
                    } else if (
                        shouldIgnoreStalePendingCodecStatus(
                            reported = reported,
                            pending = pending,
                            previous = pendingCodecSwitchPrevious,
                            statusCodecs = statusCodecs,
                            elapsedMs = SystemClock.uptimeMillis() - pendingCodecSwitchAtMs,
                        )
                    ) {
                        return
                    } else {
                        pendingCodecSwitch = null
                        pendingCodecSwitchPrevious = null
                    }
                }
                applyReportedVideoCodec(reported)
            }
        }
    }

    private fun applyReportedVideoCodec(reported: VideoCodec) {
        val previous = activeVideoCodec
        val changed = reported != previous
        activateVideoCodec(
            reported,
            forceNewGeneration = changed || (reported.isRtp && activeVideoTrack == null),
        )
        if (!changed) return
        stateFlow.update {
            val fallbackNotice = if (previous.isRtp) {
                stickyWarning = true
                appContext.getString(
                    R.string.session_codec_fallback_notice,
                    previous.hudLabel,
                    reported.hudLabel,
                ).also { msg -> stickyWarningMessage = msg }
            } else {
                if (stickyWarning) stickyWarningMessage else null
            }
            it.copy(
                quality = it.quality.copy(codec = reported),
                warning = fallbackNotice,
            )
        }
    }

    private fun activateVideoCodec(codec: VideoCodec, forceNewGeneration: Boolean = false) {
        if (closed.get()) return
        val shouldRearm = codec != activeVideoCodec ||
            forceNewGeneration ||
            (codec.isRtp && activeVideoTrack == null && videoWatchdog == null)
        if (!shouldRearm) return

        detachActiveRendererSink()
        videoWatchdog?.let { mainHandler.removeCallbacks(it) }
        videoWatchdog = null
        activeVideoTrack = null
        activeVideoTrackId = null
        if (codec != activeVideoCodec) {
            watchdogRetryCount = 0
        }
        activeVideoCodec = codec
        val generation = activeVideoGeneration.incrementAndGet()
        fallbackRequestedGeneration = -1L

        stateFlow.update {
            it.copy(
                videoCodec = codec,
                transport = codec.transport.ifEmpty { null },
                fps = null,
                packetsReceived = null,
                framesReceived = null,
                framesDecoded = null,
                framesDropped = null,
                decoderImplementation = null,
                videoFrameSeen = false,
            )
        }
        if (!codec.isRtp) return

        val track = remoteVideoTracks[codec]
        activeVideoTrack = track
        activeVideoTrackId = track?.id()
        renderer?.resetFirstFrame()
        attachActiveRendererSink()
        scheduleVideoWatchdog(codec, generation)
    }

    private fun attachActiveRendererSink() {
        if (activeRendererSink != null || !activeVideoCodec.isRtp) return
        val track = activeVideoTrack ?: return
        val target = renderer ?: return
        val sink = RendererFrameSink(
            track = track,
            codec = activeVideoCodec,
            generation = activeVideoGeneration.get(),
            target = target,
        )
        activeRendererSink = sink
        track.addSink(sink)
    }

    private fun detachActiveRendererSink() {
        val sink = activeRendererSink ?: return
        activeRendererSink = null
        runCatching { sink.track.removeSink(sink) }
    }

    private fun restartActiveRendererGeneration() {
        if (!activeVideoCodec.isRtp) return
        detachActiveRendererSink()
        videoWatchdog?.let { mainHandler.removeCallbacks(it) }
        videoWatchdog = null
        val generation = activeVideoGeneration.incrementAndGet()
        fallbackRequestedGeneration = -1L
        stateFlow.update { it.copy(videoFrameSeen = false) }
        renderer?.resetFirstFrame()
        attachActiveRendererSink()
        scheduleVideoWatchdog(activeVideoCodec, generation)
    }

    fun onHostPause() {
        hostPaused = true
        mainHandler.post {
            videoWatchdog?.let { mainHandler.removeCallbacks(it) }
            videoWatchdog = null
            detachActiveRendererSink()
        }
    }

    fun onHostResume() {
        hostPaused = false
        mainHandler.post {
            if (closed.get() || headlessMode || agentMode || shellMode || filesMode) return@post
            val current = stateFlow.value
            if (current.phase == SessionPhase.CONNECTED && current.controlReady) {
                if (renderer?.isAvailable == true) {
                    attachActiveRendererSink()
                } else {
                    restartActiveRendererGeneration()
                }
                sendVideoSettings()
            } else {
                attachActiveRendererSink()
            }
        }
    }

    fun setAppBackgrounded(backgrounded: Boolean) {
        if (closed.get()) return
        if (backgrounded) {
            synchronized(lock) {
                backgroundPolicy.onEnterBackground()
                disconnectGraceJob?.cancel()
                disconnectGraceJob = null
            }
            postWebRtc {
                runCatching { activeVideoTrack?.setEnabled(false) }
            }
            runOnMain {
                videoWatchdog?.let { mainHandler.removeCallbacks(it) }
                videoWatchdog = null
                detachActiveRendererSink()
            }
            return
        }
        val peerConnected = (
            latestPeerState == PeerConnection.PeerConnectionState.CONNECTED ||
                latestIceState == PeerConnection.IceConnectionState.CONNECTED ||
                latestIceState == PeerConnection.IceConnectionState.COMPLETED
            ) &&
            (!agentMode || agentChannel == null || agentChannelOpen) &&
            (!(shellMode || headlessMode) || terminalChannel == null || terminalChannelOpen) &&
            (!filesMode || fsChannel == null || fsChannelOpen) &&
            (!filesMode || filesChannel == null || filesChannelOpen)
        val action = synchronized(lock) {
            backgroundPolicy.onEnterForeground(peerConnected)
        }
        when (action) {
            ForegroundResumeAction.NONE -> Unit
            ForegroundResumeAction.RESUME_IN_PLACE -> {
                if (agentMode) {
                    if (agentChannelOpen && agentChannel != null) {
                        agentController.onChannelOpen()
                    } else {
                        agentController.onChannelClosed()
                    }
                    return
                }
                if (shellMode || headlessMode) {
                    if (terminalChannelOpen && terminalChannel != null) {
                        terminalController.onChannelOpen()
                    } else {
                        terminalController.onChannelClosed()
                    }
                    return
                }
                if (filesMode) {
                    return
                }
                postWebRtc {
                    runCatching { activeVideoTrack?.setEnabled(true) }
                }
                runOnMain {
                    if (closed.get() || hostPaused) return@runOnMain
                    if (renderer?.isAvailable == true) {
                        attachActiveRendererSink()
                    } else {
                        restartActiveRendererGeneration()
                    }
                    sendVideoSettings()
                }
            }
            ForegroundResumeAction.RECONNECT_SESSION -> {
                val callback = onForegroundReconnectNeeded
                if (callback != null) {
                    runOnMain {
                        if (!closed.get()) {
                            callback()
                        }
                    }
                } else {
                    failAfterBackgroundDrop()
                }
            }
        }
    }

    fun failAfterBackgroundDrop() {
        val msg = appContext.getString(
            if (forceTurn) R.string.session_error_webrtc_failed else R.string.session_error_p2p_failed,
        ) + if (forceTurn) "" else p2pDiagSuffix()
        failMessage(msg, canRetryWithTurn = !forceTurn)
    }

    private fun canArmVideoWatchdog(): Boolean {
        val current = stateFlow.value
        return !closed.get() &&
            !headlessMode &&
            !agentMode &&
            !shellMode &&
            !filesMode &&
            !hostPaused &&
            current.phase == SessionPhase.CONNECTED &&
            renderer != null &&
            current.controlReady
    }

    private fun maybeArmVideoWatchdog() {
        if (closed.get() ||
            !activeVideoCodec.isRtp ||
            stateFlow.value.videoFrameSeen ||
            videoWatchdog != null ||
            !canArmVideoWatchdog()
        ) {
            return
        }
        scheduleVideoWatchdog(activeVideoCodec, activeVideoGeneration.get())
    }

    private fun scheduleVideoWatchdog(
        codec: VideoCodec,
        generation: Long,
        delayMs: Long = videoFirstFrameTimeout(codec),
    ) {
        if (!codec.isRtp || !canArmVideoWatchdog()) return
        videoWatchdog?.let { mainHandler.removeCallbacks(it) }
        videoWatchdogCodec = codec
        videoWatchdogGeneration = generation
        val runnable = Runnable {
            if (closed.get() ||
                activeVideoCodec != codec ||
                activeVideoGeneration.get() != generation ||
                videoWatchdogCodec != codec ||
                videoWatchdogGeneration != generation
            ) {
                return@Runnable
            }
            videoWatchdog = null
            if (fallbackRequestedGeneration == generation) return@Runnable
            if (shouldDeferCodecStallWatchdog(transientDesktopWarningActive.get())) {
                scheduleVideoWatchdog(codec, generation, delayMs = 4_000L)
                return@Runnable
            }
            val target = nextVideoCodecFallback(codec, stateFlow.value.negotiatedVideoCodecs)
            if (target == null) {
                if (watchdogRetryCount == 0) {
                    watchdogRetryCount += 1
                    Log.w(
                        "DeskPeerSession",
                        "${codec.wireValue} produced no first frame; retrying settings before failing",
                    )
                    sendVideoSettings(codecOverride = codec)
                    scheduleVideoWatchdog(codec, generation)
                    return@Runnable
                }
                val warning = appContext.getString(
                    R.string.session_error_video_codec_stopped,
                    codec.hudLabel,
                )
                Log.w(
                    "DeskPeerSession",
                    "${codec.wireValue} produced no first frame and has no RTP fallback",
                )
                failMessage(warning)
                return@Runnable
            }
            val sent = sendControl(
                ControlMessage(
                    type = "video.fallback",
                    codec = target.wireValue,
                    message = "Android ${codec.wireValue} produced no first frame",
                ),
            )
            if (!sent) {
                scheduleVideoWatchdog(codec, generation, delayMs = 1_000)
                return@Runnable
            }
            fallbackRequestedGeneration = generation
            autoCodecRequested = false
            pendingCodecSwitch = target
            pendingCodecSwitchPrevious = codec
            pendingCodecSwitchAtMs = SystemClock.uptimeMillis()
            Log.w(
                "DeskPeerSession",
                "${codec.wireValue} produced no first frame; requesting ${target.wireValue}",
            )
            stateFlow.update {
                val warning = appContext.getString(
                    R.string.session_codec_stalled,
                    codec.hudLabel,
                    target.hudLabel,
                )
                it.copy(
                    quality = it.quality.copy(codec = target),
                    warning = warning,
                    statusDetail = warning,
                )
            }
            activateVideoCodec(target, forceNewGeneration = true)
        }
        videoWatchdog = runnable
        mainHandler.postDelayed(runnable, delayMs)
    }

    private fun onVideoFrameSeen(codec: VideoCodec, generation: Long) {
        if (closed.get() ||
            activeVideoCodec != codec ||
            activeVideoGeneration.get() != generation
        ) {
            return
        }
        videoWatchdog?.let { mainHandler.removeCallbacks(it) }
        videoWatchdog = null
        watchdogRetryCount = 0
        transientDesktopWarningActive.set(false)
        Log.i("DeskPeerSession", "${codec.wireValue} produced its first frame (generation=$generation)")
        stateFlow.update {
            if (it.statusDetail.isBlank() && it.warning == null) {
                it.copy(videoFrameSeen = true)
            } else {
                val nextWarning = if (stickyWarning) stickyWarningMessage else null
                it.copy(
                    statusDetail = appContext.getString(R.string.session_status_connected),
                    warning = nextWarning,
                    videoFrameSeen = true,
                )
            }
        }
    }

    private fun videoFirstFrameTimeout(codec: VideoCodec): Long = videoFirstFrameWatchdogTimeoutMs(codec)

    private inner class RendererFrameSink(
        val track: VideoTrack,
        private val codec: VideoCodec,
        private val generation: Long,
        private val target: TextureViewRenderer,
    ) : VideoSink {
        override fun onFrame(frame: VideoFrame) {
            if (closed.get() || activeRendererSink !== this) {
                return
            }
            if (transientDesktopWarningActive.compareAndSet(true, false)) {
                mainHandler.post {
                    if (!closed.get()) {
                        stateFlow.update {
                            val nextWarning = if (stickyWarning) stickyWarningMessage else null
                            it.copy(warning = nextWarning)
                        }
                    }
                }
            }
            try {
                target.onFrame(frame)
            } catch (error: Throwable) {
                Log.w("DeskPeerSession", "renderer rejected ${codec.wireValue} frame", error)
            }
        }
    }

    private fun releaseEglBaseIfUnused() {
        if (!closed.get() || renderer != null || !factoryDisposed.get()) return
        val egl = eglBase ?: return
        eglBase = null
        runCatching { egl.release() }
    }

    private val peerObserver = object : PeerConnection.Observer {
        override fun onSignalingChange(state: PeerConnection.SignalingState) = Unit

        override fun onIceConnectionChange(state: PeerConnection.IceConnectionState) {
            Log.i("DeskPeerSession", "ICE connection state=$state")
            latestIceState = state
            if (state == PeerConnection.IceConnectionState.CONNECTED || state == PeerConnection.IceConnectionState.COMPLETED) {
                synchronized(lock) {
                    backgroundPolicy.markConnected()
                    p2pIceGraceJob?.cancel()
                    p2pIceGraceJob = null
                    peerPunchJobs.forEach { it.cancel() }
                    peerPunchJobs.clear()
                }
            } else if (state == PeerConnection.IceConnectionState.FAILED) {
                val decision = synchronized(lock) {
                    backgroundPolicy.onTransportEvent(SessionTransportEvent.FAILED)
                }
                if (decision == BackgroundTransportDecision.DEFER_UNTIL_FOREGROUND) {
                    stateFlow.update {
                        it.copy(warning = appContext.getString(R.string.session_status_reconnecting_network))
                    }
                    return
                }
                val msg = appContext.getString(
                    if (forceTurn) R.string.session_error_webrtc_failed else R.string.session_error_p2p_failed,
                ) + if (forceTurn) "" else p2pDiagSuffix()
                if (!forceTurn && !everConnected.get()) {
                    handleP2PIceFailure(msg)
                } else {
                    failMessage(msg, canRetryWithTurn = !forceTurn)
                }
            }
        }

        override fun onIceConnectionReceivingChange(receiving: Boolean) = Unit
        override fun onIceGatheringChange(state: PeerConnection.IceGatheringState) = Unit

        override fun onIceCandidate(candidate: IceCandidate) {
            if (!isIceCandidateAllowed(candidate.sdp, forceTurn)) {
                Log.d("DeskPeerSession", "ignoring local ICE candidate: ${candidate.sdp}")
                return
            }
            val prioritizedSdp = IceIpv6Policy.prioritizeIceCandidateSdp(candidate.sdp)
            val prioritized = if (prioritizedSdp == candidate.sdp) {
                candidate
            } else {
                IceCandidate(candidate.sdpMid, candidate.sdpMLineIndex, prioritizedSdp)
            }
            if (PeerNatPunchPlanner.isSrflxCandidate(prioritized.sdp)) {
                localSrflxCount.incrementAndGet()
            }
            Log.i("DeskPeerSession", "local ICE candidate: ${prioritized.sdp}")
            val shouldSend = synchronized(lock) {
                if (offerSent) true else {
                    localIceQueue += prioritized
                    false
                }
            }
            if (shouldSend) sendIce(prioritized)
        }

        override fun onIceCandidatesRemoved(candidates: Array<out IceCandidate>) = Unit
        override fun onAddStream(stream: MediaStream) = Unit
        override fun onRemoveStream(stream: MediaStream) = Unit
        override fun onDataChannel(channel: DataChannel?) = Unit
        override fun onRenegotiationNeeded() = Unit

        override fun onConnectionChange(newState: PeerConnection.PeerConnectionState) {
            Log.i("DeskPeerSession", "PeerConnection state=$newState")
            latestPeerState = newState
            if (closed.get()) return
            when (newState) {
                PeerConnection.PeerConnectionState.CONNECTED -> {
                    everConnected.set(true)
                    synchronized(lock) {
                        backgroundPolicy.onTransportEvent(SessionTransportEvent.CONNECTED)
                        negotiationTimeoutJob?.cancel()
                        negotiationTimeoutJob = null
                        disconnectGraceJob?.cancel()
                        disconnectGraceJob = null
                        p2pIceGraceJob?.cancel()
                        p2pIceGraceJob = null
                        peerPunchJobs.forEach { it.cancel() }
                        peerPunchJobs.clear()
                    }
                    stateFlow.update {
                        it.copy(
                            phase = SessionPhase.CONNECTED,
                            everConnected = true,
                            reconnectingAgent = false,
                            statusDetail = appContext.getString(R.string.session_status_connected),
                            warning = if (stickyWarning) stickyWarningMessage else null,
                        )
                    }
                    mainHandler.post { maybeArmVideoWatchdog() }
                }
                PeerConnection.PeerConnectionState.DISCONNECTED -> {
                    val decision = synchronized(lock) {
                        backgroundPolicy.onTransportEvent(SessionTransportEvent.DISCONNECTED)
                    }
                    stateFlow.update {
                        it.copy(warning = appContext.getString(R.string.session_status_reconnecting_network))
                    }
                    if (decision == BackgroundTransportDecision.DEFER_UNTIL_FOREGROUND) {
                        return
                    }
                    synchronized(lock) {
                        if (closed.get()) return
                        disconnectGraceJob?.cancel()
                        disconnectGraceJob = scope.launch {
                            delay(12_000)
                            if (!closed.get() && latestPeerState != PeerConnection.PeerConnectionState.CONNECTED) {
                                failMessage(
                                    appContext.getString(
                                        if (forceTurn) R.string.session_error_webrtc_failed else R.string.session_error_p2p_failed,
                                    ) + if (forceTurn) "" else p2pDiagSuffix(),
                                    canRetryWithTurn = !forceTurn,
                                )
                            }
                        }
                    }
                }
                PeerConnection.PeerConnectionState.FAILED -> {
                    val decision = synchronized(lock) {
                        backgroundPolicy.onTransportEvent(SessionTransportEvent.FAILED)
                    }
                    if (decision == BackgroundTransportDecision.DEFER_UNTIL_FOREGROUND) {
                        stateFlow.update {
                            it.copy(warning = appContext.getString(R.string.session_status_reconnecting_network))
                        }
                        return
                    }
                    val msg = appContext.getString(
                        if (forceTurn) R.string.session_error_webrtc_failed else R.string.session_error_p2p_failed,
                    ) + if (forceTurn) "" else p2pDiagSuffix()
                    if (!forceTurn && !everConnected.get()) {
                        handleP2PIceFailure(msg)
                    } else {
                        failMessage(msg, canRetryWithTurn = !forceTurn)
                    }
                }
                PeerConnection.PeerConnectionState.CLOSED -> {
                    val decision = synchronized(lock) {
                        backgroundPolicy.onTransportEvent(SessionTransportEvent.CLOSED)
                    }
                    if (decision == BackgroundTransportDecision.DEFER_UNTIL_FOREGROUND) {
                        return
                    }
                    if (!closed.get() && stateFlow.value.phase != SessionPhase.ERROR) {
                        stateFlow.update {
                            it.copy(
                                phase = SessionPhase.ENDED,
                                everConnected = everConnected.get(),
                                reconnectingAgent = false,
                                statusDetail = appContext.getString(R.string.session_status_closed),
                            )
                        }
                    }
                }
                else -> Unit
            }
        }

        override fun onAddTrack(receiver: RtpReceiver?, streams: Array<out MediaStream>?) {
            handleRemoteVideoTrack(receiver, receiver?.track())
        }

        override fun onTrack(transceiver: RtpTransceiver?) {
            handleRemoteVideoTrack(transceiver?.receiver, transceiver?.receiver?.track())
        }
    }

    private fun canMouse(): Boolean {
        val state = stateFlow.value
        return state.phase == SessionPhase.CONNECTED && state.permissions.screen && state.permissions.mouse
    }

    private fun canKeyboard(): Boolean {
        val state = stateFlow.value
        return state.phase == SessionPhase.CONNECTED && state.permissions.screen && state.permissions.keyboard
    }

    private fun formatRemoteSessionError(rawMessage: String?, fallbackRes: Int): String {
        val trimmed = rawMessage?.trim().orEmpty()
        return when (SessionErrorClassifier.classify(trimmed)) {
            SessionErrorKind.TARGET_OFFLINE -> appContext.getString(R.string.session_error_target_offline)
            SessionErrorKind.SIGNATURE_VERIFICATION_FAILED -> appContext.getString(R.string.session_error_signature_verification_failed)
            SessionErrorKind.LOCAL_IDENTITY_INVALID -> appContext.getString(R.string.session_error_local_identity_invalid)
            SessionErrorKind.TARGET_KEY_MISSING -> appContext.getString(R.string.session_error_missing_key)
            SessionErrorKind.REMOTE_AUTH_EXPIRED -> appContext.getString(R.string.session_error_remote_auth_expired)
            SessionErrorKind.OTHER -> trimmed.ifEmpty { appContext.getString(fallbackRes) }
        }
    }

    private fun maybeSchedulePeerSequentialPunch(sdpMid: String?, sdpMLineIndex: Int, candidateSdp: String) {
        if (forceTurn || closed.get() || everConnected.get()) return
        val remoteIp = PeerNatPunchPlanner.extractPublicIpv4FromSrflx(candidateSdp) ?: return
        val scheduled = synchronized(lock) {
            if (closed.get() || everConnected.get() || remoteIp in punchedPeerIps || punchedPeerIps.size >= PeerNatPunchPlanner.MAX_PUNCH_PEER_IPS) {
                null
            } else {
                val targetIdx = punchedPeerIps.size
                val waves = PeerNatPunchPlanner.planPeerPunchWaves(
                    localNatType = localNatResult.type,
                    peerNatType = peerNatType,
                    peerNatPortStep = peerNatPortStep,
                    candidateSdp = candidateSdp,
                    sdpMid = sdpMid,
                    sdpMLineIndex = sdpMLineIndex,
                    targetIpIndex = targetIdx,
                )
                if (waves.isEmpty()) {
                    null
                } else {
                    punchedPeerIps.add(remoteIp)
                    val job = scope.launch {
                        val startedAt = SystemClock.uptimeMillis()
                        for ((idx, wave) in waves.withIndex()) {
                            val waitMs = wave.delayMs - (SystemClock.uptimeMillis() - startedAt)
                            if (waitMs > 0L) delay(waitMs)
                            if (closed.get() || everConnected.get()) return@launch
                            postWebRtc {
                                val activePeer = peer ?: return@postWebRtc
                                if (closed.get() || everConnected.get()) return@postWebRtc
                                Log.i(
                                    "DeskPeerSession",
                                    "injecting ${wave.candidates.size} peer-punch srflx candidates (ip=$remoteIp wave=${idx + 1})",
                                )
                                wave.candidates.forEach { syn ->
                                    activePeer.addIceCandidate(IceCandidate(syn.sdpMid, syn.sdpMLineIndex, syn.candidateSdp))
                                }
                            }
                        }
                    }
                    peerPunchJobs += job
                    waves.size to waves.sumOf { it.candidates.size }
                }
            }
        }
        if (scheduled != null) {
            Log.i(
                "DeskPeerSession",
                "scheduled peer punch for $remoteIp (localNat=${localNatResult.type} peerNat=$peerNatType step=$peerNatPortStep waves=${scheduled.first} total=${scheduled.second})",
            )
        }
    }

    private fun p2pDiagSuffix(): String {
        if (forceTurn) return ""
        val nat = localNatResult
        return PeerNatPunchPlanner.formatP2PDiagnosticSuffix(
            localNat = nat.type,
            peerNat = peerNatType,
            localSrflx = localSrflxCount.get().toInt(),
            remoteSrflx = remoteSrflxCount.get().toInt(),
            multiIp = nat.isMultiIp,
        )
    }

    private fun handleP2PIceFailure(reasonMessage: String) {
        if (closed.get() || fatalHandled.get()) return
        val remaining = remainingP2PPunchGraceMs(
            forceTurn = forceTurn,
            everConnected = everConnected.get(),
            remoteAnswerAtMs = remoteDescriptionReadyAtMs,
            nowMs = SystemClock.uptimeMillis(),
        )
        if (remaining <= 0L) {
            failMessage(reasonMessage, canRetryWithTurn = !forceTurn)
            return
        }
        Log.i(
            "DeskPeerSession",
            "ICE reported failure during P2P punch grace (${remaining}ms remaining); waiting for hole-punch completion",
        )
        synchronized(lock) {
            if (closed.get() || p2pIceGraceJob != null) return
            p2pIceGraceJob = scope.launch {
                delay(remaining)
                val shouldFail = !closed.get() &&
                    !everConnected.get() &&
                    latestPeerState != PeerConnection.PeerConnectionState.CONNECTED &&
                    latestIceState != PeerConnection.IceConnectionState.CONNECTED &&
                    latestIceState != PeerConnection.IceConnectionState.COMPLETED
                if (shouldFail) {
                    failMessage(reasonMessage, canRetryWithTurn = !forceTurn)
                }
            }
        }
    }

    private fun fail(error: Throwable) {
        Log.w("DeskPeerSession", "session failed", error)
        val message = (error as? SessionSetupException)?.message?.takeIf { it.isNotBlank() }
            ?: appContext.getString(R.string.session_error_start_generic)
        failMessage(message)
    }

    private fun failMessage(message: String, canRetryWithTurn: Boolean = false) {
        if (closed.get() || !fatalHandled.compareAndSet(false, true)) return
        val hasAnswer = synchronized(lock) { remoteDescriptionReady }
        val allowAutoRetryP2P = canRetryWithTurn &&
            !forceTurn &&
            !guest &&
            requestMode != Wire.MODE_ATTENDED &&
            !everConnected.get() &&
            hasAnswer
        stateFlow.update {
            it.copy(
                phase = SessionPhase.ERROR,
                error = message,
                statusDetail = message,
                everConnected = everConnected.get(),
                reconnectingAgent = false,
                canRetryWithTurn = canRetryWithTurn,
                canAutoRetryP2P = allowAutoRetryP2P,
            )
        }
        close(userInitiated = false)
    }

    private fun copyBytes(source: ByteBuffer): ByteArray {
        val duplicate = source.duplicate()
        val bytes = ByteArray(duplicate.remaining())
        duplicate.get(bytes)
        return bytes
    }

    private fun copyBytesWithLimit(source: ByteBuffer, maxBytes: Int): ByteArray? {
        val duplicate = source.duplicate()
        val size = duplicate.remaining()
        if (size < 0 || size > maxBytes) return null
        val bytes = ByteArray(size)
        duplicate.get(bytes)
        return bytes
    }

    private inline fun <reified T> decode(envelope: Envelope): T? {
        val payload = envelope.payload ?: return null
        return runCatching { Wire.json.decodeFromString<T>(payload.toString()) }.getOrNull()
    }

    private fun simpleSdpObserver(
        onSetSuccess: () -> Unit = {},
        onSetFailure: (String) -> Unit = {},
        onCreateSuccess: (SessionDescription) -> Unit = {},
        onCreateFailure: (String) -> Unit = {},
    ): SdpObserver {
        return object : SdpObserver {
            override fun onCreateSuccess(description: SessionDescription) = onCreateSuccess(description)
            override fun onSetSuccess() = onSetSuccess()
            override fun onCreateFailure(error: String) = onCreateFailure(error)
            override fun onSetFailure(error: String) = onSetFailure(error)
        }
    }

    private companion object {
        val natWarmupScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        const val POINTER_MOVE_INTERVAL_MS = 8L
        const val POINTER_BACKPRESSURE_BYTES = 16L * 1024L
    }
    private object WebRtcRuntime {
        @Volatile
        private var initialized = false

        fun initialize(context: Context) {
            if (initialized) return
            synchronized(this) {
                if (initialized) return
                PeerConnectionFactory.initialize(
                    PeerConnectionFactory.InitializationOptions.builder(context)
                        .setFieldTrials(WEBRTC_ZERO_PLAYOUT_DELAY_FIELD_TRIAL)
                        .setEnableInternalTracer(false)
                        .createInitializationOptions(),
                )
                initialized = true
            }
        }
    }
}
