//go:build darwin && cgo

package agentapp

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit -framework CoreGraphics -framework CoreFoundation
#import <AppKit/AppKit.h>
#include <CoreGraphics/CoreGraphics.h>
#include <CoreFoundation/CoreFoundation.h>

static void deskpeer_configure_darwin_agent_activation_policy(void) {
	@autoreleasepool {
		// Only configure AppKit activation policy when running inside an active
		// GUI/Aqua WindowServer session; headless SSH/CI runs skip AppKit.
		CFDictionaryRef session = CGSessionCopyCurrentDictionary();
		if (session == NULL) {
			return;
		}
		CFRelease(session);
		NSApplication *app = [NSApplication sharedApplication];
		[app setActivationPolicy:NSApplicationActivationPolicyAccessory];
	}
}
*/
import "C"

// configureAgentBackgroundPolicy pins the macOS host-agent subprocess of the
// unified DeskPeer.app bundle to NSApplicationActivationPolicyAccessory
// (identical to LSUIElement=true) so it never spawns a second Dock icon,
// Cmd+Tab entry, or menu bar even if Apple frameworks touch AppKit.
func configureAgentBackgroundPolicy() {
	C.deskpeer_configure_darwin_agent_activation_policy()
}
