package top.syngnat.deskpeer.ui.components

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.waitForUpOrCancellation
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette

/**
 * Minimal-style landscape side-edge capsule (typically inside the left black bar)
 * providing press-and-hold Left and Right mouse buttons for two-handed dragging,
 * text selection, and right-drag camera controls.
 */
@Composable
fun EdgeMouseHoldBar(
    onLeftEdge: Boolean,
    leftHeld: Boolean,
    rightHeld: Boolean,
    hapticEnabled: Boolean,
    onLeftPressChanged: (Boolean) -> Unit,
    onRightPressChanged: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
) {
    val p = LocalDeskPeerPalette.current
    val haptic = LocalHapticFeedback.current
    val latestHaptic by rememberUpdatedState(hapticEnabled)
    val latestOnLeft by rememberUpdatedState(onLeftPressChanged)
    val latestOnRight by rememberUpdatedState(onRightPressChanged)
    val latestLeftHeld by rememberUpdatedState(leftHeld)
    val latestRightHeld by rememberUpdatedState(rightHeld)
    DisposableEffect(Unit) {
        onDispose {
            if (latestLeftHeld) latestOnLeft(false)
            if (latestRightHeld) latestOnRight(false)
        }
    }
    val leftDesc = stringResource(R.string.edge_mouse_hold_left_desc)
    val rightDesc = stringResource(R.string.edge_mouse_hold_right_desc)
    val pressedState = stringResource(R.string.edge_mouse_held_state)
    val idleState = stringResource(R.string.edge_mouse_idle_state)
    val shape = RoundedCornerShape(26.dp)
    val anyHeld = leftHeld || rightHeld
    val insetSides = if (onLeftEdge) WindowInsetsSides.Start else WindowInsetsSides.End

    Surface(
        modifier = modifier
            .windowInsetsPadding(WindowInsets.safeDrawing.only(insetSides))
            .padding(horizontal = 10.dp),
        shape = shape,
        color = p.stageSurface.copy(alpha = 0.94f),
        shadowElevation = 8.dp,
    ) {
        Column(
            modifier = Modifier
                .border(1.5.dp, if (anyHeld) p.stageAccent else p.stageBorder, shape)
                .padding(horizontal = 4.dp, vertical = 6.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            EdgeMouseHoldKey(
                shortLabel = stringResource(R.string.edge_mouse_hold_left_short),
                subLabel = stringResource(R.string.edge_mouse_hold_tag),
                held = leftHeld,
                description = leftDesc,
                stateDesc = if (leftHeld) pressedState else idleState,
                onPressChanged = { pressed ->
                    if (pressed && latestHaptic) {
                        haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                    }
                    latestOnLeft(pressed)
                },
            )
            HorizontalDivider(
                modifier = Modifier.width(26.dp),
                thickness = 1.dp,
                color = p.stageBorder,
            )
            EdgeMouseHoldKey(
                shortLabel = stringResource(R.string.edge_mouse_hold_right_short),
                subLabel = stringResource(R.string.edge_mouse_hold_tag),
                held = rightHeld,
                description = rightDesc,
                stateDesc = if (rightHeld) pressedState else idleState,
                onPressChanged = { pressed ->
                    if (pressed && latestHaptic) {
                        haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                    }
                    latestOnRight(pressed)
                },
            )
        }
    }
}

@Composable
private fun EdgeMouseHoldKey(
    shortLabel: String,
    subLabel: String,
    held: Boolean,
    description: String,
    stateDesc: String,
    onPressChanged: (Boolean) -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    val latestCallback by rememberUpdatedState(onPressChanged)
    val keyShape = RoundedCornerShape(18.dp)
    val fg = if (held) p.stageAccentText else p.stageText
    val subFg = if (held) p.stageAccentText.copy(alpha = 0.88f) else p.stageMuted

    Box(
        modifier = Modifier
            .size(width = 42.dp, height = 54.dp)
            .clip(keyShape)
            .background(if (held) p.stageAccent else p.stageRaised, keyShape)
            .border(1.dp, if (held) p.stageAccent else p.stageBorder, keyShape)
            .pointerInput(Unit) {
                awaitEachGesture {
                    val down = awaitFirstDown(requireUnconsumed = false)
                    down.consume()
                    latestCallback(true)
                    try {
                        waitForUpOrCancellation()
                    } finally {
                        latestCallback(false)
                    }
                }
            }
            .semantics {
                contentDescription = description
                stateDescription = stateDesc
            },
        contentAlignment = Alignment.Center,
    ) {
        Column(
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            Box(
                modifier = Modifier
                    .size(5.dp)
                    .clip(CircleShape)
                    .background(if (held) p.stageAccentText else p.stageAccent.copy(alpha = 0.72f)),
            )
            Text(
                text = subLabel,
                color = subFg,
                style = MaterialTheme.typography.labelMedium,
                textAlign = TextAlign.Center,
                maxLines = 1,
            )
            Text(
                text = shortLabel,
                color = fg,
                style = MaterialTheme.typography.labelMedium.copy(fontWeight = FontWeight.SemiBold),
                textAlign = TextAlign.Center,
                maxLines = 1,
            )
        }
    }
}
