package top.syngnat.deskpeer.ui.minimal

import android.util.Patterns
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowForward
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material.icons.outlined.VisibilityOff
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.syngnat.deskpeer.AppUiState
import top.syngnat.deskpeer.BuildConfig
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.net.ApiClient
import top.syngnat.deskpeer.ui.components.DeskPeerMark
import top.syngnat.deskpeer.ui.components.RegistrationCodeRow
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.Card as DesignCard
import top.syngnat.deskpeer.ui.design.components.Chip as DesignChip
import top.syngnat.deskpeer.ui.design.components.Field as DesignField
import top.syngnat.deskpeer.ui.screens.ServerConnectionSheet
import top.syngnat.deskpeer.ui.screens.authErrorText
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette

@Composable
fun MinimalWelcomeScreen(
    uiState: AppUiState,
    onLogin: (String, String) -> Unit,
    onRegister: (String, String, String) -> Unit,
    onOpenAssist: () -> Unit,
    onSaveServer: (String) -> Unit,
    onPingServer: () -> Unit,
    onForgotPassword: (String) -> Unit = {},
    onSendRegisterCode: (String) -> Unit = {},
) {
    val p = LocalDeskPeerPalette.current
    var mode by rememberSaveable { mutableIntStateOf(0) }
    var email by rememberSaveable { mutableStateOf("") }
    var password by rememberSaveable { mutableStateOf("") }
    var confirm by rememberSaveable { mutableStateOf("") }
    var verifyCode by rememberSaveable { mutableStateOf("") }
    var showPassword by rememberSaveable { mutableStateOf(false) }
    var emailError by remember { mutableStateOf<String?>(null) }
    var passwordError by remember { mutableStateOf<String?>(null) }
    var confirmError by remember { mutableStateOf<String?>(null) }
    var codeError by remember { mutableStateOf<String?>(null) }
    var showServerSheet by rememberSaveable { mutableStateOf(false) }
    val registering = mode == 1

    fun validateEmail(): Boolean {
        val emailKey = when {
            email.isBlank() -> "email_required"
            !Patterns.EMAIL_ADDRESS.matcher(email.trim()).matches() -> "email_invalid"
            else -> null
        }
        emailError = emailKey
        return emailKey == null
    }

    fun submit() {
        val emailOk = validateEmail()
        val passwordKey = when {
            password.isEmpty() -> "password_required"
            registering && password.any { it.isWhitespace() } -> "password_spaces"
            registering && password.length < 6 -> "password_short"
            else -> null
        }
        val confirmKey = if (registering && confirm != password) "password_mismatch" else null
        val codeKey = if (registering && uiState.registerCodeRequired && verifyCode.length != 6) "code_length" else null
        passwordError = passwordKey
        confirmError = confirmKey
        codeError = codeKey
        if (emailOk && passwordKey == null && confirmKey == null && codeKey == null) {
            if (registering) {
                onRegister(email.trim(), password, if (uiState.registerCodeRequired) verifyCode else "")
            } else {
                onLogin(email.trim(), password)
            }
        }
    }

    val hostDisplay = if (ApiClient.isDefaultServerUrl(uiState.serverUrl)) {
        stringResource(R.string.minimal_default_server)
    } else {
        minimalServerHost(uiState.serverUrl)
    }

    Column(
        Modifier
            .fillMaxSize()
            .background(p.bg)
            .windowInsetsPadding(WindowInsets.statusBars.only(WindowInsetsSides.Top))
            .verticalScroll(rememberScrollState())
            .imePadding()
            .padding(horizontal = 20.dp),
    ) {
        Spacer(Modifier.height(12.dp))
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            DeskPeerMark(30.dp)
            Spacer(Modifier.size(8.dp))
            Text(
                text = "DeskPeer",
                color = p.textPrimary,
                fontSize = 17.sp,
                fontWeight = FontWeight.Bold,
            )
            Spacer(Modifier.size(7.dp))
            Box(
                Modifier
                    .clip(CircleShape)
                    .background(p.accentSoft)
                    .border(1.dp, p.accentBorder, CircleShape)
                    .padding(horizontal = 7.dp, vertical = 2.dp),
            ) {
                Text(
                    text = "Minimal",
                    color = p.accent,
                    fontSize = 12.sp,
                    fontWeight = FontWeight.Bold,
                )
            }
            Spacer(Modifier.weight(1f))
            Row(
                Modifier
                    .clip(CircleShape)
                    .background(p.surface)
                    .border(1.dp, p.border, CircleShape)
                    .clickable {
                        onPingServer()
                        showServerSheet = true
                    }
                    .padding(horizontal = 11.dp, vertical = 7.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Box(
                    Modifier
                        .size(6.dp)
                        .clip(CircleShape)
                        .background(if (uiState.signalRttMs != null) p.success else p.warning),
                )
                Spacer(Modifier.size(5.dp))
                Text(
                    text = hostDisplay,
                    color = p.textSecondary,
                    fontSize = 12.sp,
                    fontWeight = FontWeight.Medium,
                    maxLines = 1,
                )
            }
        }

        Spacer(Modifier.height(28.dp))
        Text(
            text = stringResource(R.string.minimal_sign_in_title),
            color = p.textPrimary,
            fontSize = 26.sp,
            fontWeight = FontWeight.Bold,
        )
        Spacer(Modifier.height(5.dp))
        Text(
            text = stringResource(R.string.minimal_sign_in_subtitle),
            color = p.textMuted,
            fontSize = 12.sp,
            lineHeight = 19.sp,
        )
        Spacer(Modifier.height(18.dp))

        DesignCard(modifier = Modifier.fillMaxWidth(), padding = 18.dp) {
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                DesignChip(
                    text = stringResource(R.string.login_tab),
                    selected = !registering,
                    modifier = Modifier.weight(1f),
                ) {
                    mode = 0
                    emailError = null
                    passwordError = null
                    confirmError = null
                    codeError = null
                }
                DesignChip(
                    text = stringResource(R.string.register_tab),
                    selected = registering,
                    modifier = Modifier.weight(1f),
                ) {
                    mode = 1
                    emailError = null
                    passwordError = null
                    confirmError = null
                    codeError = null
                }
            }
            Spacer(Modifier.height(14.dp))
            DesignField(
                value = email,
                onChange = {
                    email = it
                    emailError = null
                },
                placeholder = stringResource(R.string.label_email),
                disabled = uiState.busy,
                hasError = emailError != null,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Email, imeAction = ImeAction.Next),
            )
            emailError?.let {
                Spacer(Modifier.height(4.dp))
                Text(authErrorText(it), color = p.danger, fontSize = 12.sp)
            }
            Spacer(Modifier.height(10.dp))
            DesignField(
                value = password,
                onChange = {
                    password = it
                    passwordError = null
                },
                placeholder = stringResource(R.string.label_password),
                disabled = uiState.busy,
                hasError = passwordError != null,
                keyboardOptions = KeyboardOptions(
                    keyboardType = KeyboardType.Password,
                    imeAction = if (registering) ImeAction.Next else ImeAction.Done,
                ),
                visualTransformation = if (showPassword) {
                    VisualTransformation.None
                } else {
                    PasswordVisualTransformation()
                },
                trailingIcon = {
                    IconButton(onClick = { showPassword = !showPassword }) {
                        Icon(
                            imageVector = if (showPassword) Icons.Outlined.VisibilityOff else Icons.Outlined.Visibility,
                            contentDescription = null,
                            tint = p.textMuted,
                        )
                    }
                },
            )
            passwordError?.let {
                Spacer(Modifier.height(4.dp))
                Text(authErrorText(it), color = p.danger, fontSize = 12.sp)
            }
            if (!registering) {
                Row(Modifier.fillMaxWidth().padding(top = 6.dp), horizontalArrangement = Arrangement.End) {
                    Text(
                        text = stringResource(R.string.forgot_password_action),
                        color = p.accent,
                        fontSize = 12.sp,
                        fontWeight = FontWeight.Medium,
                        modifier = Modifier
                            .clickable(enabled = !uiState.busy) { onForgotPassword(email.trim()) }
                            .padding(vertical = 4.dp),
                    )
                }
            }
            if (registering) {
                Spacer(Modifier.height(6.dp))
                Text(
                    text = stringResource(R.string.helper_password),
                    color = p.textMuted,
                    fontSize = 12.sp,
                )
                Spacer(Modifier.height(10.dp))
                DesignField(
                    value = confirm,
                    onChange = {
                        confirm = it
                        confirmError = null
                    },
                    placeholder = stringResource(R.string.label_confirm_password),
                    disabled = uiState.busy,
                    hasError = confirmError != null,
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Done),
                    visualTransformation = if (showPassword) {
                        VisualTransformation.None
                    } else {
                        PasswordVisualTransformation()
                    },
                )
                confirmError?.let {
                    Spacer(Modifier.height(4.dp))
                    Text(authErrorText(it), color = p.danger, fontSize = 12.sp)
                }
                if (uiState.registerCodeRequired) {
                    Spacer(Modifier.height(10.dp))
                    RegistrationCodeRow(
                        code = verifyCode,
                        onCodeChange = {
                            verifyCode = it
                            codeError = null
                        },
                        sending = uiState.registerCodeSending,
                        cooldownSec = uiState.registerCodeCooldownSec,
                        busy = uiState.busy,
                        errorText = codeError?.let { authErrorText(it) },
                        noticeText = uiState.registerCodeNotice,
                        onSendCode = { if (validateEmail()) onSendRegisterCode(email.trim()) },
                        placeholderOnly = true,
                    )
                }
            }
            Spacer(Modifier.height(16.dp))
            DesignButton(
                label = stringResource(if (registering) R.string.button_create_account else R.string.button_sign_in),
                disabled = uiState.busy,
                loading = uiState.busy,
                modifier = Modifier.fillMaxWidth().height(46.dp),
                onClick = ::submit,
            )
        }

        Spacer(Modifier.height(12.dp))
        DesignCard(
            modifier = Modifier.fillMaxWidth(),
            padding = 16.dp,
            onClick = onOpenAssist,
        ) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                    Text(
                        text = stringResource(R.string.guest_cta_title),
                        color = p.textPrimary,
                        fontSize = 15.sp,
                        fontWeight = FontWeight.SemiBold,
                    )
                    Text(
                        text = stringResource(R.string.guest_cta_body),
                        color = p.textSecondary,
                        fontSize = 12.sp,
                    )
                }
                Icon(
                    Icons.AutoMirrored.Outlined.ArrowForward,
                    contentDescription = null,
                    tint = p.accent,
                    modifier = Modifier.size(19.dp),
                )
            }
        }

        Spacer(Modifier.height(22.dp))
        Text(
            text = "DeskPeer v${BuildConfig.VERSION_NAME} · Minimal",
            color = p.textMuted,
            fontSize = 12.sp,
            textAlign = TextAlign.Center,
            modifier = Modifier.fillMaxWidth(),
        )
        Spacer(Modifier.height(26.dp))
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

private fun minimalServerHost(value: String): String {
    val trimmed = value.trim().trimEnd('/')
    return trimmed.substringAfter("://", trimmed).substringBefore('/').ifBlank { trimmed }
}
