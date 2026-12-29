package main

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
)

func (cs *controllerSession) renderLegacyFileManagerStage(c *ui.Context, p palette) {
	fm := cs.fileManagerSnapshot()
	ui.Column(c).Fill().Background(p.WindowBG).Padding(14).Gap(12).Children(func() {
		if !fm.Standalone {
			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
				ui.Icon(c, icons.SVG(icons.Folder)).Size(15, 15).TextColor(p.Accent)
				tText(c, "Dual-Pane File Transfer").FontSize(13.5).FontWeight(700).TextColor(p.Text)
				ui.Box(c).Grow(1)
				if !fm.FSSupported {
					legacyFileOutlineButton(c, p, icons.FileUpload, "Quick send file…", false, false, cs.chooseAndSendFile)
				}
				legacyFileOutlineButton(c, p, icons.Monitor, "Back to desktop", false, false, cs.closeFileManager)
			})
		}

		if !fm.FSSupported && cs.mediaConnected.Load() {
			ui.Row(c).WidthPercent(100).Padding(9, 12).Radius(10).Background(p.WarningSoft).Border(1, p.WarningBorder).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
				ui.Icon(c, icons.SVG(icons.Info)).Size(15, 15).TextColor(p.Warning).Shrink(0)
				tText(c, "Remote device needs an update for dual-pane browsing. You can still send files directly.").FontSize(11.5).TextColor(p.Warning).Grow(1)
				legacyFilePrimaryButton(c, p, "Send file…", false, cs.chooseAndSendFile)
			})
		}

		remoteWritable := fm.FSSupported && !fm.Disabled
		ui.Row(c).WidthPercent(100).Grow(1).MinHeight(0).Gap(14).Children(func() {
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

	card := ui.Column(c).
		Grow(1).
		MinWidth(0).
		HeightPercent(100).
		Background(p.CardBG).
		Border(1, p.Border).
		Radius(12).
		Shadow(0, 2, 10, 0, p.CardShadow).
		Clip()
	dropHighlight := false
	if isRemote {
		if dropped := card.DroppedFiles(); len(dropped) > 0 {
			cs.handleDroppedLocalPaths(dropped, pane.CurrentPath)
		}
		if payload, ok := ui.Drop[uibridge.FilePaneDragPayload](card); ok && payload.Side == "local" {
			cs.dragUploadLocalEntry(payload.Path)
		}
		if card.FileDragOver() {
			dropHighlight = true
		} else if payload, ok := ui.DragOver[uibridge.FilePaneDragPayload](card); ok && payload.Side == "local" {
			dropHighlight = true
		}
	} else {
		if payload, ok := ui.Drop[uibridge.FilePaneDragPayload](card); ok && payload.Side == "remote" {
			cs.dragDownloadRemoteEntry(payload.Path)
		}
		if payload, ok := ui.DragOver[uibridge.FilePaneDragPayload](card); ok && payload.Side == "remote" {
			dropHighlight = true
		}
	}
	if dropHighlight {
		card.Border(2, p.Accent)
	}
	card.Children(func() {
		// 1. Elevated Pane Header
		ui.Row(c).WidthPercent(100).Padding(11, 14).Gap(8).AlignItems(ui.Center).Background(p.TopBarBG).Shrink(0).Children(func() {
			wellBG, wellFG, wellIcon := p.AccentSoft, p.Accent, icons.Laptop
			if isRemote {
				wellBG, wellFG, wellIcon = p.SuccessSoft, p.Success, icons.Monitor
			}
			ui.Column(c).Width(34).Height(34).Radius(17).Background(wellBG).Center().Shrink(0).Children(func() {
				ui.Icon(c, icons.SVG(wellIcon)).Size(17, 17).TextColor(wellFG)
			})
			ui.Column(c).Gap(2).MinWidth(0).Grow(1).Children(func() {
				ui.Text(c, pane.Title).FontSize(13.5).FontWeight(700).TextColor(p.Text).SingleLine().TruncateMiddle()
				if pane.Badge != "" {
					ui.Row(c).AlignItems(ui.Center).Children(func() {
						bg, fg, bdr := p.NeutralBadgeBG, p.TextMuted, p.NeutralBadgeBorder
						if isRemote {
							bg, fg, bdr = p.SuccessSoft, p.Success, p.SuccessBorder
						}
						ui.Box(c).Padding(1, 7).Radius(999).Background(bg).Border(1, bdr).Shrink(0).Children(func() {
							ui.Text(c, pane.Badge).FontSize(10).FontWeight(600).TextColor(fg).SingleLine()
						})
					})
				}
			})

			ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
				if isRemote {
					dlLabel := tr("← Download")
					if pane.SelectedCount > 0 {
						dlLabel = trf("← Download %d", pane.SelectedCount)
					}
					legacyFilePrimaryButton(c, p, dlLabel, !canTransfer, cs.startDownloadSelectedFiles)
				}
				legacyFileOutlineButton(c, p, 0, "New", false, !canDirOp, func() { cs.openFileManagerModal("mkdir", side) })
				legacyFileOutlineButton(c, p, 0, "Rename", false, !canRename, func() { cs.openFileManagerModal("rename", side) })
				legacyFileIconButton(c, p, icons.Trash, "Delete", true, !canDelete, func() { cs.openFileManagerModal("delete", side) })
				if !isRemote {
					upLabel := tr("Upload →")
					if pane.SelectedCount > 0 {
						upLabel = trf("Upload %d →", pane.SelectedCount)
					}
					legacyFilePrimaryButton(c, p, upLabel, !canTransfer, cs.startUploadSelectedFiles)
				}
			})
		})
		ui.Box(c).WidthPercent(100).Height(1).Background(p.Border).Shrink(0)

		// 2. Clean Quick Locations Row
		if len(pane.Roots) > 0 {
			ui.Box(c).WidthPercent(100).Padding(8, 14, 4, 14).Shrink(0).Children(func() {
				ui.ScrollHorizontal(c).WidthPercent(100).Height(28).Scrollbars(false).Children(func() {
					ui.Row(c).HeightPercent(100).Gap(4).AlignItems(ui.Center).Children(func() {
						for _, r := range pane.Roots {
							target := r.Path
							btn := ui.ButtonBase(c).
								Key("lroot:"+side+":"+r.ID).
								Label(r.Label).
								Height(26).
								Padding(0, 10).
								Radius(7).
								Center().
								Shrink(0)
							fg := p.TextMuted
							weight := 500
							if r.Active {
								btn.Background(p.AccentSoft).Border(1, p.AccentSoftBorder)
								fg = p.AccentOnSurface
								weight = 600
							} else if btn.Hovered() {
								btn.Background(p.SurfaceHover)
								fg = p.Text
							}
							btn.Children(func() {
								ui.Text(c, r.Label).FontSize(11.5).FontWeight(weight).TextColor(fg).SingleLine()
							})
							if btn.Clicked() {
								cs.navigateFilePane(side, target)
							}
						}
					})
				})
			})
		}

		// 3. Recessed Breadcrumb Bar + Rounded Search Filter
		ui.Row(c).WidthPercent(100).Padding(4, 14, 10, 14).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Row(c).Grow(1).MinWidth(0).Height(32).Padding(0, 6).Gap(4).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
				upBtn := ui.ButtonBase(c).Label(tr("Up")).Tooltip(tr("Up")).Width(24).Height(24).Radius(5).Center().Disabled(!pane.CanGoUp).Shrink(0)
				if upBtn.Hovered() && pane.CanGoUp {
					upBtn.Background(p.SurfaceHover)
				}
				upCol := p.Text
				if !pane.CanGoUp {
					upCol = p.BorderStrong
				}
				upBtn.Children(func() {
					ui.Icon(c, icons.SVG(icons.ArrowUp)).Size(13, 13).TextColor(upCol)
				})
				if upBtn.Clicked() && pane.CanGoUp {
					cs.goUpFilePane(side)
				}

				ui.Box(c).Width(1).Height(15).Background(p.Border).Shrink(0)

				ui.ScrollHorizontal(c).Grow(1).MinWidth(0).HeightPercent(100).Scrollbars(false).Children(func() {
					ui.Row(c).HeightPercent(100).Gap(2).AlignItems(ui.Center).Children(func() {
						for i, crumb := range pane.Breadcrumbs {
							if i > 0 {
								ui.Icon(c, icons.SVG(icons.ChevronRight)).Size(11, 11).TextColor(p.TextMuted).Shrink(0)
							}
							cp := crumb.Path
							isLast := i == len(pane.Breadcrumbs)-1
							fg := p.TextMuted
							weight := 500
							if isLast {
								fg = p.Text
								weight = 600
							}
							cb := ui.ButtonBase(c).Label(crumb.Label).Height(22).Padding(0, 5).Radius(5).Center().Shrink(0)
							if cb.Hovered() {
								cb.Background(p.SurfaceHover)
							}
							cb.Children(func() {
								ui.Text(c, crumb.Label).FontSize(11.5).FontWeight(weight).TextColor(fg).SingleLine()
							})
							if cb.Clicked() {
								cs.navigateFilePane(side, cp)
							}
						}
					})
				})

				refreshBtn := ui.ButtonBase(c).Label(tr("Refresh")).Tooltip(tr("Refresh")).Width(24).Height(24).Radius(5).Center().Shrink(0)
				if refreshBtn.Hovered() {
					refreshBtn.Background(p.SurfaceHover)
				}
				refreshBtn.Children(func() {
					ui.Icon(c, icons.SVG(icons.Refresh)).Size(13, 13).TextColor(p.TextMuted)
				})
				if refreshBtn.Clicked() {
					cs.refreshFilePane(side)
				}
			})

			buf := pane.Filter
			ui.Row(c).Width(136).Height(32).Padding(0, 9).Gap(6).Radius(8).Background(p.InputBG).Border(1, p.Border).AlignItems(ui.Center).Shrink(0).Children(func() {
				ui.Icon(c, icons.SVG(icons.Search)).Size(13, 13).TextColor(p.TextMuted).Shrink(0)
				in := ui.TextInputBase(c, &buf).Grow(1).MinWidth(0).HeightPercent(100).FocusRing(false).FontSize(11.5).TextColor(p.Text).Placeholder(tr("Filter…")).PlaceholderColor(p.TextMuted).Label(tr("Filter…"))
				if in.Changed() {
					cs.setFilePaneFilter(side, buf)
				}
			})
		})

		// 4. Crisp File Table
		ui.Box(c).WidthPercent(100).Height(1).Background(p.Border).Shrink(0)
		ui.Row(c).WidthPercent(100).Height(31).Padding(0, 14, 0, 13).Gap(8).AlignItems(ui.Center).Background(p.TopBarBG).Shrink(0).Children(func() {
			renderLegacyFileCheckbox(c, p, tr("Select all"), pane.AllSelected, func() { cs.toggleFilePaneSelectAll(side) })
			tText(c, "Name").FontSize(11).FontWeight(600).TextColor(p.TextMuted).Grow(1).SingleLine()
			ui.Row(c).Width(78).Justify(ui.End).Shrink(0).Children(func() {
				tText(c, "Size").FontSize(11).FontWeight(600).TextColor(p.TextMuted).SingleLine()
			})
			ui.Row(c).Width(98).Justify(ui.End).Shrink(0).Children(func() {
				tText(c, "Modified").FontSize(11).FontWeight(600).TextColor(p.TextMuted).SingleLine()
			})
		})
		ui.Box(c).WidthPercent(100).Height(1).Background(p.Border).Shrink(0)

		ui.Scroll(c).WidthPercent(100).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).WidthPercent(100).Padding(3, 0).Gap(1).Children(func() {
				if pane.ErrorText != "" {
					ui.Row(c).WidthPercent(100).Padding(12, 14).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, icons.SVG(icons.Alert)).Size(15, 15).TextColor(p.Danger).Shrink(0)
						ui.Text(c, pane.ErrorText).FontSize(11.5).TextColor(p.Danger).Grow(1)
						legacyFileOutlineButton(c, p, icons.Refresh, "Retry", false, false, func() { cs.refreshFilePane(side) })
					})
					return
				}
				if pane.Loading && len(pane.Entries) == 0 {
					ui.Column(c).WidthPercent(100).Padding(28).Center().Children(func() {
						tText(c, "Loading directory…").FontSize(12).TextColor(p.TextMuted)
					})
					return
				}
				if len(pane.Entries) == 0 {
					ui.Column(c).WidthPercent(100).Padding(28).Center().Children(func() {
						ui.Text(c, pane.EmptyHint).FontSize(12).TextColor(p.TextMuted)
					})
					return
				}
				for _, entry := range pane.Entries {
					cs.renderLegacyFileRow(c, p, side, entry)
				}
			})
		})

		// 5. Slim Card Footer
		ui.Box(c).WidthPercent(100).Height(1).Background(p.Border).Shrink(0)
		ui.Row(c).WidthPercent(100).Height(30).Padding(0, 14).Gap(8).AlignItems(ui.Center).Background(p.TopBarBG).Shrink(0).Children(func() {
			var summary string
			switch {
			case pane.SelectedCount > 0 && pane.SelectedSizeLabel != "":
				summary = trf("Selected %d (%s) · %d items", pane.SelectedCount, pane.SelectedSizeLabel, pane.TotalCount)
			case pane.SelectedCount > 0:
				summary = trf("Selected %d · %d items", pane.SelectedCount, pane.TotalCount)
			default:
				summary = trf("%d items", pane.TotalCount)
			}
			ui.Text(c, summary).FontSize(11).FontWeight(500).TextColor(p.TextMuted).SingleLine().Grow(1).MinWidth(0)
			hint := tr("Double-click to open")
			if isRemote {
				hint = tr("End-to-end encrypted (E2EE)")
			}
			ui.Text(c, hint).FontSize(10.5).TextColor(p.TextMuted).SingleLine().Shrink(0)
		})
	})
}

func (cs *controllerSession) renderLegacyFileRow(c *ui.Context, p palette, side string, entry uibridge.FilePaneEntry) {
	ep := entry.Path
	isDir := entry.IsDir
	barColor := ui.Transparent
	row := ui.Row(c).Key("lfrow:"+side+":"+ep).WidthPercent(100).Height(35).Padding(0, 14, 0, 0).Gap(0).AlignItems(ui.Center).Shrink(0)
	if ep != "" {
		row.Drag(uibridge.FilePaneDragPayload{Side: side, Path: ep})
	}
	if entry.Selected {
		row.Background(p.AccentSoft)
		barColor = p.Accent
	} else if row.Hovered() {
		row.Background(p.SurfaceSubtle)
	}
	row.Children(func() {
		ui.Box(c).Width(3).HeightPercent(100).Background(barColor).Shrink(0)
		ui.Box(c).Width(10).Shrink(0)
		renderLegacyFileCheckbox(c, p, entry.Name, entry.Selected, func() { cs.toggleFilePaneSelect(side, ep) })
		ui.Box(c).Width(8).Shrink(0)

		btn := ui.ButtonBase(c).Label(entry.Name).Grow(1).MinWidth(0).HeightPercent(100).Gap(8).AlignItems(ui.Center)
		btn.Children(func() {
			icName, icColor := legacyFileIconAndColor(p, entry.Name, isDir)
			ui.Icon(c, icons.SVG(icName)).Size(16, 16).TextColor(icColor).Shrink(0)
			weight := 400
			if entry.Selected || isDir {
				weight = 500
			}
			ui.Text(c, entry.Name).FontSize(12.5).FontWeight(weight).TextColor(p.Text).Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
			ui.Row(c).Width(78).Justify(ui.End).Shrink(0).Children(func() {
				ui.Text(c, entry.SizeLabel).FontSize(11.5).TextColor(p.TextMuted).SingleLine()
			})
			ui.Row(c).Width(98).Justify(ui.End).Shrink(0).Children(func() {
				ui.Text(c, entry.ModTimeText).FontSize(11.5).TextColor(p.TextMuted).SingleLine()
			})
		})
		if btn.Clicked() {
			cs.clickFilePaneRow(side, ep, isDir)
		}
	})
}

func legacyFileIconAndColor(p palette, name string, isDir bool) (icons.Name, ui.Color) {
	ic, cat := icons.ClassifyFile(name, isDir)
	switch cat {
	case icons.FileCatFolder:
		if !p.Dark {
			return ic, ui.Hex("#E59500")
		}
		return ic, p.Warning
	case icons.FileCatArchive, icons.FileCatImage:
		return ic, p.Success
	case icons.FileCatDoc:
		return ic, p.Accent
	case icons.FileCatMedia:
		return ic, p.Amethyst
	case icons.FileCatCode:
		return ic, p.Text
	default:
		return ic, p.TextMuted
	}
}

func legacyFilePrimaryButton(c *ui.Context, p palette, label string, disabled bool, onClick func()) ui.Element {
	btn := ui.ButtonBase(c).Label(label).Height(30).Padding(0, 12).Radius(8).Center().Disabled(disabled).Shrink(0)
	bg, fg, bdr := p.Accent, p.AccentText, p.AccentBorder
	if disabled {
		bg, fg, bdr = p.SurfaceSubtle, p.TextMuted, p.Border
	} else if btn.Pressed() {
		bg = p.AccentPressed
	} else if btn.Hovered() {
		bg = p.AccentHover
	}
	btn.Background(bg).Border(1, bdr).Children(func() {
		ui.Text(c, label).FontSize(11.5).FontWeight(600).TextColor(fg).SingleLine()
	})
	if btn.Clicked() && !disabled && onClick != nil {
		onClick()
	}
	return btn
}

func legacyFileOutlineButton(c *ui.Context, p palette, icon icons.Name, label string, danger, disabled bool, onClick func()) ui.Element {
	translated := tr(label)
	btn := ui.ButtonBase(c).Label(translated).Height(30).Padding(0, 10).Radius(8).Gap(5).Center().Disabled(disabled).Shrink(0)
	bg, fg, bdr := p.CardBG, p.Text, p.Border
	if danger && !disabled {
		bg, fg, bdr = p.DangerSoft, p.Danger, p.DangerBorder
	} else if disabled {
		bg, fg, bdr = p.SurfaceSubtle, p.TextMuted, p.Border
	} else if btn.Pressed() {
		bg = p.SurfacePressed
	} else if btn.Hovered() {
		bg = p.SurfaceHover
	}
	btn.Background(bg).Border(1, bdr).Children(func() {
		if icon != 0 {
			ui.Icon(c, icons.SVG(icon)).Size(13, 13).TextColor(fg).Shrink(0)
		}
		ui.Text(c, translated).FontSize(11.5).FontWeight(500).TextColor(fg).SingleLine()
	})
	if btn.Clicked() && !disabled && onClick != nil {
		onClick()
	}
	return btn
}

func legacyFileIconButton(c *ui.Context, p palette, icon icons.Name, label string, danger, disabled bool, onClick func()) ui.Element {
	translated := tr(label)
	btn := ui.ButtonBase(c).Label(translated).Tooltip(translated).Width(30).Height(30).Radius(8).Center().Disabled(disabled).Shrink(0)
	bg, fg, bdr := p.CardBG, p.TextMuted, p.Border
	if disabled {
		bg, fg = p.SurfaceSubtle, p.BorderStrong
	} else if btn.Hovered() {
		if danger {
			bg, fg, bdr = p.DangerSoft, p.Danger, p.DangerBorder
		} else {
			bg, fg = p.SurfaceHover, p.Text
		}
	} else if !danger {
		fg = p.Text
	}
	btn.Background(bg).Border(1, bdr).Children(func() {
		ui.Icon(c, icons.SVG(icon)).Size(14, 14).TextColor(fg)
	})
	if btn.Clicked() && !disabled && onClick != nil {
		onClick()
	}
	return btn
}

func renderLegacyFileCheckbox(c *ui.Context, p palette, label string, checked bool, onToggle func()) {
	box := ui.ButtonBase(c).Label(label).Width(16).Height(16).Radius(4).Center().Shrink(0)
	if checked {
		box.Background(p.Accent).Border(1, p.AccentBorder)
	} else {
		box.Background(p.CardBG).Border(1, p.ControlBorder)
	}
	box.Children(func() {
		if checked {
			ui.Icon(c, icons.SVG(icons.Check)).Size(11, 11).TextColor(p.AccentText)
		}
	})
	if box.Clicked() && onToggle != nil {
		onToggle()
	}
}

func (cs *controllerSession) renderLegacyFileQueueBar(c *ui.Context, p palette, fm uibridge.FileManagerState) {
	ui.Column(c).
		WidthPercent(100).
		Background(p.CardBG).
		Border(1, p.Border).
		Radius(12).
		Shadow(0, 2, 10, 0, p.CardShadow).
		Padding(9, 14).
		Gap(8).
		Shrink(0).
		Children(func() {
			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
				tText(c, "Transfer queue").FontSize(12.5).FontWeight(700).TextColor(p.Text).Shrink(0)
				tone := badgeNeutral
				if fm.ActiveTaskCount > 0 {
					tone = badgeAccent
				} else if fm.DoneTaskCount > 0 {
					tone = badgeSuccess
				}
				bg, fg, bdr := badgeColors(p, tone)
				ui.Row(c).Padding(2, 9).Radius(999).Gap(5).AlignItems(ui.Center).Background(bg).Border(1, bdr).Shrink(0).Children(func() {
					if fm.ActiveTaskCount > 0 {
						ui.Box(c).Width(6).Height(6).Radius(3).Background(fg).Shrink(0)
					}
					ui.Text(c, fm.QueueSummaryText).FontSize(11).FontWeight(600).TextColor(fg).SingleLine()
				})
				ui.Box(c).Grow(1)
				if fm.ResumableCount > 0 {
					ui.Box(c).Key("12t-files-resume-all").Shrink(0).Children(func() {
						legacyFilePrimaryButton(c, p, tr("Resume all"), !fm.CanResumeAll, func() {
							cs.resumeAllFileTasks()
						}).Height(28)
					})
				}
				legacyFileOutlineButton(c, p, 0, "Clear completed", false, len(fm.Tasks) == fm.ActiveTaskCount+fm.QueuedTaskCount, cs.clearCompletedFileTasks).Height(28)
				toggleLabel := "Expand"
				toggleIcon := icons.ChevronUp
				if fm.QueueExpanded {
					toggleLabel = "Collapse"
					toggleIcon = icons.ChevronDown
				}
				toggleBtn := ui.ButtonBase(c).Label(tr(toggleLabel)).Height(28).Padding(0, 10).Radius(8).Gap(4).Center().Background(p.CardBG).Border(1, p.Border).Shrink(0)
				if toggleBtn.Hovered() {
					toggleBtn.Background(p.SurfaceHover)
				}
				toggleBtn.Children(func() {
					ui.Text(c, tr(toggleLabel)).FontSize(11.5).FontWeight(500).TextColor(p.Text).SingleLine()
					ui.Icon(c, icons.SVG(toggleIcon)).Size(12, 12).TextColor(p.TextMuted)
				})
				if toggleBtn.Clicked() {
					cs.toggleFileTransferQueue()
				}
			})

			if fm.QueueExpanded {
				queueWrap := ui.Column(c).WidthPercent(100)
				motion.ApplyCollapseTransition(queueWrap, "12t-files-queue", reduceMotion12T(c)).Children(func() {
					ui.Scroll(c).WidthPercent(100).MaxHeight(168).Children(func() {
						ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
							if len(fm.Tasks) == 0 {
								ui.Row(c).WidthPercent(100).Padding(10).Center().Children(func() {
									tText(c, "No file transfers yet. Select items and click Upload or Download.").FontSize(11.5).TextColor(p.TextMuted)
								})
								return
							}
							for _, t := range fm.Tasks {
								cs.renderLegacyFileQueueTaskRow(c, p, t)
							}
						})
					})
				})
			}
		})
}

func (cs *controllerSession) renderLegacyFileQueueTaskRow(c *ui.Context, p palette, t uibridge.FileTransferTaskState) {
	tid := t.ID
	lp := t.LocalPath
	dirLbl, dirTone := tr("↑ Upload"), badgeAccent
	if t.Direction == "download" {
		dirLbl, dirTone = tr("↓ Download"), badgeSuccess
	}
	dbg, dfg, dbdr := badgeColors(p, dirTone)

	ui.Row(c).WidthPercent(100).Padding(7, 10).Radius(8).Gap(10).AlignItems(ui.Center).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
		ui.Box(c).Padding(2, 8).Radius(6).Background(dbg).Border(1, dbdr).Shrink(0).Children(func() {
			ui.Text(c, dirLbl).FontSize(10.5).FontWeight(600).TextColor(dfg).SingleLine()
		})
		ui.Text(c, t.Name).FontSize(12).FontWeight(600).TextColor(p.Text).Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
		if t.Status == "active" || t.Status == "queued" {
			ui.Box(c).Width(136).Height(6).Radius(999).Background(p.TrackBG).Clip().Shrink(0).Children(func() {
				pct := float32(t.Progress * 100)
				if pct < 2 && t.Status == "active" {
					pct = 2
				}
				ui.Box(c).WidthPercent(pct).HeightPercent(100).Radius(999).Background(p.Accent)
			})
		} else if t.Status == "done" {
			ui.Icon(c, icons.SVG(icons.Check)).Size(13, 13).TextColor(p.Success).Shrink(0)
		}
		detailColor := p.TextMuted
		if t.Status == "done" {
			detailColor = p.Success
		} else if t.Status == "failed" {
			detailColor = p.Danger
		}
		ui.Text(c, t.Detail).FontSize(11).FontWeight(500).TextColor(detailColor).Shrink(0).SingleLine()
		if t.CanResume {
			resumeBtn := ui.ButtonBase(c).Label(tr("Resume")).Height(24).Padding(0, 8).Radius(6).Gap(4).Center().Background(p.AccentSoft).Border(1, p.AccentBorder).Shrink(0)
			if resumeBtn.Hovered() {
				resumeBtn.Background(p.Accent)
			}
			resumeBtn.Children(func() {
				fg := p.AccentOnSurface
				if resumeBtn.Hovered() {
					fg = p.AccentText
				}
				ui.Icon(c, icons.SVG(icons.Play)).Size(11, 11).TextColor(fg)
				ui.Text(c, tr("Resume")).FontSize(11).FontWeight(600).TextColor(fg).SingleLine()
			})
			if resumeBtn.Clicked() {
				cs.resumeFileTask(tid)
			}
		}
		if t.CanOpenDir {
			openBtn := ui.ButtonBase(c).Label(tr("Open folder")).Height(24).Padding(0, 8).Radius(6).Center().Shrink(0)
			if openBtn.Hovered() {
				openBtn.Background(p.AccentSoft)
			}
			openBtn.Children(func() {
				ui.Text(c, tr("Open folder")).FontSize(11).FontWeight(600).TextColor(p.AccentOnSurface).SingleLine()
			})
			if openBtn.Clicked() {
				openLocalPathInOS(lp)
			}
		}
		if t.CanCancel {
			cancelBtn := ui.ButtonBase(c).Label(tr("Cancel")).Tooltip(tr("Cancel")).Width(22).Height(22).Radius(5).Center().Shrink(0)
			if cancelBtn.Hovered() {
				cancelBtn.Background(p.DangerSoft)
			}
			cancelBtn.Children(func() {
				col := p.TextMuted
				if cancelBtn.Hovered() {
					col = p.Danger
				}
				ui.Icon(c, icons.SVG(icons.Close)).Size(12, 12).TextColor(col)
			})
			if cancelBtn.Clicked() {
				cs.cancelFileTask(tid)
			}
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
	backdrop := ui.Column(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Background(p.OverlayBG).Center().Modal()
	backdrop.Children(func() {
		card := ui.Column(c).Width(400).MaxWidthPercent(90).Background(p.CardBG).Border(1, p.Border).Radius(12).Padding(18).Gap(10)
		card.Children(func() {
			ui.Text(c, m.Title).FontSize(14).FontWeight(700).TextColor(p.Text)
			if strings.TrimSpace(m.Message) != "" {
				ui.Text(c, m.Message).FontSize(12).TextColor(p.TextMuted).LineHeight(1.4)
			}
			if m.Kind == "mkdir" || m.Kind == "rename" {
				buf := m.InputValue
				ui.Row(c).WidthPercent(100).Height(34).Padding(0, 10).Radius(8).Background(p.InputBG).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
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
				legacyFileOutlineButton(c, p, 0, "Cancel", false, m.Busy, cs.closeFileManagerModal)
				if m.Kind == "delete" {
					legacyFileOutlineButton(c, p, 0, "Delete", true, m.Busy, cs.submitFileManagerModal)
				} else {
					lbl := "Create"
					if m.Kind == "rename" {
						lbl = "Rename"
					}
					legacyFilePrimaryButton(c, p, tr(lbl), m.Busy, cs.submitFileManagerModal)
				}
			})
		})
	})
	if !m.Busy && backdrop.Clicked() {
		cs.closeFileManagerModal()
	}
}
