package top.syngnat.deskpeer.core.session

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import top.syngnat.deskpeer.core.model.FileCancel
import top.syngnat.deskpeer.core.model.FileComplete
import top.syngnat.deskpeer.core.model.FileManifest
import top.syngnat.deskpeer.core.model.FileTransferCodec
import top.syngnat.deskpeer.core.model.FileTransferPaths
import top.syngnat.deskpeer.core.model.FileTransferWire
import top.syngnat.deskpeer.core.model.FsMessage
import top.syngnat.deskpeer.core.model.Wire
import java.io.File
import java.io.RandomAccessFile
import java.nio.ByteBuffer
import java.security.MessageDigest
import java.time.Instant
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicLong

internal sealed interface UploadPayload {
    data class LocalPaths(val paths: List<String>) : UploadPayload
    data class ExternalSources(val sources: List<ExternalUploadSource>) : UploadPayload
}

internal data class UploadJobRequest(
    val transferId: String,
    val gen: Long,
    val destDir: String,
    val payload: UploadPayload,
)

internal data class ResumableUploadSpec(
    val destDir: String,
    val payload: UploadPayload,
    val completedRelPaths: MutableSet<String> = ConcurrentHashMap.newKeySet(),
    val runGen: AtomicLong = AtomicLong(1L),
)

internal sealed interface ResumeQueryOutcome {
    data class Ok(val probe: ResumeProbeResult) : ResumeQueryOutcome
    data object Conflict : ResumeQueryOutcome
    data class TransientFailure(val reason: String) : ResumeQueryOutcome
}

/**
 * Serializes queued upload jobs, manages `resume_query` / `resume_ack` RPCs,
 * and streams both local filesystem files and seekable Android `content://`
 * Photo Picker / SAF sources with resumable offsets.
 */
internal class FileTransferUploadRunner(
    private val scope: CoroutineScope,
    private val localFs: LocalFsProvider,
    private val isClosed: () -> Boolean,
    private val isFsOpen: () -> Boolean,
    private val isFilesOpen: () -> Boolean,
    private val sendFs: (FsMessage) -> Boolean,
    private val sendFilesBinary: (ByteArray) -> Boolean,
    private val filesBufferedAmount: () -> Long,
    private val peerSupports: (String) -> Boolean,
    private val remoteSeparator: () -> String,
    private val hasFilePermission: () -> Boolean,
    private val taskById: (String) -> TransferTask?,
    private val updateTask: (String, (TransferTask) -> TransferTask) -> Unit,
    private val showBanner: (String, Boolean) -> Unit,
    private val shouldEmitProgress: (String, Long, Long) -> Boolean,
    private val clearProgressThrottle: (String) -> Unit,
    private val refreshRemoteIfReady: () -> Unit,
    private val errorText: (FileManagerErrorCode, String?) -> String,
    private val localizeThrowable: (Throwable, FileManagerErrorCode) -> String,
    private val resumableUploads: ConcurrentHashMap<String, ResumableUploadSpec>,
    private val canceledTransfers: MutableSet<String>,
    private val disconnectInterruptedTransfers: MutableSet<String>,
    private val batchMkdirRequestIds: MutableSet<String>,
) {
    private val uploadChannel = Channel<UploadJobRequest>(Channel.UNLIMITED)
    private val resumeWaiters = ConcurrentHashMap<String, CompletableDeferred<FsMessage>>()

    @Volatile
    private var activeUploadTransferId: String? = null

    @Volatile
    private var activeUploadJob: Job? = null

    fun start() {
        scope.launch {
            for (req in uploadChannel) {
                if (isClosed()) break
                val existingTask = taskById(req.transferId)
                val spec = resumableUploads[req.transferId]
                if (existingTask == null || existingTask.status != TransferStatus.QUEUED) {
                    continue
                }
                if (spec != null && spec.runGen.get() != req.gen) {
                    continue
                }
                if (canceledTransfers.contains(req.transferId)) {
                    updateTask(req.transferId) { task ->
                        if (task.isTerminal) task else task.copy(status = TransferStatus.CANCELED, resumable = false)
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

    fun enqueue(req: UploadJobRequest) {
        uploadChannel.trySend(req)
    }

    fun cancelActive() {
        activeUploadJob?.cancel()
    }

    fun cancelIfActive(transferId: String) {
        if (activeUploadTransferId == transferId) {
            activeUploadJob?.cancel()
        }
    }

    fun deliverResumeAck(msg: FsMessage) {
        val reqId = msg.requestId?.trim().orEmpty()
        if (reqId.isEmpty()) return
        resumeWaiters.remove(reqId)?.complete(msg)
    }

    fun failAllResumeWaiters() {
        val keys = resumeWaiters.keys.toList()
        for (k in keys) {
            resumeWaiters.remove(k)?.cancel()
        }
    }

    fun close() {
        activeUploadJob?.cancel()
        failAllResumeWaiters()
        uploadChannel.close()
    }

    private fun isCurrentGen(transferId: String, gen: Long): Boolean {
        val spec = resumableUploads[transferId] ?: return true
        return spec.runGen.get() == gen
    }

    private fun effectiveFileLimitBytes(): Long =
        if (peerSupports(FileTransferWire.FS_CAP_LARGE_FILES)) {
            FileTransferWire.MAX_FILE_SIZE
        } else {
            FileTransferWire.LEGACY_MAX_FILE_SIZE
        }

    private fun effectiveBatchLimitBytes(): Long =
        if (peerSupports(FileTransferWire.FS_CAP_LARGE_FILES)) {
            FileTransferWire.MAX_FOLDER_TRANSFER_BYTES
        } else {
            FileTransferWire.LEGACY_MAX_FOLDER_TRANSFER_BYTES
        }

    private suspend fun runUploadJob(req: UploadJobRequest) {
        val tid = req.transferId
        try {
            if (!hasFilePermission()) {
                throw FileManagerException(FileManagerErrorCode.PERMISSION_DISABLED)
            }
            if (!isFilesOpen()) {
                throw FileManagerException(FileManagerErrorCode.FILES_CHANNEL_NOT_READY)
            }
            val (items, totalBytes) = when (val payload = req.payload) {
                is UploadPayload.LocalPaths -> {
                    localFs.collectUploadItems(payload.paths).getOrElse { err ->
                        val msg = localizeThrowable(err, FileManagerErrorCode.UPLOAD_PREPARE_FAILED)
                        if (isCurrentGen(tid, req.gen)) {
                            updateTask(tid) { it.copy(status = TransferStatus.FAILED, error = msg, resumable = false) }
                            showBanner(msg, true)
                        }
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
                            openSeekableChannel = src.openSeekableChannel,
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
            val completedRelSet = resumableUploads[tid]?.completedRelPaths
            var preCompletedBytes = 0L
            var preCompletedFiles = 0
            if (completedRelSet != null && completedRelSet.isNotEmpty()) {
                for (item in fileItems) {
                    val rel = runCatching { FileTransferPaths.safeRelPath(item.relPath) }.getOrNull()
                    if (rel != null && completedRelSet.contains(rel)) {
                        preCompletedBytes += item.size.coerceAtLeast(0L)
                        preCompletedFiles += 1
                    }
                }
            }
            if (!isCurrentGen(tid, req.gen)) return
            updateTask(tid) {
                it.copy(
                    fileCount = fileItems.size,
                    completedFiles = preCompletedFiles,
                    bytesTransferred = maxOf(it.bytesTransferred, preCompletedBytes),
                    totalBytes = maxOf(dynamicBatchTotal, it.totalBytes),
                    status = TransferStatus.ACTIVE,
                )
            }

            if (emptyDirItems.isNotEmpty()) {
                val sep = remoteSeparator().ifEmpty { "/" }
                createRemoteRelativeDirsBatch(tid, req.destDir, emptyDirItems.map { it.relPath }, sep)
            }

            var completedBytes = 0L
            var completedFiles = 0
            for (item in fileItems) {
                val cleanRel = FileTransferPaths.safeRelPath(item.relPath)
                if (completedRelSet != null && completedRelSet.contains(cleanRel)) {
                    completedBytes += item.size.coerceAtLeast(0L)
                    completedFiles += 1
                    continue
                }
                checkUploadNotCanceled(tid, req.gen)
                val sentSize = sendSingleUploadItem(
                    transferId = tid,
                    gen = req.gen,
                    destDir = req.destDir,
                    item = item,
                    baseBytesCompleted = completedBytes,
                    resolveBatchTotalAfterHash = { exactSize ->
                        val prevKnown = item.size.coerceAtLeast(0L)
                        dynamicBatchTotal = maxOf(
                            (dynamicBatchTotal - prevKnown + exactSize).coerceAtLeast(0L),
                            completedBytes + exactSize,
                        )
                        val batchLimit = effectiveBatchLimitBytes()
                        if (dynamicBatchTotal > batchLimit) {
                            throw FileManagerException(FileManagerErrorCode.BATCH_TOO_LARGE)
                        }
                        if (isCurrentGen(tid, req.gen)) {
                            updateTask(tid) { task ->
                                task.copy(totalBytes = maxOf(task.totalBytes, dynamicBatchTotal))
                            }
                        }
                        dynamicBatchTotal
                    },
                )
                completedRelSet?.add(cleanRel)
                completedBytes += sentSize
                completedFiles += 1
                if (isCurrentGen(tid, req.gen)) {
                    updateTask(tid) {
                        it.copy(
                            completedFiles = completedFiles,
                            bytesTransferred = completedBytes,
                            totalBytes = maxOf(it.totalBytes, dynamicBatchTotal, completedBytes),
                        )
                    }
                }
            }

            if (!isCurrentGen(tid, req.gen)) return
            clearProgressThrottle(tid)
            resumableUploads.remove(tid)
            disconnectInterruptedTransfers.remove(tid)
            updateTask(tid) {
                it.copy(
                    completedFiles = completedFiles,
                    bytesTransferred = completedBytes,
                    totalBytes = maxOf(it.totalBytes, dynamicBatchTotal, completedBytes),
                    status = TransferStatus.COMPLETED,
                    resumable = false,
                )
            }
            refreshRemoteIfReady()
        } catch (_: CancellationException) {
            clearProgressThrottle(tid)
            if (!isCurrentGen(tid, req.gen)) return
            val interruptedByDisconnect = disconnectInterruptedTransfers.contains(tid)
            updateTask(tid) { task ->
                when {
                    task.isTerminal -> task
                    interruptedByDisconnect -> task.copy(
                        status = TransferStatus.FAILED,
                        error = errorText(FileManagerErrorCode.FILES_CHANNEL_NOT_READY, null),
                        resumable = resumableUploads.containsKey(tid),
                    )
                    else -> task.copy(status = TransferStatus.CANCELED, resumable = false)
                }
            }
        } catch (err: Throwable) {
            clearProgressThrottle(tid)
            if (!isCurrentGen(tid, req.gen)) return
            if (disconnectInterruptedTransfers.contains(tid)) return
            val msg = localizeThrowable(err, FileManagerErrorCode.UPLOAD_FAILED)
            val isResumable = resumableUploads.containsKey(tid) && (
                err !is FileManagerException || err.code in RECOVERABLE_UPLOAD_ERROR_CODES
                )
            updateTask(tid) { task ->
                if (task.isTerminal) task else task.copy(status = TransferStatus.FAILED, error = msg, resumable = isResumable)
            }
            showBanner(msg, true)
        }
    }

    private fun openSeekableSource(localFile: File?, item: LocalTransferItem): CloseableFileChannel? {
        if (localFile != null) {
            val raf = RandomAccessFile(localFile, "r")
            return CloseableFileChannel(raf.channel) {
                runCatching { raf.close() }
            }
        }
        return item.openSeekableChannel?.invoke()
    }

    private suspend fun sendSingleUploadItem(
        transferId: String,
        gen: Long,
        destDir: String,
        item: LocalTransferItem,
        baseBytesCompleted: Long,
        resolveBatchTotalAfterHash: (exactSize: Long) -> Long,
    ): Long {
        val open = item.openStream ?: throw FileManagerException(FileManagerErrorCode.READ_FILE_FAILED, arg = item.relPath)
        val cleanRel = FileTransferPaths.safeRelPath(item.relPath)
        val leafName = cleanRel.substringAfterLast('/')
        val fileLimit = effectiveFileLimitBytes()
        val localFile = item.localPath.takeIf { it.isNotBlank() }?.let { File(it) }?.takeIf { it.isFile }
        val seekable = if (peerSupports(FileTransferWire.FS_CAP_STREAMING_SHA256)) {
            openSeekableSource(localFile, item)
        } else {
            null
        }
        val seekableSize = seekable?.let { runCatching { it.channel.size() }.getOrNull() }?.takeIf { it >= 0L }
        val useStreaming = peerSupports(FileTransferWire.FS_CAP_STREAMING_SHA256) &&
            (localFile != null || seekableSize != null || item.size >= 0L)

        if (useStreaming) {
            try {
                val exactSize = localFile?.length() ?: seekableSize ?: item.size
                if (exactSize < 0L || exactSize > fileLimit) {
                    throw FileManagerException(FileManagerErrorCode.FILE_TOO_LARGE, arg = leafName)
                }
                val effectiveBatchTotal = resolveBatchTotalAfterHash(exactSize)
                var fingerprint = ""
                var resumeKey = ""
                var startOffset = 0L
                if (seekable != null) {
                    fingerprint = FileTransferResume.fastFingerprint(seekable.channel, exactSize)
                    if (exactSize > 0L && peerSupports(FileTransferWire.FS_CAP_RESUME_V1)) {
                        when (val outcome = queryResumeFromAgent(transferId, destDir, cleanRel, leafName, exactSize, fingerprint)) {
                            is ResumeQueryOutcome.Ok -> {
                                val probe = outcome.probe
                                resumeKey = probe.resumeKey
                                if (probe.resumeOffset in 1L until exactSize && probe.tailSha256.isNotEmpty()) {
                                    // Propagate local I/O errors rather than downgrading to offset 0 (O_TRUNC).
                                    val localTail = FileTransferResume.tailSha256(seekable.channel, probe.resumeOffset)
                                    if (localTail.equals(probe.tailSha256, ignoreCase = true)) {
                                        startOffset = probe.resumeOffset
                                    }
                                }
                            }
                            ResumeQueryOutcome.Conflict -> {
                                throw FileManagerException(FileManagerErrorCode.RESUME_CONFLICT)
                            }
                            is ResumeQueryOutcome.TransientFailure -> {
                                throw FileManagerException(
                                    FileManagerErrorCode.UPLOAD_FAILED,
                                    message = outcome.reason,
                                )
                            }
                        }
                    }
                }
                val fileId = Wire.newId()
                val manifest = FileManifest(
                    id = fileId,
                    name = leafName,
                    size = exactSize,
                    sha256 = "",
                    modified = Instant.now().toString(),
                    destDir = destDir,
                    relPath = cleanRel,
                    transferId = transferId,
                    offset = startOffset.takeIf { it > 0L },
                    resumeKey = resumeKey.takeIf { it.isNotEmpty() },
                    fingerprint = fingerprint.takeIf { it.isNotEmpty() },
                )
                var manifestSent = false
                try {
                    if (!isFilesOpen() || !sendFilesBinary(FileTransferCodec.encodeManifest(manifest))) {
                        throw FileManagerException(FileManagerErrorCode.FILES_CHANNEL_NOT_READY)
                    }
                    manifestSent = true
                    if (startOffset > 0L && isCurrentGen(transferId, gen)) {
                        val initialSent = baseBytesCompleted + startOffset
                        updateTask(transferId) {
                            it.copy(
                                bytesTransferred = maxOf(it.bytesTransferred, initialSent),
                                totalBytes = maxOf(it.totalBytes, effectiveBatchTotal, initialSent),
                            )
                        }
                    }
                    val rangeDigest = MessageDigest.getInstance("SHA-256")
                    val sendBuf = ByteArray(FileTransferWire.CHUNK_SIZE)
                    var offset = startOffset
                    if (seekable != null) {
                        val ch = seekable.channel
                        while (offset < exactSize) {
                            checkUploadNotCanceled(transferId, gen)
                            val remaining = (exactSize - offset).coerceAtMost(sendBuf.size.toLong()).toInt()
                            val n = ch.read(ByteBuffer.wrap(sendBuf, 0, remaining), offset)
                            if (n < 0) break
                            if (n > 0) {
                                waitBackpressure(transferId, gen)
                                val chunkFrame = FileTransferCodec.encodeChunk(fileId, offset, sendBuf, n)
                                if (!sendFilesBinary(chunkFrame)) {
                                    throw FileManagerException(FileManagerErrorCode.FILES_CHANNEL_NOT_READY)
                                }
                                rangeDigest.update(sendBuf, 0, n)
                                offset += n.toLong()
                                emitUploadProgress(transferId, gen, baseBytesCompleted + offset, effectiveBatchTotal)
                            }
                        }
                    } else {
                        open().use { input ->
                            while (offset < exactSize) {
                                checkUploadNotCanceled(transferId, gen)
                                val remaining = (exactSize - offset).coerceAtMost(sendBuf.size.toLong()).toInt()
                                val n = input.read(sendBuf, 0, remaining)
                                if (n < 0) break
                                if (n > 0) {
                                    waitBackpressure(transferId, gen)
                                    val chunkFrame = FileTransferCodec.encodeChunk(fileId, offset, sendBuf, n)
                                    if (!sendFilesBinary(chunkFrame)) {
                                        throw FileManagerException(FileManagerErrorCode.FILES_CHANNEL_NOT_READY)
                                    }
                                    rangeDigest.update(sendBuf, 0, n)
                                    offset += n.toLong()
                                    emitUploadProgress(transferId, gen, baseBytesCompleted + offset, effectiveBatchTotal)
                                }
                            }
                        }
                    }
                    if (offset != exactSize) {
                        throw FileManagerException(FileManagerErrorCode.FILE_SIZE_CHANGED)
                    }
                    val digestHex = rangeDigest.digest().joinToString("") { "%02x".format(it.toInt() and 0xff) }
                    val completeFrame = FileTransferCodec.encodeComplete(
                        FileComplete(
                            id = fileId,
                            sha256 = if (startOffset == 0L) digestHex else null,
                            rangeSha256 = if (startOffset > 0L) digestHex else null,
                        ),
                    )
                    if (!isFilesOpen() || !sendFilesBinary(completeFrame)) {
                        throw FileManagerException(FileManagerErrorCode.FILES_CHANNEL_NOT_READY)
                    }
                    manifestSent = false
                    return exactSize
                } catch (err: Throwable) {
                    val isDisconnect = disconnectInterruptedTransfers.contains(transferId) || !isFilesOpen()
                    if (manifestSent && isFilesOpen()) {
                        val reason = if (isDisconnect) {
                            FileTransferWire.CANCEL_REASON_DISCONNECT
                        } else {
                            err.message ?: "canceled"
                        }
                        runCatching {
                            sendFilesBinary(FileTransferCodec.encodeCancel(FileCancel(id = fileId, reason = reason)))
                        }
                    }
                    throw err
                }
            } finally {
                runCatching { seekable?.close() }
            }
        }
        runCatching { seekable?.close() }

        // Legacy 2-pass pre-hash path for older hosts or unknown-size non-seekable SAF streams.
        val digest = MessageDigest.getInstance("SHA-256")
        val hashBuf = ByteArray(FileTransferWire.CHUNK_SIZE)
        var exactSize = 0L
        open().use { input ->
            while (true) {
                checkUploadNotCanceled(transferId, gen)
                val n = input.read(hashBuf)
                if (n < 0) break
                if (n > 0) {
                    digest.update(hashBuf, 0, n)
                    exactSize += n.toLong()
                    if (exactSize > fileLimit) {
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
                    checkUploadNotCanceled(transferId, gen)
                    val remaining = (exactSize - offset).coerceAtMost(sendBuf.size.toLong()).toInt()
                    val n = input.read(sendBuf, 0, remaining)
                    if (n < 0) break
                    if (n > 0) {
                        waitBackpressure(transferId, gen)
                        val chunkFrame = FileTransferCodec.encodeChunk(fileId, offset, sendBuf, n)
                        if (!sendFilesBinary(chunkFrame)) {
                            throw FileManagerException(FileManagerErrorCode.FILES_CHANNEL_NOT_READY)
                        }
                        offset += n.toLong()
                        emitUploadProgress(transferId, gen, baseBytesCompleted + offset, effectiveBatchTotal)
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
            if (manifestSent && isFilesOpen() && !disconnectInterruptedTransfers.contains(transferId)) {
                runCatching {
                    sendFilesBinary(FileTransferCodec.encodeCancel(FileCancel(id = fileId, reason = err.message ?: "canceled")))
                }
            }
            throw err
        }
    }

    private suspend fun queryResumeFromAgent(
        transferId: String,
        destDir: String,
        relPath: String,
        name: String,
        size: Long,
        fingerprint: String,
    ): ResumeQueryOutcome {
        if (!isFsOpen()) {
            return ResumeQueryOutcome.TransientFailure("fs channel is not open")
        }
        val reqId = Wire.newId()
        val deferred = CompletableDeferred<FsMessage>()
        resumeWaiters[reqId] = deferred
        val sent = sendFs(
            FsMessage(
                type = FileTransferWire.FS_MSG_RESUME_QUERY,
                requestId = reqId,
                transferId = transferId,
                name = name,
                relPath = relPath,
                destDir = destDir,
                fileSize = size,
                fingerprint = fingerprint,
            ),
        )
        if (!sent) {
            resumeWaiters.remove(reqId)
            return ResumeQueryOutcome.TransientFailure("failed to send resume_query")
        }
        val ack = try {
            withTimeoutOrNull(RESUME_QUERY_TIMEOUT_MS) { deferred.await() }
        } catch (cancel: CancellationException) {
            if (canceledTransfers.contains(transferId) || !currentCoroutineContext().isActive) {
                throw cancel
            }
            return ResumeQueryOutcome.TransientFailure("resume probe interrupted")
        } finally {
            resumeWaiters.remove(reqId)
        } ?: return ResumeQueryOutcome.TransientFailure("resume probe timed out")

        if (!ack.isOk) {
            if (ack.errorCode?.trim().equals("resume_conflict", ignoreCase = true)) {
                return ResumeQueryOutcome.Conflict
            }
            val msg = ack.error?.trim().orEmpty().ifEmpty { ack.errorCode.orEmpty().ifEmpty { "resume probe failed" } }
            return ResumeQueryOutcome.TransientFailure(msg)
        }
        val key = ack.resumeKey?.trim().orEmpty()
        if (!FileTransferPaths.isValidHexId(key, 32)) {
            return ResumeQueryOutcome.TransientFailure("invalid resume key")
        }
        return ResumeQueryOutcome.Ok(
            ResumeProbeResult(
                resumeKey = key,
                resumeOffset = (ack.resumeOffset ?: 0L).coerceAtLeast(0L),
                tailSha256 = ack.tailSha256.orEmpty(),
            ),
        )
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
            if (isClosed() || canceledTransfers.contains(transferId) || !scope.isActive) {
                throw CancellationException("transfer canceled")
            }
            currentCoroutineContext().ensureActive()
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

    private suspend fun waitBackpressure(transferId: String, gen: Long) {
        while (filesBufferedAmount() > FileTransferWire.MAX_BUFFERED_BYTES) {
            checkUploadNotCanceled(transferId, gen)
            if (!isFilesOpen()) {
                throw FileManagerException(FileManagerErrorCode.FILES_CHANNEL_NOT_READY)
            }
            delay(10L)
        }
        if (!isFilesOpen()) {
            throw FileManagerException(FileManagerErrorCode.FILES_CHANNEL_NOT_READY)
        }
    }

    private fun emitUploadProgress(transferId: String, gen: Long, overallSent: Long, effectiveBatchTotal: Long) {
        if (!isCurrentGen(transferId, gen)) return
        if (shouldEmitProgress(transferId, overallSent, maxOf(effectiveBatchTotal, overallSent))) {
            updateTask(transferId) {
                it.copy(
                    bytesTransferred = overallSent,
                    totalBytes = maxOf(it.totalBytes, effectiveBatchTotal, overallSent),
                )
            }
        }
    }

    private suspend fun checkUploadNotCanceled(transferId: String, gen: Long) {
        if (isClosed() || canceledTransfers.contains(transferId) || !isCurrentGen(transferId, gen) || !scope.isActive) {
            throw CancellationException("transfer canceled")
        }
        currentCoroutineContext().ensureActive()
    }

    private companion object {
        const val RESUME_QUERY_TIMEOUT_MS = 5_000L
        val RECOVERABLE_UPLOAD_ERROR_CODES = setOf(
            FileManagerErrorCode.FILES_CHANNEL_NOT_READY,
            FileManagerErrorCode.FS_CHANNEL_NOT_READY,
            FileManagerErrorCode.INSUFFICIENT_DISK_SPACE,
            FileManagerErrorCode.RESUME_CONFLICT,
            FileManagerErrorCode.UPLOAD_FAILED,
        )
    }
}
