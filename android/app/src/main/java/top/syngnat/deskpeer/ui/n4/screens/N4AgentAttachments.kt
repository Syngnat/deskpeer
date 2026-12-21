package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.InsertDriveFile
import androidx.compose.material.icons.outlined.AttachFile
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Computer
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.Draw
import androidx.compose.material.icons.outlined.ErrorOutline
import androidx.compose.material.icons.outlined.Image
import androidx.compose.material.icons.outlined.PhotoLibrary
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.session.AgentAttachmentItem
import top.syngnat.deskpeer.core.session.AgentPermissionMode
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@Composable
internal fun formatAgentModeLabel(mode: String): String = when (AgentPermissionMode.normalizeTier(mode)) {
    AgentPermissionMode.FULL_ACCESS -> stringResource(R.string.agent_mode_full_access)
    AgentPermissionMode.APPROVE_FOR_ME -> stringResource(R.string.agent_mode_approve_for_me)
    else -> stringResource(R.string.agent_mode_ask)
}

internal fun formatCompactFileSize(bytes: Long): String {
    if (bytes < 1024L) return "${bytes.coerceAtLeast(0L)} B"
    val kb = bytes / 1024.0
    if (kb < 1024.0) return String.format(java.util.Locale.US, "%.1f KB", kb)
    val mb = kb / 1024.0
    return String.format(java.util.Locale.US, "%.1f MB", mb)
}

@Composable
internal fun N4AgentAttachButton(
    enabled: Boolean,
    onPickPhotos: () -> Unit,
    onPickFiles: () -> Unit,
    onPickRemoteFiles: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    var menuExpanded by remember { mutableStateOf(false) }
    val shape = RoundedCornerShape(N4TokensGen.RadiusMd)
    val attachDesc = stringResource(R.string.agent_attach_button)

    Box {
        Box(
            modifier = Modifier
                .size(44.dp)
                .clip(shape)
                .background(n4.stageRaised, shape)
                .border(1.dp, n4.stageBorder, shape)
                .clickable(enabled = enabled, role = Role.Button) { menuExpanded = true }
                .semantics { contentDescription = attachDesc },
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector = Icons.Outlined.AttachFile,
                contentDescription = null,
                tint = if (enabled) n4.stageText else n4.stageMuted,
                modifier = Modifier.size(19.dp),
            )
        }
        DropdownMenu(
            expanded = menuExpanded,
            onDismissRequest = { menuExpanded = false },
            containerColor = n4.stageSurface,
        ) {
            DropdownMenuItem(
                text = {
                    Text(
                        text = stringResource(R.string.agent_attach_photos),
                        color = n4.stageText,
                        fontSize = N4TokensGen.TextSm,
                    )
                },
                leadingIcon = {
                    Icon(
                        imageVector = Icons.Outlined.PhotoLibrary,
                        contentDescription = null,
                        tint = n4.stageAccent,
                        modifier = Modifier.size(18.dp),
                    )
                },
                onClick = {
                    menuExpanded = false
                    onPickPhotos()
                },
            )
            DropdownMenuItem(
                text = {
                    Text(
                        text = stringResource(R.string.agent_attach_files),
                        color = n4.stageText,
                        fontSize = N4TokensGen.TextSm,
                    )
                },
                leadingIcon = {
                    Icon(
                        imageVector = Icons.AutoMirrored.Outlined.InsertDriveFile,
                        contentDescription = null,
                        tint = n4.stageAccent,
                        modifier = Modifier.size(18.dp),
                    )
                },
                onClick = {
                    menuExpanded = false
                    onPickFiles()
                },
            )
            DropdownMenuItem(
                text = {
                    Text(
                        text = stringResource(R.string.agent_attach_remote_files),
                        color = n4.stageText,
                        fontSize = N4TokensGen.TextSm,
                    )
                },
                leadingIcon = {
                    Icon(
                        imageVector = Icons.Outlined.Computer,
                        contentDescription = null,
                        tint = n4.stageAccent,
                        modifier = Modifier.size(18.dp),
                    )
                },
                onClick = {
                    menuExpanded = false
                    onPickRemoteFiles()
                },
            )
        }
    }
}

@Composable
internal fun N4AgentPendingAttachmentStrip(
    attachments: List<AgentAttachmentItem>,
    onAnnotate: ((AgentAttachmentItem) -> Unit)? = null,
    onRemove: (String) -> Unit,
) {
    if (attachments.isEmpty()) return
    val n4 = LocalN4Palette.current
    val chipShape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val removeDesc = stringResource(R.string.agent_attachment_remove)
    val annotateDesc = stringResource(R.string.agent_annotate_button)
    var previewTarget by remember { mutableStateOf<Pair<String, ImageBitmap>?>(null) }

    previewTarget?.let { (name, bmp) ->
        N4AgentAttachmentImageLightbox(name = name, bitmap = bmp, onDismiss = { previewTarget = null })
    }

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .horizontalScroll(rememberScrollState()),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        attachments.forEach { att ->
            val hasError = !att.error.isNullOrBlank()
            val thumbBitmap = if (att.isImage) rememberAttachmentImageBitmap(att.id) else null
            val borderColor = when {
                hasError -> n4.stageDanger
                att.uploading -> n4.stageAccent
                else -> n4.stageBorder
            }
            val bgColor = if (hasError) n4.stageDanger.copy(alpha = 0.14f) else n4.stageRaised
            val iconTint = if (hasError) n4.stageDanger else n4.stageAccent
            Row(
                modifier = Modifier
                    .clip(chipShape)
                    .background(bgColor, chipShape)
                    .border(1.dp, borderColor, chipShape)
                    .clickable(enabled = thumbBitmap != null, role = Role.Button) {
                        thumbBitmap?.let { previewTarget = att.name to it }
                    }
                    .padding(horizontal = 8.dp, vertical = 5.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                when {
                    att.uploading -> CircularProgressIndicator(
                        modifier = Modifier.size(13.dp),
                        strokeWidth = 1.6.dp,
                        color = n4.stageAccent,
                    )
                    hasError -> Icon(
                        imageVector = Icons.Outlined.ErrorOutline,
                        contentDescription = null,
                        tint = iconTint,
                        modifier = Modifier.size(14.dp),
                    )
                    thumbBitmap != null -> Image(
                        bitmap = thumbBitmap,
                        contentDescription = att.name,
                        contentScale = ContentScale.Crop,
                        modifier = Modifier
                            .size(34.dp)
                            .clip(RoundedCornerShape(N4TokensGen.RadiusXs)),
                    )
                    att.isImage -> Icon(
                        imageVector = Icons.Outlined.Image,
                        contentDescription = null,
                        tint = iconTint,
                        modifier = Modifier.size(14.dp),
                    )
                    else -> Icon(
                        imageVector = Icons.Outlined.Description,
                        contentDescription = null,
                        tint = iconTint,
                        modifier = Modifier.size(14.dp),
                    )
                }
                Column(modifier = Modifier.widthIn(max = 156.dp)) {
                    Text(
                        text = att.name,
                        color = if (hasError) n4.stageDanger else n4.stageText,
                        fontSize = N4TokensGen.TextXs,
                        fontWeight = FontWeight.Medium,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    val subtitle = when {
                        hasError -> att.error.orEmpty()
                        att.uploading -> "${(att.progress * 100f).toInt().coerceIn(0, 100)}%"
                        else -> formatCompactFileSize(att.size)
                    }
                    Text(
                        text = subtitle,
                        color = if (hasError) n4.stageDanger else n4.stageMuted,
                        fontSize = 10.sp,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                if (att.isImage && !att.uploading && onAnnotate != null) {
                    Box(
                        modifier = Modifier
                            .size(20.dp)
                            .clip(RoundedCornerShape(N4TokensGen.RadiusXs))
                            .clickable(role = Role.Button) { onAnnotate(att) }
                            .semantics { contentDescription = annotateDesc },
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(Icons.Outlined.Draw, contentDescription = null, tint = n4.stageAccent, modifier = Modifier.size(13.dp))
                    }
                }
                Box(
                    modifier = Modifier
                        .size(20.dp)
                        .clip(RoundedCornerShape(N4TokensGen.RadiusXs))
                        .clickable(role = Role.Button) { onRemove(att.id) }
                        .semantics { contentDescription = removeDesc },
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Close,
                        contentDescription = null,
                        tint = n4.stageMuted,
                        modifier = Modifier.size(13.dp),
                    )
                }
            }
        }
    }
}

@Composable
internal fun N4AgentErrorCard(
    errorText: String,
    canRetry: Boolean,
    onRetry: () -> Unit,
    onCopy: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val errShape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val btnShape = RoundedCornerShape(N4TokensGen.RadiusXs)
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(errShape)
            .background(n4.stageDanger.copy(alpha = 0.14f), errShape)
            .border(1.dp, n4.stageDanger.copy(alpha = 0.45f), errShape)
            .padding(horizontal = N4TokensGen.SpaceS2, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        SelectionContainer {
            Text(
                text = errorText,
                color = n4.stageDanger,
                fontSize = N4TokensGen.TextXs,
                lineHeight = 17.sp,
            )
        }
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (canRetry) {
                Row(
                    modifier = Modifier
                        .clip(btnShape)
                        .background(n4.stageDanger.copy(alpha = 0.18f), btnShape)
                        .border(1.dp, n4.stageDanger.copy(alpha = 0.55f), btnShape)
                        .clickable(role = Role.Button, onClick = onRetry)
                        .padding(horizontal = 8.dp, vertical = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Icon(Icons.Outlined.Refresh, contentDescription = null, tint = n4.stageDanger, modifier = Modifier.size(13.dp))
                    Text(stringResource(R.string.agent_retry), color = n4.stageDanger, fontSize = N4TokensGen.TextXs, fontWeight = FontWeight.Medium)
                }
            }
            Row(
                modifier = Modifier
                    .clip(btnShape)
                    .background(n4.stageRaised, btnShape)
                    .border(1.dp, n4.stageBorder, btnShape)
                    .clickable(role = Role.Button, onClick = onCopy)
                    .padding(horizontal = 8.dp, vertical = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Icon(Icons.Outlined.ContentCopy, contentDescription = null, tint = n4.stageMuted, modifier = Modifier.size(13.dp))
                Text(stringResource(R.string.agent_copy_error), color = n4.stageMuted, fontSize = N4TokensGen.TextXs)
            }
        }
    }
}
