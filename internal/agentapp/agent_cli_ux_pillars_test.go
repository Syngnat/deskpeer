package agentapp

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/unattended"
)

func buildUXPillarsFakeCLI(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	binName := "fake-agent-cli"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(dir, binName)
	srcPath := filepath.Join(dir, "main.go")
	src := `package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"strings"
)

func main() {
	for _, a := range os.Args[1:] {
		if a == "-p" || a == "--output-format" || strings.HasPrefix(a, "stream-json") {
			fmt.Println(` + "`" + `{"type":"init","session_id":"conv-ux-stream-1","model":"gemini-2.5-pro"}` + "`" + `)
			fmt.Println(` + "`" + `{"type":"thought","content":"Analyzing workspace"}` + "`" + `)
			fmt.Println(` + "`" + `{"type":"message","role":"assistant","content":"Completed requested change."}` + "`" + `)
			fmt.Println(` + "`" + `{"type":"result","session_id":"conv-ux-stream-1"}` + "`" + `)
			return
		}
	}

	// Interactive PTY mode: emit READY banner, then process line commands deterministically.
	os.Stdout.WriteString("PTY_BANNER_READY\n")
	reader := bufio.NewReader(os.Stdin)
	for {
		line, err := reader.ReadString('\n')
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "BURST96K":
			var buf bytes.Buffer
			for i := 0; i < 1536; i++ {
				fmt.Fprintf(&buf, "LINE_%04d_%s\n", i, strings.Repeat("X", 53))
			}
			buf.WriteString("BURST_TAIL_SENTINEL\n")
			os.Stdout.Write(buf.Bytes())
		case strings.HasPrefix(trimmed, "PING:"):
			os.Stdout.WriteString("PONG:" + strings.TrimPrefix(trimmed, "PING:") + "\n")
		case trimmed == "QUIT":
			return
		}
		if err != nil {
			return
		}
	}
}
`
	if err := os.WriteFile(srcPath, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "build", "-o", binPath, srcPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fake-agent-cli: %v\n%s", err, out)
	}
	return binPath
}

func TestSplitAgentHistoryMessagesWithLargeInterleavedBlocksFits58KB(t *testing.T) {
	tools := make([]protocol.AgentHistoryToolItem, 0, 24)
	blocks := make([]protocol.AgentHistoryBlock, 0, 50)
	blocks = append(blocks, protocol.AgentHistoryBlock{
		Kind: "thinking",
		Text: strings.Repeat("思考推理步骤 ", 600),
	})
	var fullText strings.Builder
	for i := 1; i <= 24; i++ {
		tid := fmt.Sprintf("call-%d", i)
		tools = append(tools, protocol.AgentHistoryToolItem{
			ID:      tid,
			Name:    "shell",
			Summary: fmt.Sprintf("go test ./pkg/%d", i),
			Output:  strings.Repeat("PASS ok\n", 180),
			Status:  "success",
		})
		prose := fmt.Sprintf("Step %d explanation: %s", i, strings.Repeat("detail ", 320))
		fullText.WriteString(prose + "\n\n")
		blocks = append(blocks,
			protocol.AgentHistoryBlock{Kind: "text", Text: prose},
			protocol.AgentHistoryBlock{Kind: "tool", ToolID: tid},
		)
	}

	msg := protocol.AgentMessage{
		Type:           protocol.AgentMsgHistoryMessages,
		RequestID:      "req-large-blocks",
		AgentID:        agentcli.KindClaude,
		Cwd:            "/workspace/app",
		ConversationID: "conv-large-blocks",
		TotalMessages:  2,
		Messages: []protocol.AgentHistoryMessage{
			{Role: "user", Text: "Run full audit across 24 packages"},
			{
				Role:       "assistant",
				Thinking:   blocks[0].Text,
				Text:       fullText.String(),
				Tools:      tools,
				Blocks:     blocks,
				TotalTools: len(tools),
			},
		},
	}

	for _, budget := range []int{agentSafeFrameBytes, 16 * 1024, 3 * 1024} {
		frames := splitAgentMessageToFit(msg, budget)
		if len(frames) != 1 {
			t.Fatalf("budget %d: expected 1 fitted frame, got %d", budget, len(frames))
		}
		if len(frames[0]) > budget || len(frames[0]) > protocol.AgentMaxMessageBytes {
			t.Fatalf("budget %d: frame len %d exceeds limit", budget, len(frames[0]))
		}
		decoded, err := protocol.UnmarshalAgentMessage(frames[0])
		if err != nil {
			t.Fatalf("budget %d: UnmarshalAgentMessage failed: %v", budget, err)
		}
		if decoded.Type != protocol.AgentMsgHistoryMessages || len(decoded.Messages) == 0 {
			t.Fatalf("budget %d: unexpected decoded message: %+v", budget, decoded)
		}
		asst := decoded.Messages[len(decoded.Messages)-1]
		validIDs := make(map[string]bool, len(asst.Tools))
		for _, tc := range asst.Tools {
			if tc.ID == "" {
				t.Fatalf("budget %d: tool missing ID: %+v", budget, tc)
			}
			validIDs[tc.ID] = true
		}
		lastToolSeq := 0
		for _, blk := range asst.Blocks {
			if blk.Kind == "tool" {
				if !validIDs[blk.ToolID] {
					t.Fatalf("budget %d: orphaned tool block %q not in Tools %+v", budget, blk.ToolID, asst.Tools)
				}
				var seq int
				if _, sErr := fmt.Sscanf(blk.ToolID, "call-%d", &seq); sErr == nil {
					if seq <= lastToolSeq {
						t.Fatalf("budget %d: tool block order corrupted (%d after %d)", budget, seq, lastToolSeq)
					}
					lastToolSeq = seq
				}
			}
		}
	}
}

func TestHandleAgentRunPreFirstTokenProgressMilestonesAndTitleBackfill(t *testing.T) {
	fakeBin := buildUXPillarsFakeCLI(t)
	base := t.TempDir()
	realBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		t.Fatal(err)
	}
	wsDir := filepath.Join(realBase, "project")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	policyPath := filepath.Join(realBase, "agent-cli-policy.json")
	historyPath := filepath.Join(realBase, "agent-cli-sessions.json")
	pol := agentcli.DefaultPolicy()
	pol.Enabled = true
	pol.AllowedRoots = []string{wsDir}
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}

	// Pre-seed history entry with untitled placeholder "Agent task" on conv-ux-stream-1
	// so follow-up run (convID == reqConvID) must backfill it cleanly!
	if _, err := agentcli.RecordHistory(historyPath, protocol.AgentHistoryItem{
		AgentID:        agentcli.KindGemini,
		Cwd:            wsDir,
		ConversationID: "conv-ux-stream-1",
		Title:          "Agent task",
		UpdatedAt:      100,
	}); err != nil {
		t.Fatal(err)
	}

	target, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	target.DeviceID = "target-ux-milestones"
	ag := &agent{
		identity:         target,
		gate:             unattended.NewGate(),
		prompter:         escalatePrompter{},
		pending:          make(map[string]*pendingApproval),
		agentPolicyPath:  policyPath,
		agentHistoryPath: historyPath,
		agentNativeHome:  realBase,
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return []agentcli.DetectedAgent{{
				ID:             agentcli.KindGemini,
				Name:           "Gemini CLI",
				Kind:           agentcli.KindGemini,
				BinaryPath:     fakeBin,
				Available:      true,
				Enabled:        true,
				SupportsStream: true,
				SupportsPTY:    true,
			}}
		},
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	t.Cleanup(ag.shutdownAgentTaskManager)

	ownerSess, drain := newCapturedSession(ag, "sess-owner-ms", "ctrl-owner", true, false)
	t.Cleanup(ownerSess.stopAgentCLI)

	wrappedPrompt := "<environment_context><cwd>" + wsDir + "</cwd></environment_context>\n<USER_REQUEST>\nRefactor stream milestones cleanly\n</USER_REQUEST>\n<ADDITIONAL_METADATA>now</ADDITIONAL_METADATA>"
	ownerSess.handleAgentRun(protocol.AgentMessage{
		Type:           protocol.AgentMsgRun,
		RequestID:      "req-ms-1",
		RunID:          "run-ms-1",
		TaskID:         "task-ms-1",
		AgentID:        agentcli.KindGemini,
		Cwd:            wsDir,
		ConversationID: "conv-ux-stream-1",
		Prompt:         wrappedPrompt,
	}, 0, nil)

	sent := drain()
	var statuses []string
	idxCheckpoint, idxStarting, idxWaiting, idxFirstDelta := -1, -1, -1, -1
	eventSeq := 0
	for _, m := range sent {
		if m.Type == protocol.AgentMsgTaskUpdate && m.Task != nil {
			if m.Task.Title != "Refactor stream milestones cleanly" {
				t.Fatalf("task summary title was not sanitized: got %q", m.Task.Title)
			}
		}
		if m.Type != protocol.AgentMsgEvent || m.Event == nil {
			continue
		}
		switch m.Event.Kind {
		case protocol.AgentEventStatus:
			statuses = append(statuses, m.Event.Status)
			switch m.Event.Status {
			case "Preparing workspace checkpoint…":
				if idxCheckpoint < 0 {
					idxCheckpoint = eventSeq
				}
			case "Starting Gemini CLI…":
				if idxStarting < 0 {
					idxStarting = eventSeq
				}
			case "Waiting for model response…":
				if idxWaiting < 0 {
					idxWaiting = eventSeq
				}
			}
		case protocol.AgentEventThinkingDelta, protocol.AgentEventTextDelta, protocol.AgentEventToolStart:
			if idxFirstDelta < 0 {
				idxFirstDelta = eventSeq
			}
		}
		eventSeq++
	}
	if idxCheckpoint < 0 || idxStarting < 0 || idxWaiting < 0 || idxFirstDelta < 0 {
		t.Fatalf("missing pre-first-token milestones (cp=%d start=%d wait=%d delta=%d); statuses=%v",
			idxCheckpoint, idxStarting, idxWaiting, idxFirstDelta, statuses)
	}
	if !(idxCheckpoint < idxStarting && idxStarting < idxWaiting && idxWaiting < idxFirstDelta) {
		t.Fatalf("milestones arrived out of chronological order: cp=%d start=%d wait=%d delta=%d (statuses=%v)",
			idxCheckpoint, idxStarting, idxWaiting, idxFirstDelta, statuses)
	}

	// Verify follow-up turn backfilled sanitized title in agent-cli-sessions.json!
	histItems, err := agentcli.LoadHistory(historyPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(histItems) != 1 || histItems[0].Title != "Refactor stream milestones cleanly" {
		t.Fatalf("history title backfill failed: got %+v", histItems)
	}

	// Verify untitled task (e.g. UUID prompt) never falls back to "Agent task".
	mgr := ag.ensureAgentTaskManager()
	untitledTask, _, err := mgr.CreateTask(
		ag.backgroundContext(),
		"task-untitled-uuid", "run-untitled-uuid",
		agentcli.KindGemini, "Gemini CLI", wsDir,
		"8517c957-b36b-401c-bdfd-e98be7f9caf9",
		"8517c957-b36b-401c-bdfd-e98be7f9caf9",
		"", "", "sess-owner-ms", false,
	)
	if err != nil {
		t.Fatal(err)
	}
	if untitledTask.summary.Title != "" {
		t.Fatalf("UUID task title should be empty string instead of %q", untitledTask.summary.Title)
	}
}

type fakeManualTimer struct {
	mu      sync.Mutex
	d       time.Duration
	fn      func()
	stopped bool
}

func (f *fakeManualTimer) Stop() bool {
	f.mu.Lock()
	wasActive := !f.stopped
	f.stopped = true
	f.mu.Unlock()
	return wasActive
}

func (f *fakeManualTimer) isStopped() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stopped
}

func (f *fakeManualTimer) fire() {
	f.mu.Lock()
	if f.stopped || f.fn == nil {
		f.mu.Unlock()
		return
	}
	f.stopped = true
	fn := f.fn
	f.mu.Unlock()
	fn()
}

type ptyCaptureStream struct {
	mu     sync.Mutex
	msgs   []protocol.AgentMessage
	output bytes.Buffer
	notify chan struct{}
}

func newPtyCaptureStream() *ptyCaptureStream {
	return &ptyCaptureStream{notify: make(chan struct{}, 1)}
}

func (c *ptyCaptureStream) onSend(m protocol.AgentMessage) {
	c.mu.Lock()
	c.msgs = append(c.msgs, m)
	if m.Type == protocol.AgentMsgPtyOutput {
		if raw, err := protocol.DecodeAgentPtyData(m.Data); err == nil {
			c.output.Write(raw)
		}
	}
	c.mu.Unlock()
	select {
	case c.notify <- struct{}{}:
	default:
	}
}

func (c *ptyCaptureStream) waitOutputContains(t *testing.T, substr string) string {
	t.Helper()
	timeout := time.NewTimer(8 * time.Second)
	defer timeout.Stop()
	for {
		c.mu.Lock()
		cur := c.output.String()
		c.mu.Unlock()
		if strings.Contains(cur, substr) {
			return cur
		}
		select {
		case <-c.notify:
		case <-timeout.C:
			t.Fatalf("timed out waiting for PTY output %q; got %d bytes: %q", substr, len(cur), cur)
		}
	}
}

func (c *ptyCaptureStream) snapshotMessages() []protocol.AgentMessage {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]protocol.AgentMessage(nil), c.msgs...)
}

func newPtyTestSession(ag *agent, id, controllerID string, trusted, externalGrant bool) (*liveSession, *ptyCaptureStream) {
	ctx, cancel := context.WithCancel(context.Background())
	capStream := newPtyCaptureStream()
	ls := &liveSession{
		agent:           ag,
		id:              id,
		controllerID:    controllerID,
		trusted:         trusted,
		externalGrant:   externalGrant,
		headless:        true,
		agentOnly:       true,
		permissions:     protocol.AgentOnlyPermissions(),
		ctx:             ctx,
		cancel:          cancel,
		done:            make(chan struct{}),
		agentSendTestFn: capStream.onSend,
	}
	return ls, capStream
}

func TestOwnerPtyDisconnectGraceReclaimRingBufferExpiryAndPurgeGuards(t *testing.T) {
	if agentPtyDisconnectGrace != 90*time.Second {
		t.Fatalf("agentPtyDisconnectGrace = %v, want 90s", agentPtyDisconnectGrace)
	}
	fakeBin := buildUXPillarsFakeCLI(t)

	var timerMu sync.Mutex
	var timers []*fakeManualTimer
	origAfter := agentPtyAfterFunc
	agentPtyAfterFunc = func(d time.Duration, fn func()) agentPtyTimerHandle {
		ft := &fakeManualTimer{d: d, fn: fn}
		timerMu.Lock()
		timers = append(timers, ft)
		timerMu.Unlock()
		return ft
	}
	t.Cleanup(func() { agentPtyAfterFunc = origAfter })

	latestTimer := func() *fakeManualTimer {
		timerMu.Lock()
		defer timerMu.Unlock()
		if len(timers) == 0 {
			return nil
		}
		return timers[len(timers)-1]
	}

	base := t.TempDir()
	realBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		t.Fatal(err)
	}
	wsDir := filepath.Join(realBase, "pty-workspace")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	policyPath := filepath.Join(realBase, "agent-cli-policy.json")
	historyPath := filepath.Join(realBase, "agent-cli-sessions.json")
	pol := agentcli.DefaultPolicy()
	pol.Enabled = true
	pol.AllowExternalGuest = true
	pol.AllowedRoots = []string{wsDir}
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}

	target, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	target.DeviceID = "target-pty-grace"
	ag := &agent{
		identity:         target,
		gate:             unattended.NewGate(),
		prompter:         escalatePrompter{},
		pending:          make(map[string]*pendingApproval),
		agentPolicyPath:  policyPath,
		agentHistoryPath: historyPath,
		agentNativeHome:  realBase,
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return []agentcli.DetectedAgent{{
				ID:             agentcli.KindAgy,
				Name:           "Antigravity CLI",
				Kind:           agentcli.KindAgy,
				BinaryPath:     fakeBin,
				Available:      true,
				Enabled:        true,
				SupportsStream: true,
				SupportsPTY:    true,
			}}
		},
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	t.Cleanup(ag.shutdownAgentTaskManager)

	parkedCount := func() int {
		ag.parkedPtyMu.Lock()
		defer ag.parkedPtyMu.Unlock()
		return len(ag.parkedPtys)
	}

	// --- 1. Trusted owner opens PTY (empty convID), disconnects, bursts >64KB while detached, and reclaims! ---
	owner1, stream1 := newPtyTestSession(ag, "owner-pty-1", "ctrl-owner", true, false)
	owner1.execAgentPtyOpen(agentPtyOp{
		kind:  agentPtyOpOpen,
		epoch: 1,
		msg: protocol.AgentMessage{
			Type:      protocol.AgentMsgPtyOpen,
			RequestID: "open-1",
			AgentID:   agentcli.KindAgy,
			Cwd:       wsDir,
			Cols:      80,
			Rows:      24,
		},
	})
	stream1.waitOutputContains(t, "PTY_BANNER_READY")

	// Queue a 96KB stdout burst command right before disconnecting owner1, or inject via parked writer!
	owner1.agentMu.Lock()
	parkedRef := owner1.agentPtyManaged
	owner1.agentMu.Unlock()
	if parkedRef == nil {
		t.Fatal("expected active agentPtyManaged on owner1")
	}

	owner1.stopAgentCLI()
	// agentWG MUST drain immediately after detach without blocking on sess.Read!
	wgDone := make(chan struct{})
	go func() {
		owner1.agentWG.Wait()
		close(wgDone)
	}()
	select {
	case <-wgDone:
	case <-time.After(2 * time.Second):
		t.Fatal("owner1.agentWG.Wait() hung after detaching PTY on disconnect")
	}

	if parkedCount() != 1 || !parkedRef.isAlive() {
		t.Fatalf("expected 1 live parked PTY after owner disconnect, got count=%d alive=%v", parkedCount(), parkedRef.isAlive())
	}
	graceT1 := latestTimer()
	if graceT1 == nil || graceT1.d != 90*time.Second || graceT1.isStopped() {
		t.Fatalf("expected active 90s grace timer, got %+v", graceT1)
	}

	// Trigger >64KB output while completely detached and wait deterministically on ring buffer sentinel!
	if err := parkedRef.writer.enqueue([]byte("BURST96K\r\n")); err != nil {
		t.Fatalf("enqueue burst while detached: %v", err)
	}
	deadline := time.Now().Add(8 * time.Second)
	for {
		parkedRef.mu.Lock()
		ringSize := parkedRef.ring.size
		var tailCheck string
		if ringSize > 0 {
			// Peek without draining by copying circular ring.
			tmp := parkedRef.ring
			cp := make([]byte, len(parkedRef.ring.buf))
			copy(cp, parkedRef.ring.buf)
			tmp.buf = cp
			tailCheck = string(tmp.Drain())
		}
		parkedRef.mu.Unlock()
		if strings.Contains(tailCheck, "BURST_TAIL_SENTINEL") {
			if ringSize != agentPtyParkedRingBytes {
				t.Fatalf("ring buffer size = %d after 96KB burst, want bounded %d", ringSize, agentPtyParkedRingBytes)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for detached PTY 96KB burst sentinel (ringSize=%d)", ringSize)
		}
		runtime.Gosched()
	}

	// Reconnect as trusted owner2 with matching (agentID, realCwd, empty convID) and new dimensions (120x40).
	owner2, stream2 := newPtyTestSession(ag, "owner-pty-2", "ctrl-owner", true, false)
	owner2.execAgentPtyOpen(agentPtyOp{
		kind:  agentPtyOpOpen,
		epoch: 1,
		msg: protocol.AgentMessage{
			Type:      protocol.AgentMsgPtyOpen,
			RequestID: "reclaim-2",
			AgentID:   agentcli.KindAgy,
			Cwd:       wsDir,
			Cols:      120,
			Rows:      40,
		},
	})
	if !graceT1.isStopped() {
		t.Fatal("grace timer was not cancelled on PTY reclaim")
	}
	if parkedCount() != 0 {
		t.Fatalf("parked PTY remained in map after reclaim: count=%d", parkedCount())
	}

	flushed := stream2.waitOutputContains(t, "BURST_TAIL_SENTINEL")
	if len(flushed) < agentPtyParkedRingBytes {
		t.Fatalf("expected >= 64KB buffered output flushed on reclaim, got %d bytes", len(flushed))
	}
	msgs2 := stream2.snapshotMessages()
	if len(msgs2) < 2 || msgs2[0].Type != protocol.AgentMsgPtyReady || msgs2[0].Cols != 120 || msgs2[0].Rows != 40 {
		t.Fatalf("expected AgentMsgPtyReady(120x40) strictly BEFORE buffered AgentMsgPtyOutput, got first=%+v", msgs2[0])
	}

	// Verify live interactive stdin/stdout works on the reclaimed session!
	owner2.handleAgentPtyInput(protocol.AgentMessage{
		Type:      protocol.AgentMsgPtyInput,
		RequestID: "reclaim-2",
		AgentID:   agentcli.KindAgy,
		Data:      protocol.EncodeAgentPtyData([]byte("PING:after-reclaim\r\n")),
	})
	stream2.waitOutputContains(t, "PONG:after-reclaim")

	// --- 2. Explicit execAgentPtyClose MUST NOT park on subsequent stopAgentCLI ---
	owner2.execAgentPtyClose(agentPtyOp{kind: agentPtyOpClose, epoch: 2})
	owner2.stopAgentCLI()
	if parkedCount() != 0 || parkedRef.isAlive() {
		t.Fatalf("explicit pty_close should close and never park: count=%d alive=%v", parkedCount(), parkedRef.isAlive())
	}

	// --- 3. Guest / external session disconnect MUST NEVER park ---
	guestSess, guestStream := newPtyTestSession(ag, "guest-pty-1", "guest-ext", false, true)
	guestSess.execAgentPtyOpen(agentPtyOp{
		kind:  agentPtyOpOpen,
		epoch: 1,
		msg: protocol.AgentMessage{
			Type:      protocol.AgentMsgPtyOpen,
			RequestID: "guest-open",
			AgentID:   agentcli.KindAgy,
			Cwd:       wsDir,
			Cols:      80,
			Rows:      24,
		},
	})
	guestStream.waitOutputContains(t, "PTY_BANNER_READY")
	guestSess.agentMu.Lock()
	guestManaged := guestSess.agentPtyManaged
	guestSess.agentMu.Unlock()
	guestSess.stopAgentCLI()
	if parkedCount() != 0 || (guestManaged != nil && guestManaged.isAlive()) {
		t.Fatalf("guest PTY must NEVER be parked on disconnect: count=%d", parkedCount())
	}

	// Helper to open & park an owner PTY with a given convID.
	openAndParkOwnerPTY := func(sessID, convID string) (*agentManagedPTY, *fakeManualTimer) {
		t.Helper()
		osess, ostream := newPtyTestSession(ag, sessID, "ctrl-owner", true, false)
		osess.execAgentPtyOpen(agentPtyOp{
			kind:  agentPtyOpOpen,
			epoch: 1,
			msg: protocol.AgentMessage{
				Type:           protocol.AgentMsgPtyOpen,
				RequestID:      "req-" + sessID,
				AgentID:        agentcli.KindAgy,
				Cwd:            wsDir,
				ConversationID: convID,
				Cols:           80,
				Rows:           24,
			},
		})
		ostream.waitOutputContains(t, "PTY_BANNER_READY")
		osess.agentMu.Lock()
		mp := osess.agentPtyManaged
		osess.agentMu.Unlock()
		osess.stopAgentCLI()
		if parkedCount() != 1 || mp == nil || !mp.isAlive() {
			t.Fatalf("failed to park %s: count=%d", sessID, parkedCount())
		}
		return mp, latestTimer()
	}

	// --- 4. Grace timer expiry via virtual clock immediately closes & purges parked PTY ---
	mpExpire, timerExpire := openAndParkOwnerPTY("owner-expire", "conv-exp")
	timerExpire.fire()
	<-mpExpire.done
	if parkedCount() != 0 || mpExpire.isAlive() {
		t.Fatalf("expired grace timer did not purge parked PTY: count=%d alive=%v", parkedCount(), mpExpire.isAlive())
	}

	// --- 5. stopActiveAgentWorkload() immediately closes & purges parked PTY ---
	mpWorkload, _ := openAndParkOwnerPTY("owner-workload", "conv-wl")
	ownerCtrl, _ := newPtyTestSession(ag, "owner-ctrl", "ctrl-owner", true, false)
	ownerCtrl.stopActiveAgentWorkload()
	ownerCtrl.stopAgentCLI()
	<-mpWorkload.done
	if parkedCount() != 0 || mpWorkload.isAlive() {
		t.Fatalf("stopActiveAgentWorkload did not purge parked PTY: count=%d", parkedCount())
	}

	// --- 6. Policy revocation immediately closes & purges parked PTY ---
	mpRevoke, _ := openAndParkOwnerPTY("owner-revoke", "conv-rev")
	disabledPol := pol
	_ = disabledPol.SetAgentEnabled(agentcli.KindAgy, false)
	ag.revokeAgentSessionsForPolicyChange(nil, disabledPol, agentcli.KindAgy, "")
	<-mpRevoke.done
	if parkedCount() != 0 || mpRevoke.isAlive() {
		t.Fatalf("policy revocation did not purge parked PTY: count=%d", parkedCount())
	}

	// --- 7. RunStream on same workspace/agent immediately closes & purges parked PTY ---
	mpRun, _ := openAndParkOwnerPTY("owner-run-purge", "conv-run")
	runnerSess, _ := newPtyTestSession(ag, "owner-stream", "ctrl-owner", true, false)
	runnerSess.handleAgentRun(protocol.AgentMessage{
		Type:      protocol.AgentMsgRun,
		RequestID: "req-stream-purge",
		RunID:     "run-stream-purge",
		AgentID:   agentcli.KindAgy,
		Cwd:       wsDir,
		Prompt:    "run stream supersedes parked pty",
	}, 0, nil)
	runnerSess.stopAgentCLI()
	<-mpRun.done
	if parkedCount() != 0 || mpRun.isAlive() {
		t.Fatalf("RunStream did not purge parked PTY: count=%d", parkedCount())
	}

	// --- 8. shutdownAgentTaskManager() immediately closes & purges parked PTY ---
	mpShutdown, _ := openAndParkOwnerPTY("owner-shutdown", "conv-shut")
	ag.shutdownAgentTaskManager()
	<-mpShutdown.done
	if parkedCount() != 0 || mpShutdown.isAlive() {
		t.Fatalf("shutdownAgentTaskManager did not purge parked PTY: count=%d", parkedCount())
	}
}
