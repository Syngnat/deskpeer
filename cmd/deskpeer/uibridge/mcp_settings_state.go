package uibridge

// MCPClientItem describes one external AI client target (Claude Code, Codex,
// Antigravity, Cursor, Gemini CLI, OpenCode) for one-click DeskPeer MCP & Skill setup.
type MCPClientItem struct {
	ID             string
	Name           string
	ConfigPath     string
	SkillPath      string
	ClientPresent  bool
	MCPInstalled   bool
	SkillInstalled bool
}

// MCPSettingsState holds the live snapshot for the DeskPeer MCP Server & Agent
// Skill configuration card inside Settings -> AI Agent.
type MCPSettingsState struct {
	CommandLine     string
	ServerURL       string
	MCPAuthReady    bool
	DesktopMintable bool
	ReadOnly        bool
	Busy            bool
	Status          string
	StatusNeutral   bool
	Error           string
	Snippet         string
	ShowUndetected  bool
	Clients         []MCPClientItem
}

// MCPSettingsActions exposes callbacks for one-click MCP & Skill management.
type MCPSettingsActions struct {
	Refresh            func()
	SetReadOnly        func(bool)
	SetShowUndetected  func(bool)
	InstallClient      func(clientID string)
	UninstallClient    func(clientID string)
	InstallAllDetected func()
	CopyCommand        func()
	CopySnippet        func()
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
	return out
}
