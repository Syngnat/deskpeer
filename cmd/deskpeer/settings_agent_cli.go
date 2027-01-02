package main

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

type agentCLISettingsState struct {
	mu              sync.Mutex
	loaded          bool
	detecting       bool
	detectDone      chan struct{}
	detectedOnce    bool
	redetectPending bool
	redetectForce   bool
	policy               agentcli.Policy
	detected             []agentcli.DetectedAgent
	discoveredWorkspaces []protocol.AgentDiscoveredWorkspace

	draftRootPath    string
	addFormOpen      bool
	draftName        string
	draftBinary      string
	draftMode        int // 0=pty_only, 1=prompt_flag
	draftPromptArgs  string
	draftPtyArgs     string
	editingAgentID   string
	editCustom       bool
	editName         string
	editBinaryPath   string
	editDefaultModel string
	editCustomMode   int // 0=pty_only, 1=prompt_flag
	editPromptArgs   string
	editPtyArgs      string
	editExtraArgs    string
	statusText       string
	errText          string

	detectFn             func(context.Context, agentcli.Policy, bool) []agentcli.DetectedAgent
	discoverWorkspacesFn func(agentcli.Policy) []protocol.AgentDiscoveredWorkspace
	pickDirFn            func() ([]string, error)
	pickFileFn           func() ([]string, error)
}

func (a *app) ensureAgentCLISettingsState() *agentCLISettingsState {
	a.settingsStateMu.Lock()
	defer a.settingsStateMu.Unlock()
	if a.agentCLI == nil {
		a.agentCLI = &agentCLISettingsState{
			policy: agentcli.DefaultPolicy(),
		}
	}
	return a.agentCLI
}

func (a *app) getAgentCLISettingsState() *agentCLISettingsState {
	a.settingsStateMu.Lock()
	defer a.settingsStateMu.Unlock()
	return a.agentCLI
}

func isWorkspacePathAllowed(path string, roots []string) bool {
	if len(roots) == 0 || strings.TrimSpace(path) == "" {
		return false
	}
	if _, err := agentcli.ValidateWorkspaceDir(path, roots); err == nil {
		return true
	}
	return uibridge.IsPathWithinAnyRoot(path, roots)
}

func reconcileDetectedWithPolicy(detected []agentcli.DetectedAgent, pol agentcli.Policy) {
	for i := range detected {
		if cfg, ok := pol.FindAgentConfig(detected[i].ID); ok {
			detected[i].Enabled = cfg.Enabled
			if cfg.Name != "" {
				detected[i].Name = cfg.Name
			}
			if cfg.DefaultModel != "" {
				detected[i].DefaultModel = cfg.DefaultModel
			}
			if len(cfg.ExtraArgs) > 0 {
				detected[i].ExtraArgs = append([]string(nil), cfg.ExtraArgs...)
			}
		}
	}
}

func (a *app) loadAgentCLISettings() {
	st := a.ensureAgentCLISettingsState()
	pol, err := agentcli.LoadPolicy(agentcli.PolicyPath())
	st.mu.Lock()
	if err == nil {
		st.policy = pol
		st.errText = ""
	} else {
		st.policy = agentcli.DefaultPolicy()
		st.errText = readableError(err)
	}
	st.loaded = true
	reconcileDetectedWithPolicy(st.detected, st.policy)
	for i := range st.discoveredWorkspaces {
		st.discoveredWorkspaces[i].Allowed = isWorkspacePathAllowed(st.discoveredWorkspaces[i].Path, st.policy.AllowedRoots)
	}
	discoverFn := st.discoverWorkspacesFn
	polSnapshot := st.policy
	st.mu.Unlock()
	if discoverFn != nil {
		foundWS := discoverFn(polSnapshot)
		st.mu.Lock()
		for i := range foundWS {
			foundWS[i].Allowed = isWorkspacePathAllowed(foundWS[i].Path, st.policy.AllowedRoots)
		}
		st.discoveredWorkspaces = foundWS
		st.mu.Unlock()
	}
}

func (a *app) ensureAgentCLISettingsLoaded() *agentCLISettingsState {
	st := a.ensureAgentCLISettingsState()
	st.mu.Lock()
	loaded := st.loaded
	st.mu.Unlock()
	if !loaded {
		a.loadAgentCLISettings()
	}
	return st
}

func (a *app) detectAgentCLIsAsync(force bool) {
	st := a.ensureAgentCLISettingsLoaded()
	if force {
		polPath := agentcli.PolicyPath()
		if _, statErr := os.Stat(polPath); statErr == nil {
			if diskPol, err := agentcli.LoadPolicy(polPath); err == nil {
				st.mu.Lock()
				st.policy = diskPol
				reconcileDetectedWithPolicy(st.detected, st.policy)
				st.mu.Unlock()
			}
		}
	}
	st.mu.Lock()
	if st.detecting {
		if force {
			st.redetectPending = true
			st.redetectForce = true
		}
		st.mu.Unlock()
		return
	}
	if !force && st.detectedOnce {
		st.mu.Unlock()
		return
	}
	st.detecting = true
	doneCh := make(chan struct{})
	st.detectDone = doneCh
	st.redetectPending = false
	st.redetectForce = false
	pol := st.policy
	detectFn := st.detectFn
	discoverFn := st.discoverWorkspacesFn
	st.mu.Unlock()

	if detectFn == nil {
		detectFn = agentcli.DetectCached
	}
	go func() {
		var closeOnce sync.Once
		signalDone := func() {
			closeOnce.Do(func() { close(doneCh) })
		}
		defer signalDone()
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		found := detectFn(ctx, pol, force)
		var workspaces []protocol.AgentDiscoveredWorkspace
		if discoverFn != nil {
			workspaces = discoverFn(pol)
		}
		a.update(func() {
			st.mu.Lock()
			reconcileDetectedWithPolicy(found, st.policy)
			st.detected = found
			for i := range workspaces {
				workspaces[i].Allowed = isWorkspacePathAllowed(workspaces[i].Path, st.policy.AllowedRoots)
			}
			st.discoveredWorkspaces = workspaces
			st.detecting = false
			st.detectedOnce = true
			if st.detectDone == doneCh {
				st.detectDone = nil
			}
			signalDone()
			pending := st.redetectPending
			pendingForce := st.redetectForce
			st.redetectPending = false
			st.redetectForce = false
			if force && !pending {
				avail := 0
				for _, item := range found {
					if item.Available {
						avail++
					}
				}
				st.statusText = trf("Detected %d AI Agent(s) on this device.", avail)
				st.errText = ""
			}
			st.mu.Unlock()
			if pending {
				a.detectAgentCLIsAsync(pendingForce)
			} else if mcpSt := a.getMCPSettingsState(); mcpSt != nil {
				mcpSt.mu.Lock()
				shouldSyncMCP := (mcpSt.loaded || mcpSt.loading) && strings.TrimSpace(mcpSt.testHomeDir) == ""
				mcpSt.mu.Unlock()
				if shouldSyncMCP {
					a.refreshMCPSettingsAsync()
				}
			}
		})
	}()
}

func (a *app) mutateAgentCLIPolicy(mutate func(*agentcli.Policy) error, statusMsg string, reDetect bool) {
	st := a.ensureAgentCLISettingsLoaded()
	polPath := agentcli.PolicyPath()
	var diskPol agentcli.Policy
	hasDiskPol := false
	if _, statErr := os.Stat(polPath); statErr == nil {
		if loaded, err := agentcli.LoadPolicy(polPath); err == nil {
			diskPol = loaded
			hasDiskPol = true
		}
	}

	st.mu.Lock()
	next := st.policy
	if hasDiskPol {
		next = diskPol
	}
	next.AllowedRoots = append([]string(nil), next.AllowedRoots...)
	next.Agents = append([]agentcli.AgentConfig(nil), next.Agents...)
	if err := mutate(&next); err != nil {
		st.errText = err.Error()
		st.statusText = ""
		st.mu.Unlock()
		return
	}
	if err := agentcli.SavePolicy(polPath, next); err != nil {
		st.errText = readableError(err)
		st.statusText = ""
		st.mu.Unlock()
		return
	}
	st.policy = next
	st.errText = ""
	st.statusText = statusMsg
	reconcileDetectedWithPolicy(st.detected, next)
	for i := range st.discoveredWorkspaces {
		st.discoveredWorkspaces[i].Allowed = isWorkspacePathAllowed(st.discoveredWorkspaces[i].Path, next.AllowedRoots)
	}
	st.mu.Unlock()

	if reDetect {
		agentcli.InvalidateDetectCache()
		a.detectAgentCLIsAsync(true)
	}
}

func (a *app) setAgentCLIEnabled(on bool) {
	msg := tr("Remote AI Agent disabled.")
	if on {
		msg = tr("Remote AI Agent enabled.")
	}
	a.mutateAgentCLIPolicy(func(p *agentcli.Policy) error {
		p.Enabled = on
		return nil
	}, msg, false)
	if on {
		a.detectAgentCLIsAsync(false)
	}
}

func (a *app) setAgentCLIAllowExternalGuest(on bool) {
	msg := tr("External guest AI Agent access disabled.")
	if on {
		msg = tr("External guest AI Agent access enabled.")
	}
	a.mutateAgentCLIPolicy(func(p *agentcli.Policy) error {
		p.AllowExternalGuest = on
		return nil
	}, msg, false)
}

func (a *app) toggleAgentCLIEntry(id string, on bool) {
	a.mutateAgentCLIPolicy(func(p *agentcli.Policy) error {
		return p.SetAgentEnabled(id, on)
	}, tr("AI Agent whitelist updated."), false)
}

func (a *app) removeCustomAgentCLI(id string) {
	a.mutateAgentCLIPolicy(func(p *agentcli.Policy) error {
		if !p.RemoveCustomAgent(id) {
			return fmt.Errorf("custom agent %q not found", id)
		}
		return nil
	}, tr("Custom AI Agent removed."), true)
}

func (a *app) startEditAgentCLI(id string) {
	st := a.ensureAgentCLISettingsLoaded()
	id = strings.ToLower(strings.TrimSpace(id))
	if id == "" {
		return
	}
	st.mu.Lock()
	if st.editingAgentID == id {
		st.editingAgentID = ""
		st.errText = ""
		st.mu.Unlock()
		return
	}
	st.addFormOpen = false
	st.editingAgentID = id
	st.editCustom = false
	st.editName = ""
	st.editBinaryPath = ""
	st.editDefaultModel = ""
	st.editCustomMode = 0
	st.editPromptArgs = ""
	st.editPtyArgs = ""
	st.editExtraArgs = ""
	if cfg, ok := st.policy.FindAgentConfig(id); ok {
		st.editCustom = cfg.Kind == agentcli.KindCustom
		st.editName = cfg.Name
		st.editBinaryPath = cfg.BinaryPath
		st.editDefaultModel = cfg.DefaultModel
		if cfg.CustomMode == agentcli.CustomModePromptFlag {
			st.editCustomMode = 1
		} else if cfg.CustomMode == agentcli.CustomModeACP {
			st.editCustomMode = 2
		}
		if cfg.CustomMode == agentcli.CustomModeACP {
			st.editPromptArgs = joinArgvTokens(cfg.ACPArgs)
		} else {
			st.editPromptArgs = joinArgvTokens(cfg.PromptArgs)
		}
		st.editPtyArgs = joinArgvTokens(cfg.PTYArgs)
		st.editExtraArgs = joinArgvTokens(cfg.ExtraArgs)
	} else {
		for _, d := range st.detected {
			if strings.EqualFold(d.ID, id) {
				st.editCustom = d.Custom
				st.editName = d.Name
				st.editDefaultModel = d.DefaultModel
				if d.CustomMode == agentcli.CustomModePromptFlag {
					st.editCustomMode = 1
				} else if d.CustomMode == agentcli.CustomModeACP {
					st.editCustomMode = 2
				}
				st.editExtraArgs = joinArgvTokens(d.ExtraArgs)
				break
			}
		}
	}
	st.errText = ""
	st.mu.Unlock()
}

func (a *app) cancelEditAgentCLI() {
	st := a.ensureAgentCLISettingsState()
	st.mu.Lock()
	st.editingAgentID = ""
	st.editCustom = false
	st.errText = ""
	st.mu.Unlock()
}

func (a *app) saveAgentCLIConfig() {
	st := a.ensureAgentCLISettingsLoaded()
	st.mu.Lock()
	id := strings.ToLower(strings.TrimSpace(st.editingAgentID))
	isCustom := st.editCustom
	name := strings.TrimSpace(st.editName)
	bin := strings.TrimSpace(st.editBinaryPath)
	model := strings.TrimSpace(st.editDefaultModel)
	customModeIdx := st.editCustomMode
	promptArgsRaw := st.editPromptArgs
	ptyArgsRaw := st.editPtyArgs
	extraRaw := st.editExtraArgs
	detectedEnabled := false
	for _, d := range st.detected {
		if strings.EqualFold(d.ID, id) {
			detectedEnabled = d.Enabled
			if d.Custom {
				isCustom = true
			}
			break
		}
	}
	st.mu.Unlock()

	if id == "" {
		return
	}
	extraArgs := splitArgvTokens(extraRaw)
	customMode := agentcli.CustomModePTYOnly
	var promptArgs, acpArgs []string
	switch customModeIdx {
	case 1:
		customMode = agentcli.CustomModePromptFlag
		promptArgs = splitArgvTokens(promptArgsRaw)
	case 2:
		customMode = agentcli.CustomModeACP
		acpArgs = splitArgvTokens(promptArgsRaw)
	}
	ptyArgs := splitArgvTokens(ptyArgsRaw)

	a.mutateAgentCLIPolicy(func(p *agentcli.Policy) error {
		if existing, ok := p.FindAgentConfig(id); ok && (existing.Kind == agentcli.KindCustom || isCustom) {
			if name != "" {
				existing.Name = name
			}
			existing.Kind = agentcli.KindCustom
			existing.BinaryPath = bin
			existing.CustomMode = customMode
			existing.PromptArgs = promptArgs
			existing.ACPArgs = acpArgs
			existing.PTYArgs = ptyArgs
			existing.ExtraArgs = extraArgs
			return p.UpsertCustomAgent(existing)
		}
		override := agentcli.AgentConfig{
			ID:           id,
			Kind:         id,
			Enabled:      detectedEnabled,
			BinaryPath:   bin,
			DefaultModel: model,
			ExtraArgs:    extraArgs,
		}
		if existing, ok := p.FindAgentConfig(id); ok {
			override.Name = existing.Name
			override.Enabled = existing.Enabled
			override.DefaultMode = existing.DefaultMode
		} else if bin != "" {
			override.Enabled = true
		}
		return p.UpsertAgentOverride(override)
	}, tr("AI Agent configuration saved."), true)

	st.mu.Lock()
	if st.errText == "" {
		st.editingAgentID = ""
		st.editCustom = false
	}
	st.mu.Unlock()
}

func (a *app) pickAgentBinaryFile(apply func(string)) {
	st := a.ensureAgentCLISettingsState()
	st.mu.Lock()
	picker := st.pickFileFn
	st.mu.Unlock()
	if picker == nil {
		parent := a.win
		picker = func() ([]string, error) {
			return mygo.Dialog.Open(mygo.OpenDialogOptions{
				Parent: parent,
				Title:  tr("Select AI Agent executable"),
			})
		}
	}
	go func() {
		paths, err := picker()
		if err != nil {
			a.update(func() {
				st.mu.Lock()
				st.errText = readableError(err)
				st.mu.Unlock()
			})
			return
		}
		if len(paths) == 0 {
			return
		}
		chosen := strings.TrimSpace(paths[0])
		if chosen == "" {
			return
		}
		a.update(func() {
			if apply != nil {
				apply(chosen)
			}
		})
	}()
}

func (a *app) addCustomAgentCLI() {
	st := a.ensureAgentCLISettingsState()
	st.mu.Lock()
	name := strings.TrimSpace(st.draftName)
	bin := strings.TrimSpace(st.draftBinary)
	modeIdx := st.draftMode
	promptArgsRaw := st.draftPromptArgs
	ptyArgsRaw := st.draftPtyArgs
	st.mu.Unlock()

	customMode := agentcli.CustomModePTYOnly
	var promptArgs, acpArgs []string
	switch modeIdx {
	case 1:
		customMode = agentcli.CustomModePromptFlag
		promptArgs = splitArgvTokens(promptArgsRaw)
	case 2:
		customMode = agentcli.CustomModeACP
		acpArgs = splitArgvTokens(promptArgsRaw)
	}
	ptyArgs := splitArgvTokens(ptyArgsRaw)

	cfg := agentcli.AgentConfig{
		Name:       name,
		Kind:       agentcli.KindCustom,
		Enabled:    true,
		BinaryPath: bin,
		CustomMode: customMode,
		PromptArgs: promptArgs,
		ACPArgs:    acpArgs,
		PTYArgs:    ptyArgs,
	}
	a.mutateAgentCLIPolicy(func(p *agentcli.Policy) error {
		return p.UpsertCustomAgent(cfg)
	}, tr("Custom AI Agent added."), true)

	st.mu.Lock()
	if st.errText == "" {
		st.addFormOpen = false
		st.draftName = ""
		st.draftBinary = ""
		st.draftMode = 0
		st.draftPromptArgs = ""
		st.draftPtyArgs = ""
	}
	st.mu.Unlock()
}

func (a *app) pickAllowedAgentDir() {
	st := a.ensureAgentCLISettingsState()
	st.mu.Lock()
	picker := st.pickDirFn
	st.mu.Unlock()
	if picker == nil {
		parent := a.win
		picker = func() ([]string, error) {
			return mygo.Dialog.Open(mygo.OpenDialogOptions{
				Parent:            parent,
				Title:             tr("Select allowed workspace directory"),
				Directory:         true,
				CreateDirectories: true,
			})
		}
	}
	go func() {
		paths, err := picker()
		if err != nil {
			a.update(func() {
				st.mu.Lock()
				st.errText = readableError(err)
				st.mu.Unlock()
			})
			return
		}
		if len(paths) == 0 {
			return
		}
		chosen := strings.TrimSpace(paths[0])
		if chosen == "" {
			return
		}
		a.update(func() {
			a.addAllowedAgentDir(chosen)
		})
	}()
}

func (a *app) addDraftAllowedAgentDir() {
	st := a.ensureAgentCLISettingsLoaded()
	st.mu.Lock()
	dir := strings.TrimSpace(st.draftRootPath)
	st.mu.Unlock()
	if dir == "" {
		return
	}
	a.addAllowedAgentDir(dir)
	st.mu.Lock()
	if st.errText == "" {
		st.draftRootPath = ""
	}
	st.mu.Unlock()
}

func (a *app) addAllowedAgentDir(dir string) {
	a.mutateAgentCLIPolicy(func(p *agentcli.Policy) error {
		_, err := p.AddAllowedRoot(dir)
		return err
	}, tr("Allowed workspace directory added."), false)
}

func (a *app) removeAllowedAgentDir(dir string) {
	a.mutateAgentCLIPolicy(func(p *agentcli.Policy) error {
		p.RemoveAllowedRoot(dir)
		return nil
	}, tr("Allowed workspace directory removed."), false)
}

func joinArgvTokens(args []string) string {
	if len(args) == 0 {
		return ""
	}
	parts := make([]string, 0, len(args))
	for _, a := range args {
		if strings.ContainsAny(a, " \t\n\"'") {
			parts = append(parts, `"`+strings.ReplaceAll(a, `"`, `\"`)+`"`)
		} else {
			parts = append(parts, a)
		}
	}
	return strings.Join(parts, " ")
}

func splitArgvTokens(raw string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	runes := []rune(raw)
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if quote != 0 {
			if quote == '"' && r == '\\' && i+1 < len(runes) {
				next := runes[i+1]
				if next == '"' {
					cur.WriteRune('"')
					i++
					continue
				}
				if next == '\\' && i+2 < len(runes) && runes[i+2] == '"' {
					cur.WriteRune('\\')
					i++
					continue
				}
			}
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
			continue
		}
		if r == '\\' && i+1 < len(runes) {
			next := runes[i+1]
			if next == '"' || next == '\'' || next == ' ' || next == '\t' {
				cur.WriteRune(next)
				i++
				continue
			}
			cur.WriteRune(r)
			continue
		}
		if r == '"' || r == '\'' {
			quote = r
			continue
		}
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			flush()
			continue
		}
		cur.WriteRune(r)
	}
	flush()
	return out
}

func (a *app) buildBridgeAgentCLISettingsState() uibridge.AgentCLISettingsState {
	st := a.ensureAgentCLISettingsLoaded()
	st.mu.Lock()
	defer st.mu.Unlock()

	items := make([]uibridge.AgentCLISettingsItem, 0, len(st.detected))
	for _, d := range st.detected {
		cfgBin := ""
		defModel := d.DefaultModel
		extraArgs := d.ExtraArgs
		if cfg, ok := st.policy.FindAgentConfig(d.ID); ok {
			cfgBin = cfg.BinaryPath
			if cfg.DefaultModel != "" {
				defModel = cfg.DefaultModel
			}
			if len(cfg.ExtraArgs) > 0 {
				extraArgs = cfg.ExtraArgs
			}
		}
		items = append(items, uibridge.AgentCLISettingsItem{
			ID:                   d.ID,
			Name:                 d.Name,
			Kind:                 d.Kind,
			BinaryPath:           d.BinaryPath,
			ConfiguredBinaryPath: cfgBin,
			DefaultModel:         defModel,
			ExtraArgs:            joinArgvTokens(extraArgs),
			Version:              d.Version,
			Detected:             d.Available,
			Enabled:              d.Enabled,
			Custom:               d.Custom,
			SupportsStream:       d.SupportsStream,
			SupportsPty:          d.SupportsPTY,
			Mode:                 d.CustomMode,
			StatusReason:         d.StatusReason,
		})
	}
	sort.SliceStable(items, func(i, j int) bool {
		return agentCLISettingsSortRank(items[i]) < agentCLISettingsSortRank(items[j])
	})
	discovered := make([]uibridge.AgentDiscoveredWorkspaceOption, 0, len(st.discoveredWorkspaces))
	for _, ws := range st.discoveredWorkspaces {
		discovered = append(discovered, uibridge.AgentDiscoveredWorkspaceOption{
			Path:         ws.Path,
			AgentIDs:     append([]string(nil), ws.AgentIDs...),
			Allowed:      ws.Allowed,
			SessionCount: ws.SessionCount,
			LastUsedAt:   ws.LastUsedAt,
		})
	}
	return uibridge.AgentCLISettingsState{
		Enabled:              st.policy.Enabled,
		AllowExternalGuest:   st.policy.AllowExternalGuest,
		Detecting:            st.detecting,
		Agents:               items,
		AllowedRoots:         append([]string(nil), st.policy.AllowedRoots...),
		DiscoveredWorkspaces: discovered,
		DraftRootPath:      st.draftRootPath,
		AddFormOpen:        st.addFormOpen,
		DraftName:          st.draftName,
		DraftBinary:        st.draftBinary,
		DraftMode:          st.draftMode,
		DraftPromptArgs:    st.draftPromptArgs,
		DraftPtyArgs:       st.draftPtyArgs,
		EditingAgentID:       st.editingAgentID,
		EditCustom:           st.editCustom,
		EditName:             st.editName,
		EditBinaryPath:       st.editBinaryPath,
		EditDefaultModel:     st.editDefaultModel,
		EditCustomMode:       st.editCustomMode,
		EditPromptArgs:       st.editPromptArgs,
		EditPtyArgs:          st.editPtyArgs,
		EditExtraArgs:        st.editExtraArgs,
		Status:               st.statusText,
		Error:                st.errText,
	}
}

func (a *app) buildBridgeAgentCLISettingsActions() uibridge.AgentCLISettingsActions {
	st := a.ensureAgentCLISettingsState()
	return uibridge.AgentCLISettingsActions{
		SetEnabled:            a.setAgentCLIEnabled,
		SetAllowExternalGuest: a.setAgentCLIAllowExternalGuest,
		Redetect:              func() { a.detectAgentCLIsAsync(true) },
		ToggleAgent:           a.toggleAgentCLIEntry,
		RemoveCustomAgent:     a.removeCustomAgentCLI,
		StartEditAgent:  a.startEditAgentCLI,
		CancelEditAgent: a.cancelEditAgentCLI,
		SetEditName: func(v string) {
			st.mu.Lock()
			st.editName = v
			st.mu.Unlock()
		},
		SetEditBinaryPath: func(v string) {
			st.mu.Lock()
			st.editBinaryPath = v
			st.mu.Unlock()
		},
		PickEditBinaryPath: func() {
			a.pickAgentBinaryFile(func(path string) {
				st.mu.Lock()
				st.editBinaryPath = path
				st.mu.Unlock()
			})
		},
		SetEditDefaultModel: func(v string) {
			st.mu.Lock()
			st.editDefaultModel = v
			st.mu.Unlock()
		},
		SetEditCustomMode: func(m int) {
			st.mu.Lock()
			st.editCustomMode = m
			st.mu.Unlock()
		},
		SetEditPromptArgs: func(v string) {
			st.mu.Lock()
			st.editPromptArgs = v
			st.mu.Unlock()
		},
		SetEditPtyArgs: func(v string) {
			st.mu.Lock()
			st.editPtyArgs = v
			st.mu.Unlock()
		},
		SetEditExtraArgs: func(v string) {
			st.mu.Lock()
			st.editExtraArgs = v
			st.mu.Unlock()
		},
		SaveAgentConfig: a.saveAgentCLIConfig,
		SetAddFormOpen: func(open bool) {
			st.mu.Lock()
			st.addFormOpen = open
			if open {
				st.editingAgentID = ""
			}
			st.errText = ""
			st.mu.Unlock()
		},
		SetDraftName: func(v string) {
			st.mu.Lock()
			st.draftName = v
			st.mu.Unlock()
		},
		SetDraftBinary: func(v string) {
			st.mu.Lock()
			st.draftBinary = v
			st.mu.Unlock()
		},
		PickDraftBinary: func() {
			a.pickAgentBinaryFile(func(path string) {
				st.mu.Lock()
				st.draftBinary = path
				st.mu.Unlock()
			})
		},
		SetDraftMode: func(m int) {
			st.mu.Lock()
			st.draftMode = m
			st.mu.Unlock()
		},
		SetDraftPromptArgs: func(v string) {
			st.mu.Lock()
			st.draftPromptArgs = v
			st.mu.Unlock()
		},
		SetDraftPtyArgs: func(v string) {
			st.mu.Lock()
			st.draftPtyArgs = v
			st.mu.Unlock()
		},
		AddCustomAgent: a.addCustomAgentCLI,
		PickAllowedDir: a.pickAllowedAgentDir,
		SetDraftRootPath: func(v string) {
			st.mu.Lock()
			st.draftRootPath = v
			st.mu.Unlock()
		},
		AddDraftRootPath:  a.addDraftAllowedAgentDir,
		AddAllowedDirPath: a.addAllowedAgentDir,
		RemoveAllowedDir:  a.removeAllowedAgentDir,
	}
}

func agentCLISettingsSortRank(item uibridge.AgentCLISettingsItem) int {
	switch {
	case item.Detected && item.Enabled:
		return 0
	case item.Detected:
		return 1
	case item.Custom:
		return 2
	default:
		return 3
	}
}
