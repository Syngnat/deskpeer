package agentcli

import (
	"fmt"
	"strings"
)

// Canonical unified approval mode wire values shared across all Agent CLIs and
// all client platforms (Desktop, Android, iOS).
//
// Each built-in and custom agent exposes the exact same three-tier shell to
// users while the host translates the chosen tier into the concrete CLI flags,
// bidirectional RPC parameters, and host-side OnApproval gate behavior for the
// selected Agent CLI.
const (
	// ModeAsk ("请求批准"): always ask when editing external files or using
	// the internet.
	ModeAsk = "ask"
	// ModeApproveForMe ("帮我批准"): auto-approve routine operations and only
	// ask for approval on detected risky operations.
	ModeApproveForMe = "approve-for-me"
	// ModeFullAccess ("完全访问权限"): unrestricted access to the internet and
	// any file on the host without prompting.
	ModeFullAccess = "full-access"
)

// UnifiedAgentModes returns a fresh slice of the three canonical approval modes
// advertised by every Agent CLI descriptor.
func UnifiedAgentModes() []string {
	return []string{ModeAsk, ModeApproveForMe, ModeFullAccess}
}

// CanonicalPermissionMode maps canonical and legacy raw CLI mode names onto one
// of the three canonical permission tiers. Unrecognized values return "".
func CanonicalPermissionMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", ModeAsk, "workspace-write", "default", "manual", "accept-edits", "acceptedits", "auto_edit", "sandbox", "plan", "read-only":
		return ModeAsk
	case ModeApproveForMe, "full-auto", "auto", "dontask":
		return ModeApproveForMe
	case ModeFullAccess, "danger-full-access", "bypasspermissions", "always-approve", "yolo":
		return ModeFullAccess
	default:
		return ""
	}
}

// IsFullAccessAgentMode reports whether mode explicitly requests unrestricted
// full access ("full-access" or legacy unrestricted aliases).
func IsFullAccessAgentMode(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case ModeFullAccess, "danger-full-access", "bypasspermissions", "always-approve", "yolo":
		return true
	default:
		return false
	}
}

// CrossReviewReadOnlyMode returns the preferred read-only/plan mode for a
// cross-review agent kind so read-only reviews do not mutate the workspace.
func CrossReviewReadOnlyMode(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case KindCodex:
		return "read-only"
	case KindAgy, KindClaude, KindGrok, KindGemini:
		return "plan"
	default:
		return ""
	}
}

// resolveAgyMode translates canonical and legacy Antigravity CLI modes into the
// concrete CLI/ACP mode token and whether --dangerously-skip-permissions should
// be passed.
func resolveAgyMode(mode string, caps CLICapabilities) (cliMode string, skipPerms bool, err error) {
	trimmed := strings.TrimSpace(mode)
	if trimmed == "" {
		return "", false, nil
	}
	switch trimmed {
	case ModeAsk:
		return "accept-edits", false, nil
	case ModeApproveForMe:
		return "auto", false, nil
	case ModeFullAccess:
		if caps.Probed && !caps.AgySkipPermissions {
			return "auto", false, nil
		}
		return "auto", true, nil
	case "accept-edits", "plan", "auto", "default":
		return trimmed, false, nil
	default:
		return "", false, fmt.Errorf("unsupported agy mode %q", trimmed)
	}
}

// resolveClaudeModeArgs translates canonical and legacy Claude Code modes into
// concrete CLI flags for either interactive stream-json or one-shot/PTY runs.
func resolveClaudeModeArgs(mode string, caps CLICapabilities, interactive bool) ([]string, error) {
	trimmed := strings.TrimSpace(mode)
	if trimmed == "" {
		return nil, nil
	}
	switch trimmed {
	case ModeAsk:
		return []string{"--permission-mode", "acceptEdits"}, nil
	case ModeApproveForMe:
		if caps.Probed && caps.ClaudeAutoMode {
			return []string{"--permission-mode", "auto"}, nil
		}
		// Older Claude builds without "auto" use acceptEdits while DeskPeer's
		// host OnApproval gate silently approves non-high-risk tool requests.
		return []string{"--permission-mode", "acceptEdits"}, nil
	case ModeFullAccess:
		if caps.Probed && !caps.ClaudeBypassPermissions && caps.ClaudeSkipPermissions {
			return []string{"--dangerously-skip-permissions"}, nil
		}
		return []string{"--permission-mode", "bypassPermissions"}, nil
	case "acceptEdits", "auto", "plan", "dontAsk", "bypassPermissions", "manual":
		return []string{"--permission-mode", trimmed}, nil
	case "default":
		if !interactive {
			return nil, nil
		}
		if caps.Probed && caps.ClaudeManualMode && !caps.ClaudeDefaultMode {
			return []string{"--permission-mode", "manual"}, nil
		}
		return []string{"--permission-mode", "default"}, nil
	default:
		return nil, fmt.Errorf("unsupported claude mode %q", trimmed)
	}
}

// resolveGeminiModeArgs translates canonical and legacy Gemini CLI modes into
// concrete approval flags.
func resolveGeminiModeArgs(mode string, caps CLICapabilities) ([]string, error) {
	trimmed := strings.TrimSpace(mode)
	if trimmed == "" {
		return nil, nil
	}
	switch trimmed {
	case ModeAsk, "default":
		return nil, nil
	case ModeApproveForMe, "auto_edit":
		if !caps.Probed || caps.GeminiApprovalMode {
			return []string{"--approval-mode", "auto_edit"}, nil
		}
		return nil, nil
	case ModeFullAccess, "yolo":
		if !caps.Probed || caps.GeminiApprovalMode {
			return []string{"--approval-mode", "yolo"}, nil
		}
		if caps.GeminiYoloFlag {
			return []string{"--yolo"}, nil
		}
		return nil, nil
	case "plan":
		if !caps.Probed || caps.GeminiApprovalMode {
			return []string{"--approval-mode", "plan"}, nil
		}
		return nil, nil
	default:
		return nil, fmt.Errorf("unsupported gemini mode %q", trimmed)
	}
}

// resolveGrokModeArgs translates canonical and legacy Grok Build modes into
// concrete CLI flags.
func resolveGrokModeArgs(mode string, caps CLICapabilities) ([]string, error) {
	trimmed := strings.TrimSpace(mode)
	if trimmed == "" {
		return nil, nil
	}
	switch trimmed {
	case ModeAsk:
		if !caps.Probed || caps.GrokPermissionMode {
			return []string{"--permission-mode", "acceptEdits"}, nil
		}
		return nil, nil
	case ModeApproveForMe:
		if !caps.Probed || caps.GrokPermissionMode {
			return []string{"--permission-mode", "auto"}, nil
		}
		return nil, nil
	case ModeFullAccess, "always-approve", "bypassPermissions":
		if !caps.Probed || caps.GrokAlwaysApprove {
			return []string{"--always-approve"}, nil
		}
		if caps.GrokPermissionMode {
			return []string{"--permission-mode", "bypassPermissions"}, nil
		}
		return nil, nil
	case "default":
		return nil, nil
	case "acceptEdits", "auto", "plan", "dontAsk":
		if !caps.Probed || caps.GrokPermissionMode {
			return []string{"--permission-mode", trimmed}, nil
		}
		return nil, nil
	case "sandbox":
		return []string{"--sandbox"}, nil
	default:
		return nil, fmt.Errorf("unsupported grok mode %q", trimmed)
	}
}
