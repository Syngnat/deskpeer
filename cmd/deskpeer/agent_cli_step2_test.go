package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	n4settings "syngnat.top/deskpeer/cmd/deskpeer/ui_n4/settings"
	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func newAgentStep2Session(t *testing.T) (*app, *controllerSession, func()) {
	t.Helper()
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	cs := &controllerSession{
		app:                    a,
		targetName:             "MacHost",
		agent:                  newSessionAgentStateForKind(protocol.SessionKindAgent),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
		done:                   make(chan struct{}),
	}
	cs.mediaConnected.Store(true)
	a.session = cs
	return a, cs, drain
}

func TestAgentStep2DisabledAgentsAndRefreshCatalog(t *testing.T) {
	a, cs, drain := newAgentStep2Session(t)

	var sentMu sync.Mutex
	var sent []protocol.AgentMessage
	cs.agent.sendFn = func(msg protocol.AgentMessage) error {
		sentMu.Lock()
		sent = append(sent, msg)
		sentMu.Unlock()
		return nil
	}

	// Initial fallback request uses Refresh: false
	cs.requestAgentCatalog()
	sentMu.Lock()
	if len(sent) != 1 || sent[0].Type != protocol.AgentMsgCatalog || sent[0].Refresh {
		t.Fatalf("expected initial requestAgentCatalog Refresh=false, got %+v", sent)
	}
	sentMu.Unlock()

	// Explicit refresh uses Refresh: true
	cs.refreshAgentCatalog()
	drain()
	sentMu.Lock()
	if len(sent) != 2 || sent[1].Type != protocol.AgentMsgCatalog || !sent[1].Refresh {
		t.Fatalf("expected refreshAgentCatalog Refresh=true, got %+v", sent)
	}
	sentMu.Unlock()

	// Deliver catalog with selectable, disabled, and unavailable agents + native history
	catWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "codex",
			DefaultCwd:     "/work/repo",
			AllowedRoots:   []string{"/work/repo"},
			Agents: []protocol.AgentDescriptor{
				{ID: "codex", Name: "OpenAI Codex CLI", Available: true, Disabled: true, StatusReason: "Disabled in host settings", SupportsStream: true, SupportsPty: true},
				{ID: "claude", Name: "Claude Code CLI", Available: true, SupportsStream: true, SupportsPty: true},
				{ID: "gemini", Name: "Gemini CLI", Available: false, StatusReason: "Not found in PATH", SupportsStream: true, SupportsPty: true},
			},
			RecentSessions: []protocol.AgentHistoryItem{
				{AgentID: "codex", Cwd: "/work/repo", ConversationID: "conv-disabled", Title: "Disabled Codex Session", Source: "native"},
				{AgentID: "claude", Cwd: "/work/repo", ConversationID: "conv-native", Title: "Native Claude Session", Source: "native"},
			},
		},
	})
	cs.handleAgentMessage(catWire)
	drain()

	st := cs.agentSnapshot()
	if st.SelectedAgentID != "claude" {
		t.Fatalf("expected auto-selection to skip disabled default and pick claude, got %q", st.SelectedAgentID)
	}
	if len(st.Agents) != 3 || st.Agents[0].Selectable() || !st.Agents[1].Selectable() || st.Agents[2].Selectable() {
		t.Fatalf("unexpected Selectable states: %+v", st.Agents)
	}
	if !st.Agents[0].Disabled || st.Agents[0].StatusReason != "Disabled in host settings" {
		t.Fatalf("expected Disabled + StatusReason propagated, got %+v", st.Agents[0])
	}
	if len(st.RecentSessions) != 2 || st.RecentSessions[1].Source != "native" {
		t.Fatalf("expected native history source propagated, got %+v", st.RecentSessions)
	}

	// Selecting disabled or unavailable agent must be refused
	cs.selectAgent("codex")
	cs.selectAgent("gemini")
	drain()
	if got := cs.agentSnapshot().SelectedAgentID; got != "claude" {
		t.Fatalf("expected selection to remain claude, got %q", got)
	}

	// Resuming history for disabled agent must include StatusReason in error
	cs.selectAgentHistory("conv-disabled")
	drain()
	if gotErr := cs.agentSnapshot().ErrorText; !strings.Contains(gotErr, "Disabled in host settings") {
		t.Fatalf("expected StatusReason in history resume error, got %q", gotErr)
	}

	// Verify N4 History Drawer renders Native badge and all 3 agents render cleanly in top bar
	cs.toggleAgentHistory()
	drain()
	a.accountPrefs.ThemePreset = PresetIDN4
	ttN4 := ui.NewTester(func(c *ui.Context) {
		drain()
		a.renderN4SessionView(c)
	}, 1180, 760)
	if !ttN4.HasText("Native") {
		t.Fatalf("expected N4 history drawer to display Native badge; texts=%v", ttN4.Texts())
	}
	if !ttN4.HasText("Claude Code CLI") || !ttN4.HasText("Other 2 unavailable") {
		t.Fatalf("expected N4 top bar to render active agent and collapsed unavailable summary pill; texts=%v", ttN4.Texts())
	}

	// Verify Legacy History Panel renders Native badge and all 3 agent chips
	ttLegacy := ui.NewTester(func(c *ui.Context) {
		drain()
		cs.renderLegacyAgentStage(c, a.resolvePalette(c, false))
	}, 1180, 760)
	if !ttLegacy.HasText("Native") {
		t.Fatalf("expected Legacy history panel to display Native badge; texts=%v", ttLegacy.Texts())
	}

	// Deliver catalog where NO agents are selectable -> warning banner in both N4 and Legacy
	noSelWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			AllowedRoots: []string{"/work/repo"},
			Agents: []protocol.AgentDescriptor{
				{ID: "codex", Name: "OpenAI Codex CLI", Available: true, Disabled: true, StatusReason: "Disabled in host settings"},
			},
		},
	})
	cs.handleAgentMessage(noSelWire)
	drain()
	cs.agent.mu.Lock()
	cs.agent.historyOpen = false
	cs.agent.mu.Unlock()

	ttNoSel := ui.NewTester(func(c *ui.Context) {
		drain()
		a.renderN4SessionView(c)
	}, 1180, 760)
	if !ttNoSel.HasText("No enabled AI Agents available") {
		t.Fatalf("expected N4 warning banner when no enabled AI Agents are available; texts=%v", ttNoSel.Texts())
	}
	if ttNoSel.HasText("OpenAI Codex · Ready") {
		t.Fatalf("expected N4 empty card NOT to falsely claim Ready when agent is disabled")
	}

	ttNoSelLegacy := ui.NewTester(func(c *ui.Context) {
		drain()
		cs.renderLegacyAgentStage(c, a.resolvePalette(c, false))
	}, 1180, 760)
	if !ttNoSelLegacy.HasText("No enabled AI Agents available") {
		t.Fatalf("expected Legacy warning banner when no enabled AI Agents are available; texts=%v", ttNoSelLegacy.Texts())
	}
}

func TestAgentStep2DiscoveredWorkspacesAndAuthorizeRoot(t *testing.T) {
	a, cs, drain := newAgentStep2Session(t)

	var sentMu sync.Mutex
	var sent []protocol.AgentMessage
	cs.agent.sendFn = func(msg protocol.AgentMessage) error {
		sentMu.Lock()
		sent = append(sent, msg)
		sentMu.Unlock()
		return nil
	}

	// Empty AllowedRoots + CanManageRoots=true + DiscoveredWorkspaces
	catWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			Agents: []protocol.AgentDescriptor{
				{ID: "claude", Name: "Claude Code CLI", Available: true, SupportsStream: true, SupportsPty: true},
			},
			AllowedRoots:   nil,
			CanManageRoots: true,
			DiscoveredWorkspaces: []protocol.AgentDiscoveredWorkspace{
				{Path: "/work/proj-a", AgentIDs: []string{"claude", "codex"}, Allowed: false, SessionCount: 3},
			},
		},
	})
	cs.handleAgentMessage(catWire)
	drain()
	cs.toggleAgentDirPicker()
	drain()

	a.accountPrefs.ThemePreset = PresetIDN4
	ttN4 := ui.NewTester(func(c *ui.Context) {
		drain()
		a.renderN4SessionView(c)
	}, 1180, 780)
	if !ttN4.HasText("Discovered Agent Workspaces") {
		t.Fatalf("expected N4 dir picker to show Discovered Agent Workspaces even when AllowedRoots is empty; texts=%v", ttN4.Texts())
	}
	if !ttN4.HasText("Authorize & Use") {
		t.Fatalf("expected N4 dir picker to show Authorize & Use button when CanManageRoots=true; texts=%v", ttN4.Texts())
	}
	if !ttN4.HasText("Authorize a directory on the remote host") {
		t.Fatalf("expected N4 dir picker to show remote manual authorization input when CanManageRoots=true; texts=%v", ttN4.Texts())
	}

	ttLegacy := ui.NewTester(func(c *ui.Context) {
		drain()
		cs.renderLegacyAgentStage(c, a.resolvePalette(c, false))
	}, 1180, 780)
	if !ttLegacy.HasText("Discovered Agent Workspaces") || !ttLegacy.HasText("Authorize & Use") {
		t.Fatalf("expected Legacy dir picker to show Discovered Agent Workspaces and Authorize & Use button; texts=%v", ttLegacy.Texts())
	}

	// Trigger one-click Authorize & Use -> sends AgentMsgAddRoot
	cs.authorizeAgentRoot("/work/proj-a")
	drain()
	sentMu.Lock()
	if len(sent) != 1 || sent[0].Type != protocol.AgentMsgAddRoot || sent[0].Cwd != "/work/proj-a" {
		t.Fatalf("expected AgentMsgAddRoot for /work/proj-a, got %+v", sent)
	}
	sentMu.Unlock()

	// Host pushes refreshed catalog containing newly authorized root -> auto-selects & closes picker
	catWire2, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			Agents: []protocol.AgentDescriptor{
				{ID: "claude", Name: "Claude Code CLI", Available: true, SupportsStream: true, SupportsPty: true},
			},
			AllowedRoots:   []string{"/work/proj-a"},
			CanManageRoots: true,
			DiscoveredWorkspaces: []protocol.AgentDiscoveredWorkspace{
				{Path: "/work/proj-a", AgentIDs: []string{"claude", "codex"}, Allowed: true, SessionCount: 3},
			},
		},
	})
	cs.handleAgentMessage(catWire2)
	drain()
	st := cs.agentSnapshot()
	if st.CurrentCwd != "/work/proj-a" || st.DirPickerOpen {
		t.Fatalf("expected auto-select /work/proj-a and dir picker closed after add_root catalog refresh, got cwd=%q open=%v", st.CurrentCwd, st.DirPickerOpen)
	}

	// When CanManageRoots=false: authorizeAgentRoot must be refused locally & UI must hide Authorize & Use
	catWireGuest, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			Agents: []protocol.AgentDescriptor{
				{ID: "claude", Name: "Claude Code CLI", Available: true, SupportsStream: true, SupportsPty: true},
			},
			AllowedRoots:   nil,
			CanManageRoots: false,
			DiscoveredWorkspaces: []protocol.AgentDiscoveredWorkspace{
				{Path: "/work/secret", AgentIDs: []string{"claude"}, Allowed: false, SessionCount: 1},
			},
		},
	})
	cs.handleAgentMessage(catWireGuest)
	drain()
	cs.authorizeAgentRoot("/work/secret")
	drain()
	sentMu.Lock()
	if len(sent) != 1 {
		t.Fatalf("expected no AgentMsgAddRoot when CanManageRoots=false, sent=%+v", sent)
	}
	sentMu.Unlock()
	if cs.agentSnapshot().ErrorText == "" {
		t.Fatalf("expected clear error when attempting authorizeAgentRoot with CanManageRoots=false")
	}

	cs.toggleAgentDirPicker()
	drain()
	ttGuest := ui.NewTester(func(c *ui.Context) {
		drain()
		a.renderN4SessionView(c)
	}, 1180, 780)
	if ttGuest.HasText("Authorize & Use") {
		t.Fatalf("expected Authorize & Use hidden when CanManageRoots=false")
	}
	if !ttGuest.HasText("Not allowed") {
		t.Fatalf("expected Not allowed badge when CanManageRoots=false; texts=%v", ttGuest.Texts())
	}
}

func TestAgentStep2HostSettingsNativeWorkspacesAndUpsertOverride(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	tmp := t.TempDir()
	t.Setenv("DESKPEER_AGENT_CLI_POLICY_PATH", filepath.Join(tmp, "agent-cli.json"))
	projDir := filepath.Join(tmp, "my-workspace")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatalf("mkdir workspace: %v", err)
	}

	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	st := a.ensureAgentCLISettingsState()
	doneCh := make(chan struct{}, 4)
	st.detectFn = func(_ context.Context, _ agentcli.Policy, _ bool) []agentcli.DetectedAgent {
		return []agentcli.DetectedAgent{
			{
				ID:           "claude",
				Name:         "Claude Code CLI",
				Kind:         "claude",
				Available:    false,
				StatusReason: "Custom binary probe failed",
			},
		}
	}
	st.discoverWorkspacesFn = func(pol agentcli.Policy) []protocol.AgentDiscoveredWorkspace {
		defer func() {
			select {
			case doneCh <- struct{}{}:
			default:
			}
		}()
		return []protocol.AgentDiscoveredWorkspace{
			{
				Path:         projDir,
				AgentIDs:     []string{"claude"},
				Allowed:      uibridge.IsPathWithinAnyRoot(projDir, pol.AllowedRoots),
				SessionCount: 2,
			},
		}
	}

	a.loadAgentCLISettings()
	a.detectAgentCLIsAsync(true)
	select {
	case <-doneCh:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for async agent discovery")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		drain()
		if snap := a.buildBridgeAgentCLISettingsState(); !snap.Detecting && len(snap.Agents) == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	snap := a.buildBridgeAgentCLISettingsState()
	if len(snap.Agents) != 1 || snap.Agents[0].StatusReason != "Custom binary probe failed" {
		t.Fatalf("expected StatusReason propagated to settings state, got %+v", snap.Agents)
	}
	if len(snap.DiscoveredWorkspaces) != 1 || snap.DiscoveredWorkspaces[0].Path != projDir || snap.DiscoveredWorkspaces[0].Allowed {
		t.Fatalf("expected unallowed discovered workspace in settings state, got %+v", snap.DiscoveredWorkspaces)
	}

	// Render N4 Settings & Legacy Settings while AllowedRoots is still empty
	tok := styles.Resolve(true, false)
	appSt := uibridge.AppState{
		Settings: uibridge.SettingsState{
			AgentCLI: snap,
		},
	}
	ttN4 := ui.NewTester(func(c *ui.Context) {
		n4settings.RenderAgentCLIPreview(c, tok, appSt, uibridge.Actions{
			Settings: uibridge.SettingsActions{
				AgentCLI: a.buildBridgeAgentCLISettingsActions(),
			},
		}.Safe(), true)
	}, 1180, 960)
	if ttN4.HasText("Discovered Agent Workspaces") || ttN4.HasText("Allowed Workspace Directories") || ttN4.HasText("Workspace directory required") {
		t.Fatalf("expected N4 Settings to omit manual workspace whitelist and discovered workspaces; texts=%v", ttN4.Texts())
	}
	if !ttN4.HasText("Custom binary probe failed") {
		t.Fatalf("expected N4 Settings to display agent StatusReason; texts=%v", ttN4.Texts())
	}

	ttLegacy := ui.NewTester(func(c *ui.Context) {
		a.renderLegacyAgentCLISettingsCard(c, a.resolvePalette(c, false))
	}, 1180, 960)
	if ttLegacy.HasText("Discovered Agent Workspaces") || ttLegacy.HasText("Allowed Workspace Directories") || ttLegacy.HasText("Workspace directory required") {
		t.Fatalf("expected Legacy Settings to omit manual workspace whitelist and discovered workspaces; texts=%v", ttLegacy.Texts())
	}
	if !ttLegacy.HasText("Custom binary probe failed") {
		t.Fatalf("expected Legacy Settings to display agent StatusReason; texts=%v", ttLegacy.Texts())
	}

	// One-click Add discovered workspace -> Allowed flips immediately to true
	a.addAllowedAgentDir(projDir)
	snapAfterAdd := a.buildBridgeAgentCLISettingsState()
	if len(snapAfterAdd.AllowedRoots) != 1 || !snapAfterAdd.DiscoveredWorkspaces[0].Allowed {
		t.Fatalf("expected discovered workspace Allowed=true immediately after adding, got %+v", snapAfterAdd)
	}

	// Built-in agent override uses UpsertAgentOverride validation: rejects relative binary path
	a.startEditAgentCLI("claude")
	act := a.buildBridgeAgentCLISettingsActions()
	act.SetEditBinaryPath("relative/claude")
	act.SaveAgentConfig()
	if errMsg := a.buildBridgeAgentCLISettingsState().Error; errMsg == "" {
		t.Fatalf("expected UpsertAgentOverride to reject relative binary path")
	}

	// Valid absolute path + default model + extra args persists cleanly
	absBin := filepath.Join(tmp, "claude-custom")
	act.SetEditBinaryPath(absBin)
	act.SetEditDefaultModel("claude-sonnet-4-5")
	act.SetEditExtraArgs("--verbose")
	act.SaveAgentConfig()
	if errMsg := a.buildBridgeAgentCLISettingsState().Error; errMsg != "" {
		t.Fatalf("expected valid built-in override to save cleanly, got error %q", errMsg)
	}
	savedPol, err := agentcli.LoadPolicy(agentcli.PolicyPath())
	if err != nil {
		t.Fatalf("LoadPolicy: %v", err)
	}
	cfg, ok := savedPol.FindAgentConfig("claude")
	if !ok || cfg.BinaryPath != absBin || cfg.DefaultModel != "claude-sonnet-4-5" || len(cfg.ExtraArgs) != 1 || cfg.ExtraArgs[0] != "--verbose" {
		t.Fatalf("unexpected persisted built-in override: ok=%v cfg=%+v", ok, cfg)
	}
}

func TestAgentStep2PtyOpenForwardsModeAndDropsStalePtyOutput(t *testing.T) {
	_, cs, drain := newAgentStep2Session(t)

	var sentMu sync.Mutex
	var sent []protocol.AgentMessage
	cs.agent.sendFn = func(msg protocol.AgentMessage) error {
		sentMu.Lock()
		sent = append(sent, msg)
		sentMu.Unlock()
		return nil
	}

	catWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "claude",
			DefaultCwd:     "/work/repo",
			AllowedRoots:   []string{"/work/repo"},
			Agents: []protocol.AgentDescriptor{
				{ID: "claude", Name: "Claude Code CLI", Available: true, SupportsStream: true, SupportsPty: true, Modes: []string{"plan", "acceptEdits"}, DefaultMode: "plan"},
			},
		},
	})
	cs.handleAgentMessage(catWire)
	cs.selectAgentMode("acceptEdits")
	cs.switchAgentViewMode(1)
	drain()

	sentMu.Lock()
	var openReqID string
	for _, m := range sent {
		if m.Type == protocol.AgentMsgPtyOpen {
			if m.Mode != "acceptEdits" {
				t.Fatalf("expected AgentMsgPtyOpen to forward Mode=acceptEdits, got %q", m.Mode)
			}
			openReqID = m.RequestID
		}
	}
	sentMu.Unlock()
	if openReqID == "" {
		t.Fatalf("expected AgentMsgPtyOpen to be sent")
	}

	// Stale pty_output from an older PTY epoch must be dropped and must NOT set PtyReady.
	staleOut, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:      protocol.AgentMsgPtyOutput,
		RequestID: "old-epoch-req",
		Data:      protocol.EncodeAgentPtyData([]byte("STALE_OUTPUT_SHOULD_DROP\r\n")),
	})
	cs.handleAgentMessage(staleOut)
	drain()
	st := cs.agentSnapshot()
	if st.PtyReady || strings.Contains(strings.Join(st.PtyLines, "\n"), "STALE_OUTPUT_SHOULD_DROP") {
		t.Fatalf("expected stale pty_output with mismatched RequestID to be dropped, got ready=%v lines=%v", st.PtyReady, st.PtyLines)
	}

	// Matching pty_output renders cleanly.
	freshOut, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:      protocol.AgentMsgPtyOutput,
		RequestID: openReqID,
		Data:      protocol.EncodeAgentPtyData([]byte("FRESH_PTY_READY\r\n")),
	})
	cs.handleAgentMessage(freshOut)
	drain()
	st = cs.agentSnapshot()
	if !st.PtyReady || !strings.Contains(strings.Join(st.PtyLines, "\n"), "FRESH_PTY_READY") {
		t.Fatalf("expected matching pty_output to render, got ready=%v lines=%v", st.PtyReady, st.PtyLines)
	}

	// Unrelated run-less error (e.g. invalid add_root/list_dirs in workspace picker)
	// must NOT tear down a healthy active PTY or drop subsequent pty_output!
	unrelatedErr, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:      protocol.AgentMsgError,
		RequestID: "add-root-req-99",
		ErrorCode: "invalid_workspace",
		Error:     "directory does not exist",
	})
	cs.handleAgentMessage(unrelatedErr)
	drain()
	st = cs.agentSnapshot()
	if st.ErrorText != "directory does not exist" {
		t.Fatalf("expected ErrorText preserved, got %q", st.ErrorText)
	}
	if !st.PtyReady || st.PtyError != "" || !cs.agent.ptyOpenSent.Load() {
		t.Fatalf("unrelated error tore down healthy PTY: ready=%v ptyErr=%q openSent=%v", st.PtyReady, st.PtyError, cs.agent.ptyOpenSent.Load())
	}

	// Subsequent pty_output still arrives and renders cleanly after unrelated error.
	afterOut, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:      protocol.AgentMsgPtyOutput,
		RequestID: openReqID,
		Data:      protocol.EncodeAgentPtyData([]byte("STILL_ALIVE_AFTER_ERR\r\n")),
	})
	cs.handleAgentMessage(afterOut)
	drain()
	if lines := strings.Join(cs.agentSnapshot().PtyLines, "\n"); !strings.Contains(lines, "STILL_ALIVE_AFTER_ERR") {
		t.Fatalf("expected PTY output to continue rendering after unrelated error, lines=%q", lines)
	}

	// A genuine PTY error matching openReqID (or pty error_code) DOES tear down PTY state.
	ptyErr, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:      protocol.AgentMsgError,
		RequestID: openReqID,
		ErrorCode: "pty_failed",
		Error:     "pty process crashed",
	})
	cs.handleAgentMessage(ptyErr)
	drain()
	st = cs.agentSnapshot()
	if st.PtyReady || st.PtyError != "pty process crashed" || cs.agent.ptyOpenSent.Load() {
		t.Fatalf("expected matching PTY error to clear ptyReady/ptyOpenSent, got ready=%v ptyErr=%q openSent=%v", st.PtyReady, st.PtyError, cs.agent.ptyOpenSent.Load())
	}
}
