package top.syngnat.deskpeer.ui.n4.screens

import android.graphics.Bitmap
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
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.Image
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.session.AgentAttachmentItem
import top.syngnat.deskpeer.core.session.AgentAttachmentPreviewStore
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@Composable
internal fun rememberDecodedPreviewBitmap(
    cacheId: String,
    bytes: ByteArray?,
    tier: AgentAttachmentPreviewStore.PreviewTier,
): Bitmap? {
    val cleanId = cacheId.trim()
    if (cleanId.isEmpty() || bytes == null || bytes.isEmpty()) return null
    val cached = AgentAttachmentPreviewStore.getCachedBitmap(cleanId, tier)
    val state by produceState<Bitmap?>(initialValue = cached, cleanId, bytes.size, tier) {
        if (value == null) {
            value = withContext(Dispatchers.Default) {
                AgentAttachmentPreviewStore.decodeDownsampledBitmap(cleanId, bytes, tier)
            }
        }
    }
    return state ?: cached
}

@Composable
internal fun rememberAttachmentImageBitmap(
    attachmentId: String,
    tier: AgentAttachmentPreviewStore.PreviewTier = AgentAttachmentPreviewStore.PreviewTier.THUMB,
): ImageBitmap? {
    val bytes = AgentAttachmentPreviewStore.get(attachmentId) ?: return null
    val bmp = rememberDecodedPreviewBitmap(attachmentId, bytes, tier) ?: return null
    return remember(bmp) { bmp.asImageBitmap() }
}

@Composable
internal fun N4AgentAttachmentImageLightbox(
    name: String,
    bitmap: ImageBitmap,
    onDismiss: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusLg)
    Dialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth(0.94f)
                .clip(shape)
                .background(n4.stageSurface, shape)
                .border(1.dp, n4.stageBorder, shape)
                .padding(14.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(
                    text = name,
                    color = n4.stageText,
                    fontSize = N4TokensGen.TextSm,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                Box(
                    modifier = Modifier
                        .size(28.dp)
                        .clip(RoundedCornerShape(N4TokensGen.RadiusSm))
                        .background(n4.stageRaised)
                        .border(1.dp, n4.stageBorder, RoundedCornerShape(N4TokensGen.RadiusSm))
                        .clickable(role = Role.Button, onClick = onDismiss),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Close,
                        contentDescription = stringResource(R.string.agent_snapshot_dismiss),
                        tint = n4.stageText,
                        modifier = Modifier.size(16.dp),
                    )
                }
            }
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(min = 180.dp, max = 460.dp)
                    .clip(RoundedCornerShape(N4TokensGen.RadiusMd))
                    .background(n4.stageBg)
                    .border(1.dp, n4.stageBorder, RoundedCornerShape(N4TokensGen.RadiusMd)),
                contentAlignment = Alignment.Center,
            ) {
                Image(
                    bitmap = bitmap,
                    contentDescription = name,
                    contentScale = ContentScale.Fit,
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(max = 450.dp),
                )
            }
        }
    }
}

@Composable
internal fun N4AgentMessageAttachments(attachments: List<AgentAttachmentItem>) {
    if (attachments.isEmpty()) return
    val n4 = LocalN4Palette.current
    val chipShape = RoundedCornerShape(N4TokensGen.RadiusSm)
    var previewTarget by remember { mutableStateOf<Pair<String, String>?>(null) }

    previewTarget?.let { (attId, name) ->
        val fullBmp = rememberAttachmentImageBitmap(attId, AgentAttachmentPreviewStore.PreviewTier.FULL)
            ?: rememberAttachmentImageBitmap(attId, AgentAttachmentPreviewStore.PreviewTier.THUMB)
        if (fullBmp != null) {
            N4AgentAttachmentImageLightbox(name = name, bitmap = fullBmp, onDismiss = { previewTarget = null })
        }
    }

    Row(
        modifier = Modifier.horizontalScroll(rememberScrollState()),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        attachments.forEach { att ->
            val thumbBitmap = if (att.isImage) rememberAttachmentImageBitmap(att.id) else null
            if (thumbBitmap != null) {
                Column(
                    modifier = Modifier
                        .width(136.dp)
                        .clip(chipShape)
                        .background(n4.stageRaised, chipShape)
                        .border(1.dp, n4.stageBorder, chipShape)
                        .clickable(role = Role.Button) { previewTarget = att.id to att.name },
                ) {
                    Image(
                        bitmap = thumbBitmap,
                        contentDescription = att.name,
                        contentScale = ContentScale.Crop,
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(84.dp),
                    )
                    Text(
                        text = att.name,
                        color = n4.stageText,
                        fontSize = 11.sp,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.padding(horizontal = 6.dp, vertical = 4.dp),
                    )
                }
            } else {
                Row(
                    modifier = Modifier
                        .clip(chipShape)
                        .background(n4.stageRaised, chipShape)
                        .border(1.dp, n4.stageBorder, chipShape)
                        .padding(horizontal = 8.dp, vertical = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    Icon(
                        imageVector = if (att.isImage) Icons.Outlined.Image else Icons.Outlined.Description,
                        contentDescription = null,
                        tint = n4.stageAccent,
                        modifier = Modifier.size(13.dp),
                    )
                    Text(
                        text = att.name,
                        color = n4.stageText,
                        fontSize = N4TokensGen.TextXs,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.widthIn(max = 148.dp),
                    )
                    if (att.size > 0L) {
                        Text(
                            text = formatCompactFileSize(att.size),
                            color = n4.stageMuted,
                            fontSize = 10.sp,
                        )
                    }
                }
            }
        }
    }
}
