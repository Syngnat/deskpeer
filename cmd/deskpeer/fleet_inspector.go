package main

import (
	"context"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/wol"
)

const (
	fleetMACModeAuto   = 0
	fleetMACModeManual = 1
)

func macMatchesCandidate(mac string, candidates []client.DeviceMACCandidate) bool {
	trimmed := strings.TrimSpace(mac)
	if trimmed == "" {
		return false
	}
	norm, err := wol.NormalizeMAC(trimmed)
	if err == nil {
		trimmed = norm
	}
	for _, c := range candidates {
		if strings.EqualFold(strings.TrimSpace(c.MAC), trimmed) {
			return true
		}
	}
	return false
}

func resolveDefaultMACMode(dev client.Device) int {
	if len(dev.MACCandidates) == 0 {
		return fleetMACModeAuto
	}
	if strings.TrimSpace(dev.MACAddress) == "" || macMatchesCandidate(dev.MACAddress, dev.MACCandidates) {
		return fleetMACModeAuto
	}
	return fleetMACModeManual
}

func (a *app) syncFleetInspectorFields(dev client.Device) {
	policy := dev.AuthPolicy
	if policy == "" {
		policy = "trusted"
	}
	codec := dev.PreferredCodec
	if codec == "" {
		codec = "auto"
	}
	if a.fleetInspectorSyncedID != dev.ID {
		a.fleetInspectorSyncedID = dev.ID
		a.fleetInspectorName = dev.Name
		a.fleetInspectorGroup = dev.GroupName
		a.fleetInspectorMAC = dev.MACAddress
		a.fleetInspectorMACMode = resolveDefaultMACMode(dev)
		if a.fleetInspectorMACMode == fleetMACModeAuto && strings.TrimSpace(a.fleetInspectorMAC) == "" && len(dev.MACCandidates) > 0 {
			a.fleetInspectorMAC = dev.MACCandidates[0].MAC
		}
		a.fleetInspectorPolicy = policy
		a.fleetInspectorCodec = codec
		a.fleetInspectorSyncedName = dev.Name
		a.fleetInspectorSyncedGroup = dev.GroupName
		a.fleetInspectorSyncedMAC = dev.MACAddress
		a.fleetInspectorSyncedPolicy = policy
		a.fleetInspectorSyncedCodec = codec
		a.unattendedPassword = ""
		a.sessionAuthErr = ""
		return
	}
	// Preserve unsaved user edits while syncing newly auto-reported or externally updated fields.
	if a.fleetInspectorName == a.fleetInspectorSyncedName {
		a.fleetInspectorName = dev.Name
	}
	if a.fleetInspectorGroup == a.fleetInspectorSyncedGroup {
		a.fleetInspectorGroup = dev.GroupName
	}
	if a.fleetInspectorMAC == a.fleetInspectorSyncedMAC {
		a.fleetInspectorMAC = dev.MACAddress
		if a.fleetInspectorMACMode == fleetMACModeAuto && strings.TrimSpace(a.fleetInspectorMAC) == "" && len(dev.MACCandidates) > 0 {
			a.fleetInspectorMAC = dev.MACCandidates[0].MAC
		}
	}
	if a.fleetInspectorPolicy == a.fleetInspectorSyncedPolicy {
		a.fleetInspectorPolicy = policy
	}
	if a.fleetInspectorCodec == a.fleetInspectorSyncedCodec {
		a.fleetInspectorCodec = codec
	}
	a.fleetInspectorSyncedName = dev.Name
	a.fleetInspectorSyncedGroup = dev.GroupName
	a.fleetInspectorSyncedMAC = dev.MACAddress
	a.fleetInspectorSyncedPolicy = policy
	a.fleetInspectorSyncedCodec = codec
}

func (a *app) setFleetInspectorMACMode(mode int, dev client.Device) {
	if mode != fleetMACModeManual {
		mode = fleetMACModeAuto
	}
	a.fleetInspectorMACMode = mode
	if mode == fleetMACModeAuto {
		if len(dev.MACCandidates) > 0 {
			if !macMatchesCandidate(a.fleetInspectorMAC, dev.MACCandidates) {
				a.fleetInspectorMAC = dev.MACCandidates[0].MAC
			}
		} else if strings.TrimSpace(a.fleetInspectorMAC) == "" && strings.TrimSpace(dev.MACAddress) != "" {
			a.fleetInspectorMAC = dev.MACAddress
		}
	}
}

func (a *app) fleetInspectorDirty(dev client.Device) bool {
	if strings.TrimSpace(a.fleetInspectorName) != strings.TrimSpace(dev.Name) {
		return true
	}
	if strings.TrimSpace(a.fleetInspectorGroup) != strings.TrimSpace(dev.GroupName) {
		return true
	}
	if !isWoLRelayDevice(dev) {
		if !strings.EqualFold(strings.TrimSpace(a.fleetInspectorMAC), strings.TrimSpace(dev.MACAddress)) {
			return true
		}
		devPolicy := strings.TrimSpace(dev.AuthPolicy)
		if devPolicy == "" {
			devPolicy = "trusted"
		}
		curPolicy := strings.TrimSpace(a.fleetInspectorPolicy)
		if curPolicy == "" {
			curPolicy = "trusted"
		}
		if curPolicy != devPolicy {
			return true
		}
	}
	return false
}

func (a *app) toggleDeviceFavorite(device client.Device) {
	if a.user.ID == "" {
		return
	}
	next := !device.Favorite
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		c := a.apiClient()
		updated, err := c.UpdateDevice(ctx, device.ID, client.DevicePatch{Favorite: &next})
		if err != nil && sessionInvalid(err) {
			if refErr := a.refreshAccessToken(ctx); refErr == nil {
				updated, err = c.UpdateDevice(ctx, device.ID, client.DevicePatch{Favorite: &next})
			}
		}
		a.update(func() {
			if err != nil {
				a.showToast(readableError(err), badgeDanger)
				return
			}
			for i := range a.devices {
				if a.devices[i].ID == updated.ID {
					a.devices[i] = updated
					break
				}
			}
		})
	}()
}

func (a *app) saveDeviceAlias(deviceID string) bool {
	if a.fleetInspectorSaving || a.user.ID == "" {
		return false
	}
	alias := strings.TrimSpace(a.fleetInspectorName)
	if alias == "" {
		a.showToast(tr("Device alias cannot be empty"), badgeDanger)
		return false
	}
	a.fleetInspectorSaving = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		c := a.apiClient()
		patch := client.DevicePatch{Name: &alias}
		updated, err := c.UpdateDevice(ctx, deviceID, patch)
		if err != nil && sessionInvalid(err) {
			if refErr := a.refreshAccessToken(ctx); refErr == nil {
				updated, err = c.UpdateDevice(ctx, deviceID, patch)
			}
		}
		a.update(func() {
			a.fleetInspectorSaving = false
			if err != nil {
				a.showToast(readableError(err), badgeDanger)
				return
			}
			for i := range a.devices {
				if a.devices[i].ID == updated.ID {
					a.devices[i] = updated
					break
				}
			}
			if a.fleetInspectorSyncedID == updated.ID {
				a.fleetInspectorName = updated.Name
				a.fleetInspectorSyncedName = updated.Name
			}
			a.showToast(tr("Device alias saved"), badgeSuccess)
		})
	}()
	return true
}

func (a *app) saveDeviceMetadata(deviceID string) bool {
	if a.fleetInspectorSaving || a.user.ID == "" {
		return false
	}
	name := strings.TrimSpace(a.fleetInspectorName)
	if name == "" {
		a.showToast(tr("Device alias cannot be empty"), badgeDanger)
		return false
	}
	group := strings.TrimSpace(a.fleetInspectorGroup)
	mac := strings.TrimSpace(a.fleetInspectorMAC)
	if mac != "" {
		norm, err := wol.NormalizeMAC(mac)
		if err != nil {
			a.showToast(tr("Enter a valid MAC address (e.g. AA:BB:CC:DD:EE:FF)"), badgeDanger)
			return false
		}
		mac = norm
		a.fleetInspectorMAC = norm
	}
	policy := strings.TrimSpace(a.fleetInspectorPolicy)
	if policy == "" {
		policy = "trusted"
	}
	codec := strings.TrimSpace(a.fleetInspectorCodec)
	a.fleetInspectorSaving = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		c := a.apiClient()
		patch := client.DevicePatch{
			Name:           &name,
			GroupName:      &group,
			MACAddress:     &mac,
			AuthPolicy:     &policy,
			PreferredCodec: &codec,
		}
		updated, err := c.UpdateDevice(ctx, deviceID, patch)
		if err != nil && sessionInvalid(err) {
			if refErr := a.refreshAccessToken(ctx); refErr == nil {
				updated, err = c.UpdateDevice(ctx, deviceID, patch)
			}
		}
		a.update(func() {
			a.fleetInspectorSaving = false
			if err != nil {
				a.showToast(readableError(err), badgeDanger)
				return
			}
			for i := range a.devices {
				if a.devices[i].ID == updated.ID {
					a.devices[i] = updated
					break
				}
			}
			if a.fleetInspectorEditing == updated.ID {
				a.fleetInspectorEditing = ""
			}
			if a.fleetInspectorSyncedID == updated.ID {
				a.fleetInspectorSyncedID = ""
				a.syncFleetInspectorFields(updated)
			}
			a.showToast(tr("Device metadata saved"), badgeSuccess)
		})
	}()
	return true
}

func displayDeviceAuthPolicyLabel(policy string) string {
	switch strings.ToLower(strings.TrimSpace(policy)) {
	case "pin", "unattended":
		return tr("Unattended")
	case "attended":
		return tr("Approval")
	default:
		return tr("Trusted")
	}
}
