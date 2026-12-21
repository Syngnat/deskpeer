package input

import (
	"errors"
	"fmt"
	"math"
	"unicode/utf8"
)

const (
	MaxTextBytes     = 4096
	MaxTextRunes     = 1024
	MaxRelativeDelta = 32768.0
	MaxGamepads      = 4

	KindMouseMove = "mouse_move"
	KindGamepad   = "gamepad"
)

type Resetter interface {
	Reset()
}

func chunkUTF16(units []uint16, maxUnits int) [][]uint16 {
	if len(units) == 0 || maxUnits <= 0 {
		return nil
	}
	var chunks [][]uint16
	for start := 0; start < len(units); {
		end := start + maxUnits
		if end >= len(units) {
			chunks = append(chunks, units[start:])
			break
		}
		// Never split a UTF-16 surrogate pair across two CGEvent calls.
		if end > start+1 && units[end-1] >= 0xD800 && units[end-1] <= 0xDBFF && units[end] >= 0xDC00 && units[end] <= 0xDFFF {
			end--
		}
		chunks = append(chunks, units[start:end])
		start = end
	}
	return chunks
}

type Event struct {
	Type     string         `json:"type,omitempty"`
	Kind     string         `json:"kind,omitempty"`
	Action   string         `json:"action,omitempty"`
	X        float64        `json:"x,omitempty"`
	Y        float64        `json:"y,omitempty"`
	Relative bool           `json:"relative,omitempty"`
	DX       float64        `json:"dx,omitempty"`
	DY       float64        `json:"dy,omitempty"`
	Button   string         `json:"button,omitempty"`
	Key      string         `json:"key,omitempty"`
	Code     uint32         `json:"code,omitempty"`
	Text     string         `json:"text,omitempty"`
	Delta    int32          `json:"delta,omitempty"`
	DeltaX   int32          `json:"delta_x,omitempty"`
	Seq      uint64         `json:"seq,omitempty"`
	Gamepad  *GamepadReport `json:"gamepad,omitempty"`
}

func (e Event) effectiveKind() string {
	if e.Kind != "" {
		return e.Kind
	}
	return e.Type
}

func (e Event) Validate() error {
	return Validate(e)
}

type Injector interface {
	Inject(event Event) error
}

type RelativeMouseInjector interface {
	InjectRelativeMouse(dx, dy float64) error
}

// LockStateObserver allows callers that already poll host screen-lock state
// to push updates so unlocked input fast-paths avoid redundant OS queries.
type LockStateObserver interface {
	SetHostScreenLocked(locked bool)
}

var (
	ErrUnsupported          = errors.New("input injection is unsupported on this platform")
	ErrPrivilegeBlocked     = errors.New("SendInput blocked by Windows UIPI (elevated window in foreground; run DeskPeer as administrator to control it)")
	ErrSecureDesktopBlocked = fmt.Errorf("Windows lock screen or UAC secure desktop requires DeskPeer System Service: %w", ErrPrivilegeBlocked)
	// ErrSecureInput reports that macOS is in secure keyboard entry mode, where
	// the window server silently drops synthetic key events (password fields,
	// Terminal secure entry, 1Password, login windows). CGEventPost has no
	// return value, so this pre-check is the only way to tell the controller
	// why typing does nothing.
	ErrSecureInput = errors.New("remote macOS is in secure keyboard entry; synthetic keys are dropped by the system (click a normal text field to continue)")
)

func clamp01(v float64) float64 {
	if math.IsNaN(v) || v <= 0 {
		return 0
	}
	if v >= 1 {
		return 1
	}
	return v
}

func pointInRect(x, y, left, top, right, bottom int32) bool {
	return right > left && bottom > top && x >= left && x < right && y >= top && y < bottom
}

func virtualPoint(nx, ny float64, vx, vy, vw, vh int32) (int32, int32) {
	if vw <= 1 {
		vw = 1
	}
	if vh <= 1 {
		vh = 1
	}
	x := vx + int32(math.Round(clamp01(nx)*float64(vw-1)))
	y := vy + int32(math.Round(clamp01(ny)*float64(vh-1)))
	return x, y
}

func New() Injector {
	return newPlatformInjector()
}

func validateRelativeDelta(dx, dy float64) error {
	if math.IsNaN(dx) || math.IsInf(dx, 0) || math.IsNaN(dy) || math.IsInf(dy, 0) {
		return errors.New("relative mouse delta must be finite")
	}
	if dx < -MaxRelativeDelta || dx > MaxRelativeDelta || dy < -MaxRelativeDelta || dy > MaxRelativeDelta {
		return errors.New("relative mouse delta is outside allowed range")
	}
	return nil
}

type relativeMouseAccumulator struct {
	fracX float64
	fracY float64
}

func (a *relativeMouseAccumulator) Accumulate(dx, dy float64) (int32, int32) {
	if math.IsNaN(dx) || math.IsInf(dx, 0) {
		dx = 0
	}
	if math.IsNaN(dy) || math.IsInf(dy, 0) {
		dy = 0
	}
	totalX := a.fracX + dx
	totalY := a.fracY + dy
	if totalX > MaxRelativeDelta {
		totalX = MaxRelativeDelta
	} else if totalX < -MaxRelativeDelta {
		totalX = -MaxRelativeDelta
	}
	if totalY > MaxRelativeDelta {
		totalY = MaxRelativeDelta
	} else if totalY < -MaxRelativeDelta {
		totalY = -MaxRelativeDelta
	}
	ix := int32(math.Trunc(totalX))
	iy := int32(math.Trunc(totalY))
	a.fracX = totalX - float64(ix)
	a.fracY = totalY - float64(iy)
	return ix, iy
}

func (a *relativeMouseAccumulator) Remainder() (float64, float64) {
	return a.fracX, a.fracY
}

func (a *relativeMouseAccumulator) Reset() {
	a.fracX = 0
	a.fracY = 0
}

func Validate(event Event) error {
	switch event.effectiveKind() {
	case "mouse":
		if event.Action == "wheel" {
			if event.Delta == 0 && event.DeltaX == 0 {
				return errors.New("mouse wheel delta is required")
			}
			if event.Delta < -12000 || event.Delta > 12000 || event.DeltaX < -12000 || event.DeltaX > 12000 {
				return errors.New("mouse wheel delta is outside allowed range")
			}
			return nil
		}
		if event.Action != "move" && event.Action != "down" && event.Action != "up" {
			return errors.New("mouse action must be move, down, up, or wheel")
		}
		if event.Relative {
			if event.Action == "move" {
				return validateRelativeDelta(event.DX, event.DY)
			}
			return nil
		}
		if math.IsNaN(event.X) || math.IsNaN(event.Y) || event.X < 0 || event.X > 1 || event.Y < 0 || event.Y > 1 {
			return errors.New("mouse coordinates must be normalized to 0..1")
		}
	case KindMouseMove:
		if event.Relative {
			return validateRelativeDelta(event.DX, event.DY)
		}
		if math.IsNaN(event.X) || math.IsNaN(event.Y) || event.X < 0 || event.X > 1 || event.Y < 0 || event.Y > 1 {
			return errors.New("mouse coordinates must be normalized to 0..1")
		}
	case KindGamepad:
		if event.Gamepad == nil {
			return errors.New("gamepad report is required")
		}
		return event.Gamepad.Validate()
	case "key":
		if event.Key == "" && event.Code == 0 {
			return errors.New("key or code is required")
		}
		if event.Action != "down" && event.Action != "up" {
			return errors.New("key action must be down or up")
		}
	case "text":
		if event.Text == "" {
			return errors.New("text is required")
		}
		if len(event.Text) > MaxTextBytes || utf8.RuneCountInString(event.Text) > MaxTextRunes {
			return errors.New("text exceeds maximum length")
		}
	default:
		return errors.New("unknown input event type")
	}
	return nil
}
