package top.syngnat.deskpeer.ui.design.adapters

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.syngnat.deskpeer.ui.design.BottomBarRecipe
import top.syngnat.deskpeer.ui.design.ButtonRecipe
import top.syngnat.deskpeer.ui.design.CardRecipe
import top.syngnat.deskpeer.ui.design.FieldRecipe
import top.syngnat.deskpeer.ui.design.MaterialKind
import top.syngnat.deskpeer.ui.design.SectionLabelRecipe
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
import top.syngnat.deskpeer.ui.design.tokens.TwelveTTokensGen

/** Adapter for the flat 12T (Obsidian Plum) preset. */
object TwelveTThemeStyle {
    fun build(dark: Boolean, highContrast: Boolean): ThemeStyle {
        val t = TwelveTTokensGen
        val colors = colors(dark, highContrast)
        val radii = ThemeRadii(
            xs = t.RadiusXs,
            sm = t.RadiusSm,
            md = t.RadiusMd,
            lg = t.RadiusLg,
            xl = t.RadiusXl,
            pill = t.RadiusPill,
        )
        val surfaceSet = surfaces(dark, radii)
        val primaryDisabled = surfaceSet.primary.copy(
            fill = colors.surfaceAlt,
            fillEnd = colors.surfaceAlt,
            hoverFill = colors.surfaceAlt,
            hoverFillEnd = colors.surfaceAlt,
            border = Color.Transparent,
            borderEnd = Color.Transparent,
            hoverBorder = Color.Transparent,
            hoverBorderEnd = Color.Transparent,
            content = colors.textMuted,
            radius = 14.dp,
        )
        val secondarySurface = surfaceSet.keycap.copy(
            border = colors.controlBorder.copy(alpha = 0.65f),
            borderEnd = colors.controlBorder.copy(alpha = 0.65f),
            hoverBorder = colors.controlBorder.copy(alpha = 0.65f),
            hoverBorderEnd = colors.controlBorder.copy(alpha = 0.65f),
            borderWidth = 1.dp,
            hoverBorderWidth = 1.dp,
            content = colors.textPrimary,
            radius = 14.dp,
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
                sectionLabel = SectionLabelRecipe(paddingStart = 0.dp, paddingBottom = 0.dp),
                cardBase = CardRecipe(
                    padding = 18.dp,
                    gap = 0.dp,
                    radius = 18.dp,
                    fillWidth = false,
                    showRipple = false,
                    showFocusRing = false,
                    animateContent = true,
                    contentStiffness = 260f,
                ),
                bottomBar = BottomBarRecipe(
                    floating = false,
                    containerColor = colors.surface,
                    dividerColor = colors.border,
                    selectedColor = colors.accent,
                    inactiveColor = colors.textMuted,
                    iconSize = 20.dp,
                    labelStyle = TextStyleRole(12.sp, FontWeight.Medium),
                    selectedLabelWeight = FontWeight.Medium,
                    unselectedLabelWeight = FontWeight.Medium,
                    itemMinHeight = 48.dp,
                    itemPaddingTop = 11.dp,
                    itemPaddingBottom = 5.dp,
                    itemPaddingHorizontal = 8.dp,
                    itemSpacing = 4.dp,
                    iconLabelGap = 3.dp,
                    itemRipple = true,
                    itemRadius = 12.dp,
                    horizontalPadding = 12.dp,
                    verticalPadding = 6.dp,
                    showDivider = true,
                    showThumb = false,
                    selectionIndicator = true,
                    indicatorWidth = 24.dp,
                    indicatorHeight = 3.dp,
                    indicatorOffsetY = 4.dp,
                    indicatorColor = colors.accent,
                    selectionStiffness = 520f,
                ),
                field = FieldRecipe(
                    outlined = true,
                    outlinedRadius = 13.dp,
                ),
                statusPill = StatusPillRecipe(
                    horizontalPadding = 10.dp,
                    dotSpacing = 6.dp,
                    dotSize = 6.dp,
                    labelWeight = FontWeight.Medium,
                    labelLineHeight = 16.sp,
                    labelSoftWrap = false,
                    tintBackgroundAlpha = 0.14f,
                    tintBorderAlpha = 0.35f,
                ),
                buttonPrimary = ButtonRecipe(
                    minHeight = 48.dp,
                    paddingHorizontal = 16.dp,
                    paddingVertical = 12.dp,
                    textStyle = TextStyleRole(14.5.sp, FontWeight.SemiBold),
                    radius = 14.dp,
                    disabledSurface = primaryDisabled,
                    disabledForeground = colors.textMuted,
                    iconSize = 19.dp,
                    gap = 8.dp,
                    loadingSize = 19.dp,
                    loadingMode = ButtonLoadingMode.Inline,
                    fullWidth = true,
                    disabledAlpha = 1f,
                    focusRing = false,
                    pressScale = 0.985f,
                    pressStiffness = 520f,
                ),
                buttonSecondary = ButtonRecipe(
                    minHeight = 48.dp,
                    paddingHorizontal = 16.dp,
                    paddingVertical = 12.dp,
                    textStyle = TextStyleRole(14.sp, FontWeight.Medium),
                    radius = 14.dp,
                    surface = secondarySurface,
                    foreground = colors.textPrimary,
                    disabledForeground = colors.textMuted,
                    iconTint = colors.accent,
                    iconSize = 18.dp,
                    gap = 8.dp,
                    fullWidth = true,
                    disabledAlpha = 1f,
                    focusRing = false,
                    pressScale = 0.985f,
                    pressStiffness = 520f,
                ),
            ),
        )
    }

    private fun colors(dark: Boolean, hc: Boolean): ThemeColors {
        val t = TwelveTTokensGen
        return ThemeColors(
            canvas = pick(dark, t.LightCanvasBg, t.DarkCanvasBg),
            surface = pick(dark, t.LightSurface, t.DarkSurface),
            surfaceAlt = pick(dark, t.LightSurfaceAlt, t.DarkSurfaceAlt),
            surfaceHover = pick(dark, t.LightSurfaceHover, t.DarkSurfaceHover),
            border = border(dark, hc, t.LightBorder, t.DarkBorder, t.HighContrastLightBorder, t.HighContrastDarkBorder),
            controlBorder = border(dark, hc, t.LightControlBorder, t.DarkControlBorder, t.HighContrastLightControlBorder, t.HighContrastDarkControlBorder),
            textPrimary = text(dark, hc, t.LightTextPrimary, t.DarkTextPrimary, t.HighContrastLightTextPrimary, t.HighContrastDarkTextPrimary),
            textSecondary = text(dark, hc, t.LightTextSecondary, t.DarkTextSecondary, t.HighContrastLightTextSecondary, t.HighContrastDarkTextSecondary),
            textMuted = text(dark, hc, t.LightTextMuted, t.DarkTextMuted, t.HighContrastLightTextMuted, t.HighContrastDarkTextMuted),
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
            focusRing = text(dark, hc, t.LightFocusRingSolid, t.DarkFocusRingSolid, t.HighContrastLightFocusRingSolid, t.HighContrastDarkFocusRingSolid),
            divider = border(dark, hc, t.LightDivider, t.DarkDivider, t.HighContrastLightDivider, t.HighContrastDarkDivider),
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
        val t = TwelveTTokensGen
        fun flat(
            fill: Color,
            border: Color,
            borderWidth: androidx.compose.ui.unit.Dp,
            content: Color,
            hoverFill: Color,
            radius: androidx.compose.ui.unit.Dp,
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
                r.md,
            ),
            keycap = flat(
                pick(dark, t.SurfaceKeycapLightFill, t.SurfaceKeycapDarkFill),
                pick(dark, t.SurfaceKeycapLightBorder, t.SurfaceKeycapDarkBorder),
                t.SurfaceKeycapBorderWidth,
                pick(dark, t.SurfaceKeycapLightContent, t.SurfaceKeycapDarkContent),
                pick(dark, t.SurfaceKeycapLightHoverFill, t.SurfaceKeycapDarkHoverFill),
                r.md,
            ),
            danger = flat(
                pick(dark, t.SurfaceDangerLightFill, t.SurfaceDangerDarkFill),
                pick(dark, t.SurfaceDangerLightBorder, t.SurfaceDangerDarkBorder),
                t.SurfaceDangerBorderWidth,
                pick(dark, t.SurfaceDangerLightContent, t.SurfaceDangerDarkContent),
                pick(dark, t.SurfaceDangerLightHoverFill, t.SurfaceDangerDarkHoverFill),
                r.md,
            ),
            dangerSolid = flat(
                pick(dark, t.SurfaceDangerSolidLightFill, t.SurfaceDangerSolidDarkFill),
                pick(dark, t.SurfaceDangerSolidLightBorder, t.SurfaceDangerSolidDarkBorder),
                t.SurfaceDangerSolidBorderWidth,
                pick(dark, t.SurfaceDangerSolidLightContent, t.SurfaceDangerSolidDarkContent),
                pick(dark, t.SurfaceDangerSolidLightHoverFill, t.SurfaceDangerSolidDarkHoverFill),
                r.md,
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
                r.sm,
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

    private fun border(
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

    private fun text(
        dark: Boolean,
        hc: Boolean,
        light: Color,
        darkValue: Color,
        hcLight: Color,
        hcDark: Color,
    ): Color = border(dark, hc, light, darkValue, hcLight, hcDark)
}
