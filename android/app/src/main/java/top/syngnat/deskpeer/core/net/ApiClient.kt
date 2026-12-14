package top.syngnat.deskpeer.core.net


import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import top.syngnat.deskpeer.BuildConfig
import top.syngnat.deskpeer.core.model.AccountPreferences
import top.syngnat.deskpeer.core.model.AuthCapabilitiesResponse
import top.syngnat.deskpeer.core.model.AuthResponse
import top.syngnat.deskpeer.core.model.ChangePasswordBody
import top.syngnat.deskpeer.core.model.ChangePasswordResponse
import top.syngnat.deskpeer.core.model.CreateDeviceRequest
import top.syngnat.deskpeer.core.model.CustomIceConstants
import top.syngnat.deskpeer.core.model.CustomIceRequest
import top.syngnat.deskpeer.core.model.CustomIceResponse
import top.syngnat.deskpeer.core.model.Device
import top.syngnat.deskpeer.core.model.DeviceListResponse
import top.syngnat.deskpeer.core.model.DevicePatch
import top.syngnat.deskpeer.core.model.PasswordResetConfirmBody
import top.syngnat.deskpeer.core.model.PasswordResetRequestBody
import top.syngnat.deskpeer.core.model.PasswordResetRequestResponse
import top.syngnat.deskpeer.core.model.RemoteUpdateAllRequest
import top.syngnat.deskpeer.core.model.RemoteUpdateAllResponse
import top.syngnat.deskpeer.core.model.RemoteUpdateDeviceRequest
import top.syngnat.deskpeer.core.model.RemoteUpdateDeviceResult
import top.syngnat.deskpeer.core.model.WakeDeviceRequest
import top.syngnat.deskpeer.core.model.WakeDeviceResponse
import top.syngnat.deskpeer.core.model.GuestJoinResponse
import top.syngnat.deskpeer.core.model.IceCredentials
import top.syngnat.deskpeer.core.model.PreferencesResponse
import top.syngnat.deskpeer.core.model.QrApproveResponse
import top.syngnat.deskpeer.core.model.UpdatePreferencesRequest
import top.syngnat.deskpeer.core.model.User
import top.syngnat.deskpeer.core.model.Wire
import top.syngnat.deskpeer.core.security.SecureStore
import java.io.IOException
import java.util.concurrent.TimeUnit

class ApiException(
    val status: Int,
    val code: String,
    override val message: String,
    val retryAfterSec: Int? = null,
) : IOException(message)

data class GuestSession(
    val deviceId: String,
    val token: String,
    val target: Device,
)

data class HealthPingResult(
    val rttMs: Long,
    val edgePop: String? = null,
)

class ApiClient(private val secureStore: SecureStore) {
    private val json = defaultJson
    private val mediaType = "application/json; charset=utf-8".toMediaType()
    private val refreshMutex = Mutex()

    private val http = OkHttpClient.Builder()
        .connectTimeout(8, TimeUnit.SECONDS)
        .readTimeout(12, TimeUnit.SECONDS)
        .writeTimeout(12, TimeUnit.SECONDS)
        .callTimeout(15, TimeUnit.SECONDS)
        .retryOnConnectionFailure(true)
        .build()

    @Volatile
    private var baseUrl: String = run {
        val stored = secureStore.serverUrl
        if (isLegacyDefaultServerUrl(stored)) {
            secureStore.setServerUrl("")
        }
        runCatching {
            resolveBaseUrl(stored)
        }.getOrElse {
            validateAndNormalizeBaseUrl(BuildConfig.DEFAULT_SERVER_URL)
        }
    }

    @Volatile
    private var accessToken: String? = null

    @Volatile
    private var refreshToken: String? = null

    @Volatile
    private var accessExpiresAt: Long = 0L

    @Volatile
    private var guestSession: GuestSession? = null

    @Volatile
    private var authEpoch: Long = 0L

    fun currentBaseUrl(): String = baseUrl

    fun websocketClient(): OkHttpClient = http.newBuilder()
        .connectTimeout(12, TimeUnit.SECONDS)
        .readTimeout(0, TimeUnit.MILLISECONDS)
        .callTimeout(0, TimeUnit.MILLISECONDS)
        .pingInterval(20, TimeUnit.SECONDS)
        .build()

    fun configure(baseUrl: String) {
        val normalized = resolveBaseUrl(baseUrl)
        this.baseUrl = normalized
        secureStore.setServerUrl(editableServerUrl(normalized))
    }

    fun restoreRefreshToken() {
        val stored = secureStore.loadSession() ?: return
        refreshToken = stored.refreshToken
    }

    fun hasStoredAccount(): Boolean = refreshToken != null || secureStore.loadSession() != null

    fun hasGuestSession(): Boolean = guestSession != null

    fun guestTarget(): Device? = guestSession?.target

    fun currentUser(): User? = secureStore.loadSession()?.user

    fun currentControllerId(): String? = secureStore.loadSession()?.controllerDeviceId

    suspend fun saveControllerId(deviceId: String) = withContext(Dispatchers.IO) {
        refreshMutex.withLock {
            secureStore.setControllerDeviceId(deviceId)
        }
    }

    suspend fun login(email: String, password: String): User {
        val response = request<AuthResponse>(
            method = "POST",
            path = "/api/v1/auth/login",
            body = mapOf("email" to email.trim(), "password" to password),
            authenticated = false,
        )
        applyAuth(response)
        secureStore.setLastEmail(response.user.email)
        return response.user
    }

    suspend fun fetchAuthCapabilities(): AuthCapabilitiesResponse {
        return request(
            method = "GET",
            path = "/api/v1/auth/capabilities",
            authenticated = false,
            allowRefresh = false,
        )
    }

    suspend fun requestRegistrationCode(email: String, locale: String): PasswordResetRequestResponse {
        return request(
            method = "POST",
            path = "/api/v1/auth/register/request-code",
            body = PasswordResetRequestBody(email = email.trim(), locale = locale.trim()),
            authenticated = false,
            allowRefresh = false,
        )
    }

    suspend fun register(email: String, password: String, code: String = ""): User {
        val payload = linkedMapOf(
            "email" to email.trim(),
            "password" to password,
        )
        val trimmedCode = code.trim()
        if (trimmedCode.isNotEmpty()) {
            payload["code"] = trimmedCode
        }
        val response = request<AuthResponse>(
            method = "POST",
            path = "/api/v1/auth/register",
            body = payload,
            authenticated = false,
        )
        applyAuth(response)
        secureStore.setLastEmail(response.user.email)
        return response.user
    }

    suspend fun requestPasswordReset(email: String, locale: String): PasswordResetRequestResponse {
        return request(
            method = "POST",
            path = "/api/v1/auth/password-reset/request",
            body = PasswordResetRequestBody(email = email.trim(), locale = locale.trim()),
            authenticated = false,
            allowRefresh = false,
        )
    }

    suspend fun confirmPasswordReset(email: String, code: String, newPassword: String) {
        request<Unit>(
            method = "POST",
            path = "/api/v1/auth/password-reset/confirm",
            body = PasswordResetConfirmBody(
                email = email.trim(),
                code = code.trim(),
                newPassword = newPassword,
            ),
            authenticated = false,
            allowRefresh = false,
        )
    }

    suspend fun changePassword(currentPassword: String, newPassword: String): User {
        val response = request<ChangePasswordResponse>(
            method = "POST",
            path = "/api/v1/auth/change-password",
            body = ChangePasswordBody(
                currentPassword = currentPassword,
                newPassword = newPassword,
            ),
            authenticated = true,
        )
        applyAuth(response.toAuthResponse())
        secureStore.setLastEmail(response.user.email)
        return response.user
    }

    suspend fun restoreAccount(): User? {
        if (refreshToken == null) restoreRefreshToken()
        if (refreshToken == null) return null
        return refreshMutex.withLock {
            if (hasFreshAccessToken()) return@withLock secureStore.loadSession()?.user
            refreshLocked()
        }
    }

    suspend fun logout() = withContext(Dispatchers.IO) {
        val token = refreshMutex.withLock {
            val existing = refreshToken ?: secureStore.loadSession()?.refreshToken
            clearAccount()
            existing
        }
        if (token != null) {
            runCatching {
                request<Unit>(
                    method = "POST",
                    path = "/api/v1/auth/logout",
                    body = mapOf("refresh_token" to token),
                    authenticated = false,
                    allowRefresh = false,
                )
            }
        }
    }

    suspend fun listDevices(): List<Device> {
        return request<DeviceListResponse>(
            method = "GET",
            path = "/api/v1/devices",
            authenticated = true,
        ).devices
    }

    suspend fun getDevice(id: String): Device {
        return request(
            method = "GET",
            path = "/api/v1/devices/$id",
            authenticated = true,
        )
    }

    suspend fun createControllerDevice(name: String, platform: String, publicKey: String): Device {
        return request(
            method = "POST",
            path = "/api/v1/devices",
            body = CreateDeviceRequest(name, platform, publicKey, "controller"),
            authenticated = true,
        )
    }

    suspend fun ice(): IceCredentials {
        return request(
            method = "GET",
            path = if (guestSession != null) "/api/v1/guest/ice" else "/api/v1/ice",
            authenticated = true,
            useGuest = guestSession != null,
        )
    }

    suspend fun getCustomIce(): CustomIceResponse {
        return try {
            request(
                method = "GET",
                path = "/api/v1/ice/custom",
                authenticated = true,
            )
        } catch (error: ApiException) {
            if (error.status == 404) {
                CustomIceResponse(mode = CustomIceConstants.MODE_OFF)
            } else {
                throw error
            }
        }
    }

    suspend fun updateCustomIce(request: CustomIceRequest): CustomIceResponse {
        return request(
            method = "PUT",
            path = "/api/v1/ice/custom",
            body = request,
            authenticated = true,
        )
    }

    suspend fun deleteCustomIce(): CustomIceResponse {
        return request(
            method = "DELETE",
            path = "/api/v1/ice/custom",
            authenticated = true,
        )
    }

    suspend fun joinGuest(code: String): GuestJoinResponse {
        val response: GuestJoinResponse = request(
            method = "POST",
            path = "/api/v1/guest/join",
            body = mapOf("code" to normalizeRemoteCode(code)),
            authenticated = false,
        )
        guestSession = GuestSession(response.deviceId, response.token, response.target)
        return response
    }

    fun clearGuest() {
        guestSession = null
    }

    suspend fun signalToken(): String {
        guestSession?.let { return it.token }
        ensureAccountAccess()
        return accessToken ?: throw ApiException(401, "unauthorized", "missing access token")
    }

    suspend fun forceRefreshSignalToken(): String {
        guestSession?.let { return it.token }
        refreshMutex.withLock {
            accessToken = null
            accessExpiresAt = 0L
            refreshLocked()
        }
        return accessToken ?: throw ApiException(401, "unauthorized", "missing access token")
    }

    fun signalUrl(): String {
        val builder = baseUrl.toHttpUrl().newBuilder()
        builder.encodedPath(if (guestSession != null) "/ws/guest" else "/ws")
        builder.query(null)
        builder.fragment(null)
        return builder.build().toString()
    }

    fun signalDeviceId(): String {
        return guestSession?.deviceId
            ?: secureStore.loadSession()?.controllerDeviceId
            ?: throw ApiException(409, "controller_missing", "controller device is not ready")
    }

    suspend fun checkHealth(): Boolean {
        return runCatching {
            request<Map<String, String>>("GET", "/healthz", authenticated = false)
        }.isSuccess
    }

    private suspend fun pingHealthOnce(): HealthPingResult = withContext(Dispatchers.IO) {
        val started = System.nanoTime()
        val response = executeRaw("GET", "/healthz", null, null)
        response.use {
            val text = it.body?.string().orEmpty()
            if (!it.isSuccessful) {
                throw parseError(it.code, text)
            }
            if (text.isBlank()) {
                throw ApiException(it.code, "empty_response", "The server returned an empty response")
            }
            json.decodeFromString<Map<String, String>>(text)
            val elapsedMs = maxOf(1L, (System.nanoTime() - started) / 1_000_000L)
            HealthPingResult(
                rttMs = elapsedMs,
                edgePop = parseCloudflareRayPop(it.header("CF-Ray")),
            )
        }
    }

    suspend fun pingHealthInfo(warmUp: Boolean = true, samples: Int = 1): HealthPingResult {
        val first = pingHealthOnce()
        if (!warmUp || samples <= 0 || first.rttMs >= 3_000L) {
            return first
        }
        val warmResults = mutableListOf<HealthPingResult>()
        for (i in 0 until samples) {
            try {
                warmResults.add(pingHealthOnce())
            } catch (e: CancellationException) {
                throw e
            } catch (_: Throwable) {
            }
        }
        return selectWarmPingResult(first, warmResults)
    }

    suspend fun pingHealth(): Long = pingHealthInfo(warmUp = true, samples = 1).rttMs

    suspend fun getPreferences(): PreferencesResponse {
        return request(
            method = "GET",
            path = "/api/v1/account/preferences",
            authenticated = true,
        )
    }

    suspend fun updatePreferences(prefs: AccountPreferences): PreferencesResponse {
        return request(
            method = "PUT",
            path = "/api/v1/account/preferences",
            body = prefs.toUpdateRequest(),
            authenticated = true,
        )
    }

    suspend fun updateDevice(id: String, patch: DevicePatch): Device {
        return request(
            method = "PATCH",
            path = "/api/v1/devices/$id",
            body = patch,
            authenticated = true,
        )
    }

    suspend fun wakeDevice(id: String, body: WakeDeviceRequest = WakeDeviceRequest()): WakeDeviceResponse {
        val encodedId = java.net.URLEncoder.encode(id.trim(), "UTF-8")
        return request(
            method = "POST",
            path = "/api/v1/devices/$encodedId/wake",
            body = body,
            authenticated = true,
        )
    }

    suspend fun triggerDeviceUpdate(id: String, targetVersion: String = ""): RemoteUpdateDeviceResult {
        val encodedId = java.net.URLEncoder.encode(id.trim(), "UTF-8")
        return request(
            method = "POST",
            path = "/api/v1/devices/$encodedId/update",
            body = RemoteUpdateDeviceRequest(targetVersion = targetVersion.trim()),
            authenticated = true,
        )
    }

    suspend fun triggerUpdateAllDevices(targetVersion: String = ""): RemoteUpdateAllResponse {
        return request(
            method = "POST",
            path = "/api/v1/devices/update-all",
            body = RemoteUpdateAllRequest(targetVersion = targetVersion.trim()),
            authenticated = true,
        )
    }

    suspend fun approveQrAuth(qrIdOrUri: String): QrApproveResponse {
        val qrId = extractQrSessionId(qrIdOrUri)
            ?: throw IllegalArgumentException("Invalid QR session ID")
        val encodedId = java.net.URLEncoder.encode(qrId, "UTF-8")
        return request(
            method = "POST",
            path = "/api/v1/auth/qr/$encodedId/approve",
            body = emptyMap<String, String>(),
            authenticated = true,
        )
    }

    private suspend fun applyAuth(response: AuthResponse) = withContext(Dispatchers.IO) {
        refreshMutex.withLock {
            authEpoch += 1
            accessToken = response.accessToken
            refreshToken = response.refreshToken
            accessExpiresAt = System.currentTimeMillis() + response.expiresIn * 1000L
            guestSession = null
            val existing = secureStore.loadSession()
            val existingController = existing
                ?.takeIf { it.user.id == response.user.id }
                ?.controllerDeviceId
            secureStore.saveSession(response.refreshToken, response.user, existingController)
        }
    }

    private suspend fun ensureAccountAccess() {
        if (hasFreshAccessToken()) return
        refreshMutex.withLock {
            if (!hasFreshAccessToken()) refreshLocked()
        }
    }

    private fun hasFreshAccessToken(): Boolean {
        return !accessToken.isNullOrBlank() && accessExpiresAt > System.currentTimeMillis() + 60_000L
    }

    private suspend fun refreshLocked(): User? {
        val epoch = authEpoch
        val token = refreshToken ?: secureStore.loadSession()?.refreshToken
            ?: throw ApiException(401, "invalid_refresh_token", "session expired")
        val response: AuthResponse = try {
            request(
                method = "POST",
                path = "/api/v1/auth/refresh",
                body = mapOf("refresh_token" to token),
                authenticated = false,
                allowRefresh = false,
            )
        } catch (error: ApiException) {
            if (error.status == 401 && epoch == authEpoch) clearAccount()
            throw error
        }
        if (epoch != authEpoch) {
            throw ApiException(401, "session_changed", "session changed")
        }
        accessToken = response.accessToken
        refreshToken = response.refreshToken
        accessExpiresAt = System.currentTimeMillis() + response.expiresIn * 1000L
        val controllerId = secureStore.loadSession()?.controllerDeviceId
        secureStore.saveSession(response.refreshToken, response.user, controllerId)
        return response.user
    }

    private fun clearAccount() {
        authEpoch += 1
        accessToken = null
        refreshToken = null
        accessExpiresAt = 0L
        guestSession = null
        secureStore.clearAuth()
    }

    private suspend inline fun <reified T> request(
        method: String,
        path: String,
        body: Any? = null,
        authenticated: Boolean,
        allowRefresh: Boolean = true,
        useGuest: Boolean = false,
    ): T = withContext(Dispatchers.IO) {
        var refreshed = false
        while (true) {
            val guest = if (useGuest) guestSession else null
            if (authenticated && guest == null) ensureAccountAccess()
            val token = when {
                !authenticated -> null
                guest != null -> guest.token
                else -> accessToken
            }
            val response = executeRaw(method, path, body, token)
            val statusCode = response.code
            val retryAfterHeader = response.header("Retry-After")
            val text = response.use { it.body?.string().orEmpty() }
            if (statusCode == 401 && authenticated && guest == null && allowRefresh && !refreshed) {
                val parsed = parseError(statusCode, text, retryAfterHeader)
                if (parsed.code != "invalid_current_password") {
                    refreshed = true
                    refreshMutex.withLock {
                        if (accessToken == token || !hasFreshAccessToken()) refreshLocked()
                    }
                    continue
                }
                throw parsed
            }
            if (statusCode !in 200..299) {
                throw parseError(statusCode, text, retryAfterHeader)
            }
            val result: T = when {
                T::class == Unit::class -> {
                    @Suppress("UNCHECKED_CAST")
                    Unit as T
                }
                text.isBlank() -> throw ApiException(statusCode, "empty_response", "The server returned an empty response")
                else -> json.decodeFromString<T>(text)
            }
            return@withContext result
        }
        error("unreachable")
    }

    private fun executeRaw(
        method: String,
        path: String,
        body: Any?,
        token: String?,
    ): Response {
        val payload = body?.let(::serializeBody)
        val requestBuilder = Request.Builder()
            .url(baseUrl + path)
            .header("Accept", "application/json")
            .header("User-Agent", "DeskPeer-Android/${BuildConfig.ANDROID_VERSION_NAME}")
        if (token != null) requestBuilder.header("Authorization", "Bearer $token")
        when (method) {
            "GET" -> requestBuilder.get()
            "POST" -> requestBuilder.post((payload ?: "{}").toRequestBody(mediaType))
            "PUT" -> requestBuilder.put((payload ?: "{}").toRequestBody(mediaType))
            "PATCH" -> requestBuilder.patch((payload ?: "{}").toRequestBody(mediaType))
            "DELETE" -> requestBuilder.delete()
            else -> error("unsupported method $method")
        }
        return http.newCall(requestBuilder.build()).execute()
    }

    private fun serializeBody(body: Any): String = serializeRequestBody(json, body)
    private fun parseError(status: Int, text: String, retryAfterHeader: String? = null): ApiException =
        parseApiError(json, status, text, retryAfterHeader)

    companion object {
        private val QR_ID_REGEX = Regex("^[A-Za-z0-9._-]{4,128}$")

        internal val defaultJson = Json {
            ignoreUnknownKeys = true
            encodeDefaults = true
            explicitNulls = false
        }

        internal fun parseApiError(
            json: Json,
            status: Int,
            text: String,
            retryAfterHeader: String? = null,
        ): ApiException {
            val headerRetry = retryAfterHeader?.trim()?.toIntOrNull()?.takeIf { it > 0 }
            return runCatching {
                val element = json.parseToJsonElement(text)
                val obj = element as? kotlinx.serialization.json.JsonObject
                val err = obj?.get("error") as? kotlinx.serialization.json.JsonObject
                val code = (err?.get("code") as? kotlinx.serialization.json.JsonPrimitive)?.content.orEmpty()
                val message = (err?.get("message") as? kotlinx.serialization.json.JsonPrimitive)?.content
                val bodyRetry = (obj?.get("retry_after_sec") as? kotlinx.serialization.json.JsonPrimitive)?.content?.toIntOrNull()?.takeIf { it > 0 }
                ApiException(status, code, message ?: "Request failed", bodyRetry ?: headerRetry)
            }.getOrElse {
                ApiException(status, "http_$status", text.ifBlank { "Request failed with HTTP $status" }, headerRetry)
            }
        }

        internal fun serializeRequestBody(json: Json, body: Any): String = when (body) {
            is CreateDeviceRequest -> json.encodeToString(CreateDeviceRequest.serializer(), body)
            is CustomIceRequest -> json.encodeToString(CustomIceRequest.serializer(), body)
            is AccountPreferences -> json.encodeToString(AccountPreferences.serializer(), body)
            is UpdatePreferencesRequest -> json.encodeToString(UpdatePreferencesRequest.serializer(), body)
            is DevicePatch -> json.encodeToString(DevicePatch.serializer(), body)
            is WakeDeviceRequest -> json.encodeToString(WakeDeviceRequest.serializer(), body)
            is RemoteUpdateDeviceRequest -> json.encodeToString(RemoteUpdateDeviceRequest.serializer(), body)
            is RemoteUpdateAllRequest -> json.encodeToString(RemoteUpdateAllRequest.serializer(), body)
            is PasswordResetRequestBody -> json.encodeToString(PasswordResetRequestBody.serializer(), body)
            is PasswordResetConfirmBody -> json.encodeToString(PasswordResetConfirmBody.serializer(), body)
            is ChangePasswordBody -> json.encodeToString(ChangePasswordBody.serializer(), body)
            is Map<*, *> -> buildJsonObject {
                body.forEach { (key, value) ->
                    if (key is String && value != null) {
                        put(key, JsonPrimitive(value.toString()))
                    }
                }
            }.toString()
            else -> error("unsupported request body type ${body::class.java.name}")
        }

        fun parseCloudflareRayPop(cfRay: String?): String? {
            val trimmed = cfRay?.trim().orEmpty()
            if (trimmed.isEmpty()) return null
            val idx = trimmed.lastIndexOf('-')
            if (idx < 0 || idx + 1 >= trimmed.length) return null
            val pop = trimmed.substring(idx + 1).trim().uppercase()
            if (pop.length != 3) return null
            return if (pop.all { it in 'A'..'Z' }) pop else null
        }

        fun selectWarmPingResult(
            first: HealthPingResult,
            warmSamples: List<HealthPingResult>,
        ): HealthPingResult {
            if (warmSamples.isEmpty()) return first
            val bestRtt = warmSamples.minOf { it.rttMs }
            val pop = warmSamples.lastOrNull { !it.edgePop.isNullOrBlank() }?.edgePop ?: first.edgePop
            return HealthPingResult(rttMs = bestRtt, edgePop = pop)
        }

        fun formatRttBadge(rttMs: Long, edgePop: String?): String {
            val pop = edgePop?.trim().orEmpty()
            return if (pop.isNotEmpty()) "$rttMs ms · $pop" else "$rttMs ms"
        }

        fun extractQrSessionId(qrIdOrUri: String): String? {
            val raw = qrIdOrUri.trim()
            if (raw.isEmpty()) return null
            val parsedUri = raw.toHttpUrlOrNull()
            val candidate = when {
                parsedUri != null -> parsedUri.queryParameter("id").orEmpty().trim()
                raw.contains("id=") -> raw.substringAfter("id=").substringBefore("&").trim()
                else -> raw
            }
            return candidate.takeIf { QR_ID_REGEX.matches(it) }
        }

        fun normalizeRemoteCode(raw: String): String = raw.filter(Char::isDigit).take(9)

        fun displayRemoteCode(raw: String): String {
            val digits = normalizeRemoteCode(raw)
            return digits.chunked(3).joinToString("-")
        }

        private val LEGACY_DEFAULT_SERVER_URLS = setOf(
            "https://signal.syngnat.top:8443",
            "https://signal.syngnat.top",
            "https://signal-direct.syngnat.top:8443",
            "https://signal-direct.syngnat.top",
        )

        fun isLegacyDefaultServerUrl(raw: String): Boolean {
            val trimmed = raw.trim().trimEnd('/').lowercase()
            return trimmed in LEGACY_DEFAULT_SERVER_URLS
        }

        fun isDefaultServerUrl(raw: String): Boolean {
            val trimmed = raw.trim().trimEnd('/')
            return trimmed.isBlank() ||
                trimmed.equals(BuildConfig.DEFAULT_SERVER_URL.trimEnd('/'), ignoreCase = true) ||
                isLegacyDefaultServerUrl(trimmed)
        }

        fun editableServerUrl(raw: String): String {
            val trimmed = raw.trim().trimEnd('/')
            return if (isDefaultServerUrl(trimmed)) "" else trimmed
        }

        fun resolveBaseUrl(raw: String): String {
            return if (isDefaultServerUrl(raw)) {
                validateAndNormalizeBaseUrl(BuildConfig.DEFAULT_SERVER_URL)
            } else {
                validateAndNormalizeBaseUrl(raw)
            }
        }

        fun validateAndNormalizeBaseUrl(raw: String): String {
            val value = raw.trim().trimEnd('/')
            require(value.isNotBlank()) { "server URL is required" }
            val parsed = value.toHttpUrlOrNull()
                ?: throw IllegalArgumentException("Invalid server URL")
            val validScheme = parsed.scheme == "https" || (BuildConfig.IS_DEV && parsed.scheme == "http")
            require(validScheme) { "The server URL must use HTTPS" }
            require(
                parsed.host.isNotBlank() &&
                    parsed.encodedQuery == null &&
                    parsed.encodedFragment == null &&
                    parsed.username.isEmpty() &&
                    parsed.password.isEmpty(),
            ) {
                "Invalid server URL"
            }
            return parsed.toString().trimEnd('/')
        }
    }
}
