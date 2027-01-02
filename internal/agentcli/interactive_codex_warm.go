package agentcli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

const (
	defaultWarmInteractiveIdleTTL = 3 * time.Minute
	codexWarmUnsubscribeTimeout   = 600 * time.Millisecond
)

var runnerWarmNowFunc = time.Now

type warmCodexSessionKey struct {
	agentID       string
	realCwd       string
	binaryPath    string
	canonicalMode string
	extraArgsKey  string
}

type codexTurnBinding struct {
	runCtx      context.Context
	req         StreamRunRequest
	realCwd     string
	emit        func(protocol.AgentStreamEvent)
	emittedAny  *atomic.Bool
	streamState *codexAppServerStreamState
	turnDoneCh  chan codexTurnCompletion
	reqWG       sync.WaitGroup
	tokensMu    sync.Mutex
	inTokens    int
	outTokens   int
}

func (b *codexTurnBinding) recordTokens(inTok, outTok int) {
	if inTok <= 0 && outTok <= 0 {
		return
	}
	b.tokensMu.Lock()
	if inTok > 0 {
		b.inTokens = inTok
	}
	if outTok > 0 {
		b.outTokens = outTok
	}
	b.tokensMu.Unlock()
}

func (b *codexTurnBinding) tokenTotals() (int, int) {
	b.tokensMu.Lock()
	defer b.tokensMu.Unlock()
	return b.inTokens, b.outTokens
}

type warmCodexAppServer struct {
	key          warmCodexSessionKey
	proc         streamProcess
	jw           *jsonLineWriter
	procWaitDone chan struct{}
	waitCode     int
	waitErr      error

	closeStdout func()
	stdoutDone  chan struct{}

	stderrMu      sync.Mutex
	stderrBuf     bytes.Buffer
	stderrLimited *limitedBuffer
	closeStderr   func()
	stderrDone    chan struct{}

	nextRPCID atomic.Int64
	respMu    sync.Mutex
	respChans map[string]chan map[string]any

	bindMu  sync.Mutex
	binding *codexTurnBinding

	closedOnce sync.Once
	closedFlag atomic.Bool

	expiresAt time.Time
	idleTimer *time.Timer
}

func newWarmCodexAppServer(key warmCodexSessionKey, execBin string, execArgs []string, realCwd string) (*warmCodexAppServer, error) {
	return newWarmCodexAppServerWithOrchEnv(key, execBin, execArgs, realCwd, nil)
}

func newWarmCodexAppServerWithOrchEnv(key warmCodexSessionKey, execBin string, execArgs []string, realCwd string, orchEnv map[string]string) (*warmCodexAppServer, error) {
	proc, err := startStreamProcessWithStdinAndTransform(execBin, execArgs, realCwd, enrichedEnv(), true, applyOrchEnvOverlay(orchEnv))
	if err != nil {
		return nil, err
	}
	ws := &warmCodexAppServer{
		key:          key,
		proc:         proc,
		jw:           newJSONLineWriter(proc.Stdin()),
		procWaitDone: make(chan struct{}),
		stdoutDone:   make(chan struct{}),
		stderrDone:   make(chan struct{}),
		respChans:    make(map[string]chan map[string]any),
	}
	ws.stderrLimited = &limitedBuffer{buf: &ws.stderrBuf, max: maxStderrBytes}

	stdout := proc.Stdout()
	var closeStdoutOnce sync.Once
	ws.closeStdout = func() {
		closeStdoutOnce.Do(func() {
			if stdout != nil {
				_ = stdout.Close()
			}
		})
	}

	stderr := proc.Stderr()
	var closeStderrOnce sync.Once
	ws.closeStderr = func() {
		closeStderrOnce.Do(func() {
			if stderr != nil {
				_ = stderr.Close()
			}
		})
	}

	if stderr != nil {
		go func() {
			defer close(ws.stderrDone)
			defer ws.closeStderr()
			buf := make([]byte, 4096)
			for {
				n, rErr := stderr.Read(buf)
				if n > 0 {
					ws.stderrMu.Lock()
					_, _ = ws.stderrLimited.Write(buf[:n])
					ws.stderrMu.Unlock()
				}
				if rErr != nil {
					return
				}
			}
		}()
	} else {
		close(ws.stderrDone)
	}

	go func() {
		ws.waitCode, ws.waitErr = proc.Wait()
		ws.closedFlag.Store(true)
		close(ws.procWaitDone)
	}()

	go ws.readStdoutLoop(stdout)
	return ws, nil
}

func (ws *warmCodexAppServer) readStdoutLoop(stdout io.ReadCloser) {
	defer func() {
		ws.closedFlag.Store(true)
		close(ws.stdoutDone)
	}()
	if stdout == nil {
		return
	}
	defer ws.closeStdout()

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
			ws.bindMu.Lock()
			b := ws.binding
			if b != nil {
				b.reqWG.Add(1)
			}
			ws.bindMu.Unlock()
			if b == nil {
				ws.jw.mustReplyJSONRPCError(rawID, -32000, "no active turn bound")
				return
			}
			go func(binding *codexTurnBinding, rpcID json.RawMessage, m string, p map[string]any) {
				defer binding.reqWG.Done()
				handleCodexServerRequest(binding.runCtx, binding.req, binding.realCwd, ws.jw, rpcID, m, p)
			}(b, append(json.RawMessage(nil), rawID...), method, params)
			return
		}
		if hasMethod {
			ws.bindMu.Lock()
			b := ws.binding
			ws.bindMu.Unlock()
			if b == nil {
				return
			}
			var method string
			_ = json.Unmarshal(rawMethod, &method)
			var params map[string]any
			if p, ok := raw["params"]; ok {
				_ = json.Unmarshal(p, &params)
			}
			evs, inTok, outTok, done := b.streamState.parseNotification(method, params)
			b.recordTokens(inTok, outTok)
			for _, ev := range evs {
				b.emittedAny.Store(true)
				b.emit(ev)
			}
			if done != nil {
				select {
				case b.turnDoneCh <- *done:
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
			ws.respMu.Lock()
			ch := ws.respChans[idKey]
			ws.respMu.Unlock()
			if ch != nil {
				select {
				case ch <- obj:
				default:
				}
			}
		}
	})
}

func (ws *warmCodexAppServer) isDead() bool {
	if ws == nil || ws.closedFlag.Load() {
		return true
	}
	select {
	case <-ws.stdoutDone:
		return true
	case <-ws.procWaitDone:
		return true
	default:
		return false
	}
}

func (ws *warmCodexAppServer) resetStderr() {
	ws.stderrMu.Lock()
	ws.stderrBuf.Reset()
	ws.stderrMu.Unlock()
}

func (ws *warmCodexAppServer) stderrString() string {
	ws.stderrMu.Lock()
	defer ws.stderrMu.Unlock()
	return ws.stderrBuf.String()
}

func (ws *warmCodexAppServer) setBinding(b *codexTurnBinding) {
	ws.bindMu.Lock()
	prev := ws.binding
	ws.binding = b
	ws.bindMu.Unlock()
	if prev != nil && b == nil {
		prev.reqWG.Wait()
	}
}

func (ws *warmCodexAppServer) sendRPC(method string, params any) (string, <-chan map[string]any, error) {
	idNum := ws.nextRPCID.Add(1)
	idKey := strconv.FormatInt(idNum, 10)
	ch := make(chan map[string]any, 1)
	ws.respMu.Lock()
	ws.respChans[idKey] = ch
	ws.respMu.Unlock()
	if err := ws.jw.WriteJSON(map[string]any{
		"jsonrpc": "2.0",
		"id":      idNum,
		"method":  method,
		"params":  params,
	}); err != nil {
		ws.respMu.Lock()
		delete(ws.respChans, idKey)
		ws.respMu.Unlock()
		return "", nil, err
	}
	return idKey, ch, nil
}

func (ws *warmCodexAppServer) waitRPC(callCtx context.Context, idKey string, ch <-chan map[string]any) (map[string]any, error) {
	defer func() {
		ws.respMu.Lock()
		delete(ws.respChans, idKey)
		ws.respMu.Unlock()
	}()
	select {
	case resp, ok := <-ch:
		if !ok {
			return nil, fmt.Errorf("codex app-server closed before response")
		}
		return resp, nil
	case <-ws.stdoutDone:
		return nil, fmt.Errorf("codex app-server stdout closed before response")
	case <-callCtx.Done():
		return nil, callCtx.Err()
	}
}

func (ws *warmCodexAppServer) performInitialize(runCtx context.Context) error {
	initCtx, initCancel := context.WithTimeout(runCtx, interactiveRPCInitTimeout)
	defer initCancel()
	initID, initCh, err := ws.sendRPC("initialize", map[string]any{
		"clientInfo": map[string]any{
			"name":    "deskpeer",
			"version": "1.0",
		},
	})
	if err != nil {
		return err
	}
	initResp, err := ws.waitRPC(initCtx, initID, initCh)
	if err != nil {
		return err
	}
	if rpcErr := getMap(initResp, "error"); rpcErr != nil {
		_, msg := rpcErrorMessage(rpcErr)
		return fmt.Errorf("initialize error: %s", msg)
	}
	return ws.jw.WriteJSON(map[string]any{"jsonrpc": "2.0", "method": "initialized"})
}

func (ws *warmCodexAppServer) terminateAndDrain(terminateImmediately bool) (int, error) {
	if ws == nil {
		return 0, nil
	}
	ws.closedOnce.Do(func() {
		ws.closedFlag.Store(true)
		if ws.idleTimer != nil {
			ws.idleTimer.Stop()
		}
		ws.setBinding(nil)
		ws.jw.Close()
		if terminateImmediately {
			ws.proc.Terminate()
			<-ws.procWaitDone
		} else {
			timer := time.NewTimer(interactiveShutdownGrace)
			select {
			case <-ws.procWaitDone:
				timer.Stop()
			case <-timer.C:
				ws.proc.Terminate()
				<-ws.procWaitDone
			}
		}

		outDrain := time.NewTimer(250 * time.Millisecond)
		select {
		case <-ws.stdoutDone:
			outDrain.Stop()
		case <-outDrain.C:
			ws.closeStdout()
			<-ws.stdoutDone
		}

		errDrain := time.NewTimer(250 * time.Millisecond)
		select {
		case <-ws.stderrDone:
			errDrain.Stop()
		case <-errDrain.C:
			ws.closeStderr()
			<-ws.stderrDone
		}
	})
	<-ws.procWaitDone
	return ws.waitCode, ws.waitErr
}

func (r *Runner) effectiveWarmIdleTTL() time.Duration {
	if r == nil {
		return defaultWarmInteractiveIdleTTL
	}
	if r.warmIdleTTL < 0 {
		return 0
	}
	if r.warmIdleTTL > 0 {
		return r.warmIdleTTL
	}
	return defaultWarmInteractiveIdleTTL
}

func (r *Runner) effectiveWarmNow() time.Time {
	if r != nil && r.warmNow != nil {
		return r.warmNow()
	}
	return runnerWarmNowFunc()
}

// HasWarmSession reports whether Runner currently holds a live idle warm
// interactive session within its TTL window.
func (r *Runner) HasWarmSession() bool {
	if r == nil {
		return false
	}
	now := r.effectiveWarmNow()
	r.warmMu.Lock()
	ws := r.warmCodex
	valid := ws != nil && !ws.isDead() && now.Before(ws.expiresAt)
	r.warmMu.Unlock()
	return valid
}

// EvictWarmSessions immediately terminates and drains any cached idle warm
// interactive child process.
func (r *Runner) EvictWarmSessions() {
	if r == nil {
		return
	}
	r.warmMu.Lock()
	ws := r.warmCodex
	r.warmCodex = nil
	if ws != nil && ws.idleTimer != nil {
		ws.idleTimer.Stop()
	}
	r.warmMu.Unlock()
	if ws != nil {
		_, _ = ws.terminateAndDrain(true)
	}
}

func (r *Runner) popMatchingWarmCodex(wantKey warmCodexSessionKey) (*warmCodexAppServer, *warmCodexAppServer) {
	now := r.effectiveWarmNow()
	r.warmMu.Lock()
	ws := r.warmCodex
	r.warmCodex = nil
	if ws != nil && ws.idleTimer != nil {
		ws.idleTimer.Stop()
	}
	r.warmMu.Unlock()

	if ws == nil {
		return nil, nil
	}
	if ws.key == wantKey && !ws.isDead() && now.Before(ws.expiresAt) {
		ws.resetStderr()
		return ws, nil
	}
	return nil, ws
}

func (r *Runner) parkWarmCodex(ws *warmCodexAppServer) {
	if r == nil || ws == nil || ws.isDead() {
		if ws != nil {
			_, _ = ws.terminateAndDrain(true)
		}
		return
	}
	ttl := r.effectiveWarmIdleTTL()
	if ttl <= 0 {
		_, _ = ws.terminateAndDrain(false)
		return
	}

	r.mu.Lock()
	unavailable := r.closed || r.ptySess != nil
	r.mu.Unlock()
	if unavailable {
		_, _ = ws.terminateAndDrain(true)
		return
	}

	now := r.effectiveWarmNow()
	r.warmMu.Lock()
	prev := r.warmCodex
	if prev != nil && prev.idleTimer != nil {
		prev.idleTimer.Stop()
	}
	ws.expiresAt = now.Add(ttl)
	ws.idleTimer = time.AfterFunc(ttl, func() {
		r.warmMu.Lock()
		match := r.warmCodex == ws
		if match {
			r.warmCodex = nil
		}
		r.warmMu.Unlock()
		if match {
			_, _ = ws.terminateAndDrain(true)
		}
	})
	r.warmCodex = ws
	r.warmMu.Unlock()

	if prev != nil && prev != ws {
		_, _ = prev.terminateAndDrain(true)
	}

	// Double-check runner didn't close concurrently right after parking.
	r.mu.Lock()
	closedNow := r.closed || r.ptySess != nil
	r.mu.Unlock()
	if closedNow {
		r.EvictWarmSessions()
	}
}

func (r *Runner) acquireCodexAppServerForRun(
	ctx context.Context,
	req StreamRunRequest,
	absBin string,
	args []string,
	realCwd string,
	canonicalMode string,
	extraArgs []string,
) (ws *warmCodexAppServer, runCtx context.Context, releaseRun func(), wasWarm bool, execBin string, execArgs []string, err error) {
	execBin, execArgs, err = resolveLaunchTarget(runtime.GOOS, absBin, args, candidateSearchDirs())
	if err != nil {
		return nil, nil, nil, false, "", nil, err
	}
	wantKey := warmCodexSessionKey{
		agentID:       strings.ToLower(strings.TrimSpace(nonEmptyStr(req.Agent.ID, req.Agent.Kind))),
		realCwd:       realCwd,
		binaryPath:    execBin,
		canonicalMode: canonicalMode,
		extraArgsKey:  strings.Join(extraArgs, "\x00"),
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
		return nil, nil, nil, false, "", nil, ErrRunnerClosed
	}
	if r.activeRun != nil {
		r.mu.Unlock()
		r.startMu.Unlock()
		cancel()
		return nil, nil, nil, false, "", nil, ErrRunAlreadyActive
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
		return nil, nil, nil, false, "", nil, err
	}

	if len(req.OrchEnv) > 0 {
		// Never share warm codex app-server processes across Crew dispatches so
		// per-dispatch DESKPEER_ORCH_TOKEN credentials remain strictly isolated.
		ws, err = newWarmCodexAppServerWithOrchEnv(wantKey, execBin, execArgs, realCwd, req.OrchEnv)
		if err != nil {
			r.mu.Lock()
			if r.activeRun == runState {
				r.activeRun = nil
			}
			r.mu.Unlock()
			close(runState.done)
			r.startMu.Unlock()
			cancel()
			return nil, nil, nil, false, "", nil, err
		}
	} else {
		matchedWarm, staleWarm := r.popMatchingWarmCodex(wantKey)
		if staleWarm != nil {
			_, _ = staleWarm.terminateAndDrain(true)
		}
		if matchedWarm != nil {
			ws = matchedWarm
			wasWarm = true
		} else {
			ws, err = newWarmCodexAppServer(wantKey, execBin, execArgs, realCwd)
			if err != nil {
				r.mu.Lock()
				if r.activeRun == runState {
					r.activeRun = nil
				}
				r.mu.Unlock()
				close(runState.done)
				r.startMu.Unlock()
				cancel()
				return nil, nil, nil, false, "", nil, err
			}
		}
	}
	r.startMu.Unlock()

	var releaseOnce sync.Once
	releaseRun = func() {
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
	return ws, runCtx, releaseRun, wasWarm, execBin, execArgs, nil
}
