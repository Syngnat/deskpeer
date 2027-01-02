package agentcli

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

// resolveGenericACPArgs returns the CLI argv prefix to launch an ACP JSON-RPC
// 2.0 stdio server for built-in ACP-capable agents and CustomModeACP entries.
func resolveGenericACPArgs(agent DetectedAgent) ([]string, bool) {
	kind := strings.ToLower(strings.TrimSpace(agent.Kind))
	switch kind {
	case KindCustom:
		if !strings.EqualFold(strings.TrimSpace(agent.CustomMode), CustomModeACP) {
			return nil, false
		}
		if len(agent.ACPArgs) > 0 {
			return append([]string(nil), agent.ACPArgs...), true
		}
		return []string{"acp"}, true
	case KindGemini:
		if agent.Capabilities.GeminiACP {
			return []string{"--acp"}, true
		}
		if agent.Capabilities.GeminiExperimentalACP {
			return []string{"--experimental-acp"}, true
		}
		return nil, false
	case KindCopilot, KindQwen:
		if agent.Capabilities.Probed && !agent.Capabilities.GenericACP {
			return nil, false
		}
		if agent.Capabilities.Probed && !agent.Capabilities.GenericACPFlag {
			return []string{"acp"}, true
		}
		return []string{"--acp"}, true
	case KindOpenCode, KindKimi, KindGoose, KindKiro, KindCursor:
		if agent.Capabilities.Probed && !agent.Capabilities.GenericACP {
			return nil, false
		}
		if agent.Capabilities.GenericACPFlag {
			return []string{"--acp"}, true
		}
		return []string{"acp"}, true
	default:
		return nil, false
	}
}

// runGenericACPStream runs any Agent Client Protocol (ACP) JSON-RPC 2.0 stdio
// agent (Gemini CLI, OpenCode, Copilot, Kimi, Qwen, Goose, Kiro, Cursor, or
// CustomModeACP) with full bidirectional permission/question gates and
// automatic fallback to BuildStreamCmd on pre-output handshake failure.
func (r *Runner) runGenericACPStream(ctx context.Context, req StreamRunRequest, realCwd string) (StreamRunResult, error) {
	bin, err := validateBinaryPath(req.Agent)
	if err != nil {
		return StreamRunResult{}, err
	}
	acpArgs, ok := resolveGenericACPArgs(req.Agent)
	if !ok {
		return StreamRunResult{}, errInteractiveFallback
	}
	prompt, err := validatePromptWithAttachments(req.Prompt, req.Attachments, req.Agent.Kind)
	if err != nil {
		return StreamRunResult{}, err
	}
	convID, err := validateSafeToken("conversation_id", req.ConversationID, 256)
	if err != nil {
		return StreamRunResult{}, err
	}
	modelStr := strings.TrimSpace(req.Model)
	if modelStr == "" {
		modelStr = strings.TrimSpace(req.Agent.DefaultModel)
	}
	if modelStr != "" {
		if _, err := validateSafeToken("model", modelStr, 128); err != nil {
			return StreamRunResult{}, err
		}
	}
	extra, err := validateExtraArgs(req.Agent.ExtraArgs)
	if err != nil {
		return StreamRunResult{}, err
	}

	args := append([]string(nil), acpArgs...)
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
				return nil, fmt.Errorf("%s acp closed before response", req.Agent.Kind)
			}
			return resp, nil
		case <-stdoutDone:
			return nil, fmt.Errorf("%s acp stdout closed before response", req.Agent.Kind)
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
		if req.Agent.Kind == KindCustom && strings.EqualFold(req.Agent.CustomMode, CustomModeACP) {
			return StreamRunResult{}, fmt.Errorf("custom ACP agent failed initialize handshake: %v", err)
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
		// Standard ACP v1 agents implement session/load rather than session/resume.
		// If session/resume fails with -32601 (method not found / unsupported), try
		// session/load; if both fail, return errInteractiveFallback rather than
		// silently wiping conversation history via session/new.
		if err == nil && getMap(sessResp, "error") != nil {
			errCode, errMsg := rpcErrorMessage(getMap(sessResp, "error"))
			lowerMsg := strings.ToLower(errMsg)
			if errCode == -32601 ||
				strings.Contains(lowerMsg, "method not found") ||
				strings.Contains(lowerMsg, "unknown method") ||
				strings.Contains(lowerMsg, "not supported") {
				loadID, loadCh, lErr := sendRPC("session/load", map[string]any{
					"sessionId":  convID,
					"cwd":        realCwd,
					"mcpServers": []any{},
				})
				if lErr == nil {
					sessResp, err = waitRPC(sessCtx, loadID, loadCh)
				} else {
					err = lErr
				}
			}
		}
		if err != nil || getMap(sessResp, "error") != nil {
			sessCancel()
			wasCancelled := mp.runCtx.Err() != nil
			_, _ = cleanup(true)
			if wasCancelled {
				return StreamRunResult{Cancelled: true, DurationMs: time.Since(startedAt).Milliseconds()}, context.Canceled
			}
			return StreamRunResult{}, errInteractiveFallback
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
		if req.Agent.Kind == KindCustom && strings.EqualFold(req.Agent.CustomMode, CustomModeACP) {
			return StreamRunResult{}, fmt.Errorf("custom ACP agent failed session/new: %v", err)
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

	if modelStr != "" && resolvedSID != "" {
		mCtx, mCancel := context.WithTimeout(mp.runCtx, 5*time.Second)
		if mID, mCh, mErr := sendRPC("session/set_model", map[string]any{
			"sessionId": resolvedSID,
			"modelId":   modelStr,
		}); mErr == nil {
			_, _ = waitRPC(mCtx, mID, mCh)
		}
		mCancel()
	}

	activeModel := modelStr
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
