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
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.decodeFromString
import kotlinx.serialization.json.Json
import okhttp3.Call
import okhttp3.OkHttpClient
import okhttp3.Request
import top.syngnat.deskpeer.BuildConfig
import top.syngnat.deskpeer.service.UpdateDownloadService
import java.io.File
import java.io.IOException
import java.security.MessageDigest
import java.util.Locale
import java.util.concurrent.TimeUnit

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
)

class UpdateManager(context: Context) {
    private val appContext = context.applicationContext
    private val client = OkHttpClient.Builder()
        .connectTimeout(20, TimeUnit.SECONDS)
        .readTimeout(120, TimeUnit.SECONDS)
        .build()
    private val json = Json { ignoreUnknownKeys = true }
    private val currentVersion = BuildConfig.ANDROID_VERSION_NAME.substringBefore('-')
    private val stateFlow = MutableStateFlow(UpdateUiState(currentVersion = currentVersion))
    private val operationMutex = Mutex()
    private val appScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val downloadControlLock = Any()
    private var activeDownloadJob: Job? = null
    private var activeDownloadCall: Call? = null
    @Volatile
    private var cancelRequested = false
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
            )
        }
        downloadedFile = null
        if (BuildConfig.IS_DEV) {
            stateFlow.update {
                it.copy(checking = false, checked = true, error = UpdateError.DEV_BUILD)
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
            val apk = release.assets.first { it.name == apkName }
            val checksum = apk.digest?.removePrefix("sha256:")?.lowercase(Locale.US)
                ?.takeIf { SHA256_REGEX.matches(it) }
                ?: release.assets
                    .firstOrNull { it.name == "SHA256SUMS" || it.name == "android-SHA256SUMS" }
                    ?.let { fetchChecksum(it.downloadUrl, apk.name) }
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
                        apkUrl = apk.downloadUrl,
                        size = apk.size,
                        sha256 = checksum,
                        releaseNotes = formatReleaseNotes(release.body, currentAppLocaleTag()),
                        releaseUrl = release.htmlUrl,
                    ),
                )
            }
        } catch (error: CancellationException) {
            stateFlow.update { it.copy(checking = false) }
            throw error
        } catch (error: UpdateException) {
            stateFlow.update { it.copy(checking = false, checked = true, error = error.kind) }
        } catch (_: IOException) {
            stateFlow.update { it.copy(checking = false, checked = true, error = UpdateError.NETWORK) }
        } catch (_: Throwable) {
            stateFlow.update { it.copy(checking = false, checked = true, error = UpdateError.UNKNOWN) }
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
        synchronized(downloadControlLock) {
            if (activeDownloadJob?.isActive == true) return
            cancelRequested = false
            activeDownloadJob = appScope.launch {
                try {
                    downloadAndInstall()
                } finally {
                    synchronized(downloadControlLock) {
                        activeDownloadJob = null
                    }
                }
            }
        }
    }

    fun cancelDownload() {
        val jobToCancel: Job?
        val callToCancel: Call?
        synchronized(downloadControlLock) {
            cancelRequested = true
            jobToCancel = activeDownloadJob
            callToCancel = activeDownloadCall
            activeDownloadJob = null
            activeDownloadCall = null
        }
        callToCancel?.cancel()
        jobToCancel?.cancel()
        UpdateDownloadService.stopProgress(appContext)
        stateFlow.update {
            it.copy(
                downloading = false,
                downloadProgress = null,
                downloaded = false,
                installing = false,
                error = null,
            )
        }
    }

    suspend fun download() = operationMutex.withLock {
        downloadLocked()
    }

    suspend fun downloadAndInstall(): Boolean = operationMutex.withLock {
        val update = stateFlow.value.available
        val ready = downloadLocked()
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

    private suspend fun downloadLocked(): Boolean {
        val update = stateFlow.value.available ?: return false
        if (stateFlow.value.downloading) {
            return false
        }
        if (stateFlow.value.downloaded && downloadedFile?.exists() == true) {
            return true
        }
        cancelRequested = false
        UpdateDownloadService.start(appContext, update.version, 0)
        stateFlow.update {
            it.copy(
                downloading = true,
                downloadProgress = 0f,
                downloaded = false,
                installing = false,
                needsInstallPermission = false,
                error = null,
            )
        }
        return try {
            val file = withContext(Dispatchers.IO) { downloadAndVerifyApk(update) }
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
                it.copy(downloading = false, downloadProgress = null, downloaded = false, error = error.kind)
            }
            false
        } catch (_: IOException) {
            downloadedFile = null
            UpdateDownloadService.stopProgress(appContext)
            val err = if (cancelRequested) null else UpdateError.NETWORK
            stateFlow.update {
                it.copy(downloading = false, downloadProgress = null, downloaded = false, error = err)
            }
            false
        } catch (_: Throwable) {
            downloadedFile = null
            UpdateDownloadService.stopProgress(appContext)
            val err = if (cancelRequested) null else UpdateError.UNKNOWN
            stateFlow.update {
                it.copy(downloading = false, downloadProgress = null, downloaded = false, error = err)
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
                it.copy(downloaded = false, installing = false, error = UpdateError.INSTALL)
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
            stateFlow.update { it.copy(installing = false, error = null, needsInstallPermission = false) }
            true
        } catch (_: Throwable) {
            stateFlow.update { it.copy(installing = false, error = UpdateError.INSTALL) }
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
        } catch (_: Throwable) {
            stateFlow.update { it.copy(error = UpdateError.INSTALL) }
        }
    }

    private suspend fun latestRelease(): GitHubRelease? = withContext(Dispatchers.IO) {
        val request = Request.Builder()
            .url("https://api.github.com/repos/${BuildConfig.UPDATE_REPO}/releases?per_page=30")
            .header("Accept", "application/vnd.github+json")
            .header("X-GitHub-Api-Version", "2022-11-28")
            .header("User-Agent", "DeskPeer-Android/${BuildConfig.ANDROID_VERSION_NAME}")
            .build()
        client.newCall(request).execute().use { response ->
            if (!response.isSuccessful) throw IOException("GitHub release request failed: ${response.code}")
            val body = response.body?.string() ?: throw IOException("empty release response")
            json.decodeFromString<List<GitHubRelease>>(body)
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

    private suspend fun fetchChecksum(url: String, apkName: String): String = withContext(Dispatchers.IO) {
        val request = Request.Builder()
            .url(url)
            .header("User-Agent", "DeskPeer-Android/${BuildConfig.ANDROID_VERSION_NAME}")
            .build()
        client.newCall(request).execute().use { response ->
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

    private fun downloadAndVerifyApk(update: AvailableUpdate): File {
        val dir = File(appContext.cacheDir, "updates").apply { mkdirs() }
        val target = File(dir, update.apkName)
        val temp = File(dir, "${update.apkName}.part")
        if (temp.exists()) temp.delete()
        if (target.exists()) target.delete()
        val request = Request.Builder()
            .url(update.apkUrl)
            .header("User-Agent", "DeskPeer-Android/${BuildConfig.ANDROID_VERSION_NAME}")
            .build()
        val call = client.newCall(request)
        synchronized(downloadControlLock) {
            if (cancelRequested) {
                throw CancellationException("Download cancelled")
            }
            activeDownloadCall = call
        }
        try {
            call.execute().use { response ->
                if (!response.isSuccessful) throw IOException("APK request failed: ${response.code}")
                val body = response.body ?: throw IOException("empty APK response")
                val total = body.contentLength().takeIf { it > 0 } ?: update.size
                var received = 0L
                var lastProgress = -1
                temp.outputStream().use { output ->
                    body.byteStream().use { input ->
                        val buffer = ByteArray(64 * 1024)
                        while (true) {
                            if (cancelRequested) {
                                throw CancellationException("Download cancelled")
                            }
                            val read = input.read(buffer)
                            if (read < 0) break
                            output.write(buffer, 0, read)
                            received += read
                            if (total > 0) {
                                val progress = (received.toFloat() / total).coerceIn(0f, 1f)
                                val bucket = (progress * 100).toInt()
                                if (bucket != lastProgress) {
                                    lastProgress = bucket
                                    stateFlow.update { it.copy(downloadProgress = progress) }
                                    UpdateDownloadService.updateProgress(appContext, update.version, bucket)
                                }
                            }
                        }
                    }
                }
            }
            verifyApk(temp, update)
            if (!temp.renameTo(target)) {
                temp.copyTo(target, overwrite = true)
                temp.delete()
            }
            return target
        } catch (t: Throwable) {
            temp.delete()
            target.delete()
            throw t
        } finally {
            synchronized(downloadControlLock) {
                if (activeDownloadCall === call) {
                    activeDownloadCall = null
                }
            }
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
