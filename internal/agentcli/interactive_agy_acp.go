package agentcli

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

func (r *Runner) runAgyACPStream(ctx context.Context, req StreamRunRequest, realCwd string) (StreamRunResult, error) {
	bin, err := validateBinaryPath(req.Agent)
	if err != nil {
		return StreamRunResult{}, err
	}
	prompt, err := validatePromptWithAttachments(req.Prompt, req.Attachments, KindAgy)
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
	acpMode, skipPerms, err := resolveAgyMode(modeStr, req.Agent.Capabilities)
	if err != nil {
		return StreamRunResult{}, err
	}
	modelStr := strings.TrimSpace(req.Model)
	if modelStr == "" {
		modelStr = strings.TrimSpace(req.Agent.DefaultModel)
	}
	effort, err := ValidateReasoningEffort(KindAgy, req.ReasoningEffort)
	if err != nil {
		return StreamRunResult{}, err
	}
	resolvedModel, resolvedEffort := ResolveAgyModelAndEffort(req.Agent, modelStr, effort)
	if _, err := validateSafeToken("model", resolvedModel, 128); err != nil {
		return StreamRunResult{}, err
	}
	extra, err := validateExtraArgs(req.Agent.ExtraArgs)
	if err != nil {
		return StreamRunResult{}, err
	}

	args := []string{"acp", "--stdio"}
	if skipPerms {
		args = append(args, "--dangerously-skip-permissions")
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

	var (
		nextRPCID  atomic.Int64
		respMu     sync.Mutex
		respChans  = make(map[string]chan map[string]any)
		reqWG      sync.WaitGroup
		emittedAny atomic.Bool
		sessionMu  sync.Mutex
		sessionID  string
		inTokens   int
		outTokens  int
		seenTools  = make(map[string]bool)
		promptDone atomic.Bool
		stdoutDone = make(chan struct{})
	)

	sendRPC := func(method string, params any) (string, <-chan map[string]any, error) {
		idNum := nextRPCID.Add(1)
		idKey := strconv.FormatInt(idNum, 10)
		ch := make(chan map[string]any, 1)
		respMu.Lock()
		respChans[idKey] = ch
		respMu.Unlock()
		if err := jw.WriteJSON(map[string]any{
			"jsonrpc": "2.0",
			"id":      idNum,
			"method":  method,
			"params":  params,
		}); err != nil {
			respMu.Lock()
			delete(respChans, idKey)
			respMu.Unlock()
			return "", nil, err
		}
		return idKey, ch, nil
	}

	waitRPC := func(callCtx context.Context, idKey string, ch <-chan map[string]any) (map[string]any, error) {
		defer func() {
			respMu.Lock()
			delete(respChans, idKey)
			respMu.Unlock()
		}()
		select {
		case resp, ok := <-ch:
			if !ok {
				return nil, fmt.Errorf("agy acp closed before response")
			}
			return resp, nil
		case <-stdoutDone:
			return nil, fmt.Errorf("agy acp stdout closed before response")
		case <-callCtx.Done():
			return nil, callCtx.Err()
		}
	}

	stopCancelWatch := make(chan struct{})
	cancelWatchDone := make(chan struct{})
	go func() {
		defer close(cancelWatchDone)
		select {
		case <-mp.runCtx.Done():
			sessionMu.Lock()
			sid := sessionID
			sessionMu.Unlock()
			if sid != "" {
				_ = jw.WriteJSON(map[string]any{
					"jsonrpc": "2.0",
					"method":  "session/cancel",
					"params":  map[string]any{"sessionId": sid},
				})
			}
			jw.Close()
			mp.proc.Terminate()
		case <-stopCancelWatch:
		}
	}()

	mp.SetStdoutDone(stdoutDone)
	stdout := mp.proc.Stdout()
	go func() {
		defer close(stdoutDone)
		if stdout == nil {
			return
		}
		defer mp.CloseStdout()
		readStreamLines(stdout, maxStreamLineBytes, func(line string, _ bool) {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || !strings.HasPrefix(trimmed, "{") {
				return
			}
			var raw map[string]json.RawMessage
			if err := json.Unmarshal([]byte(trimmed), &raw); err != nil {
				return
			}
			rawID, hasID := raw["id"]
			rawMethod, hasMethod := raw["method"]
			if hasMethod && hasID && len(rawID) > 0 && string(rawID) != "null" {
				var method string
				_ = json.Unmarshal(rawMethod, &method)
				var params map[string]any
				if p, ok := raw["params"]; ok {
					_ = json.Unmarshal(p, &params)
				}
				reqWG.Add(1)
				go func(rpcID json.RawMessage, m string, p map[string]any) {
					defer reqWG.Done()
					handleAgyACPServerRequest(mp.runCtx, req, jw, rpcID, m, p)
				}(append(json.RawMessage(nil), rawID...), method, params)
				return
			}
			if hasMethod {
				var method string
				_ = json.Unmarshal(rawMethod, &method)
				if method == "session/update" {
					var params map[string]any
					if p, ok := raw["params"]; ok {
						_ = json.Unmarshal(p, &params)
					}
					if evs, inTok, outTok := parseAgyACPUpdate(params, seenTools); len(evs) > 0 || inTok > 0 || outTok > 0 {
						if inTok > 0 || outTok > 0 {
							sessionMu.Lock()
							if inTok > 0 {
								inTokens = inTok
							}
							if outTok > 0 {
								outTokens = outTok
							}
							sessionMu.Unlock()
						}
						for _, ev := range evs {
							emittedAny.Store(true)
							emit(ev)
						}
					}
				}
				return
			}
			if hasID {
				var obj map[string]any
				if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
					return
				}
				idKey := formatJSONRawID(rawID)
				respMu.Lock()
				ch := respChans[idKey]
				respMu.Unlock()
				if ch != nil {
					select {
					case ch <- obj:
					default:
					}
				}
			}
		})
	}()

	cleanup := func(termNow bool) (int, error) {
		close(stopCancelWatch)
		<-cancelWatchDone
		mp.cancel()
		reqWG.Wait()
		code, wErr := mp.finishProcess(jw, termNow)
		<-stdoutDone
		return code, wErr
	}

	initCtx, initCancel := context.WithTimeout(mp.runCtx, interactiveRPCInitTimeout)
	initID, initCh, err := sendRPC("initialize", map[string]any{
		"protocolVersion": 1,
		"clientCapabilities": map[string]any{
			"fs":          map[string]any{"readTextFile": false, "writeTextFile": false},
			"terminal":    false,
			"elicitation": map[string]any{"form": map[string]any{}, "url": map[string]any{}},
		},
		"clientInfo": map[string]any{
			"name":    "deskpeer",
			"version": "1.0",
		},
	})
	if err != nil {
		initCancel()
		_, _ = cleanup(true)
		return StreamRunResult{}, errInteractiveFallback
	}
	initResp, err := waitRPC(initCtx, initID, initCh)
	initCancel()
	if err != nil || getMap(initResp, "error") != nil {
		wasCancelled := mp.runCtx.Err() != nil
		_, _ = cleanup(true)
		if wasCancelled {
			return StreamRunResult{Cancelled: true, DurationMs: time.Since(startedAt).Milliseconds()}, context.Canceled
		}
		return StreamRunResult{}, errInteractiveFallback
	}

	sessCtx, sessCancel := context.WithTimeout(mp.runCtx, interactiveRPCInitTimeout)
	var sessResp map[string]any
	if convID != "" {
		resID, resCh, sErr := sendRPC("session/resume", map[string]any{
			"sessionId":  convID,
			"cwd":        realCwd,
			"mcpServers": []any{},
		})
		if sErr == nil {
			sessResp, err = waitRPC(sessCtx, resID, resCh)
		} else {
			err = sErr
		}
	} else {
		newID, newCh, sErr := sendRPC("session/new", map[string]any{
			"cwd":        realCwd,
			"mcpServers": []any{},
		})
		if sErr == nil {
			sessResp, err = waitRPC(sessCtx, newID, newCh)
		} else {
			err = sErr
		}
	}
	sessCancel()
	if err != nil || getMap(sessResp, "error") != nil {
		wasCancelled := mp.runCtx.Err() != nil
		_, _ = cleanup(true)
		if wasCancelled {
			return StreamRunResult{Cancelled: true, DurationMs: time.Since(startedAt).Milliseconds()}, context.Canceled
		}
		return StreamRunResult{}, errInteractiveFallback
	}

	sessResult := getMap(sessResp, "result")
	resolvedSID := strings.TrimSpace(getString(sessResult, "sessionId"))
	if resolvedSID == "" {
		resolvedSID = convID
	}
	sessionMu.Lock()
	sessionID = resolvedSID
	sessionMu.Unlock()

	applyAgyACPSessionConfig(mp.runCtx, sendRPC, waitRPC, resolvedSID, sessResult, acpMode, modelStr, resolvedModel, resolvedEffort)

	activeModel := resolvedModel
	if activeModel == "" {
		activeModel = getString(getMap(sessResult, "models"), "currentModelId")
	}
	emittedAny.Store(true)
	emit(protocol.AgentStreamEvent{
		Kind:           protocol.AgentEventSessionInit,
		ConversationID: resolvedSID,
		Model:          activeModel,
	})

	supportsImages := acpSupportsImageBlocks(getMap(initResp, "result"))
	promptBlocks := buildACPPromptContentBlocks(realCwd, prompt, req.Attachments, supportsImages)
	if !sawModelDelta.Load() {
		emit(protocol.AgentStreamEvent{
			Kind:   protocol.AgentEventStatus,
			Status: WaitingForModelResponseStatus,
		})
	}
	promptID, promptCh, err := sendRPC("session/prompt", map[string]any{
		"sessionId": resolvedSID,
		"prompt":    promptBlocks,
	})
	if err != nil {
		_, _ = cleanup(true)
		return StreamRunResult{}, err
	}
	promptResp, promptErr := waitRPC(mp.runCtx, promptID, promptCh)
	promptDone.Store(true)

	cancelled := mp.runCtx.Err() != nil
	exitCode, waitErr := cleanup(cancelled)
	durMs := time.Since(startedAt).Milliseconds()

	if !cancelled && promptErr == nil && promptResp != nil {
		if rpcErr := getMap(promptResp, "error"); rpcErr != nil {
			_, errMsg := rpcErrorMessage(rpcErr)
			emit(protocol.AgentStreamEvent{Kind: protocol.AgentEventError, Error: errMsg})
			emit(protocol.AgentStreamEvent{
				Kind:           protocol.AgentEventTurnDone,
				ConversationID: resolvedSID,
				DurationMs:     durMs,
				ExitCode:       1,
				Error:          errMsg,
			})
			return StreamRunResult{
				ConversationID:          resolvedSID,
				ConfirmedConversationID: resolvedSID != "",
				ExitCode:                1,
				DurationMs:              durMs,
			}, nil
		}
		resMap := getMap(promptResp, "result")
		usage := getMap(resMap, "usage")
		sessionMu.Lock()
		inTok, outTok := inTokens, outTokens
		sessionMu.Unlock()
		if v := getInt(usage, "inputTokens"); v > 0 {
			inTok = v
		} else if v := getInt(usage, "input_tokens"); v > 0 {
			inTok = v
		}
		if v := getInt(usage, "outputTokens"); v > 0 {
			outTok = v
		} else if v := getInt(usage, "output_tokens"); v > 0 {
			outTok = v
		}
		emit(protocol.AgentStreamEvent{
			Kind:           protocol.AgentEventTurnDone,
			ConversationID: resolvedSID,
			Model:          activeModel,
			DurationMs:     durMs,
			InputTokens:    inTok,
			OutputTokens:   outTok,
			ExitCode:       0,
		})
		return StreamRunResult{
			ConversationID:          resolvedSID,
			ConfirmedConversationID: resolvedSID != "",
			ExitCode:                0,
			DurationMs:              durMs,
		}, nil
	}

	if cancelled {
		emit(protocol.AgentStreamEvent{
			Kind:           protocol.AgentEventTurnDone,
			ConversationID: resolvedSID,
			Status:         "cancelled",
			DurationMs:     durMs,
			ExitCode:       exitCode,
		})
		return StreamRunResult{
			ConversationID:          resolvedSID,
			ConfirmedConversationID: resolvedSID != "",
			ExitCode:                exitCode,
			Cancelled:               true,
			DurationMs:              durMs,
		}, nil
	}

	errMsg := formatStderrFailure(strings.TrimSpace(mp.stderrBuf.String()), exitCode, waitErr)
	if promptErr != nil && strings.TrimSpace(mp.stderrBuf.String()) == "" {
		errMsg = promptErr.Error()
	}
	if !emittedAny.Load() && !promptDone.Load() {
		return StreamRunResult{}, errInteractiveFallback
	}
	emit(protocol.AgentStreamEvent{Kind: protocol.AgentEventError, Error: errMsg, ExitCode: exitCode})
	emit(protocol.AgentStreamEvent{
		Kind:           protocol.AgentEventTurnDone,
		ConversationID: resolvedSID,
		DurationMs:     durMs,
		ExitCode:       exitCode,
		Error:          errMsg,
	})
	return StreamRunResult{
		ConversationID:          resolvedSID,
		ConfirmedConversationID: resolvedSID != "",
		ExitCode:                exitCode,
		DurationMs:              durMs,
	}, nil
}

func applyAgyACPSessionConfig(
	ctx context.Context,
	sendRPC func(string, any) (string, <-chan map[string]any, error),
	waitRPC func(context.Context, string, <-chan map[string]any) (map[string]any, error),
	sid string,
	sessResult map[string]any,
	modeStr, rawModel, resolvedModel, resolvedEffort string,
) {
	if sid == "" {
		return
	}
	callOpt := func(method string, params any) {
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		idKey, ch, err := sendRPC(method, params)
		if err != nil {
			return
		}
		_, _ = waitRPC(cctx, idKey, ch)
	}

	if modeStr != "" {
		callOpt("session/set_config_option", map[string]any{
			"sessionId": sid,
			"configId":  "mode",
			"value":     modeStr,
		})
	}

	modelSet := false
	baseModel, _ := splitAgyModelEffort(rawModel)
	if baseModel == "" {
		baseModel, _ = splitAgyModelEffort(resolvedModel)
	}
	cfgOpts := getSlice(sessResult, "configOptions")
	if baseModel != "" && agyACPConfigHasOption(cfgOpts, "model", baseModel) {
		callOpt("session/set_config_option", map[string]any{
			"sessionId": sid,
			"configId":  "model",
			"value":     baseModel,
		})
		modelSet = true
	}
	if resolvedEffort != "" && agyACPConfigHasOption(cfgOpts, "thought_level", resolvedEffort) {
		callOpt("session/set_config_option", map[string]any{
			"sessionId": sid,
			"configId":  "thought_level",
			"value":     resolvedEffort,
		})
	}
	if !modelSet && resolvedModel != "" {
		callOpt("session/set_model", map[string]any{
			"sessionId": sid,
			"modelId":   resolvedModel,
		})
	}
}

func splitAgyModelEffort(model string) (string, string) {
	trimmed := strings.TrimSpace(model)
	if trimmed == "" {
		return "", ""
	}
	for _, suf := range []string{"-xhigh", "-high", "-medium", "-low", "-max", "-none"} {
		if strings.HasSuffix(strings.ToLower(trimmed), suf) {
			return trimmed[:len(trimmed)-len(suf)], strings.TrimPrefix(suf, "-")
		}
	}
	return trimmed, ""
}

func agyACPConfigHasOption(cfgOpts []any, configID, value string) bool {
	for _, raw := range cfgOpts {
		opt, ok := raw.(map[string]any)
		if !ok || !strings.EqualFold(getString(opt, "id"), configID) {
			continue
		}
		for _, rawChoice := range getSlice(opt, "options") {
			c, ok := rawChoice.(map[string]any)
			if ok && strings.EqualFold(getString(c, "value"), value) {
				return true
			}
		}
	}
	return false
}

func parseAgyACPUpdate(params map[string]any, seenTools map[string]bool) ([]protocol.AgentStreamEvent, int, int) {
	upd := getMap(params, "update")
	if upd == nil {
		return nil, 0, 0
	}
	kind := strings.ToLower(getString(upd, "sessionUpdate"))
	switch kind {
	case "agent_thought_chunk":
		txt := getString(getMap(upd, "content"), "text")
		if txt == "" {
			txt = extractContentText(upd["content"])
		}
		if txt == "" {
			return nil, 0, 0
		}
		return []protocol.AgentStreamEvent{{Kind: protocol.AgentEventThinkingDelta, Text: txt}}, 0, 0

	case "agent_message_chunk":
		txt := getString(getMap(upd, "content"), "text")
		if txt == "" {
			txt = extractContentText(upd["content"])
		}
		if txt == "" {
			return nil, 0, 0
		}
		return []protocol.AgentStreamEvent{{Kind: protocol.AgentEventTextDelta, Text: txt}}, 0, 0

	case "tool_call":
		id := getString(upd, "toolCallId", "id")
		name := getString(upd, "name")
		if name == "" {
			name = getString(upd, "kind")
		}
		summary := agyACPToolSummary(upd)
		if id != "" {
			seenTools[id] = true
		}
		return []protocol.AgentStreamEvent{{
			Kind:        protocol.AgentEventToolStart,
			ToolID:      id,
			ToolName:    name,
			ToolSummary: summary,
		}}, 0, 0

	case "tool_call_update":
		id := getString(upd, "toolCallId", "id")
		name := getString(upd, "name")
		if name == "" {
			name = getString(upd, "kind")
		}
		summary := agyACPToolSummary(upd)
		status := strings.ToLower(getString(upd, "status"))
		output := extractAgyACPToolOutput(upd)
		isTerminal := status == "completed" || status == "failed" || status == "error" || status == "cancelled" || status == "canceled"
		if isTerminal {
			success := status == "completed" && !hasErrorField(upd)
			var evs []protocol.AgentStreamEvent
			if id == "" || !seenTools[id] {
				if id != "" {
					seenTools[id] = true
				}
				evs = append(evs, protocol.AgentStreamEvent{
					Kind:        protocol.AgentEventToolStart,
					ToolID:      id,
					ToolName:    name,
					ToolSummary: summary,
				})
			}
			evs = append(evs, protocol.AgentStreamEvent{
				Kind:        protocol.AgentEventToolEnd,
				ToolID:      id,
				ToolName:    name,
				ToolSummary: summary,
				ToolOutput:  output,
				ToolSuccess: boolPtr(success),
			})
			return evs, 0, 0
		}
		if output != "" || summary != "" {
			return []protocol.AgentStreamEvent{{
				Kind:        protocol.AgentEventToolUpdate,
				ToolID:      id,
				ToolName:    name,
				ToolSummary: summary,
				ToolOutput:  output,
			}}, 0, 0
		}
		return nil, 0, 0

	case "usage_update":
		meta := getMap(getMap(upd, "_meta"), "antigravity")
		turnUsage := getMap(meta, "turnUsage")
		if turnUsage != nil {
			return nil, getInt(turnUsage, "inputTokens"), getInt(turnUsage, "outputTokens")
		}
		return nil, 0, 0
	}
	return nil, 0, 0
}

func agyACPToolSummary(upd map[string]any) string {
	if args := getMap(upd, "args"); args != nil {
		if cmd := strings.TrimSpace(getString(args, "CommandLine", "command", "Path", "TargetFile", "path")); cmd != "" {
			return truncateInteractiveText(cmd, 512)
		}
	}
	if raw := getMap(upd, "rawInput"); raw != nil {
		if cmd := strings.TrimSpace(getString(raw, "CommandLine", "command", "Path", "TargetFile", "path")); cmd != "" {
			return truncateInteractiveText(cmd, 512)
		}
	}
	if title := strings.TrimSpace(getString(upd, "title")); title != "" {
		return truncateInteractiveText(title, 512)
	}
	return truncateInteractiveText(summarizeAny(firstNonNil(upd["args"], upd["rawInput"])), 512)
}

func extractAgyACPToolOutput(upd map[string]any) string {
	if rawOut := upd["rawOutput"]; rawOut != nil {
		if m, ok := rawOut.(map[string]any); ok {
			if out := getString(m, "output", "text", "stdout", "result", "error"); out != "" {
				return out
			}
		}
		if txt := strings.TrimSpace(extractContentText(rawOut)); txt != "" && txt != "{}" {
			return txt
		}
	}
	if content := upd["content"]; content != nil {
		if txt := strings.TrimSpace(extractContentText(content)); txt != "" {
			return txt
		}
	}
	return ""
}

func handleAgyACPServerRequest(
	ctx context.Context,
	req StreamRunRequest,
	jw *jsonLineWriter,
	rpcID json.RawMessage,
	method string,
	params map[string]any,
) {
	switch method {
	case "session/request_permission":
		handleAgyACPPermissionRequest(ctx, req, jw, rpcID, params)
	case "elicitation/create":
		handleAgyACPElicitationRequest(ctx, req, jw, rpcID, params)
	default:
		jw.mustReplyJSONRPCError(rpcID, -32601, "method not supported by DeskPeer client: "+method)
	}
}

func handleAgyACPPermissionRequest(
	ctx context.Context,
	req StreamRunRequest,
	jw *jsonLineWriter,
	rpcID json.RawMessage,
	params map[string]any,
) {
	tc := getMap(params, "toolCall")
	toolName := getString(tc, "name")
	if toolName == "" {
		toolName = getString(tc, "kind")
	}
	detail := agyACPToolSummary(tc)
	title := strings.TrimSpace(getString(tc, "title"))
	if title == "" {
		title = toolName
	}
	if title == "" {
		title = "Permission request"
	}

	rawOpts := getSlice(params, "options")
	options := make([]protocol.AgentApprovalOption, 0, len(rawOpts))
	for _, item := range rawOpts {
		om, ok := item.(map[string]any)
		if !ok {
			continue
		}
		optID := strings.TrimSpace(getString(om, "optionId", "id"))
		label := strings.TrimSpace(getString(om, "name", "label"))
		if optID == "" {
			continue
		}
		if label == "" {
			label = optID
		}
		options = append(options, protocol.AgentApprovalOption{
			ID:          optID,
			Label:       truncateInteractiveText(label, 240),
			Description: truncateInteractiveText(strings.TrimSpace(getString(om, "description")), 320),
			Decision:    mapACPPermissionKind(getString(om, "kind"), optID),
		})
	}

	if req.OnApproval == nil {
		jw.mustReplyJSONRPC(rpcID, map[string]any{"outcome": map[string]any{"outcome": "cancelled"}})
		return
	}

	aprReq := protocol.AgentApprovalRequest{
		ID:       protocol.NewID(),
		Action:   "cli_permission",
		ToolName: toolName,
		Title:    truncateInteractiveText(title, 240),
		Detail:   truncateInteractiveText(detail, 2048),
		Risk:     classifyCommandRisk(detail),
		Reason:   truncateInteractiveText(getString(params, "reason"), 320),
		Options:  options,
	}
	dec, chosenOptID, err := req.OnApproval(ctx, aprReq)
	if err != nil && ctx.Err() != nil {
		jw.mustReplyJSONRPC(rpcID, map[string]any{"outcome": map[string]any{"outcome": "cancelled"}})
		return
	}
	if match, ok := findApprovalOptionMatch(options, dec, chosenOptID); ok {
		jw.mustReplyJSONRPC(rpcID, map[string]any{
			"outcome": map[string]any{
				"outcome":  "selected",
				"optionId": match.ID,
			},
		})
		return
	}
	jw.mustReplyJSONRPC(rpcID, map[string]any{"outcome": map[string]any{"outcome": "cancelled"}})
}

func mapACPPermissionKind(kind, optID string) string {
	k := strings.ToLower(strings.TrimSpace(kind))
	id := strings.ToLower(strings.TrimSpace(optID))
	switch {
	case strings.Contains(k, "reject") || strings.Contains(k, "deny") || id == "deny" || id == "reject" || id == "cancel":
		return protocol.AgentApprovalDeny
	case strings.Contains(k, "conversation") || strings.Contains(k, "session") || strings.Contains(id, "conversation") || strings.Contains(id, "session"):
		return protocol.AgentApprovalAllowSession
	case strings.Contains(k, "always") || strings.Contains(id, "always"):
		return protocol.AgentApprovalAllowAlways
	default:
		return protocol.AgentApprovalAllowOnce
	}
}

func handleAgyACPElicitationRequest(
	ctx context.Context,
	req StreamRunRequest,
	jw *jsonLineWriter,
	rpcID json.RawMessage,
	params map[string]any,
) {
	if req.OnQuestion == nil {
		jw.mustReplyJSONRPC(rpcID, map[string]any{"action": "decline"})
		return
	}
	schema := getMap(params, "requestedSchema")
	qItems, fieldMeta := parseACPElicitationQuestions(schema)
	if len(qItems) == 0 {
		jw.mustReplyJSONRPC(rpcID, map[string]any{"action": "decline"})
		return
	}

	qReq := protocol.AgentQuestionRequest{
		ID:        protocol.NewID(),
		Title:     "Agent Question",
		Message:   truncateInteractiveText(strings.TrimSpace(getString(params, "message")), 512),
		Questions: qItems,
	}
	answers, cancelled, err := req.OnQuestion(ctx, qReq)
	if err != nil || cancelled {
		action := "decline"
		if ctx.Err() != nil {
			action = "cancel"
		}
		jw.mustReplyJSONRPC(rpcID, map[string]any{"action": action})
		return
	}

	content := buildACPElicitationContent(qItems, fieldMeta, answers)
	jw.mustReplyJSONRPC(rpcID, map[string]any{
		"action":  "accept",
		"content": content,
	})
}

type acpElicitationFieldMeta struct {
	propKey   string
	otherKey  string
	isArray   bool
	labelToID map[string]string
}

func parseACPElicitationQuestions(schema map[string]any) ([]protocol.AgentQuestionItem, map[string]acpElicitationFieldMeta) {
	props := getMap(schema, "properties")
	if len(props) == 0 {
		return nil, nil
	}
	otherKeys := make(map[string]bool)
	for k := range props {
		if strings.HasSuffix(k, "_other") {
			base := strings.TrimSuffix(k, "_other")
			if _, hasBase := props[base]; hasBase {
				otherKeys[k] = true
			}
		}
	}

	keys := make([]string, 0, len(props))
	for k := range props {
		if otherKeys[k] {
			continue
		}
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		ni, oki := parseQIndex(keys[i])
		nj, okj := parseQIndex(keys[j])
		if oki && okj && ni != nj {
			return ni < nj
		}
		return keys[i] < keys[j]
	})

	items := make([]protocol.AgentQuestionItem, 0, len(keys))
	metaMap := make(map[string]acpElicitationFieldMeta, len(keys))
	for _, k := range keys {
		if len(items) >= protocol.AgentMaxQuestionsPerRequest {
			break
		}
		pm, ok := props[k].(map[string]any)
		if !ok {
			continue
		}
		qText := strings.TrimSpace(getString(pm, "title", "description"))
		if qText == "" {
			qText = k
		}
		pType := strings.ToLower(strings.TrimSpace(getString(pm, "type")))
		isArray := pType == "array"

		var rawChoices []any
		if isArray {
			itemsObj := getMap(pm, "items")
			rawChoices = getSlice(itemsObj, "anyOf")
			if len(rawChoices) == 0 {
				rawChoices = getSlice(itemsObj, "oneOf")
			}
			if len(rawChoices) == 0 {
				rawChoices = getSlice(itemsObj, "enum")
			}
		} else {
			rawChoices = getSlice(pm, "oneOf")
			if len(rawChoices) == 0 {
				rawChoices = getSlice(pm, "anyOf")
			}
			if len(rawChoices) == 0 {
				rawChoices = getSlice(pm, "enum")
			}
		}

		choices := make([]protocol.AgentQuestionChoice, 0, len(rawChoices))
		labelToID := make(map[string]string, len(rawChoices))
		for _, rc := range rawChoices {
			if len(choices) >= protocol.AgentMaxChoicesPerQuestion {
				break
			}
			switch v := rc.(type) {
			case map[string]any:
				cid := strings.TrimSpace(getString(v, "const", "value"))
				rawLabel := strings.TrimSpace(getString(v, "title", "label"))
				if cid == "" {
					cid = rawLabel
				}
				if rawLabel == "" {
					rawLabel = cid
				}
				if cid == "" {
					continue
				}
				cleanLabel, rec := extractRecommendedChoice(rawLabel)
				choices = append(choices, protocol.AgentQuestionChoice{
					ID:          cid,
					Label:       truncateInteractiveText(cleanLabel, 240),
					Description: truncateInteractiveText(strings.TrimSpace(getString(v, "description")), 320),
					Recommended: rec,
				})
				labelToID[cleanLabel] = cid
				labelToID[rawLabel] = cid
			case string:
				cleanLabel, rec := extractRecommendedChoice(v)
				if cleanLabel == "" {
					continue
				}
				choices = append(choices, protocol.AgentQuestionChoice{
					ID:          v,
					Label:       truncateInteractiveText(cleanLabel, 240),
					Recommended: rec,
				})
				labelToID[cleanLabel] = v
			}
		}

		otherKey := ""
		if otherKeys[k+"_other"] {
			otherKey = k + "_other"
		}
		items = append(items, protocol.AgentQuestionItem{
			ID:          k,
			Question:    truncateInteractiveText(qText, 512),
			MultiSelect: isArray,
			AllowOther:  otherKey != "" || len(choices) == 0,
			Options:     choices,
		})
		metaMap[k] = acpElicitationFieldMeta{
			propKey:   k,
			otherKey:  otherKey,
			isArray:   isArray,
			labelToID: labelToID,
		}
	}
	return items, metaMap
}

func parseQIndex(key string) (int, bool) {
	if !strings.HasPrefix(key, "q") || len(key) < 2 {
		return 0, false
	}
	n, err := strconv.Atoi(key[1:])
	return n, err == nil
}

func buildACPElicitationContent(
	questions []protocol.AgentQuestionItem,
	metaMap map[string]acpElicitationFieldMeta,
	answers []protocol.AgentQuestionAnswerItem,
) map[string]any {
	byID := buildInteractiveAnswerLookup(answers)
	content := make(map[string]any, len(questions)*2)
	for _, q := range questions {
		ans, ok := byID[q.ID]
		if !ok {
			continue
		}
		meta := metaMap[q.ID]
		resolvedSel := make([]string, 0, len(ans.Selected))
		for _, sel := range ans.Selected {
			s := strings.TrimSpace(sel)
			if s == "" {
				continue
			}
			if mapped, ok := meta.labelToID[s]; ok {
				s = mapped
			}
			resolvedSel = append(resolvedSel, s)
		}
		other := strings.TrimSpace(ans.OtherText)
		if meta.isArray {
			if len(resolvedSel) > 0 {
				content[meta.propKey] = resolvedSel
			}
			if other != "" && meta.otherKey != "" {
				content[meta.otherKey] = other
			}
		} else {
			if len(resolvedSel) > 0 {
				content[meta.propKey] = resolvedSel[0]
			} else if other != "" && meta.otherKey == "" {
				content[meta.propKey] = other
			}
			if other != "" && meta.otherKey != "" {
				content[meta.otherKey] = other
			}
		}
	}
	return content
}
