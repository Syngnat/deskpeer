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
	CodexApproveForMe         bool `json:"codex_approve_for_me,omitempty"`
	CodexFullAuto             bool `json:"codex_full_auto,omitempty"`
	CodexImageFlag            bool `json:"codex_image_flag,omitempty"`
	CodexAppServer            bool `json:"codex_app_server,omitempty"`
	ClaudeAutoMode            bool `json:"claude_auto_mode,omitempty"`
	ClaudeEffortFlag          bool `json:"claude_effort_flag,omitempty"`
	ClaudeInteractiveStream   bool `json:"claude_interactive_stream,omitempty"`
	GeminiApprovalMode        bool `json:"gemini_approval_mode,omitempty"`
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
		caps.AgyACP = strings.Contains(helpText, "Agent Client Protocol") ||
			strings.Contains(helpText, "\n  acp ") ||
			strings.Contains(helpText, "\n  acp\t")
	case KindCodex:
		caps.CodexApproveForMe = strings.Contains(helpText, "--approve-for-me")
		caps.CodexFullAuto = strings.Contains(helpText, "--full-auto")
		caps.CodexImageFlag = strings.Contains(helpText, "--image")
		caps.CodexAppServer = strings.Contains(helpText, "app-server")
	case KindClaude:
		caps.ClaudeEffortFlag = strings.Contains(helpText, "--effort")
		caps.ClaudeInteractiveStream = strings.Contains(helpText, "--input-format") &&
			(strings.Contains(helpText, "--permission-prompt-tool") || strings.Contains(helpText, "--permission-prompts"))
		if idx := strings.Index(helpText, "--permission-mode"); idx >= 0 {
			window := helpText[idx:]
			if len(window) > 400 {
				window = window[:400]
			}
			caps.ClaudeAutoMode = strings.Contains(window, `"auto"`)
		}
	case KindGemini:
		caps.GeminiApprovalMode = strings.Contains(helpText, "--approval-mode")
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

// ApplyCLICapabilities adjusts an agent's advertised modes and normalized
// default mode to match the binary's probed CLI flags.
func ApplyCLICapabilities(agent *DetectedAgent, caps CLICapabilities) {
	if agent == nil || !caps.Probed {
		return
	}
	agent.Capabilities = caps
	switch strings.ToLower(strings.TrimSpace(agent.Kind)) {
	case KindCodex:
		switch {
		case caps.CodexApproveForMe && !caps.CodexFullAuto:
			agent.Modes = []string{"workspace-write", "read-only", "approve-for-me"}
			if strings.TrimSpace(agent.DefaultMode) == "full-auto" {
				agent.DefaultMode = "approve-for-me"
			}
		case caps.CodexFullAuto:
			agent.Modes = []string{"workspace-write", "read-only", "full-auto"}
			if strings.TrimSpace(agent.DefaultMode) == "approve-for-me" {
				agent.DefaultMode = "full-auto"
			}
		default:
			agent.Modes = []string{"workspace-write", "read-only"}
			if m := strings.TrimSpace(agent.DefaultMode); m == "full-auto" || m == "approve-for-me" {
				agent.DefaultMode = "workspace-write"
			}
		}
	case KindClaude:
		if caps.ClaudeAutoMode {
			agent.Modes = []string{"acceptEdits", "auto", "plan", "dontAsk", "default"}
		}
	case KindGemini:
		if caps.GeminiApprovalMode {
			agent.Modes = []string{"default", "auto_edit", "plan"}
			if strings.TrimSpace(agent.DefaultMode) == "" {
				agent.DefaultMode = "default"
			}
		}
	}
}

func helpArgsForKind(kind string) []string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case KindCodex:
		return []string{"exec", "--help"}
	case KindDeepSeek:
		return []string{"--profile", "headless", "--help"}
	case KindAgy, KindClaude, KindGrok, KindGemini:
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
	if strings.EqualFold(strings.TrimSpace(kind), KindCodex) && !caps.CodexAppServer {
		if rootHelp, rootOK := probeBinaryHelpWithPolicy(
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
		); rootOK && strings.Contains(rootHelp, "app-server") {
			caps.CodexAppServer = true
		}
	}
	helpCapsMu.Lock()
	helpCapsCache[key] = caps
	helpCapsMu.Unlock()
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
	if agent == nil || agent.Capabilities.Probed {
		return
	}
	kind := strings.ToLower(strings.TrimSpace(agent.Kind))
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
