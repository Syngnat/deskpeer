package agentapp

import (
	"context"
	"time"
	"unicode/utf8"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

func waitAgentBackpressure(
	ctx context.Context,
	isOpen func() bool,
	buffered func() uint64,
	done <-chan struct{},
	sessDone <-chan struct{},
	timeout time.Duration,
) bool {
	if isOpen == nil || !isOpen() {
		return false
	}
	if ctx != nil && ctx.Err() != nil {
		return false
	}
	if buffered == nil || buffered() <= agentMaxBufferedBytes {
		return true
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	deadline := time.Now().Add(timeout)
	var cancelCh <-chan struct{}
	if ctx != nil {
		cancelCh = ctx.Done()
	}
	for buffered() > agentMaxBufferedBytes {
		if !isOpen() {
			return false
		}
		if time.Now().After(deadline) {
			return false
		}
		timer := time.NewTimer(10 * time.Millisecond)
		select {
		case <-done:
			timer.Stop()
			return false
		case <-sessDone:
			timer.Stop()
			return false
		case <-cancelCh:
			timer.Stop()
			return false
		case <-timer.C:
		}
	}
	if ctx != nil && ctx.Err() != nil {
		return false
	}
	return isOpen()
}

func (s *liveSession) waitAgentChannelBackpressureCtx(ctx context.Context, dc *webrtc.DataChannel) bool {
	if dc == nil {
		return false
	}
	return waitAgentBackpressure(
		ctx,
		func() bool { return dc.ReadyState() == webrtc.DataChannelStateOpen },
		dc.BufferedAmount,
		s.done,
		s.sessionContext().Done(),
		agentBackpressureTimeout,
	)
}

func (s *liveSession) waitAgentChannelBackpressure(dc *webrtc.DataChannel) bool {
	return s.waitAgentChannelBackpressureCtx(context.Background(), dc)
}

func (s *liveSession) sendAgentMsgCtx(ctx context.Context, msg protocol.AgentMessage) bool {
	if s != nil && s.agentSendTestFn != nil {
		if ctx != nil && ctx.Err() != nil {
			return false
		}
		s.agentSendMu.Lock()
		defer s.agentSendMu.Unlock()
		s.agentSendTestFn(msg)
		return true
	}
	dc := s.agentChannel()
	if dc == nil || dc.ReadyState() != webrtc.DataChannelStateOpen {
		return false
	}
	if ctx != nil && ctx.Err() != nil {
		return false
	}
	frames := splitAgentMessageToFit(msg, agentSafeFrameBytes)
	s.agentSendMu.Lock()
	defer s.agentSendMu.Unlock()
	for _, wire := range frames {
		if !s.waitAgentChannelBackpressureCtx(ctx, dc) {
			return false
		}
		if err := dc.SendText(string(wire)); err != nil {
			return false
		}
	}
	return true
}

func (s *liveSession) sendAgentMsg(msg protocol.AgentMessage) {
	s.sendAgentMsgCtx(context.Background(), msg)
}

func truncateUTF8String(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	const suffix = " ... (truncated)"
	limit := maxBytes - len(suffix)
	if limit <= 0 {
		limit = maxBytes
		for limit > 0 && !utf8.RuneStart(s[limit]) {
			limit--
		}
		return s[:limit]
	}
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit] + suffix
}

func splitAgentMessageToFit(msg protocol.AgentMessage, maxBytes int) [][]byte {
	if wire, err := protocol.MarshalAgentMessage(msg); err == nil && len(wire) <= maxBytes {
		return [][]byte{wire}
	}
	switch msg.Type {
	case protocol.AgentMsgEvent:
		if msg.Event != nil {
			chunkCap := maxBytes / 2
			for chunkCap >= 512 {
				parts := agentcli.SplitStreamEvent(*msg.Event, chunkCap)
				frames := make([][]byte, 0, len(parts))
				allFit := true
				for i := range parts {
					sub := msg
					evCopy := parts[i]
					sub.Event = &evCopy
					wire, err := protocol.MarshalAgentMessage(sub)
					if err != nil || len(wire) > maxBytes {
						allFit = false
						break
					}
					frames = append(frames, wire)
				}
				if allFit {
					return frames
				}
				chunkCap /= 2
			}
		}
	case protocol.AgentMsgDirs:
		trimmed := msg
		for len(trimmed.Dirs) > 0 {
			trimmed.Dirs = trimmed.Dirs[:len(trimmed.Dirs)/2]
			if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
				return [][]byte{wire}
			}
		}
	case protocol.AgentMsgHistory:
		trimmed := msg
		for len(trimmed.Sessions) > 0 {
			trimmed.Sessions = trimmed.Sessions[:len(trimmed.Sessions)/2]
			if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
				return [][]byte{wire}
			}
		}
	case protocol.AgentMsgHistoryMessages:
		trimmed := msg
		// Drop oldest messages from the front first so the most recent turns stay visible.
		for len(trimmed.Messages) > 1 {
			drop := len(trimmed.Messages) / 2
			if drop < 1 {
				drop = 1
			}
			trimmed.Messages = trimmed.Messages[drop:]
			trimmed.HasMore = true
			if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
				return [][]byte{wire}
			}
		}
		if len(trimmed.Messages) == 1 {
			last := trimmed.Messages[0]
			if len(last.Tools) > 0 {
				toolsCopy := append([]protocol.AgentHistoryToolItem(nil), last.Tools...)
				for i := range toolsCopy {
					toolsCopy[i].Output = ""
				}
				last.Tools = toolsCopy
				trimmed.Messages = []protocol.AgentHistoryMessage{last}
				trimmed.HasMore = true
				if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
					return [][]byte{wire}
				}
			}
			last.Thinking = ""
			trimmed.Messages = []protocol.AgentHistoryMessage{last}
			trimmed.HasMore = true
			if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
				return [][]byte{wire}
			}
			for len(last.Tools) > 1 {
				last.Tools = last.Tools[len(last.Tools)/2:]
				trimmed.Messages = []protocol.AgentHistoryMessage{last}
				if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
					return [][]byte{wire}
				}
			}
			last.Tools = nil
			capBytes := maxBytes / 2
			for capBytes >= 128 {
				last.Text = truncateUTF8String(trimmed.Messages[0].Text, capBytes)
				trimmed.Messages = []protocol.AgentHistoryMessage{last}
				trimmed.HasMore = true
				if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
					return [][]byte{wire}
				}
				capBytes /= 2
			}
			trimmed.Messages = nil
			trimmed.HasMore = true
			if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
				return [][]byte{wire}
			}
		}
	case protocol.AgentMsgCatalog:
		if msg.Catalog != nil {
			catCopy := *msg.Catalog
			trimmed := msg
			trimmed.Catalog = &catCopy
			for len(catCopy.RecentSessions) > 0 {
				catCopy.RecentSessions = catCopy.RecentSessions[:len(catCopy.RecentSessions)/2]
				if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
					return [][]byte{wire}
				}
			}
			for len(catCopy.DiscoveredWorkspaces) > 0 {
				catCopy.DiscoveredWorkspaces = catCopy.DiscoveredWorkspaces[:len(catCopy.DiscoveredWorkspaces)/2]
				if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
					return [][]byte{wire}
				}
			}
			for len(catCopy.AllowedRoots) > 0 {
				catCopy.AllowedRoots = catCopy.AllowedRoots[:len(catCopy.AllowedRoots)/2]
				if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
					return [][]byte{wire}
				}
			}
			if len(catCopy.Agents) > 0 {
				enabledAvail := make([]protocol.AgentDescriptor, 0, len(catCopy.Agents))
				others := make([]protocol.AgentDescriptor, 0, len(catCopy.Agents))
				for _, ag := range catCopy.Agents {
					if ag.Available && !ag.Disabled {
						enabledAvail = append(enabledAvail, ag)
					} else {
						others = append(others, ag)
					}
				}
				if len(others) > 0 {
					catCopy.Agents = enabledAvail
					if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
						return [][]byte{wire}
					}
				} else {
					catCopy.Agents = append([]protocol.AgentDescriptor(nil), enabledAvail...)
				}
				for len(catCopy.Agents) > 0 {
					catCopy.Agents = catCopy.Agents[:len(catCopy.Agents)/2]
					if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
						return [][]byte{wire}
					}
				}
			}
		}
	case protocol.AgentMsgError:
		trimmed := msg
		capBytes := maxBytes
		if len(trimmed.Error) < capBytes {
			capBytes = len(trimmed.Error)
		}
		for capBytes >= 32 {
			trimmed.Error = truncateUTF8String(msg.Error, capBytes)
			if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
				return [][]byte{wire}
			}
			capBytes /= 2
		}
		trimmed.Error = ""
		if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
			return [][]byte{wire}
		}
	}
	fallback, err := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:      protocol.AgentMsgError,
		RequestID: msg.RequestID,
		RunID:     msg.RunID,
		AgentID:   msg.AgentID,
		ErrorCode: "frame_too_large",
		Error:     "agent response exceeded frame size limit",
	})
	if err != nil {
		return nil
	}
	return [][]byte{fallback}
}
