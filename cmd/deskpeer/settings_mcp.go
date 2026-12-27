package main

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/mcpsrv"
)

type mcpSettingsState struct {
	mu              sync.Mutex
	selfHealOnce    sync.Once
	loaded          bool
	loading         bool
	busy            bool
	readOnly        bool
	showUndetected  bool
	commandLine     string
	serverURL       string
	mcpAuthReady    bool
	desktopMintable bool
	snippet         string
	status          string
	statusNeutral   bool
	errText         string
	clients         []mcpsrv.ClientTarget

	testHomeDir       string
	testAppDataDir    string
	testExecutable    string
	testGuardrailPath string
	testAuditPath     string

	guardrailsLoaded  bool
	guardrailPolicy   hostsession.MCPGuardrailPolicy
	guardrailDraft    string
	guardrailStatus   string
	guardrailError    string
	auditEntries      []hostsession.MCPAuditEntry
	showAuditTimeline bool
}

func (a *app) ensureMCPSettingsState() *mcpSettingsState {
	a.settingsStateMu.Lock()
	defer a.settingsStateMu.Unlock()
	if a.mcp == nil {
		a.mcp = &mcpSettingsState{}
	}
	return a.mcp
}

func (a *app) getMCPSettingsState() *mcpSettingsState {
	a.settingsStateMu.Lock()
	defer a.settingsStateMu.Unlock()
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

func (a *app) detectedMCPClientMap() map[mcpsrv.ClientID]bool {
	if agSt := a.getAgentCLISettingsState(); agSt != nil {
		agSt.mu.Lock()
		if agSt.detectedOnce && !agSt.detecting && len(agSt.detected) > 0 {
			snap := append([]agentcli.DetectedAgent(nil), agSt.detected...)
			agSt.mu.Unlock()
			return mcpsrv.DetectedCLIsFromAgents(snap)
		}
		agSt.mu.Unlock()
	}
	return mcpsrv.DetectHostCLIs(context.Background())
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
	var detectedCLIs map[mcpsrv.ClientID]bool
	if strings.TrimSpace(homeOverride) == "" {
		detectedCLIs = a.detectedMCPClientMap()
	}
	return exe, args, mcpsrv.InstallOptions{
		HomeDir:      homeOverride,
		AppDataDir:   appDataOverride,
		Executable:   exe,
		Args:         args,
		ReadOnly:     ro,
		WithSkill:    true,
		DetectedCLIs: detectedCLIs,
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
	a.reloadMCPGuardrailsAndAudit(st)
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
	st.statusNeutral = false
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
			st.statusNeutral = false
			if err != nil {
				st.errText = err.Error()
			} else if install {
				if strings.TrimSpace(res.SkillPath) != "" {
					st.status = trf("Installed DeskPeer MCP + Skill for %s.", res.Name)
				} else {
					st.status = trf("Installed DeskPeer MCP for %s.", res.Name)
				}
			} else {
				if strings.TrimSpace(res.SkillPath) != "" {
					st.status = trf("Removed DeskPeer MCP + Skill from %s.", res.Name)
				} else {
					st.status = trf("Removed DeskPeer MCP from %s.", res.Name)
				}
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
	st.statusNeutral = false
	ro := st.readOnly
	st.mu.Unlock()

	go func() {
		_, _, opts := a.mcpInstallOptions(ro)
		targets := mcpsrv.AllClientTargets(opts)
		installed := 0
		installedWithSkill := 0
		var lastErr error
		for _, t := range targets {
			if !t.ClientPresent && !t.MCPInstalled {
				continue
			}
			if res, err := mcpsrv.InstallClient(t.ID, opts); err != nil {
				lastErr = err
			} else {
				installed++
				if strings.TrimSpace(res.SkillPath) != "" {
					installedWithSkill++
				}
			}
		}
		a.refreshMCPSettings()
		a.update(func() {
			st.mu.Lock()
			st.busy = false
			if lastErr != nil {
				st.statusNeutral = false
				st.errText = lastErr.Error()
			} else if installed == 0 {
				st.statusNeutral = true
				st.status = tr("No supported AI clients detected on this device.")
			} else if installedWithSkill == 0 {
				st.statusNeutral = false
				st.status = trf("Installed DeskPeer MCP for %d AI clients.", installed)
			} else {
				st.statusNeutral = false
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
	sort.SliceStable(items, func(i, j int) bool {
		return mcpClientSortRank(items[i]) < mcpClientSortRank(items[j])
	})
	out := uibridge.MCPSettingsState{
		CommandLine:     st.commandLine,
		ServerURL:       st.serverURL,
		MCPAuthReady:    st.mcpAuthReady,
		DesktopMintable: st.desktopMintable,
		ReadOnly:        st.readOnly,
		Busy:            st.busy,
		Status:          st.status,
		StatusNeutral:   st.statusNeutral,
		Error:           st.errText,
		Snippet:         st.snippet,
		ShowUndetected:  st.showUndetected,
		Clients:         items,
	}
	a.populateMCPGuardrailBridgeStateLocked(&out, st)
	return out
}

func mcpClientSortRank(item uibridge.MCPClientItem) int {
	switch {
	case item.MCPInstalled:
		return 0
	case item.ClientPresent:
		return 1
	default:
		return 2
	}
}

func (a *app) buildBridgeMCPSettingsActions() uibridge.MCPSettingsActions {
	return uibridge.MCPSettingsActions{
		Refresh: func() {
			st := a.ensureMCPSettingsState()
			st.mu.Lock()
			isTest := strings.TrimSpace(st.testHomeDir) != ""
			if !isTest {
				st.loading = true
			}
			st.mu.Unlock()
			if !isTest {
				agentcli.InvalidateDetectCache()
				// Trigger a single fresh host CLI detection; its completion callback
				// refreshes the MCP card with the updated DetectedCLIs snapshot.
				a.ensureAgentCLISettingsState()
				a.detectAgentCLIsAsync(true)
				return
			}
			a.refreshMCPSettingsAsync()
		},
		SetReadOnly: a.setMCPReadOnly,
		SetShowUndetected: func(show bool) {
			st := a.ensureMCPSettingsState()
			st.mu.Lock()
			st.showUndetected = show
			st.mu.Unlock()
		},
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
		SetGuardrailMode:      a.setMCPGuardrailMode,
		SetAllowDestructiveFS: a.setMCPAllowDestructiveFS,
		SetGuardrailRuleDraft: a.setMCPGuardrailRuleDraft,
		AddGuardrailRule:      a.addMCPGuardrailRule,
		RemoveGuardrailRule:   a.removeMCPGuardrailRule,
		ResetGuardrails:       a.resetMCPGuardrails,
		SetShowAuditTimeline:  a.setMCPShowAuditTimeline,
		RefreshAudit:          a.refreshMCPAudit,
		ClearAudit:            a.clearMCPAudit,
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
