//go:build darwin && cgo

package input

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework ApplicationServices -framework CoreFoundation -framework Carbon -framework AppKit
#import <AppKit/AppKit.h>
#include <ApplicationServices/ApplicationServices.h>
#include <CoreFoundation/CoreFoundation.h>
#include <Carbon/Carbon.h>
#include <string.h>
#include <strings.h>
#include <sys/types.h>

static void deskpeer_copy_cfstring(CFTypeRef val, char *buf, size_t bufLen) {
	if (!buf || bufLen == 0) return;
	buf[0] = '\0';
	if (!val || CFGetTypeID(val) != CFStringGetTypeID()) return;
	CFStringGetCString((CFStringRef)val, buf, (CFIndex)bufLen, kCFStringEncodingUTF8);
}

static void deskpeer_copy_bundle_id_for_pid(pid_t pid, char *buf, size_t bufLen) {
	if (!buf || bufLen == 0) return;
	buf[0] = '\0';
	if (pid <= 0) return;
	@autoreleasepool {
		NSRunningApplication *app = [NSRunningApplication runningApplicationWithProcessIdentifier:pid];
		NSString *bid = app.bundleIdentifier;
		if (bid != nil && bid.length > 0) {
			const char *utf8 = [bid UTF8String];
			if (utf8 != NULL) {
				strlcpy(buf, utf8, bufLen);
			}
		}
	}
}

static void deskpeer_wake_darwin_ax_app(AXUIElementRef appElem, int enableEnhancedUI) {
	if (!appElem) return;
	// Electron apps lazily construct their AX tree when AXManualAccessibility is set.
	AXUIElementSetAttributeValue(appElem, CFSTR("AXManualAccessibility"), kCFBooleanTrue);
	if (enableEnhancedUI) {
		// Chromium browsers lazily construct their AX tree when AXEnhancedUserInterface is set.
		AXUIElementSetAttributeValue(appElem, CFSTR("AXEnhancedUserInterface"), kCFBooleanTrue);
	}
}

static int deskpeer_is_chromium_bundle(const char *bid) {
	if (!bid || bid[0] == '\0') return 0;
	static const char *prefixes[] = {
		"com.google.Chrome",
		"com.microsoft.edgemac",
		"com.brave.Browser",
		"company.thebrowser.Browser",
		"org.chromium.Chromium",
		"com.operasoftware.",
		"com.vivaldi.",
	};
	size_t n = sizeof(prefixes) / sizeof(prefixes[0]);
	for (size_t i = 0; i < n; i++) {
		if (strncasecmp(bid, prefixes[i], strlen(prefixes[i])) == 0) {
			return 1;
		}
	}
	return 0;
}

static int deskpeer_focus_cursor_pos(double *outX, double *outY) {
	CGEventRef ev = CGEventCreate(NULL);
	if (!ev) {
		return 0;
	}
	CGPoint pt = CGEventGetLocation(ev);
	CFRelease(ev);
	if (outX) *outX = pt.x;
	if (outY) *outY = pt.y;
	return 1;
}

static int deskpeer_copy_ax_bounds(AXUIElementRef elem, double *left, double *top, double *right, double *bottom) {
	if (!elem) return 0;
	CFTypeRef posRef = NULL;
	CFTypeRef sizeRef = NULL;
	if (AXUIElementCopyAttributeValue(elem, kAXPositionAttribute, &posRef) == kAXErrorSuccess && posRef) {
		if (AXUIElementCopyAttributeValue(elem, kAXSizeAttribute, &sizeRef) == kAXErrorSuccess && sizeRef) {
			CGPoint pt = CGPointZero;
			CGSize sz = CGSizeZero;
			int ok = (CFGetTypeID(posRef) == AXValueGetTypeID() &&
				CFGetTypeID(sizeRef) == AXValueGetTypeID() &&
				AXValueGetValue((AXValueRef)posRef, kAXValueTypeCGPoint, &pt) &&
				AXValueGetValue((AXValueRef)sizeRef, kAXValueTypeCGSize, &sz) &&
				sz.width > 0 && sz.height > 0);
			CFRelease(sizeRef);
			CFRelease(posRef);
			if (ok) {
				if (left) *left = pt.x;
				if (top) *top = pt.y;
				if (right) *right = pt.x + sz.width;
				if (bottom) *bottom = pt.y + sz.height;
				return 1;
			}
		} else {
			CFRelease(posRef);
		}
	}
	CFTypeRef frameRef = NULL;
	if (AXUIElementCopyAttributeValue(elem, CFSTR("AXFrame"), &frameRef) == kAXErrorSuccess && frameRef) {
		CGRect rect = CGRectZero;
		int ok = (CFGetTypeID(frameRef) == AXValueGetTypeID() &&
			AXValueGetValue((AXValueRef)frameRef, kAXValueTypeCGRect, &rect) &&
			rect.size.width > 0 && rect.size.height > 0);
		CFRelease(frameRef);
		if (ok) {
			if (left) *left = rect.origin.x;
			if (top) *top = rect.origin.y;
			if (right) *right = rect.origin.x + rect.size.width;
			if (bottom) *bottom = rect.origin.y + rect.size.height;
			return 1;
		}
	}
	return 0;
}

static int deskpeer_darwin_focused_ax(
	char *roleBuf, size_t roleLen,
	char *subroleBuf, size_t subroleLen,
	char *bundleBuf, size_t bundleLen,
	int *enabled,
	int *valueSettable,
	int *selectedTextSettable,
	int *selectedRangeSettable,
	int *editable,
	int *secureInput,
	int *hasBounds,
	double *boundLeft,
	double *boundTop,
	double *boundRight,
	double *boundBottom
) {
	if (roleBuf && roleLen > 0) roleBuf[0] = '\0';
	if (subroleBuf && subroleLen > 0) subroleBuf[0] = '\0';
	if (bundleBuf && bundleLen > 0) bundleBuf[0] = '\0';
	if (enabled) *enabled = 1;
	if (valueSettable) *valueSettable = 0;
	if (selectedTextSettable) *selectedTextSettable = 0;
	if (selectedRangeSettable) *selectedRangeSettable = 0;
	if (editable) *editable = 0;
	if (secureInput) *secureInput = IsSecureEventInputEnabled() ? 1 : 0;
	if (hasBounds) *hasBounds = 0;
	if (boundLeft) *boundLeft = 0;
	if (boundTop) *boundTop = 0;
	if (boundRight) *boundRight = 0;
	if (boundBottom) *boundBottom = 0;

	if (!AXIsProcessTrusted()) {
		return 0;
	}
	AXUIElementRef systemWide = AXUIElementCreateSystemWide();
	if (!systemWide) {
		return 0;
	}

	CFTypeRef focusedRef = NULL;
	AXError err = AXUIElementCopyAttributeValue(systemWide, kAXFocusedUIElementAttribute, &focusedRef);

	int needWake = (err != kAXErrorSuccess || !focusedRef || CFGetTypeID(focusedRef) != AXUIElementGetTypeID());
	if (!needWake) {
		CFTypeRef probeRole = NULL;
		if (AXUIElementCopyAttributeValue((AXUIElementRef)focusedRef, kAXRoleAttribute, &probeRole) == kAXErrorSuccess && probeRole) {
			char tmpRole[64];
			deskpeer_copy_cfstring(probeRole, tmpRole, sizeof(tmpRole));
			CFRelease(probeRole);
			if (strcmp(tmpRole, "AXApplication") == 0 || strcmp(tmpRole, "AXWindow") == 0 || strcmp(tmpRole, "AXWebArea") == 0) {
				needWake = 1;
			}
		}
	}

	if (needWake) {
		CFTypeRef appRef = NULL;
		if (AXUIElementCopyAttributeValue(systemWide, kAXFocusedApplicationAttribute, &appRef) == kAXErrorSuccess && appRef) {
			if (CFGetTypeID(appRef) == AXUIElementGetTypeID()) {
				pid_t appPid = 0;
				AXUIElementGetPid((AXUIElementRef)appRef, &appPid);
				deskpeer_copy_bundle_id_for_pid(appPid, bundleBuf, bundleLen);
				deskpeer_wake_darwin_ax_app((AXUIElementRef)appRef, deskpeer_is_chromium_bundle(bundleBuf));
				if (focusedRef) {
					CFRelease(focusedRef);
					focusedRef = NULL;
				}
				err = AXUIElementCopyAttributeValue(systemWide, kAXFocusedUIElementAttribute, &focusedRef);
			}
			CFRelease(appRef);
		}
	}

	CFRelease(systemWide);
	if (err != kAXErrorSuccess || !focusedRef || CFGetTypeID(focusedRef) != AXUIElementGetTypeID()) {
		if (focusedRef) CFRelease(focusedRef);
		return 0;
	}
	AXUIElementRef focused = (AXUIElementRef)focusedRef;

	if (bundleBuf && bundleLen > 0 && bundleBuf[0] == '\0') {
		pid_t pid = 0;
		if (AXUIElementGetPid(focused, &pid) == kAXErrorSuccess) {
			deskpeer_copy_bundle_id_for_pid(pid, bundleBuf, bundleLen);
		}
	}

	CFTypeRef roleRef = NULL;
	if (AXUIElementCopyAttributeValue(focused, kAXRoleAttribute, &roleRef) == kAXErrorSuccess && roleRef) {
		deskpeer_copy_cfstring(roleRef, roleBuf, roleLen);
		CFRelease(roleRef);
	}
	CFTypeRef subroleRef = NULL;
	if (AXUIElementCopyAttributeValue(focused, kAXSubroleAttribute, &subroleRef) == kAXErrorSuccess && subroleRef) {
		deskpeer_copy_cfstring(subroleRef, subroleBuf, subroleLen);
		CFRelease(subroleRef);
	}
	CFTypeRef enabledRef = NULL;
	if (AXUIElementCopyAttributeValue(focused, kAXEnabledAttribute, &enabledRef) == kAXErrorSuccess && enabledRef) {
		if (CFGetTypeID(enabledRef) == CFBooleanGetTypeID() && !CFBooleanGetValue((CFBooleanRef)enabledRef)) {
			if (enabled) *enabled = 0;
		}
		CFRelease(enabledRef);
	}

	Boolean settable = false;
	if (AXUIElementIsAttributeSettable(focused, kAXValueAttribute, &settable) == kAXErrorSuccess && settable) {
		if (valueSettable) *valueSettable = 1;
	}
	settable = false;
	if (AXUIElementIsAttributeSettable(focused, kAXSelectedTextAttribute, &settable) == kAXErrorSuccess && settable) {
		if (selectedTextSettable) *selectedTextSettable = 1;
	}
	settable = false;
	if (AXUIElementIsAttributeSettable(focused, kAXSelectedTextRangeAttribute, &settable) == kAXErrorSuccess && settable) {
		if (selectedRangeSettable) *selectedRangeSettable = 1;
	}

	CFTypeRef editableRef = NULL;
	if (AXUIElementCopyAttributeValue(focused, CFSTR("AXEditable"), &editableRef) == kAXErrorSuccess && editableRef) {
		if (CFGetTypeID(editableRef) == CFBooleanGetTypeID() && CFBooleanGetValue((CFBooleanRef)editableRef)) {
			if (editable) *editable = 1;
		}
		CFRelease(editableRef);
	}

	if (deskpeer_copy_ax_bounds(focused, boundLeft, boundTop, boundRight, boundBottom)) {
		if (hasBounds) *hasBounds = 1;
	}

	CFRelease(focused);
	return 1;
}
*/
import "C"

import (
	"image"
	"sync"
	"time"
	"unsafe"

	"syngnat.top/deskpeer/internal/capture"
)

var (
	darwinFocusBoundsMu sync.Mutex
	darwinFocusBounds   image.Rectangle
	darwinFocusBoundsAt time.Time
)

func darwinFocusVirtualBounds() image.Rectangle {
	now := time.Now()
	darwinFocusBoundsMu.Lock()
	if darwinFocusBounds.Dx() > 0 && darwinFocusBounds.Dy() > 0 && now.Sub(darwinFocusBoundsAt) < 5*time.Second {
		b := darwinFocusBounds
		darwinFocusBoundsMu.Unlock()
		return b
	}
	darwinFocusBoundsMu.Unlock()

	virtual := capture.VirtualBounds(capture.New().Monitors())
	if virtual.Dx() > 0 && virtual.Dy() > 0 {
		darwinFocusBoundsMu.Lock()
		darwinFocusBounds = virtual
		darwinFocusBoundsAt = now
		darwinFocusBoundsMu.Unlock()
	}
	return virtual
}

func resolveClickPointDarwin(query TextInputFocusQuery) (x, y float64, ok bool) {
	if query.AllowNonHitFocus {
		return 0, 0, false
	}
	if query.HasPoint {
		if virtual := darwinFocusVirtualBounds(); virtual.Dx() > 0 && virtual.Dy() > 0 {
			cx, cy := clampVirtualCoords(virtual, query.NormX, query.NormY)
			return cx, cy, true
		}
	}
	if query.HasPoint || query.UseCursorPos {
		var cx, cy C.double
		if C.deskpeer_focus_cursor_pos(&cx, &cy) != 0 {
			return float64(cx), float64(cy), true
		}
	}
	return 0, 0, false
}

// FocusedTextInputSupported reports whether the host OS can natively inspect
// whether keyboard focus sits inside an editable text field.
func FocusedTextInputSupported() bool {
	return true
}

// IsFocusedTextInput queries macOS Accessibility (plus Secure Event Input
// fallback for loginwindow lock-screen password prompts) and reports whether
// the currently focused UI element accepts live text input.
func IsFocusedTextInput() (bool, bool) {
	return IsFocusedTextInputAt(TextInputFocusQuery{})
}

// IsFocusedTextInputAt queries macOS Accessibility and verifies that an
// unlocked click landed inside the focused text element's screen bounds.
func IsFocusedTextInputAt(query TextInputFocusQuery) (bool, bool) {
	var roleBuf [64]C.char
	var subroleBuf [64]C.char
	var bundleBuf [128]C.char
	var enabled C.int
	var valueSettable C.int
	var selectedTextSettable C.int
	var selectedRangeSettable C.int
	var editable C.int
	var secureInput C.int
	var hasBounds C.int
	var boundLeft, boundTop, boundRight, boundBottom C.double
	ok := C.deskpeer_darwin_focused_ax(
		&roleBuf[0], C.size_t(len(roleBuf)),
		&subroleBuf[0], C.size_t(len(subroleBuf)),
		&bundleBuf[0], C.size_t(len(bundleBuf)),
		&enabled,
		&valueSettable,
		&selectedTextSettable,
		&selectedRangeSettable,
		&editable,
		&secureInput,
		&hasBounds,
		&boundLeft,
		&boundTop,
		&boundRight,
		&boundBottom,
	)
	axAvailable := ok != 0
	if !axAvailable && secureInput == 0 {
		return false, false
	}
	clickX, clickY, hasClick := resolveClickPointDarwin(query)
	role := C.GoString((*C.char)(unsafe.Pointer(&roleBuf[0])))
	subrole := C.GoString((*C.char)(unsafe.Pointer(&subroleBuf[0])))
	bundleID := C.GoString((*C.char)(unsafe.Pointer(&bundleBuf[0])))
	bounds := focusBounds{
		Left:   float64(boundLeft),
		Top:    float64(boundTop),
		Right:  float64(boundRight),
		Bottom: float64(boundBottom),
	}
	return classifyDarwinAXFocusInfo(darwinAXFocusInfo{
		AXAvailable:           axAvailable,
		Role:                  role,
		Subrole:               subrole,
		Enabled:               enabled != 0,
		ValueSettable:         valueSettable != 0,
		SelectedTextSettable:  selectedTextSettable != 0,
		SelectedRangeSettable: selectedRangeSettable != 0,
		Editable:              editable != 0,
		SecureInputEnabled:    secureInput != 0,
		InTerminalApp:         isDarwinTerminalBundleID(bundleID),
		HasBounds:             hasBounds != 0 && bounds.valid(),
		Bounds:                bounds,
		HasClickPoint:         hasClick,
		ClickX:                clickX,
		ClickY:                clickY,
		AllowNonHitFocus:      query.AllowNonHitFocus,
	}), true
}
