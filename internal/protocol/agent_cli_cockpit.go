package protocol

import (
	"encoding/base64"
	"fmt"
	"strings"
)

const (
	// AgentMaxArtifactChunk caps raw binary bytes per artifact_chunk frame.
	// 32 KiB base64-encodes to ~43.7 KiB, strictly below AgentMaxMessageBytes (58 KiB)
	// and the 56 KiB host safety budget (LESSONS.md L-010).
	AgentMaxArtifactChunk = 32 * 1024

	// AgentMaxArtifactBytes caps a single artifact/snapshot downloaded over
	// DataChannelAgent (20 MiB).
	AgentMaxArtifactBytes = 20 * 1024 * 1024

	// AgentMaxFilePreviewBytes caps returned text content inside file_preview so
	// the entire JSON frame stays strictly below 56 KiB.
	AgentMaxFilePreviewBytes = 36 * 1024

	// AgentMaxFilePreviewLines caps how many lines read_file can return per call.
	AgentMaxFilePreviewLines = 400

	// AgentMaxSearchFilesLimit caps how many fuzzy file matches search_files returns.
	AgentMaxSearchFilesLimit = 100
)

const (
	AgentApprovalPolicyBalanced = "balanced"
	AgentApprovalPolicySafeAuto = "safe_auto"
	AgentApprovalPolicyStrict   = "strict"
)

const (
	AgentApprovalAllowOnce    = "allow_once"
	AgentApprovalAllowSession = "allow_session"
	AgentApprovalAllowAlways  = "allow_always"
	AgentApprovalDeny         = "deny"
)

const (
	AgentQuestionStatusSubmitted = "submitted"
	AgentQuestionStatusCancelled = "cancelled"
)

const (
	AgentMaxQuestionsPerRequest  = 16
	AgentMaxChoicesPerQuestion   = 32
	AgentMaxApprovalOptions      = 12
	AgentMaxQuestionAnswerRunes  = 4096
)

const (
	AgentRiskLow    = "low"
	AgentRiskMedium = "medium"
	AgentRiskHigh   = "high"
)

const (
	AgentTaskStatusRunning          = "running"
	AgentTaskStatusAwaitingApproval = "awaiting_approval"
	AgentTaskStatusAwaitingInput    = "awaiting_input"
	AgentTaskStatusDone             = "done"
	AgentTaskStatusError            = "error"
	AgentTaskStatusCancelled        = "cancelled"
)

const (
	AgentReviewSeverityCritical = "critical"
	AgentReviewSeverityHigh     = "high"
	AgentReviewSeverityMedium   = "medium"
	AgentReviewSeverityLow      = "low"
	AgentReviewSeverityInfo     = "info"
)

const (
	AgentEscalateDesktop = "desktop"
	AgentEscalateFiles   = "files"
	AgentEscalateShell   = "shell"
)

// NormalizeAgentApprovalPolicy normalizes an approval policy string, defaulting
// unknown or empty values to AgentApprovalPolicyBalanced.
func NormalizeAgentApprovalPolicy(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case AgentApprovalPolicySafeAuto:
		return AgentApprovalPolicySafeAuto
	case AgentApprovalPolicyStrict:
		return AgentApprovalPolicyStrict
	default:
		return AgentApprovalPolicyBalanced
	}
}

// IsValidAgentApprovalPolicy reports whether raw is a recognized approval policy.
func IsValidAgentApprovalPolicy(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case AgentApprovalPolicyBalanced, AgentApprovalPolicySafeAuto, AgentApprovalPolicyStrict:
		return true
	default:
		return false
	}
}

// IsValidAgentApprovalDecision reports whether raw is a recognized approval decision.
func IsValidAgentApprovalDecision(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case AgentApprovalAllowOnce, AgentApprovalAllowSession, AgentApprovalAllowAlways, AgentApprovalDeny:
		return true
	default:
		return false
	}
}

// IsValidAgentTaskStatus reports whether raw is a recognized background task status.
func IsValidAgentTaskStatus(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case AgentTaskStatusRunning,
		AgentTaskStatusAwaitingApproval,
		AgentTaskStatusAwaitingInput,
		AgentTaskStatusDone,
		AgentTaskStatusError,
		AgentTaskStatusCancelled:
		return true
	default:
		return false
	}
}

// AgentGitDiffHunk represents one unified diff hunk inside a changed file.
type AgentGitDiffHunk struct {
	Header   string   `json:"header,omitempty"`
	OldStart int      `json:"old_start,omitempty"`
	OldLines int      `json:"old_lines,omitempty"`
	NewStart int      `json:"new_start,omitempty"`
	NewLines int      `json:"new_lines,omitempty"`
	Lines    []string `json:"lines,omitempty"`
}

// AgentGitFileDiff describes one modified, added, deleted, renamed, or untracked
// workspace file returned by git_diff.
type AgentGitFileDiff struct {
	Path      string             `json:"path"`
	OldPath   string             `json:"old_path,omitempty"`
	Status    string             `json:"status"`
	Additions int                `json:"additions,omitempty"`
	Deletions int                `json:"deletions,omitempty"`
	Binary    bool               `json:"binary,omitempty"`
	Truncated bool               `json:"truncated,omitempty"`
	Hunks     []AgentGitDiffHunk `json:"hunks,omitempty"`
}

// AgentGitDiff summarizes the workspace Git working tree diff.
type AgentGitDiff struct {
	IsGitRepo      bool               `json:"is_git_repo,omitempty"`
	Branch         string             `json:"branch,omitempty"`
	HeadSHA        string             `json:"head_sha,omitempty"`
	TotalFiles     int                `json:"total_files,omitempty"`
	TotalAdditions int                `json:"total_additions,omitempty"`
	TotalDeletions int                `json:"total_deletions,omitempty"`
	Truncated      bool               `json:"truncated,omitempty"`
	Files          []AgentGitFileDiff `json:"files,omitempty"`
}

// AgentFilePreview holds a bounded text preview of a workspace file for
// clickable file:line inspection.
type AgentFilePreview struct {
	Path       string `json:"path"`
	Content    string `json:"content,omitempty"`
	StartLine  int    `json:"start_line,omitempty"`
	EndLine    int    `json:"end_line,omitempty"`
	TotalLines int    `json:"total_lines,omitempty"`
	Size       int64  `json:"size,omitempty"`
	Truncated  bool   `json:"truncated,omitempty"`
	Binary     bool   `json:"binary,omitempty"`
	Language   string `json:"language,omitempty"`
}

// AgentFileMatch represents one workspace file hit returned by search_files for
// @ mention autocomplete.
type AgentFileMatch struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Size  int64  `json:"size,omitempty"`
	Score int    `json:"score,omitempty"`
}

// AgentArtifact describes a downloadable output artifact or host display snapshot.
type AgentArtifact struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	MimeType     string `json:"mime_type,omitempty"`
	Size         int64  `json:"size,omitempty"`
	Sha256       string `json:"sha256,omitempty"`
	IsImage      bool   `json:"is_image,omitempty"`
	RelPath      string `json:"rel_path,omitempty"`
	Kind         string `json:"kind,omitempty"`
	Width        int    `json:"width,omitempty"`
	Height       int    `json:"height,omitempty"`
	AttachmentID string `json:"attachment_id,omitempty"`
}

// AgentApprovalOption describes one CLI-provided selectable permission action
// (e.g. allow once, allow in conversation, persist allow rule, or reject).
type AgentApprovalOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	Decision    string `json:"decision,omitempty"` // allow_once, allow_session, allow_always, deny
}

// AgentApprovalRequest describes a high-risk action or CLI tool permission
// request awaiting user confirmation in the chat stream.
type AgentApprovalRequest struct {
	ID        string                `json:"id"`
	Action    string                `json:"action"`
	ToolName  string                `json:"tool_name,omitempty"`
	Title     string                `json:"title"`
	Detail    string                `json:"detail,omitempty"`
	Risk      string                `json:"risk,omitempty"`
	Reason    string                `json:"reason,omitempty"`
	ExpiresAt int64                 `json:"expires_at,omitempty"`
	Decision  string                `json:"decision,omitempty"`
	OptionID  string                `json:"option_id,omitempty"`
	Options   []AgentApprovalOption `json:"options,omitempty"`
}

// AgentQuestionChoice describes one selectable choice inside an interactive AI
// confirmation or multiple-choice question.
type AgentQuestionChoice struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	Recommended bool   `json:"recommended,omitempty"`
}

// AgentQuestionItem describes a single prompt/question posed by the Agent CLI
// during a live turn (e.g. Antigravity ask_question, Claude AskUserQuestion,
// or Codex request_user_input).
type AgentQuestionItem struct {
	ID          string                `json:"id"`
	Header      string                `json:"header,omitempty"`
	Question    string                `json:"question"`
	MultiSelect bool                  `json:"multi_select,omitempty"`
	AllowOther  bool                  `json:"allow_other,omitempty"`
	Secret      bool                  `json:"secret,omitempty"`
	Options     []AgentQuestionChoice `json:"options,omitempty"`
}

// AgentQuestionAnswerItem carries the user's answer for a single question.
type AgentQuestionAnswerItem struct {
	QuestionID string   `json:"question_id"`
	Selected   []string `json:"selected,omitempty"`
	OtherText  string   `json:"other_text,omitempty"`
}

// AgentQuestionRequest describes an interactive multi-choice or user-input
// request emitted by an Agent CLI mid-turn.
type AgentQuestionRequest struct {
	ID        string                    `json:"id"`
	Title     string                    `json:"title,omitempty"`
	Message   string                    `json:"message,omitempty"`
	Questions []AgentQuestionItem       `json:"questions"`
	ExpiresAt int64                     `json:"expires_at,omitempty"`
	Status    string                    `json:"status,omitempty"` // "", "submitted", "cancelled"
	Answers   []AgentQuestionAnswerItem `json:"answers,omitempty"`
}

// AgentTaskSummary summarizes a host-owned background Agent CLI task for the
// multi-task Kanban board and reconnect replay.
type AgentTaskSummary struct {
	TaskID          string                `json:"task_id"`
	RunID           string                `json:"run_id,omitempty"`
	AgentID         string                `json:"agent_id"`
	AgentName       string                `json:"agent_name,omitempty"`
	Cwd             string                `json:"cwd"`
	ConversationID  string                `json:"conversation_id,omitempty"`
	Title           string                `json:"title,omitempty"`
	Status          string                `json:"status"`
	Mode            string                `json:"mode,omitempty"`
	ApprovalPolicy  string                `json:"approval_policy,omitempty"`
	ChangedFiles    int                   `json:"changed_files,omitempty"`
	CheckpointID    string                `json:"checkpoint_id,omitempty"`
	LastSeq         int64                 `json:"last_seq,omitempty"`
	CreatedAt       int64                 `json:"created_at,omitempty"`
	UpdatedAt       int64                 `json:"updated_at,omitempty"`
	Error           string                `json:"error,omitempty"`
	CrewID          string                `json:"crew_id,omitempty"`
	DispatchID      string                `json:"dispatch_id,omitempty"`
	CrewRole        string                `json:"crew_role,omitempty"`
	PendingApproval *AgentApprovalRequest `json:"pending_approval,omitempty"`
	PendingQuestion *AgentQuestionRequest `json:"pending_question,omitempty"`
}

// AgentReviewFinding represents one structured finding produced by adversarial
// multi-agent cross-review.
type AgentReviewFinding struct {
	ID         string `json:"id"`
	Severity   string `json:"severity"`
	File       string `json:"file,omitempty"`
	Line       int    `json:"line,omitempty"`
	Title      string `json:"title"`
	Detail     string `json:"detail,omitempty"`
	Suggestion string `json:"suggestion,omitempty"`
}

// AgentReviewResult carries structured findings from agent_cross_review.
type AgentReviewResult struct {
	ReviewerAgentID   string               `json:"reviewer_agent_id"`
	ReviewerAgentName string               `json:"reviewer_agent_name,omitempty"`
	Summary           string               `json:"summary,omitempty"`
	RawOutput         string               `json:"raw_output,omitempty"`
	DurationMs        int64                `json:"duration_ms,omitempty"`
	Findings          []AgentReviewFinding `json:"findings,omitempty"`
}

// AgentEscalateHint suggests seamless escalation to Desktop, Workspace Files,
// or Same-Cwd Shell when a workflow needs GUI, file browsing, or shell access.
type AgentEscalateHint struct {
	Target string `json:"target"`
	Cwd    string `json:"cwd,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// EncodeAgentArtifactData encodes raw artifact chunk bytes into base64 for
// AgentMessage.Data.
func EncodeAgentArtifactData(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	return base64.StdEncoding.EncodeToString(raw)
}

// DecodeAgentArtifactData decodes base64-encoded artifact chunk bytes from
// AgentMessage.Data and enforces the AgentMaxArtifactChunk size limit.
func DecodeAgentArtifactData(encoded string) ([]byte, error) {
	if encoded == "" {
		return nil, nil
	}
	if base64.StdEncoding.DecodedLen(len(encoded)) > AgentMaxArtifactChunk+4 {
		return nil, fmt.Errorf("agent artifact chunk exceeds %d bytes", AgentMaxArtifactChunk)
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("decode agent artifact chunk: %w", err)
	}
	if len(raw) > AgentMaxArtifactChunk {
		return nil, fmt.Errorf("agent artifact chunk exceeds %d bytes", AgentMaxArtifactChunk)
	}
	return raw, nil
}
