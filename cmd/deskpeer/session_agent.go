package main

import (
	"errors"
	"fmt"
	"image"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/audio"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/terminal"
)

const (
	maxAgentToolOutputBytes = 64 * 1024
	maxDiscardedAgentRuns   = 64
	agentCatalogFallbackDur = 600 * time.Millisecond
	agentPtyResizeDebounce  = 140 * time.Millisecond
)

type agentChatTool struct {
	id          string
	name        string
	summary     string
	output      string
	status      string // "running", "success", "error"
	expanded    bool
	userToggled bool
	fullOutput  bool
}

type agentMessageBlock struct {
	kind       string // "thinking", "text", "tool", "approval", "question"
	text       string
	toolID     string
	approvalID string
	questionID string
}

type agentChatMessage struct {
	id                  string
	runID               string
	role                string // "user", "assistant"
	agentID             string
	agentName           string
	text                string
	attachments         []uibridge.AgentAttachmentState
	thinking            string
	thinkingExpanded    bool
	thinkingUserToggled bool
	tools               []*agentChatTool
	toolsExpanded       bool
	toolsUserToggled    bool
	blocks              []agentMessageBlock
	blockExpanded       map[string]bool
	needTextBreak       bool
	streaming           bool
	activePhase         string // "starting", "thinking", "tool", "text"
	startedAt           time.Time
	cancelled           bool
	model               string
	statusText          string
	errorText           string
	durationMs          int64
	inputTokens         int
	outputTokens        int
	checkpointID        string
	changedFiles        int
	additions           int
	deletions           int
	approval            *uibridge.AgentApprovalState
	approvals           []*uibridge.AgentApprovalState
	approvalsExpanded   map[string]bool
	questions           []*uibridge.AgentQuestionState
	artifacts           []uibridge.AgentArtifactState
	escalateHint        *uibridge.AgentEscalateHintState
	lastAppliedSeq      int64
	awaitingReplay      bool
}

type sessionAgentState struct {
	active         atomic.Bool
	ready          atomic.Bool
	catalogReqSent atomic.Bool
	ptyOpenSent    atomic.Bool
	refreshPending atomic.Bool

	mu                    sync.Mutex
	catalogLoaded         bool
	catalogFallbackTimer  *time.Timer
	refreshTimer          *time.Timer
	refreshSeq            uint64
	elapsedTickerStop     chan struct{}
	viewMode              int // 0=chat stream, 1=raw CLI PTY
	agents                []protocol.AgentDescriptor
	selectedAgentID       string
	selectedMode          string
	selectedModelByAgent  map[string]string
	selectedEffortByAgent map[string]string
	modelPickerOpen       bool
	modelQuery            string
	effortPickerOpen      bool
	allowedRoots          []string
	discoveredWorkspaces  []protocol.AgentDiscoveredWorkspace
	canManageRoots        bool
	remoteRootDraft       string
	pendingAuthorizeCwd   string
	pendingAuthorizeReqID string
	currentCwd            string
	browseDir             string
	dirReqID              string
	dirEntries            []protocol.AgentDirEntry
	dirPickerOpen         bool
	workspaceQuery        string
	sidebarOpen           bool
	sidebarWidth          float32
	sidebarHideEmpty      bool
	sidebarPrefsLoaded    bool
	archiveFilter         string // "active", "archived", or "all"
	overviewOpen          bool
	overviewExpanded      map[string]bool
	sidebarAddRootOpen    bool
	sidebarQuery          string
	sidebarCollapsed      map[string]bool
	sidebarShowAll        map[string]bool
	historyOpen           bool
	historyScope          int    // 0=current workspace, 1=all workspaces
	historyOrigin         string // ""=all, "cli", "client"
	historyQuery          string
	historyReqID          string
	historyReqAgentID     string
	historyLoadReqID      string
	historyLoading        bool
	historyHasMore        bool
	conversationID        string
	recentSessions        []protocol.AgentHistoryItem
	messages              []*agentChatMessage
	pendingAttachments    []*agentPendingAttachment
	pickAttachmentsFn     func() ([]string, error)
	activeRunID           string
	externalInProgress    bool
	elapsedVisibleFn      func() bool
	elapsedTickHook       func()
	activeWorktreePath    string
	activeWorktreeBranch  string
	discardedRuns         map[string]struct{}
	discardedOrder        []string
	backgroundRuns        map[string]*agentDetachedRun
	backgroundOrder       []string
	unreadDoneConvs       map[string]bool
	draft                 string
	composerIMEComposing  atomic.Bool
	composerHandle        ui.Handle
	composerFocusPending  bool
	composerSyncPending   bool
	statusBanner          string
	errText               string
	msgSeq                int

	pendingReconnectResume bool
	reconnectAttempt       int
	reconnectTimer         *time.Timer
	reconnectScheduled     atomic.Bool
	everConnected          atomic.Bool
	userClosing            atomic.Bool
	reconnectingReplace    atomic.Bool

	ptyScreen          *terminal.Screen
	ptyInput           ptyInputEncoder
	ptySelection       terminalSelectionController
	ptyMouse           terminalMouseController
	ptyHandle          ui.Handle
	ptyFocusPending    bool
	ptyReady           bool
	ptyExited          bool
	ptyExitCode        int
	ptyError           string
	ptyDraft           string
	ptyActiveRequestID string
	ptyAgentID         string
	ptyCwd             string
	ptyConversationID  string
	ptyModel           string
	ptyEffort          string
	ptyDesiredCols     int
	ptyDesiredRows     int
	ptySentCols        int
	ptySentRows        int
	ptyResizeTimer     *time.Timer
	ptyResizeDelay     time.Duration

	chatScroll            ui.ScrollState
	chatScrollTracker     uibridge.AgentStickyScrollTracker
	ptyScroll             ui.ScrollState
	chatScrollSeq         uint64
	chatScrollAppliedSeq  uint64
	chatForceScrollBottom bool
	scrollToMessageID     string
	activeTimelineMsgID   string
	ptyScrollSeq          uint64
	ptyScrollAppliedSeq   uint64

	cockpit *agentCockpitState
	crew    *agentCrewState

	sendFn func(protocol.AgentMessage) error
}

func newSessionAgentState() *sessionAgentState {
	return &sessionAgentState{
		ptyScreen:             terminal.NewScreen(protocol.TerminalDefaultCols, protocol.TerminalDefaultRows),
		ptyMouse:              terminalMouseController{downButton: -1},
		discardedRuns:         make(map[string]struct{}),
		backgroundRuns:        make(map[string]*agentDetachedRun),
		unreadDoneConvs:       make(map[string]bool),
		selectedModelByAgent:  make(map[string]string),
		selectedEffortByAgent: make(map[string]string),
		sidebarOpen:           true,
		sidebarHideEmpty:      true,
		archiveFilter:         "active",
		overviewOpen:          true,
		sidebarCollapsed:      make(map[string]bool),
		sidebarShowAll:        make(map[string]bool),
		cockpit:               newAgentCockpitState(),
		crew:                  newAgentCrewState(),
	}
}

func newSessionAgentStateForKind(kind string) *sessionAgentState {
	as := newSessionAgentState()
	if protocol.NormalizeSessionKind(kind) == protocol.SessionKindAgent {
		as.active.Store(true)
	}
	return as
}

func newSessionAudioPlayers(kind string) (audio.Player, audio.Player) {
	norm := protocol.NormalizeSessionKind(kind)
	if norm == protocol.SessionKindAgent || norm == protocol.SessionKindShell || norm == protocol.SessionKindFiles {
		return nil, nil
	}
	return audio.NewPlayer(), audio.NewPlayer()
}

func (cs *controllerSession) initDesktopBitmap() {
	if cs != nil && !cs.isNonDesktopMode() {
		cs.bitmap = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1280, 720)))
	}
}

func (cs *controllerSession) ensureAgentState() *sessionAgentState {
	if cs == nil {
		return nil
	}
	if cs.agent == nil {
		cs.agent = newSessionAgentState()
	}
	return cs.agent
}

func (cs *controllerSession) isAgentMode() bool {
	return cs != nil && cs.agent != nil && cs.agent.active.Load()
}

func (cs *controllerSession) isAgentReady() bool {
	return cs != nil && cs.agent != nil && cs.agent.active.Load() && cs.agent.ready.Load()
}

func (cs *controllerSession) sessionKind() string {
	if cs.isAgentMode() {
		return protocol.SessionKindAgent
	}
	if cs.isShellMode() {
		return protocol.SessionKindShell
	}
	if cs.isFilesMode() {
		return protocol.SessionKindFiles
	}
	return protocol.SessionKindDesktop
}

func (cs *controllerSession) isNonDesktopMode() bool {
	return cs.isAgentMode() || cs.isShellMode() || cs.isFilesMode()
}

func (cs *controllerSession) enableAgentMode() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.active.Store(true)
	cs.permissionsMu.Lock()
	cs.permissions = protocol.AgentOnlyPermissions()
	cs.permissionsMu.Unlock()
	cs.audioSystemOn.Store(false)
	cs.audioMicOn.Store(false)
	cs.clipboardSyncEnabled.Store(false)
	cs.scheduleAgentCatalogFallback()
}

func sessionKindFromIndex(idx int) string {
	switch idx {
	case 1:
		return protocol.SessionKindAgent
	case 2:
		return protocol.SessionKindShell
	case 3:
		return protocol.SessionKindFiles
	default:
		return protocol.SessionKindDesktop
	}
}

func (a *app) selectedSessionKind() string {
	if a == nil {
		return protocol.SessionKindDesktop
	}
	return sessionKindFromIndex(a.connectSessionKind)
}

func (a *app) selectedQuickConnectSessionKind() string {
	if a == nil {
		return protocol.SessionKindDesktop
	}
	return sessionKindFromIndex(a.quickConnectSessionKind)
}

func (cs *controllerSession) applySessionKindToRequest(kind string, req *protocol.SessionRequestPayload) {
	if cs == nil || req == nil {
		return
	}
	switch protocol.NormalizeSessionKind(kind) {
	case protocol.SessionKindAgent:
		cs.enableAgentMode()
		req.SessionKind = protocol.SessionKindAgent
		req.VideoCodecs = nil
		req.VideoCodec = ""
		req.MonitorIndex = nil
		perms := protocol.AgentOnlyPermissions()
		req.RequestedPermissions = &perms
	case protocol.SessionKindShell:
		cs.enableShellMode("")
		req.SessionKind = protocol.SessionKindShell
		req.VideoCodecs = nil
		req.VideoCodec = ""
		req.MonitorIndex = nil
		perms := protocol.ShellOnlyPermissions()
		req.RequestedPermissions = &perms
	case protocol.SessionKindFiles:
		cs.enableFilesMode()
		req.SessionKind = protocol.SessionKindFiles
		req.VideoCodecs = nil
		req.VideoCodec = ""
		req.MonitorIndex = nil
		perms := protocol.FilesOnlyPermissions()
		req.RequestedPermissions = &perms
	}
}

// applySessionAcceptPayload applies host accept mode and returns false when an
// older host ignores a requested Agent CLI or Remote Shell session.
func (cs *controllerSession) applySessionAcceptPayload(payload protocol.SessionAcceptPayload) bool {
	if cs == nil {
		return false
	}
	acceptedKind := protocol.NormalizeSessionKind(payload.SessionKind)
	if cs.isAgentMode() {
		if acceptedKind != protocol.SessionKindAgent {
			cs.failActiveSession(
				tr("Remote host needs an update to support Remote AI Agent."),
				tr("AI Agent unsupported"),
			)
			return false
		}
		cs.enableAgentMode()
		return true
	}
	if cs.isShellMode() {
		if acceptedKind != protocol.SessionKindShell {
			cs.failActiveSession(
				tr("Remote host needs an update to support Remote Shell."),
				tr("Remote Shell unsupported"),
			)
			return false
		}
		cs.enableShellMode("")
		return true
	}
	if cs.isFilesMode() {
		if acceptedKind != protocol.SessionKindFiles {
			cs.failActiveSession(
				tr("Remote host needs an update to support standalone File Transfer."),
				tr("File Transfer unsupported"),
			)
			return false
		}
		cs.enableFilesMode()
		return true
	}
	if acceptedKind == protocol.SessionKindAgent {
		cs.enableAgentMode()
		return true
	}
	if acceptedKind == protocol.SessionKindShell {
		cs.enableShellMode("")
		return true
	}
	if acceptedKind == protocol.SessionKindFiles {
		cs.enableFilesMode()
		return true
	}
	if payload.Headless {
		cs.enableHeadlessMode("")
	}
	return true
}

func (cs *controllerSession) applyConnectedStatus() {
	if cs == nil || cs.app == nil || !cs.app.hasSession(cs) {
		return
	}
	if cs.isAgentMode() {
		if !cs.isAgentReady() {
			cs.status = tr("Connected; loading remote AI Agent catalog…")
		}
		return
	}
	if cs.isFilesMode() {
		if !cs.isFilesReady() {
			cs.status = tr("Connected; loading remote files…")
		}
		return
	}
	if cs.isHeadlessMode() || cs.isShellMode() {
		if !cs.isHeadlessReady() {
			cs.status = tr("Connected; starting remote shell…")
		}
		return
	}
	if !strings.Contains(cs.status, "fps") {
		cs.status = "Connected; waiting for screen…"
	}
}

func (cs *controllerSession) bindAgentChannel() {
	if cs == nil || cs.channels.Agent == nil {
		return
	}
	dc := cs.channels.Agent
	dc.OnOpen(func() {
		if cs.isAgentMode() {
			// Host pushes the initial catalog on DataChannel open; wait briefly
			// before issuing a fallback request to avoid duplicate scans.
			cs.scheduleAgentCatalogFallback()
		}
	})
	dc.OnClose(func() {
		cs.handleAgentChannelClosed()
	})
	dc.OnMessage(func(msg webrtc.DataChannelMessage) {
		cs.handleAgentMessage(msg.Data)
	})
}

func (cs *controllerSession) handleAgentChannelClosed() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.ptyOpenSent.Store(false)
	as.catalogReqSent.Store(false)
	as.mu.Lock()
	if as.catalogFallbackTimer != nil {
		as.catalogFallbackTimer.Stop()
		as.catalogFallbackTimer = nil
	}
	if as.ptyResizeTimer != nil {
		as.ptyResizeTimer.Stop()
		as.ptyResizeTimer = nil
	}
	as.ptyReady = false
	as.ptyActiveRequestID = ""
	if !as.userClosing.Load() && (as.activeRunID != "" || as.everConnected.Load() || as.catalogLoaded) {
		as.statusBanner = tr("Reconnecting to remote host — background task continues running…")
	}
	for _, att := range as.pendingAttachments {
		if att.uploading {
			att.uploading = false
			att.ready = false
			if att.errText == "" {
				att.errText = tr("Agent channel is not open. Wait for the connection to recover or reconnect.")
			}
		}
	}
	as.mu.Unlock()
	if !cs.closed.Load() {
		cs.updateSessionUI(func() {})
	}
}

func (cs *controllerSession) cleanupAgentTimers() {
	if cs == nil || cs.agent == nil {
		return
	}
	as := cs.agent
	as.mu.Lock()
	if as.catalogFallbackTimer != nil {
		as.catalogFallbackTimer.Stop()
		as.catalogFallbackTimer = nil
	}
	if as.ptyResizeTimer != nil {
		as.ptyResizeTimer.Stop()
		as.ptyResizeTimer = nil
	}
	if as.userClosing.Load() && as.reconnectTimer != nil {
		as.reconnectTimer.Stop()
		as.reconnectTimer = nil
	}
	if as.cockpit != nil {
		as.cockpit.clearConfirmLocked()
		as.cockpit.artifactsByID = make(map[string]*agentArtifactDownload)
		as.cockpit.latestSnapshot = nil
		as.cockpit.previewArtifactID = ""
	}
	as.stopElapsedTickerLocked()
	as.mu.Unlock()
}

func (as *sessionAgentState) stopElapsedTickerLocked() {
	if as == nil {
		return
	}
	as.cancelPendingUIRefreshLocked()
	if as.elapsedTickerStop != nil {
		close(as.elapsedTickerStop)
		as.elapsedTickerStop = nil
	}
}

func (cs *controllerSession) canTickAgentElapsedUILocked(as *sessionAgentState) bool {
	if cs == nil || cs.closed.Load() {
		return false
	}
	if as != nil && as.elapsedVisibleFn != nil {
		return as.elapsedVisibleFn()
	}
	if cs.app == nil {
		return false
	}
	win := cs.app.sessionWin.Load()
	if win == nil || win.IsDestroyed() || win.IsMinimized() || !cs.isActiveTab() {
		return false
	}
	return true
}

func (cs *controllerSession) startAgentElapsedTickerLocked(as *sessionAgentState) {
	if cs == nil || as == nil || as.elapsedTickerStop != nil || cs.closed.Load() {
		return
	}
	stopCh := make(chan struct{})
	as.elapsedTickerStop = stopCh
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				if cs.closed.Load() {
					return
				}
				as.mu.Lock()
				stillActive := (as.activeRunID != "" || as.hasStreamingHistoryLocked()) && as.elapsedTickerStop == stopCh
				if !stillActive {
					if as.elapsedTickerStop == stopCh {
						close(as.elapsedTickerStop)
						as.elapsedTickerStop = nil
					}
					as.mu.Unlock()
					return
				}
				canTick := cs.canTickAgentElapsedUILocked(as)
				hook := as.elapsedTickHook
				as.mu.Unlock()
				// Respect L-027: only refresh UI when the session window is active and not minimized.
				if canTick {
					if hook != nil {
						hook()
					}
					cs.updateSessionUI(func() {})
				}
			}
		}
	}()
}

func (cs *controllerSession) handleAgentModeControl(message protocol.ControlMessage) {
	if message.Enabled != nil && *message.Enabled {
		cs.enableAgentMode()
		cs.hideNativePresenter()
		cs.updateSessionUI(func() {
			if cs.status == "" || strings.Contains(cs.status, "waiting for screen") {
				cs.status = tr("Remote AI Agent")
			}
		})
	}
}

func (cs *controllerSession) agentChannelReady(sendFn func(protocol.AgentMessage) error) bool {
	if sendFn != nil {
		return true
	}
	return cs != nil && cs.channels.Agent != nil && cs.channels.Agent.ReadyState() == webrtc.DataChannelStateOpen
}

func (cs *controllerSession) validateAgentMsgWire(msg protocol.AgentMessage, sendFn func(protocol.AgentMessage) error) ([]byte, error) {
	wire, err := protocol.MarshalAgentMessage(msg)
	if err != nil {
		return nil, errors.New(tr("Message exceeds the maximum size (58 KiB). Shorten it and try again."))
	}
	if !cs.agentChannelReady(sendFn) {
		return nil, errors.New(tr("Agent channel is not open. Wait for the connection to recover or reconnect."))
	}
	return wire, nil
}

func (cs *controllerSession) sendAgentMsg(msg protocol.AgentMessage) error {
	as := cs.ensureAgentState()
	if as == nil {
		return errors.New(tr("Agent session is not initialized."))
	}
	as.mu.Lock()
	sendFn := as.sendFn
	as.mu.Unlock()
	wire, err := cs.validateAgentMsgWire(msg, sendFn)
	if err != nil {
		return err
	}
	if sendFn != nil {
		return sendFn(msg)
	}
	return cs.channels.Agent.SendText(string(wire))
}

func (cs *controllerSession) scheduleAgentCatalogFallback() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	sendFn := as.sendFn
	loaded := as.catalogLoaded
	if loaded || !cs.agentChannelReady(sendFn) {
		as.mu.Unlock()
		return
	}
	if as.catalogFallbackTimer != nil {
		as.mu.Unlock()
		return
	}
	as.catalogFallbackTimer = time.AfterFunc(agentCatalogFallbackDur, func() {
		if cs.closed.Load() {
			return
		}
		as.mu.Lock()
		as.catalogFallbackTimer = nil
		alreadyLoaded := as.catalogLoaded
		as.mu.Unlock()
		if !alreadyLoaded {
			cs.requestAgentCatalog()
		}
	})
	as.mu.Unlock()
}

func (cs *controllerSession) requestAgentCatalog() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	sendFn := as.sendFn
	as.mu.Unlock()
	if !cs.agentChannelReady(sendFn) {
		return
	}
	if !as.catalogReqSent.CompareAndSwap(false, true) {
		return
	}
	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgCatalog,
		RequestID: protocol.NewID(),
	}); err != nil {
		as.catalogReqSent.Store(false)
	}
}

func (cs *controllerSession) refreshAgentCatalog() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	as.statusBanner = tr("Refreshing remote AI Agent catalog…")
	as.errText = ""
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgCatalog,
		RequestID: protocol.NewID(),
		Refresh:   true,
	}); err != nil {
		as.mu.Lock()
		as.statusBanner = ""
		as.errText = err.Error()
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
	}
}

func (as *sessionAgentState) cancelPendingUIRefreshLocked() {
	if as == nil {
		return
	}
	as.refreshSeq++
	if as.refreshTimer != nil {
		as.refreshTimer.Stop()
		as.refreshTimer = nil
	}
	as.refreshPending.Store(false)
}

func (cs *controllerSession) scheduleAgentUIRefresh() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	if !as.refreshPending.CompareAndSwap(false, true) {
		return
	}
	as.mu.Lock()
	as.refreshSeq++
	seq := as.refreshSeq
	as.refreshTimer = time.AfterFunc(33*time.Millisecond, func() {
		as.mu.Lock()
		if as.refreshSeq != seq {
			as.mu.Unlock()
			return
		}
		as.refreshTimer = nil
		as.refreshPending.Store(false)
		as.mu.Unlock()
		if cs.closed.Load() {
			return
		}
		cs.updateSessionUI(func() {})
	})
	as.mu.Unlock()
}

func (cs *controllerSession) handleAgentMessage(raw []byte) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	msg, err := protocol.UnmarshalAgentMessage(raw)
	if err != nil {
		return
	}
	as.active.Store(true)

	switch msg.Type {
	case protocol.AgentMsgCatalog:
		cs.handleAgentCatalogWithRequest(msg.RequestID, msg.Catalog)
	case protocol.AgentMsgDirs:
		as.mu.Lock()
		if msg.RequestID != "" && as.dirReqID != "" && msg.RequestID != as.dirReqID {
			as.mu.Unlock()
			return
		}
		if strings.TrimSpace(msg.Cwd) != "" {
			as.browseDir = msg.Cwd
		}
		as.dirEntries = append([]protocol.AgentDirEntry(nil), msg.Dirs...)
		as.errText = ""
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
	case protocol.AgentMsgHistory:
		as.mu.Lock()
		if msg.RequestID != "" && (as.historyReqID == "" || msg.RequestID != as.historyReqID) {
			as.mu.Unlock()
			return
		}
		reqAgent := strings.ToLower(strings.TrimSpace(as.historyReqAgentID))
		if msg.RequestID != "" && msg.RequestID == as.historyReqID {
			as.historyReqID = ""
			as.historyReqAgentID = ""
		}
		if reqAgent == "" {
			as.recentSessions = append([]protocol.AgentHistoryItem(nil), msg.Sessions...)
		} else {
			merged := make([]protocol.AgentHistoryItem, 0, len(as.recentSessions)+len(msg.Sessions))
			for _, existing := range as.recentSessions {
				if !strings.EqualFold(strings.TrimSpace(existing.AgentID), reqAgent) {
					merged = append(merged, existing)
				}
			}
			merged = append(merged, msg.Sessions...)
			as.recentSessions = merged
		}
		as.syncActiveConversationsIntoRecentSessionsLocked()
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
	case protocol.AgentMsgHistoryMessages:
		cs.handleAgentHistoryMessages(msg)
	case protocol.AgentMsgEvent:
		cs.handleAgentStreamEventMsg(msg)
	case protocol.AgentMsgPtyReady:
		var needResize bool
		var targetCols, targetRows int
		as.mu.Lock()
		if msg.RequestID != "" && as.ptyActiveRequestID != "" && msg.RequestID != as.ptyActiveRequestID {
			as.mu.Unlock()
			return
		}
		wasReady := as.ptyReady
		as.ptyReady = true
		if !wasReady {
			as.ptyFocusPending = true
		}
		as.ptyExited = false
		as.ptyError = ""
		if msg.Cols > 0 && msg.Rows > 0 {
			as.ptySentCols, as.ptySentRows = protocol.ClampTerminalSize(msg.Cols, msg.Rows)
		}
		if as.ptyDesiredCols > 0 && as.ptyDesiredRows > 0 &&
			(as.ptyDesiredCols != as.ptySentCols || as.ptyDesiredRows != as.ptySentRows) {
			needResize = true
			targetCols, targetRows = as.ptyDesiredCols, as.ptyDesiredRows
		}
		if strings.TrimSpace(msg.ConversationID) != "" {
			as.conversationID = strings.TrimSpace(msg.ConversationID)
		}
		as.mu.Unlock()
		as.ready.Store(true)
		if needResize {
			cs.scheduleAgentPtyResize(targetCols, targetRows)
		}
		cs.updateSessionUI(func() {})
	case protocol.AgentMsgPtyOutput:
		if !as.ptyOpenSent.Load() {
			return
		}
		as.mu.Lock()
		stale := msg.RequestID != "" && as.ptyActiveRequestID != "" && msg.RequestID != as.ptyActiveRequestID
		as.mu.Unlock()
		if stale {
			return
		}
		data, err := protocol.DecodeAgentPtyData(msg.Data)
		if err != nil || len(data) == 0 {
			return
		}
		as.ptyScreen.Write(data)
		as.mu.Lock()
		if !as.ptyReady {
			as.ptyFocusPending = true
		}
		as.ptyReady = true
		as.ptyScrollSeq++
		as.mu.Unlock()
		as.ready.Store(true)
		cs.scheduleAgentUIRefresh()
	case protocol.AgentMsgPtyExit:
		as.mu.Lock()
		if msg.RequestID != "" && as.ptyActiveRequestID != "" && msg.RequestID != as.ptyActiveRequestID {
			as.mu.Unlock()
			return
		}
		as.ptyReady = false
		as.ptyExited = true
		as.ptyExitCode = msg.ExitCode
		if as.ptyResizeTimer != nil {
			as.ptyResizeTimer.Stop()
			as.ptyResizeTimer = nil
		}
		as.ptyAgentID = ""
		as.ptyCwd = ""
		as.ptyConversationID = ""
		as.ptyModel = ""
		as.ptyEffort = ""
		as.ptyScrollSeq++
		as.mu.Unlock()
		as.ptyMouse.reset()
		as.ptyOpenSent.Store(false)
		as.ptyScreen.Write([]byte(fmt.Sprintf("\r\n[%s: %d]\r\n", tr("Agent exited"), msg.ExitCode)))
		cs.updateSessionUI(func() {})
	case protocol.AgentMsgUploadAck:
		cs.handleAgentUploadAck(msg)
	case protocol.AgentMsgError:
		cs.handleAgentErrorMsg(msg)
	default:
		cs.handleAgentCockpitMessage(msg)
	}
}

func (cs *controllerSession) handleAgentCatalog(cat *protocol.AgentCatalog) {
	cs.handleAgentCatalogWithRequest("", cat)
}

func (cs *controllerSession) handleAgentCatalogWithRequest(reqID string, cat *protocol.AgentCatalog) {
	as := cs.ensureAgentState()
	if as == nil || cat == nil {
		return
	}
	var cancelRunID string
	var openPTY bool
	var reopenPTY bool
	var closePTY bool
	var statusTitle string
	reqID = strings.TrimSpace(reqID)

	as.mu.Lock()
	cs.loadAgentSidebarPrefsLocked(as)
	if as.catalogFallbackTimer != nil {
		as.catalogFallbackTimer.Stop()
		as.catalogFallbackTimer = nil
	}
	wasCatalogLoaded := as.catalogLoaded
	wasReconnect := as.pendingReconnectResume
	prevActiveRunID := as.activeRunID
	prevActiveTaskID := as.ensureCockpitLocked().activeTaskID
	as.pendingReconnectResume = false
	as.reconnectAttempt = 0
	as.everConnected.Store(true)

	prevAgentID := as.selectedAgentID
	prevCwd := as.currentCwd
	prevViewMode := as.viewMode
	prevRoots := append([]string(nil), as.allowedRoots...)

	as.catalogLoaded = true
	as.catalogReqSent.Store(true)
	as.agents = append([]protocol.AgentDescriptor(nil), cat.Agents...)
	as.allowedRoots = append([]string(nil), cat.AllowedRoots...)
	as.discoveredWorkspaces = append([]protocol.AgentDiscoveredWorkspace(nil), cat.DiscoveredWorkspaces...)
	as.canManageRoots = cat.CanManageRoots
	as.recentSessions = mergeCatalogRecentSessions(cat.RecentSessions, as.recentSessions)
	cs.handleAgentCockpitCatalogLocked(cat)
	as.syncActiveConversationsIntoRecentSessionsLocked()
	as.errText = ""
	as.statusBanner = ""

	selected := findSelectableAgentDescriptor(as.agents, as.selectedAgentID)
	if selected == nil {
		selected = findSelectableAgentDescriptor(as.agents, cat.DefaultAgentID)
	}
	if selected == nil {
		for i := range as.agents {
			if agentDescriptorSelectable(as.agents[i]) {
				selected = &as.agents[i]
				break
			}
		}
	}
	if selected == nil && len(as.agents) > 0 {
		selected = &as.agents[0]
	}
	selectedSelectable := selected != nil && agentDescriptorSelectable(*selected)
	if selected != nil {
		prevMode := as.selectedMode
		if as.selectedAgentID != selected.ID {
			prevMode = ""
		}
		as.selectedAgentID = selected.ID
		as.selectedMode = resolveAgentMode(*selected, prevMode)
		statusTitle = selected.Name
	} else {
		as.selectedAgentID = ""
		as.selectedMode = ""
	}

	if len(as.allowedRoots) == 0 {
		if reqID != "" && as.pendingAuthorizeReqID != "" && reqID == as.pendingAuthorizeReqID {
			as.pendingAuthorizeCwd = ""
			as.pendingAuthorizeReqID = ""
		}
		as.currentCwd = ""
		as.browseDir = ""
		as.dirEntries = nil
	} else {
		reqMatched := reqID != "" && as.pendingAuthorizeReqID != "" && reqID == as.pendingAuthorizeReqID
		matched := matchAuthorizedRoot(as.pendingAuthorizeCwd, prevRoots, as.allowedRoots)
		if reqMatched || matched != "" {
			as.pendingAuthorizeCwd = ""
			as.pendingAuthorizeReqID = ""
			as.remoteRootDraft = ""
			as.dirPickerOpen = false
			if matched != "" {
				as.currentCwd = matched
				as.browseDir = matched
				as.dirEntries = nil
			}
		}
		if strings.TrimSpace(as.currentCwd) == "" || !uibridge.IsPathWithinAnyRoot(as.currentCwd, as.allowedRoots) {
			defCwd := strings.TrimSpace(cat.DefaultCwd)
			if defCwd != "" && uibridge.IsPathWithinAnyRoot(defCwd, as.allowedRoots) {
				as.currentCwd = defCwd
			} else {
				as.currentCwd = as.allowedRoots[0]
			}
		}
		if strings.TrimSpace(as.browseDir) != "" && !uibridge.IsPathWithinAnyRoot(as.browseDir, as.allowedRoots) {
			as.browseDir = as.currentCwd
			as.dirEntries = nil
		}
	}

	agentChanged := prevAgentID != "" && as.selectedAgentID != prevAgentID
	cwdChanged := prevCwd != "" && as.currentCwd != prevCwd
	lostSelection := !selectedSelectable || len(as.allowedRoots) == 0 || strings.TrimSpace(as.currentCwd) == ""
	policyRevoked := agentChanged || lostSelection || (cwdChanged && !uibridge.IsPathWithinAnyRoot(prevCwd, as.allowedRoots))
	var cancelUploads []string
	var refreshDiff, refreshGit, refreshWT, refreshCtx bool
	if agentChanged || cwdChanged || lostSelection {
		if policyRevoked {
			cancelRunID = as.discardActiveRunLocked()
		} else {
			nextAgent, nextCwd := as.selectedAgentID, as.currentCwd
			as.selectedAgentID, as.currentCwd = prevAgentID, prevCwd
			as.detachActiveRunForNavigationLocked()
			as.selectedAgentID, as.currentCwd = nextAgent, nextCwd
		}
		as.settleExternalLiveHistoryLocked()
		as.discardVisibleRunsLocked()
		as.messages = nil
		as.stopElapsedTickerLocked()
		as.clearQueueAndSteerLocked()
		as.externalInProgress = false
		as.activeWorktreePath = ""
		as.activeWorktreeBranch = ""
		as.conversationID = ""
		as.historyLoadReqID = ""
		as.historyLoading = false
		as.historyHasMore = false
		as.resetCrewNavigationLocked(false)
	}
	if cwdChanged || len(as.allowedRoots) == 0 {
		cancelUploads = cs.clearAgentPendingAttachmentsLocked()
		refreshDiff, refreshGit, refreshWT, refreshCtx = as.resetWorkspaceScopedCockpitLocked()
	}

	if selected != nil && selectedSelectable && strings.TrimSpace(as.currentCwd) != "" {
		if !selected.SupportsStream && selected.SupportsPty {
			as.viewMode = 1
			if (prevViewMode == 1 || as.ptyOpenSent.Load()) && (agentChanged || cwdChanged) {
				reopenPTY = true
			} else if !as.ptyOpenSent.Load() {
				openPTY = true
			}
		} else if as.viewMode == 1 && !selected.SupportsPty && selected.SupportsStream {
			as.viewMode = 0
			closePTY = true
		} else if as.viewMode == 1 && (agentChanged || cwdChanged) {
			reopenPTY = true
		} else if as.viewMode == 1 && selected.SupportsPty && !as.ptyOpenSent.Load() {
			openPTY = true
		} else if (agentChanged || cwdChanged) && as.ptyOpenSent.Load() {
			closePTY = true
		}
	} else if as.viewMode == 1 || as.ptyOpenSent.Load() || as.ptyReady {
		closePTY = true
	}
	needArchiveHistory := as.archiveFilter == "archived" || as.archiveFilter == "all"
	as.mu.Unlock()

	as.ready.Store(true)
	cs.sendCancelUploads(cancelUploads)
	if cancelRunID != "" {
		_ = cs.sendAgentMsg(protocol.AgentMessage{Type: protocol.AgentMsgCancel, RunID: cancelRunID})
	}
	if closePTY {
		cs.closeAgentPTY()
	} else if reopenPTY {
		cs.restartAgentPTY()
	} else if openPTY {
		cs.openAgentPTY()
	}
	if needArchiveHistory {
		cs.requestAgentHistoryForCurrent()
	}
	cs.reconcileAgentCatalogPostLoad(cat, wasReconnect, wasCatalogLoaded, prevActiveRunID, prevActiveTaskID)
	cs.refreshOpenWorkspaceCockpit(refreshDiff, refreshGit, refreshWT, refreshCtx)
	cs.updateSessionUI(func() {
		if statusTitle != "" {
			cs.status = "AI Agent · " + statusTitle
		} else {
			cs.status = tr("Remote AI Agent")
		}
	})
}

func isTransientAgentPtyErrorCode(code string) bool {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "pty_backpressure", "pty_input_backpressure", "pty_resize_failed", "invalid_pty_input":
		return true
	default:
		return false
	}
}

func isFatalAgentPtyErrorCode(code string) bool {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "pty_not_active", "pty_not_supported", "pty_failed", "pty_open_failed",
		"agent_not_allowed", "workspace_not_allowed", "no_allowed_roots",
		"disabled", "policy_error", "no_active_console_user":
		return true
	default:
		return false
	}
}

func (cs *controllerSession) handleAgentErrorMsg(msg protocol.AgentMessage) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	errText := localizeAgentUploadErrorCode(msg.ErrorCode, msg.Error)
	if errText == "" {
		errText = tr("Remote AI Agent reported an error.")
	}
	targetRunID := strings.TrimSpace(msg.RunID)
	reqID := strings.TrimSpace(msg.RequestID)
	as.mu.Lock()
	if targetRunID != "" && as.isRunDiscardedLocked(targetRunID) {
		as.markBackgroundRunFinishedLocked(targetRunID)
		as.mu.Unlock()
		return
	}
	if strings.HasPrefix(reqID, "tsub-") && strings.EqualFold(strings.TrimSpace(msg.ErrorCode), "invalid_message") {
		as.mu.Unlock()
		return
	}
	if reqID != "" && as.historyLoadReqID != "" && reqID == as.historyLoadReqID {
		as.historyLoadReqID = ""
		as.historyLoading = false
		if strings.EqualFold(strings.TrimSpace(msg.ErrorCode), "invalid_message") {
			// Older remote hosts do not recognize history_load yet; keep resume banner intact silently.
			as.mu.Unlock()
			return
		}
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return
	}
	matchedRunMsg := false
	if uploadID := strings.TrimSpace(msg.UploadID); uploadID != "" {
		ck := as.ensureCockpitLocked()
		for i, att := range as.pendingAttachments {
			if att.id == uploadID {
				if att.hostPath != "" && ck.hostPickerOpen {
					att.cancelled = true
					as.pendingAttachments = append(as.pendingAttachments[:i], as.pendingAttachments[i+1:]...)
					ck.hostPickerErr = localizeHostFilePickerError(msg.ErrorCode, errText)
					matchedRunMsg = true
				} else {
					att.uploading = false
					att.ready = false
					att.errText = errText
				}
				break
			}
		}
	}
	if targetRunID != "" {
		if cs.handleArenaRunErrorLocked(as, targetRunID, errText) {
			as.mu.Unlock()
			cs.updateSessionUI(func() {})
			return
		}
		if m := as.findMessageByRunLocked(targetRunID); m != nil {
			m.streaming = false
			m.errorText = errText
			settleRunningToolsLocked(m, "error")
			matchedRunMsg = true
		}
		if targetRunID == as.activeRunID {
			as.activeRunID = ""
		}
	}
	var cockpitFollowup *protocol.AgentMessage
	if !matchedRunMsg {
		handled, followup := cs.handleAgentCockpitErrorLocked(msg)
		if handled {
			matchedRunMsg = true
			cockpitFollowup = followup
		}
	}
	if !matchedRunMsg {
		as.errText = errText
	}
	as.statusBanner = ""
	if targetRunID == "" && (reqID == "" || as.pendingAuthorizeReqID == "" || reqID == as.pendingAuthorizeReqID) {
		as.pendingAuthorizeCwd = ""
		as.pendingAuthorizeReqID = ""
	}
	if (as.viewMode == 1 || (reqID != "" && reqID == as.ptyActiveRequestID)) && targetRunID == "" {
		errCode := strings.ToLower(strings.TrimSpace(msg.ErrorCode))
		isTransient := isTransientAgentPtyErrorCode(errCode)
		isFatal := (reqID != "" && reqID == as.ptyActiveRequestID && !as.ptyReady) ||
			(!as.ptyReady && as.ptyOpenSent.Load() && reqID == "" && !isTransient) ||
			isFatalAgentPtyErrorCode(errCode)
		if isFatal {
			as.ptyError = errText
			as.ptyReady = false
			as.ptyActiveRequestID = ""
			as.ptyAgentID = ""
			as.ptyCwd = ""
			as.ptyConversationID = ""
			as.ptyModel = ""
			as.ptyEffort = ""
			as.ptyOpenSent.Store(false)
			as.ptyMouse.reset()
			if as.ptyResizeTimer != nil {
				as.ptyResizeTimer.Stop()
				as.ptyResizeTimer = nil
			}
		} else if isTransient || (reqID != "" && reqID == as.ptyActiveRequestID) {
			as.ptyError = errText
		}
	}
	as.mu.Unlock()
	if cockpitFollowup != nil {
		if err := cs.sendAgentMsg(*cockpitFollowup); err != nil {
			as.mu.Lock()
			ck := as.ensureCockpitLocked()
			if ck.filePreviewResolveReqID == cockpitFollowup.RequestID {
				ck.filePreviewResolveReqID = ""
				ck.filePreviewLoading = false
				ck.filePreviewErr = err.Error()
			}
			as.mu.Unlock()
		}
	}
	as.ready.Store(true)
	cs.updateSessionUI(func() {})
}
