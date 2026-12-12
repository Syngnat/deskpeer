package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material.icons.outlined.VisibilityOff
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.CustomIceConstants
import top.syngnat.deskpeer.core.session.CUSTOM_TURN_AUTH_KEYS
import top.syngnat.deskpeer.core.session.CustomTurnNodeDraft
import top.syngnat.deskpeer.core.session.CustomTurnNodeEditorState
import top.syngnat.deskpeer.core.session.formatBandwidthBadge
import top.syngnat.deskpeer.ui.design.components.Field as DesignField
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant
import top.syngnat.deskpeer.ui.design.components.Segmented as DesignSegmented
import top.syngnat.deskpeer.ui.design.components.SegmentItem

@Composable
internal fun N4CustomTurnNodeRow(
    node: CustomTurnNodeDraft,
    isEditing: Boolean,
    enabled: Boolean,
    onEdit: () -> Unit,
    onRemove: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusMd)
    val authBadge = stringResource(
        if (node.authType == CustomIceConstants.AUTH_STATIC) R.string.custom_ice_auth_static_badge else R.string.custom_ice_auth_secret_badge,
    )
    val bwBadge = node.resolvedMaxKbps()?.let(::formatBandwidthBadge)

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(if (isEditing) n4.focusRing.copy(alpha = 0.10f) else n4.grooveStart, shape)
            .border(1.dp, if (isEditing) n4.focusRing else n4.divider, shape)
            .padding(start = N4TokensGen.SpaceS3, top = N4TokensGen.SpaceS2, bottom = N4TokensGen.SpaceS2, end = N4TokensGen.SpaceS1),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS1)) {
            Text(node.displayName(), color = n4.textPrimary, fontSize = N4TokensGen.TextSm, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(node.address, color = n4.textMuted, fontSize = N4TokensGen.TextXs, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                N4CompactBadge(authBadge, n4.focusRing, n4.focusRing.copy(alpha = 0.12f))
                if (bwBadge != null) N4CompactBadge(bwBadge, n4.warning, n4.warningSoft)
                if (node.hasUneditedSavedCredential) N4CompactBadge(stringResource(R.string.custom_ice_saved_cred_badge), n4.success, n4.successSoft)
            }
        }
        IconButton(onClick = onEdit, enabled = enabled) {
            Icon(Icons.Outlined.Edit, contentDescription = stringResource(R.string.custom_ice_edit_node), tint = n4.textPrimary, modifier = Modifier.size(18.dp))
        }
        IconButton(onClick = onRemove, enabled = enabled) {
            Icon(Icons.Outlined.Delete, contentDescription = stringResource(R.string.custom_ice_remove_node), tint = n4.danger, modifier = Modifier.size(18.dp))
        }
    }
}

@Composable
private fun N4CompactBadge(text: String, fg: Color, bg: Color) {
    val shape = RoundedCornerShape(N4TokensGen.RadiusXs)
    Text(
        text = text,
        color = fg,
        fontSize = N4TokensGen.TextXs,
        fontWeight = FontWeight.SemiBold,
        maxLines = 1,
        modifier = Modifier.clip(shape).background(bg, shape).padding(horizontal = 6.dp, vertical = 2.dp),
    )
}

@Composable
internal fun N4CustomNodeEditor(
    editor: CustomTurnNodeEditorState,
    saving: Boolean,
    onChange: (CustomTurnNodeEditorState) -> Unit,
    onCommitNode: () -> Unit,
    onCancelEdit: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusMd)
    val toggleDesc = stringResource(R.string.custom_ice_toggle_secret_visibility)
    val secretVisual = if (editor.secretVisible) VisualTransformation.None else PasswordVisualTransformation()
    val eyeIcon: @Composable () -> Unit = {
        IconButton(onClick = { onChange(editor.copy(secretVisible = !editor.secretVisible)) }) {
            Icon(if (editor.secretVisible) Icons.Outlined.VisibilityOff else Icons.Outlined.Visibility, contentDescription = toggleDesc, tint = n4.textMuted)
        }
    }

    Column(
        modifier = Modifier.fillMaxWidth().clip(shape).background(n4.grooveStart, shape).border(1.dp, n4.divider, shape).padding(N4TokensGen.SpaceS3),
        verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
    ) {
        Text(
            text = stringResource(if (editor.isEditing) R.string.custom_ice_editor_edit_title else R.string.custom_ice_editor_add_title),
            color = n4.textSecondary,
            fontSize = N4TokensGen.TextXs,
            fontWeight = FontWeight.SemiBold,
        )
        DesignField(
            value = editor.address,
            onChange = { onChange(editor.copy(address = it)) },
            label = stringResource(R.string.custom_ice_address_label),
            placeholder = stringResource(R.string.custom_ice_address_placeholder),
            disabled = saving,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
        )
        DesignField(
            value = editor.label,
            onChange = { onChange(editor.copy(label = it)) },
            label = stringResource(R.string.custom_ice_label_label),
            placeholder = stringResource(R.string.custom_ice_label_placeholder),
            disabled = saving,
        )
        DesignSegmented(
            items = listOf(SegmentItem(label = stringResource(R.string.custom_ice_auth_secret)), SegmentItem(label = stringResource(R.string.custom_ice_auth_static))),
            selectedIndex = CUSTOM_TURN_AUTH_KEYS.indexOf(editor.authType).coerceAtLeast(0),
            onSelect = { idx -> if (!saving) onChange(editor.copy(authType = CUSTOM_TURN_AUTH_KEYS[idx])) },
        )
        if (editor.authType == CustomIceConstants.AUTH_SECRET) {
            DesignField(
                value = editor.secret,
                onChange = { onChange(editor.copy(secret = it)) },
                label = stringResource(R.string.custom_ice_secret_label),
                placeholder = if (editor.hasSavedSecret) stringResource(R.string.custom_ice_secret_saved_hint) else null,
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
                label = stringResource(R.string.custom_ice_password_label),
                placeholder = if (editor.hasSavedPassword) stringResource(R.string.custom_ice_password_saved_hint) else null,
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
            placeholder = stringResource(R.string.custom_ice_bandwidth_placeholder),
            disabled = saving,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
        )
        Row(horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2)) {
            if (editor.isEditing) {
                DesignButton(
                    label = stringResource(R.string.custom_ice_cancel_edit),
                    onClick = onCancelEdit,
                    modifier = Modifier.weight(1f),
                    disabled = saving,
                    variant = DesignButtonVariant.Secondary,
                )
            }
            DesignButton(
                label = stringResource(if (editor.isEditing) R.string.custom_ice_update_node else R.string.custom_ice_add_node),
                onClick = onCommitNode,
                modifier = Modifier.weight(1f),
                disabled = !(!saving && editor.address.isNotBlank()),
                icon = if (editor.isEditing) Icons.Outlined.Check else Icons.Outlined.Add,
                variant = DesignButtonVariant.Secondary,
            )
        }
    }
}
