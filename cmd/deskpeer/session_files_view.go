package main

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
)

func (cs *controllerSession) renderLegacyFileManagerStage(c *ui.Context, p palette) {
	fm := cs.fileManagerSnapshot()
	ui.Column(c).Fill().Background(p.WindowBG).Padding(12).Gap(10).Children(func() {
		if !fm.Standalone {
			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
				tText(c, "Dual-Pane File Transfer").FontSize(13).FontWeight(700).TextColor(p.Text)
				ui.Box(c).Grow(1)
				if !fm.FSSupported {
					sessionToolButton(c, p, "Quick send file…", false, false, false, cs.chooseAndSendFile).Height(26)
				}
				sessionToolButton(c, p, "Back to desktop", false, false, false, cs.closeFileManager).Height(26)
			})
		}

		if !fm.FSSupported && cs.mediaConnected.Load() {
			ui.Row(c).WidthPercent(100).Padding(8, 12).Radius(8).Background(p.WarningSoft).Border(1, p.WarningBorder).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
				tText(c, "Remote device needs an update for dual-pane browsing. You can still send files directly.").FontSize(11.5).TextColor(p.Warning).Grow(1)
				sessionToolButton(c, p, "Send file…", true, false, false, cs.chooseAndSendFile).Height(26)
			})
		}

		remoteWritable := fm.FSSupported && !fm.Disabled
		ui.Row(c).WidthPercent(100).Grow(1).MinHeight(0).Gap(12).Children(func() {
			cs.renderLegacyFilePane(c, p, fm.Local, remoteWritable)
			cs.renderLegacyFilePane(c, p, fm.Remote, remoteWritable)
		})

		cs.renderLegacyFileQueueBar(c, p, fm)
	})

	if fm.Modal.Kind != "" {
		cs.renderLegacyFileModal(c, p, fm.Modal)
	}
}

func (cs *controllerSession) renderLegacyFilePane(c *ui.Context, p palette, pane uibridge.FilePaneState, fsSupported bool) {
	isRemote := pane.Side == "remote"
	side := pane.Side
	canMutate := !isRemote || fsSupported
	canDirOp := canMutate && pane.CurrentPath != ""
	canRename := canMutate && pane.SelectedCount == 1
	canDelete := canMutate && pane.SelectedCount > 0
	canTransfer := pane.ActionEnabled && pane.SelectedCount > 0

	ui.Column(c).Grow(1).MinWidth(0).HeightPercent(100).Background(p.CardBG).Border(1, p.Border).Radius(12).Padding(12).Gap(8).Clip().Children(func() {
		// Header
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(6).Shrink(0).Children(func() {
			ui.Text(c, pane.Title).FontSize(13.5).FontWeight(700).TextColor(p.Text).SingleLine().TruncateMiddle()
			if pane.Badge != "" {
				bg, fg, bdr := badgeColors(p, badgeNeutral)
				if isRemote {
					bg, fg, bdr = badgeColors(p, badgeSuccess)
				}
				ui.Box(c).Padding(2, 7).Radius(999).Background(bg).Border(1, bdr).Shrink(0).Children(func() {
					ui.Text(c, pane.Badge).FontSize(10.5).FontWeight(600).TextColor(fg).SingleLine()
				})
			}
			ui.Box(c).Grow(1)
			if isRemote {
				sessionToolButton(c, p, "← Download", true, false, !canTransfer, cs.startDownloadSelectedFiles).Height(28)
			}
			sessionToolButton(c, p, "New", false, false, !canDirOp, func() { cs.openFileManagerModal("mkdir", side) }).Height(28)
			sessionToolButton(c, p, "Rename", false, false, !canRename, func() { cs.openFileManagerModal("rename", side) }).Height(28)
			sessionToolButton(c, p, "Delete", false, true, !canDelete, func() { cs.openFileManagerModal("delete", side) }).Height(28)
			if !isRemote {
				sessionToolButton(c, p, "Upload →", true, false, !canTransfer, cs.startUploadSelectedFiles).Height(28)
			}
		})

		// Quick-access roots strip
		if len(pane.Roots) > 0 {
			ui.ScrollHorizontal(c).WidthPercent(100).Height(28).Shrink(0).Scrollbars(false).Children(func() {
				ui.Row(c).HeightPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
					for _, r := range pane.Roots {
						target := r.Path
						bg := p.SurfaceSubtle
						fg := p.TextMuted
						bdr := p.Border
						if r.Active {
							bg = p.Accent
							fg = p.AccentText
							bdr = p.AccentBorder
						}
						btn := ui.ButtonBase(c).Key("lroot:"+side+":"+r.ID).Label(r.Label).Height(24).Padding(0, 10).Radius(999).Background(bg).Border(1, bdr).Center().Shrink(0)
						btn.Children(func() {
							ui.Text(c, r.Label).FontSize(11).FontWeight(500).TextColor(fg).SingleLine()
						})
						if btn.Clicked() {
							cs.navigateFilePane(side, target)
						}
					}
				})
			})
		}

		// Navigation + Breadcrumb + Filter
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(6).Shrink(0).Children(func() {
			sessionToolButton(c, p, "↑ Up", false, false, !pane.CanGoUp, func() { cs.goUpFilePane(side) }).Height(28)
			ui.Row(c).Grow(1).MinWidth(0).Height(28).Padding(0, 8).Gap(3).Radius(7).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
				ui.ScrollHorizontal(c).Grow(1).MinWidth(0).HeightPercent(100).Scrollbars(false).Children(func() {
					ui.Row(c).HeightPercent(100).Gap(3).AlignItems(ui.Center).Children(func() {
						for i, crumb := range pane.Breadcrumbs {
							if i > 0 {
								ui.Text(c, "/").FontSize(11).TextColor(p.TextMuted).Shrink(0)
							}
							cp := crumb.Path
							fg := p.TextMuted
							if i == len(pane.Breadcrumbs)-1 {
								fg = p.Text
							}
							cb := ui.ButtonBase(c).Label(crumb.Label).Height(20).Padding(0, 4).Radius(4).Center().Shrink(0)
							if cb.Hovered() {
								cb.Background(p.FlatButtonHoverBG)
							}
							cb.Children(func() {
								ui.Text(c, crumb.Label).FontSize(11).FontWeight(500).TextColor(fg).SingleLine()
							})
							if cb.Clicked() {
								cs.navigateFilePane(side, cp)
							}
						}
					})
				})
				refreshBtn := ui.ButtonBase(c).Label(tr("Refresh")).Width(22).Height(22).Radius(5).Center().Shrink(0)
				if refreshBtn.Hovered() {
					refreshBtn.Background(p.FlatButtonHoverBG)
				}
				refreshBtn.Children(func() {
					ui.Text(c, "↻").FontSize(12).TextColor(p.TextMuted)
				})
				if refreshBtn.Clicked() {
					cs.refreshFilePane(side)
				}
			})

			buf := pane.Filter
			ui.Row(c).Width(116).Height(28).Padding(0, 8).Radius(7).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Shrink(0).Children(func() {
				in := ui.TextInputBase(c, &buf).Grow(1).HeightPercent(100).FocusRing(false).FontSize(11.5).TextColor(p.Text).Placeholder(tr("Filter…")).PlaceholderColor(p.TextMuted).Label(tr("Filter…"))
				if in.Changed() {
					cs.setFilePaneFilter(side, buf)
				}
			})
		})

		// File table
		ui.Column(c).WidthPercent(100).Grow(1).MinHeight(0).Background(p.SurfaceSubtle).Border(1, p.Border).Radius(9).Clip().Children(func() {
			ui.Row(c).WidthPercent(100).Height(30).Padding(0, 10).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
				renderLegacyFileCheckbox(c, p, tr("Select all"), pane.AllSelected, func() { cs.toggleFilePaneSelectAll(side) })
				tText(c, "Name").FontSize(11).FontWeight(600).TextColor(p.TextMuted).Grow(1).SingleLine()
				ui.Row(c).Width(74).Justify(ui.End).Shrink(0).Children(func() {
					tText(c, "Size").FontSize(11).FontWeight(600).TextColor(p.TextMuted).SingleLine()
				})
				ui.Row(c).Width(90).Justify(ui.End).Shrink(0).Children(func() {
					tText(c, "Modified").FontSize(11).FontWeight(600).TextColor(p.TextMuted).SingleLine()
				})
			})
			ui.Box(c).WidthPercent(100).Height(1).Background(p.Border).Shrink(0)

			ui.Scroll(c).WidthPercent(100).Grow(1).MinHeight(0).Children(func() {
				ui.Column(c).WidthPercent(100).Padding(4).Gap(2).Children(func() {
					if pane.ErrorText != "" {
						ui.Row(c).WidthPercent(100).Padding(10).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Text(c, pane.ErrorText).FontSize(11.5).TextColor(p.Danger).Grow(1)
							sessionToolButton(c, p, "Retry", false, false, false, func() { cs.refreshFilePane(side) }).Height(24)
						})
						return
					}
					if pane.Loading && len(pane.Entries) == 0 {
						ui.Column(c).WidthPercent(100).Padding(24).Center().Children(func() {
							tText(c, "Loading directory…").FontSize(12).TextColor(p.TextMuted)
						})
						return
					}
					if len(pane.Entries) == 0 {
						ui.Column(c).WidthPercent(100).Padding(24).Center().Children(func() {
							ui.Text(c, pane.EmptyHint).FontSize(12).TextColor(p.TextMuted)
						})
						return
					}
					for _, entry := range pane.Entries {
						ep := entry.Path
						isDir := entry.IsDir
						row := ui.Row(c).Key("lfrow:"+side+":"+ep).WidthPercent(100).Height(30).Padding(0, 6).Gap(6).Radius(6).AlignItems(ui.Center).Shrink(0)
						if entry.Selected {
							row.Background(p.AccentSoft)
						}
						row.Children(func() {
							renderLegacyFileCheckbox(c, p, entry.Name, entry.Selected, func() { cs.toggleFilePaneSelect(side, ep) })
							btn := ui.ButtonBase(c).Label(entry.Name).Grow(1).MinWidth(0).HeightPercent(100).Padding(0, 4).Gap(6).Radius(5).AlignItems(ui.Center)
							if btn.Hovered() && !entry.Selected {
								btn.Background(p.FlatButtonHoverBG)
							}
							btn.Children(func() {
								glyph := "📄"
								glyphCol := p.TextMuted
								if isDir {
									glyph = "📁"
									glyphCol = p.Warning
								}
								ui.Text(c, glyph).FontSize(12).TextColor(glyphCol).Shrink(0)
								ui.Text(c, entry.Name).FontSize(12).TextColor(p.Text).Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
								ui.Row(c).Width(74).Justify(ui.End).Shrink(0).Children(func() {
									ui.Text(c, entry.SizeLabel).FontSize(11).TextColor(p.TextMuted).SingleLine()
								})
								ui.Row(c).Width(90).Justify(ui.End).Shrink(0).Children(func() {
									ui.Text(c, entry.ModTimeText).FontSize(11).TextColor(p.TextMuted).SingleLine()
								})
							})
							if btn.Clicked() {
								cs.clickFilePaneRow(side, ep, isDir)
							}
							if isDir {
								openBtn := ui.ButtonBase(c).Label(tr("Open folder")).Width(22).Height(22).Radius(5).Center().Shrink(0)
								if openBtn.Hovered() {
									openBtn.Background(p.FlatButtonHoverBG)
								}
								openBtn.Children(func() {
									ui.Text(c, "›").FontSize(13).TextColor(p.TextMuted)
								})
								if openBtn.Clicked() {
									cs.navigateFilePane(side, ep)
								}
							}
						})
					}
				})
			})
		})
	})
}

func renderLegacyFileCheckbox(c *ui.Context, p palette, label string, checked bool, onToggle func()) {
	box := ui.ButtonBase(c).Label(label).Width(15).Height(15).Radius(4).Center().Shrink(0)
	if checked {
		box.Background(p.Accent).Border(1, p.AccentBorder)
	} else {
		box.Border(1, p.ControlBorder)
	}
	box.Children(func() {
		if checked {
			ui.Text(c, "✓").FontSize(10).FontWeight(700).TextColor(p.AccentText)
		}
	})
	if box.Clicked() && onToggle != nil {
		onToggle()
	}
}

func (cs *controllerSession) renderLegacyFileQueueBar(c *ui.Context, p palette, fm uibridge.FileManagerState) {
	ui.Column(c).WidthPercent(100).Background(p.CardBG).Border(1, p.Border).Radius(10).Padding(8, 12).Gap(8).Shrink(0).Children(func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
			tText(c, "Transfer queue").FontSize(12).FontWeight(700).TextColor(p.Text).Shrink(0)
			tone := badgeNeutral
			if fm.ActiveTaskCount > 0 {
				tone = badgeAccent
			} else if fm.DoneTaskCount > 0 {
				tone = badgeSuccess
			}
			bg, fg, bdr := badgeColors(p, tone)
			ui.Box(c).Padding(2, 8).Radius(999).Background(bg).Border(1, bdr).Shrink(0).Children(func() {
				ui.Text(c, fm.QueueSummaryText).FontSize(10.5).FontWeight(600).TextColor(fg).SingleLine()
			})
			ui.Box(c).Grow(1)
			sessionToolButton(c, p, "Clear completed", false, false, len(fm.Tasks) == fm.ActiveTaskCount+fm.QueuedTaskCount, cs.clearCompletedFileTasks).Height(26)
			toggleLabel := "Expand"
			if fm.QueueExpanded {
				toggleLabel = "Collapse"
			}
			sessionToolButton(c, p, toggleLabel, false, false, false, cs.toggleFileTransferQueue).Height(26)
		})

		if fm.QueueExpanded {
			ui.Scroll(c).WidthPercent(100).MaxHeight(180).Children(func() {
				ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
					if len(fm.Tasks) == 0 {
						ui.Row(c).WidthPercent(100).Padding(10).Center().Children(func() {
							tText(c, "No file transfers yet. Select items and click Upload or Download.").FontSize(11.5).TextColor(p.TextMuted)
						})
						return
					}
					for _, t := range fm.Tasks {
						tid := t.ID
						lp := t.LocalPath
						dirLbl := tr("Upload")
						if t.Direction == "download" {
							dirLbl = tr("Download")
						}
						ui.Column(c).WidthPercent(100).Padding(8, 10).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).Gap(5).Children(func() {
							ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
								ui.Text(c, dirLbl).FontSize(10.5).FontWeight(700).TextColor(p.AccentOnSurface).Shrink(0)
								ui.Text(c, t.Name).FontSize(11.5).FontWeight(600).TextColor(p.Text).Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
								ui.Text(c, t.Detail).FontSize(10.5).TextColor(p.TextMuted).Shrink(0).SingleLine()
								if t.CanOpenDir {
									sessionToolButton(c, p, "Open folder", false, false, false, func() { openLocalPathInOS(lp) }).Height(22)
								}
								if t.CanCancel {
									sessionToolButton(c, p, "Cancel", false, true, false, func() { cs.cancelFileTask(tid) }).Height(22)
								}
							})
							if t.Status == "active" || t.Status == "queued" {
								ui.Box(c).WidthPercent(100).Height(5).Radius(999).Background(p.FlatTrackBG).Clip().Children(func() {
									ui.Box(c).WidthPercent(float32(t.Progress * 100)).HeightPercent(100).Radius(999).Background(p.Accent)
								})
							}
						})
					}
				})
			})
		}
	})
}

func (cs *controllerSession) renderLegacyFileModal(c *ui.Context, p palette, m uibridge.FileManagerModalState) {
	if !m.Busy && c.Shortcut(0, ui.KeyEscape) {
		cs.closeFileManagerModal()
		return
	}
	if !m.Busy && m.Kind == "delete" && c.Shortcut(0, ui.KeyEnter) {
		cs.submitFileManagerModal()
		return
	}
	backdrop := ui.Column(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Background(ui.RGBA(0, 0, 0, 0.55)).Center().Modal()
	backdrop.Children(func() {
		card := ui.Column(c).Width(400).MaxWidthPercent(90).Background(p.CardBG).Border(1, p.Border).Radius(12).Padding(18).Gap(10)
		card.Children(func() {
			ui.Text(c, m.Title).FontSize(14).FontWeight(700).TextColor(p.Text)
			if strings.TrimSpace(m.Message) != "" {
				ui.Text(c, m.Message).FontSize(12).TextColor(p.TextMuted).LineHeight(1.4)
			}
			if m.Kind == "mkdir" || m.Kind == "rename" {
				buf := m.InputValue
				ui.Row(c).WidthPercent(100).Height(34).Padding(0, 10).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
					in := ui.TextInputBase(c, &buf).Grow(1).HeightPercent(100).FocusRing(false).AutoFocus().FontSize(12.5).TextColor(p.Text).Label(m.Title)
					if in.Changed() {
						cs.setFileManagerModalInput(buf)
					}
					if in.Submitted() {
						cs.submitFileManagerModal()
					}
				})
			}
			if m.ErrorText != "" {
				ui.Text(c, m.ErrorText).FontSize(11.5).TextColor(p.Danger)
			}
			ui.Row(c).WidthPercent(100).Justify(ui.End).Gap(8).Children(func() {
				sessionToolButton(c, p, "Cancel", false, false, m.Busy, cs.closeFileManagerModal).Height(30)
				if m.Kind == "delete" {
					sessionToolButton(c, p, "Delete", false, true, m.Busy, cs.submitFileManagerModal).Height(30)
				} else {
					lbl := "Create"
					if m.Kind == "rename" {
						lbl = "Rename"
					}
					sessionToolButton(c, p, lbl, true, false, m.Busy, cs.submitFileManagerModal).Height(30)
				}
			})
		})
	})
	if !m.Busy && backdrop.Clicked() {
		cs.closeFileManagerModal()
	}
}
