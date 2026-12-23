package session

import (
	"encoding/json"
	"errors"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/protocol"
)

type Channels struct {
	Control     *webrtc.DataChannel
	Input       *webrtc.DataChannel
	Pointer     *webrtc.DataChannel
	Clipboard   *webrtc.DataChannel
	Files       *webrtc.DataChannel
	FS          *webrtc.DataChannel
	AudioSystem *webrtc.DataChannel
	AudioMic    *webrtc.DataChannel
	Terminal    *webrtc.DataChannel
	Agent       *webrtc.DataChannel
	PortForward *webrtc.DataChannel
}

// OpenChannels creates the DeskPeer channel set before the offer is made.
// Pointer and audio skip retransmits so media or move jitter never stalls
// reliable input or control messages.
func (p *Peer) OpenChannels() (*Channels, error) {
	noRetransmits := uint16(0)
	defs := []struct {
		label             string
		ordered           bool
		maxRetransmits    *uint16
		maxPacketLifeTime *uint16
		assign            func(*Channels, *webrtc.DataChannel)
	}{
		{protocol.DataChannelControl, true, nil, nil, func(c *Channels, dc *webrtc.DataChannel) { c.Control = dc }},
		{protocol.DataChannelInput, true, nil, nil, func(c *Channels, dc *webrtc.DataChannel) { c.Input = dc }},
		{protocol.DataChannelPointer, false, &noRetransmits, nil, func(c *Channels, dc *webrtc.DataChannel) { c.Pointer = dc }},
		{protocol.DataChannelClipboard, true, nil, nil, func(c *Channels, dc *webrtc.DataChannel) { c.Clipboard = dc }},
		{protocol.DataChannelFiles, true, nil, nil, func(c *Channels, dc *webrtc.DataChannel) { c.Files = dc }},
		{protocol.DataChannelFS, true, nil, nil, func(c *Channels, dc *webrtc.DataChannel) { c.FS = dc }},
		{protocol.DataChannelAudioSystem, false, &noRetransmits, nil, func(c *Channels, dc *webrtc.DataChannel) { c.AudioSystem = dc }},
		{protocol.DataChannelAudioMic, false, &noRetransmits, nil, func(c *Channels, dc *webrtc.DataChannel) { c.AudioMic = dc }},
		{protocol.DataChannelTerminal, true, nil, nil, func(c *Channels, dc *webrtc.DataChannel) { c.Terminal = dc }},
		{protocol.DataChannelAgent, true, nil, nil, func(c *Channels, dc *webrtc.DataChannel) { c.Agent = dc }},
		{protocol.DataChannelPortForward, true, nil, nil, func(c *Channels, dc *webrtc.DataChannel) { c.PortForward = dc }},
	}
	out := &Channels{}
	for _, def := range defs {
		ordered := def.ordered
		init := &webrtc.DataChannelInit{Ordered: &ordered}
		init.MaxRetransmits = def.maxRetransmits
		init.MaxPacketLifeTime = def.maxPacketLifeTime
		dc, err := p.CreateDataChannel(def.label, init)
		if err != nil {
			return nil, err
		}
		def.assign(out, dc)
	}
	return out, nil
}
func SendControl(dc *webrtc.DataChannel, message protocol.ControlMessage) error {
	if dc == nil {
		return errors.New("control channel is not ready")
	}
	payload, err := json.Marshal(message)
	if err != nil {
		return err
	}
	return dc.Send(payload)
}

func DecodeControl(data []byte) (protocol.ControlMessage, error) {
	var message protocol.ControlMessage
	if err := json.Unmarshal(data, &message); err != nil {
		return protocol.ControlMessage{}, err
	}
	if message.Type == "" {
		return protocol.ControlMessage{}, errors.New("control message type is required")
	}
	return message, nil
}
