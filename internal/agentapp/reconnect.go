package agentapp

import (
	"context"
	"time"

	"github.com/coder/websocket"
)

const (
	stableSignalDuration   = 30 * time.Second
	conflictInitialBackoff = 10 * time.Second
	maxSignalBackoff       = 30 * time.Second
	maxConflictBackoff     = 60 * time.Second

	signalPingInterval    = 20 * time.Second
	signalPingTimeout     = 10 * time.Second
	signalPingRetryDelay  = 5 * time.Second
	signalPingMaxFailures = 2
)

func nextSignalBackoff(current, connectedFor time.Duration, err error) (next time.Duration, policyConflict bool) {
	if websocket.CloseStatus(err) == websocket.StatusPolicyViolation {
		if current < conflictInitialBackoff {
			return conflictInitialBackoff, true
		}
		doubled := current * 2
		if doubled > maxConflictBackoff {
			return maxConflictBackoff, true
		}
		return doubled, true
	}
	if connectedFor >= stableSignalDuration {
		return time.Second, false
	}
	if current < time.Second {
		return time.Second, false
	}
	doubled := current * 2
	if doubled > maxSignalBackoff {
		return maxSignalBackoff, false
	}
	return doubled, false
}

func runSignalKeepalive(
	ctx context.Context,
	interval, timeout, retryDelay time.Duration,
	maxFailures int,
	pingFn func(context.Context) error,
	onFailure func(consecutive int, err error),
	onDead func(err error),
) {
	if maxFailures <= 0 {
		maxFailures = 1
	}
	if retryDelay <= 0 {
		retryDelay = interval
	}
	consecutive := 0
	for {
		wait := interval
		if consecutive > 0 {
			wait = retryDelay
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		pingCtx, cancel := context.WithTimeout(ctx, timeout)
		err := pingFn(pingCtx)
		cancel()
		if err == nil {
			consecutive = 0
			continue
		}
		if ctx.Err() != nil {
			return
		}
		consecutive++
		if onFailure != nil {
			onFailure(consecutive, err)
		}
		if consecutive >= maxFailures {
			if onDead != nil {
				onDead(err)
			}
			return
		}
	}
}
