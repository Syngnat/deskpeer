package main

import (
	"encoding/json"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
	"syngnat.top/deskpeer/internal/terminal"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

const terminalResizeDebounce = 140 * time.Millisecond

type sessionTerminalState struct {
	headless       atomic.Bool
	shellMode      atomic.Bool
	ready          atomic.Bool
	openSent       atomic.Bool
	refreshPending atomic.Bool

	mu               sync.Mutex
	screen           *terminal.Screen
	ptyInput         ptyInputEncoder
	selection        terminalSelectionController
	mouse            terminalMouseController
	handle           ui.Handle
	focusPending     bool
	scroll           ui.ScrollState
	scrollSeq        uint64
	scrollAppliedSeq uint64

	shell           string
	shellID         string
	desiredShellID  string
	desiredCwd      string
	defaultShell    string
	shells          []protocol.ShellProfile
	canManageShells bool
	activeRequestID string
	desiredCols     int
	desiredRows     int
	sentCols        int
	sentRows        int
	resizeTimer     *time.Timer
	resizeDelay     time.Duration

	draft        string
	exited       bool
	exitCode     int
	errText      string
	statusBanner string

	sendFn func(protocol.TerminalMessage) error
}

func newSessionTerminalState() *sessionTerminalState {
	return &sessionTerminalState{
		screen: terminal.NewScreen(protocol.TerminalDefaultCols, protocol.TerminalDefaultRows),
		mouse:  terminalMouseController{downButton: -1},
	}
}

func newSessionTerminalStateForKind(kind, initialShellID string) *sessionTerminalState {
	ts := newSessionTerminalState()
	if protocol.NormalizeSessionKind(kind) == protocol.SessionKindShell {
		ts.shellMode.Store(true)
		ts.headless.Store(true)
		ts.desiredShellID = strings.TrimSpace(initialShellID)
	}
	return ts
}

func (cs *controllerSession) ensureTerminalState() *sessionTerminalState {
	if cs == nil {
		return nil
	}
	if cs.term == nil {
		cs.term = newSessionTerminalState()
	}
	return cs.term
}

func (cs *controllerSession) isHeadlessMode() bool {
	return cs != nil && cs.term != nil && cs.term.headless.Load()
}

func (cs *controllerSession) isShellMode() bool {
	return cs != nil && cs.term != nil && cs.term.shellMode.Load()
}

func (cs *controllerSession) isHeadlessReady() bool {
	return cs != nil && cs.term != nil && (cs.term.headless.Load() || cs.term.shellMode.Load()) && cs.term.ready.Load()
}

func (cs *controllerSession) activeShellID() string {
	if cs == nil || cs.term == nil {
		return ""
	}
	cs.term.mu.Lock()
	defer cs.term.mu.Unlock()
	if strings.TrimSpace(cs.term.shellID) != "" {
		return strings.TrimSpace(cs.term.shellID)
	}
	return strings.TrimSpace(cs.term.desiredShellID)
}

func (cs *controllerSession) enableHeadlessMode(shellHint string) {
	ts := cs.ensureTerminalState()
	if ts == nil {
		return
	}
	ts.headless.Store(true)
	if strings.TrimSpace(shellHint) != "" {
		ts.mu.Lock()
		if ts.shell == "" {
			ts.shell = strings.TrimSpace(shellHint)
		}
		ts.mu.Unlock()
	}
	cs.openRemoteTerminal()
}

func (cs *controllerSession) enableShellMode(shellHint string) {
	ts := cs.ensureTerminalState()
	if ts == nil {
		return
	}
	ts.shellMode.Store(true)
	ts.headless.Store(true)
	cs.permissionsMu.Lock()
	cs.permissions = protocol.ShellOnlyPermissions()
	cs.permissionsMu.Unlock()
	cs.audioSystemOn.Store(false)
	cs.audioMicOn.Store(false)
	cs.clipboardSyncEnabled.Store(false)
	if strings.TrimSpace(shellHint) != "" {
		ts.mu.Lock()
		if ts.shell == "" {
			ts.shell = strings.TrimSpace(shellHint)
		}
		ts.mu.Unlock()
	}
	cs.openRemoteTerminal()
}

func desktopRequestVideoCaps() protocol.VideoCodecCapabilities {
	caps := desktopVideoCodecCapabilities()
	caps.FEC = true
	caps.RelativeMouse = true
	caps.Gamepad = true
	return caps
}

func (cs *controllerSession) setNativeMediaBackend(backend string) {
	if cs == nil {
		return
	}
	cs.nativeMedia.mu.Lock()
	changed := cs.nativeMedia.backend != backend
	cs.nativeMedia.backend = backend
	cs.nativeMedia.mu.Unlock()
	if changed {
		cs.markUIStateDirty()
	}
}

func (cs *controllerSession) nativeMediaBackendSnapshot() string {
	if cs == nil {
		return ""
	}
	cs.nativeMedia.mu.Lock()
	defer cs.nativeMedia.mu.Unlock()
	return cs.nativeMedia.backend
}

func (cs *controllerSession) markNativeDecodeBlocked(codec protocol.VideoCodec) {
	if cs == nil {
		return
	}
	cs.nativeMedia.mu.Lock()
	if cs.nativeMedia.blocked == nil {
		cs.nativeMedia.blocked = make(map[protocol.VideoCodec]bool)
	}
	cs.nativeMedia.blocked[codec] = true
	cs.nativeMedia.mu.Unlock()
}

func (cs *controllerSession) isNativeDecodeBlocked(codec protocol.VideoCodec) bool {
	if cs == nil {
		return false
	}
	cs.nativeMedia.mu.Lock()
	defer cs.nativeMedia.mu.Unlock()
	return cs.nativeMedia.blocked[codec]
}

func (cs *controllerSession) clearFECReaders() {
	if cs == nil {
		return
	}
	cs.nativeMedia.mu.Lock()
	clear(cs.nativeMedia.fecReaders)
	cs.nativeMedia.lastFECTrack = nil
	rx := cs.nativeMedia.fecRx
	cs.nativeMedia.mu.Unlock()
	if rx != nil {
		rx.reset()
	}
}

func (cs *controllerSession) setRemoteVideoCaps(caps *protocol.VideoCodecCapabilities) {
	if cs == nil {
		return
	}
	cs.nativeMedia.mu.Lock()
	if caps == nil {
		cs.nativeMedia.remoteCaps = nil
	} else {
		cp := *caps
		cs.nativeMedia.remoteCaps = &cp
	}
	cs.nativeMedia.mu.Unlock()
}

func (cs *controllerSession) remoteVideoCapsSnapshot() *protocol.VideoCodecCapabilities {
	if cs == nil {
		return nil
	}
	cs.nativeMedia.mu.Lock()
	defer cs.nativeMedia.mu.Unlock()
	if cs.nativeMedia.remoteCaps == nil {
		return nil
	}
	cp := *cs.nativeMedia.remoteCaps
	return &cp
}

func (cs *controllerSession) syncVideoStatusCapabilities(caps *protocol.VideoCodecCapabilities) {
	if cs == nil || caps == nil {
		return
	}
	cs.setRemoteVideoCaps(caps)
	localCaps := desktopRequestVideoCaps()
	cs.nativeMedia.fecEnabled.Store(session.ShouldEnableVideoFEC(&localCaps, caps))
}

func (cs *controllerSession) setupOfferVideoCodecs(agentCodecs []protocol.VideoCodec) bool {
	if cs.isHeadlessMode() || cs.isAgentMode() || cs.isShellMode() || cs.isFilesMode() {
		return true
	}
	cs.mu.Lock()
	cs.agentVideoCodecs = append([]protocol.VideoCodec(nil), agentCodecs...)
	cs.mu.Unlock()
	negotiated := protocol.VideoCodecNegotiationOrder(desktopVideoCodecs(), agentCodecs)
	if len(negotiated) > 0 {
		added := make([]protocol.VideoCodec, 0, len(negotiated))
		for _, codec := range negotiated {
			if err := cs.peer.AddVideoReceiver(codec); err != nil {
				log.Printf("session %s add %s video receiver: %v", cs.id, codec, err)
				continue
			}
			added = append(added, codec)
		}
		negotiated = added
	}
	if len(negotiated) == 0 {
		cs.failActiveSession(tr("No common RTP video codec. Update DeskPeer on both devices."), "Session failed")
		return false
	}
	localCaps := desktopRequestVideoCaps()
	if session.ShouldEnableVideoFEC(&localCaps, cs.remoteVideoCapsSnapshot()) {
		if err := cs.peer.AddVideoFECReceiver(); err != nil {
			log.Printf("session %s add video FEC receiver: %v", cs.id, err)
		}
	}
	cs.mu.Lock()
	cs.negotiatedVideoCodecs = append([]protocol.VideoCodec(nil), negotiated...)
	cs.videoCodecChoices = allDesktopUIVideoCodecs()
	chosen := selectBestNegotiatedCodec(cs.preferredVideoCodec, negotiated)
	cs.preferredVideoCodec = chosen
	chosenIdx := uiVideoCodecIndex(chosen)
	cs.videoCodecIndex = chosenIdx
	cs.mu.Unlock()
	cs.updateSessionUI(func() {
		cs.setVideoCodecIndex(chosenIdx)
	})
	return true
}

func (cs *controllerSession) bindTerminalChannel() {
	cs.bindAgentChannel()
	if cs == nil || cs.channels.Terminal == nil {
		return
	}
	dc := cs.channels.Terminal
	dc.OnOpen(func() {
		if cs.isHeadlessMode() || cs.isShellMode() {
			cs.openRemoteTerminal()
		}
	})
	dc.OnClose(func() {
		cs.handleTerminalChannelClosed()
	})
	dc.OnMessage(func(msg webrtc.DataChannelMessage) {
		cs.handleTerminalMessage(msg.Data)
	})
}

func (cs *controllerSession) handleTerminalChannelClosed() {
	if cs == nil || cs.term == nil {
		return
	}
	ts := cs.term
	ts.openSent.Store(false)
	ts.mu.Lock()
	if ts.resizeTimer != nil {
		ts.resizeTimer.Stop()
		ts.resizeTimer = nil
	}
	ts.activeRequestID = ""
	ts.mu.Unlock()
}

func (cs *controllerSession) cleanupTerminalTimers() {
	if cs == nil || cs.term == nil {
		return
	}
	ts := cs.term
	ts.mu.Lock()
	if ts.resizeTimer != nil {
		ts.resizeTimer.Stop()
		ts.resizeTimer = nil
	}
	ts.mu.Unlock()
}

func (cs *controllerSession) closeRemoteTerminal() {
	if cs == nil || cs.term == nil {
		return
	}
	ts := cs.term
	ts.mu.Lock()
	if ts.resizeTimer != nil {
		ts.resizeTimer.Stop()
		ts.resizeTimer = nil
	}
	reqID := ts.activeRequestID
	ts.activeRequestID = ""
	ts.mu.Unlock()
	if !ts.openSent.Swap(false) {
		return
	}
	_ = cs.sendTerminalMsg(protocol.TerminalMessage{
		Type:      protocol.TerminalMsgClose,
		RequestID: reqID,
	})
}

func (cs *controllerSession) handleTerminalModeControl(message protocol.ControlMessage) {
	if message.Enabled != nil && *message.Enabled {
		cs.hideNativePresenter()
		if cs.isShellMode() {
			cs.enableShellMode(message.Message)
			cs.updateSessionUI(func() {
				if cs.status == "" || strings.Contains(cs.status, "waiting for screen") {
					cs.status = tr("Remote Shell")
				}
			})
			return
		}
		cs.enableHeadlessMode(message.Message)
		cs.updateSessionUI(func() {
			if cs.status == "" || strings.Contains(cs.status, "waiting for screen") {
				cs.status = tr("CLI Terminal")
			}
		})
	}
}

func (cs *controllerSession) terminalChannelReady(sendFn func(protocol.TerminalMessage) error) bool {
	if sendFn != nil {
		return true
	}
	return cs != nil && cs.channels.Terminal != nil && cs.channels.Terminal.ReadyState() == webrtc.DataChannelStateOpen
}

func (cs *controllerSession) sendTerminalMsg(msg protocol.TerminalMessage) error {
	ts := cs.ensureTerminalState()
	if ts == nil {
		return nil
	}
	ts.mu.Lock()
	sendFn := ts.sendFn
	ts.mu.Unlock()
	if !cs.terminalChannelReady(sendFn) {
		return fmt.Errorf("%s", tr("Remote Shell channel is not open."))
	}
	if sendFn != nil {
		return sendFn(msg)
	}
	raw, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	return cs.channels.Terminal.SendText(string(raw))
}

func (cs *controllerSession) openRemoteTerminal() {
	ts := cs.ensureTerminalState()
	if ts == nil {
		return
	}
	ts.mu.Lock()
	shellID := strings.TrimSpace(ts.desiredShellID)
	ts.mu.Unlock()
	cs.openRemoteTerminalWithShell(shellID)
}

func (cs *controllerSession) openRemoteTerminalWithShell(shellID string) {
	ts := cs.ensureTerminalState()
	if ts == nil {
		return
	}
	ts.mu.Lock()
	sendFn := ts.sendFn
	cols := ts.desiredCols
	rows := ts.desiredRows
	cwd := strings.TrimSpace(ts.desiredCwd)
	ts.mu.Unlock()
	if !cs.terminalChannelReady(sendFn) {
		return
	}
	if !ts.openSent.CompareAndSwap(false, true) {
		return
	}
	if cols <= 0 || rows <= 0 {
		cols, rows = protocol.TerminalDefaultCols, protocol.TerminalDefaultRows
	} else {
		cols, rows = protocol.ClampTerminalSize(cols, rows)
	}
	reqID := protocol.NewID()
	ts.screen.Resize(cols, rows)
	ts.mu.Lock()
	ts.activeRequestID = reqID
	ts.sentCols = cols
	ts.sentRows = rows
	ts.exited = false
	ts.exitCode = 0
	ts.errText = ""
	if ts.resizeTimer != nil {
		ts.resizeTimer.Stop()
		ts.resizeTimer = nil
	}
	ts.mu.Unlock()
	if err := cs.sendTerminalMsg(protocol.TerminalMessage{
		Type:      protocol.TerminalMsgOpen,
		RequestID: reqID,
		ShellID:   strings.TrimSpace(shellID),
		Cwd:       cwd,
		Cols:      cols,
		Rows:      rows,
	}); err != nil {
		ts.openSent.Store(false)
		ts.mu.Lock()
		ts.errText = err.Error()
		ts.activeRequestID = ""
		ts.mu.Unlock()
	}
}

func (cs *controllerSession) restartRemoteTerminal() {
	ts := cs.ensureTerminalState()
	if ts == nil {
		return
	}
	ts.mu.Lock()
	shellID := strings.TrimSpace(ts.shellID)
	if shellID == "" {
		shellID = strings.TrimSpace(ts.desiredShellID)
	}
	ts.exited = false
	ts.exitCode = 0
	ts.errText = ""
	ts.statusBanner = ""
	ts.scrollSeq++
	ts.mu.Unlock()
	ts.ptyInput.reset()
	ts.selection.clear()
	ts.openSent.Store(false)
	ts.screen.Clear()
	cs.openRemoteTerminalWithShell(shellID)
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) switchRemoteShell(shellID string) {
	ts := cs.ensureTerminalState()
	if ts == nil {
		return
	}
	target := strings.ToLower(strings.TrimSpace(shellID))
	ts.mu.Lock()
	ts.desiredShellID = target
	ts.exited = false
	ts.exitCode = 0
	ts.errText = ""
	ts.statusBanner = tr("Switching shell…")
	if ts.resizeTimer != nil {
		ts.resizeTimer.Stop()
		ts.resizeTimer = nil
	}
	ts.scrollSeq++
	ts.mu.Unlock()
	ts.ptyInput.reset()
	ts.selection.clear()
	ts.screen.Clear()
	ts.ready.Store(false)
	ts.openSent.Store(false)
	cs.openRemoteTerminalWithShell(target)
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) setRemoteDefaultShell(shellID string) {
	ts := cs.ensureTerminalState()
	if ts == nil {
		return
	}
	target := strings.ToLower(strings.TrimSpace(shellID))
	ts.mu.Lock()
	if !ts.canManageShells {
		ts.errText = tr("Remote host does not allow changing the default shell from this session.")
		ts.mu.Unlock()
		cs.updateSessionUI(func() {})
		return
	}
	ts.errText = ""
	ts.statusBanner = tr("Updating default shell on host…")
	ts.mu.Unlock()
	cs.updateSessionUI(func() {})
	if err := cs.sendTerminalMsg(protocol.TerminalMessage{
		Type:      protocol.TerminalMsgSetDefault,
		RequestID: protocol.NewID(),
		ShellID:   target,
	}); err != nil {
		ts.mu.Lock()
		ts.statusBanner = ""
		ts.errText = err.Error()
		ts.mu.Unlock()
		cs.updateSessionUI(func() {})
	}
}

func (cs *controllerSession) updateTerminalViewport(cols, rows int) {
	ts := cs.ensureTerminalState()
	if ts == nil || cols <= 0 || rows <= 0 {
		return
	}
	cols, rows = protocol.ClampTerminalSize(cols, rows)
	ts.mu.Lock()
	ts.desiredCols = cols
	ts.desiredRows = rows
	ready := ts.ready.Load() && !ts.exited && ts.openSent.Load()
	same := cols == ts.sentCols && rows == ts.sentRows
	ts.mu.Unlock()
	if !ready || same {
		return
	}
	cs.scheduleTerminalResize(cols, rows)
}

func (cs *controllerSession) scheduleTerminalResize(cols, rows int) {
	ts := cs.ensureTerminalState()
	if ts == nil {
		return
	}
	cols, rows = protocol.ClampTerminalSize(cols, rows)
	ts.mu.Lock()
	delay := ts.resizeDelay
	if delay <= 0 {
		delay = terminalResizeDebounce
	}
	if ts.resizeTimer != nil {
		ts.resizeTimer.Stop()
	}
	ts.resizeTimer = time.AfterFunc(delay, func() {
		if cs.closed.Load() {
			return
		}
		ts.mu.Lock()
		ts.resizeTimer = nil
		if !ts.ready.Load() || ts.exited || !ts.openSent.Load() {
			ts.mu.Unlock()
			return
		}
		c, r := ts.desiredCols, ts.desiredRows
		if c <= 0 || r <= 0 {
			c, r = cols, rows
		}
		c, r = protocol.ClampTerminalSize(c, r)
		if c == ts.sentCols && r == ts.sentRows {
			ts.mu.Unlock()
			return
		}
		ts.sentCols = c
		ts.sentRows = r
		reqID := ts.activeRequestID
		ts.mu.Unlock()
		ts.screen.Resize(c, r)
		_ = cs.sendTerminalMsg(protocol.TerminalMessage{
			Type:      protocol.TerminalMsgResize,
			RequestID: reqID,
			Cols:      c,
			Rows:      r,
		})
	})
	ts.mu.Unlock()
}

func (cs *controllerSession) scheduleTerminalUIRefresh() {
	ts := cs.ensureTerminalState()
	if ts == nil {
		return
	}
	if !ts.refreshPending.CompareAndSwap(false, true) {
		return
	}
	time.AfterFunc(33*time.Millisecond, func() {
		ts.refreshPending.Store(false)
		if cs.closed.Load() {
			return
		}
		cs.updateSessionUI(func() {})
	})
}

func (cs *controllerSession) handleTerminalMessage(raw []byte) {
	ts := cs.ensureTerminalState()
	if ts == nil {
		return
	}
	var msg protocol.TerminalMessage
	if err := json.Unmarshal(raw, &msg); err != nil {
		return
	}
	switch msg.Type {
	case protocol.TerminalMsgShells:
		ts.headless.Store(true)
		ts.mu.Lock()
		if msg.Shells != nil {
			ts.shells = append([]protocol.ShellProfile(nil), msg.Shells...)
		}
		ts.defaultShell = strings.TrimSpace(msg.DefaultShell)
		ts.canManageShells = msg.CanManageShells
		ts.statusBanner = ""
		ts.errText = ""
		ts.mu.Unlock()
		cs.updateSessionUI(func() {})
	case protocol.TerminalMsgReady:
		var needResize bool
		var targetCols, targetRows int
		ts.headless.Store(true)
		ts.mu.Lock()
		if msg.RequestID != "" && ts.activeRequestID != "" && msg.RequestID != ts.activeRequestID {
			ts.mu.Unlock()
			return
		}
		wasReady := ts.ready.Swap(true)
		ts.shell = msg.Shell
		if strings.TrimSpace(msg.ShellID) != "" {
			ts.shellID = strings.TrimSpace(msg.ShellID)
			ts.desiredShellID = ts.shellID
		}
		if msg.Shells != nil {
			ts.shells = append([]protocol.ShellProfile(nil), msg.Shells...)
		}
		if msg.DefaultShell != "" || msg.Shells != nil {
			ts.defaultShell = strings.TrimSpace(msg.DefaultShell)
		}
		if msg.CanManageShells {
			ts.canManageShells = true
		}
		ts.exited = false
		ts.errText = ""
		ts.statusBanner = ""
		if !wasReady {
			ts.focusPending = true
		}
		if msg.Cols > 0 && msg.Rows > 0 {
			ts.sentCols, ts.sentRows = protocol.ClampTerminalSize(msg.Cols, msg.Rows)
		}
		if ts.desiredCols > 0 && ts.desiredRows > 0 &&
			(ts.desiredCols != ts.sentCols || ts.desiredRows != ts.sentRows) {
			needResize = true
			targetCols, targetRows = ts.desiredCols, ts.desiredRows
		}
		displayShell := resolveTerminalShellLabel(ts.shellID, ts.shell, ts.shells)
		isShell := ts.shellMode.Load()
		ts.mu.Unlock()
		if needResize {
			cs.scheduleTerminalResize(targetCols, targetRows)
		}
		cs.updateSessionUI(func() {
			if isShell {
				if displayShell != "" {
					cs.status = tr("Remote Shell") + " · " + displayShell
				} else {
					cs.status = tr("Remote Shell")
				}
			} else if displayShell != "" {
				cs.status = "CLI · " + displayShell
			} else {
				cs.status = tr("CLI Terminal")
			}
		})
	case protocol.TerminalMsgOutput:
		ts.mu.Lock()
		stale := msg.RequestID != "" && ts.activeRequestID != "" && msg.RequestID != ts.activeRequestID
		ts.mu.Unlock()
		if stale {
			return
		}
		data, err := protocol.DecodeTerminalData(msg.Data)
		if err != nil || len(data) == 0 {
			return
		}
		ts.headless.Store(true)
		wasReady := ts.ready.Swap(true)
		ts.screen.Write(data)
		ts.mu.Lock()
		if !wasReady {
			ts.focusPending = true
		}
		ts.scrollSeq++
		ts.mu.Unlock()
		cs.scheduleTerminalUIRefresh()
	case protocol.TerminalMsgExit:
		ts.mu.Lock()
		if msg.RequestID != "" && ts.activeRequestID != "" && msg.RequestID != ts.activeRequestID {
			ts.mu.Unlock()
			return
		}
		ts.exited = true
		ts.exitCode = msg.Code
		if ts.resizeTimer != nil {
			ts.resizeTimer.Stop()
			ts.resizeTimer = nil
		}
		ts.scrollSeq++
		ts.mu.Unlock()
		ts.openSent.Store(false)
		ts.screen.Write([]byte(fmt.Sprintf("\r\n[%s: %d]\r\n", tr("Shell exited"), msg.Code)))
		cs.updateSessionUI(func() {})
	case protocol.TerminalMsgError:
		reqID := strings.TrimSpace(msg.RequestID)
		errCode := strings.ToLower(strings.TrimSpace(msg.ErrorCode))
		ts.mu.Lock()
		ts.statusBanner = ""
		ts.errText = msg.Error
		matchesActiveOpen := reqID != "" && ts.activeRequestID != "" && reqID == ts.activeRequestID
		if matchesActiveOpen || (reqID == "" && isFatalTerminalErrorCode(errCode)) {
			ts.activeRequestID = ""
			ts.openSent.Store(false)
			if isFatalTerminalErrorCode(errCode) {
				ts.exited = true
			}
		}
		ts.mu.Unlock()
		ts.ready.Store(true)
		cs.updateSessionUI(func() {})
	}
}

func isFatalTerminalErrorCode(code string) bool {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "terminal_disabled", "terminal_unsupported", "terminal_error",
		"terminal_not_active", "no_active_console_user", "policy_error",
		"terminal_failed", "not_supported":
		return true
	default:
		return false
	}
}

func resolveTerminalShellLabel(shellID, shellPath string, shells []protocol.ShellProfile) string {
	id := strings.TrimSpace(shellID)
	if id != "" {
		for _, sh := range shells {
			if strings.EqualFold(sh.ID, id) && strings.TrimSpace(sh.Name) != "" {
				return strings.TrimSpace(sh.Name)
			}
		}
	}
	base := filepath.Base(strings.TrimSpace(shellPath))
	if base != "" && base != "." {
		return base
	}
	return id
}

func (cs *controllerSession) handleTerminalInput(ev ui.InputEvent) bool {
	ts := cs.ensureTerminalState()
	if ts == nil {
		return false
	}
	_, lines, _, _, _ := windowedTerminalSnapshot(ts.screen)
	if ts.selection.handleSelectionInput(ev, ts.ptyInput.effectiveGOOS(), lines, cs.copyTerminalTextToClipboard) {
		return true
	}
	ts.mu.Lock()
	active := ts.ready.Load() && !ts.exited
	ts.mu.Unlock()
	if !active {
		return false
	}
	data, isPaste, handled := ts.ptyInput.encode(ev, ts.screen.ApplicationCursorKeys())
	if !handled {
		return false
	}
	if isPaste {
		ts.selection.clear()
		cs.pasteToTerminal()
		return true
	}
	if len(data) > 0 {
		ts.selection.clear()
		cs.sendTerminalBytes(data)
	}
	return true
}

func (cs *controllerSession) sendTerminalBytes(raw []byte) {
	if cs == nil || len(raw) == 0 {
		return
	}
	reqID := ""
	if ts := cs.ensureTerminalState(); ts != nil {
		ts.mu.Lock()
		reqID = ts.activeRequestID
		ts.mu.Unlock()
	}
	for len(raw) > 0 {
		n := len(raw)
		if n > protocol.TerminalMaxChunk {
			n = protocol.TerminalMaxChunk
		}
		chunk := raw[:n]
		raw = raw[n:]
		if err := cs.sendTerminalMsg(protocol.TerminalMessage{
			Type:      protocol.TerminalMsgInput,
			RequestID: reqID,
			Data:      protocol.EncodeTerminalData(chunk),
		}); err != nil {
			return
		}
	}
}

var terminalSpecialKeySeq = map[string]string{
	"esc": "\x1b", "tab": "\t", "shift+tab": "\x1b[Z",
	"ctrl+c": "\x03", "ctrl+d": "\x04", "ctrl+l": "\x0c",
	"backspace": "\x7f",
	"up":        "\x1b[A", "down": "\x1b[B", "left": "\x1b[D", "right": "\x1b[C", "enter": "\r",
}

func lookupTerminalSpecialKeySeq(key string, appCursor bool) (string, bool) {
	if appCursor {
		switch key {
		case "up":
			return "\x1bOA", true
		case "down":
			return "\x1bOB", true
		case "right":
			return "\x1bOC", true
		case "left":
			return "\x1bOD", true
		}
	}
	seq, ok := terminalSpecialKeySeq[key]
	return seq, ok
}

func (cs *controllerSession) sendTerminalSpecialKey(key string) {
	ts := cs.ensureTerminalState()
	appCursor := ts != nil && ts.screen != nil && ts.screen.ApplicationCursorKeys()
	if seq, ok := lookupTerminalSpecialKeySeq(key, appCursor); ok {
		cs.sendTerminalBytes([]byte(seq))
	}
}

func (cs *controllerSession) submitTerminalDraft() {
	ts := cs.ensureTerminalState()
	if ts == nil {
		return
	}
	ts.mu.Lock()
	cmd := ts.draft
	ts.draft = ""
	ts.mu.Unlock()
	cs.sendTerminalBytes(terminal.FormatCommandInput(cmd))
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) setTerminalDraft(val string) {
	ts := cs.ensureTerminalState()
	if ts == nil {
		return
	}
	ts.mu.Lock()
	ts.draft = val
	ts.mu.Unlock()
}

func (cs *controllerSession) clearTerminalScreen() {
	ts := cs.ensureTerminalState()
	if ts == nil {
		return
	}
	ts.selection.clear()
	ts.screen.Clear()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) copyTerminalOutput() {
	ts := cs.ensureTerminalState()
	if ts == nil || ts.screen == nil {
		return
	}
	_, lines, _, _, _ := windowedTerminalSnapshot(ts.screen)
	if selected := ts.selection.selectedText(lines); selected != "" {
		cs.copyTerminalTextToClipboard(selected)
		return
	}
	allLines, _, _, _, _, _ := ts.screen.Snapshot()
	txt := strings.TrimRight(strings.Join(allLines, "\n"), "\n ")
	if txt == "" {
		return
	}
	cs.copyTerminalTextToClipboard(txt)
}

func (cs *controllerSession) pasteToTerminal() {
	kind, data, err := terminalClipboardRead()
	if err != nil || kind != clipboard.KindText || len(data) == 0 {
		return
	}
	ts := cs.ensureTerminalState()
	bracketed := ts != nil && ts.screen != nil && ts.screen.BracketedPaste()
	cs.sendTerminalBytes(terminal.FormatPasteInput(data, bracketed))
}

func (cs *controllerSession) terminalSnapshot() uibridge.TerminalSessionState {
	if cs == nil || cs.term == nil || (!cs.term.headless.Load() && !cs.term.shellMode.Load()) {
		return uibridge.TerminalSessionState{}
	}
	ts := cs.term
	styledLines, lines, curRow, curCol, title := windowedTerminalSnapshot(ts.screen)
	sel := ts.selection.snapshot()
	ts.mu.Lock()
	defer ts.mu.Unlock()
	shells := make([]uibridge.ShellOption, 0, len(ts.shells))
	for _, sh := range ts.shells {
		shells = append(shells, uibridge.ShellOption{
			ID:        sh.ID,
			Name:      sh.Name,
			Path:      sh.Path,
			IsDefault: sh.IsDefault,
		})
	}
	ready := ts.ready.Load()
	scrollFollow := false
	focusReq := false
	if ready {
		scrollFollow = ts.scrollSeq != ts.scrollAppliedSeq
		ts.scrollAppliedSeq = ts.scrollSeq
		if ts.focusPending {
			focusReq = true
			ts.focusPending = false
		}
	}
	return uibridge.TerminalSessionState{
		Active:          true,
		IsShellSession:  ts.shellMode.Load(),
		Ready:           ready,
		Shell:           ts.shell,
		ShellID:         ts.shellID,
		DefaultShell:    ts.defaultShell,
		Shells:          shells,
		CanManageShells: ts.canManageShells,
		Title:           title,
		Lines:           lines,
		StyledLines:     styledLines,
		Selection:       sel,
		CurRow:          curRow,
		CurCol:          curCol,
		Draft:           ts.draft,
		Exited:          ts.exited,
		ExitCode:        ts.exitCode,
		ErrorText:       ts.errText,
		StatusBanner:    ts.statusBanner,
		Handle:          &ts.handle,
		FocusRequested:  focusReq,
		Scroll:          &ts.scroll,
		ScrollFollow:    scrollFollow,
	}
}

func (cs *controllerSession) renderLegacyTerminalStage(c *ui.Context, p palette) {
	st := cs.terminalSnapshot()
	inputDisabled := st.Exited || !st.Ready
	termP := darkPalette(c.Preferences().HighContrast, false)
	ui.Column(c).Fill().Padding(12).Gap(8).Background(p.WindowBG).Children(func() {
		// Row 1: status badge + shell switcher + pinned Restart
		ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
			badge := tr("CLI Terminal")
			if st.IsShellSession {
				badge = tr("Remote Shell")
			}
			activeShellName := ""
			for _, sh := range st.Shells {
				if st.ShellID != "" && strings.EqualFold(sh.ID, st.ShellID) {
					activeShellName = sh.Name
					break
				}
			}
			if activeShellName != "" {
				badge += " · " + activeShellName
			} else if st.Shell != "" {
				badge += " · " + filepath.Base(st.Shell)
			}
			tone := badgeSuccess
			if st.Exited {
				tone = badgeNeutral
			}
			pillBadge(c, p, badge, tone)

			if len(st.Shells) > 0 {
				ui.ScrollHorizontal(c).Shrink(1).MinWidth(0).Height(26).Scrollbars(false).Children(func() {
					ui.Row(c).Gap(4).AlignItems(ui.Center).Height(26).Children(func() {
						for _, item := range st.Shells {
							sh := item
							selected := st.ShellID != "" && strings.EqualFold(sh.ID, st.ShellID)
							lbl := sh.Name
							if (st.DefaultShell != "" && strings.EqualFold(st.DefaultShell, sh.ID)) || (st.DefaultShell == "" && sh.IsDefault) {
								lbl += " · " + tr("Default")
							}
							sessionToolButton(c, p, lbl, selected, false, false, func() {
								cs.switchRemoteShell(sh.ID)
							}).Height(24)
						}
					})
				})
				if st.CanManageShells && st.ShellID != "" && !strings.EqualFold(st.ShellID, st.DefaultShell) {
					sessionToolButton(c, p, tr("Set as default"), false, false, false, func() {
						cs.setRemoteDefaultShell(st.ShellID)
					}).Height(24)
				}
			}

			if st.Title != "" {
				ui.Text(c, st.Title).FontSize(11).TextColor(p.TextMuted).SingleLine().TruncateMiddle().Grow(1).MinWidth(0)
			} else {
				ui.Box(c).Grow(1).MinWidth(0)
			}

			if st.Exited || st.IsShellSession {
				sessionToolButton(c, p, tr("Restart shell"), st.Exited, false, false, cs.restartRemoteTerminal).Height(24)
			}
		})

		// Row 2: narrow-window-safe scrollable special keys & clipboard tools
		ui.ScrollHorizontal(c).WidthPercent(100).Height(26).Shrink(0).Scrollbars(false).Children(func() {
			ui.Row(c).Gap(5).AlignItems(ui.Center).Height(26).Children(func() {
				for _, item := range []struct{ label, key string }{
					{"Esc", "esc"}, {"Tab", "tab"}, {"Shift+Tab", "shift+tab"},
					{"Ctrl+C", "ctrl+c"}, {"Ctrl+D", "ctrl+d"}, {"⌫", "backspace"},
					{"↑", "up"}, {"↓", "down"}, {"←", "left"}, {"→", "right"},
				} {
					k := item.key
					sessionToolButton(c, p, item.label, false, false, inputDisabled, func() { cs.sendTerminalSpecialKey(k) }).Height(24)
				}
				sessionToolButton(c, p, tr("Paste"), false, false, inputDisabled, cs.pasteToTerminal).Height(24)
				sessionToolButton(c, p, tr("Copy"), false, false, false, cs.copyTerminalOutput).Height(24)
				sessionToolButton(c, p, tr("Clear"), false, false, false, cs.clearTerminalScreen).Height(24)
			})
		})

		if st.ErrorText != "" {
			ui.Text(c, st.ErrorText).FontSize(11.5).TextColor(p.Danger)
		} else if st.StatusBanner != "" {
			ui.Text(c, st.StatusBanner).FontSize(11.5).TextColor(p.TextMuted)
		}

		uibridge.ApplyAutoScroll(st.Scroll, st.ScrollFollow, false)
		caretRect := uibridge.ComputeTerminalCaretRect(st.CurRow, st.CurCol, st.Scroll, 10, 10, 12.5, 1.4)
		termScroll := ui.Scroll(c).WidthPercent(100).Grow(1).MinHeight(0).Padding(10).Radius(8).
			Background(termP.StageBG).Border(1, p.Border).
			Cursor(ui.CursorText).
			Focusable().
			TextCaret(caretRect).
			ContextMenu(func(m *ui.Menu) {
				if m.Item(tr("Copy")).Chosen() {
					cs.copyTerminalOutput()
				}
				if m.Item(tr("Paste")).Disabled(inputDisabled).Chosen() {
					cs.pasteToTerminal()
				}
				m.Separator()
				if m.Item(tr("Select all")).Chosen() {
					cs.selectAllTerminalOutput()
				}
				if m.Item(tr("Clear")).Chosen() {
					cs.clearTerminalScreen()
				}
			}).
			HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind == ui.InputPointerDown || ev.Kind == ui.InputPointerMove || ev.Kind == ui.InputPointerUp || ev.Kind == ui.InputScroll {
					if ev.Kind == ui.InputPointerDown && st.Handle != nil {
						st.Handle.Focus(c)
					}
					return cs.handleTerminalPointer(ev, 10, 10, 12.5, 1.4)
				}
				return cs.handleTerminalInput(ev)
			}).KeepScrollbars(true).ScrollbarStyle(p.scrollbarStyle(true))
		if st.Handle != nil {
			termScroll.Bind(st.Handle)
		}
		if st.FocusRequested {
			termScroll.Focus(ui.FocusOptions{PreventScroll: true})
		}
		if st.Scroll != nil {
			termScroll.TrackScroll(st.Scroll)
		}
		if cols, rows, ok := uibridge.EstimateAgentPtySize(termScroll.Bounds(), 10, 10, 12.5, 1.4); ok {
			cs.updateTerminalViewport(cols, rows)
		}
		termScroll.Children(func() {
			spans := uibridge.BuildTerminalRichSpans(st.StyledLines, st.Lines, st.CurRow, st.CurCol, st.Ready && !st.Exited, st.Selection, true, termP.Text, termP.StageBG)
			if len(spans) == 0 {
				ui.Text(c, tr("Waiting for remote shell…")).Font(styles.TerminalFontFamily).FontSize(12.5).LineHeight(1.4).TextColor(termP.TextMuted)
			} else {
				ui.RichText(c, spans...).Font(styles.TerminalFontFamily).FontSize(12.5).LineHeight(1.4).TextColor(termP.Text)
			}
		})

		draft := st.Draft
		ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.End).Shrink(0).Children(func() {
			ui.Box(c).Grow(1).MinWidth(0).MinHeight(34).Padding(6, 10).Radius(6).Background(p.CardBG).Border(1, p.Border).Children(func() {
				ta := ui.TextAreaBase(c, &draft).
					Label(tr("Type command and press Enter…")).
					Placeholder(tr("Type command and press Enter…")).
					Lines(1, 6).
					WidthPercent(100).
					FocusRing(false).
					Font(styles.TerminalFontFamily).
					FontSize(12.5).
					TextColor(p.Text).
					PlaceholderColor(p.TextMuted).
					Disabled(inputDisabled).
					OnTextKey(func(k ui.TextKey) bool {
						if k.Key != ui.KeyEnter {
							return false
						}
						if k.Mods != 0 && k.Mods != ui.Ctrl && k.Mods != ui.Super {
							return false
						}
						if inputDisabled {
							return true
						}
						cs.setTerminalDraft(k.Text())
						cs.submitTerminalDraft()
						k.SetText("")
						return true
					})
				if ta.Changed() {
					cs.setTerminalDraft(draft)
				}
			})
			primaryButton(c, p, "Send", nil, inputDisabled, cs.submitTerminalDraft).Height(34)
		})
	})
}
