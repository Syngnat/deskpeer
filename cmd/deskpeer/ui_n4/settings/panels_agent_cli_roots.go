package settings

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderAgentAllowedRoots(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentCLISettingsState,
	act uibridge.Actions,
	aAct uibridge.AgentCLISettingsActions,
	reduceMotion bool,
) {
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, act.Translate("Allowed Workspace Directories")).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary)
			ui.Text(c, fmt.Sprintf("%s (%d)", act.Translate("Remote AI Agents may only run inside these folders."), len(ag.AllowedRoots))).
				FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
		})
		kit.KeycapButton(c, tok, act.Translate("Add directory"), kit.ButtonOpts{
			Icon:         icons.Folder,
			Height:       30,
			ReduceMotion: reduceMotion,
		}, aAct.PickAllowedDir)
	})

	draftRoot := ag.DraftRootPath
	ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
		kit.TextField(c, tok, draftRoot, kit.TextFieldOpts{
			Placeholder: act.Translate("Enter workspace path (e.g. ~/Projects/app)"),
			Icon:        icons.Folder,
			Height:      34,
			OnChange: func(v string) {
				draftRoot = v
				aAct.SetDraftRootPath(v)
			},
			OnSubmit: aAct.AddDraftRootPath,
		}).Grow(1)
		kit.PrimaryButton(c, tok, act.Translate("Add path"), kit.ButtonOpts{
			Icon:         icons.Plus,
			Height:       34,
			Disabled:     strings.TrimSpace(draftRoot) == "",
			ReduceMotion: reduceMotion,
		}, aAct.AddDraftRootPath)
	})

	if len(ag.AllowedRoots) == 0 {
		kit.Banner(c, tok, icons.Alert,
			act.Translate("No workspace directories added yet"),
			act.Translate("Add at least one folder before running Remote AI Agents. Home and root directories are never exposed automatically."),
			styles.ToneWarning, nil,
		)
	} else {
		ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
			for _, rootPath := range ag.AllowedRoots {
				dir := rootPath
				ui.Box(c).Key("n4-root-" + dir).WidthPercent(100).Children(func() {
					kit.GrooveRow(c, tok, 8, 12, 8, styles.RadiusSM, func() {
						ui.Icon(c, icons.SVG(icons.Folder)).Size(float32(icons.SizeSM), float32(icons.SizeSM)).TextColor(tok.ColorTextSecondary).Shrink(0)
						ui.Text(c, dir).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextPrimary).Grow(1).SingleLine().TruncateMiddle()
						kit.KeycapButton(c, tok, act.Translate("Remove"), kit.ButtonOpts{
							Height:       26,
							ReduceMotion: reduceMotion,
						}, func() {
							aAct.RemoveAllowedDir(dir)
						})
					})
				})
			}
		})
	}

	if len(ag.DiscoveredWorkspaces) > 0 {
		renderAgentDiscoveredSettingsWorkspaces(c, tok, ag, act, aAct, reduceMotion)
	}
}

func renderAgentDiscoveredSettingsWorkspaces(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentCLISettingsState,
	act uibridge.Actions,
	aAct uibridge.AgentCLISettingsActions,
	reduceMotion bool,
) {
	kit.Divider(c, tok)
	ui.Column(c).WidthPercent(100).Gap(2).Children(func() {
		ui.Text(c, act.Translate("Discovered Agent Workspaces")).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary)
		ui.Text(c, act.Translate("Recent project folders detected from Claude Code, Codex, and Antigravity on this device.")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
	})
	ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
		for _, item := range ag.DiscoveredWorkspaces {
			ws := item
			ui.Box(c).Key("n4-disc-ws-" + ws.Path).WidthPercent(100).Children(func() {
				kit.GrooveRow(c, tok, 8, 12, 8, styles.RadiusSM, func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
						ui.Text(c, ws.Path).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextPrimary).SingleLine().TruncateMiddle()
						ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
							for _, aid := range ws.AgentIDs {
								kit.StatusPill(c, tok, aid, styles.ToneNeutral, false)
							}
							if ws.SessionCount == 1 {
								ui.Text(c, act.Translate("1 session")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
							} else if ws.SessionCount > 1 {
								ui.Text(c, fmt.Sprintf(act.Translate("%d sessions"), ws.SessionCount)).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
							}
						})
					})
					if ws.Allowed {
						kit.StatusPill(c, tok, act.Translate("Allowed"), styles.ToneSuccess, true)
					} else {
						kit.PrimaryButton(c, tok, act.Translate("Add"), kit.ButtonOpts{
							Key:          "n4-disc-add-" + ws.Path,
							Icon:         icons.Plus,
							Height:       26,
							ReduceMotion: reduceMotion,
						}, func() {
							aAct.AddAllowedDirPath(ws.Path)
						})
					}
				})
			})
		}
	})
}
