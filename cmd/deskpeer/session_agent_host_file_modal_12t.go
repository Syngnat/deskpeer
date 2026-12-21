package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

func (cs *controllerSession) renderLegacyAgentAttachMenuButton(c *ui.Context, p palette, disabled bool) {
	label := tr("Attach")
	btn := ui.ButtonBase(c).
		Key("legacy-agent-attach-btn").
		Label(label).
		Tooltip(label).
		Width(26).Height(26).Radius(999).
		Background(p.SurfaceSubtle).Border(1, p.Border).Center().Shrink(0).
		Disabled(disabled)
	if disabled {
		btn.Opacity(0.45)
	} else if btn.Hovered() {
		btn.Background(p.SurfaceHover)
	}
	btn.Children(func() {
		ui.Icon(c, icons.SVG(icons.FileUpload)).Size(14, 14).TextColor(p.TextMuted)
	})
	localTitle := tr("Local files (This device)")
	localDesc := tr("Choose images or files from this computer to upload")
	remoteTitle := tr("Remote PC files (Host)")
	remoteDesc := tr("Browse and attach files already on the remote computer")
	btn.PopoverMenuButton(func(m *ui.Menu) {
		renderItem := func(ic icons.Name, title, desc string) bool {
			return m.Item(title).Subtitle(desc).Content(func(x ui.MenuItemContent) {
				ui.Row(x.Context).WidthPercent(100).AlignItems(ui.Center).Gap(10).Children(func() {
					ui.Icon(x.Context, icons.SVG(ic)).Size(15, 15).TextColor(x.Text).Shrink(0)
					ui.Column(x.Context).Grow(1).Gap(2).Children(func() {
						ui.Text(x.Context, title).FontSize(13).FontWeight(500).TextColor(x.Text)
						ui.Text(x.Context, desc).FontSize(12).TextColor(x.Muted)
					})
				})
			}).Chosen()
		}
		if renderItem(icons.Laptop, localTitle, localDesc) && !disabled {
			cs.chooseAgentAttachments()
		}
		if renderItem(icons.Monitor, remoteTitle, remoteDesc) && !disabled {
			cs.openAgentHostFilePicker()
		}
	}, ui.PopoverMenuButtonOptions{
		At:   ui.AnchorTopStart,
		Self: ui.AnchorBottomStart,
		Panel: func(panel ui.Element) {
			panel.Padding(6, 6).Radius(12).MinWidth(300)
		},
		Item: func(item ui.Element) {
			item.Padding(8, 12).Radius(8)
		},
	})
}

func (cs *controllerSession) renderLegacyAgentHostFileModal(c *ui.Context, p palette, fp uibridge.AgentHostFilePickerState) {
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Icon(c, icons.SVG(icons.Monitor)).Size(16, 16).TextColor(p.Text)
		ui.Text(c, tr("Remote PC Files (Host)")).FontSize(15).FontWeight(600).TextColor(p.Text).Grow(1)
		legacyAgentIconOnlyButton(c, p, icons.Refresh, tr("Refresh"), false, false, 26, func() {
			cs.browseAgentHostFiles(fp.CurrentPath, strings.TrimSpace(fp.CurrentPath) == "")
		})
		legacyAgentIconOnlyButton(c, p, icons.Close, tr("Close"), false, false, 26, cs.closeAgentHostFilePicker)
	})

	if len(fp.Roots) > 0 {
		ui.ScrollHorizontal(c).Key("legacy-host-files-roots").WidthPercent(100).Height(30).Scrollbars(false).Shrink(0).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Height(30).Children(func() {
				for _, item := range fp.Roots {
					r := item
					lbl := uibridge.FormatHostRootLabel(r.ID, r.Kind, r.Label, tr)
					isAll := r.Kind == "all" || r.ID == "all_disks"
					active := (isAll && strings.TrimSpace(fp.CurrentPath) == "") ||
						(!isAll && strings.TrimSpace(r.Path) != "" && strings.EqualFold(strings.TrimSpace(fp.CurrentPath), strings.TrimSpace(r.Path)))
					style := agentBtnSubtle
					if active {
						style = agentBtnSolidAccent
					}
					legacyAgentIconButton(c, p, 0, lbl, style, false, 26, func() {
						cs.browseAgentHostFiles(r.Path, isAll)
					})
				}
			})
		})
	}

	pathLabel := strings.TrimSpace(fp.CurrentPath)
	if pathLabel == "" {
		pathLabel = tr("All Disks")
	}
	canUp := fp.CanGoUp()
	ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
		legacyAgentIconOnlyButton(c, p, icons.ArrowUp, tr("Parent folder"), false, !canUp, 26, func() {
			if strings.TrimSpace(fp.ParentPath) != "" {
				cs.browseAgentHostFiles(fp.ParentPath, false)
			} else {
				cs.browseAgentHostFiles("", true)
			}
		})
		ui.Row(c).Grow(1).Padding(6, 10).Gap(6).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.SVG(icons.Folder)).Size(13, 13).TextColor(p.TextMuted).Shrink(0)
			ui.Text(c, pathLabel).FontSize(12).TextColor(p.Text).Grow(1).SingleLine().TruncateMiddle()
		})
	})

	query := fp.Query
	ui.Box(c).Key("legacy-host-files-filter").WidthPercent(100).Padding(6, 10).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
		inp := ui.TextInputBase(c, &query).
			Placeholder(tr("Filter files in this folder…")).
			WidthPercent(100).
			FontSize(13).
			TextColor(p.Text).
			PlaceholderColor(p.TextMuted)
		if inp.Changed() {
			cs.setAgentHostFileQuery(query)
		}
	})

	if strings.TrimSpace(fp.ErrorText) != "" {
		ui.Row(c).WidthPercent(100).Padding(8, 10).Gap(8).Radius(8).Background(p.DangerSoft).Border(1, p.DangerBorder).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.SVG(icons.ShieldAlert)).Size(14, 14).TextColor(p.Danger).Shrink(0)
			ui.Text(c, fp.ErrorText).FontSize(12).TextColor(p.Danger).Grow(1)
		})
	}

	filtered := uibridge.FilterHostFileEntries(fp.Entries, fp.Query)
	ui.Scroll(c).Key("legacy-host-files-scroll").WidthPercent(100).Height(340).Children(func() {
		ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
			if fp.Loading && len(fp.Entries) == 0 {
				ui.Text(c, tr("Loading remote folder…")).FontSize(13).TextColor(p.TextMuted).Padding(10, 4)
				return
			}
			if len(filtered) == 0 {
				msg := tr("No files in this folder.")
				if strings.TrimSpace(fp.Query) != "" {
					msg = tr("No matching files.")
				}
				ui.Text(c, msg).FontSize(13).TextColor(p.TextMuted).Padding(10, 4)
				return
			}
			for _, item := range filtered {
				entry := item
				ic := icons.File
				if entry.IsDir {
					ic = icons.Folder
				} else if entry.IsImage {
					ic = icons.FileImage
				}
				row := ui.ButtonBase(c).
					Key("legacy-host-entry-"+entry.Path).
					Label(entry.Name).
					WidthPercent(100).Padding(7, 10).Gap(8).Radius(8).
					Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center)
				if row.Hovered() {
					row.Background(p.SurfaceHover)
				}
				row.Children(func() {
					ui.Icon(c, icons.SVG(ic)).Size(14, 14).TextColor(p.TextMuted).Shrink(0)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, entry.Name).FontSize(13).FontWeight(500).TextColor(p.Text).SingleLine().TruncateMiddle()
						if !entry.IsDir && entry.Size > 0 {
							ui.Text(c, uibridge.FormatCompactFileSize(entry.Size)).FontSize(12).TextColor(p.TextMuted).SingleLine()
						}
					})
					if entry.IsDir {
						ui.Icon(c, icons.SVG(icons.ChevronRight)).Size(14, 14).TextColor(p.TextMuted).Shrink(0)
					} else if entry.Attached {
						ui.Text(c, tr("Attached")).FontSize(12).FontWeight(600).TextColor(p.Success).Shrink(0)
					} else if entry.Attaching {
						ui.Text(c, tr("Attaching…")).FontSize(12).TextColor(p.Accent).Shrink(0)
					} else {
						ui.Text(c, tr("Attach")).FontSize(12).FontWeight(600).TextColor(p.Accent).Shrink(0)
					}
				})
				if row.Clicked() {
					if entry.IsDir {
						cs.browseAgentHostFiles(entry.Path, false)
					} else if !entry.Attached && !entry.Attaching {
						cs.attachAgentHostFile(entry.Path)
					}
				}
			}
		})
	})

	hint := tr("Click any file on the remote computer to attach it to your prompt.")
	if fp.AttachedCount == 1 {
		hint = tr("1 file attached to prompt")
	} else if fp.AttachedCount > 1 {
		hint = fmt.Sprintf(tr("%d files attached to prompt"), fp.AttachedCount)
	}
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, hint).FontSize(12).TextColor(p.TextMuted).Grow(1).SingleLine().TruncateMiddle()
		legacyAgentIconButton(c, p, 0, tr("Done"), agentBtnSolidAccent, false, 28, cs.closeAgentHostFilePicker)
	})
}
