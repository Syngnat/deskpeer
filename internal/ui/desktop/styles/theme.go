package styles

import "github.com/egoist/mygo/ui"

// ColorRole names a semantic color shared by the desktop kit. Themes map these
// roles to their own palette; components never read a theme preset directly.
type ColorRole uint8

const (
	ColorCanvas ColorRole = iota
	ColorSurface
	ColorSurfaceAlt
	ColorSurfaceHover
	ColorBorder
	ColorControlBorder
	ColorTextPrimary
	ColorTextSecondary
	ColorTextMuted
	ColorTextOnPrimary
	ColorAccent
	ColorAccentSoft
	ColorAccentBorder
	ColorAccentText
	ColorDanger
	ColorDangerSoft
	ColorSuccess
	ColorSuccessSoft
	ColorWarning
	ColorWarningSoft
	ColorFocusRing
	ColorDivider
	ColorStageBG
	ColorStageSurface
	ColorStageBorder
	ColorStageText
	ColorStageMuted
	ColorStageAccent
	ColorStageAccentText
	ColorVideoCanvas
	ColorKeycap
	ColorPrimaryFill
	ColorSwitchKnob
)

// TextRole names a semantic text style. Components resolve size and weight
// through ThemeStyle so 12T, N4 and minimal can use different type scales.
type TextRole uint8

const (
	TextRoleBody TextRole = iota
	TextRoleLabel
	TextRoleCaption
	TextRoleTitle
	TextRoleMono
)

// SpaceRole names a spacing step.
type SpaceRole uint8

const (
	SpaceRoleXS SpaceRole = iota
	SpaceRoleSM
	SpaceRoleMD
	SpaceRoleLG
	SpaceRoleXL
)

// RadiusRole names a corner radius step.
type RadiusRole uint8

const (
	RadiusRoleXS RadiusRole = iota
	RadiusRoleSM
	RadiusRoleMD
	RadiusRoleLG
	RadiusRoleXL
	RadiusRolePill
)

// SurfaceRole names a semantic surface. The theme decides whether that surface
// is flat (solid fill + border) or ceramic (gradient + chamfer + shadows).
type SurfaceRole uint8

const (
	RolePrimary SurfaceRole = iota
	RoleKeycap
	RoleDanger
	RoleDangerSolid
	RoleCard
	RoleHero
	RoleListRow
	RoleGroove
	RoleThumb
	RoleStage
	RoleModal
	RoleSecondary
	RoleGhost
)

// SurfaceState carries the interaction state a component wants painted.
type SurfaceState struct {
	Hovered  bool
	Pressed  bool
	Focused  bool
	Selected bool
	Disabled bool
}

// ThemeStyle is the boundary between shared kit components and a visual theme.
// Components only read semantic roles; they never inspect a preset ID.
type ThemeStyle interface {
	ID() string
	Dark() bool
	Color(ColorRole) ui.Color
	FontSize(TextRole) float32
	FontWeight(TextRole) int
	Space(SpaceRole) float32
	Radius(RadiusRole) float32
	Tone(Tone) TonePalette
	ApplySurface(el ui.Element, role SurfaceRole, state SurfaceState) ui.Element
}
