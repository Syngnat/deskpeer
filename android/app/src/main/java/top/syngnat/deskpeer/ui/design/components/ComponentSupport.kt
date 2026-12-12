package top.syngnat.deskpeer.ui.design.components

import android.provider.Settings
import androidx.compose.animation.core.FiniteAnimationSpec
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.snap
import androidx.compose.animation.core.spring
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsFocusedAsState
import androidx.compose.foundation.interaction.collectIsHoveredAsState
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.platform.LocalContext

@Immutable
internal data class InteractionUiState(
    val hovered: Boolean,
    val pressed: Boolean,
    val focused: Boolean,
)

@Composable
internal fun rememberInteractionUiState(source: MutableInteractionSource): InteractionUiState {
    val hovered by source.collectIsHoveredAsState()
    val pressed by source.collectIsPressedAsState()
    val focused by source.collectIsFocusedAsState()
    return InteractionUiState(hovered = hovered, pressed = pressed, focused = focused)
}

/** Whether the platform asks animations to be reduced (animator duration scale 0). */
@Composable
internal fun rememberReducedMotion(): Boolean {
    val context = LocalContext.current
    return remember(context) {
        runCatching {
            Settings.Global.getFloat(
                context.contentResolver,
                Settings.Global.ANIMATOR_DURATION_SCALE,
                1f,
            ) == 0f
        }.getOrDefault(false)
    }
}

/** Spring for a recipe-driven press pose; non-bouncy, snapped under reduced motion. */
internal fun <T> pressSpec(stiffness: Float, reduced: Boolean): FiniteAnimationSpec<T> =
    if (reduced) snap() else spring(
        dampingRatio = Spring.DampingRatioNoBouncy,
        stiffness = stiffness,
    )

/** Default opacity for disabled controls (matches the N4 kit's disabled pose). */
internal const val DISABLED_ALPHA = 0.5f
