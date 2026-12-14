package top.syngnat.deskpeer.ui.components

import android.util.Patterns
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.LockReset
import androidx.compose.material.icons.outlined.Password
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
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant
import top.syngnat.deskpeer.ui.design.components.Field as DesignField
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ForgotPasswordSheet(
    initialEmail: String,
    sendingCode: Boolean,
    submitting: Boolean,
    cooldownSec: Int,
    error: String?,
    notice: String?,
    onSendCode: (String) -> Unit,
    onConfirmReset: (email: String, code: String, newPassword: String) -> Unit,
    onDismiss: () -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    var email by rememberSaveable(initialEmail) { mutableStateOf(initialEmail) }
    var code by rememberSaveable { mutableStateOf("") }
    var newPassword by rememberSaveable { mutableStateOf("") }
    var confirmPassword by rememberSaveable { mutableStateOf("") }
    var showPassword by rememberSaveable { mutableStateOf(false) }
    var emailErr by remember { mutableStateOf<Int?>(null) }
    var codeErr by remember { mutableStateOf<Int?>(null) }
    var passErr by remember { mutableStateOf<Int?>(null) }
    var confirmErr by remember { mutableStateOf<Int?>(null) }
    val busy = sendingCode || submitting

    fun validateEmail(): Boolean {
        val err = when {
            email.isBlank() -> R.string.error_email_required
            !Patterns.EMAIL_ADDRESS.matcher(email.trim()).matches() -> R.string.error_email_invalid
            else -> null
        }
        emailErr = err
        return err == null
    }

    fun validateSubmit(): Boolean {
        val emailOk = validateEmail()
        val cErr = if (code.length != 6) R.string.error_reset_code_length else null
        val pErr = when {
            newPassword.isEmpty() -> R.string.error_password_required
            newPassword.any { it.isWhitespace() } -> R.string.error_password_spaces
            newPassword.length < 6 -> R.string.error_password_short
            else -> null
        }
        val cfErr = if (confirmPassword != newPassword) R.string.error_password_mismatch else null
        codeErr = cErr
        passErr = pErr
        confirmErr = cfErr
        return emailOk && cErr == null && pErr == null && cfErr == null
    }

    ModalBottomSheet(
        onDismissRequest = { if (!busy) onDismiss() },
        sheetState = sheetState,
        containerColor = p.surface,
        contentColor = p.textPrimary,
        dragHandle = { SheetDragHandle(p.border) },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .verticalScroll(rememberScrollState())
                .imePadding()
                .padding(horizontal = 22.dp)
                .padding(bottom = 28.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            SheetHeader(
                icon = Icons.Outlined.LockReset,
                title = stringResource(R.string.reset_password_title),
                subtitle = stringResource(R.string.reset_password_subtitle),
            )
            notice?.let { FeedbackBanner(text = it, fg = p.success, bg = p.successSoft, border = p.success) }
            error?.let { FeedbackBanner(text = it, fg = p.danger, bg = p.dangerSoft, border = p.danger) }

            DesignField(
                value = email,
                onChange = { email = it; emailErr = null },
                label = stringResource(R.string.label_email),
                disabled = busy,
                hasError = emailErr != null,
                error = emailErr?.let { stringResource(it) },
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Email, imeAction = ImeAction.Next),
            )

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.Top,
            ) {
                DesignField(
                    value = code,
                    onChange = { next ->
                        code = next.filter(Char::isDigit).take(6)
                        codeErr = null
                    },
                    label = stringResource(R.string.reset_password_code_label),
                    placeholder = stringResource(R.string.reset_password_code_placeholder),
                    disabled = submitting,
                    hasError = codeErr != null,
                    error = codeErr?.let { stringResource(it) },
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number, imeAction = ImeAction.Next),
                    modifier = Modifier.weight(1.25f),
                )
                val sendLabel = when {
                    sendingCode -> stringResource(R.string.reset_password_sending_code)
                    cooldownSec > 0 -> stringResource(R.string.reset_password_resend_in, cooldownSec)
                    else -> stringResource(R.string.reset_password_send_code)
                }
                DesignButton(
                    label = sendLabel,
                    variant = DesignButtonVariant.Secondary,
                    disabled = busy || cooldownSec > 0,
                    loading = sendingCode,
                    onClick = { if (validateEmail()) onSendCode(email.trim()) },
                    modifier = Modifier.weight(0.95f),
                )
            }

            DesignField(
                value = newPassword,
                onChange = { newPassword = it; passErr = null },
                label = stringResource(R.string.reset_password_new_label),
                disabled = submitting,
                hasError = passErr != null,
                error = passErr?.let { stringResource(it) },
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Next),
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
            )
            Text(
                text = stringResource(R.string.helper_password),
                color = p.textMuted,
                style = MaterialTheme.typography.bodySmall,
            )
            DesignField(
                value = confirmPassword,
                onChange = { confirmPassword = it; confirmErr = null },
                label = stringResource(R.string.reset_password_confirm_label),
                disabled = submitting,
                hasError = confirmErr != null,
                error = confirmErr?.let { stringResource(it) },
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Done),
                visualTransformation = if (showPassword) VisualTransformation.None else PasswordVisualTransformation(),
            )

            Spacer(Modifier.height(4.dp))
            DesignButton(
                label = stringResource(R.string.reset_password_submit),
                disabled = busy,
                loading = submitting,
                onClick = {
                    if (validateSubmit()) {
                        onConfirmReset(email.trim(), code, newPassword)
                    }
                },
            )
            DesignButton(
                label = stringResource(R.string.action_cancel),
                variant = DesignButtonVariant.Secondary,
                disabled = busy,
                onClick = onDismiss,
            )
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ChangePasswordSheet(
    busy: Boolean,
    error: String?,
    onSubmit: (currentPassword: String, newPassword: String) -> Unit,
    onDismiss: () -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    var currentPassword by rememberSaveable { mutableStateOf("") }
    var newPassword by rememberSaveable { mutableStateOf("") }
    var confirmPassword by rememberSaveable { mutableStateOf("") }
    var showPassword by rememberSaveable { mutableStateOf(false) }
    var currentErr by remember { mutableStateOf<Int?>(null) }
    var newErr by remember { mutableStateOf<Int?>(null) }
    var confirmErr by remember { mutableStateOf<Int?>(null) }

    fun validate(): Boolean {
        val curE = if (currentPassword.isEmpty()) R.string.error_current_password_required else null
        val newE = when {
            newPassword.isEmpty() -> R.string.error_password_required
            newPassword.any { it.isWhitespace() } -> R.string.error_password_spaces
            newPassword.length < 6 -> R.string.error_password_short
            newPassword == currentPassword -> R.string.error_same_password
            else -> null
        }
        val cfE = if (confirmPassword != newPassword) R.string.error_password_mismatch else null
        currentErr = curE
        newErr = newE
        confirmErr = cfE
        return curE == null && newE == null && cfE == null
    }

    ModalBottomSheet(
        onDismissRequest = { if (!busy) onDismiss() },
        sheetState = sheetState,
        containerColor = p.surface,
        contentColor = p.textPrimary,
        dragHandle = { SheetDragHandle(p.border) },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .verticalScroll(rememberScrollState())
                .imePadding()
                .padding(horizontal = 22.dp)
                .padding(bottom = 28.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            SheetHeader(
                icon = Icons.Outlined.Password,
                title = stringResource(R.string.change_password_title),
                subtitle = stringResource(R.string.change_password_subtitle),
            )
            error?.let { FeedbackBanner(text = it, fg = p.danger, bg = p.dangerSoft, border = p.danger) }

            DesignField(
                value = currentPassword,
                onChange = { currentPassword = it; currentErr = null },
                label = stringResource(R.string.change_password_current_label),
                disabled = busy,
                hasError = currentErr != null,
                error = currentErr?.let { stringResource(it) },
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Next),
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
            )
            DesignField(
                value = newPassword,
                onChange = { newPassword = it; newErr = null },
                label = stringResource(R.string.reset_password_new_label),
                disabled = busy,
                hasError = newErr != null,
                error = newErr?.let { stringResource(it) },
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Next),
                visualTransformation = if (showPassword) VisualTransformation.None else PasswordVisualTransformation(),
            )
            Text(
                text = stringResource(R.string.helper_password),
                color = p.textMuted,
                style = MaterialTheme.typography.bodySmall,
            )
            DesignField(
                value = confirmPassword,
                onChange = { confirmPassword = it; confirmErr = null },
                label = stringResource(R.string.reset_password_confirm_label),
                disabled = busy,
                hasError = confirmErr != null,
                error = confirmErr?.let { stringResource(it) },
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Done),
                visualTransformation = if (showPassword) VisualTransformation.None else PasswordVisualTransformation(),
            )

            Spacer(Modifier.height(4.dp))
            DesignButton(
                label = stringResource(R.string.change_password_submit),
                disabled = busy,
                loading = busy,
                onClick = {
                    if (validate()) {
                        onSubmit(currentPassword, newPassword)
                    }
                },
            )
            DesignButton(
                label = stringResource(R.string.action_cancel),
                variant = DesignButtonVariant.Secondary,
                disabled = busy,
                onClick = onDismiss,
            )
        }
    }
}

@Composable
private fun SheetDragHandle(borderColor: Color) {
    Box(
        Modifier
            .padding(top = 10.dp, bottom = 8.dp)
            .size(width = 40.dp, height = 4.dp)
            .clip(CircleShape)
            .background(borderColor),
    )
}

@Composable
private fun SheetHeader(
    icon: androidx.compose.ui.graphics.vector.ImageVector,
    title: String,
    subtitle: String,
) {
    val p = LocalDeskPeerPalette.current
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Box(
            Modifier.size(40.dp).clip(RoundedCornerShape(13.dp)).background(p.accentSoft),
            contentAlignment = Alignment.Center,
        ) {
            Icon(icon, contentDescription = null, tint = p.accent, modifier = Modifier.size(21.dp))
        }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(title, color = p.textPrimary, style = MaterialTheme.typography.headlineSmall, fontWeight = FontWeight.Bold)
            Text(subtitle, color = p.textSecondary, style = MaterialTheme.typography.bodySmall)
        }
    }
}

@Composable
private fun FeedbackBanner(text: String, fg: Color, bg: Color, border: Color) {
    Box(
        Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(12.dp))
            .background(bg)
            .border(1.dp, border.copy(alpha = 0.35f), RoundedCornerShape(12.dp))
            .padding(horizontal = 12.dp, vertical = 10.dp),
    ) {
        Text(text = text, color = fg, style = MaterialTheme.typography.bodySmall, fontWeight = FontWeight.Medium)
    }
}
