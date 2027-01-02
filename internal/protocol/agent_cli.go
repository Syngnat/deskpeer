package protocol

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	// AgentMaxMessageBytes caps a single JSON frame sent over DataChannelAgent
	// strictly below the 64 KiB WebRTC SCTP safe frame limit (LESSONS.md L-010).
	AgentMaxMessageBytes = 58 * 1024

	// AgentMaxPtyChunk caps raw binary PTY bytes per pty_input/pty_output frame.
	// 42 KiB base64-encodes to exactly 56 KiB, leaving 2 KiB for JSON framing
	// inside AgentMaxMessageBytes.
	AgentMaxPtyChunk = 42 * 1024

	// AgentMaxEventTextBytes is a recommended safe upper bound for a single
	// AgentStreamEvent text or tool_output chunk before JSON escaping overhead.
	AgentMaxEventTextBytes = 40 * 1024

	// AgentMaxUploadChunk caps raw binary attachment bytes per upload_chunk frame.
	// 32 KiB base64-encodes to ~43.7 KiB, staying comfortably below
	// AgentMaxMessageBytes (58 KiB).
	AgentMaxUploadChunk = 32 * 1024

	// AgentMaxAttachmentBytes caps a single attachment uploaded to a remote
	// Agent CLI workspace (20 MiB).
	AgentMaxAttachmentBytes = 20 * 1024 * 1024

	// AgentMaxAttachmentsPerRun caps how many attachments can be attached to a
	// single Agent CLI prompt run.
	AgentMaxAttachmentsPerRun = 8
)

const (
	AgentMsgCatalog            = "catalog"
	AgentMsgListDirs           = "list_dirs"
	AgentMsgDirs               = "dirs"
	AgentMsgAddRoot            = "add_root"
	AgentMsgRun                = "run"
	AgentMsgCancel             = "cancel"
	AgentMsgEvent              = "event"
	AgentMsgHistoryList        = "history_list"
	AgentMsgHistory            = "history"
	AgentMsgHistoryLoad        = "history_load"
	AgentMsgHistoryMessages    = "history_messages"
	AgentMsgPtyOpen            = "pty_open"
	AgentMsgPtyReady           = "pty_ready"
	AgentMsgPtyInput           = "pty_input"
	AgentMsgPtyOutput          = "pty_output"
	AgentMsgPtyResize          = "pty_resize"
	AgentMsgPtyClose           = "pty_close"
	AgentMsgPtyExit            = "pty_exit"
	AgentMsgUploadStart        = "upload_start"
	AgentMsgUploadChunk        = "upload_chunk"
	AgentMsgUploadFinish       = "upload_finish"
	AgentMsgUploadAck          = "upload_ack"
	AgentMsgUploadCancel       = "upload_cancel"
	AgentMsgGitDiff            = "git_diff"
	AgentMsgGitDiffResult      = "git_diff_result"
	AgentMsgGitRevertFile      = "git_revert_file"
	AgentMsgGitRevertResult    = "git_revert_result"
	AgentMsgReadFile           = "read_file"
	AgentMsgFilePreview        = "file_preview"
	AgentMsgSearchFiles        = "search_files"
	AgentMsgSearchFilesResult  = "search_files_result"
	AgentMsgHostBrowse         = "host_browse"
	AgentMsgHostBrowseResult   = "host_browse_result"
	AgentMsgAttachHostFile     = "attach_host_file"
	AgentMsgHostSnapshot       = "host_snapshot"
	AgentMsgDownloadArtifact   = "download_artifact"
	AgentMsgArtifactMeta       = "artifact_meta"
	AgentMsgArtifactChunk      = "artifact_chunk"
	AgentMsgArtifactDone       = "artifact_done"
	AgentMsgApprovalDecision   = "approval_decision"
	AgentMsgQuestionAnswer     = "question_answer"
	AgentMsgRollbackCheckpoint = "rollback_checkpoint"
	AgentMsgRollbackResult     = "rollback_result"
	AgentMsgTaskList           = "task_list"
	AgentMsgTaskListResult     = "task_list_result"
	AgentMsgTaskSubscribe      = "task_subscribe"
	AgentMsgTaskSubscribed     = "task_subscribed"
	AgentMsgTaskCancel         = "task_cancel"
	AgentMsgTaskDelete         = "task_delete"
	AgentMsgTaskUpdate         = "task_update"
	AgentMsgHandoff                = "agent_handoff"
	AgentMsgHandoffResult          = "agent_handoff_result"
	AgentMsgCrossReview            = "agent_cross_review"
	AgentMsgReviewResult           = "review_result"
	AgentMsgManageAgent            = "manage_agent"
	AgentMsgManageAgentResult      = "manage_agent_result"
	AgentMsgGitStatus              = "git_status"
	AgentMsgGitStatusResult        = "git_status_result"
	AgentMsgGitStage               = "git_stage"
	AgentMsgGitCommit              = "git_commit"
	AgentMsgGitCheckout            = "git_checkout"
	AgentMsgGitActionResult        = "git_action_result"
	AgentMsgArenaRun               = "arena_run"
	AgentMsgArenaResult            = "arena_result"
	AgentMsgWorktreeList           = "worktree_list"
	AgentMsgWorktreeListResult     = "worktree_list_result"
	AgentMsgWorktreeApply          = "worktree_apply"
	AgentMsgWorktreeRemove         = "worktree_remove"
	AgentMsgWorktreeActionResult   = "worktree_action_result"
	AgentMsgWorkspaceContext       = "workspace_context"
	AgentMsgWorkspaceContextResult = "workspace_context_result"
	AgentMsgSessionMetaUpdate      = "session_meta_update"
	AgentMsgSessionMetaResult      = "session_meta_result"
	AgentMsgError                  = "error"
)

const (
	AgentEventSessionInit      = "session_init"
	AgentEventThinkingDelta    = "thinking_delta"
	AgentEventTextDelta        = "text_delta"
	AgentEventToolStart        = "tool_start"
	AgentEventToolUpdate       = "tool_update"
	AgentEventToolEnd          = "tool_end"
	AgentEventStatus           = "status"
	AgentEventApprovalRequest  = "approval_request"
	AgentEventApprovalResolved = "approval_resolved"
	AgentEventQuestionRequest  = "question_request"
	AgentEventQuestionResolved = "question_resolved"
	AgentEventTurnDone         = "turn_done"
	AgentEventError            = "error"
)

var validAgentMessageTypes = map[string]struct{}{
	AgentMsgCatalog:            {},
	AgentMsgListDirs:           {},
	AgentMsgDirs:               {},
	AgentMsgAddRoot:            {},
	AgentMsgRun:                {},
	AgentMsgCancel:             {},
	AgentMsgEvent:              {},
	AgentMsgHistoryList:        {},
	AgentMsgHistory:            {},
	AgentMsgHistoryLoad:        {},
	AgentMsgHistoryMessages:    {},
	AgentMsgPtyOpen:            {},
	AgentMsgPtyReady:           {},
	AgentMsgPtyInput:           {},
	AgentMsgPtyOutput:          {},
	AgentMsgPtyResize:          {},
	AgentMsgPtyClose:           {},
	AgentMsgPtyExit:            {},
	AgentMsgUploadStart:        {},
	AgentMsgUploadChunk:        {},
	AgentMsgUploadFinish:       {},
	AgentMsgUploadAck:          {},
	AgentMsgUploadCancel:       {},
	AgentMsgGitDiff:            {},
	AgentMsgGitDiffResult:      {},
	AgentMsgGitRevertFile:      {},
	AgentMsgGitRevertResult:    {},
	AgentMsgReadFile:           {},
	AgentMsgFilePreview:        {},
	AgentMsgSearchFiles:        {},
	AgentMsgSearchFilesResult:  {},
	AgentMsgHostBrowse:         {},
	AgentMsgHostBrowseResult:   {},
	AgentMsgAttachHostFile:     {},
	AgentMsgHostSnapshot:       {},
	AgentMsgDownloadArtifact:   {},
	AgentMsgArtifactMeta:       {},
	AgentMsgArtifactChunk:      {},
	AgentMsgArtifactDone:       {},
	AgentMsgApprovalDecision:   {},
	AgentMsgQuestionAnswer:     {},
	AgentMsgRollbackCheckpoint: {},
	AgentMsgRollbackResult:     {},
	AgentMsgTaskList:           {},
	AgentMsgTaskListResult:     {},
	AgentMsgTaskSubscribe:      {},
	AgentMsgTaskSubscribed:     {},
	AgentMsgTaskCancel:         {},
	AgentMsgTaskDelete:         {},
	AgentMsgTaskUpdate:         {},
	AgentMsgHandoff:                {},
	AgentMsgHandoffResult:          {},
	AgentMsgCrossReview:            {},
	AgentMsgReviewResult:           {},
	AgentMsgManageAgent:            {},
	AgentMsgManageAgentResult:      {},
	AgentMsgGitStatus:              {},
	AgentMsgGitStatusResult:        {},
	AgentMsgGitStage:               {},
	AgentMsgGitCommit:              {},
	AgentMsgGitCheckout:            {},
	AgentMsgGitActionResult:        {},
	AgentMsgArenaRun:               {},
	AgentMsgArenaResult:            {},
	AgentMsgWorktreeList:           {},
	AgentMsgWorktreeListResult:     {},
	AgentMsgWorktreeApply:          {},
	AgentMsgWorktreeRemove:         {},
	AgentMsgWorktreeActionResult:   {},
	AgentMsgWorkspaceContext:       {},
	AgentMsgWorkspaceContextResult: {},
	AgentMsgSessionMetaUpdate:      {},
	AgentMsgSessionMetaResult:      {},
	AgentMsgCrewStart:              {},
	AgentMsgCrewAction:             {},
	AgentMsgCrewSend:               {},
	AgentMsgCrewGateResolve:        {},
	AgentMsgCrewSnapshot:           {},
	AgentMsgCrewList:               {},
	AgentMsgCrewListResult:         {},
	AgentMsgError:                  {},
}

var validAgentEventKinds = map[string]struct{}{
	AgentEventSessionInit:      {},
	AgentEventThinkingDelta:    {},
	AgentEventTextDelta:        {},
	AgentEventToolStart:        {},
	AgentEventToolUpdate:       {},
	AgentEventToolEnd:          {},
	AgentEventStatus:           {},
	AgentEventApprovalRequest:  {},
	AgentEventApprovalResolved: {},
	AgentEventQuestionRequest:  {},
	AgentEventQuestionResolved: {},
	AgentEventTurnDone:         {},
	AgentEventError:            {},
}

// IsValidAgentMessageType reports whether msgType is a recognized DataChannelAgent
// message type.
func IsValidAgentMessageType(msgType string) bool {
	_, ok := validAgentMessageTypes[msgType]
	return ok
}

// IsValidAgentEventKind reports whether kind is a recognized AgentStreamEvent kind.
func IsValidAgentEventKind(kind string) bool {
	_, ok := validAgentEventKinds[kind]
	return ok
}

// AgentSlashCommandInfo describes one CLI-provided or skill-backed slash command.
type AgentSlashCommandInfo struct {
	Command     string `json:"command"`
	Description string `json:"description,omitempty"`
}

// AgentModelOption describes one selectable model exposed by a host Agent CLI.
type AgentModelOption struct {
	ID               string   `json:"id"`
	Label            string   `json:"label,omitempty"`
	Description      string   `json:"description,omitempty"`
	SupportedEfforts []string `json:"supported_efforts,omitempty"`
	DefaultEffort    string   `json:"default_effort,omitempty"`
}

// AgentDescriptor describes one whitelisted Agent CLI installed on the host.
type AgentDescriptor struct {
	ID               string                  `json:"id"`
	Name             string                  `json:"name"`
	Kind             string                  `json:"kind,omitempty"`
	Version          string                  `json:"version,omitempty"`
	Available        bool                    `json:"available"`
	Disabled         bool                    `json:"disabled,omitempty"`
	StatusReason     string                  `json:"status_reason,omitempty"`
	SupportsStream   bool                    `json:"supports_stream"`
	SupportsPty      bool                    `json:"supports_pty"`
	SupportsACP      bool                    `json:"supports_acp,omitempty"`
	SupportsImages   bool                    `json:"supports_images,omitempty"`
	InstallHint      string                  `json:"install_hint,omitempty"`
	Custom           bool                    `json:"custom,omitempty"`
	CustomMode       string                  `json:"custom_mode,omitempty"`
	BinaryPath       string                  `json:"binary_path,omitempty"`
	PromptArgs       []string                `json:"prompt_args,omitempty"`
	PTYArgs          []string                `json:"pty_args,omitempty"`
	ACPArgs          []string                `json:"acp_args,omitempty"`
	ExtraArgs        []string                `json:"extra_args,omitempty"`
	Modes            []string                `json:"modes,omitempty"`
	DefaultMode      string                  `json:"default_mode,omitempty"`
	Models           []AgentModelOption      `json:"models,omitempty"`
	DefaultModel     string                  `json:"default_model,omitempty"`
	ReasoningEfforts []string                `json:"reasoning_efforts,omitempty"`
	DefaultEffort    string                  `json:"default_effort,omitempty"`
	SlashCommands    []AgentSlashCommandInfo `json:"slash_commands,omitempty"`
}

// AgentDiscoveredWorkspace describes an existing local workspace directory
// discovered from host-native Agent CLI metadata (Claude Code, Codex, etc.).
type AgentDiscoveredWorkspace struct {
	Path         string   `json:"path"`
	AgentIDs     []string `json:"agent_ids,omitempty"`
	Allowed      bool     `json:"allowed,omitempty"`
	SessionCount int      `json:"session_count,omitempty"`
	LastUsedAt   int64    `json:"last_used_at,omitempty"`
}

// AgentCatalog summarizes the host's enabled Agent CLIs, allowed workspace roots,
// defaults, recent local sessions, and discovered native workspaces.
type AgentCatalog struct {
	Agents                []AgentDescriptor          `json:"agents,omitempty"`
	AllowedRoots          []string                   `json:"allowed_roots,omitempty"`
	DefaultAgentID        string                     `json:"default_agent_id,omitempty"`
	DefaultCwd            string                     `json:"default_cwd,omitempty"`
	RecentSessions        []AgentHistoryItem         `json:"recent_sessions,omitempty"`
	DiscoveredWorkspaces  []AgentDiscoveredWorkspace `json:"discovered_workspaces,omitempty"`
	CanManageRoots        bool                       `json:"can_manage_roots,omitempty"`
	CanManageAgents       bool                       `json:"can_manage_agents,omitempty"`
	AllowExternalGuest    bool                       `json:"allow_external_guest,omitempty"`
	AgentEnabled          bool                       `json:"agent_enabled,omitempty"`
	DefaultApprovalPolicy string                     `json:"default_approval_policy,omitempty"`
	SupportsSnapshot      bool                       `json:"supports_snapshot,omitempty"`
	SupportsTasks         bool                       `json:"supports_tasks,omitempty"`
	ActiveTasks           []AgentTaskSummary         `json:"active_tasks,omitempty"`
	SupportsCrew          bool                       `json:"supports_crew,omitempty"`
	ActiveCrews           []AgentCrewRunSummary      `json:"active_crews,omitempty"`
}

// AgentDirEntry represents one immediate subdirectory inside an allowed root.
type AgentDirEntry struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	HasChildren bool   `json:"has_children,omitempty"`
}

// AgentHostRoot describes a quick-access shortcut folder or drive on the remote
// host shown in the remote host file picker.
type AgentHostRoot struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Path  string `json:"path,omitempty"`
	Kind  string `json:"kind,omitempty"` // "workspace", "quick", "drive", "all"
}

// AgentHostEntry describes one folder or file inside a browsed directory on the
// remote host.
type AgentHostEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	IsDir   bool   `json:"is_dir,omitempty"`
	Size    int64  `json:"size,omitempty"`
	ModTime int64  `json:"mod_time,omitempty"`
	IsImage bool   `json:"is_image,omitempty"`
	Hidden  bool   `json:"hidden,omitempty"`
}

// AgentHistoryItem records one resumable host-local Agent CLI conversation.
// UpdatedAt is a Unix timestamp in seconds.
// Origin distinguishes where the conversation originated ("deskpeer", "cli", "client").
type AgentHistoryItem struct {
	AgentID        string `json:"agent_id"`
	Cwd            string `json:"cwd"`
	ConversationID string `json:"conversation_id"`
	Title          string `json:"title,omitempty"`
	UpdatedAt      int64  `json:"updated_at,omitempty"`
	Source         string `json:"source,omitempty"`
	Origin         string `json:"origin,omitempty"`
	Archived       bool   `json:"archived,omitempty"`
	Pinned         bool   `json:"pinned,omitempty"`
}

// AgentHistoryToolItem summarizes one tool invocation restored from
// a host-local Agent CLI conversation transcript.
type AgentHistoryToolItem struct {
	ID      string `json:"id,omitempty"`
	Name    string `json:"name"`
	Summary string `json:"summary,omitempty"`
	Output  string `json:"output,omitempty"`
	Status  string `json:"status,omitempty"` // "running", "success", or "error"
}

// AgentHistoryBlock preserves one chronological segment ("thinking", "text",
// or "tool") inside a restored assistant turn so multi-step replies render in
// exact execution order after history reload.
type AgentHistoryBlock struct {
	Kind   string `json:"kind"` // "thinking", "text", or "tool"
	Text   string `json:"text,omitempty"`
	ToolID string `json:"tool_id,omitempty"`
}

// AgentHistoryMessage represents one restored user or assistant message turn
// loaded from a host-local Agent CLI conversation transcript.
type AgentHistoryMessage struct {
	Role       string                 `json:"role"` // "user" or "assistant"
	Text       string                 `json:"text,omitempty"`
	Thinking   string                 `json:"thinking,omitempty"`
	Model      string                 `json:"model,omitempty"`
	Timestamp  int64                  `json:"timestamp,omitempty"`
	Tools      []AgentHistoryToolItem `json:"tools,omitempty"`
	Blocks     []AgentHistoryBlock    `json:"blocks,omitempty"`
	TotalTools int                    `json:"total_tools,omitempty"`
	InProgress bool                   `json:"in_progress,omitempty"`
}

// AgentStreamEvent normalizes streaming NDJSON and plain-text output from
// heterogeneous Agent CLIs into a single cross-platform event contract.
type AgentStreamEvent struct {
	Kind           string                `json:"kind"`
	Text           string                `json:"text,omitempty"`
	ConversationID string                `json:"conversation_id,omitempty"`
	Model          string                `json:"model,omitempty"`
	ToolID         string                `json:"tool_id,omitempty"`
	ToolName       string                `json:"tool_name,omitempty"`
	ToolSummary    string                `json:"tool_summary,omitempty"`
	ToolOutput     string                `json:"tool_output,omitempty"`
	ToolSuccess    *bool                 `json:"tool_success,omitempty"`
	Status         string                `json:"status,omitempty"`
	DurationMs     int64                 `json:"duration_ms,omitempty"`
	InputTokens    int                   `json:"input_tokens,omitempty"`
	OutputTokens   int                   `json:"output_tokens,omitempty"`
	ExitCode       int                   `json:"exit_code,omitempty"`
	Error          string                `json:"error,omitempty"`
	Seq            int64                 `json:"seq,omitempty"`
	CheckpointID   string                `json:"checkpoint_id,omitempty"`
	ChangedFiles   int                   `json:"changed_files,omitempty"`
	Additions      int                   `json:"additions,omitempty"`
	Deletions      int                   `json:"deletions,omitempty"`
	Approval       *AgentApprovalRequest `json:"approval,omitempty"`
	Question       *AgentQuestionRequest `json:"question,omitempty"`
	Artifacts      []AgentArtifact       `json:"artifacts,omitempty"`
	EscalateHint   *AgentEscalateHint    `json:"escalate_hint,omitempty"`
}

// AgentAttachment describes an image or file staged inside the remote host's
// allowed workspace directory for use by a remote Agent CLI run.
type AgentAttachment struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	MimeType string `json:"mime_type,omitempty"`
	Size     int64  `json:"size,omitempty"`
	IsImage  bool   `json:"is_image,omitempty"`
	RelPath  string `json:"rel_path,omitempty"`
}

// AgentMessage is exchanged over the reliable, ordered "agent" WebRTC
// DataChannel during remote Agent CLI sessions.
type AgentMessage struct {
	Type            string                `json:"type"`
	RequestID       string                `json:"request_id,omitempty"`
	RunID           string                `json:"run_id,omitempty"`
	AgentID         string                `json:"agent_id,omitempty"`
	Cwd             string                `json:"cwd,omitempty"`
	Prompt          string                `json:"prompt,omitempty"`
	ConversationID  string                `json:"conversation_id,omitempty"`
	Mode            string                `json:"mode,omitempty"`
	Model           string                `json:"model,omitempty"`
	ReasoningEffort string                `json:"reasoning_effort,omitempty"`
	Refresh         bool                  `json:"refresh,omitempty"`
	Catalog         *AgentCatalog         `json:"catalog,omitempty"`
	Dirs            []AgentDirEntry       `json:"dirs,omitempty"`
	Event           *AgentStreamEvent     `json:"event,omitempty"`
	Sessions        []AgentHistoryItem    `json:"sessions,omitempty"`
	Messages        []AgentHistoryMessage `json:"messages,omitempty"`
	HasMore         bool                  `json:"has_more,omitempty"`
	TotalMessages   int                   `json:"total_messages,omitempty"`
	InProgress      bool                  `json:"in_progress,omitempty"`
	Data            string                `json:"data,omitempty"`
	Cols            int                   `json:"cols,omitempty"`
	Rows            int                   `json:"rows,omitempty"`
	ExitCode        int                   `json:"exit_code,omitempty"`
	UploadID        string                `json:"upload_id,omitempty"`
	FileName        string                `json:"file_name,omitempty"`
	MimeType        string                `json:"mime_type,omitempty"`
	Size            int64                 `json:"size,omitempty"`
	Offset          int64                 `json:"offset,omitempty"`
	Sha256          string                `json:"sha256,omitempty"`
	Attachment      *AgentAttachment      `json:"attachment,omitempty"`
	AttachmentIDs   []string              `json:"attachment_ids,omitempty"`
	TaskID          string                `json:"task_id,omitempty"`
	Seq             int64                 `json:"seq,omitempty"`
	SinceSeq        int64                 `json:"since_seq,omitempty"`
	Replay          bool                  `json:"replay,omitempty"`
	Path            string                `json:"path,omitempty"`
	ParentPath      string                `json:"parent_path,omitempty"`
	Query           string                `json:"query,omitempty"`
	StartLine       int                   `json:"start_line,omitempty"`
	MaxLines        int                   `json:"max_lines,omitempty"`
	Limit           int                   `json:"limit,omitempty"`
	MonitorID       int                   `json:"monitor_id,omitempty"`
	MaxWidth        int                   `json:"max_width,omitempty"`
	CheckpointID    string                `json:"checkpoint_id,omitempty"`
	ApprovalPolicy  string                    `json:"approval_policy,omitempty"`
	ApprovalID      string                    `json:"approval_id,omitempty"`
	Decision        string                    `json:"decision,omitempty"`
	OptionID        string                    `json:"option_id,omitempty"`
	QuestionID      string                    `json:"question_id,omitempty"`
	Answers         []AgentQuestionAnswerItem `json:"answers,omitempty"`
	Cancelled       bool                      `json:"cancelled,omitempty"`
	ArtifactID      string                    `json:"artifact_id,omitempty"`
	SourceTaskID    string                `json:"source_task_id,omitempty"`
	SourceAgentID   string                `json:"source_agent_id,omitempty"`
	OK              bool                  `json:"ok,omitempty"`
	Message         string                `json:"message,omitempty"`
	Truncated       bool                  `json:"truncated,omitempty"`
	LastSeq         int64                 `json:"last_seq,omitempty"`
	GitDiff         *AgentGitDiff         `json:"git_diff,omitempty"`
	FilePreview     *AgentFilePreview     `json:"file_preview,omitempty"`
	Files           []AgentFileMatch      `json:"files,omitempty"`
	HostRoots       []AgentHostRoot       `json:"host_roots,omitempty"`
	HostEntries     []AgentHostEntry      `json:"host_entries,omitempty"`
	Artifact        *AgentArtifact        `json:"artifact,omitempty"`
	Tasks           []AgentTaskSummary    `json:"tasks,omitempty"`
	Task            *AgentTaskSummary     `json:"task,omitempty"`
	Review          *AgentReviewResult    `json:"review,omitempty"`
	RestoredFiles    []string               `json:"restored_files,omitempty"`
	RemovedFiles     []string               `json:"removed_files,omitempty"`
	UseWorktree      bool                   `json:"use_worktree,omitempty"`
	AgentIDs         []string               `json:"agent_ids,omitempty"`
	ManageAction     string                 `json:"manage_action,omitempty"`
	ManagePayload    *AgentManagePayload    `json:"manage_payload,omitempty"`
	Branch           string                 `json:"branch,omitempty"`
	CreateBranch     bool                   `json:"create_branch,omitempty"`
	Staged           bool                   `json:"staged,omitempty"`
	CommitMessage    string                 `json:"commit_message,omitempty"`
	CommitSHA        string                 `json:"commit_sha,omitempty"`
	GitStatus        *AgentGitStatus        `json:"git_status,omitempty"`
	WorktreePath     string                 `json:"worktree_path,omitempty"`
	Worktrees        []AgentWorktreeInfo    `json:"worktrees,omitempty"`
	ArenaID          string                 `json:"arena_id,omitempty"`
	ArenaEntries     []AgentArenaEntry      `json:"arena_entries,omitempty"`
	WorkspaceContext *AgentWorkspaceContext `json:"workspace_context,omitempty"`
	Pinned           *bool                  `json:"pinned,omitempty"`
	Deleted          *bool                  `json:"deleted,omitempty"`
	Title            string                 `json:"title,omitempty"`
	CrewID           string                 `json:"crew_id,omitempty"`
	DispatchID       string                 `json:"dispatch_id,omitempty"`
	GateID           string                 `json:"gate_id,omitempty"`
	CrewAction       string                 `json:"crew_action,omitempty"`
	AllowedAgents    []string               `json:"allowed_agents,omitempty"`
	MaxParallel      int                    `json:"max_parallel,omitempty"`
	Interrupt        bool                   `json:"interrupt,omitempty"`
	Crew             *AgentCrewRunSummary   `json:"crew,omitempty"`
	Crews            []AgentCrewRunSummary  `json:"crews,omitempty"`
	Error            string                 `json:"error,omitempty"`
	ErrorCode        string                 `json:"error_code,omitempty"`
}

// EncodeAgentUploadData encodes raw attachment chunk bytes into base64 for
// AgentMessage.Data.
func EncodeAgentUploadData(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	return base64.StdEncoding.EncodeToString(raw)
}

// DecodeAgentUploadData decodes base64-encoded attachment chunk bytes from
// AgentMessage.Data and enforces the AgentMaxUploadChunk size limit.
func DecodeAgentUploadData(encoded string) ([]byte, error) {
	if encoded == "" {
		return nil, nil
	}
	if base64.StdEncoding.DecodedLen(len(encoded)) > AgentMaxUploadChunk+4 {
		return nil, fmt.Errorf("agent upload chunk exceeds %d bytes", AgentMaxUploadChunk)
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("decode agent upload chunk: %w", err)
	}
	if len(raw) > AgentMaxUploadChunk {
		return nil, fmt.Errorf("agent upload chunk exceeds %d bytes", AgentMaxUploadChunk)
	}
	return raw, nil
}

// EncodeAgentPtyData encodes raw PTY stdin/stdout bytes into base64 for
// AgentMessage.Data.
func EncodeAgentPtyData(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	return base64.StdEncoding.EncodeToString(raw)
}

// DecodeAgentPtyData decodes base64-encoded PTY bytes from AgentMessage.Data
// and enforces the AgentMaxPtyChunk size limit.
func DecodeAgentPtyData(encoded string) ([]byte, error) {
	if encoded == "" {
		return nil, nil
	}
	if base64.StdEncoding.DecodedLen(len(encoded)) > AgentMaxPtyChunk+4 {
		return nil, fmt.Errorf("agent pty payload exceeds %d bytes", AgentMaxPtyChunk)
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("decode agent pty payload: %w", err)
	}
	if len(raw) > AgentMaxPtyChunk {
		return nil, fmt.Errorf("agent pty payload exceeds %d bytes", AgentMaxPtyChunk)
	}
	return raw, nil
}

// ValidateAgentMessage validates the structural and safety invariants of an
// AgentMessage before sending or after receiving it over DataChannelAgent.
func ValidateAgentMessage(msg AgentMessage) error {
	if !IsValidAgentMessageType(msg.Type) {
		return fmt.Errorf("unknown agent message type %q", msg.Type)
	}
	if len(msg.RequestID) > 256 || len(msg.RunID) > 256 || len(msg.AgentID) > 256 ||
		len(msg.ConversationID) > 256 || len(msg.Mode) > 128 || len(msg.Model) > 256 ||
		len(msg.ReasoningEffort) > 64 ||
		len(msg.UploadID) > 256 || len(msg.FileName) > 512 || len(msg.MimeType) > 128 ||
		len(msg.Sha256) > 128 || len(msg.ErrorCode) > 128 ||
		len(msg.TaskID) > 256 || len(msg.CheckpointID) > 256 || len(msg.ApprovalPolicy) > 64 ||
		len(msg.ApprovalID) > 256 || len(msg.Decision) > 64 || len(msg.OptionID) > 128 ||
		len(msg.QuestionID) > 256 || len(msg.ArtifactID) > 256 ||
		len(msg.SourceTaskID) > 256 || len(msg.SourceAgentID) > 256 || len(msg.Query) > 512 {
		return errors.New("agent message identifier exceeds maximum length")
	}
	if len(msg.Cwd) > 4096 || len(msg.Path) > 4096 || len(msg.ParentPath) > 4096 {
		return errors.New("agent message path exceeds maximum length")
	}
	if len(msg.Prompt) > AgentMaxMessageBytes {
		return fmt.Errorf("agent prompt exceeds %d bytes", AgentMaxMessageBytes)
	}
	if msg.Cols < 0 || msg.Rows < 0 {
		return errors.New("agent pty dimensions must be non-negative")
	}
	if msg.Size < 0 || msg.Offset < 0 || msg.Seq < 0 || msg.SinceSeq < 0 || msg.LastSeq < 0 ||
		msg.StartLine < 0 || msg.MaxLines < 0 || msg.Limit < 0 || msg.MonitorID < 0 || msg.MaxWidth < 0 || msg.TotalMessages < 0 {
		return errors.New("agent message numeric bounds must be non-negative")
	}
	for _, m := range msg.Messages {
		if m.TotalTools < 0 {
			return errors.New("agent history message total_tools must be non-negative")
		}
	}
	if len(msg.AttachmentIDs) > AgentMaxAttachmentsPerRun {
		return fmt.Errorf("agent run exceeds maximum of %d attachments", AgentMaxAttachmentsPerRun)
	}
	for _, aid := range msg.AttachmentIDs {
		if aid == "" || len(aid) > 256 {
			return errors.New("agent attachment_id is invalid")
		}
	}
	if err := validateAgentCrewFields(msg); err != nil {
		return err
	}

	switch msg.Type {
	case AgentMsgAddRoot:
		if msg.Cwd == "" {
			return errors.New("agent add_root requires cwd")
		}
	case AgentMsgHistoryLoad:
		if msg.ConversationID == "" {
			return errors.New("agent history_load requires conversation_id")
		}
	case AgentMsgRun:
		if msg.AgentID == "" {
			return errors.New("agent run requires agent_id")
		}
		if msg.Prompt == "" && len(msg.AttachmentIDs) == 0 {
			return errors.New("agent run requires prompt or attachments")
		}
		if msg.ApprovalPolicy != "" && !IsValidAgentApprovalPolicy(msg.ApprovalPolicy) {
			return fmt.Errorf("unknown agent approval_policy %q", msg.ApprovalPolicy)
		}
	case AgentMsgEvent:
		if msg.Event == nil {
			return errors.New("agent event message requires event payload")
		}
		if !IsValidAgentEventKind(msg.Event.Kind) {
			return fmt.Errorf("unknown agent event kind %q", msg.Event.Kind)
		}
		if len(msg.Event.Text) > AgentMaxMessageBytes || len(msg.Event.ToolOutput) > AgentMaxMessageBytes {
			return fmt.Errorf("agent event payload exceeds %d bytes", AgentMaxMessageBytes)
		}
		if msg.Event.Kind == AgentEventApprovalRequest && (msg.Event.Approval == nil || msg.Event.Approval.ID == "") {
			return errors.New("agent approval_request event requires approval.id")
		}
		if msg.Event.Approval != nil && len(msg.Event.Approval.Options) > AgentMaxApprovalOptions {
			return fmt.Errorf("agent approval options exceed maximum of %d", AgentMaxApprovalOptions)
		}
		if msg.Event.Kind == AgentEventQuestionRequest {
			if msg.Event.Question == nil || msg.Event.Question.ID == "" {
				return errors.New("agent question_request event requires question.id")
			}
			if len(msg.Event.Question.Questions) == 0 || len(msg.Event.Question.Questions) > AgentMaxQuestionsPerRequest {
				return fmt.Errorf("agent question_request must contain 1..%d questions", AgentMaxQuestionsPerRequest)
			}
			for _, q := range msg.Event.Question.Questions {
				if len(q.Options) > AgentMaxChoicesPerQuestion {
					return fmt.Errorf("agent question exceeds maximum of %d choices", AgentMaxChoicesPerQuestion)
				}
			}
		}
	case AgentMsgPtyOpen:
		if msg.AgentID == "" {
			return errors.New("agent pty_open requires agent_id")
		}
	case AgentMsgPtyInput, AgentMsgPtyOutput:
		if _, err := DecodeAgentPtyData(msg.Data); err != nil {
			return err
		}
	case AgentMsgPtyResize:
		if msg.Cols <= 0 || msg.Rows <= 0 {
			return errors.New("agent pty_resize requires positive cols and rows")
		}
	case AgentMsgUploadStart:
		if msg.UploadID == "" {
			return errors.New("agent upload_start requires upload_id")
		}
		if msg.FileName == "" {
			return errors.New("agent upload_start requires file_name")
		}
		if msg.Size > AgentMaxAttachmentBytes {
			return fmt.Errorf("agent attachment exceeds maximum size of %d bytes", AgentMaxAttachmentBytes)
		}
	case AgentMsgUploadChunk:
		if msg.UploadID == "" {
			return errors.New("agent upload_chunk requires upload_id")
		}
		if _, err := DecodeAgentUploadData(msg.Data); err != nil {
			return err
		}
	case AgentMsgUploadFinish, AgentMsgUploadCancel:
		if msg.UploadID == "" {
			return fmt.Errorf("agent %s requires upload_id", msg.Type)
		}
	case AgentMsgUploadAck:
		if msg.UploadID == "" || msg.Attachment == nil {
			return errors.New("agent upload_ack requires upload_id and attachment")
		}
	case AgentMsgGitRevertFile:
		if msg.Path == "" {
			return errors.New("agent git_revert_file requires path")
		}
	case AgentMsgReadFile:
		if msg.Path == "" {
			return errors.New("agent read_file requires path")
		}
	case AgentMsgAttachHostFile:
		if msg.Path == "" {
			return errors.New("agent attach_host_file requires path")
		}
	case AgentMsgDownloadArtifact:
		if msg.Path == "" && msg.ArtifactID == "" {
			return errors.New("agent download_artifact requires path or artifact_id")
		}
	case AgentMsgArtifactMeta:
		if msg.ArtifactID == "" || msg.Artifact == nil {
			return errors.New("agent artifact_meta requires artifact_id and artifact")
		}
	case AgentMsgArtifactChunk:
		if msg.ArtifactID == "" {
			return errors.New("agent artifact_chunk requires artifact_id")
		}
		if _, err := DecodeAgentArtifactData(msg.Data); err != nil {
			return err
		}
	case AgentMsgArtifactDone:
		if msg.ArtifactID == "" {
			return errors.New("agent artifact_done requires artifact_id")
		}
	case AgentMsgApprovalDecision:
		if msg.ApprovalID == "" {
			return errors.New("agent approval_decision requires approval_id")
		}
		if !IsValidAgentApprovalDecision(msg.Decision) {
			return fmt.Errorf("unknown agent approval decision %q", msg.Decision)
		}
	case AgentMsgQuestionAnswer:
		if msg.QuestionID == "" {
			return errors.New("agent question_answer requires question_id")
		}
		if !msg.Cancelled && len(msg.Answers) == 0 {
			return errors.New("agent question_answer requires answers unless cancelled")
		}
		if len(msg.Answers) > AgentMaxQuestionsPerRequest {
			return fmt.Errorf("agent question_answer exceeds maximum of %d answers", AgentMaxQuestionsPerRequest)
		}
		for _, ans := range msg.Answers {
			if ans.QuestionID == "" {
				return errors.New("agent question answer requires question_id")
			}
			if len(ans.QuestionID) > 256 || len(ans.OtherText) > AgentMaxQuestionAnswerRunes {
				return errors.New("agent question answer field exceeds maximum length")
			}
			if len(ans.Selected) > AgentMaxChoicesPerQuestion {
				return fmt.Errorf("agent question answer exceeds maximum of %d selections", AgentMaxChoicesPerQuestion)
			}
			for _, sel := range ans.Selected {
				if len(sel) > 1024 {
					return errors.New("agent question selection exceeds maximum length")
				}
			}
		}
	case AgentMsgRollbackCheckpoint:
		if msg.CheckpointID == "" {
			return errors.New("agent rollback_checkpoint requires checkpoint_id")
		}
	case AgentMsgTaskSubscribe, AgentMsgTaskCancel, AgentMsgTaskDelete:
		if msg.TaskID == "" {
			return fmt.Errorf("agent %s requires task_id", msg.Type)
		}
	case AgentMsgHandoff:
		if msg.AgentID == "" {
			return errors.New("agent agent_handoff requires target agent_id")
		}
		if msg.ApprovalPolicy != "" && !IsValidAgentApprovalPolicy(msg.ApprovalPolicy) {
			return fmt.Errorf("unknown agent approval_policy %q", msg.ApprovalPolicy)
		}
	case AgentMsgManageAgent:
		if strings.TrimSpace(msg.ManageAction) == "" {
			return errors.New("agent manage_agent requires manage_action")
		}
	case AgentMsgGitCommit:
		if strings.TrimSpace(msg.CommitMessage) == "" {
			return errors.New("agent git_commit requires commit_message")
		}
	case AgentMsgGitCheckout:
		if strings.TrimSpace(msg.Branch) == "" {
			return errors.New("agent git_checkout requires branch")
		}
	case AgentMsgArenaRun:
		if strings.TrimSpace(msg.Prompt) == "" {
			return errors.New("agent arena_run requires prompt")
		}
		if len(msg.AgentIDs) < 2 || len(msg.AgentIDs) > 8 {
			return errors.New("agent arena_run requires 2..8 agent_ids")
		}
		if msg.ApprovalPolicy != "" && !IsValidAgentApprovalPolicy(msg.ApprovalPolicy) {
			return fmt.Errorf("unknown agent approval_policy %q", msg.ApprovalPolicy)
		}
	case AgentMsgWorktreeApply, AgentMsgWorktreeRemove:
		if strings.TrimSpace(msg.WorktreePath) == "" {
			return fmt.Errorf("agent %s requires worktree_path", msg.Type)
		}
	case AgentMsgSessionMetaUpdate:
		if strings.TrimSpace(msg.ConversationID) == "" {
			return errors.New("agent session_meta_update requires conversation_id")
		}
	}
	return nil
}

// MarshalAgentMessage validates and marshals msg into a single DataChannelAgent
// JSON frame, rejecting frames larger than AgentMaxMessageBytes.
func MarshalAgentMessage(msg AgentMessage) ([]byte, error) {
	if err := ValidateAgentMessage(msg); err != nil {
		return nil, err
	}
	wire, err := json.Marshal(msg)
	if err != nil {
		return nil, fmt.Errorf("marshal agent message: %w", err)
	}
	if len(wire) > AgentMaxMessageBytes {
		return nil, fmt.Errorf("agent message frame size %d exceeds %d bytes", len(wire), AgentMaxMessageBytes)
	}
	return wire, nil
}

// UnmarshalAgentMessage decodes and validates a single DataChannelAgent JSON frame.
func UnmarshalAgentMessage(data []byte) (AgentMessage, error) {
	if len(data) == 0 {
		return AgentMessage{}, errors.New("agent message frame is empty")
	}
	if len(data) > AgentMaxMessageBytes {
		return AgentMessage{}, fmt.Errorf("agent message frame size %d exceeds %d bytes", len(data), AgentMaxMessageBytes)
	}
	var msg AgentMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		return AgentMessage{}, fmt.Errorf("decode agent message: %w", err)
	}
	if err := ValidateAgentMessage(msg); err != nil {
		return AgentMessage{}, err
	}
	return msg, nil
}
