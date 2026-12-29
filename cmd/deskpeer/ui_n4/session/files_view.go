package session

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// renderFileManagerStage draws the side-by-side dual-pane file explorer
// (Local left, Remote right) plus the collapsible bottom Transfer Queue bar.
func renderFileManagerStage(c *ui.Context, tok styles.Tokens, st uibridge.SessionState, act uibridge.SessionActions, reduceMotion bool) {
	fm := st.Files
	ui.Column(c).Fill().Background(tok.ColorCanvasBG).Padding(12).Gap(10).Children(func() {
		if !fm.Standalone {
			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
				ui.Icon(c, icons.SVG(icons.Folder)).Size(15, 15).TextColor(tok.ColorTextPrimary)
				ui.Text(c, act.Translate("Dual-Pane File Transfer")).FontSize(styles.TextMD).FontWeight(600).TextColor(tok.ColorTextPrimary)
				ui.Box(c).Grow(1)
				if !fm.FSSupported {
					kit.KeycapButton(c, tok, act.Translate("Quick send file…"), kit.ButtonOpts{
						Icon:         icons.FileUpload,
						Height:       28,
						ReduceMotion: reduceMotion,
					}, act.Files.QuickSendLegacy)
				}
				kit.KeycapButton(c, tok, act.Translate("Back to desktop"), kit.ButtonOpts{
					Icon:         icons.Monitor,
					Height:       28,
					ReduceMotion: reduceMotion,
				}, act.Files.Close)
			})
		}

		if !fm.FSSupported && st.Connected {
			kit.Banner(
				c, tok, icons.Info,
				act.Translate("Remote device needs an update for dual-pane browsing"),
				act.Translate("You can still send files directly to the remote download folder."),
				styles.ToneWarning,
				func() {
					kit.PrimaryButton(c, tok, act.Translate("Send file…"), kit.ButtonOpts{
						Icon:         icons.FileUpload,
						Height:       30,
						ReduceMotion: reduceMotion,
					}, act.Files.QuickSendLegacy)
				},
			)
		}

		// Main 50% / 50% side-by-side panes
		remoteWritable := fm.FSSupported && !fm.Disabled
		ui.Row(c).WidthPercent(100).Grow(1).MinHeight(0).Gap(12).Children(func() {
			renderFilePane(c, tok, fm.Local, remoteWritable, act, reduceMotion)
			renderFilePane(c, tok, fm.Remote, remoteWritable, act, reduceMotion)
		})

		// Collapsible bottom Transfer Queue bar
		renderFileTransferQueueBar(c, tok, fm, act, reduceMotion)
	})
}

func renderFileTransferQueueBar(c *ui.Context, tok styles.Tokens, fm uibridge.FileManagerState, act uibridge.SessionActions, reduceMotion bool) {
	wrap := ui.Column(c).WidthPercent(100).Radius(styles.RadiusMD).Padding(8, 12).Gap(8).Shrink(0)
	styles.ApplySurface(wrap, tok, styles.SurfaceRaised, false, false).Children(func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, act.Translate("Transfer queue")).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary).Shrink(0)
			summaryTone := styles.ToneNeutral
			if fm.ActiveTaskCount > 0 {
				summaryTone = styles.ToneAccent
			} else if fm.DoneTaskCount > 0 {
				summaryTone = styles.ToneSuccess
			}
			kit.StatusPill(c, tok, fm.QueueSummaryText, summaryTone, fm.ActiveTaskCount > 0)
			ui.Box(c).Grow(1)
			if fm.ResumableCount > 0 {
				ui.Box(c).Key("files-resume-all").Shrink(0).Children(func() {
					kit.PrimaryButton(c, tok, act.Translate("Resume all"), kit.ButtonOpts{
						Icon:         icons.Play,
						Height:       28,
						Disabled:     !fm.CanResumeAll,
						ReduceMotion: reduceMotion,
					}, act.Files.ResumeAllTasks)
				})
			}
			kit.KeycapButton(c, tok, act.Translate("Clear completed"), kit.ButtonOpts{
				Height:       28,
				Disabled:     len(fm.Tasks) == 0 || (len(fm.Tasks) == fm.ActiveTaskCount+fm.QueuedTaskCount),
				ReduceMotion: reduceMotion,
			}, act.Files.ClearCompleted)
			expandLbl := act.Translate("Expand")
			expandIc := icons.ChevronUp
			if fm.QueueExpanded {
				expandLbl = act.Translate("Collapse")
				expandIc = icons.ChevronDown
			}
			kit.KeycapButton(c, tok, expandLbl, kit.ButtonOpts{
				TrailingIcon: expandIc,
				Height:       28,
				ReduceMotion: reduceMotion,
			}, act.Files.ToggleQueue)
		})

		if fm.QueueExpanded {
			listBox := ui.Box(c).WidthPercent(100).MaxHeight(188)
			motion.ApplyCollapseTransition(listBox, "files-queue-list", reduceMotion).Children(func() {
				ui.Scroll(c).WidthPercent(100).MaxHeight(188).Children(func() {
					ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
						if len(fm.Tasks) == 0 {
							ui.Row(c).WidthPercent(100).Padding(12, 8).Center().Children(func() {
								ui.Text(c, act.Translate("No file transfers yet. Select items and click Upload or Download.")).
									FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
							})
							return
						}
						for _, t := range fm.Tasks {
							renderFileQueueTaskRow(c, tok, t, act, reduceMotion)
						}
					})
				})
			})
		}
	})
}

func renderFileQueueTaskRow(c *ui.Context, tok styles.Tokens, t uibridge.FileTransferTaskState, act uibridge.SessionActions, reduceMotion bool) {
	taskID := t.ID
	localPath := t.LocalPath
	dirLabel, dirTone := act.Translate("↑ Upload"), styles.ToneAccent
	if t.Direction == "download" {
		dirLabel, dirTone = act.Translate("↓ Download"), styles.ToneSuccess
	}
	kit.Groove(c, tok, 7, 10, 6, styles.RadiusSM, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
			kit.StatusPill(c, tok, dirLabel, dirTone, false)
			ui.Text(c, t.Name).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
			if t.Status == "active" || t.Status == "queued" {
				ui.Box(c).Width(132).Shrink(0).Children(func() {
					kit.ProgressBar(c, tok, t.Progress, styles.ToneAccent)
				})
			} else if t.Status == "done" {
				ui.Icon(c, icons.SVG(icons.Check)).Size(13, 13).TextColor(styles.ResolveTone(tok, styles.ToneSuccess).FG).Shrink(0)
			}
			detailCol := tok.ColorTextSecondary
			if t.Status == "done" {
				detailCol = styles.ResolveTone(tok, styles.ToneSuccess).FG
			} else if t.Status == "failed" {
				detailCol = styles.ResolveTone(tok, styles.ToneDanger).FG
			}
			ui.Text(c, t.Detail).FontSize(styles.TextXS).TextColor(detailCol).Shrink(0).SingleLine()
			if t.CanResume {
				kit.KeycapButton(c, tok, act.Translate("Resume"), kit.ButtonOpts{
					Icon:         icons.Play,
					Height:       24,
					ReduceMotion: reduceMotion,
				}, func() { act.Files.ResumeTask(taskID) })
			}
			if t.CanOpenDir {
				kit.KeycapButton(c, tok, act.Translate("Open folder"), kit.ButtonOpts{
					Height:       24,
					ReduceMotion: reduceMotion,
				}, func() { act.Files.OpenLocalPath(localPath) })
			}
			if t.CanCancel {
				kit.IconKeycap(c, tok, icons.Close, act.Translate("Cancel"), 24, true, false, reduceMotion, func() {
					act.Files.CancelTask(taskID)
				})
			}
		})
	})
}
