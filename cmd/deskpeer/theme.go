package main

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/preferences"
	"github.com/egoist/mygo/ui"
)

const appearancePreference = "appearance_mode"

const (
	appearanceSystem = 0
	appearanceLight  = 1
	appearanceDark   = 2
)

var (
	appSetThemeSource = func(s mygo.ThemeSource) { mygo.Theme.SetSource(s) }
	appSaveAppearance = func(mode int) error { return preferences.Set(appearancePreference, mode) }
)

// palette defines semantic warm-paper color tokens for DeskPeer's native desktop UI.
type palette struct {
	Dark     bool
	Mica     bool
	PresetID string

	OpaqueBG       ui.Color
	WindowBG       ui.Color
	SidebarBG      ui.Color
	TopBarBG       ui.Color
	CardBG         ui.Color
	InputBG        ui.Color
	TrackBG        ui.Color
	Surface        ui.Color
	SurfaceSubtle  ui.Color
	SurfaceHover   ui.Color
	SurfacePressed ui.Color

	NavPillBG         ui.Color
	NavPillBorder     ui.Color
	FlatNavActiveBG   ui.Color
	FlatNavHoverBG    ui.Color
	FlatTrackBG       ui.Color
	FlatThumbBG       ui.Color
	FlatButtonBG      ui.Color
	FlatButtonHoverBG ui.Color

	OverlayBG     ui.Color
	OverlayBorder ui.Color
	OverlayText   ui.Color
	HeroScrim     ui.LinearGradient

	Border        ui.Color
	BorderStrong  ui.Color
	ControlBorder ui.Color

	Text      ui.Color
	TextMuted ui.Color

	Accent           ui.Color
	AccentTop        ui.Color
	AccentBottom     ui.Color
	AccentBorder     ui.Color
	AccentGlow       ui.Color
	AccentText       ui.Color
	AccentHover      ui.Color
	AccentPressed    ui.Color
	AccentOnSurface  ui.Color
	AccentSoft       ui.Color
	AccentSoftBorder ui.Color

	BrandTop     ui.Color
	BrandBottom  ui.Color
	BrandBorder  ui.Color
	BrandGlow    ui.Color
	BrandSurface ui.Color
	BrandIcon    ui.Color
	BrandText    ui.Color

	Success       ui.Color
	SuccessSoft   ui.Color
	SuccessBorder ui.Color
	Warning       ui.Color
	WarningSoft   ui.Color
	WarningHover  ui.Color
	WarningBorder ui.Color
	Danger        ui.Color
	DangerSoft    ui.Color
	DangerBorder  ui.Color

	NeutralBadgeBG     ui.Color
	NeutralBadgeBorder ui.Color
	CardShadow         ui.Color
	ButtonShadow       ui.Color
	InsetBevel         ui.Color

	Amethyst       ui.Color
	AmethystSoft   ui.Color
	AmethystBorder ui.Color

	StageBG ui.Color
}

var (
	deskpeerLogoSVG  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24" fill="none"><path d="M12.23 1.79C13.52 1.85 14.93 1.96 16.01 2.74C16.19 2.90 16.34 3.10 16.44 3.32C16.48 3.48 16.54 3.64 16.50 3.81C16.41 4.08 16.26 4.32 16.08 4.54C12.76 8.10 11.92 13.16 12.11 17.85C12.11 18.40 12.29 18.90 12.29 19.60L12.29 21.82L11.81 22.18L11.81 19.60C11.81 18.90 11.91 18.52 11.91 17.97C11.86 17.64 11.79 17.30 11.64 17.00C9.78 13.76 6.24 12.06 2.86 10.89C2.59 10.70 2.44 10.36 2.42 10.04C2.96 6.53 5.64 3.71 8.76 2.47C8.82 2.44 8.87 2.41 8.93 2.39C9.99 2.02 11.11 1.81 12.23 1.79Z" fill="currentColor"/><path d="M17.26 4.66C19.09 6.00 21.13 7.69 21.58 10.04C21.63 10.62 21.12 11.09 20.54 11.11C19.90 11.34 19.27 11.60 18.65 11.88C16.53 12.85 14.52 14.18 13.10 16.05C13.05 11.96 14.04 7.93 16.75 5.07C16.87 4.92 16.98 4.77 17.26 4.66Z" fill="currentColor"/></svg>`))
	deskpeerBrandSVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24" fill="none"><path d="M16.43 3.66C16.55 3.93 16.68 4.21 16.91 4.42C18.78 5.68 20.60 7.26 21.45 9.43C21.51 9.62 21.57 9.83 21.58 10.04C21.59 10.36 21.46 10.71 21.17 10.89C17.79 12.04 14.35 13.82 12.46 17.00C12.32 17.26 12.24 17.55 12.20 17.85L12.01 17.85C11.81 13.16 12.65 8.10 15.97 4.54C16.15 4.32 16.30 4.08 16.39 3.81L16.43 3.66Z" fill="#DD5628"/><path d="M12.23 1.79C13.52 1.85 14.93 1.96 16.01 2.74C16.19 2.90 16.34 3.10 16.44 3.32C16.48 3.48 16.54 3.64 16.50 3.81C16.41 4.08 16.26 4.32 16.08 4.54C12.76 8.10 11.92 13.16 12.11 17.85C12.11 18.40 12.29 18.90 12.29 19.60L12.29 21.82L11.81 22.18L11.81 19.60C11.81 18.90 11.91 18.52 11.91 17.97C11.86 17.64 11.79 17.30 11.64 17.00C9.78 13.76 6.24 12.06 2.86 10.89C2.59 10.70 2.44 10.36 2.42 10.04C2.96 6.53 5.64 3.71 8.76 2.47C8.82 2.44 8.87 2.41 8.93 2.39C9.99 2.02 11.11 1.81 12.23 1.79Z" fill="#303030"/></svg>`))
	monitorSVG       = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="3.5" width="18" height="12.5" rx="2"/><path d="M8.5 20.5h7"/><path d="M12 16v4.5"/></svg>`))
	laptopSVG        = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><rect x="4" y="4.5" width="16" height="11.5" rx="2"/><path d="M2.5 19.5h19"/></svg>`))
	smartphoneSVG    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><rect x="6.5" y="2.5" width="11" height="19" rx="2.2"/><path d="M10.5 18h3"/></svg>`))
	shieldSVG        = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3l7.5 3v5.5c0 4.6-3.2 7.9-7.5 9.5-4.3-1.6-7.5-4.9-7.5-9.5V6L12 3z"/><path d="M9.5 12.2l1.8 1.8 3.5-3.6"/></svg>`))
	keySVG           = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><circle cx="7.8" cy="14.8" r="3.8"/><path d="M10.6 12L19.5 4"/><path d="M16 7l2.5 2.5"/><path d="M18.5 4.8l2.2 2.2"/></svg>`))
	linkSVG          = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M10 13.5a4.2 4.2 0 0 0 6 0l2.8-2.8a4.2 4.2 0 0 0-6-6l-1.5 1.5"/><path d="M14 10.5a4.2 4.2 0 0 0-6 0l-2.8 2.8a4.2 4.2 0 0 0 6 6l1.5-1.5"/></svg>`))
	alertSVG         = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="8.5"/><path d="M12 8.2v4.3"/><circle cx="12" cy="15.8" r="0.8" fill="currentColor" stroke="none"/></svg>`))
	infoSVG          = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="8.5"/><path d="M12 15.8v-4.3"/><circle cx="12" cy="8.2" r="0.8" fill="currentColor" stroke="none"/></svg>`))
	chevronRightSVG  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M9.5 6.5L15 12l-5.5 5.5"/></svg>`))
	chevronLeftSVG   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M14.5 6.5L9 12l5.5 5.5"/></svg>`))
	settingsSVG      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="2.6"/><path d="M9.99 6.77L10.16 4.01h3.68l0.17 2.76A5.6 5.6 0 0 1 15.52 7.65L18.00 6.41l1.84 3.19-2.31 1.52A5.6 5.6 0 0 1 17.53 12.88L19.84 14.40l-1.84 3.19-2.48-1.24A5.6 5.6 0 0 1 14.01 17.23L13.84 19.99h-3.68l-0.17-2.76A5.6 5.6 0 0 1 8.48 16.35L6.00 17.59l-1.84-3.19 2.31-1.52A5.6 5.6 0 0 1 6.47 11.12L4.16 9.60l1.84-3.19 2.48 1.24A5.6 5.6 0 0 1 9.99 6.77Z"/></svg>`))
	refreshSVG       = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M20 11a8 8 0 0 0-14.4-4.6L4 8.5"/><path d="M4 4.5v4h4"/><path d="M4 13a8 8 0 0 0 14.4 4.6L20 15.5"/><path d="M20 19.5v-4h-4"/></svg>`))
	logOutSVG        = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M9.5 20.5H5.5a2 2 0 0 1-2-2v-13a2 2 0 0 1 2-2h4"/><path d="M16 16.5l4.5-4.5L16 7.5"/><path d="M20.5 12H9.5"/></svg>`))
	mailSVG          = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><rect x="3.5" y="5" width="17" height="14" rx="2"/><path d="M3.5 7.5L12 13l8.5-5.5"/></svg>`))
	lockSVG          = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><rect x="4.5" y="11" width="15" height="9.5" rx="2"/><path d="M8 11V7.5a4 4 0 0 1 8 0V11"/></svg>`))
	eyeSVG           = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M2.5 12s3.5-6 9.5-6 9.5 6 9.5 6-3.5 6-9.5 6-9.5-6-9.5-6z"/><circle cx="12" cy="12" r="3"/></svg>`))
	eyeOffSVG        = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M17.5 17.5A10.4 10.4 0 0 1 12 18c-6 0-9.5-6-9.5-6a17.5 17.5 0 0 1 5-5.5"/><path d="M10 5.7A10.2 10.2 0 0 1 12 6c6 0 9.5 6 9.5 6a17.6 17.6 0 0 1-2.4 3.4"/><path d="M14.1 14.1a3 3 0 0 1-4.2-4.2"/><path d="M3.5 3.5l17 17"/></svg>`))
	arrowRightSVG    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M4.5 12h15"/><path d="M13 6l6.5 6-6.5 6"/></svg>`))
	playSVG          = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M6.5 4.8l12.5 7.2-12.5 7.2V4.8z"/></svg>`))
	searchSVG        = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><circle cx="10.8" cy="10.8" r="6.8"/><path d="M19.8 19.8l-3.9-3.9"/></svg>`))
	sortSVG          = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M8 4v16"/><path d="m4.5 7.5 3.5-3.5 3.5 3.5"/><path d="M16 20V4"/><path d="m12.5 16.5 3.5 3.5 3.5-3.5"/></svg>`))
	serverSVG        = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><rect x="3.5" y="4" width="17" height="6.5" rx="1.5"/><rect x="3.5" y="13.5" width="17" height="6.5" rx="1.5"/><circle cx="7.5" cy="7.25" r="0.8" fill="currentColor"/><circle cx="7.5" cy="16.75" r="0.8" fill="currentColor"/></svg>`))
	plusSVG          = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M12 5v14"/><path d="M5 12h14"/></svg>`))
	closeSVG         = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M17.5 6.5l-11 11"/><path d="M6.5 6.5l11 11"/></svg>`))
	copySVG          = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><rect x="9" y="9" width="11.5" height="11.5" rx="2"/><path d="M5 15H4.5a2 2 0 0 1-2-2V4.5a2 2 0 0 1 2-2H13a2 2 0 0 1 2 2V5"/></svg>`))
	checkSVG         = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M5 12.5l4.5 4.5L19.5 7"/></svg>`))
	clockSVG         = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="8.5"/><path d="M12 7.5V12l3 2"/></svg>`))
	keyboardSVG      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><rect x="2.5" y="5" width="19" height="14" rx="2.5"/><path d="M6.5 9.5h.01"/><path d="M10.2 9.5h.01"/><path d="M13.8 9.5h.01"/><path d="M17.5 9.5h.01"/><path d="M7.5 13h.01"/><path d="M12 13h.01"/><path d="M16.5 13h.01"/><path d="M7.5 16h9"/></svg>`))
	moreSVG          = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor"><circle cx="5" cy="12" r="1.5"/><circle cx="12" cy="12" r="1.5"/><circle cx="19" cy="12" r="1.5"/></svg>`))
	volumeSVG        = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><polygon points="11 5 6 9 2 9 2 15 6 15 11 19 11 5"/><path d="M15.5 8.5a5 5 0 0 1 0 7"/><path d="M19 6a8.5 8.5 0 0 1 0 12"/></svg>`))
	slidersSVG       = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><line x1="4" y1="7" x2="14" y2="7"/><line x1="18" y1="7" x2="20" y2="7"/><circle cx="16" cy="7" r="2"/><line x1="4" y1="17" x2="8" y2="17"/><line x1="12" y1="17" x2="20" y2="17"/><circle cx="10" cy="17" r="2"/></svg>`))
	fileUploadSVG    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M14 3.5H7a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8.5L14 3.5z"/><polyline points="14 3.5 14 8.5 19 8.5"/><path d="M12 17v-5.5"/><path d="m9.5 14 2.5-2.5 2.5 2.5"/></svg>`))
	activitySVG      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><polyline points="22 12 18 12 15 20 9 4 6 12 2 12"/></svg>`))
	chevronDownSVG   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="6 9 12 15 18 9"/></svg>`))
	allWindowsSVG    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="4" width="18" height="16" rx="2"/><line x1="3" y1="12.5" x2="21" y2="12.5"/><line x1="13" y1="4" x2="13" y2="12.5"/><line x1="9" y1="12.5" x2="9" y2="20"/><line x1="15" y1="12.5" x2="15" y2="20"/></svg>`))
	showDesktopSVG   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="3.5" width="18" height="12.5" rx="2"/><path d="M8.5 20.5h7"/><path d="M12 16v4.5"/><circle cx="7.5" cy="7.5" r="0.85" fill="currentColor" stroke="none"/><circle cx="11" cy="7.5" r="0.85" fill="currentColor" stroke="none"/><circle cx="7.5" cy="11.2" r="0.85" fill="currentColor" stroke="none"/><circle cx="11" cy="11.2" r="0.85" fill="currentColor" stroke="none"/></svg>`))
)

func lightPalette(highContrast, mica bool) palette {
	p := palette{
		Dark:               false,
		Mica:               mica,
		OpaqueBG:           ui.Hex("#F6F2F9"),
		WindowBG:           ui.Hex("#F6F2F9"),
		SidebarBG:          ui.Hex("#EFE9F4"),
		TopBarBG:           ui.Hex("#FBF9FD"),
		CardBG:             ui.Hex("#FFFFFF"),
		InputBG:            ui.Hex("#FFFFFF"),
		TrackBG:            ui.Hex("#E8E0F0"),
		Surface:            ui.Hex("#FFFFFF"),
		SurfaceSubtle:      ui.Hex("#F2ECF7"),
		SurfaceHover:       ui.Hex("#EAE2F2"),
		SurfacePressed:     ui.Hex("#DFD5EA"),
		NavPillBG:          ui.Hex("#FFFFFF"),
		NavPillBorder:      ui.Hex("#D8CDE3"),
		FlatNavActiveBG:    ui.Hex("#ECE5F3"),
		FlatNavHoverBG:     ui.Hex("#E5DCF0"),
		FlatTrackBG:        ui.Hex("#EDE6F3"),
		FlatThumbBG:        ui.Hex("#FFFFFF"),
		FlatButtonBG:       ui.Hex("#F1EBF6"),
		FlatButtonHoverBG:  ui.Hex("#E7DFF0"),
		OverlayBG:          ui.RGBA(20, 17, 23, 0.44),
		OverlayBorder:      ui.RGBA(255, 255, 255, 0.22),
		OverlayText:        ui.Hex("#F6EFFA"),
		Border:             ui.Hex("#DFD6E8"),
		BorderStrong:       ui.Hex("#C5B7D4"),
		ControlBorder:      ui.Hex("#7A6C88"),
		Text:               ui.Hex("#141117"),
		TextMuted:          ui.Hex("#5A4E66"),
		Accent:             ui.Hex("#4F46E5"),
		AccentTop:          ui.Hex("#5B52EE"),
		AccentBottom:       ui.Hex("#4338CA"),
		AccentBorder:       ui.Hex("#3730A3"),
		AccentGlow:         ui.RGBA(79, 70, 229, 0.16),
		AccentText:         ui.Hex("#FFFFFF"),
		AccentHover:        ui.Hex("#4338CA"),
		AccentPressed:      ui.Hex("#3730A3"),
		AccentOnSurface:    ui.Hex("#4338CA"),
		AccentSoft:         ui.Hex("#E7E8FF"),
		AccentSoftBorder:   ui.Hex("#C2C5FA"),
		BrandTop:           ui.Hex("#4F46E5"),
		BrandBottom:        ui.Hex("#4338CA"),
		BrandBorder:        ui.Hex("#D5CCB9"),
		BrandGlow:          ui.RGBA(79, 70, 229, 0.12),
		BrandSurface:       ui.Hex("#FDF9EE"),
		BrandIcon:          ui.Hex("#303030"),
		BrandText:          ui.Hex("#FFFFFF"),
		Success:            ui.Hex("#047857"),
		SuccessSoft:        ui.Hex("#E1F5EE"),
		SuccessBorder:      ui.Hex("#A7DFCA"),
		Warning:            ui.Hex("#8A5600"),
		WarningSoft:        ui.Hex("#F5E9D3"),
		WarningHover:       ui.Hex("#EBDCB9"),
		WarningBorder:      ui.Hex("#D2B783"),
		Danger:             ui.Hex("#B4233C"),
		DangerSoft:         ui.Hex("#FCE8EC"),
		DangerBorder:       ui.Hex("#E9BAC4"),
		NeutralBadgeBG:     ui.Hex("#EDE6F3"),
		NeutralBadgeBorder: ui.Hex("#D5C9E0"),
		CardShadow:         ui.RGBA(40, 24, 58, 0.06),
		ButtonShadow:       ui.RGBA(40, 24, 58, 0.05),
		InsetBevel:         ui.RGBA(255, 255, 255, 0.45),
		Amethyst:           ui.Hex("#6D28D9"),
		AmethystSoft:       ui.Hex("#F1E9FE"),
		AmethystBorder:     ui.Hex("#D4BFFA"),
		StageBG:            ui.Hex("#141117"),
	}
	if mica {
		p.WindowBG = ui.Transparent
		p.TopBarBG = ui.Transparent
		p.CardBG = ui.RGBA(255, 255, 255, 0.88)
		p.SurfaceSubtle = ui.RGBA(255, 255, 255, 0.62)
		p.InputBG = ui.RGBA(255, 255, 255, 0.94)
		p.Border = ui.RGBA(50, 32, 70, 0.14)
		p.NavPillBG = ui.RGBA(255, 255, 255, 0.82)
		p.NavPillBorder = ui.RGBA(50, 32, 70, 0.16)
		p.FlatNavActiveBG = ui.RGBA(50, 32, 70, 0.08)
		p.FlatNavHoverBG = ui.RGBA(50, 32, 70, 0.05)
		p.FlatTrackBG = ui.RGBA(50, 32, 70, 0.06)
		p.FlatThumbBG = ui.Hex("#FFFFFF")
		p.FlatButtonBG = ui.RGBA(50, 32, 70, 0.06)
		p.FlatButtonHoverBG = ui.RGBA(50, 32, 70, 0.10)
		p.WarningSoft = ui.RGBA(138, 86, 0, 0.14)
		p.WarningHover = ui.RGBA(138, 86, 0, 0.22)
	}
	if highContrast {
		p.Border = ui.Hex("#786B85")
		p.BorderStrong = ui.Hex("#5D506B")
		p.ControlBorder = ui.Hex("#4B3F57")
		p.TextMuted = ui.Hex("#463B52")
		p.Accent = ui.Hex("#3F37C9")
		p.AccentTop = ui.Hex("#4338CA")
		p.AccentBottom = ui.Hex("#312E81")
		p.AccentBorder = ui.Hex("#252269")
		p.AccentOnSurface = ui.Hex("#3730A3")
		p.BrandBorder = ui.Hex("#6B6254")
	}
	return p
}

func darkPalette(highContrast, mica bool) palette {
	p := palette{
		Dark:               true,
		Mica:               mica,
		OpaqueBG:           ui.Hex("#141117"),
		WindowBG:           ui.Hex("#141117"),
		SidebarBG:          ui.Hex("#18141C"),
		TopBarBG:           ui.Hex("#141117"),
		CardBG:             ui.Hex("#1D1821"),
		InputBG:            ui.Hex("#241E29"),
		TrackBG:            ui.Hex("#201A25"),
		Surface:            ui.Hex("#241E29"),
		SurfaceSubtle:      ui.Hex("#19151D"),
		SurfaceHover:       ui.Hex("#2C2533"),
		SurfacePressed:     ui.Hex("#342C3D"),
		NavPillBG:          ui.Hex("#241E29"),
		NavPillBorder:      ui.Hex("#3D3346"),
		FlatNavActiveBG:    ui.Hex("#26202C"),
		FlatNavHoverBG:     ui.Hex("#1F1A24"),
		FlatTrackBG:        ui.Hex("#1D1821"),
		FlatThumbBG:        ui.Hex("#2A2330"),
		FlatButtonBG:       ui.Hex("#241E29"),
		FlatButtonHoverBG:  ui.Hex("#2D2634"),
		OverlayBG:          ui.RGBA(10, 8, 12, 0.62),
		OverlayBorder:      ui.RGBA(246, 239, 250, 0.16),
		OverlayText:        ui.Hex("#F6EFFA"),
		Border:             ui.Hex("#322938"),
		BorderStrong:       ui.Hex("#4A3E54"),
		ControlBorder:      ui.Hex("#7E6F8E"),
		Text:               ui.Hex("#F6EFFA"),
		TextMuted:          ui.Hex("#A498B0"),
		Accent:             ui.Hex("#F0A66D"),
		AccentTop:          ui.Hex("#F4B684"),
		AccentBottom:       ui.Hex("#E29258"),
		AccentBorder:       ui.Hex("#F7C69C"),
		AccentGlow:         ui.RGBA(240, 166, 109, 0.24),
		AccentText:         ui.Hex("#141117"),
		AccentHover:        ui.Hex("#F5B784"),
		AccentPressed:      ui.Hex("#D9854B"),
		AccentOnSurface:    ui.Hex("#F0A66D"),
		AccentSoft:         ui.Hex("#2F211B"),
		AccentSoftBorder:   ui.Hex("#6B4429"),
		BrandTop:           ui.Hex("#F0A66D"),
		BrandBottom:        ui.Hex("#DE8E54"),
		BrandBorder:        ui.Hex("#E8DFCE"),
		BrandGlow:          ui.RGBA(240, 166, 109, 0.20),
		BrandSurface:       ui.Hex("#FDF9EE"),
		BrandIcon:          ui.Hex("#303030"),
		BrandText:          ui.Hex("#141117"),
		Success:            ui.Hex("#34D399"),
		SuccessSoft:        ui.Hex("#142E27"),
		SuccessBorder:      ui.Hex("#265C4B"),
		Warning:            ui.Hex("#FBBF24"),
		WarningSoft:        ui.Hex("#352814"),
		WarningHover:       ui.Hex("#45341A"),
		WarningBorder:      ui.Hex("#6E5222"),
		Danger:             ui.Hex("#FB7185"),
		DangerSoft:         ui.Hex("#381922"),
		DangerBorder:       ui.Hex("#6D2B3D"),
		NeutralBadgeBG:     ui.Hex("#241E29"),
		NeutralBadgeBorder: ui.Hex("#3B3144"),
		CardShadow:         ui.RGBA(0, 0, 0, 0.32),
		ButtonShadow:       ui.RGBA(0, 0, 0, 0.24),
		InsetBevel:         ui.RGBA(246, 239, 250, 0.06),
		Amethyst:           ui.Hex("#C06CFF"),
		AmethystSoft:       ui.Hex("#2B1B3B"),
		AmethystBorder:     ui.Hex("#5C3482"),
		StageBG:            ui.Hex("#0D0B10"),
	}
	if mica {
		p.WindowBG = ui.Transparent
		p.TopBarBG = ui.Transparent
		p.CardBG = ui.RGBA(29, 24, 33, 0.84)
		p.SurfaceSubtle = ui.RGBA(25, 21, 29, 0.72)
		p.InputBG = ui.RGBA(36, 30, 41, 0.86)
		p.Border = ui.RGBA(246, 239, 250, 0.12)
		p.NavPillBG = ui.RGBA(36, 30, 41, 0.88)
		p.NavPillBorder = ui.RGBA(246, 239, 250, 0.14)
		p.FlatNavActiveBG = ui.RGBA(240, 166, 109, 0.14)
		p.FlatNavHoverBG = ui.RGBA(246, 239, 250, 0.08)
		p.FlatTrackBG = ui.RGBA(29, 24, 33, 0.82)
		p.FlatThumbBG = ui.RGBA(42, 35, 48, 0.92)
		p.FlatButtonBG = ui.RGBA(36, 30, 41, 0.86)
		p.FlatButtonHoverBG = ui.RGBA(45, 38, 52, 0.92)
		p.WarningSoft = ui.RGBA(251, 191, 36, 0.16)
		p.WarningHover = ui.RGBA(251, 191, 36, 0.24)
	}
	if highContrast {
		p.Border = ui.Hex("#7E6F8E")
		p.BorderStrong = ui.Hex("#B8AAC6")
		p.ControlBorder = ui.Hex("#C7BAD4")
		p.TextMuted = ui.Hex("#D4CAE0")
		p.Accent = ui.Hex("#F6B885")
		p.AccentTop = ui.Hex("#FAC59A")
		p.AccentBottom = ui.Hex("#E8A068")
		p.AccentBorder = ui.Hex("#FDE0C6")
		p.AccentHover = ui.Hex("#FAC9A0")
		p.AccentPressed = ui.Hex("#E0965C")
		p.AccentText = ui.Hex("#141117")
		p.AccentOnSurface = ui.Hex("#F6B885")
		p.BrandBorder = ui.Hex("#FFFFFF")
	}
	return p
}

// minimalLightPalette holds the 极简 (minimal) theme tokens: white cards on a
// soft grey-blue canvas with a sky-blue accent.
func minimalLightPalette(highContrast, mica bool) palette {
	p := palette{
		Dark:              false,
		Mica:              mica,
		OpaqueBG:          ui.Hex("#F4F7FB"),
		WindowBG:          ui.Hex("#F4F7FB"),
		SidebarBG:         ui.Hex("#FFFFFF"),
		TopBarBG:          ui.Hex("#FFFFFF"),
		CardBG:            ui.Hex("#FFFFFF"),
		InputBG:           ui.Hex("#FFFFFF"),
		TrackBG:           ui.Hex("#EDF1F6"),
		Surface:           ui.Hex("#FFFFFF"),
		SurfaceSubtle:     ui.Hex("#F8FAFD"),
		SurfaceHover:      ui.Hex("#EEF3F9"),
		SurfacePressed:    ui.Hex("#E2E9F3"),
		NavPillBG:         ui.Hex("#FFFFFF"),
		NavPillBorder:     ui.Hex("#E6EBF2"),
		FlatNavActiveBG:   ui.Hex("#EAF0FF"),
		FlatNavHoverBG:    ui.Hex("#F1F5FB"),
		FlatTrackBG:       ui.Hex("#EDF1F6"),
		FlatThumbBG:       ui.Hex("#FFFFFF"),
		FlatButtonBG:      ui.Hex("#F1F5FA"),
		FlatButtonHoverBG: ui.Hex("#E6EDF7"),
		OverlayBG:         ui.RGBA(13, 18, 32, 0.44),
		OverlayBorder:     ui.RGBA(255, 255, 255, 0.22),
		OverlayText:       ui.Hex("#F2F5FA"),
		HeroScrim: ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
			{Color: ui.RGBA(8, 14, 26, 0), At: 0},
			{Color: ui.RGBA(8, 14, 26, 0.72), At: 1},
		}},
		Border:             ui.Hex("#E6EBF2"),
		BorderStrong:       ui.Hex("#C3CAD4"),
		ControlBorder:      ui.Hex("#68737F"),
		Text:               ui.Hex("#18212B"),
		TextMuted:          ui.Hex("#5F6A76"),
		Accent:             ui.Hex("#2961EC"),
		AccentTop:          ui.Hex("#2961EC"),
		AccentBottom:       ui.Hex("#2457D6"),
		AccentBorder:       ui.Hex("#1D46B3"),
		AccentGlow:         ui.RGBA(41, 97, 236, 0.16),
		AccentText:         ui.Hex("#FFFFFF"),
		AccentHover:        ui.Hex("#2457D6"),
		AccentPressed:      ui.Hex("#1D46B3"),
		AccentOnSurface:    ui.Hex("#2457D6"),
		AccentSoft:         ui.Hex("#EAF0FF"),
		AccentSoftBorder:   ui.Hex("#C9D8FF"),
		BrandTop:           ui.Hex("#2961EC"),
		BrandBottom:        ui.Hex("#2457D6"),
		BrandBorder:        ui.Hex("#DCE4F0"),
		BrandGlow:          ui.RGBA(41, 97, 236, 0.12),
		BrandSurface:       ui.Hex("#FFFFFF"),
		BrandIcon:          ui.Hex("#303030"),
		BrandText:          ui.Hex("#FFFFFF"),
		Success:            ui.Hex("#0B7A4B"),
		SuccessSoft:        ui.Hex("#E6F8EF"),
		SuccessBorder:      ui.Hex("#A7E3C6"),
		Warning:            ui.Hex("#A15C00"),
		WarningSoft:        ui.Hex("#FFF7E6"),
		WarningHover:       ui.Hex("#FCEBCB"),
		WarningBorder:      ui.Hex("#F5D9A0"),
		Danger:             ui.Hex("#D01B1B"),
		DangerSoft:         ui.Hex("#FEF3F2"),
		DangerBorder:       ui.Hex("#FECDCA"),
		NeutralBadgeBG:     ui.Hex("#F1F5FA"),
		NeutralBadgeBorder: ui.Hex("#DDE5EF"),
		CardShadow:         ui.RGBA(16, 24, 40, 0.06),
		ButtonShadow:       ui.RGBA(16, 24, 40, 0.05),
		InsetBevel:         ui.RGBA(255, 255, 255, 0.45),
		Amethyst:           ui.Hex("#4F46E5"),
		AmethystSoft:       ui.Hex("#EEF0FF"),
		AmethystBorder:     ui.Hex("#C7CCFF"),
		StageBG:            ui.Hex("#0B1220"),
	}
	if mica {
		p.WindowBG = ui.Transparent
		p.TopBarBG = ui.Transparent
		p.CardBG = ui.RGBA(255, 255, 255, 0.90)
		p.SurfaceSubtle = ui.RGBA(255, 255, 255, 0.64)
		p.InputBG = ui.RGBA(255, 255, 255, 0.94)
		p.Border = ui.RGBA(16, 24, 40, 0.13)
		p.NavPillBG = ui.RGBA(255, 255, 255, 0.84)
		p.NavPillBorder = ui.RGBA(16, 24, 40, 0.15)
		p.FlatNavActiveBG = ui.RGBA(45, 104, 250, 0.10)
		p.FlatNavHoverBG = ui.RGBA(16, 24, 40, 0.05)
		p.FlatTrackBG = ui.RGBA(16, 24, 40, 0.06)
		p.FlatThumbBG = ui.Hex("#FFFFFF")
		p.FlatButtonBG = ui.RGBA(16, 24, 40, 0.05)
		p.FlatButtonHoverBG = ui.RGBA(16, 24, 40, 0.09)
		p.WarningSoft = ui.RGBA(161, 92, 0, 0.14)
		p.WarningHover = ui.RGBA(161, 92, 0, 0.22)
	}
	if highContrast {
		p.Border = ui.Hex("#7A8796")
		p.BorderStrong = ui.Hex("#56616E")
		p.ControlBorder = ui.Hex("#414B57")
		p.TextMuted = ui.Hex("#465160")
		p.Accent = ui.Hex("#2457D6")
		p.AccentTop = ui.Hex("#2D68FA")
		p.AccentBottom = ui.Hex("#1D46B3")
		p.AccentBorder = ui.Hex("#163A99")
		p.AccentOnSurface = ui.Hex("#1D46B3")
		p.BrandBorder = ui.Hex("#6B7484")
	}
	return p
}

func minimalDarkPalette(highContrast, mica bool) palette {
	p := palette{
		Dark:              true,
		Mica:              mica,
		OpaqueBG:          ui.Hex("#101216"),
		WindowBG:          ui.Hex("#101216"),
		SidebarBG:         ui.Hex("#15181D"),
		TopBarBG:          ui.Hex("#101216"),
		CardBG:            ui.Hex("#1A1D23"),
		InputBG:           ui.Hex("#1A1D23"),
		TrackBG:           ui.Hex("#23272F"),
		Surface:           ui.Hex("#1A1D23"),
		SurfaceSubtle:     ui.Hex("#15181D"),
		SurfaceHover:      ui.Hex("#23272F"),
		SurfacePressed:    ui.Hex("#2B303A"),
		NavPillBG:         ui.Hex("#1A1D23"),
		NavPillBorder:     ui.Hex("#343943"),
		FlatNavActiveBG:   ui.Hex("#1D2E52"),
		FlatNavHoverBG:    ui.Hex("#23272F"),
		FlatTrackBG:       ui.Hex("#15181D"),
		FlatThumbBG:       ui.Hex("#2B303A"),
		FlatButtonBG:      ui.Hex("#1F232B"),
		FlatButtonHoverBG: ui.Hex("#272C35"),
		OverlayBG:         ui.RGBA(4, 6, 10, 0.66),
		OverlayBorder:     ui.RGBA(242, 245, 250, 0.16),
		OverlayText:       ui.Hex("#F2F5FA"),
		HeroScrim: ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
			{Color: ui.RGBA(3, 6, 12, 0), At: 0},
			{Color: ui.RGBA(3, 6, 12, 0.80), At: 1},
		}},
		Border:             ui.Hex("#343943"),
		BorderStrong:       ui.Hex("#4A5262"),
		ControlBorder:      ui.Hex("#8A94A0"),
		Text:               ui.Hex("#F2F5FA"),
		TextMuted:          ui.Hex("#A6AEBB"),
		Accent:             ui.Hex("#6E9BFF"),
		AccentTop:          ui.Hex("#7DA6FF"),
		AccentBottom:       ui.Hex("#5B8CFF"),
		AccentBorder:       ui.Hex("#A9C4FF"),
		AccentGlow:         ui.RGBA(110, 155, 255, 0.24),
		AccentText:         ui.Hex("#0B1220"),
		AccentHover:        ui.Hex("#82AAFF"),
		AccentPressed:      ui.Hex("#517FE8"),
		AccentOnSurface:    ui.Hex("#8FB0FF"),
		AccentSoft:         ui.Hex("#1D2E52"),
		AccentSoftBorder:   ui.Hex("#35508C"),
		BrandTop:           ui.Hex("#6E9BFF"),
		BrandBottom:        ui.Hex("#5B8CFF"),
		BrandBorder:        ui.Hex("#E6EBF2"),
		BrandGlow:          ui.RGBA(110, 155, 255, 0.20),
		BrandSurface:       ui.Hex("#F7FAFF"),
		BrandIcon:          ui.Hex("#303030"),
		BrandText:          ui.Hex("#0B1220"),
		Success:            ui.Hex("#34D399"),
		SuccessSoft:        ui.Hex("#12281F"),
		SuccessBorder:      ui.Hex("#245C46"),
		Warning:            ui.Hex("#F6B94A"),
		WarningSoft:        ui.Hex("#2E2413"),
		WarningHover:       ui.Hex("#3E3018"),
		WarningBorder:      ui.Hex("#6A5120"),
		Danger:             ui.Hex("#FF6B6B"),
		DangerSoft:         ui.Hex("#3A1A1E"),
		DangerBorder:       ui.Hex("#732F38"),
		NeutralBadgeBG:     ui.Hex("#1F232B"),
		NeutralBadgeBorder: ui.Hex("#343A45"),
		CardShadow:         ui.RGBA(0, 0, 0, 0.36),
		ButtonShadow:       ui.RGBA(0, 0, 0, 0.28),
		InsetBevel:         ui.RGBA(242, 245, 250, 0.06),
		Amethyst:           ui.Hex("#A5B4FC"),
		AmethystSoft:       ui.Hex("#23284A"),
		AmethystBorder:     ui.Hex("#454E8C"),
		StageBG:            ui.Hex("#0A0D12"),
	}
	if mica {
		p.WindowBG = ui.Transparent
		p.TopBarBG = ui.Transparent
		p.CardBG = ui.RGBA(26, 29, 35, 0.84)
		p.SurfaceSubtle = ui.RGBA(21, 24, 29, 0.72)
		p.InputBG = ui.RGBA(26, 29, 35, 0.86)
		p.Border = ui.RGBA(242, 245, 250, 0.12)
		p.NavPillBG = ui.RGBA(26, 29, 35, 0.88)
		p.NavPillBorder = ui.RGBA(242, 245, 250, 0.14)
		p.FlatNavActiveBG = ui.RGBA(110, 155, 255, 0.16)
		p.FlatNavHoverBG = ui.RGBA(242, 245, 250, 0.08)
		p.FlatTrackBG = ui.RGBA(26, 29, 35, 0.82)
		p.FlatThumbBG = ui.RGBA(43, 48, 58, 0.92)
		p.FlatButtonBG = ui.RGBA(31, 35, 43, 0.86)
		p.FlatButtonHoverBG = ui.RGBA(39, 44, 53, 0.92)
		p.WarningSoft = ui.RGBA(246, 185, 74, 0.16)
		p.WarningHover = ui.RGBA(246, 185, 74, 0.24)
	}
	if highContrast {
		p.Border = ui.Hex("#6D7788")
		p.BorderStrong = ui.Hex("#B7C1CF")
		p.ControlBorder = ui.Hex("#C7D0DD")
		p.TextMuted = ui.Hex("#D2D9E3")
		p.Accent = ui.Hex("#91B5FF")
		p.AccentTop = ui.Hex("#A3C1FF")
		p.AccentBottom = ui.Hex("#7EA4F5")
		p.AccentBorder = ui.Hex("#C9DBFF")
		p.AccentHover = ui.Hex("#A3C1FF")
		p.AccentPressed = ui.Hex("#6E97EB")
		p.AccentText = ui.Hex("#0B1220")
		p.AccentOnSurface = ui.Hex("#A9C6FF")
		p.BrandBorder = ui.Hex("#FFFFFF")
	}
	return p
}

func themeSourceForAppearance(mode int) mygo.ThemeSource {
	switch mode {
	case appearanceLight:
		return mygo.ThemeLight
	case appearanceDark:
		return mygo.ThemeDark
	default:
		return mygo.ThemeSystem
	}
}

func (a *app) loadAppearancePreference() {
	a.appearance = appearanceSystem
	if a.localPrefs.AccountPrefs.ColorMode != "" {
		a.appearance = appearanceStringToMode(a.localPrefs.AccountPrefs.ColorMode)
	}
	var saved int
	if preferences.Get(appearancePreference, &saved) && saved >= appearanceSystem && saved <= appearanceDark {
		a.appearance = saved
	}
	appSetThemeSource(themeSourceForAppearance(a.appearance))
}

func (a *app) setAppearance(mode int) {
	if mode < appearanceSystem || mode > appearanceDark {
		mode = appearanceSystem
	}
	a.appearance = mode
	appSetThemeSource(themeSourceForAppearance(a.appearance))
	a.syncSessionWindowTheme()
	a.invalidateSessionWindow()
	a.syncHostOverlayWindowTheme()
	if err := appSaveAppearance(a.appearance); err != nil {
		log.Printf("save appearance: %v", err)
	}
}

func (a *app) resolvePalette(c *ui.Context, mica bool) palette {
	dark := false
	if base := c.Theme(); base != nil {
		dark = base.Dark
	}
	switch a.appearance {
	case appearanceLight:
		dark = false
	case appearanceDark:
		dark = true
	}
	hc := c.Preferences().HighContrast
	presetID := ResolveThemePreset(a.accountPrefs.ThemePreset).ID
	var p palette
	if presetID == PresetIDMinimal {
		if dark {
			p = minimalDarkPalette(hc, mica)
		} else {
			p = minimalLightPalette(hc, mica)
		}
	} else if dark {
		p = darkPalette(hc, mica)
	} else {
		p = lightPalette(hc, mica)
	}
	p.PresetID = presetID
	return p
}

func (p palette) uiTheme(prefs ui.Preferences) *ui.Theme {
	var t *ui.Theme
	if p.Dark {
		t = ui.DarkTheme()
	} else {
		t = ui.LightTheme()
	}
	// Apply system accessibility preferences while keeping DeskPeer's paper-and-moss palette.
	t.FontSize = 13
	prefs.Accent = ui.Color{}
	t = t.WithPreferences(prefs)
	t = t.WithAccent(p.Accent)
	t.Background = p.OpaqueBG
	t.Surface = p.Surface
	t.SurfaceHover = p.SurfaceHover
	t.SurfacePressed = p.SurfacePressed
	t.Border = p.Border
	t.Text = p.Text
	t.TextMuted = p.TextMuted
	t.Accent = p.Accent
	t.AccentHover = p.AccentHover
	t.AccentPressed = p.AccentPressed
	t.AccentText = p.AccentText
	t.InactiveAccent = p.Accent
	t.Danger = p.Danger
	t.Success = p.Success
	t.Focus = p.AccentOnSurface
	t.Radius = 8
	t.Spacing = 4
	t.ScrollbarStyle = p.scrollbarStyle(false)
	return t
}

func (p palette) scrollbarStyle(darkSurface bool) ui.ScrollbarStyle {
	if darkSurface {
		return ui.ScrollbarStyle{
			TrackWidth: 10,
			ThumbWidth: 6,
			Radius:     3,
			MinLength:  28,
			Track:      ui.RGBA(148, 163, 184, 0.16),
			Thumb:      ui.RGBA(148, 163, 184, 0.52),
			Hover:      ui.RGBA(226, 232, 240, 0.78),
			Active:     p.Accent,
		}
	}
	return ui.ScrollbarStyle{
		TrackWidth: 10,
		ThumbWidth: 6,
		Radius:     3,
		MinLength:  28,
		Track:      p.Border.Alpha(0.35),
		Thumb:      p.TextMuted.Alpha(0.48),
		Hover:      p.Text.Alpha(0.68),
		Active:     p.Accent,
	}
}
