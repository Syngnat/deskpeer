package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/buildinfo"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/store"
)

const (
	remoteUpdateAttemptLimit   = 30
	remoteUpdateAttemptWindow  = 5 * time.Minute
	remoteUpdateSendTimeout    = 2500 * time.Millisecond
	maxRemoteUpdateBatch       = 64
	maxRemoteUpdateErrorLength = 240
)

type remoteUpdateDeviceRequest struct {
	TargetVersion string `json:"target_version,omitempty"`
}

type remoteUpdateDeviceResultJSON struct {
	DeviceID       string `json:"device_id"`
	DeviceName     string `json:"device_name,omitempty"`
	CurrentVersion string `json:"current_version,omitempty"`
	Accepted       bool   `json:"accepted"`
	Reason         string `json:"reason,omitempty"`
}

type remoteUpdateAllRequest struct {
	TargetVersion   string   `json:"target_version,omitempty"`
	ExcludeDeviceID string   `json:"exclude_device_id,omitempty"`
	DeviceIDs       []string `json:"device_ids,omitempty"`
}

type remoteUpdateAllResponse struct {
	RequestID  string                         `json:"request_id"`
	Dispatched int                            `json:"dispatched"`
	Skipped    int                            `json:"skipped"`
	Results    []remoteUpdateDeviceResultJSON `json:"results"`
}

func roleSupportsRemoteUpdate(role string) bool {
	return role == store.DeviceRoleTarget || role == store.DeviceRoleWoLRelay
}

func (s *Server) enrichOwnedDeviceRuntime(item *deviceJSON) {
	if item == nil {
		return
	}
	if peer, online := s.hub.get(item.ID); online {
		item.Online = true
		if peer.appVersion != "" {
			item.AppVersion = peer.appVersion
		}
		if roleSupportsRemoteUpdate(peer.deviceRole) &&
			protocol.HasCapability(peer.capabilities, protocol.CapabilityRemoteUpdate) {
			item.RemoteUpdateCapable = true
		}
	}
	if st, ok := s.hub.getUpdateStatus(item.ID); ok {
		cp := st
		item.UpdateStatus = &cp
	}
}

func (s *Server) handleUpdateDeviceRemote(w http.ResponseWriter, r *http.Request) {
	user, _ := userFromContext(r.Context())
	if s.remoteUpdateLimiter != nil && !s.remoteUpdateLimiter.Allow("user:"+user.ID) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many remote update requests; try again later")
		return
	}
	deviceID := strings.TrimSpace(r.PathValue("id"))
	if deviceID == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "device id is required")
		return
	}
	var req remoteUpdateDeviceRequest
	if err := decodeJSON(w, r, &req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	targetVersion := buildinfo.NormalizeVersion(req.TargetVersion)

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
	if !roleSupportsRemoteUpdate(target.Role) {
		writeError(w, http.StatusBadRequest, "invalid_device_role", "only target and wol_relay devices support remote update")
		return
	}

	requestID := protocol.NewID()
	res := s.dispatchRemoteUpdateToDevice(r.Context(), user.ID, target, requestID, targetVersion)
	s.audit(r, user.ID, target.ID, "device.remote_update", `{"accepted":`+strconv.FormatBool(res.Accepted)+`,"reason":"`+res.Reason+`"}`)
	writeJSON(w, http.StatusOK, struct {
		RequestID string `json:"request_id"`
		remoteUpdateDeviceResultJSON
	}{
		RequestID:                    requestID,
		remoteUpdateDeviceResultJSON: res,
	})
}

func (s *Server) handleUpdateAllDevices(w http.ResponseWriter, r *http.Request) {
	user, _ := userFromContext(r.Context())
	if s.remoteUpdateLimiter != nil && !s.remoteUpdateLimiter.Allow("user:"+user.ID) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many remote update requests; try again later")
		return
	}
	var req remoteUpdateAllRequest
	if err := decodeJSON(w, r, &req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	targetVersion := buildinfo.NormalizeVersion(req.TargetVersion)
	excludeID := strings.TrimSpace(req.ExcludeDeviceID)

	devices, err := s.store.ListDevices(r.Context(), user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "could not list devices")
		return
	}

	var allowSet map[string]struct{}
	if len(req.DeviceIDs) > 0 {
		allowSet = make(map[string]struct{}, len(req.DeviceIDs))
		for _, id := range req.DeviceIDs {
			if clean := strings.TrimSpace(id); clean != "" {
				allowSet[clean] = struct{}{}
			}
		}
	}

	candidates := make([]store.Device, 0, len(devices))
	for _, dev := range devices {
		if !roleSupportsRemoteUpdate(dev.Role) {
			continue
		}
		if excludeID != "" && dev.ID == excludeID {
			continue
		}
		if allowSet != nil {
			if _, ok := allowSet[dev.ID]; !ok {
				continue
			}
		} else {
			// Auto-select owned online targets that are outdated (or all capable online targets if targetVersion unset).
			peer, online := s.hub.get(dev.ID)
			if !online {
				continue
			}
			curVer := dev.AppVersion
			if peer.appVersion != "" {
				curVer = peer.appVersion
			}
			if targetVersion != "" && (curVer == "" || !buildinfo.IsOutdated(curVer, targetVersion)) {
				continue
			}
		}
		candidates = append(candidates, dev)
		if len(candidates) >= maxRemoteUpdateBatch {
			break
		}
	}

	requestID := protocol.NewID()
	results := make([]remoteUpdateDeviceResultJSON, len(candidates))
	var wg sync.WaitGroup
	for i, dev := range candidates {
		wg.Add(1)
		go func(idx int, target store.Device) {
			defer wg.Done()
			results[idx] = s.dispatchRemoteUpdateToDevice(r.Context(), user.ID, target, requestID, targetVersion)
		}(i, dev)
	}
	wg.Wait()

	dispatched := 0
	skipped := 0
	for _, res := range results {
		if res.Accepted {
			dispatched++
		} else {
			skipped++
		}
	}
	s.audit(r, user.ID, "", "device.remote_update_all", `{"dispatched":`+strconv.Itoa(dispatched)+`,"skipped":`+strconv.Itoa(skipped)+`}`)
	writeJSON(w, http.StatusOK, remoteUpdateAllResponse{
		RequestID:  requestID,
		Dispatched: dispatched,
		Skipped:    skipped,
		Results:    results,
	})
}

func (s *Server) dispatchRemoteUpdateToDevice(ctx context.Context, userID string, target store.Device, requestID, targetVersion string) remoteUpdateDeviceResultJSON {
	res := remoteUpdateDeviceResultJSON{
		DeviceID:       target.ID,
		DeviceName:     target.Name,
		CurrentVersion: target.AppVersion,
	}
	peer, online := s.hub.get(target.ID)
	if !online || peer.guest != nil || peer.share != nil || peer.user.ID != userID {
		res.Reason = "offline"
		return res
	}
	if peer.appVersion != "" {
		res.CurrentVersion = peer.appVersion
	}
	if !protocol.HasCapability(peer.capabilities, protocol.CapabilityRemoteUpdate) {
		res.Reason = "unsupported"
		return res
	}
	if targetVersion != "" && res.CurrentVersion != "" && buildinfo.CompareVersions(res.CurrentVersion, targetVersion) >= 0 {
		res.Reason = "up_to_date"
		return res
	}
	if cur, ok := s.hub.getUpdateStatus(target.ID); ok && protocol.IsRemoteUpdateInFlight(cur.Phase) {
		res.Reason = "already_updating"
		return res
	}

	env, err := protocol.NewEnvelope(protocol.TypeDeviceUpdateRequest, "", "", target.ID, protocol.DeviceUpdateRequestPayload{
		RequestID:     requestID,
		TargetVersion: targetVersion,
	})
	if err != nil {
		res.Reason = "internal_error"
		return res
	}
	sendCtx, cancel := context.WithTimeout(ctx, remoteUpdateSendTimeout)
	defer cancel()
	if err := peer.send(sendCtx, env); err != nil {
		res.Reason = "delivery_failed"
		return res
	}

	queued := protocol.DeviceUpdateStatusPayload{
		RequestID:      requestID,
		DeviceID:       target.ID,
		Phase:          protocol.RemoteUpdatePhaseQueued,
		CurrentVersion: res.CurrentVersion,
		TargetVersion:  targetVersion,
		UpdatedAt:      time.Now().UTC().Unix(),
	}
	s.hub.setUpdateStatus(target.ID, queued)
	s.broadcastDeviceUpdateStatus(userID, queued)
	res.Accepted = true
	return res
}

func (s *Server) handleDeviceUpdateStatus(_ context.Context, c *client, env protocol.Envelope) error {
	if c.deviceID == "" {
		return errors.New("send client.hello first")
	}
	if c.guest != nil || c.share != nil || c.user.ID == "" {
		return errors.New("device.update.status requires signed-in device")
	}
	var payload protocol.DeviceUpdateStatusPayload
	if err := env.DecodePayload(&payload); err != nil {
		return err
	}
	phase := strings.ToLower(strings.TrimSpace(payload.Phase))
	if !protocol.IsValidRemoteUpdatePhase(phase) {
		return errors.New("invalid remote update phase")
	}
	progress := payload.Progress
	if progress < 0 {
		progress = 0
	} else if progress > 100 {
		progress = 100
	}
	errMsg := strings.TrimSpace(payload.Error)
	if len(errMsg) > maxRemoteUpdateErrorLength {
		errMsg = errMsg[:maxRemoteUpdateErrorLength]
	}
	curVer := buildinfo.NormalizeVersion(payload.CurrentVersion)
	if curVer == "" {
		curVer = c.appVersion
	}
	targetVer := buildinfo.NormalizeVersion(payload.TargetVersion)
	clean := protocol.DeviceUpdateStatusPayload{
		RequestID:      strings.TrimSpace(payload.RequestID),
		DeviceID:       c.deviceID,
		Phase:          phase,
		CurrentVersion: curVer,
		TargetVersion:  targetVer,
		Progress:       progress,
		Error:          errMsg,
		UpdatedAt:      time.Now().UTC().Unix(),
	}
	s.hub.setUpdateStatus(c.deviceID, clean)
	s.broadcastDeviceUpdateStatus(c.user.ID, clean)
	return nil
}

func (s *Server) broadcastDeviceUpdateStatus(userID string, status protocol.DeviceUpdateStatusPayload) {
	if userID == "" || status.DeviceID == "" {
		return
	}
	env, err := protocol.NewEnvelope(protocol.TypeDeviceUpdateStatus, "", status.DeviceID, "", status)
	if err != nil {
		return
	}
	peers := s.hub.userClients(userID)
	if len(peers) == 0 {
		return
	}
	s.fanoutUserEnvelope(peers, env)
}
