package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/store"
	"syngnat.top/deskpeer/internal/wol"
)

const (
	wolAttemptLimit    = 30
	wolAttemptWindow   = 5 * time.Minute
	maxWoLRelayFanout  = 8
	wolReplyTimeout    = 4500 * time.Millisecond
	wolSendTimeout     = 1500 * time.Millisecond
	maxWoLRelayIDLen   = 128
	maxWoLBroadcastLen = 64
)

type wakeDeviceRequest struct {
	MACAddress    string `json:"mac_address,omitempty"`
	BroadcastAddr string `json:"broadcast_addr,omitempty"`
	RelayDeviceID string `json:"relay_device_id,omitempty"`
}

type wakeRelayResultJSON struct {
	RelayDeviceID   string `json:"relay_device_id"`
	RelayDeviceName string `json:"relay_device_name,omitempty"`
	RelayRole       string `json:"relay_role,omitempty"`
	OK              bool   `json:"ok"`
	Method          string `json:"method,omitempty"`
	Error           string `json:"error,omitempty"`
}

type wakeDeviceResponse struct {
	TargetDeviceID    string                `json:"target_device_id"`
	MACAddress        string                `json:"mac_address"`
	RelaysTried       int                   `json:"relays_tried"`
	RelaysSucceeded   int                   `json:"relays_succeeded"`
	Results           []wakeRelayResultJSON `json:"results"`
	OfflineGateways   []string              `json:"offline_gateways,omitempty"`
	TargetMACWired    *bool                 `json:"target_mac_wired,omitempty"`
	WiredMACAvailable string                `json:"wired_mac_available,omitempty"`
}

func validateWoLBroadcastAddr(raw string) (string, error) {
	return wol.ValidateBroadcastAddr(raw)
}

func inspectTargetMACWired(target store.Device, normMAC string) (*bool, string) {
	if len(target.MACCandidates) == 0 || normMAC == "" {
		return nil, ""
	}
	var matched *bool
	wiredAlt := ""
	for _, cand := range target.MACCandidates {
		if cand.Wired && wiredAlt == "" {
			wiredAlt = strings.TrimSpace(cand.MAC)
		}
		if strings.EqualFold(strings.TrimSpace(cand.MAC), normMAC) {
			w := cand.Wired
			matched = &w
		}
	}
	if matched != nil && *matched {
		return matched, ""
	}
	return matched, wiredAlt
}

func (s *Server) handleWakeDevice(w http.ResponseWriter, r *http.Request) {
	user, _ := userFromContext(r.Context())
	if s.wolLimiter != nil && !s.wolLimiter.Allow("user:"+user.ID) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many wake requests; try again later")
		return
	}

	deviceID := strings.TrimSpace(r.PathValue("id"))
	if deviceID == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "device id is required")
		return
	}

	var req wakeDeviceRequest
	if err := decodeJSON(w, r, &req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	req.RelayDeviceID = strings.TrimSpace(req.RelayDeviceID)
	if len(req.RelayDeviceID) > maxWoLRelayIDLen {
		writeError(w, http.StatusBadRequest, "invalid_request", "relay_device_id exceeds maximum length")
		return
	}
	broadcastAddr, err := validateWoLBroadcastAddr(req.BroadcastAddr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}

	target, err := s.store.GetDevice(r.Context(), deviceID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "device not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "could not load device")
		return
	}
	if target.UserID != user.ID {
		writeError(w, http.StatusNotFound, "not_found", "device not found")
		return
	}

	macInput := strings.TrimSpace(req.MACAddress)
	if macInput == "" {
		macInput = strings.TrimSpace(target.MACAddress)
	}
	if macInput == "" {
		writeError(w, http.StatusBadRequest, "missing_mac_address", "device has no MAC address configured")
		return
	}
	normMAC, err := wol.NormalizeMAC(macInput)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid MAC address format")
		return
	}

	targetMACWired, wiredAlt := inspectTargetMACWired(target, normMAC)
	localExcludeID := strings.TrimSpace(r.Header.Get("X-DeskPeer-Local-Device-ID"))
	if len(localExcludeID) > maxWoLRelayIDLen {
		localExcludeID = ""
	}
	relays, offlineGateways := s.selectWoLRelays(r.Context(), user.ID, target, req.RelayDeviceID, localExcludeID)
	if len(relays) == 0 {
		s.audit(r, user.ID, target.ID, "device.wake", `{"relays_tried":0}`)
		writeJSON(w, http.StatusOK, wakeDeviceResponse{
			TargetDeviceID:    target.ID,
			MACAddress:        normMAC,
			RelaysTried:       0,
			Results:           []wakeRelayResultJSON{},
			OfflineGateways:   offlineGateways,
			TargetMACWired:    targetMACWired,
			WiredMACAvailable: wiredAlt,
		})
		return
	}

	requestID := protocol.NewID()
	expectedIDs := make([]string, 0, len(relays))
	relayNames := make(map[string]string, len(relays))
	relayRoles := make(map[string]string, len(relays))
	for _, rc := range relays {
		expectedIDs = append(expectedIDs, rc.deviceID)
		relayNames[rc.deviceID] = rc.deviceName
		relayRoles[rc.deviceID] = rc.deviceRole
	}

	replyCh, cleanup := s.hub.registerWoLWaiter(requestID, expectedIDs)
	defer cleanup()

	payload := protocol.WoLRequestPayload{
		RequestID:      requestID,
		TargetDeviceID: target.ID,
		TargetName:     target.Name,
		MACAddress:     normMAC,
		BroadcastAddr:  broadcastAddr,
	}

	resultsByID := make(map[string]wakeRelayResultJSON, len(relays))
	var resultsMu sync.Mutex
	dispatched := 0
	var sendWG sync.WaitGroup
	for _, rc := range relays {
		relayClient := rc
		env, envErr := protocol.NewEnvelope(protocol.TypeWoLRequest, "", "", relayClient.deviceID, payload)
		if envErr != nil {
			continue
		}
		dispatched++
		sendWG.Add(1)
		go func() {
			defer sendWG.Done()
			sendCtx, cancel := context.WithTimeout(r.Context(), wolSendTimeout)
			defer cancel()
			if sendErr := relayClient.send(sendCtx, env); sendErr != nil {
				resultsMu.Lock()
				resultsByID[relayClient.deviceID] = wakeRelayResultJSON{
					RelayDeviceID:   relayClient.deviceID,
					RelayDeviceName: relayClient.deviceName,
					RelayRole:       relayClient.deviceRole,
					OK:              false,
					Error:           "failed to deliver wake command",
				}
				resultsMu.Unlock()
			}
		}()
	}
	sendWG.Wait()

	resultsMu.Lock()
	pending := dispatched - len(resultsByID)
	resultsMu.Unlock()

	if pending > 0 {
		timer := time.NewTimer(wolReplyTimeout)
		defer timer.Stop()
		for pending > 0 {
			select {
			case <-r.Context().Done():
				pending = 0
			case <-timer.C:
				pending = 0
			case rep := <-replyCh:
				resultsMu.Lock()
				if _, exists := resultsByID[rep.deviceID]; !exists {
					resultsByID[rep.deviceID] = wakeRelayResultJSON{
						RelayDeviceID:   rep.deviceID,
						RelayDeviceName: relayNames[rep.deviceID],
						RelayRole:       relayRoles[rep.deviceID],
						OK:              rep.payload.OK,
						Method:          strings.TrimSpace(rep.payload.Method),
						Error:           strings.TrimSpace(rep.payload.Error),
					}
					pending--
				}
				resultsMu.Unlock()
			}
		}
	}

	out := make([]wakeRelayResultJSON, 0, len(relays))
	succeeded := 0
	resultsMu.Lock()
	for _, rc := range relays {
		res, ok := resultsByID[rc.deviceID]
		if !ok {
			res = wakeRelayResultJSON{
				RelayDeviceID:   rc.deviceID,
				RelayDeviceName: rc.deviceName,
				RelayRole:       rc.deviceRole,
				OK:              false,
				Error:           "relay response timed out",
			}
		}
		if res.OK {
			succeeded++
		}
		out = append(out, res)
	}
	resultsMu.Unlock()

	s.audit(r, user.ID, target.ID, "device.wake", `{"relays_tried":`+strconv.Itoa(len(out))+`,"relays_succeeded":`+strconv.Itoa(succeeded)+`}`)
	writeJSON(w, http.StatusOK, wakeDeviceResponse{
		TargetDeviceID:    target.ID,
		MACAddress:        normMAC,
		RelaysTried:       len(out),
		RelaysSucceeded:   succeeded,
		Results:           out,
		OfflineGateways:   offlineGateways,
		TargetMACWired:    targetMACWired,
		WiredMACAvailable: wiredAlt,
	})
}

func (s *Server) selectWoLRelays(ctx context.Context, userID string, target store.Device, requestedRelayID, excludeLocalDeviceID string) ([]*client, []string) {
	allOnline := s.hub.onlineWoLRelays(userID, target.ID)
	onlineByID := make(map[string]*client, len(allOnline))
	for _, c := range allOnline {
		onlineByID[c.deviceID] = c
	}

	groupByID := make(map[string]string)
	targetGroup := strings.TrimSpace(target.GroupName)
	var offlineGatewayDevs []store.Device
	var requestedDevice *store.Device
	if s.store != nil {
		if devices, err := s.store.ListDevices(ctx, userID); err == nil {
			for i := range devices {
				d := devices[i]
				groupByID[d.ID] = strings.TrimSpace(d.GroupName)
				if requestedRelayID != "" && d.ID == requestedRelayID {
					dc := d
					requestedDevice = &dc
				}
				if strings.EqualFold(d.Role, store.DeviceRoleWoLRelay) {
					if _, online := onlineByID[d.ID]; !online {
						offlineGatewayDevs = append(offlineGatewayDevs, d)
					}
				}
			}
		}
	}

	sort.Slice(offlineGatewayDevs, func(i, j int) bool {
		if targetGroup != "" {
			gi := strings.EqualFold(strings.TrimSpace(offlineGatewayDevs[i].GroupName), targetGroup)
			gj := strings.EqualFold(strings.TrimSpace(offlineGatewayDevs[j].GroupName), targetGroup)
			if gi != gj {
				return gi
			}
		}
		return offlineGatewayDevs[i].Name < offlineGatewayDevs[j].Name
	})
	var offlineGateways []string
	for _, d := range offlineGatewayDevs {
		name := strings.TrimSpace(d.Name)
		if name == "" {
			name = d.ID
		}
		offlineGateways = append(offlineGateways, name)
	}

	if requestedRelayID != "" {
		if c, ok := onlineByID[requestedRelayID]; ok {
			return []*client{c}, nil
		}
		if requestedDevice != nil {
			name := strings.TrimSpace(requestedDevice.Name)
			if name == "" {
				name = requestedDevice.ID
			}
			return nil, []string{name}
		}
		return nil, offlineGateways
	}

	if len(allOnline) == 0 {
		return nil, offlineGateways
	}

	var dedicated []*client
	var sameGroupPeers []*client
	var otherPeers []*client
	for _, c := range allOnline {
		if excludeLocalDeviceID != "" && c.deviceID == excludeLocalDeviceID {
			continue
		}
		if strings.EqualFold(c.deviceRole, store.DeviceRoleWoLRelay) {
			dedicated = append(dedicated, c)
			continue
		}
		if targetGroup != "" && strings.EqualFold(groupByID[c.deviceID], targetGroup) {
			sameGroupPeers = append(sameGroupPeers, c)
			continue
		}
		otherPeers = append(otherPeers, c)
	}

	sortRelays := func(list []*client) {
		sort.Slice(list, func(i, j int) bool {
			ci, cj := list[i], list[j]
			ri := strings.EqualFold(ci.deviceRole, store.DeviceRoleWoLRelay)
			rj := strings.EqualFold(cj.deviceRole, store.DeviceRoleWoLRelay)
			if ri != rj {
				return ri
			}
			if targetGroup != "" {
				gi := strings.EqualFold(groupByID[ci.deviceID], targetGroup)
				gj := strings.EqualFold(groupByID[cj.deviceID], targetGroup)
				if gi != gj {
					return gi
				}
			}
			return ci.deviceID < cj.deviceID
		})
	}

	// When at least one dedicated wol_relay gateway is online, avoid fanning out
	// to unrelated peer PCs on other networks so a remote peer's local broadcast
	// can never mask a failing or misconfigured dedicated WoL gateway.
	var selected []*client
	if len(dedicated) > 0 {
		sortRelays(dedicated)
		sortRelays(sameGroupPeers)
		selected = append(selected, dedicated...)
		selected = append(selected, sameGroupPeers...)
	} else {
		sortRelays(sameGroupPeers)
		sortRelays(otherPeers)
		selected = append(selected, sameGroupPeers...)
		selected = append(selected, otherPeers...)
	}

	if len(selected) > maxWoLRelayFanout {
		selected = selected[:maxWoLRelayFanout]
	}
	return selected, offlineGateways
}

func (s *Server) handleWoLResult(_ context.Context, c *client, env protocol.Envelope) error {
	if c.deviceID == "" {
		return errors.New("send client.hello first")
	}
	if c.guest != nil || c.share != nil || c.user.ID == "" {
		return errors.New("wol.result requires signed-in device")
	}
	var payload protocol.WoLResultPayload
	if err := env.DecodePayload(&payload); err != nil {
		return err
	}
	s.hub.resolveWoLResult(c.deviceID, payload)
	return nil
}
