package uispec

import "fmt"

type MotionSpec struct {
	SchemaVersion int               `json:"schemaVersion"`
	Shared        SharedMotionSpec  `json:"shared"`
	Desktop       DesktopMotionSpec `json:"desktop"`
	Mobile        MobileMotionSpec  `json:"mobile"`
}

type SharedMotionSpec struct {
	DurationsMs DurationsSpec         `json:"durationsMs"`
	Springs     map[string]SpringSpec `json:"springs"`
	Interaction InteractionSpec       `json:"interaction"`
}

type DurationsSpec struct {
	Feedback    int `json:"feedback"`
	PopIn       int `json:"popIn"`
	PopOut      int `json:"popOut"`
	Dialog      int `json:"dialog"`
	Slide       int `json:"slide"`
	ReducedFade int `json:"reducedFade"`
}

type SpringSpec struct {
	DurationMs int     `json:"durationMs"`
	Bounce     float64 `json:"bounce"`
	Stiffness  float64 `json:"stiffness"`
	Damping    float64 `json:"damping"`
}

type InteractionSpec struct {
	PressScale      float32 `json:"pressScale"`
	DisabledOpacity float32 `json:"disabledOpacity"`
}

type DesktopMotionSpec struct {
	FocusedCarousel FocusedCarouselSpec `json:"focusedCarousel"`
	ToolbarPopover  ToolbarPopoverSpec  `json:"toolbarPopover"`
	SideDrawer      SideDrawerSpec      `json:"sideDrawer"`
}

type FocusedCarouselSpec struct {
	VisibleSlots     int     `json:"visibleSlots"`
	CenterScale      float32 `json:"centerScale"`
	WingScale        float32 `json:"wingScale"`
	RearScale        float32 `json:"rearScale"`
	CenterWidthPx    float32 `json:"centerWidthPx"`
	WingWidthPx      float32 `json:"wingWidthPx"`
	RearWidthPx      float32 `json:"rearWidthPx"`
	WingOverlapPx    float32 `json:"wingOverlapPx"`
	RearOverlapPx    float32 `json:"rearOverlapPx"`
	SpringDurationMs int     `json:"springDurationMs"`
	SpringBounce     float64 `json:"springBounce"`
	Stiffness        float64 `json:"stiffness"`
	Damping          float64 `json:"damping"`
}

type ToolbarPopoverSpec struct {
	EnterMs   int     `json:"enterMs"`
	ExitMs    int     `json:"exitMs"`
	OffsetYPx float32 `json:"offsetYPx"`
}

type SideDrawerSpec struct {
	DiagnosticsWidthPx float32 `json:"diagnosticsWidthPx"`
	UpdateWidthPx      float32 `json:"updateWidthPx"`
	DurationMs         int     `json:"durationMs"`
}

type MobileMotionSpec struct {
	FloatingDock FloatingDockSpec `json:"floatingDock"`
	VirtualMouse VirtualMouseSpec `json:"virtualMouse"`
	SessionHud   SessionHudSpec   `json:"sessionHud"`
}

type FloatingDockSpec struct {
	SnapStiffness float64 `json:"snapStiffness"`
	SnapDamping   float64 `json:"snapDamping"`
	IdleDelayMs   int     `json:"idleDelayMs"`
	IdleAlpha     float32 `json:"idleAlpha"`
	ActiveAlpha   float32 `json:"activeAlpha"`
	EdgeMarginDp  int     `json:"edgeMarginDp"`
}

type VirtualMouseSpec struct {
	ClickRippleMs    int     `json:"clickRippleMs"`
	ClickRippleScale float32 `json:"clickRippleScale"`
	PadDragSnapMs    int     `json:"padDragSnapMs"`
}

type SessionHudSpec struct {
	TopHudSlideMs       int     `json:"topHudSlideMs"`
	SideSheetStiffness  float64 `json:"sideSheetStiffness"`
	SideSheetDamping    float64 `json:"sideSheetDamping"`
	AutoHideHintDelayMs int     `json:"autoHideHintDelayMs"`
}

func validateMotion(m *MotionSpec) error {
	if m.SchemaVersion != 1 {
		return fmt.Errorf("unsupported schemaVersion=%d", m.SchemaVersion)
	}
	d := m.Shared.DurationsMs
	if d.Feedback <= 0 || d.PopIn <= 0 || d.PopOut <= 0 || d.Dialog <= 0 || d.Slide <= 0 || d.ReducedFade <= 0 {
		return fmt.Errorf("shared durations must all be positive")
	}
	for _, req := range []string{"snappy", "soft"} {
		sp, ok := m.Shared.Springs[req]
		if !ok || sp.DurationMs <= 0 || sp.Stiffness <= 0 || sp.Damping <= 0 {
			return fmt.Errorf("shared.springs.%s missing or non-positive", req)
		}
	}
	if m.Shared.Interaction.PressScale <= 0 || m.Shared.Interaction.PressScale >= 1 {
		return fmt.Errorf("pressScale must be in (0, 1)")
	}
	fc := m.Desktop.FocusedCarousel
	if fc.VisibleSlots != 5 || fc.SpringDurationMs <= 0 || fc.CenterScale <= fc.WingScale || fc.WingScale <= fc.RearScale {
		return fmt.Errorf("desktop.focusedCarousel invalid scale hierarchy or slot count")
	}
	if m.Mobile.FloatingDock.SnapStiffness <= 0 || m.Mobile.FloatingDock.IdleDelayMs <= 0 {
		return fmt.Errorf("mobile.floatingDock invalid parameters")
	}
	return nil
}
