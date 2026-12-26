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

func renderAgentQueueStrip(
	c *ui.Context,
	tok styles.Tokens,
	up uibridge.AgentUpgradeState,
	uAct uibridge.AgentUpgradeActions,
	tr func(string) string,
	reduceMotion bool,
) {
	if len(up.Queue) == 0 && !up.SteerPending {
		return
	}
	kit.Groove(c, tok, 8, 10, 6, styles.RadiusSM, func() {
		ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
			title := fmt.Sprintf("%s (%d)", tr("Queued messages"), len(up.Queue))
			if up.SteerPending {
				title = tr("Steering next turn…")
			}
			ui.Text(c, title).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1)
			kit.KeycapButton(c, tok, tr("Clear"), kit.ButtonOpts{
				Height:       22,
				ReduceMotion: reduceMotion,
			}, uAct.ClearQueue)
		})
		for idx, item := range up.Queue {
			i := idx
			txt := item
			ui.Row(c).Key(fmt.Sprintf("q-%d", i)).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
				kit.StatusPill(c, tok, fmt.Sprintf("#%d", i+1), styles.ToneAccent, false)
				ui.Text(c, txt).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).Grow(1).SingleLine().TruncateMiddle()
				kit.IconKeycap(c, tok, icons.Close, tr("Remove"), 20, true, false, reduceMotion, func() {
					uAct.RemoveQueued(i)
				})
			})
		}
	})
}

func renderAgentWorktreeToggle(
	c *ui.Context,
	tok styles.Tokens,
	up uibridge.AgentUpgradeState,
	uAct uibridge.AgentUpgradeActions,
	tr func(string) string,
	reduceMotion bool,
) {
	lbl := tr("Worktree")
	if up.UseWorktree {
		kit.PrimaryButton(c, tok, lbl, kit.ButtonOpts{
			Key:          "agent-wt-toggle",
			Icon:         icons.GitDiff,
			Height:       26,
			Radius:       styles.RadiusPill,
			ReduceMotion: reduceMotion,
		}, func() { uAct.ToggleUseWorktree(false) }).Tooltip(tr("Run in isolated Git worktree"))
		return
	}
	kit.KeycapButton(c, tok, lbl, kit.ButtonOpts{
		Key:          "agent-wt-toggle",
		Icon:         icons.GitDiff,
		Height:       26,
		Radius:       styles.RadiusPill,
		ReduceMotion: reduceMotion,
	}, func() { uAct.ToggleUseWorktree(true) }).Tooltip(tr("Run in isolated Git worktree"))
}

func renderAgentGitLoopBar(
	c *ui.Context,
	tok styles.Tokens,
	up uibridge.AgentUpgradeState,
	uAct uibridge.AgentUpgradeActions,
	tr func(string) string,
	reduceMotion bool,
) {
	kit.Groove(c, tok, 10, 12, 8, styles.RadiusSM, func() {
		ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("Git Actions")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1)
			if up.GitStatus != nil && up.GitStatus.IsGitRepo {
				stagedCnt := len(up.GitStatus.StagedFiles)
				if stagedCnt > 0 {
					kit.StatusPill(c, tok, fmt.Sprintf("%d %s", stagedCnt, tr("staged")), styles.ToneSuccess, false)
				}
			}
			kit.KeycapButton(c, tok, tr("Stage all"), kit.ButtonOpts{
				Height:       24,
				Disabled:     up.GitBusy,
				ReduceMotion: reduceMotion,
			}, func() { uAct.StageGitFile("", true) })
			kit.KeycapButton(c, tok, tr("Unstage all"), kit.ButtonOpts{
				Height:       24,
				Disabled:     up.GitBusy,
				ReduceMotion: reduceMotion,
			}, func() { uAct.StageGitFile("", false) })
		})

		if up.GitError != "" {
			ui.Text(c, up.GitError).FontSize(styles.TextXS).TextColor(tok.ColorDanger)
		} else if up.GitStatusMsg != "" {
			ui.Text(c, up.GitStatusMsg).FontSize(styles.TextXS).TextColor(tok.ColorSuccess)
		}

		// Commit row
		ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
			kit.TextField(c, tok, up.CommitDraft, kit.TextFieldOpts{
				Label:       tr("Commit message"),
				Placeholder: tr("Commit message…"),
				Height:      30,
				OnChange:    uAct.SetCommitDraft,
			}).Grow(1)
			kit.PrimaryButton(c, tok, tr("Commit"), kit.ButtonOpts{
				Icon:         icons.Check,
				Height:       30,
				Disabled:     up.GitBusy || strings.TrimSpace(up.CommitDraft) == "",
				ReduceMotion: reduceMotion,
			}, uAct.SubmitGitCommit)
		})

		// Branch checkout / create row
		ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
			kit.TextField(c, tok, up.BranchDraft, kit.TextFieldOpts{
				Label:       tr("Branch name"),
				Placeholder: tr("Branch name…"),
				Height:      30,
				OnChange:    uAct.SetBranchDraft,
			}).Grow(1)
			kit.KeycapButton(c, tok, tr("Switch branch"), kit.ButtonOpts{
				Height:       30,
				Disabled:     up.GitBusy || strings.TrimSpace(up.BranchDraft) == "",
				ReduceMotion: reduceMotion,
			}, func() { uAct.SubmitGitCheckout(up.BranchDraft, false) })
			kit.KeycapButton(c, tok, tr("New branch"), kit.ButtonOpts{
				Icon:         icons.Plus,
				Height:       30,
				Disabled:     up.GitBusy || strings.TrimSpace(up.BranchDraft) == "",
				ReduceMotion: reduceMotion,
			}, func() { uAct.SubmitGitCheckout(up.BranchDraft, true) })
		})
	})
}
