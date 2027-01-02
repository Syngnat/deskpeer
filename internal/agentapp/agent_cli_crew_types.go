package agentapp

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

const (
	defaultCrewMaxParallel        = 4
	defaultCrewWakeCoalesceWindow = 800 * time.Millisecond
	maxRetainedCrewRuns           = 24
	maxCrewTaskFailures           = 3
	maxOrchRPCBodyBytes           = 1024 * 1024
)

type crewTimer interface {
	Stop() bool
}

type crewClock interface {
	Now() time.Time
	AfterFunc(d time.Duration, f func()) crewTimer
}

type realCrewClock struct{}

func (realCrewClock) Now() time.Time { return time.Now() }

func (realCrewClock) AfterFunc(d time.Duration, f func()) crewTimer {
	return time.AfterFunc(d, f)
}

type crewRunStreamFn func(ctx context.Context, req agentcli.StreamRunRequest) (agentcli.StreamRunResult, error)

func defaultCrewRunStream(ctx context.Context, req agentcli.StreamRunRequest) (agentcli.StreamRunResult, error) {
	runner := agentcli.NewRunner()
	defer runner.Close()
	return runner.RunStream(ctx, req)
}

type crewCapabilityToken struct {
	tokenHex   string
	crewID     string
	role       string
	taskID     string
	dispatchID string
	revoked    bool
}

type crewMailOrigin struct {
	dispatchID string
	taskID     string
	kind       string
}

type crewTaskNode struct {
	data          protocol.AgentCrewTask
	everCompleted bool
}

type crewWorkerNode struct {
	data           protocol.AgentCrewWorker
	agent          agentcli.DetectedAgent
	runCwd         string
	conversationID string
	tokenHex       string
	bgTask         *managedAgentTask
	taskCtx        context.Context
	turnSeq        int
	turnCancel     context.CancelFunc
	doneReported   bool
	waitingReply   bool
	stopped        bool
	failureCounted bool
	pendingSteer   string
	steerInterrupt bool
	queuedFollowUp bool
}

type managedCrewRun struct {
	mgr *agentCrewManager
	id  string
	wg  sync.WaitGroup

	// mergeMu serializes integration worktree creation, multi-worker merge
	// checks, and applying integration changes back to realCwd. Lock order:
	// mergeMu -> mu (never acquire mergeMu while holding mu).
	mergeMu sync.Mutex

	mu                  sync.Mutex
	summary             protocol.AgentCrewRunSummary
	tasks               []*crewTaskNode
	taskByID            map[string]*crewTaskNode
	nextTaskSeq         int
	workers             []*crewWorkerNode
	workerByID          map[string]*crewWorkerNode
	nextWorkerSeq       int
	gates               []protocol.AgentCrewGate
	coordInbox          []agentcli.OrchMailItem
	coordEvents         []string
	workerInbox         map[string][]agentcli.OrchMailItem
	mailLookup          map[string]crewMailOrigin
	subscribers         map[*liveSession]struct{}
	ownerSessionID      string
	realCwd             string
	allowedRoots        []string
	allowedAgents       []agentcli.DetectedAgent
	autoRouteIdx        int
	coordAgent          agentcli.DetectedAgent
	coordMode           string
	coordModel          string
	coordEffort         string
	coordApprovalPolicy string
	coordToken          string
	coordTask           *managedAgentTask
	coordTaskCtx        context.Context
	coordRunning        bool
	coordTurnSeq        int
	coordCancel         context.CancelFunc
	pendingWake         bool
	pendingWakeReason   string
	coalesceTimer       crewTimer
	coalesceArmed       bool
	finishRequested     bool
	closed              bool
	ctx                 context.Context
	cancel              context.CancelFunc

	// testAfterWorkerBgTaskCreated is an optional unit-test hook invoked inside
	// startWorkerForTask right after taskMgr.CreateTask creates bgTask and before
	// committing under c.mu, allowing deterministic closed-race verification.
	testAfterWorkerBgTaskCreated func()
}

type agentCrewManager struct {
	agent          *agent
	mu             sync.Mutex
	crews          map[string]*managedCrewRun
	tokens         []*crewCapabilityToken
	ln             net.Listener
	srv            *http.Server
	rpcURL         string
	clock          crewClock
	coalesceWindow time.Duration
	runStreamFn    crewRunStreamFn
	closed         bool
}

func newAgentCrewManager(a *agent) *agentCrewManager {
	return &agentCrewManager{
		agent:          a,
		crews:          make(map[string]*managedCrewRun),
		clock:          realCrewClock{},
		coalesceWindow: defaultCrewWakeCoalesceWindow,
		runStreamFn:    defaultCrewRunStream,
	}
}

func (a *agent) ensureAgentCrewManager() *agentCrewManager {
	if a == nil {
		return nil
	}
	a.crewMu.Lock()
	defer a.crewMu.Unlock()
	if a.crews == nil {
		a.crews = newAgentCrewManager(a)
	}
	return a.crews
}

func (a *agent) shutdownAgentCrewManager() {
	if a == nil {
		return
	}
	a.crewMu.Lock()
	mgr := a.crews
	a.crews = nil
	a.crewMu.Unlock()
	if mgr != nil {
		mgr.Shutdown()
	}
}

func (m *agentCrewManager) nowUnix() int64 {
	return m.clock.Now().UTC().Unix()
}

func (m *agentCrewManager) ensureLoopbackServer() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return "", errors.New("crew manager is closed")
	}
	if m.rpcURL != "" && m.ln != nil {
		return m.rpcURL, nil
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("listen loopback crew RPC: %w", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/orch", m.serveOrchRPC)
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	m.ln = ln
	m.srv = srv
	m.rpcURL = "http://" + ln.Addr().String() + "/orch"
	go func() {
		_ = srv.Serve(ln)
	}()
	return m.rpcURL, nil
}

func (m *agentCrewManager) mintCapabilityToken(crewID, role, taskID, dispatchID string) (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate crew capability token: %w", err)
	}
	tokHex := hex.EncodeToString(raw[:])
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return "", errors.New("crew manager is closed")
	}
	m.tokens = append(m.tokens, &crewCapabilityToken{
		tokenHex:   tokHex,
		crewID:     crewID,
		role:       role,
		taskID:     taskID,
		dispatchID: dispatchID,
	})
	return tokHex, nil
}

func (m *agentCrewManager) verifyCapabilityToken(presented string) (crewCapabilityToken, bool) {
	clean := strings.TrimSpace(presented)
	if len(clean) != 64 {
		return crewCapabilityToken{}, false
	}
	candBytes := []byte(clean)
	m.mu.Lock()
	defer m.mu.Unlock()
	var matched crewCapabilityToken
	found := false
	for _, entry := range m.tokens {
		if entry == nil || len(entry.tokenHex) != len(candBytes) {
			continue
		}
		eq := subtle.ConstantTimeCompare([]byte(entry.tokenHex), candBytes) == 1
		if eq && !entry.revoked {
			matched = *entry
			found = true
		}
	}
	return matched, found
}

func (m *agentCrewManager) revokeCrewTokens(crewID, dispatchID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	keep := m.tokens[:0]
	for _, tok := range m.tokens {
		if tok == nil {
			continue
		}
		if tok.crewID == crewID && (dispatchID == "" || tok.dispatchID == dispatchID) {
			tok.revoked = true
			continue
		}
		if !tok.revoked {
			keep = append(keep, tok)
		}
	}
	m.tokens = keep
}

func (m *agentCrewManager) resolveOrchBinaryPath() string {
	if m != nil && m.agent != nil && m.agent.orchBinFn != nil {
		if custom := strings.TrimSpace(m.agent.orchBinFn()); custom != "" {
			return custom
		}
	}
	return resolveHostOrchExecutable(runtime.GOOS, os.Executable)
}

func resolveHostOrchExecutable(goos string, exeFn func() (string, error)) string {
	if exeFn == nil {
		return "deskpeer-agent"
	}
	exe, err := exeFn()
	if err != nil || strings.TrimSpace(exe) == "" {
		return "deskpeer-agent"
	}
	if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil && strings.TrimSpace(resolved) != "" {
		exe = resolved
	}
	base := strings.ToLower(filepath.Base(exe))
	if base == "deskpeer" || base == "deskpeer.exe" {
		siblingName := "deskpeer-agent"
		if goos == "windows" {
			siblingName = "deskpeer-agent.exe"
		}
		sibling := filepath.Join(filepath.Dir(exe), siblingName)
		if info, sErr := os.Stat(sibling); sErr == nil && info.Mode().IsRegular() {
			return sibling
		}
	}
	return exe
}

func preambleOrchBinHint(orchBin string) string {
	trimmed := strings.TrimSpace(orchBin)
	if trimmed == "" {
		return ""
	}
	if runtime.GOOS == "windows" {
		return filepath.ToSlash(trimmed)
	}
	return trimmed
}

func (m *agentCrewManager) Get(crewID string) (*managedCrewRun, bool) {
	if m == nil || strings.TrimSpace(crewID) == "" {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.crews[strings.TrimSpace(crewID)]
	return c, ok
}

func (m *agentCrewManager) registerCrew(c *managedCrewRun) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return errors.New("crew manager is closed")
	}
	if len(m.crews) >= maxRetainedCrewRuns {
		var oldestID string
		var oldestAt int64
		for id, cur := range m.crews {
			cur.mu.Lock()
			term := isTerminalCrewStatus(cur.summary.Status)
			ts := cur.summary.UpdatedAt
			cur.mu.Unlock()
			if term && (oldestID == "" || ts < oldestAt) {
				oldestID = id
				oldestAt = ts
			}
		}
		if oldestID != "" {
			delete(m.crews, oldestID)
		}
	}
	m.crews[c.id] = c
	return nil
}

func isTerminalCrewStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case protocol.AgentCrewStatusApplied,
		protocol.AgentCrewStatusFailed,
		protocol.AgentCrewStatusCancelled:
		return true
	default:
		return false
	}
}

func (m *agentCrewManager) ListSummaries(cwdFilter string) []protocol.AgentCrewRunSummary {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	runs := make([]*managedCrewRun, 0, len(m.crews))
	for _, c := range m.crews {
		runs = append(runs, c)
	}
	m.mu.Unlock()

	filter := strings.TrimSpace(cwdFilter)
	out := make([]protocol.AgentCrewRunSummary, 0, len(runs))
	for _, c := range runs {
		c.mu.Lock()
		snap := c.snapshotLocked()
		realCwd := c.realCwd
		c.mu.Unlock()
		if filter != "" && !agentPathsEqual(snap.Cwd, filter) && !agentPathsEqual(realCwd, filter) {
			continue
		}
		out = append(out, snap)
	}
	sort.Slice(out, func(i, j int) bool {
		ti := isTerminalCrewStatus(out[i].Status)
		tj := isTerminalCrewStatus(out[j].Status)
		if ti != tj {
			return !ti
		}
		return out[i].UpdatedAt > out[j].UpdatedAt
	})
	if len(out) > protocol.AgentMaxCrewSummaryItems {
		out = out[:protocol.AgentMaxCrewSummaryItems]
	}
	return out
}

func (m *agentCrewManager) Shutdown() {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.closed = true
	srv := m.srv
	ln := m.ln
	m.srv = nil
	m.ln = nil
	m.rpcURL = ""
	runs := make([]*managedCrewRun, 0, len(m.crews))
	for _, c := range m.crews {
		runs = append(runs, c)
	}
	m.tokens = nil
	m.mu.Unlock()

	for _, c := range runs {
		c.forceCancelInternal("Host shutting down.", false)
	}
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = srv.Shutdown(ctx)
		cancel()
	}
	if ln != nil {
		_ = ln.Close()
	}
	for _, c := range runs {
		c.wg.Wait()
	}
}
