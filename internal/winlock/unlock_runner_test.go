package winlock

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

type fakeUnlockEnv struct {
	now              time.Time
	locked           bool
	activeDesktop    string
	attachedDesktop  string
	attachCalls      int
	forceAttachCalls int
	wakeCalls        int
	sasCalls         int
	spaceCalls       int
	enterCalls       int
	clearCalls       int
	capsLock         bool

	// Desktop transition triggers:
	switchToWinlogonOnSpaceCall int // 1-based spaceCalls index that switches Default -> Winlogon
	switchToWinlogonOnSAS       bool
	switchToWinlogonOnClear     bool

	// Unlock rules:
	expectedSecret string
	autoSubmitPIN  bool // unlocks automatically once buffer matches expectedSecret (without Enter)
	unlockOnEnter  bool // unlocks when Enter is sent with buffer == expectedSecret
	failAttempt0   bool // keeps locked on first full submission so retry path runs
	attemptsSeen   int

	// Runtime state:
	buffer             strings.Builder
	typedOnUnlocked    strings.Builder
	enterSentUnlocked  bool
	accessDeniedErrors int
	logs               []string
}

func newFakeUnlockEnv() *fakeUnlockEnv {
	return &fakeUnlockEnv{
		now:           time.Unix(1796520000, 0),
		locked:        true,
		activeDesktop: "Default",
	}
}

func (f *fakeUnlockEnv) checkSendDesktop() error {
	if !strings.EqualFold(f.attachedDesktop, f.activeDesktop) {
		f.accessDeniedErrors++
		return fmt.Errorf("SendInput keydown: %w", errInputDesktopStale)
	}
	return nil
}

func (f *fakeUnlockEnv) AttachActiveDesktop(force bool) (string, bool, error) {
	f.attachCalls++
	if force {
		f.forceAttachCalls++
	}
	prev := f.attachedDesktop
	f.attachedDesktop = f.activeDesktop
	switched := prev != "" && !strings.EqualFold(prev, f.attachedDesktop)
	return f.attachedDesktop, switched, nil
}

func (f *fakeUnlockEnv) IsSessionLocked() bool {
	return f.locked
}

func (f *fakeUnlockEnv) ActiveDesktopName() string {
	return f.activeDesktop
}

func (f *fakeUnlockEnv) WakeDisplay() {
	f.wakeCalls++
}

func (f *fakeUnlockEnv) SendSAS() (bool, error) {
	f.sasCalls++
	if f.switchToWinlogonOnSAS {
		f.activeDesktop = "Winlogon"
	}
	return true, nil
}

func (f *fakeUnlockEnv) SendVK(vk uint16) error {
	if err := f.checkSendDesktop(); err != nil {
		return err
	}
	if !f.locked && vk == unlockVKReturn {
		f.enterSentUnlocked = true
		return nil
	}
	switch vk {
	case unlockVKSpace:
		f.spaceCalls++
		if f.switchToWinlogonOnSpaceCall > 0 && f.spaceCalls == f.switchToWinlogonOnSpaceCall {
			f.activeDesktop = "Winlogon"
		}
	case unlockVKReturn:
		f.enterCalls++
		if f.unlockOnEnter && strings.EqualFold(f.activeDesktop, "Winlogon") && f.buffer.String() == f.expectedSecret {
			f.attemptsSeen++
			if !f.failAttempt0 || f.attemptsSeen > 1 {
				f.locked = false
				f.activeDesktop = "Default"
			} else {
				// Real Windows LogonUI clears the box and shows an error/OK prompt
				// after a failed attempt, so the retry dismiss Enter only clears the dialog.
				f.buffer.Reset()
			}
		}
	}
	return nil
}

func (f *fakeUnlockEnv) ClearInputBox() error {
	if f.switchToWinlogonOnClear && !strings.EqualFold(f.activeDesktop, "Winlogon") {
		f.activeDesktop = "Winlogon"
	}
	if err := f.checkSendDesktop(); err != nil {
		return err
	}
	f.clearCalls++
	f.buffer.Reset()
	return nil
}

func (f *fakeUnlockEnv) IsCapsLockActive() bool {
	return f.capsLock
}

func (f *fakeUnlockEnv) SendCredentialRune(r rune, _ bool) error {
	if err := f.checkSendDesktop(); err != nil {
		return err
	}
	if !f.locked {
		f.typedOnUnlocked.WriteRune(r)
		return nil
	}
	f.buffer.WriteRune(r)
	if f.autoSubmitPIN && strings.EqualFold(f.activeDesktop, "Winlogon") && f.buffer.String() == f.expectedSecret {
		f.attemptsSeen++
		if !f.failAttempt0 || f.attemptsSeen > 1 {
			f.locked = false
			f.activeDesktop = "Default"
		}
	}
	return nil
}

func (f *fakeUnlockEnv) Sleep(d time.Duration) {
	if d <= 0 {
		d = time.Millisecond
	}
	f.now = f.now.Add(d)
}

func (f *fakeUnlockEnv) Now() time.Time {
	return f.now
}

func (f *fakeUnlockEnv) logf(msg string, args ...any) {
	f.logs = append(f.logs, fmt.Sprintf("%s %v", msg, args))
}

func fastTestUnlockTimings() unlockTimings {
	return unlockTimings{
		desktopPollInterval: 10 * time.Millisecond,
		defaultToWinlogon:   50 * time.Millisecond,
		fallbackSpaceWait:   50 * time.Millisecond,
		winlogonFocusSettle: 20 * time.Millisecond,
		alreadyWinlogonWait: 20 * time.Millisecond,
		postSASWait:         20 * time.Millisecond,
		postClearWait:       10 * time.Millisecond,
		interRuneDelay:      5 * time.Millisecond,
		autoSubmitTimeout:   30 * time.Millisecond,
		autoSubmitPoll:      10 * time.Millisecond,
		enterWaitAttempt0:   40 * time.Millisecond,
		enterWaitAttempt1:   40 * time.Millisecond,
		unlockPollInterval:  10 * time.Millisecond,
		retryDismissDelay:   10 * time.Millisecond,
		retryEscDelay:       10 * time.Millisecond,
		staleRetryDelay:     5 * time.Millisecond,
	}
}

func TestUnlockFlowReattachesWhenSpaceSwitchesDefaultToWinlogon(t *testing.T) {
	// Reproduces DESKTOP-P68O8P6 real log (2026-12-06 09:49:12):
	// Session is locked while initial input desktop is "Default"; pressing Space
	// dismisses LockApp and switches active desktop to "Winlogon".
	env := newFakeUnlockEnv()
	env.activeDesktop = "Default"
	env.switchToWinlogonOnSpaceCall = 1
	env.expectedSecret = "123456"
	env.autoSubmitPIN = true

	if err := runUnlockFlow("123456", false, env, fastTestUnlockTimings(), env.logf); err != nil {
		t.Fatalf("runUnlockFlow failed after Default->Winlogon transition: %v (logs=%v)", err, env.logs)
	}
	if env.locked {
		t.Fatal("expected session to be unlocked")
	}
	if env.attachCalls < 2 {
		t.Fatalf("expected re-attach to Winlogon desktop, attachCalls=%d", env.attachCalls)
	}
	if env.enterCalls != 0 {
		t.Fatalf("PIN auto-submit unlocked session; expected no stray Enter, enterCalls=%d", env.enterCalls)
	}
	if env.typedOnUnlocked.Len() > 0 || env.enterSentUnlocked {
		t.Fatalf("leaked input onto unlocked Default desktop: typed=%q enter=%v", env.typedOnUnlocked.String(), env.enterSentUnlocked)
	}
}

func TestUnlockFlowReattachesAfterSendSASOnDisableCAD0(t *testing.T) {
	env := newFakeUnlockEnv()
	env.activeDesktop = "Default"
	env.switchToWinlogonOnSAS = true
	env.expectedSecret = "Pass!23"
	env.unlockOnEnter = true

	if err := runUnlockFlow("Pass!23", true, env, fastTestUnlockTimings(), env.logf); err != nil {
		t.Fatalf("runUnlockFlow with DisableCAD=0 failed: %v", err)
	}
	if env.locked {
		t.Fatal("expected session unlocked after SendSAS + password + Enter")
	}
	if env.sasCalls != 1 {
		t.Fatalf("sasCalls = %d, want 1", env.sasCalls)
	}
	if env.enterCalls != 1 {
		t.Fatalf("enterCalls = %d, want 1", env.enterCalls)
	}
}

func TestUnlockFlowRetriesSecondSpaceWhenDisplayWakeSwallowsFirstSpace(t *testing.T) {
	env := newFakeUnlockEnv()
	env.activeDesktop = "Default"
	env.switchToWinlogonOnSpaceCall = 2
	env.expectedSecret = "654321"
	env.autoSubmitPIN = true

	if err := runUnlockFlow("654321", false, env, fastTestUnlockTimings(), env.logf); err != nil {
		t.Fatalf("runUnlockFlow failed when first Space only woke monitor: %v", err)
	}
	if env.locked {
		t.Fatal("expected session unlocked after second Space transitioned to Winlogon")
	}
	if env.spaceCalls < 2 {
		t.Fatalf("expected fallback second Space when desktop remained Default, spaceCalls=%d", env.spaceCalls)
	}
}

func TestUnlockFlowReattachesOnUnexpectedAccessDeniedDuringClearInputBox(t *testing.T) {
	env := newFakeUnlockEnv()
	env.activeDesktop = "Default"
	// Neither Space switches immediately; desktop switches right as ClearInputBox runs.
	env.switchToWinlogonOnClear = true
	env.expectedSecret = "998877"
	env.unlockOnEnter = true

	if err := runUnlockFlow("998877", false, env, fastTestUnlockTimings(), env.logf); err != nil {
		t.Fatalf("runUnlockFlow failed when desktop switched during ClearInputBox: %v", err)
	}
	if env.locked {
		t.Fatal("expected unlock after re-attaching on ClearInputBox Access Denied")
	}
	if env.accessDeniedErrors == 0 {
		t.Fatal("test setup expected at least one transient Access Denied to verify recovery")
	}
}

func TestUnlockFlowNeverLeaksEnterOntoUnlockedDesktopOnRace(t *testing.T) {
	env := newFakeUnlockEnv()
	env.activeDesktop = "Winlogon"
	env.expectedSecret = "123456"
	env.autoSubmitPIN = false // simulate delayed PIN unlock right as Enter is sent

	orig := env
	racyOps := &raceUnlockOnEnterOps{fakeUnlockEnv: orig}

	if err := runUnlockFlow("123456", false, racyOps, fastTestUnlockTimings(), env.logf); err != nil {
		t.Fatalf("runUnlockFlow should treat unlock-race Access Denied on Enter as success, got: %v", err)
	}
	if env.enterSentUnlocked {
		t.Fatal("must never re-attach to unlocked Default desktop and send Enter")
	}
}

type raceUnlockOnEnterOps struct {
	*fakeUnlockEnv
}

func (r *raceUnlockOnEnterOps) SendVK(vk uint16) error {
	if vk == unlockVKReturn && r.locked {
		// PIN finished validating and Windows just switched back to unlocked Default
		// right as Enter was being injected on the Winlogon handle.
		r.locked = false
		r.activeDesktop = "Default"
		return fmt.Errorf("SendInput keydown: %w", errInputDesktopStale)
	}
	return r.fakeUnlockEnv.SendVK(vk)
}

func TestUnlockFlowRetriesAttempt1WithSASWhenAttempt0StaysLocked(t *testing.T) {
	env := newFakeUnlockEnv()
	env.activeDesktop = "Winlogon"
	env.expectedSecret = "Secret1!"
	env.unlockOnEnter = true
	env.failAttempt0 = true

	if err := runUnlockFlow("Secret1!", false, env, fastTestUnlockTimings(), env.logf); err != nil {
		t.Fatalf("expected attempt 1 fallback with SAS to unlock, got: %v", err)
	}
	if env.locked {
		t.Fatal("expected session unlocked on attempt 1")
	}
	if env.sasCalls != 1 {
		t.Fatalf("expected 1 SAS call on attempt 1, got %d", env.sasCalls)
	}
}

func TestUnlockFlowReturnsErrNotLockedWhenUnlockedOnDefault(t *testing.T) {
	env := newFakeUnlockEnv()
	env.locked = false
	env.activeDesktop = "Default"

	err := runUnlockFlow("123456", false, env, fastTestUnlockTimings(), env.logf)
	if !errors.Is(err, ErrNotLocked) {
		t.Fatalf("err = %v, want ErrNotLocked", err)
	}
}

type midCredentialSwitchOps struct {
	*fakeUnlockEnv
	switchedOnce bool
	runeCount    int
}

func (m *midCredentialSwitchOps) SendCredentialRune(r rune, caps bool) error {
	m.runeCount++
	if !m.switchedOnce && m.runeCount == 3 {
		m.switchedOnce = true
		m.attachedDesktop = "Default"
		return fmt.Errorf("SendInput keydown: %w", errInputDesktopStale)
	}
	return m.fakeUnlockEnv.SendCredentialRune(r, caps)
}

func TestUnlockFlowRetriesCleanlyWhenDesktopSwitchesMidCredential(t *testing.T) {
	env := newFakeUnlockEnv()
	env.activeDesktop = "Winlogon"
	env.expectedSecret = "424242"
	env.autoSubmitPIN = true
	ops := &midCredentialSwitchOps{fakeUnlockEnv: env}

	if err := runUnlockFlow("424242", false, ops, fastTestUnlockTimings(), env.logf); err != nil {
		t.Fatalf("expected attempt 1 clean retry to unlock after mid-credential desktop switch, got: %v", err)
	}
	if env.locked {
		t.Fatal("expected session unlocked")
	}
	if env.buffer.String() != "424242" {
		t.Fatalf("expected clean cleared buffer '424242', got %q", env.buffer.String())
	}
}

type manualUnlockMidTypingOps struct {
	*fakeUnlockEnv
	runeCount int
}

func (m *manualUnlockMidTypingOps) SendCredentialRune(r rune, caps bool) error {
	m.runeCount++
	if m.runeCount == 2 {
		m.locked = false
		m.activeDesktop = "Default"
		return fmt.Errorf("SendInput keydown: %w", errInputDesktopStale)
	}
	return m.fakeUnlockEnv.SendCredentialRune(r, caps)
}

func TestUnlockFlowStopsImmediatelyWithoutLeakingSecretIfUnlockedMidTyping(t *testing.T) {
	env := newFakeUnlockEnv()
	env.activeDesktop = "Winlogon"
	env.expectedSecret = "987654"
	ops := &manualUnlockMidTypingOps{fakeUnlockEnv: env}

	if err := runUnlockFlow("987654", false, ops, fastTestUnlockTimings(), env.logf); err != nil {
		t.Fatalf("expected clean exit when unlocked externally mid-typing, got: %v", err)
	}
	if env.typedOnUnlocked.Len() > 0 || env.enterSentUnlocked {
		t.Fatalf("must never leak remaining secret or Enter onto unlocked desktop: typed=%q enter=%v", env.typedOnUnlocked.String(), env.enterSentUnlocked)
	}
}

type providerAwareUnlockOps struct {
	*fakeUnlockEnv
	userSID          string
	initialProvider  string
	initialLastProv  string
	hasPINProvider   bool
	activeProvider   string
	requiredProvider string
	setCalls         []string
	restoreCalls     int
	restoredTile     string
	restoredLastProv string
}

func (p *providerAwareUnlockOps) QueryLogonProvider() unlockProviderState {
	return unlockProviderState{
		UserSID:              p.userSID,
		CurrentProvider:      p.initialProvider,
		LastLoggedOnProvider: p.initialLastProv,
		HasPINProvider:       p.hasPINProvider,
	}
}

func (p *providerAwareUnlockOps) SetLogonProvider(_, providerGUID string) error {
	p.activeProvider = NormalizeProviderGUID(providerGUID)
	p.setCalls = append(p.setCalls, p.activeProvider)
	return nil
}

func (p *providerAwareUnlockOps) RestoreLogonProvider(_, originalUserTile, originalLastLoggedOn string) error {
	p.restoreCalls++
	p.restoredTile = NormalizeProviderGUID(originalUserTile)
	p.restoredLastProv = NormalizeProviderGUID(originalLastLoggedOn)
	p.activeProvider = p.restoredTile
	return nil
}

func (p *providerAwareUnlockOps) SendVK(vk uint16) error {
	if vk == unlockVKReturn && p.requiredProvider != "" && !strings.EqualFold(p.activeProvider, p.requiredProvider) {
		p.enterCalls++
		p.buffer.Reset()
		return nil
	}
	return p.fakeUnlockEnv.SendVK(vk)
}

func (p *providerAwareUnlockOps) SendCredentialRune(r rune, caps bool) error {
	if p.requiredProvider != "" && !strings.EqualFold(p.activeProvider, p.requiredProvider) {
		p.buffer.WriteRune(r)
		return nil
	}
	return p.fakeUnlockEnv.SendCredentialRune(r, caps)
}

func TestUnlockFlowSwitchesFromFaceToPINAndRestoresFaceAfterUnlock(t *testing.T) {
	env := newFakeUnlockEnv()
	env.activeDesktop = "Default"
	env.switchToWinlogonOnSpaceCall = 1
	env.expectedSecret = "123456"
	env.autoSubmitPIN = true
	ops := &providerAwareUnlockOps{
		fakeUnlockEnv:    env,
		userSID:          "S-1-5-21-1000",
		initialProvider:  ProviderGUIDFace,
		initialLastProv:  ProviderGUIDFace,
		hasPINProvider:   true,
		activeProvider:   ProviderGUIDFace,
		requiredProvider: ProviderGUIDPIN,
	}

	if err := runUnlockFlow("123456", false, ops, fastTestUnlockTimings(), env.logf); err != nil {
		t.Fatalf("runUnlockFlow failed: %v (logs=%v)", err, env.logs)
	}
	if env.locked {
		t.Fatal("expected session unlocked after switching Face -> PIN")
	}
	if len(ops.setCalls) != 1 || ops.setCalls[0] != ProviderGUIDPIN {
		t.Fatalf("setCalls = %v, want [%s]", ops.setCalls, ProviderGUIDPIN)
	}
	if ops.restoreCalls != 1 || ops.restoredTile != ProviderGUIDFace || ops.restoredLastProv != ProviderGUIDFace {
		t.Fatalf("expected Face provider restored, restoreCalls=%d tile=%q last=%q", ops.restoreCalls, ops.restoredTile, ops.restoredLastProv)
	}
}

func TestUnlockFlowAlreadyOnWinlogonFaceTileTriggersSASAndSwitchesToPIN(t *testing.T) {
	env := newFakeUnlockEnv()
	env.activeDesktop = "Winlogon"
	env.expectedSecret = "654321"
	env.autoSubmitPIN = true
	ops := &providerAwareUnlockOps{
		fakeUnlockEnv:    env,
		userSID:          "S-1-5-21-1001",
		initialProvider:  ProviderGUIDFace,
		initialLastProv:  ProviderGUIDFace,
		hasPINProvider:   true,
		activeProvider:   ProviderGUIDFace,
		requiredProvider: ProviderGUIDPIN,
	}

	if err := runUnlockFlow("654321", false, ops, fastTestUnlockTimings(), env.logf); err != nil {
		t.Fatalf("runUnlockFlow failed: %v", err)
	}
	if env.sasCalls != 1 {
		t.Fatalf("expected SAS refresh when switching Face -> PIN on Winlogon, sasCalls=%d", env.sasCalls)
	}
	if ops.restoreCalls != 1 || ops.restoredTile != ProviderGUIDFace {
		t.Fatalf("expected Face restored, restoreCalls=%d tile=%q", ops.restoreCalls, ops.restoredTile)
	}
}

func TestUnlockFlowFallsBackFromPINToPasswordOnAttempt1AndRestoresFace(t *testing.T) {
	env := newFakeUnlockEnv()
	env.activeDesktop = "Default"
	env.switchToWinlogonOnSpaceCall = 1
	env.expectedSecret = "123456"
	env.unlockOnEnter = true
	ops := &providerAwareUnlockOps{
		fakeUnlockEnv:    env,
		userSID:          "S-1-5-21-1002",
		initialProvider:  ProviderGUIDFace,
		initialLastProv:  ProviderGUIDFace,
		hasPINProvider:   true,
		activeProvider:   ProviderGUIDFace,
		requiredProvider: ProviderGUIDPassword,
	}

	if err := runUnlockFlow("123456", false, ops, fastTestUnlockTimings(), env.logf); err != nil {
		t.Fatalf("runUnlockFlow fallback failed: %v (logs=%v)", err, env.logs)
	}
	if len(ops.setCalls) != 2 || ops.setCalls[0] != ProviderGUIDPIN || ops.setCalls[1] != ProviderGUIDPassword {
		t.Fatalf("setCalls = %v, want [%s %s]", ops.setCalls, ProviderGUIDPIN, ProviderGUIDPassword)
	}
	if env.sasCalls != 1 {
		t.Fatalf("expected SAS on attempt 1 fallback, sasCalls=%d", env.sasCalls)
	}
	if ops.restoreCalls != 1 || ops.restoredTile != ProviderGUIDFace {
		t.Fatalf("expected Face restored, restoreCalls=%d tile=%q", ops.restoreCalls, ops.restoredTile)
	}
}

func TestUnlockFlowRestoresFaceProviderOnFailure(t *testing.T) {
	env := newFakeUnlockEnv()
	env.activeDesktop = "Winlogon"
	env.expectedSecret = "correct-secret"
	env.unlockOnEnter = true
	ops := &providerAwareUnlockOps{
		fakeUnlockEnv:    env,
		userSID:          "S-1-5-21-1003",
		initialProvider:  ProviderGUIDFace,
		initialLastProv:  ProviderGUIDFace,
		hasPINProvider:   true,
		activeProvider:   ProviderGUIDFace,
		requiredProvider: ProviderGUIDPassword,
	}

	if err := runUnlockFlow("wrong-secret", false, ops, fastTestUnlockTimings(), env.logf); err == nil {
		t.Fatal("expected unlock failure for wrong secret")
	}
	if ops.restoreCalls != 1 || ops.restoredTile != ProviderGUIDFace {
		t.Fatalf("expected Face restored on failure, restoreCalls=%d tile=%q", ops.restoreCalls, ops.restoredTile)
	}
}
