package top.syngnat.deskpeer.core.session

import top.syngnat.deskpeer.core.model.DecodedFileFrame
import top.syngnat.deskpeer.core.model.FileCancel
import top.syngnat.deskpeer.core.model.FileComplete
import top.syngnat.deskpeer.core.model.FileManifest
import top.syngnat.deskpeer.core.model.FileTransferCodec
import top.syngnat.deskpeer.core.model.FileTransferPaths
import top.syngnat.deskpeer.core.model.FileTransferWire
import java.io.File
import java.io.RandomAccessFile
import java.security.MessageDigest
import java.util.Locale

data class FileReceiveEvent(
    val type: String, // "start" | "progress" | "complete" | "cancel"
    val manifest: FileManifest,
    val path: String = "",
    val received: Long = 0L,
    val total: Long = manifest.size,
    val cancelReason: String = "",
)

/**
 * Pure JVM receiver for binary frames arriving on DataChannel `"files"`.
 * Matches Go `internal/filetransfer.Receiver` wire framing, streaming SHA-256,
 * resumable `.part`/`.meta` checkpoints, disk free-space guards, and safety invariants:
 * - Never trusts `manifest.destDir` on the controller; uses [destResolver] or [baseDir].
 * - Validates `manifest.relPath` via [FileTransferPaths.safeRelPath] and confines output
 *   within the approved destination directory.
 * - Verifies exact byte offsets and full/range SHA-256 digest before atomic rename.
 */
class FileTransferReceiver(
    private val baseDir: File,
    private val destResolver: (FileManifest) -> File? = { null },
    private val isTransferCanceled: (String) -> Boolean = { false },
    private val freeSpaceProvider: (File) -> Long = { FileTransferResume.availableDiskSpace(it) },
    private val nowMs: () -> Long = { System.currentTimeMillis() },
) {
    private data class IncomingFile(
        val manifest: FileManifest,
        val destDir: File,
        val fileName: String,
        val tempFile: File,
        val metaFile: File?,
        val resumeKey: String,
        val raf: RandomAccessFile,
        val digest: MessageDigest,
        val streamingHash: Boolean,
        val startOffset: Long,
        var received: Long = startOffset,
        var lastCheckpoint: Long = startOffset,
    ) {
        val transferKey: String
            get() = manifest.transferId?.trim().orEmpty().ifEmpty { manifest.id }
    }

    private val lock = Any()
    private val active = LinkedHashMap<String, IncomingFile>()
    private val activeResumeKeys = LinkedHashMap<String, String>()
    private val rejectedIds = LinkedHashSet<String>()

    fun activeResumeKeys(): Set<String> = synchronized(lock) { activeResumeKeys.keys.toSet() }

    /**
     * Synchronized with [handle] under [lock] so an incoming manifest cannot race
     * with a resume probe to open or truncate the same `.part`/`.meta` files.
     */
    fun probeResume(
        approvedRoot: File,
        relPath: String?,
        name: String,
        size: Long,
        fingerprint: String,
    ): Result<ResumeProbeResult> = synchronized(lock) {
        FileTransferResume.probeResume(
            approvedRoot = approvedRoot,
            relPath = relPath,
            name = name,
            size = size,
            fingerprint = fingerprint,
            nowSec = nowMs() / 1000L,
            activeKeys = activeResumeKeys.keys.toSet(),
        )
    }

    /**
     * Synchronized with [handle] under [lock] so active incoming partials are
     * never deleted while starting.
     */
    fun sweepStaleResumes(
        dir: File,
        ttlMs: Long = FileTransferWire.RESUME_TTL_MS,
    ): Int = synchronized(lock) {
        FileTransferResume.sweepStaleResumes(
            dir = dir,
            nowMs = nowMs(),
            ttlMs = ttlMs,
            activeKeys = activeResumeKeys.keys.toSet(),
        )
    }

    fun handle(data: ByteArray): Result<FileReceiveEvent?> = synchronized(lock) {
        val frame = runCatching { FileTransferCodec.decode(data) }
            .getOrElse { return@synchronized Result.failure(it) }
        when (frame) {
            is DecodedFileFrame.Manifest -> start(frame.manifest)
            is DecodedFileFrame.Chunk -> chunk(frame.id, frame.offset, frame.payload)
            is DecodedFileFrame.Complete -> complete(frame.complete)
            is DecodedFileFrame.Cancel -> cancel(frame.cancel)
        }
    }

    fun cancelByTransferId(transferId: String) = synchronized(lock) {
        if (transferId.isBlank()) return@synchronized
        val matching = active.entries.filter { it.value.transferKey == transferId }.map { it.key }
        for (id in matching) {
            val state = active.remove(id) ?: continue
            deleteIncomingLocked(state)
            recordRejected(id)
        }
    }

    fun cancelAllActive() = synchronized(lock) {
        val entries = active.entries.toList()
        active.clear()
        for ((id, state) in entries) {
            deleteIncomingLocked(state)
            recordRejected(id)
        }
    }

    fun flushPreserveByTransferId(transferId: String) = synchronized(lock) {
        if (transferId.isBlank()) return@synchronized
        val matching = active.entries.filter { it.value.transferKey == transferId }.map { it.key }
        for (id in matching) {
            val state = active.remove(id) ?: continue
            if (state.resumeKey.isNotEmpty() && state.received > 0L) {
                runCatching { checkpointLocked(state) }
                runCatching { state.raf.close() }
                activeResumeKeys.remove(state.resumeKey)
            } else {
                deleteIncomingLocked(state)
            }
        }
    }

    /**
     * Flushes checkpoints and closes file handles on unexpected channel disconnect,
     * preserving resumable `.part`/`.meta` pairs while removing non-resumable partials.
     */
    fun flushPreserveResumable() = synchronized(lock) {
        val entries = active.entries.toList()
        active.clear()
        for ((_, state) in entries) {
            if (state.resumeKey.isNotEmpty() && state.received > 0L) {
                runCatching { checkpointLocked(state) }
                runCatching { state.raf.close() }
                activeResumeKeys.remove(state.resumeKey)
            } else {
                deleteIncomingLocked(state)
            }
        }
    }

    fun close() = synchronized(lock) {
        flushPreserveResumable()
        rejectedIds.clear()
    }

    private fun start(manifest: FileManifest): Result<FileReceiveEvent?> {
        if (manifest.purpose == FileTransferWire.PURPOSE_CLIPBOARD) {
            recordRejected(manifest.id)
            return Result.failure(
                FileReceiveException(
                    code = FileManagerErrorCode.CLIPBOARD_FILES_DISABLED,
                    transferId = null,
                ),
            )
        }
        val tid = manifest.transferId?.trim().orEmpty()
        val transferKey = tid.ifEmpty { manifest.id }
        if (isTransferCanceled(transferKey)) {
            recordRejected(manifest.id)
            return Result.success(null)
        }
        validateManifest(manifest)?.let { err ->
            recordRejected(manifest.id)
            val (code, arg) = classifyFileManagerError(err, FileManagerErrorCode.RECEIVE_FAILED)
            return Result.failure(
                FileReceiveException(
                    code = code,
                    transferId = transferKey,
                    arg = arg,
                    message = err.message ?: code.defaultEnglishMessage(arg),
                    cause = err,
                ),
            )
        }
        if (active.containsKey(manifest.id)) {
            return Result.failure(
                FileReceiveException(
                    FileManagerErrorCode.RECEIVE_FAILED,
                    transferId = transferKey,
                    message = "file id is already active",
                ),
            )
        }
        if (active.size >= MAX_ACTIVE_TRANSFERS) {
            recordRejected(manifest.id)
            return Result.failure(
                FileReceiveException(
                    FileManagerErrorCode.RECEIVE_FAILED,
                    transferId = transferKey,
                    message = "too many concurrent file transfers",
                ),
            )
        }

        // Controller NEVER trusts manifest.destDir; always resolve from local policy.
        val approvedRoot = (destResolver(manifest) ?: baseDir).also { dir ->
            if (!dir.exists() && !dir.mkdirs()) {
                recordRejected(manifest.id)
                return Result.failure(
                    FileReceiveException(
                        FileManagerErrorCode.SAVE_FAILED,
                        transferId = transferKey,
                        message = "failed to create download directory: ${dir.path}",
                    ),
                )
            }
            if (!dir.isDirectory) {
                recordRejected(manifest.id)
                return Result.failure(
                    FileReceiveException(
                        FileManagerErrorCode.SAVE_FAILED,
                        transferId = transferKey,
                        message = "download destination is not a directory",
                    ),
                )
            }
        }
        val safeBaseName = runCatching { FileTransferPaths.safeName(manifest.name) }
            .getOrElse {
                recordRejected(manifest.id)
                return Result.failure(
                    FileReceiveException(FileManagerErrorCode.INVALID_FILE_NAME, transferId = transferKey, cause = it),
                )
            }

        var targetDir = approvedRoot
        var fileName = safeBaseName
        val relRaw = manifest.relPath?.trim().orEmpty()
        if (relRaw.isNotEmpty()) {
            val cleanRel = runCatching { FileTransferPaths.safeRelPath(relRaw) }
                .getOrElse {
                    recordRejected(manifest.id)
                    return Result.failure(
                        FileReceiveException(FileManagerErrorCode.INVALID_PATH, transferId = transferKey, cause = it),
                    )
                }
            val parts = cleanRel.split('/')
            fileName = parts.last()
            if (parts.size > 1) {
                var dir = approvedRoot
                for (seg in parts.dropLast(1)) {
                    dir = File(dir, seg)
                    if (FileTransferResume.isSymlink(dir)) {
                        recordRejected(manifest.id)
                        return Result.failure(
                            FileReceiveException(
                                FileManagerErrorCode.INVALID_PATH,
                                transferId = transferKey,
                                message = "refusing to write through symlink directory",
                            ),
                        )
                    }
                }
                val rootCanon = approvedRoot.canonicalFile
                val dirCanon = dir.canonicalFile
                if (dirCanon != rootCanon && !dirCanon.path.startsWith(rootCanon.path + File.separator)) {
                    recordRejected(manifest.id)
                    return Result.failure(
                        FileReceiveException(
                            FileManagerErrorCode.INVALID_PATH,
                            transferId = transferKey,
                            message = "relative path escapes target directory",
                        ),
                    )
                }
                if (!dir.exists() && !dir.mkdirs()) {
                    recordRejected(manifest.id)
                    return Result.failure(
                        FileReceiveException(
                            FileManagerErrorCode.SAVE_FAILED,
                            transferId = transferKey,
                            message = "failed to create subdirectory: ${dir.path}",
                        ),
                    )
                }
                targetDir = dir
            }
        }

        // Dynamic storage free-space guard instead of legacy 2 GiB active-bytes cap.
        val pendingRemaining = active.values.sumOf { (it.manifest.size - it.received).coerceAtLeast(0L) }
        val newRemaining = (manifest.size - manifest.resolvedOffset).coerceAtLeast(0L)
        val needed = newRemaining + pendingRemaining
        if (needed > 0L) {
            val freeBytes = runCatching { freeSpaceProvider(targetDir) }.getOrDefault(Long.MAX_VALUE)
            val required = needed + FileTransferWire.RESUME_FREE_SPACE_HEADROOM
            if (required < needed || freeBytes < required) {
                recordRejected(manifest.id)
                return Result.failure(
                    FileReceiveException(
                        FileManagerErrorCode.INSUFFICIENT_DISK_SPACE,
                        transferId = transferKey,
                    ),
                )
            }
        }

        val fp = manifest.fingerprint?.trim().orEmpty()
        val rawReqKey = manifest.resumeKey?.trim().orEmpty().lowercase(Locale.US)
        val isResumable = rawReqKey.isNotEmpty() || fp.isNotEmpty()

        val tempFile: File
        val metaFile: File?
        val resumeKey: String
        val raf: RandomAccessFile
        val startOffset: Long

        if (isResumable) {
            var resolvedKey = rawReqKey
            if (fp.isNotEmpty()) {
                val canonicalKey = FileTransferResume.computeResumeKey(targetDir, fileName, manifest.size, fp)
                if (resolvedKey.isNotEmpty() && resolvedKey != canonicalKey) {
                    if (manifest.resolvedOffset > 0L) {
                        recordRejected(manifest.id)
                        return Result.failure(
                            FileReceiveException(
                                FileManagerErrorCode.RECEIVE_FAILED,
                                transferId = transferKey,
                                message = "resume key does not match target path and fingerprint",
                            ),
                        )
                    }
                    resolvedKey = canonicalKey
                } else if (resolvedKey.isEmpty()) {
                    resolvedKey = canonicalKey
                }
            }
            if (!FileTransferPaths.isValidHexId(resolvedKey, 32)) {
                recordRejected(manifest.id)
                return Result.failure(
                    FileReceiveException(
                        FileManagerErrorCode.RECEIVE_FAILED,
                        transferId = transferKey,
                        message = "invalid resume key",
                    ),
                )
            }
            if (activeResumeKeys.containsKey(resolvedKey)) {
                recordRejected(manifest.id)
                return Result.failure(
                    FileReceiveException(FileManagerErrorCode.RESUME_CONFLICT, transferId = transferKey),
                )
            }
            val part = FileTransferResume.partFile(targetDir, resolvedKey)
            val meta = FileTransferResume.metaFile(targetDir, resolvedKey)
            if (manifest.resolvedOffset > 0L) {
                if (FileTransferResume.isSymlink(part) || FileTransferResume.isSymlink(meta)) {
                    recordRejected(manifest.id)
                    return Result.failure(
                        FileReceiveException(
                            FileManagerErrorCode.INVALID_PATH,
                            transferId = transferKey,
                            message = "refusing to resume through symlink partial file",
                        ),
                    )
                }
                val existingMeta = FileTransferResume.readMeta(meta)
                if (!part.exists() || !part.isFile ||
                    existingMeta == null ||
                    existingMeta.version != ResumeMeta.RESUME_META_VERSION ||
                    !existingMeta.resumeKey.equals(resolvedKey, ignoreCase = true) ||
                    existingMeta.size != manifest.size ||
                    existingMeta.fingerprint != fp ||
                    existingMeta.received < manifest.resolvedOffset ||
                    part.length() < manifest.resolvedOffset
                ) {
                    recordRejected(manifest.id)
                    return Result.failure(
                        FileReceiveException(
                            FileManagerErrorCode.RECEIVE_FAILED,
                            transferId = transferKey,
                            message = "resume metadata does not match manifest",
                        ),
                    )
                }
                val opened = runCatching {
                    RandomAccessFile(part, "rw").apply {
                        if (length() > manifest.resolvedOffset) {
                            setLength(manifest.resolvedOffset)
                        }
                        seek(manifest.resolvedOffset)
                    }
                }.getOrElse {
                    recordRejected(manifest.id)
                    return Result.failure(
                        FileReceiveException(FileManagerErrorCode.SAVE_FAILED, transferId = transferKey, cause = it),
                    )
                }
                tempFile = part
                metaFile = meta
                resumeKey = resolvedKey
                raf = opened
                startOffset = manifest.resolvedOffset
            } else {
                if (FileTransferResume.isSymlink(part) || FileTransferResume.isSymlink(meta)) {
                    recordRejected(manifest.id)
                    return Result.failure(
                        FileReceiveException(
                            FileManagerErrorCode.INVALID_PATH,
                            transferId = transferKey,
                            message = "refusing to overwrite symlink partial file",
                        ),
                    )
                }
                val opened = runCatching {
                    RandomAccessFile(part, "rw").apply {
                        setLength(0L)
                        seek(0L)
                    }
                }.getOrElse {
                    recordRejected(manifest.id)
                    return Result.failure(
                        FileReceiveException(FileManagerErrorCode.SAVE_FAILED, transferId = transferKey, cause = it),
                    )
                }
                runCatching {
                    FileTransferResume.writeMetaAtomic(
                        meta,
                        ResumeMeta(
                            version = ResumeMeta.RESUME_META_VERSION,
                            resumeKey = resolvedKey,
                            name = fileName,
                            relPath = manifest.relPath?.trim()?.takeIf { it.isNotEmpty() },
                            size = manifest.size,
                            fingerprint = fp,
                            received = 0L,
                            updatedAt = nowMs() / 1000L,
                        ),
                    )
                }.onFailure { err ->
                    runCatching { opened.close() }
                    runCatching { part.delete() }
                    recordRejected(manifest.id)
                    return Result.failure(
                        FileReceiveException(FileManagerErrorCode.SAVE_FAILED, transferId = transferKey, cause = err),
                    )
                }
                tempFile = part
                metaFile = meta
                resumeKey = resolvedKey
                raf = opened
                startOffset = 0L
            }
            activeResumeKeys[resumeKey] = manifest.id
        } else {
            val part = runCatching {
                File.createTempFile(".deskpeer-", ".part", targetDir)
            }.getOrElse {
                recordRejected(manifest.id)
                return Result.failure(
                    FileReceiveException(FileManagerErrorCode.SAVE_FAILED, transferId = transferKey, cause = it),
                )
            }
            val opened = runCatching {
                RandomAccessFile(part, "rw").apply { setLength(0L); seek(0L) }
            }.getOrElse {
                part.delete()
                recordRejected(manifest.id)
                return Result.failure(
                    FileReceiveException(FileManagerErrorCode.SAVE_FAILED, transferId = transferKey, cause = it),
                )
            }
            tempFile = part
            metaFile = null
            resumeKey = ""
            raf = opened
            startOffset = 0L
        }

        active[manifest.id] = IncomingFile(
            manifest = manifest,
            destDir = targetDir,
            fileName = fileName,
            tempFile = tempFile,
            metaFile = metaFile,
            resumeKey = resumeKey,
            raf = raf,
            digest = MessageDigest.getInstance("SHA-256"),
            streamingHash = manifest.sha256.isBlank(),
            startOffset = startOffset,
            received = startOffset,
            lastCheckpoint = startOffset,
        )
        return Result.success(
            FileReceiveEvent(
                type = "start",
                manifest = manifest,
                path = File(targetDir, fileName).path,
                received = startOffset,
                total = manifest.size,
            ),
        )
    }

    private fun chunk(id: String, offset: Long, payload: ByteArray): Result<FileReceiveEvent?> {
        if (rejectedIds.contains(id)) {
            return Result.success(null)
        }
        val state = active[id] ?: return Result.failure(
            FileReceiveException(FileManagerErrorCode.RECEIVE_FAILED, transferId = null, message = "unknown file id"),
        )
        if (isTransferCanceled(state.transferKey)) {
            cleanup(id, state)
            return Result.success(null)
        }
        if (offset != state.received || payload.isEmpty() || state.received + payload.size > state.manifest.size) {
            cleanup(id, state)
            return Result.failure(
                FileReceiveException(FileManagerErrorCode.CHUNK_OUT_OF_ORDER, transferId = state.transferKey),
            )
        }
        try {
            state.raf.seek(offset)
            state.raf.write(payload)
            state.digest.update(payload)
            state.received += payload.size.toLong()
            if (state.resumeKey.isNotEmpty() && state.received - state.lastCheckpoint >= FileTransferWire.RESUME_CHECKPOINT_BYTES) {
                checkpointLocked(state)
            }
        } catch (err: Throwable) {
            cleanup(id, state)
            return Result.failure(
                FileReceiveException(FileManagerErrorCode.SAVE_FAILED, transferId = state.transferKey, cause = err),
            )
        }
        return Result.success(
            FileReceiveEvent(
                type = "progress",
                manifest = state.manifest,
                received = state.received,
                total = state.manifest.size,
            ),
        )
    }

    private fun complete(complete: FileComplete): Result<FileReceiveEvent?> {
        if (rejectedIds.remove(complete.id)) {
            return Result.success(null)
        }
        val state = active.remove(complete.id) ?: return Result.failure(
            FileReceiveException(FileManagerErrorCode.RECEIVE_FAILED, transferId = null, message = "unknown file id"),
        )
        if (state.resumeKey.isNotEmpty()) {
            activeResumeKeys.remove(state.resumeKey)
        }
        if (isTransferCanceled(state.transferKey)) {
            deleteIncomingLocked(state)
            recordRejected(complete.id)
            return Result.success(null)
        }
        if (state.received != state.manifest.size) {
            deleteIncomingLocked(state)
            recordRejected(complete.id)
            return Result.failure(
                FileReceiveException(FileManagerErrorCode.FILE_INCOMPLETE, transferId = state.transferKey),
            )
        }
        try {
            if (state.resumeKey.isNotEmpty()) {
                state.raf.fd.sync()
            }
            state.raf.close()
        } catch (err: Throwable) {
            runCatching { state.tempFile.delete() }
            runCatching { state.metaFile?.delete() }
            recordRejected(complete.id)
            return Result.failure(
                FileReceiveException(FileManagerErrorCode.SAVE_FAILED, transferId = state.transferKey, cause = err),
            )
        }
        val shaHex = state.digest.digest().joinToString("") { "%02x".format(it.toInt() and 0xff) }
        val expectedChecksum = when {
            !state.streamingHash -> state.manifest.sha256
            state.startOffset == 0L -> complete.sha256.orEmpty()
            else -> complete.rangeSha256.orEmpty()
        }
        if (!FileTransferPaths.isValidHexId(expectedChecksum, 64) || !shaHex.equals(expectedChecksum, ignoreCase = true)) {
            runCatching { state.tempFile.delete() }
            runCatching { state.metaFile?.delete() }
            recordRejected(complete.id)
            return Result.failure(
                FileReceiveException(FileManagerErrorCode.CHECKSUM_MISMATCH, transferId = state.transferKey),
            )
        }
        val dest = uniqueDestination(state.destDir, state.fileName)
        if (!state.tempFile.renameTo(dest)) {
            val copied = runCatching {
                state.tempFile.copyTo(dest, overwrite = false)
                state.tempFile.delete()
                true
            }.getOrDefault(false)
            if (!copied) {
                runCatching { state.tempFile.delete() }
                runCatching { state.metaFile?.delete() }
                recordRejected(complete.id)
                return Result.failure(
                    FileReceiveException(FileManagerErrorCode.SAVE_FAILED, transferId = state.transferKey),
                )
            }
        }
        runCatching { state.metaFile?.delete() }
        return Result.success(
            FileReceiveEvent(
                type = "complete",
                manifest = state.manifest,
                path = dest.path,
                received = state.received,
                total = state.manifest.size,
            ),
        )
    }

    private fun cancel(cancel: FileCancel): Result<FileReceiveEvent?> {
        if (rejectedIds.remove(cancel.id)) {
            return Result.success(null)
        }
        val state = active.remove(cancel.id) ?: return Result.success(null)
        val cancelReason = cancel.reason?.trim().orEmpty()
        if (cancelReason == FileTransferWire.CANCEL_REASON_DISCONNECT &&
            state.resumeKey.isNotEmpty() &&
            state.received > 0L
        ) {
            runCatching { checkpointLocked(state) }
            runCatching { state.raf.close() }
            activeResumeKeys.remove(state.resumeKey)
        } else {
            deleteIncomingLocked(state)
            recordRejected(cancel.id)
        }
        return Result.success(
            FileReceiveEvent(
                type = "cancel",
                manifest = state.manifest,
                received = state.received,
                total = state.manifest.size,
                cancelReason = cancelReason,
            ),
        )
    }

    private fun checkpointLocked(state: IncomingFile) {
        val metaFile = state.metaFile ?: return
        if (state.resumeKey.isEmpty()) return
        state.raf.fd.sync()
        val tail = FileTransferResume.tailSha256(state.raf, state.received)
        FileTransferResume.writeMetaAtomic(
            metaFile,
            ResumeMeta(
                version = ResumeMeta.RESUME_META_VERSION,
                resumeKey = state.resumeKey,
                name = state.fileName,
                relPath = state.manifest.relPath?.trim()?.takeIf { it.isNotEmpty() },
                size = state.manifest.size,
                fingerprint = state.manifest.fingerprint?.trim().orEmpty(),
                received = state.received,
                tailSha256 = tail,
                updatedAt = nowMs() / 1000L,
            ),
        )
        state.lastCheckpoint = state.received
    }

    private fun deleteIncomingLocked(state: IncomingFile) {
        if (state.resumeKey.isNotEmpty()) {
            activeResumeKeys.remove(state.resumeKey)
        }
        runCatching { state.raf.close() }
        runCatching { state.tempFile.delete() }
        runCatching { state.metaFile?.delete() }
    }

    private fun cleanup(id: String, state: IncomingFile) {
        active.remove(id)
        deleteIncomingLocked(state)
        recordRejected(id)
    }

    private fun recordRejected(id: String) {
        if (id.length != 32) return
        if (rejectedIds.size >= MAX_REJECTED_IDS) {
            rejectedIds.firstOrNull()?.let { rejectedIds.remove(it) }
        }
        rejectedIds.add(id)
    }

    private fun validateManifest(manifest: FileManifest): Exception? {
        if (!manifest.purpose.isNullOrEmpty() && manifest.purpose != FileTransferWire.PURPOSE_CLIPBOARD) {
            return IllegalArgumentException("unknown file transfer purpose")
        }
        if ((manifest.transferId?.length ?: 0) > 64) {
            return IllegalArgumentException("transfer id is too long")
        }
        if (!manifest.relPath.isNullOrBlank()) {
            runCatching { FileTransferPaths.safeRelPath(manifest.relPath) }
                .onFailure { return it as? Exception ?: IllegalArgumentException(it.message) }
        }
        if (!FileTransferPaths.isValidHexId(manifest.id, 32)) {
            return IllegalArgumentException("file id must be 32 hex characters")
        }
        if (manifest.size < 0L || manifest.size > FileTransferWire.MAX_FILE_SIZE) {
            return IllegalArgumentException("file size is outside the allowed range")
        }
        val offset = manifest.resolvedOffset
        if (offset < 0L || offset > manifest.size) {
            return IllegalArgumentException("file resume offset is outside file size")
        }
        val rk = manifest.resumeKey?.trim().orEmpty()
        if (rk.isNotEmpty() && !FileTransferPaths.isValidHexId(rk, 32)) {
            return IllegalArgumentException("invalid resume key")
        }
        val fp = manifest.fingerprint?.trim().orEmpty()
        if (fp.isNotEmpty() && !FileTransferResume.isValidFingerprint(fp)) {
            return IllegalArgumentException("invalid file fingerprint")
        }
        if (offset > 0L) {
            if (rk.isEmpty() || fp.isEmpty()) {
                return IllegalArgumentException("resumed transfer requires resume_key and fingerprint")
            }
            if (manifest.sha256.isNotBlank()) {
                return IllegalArgumentException("resumed transfer must use streaming range checksum")
            }
        } else if (manifest.sha256.isNotBlank() && !FileTransferPaths.isValidHexId(manifest.sha256, 64)) {
            return IllegalArgumentException("file checksum must be SHA-256 hex")
        }
        runCatching { FileTransferPaths.safeName(manifest.name) }
            .onFailure { return it as? Exception ?: IllegalArgumentException(it.message) }
        return null
    }

    private fun uniqueDestination(dir: File, name: String): File {
        val first = File(dir, name)
        if (!first.exists() && !FileTransferResume.isSymlink(first)) return first
        val dot = name.lastIndexOf('.')
        val stem = if (dot > 0) name.substring(0, dot) else name
        val ext = if (dot > 0) name.substring(dot) else ""
        for (i in 1 until 10_000) {
            val candidate = File(dir, "$stem ($i)$ext")
            if (!candidate.exists() && !FileTransferResume.isSymlink(candidate)) return candidate
        }
        return File(dir, "$stem-${System.nanoTime()}$ext")
    }

    private companion object {
        const val MAX_ACTIVE_TRANSFERS = 16
        const val MAX_REJECTED_IDS = 256
    }
}
