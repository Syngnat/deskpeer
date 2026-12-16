import SwiftUI

extension DeskPeerThemeStyle {
    private static let cachedTwelveTLight = makeTwelveT(dark: false, highContrast: false)
    private static let cachedTwelveTDark = makeTwelveT(dark: true, highContrast: false)
    private static let cachedTwelveTLightHighContrast = makeTwelveT(dark: false, highContrast: true)
    private static let cachedTwelveTDarkHighContrast = makeTwelveT(dark: true, highContrast: true)

    static func twelveT(dark: Bool, highContrast: Bool) -> DeskPeerThemeStyle {
        switch (dark, highContrast) {
        case (false, false): return cachedTwelveTLight
        case (true, false): return cachedTwelveTDark
        case (false, true): return cachedTwelveTLightHighContrast
        case (true, true): return cachedTwelveTDarkHighContrast
        }
    }

    private static func makeTwelveT(dark: Bool, highContrast: Bool) -> DeskPeerThemeStyle {
        let colors = twelveTColors(dark: dark, highContrast: highContrast)
        return DeskPeerThemeStyle(
            id: "12t",
            dark: dark,
            material: .flat,
            colors: colors,
            text: DeskPeerThemeTokens.textStyles(
                title: TwelveTTokensGen.textTitle,
                titleWeight: TwelveTTokensGen.textTitleWeight,
                body: TwelveTTokensGen.textBody,
                bodyWeight: TwelveTTokensGen.textBodyWeight,
                label: TwelveTTokensGen.textLabel,
                labelWeight: TwelveTTokensGen.textLabelWeight,
                caption: TwelveTTokensGen.textCaption,
                captionWeight: TwelveTTokensGen.textCaptionWeight,
                mono: TwelveTTokensGen.textMono,
                monoWeight: TwelveTTokensGen.textMonoWeight
            ),
            spacing: DeskPeerSpacing(
                xs: TwelveTTokensGen.spaceXS,
                sm: TwelveTTokensGen.spaceSM,
                md: TwelveTTokensGen.spaceMD,
                lg: TwelveTTokensGen.spaceLG,
                xl: TwelveTTokensGen.spaceXL
            ),
            radii: DeskPeerRadii(
                xs: TwelveTTokensGen.radiusXs,
                sm: TwelveTTokensGen.radiusSm,
                md: TwelveTTokensGen.radiusMd,
                lg: TwelveTTokensGen.radiusLg,
                xl: TwelveTTokensGen.radiusXl,
                pill: TwelveTTokensGen.radiusPill
            ),
            surfaces: twelveTSurfaces(dark: dark, colors: colors),
            selectedRowSurface: DeskPeerSurfaceStyle(
                fill: colors.accentSoft,
                border: colors.accentBorder,
                borderWidth: 1,
                content: colors.textPrimary
            ),
            tones: DeskPeerThemeTokens.tones(colors: colors),
            recipes: twelveTRecipes(colors: colors)
        )
    }

    private static func twelveTColors(dark: Bool, highContrast: Bool) -> DeskPeerThemeColors {
        DeskPeerThemeColors(
            canvas: pick(dark, TwelveTTokensGen.lightCanvasBg, TwelveTTokensGen.darkCanvasBg),
            surface: pick(dark, TwelveTTokensGen.lightSurface, TwelveTTokensGen.darkSurface),
            surfaceAlt: pick(dark, TwelveTTokensGen.lightSurfaceAlt, TwelveTTokensGen.darkSurfaceAlt),
            surfaceHover: pick(dark, TwelveTTokensGen.lightSurfaceHover, TwelveTTokensGen.darkSurfaceHover),
            border: highContrast
                ? pick(dark, TwelveTTokensGen.highContrastLightBorder, TwelveTTokensGen.highContrastDarkBorder)
                : pick(dark, TwelveTTokensGen.lightBorder, TwelveTTokensGen.darkBorder),
            controlBorder: highContrast
                ? pick(dark, TwelveTTokensGen.highContrastLightControlBorder, TwelveTTokensGen.highContrastDarkControlBorder)
                : pick(dark, TwelveTTokensGen.lightControlBorder, TwelveTTokensGen.darkControlBorder),
            textPrimary: highContrast
                ? pick(dark, TwelveTTokensGen.highContrastLightTextPrimary, TwelveTTokensGen.highContrastDarkTextPrimary)
                : pick(dark, TwelveTTokensGen.lightTextPrimary, TwelveTTokensGen.darkTextPrimary),
            textSecondary: highContrast
                ? pick(dark, TwelveTTokensGen.highContrastLightTextSecondary, TwelveTTokensGen.highContrastDarkTextSecondary)
                : pick(dark, TwelveTTokensGen.lightTextSecondary, TwelveTTokensGen.darkTextSecondary),
            textMuted: highContrast
                ? pick(dark, TwelveTTokensGen.highContrastLightTextMuted, TwelveTTokensGen.highContrastDarkTextMuted)
                : pick(dark, TwelveTTokensGen.lightTextMuted, TwelveTTokensGen.darkTextMuted),
            textOnPrimary: pick(dark, TwelveTTokensGen.lightTextOnPrimary, TwelveTTokensGen.darkTextOnPrimary),
            accent: pick(dark, TwelveTTokensGen.lightAccent, TwelveTTokensGen.darkAccent),
            accentSoft: pick(dark, TwelveTTokensGen.lightAccentSoft, TwelveTTokensGen.darkAccentSoft),
            accentBorder: pick(dark, TwelveTTokensGen.lightAccentBorder, TwelveTTokensGen.darkAccentBorder),
            accentText: pick(dark, TwelveTTokensGen.lightAccentText, TwelveTTokensGen.darkAccentText),
            danger: pick(dark, TwelveTTokensGen.lightDanger, TwelveTTokensGen.darkDanger),
            dangerSoft: pick(dark, TwelveTTokensGen.lightDangerSoft, TwelveTTokensGen.darkDangerSoft),
            success: pick(dark, TwelveTTokensGen.lightSuccess, TwelveTTokensGen.darkSuccess),
            successSoft: pick(dark, TwelveTTokensGen.lightSuccessSoft, TwelveTTokensGen.darkSuccessSoft),
            warning: pick(dark, TwelveTTokensGen.lightWarning, TwelveTTokensGen.darkWarning),
            warningSoft: pick(dark, TwelveTTokensGen.lightWarningSoft, TwelveTTokensGen.darkWarningSoft),
            focusRing: highContrast
                ? pick(dark, TwelveTTokensGen.highContrastLightFocusRingSolid, TwelveTTokensGen.highContrastDarkFocusRingSolid)
                : pick(dark, TwelveTTokensGen.lightFocusRingSolid, TwelveTTokensGen.darkFocusRingSolid),
            divider: highContrast
                ? pick(dark, TwelveTTokensGen.highContrastLightDivider, TwelveTTokensGen.highContrastDarkDivider)
                : pick(dark, TwelveTTokensGen.lightDivider, TwelveTTokensGen.darkDivider),
            stageBg: pick(dark, TwelveTTokensGen.lightStageBg, TwelveTTokensGen.darkStageBg),
            stageSurface: pick(dark, TwelveTTokensGen.lightStageSurface, TwelveTTokensGen.darkStageSurface),
            stageBorder: pick(dark, TwelveTTokensGen.lightStageBorder, TwelveTTokensGen.darkStageBorder),
            stageText: pick(dark, TwelveTTokensGen.lightStageText, TwelveTTokensGen.darkStageText),
            stageMuted: pick(dark, TwelveTTokensGen.lightStageMuted, TwelveTTokensGen.darkStageMuted),
            stageAccent: pick(dark, TwelveTTokensGen.lightStageAccent, TwelveTTokensGen.darkStageAccent),
            stageAccentText: pick(dark, TwelveTTokensGen.lightStageAccentText, TwelveTTokensGen.darkStageAccentText),
            videoCanvas: pick(dark, TwelveTTokensGen.lightVideoCanvasBg, TwelveTTokensGen.darkVideoCanvasBg),
            keycap: pick(dark, TwelveTTokensGen.lightKeycap, TwelveTTokensGen.darkKeycap),
            primaryFill: pick(dark, TwelveTTokensGen.lightPrimaryFill, TwelveTTokensGen.darkPrimaryFill),
            switchKnob: pick(dark, TwelveTTokensGen.lightSwitchKnobOff, TwelveTTokensGen.darkSwitchKnobOff)
        )
    }

    private static func twelveTSurfaces(
        dark: Bool,
        colors: DeskPeerThemeColors
    ) -> [DeskPeerSurfaceRole: DeskPeerSurfaceStyle] {
        [
            .primary: DeskPeerThemeTokens.flatRole(
                dark: dark,
                lightFill: TwelveTTokensGen.surfacePrimaryLightFill,
                darkFill: TwelveTTokensGen.surfacePrimaryDarkFill,
                lightBorder: TwelveTTokensGen.surfacePrimaryLightBorder,
                darkBorder: TwelveTTokensGen.surfacePrimaryDarkBorder,
                borderWidth: TwelveTTokensGen.surfacePrimaryBorderWidth,
                lightContent: TwelveTTokensGen.surfacePrimaryLightContent,
                darkContent: TwelveTTokensGen.surfacePrimaryDarkContent,
                lightHoverFill: TwelveTTokensGen.surfacePrimaryLightHoverFill,
                darkHoverFill: TwelveTTokensGen.surfacePrimaryDarkHoverFill
            ),
            .keycap: DeskPeerThemeTokens.flatRole(
                dark: dark,
                lightFill: TwelveTTokensGen.surfaceKeycapLightFill,
                darkFill: TwelveTTokensGen.surfaceKeycapDarkFill,
                lightBorder: TwelveTTokensGen.surfaceKeycapLightBorder,
                darkBorder: TwelveTTokensGen.surfaceKeycapDarkBorder,
                borderWidth: TwelveTTokensGen.surfaceKeycapBorderWidth,
                lightContent: TwelveTTokensGen.surfaceKeycapLightContent,
                darkContent: TwelveTTokensGen.surfaceKeycapDarkContent,
                lightHoverFill: TwelveTTokensGen.surfaceKeycapLightHoverFill,
                darkHoverFill: TwelveTTokensGen.surfaceKeycapDarkHoverFill
            ),
            .danger: DeskPeerThemeTokens.flatRole(
                dark: dark,
                lightFill: TwelveTTokensGen.surfaceDangerLightFill,
                darkFill: TwelveTTokensGen.surfaceDangerDarkFill,
                lightBorder: TwelveTTokensGen.surfaceDangerLightBorder,
                darkBorder: TwelveTTokensGen.surfaceDangerDarkBorder,
                borderWidth: TwelveTTokensGen.surfaceDangerBorderWidth,
                lightContent: TwelveTTokensGen.surfaceDangerLightContent,
                darkContent: TwelveTTokensGen.surfaceDangerDarkContent,
                lightHoverFill: TwelveTTokensGen.surfaceDangerLightHoverFill,
                darkHoverFill: TwelveTTokensGen.surfaceDangerDarkHoverFill
            ),
            .dangerSolid: DeskPeerThemeTokens.flatRole(
                dark: dark,
                lightFill: TwelveTTokensGen.surfaceDangerSolidLightFill,
                darkFill: TwelveTTokensGen.surfaceDangerSolidDarkFill,
                lightBorder: TwelveTTokensGen.surfaceDangerSolidLightBorder,
                darkBorder: TwelveTTokensGen.surfaceDangerSolidDarkBorder,
                borderWidth: TwelveTTokensGen.surfaceDangerSolidBorderWidth,
                lightContent: TwelveTTokensGen.surfaceDangerSolidLightContent,
                darkContent: TwelveTTokensGen.surfaceDangerSolidDarkContent,
                lightHoverFill: TwelveTTokensGen.surfaceDangerSolidLightHoverFill,
                darkHoverFill: TwelveTTokensGen.surfaceDangerSolidDarkHoverFill
            ),
            .card: DeskPeerThemeTokens.flatRole(
                dark: dark,
                lightFill: TwelveTTokensGen.surfaceCardLightFill,
                darkFill: TwelveTTokensGen.surfaceCardDarkFill,
                lightBorder: TwelveTTokensGen.surfaceCardLightBorder,
                darkBorder: TwelveTTokensGen.surfaceCardDarkBorder,
                borderWidth: TwelveTTokensGen.surfaceCardBorderWidth,
                lightContent: TwelveTTokensGen.surfaceCardLightContent,
                darkContent: TwelveTTokensGen.surfaceCardDarkContent,
                lightHoverFill: TwelveTTokensGen.surfaceCardLightHoverFill,
                darkHoverFill: TwelveTTokensGen.surfaceCardDarkHoverFill
            ),
            .hero: DeskPeerThemeTokens.flatRole(
                dark: dark,
                lightFill: TwelveTTokensGen.surfaceHeroLightFill,
                darkFill: TwelveTTokensGen.surfaceHeroDarkFill,
                lightBorder: TwelveTTokensGen.surfaceHeroLightBorder,
                darkBorder: TwelveTTokensGen.surfaceHeroDarkBorder,
                borderWidth: TwelveTTokensGen.surfaceHeroBorderWidth,
                lightContent: TwelveTTokensGen.surfaceHeroLightContent,
                darkContent: TwelveTTokensGen.surfaceHeroDarkContent,
                lightHoverFill: TwelveTTokensGen.surfaceHeroLightHoverFill,
                darkHoverFill: TwelveTTokensGen.surfaceHeroDarkHoverFill
            ),
            .listRow: DeskPeerThemeTokens.flatRole(
                dark: dark,
                lightFill: TwelveTTokensGen.surfaceListRowLightFill,
                darkFill: TwelveTTokensGen.surfaceListRowDarkFill,
                lightBorder: TwelveTTokensGen.surfaceListRowLightBorder,
                darkBorder: TwelveTTokensGen.surfaceListRowDarkBorder,
                borderWidth: TwelveTTokensGen.surfaceListRowBorderWidth,
                lightContent: TwelveTTokensGen.surfaceListRowLightContent,
                darkContent: TwelveTTokensGen.surfaceListRowDarkContent,
                lightHoverFill: TwelveTTokensGen.surfaceListRowLightHoverFill,
                darkHoverFill: TwelveTTokensGen.surfaceListRowDarkHoverFill
            ),
            .groove: DeskPeerThemeTokens.flatRole(
                dark: dark,
                lightFill: TwelveTTokensGen.surfaceGrooveLightFill,
                darkFill: TwelveTTokensGen.surfaceGrooveDarkFill,
                lightBorder: TwelveTTokensGen.surfaceGrooveLightBorder,
                darkBorder: TwelveTTokensGen.surfaceGrooveDarkBorder,
                borderWidth: TwelveTTokensGen.surfaceGrooveBorderWidth,
                lightContent: TwelveTTokensGen.surfaceGrooveLightContent,
                darkContent: TwelveTTokensGen.surfaceGrooveDarkContent,
                lightHoverFill: TwelveTTokensGen.surfaceGrooveLightHoverFill,
                darkHoverFill: TwelveTTokensGen.surfaceGrooveDarkHoverFill
            ),
            .thumb: DeskPeerThemeTokens.flatRole(
                dark: dark,
                lightFill: TwelveTTokensGen.surfaceThumbLightFill,
                darkFill: TwelveTTokensGen.surfaceThumbDarkFill,
                lightBorder: TwelveTTokensGen.surfaceThumbLightBorder,
                darkBorder: TwelveTTokensGen.surfaceThumbDarkBorder,
                borderWidth: TwelveTTokensGen.surfaceThumbBorderWidth,
                lightContent: TwelveTTokensGen.surfaceThumbLightContent,
                darkContent: TwelveTTokensGen.surfaceThumbDarkContent,
                lightHoverFill: TwelveTTokensGen.surfaceThumbLightHoverFill,
                darkHoverFill: TwelveTTokensGen.surfaceThumbDarkHoverFill
            ),
            .stage: DeskPeerThemeTokens.flatRole(
                dark: dark,
                lightFill: TwelveTTokensGen.surfaceStageLightFill,
                darkFill: TwelveTTokensGen.surfaceStageDarkFill,
                lightBorder: TwelveTTokensGen.surfaceStageLightBorder,
                darkBorder: TwelveTTokensGen.surfaceStageDarkBorder,
                borderWidth: TwelveTTokensGen.surfaceStageBorderWidth,
                lightContent: TwelveTTokensGen.surfaceStageLightContent,
                darkContent: TwelveTTokensGen.surfaceStageDarkContent,
                lightHoverFill: TwelveTTokensGen.surfaceStageLightHoverFill,
                darkHoverFill: TwelveTTokensGen.surfaceStageDarkHoverFill
            ),
            .modal: DeskPeerThemeTokens.flatRole(
                dark: dark,
                lightFill: TwelveTTokensGen.surfaceModalLightFill,
                darkFill: TwelveTTokensGen.surfaceModalDarkFill,
                lightBorder: TwelveTTokensGen.surfaceModalLightBorder,
                darkBorder: TwelveTTokensGen.surfaceModalDarkBorder,
                borderWidth: TwelveTTokensGen.surfaceModalBorderWidth,
                lightContent: TwelveTTokensGen.surfaceModalLightContent,
                darkContent: TwelveTTokensGen.surfaceModalDarkContent,
                lightHoverFill: TwelveTTokensGen.surfaceModalLightHoverFill,
                darkHoverFill: TwelveTTokensGen.surfaceModalDarkHoverFill
            ),
        ]
    }

    private static func pick(_ dark: Bool, _ light: Color, _ darkColor: Color) -> Color {
        dark ? darkColor : light
    }

    private static func twelveTRecipes(colors: DeskPeerThemeColors) -> DeskPeerComponentRecipes {
        let press = DeskPeerPressSpring(stiffness: 520, damping: 38)
        let secondarySurface = DeskPeerSurfaceStyle(
            fill: colors.surfaceAlt,
            border: colors.controlBorder.opacity(0.65),
            borderWidth: 1,
            content: colors.textPrimary
        )
        return DeskPeerComponentRecipes(
            primaryButton: DeskPeerButtonRecipe(
                surfaceRole: .primary, foreground: .onPrimary,
                height: 48, paddingX: 16, gap: 8, radius: 14, iconSize: 15,
                textRole: .body, fontWeight: 600,
                loadingScale: 0.85,
                pressScale: 0.985,
                pressOpacity: 0.92,
                pressSpring: press,
                pressReducedTime: 0.09,
                disabledForeground: .textMuted,
                loadingMode: .inline,
                textSize: 14.5,
                disabledSurfaceOverride: DeskPeerSurfaceStyle(
                    fill: colors.surfaceAlt,
                    border: .clear,
                    borderWidth: 0,
                    content: colors.textMuted
                ),
                disabledOpacity: 1
            ),
            secondaryButton: DeskPeerButtonRecipe(
                surfaceRole: .keycap, foreground: .textPrimary,
                height: 48, paddingX: 16, gap: 8, radius: 14, iconSize: 15,
                textRole: .body, fontWeight: 500,
                pressScale: 0.985,
                pressOpacity: 0.92,
                pressSpring: press,
                pressReducedTime: 0.09,
                disabledForeground: .textMuted,
                iconForeground: .accent,
                surfaceOverride: secondarySurface,
                disabledOpacity: 1
            ),
            dangerButton: DeskPeerButtonRecipe(
                surfaceRole: .danger, foreground: .danger,
                height: 44, paddingX: 16, gap: 8, radius: 12, iconSize: 16,
                textRole: .label, fontWeight: 600
            ),
            dangerSolidButton: DeskPeerButtonRecipe(
                surfaceRole: .dangerSolid, foreground: .onPrimary,
                height: 44, paddingX: 16, gap: 8, radius: 12, iconSize: 16,
                textRole: .label, fontWeight: 600
            ),
            field: DeskPeerFieldRecipe(
                height: 48, paddingX: 13, gap: 8, radius: 13,
                labelGap: 6,
                contentMinHeight: 48,
                chromeSurface: DeskPeerSurfaceStyle(
                    fill: colors.surfaceAlt,
                    border: colors.controlBorder.opacity(0.85),
                    borderWidth: 1,
                    content: colors.textPrimary
                ),
                chromeShowsState: false,
                labelForeground: .textSecondary,
                contentFontRole: nil,
                contentPaddingY: 0,
                labelLeadingPadding: 0
            ),
            segmented: DeskPeerSegmentedRecipe(
                kind: .thumb, trackHeight: 36, itemHeight: 28, trackPadding: 4,
                gap: 3, radius: 12, itemRadius: 8, itemPaddingX: 12,
                textRole: .label, fontWeight: 600
            ),
            pill: DeskPeerPillRecipe(
                paddingX: 10, paddingY: 5, dotSize: 6, textRole: .caption, fontWeight: 500,
                spacing: 6,
                tintedBackgroundOpacity: 0.14,
                tintedBorderOpacity: 0.35
            ),
            sectionLabel: DeskPeerSectionLabelRecipe(
                textRole: .caption, fontWeight: 600, foreground: .textMuted,
                leadingPadding: 0, bottomPadding: 0
            ),
            row: DeskPeerRowRecipe(paddingV: 11, paddingH: 12, gap: 12, radius: 14, iconSize: 17, iconBox: 38),
            bar: DeskPeerBarRecipe(
                kind: .flat, height: 58, paddingX: 12, paddingY: 6,
                itemSpacing: 4, itemHeight: 46, itemPaddingV: 4,
                iconSize: 18, radius: 0, selectedForeground: .accent,
                showsIndicator: true, textSize: 11,
                selectedTextWeight: 500, unselectedTextWeight: 500,
                selectedIconWeight: 600, unselectedIconWeight: 400,
                pressScale: 0.985, pressOffsetY: 0, pressOpacity: 0.92
            ),
            modal: DeskPeerModalRecipe(maxWidth: 400, padding: 18, radius: 16),
            cardBasePadding: 18,
            cardHeroPadding: 20,
            cardInsetPadding: 14,
            toastPaddingX: 16,
            toastPaddingY: 8,
            toastDotSize: 6,
            toggleWidth: 46,
            toggleHeight: 26,
            toggleKnob: 20,
            disabledOpacity: 0.42,
            chip: DeskPeerChipRecipe(
                height: 44, paddingX: 10, radius: 999,
                textRole: .caption, fontWeight: 600,
                textMinimumScale: 0.82,
                selectedForeground: .accent,
                selectedFill: .accentSoft,
                selectedBorder: .accentBorder,
                unselectedForeground: .textSecondary,
                unselectedFill: .surface,
                unselectedBorder: .border,
                filledSelectedForeground: .onPrimary,
                filledSelectedFill: .accent,
                filledSelectedBorder: .accent,
                disabledOpacity: 0.45,
                selectionSpring: press,
                selectionReducedTime: 0.09
            ),
            cardBaseRadius: 18,
            cardClipsContent: true,
            cardHighlightedSurface: DeskPeerSurfaceStyle(
                fill: colors.surfaceAlt,
                border: colors.accentBorder,
                borderWidth: 1,
                content: colors.textPrimary
            )
        )
    }
}
