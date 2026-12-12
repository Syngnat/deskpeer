package top.syngnat.deskpeer.ui.n4.screens

import android.graphics.Bitmap
import android.graphics.Canvas as AndroidCanvas
import android.graphics.Paint as AndroidPaint
import android.graphics.Path as AndroidPath
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import java.io.ByteArrayOutputStream
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant

private data class AnnotatorStroke(
    val points: List<Offset>,
    val color: Color,
)

@Composable
internal fun N4AgentImageAnnotatorDialog(
    bitmap: Bitmap,
    fileName: String,
    onConfirmPng: (String, ByteArray) -> Unit,
    onDismiss: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val paletteColors = remember(n4) {
        listOf(n4.stageDanger, n4.warning, n4.stageAccent, n4.success)
    }
    var selectedColorIdx by remember { mutableIntStateOf(0) }
    val strokes = remember { mutableStateListOf<AnnotatorStroke>() }
    val activePoints = remember { mutableStateListOf<Offset>() }
    val imageBitmap = remember(bitmap) { bitmap.asImageBitmap() }
    val aspect = (bitmap.width.toFloat() / bitmap.height.coerceAtLeast(1).toFloat()).coerceIn(0.4f, 2.5f)
    val strokePx = with(LocalDensity.current) { 4.dp.toPx() }

    Dialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        val cardShape = RoundedCornerShape(N4TokensGen.RadiusLg)
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(N4TokensGen.SpaceS3)
                .clip(cardShape)
                .background(n4.heroStart, cardShape)
                .border(1.dp, n4.stageBorder, cardShape)
                .padding(N4TokensGen.SpaceS3),
            verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = stringResource(R.string.agent_annotate_title),
                    color = n4.textPrimary,
                    fontSize = N4TokensGen.TextMd,
                    fontWeight = FontWeight.Bold,
                )
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    paletteColors.forEachIndexed { idx, c ->
                        val selected = idx == selectedColorIdx
                        Box(
                            modifier = Modifier
                                .size(22.dp)
                                .clip(CircleShape)
                                .background(c, CircleShape)
                                .border(if (selected) 2.dp else 1.dp, if (selected) n4.textPrimary else n4.stageBorder, CircleShape)
                                .clickable { selectedColorIdx = idx },
                        )
                    }
                }
            }

            Text(
                text = stringResource(R.string.agent_annotate_hint),
                color = n4.textMuted,
                fontSize = N4TokensGen.TextXs,
            )

            BoxWithConstraints(
                modifier = Modifier
                    .fillMaxWidth()
                    .aspectRatio(aspect)
                    .clip(RoundedCornerShape(N4TokensGen.RadiusSm))
                    .background(n4.stageBg)
                    .border(1.dp, n4.stageBorder, RoundedCornerShape(N4TokensGen.RadiusSm)),
            ) {
                val boxW = constraints.maxWidth.toFloat().coerceAtLeast(1f)
                val boxH = constraints.maxHeight.toFloat().coerceAtLeast(1f)
                Image(
                    bitmap = imageBitmap,
                    contentDescription = null,
                    contentScale = ContentScale.FillBounds,
                    modifier = Modifier.fillMaxSize(),
                )
                Canvas(
                    modifier = Modifier
                        .fillMaxSize()
                        .pointerInput(selectedColorIdx) {
                            detectDragGestures(
                                onDragStart = { start ->
                                    activePoints.clear()
                                    activePoints.add(Offset((start.x / boxW).coerceIn(0f, 1f), (start.y / boxH).coerceIn(0f, 1f)))
                                },
                                onDrag = { change, _ ->
                                    change.consume()
                                    val pos = change.position
                                    activePoints.add(Offset((pos.x / boxW).coerceIn(0f, 1f), (pos.y / boxH).coerceIn(0f, 1f)))
                                },
                                onDragEnd = {
                                    if (activePoints.isNotEmpty()) {
                                        strokes += AnnotatorStroke(activePoints.toList(), paletteColors[selectedColorIdx])
                                        activePoints.clear()
                                    }
                                },
                                onDragCancel = { activePoints.clear() },
                            )
                        },
                ) {
                    fun drawNormStroke(pts: List<Offset>, color: Color) {
                        if (pts.isEmpty()) return
                        val path = Path().apply {
                            moveTo(pts.first().x * size.width, pts.first().y * size.height)
                            for (i in 1 until pts.size) {
                                lineTo(pts[i].x * size.width, pts[i].y * size.height)
                            }
                        }
                        drawPath(
                            path = path,
                            color = color,
                            style = Stroke(width = strokePx, cap = StrokeCap.Round, join = StrokeJoin.Round),
                        )
                    }
                    strokes.forEach { drawNormStroke(it.points, it.color) }
                    if (activePoints.isNotEmpty()) {
                        drawNormStroke(activePoints, paletteColors[selectedColorIdx])
                    }
                }
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                DesignButton(
                    label = stringResource(R.string.agent_annotate_undo),
                    onClick = { if (strokes.isNotEmpty()) strokes.removeAt(strokes.lastIndex) },
                    disabled = !(strokes.isNotEmpty()),
                    variant = DesignButtonVariant.Secondary,
                )
                DesignButton(
                    label = stringResource(R.string.agent_annotate_clear),
                    onClick = { strokes.clear() },
                    disabled = !(strokes.isNotEmpty()),
                    variant = DesignButtonVariant.Secondary,
                )
                Box(modifier = Modifier.weight(1f), contentAlignment = Alignment.CenterEnd) {
                    DesignButton(
                        label = stringResource(R.string.agent_annotate_save_attach),
                        onClick = {
                            val pngBytes = renderAnnotatedPng(bitmap, strokes)
                            val baseName = fileName.substringBeforeLast('.').ifBlank { "annotated" }
                            onConfirmPng("$baseName-annotated.png", pngBytes)
                        },
                        variant = DesignButtonVariant.Primary,
                    )
                }
            }
        }
    }
}

private fun renderAnnotatedPng(source: Bitmap, strokes: List<AnnotatorStroke>): ByteArray {
    val copy = source.copy(Bitmap.Config.ARGB_8888, true)
    val canvas = AndroidCanvas(copy)
    val paint = AndroidPaint(AndroidPaint.ANTI_ALIAS_FLAG).apply {
        style = AndroidPaint.Style.STROKE
        strokeCap = AndroidPaint.Cap.ROUND
        strokeJoin = AndroidPaint.Join.ROUND
        strokeWidth = (maxOf(copy.width, copy.height) * 0.008f).coerceAtLeast(5f)
    }
    strokes.forEach { stroke ->
        if (stroke.points.isEmpty()) return@forEach
        paint.color = stroke.color.toArgb()
        val path = AndroidPath()
        path.moveTo(stroke.points.first().x * copy.width, stroke.points.first().y * copy.height)
        for (i in 1 until stroke.points.size) {
            path.lineTo(stroke.points[i].x * copy.width, stroke.points[i].y * copy.height)
        }
        canvas.drawPath(path, paint)
    }
    val out = ByteArrayOutputStream()
    copy.compress(Bitmap.CompressFormat.PNG, 95, out)
    return out.toByteArray()
}
