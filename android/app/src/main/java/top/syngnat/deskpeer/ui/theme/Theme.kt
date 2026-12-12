package top.syngnat.deskpeer.ui.theme

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Shapes
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.syngnat.deskpeer.ui.design.DeskPeerDesignTheme

val LocalDeskPeerPalette = staticCompositionLocalOf { DeskPeer12TDarkPalette }

private fun DeskPeerPalette.toColorScheme() = if (dark) {
    darkColorScheme(
        primary = accent,
        onPrimary = accentText,
        primaryContainer = accentSoft,
        onPrimaryContainer = accent,
        secondary = textSecondary,
        onSecondary = bg,
        secondaryContainer = surfaceAlt,
        onSecondaryContainer = textPrimary,
        tertiary = amethyst,
        onTertiary = bg,
        background = bg,
        onBackground = textPrimary,
        surface = surface,
        onSurface = textPrimary,
        surfaceVariant = surfaceAlt,
        onSurfaceVariant = textSecondary,
        outline = controlBorder,
        outlineVariant = border,
        error = danger,
        onError = bg,
    )
} else {
    lightColorScheme(
        primary = accent,
        onPrimary = accentText,
        primaryContainer = accentSoft,
        onPrimaryContainer = accent,
        secondary = textSecondary,
        onSecondary = surface,
        secondaryContainer = surfaceAlt,
        onSecondaryContainer = textPrimary,
        tertiary = amethyst,
        onTertiary = surface,
        background = bg,
        onBackground = textPrimary,
        surface = surface,
        onSurface = textPrimary,
        surfaceVariant = surfaceAlt,
        onSurfaceVariant = textSecondary,
        outline = controlBorder,
        outlineVariant = border,
        error = danger,
        onError = surface,
    )
}

private val DeskPeerTypography = Typography(
    displayLarge = TextStyle(
        fontFamily = FontFamily.SansSerif,
        fontWeight = FontWeight.SemiBold,
        fontSize = 30.sp,
        lineHeight = 36.sp,
        letterSpacing = (-0.6).sp,
    ),
    displayMedium = TextStyle(
        fontFamily = FontFamily.SansSerif,
        fontWeight = FontWeight.SemiBold,
        fontSize = 26.sp,
        lineHeight = 32.sp,
        letterSpacing = (-0.5).sp,
    ),
    headlineLarge = TextStyle(
        fontFamily = FontFamily.SansSerif,
        fontWeight = FontWeight.SemiBold,
        fontSize = 22.sp,
        lineHeight = 28.sp,
        letterSpacing = (-0.3).sp,
    ),
    headlineMedium = TextStyle(
        fontFamily = FontFamily.SansSerif,
        fontWeight = FontWeight.SemiBold,
        fontSize = 19.sp,
        lineHeight = 25.sp,
        letterSpacing = (-0.2).sp,
    ),
    titleLarge = TextStyle(
        fontFamily = FontFamily.SansSerif,
        fontWeight = FontWeight.SemiBold,
        fontSize = 17.sp,
        lineHeight = 23.sp,
    ),
    titleMedium = TextStyle(
        fontFamily = FontFamily.SansSerif,
        fontWeight = FontWeight.SemiBold,
        fontSize = 15.sp,
        lineHeight = 21.sp,
    ),
    bodyLarge = TextStyle(
        fontFamily = FontFamily.SansSerif,
        fontWeight = FontWeight.Normal,
        fontSize = 15.sp,
        lineHeight = 22.sp,
    ),
    bodyMedium = TextStyle(
        fontFamily = FontFamily.SansSerif,
        fontWeight = FontWeight.Normal,
        fontSize = 13.5.sp,
        lineHeight = 19.sp,
    ),
    labelLarge = TextStyle(
        fontFamily = FontFamily.SansSerif,
        fontWeight = FontWeight.SemiBold,
        fontSize = 13.5.sp,
        lineHeight = 18.sp,
    ),
    labelMedium = TextStyle(
        fontFamily = FontFamily.SansSerif,
        fontWeight = FontWeight.Medium,
        fontSize = 12.sp,
        lineHeight = 16.sp,
    ),
)

private val DeskPeerShapes = Shapes(
    extraSmall = RoundedCornerShape(8.dp),
    small = RoundedCornerShape(12.dp),
    medium = RoundedCornerShape(16.dp),
    large = RoundedCornerShape(20.dp),
    extraLarge = RoundedCornerShape(26.dp),
)

@Composable
fun DeskPeerTheme(
    themePreset: String = ThemePresetRegistry.PRESET_12T,
    colorMode: String = "system",
    content: @Composable () -> Unit,
) {
    val systemDark = isSystemInDarkTheme()
    val useDark = when (colorMode.trim().lowercase()) {
        "light" -> false
        "dark" -> true
        else -> systemDark
    }
    val palette = ThemePresetRegistry.resolve(themePreset, useDark)
    CompositionLocalProvider(LocalDeskPeerPalette provides palette) {
        DeskPeerDesignTheme(preset = themePreset, dark = useDark) {
            MaterialTheme(
                colorScheme = palette.toColorScheme(),
                typography = DeskPeerTypography,
                shapes = DeskPeerShapes,
                content = content,
            )
        }
    }
}
