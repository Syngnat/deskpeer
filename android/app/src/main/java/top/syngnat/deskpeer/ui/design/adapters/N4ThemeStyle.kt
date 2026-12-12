package top.syngnat.deskpeer.ui.design.adapters

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.ui.design.MaterialKind
import top.syngnat.deskpeer.ui.design.ShadowStyle
import top.syngnat.deskpeer.ui.design.SurfaceStyle
import top.syngnat.deskpeer.ui.design.ThemeColors
import top.syngnat.deskpeer.ui.design.ThemeRadii
import top.syngnat.deskpeer.ui.design.ThemeSpacing
import top.syngnat.deskpeer.ui.design.ThemeStyle
import top.syngnat.deskpeer.ui.design.ThemeSurfaces
import top.syngnat.deskpeer.ui.design.ThemeText
import top.syngnat.deskpeer.ui.design.ThemeTones
import top.syngnat.deskpeer.ui.design.TextStyleRole
import top.syngnat.deskpeer.ui.design.ToneStyle
import top.syngnat.deskpeer.ui.n4.styles.N4DarkPalette
import top.syngnat.deskpeer.ui.n4.styles.N4LightPalette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

/**
 * Adapter for the ceramic N4 preset. It reads the existing generated N4
 * tokens so colors, chamfers, shadows and typography stay identical to the
 * current N4 kit.
 */
object N4ThemeStyle {
    fun build(dark: Boolean, highContrast: Boolean): ThemeStyle {
        val t = N4TokensGen
        val colors = colors(dark, highContrast)
        val radii = ThemeRadii(t.RadiusXs, t.RadiusSm, t.RadiusMd, t.RadiusLg, t.RadiusXl, t.RadiusPill)
        return ThemeStyle(
            id = t.PRESET_ID,
            dark = dark,
            material = MaterialKind.Ceramic,
            colors = colors,
            text = text(),
            spacing = ThemeSpacing(t.SpaceS1, t.SpaceS2, t.SpaceS3, t.SpaceS4, t.SpaceS6),
            radii = radii,
            surfaces = surfaces(dark, radii),
            tones = tones(dark, colors),
            components = n4ComponentRecipes(dark),
        )
    }

    /** Groove surface with the focus chamfer, used by the shared text field. */
    internal fun focusedGrooveSurface(dark: Boolean): SurfaceStyle {
        val t = N4TokensGen
        val radii = ThemeRadii(t.RadiusXs, t.RadiusSm, t.RadiusMd, t.RadiusLg, t.RadiusXl, t.RadiusPill)
        val palette = if (dark) N4DarkPalette else N4LightPalette
        return groove(dark, radii).copy(
            borderStops = palette.chamferFocus,
            borderWidth = palette.focusWidth,
        )
    }

    private fun colors(dark: Boolean, hc: Boolean): ThemeColors {
        val t = N4TokensGen
        return ThemeColors(
            canvas = pick(dark, t.LightCanvasBg, t.DarkCanvasBg),
            surface = pick(dark, t.SurfaceRaisedCardLightEnd, t.SurfaceRaisedCardDarkEnd),
            surfaceAlt = pick(dark, t.SurfaceListRowIdleLightStart, t.SurfaceListRowIdleDarkStart),
            surfaceHover = pick(dark, t.SurfaceKeycapLightLightEnd, t.SurfaceKeycapLightDarkEnd),
            border = pick(dark, t.LightDivider, t.DarkDivider),
            controlBorder = pick(dark, t.LightDivider, t.DarkDivider),
            textPrimary = adaptive(dark, hc, t.LightTextPrimary, t.DarkTextPrimary, t.HighContrastLightTextPrimary, t.HighContrastDarkTextPrimary),
            textSecondary = adaptive(dark, hc, t.LightTextSecondary, t.DarkTextSecondary, t.HighContrastLightTextSecondary, t.HighContrastDarkTextSecondary),
            textMuted = adaptive(dark, hc, t.LightTextMuted, t.DarkTextMuted, t.HighContrastLightTextMuted, t.HighContrastDarkTextMuted),
            textOnPrimary = pick(dark, t.LightTextOnPrimary, t.DarkTextOnPrimary),
            accent = pick(dark, t.SurfacePrimaryObsidianLightStart, t.SurfacePrimaryObsidianDarkStart),
            accentSoft = pick(dark, t.SurfaceActiveThumbLightStart, t.SurfaceActiveThumbDarkStart),
            accentBorder = pick(dark, t.ChamferFocusRingLightStart, t.ChamferFocusRingDarkStart),
            accentText = pick(dark, t.LightTextOnPrimary, t.DarkTextOnPrimary),
            danger = pick(dark, t.LightDanger, t.DarkDanger),
            dangerSoft = pick(dark, t.LightDangerSoft, t.DarkDangerSoft),
            success = pick(dark, t.LightSuccess, t.DarkSuccess),
            successSoft = pick(dark, t.LightSuccessSoft, t.DarkSuccessSoft),
            warning = pick(dark, t.LightWarning, t.DarkWarning),
            warningSoft = pick(dark, t.LightWarningSoft, t.DarkWarningSoft),
            focusRing = adaptive(dark, hc, t.LightFocusRingSolid, t.DarkFocusRingSolid, t.HighContrastLightFocusRingSolid, t.HighContrastDarkFocusRingSolid),
            divider = pick(dark, t.LightDivider, t.DarkDivider),
            stageBg = pick(dark, t.LightCanvasBg, t.DarkStageBg),
            stageSurface = pick(dark, t.SurfaceHeroCardLightStart, t.DarkStageSurface),
            stageBorder = pick(dark, t.LightDivider, t.DarkStageBorder),
            stageText = pick(dark, t.LightTextPrimary, t.DarkStageText),
            stageMuted = pick(dark, t.LightTextSecondary, t.DarkStageMuted),
            stageAccent = pick(dark, t.LightFocusRingSolid, t.DarkStageAccent),
            stageAccentText = pick(dark, t.LightTextOnPrimary, t.DarkStageBg),
            videoCanvas = t.DarkStageBg,
            keycap = pick(dark, t.SurfaceKeycapLightLightStart, t.SurfaceKeycapLightDarkStart),
            primaryFill = pick(dark, t.SurfacePrimaryObsidianLightStart, t.SurfacePrimaryObsidianDarkStart),
            switchKnob = pick(dark, t.SurfaceActiveThumbLightStart, t.DarkTextMuted),
        )
    }

    private fun text(): ThemeText {
        val t = N4TokensGen
        return ThemeText(
            title = TextStyleRole(t.TextMd, FontWeight(600)),
            body = TextStyleRole(t.TextBase, FontWeight(400)),
            label = TextStyleRole(t.TextSm, FontWeight(500)),
            caption = TextStyleRole(t.TextXs, FontWeight(400)),
            mono = TextStyleRole(t.TextXs, FontWeight(400)),
        )
    }

    private fun tones(dark: Boolean, c: ThemeColors): ThemeTones {
        val t = N4TokensGen
        val successDot = pick(dark, t.LightSuccessIndicator, t.DarkSuccessIndicator)
        return ThemeTones(
            neutral = ToneStyle(pick(dark, t.SurfaceGrooveRecessedLightStart, t.SurfaceGrooveRecessedDarkStart), c.divider, c.textSecondary, c.textMuted),
            success = ToneStyle(c.successSoft, c.success.copy(alpha = 0.28f), c.success, successDot),
            warning = ToneStyle(c.warningSoft, c.warning.copy(alpha = 0.30f), c.warning, c.warning),
            danger = ToneStyle(c.dangerSoft, c.danger.copy(alpha = 0.32f), c.danger, c.danger),
            accent = ToneStyle(pick(dark, t.SurfaceActiveThumbLightStart, t.SurfaceActiveThumbDarkStart), c.focusRing.copy(alpha = 0.35f), c.textPrimary, c.focusRing),
        )
    }

    private fun surfaces(dark: Boolean, r: ThemeRadii): ThemeSurfaces {
        val heroShadows = listOf(
            ShadowStyle(pick(dark, N4TokensGen.ShadowHeroElevation2Light, N4TokensGen.ShadowHeroElevation2Dark), N4TokensGen.ShadowHeroElevation2Y, N4TokensGen.ShadowHeroElevation2Blur),
            ShadowStyle(pick(dark, N4TokensGen.ShadowHeroElevation3Light, N4TokensGen.ShadowHeroElevation3Dark), N4TokensGen.ShadowHeroElevation3Y, N4TokensGen.ShadowHeroElevation3Blur),
        )
        return ThemeSurfaces(
            primary = primary(dark, r),
            keycap = keycap(dark, r),
            danger = danger(dark, r),
            dangerSolid = dangerSolid(dark, r),
            card = card(dark, r),
            hero = hero(dark, r, heroShadows),
            listRow = listRow(dark, r),
            groove = groove(dark, r),
            thumb = thumb(dark, r),
            stage = stage(dark, r),
            modal = modal(dark, r, heroShadows),
        )
    }

    private fun primary(dark: Boolean, r: ThemeRadii): SurfaceStyle {
        val t = N4TokensGen
        return ceramic(
            pick(dark, t.SurfacePrimaryObsidianLightStart, t.SurfacePrimaryObsidianDarkStart),
            pick(dark, t.SurfacePrimaryObsidianLightEnd, t.SurfacePrimaryObsidianDarkEnd),
            chamfer(
                dark,
                listOf(t.ChamferDarkMetallicLightStart, t.ChamferDarkMetallicLightMid, t.ChamferDarkMetallicLightEnd),
                listOf(t.ChamferDarkMetallicDarkStart, t.ChamferDarkMetallicDarkMid, t.ChamferDarkMetallicDarkEnd),
            ),
            t.ChamferDarkMetallicWidth,
            pick(dark, t.LightTextOnPrimary, t.DarkTextOnPrimary),
            r.md,
            shadows = listOf(ShadowStyle(pick(dark, t.ShadowCardElevation2Light, t.ShadowCardElevation2Dark), t.ShadowCardElevation2Y, t.ShadowCardElevation2Blur)),
            specular = pick(dark, t.ShadowCardElevation1Light, t.ShadowCardElevation1Dark),
        )
    }

    private fun keycap(dark: Boolean, r: ThemeRadii): SurfaceStyle {
        val t = N4TokensGen
        return ceramic(
            pick(dark, t.SurfaceKeycapLightLightStart, t.SurfaceKeycapLightDarkStart),
            pick(dark, t.SurfaceKeycapLightLightEnd, t.SurfaceKeycapLightDarkEnd),
            chamfer(
                dark,
                listOf(t.ChamferKeycapLightStart, t.ChamferKeycapLightMid, t.ChamferKeycapLightEnd),
                listOf(t.ChamferKeycapDarkStart, t.ChamferKeycapDarkMid, t.ChamferKeycapDarkEnd),
            ),
            t.ChamferKeycapWidth,
            pick(dark, t.LightTextPrimary, t.DarkTextPrimary),
            r.md,
            hoverBorder = chamfer(
                dark,
                listOf(t.ChamferHoverCardLightStart, t.ChamferHoverCardLightMid, t.ChamferHoverCardLightEnd),
                listOf(t.ChamferHoverCardDarkStart, t.ChamferHoverCardDarkMid, t.ChamferHoverCardDarkEnd),
            ),
            shadows = listOf(ShadowStyle(pick(dark, t.ShadowThumbElevation2Light, t.ShadowThumbElevation2Dark), t.ShadowThumbElevation2Y, t.ShadowThumbElevation2Blur)),
            specular = pick(dark, t.ShadowThumbElevation1Light, t.ShadowThumbElevation1Dark),
        )
    }

    private fun danger(dark: Boolean, r: ThemeRadii): SurfaceStyle {
        val t = N4TokensGen
        val c = pick(dark, t.LightDanger, t.DarkDanger)
        return SurfaceStyle(
            fill = pick(dark, t.LightDangerSoft, t.DarkDangerSoft),
            border = c.copy(alpha = 0.42f),
            borderWidth = 1.dp,
            content = c,
            radius = r.md,
        )
    }

    private fun dangerSolid(dark: Boolean, r: ThemeRadii): SurfaceStyle {
        val t = N4TokensGen
        val c = pick(dark, t.LightDanger, t.DarkDanger)
        return SurfaceStyle(
            fill = c,
            border = c,
            borderWidth = 0.dp,
            content = pick(dark, t.LightTextOnPrimary, t.DarkTextOnPrimary),
            radius = r.md,
        )
    }

    private fun card(dark: Boolean, r: ThemeRadii): SurfaceStyle {
        val t = N4TokensGen
        return ceramic(
            pick(dark, t.SurfaceRaisedCardLightStart, t.SurfaceRaisedCardDarkStart),
            pick(dark, t.SurfaceRaisedCardLightEnd, t.SurfaceRaisedCardDarkEnd),
            chamfer(
                dark,
                listOf(t.ChamferRaisedCardLightStart, t.ChamferRaisedCardLightMid, t.ChamferRaisedCardLightEnd),
                listOf(t.ChamferRaisedCardDarkStart, t.ChamferRaisedCardDarkMid, t.ChamferRaisedCardDarkEnd),
            ),
            t.ChamferRaisedCardWidth,
            pick(dark, t.LightTextPrimary, t.DarkTextPrimary),
            r.lg,
            hoverBorder = chamfer(
                dark,
                listOf(t.ChamferHoverCardLightStart, t.ChamferHoverCardLightMid, t.ChamferHoverCardLightEnd),
                listOf(t.ChamferHoverCardDarkStart, t.ChamferHoverCardDarkMid, t.ChamferHoverCardDarkEnd),
            ),
            shadows = listOf(ShadowStyle(pick(dark, t.ShadowCardElevation2Light, t.ShadowCardElevation2Dark), t.ShadowCardElevation2Y, t.ShadowCardElevation2Blur)),
            specular = pick(dark, t.ShadowCardElevation1Light, t.ShadowCardElevation1Dark),
        )
    }

    private fun hero(dark: Boolean, r: ThemeRadii, shadows: List<ShadowStyle>): SurfaceStyle {
        val t = N4TokensGen
        return ceramic(
            pick(dark, t.SurfaceHeroCardLightStart, t.SurfaceHeroCardDarkStart),
            pick(dark, t.SurfaceHeroCardLightEnd, t.SurfaceHeroCardDarkEnd),
            chamfer(
                dark,
                listOf(t.ChamferHeroCardLightStart, t.ChamferHeroCardLightMid, t.ChamferHeroCardLightEnd),
                listOf(t.ChamferHeroCardDarkStart, t.ChamferHeroCardDarkMid, t.ChamferHeroCardDarkEnd),
            ),
            t.ChamferHeroCardWidth,
            pick(dark, t.LightTextPrimary, t.DarkTextPrimary),
            r.xl,
            shadows = shadows,
            specular = pick(dark, t.ShadowHeroElevation1Light, t.ShadowHeroElevation1Dark),
        )
    }

    private fun listRow(dark: Boolean, r: ThemeRadii): SurfaceStyle {
        val t = N4TokensGen
        return ceramic(
            pick(dark, t.SurfaceListRowIdleLightStart, t.SurfaceListRowIdleDarkStart),
            pick(dark, t.SurfaceListRowIdleLightEnd, t.SurfaceListRowIdleDarkEnd),
            listOf(pick(dark, t.LightDivider, t.DarkDivider)),
            1.dp,
            pick(dark, t.LightTextPrimary, t.DarkTextPrimary),
            r.lg,
            hoverFill = pick(dark, t.SurfaceListRowIdleLightEnd, t.SurfaceListRowIdleDarkEnd),
            hoverBorder = chamfer(
                dark,
                listOf(t.ChamferHoverCardLightStart, t.ChamferHoverCardLightMid, t.ChamferHoverCardLightEnd),
                listOf(t.ChamferHoverCardDarkStart, t.ChamferHoverCardDarkMid, t.ChamferHoverCardDarkEnd),
            ),
        )
    }

    private fun groove(dark: Boolean, r: ThemeRadii): SurfaceStyle {
        val t = N4TokensGen
        return ceramic(
            pick(dark, t.SurfaceGrooveRecessedLightStart, t.SurfaceGrooveRecessedDarkStart),
            pick(dark, t.SurfaceGrooveRecessedLightEnd, t.SurfaceGrooveRecessedDarkEnd),
            chamfer(
                dark,
                listOf(t.ChamferGrooveCutLightStart, t.ChamferGrooveCutLightMid, t.ChamferGrooveCutLightEnd),
                listOf(t.ChamferGrooveCutDarkStart, t.ChamferGrooveCutDarkMid, t.ChamferGrooveCutDarkEnd),
            ),
            t.ChamferGrooveCutWidth,
            pick(dark, t.LightTextPrimary, t.DarkTextPrimary),
            r.md,
            hoverBorder = chamfer(
                dark,
                listOf(t.ChamferHoverCardLightStart, t.ChamferHoverCardLightMid, t.ChamferHoverCardLightEnd),
                listOf(t.ChamferHoverCardDarkStart, t.ChamferHoverCardDarkMid, t.ChamferHoverCardDarkEnd),
            ),
            inset = pick(dark, t.ShadowGrooveInset1Light, t.ShadowGrooveInset1Dark),
        )
    }

    private fun thumb(dark: Boolean, r: ThemeRadii): SurfaceStyle {
        val t = N4TokensGen
        return ceramic(
            pick(dark, t.SurfaceActiveThumbLightStart, t.SurfaceActiveThumbDarkStart),
            pick(dark, t.SurfaceActiveThumbLightEnd, t.SurfaceActiveThumbDarkEnd),
            chamfer(
                dark,
                listOf(t.ChamferActiveThumbLightStart, t.ChamferActiveThumbLightMid, t.ChamferActiveThumbLightEnd),
                listOf(t.ChamferActiveThumbDarkStart, t.ChamferActiveThumbDarkMid, t.ChamferActiveThumbDarkEnd),
            ),
            t.ChamferActiveThumbWidth,
            pick(dark, t.LightTextPrimary, t.DarkTextPrimary),
            r.sm,
            shadows = listOf(ShadowStyle(pick(dark, t.ShadowThumbElevation2Light, t.ShadowThumbElevation2Dark), t.ShadowThumbElevation2Y, t.ShadowThumbElevation2Blur)),
            specular = pick(dark, t.ShadowThumbElevation1Light, t.ShadowThumbElevation1Dark),
        )
    }

    private fun stage(dark: Boolean, r: ThemeRadii): SurfaceStyle {
        val t = N4TokensGen
        return SurfaceStyle(
            fill = pick(dark, t.LightCanvasBg, t.DarkStageBg),
            border = pick(dark, t.LightDivider, t.DarkStageBorder),
            borderWidth = 1.dp,
            content = pick(dark, t.LightTextPrimary, t.DarkStageText),
            radius = r.xl,
        )
    }

    private fun modal(dark: Boolean, r: ThemeRadii, shadows: List<ShadowStyle>): SurfaceStyle {
        val t = N4TokensGen
        return ceramic(
            pick(dark, t.SurfaceHeroCardLightStart, t.SurfaceHeroCardDarkStart),
            pick(dark, t.SurfaceHeroCardLightEnd, t.SurfaceHeroCardDarkEnd),
            chamfer(
                dark,
                listOf(t.ChamferHeroCardLightStart, t.ChamferHeroCardLightMid, t.ChamferHeroCardLightEnd),
                listOf(t.ChamferHeroCardDarkStart, t.ChamferHeroCardDarkMid, t.ChamferHeroCardDarkEnd),
            ),
            t.ChamferHeroCardWidth,
            pick(dark, t.LightTextPrimary, t.DarkTextPrimary),
            r.xl,
            shadows = shadows,
            specular = pick(dark, t.ShadowHeroElevation1Light, t.ShadowHeroElevation1Dark),
        )
    }

    private fun ceramic(
        fill: Color,
        fillEnd: Color,
        border: List<Color>,
        borderWidth: Dp,
        content: Color,
        radius: Dp,
        hoverFill: Color = fill,
        hoverBorder: List<Color> = border,
        shadows: List<ShadowStyle> = emptyList(),
        specular: Color? = null,
        inset: Color? = null,
    ): SurfaceStyle = SurfaceStyle(
        fill = fill,
        fillEnd = fillEnd,
        border = border.first(),
        borderEnd = border.last(),
        borderStops = border,
        borderWidth = borderWidth,
        content = content,
        hoverFill = hoverFill,
        hoverFillEnd = fillEnd,
        hoverBorder = hoverBorder.first(),
        hoverBorderEnd = hoverBorder.last(),
        hoverBorderStops = hoverBorder,
        radius = radius,
        shadows = shadows,
        insetShadow = inset,
        specular = specular,
    )

    private fun chamfer(dark: Boolean, light: List<Color>, darkValue: List<Color>): List<Color> =
        if (dark) darkValue else light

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
