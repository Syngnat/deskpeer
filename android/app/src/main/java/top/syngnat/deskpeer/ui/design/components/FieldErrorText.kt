package top.syngnat.deskpeer.ui.design.components

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.ui.design.ThemeStyle

/** Animated error caption shared by both field layouts. */
@Composable
internal fun FieldErrorText(error: String?, theme: ThemeStyle) {
    AnimatedVisibility(
        visible = !error.isNullOrBlank(),
        enter = fadeIn(tween(120)) + expandVertically(
            spring(dampingRatio = Spring.DampingRatioNoBouncy, stiffness = 260f),
        ),
        exit = fadeOut(tween(120)) + shrinkVertically(tween(120)),
    ) {
        Text(
            text = error.orEmpty(),
            color = theme.colors.danger,
            fontSize = theme.text.body.size,
            modifier = Modifier.padding(top = 6.dp, start = theme.spacing.xs),
        )
    }
}
