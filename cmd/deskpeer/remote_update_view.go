package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

func (a *app) renderFleetRemoteUpdateBanner(c *ui.Context, p palette) {
	f := a.remoteUpdateFleetSummary()
	if f.OutdatedCount == 0 && f.UpdatingCount == 0 {
		return
	}
	ui.Row(c).
		WidthPercent(100).
		Padding(10, 14).
		Gap(10).
		Radius(10).
		AlignItems(ui.Center).
		Background(p.AccentSoft).
		Border(1, p.AccentBorder).
		Shrink(0).
		Children(func() {
			ui.Icon(c, icons.SVG(icons.Download)).Size(16, 16).TextColor(p.Accent).Shrink(0)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				var title string
				if f.OutdatedCount > 0 && f.TargetVersion != "" {
					title = trf("%d target hosts have a newer version (v%s)", f.OutdatedCount, f.TargetVersion)
				} else if f.OutdatedCount > 0 {
					title = trf("%d target hosts have a newer version", f.OutdatedCount)
				} else {
					title = trf("Updating %d target hosts…", f.UpdatingCount)
				}
				ui.Text(c, title).FontSize(12.5).FontWeight(700).TextColor(p.Text).SingleLine().TruncateMiddle()

				var sub string
				if f.UpdatingCount > 0 && f.UpdatableOnlineCount > 0 {
					sub = trf("%d updating · %d online ready for one-click update", f.UpdatingCount, f.UpdatableOnlineCount)
				} else if f.UpdatingCount > 0 {
					sub = tr("Hosts will reconnect automatically after applying the verified update.")
				} else if f.UpdatableOnlineCount < f.OutdatedCount {
					sub = trf("%d online ready now; offline or package-managed hosts can update later.", f.UpdatableOnlineCount)
				} else {
					sub = tr("All outdated hosts are online and ready for signed one-click update.")
				}
				ui.Text(c, sub).FontSize(11).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
			})
			if f.UpdatableOnlineCount > 0 {
				lbl := trf("Update all (%d)", f.UpdatableOnlineCount)
				if f.Busy {
					lbl = tr("Sending…")
				}
				primaryButton(c, p, lbl, icons.SVG(icons.Download), f.Busy, a.triggerAllRemoteUpdates).Height(32)
			} else if f.UpdatingCount > 0 {
				rawPillBadge(c, p, trf("Updating (%d)", f.UpdatingCount), badgeAccent)
			}
		})
}

func (a *app) renderFleetDeviceUpdatePill(c *ui.Context, p palette, device client.Device) {
	if !a.isOwnedRemoteTargetForUpdate(device) {
		return
	}
	if device.UpdateStatus != nil {
		lbl := formatRemoteUpdateStatusLabel(device.UpdateStatus.Phase, device.UpdateStatus.Progress)
		if lbl != "" {
			tone := badgeAccent
			switch device.UpdateStatus.Phase {
			case protocol.RemoteUpdatePhaseFailed:
				tone = badgeDanger
			case protocol.RemoteUpdatePhaseUpToDate:
				tone = badgeSuccess
			}
			rawPillBadge(c, p, lbl, tone)
			return
		}
	}
	if a.isRemoteHostOutdated(device) {
		if device.Online && device.RemoteUpdateCapable {
			rawPillBadge(c, p, tr("Update available"), badgeAccent)
		} else {
			rawPillBadge(c, p, tr("Outdated"), badgeNeutral)
		}
	}
}

func (a *app) renderFleetInspectorRemoteUpdateAction(c *ui.Context, p palette, device client.Device) {
	if !a.isOwnedRemoteTargetForUpdate(device) {
		return
	}
	inFlight := device.UpdateStatus != nil && protocol.IsRemoteUpdateInFlight(device.UpdateStatus.Phase)
	outdated := a.isRemoteHostOutdated(device)
	canTrigger := outdated && device.Online && device.RemoteUpdateCapable && !inFlight
	if canTrigger {
		targetVer := a.latestKnownHostVersion()
		lbl := tr("Update host")
		if targetVer != "" {
			lbl = trf("Update to v%s", targetVer)
		}
		primaryButton(c, p, lbl, icons.SVG(icons.Download), a.isRemoteDeviceUpdateBusy(device.ID), func() {
			a.triggerSingleRemoteUpdate(device.ID)
		}).WidthPercent(100).Height(34)
		return
	}
	if device.UpdateStatus != nil {
		lbl := formatRemoteUpdateStatusLabel(device.UpdateStatus.Phase, device.UpdateStatus.Progress)
		if lbl != "" {
			ui.Column(c).WidthPercent(100).Padding(8, 10).Radius(8).Gap(3).Background(p.CardBG).Border(1, p.Border).Children(func() {
				ui.Text(c, lbl).FontSize(12).FontWeight(600).TextColor(p.Accent)
				if msg := strings.TrimSpace(device.UpdateStatus.Error); msg != "" {
					ui.Text(c, msg).FontSize(11).TextColor(p.Danger)
				}
			})
		}
		return
	}
	if outdated && device.Online && !device.RemoteUpdateCapable {
		ui.Row(c).WidthPercent(100).Padding(8, 10).Radius(8).Gap(6).AlignItems(ui.Center).Background(p.CardBG).Border(1, p.Border).Children(func() {
			ui.Icon(c, icons.SVG(icons.Info)).Size(14, 14).TextColor(p.TextMuted).Shrink(0)
			tText(c, "Needs one local update before remote one-click update is available.").FontSize(11).TextColor(p.TextMuted)
		})
	}
}

func formatFleetVersionMeta(device client.Device) string {
	if v := strings.TrimSpace(device.AppVersion); v != "" {
		return fmt.Sprintf("v%s", v)
	}
	return "—"
}

func (a *app) renderWorkbenchRemoteUpdateBanner(c *ui.Context, p palette) {
	f := a.remoteUpdateFleetSummary()
	if f.OutdatedCount == 0 && f.UpdatingCount == 0 {
		return
	}
	a.renderFleetRemoteUpdateBanner(c, p)
	ui.Box(c).Height(8).Shrink(0)
}

func (a *app) renderMinimalRemoteUpdateBanner(c *ui.Context, p palette) {
	f := a.remoteUpdateFleetSummary()
	if f.OutdatedCount == 0 && f.UpdatingCount == 0 {
		return
	}
	a.renderFleetRemoteUpdateBanner(c, p)
	ui.Box(c).Height(14).Shrink(0)
}

func (a *app) renderWorkbenchDeviceUpdateBadge(c *ui.Context, p palette, device client.Device) {
	if !a.isOwnedRemoteTargetForUpdate(device) {
		return
	}
	if device.UpdateStatus != nil {
		if lbl := formatRemoteUpdateStatusLabel(device.UpdateStatus.Phase, device.UpdateStatus.Progress); lbl != "" {
			bg := p.AccentSoft
			border := p.AccentSoftBorder
			fg := p.Accent
			if device.UpdateStatus.Phase == protocol.RemoteUpdatePhaseFailed {
				bg = p.DangerSoft
				border = p.DangerBorder
				fg = p.Danger
			}
			ui.Box(c).Padding(1, 5).Radius(4).Background(bg).Border(1, border).Shrink(0).Children(func() {
				ui.Text(c, lbl).FontSize(8.5).FontWeight(700).TextColor(fg).SingleLine()
			})
			return
		}
	}
	if a.isRemoteHostOutdated(device) {
		ui.Box(c).Padding(1, 5).Radius(4).Background(p.AccentSoft).Border(1, p.AccentSoftBorder).Shrink(0).Children(func() {
			tText(c, "Update").FontSize(8.5).FontWeight(700).TextColor(p.Accent).SingleLine()
		})
	}
}

func (a *app) renderWorkbenchStageUpdateAction(c *ui.Context, p palette, device client.Device) {
	if !a.isOwnedRemoteTargetForUpdate(device) {
		return
	}
	inFlight := device.UpdateStatus != nil && protocol.IsRemoteUpdateInFlight(device.UpdateStatus.Phase)
	outdated := a.isRemoteHostOutdated(device)
	if outdated && device.Online && device.RemoteUpdateCapable && !inFlight {
		lbl := tr("Update host")
		if v := a.latestKnownHostVersion(); v != "" {
			lbl = trf("Update to v%s", v)
		}
		secondaryButton(c, p, lbl, icons.SVG(icons.Download), a.isRemoteDeviceUpdateBusy(device.ID), func() {
			a.triggerSingleRemoteUpdate(device.ID)
		}).Height(28).PaddingX(9)
		return
	}
	a.renderFleetDeviceUpdatePill(c, p, device)
}

func (a *app) renderMinimalHeroUpdateAction(c *ui.Context, p palette, device client.Device) {
	if !a.isOwnedRemoteTargetForUpdate(device) {
		return
	}
	inFlight := device.UpdateStatus != nil && protocol.IsRemoteUpdateInFlight(device.UpdateStatus.Phase)
	outdated := a.isRemoteHostOutdated(device)
	if outdated && device.Online && device.RemoteUpdateCapable && !inFlight {
		lbl := tr("Update host")
		if v := a.latestKnownHostVersion(); v != "" {
			lbl = trf("Update to v%s", v)
		}
		minimalPillButton(c, p, lbl, icons.SVG(icons.Download), false, a.isRemoteDeviceUpdateBusy(device.ID), func() {
			a.triggerSingleRemoteUpdate(device.ID)
		})
		return
	}
	a.renderFleetDeviceUpdatePill(c, p, device)
}
