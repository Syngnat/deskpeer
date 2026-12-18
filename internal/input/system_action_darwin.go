//go:build darwin && cgo

package input

/*
#cgo LDFLAGS: -framework ApplicationServices -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>
#include <dlfcn.h>
#include <stdlib.h>

typedef void (*deskpeer_core_dock_send_fn)(CFStringRef notification, int arg);

static deskpeer_core_dock_send_fn deskpeer_resolve_core_dock_send(void) {
	void *sym = dlsym(RTLD_DEFAULT, "CoreDockSendNotification");
	if (sym != NULL) {
		return (deskpeer_core_dock_send_fn)sym;
	}
	void *handle = dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", RTLD_LAZY);
	if (!handle) {
		return NULL;
	}
	return (deskpeer_core_dock_send_fn)dlsym(handle, "CoreDockSendNotification");
}

static int deskpeer_has_core_dock_send(void) {
	return deskpeer_resolve_core_dock_send() != NULL ? 1 : 0;
}

static int deskpeer_core_dock_notify(const char *name) {
	if (!name) {
		return 0;
	}
	deskpeer_core_dock_send_fn fn = deskpeer_resolve_core_dock_send();
	if (!fn) {
		return 0;
	}
	CFStringRef cfName = CFStringCreateWithCString(kCFAllocatorDefault, name, kCFStringEncodingUTF8);
	if (!cfName) {
		return 0;
	}
	fn(cfName, 0);
	CFRelease(cfName);
	return 1;
}
*/
import "C"

import (
	"fmt"
	"os/exec"
	"strings"
	"time"
	"unsafe"

	"syngnat.top/deskpeer/internal/capture"
)

const (
	darwinDockNotifyMissionControl = "com.apple.expose.awake"
	darwinDockNotifyShowDesktop    = "com.apple.showdesktop.awake"
	darwinMissionControlBinary     = "/System/Applications/Mission Control.app/Contents/MacOS/Mission Control"
	darwinReturnKeycode            = uint16(36)
	darwinRevealKeyHoldDuration    = 20 * time.Millisecond
)

var (
	darwinRevealPasswordWakeFn = capture.WakeDisplay
	darwinRevealKeyHoldFn      = func() { time.Sleep(darwinRevealKeyHoldDuration) }
)

func hasDarwinCoreDockSend() bool {
	return C.deskpeer_has_core_dock_send() == 1
}

func sendDarwinCoreDockNotification(name string) bool {
	cname := C.CString(name)
	defer C.free(unsafe.Pointer(cname))
	return C.deskpeer_core_dock_notify(cname) == 1
}

func darwinDockSpecForSystemAction(action string) (notification string, cliArgs []string, ok bool) {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case ActionShowAllWindows:
		return darwinDockNotifyMissionControl, nil, true
	case ActionShowDesktop:
		return darwinDockNotifyShowDesktop, []string{"1"}, true
	default:
		return "", nil, false
	}
}

func (d *darwinInjector) PerformSystemAction(action string) error {
	if err := d.checkAccessibility(); err != nil {
		return err
	}
	if strings.EqualFold(strings.TrimSpace(action), ActionRevealPasswordPrompt) {
		if darwinRevealPasswordWakeFn != nil {
			darwinRevealPasswordWakeFn()
		}
		// Post plain hardware Return (kVK_Return = 36, flags = 0) so macOS
		// lock screens showing "Touch ID or Enter Password" expand and focus
		// the password field even if modifier keys were previously held.
		d.postKey(darwinReturnKeycode, true, false, 0)
		if darwinRevealKeyHoldFn != nil {
			darwinRevealKeyHoldFn()
		}
		d.postKey(darwinReturnKeycode, false, false, 0)
		return nil
	}
	notification, cliArgs, ok := darwinDockSpecForSystemAction(action)
	if !ok {
		return fmt.Errorf("unsupported system action %q", action)
	}
	if sendDarwinCoreDockNotification(notification) {
		return nil
	}
	cmd := exec.Command(darwinMissionControlBinary, cliArgs...)
	if err := cmd.Start(); err == nil {
		go func() { _ = cmd.Wait() }()
		return nil
	}
	return injectSystemActionSequence(d.Inject, "darwin", action)
}
