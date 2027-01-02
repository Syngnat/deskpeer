package protocol

import (
	"errors"
	"fmt"
	"strings"
)

const (
	AgentMsgCrewStart       = "crew_start"
	AgentMsgCrewAction      = "crew_action"
	AgentMsgCrewSend        = "crew_send"
	AgentMsgCrewGateResolve = "crew_gate_resolve"
	AgentMsgCrewSnapshot    = "crew_snapshot"
	AgentMsgCrewList        = "crew_list"
	AgentMsgCrewListResult  = "crew_list_result"
)

const (
	AgentCrewStatusPlanning       = "planning"
	AgentCrewStatusWaitingWorkers = "waiting_workers"
	AgentCrewStatusWakingBrain    = "waking_brain"
	AgentCrewStatusReviewing      = "reviewing"
	AgentCrewStatusNeedsYou       = "needs_you"
	AgentCrewStatusReadyToApply   = "ready_to_apply"
	AgentCrewStatusApplied        = "applied"
	AgentCrewStatusFailed         = "failed"
	AgentCrewStatusCancelled      = "cancelled"
)

const (
	AgentCrewTaskStatusPending    = "pending"
	AgentCrewTaskStatusReady      = "ready"
	AgentCrewTaskStatusDispatched = "dispatched"
	AgentCrewTaskStatusCompleted  = "completed"
	AgentCrewTaskStatusFailed     = "failed"
	AgentCrewTaskStatusBlocked    = "blocked"
)

const (
	AgentCrewWorkerLifecycleRunning = "running"
	AgentCrewWorkerLifecycleDormant = "dormant"
	AgentCrewWorkerLifecycleExited  = "exited"
)

const (
	AgentCrewOutcomeSucceeded = "succeeded"
	AgentCrewOutcomeFailed    = "failed"
)

const (
	AgentCrewWorktreeNewChild    = "new-child"
	AgentCrewWorktreeCurrent     = "current"
	AgentCrewWorktreeIntegration = "integration"
)

const (
	AgentCrewRoleCoordinator = "coordinator"
	AgentCrewRoleWorker      = "worker"
	AgentCrewRoleExplorer    = "explorer"
	AgentCrewRoleBuilder     = "builder"
	AgentCrewRoleReviewer    = "reviewer"
	AgentCrewRoleVerifier    = "verifier"
)

const (
	AgentCrewGateStatusOpen     = "open"
	AgentCrewGateStatusResolved = "resolved"
)

const (
	AgentCrewActionCancel           = "cancel"
	AgentCrewActionStopWorker       = "stop_worker"
	AgentCrewActionKeepOpen         = "keep_open"
	AgentCrewActionRelease          = "release"
	AgentCrewActionMergeCheck       = "merge_check"
	AgentCrewActionApplyIntegration = "apply_integration"
	AgentCrewActionDiscard          = "discard"
)

const (
	AgentMaxCrewParallel      = 6
	AgentMaxCrewAllowedAgents = 14
	AgentMaxCrewNoteBytes     = 4096
	AgentMaxCrewSummaryItems  = 128
)

// IsValidAgentCrewStatus reports whether raw is a recognized crew run status.
func IsValidAgentCrewStatus(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case AgentCrewStatusPlanning,
		AgentCrewStatusWaitingWorkers,
		AgentCrewStatusWakingBrain,
		AgentCrewStatusReviewing,
		AgentCrewStatusNeedsYou,
		AgentCrewStatusReadyToApply,
		AgentCrewStatusApplied,
		AgentCrewStatusFailed,
		AgentCrewStatusCancelled:
		return true
	default:
		return false
	}
}

// IsValidAgentCrewTaskStatus reports whether raw is a recognized crew task status.
func IsValidAgentCrewTaskStatus(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case AgentCrewTaskStatusPending,
		AgentCrewTaskStatusReady,
		AgentCrewTaskStatusDispatched,
		AgentCrewTaskStatusCompleted,
		AgentCrewTaskStatusFailed,
		AgentCrewTaskStatusBlocked:
		return true
	default:
		return false
	}
}

// IsValidAgentCrewWorkerLifecycle reports whether raw is a recognized crew worker lifecycle.
func IsValidAgentCrewWorkerLifecycle(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case AgentCrewWorkerLifecycleRunning,
		AgentCrewWorkerLifecycleDormant,
		AgentCrewWorkerLifecycleExited:
		return true
	default:
		return false
	}
}

// IsValidAgentCrewGateStatus reports whether raw is a recognized crew gate status.
func IsValidAgentCrewGateStatus(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case AgentCrewGateStatusOpen, AgentCrewGateStatusResolved:
		return true
	default:
		return false
	}
}

// IsValidAgentCrewAction reports whether raw is a recognized crew_action verb.
func IsValidAgentCrewAction(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case AgentCrewActionCancel,
		AgentCrewActionStopWorker,
		AgentCrewActionKeepOpen,
		AgentCrewActionRelease,
		AgentCrewActionMergeCheck,
		AgentCrewActionApplyIntegration,
		AgentCrewActionDiscard:
		return true
	default:
		return false
	}
}

// AgentCrewRunSummary captures the live or completed DAG, workers, gates, and
// pre-integration merge status of a multi-agent Crew run.
type AgentCrewRunSummary struct {
	CrewID            string            `json:"crew_id"`
	Objective         string            `json:"objective,omitempty"`
	CoordinatorID     string            `json:"coordinator_id,omitempty"`
	CoordinatorName   string            `json:"coordinator_name,omitempty"`
	CoordinatorTaskID string            `json:"coordinator_task_id,omitempty"`
	ConversationID    string            `json:"conversation_id,omitempty"`
	AllowedAgents     []string          `json:"allowed_agents,omitempty"`
	Cwd               string            `json:"cwd,omitempty"`
	BaseRef           string            `json:"base_ref,omitempty"`
	IntegrationPath   string            `json:"integration_path,omitempty"`
	IntegrationBranch string            `json:"integration_branch,omitempty"`
	MergeClean        bool              `json:"merge_clean,omitempty"`
	ConflictFiles     []string          `json:"conflict_files,omitempty"`
	TotalChangedFiles int               `json:"total_changed_files,omitempty"`
	TotalAdditions    int               `json:"total_additions,omitempty"`
	TotalDeletions    int               `json:"total_deletions,omitempty"`
	CheckpointID      string            `json:"checkpoint_id,omitempty"`
	Status            string            `json:"status,omitempty"`
	StatusNote        string            `json:"status_note,omitempty"`
	MaxParallel       int               `json:"max_parallel,omitempty"`
	NeedsYouCount     int               `json:"needs_you_count,omitempty"`
	Tasks             []AgentCrewTask   `json:"tasks,omitempty"`
	Workers           []AgentCrewWorker `json:"workers,omitempty"`
	Gates             []AgentCrewGate   `json:"gates,omitempty"`
	CreatedAt         int64             `json:"created_at,omitempty"`
	UpdatedAt         int64             `json:"updated_at,omitempty"`
	Error             string            `json:"error,omitempty"`
}

// AgentCrewTask describes one task node inside a Crew DAG.
type AgentCrewTask struct {
	TaskID             string   `json:"task_id"`
	Title              string   `json:"title,omitempty"`
	Spec               string   `json:"spec,omitempty"`
	Deps               []string `json:"deps,omitempty"`
	AssignedDispatchID string   `json:"assigned_dispatch_id,omitempty"`
	AgentID            string   `json:"agent_id,omitempty"`
	Role               string   `json:"role,omitempty"`
	Status             string   `json:"status,omitempty"`
	ProgressNote       string   `json:"progress_note,omitempty"`
	Result             string   `json:"result,omitempty"`
	FailureCount       int      `json:"failure_count,omitempty"`
	CircuitBroken      bool     `json:"circuit_broken,omitempty"`
}

// AgentCrewWorker describes one dispatched sub-agent worker process and its
// isolated worktree state.
type AgentCrewWorker struct {
	DispatchID       string                `json:"dispatch_id"`
	TaskID           string                `json:"task_id,omitempty"`
	BackgroundTaskID string                `json:"background_task_id,omitempty"`
	Label            string                `json:"label,omitempty"`
	Role             string                `json:"role,omitempty"`
	AgentID          string                `json:"agent_id,omitempty"`
	AgentName        string                `json:"agent_name,omitempty"`
	Model            string                `json:"model,omitempty"`
	WorktreeMode     string                `json:"worktree_mode,omitempty"`
	WorktreePath     string                `json:"worktree_path,omitempty"`
	Branch           string                `json:"branch,omitempty"`
	Lifecycle        string                `json:"lifecycle,omitempty"`
	Outcome          string                `json:"outcome,omitempty"`
	KeepOpen         bool                  `json:"keep_open,omitempty"`
	ChangedFiles     int                   `json:"changed_files,omitempty"`
	Additions        int                   `json:"additions,omitempty"`
	Deletions        int                   `json:"deletions,omitempty"`
	ProgressNote     string                `json:"progress_note,omitempty"`
	LatestMail       string                `json:"latest_mail,omitempty"`
	StartedAt        int64                 `json:"started_at,omitempty"`
	UpdatedAt        int64                 `json:"updated_at,omitempty"`
	Error            string                `json:"error,omitempty"`
	PendingApproval  *AgentApprovalRequest `json:"pending_approval,omitempty"`
	PendingQuestion  *AgentQuestionRequest `json:"pending_question,omitempty"`
}

// AgentCrewGate describes a Coordinator-escalated product/UX question awaiting
// user resolution before Crew execution proceeds.
type AgentCrewGate struct {
	GateID      string   `json:"gate_id"`
	TaskID      string   `json:"task_id,omitempty"`
	DispatchID  string   `json:"dispatch_id,omitempty"`
	WorkerLabel string   `json:"worker_label,omitempty"`
	Question    string   `json:"question,omitempty"`
	Options     []string `json:"options,omitempty"`
	Status      string   `json:"status,omitempty"`
	Resolution  string   `json:"resolution,omitempty"`
	CreatedAt   int64    `json:"created_at,omitempty"`
}

func validateAgentCrewSummary(sum AgentCrewRunSummary) error {
	if strings.TrimSpace(sum.CrewID) == "" || len(sum.CrewID) > 256 {
		return errors.New("agent crew summary crew_id is invalid")
	}
	if len(sum.CoordinatorID) > 256 || len(sum.CoordinatorName) > 256 ||
		len(sum.CoordinatorTaskID) > 256 || len(sum.ConversationID) > 256 ||
		len(sum.BaseRef) > 256 || len(sum.IntegrationBranch) > 256 ||
		len(sum.CheckpointID) > 256 || len(sum.Status) > 64 {
		return errors.New("agent crew summary identifier exceeds maximum length")
	}
	if len(sum.Cwd) > 4096 || len(sum.IntegrationPath) > 4096 {
		return errors.New("agent crew summary path exceeds maximum length")
	}
	if len(sum.StatusNote) > AgentMaxCrewNoteBytes || len(sum.Error) > AgentMaxCrewNoteBytes {
		return errors.New("agent crew summary note exceeds maximum length")
	}
	if sum.Status != "" && !IsValidAgentCrewStatus(sum.Status) {
		return fmt.Errorf("unknown agent crew status %q", sum.Status)
	}
	if sum.MaxParallel < 0 || sum.MaxParallel > AgentMaxCrewParallel {
		return fmt.Errorf("agent crew max_parallel must be 0..%d", AgentMaxCrewParallel)
	}
	if len(sum.AllowedAgents) > AgentMaxCrewAllowedAgents {
		return fmt.Errorf("agent crew allowed_agents exceeds maximum of %d", AgentMaxCrewAllowedAgents)
	}
	for _, id := range sum.AllowedAgents {
		if strings.TrimSpace(id) == "" || len(id) > 256 {
			return errors.New("agent crew allowed_agents entry is invalid")
		}
	}
	for _, t := range sum.Tasks {
		if strings.TrimSpace(t.TaskID) == "" || len(t.TaskID) > 256 ||
			len(t.AssignedDispatchID) > 256 || len(t.AgentID) > 256 || len(t.Role) > 64 {
			return errors.New("agent crew task identifier is invalid")
		}
		if t.Status != "" && !IsValidAgentCrewTaskStatus(t.Status) {
			return fmt.Errorf("unknown agent crew task status %q", t.Status)
		}
		if len(t.ProgressNote) > AgentMaxCrewNoteBytes {
			return errors.New("agent crew task progress_note exceeds maximum length")
		}
	}
	for _, w := range sum.Workers {
		if strings.TrimSpace(w.DispatchID) == "" || len(w.DispatchID) > 256 ||
			len(w.TaskID) > 256 || len(w.BackgroundTaskID) > 256 || len(w.Label) > 256 ||
			len(w.Role) > 64 || len(w.AgentID) > 256 || len(w.AgentName) > 256 || len(w.Model) > 256 {
			return errors.New("agent crew worker identifier is invalid")
		}
		if len(w.WorktreePath) > 4096 || len(w.Branch) > 256 || len(w.WorktreeMode) > 64 {
			return errors.New("agent crew worker worktree metadata exceeds maximum length")
		}
		if w.Lifecycle != "" && !IsValidAgentCrewWorkerLifecycle(w.Lifecycle) {
			return fmt.Errorf("unknown agent crew worker lifecycle %q", w.Lifecycle)
		}
		if len(w.ProgressNote) > AgentMaxCrewNoteBytes || len(w.LatestMail) > AgentMaxCrewNoteBytes || len(w.Error) > AgentMaxCrewNoteBytes {
			return errors.New("agent crew worker note exceeds maximum length")
		}
	}
	for _, g := range sum.Gates {
		if strings.TrimSpace(g.GateID) == "" || len(g.GateID) > 256 ||
			len(g.TaskID) > 256 || len(g.DispatchID) > 256 || len(g.WorkerLabel) > 256 {
			return errors.New("agent crew gate identifier is invalid")
		}
		if g.Status != "" && !IsValidAgentCrewGateStatus(g.Status) {
			return fmt.Errorf("unknown agent crew gate status %q", g.Status)
		}
		if len(g.Question) > AgentMaxCrewNoteBytes || len(g.Resolution) > AgentMaxCrewNoteBytes {
			return errors.New("agent crew gate text exceeds maximum length")
		}
	}
	return nil
}

func validateAgentCrewFields(msg AgentMessage) error {
	if len(msg.CrewID) > 256 || len(msg.DispatchID) > 256 || len(msg.GateID) > 256 || len(msg.CrewAction) > 64 {
		return errors.New("agent message identifier exceeds maximum length")
	}
	if len(msg.Message) > AgentMaxMessageBytes {
		return fmt.Errorf("agent message text exceeds %d bytes", AgentMaxMessageBytes)
	}
	if msg.MaxParallel < 0 || msg.MaxParallel > AgentMaxCrewParallel {
		return fmt.Errorf("agent max_parallel must be 0..%d", AgentMaxCrewParallel)
	}
	if len(msg.AllowedAgents) > AgentMaxCrewAllowedAgents {
		return fmt.Errorf("agent allowed_agents exceeds maximum of %d", AgentMaxCrewAllowedAgents)
	}
	for _, id := range msg.AllowedAgents {
		if strings.TrimSpace(id) == "" || len(id) > 256 {
			return errors.New("agent allowed_agents entry is invalid")
		}
	}
	if msg.Crew != nil {
		if err := validateAgentCrewSummary(*msg.Crew); err != nil {
			return err
		}
	}
	if len(msg.Crews) > AgentMaxCrewSummaryItems {
		return errors.New("agent crews list exceeds maximum count")
	}
	for _, c := range msg.Crews {
		if err := validateAgentCrewSummary(c); err != nil {
			return err
		}
	}
	if msg.Catalog != nil {
		if len(msg.Catalog.ActiveCrews) > AgentMaxCrewSummaryItems {
			return errors.New("agent catalog active_crews exceeds maximum count")
		}
		for _, c := range msg.Catalog.ActiveCrews {
			if err := validateAgentCrewSummary(c); err != nil {
				return err
			}
		}
	}

	switch msg.Type {
	case AgentMsgCrewStart:
		if strings.TrimSpace(msg.AgentID) == "" {
			return errors.New("agent crew_start requires agent_id")
		}
		if strings.TrimSpace(msg.Prompt) == "" && len(msg.AttachmentIDs) == 0 {
			return errors.New("agent crew_start requires prompt or attachments")
		}
		if msg.ApprovalPolicy != "" && !IsValidAgentApprovalPolicy(msg.ApprovalPolicy) {
			return fmt.Errorf("unknown agent approval_policy %q", msg.ApprovalPolicy)
		}
	case AgentMsgCrewAction:
		if strings.TrimSpace(msg.CrewID) == "" {
			return errors.New("agent crew_action requires crew_id")
		}
		if !IsValidAgentCrewAction(msg.CrewAction) {
			return fmt.Errorf("unknown agent crew_action %q", msg.CrewAction)
		}
	case AgentMsgCrewSend:
		if strings.TrimSpace(msg.CrewID) == "" {
			return errors.New("agent crew_send requires crew_id")
		}
		if strings.TrimSpace(msg.Prompt) == "" {
			return errors.New("agent crew_send requires prompt")
		}
	case AgentMsgCrewGateResolve:
		if strings.TrimSpace(msg.CrewID) == "" {
			return errors.New("agent crew_gate_resolve requires crew_id")
		}
		if strings.TrimSpace(msg.GateID) == "" {
			return errors.New("agent crew_gate_resolve requires gate_id")
		}
	case AgentMsgCrewSnapshot:
		if msg.Crew == nil || strings.TrimSpace(msg.Crew.CrewID) == "" {
			return errors.New("agent crew_snapshot requires crew payload")
		}
	}
	return nil
}
