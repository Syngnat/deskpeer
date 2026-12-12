package top.syngnat.deskpeer.ui.design.components

import android.graphics.BlurMaskFilter
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.FiniteAnimationSpec
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.border
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Paint
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.drawIntoCanvas
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.lerp as lerpDp
import top.syngnat.deskpeer.ui.design.ShadowStyle
import top.syngnat.deskpeer.ui.design.SurfaceStyle
import top.syngnat.deskpeer.ui.design.ThemeStyle

/**
 * Paints a semantic [SurfaceStyle] on any Compose node. Flat surfaces are a
 * solid fill with a thin border; ceramic surfaces use a linear gradient,
 * chamfer border stops, drop shadows, an inset groove shadow and a specular
 * top highlight. The material branch lives only in this renderer.
 */
@Composable
fun Modifier.themeSurface(
    style: SurfaceStyle,
    theme: ThemeStyle,
    hovered: Boolean = false,
    pressed: Boolean = false,
    focused: Boolean = false,
    cornerRadius: Dp = style.radius,
    pressedShadows: List<ShadowStyle>? = null,
    pressedShadowSpec: FiniteAnimationSpec<Float>? = null,
    shadowsEnabled: Boolean = true,
): Modifier {
    val active = hovered || pressed
    val pressFraction by animateFloatAsState(
        targetValue = if (pressed && !pressedShadows.isNullOrEmpty()) 1f else 0f,
        animationSpec = pressedShadowSpec ?: spring(stiffness = Spring.StiffnessMediumLow),
        label = "theme_surface_press_shadow",
    )
    val fill by animateColorAsState(
        targetValue = if (active) style.hoverFill else style.fill,
        animationSpec = tween(durationMillis = 120),
        label = "theme_surface_fill",
    )
    val fillEnd by animateColorAsState(
        targetValue = if (active) style.hoverFillEnd else style.fillEnd,
        animationSpec = tween(durationMillis = 120),
        label = "theme_surface_fill_end",
    )
    val border by animateColorAsState(
        targetValue = if (active) style.hoverBorder else style.border,
        animationSpec = tween(durationMillis = 120),
        label = "theme_surface_border",
    )
    val shape = RoundedCornerShape(cornerRadius)
    val stops = if (active) style.hoverBorderStops else style.borderStops
    val width = if (active) style.hoverBorderWidth else style.borderWidth

    val shadows = if (pressFraction > 0f && !pressedShadows.isNullOrEmpty()) {
        style.shadows.mapIndexed { index, base ->
            lerpShadow(base, pressedShadows.getOrNull(index) ?: base, pressFraction)
        }
    } else {
        style.shadows
    }
    var result = this
    if (shadowsEnabled && shadows.isNotEmpty()) {
        result = result.drawBehind {
            shadows.forEach { shadow -> drawShadowLayer(shadow, cornerRadius) }
        }
    }
    result = result
        .clip(shape)
        .drawWithContent {
            drawRect(Brush.linearGradient(listOf(fill, fillEnd)))
            drawContent()
            style.insetShadow?.let { drawGrooveInset(it, cornerRadius) }
            style.specular?.let { drawTopSpecular(it, cornerRadius) }
        }
    if (width > 0.dp) {
        result = if (stops.size >= 2) {
            result.border(BorderStroke(width, Brush.linearGradient(stops)), shape)
        } else {
            result.border(width, border, shape)
        }
    }
    if (focused) {
        result = result.border(2.dp, theme.colors.focusRing, shape)
    }
    return result
}

/** Paints a single semantic shadow layer behind the node (knobs and badges). */
fun Modifier.themeShadow(shadow: ShadowStyle, cornerRadius: Dp): Modifier = drawBehind {
    drawShadowLayer(shadow, cornerRadius)
}

private fun lerpShadow(from: ShadowStyle, to: ShadowStyle, fraction: Float): ShadowStyle = ShadowStyle(
    color = lerp(from.color, to.color, fraction),
    offsetY = lerpDp(from.offsetY, to.offsetY, fraction),
    blur = lerpDp(from.blur, to.blur, fraction),
    spread = lerpDp(from.spread, to.spread, fraction),
    inset = to.inset,
)

private fun DrawScope.drawShadowLayer(shadow: ShadowStyle, cornerRadius: Dp) {
    if (shadow.blur <= 0.dp && shadow.offsetY == 0.dp) return
    val paint = Paint()
    val framework = paint.asFrameworkPaint()
    framework.isAntiAlias = true
    framework.color = shadow.color.toArgb()
    if (shadow.blur > 0.dp) {
        framework.maskFilter = BlurMaskFilter(shadow.blur.toPx().coerceAtLeast(1f), BlurMaskFilter.Blur.NORMAL)
    }
    val spread = shadow.spread.toPx()
    val dy = shadow.offsetY.toPx()
    val radius = cornerRadius.toPx()
    drawIntoCanvas { canvas ->
        canvas.drawRoundRect(
            -spread,
            dy - spread,
            size.width + spread,
            size.height + dy + spread,
            radius,
            radius,
            paint,
        )
    }
}

private fun DrawScope.drawGrooveInset(color: Color, cornerRadius: Dp) {
    val height = 6.dp.toPx().coerceAtMost(size.height * 0.35f)
    drawRoundRect(
        brush = Brush.verticalGradient(listOf(color, Color.Transparent), 0f, height),
        topLeft = Offset.Zero,
        size = Size(size.width, height),
        cornerRadius = CornerRadius(cornerRadius.toPx(), cornerRadius.toPx()),
    )
}

private fun DrawScope.drawTopSpecular(color: Color, cornerRadius: Dp) {
    val inset = (cornerRadius.toPx() * 0.45f).coerceAtMost(size.width * 0.25f)
    val end = (size.width - inset).coerceAtLeast(inset + 1f)
    val y = 1.dp.toPx()
    drawLine(
        brush = Brush.horizontalGradient(
            listOf(Color.Transparent, color, color, Color.Transparent),
            startX = inset,
            endX = end,
        ),
        start = Offset(inset, y),
        end = Offset(end, y),
        strokeWidth = 1.dp.toPx(),
    )
}
