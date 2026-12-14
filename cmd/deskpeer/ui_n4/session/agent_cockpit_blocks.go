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
	refs := uibridge.ExtractFileRefsWithContext(msg.Text, cwd, msg.Tools)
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

func renderAgentApprovalCard(
	c *ui.Context,
	tok styles.Tokens,
	ap *uibridge.AgentApprovalState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	if ap == nil {
		return
	}
	tone := styles.ToneWarning
	if ap.Risk == "high" {
		tone = styles.ToneDanger
	}
	tp := styles.ResolveTone(tok, tone)
	cAct := act.Agent.Cockpit
	ui.Column(c).Key("ap-"+ap.ID).WidthPercent(100).Padding(10, 12).Gap(8).Radius(styles.RadiusMD).
		Background(tp.BG).Border(1, tp.Border).Children(func() {
		ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.SVG(icons.ShieldAlert)).Size(16, 16).TextColor(tp.FG)
			ui.Text(c, ap.Title).FontSize(styles.TextSM).FontWeight(600).TextColor(tp.FG).Grow(1).SingleLine().TruncateMiddle()
			if ap.Decision != "" {
				kit.StatusPill(c, tok, approvalDecisionLabel(ap.Decision, act.Translate), styles.ToneNeutral, false)
			} else if ap.Risk != "" {
				kit.StatusPill(c, tok, strings.ToUpper(ap.Risk), tone, true)
			}
		})
		if strings.TrimSpace(ap.Detail) != "" {
			ui.Text(c, ap.Detail).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextPrimary).LineHeight(1.4).Selectable()
		}
		if strings.TrimSpace(ap.Reason) != "" {
			ui.Text(c, ap.Reason).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).LineHeight(1.35)
		}
		if ap.Decision == "" {
			ui.Row(c).WidthPercent(100).Gap(6).Wrap().Children(func() {
				kit.PrimaryButton(c, tok, act.Translate("Approve Once"), kit.ButtonOpts{
					Key:          "ap-once-" + ap.ID,
					Icon:         icons.Check,
					Height:       28,
					ReduceMotion: reduceMotion,
				}, func() {
					cAct.DecideApproval(ap.TaskID, ap.RunID, ap.ID, "allow_once")
				})
				kit.KeycapButton(c, tok, act.Translate("Allow This Session"), kit.ButtonOpts{
					Key:          "ap-sess-" + ap.ID,
					Icon:         icons.Shield,
					Height:       28,
					ReduceMotion: reduceMotion,
				}, func() {
					cAct.DecideApproval(ap.TaskID, ap.RunID, ap.ID, "allow_session")
				})
				kit.DangerButton(c, tok, act.Translate("Reject"), false, kit.ButtonOpts{
					Key:          "ap-deny-" + ap.ID,
					Icon:         icons.Close,
					Height:       28,
					ReduceMotion: reduceMotion,
				}, func() {
					cAct.DecideApproval(ap.TaskID, ap.RunID, ap.ID, "deny")
				})
			})
		}
	})
}

func approvalDecisionLabel(dec string, tr func(string) string) string {
	switch dec {
	case "allow_once":
		return tr("Approved once")
	case "allow_session":
		return tr("Allowed for session")
	case "deny":
		return tr("Rejected")
	default:
		return dec
	}
}

func renderAgentCheckpointRow(
	c *ui.Context,
	tok styles.Tokens,
	msg uibridge.AgentChatMessageState,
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
		if strings.TrimSpace(msg.CheckpointID) != "" {
			kit.KeycapButton(c, tok, act.Translate("Undo Turn"), kit.ButtonOpts{
				Key:          "undo-" + msg.CheckpointID,
				Icon:         icons.RotateCcw,
				Height:       24,
				ReduceMotion: reduceMotion,
			}, func() {
				cAct.RollbackCheckpoint(msg.CheckpointID)
			})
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
			act.Agent.Cockpit.EscalateSession(hint.Target)
		})
	})
}

func nonEmptyString(v, fallback string) string {
	if strings.TrimSpace(v) != "" {
		return v
	}
	return fallback
}
