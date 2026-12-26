package main

import (
	"fmt"
	"strings"
	"sync"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/mcpsrv"
)

type mcpSettingsState struct {
	mu              sync.Mutex
	selfHealOnce    sync.Once
	loaded          bool
	loading         bool
	busy            bool
	readOnly        bool
	commandLine     string
	serverURL       string
	mcpAuthReady    bool
	desktopMintable bool
	snippet         string
	status          string
	errText         string
	clients         []mcpsrv.ClientTarget

	testHomeDir    string
	testAppDataDir string
	testExecutable string
}

func (a *app) ensureMCPSettingsState() *mcpSettingsState {
	if a.mcp == nil {
		a.mcp = &mcpSettingsState{}
	}
	return a.mcp
}

func (a *app) runMCPSelfHealOnce() {
	st := a.ensureMCPSettingsState()
	st.selfHealOnce.Do(func() {
		st.mu.Lock()
		opts := mcpsrv.InstallOptions{
			HomeDir:    st.testHomeDir,
			AppDataDir: st.testAppDataDir,
			Executable: st.testExecutable,
		}
		st.mu.Unlock()
		_, _ = mcpsrv.SelfHealInstalledClients(opts)
	})
}

func (a *app) mcpInstallOptions(ro bool) (string, []string, mcpsrv.InstallOptions) {
	st := a.ensureMCPSettingsState()
	st.mu.Lock()
	homeOverride := st.testHomeDir
	appDataOverride := st.testAppDataDir
	exeOverride := st.testExecutable
	st.mu.Unlock()

	var (
		exe  string
		args []string
	)
	if strings.TrimSpace(exeOverride) != "" {
		exe, args = mcpsrv.ExecutableAndArgsForPath(exeOverride, ro)
	} else {
		exe, args = mcpsrv.DefaultExecutableAndArgs(ro)
	}
	return exe, args, mcpsrv.InstallOptions{
		HomeDir:    homeOverride,
		AppDataDir: appDataOverride,
		Executable: exe,
		Args:       args,
		ReadOnly:   ro,
		WithSkill:  true,
	}
}

func (a *app) refreshMCPSettings() {
	a.runMCPSelfHealOnce()

	st := a.ensureMCPSettingsState()
	st.mu.Lock()
	ro := st.readOnly
	st.mu.Unlock()

	exe, args, opts := a.mcpInstallOptions(ro)
	cmdLine := exe + " " + strings.Join(args, " ")
	targets := mcpsrv.AllClientTargets(opts)
	snippet := mcpsrv.GenericMCPSnippet(opts)
	mcpReady, desktopMintable := mcpsrv.HasActiveSessionFile()
	serverURL := mcpsrv.ResolveServerURL("")

	st.mu.Lock()
	st.loaded = true
	st.loading = false
	st.commandLine = cmdLine
	st.serverURL = serverURL
	st.mcpAuthReady = mcpReady
	st.desktopMintable = desktopMintable
	st.snippet = snippet
	st.clients = targets
	st.mu.Unlock()
}

func (a *app) refreshMCPSettingsAsync() {
	go func() {
		a.refreshMCPSettings()
		a.update(func() {})
	}()
}

func (a *app) setMCPReadOnly(ro bool) {
	st := a.ensureMCPSettingsState()
	st.mu.Lock()
	st.readOnly = ro
	installedIDs := make([]mcpsrv.ClientID, 0, len(st.clients))
	for _, c := range st.clients {
		if c.MCPInstalled {
			installedIDs = append(installedIDs, c.ID)
		}
	}
	st.mu.Unlock()

	go func() {
		if len(installedIDs) > 0 {
			_, _, opts := a.mcpInstallOptions(ro)
			for _, id := range installedIDs {
				_, _ = mcpsrv.InstallClient(id, opts)
			}
		}
		a.refreshMCPSettings()
		a.update(func() {})
	}()
}

func (a *app) installMCPClientAsync(clientID string, install bool) {
	st := a.ensureMCPSettingsState()
	st.mu.Lock()
	if st.busy {
		st.mu.Unlock()
		return
	}
	st.busy = true
	st.errText = ""
	st.status = ""
	ro := st.readOnly
	st.mu.Unlock()

	go func() {
		_, _, opts := a.mcpInstallOptions(ro)
		var (
			res mcpsrv.ClientTarget
			err error
		)
		if install {
			res, err = mcpsrv.InstallClient(mcpsrv.ClientID(clientID), opts)
		} else {
			res, err = mcpsrv.UninstallClient(mcpsrv.ClientID(clientID), opts)
		}
		a.refreshMCPSettings()
		a.update(func() {
			st.mu.Lock()
			st.busy = false
			if err != nil {
				st.errText = err.Error()
			} else if install {
				st.status = trf("Installed DeskPeer MCP + Skill for %s.", res.Name)
			} else {
				st.status = trf("Removed DeskPeer MCP + Skill from %s.", res.Name)
			}
			st.mu.Unlock()
		})
	}()
}

func (a *app) installAllDetectedMCPClientsAsync() {
	st := a.ensureMCPSettingsState()
	st.mu.Lock()
	if st.busy {
		st.mu.Unlock()
		return
	}
	st.busy = true
	st.errText = ""
	st.status = ""
	ro := st.readOnly
	st.mu.Unlock()

	go func() {
		_, _, opts := a.mcpInstallOptions(ro)
		targets := mcpsrv.AllClientTargets(opts)
		installed := 0
		var lastErr error
		for _, t := range targets {
			if !t.ClientPresent {
				continue
			}
			if _, err := mcpsrv.InstallClient(t.ID, opts); err != nil {
				lastErr = err
			} else {
				installed++
			}
		}
		if installed == 0 && lastErr == nil {
			for _, id := range []mcpsrv.ClientID{mcpsrv.ClientClaudeCode, mcpsrv.ClientCodex, mcpsrv.ClientAntigravity} {
				if _, err := mcpsrv.InstallClient(id, opts); err == nil {
					installed++
				}
			}
		}
		a.refreshMCPSettings()
		a.update(func() {
			st.mu.Lock()
			st.busy = false
			if lastErr != nil {
				st.errText = lastErr.Error()
			} else {
				st.status = trf("Installed DeskPeer MCP + Skill for %d AI clients.", installed)
			}
			st.mu.Unlock()
		})
	}()
}

func (a *app) buildBridgeMCPSettingsState() uibridge.MCPSettingsState {
	st := a.ensureMCPSettingsState()
	st.mu.Lock()
	if !st.loaded && !st.loading {
		st.loading = true
		exe, args := mcpsrv.DefaultExecutableAndArgs(st.readOnly)
		st.commandLine = exe + " " + strings.Join(args, " ")
		st.snippet = mcpsrv.GenericMCPSnippet(mcpsrv.InstallOptions{
			Executable: exe,
			Args:       args,
			ReadOnly:   st.readOnly,
			WithSkill:  true,
		})
		st.mu.Unlock()
		a.refreshMCPSettingsAsync()
		st.mu.Lock()
	}
	defer st.mu.Unlock()
	items := make([]uibridge.MCPClientItem, 0, len(st.clients))
	for _, c := range st.clients {
		items = append(items, uibridge.MCPClientItem{
			ID:             string(c.ID),
			Name:           c.Name,
			ConfigPath:     c.ConfigPath,
			SkillPath:      c.SkillPath,
			ClientPresent:  c.ClientPresent,
			MCPInstalled:   c.MCPInstalled,
			SkillInstalled: c.SkillInstalled,
		})
	}
	return uibridge.MCPSettingsState{
		CommandLine:     st.commandLine,
		ServerURL:       st.serverURL,
		MCPAuthReady:    st.mcpAuthReady,
		DesktopMintable: st.desktopMintable,
		ReadOnly:        st.readOnly,
		Busy:            st.busy,
		Status:          st.status,
		Error:           st.errText,
		Snippet:         st.snippet,
		Clients:         items,
	}
}

func (a *app) buildBridgeMCPSettingsActions() uibridge.MCPSettingsActions {
	return uibridge.MCPSettingsActions{
		Refresh:     a.refreshMCPSettingsAsync,
		SetReadOnly: a.setMCPReadOnly,
		InstallClient: func(id string) {
			a.installMCPClientAsync(id, true)
		},
		UninstallClient: func(id string) {
			a.installMCPClientAsync(id, false)
		},
		InstallAllDetected: a.installAllDetectedMCPClientsAsync,
		CopyCommand: func() {
			s := a.buildBridgeMCPSettingsState()
			if s.CommandLine != "" {
				_ = clipboard.New().Write(clipboard.KindText, []byte(s.CommandLine))
				a.showToast(tr("MCP command copied"), badgeSuccess)
			}
		},
		CopySnippet: func() {
			s := a.buildBridgeMCPSettingsState()
			if s.Snippet != "" {
				_ = clipboard.New().Write(clipboard.KindText, []byte(s.Snippet))
				a.showToast(tr("MCP JSON config copied"), badgeSuccess)
			}
		},
	}
}

func (a *app) aiAgentSidebarMeta() (string, badgeTone) {
	st := a.buildBridgeMCPSettingsState()
	installed := 0
	for _, c := range st.Clients {
		if c.MCPInstalled {
			installed++
		}
	}
	if installed > 0 {
		return fmt.Sprintf("%d MCP", installed), badgeSuccess
	}
	return tr("MCP"), badgeAccent
}
