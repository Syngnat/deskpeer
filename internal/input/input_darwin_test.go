//go:build darwin && cgo

package input

import (
	"image"
	"sync/atomic"
	"testing"
	"time"
)

func TestDarwinScrollLinesPreservesSignAndClamps(t *testing.T) {
	cases := []struct {
		delta int32
		want  int32
	}{
		{delta: 0, want: 0},
		{delta: 60, want: 1},
		{delta: -60, want: -1},
		{delta: 120, want: 1},
		{delta: -240, want: -2},
		{delta: 10_000, want: 20},
		{delta: -10_000, want: -20},
	}
	for _, tc := range cases {
		if got := darwinScrollLines(tc.delta); got != tc.want {
			t.Errorf("darwinScrollLines(%d) = %d, want %d", tc.delta, got, tc.want)
		}
	}
	if got := darwinScrollPixels(120); got != 36 {
		t.Errorf("darwinScrollPixels(120) = %d, want 36", got)
	}
	if got := darwinScrollPixels(-2); got != -1 {
		t.Errorf("darwinScrollPixels(-2) = %d, want -1", got)
	}
}

func TestDarwinModifierFlagsAndCGEventCreation(t *testing.T) {
	const (
		cgEventKeyDown      uint32 = 10
		cgEventKeyUp        uint32 = 11
		cgEventFlagsChanged uint32 = 12
		cmdMask             uint64 = 0x00100000
		deviceLCmdMask      uint64 = 0x00000008
		deviceRCmdMask      uint64 = 0x00000010
	)

	// Left Command down + Right Command down, then release Left Command -> Right Command stays set!
	held := map[uint16]bool{55: true, 54: true}
	both := darwinModifierFlagsForHeldKeys(held)
	if both != (cmdMask | deviceLCmdMask | deviceRCmdMask) {
		t.Fatalf("both Cmd flags = 0x%x, want 0x%x", both, cmdMask|deviceLCmdMask|deviceRCmdMask)
	}
	delete(held, 55)
	rightOnly := darwinModifierFlagsForHeldKeys(held)
	if rightOnly != (cmdMask | deviceRCmdMask) {
		t.Fatalf("right Cmd flags = 0x%x, want 0x%x", rightOnly, cmdMask|deviceRCmdMask)
	}
	delete(held, 54)
	if none := darwinModifierFlagsForHeldKeys(held); none != 0 {
		t.Fatalf("released Cmd flags = 0x%x, want 0", none)
	}

	// Modifier press/release must emit kCGEventFlagsChanged with exact flags (including 0 on release).
	lcmdFlags := darwinModifierFlagForKeycode(55)
	evType, evFlags := darwinInspectCreatedKeyEvent(55, true, true, lcmdFlags)
	if evType != cgEventFlagsChanged {
		t.Fatalf("Command down event type = %d, want kCGEventFlagsChanged (%d)", evType, cgEventFlagsChanged)
	}
	if evFlags&lcmdFlags != lcmdFlags {
		t.Fatalf("Command down flags = 0x%x, missing 0x%x", evFlags, lcmdFlags)
	}

	evType, evFlags = darwinInspectCreatedKeyEvent(8, true, false, lcmdFlags)
	if evType != cgEventKeyDown {
		t.Fatalf("Cmd+C down event type = %d, want kCGEventKeyDown (%d)", evType, cgEventKeyDown)
	}
	if evFlags&lcmdFlags != lcmdFlags {
		t.Fatalf("Cmd+C down flags = 0x%x, missing 0x%x", evFlags, lcmdFlags)
	}

	evType, evFlags = darwinInspectCreatedKeyEvent(8, false, false, lcmdFlags)
	if evType != cgEventKeyUp {
		t.Fatalf("Cmd+C up event type = %d, want kCGEventKeyUp (%d)", evType, cgEventKeyUp)
	}

	evType, evFlags = darwinInspectCreatedKeyEvent(55, false, true, 0)
	if evType != cgEventFlagsChanged {
		t.Fatalf("Command up event type = %d, want kCGEventFlagsChanged (%d)", evType, cgEventFlagsChanged)
	}
	if evFlags&cmdMask != 0 {
		t.Fatalf("Command up retained command mask: 0x%x", evFlags)
	}
}

func TestDarwinVirtualBoundsCaches30sAndRefreshesAsync(t *testing.T) {
	if darwinBoundsCacheTTL != 30*time.Second {
		t.Fatalf("darwinBoundsCacheTTL = %v, want 30s", darwinBoundsCacheTTL)
	}
	var calls atomic.Int32
	gate := make(chan struct{})
	refreshDone := make(chan struct{})
	first := image.Rect(0, 0, 1920, 1080)
	second := image.Rect(0, 0, 2560, 1440)

	inj := &darwinInjector{
		lastClickBtn: -1,
		fetchBounds: func() image.Rectangle {
			n := calls.Add(1)
			if n == 1 {
				return first
			}
			<-gate
			defer close(refreshDone)
			return second
		},
	}

	// Cold call populates synchronously.
	got, err := inj.virtualBounds()
	if err != nil || got != first {
		t.Fatalf("initial virtualBounds = (%v, %v), want (%v, nil)", got, err, first)
	}
	if calls.Load() != 1 {
		t.Fatalf("initial calls = %d, want 1", calls.Load())
	}

	// Within 30s TTL: returns cached bounds without re-querying.
	got, err = inj.virtualBounds()
	if err != nil || got != first || calls.Load() != 1 {
		t.Fatalf("fresh cached virtualBounds = (%v, %v, calls=%d), want (%v, nil, 1)", got, err, calls.Load(), first)
	}

	// Expire TTL (> 30s): hot-path call MUST return cached bounds immediately
	// without blocking on the slow fetchBounds gate, and refresh asynchronously.
	inj.mu.Lock()
	inj.boundsAt = time.Now().Add(-31 * time.Second)
	inj.mu.Unlock()

	start := time.Now()
	got, err = inj.virtualBounds()
	elapsed := time.Since(start)
	if err != nil || got != first {
		t.Fatalf("stale virtualBounds = (%v, %v), want cached (%v, nil)", got, err, first)
	}
	if elapsed > 20*time.Millisecond {
		t.Fatalf("stale virtualBounds blocked input hot path for %v, want non-blocking", elapsed)
	}

	// Second call while async refresh is in-flight must not spawn duplicate refreshes.
	_, _ = inj.virtualBounds()
	close(gate)
	select {
	case <-refreshDone:
	case <-time.After(time.Second):
		t.Fatal("async bounds refresh did not finish")
	}

	// Wait briefly for refreshBoundsAsync to commit cachedBounds after defer close.
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		got, err = inj.virtualBounds()
		if err == nil && got == second {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got != second {
		t.Fatalf("post-refresh virtualBounds = %v, want %v", got, second)
	}
	if calls.Load() != 2 {
		t.Fatalf("total fetchBounds calls = %d, want 2 (no duplicate concurrent refresh)", calls.Load())
	}
}

func TestDarwinVirtualBoundsEmptyRefreshBacksOff5s(t *testing.T) {
	var calls atomic.Int32
	emptyDone := make(chan struct{})
	initial := image.Rect(0, 0, 1920, 1080)

	inj := &darwinInjector{
		lastClickBtn: -1,
		fetchBounds: func() image.Rectangle {
			if calls.Add(1) == 1 {
				return initial
			}
			defer func() {
				select {
				case <-emptyDone:
				default:
					close(emptyDone)
				}
			}()
			return image.Rectangle{} // simulate sleeping/detached display
		},
	}

	got, err := inj.virtualBounds()
	if err != nil || got != initial {
		t.Fatalf("initial virtualBounds = (%v, %v), want (%v, nil)", got, err, initial)
	}

	// Expire 30s cache to trigger async refresh that returns empty bounds.
	inj.mu.Lock()
	inj.boundsAt = time.Now().Add(-darwinBoundsCacheTTL - time.Second)
	inj.mu.Unlock()

	if got, err = inj.virtualBounds(); err != nil || got != initial {
		t.Fatalf("stale virtualBounds = (%v, %v), want cached %v", got, err, initial)
	}
	select {
	case <-emptyDone:
	case <-time.After(time.Second):
		t.Fatal("empty async refresh did not run")
	}
	// Wait for refreshBoundsAsync to release boundsRefreshing.
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		inj.mu.Lock()
		refreshing := inj.boundsRefreshing
		inj.mu.Unlock()
		if !refreshing {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}

	// Rapid mouse moves right after empty refresh must reuse cached bounds
	// without spawning another goroutine during the 5s retry backoff window.
	for i := 0; i < 20; i++ {
		if got, err = inj.virtualBounds(); err != nil || got != initial {
			t.Fatalf("backed-off virtualBounds #%d = (%v, %v), want %v", i, got, err, initial)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("fetchBounds calls during 5s backoff = %d, want 2 (no polling storm)", calls.Load())
	}
}

func TestDarwinSecureInputPostsKeysAndSynthesizesASCIIForLockScreen(t *testing.T) {
	secure := false
	type postedKey struct {
		code  uint16
		down  bool
		isMod bool
		flags uint64
	}
	var posted []postedKey
	var postedUnicode [][]uint16

	inj := &darwinInjector{
		lastClickBtn:  -1,
		trustedUntil:  time.Now().Add(time.Minute),
		secureInputFn: func() bool { return secure },
		postKeyFn: func(code uint16, down, isMod bool, flags uint64) {
			posted = append(posted, postedKey{code: code, down: down, isMod: isMod, flags: flags})
		},
		postUnicodeFn: func(units []uint16) {
			postedUnicode = append(postedUnicode, units)
		},
	}

	// Press Left Command before Secure Input becomes active.
	if err := inj.Inject(Event{Type: "key", Action: "down", Key: "cmd"}); err != nil {
		t.Fatalf("cmd down before secure input failed: %v", err)
	}
	if inj.modFlags == 0 || !inj.heldKeys[55] {
		t.Fatalf("expected cmd held before secure input, heldKeys=%v modFlags=0x%x", inj.heldKeys, inj.modFlags)
	}

	// Secure Input activates (e.g. macOS lock screen loginwindow or password box).
	secure = true

	// Releasing Left Command clears heldKeys + modFlags cleanly.
	if err := inj.Inject(Event{Type: "key", Action: "up", Key: "cmd"}); err != nil {
		t.Fatalf("cmd up under secure input = %v, want nil", err)
	}
	if len(inj.heldKeys) != 0 || inj.modFlags != 0 {
		t.Fatalf("held state after MetaLeft up under secure input = (held=%v, flags=0x%x), want empty/0", inj.heldKeys, inj.modFlags)
	}

	// Physical keystrokes MUST still be posted to CGEventPost so desktop
	// controllers can unlock the macOS lock screen and type into password fields.
	if err := inj.Inject(Event{Type: "key", Action: "down", Key: "a"}); err != nil {
		t.Fatalf("key 'a' down under secure input = %v, want nil", err)
	}
	if err := inj.Inject(Event{Type: "key", Action: "up", Key: "a"}); err != nil {
		t.Fatalf("key 'a' up under secure input = %v, want nil", err)
	}
	if len(posted) != 4 || posted[2].code != 0 || !posted[2].down || posted[3].code != 0 || posted[3].down {
		t.Fatalf("expected physical 'a' down/up posted under secure input, got %+v", posted)
	}

	// Mobile/text password injection under Secure Input translates printable
	// US-ASCII characters into real hardware CGKeyCode (+ Shift) events while
	// preserving Unicode fallback for non-ASCII characters.
	posted = nil
	if err := inj.Inject(Event{Type: "text", Text: "Ab1!中"}); err != nil {
		t.Fatalf("text under secure input = %v, want nil", err)
	}
	shiftMask := darwinModifierFlagForKeycode(56)
	wantKeys := []postedKey{
		// 'A': Shift down -> 'a' (0) down/up -> Shift up
		{code: 56, down: true, isMod: true, flags: shiftMask},
		{code: 0, down: true, isMod: false, flags: shiftMask},
		{code: 0, down: false, isMod: false, flags: shiftMask},
		{code: 56, down: false, isMod: true, flags: 0},
		// 'b': 11 down/up
		{code: 11, down: true, isMod: false, flags: 0},
		{code: 11, down: false, isMod: false, flags: 0},
		// '1': 18 down/up
		{code: 18, down: true, isMod: false, flags: 0},
		{code: 18, down: false, isMod: false, flags: 0},
		// '!': Shift down -> '1' (18) down/up -> Shift up
		{code: 56, down: true, isMod: true, flags: shiftMask},
		{code: 18, down: true, isMod: false, flags: shiftMask},
		{code: 18, down: false, isMod: false, flags: shiftMask},
		{code: 56, down: false, isMod: true, flags: 0},
	}
	if len(posted) != len(wantKeys) {
		t.Fatalf("secure text key sequence len = %d, want %d; got %+v", len(posted), len(wantKeys), posted)
	}
	for i := range wantKeys {
		if posted[i] != wantKeys[i] {
			t.Fatalf("secure text key[%d] = %+v, want %+v", i, posted[i], wantKeys[i])
		}
	}
	if len(postedUnicode) != 1 || len(postedUnicode[0]) != 1 || postedUnicode[0][0] != uint16('中') {
		t.Fatalf("expected non-ASCII rune '中' via postUnicode, got %+v", postedUnicode)
	}

	// Normal (non-secure) text continues to use postUnicode directly.
	secure = false
	posted = nil
	postedUnicode = nil
	if err := inj.Inject(Event{Type: "text", Text: "hello"}); err != nil {
		t.Fatalf("normal text = %v, want nil", err)
	}
	if len(posted) != 0 || len(postedUnicode) != 1 {
		t.Fatalf("normal text should use postUnicode directly; keys=%+v unicode=%+v", posted, postedUnicode)
	}
}

func TestDarwinMouseDragEventPopulatesDeltasAndClickState(t *testing.T) {
	const cgEventLeftMouseDragged uint32 = 6
	evType, _, dx, dy, clickState := darwinInspectCreatedMouseMoveEvent(420, 310, 14, -9, 0, 0, 2)
	if evType != cgEventLeftMouseDragged {
		t.Fatalf("drag event type = %d, want kCGEventLeftMouseDragged (%d)", evType, cgEventLeftMouseDragged)
	}
	if dx != 14 || dy != -9 {
		t.Fatalf("drag event deltas = (%d, %d), want (14, -9)", dx, dy)
	}
	if clickState != 2 {
		t.Fatalf("drag event clickState = %d, want 2", clickState)
	}

	// Sibling relative-mouse drag event must also populate kCGMouseEventClickState.
	relType, _, relDX, relDY, relClick := darwinInspectCreatedRelativeMouseEvent(420, 310, 7, -4, 0, 0, 2)
	if relType != cgEventLeftMouseDragged || relDX != 7 || relDY != -4 || relClick != 2 {
		t.Fatalf("relative drag event = (type=%d dx=%.1f dy=%.1f click=%d), want (6, 7, -4, 2)", relType, relDX, relDY, relClick)
	}
}

func TestDarwinInjectorDragDeltaClickStateRelativeAndReset(t *testing.T) {
	type moveCall struct {
		x, y       float64
		dx, dy     int64
		held       int
		clickState int64
	}
	type btnCall struct {
		button     int
		down       bool
		clickState int64
	}
	type relCall struct {
		dx, dy     float64
		held       int
		clickState int64
	}
	var moves []moveCall
	var btns []btnCall
	var rels []relCall

	inj := &darwinInjector{
		lastClickBtn: -1,
		trustedUntil: time.Now().Add(time.Minute),
		fetchBounds:  func() image.Rectangle { return image.Rect(0, 0, 1001, 1001) },
		postMouseMoveFn: func(x, y float64, dx, dy int64, held int, _ uint64, clickState int64) {
			moves = append(moves, moveCall{x: x, y: y, dx: dx, dy: dy, held: held, clickState: clickState})
		},
		postMouseBtnFn: func(button int, down bool, _, _ float64, _ uint64, clickState int64) {
			btns = append(btns, btnCall{button: button, down: down, clickState: clickState})
		},
		postRelMouseFn: func(_, _, dx, dy float64, held int, _ uint64, clickState int64) {
			rels = append(rels, relCall{dx: dx, dy: dy, held: held, clickState: clickState})
		},
	}

	// Double-click hold (down -> up -> down) sets clickState=2, then absolute + relative drags carry clickState=2 and exact deltas.
	for _, ev := range []Event{
		{Type: "mouse", Action: "down", Button: "left", X: 0.1, Y: 0.2},
		{Type: "mouse", Action: "up", Button: "left", X: 0.1, Y: 0.2},
		{Type: "mouse", Action: "down", Button: "left", X: 0.1, Y: 0.2},
		{Type: "mouse", Action: "move", X: 0.15, Y: 0.22},
	} {
		if err := inj.Inject(ev); err != nil {
			t.Fatalf("Inject(%+v): %v", ev, err)
		}
	}
	if len(moves) != 1 || moves[0].dx != 50 || moves[0].dy != 20 || moves[0].held != 0 || moves[0].clickState != 2 {
		t.Fatalf("absolute drag move = %+v, want dx=50 dy=20 held=0 clickState=2", moves)
	}
	if err := inj.InjectRelativeMouse(12, -5); err != nil {
		t.Fatalf("InjectRelativeMouse: %v", err)
	}
	if len(rels) != 1 || rels[0].dx != 12 || rels[0].dy != -5 || rels[0].held != 0 || rels[0].clickState != 2 {
		t.Fatalf("relative drag move = %+v, want dx=12 dy=-5 held=0 clickState=2", rels)
	}

	// Reset releases held left button with tracked clickState=2 and clears hasLastPos/clickState
	// so the first post-reset move produces zero jump delta.
	inj.Reset()
	if len(btns) != 4 || btns[3].down || btns[3].clickState != 2 {
		t.Fatalf("Reset release button = %+v, want up with clickState=2", btns)
	}
	if err := inj.Inject(Event{Type: "mouse", Action: "move", X: 0.8, Y: 0.9}); err != nil {
		t.Fatalf("post-reset move: %v", err)
	}
	if len(moves) != 2 || moves[1].dx != 0 || moves[1].dy != 0 || moves[1].held != -1 || moves[1].clickState != 0 {
		t.Fatalf("post-reset move = %+v, want zero jump delta (0, 0) and hover clickState=0", moves[1])
	}
}

func TestDarwinAccessibilityCacheRefreshesAsyncWithoutBlockingDrag(t *testing.T) {
	var calls atomic.Int32
	gate := make(chan struct{})
	refreshDone := make(chan struct{})
	var trusted atomic.Bool
	trusted.Store(true)
	inj := &darwinInjector{
		lastClickBtn: -1,
		trustCheckFn: func() bool {
			n := calls.Add(1)
			if n == 1 {
				return true
			}
			if n == 2 {
				<-gate
				defer close(refreshDone)
			}
			return trusted.Load()
		},
	}
	if err := inj.checkAccessibility(); err != nil {
		t.Fatalf("cold checkAccessibility = %v, want nil", err)
	}
	inj.mu.Lock()
	inj.trustedUntil = time.Now().Add(-time.Second)
	inj.mu.Unlock()

	start := time.Now()
	if err := inj.checkAccessibility(); err != nil {
		t.Fatalf("expired trusted checkAccessibility = %v, want nil", err)
	}
	if elapsed := time.Since(start); elapsed > 20*time.Millisecond {
		t.Fatalf("expired checkAccessibility blocked input hot path for %v", elapsed)
	}

	trusted.Store(false)
	close(gate)
	select {
	case <-refreshDone:
	case <-time.After(time.Second):
		t.Fatal("async accessibility refresh did not complete")
	}
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		inj.mu.Lock()
		refreshing := inj.trustRefreshing
		inj.mu.Unlock()
		if !refreshing {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if err := inj.checkAccessibility(); err == nil {
		t.Fatal("revoked accessibility must fail closed after async refresh")
	}
}
