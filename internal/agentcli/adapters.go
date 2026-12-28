package agentcli

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode"
)

// CommandRequest describes a single stream run or restricted PTY launch for a
// whitelisted Agent CLI. All fields are validated and passed as discrete argv
// elements — NEVER through a shell (sh -c / cmd /c).
type CommandRequest struct {
	Cwd             string
	Prompt          string
	ConversationID  string
	Mode            string
	Model           string
	ReasoningEffort string
	Attachments     []StagedAttachment
}

// Adapter builds direct exec argv slices for one Agent CLI kind without ever
// invoking a shell.
type Adapter interface {
	Kind() string
	SupportsStream() bool
	SupportsPTY() bool
	BuildStreamCmd(agent DetectedAgent, req CommandRequest) (absBin string, args []string, err error)
	BuildPTYCmd(agent DetectedAgent, req CommandRequest) (absBin string, args []string, err error)
}

// AdapterFor returns the Adapter matching agent.Kind.
func AdapterFor(agent DetectedAgent) (Adapter, error) {
	switch strings.ToLower(strings.TrimSpace(agent.Kind)) {
	case KindAgy:
		return agyAdapter{}, nil
	case KindCodex:
		return codexAdapter{}, nil
	case KindClaude:
		return claudeAdapter{}, nil
	case KindDeepSeek:
		return deepSeekAdapter{}, nil
	case KindGrok:
		return grokAdapter{}, nil
	case KindGemini:
		return geminiAdapter{}, nil
	case KindOpenCode:
		return openCodeAdapter{}, nil
	case KindCursor:
		return cursorAdapter{}, nil
	case KindCopilot:
		return copilotAdapter{}, nil
	case KindKimi:
		return kimiAdapter{}, nil
	case KindQwen:
		return qwenAdapter{}, nil
	case KindGoose:
		return gooseAdapter{}, nil
	case KindKiro:
		return kiroAdapter{}, nil
	case KindAider:
		return aiderAdapter{}, nil
	case KindCustom:
		return customAdapter{mode: agent.CustomMode}, nil
	default:
		return nil, fmt.Errorf("unsupported agent kind %q", agent.Kind)
	}
}

func validateBinaryPath(agent DetectedAgent) (string, error) {
	bin := strings.TrimSpace(agent.BinaryPath)
	if bin == "" || strings.ContainsRune(bin, 0) {
		return "", errors.New("agent binary path is empty")
	}
	if !filepath.IsAbs(bin) {
		return "", fmt.Errorf("agent binary path must be absolute: %q", bin)
	}
	return filepath.Clean(bin), nil
}

func validatePrompt(prompt string) (string, error) {
	if strings.ContainsRune(prompt, 0) {
		return "", errors.New("prompt contains NUL byte")
	}
	if strings.TrimSpace(prompt) == "" {
		return "", errors.New("prompt is required")
	}
	return prompt, nil
}

func validatePromptWithAttachments(prompt string, attachments []StagedAttachment, kind string) (string, error) {
	if strings.ContainsRune(prompt, 0) {
		return "", errors.New("prompt contains NUL byte")
	}
	if len(attachments) == 0 {
		return validatePrompt(prompt)
	}
	formatted := FormatPromptWithAttachments(prompt, attachments, kind)
	if strings.ContainsRune(formatted, 0) {
		return "", errors.New("prompt contains NUL byte")
	}
	return formatted, nil
}

func validateSafeToken(field, value string, maxLen int) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", nil
	}
	if len(trimmed) > maxLen {
		return "", fmt.Errorf("%s exceeds maximum length", field)
	}
	if strings.HasPrefix(trimmed, "-") {
		return "", fmt.Errorf("%s must not start with '-'", field)
	}
	for _, r := range trimmed {
		if r == 0 || unicode.IsControl(r) || unicode.IsSpace(r) {
			return "", fmt.Errorf("%s contains invalid whitespace or control character", field)
		}
	}
	return trimmed, nil
}

func validateAgyMode(mode string) (string, error) {
	trimmed := strings.TrimSpace(mode)
	if trimmed == "" {
		return "", nil
	}
	switch trimmed {
	case ModeAsk, ModeApproveForMe, ModeFullAccess, "accept-edits", "plan", "auto", "default":
		return trimmed, nil
	default:
		return "", fmt.Errorf("unsupported agy mode %q", trimmed)
	}
}

func validateClaudeMode(mode string) (string, error) {
	trimmed := strings.TrimSpace(mode)
	if trimmed == "" {
		return "", nil
	}
	switch trimmed {
	case ModeAsk, ModeApproveForMe, ModeFullAccess, "acceptEdits", "auto", "plan", "dontAsk", "default", "bypassPermissions", "manual":
		return trimmed, nil
	default:
		return "", fmt.Errorf("unsupported claude mode %q", trimmed)
	}
}

func validateGeminiMode(mode string) (string, error) {
	trimmed := strings.TrimSpace(mode)
	if trimmed == "" {
		return "", nil
	}
	switch trimmed {
	case ModeAsk, ModeApproveForMe, ModeFullAccess, "default", "auto_edit", "plan", "yolo":
		return trimmed, nil
	default:
		return "", fmt.Errorf("unsupported gemini mode %q", trimmed)
	}
}

func validateCodexMode(mode string) (string, error) {
	trimmed := strings.TrimSpace(mode)
	if trimmed == "" {
		return "", nil
	}
	switch trimmed {
	case ModeAsk, ModeApproveForMe, ModeFullAccess, "workspace-write", "read-only", "full-auto":
		return trimmed, nil
	default:
		return "", fmt.Errorf("unsupported codex mode %q", trimmed)
	}
}

func codexModeArgs(mode string) []string {
	return codexModeArgsFor(mode, CLICapabilities{})
}

func codexModeArgsFor(mode string, caps CLICapabilities) []string {
	switch mode {
	case "read-only":
		return []string{"--sandbox", "read-only"}
	case ModeAsk, "workspace-write":
		return []string{"--sandbox", "workspace-write"}
	case ModeApproveForMe:
		if caps.Probed && !caps.CodexApproveForMe {
			if caps.CodexFullAuto {
				return []string{"--full-auto"}
			}
			return []string{"--sandbox", "workspace-write"}
		}
		return []string{"--approve-for-me"}
	case "full-auto":
		if caps.Probed {
			if caps.CodexApproveForMe && !caps.CodexFullAuto {
				return []string{"--approve-for-me"}
			}
			if caps.CodexFullAuto {
				return []string{"--full-auto"}
			}
			return []string{"--sandbox", "workspace-write"}
		}
		return []string{"--full-auto"}
	case ModeFullAccess:
		if caps.Probed && !caps.CodexBypassSandbox {
			return []string{"--sandbox", "danger-full-access"}
		}
		return []string{"--dangerously-bypass-approvals-and-sandbox"}
	default:
		return nil
	}
}

func validateExtraArgs(extra []string) ([]string, error) {
	if len(extra) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(extra))
	for _, arg := range extra {
		if strings.ContainsRune(arg, 0) {
			return nil, errors.New("extra_args contains NUL byte")
		}
		out = append(out, arg)
	}
	return out, nil
}

var ErrPromptOptionInjection = errors.New("prompt starting with '-' requires --flag={{prompt}} or '--' isolation")

func validateGeminiConversationID(value string) (string, error) {
	convID, err := validateSafeToken("conversation_id", value, 256)
	if err != nil || convID == "" {
		return convID, err
	}
	if strings.EqualFold(convID, "latest") {
		return "", errors.New("gemini conversation_id 'latest' shortcut is not allowed")
	}
	allDigits := true
	for _, r := range convID {
		if r < '0' || r > '9' {
			allDigits = false
			break
		}
	}
	if allDigits {
		return "", errors.New("gemini numeric conversation_id index shortcut is not allowed")
	}
	return convID, nil
}

// agyAdapter:
//   - Stream: agy --prompt=<prompt> --output-format stream-json [--conversation <id>] [--mode <mode>] [--model <model>]
//   - PTY:    agy [--conversation <id>]
type agyAdapter struct{}

func (agyAdapter) Kind() string         { return KindAgy }
func (agyAdapter) SupportsStream() bool { return true }
func (agyAdapter) SupportsPTY() bool    { return true }

func (agyAdapter) BuildStreamCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
	bin, err := validateBinaryPath(agent)
	if err != nil {
		return "", nil, err
	}
	prompt, err := validatePromptWithAttachments(req.Prompt, req.Attachments, KindAgy)
	if err != nil {
		return "", nil, err
	}
	convID, err := validateSafeToken("conversation_id", req.ConversationID, 256)
	if err != nil {
		return "", nil, err
	}
	modeStr := req.Mode
	if strings.TrimSpace(modeStr) == "" {
		modeStr = agent.DefaultMode
	}
	mode, skipPerms, err := resolveAgyMode(modeStr, agent.Capabilities)
	if err != nil {
		return "", nil, err
	}
	modelStr := req.Model
	if strings.TrimSpace(modelStr) == "" {
		modelStr = agent.DefaultModel
	}
	effort, err := ValidateReasoningEffort(KindAgy, req.ReasoningEffort)
	if err != nil {
		return "", nil, err
	}
	resolvedModel, resolvedEffort := ResolveAgyModelAndEffort(agent, modelStr, effort)
	model, err := validateSafeToken("model", resolvedModel, 128)
	if err != nil {
		return "", nil, err
	}
	extra, err := validateExtraArgs(agent.ExtraArgs)
	if err != nil {
		return "", nil, err
	}
	args := []string{"--prompt=" + prompt, "--output-format", "stream-json"}
	if convID != "" {
		args = append(args, "--conversation", convID)
	}
	if mode != "" && mode != "default" {
		args = append(args, "--mode", mode)
	}
	if skipPerms {
		args = append(args, "--dangerously-skip-permissions")
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	if resolvedEffort != "" && (!agent.Capabilities.Probed || agent.Capabilities.AgyEffortFlag) {
		args = append(args, "--effort", resolvedEffort)
	}
	args = append(args, extra...)
	return bin, args, nil
}

func (agyAdapter) BuildPTYCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
	bin, err := validateBinaryPath(agent)
	if err != nil {
		return "", nil, err
	}
	convID, err := validateSafeToken("conversation_id", req.ConversationID, 256)
	if err != nil {
		return "", nil, err
	}
	modeStr := req.Mode
	if strings.TrimSpace(modeStr) == "" {
		modeStr = agent.DefaultMode
	}
	mode, skipPerms, err := resolveAgyMode(modeStr, agent.Capabilities)
	if err != nil {
		return "", nil, err
	}
	modelStr := req.Model
	if strings.TrimSpace(modelStr) == "" {
		modelStr = agent.DefaultModel
	}
	effort, err := ValidateReasoningEffort(KindAgy, req.ReasoningEffort)
	if err != nil {
		return "", nil, err
	}
	resolvedModel, resolvedEffort := ResolveAgyModelAndEffort(agent, modelStr, effort)
	model, err := validateSafeToken("model", resolvedModel, 128)
	if err != nil {
		return "", nil, err
	}
	extra, err := validateExtraArgs(agent.ExtraArgs)
	if err != nil {
		return "", nil, err
	}
	var args []string
	if convID != "" {
		args = append(args, "--conversation", convID)
	}
	if mode != "" && mode != "default" {
		args = append(args, "--mode", mode)
	}
	if skipPerms {
		args = append(args, "--dangerously-skip-permissions")
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	if resolvedEffort != "" && (!agent.Capabilities.Probed || agent.Capabilities.AgyEffortFlag) {
		args = append(args, "--effort", resolvedEffort)
	}
	args = append(args, extra...)
	return bin, args, nil
}

// codexAdapter:
//   - Stream: codex exec --json --skip-git-repo-check -C <cwd> [--sandbox <mode> | --full-auto] [-m <model>] [extra...] [resume <id>] -- <prompt>
//   - PTY:    codex -C <cwd> [--sandbox <mode> | --full-auto] [-m <model>] [extra...] [resume <id>]
type codexAdapter struct{}

func (codexAdapter) Kind() string         { return KindCodex }
func (codexAdapter) SupportsStream() bool { return true }
func (codexAdapter) SupportsPTY() bool    { return true }

func (codexAdapter) BuildStreamCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
	return buildCodexStreamCmd(agent, req, "resume")
}

func buildCodexForkStreamCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
	if strings.TrimSpace(req.ConversationID) == "" {
		return "", nil, errors.New("codex fork requires conversation_id")
	}
	return buildCodexStreamCmd(agent, req, "fork")
}

func buildCodexStreamCmd(agent DetectedAgent, req CommandRequest, threadSubcmd string) (string, []string, error) {
	bin, err := validateBinaryPath(agent)
	if err != nil {
		return "", nil, err
	}
	prompt, err := validatePromptWithAttachments(req.Prompt, req.Attachments, KindCodex)
	if err != nil {
		return "", nil, err
	}
	convID, err := validateSafeToken("conversation_id", req.ConversationID, 256)
	if err != nil {
		return "", nil, err
	}
	cwd := strings.TrimSpace(req.Cwd)
	if cwd == "" || strings.ContainsRune(cwd, 0) {
		return "", nil, errors.New("codex requires a valid cwd")
	}
	modeStr := req.Mode
	if strings.TrimSpace(modeStr) == "" {
		modeStr = agent.DefaultMode
	}
	mode, err := validateCodexMode(modeStr)
	if err != nil {
		return "", nil, err
	}
	modelStr := req.Model
	if strings.TrimSpace(modelStr) == "" {
		modelStr = agent.DefaultModel
	}
	model, err := validateSafeToken("model", modelStr, 128)
	if err != nil {
		return "", nil, err
	}
	effort, err := ValidateReasoningEffort(KindCodex, req.ReasoningEffort)
	if err != nil {
		return "", nil, err
	}
	extra, err := validateExtraArgs(agent.ExtraArgs)
	if err != nil {
		return "", nil, err
	}
	args := []string{"exec", "--json", "--skip-git-repo-check", "-C", cwd}
	args = append(args, codexModeArgsFor(mode, agent.Capabilities)...)
	if model != "" {
		args = append(args, "-m", model)
	}
	if effort != "" {
		args = append(args, "-c", "model_reasoning_effort="+effort)
	}
	args = append(args, extra...)
	imagePaths := ImageAttachmentPaths(req.Attachments)
	if convID != "" {
		if strings.TrimSpace(threadSubcmd) == "" {
			threadSubcmd = "resume"
		}
		args = append(args, threadSubcmd)
		if !agent.Capabilities.Probed || agent.Capabilities.CodexImageFlag {
			for _, imgPath := range imagePaths {
				args = append(args, "-i", imgPath)
			}
		}
		args = append(args, convID)
	} else if !agent.Capabilities.Probed || agent.Capabilities.CodexImageFlag {
		for _, imgPath := range imagePaths {
			args = append(args, "-i", imgPath)
		}
	}
	args = append(args, "--", prompt)
	return bin, args, nil
}

func (codexAdapter) BuildPTYCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
	bin, err := validateBinaryPath(agent)
	if err != nil {
		return "", nil, err
	}
	convID, err := validateSafeToken("conversation_id", req.ConversationID, 256)
	if err != nil {
		return "", nil, err
	}
	cwd := strings.TrimSpace(req.Cwd)
	if cwd == "" || strings.ContainsRune(cwd, 0) {
		return "", nil, errors.New("codex requires a valid cwd")
	}
	modeStr := req.Mode
	if strings.TrimSpace(modeStr) == "" {
		modeStr = agent.DefaultMode
	}
	mode, err := validateCodexMode(modeStr)
	if err != nil {
		return "", nil, err
	}
	modelStr := req.Model
	if strings.TrimSpace(modelStr) == "" {
		modelStr = agent.DefaultModel
	}
	model, err := validateSafeToken("model", modelStr, 128)
	if err != nil {
		return "", nil, err
	}
	effort, err := ValidateReasoningEffort(KindCodex, req.ReasoningEffort)
	if err != nil {
		return "", nil, err
	}
	extra, err := validateExtraArgs(agent.ExtraArgs)
	if err != nil {
		return "", nil, err
	}
	args := []string{"-C", cwd}
	args = append(args, codexModeArgsFor(mode, agent.Capabilities)...)
	if model != "" {
		args = append(args, "-m", model)
	}
	if effort != "" {
		args = append(args, "-c", "model_reasoning_effort="+effort)
	}
	args = append(args, extra...)
	if convID != "" {
		args = append(args, "resume", convID)
	}
	return bin, args, nil
}

// claudeAdapter:
//   - Stream: claude -p --output-format stream-json --verbose --include-partial-messages [--resume <id>] [--permission-mode <mode>] [--model <model>] [extra...] -- <prompt>
//   - PTY:    claude [--resume <id>] [--permission-mode <mode>] [--model <model>] [extra...]
type claudeAdapter struct{}

func (claudeAdapter) Kind() string         { return KindClaude }
func (claudeAdapter) SupportsStream() bool { return true }
func (claudeAdapter) SupportsPTY() bool    { return true }

func (claudeAdapter) BuildStreamCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
	bin, err := validateBinaryPath(agent)
	if err != nil {
		return "", nil, err
	}
	prompt, err := validatePromptWithAttachments(req.Prompt, req.Attachments, KindClaude)
	if err != nil {
		return "", nil, err
	}
	convID, err := validateSafeToken("conversation_id", req.ConversationID, 256)
	if err != nil {
		return "", nil, err
	}
	modeStr := req.Mode
	if strings.TrimSpace(modeStr) == "" {
		modeStr = agent.DefaultMode
	}
	modeArgs, err := resolveClaudeModeArgs(modeStr, agent.Capabilities, false)
	if err != nil {
		return "", nil, err
	}
	modelStr := req.Model
	if strings.TrimSpace(modelStr) == "" {
		modelStr = agent.DefaultModel
	}
	model, err := validateSafeToken("model", modelStr, 128)
	if err != nil {
		return "", nil, err
	}
	effort, err := ValidateReasoningEffort(KindClaude, req.ReasoningEffort)
	if err != nil {
		return "", nil, err
	}
	extra, err := validateExtraArgs(agent.ExtraArgs)
	if err != nil {
		return "", nil, err
	}
	args := []string{"-p", "--output-format", "stream-json", "--verbose", "--include-partial-messages"}
	if convID != "" {
		args = append(args, "--resume", convID)
	}
	args = append(args, modeArgs...)
	if model != "" {
		args = append(args, "--model", model)
	}
	if effort != "" && (!agent.Capabilities.Probed || agent.Capabilities.ClaudeEffortFlag) {
		args = append(args, "--effort", effort)
	}
	args = append(args, extra...)
	args = append(args, "--", prompt)
	return bin, args, nil
}

func (claudeAdapter) BuildPTYCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
	bin, err := validateBinaryPath(agent)
	if err != nil {
		return "", nil, err
	}
	convID, err := validateSafeToken("conversation_id", req.ConversationID, 256)
	if err != nil {
		return "", nil, err
	}
	modeStr := req.Mode
	if strings.TrimSpace(modeStr) == "" {
		modeStr = agent.DefaultMode
	}
	modeArgs, err := resolveClaudeModeArgs(modeStr, agent.Capabilities, false)
	if err != nil {
		return "", nil, err
	}
	modelStr := req.Model
	if strings.TrimSpace(modelStr) == "" {
		modelStr = agent.DefaultModel
	}
	model, err := validateSafeToken("model", modelStr, 128)
	if err != nil {
		return "", nil, err
	}
	effort, err := ValidateReasoningEffort(KindClaude, req.ReasoningEffort)
	if err != nil {
		return "", nil, err
	}
	extra, err := validateExtraArgs(agent.ExtraArgs)
	if err != nil {
		return "", nil, err
	}
	var args []string
	if convID != "" {
		args = append(args, "--resume", convID)
	}
	args = append(args, modeArgs...)
	if model != "" {
		args = append(args, "--model", model)
	}
	if effort != "" && (!agent.Capabilities.Probed || agent.Capabilities.ClaudeEffortFlag) {
		args = append(args, "--effort", effort)
	}
	args = append(args, extra...)
	return bin, args, nil
}

// geminiAdapter:
//   - Stream: gemini --prompt=<prompt> --output-format stream-json [--resume <id>] [--model <model>] [extra...]
//   - PTY:    gemini [--resume <id>] [--model <model>] [extra...]
type geminiAdapter struct{}

func (geminiAdapter) Kind() string         { return KindGemini }
func (geminiAdapter) SupportsStream() bool { return true }
func (geminiAdapter) SupportsPTY() bool    { return true }

func (geminiAdapter) BuildStreamCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
	bin, err := validateBinaryPath(agent)
	if err != nil {
		return "", nil, err
	}
	prompt, err := validatePromptWithAttachments(req.Prompt, req.Attachments, KindGemini)
	if err != nil {
		return "", nil, err
	}
	convID, err := validateGeminiConversationID(req.ConversationID)
	if err != nil {
		return "", nil, err
	}
	modeStr := req.Mode
	if strings.TrimSpace(modeStr) == "" {
		modeStr = agent.DefaultMode
	}
	modeArgs, err := resolveGeminiModeArgs(modeStr, agent.Capabilities)
	if err != nil {
		return "", nil, err
	}
	modelStr := req.Model
	if strings.TrimSpace(modelStr) == "" {
		modelStr = agent.DefaultModel
	}
	model, err := validateSafeToken("model", modelStr, 128)
	if err != nil {
		return "", nil, err
	}
	extra, err := validateExtraArgs(agent.ExtraArgs)
	if err != nil {
		return "", nil, err
	}
	args := []string{"--prompt=" + prompt, "--output-format", "stream-json"}
	if convID != "" {
		args = append(args, "--resume", convID)
	}
	args = append(args, modeArgs...)
	if model != "" {
		args = append(args, "--model", model)
	}
	args = append(args, extra...)
	return bin, args, nil
}

func (geminiAdapter) BuildPTYCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
	bin, err := validateBinaryPath(agent)
	if err != nil {
		return "", nil, err
	}
	convID, err := validateGeminiConversationID(req.ConversationID)
	if err != nil {
		return "", nil, err
	}
	modeStr := req.Mode
	if strings.TrimSpace(modeStr) == "" {
		modeStr = agent.DefaultMode
	}
	modeArgs, err := resolveGeminiModeArgs(modeStr, agent.Capabilities)
	if err != nil {
		return "", nil, err
	}
	modelStr := req.Model
	if strings.TrimSpace(modelStr) == "" {
		modelStr = agent.DefaultModel
	}
	model, err := validateSafeToken("model", modelStr, 128)
	if err != nil {
		return "", nil, err
	}
	extra, err := validateExtraArgs(agent.ExtraArgs)
	if err != nil {
		return "", nil, err
	}
	var args []string
	if convID != "" {
		args = append(args, "--resume", convID)
	}
	args = append(args, modeArgs...)
	if model != "" {
		args = append(args, "--model", model)
	}
	args = append(args, extra...)
	return bin, args, nil
}

// customAdapter builds commands from a user-configured AgentConfig without any
// shell interpolation.
type customAdapter struct {
	mode string
}

func (customAdapter) Kind() string { return KindCustom }

func (c customAdapter) SupportsStream() bool {
	m := strings.ToLower(strings.TrimSpace(c.mode))
	return m == CustomModePromptFlag || m == CustomModeACP
}

func (customAdapter) SupportsPTY() bool { return true }

func isKnownPromptValueLongFlag(flag string) bool {
	switch strings.ToLower(strings.TrimSpace(flag)) {
	case "--prompt", "--message", "--query", "--input", "--text", "--instruction", "--task", "--ask":
		return true
	default:
		return false
	}
}

func isKnownBooleanLongFlag(flag string) bool {
	switch strings.ToLower(strings.TrimSpace(flag)) {
	case "--verbose", "--json", "--quiet", "--debug", "--stream", "--print",
		"--no-color", "--yes", "--non-interactive", "--headless", "--raw",
		"--plain", "--markdown", "--no-stream", "--fast", "--deep",
		"--include-partial-messages", "--skip-git-repo-check", "--full-auto", "--sandbox":
		return true
	default:
		return false
	}
}

func (c customAdapter) BuildStreamCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
	if !c.SupportsStream() {
		return "", nil, ErrStreamNotSupported
	}
	bin, err := validateBinaryPath(agent)
	if err != nil {
		return "", nil, err
	}
	prompt, err := validatePromptWithAttachments(req.Prompt, req.Attachments, KindCustom)
	if err != nil {
		return "", nil, err
	}
	extra, err := validateExtraArgs(agent.ExtraArgs)
	if err != nil {
		return "", nil, err
	}
	args := make([]string, 0, len(agent.PromptArgs)+len(extra)+2)
	replaced := false
	extraAppended := false
	leadingDash := strings.HasPrefix(prompt, "-")
	for i, arg := range agent.PromptArgs {
		if strings.ContainsRune(arg, 0) {
			return "", nil, errors.New("prompt_args contains NUL byte")
		}
		if isOptionBoundPromptArg(arg) {
			args = append(args, strings.TrimSuffix(arg, "{{prompt}}")+prompt)
			replaced = true
			continue
		}
		if arg == "--" {
			if !extraAppended && len(extra) > 0 {
				args = append(args, extra...)
				extraAppended = true
			}
			args = append(args, arg)
			continue
		}
		if arg == "{{prompt}}" {
			replaced = true
			hasTrailing := i < len(agent.PromptArgs)-1
			prev := ""
			if len(args) > 0 {
				prev = args[len(args)-1]
			}
			switch {
			case prev == "--":
				args = append(args, prompt)
			case strings.HasPrefix(prev, "-") && strings.Contains(prev, "="):
				// Bound flag (e.g. --format=json): prompt is positional.
				if !leadingDash {
					args = append(args, prompt)
				} else if !hasTrailing {
					if !extraAppended && len(extra) > 0 {
						args = append(args, extra...)
						extraAppended = true
					}
					args = append(args, "--", prompt)
				} else {
					return "", nil, ErrPromptOptionInjection
				}
			case strings.HasPrefix(prev, "--"):
				if isKnownPromptValueLongFlag(prev) {
					if leadingDash {
						args[len(args)-1] = prev + "=" + prompt
					} else {
						args = append(args, prompt)
					}
				} else if !leadingDash {
					// Preserve boolean flags (e.g. --verbose, --json) intact without turning them into --verbose=...
					args = append(args, prompt)
				} else if isKnownBooleanLongFlag(prev) {
					if !hasTrailing {
						if !extraAppended && len(extra) > 0 {
							args = append(args, extra...)
							extraAppended = true
						}
						args = append(args, "--", prompt)
					} else {
						return "", nil, ErrPromptOptionInjection
					}
				} else {
					return "", nil, ErrPromptOptionInjection
				}
			case strings.HasPrefix(prev, "-"):
				if leadingDash {
					return "", nil, ErrPromptOptionInjection
				}
				args = append(args, prompt)
			default:
				if !hasTrailing {
					if !extraAppended && len(extra) > 0 {
						args = append(args, extra...)
						extraAppended = true
					}
					if leadingDash {
						args = append(args, "--", prompt)
					} else {
						args = append(args, prompt)
					}
				} else {
					if leadingDash {
						return "", nil, ErrPromptOptionInjection
					}
					args = append(args, prompt)
				}
			}
			continue
		}
		args = append(args, arg)
	}
	if !extraAppended && len(extra) > 0 {
		args = append(args, extra...)
	}
	if !replaced {
		args = append(args, "--", prompt)
	}
	return bin, args, nil
}

func (customAdapter) BuildPTYCmd(agent DetectedAgent, _ CommandRequest) (string, []string, error) {
	bin, err := validateBinaryPath(agent)
	if err != nil {
		return "", nil, err
	}
	extra, err := validateExtraArgs(agent.ExtraArgs)
	if err != nil {
		return "", nil, err
	}
	args := make([]string, 0, len(agent.PTYArgs)+len(extra))
	for _, arg := range agent.PTYArgs {
		if strings.ContainsRune(arg, 0) {
			return "", nil, errors.New("pty_args contains NUL byte")
		}
		args = append(args, arg)
	}
	args = append(args, extra...)
	return bin, args, nil
}
