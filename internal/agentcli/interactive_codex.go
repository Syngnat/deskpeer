package agentcli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/winlock"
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
	ws, runCtx, releaseRun, wasWarm, execBin, execArgs, err := r.acquireCodexAppServerForRun(ctx, req, bin, args, realCwd, mode, extra)
	if err != nil {
		return StreamRunResult{}, err
	}
	defer releaseRun()

	startedAt := time.Now()
	var sawModelDelta atomic.Bool
	emit := makeTrackedEventEmitter(req.OnEvent, &sawModelDelta)

	var (
		emittedAny  atomic.Bool
		stateMu     sync.Mutex
		threadID    string
		turnID      string
		streamState = newCodexAppServerStreamState()
		turnDoneCh  = make(chan codexTurnCompletion, 1)
	)
	binding := &codexTurnBinding{
		runCtx:      runCtx,
		req:         req,
		realCwd:     realCwd,
		emit:        emit,
		emittedAny:  &emittedAny,
		streamState: streamState,
		turnDoneCh:  turnDoneCh,
	}
	ws.setBinding(binding)

	stopCancelWatch := make(chan struct{})
	cancelWatchDone := make(chan struct{})
	startCancelWatch := func(target *warmCodexAppServer) {
		stopCancelWatch = make(chan struct{})
		cancelWatchDone = make(chan struct{})
		go func(w *warmCodexAppServer, stopCh <-chan struct{}, doneCh chan<- struct{}) {
			defer close(doneCh)
			select {
			case <-runCtx.Done():
				stateMu.Lock()
				tid, tuid := threadID, turnID
				stateMu.Unlock()
				if tid != "" && tuid != "" {
					_ = w.jw.WriteJSON(map[string]any{
						"jsonrpc": "2.0",
						"id":      w.nextRPCID.Add(1),
						"method":  "turn/interrupt",
						"params":  map[string]any{"threadId": tid, "turnId": tuid},
					})
				}
				w.jw.Close()
				w.proc.Terminate()
			case <-stopCh:
			}
		}(target, stopCancelWatch, cancelWatchDone)
	}
	startCancelWatch(ws)

	stopWatchOnly := func() {
		close(stopCancelWatch)
		<-cancelWatchDone
	}

	cleanupAndEvict := func(termNow bool) (int, error) {
		stopWatchOnly()
		ws.setBinding(nil)
		return ws.terminateAndDrain(termNow)
	}

	if !wasWarm {
		if initErr := ws.performInitialize(runCtx); initErr != nil {
			wasCancelled := runCtx.Err() != nil
			_, _ = cleanupAndEvict(true)
			if wasCancelled {
				return StreamRunResult{Cancelled: true, DurationMs: time.Since(startedAt).Milliseconds()}, context.Canceled
			}
			return StreamRunResult{}, errInteractiveFallback
		}
	}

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
		callCtx, callCancel := context.WithTimeout(runCtx, interactiveRPCInitTimeout)
		defer callCancel()
		reqID, ch, sendErr := ws.sendRPC(method, params)
		if sendErr != nil {
			return nil, sendErr
		}
		return ws.waitRPC(callCtx, reqID, ch)
	}

	// Transparent warm-connection respawn if an idle warm process died right as
	// the first thread RPC was issued.
	respawnColdIfWarmBroken := func() bool {
		if !wasWarm || runCtx.Err() != nil || emittedAny.Load() {
			return false
		}
		_, _ = cleanupAndEvict(true)
		fresh, spawnErr := newWarmCodexAppServerWithOrchEnv(ws.key, execBin, execArgs, realCwd, req.OrchEnv)
		if spawnErr != nil {
			return false
		}
		ws = fresh
		wasWarm = false
		ws.setBinding(binding)
		startCancelWatch(ws)
		if initErr := ws.performInitialize(runCtx); initErr != nil {
			return false
		}
		return true
	}

	var (
		tResp            map[string]any
		forkedFromLocked bool
	)
	if convID != "" {
		threadParams["threadId"] = convID
		tResp, err = callThreadRPC("thread/resume", threadParams)
		if err != nil && respawnColdIfWarmBroken() {
			tResp, err = callThreadRPC("thread/resume", threadParams)
		}
		if err == nil && getMap(tResp, "error") != nil {
			_, rpcMsg := rpcErrorMessage(getMap(tResp, "error"))
			if isCodexThreadWriterConflict(rpcMsg) {
				for _, delay := range r.effectiveCodexRetryDelays() {
					if !sleepWithContext(runCtx, delay) {
						err = runCtx.Err()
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
						wasCancelled := runCtx.Err() != nil
						_, _ = cleanupAndEvict(true)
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
		if err != nil && respawnColdIfWarmBroken() {
			tResp, err = callThreadRPC("thread/start", threadParams)
		}
	}
	if err != nil || getMap(tResp, "error") != nil {
		wasCancelled := runCtx.Err() != nil
		_, _ = cleanupAndEvict(true)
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

	turnCtx, turnCancel := context.WithTimeout(runCtx, interactiveRPCInitTimeout)
	var turnResp map[string]any
	if !sawModelDelta.Load() {
		emit(protocol.AgentStreamEvent{
			Kind:   protocol.AgentEventStatus,
			Status: WaitingForModelResponseStatus,
		})
	}
	turnRPCID, turnCh, err := ws.sendRPC("turn/start", turnParams)
	if err == nil {
		turnResp, err = ws.waitRPC(turnCtx, turnRPCID, turnCh)
	}
	turnCancel()
	if err != nil || getMap(turnResp, "error") != nil {
		errMsg := ""
		if err != nil {
			errMsg = err.Error()
		} else {
			_, errMsg = rpcErrorMessage(getMap(turnResp, "error"))
		}
		wasCancelled := runCtx.Err() != nil
		_, _ = cleanupAndEvict(true)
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
	case <-ws.stdoutDone:
	case <-runCtx.Done():
	}

	cancelled := runCtx.Err() != nil
	isolateOrchEnv := len(req.OrchEnv) > 0
	unsubscribedOK := false
	if !isolateOrchEnv && !cancelled && completion != nil && resolvedTID != "" && !ws.isDead() {
		if unsubID, unsubCh, unsubErr := ws.sendRPC("thread/unsubscribe", map[string]any{"threadId": resolvedTID}); unsubErr == nil {
			uCtx, uCancel := context.WithTimeout(runCtx, codexWarmUnsubscribeTimeout)
			unsubResp, wErr := ws.waitRPC(uCtx, unsubID, unsubCh)
			uCancel()
			if wErr == nil && getMap(unsubResp, "error") == nil {
				unsubscribedOK = true
			}
		}
	}

	var exitCode int
	var waitErr error
	if !isolateOrchEnv && !cancelled && completion != nil && unsubscribedOK && !ws.isDead() {
		stopWatchOnly()
		ws.setBinding(nil)
		r.parkWarmCodex(ws)
	} else {
		exitCode, waitErr = cleanupAndEvict(cancelled)
	}
	durMs := time.Since(startedAt).Milliseconds()
	inTok, outTok := binding.tokenTotals()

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

	stderrText := strings.TrimSpace(ws.stderrString())
	errMsg := formatStderrFailure(stderrText, exitCode, waitErr)
	if nonRetryErr := streamState.lastNonRetryError(); nonRetryErr != "" && (stderrText == "" || exitCode == 0) {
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
	mu              sync.Mutex
	streamedItems   map[string]bool
	seenTools       map[string]bool
	hasThinking     bool
	lastReasoningID string
	hasTurnContent  bool
	lastNonRetryErr string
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
	realCwd string,
	jw *jsonLineWriter,
	rpcID json.RawMessage,
	method string,
	params map[string]any,
) {
	switch method {
	case "item/commandExecution/requestApproval":
		handleCodexCommandApproval(ctx, req, jw, rpcID, params)
	case "item/fileChange/requestApproval":
		handleCodexFileChangeApproval(ctx, req, realCwd, jw, rpcID, params)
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

func extractCodexApprovalCommand(params map[string]any) string {
	if params == nil {
		return ""
	}
	if cmd := strings.TrimSpace(extractToolArgValueString(params["command"])); cmd != "" {
		return cmd
	}
	if cmd := strings.TrimSpace(extractToolArgValueString(params["parsedCmd"])); cmd != "" {
		return cmd
	}
	if act := getMap(params, "action"); act != nil {
		if cmd := strings.TrimSpace(extractToolArgValueString(act["command"])); cmd != "" {
			return cmd
		}
	}
	if sum := strings.TrimSpace(formatCodexCommandSummary(params)); sum != "" {
		return sum
	}
	return strings.TrimSpace(extractToolArgValueString(params["cmd"]))
}

func classifyCodexApprovalCommandRisk(command string) string {
	trimmed := strings.TrimSpace(command)
	if trimmed == "" {
		// Never silently auto-approve an empty or unparseable command payload.
		return protocol.AgentRiskHigh
	}
	if classifyCommandRisk(trimmed) == protocol.AgentRiskHigh {
		return protocol.AgentRiskHigh
	}
	if unwrapped := strings.TrimSpace(UnwrapShellCommand(trimmed)); unwrapped != "" && unwrapped != trimmed {
		if classifyCommandRisk(unwrapped) == protocol.AgentRiskHigh {
			return protocol.AgentRiskHigh
		}
	}
	return protocol.AgentRiskMedium
}

func classifyCodexFileChangeGrantRisk(workspaceCwd, grantRoot string) string {
	ws := stripWindowsVerbatimPrefix(strings.TrimSpace(workspaceCwd))
	grant := stripWindowsVerbatimPrefix(strings.TrimSpace(grantRoot))
	if ws == "" || grant == "" || strings.ContainsRune(grant, 0) {
		return protocol.AgentRiskHigh
	}
	if isWindowsUNCPath(ws) || isWindowsUNCPath(grant) {
		return protocol.AgentRiskHigh
	}
	for _, seg := range strings.Split(strings.ReplaceAll(grant, `\`, "/"), "/") {
		if strings.EqualFold(seg, ".git") ||
			strings.EqualFold(seg, AttachmentsDirName) ||
			strings.EqualFold(seg, WorktreesDirName) {
			return protocol.AgentRiskHigh
		}
	}

	risk := protocol.AgentRiskHigh
	_ = WithActiveConsoleUserFS(func() error {
		if !filepath.IsAbs(ws) || winlock.RejectReparsePointPath(ws) != nil {
			return nil
		}
		realWS, err := filepath.EvalSymlinks(filepath.Clean(ws))
		if err != nil {
			return nil
		}
		realWS = stripWindowsVerbatimPrefix(filepath.Clean(realWS))
		if isWindowsUNCPath(realWS) || winlock.RejectReparsePointPath(realWS) != nil {
			return nil
		}

		candidate := grant
		if !filepath.IsAbs(candidate) {
			candidate = filepath.Join(realWS, filepath.FromSlash(strings.ReplaceAll(candidate, `\`, "/")))
		}
		candidate = stripWindowsVerbatimPrefix(filepath.Clean(candidate))
		if isWindowsUNCPath(candidate) || winlock.RejectReparsePointPath(candidate) != nil {
			return nil
		}

		// Walk up to the deepest existing ancestor so non-existent subdirectories
		// about to be created inside realWS can still be canonicalized safely.
		probe := candidate
		var tail []string
		for {
			if winlock.IsReparsePoint(probe) {
				return nil
			}
			info, lErr := os.Lstat(probe)
			if lErr == nil {
				if info.Mode()&os.ModeSymlink != 0 {
					return nil
				}
				break
			}
			if !os.IsNotExist(lErr) {
				return nil
			}
			parent := filepath.Dir(probe)
			if parent == probe {
				return nil
			}
			tail = append(tail, filepath.Base(probe))
			probe = parent
		}
		realProbe, err := filepath.EvalSymlinks(probe)
		if err != nil {
			return nil
		}
		realProbe = stripWindowsVerbatimPrefix(filepath.Clean(realProbe))
		if isWindowsUNCPath(realProbe) || winlock.RejectReparsePointPath(realProbe) != nil {
			return nil
		}
		resolvedGrant := realProbe
		for i := len(tail) - 1; i >= 0; i-- {
			resolvedGrant = filepath.Join(resolvedGrant, tail[i])
		}
		if !isPathWithinRoot(realWS, resolvedGrant) {
			return nil
		}
		rel, rErr := filepath.Rel(realWS, resolvedGrant)
		if rErr != nil || !isSafeRelSubpath(rel) {
			return nil
		}
		for _, seg := range strings.Split(filepath.ToSlash(rel), "/") {
			if strings.EqualFold(seg, ".git") ||
				strings.EqualFold(seg, AttachmentsDirName) ||
				strings.EqualFold(seg, WorktreesDirName) {
				return nil
			}
		}
		risk = protocol.AgentRiskMedium
		return nil
	})
	return risk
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
	command := extractCodexApprovalCommand(params)
	risk := classifyCodexApprovalCommandRisk(command)
	detail := command
	if detail == "" {
		detail = summarizeAny(params)
	}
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
		Detail:   truncateInteractiveText(detail, 2048),
		Risk:     risk,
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
	realCwd string,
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
	grantRoot := strings.TrimSpace(getString(params, "grantRoot"))
	wsCwd := strings.TrimSpace(realCwd)
	if wsCwd == "" {
		wsCwd = strings.TrimSpace(req.Cwd)
	}
	risk := classifyCodexFileChangeGrantRisk(wsCwd, grantRoot)
	detail := grantRoot
	if detail == "" {
		detail = formatCodexFileChangeSummary(firstNonNil(params["changes"], params["fileChanges"]))
	}
	if detail == "" {
		detail = strings.TrimSpace(getString(params, "itemId"))
	}
	aprReq := protocol.AgentApprovalRequest{
		ID:       protocol.NewID(),
		Action:   "cli_permission",
		ToolName: "fileChange",
		Title:    "Apply file changes",
		Detail:   truncateInteractiveText(detail, 1024),
		Risk:     risk,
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
