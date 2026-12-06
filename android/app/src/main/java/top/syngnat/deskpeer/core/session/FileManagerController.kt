package top.syngnat.deskpeer.core.session

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import top.syngnat.deskpeer.core.model.ControlMessage
import top.syngnat.deskpeer.core.model.FileCancel
import top.syngnat.deskpeer.core.model.FileComplete
import top.syngnat.deskpeer.core.model.FileManifest
import top.syngnat.deskpeer.core.model.FileTransferCodec
import top.syngnat.deskpeer.core.model.FileTransferPaths
import top.syngnat.deskpeer.core.model.FileTransferWire
import top.syngnat.deskpeer.core.model.FsBreadcrumb
import top.syngnat.deskpeer.core.model.FsEntry
import top.syngnat.deskpeer.core.model.FsListAssembler
import top.syngnat.deskpeer.core.model.FsMessage
import top.syngnat.deskpeer.core.model.FsRoot
import top.syngnat.deskpeer.core.model.Wire
import java.io.File
import java.security.MessageDigest
import java.time.Instant
import java.util.Locale
import java.util.concurrent.ConcurrentHashMap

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
) {
    val isTerminal: Boolean
        get() = status == TransferStatus.COMPLETED || status == TransferStatus.CANCELED || status == TransferStatus.FAILED

    val isActiveOrQueued: Boolean
        get() = status == TransferStatus.QUEUED || status == TransferStatus.ACTIVE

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
    private val resolveErrorText: (FileManagerErrorCode, String?) -> String = { code, arg -> code.defaultEnglishMessage(arg) },
    private val syncIncomingForTest: Boolean = false,
) {
    private sealed interface IncomingFrame {
        data class Fs(val bytes: ByteArray) : IncomingFrame
        data class Files(val bytes: ByteArray) : IncomingFrame
        data class CancelTransfer(val transferId: String) : IncomingFrame
        data object CancelAllActive : IncomingFrame
        data class Barrier(val done: CompletableDeferred<Unit>) : IncomingFrame
    }

    private sealed interface UploadPayload {
        data class LocalPaths(val paths: List<String>) : UploadPayload
        data class ExternalSources(val sources: List<ExternalUploadSource>) : UploadPayload
    }

    private data class UploadJobRequest(
        val transferId: String,
        val destDir: String,
        val payload: UploadPayload,
    )

    private data class DownloadTracking(
        val approvedLocalDir: File,
        var ackReceived: Boolean = false,
        var expectedFiles: Int = 0,
        var completedFiles: Int = 0,
        var completedBytes: Long = 0L,
        var activeFileBytes: Long = 0L,
        var totalBytes: Long = 0L,
    )

    private val scope = CoroutineScope(SupervisorJob() + ioDispatcher)
    private val lock = Any()
    private val listAssembler = FsListAssembler()
    private val incomingChannel = Channel<IncomingFrame>(Channel.UNLIMITED)
    private val uploadChannel = Channel<UploadJobRequest>(Channel.UNLIMITED)
    private val approvedDownloads = ConcurrentHashMap<String, DownloadTracking>()
    private val canceledTransfers = ConcurrentHashMap.newKeySet<String>()
    private val batchMkdirRequestIds = ConcurrentHashMap.newKeySet<String>()
    private val lastProgressEmitMs = ConcurrentHashMap<String, Long>()

    @Volatile
    private var latestRemoteListRequestId: String = ""
    @Volatile
    private var remoteInitialListed = false
    @Volatile
    private var activeUploadTransferId: String? = null
    @Volatile
    private var activeUploadJob: Job? = null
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
    )

    private val stateFlow = MutableStateFlow(
        FileManagerUiState(filePermissionGranted = initialFilesPermission),
    )
    val state: StateFlow<FileManagerUiState> = stateFlow

    init {
        loadLocalInitial()
        if (!syncIncomingForTest) {
            startIncomingWorker()
        }
        startUploadWorker()
    }

    fun onPermissionsChanged(filesAllowed: Boolean) {
        val prev = stateFlow.value
        val wasGranted = prev.filePermissionGranted
        if (!filesAllowed) {
            val disabledMsg = errorText(FileManagerErrorCode.PERMISSION_DISABLED)
            val activeIds = prev.transfers.filter { it.isActiveOrQueued }
            for (task in activeIds) {
                canceledTransfers.add(task.id)
                if (task.direction == TransferDirection.DOWNLOAD) {
                    approvedDownloads.remove(task.id)
                    lastProgressEmitMs.remove(task.id)
                    if (isFsOpen()) {
                        sendFs(FsMessage(type = FileTransferWire.FS_MSG_CANCEL_TRANSFER, transferId = task.id))
                    }
                }
            }
            approvedDownloads.clear()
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
                            task.copy(status = TransferStatus.CANCELED, error = disabledMsg)
                        } else {
                            task
                        }
                    },
                )
            }
            activeUploadJob?.cancel()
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
        helloFallbackJob?.cancel()
        helloFallbackJob = scope.launch {
            delay(450L)
            if (!isClosed() && isFsOpen() && stateFlow.value.filePermissionGranted && stateFlow.value.remotePane.roots.isEmpty()) {
                sendFs(FsMessage(type = FileTransferWire.FS_MSG_HELLO, requestId = Wire.newId()))
            }
        }
    }

    fun onFsChannelClosed() {
        helloFallbackJob?.cancel()
        helloFallbackJob = null
        listAssembler.clear()
        batchMkdirRequestIds.clear()
        stateFlow.update { it.copy(fsReady = false) }
    }

    fun onFilesChannelOpen() {
        if (isClosed()) return
        stateFlow.update { it.copy(filesReady = true) }
    }

    fun onFilesChannelClosed() {
        val errMsg = errorText(FileManagerErrorCode.FILES_CHANNEL_NOT_READY)
        val pendingTasks = stateFlow.value.transfers.filter { it.isActiveOrQueued }
        for (task in pendingTasks) {
            if (task.direction == TransferDirection.DOWNLOAD) {
                canceledTransfers.add(task.id)
                approvedDownloads.remove(task.id)
                lastProgressEmitMs.remove(task.id)
            }
        }
        approvedDownloads.clear()
        enqueueReceiverCancelAll()
        stateFlow.update { st ->
            st.copy(
                filesReady = false,
                transfers = st.transfers.map { task ->
                    if (task.isActiveOrQueued) {
                        task.copy(status = TransferStatus.FAILED, error = errMsg)
                    } else {
                        task
                    }
                },
                bannerMessage = if (pendingTasks.isNotEmpty()) errMsg else st.bannerMessage,
                bannerIsError = if (pendingTasks.isNotEmpty()) true else st.bannerIsError,
            )
        }
        activeUploadJob?.cancel()
    }

    fun onControlFileTransferError(message: String) {
        if (isClosed()) return
        val errMsg = message.trim().ifEmpty { errorText(FileManagerErrorCode.REMOTE_OP_FAILED) }
        val activeTasks = stateFlow.value.transfers.filter { it.status == TransferStatus.ACTIVE }
        var cancelCurrentUpload = false
        for (task in activeTasks) {
            if (task.direction == TransferDirection.DOWNLOAD) {
                canceledTransfers.add(task.id)
                approvedDownloads.remove(task.id)
                lastProgressEmitMs.remove(task.id)
                enqueueReceiverCancel(task.id)
            } else if (activeUploadTransferId == task.id) {
                cancelCurrentUpload = true
            }
        }
        stateFlow.update { st ->
            st.copy(
                transfers = st.transfers.map { task ->
                    if (task.status == TransferStatus.ACTIVE) {
                        task.copy(status = TransferStatus.FAILED, error = errMsg)
                    } else {
                        task
                    }
                },
                bannerMessage = errMsg,
                bannerIsError = true,
            )
        }
        if (cancelCurrentUpload) {
            activeUploadJob?.cancel()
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
                    IncomingFrame.CancelAllActive -> receiver.cancelAllActive()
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
                failDownloadTransfer(tid, errText, notifyRemoteCancel = true)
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
        scope.launch {
            val roots = localFs.listRoots()
            val shared = localFs.hasSharedStorageAccess()
            val preferred = roots.firstOrNull { it.id == "downloads" }?.path
                ?: roots.firstOrNull { it.id == "deskpeer_downloads" }?.path
                ?: localFs.defaultDownloadDir().absolutePath
            val listed = localFs.listDir(preferred)
            stateFlow.update { st ->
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
        stateFlow.update { it.copy(localPane = it.localPane.copy(loading = true, error = null)) }
        scope.launch {
            val roots = localFs.listRoots()
            val shared = localFs.hasSharedStorageAccess()
            val listed = localFs.listDir(path)
            stateFlow.update { st ->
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
            sendFs(FsMessage(type = FileTransferWire.FS_MSG_HELLO, requestId = Wire.newId()))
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
        uploadChannel.trySend(UploadJobRequest(tid, destDir, UploadPayload.LocalPaths(selected)))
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
        uploadChannel.trySend(UploadJobRequest(tid, destDir, UploadPayload.ExternalSources(sources)))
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
                it.copy(status = TransferStatus.FAILED, error = errorText(FileManagerErrorCode.FS_CHANNEL_NOT_READY))
            }
        }
    }

    fun cancelTransfer(transferId: String) {
        val task = stateFlow.value.transfers.firstOrNull { it.id == transferId } ?: return
        if (task.isTerminal) return
        canceledTransfers.add(transferId)
        if (task.direction == TransferDirection.DOWNLOAD) {
            approvedDownloads.remove(transferId)
            enqueueReceiverCancel(transferId)
            sendFs(FsMessage(type = FileTransferWire.FS_MSG_CANCEL_TRANSFER, transferId = transferId))
        } else if (activeUploadTransferId == transferId) {
            activeUploadJob?.cancel()
        }
        updateTask(transferId) { it.copy(status = TransferStatus.CANCELED) }
    }

    fun clearCompletedTransfers() {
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
        activeUploadJob?.cancel()
        incomingChannel.close()
        uploadChannel.close()
        scope.cancel()
        receiver.close()
        approvedDownloads.clear()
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
            val startPath = home.ifBlank { dl }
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
            val err = if (msg.errorCode == Wire.ERROR_CODE_FILE_TRANSFER) {
                errorText(FileManagerErrorCode.PERMISSION_DISABLED)
            } else {
                msg.error?.takeIf { it.isNotBlank() } ?: errorText(FileManagerErrorCode.REMOTE_DOWNLOAD_FAILED)
            }
            failDownloadTransfer(tid, err, notifyRemoteCancel = false)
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
        var doneFiles = 0
        var doneBytes = 0L
        synchronized(lock) {
            tracking.ackReceived = true
            tracking.expectedFiles = count
            tracking.totalBytes = maxOf(tracking.totalBytes, total)
            doneFiles = tracking.completedFiles
            doneBytes = tracking.completedBytes
            alreadyDone = doneFiles >= count
        }
        if (alreadyDone) {
            approvedDownloads.remove(tid)
            lastProgressEmitMs.remove(tid)
            updateTask(tid) {
                it.copy(
                    fileCount = count,
                    completedFiles = doneFiles,
                    bytesTransferred = maxOf(doneBytes, total),
                    totalBytes = maxOf(total, doneBytes),
                    status = TransferStatus.COMPLETED,
                )
            }
            refreshLocal()
        } else {
            updateTask(tid) {
                it.copy(
                    fileCount = count,
                    completedFiles = doneFiles,
                    totalBytes = maxOf(total, it.totalBytes),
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
                if (tracking != null) {
                    synchronized(lock) {
                        tracking.activeFileBytes = 0L
                        if (tracking.ackReceived && tracking.expectedFiles == 0) tracking.expectedFiles = 1
                        if (tracking.totalBytes == 0L) tracking.totalBytes = event.total
                    }
                }
                updateTask(tid) {
                    it.copy(
                        status = TransferStatus.ACTIVE,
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
                if (allDone) {
                    approvedDownloads.remove(tid)
                    lastProgressEmitMs.remove(tid)
                }
                updateTask(tid) {
                    it.copy(
                        fileCount = expectedFiles,
                        completedFiles = doneFiles,
                        bytesTransferred = doneBytes,
                        totalBytes = maxOf(it.totalBytes, doneBytes),
                        status = if (allDone) TransferStatus.COMPLETED else TransferStatus.ACTIVE,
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
                updateTask(tid) { it.copy(status = TransferStatus.CANCELED) }
            }
        }
    }

    // --- Sequential Upload Worker ---

    private fun startUploadWorker() {
        scope.launch {
            for (req in uploadChannel) {
                if (isClosed()) break
                val existingTask = stateFlow.value.transfers.firstOrNull { it.id == req.transferId }
                if (existingTask == null || existingTask.isTerminal) {
                    continue
                }
                if (canceledTransfers.contains(req.transferId)) {
                    updateTask(req.transferId) { task ->
                        if (task.isTerminal) task else task.copy(status = TransferStatus.CANCELED)
                    }
                    continue
                }
                val job = launch { runUploadJob(req) }
                activeUploadTransferId = req.transferId
                activeUploadJob = job
                job.join()
                activeUploadTransferId = null
                activeUploadJob = null
            }
        }
    }

    private suspend fun runUploadJob(req: UploadJobRequest) {
        val tid = req.transferId
        try {
            if (!stateFlow.value.filePermissionGranted) {
                throw FileManagerException(FileManagerErrorCode.PERMISSION_DISABLED)
            }
            if (!isFilesOpen()) {
                throw FileManagerException(FileManagerErrorCode.FILES_CHANNEL_NOT_READY)
            }
            val (items, totalBytes) = when (val payload = req.payload) {
                is UploadPayload.LocalPaths -> {
                    localFs.collectUploadItems(payload.paths).getOrElse { err ->
                        val msg = localizeThrowable(err, FileManagerErrorCode.UPLOAD_PREPARE_FAILED)
                        updateTask(tid) { it.copy(status = TransferStatus.FAILED, error = msg) }
                        showBanner(msg, isError = true)
                        return
                    }
                }
                is UploadPayload.ExternalSources -> {
                    if (payload.sources.size > FileTransferWire.MAX_FOLDER_TRANSFER_FILES) {
                        throw FileManagerException(FileManagerErrorCode.BATCH_TOO_MANY_FILES)
                    }
                    val mapped = payload.sources.map { src ->
                        if (src.size > FileTransferWire.MAX_FILE_SIZE) {
                            throw FileManagerException(FileManagerErrorCode.FILE_TOO_LARGE, arg = src.name)
                        }
                        LocalTransferItem(
                            relPath = src.name,
                            size = src.size,
                            isDir = false,
                            openStream = src.openStream,
                        )
                    }
                    val sum = mapped.sumOf { it.size.coerceAtLeast(0L) }
                    if (sum > FileTransferWire.MAX_FOLDER_TRANSFER_BYTES) {
                        throw FileManagerException(FileManagerErrorCode.BATCH_TOO_LARGE)
                    }
                    mapped to sum
                }
            }
            val fileItems = items.filterNot { it.isDir }
            val emptyDirItems = items.filter { it.isDir }
            var dynamicBatchTotal = totalBytes
            updateTask(tid) {
                it.copy(
                    fileCount = fileItems.size,
                    completedFiles = 0,
                    bytesTransferred = 0L,
                    totalBytes = dynamicBatchTotal,
                    status = TransferStatus.ACTIVE,
                )
            }

            // Create empty folders remotely if present (deduplicated parent-before-child).
            if (emptyDirItems.isNotEmpty()) {
                val sep = stateFlow.value.remoteSeparator.ifEmpty { "/" }
                createRemoteRelativeDirsBatch(tid, req.destDir, emptyDirItems.map { it.relPath }, sep)
            }

            var completedBytes = 0L
            var completedFiles = 0
            for (item in fileItems) {
                checkUploadNotCanceled(tid)
                val sentSize = sendSingleUploadItem(
                    transferId = tid,
                    destDir = req.destDir,
                    item = item,
                    baseBytesCompleted = completedBytes,
                    resolveBatchTotalAfterHash = { exactSize ->
                        val prevKnown = item.size.coerceAtLeast(0L)
                        dynamicBatchTotal = maxOf(
                            (dynamicBatchTotal - prevKnown + exactSize).coerceAtLeast(0L),
                            completedBytes + exactSize,
                        )
                        if (dynamicBatchTotal > FileTransferWire.MAX_FOLDER_TRANSFER_BYTES) {
                            throw FileManagerException(FileManagerErrorCode.BATCH_TOO_LARGE)
                        }
                        updateTask(tid) { task ->
                            task.copy(totalBytes = maxOf(task.totalBytes, dynamicBatchTotal))
                        }
                        dynamicBatchTotal
                    },
                )
                completedBytes += sentSize
                completedFiles += 1
                updateTask(tid) {
                    it.copy(
                        completedFiles = completedFiles,
                        bytesTransferred = completedBytes,
                        totalBytes = maxOf(it.totalBytes, dynamicBatchTotal, completedBytes),
                    )
                }
            }

            lastProgressEmitMs.remove(tid)
            updateTask(tid) {
                it.copy(
                    completedFiles = completedFiles,
                    bytesTransferred = completedBytes,
                    totalBytes = maxOf(it.totalBytes, dynamicBatchTotal, completedBytes),
                    status = TransferStatus.COMPLETED,
                )
            }
            refreshRemoteIfReady()
        } catch (_: CancellationException) {
            lastProgressEmitMs.remove(tid)
            updateTask(tid) { task ->
                if (task.isTerminal) task else task.copy(status = TransferStatus.CANCELED)
            }
        } catch (err: Throwable) {
            lastProgressEmitMs.remove(tid)
            val msg = localizeThrowable(err, FileManagerErrorCode.UPLOAD_FAILED)
            updateTask(tid) { task ->
                if (task.isTerminal) task else task.copy(status = TransferStatus.FAILED, error = msg)
            }
            showBanner(msg, isError = true)
        }
    }

    private suspend fun sendSingleUploadItem(
        transferId: String,
        destDir: String,
        item: LocalTransferItem,
        baseBytesCompleted: Long,
        resolveBatchTotalAfterHash: (exactSize: Long) -> Long,
    ): Long {
        val open = item.openStream ?: throw FileManagerException(FileManagerErrorCode.READ_FILE_FAILED, arg = item.relPath)
        val cleanRel = FileTransferPaths.safeRelPath(item.relPath)
        val leafName = cleanRel.substringAfterLast('/')

        // Pass 1: Hash & determine exact byte count
        val digest = MessageDigest.getInstance("SHA-256")
        val hashBuf = ByteArray(FileTransferWire.CHUNK_SIZE)
        var exactSize = 0L
        open().use { input ->
            while (true) {
                checkUploadNotCanceled(transferId)
                val n = input.read(hashBuf)
                if (n < 0) break
                if (n > 0) {
                    digest.update(hashBuf, 0, n)
                    exactSize += n.toLong()
                    if (exactSize > FileTransferWire.MAX_FILE_SIZE) {
                        throw FileManagerException(FileManagerErrorCode.FILE_TOO_LARGE, arg = leafName)
                    }
                }
            }
        }
        val effectiveBatchTotal = resolveBatchTotalAfterHash(exactSize)
        val shaHex = digest.digest().joinToString("") { "%02x".format(it.toInt() and 0xff) }
        val fileId = Wire.newId()
        val manifest = FileManifest(
            id = fileId,
            name = leafName,
            size = exactSize,
            sha256 = shaHex,
            modified = Instant.now().toString(),
            destDir = destDir,
            relPath = cleanRel,
            transferId = transferId,
        )
        var manifestSent = false
        try {
            if (!isFilesOpen() || !sendFilesBinary(FileTransferCodec.encodeManifest(manifest))) {
                throw FileManagerException(FileManagerErrorCode.FILES_CHANNEL_NOT_READY)
            }
            manifestSent = true
            val sendBuf = ByteArray(FileTransferWire.CHUNK_SIZE)
            var offset = 0L
            open().use { input ->
                while (offset < exactSize) {
                    checkUploadNotCanceled(transferId)
                    val remaining = (exactSize - offset).coerceAtMost(sendBuf.size.toLong()).toInt()
                    val n = input.read(sendBuf, 0, remaining)
                    if (n < 0) break
                    if (n > 0) {
                        while (filesBufferedAmount() > FileTransferWire.MAX_BUFFERED_BYTES) {
                            checkUploadNotCanceled(transferId)
                            if (!isFilesOpen()) {
                                throw FileManagerException(FileManagerErrorCode.FILES_CHANNEL_NOT_READY)
                            }
                            delay(10L)
                        }
                        if (!isFilesOpen()) {
                            throw FileManagerException(FileManagerErrorCode.FILES_CHANNEL_NOT_READY)
                        }
                        val chunkFrame = FileTransferCodec.encodeChunk(fileId, offset, sendBuf, n)
                        if (!sendFilesBinary(chunkFrame)) {
                            throw FileManagerException(FileManagerErrorCode.FILES_CHANNEL_NOT_READY)
                        }
                        offset += n.toLong()
                        val overallSent = baseBytesCompleted + offset
                        if (shouldEmitProgress(transferId, overallSent, maxOf(effectiveBatchTotal, overallSent))) {
                            updateTask(transferId) {
                                it.copy(
                                    bytesTransferred = overallSent,
                                    totalBytes = maxOf(it.totalBytes, effectiveBatchTotal, overallSent),
                                )
                            }
                        }
                    }
                }
            }
            if (offset != exactSize) {
                throw FileManagerException(FileManagerErrorCode.FILE_SIZE_CHANGED)
            }
            if (!isFilesOpen() || !sendFilesBinary(FileTransferCodec.encodeComplete(FileComplete(id = fileId)))) {
                throw FileManagerException(FileManagerErrorCode.FILES_CHANNEL_NOT_READY)
            }
            manifestSent = false
            return exactSize
        } catch (err: Throwable) {
            if (manifestSent && isFilesOpen()) {
                runCatching {
                    sendFilesBinary(FileTransferCodec.encodeCancel(FileCancel(id = fileId, reason = err.message ?: "canceled")))
                }
            }
            throw err
        }
    }

    private suspend fun createRemoteRelativeDirsBatch(
        transferId: String,
        destDir: String,
        relPaths: List<String>,
        sep: String,
    ) {
        var base = destDir.trimEnd('/', '\\')
        if (base.isEmpty() && destDir.startsWith("/")) {
            base = "/"
        } else if (base.length == 2 && base[1] == ':') {
            base += sep
        }
        val uniqueByRel = LinkedHashMap<String, Triple<Int, String, String>>()
        for (relPath in relPaths) {
            val parts = relPath.split('/').filter { it.isNotEmpty() }
            var parentRel = ""
            for ((idx, part) in parts.withIndex()) {
                val fullRel = if (parentRel.isEmpty()) part else "$parentRel/$part"
                if (!uniqueByRel.containsKey(fullRel)) {
                    uniqueByRel[fullRel] = Triple(idx + 1, parentRel, part)
                }
                parentRel = fullRel
            }
        }
        val ordered = uniqueByRel.values.sortedBy { it.first }
        for ((_, parentRel, leafName) in ordered) {
            checkUploadNotCanceled(transferId)
            val parentPath = if (parentRel.isEmpty()) {
                base
            } else {
                val relNative = parentRel.replace("/", sep)
                if (base.endsWith(sep)) "$base$relNative" else "$base$sep$relNative"
            }
            val reqId = Wire.newId()
            batchMkdirRequestIds.add(reqId)
            val sent = sendFs(
                FsMessage(
                    type = FileTransferWire.FS_MSG_MKDIR,
                    requestId = reqId,
                    path = parentPath,
                    name = leafName,
                ),
            )
            if (!sent) {
                batchMkdirRequestIds.remove(reqId)
            }
        }
    }

    private fun failDownloadTransfer(tid: String, errText: String, notifyRemoteCancel: Boolean) {
        canceledTransfers.add(tid)
        approvedDownloads.remove(tid)
        lastProgressEmitMs.remove(tid)
        receiver.cancelByTransferId(tid)
        if (notifyRemoteCancel && isFsOpen()) {
            sendFs(FsMessage(type = FileTransferWire.FS_MSG_CANCEL_TRANSFER, transferId = tid))
        }
        updateTask(tid) { task ->
            if (task.isTerminal) task else task.copy(status = TransferStatus.FAILED, error = errText)
        }
        showBanner(errText, isError = true)
    }

    private fun errorText(code: FileManagerErrorCode, arg: String? = null): String =
        resolveErrorText(code, arg)

    private fun localizeThrowable(err: Throwable, fallback: FileManagerErrorCode): String {
        val (code, arg) = classifyFileManagerError(err, fallback)
        return resolveErrorText(code, arg)
    }

    private suspend fun checkUploadNotCanceled(transferId: String) {
        if (isClosed() || canceledTransfers.contains(transferId) || !scope.isActive) {
            throw CancellationException("transfer canceled")
        }
        currentCoroutineContext().ensureActive()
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
    }
}
