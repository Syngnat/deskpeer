package top.syngnat.deskpeer.ui.design.adapters

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.syngnat.deskpeer.ui.design.BottomBarRecipe
import top.syngnat.deskpeer.ui.design.ButtonRecipe
import top.syngnat.deskpeer.ui.design.CardRecipe
import top.syngnat.deskpeer.ui.design.ChipRecipe
import top.syngnat.deskpeer.ui.design.FieldRecipe
import top.syngnat.deskpeer.ui.design.MaterialKind
import top.syngnat.deskpeer.ui.design.StatusPillRecipe
import top.syngnat.deskpeer.ui.design.SurfaceStyle
import top.syngnat.deskpeer.ui.design.TextStyleRole
import top.syngnat.deskpeer.ui.design.ThemeColors
import top.syngnat.deskpeer.ui.design.ThemeComponentRecipes
import top.syngnat.deskpeer.ui.design.ThemeRadii
import top.syngnat.deskpeer.ui.design.ThemeSpacing
import top.syngnat.deskpeer.ui.design.ThemeStyle
import top.syngnat.deskpeer.ui.design.ThemeSurfaces
import top.syngnat.deskpeer.ui.design.components.ButtonLoadingMode
import top.syngnat.deskpeer.ui.design.tokens.MinimalTokensGen

/** Adapter for the flat minimal (Minimal Blue) preset. */
object MinimalThemeStyle {
    fun build(dark: Boolean, highContrast: Boolean): ThemeStyle {
        val t = MinimalTokensGen
        val colors = colors(dark, highContrast)
        val radii = ThemeRadii(t.RadiusXs, t.RadiusSm, t.RadiusMd, t.RadiusLg, t.RadiusXl, t.RadiusPill)
        val pillButton = ButtonRecipe(
            minHeight = 44.dp,
            paddingHorizontal = 18.dp,
            paddingVertical = 10.dp,
            textStyle = TextStyleRole(13.sp, FontWeight.SemiBold),
            iconSize = 16.dp,
            gap = 7.dp,
            loadingSize = 16.dp,
            loadingMode = ButtonLoadingMode.Inline,
            disabledAlpha = 1f,
            focusRing = false,
        )
        val surfaceSet = surfaces(dark, radii)
        val secondarySurface = surfaceSet.keycap.copy(
            fill = colors.surface,
            fillEnd = colors.surface,
            hoverFill = colors.surface,
            hoverFillEnd = colors.surface,
            border = colors.border,
            borderEnd = colors.border,
            hoverBorder = colors.border,
            hoverBorderEnd = colors.border,
            borderStops = emptyList(),
            hoverBorderStops = emptyList(),
            borderWidth = 1.dp,
            hoverBorderWidth = 1.dp,
            content = colors.textPrimary,
        )
        return ThemeStyle(
            id = t.PRESET_ID,
            dark = dark,
            material = MaterialKind.Flat,
            colors = colors,
            text = flatText(
                t.TextTitle, t.TextTitleWeight,
                t.TextBody, t.TextBodyWeight,
                t.TextLabel, t.TextLabelWeight,
                t.TextCaption, t.TextCaptionWeight,
                t.TextMono, t.TextMonoWeight,
            ),
            spacing = ThemeSpacing(t.SpaceXS, t.SpaceSM, t.SpaceMD, t.SpaceLG, t.SpaceXL),
            radii = radii,
            surfaces = surfaceSet,
            tones = flatTones(colors),
            components = ThemeComponentRecipes(
                buttonPrimary = pillButton.copy(disabledFillAlpha = 0.35f),
                buttonSecondary = pillButton.copy(
                    surface = secondarySurface,
                    foreground = colors.textPrimary,
                    disabledForeground = colors.textMuted,
                ),
                cardBase = CardRecipe(
                    gap = 0.dp,
                    radius = 16.dp,
                    fillWidth = false,
                    showRipple = true,
                    showFocusRing = false,
                ),
                statusPill = StatusPillRecipe(
                    horizontalPadding = 10.dp,
                    dotSpacing = 5.dp,
                    dotSize = 6.dp,
                    labelWeight = FontWeight.Medium,
                ),
                field = FieldRecipe(
                    minHeight = 56.dp,
                    contentPaddingHorizontal = 16.dp,
                    contentPaddingVertical = 16.dp,
                    textStyle = TextStyleRole(15.sp, FontWeight.Normal),
                    placeholderStyle = TextStyleRole(14.sp, FontWeight.Normal),
                    disabledTextColor = colors.textMuted,
                    focusedSurface = surfaceSet.groove.copy(
                        border = colors.accent,
                        borderEnd = colors.accent,
                        hoverBorder = colors.accent,
                        hoverBorderEnd = colors.accent,
                        borderStops = emptyList(),
                        hoverBorderStops = emptyList(),
                        borderWidth = 1.dp,
                        hoverBorderWidth = 1.dp,
                    ),
                ),
                chip = ChipRecipe(
                    minHeight = 38.dp,
                    paddingHorizontal = 12.dp,
                    paddingVertical = 8.dp,
                    textStyle = TextStyleRole(12.sp, FontWeight.SemiBold),
                    borderWidth = 1.dp,
                    radius = radii.pill,
                    selectedFill = colors.accentSoft,
                    selectedBorder = colors.accentBorder,
                    selectedForeground = colors.accent,
                    unselectedFill = colors.surfaceAlt,
                    unselectedBorder = colors.border,
                    unselectedForeground = colors.textSecondary,
                ),
                bottomBar = BottomBarRecipe(
                    floating = false,
                    containerColor = colors.surface,
                    dividerColor = colors.border,
                    selectedColor = colors.accent,
                    inactiveColor = colors.textMuted,
                    iconSize = 21.dp,
                    labelStyle = TextStyleRole(12.sp, FontWeight.Medium),
                    selectedLabelWeight = FontWeight.SemiBold,
                    unselectedLabelWeight = FontWeight.Medium,
                    itemMinHeight = 52.dp,
                    itemPaddingVertical = 6.dp,
                    horizontalPadding = 8.dp,
                    verticalPadding = 4.dp,
                    showDivider = true,
                    showThumb = false,
                ),
            ),
        )
    }

    private fun colors(dark: Boolean, hc: Boolean): ThemeColors {
        val t = MinimalTokensGen
        return ThemeColors(
            canvas = pick(dark, t.LightCanvasBg, t.DarkCanvasBg),
            surface = pick(dark, t.LightSurface, t.DarkSurface),
            surfaceAlt = pick(dark, t.LightSurfaceAlt, t.DarkSurfaceAlt),
            surfaceHover = pick(dark, t.LightSurfaceHover, t.DarkSurfaceHover),
            border = adaptive(dark, hc, t.LightBorder, t.DarkBorder, t.HighContrastLightBorder, t.HighContrastDarkBorder),
            controlBorder = adaptive(dark, hc, t.LightControlBorder, t.DarkControlBorder, t.HighContrastLightControlBorder, t.HighContrastDarkControlBorder),
            textPrimary = adaptive(dark, hc, t.LightTextPrimary, t.DarkTextPrimary, t.HighContrastLightTextPrimary, t.HighContrastDarkTextPrimary),
            textSecondary = adaptive(dark, hc, t.LightTextSecondary, t.DarkTextSecondary, t.HighContrastLightTextSecondary, t.HighContrastDarkTextSecondary),
            textMuted = adaptive(dark, hc, t.LightTextMuted, t.DarkTextMuted, t.HighContrastLightTextMuted, t.HighContrastDarkTextMuted),
            textOnPrimary = pick(dark, t.LightTextOnPrimary, t.DarkTextOnPrimary),
            accent = pick(dark, t.LightAccent, t.DarkAccent),
            accentSoft = pick(dark, t.LightAccentSoft, t.DarkAccentSoft),
            accentBorder = pick(dark, t.LightAccentBorder, t.DarkAccentBorder),
            accentText = pick(dark, t.LightAccentText, t.DarkAccentText),
            danger = pick(dark, t.LightDanger, t.DarkDanger),
            dangerSoft = pick(dark, t.LightDangerSoft, t.DarkDangerSoft),
            success = pick(dark, t.LightSuccess, t.DarkSuccess),
            successSoft = pick(dark, t.LightSuccessSoft, t.DarkSuccessSoft),
            warning = pick(dark, t.LightWarning, t.DarkWarning),
            warningSoft = pick(dark, t.LightWarningSoft, t.DarkWarningSoft),
            focusRing = adaptive(dark, hc, t.LightFocusRingSolid, t.DarkFocusRingSolid, t.HighContrastLightFocusRingSolid, t.HighContrastDarkFocusRingSolid),
            divider = adaptive(dark, hc, t.LightDivider, t.DarkDivider, t.HighContrastLightDivider, t.HighContrastDarkDivider),
            stageBg = pick(dark, t.LightStageBg, t.DarkStageBg),
            stageSurface = pick(dark, t.LightStageSurface, t.DarkStageSurface),
            stageBorder = pick(dark, t.LightStageBorder, t.DarkStageBorder),
            stageText = pick(dark, t.LightStageText, t.DarkStageText),
            stageMuted = pick(dark, t.LightStageMuted, t.DarkStageMuted),
            stageAccent = pick(dark, t.LightStageAccent, t.DarkStageAccent),
            stageAccentText = pick(dark, t.LightStageAccentText, t.DarkStageAccentText),
            videoCanvas = pick(dark, t.LightVideoCanvasBg, t.DarkVideoCanvasBg),
            keycap = pick(dark, t.LightKeycap, t.DarkKeycap),
            primaryFill = pick(dark, t.LightPrimaryFill, t.DarkPrimaryFill),
            switchKnob = pick(dark, t.LightSwitchKnobOff, t.DarkSwitchKnobOff),
        )
    }

    private fun surfaces(dark: Boolean, r: ThemeRadii): ThemeSurfaces {
        val t = MinimalTokensGen
        fun flat(
            fill: Color,
            border: Color,
            borderWidth: Dp,
            content: Color,
            hoverFill: Color,
            radius: Dp,
        ) = SurfaceStyle(
            fill = fill,
            border = border,
            borderWidth = borderWidth,
            content = content,
            hoverFill = hoverFill,
            radius = radius,
        )
        return ThemeSurfaces(
            primary = flat(
                pick(dark, t.SurfacePrimaryLightFill, t.SurfacePrimaryDarkFill),
                pick(dark, t.SurfacePrimaryLightBorder, t.SurfacePrimaryDarkBorder),
                t.SurfacePrimaryBorderWidth,
                pick(dark, t.SurfacePrimaryLightContent, t.SurfacePrimaryDarkContent),
                pick(dark, t.SurfacePrimaryLightHoverFill, t.SurfacePrimaryDarkHoverFill),
                r.pill,
            ),
            keycap = flat(
                pick(dark, t.SurfaceKeycapLightFill, t.SurfaceKeycapDarkFill),
                pick(dark, t.SurfaceKeycapLightBorder, t.SurfaceKeycapDarkBorder),
                t.SurfaceKeycapBorderWidth,
                pick(dark, t.SurfaceKeycapLightContent, t.SurfaceKeycapDarkContent),
                pick(dark, t.SurfaceKeycapLightHoverFill, t.SurfaceKeycapDarkHoverFill),
                r.pill,
            ),
            danger = flat(
                pick(dark, t.SurfaceDangerLightFill, t.SurfaceDangerDarkFill),
                pick(dark, t.SurfaceDangerLightBorder, t.SurfaceDangerDarkBorder),
                t.SurfaceDangerBorderWidth,
                pick(dark, t.SurfaceDangerLightContent, t.SurfaceDangerDarkContent),
                pick(dark, t.SurfaceDangerLightHoverFill, t.SurfaceDangerDarkHoverFill),
                r.pill,
            ),
            dangerSolid = flat(
                pick(dark, t.SurfaceDangerSolidLightFill, t.SurfaceDangerSolidDarkFill),
                pick(dark, t.SurfaceDangerSolidLightBorder, t.SurfaceDangerSolidDarkBorder),
                t.SurfaceDangerSolidBorderWidth,
                pick(dark, t.SurfaceDangerSolidLightContent, t.SurfaceDangerSolidDarkContent),
                pick(dark, t.SurfaceDangerSolidLightHoverFill, t.SurfaceDangerSolidDarkHoverFill),
                r.pill,
            ),
            card = flat(
                pick(dark, t.SurfaceCardLightFill, t.SurfaceCardDarkFill),
                pick(dark, t.SurfaceCardLightBorder, t.SurfaceCardDarkBorder),
                t.SurfaceCardBorderWidth,
                pick(dark, t.SurfaceCardLightContent, t.SurfaceCardDarkContent),
                pick(dark, t.SurfaceCardLightHoverFill, t.SurfaceCardDarkHoverFill),
                r.lg,
            ),
            hero = flat(
                pick(dark, t.SurfaceHeroLightFill, t.SurfaceHeroDarkFill),
                pick(dark, t.SurfaceHeroLightBorder, t.SurfaceHeroDarkBorder),
                t.SurfaceHeroBorderWidth,
                pick(dark, t.SurfaceHeroLightContent, t.SurfaceHeroDarkContent),
                pick(dark, t.SurfaceHeroLightHoverFill, t.SurfaceHeroDarkHoverFill),
                r.xl,
            ),
            listRow = flat(
                pick(dark, t.SurfaceListRowLightFill, t.SurfaceListRowDarkFill),
                pick(dark, t.SurfaceListRowLightBorder, t.SurfaceListRowDarkBorder),
                t.SurfaceListRowBorderWidth,
                pick(dark, t.SurfaceListRowLightContent, t.SurfaceListRowDarkContent),
                pick(dark, t.SurfaceListRowLightHoverFill, t.SurfaceListRowDarkHoverFill),
                r.lg,
            ),
            groove = flat(
                pick(dark, t.SurfaceGrooveLightFill, t.SurfaceGrooveDarkFill),
                pick(dark, t.SurfaceGrooveLightBorder, t.SurfaceGrooveDarkBorder),
                t.SurfaceGrooveBorderWidth,
                pick(dark, t.SurfaceGrooveLightContent, t.SurfaceGrooveDarkContent),
                pick(dark, t.SurfaceGrooveLightHoverFill, t.SurfaceGrooveDarkHoverFill),
                r.md,
            ),
            thumb = flat(
                pick(dark, t.SurfaceThumbLightFill, t.SurfaceThumbDarkFill),
                pick(dark, t.SurfaceThumbLightBorder, t.SurfaceThumbDarkBorder),
                t.SurfaceThumbBorderWidth,
                pick(dark, t.SurfaceThumbLightContent, t.SurfaceThumbDarkContent),
                pick(dark, t.SurfaceThumbLightHoverFill, t.SurfaceThumbDarkHoverFill),
                r.pill,
            ),
            stage = flat(
                pick(dark, t.SurfaceStageLightFill, t.SurfaceStageDarkFill),
                pick(dark, t.SurfaceStageLightBorder, t.SurfaceStageDarkBorder),
                t.SurfaceStageBorderWidth,
                pick(dark, t.SurfaceStageLightContent, t.SurfaceStageDarkContent),
                pick(dark, t.SurfaceStageLightFill, t.SurfaceStageDarkFill),
                r.xl,
            ),
            modal = flat(
                pick(dark, t.SurfaceModalLightFill, t.SurfaceModalDarkFill),
                pick(dark, t.SurfaceModalLightBorder, t.SurfaceModalDarkBorder),
                t.SurfaceModalBorderWidth,
                pick(dark, t.SurfaceModalLightContent, t.SurfaceModalDarkContent),
                pick(dark, t.SurfaceModalLightHoverFill, t.SurfaceModalDarkHoverFill),
                r.xl,
            ),
        )
    }

    private fun pick(dark: Boolean, light: Color, darkValue: Color): Color =
        if (dark) darkValue else light

    private fun adaptive(
        dark: Boolean,
        hc: Boolean,
        light: Color,
        darkValue: Color,
        hcLight: Color,
        hcDark: Color,
    ): Color = when {
        dark && hc -> hcDark
        dark -> darkValue
        hc -> hcLight
        else -> light
    }
}
