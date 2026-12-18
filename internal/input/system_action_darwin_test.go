//go:build darwin && cgo

package input

import (
	"reflect"
	"testing"
	"time"
)

func TestDarwinCoreDockSpecAndSymbol(t *testing.T) {
	if !hasDarwinCoreDockSend() {
		t.Fatal("expected CoreDockSendNotification symbol to resolve from ApplicationServices on macOS")
	}

	notif, args, ok := darwinDockSpecForSystemAction(ActionShowAllWindows)
	if !ok || notif != darwinDockNotifyMissionControl || len(args) != 0 {
		t.Fatalf("show_all_windows spec = (%q, %#v, %v)", notif, args, ok)
	}

	notif, args, ok = darwinDockSpecForSystemAction(ActionShowDesktop)
	if !ok || notif != darwinDockNotifyShowDesktop || !reflect.DeepEqual(args, []string{"1"}) {
		t.Fatalf("show_desktop spec = (%q, %#v, %v)", notif, args, ok)
	}

	if _, _, ok := darwinDockSpecForSystemAction("unknown"); ok {
		t.Fatal("expected unknown system action to return ok=false")
	}
}

func TestDarwinRevealPasswordPromptWakesDisplayAndPostsCleanReturn(t *testing.T) {
	origWake := darwinRevealPasswordWakeFn
	origHold := darwinRevealKeyHoldFn
	defer func() {
		darwinRevealPasswordWakeFn = origWake
		darwinRevealKeyHoldFn = origHold
	}()

	var order []string
	darwinRevealPasswordWakeFn = func() bool {
		order = append(order, "wake")
		return true
	}
	darwinRevealKeyHoldFn = func() {
		order = append(order, "hold")
	}
	type postedKey struct {
		code  uint16
		down  bool
		isMod bool
		flags uint64
	}
	var posted []postedKey
	inj := &darwinInjector{
		lastClickBtn: -1,
		trustedUntil: time.Now().Add(time.Minute),
		heldKeys:     map[uint16]bool{55: true}, // simulate stale Command modifier held
		modFlags:     darwinModifierFlagForKeycode(55),
		postKeyFn: func(code uint16, down, isMod bool, flags uint64) {
			if down {
				order = append(order, "down")
			} else {
				order = append(order, "up")
			}
			posted = append(posted, postedKey{code: code, down: down, isMod: isMod, flags: flags})
		},
	}

	if err := inj.PerformSystemAction(ActionRevealPasswordPrompt); err != nil {
		t.Fatalf("PerformSystemAction(%q) failed: %v", ActionRevealPasswordPrompt, err)
	}
	if !reflect.DeepEqual(order, []string{"wake", "down", "hold", "up"}) {
		t.Fatalf("execution order = %v, want [wake down hold up]", order)
	}
	want := []postedKey{
		{code: darwinReturnKeycode, down: true, isMod: false, flags: 0},
		{code: darwinReturnKeycode, down: false, isMod: false, flags: 0},
	}
	if !reflect.DeepEqual(posted, want) {
		t.Fatalf("posted keys = %+v, want %+v", posted, want)
	}
}
