package top.syngnat.deskpeer.ui.design.components

import android.graphics.BlurMaskFilter
import androidx.compose.animation.core.FiniteAnimationSpec
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.spring
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Paint
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.drawIntoCanvas
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.setProgress
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.ui.design.LocalThemeStyle
import top.syngnat.deskpeer.ui.design.ShadowStyle
import top.syngnat.deskpeer.ui.design.SurfaceRole
import top.syngnat.deskpeer.ui.design.ThemeStyle
import kotlin.math.roundToInt

/**
 * Geometry and paint recipe for [Slider]. Themes supply the defaults; wrappers
 * may override every color so a preset keeps its pre-migration palette.
 */
@Immutable
data class SliderStyle(
    val height: Dp = 36.dp,
    val trackHeight: Dp = 6.dp,
    val horizontalPadding: Dp = 12.dp,
    val trackFill: Color,
    val trackGradient: List<Color> = emptyList(),
    val trackBorder: Color = Color.Transparent,
    val trackBorderWidth: Dp = 1.dp,
    val activeFill: Color,
    val activeGradient: List<Color> = emptyList(),
    val notchColor: Color,
    val notchWidth: Dp = 2.dp,
    val notchHeight: Dp = 12.dp,
    val thumbFill: Color,
    val thumbGradient: List<Color> = emptyList(),
    val thumbBorder: Color = Color.Transparent,
    val thumbBorderWidth: Dp = 2.dp,
    val thumbShadow: ShadowStyle? = null,
    val thumbRestRadius: Dp = 9.dp,
    val thumbActiveRadius: Dp = 11.dp,
    val thumbRadiusAnimationSpec: FiniteAnimationSpec<Dp>? = null,
)

/** Track and thumb palette resolved from the active theme's slider recipe. */
enum class SliderVariant { Standard, Stage }

/** Default slider recipe derived from semantic theme roles. */
fun sliderStyle(theme: ThemeStyle): SliderStyle {
    val groove = theme.surface(SurfaceRole.Groove)
    val primary = theme.surface(SurfaceRole.Primary)
    val thumb = theme.surface(SurfaceRole.Thumb)
    return SliderStyle(
        trackFill = groove.fill,
        trackGradient = if (groove.fill == groove.fillEnd) emptyList() else listOf(groove.fill, groove.fillEnd),
        trackBorder = theme.colors.divider,
        activeFill = primary.fill,
        activeGradient = if (primary.fill == primary.fillEnd) emptyList() else listOf(primary.fill, primary.fillEnd),
        notchColor = theme.colors.textMuted,
        thumbFill = thumb.fill,
        thumbGradient = if (thumb.fill == thumb.fillEnd) emptyList() else listOf(thumb.fill, thumb.fillEnd),
        thumbBorder = theme.colors.focusRing,
        thumbShadow = thumb.shadows.firstOrNull(),
    )
}

/**
 * Themed slider with a carved track, optional midpoint notch and a porcelain
 * thumb. Pointer handling and semantics live here; presets only pass a
 * [SliderStyle].
 */
@Composable
fun Slider(
    value: Float,
    onValueChange: (Float) -> Unit,
    onValueChangeFinished: () -> Unit,
    theme: ThemeStyle = LocalThemeStyle.current,
    variant: SliderVariant = SliderVariant.Standard,
    modifier: Modifier = Modifier,
    valueRange: ClosedFloatingPointRange<Float> = 0f..1f,
    midValue: Float? = null,
    step: Float = 0f,
    style: SliderStyle? = null,
    contentDescription: String? = null,
) {
    val recipe = theme.components.slider(variant)
    val resolvedStyle = style ?: recipe.style ?: sliderStyle(theme)
    val reduced = rememberReducedMotion()
    val recipeThumbSpec = if (style == null) {
        recipe.thumbStiffness?.let { pressSpec<Dp>(it, reduced) }
    } else {
        null
    }
    val span = (valueRange.endInclusive - valueRange.start).coerceAtLeast(0.001f)
    val ratio = ((value - valueRange.start) / span).coerceIn(0f, 1f)
    val midRatio = midValue?.let { ((it - valueRange.start) / span).coerceIn(0f, 1f) }
    val safeStep = step.coerceAtLeast(0.01f)
    val currentOnValueChange by rememberUpdatedState(onValueChange)
    val currentOnValueChangeFinished by rememberUpdatedState(onValueChangeFinished)
    var dragging by remember { mutableStateOf(false) }
    val thumbRadius by animateDpAsState(
        targetValue = if (dragging) resolvedStyle.thumbActiveRadius else resolvedStyle.thumbRestRadius,
        animationSpec = resolvedStyle.thumbRadiusAnimationSpec
            ?: recipeThumbSpec
            ?: spring(stiffness = Spring.StiffnessMedium),
        label = "slider_thumb_radius",
    )

    fun updateAt(x: Float, width: Float, padPx: Float) {
        val usable = (width - padPx * 2f).coerceAtLeast(1f)
        val frac = ((x - padPx) / usable).coerceIn(0f, 1f)
        val raw = valueRange.start + frac * span
        val snapped = (raw / safeStep).roundToInt() * safeStep
        currentOnValueChange(snapped.coerceIn(valueRange.start, valueRange.endInclusive))
    }

    val desc = contentDescription
    val semanticsModifier = Modifier.semantics {
        if (desc != null) this.contentDescription = desc
        progressBarRangeInfo = ProgressBarRangeInfo(value, valueRange, 0)
        setProgress { target ->
            currentOnValueChange(target.coerceIn(valueRange.start, valueRange.endInclusive))
            true
        }
    }
    Box(
        modifier = modifier
            .fillMaxWidth()
            .height(resolvedStyle.height)
            .then(semanticsModifier)
            .pointerInput(valueRange, safeStep, resolvedStyle.horizontalPadding) {
                val padPx = resolvedStyle.horizontalPadding.toPx()
                detectTapGestures { offset ->
                    updateAt(offset.x, size.width.toFloat(), padPx)
                    currentOnValueChangeFinished()
                }
            }
            .pointerInput(valueRange, safeStep, resolvedStyle.horizontalPadding) {
                val padPx = resolvedStyle.horizontalPadding.toPx()
                detectHorizontalDragGestures(
                    onDragStart = { dragging = true },
                    onDragEnd = { dragging = false; currentOnValueChangeFinished() },
                    onDragCancel = { dragging = false; currentOnValueChangeFinished() },
                    onHorizontalDrag = { change, _ ->
                        change.consume()
                        updateAt(change.position.x, size.width.toFloat(), padPx)
                    },
                )
            },
        contentAlignment = Alignment.Center,
    ) {
        val currentRatio = ratio
        val currentMidRatio = midRatio
        androidx.compose.foundation.Canvas(Modifier.fillMaxWidth().height(resolvedStyle.height)) {
            val padX = resolvedStyle.horizontalPadding.toPx()
            val trackW = (size.width - padX * 2f).coerceAtLeast(1f)
            val trackH = resolvedStyle.trackHeight.toPx()
            val cy = size.height * 0.5f
            val trackTop = cy - trackH * 0.5f
            val cr = CornerRadius(trackH * 0.5f, trackH * 0.5f)
            val thumbX = padX + trackW * currentRatio

            drawRoundRect(
                brush = resolvedStyle.trackGradient.takeIf { it.size >= 2 }?.let { Brush.linearGradient(it) }
                    ?: Brush.linearGradient(listOf(resolvedStyle.trackFill, resolvedStyle.trackFill)),
                topLeft = Offset(padX, trackTop),
                size = Size(trackW, trackH),
                cornerRadius = cr,
            )
            if (resolvedStyle.trackBorderWidth > 0.dp && resolvedStyle.trackBorder.alpha > 0f) {
                drawRoundRect(
                    color = resolvedStyle.trackBorder,
                    topLeft = Offset(padX, trackTop),
                    size = Size(trackW, trackH),
                    cornerRadius = cr,
                    style = Stroke(resolvedStyle.trackBorderWidth.toPx()),
                )
            }

            val fillW = (thumbX - padX).coerceAtLeast(0f)
            if (fillW > 0f) {
                drawRoundRect(
                    brush = resolvedStyle.activeGradient.takeIf { it.size >= 2 }?.let { Brush.linearGradient(it) }
                        ?: Brush.linearGradient(listOf(resolvedStyle.activeFill, resolvedStyle.activeFill)),
                    topLeft = Offset(padX, trackTop),
                    size = Size(fillW, trackH),
                    cornerRadius = cr,
                )
            }

            if (currentMidRatio != null) {
                val midX = padX + trackW * currentMidRatio
                drawRoundRect(
                    color = resolvedStyle.notchColor,
                    topLeft = Offset(midX - resolvedStyle.notchWidth.toPx() / 2f, cy - resolvedStyle.notchHeight.toPx() / 2f),
                    size = Size(resolvedStyle.notchWidth.toPx(), resolvedStyle.notchHeight.toPx()),
                    cornerRadius = CornerRadius(resolvedStyle.notchWidth.toPx() / 2f),
                )
            }

            val rPx = thumbRadius.toPx()
            resolvedStyle.thumbShadow?.let { shadow ->
                drawThumbShadow(shadow, radius = rPx, center = Offset(thumbX, cy))
            }
            drawCircle(
                brush = resolvedStyle.thumbGradient.takeIf { it.size >= 2 }?.let { Brush.linearGradient(it) }
                    ?: Brush.linearGradient(listOf(resolvedStyle.thumbFill, resolvedStyle.thumbFill)),
                radius = rPx,
                center = Offset(thumbX, cy),
            )
            if (resolvedStyle.thumbBorderWidth > 0.dp && resolvedStyle.thumbBorder.alpha > 0f) {
                drawCircle(
                    color = resolvedStyle.thumbBorder,
                    radius = rPx,
                    center = Offset(thumbX, cy),
                    style = Stroke(resolvedStyle.thumbBorderWidth.toPx()),
                )
            }
        }
    }
}

private fun DrawScope.drawThumbShadow(shadow: ShadowStyle, radius: Float, center: Offset) {
    if (shadow.color.alpha <= 0f) return
    val spread = shadow.spread.toPx()
    val shadowRadius = radius + spread
    val shadowCenter = Offset(center.x, center.y + shadow.offsetY.toPx())
    if (shadow.blur <= 0.dp) {
        drawCircle(color = shadow.color, radius = shadowRadius, center = shadowCenter)
        return
    }
    val paint = Paint()
    val framework = paint.asFrameworkPaint()
    framework.isAntiAlias = true
    framework.color = shadow.color.toArgb()
    framework.maskFilter = BlurMaskFilter(shadow.blur.toPx().coerceAtLeast(1f), BlurMaskFilter.Blur.NORMAL)
    drawIntoCanvas { canvas ->
        canvas.drawCircle(shadowCenter, shadowRadius, paint)
    }
}
