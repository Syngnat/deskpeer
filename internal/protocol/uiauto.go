package protocol

// UIWindowInfo describes a visible top-level OS window on the host desktop.
type UIWindowInfo struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	App       string `json:"app,omitempty"`
	PID       int    `json:"pid,omitempty"`
	X         int    `json:"x"`
	Y         int    `json:"y"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	Focused   bool   `json:"focused,omitempty"`
	Minimized bool   `json:"minimized,omitempty"`
}

// UITreeNode describes an accessible UI control or window node on the host desktop.
type UITreeNode struct {
	ID      string `json:"id,omitempty"`
	Role    string `json:"role"`
	Name    string `json:"name,omitempty"`
	Value   string `json:"value,omitempty"`
	X       int    `json:"x"`
	Y       int    `json:"y"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	CenterX int    `json:"center_x"`
	CenterY int    `json:"center_y"`
	Enabled bool   `json:"enabled"`
	Focused bool   `json:"focused,omitempty"`
	Depth   int    `json:"depth,omitempty"`
}

// OCRTextBlock describes a single text line or block recognized by host-native
// OCR with pixel coordinates relative to the full active monitor frame.
type OCRTextBlock struct {
	Text       string  `json:"text"`
	X          int     `json:"x"`
	Y          int     `json:"y"`
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	CenterX    int     `json:"center_x"`
	CenterY    int     `json:"center_y"`
	Confidence float64 `json:"confidence,omitempty"`
}

// UIActionResult describes the outcome of a semantic background UI automation
// action (invoke, set_value, toggle, select, focus) executed via native OS
// accessibility patterns.
type UIActionResult struct {
	OK         bool   `json:"ok"`
	NodeID     string `json:"node_id,omitempty"`
	Action     string `json:"action,omitempty"`
	Role       string `json:"role,omitempty"`
	Name       string `json:"name,omitempty"`
	Value      string `json:"value,omitempty"`
	Background bool   `json:"background,omitempty"`
	Message    string `json:"message,omitempty"`
}

// MobileDeviceInfo describes an Android device attached via USB/Wi-Fi ADB to
// a remote DeskPeer host.
type MobileDeviceInfo struct {
	Serial    string `json:"serial"`
	State     string `json:"state"`
	Model     string `json:"model,omitempty"`
	Product   string `json:"product,omitempty"`
	Device    string `json:"device,omitempty"`
	Transport string `json:"transport,omitempty"`
}
