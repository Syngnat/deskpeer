import SwiftUI

struct N4Palette: Sendable {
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

    static let light = N4Palette(
        dark: false,
        canvasBg: N4TokensGen.lightCanvasBg,
        textPrimary: N4TokensGen.lightTextPrimary,
        textSecondary: N4TokensGen.lightTextSecondary,
        textMuted: N4TokensGen.lightTextMuted,
        textOnPrimary: N4TokensGen.lightTextOnPrimary,
        divider: N4TokensGen.lightDivider,
        focusRing: N4TokensGen.lightFocusRingSolid,
        success: N4TokensGen.lightSuccess,
        successIndicator: N4TokensGen.lightSuccessIndicator,
        successSoft: N4TokensGen.lightSuccessSoft,
        warning: N4TokensGen.lightWarning,
        warningSoft: N4TokensGen.lightWarningSoft,
        danger: N4TokensGen.lightDanger,
        dangerSoft: N4TokensGen.lightDangerSoft,
        stageBg: N4TokensGen.lightStageBg,
        stageSurface: N4TokensGen.lightStageSurface,
        stageRaised: N4TokensGen.lightStageRaised,
        stageBorder: N4TokensGen.lightStageBorder,
        stageText: N4TokensGen.lightStageText,
        stageMuted: N4TokensGen.lightStageMuted,
        stageAccent: N4TokensGen.lightStageAccent,
        stageAccentText: N4TokensGen.darkStageBg,
        stageDanger: N4TokensGen.darkDanger,
        stageDangerSoft: N4TokensGen.darkDangerSoft,
        stageWarning: N4TokensGen.darkWarning,
        stageWarningSoft: N4TokensGen.darkWarningSoft,
        stageSuccess: N4TokensGen.darkSuccess,
        heroStart: N4TokensGen.surfaceHeroCardLightStart,
        heroEnd: N4TokensGen.surfaceHeroCardLightEnd,
        raisedStart: N4TokensGen.surfaceRaisedCardLightStart,
        raisedEnd: N4TokensGen.surfaceRaisedCardLightEnd,
        grooveStart: N4TokensGen.surfaceGrooveRecessedLightStart,
        grooveEnd: N4TokensGen.surfaceGrooveRecessedLightEnd,
        keycapStart: N4TokensGen.surfaceKeycapLightLightStart,
        keycapEnd: N4TokensGen.surfaceKeycapLightLightEnd,
        thumbStart: N4TokensGen.surfaceActiveThumbLightStart,
        thumbEnd: N4TokensGen.surfaceActiveThumbLightEnd,
        primaryStart: N4TokensGen.surfacePrimaryObsidianLightStart,
        primaryEnd: N4TokensGen.surfacePrimaryObsidianLightEnd,
        chamferHero: [N4TokensGen.chamferHeroCardLightStart, N4TokensGen.chamferHeroCardLightMid, N4TokensGen.chamferHeroCardLightEnd],
        chamferRaised: [N4TokensGen.chamferRaisedCardLightStart, N4TokensGen.chamferRaisedCardLightMid, N4TokensGen.chamferRaisedCardLightEnd],
        chamferGroove: [N4TokensGen.chamferGrooveCutLightStart, N4TokensGen.chamferGrooveCutLightMid, N4TokensGen.chamferGrooveCutLightEnd],
        chamferKeycap: [N4TokensGen.chamferKeycapLightStart, N4TokensGen.chamferKeycapLightMid, N4TokensGen.chamferKeycapLightEnd],
        chamferThumb: [N4TokensGen.chamferActiveThumbLightStart, N4TokensGen.chamferActiveThumbLightMid, N4TokensGen.chamferActiveThumbLightEnd],
        chamferPrimary: [N4TokensGen.chamferDarkMetallicLightStart, N4TokensGen.chamferDarkMetallicLightMid, N4TokensGen.chamferDarkMetallicLightEnd],
        chamferStage: [N4TokensGen.chamferStageRimLightStart, N4TokensGen.chamferStageRimLightMid, N4TokensGen.chamferStageRimLightEnd],
        chamferFocus: [N4TokensGen.chamferFocusRingLightStart, N4TokensGen.chamferFocusRingLightMid, N4TokensGen.chamferFocusRingLightEnd],
        rimWidth: N4TokensGen.chamferRaisedCardWidth,
        focusWidth: N4TokensGen.chamferFocusRingWidth,
        heroSpecular: N4TokensGen.shadowHeroElevation1Light,
        heroDropFar: N4TokensGen.shadowHeroElevation2Light,
        heroDropNear: N4TokensGen.shadowHeroElevation3Light,
        cardSpecular: N4TokensGen.shadowCardElevation1Light,
        cardDrop: N4TokensGen.shadowCardElevation2Light,
        grooveInsetShadow: N4TokensGen.shadowGrooveInset1Light,
        thumbSpecular: N4TokensGen.shadowThumbElevation1Light,
        thumbDrop: N4TokensGen.shadowThumbElevation2Light,
        ginkgoRight: N4TokensGen.brandGinkgoLightRight,
        ginkgoLeft: N4TokensGen.brandGinkgoLightLeft,
        ginkgoStem: N4TokensGen.brandGinkgoLightStem
    )

    static let darkPalette = N4Palette(
        dark: true,
        canvasBg: N4TokensGen.darkCanvasBg,
        textPrimary: N4TokensGen.darkTextPrimary,
        textSecondary: N4TokensGen.darkTextSecondary,
        textMuted: N4TokensGen.darkTextMuted,
        textOnPrimary: N4TokensGen.darkTextOnPrimary,
        divider: N4TokensGen.darkDivider,
        focusRing: N4TokensGen.darkFocusRingSolid,
        success: N4TokensGen.darkSuccess,
        successIndicator: N4TokensGen.darkSuccessIndicator,
        successSoft: N4TokensGen.darkSuccessSoft,
        warning: N4TokensGen.darkWarning,
        warningSoft: N4TokensGen.darkWarningSoft,
        danger: N4TokensGen.darkDanger,
        dangerSoft: N4TokensGen.darkDangerSoft,
        stageBg: N4TokensGen.darkStageBg,
        stageSurface: N4TokensGen.darkStageSurface,
        stageRaised: N4TokensGen.darkStageRaised,
        stageBorder: N4TokensGen.darkStageBorder,
        stageText: N4TokensGen.darkStageText,
        stageMuted: N4TokensGen.darkStageMuted,
        stageAccent: N4TokensGen.darkStageAccent,
        stageAccentText: N4TokensGen.darkStageBg,
        stageDanger: N4TokensGen.darkDanger,
        stageDangerSoft: N4TokensGen.darkDangerSoft,
        stageWarning: N4TokensGen.darkWarning,
        stageWarningSoft: N4TokensGen.darkWarningSoft,
        stageSuccess: N4TokensGen.darkSuccess,
        heroStart: N4TokensGen.surfaceHeroCardDarkStart,
        heroEnd: N4TokensGen.surfaceHeroCardDarkEnd,
        raisedStart: N4TokensGen.surfaceRaisedCardDarkStart,
        raisedEnd: N4TokensGen.surfaceRaisedCardDarkEnd,
        grooveStart: N4TokensGen.surfaceGrooveRecessedDarkStart,
        grooveEnd: N4TokensGen.surfaceGrooveRecessedDarkEnd,
        keycapStart: N4TokensGen.surfaceKeycapLightDarkStart,
        keycapEnd: N4TokensGen.surfaceKeycapLightDarkEnd,
        thumbStart: N4TokensGen.surfaceActiveThumbDarkStart,
        thumbEnd: N4TokensGen.surfaceActiveThumbDarkEnd,
        primaryStart: N4TokensGen.surfacePrimaryObsidianDarkStart,
        primaryEnd: N4TokensGen.surfacePrimaryObsidianDarkEnd,
        chamferHero: [N4TokensGen.chamferHeroCardDarkStart, N4TokensGen.chamferHeroCardDarkMid, N4TokensGen.chamferHeroCardDarkEnd],
        chamferRaised: [N4TokensGen.chamferRaisedCardDarkStart, N4TokensGen.chamferRaisedCardDarkMid, N4TokensGen.chamferRaisedCardDarkEnd],
        chamferGroove: [N4TokensGen.chamferGrooveCutDarkStart, N4TokensGen.chamferGrooveCutDarkMid, N4TokensGen.chamferGrooveCutDarkEnd],
        chamferKeycap: [N4TokensGen.chamferKeycapDarkStart, N4TokensGen.chamferKeycapDarkMid, N4TokensGen.chamferKeycapDarkEnd],
        chamferThumb: [N4TokensGen.chamferActiveThumbDarkStart, N4TokensGen.chamferActiveThumbDarkMid, N4TokensGen.chamferActiveThumbDarkEnd],
        chamferPrimary: [N4TokensGen.chamferDarkMetallicDarkStart, N4TokensGen.chamferDarkMetallicDarkMid, N4TokensGen.chamferDarkMetallicDarkEnd],
        chamferStage: [N4TokensGen.chamferStageRimDarkStart, N4TokensGen.chamferStageRimDarkMid, N4TokensGen.chamferStageRimDarkEnd],
        chamferFocus: [N4TokensGen.chamferFocusRingDarkStart, N4TokensGen.chamferFocusRingDarkMid, N4TokensGen.chamferFocusRingDarkEnd],
        rimWidth: N4TokensGen.chamferRaisedCardWidth,
        focusWidth: N4TokensGen.chamferFocusRingWidth,
        heroSpecular: N4TokensGen.shadowHeroElevation1Dark,
        heroDropFar: N4TokensGen.shadowHeroElevation2Dark,
        heroDropNear: N4TokensGen.shadowHeroElevation3Dark,
        cardSpecular: N4TokensGen.shadowCardElevation1Dark,
        cardDrop: N4TokensGen.shadowCardElevation2Dark,
        grooveInsetShadow: N4TokensGen.shadowGrooveInset1Dark,
        thumbSpecular: N4TokensGen.shadowThumbElevation1Dark,
        thumbDrop: N4TokensGen.shadowThumbElevation2Dark,
        ginkgoRight: N4TokensGen.brandGinkgoDarkRight,
        ginkgoLeft: N4TokensGen.brandGinkgoDarkLeft,
        ginkgoStem: N4TokensGen.brandGinkgoDarkStem
    )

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
