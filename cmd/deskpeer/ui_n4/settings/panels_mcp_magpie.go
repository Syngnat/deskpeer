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

func splitN4MCPClients(clients []uibridge.MCPClientItem) (magpieHub *uibridge.MCPClientItem, standalone, undetected []uibridge.MCPClientItem) {
	for i := range clients {
		if clients[i].ID == "magpie" && clients[i].MCPInstalled {
			cp := clients[i]
			magpieHub = &cp
			break
		}
	}
	var managedNames []string
	seenManaged := make(map[string]bool)
	appendManagedName := func(name string) {
		trimmed := strings.TrimSpace(name)
		if trimmed == "" || seenManaged[trimmed] {
			return
		}
		seenManaged[trimmed] = true
		managedNames = append(managedNames, trimmed)
	}
	if magpieHub != nil {
		for _, nm := range magpieHub.ManagedClientNames {
			appendManagedName(nm)
		}
	}
	for _, cl := range clients {
		if magpieHub != nil && cl.ID == "magpie" {
			continue
		}
		if magpieHub != nil && cl.ManagedBy == "magpie" {
			appendManagedName(cl.Name)
			if cl.MCPInstalled && cl.ConfigIssue != "" && magpieHub.ConfigIssue == "" {
				standalone = append(standalone, cl)
			}
			continue
		}
		if cl.MCPInstalled || cl.ManagedBy != "" || cl.ClientPresent {
			standalone = append(standalone, cl)
		} else {
			undetected = append(undetected, cl)
		}
	}
	if magpieHub != nil {
		magpieHub.ManagedClientNames = managedNames
		if len(managedNames) > magpieHub.ManagedCount {
			magpieHub.ManagedCount = len(managedNames)
		}
	}
	return magpieHub, standalone, undetected
}

func hasN4BulkInstallableMCPClient(magpieHub *uibridge.MCPClientItem, standalone []uibridge.MCPClientItem) bool {
	if magpieHub != nil && magpieHub.ConfigIssue != "" {
		return true
	}
	for _, cl := range standalone {
		if cl.ManagedBy != "" {
			if cl.MCPInstalled && cl.ConfigIssue != "" {
				return true
			}
			continue
		}
		if cl.ClientPresent || cl.MCPInstalled {
			return true
		}
	}
	return false
}

func renderN4MagpieHubCard(
	c *ui.Context,
	tok styles.Tokens,
	item uibridge.MCPClientItem,
	showAll bool,
	busy bool,
	act uibridge.Actions,
	mAct uibridge.MCPSettingsActions,
	reduceMotion bool,
) {
	ui.Box(c).Key("n4-mcp-client-magpie").WidthPercent(100).Children(func() {
		kit.Groove(c, tok, 10, 12, 8, styles.RadiusSM, func() {
			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, item.Name).FontSize(styles.TextSM).FontWeight(700).TextColor(tok.ColorTextPrimary).SingleLine()
						if item.ConfigIssue != "" {
							kit.StatusPill(c, tok, n4MCPConfigIssueLabel(act, item.ConfigIssue), styles.ToneWarning, true)
						} else {
							kit.StatusPill(c, tok, "MCP", styles.ToneSuccess, true)
						}
						if item.SkillInstalled {
							kit.StatusPill(c, tok, "Skill", styles.ToneAccent, false)
						}
					})
					ui.Text(c, item.ConfigPath).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine().TruncateMiddle()
					if item.ConfigIssue != "" && strings.TrimSpace(item.ConfiguredCommand) != "" {
						ui.Text(c, n4MCPConfigIssueDetail(act, item.ConfigIssue, item.ConfiguredCommand)).FontSize(styles.TextXS).TextColor(tok.ColorDanger).SingleLine().TruncateMiddle()
					}
				})
				if item.ConfigIssue != "" {
					kit.PrimaryButton(c, tok, act.Translate("Repair"), kit.ButtonOpts{
						Icon:         icons.Refresh,
						Height:       28,
						Disabled:     busy,
						ReduceMotion: reduceMotion,
					}, func() { mAct.InstallClient(item.ID) })
				} else {
					kit.KeycapButton(c, tok, act.Translate("Reinstall"), kit.ButtonOpts{
						Height:       28,
						Disabled:     busy,
						ReduceMotion: reduceMotion,
					}, func() { mAct.InstallClient(item.ID) })
				}
				kit.DangerButton(c, tok, act.Translate("Remove"), false, kit.ButtonOpts{
					Height:       28,
					Disabled:     busy,
					ReduceMotion: reduceMotion,
				}, func() { mAct.UninstallClient(item.ID) })
			})
			if len(item.ManagedClientNames) > 0 {
				renderN4MagpieManagedChips(c, tok, item, showAll, act, mAct)
			}
		})
	})
}

func renderN4MagpieManagedChips(
	c *ui.Context,
	tok styles.Tokens,
	item uibridge.MCPClientItem,
	showAll bool,
	act uibridge.Actions,
	mAct uibridge.MCPSettingsActions,
) {
	dotColor := tok.ColorSuccess
	if item.ConfigIssue != "" {
		dotColor = tok.ColorWarning
	}
	visible := item.ManagedClientNames
	hidden := 0
	if !showAll && len(visible) > uibridge.MaxCollapsedMagpieClients {
		hidden = len(visible) - uibridge.MaxCollapsedMagpieClients
		visible = visible[:uibridge.MaxCollapsedMagpieClients]
	}
	ui.Column(c).WidthPercent(100).Padding(8, 10).Radius(styles.RadiusSM).
		Background(tok.SurfaceRaisedCard.From).Border(1, tok.ColorDivider).Gap(6).Children(func() {
		ui.Text(c, fmt.Sprintf(act.Translate("Routed via Magpie (%d)"), len(item.ManagedClientNames))).
			FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextSecondary)
		ui.Row(c).WidthPercent(100).Wrap().Gap(6).AlignItems(ui.Center).Children(func() {
			for _, name := range visible {
				ui.Row(c).Padding(3, 8).Radius(styles.RadiusXS).Background(tok.ColorCanvasBG).Border(1, tok.ColorDivider).AlignItems(ui.Center).Gap(5).Children(func() {
					ui.Box(c).Width(5).Height(5).Radius(styles.RadiusPill).Background(dotColor).Shrink(0)
					ui.Text(c, name).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextPrimary).SingleLine()
				})
			}
			if hidden > 0 {
				moreLbl := fmt.Sprintf(act.Translate("+%d more"), hidden)
				btn := ui.ButtonBase(c).Key("n4-magpie-managed-more").Label(moreLbl).
					Padding(3, 8).Radius(styles.RadiusXS).Background(tok.SurfaceKeycapLight.From).Border(1, tok.ColorDivider).Center()
				btn.Children(func() {
					ui.Text(c, moreLbl).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary).SingleLine()
				})
				if btn.Clicked() {
					mAct.SetShowAllMagpieManaged(true)
				}
			} else if showAll && len(item.ManagedClientNames) > uibridge.MaxCollapsedMagpieClients {
				colLbl := act.Translate("Collapse")
				btn := ui.ButtonBase(c).Key("n4-magpie-managed-collapse").Label(colLbl).
					Padding(3, 8).Radius(styles.RadiusXS).Background(tok.ColorCanvasBG).Border(1, tok.ColorDivider).Center()
				btn.Children(func() {
					ui.Text(c, colLbl).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextSecondary).SingleLine()
				})
				if btn.Clicked() {
					mAct.SetShowAllMagpieManaged(false)
				}
			}
		})
	})
}
