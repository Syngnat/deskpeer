package mcpsrv

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/mobilebridge"
	"syngnat.top/deskpeer/internal/protocol"
)

func newP2TestLiveSession(t *testing.T, id string) (*LiveBackend, *mcpSession) {
	t.Helper()
	b := NewLiveBackend(ServerConfig{}, time.Minute)
	t.Cleanup(b.Close)

	sessCtx, cancel := context.WithCancel(context.Background())
	s := &mcpSession{
		id:             id,
		device:         client.Device{ID: "dev-win-1", Name: "Workstation", Platform: "windows", Online: true},
		kind:           SessionKindOmni,
		connectedAt:    time.Now(),
		lastActive:     time.Now(),
		ctx:            sessCtx,
		cancel:         cancel,
		monitors:       []protocol.MonitorInfo{{ID: 1, Name: "Primary", Width: 1920, Height: 1080, Primary: true}},
		activeMonitorID: 1,
		lastShotWidth:  1920,
		lastShotHeight: 1080,
		permissions:    protocol.AllPermissions(),
		permissionsReceived: true,
		clipAppliedCh:  make(map[string]chan bool),
		shotWaiters:    make(map[string]chan screenshotOutcome),
		shotReqMeta:    make(map[string]screenshotRequestMeta),
		shotAssemblies: make(map[string]*screenshotAssembly),
		ctrlWaiters:    make(map[string]chan protocol.ControlMessage),
		fsWaiters:      make(map[string]chan filetransfer.FSMessage),
		fsHelloCh:      make(chan struct{}),
		fileDoneCh:     make(map[string]chan filetransfer.Event),
		termReadyCh:    make(chan struct{}),
		termNotifyCh:   make(chan struct{}, 1),
	}
	s.permissions.Terminal = true
	s.permissions.AgentCLI = true
	s.permissions.PortForward = true

	b.mu.Lock()
	b.sessions[id] = s
	b.mu.Unlock()
	return b, s
}

func runRPCExchange(t *testing.T, srv *Server, reqs ...map[string]any) []rpcResponse {
	t.Helper()
	var in bytes.Buffer
	for _, r := range reqs {
		raw, err := json.Marshal(r)
		if err != nil {
			t.Fatalf("marshal rpc request: %v", err)
		}
		in.Write(raw)
		in.WriteByte('\n')
	}
	var out bytes.Buffer
	if err := srv.Serve(context.Background(), &in, &out); err != nil {
		t.Fatalf("Serve failed: %v", err)
	}
	var resps []rpcResponse
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var resp rpcResponse
		if err := json.Unmarshal([]byte(line), &resp); err != nil {
			t.Fatalf("unmarshal rpc response %q: %v", line, err)
		}
		resps = append(resps, resp)
	}
	return resps
}

func TestP2ToolsRegisteredAndReadOnlyGated(t *testing.T) {
	b, _ := newP2TestLiveSession(t, "s-ro")
	srv := NewServer(ServerConfig{ReadOnly: true}, b)

	defs := srv.toolDefinitions()
	names := make(map[string]bool, len(defs))
	for _, d := range defs {
		names[d.Name] = true
	}

	requiredTools := []string{
		"deskpeer_ocr",
		"deskpeer_wait_for",
		"deskpeer_move_window_to_monitor",
		"deskpeer_ui_action",
		"deskpeer_shell_start",
		"deskpeer_shell_write",
		"deskpeer_shell_read",
		"deskpeer_shell_close",
		"deskpeer_files_stat",
		"deskpeer_files_search",
		"deskpeer_files_move",
		"deskpeer_files_patch",
		"deskpeer_files_delete",
		"deskpeer_job_start",
		"deskpeer_job_status",
		"deskpeer_job_cancel",
		"deskpeer_mobile_list",
		"deskpeer_mobile_screenshot",
		"deskpeer_mobile_ui_tree",
		"deskpeer_mobile_action",
	}
	for _, name := range requiredTools {
		if !names[name] {
			t.Fatalf("missing tool definition %q", name)
		}
	}

	mutatingP2 := []string{
		"deskpeer_move_window_to_monitor",
		"deskpeer_ui_action",
		"deskpeer_shell_start",
		"deskpeer_shell_write",
		"deskpeer_shell_close",
		"deskpeer_files_move",
		"deskpeer_files_patch",
		"deskpeer_files_delete",
		"deskpeer_job_start",
		"deskpeer_job_cancel",
		"deskpeer_mobile_action",
	}
	for _, name := range mutatingP2 {
		res := srv.callTool(context.Background(), name, json.RawMessage(`{}`))
		if !res.IsError || !strings.Contains(res.Content[0].Text, "--readonly") {
			t.Fatalf("expected --readonly block for %s, got %+v", name, res)
		}
	}

	// Read-only tools must not be rejected by --readonly.
	res := srv.callTool(context.Background(), "deskpeer_job_status", json.RawMessage(`{}`))
	if res.IsError {
		t.Fatalf("expected deskpeer_job_status allowed in --readonly, got %+v", res)
	}
}

func TestP2DiffScreenshotZeroVisionTokens(t *testing.T) {
	b, s := newP2TestLiveSession(t, "s-diff")
	var seq atomic.Int32
	s.controlSendFn = func(msg protocol.ControlMessage) error {
		if msg.Type != protocol.ControlScreenshotRequest {
			return nil
		}
		if !msg.DiffOnly {
			t.Errorf("expected diff_only=true on request")
		}
		n := seq.Add(1)
		go func() {
			if n == 1 {
				changedFalse := false
				raw, _ := json.Marshal(protocol.ControlMessage{
					Type:        protocol.ControlScreenshotChunk,
					RequestID:   msg.RequestID,
					MonitorID:   1,
					Width:       1920,
					Height:      1080,
					MimeType:    "image/jpeg",
					Total:       0,
					ChunkIdx:    0,
					ChunkCnt:    1,
					DiffOnly:    true,
					Changed:     &changedFalse,
					ChangeRatio: 0,
				})
				s.handleControlMessage(raw)
				return
			}
			changedTrue := true
			imgBytes := []byte("fake-jpeg-bytes")
			raw, _ := json.Marshal(protocol.ControlMessage{
				Type:        protocol.ControlScreenshotChunk,
				RequestID:   msg.RequestID,
				MonitorID:   1,
				Width:       200,
				Height:      100,
				MimeType:    "image/jpeg",
				Total:       int64(len(imgBytes)),
				ChunkIdx:    0,
				ChunkCnt:    1,
				Data:        base64.StdEncoding.EncodeToString(imgBytes),
				DiffOnly:    true,
				Changed:     &changedTrue,
				ChangeRatio: 0.12,
				CropX:       400,
				CropY:       300,
				CropW:       200,
				CropH:       100,
			})
			s.handleControlMessage(raw)
		}()
		return nil
	}

	srv := NewServer(ServerConfig{}, b)

	// 1. Unchanged frame -> text-only metadata, NO image block.
	res1 := srv.callTool(context.Background(), "deskpeer_screenshot", json.RawMessage(`{"session_id":"s-diff","diff_only":true}`))
	if res1.IsError {
		t.Fatalf("unchanged diff screenshot failed: %+v", res1)
	}
	if len(res1.Content) != 1 || res1.Content[0].Type != "text" {
		t.Fatalf("expected 1 text content block (0 image tokens), got %+v", res1.Content)
	}
	if !strings.Contains(res1.Content[0].Text, `"changed": false`) {
		t.Fatalf("expected changed=false in metadata, got %s", res1.Content[0].Text)
	}

	// 2. Partial diff -> image + text with auto-crop offset, keeping full 1920x1080 coord space.
	res2 := srv.callTool(context.Background(), "deskpeer_screenshot", json.RawMessage(`{"session_id":"s-diff","diff_only":true}`))
	if res2.IsError {
		t.Fatalf("partial diff screenshot failed: %+v", res2)
	}
	if len(res2.Content) != 2 || res2.Content[0].Type != "image" {
		t.Fatalf("expected image + text for changed diff, got %+v", res2.Content)
	}
	if !strings.Contains(res2.Content[1].Text, `"change_ratio": 0.12`) || !strings.Contains(res2.Content[1].Text, `"x": 400`) {
		t.Fatalf("expected diff crop metadata, got %s", res2.Content[1].Text)
	}
	s.mu.Lock()
	lw, lh := s.lastShotWidth, s.lastShotHeight
	s.mu.Unlock()
	if lw != 1920 || lh != 1080 {
		t.Fatalf("diff crop overwrote native monitor coord space: got %dx%d", lw, lh)
	}
}

func TestP2OCRAndWaitForModes(t *testing.T) {
	b, s := newP2TestLiveSession(t, "s-wait")
	var ocrCalls, treeCalls, shotCalls atomic.Int32
	s.controlSendFn = func(msg protocol.ControlMessage) error {
		go func() {
			switch msg.Type {
			case protocol.ControlOCRRequest:
				n := ocrCalls.Add(1)
				blocks := []protocol.OCRTextBlock{{Text: "Loading...", X: 10, Y: 10, Width: 80, Height: 20, CenterX: 50, CenterY: 20}}
				if n >= 2 {
					blocks = append(blocks, protocol.OCRTextBlock{Text: "Deploy Succeeded", X: 100, Y: 200, Width: 160, Height: 24, CenterX: 180, CenterY: 212})
				}
				raw, _ := json.Marshal(protocol.ControlMessage{
					Type:      protocol.ControlOCRResult,
					RequestID: msg.RequestID,
					MonitorID: 1,
					Width:     1920,
					Height:    1080,
					OCRBlocks: blocks,
				})
				s.handleControlMessage(raw)
			case protocol.ControlUITreeRequest:
				n := treeCalls.Add(1)
				var nodes []protocol.UITreeNode
				if n >= 2 {
					nodes = []protocol.UITreeNode{{ID: "btn-ok", Role: "button", Name: "Confirm Save", CenterX: 600, CenterY: 400}}
				}
				raw, _ := json.Marshal(protocol.ControlMessage{
					Type:      protocol.ControlUITreeResult,
					RequestID: msg.RequestID,
					UINodes:   nodes,
				})
				s.handleControlMessage(raw)
			case protocol.ControlScreenshotRequest:
				n := shotCalls.Add(1)
				changedVal := n == 1
				if !msg.DiffOnly {
					changedVal = true
				}
				var data string
				var total int64
				if changedVal {
					rawImg := []byte("jpg")
					data = base64.StdEncoding.EncodeToString(rawImg)
					total = int64(len(rawImg))
				}
				raw, _ := json.Marshal(protocol.ControlMessage{
					Type:        protocol.ControlScreenshotChunk,
					RequestID:   msg.RequestID,
					MonitorID:   1,
					Width:       1920,
					Height:      1080,
					MimeType:    "image/jpeg",
					Total:       total,
					ChunkIdx:    0,
					ChunkCnt:    1,
					Data:        data,
					DiffOnly:    msg.DiffOnly,
					Changed:     &changedVal,
					ChangeRatio: func() float64 { if changedVal { return 0.5 }; return 0 }(),
				})
				s.handleControlMessage(raw)
			}
		}()
		return nil
	}

	ocrRes, err := b.OCR(context.Background(), OCRRequest{SessionID: "s-wait"})
	if err != nil || ocrRes.Count != 1 || ocrRes.FullText != "Loading..." {
		t.Fatalf("unexpected first OCR result: %+v err=%v", ocrRes, err)
	}

	// Wait for OCR text (second poll matches).
	wOCR, err := b.WaitFor(context.Background(), WaitForRequest{
		SessionID: "s-wait",
		Mode:      "ocr_text",
		Query:     "deploy succeeded",
		TimeoutMs: 3000,
		PollMs:    250,
	})
	if err != nil || !wOCR.Matched || wOCR.MatchedText == nil || wOCR.MatchedText.CenterX != 180 {
		t.Fatalf("unexpected wait_for ocr_text: %+v err=%v", wOCR, err)
	}

	// Wait for UI node (second poll matches).
	wUI, err := b.WaitFor(context.Background(), WaitForRequest{
		SessionID: "s-wait",
		Mode:      "ui_node",
		Query:     "confirm",
		Role:      "button",
		TimeoutMs: 3000,
		PollMs:    250,
	})
	if err != nil || !wUI.Matched || wUI.MatchedNode == nil || wUI.MatchedNode.ID != "btn-ok" {
		t.Fatalf("unexpected wait_for ui_node: %+v err=%v", wUI, err)
	}

	// Wait for screen_stable with return_screenshot=true.
	wStable, err := b.WaitFor(context.Background(), WaitForRequest{
		SessionID:        "s-wait",
		Mode:             "screen_stable",
		TimeoutMs:        4000,
		PollMs:           250,
		StableMs:         400,
		ReturnScreenshot: true,
	})
	if err != nil || !wStable.Matched || wStable.Screenshot == nil || wStable.Screenshot.Base64 == "" {
		t.Fatalf("unexpected wait_for screen_stable: %+v err=%v", wStable, err)
	}
}

func TestP2MoveWindowAndSemanticUIAction(t *testing.T) {
	b, s := newP2TestLiveSession(t, "s-ui")
	s.controlSendFn = func(msg protocol.ControlMessage) error {
		go func() {
			switch msg.Type {
			case protocol.ControlUIMoveWindow:
				okTrue := true
				raw, _ := json.Marshal(protocol.ControlMessage{
					Type:      protocol.ControlUIMoveResult,
					RequestID: msg.RequestID,
					MonitorID: msg.MonitorID,
					Enabled:   &okTrue,
					Message:   "Moved to virtual monitor",
					UIWindows: []protocol.UIWindowInfo{{ID: "win-1", Title: "Editor", App: "code"}},
				})
				s.handleControlMessage(raw)
			case protocol.ControlUIActionRequest:
				if msg.NodeID == "blocked-node" {
					okFalse := false
					raw, _ := json.Marshal(protocol.ControlMessage{
						Type:      protocol.ControlUIActionResult,
						RequestID: msg.RequestID,
						Enabled:   &okFalse,
						Code:      protocol.ErrorCodePolicyBlocked,
						Message:   "Blocked by host AI app guardrail policy (1password)",
					})
					s.handleControlMessage(raw)
					return
				}
				okTrue := true
				raw, _ := json.Marshal(protocol.ControlMessage{
					Type:      protocol.ControlUIActionResult,
					RequestID: msg.RequestID,
					Enabled:   &okTrue,
					UIActionResult: &protocol.UIActionResult{
						OK:     true,
						NodeID: msg.NodeID,
						Action: msg.UIAction,
						Name:   "Save Button",
					},
				})
				s.handleControlMessage(raw)
			}
		}()
		return nil
	}

	mv, err := b.MoveWindowToMonitor(context.Background(), MoveWindowRequest{
		SessionID: "s-ui",
		Query:     "Editor",
		MonitorID: 2,
	})
	if err != nil || !mv.OK || mv.MonitorID != 2 || mv.Window == nil {
		t.Fatalf("move window failed: %+v err=%v", mv, err)
	}

	act, err := b.UIAction(context.Background(), UIActionRequest{
		SessionID: "s-ui",
		NodeID:    "btn-save",
		Action:    "invoke",
	})
	if err != nil || !act.OK || act.Result == nil || act.Result.Name != "Save Button" {
		t.Fatalf("ui_action failed: %+v err=%v", act, err)
	}

	if _, err := b.UIAction(context.Background(), UIActionRequest{
		SessionID: "s-ui",
		NodeID:    "blocked-node",
		Action:    "invoke",
	}); err == nil || !strings.Contains(err.Error(), "guardrail") {
		t.Fatalf("expected guardrail rejection error, got %v", err)
	}
}

func TestP2PersistentPTYShellLifecycle(t *testing.T) {
	b, s := newP2TestLiveSession(t, "s-pty")
	var sent []protocol.TerminalMessage
	var mu sync.Mutex
	s.terminalSendFn = func(raw string) error {
		var msg protocol.TerminalMessage
		if err := json.Unmarshal([]byte(raw), &msg); err != nil {
			return err
		}
		mu.Lock()
		sent = append(sent, msg)
		mu.Unlock()
		go func() {
			switch msg.Type {
			case protocol.TerminalMsgOpen:
				readyRaw, _ := json.Marshal(protocol.TerminalMessage{
					Type:      protocol.TerminalMsgReady,
					RequestID: msg.RequestID,
					ShellID:   "bash",
					Shell:     "/bin/bash",
					Cols:      msg.Cols,
					Rows:      msg.Rows,
				})
				s.handleTerminalMessage(readyRaw)
				outRaw, _ := json.Marshal(protocol.TerminalMessage{
					Type: protocol.TerminalMsgOutput,
					Data: protocol.EncodeTerminalData([]byte("\x1b[32mwelcome$ \x1b[0m")),
				})
				s.handleTerminalMessage(outRaw)
			case protocol.TerminalMsgInput:
				dec, _ := protocol.DecodeTerminalData(msg.Data)
				reply := "echo:" + string(dec)
				outRaw, _ := json.Marshal(protocol.TerminalMessage{
					Type: protocol.TerminalMsgOutput,
					Data: protocol.EncodeTerminalData([]byte(reply)),
				})
				s.handleTerminalMessage(outRaw)
			}
		}()
		return nil
	}

	started, err := b.ShellStart(context.Background(), ShellStartRequest{
		SessionID:     "s-pty",
		InitialWaitMs: 50,
	})
	if err != nil || !started.OK || started.TermID == "" || !strings.Contains(started.Output, "welcome$") {
		t.Fatalf("shell_start failed: %+v err=%v", started, err)
	}

	waitZero := 50
	written, err := b.ShellWrite(context.Background(), ShellWriteRequest{
		SessionID: "s-pty",
		TermID:    started.TermID,
		Input:     "ls",
		SendEnter: true,
		Signal:    "ctrl_c",
		Cols:      120,
		Rows:      36,
		WaitMs:    &waitZero,
	})
	if err != nil || !written.OK || !strings.Contains(written.Output, "echo:ls") {
		t.Fatalf("shell_write failed: %+v err=%v", written, err)
	}

	// Incremental read should be empty now, while from_start=true returns full history.
	delta, err := b.ShellRead(context.Background(), ShellReadRequest{SessionID: "s-pty", TermID: started.TermID})
	if err != nil || delta.Output != "" {
		t.Fatalf("expected empty delta read, got %+v err=%v", delta, err)
	}
	full, err := b.ShellRead(context.Background(), ShellReadRequest{SessionID: "s-pty", TermID: started.TermID, FromStart: true})
	if err != nil || !strings.Contains(full.Output, "welcome$") || !strings.Contains(full.Output, "echo:ls") {
		t.Fatalf("expected full PTY history on from_start, got %+v err=%v", full, err)
	}

	closed, err := b.ShellClose(context.Background(), ShellCloseRequest{SessionID: "s-pty", TermID: started.TermID})
	if err != nil || closed["closed"] != true {
		t.Fatalf("shell_close failed: %+v err=%v", closed, err)
	}
}

func TestP2ExtendedFilesSuiteAndConfirmGate(t *testing.T) {
	b, s := newP2TestLiveSession(t, "s-fs")
	var lastDelete filetransfer.FSMessage
	s.fsSendFn = func(raw []byte) error {
		req, err := filetransfer.DecodeFSMessage(raw)
		if err != nil {
			return err
		}
		go func() {
			var reply filetransfer.FSMessage
			switch req.Type {
			case filetransfer.FSMsgStat:
				reply = filetransfer.FSMessage{
					Type:      filetransfer.FSMsgStat,
					RequestID: req.RequestID,
					Path:      req.Path,
					Entry:     &filetransfer.FSEntry{Name: "app.conf", Path: req.Path, Size: 128},
					SHA256:    "abc123",
					OK:        true,
				}
			case filetransfer.FSMsgSearch:
				reply = filetransfer.FSMessage{
					Type:      filetransfer.FSMsgSearch,
					RequestID: req.RequestID,
					Path:      req.Path,
					Entries:   []filetransfer.FSEntry{{Name: "main.go", Path: req.Path + "/main.go"}},
					OK:        true,
				}
			case filetransfer.FSMsgRename:
				reply = filetransfer.FSMessage{
					Type:      filetransfer.FSMsgRename,
					RequestID: req.RequestID,
					Path:      req.Path,
					NewPath:   req.NewPath,
					OK:        true,
				}
			case filetransfer.FSMsgPatch:
				reply = filetransfer.FSMessage{
					Type:      filetransfer.FSMsgPatch,
					RequestID: req.RequestID,
					Path:      req.Path,
					Matches:   2,
					SHA256:    "def456",
					OK:        true,
				}
			case filetransfer.FSMsgDelete:
				lastDelete = req
				reply = filetransfer.FSMessage{
					Type:      filetransfer.FSMsgDelete,
					RequestID: req.RequestID,
					OK:        true,
				}
			}
			enc, _ := filetransfer.EncodeFSMessage(reply)
			s.handleFSMessage(enc)
		}()
		return nil
	}

	statRes, err := b.FilesStat(context.Background(), FilesStatRequest{SessionID: "s-fs", Path: "/etc/app.conf"})
	if err != nil || statRes["sha256"] != "abc123" {
		t.Fatalf("files_stat failed: %+v err=%v", statRes, err)
	}
	searchRes, err := b.FilesSearch(context.Background(), FilesSearchRequest{SessionID: "s-fs", Path: "/repo", Query: "*.go"})
	if err != nil || searchRes["count"] != 1 {
		t.Fatalf("files_search failed: %+v err=%v", searchRes, err)
	}
	moveRes, err := b.FilesMove(context.Background(), FilesMoveRequest{SessionID: "s-fs", Path: "/a.txt", NewPath: "/b/a.txt"})
	if err != nil || moveRes["new_path"] != "/b/a.txt" {
		t.Fatalf("files_move failed: %+v err=%v", moveRes, err)
	}
	patchRes, err := b.FilesPatch(context.Background(), FilesPatchRequest{SessionID: "s-fs", Path: "/a.txt", OldText: "foo", NewText: "bar", ReplaceAll: true})
	if err != nil || patchRes["matches"] != 2 {
		t.Fatalf("files_patch failed: %+v err=%v", patchRes, err)
	}

	// Confirm gate must refuse confirm=false.
	if _, err := b.FilesDelete(context.Background(), FilesDeleteRequest{SessionID: "s-fs", Path: "/tmp/old.log", Confirm: false}); err == nil {
		t.Fatal("expected confirm=false to be rejected")
	}
	delRes, err := b.FilesDelete(context.Background(), FilesDeleteRequest{SessionID: "s-fs", Path: "/tmp/old.log", Confirm: true})
	if err != nil || delRes["use_trash"] != true || !lastDelete.UseTrash || !lastDelete.Confirm {
		t.Fatalf("files_delete default use_trash failed: %+v wire=%+v err=%v", delRes, lastDelete, err)
	}
}

type stubJobBackend struct {
	Backend
	shellFn func(ctx context.Context, req ShellExecRequest) (ShellExecResponse, error)
}

func (s *stubJobBackend) ShellExec(ctx context.Context, req ShellExecRequest) (ShellExecResponse, error) {
	return s.shellFn(ctx, req)
}
func (s *stubJobBackend) ListSessions() []SessionSummary { return nil }
func (s *stubJobBackend) Close()                         {}

func TestP2AsyncJobsStartStatusCancel(t *testing.T) {
	release := make(chan struct{})
	stub := &stubJobBackend{
		shellFn: func(ctx context.Context, req ShellExecRequest) (ShellExecResponse, error) {
			if req.Command == "block" {
				select {
				case <-release:
					return ShellExecResponse{Output: "released", ExitCode: 0}, nil
				case <-ctx.Done():
					return ShellExecResponse{}, ctx.Err()
				}
			}
			return ShellExecResponse{Output: "ok:" + req.Command, ExitCode: 0}, nil
		},
	}
	srv := NewServer(ServerConfig{}, stub)

	startRes := srv.callTool(context.Background(), "deskpeer_job_start", json.RawMessage(`{"kind":"shell_exec","session_id":"s1","command":"fast"}`))
	if startRes.IsError {
		t.Fatalf("job_start fast failed: %+v", startRes)
	}
	var fastJob AsyncJobInfo
	_ = json.Unmarshal([]byte(startRes.Content[0].Text), &fastJob)

	statusRes := srv.callTool(context.Background(), "deskpeer_job_status", json.RawMessage(`{"job_id":"`+fastJob.JobID+`","wait_ms":2000}`))
	if statusRes.IsError || !strings.Contains(statusRes.Content[0].Text, `"status": "completed"`) {
		t.Fatalf("expected completed fast job, got %+v", statusRes)
	}

	blockRes := srv.callTool(context.Background(), "deskpeer_job_start", json.RawMessage(`{"kind":"shell_exec","session_id":"s1","command":"block"}`))
	var blockJob AsyncJobInfo
	_ = json.Unmarshal([]byte(blockRes.Content[0].Text), &blockJob)

	cancelRes := srv.callTool(context.Background(), "deskpeer_job_cancel", json.RawMessage(`{"job_id":"`+blockJob.JobID+`"}`))
	if cancelRes.IsError || !strings.Contains(cancelRes.Content[0].Text, `"status": "canceled"`) {
		t.Fatalf("expected canceled block job, got %+v", cancelRes)
	}
	close(release)
}

func TestP2MobileADBBridge(t *testing.T) {
	b, s := newP2TestLiveSession(t, "s-mob")
	s.controlSendFn = func(msg protocol.ControlMessage) error {
		go func() {
			switch msg.Type {
			case protocol.ControlMobileListRequest:
				raw, _ := json.Marshal(protocol.ControlMessage{
					Type:      protocol.ControlMobileListResult,
					RequestID: msg.RequestID,
					MobileDevices: []protocol.MobileDeviceInfo{
						{Serial: "emulator-5554", State: "device", Model: "Pixel_8"},
					},
				})
				s.handleControlMessage(raw)
			case protocol.ControlMobileActionRequest:
				var req mobilebridge.ActionRequest
				_ = json.Unmarshal([]byte(msg.MobilePayload), &req)
				switch req.Action {
				case "screenshot":
					if msg.MobileSerial == "bad-serial" {
						okFalse := false
						raw, _ := json.Marshal(protocol.ControlMessage{
							Type:         protocol.ControlMobileActionResult,
							RequestID:    msg.RequestID,
							MobileSerial: msg.MobileSerial,
							Enabled:      &okFalse,
							Message:      "device bad-serial offline",
						})
						s.handleControlMessage(raw)
						return
					}
					img := []byte("mobile-jpg-bytes")
					raw, _ := json.Marshal(protocol.ControlMessage{
						Type:         protocol.ControlScreenshotChunk,
						RequestID:    msg.RequestID,
						MobileSerial: "emulator-5554",
						Width:        720,
						Height:       1600,
						MimeType:     "image/jpeg",
						Total:        int64(len(img)),
						ChunkIdx:     0,
						ChunkCnt:     1,
						Data:         base64.StdEncoding.EncodeToString(img),
					})
					s.handleControlMessage(raw)
				case "ui_tree":
					okTrue := true
					pl, _ := json.Marshal(mobilebridge.ActionResponse{
						OK:     true,
						Serial: "emulator-5554",
						Action: "ui_tree",
						Nodes:  []protocol.UITreeNode{{ID: "m1", Role: "Button", Name: "Sign In", CenterX: 360, CenterY: 800}},
					})
					raw, _ := json.Marshal(protocol.ControlMessage{
						Type:          protocol.ControlMobileActionResult,
						RequestID:     msg.RequestID,
						MobileSerial:  "emulator-5554",
						Enabled:       &okTrue,
						MobilePayload: string(pl),
					})
					s.handleControlMessage(raw)
				case "tap":
					okTrue := true
					pl, _ := json.Marshal(mobilebridge.ActionResponse{
						OK:      true,
						Serial:  "emulator-5554",
						Action:  "tap",
						Message: "tapped (360, 800)",
					})
					raw, _ := json.Marshal(protocol.ControlMessage{
						Type:          protocol.ControlMobileActionResult,
						RequestID:     msg.RequestID,
						MobileSerial:  "emulator-5554",
						Enabled:       &okTrue,
						MobilePayload: string(pl),
					})
					s.handleControlMessage(raw)
				}
			}
		}()
		return nil
	}

	listRes, err := b.MobileList(context.Background(), MobileListRequest{SessionID: "s-mob"})
	if err != nil || listRes.Count != 1 || listRes.Devices[0].Serial != "emulator-5554" {
		t.Fatalf("mobile_list failed: %+v err=%v", listRes, err)
	}

	shot, err := b.MobileScreenshot(context.Background(), MobileScreenshotRequest{SessionID: "s-mob"})
	if err != nil || shot.Width != 720 || shot.MobileSerial != "emulator-5554" || shot.Base64 == "" {
		t.Fatalf("mobile_screenshot failed: %+v err=%v", shot, err)
	}
	// Verify desktop coordinates were NOT overwritten by 720x1600 mobile shot.
	s.mu.Lock()
	lw, lh := s.lastShotWidth, s.lastShotHeight
	s.mu.Unlock()
	if lw != 1920 || lh != 1080 {
		t.Fatalf("mobile screenshot clobbered desktop coords: %dx%d", lw, lh)
	}

	if _, err := b.MobileScreenshot(context.Background(), MobileScreenshotRequest{SessionID: "s-mob", Serial: "bad-serial"}); err == nil || !strings.Contains(err.Error(), "offline") {
		t.Fatalf("expected immediate error wakeup for failed mobile screenshot, got %v", err)
	}

	tree, err := b.MobileUITree(context.Background(), MobileUITreeRequest{SessionID: "s-mob"})
	if err != nil || tree.Count != 1 || tree.Nodes[0].Name != "Sign In" {
		t.Fatalf("mobile_ui_tree failed: %+v err=%v", tree, err)
	}

	act, err := b.MobileAction(context.Background(), MobileActionRequest{SessionID: "s-mob", Action: "tap", X: 360, Y: 800})
	if err != nil || !act.OK || act.Action != "tap" {
		t.Fatalf("mobile_action failed: %+v err=%v", act, err)
	}
}

func TestP2ResourcesAndPrompts(t *testing.T) {
	dir := t.TempDir()
	guardPath := dir + "/mcp-guardrails.json"
	auditPath := dir + "/mcp-audit-timeline.json"

	pol := hostsession.DefaultMCPGuardrailPolicy()
	pol.AddAppRule(hostsession.MCPGuardrailModeBlacklist, "mysecretapp")
	if err := hostsession.SaveMCPGuardrailPolicy(guardPath, pol); err != nil {
		t.Fatalf("save guardrails: %v", err)
	}
	if err := hostsession.AppendMCPAuditEntry(auditPath, hostsession.MCPAuditEntry{
		Kind:      "guardrail",
		TargetApp: "1password",
		Summary:   "Blocked input on 1password",
		Blocked:   true,
	}); err != nil {
		t.Fatalf("append audit: %v", err)
	}

	b, s := newP2TestLiveSession(t, "s-res")
	s.controlSendFn = func(msg protocol.ControlMessage) error {
		if msg.Type == protocol.ControlUIWindowsRequest {
			go func() {
				raw, _ := json.Marshal(protocol.ControlMessage{
					Type:      protocol.ControlUIWindowsResult,
					RequestID: msg.RequestID,
					UIWindows: []protocol.UIWindowInfo{{ID: "w1", Title: "DeskPeer", App: "deskpeer"}},
				})
				s.handleControlMessage(raw)
			}()
		}
		return nil
	}

	srv := NewServer(ServerConfig{
		GuardrailPath: guardPath,
		AuditPath:     auditPath,
	}, b)

	resps := runRPCExchange(t, srv,
		map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": DefaultProtocolVersion}},
		map[string]any{"jsonrpc": "2.0", "id": 2, "method": "prompts/list"},
		map[string]any{"jsonrpc": "2.0", "id": 3, "method": "prompts/get", "params": map[string]any{"name": "gui_app_automation", "arguments": map[string]any{"device_name": "Workstation", "app_name": "VSCode", "task": "Run tests"}}},
		map[string]any{"jsonrpc": "2.0", "id": 4, "method": "resources/list"},
		map[string]any{"jsonrpc": "2.0", "id": 5, "method": "resources/read", "params": map[string]any{"uri": "deskpeer://guardrails"}},
		map[string]any{"jsonrpc": "2.0", "id": 6, "method": "resources/read", "params": map[string]any{"uri": "deskpeer://audit"}},
		map[string]any{"jsonrpc": "2.0", "id": 7, "method": "resources/read", "params": map[string]any{"uri": "deskpeer://jobs"}},
		map[string]any{"jsonrpc": "2.0", "id": 8, "method": "resources/read", "params": map[string]any{"uri": "deskpeer://windows"}},
	)
	if len(resps) != 8 {
		t.Fatalf("expected 8 RPC responses, got %d", len(resps))
	}
	byID := make(map[string]rpcResponse, len(resps))
	for _, r := range resps {
		byID[string(r.ID)] = r
		if r.Error != nil {
			t.Fatalf("unexpected RPC error on id %s: %+v", string(r.ID), r.Error)
		}
	}

	rawInit, _ := json.Marshal(byID["1"].Result)
	if !strings.Contains(string(rawInit), `"prompts"`) {
		t.Fatalf("initialize missing prompts capability: %s", rawInit)
	}
	rawPrompts, _ := json.Marshal(byID["2"].Result)
	for _, pName := range []string{"cross_machine_qa", "gui_app_automation", "remote_db_tunnel", "remote_support_readonly"} {
		if !strings.Contains(string(rawPrompts), pName) {
			t.Fatalf("prompts/list missing %q: %s", pName, rawPrompts)
		}
	}
	rawPromptGet, _ := json.Marshal(byID["3"].Result)
	if !strings.Contains(string(rawPromptGet), "VSCode") || !strings.Contains(string(rawPromptGet), "deskpeer_ui_action") {
		t.Fatalf("prompts/get unexpected content: %s", rawPromptGet)
	}
	rawGuard, _ := json.Marshal(byID["5"].Result)
	if !strings.Contains(string(rawGuard), "mysecretapp") {
		t.Fatalf("deskpeer://guardrails missing custom rule: %s", rawGuard)
	}
	rawAudit, _ := json.Marshal(byID["6"].Result)
	if !strings.Contains(string(rawAudit), "1password") {
		t.Fatalf("deskpeer://audit missing audit entry: %s", rawAudit)
	}
	rawWins, _ := json.Marshal(byID["8"].Result)
	if !strings.Contains(string(rawWins), "DeskPeer") {
		t.Fatalf("deskpeer://windows missing live window: %s", rawWins)
	}

	// Ensure unused imports stay referenced cleanly.
	_ = errors.New
	_ = io.EOF
}

func TestWaitForScreenChangeTimeoutDoesNotFalsePositive(t *testing.T) {
	b, s := newP2TestLiveSession(t, "s-wait-timeout")
	// Never reply to ControlScreenshotRequest so waitCtx expires while Screenshot is in-flight.
	s.controlSendFn = func(msg protocol.ControlMessage) error {
		return nil
	}

	res, err := b.WaitFor(context.Background(), WaitForRequest{
		SessionID: "s-wait-timeout",
		Mode:      "screen_change",
		TimeoutMs: 500,
		PollMs:    250,
	})
	if err != nil {
		t.Fatalf("expected clean TimedOut response without error, got err=%v", err)
	}
	if res.Matched || !res.TimedOut {
		t.Fatalf("screen_change timeout must NOT false-positive Matched=true, got %+v", res)
	}
}
