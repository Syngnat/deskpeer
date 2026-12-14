package top.syngnat.deskpeer.ui.screens

import android.util.Patterns
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowForward
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material.icons.outlined.VisibilityOff
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.syngnat.deskpeer.AppUiState
import top.syngnat.deskpeer.BuildConfig
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.net.ApiClient
import top.syngnat.deskpeer.ui.components.BrandLockup
import top.syngnat.deskpeer.ui.components.RegistrationCodeRow
import top.syngnat.deskpeer.ui.design.components.Field as DesignField
import top.syngnat.deskpeer.ui.design.components.ScreenBackground as DesignScreenBackground
import top.syngnat.deskpeer.ui.design.components.Card as DesignCard
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant

private enum class AuthMode { LOGIN, REGISTER }

private data class FormErrors(
    val email: String? = null,
    val password: String? = null,
    val confirm: String? = null,
    val code: String? = null,
)

@Composable
fun WelcomeScreen(
    uiState: AppUiState,
    onLogin: (String, String) -> Unit,
    onRegister: (String, String, String) -> Unit,
    onGuest: () -> Unit,
    onSaveServer: (String) -> Unit = {},
    onPingServer: () -> Unit = {},
    onForgotPassword: (String) -> Unit = {},
    onSendRegisterCode: (String) -> Unit = {},
    applyBottomInsets: Boolean = true,
) {
    val p = LocalDeskPeerPalette.current
    var mode by rememberSaveable { mutableStateOf(AuthMode.LOGIN) }
    var email by rememberSaveable { mutableStateOf("") }
    var password by rememberSaveable { mutableStateOf("") }
    var confirm by rememberSaveable { mutableStateOf("") }
    var verifyCode by rememberSaveable { mutableStateOf("") }
    var showPassword by rememberSaveable { mutableStateOf(false) }
    var errors by remember { mutableStateOf(FormErrors()) }
    var showServerSheet by rememberSaveable { mutableStateOf(false) }

    fun validateEmail(): Boolean {
        val emailError = when {
            email.isBlank() -> "email_required"
            !Patterns.EMAIL_ADDRESS.matcher(email.trim()).matches() -> "email_invalid"
            else -> null
        }
        errors = errors.copy(email = emailError)
        return emailError == null
    }

    fun validate(): Boolean {
        val emailOk = validateEmail()
        val passwordError = when {
            password.isEmpty() -> "password_required"
            mode == AuthMode.REGISTER && password.any { it.isWhitespace() } -> "password_spaces"
            mode == AuthMode.REGISTER && password.length < 6 -> "password_short"
            else -> null
        }
        val confirmError = if (mode == AuthMode.REGISTER && confirm != password) "password_mismatch" else null
        val codeError = if (mode == AuthMode.REGISTER && uiState.registerCodeRequired && verifyCode.length != 6) "code_length" else null
        errors = errors.copy(password = passwordError, confirm = confirmError, code = codeError)
        return emailOk && passwordError == null && confirmError == null && codeError == null
    }

    fun submit() {
        if (!validate()) return
        if (mode == AuthMode.LOGIN) {
            onLogin(email.trim(), password)
        } else {
            onRegister(email.trim(), password, if (uiState.registerCodeRequired) verifyCode else "")
        }
    }

    DesignScreenBackground(applyBottomInsets = applyBottomInsets) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .weight(1f)
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 20.dp, vertical = 14.dp)
                .imePadding(),
        ) {
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                BrandLockup(Modifier.weight(1f))
                ServerSelector(
                    serverUrl = uiState.serverUrl,
                    signalRttMs = uiState.signalRttMs,
                    signalEdgePop = uiState.signalEdgePop,
                    onClick = {
                        onPingServer()
                        showServerSheet = true
                    },
                )
            }
            Spacer(Modifier.height(22.dp))
            DesignStatusPill(text = stringResource(R.string.welcome_eyebrow), tint = p.accent)
            Spacer(Modifier.height(10.dp))
            Text(stringResource(R.string.welcome_title), color = p.textPrimary, style = MaterialTheme.typography.displayMedium)
            Spacer(Modifier.height(6.dp))
            Text(stringResource(R.string.welcome_subtitle), color = p.textSecondary, style = MaterialTheme.typography.bodyLarge)
            Spacer(Modifier.height(18.dp))

            DesignCard(padding = 18.dp) {
                AuthModeSwitch(mode, onChange = { mode = it; errors = FormErrors() })
                Spacer(Modifier.height(18.dp))
                DesignField(
                    value = email,
                    onChange = { email = it; if (errors.email != null) errors = errors.copy(email = null) },
                    label = stringResource(R.string.label_email),
                    disabled = uiState.busy,
                    hasError = errors.email != null,
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Email, imeAction = ImeAction.Next),
                    error = errors.email?.let { authErrorText(it) },
                )
                Spacer(Modifier.height(12.dp))
                DesignField(
                    value = password,
                    onChange = { password = it; if (errors.password != null) errors = errors.copy(password = null) },
                    label = stringResource(R.string.label_password),
                    disabled = uiState.busy,
                    hasError = errors.password != null,
                    keyboardOptions = KeyboardOptions(
                        keyboardType = KeyboardType.Password,
                        imeAction = if (mode == AuthMode.REGISTER) ImeAction.Next else ImeAction.Done,
                    ),
                    visualTransformation = if (showPassword) VisualTransformation.None else PasswordVisualTransformation(),
                    trailingIcon = {
                        IconButton(onClick = { showPassword = !showPassword }) {
                            Icon(
                                if (showPassword) Icons.Outlined.VisibilityOff else Icons.Outlined.Visibility,
                                contentDescription = null,
                                tint = p.textMuted,
                            )
                        }
                    },
                    error = errors.password?.let { authErrorText(it) },
                )
                if (mode == AuthMode.LOGIN) {
                    Row(Modifier.fillMaxWidth().padding(top = 6.dp), horizontalArrangement = Arrangement.End) {
                        Text(
                            text = stringResource(R.string.forgot_password_action),
                            color = p.accent,
                            style = MaterialTheme.typography.labelMedium,
                            modifier = Modifier
                                .clickable(enabled = !uiState.busy) { onForgotPassword(email.trim()) }
                                .padding(vertical = 4.dp),
                        )
                    }
                }
                if (mode == AuthMode.REGISTER) {
                    Spacer(Modifier.height(8.dp))
                    Text(stringResource(R.string.helper_password), color = p.textMuted, style = MaterialTheme.typography.bodyMedium)
                    Spacer(Modifier.height(12.dp))
                    DesignField(
                        value = confirm,
                        onChange = { confirm = it; if (errors.confirm != null) errors = errors.copy(confirm = null) },
                        label = stringResource(R.string.label_confirm_password),
                        disabled = uiState.busy,
                        hasError = errors.confirm != null,
                        keyboardOptions = KeyboardOptions(
                            keyboardType = KeyboardType.Password,
                            imeAction = if (uiState.registerCodeRequired) ImeAction.Next else ImeAction.Done,
                        ),
                        visualTransformation = if (showPassword) VisualTransformation.None else PasswordVisualTransformation(),
                        error = errors.confirm?.let { authErrorText(it) },
                    )
                    if (uiState.registerCodeRequired) {
                        Spacer(Modifier.height(12.dp))
                        RegistrationCodeRow(
                            code = verifyCode,
                            onCodeChange = { verifyCode = it; if (errors.code != null) errors = errors.copy(code = null) },
                            sending = uiState.registerCodeSending,
                            cooldownSec = uiState.registerCodeCooldownSec,
                            busy = uiState.busy,
                            errorText = errors.code?.let { authErrorText(it) },
                            noticeText = uiState.registerCodeNotice,
                            onSendCode = { if (validateEmail()) onSendRegisterCode(email.trim()) },
                        )
                    }
                }
                Spacer(Modifier.height(18.dp))
                DesignButton(
                    label = stringResource(if (mode == AuthMode.LOGIN) R.string.button_sign_in else R.string.button_create_account),
                    onClick = ::submit,
                    disabled = uiState.busy,
                    loading = uiState.busy,
                )
            }

            Spacer(Modifier.height(14.dp))
            DesignCard(
                modifier = Modifier
                    .fillMaxWidth()
                    .clickable(enabled = !uiState.busy, onClick = onGuest),
                padding = 0.dp,
            ) {
                Row(
                    modifier = Modifier.padding(horizontal = 16.dp, vertical = 15.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Column(Modifier.weight(1f)) {
                        Text(stringResource(R.string.guest_cta_title), color = p.textPrimary, style = MaterialTheme.typography.titleMedium)
                        Spacer(Modifier.height(3.dp))
                        Text(stringResource(R.string.guest_cta_body), color = p.textSecondary, style = MaterialTheme.typography.bodyMedium)
                    }
                    Spacer(Modifier.size(10.dp))
                    Icon(Icons.AutoMirrored.Outlined.ArrowForward, contentDescription = null, tint = p.accent, modifier = Modifier.size(19.dp))
                }
            }
            Spacer(Modifier.height(24.dp))
        }
        if (showServerSheet) {
            ServerConnectionSheet(
                initialUrl = uiState.serverUrl,
                busy = uiState.busy,
                onDismiss = { showServerSheet = false },
                onSave = {
                    showServerSheet = false
                    onSaveServer(it)
                },
            )
        }
    }
}

@Composable
private fun ServerSelector(serverUrl: String, signalRttMs: Long?, signalEdgePop: String?, onClick: () -> Unit) {
    val p = LocalDeskPeerPalette.current
    val hostDisplay = if (ApiClient.isDefaultServerUrl(serverUrl)) {
        stringResource(R.string.default_server_label)
    } else {
        serverHost(serverUrl)
    }
    val changeDescription = stringResource(R.string.accessibility_change_server) + " · " + hostDisplay
    Row(
        modifier = Modifier
            .widthIn(max = 185.dp)
            .heightIn(min = 42.dp)
            .clip(CircleShape)
            .background(p.surface)
            .border(1.dp, p.border, CircleShape)
            .clickable(onClick = onClick)
            .semantics { contentDescription = changeDescription }
            .padding(horizontal = 12.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            Modifier
                .size(6.dp)
                .clip(CircleShape)
                .background(if (signalRttMs != null) p.success else p.warning),
        )
        Spacer(Modifier.size(6.dp))
        Text(
            text = when {
                signalRttMs != null && !signalEdgePop.isNullOrBlank() -> "$hostDisplay · ${signalRttMs}ms · $signalEdgePop"
                signalRttMs != null -> "$hostDisplay · ${signalRttMs}ms"
                else -> stringResource(R.string.settings_server)
            },
            color = p.textSecondary,
            style = MaterialTheme.typography.labelMedium,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f, fill = false),
        )
        Spacer(Modifier.size(5.dp))
        Icon(Icons.Outlined.Edit, contentDescription = null, tint = p.textMuted, modifier = Modifier.size(14.dp))
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun ServerConnectionSheet(
    initialUrl: String,
    busy: Boolean,
    onDismiss: () -> Unit,
    onSave: (String) -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    var server by rememberSaveable(initialUrl) { mutableStateOf(ApiClient.editableServerUrl(initialUrl)) }
    var error by remember { mutableStateOf<String?>(null) }
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val schemeMessage = stringResource(R.string.error_server_scheme)

    fun submit() {
        val value = server.trim().trimEnd('/')
        when {
            value.isBlank() || ApiClient.isDefaultServerUrl(value) -> {
                error = null
                onSave("")
            }
            !value.startsWith("https://") && !(BuildConfig.IS_DEV && value.startsWith("http://")) -> error = schemeMessage
            else -> {
                error = null
                onSave(value)
            }
        }
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = p.surface,
        contentColor = p.textPrimary,
        dragHandle = {
            Box(
                Modifier.padding(top = 10.dp, bottom = 8.dp)
                    .size(width = 40.dp, height = 4.dp)
                    .clip(CircleShape)
                    .background(p.border),
            )
        },
    ) {
        Column(Modifier.fillMaxWidth().imePadding().padding(horizontal = 22.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Box(
                    Modifier.size(40.dp).clip(RoundedCornerShape(13.dp)).background(p.accentSoft),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(Icons.Outlined.Dns, contentDescription = null, tint = p.accent, modifier = Modifier.size(21.dp))
                }
                Spacer(Modifier.size(12.dp))
                Column {
                    Text(stringResource(R.string.server_sheet_title), color = p.textPrimary, style = MaterialTheme.typography.headlineMedium)
                    Text(stringResource(R.string.server_sheet_eyebrow), color = p.textMuted, style = MaterialTheme.typography.labelMedium)
                }
            }
            Spacer(Modifier.height(16.dp))
            Text(stringResource(R.string.server_sheet_body), color = p.textSecondary, style = MaterialTheme.typography.bodyMedium)
            Spacer(Modifier.height(18.dp))
            DesignField(
                value = server,
                onChange = {
                    server = it
                    if (error != null) error = null
                },
                modifier = Modifier.testTag("server_url_field"),
                label = stringResource(R.string.label_server_url),
                disabled = busy,
                hasError = error != null,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Done),
                error = error,
            )
            Spacer(Modifier.height(8.dp))
            Text(stringResource(R.string.server_sheet_hint), color = p.textMuted, style = MaterialTheme.typography.bodyMedium)
            if (BuildConfig.IS_DEV) {
                Spacer(Modifier.height(4.dp))
                Text(stringResource(R.string.server_sheet_dev_hint), color = p.accent, style = MaterialTheme.typography.bodyMedium)
            }
            Spacer(Modifier.height(18.dp))
            DesignButton(
                modifier = Modifier.testTag("server_save"),
                label = stringResource(R.string.server_sheet_save),
                onClick = ::submit,
                disabled = busy,
            )
            Spacer(Modifier.height(8.dp))
            DesignButton(variant = DesignButtonVariant.Secondary,
                label = stringResource(R.string.action_cancel),
                onClick = onDismiss,
            )
            Spacer(Modifier.height(30.dp))
        }
    }
}

private fun serverHost(value: String): String {
    val trimmed = value.trim().trimEnd('/')
    return trimmed.substringAfter("://", trimmed).substringBefore('/').ifBlank { trimmed }
}

@Composable
private fun AuthModeSwitch(mode: AuthMode, onChange: (AuthMode) -> Unit) {
    val p = LocalDeskPeerPalette.current
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .height(IntrinsicSize.Min)
            .clip(RoundedCornerShape(15.dp))
            .background(p.surfaceAlt)
            .border(1.dp, p.border, RoundedCornerShape(15.dp))
            .padding(4.dp),
    ) {
        AuthModeItem(stringResource(R.string.login_tab), mode == AuthMode.LOGIN, Modifier.weight(1f).fillMaxHeight()) { onChange(AuthMode.LOGIN) }
        AuthModeItem(stringResource(R.string.register_tab), mode == AuthMode.REGISTER, Modifier.weight(1f).fillMaxHeight()) { onChange(AuthMode.REGISTER) }
    }
}

@Composable
private fun AuthModeItem(text: String, selected: Boolean, modifier: Modifier = Modifier, onClick: () -> Unit) {
    val p = LocalDeskPeerPalette.current
    Box(
        modifier = modifier
            .defaultMinSize(minHeight = 44.dp)
            .clip(RoundedCornerShape(12.dp))
            .background(if (selected) p.accent else Color.Transparent)
            .clickable(onClick = onClick)
            .padding(horizontal = 8.dp, vertical = 10.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = text,
            color = if (selected) p.accentText else p.textSecondary,
            fontWeight = FontWeight.SemiBold,
            fontSize = 14.sp,
            textAlign = TextAlign.Center,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
internal fun authErrorText(key: String): String = when (key) {
    "email_required" -> stringResource(R.string.error_email_required)
    "email_invalid" -> stringResource(R.string.error_email_invalid)
    "password_required" -> stringResource(R.string.error_password_required)
    "password_short" -> stringResource(R.string.error_password_short)
    "password_spaces" -> stringResource(R.string.error_password_spaces)
    "password_mismatch" -> stringResource(R.string.error_password_mismatch)
    "code_length" -> stringResource(R.string.error_reset_code_length)
    else -> key
}
