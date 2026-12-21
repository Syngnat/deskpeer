package winlock

import (
	"strings"
	"sync"
)

const (
	// ProviderGUIDFace is the Windows Hello Face Recognition credential provider GUID.
	ProviderGUIDFace = "{8AF662BF-65A0-4D0A-A540-A338A999D36F}"
	// ProviderGUIDFingerprint is the Windows Hello Fingerprint credential provider GUID.
	ProviderGUIDFingerprint = "{BEC09223-B018-416D-A0AC-523971B639F5}"
	// ProviderGUIDPIN is the Windows Hello PIN (NGC) credential provider GUID.
	ProviderGUIDPIN = "{D6886603-9D2F-4EB2-B667-1971041FA96B}"
	// ProviderGUIDPassword is the standard Windows Password credential provider GUID.
	ProviderGUIDPassword = "{60B78E88-EAD8-445C-9CFD-0B87F74EA6CD}"
)

type unlockProviderState struct {
	UserSID              string
	CurrentProvider      string
	LastLoggedOnProvider string
	HasPINProvider       bool
}

// NormalizeProviderGUID trims whitespace and upper-cases a credential provider GUID.
func NormalizeProviderGUID(guid string) string {
	return strings.ToUpper(strings.TrimSpace(guid))
}

// IsBiometricProviderGUID reports whether guid identifies Windows Hello Face or Fingerprint.
func IsBiometricProviderGUID(guid string) bool {
	switch NormalizeProviderGUID(guid) {
	case ProviderGUIDFace, ProviderGUIDFingerprint:
		return true
	default:
		return false
	}
}

// IsTextInputProviderGUID reports whether guid identifies a text-entry tile (PIN or Password).
func IsTextInputProviderGUID(guid string) bool {
	switch NormalizeProviderGUID(guid) {
	case ProviderGUIDPIN, ProviderGUIDPassword:
		return true
	default:
		return false
	}
}

// IsLikelyNumericPIN reports whether secret consists of 4–12 ASCII digits.
func IsLikelyNumericPIN(secret string) bool {
	if len(secret) < 4 || len(secret) > 12 {
		return false
	}
	for i := 0; i < len(secret); i++ {
		if secret[i] < '0' || secret[i] > '9' {
			return false
		}
	}
	return true
}

// PlanUnlockProviderSequence returns the ordered text-entry credential provider GUIDs
// to try during remote unlock.
func PlanUnlockProviderSequence(currentProvider, secret string, hasPINProvider bool) []string {
	_ = currentProvider
	if hasPINProvider && IsLikelyNumericPIN(secret) {
		return []string{ProviderGUIDPIN, ProviderGUIDPassword}
	}
	if hasPINProvider {
		return []string{ProviderGUIDPassword, ProviderGUIDPIN}
	}
	return []string{ProviderGUIDPassword}
}

// ChooseRevealTextProviderGUID decides whether manual "Show password box" should
// temporarily switch away from a biometric tile (Face / Fingerprint) to PIN or Password.
func ChooseRevealTextProviderGUID(currentProvider string, hasPINProvider bool) (target string, needSwitch bool) {
	if !IsBiometricProviderGUID(currentProvider) {
		return "", false
	}
	if hasPINProvider {
		return ProviderGUIDPIN, true
	}
	return ProviderGUIDPassword, true
}

type manualRevealRestoreState struct {
	userSID              string
	originalUserTile     string
	originalLastLoggedOn string
	sasRetryNeeded       bool
}

type manualRevealCoordinator struct {
	mu      sync.Mutex
	pending *manualRevealRestoreState
}

func (c *manualRevealCoordinator) prepare(
	queryFn func() unlockProviderState,
	setFn func(userSID, providerGUID string) error,
	activeDesktopFn func() (string, error),
	sendSASFn func() (bool, error),
	onStartWatcher func(),
) (switched bool, refreshedViaSAS bool) {
	c.mu.Lock()
	if c.pending != nil {
		retrySAS := c.pending.sasRetryNeeded
		c.mu.Unlock()
		if !retrySAS {
			return false, false
		}
		desk, err := activeDesktopFn()
		if err != nil || !strings.EqualFold(desk, "Winlogon") {
			return false, false
		}
		handled, sasErr := sendSASFn()
		refreshed := handled && sasErr == nil
		if refreshed {
			c.mu.Lock()
			if c.pending != nil {
				c.pending.sasRetryNeeded = false
			}
			c.mu.Unlock()
		}
		return true, refreshed
	}

	st := queryFn()
	target, needSwitch := ChooseRevealTextProviderGUID(st.CurrentProvider, st.HasPINProvider)
	if !needSwitch || st.UserSID == "" {
		c.mu.Unlock()
		return false, false
	}
	if err := setFn(st.UserSID, target); err != nil {
		c.mu.Unlock()
		return false, false
	}
	c.pending = &manualRevealRestoreState{
		userSID:              st.UserSID,
		originalUserTile:     st.CurrentProvider,
		originalLastLoggedOn: st.LastLoggedOnProvider,
	}
	c.mu.Unlock()

	if onStartWatcher != nil {
		onStartWatcher()
	}

	desk, err := activeDesktopFn()
	if err == nil && strings.EqualFold(desk, "Winlogon") {
		handled, sasErr := sendSASFn()
		refreshed := handled && sasErr == nil
		c.mu.Lock()
		if c.pending != nil {
			c.pending.sasRetryNeeded = !refreshed
		}
		c.mu.Unlock()
		return true, refreshed
	}
	return true, false
}

func (c *manualRevealCoordinator) takePending() *manualRevealRestoreState {
	c.mu.Lock()
	pending := c.pending
	c.pending = nil
	c.mu.Unlock()
	return pending
}
