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

func renderAgentOverviewReviewInline(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	diff := ag.Cockpit.Diff
	cAct := act.Agent.Cockpit
	ui.Column(c).Key("n4-ov-diff-inline").WidthPercent(100).Padding(4, 4, 6, 8).Gap(4).
		Background(tok.ColorCanvasBG).Radius(styles.RadiusSM).Children(func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(4).Children(func() {
			if diff.Branch != "" {
				kit.StatusPill(c, tok, diff.Branch, styles.ToneNeutral, false)
			}
			ui.Box(c).Grow(1).MinWidth(0)
			if cpID := latestCheckpointID(ag.Messages); cpID != "" && diff.TotalFiles > 0 {
				undoArmed := uibridge.ConfirmKeyUndoCheckpoint(cpID) == ag.Cockpit.ArmedConfirmKey
				undoLbl := act.Translate("Undo Turn")
				if undoArmed {
					undoLbl = act.Translate("Click again to confirm")
					kit.DangerButton(c, tok, undoLbl, true, kit.ButtonOpts{
						Height:       20,
						ReduceMotion: reduceMotion,
					}, func() { cAct.RollbackCheckpoint(cpID) })
				} else {
					kit.KeycapButton(c, tok, undoLbl, kit.ButtonOpts{
						Height:       20,
						ReduceMotion: reduceMotion,
					}, func() { cAct.RollbackCheckpoint(cpID) })
				}
			}
			kit.IconKeycap(c, tok, icons.Refresh, act.Translate("Refresh"), 20, true, false, reduceMotion, cAct.RefreshDiff)
		})
		if diff.ErrorText != "" {
			ui.Text(c, diff.ErrorText).FontSize(styles.TextXS).TextColor(tok.ColorDanger)
			return
		}
		if diff.Loading && len(diff.Files) == 0 {
			ui.Text(c, act.Translate("Loading diff…")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
			return
		}
		if len(diff.Files) == 0 {
			ui.Text(c, act.Translate("Working tree is clean.")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
			return
		}
		showAll := uibridge.IsOverviewSectionExpanded(ag.OverviewExpanded, uibridge.OverviewSectionReviewAll)
		limit := len(diff.Files)
		if !showAll && limit > overviewMaxDiffFiles {
			limit = overviewMaxDiffFiles
		}
		for i := 0; i < limit; i++ {
			file := diff.Files[i]
			fileKey := "review_file:" + file.Path
			fileOpen := uibridge.IsOverviewSectionExpanded(ag.OverviewExpanded, fileKey)
			renderAgentOverviewDiffFileItem(c, tok, file, fileOpen, ag.Cockpit.ArmedConfirmKey, act, reduceMotion, func() {
				act.Agent.ToggleOverviewSection(fileKey)
			})
		}
		if len(diff.Files) > overviewMaxDiffFiles {
			renderOverviewSeeAllToggle(c, tok, "n4-ov-diff-all", showAll, act, func() {
				act.Agent.ToggleOverviewSection(uibridge.OverviewSectionReviewAll)
			})
		}
	})
}

func renderAgentOverviewDiffFileItem(
	c *ui.Context,
	tok styles.Tokens,
	file uibridge.AgentDiffFileState,
	expanded bool,
	armedConfirmKey string,
	act uibridge.SessionActions,
	reduceMotion bool,
	onToggle func(),
) {
	cAct := act.Agent.Cockpit
	row := ui.ButtonBase(c).Key("n4-ov-df-"+file.Path).Label(file.Path).Tooltip(file.Path).
		WidthPercent(100).Height(24).Padding(0, 4).Gap(5).Radius(styles.RadiusXS).AlignItems(ui.Center)
	if row.Hovered() {
		row.Background(tok.SurfaceRaisedCard.From)
	}
	row.Children(func() {
		chev := icons.ChevronRight
		if expanded {
			chev = icons.ChevronDown
		}
		ui.Icon(c, icons.SVG(chev)).Size(10, 10).TextColor(tok.ColorTextMuted).Shrink(0)
		ui.Text(c, file.Path).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextPrimary).Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
		if file.Additions > 0 {
			ui.Text(c, fmt.Sprintf("+%d", file.Additions)).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorSuccess).Shrink(0)
		}
		if file.Deletions > 0 {
			ui.Text(c, fmt.Sprintf("-%d", file.Deletions)).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorDanger).Shrink(0)
		}
	})
	if row.Clicked() {
		onToggle()
	}
	if !expanded {
		return
	}
	ui.Column(c).WidthPercent(100).Padding(4, 4, 4, 12).Gap(4).Children(func() {
		ui.Row(c).WidthPercent(100).Gap(4).Children(func() {
			kit.KeycapButton(c, tok, act.Translate("Preview"), kit.ButtonOpts{Height: 20, ReduceMotion: reduceMotion}, func() {
				cAct.OpenFilePreview(file.Path, 1)
			})
			if uibridge.ConfirmKeyRevertFile(file.Path) == armedConfirmKey {
				kit.DangerButton(c, tok, act.Translate("Click again to confirm"), true, kit.ButtonOpts{Icon: icons.RotateCcw, Height: 20, ReduceMotion: reduceMotion}, func() {
					cAct.RevertDiffFile(file.Path)
				})
			} else {
				kit.KeycapButton(c, tok, act.Translate("Revert"), kit.ButtonOpts{Icon: icons.RotateCcw, Height: 20, ReduceMotion: reduceMotion}, func() {
					cAct.RevertDiffFile(file.Path)
				})
			}
		})
		if file.Binary {
			ui.Text(c, act.Translate("Binary file changed")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
			return
		}
		renderCompactDiffLines(c, tok, file.Hunks, 10)
	})
}

func renderCompactDiffLines(c *ui.Context, tok styles.Tokens, hunks []uibridge.AgentDiffHunkState, maxLines int) {
	shown := 0
	for _, h := range hunks {
		for _, line := range h.Lines {
			if shown >= maxLines {
				ui.Text(c, "…").Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
				return
			}
			fg := tok.ColorTextSecondary
			if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
				fg = tok.ColorSuccess
			} else if strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---") {
				fg = tok.ColorDanger
			}
			ui.Text(c, line).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(fg).SingleLine().TruncateMiddle()
			shown++
		}
	}
}
