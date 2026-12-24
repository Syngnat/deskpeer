package protocol

// Permissions is the set of capabilities a host grants to one remote session.
// Screen access is always required for a remote control session.
type Permissions struct {
	Screen         bool `json:"screen"`
	Mouse          bool `json:"mouse"`
	Keyboard       bool `json:"keyboard"`
	Clipboard      bool `json:"clipboard"`
	ClipboardFiles bool `json:"clipboard_files"`
	Files          bool `json:"files"`
	AudioSystem    bool `json:"audio_system"`
	AudioMic       bool `json:"audio_mic"`
	Terminal       bool `json:"terminal,omitempty"`
	AgentCLI       bool `json:"agent_cli,omitempty"`
	PortForward    bool `json:"port_forward,omitempty"`
}

func AllPermissions() Permissions {
	return Permissions{
		Screen:         true,
		Mouse:          true,
		Keyboard:       true,
		Clipboard:      true,
		ClipboardFiles: false,
		Files:          true,
		AudioSystem:    true,
		AudioMic:       true,
		Terminal:       true,
		PortForward:    true,
	}
}

func DefaultAttendedPermissions() Permissions {
	return Permissions{
		Screen:         true,
		Mouse:          true,
		Keyboard:       true,
		Clipboard:      true,
		ClipboardFiles: false,
		Files:          true,
		AudioSystem:    true,
		Terminal:       true,
	}
}

// HeadlessPermissions returns the granted capability set for a pure-CLI
// headless target session (interactive PTY shell + file transfer, no screen).
func HeadlessPermissions() Permissions {
	return Permissions{
		Clipboard: true,
		Files:     true,
		Terminal:  true,
	}
}

// AgentOnlyPermissions returns the strictly scoped capability set for an
// agent-only session: zero screen, zero mouse/keyboard, zero audio, zero
// clipboard/files, and zero unrestricted login shell.
func AgentOnlyPermissions() Permissions {
	return Permissions{
		AgentCLI: true,
	}
}

// ShellOnlyPermissions returns the strictly scoped capability set for a remote
// shell session: interactive PTY shell + clipboard, with zero screen/input/files/audio/agent_cli.
func ShellOnlyPermissions() Permissions {
	return Permissions{
		Clipboard: true,
		Terminal:  true,
	}
}

// FilesOnlyPermissions returns the strictly scoped capability set for a
// pure file-transfer session: bidirectional filesystem browsing & file
// transfer only, with zero screen/input/audio/clipboard/terminal/agent_cli.
func FilesOnlyPermissions() Permissions {
	return Permissions{
		Files: true,
	}
}

// PortForwardOnlyPermissions returns the strictly scoped capability set for a
// lightweight headless TCP port-forwarding tunnel: zero screen, input, audio,
// clipboard, files, terminal, or agent CLI access.
func PortForwardOnlyPermissions() Permissions {
	return Permissions{
		PortForward: true,
	}
}

func (p Permissions) IsZero() bool {
	return p == Permissions{}
}

func (p Permissions) Normalized() Permissions {
	p.Screen = true
	return p
}

func (p Permissions) OrAllWhenEmpty() Permissions {
	if p.IsZero() {
		return AllPermissions()
	}
	return p.Normalized()
}
