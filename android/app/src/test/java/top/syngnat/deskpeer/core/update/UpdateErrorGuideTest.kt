package top.syngnat.deskpeer.core.update

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import top.syngnat.deskpeer.R
import java.io.EOFException
import java.io.IOException
import java.net.ConnectException
import java.net.SocketTimeoutException
import java.net.UnknownHostException
import java.security.cert.CertPathValidatorException
import javax.net.ssl.SSLHandshakeException

class UpdateErrorGuideTest {
    @Test
    fun classifiesTimeoutErrorsDuringCheckAndDownload() {
        val checkGuide = classifyUpdateError(
            error = UpdateError.NETWORK,
            rawDetail = "SocketTimeoutException: failed to connect to api.github.com/20.205.243.168 (port 443) after 15000ms",
            hasAvailableRelease = false,
        )
        assertEquals(UpdateErrorCategory.TIMEOUT, checkGuide.category)
        assertEquals(R.string.update_err_timeout_title, checkGuide.titleRes)
        assertEquals(R.string.update_err_timeout_summary, checkGuide.summaryRes)
        assertEquals(
            listOf(R.string.update_err_timeout_step_1_check, R.string.update_err_step_github_manual),
            checkGuide.stepResIds,
        )
        assertFalse(checkGuide.canResume)
        assertTrue(checkGuide.showRetry)
        assertTrue(checkGuide.showGitHubDownload)

        val downloadGuide = classifyUpdateError(
            error = UpdateError.NETWORK,
            rawDetail = "Get \"https://github.com/Syngnat/deskpeer/releases/latest\": context deadline exceeded",
            hasAvailableRelease = true,
        )
        assertEquals(UpdateErrorCategory.TIMEOUT, downloadGuide.category)
        assertEquals(
            listOf(R.string.update_err_timeout_step_1_resume, R.string.update_err_step_github_manual),
            downloadGuide.stepResIds,
        )
        assertTrue(downloadGuide.canResume)
    }

    @Test
    fun classifiesProxyErrorsBeforeGenericConnectionRefused() {
        val socks = classifyUpdateError(
            error = UpdateError.NETWORK,
            rawDetail = "IOException: proxyconnect tcp: dial tcp 127.0.0.1:7897: connect: connection refused",
        )
        assertEquals(UpdateErrorCategory.PROXY, socks.category)
        assertEquals(R.string.update_err_proxy_title, socks.titleRes)

        val localLoopback = classifyUpdateError(
            error = UpdateError.NETWORK,
            rawDetail = "ConnectException: Failed to connect to /127.0.0.1:7890",
        )
        assertEquals(UpdateErrorCategory.PROXY, localLoopback.category)
    }

    @Test
    fun classifiesDnsAndOfflineErrors() {
        val dns = classifyUpdateError(
            error = UpdateError.NETWORK,
            rawDetail = formatUpdateErrorDetail(
                UnknownHostException("Unable to resolve host \"api.github.com\": No address associated with hostname"),
            ),
        )
        assertEquals(UpdateErrorCategory.DNS_OFFLINE, dns.category)
        assertEquals(R.string.update_err_dns_title, dns.titleRes)

        val unreachable = classifyUpdateError(
            error = UpdateError.NETWORK,
            rawDetail = "ConnectException: Network is unreachable",
        )
        assertEquals(UpdateErrorCategory.DNS_OFFLINE, unreachable.category)
    }

    @Test
    fun classifiesTlsCertificateErrorsSeparatelyFromTimeout() {
        val tls = classifyUpdateError(
            error = UpdateError.NETWORK,
            rawDetail = formatUpdateErrorDetail(
                SSLHandshakeException("Chain validation failed").apply {
                    initCause(CertPathValidatorException("Trust anchor for certification path not found"))
                },
            ),
        )
        assertEquals(UpdateErrorCategory.TLS_CERT, tls.category)
        assertEquals(R.string.update_err_tls_title, tls.titleRes)
        assertEquals(
            listOf(R.string.update_err_tls_step_1, R.string.update_err_tls_step_2),
            tls.stepResIds,
        )

        // TLS handshake timeout is a timeout, not a broken certificate.
        val tlsTimeout = classifyUpdateError(
            error = UpdateError.NETWORK,
            rawDetail = "SSLHandshakeException: Handshake timed out",
        )
        assertEquals(UpdateErrorCategory.TIMEOUT, tlsTimeout.category)
    }

    @Test
    fun classifiesConnectionInterruptedAndResetErrors() {
        val eof = classifyUpdateError(
            error = UpdateError.NETWORK,
            rawDetail = formatUpdateErrorDetail(EOFException("Unexpected EOF in chunk at 1048576/2097152")),
            hasAvailableRelease = true,
        )
        assertEquals(UpdateErrorCategory.CONNECTION_RESET, eof.category)
        assertEquals(R.string.update_err_reset_title, eof.titleRes)
        assertEquals(R.string.update_err_reset_summary_download, eof.summaryRes)
        assertEquals(
            listOf(R.string.update_err_reset_step_1_resume, R.string.update_err_step_github_manual),
            eof.stepResIds,
        )
        assertTrue(eof.canResume)

        val resetDuringCheck = classifyUpdateError(
            error = UpdateError.NETWORK,
            rawDetail = formatUpdateErrorDetail(ConnectException("Connection reset by peer")),
            hasAvailableRelease = false,
        )
        assertEquals(UpdateErrorCategory.CONNECTION_RESET, resetDuringCheck.category)
        assertEquals(R.string.update_err_reset_summary_check, resetDuringCheck.summaryRes)
        assertFalse(resetDuringCheck.canResume)
    }

    @Test
    fun classifiesGitHubRateLimitAndHttpErrors() {
        for (raw in listOf(
            "IOException: GitHub release request failed: 403",
            "IOException: APK request failed: 429",
            "IOException: APK request failed: 502",
            "IOException: checksum request failed: 503",
            "HTTP 504 Gateway Timeout from upstream",
        )) {
            val guide = classifyUpdateError(UpdateError.NETWORK, raw)
            assertEquals("expected RATE_LIMIT_HTTP for $raw", UpdateErrorCategory.RATE_LIMIT_HTTP, guide.category)
            assertEquals(R.string.update_err_http_title, guide.titleRes)
        }
    }

    @Test
    fun classifiesChecksumAndSignatureErrors() {
        val checksum = classifyUpdateError(
            error = UpdateError.CHECKSUM,
            rawDetail = "APK checksum mismatch",
            hasAvailableRelease = true,
        )
        assertEquals(UpdateErrorCategory.CHECKSUM, checksum.category)
        assertEquals(R.string.update_err_checksum_title, checksum.titleRes)
        assertFalse(checksum.canResume)

        val signature = classifyUpdateError(
            error = UpdateError.SIGNATURE,
            rawDetail = "APK signature does not match",
            hasAvailableRelease = true,
        )
        assertEquals(UpdateErrorCategory.SIGNATURE, signature.category)
        assertEquals(R.string.update_err_signature_title, signature.titleRes)
        assertFalse(signature.canResume)
    }

    @Test
    fun classifiesStorageFullAndInstallBlockedErrors() {
        val enospc = classifyUpdateError(
            error = UpdateError.NETWORK,
            rawDetail = formatUpdateErrorDetail(IOException("write failed: ENOSPC (No space left on device)")),
            hasAvailableRelease = true,
        )
        assertEquals(UpdateErrorCategory.STORAGE, enospc.category)
        assertEquals(R.string.update_err_storage_title, enospc.titleRes)
        assertFalse(enospc.canResume)

        val install = classifyUpdateError(
            error = UpdateError.INSTALL,
            rawDetail = "ActivityNotFoundException: No Activity found to handle Intent",
            hasAvailableRelease = true,
        )
        assertEquals(UpdateErrorCategory.INSTALL, install.category)
        assertEquals(R.string.update_err_install_title, install.titleRes)
        assertTrue(install.showRetry)
        assertTrue(install.showGitHubDownload)
    }

    @Test
    fun classifiesDevBuildNoReleaseAndUnknownFallback() {
        val dev = classifyUpdateError(UpdateError.DEV_BUILD)
        assertEquals(UpdateErrorCategory.DEV_BUILD, dev.category)
        assertEquals(R.string.update_err_dev_title, dev.titleRes)
        assertFalse(dev.showRetry)
        assertTrue(dev.showGitHubDownload)

        val noRelease = classifyUpdateError(UpdateError.NO_RELEASE, "No DeskPeer release found")
        assertEquals(UpdateErrorCategory.NO_RELEASE, noRelease.category)
        assertEquals(R.string.update_err_no_release_title, noRelease.titleRes)

        val unknown = classifyUpdateError(UpdateError.UNKNOWN, "IllegalStateException: boom")
        assertEquals(UpdateErrorCategory.UNKNOWN, unknown.category)
        assertEquals(R.string.update_err_unknown_title, unknown.titleRes)
        assertEquals("IllegalStateException: boom", unknown.technicalDetail)
    }

    @Test
    fun formatsErrorDetailsCompactlyAndBuildsSafeGitHubReleaseUrl() {
        val nested = IOException(
            "request failed",
            SocketTimeoutException("connect timed out"),
        )
        val detail = formatUpdateErrorDetail(nested)
        assertTrue(detail.contains("IOException: request failed"))
        assertTrue(detail.contains("SocketTimeoutException: connect timed out"))

        val huge = IOException("x".repeat(500))
        val truncated = formatUpdateErrorDetail(huge)
        assertTrue(truncated.length <= 280)
        assertTrue(truncated.endsWith("…"))

        assertEquals(
            "https://github.com/Syngnat/deskpeer/releases/tag/v0.0.65",
            buildUpdateReleasesUrl("https://github.com/Syngnat/deskpeer/releases/tag/v0.0.65"),
        )
        assertEquals(
            "https://github.com/Syngnat/deskpeer/releases/latest",
            buildUpdateReleasesUrl("http://evil.example.com/apk", repo = "Syngnat/deskpeer"),
        )
        assertEquals(
            "https://github.com/Syngnat/deskpeer/releases/latest",
            buildUpdateReleasesUrl("", repo = "Syngnat/deskpeer"),
        )
    }

    @Test
    fun classifiesSourceAwareMirrorAndAutoErrorsWithoutBlamingGitHubOnly() {
        val mirrorTimeout = classifyUpdateError(
            error = UpdateError.NETWORK,
            rawDetail = "SocketTimeoutException: connect timed out",
            hasAvailableRelease = false,
            sourceMode = UpdateSourceMode.MIRROR,
        )
        assertEquals(UpdateErrorCategory.TIMEOUT, mirrorTimeout.category)
        assertEquals(R.string.update_err_mirror_timeout_title, mirrorTimeout.titleRes)
        assertEquals(R.string.update_err_mirror_timeout_summary, mirrorTimeout.summaryRes)
        assertEquals(
            listOf(R.string.update_err_mirror_step_switch_source, R.string.update_err_step_github_manual),
            mirrorTimeout.stepResIds,
        )

        val autoTimeout = classifyUpdateError(
            error = UpdateError.NETWORK,
            rawDetail = "Mirror: HTTP 404 | GitHub: SocketTimeoutException: connect timed out",
            hasAvailableRelease = false,
            sourceMode = UpdateSourceMode.AUTO,
        )
        assertEquals(UpdateErrorCategory.TIMEOUT, autoTimeout.category)
        assertEquals(R.string.update_err_auto_timeout_title, autoTimeout.titleRes)
        assertEquals(R.string.update_err_auto_timeout_summary, autoTimeout.summaryRes)

        val mirrorHttp = classifyUpdateError(
            error = UpdateError.NETWORK,
            rawDetail = "IOException: Mirror release manifest failed: 502",
            sourceMode = UpdateSourceMode.MIRROR,
        )
        assertEquals(UpdateErrorCategory.RATE_LIMIT_HTTP, mirrorHttp.category)
        assertEquals(R.string.update_err_mirror_http_title, mirrorHttp.titleRes)
        assertEquals(R.string.update_err_mirror_http_summary, mirrorHttp.summaryRes)

        val autoHttp = classifyUpdateError(
            error = UpdateError.NETWORK,
            rawDetail = "Mirror: HTTP 502 | GitHub: HTTP 403",
            sourceMode = UpdateSourceMode.AUTO,
        )
        assertEquals(UpdateErrorCategory.RATE_LIMIT_HTTP, autoHttp.category)
        assertEquals(R.string.update_err_auto_http_title, autoHttp.titleRes)
        assertEquals(R.string.update_err_auto_http_summary, autoHttp.summaryRes)
    }
}
