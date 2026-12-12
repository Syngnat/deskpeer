package top.syngnat.deskpeer.ui.design.components

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import top.syngnat.deskpeer.ui.design.LocalThemeStyle
import top.syngnat.deskpeer.ui.design.ThemeStyle

/**
 * Full-screen themed canvas with status-bar (and optionally navigation-bar)
 * insets. Replaces per-theme background shells.
 */
@Composable
fun ScreenBackground(
    modifier: Modifier = Modifier,
    applyBottomInsets: Boolean = false,
    theme: ThemeStyle = LocalThemeStyle.current,
    content: @Composable ColumnScope.() -> Unit,
) {
    val base = Modifier
        .fillMaxSize()
        .windowInsetsPadding(WindowInsets.statusBars.only(WindowInsetsSides.Top))
    val columnModifier = if (applyBottomInsets) {
        base.windowInsetsPadding(WindowInsets.navigationBars.only(WindowInsetsSides.Bottom))
    } else {
        base
    }
    Box(modifier.fillMaxSize().background(theme.colors.canvas)) {
        Column(modifier = columnModifier, content = content)
    }
}
