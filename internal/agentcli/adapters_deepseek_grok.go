package agentcli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func validateDeepSeekMode(mode string) (string, error) {
	trimmed := strings.TrimSpace(mode)
	if trimmed == "" {
		return "", nil
	}
	switch trimmed {
	case "default", "headless":
		return trimmed, nil
	default:
		return "", fmt.Errorf("unsupported deepseek mode %q", trimmed)
	}
}

func validateGrokMode(mode string) (string, error) {
	trimmed := strings.TrimSpace(mode)
	if trimmed == "" {
		return "", nil
	}
	switch trimmed {
	case "default", "acceptEdits", "auto", "plan", "always-approve", "dontAsk", "sandbox":
		return trimmed, nil
	default:
		return "", fmt.Errorf("unsupported grok mode %q", trimmed)
	}
}

// deepSeekAdapter invokes DeepSeek Harness (`dsh`):
//   - Stream: dsh --profile headless [--json] [--resume <id>] [--model <model>] [--effort <effort>] [extra...] [--] <prompt>
//   - PTY:    dsh [--profile tui] [--resume <id>] [extra...]
type deepSeekAdapter struct{}

func (deepSeekAdapter) Kind() string         { return KindDeepSeek }
func (deepSeekAdapter) SupportsStream() bool { return true }
func (deepSeekAdapter) SupportsPTY() bool    { return true }

func (deepSeekAdapter) BuildStreamCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
	bin, err := validateBinaryPath(agent)
	if err != nil {
		return "", nil, err
	}
	prompt, err := validatePromptWithAttachments(req.Prompt, req.Attachments, KindDeepSeek)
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
	if _, err := validateDeepSeekMode(modeStr); err != nil {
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
	effort, err := ValidateReasoningEffort(KindDeepSeek, req.ReasoningEffort)
	if err != nil {
		return "", nil, err
	}
	extra, err := validateExtraArgs(agent.ExtraArgs)
	if err != nil {
		return "", nil, err
	}

	args := []string{"--profile", "headless"}
	if !agent.Capabilities.Probed || agent.Capabilities.DeepSeekJSONFlag {
		args = append(args, "--json")
	}
	if convID != "" && (!agent.Capabilities.Probed || agent.Capabilities.DeepSeekResumeFlag) {
		args = append(args, "--resume", convID)
	}
	if model != "" && (!agent.Capabilities.Probed || agent.Capabilities.DeepSeekModelFlag) {
		args = append(args, "--model", model)
	}
	if effort != "" && (!agent.Capabilities.Probed || agent.Capabilities.DeepSeekEffortFlag) {
		args = append(args, "--effort", effort)
	}
	args = append(args, extra...)
	if strings.HasPrefix(prompt, "-") {
		args = append(args, "--", prompt)
	} else {
		args = append(args, prompt)
	}
	return bin, args, nil
}

func (deepSeekAdapter) BuildPTYCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
	bin, err := validateBinaryPath(agent)
	if err != nil {
		return "", nil, err
	}
	convID, err := validateSafeToken("conversation_id", req.ConversationID, 256)
	if err != nil {
		return "", nil, err
	}
	extra, err := validateExtraArgs(agent.ExtraArgs)
	if err != nil {
		return "", nil, err
	}

	var args []string
	if agent.Capabilities.DeepSeekTUIProfile || hasDeepSeekTUIProfileOnDisk() {
		args = append(args, "--profile", "tui")
		if convID != "" && (!agent.Capabilities.Probed || agent.Capabilities.DeepSeekResumeFlag) {
			args = append(args, "--resume", convID)
		}
	}
	args = append(args, extra...)
	return bin, args, nil
}

func deepSeekHomeDir(home string) string {
	if env := strings.TrimSpace(os.Getenv("DSH_HOME")); env != "" {
		return filepath.Clean(env)
	}
	h := strings.TrimSpace(home)
	if h == "" {
		h = effectiveUserHomeDir()
	}
	if h == "" {
		return ""
	}
	return filepath.Join(h, ".dsh")
}

func hasDeepSeekTUIProfileOnDisk() bool {
	dshHome := deepSeekHomeDir("")
	if dshHome == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(dshHome, "profiles", "tui"))
	return err == nil && info.IsDir()
}

// grokAdapter invokes xAI Grok Build (`grok`):
//   - Stream: grok --prompt=<prompt> --output-format streaming-json [--resume <id>] [--model <model>] [mode flags] [extra...]
//   - PTY:    grok [--resume <id>] [--model <model>] [mode flags] [extra...]
type grokAdapter struct{}

func (grokAdapter) Kind() string         { return KindGrok }
func (grokAdapter) SupportsStream() bool { return true }
func (grokAdapter) SupportsPTY() bool    { return true }

func grokModeArgs(mode string, caps CLICapabilities) []string {
	switch mode {
	case "acceptEdits", "auto", "plan", "dontAsk":
		if !caps.Probed || caps.GrokPermissionMode {
			return []string{"--permission-mode", mode}
		}
	case "always-approve":
		if !caps.Probed || caps.GrokAlwaysApprove {
			return []string{"--always-approve"}
		}
		if caps.GrokPermissionMode {
			return []string{"--permission-mode", "bypassPermissions"}
		}
	case "sandbox":
		return []string{"--sandbox"}
	}
	return nil
}

func (grokAdapter) BuildStreamCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
	bin, err := validateBinaryPath(agent)
	if err != nil {
		return "", nil, err
	}
	prompt, err := validatePromptWithAttachments(req.Prompt, req.Attachments, KindGrok)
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
	mode, err := validateGrokMode(modeStr)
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
	effort, err := ValidateReasoningEffort(KindGrok, req.ReasoningEffort)
	if err != nil {
		return "", nil, err
	}
	extra, err := validateExtraArgs(agent.ExtraArgs)
	if err != nil {
		return "", nil, err
	}

	outFmt := "streaming-json"
	if agent.Capabilities.Probed && !agent.Capabilities.GrokStreamingJSON && agent.Capabilities.GrokStreamingMessagesJSON {
		outFmt = "streaming-messages-json"
	}
	args := []string{"--prompt=" + prompt, "--output-format", outFmt}
	if convID != "" {
		args = append(args, "--resume", convID)
	}
	args = append(args, grokModeArgs(mode, agent.Capabilities)...)
	if model != "" {
		args = append(args, "--model", model)
	}
	if effort != "" && agent.Capabilities.Probed && agent.Capabilities.GrokEffortFlag {
		args = append(args, "--effort", effort)
	}
	args = append(args, extra...)
	return bin, args, nil
}

func (grokAdapter) BuildPTYCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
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
	mode, err := validateGrokMode(modeStr)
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
	effort, err := ValidateReasoningEffort(KindGrok, req.ReasoningEffort)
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
	args = append(args, grokModeArgs(mode, agent.Capabilities)...)
	if model != "" {
		args = append(args, "--model", model)
	}
	if effort != "" && agent.Capabilities.Probed && agent.Capabilities.GrokEffortFlag {
		args = append(args, "--effort", effort)
	}
	args = append(args, extra...)
	return bin, args, nil
}
