package uibridge

type SessionTabStatus uint8

const (
	SessionTabConnecting SessionTabStatus = iota
	SessionTabConnected
	SessionTabPaused
	SessionTabEnded
)

type SessionTabItem struct {
	ID                  string
	SessionID           string
	MonitorID           int
	IsMonitor           bool
	Title               string
	Kind                string // "desktop", "shell", "agent", "files"
	Active              bool
	Status              SessionTabStatus
	StatusLabel         string
	HasAudio            bool
	AudioAudible        bool
	BackgroundMuted     bool
	ActiveTransferCount int
}

type SessionTabsState struct {
	Items              []SessionTabItem
	ActiveID           string
	ActiveSessionID    string
	SessionCount       int
	CloseAllPromptOpen bool
}

type SessionEndOverlayState struct {
	Visible      bool
	Title        string
	Reason       string
	CanRetryTURN bool
}

type SessionTabActions struct {
	SelectTab       func(id string)
	CloseTab        func(id string)
	ToggleTabAudio  func(id string)
	NewTab          func()
	ReconnectActive func()
	ConfirmCloseAll func()
	CancelCloseAll  func()
}

func (a SessionTabActions) Safe() SessionTabActions {
	out := a
	if out.SelectTab == nil {
		out.SelectTab = func(string) {}
	}
	if out.CloseTab == nil {
		out.CloseTab = func(string) {}
	}
	if out.ToggleTabAudio == nil {
		out.ToggleTabAudio = func(string) {}
	}
	if out.NewTab == nil {
		out.NewTab = func() {}
	}
	if out.ReconnectActive == nil {
		out.ReconnectActive = func() {}
	}
	if out.ConfirmCloseAll == nil {
		out.ConfirmCloseAll = func() {}
	}
	if out.CancelCloseAll == nil {
		out.CancelCloseAll = func() {}
	}
	return out
}
