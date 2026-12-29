package top.syngnat.deskpeer.core.session

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.decodeFromString
import kotlinx.serialization.encodeToString
import top.syngnat.deskpeer.core.model.FileTransferPaths
import top.syngnat.deskpeer.core.model.FileTransferWire
import top.syngnat.deskpeer.core.model.Wire
import java.io.EOFException
import java.io.File
import java.io.RandomAccessFile
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.nio.file.Files
import java.security.MessageDigest
import java.util.Locale

@Serializable
data class ResumeMeta(
    val version: Int = RESUME_META_VERSION,
    @SerialName("resume_key") val resumeKey: String = "",
    val name: String = "",
    @SerialName("rel_path") val relPath: String? = null,
    val size: Long = 0L,
    val fingerprint: String = "",
    val received: Long = 0L,
    @SerialName("tail_sha256") val tailSha256: String? = null,
    @SerialName("updated_at") val updatedAt: Long = 0L,
) {
    companion object {
        const val RESUME_META_VERSION = 1
    }
}

data class ResumeProbeResult(
    val resumeKey: String,
    val resumeOffset: Long = 0L,
    val tailSha256: String = "",
)

/**
 * Pure JVM implementation of DeskPeer's cross-platform resumable file transfer
 * primitives matching Go `internal/filetransfer/resume.go` byte-for-byte.
 */
object FileTransferResume {
    private const val PART_PREFIX = ".deskpeer-resume-"
    private const val PART_SUFFIX = ".part"
    private const val META_SUFFIX = ".meta"

    fun isTemporaryTransferArtifact(name: String): Boolean {
        return (name.startsWith(".deskpeer-") && name.endsWith(PART_SUFFIX)) ||
            (name.startsWith(PART_PREFIX) && (name.endsWith(PART_SUFFIX) || name.endsWith(META_SUFFIX))) ||
            (name.startsWith(".deskpeer-meta-") && name.endsWith(".tmp"))
    }

    fun isValidFingerprint(fp: String?): Boolean {
        val trimmed = fp?.trim().orEmpty()
        if (!trimmed.startsWith(FileTransferWire.RESUME_FINGERPRINT_PREFIX)) return false
        val hexPart = trimmed.removePrefix(FileTransferWire.RESUME_FINGERPRINT_PREFIX)
        return FileTransferPaths.isValidHexId(hexPart, 64)
    }

    fun fastFingerprint(file: File, expectedSize: Long = file.length()): String {
        require(expectedSize >= 0L) { "file size is negative" }
        val digest = MessageDigest.getInstance("SHA-256")
        val sizeBytes = ByteBuffer.allocate(8).order(ByteOrder.BIG_ENDIAN).putLong(expectedSize).array()
        digest.update(sizeBytes)
        if (expectedSize == 0L) {
            return FileTransferWire.RESUME_FINGERPRINT_PREFIX + digest.digest().toLowerHex()
        }
        val window = FileTransferWire.RESUME_TAIL_VERIFY_BYTES
        RandomAccessFile(file, "r").use { raf ->
            if (expectedSize <= 3L * window) {
                val buf = ByteArray(expectedSize.toInt())
                raf.seek(0L)
                raf.readFully(buf)
                digest.update(buf)
            } else {
                val buf = ByteArray(window.toInt())
                val offsets = longArrayOf(0L, (expectedSize - window) / 2L, expectedSize - window)
                for (off in offsets) {
                    raf.seek(off)
                    raf.readFully(buf)
                    digest.update(buf)
                }
            }
        }
        return FileTransferWire.RESUME_FINGERPRINT_PREFIX + digest.digest().toLowerHex()
    }

    fun tailSha256(file: File, endOffset: Long): String {
        if (endOffset <= 0L) return ""
        val start = (endOffset - FileTransferWire.RESUME_TAIL_VERIFY_BYTES).coerceAtLeast(0L)
        val length = (endOffset - start).toInt()
        val buf = ByteArray(length)
        RandomAccessFile(file, "r").use { raf ->
            raf.seek(start)
            raf.readFully(buf)
        }
        return MessageDigest.getInstance("SHA-256").digest(buf).toLowerHex()
    }

    fun tailSha256(raf: RandomAccessFile, endOffset: Long): String {
        if (endOffset <= 0L) return ""
        val start = (endOffset - FileTransferWire.RESUME_TAIL_VERIFY_BYTES).coerceAtLeast(0L)
        val length = (endOffset - start).toInt()
        val buf = ByteArray(length)
        raf.seek(start)
        raf.readFully(buf)
        return MessageDigest.getInstance("SHA-256").digest(buf).toLowerHex()
    }

    fun computeResumeKey(targetDir: File, fileName: String, size: Long, fingerprint: String): String {
        val canonicalDir = runCatching { targetDir.canonicalPath }.getOrElse { targetDir.absolutePath }
        val digest = MessageDigest.getInstance("SHA-256")
        digest.update(canonicalDir.toByteArray(Charsets.UTF_8))
        digest.update(0)
        digest.update(fileName.trim().toByteArray(Charsets.UTF_8))
        digest.update(0)
        digest.update(ByteBuffer.allocate(8).order(ByteOrder.BIG_ENDIAN).putLong(size).array())
        digest.update(0)
        digest.update(fingerprint.trim().toByteArray(Charsets.UTF_8))
        return digest.digest().copyOfRange(0, 16).toLowerHex()
    }

    fun partFile(dir: File, resumeKey: String): File {
        require(FileTransferPaths.isValidHexId(resumeKey, 32)) { "invalid resume key" }
        return File(dir, "$PART_PREFIX${resumeKey.lowercase(Locale.US)}$PART_SUFFIX")
    }

    fun metaFile(dir: File, resumeKey: String): File {
        require(FileTransferPaths.isValidHexId(resumeKey, 32)) { "invalid resume key" }
        return File(dir, "$PART_PREFIX${resumeKey.lowercase(Locale.US)}$META_SUFFIX")
    }

    fun writeMetaAtomic(metaFile: File, meta: ResumeMeta) {
        val payload = Wire.json.encodeToString(ResumeMeta.serializer(), meta).toByteArray(Charsets.UTF_8)
        val tmp = File.createTempFile(".deskpeer-meta-", ".tmp", metaFile.parentFile)
        try {
            RandomAccessFile(tmp, "rw").use { raf ->
                raf.write(payload)
                raf.fd.sync()
            }
            if (!tmp.renameTo(metaFile)) {
                tmp.copyTo(metaFile, overwrite = true)
                tmp.delete()
            }
        } catch (err: Throwable) {
            runCatching { tmp.delete() }
            throw err
        }
    }

    fun readMeta(metaFile: File): ResumeMeta? {
        if (!metaFile.exists() || !metaFile.isFile || isSymlink(metaFile)) return null
        val len = metaFile.length()
        if (len <= 0L || len > 16 * 1024) return null
        return runCatching {
            Wire.json.decodeFromString<ResumeMeta>(metaFile.readText(Charsets.UTF_8))
        }.getOrNull()
    }

    fun probeResume(
        approvedRoot: File,
        relPath: String?,
        name: String,
        size: Long,
        fingerprint: String,
        nowSec: Long = System.currentTimeMillis() / 1000L,
    ): Result<ResumeProbeResult> = runCatching {
        require(size in 0L..FileTransferWire.MAX_FILE_SIZE) { "file size is outside the allowed range" }
        val fp = fingerprint.trim()
        require(isValidFingerprint(fp)) { "invalid file fingerprint" }
        val safeBaseName = FileTransferPaths.safeName(name)
        var targetDir = approvedRoot
        var fileName = safeBaseName
        val relRaw = relPath?.trim().orEmpty()
        if (relRaw.isNotEmpty()) {
            val cleanRel = FileTransferPaths.safeRelPath(relRaw)
            val parts = cleanRel.split('/')
            fileName = parts.last()
            if (parts.size > 1) {
                var cur = approvedRoot
                for (seg in parts.dropLast(1)) {
                    cur = File(cur, seg)
                }
                val rootCanon = approvedRoot.canonicalFile
                val curCanon = cur.canonicalFile
                if (curCanon != rootCanon && !curCanon.path.startsWith(rootCanon.path + File.separator)) {
                    throw IllegalArgumentException("relative path escapes target directory")
                }
                targetDir = cur
            }
        }
        val key = computeResumeKey(targetDir, fileName, size, fp)
        if (!targetDir.exists() || !targetDir.isDirectory || isSymlink(targetDir) || size == 0L) {
            return@runCatching ResumeProbeResult(resumeKey = key)
        }
        val part = partFile(targetDir, key)
        val metaPath = metaFile(targetDir, key)
        fun reset(): ResumeProbeResult {
            runCatching { part.delete() }
            runCatching { metaPath.delete() }
            return ResumeProbeResult(resumeKey = key)
        }
        val meta = readMeta(metaPath)
        if (!part.exists() || meta == null) {
            if (part.exists() || metaPath.exists()) return@runCatching reset()
            return@runCatching ResumeProbeResult(resumeKey = key)
        }
        if (!part.isFile || isSymlink(part)) return@runCatching reset()
        if (meta.version != ResumeMeta.RESUME_META_VERSION ||
            !meta.resumeKey.equals(key, ignoreCase = true) ||
            meta.size != size ||
            meta.fingerprint != fp ||
            meta.received <= 0L
        ) {
            return@runCatching reset()
        }
        val partLen = part.length()
        var offset = minOf(partLen, meta.received)
        if (offset <= 0L) return@runCatching reset()
        var steppedBack = false
        if (offset >= size) {
            if (size > FileTransferWire.RESUME_TAIL_VERIFY_BYTES) {
                offset = size - FileTransferWire.RESUME_TAIL_VERIFY_BYTES
                steppedBack = true
            } else {
                return@runCatching reset()
            }
        }
        val actualTail = try {
            RandomAccessFile(part, "rw").use { raf ->
                if (partLen != offset) {
                    raf.setLength(offset)
                    raf.fd.sync()
                }
                tailSha256(raf, offset)
            }
        } catch (_: EOFException) {
            return@runCatching reset()
        } catch (_: Throwable) {
            return@runCatching reset()
        }
        if (actualTail.isEmpty()) return@runCatching reset()
        if (!steppedBack && offset == meta.received && !meta.tailSha256.isNullOrEmpty() &&
            !actualTail.equals(meta.tailSha256, ignoreCase = true)
        ) {
            return@runCatching reset()
        }
        if (offset != meta.received || !actualTail.equals(meta.tailSha256, ignoreCase = true)) {
            runCatching {
                writeMetaAtomic(
                    metaPath,
                    meta.copy(received = offset, tailSha256 = actualTail, updatedAt = nowSec),
                )
            }.onFailure { return@runCatching reset() }
        }
        ResumeProbeResult(resumeKey = key, resumeOffset = offset, tailSha256 = actualTail)
    }

    fun sweepStaleResumes(
        dir: File,
        nowMs: Long = System.currentTimeMillis(),
        ttlMs: Long = FileTransferWire.RESUME_TTL_MS,
        activeKeys: Set<String> = emptySet(),
    ): Int {
        if (!dir.exists() || !dir.isDirectory) return 0
        val children = dir.listFiles() ?: return 0
        val keys = LinkedHashSet<String>()
        for (child in children) {
            val n = child.name
            if (!n.startsWith(PART_PREFIX)) continue
            val rest = n.removePrefix(PART_PREFIX)
            val key = when {
                rest.endsWith(PART_SUFFIX) -> rest.removeSuffix(PART_SUFFIX)
                rest.endsWith(META_SUFFIX) -> rest.removeSuffix(META_SUFFIX)
                else -> continue
            }
            if (FileTransferPaths.isValidHexId(key, 32)) {
                keys.add(key.lowercase(Locale.US))
            }
        }
        var removed = 0
        for (key in keys) {
            if (key in activeKeys) continue
            val part = partFile(dir, key)
            val metaPath = metaFile(dir, key)
            var latestMs = 0L
            readMeta(metaPath)?.updatedAt?.takeIf { it > 0L }?.let { sec ->
                latestMs = maxOf(latestMs, sec * 1000L)
            }
            if (part.exists()) latestMs = maxOf(latestMs, part.lastModified())
            if (metaPath.exists()) latestMs = maxOf(latestMs, metaPath.lastModified())
            if (latestMs == 0L || (nowMs - latestMs) > ttlMs) {
                var deletedAny = false
                if (part.exists() && part.delete()) deletedAny = true
                if (metaPath.exists() && metaPath.delete()) deletedAny = true
                if (deletedAny) removed++
            }
        }
        return removed
    }

    fun availableDiskSpace(dir: File): Long {
        var cur: File? = dir
        while (cur != null && !cur.exists()) {
            cur = cur.parentFile
        }
        val target = cur ?: dir
        val usable = target.usableSpace
        return if (usable > 0L) usable else Long.MAX_VALUE
    }

    fun hasCapability(caps: Collection<String>?, cap: String): Boolean {
        if (caps.isNullOrEmpty()) return false
        return caps.any { it.trim().equals(cap, ignoreCase = true) }
    }

    private fun isSymlink(file: File): Boolean = runCatching {
        Files.isSymbolicLink(file.toPath())
    }.getOrDefault(false)

    private fun ByteArray.toLowerHex(): String =
        joinToString("") { "%02x".format(it.toInt() and 0xff) }
}
