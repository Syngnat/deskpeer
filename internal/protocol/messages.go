package protocol

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const Version = 1

const (
	SessionModeAttended   = "attended"
	SessionModeUnattended = "unattended"
	SessionModeTrusted    = "trusted"
)

const (
	AccessScopeOwned    = "owned"
	AccessScopeExternal = "external"

	GrantModeApproval = "approval"
	GrantModeTrusted  = "trusted"
)

const (
	SessionKindDesktop     = "desktop"
	SessionKindAgent       = "agent"
	SessionKindShell       = "shell"
	SessionKindFiles       = "files"
	SessionKindPortForward = "port_forward"
)

const (
	CapabilityAgentCLI     = "agent_cli"
	CapabilityShell        = "shell"
	CapabilityFiles        = "files"
	CapabilityPortForward  = "port_forward"
	CapabilityMultiSession = "multi_session"
	CapabilityVideoPause   = "video_pause"
	CapabilityWoLRelay     = "wol_relay"
	CapabilityRemoteUpdate = "remote_update"
)

func HasCapability(caps []string, want string) bool {
	want = strings.TrimSpace(want)
	if want == "" {
		return false
	}
	for _, c := range caps {
		if strings.EqualFold(strings.TrimSpace(c), want) {
			return true
		}
	}
	return false
}

func NormalizeSessionKind(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case SessionKindAgent:
		return SessionKindAgent
	case SessionKindShell:
		return SessionKindShell
	case SessionKindFiles:
		return SessionKindFiles
	case SessionKindPortForward:
		return SessionKindPortForward
	default:
		return SessionKindDesktop
	}
}

const (
	SessionTransportP2P  = "p2p"
	SessionTransportTURN = "turn"
)

func NormalizeSessionTransport(value string) string {
	if strings.EqualFold(strings.TrimSpace(value), SessionTransportTURN) {
		return SessionTransportTURN
	}
	return SessionTransportP2P
}

// NormalizeTURNHost trims and validates an optional TURN node host hint.
func NormalizeTURNHost(value string) string {
	host := strings.ToLower(strings.TrimSpace(strings.Trim(value, "[]")))
	if host == "" || len(host) > 253 {
		return ""
	}
	for _, r := range host {
		if r <= 0x20 || r == 0x7f || r == '/' || r == '?' || r == '#' || r == '@' {
			return ""
		}
	}
	return host
}

const (
	TypeClientHello       Type = "client.hello"
	TypeAuthResume        Type = "auth.resume"
	TypePresenceUpdate    Type = "presence.update"
	TypePreferencesUpdate Type = "preferences.update"
	TypeSessionRequest    Type = "session.request"
	TypeSessionAccept     Type = "session.accept"
	TypeSessionReject     Type = "session.reject"
	TypeSignalOffer       Type = "signal.offer"
	TypeSignalAnswer      Type = "signal.answer"
	TypeSignalICE         Type = "signal.ice"
	TypeSessionEnd        Type = "session.end"
	TypeWoLRequest        Type = "wol.request"
	TypeWoLResult         Type = "wol.result"
	TypeGrantRequest      Type = "grant.request"
	TypeGrantDecision     Type = "grant.decision"
	TypeGrantResult         Type = "grant.result"
	TypeDeviceUpdateRequest Type = "device.update.request"
	TypeDeviceUpdateStatus  Type = "device.update.status"
	TypePing                Type = "ping"
	TypePong              Type = "pong"
	TypeError             Type = "error"
)

type Type string

var validTypes = map[Type]struct{}{
	TypeClientHello:       {},
	TypeAuthResume:        {},
	TypePresenceUpdate:    {},
	TypePreferencesUpdate: {},
	TypeSessionRequest:    {},
	TypeSessionAccept:     {},
	TypeSessionReject:     {},
	TypeSignalOffer:       {},
	TypeSignalAnswer:      {},
	TypeSignalICE:         {},
	TypeSessionEnd:        {},
	TypeWoLRequest:        {},
	TypeWoLResult:         {},
	TypeGrantRequest:      {},
	TypeGrantDecision:     {},
	TypeGrantResult:         {},
	TypeDeviceUpdateRequest: {},
	TypeDeviceUpdateStatus:  {},
	TypePing:                {},
	TypePong:              {},
	TypeError:             {},
}

func (t Type) Valid() bool {
	_, ok := validTypes[t]
	return ok
}

type Envelope struct {
	V              int             `json:"v"`
	ID             string          `json:"id"`
	Type           Type            `json:"type"`
	TS             int64           `json:"ts"`
	SessionID      string          `json:"session_id,omitempty"`
	DeviceID       string          `json:"device_id,omitempty"`
	TargetDeviceID string          `json:"target_device_id,omitempty"`
	Payload        json.RawMessage `json:"payload,omitempty"`
}

func NewEnvelope(messageType Type, sessionID, deviceID, targetDeviceID string, payload any) (Envelope, error) {
	if !messageType.Valid() {
		return Envelope{}, fmt.Errorf("unknown message type %q", messageType)
	}

	var raw json.RawMessage
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return Envelope{}, fmt.Errorf("marshal payload: %w", err)
		}
		raw = data
	}

	return Envelope{
		V:              Version,
		ID:             NewID(),
		Type:           messageType,
		TS:             time.Now().Unix(),
		SessionID:      sessionID,
		DeviceID:       deviceID,
		TargetDeviceID: targetDeviceID,
		Payload:        raw,
	}, nil
}

func (e Envelope) Validate() error {
	if e.V != Version {
		return fmt.Errorf("unsupported protocol version %d", e.V)
	}
	if e.ID == "" {
		return errors.New("message id is required")
	}
	if len(e.ID) > 128 || len(e.SessionID) > 128 || len(e.DeviceID) > 128 || len(e.TargetDeviceID) > 128 {
		return errors.New("message identifier exceeds maximum length")
	}
	if !e.Type.Valid() {
		return fmt.Errorf("unknown message type %q", e.Type)
	}
	if e.TS <= 0 {
		return errors.New("timestamp is required")
	}
	return nil
}

func (e Envelope) DecodePayload(dst any) error {
	if len(e.Payload) == 0 {
		return errors.New("message has no payload")
	}
	if err := json.Unmarshal(e.Payload, dst); err != nil {
		return fmt.Errorf("decode payload: %w", err)
	}
	return nil
}

type ErrorPayload struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type ClientHelloPayload struct {
	Platform     string   `json:"platform"`
	DeviceName   string   `json:"device_name"`
	AppVersion   string   `json:"app_version,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`
}

type PresencePayload struct {
	DeviceID            string `json:"device_id"`
	Online              bool   `json:"online"`
	AppVersion          string `json:"app_version,omitempty"`
	RemoteUpdateCapable bool   `json:"remote_update_capable,omitempty"`
}

type PreferencesUpdatePayload struct {
	ThemePreset           string `json:"theme_preset"`
	ColorMode             string `json:"color_mode"`
	Language              string `json:"language,omitempty"`
	DefaultCodec          string `json:"default_codec"`
	BitrateCapMbps        int    `json:"bitrate_cap_mbps"`
	DefaultTurn           bool   `json:"default_turn"`
	AutoLockOnDisconnect  bool   `json:"auto_lock_on_disconnect"`
	DefaultAllowClipboard bool   `json:"default_allow_clipboard"`
	DefaultAllowFiles     bool   `json:"default_allow_files"`
	UpdatedAt             string `json:"updated_at,omitempty"`
}

const (
	NATTypeUnknown             = "unknown"
	NATTypeCone                = "cone"
	NATTypeSymmetricSequential = "symmetric-sequential"
	NATTypeSymmetricRandom     = "symmetric-random"
)

// NormalizeNATType validates optional peer-reported NAT classification hints.
func NormalizeNATType(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case NATTypeCone:
		return NATTypeCone
	case NATTypeSymmetricSequential:
		return NATTypeSymmetricSequential
	case NATTypeSymmetricRandom:
		return NATTypeSymmetricRandom
	default:
		return ""
	}
}

// ClampNATPortStep validates peer-reported NAT port allocation strides within [-32, 32].
func ClampNATPortStep(step int) int {
	if step == 0 || step < -32 || step > 32 {
		return 0
	}
	return step
}

type SessionRequestPayload struct {
	Mode                 string                  `json:"mode"`
	SessionKind          string                  `json:"session_kind,omitempty"`
	Unattended           string                  `json:"unattended,omitempty"`
	Capabilities         []string                `json:"capabilities,omitempty"`
	RequestedPermissions *Permissions            `json:"requested_permissions,omitempty"`
	MonitorIndex         *int                    `json:"monitor_index,omitempty"`
	VideoCodecs          []VideoCodec            `json:"video_codecs,omitempty"`
	VideoCodec           VideoCodec              `json:"video_codec,omitempty"`
	VideoCaps            *VideoCodecCapabilities `json:"video_caps,omitempty"`
	Transport            string                  `json:"transport,omitempty"`
	TURNHost             string                  `json:"turn_host,omitempty"`
	NATType              string                  `json:"nat_type,omitempty"`
	NATPortStep          int                     `json:"nat_port_step,omitempty"`
	ControllerName       string                  `json:"controller_name,omitempty"`
	ControllerOS         string                  `json:"controller_os,omitempty"`
	ControllerEmail      string                  `json:"controller_email,omitempty"`
	ControllerUserID     string                  `json:"controller_user_id,omitempty"`
	ControllerPublicKey  string                  `json:"controller_public_key,omitempty"`
	ExternalGrant        bool                    `json:"external_grant,omitempty"`
	InitialCwd           string                  `json:"initial_cwd,omitempty"`
}

// GrantRequestPayload is pushed by the signaling server to an online host when a
// signed-in controller asks to add this host to their long-term device list.
type GrantRequestPayload struct {
	RequestID          string `json:"request_id"`
	ControllerUserID   string `json:"controller_user_id"`
	ControllerEmail    string `json:"controller_email,omitempty"`
	ControllerDeviceID string `json:"controller_device_id,omitempty"`
	ControllerName     string `json:"controller_name,omitempty"`
	ControllerOS       string `json:"controller_os,omitempty"`
	Note               string `json:"note,omitempty"`
	ExpiresAt          int64  `json:"expires_at"`
}

// GrantDecisionPayload is sent by the host Agent back to the server after the
// host user approves or declines an incoming long-term device grant request.
type GrantDecisionPayload struct {
	RequestID string `json:"request_id"`
	Allowed   bool   `json:"allowed"`
	GrantMode string `json:"grant_mode,omitempty"` // "approval" or "trusted"
	Reason    string `json:"reason,omitempty"`
}

// GrantResultPayload is pushed by the server back to the requesting controller
// once the host approves, declines, or times out a grant request.
type GrantResultPayload struct {
	RequestID        string `json:"request_id"`
	TargetDeviceID   string `json:"target_device_id"`
	TargetName       string `json:"target_name,omitempty"`
	TargetDeviceCode string `json:"target_device_code,omitempty"`
	Allowed          bool   `json:"allowed"`
	GrantMode        string `json:"grant_mode,omitempty"`
	GrantID          string `json:"grant_id,omitempty"`
	Reason           string `json:"reason,omitempty"`
}

type SessionAcceptPayload struct {
	Accepted     bool                    `json:"accepted"`
	Reason       string                  `json:"reason,omitempty"`
	Headless     bool                    `json:"headless,omitempty"`
	SessionKind  string                  `json:"session_kind,omitempty"`
	InitialCwd   string                  `json:"initial_cwd,omitempty"`
	VideoCodecs  []VideoCodec            `json:"video_codecs,omitempty"`
	VideoCodec   VideoCodec              `json:"video_codec,omitempty"`
	VideoCaps    *VideoCodecCapabilities `json:"video_caps,omitempty"`
	NATType      string                  `json:"nat_type,omitempty"`
	NATPortStep  int                     `json:"nat_port_step,omitempty"`
	Capabilities []string                `json:"capabilities,omitempty"`
}

type SignalPayload struct {
	Type                 string `json:"type"`
	SDP                  string `json:"sdp"`
	FingerprintSignature string `json:"fingerprint_signature,omitempty"`
}

type ICEPayload struct {
	Candidate     string `json:"candidate"`
	SDPMid        string `json:"sdp_mid,omitempty"`
	SDPMLineIndex uint16 `json:"sdp_mline_index,omitempty"`
}

// SessionEndReasonSignalingDropped is used by the signaling server when it ends a
// session because the peer's WebSocket disappeared for longer than the orphan grace
// window. It is NOT an explicit end: P2P media does not flow through the signaling
// server, so receivers must keep the session while their WebRTC peer connection is
// still connected and let real ICE failure decide.
const SessionEndReasonSignalingDropped = "signaling disconnected"

type SessionEndPayload struct {
	Reason string `json:"reason,omitempty"`
}

type WoLRequestPayload struct {
	RequestID      string `json:"request_id"`
	TargetDeviceID string `json:"target_device_id"`
	TargetName     string `json:"target_name,omitempty"`
	MACAddress     string `json:"mac_address"`
	BroadcastAddr  string `json:"broadcast_addr,omitempty"`
}

type WoLResultPayload struct {
	RequestID      string `json:"request_id"`
	TargetDeviceID string `json:"target_device_id"`
	OK             bool   `json:"ok"`
	Method         string `json:"method,omitempty"`
	Error          string `json:"error,omitempty"`
}

func NewID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("crypto/rand failed: %v", err))
	}
	return hex.EncodeToString(b[:])
}
