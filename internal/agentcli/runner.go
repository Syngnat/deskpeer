package agentcli

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/terminal"
)

const (
	maxStreamLineBytes = 4 * 1024 * 1024
	maxStderrBytes     = 8 * 1024
)

var (
	ErrRunnerClosed        = errors.New("agent runner is closed")
	ErrRunAlreadyActive    = errors.New("an agent run is already in progress")
	ErrPTYNotActive        = errors.New("agent PTY is not active")
	ErrNoActiveConsoleUser = errors.New("refusing to run Agent CLI as SYSTEM: no active interactive Windows user session")
)

// StreamRunRequest configures a single non-interactive streaming Agent CLI run.
type StreamRunRequest struct {
	RunID           string
	Agent           DetectedAgent
	Cwd             string
	AllowedRoots    []string
	HomeDir         string
	Prompt          string
	ConversationID  string
	Mode            string
	Model           string
	ReasoningEffort string
	Attachments     []StagedAttachment
	OnEvent         func(protocol.AgentStreamEvent)
	// OnApproval, when non-nil, enables bidirectional interactive CLI stream
	// protocols (agy acp, claude stream-json stdio permission prompt, codex
	// app-server) so live tool permission requests pause and prompt the user.
	OnApproval func(ctx context.Context, req protocol.AgentApprovalRequest) (decision, optionID string, err error)
	// OnQuestion, when non-nil, enables interactive mid-turn AI question /
	// multiple-choice prompts (agy ask_question elicitation, claude
	// AskUserQuestion, codex request_user_input) to render in the chat stream.
	OnQuestion func(ctx context.Context, req protocol.AgentQuestionRequest) (answers []protocol.AgentQuestionAnswerItem, cancelled bool, err error)
	// OnPTYClosed, when non-nil, is invoked right as RunStream tears down an
	// active restricted PTY after pre-flight validation succeeds.
	OnPTYClosed func()
}

// StreamRunResult summarizes a completed or cancelled streaming Agent CLI run.
type StreamRunResult struct {
	ConversationID          string
	ConfirmedConversationID bool
	ExitCode                int
	Cancelled               bool
	DurationMs              int64
}

// PTYOpenRequest configures a restricted PTY launch for a whitelisted Agent CLI.
type PTYOpenRequest struct {
	Agent           DetectedAgent
	Cwd             string
	AllowedRoots    []string
	HomeDir         string
	ConversationID  string
	Mode            string
	Model           string
	ReasoningEffort string
	Cols            int
	Rows            int
}

type streamProcess interface {
	Stdin() io.WriteCloser
	Stdout() io.ReadCloser
	Stderr() io.ReadCloser
	Wait() (int, error)
	Terminate()
}

type activeRunState struct {
	runID  string
	cancel context.CancelFunc
	done   chan struct{}
}

// Runner manages the mutually exclusive lifecycle of one active stream run OR
// one active restricted Agent PTY inside a single remote Agent CLI session.
type Runner struct {
	startMu   sync.Mutex
	mu        sync.Mutex
	closed    bool
	activeRun *activeRunState
	ptySess   *terminal.Session
}

// NewRunner creates a Runner for one remote session.
func NewRunner() *Runner {
	return &Runner{}
}

// RunStream validates the agent and workspace directory, executes the built-in
// or custom Agent CLI directly without any shell, parses NDJSON/text output
// into normalized AgentStreamEvent chunks, and waits until completion or cancel.
func (r *Runner) RunStream(ctx context.Context, req StreamRunRequest) (StreamRunResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if !req.Agent.Enabled || !req.Agent.Available {
		return StreamRunResult{}, ErrAgentNotAllowed
	}
	realCwd, err := ValidateWorkspaceDir(req.Cwd, req.AllowedRoots)
	if err != nil {
		return StreamRunResult{}, err
	}
	adapter, err := AdapterFor(req.Agent)
	if err != nil {
		return StreamRunResult{}, err
	}
	if !adapter.SupportsStream() {
		return StreamRunResult{}, ErrStreamNotSupported
	}
	needInteractive := req.OnApproval != nil || req.OnQuestion != nil
	ensureAgentCapabilitiesForRequest(ctx, &req.Agent, req.ReasoningEffort, needInteractive)
	if strings.TrimSpace(req.Model) != "" || strings.TrimSpace(req.ReasoningEffort) != "" {
		EnsureAgentModels(ctx, &req.Agent, req.HomeDir)
	}
	if shouldUseInteractiveStream(req) {
		res, iErr := r.launchInteractiveStream(ctx, req, realCwd)
		if !errors.Is(iErr, errInteractiveFallback) {
			return res, iErr
		}
	}
	absBin, args, err := adapter.BuildStreamCmd(req.Agent, CommandRequest{
		Cwd:             realCwd,
		Prompt:          req.Prompt,
		ConversationID:  req.ConversationID,
		Mode:            req.Mode,
		Model:           req.Model,
		ReasoningEffort: req.ReasoningEffort,
		Attachments:     req.Attachments,
	})
	if err != nil {
		return StreamRunResult{}, err
	}
	execBin, execArgs, err := resolveLaunchTarget(runtime.GOOS, absBin, args, candidateSearchDirs())
	if err != nil {
		return StreamRunResult{}, err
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
		return StreamRunResult{}, ErrRunnerClosed
	}
	if r.activeRun != nil {
		r.mu.Unlock()
		r.startMu.Unlock()
		cancel()
		return StreamRunResult{}, ErrRunAlreadyActive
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
		return StreamRunResult{}, err
	}

	proc, err := startStreamProcess(execBin, execArgs, realCwd, enrichedEnv())
	if err != nil {
		r.mu.Lock()
		if r.activeRun == runState {
			r.activeRun = nil
		}
		r.mu.Unlock()
		close(runState.done)
		r.startMu.Unlock()
		cancel()
		return StreamRunResult{}, err
	}
	r.startMu.Unlock()

	defer func() {
		cancel()
		r.mu.Lock()
		if r.activeRun == runState {
			r.activeRun = nil
		}
		r.mu.Unlock()
		close(runState.done)
	}()

	startedAt := time.Now()
	emit := func(ev protocol.AgentStreamEvent) {
		if req.OnEvent == nil {
			return
		}
		for _, chunk := range SplitStreamEvent(ev, safeEventChunkBytes) {
			req.OnEvent(chunk)
		}
	}

	stopTermWatch := make(chan struct{})
	termWatchDone := make(chan struct{})
	go func() {
		defer close(termWatchDone)
		select {
		case <-runCtx.Done():
			proc.Terminate()
		case <-stopTermWatch:
		}
	}()

	parser := NewStreamParser(req.Agent.Kind)
	if strings.TrimSpace(req.ConversationID) != "" {
		parser.seedConversationID(req.ConversationID)
	}

	var stderrBuf bytes.Buffer
	stderrLimited := &limitedBuffer{buf: &stderrBuf, max: maxStderrBytes}
	var ioWG sync.WaitGroup

	stdout := proc.Stdout()
	stderr := proc.Stderr()
	var closeStdoutOnce, closeStderrOnce sync.Once
	closeStdout := func() {
		closeStdoutOnce.Do(func() {
			if stdout != nil {
				_ = stdout.Close()
			}
		})
	}
	closeStderr := func() {
		closeStderrOnce.Do(func() {
			if stderr != nil {
				_ = stderr.Close()
			}
		})
	}

	if stderr != nil {
		ioWG.Add(1)
		go func() {
			defer ioWG.Done()
			defer closeStderr()
			_, _ = io.Copy(stderrLimited, stderr)
		}()
	}

	if stdout != nil {
		ioWG.Add(1)
		go func() {
			defer ioWG.Done()
			defer closeStdout()
			readStreamLines(stdout, maxStreamLineBytes, func(line string, truncated bool) {
				for _, ev := range parser.ParseLineWithMeta(line, truncated) {
					emit(ev)
				}
			})
		}()
	}

	ioDone := make(chan struct{})
	go func() {
		ioWG.Wait()
		close(ioDone)
	}()

	// Wait for the child process to exit first (explicit os.Pipe FDs stay open
	// until drained, so buffered stdout is never truncated), then allow a brief
	// drain grace window so detached setsid/setpgid grandchildren holding pipe
	// FDs cannot wedge RunStream indefinitely after exit or cancellation.
	exitCode, waitErr := proc.Wait()
	close(stopTermWatch)
	<-termWatchDone

	drainGrace := 1500 * time.Millisecond
	if runCtx.Err() != nil {
		drainGrace = 250 * time.Millisecond
	}
	graceTimer := time.NewTimer(drainGrace)
	select {
	case <-ioDone:
		graceTimer.Stop()
	case <-graceTimer.C:
		closeStdout()
		closeStderr()
		<-ioDone
	}

	durMs := time.Since(startedAt).Milliseconds()
	cancelled := runCtx.Err() != nil
	confirmedConvID := parser.ConfirmedConversationID() || (!cancelled && exitCode == 0 && waitErr == nil && parser.ConversationID() != "")
	convID := ""
	if confirmedConvID {
		convID = parser.ConversationID()
	}

	if !parser.SawTurnDone() {
		if cancelled {
			emit(protocol.AgentStreamEvent{
				Kind:           protocol.AgentEventTurnDone,
				ConversationID: convID,
				Status:         "cancelled",
				DurationMs:     durMs,
				ExitCode:       exitCode,
			})
		} else if exitCode != 0 || waitErr != nil {
			stderrStr := strings.TrimSpace(stderrBuf.String())
			priorErr := parser.LastError()
			errMsg := priorErr
			if stderrStr != "" {
				errMsg = formatStderrFailure(stderrStr, exitCode, waitErr)
			} else if errMsg == "" {
				if notice := strings.TrimSpace(parser.LastNotice()); notice != "" {
					errMsg = notice
				} else {
					errMsg = formatStderrFailure("", exitCode, waitErr)
				}
			}
			if priorErr == "" || (stderrStr != "" && errMsg != priorErr) {
				emit(protocol.AgentStreamEvent{
					Kind:     protocol.AgentEventError,
					Error:    errMsg,
					ExitCode: exitCode,
				})
			}
			emit(protocol.AgentStreamEvent{
				Kind:           protocol.AgentEventTurnDone,
				ConversationID: convID,
				DurationMs:     durMs,
				ExitCode:       exitCode,
				Error:          errMsg,
			})
		} else {
			if stderrText := strings.TrimSpace(stderrBuf.String()); stderrText != "" {
				emit(protocol.AgentStreamEvent{
					Kind:   protocol.AgentEventStatus,
					Status: truncateStderr(stderrText),
				})
			}
			emit(protocol.AgentStreamEvent{
				Kind:           protocol.AgentEventTurnDone,
				ConversationID: convID,
				DurationMs:     durMs,
				ExitCode:       0,
			})
		}
	}

	return StreamRunResult{
		ConversationID:          convID,
		ConfirmedConversationID: confirmedConvID,
		ExitCode:                exitCode,
		Cancelled:               cancelled,
		DurationMs:              durMs,
	}, nil
}

// Cancel cancels the currently running stream invocation (if runID is empty or
// matches the active runID). It returns true if a run was signaled to stop.
func (r *Runner) Cancel(runID string) bool {
	r.mu.Lock()
	active := r.activeRun
	r.mu.Unlock()
	if active == nil {
		return false
	}
	trimmed := strings.TrimSpace(runID)
	if trimmed != "" && active.runID != "" && active.runID != trimmed {
		return false
	}
	active.cancel()
	return true
}

// OpenPTY cancels any active stream run, closes any prior PTY, validates the
// agent and workspace, and spawns a restricted PTY running ONLY the whitelisted
// Agent CLI binary (DisableShellFallback: true).
func (r *Runner) OpenPTY(req PTYOpenRequest) (*terminal.Session, error) {
	if !req.Agent.Enabled || !req.Agent.Available {
		return nil, ErrAgentNotAllowed
	}
	realCwd, err := ValidateWorkspaceDir(req.Cwd, req.AllowedRoots)
	if err != nil {
		return nil, err
	}
	adapter, err := AdapterFor(req.Agent)
	if err != nil {
		return nil, err
	}
	if !adapter.SupportsPTY() {
		return nil, ErrPTYNotSupported
	}
	ensureAgentCapabilitiesForRequest(context.Background(), &req.Agent, req.ReasoningEffort, false)
	if strings.TrimSpace(req.Model) != "" || strings.TrimSpace(req.ReasoningEffort) != "" {
		EnsureAgentModels(context.Background(), &req.Agent, req.HomeDir)
	}
	absBin, args, err := adapter.BuildPTYCmd(req.Agent, CommandRequest{
		Cwd:             realCwd,
		ConversationID:  req.ConversationID,
		Mode:            req.Mode,
		Model:           req.Model,
		ReasoningEffort: req.ReasoningEffort,
	})
	if err != nil {
		return nil, err
	}
	execBin, execArgs, err := resolveLaunchTarget(runtime.GOOS, absBin, args, candidateSearchDirs())
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(req.Agent.Kind, KindAgy) && strings.TrimSpace(req.ConversationID) != "" {
		_ = ensureAgyConversationImportedForActiveUser(req.HomeDir, req.ConversationID)
	}

	// Serialize start/transition so a concurrent RunStream cannot interleave
	// while OpenPTY cancels a prior run and spawns the restricted PTY.
	r.startMu.Lock()
	defer r.startMu.Unlock()

	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil, ErrRunnerClosed
	}
	active := r.activeRun
	oldPTY := r.ptySess
	r.ptySess = nil
	r.mu.Unlock()

	if active != nil {
		active.cancel()
		select {
		case <-active.done:
		case <-time.After(2 * time.Second):
			return nil, ErrRunAlreadyActive
		}
	}
	if oldPTY != nil {
		_ = oldPTY.Close()
	}

	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil, ErrRunnerClosed
	}
	if r.activeRun != nil {
		r.mu.Unlock()
		return nil, ErrRunAlreadyActive
	}
	r.mu.Unlock()

	cols, rows := protocol.ClampTerminalSize(req.Cols, req.Rows)
	sess, err := startRestrictedPTY(execBin, execArgs, realCwd, cols, rows, extraPATHOverlay())
	if err != nil {
		return nil, err
	}

	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		_ = sess.Close()
		return nil, ErrRunnerClosed
	}
	if r.activeRun != nil {
		r.mu.Unlock()
		_ = sess.Close()
		return nil, ErrRunAlreadyActive
	}
	if r.ptySess != nil {
		prev := r.ptySess
		r.ptySess = sess
		r.mu.Unlock()
		_ = prev.Close()
		return sess, nil
	}
	r.ptySess = sess
	r.mu.Unlock()
	return sess, nil
}

// WritePTY writes raw keyboard/paste bytes to the active restricted PTY.
func (r *Runner) WritePTY(data []byte) error {
	r.mu.Lock()
	sess := r.ptySess
	r.mu.Unlock()
	if sess == nil {
		return ErrPTYNotActive
	}
	_, err := sess.Write(data)
	return err
}

// ResizePTY updates the active restricted PTY dimensions.
func (r *Runner) ResizePTY(cols, rows int) error {
	r.mu.Lock()
	sess := r.ptySess
	r.mu.Unlock()
	if sess == nil {
		return ErrPTYNotActive
	}
	cols, rows = protocol.ClampTerminalSize(cols, rows)
	return sess.Resize(cols, rows)
}

// ClosePTY closes the active restricted PTY, if any.
func (r *Runner) ClosePTY() error {
	r.mu.Lock()
	sess := r.ptySess
	r.ptySess = nil
	r.mu.Unlock()
	if sess == nil {
		return nil
	}
	return sess.Close()
}

// IsActivePTY reports whether sess is still the runner's currently active PTY.
func (r *Runner) IsActivePTY(sess *terminal.Session) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return sess != nil && r.ptySess == sess
}

// ClearPTYIf clears the stored PTY reference only when it still matches sess,
// returning true iff sess was the active PTY (preventing stale pty_exit frames
// after a PTY restart).
func (r *Runner) ClearPTYIf(sess *terminal.Session) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ptySess == sess {
		r.ptySess = nil
		return true
	}
	return false
}

// Close terminates any running stream process and closes any active PTY.
func (r *Runner) Close() error {
	r.mu.Lock()
	r.closed = true
	active := r.activeRun
	sess := r.ptySess
	r.ptySess = nil
	r.mu.Unlock()

	if active != nil {
		active.cancel()
	}
	var err error
	if sess != nil {
		err = sess.Close()
	}
	if active != nil {
		select {
		case <-active.done:
		case <-time.After(2 * time.Second):
		}
	}
	return err
}

func readStreamLines(r io.Reader, maxLineBytes int, onLine func(string, bool)) {
	br := bufio.NewReaderSize(r, 64*1024)
	var partial bytes.Buffer
	truncated := false
	for {
		chunk, isPrefix, err := br.ReadLine()
		if len(chunk) > 0 {
			if partial.Len()+len(chunk) <= maxLineBytes {
				partial.Write(chunk)
			} else {
				truncated = true
				if partial.Len() < maxLineBytes {
					partial.Write(chunk[:maxLineBytes-partial.Len()])
				}
			}
		}
		if !isPrefix && (len(chunk) > 0 || partial.Len() > 0 || err == nil) {
			onLine(partial.String(), truncated)
			partial.Reset()
			truncated = false
		}
		if err != nil {
			if partial.Len() > 0 {
				onLine(partial.String(), truncated)
				partial.Reset()
			}
			return
		}
	}
}

func formatStderrFailure(stderr string, exitCode int, waitErr error) string {
	cleaned := stripANSISequences(stderr)
	if agyMsg := parseAgyErrorLine(cleaned); agyMsg != "" {
		return agyMsg
	}
	trimmed := truncateStderr(cleaned)
	if trimmed != "" {
		return fmt.Sprintf("agent exited with code %d: %s", exitCode, trimmed)
	}
	if waitErr != nil {
		return fmt.Sprintf("agent exited with code %d: %v", exitCode, waitErr)
	}
	return fmt.Sprintf("agent exited with code %d", exitCode)
}

func stripANSISequences(raw string) string {
	if !strings.ContainsRune(raw, '\x1b') {
		return raw
	}
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\x1b' {
			b.WriteByte(raw[i])
			continue
		}
		if i+1 < len(raw) && raw[i+1] == '[' {
			i += 2
			for i < len(raw) && (raw[i] < 0x40 || raw[i] > 0x7e) {
				i++
			}
			continue
		}
		if i+1 < len(raw) && raw[i+1] == ']' {
			i += 2
			for i < len(raw) {
				if raw[i] == '\x07' {
					break
				}
				if raw[i] == '\x1b' && i+1 < len(raw) && raw[i+1] == '\\' {
					i++
					break
				}
				i++
			}
			continue
		}
	}
	return b.String()
}

func truncateStderr(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) > 1024 {
		return trimmed[:1024] + " ... (truncated)"
	}
	return trimmed
}

func ensureUTF8LocaleEnv(env []string) []string {
	if runtime.GOOS == "windows" {
		return env
	}
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		switch strings.ToUpper(strings.TrimSpace(k)) {
		case "LC_ALL", "LC_CTYPE", "LANG":
			upperVal := strings.ToUpper(v)
			if strings.Contains(upperVal, "UTF-8") || strings.Contains(upperVal, "UTF8") {
				return env
			}
		}
	}
	return append(env, "LC_CTYPE=UTF-8")
}

func mergePathIntoEnv(base []string, extraDirs []string) []string {
	var existingPath string
	for _, kv := range base {
		k, v, ok := strings.Cut(kv, "=")
		if ok && strings.EqualFold(k, "PATH") {
			existingPath = v
			break
		}
	}
	var raw []string
	if strings.TrimSpace(existingPath) != "" {
		raw = append(raw, filepath.SplitList(existingPath)...)
	}
	raw = append(raw, extraDirs...)
	seen := make(map[string]struct{}, len(raw))
	dirs := make([]string, 0, len(raw))
	for _, d := range raw {
		trimmed := strings.TrimSpace(d)
		if trimmed == "" {
			continue
		}
		cleaned := filepath.Clean(trimmed)
		key := pathDedupKey(cleaned)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		dirs = append(dirs, cleaned)
	}
	joinedPath := strings.Join(dirs, string(filepath.ListSeparator))
	out := make([]string, 0, len(base)+1)
	replacedPath := false
	for _, kv := range base {
		k, _, ok := strings.Cut(kv, "=")
		if ok && strings.EqualFold(k, "PATH") {
			if !replacedPath {
				out = append(out, "PATH="+joinedPath)
				replacedPath = true
			}
			continue
		}
		out = append(out, kv)
	}
	if !replacedPath && joinedPath != "" {
		out = append(out, "PATH="+joinedPath)
	}
	return out
}

func enrichedEnv() []string {
	return ensureUTF8LocaleEnv(mergePathIntoEnv(terminal.SanitizeChildEnv(os.Environ()), candidateSearchDirs()))
}

func extraPATHOverlay() []string {
	dirs := candidateSearchDirs()
	if len(dirs) == 0 {
		return nil
	}
	return []string{"PATH=" + strings.Join(dirs, string(filepath.ListSeparator))}
}
