package main

import (
	"testing"
	"time"
)

func waitForMCPSettingsIdle(t *testing.T, a *app) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		a.mcp.mu.Lock()
		done := !a.mcp.loading && a.mcp.loaded
		a.mcp.mu.Unlock()
		if done {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	a.mcp.mu.Lock()
	loading, loaded := a.mcp.loading, a.mcp.loaded
	a.mcp.mu.Unlock()
	t.Fatalf("timed out waiting for async MCP settings refresh to settle (loading=%v loaded=%v)", loading, loaded)
}

func TestBuildN4SettingsStateDoesNotEagerlyProbeMCPHostCLIsOffAIAgentTab(t *testing.T) {
	home := t.TempDir()
	a := &app{
		activeNav:        navFleet, // default startup tab (Devices)
		settingsCategory: settingsCatSecurity,
		mcp: &mcpSettingsState{
			testHomeDir:      home,
			testAppDataDir:   home,
			testGOOS:         "windows",
			testExecutable:   `C:\DeskPeer\DeskPeer.exe`,
			testSkipSelfHeal: true,
		},
	}

	_ = a.buildN4SettingsState()
	_, _ = a.aiAgentSidebarMeta()

	a.mcp.mu.Lock()
	loadingOffSettings := a.mcp.loading
	loadedOffSettings := a.mcp.loaded
	a.mcp.mu.Unlock()
	if loadingOffSettings || loadedOffSettings {
		t.Fatalf("expected startup buildN4SettingsState on non-Settings tab not to eagerly launch MCP/CLI detection (loading=%v loaded=%v)", loadingOffSettings, loadedOffSettings)
	}

	// Opening Settings on an unrelated category (General/Network/Security) must
	// still keep MCP/CLI host probing lazy.
	a.activeNav = navSettings
	a.settingsCategory = settingsCatSecurity
	_ = a.buildN4SettingsState()
	_, _ = a.aiAgentSidebarMeta()
	a.mcp.mu.Lock()
	loadingOnSecurity := a.mcp.loading
	loadedOnSecurity := a.mcp.loaded
	a.mcp.mu.Unlock()
	if loadingOnSecurity || loadedOnSecurity {
		t.Fatalf("expected Settings -> Security not to eagerly launch MCP/CLI detection (loading=%v loaded=%v)", loadingOnSecurity, loadedOnSecurity)
	}

	// Navigating to Settings -> AI Agent MUST load MCP state on demand.
	a.settingsCategory = settingsCatAIAgent
	_ = a.buildN4SettingsState()
	a.mcp.mu.Lock()
	triggered := a.mcp.loading || a.mcp.loaded
	a.mcp.mu.Unlock()
	if !triggered {
		t.Fatal("expected buildN4SettingsState on Settings -> AI Agent to trigger lazy MCP settings load")
	}
	// Wait for the spawned refreshMCPSettingsAsync goroutine to complete before
	// t.TempDir() cleanup runs so there is no goroutine/filesystem cleanup race.
	waitForMCPSettingsIdle(t, a)
}
