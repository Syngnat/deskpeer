import SwiftUI

/// N4 recipes for controls whose paint depends on the palette and on the
/// session-stage variant. Kept out of `ThemeStyleN4.swift` to stay within the
/// 400-line UI file limit.
extension DeskPeerThemeStyle {
    static func n4Recipes(dark: Bool) -> DeskPeerComponentRecipes {
        DeskPeerComponentRecipes(
            primaryButton: DeskPeerButtonRecipe(
                surfaceRole: .primary, foreground: .onPrimary,
                height: 48, paddingX: 16, gap: 8, radius: N4TokensGen.radiusMd, iconSize: 15,
                textRole: .body, fontWeight: 600,
                textMinimumScale: 1, loadingScale: 1, disabledHidesShadow: true,
                pressScale: N4MotionTokensGen.pressScale, pressOffsetY: 1.5,
                pressRespectsReduceMotion: false,
                pressSpring: DeskPeerPressSpring(
                    stiffness: N4MotionTokensGen.snappyStiffness,
                    damping: N4MotionTokensGen.snappyDamping
                ),
                pressReducedTime: N4MotionTokensGen.reducedFadeSeconds,
                hapticOnTap: true
            ),
            secondaryButton: DeskPeerButtonRecipe(
                surfaceRole: .keycap, foreground: .textPrimary,
                height: 44, paddingX: 16, gap: 8, radius: N4TokensGen.radiusMd, iconSize: 14,
                textRole: .body, fontWeight: 600,
                textMinimumScale: 1, disabledHidesShadow: true,
                pressScale: N4MotionTokensGen.pressScale, pressOffsetY: 1.5,
                pressRespectsReduceMotion: false,
                pressSpring: DeskPeerPressSpring(
                    stiffness: N4MotionTokensGen.snappyStiffness,
                    damping: N4MotionTokensGen.snappyDamping
                ),
                pressReducedTime: N4MotionTokensGen.reducedFadeSeconds
            ),
            dangerButton: DeskPeerButtonRecipe(
                surfaceRole: .danger, foreground: .danger,
                height: 44, paddingX: 16, gap: 8, radius: N4TokensGen.radiusMd, iconSize: 14,
                textRole: .body, fontWeight: 600,
                textMinimumScale: 1, disabledHidesShadow: true,
                pressScale: N4MotionTokensGen.pressScale, pressOffsetY: 1.5,
                pressRespectsReduceMotion: false,
                pressSpring: DeskPeerPressSpring(
                    stiffness: N4MotionTokensGen.snappyStiffness,
                    damping: N4MotionTokensGen.snappyDamping
                ),
                pressReducedTime: N4MotionTokensGen.reducedFadeSeconds
            ),
            dangerSolidButton: DeskPeerButtonRecipe(
                surfaceRole: .dangerSolid, foreground: .onPrimary,
                height: 44, paddingX: 16, gap: 8, radius: N4TokensGen.radiusMd, iconSize: 14,
                textRole: .body, fontWeight: 600,
                textMinimumScale: 1, disabledHidesShadow: true,
                pressScale: N4MotionTokensGen.pressScale, pressOffsetY: 1.5,
                pressRespectsReduceMotion: false,
                pressSpring: DeskPeerPressSpring(
                    stiffness: N4MotionTokensGen.snappyStiffness,
                    damping: N4MotionTokensGen.snappyDamping
                ),
                pressReducedTime: N4MotionTokensGen.reducedFadeSeconds
            ),
            field: DeskPeerFieldRecipe(
                height: 46, paddingX: 12, gap: 8, radius: N4TokensGen.radiusMd, labelGap: 5
            ),
            segmented: DeskPeerSegmentedRecipe(
                kind: .groove, trackHeight: 44, itemHeight: 36, trackPadding: 4,
                gap: 2, radius: N4TokensGen.radiusMd, itemRadius: N4TokensGen.radiusSm,
                itemPaddingX: 8, textRole: .label, fontWeight: 600,
                disabledOpacity: 0.45, highlightOnHover: false,
                selectionSpring: DeskPeerPressSpring(
                    stiffness: N4MotionTokensGen.snappyStiffness,
                    damping: N4MotionTokensGen.snappyDamping
                ),
                selectionReducedTime: N4MotionTokensGen.reducedFadeSeconds,
                hapticOnSelect: true
            ),
            pill: DeskPeerPillRecipe(
                paddingX: 12, paddingY: 5, dotSize: 7, textRole: .caption, fontWeight: 600,
                borderForegroundOpacity: 0.22, spacing: 6, fixedSize: false
            ),
            sectionLabel: DeskPeerSectionLabelRecipe(
                textRole: .caption, fontWeight: 600, foreground: .textMuted,
                leadingPadding: 4, bottomPadding: 4
            ),
            row: DeskPeerRowRecipe(
                paddingV: 12, paddingH: 14, gap: 12, radius: N4TokensGen.radiusLg,
                iconSize: 18, iconBox: 40
            ),
            bar: DeskPeerBarRecipe(
                kind: .floating, height: 46, paddingX: 16, paddingY: 0,
                itemSpacing: 4, itemHeight: 46, itemPaddingV: 0,
                iconSize: 17, radius: N4TokensGen.radiusXl, selectedForeground: .textPrimary,
                showsIndicator: false, textSize: N4TokensGen.textXs,
                selectedTextWeight: 600, unselectedTextWeight: 600,
                selectedIconWeight: 600, unselectedIconWeight: 600,
                pressScale: 1, pressOffsetY: 0, pressOpacity: 1
            ),
            modal: DeskPeerModalRecipe(
                maxWidth: 400, padding: N4TokensGen.spaceS4, radius: N4TokensGen.radiusXl
            ),
            cardBasePadding: N4TokensGen.spaceS4,
            cardHeroPadding: N4TokensGen.spaceS5,
            cardInsetPadding: N4TokensGen.spaceS3,
            toastPaddingX: 16,
            toastPaddingY: 8,
            toastDotSize: 7,
            toggleWidth: 46,
            toggleHeight: 26,
            toggleKnob: 20,
            disabledOpacity: 0.42,
            controlSpring: DeskPeerPressSpring(
                stiffness: N4MotionTokensGen.snappyStiffness,
                damping: N4MotionTokensGen.snappyDamping
            ),
            controlReducedTime: N4MotionTokensGen.reducedFadeSeconds,
            hapticOnToggle: true,
            toggle: n4StandardToggle(dark: dark),
            stageToggle: n4StageToggle(dark: dark),
            slider: n4SliderStyle(dark: dark, stage: false),
            stageSlider: n4SliderStyle(dark: dark, stage: true)
        )
    }

    private static func n4SliderStyle(dark: Bool, stage: Bool) -> DeskPeerSliderStyle {
        let grooveStart = n4Pick(
            dark, N4TokensGen.surfaceGrooveRecessedLightStart, N4TokensGen.surfaceGrooveRecessedDarkStart
        )
        let primaryStart = n4Pick(
            dark, N4TokensGen.surfacePrimaryObsidianLightStart, N4TokensGen.surfacePrimaryObsidianDarkStart
        )
        let thumbStart = n4Pick(
            dark, N4TokensGen.surfaceActiveThumbLightStart, N4TokensGen.surfaceActiveThumbDarkStart
        )
        let textMuted = n4Pick(dark, N4TokensGen.lightTextMuted, N4TokensGen.darkTextMuted)
        let divider = n4Pick(dark, N4TokensGen.lightDivider, N4TokensGen.darkDivider)
        let focusRing = n4Pick(dark, N4TokensGen.lightFocusRingSolid, N4TokensGen.darkFocusRingSolid)
        let cardDrop = n4Pick(
            dark, N4TokensGen.shadowCardElevation2Light, N4TokensGen.shadowCardElevation2Dark
        )
        let stageRaised = n4Pick(dark, N4TokensGen.lightStageRaised, N4TokensGen.darkStageRaised)
        let stageBorder = n4Pick(dark, N4TokensGen.lightStageBorder, N4TokensGen.darkStageBorder)
        let stageAccent = n4Pick(dark, N4TokensGen.lightStageAccent, N4TokensGen.darkStageAccent)
        let stageMuted = n4Pick(dark, N4TokensGen.lightStageMuted, N4TokensGen.darkStageMuted)
        let stageText = n4Pick(dark, N4TokensGen.lightStageText, N4TokensGen.darkStageText)

        return DeskPeerSliderStyle(
            height: 34,
            trackHeight: 6,
            horizontalPadding: 12,
            trackFill: stage ? stageRaised : grooveStart,
            trackBorder: stage ? stageBorder : divider,
            trackBorderWidth: 1,
            activeFill: stage ? stageAccent : primaryStart,
            notchColor: stage ? stageMuted : textMuted,
            notchWidth: 2,
            notchHeight: 12,
            thumbFill: (stage && dark) ? stageText : thumbStart,
            thumbBorder: stage ? stageAccent : focusRing,
            thumbBorderWidth: 2,
            thumbShadow: DeskPeerShadow(color: cardDrop, radius: 4, x: 0, y: 2),
            thumbRestDiameter: 18,
            thumbActiveDiameter: 22
        )
    }

    private static func n4StandardToggle(dark: Bool) -> DeskPeerToggleRecipe {
        let primaryStart = n4Pick(
            dark, N4TokensGen.surfacePrimaryObsidianLightStart, N4TokensGen.surfacePrimaryObsidianDarkStart
        )
        let grooveStart = n4Pick(
            dark, N4TokensGen.surfaceGrooveRecessedLightStart, N4TokensGen.surfaceGrooveRecessedDarkStart
        )
        let textPrimary = n4Pick(dark, N4TokensGen.lightTextPrimary, N4TokensGen.darkTextPrimary)
        let textOnPrimary = n4Pick(dark, N4TokensGen.lightTextOnPrimary, N4TokensGen.darkTextOnPrimary)
        let thumbStart = n4Pick(
            dark, N4TokensGen.surfaceActiveThumbLightStart, N4TokensGen.surfaceActiveThumbDarkStart
        )
        let divider = n4Pick(dark, N4TokensGen.lightDivider, N4TokensGen.darkDivider)
        let chamferPrimaryStart = n4Pick(
            dark, N4TokensGen.chamferDarkMetallicLightStart, N4TokensGen.chamferDarkMetallicDarkStart
        )
        let thumbDrop = n4Pick(
            dark, N4TokensGen.shadowThumbElevation2Light, N4TokensGen.shadowThumbElevation2Dark
        )

        return DeskPeerToggleRecipe(
            width: 46,
            height: 26,
            knobSize: 20,
            onSurface: DeskPeerSurfaceStyle(
                fill: primaryStart,
                border: chamferPrimaryStart,
                borderWidth: 1,
                content: textOnPrimary
            ),
            offSurface: DeskPeerSurfaceStyle(
                fill: grooveStart,
                border: divider,
                borderWidth: 1,
                content: textPrimary
            ),
            knobOnColor: textOnPrimary,
            knobOffColor: thumbStart,
            knobBorderOnColor: .clear,
            knobBorderOffColor: divider,
            knobShadow: DeskPeerShadow(color: thumbDrop, radius: 2, x: 0, y: 1)
        )
    }

    private static func n4StageToggle(dark: Bool) -> DeskPeerToggleRecipe {
        let stageRaised = n4Pick(dark, N4TokensGen.lightStageRaised, N4TokensGen.darkStageRaised)
        let stageBorder = n4Pick(dark, N4TokensGen.lightStageBorder, N4TokensGen.darkStageBorder)
        let stageAccent = n4Pick(dark, N4TokensGen.lightStageAccent, N4TokensGen.darkStageAccent)
        let stageAccentText = n4Pick(dark, N4TokensGen.lightStageBg, N4TokensGen.darkStageBg)
        let stageText = n4Pick(dark, N4TokensGen.lightStageText, N4TokensGen.darkStageText)
        let thumbStart = n4Pick(
            dark, N4TokensGen.surfaceActiveThumbLightStart, N4TokensGen.surfaceActiveThumbDarkStart
        )
        let divider = n4Pick(dark, N4TokensGen.lightDivider, N4TokensGen.darkDivider)
        let thumbDrop = n4Pick(
            dark, N4TokensGen.shadowThumbElevation2Light, N4TokensGen.shadowThumbElevation2Dark
        )

        return DeskPeerToggleRecipe(
            width: 46,
            height: 26,
            knobSize: 20,
            onSurface: DeskPeerSurfaceStyle(
                fill: stageAccent,
                border: stageAccent,
                borderWidth: 1,
                content: stageAccentText
            ),
            offSurface: DeskPeerSurfaceStyle(
                fill: stageRaised,
                border: stageBorder,
                borderWidth: 1,
                content: stageText
            ),
            knobOnColor: stageAccentText,
            knobOffColor: dark ? stageText : thumbStart,
            knobBorderOnColor: .clear,
            knobBorderOffColor: dark ? .clear : divider,
            knobShadow: DeskPeerShadow(color: thumbDrop, radius: 2, x: 0, y: 1)
        )
    }

    private static func n4Pick(_ dark: Bool, _ light: Color, _ darkColor: Color) -> Color {
        dark ? darkColor : light
    }
}
