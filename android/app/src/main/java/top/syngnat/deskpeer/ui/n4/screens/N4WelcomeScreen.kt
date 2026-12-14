package top.syngnat.deskpeer.ui.n4.screens

import android.util.Patterns
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateContentSize
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowForward
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material.icons.outlined.VisibilityOff
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.AppUiState
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.net.ApiClient
import top.syngnat.deskpeer.ui.components.RegistrationCodeRow
import top.syngnat.deskpeer.ui.design.components.Card as DesignCard
import top.syngnat.deskpeer.ui.design.components.CardVariant as DesignCardVariant
import top.syngnat.deskpeer.ui.design.components.ScreenBackground as DesignScreenBackground
import top.syngnat.deskpeer.ui.n4.kit.N4BrandMark
import top.syngnat.deskpeer.ui.design.components.Field as DesignField
import top.syngnat.deskpeer.ui.n4.motion.N4Motion
import top.syngnat.deskpeer.ui.n4.motion.rememberN4ReducedMotion
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill
import top.syngnat.deskpeer.ui.design.components.Segmented as DesignSegmented
import top.syngnat.deskpeer.ui.design.components.SegmentItem

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun N4WelcomeScreen(
    uiState: AppUiState,
    onLogin: (String, String) -> Unit,
    onRegister: (String, String, String) -> Unit,
    onGuest: () -> Unit,
    onSaveServer: (String) -> Unit,
    onPingServer: () -> Unit,
    onForgotPassword: (String) -> Unit = {},
    onSendRegisterCode: (String) -> Unit = {},
    applyBottomInsets: Boolean = false,
) {
    val n4 = LocalN4Palette.current
    val reduced = rememberN4ReducedMotion()
    var modeIndex by rememberSaveable { mutableIntStateOf(0) } // 0=Login, 1=Register (top-anchored per L-022)
    var email by rememberSaveable { mutableStateOf("") }
    var password by rememberSaveable { mutableStateOf("") }
    var confirm by rememberSaveable { mutableStateOf("") }
    var verifyCode by rememberSaveable { mutableStateOf("") }
    var showPassword by rememberSaveable { mutableStateOf(false) }
    var emailErr by remember { mutableStateOf<Int?>(null) }
    var passErr by remember { mutableStateOf<Int?>(null) }
    var confirmErr by remember { mutableStateOf<Int?>(null) }
    var codeErr by remember { mutableStateOf<Int?>(null) }
    var showServerSheet by rememberSaveable { mutableStateOf(false) }

    fun validateEmail(): Boolean {
        val eErr = when {
            email.isBlank() -> R.string.error_email_required
            !Patterns.EMAIL_ADDRESS.matcher(email.trim()).matches() -> R.string.error_email_invalid
            else -> null
        }
        emailErr = eErr
        return eErr == null
    }

    fun validate(): Boolean {
        val emailOk = validateEmail()
        val pErr = when {
            password.isEmpty() -> R.string.error_password_required
            modeIndex == 1 && password.any { it.isWhitespace() } -> R.string.error_password_spaces
            modeIndex == 1 && password.length < 6 -> R.string.error_password_short
            else -> null
        }
        val cErr = if (modeIndex == 1 && confirm != password) R.string.error_password_mismatch else null
        val vErr = if (modeIndex == 1 && uiState.registerCodeRequired && verifyCode.length != 6) R.string.error_reset_code_length else null
        passErr = pErr
        confirmErr = cErr
        codeErr = vErr
        return emailOk && pErr == null && cErr == null && vErr == null
    }

    DesignScreenBackground(applyBottomInsets = applyBottomInsets) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .weight(1f)
                .verticalScroll(rememberScrollState())
                .imePadding()
                .padding(horizontal = N4TokensGen.SpaceS5, vertical = N4TokensGen.SpaceS4),
            verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS4),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS3),
                ) {
                    N4BrandMark(38.dp)
                    Column {
                        Text(
                            text = stringResource(R.string.app_name),
                            color = n4.textPrimary,
                            fontSize = N4TokensGen.TextLg,
                            fontWeight = FontWeight.Bold,
                        )
                        Text(
                            text = stringResource(R.string.welcome_eyebrow),
                            color = n4.textMuted,
                            fontSize = N4TokensGen.TextXs,
                        )
                    }
                }
                val rttText = uiState.signalRttMs?.let {
                    ApiClient.formatRttBadge(it, uiState.signalEdgePop)
                } ?: stringResource(R.string.signal_offline)
                DesignStatusPill(
                    text = rttText,
                    foregroundColor = if (uiState.signalRttMs != null) n4.success else n4.textMuted,
                    backgroundColor = if (uiState.signalRttMs != null) n4.successSoft else n4.grooveStart,
                    modifier = Modifier.clickable { showServerSheet = true },
                    dotColor = if (uiState.signalRttMs != null) n4.successIndicator else n4.textMuted,
                )
            }

            // Top-anchored auth card (L-022: switching Login/Register expands smoothly downward without clipping outer shadow)
            DesignCard(
                variant = DesignCardVariant.Hero,
                padding = N4TokensGen.SpaceS5,
                gap = 0.dp,
                contentModifier = Modifier.animateContentSize(N4Motion.softSpring(reduced)),
            ) {
                Text(
                    text = stringResource(R.string.welcome_title),
                    color = n4.textPrimary,
                    fontSize = N4TokensGen.TextXl,
                    fontWeight = FontWeight.Bold,
                )
                Spacer(Modifier.height(N4TokensGen.SpaceS1))
                Text(
                    text = stringResource(R.string.welcome_subtitle),
                    color = n4.textSecondary,
                    fontSize = N4TokensGen.TextSm,
                )
                Spacer(Modifier.height(N4TokensGen.SpaceS4))

                DesignSegmented(
                    items = listOf(SegmentItem(label = stringResource(R.string.login_tab)), SegmentItem(label = stringResource(R.string.register_tab))),
                    selectedIndex = modeIndex,
                    onSelect = {
                        modeIndex = it; emailErr = null; passErr = null; confirmErr = null; codeErr = null
                    },
                )
                Spacer(Modifier.height(N4TokensGen.SpaceS4))

                DesignField(
                    value = email,
                    onChange = { email = it; emailErr = null },
                    label = stringResource(R.string.label_email),
                    hasError = emailErr != null,
                    disabled = uiState.busy,
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Email, imeAction = ImeAction.Next),
                    modifier = Modifier.testTag("auth_email"),
                )
                emailErr?.let { err ->
                    Spacer(Modifier.height(4.dp))
                    Text(stringResource(err), color = n4.danger, fontSize = N4TokensGen.TextXs)
                }
                Spacer(Modifier.height(N4TokensGen.SpaceS3))

                DesignField(
                    value = password,
                    onChange = { password = it; passErr = null },
                    label = stringResource(R.string.label_password),
                    hasError = passErr != null,
                    disabled = uiState.busy,
                    visualTransformation = if (showPassword) VisualTransformation.None else PasswordVisualTransformation(),
                    keyboardOptions = KeyboardOptions(
                        keyboardType = KeyboardType.Password,
                        imeAction = if (modeIndex == 0) ImeAction.Done else ImeAction.Next,
                    ),
                    trailingIcon = {
                        IconButton(onClick = { showPassword = !showPassword }) {
                            Icon(
                                if (showPassword) Icons.Outlined.VisibilityOff else Icons.Outlined.Visibility,
                                contentDescription = null,
                                tint = n4.textMuted,
                            )
                        }
                    },
                    modifier = Modifier.testTag("auth_password"),
                )
                passErr?.let { err ->
                    Spacer(Modifier.height(4.dp))
                    Text(stringResource(err), color = n4.danger, fontSize = N4TokensGen.TextXs)
                }
                if (modeIndex == 0) {
                    Row(Modifier.fillMaxWidth().padding(top = N4TokensGen.SpaceS1), horizontalArrangement = Arrangement.End) {
                        Text(
                            text = stringResource(R.string.forgot_password_action),
                            color = n4.focusRing,
                            fontSize = N4TokensGen.TextXs,
                            fontWeight = FontWeight.Medium,
                            modifier = Modifier.clickable(enabled = !uiState.busy) { onForgotPassword(email.trim()) }.padding(vertical = 4.dp),
                        )
                    }
                }

                AnimatedVisibility(
                    visible = modeIndex == 1,
                    enter = expandVertically(N4Motion.softSpring(reduced)) + fadeIn(N4Motion.feedbackTween(reduced)),
                    exit = shrinkVertically(N4Motion.softSpring(reduced)) + fadeOut(N4Motion.feedbackTween(reduced)),
                ) {
                    Column {
                        Spacer(Modifier.height(N4TokensGen.SpaceS3))
                        DesignField(
                            value = confirm,
                            onChange = { confirm = it; confirmErr = null },
                            label = stringResource(R.string.label_confirm_password),
                            hasError = confirmErr != null,
                            disabled = uiState.busy,
                            visualTransformation = if (showPassword) VisualTransformation.None else PasswordVisualTransformation(),
                            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Done),
                        )
                        confirmErr?.let { err ->
                            Spacer(Modifier.height(4.dp))
                            Text(stringResource(err), color = n4.danger, fontSize = N4TokensGen.TextXs)
                        }
                        if (uiState.registerCodeRequired) {
                            Spacer(Modifier.height(N4TokensGen.SpaceS3))
                            RegistrationCodeRow(
                                code = verifyCode, onCodeChange = { verifyCode = it; codeErr = null },
                                sending = uiState.registerCodeSending, cooldownSec = uiState.registerCodeCooldownSec,
                                busy = uiState.busy, errorText = codeErr?.let { stringResource(it) },
                                noticeText = uiState.registerCodeNotice,
                                onSendCode = { if (validateEmail()) onSendRegisterCode(email.trim()) },
                            )
                        }
                    }
                }

                Spacer(Modifier.height(N4TokensGen.SpaceS4))
                DesignButton(
                    label = stringResource(if (modeIndex == 0) R.string.button_sign_in else R.string.button_create_account),
                    onClick = {
                        if (validate()) {
                            if (modeIndex == 0) onLogin(email.trim(), password)
                            else onRegister(email.trim(), password, if (uiState.registerCodeRequired) verifyCode else "")
                        }
                    },
                    loading = uiState.busy,
                    icon = Icons.AutoMirrored.Outlined.ArrowForward,
                    variant = DesignButtonVariant.Primary,
                )
            }

            DesignCard(padding = N4TokensGen.SpaceS4, gap = 0.dp) {
                Text(
                    text = stringResource(R.string.guest_cta_title),
                    color = n4.textPrimary,
                    fontSize = N4TokensGen.TextMd,
                    fontWeight = FontWeight.SemiBold,
                )
                Spacer(Modifier.height(4.dp))
                Text(
                    text = stringResource(R.string.guest_cta_body),
                    color = n4.textSecondary,
                    fontSize = N4TokensGen.TextSm,
                )
                Spacer(Modifier.height(N4TokensGen.SpaceS3))
                DesignButton(
                    label = stringResource(R.string.button_use_remote_code),
                    onClick = onGuest,
                    icon = Icons.AutoMirrored.Outlined.ArrowForward,
                    variant = DesignButtonVariant.Secondary,
                )
            }

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clickable { showServerSheet = true }
                    .padding(vertical = N4TokensGen.SpaceS1),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.Center,
            ) {
                Icon(Icons.Outlined.Dns, contentDescription = null, tint = n4.textMuted, modifier = Modifier.size(16.dp))
                Spacer(Modifier.size(6.dp))
                val serverDisplay = if (ApiClient.isDefaultServerUrl(uiState.serverUrl)) {
                    stringResource(R.string.default_server_label)
                } else {
                    uiState.serverUrl.removePrefix("https://").removePrefix("http://")
                }
                Text(
                    text = serverDisplay,
                    color = n4.textMuted,
                    fontSize = N4TokensGen.TextXs,
                )
            }
        }
    }

    if (showServerSheet) {
        var serverInput by rememberSaveable(uiState.serverUrl) { mutableStateOf(ApiClient.editableServerUrl(uiState.serverUrl)) }
        ModalBottomSheet(
            onDismissRequest = { showServerSheet = false },
            sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
            containerColor = n4.heroStart,
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = N4TokensGen.SpaceS5, vertical = N4TokensGen.SpaceS3),
                verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS3),
            ) {
                Text(
                    text = stringResource(R.string.server_sheet_title),
                    color = n4.textPrimary,
                    fontSize = N4TokensGen.TextLg,
                    fontWeight = FontWeight.Bold,
                )
                Text(
                    text = stringResource(R.string.server_sheet_body),
                    color = n4.textSecondary,
                    fontSize = N4TokensGen.TextSm,
                )
                DesignField(
                    value = serverInput,
                    onChange = { serverInput = it },
                    label = stringResource(R.string.label_server_url),
                    placeholder = stringResource(R.string.default_server_label),
                )
                Row(horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2)) {
                    DesignButton(
                        label = stringResource(R.string.settings_ping_test),
                        onClick = onPingServer,
                        modifier = Modifier.weight(1f),
                        variant = DesignButtonVariant.Secondary,
                    )
                    DesignButton(
                        label = stringResource(R.string.server_sheet_save),
                        onClick = {
                            onSaveServer(serverInput)
                            showServerSheet = false
                        },
                        modifier = Modifier.weight(1.4f),
                        variant = DesignButtonVariant.Primary,
                    )
                }
                Spacer(Modifier.height(N4TokensGen.SpaceS4))
            }
        }
    }
}
