package uibridge

import (
	"fmt"
	"strings"
)

const (
	// DefaultCrewMaxParallel is the default max concurrent worker ceiling per Crew run.
	DefaultCrewMaxParallel = 4
	// MaxCrewParallel matches protocol.AgentMaxCrewParallel.
	MaxCrewParallel = 6
)

// AgentCrewTaskViewState describes one DAG task node inside an AI Crew run.
type AgentCrewTaskViewState struct {
	TaskID             string
	Title              string
	Spec               string
	Deps               []string
	AssignedDispatchID string
	AgentID            string
	Role               string
	Status             string // "pending", "ready", "dispatched", "completed", "failed", "blocked"
	ProgressNote       string
	Result             string
	FailureCount       int
	CircuitBroken      bool
}

// AgentCrewWorkerViewState describes one dispatched worker sub-agent and its isolated worktree.
type AgentCrewWorkerViewState struct {
	DispatchID       string
	TaskID           string
	BackgroundTaskID string
	Label            string
	Role             string
	AgentID          string
	AgentName        string
	Model            string
	WorktreeMode     string
	WorktreePath     string
	Branch           string
	Lifecycle        string // "running", "dormant", "exited"
	Outcome          string // "succeeded", "failed"
	KeepOpen         bool
	ChangedFiles     int
	Additions        int
	Deletions        int
	ProgressNote     string
	LatestMail       string
	UpdatedLabel     string
	ErrorText        string
	PendingApproval  *AgentApprovalState
	PendingQuestion  *AgentQuestionState
	SteerOpen        bool
	SteerDraft       string
}

// AgentCrewGateViewState describes an open or resolved Coordinator decision gate.
type AgentCrewGateViewState struct {
	GateID      string
	TaskID      string
	DispatchID  string
	WorkerLabel string
	Question    string
	Options     []string
	Status      string // "open", "resolved"
	Resolution  string
	ReplyDraft  string
}

// AgentCrewViewState captures the read-only UI snapshot of a live or finished Crew run.
type AgentCrewViewState struct {
	CrewID            string
	Objective         string
	CoordinatorID     string
	CoordinatorName   string
	CoordinatorTaskID string
	ConversationID    string
	AllowedAgents     []string
	Cwd               string
	BaseRef           string
	IntegrationPath   string
	IntegrationBranch string
	MergeClean        bool
	ConflictFiles     []string
	TotalChangedFiles int
	TotalAdditions    int
	TotalDeletions    int
	CheckpointID      string
	Status            string
	StatusNote        string
	MaxParallel       int
	NeedsYouCount     int
	CompletedTasks    int
	TotalTasks        int
	RunningWorkers    int
	Tasks             []AgentCrewTaskViewState
	Workers           []AgentCrewWorkerViewState
	Gates             []AgentCrewGateViewState
	ErrorText         string
}

// ConfirmKeyCrewApply returns the two-click arming key for applying a Crew pre-integration merge.
func ConfirmKeyCrewApply(crewID string) string {
	return "crew_apply:" + strings.TrimSpace(crewID)
}

// ConfirmKeyCrewDiscard returns the two-click arming key for discarding a Crew pre-integration branch.
func ConfirmKeyCrewDiscard(crewID string) string {
	return "crew_discard:" + strings.TrimSpace(crewID)
}

// ConfirmKeyCrewCancel returns the two-click arming key for cancelling an active Crew run.
func ConfirmKeyCrewCancel(crewID string) string {
	return "crew_cancel:" + strings.TrimSpace(crewID)
}

// IsCrewTerminalStatus reports whether status represents a finished Crew run.
func IsCrewTerminalStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "applied", "failed", "cancelled":
		return true
	default:
		return false
	}
}

// FormatCrewStatusBadge returns the localized status pill text and semantic tone for a Crew status.
func FormatCrewStatusBadge(status string, tr func(string) string) (string, ToastTone) {
	if tr == nil {
		tr = func(s string) string { return s }
	}
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "planning":
		return tr("Planning & decomposing"), ToastNeutral
	case "waiting_workers":
		return tr("Sleeping for workers (0 Token)"), ToastNeutral
	case "waking_brain":
		return tr("Waking & synthesizing"), ToastSuccess
	case "reviewing":
		return tr("Reviewing & merging"), ToastSuccess
	case "needs_you":
		return tr("Needs You"), ToastWarning
	case "ready_to_apply":
		return tr("Ready to Apply"), ToastSuccess
	case "applied":
		return tr("Applied"), ToastSuccess
	case "failed":
		return tr("Crew Failed"), ToastDanger
	case "cancelled":
		return tr("Cancelled"), ToastNeutral
	default:
		return tr("Planning & decomposing"), ToastNeutral
	}
}

// FormatCrewWorkerLifecycleBadge returns the localized badge text and tone for a worker lifecycle.
func FormatCrewWorkerLifecycleBadge(lifecycle, outcome string, tr func(string) string) (string, ToastTone) {
	if tr == nil {
		tr = func(s string) string { return s }
	}
	switch strings.ToLower(strings.TrimSpace(lifecycle)) {
	case "running":
		return tr("Running"), ToastSuccess
	case "dormant":
		return tr("Dormant"), ToastNeutral
	case "exited":
		if strings.EqualFold(strings.TrimSpace(outcome), "failed") {
			return tr("Worker Failed"), ToastDanger
		}
		return tr("Completed"), ToastSuccess
	default:
		return tr("Pending"), ToastNeutral
	}
}

// FormatCrewTaskStatusLabel returns a localized label and tone for a Crew DAG task node.
func FormatCrewTaskStatusLabel(status string, circuitBroken bool, tr func(string) string) (string, ToastTone) {
	if tr == nil {
		tr = func(s string) string { return s }
	}
	if circuitBroken {
		return tr("Circuit Broken"), ToastDanger
	}
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "pending":
		return tr("Pending"), ToastNeutral
	case "ready":
		return tr("Ready"), ToastNeutral
	case "dispatched":
		return tr("Dispatched"), ToastSuccess
	case "completed":
		return tr("Completed"), ToastSuccess
	case "failed":
		return tr("Worker Failed"), ToastDanger
	case "blocked":
		return tr("DAG Blocked"), ToastWarning
	default:
		return status, ToastNeutral
	}
}

// IsCrewAgentSelected reports whether agentID is explicitly selected in allowed.
func IsCrewAgentSelected(allowed []string, agentID string) bool {
	want := strings.TrimSpace(agentID)
	if want == "" {
		return false
	}
	for _, id := range allowed {
		if strings.EqualFold(strings.TrimSpace(id), want) {
			return true
		}
	}
	return false
}

// FormatCrewTeamSummary returns the compact composer pool chip label ("Auto Team · ≤4" or "2 Agents · ≤4").
func FormatCrewTeamSummary(allowed []string, maxParallel int, tr func(string) string) string {
	if tr == nil {
		tr = func(s string) string { return s }
	}
	mp := maxParallel
	if mp <= 0 {
		mp = DefaultCrewMaxParallel
	}
	if len(allowed) == 0 {
		return fmt.Sprintf(tr("Auto Team · ≤%d"), mp)
	}
	return fmt.Sprintf(tr("%d Agents · ≤%d"), len(allowed), mp)
}

// CrewWorkerDisplayTitle formats "<label> · <AgentName>" cleanly with sensible fallbacks.
func CrewWorkerDisplayTitle(w AgentCrewWorkerViewState) string {
	lbl := strings.TrimSpace(w.Label)
	if lbl == "" {
		lbl = strings.TrimSpace(w.DispatchID)
	}
	ag := strings.TrimSpace(w.AgentName)
	if ag == "" {
		ag = strings.TrimSpace(w.AgentID)
	}
	if lbl != "" && ag != "" && !strings.EqualFold(lbl, ag) {
		return lbl + " · " + ag
	}
	if lbl != "" {
		return lbl
	}
	return ag
}

// EffectiveCrewNeedsYouCount computes the live number of unresolved gates, approvals, and questions.
func EffectiveCrewNeedsYouCount(crew AgentCrewViewState) int {
	n := 0
	for _, g := range crew.Gates {
		st := strings.ToLower(strings.TrimSpace(g.Status))
		if st == "" || st == "open" {
			n++
		}
	}
	for _, w := range crew.Workers {
		if w.PendingApproval != nil && strings.TrimSpace(w.PendingApproval.Decision) == "" {
			n++
		}
		if w.PendingQuestion != nil && strings.TrimSpace(w.PendingQuestion.Status) == "" {
			n++
		}
	}
	if crew.NeedsYouCount > n {
		return crew.NeedsYouCount
	}
	return n
}

func (a *AgentSessionActions) fillCrewActionDefaults() {
	if a.ToggleCrewMode == nil {
		a.ToggleCrewMode = func() {}
	}
	if a.ToggleCrewPool == nil {
		a.ToggleCrewPool = func() {}
	}
	if a.ToggleCrewAllowedAgent == nil {
		a.ToggleCrewAllowedAgent = func(string) {}
	}
	if a.SetCrewMaxParallel == nil {
		a.SetCrewMaxParallel = func(int) {}
	}
	if a.TriggerCrewAction == nil {
		a.TriggerCrewAction = func(string, string, string) {}
	}
	if a.SendCrewMessage == nil {
		a.SendCrewMessage = func(string, string, string, bool) {}
	}
	if a.ResolveCrewGate == nil {
		a.ResolveCrewGate = func(string, string, string) {}
	}
	if a.InspectCrewWorker == nil {
		a.InspectCrewWorker = func(string, string) {}
	}
	if a.ExitCrewWorkerInspect == nil {
		a.ExitCrewWorkerInspect = func() {}
	}
	if a.PreviewCrewDiff == nil {
		a.PreviewCrewDiff = func(string) {}
	}
	if a.ToggleCrewDock == nil {
		a.ToggleCrewDock = func() {}
	}
	if a.SelectCrewRun == nil {
		a.SelectCrewRun = func(string) {}
	}
	if a.ToggleCrewWorkerSteer == nil {
		a.ToggleCrewWorkerSteer = func(string) {}
	}
	if a.ChangeCrewWorkerSteerDraft == nil {
		a.ChangeCrewWorkerSteerDraft = func(string, string) {}
	}
	if a.ChangeCrewGateDraft == nil {
		a.ChangeCrewGateDraft = func(string, string) {}
	}
}
