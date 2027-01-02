import DeskPeerCore
import Foundation
import UIKit
import WebRTC

public enum SessionPhase: Equatable, Sendable {
    case connecting
    case waitingApproval
    case negotiating
    case connected
    case ended
    case error
}

public struct SessionUiState: Equatable, Sendable {
    public var targetName: String
    public var targetPlatform: String = "unknown"
    public var phase: SessionPhase = .connecting
    public var statusDetail: String = L10n.t("正在连接信令…")
    public var error: String?
    public var warning: String?
    public var canRetryWithTurn: Bool = false
    public var canAutoRetryP2P: Bool = false
    public var permissions: Permissions
    public var monitors: [MonitorInfo] = []
    public var selectedMonitor: Int?
    public var selectedCodecPreference: VideoCodec = .auto
    public var videoCodec: VideoCodec = .auto
    public var negotiatedVideoCodecs: [VideoCodec] = []
    public var remoteHardwareEncoders: [VideoCodec] = []
    public var requestedFps: Int = 60
    public var resolutionPreset: ResolutionPreset = .native
    public var bitrateCapMbps: Int = 0
    public var relayBitrateCapMbps: Int = 0
    public var activeTurnMaxKbps: Int = 0
    public var encoderSpeed: EncoderSpeed = .auto
    public var activeEncoderSpeed: EncoderSpeed?
    public var fps: Int?
    public var frameWidth: Int?
    public var frameHeight: Int?
    public var framesReceived: Int64?
    public var framesDecoded: Int64?
    public var framesDropped: Int64?
    public var decoderImplementation: String?
    public var videoFrameSeen: Bool = false
    /// Remote host cursor shape; `"text"` means the pointer is over an input field.
    public var remoteCursorShape: String = ""
    /// Monotonic pulse incremented when the host confirms an editable text field gained focus after a click.
    public var remoteTextInputFocusSeq: Int = 0
    public var remoteScreenLocked: Bool = false
    public var remoteSecureDesktopBlocked: Bool = false
    public var rttMs: Int?
    public var pathLabel: String = "P2P"
    public var controlReady: Bool = false
    public var inputReady: Bool = false
    public var supportedSystemActions: Set<String> = []
    public var headlessMode: Bool = false
    public var shellMode: Bool = false
    public var filesMode: Bool = false
    public var sessionKind: SessionKind = .desktop
    public var agentMode: Bool = false
    public var agentState: AgentSessionState = AgentSessionState()
    public var fileManagerState: FileManagerState = FileManagerState()
    public var terminalLines: [String] = []
    public var terminalShell: String = ""
    public var terminalShellId: String = ""
    public var terminalDefaultShell: String = ""
    public var terminalShells: [ShellProfile] = []
    public var terminalCanManageShells: Bool = false
    public var terminalActiveRequestId: String = ""
    public var terminalTitle: String = ""
    public var terminalReady: Bool = false
    public var terminalExited: Bool = false
    public var terminalExitCode: Int?
    public var terminalError: String?

    public var isNonVideoMode: Bool {
        agentMode || shellMode || headlessMode || filesMode
    }
}

public final class WebRTCSessionEngine: NSObject, @unchecked Sendable {
    private static let factoryInitialized: Bool = {
        RTCInitFieldTrialDictionary([
            VideoCodecNegotiation.zeroPlayoutDelayFieldTrialKey: VideoCodecNegotiation.zeroPlayoutDelayFieldTrialValue
        ])
        RTCInitializeSSL()
        return true
    }()

    private static let pointerMoveMinInterval: TimeInterval = 0.008
    private static let pointerBackpressureBytes: UInt64 = 16 * 1024

    public internal(set) var state: SessionUiState {
        didSet {
            withStateLock {
                latestPhase = state.phase
                latestPermissions = state.permissions
                let mon = state.monitors.first { $0.id == state.selectedMonitor }
                latestRemoteWidth = max(state.frameWidth ?? mon?.width ?? 1920, 1)
                latestRemoteHeight = max(state.frameHeight ?? mon?.height ?? 1080, 1)
            }
            stateContinuation?.yield(state)
        }
    }

    private let api: ApiClient
    private let identity: GeneratedIdentity
    private let target: Device
    var targetDeviceId: String { target.id }
    private let controllerName: String
    private let controllerEmail: String?
    private let pin: String?
    private let guest: Bool
    private let forceTurn: Bool
    private let decoderMode: DecoderMode
    private let forceNatRefresh: Bool
    private let preferredCodec: VideoCodec
    private var savedP2PBitrateCapMbps: Int
    private var relayBitrateCapMbps: Int = 0
    private var activeTurnMaxKbps: Int = 0
    private let initialStatusDetail: String?
    private let requestedPermissions: Permissions
    private let sessionKind: SessionKind
    private var requestedFps: Int = 60
    private let preferredTurnNode: String
    private let cachedTurnProbes: [TurnNodeProbeResult]
    private let turnProbesFresh: Bool

    private let sessionId = Wire.newId()
    private let stateLock = NSLock()
    private let dataChannelSendQueue = DispatchQueue(label: "top.syngnat.deskpeer.webrtc.send")
    private var lastSystemActionAt: [String: TimeInterval] = [:]
    private var warningIsSecureDesktop: Bool = false
    private var signalSocket: SignalSocket?
    private var localDeviceId: String = ""
    private var peerFactory: RTCPeerConnectionFactory?
    private var peerConnection: RTCPeerConnection?
    private var controlChannel: RTCDataChannel?
    private var inputChannel: RTCDataChannel?
    private var pointerChannel: RTCDataChannel?
    var terminalChannel: RTCDataChannel?
    var agentChannel: RTCDataChannel?
    var fsChannel: RTCDataChannel?
    var filesChannel: RTCDataChannel?

    let terminalScreen = TerminalScreen(cols: 80, rows: 28)
    let agentTerminalScreen = TerminalScreen(cols: 80, rows: 28)
    var headlessMode: Bool = false
    var shellModeFlag: Bool = false
    var agentModeFlag: Bool = false
    var filesModeFlag: Bool = false
    var fsListAssembler = FSListAssembler()
    var fsPendingListRequestId: String? = nil
    var fsHelloRequested: Bool = false
    var fsHelloReceived: Bool = false
    var fsHelloTimeoutWorkItem: DispatchWorkItem?
    var fsRemoteCapabilities: [String] = []
    var fsInternalBatchMkdirIds: Set<String> = []
    var fsInternalBatchMkdirOrder: [String] = []
    var fileTransferCoordinator: FileTransferCoordinator?
    var photoImportTasks: [UUID: Task<Void, Never>] = [:]
    var terminalOpenSent: Bool = false
    var terminalActiveRequestId: String = ""
    var terminalRequestedShellId: String = ""
    var terminalStaleOpenRequestIds: [String] = []
    var terminalHasMeasuredViewport: Bool = false
    var terminalCols: Int = 80
    var terminalRows: Int = 28
    var terminalPublishScheduled: Bool = false
    var terminalGeneration: UInt64 = 0
    var agentPtyOpenSent: Bool = false
    var agentPtyOpening: Bool = false
    var agentPtyReady: Bool = false
    var agentPtyActiveRequestId: String? = nil
    var agentPtyOpenedAgentId: String = ""
    var agentPtyOpenedCwd: String = ""
    var agentPtyOpenedConvId: String = ""
    var agentPtyHasMeasuredViewport: Bool = false
    var agentPtyCols: Int = 80
    var agentPtyRows: Int = 28
    var agentPtyGeneration: UInt64 = 0
    var agentPtyPendingReady: Bool = false
    var agentPtyPublishScheduled: Bool = false
    var agentPtyResizeWorkItem: DispatchWorkItem?
    var agentCatalogRequested: Bool = false
    var agentAwaitingFreshCatalog: Bool = false
    var agentPendingListDirsRequestId: String? = nil
    var agentStaleListDirsRequestIds: [String] = []
    var agentCancelledUploadIds: Set<String> = []
    let agentArtifactAssembler = AgentArtifactAssembler()
    let initialCwd: String?

    private var localVideoCodecs: [VideoCodec] = []
    private var hideRemoteCursor: Bool = false
    private var videoTransceivers: [(transceiver: RTCRtpTransceiver, codec: VideoCodec)] = []
    private var remoteVideoTracks: [VideoCodec: RTCVideoTrack] = [:]
    private var attachedVideoTrack: RTCVideoTrack?
    private var activeVideoTrackId: String?
    private weak var videoRenderer: (UIView & RTCVideoRenderer)?
    private var videoDecoderFactory: DeskPeerVideoDecoderFactory?
    private var activeFrameProxy: VideoFrameProxyRenderer?
    private var isBackgrounded: Bool = false

    private var activeVideoCodec: VideoCodec = .auto
    private var activeVideoGeneration: UInt64 = 0
    private var autoCodecRequested: Bool
    private var lastReportedVideoCodec: VideoCodec?
    private var pendingCodecSwitch: VideoCodec?
    private var pendingCodecSwitchPrevious: VideoCodec?
    private var pendingCodecSwitchAt: TimeInterval = 0
    private var fallbackRequestedGeneration: UInt64?
    private var watchdogRetryCount: Int = 0
    var videoWatchdog: DispatchWorkItem?

    private var requestTimeoutWorkItem: DispatchWorkItem?
    private var negotiationTimeoutWorkItem: DispatchWorkItem?
    private var disconnectGraceWorkItem: DispatchWorkItem?
    private var p2pIceGraceWorkItem: DispatchWorkItem?
    private var peerPunchWorkItems: [DispatchWorkItem] = []
    private var punchedPeerIps: Set<String> = []
    private var pointerFlushWorkItem: DispatchWorkItem?
    private var negotiationStarted = false
    private var requestMode: String = ""
    private var everConnected = false
    var backgroundPolicy = SessionBackgroundPolicy()
    private var backgroundCoordinator: SessionBackgroundCoordinator?
    public var onForegroundReconnectNeeded: (@Sendable () -> Void)?
    public var onTurnResolved: (@Sendable ([TurnNodeInfo], [TurnNodeProbeResult]?, String, Int) -> Void)?
    private var offerSent = false
    private var remoteDescriptionSet = false
    private var remoteDescriptionSetAtUptime: TimeInterval = 0
    private var localNatResult = NatProbeResult()
    private var peerNatType: String = ""
    private var peerNatPortStep: Int = 0
    private var localSrflxCount: Int = 0
    private var remoteSrflxCount: Int = 0
    private var pendingLocalIceCandidates: [RTCIceCandidate] = []
    private var pendingIceCandidates: [RTCIceCandidate] = []

    private var stateContinuation: AsyncStream<SessionUiState>.Continuation?
    private var runTask: Task<Void, Never>?
    private var statsTask: Task<Void, Never>?
    private var statsRunning = false
    private var latestPhase: SessionPhase = .connecting
    var latestPermissions: Permissions
    private var latestPeerState: RTCPeerConnectionState = .new
    private var latestIceState: RTCIceConnectionState = .new
    private var inputSeq: Int64 = 0
    private var lastPointerSentAt: TimeInterval = 0
    private var lastCursorX: Double = 0.5
    private var lastCursorY: Double = 0.5
    private var latestRemoteWidth: Int = 1920
    private var latestRemoteHeight: Int = 1080
    private var pointerMoveDeduplicator = PointerMoveDeduplicator()
    private var fatalHandled = false
    var closed = false

    public init(
        api: ApiClient,
        identity: GeneratedIdentity,
        target: Device,
        controllerName: String,
        controllerEmail: String? = nil,
        pin: String?,
        guest: Bool,
        forceTurn: Bool,
        decoderMode: DecoderMode = .hardware,
        preferredCodec: VideoCodec,
        maxBitrateKbps: Int = 0,
        initialEncoderSpeed: EncoderSpeed = .auto,
        requestedPermissions: Permissions? = nil,
        sessionKind: SessionKind = .desktop,
        initialAgentState: AgentSessionState? = nil,
        initialShellId: String? = nil,
        initialCwd: String? = nil,
        forceNatRefresh: Bool = false,
        initialStatusDetail: String? = nil,
        preferredTurnNode: String = "",
        cachedTurnProbes: [TurnNodeProbeResult] = [],
        turnProbesFresh: Bool = false
    ) {
        _ = Self.factoryInitialized
        let isAgent = (sessionKind == .agent)
        let isShell = (sessionKind == .shell)
        let isFiles = (sessionKind == .files)
        let defaultPerms: Permissions = {
            if isAgent {
                return Permissions.agentOnly()
            }
            if isShell {
                return Permissions.shellOnly()
            }
            if isFiles {
                return Permissions.filesOnly()
            }
            return requestedPermissions ?? Permissions(screen: true, mouse: true, keyboard: true, clipboard: true, files: true, terminal: true)
        }()
        let cleanInitialCwd = initialCwd?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let restoredAgentState: AgentSessionState = {
            if isAgent, let initialAgentState {
                return AgentStreamReducer.prepareForReconnect(state: initialAgentState)
            }
            if isAgent, !cleanInitialCwd.isEmpty {
                return AgentSessionState(selectedCwd: cleanInitialCwd, browsingDir: cleanInitialCwd)
            }
            return AgentSessionState()
        }()
        let cleanInitialShellId = initialShellId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        self.api = api
        self.identity = identity
        self.target = target
        self.controllerName = controllerName
        self.controllerEmail = controllerEmail
        self.pin = pin
        self.guest = guest
        self.forceTurn = forceTurn
        self.decoderMode = decoderMode
        self.forceNatRefresh = forceNatRefresh
        self.preferredCodec = preferredCodec
        let initialBitrateMbps = maxBitrateKbps > 0 ? SessionMediaPolicy.normalizeBitrateCapMbps(maxBitrateKbps / 1000) : 0
        self.savedP2PBitrateCapMbps = initialBitrateMbps
        self.initialStatusDetail = initialStatusDetail
        self.preferredTurnNode = TurnNodeSelector.normalizeHost(preferredTurnNode)
        self.cachedTurnProbes = cachedTurnProbes
        self.turnProbesFresh = turnProbesFresh
        self.autoCodecRequested = (preferredCodec == .auto)
        self.requestedPermissions = defaultPerms
        self.latestPermissions = defaultPerms
        self.sessionKind = sessionKind
        self.headlessMode = false
        self.shellModeFlag = isShell
        self.agentModeFlag = isAgent
        self.filesModeFlag = isFiles
        self.agentAwaitingFreshCatalog = isAgent
        self.terminalRequestedShellId = cleanInitialShellId
        self.initialCwd = cleanInitialCwd.isEmpty ? nil : cleanInitialCwd
        self.agentPtyGeneration = restoredAgentState.ptyGeneration
        self.state = SessionUiState(
            targetName: target.name,
            targetPlatform: target.platform,
            statusDetail: initialStatusDetail ?? L10n.t("正在连接信令…"),
            permissions: defaultPerms,
            selectedCodecPreference: preferredCodec,
            videoCodec: preferredCodec,
            bitrateCapMbps: initialBitrateMbps,
            encoderSpeed: initialEncoderSpeed,
            pathLabel: forceTurn ? "TURN" : "P2P",
            headlessMode: false,
            shellMode: isShell,
            filesMode: isFiles,
            sessionKind: sessionKind,
            agentMode: isAgent,
            agentState: restoredAgentState,
            terminalShellId: cleanInitialShellId
        )
        super.init()
        self.fileTransferCoordinator = FileTransferCoordinator(engine: self)
    }

    public func stateStream() -> AsyncStream<SessionUiState> {
        AsyncStream { cont in
            self.stateContinuation = cont
            cont.yield(self.state)
        }
    }

    public func attachRenderer(_ renderer: UIView & RTCVideoRenderer) {
        DispatchQueue.main.async {
            if self.videoRenderer === renderer { return }
            self.detachActiveFrameProxyOnMain()
            self.videoRenderer = renderer
            self.syncRendererSinkOnMain()
            self.maybeArmVideoWatchdogOnMain()
        }
    }

    public func notifyVideoFrameRendered(size: CGSize) {
        DispatchQueue.main.async {
            guard !self.isClosed(), self.state.videoFrameSeen else { return }
            if size.width > 0 && size.height > 0 {
                let w = Int(size.width)
                let h = Int(size.height)
                if self.state.frameWidth != w || self.state.frameHeight != h {
                    var next = self.state
                    next.frameWidth = w
                    next.frameHeight = h
                    self.state = next
                }
            }
        }
    }

    public func setBackgrounded(_ backgrounded: Bool) {
        if Thread.isMainThread {
            applyBackgroundedOnMain(backgrounded)
        } else {
            DispatchQueue.main.async {
                self.applyBackgroundedOnMain(backgrounded)
            }
        }
    }

    private func applyBackgroundedOnMain(_ backgrounded: Bool) {
        guard !isClosed() else { return }
        if !backgrounded {
            backgroundCoordinator?.endBackgroundGraceTask()
            let (
                isAgent, isShellOrHeadless, isFiles,
                peerConnectedState, iceConnectedState,
                agentCh, termCh, fsCh, filesCh
            ) = withStateLock { () -> (Bool, Bool, Bool, Bool, Bool, RTCDataChannel?, RTCDataChannel?, RTCDataChannel?, RTCDataChannel?) in
                (
                    agentModeFlag,
                    shellModeFlag || headlessMode,
                    filesModeFlag,
                    latestPeerState == .connected,
                    latestIceState == .connected || latestIceState == .completed,
                    agentChannel,
                    terminalChannel,
                    fsChannel,
                    filesChannel
                )
            }
            // Read RTCDataChannel.readyState strictly outside stateLock: libwebrtc
            // hops synchronously to its signaling thread, which also acquires stateLock.
            let agentOpen = agentCh?.readyState == .open
            let termOpen = termCh?.readyState == .open
            let fsOpen = fsCh?.readyState == .open
            let filesOpen = filesCh?.readyState == .open
            let peerConnected = SessionBackgroundPolicy.isPeerConnectedForForeground(
                peerConnected: peerConnectedState,
                iceConnected: iceConnectedState,
                agentMode: isAgent,
                agentChannelPresent: agentCh != nil,
                agentChannelOpen: agentOpen,
                shellOrHeadlessMode: isShellOrHeadless,
                terminalChannelPresent: termCh != nil,
                terminalChannelOpen: termOpen,
                filesMode: isFiles,
                fsChannelPresent: fsCh != nil,
                fsChannelOpen: fsOpen,
                filesChannelPresent: filesCh != nil,
                filesChannelOpen: filesOpen
            )
            let dataChannelOpen: Bool = {
                if isAgent { return agentOpen }
                if isFiles { return fsOpen && filesOpen }
                if isShellOrHeadless { return termOpen }
                return true
            }()
            let action = withStateLock {
                backgroundPolicy.onEnterForeground(isPeerConnected: peerConnected)
            }
            let wasBackgrounded = isBackgrounded
            isBackgrounded = false
            switch action {
            case .reconnectSession:
                if let reconnect = withStateLock({ onForegroundReconnectNeeded }) {
                    reconnect()
                } else {
                    fail(L10n.t("已从后台返回，连接已断开，请点击重连"), canRetryWithTurn: !forceTurn)
                }
                return
            case .none, .resumeInPlace:
                guard wasBackgrounded else { return }
                if isAgent || isShellOrHeadless || isFiles {
                    if action == .resumeInPlace {
                        if !dataChannelOpen {
                            if let reconnect = withStateLock({ onForegroundReconnectNeeded }) {
                                reconnect()
                            } else {
                                fail(L10n.t("已从后台返回，连接已断开，请点击重连"), canRetryWithTurn: !forceTurn)
                            }
                            return
                        }
                        if isAgent {
                            onAgentChannelOpen()
                        } else if isFiles {
                            onFSChannelOpen()
                        } else if isShellOrHeadless {
                            maybeOpenTerminal()
                        }
                    }
                    if L10n.matches(state.warning, "后台保持中，返回后将自动恢复…") {
                        var next = state
                        next.warning = nil
                        state = next
                    }
                    return
                }
                let decoderFactory = withStateLock { self.videoDecoderFactory }
                decoderFactory?.setBackgrounded(false)
                SessionBackgroundCoordinator.setMetalViewsPaused(false, in: videoRenderer)
                attachedVideoTrack?.isEnabled = true
                syncRendererSinkOnMain()
                if state.phase == .connected && state.controlReady {
                    sendVideoSettings()
                }
                maybeArmVideoWatchdogOnMain()
                if L10n.matches(state.warning, "后台保持中，返回后将自动恢复…") {
                    var next = state
                    next.warning = nil
                    state = next
                }
                return
            }
        }

        let decoderFactory = withStateLock { self.videoDecoderFactory }
        decoderFactory?.setBackgrounded(true)
        withStateLock {
            backgroundPolicy.onEnterBackground()
            disconnectGraceWorkItem?.cancel()
            disconnectGraceWorkItem = nil
        }
        let alreadyBackgrounded = isBackgrounded
        isBackgrounded = true
        activeFrameProxy?.setPaused(true)
        videoWatchdog?.cancel()
        videoWatchdog = nil
        detachActiveFrameProxyOnMain()
        attachedVideoTrack?.isEnabled = false
        SessionBackgroundCoordinator.setMetalViewsPaused(true, in: videoRenderer)
        if !alreadyBackgrounded {
            backgroundCoordinator?.beginBackgroundGraceTask()
        }
    }

    public func notifyForegroundReconnectUnavailable() {
        fail(L10n.t("已从后台返回，连接已断开，请点击重连"), canRetryWithTurn: !forceTurn)
    }

    private func onFirstFrameObservedOnMain(codec: VideoCodec, generation: UInt64, size: CGSize) {
        guard onFirstFrameCheckGeneration(codec, generation) else {
            return
        }
        videoWatchdog?.cancel()
        videoWatchdog = nil
        watchdogRetryCount = 0
        var next = state
        next.videoFrameSeen = true
        next.phase = .connected
        if L10n.matches(next.warning, RemoteSessionPolicy.desktopUnavailableWarningKey) {
            next.warning = nil
        }
        if size.width > 0 && size.height > 0 {
            next.frameWidth = Int(size.width)
            next.frameHeight = Int(size.height)
        }
        state = next
    }

    public func clearWarning() {
        DispatchQueue.main.async {
            self.warningIsSecureDesktop = false
            guard !self.isClosed(), self.state.warning != nil else { return }
            var next = self.state
            next.warning = nil
            self.state = next
        }
    }

    private func onVideoFrameResumedOnMain() {
        guard !isClosed() else { return }
        if L10n.matches(state.warning, RemoteSessionPolicy.desktopUnavailableWarningKey) {
            var next = state
            next.warning = nil
            state = next
        }
    }

    private func onFirstFrameCheckGeneration(_ codec: VideoCodec, _ generation: UInt64) -> Bool {
        withStateLock {
            !closed && activeVideoGeneration == generation
        } && activeVideoCodec == codec && codec.isRtp
    }

    public func start() {
        let coordinator = SessionBackgroundCoordinator(
            onEnterBackground: { [weak self] in
                self?.setBackgrounded(true)
            },
            onEnterForeground: { [weak self] in
                self?.setBackgrounded(false)
            }
        )
        let startCoordinator = {
            coordinator.start()
        }
        withStateLock {
            backgroundCoordinator = coordinator
        }
        if Thread.isMainThread {
            startCoordinator()
        } else {
            DispatchQueue.main.async(execute: startCoordinator)
        }
        runTask = Task {
            await connectAndNegotiate()
        }
    }

    public func close(preserveRemoteAgentPty: Bool = false) {
        let (wasClosed, socket, pc, runningStats, devId, bgCoordinator, openAgentPtyChannel, openTerminalCloseSpec, activePhotoImports) = withStateLock { () -> (Bool, SignalSocket?, RTCPeerConnection?, Task<Void, Never>?, String, SessionBackgroundCoordinator?, RTCDataChannel?, (RTCDataChannel, String)?, [Task<Void, Never>]) in
            if closed {
                return (true, nil, nil, nil, "", nil, nil, nil, [])
            }
            closed = true
            let coord = backgroundCoordinator
            backgroundCoordinator = nil
            onForegroundReconnectNeeded = nil
            onTurnResolved = nil
            requestTimeoutWorkItem?.cancel()
            requestTimeoutWorkItem = nil
            negotiationTimeoutWorkItem?.cancel()
            negotiationTimeoutWorkItem = nil
            disconnectGraceWorkItem?.cancel()
            disconnectGraceWorkItem = nil
            p2pIceGraceWorkItem?.cancel()
            p2pIceGraceWorkItem = nil
            peerPunchWorkItems.forEach { $0.cancel() }
            peerPunchWorkItems.removeAll()
            punchedPeerIps.removeAll()
            pointerFlushWorkItem?.cancel()
            pointerFlushWorkItem = nil
            statsRunning = false
            let runningStats = statsTask
            statsTask = nil
            activeVideoGeneration &+= 1
            activeVideoTrackId = nil
            let s = signalSocket
            signalSocket = nil
            let p = peerConnection
            peerConnection = nil
            let closingAgentCh: RTCDataChannel? = (!preserveRemoteAgentPty && !fatalHandled && (agentPtyOpenSent || agentPtyOpening || agentPtyReady)) ? agentChannel : nil
            let closingTermSpec: (RTCDataChannel, String)? = (terminalOpenSent && terminalChannel != nil)
                ? (terminalChannel!, terminalActiveRequestId)
                : nil
            controlChannel = nil
            inputChannel = nil
            pointerChannel = nil
            terminalChannel = nil
            agentChannel = nil
            fsChannel = nil
            filesChannel = nil
            fsHelloRequested = false
            fsHelloReceived = false
            fsHelloTimeoutWorkItem?.cancel()
            fsHelloTimeoutWorkItem = nil
            fsRemoteCapabilities.removeAll()
            fsInternalBatchMkdirIds.removeAll()
            fsInternalBatchMkdirOrder.removeAll()
            fsPendingListRequestId = nil
            fsListAssembler.reset()
            terminalOpenSent = false
            terminalActiveRequestId = ""
            terminalStaleOpenRequestIds.removeAll()
            terminalPublishScheduled = false
            terminalGeneration &+= 1
            agentPtyOpenSent = false
            agentPtyOpening = false
            agentPtyReady = false
            agentPtyActiveRequestId = nil
            agentPtyGeneration &+= 1
            agentPtyPendingReady = false
            agentPtyPublishScheduled = false
            agentPtyResizeWorkItem?.cancel()
            agentPtyResizeWorkItem = nil
            agentCatalogRequested = false
            agentAwaitingFreshCatalog = false
            agentPendingListDirsRequestId = nil
            agentStaleListDirsRequestIds.removeAll()
            videoTransceivers.removeAll()
            pendingLocalIceCandidates.removeAll()
            pendingIceCandidates.removeAll()
            let photoImports = Array(photoImportTasks.values)
            photoImportTasks.removeAll()
            return (false, s, p, runningStats, localDeviceId, coord, closingAgentCh, closingTermSpec, photoImports)
        }
        guard !wasClosed else { return }

        bgCoordinator?.stop()
        activePhotoImports.forEach { $0.cancel() }
        fileTransferCoordinator?.close()

        runTask?.cancel()
        runningStats?.cancel()
        if let ch = openAgentPtyChannel, ch.readyState == .open,
           let data = try? Wire.encoder.encode(AgentMessage(type: AgentMessage.typePtyClose, requestId: Wire.newId())) {
            ch.sendData(RTCDataBuffer(data: data, isBinary: false))
        }
        if let (ch, reqId) = openTerminalCloseSpec, ch.readyState == .open,
           let data = try? Wire.encoder.encode(TerminalMessage(type: TerminalMessage.typeClose, requestId: reqId.isEmpty ? nil : reqId)) {
            ch.sendData(RTCDataBuffer(data: data, isBinary: false))
        }
        if let socket {
            Task {
                let effectiveId: String
                if !devId.isEmpty {
                    effectiveId = devId
                } else {
                    effectiveId = (try? await api.signalDeviceId()) ?? ""
                }
                if !effectiveId.isEmpty,
                   let endEnv = try? Envelope.make(
                    type: Wire.typeSessionEnd,
                    sessionId: sessionId,
                    deviceId: effectiveId,
                    targetDeviceId: target.id,
                    payloadObject: SessionEndPayload(reason: "controller_closed")
                   ) {
                    try? await socket.send(endEnv)
                }
                socket.close()
            }
        }
        pc?.close()
        DispatchQueue.main.async {
            self.videoWatchdog?.cancel()
            self.videoWatchdog = nil
            self.detachActiveFrameProxyOnMain()
            self.attachedVideoTrack = nil
            self.remoteVideoTracks.removeAll()
            self.withStateLock {
                self.videoDecoderFactory = nil
            }
            self.stateContinuation?.finish()
            self.stateContinuation = nil
        }
    }

    public func sendControl(_ message: ControlMessage) {
        let ch = withStateLock { closed ? nil : controlChannel }
        guard let ch, let data = try? Wire.encoder.encode(message) else {
            return
        }
        dataChannelSendQueue.async {
            guard ch.readyState == .open else { return }
            ch.sendData(RTCDataBuffer(data: data, isBinary: false))
        }
    }

    private var isNonVideoModeLocked: Bool {
        headlessMode || shellModeFlag || agentModeFlag || filesModeFlag
    }

    public func triggerSystemAction(_ action: String) {
        guard isInputAllowed(eventType: "key") else { return }
        let normalized = action.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !normalized.isEmpty else { return }
        let now = ProcessInfo.processInfo.systemUptime
        let allowedByCooldown = withStateLock { () -> Bool in
            if closed { return false }
            guard InputMappings.shouldAllowSystemAction(
                lastTriggeredAt: lastSystemActionAt[normalized],
                now: now
            ) else {
                return false
            }
            lastSystemActionAt[normalized] = now
            return true
        }
        guard allowedByCooldown else { return }

        let snapshot = state
        let controlCh = withStateLock { closed ? nil : controlChannel }
        let supportedActions = snapshot.supportedSystemActions
        let snapshotControlReady = snapshot.controlReady
        let targetPlatform = snapshot.targetPlatform
        let encodedControl = try? Wire.encoder.encode(ControlMessage(type: "system.action", action: normalized))

        // Dispatch WebRTC readyState inspection and sendData off the main thread
        // (and strictly outside stateLock) so tapping "Show All Windows" never
        // blocks UI rendering or risks lock-order inversion with signaling_thread.
        dataChannelSendQueue.async { [weak self] in
            guard let self, !self.isClosed() else { return }
            let controlOpen = (controlCh?.readyState == .open)
            if InputMappings.resolveSystemActionDispatch(
                supportedActions: supportedActions,
                controlReady: snapshotControlReady && controlOpen,
                action: normalized
            ) == .controlChannel,
               let controlCh,
               let data = encodedControl {
                controlCh.sendData(RTCDataBuffer(data: data, isBinary: false))
                return
            }
            guard let fallback = InputMappings.systemActionFallbackShortcut(
                forPlatform: targetPlatform,
                action: normalized
            ) else {
                return
            }
            for mod in fallback.modifiers {
                self.sendInput(InputEvent(type: "key", action: "down", key: mod))
            }
            self.sendInput(InputEvent(type: "key", action: "down", key: fallback.key))
            self.sendInput(InputEvent(type: "key", action: "up", key: fallback.key))
            for mod in fallback.modifiers.reversed() {
                self.sendInput(InputEvent(type: "key", action: "up", key: mod))
            }
        }
    }

    public func currentPointerPosition() -> (Double, Double) {
        withStateLock { (lastCursorX, lastCursorY) }
    }

    public func sendInput(_ event: InputEvent) {
        guard isInputAllowed(eventType: event.type) else { return }
        if event.type == "mouse", let x = event.x, let y = event.y {
            let cx = min(max(x, 0.0), 1.0)
            let cy = min(max(y, 0.0), 1.0)
            withStateLock {
                lastCursorX = cx
                lastCursorY = cy
                pointerMoveDeduplicator.recordSent(
                    x: cx,
                    y: cy,
                    remoteWidth: latestRemoteWidth,
                    remoteHeight: latestRemoteHeight
                )
                pointerFlushWorkItem?.cancel()
                pointerFlushWorkItem = nil
            }
        }
        let ch = withStateLock { closed ? nil : inputChannel }
        guard let ch, ch.readyState == .open else { return }
        sendInputEvent(event, on: ch)
    }

    public func sendPointer(_ event: InputEvent) {
        guard isInputAllowed(eventType: event.type) else { return }
        var moveCoords: (Double, Double)? = nil
        if event.type == "mouse", let x = event.x, let y = event.y {
            let cx = min(max(x, 0.0), 1.0)
            let cy = min(max(y, 0.0), 1.0)
            moveCoords = (cx, cy)
            withStateLock {
                lastCursorX = cx
                lastCursorY = cy
            }
        }
        let targetChannel = resolvePointerTargetChannel()
        guard let targetChannel else { return }

        if event.action == "move" {
            let now = ProcessInfo.processInfo.systemUptime
            let backpressured = targetChannel.bufferedAmount > Self.pointerBackpressureBytes
            enum MoveAction {
                case sendNow
                case schedule(TimeInterval)
                case waitExisting
            }
            let action: MoveAction = withStateLock {
                if closed { return .waitExisting }
                let elapsed = now - lastPointerSentAt
                if !backpressured && elapsed >= Self.pointerMoveMinInterval {
                    if let (cx, cy) = moveCoords,
                       !pointerMoveDeduplicator.shouldSend(
                           x: cx,
                           y: cy,
                           remoteWidth: latestRemoteWidth,
                           remoteHeight: latestRemoteHeight
                       ) {
                        pointerFlushWorkItem?.cancel()
                        pointerFlushWorkItem = nil
                        return .waitExisting
                    }
                    pointerFlushWorkItem?.cancel()
                    pointerFlushWorkItem = nil
                    lastPointerSentAt = now
                    return .sendNow
                }
                if pointerFlushWorkItem != nil {
                    return .waitExisting
                }
                let delay = backpressured ? Self.pointerMoveMinInterval : max(0.001, Self.pointerMoveMinInterval - elapsed)
                let item = DispatchWorkItem { [weak self] in
                    self?.flushPendingPointerMove()
                }
                pointerFlushWorkItem = item
                return .schedule(delay)
            }
            switch action {
            case .sendNow:
                sendInputEvent(event, on: targetChannel)
            case .schedule(let delay):
                if let scheduledItem = withStateLock({ pointerFlushWorkItem }) {
                    DispatchQueue.main.asyncAfter(deadline: .now() + delay, execute: scheduledItem)
                }
            case .waitExisting:
                break
            }
            return
        }
        withStateLock {
            pointerFlushWorkItem?.cancel()
            pointerFlushWorkItem = nil
        }
        sendInputEvent(event, on: targetChannel)
    }

    private func resolvePointerTargetChannel() -> RTCDataChannel? {
        let (ptr, inp) = withStateLock { closed ? (nil, nil) : (pointerChannel, inputChannel) }
        if let ptr, ptr.readyState == .open {
            return ptr
        }
        if let inp, inp.readyState == .open {
            return inp
        }
        return nil
    }

    private func flushPendingPointerMove() {
        guard isInputAllowed(eventType: "mouse"),
              let ch = resolvePointerTargetChannel() else {
            withStateLock { pointerFlushWorkItem = nil }
            return
        }
        if ch.bufferedAmount > Self.pointerBackpressureBytes {
            withStateLock {
                pointerFlushWorkItem = nil
                guard !closed else { return }
                let work = DispatchWorkItem { [weak self] in
                    self?.flushPendingPointerMove()
                }
                pointerFlushWorkItem = work
                DispatchQueue.main.asyncAfter(
                    deadline: .now() + Self.pointerMoveMinInterval,
                    execute: work
                )
            }
            return
        }
        let pending = withStateLock { () -> (Double, Double)? in
            pointerFlushWorkItem = nil
            if closed { return nil }
            guard pointerMoveDeduplicator.shouldSend(
                x: lastCursorX,
                y: lastCursorY,
                remoteWidth: latestRemoteWidth,
                remoteHeight: latestRemoteHeight
            ) else {
                return nil
            }
            lastPointerSentAt = ProcessInfo.processInfo.systemUptime
            return (lastCursorX, lastCursorY)
        }
        guard let (x, y) = pending else { return }
        sendInputEvent(InputEvent(type: "mouse", action: "move", x: x, y: y), on: ch)
    }

    public func clickLast(button: String = "left") {
        let (x, y) = withStateLock { () -> (Double, Double) in
            pointerFlushWorkItem?.cancel()
            pointerFlushWorkItem = nil
            return (lastCursorX, lastCursorY)
        }
        sendInput(InputEvent(type: "mouse", action: "down", x: x, y: y, button: button))
        sendInput(InputEvent(type: "mouse", action: "up", x: x, y: y, button: button))
    }

    public func mouseDownLast(button: String = "left") {
        let (x, y) = withStateLock { () -> (Double, Double) in
            pointerFlushWorkItem?.cancel()
            pointerFlushWorkItem = nil
            return (lastCursorX, lastCursorY)
        }
        sendInput(InputEvent(type: "mouse", action: "down", x: x, y: y, button: button))
    }

    public func mouseUpLast(button: String = "left") {
        let (x, y) = withStateLock { () -> (Double, Double) in
            pointerFlushWorkItem?.cancel()
            pointerFlushWorkItem = nil
            return (lastCursorX, lastCursorY)
        }
        sendInput(InputEvent(type: "mouse", action: "up", x: x, y: y, button: button))
    }

    public func wheelLast(delta: Int, deltaX: Int = 0) {
        guard delta != 0 || deltaX != 0 else { return }
        let (x, y) = withStateLock { () -> (Double, Double) in
            pointerFlushWorkItem?.cancel()
            pointerFlushWorkItem = nil
            return (lastCursorX, lastCursorY)
        }
        sendInput(
            InputEvent(
                type: "mouse",
                action: "wheel",
                x: x,
                y: y,
                delta: delta == 0 ? nil : delta,
                deltaX: deltaX == 0 ? nil : deltaX
            )
        )
    }

    private func sendInputEvent(_ event: InputEvent, on channel: RTCDataChannel) {
        let seq = withStateLock { () -> Int64 in
            inputSeq += 1
            return inputSeq
        }
        var copy = event
        copy.seq = seq
        guard let data = try? Wire.encoder.encode(copy) else { return }
        channel.sendData(RTCDataBuffer(data: data, isBinary: false))
    }

    public func switchMonitor(_ monitorId: Int) {
        withStateLock {
            pointerMoveDeduplicator.reset()
        }
        sendControl(ControlMessage(type: "monitor.select", monitorId: monitorId))
        DispatchQueue.main.async {
            var next = self.state
            next.selectedMonitor = monitorId
            next.frameWidth = nil
            next.frameHeight = nil
            self.state = next
            if self.state.controlReady {
                self.sendVideoSettings()
            }
        }
    }

    public func selectCodec(_ codec: VideoCodec) {
        DispatchQueue.main.async {
            let negotiated = self.state.negotiatedVideoCodecs
            if codec != .auto && !negotiated.contains(codec) {
                return
            }
            self.autoCodecRequested = (codec == .auto)
            if codec == .auto {
                self.lastReportedVideoCodec = nil
            }
            let target = codec == .auto ? VideoCodecNegotiation.automaticCodec(negotiated: negotiated) : codec
            guard let target else {
                self.fail(L10n.t("没有可用的 RTP 视频编码（AV1/VP9/VP8）。"), canRetryWithTurn: false)
                return
            }
            if codec == .auto {
                self.pendingCodecSwitch = nil
                self.pendingCodecSwitchPrevious = nil
                self.updateState {
                    $0.selectedCodecPreference = .auto
                    $0.warning = nil
                }
                if !self.activeVideoCodec.isRtp {
                    self.activateVideoCodecOnMain(target, forceNewGeneration: true)
                }
                self.sendVideoSettings(codecOverride: .auto)
            } else {
                self.pendingCodecSwitch = target
                self.pendingCodecSwitchPrevious = self.activeVideoCodec
                self.pendingCodecSwitchAt = ProcessInfo.processInfo.systemUptime
                self.updateState {
                    $0.selectedCodecPreference = codec
                    $0.warning = nil
                }
                self.activateVideoCodecOnMain(target, forceNewGeneration: true)
                self.sendVideoSettings(codecOverride: codec)
            }
        }
    }

    public func selectFps(_ fps: Int) {
        let clamped = VideoCodecNegotiation.normalizeFps(fps)
        DispatchQueue.main.async {
            guard !self.isClosed(), self.requestedFps != clamped else { return }
            self.requestedFps = clamped
            self.updateState { $0.requestedFps = clamped }
            if self.state.controlReady {
                self.sendVideoSettings()
            }
        }
    }

    public func selectResolution(_ preset: ResolutionPreset) {
        DispatchQueue.main.async {
            guard !self.isClosed(), self.state.resolutionPreset != preset else { return }
            self.updateState { $0.resolutionPreset = preset }
            if self.state.controlReady {
                self.sendVideoSettings(resolutionOverride: preset)
            }
        }
    }

    private func currentBitrateRange() -> SessionBitrateRange {
        let isTurn = forceTurn || state.pathLabel.uppercased().contains("TURN")
        let turnCap = withStateLock { activeTurnMaxKbps }
        return SessionMediaPolicy.bitrateRange(
            isTurn: isTurn,
            relayNodeMaxKbps: turnCap > 0 ? turnCap : state.activeTurnMaxKbps
        )
    }

    public func selectBitrateCapMbps(_ mbps: Int) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let range = self.currentBitrateRange()
            let normalized = SessionMediaPolicy.normalizeBitrateCapMbps(mbps, range: range)
            if range.isLowBandwidthRelay {
                guard self.relayBitrateCapMbps != normalized else { return }
                self.relayBitrateCapMbps = normalized
                self.updateState { $0.relayBitrateCapMbps = normalized }
            } else {
                guard self.savedP2PBitrateCapMbps != normalized || self.relayBitrateCapMbps != 0 else { return }
                self.savedP2PBitrateCapMbps = normalized
                self.relayBitrateCapMbps = 0
                self.updateState {
                    $0.bitrateCapMbps = normalized
                    $0.relayBitrateCapMbps = 0
                }
            }
            if self.state.controlReady {
                self.sendVideoSettings()
            }
        }
    }

    public func selectEncoderSpeed(_ speed: EncoderSpeed) {
        DispatchQueue.main.async {
            guard !self.isClosed(), self.state.encoderSpeed != speed else { return }
            self.updateState { $0.encoderSpeed = speed }
            if self.state.controlReady {
                self.sendVideoSettings()
            }
        }
    }

    public func setHideRemoteCursor(_ hide: Bool) {
        DispatchQueue.main.async {
            guard !self.isClosed(), self.hideRemoteCursor != hide else { return }
            self.hideRemoteCursor = hide
            if self.state.controlReady {
                self.sendVideoSettings()
            }
        }
    }

    private func sendVideoSettings(codecOverride: VideoCodec? = nil, resolutionOverride: ResolutionPreset? = nil) {
        guard !state.isNonVideoMode, !withStateLock({ isNonVideoModeLocked }) else { return }
        let currentFps = requestedFps
        let monitor = state.monitors.first { $0.id == state.selectedMonitor }
        let monitorW = monitor?.width ?? (state.frameWidth ?? 0)
        let monitorH = monitor?.height ?? (state.frameHeight ?? 0)
        let effectivePreset = resolutionOverride ?? state.resolutionPreset
        let dims: (width: Int, height: Int)
        if monitorW > 0 && monitorH > 0 {
            dims = effectivePreset.targetDimensions(monitorWidth: monitorW, monitorHeight: monitorH)
        } else {
            dims = (0, 0)
        }
        let selected = codecOverride ?? state.selectedCodecPreference
        let bitrateRange = currentBitrateRange()
        let effectiveMaxKbps = SessionMediaPolicy.effectiveMaxBitrateKbps(
            savedP2PCapMbps: savedP2PBitrateCapMbps,
            relayBitrateCapMbps: relayBitrateCapMbps,
            range: bitrateRange
        )
        sendControl(
            ControlMessage(
                type: "video.settings",
                video: VideoSettings(
                    fps: currentFps,
                    width: dims.width,
                    height: dims.height,
                    codec: selected.wireValue,
                    maxBitrateKbps: effectiveMaxKbps > 0 ? effectiveMaxKbps : nil,
                    hideRemoteCursor: hideRemoteCursor ? true : nil,
                    forceHideRemoteCursor: hideRemoteCursor ? true : nil,
                    encoderSpeed: state.encoderSpeed.wireValue
                )
            )
        )
    }

    private func isInputAllowed(eventType: String) -> Bool {
        let (phase, perms) = withStateLock { (latestPhase, latestPermissions) }
        guard phase == .connected else { return false }
        switch eventType {
        case "mouse":
            return perms.screen && perms.mouse
        case "key", "text":
            return perms.screen && perms.keyboard
        default:
            return true
        }
    }

    func withStateLock<T>(_ body: () -> T) -> T {
        stateLock.lock()
        defer { stateLock.unlock() }
        return body()
    }

    func isClosed() -> Bool {
        withStateLock { closed }
    }

    private func awaitNatProbe(_ task: Task<NatProbeResult, Never>?, timeoutNanoseconds: UInt64) async -> NatProbeResult {
        guard let task else { return NatProbeResult() }
        let box = NatProbeOnceBox()
        return await withCheckedContinuation { continuation in
            let delay = DispatchTimeInterval.nanoseconds(Int(clamping: timeoutNanoseconds))
            DispatchQueue.global(qos: .userInitiated).asyncAfter(deadline: .now() + delay) {
                if box.tryResume() {
                    continuation.resume(returning: NatProbeResult())
                }
            }
            Task.detached(priority: .userInitiated) {
                let res = await task.value
                if box.tryResume() {
                    continuation.resume(returning: res)
                }
            }
        }
    }

    private func connectAndNegotiate() async {
        do {
            updateState {
                $0.phase = .connecting
                $0.statusDetail = self.initialStatusDetail ?? L10n.t("获取 ICE 凭证与信令连接…")
            }
            async let iceReq = api.ice()
            async let tokenReq = api.signalToken()
            let rawIce = try await iceReq
            let repairedIce = NatProbe.repairFakeIceCredentials(rawIce)
            let discoveredTurnNodes = TurnNodeSelector.extractNodes(from: repairedIce)
            var ice = repairedIce
            var chosenTurnHost = ""
            var resolvedTurnMaxKbps = 0
            var freshTurnProbes: [TurnNodeProbeResult]? = nil
            if forceTurn && !discoveredTurnNodes.isEmpty {
                let prefMatched = !preferredTurnNode.isEmpty &&
                    discoveredTurnNodes.contains(where: { $0.host == preferredTurnNode })
                var probes = cachedTurnProbes
                if !prefMatched && discoveredTurnNodes.count > 1 && (!turnProbesFresh || probes.count < discoveredTurnNodes.count) {
                    updateState {
                        $0.statusDetail = self.initialStatusDetail ?? L10n.t("正在探测最优 TURN 中继节点…")
                    }
                    let measured = await TurnNodeProber.probeNodes(
                        discoveredTurnNodes,
                        timeoutSeconds: TurnNodeProber.defaultTimeoutSeconds
                    )
                    probes = measured
                    freshTurnProbes = measured
                }
                let (selectedIce, selectedHost) = TurnNodeSelector.selectCredentials(
                    repairedIce,
                    preferredHost: preferredTurnNode,
                    probes: probes
                )
                ice = selectedIce
                chosenTurnHost = selectedHost
                let byChosen = !chosenTurnHost.isEmpty
                    ? TurnNodeSelector.nodeMaxKbps(in: repairedIce, host: chosenTurnHost)
                    : 0
                let byPreferred = (byChosen == 0 && !preferredTurnNode.isEmpty)
                    ? TurnNodeSelector.nodeMaxKbps(in: repairedIce, host: preferredTurnNode)
                    : 0
                let byFallback = (byChosen == 0 && byPreferred == 0)
                    ? TurnNodeSelector.nodeMaxKbps(in: repairedIce, host: "")
                    : 0
                resolvedTurnMaxKbps = byChosen > 0 ? byChosen : (byPreferred > 0 ? byPreferred : byFallback)
            }
            withStateLock {
                self.activeTurnMaxKbps = resolvedTurnMaxKbps
            }
            updateState {
                $0.activeTurnMaxKbps = resolvedTurnMaxKbps
            }
            if let turnCallback = withStateLock({ onTurnResolved }),
               (!discoveredTurnNodes.isEmpty || freshTurnProbes != nil || !chosenTurnHost.isEmpty || resolvedTurnMaxKbps > 0) {
                turnCallback(discoveredTurnNodes, freshTurnProbes, chosenTurnHost, resolvedTurnMaxKbps)
            }
            let refreshNat = forceNatRefresh
            let natTask: Task<NatProbeResult, Never>? = forceTurn ? nil : Task {
                await NatProbe.shared.probeCached(iceUrls: ice.urls, timeoutMs: 2200, forceRefresh: refreshNat)
            }
            defer { natTask?.cancel() }
            let token = try await tokenReq
            let wsUrl = try await api.signalUrl()
            let myDeviceId = try await api.signalDeviceId()
            withStateLock {
                localDeviceId = myDeviceId
            }

            setupPeerConnectionFactoryAndConnection(ice: ice)
            if isClosed() { return }

            let socket = try await SignalSocket.connect(url: wsUrl, token: token)
            let alreadyClosed = withStateLock {
                if closed { return true }
                self.signalSocket = socket
                return false
            }
            if alreadyClosed {
                socket.close()
                return
            }

            let helloEnv = try Envelope.make(
                type: Wire.typeClientHello,
                deviceId: myDeviceId,
                payloadObject: ClientHelloPayload(
                    platform: "ios",
                    deviceName: guest ? "DeskPeer iOS Guest" : controllerName,
                    appVersion: RemoteHostUpdatePolicy.normalizeVersion(
                        (Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String) ?? ""
                    ),
                    capabilities: InputMappings.keyboardCapabilities
                )
            )
            try await socket.send(helloEnv)

            let mode: String
            var encryptedPin: String?
            let cleanDigits = pin.map { String($0.filter { $0 >= "0" && $0 <= "9" }.prefix(6)) } ?? ""
            if !cleanDigits.isEmpty {
                guard cleanDigits.count == 6 else {
                    throw ApiException(status: 400, code: "invalid_pin", message: L10n.t("无人值守 PIN 码必须为 6 位数字"))
                }
                guard let pub = target.publicKey, !pub.isEmpty else {
                    throw ApiException(status: 400, code: "missing_target_key", message: L10n.t("目标设备缺少 X25519 公钥，无法使用无人值守 PIN"))
                }
                mode = Wire.modeUnattended
                let ctx = SecureMessageCrypto.sessionContext(sessionId: sessionId, controllerId: myDeviceId, targetId: target.id)
                encryptedPin = try SecureMessageCrypto.encrypt(publicBundle: pub, plaintext: Data(cleanDigits.utf8), context: ctx)
            } else if guest {
                mode = Wire.modeAttended
            } else {
                let policy = target.authPolicy.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
                mode = (policy == "attended" || policy == "pin") ? Wire.modeAttended : Wire.modeTrusted
            }
            withStateLock {
                requestMode = mode
            }

            let natResult = await awaitNatProbe(natTask, timeoutNanoseconds: 1_400_000_000)
            withStateLock {
                localNatResult = natResult
            }
            let natHintType = (natResult.type.isEmpty || natResult.type == NatProbeResult.typeUnknown) ? nil : natResult.type
            let natHintStep = natResult.portStep != 0 ? natResult.portStep : nil

            let isAgentRequest = (sessionKind == .agent)
            let isShellRequest = (sessionKind == .shell)
            let isFilesRequest = (sessionKind == .files)
            let isNonVideoRequest = isAgentRequest || isShellRequest || isFilesRequest
            let reqCodecs: [String]? = isNonVideoRequest ? nil : localVideoCodecs.map { $0.wireValue }
            let reqCapabilities: [String] = {
                if isAgentRequest { return [Wire.capabilityAgentCLI] }
                if isShellRequest { return [Wire.capabilityShell] }
                if isFilesRequest { return [Wire.capabilityFiles] }
                return InputMappings.keyboardCapabilities + [Wire.capabilityFiles]
            }()
            let reqSessionKind: String? = {
                if isAgentRequest { return Wire.sessionKindAgent }
                if isShellRequest { return Wire.sessionKindShell }
                if isFilesRequest { return Wire.sessionKindFiles }
                return nil
            }()
            let reqEnv = try Envelope.make(
                type: Wire.typeSessionRequest,
                sessionId: sessionId,
                deviceId: myDeviceId,
                targetDeviceId: target.id,
                payloadObject: SessionRequestPayload(
                    mode: mode,
                    sessionKind: reqSessionKind,
                    unattended: encryptedPin,
                    capabilities: reqCapabilities,
                    videoCodecs: reqCodecs,
                    videoCodec: (isNonVideoRequest || preferredCodec == .auto) ? nil : preferredCodec.wireValue,
                    transport: forceTurn ? "turn" : "p2p",
                    turnHost: (forceTurn && !chosenTurnHost.isEmpty) ? chosenTurnHost : nil,
                    natType: natHintType,
                    natPortStep: natHintStep,
                    requestedPermissions: requestedPermissions,
                    controllerName: guest ? "DeskPeer iOS Guest" : controllerName,
                    controllerOS: "iOS",
                    controllerEmail: guest ? nil : controllerEmail,
                    initialCwd: initialCwd
                )
            )
            try await socket.send(reqEnv)
            let requestTimeoutSec: TimeInterval = (mode == Wire.modeAttended) ? 90.0 : 20.0
            startRequestTimeout(seconds: requestTimeoutSec)
            updateState {
                $0.phase = .waitingApproval
                $0.statusDetail = mode == Wire.modeAttended ? L10n.t("等待对端确认接入…") : L10n.t("正在验证会话请求…")
            }

            for await event in socket.events {
                if Task.isCancelled || isClosed() { break }
                switch event {
                case .message(let env):
                    try await handleEnvelope(env, myDeviceId: myDeviceId)
                case .closed(_, let reason):
                    let phase = withStateLock { latestPhase }
                    if phase == .connected {
                        updateState {
                            $0.warning = L10n.t("信令连接已断开，当前远控通道保持运行")
                        }
                    } else if phase != .ended && phase != .error && !isClosed() {
                        fail(reason.isEmpty ? L10n.t("信令连接已关闭") : reason)
                    }
                    return
                case .failed(let msg):
                    let phase = withStateLock { latestPhase }
                    if phase == .connected {
                        updateState {
                            $0.warning = L10n.f("信令连接中断（%@），当前远控通道保持运行", msg)
                        }
                    } else if phase != .ended && phase != .error && !isClosed() {
                        fail(msg)
                    }
                    return
                }
            }
        } catch {
            if !isClosed() {
                fail(Self.formatSessionError(error))
            }
        }
    }

    private static func formatSessionError(_ error: Error) -> String {
        guard let decodingError = error as? DecodingError else {
            return error.localizedDescription
        }
        func pathString(_ codingPath: [CodingKey]) -> String {
            let parts = codingPath.map { $0.stringValue }.filter { !$0.isEmpty }
            return parts.isEmpty ? "root" : parts.joined(separator: ".")
        }
        switch decodingError {
        case .keyNotFound(let key, let ctx):
            return L10n.f("信令或控制消息缺少字段 %@（%@）", key.stringValue, pathString(ctx.codingPath))
        case .valueNotFound(_, let ctx):
            return L10n.f("信令或控制消息字段为空（%@）", pathString(ctx.codingPath))
        case .typeMismatch(let expected, let ctx):
            return L10n.f("信令或控制消息类型不匹配 %@（%@）", String(describing: expected), pathString(ctx.codingPath))
        case .dataCorrupted(let ctx):
            return L10n.f("信令或控制消息格式损坏（%@）", pathString(ctx.codingPath))
        @unknown default:
            return error.localizedDescription
        }
    }

    private func setupPeerConnectionFactoryAndConnection(ice: IceCredentials) {
        let factory: RTCPeerConnectionFactory
        if sessionKind == .agent || sessionKind == .shell || sessionKind == .files {
            self.localVideoCodecs = []
            factory = RTCPeerConnectionFactory(
                encoderFactory: RTCDefaultVideoEncoderFactory(),
                decoderFactory: RTCDefaultVideoDecoderFactory()
            )
        } else {
            let encoderFactory = RTCDefaultVideoEncoderFactory()
            let decoderFactory = DeskPeerVideoDecoderFactory(mode: decoderMode)
            let alreadyBg = withStateLock { () -> Bool in
                self.videoDecoderFactory = decoderFactory
                return self.backgroundPolicy.isBackgrounded
            }
            if alreadyBg {
                decoderFactory.setBackgrounded(true)
            }
            let supported = Set(decoderFactory.supportedCodecs().compactMap { VideoCodec.fromRtpName($0.name) })
            let ordered = [VideoCodec.hevc, .av1, .h264, .vp9, .vp8].filter { supported.contains($0) }
            if ordered.isEmpty && decoderMode == .hardware {
                fail(L10n.t("当前设备没有枚举到可用的硬件视频解码器，请切换自动或软件解码。"), canRetryWithTurn: false)
                return
            }
            self.localVideoCodecs = ordered.isEmpty ? [.vp9, .vp8] : ordered
            factory = RTCPeerConnectionFactory(encoderFactory: encoderFactory, decoderFactory: decoderFactory)
        }
        self.peerFactory = factory

        let iceSpecs = TurnNodeSelector.buildIceServerSpecs(creds: ice, forceTurn: forceTurn)
        if forceTurn && iceSpecs.isEmpty {
            fail(L10n.t("已开启 TURN 中继，但未配置可用的 TURN 服务器。"), canRetryWithTurn: false)
            return
        }
        let config = RTCConfiguration()
        config.sdpSemantics = .unifiedPlan
        config.bundlePolicy = .maxBundle
        config.rtcpMuxPolicy = .require
        config.continualGatheringPolicy = .gatherContinually
        config.iceTransportPolicy = forceTurn ? .relay : .all
        if !forceTurn {
            config.iceCheckMinInterval = NSNumber(value: 15)
            config.iceCheckIntervalWeakConnectivity = NSNumber(value: 20)
        }
        if !iceSpecs.isEmpty {
            config.iceServers = iceSpecs.map { spec in
                if let username = spec.username, !username.isEmpty {
                    return RTCIceServer(urlStrings: spec.urls, username: username, credential: spec.credential ?? "")
                }
                return RTCIceServer(urlStrings: spec.urls)
            }
        }

        let constraints = RTCMediaConstraints(mandatoryConstraints: nil, optionalConstraints: nil)
        guard let pc = factory.peerConnection(with: config, constraints: constraints, delegate: self) else {
            fail(L10n.t("初始化 WebRTC PeerConnection 失败"), canRetryWithTurn: false)
            return
        }

        let dcControlCfg = RTCDataChannelConfiguration()
        dcControlCfg.isOrdered = true
        let ctrl = pc.dataChannel(forLabel: Wire.channelControl, configuration: dcControlCfg)
        ctrl?.delegate = self

        if sessionKind == .agent {
            let dcAgentCfg = RTCDataChannelConfiguration()
            dcAgentCfg.isOrdered = true
            let ag = pc.dataChannel(forLabel: DataChannelLabels.agent, configuration: dcAgentCfg)
            ag?.delegate = self
            withStateLock {
                self.peerConnection = pc
                self.controlChannel = ctrl
                self.agentChannel = ag
            }
            return
        }

        if sessionKind == .shell {
            let dcTerminalCfg = RTCDataChannelConfiguration()
            dcTerminalCfg.isOrdered = true
            let term = pc.dataChannel(forLabel: DataChannelLabels.terminal, configuration: dcTerminalCfg)
            term?.delegate = self
            withStateLock {
                self.peerConnection = pc
                self.controlChannel = ctrl
                self.terminalChannel = term
            }
            return
        }

        if sessionKind == .files {
            let dcFSCfg = RTCDataChannelConfiguration()
            dcFSCfg.isOrdered = true
            let fsDC = pc.dataChannel(forLabel: DataChannelLabels.fs, configuration: dcFSCfg)
            fsDC?.delegate = self

            let dcFilesCfg = RTCDataChannelConfiguration()
            dcFilesCfg.isOrdered = true
            let filesDC = pc.dataChannel(forLabel: DataChannelLabels.files, configuration: dcFilesCfg)
            filesDC?.delegate = self

            withStateLock {
                self.peerConnection = pc
                self.controlChannel = ctrl
                self.fsChannel = fsDC
                self.filesChannel = filesDC
            }
            return
        }

        let dcInputCfg = RTCDataChannelConfiguration()
        dcInputCfg.isOrdered = true
        let inp = pc.dataChannel(forLabel: Wire.channelInput, configuration: dcInputCfg)
        inp?.delegate = self

        let dcPointerCfg = RTCDataChannelConfiguration()
        dcPointerCfg.isOrdered = false
        dcPointerCfg.maxRetransmits = 0
        let ptr = pc.dataChannel(forLabel: Wire.channelPointer, configuration: dcPointerCfg)
        ptr?.delegate = self

        let dcTerminalCfg = RTCDataChannelConfiguration()
        dcTerminalCfg.isOrdered = true
        let term = pc.dataChannel(forLabel: DataChannelLabels.terminal, configuration: dcTerminalCfg)
        term?.delegate = self

        let dcFSCfg = RTCDataChannelConfiguration()
        dcFSCfg.isOrdered = true
        let fsDC = pc.dataChannel(forLabel: DataChannelLabels.fs, configuration: dcFSCfg)
        fsDC?.delegate = self

        let dcFilesCfg = RTCDataChannelConfiguration()
        dcFilesCfg.isOrdered = true
        let filesDC = pc.dataChannel(forLabel: DataChannelLabels.files, configuration: dcFilesCfg)
        filesDC?.delegate = self

        withStateLock {
            self.peerConnection = pc
            self.controlChannel = ctrl
            self.inputChannel = inp
            self.pointerChannel = ptr
            self.terminalChannel = term
            self.fsChannel = fsDC
            self.filesChannel = filesDC
        }
    }

    private func handleEnvelope(_ env: Envelope, myDeviceId: String) async throws {
        guard env.sessionId == nil || env.sessionId == sessionId else { return }
        switch env.type {
        case Wire.typeSessionAccept:
            let payload = try env.decodePayload(SessionAcceptPayload.self)
            guard payload?.accepted == true else {
                let rawReason = payload?.reason?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                let msg = rawReason.isEmpty ? L10n.t("对端拒绝了连接") : SignalErrorFormatter.format(rawReason)
                fail(msg, canRetryWithTurn: false)
                return
            }
            if sessionKind == .agent && payload?.isAgentSession != true {
                fail(L10n.t("目标设备的 DeskPeer 版本过旧，暂不支持远程 AI Agent，请升级被控端后重试。"), canRetryWithTurn: false)
                return
            }
            if sessionKind == .shell && payload?.isShellSession != true && payload?.headless != true {
                fail(L10n.t("目标设备的 DeskPeer 版本过旧，暂不支持远程 Shell 模式，请升级被控端后重试。"), canRetryWithTurn: false)
                return
            }
            if sessionKind == .files && payload?.isFilesSession != true {
                fail(L10n.t("目标设备的 DeskPeer 版本过旧，暂不支持文件传输模式，请升级被控端后重试。"), canRetryWithTurn: false)
                return
            }
            let isAgent = (sessionKind == .agent) || (payload?.isAgentSession == true)
            let isShell = !isAgent && ((sessionKind == .shell) || (payload?.isShellSession == true))
            let isFiles = !isAgent && !isShell && ((sessionKind == .files) || (payload?.isFilesSession == true))
            let isHeadless = !isAgent && !isShell && !isFiles && (payload?.headless ?? false)
            let skipVideo = isAgent || isShell || isFiles || isHeadless
            let alreadyStarted = withStateLock { () -> Bool in
                requestTimeoutWorkItem?.cancel()
                requestTimeoutWorkItem = nil
                if negotiationStarted || closed {
                    return true
                }
                negotiationStarted = true
                latestPhase = .negotiating
                if isHeadless {
                    headlessMode = true
                }
                if isShell {
                    shellModeFlag = true
                }
                if isAgent {
                    agentModeFlag = true
                }
                if isFiles {
                    filesModeFlag = true
                }
                peerNatType = payload?.natType?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                peerNatPortStep = payload?.natPortStep ?? 0
                return false
            }
            if alreadyStarted { return }
            updateState {
                $0.phase = .negotiating
                if isHeadless {
                    $0.headlessMode = true
                }
                if isShell {
                    $0.shellMode = true
                    $0.sessionKind = .shell
                }
                if isAgent {
                    $0.agentMode = true
                    $0.sessionKind = .agent
                }
                if isFiles {
                    $0.filesMode = true
                    $0.sessionKind = .files
                }
                if isAgent {
                    $0.statusDetail = L10n.t("对端已同意，正在建立 AI Agent 安全通道…")
                } else if isShell {
                    $0.statusDetail = L10n.t("对端已同意，正在建立远程 Shell 安全通道…")
                } else if isFiles {
                    $0.statusDetail = L10n.t("对端已同意，正在建立文件传输安全通道…")
                } else if isHeadless {
                    $0.statusDetail = L10n.t("对端已同意，正在建立命令行通道…")
                } else {
                    $0.statusDetail = L10n.t("对端已同意，正在生成媒体协商…")
                }
            }
            startNegotiationTimeout(seconds: 20)
            let agentCodecs = (payload?.videoCodecs ?? []).compactMap { VideoCodec.fromWire($0) }
            let remoteHWEncoders = (payload?.videoCaps?.hardwareEncoders ?? []).compactMap { VideoCodec.fromWire($0)?.takeIfNonAuto }
            if !remoteHWEncoders.isEmpty {
                updateState { $0.remoteHardwareEncoders = remoteHWEncoders }
            }
            try await beginOfferAfterAccept(agentCodecs: agentCodecs, skipVideo: skipVideo, myDeviceId: myDeviceId)

        case Wire.typeSessionReject:
            let payload = try? env.decodePayload(SessionAcceptPayload.self)
            let rawReason = payload?.reason?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            let msg = rawReason.isEmpty ? L10n.t("对端拒绝连接") : SignalErrorFormatter.format(rawReason)
            fail(msg, canRetryWithTurn: false)

        case Wire.typeSignalAnswer:
            guard let payload = try env.decodePayload(SignalPayload.self) else { return }
            let pub = target.publicKey ?? ""
            if !guest && (pub.isEmpty || !SecureMessageCrypto.hasEd25519PublicKey(publicBundle: pub)) {
                fail(L10n.t("目标设备的安全密钥为空或不完整，请重启对方电脑上的 DeskPeer 后重试连接。"), canRetryWithTurn: false)
                return
            }
            if !pub.isEmpty && SecureMessageCrypto.hasEd25519PublicKey(publicBundle: pub) {
                let verified = SecureMessageCrypto.verifySdpFingerprint(
                    publicBundle: pub,
                    sessionId: sessionId,
                    fromDeviceId: target.id,
                    toDeviceId: myDeviceId,
                    role: "answer",
                    sdp: payload.sdp,
                    signature: payload.fingerprintSignature ?? ""
                )
                if !verified {
                    fail(L10n.t("会话安全签名校验失败，请重启本机和目标电脑上的 DeskPeer 后重新连接。"), canRetryWithTurn: false)
                    return
                }
            }
            let sanitizedAnswerSdp = IceIpv6Policy.prioritizeAndFilterRemoteSdp(
                sdp: payload.sdp,
                p2pOnly: !forceTurn
            )
            let sdp = RTCSessionDescription(type: .answer, sdp: sanitizedAnswerSdp)
            let pc = withStateLock { peerConnection }
            pc?.setRemoteDescription(sdp) { [weak self] err in
                guard let self else { return }
                if let err {
                    self.fail(err.localizedDescription, canRetryWithTurn: false)
                    return
                }
                let (buffered, activePc, isClosed) = self.withStateLock {
                    if self.closed {
                        return ([RTCIceCandidate](), nil as RTCPeerConnection?, true)
                    }
                    self.remoteDescriptionSet = true
                    self.remoteDescriptionSetAtUptime = ProcessInfo.processInfo.systemUptime
                    let copy = self.pendingIceCandidates
                    self.pendingIceCandidates.removeAll()
                    return (copy, self.peerConnection, false)
                }
                guard !isClosed, let activePc else { return }
                let ordered = buffered.sorted { IceIpv6Policy.isGlobalIpv6Candidate($0.sdp) && !IceIpv6Policy.isGlobalIpv6Candidate($1.sdp) }
                for cand in ordered {
                    activePc.add(cand) { _ in }
                    self.maybeSchedulePeerSequentialPunch(candidate: cand)
                }
            }

        case Wire.typeSignalIce:
            guard let payload = try env.decodePayload(IcePayload.self) else {
                return
            }
            let trimmedCandidate = payload.candidate.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !trimmedCandidate.isEmpty,
                  VideoCodecNegotiation.isRemoteIceCandidateAllowed(trimmedCandidate, forceTurn: forceTurn) else {
                return
            }
            let prioritizedSdp = IceIpv6Policy.prioritizeIceCandidateSdp(trimmedCandidate)
            let isSrflx = PeerNatPunchPlanner.isSrflxCandidate(prioritizedSdp)
            let candidate = RTCIceCandidate(
                sdp: prioritizedSdp,
                sdpMLineIndex: payload.sdpMLineIndex,
                sdpMid: payload.sdpMid
            )
            let (canAddNow, pc) = withStateLock { () -> (Bool, RTCPeerConnection?) in
                if closed { return (false, nil) }
                if isSrflx { remoteSrflxCount += 1 }
                let canAdd = remoteDescriptionSet
                if !canAdd {
                    pendingIceCandidates.append(candidate)
                }
                return (canAdd, peerConnection)
            }
            if canAddNow {
                pc?.add(candidate) { _ in }
                maybeSchedulePeerSequentialPunch(candidate: candidate)
            }

        case Wire.typeSessionEnd:
            let payload = try? env.decodePayload(SessionEndPayload.self)
            let reason = payload?.reason ?? L10n.t("会话已结束")
            DispatchQueue.main.async {
                var next = self.state
                if next.phase != .ended && next.phase != .error {
                    next.phase = .ended
                    next.statusDetail = reason
                    self.state = next
                }
                self.close()
            }

        case Wire.typeError:
            let payload = try? env.decodePayload(ErrorPayload.self)
            let message = SignalErrorFormatter.format(payload?.message)
            let phase = withStateLock { latestPhase }
            if phase != .connected {
                fail(message, canRetryWithTurn: false)
            } else {
                updateState { $0.warning = message }
            }

        default:
            break
        }
    }

    private func beginOfferAfterAccept(agentCodecs: [VideoCodec], skipVideo: Bool, myDeviceId: String) async throws {
        let (pc, socket) = withStateLock { (peerConnection, signalSocket) }
        guard let pc, let socket else { return }

        let constraints = RTCMediaConstraints(mandatoryConstraints: nil, optionalConstraints: nil)
        let chosenOffer: RTCSessionDescription

        if skipVideo {
            withStateLock {
                self.videoTransceivers = []
            }
            let rawOffer: RTCSessionDescription = try await withCheckedThrowingContinuation { cont in
                pc.offer(for: constraints) { desc, err in
                    if let err { cont.resume(throwing: err) }
                    else if let desc { cont.resume(returning: desc) }
                    else { cont.resume(throwing: ApiException(status: 0, code: "offer_failed", message: "Offer is nil")) }
                }
            }
            try await withCheckedThrowingContinuation { (cont: CheckedContinuation<Void, Error>) in
                pc.setLocalDescription(rawOffer) { err in
                    if let err { cont.resume(throwing: err) }
                    else { cont.resume() }
                }
            }
            chosenOffer = rawOffer
            DispatchQueue.main.async {
                self.videoWatchdog?.cancel()
                self.videoWatchdog = nil
                self.activeVideoCodec = .auto
                var next = self.state
                next.phase = .negotiating
                let (isAgentMode, isShellMode, isFilesMode, isHeadlessMode) = self.withStateLock {
                    (self.agentModeFlag, self.shellModeFlag, self.filesModeFlag, self.headlessMode)
                }
                if isAgentMode {
                    next.agentMode = true
                    next.statusDetail = self.forceTurn ? L10n.t("正在建立 TURN AI Agent 安全通道…") : L10n.t("正在建立 WebRTC P2P AI Agent 通道…")
                } else if isShellMode {
                    next.shellMode = true
                    next.statusDetail = self.forceTurn ? L10n.t("正在建立 TURN 远程 Shell 安全通道…") : L10n.t("正在建立 WebRTC P2P 远程 Shell 通道…")
                } else if isFilesMode {
                    next.filesMode = true
                    next.statusDetail = self.forceTurn ? L10n.t("正在建立 TURN 文件传输安全通道…") : L10n.t("正在建立 WebRTC P2P 文件传输通道…")
                } else {
                    if isHeadlessMode {
                        next.headlessMode = true
                    }
                    next.statusDetail = self.forceTurn ? L10n.t("正在建立 TURN 命令行安全通道…") : L10n.t("正在建立 WebRTC P2P 命令行通道…")
                }
                next.negotiatedVideoCodecs = []
                next.videoCodec = .auto
                self.state = next
            }
        } else {
            let remotePool = agentCodecs.isEmpty ? [.vp9, .vp8] : agentCodecs
            let negotiated = VideoCodecNegotiation.negotiationOrder(local: localVideoCodecs, remote: remotePool)
            guard !negotiated.isEmpty else {
                fail(L10n.t("没有可用的 RTP 视频编码（AV1/VP9/VP8）。"), canRetryWithTurn: false)
                return
            }

            var transceivers: [(RTCRtpTransceiver, VideoCodec)] = []
            var addedCodecs: [VideoCodec] = []
            let recvInit = RTCRtpTransceiverInit()
            recvInit.direction = .recvOnly
            recvInit.streamIds = ["deskpeer"]
            for codec in negotiated {
                if let t = pc.addTransceiver(of: .video, init: recvInit) {
                    transceivers.append((t, codec))
                    addedCodecs.append(codec)
                }
            }
            guard !addedCodecs.isEmpty else {
                fail(L10n.t("初始化视频接收通道失败"), canRetryWithTurn: false)
                return
            }
            withStateLock {
                self.videoTransceivers = transceivers
            }

            let rawOffer: RTCSessionDescription = try await withCheckedThrowingContinuation { cont in
                pc.offer(for: constraints) { desc, err in
                    if let err { cont.resume(throwing: err) }
                    else if let desc { cont.resume(returning: desc) }
                    else { cont.resume(throwing: ApiException(status: 0, code: "offer_failed", message: "Offer is nil")) }
                }
            }

            let presentInOffer = VideoCodecNegotiation.codecsPresentInOfferSdp(rawOffer.sdp)
            let effectiveAdded = addedCodecs.filter { presentInOffer.isEmpty || presentInOffer.contains($0) }
            let codecsForOffer = effectiveAdded.isEmpty ? addedCodecs : effectiveAdded
            let pinnedSdpString = VideoCodecNegotiation.pinVideoOfferSdp(sdp: rawOffer.sdp, codecs: codecsForOffer)
            let pinnedDesc = RTCSessionDescription(type: .offer, sdp: pinnedSdpString)

            var selectedOffer = pinnedDesc
            var chosenCodecs = codecsForOffer
            do {
                try await withCheckedThrowingContinuation { (cont: CheckedContinuation<Void, Error>) in
                    pc.setLocalDescription(pinnedDesc) { err in
                        if let err { cont.resume(throwing: err) }
                        else { cont.resume() }
                    }
                }
            } catch {
                // If libwebrtc rejects SDP rewriting for secondary m-lines, fall back to unmodified offer.
                try await withCheckedThrowingContinuation { (cont: CheckedContinuation<Void, Error>) in
                    pc.setLocalDescription(rawOffer) { err in
                        if let err { cont.resume(throwing: err) }
                        else { cont.resume() }
                    }
                }
                selectedOffer = rawOffer
                let fallbackCodecs = VideoCodecNegotiation.firstCodecsPerVideoSection(sdp: rawOffer.sdp)
                    .filter { codecsForOffer.contains($0) }
                if !fallbackCodecs.isEmpty {
                    let remaining = codecsForOffer.filter { !fallbackCodecs.contains($0) }
                    chosenCodecs = fallbackCodecs + remaining
                } else if let autoFirst = VideoCodecNegotiation.automaticCodec(negotiated: codecsForOffer) {
                    chosenCodecs = [autoFirst] + codecsForOffer.filter { $0 != autoFirst }
                }
            }
            chosenOffer = selectedOffer

            let initialCodec: VideoCodec?
            if autoCodecRequested {
                initialCodec = VideoCodecNegotiation.automaticCodec(negotiated: chosenCodecs)
            } else if chosenCodecs.contains(preferredCodec) {
                initialCodec = preferredCodec
            } else {
                initialCodec = VideoCodecNegotiation.automaticCodec(negotiated: chosenCodecs)
            }
            let resolvedInitial = initialCodec ?? .auto

            DispatchQueue.main.async {
                self.activeVideoCodec = resolvedInitial
                var next = self.state
                next.phase = .negotiating
                next.statusDetail = L10n.t("正在建立 WebRTC P2P 加密通道…")
                next.negotiatedVideoCodecs = chosenCodecs
                next.videoCodec = resolvedInitial
                if !self.autoCodecRequested && !chosenCodecs.contains(self.preferredCodec) {
                    next.selectedCodecPreference = resolvedInitial
                }
                self.state = next
            }
        }

        let outgoingOfferSdp = IceIpv6Policy.prioritizeAndFilterSdp(
            sdp: chosenOffer.sdp,
            forceRelay: forceTurn,
            p2pOnly: !forceTurn
        )
        let sig: String?
        if guest {
            sig = nil
        } else {
            sig = try SecureMessageCrypto.signSdpFingerprint(
                identity: identity,
                sessionId: sessionId,
                fromDeviceId: myDeviceId,
                toDeviceId: target.id,
                role: "offer",
                sdp: outgoingOfferSdp
            )
        }
        let offerEnv = try Envelope.make(
            type: Wire.typeSignalOffer,
            sessionId: sessionId,
            deviceId: myDeviceId,
            targetDeviceId: target.id,
            payloadObject: SignalPayload(type: "offer", sdp: outgoingOfferSdp, fingerprintSignature: sig)
        )
        try await socket.send(offerEnv)

        let queuedLocalIce = withStateLock { () -> [RTCIceCandidate] in
            offerSent = true
            let copy = pendingLocalIceCandidates
            pendingLocalIceCandidates.removeAll()
            return copy
        }.sorted { IceIpv6Policy.isGlobalIpv6Candidate($0.sdp) && !IceIpv6Policy.isGlobalIpv6Candidate($1.sdp) }
        for candidate in queuedLocalIce {
            await sendLocalIce(candidate, myDeviceId: myDeviceId, socket: socket)
        }
    }

    private func sendLocalIce(_ candidate: RTCIceCandidate, myDeviceId: String, socket: SignalSocket) async {
        guard !myDeviceId.isEmpty, !isClosed() else { return }
        guard let env = try? Envelope.make(
            type: Wire.typeSignalIce,
            sessionId: sessionId,
            deviceId: myDeviceId,
            targetDeviceId: target.id,
            payloadObject: IcePayload(candidate: candidate.sdp, sdpMid: candidate.sdpMid, sdpMLineIndex: candidate.sdpMLineIndex)
        ) else {
            return
        }
        try? await socket.send(env)
    }

    private func startRequestTimeout(seconds: TimeInterval) {
        let item = DispatchWorkItem { [weak self] in
            guard let self else { return }
            let pending = self.withStateLock { !self.closed && !self.negotiationStarted }
            guard pending else { return }
            self.fail(L10n.t("等待对端响应超时，请确认被控端在线并允许连接"), canRetryWithTurn: false)
        }
        withStateLock {
            requestTimeoutWorkItem?.cancel()
            if closed || negotiationStarted {
                item.cancel()
                requestTimeoutWorkItem = nil
            } else {
                requestTimeoutWorkItem = item
                DispatchQueue.global(qos: .userInitiated).asyncAfter(deadline: .now() + seconds, execute: item)
            }
        }
    }

    private func startNegotiationTimeout(seconds: TimeInterval) {
        let item = DispatchWorkItem { [weak self] in
            guard let self else { return }
            let (isClosed, hasAnswer, phase) = self.withStateLock {
                (self.closed, self.remoteDescriptionSet, self.latestPhase)
            }
            guard !isClosed, phase == .negotiating else { return }
            let message: String
            if !hasAnswer {
                message = L10n.t("对端未返回媒体应答 (SDP Answer 超时)")
            } else if self.forceTurn {
                message = L10n.t("TURN 中继建连超时，请检查信令与中继服务状态")
            } else {
                message = L10n.t("P2P 直连超时，可尝试手动启用 TURN") + self.p2pDiagSuffix()
            }
            self.fail(message, canRetryWithTurn: hasAnswer && !self.forceTurn)
        }
        withStateLock {
            negotiationTimeoutWorkItem?.cancel()
            if closed {
                item.cancel()
                negotiationTimeoutWorkItem = nil
            } else {
                negotiationTimeoutWorkItem = item
                DispatchQueue.global(qos: .userInitiated).asyncAfter(deadline: .now() + seconds, execute: item)
            }
        }
    }

    private func activateVideoCodecOnMain(_ codec: VideoCodec, forceNewGeneration: Bool = false) {
        guard !isClosed(), !state.isNonVideoMode, !withStateLock({ isNonVideoModeLocked }) else { return }
        let shouldRearm = codec != activeVideoCodec ||
            forceNewGeneration ||
            (codec.isRtp && attachedVideoTrack == nil && videoWatchdog == nil)
        guard shouldRearm else { return }

        videoWatchdog?.cancel()
        videoWatchdog = nil
        if codec != activeVideoCodec {
            watchdogRetryCount = 0
        }
        activeVideoCodec = codec
        let generation = withStateLock { () -> UInt64 in
            activeVideoGeneration &+= 1
            return activeVideoGeneration
        }
        _ = generation
        fallbackRequestedGeneration = nil

        var next = state
        next.videoCodec = codec
        next.fps = nil
        next.framesReceived = nil
        next.framesDecoded = nil
        next.framesDropped = nil
        next.decoderImplementation = nil
        next.videoFrameSeen = false
        state = next

        syncRendererSinkOnMain()
        maybeArmVideoWatchdogOnMain()
    }

    private func detachActiveFrameProxyOnMain() {
        if let proxy = activeFrameProxy {
            attachedVideoTrack?.remove(proxy)
            activeFrameProxy = nil
        }
    }

    private func syncRendererSinkOnMain() {
        let targetTrack = activeVideoCodec.isRtp ? remoteVideoTracks[activeVideoCodec] : nil
        if attachedVideoTrack !== targetTrack || activeFrameProxy == nil {
            detachActiveFrameProxyOnMain()
            attachedVideoTrack = targetTrack
            withStateLock {
                activeVideoTrackId = targetTrack?.trackId
            }
        }
        guard let renderer = videoRenderer, let track = attachedVideoTrack else { return }
        if isBackgrounded {
            detachActiveFrameProxyOnMain()
            track.isEnabled = false
            SessionBackgroundCoordinator.setMetalViewsPaused(true, in: renderer)
            return
        }
        track.isEnabled = true
        detachActiveFrameProxyOnMain()
        let generation = withStateLock { activeVideoGeneration }
        let codec = activeVideoCodec
        let proxy = VideoFrameProxyRenderer(
            target: renderer,
            paused: isBackgrounded,
            onFirstFrame: { [weak self] size in
                DispatchQueue.main.async {
                    self?.onFirstFrameObservedOnMain(codec: codec, generation: generation, size: size)
                }
            },
            onFrameResumed: { [weak self] in
                DispatchQueue.main.async {
                    self?.onVideoFrameResumedOnMain()
                }
            }
        )
        activeFrameProxy = proxy
        track.add(proxy)
    }

    private func canArmVideoWatchdogOnMain() -> Bool {
        !isClosed() &&
            !isBackgrounded &&
            !state.isNonVideoMode &&
            !withStateLock({ isNonVideoModeLocked }) &&
            activeVideoCodec.isRtp &&
            !state.videoFrameSeen &&
            state.phase == .connected &&
            state.controlReady &&
            videoRenderer != nil
    }

    private func maybeArmVideoWatchdogOnMain() {
        guard videoWatchdog == nil, canArmVideoWatchdogOnMain() else { return }
        scheduleVideoWatchdogOnMain(codec: activeVideoCodec, generation: withStateLock { activeVideoGeneration })
    }

    private func scheduleVideoWatchdogOnMain(codec: VideoCodec, generation: UInt64, delayOverrideSec: TimeInterval? = nil) {
        guard canArmVideoWatchdogOnMain(), codec == activeVideoCodec else { return }
        let delaySec = delayOverrideSec ?? VideoCodecNegotiation.firstFrameWatchdogSeconds(for: codec)
        let work = DispatchWorkItem { [weak self] in
            guard let self, !self.isClosed(),
                  self.activeVideoCodec == codec,
                  self.withStateLock({ self.activeVideoGeneration }) == generation,
                  self.fallbackRequestedGeneration != generation,
                  !self.state.videoFrameSeen else {
                return
            }
            self.videoWatchdog = nil
            if RemoteSessionPolicy.shouldDeferCodecStallWatchdog(
                transientDesktopWarningActive: L10n.matches(self.state.warning, RemoteSessionPolicy.desktopUnavailableWarningKey)
            ) {
                self.scheduleVideoWatchdogOnMain(codec: codec, generation: generation, delayOverrideSec: 4.0)
                return
            }
            guard let target = VideoCodecNegotiation.nextFallback(active: codec, negotiated: self.state.negotiatedVideoCodecs) else {
                if self.watchdogRetryCount == 0 {
                    self.watchdogRetryCount += 1
                    self.sendVideoSettings(codecOverride: codec)
                    self.scheduleVideoWatchdogOnMain(codec: codec, generation: generation)
                    return
                }
                self.fail(L10n.f("%@ 未收到视频帧，已停止拉流。", codec.hudLabel), canRetryWithTurn: false)
                return
            }
            self.fallbackRequestedGeneration = generation
            self.autoCodecRequested = false
            self.pendingCodecSwitch = target
            self.pendingCodecSwitchPrevious = codec
            self.pendingCodecSwitchAt = ProcessInfo.processInfo.systemUptime
            self.sendControl(
                ControlMessage(
                    type: "video.fallback",
                    codec: target.wireValue,
                    message: "iOS \(codec.wireValue) produced no frame"
                )
            )
            self.updateState {
                $0.selectedCodecPreference = target
                $0.warning = L10n.f("%@ 未出帧，已自动切换为 %@", codec.hudLabel, target.hudLabel)
            }
            self.activateVideoCodecOnMain(target, forceNewGeneration: true)
        }
        videoWatchdog = work
        DispatchQueue.main.asyncAfter(deadline: .now() + delaySec, execute: work)
    }

    private func handleVideoStatusOnMain(_ msg: ControlMessage) {
        let statusCodecs = (msg.codecs ?? [])
            .compactMap { VideoCodec.fromWire($0) }
            .filter { localVideoCodecs.contains($0) }
        var uniqueStatusCodecs: [VideoCodec] = []
        for c in statusCodecs where !uniqueStatusCodecs.contains(c) {
            uniqueStatusCodecs.append(c)
        }
        let reported = VideoCodec.fromWire(msg.codec)?.takeIfNonAuto
            ?? VideoCodec.fromTransport(msg.transport)?.takeIfNonAuto
            ?? VideoCodec.fromWire(msg.video?.codec)?.takeIfNonAuto

        var next = state
        if let relay = msg.relay {
            next.pathLabel = relay ? "TURN" : "P2P"
        }
        if !uniqueStatusCodecs.isEmpty {
            next.negotiatedVideoCodecs = uniqueStatusCodecs
        }
        if let capsHw = msg.videoCaps?.hardwareEncoders, !capsHw.isEmpty {
            next.remoteHardwareEncoders = capsHw.compactMap { VideoCodec.fromWire($0)?.takeIfNonAuto }
        }
        if let v = msg.video {
            if v.fps > 0 && SessionMediaPolicy.shouldApplyPolicyFps(videoFrameSeen: next.videoFrameSeen, currentFps: next.fps) {
                next.fps = v.fps
            }
            if SessionMediaPolicy.shouldApplyPolicyDimensions(videoFrameSeen: next.videoFrameSeen, currentWidth: next.frameWidth, currentHeight: next.frameHeight) {
                if v.width > 0 { next.frameWidth = v.width }
                if v.height > 0 { next.frameHeight = v.height }
            }
            next.activeEncoderSpeed = EncoderSpeed.fromWireActive(v.encoderSpeedActive)
        }
        state = next

        guard let reported else { return }

        if autoCodecRequested {
            guard let decision = VideoCodecNegotiation.resolveAutoVideoStatusDecision(
                reported: reported,
                negotiated: state.negotiatedVideoCodecs
            ) else {
                fail(L10n.t("没有可用的 RTP 视频编码（AV1/VP9/VP8）。"), canRetryWithTurn: false)
                return
            }
            lastReportedVideoCodec = reported
            pendingCodecSwitch = nil
            pendingCodecSwitchPrevious = nil
            let targetCodec = decision.activateCodec
            activateVideoCodecOnMain(
                targetCodec,
                forceNewGeneration: targetCodec != activeVideoCodec || attachedVideoTrack == nil
            )
        } else {
            lastReportedVideoCodec = reported
            if let pending = pendingCodecSwitch {
                if reported == pending {
                    pendingCodecSwitch = nil
                    pendingCodecSwitchPrevious = nil
                } else if VideoCodecNegotiation.shouldIgnoreStalePendingCodecStatus(
                    reported: reported,
                    pending: pending,
                    previous: pendingCodecSwitchPrevious,
                    statusCodecs: uniqueStatusCodecs,
                    elapsedSeconds: ProcessInfo.processInfo.systemUptime - pendingCodecSwitchAt
                ) {
                    return
                } else {
                    pendingCodecSwitch = nil
                    pendingCodecSwitchPrevious = nil
                }
            }
            applyReportedVideoCodecOnMain(reported)
        }
    }

    private func applyReportedVideoCodecOnMain(_ reported: VideoCodec) {
        let previous = activeVideoCodec
        let changed = reported != previous
        activateVideoCodecOnMain(reported, forceNewGeneration: changed || (reported.isRtp && attachedVideoTrack == nil))
        guard changed else { return }
        var next = state
        next.selectedCodecPreference = reported
        if previous.isRtp {
            next.warning = L10n.f("%@ 不可用，已回退到 %@", previous.hudLabel, reported.hudLabel)
        }
        state = next
    }

    private func codecForTrack(_ track: RTCVideoTrack, receiver: RTCRtpReceiver) -> VideoCodec? {
        let trackId = track.trackId
        if trackId.hasPrefix("screen-") {
            let suffix = String(trackId.dropFirst("screen-".count))
            if let mapped = VideoCodec.fromWire(suffix)?.takeIfNonAuto {
                return mapped
            }
        }
        let transceivers = withStateLock { videoTransceivers }
        if let pair = transceivers.first(where: { $0.transceiver.receiver.receiverId == receiver.receiverId }) {
            return pair.codec
        }
        return state.negotiatedVideoCodecs.first { remoteVideoTracks[$0] == nil }
    }

    private func maybeSchedulePeerSequentialPunch(candidate: RTCIceCandidate) {
        guard let remoteIp = PeerNatPunchPlanner.extractPublicIPv4FromSrflx(candidate.sdp) else { return }
        let planInput = withStateLock { () -> (String, String, Int, Int)? in
            if forceTurn || closed || everConnected || punchedPeerIps.contains(remoteIp) || punchedPeerIps.count >= PeerNatPunchPlanner.maxPunchPeerIps {
                return nil
            }
            return (localNatResult.type, peerNatType, peerNatPortStep, punchedPeerIps.count)
        }
        guard let (localNat, peerNat, peerStep, targetIdx) = planInput else { return }
        let waves = PeerNatPunchPlanner.planPeerPunchWaves(
            localNatType: localNat,
            peerNatType: peerNat,
            peerNatPortStep: peerStep,
            candidateSdp: candidate.sdp,
            sdpMid: candidate.sdpMid,
            sdpMLineIndex: candidate.sdpMLineIndex,
            targetIpIndex: targetIdx
        )
        guard !waves.isEmpty else { return }
        withStateLock {
            if forceTurn || closed || everConnected || punchedPeerIps.contains(remoteIp) || punchedPeerIps.count >= PeerNatPunchPlanner.maxPunchPeerIps {
                return
            }
            punchedPeerIps.insert(remoteIp)
            for wave in waves {
                let item = DispatchWorkItem { [weak self] in
                    guard let self else { return }
                    let activePc = self.withStateLock { () -> RTCPeerConnection? in
                        if self.closed || self.everConnected { return nil }
                        return self.peerConnection
                    }
                    guard let activePc else { return }
                    for syn in wave.candidates {
                        activePc.add(RTCIceCandidate(sdp: syn.candidateSdp, sdpMLineIndex: syn.sdpMLineIndex, sdpMid: syn.sdpMid)) { _ in }
                    }
                }
                peerPunchWorkItems.append(item)
                DispatchQueue.global(qos: .userInitiated).asyncAfter(deadline: .now() + wave.delaySeconds, execute: item)
            }
        }
    }

    private func p2pDiagSuffix() -> String {
        if forceTurn { return "" }
        let (nat, peerNat, localSrflx, remoteSrflx) = withStateLock {
            (localNatResult, peerNatType, localSrflxCount, remoteSrflxCount)
        }
        return PeerNatPunchPlanner.formatP2PDiagnosticSuffix(
            localNat: nat.type,
            peerNat: peerNat,
            localSrflx: localSrflx,
            remoteSrflx: remoteSrflx,
            multiIp: nat.isMultiIp
        )
    }

    private func handleP2PIceFailure(_ reasonMessage: String) {
        let (shouldFailNow, remainingSec, shouldCreateTimer) = withStateLock { () -> (Bool, TimeInterval, Bool) in
            if closed || fatalHandled { return (false, 0, false) }
            let remMs = PeerNatPunchPlanner.remainingP2PPunchGraceMs(
                forceTurn: forceTurn,
                everConnected: everConnected,
                remoteAnswerAtUptime: remoteDescriptionSetAtUptime,
                nowUptime: ProcessInfo.processInfo.systemUptime
            )
            if remMs <= 0 {
                return (true, 0, false)
            }
            if p2pIceGraceWorkItem != nil {
                return (false, 0, false)
            }
            return (false, Double(remMs) / 1000.0, true)
        }
        if shouldFailNow {
            fail(reasonMessage, canRetryWithTurn: !forceTurn)
            return
        }
        guard shouldCreateTimer else { return }
        let item = DispatchWorkItem { [weak self] in
            guard let self else { return }
            let shouldFail = self.withStateLock {
                !self.closed &&
                    !self.everConnected &&
                    self.latestPeerState != .connected &&
                    self.latestIceState != .connected &&
                    self.latestIceState != .completed
            }
            if shouldFail {
                self.fail(reasonMessage, canRetryWithTurn: !self.forceTurn)
            }
        }
        withStateLock {
            if closed || fatalHandled || p2pIceGraceWorkItem != nil {
                item.cancel()
            } else {
                p2pIceGraceWorkItem = item
                DispatchQueue.global(qos: .userInitiated).asyncAfter(deadline: .now() + remainingSec, execute: item)
            }
        }
    }

    private func fail(_ message: String, canRetryWithTurn: Bool = false) {
        let (shouldFail, capturedMode, capturedEverConnected, capturedHasAnswer) = withStateLock { () -> (Bool, String, Bool, Bool) in
            if fatalHandled || closed {
                return (false, "", false, false)
            }
            fatalHandled = true
            latestPhase = .error
            requestTimeoutWorkItem?.cancel()
            requestTimeoutWorkItem = nil
            negotiationTimeoutWorkItem?.cancel()
            negotiationTimeoutWorkItem = nil
            disconnectGraceWorkItem?.cancel()
            disconnectGraceWorkItem = nil
            p2pIceGraceWorkItem?.cancel()
            p2pIceGraceWorkItem = nil
            peerPunchWorkItems.forEach { $0.cancel() }
            peerPunchWorkItems.removeAll()
            punchedPeerIps.removeAll()
            pointerFlushWorkItem?.cancel()
            pointerFlushWorkItem = nil
            return (true, requestMode, everConnected, remoteDescriptionSet)
        }
        guard shouldFail else { return }

        let allowTurnRetry = canRetryWithTurn
        let allowAutoRetryP2P = allowTurnRetry &&
            !forceTurn &&
            !guest &&
            capturedMode != Wire.modeAttended &&
            !capturedEverConnected &&
            capturedHasAnswer
        DispatchQueue.main.async {
            var next = self.state
            next.phase = .error
            next.error = message
            next.statusDetail = message
            next.canRetryWithTurn = allowTurnRetry
            next.canAutoRetryP2P = allowAutoRetryP2P
            self.state = next
        }
        close()
    }

    func updateState(_ transform: @escaping @Sendable (inout SessionUiState) -> Void) {
        DispatchQueue.main.async {
            guard !self.withStateLock({ self.fatalHandled || self.closed }) else { return }
            var next = self.state
            transform(&next)
            if next != self.state {
                self.state = next
            }
        }
    }

    private func startStatsPolling() {
        let shouldStart = withStateLock { () -> Bool in
            if closed || statsRunning { return false }
            statsRunning = true
            return true
        }
        guard shouldStart else { return }
        let task = Task { [weak self] in
            defer {
                self?.withStateLock {
                    self?.statsRunning = false
                    self?.statsTask = nil
                }
            }
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 1_000_000_000)
                guard !Task.isCancelled, let self else { return }
                let (pc, activeTrackId, statsGen) = self.withStateLock {
                    self.closed ? (nil, nil, UInt64(0)) : (self.peerConnection, self.activeVideoTrackId, self.activeVideoGeneration)
                }
                guard let pc else { return }
                pc.statistics { [weak self] report in
                    guard let self, !self.isClosed() else { return }
                    let generationStillValid = self.withStateLock { !self.closed && self.activeVideoGeneration == statsGen }
                    var selectedPairId: String?
                    for (_, stat) in report.statistics where stat.type == "transport" {
                        if let pid = stat.values["selectedCandidatePairId"] as? String, !pid.isEmpty {
                            selectedPairId = pid
                            break
                        }
                    }

                    var selectedPair: RTCStatistics?
                    if let selectedPairId {
                        selectedPair = report.statistics[selectedPairId]
                    }
                    if selectedPair == nil {
                        selectedPair = report.statistics.values.first { stat in
                            guard stat.type == "candidate-pair" else { return false }
                            let nominated = (stat.values["nominated"] as? NSNumber)?.boolValue ?? false
                            let succeeded = (stat.values["state"] as? String) == "succeeded"
                            return nominated && succeeded
                        } ?? report.statistics.values.first { stat in
                            stat.type == "candidate-pair" && (stat.values["state"] as? String) == "succeeded"
                        }
                    }

                    var parsedRttMs: Int?
                    var resolvedPathLabel: String?
                    if let pair = selectedPair {
                        if let rttSeconds = (pair.values["currentRoundTripTime"] as? NSNumber)?.doubleValue,
                           rttSeconds.isFinite,
                           rttSeconds > 0 {
                            parsedRttMs = max(1, Int((rttSeconds * 1000.0).rounded()))
                        }
                        let localId = pair.values["localCandidateId"] as? String
                        let remoteId = pair.values["remoteCandidateId"] as? String
                        let localType = localId.flatMap { report.statistics[$0]?.values["candidateType"] as? String }
                        let remoteType = remoteId.flatMap { report.statistics[$0]?.values["candidateType"] as? String }
                        if localType != nil || remoteType != nil {
                            resolvedPathLabel = (localType == "relay" || remoteType == "relay") ? "TURN" : "P2P"
                        }
                    }

                    let inboundVideos = report.statistics.values.filter { stat in
                        guard stat.type == "inbound-rtp" else { return false }
                        let kind = (stat.values["kind"] as? String) ?? (stat.values["mediaType"] as? String)
                        return kind == "video"
                    }
                    let preferredInbound: RTCStatistics?
                    if !generationStillValid {
                        preferredInbound = nil
                    } else if let targetTrackId = activeTrackId, !targetTrackId.isEmpty {
                        preferredInbound = inboundVideos.first { stat in
                            let tid = (stat.values["trackIdentifier"] as? String) ?? (stat.values["trackId"] as? String)
                            return tid == targetTrackId
                        } ?? (inboundVideos.count == 1 ? inboundVideos.first : nil)
                    } else if inboundVideos.count == 1 {
                        preferredInbound = inboundVideos.first
                    } else {
                        let activeCandidates = inboundVideos.filter { stat in
                            let decoded = (stat.values["framesDecoded"] as? NSNumber)?.int64Value ?? 0
                            let fps = (stat.values["framesPerSecond"] as? NSNumber)?.doubleValue ?? 0
                            return decoded > 0 || fps > 0
                        }
                        preferredInbound = activeCandidates.max { a, b in
                            let af = (a.values["framesDecoded"] as? NSNumber)?.int64Value ?? -1
                            let bf = (b.values["framesDecoded"] as? NSNumber)?.int64Value ?? -1
                            return af < bf
                        }
                    }

                    let parsedFps: Int? = (preferredInbound?.values["framesPerSecond"] as? NSNumber)
                        .map(\.doubleValue)
                        .flatMap { $0.isFinite ? Int($0.rounded()) : nil }
                    let parsedWidth = (preferredInbound?.values["frameWidth"] as? NSNumber)?.intValue
                    let parsedHeight = (preferredInbound?.values["frameHeight"] as? NSNumber)?.intValue
                    let parsedFramesReceived = (preferredInbound?.values["framesReceived"] as? NSNumber)?.int64Value
                    let parsedFramesDecoded = (preferredInbound?.values["framesDecoded"] as? NSNumber)?.int64Value
                    let parsedFramesDropped = (preferredInbound?.values["framesDropped"] as? NSNumber)?.int64Value
                    let parsedDecoderImpl = (preferredInbound?.values["decoderImplementation"] as? String)?
                        .trimmingCharacters(in: .whitespacesAndNewlines)
                    let nonEmptyDecoderImpl = parsedDecoderImpl?.isEmpty == false ? parsedDecoderImpl : nil

                    if parsedRttMs != nil ||
                        resolvedPathLabel != nil ||
                        parsedFps != nil ||
                        parsedWidth != nil ||
                        parsedHeight != nil ||
                        parsedFramesReceived != nil ||
                        parsedFramesDecoded != nil ||
                        parsedFramesDropped != nil ||
                        nonEmptyDecoderImpl != nil {
                        self.updateState {
                            if let parsedRttMs { $0.rttMs = parsedRttMs }
                            if let resolvedPathLabel { $0.pathLabel = resolvedPathLabel }
                            guard self.withStateLock({ !self.closed && self.activeVideoGeneration == statsGen }) else {
                                return
                            }
                            if let parsedFps, ($0.videoFrameSeen || parsedFps > 0) { $0.fps = parsedFps }
                            if let parsedWidth, parsedWidth > 0 { $0.frameWidth = parsedWidth }
                            if let parsedHeight, parsedHeight > 0 { $0.frameHeight = parsedHeight }
                            if let parsedFramesReceived { $0.framesReceived = parsedFramesReceived }
                            if let parsedFramesDecoded { $0.framesDecoded = parsedFramesDecoded }
                            if let parsedFramesDropped { $0.framesDropped = parsedFramesDropped }
                            if let nonEmptyDecoderImpl { $0.decoderImplementation = nonEmptyDecoderImpl }
                        }
                    }
                }
            }
        }
        withStateLock {
            if closed {
                statsRunning = false
                task.cancel()
            } else {
                statsTask = task
            }
        }
    }
}

private final class NatProbeOnceBox: @unchecked Sendable {
    private let lock = NSLock()
    private var resumed = false

    func tryResume() -> Bool {
        lock.lock()
        defer { lock.unlock() }
        if resumed { return false }
        resumed = true
        return true
    }
}

private final class VideoFrameProxyRenderer: NSObject, RTCVideoRenderer {
    private weak var target: RTCVideoRenderer?
    private let onFirstFrame: (CGSize) -> Void
    private let onFrameResumed: () -> Void
    private let lock = NSLock()
    private var paused: Bool
    private var notified = false
    private var notifyResume = false

    init(
        target: RTCVideoRenderer,
        paused: Bool,
        onFirstFrame: @escaping (CGSize) -> Void,
        onFrameResumed: @escaping () -> Void = {}
    ) {
        self.target = target
        self.paused = paused
        self.onFirstFrame = onFirstFrame
        self.onFrameResumed = onFrameResumed
        super.init()
    }

    func notifyNextFrame() {
        lock.lock()
        notifyResume = true
        lock.unlock()
    }

    func setPaused(_ paused: Bool) {
        lock.lock()
        self.paused = paused
        lock.unlock()
    }

    func setSize(_ size: CGSize) {
        lock.lock()
        defer { lock.unlock() }
        guard !paused else { return }
        target?.setSize(size)
    }

    func renderFrame(_ frame: RTCVideoFrame?) {
        var notifySize: CGSize?
        var fireResumed = false
        lock.lock()
        if paused {
            lock.unlock()
            return
        }
        if let frame {
            if !notified {
                notified = true
                notifySize = CGSize(width: Int(frame.width), height: Int(frame.height))
            }
            if notifyResume {
                notifyResume = false
                fireResumed = true
            }
        }
        target?.renderFrame(frame)
        lock.unlock()
        if let notifySize {
            onFirstFrame(notifySize)
        }
        if fireResumed {
            onFrameResumed()
        }
    }
}

private extension VideoCodec {
    var takeIfNonAuto: VideoCodec? {
        self == .auto ? nil : self
    }
}

extension WebRTCSessionEngine: RTCPeerConnectionDelegate {
    public func peerConnection(_ peerConnection: RTCPeerConnection, didChange stateChanged: RTCSignalingState) {}
    public func peerConnection(_ peerConnection: RTCPeerConnection, didAdd stream: RTCMediaStream) {}
    public func peerConnection(_ peerConnection: RTCPeerConnection, didRemove stream: RTCMediaStream) {}
    public func peerConnectionShouldNegotiate(_ peerConnection: RTCPeerConnection) {}
    public func peerConnection(_ peerConnection: RTCPeerConnection, didRemove candidates: [RTCIceCandidate]) {}

    public func peerConnection(_ peerConnection: RTCPeerConnection, didOpen dataChannel: RTCDataChannel) {
        dataChannel.delegate = self
        if dataChannel.label == DataChannelLabels.agent {
            withStateLock {
                if !closed && agentChannel == nil {
                    agentChannel = dataChannel
                }
            }
            if dataChannel.readyState == .open {
                onAgentChannelOpen()
            }
        } else if dataChannel.label == DataChannelLabels.terminal {
            withStateLock {
                if !closed && terminalChannel == nil {
                    terminalChannel = dataChannel
                }
            }
            if dataChannel.readyState == .open {
                maybeOpenTerminal()
            }
        } else if dataChannel.label == DataChannelLabels.fs {
            withStateLock {
                if !closed && fsChannel == nil {
                    fsChannel = dataChannel
                }
            }
            if dataChannel.readyState == .open {
                onFSChannelOpen()
            }
        } else if dataChannel.label == DataChannelLabels.files {
            withStateLock {
                if !closed && filesChannel == nil {
                    filesChannel = dataChannel
                }
            }
            if dataChannel.readyState == .open {
                onFilesChannelStateChanged(isOpen: true, readyState: dataChannel.readyState)
            }
        }
    }

    public func peerConnection(_ peerConnection: RTCPeerConnection, didChange newState: RTCIceConnectionState) {
        let deferBg = withStateLock { () -> Bool in
            latestIceState = newState
            if newState == .connected || newState == .completed {
                backgroundPolicy.markConnected()
                p2pIceGraceWorkItem?.cancel()
                p2pIceGraceWorkItem = nil
                peerPunchWorkItems.forEach { $0.cancel() }
                peerPunchWorkItems.removeAll()
                return false
            }
            if newState == .failed {
                return backgroundPolicy.onTransportEvent(.failed) == .deferUntilForeground
            }
            if newState == .disconnected {
                return backgroundPolicy.onTransportEvent(.disconnected) == .deferUntilForeground
            }
            return false
        }
        if deferBg {
            updateState {
                $0.warning = L10n.t("后台保持中，返回后将自动恢复…")
            }
            return
        }
        if newState == .failed {
            let msg = forceTurn ? L10n.t("TURN 中继建连失败") : (L10n.t("P2P 直连失败，可尝试手动启用 TURN") + p2pDiagSuffix())
            let shouldGrace = withStateLock { !forceTurn && !everConnected }
            if shouldGrace {
                handleP2PIceFailure(msg)
            } else {
                fail(msg, canRetryWithTurn: !forceTurn)
            }
        }
    }

    public func peerConnection(_ peerConnection: RTCPeerConnection, didChange newState: RTCPeerConnectionState) {
        withStateLock {
            latestPeerState = newState
        }
        switch newState {
        case .connected:
            withStateLock {
                everConnected = true
                backgroundPolicy.markConnected()
                negotiationTimeoutWorkItem?.cancel()
                negotiationTimeoutWorkItem = nil
                disconnectGraceWorkItem?.cancel()
                disconnectGraceWorkItem = nil
                p2pIceGraceWorkItem?.cancel()
                p2pIceGraceWorkItem = nil
                peerPunchWorkItems.forEach { $0.cancel() }
                peerPunchWorkItems.removeAll()
            }
            updateState {
                $0.phase = .connected
                $0.statusDetail = self.forceTurn ? L10n.t("TURN 中继已连接") : L10n.t("WebRTC P2P 已直连")
                if L10n.matches($0.warning, "网络连接暂时中断，正在等待自动恢复…") || L10n.matches($0.warning, "后台保持中，返回后将自动恢复…") {
                    $0.warning = nil
                }
            }
            DispatchQueue.main.async {
                self.maybeArmVideoWatchdogOnMain()
            }
            startStatsPolling()
        case .disconnected:
            let shouldDefer = withStateLock { () -> Bool in
                let deferIt = backgroundPolicy.onTransportEvent(.disconnected) == .deferUntilForeground
                if deferIt {
                    disconnectGraceWorkItem?.cancel()
                    disconnectGraceWorkItem = nil
                }
                return deferIt
            }
            if shouldDefer {
                updateState {
                    $0.warning = L10n.t("后台保持中，返回后将自动恢复…")
                }
                return
            }
            updateState {
                $0.warning = L10n.t("网络连接暂时中断，正在等待自动恢复…")
            }
            let graceItem = DispatchWorkItem { [weak self] in
                guard let self else { return }
                let stillNotConnected = self.withStateLock {
                    !self.closed && self.latestPeerState != .connected && !self.backgroundPolicy.isBackgrounded
                }
                if stillNotConnected {
                    let msg = self.forceTurn
                        ? L10n.t("TURN 中继连接中断")
                        : (L10n.t("P2P 直连已中断，可尝试重新连接或启用 TURN") + self.p2pDiagSuffix())
                    self.fail(msg, canRetryWithTurn: !self.forceTurn)
                }
            }
            withStateLock {
                disconnectGraceWorkItem?.cancel()
                if closed {
                    graceItem.cancel()
                    disconnectGraceWorkItem = nil
                } else {
                    disconnectGraceWorkItem = graceItem
                    DispatchQueue.global(qos: .userInitiated).asyncAfter(deadline: .now() + 12.0, execute: graceItem)
                }
            }
        case .failed:
            let shouldDefer = withStateLock { () -> Bool in
                let deferIt = backgroundPolicy.onTransportEvent(.failed) == .deferUntilForeground
                if deferIt {
                    disconnectGraceWorkItem?.cancel()
                    disconnectGraceWorkItem = nil
                }
                return deferIt
            }
            if shouldDefer {
                updateState {
                    $0.warning = L10n.t("后台保持中，返回后将自动恢复…")
                }
                return
            }
            let msg = forceTurn ? L10n.t("TURN 中继建连失败") : (L10n.t("P2P 直连失败，可尝试手动启用 TURN") + p2pDiagSuffix())
            let shouldGrace = withStateLock { !forceTurn && !everConnected }
            if shouldGrace {
                handleP2PIceFailure(msg)
            } else {
                fail(msg, canRetryWithTurn: !forceTurn)
            }
        case .closed:
            let shouldDefer = withStateLock { () -> Bool in
                let deferIt = backgroundPolicy.onTransportEvent(.closed) == .deferUntilForeground
                if deferIt {
                    disconnectGraceWorkItem?.cancel()
                    disconnectGraceWorkItem = nil
                }
                return deferIt
            }
            if shouldDefer {
                updateState {
                    $0.warning = L10n.t("后台保持中，返回后将自动恢复…")
                }
                return
            }
            let shouldEnd = withStateLock { !closed && !fatalHandled && latestPhase != .error }
            if shouldEnd {
                updateState {
                    $0.phase = .ended
                    $0.statusDetail = L10n.t("WebRTC 连接已关闭")
                }
            }
        default:
            break
        }
    }

    public func peerConnection(_ peerConnection: RTCPeerConnection, didChange newState: RTCIceGatheringState) {}

    public func peerConnection(_ peerConnection: RTCPeerConnection, didGenerate candidate: RTCIceCandidate) {
        guard VideoCodecNegotiation.isIceCandidateAllowed(candidate.sdp, forceTurn: forceTurn) else { return }
        let prioritizedSdp = IceIpv6Policy.prioritizeIceCandidateSdp(candidate.sdp)
        let prioritized = (prioritizedSdp == candidate.sdp)
            ? candidate
            : RTCIceCandidate(sdp: prioritizedSdp, sdpMLineIndex: candidate.sdpMLineIndex, sdpMid: candidate.sdpMid)
        let isSrflx = PeerNatPunchPlanner.isSrflxCandidate(prioritized.sdp)
        let (shouldSend, socket, devId) = withStateLock { () -> (Bool, SignalSocket?, String) in
            if closed { return (false, nil, "") }
            if isSrflx { localSrflxCount += 1 }
            if !offerSent {
                pendingLocalIceCandidates.append(prioritized)
                return (false, nil, "")
            }
            return (true, signalSocket, localDeviceId)
        }
        guard shouldSend, let socket, !devId.isEmpty else { return }
        Task {
            await sendLocalIce(prioritized, myDeviceId: devId, socket: socket)
        }
    }

    public func peerConnection(_ peerConnection: RTCPeerConnection, didAdd rtpReceiver: RTCRtpReceiver, streams mediaStreams: [RTCMediaStream]) {
        guard let track = rtpReceiver.track as? RTCVideoTrack else { return }
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            guard let codec = self.codecForTrack(track, receiver: rtpReceiver) else { return }
            self.remoteVideoTracks[codec] = track
            if self.activeVideoCodec == .auto {
                self.activeVideoCodec = VideoCodecNegotiation.automaticCodec(negotiated: self.state.negotiatedVideoCodecs) ?? codec
            }
            if codec == self.activeVideoCodec {
                self.syncRendererSinkOnMain()
                self.maybeArmVideoWatchdogOnMain()
            }
        }
    }
}

extension WebRTCSessionEngine: RTCDataChannelDelegate {
    public func dataChannelDidChangeState(_ dataChannel: RTCDataChannel) {
        let isOpen = (dataChannel.readyState == .open)
        if dataChannel.label == Wire.channelControl {
            updateState { $0.controlReady = isOpen }
            if isOpen {
                DispatchQueue.main.async {
                    guard !self.isClosed() else { return }
                    if !self.state.isNonVideoMode && !self.withStateLock({ self.isNonVideoModeLocked }) {
                        self.sendVideoSettings(codecOverride: self.state.selectedCodecPreference)
                        self.maybeArmVideoWatchdogOnMain()
                    }
                }
            }
        } else if dataChannel.label == Wire.channelInput {
            updateState { $0.inputReady = isOpen }
        } else if dataChannel.label == DataChannelLabels.terminal {
            if isOpen {
                maybeOpenTerminal()
            } else if dataChannel.readyState == .closed || dataChannel.readyState == .closing {
                withStateLock {
                    terminalOpenSent = false
                    if (shellModeFlag || headlessMode) && backgroundPolicy.isBackgrounded {
                        _ = backgroundPolicy.onTransportEvent(.disconnected)
                    }
                }
                updateState {
                    if !$0.terminalExited {
                        $0.terminalReady = false
                    }
                }
            }
        } else if dataChannel.label == DataChannelLabels.agent {
            if isOpen {
                onAgentChannelOpen()
            } else {
                let channelState = dataChannel.readyState
                if channelState == .closed || channelState == .closing {
                    let isChannelClosed = (channelState == .closed)
                    let (nextGen, shouldFailForeground) = withStateLock { () -> (UInt64, Bool) in
                        agentPtyOpenSent = false
                        agentPtyOpening = false
                        agentPtyReady = false
                        agentPtyActiveRequestId = nil
                        agentPtyPendingReady = false
                        agentPtyPublishScheduled = false
                        agentPtyResizeWorkItem?.cancel()
                        agentPtyResizeWorkItem = nil
                        agentPtyGeneration &+= 1
                        agentCatalogRequested = false
                        agentAwaitingFreshCatalog = true
                        agentPendingListDirsRequestId = nil
                        agentStaleListDirsRequestIds.removeAll()
                        if agentModeFlag && backgroundPolicy.isBackgrounded {
                            _ = backgroundPolicy.onTransportEvent(.disconnected)
                        }
                        let fgClosed = isChannelClosed &&
                            !closed &&
                            !fatalHandled &&
                            agentModeFlag &&
                            everConnected &&
                            !backgroundPolicy.isBackgrounded
                        return (agentPtyGeneration, fgClosed)
                    }
                    if shouldFailForeground {
                        DispatchQueue.main.async {
                            var next = self.state
                            next.agentState.ptyGeneration = nextGen
                            next.agentState = AgentStreamReducer.pauseForTransportDisconnect(state: next.agentState)
                            self.state = next
                        }
                        let msg = forceTurn
                            ? L10n.t("TURN 中继连接中断")
                            : (L10n.t("P2P 直连已中断，可尝试重新连接或启用 TURN") + p2pDiagSuffix())
                        fail(msg, canRetryWithTurn: !forceTurn)
                    } else {
                        updateState {
                            $0.agentState.ptyGeneration = nextGen
                            $0.agentState = AgentStreamReducer.pauseForTransportDisconnect(state: $0.agentState)
                        }
                    }
                }
            }
        } else if dataChannel.label == DataChannelLabels.fs {
            onFSChannelStateChanged(isOpen: isOpen, readyState: dataChannel.readyState)
        } else if dataChannel.label == DataChannelLabels.files {
            onFilesChannelStateChanged(isOpen: isOpen, readyState: dataChannel.readyState)
        }
    }

    public func dataChannel(_ dataChannel: RTCDataChannel, didReceiveMessageWith buffer: RTCDataBuffer) {
        if dataChannel.label == DataChannelLabels.agent {
            handleAgentBuffer(buffer.data)
            return
        }
        if dataChannel.label == DataChannelLabels.terminal {
            handleTerminalBuffer(buffer.data)
            return
        }
        if dataChannel.label == DataChannelLabels.fs {
            handleFSBuffer(buffer.data)
            return
        }
        if dataChannel.label == DataChannelLabels.files {
            handleFilesBuffer(buffer.data)
            return
        }
        guard dataChannel.label == Wire.channelControl,
              let msg = try? Wire.decoder.decode(ControlMessage.self, from: buffer.data) else {
            return
        }
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            if let monitors = msg.monitors {
                let hadMonitors = !self.state.monitors.isEmpty
                let previousSelected = self.state.selectedMonitor
                let previousMonitor = self.state.monitors.first { $0.id == previousSelected }
                var next = self.state
                next.monitors = monitors
                let resolved = RemoteSessionPolicy.resolveSelectedMonitor(
                    monitors: monitors,
                    currentSelected: next.selectedMonitor,
                    reportedMonitorId: msg.monitorId
                )
                next.selectedMonitor = resolved.selectedId
                let nextMonitor = monitors.first { $0.id == resolved.selectedId }
                let selectedGeometryChanged = previousMonitor?.width != nextMonitor?.width ||
                    previousMonitor?.height != nextMonitor?.height ||
                    previousMonitor?.refreshRate != nextMonitor?.refreshRate
                self.state = next
                if resolved.shouldRequestSelect, let selectedId = resolved.selectedId {
                    self.sendControl(ControlMessage(type: "monitor.select", monitorId: selectedId))
                }
                if !monitors.isEmpty && (!hadMonitors || previousSelected != resolved.selectedId || selectedGeometryChanged) && self.state.controlReady {
                    self.sendVideoSettings()
                }
            }
            if let perms = msg.permissions {
                let prevFilesAllowed = self.state.permissions.files
                var next = self.state
                next.permissions = perms
                let actions = (msg.systemActions ?? [])
                    .map { $0.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() }
                    .filter { !$0.isEmpty }
                next.supportedSystemActions = Set(actions)
                self.state = next
                if prevFilesAllowed != perms.files {
                    self.handleFilesPermissionChangedOnMain(allowed: perms.files)
                }
            }
            if msg.type == Wire.controlCursorShape, let shape = msg.cursor {
                // Mobile controllers use the remote OS cursor shape to decide
                // when a tap landed on a text field and the phone IME should open.
                if self.state.remoteCursorShape != shape {
                    var next = self.state
                    next.remoteCursorShape = shape
                    self.state = next
                }
            }
            if msg.type == Wire.controlTextInputFocus, msg.enabled == true {
                var next = self.state
                next.remoteTextInputFocusSeq &+= 1
                self.state = next
            }
            if msg.type == Wire.controlScreenLockState {
                let locked = msg.locked == true
                if !locked {
                    let clearWarn = self.warningIsSecureDesktop
                    self.warningIsSecureDesktop = false
                    if self.state.remoteScreenLocked || self.state.remoteSecureDesktopBlocked || clearWarn {
                        var next = self.state
                        next.remoteScreenLocked = false
                        next.remoteSecureDesktopBlocked = false
                        if clearWarn {
                            next.warning = nil
                        }
                        self.state = next
                    }
                } else if !self.state.remoteScreenLocked {
                    var next = self.state
                    next.remoteScreenLocked = true
                    self.state = next
                }
            }
            switch msg.type {
            case Wire.controlTerminalMode:
                if msg.enabled == true {
                    self.enableHeadlessModeOnMain(shellHint: msg.message)
                }
            case Wire.controlAgentMode:
                if msg.enabled == true {
                    self.enableAgentModeOnMain()
                }
            case Wire.controlFilesMode:
                if msg.enabled == true {
                    self.enableFilesModeOnMain()
                }
            case Wire.controlFileProgress:
                self.handleControlFileProgressOnMain(msg)
            case "video.status":
                self.handleVideoStatusOnMain(msg)
            case "error":
                let text = RemoteSessionPolicy.localizedRemoteError(code: msg.code, message: msg.message)
                if msg.code == Wire.errorCodeFileTransfer {
                    self.fileTransferCoordinator?.handleRemoteTransferError(text, rawMessage: msg.message)
                    var next = self.state
                    next.fileManagerState.bannerError = text
                    next.warning = text
                    self.state = next
                } else if RemoteSessionPolicy.isFatalRemoteError(code: msg.code, message: msg.message) {
                    self.fail(text, canRetryWithTurn: false)
                } else {
                    if RemoteSessionPolicy.isTransientDesktopUnavailableError(code: msg.code, message: msg.message) {
                        self.activeFrameProxy?.notifyNextFrame()
                    }
                    let isSec = RemoteSessionPolicy.isSecureDesktopBlockedError(code: msg.code, message: msg.message)
                    self.warningIsSecureDesktop = isSec
                    var next = self.state
                    next.warning = text
                    if isSec {
                        next.remoteSecureDesktopBlocked = true
                    }
                    self.state = next
                }
            default:
                if let v = msg.video {
                    var next = self.state
                    if v.fps > 0 && SessionMediaPolicy.shouldApplyPolicyFps(videoFrameSeen: next.videoFrameSeen, currentFps: next.fps) {
                        next.fps = v.fps
                    }
                    if SessionMediaPolicy.shouldApplyPolicyDimensions(videoFrameSeen: next.videoFrameSeen, currentWidth: next.frameWidth, currentHeight: next.frameHeight) {
                        if v.width > 0 { next.frameWidth = v.width }
                        if v.height > 0 { next.frameHeight = v.height }
                    }
                    if let c = VideoCodec.fromWire(v.codec)?.takeIfNonAuto {
                        next.videoCodec = c
                    }
                    self.state = next
                }
            }
        }
    }
}
