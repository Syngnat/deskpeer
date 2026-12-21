package session

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderAgentHostFileModal(
	c *ui.Context,
	tok styles.Tokens,
	fp uibridge.AgentHostFilePickerState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	cAct := act.Agent.Cockpit
	tr := act.Translate
	title := tr("Remote PC Files (Host)")

	kit.ModalOverlay(c, tok, title, true, cAct.CloseHostFilePicker, func() {
		kit.HeroCard(c, tok, 18, 20, 10, func() {
			renderAgentHostFileModalHeader(c, tok, fp, title, act, reduceMotion)
			if len(fp.Roots) > 0 {
				renderAgentHostFileRootsBar(c, tok, fp, act, reduceMotion)
			}
			renderAgentHostFilePathAndFilter(c, tok, fp, act, reduceMotion)
			if strings.TrimSpace(fp.ErrorText) != "" {
				kit.Banner(c, tok, icons.ShieldAlert, tr("Remote files error"), fp.ErrorText, styles.ToneDanger, nil)
			} else if fp.Truncated {
				kit.Banner(c, tok, icons.Info, tr("Showing first files"), tr("Use the filter box or open a subfolder to find specific files."), styles.ToneNeutral, nil)
			}
			renderAgentHostFileList(c, tok, fp, act, reduceMotion)
			renderAgentHostFileFooter(c, tok, fp, act, reduceMotion)
		}).Width(680).MaxWidthPercent(94)
	})
}

func renderAgentHostFileModalHeader(
	c *ui.Context,
	tok styles.Tokens,
	fp uibridge.AgentHostFilePickerState,
	title string,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	cAct := act.Agent.Cockpit
	tr := act.Translate
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Icon(c, icons.SVG(icons.Monitor)).Size(18, 18).TextColor(tok.ColorTextPrimary)
		ui.Text(c, title).FontSize(styles.TextMD).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1)
		kit.IconKeycap(c, tok, icons.Refresh, tr("Refresh"), 28, true, false, reduceMotion, func() {
			cAct.BrowseHostFiles(fp.CurrentPath, strings.TrimSpace(fp.CurrentPath) == "")
		})
		kit.IconKeycap(c, tok, icons.Close, tr("Close"), 28, true, false, reduceMotion, cAct.CloseHostFilePicker)
	})
}

func renderAgentHostFileRootsBar(
	c *ui.Context,
	tok styles.Tokens,
	fp uibridge.AgentHostFilePickerState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	cAct := act.Agent.Cockpit
	ui.ScrollHorizontal(c).Key("n4-host-files-roots").WidthPercent(100).Height(32).Scrollbars(false).Shrink(0).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Height(32).Children(func() {
			for _, item := range fp.Roots {
				r := item
				lbl := uibridge.FormatHostRootLabel(r.ID, r.Kind, r.Label, act.Translate)
				isAll := r.Kind == "all" || r.ID == "all_disks"
				active := (isAll && strings.TrimSpace(fp.CurrentPath) == "") ||
					(!isAll && strings.TrimSpace(r.Path) != "" && strings.EqualFold(strings.TrimSpace(fp.CurrentPath), strings.TrimSpace(r.Path)))
				if active {
					kit.PrimaryButton(c, tok, lbl, kit.ButtonOpts{
						Key:          "host-root-" + r.ID,
						Height:       26,
						ReduceMotion: reduceMotion,
					}, func() {
						cAct.BrowseHostFiles(r.Path, isAll)
					})
				} else {
					kit.KeycapButton(c, tok, lbl, kit.ButtonOpts{
						Key:          "host-root-" + r.ID,
						Height:       26,
						ReduceMotion: reduceMotion,
					}, func() {
						cAct.BrowseHostFiles(r.Path, isAll)
					})
				}
			}
		})
	})
}

func renderAgentHostFilePathAndFilter(
	c *ui.Context,
	tok styles.Tokens,
	fp uibridge.AgentHostFilePickerState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	cAct := act.Agent.Cockpit
	tr := act.Translate
	pathLabel := strings.TrimSpace(fp.CurrentPath)
	if pathLabel == "" {
		pathLabel = tr("All Disks")
	}
	canUp := fp.CanGoUp()
	ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
		upBtn := kit.IconKeycap(c, tok, icons.ArrowUp, tr("Parent folder"), 28, true, false, reduceMotion, func() {
			if !canUp {
				return
			}
			if strings.TrimSpace(fp.ParentPath) != "" {
				cAct.BrowseHostFiles(fp.ParentPath, false)
			} else {
				cAct.BrowseHostFiles("", true)
			}
		}).Key("n4-host-files-up").Tooltip(tr("Parent folder"))
		if !canUp {
			upBtn.Disabled(true).Opacity(0.45)
		}
		kit.GrooveRow(c, tok, 6, 10, 8, styles.RadiusSM, func() {
			ui.Icon(c, icons.SVG(icons.Folder)).Size(14, 14).TextColor(tok.ColorTextMuted).Shrink(0)
			ui.Text(c, pathLabel).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextPrimary).Grow(1).SingleLine().TruncateMiddle()
		}).Grow(1)
	})
	ui.Box(c).Key("n4-host-files-filter-box").WidthPercent(100).Children(func() {
		kit.TextField(c, tok, fp.Query, kit.TextFieldOpts{
			Placeholder: tr("Filter files in this folder…"),
			Icon:        icons.Search,
			Height:      32,
			OnChange:    cAct.ChangeHostFileQuery,
		}).WidthPercent(100)
	})
}

func renderAgentHostFileList(
	c *ui.Context,
	tok styles.Tokens,
	fp uibridge.AgentHostFilePickerState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	tr := act.Translate
	filtered := uibridge.FilterHostFileEntries(fp.Entries, fp.Query)
	ui.Scroll(c).Key("n4-host-files-scroll").WidthPercent(100).Height(360).
		KeepScrollbars(true).
		ScrollbarStyle(styles.ScrollbarStyle(tok, false)).
		Children(func() {
			ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
				if fp.Loading && len(fp.Entries) == 0 {
					ui.Text(c, tr("Loading remote folder…")).FontSize(styles.TextSM).TextColor(tok.ColorTextMuted).Padding(12, 4)
					return
				}
				if len(filtered) == 0 {
					emptyMsg := tr("No files in this folder.")
					if strings.TrimSpace(fp.Query) != "" {
						emptyMsg = tr("No matching files.")
					}
					ui.Text(c, emptyMsg).FontSize(styles.TextSM).TextColor(tok.ColorTextMuted).Padding(12, 4)
					return
				}
				for _, item := range filtered {
					renderAgentHostFileEntryRow(c, tok, item, act, reduceMotion)
				}
			})
		})
}

func renderAgentHostFileEntryRow(
	c *ui.Context,
	tok styles.Tokens,
	entry uibridge.AgentHostEntryState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	cAct := act.Agent.Cockpit
	tr := act.Translate
	ic := icons.File
	if entry.IsDir {
		ic = icons.Folder
	} else if entry.IsImage {
		ic = icons.FileImage
	}

	ui.Box(c).Key("host-entry-" + entry.Path).WidthPercent(100).Children(func() {
		row := ui.ButtonBase(c).
			Label(entry.Name).
			WidthPercent(100).
			Padding(7, 10).
			Gap(8).
			Radius(styles.RadiusSM).
			AlignItems(ui.Center)
		styles.ApplySurface(row, tok, styles.SurfaceGroove, row.Hovered(), row.Focused()).Children(func() {
			ui.Icon(c, icons.SVG(ic)).Size(15, 15).TextColor(tok.ColorTextSecondary).Shrink(0)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, entry.Name).FontSize(styles.TextSM).FontWeight(500).TextColor(tok.ColorTextPrimary).SingleLine().TruncateMiddle()
				if !entry.IsDir && entry.Size > 0 {
					ui.Text(c, uibridge.FormatCompactFileSize(entry.Size)).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine()
				}
			})
			if entry.IsDir {
				ui.Icon(c, icons.SVG(icons.ChevronRight)).Size(14, 14).TextColor(tok.ColorTextMuted).Shrink(0)
			} else if entry.Attached {
				kit.StatusPill(c, tok, tr("Attached"), styles.ToneSuccess, true)
			} else if entry.Attaching {
				kit.StatusPill(c, tok, tr("Attaching…"), styles.ToneAccent, false)
			} else {
				kit.KeycapButton(c, tok, tr("Attach"), kit.ButtonOpts{
					Key:          "host-attach-" + entry.Path,
					Height:       24,
					ReduceMotion: reduceMotion,
				}, func() {
					cAct.AttachHostFile(entry.Path)
				})
			}
		})
		if row.Clicked() {
			if entry.IsDir {
				cAct.BrowseHostFiles(entry.Path, false)
			} else if !entry.Attached && !entry.Attaching {
				cAct.AttachHostFile(entry.Path)
			}
		}
	})
}

func renderAgentHostFileFooter(
	c *ui.Context,
	tok styles.Tokens,
	fp uibridge.AgentHostFilePickerState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	cAct := act.Agent.Cockpit
	tr := act.Translate
	hint := tr("Click any file on the remote computer to attach it to your prompt.")
	if fp.AttachedCount == 1 {
		hint = tr("1 file attached to prompt")
	} else if fp.AttachedCount > 1 {
		hint = fmt.Sprintf(tr("%d files attached to prompt"), fp.AttachedCount)
	}
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, hint).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).Grow(1).SingleLine().TruncateMiddle()
		kit.PrimaryButton(c, tok, tr("Done"), kit.ButtonOpts{
			Key:          "n4-host-files-done",
			Height:       28,
			ReduceMotion: reduceMotion,
		}, cAct.CloseHostFilePicker)
	})
}
