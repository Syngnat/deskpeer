package protocol

import "strings"

const (
	RemoteUpdatePhaseQueued      = "queued"
	RemoteUpdatePhaseChecking    = "checking"
	RemoteUpdatePhaseDownloading = "downloading"
	RemoteUpdatePhaseInstalling  = "installing"
	RemoteUpdatePhaseRestarting  = "restarting"
	RemoteUpdatePhaseUpToDate    = "up_to_date"
	RemoteUpdatePhaseFailed      = "failed"
	RemoteUpdatePhaseSkipped     = "skipped"
)

// IsValidRemoteUpdatePhase reports whether phase is a known remote-update lifecycle value.
func IsValidRemoteUpdatePhase(phase string) bool {
	switch strings.ToLower(strings.TrimSpace(phase)) {
	case RemoteUpdatePhaseQueued,
		RemoteUpdatePhaseChecking,
		RemoteUpdatePhaseDownloading,
		RemoteUpdatePhaseInstalling,
		RemoteUpdatePhaseRestarting,
		RemoteUpdatePhaseUpToDate,
		RemoteUpdatePhaseFailed,
		RemoteUpdatePhaseSkipped:
		return true
	default:
		return false
	}
}

// IsRemoteUpdateInFlight reports whether phase represents an active remote update.
func IsRemoteUpdateInFlight(phase string) bool {
	switch strings.ToLower(strings.TrimSpace(phase)) {
	case RemoteUpdatePhaseQueued,
		RemoteUpdatePhaseChecking,
		RemoteUpdatePhaseDownloading,
		RemoteUpdatePhaseInstalling,
		RemoteUpdatePhaseRestarting:
		return true
	default:
		return false
	}
}

// DeviceUpdateRequestPayload is pushed ONLY by the signaling server to an online
// target host when the account owner triggers a remote update. It intentionally
// carries NO download URL: the host always checks and verifies the official
// Ed25519-signed update manifest on its own.
type DeviceUpdateRequestPayload struct {
	RequestID     string `json:"request_id"`
	TargetVersion string `json:"target_version,omitempty"`
}

// DeviceUpdateStatusPayload is reported by the target host back to the signaling
// server and broadcast to the owner's connected controllers so the device list
// can render live progress before/after restart.
type DeviceUpdateStatusPayload struct {
	RequestID      string `json:"request_id,omitempty"`
	DeviceID       string `json:"device_id"`
	Phase          string `json:"phase"`
	CurrentVersion string `json:"current_version,omitempty"`
	TargetVersion  string `json:"target_version,omitempty"`
	Progress       int    `json:"progress,omitempty"`
	Error          string `json:"error,omitempty"`
	UpdatedAt      int64  `json:"updated_at,omitempty"`
}
