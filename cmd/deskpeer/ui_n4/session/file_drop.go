package session

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// renderVideoFileDropOverlay renders a non-focus-stealing N4 Ceramic drop hint
// over the remote desktop video stage while external OS files are dragged over it.
func renderVideoFileDropOverlay(c *ui.Context, tok styles.Tokens, allowed bool, act uibridge.SessionActions) {
	tone := styles.ToneAccent
	title := act.Translate("Drop files or folders to send to remote device")
	subtitle := act.Translate("Saved to the remote DeskPeer Downloads folder")
	if !allowed {
		tone = styles.ToneWarning
		title = act.Translate("File transfer is disabled for this session")
		subtitle = act.Translate("Enable file transfer permission on the remote device first")
	}
	resolved := styles.ResolveTone(tok, tone)
	ui.Column(c).
		Absolute().
		Top(14).Right(14).Bottom(14).Left(14).
		Radius(styles.RadiusLG).
		Background(styles.BackdropColor(tok)).
		Border(2, resolved.Border).
		Center().
		PassThrough().
		Children(func() {
			card := ui.Column(c).Padding(18, 26).Radius(styles.RadiusLG).Gap(8).AlignItems(ui.Center).PassThrough()
			styles.ApplySurface(card, tok, styles.SurfaceModal, false, false).Children(func() {
				ui.Column(c).Width(42).Height(42).Radius(styles.RadiusPill).Background(resolved.BG).Border(1, resolved.Border).Center().PassThrough().Children(func() {
					ui.Icon(c, icons.SVG(icons.FileUpload)).Size(20, 20).TextColor(resolved.FG).PassThrough()
				})
				ui.Text(c, title).FontSize(styles.TextMD).FontWeight(700).TextColor(tok.ColorTextPrimary).PassThrough()
				ui.Text(c, subtitle).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).PassThrough()
			})
		})
}

// renderFileTransferCard renders the persistent N4 Ceramic file transfer card.
func renderFileTransferCard(c *ui.Context, tok styles.Tokens, ft uibridge.FileTransferCardState, act uibridge.SessionActions, reduceMotion bool) {
	pct := 0.0
	if ft.TotalBytes > 0 {
		pct = float64(ft.SentBytes) / float64(ft.TotalBytes)
	} else if !ft.Active {
		pct = 1.0
	}
	ui.Box(c).Absolute().Right(14).Bottom(14).Width(330).Children(func() {
		card := ui.Column(c).WidthPercent(100).Padding(12, 14).Gap(8).Radius(styles.RadiusLG)
		styles.ApplySurface(card, tok, styles.SurfaceModal, false, false)
		motion.ApplyModalTransition(card, "file-transfer-card", reduceMotion).Children(func() {
			ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.SVG(icons.FileUpload)).Size(14, 14).TextColor(tok.ColorTextPrimary)
				ui.Text(c, ft.FileName).FontSize(styles.TextSM).FontWeight(700).TextColor(tok.ColorTextPrimary).Grow(1).SingleLine().TruncateMiddle()
				kit.IconKeycap(c, tok, icons.Close, act.Translate("Dismiss"), 24, true, false, reduceMotion, act.DismissFileTransfer)
			})
			kit.ProgressBar(c, tok, pct, mapToastTone(ft.Tone))
			ui.Text(c, ft.Detail).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).SingleLine().TruncateMiddle()
			renderFileTransferCardAction(c, tok, ft, act, reduceMotion)
		})
	})
}

// renderFileTransferCardAction renders the optional action button (e.g. Cancel
// or Copy to clipboard) inside the persistent N4 file transfer card.
func renderFileTransferCardAction(c *ui.Context, tok styles.Tokens, ft uibridge.FileTransferCardState, act uibridge.SessionActions, reduceMotion bool) {
	if !ft.HasAction || ft.ActionLabel == "" {
		return
	}
	ui.Row(c).WidthPercent(100).Justify(ui.End).Children(func() {
		kit.PrimaryButton(c, tok, ft.ActionLabel, kit.ButtonOpts{
			Height:       28,
			ReduceMotion: reduceMotion,
		}, act.TriggerFileTransferAction)
	})
}
