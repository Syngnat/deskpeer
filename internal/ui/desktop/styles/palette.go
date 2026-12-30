package styles

import "github.com/egoist/mygo/ui"

type SurfaceKind uint8

const (
	SurfaceHero SurfaceKind = iota
	SurfaceRaised
	SurfaceListRow
	SurfaceGroove
	SurfaceKeycap
	SurfaceThumb
	SurfacePrimary
	SurfaceStage
	SurfaceModal
)

type Tone uint8

const (
	ToneNeutral Tone = iota
	ToneSuccess
	ToneWarning
	ToneDanger
	ToneAccent
)

type TonePalette struct {
	BG     ui.Color
	Border ui.Color
	FG     ui.Color
	Dot    ui.Color
}

func ResolveTone(t Tokens, tone Tone) TonePalette {
	switch tone {
	case ToneSuccess:
		return TonePalette{
			BG:     t.ColorSuccessSoft,
			Border: t.ColorSuccess.Alpha(0.28),
			FG:     t.ColorSuccess,
			Dot:    t.ColorSuccessIndicator,
		}
	case ToneWarning:
		return TonePalette{
			BG:     t.ColorWarningSoft,
			Border: t.ColorWarning.Alpha(0.30),
			FG:     t.ColorWarning,
			Dot:    t.ColorWarning,
		}
	case ToneDanger:
		return TonePalette{
			BG:     t.ColorDangerSoft,
			Border: t.ColorDanger.Alpha(0.32),
			FG:     t.ColorDanger,
			Dot:    t.ColorDanger,
		}
	case ToneAccent:
		return TonePalette{
			BG:     t.SurfaceActiveThumb.From,
			Border: t.ColorFocusRingSolid.Alpha(0.35),
			FG:     t.ColorTextPrimary,
			Dot:    t.ColorFocusRingSolid,
		}
	default:
		return TonePalette{
			BG:     t.SurfaceGrooveRecessed.From,
			Border: t.ColorDivider,
			FG:     t.ColorTextSecondary,
			Dot:    t.ColorTextMuted,
		}
	}
}

func BackdropColor(t Tokens) ui.Color {
	if t.Dark {
		return t.ColorStageBG.Alpha(0.68)
	}
	return t.ColorStageBG.Alpha(0.42)
}

// QRColors returns high-contrast (bright background, dark module) colors for
// scannable QR codes regardless of light/dark appearance or theme preset.
func QRColors(_ Tokens) (bg, fg ui.Color) {
	return ui.Hex("#FFFFFF"), ui.Hex("#141117")
}

func Resolve(dark, highContrast bool) Tokens {
	if dark {
		return darkTokens(highContrast)
	}
	return lightTokens(highContrast)
}

func UITheme(t Tokens, prefs ui.Preferences) *ui.Theme {
	var th *ui.Theme
	if t.Dark {
		th = ui.DarkTheme()
	} else {
		th = ui.LightTheme()
	}
	th.FontSize = TextBase
	th.Font = FontSans
	prefs.Accent = ui.Color{}
	th = th.WithPreferences(prefs)
	primaryMid := t.SurfacePrimaryObsidian.From.Mix(t.SurfacePrimaryObsidian.To, 0.5)
	raisedMid := t.SurfaceRaisedCard.From.Mix(t.SurfaceRaisedCard.To, 0.5)
	keycapMid := t.SurfaceKeycapLight.From.Mix(t.SurfaceKeycapLight.To, 0.5)
	grooveMid := t.SurfaceGrooveRecessed.From.Mix(t.SurfaceGrooveRecessed.To, 0.5)
	th = th.WithAccent(primaryMid)
	th.Background = t.ColorCanvasBG
	th.Surface = raisedMid
	th.SurfaceHover = keycapMid
	th.SurfacePressed = grooveMid
	th.Border = t.ColorDivider
	th.Text = t.ColorTextPrimary
	th.TextMuted = t.ColorTextMuted
	th.Accent = primaryMid
	th.AccentHover = t.SurfacePrimaryObsidian.From
	th.AccentPressed = t.SurfacePrimaryObsidian.To
	th.AccentText = t.ColorTextOnPrimary
	th.InactiveAccent = primaryMid
	th.Danger = t.ColorDanger
	th.Success = t.ColorSuccess
	th.Focus = t.ColorFocusRingSolid
	th.Radius = RadiusMD
	th.Spacing = SpaceS1
	th.ScrollbarStyle = ScrollbarStyle(t, false)
	return th
}

// ScrollbarStyle returns a high-contrast, always-discoverable scrollbar style
// tuned either for ceramic light/dark content surfaces or dark terminal stages.
func ScrollbarStyle(t Tokens, darkSurface bool) ui.ScrollbarStyle {
	if darkSurface {
		return ui.ScrollbarStyle{
			TrackWidth: 10,
			ThumbWidth: 6,
			Radius:     3,
			MinLength:  28,
			Track:      t.ColorStageBorder.Alpha(0.32),
			Thumb:      t.ColorStageMuted.Alpha(0.58),
			Hover:      t.ColorStageText.Alpha(0.78),
			Active:     t.ColorStageAccent,
		}
	}
	return ui.ScrollbarStyle{
		TrackWidth: 10,
		ThumbWidth: 6,
		Radius:     3,
		MinLength:  28,
		Track:      t.ColorDivider.Alpha(0.32),
		Thumb:      t.ColorTextMuted.Alpha(0.48),
		Hover:      t.ColorTextSecondary.Alpha(0.74),
		Active:     t.ColorFocusRingSolid,
	}
}

func ApplyShadows(el ui.Element, layers []ShadowToken) ui.Element {
	for _, s := range layers {
		if s.Inset {
			el = el.InsetShadow(s.X, s.Y, s.Blur, s.Spread, s.Color)
		} else {
			el = el.Shadow(s.X, s.Y, s.Blur, s.Spread, s.Color)
		}
	}
	return el
}

func ApplyChamfer(el ui.Element, ch ChamferToken) ui.Element {
	return el.BorderWidth(ch.Width).BorderLinearGradient(ch.Gradient)
}

func ApplySurface(el ui.Element, t Tokens, kind SurfaceKind, hovered, focused bool) ui.Element {
	switch kind {
	case SurfaceListRow:
		bg := t.SurfaceListRowIdle.From
		border := t.ColorDivider
		if hovered {
			bg = t.SurfaceListRowIdle.To
			border = t.ChamferHoverCard.Gradient.Stops[0].Color
		}
		if focused {
			return el.Background(bg).Border(1, t.ColorFocusRingSolid).FocusRingColor(t.ColorFocusRingSolid)
		}
		return el.Background(bg).Border(1, border)
	case SurfaceGroove:
		bg := t.SurfaceGrooveRecessed.From
		border := t.ColorDivider
		if hovered {
			border = t.ChamferHoverCard.Gradient.Stops[0].Color
		}
		el = el.Background(bg)
		if focused {
			return el.Border(1, t.ColorFocusRingSolid).FocusRingColor(t.ColorFocusRingSolid)
		}
		return ApplyShadows(el.Border(1, border), t.ShadowGrooveInset)
	case SurfaceKeycap:
		bg := t.SurfaceKeycapLight.From
		border := t.ColorDivider
		if hovered {
			bg = t.SurfaceKeycapLight.To
			border = t.ChamferHoverCard.Gradient.Stops[0].Color
		}
		el = el.Background(bg)
		if focused {
			return el.Border(1, t.ColorFocusRingSolid).FocusRingColor(t.ColorFocusRingSolid)
		}
		return el.Border(1, border)
	case SurfaceThumb:
		el = el.Background(t.SurfaceActiveThumb.From)
		if focused {
			return el.Border(1, t.ColorFocusRingSolid).FocusRingColor(t.ColorFocusRingSolid)
		}
		return ApplyShadows(el.Border(1, t.ColorDivider), t.ShadowThumbElevation)
	case SurfaceStage:
		el = el.Background(t.ColorStageBG)
		return el.Border(1, t.ColorStageBorder)
	case SurfaceModal:
		el = el.LinearGradient(t.SurfaceHeroCard)
		el = ApplyChamfer(el, t.ChamferHeroCard)
		return ApplyShadows(el, t.ShadowHeroElevation)
	}

	var (
		grad    ui.LinearGradient
		chamfer ChamferToken
		shadows []ShadowToken
	)

	switch kind {
	case SurfaceHero:
		grad = t.SurfaceHeroCard
		chamfer = t.ChamferHeroCard
		shadows = t.ShadowHeroElevation
	case SurfaceRaised:
		grad = t.SurfaceRaisedCard
		chamfer = t.ChamferRaisedCard
		shadows = t.ShadowCardElevation
	case SurfacePrimary:
		grad = t.SurfacePrimaryObsidian
		chamfer = t.ChamferDarkMetallic
		shadows = t.ShadowCardElevation
	}

	el = el.LinearGradient(grad)
	if focused {
		el = el.Border(1, t.ColorFocusRingSolid).FocusRingColor(t.ColorFocusRingSolid)
	} else {
		if hovered && kind != SurfacePrimary {
			chamfer = t.ChamferHoverCard
		}
		el = ApplyChamfer(el, chamfer)
	}
	return ApplyShadows(el, shadows)
}
