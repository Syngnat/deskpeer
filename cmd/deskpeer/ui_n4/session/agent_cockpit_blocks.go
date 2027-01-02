package session

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderAgentGroupedTools(
	c *ui.Context,
	tok styles.Tokens,
	cwd string,
	msg uibridge.AgentChatMessageState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	visible := uibridge.FilterVisibleAgentTools(msg.Tools)
	if len(visible) == 0 {
		return
	}
	if len(visible) == 1 {
		renderAgentToolCard(c, tok, cwd, msg.ID, visible[0], act, reduceMotion)
		return
	}
	summary := uibridge.FormatAgentActivitySummary(msg, act.Translate)
	chev := icons.ChevronRight
	if msg.ToolsExpanded {
		chev = icons.ChevronDown
	}
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
		btn := ui.ButtonBase(c).
			Key("toolgrp-"+msg.ID).
			Label(summary).
			MaxWidthPercent(100).
			Padding(3, 6, 3, 2).
			Gap(5).
			Radius(styles.RadiusXS).
			AlignItems(ui.Center)
		if btn.Hovered() {
			btn.Background(tok.ColorCanvasBG)
		}
		btn.Children(func() {
			ui.Text(c, summary).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextMuted).SingleLine().TruncateMiddle().MinWidth(0)
			ui.Icon(c, icons.SVG(chev)).Size(12, 12).TextColor(tok.ColorTextMuted).Shrink(0)
		})
		if btn.Clicked() {
			act.Agent.Cockpit.ToggleToolsGroup(msg.ID)
		}
	})
	if msg.ToolsExpanded {
		wrap := ui.Column(c).WidthPercent(100).Padding(2, 0, 6, 14).Gap(3)
		motion.ApplyCollapseTransition(wrap, "toolgrp-body-"+msg.ID, reduceMotion).Children(func() {
			for _, tc := range visible {
				renderAgentToolCard(c, tok, cwd, msg.ID, tc, act, reduceMotion)
			}
		})
	}
}

func renderAgentFileRefsStrip(
	c *ui.Context,
	tok styles.Tokens,
	cwd string,
	msg uibridge.AgentChatMessageState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	refs := uibridge.ExtractFileRefsWithContextCached(msg.ID, msg.Text, cwd, msg.Tools)
	if len(refs) == 0 {
		return
	}
	ui.Row(c).WidthPercent(100).Gap(6).Wrap().Children(func() {
		for _, ref := range refs {
			r := ref
			kit.KeycapButton(c, tok, r.Label, kit.ButtonOpts{
				Key:          "fref-" + msg.ID + "-" + r.Path + "-" + r.Label,
				Tooltip:      r.Path,
				Icon:         icons.FileCode,
				Height:       24,
				Radius:       styles.RadiusPill,
				ReduceMotion: reduceMotion,
			}, func() {
				act.Agent.Cockpit.OpenFilePreview(r.Path, r.Line)
			})
		}
	})
}

func renderAgentCheckpointRow(
	c *ui.Context,
	tok styles.Tokens,
	msg uibridge.AgentChatMessageState,
	armedConfirmKey string,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	if strings.TrimSpace(msg.CheckpointID) == "" && msg.ChangedFiles == 0 {
		return
	}
	cAct := act.Agent.Cockpit
	kit.GrooveRow(c, tok, 6, 10, 8, styles.RadiusSM, func() {
		ui.Icon(c, icons.SVG(icons.GitDiff)).Size(14, 14).TextColor(tok.ColorSuccess)
		label := act.Translate("Checkpoint saved")
		if msg.ChangedFiles > 0 {
			label = fmt.Sprintf(act.Translate("%d files changed (+%d / -%d)"), msg.ChangedFiles, msg.Additions, msg.Deletions)
		}
		ui.Text(c, label).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).Grow(1).SingleLine().TruncateMiddle()
		if msg.ChangedFiles > 0 {
			kit.KeycapButton(c, tok, act.Translate("View Diff"), kit.ButtonOpts{
				Height:       24,
				ReduceMotion: reduceMotion,
			}, cAct.OpenDiff)
		}
		if cpID := strings.TrimSpace(msg.CheckpointID); cpID != "" {
			armed := uibridge.ConfirmKeyUndoCheckpoint(cpID) == armedConfirmKey
			undoLbl := act.Translate("Undo Turn")
			if armed {
				undoLbl = act.Translate("Click again to confirm")
				kit.DangerButton(c, tok, undoLbl, true, kit.ButtonOpts{
					Key:          "undo-" + cpID,
					Icon:         icons.RotateCcw,
					Height:       24,
					ReduceMotion: reduceMotion,
				}, func() {
					cAct.RollbackCheckpoint(cpID)
				})
			} else {
				kit.KeycapButton(c, tok, undoLbl, kit.ButtonOpts{
					Key:          "undo-" + cpID,
					Icon:         icons.RotateCcw,
					Height:       24,
					ReduceMotion: reduceMotion,
				}, func() {
					cAct.RollbackCheckpoint(cpID)
				})
			}
		}
	})
}

func renderAgentArtifactCards(
	c *ui.Context,
	tok styles.Tokens,
	artifacts []uibridge.AgentArtifactState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	if len(artifacts) == 0 {
		return
	}
	cAct := act.Agent.Cockpit
	ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
		for _, item := range artifacts {
			art := item
			ic := icons.File
			if art.IsImage {
				ic = icons.FileImage
			}
			kit.GrooveRow(c, tok, 6, 10, 8, styles.RadiusSM, func() {
				ui.Icon(c, icons.SVG(ic)).Size(14, 14).TextColor(tok.ColorTextSecondary)
				meta := art.Name
				if sz := uibridge.FormatCompactFileSize(art.Size); sz != "" {
					meta = fmt.Sprintf("%s · %s", art.Name, sz)
				}
				ui.Text(c, meta).FontSize(styles.TextXS).TextColor(tok.ColorTextPrimary).Grow(1).SingleLine().TruncateMiddle()
				kit.KeycapButton(c, tok, act.Translate("Preview"), kit.ButtonOpts{
					Height:       24,
					ReduceMotion: reduceMotion,
				}, func() {
					cAct.PreviewArtifact(art.ID)
				})
				kit.KeycapButton(c, tok, act.Translate("Save"), kit.ButtonOpts{
					Icon:         icons.Download,
					Height:       24,
					ReduceMotion: reduceMotion,
				}, func() {
					cAct.SaveArtifactLocal(art.ID)
				})
			})
		}
	})
}

func renderAgentSnapshotBanner(
	c *ui.Context,
	tok styles.Tokens,
	snap *uibridge.AgentArtifactState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	if snap == nil {
		return
	}
	cAct := act.Agent.Cockpit
	kit.GrooveRow(c, tok, 6, 10, 8, styles.RadiusSM, func() {
		ui.Icon(c, icons.SVG(icons.Camera)).Size(14, 14).TextColor(tok.ColorSuccess)
		label := snap.Name
		if snap.Loading {
			label = fmt.Sprintf("%s (%d%%)", snap.Name, int(snap.Progress*100))
		} else if snap.Width > 0 && snap.Height > 0 {
			label = fmt.Sprintf("%s (%dx%d)", snap.Name, snap.Width, snap.Height)
		}
		ui.Text(c, label).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1).SingleLine().TruncateMiddle()
		kit.KeycapButton(c, tok, act.Translate("Preview"), kit.ButtonOpts{
			Height:       24,
			ReduceMotion: reduceMotion,
		}, func() {
			cAct.PreviewArtifact(snap.ID)
		})
		if snap.AttachmentID != "" {
			kit.PrimaryButton(c, tok, act.Translate("Attach to Prompt"), kit.ButtonOpts{
				Icon:         icons.Plus,
				Height:       24,
				ReduceMotion: reduceMotion,
			}, func() {
				cAct.AttachSnapshotToPrompt(snap.ID)
			})
		}
	})
}

func renderAgentEscalateHint(
	c *ui.Context,
	tok styles.Tokens,
	hint *uibridge.AgentEscalateHintState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	if hint == nil || strings.TrimSpace(hint.Target) == "" {
		return
	}
	lbl := act.Translate("Open Desktop View")
	ic := icons.Monitor
	switch hint.Target {
	case "files":
		lbl = act.Translate("Browse Workspace Files")
		ic = icons.Folder
	case "shell":
		lbl = act.Translate("Open Shell in Workspace")
		ic = icons.Terminal
	}
	kit.GrooveRow(c, tok, 6, 10, 8, styles.RadiusSM, func() {
		ui.Icon(c, icons.SVG(ic)).Size(14, 14).TextColor(tok.ColorTextSecondary)
		reason := nonEmptyString(hint.Reason, lbl)
		ui.Text(c, reason).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).Grow(1).SingleLine().TruncateMiddle()
		kit.KeycapButton(c, tok, lbl, kit.ButtonOpts{
			Icon:         ic,
			Height:       24,
			ReduceMotion: reduceMotion,
		}, func() {
			act.Agent.Cockpit.EscalateSessionAt(hint.Target, hint.Cwd)
		})
	})
}

func nonEmptyString(v, fallback string) string {
	if strings.TrimSpace(v) != "" {
		return v
	}
	return fallback
}
