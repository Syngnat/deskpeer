package top.syngnat.deskpeer.core.update

import androidx.annotation.StringRes
import top.syngnat.deskpeer.BuildConfig
import top.syngnat.deskpeer.R

enum class UpdateErrorCategory {
    DEV_BUILD,
    TIMEOUT,
    PROXY,
    DNS_OFFLINE,
    TLS_CERT,
    CONNECTION_RESET,
    RATE_LIMIT_HTTP,
    CHECKSUM,
    SIGNATURE,
    STORAGE,
    INSTALL,
    NO_RELEASE,
    UNKNOWN,
}

data class UpdateErrorGuide(
    val category: UpdateErrorCategory,
    @get:StringRes val titleRes: Int,
    @get:StringRes val summaryRes: Int,
    val stepResIds: List<Int>,
    val technicalDetail: String = "",
    val canResume: Boolean = false,
    val showRetry: Boolean = true,
    val showGitHubDownload: Boolean = true,
)

private val HTTP_ERROR_CODE_REGEX = Regex(
    """(?:\bhttp\s*(403|429|5\d{2})\b|(?:request failed|manifest failed|status|code)\s*[:=]\s*(403|429|5\d{2})\b)""",
    RegexOption.IGNORE_CASE,
)

private const val MAX_TECH_DETAIL_CHARS = 280

/**
 * Formats a compact, human-inspectable technical detail string from a throwable cause chain
 * so bug reports keep actionable diagnostics without overwhelming mobile UI.
 */
fun formatUpdateErrorDetail(throwable: Throwable?): String {
    if (throwable == null) return ""
    val parts = mutableListOf<String>()
    var current: Throwable? = throwable
    var depth = 0
    while (current != null && depth < 4) {
        val typeName = current::class.java.simpleName.orEmpty()
        val msg = current.message?.trim().orEmpty().replace(Regex("\\s+"), " ")
        val entry = when {
            typeName == "UpdateException" && msg.isNotEmpty() -> msg
            typeName.isNotEmpty() && msg.isNotEmpty() -> "$typeName: $msg"
            msg.isNotEmpty() -> msg
            typeName.isNotEmpty() -> typeName
            else -> ""
        }
        if (entry.isNotEmpty() && parts.none { it.contains(entry, ignoreCase = true) }) {
            parts += entry
        }
        current = current.cause?.takeIf { it !== current }
        depth++
    }
    val combined = parts.joinToString(" | ")
    return if (combined.length > MAX_TECH_DETAIL_CHARS) {
        combined.take(MAX_TECH_DETAIL_CHARS - 1).trimEnd() + "…"
    } else {
        combined
    }
}

/**
 * Resolves a safe GitHub Releases URL for manual APK download fallback.
 */
fun buildUpdateReleasesUrl(
    releaseUrl: String? = null,
    repo: String = BuildConfig.UPDATE_REPO,
): String {
    val trimmed = releaseUrl?.trim().orEmpty()
    if (trimmed.startsWith("https://github.com/")) {
        return trimmed
    }
    val safeRepo = repo.trim().trim('/').ifEmpty { "Syngnat/deskpeer" }
    return "https://github.com/$safeRepo/releases/latest"
}

/**
 * Classifies an update failure into a localized diagnostic guide with cause title,
 * explanation, numbered resolution steps, and preserved compact technical detail.
 */
fun classifyUpdateError(
    error: UpdateError,
    rawDetail: String? = null,
    hasAvailableRelease: Boolean = false,
    sourceMode: UpdateSourceMode = UpdateSourceMode.GITHUB,
): UpdateErrorGuide {
    val detail = rawDetail?.trim().orEmpty()
    val category = detectUpdateErrorCategory(error, detail)
    return guideForCategory(category, detail, hasAvailableRelease, sourceMode)
}

internal fun detectUpdateErrorCategory(
    error: UpdateError,
    rawDetail: String,
): UpdateErrorCategory {
    when (error) {
        UpdateError.DEV_BUILD -> return UpdateErrorCategory.DEV_BUILD
        UpdateError.SIGNATURE -> return UpdateErrorCategory.SIGNATURE
        UpdateError.CHECKSUM -> return UpdateErrorCategory.CHECKSUM
        UpdateError.NO_RELEASE -> return UpdateErrorCategory.NO_RELEASE
        else -> Unit
    }

    val lower = rawDetail.lowercase()
    if (lower.isNotEmpty()) {
        if (matchesStorageOrPermission(lower)) return UpdateErrorCategory.STORAGE
        if (matchesProxy(lower)) return UpdateErrorCategory.PROXY
        if (matchesRateLimitOrHttp(lower)) return UpdateErrorCategory.RATE_LIMIT_HTTP
        if (matchesTimeout(lower)) return UpdateErrorCategory.TIMEOUT
        if (matchesDnsOrOffline(lower)) return UpdateErrorCategory.DNS_OFFLINE
        if (matchesTlsCertificate(lower)) return UpdateErrorCategory.TLS_CERT
        if (matchesSignature(lower)) return UpdateErrorCategory.SIGNATURE
        if (matchesChecksumOrIntegrity(lower)) return UpdateErrorCategory.CHECKSUM
        if (matchesConnectionInterrupted(lower)) return UpdateErrorCategory.CONNECTION_RESET
    }

    return when (error) {
        UpdateError.INSTALL -> UpdateErrorCategory.INSTALL
        UpdateError.NETWORK -> UpdateErrorCategory.CONNECTION_RESET
        else -> UpdateErrorCategory.UNKNOWN
    }
}

private fun guideForCategory(
    category: UpdateErrorCategory,
    detail: String,
    hasAvailableRelease: Boolean,
    sourceMode: UpdateSourceMode,
): UpdateErrorGuide = when (category) {
    UpdateErrorCategory.DEV_BUILD -> UpdateErrorGuide(
        category = category,
        titleRes = R.string.update_err_dev_title,
        summaryRes = R.string.update_err_dev_summary,
        stepResIds = listOf(R.string.update_err_dev_step_1),
        technicalDetail = detail,
        canResume = false,
        showRetry = false,
        showGitHubDownload = true,
    )

    UpdateErrorCategory.TIMEOUT -> UpdateErrorGuide(
        category = category,
        titleRes = when (sourceMode) {
            UpdateSourceMode.MIRROR -> R.string.update_err_mirror_timeout_title
            UpdateSourceMode.AUTO -> R.string.update_err_auto_timeout_title
            UpdateSourceMode.GITHUB -> R.string.update_err_timeout_title
        },
        summaryRes = when (sourceMode) {
            UpdateSourceMode.MIRROR -> R.string.update_err_mirror_timeout_summary
            UpdateSourceMode.AUTO -> R.string.update_err_auto_timeout_summary
            UpdateSourceMode.GITHUB -> R.string.update_err_timeout_summary
        },
        stepResIds = listOf(
            if (sourceMode == UpdateSourceMode.MIRROR) {
                R.string.update_err_mirror_step_switch_source
            } else if (hasAvailableRelease) {
                R.string.update_err_timeout_step_1_resume
            } else {
                R.string.update_err_timeout_step_1_check
            },
            R.string.update_err_step_github_manual,
        ),
        technicalDetail = detail,
        canResume = hasAvailableRelease,
    )

    UpdateErrorCategory.PROXY -> UpdateErrorGuide(
        category = category,
        titleRes = R.string.update_err_proxy_title,
        summaryRes = R.string.update_err_proxy_summary,
        stepResIds = listOf(
            R.string.update_err_proxy_step_1,
            R.string.update_err_step_github_manual,
        ),
        technicalDetail = detail,
        canResume = hasAvailableRelease,
    )

    UpdateErrorCategory.DNS_OFFLINE -> UpdateErrorGuide(
        category = category,
        titleRes = when (sourceMode) {
            UpdateSourceMode.MIRROR -> R.string.update_err_mirror_dns_title
            UpdateSourceMode.AUTO -> R.string.update_err_auto_dns_title
            UpdateSourceMode.GITHUB -> R.string.update_err_dns_title
        },
        summaryRes = when (sourceMode) {
            UpdateSourceMode.MIRROR -> R.string.update_err_mirror_dns_summary
            UpdateSourceMode.AUTO -> R.string.update_err_auto_dns_summary
            UpdateSourceMode.GITHUB -> R.string.update_err_dns_summary
        },
        stepResIds = listOf(
            if (sourceMode == UpdateSourceMode.MIRROR) R.string.update_err_mirror_step_switch_source else R.string.update_err_dns_step_1,
            R.string.update_err_step_github_manual,
        ),
        technicalDetail = detail,
        canResume = hasAvailableRelease,
    )

    UpdateErrorCategory.TLS_CERT -> UpdateErrorGuide(
        category = category,
        titleRes = R.string.update_err_tls_title,
        summaryRes = when (sourceMode) {
            UpdateSourceMode.MIRROR -> R.string.update_err_mirror_tls_summary
            UpdateSourceMode.AUTO -> R.string.update_err_auto_tls_summary
            UpdateSourceMode.GITHUB -> R.string.update_err_tls_summary
        },
        stepResIds = listOf(
            R.string.update_err_tls_step_1,
            R.string.update_err_tls_step_2,
        ),
        technicalDetail = detail,
        canResume = hasAvailableRelease,
    )

    UpdateErrorCategory.CONNECTION_RESET -> UpdateErrorGuide(
        category = category,
        titleRes = when (sourceMode) {
            UpdateSourceMode.MIRROR -> R.string.update_err_mirror_reset_title
            UpdateSourceMode.AUTO -> R.string.update_err_auto_reset_title
            UpdateSourceMode.GITHUB -> R.string.update_err_reset_title
        },
        summaryRes = if (hasAvailableRelease) {
            R.string.update_err_reset_summary_download
        } else {
            when (sourceMode) {
                UpdateSourceMode.MIRROR -> R.string.update_err_mirror_reset_summary_check
                UpdateSourceMode.AUTO -> R.string.update_err_auto_reset_summary_check
                UpdateSourceMode.GITHUB -> R.string.update_err_reset_summary_check
            }
        },
        stepResIds = listOf(
            if (sourceMode == UpdateSourceMode.MIRROR && !hasAvailableRelease) {
                R.string.update_err_mirror_step_switch_source
            } else if (hasAvailableRelease) {
                R.string.update_err_reset_step_1_resume
            } else {
                R.string.update_err_timeout_step_1_check
            },
            R.string.update_err_step_github_manual,
        ),
        technicalDetail = detail,
        canResume = hasAvailableRelease,
    )

    UpdateErrorCategory.RATE_LIMIT_HTTP -> UpdateErrorGuide(
        category = category,
        titleRes = when (sourceMode) {
            UpdateSourceMode.MIRROR -> R.string.update_err_mirror_http_title
            UpdateSourceMode.AUTO -> R.string.update_err_auto_http_title
            UpdateSourceMode.GITHUB -> R.string.update_err_http_title
        },
        summaryRes = when (sourceMode) {
            UpdateSourceMode.MIRROR -> R.string.update_err_mirror_http_summary
            UpdateSourceMode.AUTO -> R.string.update_err_auto_http_summary
            UpdateSourceMode.GITHUB -> R.string.update_err_http_summary
        },
        stepResIds = listOf(
            if (sourceMode == UpdateSourceMode.MIRROR) R.string.update_err_mirror_step_switch_source else R.string.update_err_http_step_1,
            R.string.update_err_step_github_manual,
        ),
        technicalDetail = detail,
        canResume = hasAvailableRelease,
    )

    UpdateErrorCategory.CHECKSUM -> UpdateErrorGuide(
        category = category,
        titleRes = R.string.update_err_checksum_title,
        summaryRes = R.string.update_err_checksum_summary,
        stepResIds = listOf(
            R.string.update_err_checksum_step_1,
            R.string.update_err_step_github_manual,
        ),
        technicalDetail = detail,
        canResume = false,
    )

    UpdateErrorCategory.SIGNATURE -> UpdateErrorGuide(
        category = category,
        titleRes = R.string.update_err_signature_title,
        summaryRes = R.string.update_err_signature_summary,
        stepResIds = listOf(
            R.string.update_err_signature_step_1,
            R.string.update_err_signature_step_2,
        ),
        technicalDetail = detail,
        canResume = false,
    )

    UpdateErrorCategory.STORAGE -> UpdateErrorGuide(
        category = category,
        titleRes = R.string.update_err_storage_title,
        summaryRes = R.string.update_err_storage_summary,
        stepResIds = listOf(
            R.string.update_err_storage_step_1,
            R.string.update_err_step_github_manual,
        ),
        technicalDetail = detail,
        canResume = false,
    )

    UpdateErrorCategory.INSTALL -> UpdateErrorGuide(
        category = category,
        titleRes = R.string.update_err_install_title,
        summaryRes = R.string.update_err_install_summary,
        stepResIds = listOf(
            R.string.update_err_install_step_1,
            R.string.update_err_step_github_manual,
        ),
        technicalDetail = detail,
        canResume = false,
    )

    UpdateErrorCategory.NO_RELEASE -> UpdateErrorGuide(
        category = category,
        titleRes = R.string.update_err_no_release_title,
        summaryRes = R.string.update_err_no_release_summary,
        stepResIds = listOf(
            R.string.update_err_no_release_step_1,
            R.string.update_err_step_github_manual,
        ),
        technicalDetail = detail,
        canResume = false,
    )

    UpdateErrorCategory.UNKNOWN -> UpdateErrorGuide(
        category = category,
        titleRes = R.string.update_err_unknown_title,
        summaryRes = R.string.update_err_unknown_summary,
        stepResIds = listOf(
            R.string.update_err_unknown_step_1,
            R.string.update_err_step_github_manual,
        ),
        technicalDetail = detail,
        canResume = hasAvailableRelease,
    )
}

private fun matchesStorageOrPermission(lower: String): Boolean =
    lower.contains("no space left") ||
        lower.contains("enospc") ||
        lower.contains("disk full") ||
        lower.contains("not enough space") ||
        lower.contains("read-only file system") ||
        lower.contains("erofs") ||
        lower.contains("permission denied") ||
        lower.contains("eacces") ||
        lower.contains("short write")

private fun matchesProxy(lower: String): Boolean =
    lower.contains("proxyconnect") ||
        lower.contains("socks") ||
        lower.contains("proxy") ||
        ((lower.contains("127.0.0.1") || lower.contains("localhost")) &&
            (lower.contains("refused") || lower.contains("failed to connect")))

private fun matchesTimeout(lower: String): Boolean =
    lower.contains("sockettimeoutexception") ||
        lower.contains("timeout") ||
        lower.contains("timed out") ||
        lower.contains("deadline exceeded") ||
        lower.contains("context deadline") ||
        lower.contains("etimedout")

private fun matchesDnsOrOffline(lower: String): Boolean =
    lower.contains("unknownhostexception") ||
        lower.contains("unable to resolve host") ||
        lower.contains("no address associated") ||
        lower.contains("no such host") ||
        lower.contains("lookup ") ||
        lower.contains("network is unreachable") ||
        lower.contains("no route to host") ||
        lower.contains("enetunreach") ||
        lower.contains("ehostunreach") ||
        lower.contains("temporary failure in name resolution") ||
        lower.contains("eai_again") ||
        lower.contains("eai_nodata")

private fun matchesTlsCertificate(lower: String): Boolean =
    lower.contains("sslexception") ||
        lower.contains("sslhandshakeexception") ||
        lower.contains("sslpeerunverifiedexception") ||
        lower.contains("certpathvalidatorexception") ||
        lower.contains("certificateexception") ||
        lower.contains("x509") ||
        lower.contains("certificate") ||
        lower.contains("trust anchor") ||
        lower.contains("chain validation") ||
        lower.contains("pkix") ||
        lower.contains("tls:")

private fun matchesRateLimitOrHttp(lower: String): Boolean =
    HTTP_ERROR_CODE_REGEX.containsMatchIn(lower) ||
        lower.contains("rate limit") ||
        lower.contains("too many requests") ||
        lower.contains("unexpected http")

private fun matchesSignature(lower: String): Boolean =
    lower.contains("signature") ||
        lower.contains("ed25519") ||
        lower.contains("package does not match")

private fun matchesChecksumOrIntegrity(lower: String): Boolean =
    lower.contains("checksum") ||
        lower.contains("sha256") ||
        lower.contains("sha-256") ||
        lower.contains("corrupt") ||
        lower.contains("upstream asset changed") ||
        lower.contains("invalid zip") ||
        lower.contains("unexpected manifest")

private fun matchesConnectionInterrupted(lower: String): Boolean =
    lower.contains("connectexception") ||
        lower.contains("eofexception") ||
        lower.contains("socketexception") ||
        lower.contains("streamresetexception") ||
        lower.contains("protocolexception") ||
        lower.contains("connection reset") ||
        lower.contains("unexpected eof") ||
        lower.contains("broken pipe") ||
        lower.contains("connection refused") ||
        lower.contains("failed to connect") ||
        lower.contains("connection closed") ||
        lower.contains("connection abort") ||
        lower.contains("forcibly closed") ||
        lower.contains("stream stalled") ||
        lower.contains("econnreset") ||
        lower.contains("econnrefused") ||
        lower.contains("epipe") ||
        lower.endsWith("eof")
