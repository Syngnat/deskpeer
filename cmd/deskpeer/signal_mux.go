package main

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/buildinfo"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/protocol"
)

type signalSessionListener struct {
	inbox  chan protocol.Envelope
	dropCh chan struct{}
}

// accountSignalMux maintains a single persistent signaling WebSocket per
// signed-in local device identity. All concurrent signed-in remote control
// tabs and account presence/preferences sync share this one connection so the
// server hub never evicts an existing session with "device connected elsewhere".
type accountSignalMux struct {
	app *app

	mu        sync.Mutex
	deviceID  string
	cancel    context.CancelFunc
	done      chan struct{}
	gen       uint64
	conn      *client.SignalConn
	readyCh   chan struct{}
	wakeCh    chan struct{}
	listeners map[string]*signalSessionListener
}

func newAccountSignalMux(a *app) *accountSignalMux {
	return &accountSignalMux{
		app:       a,
		readyCh:   make(chan struct{}),
		wakeCh:    make(chan struct{}, 1),
		listeners: make(map[string]*signalSessionListener),
	}
}

func (a *app) ensureSignalMux() *accountSignalMux {
	a.accountSyncMu.Lock()
	defer a.accountSyncMu.Unlock()
	if a.signalMux == nil {
		a.signalMux = newAccountSignalMux(a)
	}
	return a.signalMux
}

func (m *accountSignalMux) Start(deviceID string) {
	if m == nil || deviceID == "" || m.app == nil || m.app.quitting.Load() {
		return
	}
	m.mu.Lock()
	if m.cancel != nil && m.deviceID == deviceID {
		m.mu.Unlock()
		return
	}
	prevCancel := m.cancel
	prevConn := m.conn
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	m.gen++
	gen := m.gen
	m.deviceID = deviceID
	m.cancel = cancel
	m.done = done
	m.conn = nil
	m.readyCh = make(chan struct{})
	m.mu.Unlock()

	if prevCancel != nil {
		prevCancel()
	}
	if prevConn != nil {
		_ = prevConn.Close()
	}
	go m.runLoop(ctx, gen, deviceID, done)
}

func (m *accountSignalMux) StopAsync() chan struct{} {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	cancel := m.cancel
	done := m.done
	conn := m.conn
	m.cancel = nil
	m.conn = nil
	m.deviceID = ""
	m.gen++
	if isClosedChan(m.readyCh) {
		m.readyCh = make(chan struct{})
	}
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if conn != nil {
		_ = conn.Close()
	}
	return done
}

func (m *accountSignalMux) StopAndWait(timeout time.Duration) {
	done := m.StopAsync()
	if done == nil || timeout <= 0 {
		return
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	}
}

func (m *accountSignalMux) EnsureConnected(ctx context.Context, deviceID string) error {
	if m == nil || deviceID == "" {
		return errors.New("signal multiplexer is not available")
	}
	m.Start(deviceID)
	m.wakeReconnect()
	for {
		m.mu.Lock()
		connected := m.conn != nil && m.deviceID == deviceID
		running := m.cancel != nil
		curDevice := m.deviceID
		ready := m.readyCh
		done := m.done
		m.mu.Unlock()
		if connected {
			return nil
		}
		if !running || (curDevice != "" && curDevice != deviceID) {
			return errors.New("signal connection was superseded or stopped")
		}
		if isClosedChan(ready) {
			// Avoid spinning if readyCh closed for another generation before replacement.
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(25 * time.Millisecond):
			}
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ready:
		case <-done:
			return errors.New("signal loop stopped before connecting")
		}
	}
}

func (m *accountSignalMux) wakeReconnect() {
	if m == nil {
		return
	}
	select {
	case m.wakeCh <- struct{}{}:
	default:
	}
}

func (m *accountSignalMux) Register(sessionID string) (<-chan protocol.Envelope, <-chan struct{}) {
	if m == nil || sessionID == "" {
		return nil, nil
	}
	listener := &signalSessionListener{
		inbox:  make(chan protocol.Envelope, 128),
		dropCh: make(chan struct{}, 1),
	}
	m.mu.Lock()
	if m.listeners == nil {
		m.listeners = make(map[string]*signalSessionListener)
	}
	m.listeners[sessionID] = listener
	m.mu.Unlock()
	return listener.inbox, listener.dropCh
}

func (m *accountSignalMux) Unregister(sessionID string) {
	if m == nil || sessionID == "" {
		return
	}
	m.mu.Lock()
	delete(m.listeners, sessionID)
	m.mu.Unlock()
}

func (m *accountSignalMux) Send(ctx context.Context, env protocol.Envelope) error {
	if m == nil {
		return errors.New("signal connection is not ready")
	}
	m.mu.Lock()
	conn := m.conn
	m.mu.Unlock()
	if conn == nil {
		return errors.New("signal connection is not ready")
	}
	return conn.Send(ctx, env)
}

func (m *accountSignalMux) dispatchEnvelope(env protocol.Envelope) {
	switch env.Type {
	case protocol.TypePreferencesUpdate, protocol.TypePresenceUpdate:
		if m.app != nil {
			m.app.handleAccountSyncEnvelope(env)
		}
		return
	}
	m.mu.Lock()
	if env.SessionID != "" {
		if l := m.listeners[env.SessionID]; l != nil {
			select {
			case l.inbox <- env:
			default:
			}
		}
		m.mu.Unlock()
		return
	}
	if env.Type == protocol.TypeError {
		for _, l := range m.listeners {
			select {
			case l.inbox <- env:
			default:
			}
		}
	}
	m.mu.Unlock()
}

func (m *accountSignalMux) notifyDrop() {
	m.mu.Lock()
	for _, l := range m.listeners {
		select {
		case l.dropCh <- struct{}{}:
		default:
		}
	}
	m.mu.Unlock()
}

func (m *accountSignalMux) setActiveConn(gen uint64, ws *client.SignalConn) {
	m.mu.Lock()
	if m.gen != gen {
		m.mu.Unlock()
		return
	}
	m.conn = ws
	if m.readyCh != nil && !isClosedChan(m.readyCh) {
		close(m.readyCh)
	}
	m.mu.Unlock()
}

func (m *accountSignalMux) clearActiveConn(gen uint64, ws *client.SignalConn) {
	m.mu.Lock()
	if m.gen == gen && m.conn == ws {
		m.conn = nil
		if isClosedChan(m.readyCh) {
			m.readyCh = make(chan struct{})
		}
	}
	m.mu.Unlock()
}

func isClosedChan(ch chan struct{}) bool {
	if ch == nil {
		return false
	}
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func (m *accountSignalMux) runLoop(ctx context.Context, gen uint64, deviceID string, done chan struct{}) {
	defer func() {
		m.mu.Lock()
		if m.gen == gen {
			m.cancel = nil
			m.conn = nil
			if m.done == done {
				m.done = nil
			}
			if isClosedChan(m.readyCh) {
				m.readyCh = make(chan struct{})
			}
		}
		m.mu.Unlock()
		close(done)
	}()

	backoff := 2 * time.Second
	for ctx.Err() == nil && !m.app.quitting.Load() {
		c := m.app.apiClient()
		if c == nil || c.AccessToken() == "" {
			return
		}
		if !c.AccessValid(time.Now(), sessionAccessMargin) {
			_ = m.app.refreshAccessToken(ctx)
		}
		ws, err := c.DialSignal(ctx)
		if err != nil {
			if !m.waitBackoff(ctx, backoff) {
				return
			}
			if backoff < 30*time.Second {
				backoff *= 2
			}
			continue
		}
		caps := []string{"screen", "input", "clipboard", "files", "audio-system", "audio-mic", "preferences-sync", "presence"}
		hello, err := protocol.NewEnvelope(protocol.TypeClientHello, "", deviceID, "", protocol.ClientHelloPayload{
			Platform:     runtime.GOOS,
			DeviceName:   localHostName() + " (controller)",
			AppVersion:   buildinfo.NormalizeVersion(appVersion()),
			Capabilities: caps,
		})
		if err != nil || ws.Send(ctx, hello) != nil {
			_ = ws.Close()
			if !m.waitBackoff(ctx, backoff) {
				return
			}
			if backoff < 30*time.Second {
				backoff *= 2
			}
			continue
		}
		m.setActiveConn(gen, ws)

		connStart := time.Now()
		connCtx, connCancel := context.WithCancel(ctx)
		doneKeepalive := make(chan struct{})
		go func() {
			defer close(doneKeepalive)
			consecutive := 0
			for {
				wait := 25 * time.Second
				if consecutive > 0 {
					wait = 5 * time.Second
				}
				timer := time.NewTimer(wait)
				select {
				case <-connCtx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
				pingCtx, pingCancel := context.WithTimeout(connCtx, 10*time.Second)
				pingErr := ws.Ping(pingCtx)
				pingCancel()
				if pingErr == nil {
					consecutive = 0
					continue
				}
				if connCtx.Err() != nil {
					return
				}
				consecutive++
				if consecutive >= 2 {
					_ = ws.Close()
					return
				}
			}
		}()

		doneClose := make(chan struct{})
		go func() {
			<-connCtx.Done()
			_ = ws.Close()
			close(doneClose)
		}()

		gotFrame := false
		for ctx.Err() == nil {
			env, recvErr := ws.Receive(connCtx)
			if recvErr != nil {
				break
			}
			if !gotFrame {
				gotFrame = true
				backoff = 2 * time.Second
			}
			m.dispatchEnvelope(env)
		}

		connCancel()
		_ = ws.Close()
		<-doneClose
		<-doneKeepalive
		m.clearActiveConn(gen, ws)
		m.mu.Lock()
		stillCurrent := m.gen == gen
		m.mu.Unlock()
		if stillCurrent {
			m.notifyDrop()
		}

		if time.Since(connStart) >= 10*time.Second {
			backoff = 2 * time.Second
		} else if backoff < 30*time.Second {
			backoff *= 2
		}
		if !m.waitBackoff(ctx, backoff) {
			return
		}
	}
}

func (m *accountSignalMux) waitBackoff(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-m.wakeCh:
		return ctx.Err() == nil
	case <-timer.C:
		return ctx.Err() == nil
	}
}
