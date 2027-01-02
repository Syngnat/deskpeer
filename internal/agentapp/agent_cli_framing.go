package agentapp

import (
	"context"
	"strings"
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

func isTerminalAgentControlFrame(msg protocol.AgentMessage) bool {
	switch msg.Type {
	case protocol.AgentMsgError, protocol.AgentMsgPtyExit:
		return true
	case protocol.AgentMsgEvent:
		return msg.Event != nil && (msg.Event.Kind == protocol.AgentEventTurnDone || msg.Event.Kind == protocol.AgentEventError)
	default:
		return false
	}
}

func (s *liveSession) waitAgentChannelBackpressureWithTimeout(ctx context.Context, dc *webrtc.DataChannel, timeout time.Duration) bool {
	if dc == nil {
		return false
	}
	return waitAgentBackpressure(
		ctx,
		func() bool { return dc.ReadyState() == webrtc.DataChannelStateOpen },
		dc.BufferedAmount,
		s.done,
		s.sessionContext().Done(),
		timeout,
	)
}

func (s *liveSession) waitAgentChannelBackpressureCtx(ctx context.Context, dc *webrtc.DataChannel) bool {
	return s.waitAgentChannelBackpressureWithTimeout(ctx, dc, agentBackpressureTimeout)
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
	bpTimeout := agentBackpressureTimeout
	if isTerminalAgentControlFrame(msg) && agentControlBackpressureTimeout > bpTimeout {
		bpTimeout = agentControlBackpressureTimeout
	}
	frames := splitAgentMessageToFit(msg, agentSafeFrameBytes)
	s.agentSendMu.Lock()
	defer s.agentSendMu.Unlock()
	for _, wire := range frames {
		if !s.waitAgentChannelBackpressureWithTimeout(ctx, dc, bpTimeout) {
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
				last.Tools = append([]protocol.AgentHistoryToolItem(nil), last.Tools...)
			}
			agentcli.NormalizeHistoryMessageBlocks(&last, -1, -1)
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
			agentcli.StripHistoryMessageThinkingBlocks(&last)
			trimmed.Messages = []protocol.AgentHistoryMessage{last}
			trimmed.HasMore = true
			if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
				return [][]byte{wire}
			}
			for len(last.Tools) > 1 {
				last.Tools = last.Tools[len(last.Tools)/2:]
				agentcli.SyncHistoryMessageToolBlocks(&last)
				trimmed.Messages = []protocol.AgentHistoryMessage{last}
				if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
					return [][]byte{wire}
				}
			}
			last.Tools = nil
			agentcli.SyncHistoryMessageToolBlocks(&last)
			origText := last.Text
			origBlocks := append([]protocol.AgentHistoryBlock(nil), last.Blocks...)
			blockTextBytes := 0
			for _, blk := range origBlocks {
				if blk.Kind == "text" {
					blockTextBytes += len(blk.Text)
				}
			}
			capBytes := maxBytes / 3
			maxSrcText := max(len(origText), blockTextBytes)
			if maxSrcText < capBytes {
				capBytes = maxSrcText
			}
			for capBytes >= 16 {
				last.Text = truncateUTF8String(origText, capBytes)
				last.Blocks = append([]protocol.AgentHistoryBlock(nil), origBlocks...)
				agentcli.CapHistoryMessageBlockText(&last, capBytes)
				trimmed.Messages = []protocol.AgentHistoryMessage{last}
				trimmed.HasMore = true
				if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
					return [][]byte{wire}
				}
				capBytes /= 2
			}
			last.Text = ""
			last.Blocks = nil
			trimmed.Messages = []protocol.AgentHistoryMessage{last}
			trimmed.HasMore = true
			if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
				return [][]byte{wire}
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
			if len(catCopy.ActiveTasks) > 0 {
				catCopy.ActiveTasks = compactTaskSummariesForFrame(catCopy.ActiveTasks)
				if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
					return [][]byte{wire}
				}
				for len(catCopy.ActiveTasks) > 0 {
					catCopy.ActiveTasks = catCopy.ActiveTasks[:len(catCopy.ActiveTasks)/2]
					if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
						return [][]byte{wire}
					}
				}
			}
			if len(catCopy.ActiveCrews) > 0 {
				for level := 1; level <= 4; level++ {
					catCopy.ActiveCrews = compactCrewSummariesForFrame(catCopy.ActiveCrews, level)
					if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
						return [][]byte{wire}
					}
				}
				for len(catCopy.ActiveCrews) > 0 {
					catCopy.ActiveCrews = catCopy.ActiveCrews[:len(catCopy.ActiveCrews)/2]
					if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
						return [][]byte{wire}
					}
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
	case protocol.AgentMsgTaskListResult:
		trimmed := msg
		if len(trimmed.Tasks) > 0 {
			trimmed.Tasks = compactTaskSummariesForFrame(trimmed.Tasks)
			if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
				return [][]byte{wire}
			}
			for len(trimmed.Tasks) > 0 {
				trimmed.Tasks = trimmed.Tasks[:len(trimmed.Tasks)/2]
				if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
					return [][]byte{wire}
				}
			}
		}
	case protocol.AgentMsgGitStatusResult, protocol.AgentMsgGitActionResult:
		if msg.GitStatus != nil {
			if wire, ok := fitGitStatusMessageToFrame(msg, maxBytes); ok {
				return [][]byte{wire}
			}
		}
	case protocol.AgentMsgFilePreview:
		if msg.FilePreview != nil {
			if wire, ok := fitFilePreviewMessageToFrame(msg, maxBytes); ok {
				return [][]byte{wire}
			}
		}
	case protocol.AgentMsgGitDiffResult:
		if msg.GitDiff != nil {
			if wire, ok := fitGitDiffMessageToFrame(msg, maxBytes); ok {
				return [][]byte{wire}
			}
		}
	case protocol.AgentMsgCrewSnapshot:
		if msg.Crew != nil {
			if wire, ok := fitCrewSnapshotMessageToFrame(msg, maxBytes); ok {
				return [][]byte{wire}
			}
		}
	case protocol.AgentMsgCrewListResult:
		if wire, ok := fitCrewListMessageToFrame(msg, maxBytes); ok {
			return [][]byte{wire}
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

func compactTaskSummariesForFrame(tasks []protocol.AgentTaskSummary) []protocol.AgentTaskSummary {
	out := make([]protocol.AgentTaskSummary, len(tasks))
	for i, t := range tasks {
		cp := t
		cp.Title = truncateUTF8String(cp.Title, 160)
		cp.Error = truncateUTF8String(cp.Error, 256)
		cp.PendingApproval = nil
		cp.PendingQuestion = nil
		out[i] = cp
	}
	return out
}

func fitGitStatusMessageToFrame(msg protocol.AgentMessage, maxBytes int) ([]byte, bool) {
	if msg.GitStatus == nil {
		return nil, false
	}
	stCopy := *msg.GitStatus
	stCopy.Branches = append([]string(nil), stCopy.Branches...)
	stCopy.StagedFiles = append([]string(nil), stCopy.StagedFiles...)
	stCopy.ModifiedFiles = append([]string(nil), stCopy.ModifiedFiles...)
	stCopy.UntrackedFiles = append([]string(nil), stCopy.UntrackedFiles...)
	hadDirty := stCopy.Dirty || len(stCopy.StagedFiles) > 0 || len(stCopy.ModifiedFiles) > 0 || len(stCopy.UntrackedFiles) > 0
	stCopy.Dirty = hadDirty

	trimmed := msg
	trimmed.GitStatus = &stCopy

	shrinkSlice := func(sl *[]string) ([]byte, bool) {
		for len(*sl) > 0 {
			*sl = (*sl)[:len(*sl)/2]
			if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
				return wire, true
			}
		}
		return nil, false
	}
	if wire, ok := shrinkSlice(&stCopy.Branches); ok {
		return wire, true
	}
	if wire, ok := shrinkSlice(&stCopy.UntrackedFiles); ok {
		return wire, true
	}
	if wire, ok := shrinkSlice(&stCopy.ModifiedFiles); ok {
		return wire, true
	}
	if wire, ok := shrinkSlice(&stCopy.StagedFiles); ok {
		return wire, true
	}
	if msg.Type == protocol.AgentMsgGitActionResult {
		trimmed.GitStatus = nil
		if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
			return wire, true
		}
	}
	return nil, false
}

func fitFilePreviewMessageToFrame(msg protocol.AgentMessage, maxBytes int) ([]byte, bool) {
	if msg.FilePreview == nil {
		return nil, false
	}
	fpCopy := *msg.FilePreview
	trimmed := msg
	trimmed.FilePreview = &fpCopy
	orig := fpCopy.Content
	capBytes := maxBytes * 3 / 4
	if len(orig) < capBytes {
		capBytes = len(orig)
	}
	for capBytes >= 64 {
		cut := capBytes
		for cut > 0 && !utf8.RuneStart(orig[cut]) {
			cut--
		}
		if nl := strings.LastIndexByte(orig[:cut], '\n'); nl > cut/2 {
			cut = nl
		}
		fpCopy.Content = orig[:cut]
		fpCopy.Truncated = true
		if fpCopy.StartLine > 0 {
			lines := strings.Count(fpCopy.Content, "\n") + 1
			if fpCopy.Content == "" {
				lines = 0
			}
			fpCopy.EndLine = fpCopy.StartLine + lines - 1
			if fpCopy.EndLine < fpCopy.StartLine {
				fpCopy.EndLine = fpCopy.StartLine
			}
		}
		if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
			return wire, true
		}
		capBytes /= 2
	}
	fpCopy.Content = ""
	fpCopy.Truncated = true
	if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
		return wire, true
	}
	return nil, false
}

func fitGitDiffMessageToFrame(msg protocol.AgentMessage, maxBytes int) ([]byte, bool) {
	if msg.GitDiff == nil {
		return nil, false
	}
	diffCopy := *msg.GitDiff
	files := make([]protocol.AgentGitFileDiff, len(diffCopy.Files))
	copy(files, diffCopy.Files)
	diffCopy.Files = files
	trimmed := msg
	trimmed.GitDiff = &diffCopy

	// Phase 1: progressively strip hunks from trailing files while preserving file list summaries.
	for i := len(diffCopy.Files) - 1; i >= 0; i-- {
		if len(diffCopy.Files[i].Hunks) == 0 {
			continue
		}
		diffCopy.Files[i].Hunks = nil
		diffCopy.Files[i].Truncated = true
		diffCopy.Truncated = true
		if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
			return wire, true
		}
	}
	// Phase 2: halve file entries until frame fits.
	for len(diffCopy.Files) > 0 {
		diffCopy.Files = diffCopy.Files[:len(diffCopy.Files)/2]
		diffCopy.Truncated = true
		if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
			return wire, true
		}
	}
	return nil, false
}
