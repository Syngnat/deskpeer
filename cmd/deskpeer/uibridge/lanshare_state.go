package uibridge

type LANShareAddressItem struct {
	IP            string
	InterfaceName string
	Virtual       bool
	Selected      bool
}

type LANShareEventItem struct {
	Direction string // "upload" | "download"
	FileName  string
	SizeText  string
	ClientIP  string
	TimeText  string
}

type LANShareState struct {
	Open          bool
	Running       bool
	Dir           string
	URL           string
	SelectedIP    string
	Addresses     []LANShareAddressItem
	AllowUpload   bool
	AllowDownload bool
	RemainingText string
	URLCopied     bool
	ErrorText     string
	QRMatrix      [][]bool
	RecentEvents  []LANShareEventItem
}

type LANShareActions struct {
	Open             func()
	Close            func()
	Start            func()
	Stop             func()
	RotateToken      func()
	ExtendTTL        func()
	CopyURL          func()
	OpenDir          func()
	SetAllowUpload   func(bool)
	SetAllowDownload func(bool)
	SelectIP         func(string)
}

func (a LANShareActions) Safe() LANShareActions {
	out := a
	if out.Open == nil {
		out.Open = func() {}
	}
	if out.Close == nil {
		out.Close = func() {}
	}
	if out.Start == nil {
		out.Start = func() {}
	}
	if out.Stop == nil {
		out.Stop = func() {}
	}
	if out.RotateToken == nil {
		out.RotateToken = func() {}
	}
	if out.ExtendTTL == nil {
		out.ExtendTTL = func() {}
	}
	if out.CopyURL == nil {
		out.CopyURL = func() {}
	}
	if out.OpenDir == nil {
		out.OpenDir = func() {}
	}
	if out.SetAllowUpload == nil {
		out.SetAllowUpload = func(bool) {}
	}
	if out.SetAllowDownload == nil {
		out.SetAllowDownload = func(bool) {}
	}
	if out.SelectIP == nil {
		out.SelectIP = func(string) {}
	}
	return out
}
