package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/buildinfo"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/protocol"
)

func isDevBuild() bool {
	if appIsDev() {
		return true
	}
	v := strings.ToLower(strings.TrimSpace(appVersion()))
	if v == "" || v == "dev" {
		return true
	}
	return strings.HasSuffix(v, "-dev") || strings.Contains(v, "-dev.")
}

func (a *app) latestKnownHostVersion() string {
	if isDevBuild() {
		return ""
	}
	if a == nil {
		return buildinfo.AppVersion()
	}
	cur := buildinfo.NormalizeVersion(appVersion())
	if cur == "" {
		cur = buildinfo.AppVersion()
	}
	return buildinfo.MaxVersion(cur, a.availableUpdateVersion)
}

func (a *app) localHostTargetID() string {
	if a == nil {
		return ""
	}
	if id := strings.TrimSpace(a.localAgent.DeviceID); id != "" {
		return id
	}
	for _, d := range a.devices {
		if a.isLocalDevice(d) {
			return d.ID
		}
	}
	return ""
}

func (a *app) isOwnedRemoteTargetForUpdate(d client.Device) bool {
	if a == nil || d.ID == "" {
		return false
	}
	if a.isLocalDevice(d) || d.IsExternal() || (!isRemoteControllableDevice(d) && !isWoLRelayDevice(d)) {
		return false
	}
	return true
}

func (a *app) isRemoteHostOutdated(d client.Device) bool {
	if !a.isOwnedRemoteTargetForUpdate(d) {
		return false
	}
	return buildinfo.IsOutdated(d.AppVersion, a.latestKnownHostVersion())
}

func (a *app) remoteUpdateFleetSummary() uibridge.RemoteUpdateFleetSummary {
	targetVer := a.latestKnownHostVersion()
	out := uibridge.RemoteUpdateFleetSummary{
		TargetVersion: targetVer,
		Busy:          a.remoteUpdateAllBusy,
	}
	for _, d := range a.visibleDevices() {
		if !a.isOwnedRemoteTargetForUpdate(d) {
			continue
		}
		if d.UpdateStatus != nil && protocol.IsRemoteUpdateInFlight(d.UpdateStatus.Phase) {
			out.UpdatingCount++
		}
		if buildinfo.IsOutdated(d.AppVersion, targetVer) {
			out.OutdatedCount++
			if d.Online && d.RemoteUpdateCapable && (d.UpdateStatus == nil || !protocol.IsRemoteUpdateInFlight(d.UpdateStatus.Phase)) {
				out.UpdatableOnlineCount++
			}
		}
	}
	return out
}

func (a *app) isRemoteDeviceUpdateBusy(deviceID string) bool {
	if a == nil || deviceID == "" {
		return false
	}
	return a.remoteUpdateSingleBusy[deviceID]
}

func (a *app) triggerSingleRemoteUpdate(deviceID string) {
	deviceID = strings.TrimSpace(deviceID)
	if a == nil || deviceID == "" || a.user.ID == "" || isDevBuild() {
		return
	}
	if a.remoteUpdateSingleBusy == nil {
		a.remoteUpdateSingleBusy = make(map[string]bool)
	}
	if a.remoteUpdateSingleBusy[deviceID] {
		return
	}
	targetVer := a.latestKnownHostVersion()
	if targetVer == "" {
		return
	}
	a.remoteUpdateSingleBusy[deviceID] = true
	api := a.apiClient()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		res, err := api.TriggerDeviceUpdate(ctx, deviceID, client.RemoteUpdateDeviceRequest{
			TargetVersion: targetVer,
		})
		a.update(func() {
			delete(a.remoteUpdateSingleBusy, deviceID)
			if err != nil {
				a.showToast(trf("Failed to trigger host update: %s", readableError(err)), badgeDanger)
				return
			}
			if !res.Accepted {
				a.showToast(remoteUpdateSkipReasonText(res.Reason), badgeAccent)
				return
			}
			for i := range a.devices {
				if a.devices[i].ID == deviceID {
					a.devices[i].UpdateStatus = &protocol.DeviceUpdateStatusPayload{
						RequestID:      res.RequestID,
						DeviceID:       deviceID,
						Phase:          protocol.RemoteUpdatePhaseQueued,
						CurrentVersion: a.devices[i].AppVersion,
						TargetVersion:  targetVer,
						UpdatedAt:      time.Now().UTC().Unix(),
					}
					break
				}
			}
			a.showToast(tr("Update command sent to target host."), badgeSuccess)
		})
	}()
}

func (a *app) triggerAllRemoteUpdates() {
	if a == nil || a.user.ID == "" || a.remoteUpdateAllBusy || isDevBuild() {
		return
	}
	summary := a.remoteUpdateFleetSummary()
	if summary.UpdatableOnlineCount == 0 {
		if summary.UpdatingCount > 0 {
			a.showToast(tr("Target hosts are already updating."), badgeNeutral)
		} else {
			a.showToast(tr("No online target hosts available for remote update."), badgeNeutral)
		}
		return
	}
	a.remoteUpdateAllBusy = true
	targetVer := summary.TargetVersion
	excludeID := a.localHostTargetID()
	api := a.apiClient()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		resp, err := api.TriggerUpdateAllDevices(ctx, client.RemoteUpdateAllRequest{
			TargetVersion:   targetVer,
			ExcludeDeviceID: excludeID,
		})
		a.update(func() {
			a.remoteUpdateAllBusy = false
			if err != nil {
				a.showToast(trf("Failed to update target hosts: %s", readableError(err)), badgeDanger)
				return
			}
			acceptedSet := make(map[string]bool, len(resp.Results))
			for _, r := range resp.Results {
				if r.Accepted {
					acceptedSet[r.DeviceID] = true
				}
			}
			nowUnix := time.Now().UTC().Unix()
			for i := range a.devices {
				if acceptedSet[a.devices[i].ID] {
					a.devices[i].UpdateStatus = &protocol.DeviceUpdateStatusPayload{
						RequestID:      resp.RequestID,
						DeviceID:       a.devices[i].ID,
						Phase:          protocol.RemoteUpdatePhaseQueued,
						CurrentVersion: a.devices[i].AppVersion,
						TargetVersion:  targetVer,
						UpdatedAt:      nowUnix,
					}
				}
			}
			if resp.Dispatched > 0 && resp.Skipped > 0 {
				a.showToast(trf("Update started on %d hosts (%d skipped).", resp.Dispatched, resp.Skipped), badgeSuccess)
			} else if resp.Dispatched > 0 {
				a.showToast(trf("Update started on %d hosts.", resp.Dispatched), badgeSuccess)
			} else {
				a.showToast(tr("No online target hosts available for remote update."), badgeNeutral)
			}
		})
	}()
}

func remoteUpdateSkipReasonText(reason string) string {
	switch strings.ToLower(strings.TrimSpace(reason)) {
	case "offline":
		return tr("Target host is offline.")
	case "unsupported":
		return tr("Target host does not support remote auto-update yet (please update it locally once).")
	case "up_to_date":
		return tr("Target host is already up to date.")
	case "already_updating":
		return tr("Target host is already updating.")
	default:
		return tr("Unable to start remote update on this host.")
	}
}

func formatRemoteUpdateStatusLabel(phase string, progress int) string {
	switch strings.ToLower(strings.TrimSpace(phase)) {
	case protocol.RemoteUpdatePhaseQueued:
		return tr("Queued…")
	case protocol.RemoteUpdatePhaseChecking:
		return tr("Checking…")
	case protocol.RemoteUpdatePhaseDownloading:
		if progress > 0 {
			return fmt.Sprintf("%s %d%%", tr("Updating"), progress)
		}
		return tr("Downloading…")
	case protocol.RemoteUpdatePhaseInstalling:
		return tr("Installing…")
	case protocol.RemoteUpdatePhaseRestarting:
		return tr("Restarting…")
	case protocol.RemoteUpdatePhaseUpToDate:
		return tr("Up to date")
	case protocol.RemoteUpdatePhaseSkipped:
		return tr("Busy (in session)")
	case protocol.RemoteUpdatePhaseFailed:
		return tr("Update failed")
	default:
		return ""
	}
}
