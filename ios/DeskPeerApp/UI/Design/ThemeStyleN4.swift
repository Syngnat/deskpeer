import SwiftUI

extension DeskPeerThemeStyle {
    private static let cachedN4Light = makeN4(dark: false, highContrast: false)
    private static let cachedN4Dark = makeN4(dark: true, highContrast: false)
    private static let cachedN4LightHighContrast = makeN4(dark: false, highContrast: true)
    private static let cachedN4DarkHighContrast = makeN4(dark: true, highContrast: true)

    static func n4(dark: Bool, highContrast: Bool) -> DeskPeerThemeStyle {
        switch (dark, highContrast) {
        case (false, false): return cachedN4Light
        case (true, false): return cachedN4Dark
        case (false, true): return cachedN4LightHighContrast
        case (true, true): return cachedN4DarkHighContrast
        }
    }

    private static func makeN4(dark: Bool, highContrast: Bool) -> DeskPeerThemeStyle {
        let colors = n4Colors(dark: dark, highContrast: highContrast)
        return DeskPeerThemeStyle(
            id: "n4",
            dark: dark,
            material: .ceramic,
            colors: colors,
            text: DeskPeerThemeTokens.textStyles(
                title: N4TokensGen.textLg,
                titleWeight: 600,
                body: N4TokensGen.textBase,
                bodyWeight: 400,
                label: N4TokensGen.textSm,
                labelWeight: 600,
                caption: N4TokensGen.textXs,
                captionWeight: 400,
                mono: N4TokensGen.textXs,
                monoWeight: 400
            ),
            spacing: DeskPeerSpacing(
                xs: N4TokensGen.spaceS1,
                sm: N4TokensGen.spaceS2,
                md: N4TokensGen.spaceS3,
                lg: N4TokensGen.spaceS4,
                xl: N4TokensGen.spaceS6
            ),
            radii: DeskPeerRadii(
                xs: N4TokensGen.radiusXs,
                sm: N4TokensGen.radiusSm,
                md: N4TokensGen.radiusMd,
                lg: N4TokensGen.radiusLg,
                xl: N4TokensGen.radiusXl,
                pill: N4TokensGen.radiusPill
            ),
            surfaces: n4Surfaces(dark: dark, colors: colors),
            selectedRowSurface: n4ThumbSurface(dark: dark, colors: colors),
            tones: DeskPeerThemeTokens.tones(colors: colors),
            recipes: n4Recipes(dark: dark)
        )
    }

    private static func n4Colors(dark: Bool, highContrast: Bool) -> DeskPeerThemeColors {
        let primaryStart = pick(dark, N4TokensGen.surfacePrimaryObsidianLightStart, N4TokensGen.surfacePrimaryObsidianDarkStart)
        let thumbStart = pick(dark, N4TokensGen.surfaceActiveThumbLightStart, N4TokensGen.surfaceActiveThumbDarkStart)
        let focusRing = highContrast
            ? pick(dark, N4TokensGen.highContrastLightFocusRingSolid, N4TokensGen.highContrastDarkFocusRingSolid)
            : pick(dark, N4TokensGen.lightFocusRingSolid, N4TokensGen.darkFocusRingSolid)
        let textPrimary = highContrast
            ? pick(dark, N4TokensGen.highContrastLightTextPrimary, N4TokensGen.highContrastDarkTextPrimary)
            : pick(dark, N4TokensGen.lightTextPrimary, N4TokensGen.darkTextPrimary)
        let textSecondary = highContrast
            ? pick(dark, N4TokensGen.highContrastLightTextSecondary, N4TokensGen.highContrastDarkTextSecondary)
            : pick(dark, N4TokensGen.lightTextSecondary, N4TokensGen.darkTextSecondary)
        let textMuted = highContrast
            ? pick(dark, N4TokensGen.highContrastLightTextMuted, N4TokensGen.highContrastDarkTextMuted)
            : pick(dark, N4TokensGen.lightTextMuted, N4TokensGen.darkTextMuted)
        let textOnPrimary = pick(dark, N4TokensGen.lightTextOnPrimary, N4TokensGen.darkTextOnPrimary)
        return DeskPeerThemeColors(
            canvas: pick(dark, N4TokensGen.lightCanvasBg, N4TokensGen.darkCanvasBg),
            surface: pick(dark, N4TokensGen.surfaceRaisedCardLightEnd, N4TokensGen.surfaceRaisedCardDarkEnd),
            surfaceAlt: pick(dark, N4TokensGen.surfaceListRowIdleLightStart, N4TokensGen.surfaceListRowIdleDarkStart),
            surfaceHover: pick(dark, N4TokensGen.surfaceKeycapLightLightEnd, N4TokensGen.surfaceKeycapLightDarkEnd),
            border: pick(dark, N4TokensGen.lightDivider, N4TokensGen.darkDivider),
            controlBorder: pick(dark, N4TokensGen.lightDivider, N4TokensGen.darkDivider),
            textPrimary: textPrimary,
            textSecondary: textSecondary,
            textMuted: textMuted,
            textOnPrimary: textOnPrimary,
            accent: primaryStart,
            accentSoft: thumbStart,
            accentBorder: focusRing,
            accentText: textOnPrimary,
            danger: pick(dark, N4TokensGen.lightDanger, N4TokensGen.darkDanger),
            dangerSoft: pick(dark, N4TokensGen.lightDangerSoft, N4TokensGen.darkDangerSoft),
            success: pick(dark, N4TokensGen.lightSuccess, N4TokensGen.darkSuccess),
            successSoft: pick(dark, N4TokensGen.lightSuccessSoft, N4TokensGen.darkSuccessSoft),
            warning: pick(dark, N4TokensGen.lightWarning, N4TokensGen.darkWarning),
            warningSoft: pick(dark, N4TokensGen.lightWarningSoft, N4TokensGen.darkWarningSoft),
            focusRing: focusRing,
            divider: pick(dark, N4TokensGen.lightDivider, N4TokensGen.darkDivider),
            stageBg: dark ? N4TokensGen.darkStageBg : N4TokensGen.lightCanvasBg,
            stageSurface: dark ? N4TokensGen.darkStageSurface : N4TokensGen.surfaceHeroCardLightStart,
            stageBorder: dark ? N4TokensGen.darkStageBorder : N4TokensGen.lightDivider,
            stageText: dark ? N4TokensGen.darkStageText : textPrimary,
            stageMuted: dark ? N4TokensGen.darkStageMuted : textSecondary,
            stageAccent: dark ? N4TokensGen.darkStageAccent : focusRing,
            stageAccentText: dark ? N4TokensGen.darkStageBg : textOnPrimary,
            videoCanvas: N4TokensGen.darkStageBg,
            keycap: pick(dark, N4TokensGen.surfaceKeycapLightLightEnd, N4TokensGen.surfaceKeycapLightDarkEnd),
            primaryFill: primaryStart,
            switchKnob: thumbStart
        )
    }

    private static func n4Surfaces(
        dark: Bool,
        colors: DeskPeerThemeColors
    ) -> [DeskPeerSurfaceRole: DeskPeerSurfaceStyle] {
        let heroStart = pick(dark, N4TokensGen.surfaceHeroCardLightStart, N4TokensGen.surfaceHeroCardDarkStart)
        let heroEnd = pick(dark, N4TokensGen.surfaceHeroCardLightEnd, N4TokensGen.surfaceHeroCardDarkEnd)
        let raisedStart = pick(dark, N4TokensGen.surfaceRaisedCardLightStart, N4TokensGen.surfaceRaisedCardDarkStart)
        let raisedEnd = pick(dark, N4TokensGen.surfaceRaisedCardLightEnd, N4TokensGen.surfaceRaisedCardDarkEnd)
        let grooveStart = pick(dark, N4TokensGen.surfaceGrooveRecessedLightStart, N4TokensGen.surfaceGrooveRecessedDarkStart)
        let grooveEnd = pick(dark, N4TokensGen.surfaceGrooveRecessedLightEnd, N4TokensGen.surfaceGrooveRecessedDarkEnd)
        let keycapStart = pick(dark, N4TokensGen.surfaceKeycapLightLightStart, N4TokensGen.surfaceKeycapLightDarkStart)
        let keycapEnd = pick(dark, N4TokensGen.surfaceKeycapLightLightEnd, N4TokensGen.surfaceKeycapLightDarkEnd)
        let primaryStart = pick(dark, N4TokensGen.surfacePrimaryObsidianLightStart, N4TokensGen.surfacePrimaryObsidianDarkStart)
        let primaryEnd = pick(dark, N4TokensGen.surfacePrimaryObsidianLightEnd, N4TokensGen.surfacePrimaryObsidianDarkEnd)
        let listStart = pick(dark, N4TokensGen.surfaceListRowIdleLightStart, N4TokensGen.surfaceListRowIdleDarkStart)
        let listEnd = pick(dark, N4TokensGen.surfaceListRowIdleLightEnd, N4TokensGen.surfaceListRowIdleDarkEnd)
        let chamferHero = pickChamfer(
            dark,
            N4TokensGen.chamferHeroCardLightStart, N4TokensGen.chamferHeroCardLightMid, N4TokensGen.chamferHeroCardLightEnd,
            N4TokensGen.chamferHeroCardDarkStart, N4TokensGen.chamferHeroCardDarkMid, N4TokensGen.chamferHeroCardDarkEnd
        )
        let chamferRaised = pickChamfer(
            dark,
            N4TokensGen.chamferRaisedCardLightStart, N4TokensGen.chamferRaisedCardLightMid, N4TokensGen.chamferRaisedCardLightEnd,
            N4TokensGen.chamferRaisedCardDarkStart, N4TokensGen.chamferRaisedCardDarkMid, N4TokensGen.chamferRaisedCardDarkEnd
        )
        let chamferGroove = pickChamfer(
            dark,
            N4TokensGen.chamferGrooveCutLightStart, N4TokensGen.chamferGrooveCutLightMid, N4TokensGen.chamferGrooveCutLightEnd,
            N4TokensGen.chamferGrooveCutDarkStart, N4TokensGen.chamferGrooveCutDarkMid, N4TokensGen.chamferGrooveCutDarkEnd
        )
        let chamferKeycap = pickChamfer(
            dark,
            N4TokensGen.chamferKeycapLightStart, N4TokensGen.chamferKeycapLightMid, N4TokensGen.chamferKeycapLightEnd,
            N4TokensGen.chamferKeycapDarkStart, N4TokensGen.chamferKeycapDarkMid, N4TokensGen.chamferKeycapDarkEnd
        )
        let chamferPrimary = pickChamfer(
            dark,
            N4TokensGen.chamferDarkMetallicLightStart, N4TokensGen.chamferDarkMetallicLightMid, N4TokensGen.chamferDarkMetallicLightEnd,
            N4TokensGen.chamferDarkMetallicDarkStart, N4TokensGen.chamferDarkMetallicDarkMid, N4TokensGen.chamferDarkMetallicDarkEnd
        )
        let chamferFocus = pickChamfer(
            dark,
            N4TokensGen.chamferFocusRingLightStart, N4TokensGen.chamferFocusRingLightMid, N4TokensGen.chamferFocusRingLightEnd,
            N4TokensGen.chamferFocusRingDarkStart, N4TokensGen.chamferFocusRingDarkMid, N4TokensGen.chamferFocusRingDarkEnd
        )
        let chamferStage = pickChamfer(
            dark,
            N4TokensGen.chamferRaisedCardLightStart, N4TokensGen.chamferRaisedCardLightMid, N4TokensGen.chamferRaisedCardLightEnd,
            N4TokensGen.chamferStageRimDarkStart, N4TokensGen.chamferStageRimDarkMid, N4TokensGen.chamferStageRimDarkEnd
        )
        let cardSpecular = pick(dark, N4TokensGen.shadowCardElevation1Light, N4TokensGen.shadowCardElevation1Dark)
        let cardDrop = pick(dark, N4TokensGen.shadowCardElevation2Light, N4TokensGen.shadowCardElevation2Dark)
        let heroSpecular = pick(dark, N4TokensGen.shadowHeroElevation1Light, N4TokensGen.shadowHeroElevation1Dark)
        let heroDropFar = pick(dark, N4TokensGen.shadowHeroElevation2Light, N4TokensGen.shadowHeroElevation2Dark)
        let heroDropNear = pick(dark, N4TokensGen.shadowHeroElevation3Light, N4TokensGen.shadowHeroElevation3Dark)
        let thumbDrop = pick(dark, N4TokensGen.shadowThumbElevation2Light, N4TokensGen.shadowThumbElevation2Dark)
        let grooveInset = pick(dark, N4TokensGen.shadowGrooveInset1Light, N4TokensGen.shadowGrooveInset1Dark)
        let hero = DeskPeerSurfaceStyle(
            gradient: [heroStart, heroEnd],
            borderGradient: chamferHero,
            borderWidth: N4TokensGen.chamferHeroCardWidth,
            content: colors.textPrimary,
            shadow: DeskPeerThemeTokens.shadow(
                heroDropFar,
                radius: N4TokensGen.shadowHeroElevation2Blur * 0.5,
                y: N4TokensGen.shadowHeroElevation2Y
            ),
            farShadow: DeskPeerThemeTokens.shadow(
                heroDropNear,
                radius: N4TokensGen.shadowHeroElevation3Blur * 0.5,
                y: N4TokensGen.shadowHeroElevation3Y
            ),
            highlight: .fade(color: heroSpecular, margin: 16)
        )
        return [
            .primary: DeskPeerSurfaceStyle(
                gradient: [primaryStart, primaryEnd],
                borderGradient: chamferPrimary,
                borderWidth: N4TokensGen.chamferDarkMetallicWidth,
                content: colors.textOnPrimary,
                shadow: DeskPeerThemeTokens.shadow(cardDrop, radius: 6, y: 3),
                highlight: .solid(color: cardSpecular, margin: 14)
            ),
            .keycap: DeskPeerSurfaceStyle(
                gradient: [keycapStart, keycapEnd],
                borderGradient: chamferKeycap,
                borderWidth: N4TokensGen.chamferKeycapWidth,
                content: colors.textPrimary,
                shadow: DeskPeerThemeTokens.shadow(thumbDrop, radius: 2, y: 1)
            ),
            .danger: DeskPeerSurfaceStyle(
                fill: colors.dangerSoft,
                border: colors.danger.opacity(0.45),
                borderWidth: 1,
                content: colors.danger
            ),
            .dangerSolid: DeskPeerSurfaceStyle(
                fill: colors.danger,
                border: colors.danger,
                borderWidth: 1,
                content: colors.textOnPrimary
            ),
            .card: DeskPeerSurfaceStyle(
                gradient: [raisedStart, raisedEnd],
                borderGradient: chamferRaised,
                borderWidth: N4TokensGen.chamferRaisedCardWidth,
                content: colors.textPrimary,
                shadow: DeskPeerThemeTokens.shadow(
                    cardDrop,
                    radius: N4TokensGen.shadowCardElevation2Blur * 0.5,
                    y: N4TokensGen.shadowCardElevation2Y
                ),
                highlight: .fade(color: cardSpecular, margin: 14)
            ),
            .hero: hero,
            .listRow: DeskPeerSurfaceStyle(
                gradient: [listStart, listEnd],
                border: colors.divider,
                borderWidth: 1,
                content: colors.textPrimary,
                hoverFill: listEnd
            ),
            .groove: DeskPeerSurfaceStyle(
                gradient: [grooveStart, grooveEnd],
                borderGradient: chamferGroove,
                borderWidth: N4TokensGen.chamferGrooveCutWidth,
                focusBorderGradient: chamferFocus,
                content: colors.textPrimary,
                insetTop: DeskPeerInsetTop(color: grooveInset, height: 5)
            ),
            .thumb: n4ThumbSurface(dark: dark, colors: colors),
            .stage: DeskPeerSurfaceStyle(
                fill: colors.stageSurface,
                borderGradient: chamferStage,
                borderWidth: N4TokensGen.chamferStageRimWidth,
                content: colors.stageText
            ),
            .modal: hero,
        ]
    }

    private static func n4ThumbSurface(dark: Bool, colors: DeskPeerThemeColors) -> DeskPeerSurfaceStyle {
        let thumbStart = pick(dark, N4TokensGen.surfaceActiveThumbLightStart, N4TokensGen.surfaceActiveThumbDarkStart)
        let thumbEnd = pick(dark, N4TokensGen.surfaceActiveThumbLightEnd, N4TokensGen.surfaceActiveThumbDarkEnd)
        let chamferThumb = pickChamfer(
            dark,
            N4TokensGen.chamferActiveThumbLightStart, N4TokensGen.chamferActiveThumbLightMid, N4TokensGen.chamferActiveThumbLightEnd,
            N4TokensGen.chamferActiveThumbDarkStart, N4TokensGen.chamferActiveThumbDarkMid, N4TokensGen.chamferActiveThumbDarkEnd
        )
        let thumbDrop = pick(dark, N4TokensGen.shadowThumbElevation2Light, N4TokensGen.shadowThumbElevation2Dark)
        return DeskPeerSurfaceStyle(
            gradient: [thumbStart, thumbEnd],
            borderGradient: chamferThumb,
            borderWidth: N4TokensGen.chamferActiveThumbWidth,
            content: colors.textPrimary,
            shadow: DeskPeerThemeTokens.shadow(thumbDrop, radius: 2.5, y: 1)
        )
    }

    private static func pick(_ dark: Bool, _ light: Color, _ darkColor: Color) -> Color {
        dark ? darkColor : light
    }

    private static func pickChamfer(
        _ dark: Bool,
        _ lightStart: Color,
        _ lightMid: Color,
        _ lightEnd: Color,
        _ darkStart: Color,
        _ darkMid: Color,
        _ darkEnd: Color
    ) -> [Color] {
        dark ? [darkStart, darkMid, darkEnd] : [lightStart, lightMid, lightEnd]
    }
}
