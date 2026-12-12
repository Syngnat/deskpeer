package theme

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// Modal renders a full-screen backdrop and a centered dialog host. The body
// supplies its own theme surface, matching the legacy kit.ModalOverlay contract.
// Call inside kit.OverlayHost so enter and exit transitions play smoothly.
func Modal(c *ui.Context, st styles.ThemeStyle, opts ModalOpts, body func()) {
	reduceMotion := c.Preferences().ReduceMotion
	backdrop := ui.Box(c).
		Absolute().Left(0).Top(0).Right(0).Bottom(0).
		Modal().
		ZIndex(10).
		Background(BackdropColor(st))
	motion.ApplyBackdropTransition(backdrop, "modal-bg:"+opts.Label)
	if opts.DismissOnBackdrop && opts.OnDismiss != nil {
		backdrop.OnClick(opts.OnDismiss)
	}

	wrap := ui.Box(c).
		Absolute().Left(0).Top(0).Right(0).Bottom(0).
		Center().
		ZIndex(11).
		PassThrough()
	motion.ApplyModalTransition(wrap, "modal-dlg:"+opts.Label, reduceMotion).Children(func() {
		dlg := ui.Box(c).Role(ui.RoleDialog).Label(opts.Label)
		if opts.DismissOnBackdrop && opts.OnDismiss != nil && dlg.OverlayShortcut(0, ui.KeyEscape) {
			opts.OnDismiss()
		}
		dlg.Children(body)
	})
}

// BackdropColor is the theme-aware scrim behind modals and drawers.
func BackdropColor(st styles.ThemeStyle) ui.Color {
	alpha := float32(0.42)
	if st.Dark() {
		alpha = 0.68
	}
	return st.Color(styles.ColorStageBG).Alpha(alpha)
}
