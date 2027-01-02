import DeskPeerCore
import Foundation
import PhotosUI
import SwiftUI
import UIKit
import UserNotifications

private enum LastSessionTarget {
    case device(target: Device, pin: String?, permissions: Permissions?, sessionKind: SessionKind)
    case guest(code: String, pin: String?, permissions: Permissions, sessionKind: SessionKind)
}

struct UpdateUiState: Equatable {
    var checking: Bool = false
    var checked: Bool = false
    var available: AppReleaseInfo? = nil
    var downloading: Bool = false
    var downloadProgress: Double = 0
    var downloadedFileURL: URL? = nil
    var errorMessage: String? = nil
    var errorGuide: UpdateErrorGuide? = nil
}

struct DownloadedIpaShareItem: Identifiable {
    let id = UUID()
    let fileURL: URL
}

struct SessionChromeSnapshot: Equatable {
    var targetName: String
    var targetPlatform: String
    var phase: SessionPhase
    var statusDetail: String
    var error: String?
    var warning: String?
    var canRetryWithTurn: Bool
    var permissions: Permissions
    var monitors: [MonitorInfo]
    var selectedMonitor: Int?
    var selectedCodecPreference: VideoCodec
    var videoCodec: VideoCodec
    var negotiatedVideoCodecs: [VideoCodec]
    var remoteHardwareEncoders: [VideoCodec]
    var requestedFps: Int
    var resolutionPreset: ResolutionPreset
    var bitrateCapMbps: Int
    var relayBitrateCapMbps: Int
    var activeTurnMaxKbps: Int
    var encoderSpeed: EncoderSpeed
    var activeEncoderSpeed: EncoderSpeed?
    var frameWidth: Int?
    var frameHeight: Int?
    var videoFrameSeen: Bool
    /// Remote host cursor shape (`"text"` means the pointer is over an input field).
    var remoteCursorShape: String
    /// Monotonic pulse incremented when the host reports focused editable text input after a click.
    var remoteTextInputFocusSeq: Int
    var remoteScreenLocked: Bool
    var remoteSecureDesktopBlocked: Bool
    var headlessMode: Bool
    var shellMode: Bool
    var agentMode: Bool
    var filesMode: Bool

    init(from s: SessionUiState) {
        self.targetName = s.targetName
        self.targetPlatform = s.targetPlatform
        self.phase = s.phase
        self.statusDetail = s.statusDetail
        self.error = s.error
        self.warning = s.warning
        self.canRetryWithTurn = s.canRetryWithTurn
        self.permissions = s.permissions
        self.monitors = s.monitors
        self.selectedMonitor = s.selectedMonitor
        self.selectedCodecPreference = s.selectedCodecPreference
        self.videoCodec = s.videoCodec
        self.negotiatedVideoCodecs = s.negotiatedVideoCodecs
        self.remoteHardwareEncoders = s.remoteHardwareEncoders
        self.requestedFps = s.requestedFps
        self.resolutionPreset = s.resolutionPreset
        self.bitrateCapMbps = s.bitrateCapMbps
        self.relayBitrateCapMbps = s.relayBitrateCapMbps
        self.activeTurnMaxKbps = s.activeTurnMaxKbps
        self.encoderSpeed = s.encoderSpeed
        self.activeEncoderSpeed = s.activeEncoderSpeed
        self.frameWidth = s.frameWidth
        self.frameHeight = s.frameHeight
        self.videoFrameSeen = s.videoFrameSeen
        self.remoteCursorShape = s.remoteCursorShape
        self.remoteTextInputFocusSeq = s.remoteTextInputFocusSeq
        self.remoteScreenLocked = s.remoteScreenLocked
        self.remoteSecureDesktopBlocked = s.remoteSecureDesktopBlocked
        self.headlessMode = s.headlessMode
        self.shellMode = s.shellMode
        self.agentMode = s.agentMode
        self.filesMode = s.filesMode
    }
}

@MainActor
final class SessionChromeStore: ObservableObject {
    @Published var chrome: SessionChromeSnapshot?

    func publish(_ state: SessionUiState?) {
        let next = state.map(SessionChromeSnapshot.init(from:))
        if chrome != next {
            chrome = next
        }
    }
}

@MainActor
final class SessionTelemetryStore: ObservableObject {
    @Published var fps: Int?
    @Published var rttMs: Int?
    @Published var pathLabel: String = "P2P"
    @Published var decoderImplementation: String?
    @Published var framesReceived: Int64?
    @Published var framesDecoded: Int64?
    @Published var framesDropped: Int64?

    func publish(_ state: SessionUiState?) {
        guard let state else {
            fps = nil
            rttMs = nil
            pathLabel = "P2P"
            decoderImplementation = nil
            framesReceived = nil
            framesDecoded = nil
            framesDropped = nil
            return
        }
        if fps != state.fps { fps = state.fps }
        if rttMs != state.rttMs { rttMs = state.rttMs }
        if pathLabel != state.pathLabel { pathLabel = state.pathLabel }
        if decoderImplementation != state.decoderImplementation { decoderImplementation = state.decoderImplementation }
        if framesReceived != state.framesReceived { framesReceived = state.framesReceived }
        if framesDecoded != state.framesDecoded { framesDecoded = state.framesDecoded }
        if framesDropped != state.framesDropped { framesDropped = state.framesDropped }
    }
}

@MainActor
final class SessionTerminalStore: ObservableObject {
    @Published var headlessMode: Bool = false
    @Published var shellMode: Bool = false
    @Published var lines: [String] = []
    @Published var shell: String = ""
    @Published var shellId: String = ""
    @Published var defaultShell: String = ""
    @Published var shells: [ShellProfile] = []
    @Published var canManageShells: Bool = false
    @Published var activeRequestId: String = ""
    @Published var title: String = ""
    @Published var ready: Bool = false
    @Published var exited: Bool = false
    @Published var exitCode: Int? = nil
    @Published var error: String? = nil

    func publish(_ state: SessionUiState?) {
        guard let state else {
            if headlessMode { headlessMode = false }
            if shellMode { shellMode = false }
            if !lines.isEmpty { lines = [] }
            if !shell.isEmpty { shell = "" }
            if !shellId.isEmpty { shellId = "" }
            if !defaultShell.isEmpty { defaultShell = "" }
            if !shells.isEmpty { shells = [] }
            if canManageShells { canManageShells = false }
            if !activeRequestId.isEmpty { activeRequestId = "" }
            if !title.isEmpty { title = "" }
            if ready { ready = false }
            if exited { exited = false }
            if exitCode != nil { exitCode = nil }
            if error != nil { error = nil }
            return
        }
        if headlessMode != state.headlessMode { headlessMode = state.headlessMode }
        if shellMode != state.shellMode { shellMode = state.shellMode }
        if lines != state.terminalLines { lines = state.terminalLines }
        if shell != state.terminalShell { shell = state.terminalShell }
        if shellId != state.terminalShellId { shellId = state.terminalShellId }
        if defaultShell != state.terminalDefaultShell { defaultShell = state.terminalDefaultShell }
        if shells != state.terminalShells { shells = state.terminalShells }
        if canManageShells != state.terminalCanManageShells { canManageShells = state.terminalCanManageShells }
        if activeRequestId != state.terminalActiveRequestId { activeRequestId = state.terminalActiveRequestId }
        if title != state.terminalTitle { title = state.terminalTitle }
        if ready != state.terminalReady { ready = state.terminalReady }
        if exited != state.terminalExited { exited = state.terminalExited }
        if exitCode != state.terminalExitCode { exitCode = state.terminalExitCode }
        if error != state.terminalError { error = state.terminalError }
    }
}

@MainActor
final class SessionAgentStore: ObservableObject {
    @Published var agentMode: Bool = false
    @Published var state: AgentSessionState = AgentSessionState()

    private weak var engine: WebRTCSessionEngine?

    func bind(_ engine: WebRTCSessionEngine?) {
        self.engine = engine
        if engine == nil {
            if agentMode { agentMode = false }
            if state != AgentSessionState() { state = AgentSessionState() }
        }
    }

    func publish(_ uiState: SessionUiState?) {
        guard let uiState else {
            if agentMode { agentMode = false }
            if state != AgentSessionState() { state = AgentSessionState() }
            return
        }
        if agentMode != uiState.agentMode { agentMode = uiState.agentMode }
        if state != uiState.agentState { state = uiState.agentState }
    }

    func requestCatalog(refresh: Bool = false) { engine?.requestAgentCatalog(refresh: refresh) }
    func addRoot(_ cwd: String) { engine?.addAgentRoot(cwd) }
    func selectAgent(_ agentId: String) { engine?.selectAgent(agentId) }
    func selectWorkspace(_ cwd: String) { engine?.selectAgentWorkspace(cwd) }
    func selectModeOption(_ mode: String) { engine?.selectAgentModeOption(mode) }
    func selectModel(_ model: String) { engine?.selectAgentModel(model) }
    func selectEffort(_ effort: String) { engine?.selectAgentEffort(effort) }
    func listDirs(cwd: String) { engine?.listAgentDirs(cwd: cwd) }
    func requestHistory() { engine?.requestAgentHistory() }
    @discardableResult
    func sendPrompt(_ prompt: String) -> Bool { engine?.sendAgentPrompt(prompt) ?? false }
    @discardableResult
    func sendPromptNow(_ prompt: String) -> Bool { engine?.sendAgentPromptNow(prompt) ?? false }
    func uploadAttachment(name: String, mimeType: String, data: Data) {
        engine?.uploadAgentAttachment(name: name, mimeType: mimeType, data: data)
    }
    func reportAttachmentError(_ message: String) {
        engine?.reportAgentAttachmentError(message)
    }
    func removeAttachment(_ uploadId: String) { engine?.removeAgentAttachment(uploadId) }
    @discardableResult
    func retryMessage(_ messageId: String) -> Bool { engine?.retryAgentMessage(messageId) ?? false }
    func cancelRun() { engine?.cancelAgentRun() }
    func switchMode(_ mode: AgentInteractionMode) { engine?.switchAgentInteractionMode(mode) }
    func openHistory(_ item: AgentHistoryItem) { engine?.openAgentHistory(item) }
    func newConversation() { engine?.newAgentConversation() }
    func sendPtyText(_ text: String) { engine?.sendAgentPtyText(text) }
    func sendPtyBytes(_ data: Data) { engine?.sendAgentPtyBytes(data) }
    func resizePty(cols: Int, rows: Int) { engine?.resizeAgentPty(cols: cols, rows: rows) }
    func clearPty() { engine?.clearAgentPty() }
    func restartPty() { engine?.restartAgentPty() }
    func clearError() { engine?.clearAgentError() }
    func setApprovalPolicy(_ policy: String) { engine?.setAgentApprovalPolicy(policy) }
    func sendApprovalDecision(approvalId: String, decision: String, taskId: String? = nil, runId: String? = nil, optionId: String? = nil) {
        engine?.sendAgentApprovalDecision(approvalId: approvalId, decision: decision, taskId: taskId, runId: runId, optionId: optionId)
    }
    func sendQuestionAnswer(questionId: String, answers: [AgentQuestionAnswerItem], cancelled: Bool = false, taskId: String? = nil, runId: String? = nil) {
        engine?.sendAgentQuestionAnswer(questionId: questionId, answers: answers, cancelled: cancelled, taskId: taskId, runId: runId)
    }
    func requestGitDiff(path: String? = nil, checkpointId: String? = nil, cwdOverride: String? = nil) {
        engine?.requestAgentGitDiff(path: path, checkpointId: checkpointId, cwdOverride: cwdOverride)
    }
    func clearGitDiffOverride() {
        engine?.clearAgentGitDiffOverride()
    }
    func revertGitFile(path: String, checkpointId: String? = nil) {
        engine?.revertAgentGitFile(path: path, checkpointId: checkpointId)
    }
    func rollbackCheckpoint(_ checkpointId: String) {
        engine?.rollbackAgentCheckpoint(checkpointId)
    }
    func readWorkspaceFile(path: String, startLine: Int = 1, maxLines: Int = 200) {
        engine?.readAgentWorkspaceFile(path: path, startLine: startLine, maxLines: maxLines)
    }
    func searchWorkspaceFiles(query: String, limit: Int = 30) {
        engine?.searchAgentWorkspaceFiles(query: query, limit: limit)
    }
    func browseHostFiles(path: String? = nil, allDisks: Bool = false) {
        engine?.browseAgentHostFiles(path: path, allDisks: allDisks)
    }
    func attachHostFile(_ entry: AgentHostEntry) {
        engine?.attachAgentHostFile(entry)
    }
    func requestHostSnapshot(monitorId: Int = 0, maxWidth: Int = 1280) {
        engine?.requestAgentHostSnapshot(monitorId: monitorId, maxWidth: maxWidth)
    }
    func downloadArtifact(artifactId: String? = nil, path: String? = nil) {
        engine?.downloadAgentArtifact(artifactId: artifactId, path: path)
    }
    func attachDownloadedSnapshot(_ snapshot: AgentDownloadedArtifact) {
        engine?.attachDownloadedSnapshotToPrompt(snapshot)
    }
    func requestTaskList() { engine?.requestAgentTaskList() }
    func subscribeToTask(_ taskId: String, sinceSeq: Int64 = 0) {
        engine?.subscribeToAgentTask(taskId, sinceSeq: sinceSeq)
    }
    func cancelTask(_ taskId: String) { engine?.cancelAgentTask(taskId) }
    func deleteTask(_ taskId: String) { engine?.deleteAgentTask(taskId) }
    func handoffAgent(targetAgentId: String, prompt: String, mode: String? = nil) {
        engine?.handoffAgent(targetAgentId: targetAgentId, prompt: prompt, mode: mode)
    }
    func runCrossReview(reviewerAgentId: String? = nil, prompt: String? = nil) {
        engine?.runAgentCrossReview(reviewerAgentId: reviewerAgentId, prompt: prompt)
    }
    func clearCockpitNotice() { engine?.clearAgentCockpitNotice() }
    func showCockpitNotice(_ text: String) { engine?.showAgentCockpitNotice(text) }
    @discardableResult
    func enqueuePrompt(_ prompt: String) -> Bool { engine?.enqueueAgentPrompt(prompt) ?? false }
    func removeQueuedPrompt(at index: Int) { engine?.removeQueuedAgentPrompt(at: index) }
    func clearQueuedPrompts() { engine?.clearQueuedAgentPrompts() }
    @discardableResult
    func steerPrompt(_ prompt: String) -> Bool { engine?.steerAgentPrompt(prompt) ?? false }
    func setUseWorktree(_ enabled: Bool) { engine?.setAgentUseWorktree(enabled) }
    func manageToggleAgent(_ agentId: String, enabled: Bool) { engine?.manageToggleAgent(agentId, enabled: enabled) }
    func manageAddCustomAgent(name: String, binaryPath: String, mode: String, argsRaw: String) {
        engine?.manageAddCustomAgent(name: name, binaryPath: binaryPath, customMode: mode, argsRaw: argsRaw)
    }
    func manageRemoveCustomAgent(_ agentId: String) { engine?.manageRemoveCustomAgent(agentId) }
    func manageSetExternalGuest(_ allow: Bool) { engine?.manageSetExternalGuest(allow) }
    func manageRedetect() { engine?.manageRedetectAgents() }
    func requestGitStatus() { engine?.requestAgentGitStatus() }
    func stageGitFile(path: String, staged: Bool) { engine?.stageAgentGitFile(path: path, staged: staged) }
    func commitGit(message: String) { engine?.commitAgentGit(message: message) }
    func checkoutGitBranch(_ branch: String, create: Bool) { engine?.checkoutAgentGitBranch(branch, create: create) }
    func launchArena(agentIds: [String], prompt: String) { engine?.launchAgentArena(agentIds: agentIds, prompt: prompt) }
    func requestWorktrees() { engine?.requestAgentWorktrees() }
    func applyWorktree(path: String) { engine?.applyAgentWorktree(path: path) }
    func removeWorktree(path: String) { engine?.removeAgentWorktree(path: path) }
    func requestWorkspaceContext() { engine?.requestAgentWorkspaceContext() }
    func togglePinSession(_ item: AgentHistoryItem) { engine?.togglePinAgentSession(item) }
    func deleteSession(_ item: AgentHistoryItem) { engine?.deleteAgentSession(item) }
    func formatTranscriptMarkdown() -> String { engine?.formatAgentTranscriptMarkdown() ?? "" }
    func setCrewModeEnabled(_ enabled: Bool) { engine?.setAgentCrewModeEnabled(enabled) }
    func setCrewAllowedAgents(_ agentIds: [String]) { engine?.setAgentCrewAllowedAgents(agentIds) }
    func toggleCrewAllowedAgent(_ agentId: String) { engine?.toggleAgentCrewAllowedAgent(agentId) }
    func setCrewMaxParallel(_ value: Int) { engine?.setAgentCrewMaxParallel(value) }
    func setCrewSheetOpen(_ open: Bool) { engine?.setAgentCrewSheetOpen(open) }
    func setCrewSteerTarget(dispatchId: String?, interrupt: Bool = true) {
        engine?.setAgentCrewSteerTarget(dispatchId: dispatchId, interrupt: interrupt)
    }
    func selectActiveCrew(_ crewId: String) { engine?.selectActiveAgentCrew(crewId) }
    func dismissFinishedCrew() { engine?.dismissFinishedAgentCrew() }
    func requestCrewList() { engine?.requestAgentCrewList() }
    @discardableResult
    func startCrew(prompt: String, allowedAgents: [String]? = nil, maxParallel: Int? = nil) -> Bool {
        engine?.startAgentCrew(prompt: prompt, allowedAgents: allowedAgents, maxParallel: maxParallel) ?? false
    }
    func sendCrewAction(_ crewAction: String, crewId: String? = nil, dispatchId: String? = nil) {
        engine?.sendAgentCrewAction(crewAction, crewId: crewId, dispatchId: dispatchId)
    }
    @discardableResult
    func confirmOrArmCrewAction(_ crewAction: String, crewId: String? = nil, dispatchId: String? = nil) -> Bool {
        engine?.confirmOrArmAgentCrewAction(crewAction, crewId: crewId, dispatchId: dispatchId) ?? false
    }
    func sendCrewMessage(prompt: String, dispatchId: String? = nil, interrupt: Bool = true, crewId: String? = nil) {
        engine?.sendAgentCrewMessage(prompt: prompt, dispatchId: dispatchId, interrupt: interrupt, crewId: crewId)
    }
    func resolveCrewGate(gateId: String, resolution: String, crewId: String? = nil) {
        engine?.resolveAgentCrewGate(gateId: gateId, resolution: resolution, crewId: crewId)
    }
    func inspectCrewWorkerStream(_ worker: AgentCrewWorker) {
        engine?.inspectAgentCrewWorkerStream(worker)
    }
    func inspectCrewCoordinatorStream() {
        engine?.inspectAgentCrewCoordinatorStream()
    }
}

@MainActor
final class SessionFileManagerStore: ObservableObject {
    @Published var filesMode: Bool = false
    @Published var state: FileManagerState = FileManagerState()

    private weak var engine: WebRTCSessionEngine?

    func bind(_ engine: WebRTCSessionEngine?) {
        self.engine = engine
        if engine == nil {
            if filesMode { filesMode = false }
            if state != FileManagerState() { state = FileManagerState() }
        }
    }

    func publish(_ uiState: SessionUiState?) {
        guard let uiState else {
            if filesMode { filesMode = false }
            if state != FileManagerState() { state = FileManagerState() }
            return
        }
        if filesMode != uiState.filesMode { filesMode = uiState.filesMode }
        if state != uiState.fileManagerState { state = uiState.fileManagerState }
    }

    func prepare() { engine?.prepareFileManager() }
    func loadLocalDir(_ path: String) { engine?.loadLocalDir(path) }
    func refreshLocalDir() { engine?.refreshLocalDir() }
    func goUpLocalDir() { engine?.goUpLocalDir() }
    func toggleLocalSelection(_ path: String) { engine?.toggleLocalSelection(path) }
    func toggleLocalSelectAll() { engine?.toggleLocalSelectAll() }
    func setLocalFilter(_ query: String) { engine?.setLocalFilter(query) }
    func createLocalDir(name: String) { engine?.createLocalDir(name: name) }
    func renameLocal(path: String, newName: String) { engine?.renameLocal(path: path, newName: newName) }
    func deleteLocal(paths: [String]) { engine?.deleteLocal(paths: paths) }
    func importLocalFiles(urls: [URL], autoUpload: Bool = false) { engine?.importLocalFiles(urls: urls, autoUpload: autoUpload) }
    func importPhotoPickerItems(_ items: [PhotosPickerItem], autoUpload: Bool = true) { engine?.importPhotoPickerItems(items, autoUpload: autoUpload) }
    func uploadSelectedLocal() { engine?.uploadSelectedLocal() }

    func listRemoteDir(_ path: String) { engine?.listRemoteDir(path) }
    func refreshRemoteDir() { engine?.refreshRemoteDir() }
    func goUpRemoteDir() { engine?.goUpRemoteDir() }
    func toggleRemoteSelection(_ path: String) { engine?.toggleRemoteSelection(path) }
    func toggleRemoteSelectAll() { engine?.toggleRemoteSelectAll() }
    func setRemoteFilter(_ query: String) { engine?.setRemoteFilter(query) }
    func createRemoteDir(name: String) { engine?.createRemoteDir(name: name) }
    func renameRemote(path: String, newName: String) { engine?.renameRemote(path: path, newName: newName) }
    func deleteRemote(paths: [String]) { engine?.deleteRemote(paths: paths) }
    func downloadSelectedRemote() { engine?.downloadSelectedRemote() }

    func cancelTransfer(id: String) { engine?.cancelFileTransfer(id: id) }
    func resumeTransfer(id: String) { _ = engine?.resumeFileTransfer(id: id) }
    func resumeAllTransfers() { _ = engine?.resumeAllFileTransfers() }
    func clearCompletedTransfers() { engine?.clearCompletedTransfers() }
    func setQueueExpanded(_ expanded: Bool) { engine?.setTransferQueueExpanded(expanded) }
    func dismissBanner() { engine?.dismissFileManagerBanner() }
}

@MainActor
final class AppViewModel: ObservableObject {
    @Published var isInitialized = false
    @Published var user: User?
    @Published var serverURL: String
    @Published var signalRTTMs: Int?
    @Published var signalEdgePop: String?
    @Published var devices: [Device] = []
    @Published var isBusy = false
    @Published var errorMessage: String?
    @Published var toastMessage: String?
    @Published var recentCodes: [String]
    @Published var themePreset: String
    @Published var colorMode: String
    @Published var preferredCodec: String
    @Published var decoderMode: DecoderMode
    let hardwareDecodeCodecs: Set<VideoCodec>
    @Published var bitrateCapMbps: Int = 0
    @Published var encoderSpeed: EncoderSpeed = .auto
    @Published var defaultTurn: Bool
    @Published var preferredTurnNode: String
    @Published var turnNodes: [TurnNodeInfo] = []
    @Published var turnProbes: [String: TurnNodeProbeResult] = [:]
    @Published var turnProbeBusy: Bool = false
    @Published var activeTurnHost: String = ""
    @Published var activeTurnMaxKbps: Int = 0
    @Published var relayBitrateCapMbps: Int = 0
    @Published var customIce = CustomIceResponse(mode: CustomIceRequest.modeOff)
    @Published var customIceSaving: Bool = false
    @Published var customIceError: String? = nil
    @Published var customIceNotice: String? = nil
    @Published var updateProxy: UpdateProxyConfig
    @Published var updateProxyTesting: Bool = false
    @Published var updateProxyError: String? = nil
    @Published var updateProxyNotice: String? = nil
    @Published var updateSourceMode: UpdateSourceMode
    @Published var updateSourceProbing: Bool = false
    @Published var updateSourceProbe: UpdateSourceProbeSummary? = nil
    @Published var trackpadSensitivity: Double
    @Published var hapticFeedback: Bool
    @Published var defaultPointerMode: String
    @Published var appLanguage: AppLanguage = L10n.current
    @Published var activeSessionEngine: WebRTCSessionEngine?
    @Published var activeSessionState: SessionUiState?
    @Published var updateState = UpdateUiState()
    @Published var showUpdatePrompt = false
    @Published var downloadedIpaShareItem: DownloadedIpaShareItem?
    @Published var remoteUpdateAllBusy = false
    @Published var remoteUpdateDeviceBusyIds: Set<String> = []
    @Published var passwordResetSending = false
    @Published var passwordResetSubmitting = false
    @Published var passwordResetCooldownSec = 0
    @Published var passwordResetError: String? = nil
    @Published var passwordResetNotice: String? = nil
    @Published var registerCodeRequired = true
    @Published var registerCodeSending = false
    @Published var registerCodeCooldownSec = 0
    @Published var registerCodeNotice: String? = nil
    @Published var changePasswordBusy = false
    @Published var changePasswordError: String? = nil

    var latestKnownHostVersion: String {
        RemoteHostUpdatePolicy.maxVersion(currentAppVersion, updateState.available?.version ?? "")
    }

    let store: SecureStoreProtocol
    let api: ApiClient
    let identity: GeneratedIdentity
    let sessionChromeStore = SessionChromeStore()
    let sessionTelemetry = SessionTelemetryStore()
    let sessionTerminalStore = SessionTerminalStore()
    let sessionAgentStore = SessionAgentStore()
    let sessionFileManagerStore = SessionFileManagerStore()

    var isHeadlessSession: Bool {
        activeSessionState?.headlessMode == true || sessionChromeStore.chrome?.headlessMode == true
    }

    var isShellSession: Bool {
        activeSessionState?.shellMode == true || sessionChromeStore.chrome?.shellMode == true
    }

    var isAgentSession: Bool {
        activeSessionState?.agentMode == true || sessionChromeStore.chrome?.agentMode == true
    }

    var isFilesSession: Bool {
        activeSessionState?.filesMode == true || sessionChromeStore.chrome?.filesMode == true
    }

    var isTerminalSession: Bool {
        !isAgentSession && !isFilesSession && (isShellSession || isHeadlessSession)
    }
    private let networkPathObserver = NetworkPathObserver()

    private static let turnProbeCacheTTL: TimeInterval = 45.0
    private var turnProbedAtUptime: TimeInterval = 0
    private var turnProbeTask: Task<Void, Never>?
    private var turnProbeGeneration: UInt64 = 0

    private static let updateSourceProbeCacheTTL: TimeInterval = 30.0
    private var updateSourceProbedAtUptime: TimeInterval = 0
    private var updateSourceProbeTask: Task<Void, Never>?
    private var updateSourceProbeGeneration: UInt64 = 0

    private var refreshTask: Task<Void, Never>?
    private var accountSyncTask: Task<Void, Never>?
    private var accountSyncSocket: SignalSocket?
    private var sessionObserverTask: Task<Void, Never>?
    private var autoRetryTask: Task<Void, Never>?
    private var lastSessionTarget: LastSessionTarget?
    private var lastSessionForceTurn = false
    private var p2pAutoRetryCount = 0
    private var activeAgentSessionEverConnected = false
    private var agentAutoReconnectAttempt = 0
    private var lastSavedAgentSessionByDevice: [String: AgentLastSessionRecord] = [:]
    private var registeredControllerId: String?
    private var lastAccountPrefs = AccountPreferences()
    private var pendingInstallFileURL: URL?
    private var updateProxyTestTask: Task<Void, Never>?
    private var directUpdateDownloadTask: Task<Void, Never>?
    private var passwordResetCooldownTask: Task<Void, Never>?
    private var registerCodeCooldownTask: Task<Void, Never>?
    private var authCapsLoadedURL: String?
    private var lastSignalPingUptime: TimeInterval = 0

    init(store: SecureStoreProtocol = KeychainSecureStore()) {
        self.store = store
        self.api = ApiClient(secureStore: store)
        self.identity = store.loadOrCreateIdentity()
        self.serverURL = store.serverUrl(defaultURL: ApiClient.defaultServerURL)
        self.recentCodes = store.loadRecentCodes()
        self.themePreset = Self.normalizeThemePreset(store.themePreset(defaultPreset: "12t"))
        self.colorMode = store.colorMode(defaultMode: "system")
        let rawCodec = store.preferredCodec(defaultCodec: "hevc").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        self.preferredCodec = (rawCodec.isEmpty || rawCodec == "auto") ? "hevc" : rawCodec
        // Manual encoder speed UI was removed (L-139); always keep .auto so
        // users upgrading from older builds are never stuck on a hidden preset.
        self.encoderSpeed = .auto
        self.defaultTurn = store.defaultTurn()
        self.preferredTurnNode = store.preferredTurnNode()
        self.updateProxy = store.loadUpdateProxy()
        self.updateSourceMode = store.loadUpdateSourceMode()
        self.trackpadSensitivity = store.trackpadSensitivity()
        self.hapticFeedback = store.hapticFeedback()
        self.defaultPointerMode = store.defaultPointerMode()
        let hardwareCodecs = DeskPeerVideoDecoderFactory.hardwareSupportedCodecs()
        self.hardwareDecodeCodecs = hardwareCodecs
        let storedDecoderMode = store.decoderMode(defaultMode: .hardware)
        self.decoderMode = storedDecoderMode == .hardware && hardwareCodecs.isEmpty ? .software : storedDecoderMode
        BackgroundIpaDownloader.shared.setEventHandler { [weak self] event in
            Task { @MainActor [weak self] in
                self?.handleBackgroundDownloadEvent(event)
            }
        }
        networkPathObserver.start { [weak self] in
            Task { @MainActor [weak self] in
                self?.turnProbedAtUptime = 0
                self?.updateSourceProbedAtUptime = 0
            }
        }
    }

    deinit {
        passwordResetCooldownTask?.cancel()
        registerCodeCooldownTask?.cancel()
        networkPathObserver.stop()
    }

    var decoderModeChoices: [DecoderMode] {
        DecoderMode.uiChoices
    }

    var palette: DeskPeerPalette {
        let dark = colorMode.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() != "light"
        return DeskPeerPalette.resolve(preset: themePreset, dark: dark)
    }

    var lastEmail: String {
        store.lastEmail()
    }

    var currentAppVersion: String {
        Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "0.0.43"
    }

    var updateMirrorBase: String {
        UpdateMirrorPolicy.normalizeMirrorBase(
            Bundle.main.object(forInfoDictionaryKey: "DeskPeerMirrorBase") as? String
        )
    }

    var updateMirrorConfigured: Bool {
        !updateMirrorBase.isEmpty
    }

    func setUpdateSourceMode(_ mode: UpdateSourceMode) {
        guard updateSourceMode != mode else { return }
        store.saveUpdateSourceMode(mode)
        updateSourceMode = mode
    }

    func probeUpdateSources(force: Bool = false) {
        let now = ProcessInfo.processInfo.systemUptime
        if !force,
           updateSourceProbe != nil,
           updateSourceProbedAtUptime > 0,
           now - updateSourceProbedAtUptime < Self.updateSourceProbeCacheTTL {
            return
        }
        updateSourceProbeTask?.cancel()
        updateSourceProbeGeneration &+= 1
        let gen = updateSourceProbeGeneration
        let mirrorBase = updateMirrorBase
        updateSourceProbing = true
        updateSourceProbeTask = Task { [weak self] in
            let summary = await UpdateMirrorPolicy.probeSources(mirrorBase: mirrorBase)
            guard !Task.isCancelled else { return }
            await MainActor.run { [weak self] in
                guard let self, self.updateSourceProbeGeneration == gen else { return }
                self.updateSourceProbe = summary
                self.updateSourceProbing = false
                self.updateSourceProbedAtUptime = ProcessInfo.processInfo.systemUptime
            }
        }
    }

    func checkForUpdates() async {
        guard !updateState.checking && !updateState.downloading else { return }
        updateState.checking = true
        updateState.checked = false
        updateState.available = nil
        updateState.downloadedFileURL = nil
        updateState.downloadProgress = 0
        updateState.errorMessage = nil
        updateState.errorGuide = nil
        showUpdatePrompt = false

        do {
            let release: AppReleaseInfo?
            let proxy = updateProxy.normalized()
            let mirrorBase = updateMirrorBase
            let sourceMode = updateSourceMode
            let directMirrorSession: URLSession? = (proxy.mode != UpdateProxyConfig.modeDirect && !mirrorBase.isEmpty)
                ? UpdateProxyConfig(mode: UpdateProxyConfig.modeDirect).makeURLSession(timeoutForRequest: 15, timeoutForResource: 30)
                : nil
            defer { directMirrorSession?.finishTasksAndInvalidate() }
            if proxy.mode == UpdateProxyConfig.modeSystem {
                let checker = AppUpdateChecker(
                    mirrorURLSession: directMirrorSession,
                    mirrorBase: mirrorBase,
                    sourceMode: sourceMode
                )
                release = try await checker.checkForUpdate(currentVersion: currentAppVersion)
            } else {
                let session = proxy.makeURLSession(timeoutForRequest: 20, timeoutForResource: 45)
                defer { session.finishTasksAndInvalidate() }
                let proxiedChecker = AppUpdateChecker(
                    urlSession: session,
                    mirrorURLSession: directMirrorSession,
                    proxyCredential: proxy.proxyCredential,
                    mirrorBase: mirrorBase,
                    sourceMode: sourceMode
                )
                release = try await proxiedChecker.checkForUpdate(currentVersion: currentAppVersion)
            }
            updateState.checking = false
            updateState.checked = true
            updateState.available = release
            if release != nil {
                showUpdatePrompt = true
            } else {
                showToast(L10n.t("当前已是最新版本"))
            }
        } catch {
            let guide = UpdateErrorGuide.classify(
                error: error,
                hasRelease: false,
                releaseURL: nil,
                sourceMode: updateSourceMode
            )
            updateState.checking = false
            updateState.checked = true
            updateState.errorGuide = guide
            updateState.errorMessage = guide.title
        }
    }

    func copyUpdateErrorDetail(_ detail: String) {
        let trimmed = detail.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        UIPasteboard.general.string = trimmed
        showToast(L10n.t("已复制"))
    }

    func openUpdatePrompt() {
        if updateState.available != nil {
            showUpdatePrompt = true
        }
    }

    func skipUpdate() {
        showUpdatePrompt = false
    }

    func downloadAndInstallUpdate() async {
        guard let release = updateState.available, !updateState.downloading else { return }
        if let existing = updateState.downloadedFileURL,
           FileManager.default.fileExists(atPath: existing.path) {
            presentInstallShareSheet(for: existing)
            return
        }

        _ = try? await UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound])
        pendingInstallFileURL = nil
        updateState.downloading = true
        updateState.downloadProgress = 0
        updateState.errorMessage = nil
        updateState.errorGuide = nil
        let proxy = updateProxy.normalized()
        let mirrorBase = updateMirrorBase
        let sourceMode = updateSourceMode
        let useMirrorPipeline = sourceMode == .mirror || (sourceMode == .auto && !mirrorBase.isEmpty)
        if proxy.mode == UpdateProxyConfig.modeSystem && !useMirrorPipeline {
            BackgroundIpaDownloader.shared.startDownload(release: release)
            return
        }
        directUpdateDownloadTask?.cancel()
        directUpdateDownloadTask = Task { [weak self] in
            let checker: AppUpdateChecker
            var ownedSession: URLSession?
            let directMirrorSession: URLSession? = (proxy.mode != UpdateProxyConfig.modeDirect && !mirrorBase.isEmpty)
                ? UpdateProxyConfig(mode: UpdateProxyConfig.modeDirect).makeURLSession(timeoutForRequest: 25, timeoutForResource: 600)
                : nil
            defer { directMirrorSession?.finishTasksAndInvalidate() }
            if proxy.mode == UpdateProxyConfig.modeSystem {
                checker = AppUpdateChecker(
                    urlSession: .shared,
                    mirrorURLSession: directMirrorSession,
                    proxyCredential: nil,
                    mirrorBase: mirrorBase,
                    sourceMode: sourceMode
                )
            } else {
                let session = proxy.makeURLSession(timeoutForRequest: 25, timeoutForResource: 600)
                ownedSession = session
                checker = AppUpdateChecker(
                    urlSession: session,
                    mirrorURLSession: directMirrorSession,
                    proxyCredential: proxy.proxyCredential,
                    mirrorBase: mirrorBase,
                    sourceMode: sourceMode
                )
            }
            defer { ownedSession?.finishTasksAndInvalidate() }
            do {
                let fileURL = try await checker.downloadIpa(release) { [weak self] progress in
                    Task { @MainActor [weak self] in
                        self?.handleBackgroundDownloadEvent(.progress(progress))
                    }
                }
                await MainActor.run { [weak self] in
                    self?.directUpdateDownloadTask = nil
                    self?.handleBackgroundDownloadEvent(.completed(fileURL: fileURL, version: release.version))
                }
            } catch is CancellationError {
                await MainActor.run { [weak self] in
                    self?.directUpdateDownloadTask = nil
                    self?.handleBackgroundDownloadEvent(.cancelled)
                }
            } catch {
                await MainActor.run { [weak self] in
                    self?.directUpdateDownloadTask = nil
                    self?.handleBackgroundDownloadEvent(.failed(proxy.redactMessage(error.localizedDescription)))
                }
            }
        }
    }

    func cancelUpdateDownload() {
        pendingInstallFileURL = nil
        directUpdateDownloadTask?.cancel()
        directUpdateDownloadTask = nil
        BackgroundIpaDownloader.shared.cancelDownload()
    }

    func saveUpdateProxy(_ config: UpdateProxyConfig) {
        let norm = config.normalized()
        if let err = norm.validationError() {
            updateProxyError = err
            updateProxyNotice = nil
            return
        }
        store.saveUpdateProxy(norm)
        updateProxy = norm
        updateProxyError = nil
        updateProxyNotice = L10n.t("更新下载代理已保存。")
        showToast(L10n.t("更新下载代理已保存。"))
    }

    func resetUpdateProxy() {
        updateProxyTestTask?.cancel()
        updateProxyTestTask = nil
        let def = UpdateProxyConfig.default
        store.saveUpdateProxy(def)
        updateProxy = def
        updateProxyTesting = false
        updateProxyError = nil
        updateProxyNotice = L10n.t("已恢复为跟随系统代理。")
        showToast(L10n.t("已恢复为跟随系统代理。"))
    }

    func testUpdateProxy(_ config: UpdateProxyConfig) {
        let norm = config.normalized()
        if let err = norm.validationError() {
            updateProxyError = err
            updateProxyNotice = nil
            return
        }
        updateProxyTestTask?.cancel()
        updateProxyTesting = true
        updateProxyError = nil
        updateProxyNotice = nil
        updateProxyTestTask = Task { [weak self] in
            do {
                let rttMs = try await AppUpdateChecker.testProxy(norm)
                guard !Task.isCancelled else { return }
                await MainActor.run { [weak self] in
                    self?.updateProxyTesting = false
                    self?.updateProxyError = nil
                    self?.updateProxyNotice = L10n.f("更新服务器连通正常 · %ld ms", rttMs)
                }
            } catch is CancellationError {
                return
            } catch {
                await MainActor.run { [weak self] in
                    self?.updateProxyTesting = false
                    self?.updateProxyError = L10n.f("代理测试失败：%@", norm.redactMessage(error.localizedDescription))
                    self?.updateProxyNotice = nil
                }
            }
        }
    }

    func presentPendingInstallIfNeeded() {
        guard let url = pendingInstallFileURL,
              FileManager.default.fileExists(atPath: url.path) else {
            return
        }
        pendingInstallFileURL = nil
        presentInstallShareSheet(for: url)
    }

    private func handleBackgroundDownloadEvent(_ event: BackgroundIpaDownloader.Event) {
        switch event {
        case .progress(let progress):
            updateState.downloading = true
            updateState.downloadProgress = progress
        case .completed(let fileURL, let version):
            updateState.downloading = false
            updateState.downloadProgress = 1.0
            updateState.downloadedFileURL = fileURL
            updateState.errorMessage = nil
            updateState.errorGuide = nil
            if UIApplication.shared.applicationState == .active {
                presentInstallShareSheet(for: fileURL)
            } else {
                pendingInstallFileURL = fileURL
                scheduleUpdateReadyNotification(version: version)
            }
        case .cancelled:
            updateState.downloading = false
            updateState.downloadProgress = 0
            updateState.downloadedFileURL = nil
            updateState.errorMessage = nil
            updateState.errorGuide = nil
        case .failed(let message):
            let guide = UpdateErrorGuide.classify(
                rawMessage: message,
                hasRelease: updateState.available != nil,
                releaseURL: updateState.available?.releaseUrl,
                sourceMode: updateSourceMode
            )
            updateState.downloading = false
            updateState.downloadProgress = 0
            updateState.errorGuide = guide
            updateState.errorMessage = guide.title
        }
    }

    private func presentInstallShareSheet(for fileURL: URL) {
        if showUpdatePrompt {
            showUpdatePrompt = false
            Task { @MainActor [weak self] in
                try? await Task.sleep(nanoseconds: 350_000_000)
                self?.downloadedIpaShareItem = DownloadedIpaShareItem(fileURL: fileURL)
            }
        } else {
            downloadedIpaShareItem = DownloadedIpaShareItem(fileURL: fileURL)
        }
    }

    private func scheduleUpdateReadyNotification(version: String) {
        let content = UNMutableNotificationContent()
        let label = version.isEmpty ? "" : " v\(version)"
        content.title = L10n.f("DeskPeer%@ 下载完成", label)
        content.body = L10n.t("点击返回应用并打开安装包。")
        content.sound = .default
        let request = UNNotificationRequest(
            identifier: "deskpeer.ios.update.ready",
            content: content,
            trigger: nil
        )
        UNUserNotificationCenter.current().add(request)
    }

    func bootstrap() async {
        guard !isInitialized else { return }
        defer { isInitialized = true }
        do {
            if let restored = try await api.restoreAccount() {
                self.user = restored
                try? await ensureControllerRegistered()
                await refreshDevicesAndPreferences()
                await refreshCustomIce()
                Task { @MainActor [weak self] in
                    await self?.refreshTurnNodes(force: false)
                }
                startAutoRefresh()
                startAccountSyncLoop()
            }
        } catch {
            self.user = nil
        }
        await pingServer()
        Task { @MainActor [weak self] in
            await self?.refreshAuthCapabilities()
        }
    }

    func pingServer(manual: Bool = false) async {
        let now = ProcessInfo.processInfo.systemUptime
        let needsWarmUp = manual || lastSignalPingUptime == 0 || (now - lastSignalPingUptime) >= 60
        let samples = manual ? 2 : 1
        do {
            let res = try await api.pingHealthInfo(warmUp: needsWarmUp, samples: samples)
            signalRTTMs = res.rttMs
            signalEdgePop = res.edgePop
            lastSignalPingUptime = ProcessInfo.processInfo.systemUptime
            if manual {
                showToast(L10n.f("信令可达 · %@", ApiClient.formatRttBadge(rttMs: res.rttMs, edgePop: res.edgePop)))
            }
        } catch {
            signalRTTMs = nil
            signalEdgePop = nil
            if manual {
                showToast(L10n.t("无法连接信令服务器"))
            }
        }
    }

    func updateServerURL(_ raw: String) async {
        errorMessage = nil
        do {
            let normalized = try ApiClient.resolveBaseURL(raw)
            let changed = normalized != serverURL
            let wasLoggedIn = (user != nil)
            if changed {
                stopAutoRefresh()
                stopAccountSyncLoop()
                disconnectSession(resumeSync: false)
                await api.logout()
                user = nil
                devices = []
                registeredControllerId = nil
                lastAccountPrefs = AccountPreferences()
                resetTurnNodeCache()
                resetCustomIceState()
            }
            try await api.configure(baseUrl: normalized)
            serverURL = await api.currentBaseUrl()
            signalEdgePop = nil
            lastSignalPingUptime = 0
            registerCodeCooldownTask?.cancel()
            registerCodeCooldownTask = nil
            registerCodeRequired = true
            registerCodeSending = false
            registerCodeCooldownSec = 0
            registerCodeNotice = nil
            authCapsLoadedURL = nil
            await pingServer(manual: true)
            await refreshAuthCapabilities(force: true)
            showToast((changed && wasLoggedIn) ? L10n.t("信令地址已切换，请重新登录") : L10n.t("信令地址已更新"))
        } catch {
            errorMessage = friendlyError(error)
        }
    }

    func signIn(email: String, password: String, isRegister: Bool, code: String = "") async {
        guard !isBusy else { return }
        isBusy = true
        errorMessage = nil
        defer { isBusy = false }
        do {
            let signedUser: User
            if isRegister {
                signedUser = try await api.register(email: email, password: password, code: code)
                registerCodeCooldownTask?.cancel()
                registerCodeCooldownTask = nil
                registerCodeCooldownSec = 0
                registerCodeNotice = nil
            } else {
                signedUser = try await api.login(email: email, password: password)
            }
            self.user = signedUser
            try await ensureControllerRegistered()
            await refreshDevicesAndPreferences()
            await refreshCustomIce()
            Task { @MainActor [weak self] in
                await self?.refreshTurnNodes(force: false)
            }
            startAutoRefresh()
            startAccountSyncLoop()
        } catch let apiError as ApiException where apiError.code == "weak_password" {
            if apiError.message.localizedCaseInsensitiveContains("space") {
                errorMessage = L10n.t("密码不能包含空格。")
            } else {
                errorMessage = L10n.t("密码至少需要 6 个字符，且不能包含空格。")
            }
        } catch {
            errorMessage = friendlyError(error)
        }
    }

    func refreshAuthCapabilities(force: Bool = false) async {
        let targetURL = await api.currentBaseUrl()
        if !force && authCapsLoadedURL == targetURL {
            return
        }
        authCapsLoadedURL = targetURL
        guard let caps = try? await api.fetchAuthCapabilities() else { return }
        guard await api.currentBaseUrl() == targetURL else { return }
        registerCodeRequired = caps.registerEmailVerificationRequired
    }

    private func startRegisterCodeCooldown(_ seconds: Int) {
        let clamped = max(1, seconds)
        registerCodeCooldownTask?.cancel()
        registerCodeCooldownSec = clamped
        registerCodeCooldownTask = Task { @MainActor [weak self] in
            var remaining = clamped
            while remaining > 0 {
                try? await Task.sleep(nanoseconds: 1_000_000_000)
                if Task.isCancelled { return }
                remaining -= 1
                self?.registerCodeCooldownSec = remaining
            }
        }
    }

    func sendRegistrationCode(email: String) async {
        guard !isBusy, !registerCodeSending, registerCodeCooldownSec <= 0 else { return }
        registerCodeSending = true
        errorMessage = nil
        registerCodeNotice = nil
        defer { registerCodeSending = false }
        do {
            let locale = L10n.usesChinese ? "zh-Hans" : "en"
            let resp = try await api.requestRegistrationCode(email: email, locale: locale)
            let cooldown = resp.cooldownSec > 0 ? resp.cooldownSec : 60
            startRegisterCodeCooldown(cooldown)
            registerCodeNotice = L10n.t("6 位注册验证码已发送至你的邮箱（10 分钟内有效）。")
        } catch let apiError as ApiException {
            if apiError.code == "cooldown_active", let retrySec = apiError.retryAfterSec, retrySec > 0 {
                startRegisterCodeCooldown(retrySec)
            }
            errorMessage = emailAuthError(apiError)
        } catch {
            errorMessage = emailAuthError(error)
        }
    }

    func resetPasswordSheetFeedback() {
        passwordResetError = nil
        passwordResetNotice = nil
    }

    private func startPasswordResetCooldown(_ seconds: Int) {
        let clamped = max(1, seconds)
        passwordResetCooldownTask?.cancel()
        passwordResetCooldownSec = clamped
        passwordResetCooldownTask = Task { @MainActor [weak self] in
            var remaining = clamped
            while remaining > 0 {
                try? await Task.sleep(nanoseconds: 1_000_000_000)
                if Task.isCancelled { return }
                remaining -= 1
                self?.passwordResetCooldownSec = remaining
            }
        }
    }

    func sendPasswordResetCode(email: String) async {
        guard !passwordResetSending, passwordResetCooldownSec <= 0 else { return }
        passwordResetSending = true
        passwordResetError = nil
        passwordResetNotice = nil
        defer { passwordResetSending = false }
        do {
            let locale = L10n.usesChinese ? "zh-Hans" : "en"
            let resp = try await api.requestPasswordReset(email: email, locale: locale)
            let cooldown = resp.cooldownSec > 0 ? resp.cooldownSec : 60
            startPasswordResetCooldown(cooldown)
            passwordResetNotice = L10n.t("如果该邮箱已注册，6 位验证码已发送至你的邮箱（10 分钟内有效）。")
        } catch let apiError as ApiException {
            if apiError.code == "cooldown_active", let retrySec = apiError.retryAfterSec, retrySec > 0 {
                startPasswordResetCooldown(retrySec)
            }
            passwordResetError = emailAuthError(apiError)
        } catch {
            passwordResetError = emailAuthError(error)
        }
    }

    @discardableResult
    func confirmPasswordReset(email: String, code: String, newPassword: String) async -> Bool {
        guard !passwordResetSubmitting else { return false }
        passwordResetSubmitting = true
        passwordResetError = nil
        defer { passwordResetSubmitting = false }
        do {
            try await api.confirmPasswordReset(email: email, code: code, newPassword: newPassword)
            passwordResetCooldownTask?.cancel()
            passwordResetCooldownTask = nil
            passwordResetCooldownSec = 0
            passwordResetNotice = nil
            showToast(L10n.t("密码已重置，请使用新密码登录。"))
            return true
        } catch {
            passwordResetError = emailAuthError(error)
            return false
        }
    }

    func clearChangePasswordError() {
        changePasswordError = nil
    }

    @discardableResult
    func submitChangePassword(currentPassword: String, newPassword: String) async -> Bool {
        guard user != nil, !changePasswordBusy else { return false }
        changePasswordBusy = true
        changePasswordError = nil
        defer { changePasswordBusy = false }
        do {
            let updatedUser = try await api.changePassword(currentPassword: currentPassword, newPassword: newPassword)
            self.user = updatedUser
            stopAccountSyncLoop()
            if activeSessionEngine == nil {
                startAccountSyncLoop()
            }
            showToast(L10n.t("密码已更新，其他设备的会话已自动退出。"))
            return true
        } catch {
            changePasswordError = emailAuthError(error)
            return false
        }
    }

    func signOut() async {
        stopAutoRefresh()
        stopAccountSyncLoop()
        disconnectSession(resumeSync: false)
        await api.logout()
        user = nil
        devices = []
        registeredControllerId = nil
        lastAccountPrefs = AccountPreferences()
        resetTurnNodeCache()
        resetCustomIceState()
        changePasswordBusy = false
        changePasswordError = nil
        showToast(L10n.t("已退出账号"))
    }

    private func filterVisibleDevices(_ list: [Device], controllerId: String?) -> [Device] {
        Device.filterVisibleDevices(list, selfControllerId: controllerId)
    }

    func refreshDevicesAndPreferences() async {
        guard user != nil else { return }
        do {
            let list = try await api.listDevices()
            let selfId = await api.currentControllerId()
            devices = filterVisibleDevices(list, controllerId: selfId)
            if let prefs = try? await api.getPreferences().preferences {
                applyAccountPreferences(prefs)
            }
            if turnNodes.isEmpty {
                Task { @MainActor [weak self] in
                    await self?.refreshTurnNodes(force: false)
                }
            }
        } catch {
            errorMessage = friendlyError(error)
        }
    }

    func toggleFavorite(_ device: Device) async {
        do {
            let updated = try await api.updateDevice(id: device.id, patch: DevicePatch(favorite: !device.favorite))
            if let idx = devices.firstIndex(where: { $0.id == updated.id }) {
                devices[idx] = updated
            }
        } catch {
            errorMessage = friendlyError(error)
        }
    }

    func wakeDevice(_ device: Device, relayDeviceId: String? = nil) async {
        do {
            let trimmedRelay = relayDeviceId?.trimmingCharacters(in: .whitespacesAndNewlines)
            let body = WakeDeviceRequest(relayDeviceId: (trimmedRelay?.isEmpty == false) ? trimmedRelay : nil)
            let resp = try await api.wakeDevice(id: device.id, body: body)
            let eval = WakeOutcomePolicy.evaluate(response: resp, device: device)
            let suffix = eval.wirelessMacWarning ? " " + L10n.t("提示：当前绑定的是无线网卡 MAC，大部分电脑仅支持有线网口唤醒。") : ""
            if !eval.isError && !eval.succeededVia.isEmpty {
                var msg = L10n.f("已通过中继节点发送唤醒包（%@）", eval.succeededVia)
                if !eval.failedDetail.isEmpty {
                    msg += " · " + L10n.f("部分失败：%@", eval.failedDetail)
                }
                if !eval.offlineGateways.isEmpty {
                    msg += " · " + L10n.f("离线网关：%@", eval.offlineGateways.joined(separator: ", "))
                }
                showToast(msg + suffix)
            } else if eval.noRelaysTried {
                if !eval.offlineGateways.isEmpty {
                    showToast(L10n.f("唤醒网关离线：%@（请检查设备供电或登录状态）", eval.offlineGateways.joined(separator: ", ")) + suffix)
                } else {
                    showToast(L10n.t("当前账号下没有在线的局域网唤醒节点") + suffix)
                }
            } else {
                var msg = L10n.f("中继节点唤醒失败：%@", eval.failedDetail.isEmpty ? "timeout" : eval.failedDetail)
                if !eval.offlineGateways.isEmpty {
                    msg += " · " + L10n.f("离线网关：%@", eval.offlineGateways.joined(separator: ", "))
                }
                showToast(msg + suffix)
            }
        } catch {
            showToast(friendlyError(error))
        }
    }

    func triggerRemoteDeviceUpdate(_ device: Device) async {
        guard user != nil, !device.id.isEmpty, !remoteUpdateDeviceBusyIds.contains(device.id) else { return }
        let targetVer = latestKnownHostVersion
        remoteUpdateDeviceBusyIds.insert(device.id)
        defer { remoteUpdateDeviceBusyIds.remove(device.id) }
        do {
            let res = try await api.triggerDeviceUpdate(id: device.id, targetVersion: targetVer)
            if !res.accepted {
                showToast(remoteUpdateSkipReasonMessage(res.reason))
                return
            }
            let nowSec = Wire.nowSeconds()
            devices = devices.map { d in
                guard d.id == device.id else { return d }
                var copy = d
                copy.updateStatus = DeviceUpdateStatus(
                    requestId: res.requestId,
                    deviceId: d.id,
                    phase: "queued",
                    currentVersion: d.appVersion,
                    targetVersion: targetVer,
                    updatedAt: nowSec
                )
                return copy
            }
            showToast(L10n.t("已向被控端发送更新指令。"))
        } catch {
            showToast(L10n.f("下发被控端更新失败：%@", friendlyError(error)))
        }
    }

    func triggerRemoteUpdateAll() async {
        guard user != nil, !remoteUpdateAllBusy else { return }
        let summary = RemoteHostUpdatePolicy.summarize(devices: devices, latestVersion: latestKnownHostVersion)
        guard summary.updatableOnlineCount > 0 else {
            if summary.updatingCount > 0 {
                showToast(L10n.t("目标被控端已在更新中。"))
            } else {
                showToast(L10n.t("当前没有可远程一键更新的在线被控端。"))
            }
            return
        }
        remoteUpdateAllBusy = true
        defer { remoteUpdateAllBusy = false }
        let targetVer = summary.targetVersion
        do {
            let resp = try await api.triggerUpdateAllDevices(targetVersion: targetVer)
            let acceptedIds = Set(resp.results.filter(\.accepted).map(\.deviceId))
            let nowSec = Wire.nowSeconds()
            devices = devices.map { d in
                guard acceptedIds.contains(d.id) else { return d }
                var copy = d
                copy.updateStatus = DeviceUpdateStatus(
                    requestId: resp.requestId,
                    deviceId: d.id,
                    phase: "queued",
                    currentVersion: d.appVersion,
                    targetVersion: targetVer,
                    updatedAt: nowSec
                )
                return copy
            }
            if resp.dispatched > 0 && resp.skipped > 0 {
                showToast(L10n.f("已向 %ld 台被控端下发更新（%ld 台跳过）。", resp.dispatched, resp.skipped))
            } else if resp.dispatched > 0 {
                showToast(L10n.f("已向 %ld 台被控端下发更新。", resp.dispatched))
            } else {
                showToast(L10n.t("当前没有可远程一键更新的在线被控端。"))
            }
        } catch {
            showToast(L10n.f("批量更新被控端失败：%@", friendlyError(error)))
        }
    }

    private func remoteUpdateSkipReasonMessage(_ reason: String) -> String {
        switch reason.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "offline":
            return L10n.t("目标被控端当前离线。")
        case "unsupported":
            return L10n.t("目标被控端暂不支持远程自动更新，请先在其本机升级一次。")
        case "up_to_date":
            return L10n.t("目标被控端已是最新版本。")
        case "already_updating":
            return L10n.t("目标被控端正在更新中。")
        default:
            return L10n.t("无法在该被控端启动远程更新。")
        }
    }

    private static func normalizeThemePreset(_ raw: String) -> String {
        switch raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "n4":
            return "n4"
        case "minimal":
            return "minimal"
        default:
            return "12t"
        }
    }

    func setThemePreset(_ preset: String) async {
        let normalized = Self.normalizeThemePreset(preset)
        if normalized != themePreset {
            let defaultMode = (normalized == "n4" || normalized == "minimal") ? "light" : "system"
            colorMode = defaultMode
            store.setColorMode(defaultMode)
        }
        themePreset = normalized
        store.setThemePreset(normalized)
        await syncPreferences()
    }

    func setDefaultPointerMode(_ mode: String) {
        let normalized = mode.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == "virtual_mouse"
            ? "virtual_mouse" : "direct_touch"
        store.setDefaultPointerMode(normalized)
        defaultPointerMode = store.defaultPointerMode()
    }

    func setColorMode(_ mode: String) async {
        let lower = mode.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let normalized = (lower == "light" || lower == "dark" || lower == "system") ? lower : "system"
        colorMode = normalized
        store.setColorMode(normalized)
        await syncPreferences()
    }

    func setPreferredCodec(_ codec: String) async {
        let clean = codec.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let normalized = (clean.isEmpty || clean == "auto") ? "hevc" : clean
        preferredCodec = normalized
        store.setPreferredCodec(normalized)
        await syncPreferences()
    }

    func setBitrateCapMbps(_ mbps: Int) async {
        let normalized = SessionMediaPolicy.normalizeBitrateCapMbps(mbps)
        bitrateCapMbps = normalized
        await syncPreferences()
    }

    func resolvedActiveTurnMaxKbps(fallback: Int = 0) -> Int {
        if fallback > 0 { return fallback }
        if activeTurnMaxKbps > 0 { return activeTurnMaxKbps }
        let creds = IceCredentials(urls: [], turnNodes: turnNodes)
        if !activeTurnHost.isEmpty {
            let cap = TurnNodeSelector.nodeMaxKbps(in: creds, host: activeTurnHost)
            if cap > 0 { return cap }
        }
        if !preferredTurnNode.isEmpty {
            let cap = TurnNodeSelector.nodeMaxKbps(in: creds, host: preferredTurnNode)
            if cap > 0 { return cap }
        }
        return TurnNodeSelector.nodeMaxKbps(in: creds, host: "")
    }

    func applySessionBitrateCapMbps(_ mbps: Int) async {
        let isTurn = activeSessionEngine != nil &&
            (lastSessionForceTurn || sessionTelemetry.pathLabel.uppercased().contains("TURN"))
        let turnMaxKbps = isTurn
            ? resolvedActiveTurnMaxKbps(fallback: activeSessionState?.activeTurnMaxKbps ?? 0)
            : 0
        let range = SessionMediaPolicy.bitrateRange(isTurn: isTurn, relayNodeMaxKbps: turnMaxKbps)
        let normalized = SessionMediaPolicy.normalizeBitrateCapMbps(mbps, range: range)
        if range.isLowBandwidthRelay {
            relayBitrateCapMbps = normalized
            return
        }
        relayBitrateCapMbps = 0
        bitrateCapMbps = normalized
        await syncPreferences()
    }

    func setEncoderSpeed(_ speed: EncoderSpeed) {
        encoderSpeed = speed
        store.setEncoderSpeed(speed.wireValue ?? "")
    }

    func setDefaultTurn(_ enabled: Bool) async {
        defaultTurn = enabled
        store.setDefaultTurn(enabled)
        await syncPreferences()
    }

    func setDecoderMode(_ mode: DecoderMode) {
        if mode == .hardware && hardwareDecodeCodecs.isEmpty { return }
        decoderMode = mode
        store.setDecoderMode(mode)
    }

    var displayTurnNodes: [TurnNodeInfo] {
        var list = turnNodes
        let pref = TurnNodeSelector.normalizeHost(preferredTurnNode)
        if !pref.isEmpty && !list.contains(where: { $0.host == pref }) {
            list.append(TurnNodeInfo(host: pref, label: nil, urls: []))
        }
        return list
    }

    func turnNodeDisplayName(_ host: String) -> String {
        let norm = TurnNodeSelector.normalizeHost(host)
        if norm.isEmpty {
            return L10n.t("自动选择（最低延迟）")
        }
        if let match = turnNodes.first(where: { $0.host == norm }) {
            return match.displayName
        }
        return norm
    }

    func refreshTurnNodes(force: Bool = false) async {
        let now = ProcessInfo.processInfo.systemUptime
        if !force && !turnNodes.isEmpty && turnProbedAtUptime > 0 && (now - turnProbedAtUptime) < Self.turnProbeCacheTTL {
            return
        }
        if turnProbeBusy {
            if !force {
                return
            }
            turnProbeTask?.cancel()
            turnProbeTask = nil
        }
        turnProbeGeneration &+= 1
        let gen = turnProbeGeneration
        turnProbeBusy = true

        let task = Task { @MainActor [weak self] in
            guard let self else { return }
            defer {
                if self.turnProbeGeneration == gen {
                    self.turnProbeBusy = false
                    self.turnProbeTask = nil
                }
            }
            var nodes: [TurnNodeInfo] = []
            var fetchedIce = false
            let hasGuest = await self.api.hasGuestSession()
            if self.user != nil || hasGuest {
                if let rawIce = try? await self.api.ice() {
                    fetchedIce = true
                    let repaired = NatProbe.repairFakeIceCredentials(rawIce)
                    nodes = TurnNodeSelector.extractNodes(from: repaired)
                }
            }
            if !fetchedIce && nodes.isEmpty {
                nodes = self.turnNodes
            }
            if fetchedIce && nodes.isEmpty {
                guard !Task.isCancelled, self.turnProbeGeneration == gen else { return }
                self.turnNodes = []
                self.turnProbes = [:]
                self.turnProbedAtUptime = ProcessInfo.processInfo.systemUptime
                return
            }
            guard !nodes.isEmpty, !Task.isCancelled else {
                return
            }
            self.turnNodes = nodes
            let results = await TurnNodeProber.probeNodes(nodes, timeoutSeconds: 1.2)
            guard !Task.isCancelled, self.turnProbeGeneration == gen else { return }
            self.recordTurnProbeResults(nodes: nodes, results: results)
        }
        turnProbeTask = task
        await task.value
    }

    func selectTurnNode(_ host: String, reconnectSession: Bool) {
        let normalized = TurnNodeSelector.normalizeHost(host)
        let changed = preferredTurnNode != normalized
        preferredTurnNode = normalized
        store.setPreferredTurnNode(normalized)

        if reconnectSession, activeSessionEngine != nil, let target = lastSessionTarget {
            if lastSessionForceTurn && !changed && !normalized.isEmpty && activeTurnHost == normalized {
                return
            }
            p2pAutoRetryCount = 0
            let nodeLabel = turnNodeDisplayName(normalized)
            let statusMsg = normalized.isEmpty
                ? L10n.t("正在切换为自动选择 TURN 中继重连…")
                : L10n.f("正在切换至 %@ TURN 中继重连…", nodeLabel)
            Task { @MainActor [weak self] in
                guard let self else { return }
                switch target {
                case .device(let device, let pin, let permissions, let sessionKind):
                    let preserved = self.capturedAgentStateForReconnect(sessionKind: sessionKind)
                    let preservedShellId = self.capturedShellIdForReconnect(sessionKind: sessionKind)
                    await self.connectToDevice(
                        device,
                        pin: pin,
                        forceTurn: true,
                        permissions: permissions,
                        sessionKind: sessionKind,
                        initialAgentState: preserved,
                        initialShellId: preservedShellId,
                        isAutoRetry: false,
                        initialStatusDetail: statusMsg
                    )
                case .guest(let code, let pin, let permissions, let sessionKind):
                    let preserved = self.capturedAgentStateForReconnect(sessionKind: sessionKind)
                    let preservedShellId = self.capturedShellIdForReconnect(sessionKind: sessionKind)
                    await self.connectGuestCode(
                        code,
                        pin: pin,
                        requireUnattended: false,
                        forceTurn: true,
                        permissions: permissions,
                        sessionKind: sessionKind,
                        initialAgentState: preserved,
                        initialShellId: preservedShellId,
                        reuseExistingGuestSession: true,
                        initialStatusDetail: statusMsg
                    )
                }
            }
            return
        }
        showToast(L10n.f("TURN 中继节点：%@", turnNodeDisplayName(normalized)))
    }

    private func recordTurnProbeResults(nodes: [TurnNodeInfo], results: [TurnNodeProbeResult]) {
        if !nodes.isEmpty {
            turnNodes = nodes
        }
        let validHosts = Set(turnNodes.map { TurnNodeSelector.normalizeHost($0.host) }.filter { !$0.isEmpty })
        var updated = turnProbes.filter { validHosts.isEmpty || validHosts.contains($0.key) }
        for res in results {
            let host = TurnNodeSelector.normalizeHost(res.host)
            if !host.isEmpty {
                updated[host] = res
            }
        }
        turnProbes = updated
        turnProbedAtUptime = ProcessInfo.processInfo.systemUptime
    }

    private func recordDiscoveredTurnNodes(_ nodes: [TurnNodeInfo]) {
        guard !nodes.isEmpty else { return }
        turnNodes = nodes
        let now = ProcessInfo.processInfo.systemUptime
        if nodes.count > 1 && (turnProbedAtUptime == 0 || (now - turnProbedAtUptime) >= Self.turnProbeCacheTTL) && !turnProbeBusy {
            Task { @MainActor [weak self] in
                await self?.refreshTurnNodes(force: false)
            }
        }
    }

    private func resetTurnNodeCache() {
        turnProbeGeneration &+= 1
        turnProbeTask?.cancel()
        turnProbeTask = nil
        turnProbeBusy = false
        turnNodes = []
        turnProbes = [:]
        turnProbedAtUptime = 0
        activeTurnHost = ""
        activeTurnMaxKbps = 0
        relayBitrateCapMbps = 0
    }

    private func resetCustomIceState() {
        customIce = CustomIceResponse(mode: CustomIceRequest.modeOff)
        customIceSaving = false
        customIceError = nil
        customIceNotice = nil
    }

    func clearCustomIceFeedback() {
        customIceError = nil
        customIceNotice = nil
    }

    func refreshCustomIce() async {
        guard user != nil else {
            resetCustomIceState()
            return
        }
        do {
            customIce = try await api.getCustomIce()
        } catch let apiError as ApiException where apiError.status == 404 {
            customIce = CustomIceResponse(mode: CustomIceRequest.modeOff)
        } catch {
            // Silently ignore transient fetch errors during background restore/appear
        }
    }

    @discardableResult
    func saveCustomIce(_ req: CustomIceRequest) async -> Bool {
        guard user != nil else {
            customIceError = L10n.t("请先登录账号后再配置自建 STUN / TURN。")
            return false
        }
        guard !customIceSaving else { return false }
        customIceSaving = true
        customIceError = nil
        customIceNotice = nil
        defer { customIceSaving = false }
        do {
            let saved = try await api.updateCustomIce(req)
            customIce = saved
            NatProbe.shared.invalidate()
            await refreshTurnNodes(force: true)
            customIceNotice = L10n.t("已保存并完成中继节点测速")
            showToast(L10n.t("自建 STUN / TURN 已保存"))
            return true
        } catch let apiError as ApiException where apiError.status == 404 {
            customIceError = L10n.t("当前信令服务器版本暂不支持自建 STUN / TURN 配置，请升级服务端。")
            return false
        } catch {
            customIceError = friendlyError(error)
            return false
        }
    }

    @discardableResult
    func resetCustomIce() async -> Bool {
        guard user != nil else {
            customIceError = L10n.t("请先登录账号。")
            return false
        }
        guard !customIceSaving else { return false }
        customIceSaving = true
        customIceError = nil
        customIceNotice = nil
        defer { customIceSaving = false }
        do {
            let reset = try await api.deleteCustomIce()
            customIce = reset
            NatProbe.shared.invalidate()
            await refreshTurnNodes(force: true)
            customIceNotice = L10n.t("已恢复默认官方节点并重新测速")
            showToast(L10n.t("已恢复默认 STUN / TURN 配置"))
            return true
        } catch let apiError as ApiException where apiError.status == 404 {
            customIceError = L10n.t("当前信令服务器版本暂不支持自建 STUN / TURN 配置，请升级服务端。")
            return false
        } catch {
            customIceError = friendlyError(error)
            return false
        }
    }

    private func turnProbeSnapshot() -> (probes: [TurnNodeProbeResult], fresh: Bool) {
        let fresh = turnProbedAtUptime > 0 &&
            (ProcessInfo.processInfo.systemUptime - turnProbedAtUptime) < Self.turnProbeCacheTTL
        return (Array(turnProbes.values), fresh)
    }

    func setTrackpadSensitivity(_ value: Double) {
        let clamped = min(max(value, 0.5), 2.5)
        store.setTrackpadSensitivity(clamped)
        trackpadSensitivity = store.trackpadSensitivity()
    }

    func setHapticFeedback(_ enabled: Bool) {
        store.setHapticFeedback(enabled)
        hapticFeedback = store.hapticFeedback()
    }

    func approveQr(codeOrUri: String) async {
        isBusy = true
        errorMessage = nil
        defer { isBusy = false }
        do {
            _ = try await api.approveQrAuth(qrIdOrUri: codeOrUri)
            showToast(L10n.t("已授权桌面端登录"))
        } catch {
            errorMessage = friendlyError(error)
        }
    }

    func connectToDevice(_ target: Device, pin: String?, forceTurn: Bool? = nil, permissions: Permissions? = nil, sessionKind: SessionKind = .desktop, initialAgentState: AgentSessionState? = nil, initialShellId: String? = nil, initialCwd: String? = nil, isAutoRetry: Bool = false, initialStatusDetail: String? = nil) async {
        if target.isWoLRelay {
            showToast(L10n.t("唤醒中继节点 · 仅用于跨公网唤醒局域网设备"))
            return
        }
        guard target.isRemoteControllable else {
            showToast(L10n.t("手机/平板暂不支持被远程控制"))
            return
        }
        if !isAutoRetry {
            p2pAutoRetryCount = 0
        }
        errorMessage = nil
        do {
            await api.clearGuest()
            if !isAutoRetry {
                try await ensureControllerRegistered()
            }
            if isAutoRetry && Task.isCancelled {
                return
            }
            let cleanPin = pin?.isEmpty == false ? pin : nil
            let effectiveForceTurn = forceTurn ?? defaultTurn
            let seededAgentState = initialAgentState ?? (sessionKind == .agent
                ? AgentLastSessionStore.seedInitialState(from: AgentLastSessionStore.load(deviceId: target.id), initialCwd: initialCwd)
                : nil)
            lastSessionTarget = .device(target: target, pin: cleanPin, permissions: permissions, sessionKind: sessionKind)
            lastSessionForceTurn = effectiveForceTurn
            let probeState = turnProbeSnapshot()
            let engine = WebRTCSessionEngine(
                api: api,
                identity: identity,
                target: target,
                controllerName: UIDevice.current.name,
                controllerEmail: user?.email,
                pin: cleanPin,
                guest: false,
                forceTurn: effectiveForceTurn,
                decoderMode: decoderMode,
                preferredCodec: (VideoCodec.fromWire(preferredCodec).flatMap { $0 == .auto ? nil : $0 }) ?? .hevc,
                maxBitrateKbps: bitrateCapMbps > 0 ? bitrateCapMbps * 1000 : 0,
                initialEncoderSpeed: encoderSpeed,
                requestedPermissions: permissions,
                sessionKind: sessionKind,
                initialAgentState: seededAgentState,
                initialShellId: initialShellId,
                initialCwd: initialCwd,
                forceNatRefresh: isAutoRetry,
                initialStatusDetail: initialStatusDetail ?? (isAutoRetry ? L10n.t("P2P 直连受阻，正在自动重试一次…") : nil),
                preferredTurnNode: preferredTurnNode,
                cachedTurnProbes: probeState.probes,
                turnProbesFresh: probeState.fresh
            )
            attachSession(engine, isGuest: false, resetAutoRetry: !isAutoRetry)
        } catch {
            let friendly = friendlyError(error)
            errorMessage = friendly
            if activeSessionEngine != nil,
               var current = activeSessionState ?? activeSessionEngine?.state {
                current.phase = .error
                current.error = friendly
                current.statusDetail = friendly
                current.canRetryWithTurn = !(forceTurn ?? defaultTurn)
                current.canAutoRetryP2P = false
                activeSessionState = current
                sessionChromeStore.publish(current)
            }
        }
    }

    func connectGuestCode(_ rawCode: String, pin: String? = nil, requireUnattended: Bool = false, forceTurn: Bool, permissions: Permissions, sessionKind: SessionKind = .desktop, initialAgentState: AgentSessionState? = nil, initialShellId: String? = nil, initialCwd: String? = nil, reuseExistingGuestSession: Bool = false, isAutoRetry: Bool = false, initialStatusDetail: String? = nil) async {
        let normalized = RemoteCodeFormatter.normalize(rawCode)
        guard normalized.count == 9 else {
            errorMessage = requireUnattended ? L10n.t("请输入完整的 9 位固定设备码") : L10n.t("请输入完整的 9 位远控码或固定设备码")
            return
        }
        let cleanPin = pin.map { String($0.filter { $0 >= "0" && $0 <= "9" }.prefix(6)) } ?? ""
        if requireUnattended && cleanPin.count != 6 {
            errorMessage = L10n.t("无人值守 PIN 必须为 6 位数字")
            return
        }
        if !cleanPin.isEmpty && cleanPin.count != 6 {
            errorMessage = L10n.t("无人值守 PIN 必须为 6 位数字")
            return
        }
        let effectivePin: String? = cleanPin.isEmpty ? nil : cleanPin
        if !isAutoRetry {
            p2pAutoRetryCount = 0
        }
        isBusy = true
        errorMessage = nil
        defer { isBusy = false }
        do {
            let resolvedTarget: Device
            if reuseExistingGuestSession,
               let cachedTarget = await api.reusableGuestTarget(forCode: normalized, requireUnattended: effectivePin != nil) {
                resolvedTarget = cachedTarget
            } else {
                let join = try await api.joinGuest(code: normalized)
                if effectivePin != nil && !join.allowUnattended {
                    await api.clearGuest()
                    let pinErr = L10n.t("你填的是 10 分钟临时远控码，不支持 PIN 直连。请改填对方电脑的固定设备码，或切回“人工确认”。")
                    errorMessage = pinErr
                    if activeSessionEngine != nil,
                       var current = activeSessionState ?? activeSessionEngine?.state {
                        current.phase = .error
                        current.error = pinErr
                        current.statusDetail = pinErr
                        current.canRetryWithTurn = false
                        current.canAutoRetryP2P = false
                        activeSessionState = current
                        sessionChromeStore.publish(current)
                    }
                    return
                }
                resolvedTarget = join.target
            }
            store.pushRecentCode(normalized)
            recentCodes = store.loadRecentCodes()
            let seededAgentState = initialAgentState ?? (sessionKind == .agent
                ? AgentLastSessionStore.seedInitialState(from: AgentLastSessionStore.load(deviceId: resolvedTarget.id), initialCwd: initialCwd)
                : nil)
            lastSessionTarget = .guest(code: normalized, pin: effectivePin, permissions: permissions, sessionKind: sessionKind)
            lastSessionForceTurn = forceTurn
            let probeState = turnProbeSnapshot()
            let engine = WebRTCSessionEngine(
                api: api,
                identity: identity,
                target: resolvedTarget,
                controllerName: UIDevice.current.name,
                pin: effectivePin,
                guest: true,
                forceTurn: forceTurn,
                decoderMode: decoderMode,
                preferredCodec: (VideoCodec.fromWire(preferredCodec).flatMap { $0 == .auto ? nil : $0 }) ?? .hevc,
                maxBitrateKbps: bitrateCapMbps > 0 ? bitrateCapMbps * 1000 : 0,
                initialEncoderSpeed: encoderSpeed,
                requestedPermissions: permissions,
                sessionKind: sessionKind,
                initialAgentState: seededAgentState,
                initialShellId: initialShellId,
                initialCwd: initialCwd,
                forceNatRefresh: isAutoRetry,
                initialStatusDetail: initialStatusDetail,
                preferredTurnNode: preferredTurnNode,
                cachedTurnProbes: probeState.probes,
                turnProbesFresh: probeState.fresh
            )
            attachSession(engine, isGuest: true, resetAutoRetry: !isAutoRetry)
        } catch {
            let friendly = friendlyError(error)
            errorMessage = friendly
            if activeSessionEngine != nil,
               var current = activeSessionState ?? activeSessionEngine?.state {
                current.phase = .error
                current.error = friendly
                current.statusDetail = friendly
                current.canRetryWithTurn = !forceTurn
                current.canAutoRetryP2P = false
                activeSessionState = current
                sessionChromeStore.publish(current)
            }
        }
    }

    func escalateActiveSession(to kind: SessionKind, cwd: String?) async {
        guard let target = lastSessionTarget else { return }
        p2pAutoRetryCount = 0
        let cleanCwd = cwd?.trimmingCharacters(in: .whitespacesAndNewlines)
        let effectiveCwd = (cleanCwd?.isEmpty == false) ? cleanCwd : nil
        let statusMsg = L10n.t("正在切换会话模式…")
        switch target {
        case .device(let device, let pin, let permissions, _):
            let devicePerms: Permissions? = (permissions == nil || kind == .desktop) ? nil : Permissions.forSessionKind(kind)
            await connectToDevice(
                device,
                pin: pin,
                forceTurn: lastSessionForceTurn,
                permissions: devicePerms,
                sessionKind: kind,
                initialCwd: effectiveCwd,
                initialStatusDetail: statusMsg
            )
        case .guest(let code, let pin, _, _):
            await connectGuestCode(
                code,
                pin: pin,
                requireUnattended: !(pin ?? "").isEmpty,
                forceTurn: lastSessionForceTurn,
                permissions: Permissions.forSessionKind(kind),
                sessionKind: kind,
                initialCwd: effectiveCwd,
                reuseExistingGuestSession: true,
                initialStatusDetail: statusMsg
            )
        }
    }

    func retrySessionWithTurn() async {
        guard let target = lastSessionTarget else { return }
        p2pAutoRetryCount = 0
        switch target {
        case .device(let device, let pin, let permissions, let sessionKind):
            let preserved = capturedAgentStateForReconnect(sessionKind: sessionKind)
            let preservedShellId = capturedShellIdForReconnect(sessionKind: sessionKind)
            await connectToDevice(
                device,
                pin: pin,
                forceTurn: true,
                permissions: permissions,
                sessionKind: sessionKind,
                initialAgentState: preserved,
                initialShellId: preservedShellId
            )
        case .guest(let code, let pin, let permissions, let sessionKind):
            let preserved = capturedAgentStateForReconnect(sessionKind: sessionKind)
            let preservedShellId = capturedShellIdForReconnect(sessionKind: sessionKind)
            await connectGuestCode(
                code,
                pin: pin,
                forceTurn: true,
                permissions: permissions,
                sessionKind: sessionKind,
                initialAgentState: preserved,
                initialShellId: preservedShellId,
                reuseExistingGuestSession: true
            )
        }
    }

    private func capturedShellIdForReconnect(sessionKind: SessionKind) -> String? {
        guard sessionKind == .shell else { return nil }
        let fromStore = sessionTerminalStore.shellId.trimmingCharacters(in: .whitespacesAndNewlines)
        if !fromStore.isEmpty {
            return fromStore
        }
        let fromState = activeSessionState?.terminalShellId.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        return fromState.isEmpty ? nil : fromState
    }

    private func capturedAgentStateForReconnect(sessionKind: SessionKind) -> AgentSessionState? {
        guard sessionKind == .agent else { return nil }
        let current = sessionAgentStore.state
        if current.catalogLoaded || !current.messages.isEmpty || !current.conversationId.isEmpty || !current.selectedAgentId.isEmpty || !current.selectedCwd.isEmpty {
            return current
        }
        if let fromState = activeSessionState?.agentState,
           fromState.catalogLoaded || !fromState.messages.isEmpty || !fromState.conversationId.isEmpty || !fromState.selectedAgentId.isEmpty || !fromState.selectedCwd.isEmpty {
            return fromState
        }
        return nil
    }

    private func persistAgentLastSessionIfNeeded(targetDeviceId: String, state: SessionUiState) {
        guard state.agentMode, state.agentState.catalogLoaded else { return }
        let devId = targetDeviceId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !devId.isEmpty else { return }
        let record = AgentLastSessionRecord(
            cwd: state.agentState.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines),
            agentId: state.agentState.selectedAgentId.trimmingCharacters(in: .whitespacesAndNewlines),
            conversationId: state.agentState.conversationId.trimmingCharacters(in: .whitespacesAndNewlines),
            updatedAt: 0
        )
        guard !record.cwd.isEmpty || !record.agentId.isEmpty || !record.conversationId.isEmpty else { return }
        if let prev = lastSavedAgentSessionByDevice[devId],
           prev.cwd == record.cwd,
           prev.agentId == record.agentId,
           prev.conversationId == record.conversationId {
            return
        }
        lastSavedAgentSessionByDevice[devId] = record
        AgentLastSessionStore.save(
            deviceId: devId,
            cwd: record.cwd,
            agentId: record.agentId,
            conversationId: record.conversationId
        )
    }

    private func isUnexpectedAgentSessionDrop(_ state: SessionUiState) -> Bool {
        guard state.agentMode else { return false }
        if state.phase == .error {
            let errText = state.error ?? state.statusDetail
            if L10n.matches(errText, "对端拒绝了连接") || L10n.matches(errText, "对端拒绝连接") {
                return false
            }
            return true
        }
        if state.phase == .ended && L10n.matches(state.statusDetail, "WebRTC 连接已关闭") {
            return true
        }
        return false
    }

    private var hasTurnRelayAvailable: Bool {
        let mode = customIce.mode.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if mode == CustomIceRequest.modeCustomOnly {
            return !customIce.turnNodes.isEmpty
        }
        return true
    }

    func disconnectSession(
        clearGuest: Bool = true,
        resumeSync: Bool = true,
        resetAutoRetry: Bool = true,
        preserveAgentCache: Bool = false
    ) {
        if resetAutoRetry {
            p2pAutoRetryCount = 0
            activeAgentSessionEverConnected = false
            agentAutoReconnectAttempt = 0
            autoRetryTask?.cancel()
            autoRetryTask = nil
        }
        sessionObserverTask?.cancel()
        sessionObserverTask = nil
        activeSessionEngine?.close(preserveRemoteAgentPty: preserveAgentCache)
        activeSessionEngine = nil
        activeSessionState = nil
        activeTurnHost = ""
        activeTurnMaxKbps = 0
        relayBitrateCapMbps = 0
        sessionChromeStore.publish(nil)
        sessionTelemetry.publish(nil)
        sessionTerminalStore.publish(nil)
        sessionAgentStore.bind(nil)
        sessionFileManagerStore.bind(nil)
        if !preserveAgentCache {
            AgentAttachmentPreviewStore.shared.clear()
        }
        if clearGuest {
            Task { await api.clearGuest() }
        }
        if resumeSync, user != nil {
            startAccountSyncLoop()
        }
    }

    func showToast(_ message: String) {
        toastMessage = message
        Task {
            try? await Task.sleep(nanoseconds: 2_400_000_000)
            if toastMessage == message {
                toastMessage = nil
            }
        }
    }

    private func attachSession(_ engine: WebRTCSessionEngine, isGuest: Bool, resetAutoRetry: Bool = true) {
        stopAccountSyncLoop()
        let isSameTarget = activeSessionEngine?.targetDeviceId == engine.targetDeviceId
        let preservedResumeSnapshot: FileTransferReconnectSnapshot? =
            isSameTarget
            ? activeSessionEngine?.captureFileTransferResumeSnapshot()
            : nil
        disconnectSession(
            clearGuest: !isGuest,
            resumeSync: false,
            resetAutoRetry: resetAutoRetry,
            preserveAgentCache: isSameTarget && !resetAutoRetry
        )
        if let preservedResumeSnapshot {
            engine.restoreFileTransferResumeSnapshot(preservedResumeSnapshot)
        }
        engine.onForegroundReconnectNeeded = { [weak self, weak engine] in
            Task { @MainActor [weak self, weak engine] in
                guard let self, let engine, self.activeSessionEngine === engine else { return }
                await self.handleForegroundReconnectIfNeeded(engine: engine)
            }
        }
        engine.onTurnResolved = { [weak self, weak engine] nodes, freshProbes, chosenHost, resolvedMaxKbps in
            Task { @MainActor [weak self, weak engine] in
                guard let self else { return }
                if let freshProbes {
                    self.recordTurnProbeResults(nodes: nodes, results: freshProbes)
                } else if !nodes.isEmpty {
                    self.recordDiscoveredTurnNodes(nodes)
                }
                if let engine, self.activeSessionEngine === engine {
                    self.activeTurnHost = chosenHost
                    self.activeTurnMaxKbps = resolvedMaxKbps
                }
            }
        }
        activeSessionEngine = engine
        activeSessionState = engine.state
        sessionAgentStore.bind(engine)
        sessionFileManagerStore.bind(engine)
        sessionChromeStore.publish(engine.state)
        sessionTelemetry.publish(engine.state)
        sessionTerminalStore.publish(engine.state)
        sessionAgentStore.publish(engine.state)
        sessionFileManagerStore.publish(engine.state)
        let stream = engine.stateStream()
        sessionObserverTask = Task { [weak self, weak engine] in
            guard let self else { return }
            for await state in stream {
                if let engine {
                    self.persistAgentLastSessionIfNeeded(targetDeviceId: engine.targetDeviceId, state: state)
                }
                if state.agentMode && (state.phase == .connected || state.agentState.catalogLoaded) {
                    self.activeAgentSessionEverConnected = true
                    if AgentAutoReconnectPolicy.shouldResetReconnectAttempt(
                        phaseConnected: state.phase == .connected,
                        agentState: state.agentState
                    ) {
                        self.agentAutoReconnectAttempt = 0
                    }
                }
                if state.agentMode,
                   let sessionTarget = self.lastSessionTarget {
                    let (isGuestTarget, hasPinTarget, targetKind): (Bool, Bool, SessionKind) = {
                        switch sessionTarget {
                        case .device(_, let pin, _, let kind):
                            return (false, !(pin ?? "").isEmpty, kind)
                        case .guest(_, let pin, _, let kind):
                            return (true, !(pin ?? "").isEmpty, kind)
                        }
                    }()
                    if targetKind == .agent,
                       AgentAutoReconnectPolicy.shouldAutoReconnectAgentDrop(
                           everConnected: self.activeAgentSessionEverConnected,
                           attempt: self.agentAutoReconnectAttempt,
                           isGuest: isGuestTarget,
                           hasPin: hasPinTarget,
                           isUnexpectedDrop: self.isUnexpectedAgentSessionDrop(state)
                       ) {
                        self.agentAutoReconnectAttempt += 1
                        let attempt = self.agentAutoReconnectAttempt
                        let backoffMs = AgentAutoReconnectPolicy.backoffMilliseconds(forAttempt: attempt)
                        let useForceTurn = AgentAutoReconnectPolicy.shouldForceTurn(
                            wasForceTurn: self.lastSessionForceTurn,
                            attempt: attempt,
                            hasTurnAvailable: self.hasTurnRelayAvailable
                        )
                        let reconnectStatus = AgentStreamReducer.reconnectingBackgroundStatusText
                        let preserved = AgentStreamReducer.prepareForReconnect(
                            state: self.capturedAgentStateForReconnect(sessionKind: .agent) ?? state.agentState
                        )
                        var retryBanner = state
                        retryBanner.phase = .connecting
                        retryBanner.error = nil
                        retryBanner.warning = nil
                        retryBanner.canRetryWithTurn = false
                        retryBanner.canAutoRetryP2P = false
                        retryBanner.statusDetail = reconnectStatus
                        retryBanner.agentState = preserved
                        self.activeSessionState = retryBanner
                        self.sessionChromeStore.publish(retryBanner)
                        self.sessionTelemetry.publish(retryBanner)
                        self.sessionTerminalStore.publish(retryBanner)
                        self.sessionAgentStore.publish(retryBanner)
                        self.sessionFileManagerStore.publish(retryBanner)
                        self.autoRetryTask?.cancel()
                        self.autoRetryTask = Task { @MainActor [weak self] in
                            guard let self else { return }
                            try? await Task.sleep(nanoseconds: UInt64(backoffMs) * 1_000_000)
                            guard !Task.isCancelled else { return }
                            switch sessionTarget {
                            case .device(let target, let pin, let permissions, _):
                                await self.connectToDevice(
                                    target,
                                    pin: pin,
                                    forceTurn: useForceTurn,
                                    permissions: permissions,
                                    sessionKind: .agent,
                                    initialAgentState: preserved,
                                    isAutoRetry: true,
                                    initialStatusDetail: reconnectStatus
                                )
                            case .guest(let code, let pin, let permissions, _):
                                await self.connectGuestCode(
                                    code,
                                    pin: pin,
                                    requireUnattended: true,
                                    forceTurn: useForceTurn,
                                    permissions: permissions,
                                    sessionKind: .agent,
                                    initialAgentState: preserved,
                                    reuseExistingGuestSession: true,
                                    isAutoRetry: true,
                                    initialStatusDetail: reconnectStatus
                                )
                            }
                        }
                        return
                    }
                }
                if state.phase == .error,
                   state.canAutoRetryP2P,
                   self.p2pAutoRetryCount == 0,
                   case .device(let target, let pin, let permissions, let sessionKind) = self.lastSessionTarget {
                    self.p2pAutoRetryCount = 1
                    var retryBanner = state
                    retryBanner.phase = .connecting
                    retryBanner.error = nil
                    retryBanner.canRetryWithTurn = false
                    retryBanner.canAutoRetryP2P = false
                    retryBanner.statusDetail = L10n.t("P2P 直连受阻，正在自动重试一次…")
                    self.activeSessionState = retryBanner
                    self.sessionChromeStore.publish(retryBanner)
                    self.sessionTelemetry.publish(retryBanner)
                    self.sessionTerminalStore.publish(retryBanner)
                    self.sessionAgentStore.publish(retryBanner)
                    self.sessionFileManagerStore.publish(retryBanner)
                    self.autoRetryTask?.cancel()
                    let preserved = self.capturedAgentStateForReconnect(sessionKind: sessionKind)
                    let preservedShellId = self.capturedShellIdForReconnect(sessionKind: sessionKind)
                    self.autoRetryTask = Task { @MainActor [weak self] in
                        guard let self, !Task.isCancelled else { return }
                        await self.connectToDevice(target, pin: pin, forceTurn: false, permissions: permissions, sessionKind: sessionKind, initialAgentState: preserved, initialShellId: preservedShellId, isAutoRetry: true)
                    }
                    return
                }
                self.sessionChromeStore.publish(state)
                self.sessionTelemetry.publish(state)
                self.sessionTerminalStore.publish(state)
                self.sessionAgentStore.publish(state)
                self.sessionFileManagerStore.publish(state)
                if self.activeSessionState?.phase != state.phase ||
                    self.activeSessionState?.headlessMode != state.headlessMode ||
                    self.activeSessionState?.shellMode != state.shellMode ||
                    self.activeSessionState?.filesMode != state.filesMode ||
                    self.activeSessionState?.agentMode != state.agentMode {
                    self.activeSessionState = state
                }
            }
        }
        engine.start()
    }

    private func handleForegroundReconnectIfNeeded(engine: WebRTCSessionEngine) async {
        guard let target = lastSessionTarget else {
            engine.notifyForegroundReconnectUnavailable()
            return
        }
        switch target {
        case .device(let device, let pin, let permissions, let sessionKind):
            guard SessionBackgroundPolicy.shouldAutoReconnect(isGuest: false, hasPin: !(pin ?? "").isEmpty) else {
                engine.notifyForegroundReconnectUnavailable()
                return
            }
            let preserved = capturedAgentStateForReconnect(sessionKind: sessionKind)
            let preservedShellId = capturedShellIdForReconnect(sessionKind: sessionKind)
            let statusMsg = L10n.t("从后台返回，正在自动恢复连接…")
            if var banner = activeSessionState {
                banner.phase = .connecting
                banner.warning = nil
                banner.error = nil
                banner.statusDetail = statusMsg
                activeSessionState = banner
                sessionChromeStore.publish(banner)
            }
            await connectToDevice(
                device,
                pin: pin,
                forceTurn: lastSessionForceTurn,
                permissions: permissions,
                sessionKind: sessionKind,
                initialAgentState: preserved,
                initialShellId: preservedShellId,
                isAutoRetry: false,
                initialStatusDetail: statusMsg
            )
        case .guest(let code, let pin, let permissions, let sessionKind):
            let hasPin = !(pin ?? "").isEmpty
            guard SessionBackgroundPolicy.shouldAutoReconnect(isGuest: true, hasPin: hasPin) else {
                engine.notifyForegroundReconnectUnavailable()
                return
            }
            let preserved = capturedAgentStateForReconnect(sessionKind: sessionKind)
            let preservedShellId = capturedShellIdForReconnect(sessionKind: sessionKind)
            let statusMsg = L10n.t("从后台返回，正在自动恢复连接…")
            if var banner = activeSessionState {
                banner.phase = .connecting
                banner.warning = nil
                banner.error = nil
                banner.statusDetail = statusMsg
                activeSessionState = banner
                sessionChromeStore.publish(banner)
            }
            await connectGuestCode(
                code,
                pin: pin,
                requireUnattended: true,
                forceTurn: lastSessionForceTurn,
                permissions: permissions,
                sessionKind: sessionKind,
                initialAgentState: preserved,
                initialShellId: preservedShellId,
                reuseExistingGuestSession: true,
                initialStatusDetail: statusMsg
            )
        }
    }

    private func ensureControllerRegistered() async throws {
        let pub = try SecureMessageCrypto.publicBundle(for: identity)
        if let existingId = await api.currentControllerId(), !existingId.isEmpty {
            if existingId == registeredControllerId {
                return
            }
            do {
                let device = try await api.getDevice(id: existingId)
                if device.publicKey == pub {
                    registeredControllerId = existingId
                    return
                }
            } catch let error as ApiException {
                if error.status != 404 && error.status != 403 {
                    throw error
                }
                registeredControllerId = nil
            }
        }
        if let existing = try? await api.listDevices() {
            let reusable = existing
                .filter {
                    $0.role.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == "controller"
                        && $0.platform.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == "ios"
                        && $0.publicKey == pub
                }
                .max { lhs, rhs in
                    let lSeen = lhs.lastSeenAt ?? ""
                    let rSeen = rhs.lastSeenAt ?? ""
                    let lk = lSeen.isEmpty ? (lhs.createdAt ?? "") : lSeen
                    let rk = rSeen.isEmpty ? (rhs.createdAt ?? "") : rSeen
                    return lk < rk
                }
            if let reusable {
                await api.saveControllerId(reusable.id)
                registeredControllerId = reusable.id
                return
            }
        }
        let device = try await api.createControllerDevice(
            name: UIDevice.current.name,
            platform: "ios",
            publicKey: pub
        )
        await api.saveControllerId(device.id)
        registeredControllerId = device.id
    }

    private var languageChosenAsGuest = false

    private func syncPreferences() async {
        guard user != nil else { return }
        var req = lastAccountPrefs
        req.themePreset = themePreset
        req.colorMode = colorMode
        req.defaultCodec = preferredCodec
        req.bitrateCapMbps = bitrateCapMbps
        req.defaultTurn = defaultTurn
        req.language = appLanguage.rawValue
        req.updatedAt = ""
        do {
            let res = try await api.updatePreferences(req)
            applyAccountPreferences(res.preferences)
            showToast(L10n.t("主题与布局偏好已与账号实时同步"))
        } catch {
            errorMessage = friendlyError(error)
        }
    }

    private func applyAccountPreferences(_ prefs: AccountPreferences) {
        lastAccountPrefs = prefs
        let preset = Self.normalizeThemePreset(prefs.themePreset)
        themePreset = preset
        store.setThemePreset(preset)
        if !prefs.colorMode.isEmpty {
            let mode = prefs.colorMode.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            colorMode = mode
            store.setColorMode(mode)
        }
        if !prefs.defaultCodec.isEmpty {
            let raw = prefs.defaultCodec.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            let codec = (raw.isEmpty || raw == "auto") ? "hevc" : raw
            preferredCodec = codec
            store.setPreferredCodec(codec)
        }
        defaultTurn = prefs.defaultTurn
        store.setDefaultTurn(prefs.defaultTurn)
        bitrateCapMbps = prefs.bitrateCapMbps
        if languageChosenAsGuest, user != nil {
            // A choice made before sign-in wins once; push it up so the account follows this device.
            languageChosenAsGuest = false
            Task { await syncPreferences() }
        } else {
            applyAppLanguage(AppLanguage.normalize(prefs.language))
        }
    }

    func setAppLanguage(_ language: AppLanguage) async {
        languageChosenAsGuest = user == nil
        applyAppLanguage(language)
        await syncPreferences()
    }

    private func applyAppLanguage(_ language: AppLanguage) {
        guard appLanguage != language || L10n.current != language else { return }
        L10n.setLanguage(language)
        appLanguage = language
    }

    private func startAutoRefresh() {
        stopAutoRefresh()
        refreshTask = Task {
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 12_000_000_000)
                if activeSessionEngine == nil, user != nil {
                    if let list = try? await api.listDevices() {
                        let selfId = await api.currentControllerId()
                        devices = filterVisibleDevices(list, controllerId: selfId)
                    }
                    await pingServer()
                }
            }
        }
    }

    private func stopAutoRefresh() {
        refreshTask?.cancel()
        refreshTask = nil
    }

    private func startAccountSyncLoop() {
        stopAccountSyncLoop()
        accountSyncTask = Task { [weak self] in
            var backoffNs: UInt64 = 2_000_000_000
            while !Task.isCancelled {
                guard let self else { return }
                if self.user == nil || self.activeSessionEngine != nil {
                    try? await Task.sleep(nanoseconds: 1_500_000_000)
                    continue
                }
                guard let myDeviceId = await self.api.currentControllerId(), !myDeviceId.isEmpty else {
                    try? await Task.sleep(nanoseconds: 2_000_000_000)
                    continue
                }

                var connectedSocket: SignalSocket?
                do {
                    let token = try await self.api.signalToken()
                    let wsUrl = try await self.api.signalUrl()
                    try Task.checkCancellation()
                    let socket = try await SignalSocket.connect(url: wsUrl, token: token)
                    connectedSocket = socket
                    self.accountSyncSocket = socket
                    let hello = try Envelope.make(
                        type: Wire.typeClientHello,
                        deviceId: myDeviceId,
                        payloadObject: ClientHelloPayload(
                            platform: "ios",
                            deviceName: UIDevice.current.name,
                            appVersion: RemoteHostUpdatePolicy.normalizeVersion(self.currentAppVersion),
                            capabilities: ["preferences-sync", "presence"]
                        )
                    )
                    try await socket.send(hello)
                    backoffNs = 2_000_000_000

                    for await event in socket.events {
                        if Task.isCancelled || self.user == nil || self.activeSessionEngine != nil {
                            break
                        }
                        switch event {
                        case .message(let env):
                            await self.handleAccountSyncEnvelope(env, selfControllerId: myDeviceId)
                        case .closed(_, _), .failed(_):
                            break
                        }
                        if case .closed = event { break }
                        if case .failed = event { break }
                    }
                } catch is CancellationError {
                    connectedSocket?.close()
                    if self.accountSyncSocket === connectedSocket {
                        self.accountSyncSocket = nil
                    }
                    return
                } catch let error as ApiException where error.status == 401 {
                    _ = try? await self.api.forceRefreshSignalToken()
                } catch {
                    // transient signaling reconnect
                }

                if self.accountSyncSocket === connectedSocket {
                    self.accountSyncSocket = nil
                }
                connectedSocket?.close()
                try? await Task.sleep(nanoseconds: backoffNs)
                backoffNs = min(backoffNs * 2, 15_000_000_000)
            }
        }
    }

    private func stopAccountSyncLoop() {
        accountSyncTask?.cancel()
        accountSyncTask = nil
        accountSyncSocket?.close()
        accountSyncSocket = nil
    }

    private func handleAccountSyncEnvelope(_ env: Envelope, selfControllerId: String) async {
        switch env.type {
        case Wire.typePreferencesUpdate:
            if let prefs = try? env.decodePayload(AccountPreferences.self) {
                applyAccountPreferences(prefs)
            }
        case Wire.typePresenceUpdate:
            guard let presence = try? env.decodePayload(PresencePayload.self),
                  !presence.deviceId.isEmpty else {
                return
            }
            var found = false
            var upgradedNotice: String?
            let latestVer = latestKnownHostVersion
            var updatedList = devices.map { device -> Device in
                if device.id == presence.deviceId {
                    found = true
                    var copy = device
                    let prevVer = copy.appVersion
                    copy.online = presence.online
                    let trimmedVer = presence.appVersion.trimmingCharacters(in: .whitespacesAndNewlines)
                    if !trimmedVer.isEmpty {
                        copy.appVersion = trimmedVer
                    }
                    copy.remoteUpdateCapable = presence.online ? presence.remoteUpdateCapable : false
                    if presence.online, let prevStatus = copy.updateStatus {
                        if prevStatus.phase.lowercased() == "restarting"
                            || !RemoteHostUpdatePolicy.isOutdated(hostVersion: copy.appVersion, latestVersion: latestVer) {
                            if !copy.appVersion.isEmpty && copy.appVersion != prevVer {
                                upgradedNotice = L10n.f("%@ 已更新至 v%@", copy.name, copy.appVersion)
                            }
                            copy.updateStatus = nil
                        }
                    }
                    return copy
                }
                return device
            }
            if found {
                updatedList = filterVisibleDevices(updatedList, controllerId: selfControllerId)
                devices = updatedList
                if let upgradedNotice {
                    showToast(upgradedNotice)
                }
            } else if presence.online {
                if let list = try? await api.listDevices() {
                    devices = filterVisibleDevices(list, controllerId: selfControllerId)
                }
            }
        case Wire.typeDeviceUpdateStatus:
            guard var status = try? env.decodePayload(DeviceUpdateStatus.self) else {
                return
            }
            let devId = status.deviceId.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                ? (env.deviceId ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
                : status.deviceId.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !devId.isEmpty else { return }
            status.deviceId = devId
            var devName = devId
            devices = devices.map { d in
                guard d.id == devId else { return d }
                devName = d.name.isEmpty ? devId : d.name
                var copy = d
                let curVer = status.currentVersion.trimmingCharacters(in: .whitespacesAndNewlines)
                if !curVer.isEmpty {
                    copy.appVersion = curVer
                }
                copy.updateStatus = status
                return copy
            }
            switch status.phase.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
            case "skipped":
                showToast(L10n.f("%@ 已跳过更新：设备正在远程会话中", devName))
            case "failed":
                let detail = status.error.trimmingCharacters(in: .whitespacesAndNewlines)
                showToast(L10n.f("%@ 更新失败：%@", devName, detail.isEmpty ? L10n.t("更新失败") : detail))
            default:
                break
            }
        default:
            break
        }
    }

    private func emailAuthError(_ error: Error) -> String {
        if let apiError = error as? ApiException, apiError.status == 404 {
            return L10n.t("当前信令服务器版本暂不支持邮箱验证码或密码管理，请将 deskpeer-server 升级至 v0.1.24 或更高版本。")
        }
        return friendlyError(error)
    }

    private func friendlyError(_ error: Error) -> String {
        if let apiError = error as? ApiException {
            switch apiError.code {
            case "invalid_credentials":
                return L10n.t("邮箱或密码错误。")
            case "disposable_email":
                return L10n.t("请使用常用邮箱，不支持临时一次性邮箱。")
            case "email_taken":
                return L10n.t("该邮箱已被注册。")
            case "weak_password":
                return apiError.message.localizedCaseInsensitiveContains("space")
                    ? L10n.t("密码不能包含空格。")
                    : L10n.t("密码至少需要 6 个字符，且不能包含空格。")
            case "invalid_guest_code":
                return L10n.t("远控码无效或已过期。")
            case "device_not_available":
                return L10n.t("目标设备当前不可共享，请检查其在线与准备状态。")
            case "unauthorized", "invalid_refresh_token":
                return L10n.t("登录状态已过期，请重新登录。")
            case "registration_disabled":
                return L10n.t("当前已关闭账号注册。")
            case "rate_limited":
                return L10n.t("操作过于频繁，请稍后再试。")
            case "qr_expired", "qr_not_found":
                return L10n.t("登录二维码已过期或无效，请刷新后重试。")
            case "email_not_configured":
                return L10n.t("当前服务器尚未配置邮件服务，暂不支持发送邮箱验证码。")
            case "cooldown_active":
                if let sec = apiError.retryAfterSec, sec > 0 {
                    return L10n.f("操作过于频繁，请 %ld 秒后再重新获取验证码。", sec)
                }
                return L10n.t("请稍候再重新获取验证码。")
            case "email_send_failed":
                return L10n.t("验证码邮件发送失败，请稍后重试。")
            case "verification_code_required":
                return L10n.t("请先获取并输入 6 位邮箱验证码。")
            case "invalid_reset_code", "invalid_verification_code":
                return L10n.t("验证码无效或已过期，请核对或重新获取。")
            case "invalid_current_password":
                return L10n.t("当前密码不正确。")
            case "same_password":
                return L10n.t("新密码不能与当前密码相同。")
            case "invalid_email":
                return L10n.t("请输入有效的邮箱地址。")
            default:
                break
            }
        }
        if let urlError = error as? URLError {
            switch urlError.code {
            case .timedOut:
                return L10n.t("请求超时，请检查网络后重试。")
            case .cancelled:
                return L10n.t("请求已取消。")
            case .notConnectedToInternet, .cannotConnectToHost, .cannotFindHost,
                 .networkConnectionLost, .dnsLookupFailed, .secureConnectionFailed,
                 .serverCertificateUntrusted, .serverCertificateHasBadDate,
                 .serverCertificateHasUnknownRoot, .serverCertificateNotYetValid:
                return L10n.t("无法连接到信令服务器，请检查网络后重试。")
            default:
                return L10n.t("网络请求失败，请检查网络后重试。")
            }
        }
        var text = error.localizedDescription
        if let regex = try? NSRegularExpression(pattern: "(?:https?|wss?)://[^\\s\"']+", options: .caseInsensitive) {
            let range = NSRange(text.startIndex..<text.endIndex, in: text)
            text = regex.stringByReplacingMatches(in: text, options: [], range: range, withTemplate: L10n.t("信令服务器"))
        }
        for sensitiveHost in ["43.139.148.5", "signal-direct.syngnat.top", "signal.syngnat.top"] {
            text = text.replacingOccurrences(of: sensitiveHost, with: L10n.t("信令服务器"), options: .caseInsensitive)
        }
        return text
    }
}
