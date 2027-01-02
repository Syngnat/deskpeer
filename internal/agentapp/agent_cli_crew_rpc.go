package agentapp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

func isCoordinatorOrchAction(action string) bool {
	switch action {
	case agentcli.OrchActionStatus,
		agentcli.OrchActionAgents,
		agentcli.OrchActionTaskCreate,
		agentcli.OrchActionTaskList,
		agentcli.OrchActionTaskUpdate,
		agentcli.OrchActionWorkerStart,
		agentcli.OrchActionFanout,
		agentcli.OrchActionSend,
		agentcli.OrchActionReply,
		agentcli.OrchActionWorkerRead,
		agentcli.OrchActionWorkerStop,
		agentcli.OrchActionWorkerRelease,
		agentcli.OrchActionMergeCheck,
		agentcli.OrchActionMergeRun,
		agentcli.OrchActionGateAskUser,
		agentcli.OrchActionFinish:
		return true
	default:
		return false
	}
}

func isWorkerOrchAction(action string) bool {
	switch action {
	case agentcli.OrchActionNote,
		agentcli.OrchActionAsk,
		agentcli.OrchActionDone,
		agentcli.OrchActionInbox:
		return true
	default:
		return false
	}
}

func writeOrchHTTPJSON(w http.ResponseWriter, statusCode int, resp agentcli.OrchRPCResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(resp)
}

func (m *agentCrewManager) serveOrchRPC(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeOrchHTTPJSON(w, http.StatusMethodNotAllowed, agentcli.OrchRPCResponse{
			OK: false, ErrorCode: "method_not_allowed", Error: "POST required",
		})
		return
	}
	authHdr := strings.TrimSpace(r.Header.Get("Authorization"))
	const bearerPrefix = "Bearer "
	if len(authHdr) <= len(bearerPrefix) || !strings.EqualFold(authHdr[:len(bearerPrefix)], bearerPrefix) {
		writeOrchHTTPJSON(w, http.StatusUnauthorized, agentcli.OrchRPCResponse{
			OK: false, ErrorCode: "unauthorized", Error: "missing Bearer capability token",
		})
		return
	}
	tok, ok := m.verifyCapabilityToken(strings.TrimSpace(authHdr[len(bearerPrefix):]))
	if !ok {
		writeOrchHTTPJSON(w, http.StatusUnauthorized, agentcli.OrchRPCResponse{
			OK: false, ErrorCode: "unauthorized", Error: "invalid or revoked DESKPEER_ORCH_TOKEN",
		})
		return
	}

	rawBody, err := io.ReadAll(io.LimitReader(r.Body, maxOrchRPCBodyBytes+1))
	if err != nil || len(rawBody) > maxOrchRPCBodyBytes {
		writeOrchHTTPJSON(w, http.StatusBadRequest, agentcli.OrchRPCResponse{
			OK: false, ErrorCode: "invalid_request", Error: "invalid or oversized request payload",
		})
		return
	}
	var req agentcli.OrchRPCRequest
	if err := json.Unmarshal(rawBody, &req); err != nil {
		writeOrchHTTPJSON(w, http.StatusBadRequest, agentcli.OrchRPCResponse{
			OK: false, ErrorCode: "invalid_json", Error: err.Error(),
		})
		return
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if strings.TrimSpace(req.CrewID) != "" && strings.TrimSpace(req.CrewID) != tok.crewID {
		writeOrchHTTPJSON(w, http.StatusForbidden, agentcli.OrchRPCResponse{
			OK: false, Action: action, ErrorCode: "forbidden", Error: "capability token is not scoped to requested crew_id",
		})
		return
	}
	crew, exists := m.Get(tok.crewID)
	if !exists {
		writeOrchHTTPJSON(w, http.StatusNotFound, agentcli.OrchRPCResponse{
			OK: false, Action: action, ErrorCode: "crew_not_found", Error: "crew run not found",
		})
		return
	}

	switch tok.role {
	case protocol.AgentCrewRoleCoordinator:
		if !isCoordinatorOrchAction(action) {
			writeOrchHTTPJSON(w, http.StatusForbidden, agentcli.OrchRPCResponse{
				OK: false, Action: action, ErrorCode: "forbidden", Error: fmt.Sprintf("action %q is not valid for coordinator role", action),
			})
			return
		}
		resp, status := crew.handleCoordinatorOrchRPC(r.Context(), action, req)
		writeOrchHTTPJSON(w, status, resp)

	case protocol.AgentCrewRoleWorker:
		if !isWorkerOrchAction(action) {
			writeOrchHTTPJSON(w, http.StatusForbidden, agentcli.OrchRPCResponse{
				OK: false, Action: action, ErrorCode: "forbidden", Error: fmt.Sprintf("worker capability token is forbidden from invoking %q", action),
			})
			return
		}
		if strings.TrimSpace(req.CallerDispatchID) != "" && strings.TrimSpace(req.CallerDispatchID) != tok.dispatchID {
			writeOrchHTTPJSON(w, http.StatusForbidden, agentcli.OrchRPCResponse{
				OK: false, Action: action, ErrorCode: "forbidden", Error: "caller_dispatch_id mismatch for worker token",
			})
			return
		}
		if strings.TrimSpace(req.TaskID) != "" && strings.TrimSpace(req.TaskID) != tok.taskID {
			writeOrchHTTPJSON(w, http.StatusForbidden, agentcli.OrchRPCResponse{
				OK: false, Action: action, ErrorCode: "forbidden", Error: "task_id mismatch for worker token",
			})
			return
		}
		resp, status := crew.handleWorkerOrchRPC(r.Context(), tok, action, req)
		writeOrchHTTPJSON(w, status, resp)

	default:
		writeOrchHTTPJSON(w, http.StatusForbidden, agentcli.OrchRPCResponse{
			OK: false, Action: action, ErrorCode: "forbidden", Error: "unrecognized capability token role",
		})
	}
}

func (c *managedCrewRun) handleCoordinatorOrchRPC(ctx context.Context, action string, req agentcli.OrchRPCRequest) (agentcli.OrchRPCResponse, int) {
	switch action {
	case agentcli.OrchActionStatus:
		c.mu.Lock()
		snap := c.snapshotLocked()
		c.mu.Unlock()
		return agentcli.OrchRPCResponse{OK: true, Action: action, Crew: &snap}, http.StatusOK

	case agentcli.OrchActionAgents:
		return agentcli.OrchRPCResponse{OK: true, Action: action, Agents: c.allowedAgentDescriptors()}, http.StatusOK

	case agentcli.OrchActionTaskCreate:
		c.mu.Lock()
		node, err := c.createOrUpsertTaskLocked("", req.Title, req.Spec, req.Deps, req.AgentID, req.Role)
		if err == nil {
			err = c.validateDAGAndRecomputeLocked()
		}
		if err != nil {
			c.mu.Unlock()
			return agentcli.OrchRPCResponse{OK: false, Action: action, ErrorCode: "invalid_dag", Error: err.Error()}, http.StatusBadRequest
		}
		tCopy := node.data
		c.mu.Unlock()
		snap := c.broadcastSnapshot("")
		return agentcli.OrchRPCResponse{OK: true, Action: action, Task: &tCopy, Crew: &snap}, http.StatusOK

	case agentcli.OrchActionTaskList:
		c.mu.Lock()
		c.recomputeTaskReadinessLocked()
		var list []protocol.AgentCrewTask
		for _, tn := range c.tasks {
			if req.ReadyOnly && tn.data.Status != protocol.AgentCrewTaskStatusReady {
				continue
			}
			tCopy := tn.data
			tCopy.Deps = append([]string(nil), tn.data.Deps...)
			list = append(list, tCopy)
		}
		c.mu.Unlock()
		return agentcli.OrchRPCResponse{OK: true, Action: action, Tasks: list}, http.StatusOK

	case agentcli.OrchActionTaskUpdate:
		c.mu.Lock()
		tn, ok := c.taskByID[strings.TrimSpace(req.TaskID)]
		if !ok {
			c.mu.Unlock()
			return agentcli.OrchRPCResponse{OK: false, Action: action, ErrorCode: "task_not_found", Error: "task not found"}, http.StatusNotFound
		}
		if st := strings.ToLower(strings.TrimSpace(req.Status)); st != "" {
			if !protocol.IsValidAgentCrewTaskStatus(st) {
				c.mu.Unlock()
				return agentcli.OrchRPCResponse{OK: false, Action: action, ErrorCode: "invalid_status", Error: "invalid task status"}, http.StatusBadRequest
			}
			tn.data.Status = st
		}
		if strings.TrimSpace(req.Result) != "" {
			tn.data.Result = clampCrewNote(req.Result)
		}
		c.recomputeTaskReadinessLocked()
		tCopy := tn.data
		c.mu.Unlock()
		snap := c.broadcastSnapshot("")
		return agentcli.OrchRPCResponse{OK: true, Action: action, Task: &tCopy, Crew: &snap}, http.StatusOK

	case agentcli.OrchActionWorkerStart:
		wk, err := c.startWorkerForTask(ctx, crewDispatchSpec{
			TaskID:       req.TaskID,
			AgentID:      req.AgentID,
			Model:        req.Model,
			WorktreeMode: req.WorktreeMode,
			Label:        req.Label,
			KeepOpen:     req.KeepOpen,
			RetryOf:      req.RetryOf,
		})
		if err != nil {
			return agentcli.OrchRPCResponse{OK: false, Action: action, ErrorCode: crewErrCode(err, "worker_start_failed"), Error: err.Error()}, http.StatusBadRequest
		}
		c.mu.Lock()
		snap := c.snapshotLocked()
		c.mu.Unlock()
		return agentcli.OrchRPCResponse{OK: true, Action: action, Worker: &wk, Crew: &snap}, http.StatusOK

	case agentcli.OrchActionFanout:
		return c.handleOrchFanout(ctx, req)

	case agentcli.OrchActionSend:
		msg, err := c.deliverCoordinatorSend(req.To, req.Body, req.Interrupt, "coordinator")
		if err != nil {
			return agentcli.OrchRPCResponse{OK: false, Action: action, ErrorCode: crewErrCode(err, "send_failed"), Error: err.Error()}, http.StatusBadRequest
		}
		snap := c.broadcastSnapshot("")
		return agentcli.OrchRPCResponse{OK: true, Action: action, Message: msg, Crew: &snap}, http.StatusOK

	case agentcli.OrchActionReply:
		replyID, err := c.deliverCoordinatorReply(req.ReplyToID, req.Body)
		if err != nil {
			return agentcli.OrchRPCResponse{OK: false, Action: action, ErrorCode: crewErrCode(err, "reply_failed"), Error: err.Error()}, http.StatusBadRequest
		}
		snap := c.broadcastSnapshot("")
		return agentcli.OrchRPCResponse{OK: true, Action: action, ReplyID: replyID, Message: "Delivered reply and woke worker.", Crew: &snap}, http.StatusOK

	case agentcli.OrchActionWorkerRead:
		wk, transcript, err := c.readWorkerTranscript(req.DispatchID, req.Limit)
		if err != nil {
			return agentcli.OrchRPCResponse{OK: false, Action: action, ErrorCode: "worker_not_found", Error: err.Error()}, http.StatusNotFound
		}
		return agentcli.OrchRPCResponse{OK: true, Action: action, Worker: &wk, Transcript: transcript}, http.StatusOK

	case agentcli.OrchActionWorkerStop:
		wk, err := c.stopCrewWorker(req.DispatchID)
		if err != nil {
			return agentcli.OrchRPCResponse{OK: false, Action: action, ErrorCode: "worker_not_found", Error: err.Error()}, http.StatusNotFound
		}
		snap := c.broadcastSnapshot("")
		return agentcli.OrchRPCResponse{OK: true, Action: action, Worker: &wk, Crew: &snap}, http.StatusOK

	case agentcli.OrchActionWorkerRelease:
		wk, err := c.releaseCrewWorker(req.DispatchID)
		if err != nil {
			return agentcli.OrchRPCResponse{OK: false, Action: action, ErrorCode: "worker_not_found", Error: err.Error()}, http.StatusNotFound
		}
		snap := c.broadcastSnapshot("")
		return agentcli.OrchRPCResponse{OK: true, Action: action, Worker: &wk, Crew: &snap}, http.StatusOK

	case agentcli.OrchActionMergeCheck, agentcli.OrchActionMergeRun:
		mergeCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		rep, err := c.runCrewIntegrationMerge(mergeCtx, req.Worktrees)
		if err != nil {
			return agentcli.OrchRPCResponse{OK: false, Action: action, ErrorCode: "merge_failed", Error: err.Error()}, http.StatusBadRequest
		}
		c.mu.Lock()
		snap := c.snapshotLocked()
		c.mu.Unlock()
		return agentcli.OrchRPCResponse{OK: true, Action: action, MergeReport: &rep, Message: rep.Summary, Crew: &snap}, http.StatusOK

	case agentcli.OrchActionGateAskUser:
		gate := c.openUserDecisionGate(req.Question, req.Options, req.TaskID, req.DispatchID)
		snap := c.broadcastSnapshot("")
		return agentcli.OrchRPCResponse{OK: true, Action: action, Gate: &gate, Crew: &snap, Message: "Opened user decision gate; end your turn now to wait at 0 tokens."}, http.StatusOK

	case agentcli.OrchActionFinish:
		return c.handleOrchFinish(ctx, req)

	default:
		return agentcli.OrchRPCResponse{OK: false, Action: action, ErrorCode: "unsupported_action", Error: "unsupported action"}, http.StatusBadRequest
	}
}

func (c *managedCrewRun) handleWorkerOrchRPC(_ context.Context, tok crewCapabilityToken, action string, req agentcli.OrchRPCRequest) (agentcli.OrchRPCResponse, int) {
	switch action {
	case agentcli.OrchActionNote:
		text := strings.TrimSpace(req.Text)
		if text == "" || utf8.RuneCountInString(text) > agentcli.OrchMaxNoteRunes {
			return agentcli.OrchRPCResponse{
				OK: false, Action: action, ErrorCode: "invalid_note",
				Error: fmt.Sprintf("note must be 1..%d characters", agentcli.OrchMaxNoteRunes),
			}, http.StatusBadRequest
		}
		c.mu.Lock()
		wn, ok := c.workerByID[tok.dispatchID]
		if !ok || wn.data.TaskID != tok.taskID {
			c.mu.Unlock()
			return agentcli.OrchRPCResponse{OK: false, Action: action, ErrorCode: "forbidden", Error: "worker dispatch binding mismatch"}, http.StatusForbidden
		}
		wn.data.ProgressNote = clampCrewNote(text)
		wn.data.UpdatedAt = c.mgr.nowUnix()
		if tn, tOK := c.taskByID[tok.taskID]; tOK {
			tn.data.ProgressNote = wn.data.ProgressNote
		}
		wCopy := wn.data
		c.mu.Unlock()
		// Passive progress update: broadcast snapshot WITHOUT waking Coordinator!
		c.broadcastSnapshot("")
		return agentcli.OrchRPCResponse{OK: true, Action: action, Worker: &wCopy, Message: "Progress note recorded."}, http.StatusOK

	case agentcli.OrchActionAsk:
		q := strings.TrimSpace(req.Question)
		if q == "" {
			return agentcli.OrchRPCResponse{OK: false, Action: action, ErrorCode: "invalid_question", Error: "question is required"}, http.StatusBadRequest
		}
		var wakeTurn func()
		mailID := "mail-" + protocol.NewID()[:10]
		c.mu.Lock()
		wn, ok := c.workerByID[tok.dispatchID]
		if !ok || wn.data.TaskID != tok.taskID {
			c.mu.Unlock()
			return agentcli.OrchRPCResponse{OK: false, Action: action, ErrorCode: "forbidden", Error: "worker dispatch binding mismatch"}, http.StatusForbidden
		}
		now := c.mgr.nowUnix()
		wn.waitingReply = true
		wn.data.LatestMail = clampCrewNote(q)
		wn.data.ProgressNote = clampCrewNote("Asked Coordinator: " + q)
		wn.data.UpdatedAt = now
		c.mailLookup[mailID] = crewMailOrigin{dispatchID: tok.dispatchID, taskID: tok.taskID, kind: "ask"}
		mail := &agentcli.OrchMailItem{
			ID:        mailID,
			From:      tok.dispatchID,
			To:        protocol.AgentCrewRoleCoordinator,
			Kind:      "ask",
			Body:      q,
			Options:   append([]string(nil), req.Options...),
			CreatedAt: now,
		}
		evLine := fmt.Sprintf("Worker %s (%s) asked [id=%s]: %s", tok.dispatchID, wn.data.Label, mailID, q)
		if c.enqueueCoordinatorEventLocked(mail, evLine, "worker_ask", false) {
			wakeTurn = c.prepareCoordinatorWakeTurnLocked()
		}
		c.mu.Unlock()
		c.broadcastSnapshot("")
		if wakeTurn != nil {
			go wakeTurn()
		}
		return agentcli.OrchRPCResponse{OK: true, Action: action, ReplyID: mailID, Message: "Question queued for Coordinator."}, http.StatusOK

	case agentcli.OrchActionDone:
		return c.handleWorkerOrchDone(tok, req)

	case agentcli.OrchActionInbox:
		c.mu.Lock()
		wn, ok := c.workerByID[tok.dispatchID]
		if !ok || wn.data.TaskID != tok.taskID {
			c.mu.Unlock()
			return agentcli.OrchRPCResponse{OK: false, Action: action, ErrorCode: "forbidden", Error: "worker dispatch binding mismatch"}, http.StatusForbidden
		}
		items := append([]agentcli.OrchMailItem(nil), c.workerInbox[tok.dispatchID]...)
		delete(c.workerInbox, tok.dispatchID)
		wn.queuedFollowUp = false
		c.mu.Unlock()
		return agentcli.OrchRPCResponse{OK: true, Action: action, Inbox: items}, http.StatusOK

	default:
		return agentcli.OrchRPCResponse{OK: false, Action: action, ErrorCode: "forbidden", Error: "forbidden action"}, http.StatusForbidden
	}
}
