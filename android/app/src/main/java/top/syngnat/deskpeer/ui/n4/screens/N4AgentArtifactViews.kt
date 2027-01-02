package top.syngnat.deskpeer.ui.n4.screens

import android.content.ContentValues
import android.content.Context
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTransformGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.AttachFile
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Download
import androidx.compose.material.icons.outlined.Image
import androidx.compose.material.icons.outlined.ScreenshotMonitor
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.AgentArtifact
import top.syngnat.deskpeer.core.session.AgentArtifactDownload
import top.syngnat.deskpeer.core.session.AgentAttachmentPreviewStore
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import java.io.File

@Composable
internal fun N4AgentHostSnapshotCard(
    snapshot: AgentArtifactDownload?,
    loading: Boolean,
    onAttach: () -> Unit,
    onDismiss: () -> Unit,
) {
    if (!loading && snapshot == null) return
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    var zoomOpen by remember { mutableStateOf(false) }
    val cacheKey = snapshot?.artifact?.id?.takeIf { it.isNotBlank() }?.let { "art:$it" }.orEmpty()
    val bitmap = rememberDecodedPreviewBitmap(
        cacheId = cacheKey,
        bytes = snapshot?.bytes,
        tier = AgentAttachmentPreviewStore.PreviewTier.THUMB,
    )

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(n4.stageRaised, shape)
            .border(1.dp, n4.stageBorder, shape)
            .padding(N4TokensGen.SpaceS2),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Icon(Icons.Outlined.ScreenshotMonitor, contentDescription = null, tint = n4.stageAccent, modifier = Modifier.size(15.dp))
                Text(stringResource(R.string.agent_snapshot_title), color = n4.stageText, fontSize = N4TokensGen.TextXs, fontWeight = FontWeight.SemiBold)
            }
            Icon(
                imageVector = Icons.Outlined.Close,
                contentDescription = stringResource(R.string.agent_snapshot_dismiss),
                tint = n4.stageMuted,
                modifier = Modifier.size(16.dp).clickable(role = Role.Button, onClick = onDismiss),
            )
        }
        if (loading || snapshot?.downloading == true) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                CircularProgressIndicator(modifier = Modifier.size(14.dp), strokeWidth = 1.6.dp, color = n4.stageAccent)
                Text(stringResource(R.string.agent_snapshot_title), color = n4.stageMuted, fontSize = N4TokensGen.TextXs)
            }
        } else if (bitmap != null) {
            Image(
                bitmap = bitmap.asImageBitmap(),
                contentDescription = null,
                contentScale = ContentScale.Crop,
                modifier = Modifier
                    .fillMaxWidth()
                    .height(120.dp)
                    .clip(RoundedCornerShape(N4TokensGen.RadiusXs))
                    .clickable { zoomOpen = true },
            )
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(stringResource(R.string.agent_snapshot_zoom_hint), color = n4.stageMuted, fontSize = N4TokensGen.TextXs)
                val btnShape = RoundedCornerShape(N4TokensGen.RadiusXs)
                Row(
                    modifier = Modifier
                        .clip(btnShape)
                        .background(n4.stageAccent.copy(alpha = 0.18f), btnShape)
                        .border(1.dp, n4.stageAccent.copy(alpha = 0.5f), btnShape)
                        .clickable(role = Role.Button, onClick = onAttach)
                        .padding(horizontal = 8.dp, vertical = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Icon(Icons.Outlined.AttachFile, contentDescription = null, tint = n4.stageAccent, modifier = Modifier.size(13.dp))
                    Text(stringResource(R.string.agent_snapshot_attach), color = n4.stageAccent, fontSize = N4TokensGen.TextXs, fontWeight = FontWeight.SemiBold)
                }
            }
        }
    }

    if (zoomOpen) {
        val fullBmp = rememberDecodedPreviewBitmap(
            cacheId = cacheKey,
            bytes = snapshot?.bytes,
            tier = AgentAttachmentPreviewStore.PreviewTier.FULL,
        ) ?: bitmap
        if (fullBmp != null) {
            N4AgentZoomImageDialog(bitmap = fullBmp, onDismiss = { zoomOpen = false })
        }
    }
}

@Composable
internal fun N4AgentArtifactCard(
    artifact: AgentArtifact,
    downloaded: AgentArtifactDownload?,
    onDownload: () -> Unit,
    onSaveToDownloads: (AgentArtifact, ByteArray) -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    var zoomOpen by remember { mutableStateOf(false) }
    val cacheKey = "art:${artifact.id}"
    val bitmap = if (artifact.isImage) {
        rememberDecodedPreviewBitmap(
            cacheId = cacheKey,
            bytes = downloaded?.bytes,
            tier = AgentAttachmentPreviewStore.PreviewTier.THUMB,
        )
    } else {
        null
    }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(n4.stageRaised, shape)
            .border(1.dp, n4.stageBorder, shape)
            .padding(N4TokensGen.SpaceS2),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Icon(Icons.Outlined.Image, contentDescription = null, tint = n4.stageAccent, modifier = Modifier.size(15.dp))
            Text(
                text = artifact.name,
                color = n4.stageText,
                fontSize = N4TokensGen.TextXs,
                fontWeight = FontWeight.Medium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            if (downloaded?.downloading == true) {
                CircularProgressIndicator(modifier = Modifier.size(14.dp), strokeWidth = 1.6.dp, color = n4.stageAccent)
            } else if (downloaded != null && downloaded.bytes.isNotEmpty()) {
                val btnShape = RoundedCornerShape(N4TokensGen.RadiusXs)
                Row(
                    modifier = Modifier
                        .clip(btnShape)
                        .background(n4.stageAccent.copy(alpha = 0.16f), btnShape)
                        .clickable(role = Role.Button) { onSaveToDownloads(artifact, downloaded.bytes) }
                        .padding(horizontal = 7.dp, vertical = 3.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Icon(Icons.Outlined.Download, contentDescription = null, tint = n4.stageAccent, modifier = Modifier.size(13.dp))
                    Text(stringResource(R.string.agent_artifact_save), color = n4.stageAccent, fontSize = N4TokensGen.TextXs, fontWeight = FontWeight.SemiBold)
                }
            } else {
                val btnShape = RoundedCornerShape(N4TokensGen.RadiusXs)
                Text(
                    text = stringResource(if (artifact.isImage) R.string.agent_artifact_preview else R.string.agent_artifact_save),
                    color = n4.stageAccent,
                    fontSize = N4TokensGen.TextXs,
                    fontWeight = FontWeight.SemiBold,
                    modifier = Modifier
                        .clip(btnShape)
                        .background(n4.stageAccent.copy(alpha = 0.16f), btnShape)
                        .clickable(role = Role.Button, onClick = onDownload)
                        .padding(horizontal = 7.dp, vertical = 3.dp),
                )
            }
        }
        if (bitmap != null) {
            Image(
                bitmap = bitmap.asImageBitmap(),
                contentDescription = null,
                contentScale = ContentScale.Crop,
                modifier = Modifier
                    .fillMaxWidth()
                    .height(140.dp)
                    .clip(RoundedCornerShape(N4TokensGen.RadiusXs))
                    .clickable { zoomOpen = true },
            )
        }
    }
    if (zoomOpen) {
        val fullBmp = rememberDecodedPreviewBitmap(
            cacheId = cacheKey,
            bytes = downloaded?.bytes,
            tier = AgentAttachmentPreviewStore.PreviewTier.FULL,
        ) ?: bitmap
        if (fullBmp != null) {
            N4AgentZoomImageDialog(bitmap = fullBmp, onDismiss = { zoomOpen = false })
        }
    }
}

@Composable
private fun N4AgentZoomImageDialog(
    bitmap: android.graphics.Bitmap,
    onDismiss: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    var scale by remember { mutableFloatStateOf(1f) }
    Dialog(onDismissRequest = onDismiss, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(n4.stageBg)
                .pointerInput(Unit) {
                    detectTransformGestures { _, _, zoom, _ ->
                        scale = (scale * zoom).coerceIn(1f, 4f)
                    }
                }
                .clickable(onClick = onDismiss),
            contentAlignment = Alignment.Center,
        ) {
            Image(
                bitmap = bitmap.asImageBitmap(),
                contentDescription = null,
                contentScale = ContentScale.Fit,
                modifier = Modifier
                    .fillMaxSize()
                    .graphicsLayer(scaleX = scale, scaleY = scale),
            )
        }
    }
}

internal fun saveArtifactBytesToDownloads(
    context: Context,
    artifact: AgentArtifact,
    bytes: ByteArray,
): Boolean {
    if (bytes.isEmpty()) return false
    val safeName = artifact.name.ifBlank { "artifact-${artifact.id.take(8)}" }
    val mime = artifact.mimeType.ifBlank { "application/octet-stream" }
    return runCatching {
        if (Build.VERSION.SDK_INT >= 29) {
            val values = ContentValues().apply {
                put(MediaStore.Downloads.DISPLAY_NAME, safeName)
                put(MediaStore.Downloads.MIME_TYPE, mime)
                put(MediaStore.Downloads.RELATIVE_PATH, Environment.DIRECTORY_DOWNLOADS + "/DeskPeer")
            }
            val resolver = context.contentResolver
            val uri = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values) ?: return false
            resolver.openOutputStream(uri)?.use { it.write(bytes) } ?: return false
        } else {
            @Suppress("DEPRECATION")
            val dir = File(Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOWNLOADS), "DeskPeer")
            dir.mkdirs()
            File(dir, safeName).writeBytes(bytes)
        }
        true
    }.getOrDefault(false)
}
