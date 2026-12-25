package main

import (
	"image"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

func TestShortcutPrefsDefaultsNormalizeAndPersistence(t *testing.T) {
	prefsPath := filepath.Join(t.TempDir(), "ui-prefs.json")

	// Empty LocalUIPrefs normalizes cleanly to enabled defaults with auto mapping.
	prefs := normalizeLocalPrefs(LocalUIPrefs{})
	if !prefs.Shortcuts.IsEnabled() {
		t.Fatal("expected shortcuts enabled by default")
	}
	if prefs.Shortcuts.CrossOSKeyMap != crossOSKeyMapAuto {
		t.Fatalf("CrossOSKeyMap = %q, want %q", prefs.Shortcuts.CrossOSKeyMap, crossOSKeyMapAuto)
	}
	if prefs.Shortcuts.ActiveCount() != len(shortcutSpecs) {
		t.Fatalf("ActiveCount() = %d, want %d", prefs.Shortcuts.ActiveCount(), len(shortcutSpecs))
	}

	// Custom rebind and explicit cleared action persist without reverting cleared item to default.
	enabled := false
	prefs.Shortcuts.Enabled = &enabled
	prefs.Shortcuts.CrossOSKeyMap = crossOSKeyMapOn
	prefs.Shortcuts.Bindings[shortcutToggleFullscreen] = "Ctrl + Shift + F11"
	prefs.Shortcuts.Bindings[shortcutSendFile] = ""
	if err := saveLocalPrefsToPath(prefsPath, prefs); err != nil {
		t.Fatalf("saveLocalPrefsToPath: %v", err)
	}

	reloaded := loadLocalPrefsFromPath(prefsPath)
	if reloaded.Shortcuts.IsEnabled() {
		t.Fatal("expected reloaded Shortcuts.Enabled=false to persist")
	}
	if reloaded.Shortcuts.CrossOSKeyMap != crossOSKeyMapOn {
		t.Fatalf("reloaded CrossOSKeyMap = %q, want %q", reloaded.Shortcuts.CrossOSKeyMap, crossOSKeyMapOn)
	}
	if got := reloaded.Shortcuts.Binding(shortcutToggleFullscreen); got != "ctrl+shift+f11" {
		t.Fatalf("reloaded fullscreen binding = %q, want %q", got, "ctrl+shift+f11")
	}
	if got := reloaded.Shortcuts.Binding(shortcutSendFile); got != "" {
		t.Fatalf("expected explicitly cleared send_file binding to remain empty, got %q", got)
	}
}

func TestShortcutCanonicalizeFormatAndConflictDetection(t *testing.T) {
	if got, ok := canonicalizeShortcut("  Cmd + Alt + Ctrl + Shift + F "); !ok || got != "ctrl+alt+shift+super+f" {
		t.Fatalf("canonicalizeShortcut = (%q, %t), want (\"ctrl+alt+shift+super+f\", true)", got, ok)
	}
	if got, ok := canonicalizeShortcut("f9"); !ok || got != "f9" {
		t.Fatalf("canonicalizeShortcut(f9) = (%q, %t), want (\"f9\", true)", got, ok)
	}
	if _, ok := canonicalizeShortcut("k"); ok {
		t.Fatal("expected bare letter without modifier to be rejected")
	}
	if _, ok := canonicalizeShortcut("shift+k"); ok {
		t.Fatal("expected shift-only letter without command modifier to be rejected")
	}

	if got := formatShortcutDisplay("ctrl+alt+super+f", "darwin"); got != "Ctrl + Option + Cmd + F" {
		t.Fatalf("darwin format = %q", got)
	}
	if got := formatShortcutDisplay("ctrl+alt+super+f", "windows"); got != "Ctrl + Alt + Win + F" {
		t.Fatalf("windows format = %q", got)
	}

	// Simulate macOS Option+F dead-key where ev.Key is KeyUnknown but PhysicalKey/Code is F.
	combo, modOnly, cancel, clr, errMsg := shortcutFromInputEvent(ui.InputEvent{
		Kind:        ui.InputKeyDown,
		Mods:        ui.Ctrl | ui.Alt,
		Key:         ui.KeyUnknown,
		PhysicalKey: ui.KeyF,
		Code:        ui.CodeKeyF,
	})
	if modOnly || cancel || clr || errMsg != "" || combo != "ctrl+alt+f" {
		t.Fatalf("Option dead-key record = combo:%q modOnly:%t cancel:%t clr:%t err:%q", combo, modOnly, cancel, clr, errMsg)
	}

	prefs := defaultShortcutPrefs()
	conflictID, _ := findShortcutConflict(prefs, shortcutToggleFullscreen, "ctrl+alt+q")
	if conflictID != shortcutDisconnect {
		t.Fatalf("conflictID = %q, want %q", conflictID, shortcutDisconnect)
	}
	if id, _ := findShortcutConflict(prefs, shortcutToggleFullscreen, "ctrl+alt+f"); id != "" {
		t.Fatalf("unexpected self-conflict: %q", id)
	}
}

func TestResolveSwapCmdCtrl(t *testing.T) {
	if !resolveSwapCmdCtrl(crossOSKeyMapAuto, "darwin", "windows") {
		t.Fatal("auto mode on darwin -> windows should swap Cmd and Ctrl")
	}
	if !resolveSwapCmdCtrl(crossOSKeyMapAuto, "windows", "darwin") {
		t.Fatal("auto mode on windows -> darwin should swap Ctrl and Cmd")
	}
	if !resolveSwapCmdCtrl(crossOSKeyMapAuto, "linux", "darwin") {
		t.Fatal("auto mode on linux -> darwin should swap Ctrl and Cmd")
	}
	if resolveSwapCmdCtrl(crossOSKeyMapAuto, "windows", "windows") {
		t.Fatal("auto mode on windows -> windows should not swap")
	}
	if resolveSwapCmdCtrl(crossOSKeyMapAuto, "darwin", "darwin") {
		t.Fatal("auto mode on darwin -> darwin should not swap Cmd and Ctrl")
	}
	if !resolveSwapCmdCtrl(crossOSKeyMapOn, "darwin", "darwin") {
		t.Fatal("always-on mode should force Cmd <-> Ctrl swap even for darwin -> darwin")
	}
	if resolveSwapCmdCtrl(crossOSKeyMapOff, "darwin", "windows") {
		t.Fatal("off mode should disable Cmd <-> Ctrl swap")
	}
	if resolveSwapCmdCtrl(crossOSKeyMapOff, "windows", "darwin") {
		t.Fatal("off mode should disable Ctrl <-> Cmd swap for windows -> darwin")
	}
}

func TestSessionHandleKeyInterceptsShortcutAndReleasesModifiers(t *testing.T) {
	setupSettingsTestLocale(t, "en")

	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection: %v", err)
	}
	defer pc.Close()
	dc, err := pc.CreateDataChannel(protocol.DataChannelInput, nil)
	if err != nil {
		t.Fatalf("CreateDataChannel(input): %v", err)
	}
	ctrlDC, err := pc.CreateDataChannel(protocol.DataChannelControl, nil)
	if err != nil {
		t.Fatalf("CreateDataChannel(control): %v", err)
	}

	a := newSettingsTestApp(appearanceDark)
	a.localPrefs.Shortcuts = defaultShortcutPrefs()

	cs := &controllerSession{
		app:                    a,
		bitmap:                 ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1280, 720))),
		monitors:               []protocol.MonitorInfo{{ID: 0, Width: 1280, Height: 720, Primary: true}, {ID: 1, Width: 1920, Height: 1080}},
		selectedMonitor:        0,
		permissions:            protocol.AllPermissions(),
		channels:               session.Channels{Input: dc, Control: ctrlDC},
		inputReady:             true,
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
	}
	a.session = cs

	// Press modifier keys first (simulating normal keyboard press sequence before hotkey trigger).
	if !cs.handleKey(ui.InputEvent{Kind: ui.InputKeyDown, Code: ui.CodeControlLeft, Mods: ui.Ctrl}) {
		t.Fatal("expected Ctrl keydown to be forwarded")
	}
	if !cs.handleKey(ui.InputEvent{Kind: ui.InputKeyDown, Code: ui.CodeAltLeft, Mods: ui.Ctrl | ui.Alt}) {
		t.Fatal("expected Alt keydown to be forwarded")
	}
	if len(cs.heldKeys) != 2 {
		t.Fatalf("heldKeys count = %d, want 2", len(cs.heldKeys))
	}

	// Pressing C with Ctrl+Alt triggers shortcutToggleLocalCursor, releases held remote modifiers, and records suppression.
	if !cs.handleKey(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyC, PhysicalKey: ui.KeyC, Code: ui.CodeKeyC, Mods: ui.Ctrl | ui.Alt}) {
		t.Fatal("expected shortcut Ctrl+Alt+C to be handled")
	}
	if !cs.showLocalCursor.Load() {
		t.Fatal("expected Ctrl+Alt+C to toggle cs.showLocalCursor=true")
	}
	if len(cs.heldKeys) != 0 {
		t.Fatalf("expected heldKeys to be released after shortcut execution, got %d", len(cs.heldKeys))
	}
	if !cs.suppressedShortcutKeys[uint32(ui.CodeKeyC)] {
		t.Fatal("expected CodeKeyC to be marked suppressed until KeyUp")
	}

	// Releasing C swallows the stray key-up and clears suppression.
	if !cs.handleKey(ui.InputEvent{Kind: ui.InputKeyUp, Key: ui.KeyC, PhysicalKey: ui.KeyC, Code: ui.CodeKeyC, Mods: ui.Ctrl | ui.Alt}) {
		t.Fatal("expected suppressed shortcut keyup to be handled")
	}
	if cs.suppressedShortcutKeys[uint32(ui.CodeKeyC)] {
		t.Fatal("expected suppression entry for CodeKeyC to be cleared on KeyUp")
	}

	// Pressing Ctrl+Alt+M cycles monitor from 0 -> 1.
	if !cs.handleKey(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyM, PhysicalKey: ui.KeyM, Code: ui.CodeKeyM, Mods: ui.Ctrl | ui.Alt}) {
		t.Fatal("expected shortcut Ctrl+Alt+M to be handled")
	}
	if cs.selectedMonitor != 1 {
		t.Fatalf("selectedMonitor = %d, want 1 after Ctrl+Alt+M", cs.selectedMonitor)
	}

	// Disabling session shortcuts disables interception so Ctrl+Alt+C passes through as a normal remote key.
	disabled := false
	a.localPrefs.Shortcuts.Enabled = &disabled
	beforeCursor := cs.showLocalCursor.Load()
	if !cs.handleKey(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyC, PhysicalKey: ui.KeyC, Code: ui.CodeKeyC, Mods: ui.Ctrl | ui.Alt}) {
		t.Fatal("expected passthrough Ctrl+Alt+C to still be handled as remote key")
	}
	if cs.showLocalCursor.Load() != beforeCursor {
		t.Fatal("disabled shortcuts must not intercept remote key presses")
	}
	if len(cs.heldKeys) == 0 {
		t.Fatal("expected passthrough Ctrl+Alt+C to be tracked in heldKeys when shortcuts are disabled")
	}
}

func TestSettingsShortcutsRecordingFlowUI(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	t.Setenv("DESKPEER_UI_PREFS_PATH", filepath.Join(t.TempDir(), "ui-prefs.json"))

	a := newSettingsTestApp(appearanceDark)
	a.localPrefs = defaultLocalUIPrefs()
	tt := ui.NewTester(a.view, 1280, 800)

	if err := tt.Click("Shortcuts & Keyboard"); err != nil {
		t.Fatalf("click Shortcuts & Keyboard: %v", err)
	}
	if !tt.HasText("Enable session shortcuts") || !tt.HasText("Toggle Full Screen") {
		t.Fatal("expected Shortcuts & Keyboard panel content")
	}

	// Click Toggle Full Screen's recorder pill.
	if err := tt.Click("Toggle Full Screen: " + formatShortcutDisplay("ctrl+alt+f", "darwin")); err != nil {
		// On Linux/Windows hosts formatting uses Alt rather than Option.
		if err2 := tt.Click("Toggle Full Screen: " + formatShortcutDisplay("ctrl+alt+f", "windows")); err2 != nil {
			t.Fatalf("click Toggle Full Screen recorder pill: %v / %v", err, err2)
		}
	}
	if !tt.HasText("Press keys…") {
		t.Fatal("expected recorder button to enter active recording state ('Press keys…')")
	}

	// Esc cancels recording cleanly.
	tt.CodeDown(0, ui.CodeEscape)
	if tt.HasText("Press keys…") || a.recordingShortcutID != "" {
		t.Fatal("expected Esc to cancel shortcut recording")
	}

	// Re-enter recording and press conflicting shortcut (ctrl+alt+q owned by Disconnect Session).
	if err := tt.Click("Toggle Full Screen: " + formatShortcutDisplay("ctrl+alt+f", "darwin")); err != nil {
		if err2 := tt.Click("Toggle Full Screen: " + formatShortcutDisplay("ctrl+alt+f", "windows")); err2 != nil {
			t.Fatalf("re-click recorder pill: %v", err2)
		}
	}
	tt.CodeDown(ui.Ctrl|ui.Alt, ui.CodeKeyQ)
	if a.shortcutEditErr == "" {
		t.Fatal("expected conflict error when binding ctrl+alt+q already used by Disconnect Session")
	}
	if a.shortcutPrefs().Binding(shortcutToggleFullscreen) != "ctrl+alt+f" {
		t.Fatalf("fullscreen binding changed despite conflict: %q", a.shortcutPrefs().Binding(shortcutToggleFullscreen))
	}

	// Press valid non-conflicting combo Ctrl+Alt+P to rebind Toggle Full Screen.
	tt.CodeDown(ui.Ctrl|ui.Alt, ui.CodeKeyP)
	if got := a.shortcutPrefs().Binding(shortcutToggleFullscreen); got != "ctrl+alt+p" {
		t.Fatalf("after rebind fullscreen = %q, want \"ctrl+alt+p\"", got)
	}
	if a.shortcutEditErr != "" || a.recordingShortcutID != "" {
		t.Fatalf("expected error and recording state cleared after valid rebind, got err=%q rec=%q", a.shortcutEditErr, a.recordingShortcutID)
	}

	// Clear Toggle Full Screen shortcut.
	if err := tt.Click("Clear Toggle Full Screen shortcut"); err != nil {
		t.Fatalf("click Clear Toggle Full Screen shortcut: %v", err)
	}
	if got := a.shortcutPrefs().Binding(shortcutToggleFullscreen); got != "" {
		t.Fatalf("expected cleared fullscreen binding to be empty, got %q", got)
	}

	// Reset all shortcuts restores default binding.
	if err := tt.Click("Reset Shortcuts"); err != nil {
		t.Fatalf("click Reset Shortcuts: %v", err)
	}
	if got := a.shortcutPrefs().Binding(shortcutToggleFullscreen); got != "ctrl+alt+f" {
		t.Fatalf("after Reset Shortcuts fullscreen = %q, want \"ctrl+alt+f\"", got)
	}
}

func TestSettingsShortcutsChineseLocaleRender(t *testing.T) {
	setupSettingsTestLocale(t, "zh-Hans")
	a := newSettingsTestApp(appearanceDark)
	a.localPrefs = defaultLocalUIPrefs()
	tt := ui.NewTester(a.view, 1280, 800)

	if err := tt.Click("快捷键与键盘"); err != nil {
		t.Fatalf("click 快捷键与键盘: %v", err)
	}
	for _, want := range []string{
		"键盘与响应策略",
		"启用远控功能快捷键",
		"跨系统按键映射（Cmd ↔ Ctrl）",
		"远控功能快捷键",
		"切换全屏",
		"切换屏幕",
		"恢复默认快捷键",
	} {
		if !tt.HasText(want) {
			t.Fatalf("missing Chinese label %q in Shortcuts & Keyboard settings", want)
		}
	}
}

func TestParseShortcutForMyGo(t *testing.T) {
	for _, spec := range shortcutSpecs {
		mods, key, code, ok := parseShortcutForMyGo(spec.DefaultCombo)
		if !ok || key == ui.KeyUnknown || code == ui.CodeUnknown {
			t.Fatalf("parseShortcutForMyGo(%q) = (mods=%v key=%v code=%v ok=%t)", spec.DefaultCombo, mods, key, code, ok)
		}
	}
}

func TestSessionWindowShortcutsWorkAcrossFocusAndPreConnectStates(t *testing.T) {
	setupSettingsTestLocale(t, "en")

	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection: %v", err)
	}
	defer pc.Close()
	dc, err := pc.CreateDataChannel(protocol.DataChannelInput, nil)
	if err != nil {
		t.Fatalf("CreateDataChannel(input): %v", err)
	}
	ctrlDC, err := pc.CreateDataChannel(protocol.DataChannelControl, nil)
	if err != nil {
		t.Fatalf("CreateDataChannel(control): %v", err)
	}

	a := newSettingsTestApp(appearanceDark)
	a.localPrefs = defaultLocalUIPrefs()
	a.status = "Waiting for remote approval…"
	cs := &controllerSession{
		app:                    a,
		bitmap:                 ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1280, 720))),
		monitors:               []protocol.MonitorInfo{{ID: 0, Width: 1280, Height: 720, Primary: true}, {ID: 1, Width: 1920, Height: 1080}},
		selectedMonitor:        0,
		permissions:            protocol.AllPermissions(),
		channels:               session.Channels{Input: dc, Control: ctrlDC},
		inputReady:             false, // intentionally before input channel / first frame
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
	}
	a.session = cs

	tt := ui.NewTester(a.sessionView, 1280, 800)

	// 1. Pre-first-frame / input-not-ready state: shortcuts still work anywhere in session window.
	if cs.diagnosticsOpen.Load() {
		t.Fatal("expected diagnosticsOpen=false initially")
	}
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyD)
	if !cs.diagnosticsOpen.Load() {
		t.Fatal("expected Ctrl+Alt+D to open diagnostics even before first frame/input ready")
	}

	// Bring session to connected state with first frame & input channel open.
	cs.inputReady = true
	cs.firstFrameReady.Store(true)
	tt.Frame()

	// 2. Focus moved to a toolbar button (off imageView canvas): Ctrl+Alt+C still toggles local cursor!
	if err := tt.Click("Diagnostics / PIN"); err != nil {
		t.Fatalf("click toolbar Diagnostics / PIN: %v", err)
	}
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyC)
	if !cs.showLocalCursor.Load() {
		t.Fatal("expected Ctrl+Alt+C to toggle local cursor while toolbar button holds focus")
	}

	// 3. Focus back on remote canvas (imageView): pressing Ctrl+Alt+C flips state ONCE (no double-trigger).
	tt.ClickAt(640, 450)
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyC)
	if cs.showLocalCursor.Load() {
		t.Fatal("expected Ctrl+Alt+C on focused canvas to toggle showLocalCursor back to false once (no double trigger)")
	}

	// 3b. macOS Option/Alt dead-key layout on focused canvas (Key=KeyUnknown, PhysicalKey=KeyC) also toggles cleanly.
	tt.KeyAt(ui.Ctrl|ui.Alt, ui.KeyC)
	if !cs.showLocalCursor.Load() {
		t.Fatal("expected Ctrl+Alt+KeyAt(KeyC) to toggle showLocalCursor to true")
	}

	// 4. When shortcuts are disabled, Ctrl+Alt+C does not intercept.
	disabled := false
	a.localPrefs.Shortcuts.Enabled = &disabled
	tt.Frame()
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyC)
	if !cs.showLocalCursor.Load() {
		t.Fatal("disabled shortcuts should not toggle showLocalCursor")
	}

	// 5. Re-enable and verify Ctrl+Alt+Q disconnects session cleanly even when pre-connect stage is active.
	enabled := true
	a.localPrefs.Shortcuts.Enabled = &enabled
	cs.firstFrameReady.Store(false)
	tt.Frame()
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyQ)
	if a.session != nil {
		t.Fatal("expected Ctrl+Alt+Q to disconnect and clear a.session")
	}
}
