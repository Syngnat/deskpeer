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

func renderAgentDiffDrawer(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	diff := ag.Cockpit.Diff
	cAct := act.Agent.Cockpit
	kit.SideDrawerOverlay(c, tok, act.Translate("Workspace Diff"), 540, cAct.CloseDiff, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Icon(c, icons.SVG(icons.GitDiff)).Size(16, 16).TextColor(tok.ColorTextPrimary)
			ui.Text(c, act.Translate("Workspace Diff")).FontSize(styles.TextMD).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1)
			if diff.Branch != "" {
				kit.StatusPill(c, tok, diff.Branch, styles.ToneNeutral, false)
			}
			kit.IconKeycap(c, tok, icons.Refresh, act.Translate("Refresh"), 28, true, false, reduceMotion, cAct.RefreshDiff)
			kit.IconKeycap(c, tok, icons.Close, act.Translate("Close"), 28, true, false, reduceMotion, cAct.CloseDiff)
		})

		if diff.ErrorText != "" {
			kit.Banner(c, tok, icons.ShieldAlert, act.Translate("Diff error"), diff.ErrorText, styles.ToneDanger, nil)
		} else if diff.Loading {
			kit.Banner(c, tok, icons.Info, act.Translate("Loading diff…"), "", styles.ToneNeutral, nil)
		}

		renderAgentGitLoopBar(c, tok, ag.Cockpit.Upgrade, cAct.Upgrade, act.Translate, reduceMotion)

		if diff.TotalFiles > 0 {
			kit.GrooveRow(c, tok, 8, 12, 8, styles.RadiusSM, func() {
				summary := fmt.Sprintf(act.Translate("%d files changed (+%d / -%d)"), diff.TotalFiles, diff.TotalAdditions, diff.TotalDeletions)
				ui.Text(c, summary).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1)
				if cpID := latestCheckpointID(ag.Messages); cpID != "" {
					kit.DangerButton(c, tok, act.Translate("Undo Turn"), false, kit.ButtonOpts{
						Icon:         icons.RotateCcw,
						Height:       26,
						ReduceMotion: reduceMotion,
					}, func() {
						cAct.RollbackCheckpoint(cpID)
					})
				}
			})
		}

		ui.Scroll(c).WidthPercent(100).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).WidthPercent(100).Gap(10).Children(func() {
				if len(diff.Files) == 0 && !diff.Loading && diff.ErrorText == "" {
					ui.Text(c, act.Translate("Working tree is clean.")).FontSize(styles.TextSM).TextColor(tok.ColorTextMuted).Padding(12, 4)
					return
				}
				for _, file := range diff.Files {
					renderAgentDiffFileCard(c, tok, file, act, reduceMotion)
				}
			})
		})
	})
}

func renderAgentDiffFileCard(
	c *ui.Context,
	tok styles.Tokens,
	file uibridge.AgentDiffFileState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	cAct := act.Agent.Cockpit
	kit.Card(c, tok, 10, 12, 8, func() {
		ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
			kit.StatusPill(c, tok, file.Status, diffStatusTone(file.Status), false)
			ui.Text(c, file.Path).Font(styles.FontMono).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1).SingleLine().TruncateMiddle()
			ui.Text(c, fmt.Sprintf("+%d", file.Additions)).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorSuccess)
			ui.Text(c, fmt.Sprintf("-%d", file.Deletions)).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorDanger)
			kit.KeycapButton(c, tok, act.Translate("Stage"), kit.ButtonOpts{
				Height:       22,
				ReduceMotion: reduceMotion,
			}, func() {
				cAct.Upgrade.StageGitFile(file.Path, true)
			})
			kit.KeycapButton(c, tok, act.Translate("Preview"), kit.ButtonOpts{
				Height:       22,
				ReduceMotion: reduceMotion,
			}, func() {
				cAct.OpenFilePreview(file.Path, 1)
			})
			kit.KeycapButton(c, tok, act.Translate("Revert"), kit.ButtonOpts{
				Icon:         icons.RotateCcw,
				Height:       22,
				ReduceMotion: reduceMotion,
			}, func() {
				cAct.RevertDiffFile(file.Path)
			})
		})
		if file.Binary {
			ui.Text(c, act.Translate("Binary file changed")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
			return
		}
		for _, hunk := range file.Hunks {
			renderAgentDiffHunk(c, tok, hunk)
		}
	})
}

func renderAgentDiffHunk(c *ui.Context, tok styles.Tokens, hunk uibridge.AgentDiffHunkState) {
	kit.Groove(c, tok, 6, 8, 2, styles.RadiusSM, func() {
		if strings.TrimSpace(hunk.Header) != "" {
			ui.Text(c, hunk.Header).Font(styles.FontMono).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextSecondary)
		}
		for _, line := range hunk.Lines {
			fg := tok.ColorTextPrimary
			bg := ui.Transparent
			if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
				fg = tok.ColorSuccess
				bg = tok.ColorSuccessSoft
			} else if strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---") {
				fg = tok.ColorDanger
				bg = tok.ColorDangerSoft
			}
			box := ui.Box(c).WidthPercent(100).Padding(1, 4).Radius(styles.RadiusXS)
			if bg != ui.Transparent {
				box.Background(bg)
			}
			box.Children(func() {
				ui.Text(c, line).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(fg).Selectable()
			})
		}
	})
}

func diffStatusTone(status string) styles.Tone {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "A", "?":
		return styles.ToneSuccess
	case "D":
		return styles.ToneDanger
	default:
		return styles.ToneAccent
	}
}

func latestCheckpointID(msgs []uibridge.AgentChatMessageState) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if strings.TrimSpace(msgs[i].CheckpointID) != "" {
			return strings.TrimSpace(msgs[i].CheckpointID)
		}
	}
	return ""
}
