package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func TestAgentCR2PtyInputIMEAltDedupModifiedKeysAndDECCKM(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	enc := &ptyInputEncoder{nowFn: func() time.Time { return now }, goos: "darwin"}

	// D-2: InputCompose MUST return handled=true so macOS never calls discardComposition().
	data, isPaste, handled := enc.encode(ui.InputEvent{Kind: ui.InputCompose, Text: "ni"}, false)
	if !handled || isPaste || len(data) != 0 {
		t.Fatalf("InputCompose = (%q, %v, %v), want (empty, false, true)", data, isPaste, handled)
	}

	// D-2: Option+B sends \x1bb and drops immediate macOS interpretKeys follow-up InputText("∫").
	data, isPaste, handled = enc.encode(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyB, Mods: ui.Alt}, false)
	if !handled || isPaste || string(data) != "\x1bb" {
		t.Fatalf("Alt+B KeyDown = (%q, %v, %v), want (\\x1bb, false, true)", data, isPaste, handled)
	}
	now = now.Add(10 * time.Millisecond)
	data, isPaste, handled = enc.encode(ui.InputEvent{Kind: ui.InputText, Text: "∫"}, false)
	if !handled || isPaste || len(data) != 0 {
		t.Fatalf("Option+B follow-up InputText(∫) MUST be dropped, got (%q, %v, %v)", data, isPaste, handled)
	}
	// Subsequent normal typing immediately works after single-shot suppression consumed.
	data, isPaste, handled = enc.encode(ui.InputEvent{Kind: ui.InputText, Text: "x"}, false)
	if !handled || isPaste || string(data) != "x" {
		t.Fatalf("normal InputText after Option dedup = (%q, %v, %v), want (x, false, true)", data, isPaste, handled)
	}

	// CR-v3: Alt+Backspace MUST NOT arm suppression or swallow subsequent typing.
	data, _, handled = enc.encode(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyBackspace, Mods: ui.Alt}, false)
	if !handled || string(data) != "\x1b\x7f" {
		t.Fatalf("Alt+Backspace = (%q, %v), want (\\x1b\\x7f, true)", data, handled)
	}
	now = now.Add(5 * time.Millisecond)
	data, _, handled = enc.encode(ui.InputEvent{Kind: ui.InputText, Text: "a"}, false)
	if !handled || string(data) != "a" {
		t.Fatalf("typing immediately after Alt+Backspace must NOT be swallowed, got (%q, %v)", data, handled)
	}

	// CR-v3: On Windows/Linux, Alt+B MUST NOT suppress subsequent fast typing (including non-ASCII IME).
	winEnc := &ptyInputEncoder{nowFn: func() time.Time { return now }, goos: "windows"}
	data, _, handled = winEnc.encode(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyB, Mods: ui.Alt}, false)
	if !handled || string(data) != "\x1bb" {
		t.Fatalf("Windows Alt+B = (%q, %v), want (\\x1bb, true)", data, handled)
	}
	data, _, handled = winEnc.encode(ui.InputEvent{Kind: ui.InputText, Text: "你"}, false)
	if !handled || string(data) != "你" {
		t.Fatalf("Windows typing after Alt+B must NOT be swallowed, got (%q, %v)", data, handled)
	}

	// CR-v3: Shift+Enter and Alt+Enter emit ESC+CR (\x1b\r) for multi-line Agent CLI prompts.
	for _, mods := range []ui.Modifiers{ui.Shift, ui.Alt} {
		data, _, handled = enc.encode(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyEnter, Mods: mods}, false)
		if !handled || string(data) != "\x1b\r" {
			t.Fatalf("Enter+mods(%v) = (%q, %v), want (\\x1b\\r, true)", mods, data, handled)
		}
	}

	// D-2: Ctrl+Shift+V triggers paste.
	_, isPaste, handled = enc.encode(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyV, Mods: ui.Ctrl | ui.Shift}, false)
	if !handled || !isPaste {
		t.Fatalf("Ctrl+Shift+V = (paste=%v, handled=%v), want (true, true)", isPaste, handled)
	}

	// D-2: Shift+Tab and xterm CSI modifier parameters (;2 Shift, ;3 Alt, ;5 Ctrl).
	cases := []struct {
		name      string
		key       ui.Key
		mods      ui.Modifiers
		appCursor bool
		want      string
	}{
		{"Shift+Tab", ui.KeyTab, ui.Shift, false, "\x1b[Z"},
		{"Shift+Left", ui.KeyLeft, ui.Shift, false, "\x1b[1;2D"},
		{"Alt+Right", ui.KeyRight, ui.Alt, false, "\x1b[1;3C"},
		{"Ctrl+Up", ui.KeyUp, ui.Ctrl, false, "\x1b[1;5A"},
		{"Ctrl+Home", ui.KeyHome, ui.Ctrl, false, "\x1b[1;5H"},
		{"Shift+End", ui.KeyEnd, ui.Shift, false, "\x1b[1;2F"},
		{"Ctrl+Delete", ui.KeyDelete, ui.Ctrl, false, "\x1b[3;5~"},
		{"ArrowUp normal", ui.KeyUp, 0, false, "\x1b[A"},
		{"ArrowUp DECCKM", ui.KeyUp, 0, true, "\x1bOA"},
		{"ArrowDown DECCKM", ui.KeyDown, 0, true, "\x1bOB"},
		{"ArrowRight DECCKM", ui.KeyRight, 0, true, "\x1bOC"},
		{"ArrowLeft DECCKM", ui.KeyLeft, 0, true, "\x1bOD"},
		{"Ctrl+Up ignores DECCKM", ui.KeyUp, ui.Ctrl, true, "\x1b[1;5A"},
	}
	for _, tc := range cases {
		got, _, ok := enc.encode(ui.InputEvent{Kind: ui.InputKeyDown, Key: tc.key, Mods: tc.mods}, tc.appCursor)
		if !ok || string(got) != tc.want {
			t.Fatalf("%s = (%q, %v), want (%q, true)", tc.name, got, ok, tc.want)
		}
	}

	// Verify session PTY screen DECCKM sequence toggles application cursor keys live.
	_, cs, _ := newAgentStep2Session(t)
	var sent [][]byte
	cs.agent.sendFn = func(msg protocol.AgentMessage) error {
		if msg.Type == protocol.AgentMsgPtyInput {
			raw, _ := protocol.DecodeAgentPtyData(msg.Data)
			sent = append(sent, raw)
		}
		return nil
	}
	cs.agent.mu.Lock()
	cs.agent.viewMode = 1
	cs.agent.ptyReady = true
	cs.agent.mu.Unlock()
	cs.agent.ptyScreen.Write([]byte("\x1b[?1h"))
	if !cs.handleAgentPtyInput(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyUp}) {
		t.Fatal("expected DECCKM KeyUp handled")
	}
	cs.agent.ptyScreen.Write([]byte("\x1b[?1l"))
	if !cs.handleAgentPtyInput(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyUp}) {
		t.Fatal("expected normal KeyUp handled")
	}
	if len(sent) != 2 || string(sent[0]) != "\x1bOA" || string(sent[1]) != "\x1b[A" {
		t.Fatalf("DECCKM live session arrow bytes = %q, want [\\x1bOA, \\x1b[A]", sent)
	}
}

func TestAgentCR2NonFatalPtyErrorPreservesLivePtyAndFatalTearsDown(t *testing.T) {
	_, cs, drain := newAgentStep2Session(t)
	var sent []protocol.AgentMessage
	cs.agent.sendFn = func(msg protocol.AgentMessage) error {
		sent = append(sent, msg)
		return nil
	}
	catWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "claude",
			DefaultCwd:     "/repo",
			AllowedRoots:   []string{"/repo"},
			Agents:         []protocol.AgentDescriptor{{ID: "claude", Name: "Claude Code", Available: true, SupportsStream: true, SupportsPty: true}},
		},
	})
	cs.handleAgentMessage(catWire)
	drain()

	cs.switchAgentViewMode(1)
	var openReqID string
	for _, m := range sent {
		if m.Type == protocol.AgentMsgPtyOpen {
			openReqID = m.RequestID
		}
	}
	readyWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:      protocol.AgentMsgPtyReady,
		RequestID: openReqID,
		Cols:      80,
		Rows:      24,
	})
	cs.handleAgentMessage(readyWire)
	drain()

	// D-1: Becoming ready requests one-shot focus on ptyScroll.
	snap := cs.agentSnapshot()
	if !snap.PtyReady || !snap.PtyFocusRequested {
		t.Fatalf("expected PtyReady=true and one-shot PtyFocusRequested=true, got %+v", snap)
	}
	if snap2 := cs.agentSnapshot(); snap2.PtyFocusRequested {
		t.Fatal("PtyFocusRequested must be consumed once")
	}

	// D-3: Non-fatal transient errors must NOT freeze or close live PTY.
	for _, code := range []string{"pty_backpressure", "pty_input_backpressure", "pty_resize_failed", "invalid_pty_input"} {
		errWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
			Type:      protocol.AgentMsgError,
			RequestID: openReqID,
			ErrorCode: code,
			Error:     "transient " + code,
		})
		cs.handleAgentMessage(errWire)
		drain()
		st := cs.agentSnapshot()
		if !st.PtyReady || !cs.agent.ptyOpenSent.Load() {
			t.Fatalf("transient code %q froze live PTY: PtyReady=%v ptyOpenSent=%v", code, st.PtyReady, cs.agent.ptyOpenSent.Load())
		}
		if !cs.handleAgentPtyInput(ui.InputEvent{Kind: ui.InputText, Text: "a"}) {
			t.Fatalf("live PTY stopped accepting input after transient %q", code)
		}
	}

	// D-3: Fatal error code tears down live PTY cleanly.
	fatalWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:      protocol.AgentMsgError,
		RequestID: openReqID,
		ErrorCode: "pty_not_active",
		Error:     "PTY exited on host",
	})
	cs.handleAgentMessage(fatalWire)
	drain()
	st := cs.agentSnapshot()
	if st.PtyReady || cs.agent.ptyOpenSent.Load() {
		t.Fatalf("fatal error pty_not_active must tear down PTY: PtyReady=%v ptyOpenSent=%v", st.PtyReady, cs.agent.ptyOpenSent.Load())
	}
}

func TestAgentCR2TurnReconnectPreservesUnattendedPINAndGuestNavIsolation(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	// D-4: resolveSessionUnattended honors explicit override even at attempt==0.
	useUnattended, pin, normWB := resolveSessionUnattended(false, "", 0, true, "123 456", false, "")
	if !useUnattended || pin != "123456" || normWB {
		t.Fatalf("resolveSessionUnattended(attempt=0, override=true) = (%v, %q, %v), want (true, 123456, false)", useUnattended, pin, normWB)
	}
	// Normal workbench start with attempt=0 and no override still reads workbench PIN.
	useUnattended, pin, normWB = resolveSessionUnattended(false, "", 0, false, "", true, "654 321")
	if !useUnattended || pin != "654321" || !normWB {
		t.Fatalf("resolveSessionUnattended(workbench) = (%v, %q, %v), want (true, 654321, true)", useUnattended, pin, normWB)
	}

	// D-8: selectNav must NOT wipe active guest state while a guest session is running.
	a, _ := makeTestAppWithUpdateQueue(t, appearanceLight)
	a.guestMode = true
	a.guestLocalID = "guest-local-1"
	a.guestSessionPIN = "123456"
	a.guestTarget = client.Device{ID: "target-1", Name: "Office-PC", Online: true}
	a.session = &controllerSession{app: a, guestMode: true, targetID: "target-1"}

	a.selectNav(navSettings)
	if !a.guestMode || a.guestSessionPIN != "123456" || a.guestTarget.ID != "target-1" {
		t.Fatalf("selectNav wiped active guest session state: guestMode=%v pin=%q target=%q", a.guestMode, a.guestSessionPIN, a.guestTarget.ID)
	}

	// D-8: Classic renderSessionStageOverlay exposes "Retry via TURN" when !ForceRelay.
	retried := false
	ttP2P := ui.NewTester(func(c *ui.Context) {
		st := sessionStageStatus{Visible: true, TargetName: "Host", Title: "Negotiating…", ForceRelay: false, ActionLabel: "Cancel connection"}
		renderSessionStageOverlay(c, a.resolvePalette(c, true), st, func() {}, func() { retried = true })
	}, 900, 600)
	if !ttP2P.HasText("Retry via TURN") {
		t.Fatalf("Classic stage overlay missing Retry via TURN button; texts=%v", ttP2P.Texts())
	}
	if err := ttP2P.Click("Retry via TURN"); err != nil {
		t.Fatalf("click Retry via TURN: %v", err)
	}
	if !retried {
		t.Fatal("expected Retry via TURN callback to fire")
	}
	ttRelay := ui.NewTester(func(c *ui.Context) {
		st := sessionStageStatus{Visible: true, TargetName: "Host", Title: "Negotiating…", ForceRelay: true, ActionLabel: "Cancel connection"}
		renderSessionStageOverlay(c, a.resolvePalette(c, true), st, func() {}, func() {})
	}, 900, 600)
	if ttRelay.HasText("Retry via TURN") {
		t.Fatal("Classic stage overlay should hide Retry via TURN when already on TURN")
	}
}

func TestAgentCR2CatalogStaleResetAndNeverOpensPtyWithEmptyCwd(t *testing.T) {
	_, cs, drain := newAgentStep2Session(t)
	var mu sync.Mutex
	var sent []protocol.AgentMessage
	cs.agent.sendFn = func(msg protocol.AgentMessage) error {
		mu.Lock()
		sent = append(sent, msg)
		mu.Unlock()
		return nil
	}

	// D-5: PTY-only agent with empty allowedRoots MUST NOT emit pty_open with empty cwd.
	catEmptyRoots, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "ptyonly",
			AllowedRoots:   nil,
			Agents:         []protocol.AgentDescriptor{{ID: "ptyonly", Name: "PTY CLI", Available: true, SupportsStream: false, SupportsPty: true}},
		},
	})
	cs.handleAgentMessage(catEmptyRoots)
	drain()
	for _, m := range sent {
		if m.Type == protocol.AgentMsgPtyOpen {
			t.Fatalf("MUST NOT open PTY when currentCwd is empty; sent=%+v", sent)
		}
	}

	// Establish active stream run + conversation in /repoA with claude.
	catA, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "claude",
			DefaultCwd:     "/repoA",
			AllowedRoots:   []string{"/repoA"},
			Agents:         []protocol.AgentDescriptor{{ID: "claude", Name: "Claude", Available: true, SupportsStream: true, SupportsPty: true}},
		},
	})
	cs.handleAgentMessage(catA)
	drain()
	cs.setAgentDraft("inspect")
	cs.sendAgentPrompt()
	cs.agent.mu.Lock()
	activeRun := cs.agent.activeRunID
	cs.agent.conversationID = "conv-stale"
	cs.agent.mu.Unlock()
	if activeRun == "" {
		t.Fatal("expected activeRunID to be set")
	}

	// Catalog refresh removes /repoA -> cwd changes to /repoB -> MUST cancel activeRun & clear conversationID.
	sent = nil
	catB, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "claude",
			DefaultCwd:     "/repoB",
			AllowedRoots:   []string{"/repoB"},
			Agents:         []protocol.AgentDescriptor{{ID: "claude", Name: "Claude", Available: true, SupportsStream: true, SupportsPty: true}},
		},
	})
	cs.handleAgentMessage(catB)
	drain()
	st := cs.agentSnapshot()
	if st.Running || st.ConversationID != "" || st.CurrentCwd != "/repoB" {
		t.Fatalf("stale run/conv leaked after cwd change: running=%v conv=%q cwd=%q", st.Running, st.ConversationID, st.CurrentCwd)
	}
	cancelled := false
	for _, m := range sent {
		if m.Type == protocol.AgentMsgCancel && m.RunID == activeRun {
			cancelled = true
		}
	}
	if !cancelled {
		t.Fatalf("expected AgentMsgCancel for stale run %q, sent=%+v", activeRun, sent)
	}
}

func TestAgentCR2SettingsReloadsDiskPolicyAndPreservesAddRootAndInFlightToggle(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	tmp := t.TempDir()
	policyPath := filepath.Join(tmp, "agent-cli-policy.json")
	t.Setenv("DESKPEER_AGENT_CLI_POLICY_PATH", policyPath)
	remoteRoot := filepath.Join(tmp, "remote-added-ws")
	if err := os.MkdirAll(remoteRoot, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	a.loadAgentCLISettings()

	// Simulate host agent writing a remote add_root directly to disk while Settings is open.
	diskPol, err := agentcli.LoadPolicy(policyPath)
	if err != nil {
		t.Fatalf("LoadPolicy: %v", err)
	}
	diskPol.Enabled = true
	if _, err := diskPol.AddAllowedRoot(remoteRoot); err != nil {
		t.Fatalf("AddAllowedRoot: %v", err)
	}
	if err := agentcli.SavePolicy(policyPath, diskPol); err != nil {
		t.Fatalf("SavePolicy: %v", err)
	}

	// D-6: Mutating another field in Desktop Settings MUST reload disk policy first so remoteRoot is NOT wiped!
	a.setAgentCLIAllowExternalGuest(true)
	savedPol, err := agentcli.LoadPolicy(policyPath)
	if err != nil {
		t.Fatalf("LoadPolicy after mutate: %v", err)
	}
	if !savedPol.AllowExternalGuest || !savedPol.Enabled || len(savedPol.AllowedRoots) != 1 {
		t.Fatalf("mutateAgentCLIPolicy clobbered disk policy: %+v", savedPol)
	}
	// D-6 macOS canonical symlink check: original non-canonical remoteRoot MUST still report Allowed=true.
	if !isWorkspacePathAllowed(remoteRoot, savedPol.AllowedRoots) {
		t.Fatalf("isWorkspacePathAllowed(%q, %v) = false, want true", remoteRoot, savedPol.AllowedRoots)
	}

	// D-15: In-flight user toggle during detectAgentCLIsAsync must NOT be reverted when detection finishes.
	st := a.ensureAgentCLISettingsState()
	detectStart := make(chan struct{})
	detectRelease := make(chan struct{})
	st.detectFn = func(_ context.Context, _ agentcli.Policy, _ bool) []agentcli.DetectedAgent {
		close(detectStart)
		<-detectRelease
		// Return stale Enabled=false snapshot from before the user toggled it on!
		return []agentcli.DetectedAgent{{ID: "claude", Name: "Claude Code", Available: true, Enabled: false}}
	}
	st.discoverWorkspacesFn = func(agentcli.Policy) []protocol.AgentDiscoveredWorkspace { return nil }
	a.detectAgentCLIsAsync(true)
	<-detectStart
	a.toggleAgentCLIEntry("claude", true)
	close(detectRelease)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		drain()
		snap := a.buildBridgeAgentCLISettingsState()
		if !snap.Detecting && len(snap.Agents) == 1 {
			if !snap.Agents[0].Enabled {
				t.Fatalf("in-flight toggle was reverted by stale detection result: %+v", snap.Agents[0])
			}
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	// D-15: Saving built-in override with binary path for a previously unconfigured CLI defaults Enabled=true.
	absBin := filepath.Join(tmp, "codex-bin")
	_ = os.WriteFile(absBin, []byte("#!/bin/sh\n"), 0o755)
	st.detectFn = func(_ context.Context, _ agentcli.Policy, _ bool) []agentcli.DetectedAgent { return nil }
	a.startEditAgentCLI("codex")
	act := a.buildBridgeAgentCLISettingsActions()
	act.SetEditBinaryPath(absBin)
	act.SaveAgentConfig()
	drain()
	savedPol, _ = agentcli.LoadPolicy(policyPath)
	cfg, ok := savedPol.FindAgentConfig("codex")
	if !ok || !cfg.Enabled || cfg.BinaryPath != absBin {
		t.Fatalf("expected new built-in override with bin to default Enabled=true, got ok=%v cfg=%+v", ok, cfg)
	}
}

func TestAgentCR2CustomConfigEditorAndSplitArgvWindowsPaths(t *testing.T) {
	// D-14: splitArgvTokens preserves Windows paths & quoted spaces/quotes.
	tests := []struct {
		raw  string
		want []string
	}{
		{`--config C:\Tools\cfg.json --flag`, []string{"--config", `C:\Tools\cfg.json`, "--flag"}},
		{`"C:\Program Files\App\cfg.json" --msg "hello \"world\""`, []string{`C:\Program Files\App\cfg.json`, "--msg", `hello "world"`}},
		{`\\server\share\file.txt`, []string{`\\server\share\file.txt`}},
		{`'single\slash'`, []string{`single\slash`}},
	}
	for _, tc := range tests {
		got := splitArgvTokens(tc.raw)
		if !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("splitArgvTokens(%q) = %#v, want %#v", tc.raw, got, tc.want)
		}
	}

	// D-14: Custom CLI config editor edits Name, BinaryPath, CustomMode, PromptArgs, PTYArgs, ExtraArgs.
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)
	tmp := t.TempDir()
	t.Setenv("DESKPEER_AGENT_CLI_POLICY_PATH", filepath.Join(tmp, "agent-cli-policy.json"))
	bin1 := filepath.Join(tmp, "my-cli-1")
	bin2 := filepath.Join(tmp, "my-cli-2")
	_ = os.WriteFile(bin1, []byte("#!/bin/sh\n"), 0o755)
	_ = os.WriteFile(bin2, []byte("#!/bin/sh\n"), 0o755)

	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	st := a.ensureAgentCLISettingsState()
	st.detectFn = func(_ context.Context, pol agentcli.Policy, _ bool) []agentcli.DetectedAgent {
		var out []agentcli.DetectedAgent
		for _, c := range pol.Agents {
			if c.Kind == agentcli.KindCustom {
				out = append(out, agentcli.DetectedAgent{
					ID: c.ID, Name: c.Name, Kind: c.Kind, BinaryPath: c.BinaryPath,
					Available: true, Enabled: c.Enabled, Custom: true, CustomMode: c.CustomMode,
					ExtraArgs: c.ExtraArgs,
				})
			}
		}
		return out
	}
	st.discoverWorkspacesFn = func(agentcli.Policy) []protocol.AgentDiscoveredWorkspace { return nil }
	act := a.buildBridgeAgentCLISettingsActions()
	act.SetDraftName("Custom Tool")
	act.SetDraftBinary(bin1)
	act.SetDraftMode(0)
	act.AddCustomAgent()
	drain()

	pol, _ := agentcli.LoadPolicy(agentcli.PolicyPath())
	if len(pol.Agents) != 1 {
		t.Fatalf("expected 1 custom agent, got %+v", pol.Agents)
	}
	customID := pol.Agents[0].ID

	act.StartEditAgent(customID)
	snap := a.buildBridgeAgentCLISettingsState()
	if !snap.EditCustom || snap.EditName != "Custom Tool" {
		t.Fatalf("StartEditAgent for custom CLI did not populate EditCustom/EditName: %+v", snap)
	}
	act.SetEditName("Custom Tool v2")
	act.SetEditBinaryPath(bin2)
	act.SetEditCustomMode(1)
	act.SetEditPromptArgs(`-p {{prompt}} --cfg C:\Tools\cfg.json`)
	act.SetEditPtyArgs("--repl")
	act.SetEditExtraArgs("--trace")
	act.SaveAgentConfig()
	drain()

	pol, _ = agentcli.LoadPolicy(agentcli.PolicyPath())
	cfg, ok := pol.FindAgentConfig(customID)
	if !ok || cfg.Name != "Custom Tool v2" || cfg.BinaryPath != bin2 || cfg.CustomMode != agentcli.CustomModePromptFlag {
		t.Fatalf("custom CLI edit did not persist fields: ok=%v cfg=%+v", ok, cfg)
	}
	if !reflect.DeepEqual(cfg.PromptArgs, []string{"-p", "{{prompt}}", "--cfg", `C:\Tools\cfg.json`}) ||
		!reflect.DeepEqual(cfg.PTYArgs, []string{"--repl"}) ||
		!reflect.DeepEqual(cfg.ExtraArgs, []string{"--trace"}) {
		t.Fatalf("unexpected saved custom args: prompt=%#v pty=%#v extra=%#v", cfg.PromptArgs, cfg.PTYArgs, cfg.ExtraArgs)
	}
}

func TestAgentCR2CancelledTurnHistoryValidationAndKitOverlayEscape(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	// D-13: AgentEventTurnDone with Status="cancelled" settles running tools to "error", sets Cancelled status, increments chatScrollSeq.
	_, cs, drain := newAgentStep2Session(t)
	cs.agent.sendFn = func(protocol.AgentMessage) error { return nil }
	catWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "claude",
			DefaultCwd:     "/allowed/repo",
			AllowedRoots:   []string{"/allowed/repo"},
			CanManageRoots: true,
			Agents: []protocol.AgentDescriptor{
				{ID: "claude", Name: "Claude", Available: true, SupportsStream: true, SupportsPty: true},
				{ID: "codex", Name: "Codex", Available: true, SupportsStream: true, SupportsPty: true},
			},
			RecentSessions: []protocol.AgentHistoryItem{
				{AgentID: "claude", Cwd: "/allowed/repo", ConversationID: "same-id", Title: "Claude Conv"},
				{AgentID: "codex", Cwd: "/allowed/repo", ConversationID: "same-id", Title: "Codex Conv"},
				{AgentID: "claude", Cwd: "/outside/secret", ConversationID: "conv-outside", Title: "Outside Conv"},
			},
		},
	})
	cs.handleAgentMessage(catWire)
	drain()

	cs.setAgentDraft("run")
	cs.sendAgentPrompt()
	cs.agent.mu.Lock()
	runID := cs.agent.activeRunID
	cs.agent.mu.Unlock()
	cs.handleAgentStreamEvent(runID, &protocol.AgentStreamEvent{Kind: protocol.AgentEventToolStart, ToolID: "t1", ToolName: "bash"})
	cs.agent.mu.Lock()
	seqBefore := cs.agent.chatScrollSeq
	cs.agent.mu.Unlock()
	cs.handleAgentStreamEvent(runID, &protocol.AgentStreamEvent{Kind: protocol.AgentEventTurnDone, Status: "cancelled"})
	drain()

	cs.agent.mu.Lock()
	seqAfter := cs.agent.chatScrollSeq
	cs.agent.mu.Unlock()
	if seqAfter <= seqBefore {
		t.Fatalf("expected chatScrollSeq to increment on turn_done, before=%d after=%d", seqBefore, seqAfter)
	}
	snap := cs.agentSnapshot()
	lastMsg := snap.Messages[len(snap.Messages)-1]
	if lastMsg.StatusText != "Cancelled" || len(lastMsg.Tools) != 1 || lastMsg.Tools[0].Status != "error" {
		t.Fatalf("cancelled turn_done must settle tool to error & set Cancelled status; msg=%+v", lastMsg)
	}

	// D-9: selectAgentHistoryFor disambiguates (agentID, convID) AND rejects unauthorized cwd.
	cs.selectAgentHistoryFor("codex", "same-id")
	if got := cs.agentSnapshot(); got.SelectedAgentID != "codex" || got.ConversationID != "same-id" {
		t.Fatalf("selectAgentHistoryFor(codex, same-id) = agent=%q conv=%q", got.SelectedAgentID, got.ConversationID)
	}
	cs.selectAgentHistoryFor("claude", "conv-outside")
	if got := cs.agentSnapshot(); !strings.Contains(got.ErrorText, "/outside/secret") || got.RemoteRootDraft != "/outside/secret" {
		t.Fatalf("unauthorized history cwd must surface error and prefill remoteRootDraft; got err=%q draft=%q", got.ErrorText, got.RemoteRootDraft)
	}

	// D-18: kit.ModalOverlay (dismissible) and kit.SideDrawerOverlay dismiss on ui.KeyEscape; non-dismissible ignores Escape.
	tok := styles.Resolve(true, false)
	modalDismissed := false
	ttModal := ui.NewTester(func(c *ui.Context) {
		kit.OverlayHost(c, func() {
			if !modalDismissed {
				kit.ModalOverlay(c, tok, "Test Modal", true, func() { modalDismissed = true }, func() {
					ui.Text(c, "Body")
				})
			}
		})
	}, 800, 600)
	ttModal.Key(0, ui.KeyEscape)
	ttModal.Frame()
	if !modalDismissed {
		t.Fatal("dismissible kit.ModalOverlay must dismiss on Escape")
	}

	lockedDismissed := false
	ttLocked := ui.NewTester(func(c *ui.Context) {
		kit.OverlayHost(c, func() {
			kit.ModalOverlay(c, tok, "Approval Modal", false, func() { lockedDismissed = true }, func() {
				ui.Text(c, "Approval")
			})
		})
	}, 800, 600)
	ttLocked.Key(0, ui.KeyEscape)
	ttLocked.Frame()
	if lockedDismissed {
		t.Fatal("non-dismissible kit.ModalOverlay must NOT dismiss on Escape")
	}

	drawerClosed := false
	ttDrawer := ui.NewTester(func(c *ui.Context) {
		kit.OverlayHost(c, func() {
			if !drawerClosed {
				kit.SideDrawerOverlay(c, tok, "Test Drawer", 360, func() { drawerClosed = true }, func() {
					ui.Text(c, "Drawer Body")
				})
			}
		})
	}, 800, 600)
	ttDrawer.Key(0, ui.KeyEscape)
	ttDrawer.Frame()
	if !drawerClosed {
		t.Fatal("kit.SideDrawerOverlay must close on Escape")
	}
}

func TestAgentCR2DirectoryPickerAuthorizeCorrelationAndBrowseError(t *testing.T) {
	_, cs, drain := newAgentStep2Session(t)
	var sent []protocol.AgentMessage
	cs.agent.sendFn = func(msg protocol.AgentMessage) error {
		sent = append(sent, msg)
		return nil
	}
	catWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "claude",
			DefaultCwd:     "/Users/dev/app",
			AllowedRoots:   []string{"/Users/dev/app"},
			CanManageRoots: true,
			Agents:         []protocol.AgentDescriptor{{ID: "claude", Name: "Claude", Available: true, SupportsStream: true, SupportsPty: true}},
		},
	})
	cs.handleAgentMessage(catWire)
	drain()

	// D-10: Authorize ~/app correlates by RequestID and clears pendingAuthorizeCwd even when already authorized.
	cs.authorizeAgentRoot("~/app")
	var addReqID string
	for _, m := range sent {
		if m.Type == protocol.AgentMsgAddRoot {
			addReqID = m.RequestID
		}
	}
	if addReqID == "" {
		t.Fatal("expected AgentMsgAddRoot with RequestID")
	}
	respWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:      protocol.AgentMsgCatalog,
		RequestID: addReqID,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "claude",
			DefaultCwd:     "/Users/dev/app",
			AllowedRoots:   []string{"/Users/dev/app"},
			CanManageRoots: true,
			Agents:         []protocol.AgentDescriptor{{ID: "claude", Name: "Claude", Available: true, SupportsStream: true, SupportsPty: true}},
		},
	})
	cs.handleAgentMessage(respWire)
	drain()
	cs.agent.mu.Lock()
	pending := cs.agent.pendingAuthorizeCwd
	pendingReq := cs.agent.pendingAuthorizeReqID
	cs.agent.mu.Unlock()
	if pending != "" || pendingReq != "" {
		t.Fatalf("expected pendingAuthorize cleared on correlated catalog refresh; pending=%q req=%q", pending, pendingReq)
	}

	// D-10: browseAgentSubdirs clears stale dirEntries when browseDir changes and surfaces send errors.
	cs.agent.mu.Lock()
	cs.agent.browseDir = "/Users/dev/app"
	cs.agent.dirEntries = []protocol.AgentDirEntry{{Name: "stale", Path: "/Users/dev/app/stale"}}
	cs.agent.sendFn = func(protocol.AgentMessage) error { return context.DeadlineExceeded }
	cs.agent.mu.Unlock()
	cs.browseAgentSubdirs("/Users/dev/app/sub")
	drain()
	snap := cs.agentSnapshot()
	if len(snap.DirEntries) != 0 || snap.ErrorText == "" {
		t.Fatalf("browseAgentSubdirs must clear stale entries and surface send error; entries=%+v err=%q", snap.DirEntries, snap.ErrorText)
	}

	// Check uibridge caret/cursor helpers don't panic and compute valid coordinates.
	r := uibridge.ComputeTerminalCaretRect(3, 5, &ui.ScrollState{Y: 10, MaxY: 100}, 12, 12, 13, 1.45)
	if r.W <= 0 || r.H <= 0 || r.X <= 12 {
		t.Fatalf("unexpected ComputeTerminalCaretRect: %+v", r)
	}
	rendered := uibridge.RenderTerminalLinesWithCursor([]string{"$ echo hi"}, 0, 9, true)
	if !strings.Contains(rendered, "█") {
		t.Fatalf("expected cursor block in rendered output, got %q", rendered)
	}
}

func TestAgentCR2PtyClickFocusToolbarAndTopBarHistoryInPtyMode(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a, cs, drain := newAgentStep2Session(t)
	var mu sync.Mutex
	var ptyInputs [][]byte
	cs.agent.sendFn = func(msg protocol.AgentMessage) error {
		if msg.Type == protocol.AgentMsgPtyInput {
			raw, _ := protocol.DecodeAgentPtyData(msg.Data)
			mu.Lock()
			ptyInputs = append(ptyInputs, raw)
			mu.Unlock()
		}
		return nil
	}
	a.session = cs

	catWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "claude",
			DefaultCwd:     "/repo",
			AllowedRoots:   []string{"/repo"},
			Agents:         []protocol.AgentDescriptor{{ID: "claude", Name: "Claude Code", Available: true, SupportsStream: true, SupportsPty: true}},
			RecentSessions: []protocol.AgentHistoryItem{{AgentID: "claude", Cwd: "/repo", ConversationID: "c1", Title: "Prev Chat"}},
		},
	})
	cs.handleAgentMessage(catWire)
	cs.switchAgentViewMode(1)
	cs.agent.mu.Lock()
	openReqID := cs.agent.ptyActiveRequestID
	cs.agent.statusBanner = "Resuming session: Prev Chat"
	cs.agent.mu.Unlock()

	readyWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:      protocol.AgentMsgPtyReady,
		RequestID: openReqID,
		Cols:      80,
		Rows:      24,
	})
	outWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:      protocol.AgentMsgPtyOutput,
		RequestID: openReqID,
		Data:      protocol.EncodeAgentPtyData([]byte("claude> ready_prompt\r\n")),
	})
	cs.handleAgentMessage(readyWire)
	cs.handleAgentMessage(outWire)
	drain()

	// N4 PTY view at narrow 760px: StatusBanner visible, Restart Agent & Back to Chat visible, History & New Chat accessible in top bar.
	a.accountPrefs.ThemePreset = PresetIDN4
	tt := ui.NewTester(func(c *ui.Context) {
		drain()
		a.renderN4SessionView(c)
	}, 760, 620)
	for _, want := range []string{"Resuming session: Prev Chat", "Restart Agent", "Back to Chat", "Copy", "ready_prompt"} {
		if !tt.HasText(want) {
			t.Fatalf("N4 narrow PTY view missing %q; texts=%v", want, tt.Texts())
		}
	}
	if _, ok := tt.Find("History"); !ok {
		t.Fatal("N4 top bar must expose History button in PTY mode")
	}
	if _, ok := tt.Find("New Chat"); !ok {
		t.Fatal("N4 top bar must expose New Chat button in PTY mode")
	}

	// D-1: Clicking PTY output text focuses ptyScroll (not stolen by .Selectable() ui.Text or draft AutoFocus)
	// and typing delivers raw bytes directly to AgentMsgPtyInput!
	r, ok := tt.Find("claude> ready_prompt\n█")
	if !ok {
		t.Fatalf("could not locate PTY output rect; texts=%v", tt.Texts())
	}
	tt.ClickAt(r.X+10, r.Y+5)
	tt.Type("hi")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	mu.Lock()
	var combined strings.Builder
	for _, b := range ptyInputs {
		combined.Write(b)
	}
	gotTyped := combined.String()
	mu.Unlock()
	if !strings.Contains(gotTyped, "hi\r") {
		t.Fatalf("typing after clicking PTY output must reach AgentMsgPtyInput; got %q", gotTyped)
	}

	// Classic PTY view also exposes History & New Chat in top bar and handles direct click-to-focus.
	a.accountPrefs.ThemePreset = "12t"
	ttClassic := ui.NewTester(func(c *ui.Context) {
		drain()
		a.sessionView(c)
	}, 1024, 640)
	for _, want := range []string{"History", "New Chat", "Copy", "Restart Agent", "Back to Chat"} {
		if !ttClassic.HasText(want) {
			t.Fatalf("Classic PTY view missing %q; texts=%v", want, ttClassic.Texts())
		}
	}
}
