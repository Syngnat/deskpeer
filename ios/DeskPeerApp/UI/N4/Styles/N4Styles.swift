import SwiftUI

/// Kept as an immutable `final class` (8-byte reference) so `@Environment(\.n4Palette)`
/// never embeds 60+ `Color`/gradient properties (~550 B) inline inside every N4 `View` struct (L-169).
final class N4Palette: Sendable {
    let dark: Bool
    let canvasBg: Color
    let textPrimary: Color
    let textSecondary: Color
    let textMuted: Color
    let textOnPrimary: Color
    let divider: Color
    let focusRing: Color
    let success: Color
    let successIndicator: Color
    let successSoft: Color
    let warning: Color
    let warningSoft: Color
    let danger: Color
    let dangerSoft: Color

    let videoCanvasBg: Color
    let stageBg: Color
    let stageSurface: Color
    let stageRaised: Color
    let stageBorder: Color
    let stageText: Color
    let stageMuted: Color
    let stageAccent: Color
    let stageAccentText: Color
    let stageDanger: Color
    let stageDangerSoft: Color
    let stageWarning: Color
    let stageWarningSoft: Color
    let stageSuccess: Color

    let heroStart: Color
    let heroEnd: Color
    let raisedStart: Color
    let raisedEnd: Color
    let grooveStart: Color
    let grooveEnd: Color
    let keycapStart: Color
    let keycapEnd: Color
    let thumbStart: Color
    let thumbEnd: Color
    let primaryStart: Color
    let primaryEnd: Color

    let chamferHero: [Color]
    let chamferRaised: [Color]
    let chamferGroove: [Color]
    let chamferKeycap: [Color]
    let chamferThumb: [Color]
    let chamferPrimary: [Color]
    let chamferStage: [Color]
    let chamferFocus: [Color]
    let rimWidth: CGFloat
    let focusWidth: CGFloat

    let heroSpecular: Color
    let heroDropFar: Color
    let heroDropNear: Color
    let cardSpecular: Color
    let cardDrop: Color
    let grooveInsetShadow: Color
    let thumbSpecular: Color
    let thumbDrop: Color

    let ginkgoRight: Color
    let ginkgoLeft: Color
    let ginkgoStem: Color

    var heroGradient: LinearGradient { LinearGradient(colors: [heroStart, heroEnd], startPoint: .topLeading, endPoint: .bottomTrailing) }
    var raisedGradient: LinearGradient { LinearGradient(colors: [raisedStart, raisedEnd], startPoint: .topLeading, endPoint: .bottomTrailing) }
    var grooveGradient: LinearGradient { LinearGradient(colors: [grooveStart, grooveEnd], startPoint: .topLeading, endPoint: .bottomTrailing) }
    var keycapGradient: LinearGradient { LinearGradient(colors: [keycapStart, keycapEnd], startPoint: .topLeading, endPoint: .bottomTrailing) }
    var thumbGradient: LinearGradient { LinearGradient(colors: [thumbStart, thumbEnd], startPoint: .topLeading, endPoint: .bottomTrailing) }
    var primaryGradient: LinearGradient { LinearGradient(colors: [primaryStart, primaryEnd], startPoint: .topLeading, endPoint: .bottomTrailing) }

    func chamferGradient(_ colors: [Color]) -> LinearGradient {
        LinearGradient(colors: colors, startPoint: .topLeading, endPoint: .bottomTrailing)
    }

    private init(dark: Bool) {
        self.dark = dark
        canvasBg = dark ? N4TokensGen.darkCanvasBg : N4TokensGen.lightCanvasBg
        textPrimary = dark ? N4TokensGen.darkTextPrimary : N4TokensGen.lightTextPrimary
        textSecondary = dark ? N4TokensGen.darkTextSecondary : N4TokensGen.lightTextSecondary
        textMuted = dark ? N4TokensGen.darkTextMuted : N4TokensGen.lightTextMuted
        textOnPrimary = dark ? N4TokensGen.darkTextOnPrimary : N4TokensGen.lightTextOnPrimary
        divider = dark ? N4TokensGen.darkDivider : N4TokensGen.lightDivider
        focusRing = dark ? N4TokensGen.darkFocusRingSolid : N4TokensGen.lightFocusRingSolid
        success = dark ? N4TokensGen.darkSuccess : N4TokensGen.lightSuccess
        successIndicator = dark ? N4TokensGen.darkSuccessIndicator : N4TokensGen.lightSuccessIndicator
        successSoft = dark ? N4TokensGen.darkSuccessSoft : N4TokensGen.lightSuccessSoft
        warning = dark ? N4TokensGen.darkWarning : N4TokensGen.lightWarning
        warningSoft = dark ? N4TokensGen.darkWarningSoft : N4TokensGen.lightWarningSoft
        danger = dark ? N4TokensGen.darkDanger : N4TokensGen.lightDanger
        dangerSoft = dark ? N4TokensGen.darkDangerSoft : N4TokensGen.lightDangerSoft
        videoCanvasBg = N4TokensGen.darkStageBg
        stageBg = dark ? N4TokensGen.darkStageBg : N4TokensGen.lightCanvasBg
        stageSurface = dark ? N4TokensGen.darkStageSurface : N4TokensGen.surfaceHeroCardLightStart
        stageRaised = dark ? N4TokensGen.darkStageRaised : N4TokensGen.surfaceGrooveRecessedLightStart
        stageBorder = dark ? N4TokensGen.darkStageBorder : N4TokensGen.lightDivider
        stageText = dark ? N4TokensGen.darkStageText : N4TokensGen.lightTextPrimary
        stageMuted = dark ? N4TokensGen.darkStageMuted : N4TokensGen.lightTextSecondary
        stageAccent = dark ? N4TokensGen.darkStageAccent : N4TokensGen.lightFocusRingSolid
        stageAccentText = dark ? N4TokensGen.darkStageBg : N4TokensGen.lightTextOnPrimary
        stageDanger = dark ? N4TokensGen.darkDanger : N4TokensGen.lightDanger
        stageDangerSoft = dark ? N4TokensGen.darkDangerSoft : N4TokensGen.lightDangerSoft
        stageWarning = dark ? N4TokensGen.darkWarning : N4TokensGen.lightWarning
        stageWarningSoft = dark ? N4TokensGen.darkWarningSoft : N4TokensGen.lightWarningSoft
        stageSuccess = dark ? N4TokensGen.darkSuccess : N4TokensGen.lightSuccess
        heroStart = dark ? N4TokensGen.surfaceHeroCardDarkStart : N4TokensGen.surfaceHeroCardLightStart
        heroEnd = dark ? N4TokensGen.surfaceHeroCardDarkEnd : N4TokensGen.surfaceHeroCardLightEnd
        raisedStart = dark ? N4TokensGen.surfaceRaisedCardDarkStart : N4TokensGen.surfaceRaisedCardLightStart
        raisedEnd = dark ? N4TokensGen.surfaceRaisedCardDarkEnd : N4TokensGen.surfaceRaisedCardLightEnd
        grooveStart = dark ? N4TokensGen.surfaceGrooveRecessedDarkStart : N4TokensGen.surfaceGrooveRecessedLightStart
        grooveEnd = dark ? N4TokensGen.surfaceGrooveRecessedDarkEnd : N4TokensGen.surfaceGrooveRecessedLightEnd
        keycapStart = dark ? N4TokensGen.surfaceKeycapLightDarkStart : N4TokensGen.surfaceKeycapLightLightStart
        keycapEnd = dark ? N4TokensGen.surfaceKeycapLightDarkEnd : N4TokensGen.surfaceKeycapLightLightEnd
        thumbStart = dark ? N4TokensGen.surfaceActiveThumbDarkStart : N4TokensGen.surfaceActiveThumbLightStart
        thumbEnd = dark ? N4TokensGen.surfaceActiveThumbDarkEnd : N4TokensGen.surfaceActiveThumbLightEnd
        primaryStart = dark ? N4TokensGen.surfacePrimaryObsidianDarkStart : N4TokensGen.surfacePrimaryObsidianLightStart
        primaryEnd = dark ? N4TokensGen.surfacePrimaryObsidianDarkEnd : N4TokensGen.surfacePrimaryObsidianLightEnd
        chamferHero = dark
            ? [N4TokensGen.chamferHeroCardDarkStart, N4TokensGen.chamferHeroCardDarkMid, N4TokensGen.chamferHeroCardDarkEnd]
            : [N4TokensGen.chamferHeroCardLightStart, N4TokensGen.chamferHeroCardLightMid, N4TokensGen.chamferHeroCardLightEnd]
        chamferRaised = dark
            ? [N4TokensGen.chamferRaisedCardDarkStart, N4TokensGen.chamferRaisedCardDarkMid, N4TokensGen.chamferRaisedCardDarkEnd]
            : [N4TokensGen.chamferRaisedCardLightStart, N4TokensGen.chamferRaisedCardLightMid, N4TokensGen.chamferRaisedCardLightEnd]
        chamferGroove = dark
            ? [N4TokensGen.chamferGrooveCutDarkStart, N4TokensGen.chamferGrooveCutDarkMid, N4TokensGen.chamferGrooveCutDarkEnd]
            : [N4TokensGen.chamferGrooveCutLightStart, N4TokensGen.chamferGrooveCutLightMid, N4TokensGen.chamferGrooveCutLightEnd]
        chamferKeycap = dark
            ? [N4TokensGen.chamferKeycapDarkStart, N4TokensGen.chamferKeycapDarkMid, N4TokensGen.chamferKeycapDarkEnd]
            : [N4TokensGen.chamferKeycapLightStart, N4TokensGen.chamferKeycapLightMid, N4TokensGen.chamferKeycapLightEnd]
        chamferThumb = dark
            ? [N4TokensGen.chamferActiveThumbDarkStart, N4TokensGen.chamferActiveThumbDarkMid, N4TokensGen.chamferActiveThumbDarkEnd]
            : [N4TokensGen.chamferActiveThumbLightStart, N4TokensGen.chamferActiveThumbLightMid, N4TokensGen.chamferActiveThumbLightEnd]
        chamferPrimary = dark
            ? [N4TokensGen.chamferDarkMetallicDarkStart, N4TokensGen.chamferDarkMetallicDarkMid, N4TokensGen.chamferDarkMetallicDarkEnd]
            : [N4TokensGen.chamferDarkMetallicLightStart, N4TokensGen.chamferDarkMetallicLightMid, N4TokensGen.chamferDarkMetallicLightEnd]
        chamferStage = dark
            ? [N4TokensGen.chamferStageRimDarkStart, N4TokensGen.chamferStageRimDarkMid, N4TokensGen.chamferStageRimDarkEnd]
            : [N4TokensGen.chamferRaisedCardLightStart, N4TokensGen.chamferRaisedCardLightMid, N4TokensGen.chamferRaisedCardLightEnd]
        chamferFocus = dark
            ? [N4TokensGen.chamferFocusRingDarkStart, N4TokensGen.chamferFocusRingDarkMid, N4TokensGen.chamferFocusRingDarkEnd]
            : [N4TokensGen.chamferFocusRingLightStart, N4TokensGen.chamferFocusRingLightMid, N4TokensGen.chamferFocusRingLightEnd]
        rimWidth = N4TokensGen.chamferRaisedCardWidth
        focusWidth = N4TokensGen.chamferFocusRingWidth
        heroSpecular = dark ? N4TokensGen.shadowHeroElevation1Dark : N4TokensGen.shadowHeroElevation1Light
        heroDropFar = dark ? N4TokensGen.shadowHeroElevation2Dark : N4TokensGen.shadowHeroElevation2Light
        heroDropNear = dark ? N4TokensGen.shadowHeroElevation3Dark : N4TokensGen.shadowHeroElevation3Light
        cardSpecular = dark ? N4TokensGen.shadowCardElevation1Dark : N4TokensGen.shadowCardElevation1Light
        cardDrop = dark ? N4TokensGen.shadowCardElevation2Dark : N4TokensGen.shadowCardElevation2Light
        grooveInsetShadow = dark ? N4TokensGen.shadowGrooveInset1Dark : N4TokensGen.shadowGrooveInset1Light
        thumbSpecular = dark ? N4TokensGen.shadowThumbElevation1Dark : N4TokensGen.shadowThumbElevation1Light
        thumbDrop = dark ? N4TokensGen.shadowThumbElevation2Dark : N4TokensGen.shadowThumbElevation2Light
        ginkgoRight = dark ? N4TokensGen.brandGinkgoDarkRight : N4TokensGen.brandGinkgoLightRight
        ginkgoLeft = dark ? N4TokensGen.brandGinkgoDarkLeft : N4TokensGen.brandGinkgoLightLeft
        ginkgoStem = dark ? N4TokensGen.brandGinkgoDarkStem : N4TokensGen.brandGinkgoLightStem
    }

    static let light = N4Palette(dark: false)
    static let darkPalette = N4Palette(dark: true)

    static func resolve(dark: Bool) -> N4Palette {
        dark ? darkPalette : light
    }
}

private struct N4PaletteKey: EnvironmentKey {
    static let defaultValue: N4Palette = .light
}

extension EnvironmentValues {
    var n4Palette: N4Palette {
        get { self[N4PaletteKey.self] }
        set { self[N4PaletteKey.self] = newValue }
    }
}
