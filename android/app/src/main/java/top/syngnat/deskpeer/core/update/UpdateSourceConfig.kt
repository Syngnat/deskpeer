package top.syngnat.deskpeer.core.update

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.withContext
import java.net.InetSocketAddress
import java.net.Socket
import java.net.URI

enum class UpdateSourceMode(val wireValue: String) {
    AUTO("auto"),
    MIRROR("mirror"),
    GITHUB("github"),
    ;

    companion object {
        fun fromWire(raw: String?): UpdateSourceMode = when (raw?.trim()?.lowercase()) {
            "mirror" -> MIRROR
            "github" -> GITHUB
            else -> AUTO
        }
    }
}

data class UpdateSourceProbeResult(
    val configured: Boolean,
    val reachable: Boolean,
    val rttMs: Int? = null,
    val error: String? = null,
)

data class UpdateSourceProbeSummary(
    val mirror: UpdateSourceProbeResult,
    val github: UpdateSourceProbeResult,
)

object UpdateMirrorPolicy {
    const val GITHUB_PROBE_HOST = "github.com"
    const val GITHUB_PROBE_PORT = 443
    const val DEFAULT_PROBE_TIMEOUT_MS = 3000

    fun normalizeMirrorBase(raw: String?): String = raw.orEmpty().trim().trimEnd('/')

    /**
     * Rewrites legacy draft `untagged-<hash>` release URLs emitted before a GitHub
     * release is published into canonical `/releases/download/<tag>/<asset>` or
     * `/releases/tag/<tag>` URLs so both the Shenzhen mirror and GitHub resolve them.
     */
    fun canonicalizeReleaseUrl(rawUrl: String, tagName: String): String {
        val clean = rawUrl.trim()
        val cleanTag = tagName.trim()
        if (clean.isEmpty() || cleanTag.isEmpty() || cleanTag.startsWith("untagged-") ||
            cleanTag.contains('/') || cleanTag.contains("..")
        ) {
            return clean
        }
        val uri = runCatching { URI(clean) }.getOrNull() ?: return clean
        if (!uri.scheme.equals("https", ignoreCase = true) || !uri.host.equals("github.com", ignoreCase = true)) {
            return clean
        }
        val segments = uri.rawPath.orEmpty().trimStart('/').split('/')
        if (segments.size < 4 || !segments[0].equals("Syngnat", ignoreCase = true)) {
            return clean
        }
        val repo = segments[1].lowercase()
        if ((repo != "deskpeer" && repo != "deskpeer-updates") || segments[2] != "releases") {
            return clean
        }
        return when {
            segments.size >= 5 && segments[3] == "download" && segments[4].startsWith("untagged-") -> {
                val tail = segments.drop(5).joinToString("/")
                "https://github.com/${segments[0]}/${segments[1]}/releases/download/$cleanTag/$tail"
            }
            segments.size >= 5 && segments[3] == "tag" && segments[4].startsWith("untagged-") -> {
                "https://github.com/${segments[0]}/${segments[1]}/releases/tag/$cleanTag"
            }
            else -> clean
        }
    }

    /**
     * Reports whether [rawUrl] targets the configured domestic mirror host.
     */
    fun isMirrorUrl(rawUrl: String, mirrorBase: String): Boolean {
        val base = normalizeMirrorBase(mirrorBase)
        if (base.isEmpty()) return false
        val targetUri = runCatching { URI(rawUrl.trim()) }.getOrNull() ?: return false
        val baseUri = runCatching { URI(base) }.getOrNull() ?: return false
        val targetHost = targetUri.host ?: return false
        val baseHost = baseUri.host ?: return false
        if (!targetUri.scheme.equals(baseUri.scheme, ignoreCase = true)) return false
        if (!targetHost.equals(baseHost, ignoreCase = true)) return false
        val targetPort = if (targetUri.port in 1..65535) targetUri.port else if (targetUri.scheme.equals("http", ignoreCase = true)) 80 else 443
        val basePort = if (baseUri.port in 1..65535) baseUri.port else if (baseUri.scheme.equals("http", ignoreCase = true)) 80 else 443
        return targetPort == basePort
    }

    /**
     * Rewrites a DeskPeer GitHub Releases download URL onto the configured mirror host
     * while preserving the exact path layout. Non-DeskPeer URLs return null.
     */
    fun mirrorUrl(rawUrl: String, mirrorBase: String): String? {
        val base = normalizeMirrorBase(mirrorBase)
        if (base.isEmpty()) return null
        val uri = runCatching { URI(rawUrl.trim()) }.getOrNull() ?: return null
        if (!uri.scheme.equals("https", ignoreCase = true)) return null
        if (!uri.host.equals("github.com", ignoreCase = true)) return null
        val path = uri.rawPath.orEmpty()
        val segments = path.trimStart('/').split('/')
        if (segments.size < 4) return null
        if (!segments[0].equals("Syngnat", ignoreCase = true)) return null
        val repo = segments[1].lowercase()
        if (repo != "deskpeer" && repo != "deskpeer-updates") return null
        if (segments[2] != "releases") return null
        return base + path
    }

    fun mobileManifestUrl(repo: String, mirrorBase: String): String? {
        val base = normalizeMirrorBase(mirrorBase)
        val cleanRepo = repo.trim().trim('/')
        if (base.isEmpty() || cleanRepo.isEmpty()) return null
        return "$base/$cleanRepo/releases/latest/download/mobile-release.json"
    }

    /**
     * Returns download URLs to attempt in priority order for [rawUrl] under [mode].
     * - AUTO: Shenzhen mirror first (when configured), then GitHub fallback.
     * - MIRROR: Shenzhen mirror only (empty when mirrorBase is unconfigured).
     * - GITHUB: GitHub only.
     */
    fun assetDownloadCandidates(rawUrl: String, mirrorBase: String, mode: UpdateSourceMode): List<String> {
        val clean = rawUrl.trim()
        if (clean.isEmpty()) return emptyList()
        return when (mode) {
            UpdateSourceMode.GITHUB -> listOf(clean)
            UpdateSourceMode.MIRROR -> {
                val mirrored = mirrorUrl(clean, mirrorBase)
                if (mirrored != null) listOf(mirrored) else emptyList()
            }
            UpdateSourceMode.AUTO -> {
                val mirrored = mirrorUrl(clean, mirrorBase)
                if (mirrored != null && mirrored != clean) listOf(mirrored, clean) else listOf(clean)
            }
        }
    }

    fun parseDialHostPort(mirrorBase: String): Pair<String, Int>? {
        val base = normalizeMirrorBase(mirrorBase)
        if (base.isEmpty()) return null
        val uri = runCatching { URI(base) }.getOrNull() ?: return null
        val host = uri.host?.trim()?.takeIf { it.isNotEmpty() } ?: return null
        val port = when {
            uri.port in 1..65535 -> uri.port
            uri.scheme.equals("http", ignoreCase = true) -> 80
            else -> 443
        }
        return host to port
    }

    suspend fun probeSources(
        mirrorBase: String,
        timeoutMs: Int = DEFAULT_PROBE_TIMEOUT_MS,
        tcpDial: (host: String, port: Int, timeoutMs: Int) -> Int = ::defaultTcpConnectRttMs,
    ): UpdateSourceProbeSummary = withContext(Dispatchers.IO) {
        coroutineScope {
            val mirrorEndpoint = parseDialHostPort(mirrorBase)
            val mirrorDeferred = async {
                if (mirrorEndpoint == null) {
                    UpdateSourceProbeResult(configured = false, reachable = false)
                } else {
                    probeSingle(mirrorEndpoint.first, mirrorEndpoint.second, timeoutMs, tcpDial)
                }
            }
            val githubDeferred = async {
                probeSingle(GITHUB_PROBE_HOST, GITHUB_PROBE_PORT, timeoutMs, tcpDial)
            }
            UpdateSourceProbeSummary(
                mirror = mirrorDeferred.await(),
                github = githubDeferred.await(),
            )
        }
    }

    private fun probeSingle(
        host: String,
        port: Int,
        timeoutMs: Int,
        tcpDial: (String, Int, Int) -> Int,
    ): UpdateSourceProbeResult = try {
        val rtt = tcpDial(host, port, timeoutMs).coerceAtLeast(1)
        UpdateSourceProbeResult(configured = true, reachable = true, rttMs = rtt)
    } catch (err: Throwable) {
        UpdateSourceProbeResult(
            configured = true,
            reachable = false,
            error = err.message ?: err.javaClass.simpleName,
        )
    }

    private fun defaultTcpConnectRttMs(host: String, port: Int, timeoutMs: Int): Int {
        val started = System.nanoTime()
        Socket().use { socket ->
            socket.connect(InetSocketAddress(host, port), timeoutMs)
        }
        return ((System.nanoTime() - started) / 1_000_000L).toInt().coerceAtLeast(1)
    }
}
