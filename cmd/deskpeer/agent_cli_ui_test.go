package main

import (
	"context"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	uin4 "syngnat.top/deskpeer/cmd/deskpeer/ui_n4"
	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func makeTestAppWithUpdateQueue(t *testing.T, appearance int) (*app, func()) {
	t.Helper()
	a := newSettingsTestApp(appearance)
	t.Cleanup(func() { a.quitting.Store(true) })
	var mu sync.Mutex
	var pending []func()
	a.updateFn = func(fn func()) {
		mu.Lock()
		pending = append(pending, fn)
		mu.Unlock()
	}
	drain := func() {
		for {
			mu.Lock()
			batch := pending
			pending = nil
			mu.Unlock()
			if len(batch) == 0 {
				return
			}
			for _, fn := range batch {
				fn()
			}
		}
	}
	return a, drain
}

func sampleDetectedAgentsForTest() []agentcli.DetectedAgent {
	return []agentcli.DetectedAgent{
		{
			ID:             agentcli.KindAgy,
			Name:           "Antigravity CLI",
			Kind:           agentcli.KindAgy,
			BinaryPath:     "/Users/dev/.antigravity/bin/agy",
			Version:        "v1.4.2",
			Available:      true,
			Enabled:        true,
			SupportsStream: true,
			SupportsPTY:    true,
			Modes:          []string{"accept-edits", "plan", "auto"},
			DefaultMode:    "accept-edits",
		},
		{
			ID:             agentcli.KindCodex,
			Name:           "OpenAI Codex CLI",
			Kind:           agentcli.KindCodex,
			BinaryPath:     "/opt/homebrew/bin/codex",
			Version:        "v0.29.0",
			Available:      true,
			Enabled:        true,
			SupportsStream: true,
			SupportsPTY:    true,
		},
		{
			ID:             agentcli.KindClaude,
			Name:           "Claude Code CLI",
			Kind:           agentcli.KindClaude,
			Available:      false,
			Enabled:        false,
			SupportsStream: true,
			SupportsPTY:    true,
		},
	}
}

func TestAgentCLIHostSettingsCardClassicAndN4(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	policyPath := filepath.Join(t.TempDir(), "agent-cli-policy.json")
	t.Setenv("DESKPEER_AGENT_CLI_POLICY_PATH", policyPath)
	workDir := t.TempDir()
	customBin := filepath.Join(t.TempDir(), "my-custom-agent")

	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	st := a.ensureAgentCLISettingsState()
	st.detected = sampleDetectedAgentsForTest()
	st.detectedOnce = true
	st.detectFn = func(_ context.Context, pol agentcli.Policy, _ bool) []agentcli.DetectedAgent {
		out := sampleDetectedAgentsForTest()
		for i := range out {
			if cfg, ok := pol.FindAgentConfig(out[i].ID); ok {
				out[i].Enabled = cfg.Enabled
			}
		}
		for _, cfg := range pol.Agents {
			if cfg.Kind == agentcli.KindCustom {
				out = append(out, agentcli.DetectedAgent{
					ID:          cfg.ID,
					Name:        cfg.Name,
					Kind:        cfg.Kind,
					BinaryPath:  cfg.BinaryPath,
					Available:   true,
					Enabled:     cfg.Enabled,
					SupportsPTY: true,
					Custom:      true,
					CustomMode:  cfg.CustomMode,
				})
			}
		}
		return out
	}
	st.pickDirFn = func() ([]string, error) {
		return []string{workDir}, nil
	}

	// 1. N4 Security Panel must NOT show the removed Remote Agent CLI configuration card.
	a.accountPrefs.ThemePreset = PresetIDN4
	a.activeNav = navSettings
	a.settingsCategory = settingsCatSecurity
	view := func(c *ui.Context) {
		drain()
		a.view(c)
	}
	ttN4 := ui.NewTester(view, 1280, 1500)
	for _, forbidden := range []string{"Remote AI Agent", "Enable Remote AI Agent", "Remote Agent CLI", "Enable Remote Agent CLI"} {
		if ttN4.HasText(forbidden) {
			t.Fatalf("N4 Security & Host settings must not render %q; texts=%v", forbidden, ttN4.Texts())
		}
	}

	// 2. Classic 12T Security Panel also omits Remote AI Agent configuration card.
	a.accountPrefs.ThemePreset = "12t"
	a.appearance = appearanceDark
	ttClassic := ui.NewTester(view, 1280, 1600)
	for _, forbidden := range []string{"Remote AI Agent", "Enable Remote AI Agent", "Remote Agent CLI", "Enable Remote Agent CLI"} {
		if ttClassic.HasText(forbidden) {
			t.Fatalf("12T Security & Host settings must not render %q; texts=%v", forbidden, ttClassic.Texts())
		}
	}

	// 3. Underlying host policy defaults to enabled and still supports programmatic mutation.
	pol, err := agentcli.LoadPolicy(policyPath)
	if err != nil || !pol.Enabled {
		t.Fatalf("expected default policy Enabled=true, got pol=%+v err=%v", pol, err)
	}
	act := a.buildBridgeAgentCLISettingsActions()
	act.SetAllowExternalGuest(true)
	act.SetDraftRootPath(workDir)
	act.AddDraftRootPath()
	act.SetDraftName("Local Helper")
	act.SetDraftBinary(customBin)
	act.AddCustomAgent()
	drain()
	pol, err = agentcli.LoadPolicy(policyPath)
	if err != nil || !pol.AllowExternalGuest || len(pol.AllowedRoots) != 1 {
		t.Fatalf("expected persisted policy updates, got pol=%+v err=%v", pol, err)
	}
	if _, ok := pol.FindAgentConfig("local-helper"); !ok {
		t.Fatalf("expected custom CLI 'local-helper' persisted in policy, got %+v", pol.Agents)
	}
}

func TestAgentCLIConnectionModeSelectionClassicAndN4(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a, _ := makeTestAppWithUpdateQueue(t, appearanceLight)
	a.devices = sampleN4Devices()
	a.selected = "dev-mac-1"
	a.signalOnline = true
	a.signalRTTMs = 12

	// 1. N4 Carousel mode selection
	a.accountPrefs.ThemePreset = PresetIDN4
	a.activeNav = navWorkspace
	a.fleetListView = false
	ttCarousel := ui.NewTester(a.view, 1280, 800)
	if !ttCarousel.HasText("Remote Desktop") || !ttCarousel.HasText("AI Agent") {
		t.Fatalf("expected Remote Desktop | AI Agent selector in N4 carousel; texts=%v", ttCarousel.Texts())
	}
	if err := ttCarousel.Click("AI Agent"); err != nil {
		t.Fatalf("click AI Agent in N4 carousel: %v", err)
	}
	if a.connectSessionKind != 1 {
		t.Fatalf("connectSessionKind = %d, want 1", a.connectSessionKind)
	}
	if !ttCarousel.HasText("Connect AI Agent") {
		t.Fatal("expected CTA label to switch to Connect AI Agent")
	}

	// 2. N4 List inspector keeps selection synced
	a.fleetListView = true
	a.activeNav = navFleet
	ttList := ui.NewTester(a.view, 1280, 800)
	if !ttList.HasText("Connect AI Agent") {
		t.Fatal("expected N4 list inspector to reflect AI Agent selection")
	}
	if err := ttList.Click("Remote Desktop"); err != nil {
		t.Fatalf("click Remote Desktop in N4 list inspector: %v", err)
	}
	if a.connectSessionKind != 0 {
		t.Fatalf("connectSessionKind = %d, want 0", a.connectSessionKind)
	}

	// 3. 12T Workbench mode selection (My Devices is dedicated to device maintenance)
	a.accountPrefs.ThemePreset = "12t"
	a.activeNav = navWorkspace
	ttClassic := ui.NewTester(a.view, 1280, 800)
	if err := ttClassic.Click("AI Agent"); err != nil {
		t.Fatalf("click AI Agent in 12T workbench: %v", err)
	}
	if a.connectSessionKind != 1 || !ttClassic.HasText("Connect AI Agent") {
		t.Fatalf("expected 12T workbench connectSessionKind=1 and Connect AI Agent button")
	}

	// 4. Verify request payload & video transceiver skip for Agent CLI mode
	cs := &controllerSession{app: a, targetName: "Studio MacBook Pro"}
	req := protocol.SessionRequestPayload{
		Mode:        protocol.SessionModeTrusted,
		VideoCodecs: desktopVideoCodecs(),
		VideoCodec:  protocol.VideoCodecAuto,
	}
	cs.applySessionKindToRequest(a.selectedSessionKind(), &req)
	if req.SessionKind != protocol.SessionKindAgent {
		t.Fatalf("req.SessionKind = %q, want %q", req.SessionKind, protocol.SessionKindAgent)
	}
	if len(req.VideoCodecs) != 0 || req.VideoCodec != "" {
		t.Fatalf("expected agent session request to omit video codecs, got codecs=%v codec=%q", req.VideoCodecs, req.VideoCodec)
	}
	if req.RequestedPermissions == nil || !req.RequestedPermissions.AgentCLI || req.RequestedPermissions.Screen || req.RequestedPermissions.Terminal {
		t.Fatalf("expected AgentOnlyPermissions, got %+v", req.RequestedPermissions)
	}
	if !cs.setupOfferVideoCodecs(nil) {
		t.Fatal("agent session must skip video recv transceiver setup without failing")
	}
	cs.applySessionAcceptPayload(protocol.SessionAcceptPayload{
		Accepted:    true,
		Headless:    true,
		SessionKind: protocol.SessionKindAgent,
	})
	if !cs.isAgentMode() || cs.isHeadlessMode() {
		t.Fatalf("agent accept with headless=true must keep agent mode and never enable free-shell headless mode (agent=%v headless=%v)", cs.isAgentMode(), cs.isHeadlessMode())
	}
}

func TestAgentSessionStreamingChatToolCardAndModeSwitchLayoutStability(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	a.accountPrefs.ThemePreset = PresetIDN4

	var sent []protocol.AgentMessage
	cs := &controllerSession{
		app:                    a,
		targetName:             "Studio MacBook Pro",
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
	}
	cs.mediaConnected.Store(true)
	cs.telemetry.RTTMs = 14.2
	cs.enableAgentMode()
	cs.agent.sendFn = func(msg protocol.AgentMessage) error {
		sent = append(sent, msg)
		return nil
	}

	catWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "agy",
			DefaultCwd:     "/Users/dev/WorkSpace/deskpeer",
			AllowedRoots:   []string{"/Users/dev/WorkSpace/deskpeer", "/Users/dev/Projects"},
			Agents: []protocol.AgentDescriptor{
				{
					ID: "agy", Name: "Antigravity CLI", Kind: "agy", Version: "v1.4.2",
					Available: true, SupportsStream: true, SupportsPty: true,
					Modes: []string{"accept-edits", "plan", "auto"}, DefaultMode: "accept-edits",
				},
				{
					ID: "codex", Name: "OpenAI Codex CLI", Kind: "codex", Version: "v0.29.0",
					Available: true, SupportsStream: true, SupportsPty: true,
				},
			},
			RecentSessions: []protocol.AgentHistoryItem{
				{
					AgentID: "agy", Cwd: "/Users/dev/WorkSpace/deskpeer",
					ConversationID: "conv-prev-1", Title: "Audit WebRTC ICE candidate priority",
					UpdatedAt: time.Now().Add(-20 * time.Minute).Unix(),
				},
			},
		},
	})
	cs.handleAgentMessage(catWire)
	if !cs.isAgentReady() {
		t.Fatal("expected agent session ready after catalog")
	}
	if stage := buildSessionStageStatus(cs, "", ""); stage.Visible {
		t.Fatalf("expected waiting overlay hidden once catalog received, got %+v", stage)
	}

	// Send a prompt and feed realistic streaming events
	cs.setAgentDraft("Explain the session_agent data flow and verify tests.")
	cs.sendAgentPrompt()
	if len(sent) == 0 || sent[len(sent)-1].Type != protocol.AgentMsgRun {
		t.Fatalf("expected outbound AgentMsgRun, got %+v", sent)
	}
	runID := sent[len(sent)-1].RunID

	okTrue := true
	events := []protocol.AgentStreamEvent{
		{Kind: protocol.AgentEventSessionInit, ConversationID: "conv-42", Model: "gemini-2.5-pro"},
		{Kind: protocol.AgentEventThinkingDelta, Text: "Checking protocol framing and DataChannel bindings."},
		{Kind: protocol.AgentEventToolStart, ToolID: "t1", ToolName: "read_file", ToolSummary: "cmd/deskpeer/session_agent.go"},
		{Kind: protocol.AgentEventToolEnd, ToolID: "t1", ToolName: "read_file", ToolOutput: "func bindAgentChannel() {\n\tdc.OnMessage(handleAgentMessage)\n}", ToolSuccess: &okTrue},
		{Kind: protocol.AgentEventTextDelta, Text: "The controller binds `DataChannelAgent` without adding video transceivers:\n```go\nif cs.isAgentMode() { return true }\n```"},
		{Kind: protocol.AgentEventTurnDone, ConversationID: "conv-42", Model: "gemini-2.5-pro", DurationMs: 1420, InputTokens: 320, OutputTokens: 180},
	}
	for _, ev := range events {
		e := ev
		wire, err := protocol.MarshalAgentMessage(protocol.AgentMessage{
			Type:  protocol.AgentMsgEvent,
			RunID: runID,
			Event: &e,
		})
		if err != nil {
			t.Fatalf("marshal event %s: %v", e.Kind, err)
		}
		cs.handleAgentMessage(wire)
	}
	drain()

	a.session = cs
	viewN4 := func(c *ui.Context) {
		drain()
		a.renderN4SessionView(c)
	}
	tt := ui.NewTester(viewN4, 1280, 800)

	for _, want := range []string{"Studio MacBook Pro", "Antigravity CLI", "Chat Stream", "Raw CLI Terminal", "read_file", "Analyzed", "gemini-2.5-pro"} {
		if !tt.HasText(want) {
			t.Fatalf("N4 agent chat missing %q; texts=%v", want, tt.Texts())
		}
	}
	if tt.HasText("Tool output") {
		t.Fatal("tool card output should start collapsed")
	}

	// Expand tool card & thinking block
	if err := tt.Click("read_file"); err != nil {
		t.Fatalf("click tool card read_file: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	if !tt.HasText("Tool output") || !tt.HasText("bindAgentChannel") {
		t.Fatalf("expected expanded tool output after clicking tool card; texts=%v", tt.Texts())
	}

	if err := tt.Click("Thinking"); err != nil {
		t.Fatalf("click Thinking toggle: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	if !tt.HasText("Checking protocol framing") {
		t.Fatal("expected Thinking body visible after toggle")
	}

	// L-028 Layout Stability Check: top bar anchors must NOT move during Chat <-> PTY switches
	anchorY := func(label string) float32 {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("anchor %q not found", label)
		}
		return r.Y
	}
	baseChatY := anchorY("Chat Stream")
	basePtyY := anchorY("Raw CLI Terminal")
	baseDiscY := anchorY("Disconnect")

	if err := tt.Click("Raw CLI Terminal"); err != nil {
		t.Fatalf("click Raw CLI Terminal: %v", err)
	}
	// Verify pty_open forwarded conversation_id="conv-42"
	foundPtyOpen := false
	for _, m := range sent {
		if m.Type == protocol.AgentMsgPtyOpen && m.ConversationID == "conv-42" && m.AgentID == "agy" {
			foundPtyOpen = true
			break
		}
	}
	if !foundPtyOpen {
		t.Fatalf("expected AgentMsgPtyOpen carrying conversation_id=conv-42, got %+v", sent)
	}

	for frame := 0; frame <= 35; frame++ {
		for lbl, wantY := range map[string]float32{"Chat Stream": baseChatY, "Raw CLI Terminal": basePtyY, "Disconnect": baseDiscY} {
			if got := anchorY(lbl); got < wantY-0.5 || got > wantY+0.5 {
				t.Fatalf("L-028 violation switching to PTY: %q moved from %.1f to %.1f at frame %d", lbl, wantY, got, frame)
			}
		}
		tt.Advance(16 * time.Millisecond)
	}

	// Feed PTY output and verify terminal stage renders + Back to Chat switches cleanly
	ptyOutWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgPtyOutput,
		Data: protocol.EncodeAgentPtyData([]byte("\x1b[32magy>\x1b[0m session conv-42 resumed\r\n")),
	})
	cs.handleAgentMessage(ptyOutWire)
	drain()
	tt.Frame()
	if !tt.HasText("session conv-42 resumed") || !tt.HasText("Restart Agent") || !tt.HasText("Back to Chat") {
		t.Fatalf("expected PTY output and controls; texts=%v", tt.Texts())
	}

	if err := tt.Click("Back to Chat"); err != nil {
		t.Fatalf("click Back to Chat: %v", err)
	}
	for frame := 0; frame <= 35; frame++ {
		for lbl, wantY := range map[string]float32{"Chat Stream": baseChatY, "Raw CLI Terminal": basePtyY, "Disconnect": baseDiscY} {
			if got := anchorY(lbl); got < wantY-0.5 || got > wantY+0.5 {
				t.Fatalf("L-028 violation returning to Chat: %q moved from %.1f to %.1f at frame %d", lbl, wantY, got, frame)
			}
		}
		tt.Advance(16 * time.Millisecond)
	}
	if !tt.HasText("read_file") {
		t.Fatal("expected chat timeline restored after Back to Chat")
	}

	// Classic 12T Agent Session rendering check
	a.accountPrefs.ThemePreset = "12t"
	ttClassic := ui.NewTester(func(c *ui.Context) {
		drain()
		a.sessionView(c)
	}, 1280, 800)
	for _, want := range []string{"AI Agent", "Antigravity CLI", "read_file", "Chat Stream", "Raw CLI Terminal"} {
		if !ttClassic.HasText(want) {
			t.Fatalf("Classic agent session missing %q", want)
		}
	}
	if ttClassic.HasText("Display") {
		t.Fatal("Classic agent session toolbar should hide Desktop Display button")
	}
}

func TestAgentErrorPathsSettleRunningToolCards(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)
	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	cs := &controllerSession{
		app:                    a,
		targetName:             "Build Host",
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
	}
	cs.enableAgentMode()
	as := cs.agent
	as.sendFn = func(msg protocol.AgentMessage) error { return nil }
	catWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "claude",
			DefaultCwd:     "/workspace",
			AllowedRoots:   []string{"/workspace"},
			Agents: []protocol.AgentDescriptor{
				{ID: "claude", Name: "Claude Code", Kind: "claude", Available: true, SupportsStream: true},
			},
		},
	})
	cs.handleAgentMessage(catWire)
	drain()

	// Case 1: AgentEventError settles running tool card to "error" without turn_done
	as.mu.Lock()
	as.activeRunID = "run-ev-err"
	as.mu.Unlock()
	evStart, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:  protocol.AgentMsgEvent,
		RunID: "run-ev-err",
		Event: &protocol.AgentStreamEvent{Kind: protocol.AgentEventToolStart, ToolID: "t1", ToolName: "bash"},
	})
	evErr, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:  protocol.AgentMsgEvent,
		RunID: "run-ev-err",
		Event: &protocol.AgentStreamEvent{Kind: protocol.AgentEventError, Error: "command timed out"},
	})
	cs.handleAgentMessage(evStart)
	cs.handleAgentMessage(evErr)
	drain()

	as.mu.Lock()
	m1 := as.findMessageByRunLocked("run-ev-err")
	if m1 == nil || len(m1.tools) != 1 || m1.tools[0].status != "error" || m1.streaming || as.activeRunID != "" {
		as.mu.Unlock()
		t.Fatalf("AgentEventError did not settle running tool: msg=%+v activeRunID=%q", m1, as.activeRunID)
	}
	as.mu.Unlock()

	// Case 2: AgentMsgError settles running tool card to "error" without turn_done
	as.mu.Lock()
	as.activeRunID = "run-msg-err"
	as.mu.Unlock()
	evStart2, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:  protocol.AgentMsgEvent,
		RunID: "run-msg-err",
		Event: &protocol.AgentStreamEvent{Kind: protocol.AgentEventToolStart, ToolID: "t2", ToolName: "read_file"},
	})
	msgErr, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:  protocol.AgentMsgError,
		RunID: "run-msg-err",
		Error: "agent process crashed",
	})
	cs.handleAgentMessage(evStart2)
	cs.handleAgentMessage(msgErr)
	drain()

	as.mu.Lock()
	m2 := as.findMessageByRunLocked("run-msg-err")
	if m2 == nil || len(m2.tools) != 1 || m2.tools[0].status != "error" || m2.streaming || as.activeRunID != "" {
		as.mu.Unlock()
		t.Fatalf("AgentMsgError did not settle running tool: msg=%+v activeRunID=%q", m2, as.activeRunID)
	}
	as.mu.Unlock()
}

func TestDumpN4AgentCLIScreenshots(t *testing.T) {
	dumpDir := strings.TrimSpace(os.Getenv("DESKPEER_DUMP_AGENT_PNG_DIR"))
	if dumpDir == "" {
		t.Skip("set DESKPEER_DUMP_AGENT_PNG_DIR to export N4 Agent CLI preview PNGs")
	}
	setupSettingsTestLocale(t, "zh-Hans")
	isolateThemeHooksForTest(t)

	savePNG := func(name string, view func(*ui.Context), w, h int) {
		img := ui.Render(view, w, h, 2)
		if img == nil || img.Bounds().Dx() == 0 || img.Bounds().Dy() == 0 {
			t.Fatalf("empty N4 render for %s", name)
		}
		_ = os.MkdirAll(dumpDir, 0o755)
		outPath := filepath.Join(dumpDir, name+".png")
		f, err := os.Create(outPath)
		if err != nil {
			t.Fatalf("create %s: %v", outPath, err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatalf("encode %s: %v", outPath, err)
		}
	}

	// 1. N4 Host Settings — Remote Agent CLI card (1280x800, light theme, full main window)
	tok := styles.Resolve(false, false)
	stSettings := uibridge.AppState{
		Locale:            "zh-Hans",
		Version:           currentVersion(),
		Dark:              false,
		ActivePresetID:    PresetIDN4,
		SignedIn:          true,
		UserEmail:         "dev@deskpeer.top",
		TotalDeviceCount:  3,
		OnlineDeviceCount: 2,
		ActiveTab:         uibridge.TabSettings,
		Signal: uibridge.SignalTelemetry{
			ServerLabel:    "signal.syngnat.top",
			Online:         true,
			RTTMs:          14,
			TransportLabel: tr("P2P Direct"),
		},
		Settings: uibridge.SettingsState{
			Category:          3,
			IsDarwin:          true,
			Fingerprint:       "8749·C571·A02E·9F1B",
			UnattendedEnabled: true,
			AgentCLI: uibridge.AgentCLISettingsState{
				Enabled:            true,
				AllowExternalGuest: false,
				Agents: []uibridge.AgentCLISettingsItem{
					{ID: "agy", Name: "Antigravity CLI", Kind: "agy", BinaryPath: "/Users/dev/.antigravity/bin/agy", Version: "v1.4.2", Detected: true, Enabled: true, SupportsStream: true, SupportsPty: true},
					{ID: "codex", Name: "OpenAI Codex CLI", Kind: "codex", BinaryPath: "/opt/homebrew/bin/codex", Version: "v0.29.0", Detected: true, Enabled: true, SupportsStream: true, SupportsPty: true},
					{ID: "claude", Name: "Claude Code CLI", Kind: "claude", BinaryPath: "/opt/homebrew/bin/claude", Version: "v1.0.58", Detected: true, Enabled: false, SupportsStream: true, SupportsPty: true},
				},
				AllowedRoots: []string{
					"/Users/dev/Downloads/WorkSpace/deskpeer",
					"/Users/dev/Projects/services",
				},
				Status: trf("Detected %d AI Agent(s) on this device.", 3),
			},
		},
	}
	actSettings := uibridge.Actions{Tr: tr}.Safe()
	savePNG("n4_settings_agent_cli_light", func(c *ui.Context) {
		ui.Themed(c, styles.UITheme(tok, c.Preferences())).Fill().Background(tok.ColorCanvasBG).Children(func() {
			uin4.RenderMainWindowAgentCLIPreview(c, stSettings, actSettings)
		})
	}, 1280, 800)

	// 2. N4 Agent Chat Session Window (1280x800, light theme)
	stSession := uibridge.SessionState{
		Dark:       false,
		DeviceName: "Studio MacBook Pro",
		Connected:  true,
		Diagnostics: uibridge.SessionDiagnosticsState{
			RTTMs:     14,
			PathLabel: "P2P",
		},
		Agent: uibridge.AgentSessionState{
			Active:          true,
			Ready:           true,
			ViewMode:        0,
			SelectedAgentID: "agy",
			SelectedMode:    "accept-edits",
			CurrentCwd:      "/Users/dev/Downloads/WorkSpace/deskpeer",
			AllowedRoots:    []string{"/Users/dev/Downloads/WorkSpace/deskpeer", "/Users/dev/Projects/services"},
			ConversationID:  "conv-8841",
			Agents: []uibridge.AgentOption{
				{ID: "agy", Name: "Antigravity CLI", Kind: "agy", Version: "v1.4.2", Available: true, SupportsStream: true, SupportsPty: true, Modes: []string{"accept-edits", "plan", "auto"}, DefaultMode: "accept-edits"},
				{ID: "codex", Name: "OpenAI Codex CLI", Kind: "codex", Version: "v0.29.0", Available: true, SupportsStream: true, SupportsPty: true},
				{ID: "claude", Name: "Claude Code CLI", Kind: "claude", Version: "v1.0.58", Available: true, SupportsStream: true, SupportsPty: true},
			},
			RecentSessions: []uibridge.AgentHistoryOption{
				{AgentID: "agy", Cwd: "/Users/dev/Downloads/WorkSpace/deskpeer", ConversationID: "conv-8841", Title: "Audit WebRTC ICE & Agent CLI isolation", UpdatedLabel: "12-06 10:30"},
			},
			Messages: []uibridge.AgentChatMessageState{
				{
					ID:   "u-1",
					Role: "user",
					Text: "请检查 internal/agentcli 的工作目录隔离边界，并确认软链接逃逸已经被阻断。",
				},
				{
					ID:       "a-1",
					Role:     "assistant",
					Thinking: "Checking ValidateWorkspaceDir in internal/agentcli/policy.go and symlink resolution tests.",
					Tools: []uibridge.AgentToolCardState{
						{
							ID:       "t-1",
							Name:     "read_file",
							Summary:  "internal/agentcli/policy.go",
							Output:   "realRoot, err := filepath.EvalSymlinks(root)\nrealTarget, err := filepath.EvalSymlinks(target)",
							Status:   "success",
							Expanded: true,
						},
						{
							ID:      "t-2",
							Name:    "run_command",
							Summary: "go test -race -count=1 ./internal/agentcli",
							Status:  "success",
						},
					},
					Text:         "已完成审计：`ValidateWorkspaceDir` 对允许根目录与目标路径均执行了 `filepath.Clean` + `filepath.EvalSymlinks`，彻底阻断 `../` 与软链接逃逸。\n```go\nrel, err := filepath.Rel(realRoot, realTarget)\nif err != nil || rel == \"..\" || strings.HasPrefix(rel, \"..\"+string(os.PathSeparator)) {\n    return \"\", ErrWorkspaceNotAllowed\n}\n```",
					Model:        "gemini-2.5-pro",
					DurationMs:   1480,
					InputTokens:  412,
					OutputTokens: 218,
				},
			},
		},
	}
	savePNG("n4_agent_chat_session_light", func(c *ui.Context) {
		uin4.RenderSessionWindow(c, stSession, uibridge.SessionActions{Tr: tr}, nil)
	}, 1280, 800)
}

func TestAgentStaleRunEventsDiscardedAcrossSwitchesAndNewChat(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)
	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	cs := &controllerSession{
		app:                    a,
		targetName:             "Build Host",
		agent:                  newSessionAgentStateForKind(protocol.SessionKindAgent),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
	}
	var sent []protocol.AgentMessage
	cs.agent.sendFn = func(msg protocol.AgentMessage) error {
		sent = append(sent, msg)
		return nil
	}
	catWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "agy",
			DefaultCwd:     "/workspace/repo",
			AllowedRoots:   []string{"/workspace/repo", "/workspace/other"},
			Agents: []protocol.AgentDescriptor{
				{ID: "agy", Name: "Antigravity CLI", Kind: "agy", Available: true, SupportsStream: true, SupportsPty: true},
				{ID: "claude", Name: "Claude Code", Kind: "claude", Available: true, SupportsStream: true, SupportsPty: true},
			},
			RecentSessions: []protocol.AgentHistoryItem{
				{AgentID: "claude", Cwd: "/workspace/other", ConversationID: "conv-hist", Title: "History run"},
			},
		},
	})
	cs.handleAgentMessage(catWire)
	drain()

	// Start run 1
	cs.setAgentDraft("Explain architecture")
	cs.sendAgentPrompt()
	drain()
	st := cs.agentSnapshot()
	if !st.Running || len(sent) == 0 || sent[len(sent)-1].Type != protocol.AgentMsgRun {
		t.Fatalf("expected active run after sendAgentPrompt; running=%v sent=%+v", st.Running, sent)
	}
	run1 := sent[len(sent)-1].RunID

	// Click New Chat mid-run -> detaches run1 locally WITHOUT sending AgentMsgCancel
	cs.startNewAgentChat()
	drain()
	st = cs.agentSnapshot()
	if st.Running || len(st.Messages) != 0 || st.ConversationID != "" {
		t.Fatalf("expected clean state after New Chat; running=%v msgs=%d conv=%q", st.Running, len(st.Messages), st.ConversationID)
	}
	for _, m := range sent {
		if m.Type == protocol.AgentMsgCancel {
			t.Fatalf("New Chat mid-run must detach locally without sending AgentMsgCancel, got %+v", m)
		}
	}

	// Late in-flight events for detached run1 MUST NOT leak into New Chat view
	// (while session_init's conversation_id is still recorded in RecentSessions for Sidebar/History).
	for _, raw := range []protocol.AgentMessage{
		{Type: protocol.AgentMsgEvent, RunID: run1, Event: &protocol.AgentStreamEvent{Kind: protocol.AgentEventSessionInit, ConversationID: "conv-stale"}},
		{Type: protocol.AgentMsgEvent, RunID: run1, Event: &protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: "ghost response"}},
		{Type: protocol.AgentMsgEvent, RunID: run1, Event: &protocol.AgentStreamEvent{Kind: protocol.AgentEventTurnDone, ConversationID: "conv-stale"}},
		{Type: protocol.AgentMsgError, RunID: run1, Error: "stale error"},
	} {
		wire, _ := protocol.MarshalAgentMessage(raw)
		cs.handleAgentMessage(wire)
	}
	drain()
	st = cs.agentSnapshot()
	if len(st.Messages) != 0 || st.ConversationID != "" || st.Running || st.ErrorText != "" {
		t.Fatalf("stale events corrupted new chat: msgs=%d conv=%q running=%v err=%q", len(st.Messages), st.ConversationID, st.Running, st.ErrorText)
	}
	sawDetachedSessionInHistory := false
	for _, h := range st.RecentSessions {
		if h.ConversationID == "conv-stale" && h.AgentID == "agy" {
			sawDetachedSessionInHistory = true
			break
		}
	}
	if !sawDetachedSessionInHistory {
		t.Fatalf("expected detached brand-new chat conv-stale recorded in RecentSessions, got %+v", st.RecentSessions)
	}

	// Start run 2, switch agent mid-run -> detaches run 2 locally without cancelling
	cs.setAgentDraft("Inspect tests")
	cs.sendAgentPrompt()
	run2 := sent[len(sent)-1].RunID
	cs.selectAgent("claude")
	drain()
	stale2, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:  protocol.AgentMsgEvent,
		RunID: run2,
		Event: &protocol.AgentStreamEvent{Kind: protocol.AgentEventSessionInit, ConversationID: "conv-agy-leak"},
	})
	cs.handleAgentMessage(stale2)
	drain()
	if got := cs.agentSnapshot(); got.Running || got.ConversationID != "" || got.SelectedAgentID != "claude" {
		t.Fatalf("selectAgent mid-run leaked stale state: %+v", got)
	}

	// Start run 3, switch workspace mid-run -> detaches run 3 locally without cancelling
	cs.setAgentDraft("List files")
	cs.sendAgentPrompt()
	run3 := sent[len(sent)-1].RunID
	cs.selectAgentCwd("/workspace/other")
	drain()
	stale3, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:  protocol.AgentMsgEvent,
		RunID: run3,
		Event: &protocol.AgentStreamEvent{Kind: protocol.AgentEventTurnDone, ConversationID: "conv-cwd-leak"},
	})
	cs.handleAgentMessage(stale3)
	drain()
	if got := cs.agentSnapshot(); got.Running || got.ConversationID != "" || got.CurrentCwd != "/workspace/other" {
		t.Fatalf("selectAgentCwd mid-run leaked stale state: %+v", got)
	}

	// Start run 4, select history mid-run -> detaches run 4 locally without cancelling
	cs.setAgentDraft("Another run")
	cs.sendAgentPrompt()
	run4 := sent[len(sent)-1].RunID
	cs.selectAgentHistory("conv-hist")
	drain()
	stale4, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:  protocol.AgentMsgEvent,
		RunID: run4,
		Event: &protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: "should drop"},
	})
	cs.handleAgentMessage(stale4)
	drain()
	if got := cs.agentSnapshot(); got.Running || got.ConversationID != "conv-hist" || len(got.Messages) != 0 {
		t.Fatalf("selectAgentHistory mid-run leaked stale state: running=%v conv=%q msgs=%d", got.Running, got.ConversationID, len(got.Messages))
	}

	// Start run 5, New Chat in Workspace mid-run -> detaches run 5 locally without cancelling
	cs.setAgentDraft("Workspace new chat run")
	cs.sendAgentPrompt()
	cs.startNewAgentChatInWorkspace("/workspace/repo")
	drain()
	for _, m := range sent {
		if m.Type == protocol.AgentMsgCancel {
			t.Fatalf("navigation switches must never send AgentMsgCancel, found %+v", m)
		}
	}
}

func TestAgentClosedChannelAndOversizePromptNeverLockUp(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)
	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	cs := &controllerSession{
		app:                    a,
		targetName:             "Offline Host",
		agent:                  newSessionAgentStateForKind(protocol.SessionKindAgent),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
	}
	catWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "agy",
			DefaultCwd:     "/workspace",
			AllowedRoots:   []string{"/workspace"},
			Agents:         []protocol.AgentDescriptor{{ID: "agy", Name: "Antigravity CLI", Available: true, SupportsStream: true}},
		},
	})
	cs.handleAgentMessage(catWire)
	drain()

	// Closed channel (sendFn == nil, channels.Agent == nil) MUST fail cleanly without locking activeRunID or losing draft
	cs.setAgentDraft("hello world")
	cs.sendAgentPrompt()
	drain()
	st := cs.agentSnapshot()
	if st.Running || len(st.Messages) != 0 || st.Draft != "hello world" || st.ErrorText == "" {
		t.Fatalf("closed channel prompt must fail cleanly: running=%v msgs=%d draft=%q err=%q", st.Running, len(st.Messages), st.Draft, st.ErrorText)
	}

	// Oversize prompt (> 58 KiB) MUST fail before mutating state
	cs.agent.sendFn = func(msg protocol.AgentMessage) error { return nil }
	bigPrompt := strings.Repeat("x", protocol.AgentMaxMessageBytes+1024)
	cs.setAgentDraft(bigPrompt)
	cs.sendAgentPrompt()
	drain()
	st = cs.agentSnapshot()
	if st.Running || len(st.Messages) != 0 || st.Draft != bigPrompt || !strings.Contains(st.ErrorText, "58 KiB") {
		t.Fatalf("oversize prompt must reject before mutating state: running=%v msgs=%d err=%q", st.Running, len(st.Messages), st.ErrorText)
	}

	// Cancel failure MUST clear activeRunID locally and settle running tools
	cs.setAgentDraft("short prompt")
	cs.sendAgentPrompt()
	drain()
	cs.agent.mu.Lock()
	runID := cs.agent.activeRunID
	cs.agent.sendFn = func(msg protocol.AgentMessage) error { return errors.New("channel closed") }
	cs.agent.mu.Unlock()
	evTool, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:  protocol.AgentMsgEvent,
		RunID: runID,
		Event: &protocol.AgentStreamEvent{Kind: protocol.AgentEventToolStart, ToolID: "t1", ToolName: "bash"},
	})
	cs.handleAgentMessage(evTool)
	cs.cancelAgentRun()
	drain()
	st = cs.agentSnapshot()
	if st.Running || st.ErrorText == "" {
		t.Fatalf("cancel send failure left run stuck: running=%v err=%q", st.Running, st.ErrorText)
	}
	if len(st.Messages) < 2 || len(st.Messages[1].Tools) != 1 || st.Messages[1].Tools[0].Status != "error" {
		t.Fatalf("expected running tool settled to error on cancel send failure: %+v", st.Messages)
	}
}

func TestAgentOldHostAcceptRejectedAndModeSymmetry(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)
	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	cs := &controllerSession{
		app:                    a,
		targetName:             "Legacy Host",
		agent:                  newSessionAgentStateForKind(protocol.SessionKindAgent),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
		done:                   make(chan struct{}),
	}
	a.session = cs

	// P3: agent-only session skips audio players and desktop bitmap safely
	sysP, micP := newSessionAudioPlayers(protocol.SessionKindAgent)
	if sysP != nil || micP != nil {
		t.Fatal("agent-only session must not allocate audio players")
	}
	cs.initDesktopBitmap()
	if cs.bitmap != nil {
		t.Fatal("agent-only session must not allocate desktop bitmap")
	}

	// P2-8: old host omitting session_kind="agent" fails cleanly instead of hanging
	ok := cs.applySessionAcceptPayload(protocol.SessionAcceptPayload{Accepted: true})
	drain()
	if ok {
		t.Fatal("expected old-host accept without session_kind=agent to be rejected")
	}
	if !strings.Contains(a.err, "needs an update") {
		t.Fatalf("expected upgrade-required error, got %q", a.err)
	}

	// P2-3: symmetric !SupportsStream -> PTY and !SupportsPty -> Chat
	cs2 := &controllerSession{
		app:                    a,
		targetName:             "Modern Host",
		agent:                  newSessionAgentStateForKind(protocol.SessionKindAgent),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
	}
	var sent []protocol.AgentMessage
	cs2.agent.sendFn = func(msg protocol.AgentMessage) error {
		sent = append(sent, msg)
		return nil
	}
	catWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "stream-only",
			DefaultCwd:     "/workspace",
			AllowedRoots:   []string{"/workspace"},
			Agents: []protocol.AgentDescriptor{
				{ID: "stream-only", Name: "Stream CLI", Available: true, SupportsStream: true, SupportsPty: false, Modes: []string{"plan", "auto"}, DefaultMode: "plan"},
				{ID: "pty-only", Name: "PTY CLI", Available: true, SupportsStream: false, SupportsPty: true},
			},
			RecentSessions: []protocol.AgentHistoryItem{
				{AgentID: "pty-only", Cwd: "/workspace", ConversationID: "conv-pty", Title: "PTY session"},
				{AgentID: "stream-only", Cwd: "/workspace", ConversationID: "conv-stream", Title: "Stream session"},
			},
		},
	})
	cs2.handleAgentMessage(catWire)
	drain()

	// Switching stream-only agent to PTY must be rejected cleanly
	cs2.switchAgentViewMode(1)
	drain()
	if st := cs2.agentSnapshot(); st.ViewMode != 0 || st.ErrorText == "" {
		t.Fatalf("expected stream-only agent to reject PTY mode, got mode=%d err=%q", st.ViewMode, st.ErrorText)
	}

	// Selecting PTY-only agent switches 0 -> 1; switching back to Chat rejected
	cs2.selectAgent("pty-only")
	drain()
	if st := cs2.agentSnapshot(); st.ViewMode != 1 {
		t.Fatalf("expected PTY-only agent to switch to viewMode=1, got %d", st.ViewMode)
	}
	cs2.switchAgentViewMode(0)
	drain()
	if st := cs2.agentSnapshot(); st.ViewMode != 1 || st.ErrorText == "" {
		t.Fatalf("expected PTY-only agent to reject Chat mode, got mode=%d err=%q", st.ViewMode, st.ErrorText)
	}

	// Selecting stream-only agent switches 1 -> 0 and closes PTY
	cs2.selectAgent("stream-only")
	drain()
	if st := cs2.agentSnapshot(); st.ViewMode != 0 || st.SelectedMode != "plan" {
		t.Fatalf("expected stream-only agent to switch back to viewMode=0 mode=plan, got mode=%d selMode=%q", st.ViewMode, st.SelectedMode)
	}

	// History resume enforces symmetry and refreshes selectedMode
	cs2.selectAgentHistory("conv-pty")
	drain()
	if st := cs2.agentSnapshot(); st.ViewMode != 1 || st.SelectedAgentID != "pty-only" {
		t.Fatalf("expected history resume of pty-only to switch to viewMode=1, got %+v", st)
	}
	cs2.selectAgentHistory("conv-stream")
	drain()
	if st := cs2.agentSnapshot(); st.ViewMode != 0 || st.SelectedAgentID != "stream-only" || st.SelectedMode != "plan" {
		t.Fatalf("expected history resume of stream-only to switch to viewMode=0 mode=plan, got %+v", st)
	}
}

func TestAgentAppendBoundedTextUTF8AndParentDirWithinRoots(t *testing.T) {
	// Multi-byte Chinese + emoji truncation MUST remain valid UTF-8
	base := strings.Repeat("中", 10)
	delta := "🚀代码审查完成"
	got := appendBoundedText(base, delta, 11)
	if !utf8.ValidString(got) {
		t.Fatalf("appendBoundedText produced invalid UTF-8: %q", got)
	}
	if len(got) > 11 || !strings.HasSuffix(got, "完成") {
		t.Fatalf("unexpected truncated UTF-8 output: %q (len=%d)", got, len(got))
	}

	// POSIX root-clamped parent navigation
	if p, ok := uibridge.ParentDirWithinRoots("/Users/dev/repo/sub", []string{"/Users/dev/repo"}); !ok || p != "/Users/dev/repo" {
		t.Fatalf("POSIX parent got (%q, %v), want (/Users/dev/repo, true)", p, ok)
	}
	if p, ok := uibridge.ParentDirWithinRoots("/Users/dev/repo", []string{"/Users/dev/repo"}); ok {
		t.Fatalf("must clamp at allowed root, got %q", p)
	}
	if p, ok := uibridge.ParentDirWithinRoots("/Users/dev/repo2/sub", []string{"/Users/dev/repo"}); ok {
		t.Fatalf("must reject sibling prefix spoofing, got %q", p)
	}

	// Windows root-clamped parent navigation
	if p, ok := uibridge.ParentDirWithinRoots(`C:\Users\dev\repo\sub`, []string{`C:\Users\dev\repo`}); !ok || p != `C:\Users\dev\repo` {
		t.Fatalf("Windows parent got (%q, %v), want (C:\\Users\\dev\\repo, true)", p, ok)
	}
	if p, ok := uibridge.ParentDirWithinRoots(`C:\Users\dev\repo`, []string{`C:\Users\dev\repo`}); ok {
		t.Fatalf("must clamp at Windows allowed root, got %q", p)
	}
}

func TestAgentRemoteCodeDecoupledAndMidFlightRedetect(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	// P1-3: Devices sessionKind=1 must NOT hijack Remote Code dial sessionKind
	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	a.accountPrefs.ThemePreset = PresetIDN4
	a.connectSessionKind = 1
	if got := a.selectedQuickConnectSessionKind(); got != protocol.SessionKindDesktop {
		t.Fatalf("Remote Code sessionKind leaked from Devices tab: got %q, want desktop", got)
	}
	a.activeNav = navQuickConnect
	ttN4 := ui.NewTester(func(c *ui.Context) {
		drain()
		a.renderN4View(c)
	}, 1280, 820)
	if !ttN4.HasText("Requested access") || !ttN4.HasText("Connect remote desktop") {
		t.Fatalf("expected N4 Remote Code to default to Remote Desktop; texts=%v", ttN4.Texts())
	}
	if err := ttN4.Click("AI Agent"); err != nil {
		t.Fatalf("click AI Agent on N4 Remote Code: %v", err)
	}
	ttN4.Frame()
	if a.quickConnectSessionKind != 1 || a.selectedQuickConnectSessionKind() != protocol.SessionKindAgent {
		t.Fatalf("expected quickConnectSessionKind=1 after click, got %d", a.quickConnectSessionKind)
	}
	if ttN4.HasText("Requested access") || !ttN4.HasText("Connect AI Agent") {
		t.Fatalf("expected N4 Remote Code AI Agent mode to hide Requested access and show Connect AI Agent")
	}

	// P2-4: Mid-flight redetect queues pending re-run with updated policy + selectNav(navSettings) on category 4 triggers detect
	st := a.ensureAgentCLISettingsState()
	st.loaded = true
	blockFirst := make(chan struct{})
	firstEntered := make(chan struct{})
	var calls atomic.Int32
	st.detectFn = func(ctx context.Context, pol agentcli.Policy, force bool) []agentcli.DetectedAgent {
		n := calls.Add(1)
		if n == 1 {
			close(firstEntered)
			<-blockFirst
			return []agentcli.DetectedAgent{{ID: "agy", Name: "Antigravity CLI", Available: true}}
		}
		var out []agentcli.DetectedAgent
		out = append(out, agentcli.DetectedAgent{ID: "agy", Name: "Antigravity CLI", Available: true})
		for _, cfg := range pol.Agents {
			if cfg.Kind == agentcli.KindCustom {
				out = append(out, agentcli.DetectedAgent{ID: cfg.ID, Name: cfg.Name, Available: true, Custom: true})
			}
		}
		return out
	}

	a.settingsCategory = settingsCatAIAgent
	a.selectNav(navSettings) // triggers first detection automatically on AI Agent category
	<-firstEntered

	// While first detection is in-flight, add a custom CLI (triggers force re-detect)
	binPath := filepath.Join(t.TempDir(), "mycli")
	_ = os.WriteFile(binPath, []byte("#!/bin/sh\n"), 0o755)
	st.mu.Lock()
	st.draftName = "My Custom CLI"
	st.draftBinary = binPath
	st.mu.Unlock()
	a.addCustomAgentCLI()

	// Unblock first detection and drain UI updates until second detection finishes
	close(blockFirst)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		drain()
		if calls.Load() >= 2 {
			snap := a.buildBridgeAgentCLISettingsState()
			for _, ag := range snap.Agents {
				if ag.Custom && ag.Name == "My Custom CLI" {
					return
				}
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("mid-flight redetect dropped custom CLI; calls=%d agents=%+v", calls.Load(), a.buildBridgeAgentCLISettingsState().Agents)
}

func TestAgentFailureBadgeTranslationAndCodexAutoForkNotice(t *testing.T) {
	setupSettingsTestLocale(t, "zh-Hans")
	isolateThemeHooksForTest(t)

	if got := tr("Failed"); got != "失败" {
		t.Fatalf("tr(\"Failed\") = %q, want \"失败\" (must not say 检测失败)", got)
	}
	if got := tr("Check failed"); got != "检测失败" {
		t.Fatalf("tr(\"Check failed\") = %q, want \"检测失败\"", got)
	}

	a, cs, drain, _, _ := newTestCockpitSession(t, "zh-Hans", appearanceLight)
	cs.targetName = "WinHost"
	catWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "codex",
			DefaultCwd:     `C:\repo`,
			AllowedRoots:   []string{`C:\repo`},
			Agents:         []protocol.AgentDescriptor{{ID: "codex", Name: "OpenAI Codex", Available: true, SupportsStream: true}},
		},
	})
	cs.handleAgentMessage(catWire)
	drain()

	cs.agent.mu.Lock()
	cs.agent.conversationID = "01a2ba58-57af-7903-a52d-766a2a0ad706"
	cs.agent.mu.Unlock()
	cs.setAgentDraft("还有别的问题吗")
	cs.sendAgentPrompt()
	drain()
	cs.agent.mu.Lock()
	runID := cs.agent.activeRunID
	cs.agent.mu.Unlock()

	const rawForkNotice = "Original Codex thread is busy in another app; forked with full history to continue."
	for _, ev := range []protocol.AgentStreamEvent{
		{Kind: protocol.AgentEventStatus, Status: rawForkNotice},
		{Kind: protocol.AgentEventSessionInit, ConversationID: "01a2ba58-forked", Status: rawForkNotice},
		{Kind: protocol.AgentEventTextDelta, Text: "已继续回答"},
		{Kind: protocol.AgentEventTurnDone, ConversationID: "01a2ba58-forked", Status: rawForkNotice},
	} {
		evCopy := ev
		wire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
			Type:  protocol.AgentMsgEvent,
			RunID: runID,
			Event: &evCopy,
		})
		cs.handleAgentMessage(wire)
	}
	drain()

	st := cs.agentSnapshot()
	if st.ConversationID != "01a2ba58-forked" {
		t.Fatalf("expected forked conversationID adopted, got %q", st.ConversationID)
	}
	if len(st.Messages) < 2 {
		t.Fatalf("expected user + assistant messages, got %d", len(st.Messages))
	}
	last := st.Messages[len(st.Messages)-1]
	wantZhNotice := "原 Codex 会话正被其他应用占用，已自动继承历史上下文分叉为新会话继续。"
	if last.StatusText != wantZhNotice {
		t.Fatalf("expected localized fork notice preserved after turn_done, got %q", last.StatusText)
	}

	// Render both 12T and N4 failure badge + localized fork notice end-to-end.
	cs.setAgentDraft("触发报错")
	cs.sendAgentPrompt()
	drain()
	cs.agent.mu.Lock()
	errRunID := cs.agent.activeRunID
	cs.agent.mu.Unlock()
	errEv, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:  protocol.AgentMsgEvent,
		RunID: errRunID,
		Event: &protocol.AgentStreamEvent{Kind: protocol.AgentEventTurnDone, ExitCode: 1, Error: "simulated error"},
	})
	cs.handleAgentMessage(errEv)
	drain()

	for _, preset := range []string{"12t", PresetIDN4} {
		a.accountPrefs.ThemePreset = preset
		tt := ui.NewTester(func(c *ui.Context) {
			drain()
			if preset == PresetIDN4 {
				a.renderN4SessionView(c)
			} else {
				a.sessionView(c)
			}
		}, 1220, 820)
		if !tt.HasText("失败") || tt.HasText("检测失败") {
			t.Fatalf("preset=%s: expected Agent error badge '失败' (never '检测失败'), texts=%v", preset, tt.Texts())
		}
		if !tt.HasText(wantZhNotice) {
			t.Fatalf("preset=%s: expected rendered localized Codex auto-fork notice %q", preset, wantZhNotice)
		}
	}
}

func TestAgentSessionCodexLiveProgressVisibilityDuringStreamingAndSettle(t *testing.T) {
	a, cs, drain, _, _ := newTestCockpitSession(t, "en", appearanceLight)
	cs.targetName = "WinHost"
	catWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "codex",
			DefaultCwd:     `C:\repo`,
			AllowedRoots:   []string{`C:\repo`},
			Agents:         []protocol.AgentDescriptor{{ID: "codex", Name: "OpenAI Codex", Available: true, SupportsStream: true}},
		},
	})
	cs.handleAgentMessage(catWire)
	drain()

	cs.setAgentDraft("Inspect repo and run tests")
	cs.sendAgentPrompt()
	drain()
	cs.agent.mu.Lock()
	runID := cs.agent.activeRunID
	cs.agent.mu.Unlock()

	sendEv := func(ev protocol.AgentStreamEvent) {
		wire, err := protocol.MarshalAgentMessage(protocol.AgentMessage{
			Type:  protocol.AgentMsgEvent,
			RunID: runID,
			Event: &ev,
		})
		if err != nil {
			t.Fatalf("marshal event: %v", err)
		}
		cs.handleAgentMessage(wire)
		drain()
	}

	okTrue := true
	sendEv(protocol.AgentStreamEvent{Kind: protocol.AgentEventThinkingDelta, Text: "Checking git status first.\n\nPreparing to run tests."})
	sendEv(protocol.AgentStreamEvent{
		Kind:        protocol.AgentEventToolStart,
		ToolID:      "c1",
		ToolName:    "commandExecution",
		ToolSummary: `"C:\Program Files\PowerShell\7\pwsh.exe" -Command 'git status'`,
	})
	sendEv(protocol.AgentStreamEvent{
		Kind:        protocol.AgentEventToolEnd,
		ToolID:      "c1",
		ToolName:    "commandExecution",
		ToolOutput:  "On branch main\n",
		ToolSuccess: &okTrue,
	})
	sendEv(protocol.AgentStreamEvent{
		Kind:        protocol.AgentEventToolStart,
		ToolID:      "c2",
		ToolName:    "commandExecution",
		ToolSummary: `"C:\Program Files\PowerShell\7\pwsh.exe" -Command 'go test ./internal/agentcli'`,
	})
	sendEv(protocol.AgentStreamEvent{
		Kind:       protocol.AgentEventToolUpdate,
		ToolID:     "c2",
		ToolOutput: "=== RUN TestCodex\nPASS ok agentcli\n",
	})

	// While streaming with 2+ tools, BOTH N4 and 12T must visibly show:
	// - live thinking tail preview without clicking
	// - unwrapped commands without clicking
	// - live running command output tail without clicking
	// - bottom live activity status naming the active command
	for _, preset := range []string{PresetIDN4, "12t"} {
		a.accountPrefs.ThemePreset = preset
		tt := ui.NewTester(func(c *ui.Context) {
			drain()
			if preset == PresetIDN4 {
				a.renderN4SessionView(c)
			} else {
				a.sessionView(c)
			}
		}, 1280, 900)
		for _, want := range []string{"Preparing to run tests.", "git status", "go test ./internal/agentcli", "PASS ok agentcli", "Running: go test ./internal/agentcli"} {
			if !tt.HasText(want) {
				t.Fatalf("preset=%s streaming: missing live progress text %q; texts=%v", preset, want, tt.Texts())
			}
		}
	}

	// Settle turn -> non-user-toggled tools/thinking auto-collapse and explicit "Completed" badge renders.
	sendEv(protocol.AgentStreamEvent{Kind: protocol.AgentEventToolEnd, ToolID: "c2", ToolName: "commandExecution", ToolSuccess: &okTrue})
	sendEv(protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: "All checks passed."})
	sendEv(protocol.AgentStreamEvent{Kind: protocol.AgentEventTurnDone, DurationMs: 2400})

	a.accountPrefs.ThemePreset = PresetIDN4
	ttDone := ui.NewTester(func(c *ui.Context) {
		drain()
		a.renderN4SessionView(c)
	}, 1280, 900)
	if !ttDone.HasText("Completed") {
		t.Fatalf("expected Completed badge after turn_done; texts=%v", ttDone.Texts())
	}
	if ttDone.HasText("PASS ok agentcli") {
		t.Fatalf("expected non-user-toggled tool output to collapse after turn_done")
	}

	// Cancelled turn explicitly renders "Stopped".
	cs.setAgentDraft("Long command")
	cs.sendAgentPrompt()
	drain()
	cs.agent.mu.Lock()
	runID = cs.agent.activeRunID
	cs.agent.mu.Unlock()
	sendEv(protocol.AgentStreamEvent{Kind: protocol.AgentEventTurnDone, Status: "cancelled"})

	ttStopped := ui.NewTester(func(c *ui.Context) {
		drain()
		a.renderN4SessionView(c)
	}, 1280, 900)
	if !ttStopped.HasText("Stopped") {
		t.Fatalf("expected Stopped badge after cancelled turn; texts=%v", ttStopped.Texts())
	}
}
