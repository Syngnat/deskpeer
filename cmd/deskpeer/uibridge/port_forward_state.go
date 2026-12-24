package uibridge

type PortForwardRuleItem struct {
	ID            string
	Name          string
	Direction     string // "forward" | "reverse"
	LocalHost     string
	LocalPort     int
	RemoteHost    string
	RemotePort    int
	Enabled       bool
	IsGlobal      bool
	GlobalRuleID  string
	Overridden    bool
	State         string // "stopped" | "pending" | "listening" | "error"
	BoundAddr     string
	ErrorText     string
	ActiveConns   int
	TotalConns    uint64
	BytesSentText string
	BytesRecvText string
	AccessAddr    string
	Copied        bool
}

type PortForwardState struct {
	Open           bool
	Owner          string
	DeviceID       string
	DeviceName     string
	DevicePlatform string
	DeviceOnline   bool

	TunnelState    string // "disconnected" | "connecting" | "connected" | "error"
	TunnelMode     string // "" | "reused" | "standalone"
	TransportLabel string // "P2P" | "TURN"
	ForceRelay     bool
	ErrorText      string

	HostCapsKnown       bool
	HostEnabled         bool
	HostLoopbackOnly    bool
	HostAllowReverse    bool
	HostAllowReverseLAN bool

	InheritGlobal   bool
	GlobalRuleCount int
	ActiveRuleCount int
	ActiveConnCount int
	Rules           []PortForwardRuleItem

	Editing               bool
	EditingID             string
	EditingGlobalOverride bool
	EditingGlobalRuleID   string
	FormName              string
	FormDirection         string // "forward" | "reverse"
	FormLocalHost         string
	FormLocalPort         string
	FormRemoteHost        string
	FormRemotePort        string
	FormLocalExposeLAN    bool
	FormRemoteExposeLAN   bool
	FormEnableImmediately bool
	FormErr               string
}

type PortForwardActions struct {
	OpenForDevice        func(deviceID string)
	Close                func()
	Connect              func(forceRelay bool)
	Disconnect           func()
	SetInheritGlobal     func(bool)
	ResetGlobalOverride  func(globalRuleID string)
	OpenGlobalSettings   func()
	StartNew             func()
	StartEdit            func(ruleID string)
	CancelEdit           func()
	SubmitForm           func()
	ToggleRule           func(ruleID string, enabled bool)
	DeleteRule           func(ruleID string)
	CopyAddr             func(ruleID string)
	SetName              func(string)
	SetDirection         func(string)
	SetLocalHost         func(string)
	SetLocalPort         func(string)
	SetRemoteHost        func(string)
	SetRemotePort        func(string)
	SetLocalExposeLAN    func(bool)
	SetRemoteExposeLAN   func(bool)
	SetEnableImmediately func(bool)
}

func (a PortForwardActions) Safe() PortForwardActions {
	out := a
	if out.OpenForDevice == nil {
		out.OpenForDevice = func(string) {}
	}
	if out.Close == nil {
		out.Close = func() {}
	}
	if out.Connect == nil {
		out.Connect = func(bool) {}
	}
	if out.Disconnect == nil {
		out.Disconnect = func() {}
	}
	if out.SetInheritGlobal == nil {
		out.SetInheritGlobal = func(bool) {}
	}
	if out.ResetGlobalOverride == nil {
		out.ResetGlobalOverride = func(string) {}
	}
	if out.OpenGlobalSettings == nil {
		out.OpenGlobalSettings = func() {}
	}
	if out.StartNew == nil {
		out.StartNew = func() {}
	}
	if out.StartEdit == nil {
		out.StartEdit = func(string) {}
	}
	if out.CancelEdit == nil {
		out.CancelEdit = func() {}
	}
	if out.SubmitForm == nil {
		out.SubmitForm = func() {}
	}
	if out.ToggleRule == nil {
		out.ToggleRule = func(string, bool) {}
	}
	if out.DeleteRule == nil {
		out.DeleteRule = func(string) {}
	}
	if out.CopyAddr == nil {
		out.CopyAddr = func(string) {}
	}
	if out.SetName == nil {
		out.SetName = func(string) {}
	}
	if out.SetDirection == nil {
		out.SetDirection = func(string) {}
	}
	if out.SetLocalHost == nil {
		out.SetLocalHost = func(string) {}
	}
	if out.SetLocalPort == nil {
		out.SetLocalPort = func(string) {}
	}
	if out.SetRemoteHost == nil {
		out.SetRemoteHost = func(string) {}
	}
	if out.SetRemotePort == nil {
		out.SetRemotePort = func(string) {}
	}
	if out.SetLocalExposeLAN == nil {
		out.SetLocalExposeLAN = func(bool) {}
	}
	if out.SetRemoteExposeLAN == nil {
		out.SetRemoteExposeLAN = func(bool) {}
	}
	if out.SetEnableImmediately == nil {
		out.SetEnableImmediately = func(bool) {}
	}
	return out
}

// PortForwardTunnelOverview summarizes one active or connecting device tunnel
// for the global Settings -> Port Forwarding overview card.
type PortForwardTunnelOverview struct {
	DeviceID       string
	DeviceName     string
	DevicePlatform string
	TunnelState    string // "connecting" | "connected" | "error"
	TunnelMode     string // "reused" | "standalone"
	TransportLabel string // "P2P" | "TURN"
	ActiveRules    int
	ActiveConns    int
	OccupiedPorts  string
	BytesSentText  string
	BytesRecvText  string
}

// PortForwardGlobalSettingsState holds the Settings -> Port Forwarding snapshot
// (active tunnels overview + global template rules CRUD form).
type PortForwardGlobalSettingsState struct {
	ActiveTunnels         []PortForwardTunnelOverview
	TotalActiveRules      int
	GlobalRules           []PortForwardRuleItem
	Editing               bool
	EditingID             string
	FormName              string
	FormDirection         string
	FormLocalHost         string
	FormLocalPort         string
	FormRemoteHost        string
	FormRemotePort        string
	FormLocalExposeLAN    bool
	FormRemoteExposeLAN   bool
	FormEnableImmediately bool
	FormErr               string
}

// PortForwardGlobalSettingsActions exposes callbacks for the Settings -> Port Forwarding page.
type PortForwardGlobalSettingsActions struct {
	OpenDevice           func(deviceID string)
	DisconnectDevice     func(deviceID string)
	DisconnectAll        func()
	StartNew             func()
	StartEdit            func(globalRuleID string)
	CancelEdit           func()
	SubmitForm           func()
	ToggleRule           func(globalRuleID string, enabled bool)
	DeleteRule           func(globalRuleID string)
	SetName              func(string)
	SetDirection         func(string)
	SetLocalHost         func(string)
	SetLocalPort         func(string)
	SetRemoteHost        func(string)
	SetRemotePort        func(string)
	SetLocalExposeLAN    func(bool)
	SetRemoteExposeLAN   func(bool)
	SetEnableImmediately func(bool)
}

func (a PortForwardGlobalSettingsActions) Safe() PortForwardGlobalSettingsActions {
	out := a
	if out.OpenDevice == nil {
		out.OpenDevice = func(string) {}
	}
	if out.DisconnectDevice == nil {
		out.DisconnectDevice = func(string) {}
	}
	if out.DisconnectAll == nil {
		out.DisconnectAll = func() {}
	}
	if out.StartNew == nil {
		out.StartNew = func() {}
	}
	if out.StartEdit == nil {
		out.StartEdit = func(string) {}
	}
	if out.CancelEdit == nil {
		out.CancelEdit = func() {}
	}
	if out.SubmitForm == nil {
		out.SubmitForm = func() {}
	}
	if out.ToggleRule == nil {
		out.ToggleRule = func(string, bool) {}
	}
	if out.DeleteRule == nil {
		out.DeleteRule = func(string) {}
	}
	if out.SetName == nil {
		out.SetName = func(string) {}
	}
	if out.SetDirection == nil {
		out.SetDirection = func(string) {}
	}
	if out.SetLocalHost == nil {
		out.SetLocalHost = func(string) {}
	}
	if out.SetLocalPort == nil {
		out.SetLocalPort = func(string) {}
	}
	if out.SetRemoteHost == nil {
		out.SetRemoteHost = func(string) {}
	}
	if out.SetRemotePort == nil {
		out.SetRemotePort = func(string) {}
	}
	if out.SetLocalExposeLAN == nil {
		out.SetLocalExposeLAN = func(bool) {}
	}
	if out.SetRemoteExposeLAN == nil {
		out.SetRemoteExposeLAN = func(bool) {}
	}
	if out.SetEnableImmediately == nil {
		out.SetEnableImmediately = func(bool) {}
	}
	return out
}
