package agentapp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/winlock"
)

const (
	maxConcurrentAgentTasks    = 10
	maxRetainedAgentTasks      = 24
	maxTaskEventBuffer         = 512
	maxRegisteredArtifacts     = 256
	maxTaskErrorSummaryBytes   = 1024
	maxFinishedReplayToolBytes = 4096
)

type sessionAllowState struct {
	mu    sync.Mutex
	allow map[string]bool
}

type registeredArtifact struct {
	id             string
	cwd            string
	relPath        string
	ownerSessionID string
	externalGuest  bool
}

type deferredAttachmentCleanup struct {
	cwd   string
	files []string
	dirs  []string
}

var (
	errAgentTaskNotFound     = errors.New("agent task not found")
	errAgentTaskLimit        = errors.New("maximum concurrent background agent tasks reached")
	errAgentTaskIDBusy       = errors.New("agent task id is already active on the host")
	errAgentConversationBusy = errors.New("this conversation already has an active run in progress on the host")
)

type bufferedTaskEvent struct {
	seq   int64
	runID string
	agent string
	event protocol.AgentStreamEvent
}

type taskSubscriber struct {
	sessionID       string
	pushTaskUpdates bool
	sendFn          func(protocol.AgentMessage)

	deliverMu    sync.Mutex
	lastEventSeq int64
	detached     bool
}

func (sub *taskSubscriber) deliver(msg protocol.AgentMessage) bool {
	if sub == nil || sub.sendFn == nil {
		return false
	}
	sub.deliverMu.Lock()
	defer sub.deliverMu.Unlock()
	if sub.detached {
		return false
	}
	if msg.Type == protocol.AgentMsgEvent && !msg.Replay && msg.Seq > 0 {
		if msg.Seq <= sub.lastEventSeq {
			return true
		}
		sub.lastEventSeq = msg.Seq
	}
	sub.sendFn(msg)
	return true
}

func isAgentTaskActiveStatus(st string) bool {
	return st == protocol.AgentTaskStatusRunning ||
		st == protocol.AgentTaskStatusAwaitingApproval ||
		st == protocol.AgentTaskStatusAwaitingInput
}

type managedAgentTask struct {
	mu                  sync.Mutex
	summary             protocol.AgentTaskSummary
	prompt              string
	attachments         []protocol.AgentAttachment
	ownerSessionID      string
	externalGuest       bool
	cancelling          bool
	cancel              context.CancelFunc
	broker              *agentcli.ApprovalBroker
	questionBroker      *agentcli.QuestionBroker
	events              []bufferedTaskEvent
	truncated           bool
	lastSummaryTxt      string
	lastError           string
	onInteractiveChange func(*protocol.AgentApprovalRequest, *protocol.AgentQuestionRequest)
	subs                map[string]*taskSubscriber
}

type agentTaskManager struct {
	mu                sync.Mutex
	tasks             map[string]*managedAgentTask
	checkpoints       *agentcli.CheckpointStore
	sessionAllows     map[string]*sessionAllowState
	detachedSessions  map[string]bool
	artifacts         map[string]registeredArtifact
	artifactOrder     []string
	deferredUploads   []deferredAttachmentCleanup
	persistPath       string
	persistSeq        uint64
	persistMu         sync.Mutex
	persistedSeq      uint64
	closed            bool
	onOwnerTaskUpdate func(task *managedAgentTask, sum protocol.AgentTaskSummary, alreadyNotified map[string]bool)
}

func newAgentTaskManager(persistPath string) *agentTaskManager {
	m := &agentTaskManager{
		tasks:            make(map[string]*managedAgentTask),
		checkpoints:      agentcli.NewCheckpointStore(),
		sessionAllows:    make(map[string]*sessionAllowState),
		detachedSessions: make(map[string]bool),
		artifacts:        make(map[string]registeredArtifact),
		persistPath:      strings.TrimSpace(persistPath),
	}
	m.loadPersisted()
	return m
}

func (a *agent) effectiveAgentTasksPath() string {
	hist := a.effectiveAgentHistoryPath()
	if strings.TrimSpace(hist) == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(hist), "agent-cli-tasks.json")
}

func (a *agent) backgroundContext() context.Context {
	if a == nil {
		return context.Background()
	}
	a.agentTaskMu.Lock()
	defer a.agentTaskMu.Unlock()
	if a.agentBgCtx == nil {
		a.agentBgCtx, a.agentBgCancel = context.WithCancel(context.Background())
	}
	return a.agentBgCtx
}

func (a *agent) ensureAgentTaskManager() *agentTaskManager {
	if a == nil {
		return nil
	}
	a.agentTaskMu.Lock()
	defer a.agentTaskMu.Unlock()
	if a.agentTasks == nil {
		mgr := newAgentTaskManager(a.effectiveAgentTasksPath())
		mgr.onOwnerTaskUpdate = func(task *managedAgentTask, sum protocol.AgentTaskSummary, alreadyNotified map[string]bool) {
			a.broadcastOwnerTaskUpdate(nil, task, sum, alreadyNotified)
		}
		a.agentTasks = mgr
	}
	return a.agentTasks
}

func (a *agent) shutdownAgentTaskManager() {
	if a == nil {
		return
	}
	a.purgeAllParkedPTYs()
	a.shutdownAgentCrewManager()
	a.agentTaskMu.Lock()
	mgr := a.agentTasks
	cancel := a.agentBgCancel
	a.agentTasks = nil
	a.agentBgCtx = nil
	a.agentBgCancel = nil
	a.agentTaskMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if mgr != nil {
		mgr.Shutdown()
	}
}

func (m *agentTaskManager) loadPersisted() {
	if m == nil || m.persistPath == "" {
		return
	}
	var loaded []protocol.AgentTaskSummary
	_ = agentcli.WithActiveConsoleUserFS(func() error {
		if err := winlock.RejectReparsePointPath(m.persistPath); err != nil {
			return err
		}
		raw, err := os.ReadFile(m.persistPath)
		if err != nil {
			return err
		}
		return json.Unmarshal(raw, &loaded)
	})
	now := time.Now().UTC().Unix()
	for _, sum := range loaded {
		if sum.TaskID == "" {
			continue
		}
		if isAgentTaskActiveStatus(sum.Status) {
			sum.Status = protocol.AgentTaskStatusCancelled
			if sum.Error == "" {
				sum.Error = "Host restarted while task was in progress."
			}
			sum.UpdatedAt = now
		}
		sum.Title = agentcli.SanitizeConversationTitle(sum.Title, sum.ConversationID)
		sum.Error = clampTaskErrorSummary(sum.Error)
		m.tasks[sum.TaskID] = &managedAgentTask{
			summary:        sum,
			broker:         agentcli.NewApprovalBroker(),
			questionBroker: agentcli.NewQuestionBroker(),
			subs:           make(map[string]*taskSubscriber),
		}
	}
}

func clampTaskErrorSummary(raw string) string {
	return truncateUTF8String(strings.TrimSpace(raw), maxTaskErrorSummaryBytes)
}

func (m *agentTaskManager) snapshotPersistableLocked() ([]protocol.AgentTaskSummary, uint64, bool) {
	if m == nil || m.persistPath == "" {
		return nil, 0, false
	}
	out := make([]protocol.AgentTaskSummary, 0, len(m.tasks))
	for _, t := range m.tasks {
		t.mu.Lock()
		if !t.externalGuest {
			sum := t.summary
			sum.Title = agentcli.SanitizeConversationTitle(sum.Title, sum.ConversationID)
			sum.Error = clampTaskErrorSummary(sum.Error)
			sum.PendingApproval = nil
			sum.PendingQuestion = nil
			out = append(out, sum)
		}
		t.mu.Unlock()
	}
	m.persistSeq++
	return out, m.persistSeq, true
}

func (m *agentTaskManager) persist() {
	if m == nil || m.persistPath == "" {
		return
	}
	m.mu.Lock()
	snapshot, seq, ok := m.snapshotPersistableLocked()
	m.mu.Unlock()
	if ok {
		m.writePersistedSnapshot(snapshot, seq)
	}
}

func (m *agentTaskManager) writePersistedSnapshot(out []protocol.AgentTaskSummary, seq uint64) {
	if m == nil || m.persistPath == "" || seq == 0 {
		return
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt > out[j].UpdatedAt
	})
	if len(out) > maxRetainedAgentTasks {
		out = out[:maxRetainedAgentTasks]
	}
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return
	}
	data = append(data, '\n')
	path := m.persistPath

	m.persistMu.Lock()
	defer m.persistMu.Unlock()
	if seq < m.persistedSeq {
		return
	}
	writeErr := agentcli.WithActiveConsoleUserFS(func() error {
		if err := winlock.RejectReparsePointPath(path); err != nil {
			return err
		}
		dir := filepath.Dir(path)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		f, err := os.CreateTemp(dir, ".agent-cli-tasks-*.tmp")
		if err != nil {
			return err
		}
		tmp := f.Name()
		cleanupTmp := true
		defer func() {
			if cleanupTmp {
				_ = os.Remove(tmp)
			}
		}()
		_ = f.Chmod(0o600)
		if _, err := f.Write(data); err != nil {
			_ = f.Close()
			return err
		}
		if err := f.Sync(); err != nil {
			_ = f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		var renameErr error
		backoff := 5 * time.Millisecond
		for attempt := 0; attempt < 5; attempt++ {
			if err := winlock.RejectReparsePointPath(path); err != nil {
				return err
			}
			renameErr = os.Rename(tmp, path)
			if renameErr == nil {
				cleanupTmp = false
				return nil
			}
			if attempt < 4 {
				time.Sleep(backoff)
				backoff *= 2
			}
		}
		return renameErr
	})
	if writeErr == nil && seq > m.persistedSeq {
		m.persistedSeq = seq
	}
}

func (m *agentTaskManager) Shutdown() {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.closed = true
	var cancels []context.CancelFunc
	for _, t := range m.tasks {
		t.mu.Lock()
		if t.cancel != nil {
			cancels = append(cancels, t.cancel)
		}
		clear(t.subs)
		t.mu.Unlock()
	}
	deferred := m.deferredUploads
	m.deferredUploads = nil
	m.mu.Unlock()
	for _, c := range cancels {
		c()
	}
	removeDeferredAttachments(deferred)
}

func (m *agentTaskManager) CreateTask(
	parentCtx context.Context,
	taskID, runID, agentID, agentName, cwd, convID, title, mode, approvalPolicy, ownerSessionID string,
	externalGuest bool,
) (*managedAgentTask, context.Context, error) {
	if m == nil {
		return nil, nil, errors.New("task manager unavailable")
	}
	taskID = strings.TrimSpace(taskID)
	runID = strings.TrimSpace(runID)
	if runID == "" {
		runID = taskID
	}
	if taskID == "" {
		taskID = runID
	}
	if taskID == "" {
		return nil, nil, errors.New("task_id is required")
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, nil, errors.New("task manager closed")
	}
	if existing, exists := m.tasks[taskID]; exists && existing != nil {
		existing.mu.Lock()
		exActive := isAgentTaskActiveStatus(existing.summary.Status)
		exOwnerOnly := !existing.externalGuest
		existing.mu.Unlock()
		if exActive || (externalGuest && exOwnerOnly) {
			m.mu.Unlock()
			return nil, nil, errAgentTaskIDBusy
		}
	}
	normAgentID := strings.TrimSpace(agentID)
	normConvID := strings.TrimSpace(convID)
	runningCount := 0
	totalLiveCount := 0
	for _, t := range m.tasks {
		t.mu.Lock()
		st := t.summary.Status
		cancelling := t.cancelling
		tAgent := strings.TrimSpace(t.summary.AgentID)
		tConv := strings.TrimSpace(t.summary.ConversationID)
		t.mu.Unlock()
		if isAgentTaskActiveStatus(st) {
			totalLiveCount++
			if !cancelling {
				if normConvID != "" && tConv == normConvID && strings.EqualFold(tAgent, normAgentID) {
					m.mu.Unlock()
					return nil, nil, errAgentConversationBusy
				}
				runningCount++
			}
		}
	}
	if runningCount >= maxConcurrentAgentTasks || totalLiveCount >= maxConcurrentAgentTasks*2 {
		m.mu.Unlock()
		return nil, nil, errAgentTaskLimit
	}
	// Evict oldest finished tasks if over retention cap (unless overwriting a finished same-ID task).
	if _, exists := m.tasks[taskID]; !exists && len(m.tasks) >= maxRetainedAgentTasks {
		m.evictOldestFinishedLocked()
	}
	now := time.Now().UTC().Unix()
	cleanTitle := agentcli.SanitizeConversationTitle(title, convID)
	ctx, cancel := context.WithCancel(parentCtx)
	allowKey := ownerSessionID
	if !externalGuest && allowKey == "" {
		allowKey = "owner"
	}
	delete(m.detachedSessions, allowKey)
	allowState, ok := m.sessionAllows[allowKey]
	if !ok {
		allowState = &sessionAllowState{allow: make(map[string]bool)}
		m.sessionAllows[allowKey] = allowState
	}
	t := &managedAgentTask{
		summary: protocol.AgentTaskSummary{
			TaskID:         taskID,
			RunID:          runID,
			AgentID:        agentID,
			AgentName:      agentName,
			Cwd:            cwd,
			ConversationID: convID,
			Title:          cleanTitle,
			Status:         protocol.AgentTaskStatusRunning,
			Mode:           mode,
			ApprovalPolicy: protocol.NormalizeAgentApprovalPolicy(approvalPolicy),
			CreatedAt:      now,
			UpdatedAt:      now,
		},
		ownerSessionID: ownerSessionID,
		externalGuest:  externalGuest,
		cancel:         cancel,
		broker:         agentcli.NewApprovalBrokerWithSessionAllow(&allowState.mu, allowState.allow),
		questionBroker: agentcli.NewQuestionBroker(),
		subs:           make(map[string]*taskSubscriber),
	}
	m.tasks[taskID] = t
	snapshot, seq, shouldPersist := m.snapshotPersistableLocked()
	m.mu.Unlock()
	if shouldPersist {
		m.writePersistedSnapshot(snapshot, seq)
	}
	return t, ctx, nil
}

func (m *agentTaskManager) AvailableSlots() int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0
	}
	active := 0
	for _, t := range m.tasks {
		t.mu.Lock()
		st := t.summary.Status
		cancelling := t.cancelling
		t.mu.Unlock()
		if isAgentTaskActiveStatus(st) && !cancelling {
			active++
		}
	}
	if active >= maxConcurrentAgentTasks {
		return 0
	}
	return maxConcurrentAgentTasks - active
}

func agentWorkspacesOverlapInSameWorktree(a, b string) bool {
	ca := strings.TrimSpace(a)
	cb := strings.TrimSpace(b)
	if ca == "" || cb == "" {
		return false
	}
	if agentPathsEqual(ca, cb) {
		return true
	}
	if rel, ok := relativePathWithinWorkspace(ca, cb); ok {
		if rel != agentcli.WorktreesDirName && !strings.HasPrefix(rel, agentcli.WorktreesDirName+"/") {
			return true
		}
	}
	if rel, ok := relativePathWithinWorkspace(cb, ca); ok {
		if rel != agentcli.WorktreesDirName && !strings.HasPrefix(rel, agentcli.WorktreesDirName+"/") {
			return true
		}
	}
	return false
}

func (m *agentTaskManager) HasActiveConversation(agentID, convID string) bool {
	return m.FindActiveTaskByConversation(agentID, convID) != nil
}

func (m *agentTaskManager) FindActiveTaskByConversation(agentID, convID string) *managedAgentTask {
	return m.FindActiveTaskByConversationForSession(agentID, convID, "", false)
}

func (m *agentTaskManager) FindActiveTaskByConversationForSession(
	agentID, convID, sessionID string,
	externalGuest bool,
) *managedAgentTask {
	if m == nil {
		return nil
	}
	normAgent := strings.TrimSpace(agentID)
	normConv := strings.TrimSpace(convID)
	if normConv == "" {
		return nil
	}
	m.mu.Lock()
	tasks := make([]*managedAgentTask, 0, len(m.tasks))
	for _, t := range m.tasks {
		tasks = append(tasks, t)
	}
	m.mu.Unlock()

	var best *managedAgentTask
	var bestUpdated int64
	var bestOwner bool
	for _, t := range tasks {
		t.mu.Lock()
		st := t.summary.Status
		cancelling := t.cancelling
		tAgent := strings.TrimSpace(t.summary.AgentID)
		tConv := strings.TrimSpace(t.summary.ConversationID)
		tUpdated := t.summary.UpdatedAt
		visible := !externalGuest || (t.externalGuest && t.ownerSessionID == sessionID)
		isOwnerTask := !t.externalGuest
		t.mu.Unlock()
		if !visible || cancelling || !isAgentTaskActiveStatus(st) {
			continue
		}
		if tConv != normConv || (normAgent != "" && !strings.EqualFold(tAgent, normAgent)) {
			continue
		}
		if best == nil || (isOwnerTask && !bestOwner) || (isOwnerTask == bestOwner && tUpdated >= bestUpdated) {
			best = t
			bestUpdated = tUpdated
			bestOwner = isOwnerTask
		}
	}
	return best
}

func (m *agentTaskManager) HasActiveTaskInWorkspace(realCwd string) bool {
	return m.HasActiveTaskInWorkspaceOrConv(realCwd, "")
}

func (m *agentTaskManager) HasActiveTaskInWorkspaceOrConv(realCwd, convID string) bool {
	if m == nil {
		return false
	}
	normCwd := strings.TrimSpace(realCwd)
	normConv := strings.TrimSpace(convID)
	m.mu.Lock()
	tasks := make([]*managedAgentTask, 0, len(m.tasks))
	for _, t := range m.tasks {
		tasks = append(tasks, t)
	}
	m.mu.Unlock()

	for _, t := range tasks {
		t.mu.Lock()
		st := t.summary.Status
		tCwd := strings.TrimSpace(t.summary.Cwd)
		tConv := strings.TrimSpace(t.summary.ConversationID)
		t.mu.Unlock()
		if !isAgentTaskActiveStatus(st) {
			continue
		}
		if normConv != "" && tConv == normConv {
			return true
		}
		if normCwd != "" && tCwd != "" && agentWorkspacesOverlapInSameWorktree(normCwd, tCwd) {
			return true
		}
	}
	return false
}

func (m *agentTaskManager) DeferAttachmentCleanup(cwd string, files, dirs []string) {
	if m == nil || (len(files) == 0 && len(dirs) == 0) {
		return
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		removeDeferredAttachments([]deferredAttachmentCleanup{{cwd: cwd, files: files, dirs: dirs}})
		return
	}
	m.deferredUploads = append(m.deferredUploads, deferredAttachmentCleanup{
		cwd:   cwd,
		files: append([]string(nil), files...),
		dirs:  append([]string(nil), dirs...),
	})
	m.mu.Unlock()
	m.drainDeferredAttachmentCleanups()
}

func (m *agentTaskManager) drainDeferredAttachmentCleanups() {
	if m == nil {
		return
	}
	m.mu.Lock()
	if len(m.deferredUploads) == 0 {
		m.mu.Unlock()
		return
	}
	var activeCwds []string
	for _, t := range m.tasks {
		t.mu.Lock()
		st := t.summary.Status
		tCwd := strings.TrimSpace(t.summary.Cwd)
		t.mu.Unlock()
		if isAgentTaskActiveStatus(st) && tCwd != "" {
			activeCwds = append(activeCwds, tCwd)
		}
	}
	var ready []deferredAttachmentCleanup
	keep := m.deferredUploads[:0]
	for _, item := range m.deferredUploads {
		busy := false
		for _, ac := range activeCwds {
			if agentWorkspacesOverlapInSameWorktree(item.cwd, ac) {
				busy = true
				break
			}
		}
		if busy {
			keep = append(keep, item)
		} else {
			ready = append(ready, item)
		}
	}
	if len(keep) == 0 {
		m.deferredUploads = nil
	} else {
		m.deferredUploads = keep
	}
	m.mu.Unlock()

	removeDeferredAttachments(ready)
}

func removeDeferredAttachments(items []deferredAttachmentCleanup) {
	if len(items) == 0 {
		return
	}
	_ = agentcli.WithActiveConsoleUserFS(func() error {
		for _, item := range items {
			for _, f := range item.files {
				if f != "" {
					_ = os.Remove(f)
				}
			}
			for _, d := range item.dirs {
				if d != "" {
					_ = os.Remove(d)
				}
			}
		}
		return nil
	})
}

func (m *agentTaskManager) evictOldestFinishedLocked() {
	var oldestID string
	var oldestTS int64
	for id, t := range m.tasks {
		t.mu.Lock()
		st := t.summary.Status
		ts := t.summary.UpdatedAt
		t.mu.Unlock()
		if isAgentTaskActiveStatus(st) {
			continue
		}
		if oldestID == "" || ts < oldestTS {
			oldestID = id
			oldestTS = ts
		}
	}
	if oldestID != "" {
		delete(m.tasks, oldestID)
	}
}

func (m *agentTaskManager) Get(taskID string) (*managedAgentTask, bool) {
	if m == nil || strings.TrimSpace(taskID) == "" {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tasks[strings.TrimSpace(taskID)]
	return t, ok
}

func (m *agentTaskManager) ListForSession(sessionID string, externalGuest bool) []protocol.AgentTaskSummary {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	tasks := make([]*managedAgentTask, 0, len(m.tasks))
	for _, t := range m.tasks {
		tasks = append(tasks, t)
	}
	m.mu.Unlock()

	var out []protocol.AgentTaskSummary
	for _, t := range tasks {
		t.mu.Lock()
		visible := !externalGuest || (t.externalGuest && t.ownerSessionID == sessionID)
		sum := t.summary
		t.mu.Unlock()
		if visible {
			out = append(out, sum)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt > out[j].UpdatedAt
	})
	return out
}

func (m *agentTaskManager) CancelTask(taskID, sessionID string, externalGuest bool) (protocol.AgentTaskSummary, error) {
	trimmed := strings.TrimSpace(taskID)
	if m == nil || trimmed == "" {
		return protocol.AgentTaskSummary{}, errAgentTaskNotFound
	}
	t, ok := m.Get(trimmed)
	if !ok {
		m.mu.Lock()
		for _, cand := range m.tasks {
			if cand == nil {
				continue
			}
			cand.mu.Lock()
			matchRun := strings.TrimSpace(cand.summary.RunID) == trimmed && isAgentTaskActiveStatus(cand.summary.Status)
			cand.mu.Unlock()
			if matchRun {
				t = cand
				ok = true
				break
			}
		}
		m.mu.Unlock()
	}
	if !ok {
		return protocol.AgentTaskSummary{}, errAgentTaskNotFound
	}
	t.mu.Lock()
	if externalGuest && (!t.externalGuest || t.ownerSessionID != sessionID) {
		t.mu.Unlock()
		return protocol.AgentTaskSummary{}, errAgentTaskNotFound
	}
	if isAgentTaskActiveStatus(t.summary.Status) {
		t.cancelling = true
	}
	cancel := t.cancel
	sum := t.summary
	t.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return sum, nil
}

func (m *agentTaskManager) CancelTasksForPolicyChange(policy agentcli.Policy, ownerAllowedRoots []string, disabledAgentID, removedRoot string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	tasks := make([]*managedAgentTask, 0, len(m.tasks))
	for _, t := range m.tasks {
		tasks = append(tasks, t)
	}
	m.mu.Unlock()

	normDisabled := strings.ToLower(strings.TrimSpace(disabledAgentID))
	var cancels []context.CancelFunc
	for _, t := range tasks {
		t.mu.Lock()
		st := t.summary.Status
		tAgent := strings.ToLower(strings.TrimSpace(t.summary.AgentID))
		tCwd := strings.TrimSpace(t.summary.Cwd)
		isGuest := t.externalGuest
		cancelFn := t.cancel
		if !isAgentTaskActiveStatus(st) || cancelFn == nil {
			t.mu.Unlock()
			continue
		}
		revoke := !policy.Enabled ||
			(isGuest && !policy.AllowExternalGuest) ||
			(normDisabled != "" && tAgent == normDisabled)
		if !revoke && tAgent != "" {
			if cfg, exists := policy.FindAgentConfig(tAgent); exists {
				if !cfg.Enabled {
					revoke = true
				}
			} else if !isBuiltInAgentID(tAgent) {
				revoke = true
			}
		}
		if !revoke && tCwd != "" && (removedRoot != "" || isGuest) {
			roots := ownerAllowedRoots
			if isGuest {
				roots = policy.AllowedRoots
			}
			if _, vErr := agentcli.ValidateWorkspaceDir(tCwd, roots); vErr != nil {
				revoke = true
			}
		}
		if revoke {
			t.cancelling = true
			cancels = append(cancels, cancelFn)
		}
		t.mu.Unlock()
	}
	for _, fn := range cancels {
		fn()
	}
}

func (m *agentTaskManager) pruneSessionAllowIfIdleLocked(sessionID string) {
	if m == nil || sessionID == "" || sessionID == "owner" {
		return
	}
	if !m.detachedSessions[sessionID] {
		return
	}
	for _, t := range m.tasks {
		t.mu.Lock()
		active := isAgentTaskActiveStatus(t.summary.Status) && t.ownerSessionID == sessionID
		t.mu.Unlock()
		if active {
			return
		}
	}
	delete(m.sessionAllows, sessionID)
	delete(m.detachedSessions, sessionID)
}

func (m *agentTaskManager) DeleteTask(taskID, sessionID string, externalGuest bool) error {
	m.mu.Lock()
	t, ok := m.tasks[strings.TrimSpace(taskID)]
	if !ok {
		m.mu.Unlock()
		return errAgentTaskNotFound
	}
	t.mu.Lock()
	if externalGuest && (!t.externalGuest || t.ownerSessionID != sessionID) {
		t.mu.Unlock()
		m.mu.Unlock()
		return errAgentTaskNotFound
	}
	if isAgentTaskActiveStatus(t.summary.Status) {
		t.cancelling = true
	}
	ownerSID := t.ownerSessionID
	cancel := t.cancel
	subs := make([]*taskSubscriber, 0, len(t.subs))
	for _, sub := range t.subs {
		subs = append(subs, sub)
	}
	clear(t.subs)
	t.mu.Unlock()
	delete(m.tasks, strings.TrimSpace(taskID))
	m.pruneSessionAllowIfIdleLocked(ownerSID)
	snapshot, seq, shouldPersist := m.snapshotPersistableLocked()
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	for _, sub := range subs {
		sub.deliverMu.Lock()
		sub.detached = true
		sub.deliverMu.Unlock()
	}
	if shouldPersist {
		m.writePersistedSnapshot(snapshot, seq)
	}
	m.drainDeferredAttachmentCleanups()
	return nil
}

func (m *agentTaskManager) DetachSession(sessionID string) {
	if m == nil || sessionID == "" {
		return
	}
	m.mu.Lock()
	m.detachedSessions[sessionID] = true
	tasks := make([]*managedAgentTask, 0, len(m.tasks))
	for _, t := range m.tasks {
		tasks = append(tasks, t)
	}
	m.mu.Unlock()

	var removed []*taskSubscriber
	for _, t := range tasks {
		t.mu.Lock()
		if sub, ok := t.subs[sessionID]; ok {
			delete(t.subs, sessionID)
			removed = append(removed, sub)
		}
		t.mu.Unlock()
	}
	for _, sub := range removed {
		sub.deliverMu.Lock()
		sub.detached = true
		sub.deliverMu.Unlock()
	}

	m.mu.Lock()
	m.pruneSessionAllowIfIdleLocked(sessionID)
	m.mu.Unlock()
}

func (m *agentTaskManager) RegisterArtifact(artID, realCwd, relPath, ownerSessionID string, externalGuest bool) {
	if m == nil || strings.TrimSpace(artID) == "" || strings.TrimSpace(relPath) == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.artifacts == nil {
		m.artifacts = make(map[string]registeredArtifact)
	}
	if _, exists := m.artifacts[artID]; !exists {
		if len(m.artifactOrder) >= maxRegisteredArtifacts {
			oldest := m.artifactOrder[0]
			m.artifactOrder = m.artifactOrder[1:]
			delete(m.artifacts, oldest)
		}
		m.artifactOrder = append(m.artifactOrder, artID)
	}
	m.artifacts[artID] = registeredArtifact{
		id:             artID,
		cwd:            realCwd,
		relPath:        relPath,
		ownerSessionID: ownerSessionID,
		externalGuest:  externalGuest,
	}
}

func (m *agentTaskManager) LookupArtifact(artID, realCwd, sessionID string, externalGuest bool) (string, bool) {
	if m == nil || strings.TrimSpace(artID) == "" {
		return "", false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	reg, ok := m.artifacts[strings.TrimSpace(artID)]
	if !ok || !agentPathsEqual(reg.cwd, realCwd) {
		return "", false
	}
	if externalGuest && (!reg.externalGuest || reg.ownerSessionID != sessionID) {
		return "", false
	}
	return reg.relPath, true
}

func (m *agentTaskManager) ResolveApproval(approvalID, decision, sessionID string, externalGuest bool) (protocol.AgentApprovalRequest, *managedAgentTask, error) {
	return m.ResolveApprovalOption(approvalID, decision, "", sessionID, externalGuest)
}

func (m *agentTaskManager) ResolveApprovalOption(approvalID, decision, optionID, sessionID string, externalGuest bool) (protocol.AgentApprovalRequest, *managedAgentTask, error) {
	if m == nil {
		return protocol.AgentApprovalRequest{}, nil, agentcli.ErrApprovalNotFound
	}
	m.mu.Lock()
	tasks := make([]*managedAgentTask, 0, len(m.tasks))
	for _, t := range m.tasks {
		tasks = append(tasks, t)
	}
	m.mu.Unlock()
	for _, t := range tasks {
		t.mu.Lock()
		visible := !externalGuest || (t.externalGuest && t.ownerSessionID == sessionID)
		broker := t.broker
		t.mu.Unlock()
		if !visible || broker == nil {
			continue
		}
		req, err := broker.ResolveOption(approvalID, decision, optionID)
		if err == nil {
			return req, t, nil
		}
	}
	return protocol.AgentApprovalRequest{}, nil, agentcli.ErrApprovalNotFound
}

func (m *agentTaskManager) ResolveQuestion(
	questionID string,
	answers []protocol.AgentQuestionAnswerItem,
	cancelled bool,
	sessionID string,
	externalGuest bool,
) (protocol.AgentQuestionRequest, *managedAgentTask, error) {
	if m == nil {
		return protocol.AgentQuestionRequest{}, nil, agentcli.ErrQuestionNotFound
	}
	m.mu.Lock()
	tasks := make([]*managedAgentTask, 0, len(m.tasks))
	for _, t := range m.tasks {
		tasks = append(tasks, t)
	}
	m.mu.Unlock()
	for _, t := range tasks {
		t.mu.Lock()
		visible := !externalGuest || (t.externalGuest && t.ownerSessionID == sessionID)
		qBroker := t.questionBroker
		t.mu.Unlock()
		if !visible || qBroker == nil {
			continue
		}
		req, err := qBroker.Resolve(questionID, answers, cancelled)
		if err == nil {
			return req, t, nil
		}
	}
	return protocol.AgentQuestionRequest{}, nil, agentcli.ErrQuestionNotFound
}

func (t *managedAgentTask) RequestInteractiveApproval(
	ctx context.Context,
	m *agentTaskManager,
	aprReq protocol.AgentApprovalRequest,
) (string, string, error) {
	var emittedReq protocol.AgentApprovalRequest
	dec, optID, err := t.broker.RequestWithOption(ctx, aprReq, func(req protocol.AgentApprovalRequest) {
		emittedReq = req
		t.UpdateStatus(m, protocol.AgentTaskStatusAwaitingApproval, "", &req)
		t.EmitEvent(m, protocol.AgentStreamEvent{
			Kind:     protocol.AgentEventApprovalRequest,
			Approval: &req,
		})
	})
	if err != nil && (errors.Is(err, agentcli.ErrApprovalTimeout) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
		resolved := emittedReq
		if resolved.ID == "" {
			resolved = aprReq
		}
		resolved.Decision = protocol.AgentApprovalDeny
		t.EmitEvent(m, protocol.AgentStreamEvent{
			Kind:     protocol.AgentEventApprovalResolved,
			Approval: &resolved,
		})
		if ctx.Err() == nil {
			t.UpdateStatus(m, protocol.AgentTaskStatusRunning, "", nil)
		}
	}
	return dec, optID, err
}

func (t *managedAgentTask) RequestInteractiveQuestion(
	ctx context.Context,
	m *agentTaskManager,
	qReq protocol.AgentQuestionRequest,
) ([]protocol.AgentQuestionAnswerItem, bool, error) {
	var emittedReq protocol.AgentQuestionRequest
	answers, cancelled, err := t.questionBroker.Request(ctx, qReq, func(req protocol.AgentQuestionRequest) {
		emittedReq = req
		t.UpdateQuestionStatus(m, protocol.AgentTaskStatusAwaitingInput, &req)
		t.EmitEvent(m, protocol.AgentStreamEvent{
			Kind:     protocol.AgentEventQuestionRequest,
			Question: &req,
		})
	})
	if err != nil && (errors.Is(err, agentcli.ErrQuestionTimeout) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
		resolved := emittedReq
		if resolved.ID == "" {
			resolved = qReq
		}
		resolved.Status = protocol.AgentQuestionStatusCancelled
		t.EmitEvent(m, protocol.AgentStreamEvent{
			Kind:     protocol.AgentEventQuestionResolved,
			Question: &resolved,
		})
		if ctx.Err() == nil {
			t.UpdateStatus(m, protocol.AgentTaskStatusRunning, "", nil)
		}
	}
	return answers, cancelled, err
}

func (t *managedAgentTask) AttachSubscriber(sessionID string, sinceSeq int64, pushUpdates bool, sendFn func(protocol.AgentMessage)) (protocol.AgentTaskSummary, []bufferedTaskEvent, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if sendFn != nil && sessionID != "" {
		t.subs[sessionID] = &taskSubscriber{
			sessionID:       sessionID,
			pushTaskUpdates: pushUpdates,
			sendFn:          sendFn,
			lastEventSeq:    t.summary.LastSeq,
		}
	}
	var replay []bufferedTaskEvent
	for _, ev := range t.events {
		if ev.seq > sinceSeq {
			replay = append(replay, ev)
		}
	}
	truncated := t.truncated && (len(t.events) == 0 || sinceSeq < t.events[0].seq-1)
	return t.summary, replay, truncated
}

// SubscribeAndReplay atomically registers sessionID as a live subscriber and
// flushes task_subscribed + all missed replay events under sub.deliverMu
// BEFORE any concurrent live EmitEvent or UpdateStatus frame can overtake
// replay delivery on that session.
func (t *managedAgentTask) SubscribeAndReplay(
	sessionID string,
	reqID string,
	sinceSeq int64,
	pushUpdates bool,
	isClosed func() bool,
	sendFn func(protocol.AgentMessage),
) {
	if t == nil || sendFn == nil {
		return
	}
	sub := &taskSubscriber{
		sessionID:       sessionID,
		pushTaskUpdates: pushUpdates,
		sendFn:          sendFn,
	}
	sub.deliverMu.Lock()
	defer sub.deliverMu.Unlock()

	t.mu.Lock()
	sum := t.summary
	sub.lastEventSeq = sum.LastSeq
	if sessionID != "" {
		if prev := t.subs[sessionID]; prev != nil {
			prev.detached = true
		}
		t.subs[sessionID] = sub
	}
	var replay []bufferedTaskEvent
	for _, ev := range t.events {
		if ev.seq > sinceSeq {
			replay = append(replay, ev)
		}
	}
	truncated := t.truncated && (len(t.events) == 0 || sinceSeq < t.events[0].seq-1)
	t.mu.Unlock()

	if isClosed != nil && isClosed() {
		sub.detached = true
		return
	}
	sendFn(protocol.AgentMessage{
		Type:      protocol.AgentMsgTaskSubscribed,
		RequestID: reqID,
		TaskID:    sum.TaskID,
		Task:      &sum,
		LastSeq:   sum.LastSeq,
		Truncated: truncated,
	})
	for _, ev := range replay {
		if isClosed != nil && isClosed() {
			sub.detached = true
			return
		}
		evCopy := ev.event
		sendFn(protocol.AgentMessage{
			Type:    protocol.AgentMsgEvent,
			TaskID:  sum.TaskID,
			RunID:   ev.runID,
			AgentID: ev.agent,
			Seq:     ev.seq,
			Replay:  true,
			Event:   &evCopy,
		})
	}
}

func (t *managedAgentTask) subscriberForSession(sessionID string) *taskSubscriber {
	if t == nil || sessionID == "" {
		return nil
	}
	t.mu.Lock()
	sub := t.subs[sessionID]
	t.mu.Unlock()
	return sub
}

func (t *managedAgentTask) SetPromptContext(prompt string, staged []agentcli.StagedAttachment) {
	if t == nil {
		return
	}
	var atts []protocol.AgentAttachment
	if len(staged) > 0 {
		atts = make([]protocol.AgentAttachment, 0, len(staged))
		for _, st := range staged {
			atts = append(atts, protocol.AgentAttachment{
				ID:       st.ID,
				Name:     st.Name,
				MimeType: st.MimeType,
				Size:     st.Size,
				IsImage:  st.IsImage,
				RelPath:  st.RelPath,
			})
		}
	}
	t.mu.Lock()
	t.prompt = prompt
	t.attachments = atts
	t.mu.Unlock()
}

func (t *managedAgentTask) PromptContext() (string, []protocol.AgentAttachment) {
	if t == nil {
		return "", nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.prompt, append([]protocol.AgentAttachment(nil), t.attachments...)
}

func (t *managedAgentTask) SetConversationID(m *agentTaskManager, convID string) (protocol.AgentTaskSummary, bool, map[string]bool) {
	if t == nil {
		return protocol.AgentTaskSummary{}, false, nil
	}
	trimmed := strings.TrimSpace(convID)
	if trimmed == "" {
		return protocol.AgentTaskSummary{}, false, nil
	}
	t.mu.Lock()
	changed := strings.TrimSpace(t.summary.ConversationID) != trimmed
	t.summary.ConversationID = trimmed
	sanitized := agentcli.SanitizeConversationTitle(t.summary.Title, trimmed)
	if sanitized != t.summary.Title {
		t.summary.Title = sanitized
		changed = true
	}
	if changed {
		t.summary.UpdatedAt = time.Now().UTC().Unix()
	}
	sum := t.summary
	var subs []*taskSubscriber
	var notified map[string]bool
	if changed {
		notified = make(map[string]bool, len(t.subs))
		for sid, sub := range t.subs {
			if sub != nil && sub.pushTaskUpdates {
				subs = append(subs, sub)
				if sid != "" {
					notified[sid] = true
				}
			}
		}
	}
	t.mu.Unlock()

	if !changed {
		return sum, false, nil
	}
	msg := protocol.AgentMessage{
		Type:   protocol.AgentMsgTaskUpdate,
		TaskID: sum.TaskID,
		Task:   &sum,
	}
	for _, sub := range subs {
		sub.deliver(msg)
	}
	if m != nil {
		m.persist()
	}
	return sum, true, notified
}

func (t *managedAgentTask) SetTurnMetrics(convID, checkpointID string, changedFiles int) {
	if t == nil {
		return
	}
	t.mu.Lock()
	if strings.TrimSpace(convID) != "" {
		t.summary.ConversationID = strings.TrimSpace(convID)
	}
	if strings.TrimSpace(checkpointID) != "" {
		t.summary.CheckpointID = strings.TrimSpace(checkpointID)
	}
	if changedFiles > 0 {
		t.summary.ChangedFiles = changedFiles
	}
	t.mu.Unlock()
}

func (t *managedAgentTask) EmitEvent(m *agentTaskManager, ev protocol.AgentStreamEvent) int64 {
	t.mu.Lock()
	t.summary.LastSeq++
	seq := t.summary.LastSeq
	ev.Seq = seq
	t.summary.UpdatedAt = time.Now().UTC().Unix()
	if ev.ConversationID != "" {
		t.summary.ConversationID = ev.ConversationID
	}
	if ev.CheckpointID != "" {
		t.summary.CheckpointID = ev.CheckpointID
	}
	if ev.ChangedFiles > 0 {
		t.summary.ChangedFiles = ev.ChangedFiles
	}
	if ev.Kind == protocol.AgentEventTextDelta && ev.Text != "" && len(t.lastSummaryTxt) < 4000 {
		t.lastSummaryTxt += ev.Text
	}
	if ev.Kind == protocol.AgentEventError && ev.Error != "" {
		t.lastError = clampTaskErrorSummary(ev.Error)
	}
	storedEv := ev
	if !isAgentTaskActiveStatus(t.summary.Status) && len(storedEv.ToolOutput) > maxFinishedReplayToolBytes {
		storedEv.ToolOutput = truncateUTF8String(storedEv.ToolOutput, maxFinishedReplayToolBytes)
	}
	if len(t.events) >= maxTaskEventBuffer {
		t.events = append(t.events[1:], bufferedTaskEvent{
			seq:   seq,
			runID: t.summary.RunID,
			agent: t.summary.AgentID,
			event: storedEv,
		})
		t.truncated = true
	} else {
		t.events = append(t.events, bufferedTaskEvent{
			seq:   seq,
			runID: t.summary.RunID,
			agent: t.summary.AgentID,
			event: storedEv,
		})
	}
	subs := make([]*taskSubscriber, 0, len(t.subs))
	for _, sub := range t.subs {
		subs = append(subs, sub)
	}
	taskID := t.summary.TaskID
	runID := t.summary.RunID
	agentID := t.summary.AgentID
	t.mu.Unlock()

	msg := protocol.AgentMessage{
		Type:    protocol.AgentMsgEvent,
		TaskID:  taskID,
		RunID:   runID,
		AgentID: agentID,
		Seq:     seq,
		Event:   &ev,
	}
	for _, sub := range subs {
		sub.deliver(msg)
	}
	if m != nil && (ev.Kind == protocol.AgentEventTurnDone || ev.Kind == protocol.AgentEventSessionInit) {
		m.persist()
	}
	return seq
}

func (t *managedAgentTask) UpdateStatus(m *agentTaskManager, status, errText string, pending *protocol.AgentApprovalRequest) {
	t.updateTaskState(m, status, errText, pending, nil)
}

func (t *managedAgentTask) UpdateQuestionStatus(m *agentTaskManager, status string, pendingQuestion *protocol.AgentQuestionRequest) {
	t.updateTaskState(m, status, "", nil, pendingQuestion)
}

func (t *managedAgentTask) updateTaskState(
	m *agentTaskManager,
	status, errText string,
	pending *protocol.AgentApprovalRequest,
	pendingQuestion *protocol.AgentQuestionRequest,
) {
	terminal := !isAgentTaskActiveStatus(status)
	t.mu.Lock()
	t.summary.Status = status
	if terminal {
		t.cancelling = false
		for i := range t.events {
			if len(t.events[i].event.ToolOutput) > maxFinishedReplayToolBytes {
				t.events[i].event.ToolOutput = truncateUTF8String(t.events[i].event.ToolOutput, maxFinishedReplayToolBytes)
			}
		}
	}
	t.summary.UpdatedAt = time.Now().UTC().Unix()
	t.summary.PendingApproval = pending
	t.summary.PendingQuestion = pendingQuestion
	if errText != "" {
		clamped := clampTaskErrorSummary(errText)
		t.summary.Error = clamped
		t.lastError = clamped
	}
	type subEntry struct {
		sid string
		sub *taskSubscriber
	}
	ownerSID := t.ownerSessionID
	isGuest := t.externalGuest
	sum := t.summary
	onInteractive := t.onInteractiveChange
	subs := make([]subEntry, 0, len(t.subs))
	for sid, sub := range t.subs {
		if sub != nil && sub.pushTaskUpdates {
			subs = append(subs, subEntry{sid: sid, sub: sub})
		}
	}
	t.mu.Unlock()

	if onInteractive != nil {
		onInteractive(pending, pendingQuestion)
	}

	msg := protocol.AgentMessage{
		Type:   protocol.AgentMsgTaskUpdate,
		TaskID: sum.TaskID,
		Task:   &sum,
	}
	notified := make(map[string]bool, len(subs))
	for _, entry := range subs {
		if entry.sub.deliver(msg) && entry.sid != "" {
			notified[entry.sid] = true
		}
	}
	if m != nil && !isGuest && m.onOwnerTaskUpdate != nil {
		m.onOwnerTaskUpdate(t, sum, notified)
	}
	if m != nil {
		if terminal {
			m.mu.Lock()
			m.pruneSessionAllowIfIdleLocked(ownerSID)
			m.mu.Unlock()
		}
		m.persist()
		if terminal {
			m.drainDeferredAttachmentCleanups()
		}
	}
}

func truncateTaskTitle(raw string, maxRunes int) string {
	s := strings.TrimSpace(strings.ReplaceAll(raw, "\n", " "))
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "..."
}
