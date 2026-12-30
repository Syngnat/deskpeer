//go:build darwin && cgo

package input

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework ApplicationServices -framework CoreGraphics -framework CoreFoundation -framework Carbon
#include <ApplicationServices/ApplicationServices.h>
#include <CoreGraphics/CoreGraphics.h>
#include <Carbon/Carbon.h>
#include <IOKit/hidsystem/IOLLEvent.h>
#include <dispatch/dispatch.h>
#include <stdint.h>

// deskpeer_secure_input_enabled reports whether macOS has Secure Event Input
// active (lock screen loginwindow, NSSecureTextField password boxes, Terminal
// "Secure Keyboard Entry", 1Password). Secure Event Input blocks other apps
// from reading/sniffing keystrokes via event taps, NOT CGEventPost from an
// Accessibility-trusted process — so DeskPeer MUST still post keystrokes (and
// translate ASCII text events into hardware CGKeyCodes for lock-screen login).
static int deskpeer_secure_input_enabled(void) {
	return IsSecureEventInputEnabled() ? 1 : 0;
}

static CGEventSourceRef deskpeer_event_source(void) {
	static CGEventSourceRef source = NULL;
	static dispatch_once_t onceToken;
	dispatch_once(&onceToken, ^{
		source = CGEventSourceCreate(kCGEventSourceStatePrivate);
	});
	return source;
}

static int deskpeer_accessibility_trusted(void) {
	return AXIsProcessTrusted() ? 1 : 0;
}

static void deskpeer_current_cursor_pos(double *outX, double *outY) {
	CGEventRef ev = CGEventCreate(NULL);
	if (ev) {
		CGPoint pt = CGEventGetLocation(ev);
		CFRelease(ev);
		if (outX) *outX = pt.x;
		if (outY) *outY = pt.y;
		return;
	}
	if (outX) *outX = 0;
	if (outY) *outY = 0;
}

static CGEventRef deskpeer_create_relative_mouse_event(double x, double y, double dx, double dy, int heldButton, uint64_t flags, int64_t clickState) {
	CGEventType type = kCGEventMouseMoved;
	CGMouseButton button = kCGMouseButtonLeft;
	if (heldButton == 0) {
		type = kCGEventLeftMouseDragged;
		button = kCGMouseButtonLeft;
	} else if (heldButton == 1) {
		type = kCGEventRightMouseDragged;
		button = kCGMouseButtonRight;
	} else if (heldButton == 2) {
		type = kCGEventOtherMouseDragged;
		button = kCGMouseButtonCenter;
	}
	CGEventRef event = CGEventCreateMouseEvent(deskpeer_event_source(), type, CGPointMake(x, y), button);
	if (!event) {
		return NULL;
	}
	CGEventSetDoubleValueField(event, kCGMouseEventDeltaX, dx);
	CGEventSetDoubleValueField(event, kCGMouseEventDeltaY, dy);
	if (heldButton >= 0 && clickState > 0) {
		CGEventSetIntegerValueField(event, kCGMouseEventClickState, clickState);
	}
	CGEventSetFlags(event, (CGEventFlags)flags);
	return event;
}

static void deskpeer_post_relative_mouse(double x, double y, double dx, double dy, int heldButton, uint64_t flags, int64_t clickState) {
	CGEventRef event = deskpeer_create_relative_mouse_event(x, y, dx, dy, heldButton, flags, clickState);
	if (event) {
		CGEventPost(kCGHIDEventTap, event);
		CFRelease(event);
	}
}

static void deskpeer_inspect_relative_mouse_event(double x, double y, double dx, double dy, int heldButton, uint64_t flags, int64_t clickState,
	uint32_t *outType, uint64_t *outFlags, double *outDeltaX, double *outDeltaY, int64_t *outClickState) {
	CGEventRef event = deskpeer_create_relative_mouse_event(x, y, dx, dy, heldButton, flags, clickState);
	if (!event) {
		if (outType) *outType = 0;
		if (outFlags) *outFlags = 0;
		if (outDeltaX) *outDeltaX = 0;
		if (outDeltaY) *outDeltaY = 0;
		if (outClickState) *outClickState = 0;
		return;
	}
	if (outType) *outType = (uint32_t)CGEventGetType(event);
	if (outFlags) *outFlags = (uint64_t)CGEventGetFlags(event);
	if (outDeltaX) *outDeltaX = CGEventGetDoubleValueField(event, kCGMouseEventDeltaX);
	if (outDeltaY) *outDeltaY = CGEventGetDoubleValueField(event, kCGMouseEventDeltaY);
	if (outClickState) *outClickState = CGEventGetIntegerValueField(event, kCGMouseEventClickState);
	CFRelease(event);
}

static CGEventRef deskpeer_create_mouse_move_event(double x, double y, int64_t dx, int64_t dy, int heldButton, uint64_t flags, int64_t clickState) {
	CGEventType type = kCGEventMouseMoved;
	CGMouseButton button = kCGMouseButtonLeft;
	if (heldButton == 0) {
		type = kCGEventLeftMouseDragged;
		button = kCGMouseButtonLeft;
	} else if (heldButton == 1) {
		type = kCGEventRightMouseDragged;
		button = kCGMouseButtonRight;
	} else if (heldButton == 2) {
		type = kCGEventOtherMouseDragged;
		button = kCGMouseButtonCenter;
	}
	CGEventRef event = CGEventCreateMouseEvent(deskpeer_event_source(), type, CGPointMake(x, y), button);
	if (!event) {
		return NULL;
	}
	if (dx != 0) {
		CGEventSetIntegerValueField(event, kCGMouseEventDeltaX, dx);
	}
	if (dy != 0) {
		CGEventSetIntegerValueField(event, kCGMouseEventDeltaY, dy);
	}
	if (heldButton >= 0 && clickState > 0) {
		CGEventSetIntegerValueField(event, kCGMouseEventClickState, clickState);
	}
	CGEventSetFlags(event, (CGEventFlags)flags);
	return event;
}

static void deskpeer_post_mouse_move(double x, double y, int64_t dx, int64_t dy, int heldButton, uint64_t flags, int64_t clickState) {
	CGEventRef event = deskpeer_create_mouse_move_event(x, y, dx, dy, heldButton, flags, clickState);
	if (event) {
		CGEventPost(kCGHIDEventTap, event);
		CFRelease(event);
	}
}

static void deskpeer_inspect_mouse_move_event(double x, double y, int64_t dx, int64_t dy, int heldButton, uint64_t flags, int64_t clickState,
	uint32_t *outType, uint64_t *outFlags, int64_t *outDeltaX, int64_t *outDeltaY, int64_t *outClickState) {
	CGEventRef event = deskpeer_create_mouse_move_event(x, y, dx, dy, heldButton, flags, clickState);
	if (!event) {
		if (outType) *outType = 0;
		if (outFlags) *outFlags = 0;
		if (outDeltaX) *outDeltaX = 0;
		if (outDeltaY) *outDeltaY = 0;
		if (outClickState) *outClickState = 0;
		return;
	}
	if (outType) *outType = (uint32_t)CGEventGetType(event);
	if (outFlags) *outFlags = (uint64_t)CGEventGetFlags(event);
	if (outDeltaX) *outDeltaX = CGEventGetIntegerValueField(event, kCGMouseEventDeltaX);
	if (outDeltaY) *outDeltaY = CGEventGetIntegerValueField(event, kCGMouseEventDeltaY);
	if (outClickState) *outClickState = CGEventGetIntegerValueField(event, kCGMouseEventClickState);
	CFRelease(event);
}

static void deskpeer_post_mouse_button(int button, int down, double x, double y, uint64_t flags, int64_t clickState) {
	CGEventType type = kCGEventOtherMouseDown;
	CGMouseButton cgButton = kCGMouseButtonCenter;
	if (button == 0) {
		type = down ? kCGEventLeftMouseDown : kCGEventLeftMouseUp;
		cgButton = kCGMouseButtonLeft;
	} else if (button == 1) {
		type = down ? kCGEventRightMouseDown : kCGEventRightMouseUp;
		cgButton = kCGMouseButtonRight;
	} else if (down) {
		type = kCGEventOtherMouseDown;
	} else {
		type = kCGEventOtherMouseUp;
	}
	CGEventRef event = CGEventCreateMouseEvent(deskpeer_event_source(), type, CGPointMake(x, y), cgButton);
	if (event) {
		if (clickState > 0) {
			CGEventSetIntegerValueField(event, kCGMouseEventClickState, clickState);
		}
		CGEventSetFlags(event, (CGEventFlags)flags);
		CGEventPost(kCGHIDEventTap, event);
		CFRelease(event);
	}
}

static void deskpeer_post_scroll_pixels(int32_t dyPx, int32_t dxPx, uint64_t flags) {
	CGEventRef event = CGEventCreateScrollWheelEvent(deskpeer_event_source(), kCGScrollEventUnitPixel, 2, dyPx, dxPx);
	if (event) {
		CGEventSetFlags(event, (CGEventFlags)flags);
		CGEventPost(kCGHIDEventTap, event);
		CFRelease(event);
	}
}

static CGEventRef deskpeer_create_key_event(uint16_t code, int down, int isModifier, uint64_t flags) {
	CGEventRef event = CGEventCreateKeyboardEvent(deskpeer_event_source(), (CGKeyCode)code, down ? true : false);
	if (!event) {
		return NULL;
	}
	if (isModifier) {
		CGEventSetType(event, kCGEventFlagsChanged);
	}
	CGEventSetFlags(event, (CGEventFlags)flags);
	return event;
}

static void deskpeer_post_key(uint16_t code, int down, int isModifier, uint64_t flags) {
	CGEventRef event = deskpeer_create_key_event(code, down, isModifier, flags);
	if (event) {
		CGEventPost(kCGHIDEventTap, event);
		CFRelease(event);
	}
}

static void deskpeer_inspect_key_event(uint16_t code, int down, int isModifier, uint64_t flags, uint32_t *outType, uint64_t *outFlags) {
	CGEventRef event = deskpeer_create_key_event(code, down, isModifier, flags);
	if (!event) {
		if (outType) *outType = 0;
		if (outFlags) *outFlags = 0;
		return;
	}
	if (outType) *outType = (uint32_t)CGEventGetType(event);
	if (outFlags) *outFlags = (uint64_t)CGEventGetFlags(event);
	CFRelease(event);
}

static void deskpeer_post_unicode(const uint16_t *chars, int length) {
	CGEventSourceRef src = deskpeer_event_source();
	CGEventRef down = CGEventCreateKeyboardEvent(src, 0, true);
	if (down) {
		CGEventSetFlags(down, 0);
		CGEventKeyboardSetUnicodeString(down, length, (const UniChar *)chars);
		CGEventPost(kCGHIDEventTap, down);
		CFRelease(down);
	}
	CGEventRef up = CGEventCreateKeyboardEvent(src, 0, false);
	if (up) {
		CGEventSetFlags(up, 0);
		CGEventKeyboardSetUnicodeString(up, length, (const UniChar *)chars);
		CGEventPost(kCGHIDEventTap, up);
		CFRelease(up);
	}
}
*/
import "C"

import (
	"errors"
	"fmt"
	"image"
	"math"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"syngnat.top/deskpeer/internal/capture"
)

const (
	darwinInputCacheTTL      = 10 * time.Second
	darwinBoundsCacheTTL     = 30 * time.Second
	darwinBoundsRetryBackoff = 5 * time.Second
	darwinMaxUnicodeUnit     = 20
	darwinDoubleClickMaxMs   = 500 * time.Millisecond
	darwinDoubleClickDist    = 5.0
)

type darwinInjector struct {
	mu               sync.Mutex
	heldMask         uint32
	heldKeys         map[uint16]bool
	modFlags         uint64
	hasLastPos       bool
	lastX            float64
	lastY            float64
	lastClickBtn     int
	lastClickAt      time.Time
	lastClickX       float64
	lastClickY       float64
	clickState       [3]int64
	relAcc           relativeMouseAccumulator
	cachedBounds     image.Rectangle
	boundsAt         time.Time
	boundsRefreshing bool
	fetchBounds      func() image.Rectangle
	secureInputFn    func() bool
	postKeyFn        func(code uint16, down, isMod bool, flags uint64)
	postUnicodeFn    func(units []uint16)
	postMouseMoveFn  func(x, y float64, dx, dy int64, held int, flags uint64, clickState int64)
	postMouseBtnFn   func(button int, down bool, x, y float64, flags uint64, clickState int64)
	postRelMouseFn   func(x, y, dx, dy float64, held int, flags uint64, clickState int64)
	trustCheckFn     func() bool
	trustRefreshing  bool
	trustedUntil     time.Time
}

func newPlatformInjector() Injector { return &darwinInjector{lastClickBtn: -1} }

func (d *darwinInjector) postMouseMove(x, y float64, dx, dy int64, held int, flags uint64, clickState int64) {
	if d.postMouseMoveFn != nil {
		d.postMouseMoveFn(x, y, dx, dy, held, flags, clickState)
		return
	}
	C.deskpeer_post_mouse_move(C.double(x), C.double(y), C.int64_t(dx), C.int64_t(dy), C.int(held), C.uint64_t(flags), C.int64_t(clickState))
}

func (d *darwinInjector) postMouseButton(button int, down bool, x, y float64, flags uint64, clickState int64) {
	if d.postMouseBtnFn != nil {
		d.postMouseBtnFn(button, down, x, y, flags, clickState)
		return
	}
	C.deskpeer_post_mouse_button(C.int(button), C.int(boolInt(down)), C.double(x), C.double(y), C.uint64_t(flags), C.int64_t(clickState))
}

func (d *darwinInjector) postRelativeMouse(x, y, dx, dy float64, held int, flags uint64, clickState int64) {
	if d.postRelMouseFn != nil {
		d.postRelMouseFn(x, y, dx, dy, held, flags, clickState)
		return
	}
	C.deskpeer_post_relative_mouse(C.double(x), C.double(y), C.double(dx), C.double(dy), C.int(held), C.uint64_t(flags), C.int64_t(clickState))
}

func (d *darwinInjector) isSecureInputEnabled() bool {
	if d.secureInputFn != nil {
		return d.secureInputFn()
	}
	return C.deskpeer_secure_input_enabled() != 0
}

func (d *darwinInjector) postKey(code uint16, down, isMod bool, flags uint64) {
	if d.postKeyFn != nil {
		d.postKeyFn(code, down, isMod, flags)
		return
	}
	C.deskpeer_post_key(C.uint16_t(code), C.int(boolInt(down)), C.int(boolInt(isMod)), C.uint64_t(flags))
}

func (d *darwinInjector) postUnicode(units []uint16) {
	if len(units) == 0 {
		return
	}
	if d.postUnicodeFn != nil {
		cp := append([]uint16(nil), units...)
		d.postUnicodeFn(cp)
		return
	}
	C.deskpeer_post_unicode((*C.uint16_t)(unsafe.Pointer(&units[0])), C.int(len(units)))
}

func (d *darwinInjector) Inject(event Event) error {
	if err := Validate(event); err != nil {
		return err
	}
	if err := d.checkAccessibility(); err != nil {
		return err
	}
	switch event.effectiveKind() {
	case "mouse":
		if event.Relative && event.Action == "move" {
			return d.InjectRelativeMouse(event.DX, event.DY)
		}
		return d.injectMouse(event)
	case KindMouseMove:
		if event.Relative {
			return d.InjectRelativeMouse(event.DX, event.DY)
		}
		absEv := event
		absEv.Type = "mouse"
		absEv.Action = "move"
		return d.injectMouse(absEv)
	case "key":
		// Never short-circuit on IsSecureEventInputEnabled(): macOS lock screen
		// (loginwindow) and password fields enable Secure Event Input to stop
		// keyloggers from sniffing keystrokes, while still accepting CGEventPost
		// from an Accessibility-trusted process.
		return d.injectDarwinKey(event)
	case "text":
		units := utf16.Encode([]rune(event.Text))
		if len(units) == 0 {
			return errors.New("text is empty")
		}
		if d.isSecureInputEnabled() {
			return d.injectDarwinSecureText(event.Text)
		}
		for _, chunk := range chunkUTF16(units, darwinMaxUnicodeUnit) {
			d.postUnicode(chunk)
		}
		return nil
	default:
		return ErrUnsupported
	}
}

func (d *darwinInjector) queryAccessibilityTrusted() bool {
	if d.trustCheckFn != nil {
		return d.trustCheckFn()
	}
	return C.deskpeer_accessibility_trusted() != 0
}

func (d *darwinInjector) refreshAccessibilityAsync() {
	trusted := d.queryAccessibilityTrusted()
	now := time.Now()
	d.mu.Lock()
	if trusted {
		d.trustedUntil = now.Add(darwinInputCacheTTL)
	} else {
		d.trustedUntil = time.Time{}
	}
	d.trustRefreshing = false
	d.mu.Unlock()
}

func (d *darwinInjector) checkAccessibility() error {
	now := time.Now()
	d.mu.Lock()
	if !d.trustedUntil.IsZero() {
		if now.Before(d.trustedUntil) {
			d.mu.Unlock()
			return nil
		}
		// Keep mouse moves/drags non-blocking once trusted: refresh AXIsProcessTrusted()
		// asynchronously so synchronous tccd IPC never stalls live input.
		if !d.trustRefreshing {
			d.trustRefreshing = true
			go d.refreshAccessibilityAsync()
		}
		d.mu.Unlock()
		return nil
	}
	d.mu.Unlock()
	if !d.queryAccessibilityTrusted() {
		return errors.New("macOS Accessibility permission is required for DeskPeer input")
	}
	d.mu.Lock()
	d.trustedUntil = now.Add(darwinInputCacheTTL)
	d.mu.Unlock()
	return nil
}

func (d *darwinInjector) queryVirtualBounds() image.Rectangle {
	if d.fetchBounds != nil {
		return d.fetchBounds()
	}
	return capture.VirtualBounds(capture.New().Monitors())
}

func (d *darwinInjector) refreshBoundsAsync() {
	virtual := d.queryVirtualBounds()
	now := time.Now()
	d.mu.Lock()
	if virtual.Dx() > 0 && virtual.Dy() > 0 {
		d.cachedBounds = virtual
		d.boundsAt = now
	} else {
		// Back off retries for 5s when displays are asleep/empty so mouse moves
		// do not spawn a 125 Hz background CoreGraphics polling storm.
		d.boundsAt = now.Add(-darwinBoundsCacheTTL + darwinBoundsRetryBackoff)
	}
	d.boundsRefreshing = false
	d.mu.Unlock()
}

func (d *darwinInjector) virtualBounds() (image.Rectangle, error) {
	now := time.Now()
	d.mu.Lock()
	if d.cachedBounds.Dx() > 0 && d.cachedBounds.Dy() > 0 {
		bounds := d.cachedBounds
		if now.Sub(d.boundsAt) >= darwinBoundsCacheTTL && !d.boundsRefreshing {
			d.boundsRefreshing = true
			go d.refreshBoundsAsync()
		}
		d.mu.Unlock()
		return bounds, nil
	}
	d.mu.Unlock()

	virtual := d.queryVirtualBounds()
	if virtual.Dx() <= 0 || virtual.Dy() <= 0 {
		return image.Rectangle{}, errors.New("macOS virtual screen bounds are unavailable")
	}
	d.mu.Lock()
	d.cachedBounds = virtual
	d.boundsAt = now
	d.mu.Unlock()
	return virtual, nil
}

func (d *darwinInjector) injectMouse(event Event) error {
	if event.Action == "wheel" {
		if !event.Relative && event.X >= 0 && event.X <= 1 && event.Y >= 0 && event.Y <= 1 {
			if virtual, err := d.virtualBounds(); err == nil {
				x, y := clampVirtualCoords(virtual, event.X, event.Y)
				d.mu.Lock()
				dx, dy := darwinMouseMoveDelta(d.hasLastPos, d.lastX, d.lastY, x, y)
				d.hasLastPos = true
				d.lastX, d.lastY = x, y
				held := activeHeldButton(d.heldMask)
				clickState := darwinHeldClickState(held, d.clickState)
				flags := d.modFlags
				d.mu.Unlock()
				d.postMouseMove(x, y, dx, dy, held, flags, clickState)
			}
		}
		dyPx := darwinScrollPixels(event.Delta)
		// DeskPeer DeltaX > 0 follows Windows HWHEEL (scroll right); macOS wheel2 > 0 scrolls left.
		dxPx := -darwinScrollPixels(event.DeltaX)
		if dyPx != 0 || dxPx != 0 {
			d.mu.Lock()
			flags := d.modFlags
			d.mu.Unlock()
			C.deskpeer_post_scroll_pixels(C.int32_t(dyPx), C.int32_t(dxPx), C.uint64_t(flags))
		}
		return nil
	}
	var x, y float64
	if event.Relative {
		var cx, cy C.double
		C.deskpeer_current_cursor_pos(&cx, &cy)
		x, y = float64(cx), float64(cy)
	} else {
		virtual, err := d.virtualBounds()
		if err != nil {
			return err
		}
		x, y = clampVirtualCoords(virtual, event.X, event.Y)
	}
	if event.Action == "move" {
		d.mu.Lock()
		dx, dy := darwinMouseMoveDelta(d.hasLastPos, d.lastX, d.lastY, x, y)
		d.hasLastPos = true
		d.lastX, d.lastY = x, y
		held := activeHeldButton(d.heldMask)
		clickState := darwinHeldClickState(held, d.clickState)
		flags := d.modFlags
		d.mu.Unlock()
		d.postMouseMove(x, y, dx, dy, held, flags, clickState)
		return nil
	}
	button, err := darwinButton(event.Button)
	if err != nil {
		return err
	}
	down := event.Action == "down"
	now := time.Now()
	d.mu.Lock()
	d.hasLastPos = true
	d.lastX, d.lastY = x, y
	var clickState int64
	if down {
		d.heldMask |= 1 << uint(button)
		if d.lastClickBtn == button && !d.lastClickAt.IsZero() && now.Sub(d.lastClickAt) <= darwinDoubleClickMaxMs &&
			math.Hypot(x-d.lastClickX, y-d.lastClickY) <= darwinDoubleClickDist {
			clickState = d.clickState[button] + 1
			if clickState > 3 {
				clickState = 1
			}
		} else {
			clickState = 1
		}
		d.clickState[button] = clickState
		d.lastClickBtn = button
		d.lastClickAt = now
		d.lastClickX = x
		d.lastClickY = y
	} else {
		d.heldMask &^= 1 << uint(button)
		clickState = d.clickState[button]
		if clickState <= 0 {
			clickState = 1
		}
	}
	flags := d.modFlags
	d.mu.Unlock()
	d.postMouseButton(button, down, x, y, flags, clickState)
	return nil
}

func clampVirtualCoords(virtual image.Rectangle, nx, ny float64) (float64, float64) {
	x := float64(virtual.Min.X) + nx*float64(virtual.Dx()-1)
	y := float64(virtual.Min.Y) + ny*float64(virtual.Dy()-1)
	if maxX := float64(virtual.Max.X - 1); x > maxX {
		x = maxX
	} else if minX := float64(virtual.Min.X); x < minX {
		x = minX
	}
	if maxY := float64(virtual.Max.Y - 1); y > maxY {
		y = maxY
	} else if minY := float64(virtual.Min.Y); y < minY {
		y = minY
	}
	return x, y
}

func activeHeldButton(mask uint32) int {
	for button := 0; button < 3; button++ {
		if mask&(1<<uint(button)) != 0 {
			return button
		}
	}
	return -1
}

func (d *darwinInjector) InjectRelativeMouse(dx, dy float64) error {
	if err := validateRelativeDelta(dx, dy); err != nil {
		return err
	}
	if err := d.checkAccessibility(); err != nil {
		return err
	}
	d.mu.Lock()
	ix, iy := d.relAcc.Accumulate(dx, dy)
	if ix == 0 && iy == 0 {
		d.mu.Unlock()
		return nil
	}
	hasLast := d.hasLastPos
	curX, curY := d.lastX, d.lastY
	bounds := d.cachedBounds
	held := activeHeldButton(d.heldMask)
	clickState := darwinHeldClickState(held, d.clickState)
	flags := d.modFlags
	d.mu.Unlock()

	if bounds.Empty() {
		if vb, err := d.virtualBounds(); err == nil {
			bounds = vb
		}
	}
	if !hasLast {
		var cx, cy C.double
		C.deskpeer_current_cursor_pos(&cx, &cy)
		curX, curY = float64(cx), float64(cy)
	}
	nx := curX + float64(ix)
	ny := curY + float64(iy)
	if bounds.Dx() > 0 && bounds.Dy() > 0 {
		if maxX := float64(bounds.Max.X - 1); nx > maxX {
			nx = maxX
		} else if minX := float64(bounds.Min.X); nx < minX {
			nx = minX
		}
		if maxY := float64(bounds.Max.Y - 1); ny > maxY {
			ny = maxY
		} else if minY := float64(bounds.Min.Y); ny < minY {
			ny = minY
		}
	}

	d.mu.Lock()
	d.hasLastPos = true
	d.lastX = nx
	d.lastY = ny
	d.mu.Unlock()

	d.postRelativeMouse(nx, ny, float64(ix), float64(iy), held, flags, clickState)
	return nil
}

func darwinInspectCreatedRelativeMouseEvent(x, y, dx, dy float64, held int, flags uint64, clickState int64) (eventType uint32, eventFlags uint64, outDX, outDY float64, outClickState int64) {
	var cType C.uint32_t
	var cFlags C.uint64_t
	var cDX, cDY C.double
	var cClick C.int64_t
	C.deskpeer_inspect_relative_mouse_event(C.double(x), C.double(y), C.double(dx), C.double(dy), C.int(held), C.uint64_t(flags), C.int64_t(clickState), &cType, &cFlags, &cDX, &cDY, &cClick)
	return uint32(cType), uint64(cFlags), float64(cDX), float64(cDY), int64(cClick)
}

func darwinInspectCreatedMouseMoveEvent(x, y float64, dx, dy int64, held int, flags uint64, clickState int64) (eventType uint32, eventFlags uint64, outDX, outDY, outClickState int64) {
	var cType C.uint32_t
	var cFlags C.uint64_t
	var cDX, cDY, cClick C.int64_t
	C.deskpeer_inspect_mouse_move_event(C.double(x), C.double(y), C.int64_t(dx), C.int64_t(dy), C.int(held), C.uint64_t(flags), C.int64_t(clickState), &cType, &cFlags, &cDX, &cDY, &cClick)
	return uint32(cType), uint64(cFlags), int64(cDX), int64(cDY), int64(cClick)
}

func (d *darwinInjector) Reset() {
	d.mu.Lock()
	mask := d.heldMask
	d.heldMask = 0
	clickStates := d.clickState
	d.clickState = [3]int64{}
	d.lastClickBtn = -1
	d.lastClickAt = time.Time{}
	hasLast := d.hasLastPos
	x, y := d.lastX, d.lastY
	d.hasLastPos = false
	d.lastX, d.lastY = 0, 0
	bounds := d.cachedBounds
	var keysToRelease []uint16
	for k := range d.heldKeys {
		keysToRelease = append(keysToRelease, k)
	}
	d.heldKeys = nil
	d.modFlags = 0
	d.relAcc.Reset()
	d.mu.Unlock()
	if (mask == 0 && len(keysToRelease) == 0) || d.checkAccessibility() != nil {
		return
	}
	if !hasLast {
		if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
			if vb, err := d.virtualBounds(); err == nil {
				bounds = vb
			}
		}
		x = float64(bounds.Min.X + bounds.Dx()/2)
		y = float64(bounds.Min.Y + bounds.Dy()/2)
	}
	for button := 0; button < 3; button++ {
		if mask&(1<<uint(button)) != 0 {
			d.postMouseButton(button, false, x, y, 0, darwinHeldClickState(button, clickStates))
		}
	}
	for _, code := range keysToRelease {
		isMod := darwinIsModifierKeycode(code)
		d.postKey(code, false, isMod, 0)
	}
}

func darwinScrollLines(delta int32) int32 {
	if delta == 0 {
		return 0
	}
	lines := delta / 120
	if lines == 0 {
		if delta < 0 {
			return -1
		}
		return 1
	}
	if lines > 20 {
		return 20
	}
	if lines < -20 {
		return -20
	}
	return lines
}

func darwinScrollPixels(delta int32) int32 {
	if delta == 0 {
		return 0
	}
	px := delta * 3 / 10
	if px == 0 {
		if delta < 0 {
			return -1
		}
		return 1
	}
	if px > 720 {
		return 720
	}
	if px < -720 {
		return -720
	}
	return px
}

func darwinModifierFlagForKeycode(code uint16) uint64 {
	switch code {
	case 56:
		return uint64(C.kCGEventFlagMaskShift) | uint64(C.NX_DEVICELSHIFTKEYMASK)
	case 60:
		return uint64(C.kCGEventFlagMaskShift) | uint64(C.NX_DEVICERSHIFTKEYMASK)
	case 59:
		return uint64(C.kCGEventFlagMaskControl) | uint64(C.NX_DEVICELCTLKEYMASK)
	case 62:
		return uint64(C.kCGEventFlagMaskControl) | uint64(C.NX_DEVICERCTLKEYMASK)
	case 58:
		return uint64(C.kCGEventFlagMaskAlternate) | uint64(C.NX_DEVICELALTKEYMASK)
	case 61:
		return uint64(C.kCGEventFlagMaskAlternate) | uint64(C.NX_DEVICERALTKEYMASK)
	case 55:
		return uint64(C.kCGEventFlagMaskCommand) | uint64(C.NX_DEVICELCMDKEYMASK)
	case 54:
		return uint64(C.kCGEventFlagMaskCommand) | uint64(C.NX_DEVICERCMDKEYMASK)
	default:
		return 0
	}
}

func darwinIsModifierKeycode(code uint16) bool {
	return darwinModifierFlagForKeycode(code) != 0
}

func darwinModifierFlagsForHeldKeys(held map[uint16]bool) uint64 {
	var flags uint64
	for code := range held {
		flags |= darwinModifierFlagForKeycode(code)
	}
	return flags
}

func darwinInspectCreatedKeyEvent(code uint16, down, isModifier bool, flags uint64) (eventType uint32, eventFlags uint64) {
	var cType C.uint32_t
	var cFlags C.uint64_t
	C.deskpeer_inspect_key_event(C.uint16_t(code), C.int(boolInt(down)), C.int(boolInt(isModifier)), C.uint64_t(flags), &cType, &cFlags)
	return uint32(cType), uint64(cFlags)
}

func (d *darwinInjector) injectDarwinKey(event Event) error {
	var code uint16
	var ok bool
	if event.Code != 0 {
		code, ok = hidToMacKeycode(event.Code)
	} else {
		code, ok = keyNameToMacKeycode(event.Key)
	}
	if !ok {
		return fmt.Errorf("unsupported macOS key %q or HID code 0x%x", event.Key, event.Code)
	}
	down := event.Action == "down"
	isMod := darwinIsModifierKeycode(code)
	d.mu.Lock()
	if d.heldKeys == nil {
		d.heldKeys = make(map[uint16]bool)
	}
	if down {
		d.heldKeys[code] = true
	} else {
		delete(d.heldKeys, code)
	}
	d.modFlags = darwinModifierFlagsForHeldKeys(d.heldKeys)
	flags := d.modFlags
	d.mu.Unlock()
	d.postKey(code, down, isMod, flags)
	return nil
}

// injectDarwinSecureText delivers text events while macOS Secure Event Input is
// active (e.g. mobile keyboard typing a lock-screen or NSSecureTextField
// password). Printable US-ASCII characters are posted as real hardware
// CGKeyCode (+ Shift) events so loginwindow accepts them reliably, while any
// non-ASCII characters still fall back to CGEventKeyboardSetUnicodeString.
func (d *darwinInjector) injectDarwinSecureText(text string) error {
	runes := []rune(text)
	if len(runes) == 0 {
		return errors.New("text is empty")
	}
	var pendingUnicode []rune
	flushUnicode := func() {
		if len(pendingUnicode) == 0 {
			return
		}
		units := utf16.Encode(pendingUnicode)
		for _, chunk := range chunkUTF16(units, darwinMaxUnicodeUnit) {
			d.postUnicode(chunk)
		}
		pendingUnicode = pendingUnicode[:0]
	}
	shiftMask := darwinModifierFlagForKeycode(56)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '\r' && i+1 < len(runes) && runes[i+1] == '\n' {
			i++
		}
		code, needShift, ok := asciiRuneToMacKeycode(r)
		if !ok {
			pendingUnicode = append(pendingUnicode, r)
			continue
		}
		flushUnicode()
		if needShift {
			d.postKey(56, true, true, shiftMask)
			d.postKey(code, true, false, shiftMask)
			d.postKey(code, false, false, shiftMask)
			d.postKey(56, false, true, 0)
		} else {
			d.postKey(code, true, false, 0)
			d.postKey(code, false, false, 0)
		}
	}
	flushUnicode()
	return nil
}

func darwinButton(button string) (int, error) {
	switch strings.ToLower(strings.TrimSpace(button)) {
	case "", "left":
		return 0, nil
	case "right":
		return 1, nil
	case "middle":
		return 2, nil
	default:
		return 0, errors.New("unsupported mouse button")
	}
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
