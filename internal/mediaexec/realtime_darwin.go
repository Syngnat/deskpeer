//go:build darwin && cgo

package mediaexec

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework CoreFoundation -framework Foundation
#include <CoreFoundation/CoreFoundation.h>
#import <Foundation/Foundation.h>

static void *deskpeer_realtime_activity_begin(void) {
	@autoreleasepool {
		// Prevent macOS from coalescing timers or demoting the process to
		// background QoS / efficiency cores while the controller window is
		// unfocused during an active remote desktop session, while still
		// allowing idle display/system sleep.
		NSActivityOptions opts = NSActivityUserInitiatedAllowingIdleSystemSleep |
			NSActivityLatencyCritical;
		id<NSObject> token = [[NSProcessInfo processInfo] beginActivityWithOptions:opts
		                                                                    reason:@"DeskPeer realtime video pipeline"];
		if (token == nil) {
			return NULL;
		}
		return (void *)CFBridgingRetain(token);
	}
}

static void deskpeer_realtime_activity_end(void *tokenPtr) {
	if (tokenPtr == NULL) {
		return;
	}
	@autoreleasepool {
		id<NSObject> token = (id<NSObject>)CFBridgingRelease(tokenPtr);
		if (token != nil) {
			[[NSProcessInfo processInfo] endActivity:token];
		}
	}
}
*/
import "C"

import (
	"sync"
	"unsafe"
)

var (
	darwinRealtimeMu    sync.Mutex
	darwinRealtimeToken unsafe.Pointer
)

func setCurrentProcessPowerThrottling(st powerThrottlingState) error {
	darwinRealtimeMu.Lock()
	defer darwinRealtimeMu.Unlock()
	if st.ControlMask != 0 && st.StateMask == 0 {
		if darwinRealtimeToken == nil {
			darwinRealtimeToken = C.deskpeer_realtime_activity_begin()
		}
		return nil
	}
	if darwinRealtimeToken != nil {
		tok := darwinRealtimeToken
		darwinRealtimeToken = nil
		C.deskpeer_realtime_activity_end(tok)
	}
	return nil
}

func setChildProcessPowerThrottling(int, powerThrottlingState) error { return nil }

func darwinRealtimeActivityActive() bool {
	darwinRealtimeMu.Lock()
	defer darwinRealtimeMu.Unlock()
	return darwinRealtimeToken != nil
}
