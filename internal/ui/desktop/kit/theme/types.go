// Package theme holds the shared desktop kit components. Every component takes
// a styles.ThemeStyle and paints through semantic roles, so pages written once
// render with 12T/minimal flat material or N4 ceramic material without a preset
// branch inside the component.
package theme

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// ButtonVariant selects the semantic button surface.
type ButtonVariant uint8

const (
	ButtonPrimary ButtonVariant = iota
	ButtonSecondary
	ButtonDanger
	ButtonDangerSolid
	ButtonGhost
	// ButtonTool is the compact toolbar/session-panel button. Active and
	// Danger select the accent or destructive treatment respectively.
	ButtonTool
	// ButtonChip is the compact pill filter chip; Active selects the accent fill.
	ButtonChip
)

// ButtonOpts customizes height, icon, disabled, and full-width behavior.
type ButtonOpts struct {
	Key               string
	Tooltip           string
	Icon              icons.Name
	IconSVG           *ui.SVG
	TrailingIcon      icons.Name
	Leading           func(c *ui.Context)
	Height            float32
	Width             float32
	PadX              float32
	Gap               float32
	Radius            float32
	FontSize          float32
	FontWeight        int
	IconSize          float32
	Foreground        ui.Color
	HoverForeground   ui.Color
	Background        ui.Color
	HoverBackground   ui.Color
	PressedBackground ui.Color
	BorderColor       ui.Color
	BorderWidth       float32
	Active            bool
	Danger            bool
	IconOnly          bool
	NoPadding         bool
	CompactPress      bool
	Disabled          bool
	FullWidth         bool
	ReduceMotion      bool
	NoHoverPose       bool
	NoHoverSurface    bool
	NoPressedSurface  bool
	NoPressPose       bool
	NoDisabledOpacity bool
}

// SegmentItem describes a single option inside a Segmented control.
type SegmentItem struct {
	Label     string
	A11yLabel string
	Icon      icons.Name
	Badge     string
	Disabled  bool
	Tooltip   string
}

// SegmentedOpts controls track layout and selection behavior.
type SegmentedOpts struct {
	FullWidth         bool
	Pill              bool
	MinWidthZero      bool
	ReduceMotion      bool
	AutoHeight        bool
	Height            float32
	PadV              float32
	PadH              float32
	Gap               float32
	ItemHeight        float32
	ItemPadX          float32
	ItemRadius        float32
	TrackRadius       float32
	FontSize          float32
	FontWeight        int
	InactiveColor     ui.Color
	HoverBackground   ui.Color
	PressedBackground ui.Color
	NoTrackBorder     bool
	TrackBackground   ui.Color
	TrackBorderColor  ui.Color
	ThumbBorderColor  ui.Color
	OnSelect          func(int)
}

// TextFieldOpts configures a recessed text input.
type TextFieldOpts struct {
	Label       string
	Placeholder string
	Icon        icons.Name
	IconSVG     *ui.SVG
	Height      float32
	Password    bool
	ShowSecret  *bool
	ShowToggle  bool
	MaxLength   int
	Disabled    bool
	HasError    bool
	AutoFocus   bool
	Autofill    ui.AutofillKind
	OnChange    func(string)
	OnSubmit    func()
	// Value binds the input to the caller's string so edits persist.
	Value *string
	// AfterChange runs before OnChange and can reformat the bound value
	// (for example caret-aware input masks) through the live input element.
	AfterChange func(in ui.Element, value *string)
	// SelectionCaret/SelectionPending restore the caret after a reformat.
	SelectionCaret   *int
	SelectionPending *bool
	// Trailing adds an optional trailing control (clear button and so on).
	Trailing func(c *ui.Context)

	// Visual overrides; zero values keep the theme defaults.
	Radius           float32
	PadLeft          float32
	PadRight         float32
	Gap              float32
	Background       ui.Color
	BorderColor      ui.Color
	BorderWidth      float32
	FocusBorderColor ui.Color
	FocusGlow        ui.Color
	ErrorBorderColor ui.Color
	ErrorGlow        ui.Color
	IconSize         float32
	IconColor        ui.Color
	IconFocusColor   ui.Color
	TextColor        ui.Color
	PlaceholderColor ui.Color
	FontSize         float32
	ReduceMotion     bool

	// Password reveal toggle overrides. ToggleSize > 0 switches the toggle to
	// the shared ghost button with these geometry and color values.
	ToggleSize         float32
	ToggleRadius       float32
	ToggleIconSize     float32
	ToggleShowLabel    string
	ToggleHideLabel    string
	ToggleForeground   ui.Color
	ToggleCompactPress bool
}

// CardVariant selects the surface depth used by a card.
type CardVariant uint8

const (
	CardBase CardVariant = iota
	CardHero
	CardInset
	// CardDanger is the destructive/error surface (soft danger fill + border).
	CardDanger
)

// CardOpts controls card padding, gaps, radius and direction.
type CardOpts struct {
	PadV       float32
	PadH       float32
	Gap        float32
	Radius     float32
	Row        bool
	AlignStart bool
}

// SwitchPillOpts overrides the visual-only switch pill used inside rows.
type SwitchPillOpts struct {
	OnBackground    ui.Color
	OnBorder        ui.Color
	OffBackground   ui.Color
	OffBorder       ui.Color
	KnobOn          ui.Color
	KnobOff         ui.Color
	KnobBorder      ui.Color
	KnobBorderWidth float32
	NoKnobBorder    bool
	DisabledAsOff   bool
	ReduceMotion    bool
}

// ToggleRowOpts configures a switch row with title and optional description.
type ToggleRowOpts struct {
	Title        string
	Subtitle     string
	On           bool
	Disabled     bool
	ReduceMotion bool
	OnToggle     func(bool)

	// Visual overrides; zero values keep the theme defaults.
	PadV               float32
	PadH               float32
	Gap                float32
	Radius             float32
	Background         ui.Color
	ActiveBackground   ui.Color
	HoverBackground    ui.Color
	BorderColor        ui.Color
	ActiveBorderColor  ui.Color
	BorderWidth        float32
	TitleFontSize      float32
	TitleWeight        int
	TitleColor         ui.Color
	DisabledTitleColor ui.Color
	SubtitleFontSize   float32
	SubtitleColor      ui.Color
	DisabledOpacity    float32
	Switch             SwitchPillOpts
}

// ListRowOpts controls list-row padding, radius and interaction state.
type ListRowOpts struct {
	Key          string
	PadV         float32
	PadH         float32
	Gap          float32
	Radius       float32
	Disabled     bool
	ReduceMotion bool
}

// BottomBarOpts controls the floating utility bar geometry.
type BottomBarOpts struct {
	MaxWidth float32
	Height   float32
	PadH     float32
	Gap      float32
	Radius   float32
}

// ModalOpts configures backdrop dismissal and the dialog label.
type ModalOpts struct {
	Label             string
	DismissOnBackdrop bool
	OnDismiss         func()
}

// ToastOpts configures the semantic tone of a toast pill.
type ToastOpts struct {
	Tone styles.Tone

	// Key overrides the motion identity; the default is derived from text.
	Key      string
	Top      float32
	MaxWidth float32
	PadV     float32
	PadH     float32
	Gap      float32
	Radius   float32
	// NoSurface skips the themed modal surface so callers can paint an exact
	// background/border/shadow recipe.
	NoSurface    bool
	Background   ui.Color
	BorderColor  ui.Color
	BorderWidth  float32
	ShadowX      float32
	ShadowY      float32
	ShadowBlur   float32
	ShadowSpread float32
	ShadowColor  ui.Color
	DotColor     ui.Color
	DotRadius    float32
	TextColor    ui.Color
	FontSize     float32
	FontWeight   int
}

// BadgeOpts configures a compact status/badge pill.
type BadgeOpts struct {
	Background     ui.Color
	TextColor      ui.Color
	BorderColor    ui.Color
	BorderWidth    float32
	Height         float32
	PadV           float32
	PadLeft        float32
	PadRight       float32
	Gap            float32
	Radius         float32
	FontSize       float32
	FontWeight     int
	MaxWidth       float32
	SingleLine     bool
	TruncateMiddle bool
	Leading        func(c *ui.Context)
	NumericMotion  bool
	ReduceMotion   bool
}

// NavTabOpts configures one top navigation tab with an optional active thumb.
type NavTabOpts struct {
	Label        string
	Icon         icons.Name
	IconSVG      *ui.SVG
	Badge        string
	Active       bool
	ShowThumb    bool
	ThumbKey     string
	GroupKey     string
	ReduceMotion bool
	Height       float32
	PadX         float32
	Radius       float32
	Gap          float32
	FontSize     float32
	FontWeight   int
	IconSize     float32

	InactiveColor         ui.Color
	ActiveColor           ui.Color
	ActiveIconColor       ui.Color
	HoverBackground       ui.Color
	PressedBackground     ui.Color
	ThumbBackground       ui.Color
	ThumbBorderColor      ui.Color
	BadgeBackground       ui.Color
	BadgeActiveBackground ui.Color
	BadgeTextColor        ui.Color
	BadgeActiveTextColor  ui.Color

	OnClick func()
}

// MenuRowOpts configures one navigation row with an optional sliding thumb.
type MenuRowOpts struct {
	Key          string
	ThumbKey     string
	GroupKey     string
	Icon         icons.Name
	Label        string
	Badge        string
	BadgeTone    styles.Tone
	Active       bool
	Disabled     bool
	ReduceMotion bool
	ShowThumb    bool
	OnClick      func()
}
