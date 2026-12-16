package agentapp

import (
	"context"
	"time"

	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

const cursorShapePollInterval = 16 * time.Millisecond

func (s *liveSession) effectiveHideRemoteCursor(settings protocol.VideoSettings) bool {
	if s == nil {
		return false
	}
	if settings.ForceHideRemoteCursor {
		return true
	}
	return settings.HideRemoteCursor && input.CurrentCursorShapeSupported()
}

func (s *liveSession) runCursorShapeSync(ctx context.Context) {
	if s == nil || !input.CurrentCursorShapeSupported() {
		return
	}
	runCursorShapeSyncWith(ctx, cursorShapePollInterval, input.CurrentCursorShape, func(shape string) {
		control := s.controlChannel()
		if control == nil {
			return
		}
		_ = session.SendControl(control, protocol.ControlMessage{
			Type:   protocol.ControlCursor,
			Cursor: shape,
		})
	})
}

func runCursorShapeSyncWith(ctx context.Context, interval time.Duration, pollFn func() (string, bool), sendFn func(string)) {
	if ctx == nil || pollFn == nil || sendFn == nil {
		return
	}
	if interval <= 0 {
		interval = cursorShapePollInterval
	}
	var lastSent string
	sendIfChanged := func() {
		shape, ok := pollFn()
		if !ok || shape == "" || shape == lastSent {
			return
		}
		lastSent = shape
		sendFn(shape)
	}
	sendIfChanged()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			sendIfChanged()
		}
	}
}
