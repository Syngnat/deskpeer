package agentapp

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

type virtualCrewTimerEntry struct {
	id       uint64
	deadline time.Time
	fn       func()
	stopped  bool
}

type virtualCrewClock struct {
	mu     sync.Mutex
	now    time.Time
	nextID uint64
	timers []*virtualCrewTimerEntry
}

func newVirtualCrewClock(start time.Time) *virtualCrewClock {
	return &virtualCrewClock{now: start}
}

func (vc *virtualCrewClock) Now() time.Time {
	vc.mu.Lock()
	defer vc.mu.Unlock()
	return vc.now
}

type virtualTimerHandle struct {
	clock *virtualCrewClock
	entry *virtualCrewTimerEntry
}

func (h virtualTimerHandle) Stop() bool {
	h.clock.mu.Lock()
	defer h.clock.mu.Unlock()
	if h.entry.stopped {
		return false
	}
	h.entry.stopped = true
	return true
}

func (vc *virtualCrewClock) AfterFunc(d time.Duration, f func()) crewTimer {
	vc.mu.Lock()
	vc.nextID++
	entry := &virtualCrewTimerEntry{
		id:       vc.nextID,
		deadline: vc.now.Add(d),
		fn:       f,
	}
	vc.timers = append(vc.timers, entry)
	vc.mu.Unlock()
	return virtualTimerHandle{clock: vc, entry: entry}
}

func (vc *virtualCrewClock) Advance(d time.Duration) {
	vc.mu.Lock()
	target := vc.now.Add(d)
	vc.mu.Unlock()

	for {
		vc.mu.Lock()
		sort.Slice(vc.timers, func(i, j int) bool {
			return vc.timers[i].deadline.Before(vc.timers[j].deadline)
		})
		var fire *virtualCrewTimerEntry
		keep := vc.timers[:0]
		for _, t := range vc.timers {
			if t.stopped {
				continue
			}
			if fire == nil && !t.deadline.After(target) {
				fire = t
				continue
			}
			keep = append(keep, t)
		}
		vc.timers = keep
		if fire == nil {
			vc.now = target
			vc.mu.Unlock()
			return
		}
		if fire.deadline.After(vc.now) {
			vc.now = fire.deadline
		}
		vc.mu.Unlock()
		fire.fn()
	}
}

func newTestCrewHarness(
	t *testing.T,
	wsDir string,
	agents []agentcli.DetectedAgent,
	clock crewClock,
	streamFn crewRunStreamFn,
) (*agent, *liveSession, func() []protocol.AgentMessage, <-chan struct{}) {
	t.Helper()
	cfgDir := t.TempDir()
	policyPath := filepath.Join(cfgDir, "agent-cli-policy.json")
	histPath := filepath.Join(cfgDir, "agent-cli-sessions.json")
	var polAgents []agentcli.AgentConfig
	for _, a := range agents {
		polAgents = append(polAgents, agentcli.AgentConfig{ID: a.ID, Kind: a.Kind, Enabled: true})
	}
	if err := agentcli.SavePolicy(policyPath, agentcli.Policy{
		Version:            agentcli.PolicyVersion,
		Enabled:            true,
		AllowExternalGuest: true,
		AllowedRoots:       []string{wsDir},
		Agents:             polAgents,
	}); err != nil {
		t.Fatal(err)
	}
	ag := &agent{
		agentPolicyPath:  policyPath,
		agentHistoryPath: histPath,
		agentNativeHome:  cfgDir,
		orchBinFn:        func() string { return "/mock/deskpeer-agent" },
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return append([]agentcli.DetectedAgent(nil), agents...)
		},
	}
	cm := ag.ensureAgentCrewManager()
	if clock != nil {
		cm.clock = clock
	}
	if streamFn != nil {
		cm.runStreamFn = streamFn
	}
	t.Cleanup(ag.shutdownAgentTaskManager)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	var sentMu sync.Mutex
	var sent []protocol.AgentMessage
	sentNotify := make(chan struct{}, 1)
	ls := &liveSession{
		agent:        ag,
		id:           "sess-owner-" + protocol.NewID()[:6],
		controllerID: "ctrl-owner",
		trusted:      true,
		headless:     true,
		agentOnly:    true,
		permissions:  protocol.AgentOnlyPermissions(),
		ctx:          ctx,
		cancel:       cancel,
		done:         make(chan struct{}),
		agentSendTestFn: func(m protocol.AgentMessage) {
			sentMu.Lock()
			sent = append(sent, m)
			sentMu.Unlock()
			select {
			case sentNotify <- struct{}{}:
			default:
			}
		},
	}
	getSent := func() []protocol.AgentMessage {
		sentMu.Lock()
		defer sentMu.Unlock()
		return append([]protocol.AgentMessage(nil), sent...)
	}
	return ag, ls, getSent, sentNotify
}

func runOrchCLIInProcess(envMap map[string]string, args ...string) (int, string, string) {
	env := make([]string, 0, len(envMap))
	for k, v := range envMap {
		env = append(env, k+"="+v)
	}
	var outBuf, errBuf bytes.Buffer
	code := agentcli.RunOrchSubcommand(args, env, &outBuf, &errBuf)
	return code, outBuf.String(), errBuf.String()
}

func TestAgentCrewOwnerOnlyBoundaryAndCatalogSupport(t *testing.T) {
	wsDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	agents := []agentcli.DetectedAgent{{
		ID: "codex", Name: "Codex", Kind: agentcli.KindCodex, BinaryPath: os.Args[0],
		Enabled: true, Available: true, SupportsStream: true,
	}}
	ag, ownerSess, getOwnerMsgs, _ := newTestCrewHarness(t, wsDir, agents, nil, func(_ context.Context, _ agentcli.StreamRunRequest) (agentcli.StreamRunResult, error) {
		return agentcli.StreamRunResult{ConversationID: "conv-owner-1"}, nil
	})

	var guestMsgs []protocol.AgentMessage
	var guestMu sync.Mutex
	guestSess := &liveSession{
		agent:        ag,
		id:           "sess-guest",
		controllerID: "guest-ext",
		trusted:      false,
		headless:     true,
		agentOnly:    true,
		permissions:  protocol.AgentOnlyPermissions(),
		ctx:          ownerSess.ctx,
		done:         make(chan struct{}),
		agentSendTestFn: func(m protocol.AgentMessage) {
			guestMu.Lock()
			guestMsgs = append(guestMsgs, m)
			guestMu.Unlock()
		},
	}

	for _, m := range []protocol.AgentMessage{
		{Type: protocol.AgentMsgCrewStart, RequestID: "g1", AgentID: "codex", Cwd: wsDir, Prompt: "Build"},
		{Type: protocol.AgentMsgCrewAction, RequestID: "g2", CrewID: "crew-1", CrewAction: protocol.AgentCrewActionCancel},
		{Type: protocol.AgentMsgCrewSend, RequestID: "g3", CrewID: "crew-1", Prompt: "hi"},
		{Type: protocol.AgentMsgCrewGateResolve, RequestID: "g4", CrewID: "crew-1", GateID: "gate-1", Message: "yes"},
	} {
		raw, _ := protocol.MarshalAgentMessage(m)
		guestSess.handleAgentMessage(raw)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		guestMu.Lock()
		n := len(guestMsgs)
		guestMu.Unlock()
		if n >= 4 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	guestMu.Lock()
	if len(guestMsgs) != 4 {
		t.Fatalf("expected 4 forbidden errors for guest, got %d", len(guestMsgs))
	}
	for _, gm := range guestMsgs {
		if gm.Type != protocol.AgentMsgError || gm.ErrorCode != "forbidden" {
			t.Fatalf("expected forbidden error for guest, got %+v", gm)
		}
	}
	guestMu.Unlock()

	guestSess.sendAgentCatalog("cat-guest", false)
	guestMu.Lock()
	lastGuest := guestMsgs[len(guestMsgs)-1]
	guestMu.Unlock()
	if lastGuest.Catalog == nil || lastGuest.Catalog.SupportsCrew || len(lastGuest.Catalog.ActiveCrews) != 0 {
		t.Fatalf("guest catalog must have SupportsCrew=false and empty ActiveCrews: %+v", lastGuest.Catalog)
	}

	ownerSess.handleAgentCrewStart(protocol.AgentMessage{
		Type: protocol.AgentMsgCrewStart, RequestID: "o1", CrewID: "crew-owner-1",
		AgentID: "codex", Cwd: wsDir, Prompt: "Plan project",
	})
	ownerSess.sendAgentCatalog("cat-owner", false)
	var ownerCat *protocol.AgentCatalog
	for _, om := range getOwnerMsgs() {
		if om.Type == protocol.AgentMsgCatalog && om.RequestID == "cat-owner" {
			ownerCat = om.Catalog
		}
	}
	if ownerCat == nil || !ownerCat.SupportsCrew || len(ownerCat.ActiveCrews) != 1 || ownerCat.ActiveCrews[0].CrewID != "crew-owner-1" {
		t.Fatalf("owner catalog expected SupportsCrew=true and crew-owner-1: %+v", ownerCat)
	}
}

func TestAgentCrewCapabilityTokenBoundaryAndOrchBinResolution(t *testing.T) {
	tmp := t.TempDir()
	guiExe := filepath.Join(tmp, "DeskPeer.exe")
	sibAgent := filepath.Join(tmp, "deskpeer-agent.exe")
	if err := os.WriteFile(guiExe, []byte("gui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := resolveHostOrchExecutable("windows", func() (string, error) { return guiExe, nil }); filepath.Base(got) != "DeskPeer.exe" {
		t.Fatalf("expected DeskPeer.exe fallback, got %s", got)
	}
	if err := os.WriteFile(sibAgent, []byte("cui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := resolveHostOrchExecutable("windows", func() (string, error) { return guiExe, nil }); filepath.Base(got) != "deskpeer-agent.exe" {
		t.Fatalf("expected sibling deskpeer-agent.exe, got %s", got)
	}

	wsDir := initCrewGitRepo(t, nil)
	agents := []agentcli.DetectedAgent{{
		ID: "codex", Name: "Codex", Kind: agentcli.KindCodex, BinaryPath: os.Args[0],
		Enabled: true, Available: true, SupportsStream: true,
	}}
	var capturedWorkerEnv atomic.Value
	workerBlock := make(chan struct{})
	defer close(workerBlock)

	_, ownerSess, _, _ := newTestCrewHarness(t, wsDir, agents, nil, func(ctx context.Context, req agentcli.StreamRunRequest) (agentcli.StreamRunResult, error) {
		role := req.OrchEnv[agentcli.OrchEnvRole]
		if role == protocol.AgentCrewRoleCoordinator {
			planFile := filepath.Join(t.TempDir(), "plan.json")
			_ = os.WriteFile(planFile, []byte(`[{"task_id":"t1","title":"Slice 1","spec":"Do slice 1"},{"task_id":"t2","title":"Slice 2","spec":"Do slice 2"}]`), 0o600)
			code, _, stderr := runOrchCLIInProcess(req.OrchEnv, "--json", "fanout", "--plan-file", planFile)
			if code != 0 {
				t.Errorf("coordinator fanout failed: %s", stderr)
			}
			return agentcli.StreamRunResult{ConversationID: "conv-coord"}, nil
		}
		if req.OrchEnv[agentcli.OrchEnvDispatchID] == "w1" {
			capturedWorkerEnv.Store(req.OrchEnv)
		}
		select {
		case <-workerBlock:
		case <-ctx.Done():
		}
		return agentcli.StreamRunResult{ConversationID: "conv-worker"}, nil
	})

	ownerSess.handleAgentCrewStart(protocol.AgentMessage{
		Type: protocol.AgentMsgCrewStart, RequestID: "tok-1", CrewID: "crew-tok",
		AgentID: "codex", Cwd: wsDir, Prompt: "Security audit",
	})
	deadline := time.Now().Add(8 * time.Second)
	for capturedWorkerEnv.Load() == nil && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}
	wEnv, _ := capturedWorkerEnv.Load().(map[string]string)
	if len(wEnv) == 0 {
		t.Fatal("worker OrchEnv was not captured")
	}

	for _, forbiddenCmd := range [][]string{
		{"--json", "status"},
		{"--json", "task-create", "--title", "Escalated"},
		{"--json", "worker-start", "--task", "t2"},
		{"--json", "merge-check"},
		{"--json", "gate-ask-user", "--question", "hack?"},
		{"--json", "finish", "--summary", "pwned"},
	} {
		code, stdout, _ := runOrchCLIInProcess(wEnv, forbiddenCmd...)
		if code == 0 {
			t.Fatalf("worker token unexpectedly succeeded on %v: %s", forbiddenCmd, stdout)
		}
		var resp agentcli.OrchRPCResponse
		_ = json.Unmarshal([]byte(stdout), &resp)
		if resp.ErrorCode != "forbidden" {
			t.Fatalf("expected ErrorCode=forbidden for %v, got %+v (raw=%s)", forbiddenCmd, resp, stdout)
		}
	}

	spoofEnv := make(map[string]string, len(wEnv))
	for k, v := range wEnv {
		spoofEnv[k] = v
	}
	spoofEnv[agentcli.OrchEnvDispatchID] = "w2"
	code, stdout, _ := runOrchCLIInProcess(spoofEnv, "--json", "note", "spoof")
	if code == 0 || !strings.Contains(stdout, "forbidden") {
		t.Fatalf("expected dispatch spoof to fail with forbidden, got code=%d out=%s", code, stdout)
	}

	badEnv := make(map[string]string, len(wEnv))
	for k, v := range wEnv {
		badEnv[k] = v
	}
	badEnv[agentcli.OrchEnvToken] = strings.Repeat("a", 64)
	code, stdout, _ = runOrchCLIInProcess(badEnv, "--json", "inbox")
	if code == 0 || !strings.Contains(stdout, "unauthorized") {
		t.Fatalf("expected bad token to fail with unauthorized, got code=%d out=%s", code, stdout)
	}
}
