package uibridge

// UpdateProxyState exposes per-device update-download source & proxy state to N4 Settings.
type UpdateProxyState struct {
	SourceMode       int // 0=auto (mirror first), 1=mirror only, 2=GitHub only
	SourceProbing    bool
	SourceProbed     bool
	MirrorConfigured bool
	MirrorReachable  bool
	MirrorRTTMs      int
	GitHubReachable  bool
	GitHubRTTMs      int
	Mode             int // 0=system, 1=direct, 2=manual
	SavedMode        int
	Scheme           int // 0=http, 1=https, 2=socks5
	Address          string
	Username         string
	Password         string
	ShowPassword     bool
	Testing          bool
	Status           string
	Error            string
	Summary          string
}

// UpdateProxyActions exposes nil-safe callbacks for the Update Download Proxy Settings card.
type UpdateProxyActions struct {
	SetSourceMode   func(int)
	ProbeSources    func()
	SetMode         func(int)
	SetScheme       func(int)
	SetAddress      func(string)
	SetUsername     func(string)
	SetPassword     func(string)
	SetShowPassword func(bool)
	Save            func()
	Test            func()
	Reset           func()
}

func (a UpdateProxyActions) safe() UpdateProxyActions {
	out := a
	if out.SetSourceMode == nil {
		out.SetSourceMode = func(int) {}
	}
	if out.ProbeSources == nil {
		out.ProbeSources = func() {}
	}
	if out.SetMode == nil {
		out.SetMode = func(int) {}
	}
	if out.SetScheme == nil {
		out.SetScheme = func(int) {}
	}
	if out.SetAddress == nil {
		out.SetAddress = func(string) {}
	}
	if out.SetUsername == nil {
		out.SetUsername = func(string) {}
	}
	if out.SetPassword == nil {
		out.SetPassword = func(string) {}
	}
	if out.SetShowPassword == nil {
		out.SetShowPassword = func(bool) {}
	}
	if out.Save == nil {
		out.Save = func() {}
	}
	if out.Test == nil {
		out.Test = func() {}
	}
	if out.Reset == nil {
		out.Reset = func() {}
	}
	return out
}
