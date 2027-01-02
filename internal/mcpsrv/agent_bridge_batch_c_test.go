package mcpsrv

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestAgentBridgeMCPBackgroundTaskLaunchPollReplayWaitAndCancel(t *testing.T) {
	be := newTestLiveBackend(t, false)
	sess := newTestSession(t, "sess-ag-bg-c", client.Device{ID: "dev-bg-c", Name: "WorkerBox"}, protocol.SessionKindAgent, false)
	be.mu.Lock()
	be.sessions[sess.id] = sess
	be.mu.Unlock()

	var stateMu sync.Mutex
	var launchedTaskID string
	var launchedRunID string
	taskStatus := protocol.AgentTaskStatusRunning
	var cancelSentOnLaunch atomic.Bool
	var cancelledByTaskID atomic.Value
	var latestSubEpoch atomic.Int64
	finishTaskCh := make(chan struct{})

	sess.agentSendFn = func(raw string) error {
		var am protocol.AgentMessage
		if err := json.Unmarshal([]byte(raw), &am); err != nil {
			return err
		}
		switch am.Type {
		case protocol.AgentMsgRun:
			if strings.Contains(am.Prompt, "FAIL_STARTUP") {
				go func() {
					w, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
						Type:      protocol.AgentMsgError,
						RequestID: am.RequestID,
						RunID:     am.RunID,
						ErrorCode: "workspace_not_allowed",
						Error:     "workspace directory is not inside allowed roots",
					})
					sess.handleAgentMessage(w)
				}()
				return nil
			}
			stateMu.Lock()
			launchedRunID = am.RunID
			launchedTaskID = am.TaskID
			if launchedTaskID == "" {
				launchedTaskID = am.RunID
			}
			taskStatus = protocol.AgentTaskStatusRunning
			stateMu.Unlock()

			go func(rID, tID string) {
				initWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
					Type:   protocol.AgentMsgEvent,
					RunID:  rID,
					TaskID: tID,
					Seq:    1,
					Event: &protocol.AgentStreamEvent{
						Kind:           protocol.AgentEventSessionInit,
						ConversationID: "conv-bg-long-1",
					},
				})
				sess.handleAgentMessage(initWire)
			}(am.RunID, launchedTaskID)

		case protocol.AgentMsgCancel:
			cancelSentOnLaunch.Store(true)

		case protocol.AgentMsgTaskCancel:
			cancelledByTaskID.Store(am.TaskID)
			stateMu.Lock()
			taskStatus = protocol.AgentTaskStatusCancelled
			stateMu.Unlock()

		case protocol.AgentMsgTaskList:
			stateMu.Lock()
			tID := launchedTaskID
			rID := launchedRunID
			st := taskStatus
			stateMu.Unlock()
			go func() {
				var tasks []protocol.AgentTaskSummary
				if tID != "" {
					tasks = append(tasks, protocol.AgentTaskSummary{
						TaskID:         tID,
						RunID:          rID,
						AgentID:        "codex",
						ConversationID: "conv-bg-long-1",
						Status:         st,
						LastSeq:        2,
					})
				}
				w, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
					Type:      protocol.AgentMsgTaskListResult,
					RequestID: am.RequestID,
					OK:        true,
					Tasks:     tasks,
				})
				sess.handleAgentMessage(w)
			}()

		case protocol.AgentMsgTaskSubscribe:
			myEpoch := latestSubEpoch.Add(1)
			stateMu.Lock()
			tID := launchedTaskID
			rID := launchedRunID
			st := taskStatus
			stateMu.Unlock()

			go func(epoch int64) {
				if am.TaskID != tID {
					w, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
						Type:      protocol.AgentMsgError,
						RequestID: am.RequestID,
						ErrorCode: "task_not_found",
						Error:     "agent task not found",
					})
					sess.handleAgentMessage(w)
					return
				}
				subWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
					Type:      protocol.AgentMsgTaskSubscribed,
					RequestID: am.RequestID,
					TaskID:    tID,
					LastSeq:   2,
					Task: &protocol.AgentTaskSummary{
						TaskID:         tID,
						RunID:          rID,
						AgentID:        "codex",
						ConversationID: "conv-bg-long-1",
						Status:         st,
						LastSeq:        2,
					},
				})
				sess.handleAgentMessage(subWire)

				for i, chunk := range []string{"Step 1 complete. ", "Step 2 running..."} {
					evWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
						Type:   protocol.AgentMsgEvent,
						TaskID: tID,
						RunID:  rID,
						Seq:    int64(i + 1),
						Replay: true,
						Event:  &protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: chunk},
					})
					sess.handleAgentMessage(evWire)
				}

				// If caller is waiting with timeout_sec > 0, emit final live chunk + TurnDone when finishTaskCh closes!
				<-finishTaskCh
				if latestSubEpoch.Load() != epoch {
					return
				}
				stateMu.Lock()
				taskStatus = protocol.AgentTaskStatusDone
				stateMu.Unlock()
				liveWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
					Type:   protocol.AgentMsgEvent,
					TaskID: tID,
					RunID:  rID,
					Seq:    3,
					Event:  &protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: " Done!"},
				})
				sess.handleAgentMessage(liveWire)
				doneWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
					Type:   protocol.AgentMsgEvent,
					TaskID: tID,
					RunID:  rID,
					Seq:    4,
					Event: &protocol.AgentStreamEvent{
						Kind:           protocol.AgentEventTurnDone,
						ConversationID: "conv-bg-long-1",
						Status:         "completed",
						ExitCode:       0,
					},
				})
				sess.handleAgentMessage(doneWire)
			}(myEpoch)
		}
		return nil
	}

	ctx := context.Background()

	// 1. Background launch startup rejection MUST return immediate error instead of fake ok:true!
	if _, err := be.AgentRun(ctx, AgentRunRequest{
		SessionID:  sess.id,
		AgentID:    "codex",
		Prompt:     "FAIL_STARTUP",
		Background: true,
	}); err == nil || !strings.Contains(err.Error(), "allowed roots") {
		t.Fatalf("expected startup policy error on background launch, got %v", err)
	}

	// 2. Valid Background=true launch returns immediately once session_init arrives!
	t0 := time.Now()
	launchRes, err := be.AgentRun(ctx, AgentRunRequest{
		SessionID:  sess.id,
		AgentID:    "codex",
		Prompt:     "refactor 50 files",
		Background: true,
	})
	if err != nil {
		t.Fatalf("AgentRun(Background=true) failed: %v", err)
	}
	if time.Since(t0) > 1*time.Second {
		t.Fatalf("Background=true launch took too long: %v", time.Since(t0))
	}
	if cancelSentOnLaunch.Load() {
		t.Fatal("Background=true launch must NOT send AgentMsgCancel on detach")
	}
	bgTaskID, _ := launchRes["task_id"].(string)
	if bgTaskID == "" || launchRes["remote_session_id"] != "conv-bg-long-1" || launchRes["status"] != protocol.AgentTaskStatusRunning {
		t.Fatalf("unexpected background launch response: %+v", launchRes)
	}

	// 3. Non-blocking poll by task_id (TimeoutSec=0) collects buffered replay output and returns status="running" immediately!
	pollRes, err := be.AgentRun(ctx, AgentRunRequest{
		SessionID:  sess.id,
		TaskID:     bgTaskID,
		TimeoutSec: 0,
	})
	if err != nil {
		t.Fatalf("non-blocking task_id poll failed: %v", err)
	}
	if pollRes["status"] != protocol.AgentTaskStatusRunning || pollRes["partial_output"] != "Step 1 complete. Step 2 running..." {
		t.Fatalf("unexpected non-blocking task_id poll response: %+v", pollRes)
	}

	// 4. Bounded wait poll by task_id (TimeoutSec=10) collects replay + live completion when task finishes!
	go func() {
		time.Sleep(40 * time.Millisecond)
		close(finishTaskCh)
	}()
	finalRes, err := be.AgentRun(ctx, AgentRunRequest{
		SessionID:  sess.id,
		TaskID:     bgTaskID,
		TimeoutSec: 10,
	})
	if err != nil {
		t.Fatalf("blocking task_id completion poll failed: %v", err)
	}
	if okVal, _ := finalRes["ok"].(bool); !okVal || finalRes["status"] != protocol.AgentTaskStatusDone || finalRes["output"] != "Step 1 complete. Step 2 running... Done!" {
		t.Fatalf("unexpected final task_id response: %+v", finalRes)
	}

	// 5. Unknown task_id returns error cleanly.
	if _, err := be.AgentRun(ctx, AgentRunRequest{
		SessionID: sess.id,
		TaskID:    "nonexistent-task-id",
	}); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected task_not_found error, got %v", err)
	}

	// 6. Cancel by task_id + Cancel=true sends AgentMsgTaskCancel!
	cancelRes, err := be.AgentRun(ctx, AgentRunRequest{
		SessionID: sess.id,
		TaskID:    bgTaskID,
		Cancel:    true,
	})
	if err != nil {
		t.Fatalf("task_id cancel failed: %v", err)
	}
	if cancelled, _ := cancelRes["cancelled"].(bool); !cancelled || cancelledByTaskID.Load() != bgTaskID {
		t.Fatalf("expected task_id=%s to be cancelled, got res=%+v wire=%v", bgTaskID, cancelRes, cancelledByTaskID.Load())
	}
}
