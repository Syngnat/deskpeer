package uibridge

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/terminal"
)

// AgentOption describes one whitelisted remote Agent CLI selectable in a session.
type AgentOption struct {
	ID             string
	Name           string
	Kind           string
	Version        string
	Available      bool
	Disabled       bool
	StatusReason   string
	SupportsStream bool
	SupportsPty    bool
	Modes          []string
	DefaultMode    string
	SlashCommands  []AgentSlashCommand
}

// Selectable reports whether this agent can currently be invoked on the host.
func (o AgentOption) Selectable() bool {
	return o.Available && !o.Disabled
}

// AgentDirItem represents an allowed root or immediate subdirectory returned by the host.
type AgentDirItem struct {
	Name        string
	Path        string
	HasChildren bool
}

// AgentHistoryOption describes one host-local resumable Agent conversation.
type AgentHistoryOption struct {
	AgentID        string
	Cwd            string
	ConversationID string
	Title          string
	UpdatedLabel   string
	Source         string // "deskpeer" or "native"
	Origin         string // "deskpeer", "cli", or "client"
}

// AgentToolCardState describes a single tool call inside an assistant turn.
type AgentToolCardState struct {
	ID       string
	Name     string
	Summary  string
	Output   string
	Status   string // "running", "success", "error"
	Expanded bool
}

// AgentMessageBlock preserves the chronological interleaved order of text and tool blocks.
type AgentMessageBlock struct {
	Kind   string // "text" or "tool"
	Text   string
	ToolID string
}

// AgentAttachmentState describes a pending or sent image/file attachment in an
// Agent CLI conversation.
type AgentAttachmentState struct {
	ID          string
	Name        string
	MimeType    string
	Size        int64
	IsImage     bool
	RelPath     string
	PreviewData []byte
	Uploading   bool
	Progress    float32
	Ready       bool
	ErrorText   string
}

// AgentChatMessageState describes one user or assistant message in the chat timeline.
type AgentChatMessageState struct {
	ID               string
	Role             string // "user" or "assistant"
	AgentID          string
	AgentName        string
	Text             string
	Attachments      []AgentAttachmentState
	Thinking         string
	ThinkingExpanded bool
	Tools            []AgentToolCardState
	ToolsExpanded    bool
	Blocks           []AgentMessageBlock
	Streaming        bool
	Model            string
	StatusText       string
	ErrorText        string
	DurationMs       int64
	InputTokens      int
	OutputTokens     int
	CheckpointID     string
	ChangedFiles     int
	Additions        int
	Deletions        int
	Approval         *AgentApprovalState
	Artifacts        []AgentArtifactState
	EscalateHint     *AgentEscalateHintState
}

// AgentSessionState carries the read-only snapshot for a dual-mode Remote Agent CLI session.
type AgentSessionState struct {
	Active               bool
	Ready                bool
	CatalogLoaded        bool
	ViewMode             int // 0=chat stream, 1=raw CLI PTY
	Agents               []AgentOption
	SelectedAgentID      string
	SelectedMode         string
	AllowedRoots         []string
	DiscoveredWorkspaces []AgentDiscoveredWorkspaceOption
	CanManageRoots       bool
	RemoteRootDraft      string
	CurrentCwd           string
	BrowseDir            string
	DirEntries           []AgentDirItem
	DirPickerOpen          bool
	WorkspaceQuery         string
	HistoryOpen            bool
	HistoryScope           int    // 0=current workspace, 1=all workspaces
	HistoryOrigin          string // ""=all, "cli", "client"
	HistoryQuery           string
	ConversationID         string
	RecentSessions         []AgentHistoryOption
	Messages               []AgentChatMessageState
	PendingAttachments     []AgentAttachmentState
	Draft                  string
	ComposerHandle         *ui.Handle
	ComposerFocusRequested bool
	Running                bool
	StatusBanner           string
	ErrorText              string
	Cockpit                AgentCockpitState

	// Constrained Agent PTY mode state
	PtyAlive          bool
	PtyReady          bool
	PtyMouseTracking  bool
	PtyTitle          string
	PtyLines          []string
	PtyStyledLines    []terminal.StyledLine
	PtySelection      TerminalSelection
	PtyCurRow         int
	PtyCurCol         int
	PtyDraft          string
	PtyExited         bool
	PtyExitCode       int
	PtyError          string
	PtyHandle         *ui.Handle
	PtyFocusRequested bool

	// UI-thread scroll tracking hooks (managed by sessionAgentState)
	ChatScroll        *ui.ScrollState
	PtyScroll         *ui.ScrollState
	ChatScrollFollow  bool
	PtyScrollFollow   bool
	ChatForceToBottom bool
}

// AgentSessionActions exposes nil-safe callbacks for the dual-mode Agent CLI session UI.
type AgentSessionActions struct {
	SelectAgent      func(agentID string)
	SelectMode       func(mode string)
	SwitchViewMode   func(mode int) // 0=chat, 1=pty
	RefreshCatalog   func()
	ToggleDirPicker      func()
	ChangeWorkspaceQuery func(string)
	SelectCwd            func(path string)
	BrowseSubdir         func(path string)
	AuthorizeRoot        func(path string)
	ChangeRemoteRoot     func(string)
	ToggleHistory        func()
	SetHistoryScope      func(int)
	SetHistoryOrigin     func(string)
	ChangeHistoryQuery   func(string)
	SelectHistory        func(agentID, conversationID string)
	NewChat              func()
	ChangeDraft          func(string)
	DismissComposerMenus func()
	SendPrompt           func()
	SubmitDraft      func(text string) bool
	CancelRun        func()
	ToggleToolCard      func(msgID, toolID string)
	ToggleThinking      func(msgID string)
	CopyText            func(text string)
	PickAttachments     func()
	PasteClipboardImage func()
	RemoveAttachment    func(id string)
	RetryMessage        func(msgID string)
	DismissError        func()
	ChangePtyDraft      func(string)
	SubmitPtyDraft   func()
	SendPtyKey       func(key string)
	HandlePtyInput   func(ev ui.InputEvent) bool
	HandlePtyPointer func(ev ui.InputEvent, padX, padY, fontSize, lineHeight float32) bool
	ResizePty        func(cols, rows int)
	PastePty         func()
	CopyPtyOutput    func()
	SelectAllPty     func()
	ClearPty         func()
	RestartPty       func()
	ExitPty          func()
	Cockpit          AgentCockpitActions
}

func (a AgentSessionActions) Safe() AgentSessionActions {
	out := a
	if out.SelectAgent == nil {
		out.SelectAgent = func(string) {}
	}
	if out.SelectMode == nil {
		out.SelectMode = func(string) {}
	}
	if out.SwitchViewMode == nil {
		out.SwitchViewMode = func(int) {}
	}
	if out.RefreshCatalog == nil {
		out.RefreshCatalog = func() {}
	}
	if out.ToggleDirPicker == nil {
		out.ToggleDirPicker = func() {}
	}
	if out.ChangeWorkspaceQuery == nil {
		out.ChangeWorkspaceQuery = func(string) {}
	}
	if out.SelectCwd == nil {
		out.SelectCwd = func(string) {}
	}
	if out.BrowseSubdir == nil {
		out.BrowseSubdir = func(string) {}
	}
	if out.AuthorizeRoot == nil {
		out.AuthorizeRoot = func(string) {}
	}
	if out.ChangeRemoteRoot == nil {
		out.ChangeRemoteRoot = func(string) {}
	}
	if out.ToggleHistory == nil {
		out.ToggleHistory = func() {}
	}
	if out.SetHistoryScope == nil {
		out.SetHistoryScope = func(int) {}
	}
	if out.SetHistoryOrigin == nil {
		out.SetHistoryOrigin = func(string) {}
	}
	if out.ChangeHistoryQuery == nil {
		out.ChangeHistoryQuery = func(string) {}
	}
	if out.SelectHistory == nil {
		out.SelectHistory = func(string, string) {}
	}
	if out.NewChat == nil {
		out.NewChat = func() {}
	}
	if out.ChangeDraft == nil {
		out.ChangeDraft = func(string) {}
	}
	if out.DismissComposerMenus == nil {
		out.DismissComposerMenus = func() {}
	}
	if out.SendPrompt == nil {
		out.SendPrompt = func() {}
	}
	if out.SubmitDraft == nil {
		out.SubmitDraft = func(text string) bool {
			out.ChangeDraft(text)
			out.SendPrompt()
			return true
		}
	}
	if out.CancelRun == nil {
		out.CancelRun = func() {}
	}
	if out.ToggleToolCard == nil {
		out.ToggleToolCard = func(string, string) {}
	}
	if out.ToggleThinking == nil {
		out.ToggleThinking = func(string) {}
	}
	if out.CopyText == nil {
		out.CopyText = func(string) {}
	}
	if out.PickAttachments == nil {
		out.PickAttachments = func() {}
	}
	if out.PasteClipboardImage == nil {
		out.PasteClipboardImage = func() {}
	}
	if out.RemoveAttachment == nil {
		out.RemoveAttachment = func(string) {}
	}
	if out.RetryMessage == nil {
		out.RetryMessage = func(string) {}
	}
	if out.DismissError == nil {
		out.DismissError = func() {}
	}
	if out.ChangePtyDraft == nil {
		out.ChangePtyDraft = func(string) {}
	}
	if out.SubmitPtyDraft == nil {
		out.SubmitPtyDraft = func() {}
	}
	if out.SendPtyKey == nil {
		out.SendPtyKey = func(string) {}
	}
	if out.HandlePtyInput == nil {
		out.HandlePtyInput = func(ui.InputEvent) bool { return false }
	}
	if out.HandlePtyPointer == nil {
		out.HandlePtyPointer = func(ui.InputEvent, float32, float32, float32, float32) bool { return false }
	}
	if out.ResizePty == nil {
		out.ResizePty = func(int, int) {}
	}
	if out.PastePty == nil {
		out.PastePty = func() {}
	}
	if out.CopyPtyOutput == nil {
		out.CopyPtyOutput = func() {}
	}
	if out.SelectAllPty == nil {
		out.SelectAllPty = func() {}
	}
	if out.ClearPty == nil {
		out.ClearPty = func() {}
	}
	if out.RestartPty == nil {
		out.RestartPty = func() {}
	}
	if out.ExitPty == nil {
		out.ExitPty = func() {}
	}
	out.Cockpit = out.Cockpit.Safe()
	return out
}
