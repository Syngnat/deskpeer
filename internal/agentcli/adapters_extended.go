package agentcli

import (
	"fmt"
	"strings"
)

func resolveExtendedModel(agent DetectedAgent, req CommandRequest) (string, error) {
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = strings.TrimSpace(agent.DefaultModel)
	}
	return validateSafeToken("model", model, 128)
}

func resolveExtendedMode(agent DetectedAgent, req CommandRequest) string {
	mode := strings.TrimSpace(req.Mode)
	if mode == "" {
		mode = strings.TrimSpace(agent.DefaultMode)
	}
	return CanonicalPermissionMode(mode)
}

// openCodeAdapter:
//   - Stream: opencode run --format json [--model <m>] [--session <id>] [--file <p>] [extra...] -- <prompt>
//   - PTY:    opencode [--session <id>] [--model <m>] [extra...]
type openCodeAdapter struct{}

func (openCodeAdapter) Kind() string         { return KindOpenCode }
func (openCodeAdapter) SupportsStream() bool { return true }
func (openCodeAdapter) SupportsPTY() bool    { return true }

func (openCodeAdapter) BuildStreamCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
	bin, err := validateBinaryPath(agent)
	if err != nil {
		return "", nil, err
	}
	prompt, err := validatePromptWithAttachments(req.Prompt, req.Attachments, KindOpenCode)
	if err != nil {
		return "", nil, err
	}
	convID, err := validateSafeToken("conversation_id", req.ConversationID, 256)
	if err != nil {
		return "", nil, err
	}
	model, err := resolveExtendedModel(agent, req)
	if err != nil {
		return "", nil, err
	}
	extra, err := validateExtraArgs(agent.ExtraArgs)
	if err != nil {
		return "", nil, err
	}
	args := []string{"run", "--format", "json"}
	if convID != "" {
		args = append(args, "--session", convID)
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	for _, att := range req.Attachments {
		if rel := strings.TrimSpace(att.RelPath); rel != "" && !strings.HasPrefix(rel, "-") {
			args = append(args, "--file", rel)
		}
	}
	args = append(args, extra...)
	args = append(args, "--", prompt)
	return bin, args, nil
}

func (openCodeAdapter) BuildPTYCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
	bin, err := validateBinaryPath(agent)
	if err != nil {
		return "", nil, err
	}
	convID, err := validateSafeToken("conversation_id", req.ConversationID, 256)
	if err != nil {
		return "", nil, err
	}
	model, err := resolveExtendedModel(agent, req)
	if err != nil {
		return "", nil, err
	}
	extra, err := validateExtraArgs(agent.ExtraArgs)
	if err != nil {
		return "", nil, err
	}
	var args []string
	if convID != "" {
		args = append(args, "--session", convID)
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	args = append(args, extra...)
	return bin, args, nil
}

// cursorAdapter:
//   - Stream: cursor-agent -p --output-format stream-json --stream-partial-output [--resume <id>] [--model <m>] [extra...] -- <prompt>
//   - PTY:    cursor-agent [--resume <id>] [--model <m>] [extra...]
type cursorAdapter struct{}

func (cursorAdapter) Kind() string         { return KindCursor }
func (cursorAdapter) SupportsStream() bool { return true }
func (cursorAdapter) SupportsPTY() bool    { return true }

func (cursorAdapter) BuildStreamCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
	bin, err := validateBinaryPath(agent)
	if err != nil {
		return "", nil, err
	}
	prompt, err := validatePromptWithAttachments(req.Prompt, req.Attachments, KindCursor)
	if err != nil {
		return "", nil, err
	}
	convID, err := validateSafeToken("conversation_id", req.ConversationID, 256)
	if err != nil {
		return "", nil, err
	}
	model, err := resolveExtendedModel(agent, req)
	if err != nil {
		return "", nil, err
	}
	extra, err := validateExtraArgs(agent.ExtraArgs)
	if err != nil {
		return "", nil, err
	}
	args := []string{"-p", "--output-format", "stream-json", "--stream-partial-output"}
	if resolveExtendedMode(agent, req) == ModeFullAccess {
		args = append(args, "--force")
	}
	if convID != "" {
		args = append(args, "--resume", convID)
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	args = append(args, extra...)
	args = append(args, "--", prompt)
	return bin, args, nil
}

func (cursorAdapter) BuildPTYCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
	bin, err := validateBinaryPath(agent)
	if err != nil {
		return "", nil, err
	}
	convID, err := validateSafeToken("conversation_id", req.ConversationID, 256)
	if err != nil {
		return "", nil, err
	}
	model, err := resolveExtendedModel(agent, req)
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
	if model != "" {
		args = append(args, "--model", model)
	}
	args = append(args, extra...)
	return bin, args, nil
}

// copilotAdapter:
//   - Stream: copilot -p=<prompt> --output-format json [--allow-all] [--resume <id>] [--model <m>] [extra...]
//   - PTY:    copilot [--resume <id>] [--model <m>] [extra...]
type copilotAdapter struct{}

func (copilotAdapter) Kind() string         { return KindCopilot }
func (copilotAdapter) SupportsStream() bool { return true }
func (copilotAdapter) SupportsPTY() bool    { return true }

func (copilotAdapter) BuildStreamCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
	bin, err := validateBinaryPath(agent)
	if err != nil {
		return "", nil, err
	}
	prompt, err := validatePromptWithAttachments(req.Prompt, req.Attachments, KindCopilot)
	if err != nil {
		return "", nil, err
	}
	convID, err := validateSafeToken("conversation_id", req.ConversationID, 256)
	if err != nil {
		return "", nil, err
	}
	model, err := resolveExtendedModel(agent, req)
	if err != nil {
		return "", nil, err
	}
	extra, err := validateExtraArgs(agent.ExtraArgs)
	if err != nil {
		return "", nil, err
	}
	args := []string{"--output-format", "json"}
	if mode := resolveExtendedMode(agent, req); mode == ModeFullAccess || mode == ModeApproveForMe {
		args = append(args, "--allow-all")
	}
	if convID != "" {
		args = append(args, "--resume", convID)
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	args = append(args, extra...)
	args = append(args, "--prompt="+prompt)
	return bin, args, nil
}

func (copilotAdapter) BuildPTYCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
	bin, err := validateBinaryPath(agent)
	if err != nil {
		return "", nil, err
	}
	convID, err := validateSafeToken("conversation_id", req.ConversationID, 256)
	if err != nil {
		return "", nil, err
	}
	model, err := resolveExtendedModel(agent, req)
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
	if model != "" {
		args = append(args, "--model", model)
	}
	args = append(args, extra...)
	return bin, args, nil
}

// kimiAdapter:
//   - Stream: kimi --print --output-format stream-json [--session <id>] [--model <m>] [--yolo] [extra...] --prompt=<prompt>
//   - PTY:    kimi [--session <id>] [--model <m>] [extra...]
type kimiAdapter struct{}

func (kimiAdapter) Kind() string         { return KindKimi }
func (kimiAdapter) SupportsStream() bool { return true }
func (kimiAdapter) SupportsPTY() bool    { return true }

func (kimiAdapter) BuildStreamCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
	bin, err := validateBinaryPath(agent)
	if err != nil {
		return "", nil, err
	}
	prompt, err := validatePromptWithAttachments(req.Prompt, req.Attachments, KindKimi)
	if err != nil {
		return "", nil, err
	}
	convID, err := validateSafeToken("conversation_id", req.ConversationID, 256)
	if err != nil {
		return "", nil, err
	}
	model, err := resolveExtendedModel(agent, req)
	if err != nil {
		return "", nil, err
	}
	extra, err := validateExtraArgs(agent.ExtraArgs)
	if err != nil {
		return "", nil, err
	}
	args := []string{"--print", "--output-format", "stream-json"}
	if resolveExtendedMode(agent, req) == ModeFullAccess {
		args = append(args, "--yolo")
	}
	if convID != "" {
		args = append(args, "--session", convID)
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	args = append(args, extra...)
	args = append(args, "--prompt="+prompt)
	return bin, args, nil
}

func (kimiAdapter) BuildPTYCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
	bin, err := validateBinaryPath(agent)
	if err != nil {
		return "", nil, err
	}
	convID, err := validateSafeToken("conversation_id", req.ConversationID, 256)
	if err != nil {
		return "", nil, err
	}
	model, err := resolveExtendedModel(agent, req)
	if err != nil {
		return "", nil, err
	}
	extra, err := validateExtraArgs(agent.ExtraArgs)
	if err != nil {
		return "", nil, err
	}
	var args []string
	if convID != "" {
		args = append(args, "--session", convID)
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	args = append(args, extra...)
	return bin, args, nil
}

// qwenAdapter:
//   - Stream: qwen --output-format stream-json [--resume <id>] [--model <m>] [--yolo] [extra...] --prompt=<prompt>
//   - PTY:    qwen [--resume <id>] [--model <m>] [extra...]
type qwenAdapter struct{}

func (qwenAdapter) Kind() string         { return KindQwen }
func (qwenAdapter) SupportsStream() bool { return true }
func (qwenAdapter) SupportsPTY() bool    { return true }

func (qwenAdapter) BuildStreamCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
	bin, err := validateBinaryPath(agent)
	if err != nil {
		return "", nil, err
	}
	prompt, err := validatePromptWithAttachments(req.Prompt, req.Attachments, KindQwen)
	if err != nil {
		return "", nil, err
	}
	convID, err := validateSafeToken("conversation_id", req.ConversationID, 256)
	if err != nil {
		return "", nil, err
	}
	model, err := resolveExtendedModel(agent, req)
	if err != nil {
		return "", nil, err
	}
	extra, err := validateExtraArgs(agent.ExtraArgs)
	if err != nil {
		return "", nil, err
	}
	args := []string{"--output-format", "stream-json"}
	if resolveExtendedMode(agent, req) == ModeFullAccess {
		args = append(args, "--yolo")
	}
	if convID != "" {
		args = append(args, "--resume", convID)
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	args = append(args, extra...)
	args = append(args, "--prompt="+prompt)
	return bin, args, nil
}

func (qwenAdapter) BuildPTYCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
	bin, err := validateBinaryPath(agent)
	if err != nil {
		return "", nil, err
	}
	convID, err := validateSafeToken("conversation_id", req.ConversationID, 256)
	if err != nil {
		return "", nil, err
	}
	model, err := resolveExtendedModel(agent, req)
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
	if model != "" {
		args = append(args, "--model", model)
	}
	args = append(args, extra...)
	return bin, args, nil
}

// gooseAdapter:
//   - Stream: goose run --output-format json [--name <id>] [extra...] --text=<prompt>
//   - PTY:    goose session [--name <id>] [extra...]
type gooseAdapter struct{}

func (gooseAdapter) Kind() string         { return KindGoose }
func (gooseAdapter) SupportsStream() bool { return true }
func (gooseAdapter) SupportsPTY() bool    { return true }

func (gooseAdapter) BuildStreamCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
	bin, err := validateBinaryPath(agent)
	if err != nil {
		return "", nil, err
	}
	prompt, err := validatePromptWithAttachments(req.Prompt, req.Attachments, KindGoose)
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
	args := []string{"run", "--output-format", "json"}
	if convID != "" {
		args = append(args, "--name", convID, "--resume")
	}
	args = append(args, extra...)
	args = append(args, "--text="+prompt)
	return bin, args, nil
}

func (gooseAdapter) BuildPTYCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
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
	args := []string{"session"}
	if convID != "" {
		args = append(args, "--name", convID, "--resume")
	}
	args = append(args, extra...)
	return bin, args, nil
}

// kiroAdapter:
//   - Stream: kiro-cli chat --no-interactive [--trust-all-tools] [--resume-id <id>] [extra...] -- <prompt>
//   - PTY:    kiro-cli chat [--resume-id <id>] [extra...]
type kiroAdapter struct{}

func (kiroAdapter) Kind() string         { return KindKiro }
func (kiroAdapter) SupportsStream() bool { return true }
func (kiroAdapter) SupportsPTY() bool    { return true }

func (kiroAdapter) BuildStreamCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
	bin, err := validateBinaryPath(agent)
	if err != nil {
		return "", nil, err
	}
	prompt, err := validatePromptWithAttachments(req.Prompt, req.Attachments, KindKiro)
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
	args := []string{"chat", "--no-interactive"}
	if mode := resolveExtendedMode(agent, req); mode == ModeFullAccess || mode == ModeApproveForMe {
		args = append(args, "--trust-all-tools")
	}
	if convID != "" {
		args = append(args, "--resume-id", convID)
	}
	args = append(args, extra...)
	args = append(args, "--", prompt)
	return bin, args, nil
}

func (kiroAdapter) BuildPTYCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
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
	args := []string{"chat"}
	if convID != "" {
		args = append(args, "--resume-id", convID)
	}
	args = append(args, extra...)
	return bin, args, nil
}

// aiderAdapter:
//   - Stream: aider --yes-always --no-stream [--model <m>] [extra...] --message=<prompt>
//   - PTY:    aider [--model <m>] [extra...]
type aiderAdapter struct{}

func (aiderAdapter) Kind() string         { return KindAider }
func (aiderAdapter) SupportsStream() bool { return true }
func (aiderAdapter) SupportsPTY() bool    { return true }

func (aiderAdapter) BuildStreamCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
	bin, err := validateBinaryPath(agent)
	if err != nil {
		return "", nil, err
	}
	prompt, err := validatePromptWithAttachments(req.Prompt, req.Attachments, KindAider)
	if err != nil {
		return "", nil, err
	}
	model, err := resolveExtendedModel(agent, req)
	if err != nil {
		return "", nil, err
	}
	extra, err := validateExtraArgs(agent.ExtraArgs)
	if err != nil {
		return "", nil, err
	}
	args := []string{"--yes-always", "--no-stream", "--no-pretty"}
	if model != "" {
		args = append(args, "--model", model)
	}
	args = append(args, extra...)
	args = append(args, fmt.Sprintf("--message=%s", prompt))
	return bin, args, nil
}

func (aiderAdapter) BuildPTYCmd(agent DetectedAgent, req CommandRequest) (string, []string, error) {
	bin, err := validateBinaryPath(agent)
	if err != nil {
		return "", nil, err
	}
	model, err := resolveExtendedModel(agent, req)
	if err != nil {
		return "", nil, err
	}
	extra, err := validateExtraArgs(agent.ExtraArgs)
	if err != nil {
		return "", nil, err
	}
	var args []string
	if model != "" {
		args = append(args, "--model", model)
	}
	args = append(args, extra...)
	return bin, args, nil
}
