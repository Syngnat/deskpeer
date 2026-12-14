package top.syngnat.deskpeer.ui.components

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant
import top.syngnat.deskpeer.ui.design.components.Field as DesignField
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette

@Composable
fun RegistrationCodeRow(
    code: String,
    onCodeChange: (String) -> Unit,
    sending: Boolean,
    cooldownSec: Int,
    busy: Boolean,
    errorText: String?,
    noticeText: String?,
    onSendCode: () -> Unit,
    placeholderOnly: Boolean = false,
) {
    val p = LocalDeskPeerPalette.current
    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalAlignment = Alignment.Top,
        ) {
            DesignField(
                value = code,
                onChange = { next -> onCodeChange(next.filter(Char::isDigit).take(6)) },
                label = if (placeholderOnly) null else stringResource(R.string.reset_password_code_label),
                placeholder = if (placeholderOnly) {
                    stringResource(R.string.reset_password_code_label)
                } else {
                    stringResource(R.string.reset_password_code_placeholder)
                },
                disabled = busy,
                hasError = errorText != null,
                error = errorText,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number, imeAction = ImeAction.Done),
                modifier = Modifier.weight(1.25f),
            )
            val sendLabel = when {
                sending -> stringResource(R.string.reset_password_sending_code)
                cooldownSec > 0 -> stringResource(R.string.reset_password_resend_in, cooldownSec)
                else -> stringResource(R.string.reset_password_send_code)
            }
            DesignButton(
                label = sendLabel,
                variant = DesignButtonVariant.Secondary,
                disabled = busy || sending || cooldownSec > 0,
                loading = sending,
                onClick = onSendCode,
                modifier = Modifier.weight(0.95f),
            )
        }
        noticeText?.let { notice ->
            Text(
                text = notice,
                color = p.success,
                style = MaterialTheme.typography.bodySmall,
            )
        }
    }
}
