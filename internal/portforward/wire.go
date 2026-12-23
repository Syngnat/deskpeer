package portforward

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	WireVersion byte = 1

	FrameHeaderSize = 10

	// FrameControl carries a JSON ControlMsg (streamID == 0).
	FrameControl byte = 0x01
	// FrameData carries raw TCP stream bytes (len <= MaxDataPayload).
	FrameData byte = 0x02
	// FrameWindow returns flow-control credit (4-byte big-endian uint32).
	FrameWindow byte = 0x03
	// FrameEOF signals graceful half-close (CloseWrite) for streamID.
	FrameEOF byte = 0x04
	// FrameReset immediately tears down streamID with an optional UTF-8 reason.
	FrameReset byte = 0x05

	// MaxDataPayload keeps every SCTP message well below Pion's 64 KiB cap (L-131).
	MaxDataPayload    = 32 << 10
	MaxControlPayload = 48 << 10

	InitialStreamWindow   = 512 << 10
	WindowUpdateThreshold = 64 << 10

	// MaxChannelBufferedAmount paces bulk port-forward traffic so co-resident
	// desktop input/control DataChannels stay responsive.
	MaxChannelBufferedAmount = 1 << 20
)

const (
	DirectionForward = "forward" // Controller listens locally -> Remote host dials target
	DirectionReverse = "reverse" // Remote host listens remotely -> Controller dials local target
)

const (
	CtrlHello       = "hello"
	CtrlOpen        = "open"
	CtrlOpenAck     = "open_ack"
	CtrlListenReq   = "listen_req"
	CtrlListenAck   = "listen_ack"
	CtrlUnlisten    = "unlisten"
	CtrlUnlistenAck = "unlisten_ack"
)

const (
	RuleStateStopped   = "stopped"
	RuleStatePending   = "pending"
	RuleStateListening = "listening"
	RuleStateError     = "error"
)

const (
	ErrCodeDisabled     = "disabled"
	ErrCodeForbidden    = "forbidden"
	ErrCodeLoopbackOnly = "loopback_only"
	ErrCodeInvalidRule  = "invalid_rule"
	ErrCodeBindFailed   = "bind_failed"
	ErrCodeDialFailed   = "dial_failed"
	ErrCodeLimitReached = "limit_reached"
)

var (
	ErrInvalidFrame  = errors.New("invalid port-forward frame")
	ErrFrameTooLarge = errors.New("port-forward frame exceeds maximum size")
)

// Rule defines one persisted bidirectional TCP port forwarding rule bound to a device.
type Rule struct {
	ID         string `json:"id"`
	DeviceID   string `json:"device_id"`
	Name       string `json:"name"`
	Direction  string `json:"direction"`
	LocalHost  string `json:"local_host"`
	LocalPort  int    `json:"local_port"`
	RemoteHost string `json:"remote_host"`
	RemotePort int    `json:"remote_port"`
	Enabled    bool   `json:"enabled"`
}

// HostCapabilities is advertised by the host agent in CtrlHello messages.
type HostCapabilities struct {
	Enabled         bool `json:"enabled"`
	LoopbackOnly    bool `json:"loopback_only"`
	AllowReverse    bool `json:"allow_reverse"`
	AllowReverseLAN bool `json:"allow_reverse_lan"`
	MaxListeners    int  `json:"max_listeners,omitempty"`
	MaxStreams      int  `json:"max_streams,omitempty"`
}

// ControlMsg is the JSON payload carried inside FrameControl frames.
type ControlMsg struct {
	Type       string            `json:"type"`
	RequestID  string            `json:"request_id,omitempty"`
	RuleID     string            `json:"rule_id,omitempty"`
	StreamID   uint32            `json:"stream_id,omitempty"`
	Direction  string            `json:"direction,omitempty"`
	BindHost   string            `json:"bind_host,omitempty"`
	BindPort   int               `json:"bind_port,omitempty"`
	TargetHost string            `json:"target_host,omitempty"`
	TargetPort int               `json:"target_port,omitempty"`
	InitWindow uint32            `json:"init_window,omitempty"`
	OK         bool              `json:"ok,omitempty"`
	BoundAddr  string            `json:"bound_addr,omitempty"`
	ErrorCode  string            `json:"error_code,omitempty"`
	Error      string            `json:"error,omitempty"`
	Caps       *HostCapabilities `json:"caps,omitempty"`
}

// RuleRuntime holds live runtime status and counters for one forwarding rule.
type RuleRuntime struct {
	RuleID      string
	State       string
	BoundAddr   string
	ErrorCode   string
	Error       string
	ActiveConns int
	TotalConns  uint64
	BytesSent   uint64
	BytesRecv   uint64
}

func NormalizeDirection(dir string) string {
	if strings.EqualFold(strings.TrimSpace(dir), DirectionReverse) {
		return DirectionReverse
	}
	return DirectionForward
}

func NormalizeHost(host, fallback string) string {
	h := strings.TrimSpace(host)
	h = strings.TrimPrefix(h, "[")
	h = strings.TrimSuffix(h, "]")
	if h == "" {
		return fallback
	}
	return h
}

func NormalizeRule(r Rule) Rule {
	r.ID = strings.TrimSpace(r.ID)
	r.DeviceID = strings.TrimSpace(r.DeviceID)
	r.Name = strings.TrimSpace(r.Name)
	r.Direction = NormalizeDirection(r.Direction)
	r.LocalHost = NormalizeHost(r.LocalHost, "127.0.0.1")
	r.RemoteHost = NormalizeHost(r.RemoteHost, "127.0.0.1")
	return r
}

func ValidateRule(r Rule) error {
	r = NormalizeRule(r)
	if r.LocalPort < 1 || r.LocalPort > 65535 {
		return fmt.Errorf("local port %d must be between 1 and 65535", r.LocalPort)
	}
	if r.RemotePort < 1 || r.RemotePort > 65535 {
		return fmt.Errorf("remote port %d must be between 1 and 65535", r.RemotePort)
	}
	if strings.ContainsAny(r.LocalHost, " \t\r\n/\\") {
		return fmt.Errorf("invalid local host %q", r.LocalHost)
	}
	if strings.ContainsAny(r.RemoteHost, " \t\r\n/\\") {
		return fmt.Errorf("invalid remote host %q", r.RemoteHost)
	}
	return nil
}

func EncodeFrame(frameType byte, streamID uint32, payload []byte) ([]byte, error) {
	maxLen := MaxDataPayload
	if frameType == FrameControl {
		maxLen = MaxControlPayload
	}
	if len(payload) > maxLen {
		return nil, ErrFrameTooLarge
	}
	buf := make([]byte, FrameHeaderSize+len(payload))
	buf[0] = WireVersion
	buf[1] = frameType
	binary.BigEndian.PutUint32(buf[2:6], streamID)
	binary.BigEndian.PutUint32(buf[6:10], uint32(len(payload)))
	copy(buf[FrameHeaderSize:], payload)
	return buf, nil
}

func DecodeFrame(raw []byte) (frameType byte, streamID uint32, payload []byte, err error) {
	if len(raw) < FrameHeaderSize {
		return 0, 0, nil, ErrInvalidFrame
	}
	if raw[0] != WireVersion {
		return 0, 0, nil, fmt.Errorf("%w: unsupported version %d", ErrInvalidFrame, raw[0])
	}
	frameType = raw[1]
	streamID = binary.BigEndian.Uint32(raw[2:6])
	length := binary.BigEndian.Uint32(raw[6:10])
	if int(length) != len(raw)-FrameHeaderSize {
		return 0, 0, nil, ErrInvalidFrame
	}
	maxLen := MaxDataPayload
	if frameType == FrameControl {
		maxLen = MaxControlPayload
	}
	if int(length) > maxLen {
		return 0, 0, nil, ErrFrameTooLarge
	}
	return frameType, streamID, raw[FrameHeaderSize:], nil
}

func EncodeControlFrame(msg ControlMsg) ([]byte, error) {
	data, err := json.Marshal(msg)
	if err != nil {
		return nil, err
	}
	return EncodeFrame(FrameControl, 0, data)
}

func DecodeControlPayload(payload []byte) (ControlMsg, error) {
	var msg ControlMsg
	if err := json.Unmarshal(payload, &msg); err != nil {
		return ControlMsg{}, err
	}
	if strings.TrimSpace(msg.Type) == "" {
		return ControlMsg{}, errors.New("port-forward control message type is required")
	}
	return msg, nil
}

func EncodeWindowFrame(streamID, delta uint32) ([]byte, error) {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], delta)
	return EncodeFrame(FrameWindow, streamID, b[:])
}

func DecodeWindowPayload(payload []byte) (uint32, error) {
	if len(payload) != 4 {
		return 0, ErrInvalidFrame
	}
	return binary.BigEndian.Uint32(payload), nil
}
