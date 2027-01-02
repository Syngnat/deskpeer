package agentapp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

const mockAgyMainSource = `package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "acp" {
		os.Exit(1)
	}
	var prompt string
	for i := 1; i < len(os.Args); i++ {
		arg := os.Args[i]
		if strings.HasPrefix(arg, "--prompt=") {
			prompt = strings.TrimPrefix(arg, "--prompt=")
		} else if arg == "-p" && i+1 < len(os.Args) {
			prompt = os.Args[i+1]
		}
	}
	firstLine, _, _ := strings.Cut(prompt, "\n")
	parts := strings.Split(firstLine, "|")
	var tag, convID, gateDir string
	for _, p := range parts {
		k, v, ok := strings.Cut(p, "=")
		if !ok {
			continue
		}
		switch k {
		case "TAG":
			tag = v
		case "CONV":
			convID = v
		case "GATEDIR":
			gateDir = v
		}
	}
	if tag == "" || gateDir == "" {
		os.Exit(2)
	}
	if convID == "" {
		convID = "conv-gen-" + tag
	}
	_ = os.WriteFile(filepath.Join(gateDir, tag+".started"), []byte(convID), 0o600)
	initLine, _ := json.Marshal(map[string]any{
		"type":            "init",
		"conversation_id": convID,
		"model":           "mock-bg-pro",
	})
	fmt.Println(string(initLine))

	deltaLine, _ := json.Marshal(map[string]any{
		"type": "text_delta",
		"text": "working-" + tag,
	})
	fmt.Println(string(deltaLine))

	releasePath := filepath.Join(gateDir, tag+".release")
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(releasePath); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	doneLine, _ := json.Marshal(map[string]any{
		"type":            "turn_done",
		"conversation_id": convID,
		"duration_ms":     25,
	})
	fmt.Println(string(doneLine))
}
`

func buildMockAgyBinary(t *testing.T, dir string) string {
	t.Helper()
	srcDir := filepath.Join(dir, "mocksrc")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	srcFile := filepath.Join(srcDir, "main.go")
	if err := os.WriteFile(srcFile, []byte(mockAgyMainSource), 0o600); err != nil {
		t.Fatal(err)
	}
	binName := "mock-agy"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(dir, binName)
	cmd := exec.Command("go", "build", "-o", binPath, srcFile)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build mock-agy failed: %v\n%s", err, out)
	}
	return binPath
}

func waitForAgentMessageMatch(
	t *testing.T,
	drain func() []protocol.AgentMessage,
	collected *[]protocol.AgentMessage,
	desc string,
	pred func(protocol.AgentMessage) bool,
) protocol.AgentMessage {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		batch := drain()
		for _, m := range batch {
			*collected = append(*collected, m)
		}
		for _, m := range *collected {
			if pred(m) {
				return m
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s; collected=%+v", desc, *collected)
	return protocol.AgentMessage{}
}

func TestAgentMultiConversationConcurrentRunsCancelIsolationAndSteerPreemption(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	wsDir := filepath.Join(home, "workspace")
	gateDir := filepath.Join(home, "gates")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(gateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mockBin := buildMockAgyBinary(t, home)

	policyPath := filepath.Join(home, "agent-cli-policy.json")
	historyPath := filepath.Join(home, "agent-cli-sessions.json")
	if err := agentcli.SavePolicy(policyPath, agentcli.Policy{
		Version:      agentcli.PolicyVersion,
		Enabled:      true,
		AllowedRoots: []string{wsDir},
	}); err != nil {
		t.Fatal(err)
	}

	ag := &agent{
		agentPolicyPath:  policyPath,
		agentHistoryPath: historyPath,
		agentNativeHome:  home,
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return []agentcli.DetectedAgent{{
				ID:             agentcli.KindAgy,
				Name:           "Antigravity CLI",
				Kind:           agentcli.KindAgy,
				BinaryPath:     mockBin,
				Available:      true,
				Enabled:        true,
				SupportsStream: true,
			}}
		},
	}
	t.Cleanup(ag.shutdownAgentTaskManager)

	ownerSess, drain := newCapturedSession(ag, "sess-bg-multi", "ctrl-owner", true, false)
	t.Cleanup(ownerSess.stopAgentCLI)
	peerOwnerSess, drainPeer := newCapturedSession(ag, "sess-bg-peer", "ctrl-owner-2", true, false)
	t.Cleanup(peerOwnerSess.stopAgentCLI)
	if _, err := ag.registerLiveSession(ownerSess); err != nil {
		t.Fatal(err)
	}
	if _, err := ag.registerLiveSession(peerOwnerSess); err != nil {
		t.Fatal(err)
	}

	// Stage an attachment for Run A to verify prompt + attachments are stored on managedAgentTask.
	attBody := []byte("diagram-bytes")
	attSum := sha256.Sum256(attBody)
	ownerSess.handleAgentUploadStart(protocol.AgentMessage{
		Type: protocol.AgentMsgUploadStart, UploadID: "up-a1", Cwd: wsDir,
		FileName: "arch.png", MimeType: "image/png", Size: int64(len(attBody)),
	})
	ownerSess.handleAgentUploadChunk(protocol.AgentMessage{
		Type: protocol.AgentMsgUploadChunk, UploadID: "up-a1", Offset: 0,
		Data: protocol.EncodeAgentUploadData(attBody),
	})
	ownerSess.handleAgentUploadFinish(protocol.AgentMessage{
		Type: protocol.AgentMsgUploadFinish, UploadID: "up-a1", Sha256: hex.EncodeToString(attSum[:]),
	})
	_ = drain()

	sendMsg := func(m protocol.AgentMessage) {
		t.Helper()
		raw, mErr := protocol.MarshalAgentMessage(m)
		if mErr != nil {
			t.Fatal(mErr)
		}
		ownerSess.handleAgentMessage(raw)
	}

	var allMsgs []protocol.AgentMessage
	var peerMsgs []protocol.AgentMessage

	// 1. Start Run A as a brand-new conversation (ConversationID == "")!
	promptA := fmt.Sprintf("TAG=runA|CONV=conv-bg-A|GATEDIR=%s|Full user prompt for conversation A", gateDir)
	sendMsg(protocol.AgentMessage{
		Type:          protocol.AgentMsgRun,
		RequestID:     "req-A",
		RunID:         "run-A",
		AgentID:       agentcli.KindAgy,
		Cwd:           wsDir,
		Prompt:        promptA,
		AttachmentIDs: []string{"up-a1"},
	})

	// Wait for Run A's session_init AND verify task_update broadcast exposes ConversationID="conv-bg-A" to BOTH owner sessions!
	waitForAgentMessageMatch(t, drain, &allMsgs, "run-A session_init", func(m protocol.AgentMessage) bool {
		return m.Type == protocol.AgentMsgEvent && m.RunID == "run-A" && m.Event != nil &&
			m.Event.Kind == protocol.AgentEventSessionInit && m.Event.ConversationID == "conv-bg-A"
	})
	tuOwner := waitForAgentMessageMatch(t, drain, &allMsgs, "owner task_update for run-A", func(m protocol.AgentMessage) bool {
		return m.Type == protocol.AgentMsgTaskUpdate && m.Task != nil && m.Task.RunID == "run-A" && m.Task.ConversationID == "conv-bg-A"
	})
	if tuOwner.Task.Status != protocol.AgentTaskStatusRunning {
		t.Fatalf("expected running task_update with synced ConversationID, got %+v", tuOwner.Task)
	}
	tuPeer := waitForAgentMessageMatch(t, drainPeer, &peerMsgs, "peer owner task_update for run-A", func(m protocol.AgentMessage) bool {
		return m.Type == protocol.AgentMsgTaskUpdate && m.Task != nil && m.Task.RunID == "run-A" && m.Task.ConversationID == "conv-bg-A"
	})
	if tuPeer.Task.ConversationID != "conv-bg-A" {
		t.Fatalf("peer owner session did not receive synced ConversationID: %+v", tuPeer)
	}

	mgr := ag.ensureAgentTaskManager()
	taskA := mgr.FindActiveTaskByConversation(agentcli.KindAgy, "conv-bg-A")
	if taskA == nil {
		t.Fatal("expected FindActiveTaskByConversation to locate active run-A after session_init")
	}
	gotPrompt, gotAtts := taskA.PromptContext()
	if gotPrompt != promptA || len(gotAtts) != 1 || gotAtts[0].Name != "arch.png" {
		t.Fatalf("taskA PromptContext mismatch: prompt=%q atts=%+v", gotPrompt, gotAtts)
	}

	// 2. Same-conversation concurrent run without cancel MUST still fail with run_already_active!
	sendMsg(protocol.AgentMessage{
		Type:           protocol.AgentMsgRun,
		RequestID:      "req-A-dup",
		RunID:          "run-A-dup",
		AgentID:        agentcli.KindAgy,
		Cwd:            wsDir,
		ConversationID: "conv-bg-A",
		Prompt:         "should fail busy",
	})
	waitForAgentMessageMatch(t, drain, &allMsgs, "same-conversation run_already_active", func(m protocol.AgentMessage) bool {
		return m.Type == protocol.AgentMsgError && m.RequestID == "req-A-dup" && m.ErrorCode == "run_already_active"
	})

	// 3. Switch to Conversation B AND New Chat C within the SAME liveSession: BOTH must run concurrently alongside Run A!
	promptB := fmt.Sprintf("TAG=runB|CONV=conv-bg-B|GATEDIR=%s", gateDir)
	sendMsg(protocol.AgentMessage{
		Type:           protocol.AgentMsgRun,
		RequestID:      "req-B",
		RunID:          "run-B",
		AgentID:        agentcli.KindAgy,
		Cwd:            wsDir,
		ConversationID: "conv-bg-B",
		Prompt:         promptB,
	})
	promptC := fmt.Sprintf("TAG=runC|CONV=conv-bg-C|GATEDIR=%s", gateDir)
	sendMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgRun,
		RequestID: "req-C",
		RunID:     "run-C",
		AgentID:   agentcli.KindAgy,
		Cwd:       wsDir,
		Prompt:    promptC,
	})

	waitForAgentMessageMatch(t, drain, &allMsgs, "run-B text_delta while run-A active", func(m protocol.AgentMessage) bool {
		return m.Type == protocol.AgentMsgEvent && m.RunID == "run-B" && m.Event != nil &&
			m.Event.Kind == protocol.AgentEventTextDelta && strings.Contains(m.Event.Text, "working-runB")
	})
	waitForAgentMessageMatch(t, drain, &allMsgs, "run-C text_delta while run-A and run-B active", func(m protocol.AgentMessage) bool {
		return m.Type == protocol.AgentMsgEvent && m.RunID == "run-C" && m.Event != nil &&
			m.Event.Kind == protocol.AgentEventTextDelta && strings.Contains(m.Event.Text, "working-runC")
	})

	// 4. Targeted AgentMsgCancel(RunID: "run-C") MUST cancel ONLY run-C, never bumping agentRunGen or killing run-A / run-B!
	genBeforeCancel := ownerSess.captureAgentRunGen()
	sendMsg(protocol.AgentMessage{
		Type:  protocol.AgentMsgCancel,
		RunID: "run-C",
	})
	if genAfter := ownerSess.captureAgentRunGen(); genAfter != genBeforeCancel {
		t.Fatalf("targeted cancel bumped global agentRunGen %d -> %d", genBeforeCancel, genAfter)
	}
	waitForAgentMessageMatch(t, drain, &allMsgs, "run-C cancelled turn_done", func(m protocol.AgentMessage) bool {
		return m.Type == protocol.AgentMsgEvent && m.RunID == "run-C" && m.Event != nil &&
			m.Event.Kind == protocol.AgentEventTurnDone && m.Event.Status == "cancelled"
	})
	if mgr.FindActiveTaskByConversation(agentcli.KindAgy, "conv-bg-A") == nil {
		t.Fatal("targeted cancel of run-C accidentally cancelled background run-A!")
	}
	if mgr.FindActiveTaskByConversation(agentcli.KindAgy, "conv-bg-B") == nil {
		t.Fatal("targeted cancel of run-C accidentally cancelled background run-B!")
	}

	// 5. Steer preemption on conv-bg-B: Cancel("run-B") immediately followed by Run("run-B2", conv-bg-B)
	// MUST await run-B teardown and succeed without errAgentConversationBusy, while run-A STILL runs!
	promptB2 := fmt.Sprintf("TAG=runB2|CONV=conv-bg-B|GATEDIR=%s", gateDir)
	sendMsg(protocol.AgentMessage{
		Type:  protocol.AgentMsgCancel,
		RunID: "run-B",
	})
	sendMsg(protocol.AgentMessage{
		Type:           protocol.AgentMsgRun,
		RequestID:      "req-B2",
		RunID:          "run-B2",
		AgentID:        agentcli.KindAgy,
		Cwd:            wsDir,
		ConversationID: "conv-bg-B",
		Prompt:         promptB2,
	})
	waitForAgentMessageMatch(t, drain, &allMsgs, "steered run-B2 text_delta", func(m protocol.AgentMessage) bool {
		return m.Type == protocol.AgentMsgEvent && m.RunID == "run-B2" && m.Event != nil &&
			m.Event.Kind == protocol.AgentEventTextDelta && strings.Contains(m.Event.Text, "working-runB2")
	})
	if err := os.WriteFile(filepath.Join(gateDir, "runB2.release"), []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitForAgentMessageMatch(t, drain, &allMsgs, "steered run-B2 turn_done", func(m protocol.AgentMessage) bool {
		return m.Type == protocol.AgentMsgEvent && m.RunID == "run-B2" && m.Event != nil &&
			m.Event.Kind == protocol.AgentEventTurnDone && m.Event.Status != "cancelled"
	})

	// Confirm Run A survived everything in the background and completes cleanly!
	if mgr.FindActiveTaskByConversation(agentcli.KindAgy, "conv-bg-A") == nil {
		t.Fatal("background run-A did not survive concurrent runs, targeted cancel, and Steer on conv-bg-B")
	}
	if err := os.WriteFile(filepath.Join(gateDir, "runA.release"), []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitForAgentMessageMatch(t, drain, &allMsgs, "background run-A completed turn_done", func(m protocol.AgentMessage) bool {
		return m.Type == protocol.AgentMsgEvent && m.RunID == "run-A" && m.Event != nil &&
			m.Event.Kind == protocol.AgentEventTurnDone && m.Event.Status != "cancelled"
	})
}
