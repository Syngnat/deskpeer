package main

import (
	"errors"
	"fmt"
	"log"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/portforward"
	"syngnat.top/deskpeer/internal/protocol"
)

const (
	pfTunnelDisconnected = "disconnected"
	pfTunnelConnecting   = "connecting"
	pfTunnelConnected    = "connected"
	pfTunnelError        = "error"

	pfModeNone       = ""
	pfModeReused     = "reused"
	pfModeStandalone = "standalone"
)

type portForwardUIState struct {
	open           bool
	openAtomic     atomic.Bool
	openDeviceID   atomic.Value // string; safe for background goroutines
	modalOwner     string
	deviceID       string
	deviceName     string
	devicePlatform string

	editing               bool
	editingID             string
	editingGlobalOverride bool
	editingGlobalRuleID   string
	formName              string
	formDirection         string // "forward" | "reverse"
	formLocalHost         string
	formLocalPort         string
	formRemoteHost        string
	formRemotePort        string
	formLocalExposeLAN    bool
	formRemoteExposeLAN   bool
	formEnableImmediately bool
	formErr               string

	copiedRuleID string
	copiedSeq    uint64
}

func (a *app) portForwardModalOwner() string {
	if a == nil {
		return ""
	}
	if owner := strings.TrimSpace(a.pfUI.modalOwner); owner != "" {
		return owner
	}
	return "main"
}

func (a *app) sessionPortForwardOwner(cs *controllerSession) string {
	if cs == nil || strings.TrimSpace(cs.id) == "" {
		return "main"
	}
	return "session:" + strings.TrimSpace(cs.id)
}

func (s *portForwardUIState) openDeviceIDString() string {
	if s == nil {
		return ""
	}
	v, _ := s.openDeviceID.Load().(string)
	return v
}

type pfDeviceTunnel struct {
	deviceID        string
	device          client.Device
	state           string
	mode            string
	transportLabel  string
	sessionID       string
	forceRelay      bool
	errText         string
	borrowedSession *controllerSession
	mux             *portforward.Mux
	hostCaps        portforward.HostCapabilities
	hostCapsKnown   bool
	cancelDial      func()
	closeStandalone func()
}

type pfDeviceSnapshot struct {
	DeviceID       string
	State          string
	Mode           string
	TransportLabel string
	ForceRelay     bool
	ErrorText      string
	HostCapsKnown  bool
	HostCaps       portforward.HostCapabilities
	RuleStats      map[string]portforward.RuleRuntime
	ActiveRules    int
	ActiveConns    int
}

type portForwardManager struct {
	app *app

	mu            sync.Mutex
	rulesLoaded   bool
	store         portforward.StoreData
	portConflicts map[string]map[string]string
	claimedPorts  map[string][]pfPortClaim
	tunnels       map[string]*pfDeviceTunnel
	pollRunning   bool
	pollStopCh    chan struct{}
}

func (a *app) ensurePortForwardManager() *portForwardManager {
	if a == nil {
		return nil
	}
	if existing := a.pfMgr.Load(); existing != nil {
		return existing
	}
	a.pfMgrMu.Lock()
	defer a.pfMgrMu.Unlock()
	if existing := a.pfMgr.Load(); existing != nil {
		return existing
	}
	mgr := &portForwardManager{
		app:     a,
		tunnels: make(map[string]*pfDeviceTunnel),
	}
	a.pfMgr.Store(mgr)
	return mgr
}

func (a *app) portForwardManagerIfCreated() *portForwardManager {
	if a == nil {
		return nil
	}
	return a.pfMgr.Load()
}

func (m *portForwardManager) ensureRulesLoadedLocked() {
	if m.rulesLoaded {
		return
	}
	m.rulesLoaded = true
	loaded, err := portforward.LoadStore(portforward.DefaultStorePath())
	if err != nil {
		log.Printf("load port forward rules: %v", err)
		return
	}
	m.store = loaded
}

func (m *portForwardManager) rulesForDevice(deviceID string) []portforward.Rule {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureRulesLoadedLocked()
	return portforward.EffectiveRulesToPlain(portforward.ResolveEffectiveRules(m.store, deviceID))
}

func (m *portForwardManager) allRulesSnapshot() []portforward.Rule {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureRulesLoadedLocked()
	out := make([]portforward.Rule, len(m.store.Rules))
	copy(out, m.store.Rules)
	return out
}

func (m *portForwardManager) totalActiveRuleCount() int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	muxes := make([]*portforward.Mux, 0, len(m.tunnels))
	for _, t := range m.tunnels {
		if t != nil && t.state == pfTunnelConnected && t.mux != nil && !t.mux.Closed() {
			muxes = append(muxes, t.mux)
		}
	}
	m.mu.Unlock()
	total := 0
	for _, mux := range muxes {
		total += mux.ActiveCount()
	}
	return total
}

func (m *portForwardManager) activeRuleCountForDevice(deviceID string) int {
	if m == nil || strings.TrimSpace(deviceID) == "" {
		return 0
	}
	m.mu.Lock()
	t := m.tunnels[deviceID]
	var mux *portforward.Mux
	if t != nil && t.state == pfTunnelConnected && t.mux != nil && !t.mux.Closed() {
		mux = t.mux
	}
	m.mu.Unlock()
	if mux == nil {
		return 0
	}
	return mux.ActiveCount()
}

func (m *portForwardManager) snapshotForDevice(deviceID string) pfDeviceSnapshot {
	snap := pfDeviceSnapshot{
		DeviceID: deviceID,
		State:    pfTunnelDisconnected,
	}
	if m == nil || strings.TrimSpace(deviceID) == "" {
		return snap
	}
	m.mu.Lock()
	t := m.tunnels[deviceID]
	var mux *portforward.Mux
	if t != nil {
		snap.State = t.state
		snap.Mode = t.mode
		snap.TransportLabel = t.transportLabel
		snap.ForceRelay = t.forceRelay
		snap.ErrorText = t.errText
		snap.HostCapsKnown = t.hostCapsKnown
		snap.HostCaps = t.hostCaps
		mux = t.mux
	}
	m.mu.Unlock()
	if mux != nil {
		stats := mux.SnapshotStats()
		snap.RuleStats = stats
		for _, rs := range stats {
			if rs.State == portforward.RuleStateListening || rs.State == portforward.RuleStatePending {
				snap.ActiveRules++
			}
			snap.ActiveConns += rs.ActiveConns
		}
	}
	return snap
}

func (m *portForwardManager) notifyUI() {
	if m == nil || m.app == nil || m.app.quitting.Load() {
		return
	}
	m.app.update(func() {
		m.app.invalidateSessionWindow()
	})
}

func (m *portForwardManager) startMetricsPoller() {
	if m == nil {
		return
	}
	m.mu.Lock()
	if m.pollRunning {
		m.mu.Unlock()
		return
	}
	stopCh := make(chan struct{})
	m.pollStopCh = stopCh
	m.pollRunning = true
	m.mu.Unlock()

	go func() {
		ticker := time.NewTicker(600 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				if m.app == nil || m.app.quitting.Load() {
					return
				}
				if !m.app.pfUI.openAtomic.Load() && !m.app.pfGlobalUI.settingsOpenAtomic.Load() {
					m.stopMetricsPoller()
					return
				}
				m.notifyUI()
			}
		}
	}()
}

func (m *portForwardManager) stopMetricsPoller() {
	if m == nil {
		return
	}
	m.mu.Lock()
	ch := m.pollStopCh
	m.pollStopCh = nil
	m.pollRunning = false
	m.mu.Unlock()
	if ch != nil {
		close(ch)
	}
}

// findReusableSession looks for an already-connected live session to deviceID
// whose port-forward DataChannel is open and permitted.
func (a *app) findReusablePortForwardSession(deviceID string) *controllerSession {
	if a == nil || strings.TrimSpace(deviceID) == "" {
		return nil
	}
	for _, s := range a.sessionsForDevice(deviceID) {
		if s == nil || s.closed.Load() || s.ended.Load() {
			continue
		}
		if s.isAgentMode() || s.isShellMode() || s.isFilesMode() {
			continue
		}
		dc := s.portForwardDataChannel()
		if dc == nil {
			continue
		}
		if dc.ReadyState() != webrtc.DataChannelStateOpen {
			continue
		}
		if !s.permissionSnapshot().PortForward {
			continue
		}
		return s
	}
	return nil
}

func (cs *controllerSession) portForwardDataChannel() *webrtc.DataChannel {
	if cs == nil {
		return nil
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	return cs.channels.PortForward
}

func (cs *controllerSession) bindPortForwardChannel() {
	if cs == nil {
		return
	}
	dc := cs.portForwardDataChannel()
	if dc == nil {
		return
	}
	dc.OnOpen(func() {
		if cs.app == nil || cs.closed.Load() || cs.ended.Load() {
			return
		}
		// If the user opened the Port Forwarding modal for this device while
		// the desktop session was finishing handshake, attach now.
		if cs.app.pfUI.openAtomic.Load() && cs.app.pfUI.openDeviceIDString() == cs.targetID {
			mgr := cs.app.ensurePortForwardManager()
			mgr.onDesktopPortForwardChannelReady(cs)
		}
	})
	dc.OnMessage(func(msg webrtc.DataChannelMessage) {
		if cs.app == nil {
			return
		}
		if mgr := cs.app.portForwardManagerIfCreated(); mgr != nil {
			mgr.routeSessionPortForwardFrame(cs, msg.Data)
		}
	})
	dc.OnClose(func() {
		cs.detachPortForward()
	})
}

func (cs *controllerSession) detachPortForward() {
	if cs == nil || cs.app == nil {
		return
	}
	if mgr := cs.app.portForwardManagerIfCreated(); mgr != nil {
		mgr.onDesktopSessionClosed(cs)
	}
}

func (m *portForwardManager) routeSessionPortForwardFrame(cs *controllerSession, raw []byte) {
	if m == nil || cs == nil {
		return
	}
	m.mu.Lock()
	t := m.tunnels[cs.targetID]
	var mux *portforward.Mux
	if t != nil && t.borrowedSession == cs {
		mux = t.mux
	}
	m.mu.Unlock()
	if mux != nil {
		mux.HandleMessage(raw)
	}
}

func (m *portForwardManager) onDesktopPortForwardChannelReady(cs *controllerSession) {
	if m == nil || cs == nil || cs.app == nil {
		return
	}
	if !cs.permissionSnapshot().PortForward {
		return
	}
	m.mu.Lock()
	t := m.tunnels[cs.targetID]
	shouldAttach := t == nil || t.state == pfTunnelDisconnected || t.state == pfTunnelError
	m.mu.Unlock()
	if !shouldAttach {
		return
	}
	cs.app.update(func() {
		if cs.closed.Load() || cs.ended.Load() {
			return
		}
		if dev, ok := cs.app.selectedDeviceByID(cs.targetID); ok {
			m.attachToDesktopSession(dev, cs)
		}
	})
}

func (m *portForwardManager) attachToDesktopSession(device client.Device, cs *controllerSession) {
	if m == nil || cs == nil {
		return
	}
	dc := cs.portForwardDataChannel()
	if dc == nil {
		return
	}
	transportLbl := "P2P"
	if cs.forceRelay || cs.videoRelayActive.Load() {
		transportLbl = "TURN"
	}
	mux := portforward.NewMux(portforward.MuxOptions{
		Role:      portforward.RoleController,
		Transport: portforward.DataChannelTransport{DC: dc},
		OnCapsChanged: func(caps portforward.HostCapabilities) {
			m.mu.Lock()
			if cur := m.tunnels[device.ID]; cur != nil && cur.borrowedSession == cs {
				cur.hostCaps = caps
				cur.hostCapsKnown = true
			}
			m.mu.Unlock()
			m.notifyUI()
		},
		OnStateChanged: m.notifyUI,
	})

	m.mu.Lock()
	m.ensureRulesLoadedLocked()
	prev := m.tunnels[device.ID]
	t := &pfDeviceTunnel{
		deviceID:        device.ID,
		device:          device,
		state:           pfTunnelConnected,
		mode:            pfModeReused,
		transportLabel:  transportLbl,
		sessionID:       cs.id,
		forceRelay:      cs.forceRelay,
		borrowedSession: cs,
		mux:             mux,
	}
	m.tunnels[device.ID] = t
	devRules := m.prepareSyncRulesLocked(device.ID)
	m.mu.Unlock()

	if prev != nil {
		m.teardownTunnel(prev)
	}
	mux.SyncRules(devRules)
	m.notifyUI()
}

func (m *portForwardManager) onDesktopSessionClosed(cs *controllerSession) {
	if m == nil || cs == nil {
		return
	}
	m.mu.Lock()
	t := m.tunnels[cs.targetID]
	if t == nil || t.borrowedSession != cs {
		m.mu.Unlock()
		return
	}
	device := t.device
	forceRelay := t.forceRelay
	delete(m.tunnels, cs.targetID)
	delete(m.portConflicts, cs.targetID)
	delete(m.claimedPorts, cs.targetID)
	m.ensureRulesLoadedLocked()
	hasEnabled := false
	for _, er := range portforward.ResolveEffectiveRules(m.store, cs.targetID) {
		if er.Rule.Enabled {
			hasEnabled = true
			break
		}
	}
	m.mu.Unlock()

	if t.mux != nil {
		t.mux.Close()
	}
	m.resyncConnectedDevices(cs.targetID)
	if m.app == nil {
		return
	}
	m.app.update(func() {
		if m.app == nil || m.app.quitting.Load() || m.app.user.ID == "" {
			return
		}
		if hasEnabled || (m.app.pfUI.openAtomic.Load() && m.app.pfUI.openDeviceIDString() == cs.targetID) {
			if freshDev, ok := m.app.selectedDeviceByID(cs.targetID); ok && freshDev.Online {
				device = freshDev
			}
			if device.ID != "" && device.Online {
				m.connectDevice(device, forceRelay, true)
				return
			}
		}
		m.app.invalidateSessionWindow()
	})
}

func (m *portForwardManager) connectDeviceAsync(device client.Device, forceRelay bool, skipReuse bool) {
	if m == nil || m.app == nil {
		return
	}
	m.app.update(func() {
		if m.app.quitting.Load() {
			return
		}
		m.connectDevice(device, forceRelay, skipReuse)
	})
}

func (m *portForwardManager) connectDevice(device client.Device, forceRelay bool, skipReuse bool) {
	if m == nil || m.app == nil || m.app.quitting.Load() || strings.TrimSpace(device.ID) == "" {
		return
	}
	if !device.Online {
		m.mu.Lock()
		m.tunnels[device.ID] = &pfDeviceTunnel{
			deviceID: device.ID,
			device:   device,
			state:    pfTunnelError,
			errText:  tr("Device is offline. Bring it online before connecting port forwarding."),
		}
		m.mu.Unlock()
		m.notifyUI()
		return
	}

	// 1. Check if already connected or connecting.
	m.mu.Lock()
	cur := m.tunnels[device.ID]
	if cur != nil && cur.state == pfTunnelConnected && cur.mux != nil && !cur.mux.Closed() {
		m.ensureRulesLoadedLocked()
		devRules := m.prepareSyncRulesLocked(device.ID)
		mux := cur.mux
		m.mu.Unlock()
		mux.SyncRules(devRules)
		m.notifyUI()
		return
	}
	if cur != nil && cur.state == pfTunnelConnecting && cur.forceRelay == forceRelay {
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()

	// 2. Prefer reusing an existing live desktop session (UU Remote pattern).
	if !skipReuse {
		if existing := m.app.findReusablePortForwardSession(device.ID); existing != nil {
			m.attachToDesktopSession(device, existing)
			return
		}
	}

	// 3. Otherwise establish a lightweight headless SessionKindPortForward tunnel.
	m.startStandaloneTunnel(device, forceRelay)
}

func (m *portForwardManager) disconnectDevice(deviceID string) {
	if m == nil || strings.TrimSpace(deviceID) == "" {
		return
	}
	m.mu.Lock()
	t := m.tunnels[deviceID]
	delete(m.tunnels, deviceID)
	delete(m.portConflicts, deviceID)
	delete(m.claimedPorts, deviceID)
	m.mu.Unlock()
	if t != nil {
		m.teardownTunnel(t)
	}
	m.resyncConnectedDevices(deviceID)
	m.notifyUI()
}

func (m *portForwardManager) closeAll() {
	if m == nil {
		return
	}
	m.stopMetricsPoller()
	m.mu.Lock()
	all := make([]*pfDeviceTunnel, 0, len(m.tunnels))
	for id, t := range m.tunnels {
		if t != nil {
			all = append(all, t)
		}
		delete(m.tunnels, id)
	}
	m.portConflicts = nil
	m.claimedPorts = nil
	m.mu.Unlock()
	for _, t := range all {
		m.teardownTunnel(t)
	}
}

func (m *portForwardManager) teardownTunnel(t *pfDeviceTunnel) {
	if m == nil || t == nil {
		return
	}
	m.mu.Lock()
	cancelDial := t.cancelDial
	t.cancelDial = nil
	mux := t.mux
	t.mux = nil
	closeStandalone := t.closeStandalone
	t.closeStandalone = nil
	m.mu.Unlock()
	if cancelDial != nil {
		cancelDial()
	}
	if mux != nil {
		mux.Close()
	}
	if closeStandalone != nil {
		closeStandalone()
	}
}

func (m *portForwardManager) saveRule(device client.Device, rule portforward.Rule) error {
	if m == nil {
		return fmt.Errorf("port forward manager unavailable")
	}
	rule = portforward.NormalizeRule(rule)
	if rule.DeviceID == "" {
		rule.DeviceID = device.ID
	}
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
	deviceEffective := portforward.EffectiveRulesToPlain(portforward.ResolveEffectiveRules(m.store, device.ID))
	if conflict, ok := portforward.DetectLocalPortConflict(deviceEffective, rule); ok {
		m.mu.Unlock()
		return errors.New(trf("Local port %d is already used by rule %q.", rule.LocalPort, conflict.Name))
	}
	if conflict, ok := portforward.DetectLocalPortConflict(m.store.Rules, rule); ok {
		m.mu.Unlock()
		return errors.New(trf("Local port %d is already used by rule %q.", rule.LocalPort, conflict.Name))
	}
	if conflict, ok := portforward.DetectRemotePortConflict(deviceEffective, rule); ok {
		m.mu.Unlock()
		return errors.New(trf("Remote port %d is already used by rule %q on this device.", rule.RemotePort, conflict.Name))
	}

	next := cloneStoreData(m.store)
	updated := false
	for i := range next.Rules {
		if next.Rules[i].ID == rule.ID {
			next.Rules[i] = rule
			updated = true
			break
		}
	}
	if !updated {
		next.Rules = append(next.Rules, rule)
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
	} else if rule.Enabled && device.Online && (t == nil || t.state == pfTunnelDisconnected || t.state == pfTunnelError) {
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

func (m *portForwardManager) toggleRule(device client.Device, ruleID string, enabled bool) error {
	if m == nil {
		return fmt.Errorf("port forward manager unavailable")
	}
	if gid, ok := portforward.ParseGlobalRuntimeRuleID(ruleID); ok {
		m.mu.Lock()
		m.ensureRulesLoadedLocked()
		ov := m.store.DeviceConfigs[device.ID].GlobalOverrides[gid]
		m.mu.Unlock()
		v := enabled
		ov.Enabled = &v
		return m.saveGlobalOverride(device, gid, ov)
	}
	m.mu.Lock()
	m.ensureRulesLoadedLocked()
	var target portforward.Rule
	found := false
	for _, r := range m.store.Rules {
		if r.ID == ruleID && r.DeviceID == device.ID {
			target = r
			found = true
			break
		}
	}
	m.mu.Unlock()
	if !found {
		return fmt.Errorf("rule not found")
	}
	target.Enabled = enabled
	return m.saveRule(device, target)
}

func (m *portForwardManager) deleteRule(deviceID, ruleID string) error {
	if m == nil {
		return nil
	}
	if _, isGlobal := portforward.ParseGlobalRuntimeRuleID(ruleID); isGlobal {
		return nil
	}
	m.mu.Lock()
	m.ensureRulesLoadedLocked()
	next := cloneStoreData(m.store)
	kept := make([]portforward.Rule, 0, len(next.Rules))
	for _, r := range next.Rules {
		if r.ID == ruleID && (deviceID == "" || r.DeviceID == deviceID) {
			continue
		}
		kept = append(kept, r)
	}
	next.Rules = kept
	if err := portforward.SaveStore(portforward.DefaultStorePath(), next); err != nil {
		m.mu.Unlock()
		return err
	}
	m.store = next
	t := m.tunnels[deviceID]
	var mux *portforward.Mux
	var devRules []portforward.Rule
	if t != nil && t.state == pfTunnelConnected && t.mux != nil && !t.mux.Closed() {
		mux = t.mux
		devRules = m.prepareSyncRulesLocked(deviceID)
	}
	m.mu.Unlock()

	if mux != nil {
		mux.SyncRules(devRules)
		m.resyncConnectedDevices(deviceID)
	}
	m.notifyUI()
	return nil
}

// --- App-level UI actions shared by 12T, Minimal, and N4 ---

func (a *app) closeAllPortForwards() {
	if a == nil {
		return
	}
	a.pfUI.open = false
	a.pfUI.openAtomic.Store(false)
	a.pfUI.openDeviceID.Store("")
	a.pfUI.modalOwner = ""
	if mgr := a.portForwardManagerIfCreated(); mgr != nil {
		mgr.closeAll()
	}
}

func (a *app) openPortForwardModal(device client.Device) {
	a.openPortForwardModalWithOwner(device, "main")
}

func (a *app) openPortForwardModalWithOwner(device client.Device, owner string) {
	if a == nil || strings.TrimSpace(device.ID) == "" {
		return
	}
	if a.isLocalDevice(device) {
		a.showToast(tr("Cannot forward ports to this local device"), badgeDanger)
		return
	}
	if !isRemoteControllableDevice(device) || isMobilePlatform(device.Platform) {
		a.showToast(tr("Port forwarding is only supported for desktop and server hosts"), badgeNeutral)
		return
	}
	a.pfUI.open = true
	a.pfUI.openAtomic.Store(true)
	a.pfUI.openDeviceID.Store(device.ID)
	a.pfUI.modalOwner = strings.TrimSpace(owner)
	if a.pfUI.modalOwner == "" {
		a.pfUI.modalOwner = "main"
	}
	a.pfUI.deviceID = device.ID
	a.pfUI.deviceName = device.Name
	a.pfUI.devicePlatform = device.Platform
	a.pfUI.editing = false
	a.pfUI.editingID = ""
	a.pfUI.editingGlobalOverride = false
	a.pfUI.editingGlobalRuleID = ""
	a.pfUI.formErr = ""

	// Sync the presented GPU surface to cs.bitmap and defer hiding Route B's
	// native direct display layer until MyGo paints and DWM composes the
	// fallback frame on a live window (hides synchronously in headless tests
	// where sessionWin is nil).
	if a.session != nil && !a.session.closed.Load() {
		a.session.handleOccludedPresenterBeforeHide()
	}

	mgr := a.ensurePortForwardManager()
	mgr.startMetricsPoller()
	if device.Online {
		forceRelay := envFlag("DESKPEER_FORCE_TURN") || a.transportMode == 1
		mgr.connectDeviceAsync(device, forceRelay, false)
	}
	a.invalidateSessionWindow()
}

func (a *app) openPortForwardForDeviceID(deviceID string) {
	if a == nil {
		return
	}
	dev, ok := a.selectedDeviceByID(deviceID)
	if !ok {
		return
	}
	a.openPortForwardModal(dev)
}

func (a *app) closePortForwardModal() {
	if a == nil {
		return
	}
	a.pfUI.open = false
	a.pfUI.openAtomic.Store(false)
	a.pfUI.openDeviceID.Store("")
	a.pfUI.modalOwner = ""
	a.pfUI.editing = false
	a.pfUI.editingID = ""
	a.pfUI.editingGlobalOverride = false
	a.pfUI.editingGlobalRuleID = ""
	a.pfUI.formErr = ""
	if mgr := a.portForwardManagerIfCreated(); mgr != nil {
		mgr.stopMetricsPoller()
	}
	a.invalidateSessionWindow()
}

func (a *app) closePortForwardModalIfOwnedBySession(sessionID string) {
	if a == nil {
		return
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" || !a.pfUI.open {
		return
	}
	if a.portForwardModalOwner() == "session:"+sessionID {
		a.closePortForwardModal()
	}
}

func (a *app) closePortForwardModalIfSessionOwned() {
	if a == nil || !a.pfUI.open {
		return
	}
	if strings.HasPrefix(a.portForwardModalOwner(), "session:") {
		a.closePortForwardModal()
	}
}

func (a *app) startNewPortForwardRule() {
	a.pfUI.editing = true
	a.pfUI.editingID = ""
	a.pfUI.editingGlobalOverride = false
	a.pfUI.editingGlobalRuleID = ""
	a.pfUI.formName = ""
	a.pfUI.formDirection = portforward.DirectionForward
	a.pfUI.formLocalHost = "127.0.0.1"
	a.pfUI.formLocalPort = ""
	a.pfUI.formRemoteHost = "127.0.0.1"
	a.pfUI.formRemotePort = ""
	a.pfUI.formLocalExposeLAN = false
	a.pfUI.formRemoteExposeLAN = false
	a.pfUI.formEnableImmediately = true
	a.pfUI.formErr = ""
}

func (a *app) startEditPortForwardRule(rule portforward.Rule) {
	r := portforward.NormalizeRule(rule)
	a.pfUI.editing = true
	a.pfUI.editingID = r.ID
	if gid, isGlobal := portforward.ParseGlobalRuntimeRuleID(r.ID); isGlobal {
		a.pfUI.editingGlobalOverride = true
		a.pfUI.editingGlobalRuleID = gid
	} else {
		a.pfUI.editingGlobalOverride = false
		a.pfUI.editingGlobalRuleID = ""
	}
	a.pfUI.formName = r.Name
	a.pfUI.formDirection = r.Direction
	a.pfUI.formLocalHost = r.LocalHost
	a.pfUI.formLocalPort = strconv.Itoa(r.LocalPort)
	a.pfUI.formRemoteHost = r.RemoteHost
	a.pfUI.formRemotePort = strconv.Itoa(r.RemotePort)
	a.pfUI.formLocalExposeLAN = portforward.IsWildcardBind(r.LocalHost)
	a.pfUI.formRemoteExposeLAN = portforward.IsWildcardBind(r.RemoteHost)
	a.pfUI.formEnableImmediately = r.Enabled
	a.pfUI.formErr = ""
}

func (a *app) cancelPortForwardEdit() {
	a.pfUI.editing = false
	a.pfUI.editingID = ""
	a.pfUI.editingGlobalOverride = false
	a.pfUI.editingGlobalRuleID = ""
	a.pfUI.formErr = ""
}

func (a *app) submitPortForwardForm() {
	localPort, err := strconv.Atoi(strings.TrimSpace(a.pfUI.formLocalPort))
	if err != nil || localPort < 1 || localPort > 65535 {
		a.pfUI.formErr = tr("Local port must be a number between 1 and 65535.")
		return
	}
	remotePort, err := strconv.Atoi(strings.TrimSpace(a.pfUI.formRemotePort))
	if err != nil || remotePort < 1 || remotePort > 65535 {
		a.pfUI.formErr = tr("Remote port must be a number between 1 and 65535.")
		return
	}
	dir := portforward.NormalizeDirection(a.pfUI.formDirection)
	localHost := strings.TrimSpace(a.pfUI.formLocalHost)
	remoteHost := strings.TrimSpace(a.pfUI.formRemoteHost)
	if dir == portforward.DirectionForward {
		if a.pfUI.formLocalExposeLAN {
			localHost = "0.0.0.0"
		} else {
			localHost = "127.0.0.1"
		}
		if remoteHost == "" {
			remoteHost = "127.0.0.1"
		}
	} else {
		if a.pfUI.formRemoteExposeLAN {
			remoteHost = "0.0.0.0"
		} else {
			remoteHost = "127.0.0.1"
		}
		if localHost == "" {
			localHost = "127.0.0.1"
		}
	}

	dev, ok := a.selectedDeviceByID(a.pfUI.deviceID)
	if !ok {
		dev = client.Device{
			ID:       a.pfUI.deviceID,
			Name:     a.pfUI.deviceName,
			Platform: a.pfUI.devicePlatform,
		}
	}
	if a.pfUI.editingGlobalOverride && a.pfUI.editingGlobalRuleID != "" {
		en := a.pfUI.formEnableImmediately
		ov := portforward.GlobalRuleOverride{
			Enabled:    &en,
			LocalHost:  localHost,
			LocalPort:  localPort,
			RemoteHost: remoteHost,
			RemotePort: remotePort,
		}
		if err := a.ensurePortForwardManager().saveGlobalOverride(dev, a.pfUI.editingGlobalRuleID, ov); err != nil {
			a.pfUI.formErr = err.Error()
			return
		}
		a.pfUI.editing = false
		a.pfUI.editingID = ""
		a.pfUI.editingGlobalOverride = false
		a.pfUI.editingGlobalRuleID = ""
		a.pfUI.formErr = ""
		a.showToast(tr("Device override saved"), badgeSuccess)
		return
	}
	rule := portforward.Rule{
		ID:         a.pfUI.editingID,
		DeviceID:   a.pfUI.deviceID,
		Name:       strings.TrimSpace(a.pfUI.formName),
		Direction:  dir,
		LocalHost:  localHost,
		LocalPort:  localPort,
		RemoteHost: remoteHost,
		RemotePort: remotePort,
		Enabled:    a.pfUI.formEnableImmediately,
	}
	if err := a.ensurePortForwardManager().saveRule(dev, rule); err != nil {
		a.pfUI.formErr = err.Error()
		return
	}
	a.pfUI.editing = false
	a.pfUI.editingID = ""
	a.pfUI.editingGlobalOverride = false
	a.pfUI.editingGlobalRuleID = ""
	a.pfUI.formErr = ""
	a.showToast(tr("Port forwarding rule saved"), badgeSuccess)
}

func (a *app) togglePortForwardRuleUI(ruleID string, enabled bool) {
	dev, ok := a.selectedDeviceByID(a.pfUI.deviceID)
	if !ok {
		dev = client.Device{ID: a.pfUI.deviceID, Name: a.pfUI.deviceName, Platform: a.pfUI.devicePlatform}
	}
	if err := a.ensurePortForwardManager().toggleRule(dev, ruleID, enabled); err != nil {
		a.showToast(err.Error(), badgeDanger)
	}
}

func (a *app) deletePortForwardRuleUI(ruleID string) {
	if err := a.ensurePortForwardManager().deleteRule(a.pfUI.deviceID, ruleID); err != nil {
		a.showToast(err.Error(), badgeDanger)
		return
	}
	a.showToast(tr("Port forwarding rule removed"), badgeNeutral)
}

func (a *app) copyPortForwardAddress(rule portforward.Rule) {
	addr := portForwardAccessAddress(rule)
	if err := clipboard.New().Write(clipboard.KindText, []byte(addr)); err != nil {
		a.showToast(tr("Copy failed"), badgeDanger)
		return
	}
	a.pfUI.copiedRuleID = rule.ID
	a.pfUI.copiedSeq++
	seq := a.pfUI.copiedSeq
	a.showToast(trf("Copied %s", addr), badgeSuccess)
	time.AfterFunc(2*time.Second, func() {
		a.update(func() {
			if a.pfUI.copiedSeq == seq {
				a.pfUI.copiedRuleID = ""
			}
		})
	})
}

func portForwardAccessAddress(rule portforward.Rule) string {
	r := portforward.NormalizeRule(rule)
	if r.Direction == portforward.DirectionReverse {
		host := r.RemoteHost
		if portforward.IsWildcardBind(host) {
			host = "127.0.0.1"
		}
		return net.JoinHostPort(host, strconv.Itoa(r.RemotePort))
	}
	host := r.LocalHost
	if portforward.IsWildcardBind(host) {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, strconv.Itoa(r.LocalPort))
}

func formatPortForwardBytes(n uint64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
