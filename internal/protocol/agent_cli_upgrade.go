package protocol

// Manage agent action constants exchanged via AgentMsgManageAgent.
const (
	AgentManageToggleAgent    = "toggle_agent"
	AgentManageUpsertOverride = "upsert_override"
	AgentManageUpsertCustom   = "upsert_custom"
	AgentManageRemoveCustom   = "remove_custom"
	AgentManageSetPolicy      = "set_policy"
	AgentManageRemoveRoot     = "remove_root"
	AgentManageRedetect       = "redetect"
)

// AgentManagePayload carries validated configuration updates from an owner's
// remote AI Agent session (same-account trusted owner only; external guests
// are strictly rejected on the host).
type AgentManagePayload struct {
	AgentID            string   `json:"agent_id,omitempty"`
	Name               string   `json:"name,omitempty"`
	Enabled            *bool    `json:"enabled,omitempty"`
	BinaryPath         string   `json:"binary_path,omitempty"`
	CustomMode         string   `json:"custom_mode,omitempty"` // "acp", "prompt_flag", "pty_only"
	PromptArgs         []string `json:"prompt_args,omitempty"`
	PTYArgs            []string `json:"pty_args,omitempty"`
	ACPArgs            []string `json:"acp_args,omitempty"`
	DefaultMode        string   `json:"default_mode,omitempty"`
	DefaultModel       string   `json:"default_model,omitempty"`
	ExtraArgs          []string `json:"extra_args,omitempty"`
	AllowExternalGuest *bool    `json:"allow_external_guest,omitempty"`
	PolicyEnabled      *bool    `json:"policy_enabled,omitempty"`
	RootPath           string   `json:"root_path,omitempty"`
}

// AgentGitStatus summarizes Git branch, upstream divergence, and staged/unstaged
// working tree files for the full in-session Git loop.
type AgentGitStatus struct {
	IsGitRepo      bool     `json:"is_git_repo,omitempty"`
	Branch         string   `json:"branch,omitempty"`
	HeadSHA        string   `json:"head_sha,omitempty"`
	Branches       []string `json:"branches,omitempty"`
	StagedFiles    []string `json:"staged_files,omitempty"`
	ModifiedFiles  []string `json:"modified_files,omitempty"`
	UntrackedFiles []string `json:"untracked_files,omitempty"`
	Ahead          int      `json:"ahead,omitempty"`
	Behind         int      `json:"behind,omitempty"`
	Dirty          bool     `json:"dirty,omitempty"`
}

// AgentWorktreeInfo describes one DeskPeer-managed Git worktree created for an
// isolated AI Agent run or Multi-Agent Arena branch.
type AgentWorktreeInfo struct {
	ID           string `json:"id"`
	Path         string `json:"path"`
	Branch       string `json:"branch"`
	AgentID      string `json:"agent_id,omitempty"`
	CreatedAt    int64  `json:"created_at,omitempty"`
	ChangedFiles int    `json:"changed_files,omitempty"`
	Additions    int    `json:"additions,omitempty"`
	Deletions    int    `json:"deletions,omitempty"`
	Summary      string `json:"summary,omitempty"`
}

// AgentArenaEntry describes one concurrent contestant launched by arena_run.
type AgentArenaEntry struct {
	AgentID      string `json:"agent_id"`
	AgentName    string `json:"agent_name,omitempty"`
	TaskID       string `json:"task_id,omitempty"`
	RunID        string `json:"run_id,omitempty"`
	WorktreePath string `json:"worktree_path,omitempty"`
	Branch       string `json:"branch,omitempty"`
	Status       string `json:"status,omitempty"`
	Error        string `json:"error,omitempty"`
}

// AgentWorkspaceRuleFile summarizes one project rule/instruction document found
// inside the workspace (e.g. AGENTS.md, CLAUDE.md, .cursorrules).
type AgentWorkspaceRuleFile struct {
	Name    string `json:"name"`
	RelPath string `json:"rel_path"`
	Size    int64  `json:"size,omitempty"`
}

// AgentWorkspaceContext reports a sanitized snapshot of workspace rules, Git
// status, installed Skills, and MCP server NAMES ONLY (never secrets, env vars,
// tokens, or headers).
type AgentWorkspaceContext struct {
	Cwd            string                   `json:"cwd"`
	IsGitRepo      bool                     `json:"is_git_repo,omitempty"`
	Branch         string                   `json:"branch,omitempty"`
	HeadSHA        string                   `json:"head_sha,omitempty"`
	Dirty          bool                     `json:"dirty,omitempty"`
	RuleFiles      []AgentWorkspaceRuleFile `json:"rule_files,omitempty"`
	MCPServerNames []string                 `json:"mcp_server_names,omitempty"`
	Skills         []string                 `json:"skills,omitempty"`
	SlashCommands  []AgentSlashCommandInfo  `json:"slash_commands,omitempty"`
}
