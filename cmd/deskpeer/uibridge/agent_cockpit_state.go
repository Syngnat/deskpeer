package uibridge

// AgentApprovalState describes an interactive host approval request inside a turn.
type AgentApprovalState struct {
	ID        string
	TaskID    string
	RunID     string
	Action    string
	ToolName  string
	Title     string
	Detail    string
	Risk      string // "low", "medium", "high"
	Reason    string
	ExpiresAt int64
	Decision  string // "", "allow_once", "allow_session", "allow_always", "deny"
	OptionID  string
	Options   []AgentApprovalOptionState
}

// AgentArtifactState describes a host snapshot or generated output artifact.
type AgentArtifactState struct {
	ID           string
	Name         string
	MimeType     string
	Size         int64
	Sha256       string
	IsImage      bool
	RelPath      string
	Kind         string // "snapshot", "file", "output"
	Width        int
	Height       int
	AttachmentID string
	Loading      bool
	Progress     float32
	ErrorText    string
	Data         []byte
}

// AgentEscalateHintState describes an optional escalation suggestion from the host.
type AgentEscalateHintState struct {
	Target string // "desktop", "files", "shell"
	Cwd    string
	Reason string
}

// AgentDiffHunkState describes one unified diff hunk inside a changed file.
type AgentDiffHunkState struct {
	Header   string
	OldStart int
	OldLines int
	NewStart int
	NewLines int
	Lines    []string
}

// AgentDiffFileState describes a single changed file in the workspace Git diff.
type AgentDiffFileState struct {
	Path      string
	OldPath   string
	Status    string // "M", "A", "D", "R", "?"
	Additions int
	Deletions int
	Binary    bool
	Truncated bool
	Hunks     []AgentDiffHunkState
}

// AgentDiffState holds the workspace Git diff drawer state.
type AgentDiffState struct {
	Open           bool
	Loading        bool
	ErrorText      string
	IsGitRepo      bool
	Branch         string
	HeadSHA        string
	TotalFiles     int
	TotalAdditions int
	TotalDeletions int
	Truncated      bool
	CheckpointID   string
	ExpandedFiles  map[string]bool
	Files          []AgentDiffFileState
}

// AgentFilePreviewState holds the read-only line-numbered file preview modal state.
type AgentFilePreviewState struct {
	Open       bool
	Loading    bool
	ErrorText  string
	Path       string
	Content    string
	StartLine  int
	EndLine    int
	TotalLines int
	Size       int64
	Truncated  bool
	Binary     bool
	Language   string
}

// AgentFileMatchState represents one fuzzy workspace file match for @ mentions.
type AgentFileMatchState struct {
	Path  string
	Name  string
	Size  int64
	Score int
}

// AgentTaskState summarizes one host-owned background Agent CLI task.
type AgentTaskState struct {
	TaskID          string
	RunID           string
	AgentID         string
	AgentName       string
	Cwd             string
	ConversationID  string
	Title           string
	Status          string // "running", "awaiting_approval", "awaiting_input", "done", "error", "cancelled"
	Mode            string
	ApprovalPolicy  string
	ChangedFiles    int
	CheckpointID    string
	LastSeq         int64
	UpdatedLabel    string
	ErrorText       string
	PendingApproval *AgentApprovalState
	PendingQuestion *AgentQuestionState
}

// AgentReviewFindingState represents one checkable cross-review finding.
type AgentReviewFindingState struct {
	ID         string
	Severity   string // "critical", "high", "medium", "low", "info"
	File       string
	Line       int
	Title      string
	Detail     string
	Suggestion string
	Selected   bool
}

// AgentReviewState holds the multi-agent cross-review modal state.
type AgentReviewState struct {
	Open              bool
	Loading           bool
	ErrorText         string
	ReviewerAgentID   string
	ReviewerAgentName string
	Summary           string
	RawOutput         string
	DurationMs        int64
	Findings          []AgentReviewFindingState
}

// AgentSlashCommand describes a built-in DeskPeer or host CLI / slash command.
type AgentSlashCommand struct {
	Command     string
	Description string
	Scope       string // "cli" or "deskpeer"
}

// AgentFilePathRef represents a clickable file:line reference extracted from text.
type AgentFilePathRef struct {
	Path  string
	Line  int
	Label string
}

// AgentCockpitState holds all 6-pillar Pocket Local AI Cockpit UI state.
type AgentCockpitState struct {
	ApprovalPolicy   string // "balanced", "safe_auto", "strict"
	SupportsSnapshot bool
	SupportsTasks    bool
	SnapshotLoading  bool
	LatestSnapshot   *AgentArtifactState
	PreviewArtifact  *AgentArtifactState
	Diff             AgentDiffState
	FilePreview      AgentFilePreviewState
	AtMenuOpen       bool
	AtQuery          string
	AtLoading        bool
	AtMatches        []AgentFileMatchState
	SlashMenuOpen    bool
	SlashCommands    []AgentSlashCommand
	ActiveMenuIndex  int
	ArmedConfirmKey  string
	TasksOpen        bool
	TasksLoading     bool
	ActiveTaskID     string
	Tasks            []AgentTaskState
	HandoffOpen      bool
	HandoffNote      string
	Review           AgentReviewState
	HostFilePicker   AgentHostFilePickerState
	CanEscalate      bool
	Upgrade          AgentUpgradeState
}

// AgentCockpitActions exposes nil-safe callbacks for all 6-pillar Cockpit features.
type AgentCockpitActions struct {
	ToggleToolsGroup       func(msgID string)
	OpenDiff               func()
	CloseDiff              func()
	RefreshDiff            func()
	ToggleDiffFileExpand   func(path string)
	RevertDiffFile         func(path string)
	OpenFilePreview        func(path string, line int)
	CloseFilePreview       func()
	StepComposerMenu       func(delta int)
	SelectSlashCommand     func(cmd string)
	SelectAtFile           func(path string)
	CaptureSnapshot        func()
	AttachSnapshotToPrompt func(artifactID string)
	DownloadArtifact       func(artifactID, relPath string)
	PreviewArtifact        func(artifactID string)
	CloseArtifactPreview   func()
	SaveArtifactLocal      func(artifactID string)
	SelectApprovalPolicy   func(policy string)
	DecideApproval         func(taskID, runID, approvalID, decision string)
	DecideApprovalOption   func(taskID, runID, approvalID, decision, optionID string)
	ToggleQuestionChoice   func(questionID, itemID, choiceID string)
	ChangeQuestionOther    func(questionID, itemID, text string)
	SubmitQuestion         func(taskID, runID, questionID string)
	CancelQuestion         func(taskID, runID, questionID string)
	RollbackCheckpoint     func(checkpointID string)
	ToggleTasksDrawer      func()
	RefreshTasks           func()
	SubscribeTask          func(taskID string)
	CancelTask             func(taskID string)
	DeleteTask             func(taskID string)
	OpenHandoffModal       func()
	CloseHandoffModal      func()
	ChangeHandoffNote      func(note string)
	SubmitHandoff          func(targetAgentID, note string)
	OpenCrossReview        func(reviewerAgentID string)
	RunCrossReviewInline   func(reviewerAgentID string)
	CloseCrossReview       func()
	ToggleReviewFinding    func(findingID string)
	FixSelectedFindings    func()
	OpenHostFilePicker     func()
	CloseHostFilePicker    func()
	BrowseHostFiles        func(path string, allDisks bool)
	ChangeHostFileQuery    func(query string)
	AttachHostFile         func(path string)
	EscalateSession        func(target string) // "desktop", "files", "shell"
	EscalateSessionAt      func(target, cwd string)
	Upgrade                AgentUpgradeActions
}

// Safe returns a copy of AgentCockpitActions with all nil callbacks replaced by no-ops.
func (a AgentCockpitActions) Safe() AgentCockpitActions {
	out := a
	if out.ToggleToolsGroup == nil {
		out.ToggleToolsGroup = func(string) {}
	}
	if out.OpenDiff == nil {
		out.OpenDiff = func() {}
	}
	if out.CloseDiff == nil {
		out.CloseDiff = func() {}
	}
	if out.RefreshDiff == nil {
		out.RefreshDiff = func() {}
	}
	if out.ToggleDiffFileExpand == nil {
		out.ToggleDiffFileExpand = func(string) {}
	}
	if out.RevertDiffFile == nil {
		out.RevertDiffFile = func(string) {}
	}
	if out.OpenFilePreview == nil {
		out.OpenFilePreview = func(string, int) {}
	}
	if out.CloseFilePreview == nil {
		out.CloseFilePreview = func() {}
	}
	if out.StepComposerMenu == nil {
		out.StepComposerMenu = func(int) {}
	}
	if out.SelectSlashCommand == nil {
		out.SelectSlashCommand = func(string) {}
	}
	if out.SelectAtFile == nil {
		out.SelectAtFile = func(string) {}
	}
	if out.CaptureSnapshot == nil {
		out.CaptureSnapshot = func() {}
	}
	if out.AttachSnapshotToPrompt == nil {
		out.AttachSnapshotToPrompt = func(string) {}
	}
	if out.DownloadArtifact == nil {
		out.DownloadArtifact = func(string, string) {}
	}
	if out.PreviewArtifact == nil {
		out.PreviewArtifact = func(string) {}
	}
	if out.CloseArtifactPreview == nil {
		out.CloseArtifactPreview = func() {}
	}
	if out.SaveArtifactLocal == nil {
		out.SaveArtifactLocal = func(string) {}
	}
	if out.SelectApprovalPolicy == nil {
		out.SelectApprovalPolicy = func(string) {}
	}
	if out.DecideApproval == nil {
		out.DecideApproval = func(string, string, string, string) {}
	}
	if out.DecideApprovalOption == nil {
		out.DecideApprovalOption = func(tid, rid, aid, dec, _ string) {
			out.DecideApproval(tid, rid, aid, dec)
		}
	}
	if out.ToggleQuestionChoice == nil {
		out.ToggleQuestionChoice = func(string, string, string) {}
	}
	if out.ChangeQuestionOther == nil {
		out.ChangeQuestionOther = func(string, string, string) {}
	}
	if out.SubmitQuestion == nil {
		out.SubmitQuestion = func(string, string, string) {}
	}
	if out.CancelQuestion == nil {
		out.CancelQuestion = func(string, string, string) {}
	}
	if out.RollbackCheckpoint == nil {
		out.RollbackCheckpoint = func(string) {}
	}
	if out.ToggleTasksDrawer == nil {
		out.ToggleTasksDrawer = func() {}
	}
	if out.RefreshTasks == nil {
		out.RefreshTasks = func() {}
	}
	if out.SubscribeTask == nil {
		out.SubscribeTask = func(string) {}
	}
	if out.CancelTask == nil {
		out.CancelTask = func(string) {}
	}
	if out.DeleteTask == nil {
		out.DeleteTask = func(string) {}
	}
	if out.OpenHandoffModal == nil {
		out.OpenHandoffModal = func() {}
	}
	if out.CloseHandoffModal == nil {
		out.CloseHandoffModal = func() {}
	}
	if out.ChangeHandoffNote == nil {
		out.ChangeHandoffNote = func(string) {}
	}
	if out.SubmitHandoff == nil {
		out.SubmitHandoff = func(string, string) {}
	}
	if out.OpenCrossReview == nil {
		out.OpenCrossReview = func(string) {}
	}
	if out.RunCrossReviewInline == nil {
		out.RunCrossReviewInline = func(string) {}
	}
	if out.CloseCrossReview == nil {
		out.CloseCrossReview = func() {}
	}
	if out.ToggleReviewFinding == nil {
		out.ToggleReviewFinding = func(string) {}
	}
	if out.FixSelectedFindings == nil {
		out.FixSelectedFindings = func() {}
	}
	if out.EscalateSession == nil {
		out.EscalateSession = func(string) {}
	}
	if out.EscalateSessionAt == nil {
		out.EscalateSessionAt = func(target, _ string) {
			out.EscalateSession(target)
		}
	}
	fillHostFilePickerActionDefaults(&out)
	out.Upgrade = out.Upgrade.Safe()
	return out
}
