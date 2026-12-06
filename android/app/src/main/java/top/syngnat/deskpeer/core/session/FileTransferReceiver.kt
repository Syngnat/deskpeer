package top.syngnat.deskpeer.core.session

import top.syngnat.deskpeer.core.model.DecodedFileFrame
import top.syngnat.deskpeer.core.model.FileCancel
import top.syngnat.deskpeer.core.model.FileComplete
import top.syngnat.deskpeer.core.model.FileManifest
import top.syngnat.deskpeer.core.model.FileTransferCodec
import top.syngnat.deskpeer.core.model.FileTransferPaths
import top.syngnat.deskpeer.core.model.FileTransferWire
import java.io.BufferedOutputStream
import java.io.File
import java.io.FileOutputStream
import java.io.IOException
import java.security.MessageDigest

data class FileReceiveEvent(
    val type: String, // "start" | "progress" | "complete" | "cancel"
    val manifest: FileManifest,
    val path: String = "",
    val received: Long = 0L,
    val total: Long = manifest.size,
)

/**
 * Pure JVM receiver for binary frames arriving on DataChannel `"files"`.
 * Matches Go `internal/filetransfer.Receiver` wire framing and safety guarantees:
 * - Never trusts `manifest.destDir` on the controller; uses [destResolver] or [baseDir].
 * - Validates `manifest.relPath` via [FileTransferPaths.safeRelPath] and confines output
 *   within the approved destination directory.
 * - Verifies exact byte offsets and full SHA-256 digest before atomic rename.
 */
class FileTransferReceiver(
    private val baseDir: File,
    private val destResolver: (FileManifest) -> File? = { null },
    private val isTransferCanceled: (String) -> Boolean = { false },
) {
    private data class IncomingFile(
        val manifest: FileManifest,
        val destDir: File,
        val fileName: String,
        val tempFile: File,
        val stream: BufferedOutputStream,
        val digest: MessageDigest,
        var received: Long = 0L,
    ) {
        val transferKey: String
            get() = manifest.transferId?.trim().orEmpty().ifEmpty { manifest.id }
    }

    private val lock = Any()
    private val active = LinkedHashMap<String, IncomingFile>()
    private val rejectedIds = LinkedHashSet<String>()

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
            runCatching { state.stream.close() }
            runCatching { state.tempFile.delete() }
            recordRejected(id)
        }
    }

    fun cancelAllActive() = synchronized(lock) {
        val entries = active.entries.toList()
        active.clear()
        for ((id, state) in entries) {
            runCatching { state.stream.close() }
            runCatching { state.tempFile.delete() }
            recordRejected(id)
        }
    }

    fun close() = synchronized(lock) {
        active.values.forEach { state ->
            runCatching { state.stream.close() }
            runCatching { state.tempFile.delete() }
        }
        active.clear()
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
            return Result.failure(FileReceiveException(code = code, transferId = transferKey, arg = arg, message = err.message ?: code.defaultEnglishMessage(arg), cause = err))
        }
        if (active.containsKey(manifest.id)) {
            return Result.failure(FileReceiveException(FileManagerErrorCode.RECEIVE_FAILED, transferId = transferKey, message = "file id is already active"))
        }
        if (active.size >= MAX_ACTIVE_TRANSFERS) {
            recordRejected(manifest.id)
            return Result.failure(FileReceiveException(FileManagerErrorCode.RECEIVE_FAILED, transferId = transferKey, message = "too many concurrent file transfers"))
        }
        val activeBytes = active.values.sumOf { it.manifest.size }
        if (activeBytes + manifest.size > FileTransferWire.MAX_FILE_SIZE) {
            recordRejected(manifest.id)
            return Result.failure(FileReceiveException(FileManagerErrorCode.FILE_TOO_LARGE, transferId = transferKey, arg = manifest.name))
        }

        // Controller NEVER trusts manifest.destDir; always resolve from local policy.
        val approvedRoot = (destResolver(manifest) ?: baseDir).also { dir ->
            if (!dir.exists() && !dir.mkdirs()) {
                recordRejected(manifest.id)
                return Result.failure(FileReceiveException(FileManagerErrorCode.SAVE_FAILED, transferId = transferKey, message = "failed to create download directory: ${dir.path}"))
            }
            if (!dir.isDirectory) {
                recordRejected(manifest.id)
                return Result.failure(FileReceiveException(FileManagerErrorCode.SAVE_FAILED, transferId = transferKey, message = "download destination is not a directory"))
            }
        }
        val safeBaseName = runCatching { FileTransferPaths.safeName(manifest.name) }
            .getOrElse {
                recordRejected(manifest.id)
                return Result.failure(FileReceiveException(FileManagerErrorCode.INVALID_FILE_NAME, transferId = transferKey, cause = it))
            }

        var targetDir = approvedRoot
        var fileName = safeBaseName
        val relRaw = manifest.relPath?.trim().orEmpty()
        if (relRaw.isNotEmpty()) {
            val cleanRel = runCatching { FileTransferPaths.safeRelPath(relRaw) }
                .getOrElse {
                    recordRejected(manifest.id)
                    return Result.failure(FileReceiveException(FileManagerErrorCode.INVALID_PATH, transferId = transferKey, cause = it))
                }
            val parts = cleanRel.split('/')
            fileName = parts.last()
            if (parts.size > 1) {
                var dir = approvedRoot
                for (seg in parts.dropLast(1)) {
                    dir = File(dir, seg)
                }
                val rootCanon = approvedRoot.canonicalFile
                val dirCanon = dir.canonicalFile
                if (dirCanon != rootCanon && !dirCanon.path.startsWith(rootCanon.path + File.separator)) {
                    recordRejected(manifest.id)
                    return Result.failure(FileReceiveException(FileManagerErrorCode.INVALID_PATH, transferId = transferKey, message = "relative path escapes target directory"))
                }
                if (!dir.exists() && !dir.mkdirs()) {
                    recordRejected(manifest.id)
                    return Result.failure(FileReceiveException(FileManagerErrorCode.SAVE_FAILED, transferId = transferKey, message = "failed to create subdirectory: ${dir.path}"))
                }
                targetDir = dir
            }
        }

        val tempFile = runCatching {
            File.createTempFile(".deskpeer-", ".part", targetDir)
        }.getOrElse {
            recordRejected(manifest.id)
            return Result.failure(FileReceiveException(FileManagerErrorCode.SAVE_FAILED, transferId = transferKey, cause = it))
        }

        val stream = runCatching {
            BufferedOutputStream(FileOutputStream(tempFile), 64 * 1024)
        }.getOrElse {
            tempFile.delete()
            recordRejected(manifest.id)
            return Result.failure(FileReceiveException(FileManagerErrorCode.SAVE_FAILED, transferId = transferKey, cause = it))
        }

        active[manifest.id] = IncomingFile(
            manifest = manifest,
            destDir = targetDir,
            fileName = fileName,
            tempFile = tempFile,
            stream = stream,
            digest = MessageDigest.getInstance("SHA-256"),
        )
        return Result.success(
            FileReceiveEvent(
                type = "start",
                manifest = manifest,
                path = File(targetDir, fileName).path,
                received = 0L,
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
            state.stream.write(payload)
            state.digest.update(payload)
        } catch (err: Throwable) {
            cleanup(id, state)
            return Result.failure(
                FileReceiveException(FileManagerErrorCode.SAVE_FAILED, transferId = state.transferKey, cause = err),
            )
        }
        state.received += payload.size.toLong()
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
        if (isTransferCanceled(state.transferKey)) {
            runCatching { state.stream.close() }
            runCatching { state.tempFile.delete() }
            recordRejected(complete.id)
            return Result.success(null)
        }
        if (state.received != state.manifest.size) {
            runCatching { state.stream.close() }
            state.tempFile.delete()
            recordRejected(complete.id)
            return Result.failure(
                FileReceiveException(FileManagerErrorCode.FILE_INCOMPLETE, transferId = state.transferKey),
            )
        }
        try {
            state.stream.flush()
            state.stream.close()
        } catch (err: Throwable) {
            state.tempFile.delete()
            recordRejected(complete.id)
            return Result.failure(
                FileReceiveException(FileManagerErrorCode.SAVE_FAILED, transferId = state.transferKey, cause = err),
            )
        }
        val shaHex = state.digest.digest().joinToString("") { "%02x".format(it.toInt() and 0xff) }
        if (!shaHex.equals(state.manifest.sha256, ignoreCase = true)) {
            state.tempFile.delete()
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
                state.tempFile.delete()
                recordRejected(complete.id)
                return Result.failure(
                    FileReceiveException(FileManagerErrorCode.SAVE_FAILED, transferId = state.transferKey),
                )
            }
        }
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
        runCatching { state.stream.close() }
        state.tempFile.delete()
        recordRejected(cancel.id)
        return Result.success(
            FileReceiveEvent(
                type = "cancel",
                manifest = state.manifest,
                received = state.received,
                total = state.manifest.size,
            ),
        )
    }

    private fun cleanup(id: String, state: IncomingFile) {
        active.remove(id)
        runCatching { state.stream.close() }
        runCatching { state.tempFile.delete() }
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
        if (!FileTransferPaths.isValidHexId(manifest.sha256, 64)) {
            return IllegalArgumentException("file checksum must be SHA-256 hex")
        }
        runCatching { FileTransferPaths.safeName(manifest.name) }
            .onFailure { return it as? Exception ?: IllegalArgumentException(it.message) }
        return null
    }

    private fun uniqueDestination(dir: File, name: String): File {
        val first = File(dir, name)
        if (!first.exists()) return first
        val dot = name.lastIndexOf('.')
        val stem = if (dot > 0) name.substring(0, dot) else name
        val ext = if (dot > 0) name.substring(dot) else ""
        for (i in 1 until 10_000) {
            val candidate = File(dir, "$stem ($i)$ext")
            if (!candidate.exists()) return candidate
        }
        return File(dir, "$stem-${System.nanoTime()}$ext")
    }

    private companion object {
        const val MAX_ACTIVE_TRANSFERS = 16
        const val MAX_REJECTED_IDS = 256
    }
}
