package uibridge

import "strings"

// Canonical unified approval mode wire keys shared across all Agent CLIs.
const (
	AgentModeAsk          = "ask"
	AgentModeApproveForMe = "approve-for-me"
	AgentModeFullAccess   = "full-access"
)

// AgentPermissionModeOption describes one row in the unified 3-tier approval
// mode menu shown across every Agent CLI.
type AgentPermissionModeOption struct {
	ID          string
	Title       string
	Description string
	Dangerous   bool
}

// AgentPermissionModeOptions returns the unified three-tier approval options in
// display order (Ask for approval, Approve for me, Full access).
func AgentPermissionModeOptions(translate func(string) string) []AgentPermissionModeOption {
	tr := translate
	if tr == nil {
		tr = func(s string) string { return s }
	}
	return []AgentPermissionModeOption{
		{
			ID:          AgentModeAsk,
			Title:       tr("Ask for approval"),
			Description: tr("Always ask when editing external files or using the internet"),
		},
		{
			ID:          AgentModeApproveForMe,
			Title:       tr("Approve for me"),
			Description: tr("Only ask for approval on detected risky operations"),
		},
		{
			ID:          AgentModeFullAccess,
			Title:       tr("Full access"),
			Description: tr("Unrestricted access to the internet and any file on your computer"),
			Dangerous:   true,
		},
	}
}

// NormalizeAgentModeTier maps canonical and legacy raw CLI mode names onto one
// of the three canonical UI tiers ("ask", "approve-for-me", "full-access").
func NormalizeAgentModeTier(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case AgentModeFullAccess, "danger-full-access", "bypasspermissions", "always-approve", "yolo":
		return AgentModeFullAccess
	case AgentModeApproveForMe, "full-auto", "auto", "dontask":
		return AgentModeApproveForMe
	default:
		return AgentModeAsk
	}
}

// ResolveAgentModeWireValue returns the wire mode value to send to the host
// when the user picks tier. Modern hosts advertising the unified modes receive
// the canonical tier directly; older hosts advertising legacy per-CLI modes
// receive the closest matching advertised mode so selection stays compatible.
func ResolveAgentModeWireValue(tier string, advertisedModes []string) string {
	canon := NormalizeAgentModeTier(tier)
	if len(advertisedModes) == 0 {
		return canon
	}
	hasCanonical := false
	for _, m := range advertisedModes {
		if m == AgentModeAsk || m == AgentModeFullAccess {
			hasCanonical = true
			break
		}
	}
	if hasCanonical {
		return canon
	}
	var prefs []string
	switch canon {
	case AgentModeFullAccess:
		prefs = []string{AgentModeFullAccess, "always-approve", "yolo", "bypassPermissions", AgentModeApproveForMe, "full-auto", "auto", "dontAsk"}
	case AgentModeApproveForMe:
		prefs = []string{AgentModeApproveForMe, "full-auto", "auto", "auto_edit", "dontAsk", "accept-edits", "acceptEdits", "workspace-write"}
	default:
		prefs = []string{AgentModeAsk, "workspace-write", "accept-edits", "acceptEdits", "default", "read-only"}
	}
	for _, want := range prefs {
		for _, avail := range advertisedModes {
			if strings.EqualFold(strings.TrimSpace(avail), want) {
				return strings.TrimSpace(avail)
			}
		}
	}
	return strings.TrimSpace(advertisedModes[0])
}

// FormatAgentModeLabel returns the localized unified approval tier label for a
// canonical or legacy CLI mode key.
func FormatAgentModeLabel(mode string, translate func(string) string) string {
	tr := translate
	if tr == nil {
		tr = func(s string) string { return s }
	}
	switch NormalizeAgentModeTier(mode) {
	case AgentModeFullAccess:
		return tr("Full access")
	case AgentModeApproveForMe:
		return tr("Approve for me")
	default:
		return tr("Ask for approval")
	}
}

// FormatAgentModeDescription returns the localized unified subtitle describing
// the active approval tier.
func FormatAgentModeDescription(mode string, translate func(string) string) string {
	tr := translate
	if tr == nil {
		tr = func(s string) string { return s }
	}
	switch NormalizeAgentModeTier(mode) {
	case AgentModeFullAccess:
		return tr("Unrestricted access to the internet and any file on your computer")
	case AgentModeApproveForMe:
		return tr("Only ask for approval on detected risky operations")
	default:
		return tr("Always ask when editing external files or using the internet")
	}
}
