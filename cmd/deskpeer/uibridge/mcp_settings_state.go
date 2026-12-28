package uibridge

const (
	GuardrailModeBlacklist = "blacklist"
	GuardrailModeWhitelist = "whitelist"
)

// MCPClientItem describes one external AI client target (Magpie, Claude Code,
// Codex, Antigravity, Cursor, Gemini CLI, OpenCode, etc.) for one-click
// DeskPeer MCP & Skill setup.
type MCPClientItem struct {
	ID                string
	Name              string
	ConfigPath        string
	SkillPath         string
	ClientPresent     bool
	MCPInstalled      bool
	SkillInstalled    bool
	ManagedBy         string
	ManagedCount      int
	ConfigIssue       string
	ConfiguredCommand string
}

// MCPAuditItem is one formatted host-local AI MCP audit entry shown in the
// Settings -> AI Agent audit timeline viewer.
type MCPAuditItem struct {
	ID        string
	TimeLabel string
	Kind      string
	TargetApp string
	Summary   string
	Blocked   bool
}

// MCPSettingsState holds the live snapshot for the DeskPeer MCP Server & Agent
// Skill configuration card inside Settings -> AI Agent.
type MCPSettingsState struct {
	CommandLine        string
	PortableCommand    bool
	ServerURL          string
	MCPAuthReady       bool
	DesktopMintable    bool
	ReadOnly           bool
	Busy               bool
	Status             string
	StatusNeutral      bool
	Error              string
	Snippet            string
	ShowUndetected     bool
	Clients            []MCPClientItem
	GuardrailMode      string
	BlockedApps        []string
	AllowedApps        []string
	AllowDestructiveFS bool
	GuardrailRuleDraft string
	GuardrailStatus    string
	GuardrailError     string
	AuditEntries       []MCPAuditItem
	ShowAuditTimeline  bool
}

// MCPSettingsActions exposes callbacks for one-click MCP & Skill management.
type MCPSettingsActions struct {
	Refresh               func()
	SetReadOnly           func(bool)
	SetShowUndetected     func(bool)
	InstallClient         func(clientID string)
	UninstallClient       func(clientID string)
	InstallAllDetected    func()
	CopyCommand           func()
	CopySnippet           func()
	SetGuardrailMode      func(mode string)
	SetAllowDestructiveFS func(allow bool)
	SetGuardrailRuleDraft func(val string)
	AddGuardrailRule      func()
	RemoveGuardrailRule   func(rule string)
	ResetGuardrails       func()
	SetShowAuditTimeline  func(show bool)
	RefreshAudit          func()
	ClearAudit            func()
}

func (a MCPSettingsActions) Safe() MCPSettingsActions {
	out := a
	if out.Refresh == nil {
		out.Refresh = func() {}
	}
	if out.SetReadOnly == nil {
		out.SetReadOnly = func(bool) {}
	}
	if out.SetShowUndetected == nil {
		out.SetShowUndetected = func(bool) {}
	}
	if out.InstallClient == nil {
		out.InstallClient = func(string) {}
	}
	if out.UninstallClient == nil {
		out.UninstallClient = func(string) {}
	}
	if out.InstallAllDetected == nil {
		out.InstallAllDetected = func() {}
	}
	if out.CopyCommand == nil {
		out.CopyCommand = func() {}
	}
	if out.CopySnippet == nil {
		out.CopySnippet = func() {}
	}
	if out.SetGuardrailMode == nil {
		out.SetGuardrailMode = func(string) {}
	}
	if out.SetAllowDestructiveFS == nil {
		out.SetAllowDestructiveFS = func(bool) {}
	}
	if out.SetGuardrailRuleDraft == nil {
		out.SetGuardrailRuleDraft = func(string) {}
	}
	if out.AddGuardrailRule == nil {
		out.AddGuardrailRule = func() {}
	}
	if out.RemoveGuardrailRule == nil {
		out.RemoveGuardrailRule = func(string) {}
	}
	if out.ResetGuardrails == nil {
		out.ResetGuardrails = func() {}
	}
	if out.SetShowAuditTimeline == nil {
		out.SetShowAuditTimeline = func(bool) {}
	}
	if out.RefreshAudit == nil {
		out.RefreshAudit = func() {}
	}
	if out.ClearAudit == nil {
		out.ClearAudit = func() {}
	}
	return out
}
