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

// configureAgentBackgroundPolicy initializes AppKit in Accessory policy for the
// live macOS host-agent process (after instance-lock acquisition). Together
// with LSUIElement=true in DeskPeer.app/Contents/Info.plist (which prevents
// LaunchServices from ever birthing --agent processes as Foreground/Dock tiles
// while the GUI promotes itself to Regular), this ensures NSCursor shape
// tracking works without creating a Dock icon, Cmd+Tab entry, or menu bar.
func configureAgentBackgroundPolicy() {
	C.deskpeer_configure_darwin_agent_activation_policy()
}
