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

const (
	codexAutoForkStatusNotice = "Original Codex thread is busy in another app; forked with full history to continue."
	codexUnsubscribeGrace     = 200 * time.Millisecond
)

var defaultCodexThreadResumeRetryDelays = []time.Duration{
	200 * time.Millisecond,
	400 * time.Millisecond,
	600 * time.Millisecond,
}

func isCodexThreadWriterConflict(msg string) bool {
	lower := strings.ToLower(strings.TrimSpace(msg))
	if lower == "" {
		return false
	}
	return strings.Contains(lower, "already has an active writer") ||
		strings.Contains(lower, "thread-store conflict") ||
		strings.Contains(lower, "is closing; retry thread/resume")
}

func formatCodexWriterConflictError(convID, detail string) string {
	idPart := ""
	if trimmed := strings.TrimSpace(convID); trimmed != "" {
		idPart = " (" + trimmed + ")"
	}
	msg := fmt.Sprintf("Codex thread%s is currently locked by another active Codex process (for example Codex Desktop in the system tray, an IDE extension, or another CLI terminal). Close the other Codex instance and retry, or start a new chat.", idPart)
	if cleaned := strings.TrimSpace(detail); cleaned != "" {
		msg += " [" + cleaned + "]"
	}
	return msg
}

func sleepWithContext(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx == nil || ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	if ctx == nil {
		<-timer.C
		return true
	}
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

func (r *Runner) runCodexAppServerStream(ctx context.Context, req StreamRunRequest, realCwd string) (StreamRunResult, error) {
	bin, err := validateBinaryPath(req.Agent)
	if err != nil {
		return StreamRunResult{}, err
	}
	prompt, err := validatePromptWithAttachments(req.Prompt, req.Attachments, KindCodex)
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
	mode, err := validateCodexMode(modeStr)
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
	effort, err := ValidateReasoningEffort(KindCodex, req.ReasoningEffort)
	if err != nil {
		return StreamRunResult{}, err
	}
	extra, err := validateExtraArgs(req.Agent.ExtraArgs)
	if err != nil {
		return StreamRunResult{}, err
	}

	// Omit --stdio because `codex app-server` defaults --listen to stdio:// across
	// all releases, whereas codex-cli <= 0.130 rejects --stdio with exit code 2
	// and would silently downgrade to non-streaming `codex exec --json` (L-242).
	args := append([]string{"app-server"}, extra...)
	mp, err := r.startManagedInteractiveProcess(ctx, req, bin, args, realCwd)
	if err != nil {
		return StreamRunResult{}, err
	}
	defer mp.releaseRunner()

	startedAt := time.Now()
	emit := makeEventEmitter(req.OnEvent)
	jw := newJSONLineWriter(mp.proc.Stdin())

	var (
		nextRPCID     atomic.Int64
		respMu        sync.Mutex
		respChans     = make(map[string]chan map[string]any)
		reqWG         sync.WaitGroup
		emittedAny    atomic.Bool
		stateMu       sync.Mutex
		threadID    string
		turnID      string
		inTokens    int
		outTokens   int
		streamState = newCodexAppServerStreamState()
		turnDoneCh  = make(chan codexTurnCompletion, 1)
		stdoutDone  = make(chan struct{})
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
				return nil, fmt.Errorf("codex app-server closed before response")
			}
			return resp, nil
		case <-stdoutDone:
			return nil, fmt.Errorf("codex app-server stdout closed before response")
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
			stateMu.Lock()
			tid, tuid := threadID, turnID
			stateMu.Unlock()
			if tid != "" && tuid != "" {
				_ = jw.WriteJSON(map[string]any{
					"jsonrpc": "2.0",
					"id":      nextRPCID.Add(1),
					"method":  "turn/interrupt",
					"params":  map[string]any{"threadId": tid, "turnId": tuid},
				})
			}
			jw.Close()
			mp.proc.Terminate()
		case <-stopCancelWatch:
		}
	}()

	stdout := mp.proc.Stdout()
	go func() {
		defer close(stdoutDone)
		if stdout == nil {
			return
		}
		defer stdout.Close()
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
					handleCodexServerRequest(mp.runCtx, req, jw, rpcID, m, p)
				}(append(json.RawMessage(nil), rawID...), method, params)
				return
			}
			if hasMethod {
				var method string
				_ = json.Unmarshal(rawMethod, &method)
				var params map[string]any
				if p, ok := raw["params"]; ok {
					_ = json.Unmarshal(p, &params)
				}
				evs, inTok, outTok, done := streamState.parseNotification(method, params)
				if inTok > 0 || outTok > 0 {
					stateMu.Lock()
					if inTok > 0 {
						inTokens = inTok
					}
					if outTok > 0 {
						outTokens = outTok
					}
					stateMu.Unlock()
				}
				for _, ev := range evs {
					emittedAny.Store(true)
					emit(ev)
				}
				if done != nil {
					select {
					case turnDoneCh <- *done:
					default:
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
	_ = jw.WriteJSON(map[string]any{"jsonrpc": "2.0", "method": "initialized"})

	sandboxMode, approvalPolicy := mapCodexAppServerMode(mode)
	threadParams := map[string]any{
		"cwd":            realCwd,
		"approvalPolicy": approvalPolicy,
		"sandbox":        sandboxMode,
	}
	if model != "" {
		threadParams["model"] = model
	}

	callThreadRPC := func(method string, params map[string]any) (map[string]any, error) {
		callCtx, callCancel := context.WithTimeout(mp.runCtx, interactiveRPCInitTimeout)
		defer callCancel()
		reqID, ch, sendErr := sendRPC(method, params)
		if sendErr != nil {
			return nil, sendErr
		}
		return waitRPC(callCtx, reqID, ch)
	}

	var (
		tResp            map[string]any
		forkedFromLocked bool
	)
	if convID != "" {
		threadParams["threadId"] = convID
		tResp, err = callThreadRPC("thread/resume", threadParams)
		if err == nil && getMap(tResp, "error") != nil {
			_, rpcMsg := rpcErrorMessage(getMap(tResp, "error"))
			if isCodexThreadWriterConflict(rpcMsg) {
				for _, delay := range r.effectiveCodexRetryDelays() {
					if !sleepWithContext(mp.runCtx, delay) {
						err = mp.runCtx.Err()
						break
					}
					tResp, err = callThreadRPC("thread/resume", threadParams)
					if err != nil || getMap(tResp, "error") == nil {
						break
					}
					_, rpcMsg = rpcErrorMessage(getMap(tResp, "error"))
					if !isCodexThreadWriterConflict(rpcMsg) {
						break
					}
				}
			}
			// If the thread is still locked by an external live writer (e.g.
			// Codex Desktop in Windows system tray), fork it on the same
			// app-server session so the user keeps full history seamlessly.
			if err == nil && getMap(tResp, "error") != nil {
				_, rpcMsg = rpcErrorMessage(getMap(tResp, "error"))
				if isCodexThreadWriterConflict(rpcMsg) {
					forkParams := map[string]any{
						"threadId":       convID,
						"cwd":            realCwd,
						"approvalPolicy": approvalPolicy,
						"sandbox":        sandboxMode,
					}
					if model != "" {
						forkParams["model"] = model
					}
					forkResp, forkErr := callThreadRPC("thread/fork", forkParams)
					if forkErr == nil && getMap(forkResp, "error") == nil {
						forkedTID := strings.TrimSpace(getString(getMap(getMap(forkResp, "result"), "thread"), "id"))
						if forkedTID != "" {
							tResp = forkResp
							err = nil
							forkedFromLocked = true
						}
					}
					if !forkedFromLocked {
						wasCancelled := mp.runCtx.Err() != nil
						_, _ = cleanup(true)
						if wasCancelled {
							return StreamRunResult{Cancelled: true, DurationMs: time.Since(startedAt).Milliseconds()}, context.Canceled
						}
						friendlyErr := formatCodexWriterConflictError(convID, rpcMsg)
						durMs := time.Since(startedAt).Milliseconds()
						emit(protocol.AgentStreamEvent{Kind: protocol.AgentEventError, Error: friendlyErr, ExitCode: 1})
						emit(protocol.AgentStreamEvent{Kind: protocol.AgentEventTurnDone, Error: friendlyErr, ExitCode: 1, DurationMs: durMs})
						return StreamRunResult{ExitCode: 1, DurationMs: durMs}, nil
					}
				}
			}
		}
	} else {
		tResp, err = callThreadRPC("thread/start", threadParams)
	}
	if err != nil || getMap(tResp, "error") != nil {
		wasCancelled := mp.runCtx.Err() != nil
		_, _ = cleanup(true)
		if wasCancelled {
			return StreamRunResult{Cancelled: true, DurationMs: time.Since(startedAt).Milliseconds()}, context.Canceled
		}
		return StreamRunResult{}, errInteractiveFallback
	}

	resolvedTID := strings.TrimSpace(getString(getMap(getMap(tResp, "result"), "thread"), "id"))
	if resolvedTID == "" {
		resolvedTID = convID
	}
	stateMu.Lock()
	threadID = resolvedTID
	stateMu.Unlock()

	initStatus := ""
	if forkedFromLocked {
		initStatus = codexAutoForkStatusNotice
		emit(protocol.AgentStreamEvent{
			Kind:   protocol.AgentEventStatus,
			Status: codexAutoForkStatusNotice,
		})
	}
	emittedAny.Store(true)
	emit(protocol.AgentStreamEvent{
		Kind:           protocol.AgentEventSessionInit,
		ConversationID: resolvedTID,
		Model:          model,
		Status:         initStatus,
	})

	inputItems := []map[string]any{
		{"type": "text", "text": prompt},
	}
	for _, imgPath := range ImageAttachmentPaths(req.Attachments) {
		inputItems = append(inputItems, map[string]any{
			"type": "localImage",
			"path": imgPath,
		})
	}
	turnParams := map[string]any{
		"threadId":       resolvedTID,
		"cwd":            realCwd,
		"approvalPolicy": approvalPolicy,
		"input":          inputItems,
	}
	if model != "" {
		turnParams["model"] = model
	}
	if effort != "" {
		turnParams["effort"] = effort
	}

	turnCtx, turnCancel := context.WithTimeout(mp.runCtx, interactiveRPCInitTimeout)
	var turnResp map[string]any
	turnRPCID, turnCh, err := sendRPC("turn/start", turnParams)
	if err == nil {
		turnResp, err = waitRPC(turnCtx, turnRPCID, turnCh)
	}
	turnCancel()
	if err != nil || getMap(turnResp, "error") != nil {
		errMsg := ""
		if err != nil {
			errMsg = err.Error()
		} else {
			_, errMsg = rpcErrorMessage(getMap(turnResp, "error"))
		}
		wasCancelled := mp.runCtx.Err() != nil
		_, _ = cleanup(true)
		if wasCancelled {
			emit(protocol.AgentStreamEvent{
				Kind:           protocol.AgentEventTurnDone,
				ConversationID: resolvedTID,
				Status:         "cancelled",
				DurationMs:     time.Since(startedAt).Milliseconds(),
			})
			return StreamRunResult{ConversationID: resolvedTID, ConfirmedConversationID: resolvedTID != "", Cancelled: true, DurationMs: time.Since(startedAt).Milliseconds()}, nil
		}
		emit(protocol.AgentStreamEvent{Kind: protocol.AgentEventError, Error: errMsg})
		emit(protocol.AgentStreamEvent{Kind: protocol.AgentEventTurnDone, ConversationID: resolvedTID, Error: errMsg, ExitCode: 1, DurationMs: time.Since(startedAt).Milliseconds()})
		return StreamRunResult{ConversationID: resolvedTID, ConfirmedConversationID: resolvedTID != "", ExitCode: 1, DurationMs: time.Since(startedAt).Milliseconds()}, nil
	}

	if tid := strings.TrimSpace(getString(getMap(getMap(turnResp, "result"), "turn"), "id")); tid != "" {
		stateMu.Lock()
		turnID = tid
		stateMu.Unlock()
	}

	var completion *codexTurnCompletion
	select {
	case c := <-turnDoneCh:
		completion = &c
	case <-stdoutDone:
	case <-mp.runCtx.Done():
	}

	cancelled := mp.runCtx.Err() != nil
	if !cancelled && resolvedTID != "" {
		select {
		case <-stdoutDone:
		default:
			if unsubID, unsubCh, unsubErr := sendRPC("thread/unsubscribe", map[string]any{"threadId": resolvedTID}); unsubErr == nil {
				uCtx, uCancel := context.WithTimeout(mp.runCtx, codexUnsubscribeGrace)
				_, _ = waitRPC(uCtx, unsubID, unsubCh)
				uCancel()
			}
		}
	}
	exitCode, waitErr := cleanup(cancelled)
	durMs := time.Since(startedAt).Milliseconds()

	stateMu.Lock()
	inTok, outTok := inTokens, outTokens
	stateMu.Unlock()

	if completion != nil {
		if completion.errMsg != "" {
			emit(protocol.AgentStreamEvent{Kind: protocol.AgentEventError, Error: completion.errMsg})
		}
		status := ""
		code := 0
		if completion.cancelled || cancelled {
			status = "cancelled"
		} else if completion.errMsg != "" {
			code = 1
		} else if forkedFromLocked {
			status = codexAutoForkStatusNotice
		}
		emit(protocol.AgentStreamEvent{
			Kind:           protocol.AgentEventTurnDone,
			ConversationID: resolvedTID,
			Model:          model,
			Status:         status,
			DurationMs:     durMs,
			InputTokens:    inTok,
			OutputTokens:   outTok,
			ExitCode:       code,
			Error:          completion.errMsg,
		})
		return StreamRunResult{
			ConversationID:          resolvedTID,
			ConfirmedConversationID: resolvedTID != "",
			ExitCode:                code,
			Cancelled:               completion.cancelled || cancelled,
			DurationMs:              durMs,
		}, nil
	}

	if cancelled {
		emit(protocol.AgentStreamEvent{
			Kind:           protocol.AgentEventTurnDone,
			ConversationID: resolvedTID,
			Status:         "cancelled",
			DurationMs:     durMs,
			ExitCode:       exitCode,
		})
		return StreamRunResult{
			ConversationID:          resolvedTID,
			ConfirmedConversationID: resolvedTID != "",
			ExitCode:                exitCode,
			Cancelled:               true,
			DurationMs:              durMs,
		}, nil
	}

	errMsg := formatStderrFailure(strings.TrimSpace(mp.stderrBuf.String()), exitCode, waitErr)
	if nonRetryErr := streamState.lastNonRetryError(); nonRetryErr != "" && (strings.TrimSpace(mp.stderrBuf.String()) == "" || exitCode == 0) {
		errMsg = nonRetryErr
	}
	if !emittedAny.Load() && exitCode != 0 {
		return StreamRunResult{}, errInteractiveFallback
	}
	emit(protocol.AgentStreamEvent{Kind: protocol.AgentEventError, Error: errMsg, ExitCode: exitCode})
	emit(protocol.AgentStreamEvent{
		Kind:           protocol.AgentEventTurnDone,
		ConversationID: resolvedTID,
		DurationMs:     durMs,
		ExitCode:       exitCode,
		Error:          errMsg,
	})
	return StreamRunResult{
		ConversationID:          resolvedTID,
		ConfirmedConversationID: resolvedTID != "",
		ExitCode:                exitCode,
		DurationMs:              durMs,
	}, nil
}

type codexTurnCompletion struct {
	cancelled bool
	errMsg    string
}

func mapCodexAppServerMode(mode string) (sandbox, approvalPolicy string) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "read-only":
		return "read-only", "on-request"
	case ModeFullAccess, "danger-full-access":
		// Full access: unrestricted internet + full host filesystem without prompts.
		return "danger-full-access", "never"
	case ModeApproveForMe, "full-auto":
		// "Approve for me" ("帮我批准"): keep workspace-write sandbox + on-request
		// so DeskPeer's host OnApproval gate silently auto-approves low/medium
		// tool/escalation requests in <1ms without UI card spam while still
		// prompting the user on detected high-risk operations.
		return "workspace-write", "on-request"
	default:
		// "Ask for approval" ("请求批准") and legacy workspace-write.
		return "workspace-write", "on-request"
	}
}

type codexAppServerStreamState struct {
	mu                sync.Mutex
	streamedItems     map[string]bool
	seenTools         map[string]bool
	hasThinking       bool
	lastReasoningID   string
	hasTurnContent    bool
	lastNonRetryErr   string
}

func newCodexAppServerStreamState() *codexAppServerStreamState {
	return &codexAppServerStreamState{
		streamedItems: make(map[string]bool),
		seenTools:     make(map[string]bool),
	}
}

func (st *codexAppServerStreamState) lastNonRetryError() string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.lastNonRetryErr
}

func (st *codexAppServerStreamState) emitThinkingDelta(itemID, delta string) []protocol.AgentStreamEvent {
	if delta == "" {
		return nil
	}
	prefix := ""
	if st.hasThinking && itemID != "" && st.lastReasoningID != "" && itemID != st.lastReasoningID {
		prefix = "\n\n"
	}
	st.hasThinking = true
	st.hasTurnContent = true
	if itemID != "" {
		st.lastReasoningID = itemID
		st.streamedItems[itemID] = true
	}
	return []protocol.AgentStreamEvent{{Kind: protocol.AgentEventThinkingDelta, Text: prefix + delta}}
}

func parseCodexAppServerNotification(
	method string,
	params map[string]any,
	streamedItems map[string]bool,
	seenTools map[string]bool,
) ([]protocol.AgentStreamEvent, int, int, *codexTurnCompletion) {
	st := &codexAppServerStreamState{
		streamedItems: streamedItems,
		seenTools:     seenTools,
	}
	return st.parseNotification(method, params)
}

func (st *codexAppServerStreamState) parseNotification(
	method string,
	params map[string]any,
) ([]protocol.AgentStreamEvent, int, int, *codexTurnCompletion) {
	switch method {
	case "turn/started":
		return []protocol.AgentStreamEvent{{Kind: protocol.AgentEventStatus, Status: "Running…"}}, 0, 0, nil

	case "mcpServer/startupStatus/updated":
		if st.hasTurnContent {
			return nil, 0, 0, nil
		}
		if strings.EqualFold(getString(params, "status"), "starting") {
			name := strings.TrimSpace(getString(params, "name"))
			if name != "" {
				return []protocol.AgentStreamEvent{{Kind: protocol.AgentEventStatus, Status: "Starting MCP server: " + name}}, 0, 0, nil
			}
		}
		return nil, 0, 0, nil

	case "item/agentMessage/delta":
		delta := getString(params, "delta")
		if delta == "" {
			return nil, 0, 0, nil
		}
		st.hasTurnContent = true
		if id := getString(params, "itemId"); id != "" {
			st.streamedItems[id] = true
		}
		return []protocol.AgentStreamEvent{{Kind: protocol.AgentEventTextDelta, Text: delta}}, 0, 0, nil

	case "item/reasoning/summaryPartAdded":
		if st.hasThinking && getInt(params, "summaryIndex") > 0 {
			return []protocol.AgentStreamEvent{{Kind: protocol.AgentEventThinkingDelta, Text: "\n\n"}}, 0, 0, nil
		}
		return nil, 0, 0, nil

	case "item/reasoning/summaryTextDelta", "item/reasoning/textDelta":
		return st.emitThinkingDelta(getString(params, "itemId"), getString(params, "delta")), 0, 0, nil

	case "item/plan/delta":
		return st.emitThinkingDelta(getString(params, "itemId"), getString(params, "delta")), 0, 0, nil

	case "item/commandExecution/outputDelta", "item/fileChange/outputDelta":
		delta := getString(params, "delta")
		id := getString(params, "itemId")
		if delta == "" {
			return nil, 0, 0, nil
		}
		st.hasTurnContent = true
		if id != "" {
			st.streamedItems[id+":out"] = true
		}
		return []protocol.AgentStreamEvent{{
			Kind:       protocol.AgentEventToolUpdate,
			ToolID:     id,
			ToolOutput: delta,
		}}, 0, 0, nil

	case "item/commandExecution/terminalInteraction":
		id := getString(params, "itemId")
		stdin := strings.TrimSpace(getString(params, "stdin"))
		if stdin == "" {
			return nil, 0, 0, nil
		}
		st.hasTurnContent = true
		if id != "" {
			st.streamedItems[id+":out"] = true
		}
		return []protocol.AgentStreamEvent{{
			Kind:       protocol.AgentEventToolUpdate,
			ToolID:     id,
			ToolOutput: "\n> " + stdin + "\n",
		}}, 0, 0, nil

	case "item/fileChange/patchUpdated":
		id := getString(params, "itemId")
		summary := formatCodexFileChangeSummary(params["changes"])
		if summary == "" {
			return nil, 0, 0, nil
		}
		st.hasTurnContent = true
		return []protocol.AgentStreamEvent{{
			Kind:        protocol.AgentEventToolUpdate,
			ToolID:      id,
			ToolName:    "fileChange",
			ToolSummary: summary,
		}}, 0, 0, nil

	case "item/mcpToolCall/progress":
		id := getString(params, "itemId")
		msg := strings.TrimSpace(getString(params, "message"))
		if msg == "" {
			return nil, 0, 0, nil
		}
		st.hasTurnContent = true
		if id != "" {
			st.streamedItems[id+":out"] = true
		}
		return []protocol.AgentStreamEvent{
			{Kind: protocol.AgentEventToolUpdate, ToolID: id, ToolName: "mcpToolCall", ToolOutput: msg + "\n"},
			{Kind: protocol.AgentEventStatus, Status: msg},
		}, 0, 0, nil

	case "turn/plan/updated":
		if status := formatCodexPlanStatus(params); status != "" {
			st.hasTurnContent = true
			return []protocol.AgentStreamEvent{{Kind: protocol.AgentEventStatus, Status: status}}, 0, 0, nil
		}
		return nil, 0, 0, nil

	case "item/autoApprovalReview/started":
		return []protocol.AgentStreamEvent{{Kind: protocol.AgentEventStatus, Status: "Reviewing action approval…"}}, 0, 0, nil

	case "item/started":
		return st.parseV2Item(getMap(params, "item"), false), 0, 0, nil

	case "item/completed":
		return st.parseV2Item(getMap(params, "item"), true), 0, 0, nil

	case "error":
		msg := strings.TrimSpace(extractErrorMessage(params))
		if msg == "" {
			return nil, 0, 0, nil
		}
		if getBool(params, "willRetry") {
			return []protocol.AgentStreamEvent{{Kind: protocol.AgentEventStatus, Status: "Retrying: " + msg}}, 0, 0, nil
		}
		st.mu.Lock()
		st.lastNonRetryErr = msg
		st.mu.Unlock()
		return []protocol.AgentStreamEvent{{Kind: protocol.AgentEventStatus, Status: msg}}, 0, 0, nil

	case "thread/status/changed":
		if strings.EqualFold(getString(getMap(params, "status"), "type"), "systemError") {
			return []protocol.AgentStreamEvent{{Kind: protocol.AgentEventStatus, Status: "Codex thread error"}}, 0, 0, nil
		}
		return nil, 0, 0, nil

	case "thread/tokenUsage/updated":
		total := getMap(getMap(params, "tokenUsage"), "total")
		if total != nil {
			return nil, getInt(total, "inputTokens"), getInt(total, "outputTokens"), nil
		}
		return nil, 0, 0, nil

	case "turn/completed":
		turn := getMap(params, "turn")
		status := strings.ToLower(getString(turn, "status"))
		comp := &codexTurnCompletion{
			cancelled: status == "interrupted" || status == "cancelled" || status == "canceled",
		}
		if status == "failed" || hasErrorField(turn) {
			comp.errMsg = strings.TrimSpace(extractContentText(turn["error"]))
			if comp.errMsg == "" {
				comp.errMsg = st.lastNonRetryError()
			}
			if comp.errMsg == "" {
				comp.errMsg = "Codex turn failed"
			}
		}
		return nil, 0, 0, comp
	}
	return nil, 0, 0, nil
}

func parseCodexV2Item(item map[string]any, completed bool, streamedItems, seenTools map[string]bool) []protocol.AgentStreamEvent {
	st := &codexAppServerStreamState{
		streamedItems: streamedItems,
		seenTools:     seenTools,
	}
	return st.parseV2Item(item, completed)
}

func (st *codexAppServerStreamState) parseV2Item(item map[string]any, completed bool) []protocol.AgentStreamEvent {
	if item == nil {
		return nil
	}
	itemType := strings.TrimSpace(getString(item, "type"))
	id := strings.TrimSpace(getString(item, "id"))
	switch itemType {
	case "agentMessage":
		if !completed {
			return nil
		}
		if id != "" && st.streamedItems[id] {
			return nil
		}
		if txt := getString(item, "text"); txt != "" {
			st.hasTurnContent = true
			return []protocol.AgentStreamEvent{{Kind: protocol.AgentEventTextDelta, Text: txt}}
		}
	case "reasoning":
		if !completed {
			st.hasTurnContent = true
			return []protocol.AgentStreamEvent{{Kind: protocol.AgentEventStatus, Status: "Thinking…"}}
		}
		if id != "" && st.streamedItems[id] {
			return nil
		}
		txt := strings.TrimSpace(joinReasoningParts(item["summary"]))
		if txt == "" {
			txt = strings.TrimSpace(joinReasoningParts(item["content"]))
		}
		if txt != "" {
			return st.emitThinkingDelta(id, txt)
		}
	case "plan":
		if !completed {
			return []protocol.AgentStreamEvent{{Kind: protocol.AgentEventStatus, Status: "Planning…"}}
		}
		if id != "" && st.streamedItems[id] {
			return nil
		}
		if txt := strings.TrimSpace(getString(item, "text")); txt != "" {
			return st.emitThinkingDelta(id, txt)
		}
	case "commandExecution", "fileChange", "mcpToolCall", "webSearch", "dynamicToolCall",
		"collabAgentToolCall", "imageView", "contextCompaction":
		toolName, summary := formatCodexToolNameAndSummary(item, itemType)
		st.hasTurnContent = true
		if !completed {
			if id != "" {
				st.seenTools[id] = true
			}
			return []protocol.AgentStreamEvent{{
				Kind:        protocol.AgentEventToolStart,
				ToolID:      id,
				ToolName:    toolName,
				ToolSummary: summary,
			}}
		}
		var out []protocol.AgentStreamEvent
		if id == "" || !st.seenTools[id] {
			if id != "" {
				st.seenTools[id] = true
			}
			out = append(out, protocol.AgentStreamEvent{
				Kind:        protocol.AgentEventToolStart,
				ToolID:      id,
				ToolName:    toolName,
				ToolSummary: summary,
			})
		}
		toolOut := ""
		if id == "" || !st.streamedItems[id+":out"] {
			toolOut = getString(item, "aggregatedOutput", "output")
			if toolOut == "" {
				toolOut = extractContentText(firstNonNil(item["result"], item["output"], item["contentItems"]))
			}
		}
		status := strings.ToLower(getString(item, "status"))
		hasErr := hasErrorField(item)
		success := status != "failed" && status != "error" && status != "declined" && status != "cancelled" && status != "canceled" && !hasErr
		if code, ok := getOptionalInt(item, "exitCode"); ok {
			success = success && code == 0
		}
		if okFlag, hasOK := getOptionalBool(item, "success"); hasOK {
			success = success && okFlag
		}
		if toolOut == "" && hasErr {
			toolOut = extractContentText(item["error"])
		}
		out = append(out, protocol.AgentStreamEvent{
			Kind:        protocol.AgentEventToolEnd,
			ToolID:      id,
			ToolName:    toolName,
			ToolSummary: summary,
			ToolOutput:  toolOut,
			ToolSuccess: boolPtr(success),
		})
		return out
	}
	return nil
}

func joinReasoningParts(val any) string {
	arr, ok := val.([]any)
	if !ok {
		return extractContentText(val)
	}
	parts := make([]string, 0, len(arr))
	for _, elem := range arr {
		if t := strings.TrimSpace(extractContentText(elem)); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "\n\n")
}

func handleCodexServerRequest(
	ctx context.Context,
	req StreamRunRequest,
	jw *jsonLineWriter,
	rpcID json.RawMessage,
	method string,
	params map[string]any,
) {
	switch method {
	case "item/commandExecution/requestApproval":
		handleCodexCommandApproval(ctx, req, jw, rpcID, params)
	case "item/fileChange/requestApproval":
		handleCodexFileChangeApproval(ctx, req, jw, rpcID, params)
	case "item/permissions/requestApproval":
		handleCodexPermissionsApproval(ctx, req, jw, rpcID, params)
	case "item/tool/requestUserInput":
		handleCodexUserInputRequest(ctx, req, jw, rpcID, params)
	case "execCommandApproval", "applyPatchApproval":
		handleCodexLegacyApproval(ctx, req, jw, rpcID, method, params)
	default:
		jw.mustReplyJSONRPCError(rpcID, -32601, "method not supported by DeskPeer client: "+method)
	}
}

func handleCodexCommandApproval(
	ctx context.Context,
	req StreamRunRequest,
	jw *jsonLineWriter,
	rpcID json.RawMessage,
	params map[string]any,
) {
	if req.OnApproval == nil {
		jw.mustReplyJSONRPC(rpcID, map[string]any{"decision": "decline"})
		return
	}
	command := strings.TrimSpace(getString(params, "command"))
	reason := strings.TrimSpace(getString(params, "reason"))
	options, decisionPayloads := parseCodexAvailableDecisions(getSlice(params, "availableDecisions"))
	if len(options) == 0 {
		options = []protocol.AgentApprovalOption{
			{ID: "accept", Label: "Allow once", Decision: protocol.AgentApprovalAllowOnce},
			{ID: "acceptForSession", Label: "Allow in this session", Decision: protocol.AgentApprovalAllowSession},
			{ID: "decline", Label: "Deny", Decision: protocol.AgentApprovalDeny},
		}
		decisionPayloads = map[string]any{
			"accept":           "accept",
			"acceptForSession": "acceptForSession",
			"decline":          "decline",
		}
	}

	aprReq := protocol.AgentApprovalRequest{
		ID:       protocol.NewID(),
		Action:   "cli_permission",
		ToolName: "commandExecution",
		Title:    "Run shell command",
		Detail:   truncateInteractiveText(command, 2048),
		Risk:     classifyCommandRisk(command),
		Reason:   truncateInteractiveText(reason, 320),
		Options:  options,
	}
	dec, chosenOptID, err := req.OnApproval(ctx, aprReq)
	if err != nil && ctx.Err() != nil {
		jw.mustReplyJSONRPC(rpcID, map[string]any{"decision": "cancel"})
		return
	}
	if match, ok := findApprovalOptionMatch(options, dec, chosenOptID); ok {
		if payload, exists := decisionPayloads[match.ID]; exists {
			jw.mustReplyJSONRPC(rpcID, map[string]any{"decision": payload})
			return
		}
	}
	if strings.EqualFold(dec, protocol.AgentApprovalDeny) {
		jw.mustReplyJSONRPC(rpcID, map[string]any{"decision": "decline"})
		return
	}
	jw.mustReplyJSONRPC(rpcID, map[string]any{"decision": "accept"})
}

func parseCodexAvailableDecisions(raw []any) ([]protocol.AgentApprovalOption, map[string]any) {
	options := make([]protocol.AgentApprovalOption, 0, len(raw))
	payloads := make(map[string]any, len(raw))
	for i, item := range raw {
		switch v := item.(type) {
		case string:
			switch v {
			case "accept":
				options = append(options, protocol.AgentApprovalOption{ID: "accept", Label: "Allow once", Decision: protocol.AgentApprovalAllowOnce})
				payloads["accept"] = "accept"
			case "acceptForSession":
				options = append(options, protocol.AgentApprovalOption{ID: "acceptForSession", Label: "Allow in this session", Decision: protocol.AgentApprovalAllowSession})
				payloads["acceptForSession"] = "acceptForSession"
			case "decline":
				options = append(options, protocol.AgentApprovalOption{ID: "decline", Label: "Deny", Decision: protocol.AgentApprovalDeny})
				payloads["decline"] = "decline"
			case "cancel":
				options = append(options, protocol.AgentApprovalOption{ID: "cancel", Label: "Cancel", Decision: protocol.AgentApprovalDeny})
				payloads["cancel"] = "cancel"
			}
		case map[string]any:
			if amend := getMap(v, "acceptWithExecpolicyAmendment"); amend != nil {
				id := fmt.Sprintf("amend_%d", i)
				rule := strings.Join(getStringSlice(amend, "execpolicy_amendment"), " ")
				lbl := "Always allow matching command"
				if rule != "" {
					lbl = fmt.Sprintf("Always allow '%s'", truncateInteractiveText(rule, 80))
				}
				options = append(options, protocol.AgentApprovalOption{
					ID:       id,
					Label:    lbl,
					Decision: protocol.AgentApprovalAllowAlways,
				})
				payloads[id] = v
			} else if netPol := getMap(v, "applyNetworkPolicyAmendment"); netPol != nil {
				id := fmt.Sprintf("net_%d", i)
				amend := getMap(netPol, "network_policy_amendment")
				action := strings.ToLower(getString(amend, "action"))
				host := getString(amend, "host")
				dec := protocol.AgentApprovalAllowAlways
				lbl := "Always allow network host"
				if action == "deny" {
					dec = protocol.AgentApprovalDeny
					lbl = "Always deny network host"
				}
				if host != "" {
					lbl += " " + host
				}
				options = append(options, protocol.AgentApprovalOption{ID: id, Label: lbl, Decision: dec})
				payloads[id] = v
			}
		}
	}
	return options, payloads
}

func handleCodexFileChangeApproval(
	ctx context.Context,
	req StreamRunRequest,
	jw *jsonLineWriter,
	rpcID json.RawMessage,
	params map[string]any,
) {
	if req.OnApproval == nil {
		jw.mustReplyJSONRPC(rpcID, map[string]any{"decision": "decline"})
		return
	}
	options := []protocol.AgentApprovalOption{
		{ID: "accept", Label: "Allow file changes", Decision: protocol.AgentApprovalAllowOnce},
		{ID: "acceptForSession", Label: "Allow in this session", Decision: protocol.AgentApprovalAllowSession},
		{ID: "decline", Label: "Deny", Decision: protocol.AgentApprovalDeny},
	}
	detail := strings.TrimSpace(getString(params, "grantRoot"))
	if detail == "" {
		detail = strings.TrimSpace(getString(params, "itemId"))
	}
	aprReq := protocol.AgentApprovalRequest{
		ID:       protocol.NewID(),
		Action:   "cli_permission",
		ToolName: "fileChange",
		Title:    "Apply file changes",
		Detail:   truncateInteractiveText(detail, 1024),
		Risk:     protocol.AgentRiskMedium,
		Reason:   truncateInteractiveText(strings.TrimSpace(getString(params, "reason")), 320),
		Options:  options,
	}
	dec, chosenOptID, err := req.OnApproval(ctx, aprReq)
	if err != nil && ctx.Err() != nil {
		jw.mustReplyJSONRPC(rpcID, map[string]any{"decision": "cancel"})
		return
	}
	if match, ok := findApprovalOptionMatch(options, dec, chosenOptID); ok {
		jw.mustReplyJSONRPC(rpcID, map[string]any{"decision": match.ID})
		return
	}
	if strings.EqualFold(dec, protocol.AgentApprovalDeny) {
		jw.mustReplyJSONRPC(rpcID, map[string]any{"decision": "decline"})
		return
	}
	jw.mustReplyJSONRPC(rpcID, map[string]any{"decision": "accept"})
}

func handleCodexPermissionsApproval(
	ctx context.Context,
	req StreamRunRequest,
	jw *jsonLineWriter,
	rpcID json.RawMessage,
	params map[string]any,
) {
	if req.OnApproval == nil {
		jw.mustReplyJSONRPC(rpcID, map[string]any{"permissions": map[string]any{}, "scope": "turn"})
		return
	}
	requested := getMap(params, "permissions")
	if requested == nil {
		requested = map[string]any{}
	}
	options := []protocol.AgentApprovalOption{
		{ID: "turn", Label: "Allow for this turn", Decision: protocol.AgentApprovalAllowOnce},
		{ID: "session", Label: "Allow for this session", Decision: protocol.AgentApprovalAllowSession},
		{ID: "deny", Label: "Deny", Decision: protocol.AgentApprovalDeny},
	}
	aprReq := protocol.AgentApprovalRequest{
		ID:       protocol.NewID(),
		Action:   "cli_permission",
		ToolName: "permissions",
		Title:    "Grant additional permissions",
		Detail:   truncateInteractiveText(summarizeAny(requested), 1024),
		Risk:     protocol.AgentRiskHigh,
		Reason:   truncateInteractiveText(strings.TrimSpace(getString(params, "reason")), 320),
		Options:  options,
	}
	dec, chosenOptID, err := req.OnApproval(ctx, aprReq)
	if err != nil || strings.EqualFold(dec, protocol.AgentApprovalDeny) {
		jw.mustReplyJSONRPC(rpcID, map[string]any{"permissions": map[string]any{}, "scope": "turn"})
		return
	}
	scope := "turn"
	if chosenOptID == "session" || strings.EqualFold(dec, protocol.AgentApprovalAllowSession) || strings.EqualFold(dec, protocol.AgentApprovalAllowAlways) {
		scope = "session"
	}
	jw.mustReplyJSONRPC(rpcID, map[string]any{"permissions": requested, "scope": scope})
}

func handleCodexLegacyApproval(
	ctx context.Context,
	req StreamRunRequest,
	jw *jsonLineWriter,
	rpcID json.RawMessage,
	method string,
	params map[string]any,
) {
	if req.OnApproval == nil {
		jw.mustReplyJSONRPC(rpcID, map[string]any{"decision": "denied"})
		return
	}
	detail := strings.Join(getStringSlice(params, "command"), " ")
	if detail == "" {
		detail = summarizeAny(params["fileChanges"])
	}
	options := []protocol.AgentApprovalOption{
		{ID: "approved", Label: "Allow once", Decision: protocol.AgentApprovalAllowOnce},
		{ID: "approved_for_session", Label: "Allow in this session", Decision: protocol.AgentApprovalAllowSession},
		{ID: "denied", Label: "Deny", Decision: protocol.AgentApprovalDeny},
	}
	aprReq := protocol.AgentApprovalRequest{
		ID:       protocol.NewID(),
		Action:   "cli_permission",
		ToolName: method,
		Title:    "Confirm action",
		Detail:   truncateInteractiveText(detail, 2048),
		Risk:     classifyCommandRisk(detail),
		Reason:   truncateInteractiveText(strings.TrimSpace(getString(params, "reason")), 320),
		Options:  options,
	}
	dec, chosenOptID, err := req.OnApproval(ctx, aprReq)
	if err != nil || strings.EqualFold(dec, protocol.AgentApprovalDeny) {
		jw.mustReplyJSONRPC(rpcID, map[string]any{"decision": "denied"})
		return
	}
	if match, ok := findApprovalOptionMatch(options, dec, chosenOptID); ok {
		jw.mustReplyJSONRPC(rpcID, map[string]any{"decision": match.ID})
		return
	}
	jw.mustReplyJSONRPC(rpcID, map[string]any{"decision": "approved"})
}

func handleCodexUserInputRequest(
	ctx context.Context,
	req StreamRunRequest,
	jw *jsonLineWriter,
	rpcID json.RawMessage,
	params map[string]any,
) {
	if req.OnQuestion == nil {
		jw.mustReplyJSONRPC(rpcID, map[string]any{"answers": map[string]any{}})
		return
	}
	rawQs := getSlice(params, "questions")
	items := make([]protocol.AgentQuestionItem, 0, len(rawQs))
	for idx, rawQ := range rawQs {
		if len(items) >= protocol.AgentMaxQuestionsPerRequest {
			break
		}
		qm, ok := rawQ.(map[string]any)
		if !ok {
			continue
		}
		qid := strings.TrimSpace(getString(qm, "id"))
		if qid == "" {
			qid = fmt.Sprintf("q%d", idx+1)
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
			ID:         qid,
			Header:     truncateInteractiveText(strings.TrimSpace(getString(qm, "header")), 120),
			Question:   truncateInteractiveText(qText, 512),
			AllowOther: getBool(qm, "isOther") || len(choices) == 0,
			Secret:     getBool(qm, "isSecret"),
			Options:    choices,
		})
	}
	if len(items) == 0 {
		jw.mustReplyJSONRPC(rpcID, map[string]any{"answers": map[string]any{}})
		return
	}

	qReq := protocol.AgentQuestionRequest{
		ID:        protocol.NewID(),
		Title:     "Agent Question",
		Questions: items,
	}
	answers, cancelled, err := req.OnQuestion(ctx, qReq)
	if err != nil || cancelled {
		jw.mustReplyJSONRPC(rpcID, map[string]any{"answers": map[string]any{}})
		return
	}

	byID := buildInteractiveAnswerLookup(answers)
	ansOut := make(map[string]any, len(items))
	for _, item := range items {
		ans, ok := byID[item.ID]
		if !ok {
			continue
		}
		vals := make([]string, 0, len(ans.Selected)+1)
		for _, s := range ans.Selected {
			if st := strings.TrimSpace(s); st != "" {
				vals = append(vals, st)
			}
		}
		if other := strings.TrimSpace(ans.OtherText); other != "" {
			vals = append(vals, other)
		}
		ansOut[item.ID] = map[string]any{"answers": vals}
	}
	jw.mustReplyJSONRPC(rpcID, map[string]any{"answers": ansOut})
}
