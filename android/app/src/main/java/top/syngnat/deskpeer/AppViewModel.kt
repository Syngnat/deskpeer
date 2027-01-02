package top.syngnat.deskpeer

import android.app.Application
import android.content.Context
import android.net.Uri
import android.os.Build
import android.provider.OpenableColumns
import android.webkit.MimeTypeMap
import java.io.ByteArrayOutputStream
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.TimeoutCancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.updateAndGet
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeout
import kotlinx.serialization.json.decodeFromJsonElement
import top.syngnat.deskpeer.core.i18n.AppLanguage
import top.syngnat.deskpeer.core.model.AccountPreferences
import top.syngnat.deskpeer.core.model.AgentHistoryItem
import top.syngnat.deskpeer.core.model.ClientHelloPayload
import top.syngnat.deskpeer.core.model.CustomIceRequest
import top.syngnat.deskpeer.core.model.CustomIceResponse
import top.syngnat.deskpeer.core.model.Device
import top.syngnat.deskpeer.core.model.DevicePatch
import top.syngnat.deskpeer.core.model.DeviceUpdateStatus
import top.syngnat.deskpeer.core.model.IceCredentials
import top.syngnat.deskpeer.core.model.Permissions
import top.syngnat.deskpeer.core.model.PresencePayload
import top.syngnat.deskpeer.core.model.SessionKind
import top.syngnat.deskpeer.core.model.TurnNodeInfo
import top.syngnat.deskpeer.core.model.User
import top.syngnat.deskpeer.core.model.Wire
import top.syngnat.deskpeer.core.model.payloadOf
import top.syngnat.deskpeer.core.model.protocolEnvelope
import top.syngnat.deskpeer.core.model.WakeDeviceRequest
import top.syngnat.deskpeer.core.net.ApiClient
import top.syngnat.deskpeer.core.net.ApiException
import top.syngnat.deskpeer.core.net.NatProbe
import top.syngnat.deskpeer.core.net.SignalEvent
import top.syngnat.deskpeer.core.net.SignalSocket
import top.syngnat.deskpeer.core.net.WakeOutcomePolicy
import top.syngnat.deskpeer.core.session.AgentInteractionMode
import top.syngnat.deskpeer.core.session.AgentPersistedSession
import top.syngnat.deskpeer.core.session.AgentReconnectPolicy
import top.syngnat.deskpeer.core.session.AgentSessionSnapshot
import top.syngnat.deskpeer.core.session.GuestJoinInputValidation
import top.syngnat.deskpeer.core.session.GuestJoinValidator
import top.syngnat.deskpeer.core.session.DecoderMode
import top.syngnat.deskpeer.core.session.P2P_DEFAULT_MAX_BITRATE_MBPS
import top.syngnat.deskpeer.core.session.P2P_DEFAULT_MIN_BITRATE_MBPS
import top.syngnat.deskpeer.core.session.SessionBackgroundPolicy
import top.syngnat.deskpeer.core.session.SessionChromeState
import top.syngnat.deskpeer.core.session.SessionEngine
import top.syngnat.deskpeer.core.session.SessionPhase
import top.syngnat.deskpeer.core.session.SessionUiState
import top.syngnat.deskpeer.core.session.TurnNodeProbeResult
import top.syngnat.deskpeer.core.session.VideoCodec
import top.syngnat.deskpeer.core.session.extractTurnNodes
import top.syngnat.deskpeer.core.session.normalizeTurnHost
import top.syngnat.deskpeer.core.session.probeTurnNodes
import top.syngnat.deskpeer.core.session.resolveActiveTurnMaxKbps
import top.syngnat.deskpeer.core.session.toChromeState
import top.syngnat.deskpeer.core.update.UpdateProxyConfig
import top.syngnat.deskpeer.core.update.UpdateSourceMode
import top.syngnat.deskpeer.core.update.UpdateSourceProbeSummary
import top.syngnat.deskpeer.core.update.UpdateUiState
import top.syngnat.deskpeer.core.update.isRemoteHostOutdated
import top.syngnat.deskpeer.core.update.maxHostVersion
import top.syngnat.deskpeer.core.update.normalizeHostVersion
import top.syngnat.deskpeer.core.update.summarizeRemoteUpdateFleet
import top.syngnat.deskpeer.service.SessionForegroundService
import top.syngnat.deskpeer.service.SessionServiceBus
import org.webrtc.HardwareVideoDecodeCapabilities
import java.net.ConnectException
import java.net.SocketTimeoutException
import java.net.UnknownHostException
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicLong

data class AppUiState(
    val booting: Boolean = true,
    val loggedIn: Boolean = false,
    val guestMode: Boolean = false,
    val user: User? = null,
    val devices: List<Device> = emptyList(),
    val busy: Boolean = false,
    val error: String? = null,
    val notice: String? = null,
    val serverUrl: String = "",
    val forceTurn: Boolean = false,
    val decoderMode: DecoderMode = DecoderMode.HARDWARE,
    val hardwareDecodeCodecs: Set<VideoCodec> = emptySet(),
    val accountPreferences: AccountPreferences = AccountPreferences(),
    val signalRttMs: Long? = null,
    val signalEdgePop: String? = null,
    val recentGuestCodes: List<String> = emptyList(),
    val trackpadSensitivity: Float = 1.0f,
    val hapticFeedback: Boolean = true,
    val biometricLock: Boolean = false,
    val defaultPointerMode: String = "direct_touch",
    val preferredTurnNode: String = "",
    val turnNodes: List<TurnNodeInfo> = emptyList(),
    val turnProbes: Map<String, TurnNodeProbeResult> = emptyMap(),
    val turnProbeBusy: Boolean = false,
    val activeTurnHost: String = "",
    val customIce: CustomIceResponse = CustomIceResponse(),
    val customIceSaving: Boolean = false,
    val customIceError: String? = null,
    val customIceNotice: String? = null,
    val updateProxy: UpdateProxyConfig = UpdateProxyConfig(),
    val updateProxyTesting: Boolean = false,
    val updateProxyError: String? = null,
    val updateProxyNotice: String? = null,
    val updateSourceMode: UpdateSourceMode = UpdateSourceMode.AUTO,
    val updateSourceProbing: Boolean = false,
    val updateSourceProbe: UpdateSourceProbeSummary? = null,
    val updateMirrorConfigured: Boolean = BuildConfig.DESKPEER_MIRROR_BASE.isNotBlank(),
    val latestKnownHostVersion: String = normalizeHostVersion(BuildConfig.VERSION_NAME),
    val remoteUpdateAllBusy: Boolean = false,
    val remoteUpdateDeviceBusyIds: Set<String> = emptySet(),
    val passwordResetOpen: Boolean = false,
    val passwordResetInitialEmail: String = "",
    val passwordResetSending: Boolean = false,
    val passwordResetSubmitting: Boolean = false,
    val passwordResetCooldownSec: Int = 0,
    val passwordResetError: String? = null,
    val passwordResetNotice: String? = null,
    val registerCodeRequired: Boolean = true,
    val registerCodeSending: Boolean = false,
    val registerCodeCooldownSec: Int = 0,
    val registerCodeNotice: String? = null,
    val changePasswordOpen: Boolean = false,
    val changePasswordBusy: Boolean = false,
    val changePasswordError: String? = null,
)

class AppViewModel(application: Application) : AndroidViewModel(application) {
    private val app = application as DeskPeerApp
    private val container = app.container
    private val secureStore = container.secureStore
    private val api = container.api
    private val identity = container.identity
    private val preferences = app.getSharedPreferences("deskpeer_preferences_v1", Context.MODE_PRIVATE)
    private val hardwareDecodeCodecs: Set<VideoCodec> = runCatching {
        HardwareVideoDecodeCapabilities.supportedCodecs()
            .mapNotNull { VideoCodec.fromRtpName(it) }
            .toSet()
    }.getOrDefault(emptySet())
    private val initialDecoderMode: DecoderMode = DecoderMode.fromPref(
        preferences.getString("decoder_mode", null),
        preferences.getBoolean("force_software_decode", false),
    ).let { if (it == DecoderMode.HARDWARE && hardwareDecodeCodecs.isEmpty()) DecoderMode.SOFTWARE else it }

    private val initialAccountPrefs = secureStore.loadAccountPreferences().let { prefs ->
        val normalizedCodec = prefs.defaultCodec.trim().lowercase().let {
            if (it.isBlank() || it == "auto") "hevc" else it
        }
        if (prefs.defaultCodec == normalizedCodec) prefs else prefs.copy(defaultCodec = normalizedCodec)
    }

    private val _accountPreferences = MutableStateFlow(initialAccountPrefs)
    val accountPreferences: StateFlow<AccountPreferences> = _accountPreferences

    private val _uiState = MutableStateFlow(
        AppUiState(
            serverUrl = api.currentBaseUrl(),
            forceTurn = preferences.getBoolean("force_turn", initialAccountPrefs.defaultTurn),
            decoderMode = initialDecoderMode,
            hardwareDecodeCodecs = hardwareDecodeCodecs,
            accountPreferences = initialAccountPrefs,
            recentGuestCodes = secureStore.loadRecentGuestCodes(),
            trackpadSensitivity = secureStore.trackpadSensitivity,
            hapticFeedback = secureStore.hapticFeedback,
            biometricLock = secureStore.biometricLock,
            defaultPointerMode = secureStore.defaultPointerMode,
            preferredTurnNode = secureStore.preferredTurnNode,
            updateProxy = secureStore.loadUpdateProxy(),
            updateSourceMode = secureStore.loadUpdateSourceMode(),
            updateMirrorConfigured = container.update.isMirrorConfigured(),
        ),
    )
    val uiState: StateFlow<AppUiState> = _uiState

    private val _booting = MutableStateFlow(true)
    val booting: StateFlow<Boolean> = _booting

    private val _errorMessage = MutableStateFlow<String?>(null)
    val errorMessage: StateFlow<String?> = _errorMessage

    private val _noticeMessage = MutableStateFlow<String?>(null)
    val noticeMessage: StateFlow<String?> = _noticeMessage

    private val _sessionState = MutableStateFlow<SessionUiState?>(null)
    val sessionState: StateFlow<SessionUiState?> = _sessionState

    private val _hasSession = MutableStateFlow(false)
    val hasSession: StateFlow<Boolean> = _hasSession

    private val _pendingSessionWarning = MutableStateFlow<String?>(null)
    val pendingSessionWarning: StateFlow<String?> = _pendingSessionWarning

    private val _sessionChromeState = MutableStateFlow<SessionChromeState?>(null)
    val sessionChromeState: StateFlow<SessionChromeState?> = _sessionChromeState

    val updateState: StateFlow<UpdateUiState> = container.update.state

    fun isLoggedInSnapshot(): Boolean = _uiState.value.loggedIn

    private inline fun updateUi(transform: (AppUiState) -> AppUiState) {
        val updated = _uiState.updateAndGet(transform)
        _booting.value = updated.booting
        _errorMessage.value = updated.error
        _noticeMessage.value = updated.notice
    }

    private fun publishSessionState(state: SessionUiState?) {
        _sessionState.value = state
        _hasSession.value = state != null
        _pendingSessionWarning.value = state?.warning?.takeIf { state.phase != SessionPhase.CONNECTED }
        _sessionChromeState.value = state?.toChromeState()
    }

    @Volatile
    private var sessionEngine: SessionEngine? = null
    private var sessionJob: Job? = null
    private var deviceRefreshJob: Job? = null
    private var accountSyncJob: Job? = null
    @Volatile
    private var accountSyncSocket: SignalSocket? = null
    private var prefsUpdateJob: Job? = null
    private var lastSyncedAccountPrefs: AccountPreferences = initialAccountPrefs
    private var lastSessionTarget: Device? = null
    private var lastSessionPin: String? = null
    private var lastSessionGuest: Boolean = false
    private var lastSessionPermissions: Permissions? = null
    private var lastSessionForceTurn: Boolean? = null
    private var lastSessionKind: String = SessionKind.DESKTOP
    @Volatile
    private var appInForeground: Boolean = true
    private var p2pAutoRetryCount: Int = 0
    private var agentReconnectCount: Int = 0
    private var agentReconnectJob: Job? = null
    @Volatile
    private var userDisconnectedSession: Boolean = false
    private var pendingGuestPin: String? = null
    @Volatile
    private var registeredControllerId: String? = null
    @Volatile
    private var lastSignalPingSuccessMs: Long = 0L
    private val natWarmupInFlight = AtomicBoolean(false)
    private var turnProbeJob: Job? = null
    private val turnProbeInFlight = AtomicBoolean(false)
    private val turnProbeGen = AtomicLong(0L)
    @Volatile
    private var lastTurnProbedAtMs: Long = 0L
    private var customIceJob: Job? = null
    private var passwordResetCooldownJob: Job? = null
    private var registerCodeCooldownJob: Job? = null
    private var authCapsLoadedUrl: String? = null

    private fun loadPersistedAgentSession(deviceId: String): AgentPersistedSession? {
        if (deviceId.isBlank()) return null
        return AgentPersistedSession.decode(
            preferences.getString(AgentPersistedSession.prefKey(deviceId), null),
        )
    }

    private fun savePersistedAgentSession(deviceId: String, session: AgentPersistedSession) {
        if (deviceId.isBlank() || !session.isMeaningful) return
        preferences.edit()
            .putString(AgentPersistedSession.prefKey(deviceId), AgentPersistedSession.encode(session))
            .apply()
    }

    init {
        viewModelScope.launch {
            SessionServiceBus.disconnectRequests.collect {
                userDisconnectedSession = true
                agentReconnectJob?.cancel()
                agentReconnectJob = null
                pendingGuestPin = null
                sessionEngine?.close()
                SessionForegroundService.stop(app)
            }
        }
        viewModelScope.launch {
            container.update.state.collect { st ->
                val latest = maxHostVersion(BuildConfig.VERSION_NAME, st.available?.version.orEmpty())
                if (latest.isNotEmpty() && latest != _uiState.value.latestKnownHostVersion) {
                    updateUi { it.copy(latestKnownHostVersion = latest) }
                }
            }
        }
        pingSignaling()
        refreshAuthCapabilities()
        restoreSession()
    }

    fun restoreSession() {
        viewModelScope.launch {
            updateUi { it.copy(booting = true, error = null) }
            try {
                withTimeout(15_000) {
                    withContext(Dispatchers.IO) {
                        api.restoreRefreshToken()
                    }
                    val user = api.restoreAccount()
                    if (user == null) {
                        updateUi {
                            it.copy(
                                booting = false,
                                loggedIn = false,
                                user = null,
                                devices = emptyList(),
                                serverUrl = api.currentBaseUrl(),
                            )
                        }
                        return@withTimeout
                    }
                    completeAccountLogin(user)
                }
            } catch (_: TimeoutCancellationException) {
                updateUi {
                    it.copy(
                        booting = false,
                        loggedIn = false,
                        user = null,
                        devices = emptyList(),
                        error = app.getString(R.string.error_timeout),
                        serverUrl = api.currentBaseUrl(),
                    )
                }
            } catch (error: Throwable) {
                updateUi {
                    it.copy(
                        booting = false,
                        loggedIn = false,
                        user = null,
                        devices = emptyList(),
                        error = humanError(error),
                        serverUrl = api.currentBaseUrl(),
                    )
                }
            }
        }
    }

    fun login(email: String, password: String, onSuccess: () -> Unit) {
        if (_uiState.value.busy) return
        viewModelScope.launch {
            updateUi { it.copy(busy = true, error = null, notice = null) }
            try {
                val user = api.login(email, password)
                completeAccountLogin(user)
                onSuccess()
            } catch (error: Throwable) {
                updateUi { it.copy(error = humanError(error)) }
            } finally {
                updateUi { it.copy(busy = false) }
            }
        }
    }

    fun register(email: String, password: String, code: String = "", onSuccess: () -> Unit) {
        if (_uiState.value.busy) return
        viewModelScope.launch {
            updateUi { it.copy(busy = true, error = null, notice = null) }
            try {
                val user = api.register(email, password, code)
                registerCodeCooldownJob?.cancel()
                registerCodeCooldownJob = null
                updateUi { it.copy(registerCodeCooldownSec = 0, registerCodeNotice = null) }
                completeAccountLogin(user)
                onSuccess()
            } catch (error: Throwable) {
                updateUi { it.copy(error = humanError(error)) }
            } finally {
                updateUi { it.copy(busy = false) }
            }
        }
    }

    fun refreshAuthCapabilities(force: Boolean = false) {
        val targetUrl = api.currentBaseUrl()
        if (!force && authCapsLoadedUrl == targetUrl) return
        authCapsLoadedUrl = targetUrl
        viewModelScope.launch {
            val caps = runCatching { api.fetchAuthCapabilities() }.getOrNull() ?: return@launch
            if (api.currentBaseUrl() != targetUrl) return@launch
            updateUi { it.copy(registerCodeRequired = caps.registerEmailVerificationRequired) }
        }
    }

    private fun startRegisterCodeCooldown(seconds: Int) {
        val clamped = seconds.coerceAtLeast(1)
        registerCodeCooldownJob?.cancel()
        updateUi { it.copy(registerCodeCooldownSec = clamped) }
        registerCodeCooldownJob = viewModelScope.launch {
            var remaining = clamped
            while (remaining > 0) {
                delay(1_000L)
                remaining -= 1
                updateUi { it.copy(registerCodeCooldownSec = remaining) }
            }
        }
    }

    fun sendRegistrationCode(email: String) {
        val snap = _uiState.value
        if (snap.busy || snap.registerCodeSending || snap.registerCodeCooldownSec > 0) return
        viewModelScope.launch {
            updateUi { it.copy(registerCodeSending = true, error = null, registerCodeNotice = null) }
            try {
                val resp = api.requestRegistrationCode(email, emailLocaleTag())
                val cooldown = resp.cooldownSec.takeIf { it > 0 } ?: 60
                startRegisterCodeCooldown(cooldown)
                updateUi {
                    it.copy(
                        registerCodeSending = false,
                        error = null,
                        registerCodeNotice = app.getString(R.string.register_code_sent),
                    )
                }
            } catch (error: Throwable) {
                if (error is ApiException && error.code == "cooldown_active" && (error.retryAfterSec ?: 0) > 0) {
                    startRegisterCodeCooldown(error.retryAfterSec!!)
                }
                updateUi {
                    it.copy(
                        registerCodeSending = false,
                        error = emailAuthError(error),
                        registerCodeNotice = null,
                    )
                }
            }
        }
    }

    private fun emailLocaleTag(): String {
        val resolved = AppLanguage.resolvedLocale(_uiState.value.accountPreferences.language)
        return if (resolved.language.equals("zh", ignoreCase = true)) AppLanguage.ZH_HANS else AppLanguage.EN
    }

    private fun startPasswordResetCooldown(seconds: Int) {
        val clamped = seconds.coerceAtLeast(1)
        passwordResetCooldownJob?.cancel()
        updateUi { it.copy(passwordResetCooldownSec = clamped) }
        passwordResetCooldownJob = viewModelScope.launch {
            var remaining = clamped
            while (remaining > 0) {
                delay(1_000L)
                remaining -= 1
                updateUi { it.copy(passwordResetCooldownSec = remaining) }
            }
        }
    }

    fun openPasswordReset(initialEmail: String = "") {
        updateUi {
            it.copy(
                passwordResetOpen = true,
                passwordResetInitialEmail = initialEmail.trim(),
                passwordResetError = null,
                passwordResetNotice = null,
            )
        }
    }

    fun closePasswordReset() {
        updateUi {
            it.copy(
                passwordResetOpen = false,
                passwordResetError = null,
                passwordResetNotice = null,
            )
        }
    }

    fun sendPasswordResetCode(email: String) {
        val snap = _uiState.value
        if (snap.passwordResetSending || snap.passwordResetCooldownSec > 0) return
        viewModelScope.launch {
            updateUi { it.copy(passwordResetSending = true, passwordResetError = null, passwordResetNotice = null) }
            try {
                val resp = api.requestPasswordReset(email, emailLocaleTag())
                val cooldown = resp.cooldownSec.takeIf { it > 0 } ?: 60
                startPasswordResetCooldown(cooldown)
                updateUi {
                    it.copy(
                        passwordResetSending = false,
                        passwordResetError = null,
                        passwordResetNotice = app.getString(R.string.reset_password_code_sent),
                    )
                }
            } catch (error: Throwable) {
                if (error is ApiException && error.code == "cooldown_active" && (error.retryAfterSec ?: 0) > 0) {
                    startPasswordResetCooldown(error.retryAfterSec!!)
                }
                updateUi {
                    it.copy(
                        passwordResetSending = false,
                        passwordResetError = emailAuthError(error),
                        passwordResetNotice = null,
                    )
                }
            }
        }
    }

    fun confirmPasswordReset(email: String, code: String, newPassword: String) {
        if (_uiState.value.passwordResetSubmitting) return
        viewModelScope.launch {
            updateUi { it.copy(passwordResetSubmitting = true, passwordResetError = null) }
            try {
                api.confirmPasswordReset(email, code, newPassword)
                passwordResetCooldownJob?.cancel()
                passwordResetCooldownJob = null
                updateUi {
                    it.copy(
                        passwordResetOpen = false,
                        passwordResetSubmitting = false,
                        passwordResetCooldownSec = 0,
                        passwordResetError = null,
                        passwordResetNotice = null,
                        notice = app.getString(R.string.reset_password_success),
                    )
                }
            } catch (error: Throwable) {
                updateUi {
                    it.copy(
                        passwordResetSubmitting = false,
                        passwordResetError = emailAuthError(error),
                    )
                }
            }
        }
    }

    fun openChangePassword() {
        if (!_uiState.value.loggedIn) return
        updateUi {
            it.copy(
                changePasswordOpen = true,
                changePasswordError = null,
            )
        }
    }

    fun closeChangePassword() {
        updateUi {
            it.copy(
                changePasswordOpen = false,
                changePasswordError = null,
            )
        }
    }

    fun submitChangePassword(currentPassword: String, newPassword: String) {
        val snap = _uiState.value
        if (!snap.loggedIn || snap.changePasswordBusy) return
        viewModelScope.launch {
            updateUi { it.copy(changePasswordBusy = true, changePasswordError = null) }
            try {
                val updatedUser = api.changePassword(currentPassword, newPassword)
                runCatching { accountSyncSocket?.close() }
                accountSyncSocket = null
                if (_uiState.value.loggedIn && sessionEngine == null) {
                    startAccountSyncLoop()
                }
                updateUi {
                    it.copy(
                        user = updatedUser,
                        changePasswordOpen = false,
                        changePasswordBusy = false,
                        changePasswordError = null,
                        notice = app.getString(R.string.change_password_success),
                    )
                }
            } catch (error: Throwable) {
                updateUi {
                    it.copy(
                        changePasswordBusy = false,
                        changePasswordError = emailAuthError(error),
                    )
                }
            }
        }
    }

    fun checkForUpdates() {
        viewModelScope.launch { container.update.check() }
    }

    fun downloadUpdate() {
        viewModelScope.launch { container.update.download() }
    }

    fun downloadAndInstallUpdate() {
        container.update.startDownloadAndInstall()
    }

    fun cancelUpdateDownload() {
        container.update.cancelDownload()
    }

    fun openUpdateDialog() {
        container.update.openDialog()
    }

    fun dismissUpdateDialog() {
        container.update.dismissDialog()
    }

    fun installUpdate() {
        container.update.install()
    }

    fun openUpdateInstallSettings() {
        container.update.openInstallSettings()
    }

    fun openUpdateReleasesPage() {
        container.update.openReleasesPage()
    }
    fun refreshDevices() {
        val state = _uiState.value
        if (!state.loggedIn || state.busy) return
        viewModelScope.launch {
            updateUi { it.copy(busy = true, error = null) }
            try {
                updateUi { it.copy(devices = loadTargetDevices()) }
                warmUpNatProbeAsync()
            } catch (error: Throwable) {
                updateUi { it.copy(error = humanError(error)) }
            } finally {
                updateUi { it.copy(busy = false) }
            }
        }
    }

    fun joinGuest(rawCode: String, rawPin: String = "", requireUnattended: Boolean = false, onSuccess: () -> Unit) {
        if (_uiState.value.busy) return
        val validation = GuestJoinValidator.validateInputs(rawCode, rawPin, requireUnattended)
        if (validation is GuestJoinInputValidation.Invalid) {
            updateUi { it.copy(error = app.getString(validation.messageRes)) }
            return
        }
        val valid = validation as GuestJoinInputValidation.Valid
        pendingGuestPin = null
        viewModelScope.launch {
            updateUi { it.copy(busy = true, error = null, notice = null) }
            try {
                val join = api.joinGuest(valid.code)
                val responseError = GuestJoinValidator.validateJoinResponse(valid.pin, join)
                if (responseError != null) {
                    api.clearGuest()
                    pendingGuestPin = null
                    updateUi { it.copy(error = app.getString(responseError)) }
                    return@launch
                }
                pendingGuestPin = valid.pin
                val updatedCodes = secureStore.addRecentGuestCode(valid.code)
                updateUi {
                    it.copy(
                        guestMode = true,
                        serverUrl = api.currentBaseUrl(),
                        recentGuestCodes = updatedCodes,
                    )
                }
                onSuccess()
            } catch (error: Throwable) {
                updateUi { it.copy(error = humanError(error)) }
            } finally {
                updateUi { it.copy(busy = false) }
            }
        }
    }

    fun connectDevice(
        device: Device,
        pin: String?,
        sessionKind: String = SessionKind.DESKTOP,
        onStarted: () -> Unit,
    ) {
        if (device.isWoLRelay) {
            updateUi { it.copy(notice = app.getString(R.string.wol_gateway_notice)) }
            return
        }
        if (!device.isRemoteControllable) {
            updateUi { it.copy(notice = app.getString(R.string.mobile_remote_control_unsupported)) }
            return
        }
        viewModelScope.launch {
            updateUi { it.copy(busy = true, error = null) }
            try {
                ensureControllerDevice()
                launchEngine(device, pin, guest = false, sessionKind = sessionKind)
                onStarted()
            } catch (error: Throwable) {
                updateUi { it.copy(error = humanError(error)) }
            } finally {
                updateUi { it.copy(busy = false) }
            }
        }
    }

    fun connectGuest(
        permissionMode: Int = 0,
        sessionKind: String = SessionKind.DESKTOP,
        onStarted: () -> Unit,
    ) {
        val target = api.guestTarget()
        if (target == null) {
            updateUi { it.copy(error = app.getString(R.string.error_guest_session_missing)) }
            return
        }
        val normalizedKind = SessionKind.normalize(sessionKind)
        val perms = when (normalizedKind) {
            SessionKind.AGENT -> Permissions.agentOnly()
            SessionKind.SHELL -> Permissions.shellOnly()
            SessionKind.FILES -> Permissions.filesOnly()
            else -> guestPermissionsForMode(permissionMode)
        }
        launchEngine(
            target = target,
            pin = pendingGuestPin,
            guest = true,
            requestedPermissions = perms,
            sessionKind = normalizedKind,
        )
        onStarted()
    }

    fun sessionController(): SessionEngine? = sessionEngine

    fun setAppInForeground(inForeground: Boolean) {
        appInForeground = inForeground
        sessionEngine?.setAppBackgrounded(!inForeground)
    }

    fun setForceTurn(enabled: Boolean) {
        preferences.edit().putBoolean("force_turn", enabled).apply()
        updateUi { it.copy(forceTurn = enabled) }
        if (_accountPreferences.value.defaultTurn != enabled) {
            updateAccountPreferences(_accountPreferences.value.copy(defaultTurn = enabled))
        }
    }

    fun setDecoderMode(mode: DecoderMode) {
        if (mode == DecoderMode.HARDWARE && hardwareDecodeCodecs.isEmpty()) return
        preferences.edit()
            .putString("decoder_mode", mode.prefValue)
            .putBoolean("force_software_decode", mode == DecoderMode.SOFTWARE)
            .apply()
        updateUi { it.copy(decoderMode = mode) }
    }

    fun setEncoderSpeed(speed: top.syngnat.deskpeer.core.session.EncoderSpeed) {
        preferences.edit().putString(top.syngnat.deskpeer.core.session.EncoderSpeed.PREF_KEY, speed.wireValue.orEmpty()).apply()
        sessionEngine?.setQuality(encoderSpeed = speed)
    }

    fun setSessionBitrateCapMbps(mbps: Int) {
        val engine = sessionEngine ?: return
        val persistP2P = engine.setBitrateCapMbps(mbps)
        if (persistP2P) {
            val normalized = if (mbps <= 0) 0 else mbps.coerceIn(P2P_DEFAULT_MIN_BITRATE_MBPS, P2P_DEFAULT_MAX_BITRATE_MBPS)
            updateAccountPreferences(_uiState.value.accountPreferences.copy(bitrateCapMbps = normalized))
        }
    }

    fun sendTerminalText(text: String): Boolean {
        return sessionEngine?.sendTerminalText(text) ?: false
    }

    fun sendTerminalBytes(bytes: ByteArray): Boolean {
        return sessionEngine?.sendTerminalBytes(bytes) ?: false
    }

    fun resizeTerminal(cols: Int, rows: Int) {
        sessionEngine?.resizeTerminal(cols, rows)
    }

    fun clearTerminal() {
        sessionEngine?.clearTerminal()
    }

    fun restartTerminal() {
        sessionEngine?.restartTerminal()
    }

    fun switchTerminalShell(shellId: String) {
        sessionEngine?.switchTerminalShell(shellId)
    }

    fun setDefaultTerminalShell(shellId: String): Boolean {
        return sessionEngine?.setDefaultTerminalShell(shellId) ?: false
    }

    fun selectAgent(agentId: String) {
        sessionEngine?.selectAgent(agentId)
    }

    fun selectAgentMode(mode: String) {
        sessionEngine?.selectAgentMode(mode)
    }

    fun selectAgentModel(model: String) {
        sessionEngine?.selectAgentModel(model)
    }

    fun selectAgentEffort(effort: String) {
        sessionEngine?.selectAgentEffort(effort)
    }

    fun selectAgentWorkspace(cwd: String) {
        sessionEngine?.selectAgentWorkspace(cwd)
    }

    fun listAgentDirs(cwd: String) {
        sessionEngine?.listAgentDirs(cwd)
    }

    fun refreshAgentCatalog(): Boolean {
        return sessionEngine?.refreshAgentCatalog() ?: false
    }

    fun addAgentRoot(path: String): Boolean {
        return sessionEngine?.addAgentRoot(path) ?: false
    }

    fun clearAgentError() {
        sessionEngine?.clearAgentError()
    }

    fun refreshAgentHistory() {
        sessionEngine?.refreshAgentHistory()
    }

    fun sendAgentPrompt(prompt: String): Boolean {
        return sessionEngine?.sendAgentPrompt(prompt) ?: false
    }

    fun removeAgentAttachment(uploadId: String) {
        sessionEngine?.removeAgentAttachment(uploadId)
    }

    fun retryAgentMessage(messageId: String): Boolean {
        return sessionEngine?.retryAgentMessage(messageId) ?: false
    }

    fun setAgentApprovalPolicy(policy: String) {
        sessionEngine?.setAgentApprovalPolicy(policy)
    }

    fun sendAgentApprovalDecision(
        approvalId: String,
        decision: String,
        taskId: String? = null,
        runId: String? = null,
        optionId: String? = null,
    ): Boolean = sessionEngine?.sendAgentApprovalDecision(approvalId, decision, taskId, runId, optionId) ?: false

    fun sendAgentQuestionAnswer(
        questionId: String,
        answers: List<top.syngnat.deskpeer.core.model.AgentQuestionAnswerItem>,
        cancelled: Boolean = false,
        taskId: String? = null,
        runId: String? = null,
    ): Boolean = sessionEngine?.sendAgentQuestionAnswer(questionId, answers, cancelled, taskId, runId) ?: false

    fun requestAgentGitDiff(path: String? = null, checkpointId: String? = null): Boolean =
        sessionEngine?.requestAgentGitDiff(path, checkpointId) ?: false

    fun revertAgentGitFile(path: String, checkpointId: String? = null): Boolean =
        sessionEngine?.revertAgentGitFile(path, checkpointId) ?: false

    fun rollbackAgentCheckpoint(checkpointId: String): Boolean =
        sessionEngine?.rollbackAgentCheckpoint(checkpointId) ?: false

    fun readAgentWorkspaceFile(path: String, startLine: Int = 1, maxLines: Int = 200): Boolean =
        sessionEngine?.readAgentWorkspaceFile(path, startLine, maxLines) ?: false

    fun clearAgentFilePreview() {
        sessionEngine?.clearAgentFilePreview()
    }

    fun searchAgentWorkspaceFiles(query: String, limit: Int = 30): Boolean =
        sessionEngine?.searchAgentWorkspaceFiles(query, limit) ?: false

    fun browseAgentHostFiles(path: String? = null, allDisks: Boolean = false): Boolean =
        sessionEngine?.browseAgentHostFiles(path, allDisks) ?: false

    fun attachAgentHostFile(entry: top.syngnat.deskpeer.core.model.AgentHostEntry): Boolean =
        sessionEngine?.attachAgentHostFile(entry) ?: false

    fun requestAgentHostSnapshot(monitorId: Int? = null, maxWidth: Int = 1280): Boolean =
        sessionEngine?.requestAgentHostSnapshot(monitorId, maxWidth) ?: false

    fun downloadAgentArtifact(artifactId: String? = null, path: String? = null): Boolean =
        sessionEngine?.downloadAgentArtifact(artifactId, path) ?: false

    fun attachAgentHostSnapshot(): Boolean =
        sessionEngine?.attachAgentHostSnapshot() ?: false

    fun clearAgentPendingHostSnapshot() {
        sessionEngine?.clearAgentPendingHostSnapshot()
    }

    fun refreshAgentTasks(): Boolean =
        sessionEngine?.refreshAgentTasks() ?: false

    fun subscribeAgentTask(taskId: String, sinceSeq: Long = 0L): Boolean =
        sessionEngine?.subscribeAgentTask(taskId, sinceSeq) ?: false

    fun cancelAgentTask(taskId: String): Boolean =
        sessionEngine?.cancelAgentTask(taskId) ?: false

    fun deleteAgentTask(taskId: String): Boolean =
        sessionEngine?.deleteAgentTask(taskId) ?: false

    fun handoffAgent(targetAgentId: String, prompt: String? = null): Boolean =
        sessionEngine?.handoffAgent(targetAgentId, prompt) ?: false

    fun crossReviewAgent(reviewerAgentId: String? = null, prompt: String? = null): Boolean =
        sessionEngine?.crossReviewAgent(reviewerAgentId, prompt) ?: false

    fun clearAgentReviewResult() {
        sessionEngine?.clearAgentReviewResult()
    }

    fun fixAgentReviewFindings(findings: List<top.syngnat.deskpeer.core.model.AgentReviewFinding>): Boolean =
        sessionEngine?.fixAgentReviewFindings(findings) ?: false

    fun enqueueAgentPrompt(prompt: String): Boolean =
        sessionEngine?.enqueueAgentPrompt(prompt) ?: false

    fun sendAgentPromptNow(prompt: String): Boolean =
        sessionEngine?.sendAgentPromptNow(prompt) ?: false

    fun removeQueuedAgentPrompt(index: Int) {
        sessionEngine?.removeQueuedAgentPrompt(index)
    }

    fun clearQueuedAgentPrompts() {
        sessionEngine?.clearQueuedAgentPrompts()
    }

    fun steerAgentPrompt(prompt: String): Boolean =
        sessionEngine?.steerAgentPrompt(prompt) ?: false

    fun setAgentUseWorktree(enabled: Boolean) {
        sessionEngine?.setAgentUseWorktree(enabled)
    }

    fun manageAgentToggle(agentId: String, enabled: Boolean): Boolean =
        sessionEngine?.manageAgentToggle(agentId, enabled) ?: false

    fun manageAgentAddCustom(name: String, binaryPath: String, mode: String, argsRaw: String): Boolean =
        sessionEngine?.manageAgentAddCustom(name, binaryPath, mode, argsRaw) ?: false

    fun manageAgentRemoveCustom(agentId: String): Boolean =
        sessionEngine?.manageAgentRemoveCustom(agentId) ?: false

    fun manageAgentSetExternalGuest(allow: Boolean): Boolean =
        sessionEngine?.manageAgentSetExternalGuest(allow) ?: false

    fun manageAgentRedetect(): Boolean =
        sessionEngine?.manageAgentRedetect() ?: false

    fun requestAgentGitStatus(): Boolean =
        sessionEngine?.requestAgentGitStatus() ?: false

    fun stageAgentGitFile(path: String, staged: Boolean): Boolean =
        sessionEngine?.stageAgentGitFile(path, staged) ?: false

    fun commitAgentGit(message: String): Boolean =
        sessionEngine?.commitAgentGit(message) ?: false

    fun checkoutAgentGitBranch(branch: String, create: Boolean): Boolean =
        sessionEngine?.checkoutAgentGitBranch(branch, create) ?: false

    fun launchAgentArena(agentIds: List<String>, prompt: String): Boolean =
        sessionEngine?.launchAgentArena(agentIds, prompt) ?: false

    fun requestAgentWorktrees(): Boolean =
        sessionEngine?.requestAgentWorktrees() ?: false

    fun applyAgentWorktree(path: String): Boolean =
        sessionEngine?.applyAgentWorktree(path) ?: false

    fun removeAgentWorktree(path: String): Boolean =
        sessionEngine?.removeAgentWorktree(path) ?: false

    fun requestAgentWorkspaceContext(): Boolean =
        sessionEngine?.requestAgentWorkspaceContext() ?: false

    fun togglePinAgentSession(item: top.syngnat.deskpeer.core.model.AgentHistoryItem): Boolean =
        sessionEngine?.togglePinAgentSession(item) ?: false

    fun deleteAgentSession(item: top.syngnat.deskpeer.core.model.AgentHistoryItem): Boolean =
        sessionEngine?.deleteAgentSession(item) ?: false

    fun formatAgentTranscriptMarkdown(): String =
        sessionEngine?.formatAgentTranscriptMarkdown() ?: ""

    fun requestAgentGitDiffForCwd(cwdOverride: String?): Boolean =
        sessionEngine?.requestAgentGitDiff(cwdOverride = cwdOverride) ?: false

    fun clearAgentGitDiffOverride() {
        sessionEngine?.clearAgentGitDiffOverride()
    }

    fun setAgentCrewModeEnabled(enabled: Boolean) {
        sessionEngine?.setAgentCrewModeEnabled(enabled)
    }

    fun setAgentCrewAllowedAgents(agentIds: List<String>) {
        sessionEngine?.setAgentCrewAllowedAgents(agentIds)
    }

    fun toggleAgentCrewAllowedAgent(agentId: String) {
        sessionEngine?.toggleAgentCrewAllowedAgent(agentId)
    }

    fun setAgentCrewMaxParallel(maxParallel: Int) {
        sessionEngine?.setAgentCrewMaxParallel(maxParallel)
    }

    fun setAgentCrewSheetOpen(open: Boolean) {
        sessionEngine?.setAgentCrewSheetOpen(open)
    }

    fun setAgentCrewSteerTarget(dispatchId: String?, interrupt: Boolean = true) {
        sessionEngine?.setAgentCrewSteerTarget(dispatchId, interrupt)
    }

    fun selectActiveAgentCrew(crewId: String) {
        sessionEngine?.selectActiveAgentCrew(crewId)
    }

    fun dismissFinishedAgentCrew() {
        sessionEngine?.dismissFinishedAgentCrew()
    }

    fun requestAgentCrewList(): Boolean =
        sessionEngine?.requestAgentCrewList() ?: false

    fun startAgentCrew(prompt: String, allowedAgents: List<String>? = null, maxParallel: Int? = null): Boolean =
        sessionEngine?.startAgentCrew(prompt, allowedAgents, maxParallel) ?: false

    fun sendAgentCrewAction(crewAction: String, crewId: String? = null, dispatchId: String? = null): Boolean =
        sessionEngine?.sendAgentCrewAction(crewAction, crewId, dispatchId) ?: false

    fun confirmOrArmAgentCrewAction(
        crewAction: String,
        crewId: String? = null,
        dispatchId: String? = null,
    ): Boolean = sessionEngine?.confirmOrArmAgentCrewAction(crewAction, crewId, dispatchId) ?: false

    fun sendAgentCrewMessage(
        prompt: String,
        dispatchId: String? = null,
        interrupt: Boolean = true,
        crewId: String? = null,
    ): Boolean = sessionEngine?.sendAgentCrewMessage(prompt, dispatchId, interrupt, crewId) ?: false

    fun resolveAgentCrewGate(gateId: String, resolution: String, crewId: String? = null): Boolean =
        sessionEngine?.resolveAgentCrewGate(gateId, resolution, crewId) ?: false

    fun inspectAgentCrewWorkerStream(worker: top.syngnat.deskpeer.core.model.AgentCrewWorker): Boolean =
        sessionEngine?.inspectAgentCrewWorkerStream(worker) ?: false

    fun inspectAgentCrewCoordinatorStream(): Boolean =
        sessionEngine?.inspectAgentCrewCoordinatorStream() ?: false

    fun uploadAgentBytes(name: String, mimeType: String, bytes: ByteArray) {
        val engine = sessionEngine ?: return
        viewModelScope.launch(Dispatchers.IO) {
            engine.uploadAgentAttachment(name, mimeType, bytes)
        }
    }

    fun escalateAgentSession(targetKind: String, cwd: String) {
        val target = lastSessionTarget ?: return
        val normalized = SessionKind.normalize(targetKind)
        val cleanCwd = cwd.trim().takeIf { it.isNotEmpty() }
        val perms = if (lastSessionGuest) {
            when (normalized) {
                SessionKind.AGENT -> Permissions.agentOnly()
                SessionKind.SHELL -> Permissions.shellOnly()
                SessionKind.FILES -> Permissions.filesOnly()
                else -> guestPermissionsForMode(0)
            }
        } else {
            null
        }
        launchEngine(
            target = target,
            pin = lastSessionPin,
            guest = lastSessionGuest,
            forceTurnOverride = lastSessionForceTurn,
            requestedPermissions = perms,
            sessionKind = normalized,
            initialCwd = cleanCwd,
        )
    }

    fun attachAgentUris(uris: List<Uri>) {
        if (uris.isEmpty()) return
        val engine = sessionEngine ?: return
        val resolver = getApplication<Application>().contentResolver
        val maxBytes = Wire.AGENT_MAX_ATTACHMENT_BYTES
        val tooLargeMsg = getApplication<Application>().getString(R.string.agent_error_attachment_too_large)
        val readFailMsg = getApplication<Application>().getString(R.string.agent_error_attachment_read_failed)
        viewModelScope.launch(Dispatchers.IO) {
            for (uri in uris) {
                if (!isActive) break
                val meta = runCatching {
                    var displayName = ""
                    var declaredSize = -1L
                    resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE), null, null, null)?.use { cursor ->
                        if (cursor.moveToFirst()) {
                            val nameIdx = cursor.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                            if (nameIdx >= 0) displayName = cursor.getString(nameIdx).orEmpty()
                            val sizeIdx = cursor.getColumnIndex(OpenableColumns.SIZE)
                            if (sizeIdx >= 0 && !cursor.isNull(sizeIdx)) declaredSize = cursor.getLong(sizeIdx)
                        }
                    }
                    val mime = resolver.getType(uri).orEmpty().trim()
                    Triple(displayName, declaredSize, mime)
                }.getOrNull()
                if (meta == null) {
                    withContext(Dispatchers.Main) { showNotice(readFailMsg) }
                    continue
                }
                val (rawName, declaredSize, mimeType) = meta
                if (declaredSize > maxBytes) {
                    withContext(Dispatchers.Main) { showNotice(tooLargeMsg) }
                    continue
                }
                var exceededLimit = false
                val bytes = runCatching {
                    resolver.openInputStream(uri)?.use { input ->
                        val out = ByteArrayOutputStream()
                        val buf = ByteArray(16 * 1024)
                        var total = 0L
                        while (true) {
                            val n = input.read(buf)
                            if (n <= 0) break
                            total += n
                            if (total > maxBytes) {
                                exceededLimit = true
                                return@runCatching null
                            }
                            out.write(buf, 0, n)
                        }
                        out.toByteArray()
                    }
                }.getOrNull()
                if (bytes == null) {
                    withContext(Dispatchers.Main) {
                        showNotice(if (exceededLimit) tooLargeMsg else readFailMsg)
                    }
                    continue
                }
                var finalName = rawName.trim().ifEmpty {
                    uri.lastPathSegment?.substringAfterLast('/').orEmpty().trim().ifEmpty { "attachment" }
                }
                if (!finalName.contains('.') && mimeType.isNotEmpty()) {
                    val ext = MimeTypeMap.getSingleton().getExtensionFromMimeType(mimeType)
                    if (!ext.isNullOrBlank()) {
                        finalName = "$finalName.$ext"
                    }
                }
                engine.uploadAgentAttachment(finalName, mimeType, bytes)
            }
        }
    }

    fun cancelAgentRun() {
        sessionEngine?.cancelAgentRun()
    }

    fun switchAgentMode(mode: AgentInteractionMode) {
        sessionEngine?.switchAgentMode(mode)
    }

    fun openAgentConversation(item: AgentHistoryItem): Boolean {
        return sessionEngine?.openAgentConversation(item) ?: false
    }

    fun newAgentConversation() {
        sessionEngine?.newAgentConversation()
    }

    fun sendAgentPtyText(text: String): Boolean {
        return sessionEngine?.sendAgentPtyText(text) ?: false
    }

    fun sendAgentPtyBytes(bytes: ByteArray): Boolean {
        return sessionEngine?.sendAgentPtyBytes(bytes) ?: false
    }

    fun resizeAgentPty(cols: Int, rows: Int) {
        sessionEngine?.resizeAgentPty(cols, rows)
    }

    fun clearAgentPty() {
        sessionEngine?.clearAgentPty()
    }

    fun restartAgentPty() {
        sessionEngine?.restartAgentPty()
    }

    fun refreshTurnNodes(force: Boolean = false) {
        val snapshot = _uiState.value
        val now = System.currentTimeMillis()
        if (!force && snapshot.turnNodes.isNotEmpty() && (now - lastTurnProbedAtMs) < TURN_PROBE_CACHE_TTL_MS) {
            return
        }
        if (force) {
            cancelAndResetTurnProbeState()
        }
        if (!turnProbeInFlight.compareAndSet(false, true)) return
        val gen = turnProbeGen.get()
        updateUi { it.copy(turnProbeBusy = true) }
        turnProbeJob = viewModelScope.launch(Dispatchers.IO) {
            try {
                val state = _uiState.value
                var nodes = emptyList<TurnNodeInfo>()
                var fetchedCreds = false
                if (state.loggedIn || state.guestMode) {
                    val creds = runCatching { api.ice() }.getOrNull()
                    if (creds != null) {
                        fetchedCreds = true
                        nodes = extractTurnNodes(NatProbe.repairFakeIceCredentials(creds))
                    }
                }
                if (!fetchedCreds && nodes.isEmpty()) {
                    nodes = _uiState.value.turnNodes
                }
                ensureActive()
                if (turnProbeGen.get() != gen) return@launch
                if (nodes.isEmpty()) {
                    if (fetchedCreds) {
                        lastTurnProbedAtMs = System.currentTimeMillis()
                        updateUi { it.copy(turnNodes = emptyList(), turnProbes = emptyMap()) }
                    }
                    return@launch
                }
                val validHosts = nodes.mapNotNull { normalizeTurnHost(it.host).takeIf(String::isNotEmpty) }.toSet()
                updateUi { st ->
                    st.copy(
                        turnNodes = nodes,
                        turnProbes = st.turnProbes.filterKeys { it in validHosts },
                    )
                }
                val probes = probeTurnNodes(nodes, timeoutMs = 900)
                ensureActive()
                if (turnProbeGen.get() != gen) return@launch
                val probeMap = LinkedHashMap<String, TurnNodeProbeResult>(probes.size)
                for (probe in probes) {
                    if (probe.host.isNotEmpty()) {
                        probeMap[probe.host] = probe
                    }
                }
                lastTurnProbedAtMs = System.currentTimeMillis()
                updateUi { it.copy(turnNodes = nodes, turnProbes = probeMap) }
            } catch (error: CancellationException) {
                throw error
            } finally {
                if (turnProbeGen.get() == gen) {
                    turnProbeInFlight.set(false)
                    updateUi { it.copy(turnProbeBusy = false) }
                }
            }
        }
    }

    private fun cancelAndResetTurnProbeState() {
        turnProbeGen.incrementAndGet()
        turnProbeJob?.cancel()
        turnProbeJob = null
        turnProbeInFlight.set(false)
        lastTurnProbedAtMs = 0L
    }

    fun refreshCustomIce() {
        val state = _uiState.value
        if (!state.loggedIn || state.customIceSaving) return
        viewModelScope.launch {
            val loaded = runCatching { api.getCustomIce() }.getOrNull() ?: return@launch
            if (!_uiState.value.loggedIn || _uiState.value.customIceSaving) return@launch
            updateUi { it.copy(customIce = loaded) }
        }
    }

    fun saveCustomIce(req: CustomIceRequest) {
        val state = _uiState.value
        if (!state.loggedIn || state.customIceSaving) return
        customIceJob?.cancel()
        customIceJob = viewModelScope.launch {
            updateUi { it.copy(customIceSaving = true, customIceError = null, customIceNotice = null) }
            try {
                val saved = api.updateCustomIce(req)
                NatProbe.invalidate()
                cancelAndResetTurnProbeState()
                updateUi {
                    it.copy(
                        customIce = saved,
                        customIceSaving = false,
                        customIceError = null,
                        customIceNotice = app.getString(R.string.custom_ice_saved_notice),
                    )
                }
                refreshTurnNodes(force = true)
                warmUpNatProbeAsync()
            } catch (error: CancellationException) {
                throw error
            } catch (error: Throwable) {
                updateUi {
                    it.copy(
                        customIceSaving = false,
                        customIceError = formatCustomIceError(error),
                        customIceNotice = null,
                    )
                }
            }
        }
    }

    fun resetCustomIce() {
        val state = _uiState.value
        if (!state.loggedIn || state.customIceSaving) return
        customIceJob?.cancel()
        customIceJob = viewModelScope.launch {
            updateUi { it.copy(customIceSaving = true, customIceError = null, customIceNotice = null) }
            try {
                val reset = api.deleteCustomIce()
                NatProbe.invalidate()
                cancelAndResetTurnProbeState()
                updateUi {
                    it.copy(
                        customIce = reset,
                        customIceSaving = false,
                        customIceError = null,
                        customIceNotice = app.getString(R.string.custom_ice_reset_notice),
                    )
                }
                refreshTurnNodes(force = true)
                warmUpNatProbeAsync()
            } catch (error: CancellationException) {
                throw error
            } catch (error: Throwable) {
                updateUi {
                    it.copy(
                        customIceSaving = false,
                        customIceError = formatCustomIceError(error),
                        customIceNotice = null,
                    )
                }
            }
        }
    }

    fun clearCustomIceFeedback() {
        if (_uiState.value.customIceError != null || _uiState.value.customIceNotice != null) {
            updateUi { it.copy(customIceError = null, customIceNotice = null) }
        }
    }

    private var updateProxyTestJob: Job? = null
    private var updateSourceProbeJob: Job? = null

    fun setUpdateSourceMode(mode: UpdateSourceMode) {
        secureStore.saveUpdateSourceMode(mode)
        container.update.applyUpdateSourceMode(mode)
        updateUi { it.copy(updateSourceMode = mode) }
    }

    fun probeUpdateSources(force: Boolean = false) {
        val snap = _uiState.value
        if (!force && (snap.updateSourceProbing || snap.updateSourceProbe != null)) {
            return
        }
        updateSourceProbeJob?.cancel()
        updateSourceProbeJob = viewModelScope.launch {
            updateUi { it.copy(updateSourceProbing = true) }
            val result = container.update.probeUpdateSources()
            updateUi {
                it.copy(
                    updateSourceProbing = false,
                    updateSourceProbe = result,
                    updateMirrorConfigured = result.mirror.configured || container.update.isMirrorConfigured(),
                )
            }
        }
    }

    fun saveUpdateProxy(config: UpdateProxyConfig) {
        val norm = config.normalized()
        val validationErr = norm.validate()
        if (validationErr != null) {
            updateUi { it.copy(updateProxyError = validationErr, updateProxyNotice = null) }
            return
        }
        secureStore.saveUpdateProxy(norm)
        container.update.applyUpdateProxy(norm)
        updateUi {
            it.copy(
                updateProxy = norm,
                updateProxyError = null,
                updateProxyNotice = app.getString(R.string.update_proxy_saved_notice),
            )
        }
    }

    fun resetUpdateProxy() {
        updateProxyTestJob?.cancel()
        val def = UpdateProxyConfig()
        secureStore.saveUpdateProxy(def)
        container.update.applyUpdateProxy(def)
        updateUi {
            it.copy(
                updateProxy = def,
                updateProxyTesting = false,
                updateProxyError = null,
                updateProxyNotice = app.getString(R.string.update_proxy_reset_notice),
            )
        }
    }

    fun testUpdateProxy(config: UpdateProxyConfig) {
        val norm = config.normalized()
        val validationErr = norm.validate()
        if (validationErr != null) {
            updateUi { it.copy(updateProxyError = validationErr, updateProxyNotice = null) }
            return
        }
        updateProxyTestJob?.cancel()
        updateProxyTestJob = viewModelScope.launch {
            updateUi { it.copy(updateProxyTesting = true, updateProxyError = null, updateProxyNotice = null) }
            val result = container.update.testProxy(norm)
            result.fold(
                onSuccess = { rttMs ->
                    updateUi {
                        it.copy(
                            updateProxyTesting = false,
                            updateProxyError = null,
                            updateProxyNotice = app.getString(R.string.update_proxy_test_ok, rttMs),
                        )
                    }
                },
                onFailure = { err ->
                    updateUi {
                        it.copy(
                            updateProxyTesting = false,
                            updateProxyError = app.getString(
                                R.string.update_proxy_test_failed,
                                norm.redactMessage(err.message ?: err.javaClass.simpleName),
                            ),
                            updateProxyNotice = null,
                        )
                    }
                },
            )
        }
    }

    private fun formatCustomIceError(error: Throwable): String {
        if (error is ApiException) {
            if (error.status == 404) {
                return app.getString(R.string.custom_ice_error_unsupported_server)
            }
            if (error.code == "invalid_custom_ice" && error.message.isNotBlank()) {
                return error.message
            }
        }
        return humanError(error)
    }

    fun selectTurnNode(host: String, reconnectActiveSession: Boolean = false) {
        val normalized = normalizeTurnHost(host)
        val previousPreferred = _uiState.value.preferredTurnNode
        secureStore.setPreferredTurnNode(normalized)
        updateUi { it.copy(preferredTurnNode = normalized) }

        if (reconnectActiveSession) {
            val engine = sessionEngine
            val target = lastSessionTarget
            if (engine != null && target != null) {
                val activeHost = engine.state.value.activeTurnHost.ifEmpty { _uiState.value.activeTurnHost }
                if (engine.isForceTurn && previousPreferred == normalized && normalized.isNotEmpty() && activeHost == normalized) {
                    return
                }
                val savedAgentSnapshot = engine.exportAgentSnapshot()
                val savedShellId = engine.exportTerminalShellId()
                launchEngine(
                    target = target,
                    pin = lastSessionPin,
                    guest = lastSessionGuest,
                    forceTurnOverride = true,
                    requestedPermissions = lastSessionPermissions,
                    sessionKind = lastSessionKind,
                    initialAgentSnapshot = savedAgentSnapshot,
                    initialTerminalShellId = savedShellId,
                )
            }
        }
    }

    fun disconnectSession() {
        userDisconnectedSession = true
        agentReconnectJob?.cancel()
        agentReconnectJob = null
        pendingGuestPin = null
        sessionEngine?.close()
        SessionForegroundService.stop(app)
    }

    fun leaveSession(onDone: () -> Unit) {
        userDisconnectedSession = true
        agentReconnectJob?.cancel()
        agentReconnectJob = null
        agentReconnectCount = 0
        pendingGuestPin = null
        sessionEngine?.close()
        sessionEngine = null
        lastSessionTarget = null
        lastSessionPin = null
        lastSessionGuest = false
        lastSessionForceTurn = null
        lastSessionKind = SessionKind.DESKTOP
        p2pAutoRetryCount = 0
        sessionJob?.cancel()
        sessionJob = null
        SessionForegroundService.stop(app)
        publishSessionState(null)
        val wasGuest = _uiState.value.guestMode
        if (wasGuest) {
            api.clearGuest()
        }
        updateUi {
            it.copy(
                guestMode = if (wasGuest) false else it.guestMode,
                activeTurnHost = "",
            )
        }
        if (_uiState.value.loggedIn) {
            startAccountSyncLoop()
        }
        onDone()
    }

    fun logout(onDone: () -> Unit) {
        accountSyncJob?.cancel()
        accountSyncJob = null
        runCatching { accountSyncSocket?.close() }
        accountSyncSocket = null
        prefsUpdateJob?.cancel()
        prefsUpdateJob = null
        deviceRefreshJob?.cancel()
        deviceRefreshJob = null
        turnProbeGen.incrementAndGet()
        turnProbeJob?.cancel()
        turnProbeJob = null
        turnProbeInFlight.set(false)
        lastTurnProbedAtMs = 0L
        customIceJob?.cancel()
        customIceJob = null
        registerCodeCooldownJob?.cancel()
        registerCodeCooldownJob = null
        authCapsLoadedUrl = null
        userDisconnectedSession = true
        agentReconnectJob?.cancel()
        agentReconnectJob = null
        agentReconnectCount = 0
        sessionJob?.cancel()
        sessionJob = null
        viewModelScope.launch {
            updateUi { it.copy(busy = true) }
            runCatching { api.logout() }
            pendingGuestPin = null
            sessionEngine?.close()
            sessionEngine = null
            lastSessionTarget = null
            lastSessionPin = null
            lastSessionGuest = false
            lastSessionPermissions = null
            lastSessionKind = SessionKind.DESKTOP
            p2pAutoRetryCount = 0
            registeredControllerId = null
            publishSessionState(null)
            SessionForegroundService.stop(app)
            updateUi {
                it.copy(
                    loggedIn = false,
                    guestMode = false,
                    user = null,
                    devices = emptyList(),
                    busy = false,
                    error = null,
                    notice = null,
                    turnNodes = emptyList(),
                    turnProbes = emptyMap(),
                    turnProbeBusy = false,
                    activeTurnHost = "",
                    customIce = CustomIceResponse(),
                    customIceSaving = false,
                    customIceError = null,
                    customIceNotice = null,
                    changePasswordOpen = false,
                    changePasswordBusy = false,
                    changePasswordError = null,
                )
            }
            onDone()
        }
    }

    fun saveServerUrl(raw: String, onDone: () -> Unit) {
        if (_uiState.value.busy) return
        val normalized = try {
            if (ApiClient.isDefaultServerUrl(raw)) {
                ApiClient.validateAndNormalizeBaseUrl(BuildConfig.DEFAULT_SERVER_URL)
            } else {
                ApiClient.validateAndNormalizeBaseUrl(raw)
            }
        } catch (_: Throwable) {
            updateUi { it.copy(error = app.getString(R.string.error_https_required)) }
            return
        }
        accountSyncJob?.cancel()
        accountSyncJob = null
        runCatching { accountSyncSocket?.close() }
        accountSyncSocket = null
        prefsUpdateJob?.cancel()
        prefsUpdateJob = null
        deviceRefreshJob?.cancel()
        deviceRefreshJob = null
        turnProbeGen.incrementAndGet()
        turnProbeJob?.cancel()
        turnProbeJob = null
        turnProbeInFlight.set(false)
        lastTurnProbedAtMs = 0L
        customIceJob?.cancel()
        customIceJob = null
        registerCodeCooldownJob?.cancel()
        registerCodeCooldownJob = null
        authCapsLoadedUrl = null
        userDisconnectedSession = true
        agentReconnectJob?.cancel()
        agentReconnectJob = null
        agentReconnectCount = 0
        pendingGuestPin = null
        sessionEngine?.close()
        sessionEngine = null
        registeredControllerId = null
        p2pAutoRetryCount = 0
        lastSessionTarget = null
        lastSessionPin = null
        lastSessionGuest = false
        lastSessionForceTurn = null
        lastSessionPermissions = null
        lastSessionKind = SessionKind.DESKTOP
        publishSessionState(null)
        sessionJob?.cancel()
        sessionJob = null
        SessionForegroundService.stop(app)
        val wasLoggedIn = _uiState.value.loggedIn
        updateUi { it.copy(busy = true, error = null, notice = null, signalRttMs = null, signalEdgePop = null) }
        lastSignalPingSuccessMs = 0L
        viewModelScope.launch {
            runCatching { api.logout() }
            withContext(Dispatchers.IO) {
                api.configure(normalized)
            }
            updateUi {
                it.copy(
                    serverUrl = normalized,
                    loggedIn = false,
                    guestMode = false,
                    user = null,
                    devices = emptyList(),
                    error = null,
                    notice = app.getString(if (wasLoggedIn) R.string.server_saved_relogin else R.string.server_saved),
                    busy = false,
                    signalRttMs = null,
                    signalEdgePop = null,
                    turnNodes = emptyList(),
                    turnProbes = emptyMap(),
                    turnProbeBusy = false,
                    activeTurnHost = "",
                    customIce = CustomIceResponse(),
                    customIceSaving = false,
                    customIceError = null,
                    customIceNotice = null,
                    changePasswordOpen = false,
                    changePasswordBusy = false,
                    changePasswordError = null,
                    registerCodeRequired = true,
                    registerCodeSending = false,
                    registerCodeCooldownSec = 0,
                    registerCodeNotice = null,
                )
            }
            pingSignaling(manual = true)
            refreshAuthCapabilities(force = true)
            onDone()
        }
    }

    fun consumeError() {
        updateUi { it.copy(error = null) }
    }

    fun showNotice(message: String) {
        updateUi { it.copy(notice = message) }
    }

    fun consumeNotice() {
        updateUi { it.copy(notice = null) }
    }

    fun consumeSessionWarning() {
        sessionEngine?.clearWarning()
        publishSessionState(_sessionState.value?.copy(warning = null))
    }

    fun clearControllerCacheAndRetry() {
        viewModelScope.launch {
            updateUi { it.copy(busy = true) }
            try {
                ensureControllerDevice(forceCreate = true)
                updateUi { it.copy(devices = loadTargetDevices()) }
            } catch (error: Throwable) {
                updateUi { it.copy(error = humanError(error)) }
            } finally {
                updateUi { it.copy(busy = false) }
            }
        }
    }

    fun pingSignaling(manual: Boolean = false) {
        val now = System.currentTimeMillis()
        val needsWarmUp = manual || lastSignalPingSuccessMs == 0L || (now - lastSignalPingSuccessMs) >= 60_000L
        val samples = if (manual) 2 else 1
        viewModelScope.launch {
            val res = runCatching { api.pingHealthInfo(warmUp = needsWarmUp, samples = samples) }.getOrNull()
            if (res != null) {
                lastSignalPingSuccessMs = System.currentTimeMillis()
                updateUi {
                    it.copy(
                        signalRttMs = res.rttMs,
                        signalEdgePop = res.edgePop,
                        notice = if (manual) {
                            app.getString(R.string.notice_signal_rtt, ApiClient.formatRttBadge(res.rttMs, res.edgePop))
                        } else {
                            it.notice
                        },
                    )
                }
            } else {
                updateUi {
                    it.copy(
                        signalRttMs = null,
                        signalEdgePop = null,
                        notice = if (manual) app.getString(R.string.notice_signal_offline) else it.notice,
                    )
                }
            }
        }
    }

    fun updateAccountPreferences(prefs: AccountPreferences) {
        val prev = _accountPreferences.value
        val prevPreset = when (prev.themePreset.trim().lowercase()) {
            "n4" -> "n4"
            "minimal" -> "minimal"
            else -> "12t"
        }
        val rawPreset = prefs.themePreset.trim().lowercase()
        val normalizedPreset = when (rawPreset) {
            "n4" -> "n4"
            "minimal" -> "minimal"
            else -> "12t"
        }
        val requestedColorMode = prefs.colorMode.trim().lowercase().let {
            if (it == "light" || it == "dark" || it == "system") it else "system"
        }
        val resolvedColorMode = if (normalizedPreset != prevPreset && requestedColorMode == prev.colorMode.trim().lowercase()) {
            if (normalizedPreset == "n4" || normalizedPreset == "minimal") "light" else "system"
        } else {
            requestedColorMode
        }
        val normalized = prefs.copy(
            themePreset = normalizedPreset,
            language = AppLanguage.normalize(prefs.language),
            colorMode = resolvedColorMode,
            defaultCodec = prefs.defaultCodec.trim().lowercase().let {
                if (it.isBlank() || it == "auto") "hevc" else it
            },
            bitrateCapMbps = if (prefs.bitrateCapMbps <= 0) 0 else prefs.bitrateCapMbps.coerceIn(4, 10_000),
        )
        applyAccountPreferences(normalized, fromServer = false)
        if (!_uiState.value.loggedIn) {
            lastSyncedAccountPrefs = normalized
            return
        }
        prefsUpdateJob?.cancel()
        prefsUpdateJob = viewModelScope.launch {
            try {
                val res = api.updatePreferences(normalized)
                lastSyncedAccountPrefs = res.preferences
                applyAccountPreferences(res.preferences, fromServer = true)
                updateUi { it.copy(notice = app.getString(R.string.notice_preferences_synced)) }
            } catch (error: CancellationException) {
                throw error
            } catch (error: Throwable) {
                applyAccountPreferences(lastSyncedAccountPrefs, fromServer = false)
                updateUi { it.copy(error = humanError(error)) }
            }
        }
    }

    fun toggleFavoriteDevice(device: Device) {
        if (!_uiState.value.loggedIn) return
        viewModelScope.launch {
            runCatching { api.updateDevice(device.id, DevicePatch(favorite = !device.favorite)) }
                .onSuccess { updated ->
                    updateUi { st ->
                        st.copy(devices = st.devices.map { if (it.id == updated.id) updated else it })
                    }
                }
                .onFailure { err ->
                    updateUi { it.copy(error = humanError(err)) }
                }
        }
    }

    fun wakeDevice(device: Device, relayDeviceId: String? = null) {
        if (!_uiState.value.loggedIn) return
        val req = WakeDeviceRequest(relayDeviceId = relayDeviceId?.trim()?.ifBlank { null })
        viewModelScope.launch {
            runCatching { api.wakeDevice(device.id, req) }
                .onSuccess { resp ->
                    val eval = WakeOutcomePolicy.evaluate(resp, device)
                    val wirelessSuffix = if (eval.wirelessMacWarning) {
                        " · " + app.getString(R.string.wol_wireless_mac_warning)
                    } else {
                        ""
                    }
                    when {
                        !eval.isError && eval.succeededVia.isNotBlank() -> {
                            var msg = app.getString(R.string.notice_wake_sent_relay, eval.succeededVia)
                            if (eval.failedDetail.isNotBlank()) {
                                msg += " · " + app.getString(R.string.error_wake_relay_failed, eval.failedDetail)
                            } else if (eval.offlineGateways.isNotEmpty()) {
                                msg += " · " + app.getString(R.string.error_wake_gateway_offline, eval.offlineGateways.joinToString(", "))
                            }
                            updateUi { it.copy(notice = msg + wirelessSuffix) }
                        }
                        eval.noRelaysTried && eval.offlineGateways.isNotEmpty() -> {
                            updateUi {
                                it.copy(error = app.getString(R.string.error_wake_gateway_offline, eval.offlineGateways.joinToString(", ")) + wirelessSuffix)
                            }
                        }
                        eval.noRelaysTried -> {
                            updateUi { it.copy(notice = app.getString(R.string.notice_wake_no_relay) + wirelessSuffix) }
                        }
                        else -> {
                            updateUi {
                                it.copy(error = app.getString(R.string.error_wake_relay_failed, eval.failedDetail.ifBlank { "timeout" }) + wirelessSuffix)
                            }
                        }
                    }
                }
                .onFailure { err ->
                    updateUi { it.copy(error = humanError(err)) }
                }
        }
    }

    fun triggerRemoteDeviceUpdate(device: Device) {
        val snapshot = _uiState.value
        if (!snapshot.loggedIn || device.id.isBlank() || device.id in snapshot.remoteUpdateDeviceBusyIds) return
        val targetVer = snapshot.latestKnownHostVersion
        updateUi { it.copy(remoteUpdateDeviceBusyIds = it.remoteUpdateDeviceBusyIds + device.id) }
        viewModelScope.launch {
            runCatching { api.triggerDeviceUpdate(device.id, targetVer) }
                .onSuccess { res ->
                    val nowSec = Wire.nowSeconds()
                    updateUi { st ->
                        val nextBusy = st.remoteUpdateDeviceBusyIds - device.id
                        if (!res.accepted) {
                            st.copy(
                                remoteUpdateDeviceBusyIds = nextBusy,
                                notice = remoteUpdateSkipReasonMessage(res.reason),
                            )
                        } else {
                            val nextDevices = st.devices.map { d ->
                                if (d.id == device.id) {
                                    d.copy(
                                        updateStatus = DeviceUpdateStatus(
                                            requestId = res.requestId,
                                            deviceId = device.id,
                                            phase = "queued",
                                            currentVersion = d.appVersion,
                                            targetVersion = targetVer,
                                            updatedAt = nowSec,
                                        ),
                                    )
                                } else {
                                    d
                                }
                            }
                            st.copy(
                                devices = nextDevices,
                                remoteUpdateDeviceBusyIds = nextBusy,
                                notice = app.getString(R.string.remote_update_sent_single),
                            )
                        }
                    }
                }
                .onFailure { err ->
                    updateUi {
                        it.copy(
                            remoteUpdateDeviceBusyIds = it.remoteUpdateDeviceBusyIds - device.id,
                            error = app.getString(R.string.remote_update_failed_single, humanError(err)),
                        )
                    }
                }
        }
    }

    fun triggerRemoteUpdateAll() {
        val snapshot = _uiState.value
        if (!snapshot.loggedIn || snapshot.remoteUpdateAllBusy) return
        val summary = summarizeRemoteUpdateFleet(snapshot.devices, snapshot.latestKnownHostVersion)
        if (summary.updatableOnlineCount == 0) {
            val msg = if (summary.updatingCount > 0) {
                app.getString(R.string.remote_update_already_updating_all)
            } else {
                app.getString(R.string.remote_update_none_available)
            }
            updateUi { it.copy(notice = msg) }
            return
        }
        val targetVer = summary.targetVersion
        updateUi { it.copy(remoteUpdateAllBusy = true) }
        viewModelScope.launch {
            runCatching { api.triggerUpdateAllDevices(targetVer) }
                .onSuccess { resp ->
                    val acceptedIds = resp.results.filter { it.accepted }.map { it.deviceId }.toSet()
                    val nowSec = Wire.nowSeconds()
                    val noticeMsg = when {
                        resp.dispatched > 0 && resp.skipped > 0 ->
                            app.getString(R.string.remote_update_started_all_with_skipped, resp.dispatched, resp.skipped)
                        resp.dispatched > 0 ->
                            app.getString(R.string.remote_update_started_all, resp.dispatched)
                        else ->
                            app.getString(R.string.remote_update_none_available)
                    }
                    updateUi { st ->
                        val nextDevices = st.devices.map { d ->
                            if (d.id in acceptedIds) {
                                d.copy(
                                    updateStatus = DeviceUpdateStatus(
                                        requestId = resp.requestId,
                                        deviceId = d.id,
                                        phase = "queued",
                                        currentVersion = d.appVersion,
                                        targetVersion = targetVer,
                                        updatedAt = nowSec,
                                    ),
                                )
                            } else {
                                d
                            }
                        }
                        st.copy(
                            devices = nextDevices,
                            remoteUpdateAllBusy = false,
                            notice = noticeMsg,
                        )
                    }
                }
                .onFailure { err ->
                    updateUi {
                        it.copy(
                            remoteUpdateAllBusy = false,
                            error = app.getString(R.string.remote_update_failed_all, humanError(err)),
                        )
                    }
                }
        }
    }

    private fun remoteUpdateSkipReasonMessage(reason: String): String = when (reason.trim().lowercase()) {
        "offline" -> app.getString(R.string.remote_update_reason_offline)
        "unsupported" -> app.getString(R.string.remote_update_reason_unsupported)
        "up_to_date" -> app.getString(R.string.remote_update_reason_up_to_date)
        "already_updating" -> app.getString(R.string.remote_update_reason_already_updating)
        else -> app.getString(R.string.remote_update_reason_generic)
    }

    fun approveQrLogin(qrIdOrUri: String, onDone: (Boolean) -> Unit = {}) {
        if (!_uiState.value.loggedIn || qrIdOrUri.isBlank()) {
            onDone(false)
            return
        }
        viewModelScope.launch {
            updateUi { it.copy(busy = true, error = null) }
            try {
                api.approveQrAuth(qrIdOrUri)
                updateUi { it.copy(busy = false, notice = app.getString(R.string.notice_qr_approved)) }
                onDone(true)
            } catch (error: Throwable) {
                updateUi { it.copy(busy = false, error = humanError(error)) }
                onDone(false)
            }
        }
    }

    fun updateTouchSettings(sensitivity: Float, haptic: Boolean, biometric: Boolean) {
        secureStore.setTrackpadSensitivity(sensitivity)
        secureStore.setHapticFeedback(haptic)
        secureStore.setBiometricLock(biometric)
        updateUi {
            it.copy(
                trackpadSensitivity = secureStore.trackpadSensitivity,
                hapticFeedback = haptic,
                biometricLock = biometric,
            )
        }
    }

    fun setDefaultPointerMode(mode: String) {
        secureStore.setDefaultPointerMode(mode)
        updateUi { it.copy(defaultPointerMode = secureStore.defaultPointerMode) }
    }

    private fun applyAccountPreferences(prefs: AccountPreferences, fromServer: Boolean = false) {
        val normalizedPreset = when (prefs.themePreset.trim().lowercase()) {
            "n4" -> "n4"
            "minimal" -> "minimal"
            else -> "12t"
        }
        val normalizedCodec = prefs.defaultCodec.trim().lowercase().let {
            if (it.isBlank() || it == "auto") "hevc" else it
        }
        val clean = prefs.copy(
            themePreset = normalizedPreset,
            defaultCodec = normalizedCodec,
        )
        secureStore.saveAccountPreferences(clean)
        _accountPreferences.value = clean
        if (fromServer) {
            lastSyncedAccountPrefs = clean
            preferences.edit().putBoolean("force_turn", clean.defaultTurn).apply()
            updateUi { it.copy(accountPreferences = clean, forceTurn = clean.defaultTurn) }
        } else {
            updateUi { it.copy(accountPreferences = clean) }
        }
    }

    private suspend fun completeAccountLogin(user: User) {
        ensureControllerDevice()
        val devices = loadTargetDevices()
        val syncedPrefs = runCatching { api.getPreferences().preferences }.getOrNull()
        if (syncedPrefs != null) {
            applyAccountPreferences(syncedPrefs, fromServer = true)
        }
        val loadedCustomIce = runCatching { api.getCustomIce() }.getOrElse { CustomIceResponse() }
        updateUi {
            it.copy(
                booting = false,
                loggedIn = true,
                guestMode = false,
                user = user,
                devices = devices,
                busy = false,
                error = null,
                serverUrl = api.currentBaseUrl(),
                customIce = loadedCustomIce,
                customIceSaving = false,
                customIceError = null,
                customIceNotice = null,
            )
        }
        pingSignaling()
        warmUpNatProbeAsync()
        refreshTurnNodes(force = false)
        startDeviceRefreshLoop()
        startAccountSyncLoop()
    }

    private fun warmUpNatProbeAsync() {
        val state = _uiState.value
        if (!state.loggedIn || state.forceTurn) return
        if (!natWarmupInFlight.compareAndSet(false, true)) return
        viewModelScope.launch(Dispatchers.IO) {
            try {
                runCatching {
                    val creds = api.ice()
                    val repaired = NatProbe.repairFakeIceUrls(creds.urls)
                    NatProbe.probeCached(repaired)
                }
            } finally {
                natWarmupInFlight.set(false)
            }
        }
    }

    private fun startAccountSyncLoop() {
        accountSyncJob?.cancel()
        accountSyncJob = viewModelScope.launch(Dispatchers.IO) {
            var backoffMs = 2_000L
            while (isActive) {
                ensureActive()
                val state = _uiState.value
                if (!state.loggedIn || state.guestMode || sessionEngine != null) {
                    delay(1_500)
                    continue
                }
                val deviceId = api.currentControllerId()
                if (deviceId.isNullOrBlank()) {
                    delay(2_000)
                    continue
                }
                var socket: SignalSocket? = null
                try {
                    val token = api.signalToken()
                    ensureActive()
                    val connected = SignalSocket.connect(api.signalUrl(), token, api.websocketClient())
                    socket = connected
                    accountSyncSocket = connected
                    ensureActive()
                    val hello = protocolEnvelope(
                        type = Wire.TYPE_CLIENT_HELLO,
                        deviceId = deviceId,
                        payload = payloadOf(
                            ClientHelloPayload(
                                platform = "android",
                                deviceName = controllerName(),
                                appVersion = normalizeHostVersion(BuildConfig.VERSION_NAME),
                                capabilities = listOf("preferences-sync", "presence"),
                            ),
                        ),
                    )
                    if (!connected.send(hello)) {
                        connected.close()
                        delay(backoffMs)
                        backoffMs = minOf(backoffMs * 2L, 30_000L)
                        continue
                    }
                    backoffMs = 2_000L
                    for (ev in connected.events) {
                        when (ev) {
                            is SignalEvent.Message -> handleAccountSyncMessage(ev.envelope)
                            is SignalEvent.Closed, is SignalEvent.Failed -> break
                        }
                    }
                } catch (error: CancellationException) {
                    throw error
                } catch (error: Throwable) {
                    if (error is ApiException && error.status == 401) {
                        runCatching { api.forceRefreshSignalToken() }
                    }
                } finally {
                    if (accountSyncSocket == socket) {
                        accountSyncSocket = null
                    }
                    runCatching { socket?.close() }
                }
                delay(backoffMs)
                backoffMs = minOf(backoffMs * 2L, 30_000L)
            }
        }
    }

    private fun handleAccountSyncMessage(envelope: top.syngnat.deskpeer.core.model.Envelope) {
        when (envelope.type) {
            Wire.TYPE_PREFERENCES_UPDATE -> {
                val elem = envelope.payload ?: return
                val updated = runCatching {
                    Wire.json.decodeFromJsonElement<AccountPreferences>(elem)
                }.getOrNull() ?: return
                applyAccountPreferences(updated, fromServer = true)
            }
            Wire.TYPE_PRESENCE_UPDATE -> {
                val elem = envelope.payload ?: return
                val presence = runCatching {
                    Wire.json.decodeFromJsonElement<PresencePayload>(elem)
                }.getOrNull() ?: return
                if (presence.deviceId.isNotBlank()) {
                    var found = false
                    var upgradedNotice: String? = null
                    updateUi { st ->
                        val updated = Device.filterVisibleDevices(
                            st.devices.map { d ->
                                if (d.id == presence.deviceId) {
                                    found = true
                                    val prevVersion = d.appVersion
                                    val nextVersion = presence.appVersion.trim().ifBlank { d.appVersion }
                                    val nextCapable = if (presence.online) presence.remoteUpdateCapable else false
                                    val prevStatus = d.updateStatus
                                    val nextStatus = when {
                                        !presence.online -> prevStatus
                                        prevStatus != null && (prevStatus.phase == "restarting" || !isRemoteHostOutdated(nextVersion, st.latestKnownHostVersion)) -> {
                                            if (nextVersion.isNotBlank() && nextVersion != prevVersion) {
                                                upgradedNotice = app.getString(R.string.remote_update_completed_notice, d.name, nextVersion)
                                            }
                                            null
                                        }
                                        else -> prevStatus
                                    }
                                    d.copy(
                                        online = presence.online,
                                        appVersion = nextVersion,
                                        remoteUpdateCapable = nextCapable,
                                        updateStatus = nextStatus,
                                    )
                                } else {
                                    d
                                }
                            },
                            api.currentControllerId(),
                        )
                        st.copy(devices = updated, notice = upgradedNotice ?: st.notice)
                    }
                    if (!found && presence.online) {
                        viewModelScope.launch {
                            runCatching { loadTargetDevices() }.onSuccess { list ->
                                updateUi { it.copy(devices = list) }
                            }
                        }
                    }
                }
            }
            Wire.TYPE_DEVICE_UPDATE_STATUS -> {
                val elem = envelope.payload ?: return
                val status = runCatching {
                    Wire.json.decodeFromJsonElement<DeviceUpdateStatus>(elem)
                }.getOrNull() ?: return
                val devId = status.deviceId.trim().ifBlank { envelope.deviceId.orEmpty().trim() }
                if (devId.isEmpty()) return
                val normalized = status.copy(deviceId = devId)
                updateUi { st ->
                    var devName = devId
                    val nextDevices = st.devices.map { d ->
                        if (d.id == devId) {
                            devName = d.name.ifBlank { devId }
                            val nextVer = normalized.currentVersion.trim().ifBlank { d.appVersion }
                            d.copy(appVersion = nextVer, updateStatus = normalized)
                        } else {
                            d
                        }
                    }
                    val nextNotice = when (normalized.phase.trim().lowercase()) {
                        "skipped" -> app.getString(R.string.remote_update_skipped_session_notice, devName)
                        else -> st.notice
                    }
                    val nextError = when (normalized.phase.trim().lowercase()) {
                        "failed" -> app.getString(
                            R.string.remote_update_host_failed_notice,
                            devName,
                            normalized.error.trim().ifBlank { app.getString(R.string.remote_update_phase_failed) },
                        )
                        else -> st.error
                    }
                    st.copy(devices = nextDevices, notice = nextNotice, error = nextError)
                }
            }
        }
    }

    private fun startDeviceRefreshLoop() {
        deviceRefreshJob?.cancel()
        deviceRefreshJob = viewModelScope.launch {
            while (isActive) {
                delay(10_000)
                val state = _uiState.value
                if (!state.loggedIn || state.guestMode || state.busy || sessionEngine != null) continue
                runCatching { loadTargetDevices() }.onSuccess { devices ->
                    updateUi { it.copy(devices = devices) }
                }
            }
        }
    }

    private suspend fun ensureControllerDevice(forceCreate: Boolean = false) = withContext(Dispatchers.IO) {
        if (forceCreate) {
            registeredControllerId = null
        } else {
            val existing = api.currentControllerId()
            if (existing != null) {
                if (existing == registeredControllerId) {
                    return@withContext
                }
                try {
                    val device = api.getDevice(existing)
                    if (device.publicKey == identity.publicBundle()) {
                        registeredControllerId = existing
                        return@withContext
                    }
                } catch (error: ApiException) {
                    if (error.status != 404 && error.status != 403) throw error
                    registeredControllerId = null
                }
            }
        }
        val pubKey = identity.publicBundle()
        if (!forceCreate) {
            val reusable = runCatching { api.listDevices() }.getOrNull()
                ?.filter {
                    it.role.trim().equals("controller", ignoreCase = true) &&
                        it.platform.trim().equals("android", ignoreCase = true) &&
                        it.publicKey == pubKey
                }
                ?.maxByOrNull { it.lastSeenAt?.takeIf { s -> s.isNotBlank() } ?: it.createdAt.orEmpty() }
            if (reusable != null) {
                api.saveControllerId(reusable.id)
                registeredControllerId = reusable.id
                return@withContext
            }
        }
        val controller = api.createControllerDevice(
            name = controllerName(),
            platform = "android",
            publicKey = pubKey,
        )
        api.saveControllerId(controller.id)
        registeredControllerId = controller.id
    }

    private fun filterVisibleDevices(list: List<Device>, selfControllerId: String?): List<Device> {
        return Device.filterVisibleDevices(list, selfControllerId)
    }

    private suspend fun loadTargetDevices(): List<Device> {
        return filterVisibleDevices(api.listDevices(), api.currentControllerId())
    }

    fun retrySessionWithTurn() {
        val target = lastSessionTarget ?: return
        val savedAgentSnapshot = sessionEngine?.exportAgentSnapshot()
        val savedShellId = sessionEngine?.exportTerminalShellId()
        launchEngine(
            target = target,
            pin = lastSessionPin,
            guest = lastSessionGuest,
            forceTurnOverride = true,
            requestedPermissions = lastSessionPermissions,
            sessionKind = lastSessionKind,
            initialAgentSnapshot = savedAgentSnapshot,
            initialTerminalShellId = savedShellId,
        )
    }

    private fun guestPermissionsForMode(mode: Int): Permissions = when (mode) {
        1 -> Permissions(screen = true, mouse = false, keyboard = false)
        2 -> Permissions(screen = true, mouse = false, keyboard = false, files = true)
        else -> Permissions(
            screen = true,
            mouse = true,
            keyboard = true,
            clipboard = true,
            clipboardFiles = true,
            files = true,
            audioSystem = true,
            terminal = true,
        )
    }

    private fun launchEngine(
        target: Device,
        pin: String?,
        guest: Boolean,
        forceTurnOverride: Boolean? = null,
        requestedPermissions: Permissions? = null,
        sessionKind: String = SessionKind.DESKTOP,
        resetRetry: Boolean = true,
        initialStatusDetail: String? = null,
        initialAgentSnapshot: AgentSessionSnapshot? = null,
        initialTerminalShellId: String? = null,
        initialCwd: String? = null,
    ) {
        accountSyncJob?.cancel()
        accountSyncJob = null
        runCatching { accountSyncSocket?.close() }
        accountSyncSocket = null
        agentReconnectJob?.cancel()
        agentReconnectJob = null
        sessionEngine?.close(preserveAgentCache = initialAgentSnapshot != null)
        if (resetRetry) {
            p2pAutoRetryCount = 0
            agentReconnectCount = 0
            userDisconnectedSession = false
        }
        val normalizedKind = SessionKind.normalize(sessionKind)
        lastSessionTarget = target
        lastSessionPin = pin
        lastSessionGuest = guest
        lastSessionPermissions = requestedPermissions
        lastSessionForceTurn = forceTurnOverride
        lastSessionKind = normalizedKind
        SessionForegroundService.start(app, target.name)
        val preferredCodec = VideoCodec.fromWire(_uiState.value.accountPreferences.defaultCodec)
            ?.takeIf { it != VideoCodec.AUTO }
            ?: VideoCodec.HEVC
        val maxBitrateKbps = _uiState.value.accountPreferences.bitrateCapMbps.let { if (it > 0) it * 1000 else 0 }
        // Manual encoder speed UI was removed (L-139); always start in AUTO so
        // users upgrading from older builds are never stuck on a hidden preset.
        val initialEncoderSpeed = top.syngnat.deskpeer.core.session.EncoderSpeed.AUTO
        val turnSnapshot = _uiState.value
        val effectiveForceTurn = forceTurnOverride ?: turnSnapshot.forceTurn
        val initialTurnMaxKbps = if (effectiveForceTurn) {
            resolveActiveTurnMaxKbps(
                creds = IceCredentials(
                    urls = emptyList(),
                    username = "",
                    credential = "",
                    expiresAt = 0L,
                    turnNodes = turnSnapshot.turnNodes,
                ),
                activeTurnHost = "",
                preferredTurnNode = turnSnapshot.preferredTurnNode,
            )
        } else {
            0
        }
        val turnProbesFresh = turnSnapshot.turnNodes.isNotEmpty() &&
            (System.currentTimeMillis() - lastTurnProbedAtMs) < TURN_PROBE_CACHE_TTL_MS
        val engine = SessionEngine(
            context = app,
            api = api,
            identityManager = identity,
            target = target,
            controllerName = controllerName(),
            pin = pin?.takeIf { it.isNotBlank() },
            guest = guest,
            forceTurn = effectiveForceTurn,
            decoderMode = turnSnapshot.decoderMode,
            requestedPermissions = requestedPermissions,
            sessionKind = normalizedKind,
            preferredCodec = preferredCodec,
            maxBitrateKbps = maxBitrateKbps,
            initialEncoderSpeed = initialEncoderSpeed,
            initialStatusDetail = initialStatusDetail,
            forceNatRefresh = !resetRetry && !NatProbe.hasKnownCachedResult(),
            preferredTurnNode = turnSnapshot.preferredTurnNode,
            initialTurnMaxKbps = initialTurnMaxKbps,
            cachedTurnProbes = turnSnapshot.turnProbes.values.toList(),
            turnProbesFresh = turnProbesFresh,
            initialAgentSnapshot = initialAgentSnapshot,
            initialAgentPersistedSession = if (normalizedKind == SessionKind.AGENT && initialAgentSnapshot == null) {
                loadPersistedAgentSession(target.id)
            } else {
                null
            },
            initialTerminalShellId = initialTerminalShellId,
            initialCwd = initialCwd,
            onAgentApprovalRequested = { req ->
                if (!appInForeground) {
                    top.syngnat.deskpeer.service.AgentApprovalNotifier.notifyIfAllowed(app, target.name, req)
                }
            },
            onAgentContextChanged = { persisted ->
                savePersistedAgentSession(target.id, persisted)
            },
            onTurnNodesDiscovered = ::onSessionTurnNodesUpdated,
        )
        engine.setAppBackgrounded(!appInForeground)
        engine.onForegroundReconnectNeeded = {
            if (sessionEngine === engine) {
                val reconnectTarget = lastSessionTarget
                val canReconnect = reconnectTarget != null && SessionBackgroundPolicy.shouldAutoReconnect(
                    isGuest = lastSessionGuest,
                    hasPin = !lastSessionPin.isNullOrBlank(),
                )
                if (canReconnect) {
                    val savedAgentSnapshot = engine.exportAgentSnapshot()
                    val savedShellId = engine.exportTerminalShellId()
                    launchEngine(
                        target = reconnectTarget!!,
                        pin = lastSessionPin,
                        guest = lastSessionGuest,
                        forceTurnOverride = lastSessionForceTurn,
                        requestedPermissions = lastSessionPermissions,
                        sessionKind = lastSessionKind,
                        resetRetry = true,
                        initialStatusDetail = app.getString(R.string.session_status_reconnecting_background),
                        initialAgentSnapshot = savedAgentSnapshot,
                        initialTerminalShellId = savedShellId,
                    )
                } else {
                    engine.failAfterBackgroundDrop()
                }
            }
        }
        sessionEngine = engine
        sessionJob?.cancel()
        publishSessionState(engine.state.value)
        sessionJob = viewModelScope.launch {
            engine.state.collect { state ->
                if (state.phase == SessionPhase.CONNECTED) {
                    agentReconnectCount = 0
                }
                val retryTarget = lastSessionTarget
                if (state.phase == SessionPhase.ERROR &&
                    state.canAutoRetryP2P &&
                    p2pAutoRetryCount == 0 &&
                    !lastSessionGuest &&
                    retryTarget != null
                ) {
                    p2pAutoRetryCount = 1
                    val retryMsg = app.getString(R.string.session_status_retrying_p2p)
                    publishSessionState(
                        state.copy(
                            phase = SessionPhase.CONNECTING,
                            error = null,
                            canRetryWithTurn = false,
                            canAutoRetryP2P = false,
                            reconnectingAgent = state.agentMode && engine.exportAgentSnapshot() != null,
                            statusDetail = retryMsg,
                        ),
                    )
                    viewModelScope.launch {
                        if (sessionEngine !== engine || lastSessionTarget?.id != retryTarget.id) {
                            return@launch
                        }
                        launchEngine(
                            target = retryTarget,
                            pin = lastSessionPin,
                            guest = false,
                            forceTurnOverride = false,
                            requestedPermissions = lastSessionPermissions,
                            sessionKind = lastSessionKind,
                            resetRetry = false,
                            initialStatusDetail = retryMsg,
                            initialAgentSnapshot = engine.exportAgentSnapshot(),
                            initialTerminalShellId = engine.exportTerminalShellId(),
                        )
                    }
                    return@collect
                }
                val isAgentSession = lastSessionKind == SessionKind.AGENT || state.agentMode
                val unexpectedDrop = state.phase == SessionPhase.ERROR ||
                    (state.phase == SessionPhase.ENDED && !state.remoteExplicitlyEnded && !userDisconnectedSession)
                if (isAgentSession && unexpectedDrop && retryTarget != null) {
                    val turnUnavailable = state.error == app.getString(R.string.session_error_turn_unavailable)
                    val decision = AgentReconnectPolicy.decide(
                        isAgentMode = true,
                        userDisconnected = userDisconnectedSession,
                        remoteExplicitlyEnded = state.remoteExplicitlyEnded,
                        everConnected = state.everConnected,
                        attemptSoFar = agentReconnectCount,
                        wasForceTurn = engine.isForceTurn,
                        isGuest = lastSessionGuest,
                        hasPin = !lastSessionPin.isNullOrBlank(),
                        turnUnavailableError = turnUnavailable,
                    )
                    if (decision.shouldReconnect) {
                        agentReconnectCount = decision.nextAttempt
                        val savedSnapshot = engine.exportAgentSnapshot()
                        val retryStatus = app.getString(
                            R.string.agent_status_reconnecting_attempt,
                            decision.nextAttempt,
                            AgentReconnectPolicy.MAX_ATTEMPTS,
                        )
                        publishSessionState(
                            state.copy(
                                phase = SessionPhase.CONNECTING,
                                error = null,
                                canRetryWithTurn = false,
                                canAutoRetryP2P = false,
                                reconnectingAgent = true,
                                statusDetail = retryStatus,
                            ),
                        )
                        agentReconnectJob?.cancel()
                        agentReconnectJob = viewModelScope.launch {
                            if (decision.delayMs > 0L) {
                                delay(decision.delayMs)
                            }
                            if (userDisconnectedSession || sessionEngine !== engine || lastSessionTarget?.id != retryTarget.id) {
                                return@launch
                            }
                            launchEngine(
                                target = retryTarget,
                                pin = lastSessionPin,
                                guest = lastSessionGuest,
                                forceTurnOverride = decision.forceTurn,
                                requestedPermissions = lastSessionPermissions,
                                sessionKind = SessionKind.AGENT,
                                resetRetry = false,
                                initialStatusDetail = retryStatus,
                                initialAgentSnapshot = savedSnapshot,
                            )
                        }
                        return@collect
                    }
                }
                publishSessionState(state)
                if (state.phase == SessionPhase.ENDED || state.phase == SessionPhase.ERROR) {
                    SessionForegroundService.stop(app)
                }
            }
        }
        engine.startAsync()
    }

    private fun controllerName(): String {
        val manufacturer = Build.MANUFACTURER?.takeIf { it.isNotBlank() }?.replaceFirstChar {
            if (it.isLowerCase()) it.titlecase() else it.toString()
        }
        val model = Build.MODEL?.takeIf { it.isNotBlank() } ?: "Android"
        val device = if (manufacturer != null && !model.startsWith(manufacturer, ignoreCase = true)) {
            "$manufacturer $model"
        } else {
            model
        }
        return device
    }

    private fun humanError(error: Throwable): String {
        if (error is ApiException) {
            return when (error.code) {
                "invalid_credentials" -> app.getString(R.string.error_invalid_credentials)
                "disposable_email" -> app.getString(R.string.error_disposable_email)
                "email_taken" -> app.getString(R.string.error_email_taken)
                "weak_password" -> if (error.message.contains("space", ignoreCase = true)) {
                    app.getString(R.string.error_password_spaces)
                } else {
                    app.getString(R.string.error_weak_password)
                }
                "invalid_guest_code" -> app.getString(R.string.error_invalid_guest_code)
                "unauthorized", "invalid_refresh_token" -> app.getString(R.string.error_session_expired)
                "registration_disabled" -> app.getString(R.string.error_registration_disabled)
                "rate_limited" -> app.getString(R.string.error_rate_limited)
                "qr_expired", "qr_not_found" -> app.getString(R.string.error_qr_expired)
                "missing_mac_address" -> app.getString(R.string.error_missing_mac_address)
                "email_not_configured" -> app.getString(R.string.error_email_not_configured)
                "cooldown_active" -> error.retryAfterSec?.takeIf { it > 0 }?.let { sec ->
                    app.getString(R.string.error_cooldown_active, sec)
                } ?: app.getString(R.string.error_cooldown_active_generic)
                "email_send_failed" -> app.getString(R.string.error_email_send_failed)
                "verification_code_required" -> app.getString(R.string.error_verification_code_required)
                "invalid_reset_code", "invalid_verification_code" -> app.getString(R.string.error_invalid_reset_code)
                "invalid_current_password" -> app.getString(R.string.error_invalid_current_password)
                "same_password" -> app.getString(R.string.error_same_password)
                "invalid_email" -> app.getString(R.string.error_email_invalid)
                else -> if (error.status == 404) {
                    app.getString(R.string.error_wake_unsupported_server)
                } else {
                    app.getString(R.string.error_generic)
                }
            }
        }
        return when (error) {
            is UnknownHostException -> app.getString(R.string.error_network)
            is ConnectException -> app.getString(R.string.error_network)
            is SocketTimeoutException -> app.getString(R.string.error_timeout)
            else -> app.getString(R.string.error_generic)
        }
    }

    private fun emailAuthError(error: Throwable): String {
        if (error is ApiException && error.status == 404) {
            return app.getString(R.string.error_email_auth_unsupported_server)
        }
        return humanError(error)
    }

    private fun onSessionTurnNodesUpdated(
        nodes: List<TurnNodeInfo>,
        probes: List<TurnNodeProbeResult>?,
        activeHost: String,
    ) {
        if (probes != null && probes.isNotEmpty()) {
            lastTurnProbedAtMs = System.currentTimeMillis()
        }
        updateUi { st ->
            val nextNodes = if (nodes.isNotEmpty()) nodes else st.turnNodes
            val nextProbes = if (probes != null && probes.isNotEmpty()) {
                val merged = LinkedHashMap(st.turnProbes)
                for (probe in probes) {
                    if (probe.host.isNotEmpty()) {
                        merged[probe.host] = probe
                    }
                }
                merged
            } else {
                st.turnProbes
            }
            st.copy(
                turnNodes = nextNodes,
                turnProbes = nextProbes,
                activeTurnHost = activeHost,
            )
        }
        if (probes == null && nodes.size > 1 &&
            (System.currentTimeMillis() - lastTurnProbedAtMs) >= TURN_PROBE_CACHE_TTL_MS
        ) {
            refreshTurnNodes(force = false)
        }
    }

    override fun onCleared() {
        accountSyncJob?.cancel()
        deviceRefreshJob?.cancel()
        turnProbeJob?.cancel()
        customIceJob?.cancel()
        passwordResetCooldownJob?.cancel()
        registerCodeCooldownJob?.cancel()
        agentReconnectJob?.cancel()
        sessionEngine?.close()
        SessionForegroundService.stop(app)
        super.onCleared()
    }

    private companion object {
        const val TURN_PROBE_CACHE_TTL_MS = 45_000L
    }
}
