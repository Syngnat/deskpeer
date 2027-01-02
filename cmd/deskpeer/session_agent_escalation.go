package main

import (
	"path/filepath"
	"strings"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/protocol"
)

func (cs *controllerSession) canEscalateAgentSession() bool {
	if cs == nil || cs.app == nil || cs.closed.Load() || cs.ended.Load() {
		return false
	}
	return strings.TrimSpace(cs.targetID) != ""
}

func (cs *controllerSession) escalateAgentSession(target string) {
	cs.escalateAgentSessionAt(target, "")
}

func (cs *controllerSession) resolveAgentEscalationCwd(normTarget, overrideCwd string) string {
	if cs == nil || cs.agent == nil || normTarget == protocol.AgentEscalateDesktop {
		return ""
	}
	cs.agent.mu.Lock()
	defer cs.agent.mu.Unlock()
	baseCwd := cs.agent.effectiveTargetCwdLocked()
	candidate := strings.TrimSpace(overrideCwd)
	if candidate == "" {
		for i := len(cs.agent.messages) - 1; i >= 0; i-- {
			m := cs.agent.messages[i]
			if m != nil && m.escalateHint != nil && strings.EqualFold(strings.TrimSpace(m.escalateHint.Target), normTarget) {
				candidate = strings.TrimSpace(m.escalateHint.Cwd)
				break
			}
		}
	}
	if candidate == "" {
		return baseCwd
	}
	if !filepath.IsAbs(candidate) && !strings.HasPrefix(candidate, "/") && baseCwd != "" {
		if strings.Contains(baseCwd, `\`) && !strings.Contains(baseCwd, "/") {
			candidate = strings.TrimRight(baseCwd, `\`) + `\` + strings.ReplaceAll(candidate, "/", `\`)
		} else {
			candidate = strings.TrimRight(baseCwd, "/") + "/" + strings.ReplaceAll(candidate, `\`, "/")
		}
	}
	if len(cs.agent.allowedRoots) == 0 || uibridge.IsPathWithinAnyRoot(candidate, cs.agent.allowedRoots) {
		return candidate
	}
	return baseCwd
}

func (cs *controllerSession) escalateAgentSessionAt(target, overrideCwd string) {
	if !cs.canEscalateAgentSession() {
		return
	}
	var sessionKind string
	normTarget := strings.ToLower(strings.TrimSpace(target))
	switch normTarget {
	case protocol.AgentEscalateDesktop:
		sessionKind = protocol.SessionKindDesktop
	case protocol.AgentEscalateFiles:
		sessionKind = protocol.SessionKindFiles
	case protocol.AgentEscalateShell:
		sessionKind = protocol.SessionKindShell
	default:
		return
	}

	initialCwd := cs.resolveAgentEscalationCwd(normTarget, overrideCwd)

	targetDev := client.Device{
		ID:        cs.targetID,
		Name:      cs.targetName,
		Platform:  cs.targetPlatform,
		PublicKey: cs.targetPublicKey,
		Online:    true,
	}
	pin := cs.getUnattendedPIN()
	if pin == "" {
		cs.mu.Lock()
		pin = cs.reconnectPIN
		cs.mu.Unlock()
	}

	cs.app.startSessionInTab(sessionStartParams{
		attempt:         1,
		targetID:        cs.targetID,
		targetOverride:  &targetDev,
		pinOverride:     pin,
		unattended:      pin != "",
		sessionKind:     sessionKind,
		initialCwd:      initialCwd,
		forceGuestMode:  cs.guestMode,
		guestLocalID:    cs.getLocalID(),
		guestClient:     cs.guestClient,
		forceRelayState: cs.forceRelay,
	})
}
