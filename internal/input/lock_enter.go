package input

import (
	"strings"
	"sync"
	"time"
)

const lockScreenProbeTTL = 500 * time.Millisecond

type lockScreenProbeCache struct {
	mu           sync.Mutex
	hintKnown    bool
	hintLocked   bool
	lastProbeAt  time.Time
	lastProbeVal bool
}

func (c *lockScreenProbeCache) SetHint(locked bool) {
	c.mu.Lock()
	c.hintKnown = true
	c.hintLocked = locked
	c.mu.Unlock()
}

func (c *lockScreenProbeCache) ShouldTryManualUnlock(
	isLocalSystem bool,
	desktopIsWinlogon bool,
	now time.Time,
	probeLocked func() bool,
) bool {
	if !isLocalSystem {
		return false
	}
	return c.IsLocked(desktopIsWinlogon, now, probeLocked)
}

// IsLocked reports whether the host is currently on a Windows Winlogon secure
// desktop (lock screen or UAC prompt) or locked console session, preferring
// desktop attachment and pushed lock-state hints before falling back to a
// TTL-cached OS probe.
func (c *lockScreenProbeCache) IsLocked(
	desktopIsWinlogon bool,
	now time.Time,
	probeLocked func() bool,
) bool {
	if desktopIsWinlogon {
		return true
	}
	c.mu.Lock()
	if c.hintKnown {
		locked := c.hintLocked
		c.mu.Unlock()
		return locked
	}
	if !c.lastProbeAt.IsZero() && now.Sub(c.lastProbeAt) < lockScreenProbeTTL {
		locked := c.lastProbeVal
		c.mu.Unlock()
		return locked
	}
	c.mu.Unlock()

	if probeLocked == nil {
		return false
	}
	locked := probeLocked()
	c.mu.Lock()
	c.lastProbeAt = now
	c.lastProbeVal = locked
	c.mu.Unlock()
	return locked
}

func isEnterKeyEvent(event Event) bool {
	if event.effectiveKind() != "key" {
		return false
	}
	if event.Code == 0x28 || event.Code == 0x58 {
		return true
	}
	k := strings.ToLower(strings.TrimSpace(event.Key))
	return k == "enter" || k == "return"
}

func hasHeldModifier(heldCodes map[uint32]bool, heldKeys map[string]bool) bool {
	for code := uint32(0xE0); code <= 0xE7; code++ {
		if heldCodes[code] {
			return true
		}
	}
	for _, key := range []string{"ctrl", "control", "alt", "shift", "meta", "win", "super", "cmd", "command"} {
		if heldKeys[key] {
			return true
		}
	}
	return false
}

func isUnmodifiedEnterKeyDown(event Event, heldCodes map[uint32]bool, heldKeys map[string]bool) bool {
	return event.Action == "down" && isEnterKeyEvent(event) && !hasHeldModifier(heldCodes, heldKeys)
}

func resolveLockScreenEnterAction(
	event Event,
	unmodifiedDown bool,
	suppressUp *bool,
	prepareFn func() (switched bool, refreshedViaSAS bool),
) (suppressKey bool, forceDesktopRecheck bool) {
	if event.Action == "up" && isEnterKeyEvent(event) {
		if suppressUp != nil && *suppressUp {
			*suppressUp = false
			return true, false
		}
		return false, false
	}
	if !unmodifiedDown || prepareFn == nil {
		return false, false
	}
	switched, refreshedViaSAS := prepareFn()
	if !switched {
		return false, false
	}
	if refreshedViaSAS {
		if suppressUp != nil {
			*suppressUp = true
		}
		return true, true
	}
	return false, true
}
