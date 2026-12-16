package repoguard

import (
	"strings"
	"testing"
)

// TestMobileKeyboardModeOnlyOpensExplicitly guards against re-introducing
// automatic keyboard-mode entry when a tap merely lands on a remote text field.
// Keyboard mode (and its PC-key accessory strip) must only open after an
// explicit keyboard button or explicit three-finger keyboard gesture.
func TestMobileKeyboardModeOnlyOpensExplicitly(t *testing.T) {
	androidLegacy := readRepoFile(t, "android", "app", "src", "main", "java", "top", "syngnat", "deskpeer", "ui", "screens", "SessionScreen.kt")
	for _, forbidden := range []string{
		"LaunchedEffect(state.remoteCursorShape",
		"remoteTextCursor = state.remoteCursorShape",
	} {
		if strings.Contains(androidLegacy, forbidden) {
			t.Fatalf("Android legacy SessionScreen must not auto-open keyboard mode from remote cursor shape (%q)", forbidden)
		}
	}
	for _, required := range []string{"InlineKeyboardBar(", "onKeyboard ="} {
		if !strings.Contains(androidLegacy, required) {
			t.Fatalf("Android legacy SessionScreen must keep explicit keyboard mode control (%q)", required)
		}
	}

	androidN4 := readRepoFile(t, "android", "app", "src", "main", "java", "top", "syngnat", "deskpeer", "ui", "n4", "screens", "N4SessionScreen.kt")
	if strings.Contains(androidN4, "remoteTextCursor") {
		t.Fatal("Android N4 SessionScreen must not auto-open keyboard mode from remote text cursor taps")
	}
	for _, required := range []string{"InlineKeyboardBar(", "onKeyboard ="} {
		if !strings.Contains(androidN4, required) {
			t.Fatalf("Android N4 SessionScreen must keep explicit keyboard mode control (%q)", required)
		}
	}

	gesture := readRepoFile(t, "android", "app", "src", "main", "java", "top", "syngnat", "deskpeer", "ui", "components", "RemoteGestureLayer.kt")
	if strings.Contains(gesture, "remoteTextCursor") || strings.Contains(gesture, "currentRemoteTextCursor") {
		t.Fatal("RemoteGestureLayer must not auto-open keyboard mode when a tap lands on a remote text cursor")
	}
	for _, required := range []string{"ThreeFingerAction.SWIPE_UP_KEYBOARD", "currentOnOpenKeyboard()"} {
		if !strings.Contains(gesture, required) {
			t.Fatalf("RemoteGestureLayer must keep explicit three-finger keyboard gesture (%q)", required)
		}
	}

	iosLegacy := readRepoFile(t, "ios", "DeskPeerApp", "Views", "SessionView.swift")
	if strings.Contains(iosLegacy, ".onChange(of: state.remoteCursorShape)") || strings.Contains(iosLegacy, `if shape == "text"`) {
		t.Fatal("iOS legacy SessionView must not auto-open keyboard mode when remoteCursorShape becomes text")
	}
	for _, required := range []string{"InlineKeyboardAccessoryBar(", "SystemImeBridgeField("} {
		if !strings.Contains(iosLegacy, required) {
			t.Fatalf("iOS legacy SessionView must keep explicit keyboard mode controls (%q)", required)
		}
	}

	iosN4 := readRepoFile(t, "ios", "DeskPeerApp", "UI", "N4", "Screens", "N4SessionView.swift")
	if strings.Contains(iosN4, "remoteCursorShape") {
		t.Fatal("iOS N4 SessionView must not reference remoteCursorShape to auto-open keyboard mode")
	}
	for _, required := range []string{"keyboardOpen = true", "onThreeFingerUp"} {
		if !strings.Contains(iosN4, required) {
			t.Fatalf("iOS N4 SessionView must keep explicit keyboard mode controls (%q)", required)
		}
	}
}
