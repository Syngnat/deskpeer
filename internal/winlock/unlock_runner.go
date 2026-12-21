package winlock

import (
	"errors"
	"strings"
	"time"
)

const (
	unlockVKReturn uint16 = 0x0D
	unlockVKEscape uint16 = 0x1B
	unlockVKSpace  uint16 = 0x20
)

var (
	errInputDesktopStale = errors.New("input desktop switched or access denied")
	errSessionUnlocked   = errors.New("session already unlocked")
)

type unlockTimings struct {
	desktopPollInterval time.Duration
	defaultToWinlogon   time.Duration
	fallbackSpaceWait   time.Duration
	winlogonFocusSettle time.Duration
	alreadyWinlogonWait time.Duration
	postSASWait         time.Duration
	postClearWait       time.Duration
	interRuneDelay      time.Duration
	autoSubmitTimeout   time.Duration
	autoSubmitPoll      time.Duration
	enterWaitAttempt0   time.Duration
	enterWaitAttempt1   time.Duration
	unlockPollInterval  time.Duration
	retryDismissDelay    time.Duration
	retryEscDelay        time.Duration
	staleRetryDelay      time.Duration
	postUnlockRestoreDelay time.Duration
}

func defaultUnlockTimings() unlockTimings {
	return unlockTimings{
		desktopPollInterval:    100 * time.Millisecond,
		defaultToWinlogon:      1500 * time.Millisecond,
		fallbackSpaceWait:      1000 * time.Millisecond,
		winlogonFocusSettle:    650 * time.Millisecond,
		alreadyWinlogonWait:    1200 * time.Millisecond,
		postSASWait:            1500 * time.Millisecond,
		postClearWait:          120 * time.Millisecond,
		interRuneDelay:         35 * time.Millisecond,
		autoSubmitTimeout:      1000 * time.Millisecond,
		autoSubmitPoll:         150 * time.Millisecond,
		enterWaitAttempt0:      2800 * time.Millisecond,
		enterWaitAttempt1:      3500 * time.Millisecond,
		unlockPollInterval:     200 * time.Millisecond,
		retryDismissDelay:      150 * time.Millisecond,
		retryEscDelay:          450 * time.Millisecond,
		staleRetryDelay:        60 * time.Millisecond,
		postUnlockRestoreDelay: 400 * time.Millisecond,
	}
}

type unlockOps interface {
	AttachActiveDesktop(force bool) (desktop string, switched bool, err error)
	IsSessionLocked() bool
	ActiveDesktopName() string
	WakeDisplay()
	SendSAS() (handled bool, err error)
	SendVK(vk uint16) error
	ClearInputBox() error
	IsCapsLockActive() bool
	SendCredentialRune(r rune, capsLockOn bool) error
	Sleep(d time.Duration)
	Now() time.Time
}

type logonProviderOps interface {
	QueryLogonProvider() unlockProviderState
	SetLogonProvider(userSID, providerGUID string) error
	RestoreLogonProvider(userSID, originalUserTile, originalLastLoggedOn string) error
}

func runUnlockFlow(secret string, cadRequired bool, ops unlockOps, timings unlockTimings, logf func(msg string, args ...any)) (retErr error) {
	if err := ValidateCredential(secret); err != nil {
		return err
	}
	logStep := func(msg string, args ...any) {
		if logf != nil {
			logf(msg, args...)
		}
	}

	desk, _, err := ops.AttachActiveDesktop(false)
	if err != nil {
		return err
	}
	if !strings.EqualFold(desk, "Winlogon") && !ops.IsSessionLocked() {
		logStep("unlock aborted: session not locked", "desktop", desk)
		return ErrNotLocked
	}
	logStep("attached to lock desktop", "desktop", desk, "cad_required", cadRequired)

	ensureLockDesktop := func(force bool, reason string) (string, bool, error) {
		if !ops.IsSessionLocked() {
			return "", false, errSessionUnlocked
		}
		nextDesk, switched, attachErr := ops.AttachActiveDesktop(force)
		if attachErr != nil {
			if !ops.IsSessionLocked() {
				return "", false, errSessionUnlocked
			}
			return "", false, attachErr
		}
		if switched {
			logStep("re-attached unlock desktop", "desktop", nextDesk, "reason", reason)
		}
		return nextDesk, switched, nil
	}

	callWithDesktopRetry := func(reason string, fn func() error) error {
		var lastErr error
		for try := 0; try < 3; try++ {
			if !ops.IsSessionLocked() {
				return errSessionUnlocked
			}
			lastErr = fn()
			if lastErr == nil {
				return nil
			}
			if !errors.Is(lastErr, errInputDesktopStale) {
				return lastErr
			}
			if !ops.IsSessionLocked() {
				return errSessionUnlocked
			}
			if _, _, attachErr := ensureLockDesktop(true, reason+"_access_denied"); attachErr != nil {
				return attachErr
			}
			ops.Sleep(timings.staleRetryDelay)
		}
		return lastErr
	}

	waitForUnlock := func(timeout, poll time.Duration) bool {
		if !ops.IsSessionLocked() {
			return true
		}
		if timeout <= 0 {
			return !ops.IsSessionLocked()
		}
		if poll <= 0 || poll > timeout {
			poll = timeout
		}
		deadline := ops.Now().Add(timeout)
		for ops.Now().Before(deadline) {
			ops.Sleep(poll)
			if !ops.IsSessionLocked() {
				return true
			}
		}
		return !ops.IsSessionLocked()
	}

	waitForWinlogonOrUnlock := func(timeout, poll time.Duration) (unlocked bool, sawWinlogon bool) {
		if !ops.IsSessionLocked() {
			return true, false
		}
		if strings.EqualFold(ops.ActiveDesktopName(), "Winlogon") {
			return false, true
		}
		if timeout <= 0 {
			return false, false
		}
		if poll <= 0 || poll > timeout {
			poll = timeout
		}
		deadline := ops.Now().Add(timeout)
		for ops.Now().Before(deadline) {
			ops.Sleep(poll)
			if !ops.IsSessionLocked() {
				return true, false
			}
			if strings.EqualFold(ops.ActiveDesktopName(), "Winlogon") {
				return false, true
			}
		}
		return !ops.IsSessionLocked(), strings.EqualFold(ops.ActiveDesktopName(), "Winlogon")
	}

	runes := []rune(secret)
	defer clear(runes)

	var (
		pOps           logonProviderOps
		provState      unlockProviderState
		wasBiometric   bool
		targets        []string
		activeProvider string
		switchedAny    bool
	)
	if candidate, ok := ops.(logonProviderOps); ok {
		pOps = candidate
		provState = pOps.QueryLogonProvider()
		wasBiometric = IsBiometricProviderGUID(provState.CurrentProvider)
		activeProvider = NormalizeProviderGUID(provState.CurrentProvider)
		targets = PlanUnlockProviderSequence(provState.CurrentProvider, secret, provState.HasPINProvider)
		defer func() {
			if switchedAny && provState.UserSID != "" && (wasBiometric || retErr != nil) {
				if retErr == nil && timings.postUnlockRestoreDelay > 0 {
					ops.Sleep(timings.postUnlockRestoreDelay)
				}
				if rErr := pOps.RestoreLogonProvider(provState.UserSID, provState.CurrentProvider, provState.LastLoggedOnProvider); rErr != nil {
					logStep("restore logon provider failed", "user_sid", provState.UserSID, "err", rErr)
				} else {
					logStep("restored logon provider", "user_sid", provState.UserSID, "provider", provState.CurrentProvider)
				}
			}
		}()
	}

	// Up to 2 attempts:
	// - Attempt 0: switches away from Windows Hello Face/Fingerprint if needed,
	//   wakes display, sends Session-0 SAS if DisableCAD==0 or provider changed on
	//   Winlogon (else VK_SPACE), detects and re-attaches when LockApp transitions
	//   Default -> Winlogon, clears any stale text, and enters the credential.
	// - Attempt 1: switches to fallback text provider (e.g. PIN -> Password),
	//   dismisses any error/OK prompt (Enter/Esc), triggers Session-0 SAS,
	//   re-attaches to the active lock desktop, and retries once.
	for attempt := 0; attempt < 2; attempt++ {
		if !ops.IsSessionLocked() {
			return nil
		}
		switchedThisAttempt := false
		if pOps != nil && provState.UserSID != "" && len(targets) > 0 {
			idx := attempt
			if idx >= len(targets) {
				idx = len(targets) - 1
			}
			desired := NormalizeProviderGUID(targets[idx])
			if desired != "" && !strings.EqualFold(desired, activeProvider) {
				if pErr := pOps.SetLogonProvider(provState.UserSID, desired); pErr != nil {
					logStep("switch logon provider failed", "attempt", attempt, "from", activeProvider, "to", desired, "err", pErr)
				} else {
					logStep("switched logon provider", "attempt", attempt, "from", activeProvider, "to", desired)
					switchedAny = true
					switchedThisAttempt = true
					activeProvider = desired
				}
			}
		}
		ops.WakeDisplay()
		curDesk, _, err := ensureLockDesktop(false, "post_wake")
		if errors.Is(err, errSessionUnlocked) {
			return nil
		}
		if err != nil {
			return err
		}

		if attempt > 0 {
			if err := callWithDesktopRetry("retry_dismiss_enter", func() error {
				return ops.SendVK(unlockVKReturn)
			}); errors.Is(err, errSessionUnlocked) {
				return nil
			}
			ops.Sleep(timings.retryDismissDelay)
			if err := callWithDesktopRetry("retry_dismiss_escape", func() error {
				return ops.SendVK(unlockVKEscape)
			}); errors.Is(err, errSessionUnlocked) {
				return nil
			}
			ops.Sleep(timings.retryEscDelay)
		}

		switchedOnWinlogon := switchedThisAttempt && strings.EqualFold(curDesk, "Winlogon")
		if shouldSendSASForUnlock(cadRequired, attempt, switchedOnWinlogon) {
			handled, sasErr := ops.SendSAS()
			logStep("unlock requested SAS via service", "attempt", attempt, "handled", handled, "err", sasErr)
			if !handled || sasErr != nil {
				if err := callWithDesktopRetry("sas_fallback_space", func() error {
					return ops.SendVK(unlockVKSpace)
				}); errors.Is(err, errSessionUnlocked) {
					return nil
				}
			}
			if waitForUnlock(timings.postSASWait, timings.desktopPollInterval) {
				return nil
			}
			curDesk, _, err = ensureLockDesktop(true, "post_sas")
			if errors.Is(err, errSessionUnlocked) {
				return nil
			}
			if err != nil {
				return err
			}
		} else {
			startedOnWinlogon := strings.EqualFold(curDesk, "Winlogon")
			if err := callWithDesktopRetry("dismiss_curtain_space", func() error {
				return ops.SendVK(unlockVKSpace)
			}); err != nil {
				if errors.Is(err, errSessionUnlocked) {
					return nil
				}
				return err
			}

			if !startedOnWinlogon {
				unlocked, sawWinlogon := waitForWinlogonOrUnlock(timings.defaultToWinlogon, timings.desktopPollInterval)
				if unlocked {
					return nil
				}
				if !sawWinlogon {
					logStep("lock desktop still not Winlogon after Space; retrying Space", "attempt", attempt, "desktop", ops.ActiveDesktopName())
					if err := callWithDesktopRetry("dismiss_curtain_space_retry", func() error {
						return ops.SendVK(unlockVKSpace)
					}); errors.Is(err, errSessionUnlocked) {
						return nil
					}
					unlocked, sawWinlogon = waitForWinlogonOrUnlock(timings.fallbackSpaceWait, timings.desktopPollInterval)
					if unlocked {
						return nil
					}
				}
				curDesk, _, err = ensureLockDesktop(true, "post_space_transition")
				if errors.Is(err, errSessionUnlocked) {
					return nil
				}
				if err != nil {
					return err
				}
				logStep("lock curtain transition settled", "attempt", attempt, "desktop", curDesk, "saw_winlogon", sawWinlogon)
				if waitForUnlock(timings.winlogonFocusSettle, timings.desktopPollInterval) {
					return nil
				}
			} else {
				if waitForUnlock(timings.alreadyWinlogonWait, timings.desktopPollInterval) {
					return nil
				}
				curDesk, _, err = ensureLockDesktop(true, "post_space_winlogon")
				if errors.Is(err, errSessionUnlocked) {
					return nil
				}
				if err != nil {
					return err
				}
			}
		}

		if !ops.IsSessionLocked() {
			return nil
		}

		if err := callWithDesktopRetry("clear_input_box", ops.ClearInputBox); err != nil {
			if errors.Is(err, errSessionUnlocked) {
				return nil
			}
			if attempt == 0 && errors.Is(err, errInputDesktopStale) {
				logStep("clear input box blocked by desktop transition; retrying attempt", "attempt", attempt, "err", err)
				continue
			}
			return err
		}
		ops.Sleep(timings.postClearWait)

		curDesk, _, err = ensureLockDesktop(false, "pre_type")
		if errors.Is(err, errSessionUnlocked) {
			return nil
		}
		if err != nil {
			return err
		}

		capsOn := ops.IsCapsLockActive()
		logStep("typing unlock credential", "attempt", attempt, "caps_lock", capsOn, "desktop", curDesk)
		restartAttempt := false
		for i, r := range runes {
			if !ops.IsSessionLocked() {
				return nil
			}
			var typeErr error
			if i == 0 {
				typeErr = callWithDesktopRetry("type_first_rune", func() error {
					return ops.SendCredentialRune(r, capsOn)
				})
			} else {
				typeErr = ops.SendCredentialRune(r, capsOn)
			}
			if typeErr != nil {
				if errors.Is(typeErr, errSessionUnlocked) || !ops.IsSessionLocked() {
					return nil
				}
				if errors.Is(typeErr, errInputDesktopStale) && attempt == 0 {
					logStep("input desktop switched mid-credential; retrying attempt", "attempt", attempt, "rune_index", i)
					restartAttempt = true
					break
				}
				return typeErr
			}
			ops.Sleep(timings.interRuneDelay)
		}
		if restartAttempt {
			continue
		}

		// Windows Hello numeric PINs auto-submit on the last digit. Poll briefly
		// and check whether the session already unlocked before pressing Enter so
		// we avoid firing a stray Return key into the newly unlocked desktop.
		if waitForUnlock(timings.autoSubmitTimeout, timings.autoSubmitPoll) {
			logStep("unlock succeeded via auto-submit", "attempt", attempt)
			return nil
		}

		if err := callWithDesktopRetry("submit_enter", func() error {
			return ops.SendVK(unlockVKReturn)
		}); err != nil {
			if errors.Is(err, errSessionUnlocked) || !ops.IsSessionLocked() {
				logStep("unlock succeeded via auto-submit", "attempt", attempt)
				return nil
			}
			return err
		}

		waitWindow := timings.enterWaitAttempt1
		if attempt == 0 {
			waitWindow = timings.enterWaitAttempt0
		}
		if waitForUnlock(waitWindow, timings.unlockPollInterval) {
			logStep("unlock succeeded after Enter", "attempt", attempt)
			return nil
		}
		logStep("session still locked after attempt", "attempt", attempt, "desktop", ops.ActiveDesktopName())
	}
	return errors.New("Windows session remained locked after entering credential")
}
