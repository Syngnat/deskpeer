package repoguard

import (
	"strings"
	"testing"
)

// TestMobileImeHeadlessAndTapGated guards the L-179 contract across Android
// (12T/Minimal + N4) and iOS (12T/Minimal + N4):
//  1. Summoning the mobile system IME must never render an obstructing bottom
//     PC-key accessory strip (InlineKeyboardBar / InlineKeyboardAccessoryBar).
//  2. Tapping a remote input box must raise the headless system IME through
//     the tap-gated RemoteImeAutoTrigger controller (not bare cursor hover),
//     while keeping explicit keyboard button and three-finger gesture triggers.
func TestMobileImeHeadlessAndTapGated(t *testing.T) {
	androidLegacy := readRepoFile(t, "android", "app", "src", "main", "java", "top", "syngnat", "deskpeer", "ui", "screens", "SessionScreen.kt")
	for _, forbidden := range []string{
		"InlineKeyboardBar(",
		"LaunchedEffect(state.remoteCursorShape",
	} {
		if strings.Contains(androidLegacy, forbidden) {
			t.Fatalf("Android legacy SessionScreen must not contain %q", forbidden)
		}
	}
	for _, required := range []string{
		"RemoteSystemImeHost(",
		"SyncKeyboardViewportLift(",
		"rememberRemoteImeTapHandler(",
		"remoteTextInputFocusSeq =",
		"onPrimaryTap =",
		"onKeyboard =",
		"onToggleKeyboard =",
	} {
		if !strings.Contains(androidLegacy, required) {
			t.Fatalf("Android legacy SessionScreen missing required IME wiring (%q)", required)
		}
	}

	androidN4 := readRepoFile(t, "android", "app", "src", "main", "java", "top", "syngnat", "deskpeer", "ui", "n4", "screens", "N4SessionScreen.kt")
	for _, forbidden := range []string{
		"InlineKeyboardBar(",
		"LaunchedEffect(state.remoteCursorShape",
	} {
		if strings.Contains(androidN4, forbidden) {
			t.Fatalf("Android N4 SessionScreen must not contain %q", forbidden)
		}
	}
	for _, required := range []string{
		"RemoteSystemImeHost(",
		"SyncKeyboardViewportLift(",
		"rememberRemoteImeTapHandler(",
		"remoteTextInputFocusSeq =",
		"onPrimaryTap =",
		"onKeyboard =",
		"onToggleKeyboard =",
	} {
		if !strings.Contains(androidN4, required) {
			t.Fatalf("Android N4 SessionScreen missing required IME wiring (%q)", required)
		}
	}

	androidSheets := readRepoFile(t, "android", "app", "src", "main", "java", "top", "syngnat", "deskpeer", "ui", "screens", "SessionSheets.kt")
	if strings.Contains(androidSheets, "fun InlineKeyboardBar(") {
		t.Fatal("Android SessionSheets must not retain the obstructing bottom InlineKeyboardBar")
	}

	gesture := readRepoFile(t, "android", "app", "src", "main", "java", "top", "syngnat", "deskpeer", "ui", "components", "RemoteGestureLayer.kt")
	for _, required := range []string{
		"ThreeFingerAction.SWIPE_UP_KEYBOARD",
		"currentOnOpenKeyboard()",
		"currentOnPrimaryTap(",
	} {
		if !strings.Contains(gesture, required) {
			t.Fatalf("RemoteGestureLayer missing required keyboard/tap trigger (%q)", required)
		}
	}

	iosLegacy := readRepoFile(t, "ios", "DeskPeerApp", "Views", "SessionView.swift")
	for _, forbidden := range []string{
		"InlineKeyboardAccessoryBar(",
		"struct InlineKeyboardAccessoryBar",
		`if shape == "text"`,
	} {
		if strings.Contains(iosLegacy, forbidden) {
			t.Fatalf("iOS legacy SessionView must not contain %q", forbidden)
		}
	}
	for _, required := range []string{
		"SystemImeBridgeField(",
		"focusTrigger:",
		"directInput:",
		"inputAssistantItem.leadingBarButtonGroups = []",
		"RemoteImeTapCoordinator()",
		"handleCursorShapeChanged(",
		"handleTextInputFocus(",
		"handleSessionPrimaryTap(",
		"onPrimaryTap:",
		"onToggleKeyboard:",
		".ignoresSafeArea(.keyboard",
		"remoteScreenLocked: state.remoteScreenLocked",
	} {
		if !strings.Contains(iosLegacy, required) {
			t.Fatalf("iOS legacy SessionView missing required IME wiring (%q)", required)
		}
	}

	iosN4 := readRepoFile(t, "ios", "DeskPeerApp", "UI", "N4", "Screens", "N4SessionView.swift")
	for _, forbidden := range []string{
		"InlineKeyboardAccessoryBar(",
		`if shape == "text"`,
	} {
		if strings.Contains(iosN4, forbidden) {
			t.Fatalf("iOS N4 SessionView must not contain %q", forbidden)
		}
	}
	for _, required := range []string{
		"SystemImeBridgeField(",
		"focusTrigger:",
		"directInput:",
		"RemoteImeTapCoordinator()",
		"handleCursorShapeChanged(",
		"handleTextInputFocus(",
		"handleSessionPrimaryTap(",
		"onPrimaryTap:",
		"onThreeFingerUp:",
		"onToggleKeyboard:",
		".ignoresSafeArea(.keyboard)",
		"remoteScreenLocked: chrome.remoteScreenLocked",
	} {
		if !strings.Contains(iosN4, required) {
			t.Fatalf("iOS N4 SessionView missing required IME wiring (%q)", required)
		}
	}

	metalView := readRepoFile(t, "ios", "DeskPeerApp", "Session", "MetalVideoView.swift")
	for _, required := range []string{
		"onPrimaryTap(",
		"keyboardWillChangeFrameNotification",
		"keyboardDidChangeFrameNotification",
		"window.convert(kbScreenFrame, from: nil)",
		"effectiveKeyboardFocusNormY(",
		"computeKeyboardViewportLift(",
		"keyboardLiftY",
	} {
		if !strings.Contains(metalView, required) {
			t.Fatalf("iOS MetalVideoView missing required tap/keyboard-lift wiring (%q)", required)
		}
	}

	winCursor := readRepoFile(t, "internal", "input", "cursor_shape_windows.go")
	for _, required := range []string{
		"attachActiveInputDesktop(",
		"resolveCursorShape(",
		"cursorHandleFingerprintWin",
	} {
		if !strings.Contains(winCursor, required) {
			t.Fatalf("Windows cursor_shape_windows.go missing required desktop/fingerprint hardening (%q)", required)
		}
	}

	inputDispatch := readRepoFile(t, "internal", "agentapp", "input_gamepad.go")
	if !strings.Contains(inputDispatch, "maybeProbeTextInputFocusAfterClick(mapped)") {
		t.Fatal("agentapp input dispatch must trigger post-click text focus probe with mapped click coordinates for mobile controllers")
	}
}

// TestMobileImeReliabilityAndHostFocusContracts guards L-197 across Windows,
// macOS, Android, and iOS so password fields and third-party/system mobile IMEs
// reliably open without being blocked by UIA default read-only values, lazy AX
// trees, zero-alpha views, missing WindowInsetsController calls, or IME-switch
// zero-inset dips.
func TestMobileImeReliabilityAndHostFocusContracts(t *testing.T) {
	winFocus := readRepoFile(t, "internal", "input", "text_input_focus_windows.go")
	for _, required := range []string{
		"uiaElemSlotGetCurrentPropertyValEx",
		"uiaElemSlotGetCurrentIsOffscreen",
		"uiaElemSlotGetCurrentBoundingRect",
		"uiaBoolPropertyNoDefault",
		"evaluateUIATextInputFocus(",
		"IsFocusedTextInputAt(",
		"if valAvail {",
		"if !gui.ok {",
	} {
		if !strings.Contains(winFocus, required) {
			t.Fatalf("Windows text_input_focus_windows.go missing required L-197/L-201 hardening (%q)", required)
		}
	}

	darwinFocus := readRepoFile(t, "internal", "input", "text_input_focus_darwin.go")
	for _, required := range []string{
		"IsSecureEventInputEnabled()",
		"AXManualAccessibility",
		"AXEnhancedUserInterface",
		"kAXSelectedTextAttribute",
		"kAXEnabledAttribute",
		"kAXPositionAttribute",
		"kAXSizeAttribute",
		"IsFocusedTextInputAt(",
	} {
		if !strings.Contains(darwinFocus, required) {
			t.Fatalf("macOS text_input_focus_darwin.go missing required L-197/L-201 hardening (%q)", required)
		}
	}

	agentFocus := readRepoFile(t, "internal", "agentapp", "text_input_focus.go")
	for _, required := range []string{
		"buildTextInputFocusQuery(",
		"hostScreenLockedFn()",
		"focusedTextInputAtFn(",
	} {
		if !strings.Contains(agentFocus, required) {
			t.Fatalf("agentapp text_input_focus.go missing required L-201 click hit-test wiring (%q)", required)
		}
	}

	androidBridge := readRepoFile(t, "android", "app", "src", "main", "java", "top", "syngnat", "deskpeer", "ui", "components", "SystemImeBridge.kt")
	if strings.Contains(androidBridge, "alpha = 0f") {
		t.Fatal("Android RemoteImeEditText must not use alpha = 0f (OEM IME frameworks may discard focus/showSoftInput)")
	}
	for _, required := range []string{
		"alpha = 0.01f",
		"WindowCompat.getInsetsController(",
		"WindowInsetsCompat.Type.ime()",
		"override fun onAttachedToWindow()",
		"override fun onWindowFocusChanged(",
	} {
		if !strings.Contains(androidBridge, required) {
			t.Fatalf("Android SystemImeBridge.kt missing required L-197 hardening (%q)", required)
		}
	}

	androidAutoUi := readRepoFile(t, "android", "app", "src", "main", "java", "top", "syngnat", "deskpeer", "ui", "components", "RemoteImeAutoTriggerUi.kt")
	for _, required := range []string{
		"IME_DISMISS_DEBOUNCE_MS",
		"delay(IME_DISMISS_DEBOUNCE_MS)",
	} {
		if !strings.Contains(androidAutoUi, required) {
			t.Fatalf("Android RemoteImeAutoTriggerUi.kt missing required IME-switch dismiss debounce (%q)", required)
		}
	}

	iosN4 := readRepoFile(t, "ios", "DeskPeerApp", "UI", "N4", "Screens", "N4SessionView.swift")
	if strings.Contains(iosN4, ".opacity(0.01)") {
		t.Fatal("iOS N4SessionView must not stack .opacity(0.01) on top of SystemImeBridgeField.alpha (effective alpha < 0.01)")
	}

	iosCoord := readRepoFile(t, "ios", "DeskPeerApp", "Session", "RemoteImeTapCoordinator.swift")
	for _, required := range []string{
		"final class SystemImeResponderHelper",
		"keyboardWillShowNotification",
		"keyboardDidShowNotification",
		"keyboardDidHideNotification",
		"suppressEndEditing",
		"scheduleRetry(",
	} {
		if !strings.Contains(iosCoord, required) {
			t.Fatalf("iOS RemoteImeTapCoordinator.swift missing required L-197 hardening (%q)", required)
		}
	}

	iosLegacy := readRepoFile(t, "ios", "DeskPeerApp", "Views", "SessionView.swift")
	for _, required := range []string{
		"responderHelper.applyFocus(",
		"responderHelper.suppressEndEditing",
	} {
		if !strings.Contains(iosLegacy, required) {
			t.Fatalf("iOS SessionView.swift missing required L-197 responder hardening (%q)", required)
		}
	}

	iosMetal := readRepoFile(t, "ios", "DeskPeerApp", "Session", "MetalVideoView.swift")
	for _, required := range []string{
		"keyboardWillShowNotification",
		"keyboardDidShowNotification",
	} {
		if !strings.Contains(iosMetal, required) {
			t.Fatalf("iOS MetalVideoView.swift missing required keyboard show notification observers (%q)", required)
		}
	}
}
