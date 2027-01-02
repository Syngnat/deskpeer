package main

import (
	"context"
	"fmt"
	"path/filepath"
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
	readOnly             bool
	showUndetected       bool
	showAllMagpieManaged bool
	commandLine          string
	portableCommand bool
	serverURL       string
	mcpAuthReady    bool
	desktopMintable bool
	snippet         string
	status          string
	statusNeutral   bool
	errText         string
	clients         []mcpsrv.ClientTarget

	testHomeDir           string
	testAppDataDir        string
	testGOOS              string
	testExecutable        string
	testPathCandidateDirs []string
	testSkipSelfHeal      bool
	testGuardrailPath     string
	testAuditPath         string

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
		skip := st.testSkipSelfHeal
		opts := mcpsrv.InstallOptions{
			HomeDir:    st.testHomeDir,
			AppDataDir: st.testAppDataDir,
			GOOS:       st.testGOOS,
			Executable: st.testExecutable,
		}
		st.mu.Unlock()
		if skip {
			return
		}
		_, _ = mcpsrv.SelfHealInstalledClients(opts)
	})
}

func (a *app) detectedMCPClientMap() map[mcpsrv.ClientID]bool {
	if agSt := a.getAgentCLISettingsState(); agSt != nil {
		agSt.mu.Lock()
		waitCh := agSt.detectDone
		if agSt.detectedOnce && !agSt.detecting {
			snap := append([]agentcli.DetectedAgent(nil), agSt.detected...)
			agSt.mu.Unlock()
			return mcpsrv.DetectedCLIsFromAgents(snap)
		}
		agSt.mu.Unlock()
		if waitCh != nil {
			<-waitCh
			agSt.mu.Lock()
			snap := append([]agentcli.DetectedAgent(nil), agSt.detected...)
			agSt.mu.Unlock()
			return mcpsrv.DetectedCLIsFromAgents(snap)
		}
	}
	return mcpsrv.DetectHostCLIs(context.Background())
}

func (a *app) mcpInstallOptions(ro bool) (string, []string, bool, mcpsrv.InstallOptions) {
	st := a.ensureMCPSettingsState()
	st.mu.Lock()
	homeOverride := st.testHomeDir
	appDataOverride := st.testAppDataDir
	goosOverride := st.testGOOS
	exeOverride := st.testExecutable
	pathDirsOverride := append([]string(nil), st.testPathCandidateDirs...)
	st.mu.Unlock()

	var (
		exe      string
		args     []string
		portable bool
	)
	if strings.TrimSpace(exeOverride) != "" {
		exe, args = mcpsrv.ExecutableAndArgsForPath(exeOverride, ro)
		portable = mcpsrv.IsPortableCommand(exe)
	} else {
		exe, args, portable = mcpsrv.PreferredExecutableAndArgs(ro)
	}
	var detectedCLIs map[mcpsrv.ClientID]bool
	if strings.TrimSpace(homeOverride) == "" {
		detectedCLIs = a.detectedMCPClientMap()
	} else if len(pathDirsOverride) == 0 {
		// Isolate test PATH probing away from host /opt/homebrew/bin & /usr/local/bin.
		pathDirsOverride = []string{filepath.Join(homeOverride, ".local", "bin")}
	}
	return exe, args, portable, mcpsrv.InstallOptions{
		HomeDir:           homeOverride,
		AppDataDir:        appDataOverride,
		GOOS:              goosOverride,
		Executable:        exe,
		Args:              args,
		ReadOnly:          ro,
		WithSkill:         true,
		DetectedCLIs:      detectedCLIs,
		PathCandidateDirs: pathDirsOverride,
	}
}

func (a *app) refreshMCPSettings() {
	a.runMCPSelfHealOnce()

	st := a.ensureMCPSettingsState()
	st.mu.Lock()
	ro := st.readOnly
	st.mu.Unlock()

	exe, args, portable, opts := a.mcpInstallOptions(ro)
	cmdLine := exe + " " + strings.Join(args, " ")
	targets := mcpsrv.AllClientTargets(opts)
	snippet := mcpsrv.GenericMCPSnippet(opts)
	mcpReady, desktopMintable := mcpsrv.HasActiveSessionFile()
	serverURL := mcpsrv.ResolveServerURL("")

	st.mu.Lock()
	st.loaded = true
	st.loading = false
	st.commandLine = cmdLine
	st.portableCommand = portable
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
	if st.busy {
		st.mu.Unlock()
		return
	}
	st.busy = true
	st.readOnly = ro
	st.errText = ""
	st.mu.Unlock()

	go func() {
		a.runMCPSelfHealOnce()
		_, _, _, opts := a.mcpInstallOptions(ro)
		targets := mcpsrv.AllClientTargets(opts)
		var lastErr error
		for _, t := range targets {
			if !t.MCPInstalled || t.ManagedBy != "" {
				continue
			}
			if err := mcpsrv.SetClientReadOnly(t.ID, ro, opts); err != nil {
				lastErr = err
			}
		}
		a.refreshMCPSettings()
		a.update(func() {
			st.mu.Lock()
			st.busy = false
			if lastErr != nil {
				st.errText = lastErr.Error()
			}
			st.mu.Unlock()
		})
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
		a.runMCPSelfHealOnce()
		st.mu.Lock()
		isTest := strings.TrimSpace(st.testHomeDir) != "" || strings.TrimSpace(st.testExecutable) != ""
		st.mu.Unlock()
		if install && !isTest {
			_, _ = mcpsrv.EnsureCLIOnPath(mcpsrv.PathCLIOptions{})
		}
		_, _, _, opts := a.mcpInstallOptions(ro)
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
		a.runMCPSelfHealOnce()
		st.mu.Lock()
		isTest := strings.TrimSpace(st.testHomeDir) != "" || strings.TrimSpace(st.testExecutable) != ""
		st.mu.Unlock()
		if !isTest {
			_, _ = mcpsrv.EnsureCLIOnPath(mcpsrv.PathCLIOptions{})
		}
		_, _, _, opts := a.mcpInstallOptions(ro)
		targets := mcpsrv.AllClientTargets(opts)
		installed := 0
		installedWithSkill := 0
		skippedManaged := 0
		magpieManaged := make(map[mcpsrv.ClientID]bool)
		var lastErr error
		for _, t := range targets {
			if (t.ManagedBy != "" || magpieManaged[t.ID]) && !(t.MCPInstalled && t.ConfigIssue != "") {
				skippedManaged++
				continue
			}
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
				if t.ID == mcpsrv.ClientMagpie {
					for _, cid := range res.ManagedClients {
						magpieManaged[cid] = true
					}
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
			} else if installed == 0 && skippedManaged > 0 {
				st.statusNeutral = true
				st.status = tr("Detected clients are already managed by Magpie.")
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
	return a.buildBridgeMCPSettingsStateWithAutoLoad(true)
}

func (a *app) buildBridgeMCPSettingsStateWithAutoLoad(autoLoad bool) uibridge.MCPSettingsState {
	st := a.ensureMCPSettingsState()
	st.mu.Lock()
	if autoLoad && !st.loaded && !st.loading {
		st.loading = true
		exe, args, portable := mcpsrv.PreferredExecutableAndArgs(st.readOnly)
		st.commandLine = exe + " " + strings.Join(args, " ")
		st.portableCommand = portable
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
	nameByID := make(map[mcpsrv.ClientID]string, len(st.clients))
	for _, c := range st.clients {
		nameByID[c.ID] = c.Name
	}
	items := make([]uibridge.MCPClientItem, 0, len(st.clients))
	for _, c := range st.clients {
		var managedNames []string
		if len(c.ManagedClients) > 0 {
			managedNames = make([]string, 0, len(c.ManagedClients))
			for _, cid := range c.ManagedClients {
				if nm := strings.TrimSpace(nameByID[cid]); nm != "" {
					managedNames = append(managedNames, nm)
				} else {
					managedNames = append(managedNames, string(cid))
				}
			}
		}
		items = append(items, uibridge.MCPClientItem{
			ID:                 string(c.ID),
			Name:               c.Name,
			ConfigPath:         c.ConfigPath,
			SkillPath:          c.SkillPath,
			ClientPresent:      c.ClientPresent,
			MCPInstalled:       c.MCPInstalled,
			SkillInstalled:     c.SkillInstalled,
			ManagedBy:          c.ManagedBy,
			ManagedCount:       len(c.ManagedClients),
			ManagedClientNames: managedNames,
			ConfigIssue:        c.ConfigIssue,
			ConfiguredCommand:  c.ConfiguredCommand,
		})
	}
	sort.SliceStable(items, func(i, j int) bool {
		return mcpClientSortRank(items[i]) < mcpClientSortRank(items[j])
	})
	out := uibridge.MCPSettingsState{
		CommandLine:     st.commandLine,
		PortableCommand: st.portableCommand,
		ServerURL:       st.serverURL,
		MCPAuthReady:    st.mcpAuthReady,
		DesktopMintable: st.desktopMintable,
		ReadOnly:        st.readOnly,
		Busy:            st.busy || st.loading,
		Status:          st.status,
		StatusNeutral:   st.statusNeutral,
		Error:           st.errText,
		Snippet:              st.snippet,
		ShowUndetected:       st.showUndetected,
		ShowAllMagpieManaged: st.showAllMagpieManaged,
		Clients:              items,
	}
	a.populateMCPGuardrailBridgeStateLocked(&out, st)
	return out
}

func mcpClientSortRank(item uibridge.MCPClientItem) int {
	switch {
	case item.ID == string(mcpsrv.ClientMagpie) && item.MCPInstalled:
		return 0
	case item.MCPInstalled:
		return 1
	case item.ManagedBy != "":
		return 2
	case item.ID == string(mcpsrv.ClientMagpie) && item.ClientPresent:
		return 3
	case item.ClientPresent:
		return 4
	default:
		return 5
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
		SetShowAllMagpieManaged: func(show bool) {
			st := a.ensureMCPSettingsState()
			st.mu.Lock()
			st.showAllMagpieManaged = show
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
	st := a.buildBridgeMCPSettingsStateWithAutoLoad(false)
	installed, hasIssue := uibridge.EffectiveMCPClientCount(st.Clients)
	if installed > 0 {
		if hasIssue {
			return fmt.Sprintf("%d MCP", installed), badgeDanger
		}
		return fmt.Sprintf("%d MCP", installed), badgeSuccess
	}
	return tr("MCP"), badgeAccent
}
