package main

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/portforward"
	"syngnat.top/deskpeer/internal/protocol"
)

// portForwardGlobalUIState holds the inline add/edit form state for global
// template rules on the Settings -> Port Forwarding page.
type portForwardGlobalUIState struct {
	settingsOpenAtomic    atomic.Bool
	editing               bool
	editingID             string
	formName              string
	formDirection         string
	formLocalHost         string
	formLocalPort         string
	formRemoteHost        string
	formRemotePort        string
	formLocalExposeLAN    bool
	formRemoteExposeLAN   bool
	formEnableImmediately bool
	formErr               string
}

func (m *portForwardManager) effectiveRulesForDevice(deviceID string) []portforward.EffectiveRule {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureRulesLoadedLocked()
	return portforward.ResolveEffectiveRules(m.store, deviceID)
}

func (m *portForwardManager) globalRulesSnapshot() []portforward.Rule {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureRulesLoadedLocked()
	out := make([]portforward.Rule, len(m.store.GlobalRules))
	copy(out, m.store.GlobalRules)
	return out
}

func (m *portForwardManager) deviceInheritGlobal(deviceID string) bool {
	if m == nil || strings.TrimSpace(deviceID) == "" {
		return true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureRulesLoadedLocked()
	return m.store.DeviceConfigs[deviceID].EffectiveInheritGlobal()
}

func (m *portForwardManager) deviceConflictForRule(deviceID, ruleID string) string {
	if m == nil {
		return ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.portConflicts == nil {
		return ""
	}
	return m.portConflicts[deviceID][ruleID]
}

type pfPortClaim struct {
	host       string
	port       int
	deviceName string
}

// prepareSyncRulesLocked resolves effective rules for deviceID, detects both
// intra-device and cross-device active local-port collisions, updates
// m.portConflicts[deviceID] and m.claimedPorts[deviceID], and returns the safe
// rules slice to pass to Mux.
func (m *portForwardManager) prepareSyncRulesLocked(deviceID string) []portforward.Rule {
	effective := portforward.ResolveEffectiveRules(m.store, deviceID)
	if m.portConflicts == nil {
		m.portConflicts = make(map[string]map[string]string)
	}
	if m.claimedPorts == nil {
		m.claimedPorts = make(map[string][]pfPortClaim)
	}
	conflicts := make(map[string]string)

	otherClaims := make([]pfPortClaim, 0)
	for otherID, other := range m.tunnels {
		if otherID == deviceID || other == nil || other.state != pfTunnelConnected || other.mux == nil || other.mux.Closed() {
			continue
		}
		otherClaims = append(otherClaims, m.claimedPorts[otherID]...)
	}

	selfName := deviceID
	if t := m.tunnels[deviceID]; t != nil && strings.TrimSpace(t.device.Name) != "" {
		selfName = strings.TrimSpace(t.device.Name)
	}

	accepted := make([]portforward.Rule, 0, len(effective))
	localAccepted := make([]portforward.Rule, 0, len(effective))
	selfClaims := make([]pfPortClaim, 0, len(effective))
	for _, er := range effective {
		r := er.Rule
		if !r.Enabled {
			accepted = append(accepted, r)
			continue
		}
		if r.Direction == portforward.DirectionForward {
			if existing, ok := portforward.DetectLocalPortConflict(localAccepted, r); ok {
				conflicts[r.ID] = trf("Local port %d is already used by rule %q.", r.LocalPort, existing.Name)
				disabledCopy := r
				disabledCopy.Enabled = false
				accepted = append(accepted, disabledCopy)
				continue
			}
			collidedDevice := ""
			for _, claim := range otherClaims {
				if claim.port != r.LocalPort {
					continue
				}
				if claim.host == r.LocalHost || portforward.IsWildcardBind(claim.host) || portforward.IsWildcardBind(r.LocalHost) {
					collidedDevice = claim.deviceName
					break
				}
			}
			if collidedDevice != "" {
				conflicts[r.ID] = trf("Local port %d is already in use by %q.", r.LocalPort, collidedDevice)
				disabledCopy := r
				disabledCopy.Enabled = false
				accepted = append(accepted, disabledCopy)
				continue
			}
			selfClaims = append(selfClaims, pfPortClaim{
				host:       r.LocalHost,
				port:       r.LocalPort,
				deviceName: selfName,
			})
		} else {
			if existing, ok := portforward.DetectRemotePortConflict(localAccepted, r); ok {
				conflicts[r.ID] = trf("Remote port %d is already used by rule %q on this device.", r.RemotePort, existing.Name)
				disabledCopy := r
				disabledCopy.Enabled = false
				accepted = append(accepted, disabledCopy)
				continue
			}
		}
		localAccepted = append(localAccepted, r)
		accepted = append(accepted, r)
	}

	if len(conflicts) > 0 {
		m.portConflicts[deviceID] = conflicts
	} else {
		delete(m.portConflicts, deviceID)
	}
	if len(selfClaims) > 0 {
		m.claimedPorts[deviceID] = selfClaims
	} else {
		delete(m.claimedPorts, deviceID)
	}
	return accepted
}

func (m *portForwardManager) resyncConnectedDevices(excludeDeviceID string) {
	if m == nil {
		return
	}
	type syncJob struct {
		mux   *portforward.Mux
		rules []portforward.Rule
	}
	m.mu.Lock()
	m.ensureRulesLoadedLocked()
	jobs := make([]syncJob, 0, len(m.tunnels))
	ids := make([]string, 0, len(m.tunnels))
	for id, t := range m.tunnels {
		if id == excludeDeviceID || t == nil || t.state != pfTunnelConnected || t.mux == nil || t.mux.Closed() {
			continue
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		t := m.tunnels[id]
		if t == nil || t.mux == nil || t.mux.Closed() {
			continue
		}
		jobs = append(jobs, syncJob{
			mux:   t.mux,
			rules: m.prepareSyncRulesLocked(id),
		})
	}
	m.mu.Unlock()
	for _, job := range jobs {
		job.mux.SyncRules(job.rules)
	}
}

func (m *portForwardManager) saveGlobalRule(rule portforward.Rule) error {
	if m == nil {
		return fmt.Errorf("port forward manager unavailable")
	}
	rule = portforward.NormalizeRule(rule)
	rule.DeviceID = ""
	if rule.ID == "" {
		rule.ID = protocol.NewID()
	}
	if rule.Name == "" {
		if rule.Direction == portforward.DirectionReverse {
			rule.Name = fmt.Sprintf("R:%d->%d", rule.RemotePort, rule.LocalPort)
		} else {
			rule.Name = fmt.Sprintf("L:%d->%d", rule.LocalPort, rule.RemotePort)
		}
	}
	if err := portforward.ValidateRule(rule); err != nil {
		return err
	}

	m.mu.Lock()
	m.ensureRulesLoadedLocked()
	if conflict, ok := portforward.DetectGlobalTemplateConflict(m.store.GlobalRules, rule); ok {
		m.mu.Unlock()
		if rule.Direction == portforward.DirectionReverse {
			return errors.New(trf("Remote port %d is already used by rule %q.", rule.RemotePort, conflict.Name))
		}
		return errors.New(trf("Local port %d is already used by rule %q.", rule.LocalPort, conflict.Name))
	}
	next := m.store
	nextGlobals := make([]portforward.Rule, len(m.store.GlobalRules))
	copy(nextGlobals, m.store.GlobalRules)
	updated := false
	for i := range nextGlobals {
		if nextGlobals[i].ID == rule.ID {
			nextGlobals[i] = rule
			updated = true
			break
		}
	}
	if !updated {
		nextGlobals = append(nextGlobals, rule)
	}
	next.GlobalRules = nextGlobals
	if err := portforward.SaveStore(portforward.DefaultStorePath(), next); err != nil {
		m.mu.Unlock()
		return err
	}
	m.store = next
	m.mu.Unlock()

	m.resyncConnectedDevices("")
	m.notifyUI()
	return nil
}

func (m *portForwardManager) toggleGlobalRule(globalID string, enabled bool) error {
	if m == nil {
		return fmt.Errorf("port forward manager unavailable")
	}
	m.mu.Lock()
	m.ensureRulesLoadedLocked()
	var target portforward.Rule
	found := false
	for _, g := range m.store.GlobalRules {
		if g.ID == globalID {
			target = g
			found = true
			break
		}
	}
	m.mu.Unlock()
	if !found {
		return fmt.Errorf("global rule not found")
	}
	target.Enabled = enabled
	return m.saveGlobalRule(target)
}

func (m *portForwardManager) deleteGlobalRule(globalID string) error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	m.ensureRulesLoadedLocked()
	next := m.store
	nextGlobals := make([]portforward.Rule, 0, len(m.store.GlobalRules))
	for _, g := range m.store.GlobalRules {
		if g.ID == globalID {
			continue
		}
		nextGlobals = append(nextGlobals, g)
	}
	next.GlobalRules = nextGlobals
	if err := portforward.SaveStore(portforward.DefaultStorePath(), next); err != nil {
		m.mu.Unlock()
		return err
	}
	m.store = next
	m.mu.Unlock()

	m.resyncConnectedDevices("")
	m.notifyUI()
	return nil
}

func (m *portForwardManager) setDeviceInheritGlobal(device client.Device, inherit bool) error {
	if m == nil || strings.TrimSpace(device.ID) == "" {
		return nil
	}
	m.mu.Lock()
	m.ensureRulesLoadedLocked()
	next := cloneStoreData(m.store)
	if next.DeviceConfigs == nil {
		next.DeviceConfigs = make(map[string]portforward.DeviceConfig)
	}
	cfg := next.DeviceConfigs[device.ID]
	v := inherit
	cfg.InheritGlobal = &v
	next.DeviceConfigs[device.ID] = cfg
	if err := portforward.SaveStore(portforward.DefaultStorePath(), next); err != nil {
		m.mu.Unlock()
		return err
	}
	m.store = next
	t := m.tunnels[device.ID]
	var mux *portforward.Mux
	var devRules []portforward.Rule
	needConnect := false
	if t != nil && t.state == pfTunnelConnected && t.mux != nil && !t.mux.Closed() {
		mux = t.mux
		devRules = m.prepareSyncRulesLocked(device.ID)
	} else if inherit && device.Online && (t == nil || t.state == pfTunnelDisconnected || t.state == pfTunnelError) {
		for _, er := range portforward.ResolveEffectiveRules(m.store, device.ID) {
			if er.IsGlobal && er.Rule.Enabled {
				needConnect = true
				break
			}
		}
	}
	m.mu.Unlock()

	if mux != nil {
		mux.SyncRules(devRules)
		m.resyncConnectedDevices(device.ID)
	} else if needConnect {
		forceRelay := m.app != nil && (envFlag("DESKPEER_FORCE_TURN") || m.app.transportMode == 1)
		m.connectDeviceAsync(device, forceRelay, false)
	}
	m.notifyUI()
	return nil
}

func (m *portForwardManager) saveGlobalOverride(device client.Device, globalID string, ov portforward.GlobalRuleOverride) error {
	if m == nil || strings.TrimSpace(device.ID) == "" || strings.TrimSpace(globalID) == "" {
		return fmt.Errorf("invalid global rule override")
	}
	m.mu.Lock()
	m.ensureRulesLoadedLocked()
	var base portforward.Rule
	found := false
	for _, g := range m.store.GlobalRules {
		if g.ID == globalID {
			base = portforward.NormalizeRule(g)
			found = true
			break
		}
	}
	if !found {
		m.mu.Unlock()
		return fmt.Errorf("global rule not found")
	}

	next := cloneStoreData(m.store)
	if next.DeviceConfigs == nil {
		next.DeviceConfigs = make(map[string]portforward.DeviceConfig)
	}
	cfg := next.DeviceConfigs[device.ID]
	if cfg.GlobalOverrides == nil {
		cfg.GlobalOverrides = make(map[string]portforward.GlobalRuleOverride)
	}
	// Strip fields identical to the global base so resetting matches cleanly.
	cleanOv := ov
	if cleanOv.LocalPort == base.LocalPort {
		cleanOv.LocalPort = 0
	}
	if cleanOv.RemotePort == base.RemotePort {
		cleanOv.RemotePort = 0
	}
	if strings.TrimSpace(cleanOv.LocalHost) == base.LocalHost {
		cleanOv.LocalHost = ""
	}
	if strings.TrimSpace(cleanOv.RemoteHost) == base.RemoteHost {
		cleanOv.RemoteHost = ""
	}
	if cleanOv.Enabled != nil && *cleanOv.Enabled == base.Enabled {
		cleanOv.Enabled = nil
	}
	if cleanOv.IsEmpty() {
		delete(cfg.GlobalOverrides, globalID)
	} else {
		cfg.GlobalOverrides[globalID] = cleanOv
	}
	next.DeviceConfigs[device.ID] = cfg

	// Validate the resolved rule and check intra-device port conflict.
	effRules := portforward.ResolveEffectiveRules(next, device.ID)
	runtimeID := portforward.GlobalRuntimeRuleID(globalID)
	var candidate portforward.Rule
	for _, er := range effRules {
		if er.Rule.ID == runtimeID {
			candidate = er.Rule
			break
		}
	}
	if err := portforward.ValidateRule(candidate); err != nil {
		m.mu.Unlock()
		return err
	}
	plain := portforward.EffectiveRulesToPlain(effRules)
	if conflict, ok := portforward.DetectLocalPortConflict(plain, candidate); ok {
		m.mu.Unlock()
		return errors.New(trf("Local port %d is already used by rule %q.", candidate.LocalPort, conflict.Name))
	}
	if conflict, ok := portforward.DetectRemotePortConflict(plain, candidate); ok {
		m.mu.Unlock()
		return errors.New(trf("Remote port %d is already used by rule %q on this device.", candidate.RemotePort, conflict.Name))
	}

	if err := portforward.SaveStore(portforward.DefaultStorePath(), next); err != nil {
		m.mu.Unlock()
		return err
	}
	m.store = next
	t := m.tunnels[device.ID]
	var mux *portforward.Mux
	var devRules []portforward.Rule
	needConnect := false
	if t != nil && t.state == pfTunnelConnected && t.mux != nil && !t.mux.Closed() {
		mux = t.mux
		devRules = m.prepareSyncRulesLocked(device.ID)
	} else if candidate.Enabled && device.Online && (t == nil || t.state == pfTunnelDisconnected || t.state == pfTunnelError) {
		needConnect = true
	}
	m.mu.Unlock()

	if mux != nil {
		mux.SyncRules(devRules)
		m.resyncConnectedDevices(device.ID)
	} else if needConnect {
		forceRelay := m.app != nil && (envFlag("DESKPEER_FORCE_TURN") || m.app.transportMode == 1)
		m.connectDeviceAsync(device, forceRelay, false)
	}
	m.notifyUI()
	return nil
}

func (m *portForwardManager) resetGlobalOverride(device client.Device, globalID string) error {
	return m.saveGlobalOverride(device, globalID, portforward.GlobalRuleOverride{})
}

func cloneStoreData(src portforward.StoreData) portforward.StoreData {
	out := portforward.StoreData{
		Version:     src.Version,
		Rules:       append([]portforward.Rule(nil), src.Rules...),
		GlobalRules: append([]portforward.Rule(nil), src.GlobalRules...),
	}
	if len(src.DeviceConfigs) > 0 {
		out.DeviceConfigs = make(map[string]portforward.DeviceConfig, len(src.DeviceConfigs))
		for devID, cfg := range src.DeviceConfigs {
			cp := portforward.DeviceConfig{}
			if cfg.InheritGlobal != nil {
				v := *cfg.InheritGlobal
				cp.InheritGlobal = &v
			}
			if len(cfg.GlobalOverrides) > 0 {
				cp.GlobalOverrides = make(map[string]portforward.GlobalRuleOverride, len(cfg.GlobalOverrides))
				for gid, ov := range cfg.GlobalOverrides {
					ovCopy := ov
					if ov.Enabled != nil {
						v := *ov.Enabled
						ovCopy.Enabled = &v
					}
					cp.GlobalOverrides[gid] = ovCopy
				}
			}
			out.DeviceConfigs[devID] = cp
		}
	}
	return out
}

func (m *portForwardManager) activeTunnelOverviews() []uibridge.PortForwardTunnelOverview {
	if m == nil {
		return nil
	}
	type tunnelSnap struct {
		deviceID       string
		deviceName     string
		devicePlatform string
		state          string
		mode           string
		transport      string
		mux            *portforward.Mux
		rules          []portforward.EffectiveRule
	}
	m.mu.Lock()
	m.ensureRulesLoadedLocked()
	snaps := make([]tunnelSnap, 0, len(m.tunnels))
	for id, t := range m.tunnels {
		if t == nil || t.state == pfTunnelDisconnected {
			continue
		}
		name := strings.TrimSpace(t.device.Name)
		if name == "" {
			name = id
		}
		snaps = append(snaps, tunnelSnap{
			deviceID:       id,
			deviceName:     name,
			devicePlatform: t.device.Platform,
			state:          t.state,
			mode:           t.mode,
			transport:      t.transportLabel,
			mux:            t.mux,
			rules:          portforward.ResolveEffectiveRules(m.store, id),
		})
	}
	m.mu.Unlock()

	sort.Slice(snaps, func(i, j int) bool {
		return snaps[i].deviceName < snaps[j].deviceName
	})

	out := make([]uibridge.PortForwardTunnelOverview, 0, len(snaps))
	for _, s := range snaps {
		item := uibridge.PortForwardTunnelOverview{
			DeviceID:       s.deviceID,
			DeviceName:     s.deviceName,
			DevicePlatform: s.devicePlatform,
			TunnelState:    s.state,
			TunnelMode:     s.mode,
			TransportLabel: s.transport,
		}
		if item.TransportLabel == "" {
			item.TransportLabel = "P2P"
		}
		var totalSent, totalRecv uint64
		var ports []string
		if s.mux != nil {
			stats := s.mux.SnapshotStats()
			ruleMap := make(map[string]portforward.Rule, len(s.rules))
			for _, er := range s.rules {
				ruleMap[er.Rule.ID] = er.Rule
			}
			for id, rs := range stats {
				totalSent += rs.BytesSent
				totalRecv += rs.BytesRecv
				item.ActiveConns += rs.ActiveConns
				if rs.State == portforward.RuleStateListening || rs.State == portforward.RuleStatePending {
					item.ActiveRules++
					if r, ok := ruleMap[id]; ok {
						if r.Direction == portforward.DirectionReverse {
							ports = append(ports, fmt.Sprintf("R:%d", r.RemotePort))
						} else {
							ports = append(ports, fmt.Sprintf(":%d", r.LocalPort))
						}
					}
				}
			}
		}
		sort.Strings(ports)
		item.OccupiedPorts = strings.Join(ports, ", ")
		item.BytesSentText = formatPortForwardBytes(totalSent)
		item.BytesRecvText = formatPortForwardBytes(totalRecv)
		out = append(out, item)
	}
	return out
}

// --- App-level Global Port Forwarding Settings UI actions ---

func (a *app) openGlobalPortForwardSettings() {
	if a == nil {
		return
	}
	if a.pfUI.open {
		a.closePortForwardModal()
	}
	a.settingsCategory = settingsCatPortForward
	a.selectNav(navSettings)
	a.pfGlobalUI.settingsOpenAtomic.Store(true)
	if mgr := a.portForwardManagerIfCreated(); mgr != nil && len(mgr.activeTunnelOverviews()) > 0 {
		mgr.startMetricsPoller()
	}
}

func (a *app) startNewGlobalPortForwardRule() {
	a.pfGlobalUI.editing = true
	a.pfGlobalUI.editingID = ""
	a.pfGlobalUI.formName = ""
	a.pfGlobalUI.formDirection = portforward.DirectionForward
	a.pfGlobalUI.formLocalHost = "127.0.0.1"
	a.pfGlobalUI.formLocalPort = ""
	a.pfGlobalUI.formRemoteHost = "127.0.0.1"
	a.pfGlobalUI.formRemotePort = ""
	a.pfGlobalUI.formLocalExposeLAN = false
	a.pfGlobalUI.formRemoteExposeLAN = false
	a.pfGlobalUI.formEnableImmediately = true
	a.pfGlobalUI.formErr = ""
}

func (a *app) startEditGlobalPortForwardRule(rule portforward.Rule) {
	r := portforward.NormalizeRule(rule)
	a.pfGlobalUI.editing = true
	a.pfGlobalUI.editingID = r.ID
	a.pfGlobalUI.formName = r.Name
	a.pfGlobalUI.formDirection = r.Direction
	a.pfGlobalUI.formLocalHost = r.LocalHost
	a.pfGlobalUI.formLocalPort = strconv.Itoa(r.LocalPort)
	a.pfGlobalUI.formRemoteHost = r.RemoteHost
	a.pfGlobalUI.formRemotePort = strconv.Itoa(r.RemotePort)
	a.pfGlobalUI.formLocalExposeLAN = portforward.IsWildcardBind(r.LocalHost)
	a.pfGlobalUI.formRemoteExposeLAN = portforward.IsWildcardBind(r.RemoteHost)
	a.pfGlobalUI.formEnableImmediately = r.Enabled
	a.pfGlobalUI.formErr = ""
}

func (a *app) cancelGlobalPortForwardEdit() {
	a.pfGlobalUI.editing = false
	a.pfGlobalUI.editingID = ""
	a.pfGlobalUI.formErr = ""
}

func (a *app) submitGlobalPortForwardForm() {
	localPort, err := strconv.Atoi(strings.TrimSpace(a.pfGlobalUI.formLocalPort))
	if err != nil || localPort < 1 || localPort > 65535 {
		a.pfGlobalUI.formErr = tr("Local port must be a number between 1 and 65535.")
		return
	}
	remotePort, err := strconv.Atoi(strings.TrimSpace(a.pfGlobalUI.formRemotePort))
	if err != nil || remotePort < 1 || remotePort > 65535 {
		a.pfGlobalUI.formErr = tr("Remote port must be a number between 1 and 65535.")
		return
	}
	dir := portforward.NormalizeDirection(a.pfGlobalUI.formDirection)
	localHost := strings.TrimSpace(a.pfGlobalUI.formLocalHost)
	remoteHost := strings.TrimSpace(a.pfGlobalUI.formRemoteHost)
	if dir == portforward.DirectionForward {
		if a.pfGlobalUI.formLocalExposeLAN {
			localHost = "0.0.0.0"
		} else {
			localHost = "127.0.0.1"
		}
		if remoteHost == "" {
			remoteHost = "127.0.0.1"
		}
	} else {
		if a.pfGlobalUI.formRemoteExposeLAN {
			remoteHost = "0.0.0.0"
		} else {
			remoteHost = "127.0.0.1"
		}
		if localHost == "" {
			localHost = "127.0.0.1"
		}
	}
	rule := portforward.Rule{
		ID:         a.pfGlobalUI.editingID,
		Name:       strings.TrimSpace(a.pfGlobalUI.formName),
		Direction:  dir,
		LocalHost:  localHost,
		LocalPort:  localPort,
		RemoteHost: remoteHost,
		RemotePort: remotePort,
		Enabled:    a.pfGlobalUI.formEnableImmediately,
	}
	if err := a.ensurePortForwardManager().saveGlobalRule(rule); err != nil {
		a.pfGlobalUI.formErr = err.Error()
		return
	}
	a.pfGlobalUI.editing = false
	a.pfGlobalUI.editingID = ""
	a.pfGlobalUI.formErr = ""
	a.showToast(tr("Global port forwarding rule saved"), badgeSuccess)
}

func (a *app) toggleGlobalPortForwardRuleUI(globalID string, enabled bool) {
	if err := a.ensurePortForwardManager().toggleGlobalRule(globalID, enabled); err != nil {
		a.showToast(err.Error(), badgeDanger)
	}
}

func (a *app) deleteGlobalPortForwardRuleUI(globalID string) {
	if err := a.ensurePortForwardManager().deleteGlobalRule(globalID); err != nil {
		a.showToast(err.Error(), badgeDanger)
		return
	}
	a.showToast(tr("Global port forwarding rule removed"), badgeNeutral)
}

func (a *app) setDeviceInheritGlobalUI(inherit bool) {
	dev, ok := a.selectedDeviceByID(a.pfUI.deviceID)
	if !ok {
		dev = client.Device{ID: a.pfUI.deviceID, Name: a.pfUI.deviceName, Platform: a.pfUI.devicePlatform}
	}
	if err := a.ensurePortForwardManager().setDeviceInheritGlobal(dev, inherit); err != nil {
		a.showToast(err.Error(), badgeDanger)
	}
}

func (a *app) resetGlobalOverrideUI(globalID string) {
	dev, ok := a.selectedDeviceByID(a.pfUI.deviceID)
	if !ok {
		dev = client.Device{ID: a.pfUI.deviceID, Name: a.pfUI.deviceName, Platform: a.pfUI.devicePlatform}
	}
	if err := a.ensurePortForwardManager().resetGlobalOverride(dev, globalID); err != nil {
		a.showToast(err.Error(), badgeDanger)
		return
	}
	if a.pfUI.editing && a.pfUI.editingGlobalOverride && a.pfUI.editingGlobalRuleID == globalID {
		a.pfUI.editing = false
		a.pfUI.editingGlobalOverride = false
		a.pfUI.editingGlobalRuleID = ""
		a.pfUI.editingID = ""
		a.pfUI.formErr = ""
	}
	a.showToast(tr("Restored global rule defaults for this device"), badgeNeutral)
}

func (a *app) buildBridgePortForwardGlobalSettingsState() uibridge.PortForwardGlobalSettingsState {
	mgr := a.portForwardManagerIfCreated()
	if mgr == nil && normalizeSettingsCategory(a.settingsCategory) == settingsCatPortForward {
		mgr = a.ensurePortForwardManager()
	}
	var globals []portforward.Rule
	var overviews []uibridge.PortForwardTunnelOverview
	if mgr != nil {
		globals = mgr.globalRulesSnapshot()
		overviews = mgr.activeTunnelOverviews()
	}
	items := make([]uibridge.PortForwardRuleItem, 0, len(globals))
	for _, g := range globals {
		items = append(items, uibridge.PortForwardRuleItem{
			ID:           g.ID,
			Name:         g.Name,
			Direction:    g.Direction,
			LocalHost:    g.LocalHost,
			LocalPort:    g.LocalPort,
			RemoteHost:   g.RemoteHost,
			RemotePort:   g.RemotePort,
			Enabled:      g.Enabled,
			IsGlobal:     true,
			GlobalRuleID: g.ID,
			AccessAddr:   portForwardAccessAddress(g),
		})
	}
	totalActive := 0
	for _, ov := range overviews {
		totalActive += ov.ActiveRules
	}
	return uibridge.PortForwardGlobalSettingsState{
		ActiveTunnels:         overviews,
		TotalActiveRules:      totalActive,
		GlobalRules:           items,
		Editing:               a.pfGlobalUI.editing,
		EditingID:             a.pfGlobalUI.editingID,
		FormName:              a.pfGlobalUI.formName,
		FormDirection:         portforward.NormalizeDirection(a.pfGlobalUI.formDirection),
		FormLocalHost:         a.pfGlobalUI.formLocalHost,
		FormLocalPort:         a.pfGlobalUI.formLocalPort,
		FormRemoteHost:        a.pfGlobalUI.formRemoteHost,
		FormRemotePort:        a.pfGlobalUI.formRemotePort,
		FormLocalExposeLAN:    a.pfGlobalUI.formLocalExposeLAN,
		FormRemoteExposeLAN:   a.pfGlobalUI.formRemoteExposeLAN,
		FormEnableImmediately: a.pfGlobalUI.formEnableImmediately,
		FormErr:               a.pfGlobalUI.formErr,
	}
}

func (a *app) buildBridgePortForwardGlobalSettingsActions() uibridge.PortForwardGlobalSettingsActions {
	return uibridge.PortForwardGlobalSettingsActions{
		OpenDevice: a.openPortForwardForDeviceID,
		DisconnectDevice: func(deviceID string) {
			a.ensurePortForwardManager().disconnectDevice(deviceID)
		},
		DisconnectAll: func() {
			if mgr := a.portForwardManagerIfCreated(); mgr != nil {
				mgr.closeAll()
				mgr.notifyUI()
			}
		},
		StartNew: a.startNewGlobalPortForwardRule,
		StartEdit: func(globalID string) {
			for _, g := range a.ensurePortForwardManager().globalRulesSnapshot() {
				if g.ID == globalID {
					a.startEditGlobalPortForwardRule(g)
					return
				}
			}
		},
		CancelEdit: a.cancelGlobalPortForwardEdit,
		SubmitForm: a.submitGlobalPortForwardForm,
		ToggleRule: a.toggleGlobalPortForwardRuleUI,
		DeleteRule: a.deleteGlobalPortForwardRuleUI,
		SetName: func(v string) {
			a.pfGlobalUI.formName = v
			a.pfGlobalUI.formErr = ""
		},
		SetDirection: func(dir string) {
			a.pfGlobalUI.formDirection = portforward.NormalizeDirection(dir)
			a.pfGlobalUI.formErr = ""
		},
		SetLocalHost: func(v string) {
			a.pfGlobalUI.formLocalHost = v
			a.pfGlobalUI.formErr = ""
		},
		SetLocalPort: func(v string) {
			a.pfGlobalUI.formLocalPort = v
			a.pfGlobalUI.formErr = ""
		},
		SetRemoteHost: func(v string) {
			a.pfGlobalUI.formRemoteHost = v
			a.pfGlobalUI.formErr = ""
		},
		SetRemotePort: func(v string) {
			a.pfGlobalUI.formRemotePort = v
			a.pfGlobalUI.formErr = ""
		},
		SetLocalExposeLAN: func(v bool) {
			a.pfGlobalUI.formLocalExposeLAN = v
			a.pfGlobalUI.formErr = ""
		},
		SetRemoteExposeLAN: func(v bool) {
			a.pfGlobalUI.formRemoteExposeLAN = v
			a.pfGlobalUI.formErr = ""
		},
		SetEnableImmediately: func(v bool) {
			a.pfGlobalUI.formEnableImmediately = v
		},
	}
}
