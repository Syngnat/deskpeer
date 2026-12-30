package agentcli

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/winlock"
)

const (
	helpProbeTimeout  = 5 * time.Second
	maxHelpProbeBytes = 48 * 1024
)

// CLICapabilities records flag/mode support probed directly from an installed
// Agent CLI's --help output so DeskPeer adapts automatically across CLI
// releases (for example Codex CLI 0.174+ replacing --full-auto with
// --approve-for-me).
type CLICapabilities struct {
	Probed                    bool `json:"probed,omitempty"`
	AgyEffortFlag             bool `json:"agy_effort_flag,omitempty"`
	AgyACP                    bool `json:"agy_acp,omitempty"`
	AgySkipPermissions        bool `json:"agy_skip_permissions,omitempty"`
	CodexApproveForMe         bool `json:"codex_approve_for_me,omitempty"`
	CodexFullAuto             bool `json:"codex_full_auto,omitempty"`
	CodexBypassSandbox        bool `json:"codex_bypass_sandbox,omitempty"`
	CodexImageFlag            bool `json:"codex_image_flag,omitempty"`
	CodexAppServer            bool `json:"codex_app_server,omitempty"`
	CodexRootHelpProbed       bool `json:"codex_root_help_probed,omitempty"`
	CodexExecFork             bool `json:"codex_exec_fork,omitempty"`
	ClaudeAutoMode            bool `json:"claude_auto_mode,omitempty"`
	ClaudeBypassPermissions   bool `json:"claude_bypass_permissions,omitempty"`
	ClaudeSkipPermissions     bool `json:"claude_skip_permissions,omitempty"`
	ClaudeManualMode          bool `json:"claude_manual_mode,omitempty"`
	ClaudeDefaultMode         bool `json:"claude_default_mode,omitempty"`
	ClaudeEffortFlag          bool `json:"claude_effort_flag,omitempty"`
	ClaudeInteractiveStream   bool `json:"claude_interactive_stream,omitempty"`
	GeminiApprovalMode        bool `json:"gemini_approval_mode,omitempty"`
	GeminiYoloFlag            bool `json:"gemini_yolo_flag,omitempty"`
	DeepSeekJSONFlag          bool `json:"deepseek_json_flag,omitempty"`
	DeepSeekResumeFlag        bool `json:"deepseek_resume_flag,omitempty"`
	DeepSeekModelFlag         bool `json:"deepseek_model_flag,omitempty"`
	DeepSeekEffortFlag        bool `json:"deepseek_effort_flag,omitempty"`
	DeepSeekTUIProfile        bool `json:"deepseek_tui_profile,omitempty"`
	GrokStreamingJSON         bool `json:"grok_streaming_json,omitempty"`
	GrokStreamingMessagesJSON bool `json:"grok_streaming_messages_json,omitempty"`
	GrokPermissionMode        bool `json:"grok_permission_mode,omitempty"`
	GrokAlwaysApprove         bool `json:"grok_always_approve,omitempty"`
	GrokEffortFlag            bool `json:"grok_effort_flag,omitempty"`
	GeminiACP                 bool `json:"gemini_acp,omitempty"`
	GeminiExperimentalACP     bool `json:"gemini_experimental_acp,omitempty"`
	GenericACP                bool `json:"generic_acp,omitempty"`
	GenericACPFlag            bool `json:"generic_acp_flag,omitempty"` // true => "--acp", false => "acp"
}

type helpCacheKey struct {
	kind    string
	binPath string
	size    int64
	modUnix int64
}

var (
	helpCapsMu    sync.Mutex
	helpCapsCache = make(map[helpCacheKey]CLICapabilities)
)

// ClearCapabilitiesCache clears the in-memory CLI --help capability cache.
func ClearCapabilitiesCache() {
	helpCapsMu.Lock()
	clear(helpCapsCache)
	helpCapsMu.Unlock()
}

// ParseCLICapabilitiesFromHelp parses supported flags from raw --help text.
func ParseCLICapabilitiesFromHelp(kind, helpText string) CLICapabilities {
	caps := CLICapabilities{Probed: true}
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case KindAgy:
		caps.AgyEffortFlag = strings.Contains(helpText, "--effort")
		caps.AgySkipPermissions = strings.Contains(helpText, "--dangerously-skip-permissions")
		caps.AgyACP = strings.Contains(helpText, "Agent Client Protocol") ||
			strings.Contains(helpText, "\n  acp ") ||
			strings.Contains(helpText, "\n  acp\t")
	case KindCodex:
		caps.CodexApproveForMe = strings.Contains(helpText, "--approve-for-me")
		caps.CodexFullAuto = strings.Contains(helpText, "--full-auto")
		caps.CodexBypassSandbox = strings.Contains(helpText, "--dangerously-bypass-approvals-and-sandbox")
		caps.CodexImageFlag = strings.Contains(helpText, "--image")
		caps.CodexAppServer = strings.Contains(helpText, "app-server")
		if caps.CodexAppServer {
			caps.CodexRootHelpProbed = true
		}
		caps.CodexExecFork = hasCLIHelpSubcommand(helpText, "fork")
	case KindClaude:
		caps.ClaudeEffortFlag = strings.Contains(helpText, "--effort")
		caps.ClaudeSkipPermissions = strings.Contains(helpText, "--dangerously-skip-permissions")
		caps.ClaudeInteractiveStream = strings.Contains(helpText, "--input-format") &&
			(strings.Contains(helpText, "--permission-prompt-tool") || strings.Contains(helpText, "--permission-prompts"))
		if idx := strings.Index(helpText, "--permission-mode"); idx >= 0 {
			window := helpText[idx:]
			if len(window) > 400 {
				window = window[:400]
			}
			caps.ClaudeAutoMode = strings.Contains(window, `"auto"`)
			caps.ClaudeBypassPermissions = strings.Contains(window, `"bypassPermissions"`)
			caps.ClaudeManualMode = strings.Contains(window, `"manual"`)
			caps.ClaudeDefaultMode = strings.Contains(window, `"default"`)
		}
	case KindGemini:
		caps.GeminiApprovalMode = strings.Contains(helpText, "--approval-mode")
		caps.GeminiYoloFlag = strings.Contains(helpText, "--yolo")
		caps.GeminiACP = strings.Contains(helpText, "--acp")
		caps.GeminiExperimentalACP = strings.Contains(helpText, "--experimental-acp")
	case KindOpenCode, KindCursor, KindKimi, KindGoose, KindKiro:
		lower := strings.ToLower(helpText)
		if strings.Contains(lower, "--acp") {
			caps.GenericACP = true
			caps.GenericACPFlag = true
		} else if strings.Contains(lower, " acp") || strings.Contains(lower, "\nacp") || strings.Contains(lower, "agent client protocol") {
			caps.GenericACP = true
		}
	case KindCopilot, KindQwen:
		lower := strings.ToLower(helpText)
		if strings.Contains(lower, "--acp") {
			caps.GenericACP = true
			caps.GenericACPFlag = true
		} else if strings.Contains(lower, " acp") || strings.Contains(lower, "agent client protocol") {
			caps.GenericACP = true
		}
	case KindDeepSeek:
		caps.DeepSeekJSONFlag = strings.Contains(helpText, "--json")
		caps.DeepSeekResumeFlag = strings.Contains(helpText, "--resume")
		caps.DeepSeekModelFlag = strings.Contains(helpText, "--model")
		caps.DeepSeekEffortFlag = strings.Contains(helpText, "--effort") || strings.Contains(helpText, "--reasoning-effort")
		lower := strings.ToLower(helpText)
		caps.DeepSeekTUIProfile = strings.Contains(lower, "tui")
	case KindGrok:
		caps.GrokStreamingJSON = strings.Contains(helpText, "streaming-json") || strings.Contains(helpText, "stream-json")
		caps.GrokStreamingMessagesJSON = strings.Contains(helpText, "streaming-messages-json")
		caps.GrokPermissionMode = strings.Contains(helpText, "--permission-mode")
		caps.GrokAlwaysApprove = strings.Contains(helpText, "--always-approve") || strings.Contains(helpText, "--yolo")
		caps.GrokEffortFlag = strings.Contains(helpText, "--effort")
	}
	return caps
}

// ApplyCLICapabilities records probed CLI flags on agent while keeping the
// unified 3-tier approval mode shell consistent across all Agent CLIs.
func ApplyCLICapabilities(agent *DetectedAgent, caps CLICapabilities) {
	if agent == nil || !caps.Probed {
		return
	}
	agent.Capabilities = caps
	agent.Modes = UnifiedAgentModes()
	switch strings.ToLower(strings.TrimSpace(agent.Kind)) {
	case KindCodex:
		if strings.TrimSpace(agent.DefaultMode) == "full-auto" && caps.CodexApproveForMe && !caps.CodexFullAuto {
			agent.DefaultMode = ModeApproveForMe
		} else if strings.TrimSpace(agent.DefaultMode) == "" {
			agent.DefaultMode = ModeAsk
		}
	default:
		if strings.TrimSpace(agent.DefaultMode) == "" {
			agent.DefaultMode = ModeAsk
		}
	}
}

func hasCLIHelpSubcommand(helpText, subcmd string) bool {
	if strings.TrimSpace(helpText) == "" || strings.TrimSpace(subcmd) == "" {
		return false
	}
	for _, rawLine := range strings.Split(helpText, "\n") {
		trimmed := strings.TrimSpace(strings.TrimRight(rawLine, "\r"))
		if trimmed == subcmd {
			return true
		}
		if strings.HasPrefix(trimmed, subcmd+" ") || strings.HasPrefix(trimmed, subcmd+"\t") {
			// Ensure line was indented (subcommand listing under Commands:),
			// avoiding prose lines starting with the word.
			if len(rawLine) > 0 && (rawLine[0] == ' ' || rawLine[0] == '\t') {
				return true
			}
		}
	}
	return false
}

func helpArgsForKind(kind string) []string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case KindCodex:
		return []string{"exec", "--help"}
	case KindDeepSeek:
		return []string{"--profile", "headless", "--help"}
	case KindAgy, KindClaude, KindGrok, KindGemini,
		KindOpenCode, KindCursor, KindCopilot, KindKimi, KindQwen, KindGoose, KindKiro, KindAider:
		return []string{"--help"}
	default:
		return nil
	}
}

func probeAgentCapabilitiesInDirs(ctx context.Context, kind, binPath string, searchDirs []string, goos string) CLICapabilities {
	helpArgs := helpArgsForKind(kind)
	if len(helpArgs) == 0 || strings.TrimSpace(binPath) == "" {
		return CLICapabilities{}
	}
	info, err := os.Stat(binPath)
	if err != nil || info.IsDir() {
		return CLICapabilities{}
	}
	key := helpCacheKey{
		kind:    strings.ToLower(strings.TrimSpace(kind)),
		binPath: filepath.Clean(binPath),
		size:    info.Size(),
		modUnix: info.ModTime().UnixNano(),
	}
	helpCapsMu.Lock()
	if cached, ok := helpCapsCache[key]; ok {
		helpCapsMu.Unlock()
		return cached
	}
	helpCapsMu.Unlock()

	if ctx == nil {
		ctx = context.Background()
	}
	helpText, ok := probeBinaryHelpWithPolicy(
		ctx,
		goos,
		binPath,
		helpArgs,
		searchDirs,
		winlock.IsRunningAsSystem(),
		func(c context.Context, execBin string, execArgs []string) (string, bool) {
			return probeCommandOutputDirectWithDirs(c, execBin, execArgs, searchDirs, maxHelpProbeBytes)
		},
		func(c context.Context, execBin string, execArgs []string) (string, bool) {
			return probeCommandOutputAsConsoleUser(c, execBin, execArgs, maxHelpProbeBytes)
		},
	)
	if !ok || strings.TrimSpace(helpText) == "" {
		return CLICapabilities{}
	}
	caps := ParseCLICapabilitiesFromHelp(kind, helpText)
	incompleteCodexRootProbe := false
	if strings.EqualFold(strings.TrimSpace(kind), KindCodex) && !caps.CodexAppServer {
		rootHelp, rootOK := probeBinaryHelpWithPolicy(
			ctx,
			goos,
			binPath,
			[]string{"--help"},
			searchDirs,
			winlock.IsRunningAsSystem(),
			func(c context.Context, execBin string, execArgs []string) (string, bool) {
				return probeCommandOutputDirectWithDirs(c, execBin, execArgs, searchDirs, maxHelpProbeBytes)
			},
			func(c context.Context, execBin string, execArgs []string) (string, bool) {
				return probeCommandOutputAsConsoleUser(c, execBin, execArgs, maxHelpProbeBytes)
			},
		)
		if rootOK {
			caps.CodexRootHelpProbed = true
			if strings.Contains(rootHelp, "app-server") {
				caps.CodexAppServer = true
			}
		} else if ctx.Err() != nil {
			// Discovery sub-budget (e.g. 2s) expired after `exec --help`
			// finished; do not poison the process cache with CodexAppServer=false.
			incompleteCodexRootProbe = true
		}
	}
	if !incompleteCodexRootProbe {
		helpCapsMu.Lock()
		helpCapsCache[key] = caps
		helpCapsMu.Unlock()
	}
	return caps
}

func probeBinaryHelpWithPolicy(
	ctx context.Context,
	goos string,
	binPath string,
	helpArgs []string,
	searchDirs []string,
	isSystem bool,
	directExec versionExecFunc,
	consoleUserExec versionExecFunc,
) (string, bool) {
	execBin, execArgs, err := resolveLaunchTarget(goos, binPath, helpArgs, searchDirs)
	if err != nil {
		return "", false
	}
	probeCtx, cancel := context.WithTimeout(ctx, helpProbeTimeout)
	defer cancel()
	if isSystem {
		if consoleUserExec == nil {
			return "", false
		}
		return consoleUserExec(probeCtx, execBin, execArgs)
	}
	if directExec == nil {
		return "", false
	}
	return directExec(probeCtx, execBin, execArgs)
}

func ensureAgentCapabilities(ctx context.Context, agent *DetectedAgent) {
	ensureAgentCapabilitiesForRequest(ctx, agent, "", false)
}

func ensureAgentCapabilitiesForRequest(ctx context.Context, agent *DetectedAgent, reasoningEffort string, needInteractive bool) {
	if agent == nil {
		return
	}
	kind := strings.ToLower(strings.TrimSpace(agent.Kind))
	if agent.Capabilities.Probed {
		// Re-probe Codex root --help if discovery-time probing ran out of budget
		// before verifying app-server support (L-242).
		if !(kind == KindCodex && needInteractive && !agent.Capabilities.CodexAppServer && !agent.Capabilities.CodexRootHelpProbed) {
			return
		}
	}
	if !isBuiltInKind(kind) {
		return
	}
	if kind == KindAgy && strings.TrimSpace(reasoningEffort) == "" && !needInteractive {
		return
	}
	if strings.TrimSpace(agent.BinaryPath) == "" {
		return
	}
	caps := probeAgentCapabilitiesInDirs(ctx, agent.Kind, agent.BinaryPath, candidateSearchDirs(), runtime.GOOS)
	if caps.Probed {
		ApplyCLICapabilities(agent, caps)
	}
}
