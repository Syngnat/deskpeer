package hostsession

import (
	"strings"
	"time"
)

// IsAIMCPControllerName reports whether the trimmed controller device name
// identifies an AI MCP client (for example "DeskPeer MCP (MacBook)" or "Claude MCP").
func IsAIMCPControllerName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return false
	}
	return strings.Contains(lower, "deskpeer mcp") || strings.Contains(lower, "mcp")
}

// IsAIMCP reports whether this host session is controlled by an AI MCP client.
func (s State) IsAIMCP() bool {
	return IsAIMCPControllerName(s.ControllerName)
}

// LatestActivitySummary extracts the most recent meaningful AuditEvents entry
// formatted with its local HH:MM:SS timestamp when the host session is active.
// Generic session-establishment boilerplate entries return "" so callers can
// show a localized default prompt until a concrete action is recorded.
func LatestActivitySummary(state State) string {
	if !state.Active || len(state.AuditEvents) == 0 {
		return ""
	}
	var (
		best        AuditEvent
		bestSummary string
		found       bool
	)
	for _, ev := range state.AuditEvents {
		summary := normalizeAuditSummary(ev.Summary)
		if summary == "" || isBoilerplateSessionAudit(ev.Kind, summary) {
			continue
		}
		if !found || ev.Timestamp > best.Timestamp {
			best = ev
			bestSummary = summary
			found = true
		}
	}
	if !found {
		return ""
	}
	if best.Timestamp > 0 {
		return time.Unix(best.Timestamp, 0).Local().Format("15:04:05") + " · " + bestSummary
	}
	return bestSummary
}

func normalizeAuditSummary(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	return strings.Join(strings.Fields(trimmed), " ")
}

func isBoilerplateSessionAudit(kind, summary string) bool {
	if !strings.EqualFold(strings.TrimSpace(kind), "session") {
		return false
	}
	if strings.HasPrefix(summary, "已建立端到端加密") {
		return true
	}
	switch strings.ToLower(summary) {
	case "session started",
		"session connected",
		"session established",
		"remote session started",
		"remote session active",
		"session monitored · e2ee active":
		return true
	default:
		return false
	}
}
