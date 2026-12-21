package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/terminal"
)

func (a *app) refreshHostShellOptions() {
	if a == nil {
		return
	}
	if policy, err := hostsession.LoadPolicy(hostsession.PolicyPath()); err == nil {
		a.hostDefaultShell = strings.TrimSpace(policy.DefaultShell)
	}
	a.hostShells = terminal.DiscoverShells(a.hostDefaultShell)
}

func (a *app) setPersistentHostDefaultShell(shellID string) {
	if a == nil {
		return
	}
	norm := strings.ToLower(strings.TrimSpace(shellID))
	policy, err := hostsession.LoadPolicy(hostsession.PolicyPath())
	if err != nil {
		policy = hostsession.DefaultPolicy()
	}
	policy.DefaultShell = norm
	if err := hostsession.SavePolicy(hostsession.PolicyPath(), policy); err != nil {
		a.showToast(readableError(err), badgeDanger)
		return
	}
	a.hostDefaultShell = norm
	a.hostShells = terminal.DiscoverShells(norm)
	a.syncWindowsServiceConfigIfRunning()

	label := tr("Auto")
	if norm != "" {
		label = norm
		for _, sh := range a.hostShells {
			if strings.EqualFold(sh.ID, norm) && strings.TrimSpace(sh.Name) != "" {
				label = sh.Name
				break
			}
		}
	}
	a.showToast(fmt.Sprintf("%s: %s", tr("Default Remote Shell"), label), badgeSuccess)
}

func (a *app) buildBridgeHostShellOptions() []uibridge.ShellOption {
	if a == nil {
		return nil
	}
	if len(a.hostShells) == 0 {
		a.hostShells = terminal.DiscoverShells(a.hostDefaultShell)
	}
	out := make([]uibridge.ShellOption, 0, len(a.hostShells))
	for _, sh := range a.hostShells {
		out = append(out, uibridge.ShellOption{
			ID:        sh.ID,
			Name:      sh.Name,
			Path:      sh.Path,
			IsDefault: sh.IsDefault,
		})
	}
	return out
}

func (a *app) renderLegacyHostShellSettingsCard(c *ui.Context, p palette) {
	shells := a.buildBridgeHostShellOptions()
	curDefault := strings.ToLower(strings.TrimSpace(a.hostDefaultShell))
	activeLabel := tr("Auto")
	for _, sh := range shells {
		if curDefault != "" && strings.EqualFold(sh.ID, curDefault) {
			activeLabel = sh.Name
			break
		}
	}
	elevatedCard(c, p, 16, 18, 10, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
			tText(c, "Remote Shell").FontSize(13).FontWeight(700).TextColor(p.Text)
			ui.Box(c).Grow(1)
			pillBadge(c, p, activeLabel, badgeAccent)
		})
		tText(c, "Choose the default command-line shell launched when a controller opens a Remote Shell session on this PC.").
			FontSize(10.5).TextColor(p.TextMuted)

		ui.Column(c).WidthPercent(100).Gap(5).Children(func() {
			// Auto row
			autoSelected := curDefault == ""
			ui.Row(c).Key("legacy-shell-auto").WidthPercent(100).Padding(7, 10).Radius(8).
				Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						tText(c, "Auto").FontSize(11.5).FontWeight(650).TextColor(p.Text)
						if autoSelected {
							pillBadge(c, p, tr("Default"), badgeSuccess)
						}
					})
					tText(c, "Automatically pick the platform's recommended shell.").FontSize(10).TextColor(p.TextMuted)
				})
				if !autoSelected {
					secondaryButton(c, p, "Set as default", nil, false, func() {
						a.setPersistentHostDefaultShell("")
					}).Height(24)
				}
			})

			for _, item := range shells {
				sh := item
				selected := curDefault != "" && strings.EqualFold(curDefault, sh.ID)
				ui.Row(c).Key("legacy-shell-"+sh.ID).WidthPercent(100).Padding(7, 10).Radius(8).
					Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Text(c, sh.Name).FontSize(11.5).FontWeight(650).TextColor(p.Text)
							if selected || (autoSelected && sh.IsDefault) {
								pillBadge(c, p, tr("Default"), badgeSuccess)
							}
						})
						if sh.Path != "" {
							ui.Text(c, sh.Path).Font("monospace").FontSize(10).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
						}
					})
					if !selected {
						secondaryButton(c, p, "Set as default", nil, false, func() {
							a.setPersistentHostDefaultShell(sh.ID)
						}).Height(24)
					}
				})
			}
		})
	})
}
