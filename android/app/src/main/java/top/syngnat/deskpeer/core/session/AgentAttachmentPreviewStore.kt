package top.syngnat.deskpeer.core.session

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import java.util.LinkedHashMap

/**
 * 32 MiB byte-bounded LRU cache of recently uploaded/attached image bytes and
 * background-downsampled [Bitmap] tiers keyed by attachmentId / artifactId.
 */
object AgentAttachmentPreviewStore {
    const val MAX_TOTAL_BYTES = 32 * 1024 * 1024
    private const val MAX_ENTRIES = 96

    enum class PreviewTier(val maxDimensionPx: Int) {
        THUMB(384),
        FULL(1920),
    }

    private data class CachedBitmapEntry(
        val bitmap: Bitmap,
        val byteCost: Int,
    )

    private val lock = Any()
    private var totalRawBytes = 0
    private var totalBitmapBytes = 0
    private val rawCache = LinkedHashMap<String, ByteArray>(MAX_ENTRIES + 1, 0.75f, true)
    private val bitmapCache = LinkedHashMap<String, CachedBitmapEntry>(MAX_ENTRIES + 1, 0.75f, true)

    fun put(id: String, bytes: ByteArray) {
        val key = id.trim()
        if (key.isEmpty() || bytes.isEmpty() || bytes.size > MAX_TOTAL_BYTES) return
        synchronized(lock) {
            rawCache.remove(key)?.let { old ->
                totalRawBytes = (totalRawBytes - old.size).coerceAtLeast(0)
            }
            evictBitmapsForKeyLocked(key)
            rawCache[key] = bytes
            totalRawBytes += bytes.size
            trimToBudgetLocked()
        }
    }

    fun get(id: String): ByteArray? {
        val key = id.trim()
        if (key.isEmpty()) return null
        synchronized(lock) {
            return rawCache[key]
        }
    }

    fun getCachedBitmap(id: String, tier: PreviewTier): Bitmap? {
        val key = id.trim()
        if (key.isEmpty()) return null
        val compositeKey = "$key:${tier.name}"
        synchronized(lock) {
            return bitmapCache[compositeKey]?.bitmap?.takeUnless { it.isRecycled }
        }
    }

    fun decodeDownsampledBitmap(
        id: String,
        bytes: ByteArray,
        tier: PreviewTier,
    ): Bitmap? {
        val key = id.trim()
        if (key.isEmpty() || bytes.isEmpty()) return null
        getCachedBitmap(key, tier)?.let { return it }

        val decoded = runCatching {
            val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
            BitmapFactory.decodeByteArray(bytes, 0, bytes.size, bounds)
            val sampleSize = calculateInSampleSize(bounds.outWidth, bounds.outHeight, tier.maxDimensionPx)
            val opts = BitmapFactory.Options().apply {
                inSampleSize = sampleSize
                inPreferredConfig = Bitmap.Config.ARGB_8888
            }
            BitmapFactory.decodeByteArray(bytes, 0, bytes.size, opts)
        }.getOrNull() ?: return null

        val cost = runCatching { decoded.allocationByteCount }.getOrDefault(bytes.size).coerceAtLeast(1)
        if (cost <= MAX_TOTAL_BYTES) {
            val compositeKey = "$key:${tier.name}"
            synchronized(lock) {
                bitmapCache.remove(compositeKey)?.let { old ->
                    totalBitmapBytes = (totalBitmapBytes - old.byteCost).coerceAtLeast(0)
                }
                bitmapCache[compositeKey] = CachedBitmapEntry(decoded, cost)
                totalBitmapBytes += cost
                trimToBudgetLocked()
            }
        }
        return decoded
    }

    fun remove(id: String) {
        val key = id.trim()
        if (key.isEmpty()) return
        synchronized(lock) {
            rawCache.remove(key)?.let { old ->
                totalRawBytes = (totalRawBytes - old.size).coerceAtLeast(0)
            }
            evictBitmapsForKeyLocked(key)
        }
    }

    fun clear() {
        synchronized(lock) {
            rawCache.clear()
            bitmapCache.clear()
            totalRawBytes = 0
            totalBitmapBytes = 0
        }
    }

    internal fun totalBytes(): Int = synchronized(lock) {
        totalRawBytes + totalBitmapBytes
    }

    internal fun entryCount(): Int = synchronized(lock) {
        rawCache.size + bitmapCache.size
    }

    internal fun calculateInSampleSize(width: Int, height: Int, maxDim: Int): Int {
        if (width <= 0 || height <= 0 || maxDim <= 0) return 1
        var sample = 1
        val largest = maxOf(width, height)
        if (largest > maxDim) {
            val half = largest / 2
            while (half / sample >= maxDim) {
                sample *= 2
            }
        }
        return sample.coerceAtLeast(1)
    }

    private fun evictBitmapsForKeyLocked(key: String) {
        val prefix = "$key:"
        val iter = bitmapCache.entries.iterator()
        while (iter.hasNext()) {
            val entry = iter.next()
            if (entry.key.startsWith(prefix)) {
                totalBitmapBytes = (totalBitmapBytes - entry.value.byteCost).coerceAtLeast(0)
                iter.remove()
            }
        }
    }

    private fun trimToBudgetLocked() {
        while ((totalRawBytes + totalBitmapBytes > MAX_TOTAL_BYTES || bitmapCache.size > MAX_ENTRIES) && bitmapCache.isNotEmpty()) {
            val iter = bitmapCache.entries.iterator()
            val eldest = iter.next()
            totalBitmapBytes = (totalBitmapBytes - eldest.value.byteCost).coerceAtLeast(0)
            iter.remove()
        }
        while ((totalRawBytes + totalBitmapBytes > MAX_TOTAL_BYTES || rawCache.size > MAX_ENTRIES) && rawCache.isNotEmpty()) {
            val iter = rawCache.entries.iterator()
            val eldest = iter.next()
            totalRawBytes = (totalRawBytes - eldest.value.size).coerceAtLeast(0)
            val removedKey = eldest.key
            iter.remove()
            evictBitmapsForKeyLocked(removedKey)
        }
    }
}
