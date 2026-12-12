package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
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
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.CustomIceConstants
import top.syngnat.deskpeer.core.model.CustomIceRequest
import top.syngnat.deskpeer.core.model.CustomIceResponse
import top.syngnat.deskpeer.core.session.CUSTOM_ICE_MODE_KEYS
import top.syngnat.deskpeer.core.session.CommitNodeResult
import top.syngnat.deskpeer.core.session.CustomTurnNodeDraft
import top.syngnat.deskpeer.core.session.CustomTurnNodeEditorState
import top.syngnat.deskpeer.core.session.PrepareCustomIceSubmitResult
import top.syngnat.deskpeer.core.session.commitCustomTurnNodeEditor
import top.syngnat.deskpeer.core.session.customTurnNodeDraftsFrom
import top.syngnat.deskpeer.core.session.normalizeCustomIceMode
import top.syngnat.deskpeer.core.session.prepareCustomIceSubmit
import top.syngnat.deskpeer.core.session.shouldShowCustomIceActions
import top.syngnat.deskpeer.core.session.shouldShowCustomIceFields
import top.syngnat.deskpeer.ui.design.components.Card as DesignCard
import top.syngnat.deskpeer.ui.design.components.Field as DesignField
import top.syngnat.deskpeer.ui.n4.motion.N4Motion
import top.syngnat.deskpeer.ui.n4.motion.rememberN4ReducedMotion
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant
import top.syngnat.deskpeer.ui.design.components.SectionLabel as DesignSectionLabel
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill
import top.syngnat.deskpeer.ui.design.components.Segmented as DesignSegmented
import top.syngnat.deskpeer.ui.design.components.SegmentItem

@Composable
fun N4CustomIceSection(
    customIce: CustomIceResponse,
    saving: Boolean,
    error: String?,
    notice: String?,
    onSave: (CustomIceRequest) -> Unit,
    onReset: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val n4 = LocalN4Palette.current
    val reduced = rememberN4ReducedMotion()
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

    val savedMode = normalizeCustomIceMode(customIce.mode)
    val savedModeLabel = when (savedMode) {
        CustomIceConstants.MODE_CUSTOM_ONLY -> stringResource(R.string.custom_ice_mode_custom_only)
        CustomIceConstants.MODE_MERGE -> stringResource(R.string.custom_ice_mode_merge)
        else -> stringResource(R.string.custom_ice_mode_off)
    }
    val modeDescRes = when (mode) {
        CustomIceConstants.MODE_CUSTOM_ONLY -> R.string.custom_ice_mode_desc_custom_only
        CustomIceConstants.MODE_MERGE -> R.string.custom_ice_mode_desc_merge
        else -> R.string.custom_ice_mode_desc_off
    }
    val showCustomFields = shouldShowCustomIceFields(mode)
    val showActions = shouldShowCustomIceActions(mode, savedMode, draftNodes, stunText)
    val expandAnim = fadeIn(N4Motion.feedbackTween(reduced)) + expandVertically(N4Motion.softSpring(reduced))
    val collapseAnim = fadeOut(N4Motion.feedbackTween(reduced)) + shrinkVertically(N4Motion.softSpring(reduced))

    DesignCard(modifier = modifier, padding = N4TokensGen.SpaceS4, gap = 0.dp) {
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.SpaceBetween) {
            DesignSectionLabel(
                text = stringResource(R.string.custom_ice_title),
                modifier = Modifier.weight(1f),
            )
            DesignStatusPill(
                text = savedModeLabel,
                foregroundColor = if (savedMode == CustomIceConstants.MODE_OFF) n4.textMuted else n4.focusRing,
                backgroundColor = if (savedMode == CustomIceConstants.MODE_OFF) n4.grooveStart else n4.focusRing.copy(alpha = 0.14f),
                dot = false,
            )
        }
        Text(stringResource(R.string.custom_ice_subtitle), color = n4.textMuted, fontSize = N4TokensGen.TextXs)
        Spacer(Modifier.height(N4TokensGen.SpaceS2))

        DesignSegmented(
            items = listOf(
                SegmentItem(label = stringResource(R.string.custom_ice_mode_off)),
                SegmentItem(label = stringResource(R.string.custom_ice_mode_custom_only)),
                SegmentItem(label = stringResource(R.string.custom_ice_mode_merge)),
            ),
            selectedIndex = CUSTOM_ICE_MODE_KEYS.indexOf(mode).coerceAtLeast(0),
            onSelect = { idx ->
                if (!saving) {
                    mode = CUSTOM_ICE_MODE_KEYS[idx]
                    localErrorRes = null
                }
            },
        )
        Spacer(Modifier.height(N4TokensGen.SpaceS2))
        Text(
            text = stringResource(modeDescRes),
            color = n4.textSecondary,
            fontSize = N4TokensGen.TextXs,
            modifier = Modifier.fillMaxWidth().padding(horizontal = 2.dp),
        )

        val displayError = localErrorRes?.let { stringResource(it) } ?: error
        if (!displayError.isNullOrBlank()) {
            Spacer(Modifier.height(N4TokensGen.SpaceS2))
            N4CustomIceBanner(displayError, n4.danger, n4.dangerSoft)
        } else if (!notice.isNullOrBlank()) {
            Spacer(Modifier.height(N4TokensGen.SpaceS2))
            N4CustomIceBanner(notice, n4.success, n4.successSoft)
        }

        AnimatedVisibility(visible = showCustomFields, enter = expandAnim, exit = collapseAnim) {
            N4CustomIceConfigFields(
                draftNodes = draftNodes,
                editor = editor,
                stunText = stunText,
                saving = saving,
                onEditNode = { node ->
                    editor = CustomTurnNodeEditorState.fromDraft(node)
                    localErrorRes = null
                },
                onRemoveNode = { node ->
                    draftNodes = draftNodes.filterNot { it.id == node.id }
                    if (editor.editingId == node.id) editor = CustomTurnNodeEditorState()
                    localErrorRes = null
                },
                onEditorChange = { editor = it; localErrorRes = null },
                onCommitNode = {
                    when (val res = commitCustomTurnNodeEditor(draftNodes, editor)) {
                        is CommitNodeResult.Success -> {
                            draftNodes = res.nodes
                            editor = CustomTurnNodeEditorState()
                            localErrorRes = null
                        }
                        CommitNodeResult.AddressRequired -> localErrorRes = R.string.custom_ice_error_address_required
                        CommitNodeResult.BandwidthInvalid -> localErrorRes = R.string.custom_ice_error_bandwidth_invalid
                    }
                },
                onCancelEdit = { editor = CustomTurnNodeEditorState(); localErrorRes = null },
                onStunChange = { stunText = it; localErrorRes = null },
            )
        }

        AnimatedVisibility(visible = showActions, enter = expandAnim, exit = collapseAnim) {
            N4CustomIceActionRow(
                saving = saving,
                onReset = {
                    localErrorRes = null
                    editor = CustomTurnNodeEditorState()
                    onReset()
                },
                onSave = {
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
private fun N4CustomIceConfigFields(
    draftNodes: List<CustomTurnNodeDraft>,
    editor: CustomTurnNodeEditorState,
    stunText: String,
    saving: Boolean,
    onEditNode: (CustomTurnNodeDraft) -> Unit,
    onRemoveNode: (CustomTurnNodeDraft) -> Unit,
    onEditorChange: (CustomTurnNodeEditorState) -> Unit,
    onCommitNode: () -> Unit,
    onCancelEdit: () -> Unit,
    onStunChange: (String) -> Unit,
) {
    val n4 = LocalN4Palette.current
    Column(modifier = Modifier.fillMaxWidth()) {
        if (draftNodes.isNotEmpty()) {
            Spacer(Modifier.height(N4TokensGen.SpaceS3))
            Column(verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2)) {
                draftNodes.forEach { node ->
                    N4CustomTurnNodeRow(
                        node = node,
                        isEditing = editor.editingId == node.id,
                        enabled = !saving,
                        onEdit = { onEditNode(node) },
                        onRemove = { onRemoveNode(node) },
                    )
                }
            }
        }

        Spacer(Modifier.height(N4TokensGen.SpaceS3))
        N4CustomNodeEditor(
            editor = editor,
            saving = saving,
            onChange = onEditorChange,
            onCommitNode = onCommitNode,
            onCancelEdit = onCancelEdit,
        )

        Spacer(Modifier.height(N4TokensGen.SpaceS3))
        DesignField(
            value = stunText,
            onChange = onStunChange,
            label = stringResource(R.string.custom_ice_stun_label),
            placeholder = stringResource(R.string.custom_ice_stun_placeholder),
            disabled = saving,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
        )
        Spacer(Modifier.height(N4TokensGen.SpaceS1))
        Text(stringResource(R.string.custom_ice_stun_hint), color = n4.textMuted, fontSize = N4TokensGen.TextXs)
    }
}

@Composable
private fun N4CustomIceActionRow(
    saving: Boolean,
    onReset: () -> Unit,
    onSave: () -> Unit,
) {
    Column(modifier = Modifier.fillMaxWidth()) {
        Spacer(Modifier.height(N4TokensGen.SpaceS3))
        Row(horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2)) {
            DesignButton(
                label = stringResource(R.string.custom_ice_reset),
                onClick = onReset,
                modifier = Modifier.weight(1f),
                disabled = saving,
                variant = DesignButtonVariant.Danger,
            )
            DesignButton(
                label = stringResource(R.string.custom_ice_save_probe),
                onClick = onSave,
                modifier = Modifier.weight(1.4f),
                disabled = saving,
                loading = saving,
                variant = DesignButtonVariant.Primary,
            )
        }
    }
}

@Composable
private fun N4CustomIceBanner(text: String, fg: Color, bg: Color) {
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    Text(
        text = text,
        color = fg,
        fontSize = N4TokensGen.TextXs,
        fontWeight = FontWeight.Medium,
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(bg, shape)
            .border(1.dp, fg.copy(alpha = 0.25f), shape)
            .padding(horizontal = N4TokensGen.SpaceS3, vertical = N4TokensGen.SpaceS2),
    )
}
