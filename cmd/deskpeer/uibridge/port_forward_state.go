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

	ActiveRuleCount int
	ActiveConnCount int
	Rules           []PortForwardRuleItem

	Editing               bool
	EditingID             string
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
