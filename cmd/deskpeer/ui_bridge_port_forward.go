package main

import (
	"strings"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/portforward"
)

func (a *app) buildBridgePortForwardState() uibridge.PortForwardState {
	st := uibridge.PortForwardState{
		Open:                  a.pfUI.open,
		Owner:                 a.portForwardModalOwner(),
		DeviceID:              a.pfUI.deviceID,
		DeviceName:            a.pfUI.deviceName,
		DevicePlatform:        a.pfUI.devicePlatform,
		Editing:               a.pfUI.editing,
		EditingID:             a.pfUI.editingID,
		EditingGlobalOverride: a.pfUI.editingGlobalOverride,
		EditingGlobalRuleID:   a.pfUI.editingGlobalRuleID,
		FormName:              a.pfUI.formName,
		FormDirection:         portforward.NormalizeDirection(a.pfUI.formDirection),
		FormLocalHost:         a.pfUI.formLocalHost,
		FormLocalPort:         a.pfUI.formLocalPort,
		FormRemoteHost:        a.pfUI.formRemoteHost,
		FormRemotePort:        a.pfUI.formRemotePort,
		FormLocalExposeLAN:    a.pfUI.formLocalExposeLAN,
		FormRemoteExposeLAN:   a.pfUI.formRemoteExposeLAN,
		FormEnableImmediately: a.pfUI.formEnableImmediately,
		FormErr:               a.pfUI.formErr,
	}
	if !a.pfUI.open && strings.TrimSpace(a.pfUI.deviceID) == "" {
		return st
	}
	if dev, ok := a.selectedDeviceByID(a.pfUI.deviceID); ok {
		st.DeviceName = dev.Name
		st.DevicePlatform = dev.Platform
		st.DeviceOnline = dev.Online
	} else {
		st.DeviceOnline = a.hasLiveSessionForDevice(a.pfUI.deviceID)
	}
	mgr := a.ensurePortForwardManager()
	snap := mgr.snapshotForDevice(a.pfUI.deviceID)
	st.TunnelState = snap.State
	st.TunnelMode = snap.Mode
	st.TransportLabel = snap.TransportLabel
	st.ForceRelay = snap.ForceRelay
	st.ErrorText = snap.ErrorText
	st.HostCapsKnown = snap.HostCapsKnown
	st.HostEnabled = snap.HostCaps.Enabled
	st.HostLoopbackOnly = snap.HostCaps.LoopbackOnly
	st.HostAllowReverse = snap.HostCaps.AllowReverse
	st.HostAllowReverseLAN = snap.HostCaps.AllowReverseLAN
	st.ActiveRuleCount = snap.ActiveRules
	st.ActiveConnCount = snap.ActiveConns
	st.InheritGlobal = mgr.deviceInheritGlobal(a.pfUI.deviceID)
	st.GlobalRuleCount = len(mgr.globalRulesSnapshot())

	effective := mgr.effectiveRulesForDevice(a.pfUI.deviceID)
	items := make([]uibridge.PortForwardRuleItem, 0, len(effective))
	for _, er := range effective {
		r := er.Rule
		rt := snap.RuleStats[r.ID]
		conflictErr := mgr.deviceConflictForRule(a.pfUI.deviceID, r.ID)
		state := rt.State
		errText := rt.Error
		if conflictErr != "" {
			state = portforward.RuleStateError
			errText = conflictErr
		} else if state == "" {
			if r.Enabled && snap.State == pfTunnelConnecting {
				state = portforward.RuleStatePending
			} else {
				state = portforward.RuleStateStopped
			}
		}
		items = append(items, uibridge.PortForwardRuleItem{
			ID:            r.ID,
			Name:          r.Name,
			Direction:     r.Direction,
			LocalHost:     r.LocalHost,
			LocalPort:     r.LocalPort,
			RemoteHost:    r.RemoteHost,
			RemotePort:    r.RemotePort,
			Enabled:       r.Enabled,
			IsGlobal:      er.IsGlobal,
			GlobalRuleID:  er.GlobalRuleID,
			Overridden:    er.Overridden,
			State:         state,
			BoundAddr:     rt.BoundAddr,
			ErrorText:     errText,
			ActiveConns:   rt.ActiveConns,
			TotalConns:    rt.TotalConns,
			BytesSentText: formatPortForwardBytes(rt.BytesSent),
			BytesRecvText: formatPortForwardBytes(rt.BytesRecv),
			AccessAddr:    portForwardAccessAddress(r),
			Copied:        a.pfUI.copiedRuleID != "" && a.pfUI.copiedRuleID == r.ID,
		})
	}
	st.Rules = items
	return st
}

func (a *app) buildBridgePortForwardActions() uibridge.PortForwardActions {
	findRule := func(ruleID string) (portforward.Rule, bool) {
		for _, er := range a.ensurePortForwardManager().effectiveRulesForDevice(a.pfUI.deviceID) {
			if er.Rule.ID == ruleID {
				return er.Rule, true
			}
		}
		return portforward.Rule{}, false
	}
	return uibridge.PortForwardActions{
		OpenForDevice: a.openPortForwardForDeviceID,
		Close:         a.closePortForwardModal,
		Connect: func(forceRelay bool) {
			dev, ok := a.selectedDeviceByID(a.pfUI.deviceID)
			if !ok {
				dev = client.Device{
					ID:       a.pfUI.deviceID,
					Name:     a.pfUI.deviceName,
					Platform: a.pfUI.devicePlatform,
					Online:   true,
				}
			}
			a.ensurePortForwardManager().connectDeviceAsync(dev, forceRelay, forceRelay)
		},
		Disconnect: func() {
			a.ensurePortForwardManager().disconnectDevice(a.pfUI.deviceID)
		},
		SetInheritGlobal:    a.setDeviceInheritGlobalUI,
		ResetGlobalOverride: a.resetGlobalOverrideUI,
		OpenGlobalSettings:  a.openGlobalPortForwardSettings,
		StartNew:            a.startNewPortForwardRule,
		StartEdit: func(ruleID string) {
			if r, ok := findRule(ruleID); ok {
				a.startEditPortForwardRule(r)
			}
		},
		CancelEdit: a.cancelPortForwardEdit,
		SubmitForm: a.submitPortForwardForm,
		ToggleRule: a.togglePortForwardRuleUI,
		DeleteRule: a.deletePortForwardRuleUI,
		CopyAddr: func(ruleID string) {
			if r, ok := findRule(ruleID); ok {
				a.copyPortForwardAddress(r)
			}
		},
		SetName: func(v string) {
			a.pfUI.formName = v
			a.pfUI.formErr = ""
		},
		SetDirection: func(dir string) {
			a.pfUI.formDirection = portforward.NormalizeDirection(dir)
			a.pfUI.formErr = ""
		},
		SetLocalHost: func(v string) {
			a.pfUI.formLocalHost = v
			a.pfUI.formErr = ""
		},
		SetLocalPort: func(v string) {
			a.pfUI.formLocalPort = v
			a.pfUI.formErr = ""
		},
		SetRemoteHost: func(v string) {
			a.pfUI.formRemoteHost = v
			a.pfUI.formErr = ""
		},
		SetRemotePort: func(v string) {
			a.pfUI.formRemotePort = v
			a.pfUI.formErr = ""
		},
		SetLocalExposeLAN: func(v bool) {
			a.pfUI.formLocalExposeLAN = v
			a.pfUI.formErr = ""
		},
		SetRemoteExposeLAN: func(v bool) {
			a.pfUI.formRemoteExposeLAN = v
			a.pfUI.formErr = ""
		},
		SetEnableImmediately: func(v bool) {
			a.pfUI.formEnableImmediately = v
		},
	}
}
