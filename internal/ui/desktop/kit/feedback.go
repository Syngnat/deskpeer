package kit

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit/theme"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// Banner renders a ceramic inline alert/status banner with smooth enter transition.
func Banner(c *ui.Context, tok styles.Tokens, ic icons.Name, title, detail string, tone styles.Tone, right func()) ui.Element {
	tp := styles.ResolveTone(tok, tone)
	el := ui.Row(c).
		WidthPercent(100).
		Padding(10, 14).
		Gap(10).
		Radius(styles.RadiusMD).
		Background(tp.BG).
		Border(1, tp.Border).
		AlignItems(ui.Center)
	motion.ApplySurfaceTransition(el, false)
	el.Children(func() {
		if ic != 0 {
			ui.Icon(c, icons.SVG(ic)).Size(float32(icons.SizeMD), float32(icons.SizeMD)).TextColor(tp.FG).Shrink(0)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			if title != "" {
				ui.Text(c, title).FontSize(styles.TextSM).FontWeight(600).TextColor(tp.FG).SingleLine().TruncateMiddle()
			}
			if detail != "" {
				ui.Text(c, detail).FontSize(styles.TextXS).TextColor(tp.FG).LineHeight(1.35)
			}
		})
		if right != nil {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(right)
		}
	})
	return el
}

// EmptyStateCard renders the centered N4 empty-state ceramic card used in D11.
func EmptyStateCard(c *ui.Context, tok styles.Tokens, ic icons.Name, title, detail, actionLabel string, reduceMotion bool, onAction func()) {
	ui.Column(c).WidthPercent(100).Grow(1).Center().Padding(24).Children(func() {
		wrap := ui.Column(c).WidthPercent(100).MaxWidth(480)
		motion.ApplyPageTransition(wrap, "empty:"+title, reduceMotion).Children(func() {
			HeroCard(c, tok, 32, 32, 14, func() {
				ui.Column(c).WidthPercent(100).AlignItems(ui.Center).Gap(12).Children(func() {
					well := ui.Column(c).Width(52).Height(52).Radius(styles.RadiusMD).Center()
					styles.ApplySurface(well, tok, styles.SurfaceGroove, false, false).Children(func() {
						ui.Icon(c, icons.SVG(ic)).Size(float32(icons.SizeLG), float32(icons.SizeLG)).TextColor(tok.ColorTextSecondary)
					})
					ui.Text(c, title).FontSize(styles.TextLG).FontWeight(600).TextColor(tok.ColorTextPrimary)
					ui.Text(c, detail).FontSize(styles.TextSM).TextColor(tok.ColorTextSecondary).LineHeight(1.5)
					if actionLabel != "" && onAction != nil {
						KeycapButton(c, tok, actionLabel, ButtonOpts{Height: 36, ReduceMotion: reduceMotion}, onAction)
					}
				})
			})
		})
	})
}

// ProgressBar renders a ceramic recessed groove track with spring-animated fill width.
func ProgressBar(c *ui.Context, tok styles.Tokens, progress float64, tone styles.Tone) {
	if progress < 0 {
		progress = 0
	}
	if progress > 1 {
		progress = 1
	}
	fillCol := tok.SurfacePrimaryObsidian.From
	if tone != styles.ToneNeutral {
		fillCol = styles.ResolveTone(tok, tone).FG
	}
	track := ui.Box(c).WidthPercent(100).Height(7).Radius(styles.RadiusPill).Clip()
	styles.ApplySurface(track, tok, styles.SurfaceGroove, false, false).Children(func() {
		fill := ui.Box(c).WidthPercent(float32(progress * 100)).HeightPercent(100).Radius(styles.RadiusPill).Background(fillCol)
		motion.ApplyWidthTransition(fill, false)
	})
}

// OverlayHost keeps a persistent non-blocking overlay root mounted across frames so
// modals, side drawers, popovers, and toasts animate both Enter and Exit cleanly.
func OverlayHost(c *ui.Context, fn func()) {
	ui.Overlay(c, func() {
		ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).PassThrough().Children(fn)
	})
}

// ModalOverlay renders a full-screen N4 backdrop with smooth scrim fade and spring dialog pop-in.
// Call inside OverlayHost so both Enter and Exit transitions play smoothly.
func ModalOverlay(c *ui.Context, tok styles.Tokens, label string, dismissOnBackdrop bool, onDismiss func(), body func()) {
	theme.Modal(c, styles.N4Theme(tok), theme.ModalOpts{
		Label:             label,
		DismissOnBackdrop: dismissOnBackdrop,
		OnDismiss:         onDismiss,
	}, body)
}

// SideDrawerOverlay renders a right-aligned ceramic drawer with right-edge spring slide-in and exit.
// Call inside OverlayHost so both Enter and Exit transitions play smoothly.
func SideDrawerOverlay(c *ui.Context, tok styles.Tokens, label string, width float32, onClose func(), body func()) {
	if width <= 0 {
		width = 396
	}
	reduceMotion := c.Preferences().ReduceMotion
	backdrop := ui.Box(c).
		Absolute().Left(0).Top(0).Right(0).Bottom(0).
		Modal().
		ZIndex(20).
		Background(styles.BackdropColor(tok))
	motion.ApplyBackdropTransition(backdrop, "drawer-bg:"+label)
	if onClose != nil {
		backdrop.OnClick(onClose)
	}

	drawer := ui.Column(c).
		Role(ui.RoleDialog).
		Label(label).
		Absolute().Top(54).Right(16).Bottom(16).
		Width(width).
		ZIndex(21).
		Radius(styles.RadiusXL).
		Padding(20).
		Gap(14)
	styles.ApplySurface(drawer, tok, styles.SurfaceModal, false, false)
	if onClose != nil && drawer.OverlayShortcut(0, ui.KeyEscape) {
		onClose()
	}
	motion.ApplyDrawerTransition(drawer, "drawer:"+label, reduceMotion).Children(body)
}

// ToastOverlay renders a floating top-center non-blocking N4 ceramic toast pill with elastic drop-in.
// Call inside OverlayHost so both Enter and Exit transitions play smoothly.
func ToastOverlay(c *ui.Context, tok styles.Tokens, text string, tone styles.Tone) {
	theme.Toast(c, styles.N4Theme(tok), text, theme.ToastOpts{Tone: tone})
}
