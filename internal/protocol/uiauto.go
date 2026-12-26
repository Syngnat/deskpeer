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
