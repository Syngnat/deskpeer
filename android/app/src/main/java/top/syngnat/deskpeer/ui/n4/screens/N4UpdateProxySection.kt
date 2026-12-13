package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material.icons.outlined.VisibilityOff
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.update.UpdateProxyConfig
import top.syngnat.deskpeer.core.update.UpdateSourceMode
import top.syngnat.deskpeer.core.update.UpdateSourceProbeSummary
import top.syngnat.deskpeer.ui.design.components.Card as DesignCard
import top.syngnat.deskpeer.ui.design.components.Field as DesignField
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant
import top.syngnat.deskpeer.ui.design.components.SectionLabel as DesignSectionLabel
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill
import top.syngnat.deskpeer.ui.design.components.Segmented as DesignSegmented
import top.syngnat.deskpeer.ui.design.components.SegmentItem

@Composable
internal fun N4UpdateProxySection(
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
    val n4 = LocalN4Palette.current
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

    DesignCard(padding = N4TokensGen.SpaceS4, gap = 0.dp) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
        ) {
            DesignSectionLabel(
                text = stringResource(R.string.update_proxy_title),
                modifier = Modifier.weight(1f),
            )
            val badgeText = when (savedConfig.mode) {
                UpdateProxyConfig.MODE_DIRECT -> stringResource(R.string.update_proxy_mode_direct)
                UpdateProxyConfig.MODE_MANUAL -> savedConfig.displaySummary()
                else -> stringResource(R.string.update_proxy_mode_system)
            }
            DesignStatusPill(
                text = badgeText,
                foregroundColor = if (savedConfig.mode == UpdateProxyConfig.MODE_MANUAL) n4.focusRing else n4.textMuted,
                backgroundColor = n4.grooveStart,
                dot = false,
            )
        }
        Text(
            text = stringResource(R.string.update_proxy_subtitle),
            color = n4.textMuted,
            fontSize = N4TokensGen.TextXs,
        )
        Spacer(Modifier.height(N4TokensGen.SpaceS3))

        N4UpdateSourceBlock(
            selectedMode = sourceMode,
            probing = sourceProbing,
            probe = sourceProbe,
            mirrorConfigured = mirrorConfigured,
            onSelectMode = onSelectSourceMode,
            onProbe = onProbeSources,
        )
        Spacer(Modifier.height(N4TokensGen.SpaceS3))

        val modeKeys = listOf(
            UpdateProxyConfig.MODE_SYSTEM,
            UpdateProxyConfig.MODE_DIRECT,
            UpdateProxyConfig.MODE_MANUAL,
        )
        DesignSegmented(
            items = listOf(
                SegmentItem(label = stringResource(R.string.update_proxy_mode_system)),
                SegmentItem(label = stringResource(R.string.update_proxy_mode_direct)),
                SegmentItem(label = stringResource(R.string.update_proxy_mode_manual)),
            ),
            selectedIndex = modeKeys.indexOf(mode).coerceAtLeast(0),
            onSelect = { idx ->
                mode = modeKeys[idx]
                if (mode != UpdateProxyConfig.MODE_MANUAL) {
                    onSave(draft())
                }
            },
        )
        Spacer(Modifier.height(N4TokensGen.SpaceS2))
        val hintRes = when (mode) {
            UpdateProxyConfig.MODE_DIRECT -> R.string.update_proxy_hint_direct
            UpdateProxyConfig.MODE_MANUAL -> R.string.update_proxy_hint_manual
            else -> R.string.update_proxy_hint_system
        }
        Text(
            text = stringResource(hintRes),
            color = n4.textSecondary,
            fontSize = N4TokensGen.TextXs,
        )

        if (mode == UpdateProxyConfig.MODE_MANUAL) {
            Spacer(Modifier.height(N4TokensGen.SpaceS3))
            val schemeKeys = listOf(UpdateProxyConfig.SCHEME_HTTP, UpdateProxyConfig.SCHEME_SOCKS5)
            DesignSegmented(
                items = listOf(
                    SegmentItem(label = stringResource(R.string.update_proxy_protocol_http)),
                    SegmentItem(label = stringResource(R.string.update_proxy_protocol_socks5)),
                ),
                selectedIndex = schemeKeys.indexOf(scheme).coerceAtLeast(0),
                onSelect = { idx -> scheme = schemeKeys[idx] },
            )
            Spacer(Modifier.height(N4TokensGen.SpaceS2))
            DesignField(
                value = address,
                onChange = { address = it },
                label = stringResource(R.string.update_proxy_address_label),
                placeholder = stringResource(R.string.update_proxy_address_placeholder),
                hasError = !error.isNullOrBlank(),
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
            )
            Spacer(Modifier.height(N4TokensGen.SpaceS2))
            DesignField(
                value = username,
                onChange = { username = it },
                label = stringResource(R.string.update_proxy_username_label),
            )
            Spacer(Modifier.height(N4TokensGen.SpaceS2))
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
                            tint = n4.textMuted,
                        )
                    }
                },
            )
        }

        if (!error.isNullOrBlank()) {
            Spacer(Modifier.height(N4TokensGen.SpaceS2))
            Text(text = error, color = n4.danger, fontSize = N4TokensGen.TextXs, fontWeight = FontWeight.Medium)
        } else if (!notice.isNullOrBlank()) {
            Spacer(Modifier.height(N4TokensGen.SpaceS2))
            Text(text = notice, color = n4.success, fontSize = N4TokensGen.TextXs, fontWeight = FontWeight.Medium)
        }

        Spacer(Modifier.height(N4TokensGen.SpaceS3))
        Row(horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2)) {
            DesignButton(
                label = stringResource(if (testing) R.string.update_proxy_testing else R.string.update_proxy_test),
                onClick = { onTest(draft()) },
                modifier = Modifier.weight(1f),
                disabled = testing,
                variant = DesignButtonVariant.Secondary,
            )
            if (mode == UpdateProxyConfig.MODE_MANUAL) {
                DesignButton(
                    label = stringResource(R.string.update_proxy_save),
                    onClick = { onSave(draft()) },
                    modifier = Modifier.weight(1f),
                    disabled = testing,
                    variant = DesignButtonVariant.Primary,
                )
            }
            if (mode != UpdateProxyConfig.MODE_SYSTEM || savedConfig.mode != UpdateProxyConfig.MODE_SYSTEM || address.isNotBlank()) {
                DesignButton(
                    label = stringResource(R.string.update_proxy_reset),
                    onClick = onReset,
                    modifier = Modifier.weight(0.8f),
                    disabled = testing,
                    variant = DesignButtonVariant.Secondary,
                )
            }
        }
    }
}
