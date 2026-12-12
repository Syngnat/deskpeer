package top.syngnat.deskpeer.ui.components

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
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.Hub
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material.icons.outlined.VisibilityOff
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.CustomIceConstants
import top.syngnat.deskpeer.core.model.CustomIceRequest
import top.syngnat.deskpeer.core.model.CustomIceResponse
import top.syngnat.deskpeer.core.session.CommitNodeResult
import top.syngnat.deskpeer.core.session.CustomTurnNodeDraft
import top.syngnat.deskpeer.core.session.CustomTurnNodeEditorState
import top.syngnat.deskpeer.core.session.PrepareCustomIceSubmitResult
import top.syngnat.deskpeer.core.session.commitCustomTurnNodeEditor
import top.syngnat.deskpeer.core.session.customTurnNodeDraftsFrom
import top.syngnat.deskpeer.core.session.formatBandwidthBadge
import top.syngnat.deskpeer.core.session.normalizeCustomIceMode
import top.syngnat.deskpeer.core.session.prepareCustomIceSubmit
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.Card as DesignCard
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant
import top.syngnat.deskpeer.ui.design.components.Field as DesignField
import top.syngnat.deskpeer.ui.design.components.SectionLabel as DesignSectionLabel
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill

@Composable
fun CustomIceCard(
    customIce: CustomIceResponse,
    saving: Boolean,
    error: String?,
    notice: String?,
    onSave: (CustomIceRequest) -> Unit,
    onReset: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val p = LocalDeskPeerPalette.current
    var mode by remember { mutableStateOf(normalizeCustomIceMode(customIce.mode)) }
    var stunText by remember { mutableStateOf(customIce.stunUrls.joinToString(", ")) }
    var draftNodes by remember { mutableStateOf(customTurnNodeDraftsFrom(customIce)) }
    var editor by remember { mutableStateOf(CustomTurnNodeEditorState()) }
    var localErrorRes by remember { mutableStateOf<Int?>(null) }

    LaunchedEffect(customIce) {
        mode = normalizeCustomIceMode(customIce.mode)
        stunText = customIce.stunUrls.joinToString(", ")
        draftNodes = customTurnNodeDraftsFrom(customIce)
        editor = CustomTurnNodeEditorState()
        localErrorRes = null
    }

    fun applyEditorCommit(): List<CustomTurnNodeDraft>? = when (val res = commitCustomTurnNodeEditor(draftNodes, editor)) {
        is CommitNodeResult.Success -> {
            draftNodes = res.nodes
            editor = CustomTurnNodeEditorState()
            localErrorRes = null
            res.nodes
        }
        CommitNodeResult.AddressRequired -> {
            localErrorRes = R.string.custom_ice_error_address_required
            null
        }
        CommitNodeResult.BandwidthInvalid -> {
            localErrorRes = R.string.custom_ice_error_bandwidth_invalid
            null
        }
    }

    val savedMode = normalizeCustomIceMode(customIce.mode)
    val savedModeLabel = when (savedMode) {
        CustomIceConstants.MODE_CUSTOM_ONLY -> stringResource(R.string.custom_ice_mode_custom_only)
        CustomIceConstants.MODE_MERGE -> stringResource(R.string.custom_ice_mode_merge)
        else -> stringResource(R.string.custom_ice_mode_off)
    }

    DesignCard(modifier = modifier.fillMaxWidth(), padding = 16.dp) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Icon(Icons.Outlined.Hub, contentDescription = null, tint = p.accent, modifier = Modifier.size(18.dp))
            Text(
                text = stringResource(R.string.custom_ice_title),
                color = p.textPrimary,
                style = MaterialTheme.typography.titleMedium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            DesignStatusPill(text = savedModeLabel, tint = if (savedMode == CustomIceConstants.MODE_OFF) p.textMuted else p.accent)
        }
        Spacer(Modifier.height(6.dp))
        Text(stringResource(R.string.custom_ice_subtitle), color = p.textMuted, style = MaterialTheme.typography.bodyMedium)
        Spacer(Modifier.height(12.dp))

        Row(Modifier.fillMaxWidth().height(IntrinsicSize.Min), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            LegacyOptionChip(stringResource(R.string.custom_ice_mode_off), mode == CustomIceConstants.MODE_OFF, !saving, Modifier.weight(1f).fillMaxHeight()) {
                mode = CustomIceConstants.MODE_OFF
                localErrorRes = null
            }
            LegacyOptionChip(stringResource(R.string.custom_ice_mode_custom_only), mode == CustomIceConstants.MODE_CUSTOM_ONLY, !saving, Modifier.weight(1f).fillMaxHeight()) {
                mode = CustomIceConstants.MODE_CUSTOM_ONLY
                localErrorRes = null
            }
            LegacyOptionChip(stringResource(R.string.custom_ice_mode_merge), mode == CustomIceConstants.MODE_MERGE, !saving, Modifier.weight(1f).fillMaxHeight()) {
                mode = CustomIceConstants.MODE_MERGE
                localErrorRes = null
            }
        }

        val displayError = localErrorRes?.let { stringResource(it) } ?: error
        if (!displayError.isNullOrBlank()) {
            Spacer(Modifier.height(10.dp))
            Text(
                text = displayError,
                color = p.danger,
                style = MaterialTheme.typography.bodySmall,
                modifier = Modifier.fillMaxWidth().clip(RoundedCornerShape(10.dp)).background(p.dangerSoft).padding(horizontal = 12.dp, vertical = 8.dp),
            )
        } else if (!notice.isNullOrBlank()) {
            Spacer(Modifier.height(10.dp))
            Text(
                text = notice,
                color = p.success,
                style = MaterialTheme.typography.bodySmall,
                modifier = Modifier.fillMaxWidth().clip(RoundedCornerShape(10.dp)).background(p.successSoft).padding(horizontal = 12.dp, vertical = 8.dp),
            )
        }

        if (draftNodes.isNotEmpty()) {
            Spacer(Modifier.height(12.dp))
            DesignSectionLabel(stringResource(R.string.custom_ice_nodes_heading))
            Spacer(Modifier.height(6.dp))
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                draftNodes.forEach { node ->
                    LegacyCustomTurnNodeRow(
                        node = node,
                        isEditing = editor.editingId == node.id,
                        enabled = !saving,
                        onEdit = {
                            editor = CustomTurnNodeEditorState.fromDraft(node)
                            localErrorRes = null
                        },
                        onRemove = {
                            draftNodes = draftNodes.filterNot { it.id == node.id }
                            if (editor.editingId == node.id) editor = CustomTurnNodeEditorState()
                            localErrorRes = null
                        },
                    )
                }
            }
        }

        Spacer(Modifier.height(12.dp))
        LegacyCustomNodeEditor(
            editor = editor,
            saving = saving,
            onChange = { editor = it; localErrorRes = null },
            onCommitNode = { applyEditorCommit() },
            onCancelEdit = { editor = CustomTurnNodeEditorState(); localErrorRes = null },
        )

        Spacer(Modifier.height(12.dp))
        DesignField(
            value = stunText,
            onChange = { stunText = it; localErrorRes = null },
            label = stringResource(R.string.custom_ice_stun_label),
            disabled = saving,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
        )
        Spacer(Modifier.height(4.dp))
        Text(stringResource(R.string.custom_ice_stun_hint), color = p.textMuted, style = MaterialTheme.typography.bodySmall)

        Spacer(Modifier.height(14.dp))
        Row(Modifier.fillMaxWidth().height(IntrinsicSize.Min), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            DesignButton(variant = DesignButtonVariant.Secondary,
                label = stringResource(R.string.custom_ice_reset),
                disabled = saving,
                modifier = Modifier.weight(1f).fillMaxHeight(),
                onClick = {
                    localErrorRes = null
                    editor = CustomTurnNodeEditorState()
                    onReset()
                },
            )
            DesignButton(
                label = stringResource(R.string.custom_ice_save_probe),
                disabled = saving,
                loading = saving,
                modifier = Modifier.weight(1.3f).fillMaxHeight(),
                onClick = {
                    when (val prep = prepareCustomIceSubmit(mode, stunText, draftNodes, editor)) {
                        is PrepareCustomIceSubmitResult.Ready -> {
                            draftNodes = prep.updatedNodes
                            editor = CustomTurnNodeEditorState()
                            localErrorRes = null
                            onSave(prep.request)
                        }
                        PrepareCustomIceSubmitResult.BandwidthInvalid -> localErrorRes = R.string.custom_ice_error_bandwidth_invalid
                        PrepareCustomIceSubmitResult.ServerRequired -> localErrorRes = R.string.custom_ice_error_server_required
                    }
                },
            )
        }
    }
}

@Composable
private fun LegacyCustomNodeEditor(
    editor: CustomTurnNodeEditorState,
    saving: Boolean,
    onChange: (CustomTurnNodeEditorState) -> Unit,
    onCommitNode: () -> Unit,
    onCancelEdit: () -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    val toggleDesc = stringResource(R.string.custom_ice_toggle_secret_visibility)
    val secretVisual = if (editor.secretVisible) VisualTransformation.None else PasswordVisualTransformation()
    val eyeIcon: @Composable () -> Unit = {
        IconButton(onClick = { onChange(editor.copy(secretVisible = !editor.secretVisible)) }) {
            Icon(if (editor.secretVisible) Icons.Outlined.VisibilityOff else Icons.Outlined.Visibility, contentDescription = toggleDesc, tint = p.textMuted)
        }
    }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(12.dp))
            .background(p.surfaceAlt)
            .border(1.dp, p.border, RoundedCornerShape(12.dp))
            .padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Text(
            text = stringResource(if (editor.isEditing) R.string.custom_ice_editor_edit_title else R.string.custom_ice_editor_add_title),
            color = p.textPrimary,
            style = MaterialTheme.typography.labelLarge,
        )
        DesignField(
            value = editor.address,
            onChange = { onChange(editor.copy(address = it)) },
            label = stringResource(R.string.custom_ice_address_label),
            disabled = saving,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
        )
        Text(stringResource(R.string.custom_ice_address_placeholder), color = p.textMuted, style = MaterialTheme.typography.bodySmall)
        DesignField(
            value = editor.label,
            onChange = { onChange(editor.copy(label = it)) },
            label = stringResource(R.string.custom_ice_label_label),
            disabled = saving,
        )
        Row(Modifier.fillMaxWidth().height(IntrinsicSize.Min), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            LegacyOptionChip(stringResource(R.string.custom_ice_auth_secret), editor.authType == CustomIceConstants.AUTH_SECRET, !saving, Modifier.weight(1f).fillMaxHeight()) {
                onChange(editor.copy(authType = CustomIceConstants.AUTH_SECRET))
            }
            LegacyOptionChip(stringResource(R.string.custom_ice_auth_static), editor.authType == CustomIceConstants.AUTH_STATIC, !saving, Modifier.weight(1f).fillMaxHeight()) {
                onChange(editor.copy(authType = CustomIceConstants.AUTH_STATIC))
            }
        }
        if (editor.authType == CustomIceConstants.AUTH_SECRET) {
            DesignField(
                value = editor.secret,
                onChange = { onChange(editor.copy(secret = it)) },
                label = stringResource(if (editor.hasSavedSecret) R.string.custom_ice_secret_saved_hint else R.string.custom_ice_secret_label),
                disabled = saving,
                visualTransformation = secretVisual,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                trailingIcon = eyeIcon,
            )
        } else {
            DesignField(
                value = editor.username,
                onChange = { onChange(editor.copy(username = it)) },
                label = stringResource(R.string.custom_ice_username_label),
                disabled = saving,
            )
            DesignField(
                value = editor.password,
                onChange = { onChange(editor.copy(password = it)) },
                label = stringResource(if (editor.hasSavedPassword) R.string.custom_ice_password_saved_hint else R.string.custom_ice_password_label),
                disabled = saving,
                visualTransformation = secretVisual,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                trailingIcon = eyeIcon,
            )
        }
        DesignField(
            value = editor.mbpsText,
            onChange = { onChange(editor.copy(mbpsText = it)) },
            label = stringResource(R.string.custom_ice_bandwidth_label),
            disabled = saving,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
        )
        Row(Modifier.fillMaxWidth().height(IntrinsicSize.Min), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            if (editor.isEditing) {
                DesignButton(variant = DesignButtonVariant.Secondary, label = stringResource(R.string.custom_ice_cancel_edit), onClick = onCancelEdit, modifier = Modifier.weight(1f).fillMaxHeight(), disabled = saving)
            }
            DesignButton(variant = DesignButtonVariant.Secondary,
                label = stringResource(if (editor.isEditing) R.string.custom_ice_update_node else R.string.custom_ice_add_node),
                onClick = onCommitNode,
                modifier = Modifier.weight(1f).fillMaxHeight(),
                disabled = !(!saving && editor.address.isNotBlank()),
                icon = if (editor.isEditing) Icons.Outlined.Check else Icons.Outlined.Add,
            )
        }
    }
}

@Composable
private fun LegacyCustomTurnNodeRow(
    node: CustomTurnNodeDraft,
    isEditing: Boolean,
    enabled: Boolean,
    onEdit: () -> Unit,
    onRemove: () -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    val shape = RoundedCornerShape(12.dp)
    val authBadge = stringResource(
        if (node.authType == CustomIceConstants.AUTH_STATIC) R.string.custom_ice_auth_static_badge else R.string.custom_ice_auth_secret_badge,
    )
    val bwBadge = node.resolvedMaxKbps()?.let(::formatBandwidthBadge)

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(if (isEditing) p.accentSoft else p.surfaceAlt, shape)
            .border(1.dp, if (isEditing) p.accentBorder else p.border, shape)
            .padding(start = 12.dp, top = 8.dp, bottom = 8.dp, end = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(node.displayName(), color = p.textPrimary, style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(node.address, color = p.textMuted, style = MaterialTheme.typography.bodySmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                LegacyCompactTag(authBadge, p.amethyst)
                if (bwBadge != null) LegacyCompactTag(bwBadge, p.accent)
                if (node.hasUneditedSavedCredential) LegacyCompactTag(stringResource(R.string.custom_ice_saved_cred_badge), p.success)
            }
        }
        IconButton(onClick = onEdit, enabled = enabled) {
            Icon(Icons.Outlined.Edit, contentDescription = stringResource(R.string.custom_ice_edit_node), tint = p.accent, modifier = Modifier.size(18.dp))
        }
        IconButton(onClick = onRemove, enabled = enabled) {
            Icon(Icons.Outlined.Delete, contentDescription = stringResource(R.string.custom_ice_remove_node), tint = p.danger, modifier = Modifier.size(18.dp))
        }
    }
}

@Composable
private fun LegacyCompactTag(text: String, color: androidx.compose.ui.graphics.Color) {
    val shape = RoundedCornerShape(6.dp)
    Text(
        text = text,
        color = color,
        style = MaterialTheme.typography.labelMedium,
        maxLines = 1,
        modifier = Modifier.clip(shape).background(color.copy(alpha = 0.14f), shape).padding(horizontal = 6.dp, vertical = 2.dp),
    )
}

@Composable
private fun LegacyOptionChip(
    label: String,
    selected: Boolean,
    enabled: Boolean,
    modifier: Modifier = Modifier,
    onClick: () -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    Box(
        modifier = modifier
            .defaultMinSize(minHeight = 40.dp)
            .clip(CircleShape)
            .background(if (selected) p.accent else p.surface)
            .border(1.dp, if (selected) p.accent else p.border, CircleShape)
            .clickable(enabled = enabled, onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 8.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = label,
            color = if (selected) p.accentText else p.textSecondary,
            style = MaterialTheme.typography.labelMedium,
            fontWeight = FontWeight.SemiBold,
            textAlign = TextAlign.Center,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}
