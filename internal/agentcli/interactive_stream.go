package agentcli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

// errInteractiveFallback signals that an interactive protocol handshake failed
// before any turn output was emitted, so Runner.RunStream may transparently
// retry with the classic one-shot BuildStreamCmd path.
var errInteractiveFallback = errors.New("fallback to one-shot stream command")

const (
	interactiveRPCInitTimeout = 20 * time.Second
	interactiveShutdownGrace  = 1200 * time.Millisecond
)

func shouldUseInteractiveStream(req StreamRunRequest) bool {
	kind := strings.ToLower(strings.TrimSpace(req.Agent.Kind))
	if kind == KindCustom && strings.EqualFold(strings.TrimSpace(req.Agent.CustomMode), CustomModeACP) {
		return true
	}
	if req.OnApproval == nil && req.OnQuestion == nil {
		// ACP-native agents can still run via ACP when available, falling back
		// seamlessly to one-shot BuildStreamCmd on errInteractiveFallback.
		switch kind {
		case KindOpenCode, KindCopilot, KindKimi, KindQwen, KindGoose, KindKiro:
			return req.Agent.Capabilities.GenericACP
		case KindGemini:
			return req.Agent.Capabilities.GeminiACP || req.Agent.Capabilities.GeminiExperimentalACP
		default:
			return false
		}
	}
	switch kind {
	case KindAgy:
		return req.Agent.Capabilities.AgyACP
	case KindClaude:
		return req.Agent.Capabilities.ClaudeInteractiveStream
	case KindCodex:
		return req.Agent.Capabilities.CodexAppServer
	case KindGemini:
		return req.Agent.Capabilities.GeminiACP || req.Agent.Capabilities.GeminiExperimentalACP
	case KindOpenCode, KindCursor, KindCopilot, KindKimi, KindQwen, KindGoose, KindKiro:
		return req.Agent.Capabilities.GenericACP
	default:
		return false
	}
}

type jsonLineWriter struct {
	mu        sync.Mutex
	w         io.WriteCloser
	closed    bool
	closeOnce sync.Once
}

func newJSONLineWriter(w io.WriteCloser) *jsonLineWriter {
	return &jsonLineWriter{w: w}
}

func (jw *jsonLineWriter) WriteJSON(v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	jw.mu.Lock()
	defer jw.mu.Unlock()
	if jw.closed || jw.w == nil {
		return io.ErrClosedPipe
	}
	_, err = jw.w.Write(raw)
	return err
}

func (jw *jsonLineWriter) Close() {
	jw.closeOnce.Do(func() {
		jw.mu.Lock()
		jw.closed = true
		w := jw.w
		jw.mu.Unlock()
		if w != nil {
			_ = w.Close()
		}
	})
}

func extractRecommendedChoice(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	lower := strings.ToLower(trimmed)
	for _, prefix := range []string{"(recommended) ", "(recommended)", "（推荐） ", "（推荐）", "(推荐) ", "(推荐)"} {
		if strings.HasPrefix(lower, strings.ToLower(prefix)) {
			rest := strings.TrimSpace(trimmed[len(prefix):])
			if rest != "" {
				return rest, true
			}
			return trimmed, true
		}
	}
	for _, suffix := range []string{" (recommended)", "(recommended)", "（推荐）", " (推荐)"} {
		if strings.HasSuffix(lower, strings.ToLower(suffix)) {
			rest := strings.TrimSpace(trimmed[:len(trimmed)-len(suffix)])
			if rest != "" {
				return rest, true
			}
			return trimmed, true
		}
	}
	return trimmed, false
}

func classifyCommandRisk(command string) string {
	trimmed := strings.TrimSpace(command)
	if trimmed == "" {
		return protocol.AgentRiskMedium
	}
	if _, matched := matchHighRiskShellCommand(trimmed, true); matched {
		return protocol.AgentRiskHigh
	}
	lower := strings.ToLower(trimmed)
	for _, rule := range highRiskRules {
		for _, marker := range rule.markers {
			if strings.Contains(lower, marker) {
				return protocol.AgentRiskHigh
			}
		}
	}
	return protocol.AgentRiskMedium
}

func truncateInteractiveText(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	return truncateUTF8(s, maxBytes)
}

func formatJSONRawID(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	return trimmed
}

func (r *Runner) launchInteractiveStream(
	ctx context.Context,
	req StreamRunRequest,
	realCwd string,
) (StreamRunResult, error) {
	switch strings.ToLower(strings.TrimSpace(req.Agent.Kind)) {
	case KindAgy:
		return r.runAgyACPStream(ctx, req, realCwd)
	case KindClaude:
		return r.runClaudeInteractiveStream(ctx, req, realCwd)
	case KindCodex:
		return r.runCodexAppServerStream(ctx, req, realCwd)
	case KindGemini, KindOpenCode, KindCursor, KindCopilot, KindKimi, KindQwen, KindGoose, KindKiro, KindCustom:
		return r.runGenericACPStream(ctx, req, realCwd)
	default:
		return StreamRunResult{}, errInteractiveFallback
	}
}

type managedInteractiveProc struct {
	proc          streamProcess
	runCtx        context.Context
	cancel        context.CancelFunc
	runState      *activeRunState
	procWaitDone  chan struct{}
	waitCode      int
	waitErr       error
	stdoutMu      sync.Mutex
	stdoutDone    <-chan struct{}
	closeStdout   func()
	stderrBuf     bytes.Buffer
	stderrLimited *limitedBuffer
	stderrDone    chan struct{}
	closeStderr   func()
	releaseRunner func()
}

func (m *managedInteractiveProc) SetStdoutDone(ch <-chan struct{}) {
	m.stdoutMu.Lock()
	m.stdoutDone = ch
	m.stdoutMu.Unlock()
}

func (m *managedInteractiveProc) CloseStdout() {
	if m != nil && m.closeStdout != nil {
		m.closeStdout()
	}
}

func (r *Runner) startManagedInteractiveProcess(
	ctx context.Context,
	req StreamRunRequest,
	absBin string,
	args []string,
	realCwd string,
) (*managedInteractiveProc, error) {
	execBin, execArgs, err := resolveLaunchTarget(runtime.GOOS, absBin, args, candidateSearchDirs())
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(req.Agent.Kind, KindAgy) && strings.TrimSpace(req.ConversationID) != "" {
		_ = ensureAgyConversationImportedForActiveUser(req.HomeDir, req.ConversationID)
	}

	runCtx, cancel := context.WithCancel(ctx)
	runState := &activeRunState{
		runID:  strings.TrimSpace(req.RunID),
		cancel: cancel,
		done:   make(chan struct{}),
	}

	r.startMu.Lock()
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		r.startMu.Unlock()
		cancel()
		return nil, ErrRunnerClosed
	}
	if r.activeRun != nil {
		r.mu.Unlock()
		r.startMu.Unlock()
		cancel()
		return nil, ErrRunAlreadyActive
	}
	oldPTY := r.ptySess
	r.ptySess = nil
	r.activeRun = runState
	r.mu.Unlock()

	if oldPTY != nil {
		if req.OnPTYClosed != nil {
			req.OnPTYClosed()
		}
		_ = oldPTY.Close()
	}

	if err := runCtx.Err(); err != nil {
		r.mu.Lock()
		if r.activeRun == runState {
			r.activeRun = nil
		}
		r.mu.Unlock()
		close(runState.done)
		r.startMu.Unlock()
		cancel()
		return nil, err
	}

	proc, err := startStreamProcessWithStdinAndTransform(execBin, execArgs, realCwd, enrichedEnv(), true, applyOrchEnvOverlay(req.OrchEnv))
	if err != nil {
		r.mu.Lock()
		if r.activeRun == runState {
			r.activeRun = nil
		}
		r.mu.Unlock()
		close(runState.done)
		r.startMu.Unlock()
		cancel()
		return nil, err
	}
	r.startMu.Unlock()

	m := &managedInteractiveProc{
		proc:         proc,
		runCtx:       runCtx,
		cancel:       cancel,
		runState:     runState,
		procWaitDone: make(chan struct{}),
		stderrDone:   make(chan struct{}),
	}
	m.stderrLimited = &limitedBuffer{buf: &m.stderrBuf, max: maxStderrBytes}

	stdout := proc.Stdout()
	var closeStdoutOnce sync.Once
	m.closeStdout = func() {
		closeStdoutOnce.Do(func() {
			if stdout != nil {
				_ = stdout.Close()
			}
		})
	}

	stderr := proc.Stderr()
	var closeStderrOnce sync.Once
	m.closeStderr = func() {
		closeStderrOnce.Do(func() {
			if stderr != nil {
				_ = stderr.Close()
			}
		})
	}
	if stderr != nil {
		go func() {
			defer close(m.stderrDone)
			defer m.closeStderr()
			_, _ = io.Copy(m.stderrLimited, stderr)
		}()
	} else {
		close(m.stderrDone)
	}

	go func() {
		m.waitCode, m.waitErr = proc.Wait()
		close(m.procWaitDone)
	}()

	var releaseOnce sync.Once
	m.releaseRunner = func() {
		releaseOnce.Do(func() {
			cancel()
			r.mu.Lock()
			if r.activeRun == runState {
				r.activeRun = nil
			}
			r.mu.Unlock()
			close(runState.done)
		})
	}
	return m, nil
}

func (m *managedInteractiveProc) finishProcess(jw *jsonLineWriter, terminateImmediately bool) (int, error) {
	if jw != nil {
		jw.Close()
	}
	if terminateImmediately {
		m.proc.Terminate()
		<-m.procWaitDone
	} else {
		timer := time.NewTimer(interactiveShutdownGrace)
		select {
		case <-m.procWaitDone:
			timer.Stop()
		case <-timer.C:
			m.proc.Terminate()
			<-m.procWaitDone
		}
	}

	m.stdoutMu.Lock()
	stdoutDone := m.stdoutDone
	m.stdoutMu.Unlock()
	if stdoutDone != nil {
		outDrain := time.NewTimer(250 * time.Millisecond)
		select {
		case <-stdoutDone:
			outDrain.Stop()
		case <-outDrain.C:
			m.CloseStdout()
			<-stdoutDone
		}
	}

	drainTimer := time.NewTimer(250 * time.Millisecond)
	select {
	case <-m.stderrDone:
		drainTimer.Stop()
	case <-drainTimer.C:
		m.closeStderr()
		<-m.stderrDone
	}
	return m.waitCode, m.waitErr
}

const WaitingForModelResponseStatus = "Waiting for model response…"

func isModelResponseDeltaEvent(kind string) bool {
	switch kind {
	case protocol.AgentEventThinkingDelta,
		protocol.AgentEventTextDelta,
		protocol.AgentEventToolStart,
		protocol.AgentEventToolUpdate,
		protocol.AgentEventToolEnd,
		protocol.AgentEventApprovalRequest,
		protocol.AgentEventQuestionRequest:
		return true
	default:
		return false
	}
}

func makeEventEmitter(onEvent func(protocol.AgentStreamEvent)) func(protocol.AgentStreamEvent) {
	return makeTrackedEventEmitter(onEvent, nil)
}

func makeTrackedEventEmitter(onEvent func(protocol.AgentStreamEvent), sawModelDelta interface {
	Load() bool
	Store(bool)
}) func(protocol.AgentStreamEvent) {
	var emitMu sync.Mutex
	return func(ev protocol.AgentStreamEvent) {
		emitMu.Lock()
		defer emitMu.Unlock()
		if sawModelDelta != nil {
			if isModelResponseDeltaEvent(ev.Kind) {
				sawModelDelta.Store(true)
			} else if ev.Kind == protocol.AgentEventStatus && ev.Status == WaitingForModelResponseStatus && sawModelDelta.Load() {
				return
			}
		}
		if onEvent == nil {
			return
		}
		for _, chunk := range SplitStreamEvent(ev, safeEventChunkBytes) {
			onEvent(chunk)
		}
	}
}

func findApprovalOptionMatch(options []protocol.AgentApprovalOption, decision, optionID string) (protocol.AgentApprovalOption, bool) {
	if optID := strings.TrimSpace(optionID); optID != "" {
		for _, opt := range options {
			if opt.ID == optID {
				return opt, true
			}
		}
	}
	normDec := strings.ToLower(strings.TrimSpace(decision))
	for _, opt := range options {
		if strings.EqualFold(strings.TrimSpace(opt.Decision), normDec) {
			return opt, true
		}
	}
	if normDec == protocol.AgentApprovalAllowSession || normDec == protocol.AgentApprovalAllowAlways {
		for _, opt := range options {
			if strings.EqualFold(strings.TrimSpace(opt.Decision), protocol.AgentApprovalAllowOnce) {
				return opt, true
			}
		}
	}
	return protocol.AgentApprovalOption{}, false
}

func buildInteractiveAnswerLookup(answers []protocol.AgentQuestionAnswerItem) map[string]protocol.AgentQuestionAnswerItem {
	out := make(map[string]protocol.AgentQuestionAnswerItem, len(answers))
	for _, ans := range answers {
		id := strings.TrimSpace(ans.QuestionID)
		if id != "" {
			out[id] = ans
		}
	}
	return out
}

func (a *jsonLineWriter) mustReplyJSONRPC(id json.RawMessage, result any) {
	if a == nil || len(id) == 0 {
		return
	}
	_ = a.WriteJSON(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result":  result,
	})
}

func (a *jsonLineWriter) mustReplyJSONRPCError(id json.RawMessage, code int, msg string) {
	if a == nil || len(id) == 0 {
		return
	}
	_ = a.WriteJSON(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error": map[string]any{
			"code":    code,
			"message": msg,
		},
	})
}

func rpcErrorMessage(errObj map[string]any) (int, string) {
	if errObj == nil {
		return 0, ""
	}
	code := getInt(errObj, "code")
	msg := strings.TrimSpace(getString(errObj, "message"))
	if msg == "" {
		msg = fmt.Sprintf("JSON-RPC error %d", code)
	}
	return code, msg
}

func getStringSlice(m map[string]any, key string) []string {
	raw := getSlice(m, key)
	if len(raw) == 0 {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}
