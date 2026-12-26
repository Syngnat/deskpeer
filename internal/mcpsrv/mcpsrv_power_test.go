package mcpsrv

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/portforward"
	"syngnat.top/deskpeer/internal/protocol"
)

func newTestLiveBackend(t *testing.T, readOnly bool) *LiveBackend {
	t.Helper()
	be := &LiveBackend{
		cfg: ServerConfig{
			ReadOnly: readOnly,
			Version:  "0.1.60-test",
			Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		},
		idleTimeout:  time.Hour,
		log:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		allowDevices: make(map[string]bool),
		sessions:     make(map[string]*mcpSession),
		stopCh:       make(chan struct{}),
	}
	t.Cleanup(be.Close)
	return be
}

func newTestSession(t *testing.T, id string, dev client.Device, kind string, viewOnly bool) *mcpSession {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return &mcpSession{
		id:             id,
		device:         dev,
		kind:           kind,
		viewOnly:       viewOnly,
		connectedAt:    time.Now(),
		lastActive:     time.Now(),
		ctx:            ctx,
		cancel:         cancel,
		monitors:       []protocol.MonitorInfo{{ID: 1, Name: "Primary", Width: 1920, Height: 1080, Primary: true}},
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
		pfPreboundLn:   make(map[string]net.Listener),
	}
}

func TestReadOnlyEnforcedOnAllNewMutatingToolsAndAllowsReadOnlyPowerTools(t *testing.T) {
	be := &stubBackend{}
	srv := NewServer(ServerConfig{ReadOnly: true, Version: "0.1.60"}, be)
	ctx := context.Background()

	blockedCalls := []struct {
		name string
		args string
	}{
		{"deskpeer_focus_window", `{"device_name":"Workstation","query":"Terminal"}`},
		{"deskpeer_batch_actions", `{"device_name":"Workstation","actions":[{"type":"press","key":"enter"}]}`},
		{"deskpeer_port_forward_start", `{"device_name":"Workstation","remote_port":5432}`},
		{"deskpeer_port_forward_stop", `{"rule_id":"pf-1"}`},
	}
	for _, tc := range blockedCalls {
		res := srv.callTool(ctx, tc.name, json.RawMessage(tc.args))
		if !res.IsError {
			t.Fatalf("expected %s to be blocked in --readonly mode, got %+v", tc.name, res)
		}
		if !strings.Contains(res.Content[0].Text, "--readonly") {
			t.Fatalf("expected --readonly message for %s, got %q", tc.name, res.Content[0].Text)
		}
	}
	if len(be.focused) != 0 || len(be.batched) != 0 || len(be.pfStarted) != 0 || len(be.pfStopped) != 0 {
		t.Fatal("mutating backend methods must never be invoked in --readonly mode")
	}

	allowedCalls := []struct {
		name string
		args string
	}{
		{"deskpeer_list_windows", `{"device_name":"Workstation"}`},
		{"deskpeer_ui_tree", `{"device_name":"Workstation","window_query":"Terminal"}`},
		{"deskpeer_port_forward_list", `{}`},
		{"deskpeer_screenshot", `{"device_name":"Workstation","crop_x":100,"crop_y":200,"crop_w":300,"crop_h":150,"draw_cursor":true}`},
	}
	for _, tc := range allowedCalls {
		res := srv.callTool(ctx, tc.name, json.RawMessage(tc.args))
		if res.IsError {
			t.Fatalf("expected read-only safe tool %s to succeed in --readonly mode, got error: %+v", tc.name, res)
		}
	}
}

func TestWindowUITreeCropCursorAndPostActionScreenshot(t *testing.T) {
	be := newTestLiveBackend(t, false)
	sess := newTestSession(t, "sess-win", client.Device{
		ID:       "dev-win",
		Name:     "Gaming-Workstation",
		Platform: "windows",
		Online:   true,
	}, SessionKindOmni, false)

	var mu sync.Mutex
	var sentCtrl []protocol.ControlMessage
	var sentInputs []input.Event

	sess.inputSendFn = func(ev input.Event) error {
		mu.Lock()
		sentInputs = append(sentInputs, ev)
		mu.Unlock()
		return nil
	}
	sess.controlSendFn = func(msg protocol.ControlMessage) error {
		mu.Lock()
		sentCtrl = append(sentCtrl, msg)
		mu.Unlock()
		go func(m protocol.ControlMessage) {
			var reply protocol.ControlMessage
			switch m.Type {
			case protocol.ControlUIWindowsRequest:
				reply = protocol.ControlMessage{
					Type:      protocol.ControlUIWindowsResult,
					RequestID: m.RequestID,
					UIWindows: []protocol.UIWindowInfo{
						{ID: "0x2001", Title: "Visual Studio Code", App: "Code.exe", PID: 4242, X: 0, Y: 0, Width: 1920, Height: 1080, Focused: true},
					},
				}
			case protocol.ControlUIFocusWindow:
				ok := true
				reply = protocol.ControlMessage{
					Type:      protocol.ControlUIFocusResult,
					RequestID: m.RequestID,
					Enabled:   &ok,
					Message:   "focused Visual Studio Code",
					UIWindows: []protocol.UIWindowInfo{
						{ID: "0x2001", Title: "Visual Studio Code", Focused: true},
					},
				}
			case protocol.ControlUITreeRequest:
				reply = protocol.ControlMessage{
					Type:      protocol.ControlUITreeResult,
					RequestID: m.RequestID,
					UINodes: []protocol.UITreeNode{
						{ID: "ctrl-run", Role: "button", Name: "Run Build", X: 900, Y: 500, Width: 120, Height: 80, CenterX: 960, CenterY: 540, Enabled: true, Depth: 2},
					},
				}
			case protocol.ControlScreenshotRequest:
				w, h := 1920, 1080
				if m.CropW > 0 && m.CropH > 0 {
					w, h = m.CropW, m.CropH
				}
				reply = protocol.ControlMessage{
					Type:      protocol.ControlScreenshotChunk,
					RequestID: m.RequestID,
					MonitorID: 1,
					Width:     w,
					Height:    h,
					MimeType:  "image/jpeg",
					Total:     4,
					ChunkIdx:  0,
					ChunkCnt:  1,
					Data:      base64.StdEncoding.EncodeToString([]byte{0xff, 0xd8, 0xff, 0xd9}),
					Monitors:  []protocol.MonitorInfo{{ID: 1, Name: "Primary", Width: 1920, Height: 1080, Primary: true}},
				}
			default:
				return
			}
			raw, _ := json.Marshal(reply)
			sess.handleControlMessage(raw)
		}(msg)
		return nil
	}

	be.mu.Lock()
	be.sessions[sess.id] = sess
	be.mu.Unlock()

	srv := NewServer(ServerConfig{Version: "0.1.60"}, be)
	ctx := context.Background()

	// 1. List windows via substring device_name without passing session_id!
	winToolRes := srv.callTool(ctx, "deskpeer_list_windows", json.RawMessage(`{"device_name":"Gaming"}`))
	if winToolRes.IsError {
		t.Fatalf("deskpeer_list_windows failed: %+v", winToolRes)
	}
	var winOut ListWindowsResponse
	if err := json.Unmarshal([]byte(winToolRes.Content[0].Text), &winOut); err != nil || winOut.Count != 1 || winOut.Windows[0].ID != "0x2001" {
		t.Fatalf("unexpected list_windows output: %+v (err=%v)", winOut, err)
	}

	// 2. Focus window by query via device_name.
	focusRes := srv.callTool(ctx, "deskpeer_focus_window", json.RawMessage(`{"device_name":"Gaming","query":"Visual Studio"}`))
	if focusRes.IsError {
		t.Fatalf("deskpeer_focus_window failed: %+v", focusRes)
	}

	// 3. UI Tree defaults (max_depth=6, max_nodes=120, interactive_only=true).
	treeRes := srv.callTool(ctx, "deskpeer_ui_tree", json.RawMessage(`{"device_name":"Gaming","window_id":"0x2001"}`))
	if treeRes.IsError {
		t.Fatalf("deskpeer_ui_tree failed: %+v", treeRes)
	}
	var treeOut UITreeResponse
	if err := json.Unmarshal([]byte(treeRes.Content[0].Text), &treeOut); err != nil {
		t.Fatalf("unmarshal ui_tree: %v", err)
	}
	if !treeOut.InteractiveOnly || treeOut.MaxDepth != 6 || treeOut.MaxNodes != 120 || len(treeOut.Nodes) != 1 || treeOut.Nodes[0].CenterX != 960 {
		t.Fatalf("unexpected ui_tree response: %+v", treeOut)
	}

	// 4. Cropped screenshot + draw_cursor MUST include crop offset note AND MUST NOT clobber full-screen resolveCoords!
	cropRes := srv.callTool(ctx, "deskpeer_screenshot", json.RawMessage(`{"device_name":"Gaming","crop_x":900,"crop_y":500,"crop_w":200,"crop_h":100,"draw_cursor":true}`))
	if cropRes.IsError || len(cropRes.Content) != 2 || cropRes.Content[0].Type != "image" {
		t.Fatalf("cropped screenshot failed: %+v", cropRes)
	}
	if !strings.Contains(cropRes.Content[1].Text, "900 + local_px") || !strings.Contains(cropRes.Content[1].Text, "500 + local_py") {
		t.Fatalf("expected crop offset note in metadata text:\n%s", cropRes.Content[1].Text)
	}

	// 5. Click at full-screen pixel (900 + 60, 500 + 40) = (960, 540) with after_screenshot_ms=10!
	// Because 1920x1080 was preserved (not clobbered by 200x100 crop), normalized coordinates MUST be (0.5, 0.5).
	clickRes := srv.callTool(ctx, "deskpeer_mouse_click", json.RawMessage(`{"device_name":"Gaming","px":960,"py":540,"after_screenshot_ms":10}`))
	if clickRes.IsError || len(clickRes.Content) != 2 || clickRes.Content[0].Type != "image" {
		t.Fatalf("mouse_click with after_screenshot_ms failed: %+v", clickRes)
	}
	if !strings.Contains(clickRes.Content[1].Text, `"after_screenshot_ms": 10`) {
		t.Fatalf("expected after_screenshot_ms metadata in click response:\n%s", clickRes.Content[1].Text)
	}

	mu.Lock()
	var moveEv *input.Event
	for i := range sentInputs {
		if sentInputs[i].Type == "mouse" && sentInputs[i].Action == "move" {
			cp := sentInputs[i]
			moveEv = &cp
			break
		}
	}
	mu.Unlock()
	if moveEv == nil || moveEv.X != 0.5 || moveEv.Y != 0.5 {
		t.Fatalf("expected full-screen pixel (960, 540) on 1920x1080 to map to (0.5, 0.5), got %+v", moveEv)
	}

	// 6. Keyboard type and press with after_screenshot_ms.
	typeRes := srv.callTool(ctx, "deskpeer_keyboard_type", json.RawMessage(`{"device_name":"Gaming","text":"hello","after_screenshot_ms":5}`))
	if typeRes.IsError || len(typeRes.Content) != 2 || typeRes.Content[0].Type != "image" {
		t.Fatalf("keyboard_type after_screenshot_ms failed: %+v", typeRes)
	}
	pressRes := srv.callTool(ctx, "deskpeer_keyboard_press", json.RawMessage(`{"device_name":"Gaming","combo":"ctrl+s","after_screenshot_ms":5}`))
	if pressRes.IsError || len(pressRes.Content) != 2 || pressRes.Content[0].Type != "image" {
		t.Fatalf("keyboard_press after_screenshot_ms failed: %+v", pressRes)
	}
}

func TestDownscaledScreenshotFollowedByUITreeAndListWindowsUsesNativeMonitorCoords(t *testing.T) {
	be := newTestLiveBackend(t, false)
	sess := newTestSession(t, "sess-scale", client.Device{
		ID:       "dev-scale",
		Name:     "HiDPI-Desktop",
		Platform: "windows",
		Online:   true,
	}, SessionKindOmni, false)

	var mu sync.Mutex
	var lastMove *input.Event
	sess.inputSendFn = func(ev input.Event) error {
		if ev.Type == "mouse" && ev.Action == "move" {
			mu.Lock()
			cp := ev
			lastMove = &cp
			mu.Unlock()
		}
		return nil
	}
	sess.controlSendFn = func(msg protocol.ControlMessage) error {
		go func(m protocol.ControlMessage) {
			var reply protocol.ControlMessage
			switch m.Type {
			case protocol.ControlScreenshotRequest:
				// Simulate default max_width=1280 downscaled snapshot on a 1920x1080 native monitor.
				reply = protocol.ControlMessage{
					Type:      protocol.ControlScreenshotChunk,
					RequestID: m.RequestID,
					MonitorID: 1,
					Width:     1280,
					Height:    720,
					MimeType:  "image/jpeg",
					Total:     4,
					ChunkIdx:  0,
					ChunkCnt:  1,
					Data:      base64.StdEncoding.EncodeToString([]byte{0xff, 0xd8, 0xff, 0xd9}),
					Monitors:  []protocol.MonitorInfo{{ID: 1, Name: "Primary", Width: 1920, Height: 1080, Primary: true}},
				}
			case protocol.ControlUITreeRequest:
				reply = protocol.ControlMessage{
					Type:      protocol.ControlUITreeResult,
					RequestID: m.RequestID,
					UINodes: []protocol.UITreeNode{
						{ID: "btn-submit", Role: "button", Name: "Submit", CenterX: 1440, CenterY: 810, Enabled: true},
					},
				}
			case protocol.ControlUIWindowsRequest:
				reply = protocol.ControlMessage{
					Type:      protocol.ControlUIWindowsResult,
					RequestID: m.RequestID,
					UIWindows: []protocol.UIWindowInfo{
						{ID: "0x99", Title: "Dialog", X: 1340, Y: 710, Width: 200, Height: 200, Focused: true},
					},
				}
			default:
				return
			}
			raw, _ := json.Marshal(reply)
			sess.handleControlMessage(raw)
		}(msg)
		return nil
	}

	be.mu.Lock()
	be.sessions[sess.id] = sess
	be.mu.Unlock()

	srv := NewServer(ServerConfig{Version: "0.1.60"}, be)
	ctx := context.Background()

	// Step 1: Capture downscaled 1280x720 screenshot on 1920x1080 monitor.
	shotRes := srv.callTool(ctx, "deskpeer_screenshot", json.RawMessage(`{"device_name":"HiDPI-Desktop"}`))
	if shotRes.IsError {
		t.Fatalf("screenshot failed: %+v", shotRes)
	}

	// Step 2: Inspect UI tree (returns native 1920x1080 CenterX=1440, CenterY=810) and click it!
	treeRes := srv.callTool(ctx, "deskpeer_ui_tree", json.RawMessage(`{"device_name":"HiDPI-Desktop"}`))
	if treeRes.IsError {
		t.Fatalf("ui_tree failed: %+v", treeRes)
	}
	clickRes := srv.callTool(ctx, "deskpeer_mouse_click", json.RawMessage(`{"device_name":"HiDPI-Desktop","px":1440,"py":810}`))
	if clickRes.IsError {
		t.Fatalf("mouse_click failed: %+v", clickRes)
	}

	mu.Lock()
	got := lastMove
	mu.Unlock()
	if got == nil || got.X != 0.75 || got.Y != 0.75 {
		t.Fatalf("expected UITree native pixel (1440, 810) on 1920x1080 to map to (0.75, 0.75), got %+v", got)
	}

	// Step 3: Take another downscaled screenshot, then call deskpeer_list_windows and click native window center (1440, 810).
	_ = srv.callTool(ctx, "deskpeer_screenshot", json.RawMessage(`{"device_name":"HiDPI-Desktop"}`))
	winRes := srv.callTool(ctx, "deskpeer_list_windows", json.RawMessage(`{"device_name":"HiDPI-Desktop"}`))
	if winRes.IsError {
		t.Fatalf("list_windows failed: %+v", winRes)
	}
	_ = srv.callTool(ctx, "deskpeer_mouse_click", json.RawMessage(`{"device_name":"HiDPI-Desktop","px":1440,"py":810}`))
	mu.Lock()
	gotAfterWin := lastMove
	mu.Unlock()
	if gotAfterWin == nil || gotAfterWin.X != 0.75 || gotAfterWin.Y != 0.75 {
		t.Fatalf("expected ListWindows native pixel (1440, 810) on 1920x1080 to map to (0.75, 0.75), got %+v", gotAfterWin)
	}
}

func TestBatchActionsSuccessAndEarlyStopOnError(t *testing.T) {
	be := newTestLiveBackend(t, false)
	sess := newTestSession(t, "sess-batch", client.Device{
		ID:       "dev-batch",
		Name:     "StudioMac",
		Platform: "darwin",
		Online:   true,
	}, protocol.SessionKindDesktop, false)

	var inputCount atomic.Int32
	sess.inputSendFn = func(_ input.Event) error {
		inputCount.Add(1)
		return nil
	}
	sess.controlSendFn = func(msg protocol.ControlMessage) error {
		go func(m protocol.ControlMessage) {
			var reply protocol.ControlMessage
			switch m.Type {
			case protocol.ControlUIFocusWindow:
				if m.WindowQuery == "MissingWindow" {
					ok := false
					reply = protocol.ControlMessage{
						Type:      protocol.ControlUIFocusResult,
						RequestID: m.RequestID,
						Enabled:   &ok,
						Message:   "no window matching MissingWindow",
					}
				} else {
					ok := true
					reply = protocol.ControlMessage{
						Type:      protocol.ControlUIFocusResult,
						RequestID: m.RequestID,
						Enabled:   &ok,
						Message:   "focused Safari",
					}
				}
			case protocol.ControlScreenshotRequest:
				reply = protocol.ControlMessage{
					Type:      protocol.ControlScreenshotChunk,
					RequestID: m.RequestID,
					MonitorID: 1,
					Width:     1280,
					Height:    720,
					MimeType:  "image/jpeg",
					Total:     4,
					ChunkIdx:  0,
					ChunkCnt:  1,
					Data:      base64.StdEncoding.EncodeToString([]byte{0xff, 0xd8, 0xff, 0xd9}),
				}
			default:
				return
			}
			raw, _ := json.Marshal(reply)
			sess.handleControlMessage(raw)
		}(msg)
		return nil
	}

	be.mu.Lock()
	be.sessions[sess.id] = sess
	be.mu.Unlock()
	srv := NewServer(ServerConfig{Version: "0.1.60"}, be)
	ctx := context.Background()

	// 1. Happy path: focus_window -> click -> type -> press -> wait -> final_screenshot (default true).
	okBatch := srv.callTool(ctx, "deskpeer_batch_actions", json.RawMessage(`{
		"device_name": "StudioMac",
		"settle_ms": 5,
		"actions": [
			{"type": "focus_window", "query": "Safari"},
			{"type": "click", "x": 0.4, "y": 0.2},
			{"type": "type", "text": "https://syngnat.top"},
			{"type": "press", "key": "enter"},
			{"type": "wait", "ms": 5}
		]
	}`))
	if okBatch.IsError {
		t.Fatalf("expected batch_actions to succeed, got: %+v", okBatch)
	}
	if len(okBatch.Content) != 2 || okBatch.Content[0].Type != "image" {
		t.Fatalf("expected final_screenshot image + summary text block, got %d blocks", len(okBatch.Content))
	}
	if !strings.Contains(okBatch.Content[1].Text, `"completed_steps": 5`) {
		t.Fatalf("unexpected batch summary:\n%s", okBatch.Content[1].Text)
	}

	// 2. Early-stop on error: step 1 fails, step 2 MUST NOT execute!
	beforeInputs := inputCount.Load()
	failBatch := srv.callTool(ctx, "deskpeer_batch_actions", json.RawMessage(`{
		"device_name": "StudioMac",
		"settle_ms": 0,
		"actions": [
			{"type": "wait", "ms": 1},
			{"type": "focus_window", "query": "MissingWindow"},
			{"type": "type", "text": "SHOULD_NOT_TYPE"}
		]
	}`))
	if !failBatch.IsError {
		t.Fatalf("expected batch_actions to report error on failing step 1: %+v", failBatch)
	}
	if inputCount.Load() != beforeInputs {
		t.Fatalf("expected early stop before step 2 typing; input count changed from %d to %d", beforeInputs, inputCount.Load())
	}
	if !strings.Contains(failBatch.Content[0].Text, `"completed_steps": 1`) || !strings.Contains(failBatch.Content[0].Text, `"failed_index": 1`) {
		t.Fatalf("expected completed_steps=1 and failed_index=1 in error summary:\n%s", failBatch.Content[0].Text)
	}
}

func TestUnifiedMultiChannelSessionAndAutoConnectByDeviceName(t *testing.T) {
	be := newTestLiveBackend(t, false)
	var connectCalls atomic.Int32
	be.connectFn = func(_ context.Context, req ConnectRequest) (ConnectResponse, error) {
		n := connectCalls.Add(1)
		sid := fmt.Sprintf("auto-sess-%d", n)
		sess := newTestSession(t, sid, client.Device{
			ID:       "dev-linux-1",
			Name:     "BuildBox-Ubuntu",
			Platform: "linux",
			Online:   true,
		}, SessionKindOmni, req.ViewOnly)

		// Wire terminal & AI Agent hooks on this single omni session!
		sess.terminalSendFn = func(raw string) error {
			var tm protocol.TerminalMessage
			if err := json.Unmarshal([]byte(raw), &tm); err != nil {
				return err
			}
			go func() {
				switch tm.Type {
				case protocol.TerminalMsgOpen:
					r, _ := json.Marshal(protocol.TerminalMessage{Type: protocol.TerminalMsgReady, ShellID: "bash"})
					sess.handleTerminalMessage(r)
				case protocol.TerminalMsgInput:
					decoded, _ := protocol.DecodeTerminalData(tm.Data)
					// Simulate bash executing the sentinel-wrapped command (`uname -s` -> `Linux`, exit 0).
					text := string(decoded)
					var beginMark, endMark string
					for _, line := range strings.Split(text, "\n") {
						if idx := strings.Index(line, "__DPMCP_BEGIN_"); idx >= 0 {
							end := strings.Index(line[idx+2:], "__")
							if end > 0 {
								beginMark = line[idx : idx+2+end+2]
							}
						}
						if idx := strings.Index(line, "__DPMCP_END_"); idx >= 0 {
							end := strings.Index(line[idx+2:], "__")
							if end > 0 {
								endMark = line[idx : idx+2+end+2]
							}
						}
					}
					outPayload := fmt.Sprintf("%s\nLinux\n%s0\n", beginMark, endMark)
					outMsg, _ := json.Marshal(protocol.TerminalMessage{
						Type: protocol.TerminalMsgOutput,
						Data: protocol.EncodeTerminalData([]byte(outPayload)),
					})
					sess.handleTerminalMessage(outMsg)
				}
			}()
			return nil
		}
		sess.agentSendFn = func(raw string) error {
			var am protocol.AgentMessage
			if err := json.Unmarshal([]byte(raw), &am); err != nil {
				return err
			}
			go func() {
				switch am.Type {
				case protocol.AgentMsgCatalog:
					catMsg, _ := json.Marshal(protocol.AgentMessage{
						Type: protocol.AgentMsgCatalog,
						Catalog: &protocol.AgentCatalog{
							Agents:       []protocol.AgentDescriptor{{ID: "codex", Name: "Codex", Available: true}},
							AllowedRoots: []string{"/workspace"},
						},
					})
					sess.handleAgentMessage(catMsg)
				case protocol.AgentMsgRun:
					delta, _ := json.Marshal(protocol.AgentMessage{
						Type:  protocol.AgentMsgEvent,
						RunID: am.RunID,
						Event: &protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: "Build succeeded"},
					})
					sess.handleAgentMessage(delta)
					done, _ := json.Marshal(protocol.AgentMessage{
						Type:           protocol.AgentMsgEvent,
						RunID:          am.RunID,
						ConversationID: "conv-42",
						Event:          &protocol.AgentStreamEvent{Kind: protocol.AgentEventTurnDone, ExitCode: 0},
					})
					sess.handleAgentMessage(done)
				}
			}()
			return nil
		}

		be.mu.Lock()
		be.sessions[sid] = sess
		be.mu.Unlock()
		return ConnectResponse{
			SessionID:  sid,
			DeviceID:   sess.device.ID,
			DeviceName: sess.device.Name,
			Platform:   sess.device.Platform,
			Kind:       sess.kind,
		}, nil
	}

	srv := NewServer(ServerConfig{Version: "0.1.60"}, be)
	ctx := context.Background()

	// First call by device_name auto-connects ONE omni session and runs shell_exec!
	shRes := srv.callTool(ctx, "deskpeer_shell_exec", json.RawMessage(`{"device_name":"BuildBox","command":"uname -s"}`))
	if shRes.IsError {
		t.Fatalf("deskpeer_shell_exec on omni session failed: %+v", shRes)
	}
	if !strings.Contains(shRes.Content[0].Text, `"output": "Linux"`) {
		t.Fatalf("unexpected shell_exec output:\n%s", shRes.Content[0].Text)
	}

	// Subsequent agent_list & agent_run calls by device_name MUST reuse the SAME open omni session (zero extra Connects)!
	agListRes := srv.callTool(ctx, "deskpeer_agent_list", json.RawMessage(`{"device_name":"BuildBox"}`))
	if agListRes.IsError || !strings.Contains(agListRes.Content[0].Text, `"codex"`) {
		t.Fatalf("deskpeer_agent_list on omni session failed: %+v", agListRes)
	}
	agRunRes := srv.callTool(ctx, "deskpeer_agent_run", json.RawMessage(`{"device_name":"BuildBox","agent_id":"codex","prompt":"run tests"}`))
	if agRunRes.IsError || !strings.Contains(agRunRes.Content[0].Text, "Build succeeded") {
		t.Fatalf("deskpeer_agent_run on omni session failed: %+v", agRunRes)
	}

	if got := connectCalls.Load(); got != 1 {
		t.Fatalf("expected all multi-channel tools to reuse 1 session, got %d connect calls", got)
	}
}

type pipePFTransport struct {
	mu     sync.Mutex
	closed bool
	peerFn func([]byte)
}

func (p *pipePFTransport) Send(data []byte) error {
	p.mu.Lock()
	closed := p.closed
	fn := p.peerFn
	p.mu.Unlock()
	if closed || fn == nil {
		return net.ErrClosed
	}
	cp := append([]byte(nil), data...)
	go fn(cp)
	return nil
}

func (p *pipePFTransport) BufferedAmount() uint64 { return 0 }

func (p *pipePFTransport) Ready() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.closed
}

func TestPortForwardStartListStopAndSessionDisconnectCleanup(t *testing.T) {
	// 1. Start a local TCP echo server simulating a service on the remote host.
	echoLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen echo: %v", err)
	}
	defer echoLn.Close()
	remotePort := echoLn.Addr().(*net.TCPAddr).Port

	go func() {
		for {
			conn, aErr := echoLn.Accept()
			if aErr != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}(conn)
		}
	}()

	// 2. Wire controller mcpSession <-> host portforward.Mux over in-memory E2EE frame transport.
	ctrlPipe := &pipePFTransport{}
	hostPipe := &pipePFTransport{}

	hostMux := portforward.NewMux(portforward.MuxOptions{
		Role:           portforward.RoleHost,
		Transport:      hostPipe,
		PolicyProvider: portforward.DefaultHostPolicy,
	})
	defer hostMux.Close()

	be := newTestLiveBackend(t, false)
	sess := newTestSession(t, "sess-pf", client.Device{
		ID:       "dev-db",
		Name:     "DB-Host",
		Platform: "linux",
		Online:   true,
	}, SessionKindOmni, false)
	sess.pfTransport = ctrlPipe

	ctrlPipe.peerFn = hostMux.HandleMessage
	hostPipe.peerFn = sess.handlePortForwardMessage
	_ = hostMux.SendHello()

	be.mu.Lock()
	be.sessions[sess.id] = sess
	be.mu.Unlock()

	srv := NewServer(ServerConfig{Version: "0.1.60"}, be)
	ctx := context.Background()

	// 3. Start tunnel #1 with local_port=0 (ephemeral free port) by device_name.
	start1 := srv.callTool(ctx, "deskpeer_port_forward_start", json.RawMessage(fmt.Sprintf(
		`{"device_name":"DB-Host","local_port":0,"remote_port":%d,"name":"echo-1"}`, remotePort,
	)))
	if start1.IsError {
		t.Fatalf("deskpeer_port_forward_start failed: %+v", start1)
	}
	var info1 PortForwardRuleInfo
	if err := json.Unmarshal([]byte(start1.Content[0].Text), &info1); err != nil {
		t.Fatalf("unmarshal PortForwardRuleInfo: %v", err)
	}
	if info1.RuleID == "" || info1.LocalPort <= 0 || !strings.HasPrefix(info1.LocalAddr, "127.0.0.1:") {
		t.Fatalf("unexpected tunnel info: %+v", info1)
	}

	// 4. Send real TCP payload through the tunnel and verify round-trip echo!
	conn, err := net.DialTimeout("tcp", info1.LocalAddr, 3*time.Second)
	if err != nil {
		t.Fatalf("dial local port-forward listener %s: %v", info1.LocalAddr, err)
	}
	wantPayload := []byte("DeskPeer E2EE MCP Port-Forward Loopback!\n")
	if _, err := conn.Write(wantPayload); err != nil {
		conn.Close()
		t.Fatalf("write to tunnel: %v", err)
	}
	gotPayload := make([]byte, len(wantPayload))
	if _, err := io.ReadFull(conn, gotPayload); err != nil {
		conn.Close()
		t.Fatalf("read from tunnel: %v", err)
	}
	_ = conn.Close()
	if !bytes.Equal(gotPayload, wantPayload) {
		t.Fatalf("tunnel payload mismatch: got %q, want %q", gotPayload, wantPayload)
	}

	// 5. Start tunnel #2 so we can verify both explicit stop and disconnect cleanup!
	start2 := srv.callTool(ctx, "deskpeer_port_forward_start", json.RawMessage(fmt.Sprintf(
		`{"device_name":"DB-Host","local_port":0,"remote_port":%d,"name":"echo-2"}`, remotePort,
	)))
	if start2.IsError {
		t.Fatalf("second port_forward_start failed: %+v", start2)
	}
	var info2 PortForwardRuleInfo
	_ = json.Unmarshal([]byte(start2.Content[0].Text), &info2)

	listRes := srv.callTool(ctx, "deskpeer_port_forward_list", json.RawMessage(`{}`))
	if listRes.IsError || !strings.Contains(listRes.Content[0].Text, `"count": 2`) {
		t.Fatalf("expected 2 active tunnels in list, got:\n%s", listRes.Content[0].Text)
	}

	// 6. Stop tunnel #1 by local_port and confirm its TCP listener is closed.
	stopRes := srv.callTool(ctx, "deskpeer_port_forward_stop", json.RawMessage(fmt.Sprintf(`{"local_port":%d}`, info1.LocalPort)))
	if stopRes.IsError {
		t.Fatalf("deskpeer_port_forward_stop failed: %+v", stopRes)
	}
	if c, dErr := net.DialTimeout("tcp", info1.LocalAddr, 250*time.Millisecond); dErr == nil {
		c.Close()
		t.Fatalf("expected stopped tunnel listener %s to refuse connections", info1.LocalAddr)
	}

	// 7. Disconnect the MCP session and confirm remaining tunnel #2 listener is closed cleanly!
	discRes := srv.callTool(ctx, "deskpeer_disconnect", json.RawMessage(fmt.Sprintf(`{"session_id":%q}`, sess.id)))
	if discRes.IsError {
		t.Fatalf("deskpeer_disconnect failed: %+v", discRes)
	}
	if c, dErr := net.DialTimeout("tcp", info2.LocalAddr, 250*time.Millisecond); dErr == nil {
		c.Close()
		t.Fatalf("expected disconnect to close tunnel listener %s", info2.LocalAddr)
	}
}

func TestConnectSendsVirtualDisplayAndPrivacyCurtainOnControlOpen(t *testing.T) {
	// Spin up an in-process Pion WebRTC PeerConnection pair to verify real DataChannelControl OnOpen behavior.
	pcOffer, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("new offer pc: %v", err)
	}
	defer pcOffer.Close()

	pcAnswer, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("new answer pc: %v", err)
	}
	defer pcAnswer.Close()

	receivedCh := make(chan protocol.ControlType, 8)
	pcAnswer.OnDataChannel(func(dc *webrtc.DataChannel) {
		if dc.Label() != protocol.DataChannelControl {
			return
		}
		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			var cm protocol.ControlMessage
			if json.Unmarshal(msg.Data, &cm) == nil {
				receivedCh <- cm.Type
			}
		})
	})

	ordered := true
	ctrlDC, err := pcOffer.CreateDataChannel(protocol.DataChannelControl, &webrtc.DataChannelInit{Ordered: &ordered})
	if err != nil {
		t.Fatalf("create control dc: %v", err)
	}

	sess := newTestSession(t, "sess-curtain", client.Device{ID: "dev-1", Name: "WinHost"}, SessionKindOmni, false)
	sess.privacyCurtain = true
	sess.virtualDisplay = true
	sess.channels.Control = ctrlDC

	readyCh := make(chan struct{})
	var once sync.Once
	sess.bindDataChannels(func() { once.Do(func() { close(readyCh) }) })

	pcOffer.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c != nil {
			_ = pcAnswer.AddICECandidate(c.ToJSON())
		}
	})
	pcAnswer.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c != nil {
			_ = pcOffer.AddICECandidate(c.ToJSON())
		}
	})

	offer, err := pcOffer.CreateOffer(nil)
	if err != nil {
		t.Fatalf("create offer: %v", err)
	}
	if err := pcOffer.SetLocalDescription(offer); err != nil {
		t.Fatalf("set offer local: %v", err)
	}
	if err := pcAnswer.SetRemoteDescription(offer); err != nil {
		t.Fatalf("set offer remote: %v", err)
	}
	answer, err := pcAnswer.CreateAnswer(nil)
	if err != nil {
		t.Fatalf("create answer: %v", err)
	}
	if err := pcAnswer.SetLocalDescription(answer); err != nil {
		t.Fatalf("set answer local: %v", err)
	}
	if err := pcOffer.SetRemoteDescription(answer); err != nil {
		t.Fatalf("set answer remote: %v", err)
	}

	select {
	case <-readyCh:
	case <-time.After(8 * time.Second):
		t.Fatal("timed out waiting for control channel ready")
	}

	seen := make(map[protocol.ControlType]bool)
	deadline := time.After(5 * time.Second)
	for len(seen) < 3 {
		select {
		case typ := <-receivedCh:
			seen[typ] = true
		case <-deadline:
			t.Fatalf("timed out waiting for control startup frames; saw %v", seen)
		}
	}
	if !seen[protocol.ControlVideoStop] || !seen[protocol.ControlVirtualDisplay] || !seen[protocol.ControlPrivacyCurtain] {
		t.Fatalf("expected ControlVideoStop, ControlVirtualDisplay, and ControlPrivacyCurtain; saw %v", seen)
	}
}
