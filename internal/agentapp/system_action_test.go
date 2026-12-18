package agentapp

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"sync"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/protocol"
)

type spySystemActionInjector struct {
	mu      sync.Mutex
	actions []string
	err     error
	called  chan string
	blockCh chan struct{}
}

func (s *spySystemActionInjector) Inject(input.Event) error { return nil }

func (s *spySystemActionInjector) PerformSystemAction(action string) error {
	s.mu.Lock()
	s.actions = append(s.actions, action)
	err := s.err
	called := s.called
	blockCh := s.blockCh
	s.mu.Unlock()
	if called != nil {
		called <- action
	}
	if blockCh != nil {
		<-blockCh
	}
	return err
}

func (s *spySystemActionInjector) snapshotActions() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.actions...)
}

func (s *spySystemActionInjector) setErr(err error) {
	s.mu.Lock()
	s.err = err
	s.mu.Unlock()
}

func TestLiveSessionHandleSystemActionPermissionsAndPause(t *testing.T) {
	spy := &spySystemActionInjector{called: make(chan string, 8)}
	a := &agent{injector: spy, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	s := &liveSession{
		agent:       a,
		permissions: protocol.Permissions{Screen: true, Keyboard: false},
		done:        make(chan struct{}),
	}
	t.Cleanup(func() { close(s.done) })

	sendAction := func(action string) {
		raw, err := json.Marshal(protocol.ControlMessage{
			Type:   protocol.ControlSystemAction,
			Action: action,
		})
		if err != nil {
			t.Fatal(err)
		}
		s.handleControl(raw)
	}
	waitAction := func(want string) {
		t.Helper()
		select {
		case got := <-spy.called:
			if got != want {
				t.Fatalf("performed action = %q, want %q", got, want)
			}
		case <-time.After(time.Second):
			t.Fatalf("timed out waiting for system action %q", want)
		}
	}
	expectNoAction := func(reason string) {
		t.Helper()
		select {
		case got := <-spy.called:
			t.Fatalf("expected action blocked (%s), got %q", reason, got)
		case <-time.After(40 * time.Millisecond):
		}
	}

	// Keyboard permission denied -> blocked.
	sendAction(protocol.SystemActionShowAllWindows)
	expectNoAction("keyboard permission false")

	// Grant keyboard permission -> allowed.
	s.permsMu.Lock()
	s.permissions.Keyboard = true
	s.permsMu.Unlock()
	sendAction(protocol.SystemActionShowAllWindows)
	waitAction(protocol.SystemActionShowAllWindows)
	sendAction(protocol.SystemActionShowDesktop)
	waitAction(protocol.SystemActionShowDesktop)
	sendAction(protocol.SystemActionRevealPasswordPrompt)
	waitAction(protocol.SystemActionRevealPasswordPrompt)
	if got := spy.snapshotActions(); !reflect.DeepEqual(got, []string{
		protocol.SystemActionShowAllWindows,
		protocol.SystemActionShowDesktop,
		protocol.SystemActionRevealPasswordPrompt,
	}) {
		t.Fatalf("performed actions = %#v, want [show_all_windows show_desktop reveal_password_prompt]", got)
	}

	// Paused by host -> blocked.
	s.paused.Store(true)
	sendAction(protocol.SystemActionShowDesktop)
	expectNoAction("paused session")
	s.paused.Store(false)

	// Unknown action -> ignored safely.
	sendAction("reboot_host")
	expectNoAction("unknown action")

	// Local input preemption -> blocked.
	s.localPriority.Store(true)
	s.localPreemptUntil.Store(time.Now().Add(time.Second).UnixMilli())
	sendAction(protocol.SystemActionShowAllWindows)
	expectNoAction("local priority preemption")

	// Error returned by injector does not panic when control channel is absent.
	s.localPriority.Store(false)
	spy.setErr(errors.New("boom"))
	sendAction(protocol.SystemActionShowDesktop)
	waitAction(protocol.SystemActionShowDesktop)
	if got := spy.snapshotActions(); len(got) != 4 {
		t.Fatalf("expected 4 performed actions, got %#v", got)
	}
}

func TestLiveSessionHandleSystemActionDoesNotBlockControlPing(t *testing.T) {
	dc, msgs := newConnectedControlPair(t)
	blockCh := make(chan struct{})
	spy := &spySystemActionInjector{
		called:  make(chan string, 2),
		blockCh: blockCh,
	}
	a := &agent{injector: spy, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	s := &liveSession{
		agent:       a,
		permissions: protocol.AllPermissions(),
		done:        make(chan struct{}),
	}
	s.channels.Control = dc
	t.Cleanup(func() {
		close(blockCh)
		close(s.done)
	})

	actionRaw, err := json.Marshal(protocol.ControlMessage{
		Type:   protocol.ControlSystemAction,
		Action: protocol.SystemActionShowAllWindows,
	})
	if err != nil {
		t.Fatal(err)
	}
	pingRaw, err := json.Marshal(protocol.ControlMessage{
		Type:    protocol.ControlPing,
		Message: "probe-1",
	})
	if err != nil {
		t.Fatal(err)
	}

	// handleControl must return immediately even when OS system action blocks.
	doneHandling := make(chan struct{})
	go func() {
		s.handleControl(actionRaw)
		s.handleControl(pingRaw)
		close(doneHandling)
	}()

	select {
	case <-doneHandling:
	case <-time.After(300 * time.Millisecond):
		t.Fatal("handleControl blocked while PerformSystemAction was in progress")
	}

	select {
	case got := <-spy.called:
		if got != protocol.SystemActionShowAllWindows {
			t.Fatalf("system action = %q, want %q", got, protocol.SystemActionShowAllWindows)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for async PerformSystemAction start")
	}

	select {
	case msg := <-msgs:
		if msg.Type != protocol.ControlPong || msg.Message != "probe-1" {
			t.Fatalf("control reply = %#v, want pong probe-1", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("control pong stalled behind blocked system action")
	}
}

func TestLiveSessionSendPermissionsAdvertisesSystemActions(t *testing.T) {
	dc, msgs := newConnectedControlPair(t)
	s := &liveSession{
		permissions: protocol.AllPermissions(),
		done:        make(chan struct{}),
	}
	s.channels.Control = dc
	s.sendPermissions()

	select {
	case msg := <-msgs:
		if msg.Type != protocol.ControlPermissions {
			t.Fatalf("msg.Type = %q, want %q", msg.Type, protocol.ControlPermissions)
		}
		if !reflect.DeepEqual(msg.SystemActions, protocol.SupportedSystemActions()) {
			t.Fatalf("msg.SystemActions = %#v, want %#v", msg.SystemActions, protocol.SupportedSystemActions())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for permissions control message")
	}
}
