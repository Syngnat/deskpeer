//go:build darwin && cgo

package input

/*
#cgo LDFLAGS: -framework ApplicationServices -framework CoreFoundation
#include <ApplicationServices/ApplicationServices.h>
#include <CoreFoundation/CoreFoundation.h>
#include <string.h>

static void deskpeer_copy_cfstring(CFTypeRef val, char *buf, size_t bufLen) {
	if (!buf || bufLen == 0) return;
	buf[0] = '\0';
	if (!val || CFGetTypeID(val) != CFStringGetTypeID()) return;
	CFStringGetCString((CFStringRef)val, buf, (CFIndex)bufLen, kCFStringEncodingUTF8);
}

static int deskpeer_darwin_focused_ax(char *roleBuf, size_t roleLen, char *subroleBuf, size_t subroleLen, int *valueSettable, int *editable) {
	if (roleBuf && roleLen > 0) roleBuf[0] = '\0';
	if (subroleBuf && subroleLen > 0) subroleBuf[0] = '\0';
	if (valueSettable) *valueSettable = 0;
	if (editable) *editable = 0;

	if (!AXIsProcessTrusted()) {
		return 0;
	}
	AXUIElementRef systemWide = AXUIElementCreateSystemWide();
	if (!systemWide) {
		return 0;
	}
	CFTypeRef focusedRef = NULL;
	AXError err = AXUIElementCopyAttributeValue(systemWide, kAXFocusedUIElementAttribute, &focusedRef);
	CFRelease(systemWide);
	if (err != kAXErrorSuccess || !focusedRef || CFGetTypeID(focusedRef) != AXUIElementGetTypeID()) {
		if (focusedRef) CFRelease(focusedRef);
		return 0;
	}
	AXUIElementRef focused = (AXUIElementRef)focusedRef;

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

	Boolean settable = false;
	if (AXUIElementIsAttributeSettable(focused, kAXValueAttribute, &settable) == kAXErrorSuccess && settable) {
		if (valueSettable) *valueSettable = 1;
	}

	CFTypeRef editableRef = NULL;
	if (AXUIElementCopyAttributeValue(focused, CFSTR("AXEditable"), &editableRef) == kAXErrorSuccess && editableRef) {
		if (CFGetTypeID(editableRef) == CFBooleanGetTypeID() && CFBooleanGetValue((CFBooleanRef)editableRef)) {
			if (editable) *editable = 1;
		}
		CFRelease(editableRef);
	}

	CFRelease(focused);
	return 1;
}
*/
import "C"

import "unsafe"

// FocusedTextInputSupported reports whether the host OS can natively inspect
// whether keyboard focus sits inside an editable text field.
func FocusedTextInputSupported() bool {
	return true
}

// IsFocusedTextInput queries macOS Accessibility for the currently focused UI
// element and reports whether it accepts live text input.
func IsFocusedTextInput() (bool, bool) {
	var roleBuf [64]C.char
	var subroleBuf [64]C.char
	var valueSettable C.int
	var editable C.int
	ok := C.deskpeer_darwin_focused_ax(
		&roleBuf[0], C.size_t(len(roleBuf)),
		&subroleBuf[0], C.size_t(len(subroleBuf)),
		&valueSettable,
		&editable,
	)
	if ok == 0 {
		return false, false
	}
	role := C.GoString((*C.char)(unsafe.Pointer(&roleBuf[0])))
	subrole := C.GoString((*C.char)(unsafe.Pointer(&subroleBuf[0])))
	return classifyDarwinAXFocus(role, subrole, valueSettable != 0, editable != 0), true
}
