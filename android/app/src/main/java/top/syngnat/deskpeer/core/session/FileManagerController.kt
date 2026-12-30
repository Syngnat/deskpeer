package top.syngnat.deskpeer.core.session

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import top.syngnat.deskpeer.core.model.ControlMessage
import top.syngnat.deskpeer.core.model.FileTransferPaths
import top.syngnat.deskpeer.core.model.FileTransferWire
import top.syngnat.deskpeer.core.model.FsBreadcrumb
import top.syngnat.deskpeer.core.model.FsEntry
import top.syngnat.deskpeer.core.model.FsListAssembler
import top.syngnat.deskpeer.core.model.FsMessage
import top.syngnat.deskpeer.core.model.FsRoot
import top.syngnat.deskpeer.core.model.Wire
import java.io.File
import java.util.Locale
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicLong

enum class TransferDirection { UPLOAD, DOWNLOAD }
enum class TransferStatus { QUEUED, ACTIVE, COMPLETED, CANCELED, FAILED }

data class TransferTask(
    val id: String,
    val direction: TransferDirection,
    val title: String,
    val fileCount: Int = 1,
    val completedFiles: Int = 0,
    val bytesTransferred: Long = 0L,
    val totalBytes: Long = 0L,
    val status: TransferStatus = TransferStatus.QUEUED,
    val detail: String = "",
    val error: String? = null,
    val resumable: Boolean = false,
) {
    val isTerminal: Boolean
        get() = status == TransferStatus.COMPLETED || status == TransferStatus.CANCELED || status == TransferStatus.FAILED

    val isActiveOrQueued: Boolean
        get() = status == TransferStatus.QUEUED || status == TransferStatus.ACTIVE

    val canResume: Boolean
        get() = status == TransferStatus.FAILED && resumable

    val progressFraction: Float
        get() = when {
            status == TransferStatus.COMPLETED -> 1f
            totalBytes > 0L -> (bytesTransferred.toDouble() / totalBytes.toDouble()).toFloat().coerceIn(0f, 1f)
            fileCount > 0 && completedFiles > 0 -> (completedFiles.toFloat() / fileCount.toFloat()).coerceIn(0f, 1f)
            else -> 0f
        }
}

data class FilePaneState(
    val roots: List<FsRoot> = emptyList(),
    val currentPath: String = "",
    val parentPath: String = "",
    val breadcrumbs: List<FsBreadcrumb> = listOf(FsBreadcrumb("All", "")),
    val entries: List<FsEntry> = emptyList(),
    val filterQuery: String = "",
    val selectedPaths: Set<String> = emptySet(),
    val loading: Boolean = false,
    val error: String? = null,
    val hasSharedStorageAccess: Boolean = true,
) {
    val filteredEntries: List<FsEntry>
        get() {
            val q = filterQuery.trim().lowercase(Locale.US)
            if (q.isEmpty()) return entries
            return entries.filter { it.name.lowercase(Locale.US).contains(q) }
        }
}

data class FileManagerUiState(
    val fsReady: Boolean = false,
    val filesReady: Boolean = false,
    val filePermissionGranted: Boolean = true,
    val remotePlatform: String = "",
    val remoteDeviceName: String = "",
    val remoteSeparator: String = "/",
    val remoteHomeDir: String = "",
    val remoteDownloadDir: String = "",
    val localPane: FilePaneState = FilePaneState(),
    val remotePane: FilePaneState = FilePaneState(),
    val transfers: List<TransferTask> = emptyList(),
    val queueExpanded: Boolean = false,
    val bannerMessage: String? = null,
    val bannerIsError: Boolean = false,
) {
    val activeTransferCount: Int
        get() = transfers.count { it.isActiveOrQueued }

    val resumableTransferCount: Int
        get() = transfers.count { it.canResume }
}

class FileManagerController(
    private val localFs: LocalFsProvider,
    private val isClosed: () -> Boolean,
    private val isFsOpen: () -> Boolean,
    private val isFilesOpen: () -> Boolean,
    private val sendFsRaw: (ByteArray) -> Boolean,
    private val sendFilesBinary: (ByteArray) -> Boolean,
    private val filesBufferedAmount: () -> Long,
    private val ioDispatcher: CoroutineDispatcher = Dispatchers.IO,
    private val nowMs: () -> Long = { System.currentTimeMillis() },
    initialFilesPermission: Boolean = true,
    initialCwd: String? = null,
    private val resolveErrorText: (FileManagerErrorCode, String?) -> String = { code, arg -> code.defaultEnglishMessage(arg) },
    private val syncIncomingForTest: Boolean = false,
) {
    private val initialTrimmedCwd = initialCwd?.trim().orEmpty()
    private sealed interface IncomingFrame {
        data class Fs(val bytes: ByteArray) : IncomingFrame
        data class Files(val bytes: ByteArray) : IncomingFrame
        data class CancelTransfer(val transferId: String) : IncomingFrame
        data class FlushPreserveTransfer(val transferId: String) : IncomingFrame
        data object CancelAllActive : IncomingFrame
        data class FilesChannelClosed(val errMsg: String) : IncomingFrame
        data class Barrier(val done: CompletableDeferred<Unit>) : IncomingFrame
    }

    private data class ResumableDownloadSpec(
        val remotePaths: List<String>,
        val localDir: File,
        val completedRelPaths: MutableSet<String> = ConcurrentHashMap.newKeySet(),
        @Volatile var completedFiles: Int = 0,
        @Volatile var completedBytes: Long = 0L,
    )

    private data class DownloadTracking(
        val approvedLocalDir: File,
        var ackReceived: Boolean = false,
        var expectedFiles: Int = 0,
        var resumeBaseFiles: Int = 0,
        var completedFiles: Int = 0,
        var resumeBaseBytes: Long = 0L,
        var completedBytes: Long = 0L,
        var activeFileBytes: Long = 0L,
        var totalBytes: Long = 0L,
    )

    private val scope = CoroutineScope(SupervisorJob() + ioDispatcher)
    private val lock = Any()
    private val listAssembler = FsListAssembler()
    private val incomingChannel = Channel<IncomingFrame>(Channel.UNLIMITED)
    private val approvedDownloads = ConcurrentHashMap<String, DownloadTracking>()
    private val resumableDownloads = ConcurrentHashMap<String, ResumableDownloadSpec>()
    private val resumableUploads = ConcurrentHashMap<String, ResumableUploadSpec>()
    private val canceledTransfers = ConcurrentHashMap.newKeySet<String>()
    private val disconnectInterruptedTransfers = ConcurrentHashMap.newKeySet<String>()
    private val batchMkdirRequestIds = ConcurrentHashMap.newKeySet<String>()
    private val lastProgressEmitMs = ConcurrentHashMap<String, Long>()

    @Volatile
    private var remoteCapabilities: Set<String> = emptySet()
    @Volatile
    private var latestRemoteListRequestId: String = ""
    @Volatile
    private var remoteInitialListed = false
    @Volatile
    private var localNavJob: Job? = null
    private val localNavSeq = AtomicLong(0L)
    private var helloFallbackJob: Job? = null

    private val receiver = FileTransferReceiver(
        baseDir = localFs.defaultDownloadDir(),
        destResolver = { manifest ->
            val tid = manifest.transferId?.trim().orEmpty()
            if (tid.isNotEmpty()) {
                approvedDownloads[tid]?.approvedLocalDir ?: localFs.defaultDownloadDir()
            } else {
                localFs.defaultDownloadDir()
            }
        },
        isTransferCanceled = { tid -> canceledTransfers.contains(tid) },
        nowMs = nowMs,
    )

    private val stateFlow = MutableStateFlow(
        FileManagerUiState(filePermissionGranted = initialFilesPermission),
    )
    val state: StateFlow<FileManagerUiState> = stateFlow

    private val uploadRunner = FileTransferUploadRunner(
        scope = scope,
        localFs = localFs,
        isClosed = isClosed,
        isFsOpen = isFsOpen,
        isFilesOpen = isFilesOpen,
        sendFs = ::sendFs,
        sendFilesBinary = sendFilesBinary,
        filesBufferedAmount = filesBufferedAmount,
        peerSupports = ::peerSupports,
        remoteSeparator = { stateFlow.value.remoteSeparator },
        hasFilePermission = { stateFlow.value.filePermissionGranted },
        taskById = { id -> stateFlow.value.transfers.firstOrNull { it.id == id } },
        updateTask = ::updateTask,
        showBanner = ::showBanner,
        shouldEmitProgress = ::shouldEmitProgress,
        clearProgressThrottle = { lastProgressEmitMs.remove(it) },
        refreshRemoteIfReady = ::refreshRemoteIfReady,
        errorText = ::errorText,
        localizeThrowable = ::localizeThrowable,
        resumableUploads = resumableUploads,
        canceledTransfers = canceledTransfers,
        disconnectInterruptedTransfers = disconnectInterruptedTransfers,
        batchMkdirRequestIds = batchMkdirRequestIds,
    )

    init {
        loadLocalInitial()
        if (!syncIncomingForTest) {
            startIncomingWorker()
        }
        uploadRunner.start()
    }

    fun onPermissionsChanged(filesAllowed: Boolean) {
        val prev = stateFlow.value
        val wasGranted = prev.filePermissionGranted
        if (!filesAllowed) {
            val disabledMsg = errorText(FileManagerErrorCode.PERMISSION_DISABLED)
            val activeIds = prev.transfers.filter { it.isActiveOrQueued }
            for (task in activeIds) {
                canceledTransfers.add(task.id)
                disconnectInterruptedTransfers.remove(task.id)
                resumableUploads.remove(task.id)
                resumableDownloads.remove(task.id)
                if (task.direction == TransferDirection.DOWNLOAD) {
                    approvedDownloads.remove(task.id)
                    lastProgressEmitMs.remove(task.id)
                    if (isFsOpen()) {
                        sendFs(FsMessage(type = FileTransferWire.FS_MSG_CANCEL_TRANSFER, transferId = task.id))
                    }
                }
            }
            approvedDownloads.clear()
            resumableUploads.clear()
            resumableDownloads.clear()
            uploadRunner.failAllResumeWaiters()
            enqueueReceiverCancelAll()
            stateFlow.update { st ->
                st.copy(
                    filePermissionGranted = false,
                    remotePane = st.remotePane.copy(
                        selectedPaths = emptySet(),
                        loading = false,
                        error = disabledMsg,
                    ),
                    transfers = st.transfers.map { task ->
                        if (task.isActiveOrQueued) {
                            task.copy(status = TransferStatus.CANCELED, error = disabledMsg, resumable = false)
                        } else {
                            task.copy(resumable = false)
                        }
                    },
                )
            }
            uploadRunner.cancelActive()
            return
        }
        stateFlow.update { st ->
            st.copy(
                filePermissionGranted = true,
                remotePane = if (!wasGranted) st.remotePane.copy(error = null) else st.remotePane,
                bannerMessage = if (!wasGranted && st.bannerIsError) null else st.bannerMessage,
                bannerIsError = if (!wasGranted && st.bannerIsError) false else st.bannerIsError,
            )
        }
        if (!wasGranted && isFsOpen()) {
            refreshRemote()
        }
    }

    fun onFsChannelOpen() {
        if (isClosed()) return
        stateFlow.update { it.copy(fsReady = true) }
        if (isFsOpen() && stateFlow.value.filePermissionGranted) {
            sendFs(
                FsMessage(
                    type = FileTransferWire.FS_MSG_HELLO,
                    requestId = Wire.newId(),
                    capabilities = FileTransferWire.DEFAULT_FS_CAPABILITIES,
                ),
            )
        }
        helloFallbackJob?.cancel()
        helloFallbackJob = scope.launch {
            delay(450L)
            if (!isClosed() && isFsOpen() && stateFlow.value.filePermissionGranted && stateFlow.value.remotePane.roots.isEmpty()) {
                sendFs(
                    FsMessage(
                        type = FileTransferWire.FS_MSG_HELLO,
                        requestId = Wire.newId(),
                        capabilities = FileTransferWire.DEFAULT_FS_CAPABILITIES,
                    ),
                )
            }
        }
    }

    fun onFsChannelClosed() {
        helloFallbackJob?.cancel()
        helloFallbackJob = null
        listAssembler.clear()
        batchMkdirRequestIds.clear()
        uploadRunner.failAllResumeWaiters()
        stateFlow.update { it.copy(fsReady = false) }
    }

    fun onFilesChannelOpen() {
        if (isClosed()) return
        stateFlow.update { it.copy(filesReady = true) }
    }

    fun onFilesChannelClosed() {
        val errMsg = errorText(FileManagerErrorCode.FILES_CHANNEL_NOT_READY)
        stateFlow.update { it.copy(filesReady = false) }
        uploadRunner.failAllResumeWaiters()
        for (task in stateFlow.value.transfers) {
            if (task.isActiveOrQueued && task.direction == TransferDirection.UPLOAD) {
                disconnectInterruptedTransfers.add(task.id)
                resumableUploads[task.id]?.runGen?.incrementAndGet()
            }
        }
        uploadRunner.cancelActive()
        if (syncIncomingForTest) {
            processFilesChannelClosedOnActor(errMsg)
        } else {
            incomingChannel.trySend(IncomingFrame.FilesChannelClosed(errMsg))
        }
    }

    private fun processFilesChannelClosedOnActor(errMsg: String) {
        // Flush partials first so any queued Complete frames already processed
        // ahead of this event finish cleanly before clearing approvedDownloads.
        receiver.flushPreserveResumable()
        val pendingTasks = stateFlow.value.transfers.filter { it.isActiveOrQueued }
        for (task in pendingTasks) {
            disconnectInterruptedTransfers.add(task.id)
            if (task.direction == TransferDirection.DOWNLOAD) {
                approvedDownloads.remove(task.id)
                lastProgressEmitMs.remove(task.id)
            }
        }
        approvedDownloads.clear()
        stateFlow.update { st ->
            st.copy(
                filesReady = isFilesOpen(),
                transfers = st.transfers.map { task ->
                    if (task.isActiveOrQueued) {
                        task.copy(
                            status = TransferStatus.FAILED,
                            error = errMsg,
                            resumable = isTaskResumable(task.id),
                        )
                    } else {
                        task
                    }
                },
                bannerMessage = if (pendingTasks.isNotEmpty()) errMsg else st.bannerMessage,
                bannerIsError = if (pendingTasks.isNotEmpty()) true else st.bannerIsError,
            )
        }
    }

    fun onControlFileTransferError(message: String) {
        if (isClosed()) return
        val errMsg = message.trim().ifEmpty { errorText(FileManagerErrorCode.REMOTE_OP_FAILED) }
        val lower = errMsg.lowercase(Locale.US)
        val recoverable = "insufficient disk space" in lower ||
            "resume is already active" in lower ||
            errMsg == errorText(FileManagerErrorCode.INSUFFICIENT_DISK_SPACE) ||
            errMsg == errorText(FileManagerErrorCode.RESUME_CONFLICT)
        val activeTasks = stateFlow.value.transfers.filter { it.status == TransferStatus.ACTIVE }
        for (task in activeTasks) {
            if (task.direction == TransferDirection.DOWNLOAD) {
                approvedDownloads.remove(task.id)
                lastProgressEmitMs.remove(task.id)
                if (recoverable) {
                    enqueueReceiverFlushPreserve(task.id)
                } else {
                    canceledTransfers.add(task.id)
                    enqueueReceiverCancel(task.id)
                }
            } else {
                resumableUploads[task.id]?.runGen?.incrementAndGet()
                if (recoverable) {
                    disconnectInterruptedTransfers.add(task.id)
                }
                uploadRunner.cancelIfActive(task.id)
            }
        }
        stateFlow.update { st ->
            st.copy(
                transfers = st.transfers.map { task ->
                    if (task.status == TransferStatus.ACTIVE) {
                        task.copy(
                            status = TransferStatus.FAILED,
                            error = errMsg,
                            resumable = recoverable && isTaskResumable(task.id),
                        )
                    } else {
                        task
                    }
                },
                bannerMessage = errMsg,
                bannerIsError = true,
            )
        }
    }

    fun handleFsRawMessage(raw: ByteArray) {
        if (isClosed()) return
        if (syncIncomingForTest) {
            processFsRawMessage(raw)
        } else {
            incomingChannel.trySend(IncomingFrame.Fs(raw))
        }
    }

    fun handleFilesBinaryFrame(data: ByteArray) {
        if (isClosed()) return
        if (syncIncomingForTest) {
            processFilesBinaryFrame(data)
        } else {
            incomingChannel.trySend(IncomingFrame.Files(data))
        }
    }

    internal suspend fun drainIncoming() {
        if (syncIncomingForTest || isClosed()) return
        val done = CompletableDeferred<Unit>()
        if (incomingChannel.trySend(IncomingFrame.Barrier(done)).isSuccess) {
            done.await()
        }
    }

    private fun startIncomingWorker() {
        scope.launch {
            for (frame in incomingChannel) {
                if (isClosed()) {
                    if (frame is IncomingFrame.Barrier) frame.done.complete(Unit)
                    break
                }
                when (frame) {
                    is IncomingFrame.Fs -> processFsRawMessage(frame.bytes)
                    is IncomingFrame.Files -> processFilesBinaryFrame(frame.bytes)
                    is IncomingFrame.CancelTransfer -> receiver.cancelByTransferId(frame.transferId)
                    is IncomingFrame.FlushPreserveTransfer -> receiver.flushPreserveByTransferId(frame.transferId)
                    IncomingFrame.CancelAllActive -> receiver.cancelAllActive()
                    is IncomingFrame.FilesChannelClosed -> processFilesChannelClosedOnActor(frame.errMsg)
                    is IncomingFrame.Barrier -> frame.done.complete(Unit)
                }
            }
        }
    }

    private fun processFsRawMessage(raw: ByteArray) {
        if (isClosed()) return
        val msg = runCatching { FsMessage.decode(raw) }.getOrNull() ?: return
        when (msg.type.trim().lowercase(Locale.US)) {
            FileTransferWire.FS_MSG_HELLO, FileTransferWire.FS_MSG_ROOTS -> handleFsHello(msg)
            FileTransferWire.FS_MSG_LIST -> handleFsList(msg)
            FileTransferWire.FS_MSG_MKDIR -> handleFsMutationResponse(msg, refreshRemote = true)
            FileTransferWire.FS_MSG_RENAME -> handleFsMutationResponse(msg, refreshRemote = true)
            FileTransferWire.FS_MSG_DELETE -> handleFsMutationResponse(msg, refreshRemote = true)
            FileTransferWire.FS_MSG_DOWNLOAD_ACK -> handleFsDownloadAck(msg)
            FileTransferWire.FS_MSG_RESUME_QUERY -> handleFsResumeQuery(msg)
            FileTransferWire.FS_MSG_RESUME_ACK -> handleFsResumeAck(msg)
        }
    }

    private fun processFilesBinaryFrame(data: ByteArray) {
        if (isClosed()) return
        val result = receiver.handle(data)
        val event = result.getOrElse { err ->
            val rxErr = err as? FileReceiveException
            if (rxErr?.code == FileManagerErrorCode.CLIPBOARD_FILES_DISABLED) {
                return
            }
            val errText = localizeThrowable(err, FileManagerErrorCode.RECEIVE_FAILED)
            val tid = rxErr?.transferId?.trim().orEmpty()
            if (tid.isNotEmpty()) {
                val recoverable = rxErr?.code == FileManagerErrorCode.INSUFFICIENT_DISK_SPACE ||
                    rxErr?.code == FileManagerErrorCode.RESUME_CONFLICT
                if (recoverable) {
                    failResumableDownloadTransfer(tid, errText, notifyRemoteCancel = true)
                } else {
                    failDownloadTransfer(tid, errText, notifyRemoteCancel = true)
                }
            } else {
                showBanner(errText, isError = true)
            }
            return
        } ?: return
        handleReceiveEvent(event)
    }

    fun handleControlFileProgress(msg: ControlMessage) {
        if (msg.fileDone == true && !msg.filePath.isNullOrBlank()) {
            // Remote host finished saving an uploaded file.
            refreshRemoteIfReady()
        }
    }

    // --- Local Pane Operations ---

    fun loadLocalInitial() {
        val seq = localNavSeq.incrementAndGet()
        localNavJob?.cancel()
        localNavJob = scope.launch {
            val roots = localFs.listRoots()
            val shared = localFs.hasSharedStorageAccess()
            val preferred = roots.firstOrNull { it.id == "downloads" }?.path
                ?: roots.firstOrNull { it.id == "deskpeer_downloads" }?.path
                ?: localFs.defaultDownloadDir().absolutePath
            val listed = localFs.listDir(preferred)
            if (localNavSeq.get() != seq) return@launch
            stateFlow.update { st ->
                if (localNavSeq.get() != seq) return@update st
                st.copy(
                    localPane = st.localPane.copy(
                        roots = roots,
                        currentPath = listed.resolvedPath,
                        parentPath = listed.parentPath,
                        breadcrumbs = FileTransferPaths.buildBreadcrumbs(listed.resolvedPath, "/"),
                        entries = listed.entries,
                        selectedPaths = emptySet(),
                        loading = false,
                        error = listed.errorCode?.let { errorText(it) } ?: listed.error,
                        hasSharedStorageAccess = shared,
                    ),
                )
            }
        }
    }

    fun navigateLocal(path: String) {
        val seq = localNavSeq.incrementAndGet()
        localNavJob?.cancel()
        stateFlow.update { it.copy(localPane = it.localPane.copy(loading = true, error = null)) }
        localNavJob = scope.launch {
            val roots = localFs.listRoots()
            val shared = localFs.hasSharedStorageAccess()
            val listed = localFs.listDir(path)
            if (localNavSeq.get() != seq) return@launch
            stateFlow.update { st ->
                if (localNavSeq.get() != seq) return@update st
                st.copy(
                    localPane = st.localPane.copy(
                        roots = roots,
                        currentPath = listed.resolvedPath,
                        parentPath = listed.parentPath,
                        breadcrumbs = FileTransferPaths.buildBreadcrumbs(listed.resolvedPath, "/"),
                        entries = listed.entries,
                        selectedPaths = emptySet(),
                        loading = false,
                        error = listed.errorCode?.let { errorText(it) } ?: listed.error,
                        hasSharedStorageAccess = shared,
                    ),
                )
            }
        }
    }

    fun navigateLocalUp() {
        val pane = stateFlow.value.localPane
        if (pane.currentPath.isEmpty()) return
        navigateLocal(pane.parentPath)
    }

    fun refreshLocal() {
        navigateLocal(stateFlow.value.localPane.currentPath)
    }

    fun setLocalFilter(query: String) {
        stateFlow.update { it.copy(localPane = it.localPane.copy(filterQuery = query)) }
    }

    fun toggleLocalSelect(path: String) {
        stateFlow.update { st ->
            val next = st.localPane.selectedPaths.toMutableSet()
            if (!next.add(path)) next.remove(path)
            st.copy(localPane = st.localPane.copy(selectedPaths = next))
        }
    }

    fun toggleLocalSelectAll() {
        stateFlow.update { st ->
            val visible = st.localPane.filteredEntries.map { it.path }.toSet()
            val allSelected = visible.isNotEmpty() && visible.all { it in st.localPane.selectedPaths }
            val next = if (allSelected) st.localPane.selectedPaths - visible else st.localPane.selectedPaths + visible
            st.copy(localPane = st.localPane.copy(selectedPaths = next))
        }
    }

    fun createLocalDir(name: String) {
        val parent = stateFlow.value.localPane.currentPath
        scope.launch {
            localFs.makeDir(parent, name)
                .onSuccess { refreshLocal() }
                .onFailure { err -> showBanner(localizeThrowable(err, FileManagerErrorCode.CREATE_FOLDER_FAILED), isError = true) }
        }
    }

    fun renameLocal(path: String, newName: String) {
        scope.launch {
            localFs.renamePath(path, newName)
                .onSuccess { refreshLocal() }
                .onFailure { err -> showBanner(localizeThrowable(err, FileManagerErrorCode.RENAME_FAILED), isError = true) }
        }
    }

    fun deleteLocalSelected() {
        val paths = stateFlow.value.localPane.selectedPaths.toList()
        if (paths.isEmpty()) return
        scope.launch {
            localFs.deletePaths(paths)
                .onSuccess { refreshLocal() }
                .onFailure { err -> showBanner(localizeThrowable(err, FileManagerErrorCode.DELETE_FAILED), isError = true) }
        }
    }

    // --- Remote Pane Operations ---

    fun navigateRemote(path: String) {
        if (!stateFlow.value.filePermissionGranted) {
            stateFlow.update {
                it.copy(remotePane = it.remotePane.copy(loading = false, error = errorText(FileManagerErrorCode.PERMISSION_DISABLED)))
            }
            return
        }
        if (!isFsOpen()) {
            stateFlow.update {
                it.copy(remotePane = it.remotePane.copy(loading = false, error = errorText(FileManagerErrorCode.FS_CHANNEL_NOT_READY)))
            }
            return
        }
        val reqId = Wire.newId()
        latestRemoteListRequestId = reqId
        stateFlow.update {
            it.copy(remotePane = it.remotePane.copy(loading = true, error = null, selectedPaths = emptySet()))
        }
        val sent = sendFs(FsMessage(type = FileTransferWire.FS_MSG_LIST, requestId = reqId, path = path))
        if (!sent) {
            stateFlow.update {
                it.copy(remotePane = it.remotePane.copy(loading = false, error = errorText(FileManagerErrorCode.FS_CHANNEL_NOT_READY)))
            }
        }
    }

    fun navigateRemoteUp() {
        val pane = stateFlow.value.remotePane
        if (pane.currentPath.isEmpty()) return
        navigateRemote(pane.parentPath)
    }

    fun refreshRemote() {
        val st = stateFlow.value
        if (!st.filePermissionGranted || !isFsOpen()) return
        if (st.remotePane.roots.isEmpty()) {
            sendFs(
                FsMessage(
                    type = FileTransferWire.FS_MSG_HELLO,
                    requestId = Wire.newId(),
                    capabilities = FileTransferWire.DEFAULT_FS_CAPABILITIES,
                ),
            )
        } else {
            navigateRemote(st.remotePane.currentPath)
        }
    }

    fun setRemoteFilter(query: String) {
        stateFlow.update { it.copy(remotePane = it.remotePane.copy(filterQuery = query)) }
    }

    fun toggleRemoteSelect(path: String) {
        stateFlow.update { st ->
            val next = st.remotePane.selectedPaths.toMutableSet()
            if (!next.add(path)) next.remove(path)
            st.copy(remotePane = st.remotePane.copy(selectedPaths = next))
        }
    }

    fun toggleRemoteSelectAll() {
        stateFlow.update { st ->
            val visible = st.remotePane.filteredEntries.map { it.path }.toSet()
            val allSelected = visible.isNotEmpty() && visible.all { it in st.remotePane.selectedPaths }
            val next = if (allSelected) st.remotePane.selectedPaths - visible else st.remotePane.selectedPaths + visible
            st.copy(remotePane = st.remotePane.copy(selectedPaths = next))
        }
    }

    fun createRemoteDir(name: String) {
        if (!stateFlow.value.filePermissionGranted) {
            showBanner(errorText(FileManagerErrorCode.PERMISSION_DISABLED), isError = true)
            return
        }
        val current = stateFlow.value.remotePane.currentPath
        if (current.isBlank()) {
            showBanner(errorText(FileManagerErrorCode.SELECT_REMOTE_FOLDER_FIRST), isError = true)
            return
        }
        val safe = runCatching { FileTransferPaths.safeName(name) }.getOrElse {
            showBanner(localizeThrowable(it, FileManagerErrorCode.INVALID_FILE_NAME), isError = true)
            return
        }
        if (!sendFs(FsMessage(type = FileTransferWire.FS_MSG_MKDIR, requestId = Wire.newId(), path = current, name = safe))) {
            showBanner(errorText(FileManagerErrorCode.FS_CHANNEL_NOT_READY), isError = true)
        }
    }

    fun renameRemote(path: String, newName: String) {
        if (!stateFlow.value.filePermissionGranted) {
            showBanner(errorText(FileManagerErrorCode.PERMISSION_DISABLED), isError = true)
            return
        }
        val safe = runCatching { FileTransferPaths.safeName(newName) }.getOrElse {
            showBanner(localizeThrowable(it, FileManagerErrorCode.INVALID_FILE_NAME), isError = true)
            return
        }
        if (!sendFs(FsMessage(type = FileTransferWire.FS_MSG_RENAME, requestId = Wire.newId(), path = path, name = safe))) {
            showBanner(errorText(FileManagerErrorCode.FS_CHANNEL_NOT_READY), isError = true)
        }
    }

    fun deleteRemoteSelected() {
        if (!stateFlow.value.filePermissionGranted) {
            showBanner(errorText(FileManagerErrorCode.PERMISSION_DISABLED), isError = true)
            return
        }
        val paths = stateFlow.value.remotePane.selectedPaths.toList()
        if (paths.isEmpty()) return
        if (!sendFs(FsMessage(type = FileTransferWire.FS_MSG_DELETE, requestId = Wire.newId(), paths = paths))) {
            showBanner(errorText(FileManagerErrorCode.FS_CHANNEL_NOT_READY), isError = true)
        }
    }

    // --- Transfer Operations ---

    fun uploadSelectedLocalToRemote() {
        val st = stateFlow.value
        if (!st.filePermissionGranted) {
            showBanner(errorText(FileManagerErrorCode.PERMISSION_DISABLED), isError = true)
            return
        }
        val selected = st.localPane.selectedPaths.toList()
        if (selected.isEmpty()) return
        val destDir = resolveUploadDestDir(st)
        if (destDir.isEmpty()) {
            showBanner(errorText(FileManagerErrorCode.SELECT_REMOTE_FOLDER_FIRST), isError = true)
            return
        }
        if (!isFilesOpen()) {
            showBanner(errorText(FileManagerErrorCode.FILES_CHANNEL_NOT_READY), isError = true)
            return
        }
        val tid = Wire.newId()
        val firstLabel = File(selected.first()).name
        val title = if (selected.size == 1) firstLabel else "$firstLabel (+${selected.size - 1})"
        enqueueTask(
            TransferTask(
                id = tid,
                direction = TransferDirection.UPLOAD,
                title = title,
                fileCount = selected.size,
                status = TransferStatus.QUEUED,
                detail = destDir,
            ),
        )
        stateFlow.update { it.copy(localPane = it.localPane.copy(selectedPaths = emptySet())) }
        val payload = UploadPayload.LocalPaths(selected)
        val spec = ResumableUploadSpec(destDir = destDir, payload = payload)
        resumableUploads[tid] = spec
        uploadRunner.enqueue(UploadJobRequest(tid, spec.runGen.get(), destDir, payload))
    }

    fun uploadExternalFiles(sources: List<ExternalUploadSource>) {
        if (sources.isEmpty()) return
        val st = stateFlow.value
        if (!st.filePermissionGranted) {
            showBanner(errorText(FileManagerErrorCode.PERMISSION_DISABLED), isError = true)
            return
        }
        if (sources.size > FileTransferWire.MAX_FOLDER_TRANSFER_FILES) {
            showBanner(errorText(FileManagerErrorCode.BATCH_TOO_MANY_FILES), isError = true)
            return
        }
        for (src in sources) {
            if (src.size > FileTransferWire.MAX_FILE_SIZE) {
                showBanner(errorText(FileManagerErrorCode.FILE_TOO_LARGE, src.name), isError = true)
                return
            }
        }
        val total = sources.sumOf { it.size.coerceAtLeast(0L) }
        if (total > FileTransferWire.MAX_FOLDER_TRANSFER_BYTES) {
            showBanner(errorText(FileManagerErrorCode.BATCH_TOO_LARGE), isError = true)
            return
        }
        val destDir = resolveUploadDestDir(st)
        if (destDir.isEmpty()) {
            showBanner(errorText(FileManagerErrorCode.SELECT_REMOTE_FOLDER_FIRST), isError = true)
            return
        }
        if (!isFilesOpen()) {
            showBanner(errorText(FileManagerErrorCode.FILES_CHANNEL_NOT_READY), isError = true)
            return
        }
        val tid = Wire.newId()
        val firstLabel = sources.first().name
        val title = if (sources.size == 1) firstLabel else "$firstLabel (+${sources.size - 1})"
        enqueueTask(
            TransferTask(
                id = tid,
                direction = TransferDirection.UPLOAD,
                title = title,
                fileCount = sources.size,
                totalBytes = total,
                status = TransferStatus.QUEUED,
                detail = destDir,
            ),
        )
        val payload = UploadPayload.ExternalSources(sources)
        val spec = ResumableUploadSpec(destDir = destDir, payload = payload)
        resumableUploads[tid] = spec
        uploadRunner.enqueue(UploadJobRequest(tid, spec.runGen.get(), destDir, payload))
    }

    fun downloadSelectedRemoteToLocal() {
        val st = stateFlow.value
        if (!st.filePermissionGranted) {
            showBanner(errorText(FileManagerErrorCode.PERMISSION_DISABLED), isError = true)
            return
        }
        val selected = st.remotePane.selectedPaths.toList()
        if (selected.isEmpty()) return
        if (!isFsOpen() || !isFilesOpen()) {
            showBanner(errorText(FileManagerErrorCode.FILES_CHANNEL_NOT_READY), isError = true)
            return
        }
        val targetLocalDir = resolveDownloadLocalDir(st)
        if (!targetLocalDir.exists()) targetLocalDir.mkdirs()

        val tid = Wire.newId()
        val firstName = st.remotePane.entries.firstOrNull { it.path == selected.first() }?.name
            ?: selected.first().substringAfterLast('/').substringAfterLast('\\')
        val title = if (selected.size == 1) firstName else "$firstName (+${selected.size - 1})"
        approvedDownloads[tid] = DownloadTracking(approvedLocalDir = targetLocalDir)
        resumableDownloads[tid] = ResumableDownloadSpec(remotePaths = selected, localDir = targetLocalDir)
        enqueueTask(
            TransferTask(
                id = tid,
                direction = TransferDirection.DOWNLOAD,
                title = title,
                fileCount = selected.size,
                status = TransferStatus.ACTIVE,
                detail = targetLocalDir.absolutePath,
            ),
        )
        stateFlow.update { it.copy(remotePane = it.remotePane.copy(selectedPaths = emptySet())) }
        val sent = sendFs(
            FsMessage(
                type = FileTransferWire.FS_MSG_DOWNLOAD,
                requestId = Wire.newId(),
                transferId = tid,
                paths = selected,
            ),
        )
        if (!sent) {
            approvedDownloads.remove(tid)
            updateTask(tid) {
                it.copy(
                    status = TransferStatus.FAILED,
                    error = errorText(FileManagerErrorCode.FS_CHANNEL_NOT_READY),
                    resumable = true,
                )
            }
        }
    }

    fun resumeTransfer(transferId: String): Boolean {
        val st = stateFlow.value
        if (!st.filePermissionGranted) {
            showBanner(errorText(FileManagerErrorCode.PERMISSION_DISABLED), isError = true)
            return false
        }
        if (!isFilesOpen()) {
            showBanner(errorText(FileManagerErrorCode.FILES_CHANNEL_NOT_READY), isError = true)
            return false
        }
        val task = st.transfers.firstOrNull { it.id == transferId } ?: return false
        if (!task.canResume) return false

        canceledTransfers.remove(transferId)
        disconnectInterruptedTransfers.remove(transferId)

        if (task.direction == TransferDirection.UPLOAD) {
            val spec = resumableUploads[transferId] ?: return false
            val nextGen = spec.runGen.incrementAndGet()
            updateTask(transferId) {
                it.copy(
                    status = TransferStatus.QUEUED,
                    error = null,
                    resumable = false,
                )
            }
            uploadRunner.enqueue(UploadJobRequest(transferId, nextGen, spec.destDir, spec.payload))
            return true
        }

        if (!isFsOpen()) {
            showBanner(errorText(FileManagerErrorCode.FS_CHANNEL_NOT_READY), isError = true)
            return false
        }
        val spec = resumableDownloads[transferId] ?: return false
        if (!spec.localDir.exists()) spec.localDir.mkdirs()
        val skipPaths = spec.completedRelPaths.sorted().takeIf { it.isNotEmpty() }
        approvedDownloads[transferId] = DownloadTracking(
            approvedLocalDir = spec.localDir,
            resumeBaseFiles = spec.completedFiles,
            completedFiles = spec.completedFiles,
            resumeBaseBytes = spec.completedBytes,
            completedBytes = spec.completedBytes,
        )
        updateTask(transferId) {
            it.copy(
                status = TransferStatus.ACTIVE,
                error = null,
                resumable = false,
            )
        }
        val sent = sendFs(
            FsMessage(
                type = FileTransferWire.FS_MSG_DOWNLOAD,
                requestId = Wire.newId(),
                transferId = transferId,
                paths = spec.remotePaths,
                skipRelPaths = skipPaths,
            ),
        )
        if (!sent) {
            approvedDownloads.remove(transferId)
            updateTask(transferId) {
                it.copy(
                    status = TransferStatus.FAILED,
                    error = errorText(FileManagerErrorCode.FS_CHANNEL_NOT_READY),
                    resumable = true,
                )
            }
            return false
        }
        return true
    }

    fun resumeAllTransfers(): Int {
        val ids = stateFlow.value.transfers.filter { it.canResume }.map { it.id }
        var resumed = 0
        for (id in ids) {
            if (resumeTransfer(id)) resumed++
        }
        return resumed
    }

    fun cancelTransfer(transferId: String) {
        val task = stateFlow.value.transfers.firstOrNull { it.id == transferId } ?: return
        if (task.isTerminal) return
        canceledTransfers.add(transferId)
        disconnectInterruptedTransfers.remove(transferId)
        resumableUploads[transferId]?.runGen?.incrementAndGet()
        resumableUploads.remove(transferId)
        resumableDownloads.remove(transferId)
        if (task.direction == TransferDirection.DOWNLOAD) {
            approvedDownloads.remove(transferId)
            enqueueReceiverCancel(transferId)
            sendFs(FsMessage(type = FileTransferWire.FS_MSG_CANCEL_TRANSFER, transferId = transferId))
        } else {
            uploadRunner.cancelIfActive(transferId)
        }
        updateTask(transferId) { it.copy(status = TransferStatus.CANCELED, resumable = false) }
    }

    fun clearCompletedTransfers() {
        val removedIds = stateFlow.value.transfers.filter { it.isTerminal }.map { it.id }
        for (id in removedIds) {
            resumableUploads.remove(id)
            resumableDownloads.remove(id)
            disconnectInterruptedTransfers.remove(id)
        }
        stateFlow.update { st ->
            st.copy(transfers = st.transfers.filterNot { it.isTerminal })
        }
    }

    fun toggleQueueExpanded() {
        stateFlow.update { it.copy(queueExpanded = !it.queueExpanded) }
    }

    fun dismissBanner() {
        stateFlow.update { it.copy(bannerMessage = null, bannerIsError = false) }
    }

    fun close() {
        helloFallbackJob?.cancel()
        uploadRunner.close()
        incomingChannel.close()
        scope.cancel()
        receiver.close()
        approvedDownloads.clear()
        resumableDownloads.clear()
        resumableUploads.clear()
        batchMkdirRequestIds.clear()
        listAssembler.clear()
    }

    // --- Internal Protocol Handlers ---

    private fun handleFsHello(msg: FsMessage) {
        helloFallbackJob?.cancel()
        helloFallbackJob = null
        if (!msg.isOk) {
            val permDenied = msg.errorCode == Wire.ERROR_CODE_FILE_TRANSFER
            val err = if (permDenied) {
                errorText(FileManagerErrorCode.PERMISSION_DISABLED)
            } else {
                msg.error?.takeIf { it.isNotBlank() } ?: errorText(FileManagerErrorCode.PERMISSION_DISABLED)
            }
            stateFlow.update {
                it.copy(
                    filePermissionGranted = if (permDenied) false else it.filePermissionGranted,
                    remotePane = it.remotePane.copy(loading = false, error = err),
                )
            }
            return
        }
        val sep = msg.separator?.takeIf { it.isNotEmpty() } ?: "/"
        val home = msg.homeDir.orEmpty()
        val dl = msg.downloadDir.orEmpty()
        val roots = msg.roots.orEmpty()
        if (msg.type.equals(FileTransferWire.FS_MSG_HELLO, ignoreCase = true)) {
            remoteCapabilities = msg.capabilities.orEmpty()
                .map { it.trim().lowercase(Locale.US) }
                .filter { it.isNotEmpty() }
                .toSet()
        }
        stateFlow.update { st ->
            st.copy(
                filePermissionGranted = true,
                remotePlatform = msg.platform.orEmpty(),
                remoteDeviceName = msg.deviceName.orEmpty(),
                remoteSeparator = sep,
                remoteHomeDir = home,
                remoteDownloadDir = dl,
                remotePane = st.remotePane.copy(roots = roots, error = null),
            )
        }
        if (!remoteInitialListed) {
            remoteInitialListed = true
            val startPath = initialTrimmedCwd.ifBlank { home.ifBlank { dl } }
            navigateRemote(startPath)
        }
    }

    private fun handleFsList(msg: FsMessage) {
        val reqId = msg.requestId.orEmpty()
        if (latestRemoteListRequestId.isNotEmpty() && reqId.isNotEmpty() && reqId != latestRemoteListRequestId) {
            return
        }
        if (!msg.isOk) {
            val err = if (msg.errorCode == Wire.ERROR_CODE_FILE_TRANSFER) {
                errorText(FileManagerErrorCode.PERMISSION_DISABLED)
            } else {
                msg.error?.takeIf { it.isNotBlank() } ?: errorText(FileManagerErrorCode.REMOTE_LIST_FAILED)
            }
            stateFlow.update {
                it.copy(
                    remotePane = it.remotePane.copy(
                        loading = false,
                        error = err,
                    ),
                )
            }
            return
        }
        val merged = listAssembler.add(msg) ?: return
        val resolved = msg.path.orEmpty()
        val parent = msg.parent.orEmpty()
        val sep = stateFlow.value.remoteSeparator
        stateFlow.update { st ->
            st.copy(
                remotePane = st.remotePane.copy(
                    currentPath = resolved,
                    parentPath = parent,
                    breadcrumbs = FileTransferPaths.buildBreadcrumbs(resolved, sep),
                    entries = merged,
                    selectedPaths = emptySet(),
                    loading = false,
                    error = null,
                ),
            )
        }
    }

    private fun handleFsMutationResponse(msg: FsMessage, refreshRemote: Boolean) {
        val reqId = msg.requestId?.trim().orEmpty()
        val isInternalBatchMkdir = msg.type.equals(FileTransferWire.FS_MSG_MKDIR, ignoreCase = true) &&
            reqId.isNotEmpty() &&
            batchMkdirRequestIds.remove(reqId)
        if (!msg.isOk) {
            val rawErr = msg.error.orEmpty()
            val isExpectedExists = isInternalBatchMkdir && (
                rawErr.contains("already exists", ignoreCase = true) ||
                    rawErr.contains("file exists", ignoreCase = true) ||
                    msg.errorCode.equals("already_exists", ignoreCase = true)
                )
            if (isExpectedExists) return
            val err = if (msg.errorCode == Wire.ERROR_CODE_FILE_TRANSFER) {
                errorText(FileManagerErrorCode.PERMISSION_DISABLED)
            } else {
                rawErr.takeIf { it.isNotBlank() } ?: errorText(FileManagerErrorCode.REMOTE_OP_FAILED)
            }
            showBanner(err, isError = true)
            return
        }
        if (refreshRemote && !isInternalBatchMkdir) {
            refreshRemoteIfReady()
        }
    }

    private fun handleFsDownloadAck(msg: FsMessage) {
        val tid = msg.transferId?.trim().orEmpty().ifEmpty { msg.requestId.orEmpty() }
        if (tid.isEmpty()) return
        if (canceledTransfers.contains(tid)) {
            approvedDownloads.remove(tid)
            return
        }
        val tracking = approvedDownloads[tid]
        val hasActiveTask = stateFlow.value.transfers.any { it.id == tid && !it.isTerminal }
        if (!msg.isOk) {
            if (tracking == null && !hasActiveTask) return
            val errCode = msg.errorCode?.trim()?.lowercase(Locale.US).orEmpty()
            val err = when (errCode) {
                Wire.ERROR_CODE_FILE_TRANSFER -> errorText(FileManagerErrorCode.PERMISSION_DISABLED)
                "resume_conflict" -> errorText(FileManagerErrorCode.RESUME_CONFLICT)
                "insufficient_disk_space" -> errorText(FileManagerErrorCode.INSUFFICIENT_DISK_SPACE)
                else -> msg.error?.takeIf { it.isNotBlank() } ?: errorText(FileManagerErrorCode.REMOTE_DOWNLOAD_FAILED)
            }
            if (errCode in RECOVERABLE_DOWNLOAD_ERROR_CODES) {
                failResumableDownloadTransfer(tid, err, notifyRemoteCancel = false)
            } else {
                failDownloadTransfer(tid, err, notifyRemoteCancel = false)
            }
            return
        }
        if (tracking == null) return
        val emptyDirs = msg.emptyDirs.orEmpty()
        if (emptyDirs.isNotEmpty()) {
            localFs.createEmptySubDirs(tracking.approvedLocalDir, emptyDirs).onFailure { err ->
                val errMsg = localizeThrowable(err, FileManagerErrorCode.CREATE_FOLDER_FAILED)
                failDownloadTransfer(tid, errMsg, notifyRemoteCancel = true)
                return
            }
        }
        val count = (msg.fileCount ?: 0).coerceAtLeast(0)
        val total = (msg.totalBytes ?: 0L).coerceAtLeast(0L)
        var alreadyDone = false
        var expectedFiles = 0
        var doneFiles = 0
        var doneBytes = 0L
        var totalExpectedBytes = 0L
        synchronized(lock) {
            tracking.ackReceived = true
            tracking.expectedFiles = tracking.resumeBaseFiles + count
            tracking.totalBytes = maxOf(tracking.totalBytes, tracking.resumeBaseBytes + total)
            expectedFiles = tracking.expectedFiles
            doneFiles = tracking.completedFiles
            doneBytes = tracking.completedBytes
            totalExpectedBytes = tracking.totalBytes
            alreadyDone = doneFiles >= expectedFiles
        }
        if (alreadyDone) {
            approvedDownloads.remove(tid)
            resumableDownloads.remove(tid)
            lastProgressEmitMs.remove(tid)
            updateTask(tid) {
                it.copy(
                    fileCount = expectedFiles,
                    completedFiles = doneFiles,
                    bytesTransferred = maxOf(doneBytes, totalExpectedBytes),
                    totalBytes = maxOf(totalExpectedBytes, doneBytes),
                    status = TransferStatus.COMPLETED,
                    resumable = false,
                )
            }
            refreshLocal()
        } else {
            updateTask(tid) {
                it.copy(
                    fileCount = expectedFiles,
                    completedFiles = doneFiles,
                    totalBytes = maxOf(totalExpectedBytes, it.totalBytes),
                    status = TransferStatus.ACTIVE,
                )
            }
        }
    }

    private fun handleReceiveEvent(event: FileReceiveEvent) {
        val tid = event.manifest.transferId?.trim().orEmpty().ifEmpty { event.manifest.id }
        if (canceledTransfers.contains(tid)) {
            return
        }
        val existingTask = stateFlow.value.transfers.firstOrNull { it.id == tid }
        if (existingTask == null) {
            enqueueTask(
                TransferTask(
                    id = tid,
                    direction = TransferDirection.DOWNLOAD,
                    title = event.manifest.name,
                    fileCount = 1,
                    totalBytes = event.total,
                    status = TransferStatus.ACTIVE,
                    detail = localFs.defaultDownloadDir().absolutePath,
                ),
            )
            approvedDownloads.putIfAbsent(
                tid,
                DownloadTracking(
                    approvedLocalDir = localFs.defaultDownloadDir(),
                    ackReceived = true,
                    expectedFiles = 1,
                    totalBytes = event.total,
                ),
            )
        }
        val tracking = approvedDownloads[tid]
        when (event.type) {
            "start" -> {
                val bytesNow = if (tracking != null) {
                    synchronized(lock) {
                        tracking.activeFileBytes = event.received
                        if (tracking.ackReceived && tracking.expectedFiles == 0) tracking.expectedFiles = 1
                        if (tracking.totalBytes == 0L) tracking.totalBytes = event.total
                        tracking.completedBytes + tracking.activeFileBytes
                    }
                } else {
                    event.received
                }
                updateTask(tid) {
                    it.copy(
                        status = TransferStatus.ACTIVE,
                        bytesTransferred = maxOf(it.bytesTransferred, bytesNow),
                        totalBytes = if (it.totalBytes > 0L) it.totalBytes else event.total,
                    )
                }
            }
            "progress" -> {
                val bytesNow = if (tracking != null) {
                    synchronized(lock) {
                        tracking.activeFileBytes = event.received
                        tracking.completedBytes + tracking.activeFileBytes
                    }
                } else {
                    event.received
                }
                if (shouldEmitProgress(tid, bytesNow, tracking?.totalBytes ?: event.total)) {
                    updateTask(tid) { it.copy(bytesTransferred = bytesNow, status = TransferStatus.ACTIVE) }
                }
            }
            "complete" -> {
                var allDone = true
                var doneFiles = 1
                var expectedFiles = 1
                var doneBytes = event.received
                if (tracking != null) {
                    synchronized(lock) {
                        tracking.completedFiles += 1
                        tracking.completedBytes += event.received
                        tracking.activeFileBytes = 0L
                        doneFiles = tracking.completedFiles
                        expectedFiles = tracking.expectedFiles.coerceAtLeast(doneFiles)
                        doneBytes = tracking.completedBytes
                        allDone = tracking.ackReceived && tracking.completedFiles >= tracking.expectedFiles
                    }
                }
                resumableDownloads[tid]?.let { spec ->
                    val completedRel = event.manifest.relPath?.trim().orEmpty().ifEmpty { event.manifest.name.trim() }
                    if (completedRel.isNotEmpty()) {
                        spec.completedRelPaths.add(completedRel)
                    }
                    spec.completedFiles = doneFiles
                    spec.completedBytes = doneBytes
                }
                if (allDone) {
                    approvedDownloads.remove(tid)
                    resumableDownloads.remove(tid)
                    lastProgressEmitMs.remove(tid)
                }
                updateTask(tid) {
                    it.copy(
                        fileCount = expectedFiles,
                        completedFiles = doneFiles,
                        bytesTransferred = doneBytes,
                        totalBytes = maxOf(it.totalBytes, doneBytes),
                        status = if (allDone) TransferStatus.COMPLETED else TransferStatus.ACTIVE,
                        resumable = false,
                        detail = if (allDone && expectedFiles == 1 && event.path.isNotBlank()) event.path else it.detail,
                    )
                }
                if (allDone) {
                    refreshLocal()
                }
            }
            "cancel" -> {
                approvedDownloads.remove(tid)
                lastProgressEmitMs.remove(tid)
                val isDisconnect = event.cancelReason == FileTransferWire.CANCEL_REASON_DISCONNECT || !isFilesOpen()
                if (isDisconnect) {
                    updateTask(tid) { task ->
                        if (task.isTerminal) task else task.copy(
                            status = TransferStatus.FAILED,
                            error = errorText(FileManagerErrorCode.FILES_CHANNEL_NOT_READY),
                            resumable = isTaskResumable(tid),
                        )
                    }
                } else {
                    resumableDownloads.remove(tid)
                    updateTask(tid) { it.copy(status = TransferStatus.CANCELED, resumable = false) }
                }
            }
        }
    }

    private fun handleFsResumeQuery(msg: FsMessage) {
        val reqId = msg.requestId?.trim().orEmpty()
        val tid = msg.transferId?.trim().orEmpty()
        // Security boundary: NEVER trust remote msg.destDir; resolve strictly from approvedDownloads[tid].
        val approvedDir = approvedDownloads[tid]?.approvedLocalDir
        if (tid.isEmpty() || approvedDir == null) {
            sendFs(
                FsMessage(
                    type = FileTransferWire.FS_MSG_RESUME_ACK,
                    requestId = reqId,
                    transferId = tid,
                    ok = false,
                    error = "download transfer is not authorized",
                ),
            )
            return
        }
        receiver.sweepStaleResumes(dir = approvedDir)
        val probed = receiver.probeResume(
            approvedRoot = approvedDir,
            relPath = msg.relPath,
            name = msg.name.orEmpty(),
            size = msg.fileSize ?: -1L,
            fingerprint = msg.fingerprint.orEmpty(),
        )
        probed.fold(
            onSuccess = { res ->
                sendFs(
                    FsMessage(
                        type = FileTransferWire.FS_MSG_RESUME_ACK,
                        requestId = reqId,
                        transferId = tid,
                        ok = true,
                        resumeKey = res.resumeKey,
                        resumeOffset = res.resumeOffset,
                        tailSha256 = res.tailSha256.takeIf { it.isNotEmpty() },
                    ),
                )
            },
            onFailure = { err ->
                val isConflict = (err as? FileManagerException)?.code == FileManagerErrorCode.RESUME_CONFLICT
                sendFs(
                    FsMessage(
                        type = FileTransferWire.FS_MSG_RESUME_ACK,
                        requestId = reqId,
                        transferId = tid,
                        ok = false,
                        error = err.message ?: "resume probe failed",
                        errorCode = if (isConflict) "resume_conflict" else null,
                    ),
                )
            },
        )
    }

    private fun handleFsResumeAck(msg: FsMessage) {
        uploadRunner.deliverResumeAck(msg)
    }

    private fun peerSupports(cap: String): Boolean =
        FileTransferResume.hasCapability(remoteCapabilities, cap)

    private fun isTaskResumable(transferId: String): Boolean =
        resumableUploads.containsKey(transferId) || resumableDownloads.containsKey(transferId)

    private fun failResumableDownloadTransfer(tid: String, errText: String, notifyRemoteCancel: Boolean) {
        val existing = stateFlow.value.transfers.firstOrNull { it.id == tid }
        if (existing != null && existing.isTerminal) {
            return
        }
        approvedDownloads.remove(tid)
        lastProgressEmitMs.remove(tid)
        receiver.flushPreserveByTransferId(tid)
        if (notifyRemoteCancel && isFsOpen()) {
            sendFs(FsMessage(type = FileTransferWire.FS_MSG_CANCEL_TRANSFER, transferId = tid))
        }
        updateTask(tid) { task ->
            if (task.isTerminal) task else task.copy(
                status = TransferStatus.FAILED,
                error = errText,
                resumable = isTaskResumable(tid),
            )
        }
        showBanner(errText, isError = true)
    }

    private fun failDownloadTransfer(tid: String, errText: String, notifyRemoteCancel: Boolean) {
        canceledTransfers.add(tid)
        approvedDownloads.remove(tid)
        resumableDownloads.remove(tid)
        lastProgressEmitMs.remove(tid)
        receiver.cancelByTransferId(tid)
        if (notifyRemoteCancel && isFsOpen()) {
            sendFs(FsMessage(type = FileTransferWire.FS_MSG_CANCEL_TRANSFER, transferId = tid))
        }
        updateTask(tid) { task ->
            if (task.isTerminal) task else task.copy(status = TransferStatus.FAILED, error = errText, resumable = false)
        }
        showBanner(errText, isError = true)
    }

    private fun errorText(code: FileManagerErrorCode, arg: String? = null): String =
        resolveErrorText(code, arg)

    private fun localizeThrowable(err: Throwable, fallback: FileManagerErrorCode): String {
        val (code, arg) = classifyFileManagerError(err, fallback)
        return resolveErrorText(code, arg)
    }

    private fun resolveUploadDestDir(st: FileManagerUiState): String {
        return st.remotePane.currentPath.trim()
            .ifEmpty { st.remoteDownloadDir.trim() }
            .ifEmpty { st.remoteHomeDir.trim() }
    }

    private fun resolveDownloadLocalDir(st: FileManagerUiState): File {
        val cur = st.localPane.currentPath.trim()
        if (cur.isNotEmpty()) {
            val f = File(cur)
            if (f.isDirectory && f.canWrite()) return f
        }
        return localFs.defaultDownloadDir()
    }

    private fun enqueueReceiverCancel(transferId: String) {
        if (syncIncomingForTest) {
            receiver.cancelByTransferId(transferId)
        } else {
            incomingChannel.trySend(IncomingFrame.CancelTransfer(transferId))
        }
    }

    private fun enqueueReceiverFlushPreserve(transferId: String) {
        if (syncIncomingForTest) {
            receiver.flushPreserveByTransferId(transferId)
        } else {
            incomingChannel.trySend(IncomingFrame.FlushPreserveTransfer(transferId))
        }
    }

    private fun enqueueReceiverCancelAll() {
        if (syncIncomingForTest) {
            receiver.cancelAllActive()
        } else {
            incomingChannel.trySend(IncomingFrame.CancelAllActive)
        }
    }

    private fun refreshRemoteIfReady() {
        if (isFsOpen() && stateFlow.value.filePermissionGranted) {
            navigateRemote(stateFlow.value.remotePane.currentPath)
        }
    }

    private fun sendFs(msg: FsMessage): Boolean {
        if (isClosed() || !isFsOpen()) return false
        return sendFsRaw(msg.encode())
    }

    private fun enqueueTask(task: TransferTask) {
        stateFlow.update { st ->
            st.copy(transfers = listOf(task) + st.transfers)
        }
    }

    private fun updateTask(id: String, transform: (TransferTask) -> TransferTask) {
        stateFlow.update { st ->
            st.copy(transfers = st.transfers.map { if (it.id == id) transform(it) else it })
        }
    }

    private fun shouldEmitProgress(id: String, sent: Long, total: Long): Boolean {
        if (total > 0L && sent >= total) return true
        val now = nowMs()
        val prev = lastProgressEmitMs[id] ?: 0L
        if (now - prev >= PROGRESS_THROTTLE_MS) {
            lastProgressEmitMs[id] = now
            return true
        }
        return false
    }

    private fun showBanner(message: String, isError: Boolean) {
        stateFlow.update { it.copy(bannerMessage = message, bannerIsError = isError) }
    }

    private companion object {
        const val PROGRESS_THROTTLE_MS = 80L
        val RECOVERABLE_DOWNLOAD_ERROR_CODES = setOf(
            "too_many_requests",
            "resume_conflict",
            "resume_probe_transient",
            "insufficient_disk_space",
        )
    }
}
