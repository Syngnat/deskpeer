package agentcli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

func (r *Runner) runClaudeInteractiveStream(ctx context.Context, req StreamRunRequest, realCwd string) (StreamRunResult, error) {
	bin, err := validateBinaryPath(req.Agent)
	if err != nil {
		return StreamRunResult{}, err
	}
	prompt, err := validatePromptWithAttachments(req.Prompt, req.Attachments, KindClaude)
	if err != nil {
		return StreamRunResult{}, err
	}
	convID, err := validateSafeToken("conversation_id", req.ConversationID, 256)
	if err != nil {
		return StreamRunResult{}, err
	}
	modeStr := strings.TrimSpace(req.Mode)
	if modeStr == "" {
		modeStr = strings.TrimSpace(req.Agent.DefaultMode)
	}
	modeArgs, err := resolveClaudeModeArgs(modeStr, req.Agent.Capabilities, true)
	if err != nil {
		return StreamRunResult{}, err
	}
	modelStr := strings.TrimSpace(req.Model)
	if modelStr == "" {
		modelStr = strings.TrimSpace(req.Agent.DefaultModel)
	}
	model, err := validateSafeToken("model", modelStr, 128)
	if err != nil {
		return StreamRunResult{}, err
	}
	effort, err := ValidateReasoningEffort(KindClaude, req.ReasoningEffort)
	if err != nil {
		return StreamRunResult{}, err
	}
	extra, err := validateExtraArgs(req.Agent.ExtraArgs)
	if err != nil {
		return StreamRunResult{}, err
	}

	args := []string{
		"-p",
		"--input-format", "stream-json",
		"--output-format", "stream-json",
		"--verbose",
		"--include-partial-messages",
		"--permission-prompt-tool", "stdio",
	}
	if convID != "" {
		args = append(args, "--resume", convID)
	}
	args = append(args, modeArgs...)
	if model != "" {
		args = append(args, "--model", model)
	}
	if effort != "" && (!req.Agent.Capabilities.Probed || req.Agent.Capabilities.ClaudeEffortFlag) {
		args = append(args, "--effort", effort)
	}
	args = append(args, extra...)

	mp, err := r.startManagedInteractiveProcess(ctx, req, bin, args, realCwd)
	if err != nil {
		return StreamRunResult{}, err
	}
	defer mp.releaseRunner()

	startedAt := time.Now()
	var sawModelDelta atomic.Bool
	emit := makeTrackedEventEmitter(req.OnEvent, &sawModelDelta)
	jw := newJSONLineWriter(mp.proc.Stdin())

	// Send SDK initialize + initial user prompt over bidirectional stream-json stdin.
	if err := jw.WriteJSON(map[string]any{
		"type":       "control_request",
		"request_id": "deskpeer-init",
		"request":    map[string]any{"subtype": "initialize"},
	}); err != nil {
		_, _ = mp.finishProcess(jw, true)
		return StreamRunResult{}, errInteractiveFallback
	}
	if err := jw.WriteJSON(map[string]any{
		"type": "user",
		"message": map[string]any{
			"role":    "user",
			"content": buildClaudeUserContent(realCwd, prompt, req.Attachments),
		},
	}); err != nil {
		_, _ = mp.finishProcess(jw, true)
		return StreamRunResult{}, errInteractiveFallback
	}
	if !sawModelDelta.Load() {
		emit(protocol.AgentStreamEvent{
			Kind:   protocol.AgentEventStatus,
			Status: WaitingForModelResponseStatus,
		})
	}

	stopCancelWatch := make(chan struct{})
	cancelWatchDone := make(chan struct{})
	go func() {
		defer close(cancelWatchDone)
		select {
		case <-mp.runCtx.Done():
			jw.Close()
			mp.proc.Terminate()
		case <-stopCancelWatch:
		}
	}()

	parser := NewStreamParser(KindClaude)
	if convID != "" {
		parser.seedConversationID(convID)
	}

	var (
		reqWG      sync.WaitGroup
		emittedAny atomic.Bool
		stdoutDone = make(chan struct{})
	)
	mp.SetStdoutDone(stdoutDone)
	stdout := mp.proc.Stdout()
	go func() {
		defer close(stdoutDone)
		if stdout == nil {
			return
		}
		defer mp.CloseStdout()
		readStreamLines(stdout, maxStreamLineBytes, func(line string, truncated bool) {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				return
			}
			if !truncated && strings.HasPrefix(trimmed, "{") {
				var obj map[string]any
				if err := json.Unmarshal([]byte(trimmed), &obj); err == nil {
					evType := strings.ToLower(getString(obj, "type"))
					switch evType {
					case "control_response":
						return
					case "control_request":
						reqWG.Add(1)
						go func(payload map[string]any) {
							defer reqWG.Done()
							handleClaudeControlRequest(mp.runCtx, req, jw, payload)
						}(obj)
						return
					}
				}
			}
			for _, ev := range parser.ParseLineWithMeta(line, truncated) {
				emittedAny.Store(true)
				emit(ev)
			}
			if parser.SawTurnDone() {
				jw.Close()
			}
		})
	}()

	// Unblock as soon as stdout reaches EOF, the Claude CLI process exits, or
	// runCtx is cancelled so detached grandchildren inheriting stdout can never
	// wedge Runner.activeRun before finishProcess drains and closes stdout.
	select {
	case <-stdoutDone:
	case <-mp.procWaitDone:
	case <-mp.runCtx.Done():
	}
	cancelled := mp.runCtx.Err() != nil
	close(stopCancelWatch)
	<-cancelWatchDone
	exitCode, waitErr := mp.finishProcess(jw, cancelled)
	mp.cancel()
	reqWG.Wait()

	durMs := time.Since(startedAt).Milliseconds()
	confirmedConvID := parser.ConfirmedConversationID() || (!cancelled && exitCode == 0 && waitErr == nil && parser.ConversationID() != "")
	outConvID := ""
	if confirmedConvID {
		outConvID = parser.ConversationID()
	}

	if !parser.SawTurnDone() {
		if !cancelled && !emittedAny.Load() && exitCode != 0 {
			return StreamRunResult{}, errInteractiveFallback
		}
		if cancelled {
			emit(protocol.AgentStreamEvent{
				Kind:           protocol.AgentEventTurnDone,
				ConversationID: outConvID,
				Status:         "cancelled",
				DurationMs:     durMs,
				ExitCode:       exitCode,
			})
		} else if exitCode != 0 || waitErr != nil {
			stderrStr := strings.TrimSpace(mp.stderrBuf.String())
			errMsg := parser.LastError()
			if stderrStr != "" {
				errMsg = formatStderrFailure(stderrStr, exitCode, waitErr)
			} else if errMsg == "" {
				errMsg = formatStderrFailure("", exitCode, waitErr)
			}
			emit(protocol.AgentStreamEvent{Kind: protocol.AgentEventError, Error: errMsg, ExitCode: exitCode})
			emit(protocol.AgentStreamEvent{
				Kind:           protocol.AgentEventTurnDone,
				ConversationID: outConvID,
				DurationMs:     durMs,
				ExitCode:       exitCode,
				Error:          errMsg,
			})
		} else {
			emit(protocol.AgentStreamEvent{
				Kind:           protocol.AgentEventTurnDone,
				ConversationID: outConvID,
				DurationMs:     durMs,
				ExitCode:       0,
			})
		}
	}

	return StreamRunResult{
		ConversationID:          outConvID,
		ConfirmedConversationID: confirmedConvID,
		ExitCode:                exitCode,
		Cancelled:               cancelled,
		DurationMs:              durMs,
	}, nil
}

func handleClaudeControlRequest(ctx context.Context, req StreamRunRequest, jw *jsonLineWriter, obj map[string]any) {
	reqID := strings.TrimSpace(getString(obj, "request_id"))
	inner := getMap(obj, "request")
	if reqID == "" || inner == nil {
		return
	}
	subtype := strings.ToLower(getString(inner, "subtype"))
	if subtype != "can_use_tool" {
		sendClaudeControlError(jw, reqID, "unsupported control_request subtype: "+subtype)
		return
	}

	toolName := strings.TrimSpace(getString(inner, "tool_name"))
	inputMap := getMap(inner, "input")
	if inputMap == nil {
		inputMap = map[string]any{}
	}

	if strings.EqualFold(toolName, "AskUserQuestion") {
		handleClaudeAskUserQuestion(ctx, req, jw, reqID, inputMap)
		return
	}

	if req.OnApproval == nil {
		sendClaudeToolDecision(jw, reqID, "deny", nil, nil, "Interactive permission handler unavailable.")
		return
	}

	displayName := strings.TrimSpace(getString(inner, "display_name"))
	if displayName == "" {
		displayName = toolName
	}
	desc := strings.TrimSpace(getString(inner, "description"))
	title := displayName
	if desc != "" && !strings.EqualFold(desc, displayName) {
		title = fmt.Sprintf("%s: %s", displayName, desc)
	}
	detail := claudeToolApprovalDetail(toolName, inputMap)
	suggestions := getSlice(inner, "permission_suggestions")

	options := []protocol.AgentApprovalOption{
		{ID: "allow_once", Label: "Allow once", Decision: protocol.AgentApprovalAllowOnce},
	}
	if len(suggestions) > 0 {
		options = append(options,
			protocol.AgentApprovalOption{ID: "allow_session", Label: "Allow in this session", Decision: protocol.AgentApprovalAllowSession},
			protocol.AgentApprovalOption{ID: "allow_always", Label: "Always allow (save rule)", Decision: protocol.AgentApprovalAllowAlways},
		)
	}
	options = append(options, protocol.AgentApprovalOption{ID: "deny", Label: "Deny", Decision: protocol.AgentApprovalDeny})

	aprReq := protocol.AgentApprovalRequest{
		ID:       protocol.NewID(),
		Action:   "cli_permission",
		ToolName: toolName,
		Title:    truncateInteractiveText(title, 240),
		Detail:   truncateInteractiveText(detail, 2048),
		Risk:     classifyCommandRisk(detail),
		Reason:   truncateInteractiveText(strings.TrimSpace(getString(inner, "decision_reason")), 320),
		Options:  options,
	}

	dec, chosenOptID, err := req.OnApproval(ctx, aprReq)
	if err != nil || strings.EqualFold(dec, protocol.AgentApprovalDeny) {
		sendClaudeToolDecision(jw, reqID, "deny", nil, nil, "User denied permission.")
		return
	}
	effectiveDec := strings.ToLower(strings.TrimSpace(dec))
	if match, ok := findApprovalOptionMatch(options, dec, chosenOptID); ok && match.Decision != "" {
		effectiveDec = match.Decision
	}

	var updatedPerms []any
	switch effectiveDec {
	case protocol.AgentApprovalAllowSession:
		updatedPerms = cloneClaudePermissionSuggestions(suggestions, "session")
	case protocol.AgentApprovalAllowAlways:
		updatedPerms = cloneClaudePermissionSuggestions(suggestions, "")
	}
	sendClaudeToolDecision(jw, reqID, "allow", inputMap, updatedPerms, "")
}

func handleClaudeAskUserQuestion(
	ctx context.Context,
	req StreamRunRequest,
	jw *jsonLineWriter,
	reqID string,
	inputMap map[string]any,
) {
	if req.OnQuestion == nil {
		sendClaudeToolDecision(jw, reqID, "deny", nil, nil, "Interactive question handler unavailable.")
		return
	}
	rawQs := getSlice(inputMap, "questions")
	items := make([]protocol.AgentQuestionItem, 0, len(rawQs))
	for idx, rawQ := range rawQs {
		if len(items) >= protocol.AgentMaxQuestionsPerRequest {
			break
		}
		qm, ok := rawQ.(map[string]any)
		if !ok {
			continue
		}
		qText := strings.TrimSpace(getString(qm, "question"))
		if qText == "" {
			continue
		}
		rawOpts := getSlice(qm, "options")
		choices := make([]protocol.AgentQuestionChoice, 0, len(rawOpts))
		for _, ro := range rawOpts {
			if len(choices) >= protocol.AgentMaxChoicesPerQuestion {
				break
			}
			om, ok := ro.(map[string]any)
			if !ok {
				continue
			}
			rawLabel := strings.TrimSpace(getString(om, "label"))
			if rawLabel == "" {
				continue
			}
			cleanLabel, rec := extractRecommendedChoice(rawLabel)
			choices = append(choices, protocol.AgentQuestionChoice{
				ID:          rawLabel,
				Label:       truncateInteractiveText(cleanLabel, 240),
				Description: truncateInteractiveText(strings.TrimSpace(getString(om, "description")), 320),
				Recommended: rec,
			})
		}
		items = append(items, protocol.AgentQuestionItem{
			ID:          fmt.Sprintf("q%d", idx+1),
			Header:      truncateInteractiveText(strings.TrimSpace(getString(qm, "header")), 120),
			Question:    truncateInteractiveText(qText, 512),
			MultiSelect: getBool(qm, "multiSelect"),
			AllowOther:  true,
			Options:     choices,
		})
	}
	if len(items) == 0 {
		sendClaudeToolDecision(jw, reqID, "deny", nil, nil, "No valid questions provided.")
		return
	}

	qReq := protocol.AgentQuestionRequest{
		ID:        protocol.NewID(),
		Title:     "Agent Question",
		Questions: items,
	}
	answers, cancelled, err := req.OnQuestion(ctx, qReq)
	if err != nil || cancelled {
		sendClaudeToolDecision(jw, reqID, "deny", nil, nil, "User skipped the question.")
		return
	}

	byID := buildInteractiveAnswerLookup(answers)
	ansMap := make(map[string]string, len(items))
	for _, item := range items {
		ans, ok := byID[item.ID]
		if !ok {
			continue
		}
		parts := make([]string, 0, len(ans.Selected)+1)
		for _, sel := range ans.Selected {
			if s := strings.TrimSpace(sel); s != "" {
				parts = append(parts, s)
			}
		}
		if other := strings.TrimSpace(ans.OtherText); other != "" {
			parts = append(parts, other)
		}
		if len(parts) > 0 {
			ansMap[item.Question] = strings.Join(parts, ", ")
		}
	}

	updated := make(map[string]any, len(inputMap)+1)
	for k, v := range inputMap {
		updated[k] = v
	}
	updated["answers"] = ansMap
	sendClaudeToolDecision(jw, reqID, "allow", updated, nil, "")
}

func claudeToolApprovalDetail(toolName string, inputMap map[string]any) string {
	if cmd := strings.TrimSpace(getString(inputMap, "command")); cmd != "" {
		return cmd
	}
	if path := strings.TrimSpace(getString(inputMap, "file_path", "path", "notebook_path")); path != "" {
		return path
	}
	if url := strings.TrimSpace(getString(inputMap, "url", "query")); url != "" {
		return url
	}
	return summarizeAny(inputMap)
}

func cloneClaudePermissionSuggestions(suggestions []any, overrideDest string) []any {
	if len(suggestions) == 0 {
		return nil
	}
	out := make([]any, 0, len(suggestions))
	for _, s := range suggestions {
		sm, ok := s.(map[string]any)
		if !ok {
			out = append(out, s)
			continue
		}
		cp := make(map[string]any, len(sm))
		for k, v := range sm {
			cp[k] = v
		}
		if overrideDest != "" {
			cp["destination"] = overrideDest
		}
		out = append(out, cp)
	}
	return out
}

func sendClaudeToolDecision(
	jw *jsonLineWriter,
	reqID, behavior string,
	updatedInput map[string]any,
	updatedPermissions []any,
	denyMessage string,
) {
	inner := map[string]any{
		"behavior": behavior,
	}
	if behavior == "allow" {
		if updatedInput == nil {
			updatedInput = map[string]any{}
		}
		inner["updatedInput"] = updatedInput
		if len(updatedPermissions) > 0 {
			inner["updatedPermissions"] = updatedPermissions
		}
	} else {
		if denyMessage == "" {
			denyMessage = "Permission denied"
		}
		inner["message"] = denyMessage
	}
	_ = jw.WriteJSON(map[string]any{
		"type": "control_response",
		"response": map[string]any{
			"subtype":    "success",
			"request_id": reqID,
			"response":   inner,
		},
	})
}

func sendClaudeControlError(jw *jsonLineWriter, reqID, errMsg string) {
	_ = jw.WriteJSON(map[string]any{
		"type": "control_response",
		"response": map[string]any{
			"subtype":    "error",
			"request_id": reqID,
			"error":      errMsg,
		},
	})
}
