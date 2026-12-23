package top.syngnat.deskpeer.core.session

import org.webrtc.RtpCapabilities
import kotlin.math.roundToInt

enum class VideoCodec(val wireValue: String, val transport: String) {
    AUTO("auto", ""),
    HEVC("hevc", "hevc-rtp"),
    AV1("av1", "av1-rtp"),
    H264("h264", "h264-rtp"),
    VP9("vp9", "vp9-rtp"),
    VP8("vp8", "vp8-rtp");

    val isRtp: Boolean
        get() = this != AUTO

    val hudLabel: String
        get() = if (this == AUTO) "—" else name

    companion object {
        fun fromWire(value: String?): VideoCodec? {
            val normalized = value?.trim()?.lowercase() ?: return null
            if (normalized.isEmpty()) return null
            entries.firstOrNull { it.wireValue == normalized }?.let { return it }
            return when (normalized) {
                "h265", "h.265" -> HEVC
                "h.264", "avc" -> H264
                else -> null
            }
        }

        fun fromTransport(value: String?): VideoCodec? = entries.firstOrNull {
            it.transport.isNotEmpty() && it.transport.equals(value?.trim(), ignoreCase = true)
        }

        fun fromRtpName(value: String?): VideoCodec? {
            val normalized = value
                ?.trim()
                ?.removePrefix("video/")
                ?.removePrefix("VIDEO/")
                ?.substringAfter('/')
                ?.uppercase()
                ?: return null
            return when (normalized) {
                "HEVC", "H265", "H.265" -> HEVC
                "AV1", "AV1X" -> AV1
                "H264", "H.264", "AVC" -> H264
                "VP9" -> VP9
                "VP8" -> VP8
                else -> null
            }
        }
    }
}

fun videoCodecNegotiationOrder(
    local: Collection<VideoCodec>,
    remote: Collection<VideoCodec>,
): List<VideoCodec> {
    val localSet = local.toSet()
    val remoteSet = remote.toSet()
    return listOf(VideoCodec.HEVC, VideoCodec.AV1, VideoCodec.H264, VideoCodec.VP9, VideoCodec.VP8)
        .filter { it in localSet && it in remoteSet }
}

fun automaticVideoCodec(negotiated: Collection<VideoCodec>): VideoCodec? {
    // Prefer HEVC -> AV1 -> H264 -> VP9 -> VP8 automatically when mutually supported.
    return when {
        VideoCodec.HEVC in negotiated -> VideoCodec.HEVC
        VideoCodec.AV1 in negotiated -> VideoCodec.AV1
        VideoCodec.H264 in negotiated -> VideoCodec.H264
        VideoCodec.VP9 in negotiated -> VideoCodec.VP9
        VideoCodec.VP8 in negotiated -> VideoCodec.VP8
        else -> null
    }
}

/**
 * Resolves the codec wire value to include in an outgoing `video.settings` control message.
 * When the user selected [VideoCodec.AUTO] and no explicit override is passed, always send
 * `"auto"` so the host's hardware-aware auto selector (`autoVideoCodecForHost`) remains in charge
 * instead of pinning the previously active RTP codec.
 */
fun resolveOutgoingVideoSettingsCodec(
    codecOverride: VideoCodec?,
    preferredCodec: VideoCodec,
): VideoCodec = codecOverride ?: preferredCodec

data class AutoVideoStatusDecision(
    val activateCodec: VideoCodec,
    val preserveAutoPreference: Boolean,
    val emitFallbackWarning: Boolean,
    val sendCodecOverride: VideoCodec?,
)

/**
 * Resolves how an Auto-mode controller should react to the host's `video.status` codec report.
 * Mirrors Desktop (`session_controller.go`): trust the host-selected codec (e.g. VP9 on hosts
 * without AV1 hardware encoding), preserve the AUTO preference, never force-override back to AV1,
 * and never display a false fallback warning.
 */
fun resolveAutoVideoStatusDecision(
    reported: VideoCodec,
    negotiated: Collection<VideoCodec>,
): AutoVideoStatusDecision? {
    if (!reported.isRtp) return null
    if (negotiated.isNotEmpty() && reported !in negotiated && automaticVideoCodec(negotiated) == null) {
        return null
    }
    return AutoVideoStatusDecision(
        activateCodec = reported,
        preserveAutoPreference = true,
        emitFallbackWarning = false,
        sendCodecOverride = null,
    )
}

internal const val WEBRTC_ZERO_PLAYOUT_DELAY_FIELD_TRIAL =
    "WebRTC-ZeroPlayoutDelay/min_pacing:0ms,max_decode_queue_size:4/"

internal fun shouldInitializeEglBaseForSession(videoFree: Boolean, mode: DecoderMode): Boolean {
    // Video sessions always require EglBase for the OpenGL renderer surface regardless of
    // DecoderMode (HARDWARE, AUTO, or SOFTWARE / AUTO software fallback).
    @Suppress("UNUSED_PARAMETER")
    val ignored = mode
    return !videoFree
}

internal fun computeScaledVideoWidth(nativeWidth: Int, nativeHeight: Int, targetHeight: Int): Int {
    if (nativeWidth <= 0 || nativeHeight <= 0 || targetHeight <= 0) return 2
    val rawWidth = (nativeWidth.toDouble() * targetHeight / nativeHeight).roundToInt()
    return (rawWidth and 1.inv()).coerceAtLeast(2)
}

fun nextVideoCodecFallback(active: VideoCodec, negotiated: Collection<VideoCodec>): VideoCodec? {
    return when (active) {
        VideoCodec.HEVC -> when {
            VideoCodec.AV1 in negotiated -> VideoCodec.AV1
            VideoCodec.H264 in negotiated -> VideoCodec.H264
            VideoCodec.VP9 in negotiated -> VideoCodec.VP9
            VideoCodec.VP8 in negotiated -> VideoCodec.VP8
            else -> null
        }
        VideoCodec.AV1 -> when {
            VideoCodec.H264 in negotiated -> VideoCodec.H264
            VideoCodec.VP9 in negotiated -> VideoCodec.VP9
            VideoCodec.VP8 in negotiated -> VideoCodec.VP8
            else -> null
        }
        VideoCodec.H264 -> when {
            VideoCodec.VP9 in negotiated -> VideoCodec.VP9
            VideoCodec.VP8 in negotiated -> VideoCodec.VP8
            else -> null
        }
        VideoCodec.VP9 -> {
            if (VideoCodec.VP8 in negotiated) VideoCodec.VP8 else null
        }
        else -> null
    }
}

internal val SUPPORTED_VIDEO_FPS_OPTIONS = listOf(30, 60, 90, 120)

internal fun normalizeVideoFps(fps: Int): Int =
    if (fps in SUPPORTED_VIDEO_FPS_OPTIONS) fps else 60

internal fun videoFirstFrameWatchdogTimeoutMs(codec: VideoCodec): Long = when (codec) {
    VideoCodec.AV1 -> 17_000L
    VideoCodec.HEVC, VideoCodec.H264, VideoCodec.VP9, VideoCodec.VP8, VideoCodec.AUTO -> 12_000L
}

internal fun shouldIgnoreStalePendingCodecStatus(
    reported: VideoCodec,
    pending: VideoCodec?,
    previous: VideoCodec?,
    statusCodecs: Collection<VideoCodec>,
    elapsedMs: Long,
    windowMs: Long = 1_500L,
): Boolean {
    if (pending == null || previous == null) return false
    if (reported != previous) return false
    if (elapsedMs !in 0L..windowMs) return false
    return statusCodecs.isEmpty() || pending in statusCodecs
}

fun videoCodecPreferences(
    primary: List<RtpCapabilities.CodecCapability>,
    all: List<RtpCapabilities.CodecCapability>,
): List<RtpCapabilities.CodecCapability> {
    if (primary.isEmpty()) return emptyList()
    val primaryPayloadTypes = primary.map { it.preferredPayloadType }.toSet()
    val rtx = all.filter { capability ->
        capability.name?.equals("RTX", ignoreCase = true) == true &&
            capability.parameters?.get("apt")?.toIntOrNull() in primaryPayloadTypes
    }
    return primary + rtx
}

fun videoCodecPreferenceAttempts(
    primary: List<RtpCapabilities.CodecCapability>,
    all: List<RtpCapabilities.CodecCapability>,
): List<List<RtpCapabilities.CodecCapability>> {
    if (primary.isEmpty()) return emptyList()
    val withRtx = videoCodecPreferences(primary, all)
    val attempts = mutableListOf(withRtx)
    if (primary.size < withRtx.size) {
        attempts += primary
    }
    if (primary.size > 1) {
        attempts += listOf(primary.first())
    }
    return attempts
}

enum class VideoCodecFailureReason {
    REMOTE_EMPTY,
    LOCAL_EMPTY,
    NO_OVERLAP,
    TRANSCEIVER_FAILED,
}

fun diagnoseVideoCodecFailure(
    local: Collection<VideoCodec>,
    remote: Collection<VideoCodec>,
    negotiated: Collection<VideoCodec>,
): VideoCodecFailureReason = when {
    remote.isEmpty() -> VideoCodecFailureReason.REMOTE_EMPTY
    local.isEmpty() -> VideoCodecFailureReason.LOCAL_EMPTY
    negotiated.isEmpty() -> VideoCodecFailureReason.NO_OVERLAP
    else -> VideoCodecFailureReason.TRANSCEIVER_FAILED
}

fun formatVideoCodecSummary(
    codecs: Collection<VideoCodec>,
    emptyLabel: String,
): String {
    val names = codecs.filter { it.isRtp }.distinct().map { it.name }
    return if (names.isEmpty()) emptyLabel else names.joinToString("/")
}

fun selectIceUrls(urls: List<String>, forceTurn: Boolean): List<String> {
    val selected = urls.filter { url ->
        val value = url.trim().lowercase()
        if (forceTurn) {
            value.startsWith("turn:") || value.startsWith("turns:")
        } else {
            value.startsWith("stun:") || value.startsWith("stuns:")
        }
    }.toMutableList()
    if (!forceTurn) {
        val hasUdpStun = selected.any { it.trim().lowercase().startsWith("stun:") }
        if (!hasUdpStun) {
            selected.firstOrNull { it.trim().lowercase().startsWith("stuns:") }?.let { stuns ->
                val hostPort = stuns.trim().substring(6).substringBefore('?')
                extractIceHost(hostPort)?.takeIf { it.isNotEmpty() }?.let { host ->
                    selected += "stun:$host:3478"
                }
            }
        }
        if (selected.isEmpty()) {
            stunUrlFromTurn(urls)?.let { selected += it }
        }
    }
    return selected
}

private const val FALLBACK_PUBLIC_STUN_URL = "stun:stun.chat.bilibili.com:3478"
private const val DEFAULT_P2P_PUNCH_GRACE_MS = 18_000L

fun p2pIceServerUrls(urls: List<String>, forceTurn: Boolean): List<String> {
    val selected = selectIceUrls(urls, forceTurn).toMutableList()
    if (!forceTurn && selected.isEmpty() && !isLoopbackOnlyIceUrls(urls)) {
        selected += FALLBACK_PUBLIC_STUN_URL
    }
    return selected
}

fun remainingP2PPunchGraceMs(
    forceTurn: Boolean,
    everConnected: Boolean,
    remoteAnswerAtMs: Long,
    nowMs: Long,
    graceMs: Long = DEFAULT_P2P_PUNCH_GRACE_MS,
): Long {
    if (forceTurn || everConnected || remoteAnswerAtMs <= 0L) return 0L
    return (graceMs - (nowMs - remoteAnswerAtMs)).coerceAtLeast(0L)
}

private fun isLoopbackOnlyIceUrls(urls: List<String>): Boolean {
    if (urls.isEmpty()) return false
    return urls.all { raw ->
        val trimmed = raw.trim()
        val schemeIdx = trimmed.indexOf(':')
        if (schemeIdx < 0) return@all false
        val rest = trimmed.substring(schemeIdx + 1).substringBefore('?')
        val host = extractIceHost(rest)?.removePrefix("[")?.removeSuffix("]")?.lowercase() ?: return@all false
        host == "localhost" || host == "::1" || host.startsWith("127.")
    }
}

private fun stunUrlFromTurn(urls: List<String>): String? {
    for (raw in urls) {
        val value = raw.trim()
        val lower = value.lowercase()
        val rest = when {
            lower.startsWith("turns:") -> value.substring("turns:".length)
            lower.startsWith("turn:") -> value.substring("turn:".length)
            else -> continue
        }
        val hostPort = rest.substringBefore('?')
        val host = extractIceHost(hostPort)?.takeIf { it.isNotEmpty() } ?: continue
        val stunHost = if (isIpLiteral(host)) {
            host
        } else {
            val lowerHost = host.lowercase()
            if (lowerHost.startsWith("stun.")) host else "stun." + lowerHost.removePrefix("turn.")
        }
        return "stun:$stunHost:3478"
    }
    return null
}

private fun isIpLiteral(host: String): Boolean {
    if (host.startsWith("[") && host.endsWith("]")) return true
    if (':' in host) return true
    val parts = host.split('.')
    if (parts.size != 4) return false
    return parts.all { part ->
        part.isNotEmpty() && part.all { it.isDigit() } && (part.toIntOrNull() ?: -1) in 0..255
    }
}

private fun extractIceHost(hostPort: String): String? {
    val trimmed = hostPort.trim()
    if (trimmed.isEmpty()) return null
    if (trimmed.startsWith("[")) {
        val end = trimmed.indexOf(']')
        if (end <= 1) return null
        return trimmed.substring(0, end + 1)
    }
    val colon = trimmed.indexOf(':')
    if (colon < 0) return trimmed
    if (trimmed.indexOf(':', colon + 1) >= 0) return null
    return trimmed.substring(0, colon).takeIf { it.isNotEmpty() }
}

fun isTurnIceUrl(url: String): Boolean {
    val value = url.trim().lowercase()
    return value.startsWith("turn:") || value.startsWith("turns:")
}

fun isFakeIpIceCandidate(candidate: String): Boolean {
    val tokens = candidate.trim().split(Regex("\\s+"))
    if (tokens.size <= 4) return false
    val parts = tokens[4].split('.')
    if (parts.size != 4) return false
    val octets = parts.map { it.toIntOrNull() ?: return false }
    if (octets.any { it !in 0..255 }) return false
    return octets[0] == 198 && (octets[1] == 18 || octets[1] == 19)
}

fun isLoopbackOrUnspecifiedIceCandidate(candidate: String): Boolean {
    val tokens = candidate.trim().split(Regex("\\s+"))
    if (tokens.size <= 4) return false
    val host = tokens[4].removePrefix("[").removeSuffix("]").substringBefore('%').lowercase()
    if (host == "::1" || host == "::" || host == "0:0:0:0:0:0:0:1" || host == "0:0:0:0:0:0:0:0") {
        return true
    }
    val parts = host.split('.')
    if (parts.size != 4) return false
    val octets = parts.map { it.toIntOrNull() ?: return false }
    if (octets.any { it !in 0..255 }) return false
    return octets[0] == 127 || octets.all { it == 0 }
}

fun isIceCandidateAllowed(candidate: String, forceTurn: Boolean): Boolean {
    if (isFakeIpIceCandidate(candidate) || isLoopbackOrUnspecifiedIceCandidate(candidate)) return false
    if (IceIpv6Policy.isDisallowedIpv6Candidate(candidate)) return false
    val isRelay = candidate.lowercase().contains(" typ relay")
    return if (forceTurn) isRelay else !isRelay
}

/**
 * Filters an incoming remote trickle ICE candidate. When `forceTurn` is true,
 * local gathering is strictly `IceTransportsType.RELAY`, so remote host/srflx/relay
 * candidates are all allowed to form single-leg TURN pairs (local relay <-> remote srflx)
 * with relay <-> relay as fallback.
 */
fun isRemoteIceCandidateAllowed(candidate: String, forceTurn: Boolean): Boolean {
    if (isFakeIpIceCandidate(candidate) || isLoopbackOrUnspecifiedIceCandidate(candidate)) return false
    if (IceIpv6Policy.isDisallowedIpv6Candidate(candidate)) return false
    val isRelay = candidate.lowercase().contains(" typ relay")
    return if (forceTurn) true else !isRelay
}

/**
 * Returns true when the host explicitly reported transient desktop/capture
 * unavailability (e.g. Windows lock screen, display waking from sleep, or UAC
 * transition), so the client codec watchdog waits instead of switching codecs.
 */
fun shouldDeferCodecStallWatchdog(transientDesktopWarningActive: Boolean): Boolean =
    transientDesktopWarningActive

data class HostCodecRecommendation(
    val activeCodec: VideoCodec,
    val hostUsesSoftwareEncoding: Boolean,
    val localUsesSoftwareDecode: Boolean,
)

fun isHostHardwareEncoded(
    codec: VideoCodec,
    remoteHardwareEncoders: Collection<VideoCodec>,
): Pair<Boolean, Boolean> {
    if (!codec.isRtp) return false to false
    if (remoteHardwareEncoders.isNotEmpty()) {
        return (codec in remoteHardwareEncoders) to true
    }
    return when (codec) {
        VideoCodec.HEVC, VideoCodec.H264 -> true to true
        VideoCodec.VP9, VideoCodec.VP8 -> false to true
        VideoCodec.AV1, VideoCodec.AUTO -> false to false
    }
}

fun resolveHostCodecRecommendation(
    selectedCodec: VideoCodec,
    activeCodec: VideoCodec,
    negotiatedCodecs: Collection<VideoCodec>,
    remoteHardwareEncoders: Collection<VideoCodec>,
    localHardwareDecodeCodecs: Set<VideoCodec>,
): HostCodecRecommendation? {
    val target = if (selectedCodec.isRtp) selectedCodec else activeCodec
    if (!target.isRtp || target == VideoCodec.HEVC) return null
    if (VideoCodec.HEVC !in negotiatedCodecs) return null
    val (hevcHw, hevcKnown) = isHostHardwareEncoded(VideoCodec.HEVC, remoteHardwareEncoders)
    if (hevcKnown && !hevcHw) return null

    val (targetHw, targetKnown) = isHostHardwareEncoded(target, remoteHardwareEncoders)
    val hostSoft = targetKnown && !targetHw
    val localSoft = target == VideoCodec.AV1 &&
        localHardwareDecodeCodecs.isNotEmpty() &&
        VideoCodec.AV1 !in localHardwareDecodeCodecs
    if (!hostSoft && !localSoft) return null

    return HostCodecRecommendation(
        activeCodec = target,
        hostUsesSoftwareEncoding = hostSoft,
        localUsesSoftwareDecode = localSoft,
    )
}
