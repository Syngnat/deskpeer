package uibridge

import "syngnat.top/deskpeer/internal/protocol"

// AgentUpgradeState holds Desktop/N4 snapshot state for the upgraded Remote AI
// Agent capabilities: Queue/Steer, Remote Host Agent Manager, Git loop,
// Worktree isolation & Multi-Agent Arena, Workspace Context Inspector, and
// session pin/rename/delete/export.
type AgentUpgradeState struct {
	// Running Message Queue & Steer
	Queue        []string
	SteerPending bool

	// Remote Host Agent Manager (owner-only)
	ManageOpen         bool
	CanManageAgents    bool
	AllowExternalGuest bool
	ManageBusy         bool
	ManageStatus       string
	ManageError        string
	ManageAddOpen      bool
	ManageDraftName    string
	ManageDraftBinary  string
	ManageDraftMode    int // 0=acp, 1=prompt_flag, 2=pty_only
	ManageDraftArgs    string
	ManageShowUnavail  bool

	// Complete Git Loop (Diff drawer)
	GitStatus     *protocol.AgentGitStatus
	GitBusy       bool
	GitStatusMsg  string
	GitError      string
	CommitDraft   string
	BranchDraft   string
	CreateBranch  bool

	// Worktree Isolation & Multi-Agent Arena
	UseWorktree   bool
	ArenaOpen     bool
	ArenaSelected map[string]bool
	ArenaPrompt   string
	ArenaBusy     bool
	ArenaStatus   string
	ArenaError    string
	ArenaEntries  []protocol.AgentArenaEntry
	Worktrees     []protocol.AgentWorktreeInfo

	// Workspace Context Inspector
	ContextOpen    bool
	ContextLoading bool
	ContextError   string
	Context        *protocol.AgentWorkspaceContext
}

// AgentUpgradeActions exposes nil-safe callbacks for all upgraded Agent features.
type AgentUpgradeActions struct {
	// Queue / Steer
	EnqueuePrompt     func(text string)
	RemoveQueued      func(idx int)
	ClearQueue        func()
	SteerPrompt       func(text string)

	// Remote Host Agent Manager
	OpenManager            func()
	CloseManager           func()
	ToggleShowUnavail      func()
	RemoteToggleAgent      func(agentID string, on bool)
	RemoteSetExternalGuest func(on bool)
	RemoteRedetect         func()
	SetManageAddOpen       func(open bool)
	SetManageDraftName     func(v string)
	SetManageDraftBinary   func(v string)
	SetManageDraftMode     func(mode int)
	SetManageDraftArgs     func(v string)
	SubmitManageAddCustom  func()
	RemoteRemoveCustom     func(agentID string)

	// Complete Git Loop
	RefreshGitStatus   func()
	StageGitFile       func(relPath string, stage bool)
	SetCommitDraft     func(v string)
	SubmitGitCommit    func()
	SetBranchDraft     func(v string)
	SetCreateBranch    func(create bool)
	SubmitGitCheckout  func(branch string, create bool)

	// Worktree & Arena
	ToggleUseWorktree  func(on bool)
	OpenArena          func()
	CloseArena         func()
	ToggleArenaAgent   func(agentID string)
	SetArenaPrompt     func(v string)
	LaunchArena        func()
	RefreshWorktrees   func()
	ApplyWorktree      func(wtPath string)
	RemoveWorktree     func(wtPath string)

	// Workspace Context Inspector
	OpenContext    func()
	CloseContext   func()
	RefreshContext func()

	// Session Meta & Export
	TogglePinSession func(agentID, convID string, nextPin bool)
	DeleteSession    func(agentID, convID string)
	ExportMarkdown   func()
}

func (a AgentUpgradeActions) Safe() AgentUpgradeActions {
	out := a
	if out.EnqueuePrompt == nil {
		out.EnqueuePrompt = func(string) {}
	}
	if out.RemoveQueued == nil {
		out.RemoveQueued = func(int) {}
	}
	if out.ClearQueue == nil {
		out.ClearQueue = func() {}
	}
	if out.SteerPrompt == nil {
		out.SteerPrompt = func(string) {}
	}
	if out.OpenManager == nil {
		out.OpenManager = func() {}
	}
	if out.CloseManager == nil {
		out.CloseManager = func() {}
	}
	if out.ToggleShowUnavail == nil {
		out.ToggleShowUnavail = func() {}
	}
	if out.RemoteToggleAgent == nil {
		out.RemoteToggleAgent = func(string, bool) {}
	}
	if out.RemoteSetExternalGuest == nil {
		out.RemoteSetExternalGuest = func(bool) {}
	}
	if out.RemoteRedetect == nil {
		out.RemoteRedetect = func() {}
	}
	if out.SetManageAddOpen == nil {
		out.SetManageAddOpen = func(bool) {}
	}
	if out.SetManageDraftName == nil {
		out.SetManageDraftName = func(string) {}
	}
	if out.SetManageDraftBinary == nil {
		out.SetManageDraftBinary = func(string) {}
	}
	if out.SetManageDraftMode == nil {
		out.SetManageDraftMode = func(int) {}
	}
	if out.SetManageDraftArgs == nil {
		out.SetManageDraftArgs = func(string) {}
	}
	if out.SubmitManageAddCustom == nil {
		out.SubmitManageAddCustom = func() {}
	}
	if out.RemoteRemoveCustom == nil {
		out.RemoteRemoveCustom = func(string) {}
	}
	if out.RefreshGitStatus == nil {
		out.RefreshGitStatus = func() {}
	}
	if out.StageGitFile == nil {
		out.StageGitFile = func(string, bool) {}
	}
	if out.SetCommitDraft == nil {
		out.SetCommitDraft = func(string) {}
	}
	if out.SubmitGitCommit == nil {
		out.SubmitGitCommit = func() {}
	}
	if out.SetBranchDraft == nil {
		out.SetBranchDraft = func(string) {}
	}
	if out.SetCreateBranch == nil {
		out.SetCreateBranch = func(bool) {}
	}
	if out.SubmitGitCheckout == nil {
		out.SubmitGitCheckout = func(string, bool) {}
	}
	if out.ToggleUseWorktree == nil {
		out.ToggleUseWorktree = func(bool) {}
	}
	if out.OpenArena == nil {
		out.OpenArena = func() {}
	}
	if out.CloseArena == nil {
		out.CloseArena = func() {}
	}
	if out.ToggleArenaAgent == nil {
		out.ToggleArenaAgent = func(string) {}
	}
	if out.SetArenaPrompt == nil {
		out.SetArenaPrompt = func(string) {}
	}
	if out.LaunchArena == nil {
		out.LaunchArena = func() {}
	}
	if out.RefreshWorktrees == nil {
		out.RefreshWorktrees = func() {}
	}
	if out.ApplyWorktree == nil {
		out.ApplyWorktree = func(string) {}
	}
	if out.RemoveWorktree == nil {
		out.RemoveWorktree = func(string) {}
	}
	if out.OpenContext == nil {
		out.OpenContext = func() {}
	}
	if out.CloseContext == nil {
		out.CloseContext = func() {}
	}
	if out.RefreshContext == nil {
		out.RefreshContext = func() {}
	}
	if out.TogglePinSession == nil {
		out.TogglePinSession = func(string, string, bool) {}
	}
	if out.DeleteSession == nil {
		out.DeleteSession = func(string, string) {}
	}
	if out.ExportMarkdown == nil {
		out.ExportMarkdown = func() {}
	}
	return out
}
