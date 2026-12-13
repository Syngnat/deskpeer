package top.syngnat.deskpeer.ui.components

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material.icons.outlined.VisibilityOff
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.update.UpdateProxyConfig
import top.syngnat.deskpeer.core.update.UpdateSourceMode
import top.syngnat.deskpeer.core.update.UpdateSourceProbeSummary
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.Card as DesignCard
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant
import top.syngnat.deskpeer.ui.design.components.Field as DesignField
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill

@Composable
fun UpdateProxyCard(
    savedConfig: UpdateProxyConfig,
    testing: Boolean,
    error: String?,
    notice: String?,
    sourceMode: UpdateSourceMode = UpdateSourceMode.AUTO,
    sourceProbing: Boolean = false,
    sourceProbe: UpdateSourceProbeSummary? = null,
    mirrorConfigured: Boolean = false,
    onSelectSourceMode: (UpdateSourceMode) -> Unit = {},
    onProbeSources: (Boolean) -> Unit = {},
    onSave: (UpdateProxyConfig) -> Unit,
    onTest: (UpdateProxyConfig) -> Unit,
    onReset: () -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    var mode by rememberSaveable(savedConfig.mode) { mutableStateOf(savedConfig.mode) }
    var scheme by rememberSaveable(savedConfig.scheme) { mutableStateOf(savedConfig.scheme) }
    var address by rememberSaveable(savedConfig.address) { mutableStateOf(savedConfig.address) }
    var username by rememberSaveable(savedConfig.username) { mutableStateOf(savedConfig.username) }
    var password by rememberSaveable(savedConfig.password) { mutableStateOf(savedConfig.password) }
    var showPassword by rememberSaveable { mutableStateOf(false) }

    fun draft() = UpdateProxyConfig(
        mode = mode,
        scheme = scheme,
        address = address,
        username = username,
        password = password,
    )

    DesignCard(padding = 16.dp) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) {
                Text(stringResource(R.string.update_proxy_title), color = p.textPrimary, style = MaterialTheme.typography.titleMedium)
                Spacer(Modifier.height(3.dp))
                Text(stringResource(R.string.update_proxy_subtitle), color = p.textMuted, style = MaterialTheme.typography.bodySmall)
            }
            Spacer(Modifier.size(8.dp))
            val badgeText = when (savedConfig.mode) {
                UpdateProxyConfig.MODE_DIRECT -> stringResource(R.string.update_proxy_mode_direct)
                UpdateProxyConfig.MODE_MANUAL -> savedConfig.displaySummary()
                else -> stringResource(R.string.update_proxy_mode_system)
            }
            DesignStatusPill(
                text = badgeText,
                tint = if (savedConfig.mode == UpdateProxyConfig.MODE_MANUAL) p.accent else p.textMuted,
            )
        }

        Spacer(Modifier.height(12.dp))
        UpdateSourceBlock(
            selectedMode = sourceMode,
            probing = sourceProbing,
            probe = sourceProbe,
            mirrorConfigured = mirrorConfigured,
            onSelectMode = onSelectSourceMode,
            onProbe = onProbeSources,
        )
        Spacer(Modifier.height(12.dp))
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            ProxyModeChip(
                label = stringResource(R.string.update_proxy_mode_system),
                selected = mode == UpdateProxyConfig.MODE_SYSTEM,
                modifier = Modifier.weight(1f),
            ) {
                mode = UpdateProxyConfig.MODE_SYSTEM
                onSave(draft())
            }
            ProxyModeChip(
                label = stringResource(R.string.update_proxy_mode_direct),
                selected = mode == UpdateProxyConfig.MODE_DIRECT,
                modifier = Modifier.weight(1f),
            ) {
                mode = UpdateProxyConfig.MODE_DIRECT
                onSave(draft())
            }
            ProxyModeChip(
                label = stringResource(R.string.update_proxy_mode_manual),
                selected = mode == UpdateProxyConfig.MODE_MANUAL,
                modifier = Modifier.weight(1f),
            ) {
                mode = UpdateProxyConfig.MODE_MANUAL
            }
        }

        Spacer(Modifier.height(8.dp))
        val hintRes = when (mode) {
            UpdateProxyConfig.MODE_DIRECT -> R.string.update_proxy_hint_direct
            UpdateProxyConfig.MODE_MANUAL -> R.string.update_proxy_hint_manual
            else -> R.string.update_proxy_hint_system
        }
        Text(stringResource(hintRes), color = p.textMuted, style = MaterialTheme.typography.bodySmall)

        if (mode == UpdateProxyConfig.MODE_MANUAL) {
            Spacer(Modifier.height(12.dp))
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                ProxyModeChip(
                    label = stringResource(R.string.update_proxy_protocol_http),
                    selected = scheme == UpdateProxyConfig.SCHEME_HTTP,
                    modifier = Modifier.weight(1f),
                ) { scheme = UpdateProxyConfig.SCHEME_HTTP }
                ProxyModeChip(
                    label = stringResource(R.string.update_proxy_protocol_socks5),
                    selected = scheme == UpdateProxyConfig.SCHEME_SOCKS5,
                    modifier = Modifier.weight(1f),
                ) { scheme = UpdateProxyConfig.SCHEME_SOCKS5 }
            }
            Spacer(Modifier.height(10.dp))
            DesignField(
                value = address,
                onChange = { address = it },
                label = stringResource(R.string.update_proxy_address_label),
                hasError = !error.isNullOrBlank(),
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
            )
            Spacer(Modifier.height(8.dp))
            DesignField(
                value = username,
                onChange = { username = it },
                label = stringResource(R.string.update_proxy_username_label),
            )
            Spacer(Modifier.height(8.dp))
            DesignField(
                value = password,
                onChange = { password = it },
                label = stringResource(R.string.update_proxy_password_label),
                visualTransformation = if (showPassword) VisualTransformation.None else PasswordVisualTransformation(),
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
        }

        if (!error.isNullOrBlank()) {
            Spacer(Modifier.height(8.dp))
            Text(error, color = p.danger, style = MaterialTheme.typography.bodySmall)
        } else if (!notice.isNullOrBlank()) {
            Spacer(Modifier.height(8.dp))
            Text(notice, color = p.success, style = MaterialTheme.typography.bodySmall)
        }

        Spacer(Modifier.height(12.dp))
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            DesignButton(variant = DesignButtonVariant.Secondary,
                label = stringResource(if (testing) R.string.update_proxy_testing else R.string.update_proxy_test),
                onClick = { onTest(draft()) },
                disabled = testing,
                modifier = Modifier.weight(1f),
            )
            if (mode == UpdateProxyConfig.MODE_MANUAL) {
                DesignButton(
                    label = stringResource(R.string.update_proxy_save),
                    onClick = { onSave(draft()) },
                    disabled = testing,
                    modifier = Modifier.weight(1f),
                )
            }
            if (mode != UpdateProxyConfig.MODE_SYSTEM || savedConfig.mode != UpdateProxyConfig.MODE_SYSTEM || address.isNotBlank()) {
                DesignButton(variant = DesignButtonVariant.Secondary,
                    label = stringResource(R.string.update_proxy_reset),
                    onClick = onReset,
                    disabled = testing,
                    modifier = Modifier.weight(0.85f),
                )
            }
        }
    }
}

@Composable
private fun ProxyModeChip(
    label: String,
    selected: Boolean,
    modifier: Modifier = Modifier,
    onClick: () -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    val shape = RoundedCornerShape(10.dp)
    Box(
        modifier = modifier
            .clip(shape)
            .background(if (selected) p.accent else p.surfaceAlt, shape)
            .border(1.dp, if (selected) p.accent else p.border, shape)
            .clickable(onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 8.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = label,
            color = if (selected) p.accentText else p.textSecondary,
            style = MaterialTheme.typography.labelMedium,
            fontWeight = FontWeight.SemiBold,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}
