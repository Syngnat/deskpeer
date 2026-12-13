package top.syngnat.deskpeer.core.update

import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.content.pm.Signature
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.core.content.FileProvider
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.decodeFromString
import kotlinx.serialization.json.Json
import okhttp3.ConnectionPool
import okhttp3.OkHttpClient
import okhttp3.Protocol
import okhttp3.Request
import top.syngnat.deskpeer.BuildConfig
import top.syngnat.deskpeer.service.UpdateDownloadService
import java.io.File
import java.io.IOException
import java.security.MessageDigest
import java.util.Locale
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean

data class AvailableUpdate(
    val version: String,
    val tag: String,
    val apkName: String,
    val apkUrl: String,
    val size: Long,
    val sha256: String,
    val releaseNotes: String = "",
    val releaseUrl: String = "",
)

enum class UpdateError {
    DEV_BUILD,
    NETWORK,
    NO_RELEASE,
    CHECKSUM,
    SIGNATURE,
    INSTALL,
    UNKNOWN,
}

data class UpdateUiState(
    val currentVersion: String,
    val checking: Boolean = false,
    val checked: Boolean = false,
    val available: AvailableUpdate? = null,
    val showDialog: Boolean = false,
    val downloading: Boolean = false,
    val downloadProgress: Float? = null,
    val downloaded: Boolean = false,
    val installing: Boolean = false,
    val needsInstallPermission: Boolean = false,
    val error: UpdateError? = null,
    val errorDetail: String? = null,
    val sourceMode: UpdateSourceMode = UpdateSourceMode.AUTO,
)

class UpdateManager(
    context: Context,
    initialProxy: UpdateProxyConfig = UpdateProxyConfig(),
    initialSourceMode: UpdateSourceMode = UpdateSourceMode.AUTO,
    private val mirrorBase: String = BuildConfig.DESKPEER_MIRROR_BASE,
) {
    private val appContext = context.applicationContext
    @Volatile
    private var proxyConfig: UpdateProxyConfig = initialProxy.normalized()
    @Volatile
    private var sourceMode: UpdateSourceMode = initialSourceMode
    @Volatile
    private var client: OkHttpClient = buildMetadataClient(proxyConfig)
    private val directClient: OkHttpClient = buildMetadataClient(UpdateProxyConfig(mode = UpdateProxyConfig.MODE_DIRECT))

    // Dedicated HTTP/1.1 multi-connection client for parallel APK Range workers so
    // each segment uses an independent TCP flow instead of sharing one HTTP/2 window,
    // with a 20s read/stall timeout instead of hanging for 120s on dead sockets.
    @Volatile
    private var downloadClient: OkHttpClient = buildDownloadClient(proxyConfig)
    private val directDownloadClient: OkHttpClient = buildDownloadClient(UpdateProxyConfig(mode = UpdateProxyConfig.MODE_DIRECT))

    private fun buildMetadataClient(config: UpdateProxyConfig): OkHttpClient {
        val builder = OkHttpClient.Builder()
            .connectTimeout(15, TimeUnit.SECONDS)
            .readTimeout(20, TimeUnit.SECONDS)
            .writeTimeout(15, TimeUnit.SECONDS)
            .retryOnConnectionFailure(true)
        return runCatching { config.applyTo(builder).build() }.getOrElse { builder.build() }
    }

    private fun buildDownloadClient(config: UpdateProxyConfig): OkHttpClient {
        val builder = OkHttpClient.Builder()
            .protocols(listOf(Protocol.HTTP_1_1))
            .connectionPool(ConnectionPool(8, 2, TimeUnit.MINUTES))
            .connectTimeout(15, TimeUnit.SECONDS)
            .readTimeout(20, TimeUnit.SECONDS)
            .writeTimeout(20, TimeUnit.SECONDS)
            .retryOnConnectionFailure(true)
        return runCatching { config.applyTo(builder).build() }.getOrElse { builder.build() }
    }

    fun applyUpdateProxy(config: UpdateProxyConfig) {
        val norm = config.normalized()
        proxyConfig = norm
        val oldMeta = client
        val oldDl = downloadClient
        client = buildMetadataClient(norm)
        downloadClient = buildDownloadClient(norm)
        runCatching { oldMeta.connectionPool.evictAll() }
        runCatching { oldDl.connectionPool.evictAll() }
    }

    fun applyUpdateSourceMode(mode: UpdateSourceMode) {
        sourceMode = mode
        stateFlow.update { it.copy(sourceMode = mode) }
    }

    fun isMirrorConfigured(): Boolean = UpdateMirrorPolicy.normalizeMirrorBase(mirrorBase).isNotEmpty()

    suspend fun probeUpdateSources(): UpdateSourceProbeSummary = UpdateMirrorPolicy.probeSources(mirrorBase)

    suspend fun testProxy(config: UpdateProxyConfig, testUrl: String? = null): Result<Long> = withContext(Dispatchers.IO) {
        val norm = config.normalized()
        val validationErr = norm.validate()
        if (validationErr != null) {
            return@withContext Result.failure(IllegalArgumentException(validationErr))
        }
        val probeClient = try {
            norm.applyTo(
                OkHttpClient.Builder()
                    .connectTimeout(8, TimeUnit.SECONDS)
                    .readTimeout(8, TimeUnit.SECONDS)
                    .writeTimeout(8, TimeUnit.SECONDS)
                    .retryOnConnectionFailure(false),
            ).build()
        } catch (err: Throwable) {
            return@withContext Result.failure(IllegalArgumentException(norm.redactMessage(err.message ?: "Invalid proxy")))
        }
        try {
            val url = testUrl?.takeIf { it.isNotBlank() }
                ?: "https://api.github.com/repos/${BuildConfig.UPDATE_REPO}/releases?per_page=1"
            val req = Request.Builder()
                .url(url)
                .head()
                .header("Accept", "application/vnd.github+json")
                .header("User-Agent", "DeskPeer-Android/${BuildConfig.ANDROID_VERSION_NAME}")
                .build()
            val started = System.nanoTime()
            val code = probeClient.newCall(req).execute().use { resp ->
                if (resp.code == 405) {
                    val getReq = req.newBuilder().get().header("Range", "bytes=0-0").build()
                    probeClient.newCall(getReq).execute().use { it.code }
                } else {
                    resp.code
                }
            }
            val rttMs = ((System.nanoTime() - started) / 1_000_000L).coerceAtLeast(1L)
            if (code in 200..399) {
                Result.success(rttMs)
            } else {
                Result.failure(IOException("HTTP $code"))
            }
        } catch (err: Throwable) {
            Result.failure(IOException(norm.redactMessage(err.message ?: err.javaClass.simpleName)))
        } finally {
            runCatching { probeClient.connectionPool.evictAll() }
        }
    }
    private val json = Json { ignoreUnknownKeys = true }
    private val currentVersion = BuildConfig.ANDROID_VERSION_NAME.substringBefore('-')
    private val stateFlow = MutableStateFlow(UpdateUiState(currentVersion = currentVersion, sourceMode = initialSourceMode))
    private val operationMutex = Mutex()
    private val appScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val coordinator = UpdateDownloadCoordinator(appScope, operationMutex)
    @Volatile
    private var appInForeground = true
    @Volatile
    private var downloadedFile: File? = null

    val state: StateFlow<UpdateUiState> = stateFlow

    suspend fun check() = operationMutex.withLock {
        val current = stateFlow.value
        if (current.checking || current.downloading) return@withLock
        stateFlow.update {
            it.copy(
                checking = true,
                checked = false,
                available = null,
                showDialog = false,
                downloading = false,
                downloadProgress = null,
                downloaded = false,
                installing = false,
                needsInstallPermission = false,
                error = null,
                errorDetail = null,
                sourceMode = sourceMode,
            )
        }
        downloadedFile = null
        if (BuildConfig.IS_DEV) {
            stateFlow.update {
                it.copy(checking = false, checked = true, error = UpdateError.DEV_BUILD, errorDetail = null)
            }
            return@withLock
        }
        try {
            val release = latestRelease()
                ?: throw UpdateException(UpdateError.NO_RELEASE, "No DeskPeer release found")
            val version = release.version()
            if (compareUpdateVersions(version, currentVersion) <= 0) {
                stateFlow.update { it.copy(checking = false, checked = true) }
                return@withLock
            }
            val apkName = selectAndroidApkName(
                release.assets.map { it.name },
                Build.SUPPORTED_ABIS.firstOrNull().orEmpty(),
            ) ?: throw UpdateException(UpdateError.NO_RELEASE, "Release has no compatible APK")
            if (!ResumableFileDownloader.isSafeUpdateFileName(apkName)) {
                throw UpdateException(UpdateError.NO_RELEASE, "Release APK name is unsafe")
            }
            val apk = release.assets.first { it.name == apkName }
            val canonicalApkUrl = UpdateMirrorPolicy.canonicalizeReleaseUrl(apk.downloadUrl, release.tagName)
            val canonicalReleaseUrl = UpdateMirrorPolicy.canonicalizeReleaseUrl(release.htmlUrl, release.tagName)
            val checksum = apk.digest?.removePrefix("sha256:")?.lowercase(Locale.US)
                ?.takeIf { SHA256_REGEX.matches(it) }
                ?: release.assets
                    .firstOrNull { it.name == "SHA256SUMS" || it.name == "android-SHA256SUMS" }
                    ?.let { fetchChecksum(UpdateMirrorPolicy.canonicalizeReleaseUrl(it.downloadUrl, release.tagName), apk.name) }
                ?: throw UpdateException(UpdateError.CHECKSUM, "Release has no checksum")
            stateFlow.update {
                it.copy(
                    checking = false,
                    checked = true,
                    showDialog = true,
                    available = AvailableUpdate(
                        version = version,
                        tag = release.tagName,
                        apkName = apk.name,
                        apkUrl = canonicalApkUrl,
                        size = apk.size,
                        sha256 = checksum,
                        releaseNotes = formatReleaseNotes(release.body, currentAppLocaleTag()),
                        releaseUrl = canonicalReleaseUrl,
                    ),
                )
            }
        } catch (error: CancellationException) {
            stateFlow.update { it.copy(checking = false) }
            throw error
        } catch (error: UpdateException) {
            stateFlow.update {
                it.copy(
                    checking = false,
                    checked = true,
                    error = error.kind,
                    errorDetail = formatUpdateErrorDetail(error),
                )
            }
        } catch (error: IOException) {
            stateFlow.update {
                it.copy(
                    checking = false,
                    checked = true,
                    error = UpdateError.NETWORK,
                    errorDetail = formatUpdateErrorDetail(error),
                )
            }
        } catch (error: Throwable) {
            stateFlow.update {
                it.copy(
                    checking = false,
                    checked = true,
                    error = UpdateError.UNKNOWN,
                    errorDetail = formatUpdateErrorDetail(error),
                )
            }
        }
    }

    fun setAppInForeground(inForeground: Boolean) {
        appInForeground = inForeground
        if (inForeground && stateFlow.value.downloaded) {
            UpdateDownloadService.clearReadyNotification(appContext)
        }
    }

    fun openDialog() {
        if (stateFlow.value.available != null) {
            stateFlow.update { it.copy(showDialog = true) }
        }
    }

    fun dismissDialog() {
        stateFlow.update { it.copy(showDialog = false) }
    }

    fun startDownloadAndInstall() {
        coordinator.startDownload { cancelFlag ->
            downloadAndInstallInternal(cancelFlag)
        }
    }

    fun cancelDownload() {
        val available = stateFlow.value.available
        coordinator.cancelDownload(
            onIdleCleanup = available?.let { update ->
                {
                    if (!stateFlow.value.downloading) {
                        val dir = File(appContext.cacheDir, "updates")
                        val part = ResumableFileDownloader.resolveSafeUpdateFile(dir, "${update.apkName}.part")
                        if (part != null) {
                            ResumableFileDownloader.clearPartFiles(part, ResumableFileDownloader.metaFileFor(part))
                        }
                    }
                }
            },
        )
        UpdateDownloadService.stopProgress(appContext)
        stateFlow.update {
            it.copy(
                downloading = false,
                downloadProgress = null,
                downloaded = false,
                installing = false,
                error = null,
                errorDetail = null,
            )
        }
    }

    suspend fun download() {
        val cancelFlag = coordinator.registerDirectCancelFlag()
        try {
            operationMutex.withLock {
                downloadLocked(cancelFlag)
            }
        } finally {
            coordinator.unregisterDirectCancelFlag(cancelFlag)
        }
    }

    suspend fun downloadAndInstall(): Boolean {
        val cancelFlag = coordinator.registerDirectCancelFlag()
        return try {
            downloadAndInstallInternal(cancelFlag)
        } finally {
            coordinator.unregisterDirectCancelFlag(cancelFlag)
        }
    }

    private suspend fun downloadAndInstallInternal(cancelFlag: AtomicBoolean): Boolean = operationMutex.withLock {
        val update = stateFlow.value.available
        val ready = downloadLocked(cancelFlag)
        if (!ready) return@withLock false
        if (appInForeground) {
            val started = install()
            if (started) {
                stateFlow.update { it.copy(showDialog = false) }
            }
            return@withLock started
        }
        if (update != null) {
            UpdateDownloadService.notifyReadyToInstall(appContext, update.version)
        }
        false
    }

    private suspend fun downloadLocked(cancelFlag: AtomicBoolean): Boolean {
        if (cancelFlag.get() || !currentCoroutineContext().isActive) {
            throw CancellationException("Download cancelled")
        }
        val update = stateFlow.value.available ?: return false
        if (stateFlow.value.downloading) {
            return false
        }
        if (stateFlow.value.downloaded && downloadedFile?.exists() == true) {
            return true
        }
        val updatesDir = File(appContext.cacheDir, "updates").apply { mkdirs() }
        val partFile = ResumableFileDownloader.resolveSafeUpdateFile(updatesDir, "${update.apkName}.part")
            ?: run {
                stateFlow.update {
                    it.copy(error = UpdateError.INSTALL, errorDetail = "Unsafe APK part filename")
                }
                return false
            }
        val initialProgress = ResumableFileDownloader.readResumableProgress(
            partFile = partFile,
            metaFile = ResumableFileDownloader.metaFileFor(partFile),
            url = update.apkUrl,
            sha256 = update.sha256,
            expectedSize = update.size,
        ) ?: 0f
        val initialPercent = (initialProgress * 100f).toInt().coerceIn(0, 100)
        UpdateDownloadService.start(appContext, update.version, initialPercent)
        stateFlow.update {
            it.copy(
                downloading = true,
                downloadProgress = initialProgress,
                downloaded = false,
                installing = false,
                needsInstallPermission = false,
                error = null,
                errorDetail = null,
                sourceMode = sourceMode,
            )
        }
        return try {
            val file = withContext(Dispatchers.IO) { downloadAndVerifyApk(update, cancelFlag) }
            downloadedFile = file
            UpdateDownloadService.stopProgress(appContext)
            stateFlow.update {
                it.copy(downloading = false, downloadProgress = 1f, downloaded = true)
            }
            true
        } catch (error: CancellationException) {
            downloadedFile = null
            UpdateDownloadService.stopProgress(appContext)
            stateFlow.update {
                it.copy(downloading = false, downloadProgress = null, downloaded = false)
            }
            throw error
        } catch (error: UpdateException) {
            downloadedFile = null
            UpdateDownloadService.stopProgress(appContext)
            stateFlow.update {
                it.copy(
                    downloading = false,
                    downloadProgress = null,
                    downloaded = false,
                    error = error.kind,
                    errorDetail = formatUpdateErrorDetail(error),
                )
            }
            false
        } catch (error: IOException) {
            downloadedFile = null
            UpdateDownloadService.stopProgress(appContext)
            val wasCancelled = cancelFlag.get() || !currentCoroutineContext().isActive
            val err = if (wasCancelled) null else UpdateError.NETWORK
            val detail = if (wasCancelled) null else formatUpdateErrorDetail(error)
            stateFlow.update {
                it.copy(
                    downloading = false,
                    downloadProgress = null,
                    downloaded = false,
                    error = err,
                    errorDetail = detail,
                )
            }
            false
        } catch (error: Throwable) {
            downloadedFile = null
            UpdateDownloadService.stopProgress(appContext)
            val wasCancelled = cancelFlag.get() || !currentCoroutineContext().isActive
            val err = if (wasCancelled) null else UpdateError.UNKNOWN
            val detail = if (wasCancelled) null else formatUpdateErrorDetail(error)
            stateFlow.update {
                it.copy(
                    downloading = false,
                    downloadProgress = null,
                    downloaded = false,
                    error = err,
                    errorDetail = detail,
                )
            }
            false
        }
    }

    fun install(): Boolean {
        UpdateDownloadService.clearReadyNotification(appContext)
        val file = downloadedFile?.takeIf { it.exists() }
        if (file == null) {
            downloadedFile = null
            stateFlow.update {
                it.copy(
                    downloaded = false,
                    installing = false,
                    error = UpdateError.INSTALL,
                    errorDetail = "Downloaded APK file is missing",
                )
            }
            return false
        }
        if (Build.VERSION.SDK_INT >= 26 && !appContext.packageManager.canRequestPackageInstalls()) {
            stateFlow.update { it.copy(needsInstallPermission = true, installing = false) }
            return false
        }
        return try {
            val uri = FileProvider.getUriForFile(
                appContext,
                "${appContext.packageName}.fileprovider",
                file,
            )
            val intent = Intent(Intent.ACTION_VIEW).apply {
                setDataAndType(uri, "application/vnd.android.package-archive")
                addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK)
            }
            appContext.startActivity(intent)
            stateFlow.update {
                it.copy(installing = false, error = null, errorDetail = null, needsInstallPermission = false)
            }
            true
        } catch (error: Throwable) {
            stateFlow.update {
                it.copy(
                    installing = false,
                    error = UpdateError.INSTALL,
                    errorDetail = formatUpdateErrorDetail(error),
                )
            }
            false
        }
    }

    fun openInstallSettings() {
        if (Build.VERSION.SDK_INT < 26) return
        try {
            appContext.startActivity(
                Intent(
                    Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                    Uri.parse("package:${appContext.packageName}"),
                ).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
            )
        } catch (error: Throwable) {
            stateFlow.update {
                it.copy(error = UpdateError.INSTALL, errorDetail = formatUpdateErrorDetail(error))
            }
        }
    }

    fun openReleasesPage() {
        val url = buildUpdateReleasesUrl(stateFlow.value.available?.releaseUrl)
        runCatching {
            appContext.startActivity(
                Intent(Intent.ACTION_VIEW, Uri.parse(url))
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
            )
        }
    }

    private suspend fun <T> executeWithRetry(
        maxAttempts: Int = 3,
        block: () -> T,
    ): T {
        var lastError: IOException? = null
        val backoffs = longArrayOf(400L, 1000L)
        for (attempt in 0 until maxAttempts) {
            try {
                return block()
            } catch (e: CancellationException) {
                throw e
            } catch (e: UpdateException) {
                throw e
            } catch (e: IOException) {
                lastError = e
                if (attempt + 1 < maxAttempts) {
                    delay(backoffs.getOrElse(attempt) { 1000L })
                }
            }
        }
        throw lastError ?: IOException("Update request failed")
    }

    /**
     * For domestic Shenzhen mirror URLs, attempt a direct connection first (matching
     * UpdateMirrorPolicy.probeSources so system/manual overseas proxies do not break
     * domestic IP access), falling back to the configured proxy client if direct fails.
     */
    private fun <T> executeMetadataForUrl(url: String, block: (OkHttpClient) -> T): T {
        if (UpdateMirrorPolicy.isMirrorUrl(url, mirrorBase) && proxyConfig.mode != UpdateProxyConfig.MODE_DIRECT) {
            return try {
                block(directClient)
            } catch (c: CancellationException) {
                throw c
            } catch (u: UpdateException) {
                throw u
            } catch (directErr: IOException) {
                try {
                    block(client)
                } catch (c: CancellationException) {
                    throw c
                } catch (u: UpdateException) {
                    throw u
                } catch (_: IOException) {
                    throw directErr
                }
            }
        }
        return block(client)
    }

    private fun fetchMirrorRelease(): GitHubRelease? {
        val manifestUrl = UpdateMirrorPolicy.mobileManifestUrl(BuildConfig.UPDATE_REPO, mirrorBase)
            ?: throw IOException("Mirror is not configured in this build")
        val request = Request.Builder()
            .url(manifestUrl)
            .header("Accept", "application/json")
            .header("User-Agent", "DeskPeer-Android/${BuildConfig.ANDROID_VERSION_NAME}")
            .build()
        return executeMetadataForUrl(manifestUrl) { httpClient ->
            httpClient.newCall(request).execute().use { response ->
                if (!response.isSuccessful) throw IOException("Mirror release manifest failed: ${response.code}")
                val body = response.body?.string() ?: throw IOException("empty mirror release manifest")
                val trimmed = body.trim()
                val releases = if (trimmed.startsWith("[")) {
                    json.decodeFromString<List<GitHubRelease>>(trimmed)
                } else {
                    listOf(json.decodeFromString<GitHubRelease>(trimmed))
                }
                releases
                    .filter {
                        !it.draft &&
                            !it.prerelease &&
                            it.tagName.startsWith("v") &&
                            it.assets.any { asset -> asset.name.endsWith("-universal.apk") }
                    }
                    .sortedWith { left, right -> compareUpdateVersions(left.version(), right.version()) }
                    .lastOrNull()
            }
        }
    }

    private fun fetchGitHubRelease(): GitHubRelease? {
        val request = Request.Builder()
            .url("https://api.github.com/repos/${BuildConfig.UPDATE_REPO}/releases?per_page=30")
            .header("Accept", "application/vnd.github+json")
            .header("X-GitHub-Api-Version", "2022-11-28")
            .header("User-Agent", "DeskPeer-Android/${BuildConfig.ANDROID_VERSION_NAME}")
            .build()
        client.newCall(request).execute().use { response ->
            if (!response.isSuccessful) throw IOException("GitHub release request failed: ${response.code}")
            val body = response.body?.string() ?: throw IOException("empty release response")
            return json.decodeFromString<List<GitHubRelease>>(body)
                .filter {
                    !it.draft &&
                        !it.prerelease &&
                        it.tagName.startsWith("v") &&
                        it.assets.any { asset -> asset.name.endsWith("-universal.apk") }
                }
                .sortedWith { left, right -> compareUpdateVersions(left.version(), right.version()) }
                .lastOrNull()
        }
    }

    private suspend fun latestRelease(): GitHubRelease? = withContext(Dispatchers.IO) {
        when (sourceMode) {
            UpdateSourceMode.GITHUB -> executeWithRetry { fetchGitHubRelease() }
            UpdateSourceMode.MIRROR -> executeWithRetry(maxAttempts = 2) { fetchMirrorRelease() }
            UpdateSourceMode.AUTO -> {
                var mirrorError: Throwable? = null
                if (isMirrorConfigured()) {
                    try {
                        val mirrored = executeWithRetry(maxAttempts = 2) { fetchMirrorRelease() }
                        if (mirrored != null) {
                            return@withContext mirrored
                        }
                    } catch (c: CancellationException) {
                        throw c
                    } catch (t: Throwable) {
                        mirrorError = t
                    }
                }
                try {
                    executeWithRetry { fetchGitHubRelease() }
                } catch (c: CancellationException) {
                    throw c
                } catch (ghErr: Throwable) {
                    if (mirrorError != null) {
                        val mMsg = formatUpdateErrorDetail(mirrorError)
                        val gMsg = formatUpdateErrorDetail(ghErr)
                        throw IOException("Mirror: $mMsg | GitHub: $gMsg", ghErr)
                    }
                    throw ghErr
                }
            }
        }
    }

    private suspend fun fetchChecksum(url: String, apkName: String): String = withContext(Dispatchers.IO) {
        val candidates = UpdateMirrorPolicy.assetDownloadCandidates(url, mirrorBase, sourceMode)
        if (candidates.isEmpty()) {
            throw IOException("Mirror is not configured in this build")
        }
        var lastError: Throwable? = null
        val candidateErrors = mutableListOf<String>()
        for ((idx, candidateUrl) in candidates.withIndex()) {
            val attempts = if (idx + 1 < candidates.size) 2 else 3
            try {
                return@withContext executeWithRetry(maxAttempts = attempts) {
                    val request = Request.Builder()
                        .url(candidateUrl)
                        .header("User-Agent", "DeskPeer-Android/${BuildConfig.ANDROID_VERSION_NAME}")
                        .build()
                    executeMetadataForUrl(candidateUrl) { httpClient ->
                        httpClient.newCall(request).execute().use { response ->
                            if (!response.isSuccessful) throw IOException("checksum request failed: ${response.code}")
                            val text = response.body?.string() ?: throw IOException("empty checksum response")
                            val checksum = text.lineSequence()
                                .map { it.trim().split(Regex("\\s+"), limit = 2) }
                                .firstOrNull { it.size == 2 && it[1].trimStart('*') == apkName }
                                ?.first()
                                ?.lowercase(Locale.US)
                                ?: throw UpdateException(UpdateError.CHECKSUM, "checksum entry missing")
                            if (!SHA256_REGEX.matches(checksum)) {
                                throw UpdateException(UpdateError.CHECKSUM, "invalid checksum format")
                            }
                            checksum
                        }
                    }
                }
            } catch (c: CancellationException) {
                throw c
            } catch (t: Throwable) {
                lastError = t
                val label = if (UpdateMirrorPolicy.isMirrorUrl(candidateUrl, mirrorBase)) "Mirror" else "GitHub"
                candidateErrors += "$label: ${formatUpdateErrorDetail(t)}"
            }
        }
        if (candidateErrors.size > 1) {
            throw IOException(candidateErrors.joinToString(" | "), lastError)
        }
        throw lastError ?: IOException("checksum request failed")
    }

    private suspend fun downloadAndVerifyApk(update: AvailableUpdate, cancelFlag: AtomicBoolean): File {
        val dir = File(appContext.cacheDir, "updates").apply { mkdirs() }
        val target = ResumableFileDownloader.resolveSafeUpdateFile(dir, update.apkName)
            ?: throw UpdateException(UpdateError.INSTALL, "Unsafe APK filename")
        val temp = ResumableFileDownloader.resolveSafeUpdateFile(dir, "${update.apkName}.part")
            ?: throw UpdateException(UpdateError.INSTALL, "Unsafe APK part filename")
        val metaFile = ResumableFileDownloader.metaFileFor(temp)

        dir.listFiles()?.forEach { child ->
            if (child.name != target.name && child.name != temp.name && child.name != metaFile.name) {
                child.delete()
            }
        }

        if (target.exists()) {
            val validExisting = runCatching {
                verifyApk(target, update)
                target
            }.getOrNull()
            if (validExisting != null) {
                ResumableFileDownloader.clearPartFiles(temp, metaFile)
                stateFlow.update { it.copy(downloadProgress = 1f) }
                return validExisting
            }
            target.delete()
        }

        if (cancelFlag.get() || !currentCoroutineContext().isActive) {
            throw CancellationException("Download cancelled")
        }

        var lastProgress = -1
        val canonicalApkUrl = UpdateMirrorPolicy.canonicalizeReleaseUrl(update.apkUrl, update.tag)
        val candidates = UpdateMirrorPolicy.assetDownloadCandidates(canonicalApkUrl, mirrorBase, sourceMode)
        if (candidates.isEmpty()) {
            throw UpdateException(UpdateError.NETWORK, "Mirror is not configured in this build")
        }
        try {
            var lastErr: Throwable? = null
            val candidateErrors = mutableListOf<String>()
            var downloaded = false
            for ((idx, candidateUrl) in candidates.withIndex()) {
                val isMirror = UpdateMirrorPolicy.isMirrorUrl(candidateUrl, mirrorBase)
                val clientsToTry = if (isMirror && proxyConfig.mode != UpdateProxyConfig.MODE_DIRECT) {
                    listOf(directDownloadClient, downloadClient)
                } else {
                    listOf(downloadClient)
                }
                var candidateErr: Throwable? = null
                for (activeDlClient in clientsToTry) {
                    try {
                        ResumableFileDownloader.download(
                            client = activeDlClient,
                            url = candidateUrl,
                            sha256 = update.sha256,
                            expectedSize = update.size,
                            userAgent = "DeskPeer-Android/${BuildConfig.ANDROID_VERSION_NAME}",
                            partFile = temp,
                            metaFile = metaFile,
                            isCancelled = { cancelFlag.get() },
                            onCallStarted = { call ->
                                coordinator.registerCall(cancelFlag, call)
                            },
                            onCallFinished = { call ->
                                coordinator.unregisterCall(cancelFlag, call)
                            },
                            onProgress = { received, total ->
                                if (total > 0L) {
                                    val progress = (received.toFloat() / total).coerceIn(0f, 1f)
                                    val bucket = (progress * 100).toInt()
                                    if (bucket != lastProgress) {
                                        lastProgress = bucket
                                        stateFlow.update { it.copy(downloadProgress = progress) }
                                        UpdateDownloadService.updateProgress(appContext, update.version, bucket)
                                    }
                                }
                            },
                        )
                        verifyApk(temp, update)
                        downloaded = true
                        candidateErr = null
                        break
                    } catch (c: CancellationException) {
                        throw c
                    } catch (t: Throwable) {
                        candidateErr = t
                    }
                }
                if (downloaded) {
                    break
                }
                if (candidateErr != null) {
                    lastErr = candidateErr
                    val label = if (isMirror) "Mirror" else "GitHub"
                    candidateErrors += "$label: ${formatUpdateErrorDetail(candidateErr)}"
                    if (idx + 1 < candidates.size) {
                        // Mirror attempt failed; clear partial file from mirror URL and fall back cleanly to GitHub.
                        ResumableFileDownloader.clearPartFiles(temp, metaFile)
                        lastProgress = -1
                        continue
                    }
                    if (candidateErrors.size > 1) {
                        throw IOException(candidateErrors.joinToString(" | "), candidateErr)
                    }
                    throw candidateErr
                }
            }
            if (!downloaded) {
                throw lastErr ?: IOException("APK download failed")
            }
            if (!temp.renameTo(target)) {
                temp.copyTo(target, overwrite = true)
                temp.delete()
            }
            metaFile.delete()
            return target
        } catch (c: CancellationException) {
            ResumableFileDownloader.clearPartFiles(temp, metaFile)
            target.delete()
            throw c
        } catch (u: UpdateException) {
            ResumableFileDownloader.clearPartFiles(temp, metaFile)
            target.delete()
            throw u
        } catch (t: Throwable) {
            // Preserve .part and .part.meta on network errors so retrying resumes from disk.
            target.delete()
            throw t
        } finally {
            coordinator.registerCall(cancelFlag, null)
        }
    }

    private fun verifyApk(file: File, update: AvailableUpdate) {
        val actual = sha256(file)
        if (!actual.equals(update.sha256, ignoreCase = true)) {
            throw UpdateException(UpdateError.CHECKSUM, "APK checksum mismatch")
        }
        val pm = appContext.packageManager
        @Suppress("DEPRECATION")
        val archive = if (Build.VERSION.SDK_INT >= 28) {
            pm.getPackageArchiveInfo(
                file.absolutePath,
                PackageManager.GET_SIGNING_CERTIFICATES or PackageManager.GET_SIGNATURES,
            )
        } else {
            pm.getPackageArchiveInfo(file.absolutePath, PackageManager.GET_SIGNATURES)
        }
        if (archive?.packageName != BuildConfig.APPLICATION_ID) {
            throw UpdateException(UpdateError.SIGNATURE, "APK package does not match")
        }
        val currentSignatures = currentSignatures(pm)
        val archiveSignatures = archiveSignatures(archive)
        if (currentSignatures.isEmpty() || archiveSignatures.isEmpty() || currentSignatures != archiveSignatures) {
            throw UpdateException(UpdateError.SIGNATURE, "APK signature does not match")
        }
    }

    private companion object {
        val SHA256_REGEX = Regex("^[0-9a-f]{64}$")
    }

    private fun currentSignatures(pm: PackageManager): Set<String> {
        @Suppress("DEPRECATION")
        val info = if (Build.VERSION.SDK_INT >= 28) {
            pm.getPackageInfo(
                appContext.packageName,
                PackageManager.GET_SIGNING_CERTIFICATES or PackageManager.GET_SIGNATURES,
            )
        } else {
            pm.getPackageInfo(appContext.packageName, PackageManager.GET_SIGNATURES)
        }
        @Suppress("DEPRECATION")
        val signatures = if (Build.VERSION.SDK_INT >= 28) {
            val modern = info.signingInfo?.apkContentsSigners.orEmpty()
            if (modern.isNotEmpty()) modern else info.signatures.orEmpty()
        } else {
            info.signatures.orEmpty()
        }
        return signatures.map { sha256(it.toByteArray()) }.toSet()
    }

    private fun archiveSignatures(info: android.content.pm.PackageInfo): Set<String> {
        @Suppress("DEPRECATION")
        val signatures = if (Build.VERSION.SDK_INT >= 28) {
            val modern = info.signingInfo?.apkContentsSigners.orEmpty()
            if (modern.isNotEmpty()) modern else info.signatures.orEmpty()
        } else {
            info.signatures.orEmpty()
        }
        return signatures.map { sha256(it.toByteArray()) }.toSet()
    }

    private fun sha256(bytes: ByteArray): String {
        val digest = MessageDigest.getInstance("SHA-256").digest(bytes)
        return digest.joinToString("") { "%02x".format(it) }
    }

    private fun currentAppLocaleTag(): String {
        val locales = appContext.resources.configuration.locales
        val active = if (!locales.isEmpty) locales[0] else Locale.getDefault()
        return active.toLanguageTag()
    }

    private fun sha256(file: File): String {
        val digest = MessageDigest.getInstance("SHA-256")
        file.inputStream().use { input ->
            val buffer = ByteArray(64 * 1024)
            while (true) {
                val read = input.read(buffer)
                if (read < 0) break
                digest.update(buffer, 0, read)
            }
        }
        return digest.digest().joinToString("") { "%02x".format(it) }
    }

    private class UpdateException(val kind: UpdateError, message: String) : Exception(message)

    @Serializable
    private data class GitHubRelease(
        @SerialName("tag_name") val tagName: String,
        val name: String = "",
        val body: String = "",
        @SerialName("html_url") val htmlUrl: String = "",
        val draft: Boolean = false,
        val prerelease: Boolean = false,
        val assets: List<GitHubAsset> = emptyList(),
    ) {
        fun version(): String = tagName.removePrefix("v")
    }

    @Serializable
    private data class GitHubAsset(
        val name: String,
        @SerialName("browser_download_url") val downloadUrl: String,
        val size: Long = 0,
        val digest: String? = null,
    )
}
