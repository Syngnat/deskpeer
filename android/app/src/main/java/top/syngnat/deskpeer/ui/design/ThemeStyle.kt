package top.syngnat.deskpeer.ui.design

import androidx.compose.runtime.Immutable
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp

/** Material family describing how a theme paints its semantic surfaces. */
enum class MaterialKind { Flat, Ceramic }

/** Semantic color roles shared by 12T, minimal and N4. */
@Immutable
data class ThemeColors(
    val canvas: Color,
    val surface: Color,
    val surfaceAlt: Color,
    val surfaceHover: Color,
    val border: Color,
    val controlBorder: Color,
    val textPrimary: Color,
    val textSecondary: Color,
    val textMuted: Color,
    val textOnPrimary: Color,
    val accent: Color,
    val accentSoft: Color,
    val accentBorder: Color,
    val accentText: Color,
    val danger: Color,
    val dangerSoft: Color,
    val success: Color,
    val successSoft: Color,
    val warning: Color,
    val warningSoft: Color,
    val focusRing: Color,
    val divider: Color,
    val stageBg: Color,
    val stageSurface: Color,
    val stageBorder: Color,
    val stageText: Color,
    val stageMuted: Color,
    val stageAccent: Color,
    val stageAccentText: Color,
    val videoCanvas: Color,
    val keycap: Color,
    val primaryFill: Color,
    val switchKnob: Color,
)

/** One semantic type role: size plus weight. */
@Immutable
data class TextStyleRole(
    val size: TextUnit,
    val weight: FontWeight,
)

/** Semantic type scale shared by the component contract. */
@Immutable
data class ThemeText(
    val title: TextStyleRole,
    val body: TextStyleRole,
    val label: TextStyleRole,
    val caption: TextStyleRole,
    val mono: TextStyleRole,
)

/** Semantic spacing steps. */
@Immutable
data class ThemeSpacing(
    val xs: Dp,
    val sm: Dp,
    val md: Dp,
    val lg: Dp,
    val xl: Dp,
)

/** Semantic corner radii. */
@Immutable
data class ThemeRadii(
    val xs: Dp,
    val sm: Dp,
    val md: Dp,
    val lg: Dp,
    val xl: Dp,
    val pill: Dp,
)

/** A drop shadow layer; [inset] layers paint inside recessed grooves. */
@Immutable
data class ShadowStyle(
    val color: Color,
    val offsetY: Dp = 0.dp,
    val blur: Dp = 0.dp,
    val spread: Dp = 0.dp,
    val inset: Boolean = false,
)

/**
 * Complete recipe for one semantic surface. Flat themes fill both gradient
 * stops with the same color; ceramic themes use distinct starts/ends plus
 * chamfer borders, shadows, specular highlights and inset grooves.
 */
@Immutable
data class SurfaceStyle(
    val fill: Color,
    val fillEnd: Color = fill,
    val border: Color,
    val borderEnd: Color = border,
    val borderStops: List<Color> = emptyList(),
    val borderWidth: Dp = 0.dp,
    val content: Color,
    val hoverFill: Color = fill,
    val hoverFillEnd: Color = hoverFill,
    val hoverBorder: Color = border,
    val hoverBorderEnd: Color = hoverBorder,
    val hoverBorderStops: List<Color> = emptyList(),
    val hoverBorderWidth: Dp = borderWidth,
    val radius: Dp = 0.dp,
    val shadows: List<ShadowStyle> = emptyList(),
    val insetShadow: Color? = null,
    val specular: Color? = null,
)

/** Semantic surface roles keyed by purpose, mirroring the desktop kit. */
enum class SurfaceRole {
    Primary,
    Keycap,
    Danger,
    DangerSolid,
    Card,
    Hero,
    ListRow,
    Groove,
    Thumb,
    Stage,
    Modal,
}

@Immutable
data class ThemeSurfaces(
    val primary: SurfaceStyle,
    val keycap: SurfaceStyle,
    val danger: SurfaceStyle,
    val dangerSolid: SurfaceStyle,
    val card: SurfaceStyle,
    val hero: SurfaceStyle,
    val listRow: SurfaceStyle,
    val groove: SurfaceStyle,
    val thumb: SurfaceStyle,
    val stage: SurfaceStyle,
    val modal: SurfaceStyle,
)

/** Semantic status tones. */
enum class ToneRole { Neutral, Success, Warning, Danger, Accent }

@Immutable
data class ToneStyle(
    val bg: Color,
    val border: Color,
    val fg: Color,
    val dot: Color,
)

@Immutable
data class ThemeTones(
    val neutral: ToneStyle,
    val success: ToneStyle,
    val warning: ToneStyle,
    val danger: ToneStyle,
    val accent: ToneStyle,
)

/**
 * Boundary between shared components and a visual theme. Components read only
 * semantic roles; they never inspect a preset id or a material kind.
 */
@Immutable
data class ThemeStyle(
    val id: String,
    val dark: Boolean,
    val material: MaterialKind,
    val colors: ThemeColors,
    val text: ThemeText,
    val spacing: ThemeSpacing,
    val radii: ThemeRadii,
    val surfaces: ThemeSurfaces,
    val tones: ThemeTones,
    val components: ThemeComponentRecipes = ThemeComponentRecipes(),
) {
    fun surface(role: SurfaceRole): SurfaceStyle = when (role) {
        SurfaceRole.Primary -> surfaces.primary
        SurfaceRole.Keycap -> surfaces.keycap
        SurfaceRole.Danger -> surfaces.danger
        SurfaceRole.DangerSolid -> surfaces.dangerSolid
        SurfaceRole.Card -> surfaces.card
        SurfaceRole.Hero -> surfaces.hero
        SurfaceRole.ListRow -> surfaces.listRow
        SurfaceRole.Groove -> surfaces.groove
        SurfaceRole.Thumb -> surfaces.thumb
        SurfaceRole.Stage -> surfaces.stage
        SurfaceRole.Modal -> surfaces.modal
    }

    fun tone(role: ToneRole): ToneStyle = when (role) {
        ToneRole.Neutral -> tones.neutral
        ToneRole.Success -> tones.success
        ToneRole.Warning -> tones.warning
        ToneRole.Danger -> tones.danger
        ToneRole.Accent -> tones.accent
    }
}
