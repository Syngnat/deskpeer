package uiauto

import (
	"context"
	"errors"
	"image"
	"strings"

	"syngnat.top/deskpeer/internal/protocol"
)

const (
	UIActionInvoke   = "invoke"
	UIActionSetValue = "set_value"
	UIActionToggle   = "toggle"
	UIActionSelect   = "select"
	UIActionFocus    = "focus"
)

// ActionOptions specifies a semantic background UI automation action targeting
// an OS accessibility control without moving the physical mouse cursor.
type ActionOptions struct {
	WindowID    string
	WindowQuery string
	NodeID      string
	Action      string // invoke | set_value | toggle | select | focus
	Value       string
}

// NormalizeUIAction validates and normalizes a semantic UI action string.
func NormalizeUIAction(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "click", "press", UIActionInvoke:
		return UIActionInvoke, nil
	case "set", "text", "set_text", UIActionSetValue:
		return UIActionSetValue, nil
	case "check", "uncheck", UIActionToggle:
		return UIActionToggle, nil
	case "pick", UIActionSelect:
		return UIActionSelect, nil
	case UIActionFocus:
		return UIActionFocus, nil
	default:
		return "", errors.New("unsupported ui action (supported: invoke, set_value, toggle, select, focus)")
	}
}

// ComputeMovedWindowRect fits a window's current width/height into targetBounds
// (such as a DeskPeer virtual display or secondary monitor) with safe margins.
func ComputeMovedWindowRect(win protocol.UIWindowInfo, target image.Rectangle) image.Rectangle {
	tw, th := target.Dx(), target.Dy()
	if tw <= 0 || th <= 0 {
		return image.Rect(win.X, win.Y, win.X+max(win.Width, 640), win.Y+max(win.Height, 480))
	}
	w := win.Width
	h := win.Height
	if w <= 0 {
		w = min(1280, tw)
	}
	if h <= 0 {
		h = min(800, th)
	}
	if w > tw {
		w = tw
	}
	if h > th {
		h = th
	}
	x := target.Min.X + (tw-w)/2
	y := target.Min.Y + (th-h)/2
	if x < target.Min.X {
		x = target.Min.X
	}
	if y < target.Min.Y {
		y = target.Min.Y
	}
	return image.Rect(x, y, x+w, y+h)
}

// MoveWindowToMonitor moves (and restores if minimized) the matched window onto
// targetBounds without necessarily stealing foreground focus from the user's
// primary display.
func MoveWindowToMonitor(ctx context.Context, windowID, query string, targetBounds image.Rectangle) (protocol.UIWindowInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	windowID = strings.TrimSpace(windowID)
	query = strings.TrimSpace(query)
	if windowID == "" && query == "" {
		return protocol.UIWindowInfo{}, errors.New("window_id or window_query is required")
	}
	if targetBounds.Dx() <= 0 || targetBounds.Dy() <= 0 {
		return protocol.UIWindowInfo{}, errors.New("valid target monitor bounds are required")
	}
	return moveWindowToMonitorOS(ctx, windowID, query, targetBounds)
}

// PerformUIAction executes a semantic UI control action (invoke, set_value,
// toggle, select, focus) using native OS accessibility / window APIs without
// warping the physical cursor.
func PerformUIAction(ctx context.Context, opts ActionOptions) (protocol.UIActionResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	action, err := NormalizeUIAction(opts.Action)
	if err != nil {
		return protocol.UIActionResult{}, err
	}
	opts.Action = action
	opts.WindowID = strings.TrimSpace(opts.WindowID)
	opts.WindowQuery = strings.TrimSpace(opts.WindowQuery)
	opts.NodeID = strings.TrimSpace(opts.NodeID)
	if opts.NodeID == "" && opts.WindowID == "" && opts.WindowQuery == "" {
		return protocol.UIActionResult{}, errors.New("node_id, window_id, or window_query is required")
	}
	return performUIActionOS(ctx, opts)
}

// ActiveForegroundWindow returns metadata for the currently focused OS window
// (used for lightweight host AI guardrail enforcement).
func ActiveForegroundWindow(ctx context.Context) (protocol.UIWindowInfo, bool) {
	if ctx == nil {
		ctx = context.Background()
	}
	return activeForegroundWindowOS(ctx)
}
