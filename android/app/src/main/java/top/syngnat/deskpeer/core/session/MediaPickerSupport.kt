package top.syngnat.deskpeer.core.session

import android.content.ContentResolver
import android.net.Uri
import android.os.Build
import android.provider.MediaStore
import android.webkit.MimeTypeMap
import top.syngnat.deskpeer.core.model.FileTransferPaths
import java.util.Locale

internal object MediaPickerSupport {
    const val MAX_BATCH_MEDIA_PICK_ITEMS = 100
    private const val MIN_MULTI_PICK_ITEMS = 2

    private val MIME_TO_EXT = mapOf(
        "image/jpeg" to "jpg",
        "image/jpg" to "jpg",
        "image/png" to "png",
        "image/webp" to "webp",
        "image/heic" to "heic",
        "image/heif" to "heif",
        "image/gif" to "gif",
        "image/bmp" to "bmp",
        "image/avif" to "avif",
        "video/mp4" to "mp4",
        "video/quicktime" to "mov",
        "video/webm" to "webm",
        "video/x-matroska" to "mkv",
        "video/3gpp" to "3gp",
        "video/3gpp2" to "3g2",
        "video/x-msvideo" to "avi",
    )

    fun clampMediaPickLimit(
        requested: Int = MAX_BATCH_MEDIA_PICK_ITEMS,
        systemMaxLimit: Int? = null,
    ): Int {
        val base = requested.coerceAtLeast(MIN_MULTI_PICK_ITEMS)
        val sysMax = systemMaxLimit?.takeIf { it >= MIN_MULTI_PICK_ITEMS } ?: return base
        return minOf(base, sysMax)
    }

    fun resolvePlatformMediaPickLimit(requested: Int = MAX_BATCH_MEDIA_PICK_ITEMS): Int {
        val systemMax = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            runCatching { MediaStore.getPickImagesMaxLimit() }.getOrNull()
        } else {
            null
        }
        return clampMediaPickLimit(requested = requested, systemMaxLimit = systemMax)
    }

    fun ensureExtensionForMime(name: String, mimeType: String?): String {
        val trimmed = name.trim()
        if (trimmed.isEmpty()) return trimmed
        val dot = trimmed.lastIndexOf('.')
        if (dot > 0 && dot < trimmed.length - 1) {
            return trimmed
        }
        val normalizedMime = mimeType?.substringBefore(';')?.trim()?.lowercase(Locale.US).orEmpty()
        if (normalizedMime.isEmpty()) return trimmed
        val ext = MIME_TO_EXT[normalizedMime]
            ?: runCatching { MimeTypeMap.getSingleton().getExtensionFromMimeType(normalizedMime) }
                .getOrNull()
                ?.trim()
                ?.trimStart('.')
                ?.lowercase(Locale.US)
                ?.takeIf { it.isNotEmpty() && it.length <= 8 && it.all { ch -> ch.isLetterOrDigit() } }
            ?: return trimmed
        return "$trimmed.$ext"
    }

    fun deduplicateBatchFileName(
        candidate: String,
        usedLowerNames: MutableSet<String>,
        fallbackPrefix: String = "file",
    ): String {
        val safeBase = runCatching { FileTransferPaths.safeName(candidate) }
            .getOrDefault("${fallbackPrefix}_${usedLowerNames.size + 1}")
        val lowerInitial = safeBase.lowercase(Locale.US)
        if (usedLowerNames.add(lowerInitial)) {
            return safeBase
        }
        val dot = safeBase.lastIndexOf('.')
        val stem = if (dot > 0 && dot < safeBase.length - 1) safeBase.substring(0, dot) else safeBase
        val ext = if (dot > 0 && dot < safeBase.length - 1) safeBase.substring(dot) else ""
        var suffix = 2
        while (true) {
            val next = "${stem}_${suffix}$ext"
            if (usedLowerNames.add(next.lowercase(Locale.US))) {
                return next
            }
            suffix++
        }
    }

    fun queryAssetSizeFallback(resolver: ContentResolver, uri: Uri, cursorSize: Long): Long {
        if (cursorSize >= 0L) return cursorSize
        return runCatching {
            resolver.openAssetFileDescriptor(uri, "r")?.use { afd ->
                afd.length.takeIf { it >= 0L } ?: -1L
            } ?: -1L
        }.getOrDefault(-1L)
    }
}
