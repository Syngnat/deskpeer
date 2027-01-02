package uibridge

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/terminal"
)

// AgentModelOption describes one host-selectable model for an Agent CLI.
type AgentModelOption struct {
	ID               string
	Label            string
	Description      string
	SupportedEfforts []string
	DefaultEffort    string
}

// AgentOption describes one whitelisted remote Agent CLI selectable in a session.
type AgentOption struct {
	ID               string
	Name             string
	Kind             string
	Version          string
	Available        bool
	Disabled         bool
	StatusReason     string
	SupportsStream   bool
	SupportsPty      bool
	SupportsACP      bool
	SupportsImages   bool
	InstallHint      string
	Custom           bool
	CustomMode       string
	Modes            []string
	DefaultMode      string
	Models           []AgentModelOption
	DefaultModel     string
	ReasoningEfforts []string
	DefaultEffort    string
	SlashCommands    []AgentSlashCommand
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
	UpdatedAt      int64
	UpdatedLabel   string
	Source         string // "deskpeer" or "native"
	Origin         string // "deskpeer", "cli", or "client"
	Archived       bool
	Pinned         bool
	LiveStatus     string // "", "running", "awaiting_approval", "awaiting_input", "unread_done"
}

// AgentToolCardState describes a single tool call inside an assistant turn.
type AgentToolCardState struct {
	ID          string
	Name        string
	Summary     string
	Output      string
	Status      string // "running", "success", "error"
	Expanded    bool
	UserToggled bool
	FullOutput  bool
}

// AgentMessageBlock preserves the chronological interleaved order of thinking,
// text, tool, approval, and question blocks.
type AgentMessageBlock struct {
	Kind       string // "thinking", "text", "tool", "approval", "question"
	Text       string
	ToolID     string
	ApprovalID string
	QuestionID string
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
	CanRetry    bool
	ErrorText   string
}

// AgentChatMessageState describes one user or assistant message in the chat timeline.
type AgentChatMessageState struct {
	ID                  string
	Role                string // "user" or "assistant"
	AgentID             string
	AgentName           string
	Text                string
	Attachments         []AgentAttachmentState
	Thinking            string
	ThinkingExpanded    bool
	ThinkingUserToggled bool
	Tools               []AgentToolCardState
	ToolsExpanded       bool
	ToolsUserToggled    bool
	Blocks              []AgentMessageBlock
	BlockExpanded       map[string]bool
	Streaming           bool
	ActivePhase         string // "starting", "thinking", "tool", "text"
	ElapsedMs           int64
	Cancelled           bool
	Model               string
	StatusText          string
	ErrorText           string
	DurationMs          int64
	InputTokens         int
	OutputTokens        int
	CheckpointID        string
	ChangedFiles        int
	Additions           int
	Deletions           int
	Approval            *AgentApprovalState
	Approvals           []AgentApprovalState
	ApprovalsExpanded   map[string]bool
	Questions           []AgentQuestionState
	Artifacts           []AgentArtifactState
	EscalateHint        *AgentEscalateHintState
}

// AgentSessionState carries the read-only snapshot for a dual-mode Remote Agent CLI session.
type AgentSessionState struct {
	Active                 bool
	Ready                  bool
	CatalogLoaded          bool
	ViewMode               int // 0=chat stream, 1=raw CLI PTY
	Agents                 []AgentOption
	SelectedAgentID        string
	SelectedMode           string
	SelectedModel          string
	SelectedEffort         string
	ModelPickerOpen        bool
	ModelQuery             string
	EffortPickerOpen       bool
	AllowedRoots           []string
	DiscoveredWorkspaces   []AgentDiscoveredWorkspaceOption
	CanManageRoots         bool
	RemoteRootDraft        string
	CurrentCwd             string
	BrowseDir              string
	DirEntries             []AgentDirItem
	DirPickerOpen          bool
	WorkspaceQuery         string
	SidebarOpen            bool
	SidebarWidth           float32
	SidebarHideEmpty       bool   // hide zero-session workspaces from the project tree
	ArchiveFilter          string // "active", "archived", or "all"
	OverviewOpen           bool
	OverviewExpanded       map[string]bool
	SidebarAddRootOpen     bool
	SidebarQuery           string
	SidebarCollapsedGroups map[string]bool
	SidebarExpandedAll     map[string]bool
	HistoryOpen            bool
	HistoryScope           int    // 0=current workspace, 1=all workspaces
	HistoryOrigin          string // ""=all, "cli", "client"
	HistoryQuery           string
	ConversationID         string
	RecentSessions         []AgentHistoryOption
	Messages               []AgentChatMessageState
	PendingAttachments     []AgentAttachmentState
	Draft                  string
	IMEComposing           bool
	ComposerHandle         *ui.Handle
	ComposerFocusRequested bool
	ComposerSyncPending    bool
	Running                bool
	ExternalInProgress     bool
	StatusBanner           string
	ErrorText              string
	ConversationStatuses   map[string]string
	Cockpit                AgentCockpitState
	SupportsCrew           bool
	CrewModeEnabled        bool
	CrewAllowedAgents      []string
	CrewMaxParallel        int
	CrewPoolOpen           bool
	ActiveCrew             *AgentCrewViewState
	Crews                  []AgentCrewViewState
	CrewDockCollapsed      bool
	InspectingCrewWorker   *AgentCrewWorkerViewState

	// Constrained Agent PTY mode state
	PtyAlive          bool
	PtyReady          bool
	PtyMouseTracking  bool
	PtyModel          string
	PtyEffort         string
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
	ChatScroll          *ui.ScrollState
	PtyScroll           *ui.ScrollState
	ChatScrollFollow    bool
	ChatAutoFollow      bool
	ChatHasNewOutput    bool
	PtyScrollFollow     bool
	ChatForceToBottom   bool
	ScrollToMessageID   string
	ActiveTimelineMsgID string
}

// AgentSessionActions exposes nil-safe callbacks for the dual-mode Agent CLI session UI.
type AgentSessionActions struct {
	SelectAgent                func(agentID string)
	SelectMode                 func(mode string)
	SelectModel                func(model string)
	SelectEffort               func(effort string)
	ToggleModelPicker          func()
	ChangeModelQuery           func(query string)
	ToggleEffortPicker         func()
	SwitchViewMode             func(mode int) // 0=chat, 1=pty
	RefreshCatalog             func()
	ToggleDirPicker            func()
	ChangeWorkspaceQuery       func(string)
	ToggleSidebar              func()
	ResizeSidebar              func(width float32)
	ToggleOverview             func()
	ToggleOverviewSection      func(section string)
	ScrollToMessage            func(msgID string)
	ScrollToBottom             func()
	ToggleSidebarGroup         func(path string)
	ToggleSidebarShowAll       func(path string)
	SetSidebarShowEmpty        func(show bool)
	ToggleSidebarAddRoot       func()
	ChangeSidebarQuery         func(string)
	NewChatInWorkspace         func(cwd string)
	SelectCwd                  func(path string)
	BrowseSubdir               func(path string)
	AuthorizeRoot              func(path string)
	ChangeRemoteRoot           func(string)
	ToggleHistory              func()
	SetHistoryScope            func(int)
	SetHistoryOrigin           func(string)
	SetArchiveFilter           func(filter string)
	ChangeHistoryQuery         func(string)
	SelectHistory              func(agentID, conversationID string)
	NewChat                    func()
	ChangeDraft                func(string)
	DismissComposerMenus       func()
	SendPrompt                 func()
	SendPromptNow              func()
	EnqueuePrompt              func(text string) bool
	SubmitDraft                func(text string) bool
	ObserveComposerInput       func(ev ui.InputEvent)
	IsIMEComposing             func() bool
	CancelRun                  func()
	ToggleToolCard             func(msgID, toolID string)
	ToggleToolFullOutput       func(msgID, toolID string)
	ToggleTimelineGroup        func(msgID, groupKey string)
	ToggleApprovalsGroup       func(msgID, groupKey string)
	ToggleThinking             func(msgID string)
	CopyText                   func(text string)
	PickAttachments            func()
	PasteClipboardImage        func()
	AttachClipboardImage       func(png []byte)
	AttachLocalFiles           func(paths []string)
	RetryAttachment            func(id string)
	RemoveAttachment           func(id string)
	RetryMessage               func(msgID string)
	DismissError               func()
	ChangePtyDraft             func(string)
	SubmitPtyDraft             func()
	SendPtyKey                 func(key string)
	HandlePtyInput             func(ev ui.InputEvent) bool
	HandlePtyPointer           func(ev ui.InputEvent, padX, padY, fontSize, lineHeight float32) bool
	ResizePty                  func(cols, rows int)
	PastePty                   func()
	CopyPtyOutput              func()
	SelectAllPty               func()
	ClearPty                   func()
	RestartPty                 func()
	ExitPty                    func()
	Cockpit                    AgentCockpitActions
	ToggleCrewMode             func()
	ToggleCrewPool             func()
	ToggleCrewAllowedAgent     func(agentID string)
	SetCrewMaxParallel         func(maxParallel int)
	TriggerCrewAction          func(crewID, action, dispatchID string)
	SendCrewMessage            func(crewID, dispatchID, prompt string, interrupt bool)
	ResolveCrewGate            func(crewID, gateID, resolution string)
	InspectCrewWorker          func(crewID, dispatchID string)
	ExitCrewWorkerInspect      func()
	PreviewCrewDiff            func(path string)
	ToggleCrewDock             func()
	SelectCrewRun              func(crewID string)
	ToggleCrewWorkerSteer      func(dispatchID string)
	ChangeCrewWorkerSteerDraft func(dispatchID, draft string)
	ChangeCrewGateDraft        func(gateID, draft string)
}
