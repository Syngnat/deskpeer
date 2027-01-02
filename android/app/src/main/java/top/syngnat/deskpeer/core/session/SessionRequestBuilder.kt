package top.syngnat.deskpeer.core.session

import kotlinx.serialization.decodeFromString
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.Device
import top.syngnat.deskpeer.core.model.GuestJoinResponse
import top.syngnat.deskpeer.core.model.Permissions
import top.syngnat.deskpeer.core.model.PublicKeyBundle
import top.syngnat.deskpeer.core.model.SessionAcceptPayload
import top.syngnat.deskpeer.core.model.SessionKind
import top.syngnat.deskpeer.core.model.SessionRequestPayload
import top.syngnat.deskpeer.core.model.Wire
import top.syngnat.deskpeer.core.net.ApiClient
import top.syngnat.deskpeer.core.security.SecureMessageCrypto

internal class SessionSetupException(message: String) : Exception(message)

internal sealed interface GuestJoinInputValidation {
    data class Valid(val code: String, val pin: String?) : GuestJoinInputValidation
    data class Invalid(val messageRes: Int) : GuestJoinInputValidation
}

internal object GuestJoinValidator {
    fun validateInputs(
        rawCode: String,
        rawPin: String,
        requireUnattended: Boolean = false,
    ): GuestJoinInputValidation {
        val code = ApiClient.normalizeRemoteCode(rawCode)
        if (code.length != 9) {
            return GuestJoinInputValidation.Invalid(
                if (requireUnattended) R.string.error_device_code_length else R.string.error_remote_code_length,
            )
        }
        val pin = rawPin.filter(Char::isDigit)
        if (requireUnattended) {
            if (pin.length != 6) {
                return GuestJoinInputValidation.Invalid(R.string.session_error_pin_invalid)
            }
        } else if (pin.isNotEmpty() && pin.length != 6) {
            return GuestJoinInputValidation.Invalid(R.string.session_error_pin_invalid)
        }
        return GuestJoinInputValidation.Valid(code = code, pin = pin.ifEmpty { null })
    }

    fun validateJoinResponse(pin: String?, join: GuestJoinResponse): Int? {
        if (!pin.isNullOrEmpty() && !join.allowUnattended) {
            return R.string.error_guest_code_no_unattended
        }
        return null
    }
}

internal fun isAgentAcceptCompatible(
    requestedAgent: Boolean,
    accept: SessionAcceptPayload,
): Boolean = !requestedAgent || accept.isAgentKind

internal fun isShellAcceptCompatible(
    requestedShell: Boolean,
    accept: SessionAcceptPayload,
): Boolean = !requestedShell || accept.isShellSession || accept.headless

internal fun isFilesAcceptCompatible(
    requestedFiles: Boolean,
    accept: SessionAcceptPayload,
): Boolean = !requestedFiles || accept.isFilesSession

internal fun buildSessionRequestPayload(
    guest: Boolean,
    pin: String?,
    target: Device,
    sessionId: String,
    localDeviceId: String,
    capabilities: List<String>,
    videoCodecs: List<String>,
    videoCodec: String,
    transport: String,
    turnHost: String? = null,
    natType: String? = null,
    natPortStep: Int? = null,
    requestedPermissions: Permissions? = null,
    sessionKind: String? = null,
    controllerName: String? = null,
    controllerOs: String? = null,
    initialCwd: String? = null,
    encryptPin: (normalizedPin: String, targetKey: String, context: String) -> String = { normalizedPin, targetKey, context ->
        runCatching { Wire.json.decodeFromString<PublicKeyBundle>(targetKey) }
            .getOrElse { throw IllegalArgumentException("Target device encryption key is invalid") }
        SecureMessageCrypto.encrypt(
            publicBundle = targetKey,
            plaintext = normalizedPin.toByteArray(Charsets.UTF_8),
            context = context,
        )
    },
    invalidPinMessage: () -> String = { "Unattended PIN must be exactly 6 digits." },
    missingKeyMessage: () -> String = { "This device has no encryption key. Sign in again on the target PC." },
): SessionRequestPayload {
    val normalizedKind = SessionKind.normalize(sessionKind)
    val isAgent = normalizedKind == SessionKind.AGENT
    val isShell = normalizedKind == SessionKind.SHELL
    val isFiles = normalizedKind == SessionKind.FILES
    val wireSessionKind = when {
        isAgent -> SessionKind.AGENT
        isShell -> SessionKind.SHELL
        isFiles -> SessionKind.FILES
        else -> null
    }
    val effectiveCapabilities = when {
        isAgent -> (capabilities + Wire.CAPABILITY_AGENT_CLI).distinct()
        isShell -> (capabilities + Wire.CAPABILITY_SHELL).distinct()
        isFiles -> (capabilities + Wire.CAPABILITY_FILES).distinct()
        else -> capabilities
    }
    val effectiveVideoCodecs = if (isAgent || isShell || isFiles) null else videoCodecs
    val effectiveVideoCodec = if (isAgent || isShell || isFiles) null else videoCodec
    val effectivePermissions = when {
        isAgent -> Permissions.agentOnly()
        isShell -> Permissions.shellOnly()
        isFiles -> Permissions.filesOnly()
        else -> requestedPermissions
    }
    val cleanControllerName = controllerName?.trim()?.takeIf { it.isNotEmpty() }
    val cleanControllerOs = controllerOs?.trim()?.takeIf { it.isNotEmpty() }
    val cleanInitialCwd = initialCwd?.trim()?.takeIf { it.isNotEmpty() }
    val normalizedPin = pin?.filter(Char::isDigit)?.take(6)?.takeIf { pin.isNotBlank() }
    if (normalizedPin.isNullOrBlank()) {
        return SessionRequestPayload(
            mode = if (guest) Wire.MODE_ATTENDED else Wire.MODE_TRUSTED,
            sessionKind = wireSessionKind,
            capabilities = effectiveCapabilities,
            videoCodecs = effectiveVideoCodecs,
            videoCodec = effectiveVideoCodec,
            transport = transport,
            turnHost = turnHost?.takeIf { it.isNotBlank() },
            natType = natType,
            natPortStep = natPortStep,
            requestedPermissions = effectivePermissions,
            controllerName = cleanControllerName,
            controllerOs = cleanControllerOs,
            initialCwd = cleanInitialCwd,
        )
    }
    if (normalizedPin.length != 6) {
        throw SessionSetupException(invalidPinMessage())
    }
    val targetKey = target.publicKey?.takeIf { it.isNotBlank() }
        ?: throw SessionSetupException(missingKeyMessage())
    val context = SecureMessageCrypto.sessionContext(sessionId, localDeviceId, target.id)
    val encrypted = encryptPin(normalizedPin, targetKey, context)
    return SessionRequestPayload(
        mode = Wire.MODE_UNATTENDED,
        sessionKind = wireSessionKind,
        unattended = encrypted,
        capabilities = effectiveCapabilities,
        videoCodecs = effectiveVideoCodecs,
        videoCodec = effectiveVideoCodec,
        transport = transport,
        turnHost = turnHost?.takeIf { it.isNotBlank() },
        natType = natType,
        natPortStep = natPortStep,
        requestedPermissions = effectivePermissions,
        controllerName = cleanControllerName,
        controllerOs = cleanControllerOs,
        initialCwd = cleanInitialCwd,
    )
}
