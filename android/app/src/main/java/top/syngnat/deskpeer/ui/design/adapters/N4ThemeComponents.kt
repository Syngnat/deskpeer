package top.syngnat.deskpeer.ui.design.adapters

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.ui.design.BottomBarRecipe
import top.syngnat.deskpeer.ui.design.ButtonRecipe
import top.syngnat.deskpeer.ui.design.FieldRecipe
import top.syngnat.deskpeer.ui.design.SectionLabelRecipe
import top.syngnat.deskpeer.ui.design.SegmentedRecipe
import top.syngnat.deskpeer.ui.design.ShadowStyle
import top.syngnat.deskpeer.ui.design.SliderRecipe
import top.syngnat.deskpeer.ui.design.StatusPillRecipe
import top.syngnat.deskpeer.ui.design.SurfaceStyle
import top.syngnat.deskpeer.ui.design.TextStyleRole
import top.syngnat.deskpeer.ui.design.ThemeComponentRecipes
import top.syngnat.deskpeer.ui.design.ToggleRowRecipe
import top.syngnat.deskpeer.ui.design.ToggleSwitchRecipe
import top.syngnat.deskpeer.ui.design.components.SliderStyle
import top.syngnat.deskpeer.ui.design.components.ToggleVariant
import top.syngnat.deskpeer.ui.n4.motion.N4MotionTokensGen
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

/** N4 ceramic button and section-label recipes, mirroring the legacy kit. */
internal fun n4ComponentRecipes(dark: Boolean): ThemeComponentRecipes {
    val t = N4TokensGen
    val pressedShadow = listOf(
        ShadowStyle(
            color = pick(dark, t.ShadowCardElevation2Light, t.ShadowCardElevation2Dark),
            offsetY = 1.dp,
            blur = 4.dp,
        ),
    )
    val primary = ButtonRecipe(
        minHeight = 48.dp,
        paddingHorizontal = t.SpaceS4,
        paddingVertical = t.SpaceS3,
        textStyle = TextStyleRole(t.TextBase, FontWeight.SemiBold),
        iconSize = 18.dp,
        gap = t.SpaceS2,
        loadingSize = 18.dp,
        fullWidth = true,
        disabledAlpha = N4MotionTokensGen.DISABLED_OPACITY,
        focusRing = false,
        pressScale = N4MotionTokensGen.PRESS_SCALE,
        pressDip = 1.5.dp,
        pressStiffness = N4MotionTokensGen.SNAPPY_STIFFNESS,
        hapticOnClick = true,
        pressedShadows = pressedShadow,
        hideShadowsWhenDisabled = true,
    )
    val secondary = ButtonRecipe(
        minHeight = 46.dp,
        paddingHorizontal = t.SpaceS4,
        paddingVertical = t.SpaceS3,
        textStyle = TextStyleRole(t.TextBase, FontWeight.SemiBold),
        iconSize = 17.dp,
        gap = t.SpaceS2,
        fullWidth = true,
        disabledAlpha = N4MotionTokensGen.DISABLED_OPACITY,
        focusRing = false,
        pressScale = N4MotionTokensGen.PRESS_SCALE,
        pressDip = 1.5.dp,
        pressStiffness = N4MotionTokensGen.SNAPPY_STIFFNESS,
    )
    val divider = pick(dark, t.LightDivider, t.DarkDivider)
    val textOnPrimary = pick(dark, t.LightTextOnPrimary, t.DarkTextOnPrimary)
    val textPrimary = pick(dark, t.LightTextPrimary, t.DarkTextPrimary)
    val thumbStart = pick(dark, t.SurfaceActiveThumbLightStart, t.SurfaceActiveThumbDarkStart)
    val toggleKnobShadow = ShadowStyle(
        color = pick(dark, t.ShadowThumbElevation2Light, t.ShadowThumbElevation2Dark),
        offsetY = 1.dp,
        blur = 3.dp,
    )
    fun toggle(
        on: SurfaceStyle,
        off: SurfaceStyle,
        knobOn: Color,
        knobOff: Color,
        knobBorderOff: Color,
    ) = ToggleSwitchRecipe(
        onSurface = on,
        offSurface = off,
        knobOnColor = knobOn,
        knobOffColor = knobOff,
        knobBorderOnColor = Color.Transparent,
        knobBorderOffColor = knobBorderOff,
        knobShadow = toggleKnobShadow,
        trackStiffness = N4MotionTokensGen.SNAPPY_STIFFNESS,
        colorDurationMillis = N4MotionTokensGen.FEEDBACK_MS,
        reducedColorDurationMillis = N4MotionTokensGen.REDUCED_FADE_MS,
        disabledAlpha = N4MotionTokensGen.DISABLED_OPACITY,
        focusRing = false,
        hapticOnToggle = true,
    )
    val standardToggle = toggle(
        on = SurfaceStyle(
            fill = pick(dark, t.SurfacePrimaryObsidianLightStart, t.SurfacePrimaryObsidianDarkStart),
            border = pick(dark, t.ChamferDarkMetallicLightStart, t.ChamferDarkMetallicDarkStart),
            borderWidth = 1.dp,
            content = textOnPrimary,
            radius = t.RadiusPill,
        ),
        off = SurfaceStyle(
            fill = pick(dark, t.SurfaceGrooveRecessedLightStart, t.SurfaceGrooveRecessedDarkStart),
            border = divider,
            borderWidth = 1.dp,
            content = textPrimary,
            radius = t.RadiusPill,
            insetShadow = pick(dark, t.ShadowGrooveInset1Light, t.ShadowGrooveInset1Dark),
        ),
        knobOn = textOnPrimary,
        knobOff = thumbStart,
        knobBorderOff = divider,
    )
    val stageToggle = toggle(
        on = SurfaceStyle(
            fill = pick(dark, t.LightFocusRingSolid, t.DarkStageAccent),
            border = pick(dark, t.LightFocusRingSolid, t.DarkStageAccent),
            borderWidth = 1.dp,
            content = textOnPrimary,
            radius = t.RadiusPill,
        ),
        off = SurfaceStyle(
            fill = pick(dark, t.SurfaceGrooveRecessedLightStart, t.DarkStageRaised),
            border = pick(dark, t.LightDivider, t.DarkStageBorder),
            borderWidth = 1.dp,
            content = textPrimary,
            radius = t.RadiusPill,
        ),
        knobOn = pick(dark, t.LightTextOnPrimary, t.DarkStageBg),
        knobOff = if (dark) t.DarkStageText else thumbStart,
        knobBorderOff = if (dark) Color.Transparent else divider,
    )
    val cardDrop = pick(dark, t.ShadowCardElevation2Light, t.ShadowCardElevation2Dark)
    fun slider(
        trackFill: Color,
        trackBorder: Color,
        activeFill: Color,
        notchColor: Color,
        thumbFill: Color,
        thumbBorder: Color,
    ) = SliderRecipe(
        style = SliderStyle(
            height = 36.dp,
            trackHeight = 6.dp,
            horizontalPadding = 12.dp,
            trackFill = trackFill,
            trackBorder = trackBorder,
            trackBorderWidth = 1.dp,
            activeFill = activeFill,
            notchColor = notchColor,
            thumbFill = thumbFill,
            thumbBorder = thumbBorder,
            thumbBorderWidth = 2.dp,
            thumbShadow = ShadowStyle(color = cardDrop, offsetY = 1.5.dp, spread = 1.5.dp, blur = 0.dp),
            thumbRestRadius = 9.dp,
            thumbActiveRadius = 11.dp,
        ),
        thumbStiffness = N4MotionTokensGen.SNAPPY_STIFFNESS,
    )
    val standardSlider = slider(
        trackFill = pick(dark, t.SurfaceGrooveRecessedLightStart, t.SurfaceGrooveRecessedDarkStart),
        trackBorder = divider,
        activeFill = pick(dark, t.SurfacePrimaryObsidianLightStart, t.SurfacePrimaryObsidianDarkStart),
        notchColor = pick(dark, t.LightTextMuted, t.DarkTextMuted),
        thumbFill = thumbStart,
        thumbBorder = pick(dark, t.LightFocusRingSolid, t.DarkFocusRingSolid),
    )
    val stageSlider = slider(
        trackFill = pick(dark, t.SurfaceGrooveRecessedLightStart, t.DarkStageRaised),
        trackBorder = pick(dark, t.LightDivider, t.DarkStageBorder),
        activeFill = pick(dark, t.LightFocusRingSolid, t.DarkStageAccent),
        notchColor = pick(dark, t.LightTextSecondary, t.DarkStageMuted),
        thumbFill = if (dark) t.DarkStageText else thumbStart,
        thumbBorder = pick(dark, t.LightFocusRingSolid, t.DarkStageAccent),
    )
    val heroChamfer = if (dark) {
        listOf(t.ChamferHeroCardDarkStart, t.ChamferHeroCardDarkMid, t.ChamferHeroCardDarkEnd)
    } else {
        listOf(t.ChamferHeroCardLightStart, t.ChamferHeroCardLightMid, t.ChamferHeroCardLightEnd)
    }
    val thumbChamfer = if (dark) {
        listOf(t.ChamferActiveThumbDarkStart, t.ChamferActiveThumbDarkMid, t.ChamferActiveThumbDarkEnd)
    } else {
        listOf(t.ChamferActiveThumbLightStart, t.ChamferActiveThumbLightMid, t.ChamferActiveThumbLightEnd)
    }
    val bottomBar = BottomBarRecipe(
        floating = true,
        height = 60.dp,
        containerStyle = SurfaceStyle(
            fill = pick(dark, t.SurfaceHeroCardLightStart, t.SurfaceHeroCardDarkStart),
            fillEnd = pick(dark, t.SurfaceHeroCardLightEnd, t.SurfaceHeroCardDarkEnd),
            border = heroChamfer.first(),
            borderStops = heroChamfer,
            borderWidth = t.ChamferHeroCardWidth,
            content = textPrimary,
            radius = t.RadiusXl,
            shadows = listOf(
                ShadowStyle(
                    pick(dark, t.ShadowHeroElevation3Light, t.ShadowHeroElevation3Dark),
                    offsetY = 4.dp,
                    blur = 14.dp,
                ),
            ),
            specular = pick(dark, t.ShadowHeroElevation1Light, t.ShadowHeroElevation1Dark),
        ),
        thumbStyle = SurfaceStyle(
            fill = pick(dark, t.SurfaceActiveThumbLightStart, t.SurfaceActiveThumbDarkStart),
            fillEnd = pick(dark, t.SurfaceActiveThumbLightEnd, t.SurfaceActiveThumbDarkEnd),
            border = thumbChamfer.first(),
            borderStops = thumbChamfer,
            borderWidth = t.ChamferActiveThumbWidth,
            content = textPrimary,
            radius = t.RadiusLg,
            shadows = listOf(
                ShadowStyle(
                    pick(dark, t.ShadowThumbElevation2Light, t.ShadowThumbElevation2Dark),
                    offsetY = t.ShadowThumbElevation2Y,
                    blur = t.ShadowThumbElevation2Blur,
                ),
            ),
            specular = pick(dark, t.ShadowThumbElevation1Light, t.ShadowThumbElevation1Dark),
        ),
        selectedColor = textPrimary,
        inactiveColor = pick(dark, t.LightTextMuted, t.DarkTextMuted),
        iconSize = 19.dp,
        labelStyle = TextStyleRole(t.TextXs, FontWeight.SemiBold),
        selectedLabelWeight = FontWeight.SemiBold,
        unselectedLabelWeight = FontWeight.SemiBold,
        itemPaddingVertical = 0.dp,
        contentPadding = 5.dp,
        selectionStiffness = N4MotionTokensGen.SNAPPY_STIFFNESS,
        hapticOnSelect = true,
    )
    return ThemeComponentRecipes(
        buttonPrimary = primary,
        buttonSecondary = secondary,
        buttonDanger = secondary,
        sectionLabel = SectionLabelRecipe(
            textStyle = TextStyleRole(t.TextXs, FontWeight.SemiBold),
            paddingBottom = t.SpaceS2,
        ),
        statusPill = StatusPillRecipe(
            horizontalPadding = t.SpaceS3,
            dotSpacing = 6.dp,
            dotSize = 7.dp,
            labelWeight = FontWeight.SemiBold,
            borderForegroundAlpha = 0.22f,
        ),
        segmented = SegmentedRecipe(
            height = 44.dp,
            inactiveColor = pick(dark, t.LightTextMuted, t.DarkTextMuted),
            selectionStiffness = N4MotionTokensGen.SNAPPY_STIFFNESS,
            hapticOnSelect = true,
        ),
        field = FieldRecipe(
            minHeight = 0.dp,
            labelGap = 5.dp,
            labelPaddingStart = 2.dp,
            contentPaddingVertical = 11.dp,
            errorBorderWidth = t.ChamferFocusRingWidth,
            disabledTextColor = pick(dark, t.LightTextMuted, t.DarkTextMuted),
            focusedSurface = N4ThemeStyle.focusedGrooveSurface(dark),
            placeholderFromLabel = true,
            blankLabelAsNull = true,
        ),
        toggleSwitch = standardToggle,
        toggleSwitchStage = stageToggle,
        toggleRow = ToggleRowRecipe(
            showSurface = false,
            paddingHorizontal = 0.dp,
            titleStyle = TextStyleRole(t.TextBase, FontWeight.Medium),
            subtitleStyle = TextStyleRole(t.TextXs, FontWeight.Normal),
            switchVariant = ToggleVariant.Standard,
        ),
        slider = standardSlider,
        sliderStage = stageSlider,
        bottomBar = bottomBar,
    )
}

private fun pick(dark: Boolean, light: androidx.compose.ui.graphics.Color, darkValue: androidx.compose.ui.graphics.Color) =
    if (dark) darkValue else light
