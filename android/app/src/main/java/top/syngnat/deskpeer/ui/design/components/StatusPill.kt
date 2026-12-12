package top.syngnat.deskpeer.ui.design.components

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.ui.design.LocalThemeStyle
import top.syngnat.deskpeer.ui.design.ThemeStyle
import top.syngnat.deskpeer.ui.design.ToneRole

/**
 * Semantic status pill. The optional color/padding overrides exist so legacy
 * pill wrappers can keep their pre-token palettes while sharing layout.
 */
@Composable
fun StatusPill(
    text: String,
    theme: ThemeStyle = LocalThemeStyle.current,
    modifier: Modifier = Modifier,
    tone: ToneRole = ToneRole.Neutral,
    dot: Boolean = true,
    tint: Color? = null,
    backgroundColor: Color? = null,
    borderColor: Color? = null,
    foregroundColor: Color? = null,
    dotColor: Color? = null,
    horizontalPadding: Dp? = null,
    verticalPadding: Dp? = null,
    dotSpacing: Dp? = null,
    dotSize: Dp? = null,
    labelWeight: FontWeight? = null,
    labelLineHeight: TextUnit? = null,
    labelSoftWrap: Boolean? = null,
) {
    val palette = theme.tone(tone)
    val recipe = theme.components.statusPill
    val animatedTint by animateColorAsState(
        targetValue = tint ?: Color.Transparent,
        animationSpec = tween(durationMillis = 120),
        label = "status_pill_tint",
    )
    val resolvedTint = if (tint != null) animatedTint else null
    val foreground = foregroundColor ?: resolvedTint ?: palette.fg
    val border = borderColor
        ?: resolvedTint?.copy(alpha = recipe.tintBorderAlpha ?: 0.35f)
        ?: recipe.borderForegroundAlpha?.let { foreground.copy(alpha = it) }
        ?: palette.border
    val shape = RoundedCornerShape(theme.radii.pill)
    Row(
        modifier = modifier
            .clip(shape)
            .background(
                backgroundColor
                    ?: resolvedTint?.copy(alpha = recipe.tintBackgroundAlpha ?: 0.14f)
                    ?: palette.bg,
            )
            .border(1.dp, border, shape)
            .padding(
                horizontal = horizontalPadding ?: recipe.horizontalPadding ?: theme.spacing.sm,
                vertical = verticalPadding ?: recipe.verticalPadding ?: 5.dp,
            ),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(dotSpacing ?: recipe.dotSpacing ?: theme.spacing.xs),
    ) {
        if (dot) {
            Box(
                modifier = Modifier
                    .size(dotSize ?: recipe.dotSize ?: 6.dp)
                    .clip(CircleShape)
                    .background(dotColor ?: resolvedTint ?: palette.dot),
            )
        }
        Text(
            text = text,
            color = foreground,
            fontSize = theme.text.caption.size,
            fontWeight = labelWeight ?: recipe.labelWeight ?: FontWeight.SemiBold,
            lineHeight = labelLineHeight ?: recipe.labelLineHeight ?: TextUnit.Unspecified,
            maxLines = 1,
            softWrap = labelSoftWrap ?: recipe.labelSoftWrap ?: true,
            overflow = TextOverflow.Ellipsis,
        )
    }
}
