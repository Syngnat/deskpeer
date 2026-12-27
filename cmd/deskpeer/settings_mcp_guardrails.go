package main

import (
	"strings"
	"time"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/hostsession"
)

func effectiveMCPGuardrailPath(st *mcpSettingsState) string {
	if st != nil && strings.TrimSpace(st.testGuardrailPath) != "" {
		return strings.TrimSpace(st.testGuardrailPath)
	}
	return hostsession.EffectiveMCPGuardrailPolicyPath()
}

func effectiveMCPAuditPath(st *mcpSettingsState) string {
	if st != nil && strings.TrimSpace(st.testAuditPath) != "" {
		return strings.TrimSpace(st.testAuditPath)
	}
	return hostsession.EffectiveMCPAuditTimelinePath()
}

func (a *app) reloadMCPGuardrailsAndAudit(st *mcpSettingsState) {
	if st == nil {
		return
	}
	st.mu.Lock()
	gPath := effectiveMCPGuardrailPath(st)
	aPath := effectiveMCPAuditPath(st)
	st.mu.Unlock()

	pol, gErr := hostsession.LoadMCPGuardrailPolicy(gPath)
	if gErr != nil {
		pol = hostsession.DefaultMCPGuardrailPolicy()
	}
	entries, _ := hostsession.LoadMCPAuditTimeline(aPath, 50)

	st.mu.Lock()
	st.guardrailPolicy = pol.Normalize()
	st.guardrailsLoaded = true
	st.auditEntries = entries
	st.mu.Unlock()
}

func (a *app) populateMCPGuardrailBridgeStateLocked(out *uibridge.MCPSettingsState, st *mcpSettingsState) {
	if !st.guardrailsLoaded {
		gPath := effectiveMCPGuardrailPath(st)
		aPath := effectiveMCPAuditPath(st)
		pol, gErr := hostsession.LoadMCPGuardrailPolicy(gPath)
		if gErr != nil {
			pol = hostsession.DefaultMCPGuardrailPolicy()
		}
		entries, _ := hostsession.LoadMCPAuditTimeline(aPath, 50)
		st.guardrailPolicy = pol.Normalize()
		st.guardrailsLoaded = true
		st.auditEntries = entries
	}
	pol := st.guardrailPolicy.Normalize()
	out.GuardrailMode = pol.EffectiveMode()
	out.BlockedApps = append([]string(nil), pol.BlockedApps...)
	out.AllowedApps = append([]string(nil), pol.AllowedApps...)
	out.AllowDestructiveFS = pol.EffectiveAllowDestructiveFS()
	out.GuardrailRuleDraft = st.guardrailDraft
	out.GuardrailStatus = st.guardrailStatus
	out.GuardrailError = st.guardrailError
	out.ShowAuditTimeline = st.showAuditTimeline

	auditItems := make([]uibridge.MCPAuditItem, 0, len(st.auditEntries))
	for _, e := range st.auditEntries {
		ts := ""
		if e.Timestamp > 0 {
			ts = time.Unix(e.Timestamp, 0).Local().Format("01-02 15:04:05")
		}
		auditItems = append(auditItems, uibridge.MCPAuditItem{
			ID:        e.ID,
			TimeLabel: ts,
			Kind:      e.Kind,
			TargetApp: e.TargetApp,
			Summary:   e.Summary,
			Blocked:   e.Blocked,
		})
	}
	out.AuditEntries = auditItems
}

func (a *app) saveMCPGuardrailPolicyLocked(st *mcpSettingsState, statusMsg string) {
	gPath := effectiveMCPGuardrailPath(st)
	st.guardrailPolicy = st.guardrailPolicy.Normalize()
	if err := hostsession.SaveMCPGuardrailPolicy(gPath, st.guardrailPolicy); err != nil {
		st.guardrailError = err.Error()
		st.guardrailStatus = ""
		return
	}
	st.guardrailError = ""
	st.guardrailStatus = statusMsg
}

func (a *app) setMCPGuardrailMode(mode string) {
	st := a.ensureMCPSettingsState()
	st.mu.Lock()
	if !st.guardrailsLoaded {
		st.guardrailPolicy = hostsession.DefaultMCPGuardrailPolicy()
		st.guardrailsLoaded = true
	}
	if strings.EqualFold(strings.TrimSpace(mode), hostsession.MCPGuardrailModeWhitelist) {
		st.guardrailPolicy.Mode = hostsession.MCPGuardrailModeWhitelist
		a.saveMCPGuardrailPolicyLocked(st, tr("Switched AI guardrails to strict whitelist mode."))
	} else {
		st.guardrailPolicy.Mode = hostsession.MCPGuardrailModeBlacklist
		a.saveMCPGuardrailPolicyLocked(st, tr("Switched AI guardrails to sensitive-app blacklist mode."))
	}
	st.mu.Unlock()
}

func (a *app) setMCPAllowDestructiveFS(allow bool) {
	st := a.ensureMCPSettingsState()
	st.mu.Lock()
	if !st.guardrailsLoaded {
		st.guardrailPolicy = hostsession.DefaultMCPGuardrailPolicy()
		st.guardrailsLoaded = true
	}
	st.guardrailPolicy.SetAllowDestructiveFS(allow)
	msg := tr("Disabled AI file deletion on this host.")
	if allow {
		msg = tr("Allowed confirmed AI file deletion (Recycle Bin / Trash preferred).")
	}
	a.saveMCPGuardrailPolicyLocked(st, msg)
	st.mu.Unlock()
}

func (a *app) setMCPGuardrailRuleDraft(val string) {
	st := a.ensureMCPSettingsState()
	st.mu.Lock()
	st.guardrailDraft = val
	st.mu.Unlock()
}

func (a *app) addMCPGuardrailRule() {
	st := a.ensureMCPSettingsState()
	st.mu.Lock()
	if !st.guardrailsLoaded {
		st.guardrailPolicy = hostsession.DefaultMCPGuardrailPolicy()
		st.guardrailsLoaded = true
	}
	draft := strings.TrimSpace(st.guardrailDraft)
	if draft == "" {
		st.guardrailError = tr("Enter an app name or window title keyword first.")
		st.guardrailStatus = ""
		st.mu.Unlock()
		return
	}
	mode := st.guardrailPolicy.EffectiveMode()
	if !st.guardrailPolicy.AddAppRule(mode, draft) {
		st.guardrailError = tr("This app rule is already in the list.")
		st.guardrailStatus = ""
		st.mu.Unlock()
		return
	}
	st.guardrailDraft = ""
	a.saveMCPGuardrailPolicyLocked(st, trf("Added AI guardrail rule: %s", draft))
	st.mu.Unlock()
}

func (a *app) removeMCPGuardrailRule(rule string) {
	st := a.ensureMCPSettingsState()
	st.mu.Lock()
	if !st.guardrailsLoaded {
		st.mu.Unlock()
		return
	}
	mode := st.guardrailPolicy.EffectiveMode()
	if st.guardrailPolicy.RemoveAppRule(mode, rule) {
		a.saveMCPGuardrailPolicyLocked(st, trf("Removed AI guardrail rule: %s", rule))
	}
	st.mu.Unlock()
}

func (a *app) resetMCPGuardrails() {
	st := a.ensureMCPSettingsState()
	st.mu.Lock()
	st.guardrailPolicy = hostsession.DefaultMCPGuardrailPolicy()
	st.guardrailsLoaded = true
	st.guardrailDraft = ""
	a.saveMCPGuardrailPolicyLocked(st, tr("Restored default AI app guardrails."))
	st.mu.Unlock()
}

func (a *app) setMCPShowAuditTimeline(show bool) {
	st := a.ensureMCPSettingsState()
	st.mu.Lock()
	st.showAuditTimeline = show
	st.mu.Unlock()
	if show {
		a.refreshMCPAudit()
	}
}

func (a *app) refreshMCPAudit() {
	st := a.ensureMCPSettingsState()
	st.mu.Lock()
	aPath := effectiveMCPAuditPath(st)
	st.mu.Unlock()
	entries, err := hostsession.LoadMCPAuditTimeline(aPath, 50)
	st.mu.Lock()
	if err != nil {
		st.guardrailError = err.Error()
	} else {
		st.auditEntries = entries
		st.guardrailError = ""
	}
	st.mu.Unlock()
}

func (a *app) clearMCPAudit() {
	st := a.ensureMCPSettingsState()
	st.mu.Lock()
	aPath := effectiveMCPAuditPath(st)
	st.mu.Unlock()
	if err := hostsession.ClearMCPAuditTimeline(aPath); err != nil {
		st.mu.Lock()
		st.guardrailError = err.Error()
		st.mu.Unlock()
		return
	}
	st.mu.Lock()
	st.auditEntries = nil
	st.guardrailError = ""
	st.guardrailStatus = tr("Cleared AI audit timeline.")
	st.mu.Unlock()
}
