package top.syngnat.deskpeer.core.model

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.decodeFromString
import kotlinx.serialization.encodeToString
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale

object FileTransferWire {
    const val FS_MSG_HELLO = "hello"
    const val FS_MSG_ROOTS = "roots"
    const val FS_MSG_LIST = "list"
    const val FS_MSG_MKDIR = "mkdir"
    const val FS_MSG_RENAME = "rename"
    const val FS_MSG_DELETE = "delete"
    const val FS_MSG_DOWNLOAD = "download"
    const val FS_MSG_DOWNLOAD_ACK = "download_ack"
    const val FS_MSG_CANCEL_TRANSFER = "cancel_transfer"
    const val FS_MSG_RESUME_QUERY = "resume_query"
    const val FS_MSG_RESUME_ACK = "resume_ack"

    const val FS_CAP_RESUME_V1 = "resume_v1"
    const val FS_CAP_STREAMING_SHA256 = "streaming_sha256"
    const val FS_CAP_LARGE_FILES = "large_files"
    val DEFAULT_FS_CAPABILITIES: List<String> = listOf(
        FS_CAP_RESUME_V1,
        FS_CAP_STREAMING_SHA256,
        FS_CAP_LARGE_FILES,
    )

    const val MAX_FS_FRAME_BYTES = 52 * 1024
    const val MAX_FS_INCOMING_BYTES = 64 * 1024

    const val CHUNK_SIZE = 60 * 1024
    const val CHUNK_HEADER_SIZE = 1 + 32 + 8
    const val MAX_BUFFERED_BYTES = 512L * 1024L
    const val LEGACY_MAX_FILE_SIZE = 2L * 1024L * 1024L * 1024L
    const val MAX_FILE_SIZE = 64L * 1024L * 1024L * 1024L
    const val MAX_FOLDER_TRANSFER_FILES = 2000
    const val LEGACY_MAX_FOLDER_TRANSFER_BYTES = 8L * 1024L * 1024L * 1024L
    const val MAX_FOLDER_TRANSFER_BYTES = 256L * 1024L * 1024L * 1024L
    const val RESUME_CHECKPOINT_BYTES = 4L * 1024L * 1024L
    const val RESUME_TAIL_VERIFY_BYTES = 64L * 1024L
    const val RESUME_FREE_SPACE_HEADROOM = 128L * 1024L * 1024L
    const val RESUME_TTL_MS = 72L * 60L * 60L * 1000L
    const val RESUME_FINGERPRINT_PREFIX = "dp-fp-v1:"
    const val CANCEL_REASON_DISCONNECT = "disconnect"
    const val PURPOSE_CLIPBOARD = "clipboard"

    const val FRAME_MANIFEST: Byte = 1
    const val FRAME_CHUNK: Byte = 2
    const val FRAME_COMPLETE: Byte = 3
    const val FRAME_CANCEL: Byte = 4
}

@Serializable
data class FsRoot(
    val id: String = "",
    val label: String = "",
    val path: String = "",
    val kind: String = "",
    @SerialName("total_bytes") val totalBytes: Long = 0L,
    @SerialName("free_bytes") val freeBytes: Long = 0L,
)

@Serializable
data class FsEntry(
    val name: String = "",
    val path: String = "",
    @SerialName("is_dir") val isDir: Boolean = false,
    val size: Long = 0L,
    @SerialName("mod_time") val modTime: Long = 0L,
    val hidden: Boolean = false,
    @SerialName("read_only") val readOnly: Boolean = false,
)

data class FsBreadcrumb(
    val label: String,
    val path: String,
)

@Serializable
data class FsMessage(
    val type: String,
    @SerialName("request_id") val requestId: String? = null,
    val path: String? = null,
    @SerialName("new_path") val newPath: String? = null,
    val name: String? = null,
    val paths: List<String>? = null,
    @SerialName("transfer_id") val transferId: String? = null,
    val ok: Boolean? = null,
    val error: String? = null,
    @SerialName("error_code") val errorCode: String? = null,
    val platform: String? = null,
    @SerialName("device_name") val deviceName: String? = null,
    val separator: String? = null,
    @SerialName("home_dir") val homeDir: String? = null,
    @SerialName("download_dir") val downloadDir: String? = null,
    val roots: List<FsRoot>? = null,
    val parent: String? = null,
    val entries: List<FsEntry>? = null,
    val entry: FsEntry? = null,
    @SerialName("chunk_idx") val chunkIdx: Int? = null,
    @SerialName("chunk_cnt") val chunkCnt: Int? = null,
    @SerialName("file_count") val fileCount: Int? = null,
    @SerialName("total_bytes") val totalBytes: Long? = null,
    @SerialName("empty_dirs") val emptyDirs: List<String>? = null,
    val capabilities: List<String>? = null,
    @SerialName("resume_key") val resumeKey: String? = null,
    val fingerprint: String? = null,
    @SerialName("file_size") val fileSize: Long? = null,
    @SerialName("dest_dir") val destDir: String? = null,
    @SerialName("rel_path") val relPath: String? = null,
    @SerialName("resume_offset") val resumeOffset: Long? = null,
    @SerialName("tail_sha256") val tailSha256: String? = null,
    @SerialName("skip_rel_paths") val skipRelPaths: List<String>? = null,
) {
    val isOk: Boolean get() = ok == true

    fun encode(): ByteArray {
        require(type.isNotBlank()) { "fs message type is required" }
        return Wire.json.encodeToString(serializer(), this).toByteArray(Charsets.UTF_8)
    }

    companion object {
        fun decode(data: ByteArray): FsMessage {
            require(data.isNotEmpty()) { "empty fs message" }
            val msg = Wire.json.decodeFromString<FsMessage>(String(data, Charsets.UTF_8))
            require(msg.type.isNotBlank()) { "fs message type is required" }
            return msg
        }
    }
}

@Serializable
data class FileManifest(
    val id: String = "",
    val name: String = "",
    val size: Long = 0L,
    val sha256: String = "",
    val modified: String? = null,
    val purpose: String? = null,
    @SerialName("batch_id") val batchId: String? = null,
    @SerialName("batch_index") val batchIndex: Int? = null,
    @SerialName("batch_count") val batchCount: Int? = null,
    @SerialName("dest_dir") val destDir: String? = null,
    @SerialName("rel_path") val relPath: String? = null,
    @SerialName("transfer_id") val transferId: String? = null,
    val offset: Long? = null,
    @SerialName("resume_key") val resumeKey: String? = null,
    val fingerprint: String? = null,
) {
    val resolvedOffset: Long get() = offset ?: 0L
}

@Serializable
data class FileComplete(
    val id: String = "",
    val sha256: String? = null,
    @SerialName("range_sha256") val rangeSha256: String? = null,
)

@Serializable
data class FileCancel(
    val id: String = "",
    val reason: String? = null,
)

sealed interface DecodedFileFrame {
    data class Manifest(val manifest: FileManifest) : DecodedFileFrame
    data class Chunk(val id: String, val offset: Long, val payload: ByteArray) : DecodedFileFrame
    data class Complete(val complete: FileComplete) : DecodedFileFrame
    data class Cancel(val cancel: FileCancel) : DecodedFileFrame
}

object FileTransferCodec {
    fun encodeManifest(manifest: FileManifest): ByteArray {
        val jsonBytes = Wire.json.encodeToString(FileManifest.serializer(), manifest).toByteArray(Charsets.UTF_8)
        return ByteArray(1 + jsonBytes.size).apply {
            this[0] = FileTransferWire.FRAME_MANIFEST
            System.arraycopy(jsonBytes, 0, this, 1, jsonBytes.size)
        }
    }

    fun encodeComplete(complete: FileComplete): ByteArray {
        val jsonBytes = Wire.json.encodeToString(FileComplete.serializer(), complete).toByteArray(Charsets.UTF_8)
        return ByteArray(1 + jsonBytes.size).apply {
            this[0] = FileTransferWire.FRAME_COMPLETE
            System.arraycopy(jsonBytes, 0, this, 1, jsonBytes.size)
        }
    }

    fun encodeCancel(cancel: FileCancel): ByteArray {
        val jsonBytes = Wire.json.encodeToString(FileCancel.serializer(), cancel).toByteArray(Charsets.UTF_8)
        return ByteArray(1 + jsonBytes.size).apply {
            this[0] = FileTransferWire.FRAME_CANCEL
            System.arraycopy(jsonBytes, 0, this, 1, jsonBytes.size)
        }
    }

    fun encodeChunk(id: String, offset: Long, payload: ByteArray, payloadLength: Int = payload.size): ByteArray {
        val idBytes = id.toByteArray(Charsets.US_ASCII)
        require(idBytes.size == 32) { "file id must be 32 hex characters" }
        require(offset >= 0L) { "file offset is negative" }
        require(payloadLength in 0..payload.size) { "invalid payload length" }
        val out = ByteArray(FileTransferWire.CHUNK_HEADER_SIZE + payloadLength)
        out[0] = FileTransferWire.FRAME_CHUNK
        System.arraycopy(idBytes, 0, out, 1, 32)
        ByteBuffer.wrap(out, 33, 8).order(ByteOrder.BIG_ENDIAN).putLong(offset)
        if (payloadLength > 0) {
            System.arraycopy(payload, 0, out, FileTransferWire.CHUNK_HEADER_SIZE, payloadLength)
        }
        return out
    }

    fun decode(data: ByteArray): DecodedFileFrame {
        require(data.isNotEmpty()) { "empty file frame" }
        return when (data[0]) {
            FileTransferWire.FRAME_MANIFEST -> {
                val jsonStr = String(data, 1, data.size - 1, Charsets.UTF_8)
                DecodedFileFrame.Manifest(Wire.json.decodeFromString<FileManifest>(jsonStr))
            }
            FileTransferWire.FRAME_COMPLETE -> {
                val jsonStr = String(data, 1, data.size - 1, Charsets.UTF_8)
                DecodedFileFrame.Complete(Wire.json.decodeFromString<FileComplete>(jsonStr))
            }
            FileTransferWire.FRAME_CANCEL -> {
                val jsonStr = String(data, 1, data.size - 1, Charsets.UTF_8)
                DecodedFileFrame.Cancel(Wire.json.decodeFromString<FileCancel>(jsonStr))
            }
            FileTransferWire.FRAME_CHUNK -> {
                require(data.size >= FileTransferWire.CHUNK_HEADER_SIZE) { "file chunk is too short" }
                val id = String(data, 1, 32, Charsets.US_ASCII)
                val offset = ByteBuffer.wrap(data, 33, 8).order(ByteOrder.BIG_ENDIAN).long
                require(offset >= 0L) { "file chunk offset is negative" }
                val payload = data.copyOfRange(FileTransferWire.CHUNK_HEADER_SIZE, data.size)
                DecodedFileFrame.Chunk(id = id, offset = offset, payload = payload)
            }
            else -> throw IllegalArgumentException("unknown file frame type: ${data[0]}")
        }
    }
}

class FsListAssembler(
    private val maxPending: Int = 8,
    private val maxChunks: Int = MAX_CHUNKS,
) {
    private data class PendingList(
        val chunkCnt: Int,
        val chunks: MutableMap<Int, List<FsEntry>> = LinkedHashMap(),
    )

    private val lock = Any()
    private val pending = LinkedHashMap<String, PendingList>()

    /**
     * Ingests a `list` chunk. Returns the merged entries once all chunks (`0..chunkCnt-1`)
     * for [FsMessage.requestId] have arrived, or `null` while waiting for remaining chunks.
     */
    fun add(msg: FsMessage): List<FsEntry>? {
        val entries = msg.entries.orEmpty()
        val cnt = msg.chunkCnt ?: 1
        val idx = msg.chunkIdx ?: 0
        val reqId = msg.requestId.orEmpty()
        if (cnt > maxChunks) {
            if (reqId.isNotEmpty()) {
                synchronized(lock) { pending.remove(reqId) }
            }
            return null
        }
        if (cnt <= 1) {
            if (reqId.isNotEmpty()) {
                synchronized(lock) { pending.remove(reqId) }
            }
            return entries.toList()
        }
        if (idx < 0 || idx >= cnt || reqId.isEmpty()) {
            return null
        }
        synchronized(lock) {
            var state = pending[reqId]
            if (state == null || state.chunkCnt != cnt) {
                pending.remove(reqId)
                while (pending.size >= maxPending) {
                    val oldest = pending.keys.firstOrNull() ?: break
                    pending.remove(oldest)
                }
                state = PendingList(chunkCnt = cnt)
                pending[reqId] = state
            }
            state.chunks[idx] = entries.toList()
            if (state.chunks.size < state.chunkCnt) {
                return null
            }
            val merged = ArrayList<FsEntry>()
            for (i in 0 until state.chunkCnt) {
                merged.addAll(state.chunks[i].orEmpty())
            }
            pending.remove(reqId)
            return merged
        }
    }

    fun pendingCount(): Int = synchronized(lock) { pending.size }

    fun clear() {
        synchronized(lock) { pending.clear() }
    }

    companion object {
        const val MAX_CHUNKS = 4096
    }
}

object FileTransferPaths {
    private val reservedWindowsNames = setOf(
        "CON", "PRN", "AUX", "NUL",
        "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
        "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9",
    )

    private val invalidNameChars = setOf('<', '>', ':', '"', '|', '?', '*')
    private val modTimeFormatter: DateTimeFormatter =
        DateTimeFormatter.ofPattern("MM-dd HH:mm", Locale.US)

    fun safeName(raw: String): String {
        val trimmed = raw.trim()
        if (trimmed.isEmpty() || trimmed == "." || trimmed == ".." || trimmed.contains('/') || trimmed.contains('\\')) {
            throw IllegalArgumentException("invalid file name")
        }
        val sb = StringBuilder(trimmed.length)
        for (ch in trimmed) {
            if (ch.code < 0x20 || ch in invalidNameChars) {
                sb.append('_')
            } else {
                sb.append(ch)
            }
        }
        val cleaned = sb.toString().trimEnd('.', ' ')
        if (cleaned.isEmpty() || cleaned == "." || cleaned == "..") {
            throw IllegalArgumentException("invalid file name")
        }
        if (cleaned.toByteArray(Charsets.UTF_8).size > 200) {
            throw IllegalArgumentException("file name is too long")
        }
        val upper = cleaned.uppercase(Locale.US)
        val stem = upper.substringBefore('.').trimEnd(' ')
        if (stem in reservedWindowsNames) {
            throw IllegalArgumentException("reserved file name")
        }
        return cleaned
    }

    fun safeRelPath(raw: String): String {
        val rel = raw.trim()
        if (rel.isEmpty() || rel.startsWith("/") || rel.endsWith("/") || rel.contains('\\')) {
            throw IllegalArgumentException("invalid relative file path")
        }
        val parts = rel.split("/")
        if (parts.isEmpty() || parts.size > 16) {
            throw IllegalArgumentException("relative path exceeds maximum depth")
        }
        val cleaned = ArrayList<String>(parts.size)
        for (part in parts) {
            if (part.contains(':')) {
                throw IllegalArgumentException("invalid relative path segment")
            }
            cleaned.add(safeName(part))
        }
        return cleaned.joinToString("/")
    }

    fun isValidHexId(value: String, expectedLen: Int): Boolean {
        if (value.length != expectedLen) return false
        return value.all { ch ->
            (ch in '0'..'9') || (ch in 'a'..'f') || (ch in 'A'..'F')
        }
    }

    fun buildBreadcrumbs(path: String, separator: String, rootLabel: String = "All"): List<FsBreadcrumb> {
        val crumbs = mutableListOf(FsBreadcrumb(label = rootLabel, path = ""))
        val trimmed = path.trim()
        if (trimmed.isEmpty()) return crumbs

        val isDrive = trimmed.length >= 2 && trimmed[1] == ':' && trimmed[0].isLetter()
        val isWindows = separator == "\\" || isDrive || trimmed.startsWith("\\\\")
        if (isWindows) {
            val norm = trimmed.replace('/', '\\').trimEnd('\\')
            if (norm.length == 2 && norm[1] == ':') {
                crumbs.add(FsBreadcrumb(label = norm, path = "$norm\\"))
                return crumbs
            }
            if (norm.startsWith("\\\\")) {
                val rest = norm.removePrefix("\\\\")
                val parts = rest.split('\\')
                if (parts.size >= 2) {
                    var acc = "\\\\${parts[0]}\\${parts[1]}"
                    crumbs.add(FsBreadcrumb(label = acc, path = acc))
                    for (seg in parts.drop(2)) {
                        if (seg.isEmpty()) continue
                        acc += "\\$seg"
                        crumbs.add(FsBreadcrumb(label = seg, path = acc))
                    }
                    return crumbs
                }
            }
            val parts = norm.split('\\')
            var acc = ""
            parts.forEachIndexed { idx, seg ->
                if (seg.isEmpty()) return@forEachIndexed
                if (idx == 0 && seg.length == 2 && seg[1] == ':') {
                    acc = "$seg\\"
                    crumbs.add(FsBreadcrumb(label = seg, path = acc))
                    return@forEachIndexed
                }
                acc = when {
                    acc.endsWith("\\") -> "$acc$seg"
                    acc.isNotEmpty() -> "$acc\\$seg"
                    else -> seg
                }
                crumbs.add(FsBreadcrumb(label = seg, path = acc))
            }
            return crumbs
        }

        if (trimmed == "/") {
            crumbs.add(FsBreadcrumb(label = "/", path = "/"))
            return crumbs
        }
        val parts = trimmed.trim('/').split('/')
        var acc = ""
        for (seg in parts) {
            if (seg.isEmpty()) continue
            acc += "/$seg"
            crumbs.add(FsBreadcrumb(label = seg, path = acc))
        }
        return crumbs
    }

    fun isProtectedRootPath(path: String, protectedPaths: Set<String> = emptySet()): Boolean {
        val trimmed = path.trim()
        if (trimmed.isEmpty() || trimmed == "." || trimmed == "/" || trimmed == "\\") return true
        val cleaned = normalizeProtectedCandidate(trimmed)
        if (cleaned == "/" || cleaned == "\\") return true
        if (cleaned.length == 2 && cleaned[1] == ':' && cleaned[0].isLetter()) return true
        if (cleaned == "/storage" || cleaned == "/storage/emulated" || cleaned == "/storage/emulated/0") return true
        return protectedPaths.any { p ->
            val normP = normalizeProtectedCandidate(p)
            normP.isNotEmpty() && normP == cleaned
        }
    }

    private fun normalizeProtectedCandidate(raw: String): String {
        val trimmed = raw.trim()
        if (trimmed.isEmpty()) return ""
        val collapsed = trimmed.replace(Regex("/{2,}"), "/")
        return collapsed.trimEnd('/', '\\').ifEmpty { if (trimmed.startsWith("/")) "/" else "" }
    }

    fun formatFsSize(size: Long, isDir: Boolean): String {
        if (isDir) return "--"
        if (size < 0L) return "0 B"
        val kb = 1024L
        val mb = 1024L * kb
        val gb = 1024L * mb
        return when {
            size >= gb -> String.format(Locale.US, "%.1f GB", size.toDouble() / gb)
            size >= mb -> String.format(Locale.US, "%.1f MB", size.toDouble() / mb)
            size >= kb -> String.format(Locale.US, "%.1f KB", size.toDouble() / kb)
            else -> "$size B"
        }
    }

    fun formatTransferBytes(bytes: Long): String {
        if (bytes < 0L) return "0 B"
        val kb = 1024L
        val mb = 1024L * kb
        val gb = 1024L * mb
        return when {
            bytes >= gb -> String.format(Locale.US, "%.2f GB", bytes.toDouble() / gb)
            bytes >= mb -> String.format(Locale.US, "%.1f MB", bytes.toDouble() / mb)
            bytes >= kb -> String.format(Locale.US, "%.1f KB", bytes.toDouble() / kb)
            else -> "$bytes B"
        }
    }

    fun formatFsModTime(unixSec: Long, zoneId: ZoneId = ZoneId.systemDefault()): String {
        if (unixSec <= 0L) return "--"
        return Instant.ofEpochSecond(unixSec).atZone(zoneId).format(modTimeFormatter)
    }
}
