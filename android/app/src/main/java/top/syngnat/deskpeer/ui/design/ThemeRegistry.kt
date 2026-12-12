package top.syngnat.deskpeer.ui.design

import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import top.syngnat.deskpeer.ui.design.adapters.MinimalThemeStyle
import top.syngnat.deskpeer.ui.design.adapters.N4ThemeStyle
import top.syngnat.deskpeer.ui.design.adapters.TwelveTThemeStyle

/** Single resolution entry point for the shared design layer. */
object DeskPeerThemeStyle {
    const val PRESET_12T = "12t"
    const val PRESET_MINIMAL = "minimal"
    const val PRESET_N4 = "n4"

    fun normalize(preset: String?): String = when (preset?.trim()?.lowercase()) {
        PRESET_N4 -> PRESET_N4
        PRESET_MINIMAL -> PRESET_MINIMAL
        else -> PRESET_12T
    }

    fun resolve(
        preset: String?,
        dark: Boolean,
        highContrast: Boolean = false,
    ): ThemeStyle = when (normalize(preset)) {
        PRESET_N4 -> N4ThemeStyle.build(dark, highContrast)
        PRESET_MINIMAL -> MinimalThemeStyle.build(dark, highContrast)
        else -> TwelveTThemeStyle.build(dark, highContrast)
    }
}

/** Ambient style for migrated leaf components. */
val LocalThemeStyle = staticCompositionLocalOf<ThemeStyle> {
    DeskPeerThemeStyle.resolve(DeskPeerThemeStyle.PRESET_12T, dark = false)
}

/** Injects a resolved [ThemeStyle] without touching the existing app theme. */
@Composable
fun DeskPeerDesignTheme(
    preset: String?,
    dark: Boolean,
    highContrast: Boolean = false,
    content: @Composable () -> Unit,
) {
    val style = remember(preset, dark, highContrast) {
        DeskPeerThemeStyle.resolve(preset, dark, highContrast)
    }
    CompositionLocalProvider(LocalThemeStyle provides style, content = content)
}
