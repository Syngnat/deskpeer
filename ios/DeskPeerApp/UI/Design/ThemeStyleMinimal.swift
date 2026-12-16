import SwiftUI

extension DeskPeerThemeStyle {
    private static let cachedMinimalLight = makeMinimal(dark: false, highContrast: false)
    private static let cachedMinimalDark = makeMinimal(dark: true, highContrast: false)
    private static let cachedMinimalLightHighContrast = makeMinimal(dark: false, highContrast: true)
    private static let cachedMinimalDarkHighContrast = makeMinimal(dark: true, highContrast: true)

    static func minimal(dark: Bool, highContrast: Bool) -> DeskPeerThemeStyle {
        switch (dark, highContrast) {
        case (false, false): return cachedMinimalLight
        case (true, false): return cachedMinimalDark
        case (false, true): return cachedMinimalLightHighContrast
        case (true, true): return cachedMinimalDarkHighContrast
        }
    }

    private static func makeMinimal(dark: Bool, highContrast: Bool) -> DeskPeerThemeStyle {
        let colors = minimalColors(dark: dark, highContrast: highContrast)
        return DeskPeerThemeStyle(
            id: "minimal",
            dark: dark,
            material: .flat,
            colors: colors,
            text: DeskPeerThemeTokens.textStyles(
                title: MinimalTokensGen.textTitle,
                titleWeight: MinimalTokensGen.textTitleWeight,
                body: MinimalTokensGen.textBody,
                bodyWeight: MinimalTokensGen.textBodyWeight,
                label: MinimalTokensGen.textLabel,
                labelWeight: MinimalTokensGen.textLabelWeight,
                caption: MinimalTokensGen.textCaption,
                captionWeight: MinimalTokensGen.textCaptionWeight,
                mono: MinimalTokensGen.textMono,
                monoWeight: MinimalTokensGen.textMonoWeight
            ),
            spacing: DeskPeerSpacing(
                xs: MinimalTokensGen.spaceXS,
                sm: MinimalTokensGen.spaceSM,
                md: MinimalTokensGen.spaceMD,
                lg: MinimalTokensGen.spaceLG,
                xl: MinimalTokensGen.spaceXL
            ),
            radii: DeskPeerRadii(
                xs: MinimalTokensGen.radiusXs,
                sm: MinimalTokensGen.radiusSm,
                md: MinimalTokensGen.radiusMd,
                lg: MinimalTokensGen.radiusLg,
                xl: MinimalTokensGen.radiusXl,
                pill: MinimalTokensGen.radiusPill
            ),
            surfaces: minimalSurfaces(dark: dark, colors: colors),
            selectedRowSurface: DeskPeerSurfaceStyle(
                fill: colors.accentSoft,
                border: colors.accentBorder,
                borderWidth: 1,
                content: colors.textPrimary
            ),
            tones: DeskPeerThemeTokens.tones(colors: colors),
            recipes: minimalRecipes()
        )
    }

    private static func minimalColors(dark: Bool, highContrast: Bool) -> DeskPeerThemeColors {
        DeskPeerThemeColors(
            canvas: pick(dark, MinimalTokensGen.lightCanvasBg, MinimalTokensGen.darkCanvasBg),
            surface: pick(dark, MinimalTokensGen.lightSurface, MinimalTokensGen.darkSurface),
            surfaceAlt: pick(dark, MinimalTokensGen.lightSurfaceAlt, MinimalTokensGen.darkSurfaceAlt),
            surfaceHover: pick(dark, MinimalTokensGen.lightSurfaceHover, MinimalTokensGen.darkSurfaceHover),
            border: highContrast
                ? pick(dark, MinimalTokensGen.highContrastLightBorder, MinimalTokensGen.highContrastDarkBorder)
                : pick(dark, MinimalTokensGen.lightBorder, MinimalTokensGen.darkBorder),
            controlBorder: highContrast
                ? pick(dark, MinimalTokensGen.highContrastLightControlBorder, MinimalTokensGen.highContrastDarkControlBorder)
                : pick(dark, MinimalTokensGen.lightControlBorder, MinimalTokensGen.darkControlBorder),
            textPrimary: highContrast
                ? pick(dark, MinimalTokensGen.highContrastLightTextPrimary, MinimalTokensGen.highContrastDarkTextPrimary)
                : pick(dark, MinimalTokensGen.lightTextPrimary, MinimalTokensGen.darkTextPrimary),
            textSecondary: highContrast
                ? pick(dark, MinimalTokensGen.highContrastLightTextSecondary, MinimalTokensGen.highContrastDarkTextSecondary)
                : pick(dark, MinimalTokensGen.lightTextSecondary, MinimalTokensGen.darkTextSecondary),
            textMuted: highContrast
                ? pick(dark, MinimalTokensGen.highContrastLightTextMuted, MinimalTokensGen.highContrastDarkTextMuted)
                : pick(dark, MinimalTokensGen.lightTextMuted, MinimalTokensGen.darkTextMuted),
            textOnPrimary: pick(dark, MinimalTokensGen.lightTextOnPrimary, MinimalTokensGen.darkTextOnPrimary),
            accent: pick(dark, MinimalTokensGen.lightAccent, MinimalTokensGen.darkAccent),
            accentSoft: pick(dark, MinimalTokensGen.lightAccentSoft, MinimalTokensGen.darkAccentSoft),
            accentBorder: pick(dark, MinimalTokensGen.lightAccentBorder, MinimalTokensGen.darkAccentBorder),
            accentText: pick(dark, MinimalTokensGen.lightAccentText, MinimalTokensGen.darkAccentText),
            danger: pick(dark, MinimalTokensGen.lightDanger, MinimalTokensGen.darkDanger),
            dangerSoft: pick(dark, MinimalTokensGen.lightDangerSoft, MinimalTokensGen.darkDangerSoft),
            success: pick(dark, MinimalTokensGen.lightSuccess, MinimalTokensGen.darkSuccess),
            successSoft: pick(dark, MinimalTokensGen.lightSuccessSoft, MinimalTokensGen.darkSuccessSoft),
            warning: pick(dark, MinimalTokensGen.lightWarning, MinimalTokensGen.darkWarning),
            warningSoft: pick(dark, MinimalTokensGen.lightWarningSoft, MinimalTokensGen.darkWarningSoft),
            focusRing: highContrast
                ? pick(dark, MinimalTokensGen.highContrastLightFocusRingSolid, MinimalTokensGen.highContrastDarkFocusRingSolid)
                : pick(dark, MinimalTokensGen.lightFocusRingSolid, MinimalTokensGen.darkFocusRingSolid),
            divider: highContrast
                ? pick(dark, MinimalTokensGen.highContrastLightDivider, MinimalTokensGen.highContrastDarkDivider)
                : pick(dark, MinimalTokensGen.lightDivider, MinimalTokensGen.darkDivider),
            stageBg: pick(dark, MinimalTokensGen.lightStageBg, MinimalTokensGen.darkStageBg),
            stageSurface: pick(dark, MinimalTokensGen.lightStageSurface, MinimalTokensGen.darkStageSurface),
            stageBorder: pick(dark, MinimalTokensGen.lightStageBorder, MinimalTokensGen.darkStageBorder),
            stageText: pick(dark, MinimalTokensGen.lightStageText, MinimalTokensGen.darkStageText),
            stageMuted: pick(dark, MinimalTokensGen.lightStageMuted, MinimalTokensGen.darkStageMuted),
            stageAccent: pick(dark, MinimalTokensGen.lightStageAccent, MinimalTokensGen.darkStageAccent),
            stageAccentText: pick(dark, MinimalTokensGen.lightStageAccentText, MinimalTokensGen.darkStageAccentText),
            videoCanvas: pick(dark, MinimalTokensGen.lightVideoCanvasBg, MinimalTokensGen.darkVideoCanvasBg),
            keycap: pick(dark, MinimalTokensGen.lightKeycap, MinimalTokensGen.darkKeycap),
            primaryFill: pick(dark, MinimalTokensGen.lightPrimaryFill, MinimalTokensGen.darkPrimaryFill),
            switchKnob: pick(dark, MinimalTokensGen.lightSwitchKnobOff, MinimalTokensGen.darkSwitchKnobOff)
        )
    }

    private static func minimalSurfaces(
        dark: Bool,
        colors: DeskPeerThemeColors
    ) -> [DeskPeerSurfaceRole: DeskPeerSurfaceStyle] {
        [
            .primary: DeskPeerThemeTokens.flatRole(
                dark: dark,
                lightFill: MinimalTokensGen.surfacePrimaryLightFill,
                darkFill: MinimalTokensGen.surfacePrimaryDarkFill,
                lightBorder: MinimalTokensGen.surfacePrimaryLightBorder,
                darkBorder: MinimalTokensGen.surfacePrimaryDarkBorder,
                borderWidth: MinimalTokensGen.surfacePrimaryBorderWidth,
                lightContent: MinimalTokensGen.surfacePrimaryLightContent,
                darkContent: MinimalTokensGen.surfacePrimaryDarkContent,
                lightHoverFill: MinimalTokensGen.surfacePrimaryLightHoverFill,
                darkHoverFill: MinimalTokensGen.surfacePrimaryDarkHoverFill
            ),
            .keycap: DeskPeerThemeTokens.flatRole(
                dark: dark,
                lightFill: MinimalTokensGen.surfaceKeycapLightFill,
                darkFill: MinimalTokensGen.surfaceKeycapDarkFill,
                lightBorder: MinimalTokensGen.surfaceKeycapLightBorder,
                darkBorder: MinimalTokensGen.surfaceKeycapDarkBorder,
                borderWidth: MinimalTokensGen.surfaceKeycapBorderWidth,
                lightContent: MinimalTokensGen.surfaceKeycapLightContent,
                darkContent: MinimalTokensGen.surfaceKeycapDarkContent,
                lightHoverFill: MinimalTokensGen.surfaceKeycapLightHoverFill,
                darkHoverFill: MinimalTokensGen.surfaceKeycapDarkHoverFill
            ),
            .danger: DeskPeerThemeTokens.flatRole(
                dark: dark,
                lightFill: MinimalTokensGen.surfaceDangerLightFill,
                darkFill: MinimalTokensGen.surfaceDangerDarkFill,
                lightBorder: MinimalTokensGen.surfaceDangerLightBorder,
                darkBorder: MinimalTokensGen.surfaceDangerDarkBorder,
                borderWidth: MinimalTokensGen.surfaceDangerBorderWidth,
                lightContent: MinimalTokensGen.surfaceDangerLightContent,
                darkContent: MinimalTokensGen.surfaceDangerDarkContent,
                lightHoverFill: MinimalTokensGen.surfaceDangerLightHoverFill,
                darkHoverFill: MinimalTokensGen.surfaceDangerDarkHoverFill
            ),
            .dangerSolid: DeskPeerThemeTokens.flatRole(
                dark: dark,
                lightFill: MinimalTokensGen.surfaceDangerSolidLightFill,
                darkFill: MinimalTokensGen.surfaceDangerSolidDarkFill,
                lightBorder: MinimalTokensGen.surfaceDangerSolidLightBorder,
                darkBorder: MinimalTokensGen.surfaceDangerSolidDarkBorder,
                borderWidth: MinimalTokensGen.surfaceDangerSolidBorderWidth,
                lightContent: MinimalTokensGen.surfaceDangerSolidLightContent,
                darkContent: MinimalTokensGen.surfaceDangerSolidDarkContent,
                lightHoverFill: MinimalTokensGen.surfaceDangerSolidLightHoverFill,
                darkHoverFill: MinimalTokensGen.surfaceDangerSolidDarkHoverFill
            ),
            .card: DeskPeerThemeTokens.flatRole(
                dark: dark,
                lightFill: MinimalTokensGen.surfaceCardLightFill,
                darkFill: MinimalTokensGen.surfaceCardDarkFill,
                lightBorder: MinimalTokensGen.surfaceCardLightBorder,
                darkBorder: MinimalTokensGen.surfaceCardDarkBorder,
                borderWidth: MinimalTokensGen.surfaceCardBorderWidth,
                lightContent: MinimalTokensGen.surfaceCardLightContent,
                darkContent: MinimalTokensGen.surfaceCardDarkContent,
                lightHoverFill: MinimalTokensGen.surfaceCardLightHoverFill,
                darkHoverFill: MinimalTokensGen.surfaceCardDarkHoverFill
            ),
            .hero: DeskPeerThemeTokens.flatRole(
                dark: dark,
                lightFill: MinimalTokensGen.surfaceHeroLightFill,
                darkFill: MinimalTokensGen.surfaceHeroDarkFill,
                lightBorder: MinimalTokensGen.surfaceHeroLightBorder,
                darkBorder: MinimalTokensGen.surfaceHeroDarkBorder,
                borderWidth: MinimalTokensGen.surfaceHeroBorderWidth,
                lightContent: MinimalTokensGen.surfaceHeroLightContent,
                darkContent: MinimalTokensGen.surfaceHeroDarkContent,
                lightHoverFill: MinimalTokensGen.surfaceHeroLightHoverFill,
                darkHoverFill: MinimalTokensGen.surfaceHeroDarkHoverFill
            ),
            .listRow: DeskPeerThemeTokens.flatRole(
                dark: dark,
                lightFill: MinimalTokensGen.surfaceListRowLightFill,
                darkFill: MinimalTokensGen.surfaceListRowDarkFill,
                lightBorder: MinimalTokensGen.surfaceListRowLightBorder,
                darkBorder: MinimalTokensGen.surfaceListRowDarkBorder,
                borderWidth: MinimalTokensGen.surfaceListRowBorderWidth,
                lightContent: MinimalTokensGen.surfaceListRowLightContent,
                darkContent: MinimalTokensGen.surfaceListRowDarkContent,
                lightHoverFill: MinimalTokensGen.surfaceListRowLightHoverFill,
                darkHoverFill: MinimalTokensGen.surfaceListRowDarkHoverFill
            ),
            .groove: minimalGrooveSurface(dark: dark, colors: colors),
            .thumb: DeskPeerThemeTokens.flatRole(
                dark: dark,
                lightFill: MinimalTokensGen.surfaceThumbLightFill,
                darkFill: MinimalTokensGen.surfaceThumbDarkFill,
                lightBorder: MinimalTokensGen.surfaceThumbLightBorder,
                darkBorder: MinimalTokensGen.surfaceThumbDarkBorder,
                borderWidth: MinimalTokensGen.surfaceThumbBorderWidth,
                lightContent: MinimalTokensGen.surfaceThumbLightContent,
                darkContent: MinimalTokensGen.surfaceThumbDarkContent,
                lightHoverFill: MinimalTokensGen.surfaceThumbLightHoverFill,
                darkHoverFill: MinimalTokensGen.surfaceThumbDarkHoverFill
            ),
            .stage: DeskPeerThemeTokens.flatRole(
                dark: dark,
                lightFill: MinimalTokensGen.surfaceStageLightFill,
                darkFill: MinimalTokensGen.surfaceStageDarkFill,
                lightBorder: MinimalTokensGen.surfaceStageLightBorder,
                darkBorder: MinimalTokensGen.surfaceStageDarkBorder,
                borderWidth: MinimalTokensGen.surfaceStageBorderWidth,
                lightContent: MinimalTokensGen.surfaceStageLightContent,
                darkContent: MinimalTokensGen.surfaceStageDarkContent,
                lightHoverFill: MinimalTokensGen.surfaceStageLightHoverFill,
                darkHoverFill: MinimalTokensGen.surfaceStageDarkHoverFill
            ),
            .modal: DeskPeerThemeTokens.flatRole(
                dark: dark,
                lightFill: MinimalTokensGen.surfaceModalLightFill,
                darkFill: MinimalTokensGen.surfaceModalDarkFill,
                lightBorder: MinimalTokensGen.surfaceModalLightBorder,
                darkBorder: MinimalTokensGen.surfaceModalDarkBorder,
                borderWidth: MinimalTokensGen.surfaceModalBorderWidth,
                lightContent: MinimalTokensGen.surfaceModalLightContent,
                darkContent: MinimalTokensGen.surfaceModalDarkContent,
                lightHoverFill: MinimalTokensGen.surfaceModalLightHoverFill,
                darkHoverFill: MinimalTokensGen.surfaceModalDarkHoverFill
            ),
        ]
    }

    private static func pick(_ dark: Bool, _ light: Color, _ darkColor: Color) -> Color {
        dark ? darkColor : light
    }

    private static func minimalGrooveSurface(dark: Bool, colors: DeskPeerThemeColors) -> DeskPeerSurfaceStyle {
        DeskPeerThemeTokens.flatRole(
            dark: dark,
            lightFill: MinimalTokensGen.surfaceGrooveLightFill,
            darkFill: MinimalTokensGen.surfaceGrooveDarkFill,
            lightBorder: MinimalTokensGen.surfaceGrooveLightBorder,
            darkBorder: MinimalTokensGen.surfaceGrooveDarkBorder,
            borderWidth: MinimalTokensGen.surfaceGrooveBorderWidth,
            lightContent: MinimalTokensGen.surfaceGrooveLightContent,
            darkContent: MinimalTokensGen.surfaceGrooveDarkContent,
            lightHoverFill: MinimalTokensGen.surfaceGrooveLightHoverFill,
            darkHoverFill: MinimalTokensGen.surfaceGrooveDarkHoverFill
        )
        .withFocusBorder(colors.accent, width: 1)
    }

    private static func minimalRecipes() -> DeskPeerComponentRecipes {
        DeskPeerComponentRecipes(
            primaryButton: DeskPeerButtonRecipe(
                surfaceRole: .primary, foreground: .onPrimary,
                height: 44, paddingX: 18, gap: 7, radius: 999, iconSize: 14,
                textRole: .label, fontWeight: 600,
                loadingScale: 0.65,
                disabledFillOpacity: 0.35,
                loadingMode: .inline, loadingBox: 16
            ),
            secondaryButton: DeskPeerButtonRecipe(
                surfaceRole: .card, foreground: .textPrimary,
                height: 44, paddingX: 18, gap: 7, radius: 999, iconSize: 14,
                textRole: .label, fontWeight: 600,
                loadingScale: 0.65,
                disabledForeground: .textMuted,
                loadingMode: .inline, loadingBox: 16
            ),
            dangerButton: DeskPeerButtonRecipe(
                surfaceRole: .danger, foreground: .danger,
                height: 44, paddingX: 18, gap: 7, radius: 999, iconSize: 16,
                textRole: .label, fontWeight: 600
            ),
            dangerSolidButton: DeskPeerButtonRecipe(
                surfaceRole: .dangerSolid, foreground: .onPrimary,
                height: 44, paddingX: 18, gap: 7, radius: 999, iconSize: 16,
                textRole: .label, fontWeight: 600
            ),
            field: DeskPeerFieldRecipe(
                height: 46, paddingX: 13, gap: 8, radius: 12, contentMinHeight: 46
            ),
            segmented: DeskPeerSegmentedRecipe(
                kind: .chips, trackHeight: 38, itemHeight: 38, trackPadding: 0,
                gap: 8, radius: 12, itemRadius: 999, itemPaddingX: 12,
                textRole: .caption, fontWeight: 600
            ),
            pill: DeskPeerPillRecipe(
                paddingX: 10, paddingY: 5, dotSize: 6, textRole: .caption, fontWeight: 500,
                spacing: 5, fixedSize: false
            ),
            sectionLabel: DeskPeerSectionLabelRecipe(
                textRole: .caption, fontWeight: 600, foreground: .textMuted,
                leadingPadding: 2, bottomPadding: 0
            ),
            row: DeskPeerRowRecipe(paddingV: 11, paddingH: 12, gap: 11, radius: 14, iconSize: 17, iconBox: 38),
            bar: DeskPeerBarRecipe(
                kind: .flat, height: 58, paddingX: 8, paddingY: 4,
                itemSpacing: 8, itemHeight: 50, itemPaddingV: 0,
                iconSize: 20, radius: 0, selectedForeground: .accent,
                showsIndicator: false, textSize: 12,
                selectedTextWeight: 600, unselectedTextWeight: 500,
                selectedIconWeight: 600, unselectedIconWeight: 400,
                pressScale: 1, pressOffsetY: 0, pressOpacity: 1
            ),
            modal: DeskPeerModalRecipe(maxWidth: 400, padding: 16, radius: 16),
            cardBasePadding: 16,
            cardHeroPadding: 16,
            cardInsetPadding: 14,
            toastPaddingX: 16,
            toastPaddingY: 8,
            toastDotSize: 6,
            toggleWidth: 46,
            toggleHeight: 26,
            toggleKnob: 20,
            disabledOpacity: 0.42,
            chip: DeskPeerChipRecipe(
                height: 38, paddingX: 12, radius: 999,
                textRole: .caption, fontWeight: 600
            ),
            iconButton: DeskPeerButtonRecipe(
                surfaceRole: .card, foreground: .textSecondary,
                height: 38, paddingX: 11, gap: 7, radius: 999, iconSize: 16,
                textRole: .label, fontWeight: 600,
                disabledForeground: .textMuted
            )
        )
    }
}
