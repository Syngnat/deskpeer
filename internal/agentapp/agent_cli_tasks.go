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
	maxConcurrentAgentTasks = 6
	maxRetainedAgentTasks   = 24
	maxTaskEventBuffer      = 512
	maxRegisteredArtifacts  = 256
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

var (
	errAgentTaskNotFound     = errors.New("agent task not found")
	errAgentTaskLimit        = errors.New("maximum concurrent background agent tasks reached")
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
}

func isAgentTaskActiveStatus(st string) bool {
	return st == protocol.AgentTaskStatusRunning ||
		st == protocol.AgentTaskStatusAwaitingApproval ||
		st == protocol.AgentTaskStatusAwaitingInput
}

type managedAgentTask struct {
	mu             sync.Mutex
	summary        protocol.AgentTaskSummary
	ownerSessionID string
	externalGuest  bool
	cancel         context.CancelFunc
	broker         *agentcli.ApprovalBroker
	questionBroker *agentcli.QuestionBroker
	events         []bufferedTaskEvent
	truncated      bool
	lastSummaryTxt string
	lastError      string
	subs           map[string]taskSubscriber
}

type agentTaskManager struct {
	mu            sync.Mutex
	tasks         map[string]*managedAgentTask
	checkpoints   *agentcli.CheckpointStore
	sessionAllows map[string]*sessionAllowState
	artifacts     map[string]registeredArtifact
	artifactOrder []string
	persistPath   string
	closed        bool
}

func newAgentTaskManager(persistPath string) *agentTaskManager {
	m := &agentTaskManager{
		tasks:         make(map[string]*managedAgentTask),
		checkpoints:   agentcli.NewCheckpointStore(),
		sessionAllows: make(map[string]*sessionAllowState),
		artifacts:     make(map[string]registeredArtifact),
		persistPath:   strings.TrimSpace(persistPath),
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
		a.agentTasks = newAgentTaskManager(a.effectiveAgentTasksPath())
	}
	return a.agentTasks
}

func (a *agent) shutdownAgentTaskManager() {
	if a == nil {
		return
	}
	a.agentTaskMu.Lock()
	mgr := a.agentTasks
	cancel := a.agentBgCancel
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
		m.tasks[sum.TaskID] = &managedAgentTask{
			summary:        sum,
			broker:         agentcli.NewApprovalBroker(),
			questionBroker: agentcli.NewQuestionBroker(),
			subs:           make(map[string]taskSubscriber),
		}
	}
}

func (m *agentTaskManager) persistLocked() {
	if m == nil || m.persistPath == "" {
		return
	}
	var out []protocol.AgentTaskSummary
	for _, t := range m.tasks {
		t.mu.Lock()
		if !t.externalGuest {
			sum := t.summary
			sum.PendingApproval = nil
			sum.PendingQuestion = nil
			out = append(out, sum)
		}
		t.mu.Unlock()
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
	path := m.persistPath
	_ = agentcli.WithActiveConsoleUserFS(func() error {
		if err := winlock.RejectReparsePointPath(path); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
			return err
		}
		return os.Rename(tmp, path)
	})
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
	m.mu.Unlock()
	for _, c := range cancels {
		c()
	}
}

func (m *agentTaskManager) CreateTask(
	parentCtx context.Context,
	taskID, agentID, agentName, cwd, convID, title, mode, approvalPolicy, ownerSessionID string,
	externalGuest bool,
) (*managedAgentTask, context.Context, error) {
	if m == nil {
		return nil, nil, errors.New("task manager unavailable")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, nil, errors.New("task manager closed")
	}
	normAgentID := strings.TrimSpace(agentID)
	normConvID := strings.TrimSpace(convID)
	runningCount := 0
	for _, t := range m.tasks {
		t.mu.Lock()
		st := t.summary.Status
		tAgent := strings.TrimSpace(t.summary.AgentID)
		tConv := strings.TrimSpace(t.summary.ConversationID)
		t.mu.Unlock()
		if isAgentTaskActiveStatus(st) {
			if normConvID != "" && tConv == normConvID && strings.EqualFold(tAgent, normAgentID) {
				return nil, nil, errAgentConversationBusy
			}
			runningCount++
		}
	}
	if runningCount >= maxConcurrentAgentTasks {
		return nil, nil, errAgentTaskLimit
	}
	// Evict oldest finished tasks if over retention cap.
	if len(m.tasks) >= maxRetainedAgentTasks {
		m.evictOldestFinishedLocked()
	}
	now := time.Now().UTC().Unix()
	if strings.TrimSpace(title) == "" {
		title = "Agent task"
	}
	ctx, cancel := context.WithCancel(parentCtx)
	allowKey := ownerSessionID
	if !externalGuest && allowKey == "" {
		allowKey = "owner"
	}
	allowState, ok := m.sessionAllows[allowKey]
	if !ok {
		allowState = &sessionAllowState{allow: make(map[string]bool)}
		m.sessionAllows[allowKey] = allowState
	}
	t := &managedAgentTask{
		summary: protocol.AgentTaskSummary{
			TaskID:         taskID,
			RunID:          taskID,
			AgentID:        agentID,
			AgentName:      agentName,
			Cwd:            cwd,
			ConversationID: convID,
			Title:          truncateTaskTitle(title, 80),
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
		subs:           make(map[string]taskSubscriber),
	}
	m.tasks[taskID] = t
	m.persistLocked()
	return t, ctx, nil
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
	t, ok := m.Get(taskID)
	if !ok {
		return protocol.AgentTaskSummary{}, errAgentTaskNotFound
	}
	t.mu.Lock()
	if externalGuest && (!t.externalGuest || t.ownerSessionID != sessionID) {
		t.mu.Unlock()
		return protocol.AgentTaskSummary{}, errAgentTaskNotFound
	}
	cancel := t.cancel
	sum := t.summary
	t.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return sum, nil
}

func (m *agentTaskManager) DeleteTask(taskID, sessionID string, externalGuest bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tasks[strings.TrimSpace(taskID)]
	if !ok {
		return errAgentTaskNotFound
	}
	t.mu.Lock()
	if externalGuest && (!t.externalGuest || t.ownerSessionID != sessionID) {
		t.mu.Unlock()
		return errAgentTaskNotFound
	}
	cancel := t.cancel
	clear(t.subs)
	t.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	delete(m.tasks, strings.TrimSpace(taskID))
	m.persistLocked()
	return nil
}

func (m *agentTaskManager) DetachSession(sessionID string) {
	if m == nil || sessionID == "" {
		return
	}
	m.mu.Lock()
	tasks := make([]*managedAgentTask, 0, len(m.tasks))
	for _, t := range m.tasks {
		tasks = append(tasks, t)
	}
	m.mu.Unlock()
	for _, t := range tasks {
		t.mu.Lock()
		delete(t.subs, sessionID)
		t.mu.Unlock()
	}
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
	t.UpdateStatus(m, protocol.AgentTaskStatusAwaitingApproval, "", &aprReq)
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
	t.UpdateQuestionStatus(m, protocol.AgentTaskStatusAwaitingInput, &qReq)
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
		t.subs[sessionID] = taskSubscriber{sessionID: sessionID, pushTaskUpdates: pushUpdates, sendFn: sendFn}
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
		t.lastError = ev.Error
	}
	if len(t.events) >= maxTaskEventBuffer {
		t.events = append(t.events[1:], bufferedTaskEvent{
			seq:   seq,
			runID: t.summary.RunID,
			agent: t.summary.AgentID,
			event: ev,
		})
		t.truncated = true
	} else {
		t.events = append(t.events, bufferedTaskEvent{
			seq:   seq,
			runID: t.summary.RunID,
			agent: t.summary.AgentID,
			event: ev,
		})
	}
	subs := make([]taskSubscriber, 0, len(t.subs))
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
		if sub.sendFn != nil {
			sub.sendFn(msg)
		}
	}
	if m != nil && (ev.Kind == protocol.AgentEventTurnDone || ev.Kind == protocol.AgentEventSessionInit) {
		m.mu.Lock()
		m.persistLocked()
		m.mu.Unlock()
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
	t.mu.Lock()
	t.summary.Status = status
	t.summary.UpdatedAt = time.Now().UTC().Unix()
	t.summary.PendingApproval = pending
	t.summary.PendingQuestion = pendingQuestion
	if errText != "" {
		t.summary.Error = errText
		t.lastError = errText
	}
	sum := t.summary
	subs := make([]taskSubscriber, 0, len(t.subs))
	for _, sub := range t.subs {
		if sub.pushTaskUpdates {
			subs = append(subs, sub)
		}
	}
	t.mu.Unlock()

	msg := protocol.AgentMessage{
		Type:   protocol.AgentMsgTaskUpdate,
		TaskID: sum.TaskID,
		Task:   &sum,
	}
	for _, sub := range subs {
		if sub.sendFn != nil {
			sub.sendFn(msg)
		}
	}
	if m != nil {
		m.mu.Lock()
		m.persistLocked()
		m.mu.Unlock()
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
