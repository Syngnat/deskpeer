package main

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/permission"
)

// settingsMacPermissionsPanel renders D09 inside the Settings detail pane with a single set of actions.
func (a *app) settingsMacPermissionsPanel(c *ui.Context, p palette) {
	grantedCount := 0
	statuses := []permission.Status{
		a.macScreenStatus(),
		a.macInputStatus(),
		a.macPermissions.InputMonitoring,
	}
	for _, s := range statuses {
		if s == permission.StatusGranted {
			grantedCount++
		}
	}
	score := float32(grantedCount) / 3.0
	scoreText := fmt.Sprintf("%d/3", grantedCount)
	if a.macLaunchHost != "" {
		score = 0
		scoreText = "—"
	}

	if a.macLaunchHost != "" {
		macTerminalLaunchWarning(c, p, a.macLaunchHost)
	}

	ui.Row(c).WidthPercent(100).Gap(12).AlignItems(ui.Stretch).Children(func() {
		elevatedCard(c, p, 14, 16, 10, func() {
			ui.Column(c).WidthPercent(100).Center().Gap(8).Children(func() {
				circularProgressRing(c, p, 96, score, p.Accent, scoreText, "TCC")
				tText(c, "Permission Readiness").FontSize(12.5).FontWeight(700).TextColor(p.Text)
			})
			ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)
			captureVal := tr("Probe pending")
			if a.macPermissions.CaptureOK {
				captureVal = trf("OK (%dx%d)", a.macPermissions.CaptureWidth, a.macPermissions.CaptureHeight)
			} else if a.macPermissions.CaptureError != "" {
				captureVal = tr("Check failed")
			}
			inputVal := tr("Probe pending")
			if a.macPermissions.InputOK {
				inputVal = tr("EventTap OK")
			} else if a.macPermissions.InputError != "" {
				inputVal = tr("Blocked")
			}
			inspectorMeta(c, p, "Screen Capture", captureVal)
			inspectorMeta(c, p, "Input Injection", inputVal)
			if a.macPermissions.VideoEncoders != "" {
				inspectorMeta(c, p, "Encoders", a.macPermissions.VideoEncoders)
			}
		}).Width(260).Shrink(0)

		elevatedCard(c, p, 14, 16, 8, func() {
			tText(c, "3-Step Troubleshooting").FontSize(12).FontWeight(700).TextColor(p.Accent)
			tText(c, "1. Launch DeskPeer from Finder (not terminal).").FontSize(11).LineHeight(1.4).TextColor(p.TextMuted)
			tText(c, "2. Enable Screen Recording, Accessibility & Input Monitoring.").FontSize(11).LineHeight(1.4).TextColor(p.TextMuted)
			tText(c, "3. Use Request access to repair stale TCC entries.").FontSize(11).LineHeight(1.4).TextColor(p.TextMuted)
		}).Grow(1).MinWidth(0)
	})

	a.macPermissionsCard(c, p)
}

func (a *app) macPermissionsCard(c *ui.Context, p palette) {
	ready := a.macPermissionsReady()
	header := "macOS permissions"
	summary := "Check whether DeskPeer can share this Mac's screen and control it remotely."
	badge := "Not checked"
	if a.macLaunchHost != "" {
		badge = "Relaunch from Finder"
		summary = trf("DeskPeer was launched by %s. macOS attributes screen and input permissions to that terminal.", a.macLaunchHost)
	} else if a.macPermissionsLoaded {
		badge = "Needs attention"
		summary = "Screen Recording and Accessibility are required for remote control."
		if ready {
			badge = "Ready"
			summary = "Screen sharing and remote input are ready."
		}
	}

	elevatedCard(c, p, 16, 18, 12, func() {
		ui.Row(c).WidthPercent(100).Gap(12).AlignItems(ui.Center).Children(func() {
			iconWell(c, p, shieldSVG, 34, ready)
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
				tText(c, header).FontSize(14).FontWeight(650).TextColor(p.Text)
				tText(c, summary).FontSize(11.5).LineHeight(1.4).TextColor(p.TextMuted)
			})
			ui.Row(c).Width(96).Justify(ui.End).AlignItems(ui.Center).Children(func() {
				ringStatusBadge(c, p, badge, ready)
			})
		})

		ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)

		ui.Column(c).WidthPercent(100).Gap(8).Children(func() {
			macPermissionRow(c, a, p, "Screen Recording", "Required to share this Mac's screen.", a.macScreenStatus(), permission.KindScreenRecording)
			macPermissionRow(c, a, p, "Accessibility", "Required for remote mouse and keyboard input.", a.macInputStatus(), permission.KindAccessibility)
			macPermissionRow(c, a, p, "Input Monitoring", "Required on newer macOS versions for global keyboard & hotkey listening.", a.macPermissions.InputMonitoring, permission.KindInputMonitoring)
			macPermissionRow(c, a, p, "Full Disk Access", "Optional. Needed only for protected system folders during file transfers (macOS has no popup; enable manually in System Settings).", a.macPermissions.FullDiskAccess, permission.KindFullDiskAccess)
			macPermissionRow(c, a, p, "Microphone", "Optional. Used only during sessions with microphone audio.", a.macPermissions.Microphone, permission.KindMicrophone)
		})

		macPermissionErrors(c, a, p)

		ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)

		disabled := a.macPermissionsBusy || a.macLaunchHost != ""
		ui.Row(c).WidthPercent(100).Gap(10).AlignItems(ui.Center).Children(func() {
			if a.macPermissionsBusy {
				tText(c, "Checking permission status…").FontSize(11).TextColor(p.TextMuted)
			} else if a.macPermissionsLoaded {
				tText(c, trf("Checked %s", a.macPermissions.CheckedAt.Local().Format("2006-01-02 15:04"))).FontSize(11).TextColor(p.TextMuted)
			}
			ui.Box(c).Grow(1)
			primaryButton(c, p, "Request access", shieldSVG, disabled, func() {
				a.checkMacPermissions(true)
			}).Height(30)
			secondaryButton(c, p, "Check again", refreshSVG, disabled, func() {
				a.checkMacPermissions(false)
			}).Height(30)
		})

		if a.macLaunchHost == "" {
			macPermissionHint(c, p)
		}
	})
}

func macPermissionRow(c *ui.Context, a *app, p palette, title, description string, status permission.Status, kind permission.Kind) {
	granted := status == permission.StatusGranted
	ui.Row(c).WidthPercent(100).Gap(10).AlignItems(ui.Center).Padding(4, 6).Radius(8).Background(p.SurfaceSubtle).Children(func() {
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
			tText(c, title).FontSize(12).FontWeight(650).TextColor(p.Text)
			tText(c, description).FontSize(11).LineHeight(1.35).TextColor(p.TextMuted)
		})
		ui.Row(c).Width(96).Justify(ui.End).AlignItems(ui.Center).Children(func() {
			if a.macLaunchHost != "" {
				ringStatusBadge(c, p, "Not verified", false)
				return
			}
			ringStatusBadge(c, p, macPermissionStatusLabelFor(kind, status), granted)
		})
		toolbarIconButton(c, p, settingsSVG, "Open settings", func() {
			_ = permission.OpenSettings(kind)
		}).Width(110).Justify(ui.Center).Height(28)
	})
}

func macPermissionStatusLabelFor(kind permission.Kind, status permission.Status) string {
	if (kind == permission.KindMicrophone || kind == permission.KindFullDiskAccess) && status == permission.StatusNotDetermined {
		return "Optional"
	}
	return macPermissionStatusLabel(status)
}

func macPermissionErrors(c *ui.Context, a *app, p palette) {
	var messages []string
	if a.macPermissions.CaptureError != "" {
		messages = append(messages, "DeskPeer still cannot capture the screen. Check the DeskPeer entry under Screen Recording.")
	}
	if a.macPermissions.InputError != "" {
		messages = append(messages, "DeskPeer still cannot control input. Check the DeskPeer entry under Accessibility.")
	}
	if a.macPermissions.RepairError != "" {
		messages = append(messages, "macOS could not repair the saved permission. Remove the DeskPeer entry from the relevant list, then request access again.")
	}
	if a.macPermissionsErr != "" {
		messages = append(messages, a.macPermissionsErr)
	}
	if len(messages) == 0 {
		return
	}
	callout := ui.Column(c).WidthPercent(100).Padding(10, 12).Background(p.DangerSoft).Border(1, p.DangerBorder).Radius(8).Gap(4)
	callout.Children(func() {
		for _, message := range messages {
			tText(c, message).FontSize(11).LineHeight(1.4).TextColor(p.Danger)
		}
	})
}

func macPermissionHint(c *ui.Context, p palette) {
	callout := ui.Row(c).WidthPercent(100).Padding(9, 12).Background(p.SurfaceSubtle).Radius(8).Gap(8).AlignItems(ui.Start)
	if c.Preferences().HighContrast {
		callout.Border(1, p.Border)
	}
	callout.Children(func() {
		ui.Icon(c, infoSVG).Size(14, 14).TextColor(p.TextMuted).Margin(1, 0, 0, 0)
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			tText(c, "macOS may list this as DeskPeer or DeskPeer Agent. If a switch is already on but the check fails, use Request access to reset the old entry; Check again reloads the local Agent.").FontSize(10.5).LineHeight(1.4).TextColor(p.TextMuted)
		})
	})
}

func macTerminalLaunchWarning(c *ui.Context, p palette, host string) {
	callout := ui.Row(c).WidthPercent(100).Padding(10, 12).Background(p.WarningSoft).Border(1, p.WarningBorder).Radius(8).Gap(8).AlignItems(ui.Start)
	callout.Children(func() {
		ui.Icon(c, alertSVG).Size(14, 14).TextColor(p.Warning).Margin(1, 0, 0, 0)
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			tText(c, trf("Quit this instance and open the signed DeskPeer.app from Finder. A terminal-launched app inherits %s's TCC permissions, so DeskPeer cannot verify its own Screen Recording or Accessibility access here.", host)).FontSize(11).LineHeight(1.4).TextColor(p.Warning)
		})
	})
}
