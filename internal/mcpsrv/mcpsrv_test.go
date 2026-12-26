package mcpsrv

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/sessionstore"
)

type stubBackend struct {
	lastConnect ConnectRequest
	clicked     []MouseClickRequest
	typed       []KeyboardTypeRequest
	pressed     []KeyboardPressRequest
	focused     []FocusWindowRequest
	batched     []BatchActionsRequest
	pfStarted   []PortForwardStartRequest
	pfStopped   []PortForwardStopRequest
	closed      bool
}

func (s *stubBackend) ListDevices(_ context.Context, onlineOnly bool, query string) ([]DeviceSummary, error) {
	all := []DeviceSummary{
		{ID: "dev-1", Name: "Workstation", Platform: "windows", Online: true},
		{ID: "dev-2", Name: "MacMini", Platform: "darwin", Online: false},
	}
	var out []DeviceSummary
	for _, d := range all {
		if onlineOnly && !d.Online {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(d.Name), strings.ToLower(query)) {
			continue
		}
		out = append(out, d)
	}
	return out, nil
}
func (s *stubBackend) WakeDevice(_ context.Context, id, _ string) (map[string]any, error) {
	return map[string]any{"ok": true, "device_id": id}, nil
}
func (s *stubBackend) ListSessions() []SessionSummary { return nil }
func (s *stubBackend) Connect(_ context.Context, req ConnectRequest) (ConnectResponse, error) {
	s.lastConnect = req
	return ConnectResponse{
		SessionID:  "sess-1",
		DeviceID:   "dev-1",
		DeviceName: "Workstation",
		Platform:   "windows",
		Kind:       "desktop",
		Transport:  "P2P",
	}, nil
}
func (s *stubBackend) Disconnect(string) error { return nil }
func (s *stubBackend) ResolveSessionID(_ context.Context, sessionID, deviceID, deviceName, _ string, _ bool) (string, error) {
	if strings.TrimSpace(sessionID) != "" {
		return sessionID, nil
	}
	if strings.TrimSpace(deviceID) != "" || strings.TrimSpace(deviceName) != "" {
		return "sess-1", nil
	}
	return "", nil
}
func (s *stubBackend) ListWindows(_ context.Context, _ ListWindowsRequest) (ListWindowsResponse, error) {
	return ListWindowsResponse{
		SessionID: "sess-1",
		Count:     1,
		Windows:   []protocol.UIWindowInfo{{ID: "0x100", Title: "Terminal", Width: 800, Height: 600, Focused: true}},
	}, nil
}
func (s *stubBackend) FocusWindow(_ context.Context, req FocusWindowRequest) (FocusWindowResponse, error) {
	s.focused = append(s.focused, req)
	return FocusWindowResponse{OK: true, SessionID: "sess-1"}, nil
}
func (s *stubBackend) UITree(_ context.Context, _ UITreeRequest) (UITreeResponse, error) {
	return UITreeResponse{
		SessionID:       "sess-1",
		Count:           1,
		MaxDepth:        6,
		MaxNodes:        120,
		InteractiveOnly: true,
		Nodes:           []protocol.UITreeNode{{ID: "btn-1", Role: "button", Name: "OK", CenterX: 400, CenterY: 300, Enabled: true}},
	}, nil
}
func (s *stubBackend) Screenshot(_ context.Context, req ScreenshotRequest) (ScreenshotResponse, error) {
	w, h := 1280, 720
	if req.CropW > 0 && req.CropH > 0 {
		w, h = req.CropW, req.CropH
	}
	return ScreenshotResponse{
		SessionID:  firstNonEmpty(req.SessionID, "sess-1"),
		MimeType:   "image/jpeg",
		Base64:     "/9j/4AAQSkZJRg==",
		Width:      w,
		Height:     h,
		Bytes:      12,
		MonitorID:  1,
		Monitors:   []protocol.MonitorInfo{{ID: 1, Name: "Primary", Width: 1920, Height: 1080, Primary: true}},
		CropX:      req.CropX,
		CropY:      req.CropY,
		CropW:      req.CropW,
		CropH:      req.CropH,
		DrawCursor: req.DrawCursor,
	}, nil
}
func (s *stubBackend) SelectMonitor(_ context.Context, _ string, mon int) (map[string]any, error) {
	return map[string]any{"ok": true, "monitor_id": mon}, nil
}
func (s *stubBackend) MouseMove(_ context.Context, _ MousePointRequest) error { return nil }
func (s *stubBackend) MouseClick(_ context.Context, req MouseClickRequest) error {
	s.clicked = append(s.clicked, req)
	return nil
}
func (s *stubBackend) MouseDrag(_ context.Context, _ MouseDragRequest) error     { return nil }
func (s *stubBackend) MouseScroll(_ context.Context, _ MouseScrollRequest) error { return nil }
func (s *stubBackend) KeyboardType(_ context.Context, req KeyboardTypeRequest) error {
	s.typed = append(s.typed, req)
	return nil
}
func (s *stubBackend) KeyboardPress(_ context.Context, req KeyboardPressRequest) error {
	s.pressed = append(s.pressed, req)
	return nil
}
func (s *stubBackend) BatchActions(_ context.Context, req BatchActionsRequest) (BatchActionsResponse, error) {
	s.batched = append(s.batched, req)
	return BatchActionsResponse{
		OK:             true,
		SessionID:      "sess-1",
		CompletedSteps: len(req.Actions),
		TotalSteps:     len(req.Actions),
	}, nil
}
func (s *stubBackend) SystemAction(_ context.Context, _, _ string) error { return nil }
func (s *stubBackend) ClipboardGet(_ context.Context, _ string) (map[string]any, error) {
	return map[string]any{"text": "hello"}, nil
}
func (s *stubBackend) ClipboardSet(_ context.Context, _, _ string) error { return nil }
func (s *stubBackend) ShellExec(_ context.Context, _ ShellExecRequest) (ShellExecResponse, error) {
	return ShellExecResponse{Output: "ok", ExitCode: 0}, nil
}
func (s *stubBackend) FilesList(_ context.Context, _, _ string) (map[string]any, error) {
	return map[string]any{"entries": []any{}}, nil
}
func (s *stubBackend) FilesMkdir(_ context.Context, _, _ string) error { return nil }
func (s *stubBackend) FilesDownload(_ context.Context, _ FilesDownloadRequest) (map[string]any, error) {
	return map[string]any{"ok": true}, nil
}
func (s *stubBackend) FilesUpload(_ context.Context, _ FilesUploadRequest) (map[string]any, error) {
	return map[string]any{"ok": true}, nil
}
func (s *stubBackend) AgentList(_ context.Context, _ string) (map[string]any, error) {
	return map[string]any{"catalog": map[string]any{}}, nil
}
func (s *stubBackend) AgentRun(_ context.Context, _ AgentRunRequest) (map[string]any, error) {
	return map[string]any{"ok": true, "output": "done"}, nil
}
func (s *stubBackend) PortForwardStart(_ context.Context, req PortForwardStartRequest) (PortForwardRuleInfo, error) {
	s.pfStarted = append(s.pfStarted, req)
	return PortForwardRuleInfo{
		RuleID:     "pf-1",
		SessionID:  "sess-1",
		LocalAddr:  "127.0.0.1:50000",
		LocalPort:  50000,
		RemoteAddr: "127.0.0.1:5432",
		RemoteHost: "127.0.0.1",
		RemotePort: req.RemotePort,
		State:      "listening",
	}, nil
}
func (s *stubBackend) PortForwardList(_ context.Context, _ PortForwardListRequest) ([]PortForwardRuleInfo, error) {
	return []PortForwardRuleInfo{}, nil
}
func (s *stubBackend) PortForwardStop(_ context.Context, req PortForwardStopRequest) (PortForwardStopResponse, error) {
	s.pfStopped = append(s.pfStopped, req)
	return PortForwardStopResponse{OK: true, SessionID: "sess-1", RuleID: req.RuleID, LocalPort: req.LocalPort}, nil
}
func (s *stubBackend) Close() { s.closed = true }

func TestEmbeddedSkillMatchesRepoSkillFile(t *testing.T) {
	repoSkillPath := filepath.Join("..", "..", "skills", "deskpeer", "SKILL.md")
	diskBytes, err := os.ReadFile(repoSkillPath)
	if err != nil {
		t.Fatalf("read repo SKILL.md: %v", err)
	}
	embeddedBytes := []byte(OfficialSkillMarkdown())
	if !bytes.Equal(diskBytes, embeddedBytes) {
		t.Fatal("internal/mcpsrv/skill_deskpeer.md must remain byte-for-byte identical to skills/deskpeer/SKILL.md")
	}
}

func TestServerStdioProtocolAndReadOnlyGate(t *testing.T) {
	be := &stubBackend{}
	srv := NewServer(ServerConfig{ReadOnly: true, Version: "0.1.59"}, be)

	requests := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"deskpeer_connect","arguments":{"device_name":"Workstation","privacy_curtain":true,"virtual_display":true}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"deskpeer_screenshot","arguments":{"session_id":"sess-1"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"deskpeer_mouse_click","arguments":{"session_id":"sess-1","x":0.5,"y":0.5}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"resources/read","params":{"uri":"deskpeer://skill"}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := srv.Serve(context.Background(), strings.NewReader(requests), &out); err != nil {
		t.Fatalf("Serve failed: %v", err)
	}
	if !be.closed {
		t.Fatal("expected backend.Close() on stdin EOF")
	}
	if !be.lastConnect.ViewOnly || be.lastConnect.PrivacyCurtain || be.lastConnect.VirtualDisplay {
		t.Fatalf("expected --readonly mode to force ViewOnly=true and disable curtain/vdd: %+v", be.lastConnect)
	}

	byID := make(map[string]map[string]any)
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var resp map[string]any
		if err := json.Unmarshal([]byte(line), &resp); err != nil {
			t.Fatalf("invalid json-rpc line %q: %v", line, err)
		}
		rawID, _ := json.Marshal(resp["id"])
		byID[string(rawID)] = resp
	}

	// Verify initialize negotiated protocol version
	initRes := byID["1"]["result"].(map[string]any)
	if initRes["protocolVersion"] != "2025-03-26" {
		t.Fatalf("unexpected protocolVersion: %v", initRes["protocolVersion"])
	}

	// Verify tools/list exposes >= 28 tools
	toolsRes := byID["2"]["result"].(map[string]any)
	tools := toolsRes["tools"].([]any)
	if len(tools) < 28 {
		t.Fatalf("expected >= 28 MCP tools, got %d", len(tools))
	}

	// Verify screenshot returned image + text metadata blocks
	shotRes := byID["4"]["result"].(map[string]any)
	content := shotRes["content"].([]any)
	if len(content) != 2 {
		t.Fatalf("expected 2 content blocks (image+text) for screenshot, got %d", len(content))
	}
	if content[0].(map[string]any)["type"] != "image" || content[0].(map[string]any)["mimeType"] != "image/jpeg" {
		t.Fatalf("unexpected first content block: %+v", content[0])
	}

	// Verify mutating mouse click blocked in --readonly mode
	clickRes := byID["5"]["result"].(map[string]any)
	if clickRes["isError"] != true {
		t.Fatalf("expected deskpeer_mouse_click to be blocked in --readonly mode: %+v", clickRes)
	}
	if len(be.clicked) != 0 {
		t.Fatal("stub backend should not have received MouseClick in readonly mode")
	}

	// Verify skill resource
	skillRes := byID["6"]["result"].(map[string]any)
	contents := skillRes["contents"].([]any)
	if !strings.Contains(contents[0].(map[string]any)["text"].(string), "DeskPeer Remote Control") {
		t.Fatal("skill resource missing expected content")
	}
}

func TestInstallerPreservesExistingConfigsAndUninstallsCleanly(t *testing.T) {
	home := t.TempDir()
	// Pre-populate existing user configs to prove non-destructive merge.
	claudePath := filepath.Join(home, ".claude.json")
	if err := os.WriteFile(claudePath, []byte(`{"theme":"dark","mcpServers":{"other":{"command":"foo"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	codexDir := filepath.Join(home, ".codex")
	_ = os.MkdirAll(codexDir, 0o755)
	codexPath := filepath.Join(codexDir, "config.toml")
	if err := os.WriteFile(codexPath, []byte("model = \"gpt-5\"\n\n[mcp_servers.other]\ncommand = \"bar\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	opts := InstallOptions{
		HomeDir:    home,
		Executable: "/usr/local/bin/DeskPeer",
		Args:       []string{"--mcp"},
		WithSkill:  true,
	}

	allIDs := []ClientID{ClientClaudeCode, ClientCodex, ClientAntigravity, ClientCursor, ClientGeminiCLI, ClientOpenCode}
	for _, id := range allIDs {
		res, err := InstallClient(id, opts)
		if err != nil {
			t.Fatalf("InstallClient(%s): %v", id, err)
		}
		if !res.MCPInstalled || !res.SkillInstalled {
			t.Fatalf("expected MCP and Skill installed for %s: %+v", id, res)
		}
	}

	// Verify Claude pre-existing keys preserved
	claudeData, _ := os.ReadFile(claudePath)
	var claudeObj map[string]any
	if err := json.Unmarshal(claudeData, &claudeObj); err != nil {
		t.Fatalf("claude json invalid: %v", err)
	}
	if claudeObj["theme"] != "dark" {
		t.Fatalf("lost existing claude theme key: %v", claudeObj)
	}
	servers := claudeObj["mcpServers"].(map[string]any)
	if _, ok := servers["other"]; !ok {
		t.Fatal("lost pre-existing other mcpServer in .claude.json")
	}
	if _, ok := servers["deskpeer"]; !ok {
		t.Fatal("missing deskpeer mcpServer in .claude.json")
	}

	// Verify Codex pre-existing TOML preserved and idempotent re-install doesn't duplicate
	if _, err := InstallClient(ClientCodex, opts); err != nil {
		t.Fatalf("re-install codex: %v", err)
	}
	codexBytes, _ := os.ReadFile(codexPath)
	codexStr := string(codexBytes)
	if !strings.Contains(codexStr, `model = "gpt-5"`) || !strings.Contains(codexStr, `[mcp_servers.other]`) {
		t.Fatalf("lost pre-existing codex config:\n%s", codexStr)
	}
	if strings.Count(codexStr, "[mcp_servers.deskpeer]") != 1 {
		t.Fatalf("expected exactly one [mcp_servers.deskpeer] section:\n%s", codexStr)
	}

	// Verify clean uninstall removes ONLY deskpeer
	for _, id := range allIDs {
		res, err := UninstallClient(id, opts)
		if err != nil {
			t.Fatalf("UninstallClient(%s): %v", id, err)
		}
		if res.MCPInstalled || res.SkillInstalled {
			t.Fatalf("expected clean uninstall for %s: %+v", id, res)
		}
	}
	codexAfter, _ := os.ReadFile(codexPath)
	if !strings.Contains(string(codexAfter), `[mcp_servers.other]`) {
		t.Fatalf("uninstall clobbered other codex server:\n%s", string(codexAfter))
	}
}

func TestAuthManagerMintsIndependentSessionWithoutTouchingDesktopRefreshToken(t *testing.T) {
	tmp := t.TempDir()
	desktopPath := filepath.Join(tmp, "session.json")
	mcpPath := filepath.Join(tmp, "mcp-session.json")

	desktopOrig := sessionstore.Session{
		AccessToken:     "desktop-access-123",
		RefreshToken:    "desktop-refresh-SINGLE-USE",
		AccessExpiresAt: time.Now().Add(10 * time.Minute).UTC(),
	}
	if err := sessionstore.SaveSession(desktopPath, desktopOrig); err != nil {
		t.Fatal(err)
	}

	refreshCalled := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/refresh":
			refreshCalled = true
			w.WriteHeader(http.StatusUnauthorized)
		case "/api/v1/auth/agent-session":
			if r.Header.Get("Authorization") != "Bearer desktop-access-123" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "mcp-access-999",
				"refresh_token": "mcp-refresh-999",
				"expires_in":    900,
			})
		case "/api/v1/me":
			if r.Header.Get("Authorization") != "Bearer mcp-access-999" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":    "user-1",
				"email": "owner@example.com",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	am := NewAuthManager(srv.URL)
	am.desktopSessPath = desktopPath
	am.sessionPath = mcpPath

	user, err := am.EnsureAuthenticated(context.Background())
	if err != nil {
		t.Fatalf("EnsureAuthenticated: %v", err)
	}
	if user.Email != "owner@example.com" {
		t.Fatalf("unexpected user: %+v", user)
	}
	if refreshCalled {
		t.Fatal("MCP MUST NOT call /auth/refresh with Desktop GUI's single-use refresh token (L-070)")
	}
	// Verify desktop session.json untouched
	desktopAfter, err := sessionstore.LoadSession(desktopPath)
	if err != nil || desktopAfter.RefreshToken != "desktop-refresh-SINGLE-USE" {
		t.Fatalf("desktop session mutated: %+v (%v)", desktopAfter, err)
	}
	// Verify isolated mcp-session.json saved with Independent=true
	mcpSaved, err := sessionstore.LoadSession(mcpPath)
	if err != nil || !mcpSaved.Independent || mcpSaved.RefreshToken != "mcp-refresh-999" {
		t.Fatalf("mcp session not saved independently: %+v (%v)", mcpSaved, err)
	}
}

func TestParseKeyComboAndCoords(t *testing.T) {
	key, mods, err := parseKeyCombo("ctrl+shift+p", "", nil)
	if err != nil || key != "p" || len(mods) != 2 || mods[0] != "ctrl" || mods[1] != "shift" {
		t.Fatalf("unexpected combo parse: key=%q mods=%v err=%v", key, mods, err)
	}
	ev := keyEvent("down", "enter")
	if ev.Code != 0x28 || ev.Key != "enter" {
		t.Fatalf("unexpected key event: %+v", ev)
	}

	sess := &mcpSession{lastShotWidth: 1000, lastShotHeight: 500}
	px, py := 250.0, 250.0
	nx, ny, err := sess.resolveCoords(nil, nil, &px, &py)
	if err != nil || nx != 0.25 || ny != 0.5 {
		t.Fatalf("unexpected pixel resolution: (%v,%v) err=%v", nx, ny, err)
	}
}

func TestScreenshotChunkBoundsAndTerminalLifecycle(t *testing.T) {
	sess := &mcpSession{
		shotWaiters:    make(map[string]chan screenshotOutcome),
		shotReqMeta:    make(map[string]screenshotRequestMeta),
		shotAssemblies: make(map[string]*screenshotAssembly),
		termNotifyCh:   make(chan struct{}, 1),
	}

	// 1. Late/stray chunk without an active waiter MUST be dropped without leaking shotAssemblies.
	strayRaw, _ := json.Marshal(protocol.ControlMessage{
		Type:      protocol.ControlScreenshotChunk,
		RequestID: "timed-out-req",
		ChunkIdx:  0,
		ChunkCnt:  2,
		Data:      "AAAA",
	})
	sess.handleControlMessage(strayRaw)
	if len(sess.shotAssemblies) != 0 {
		t.Fatalf("expected stray chunk not to allocate assembly, got %d", len(sess.shotAssemblies))
	}

	// 2. Out-of-bounds ChunkCnt > maxScreenshotChunks fails active waiter immediately.
	waiter := make(chan screenshotOutcome, 1)
	sess.shotWaiters["bad-bounds"] = waiter
	badRaw, _ := json.Marshal(protocol.ControlMessage{
		Type:      protocol.ControlScreenshotChunk,
		RequestID: "bad-bounds",
		ChunkIdx:  0,
		ChunkCnt:  9999,
		Data:      "AAAA",
	})
	sess.handleControlMessage(badRaw)
	select {
	case out := <-waiter:
		if out.err == nil {
			t.Fatal("expected error for oversized screenshot chunk_cnt")
		}
	default:
		t.Fatal("expected waiter to receive error")
	}

	// 3. Windows cmd.exe vs PowerShell shell detection & TerminalMsgExit readiness reset.
	sess.termShells = []protocol.ShellProfile{{ID: "cmd", Name: "Command Prompt (cmd.exe)", IsDefault: true}}
	if !sess.isWindowsCmdShell("") {
		t.Fatal("expected default cmd.exe profile to be detected as cmd shell")
	}
	readyCh := make(chan struct{})
	sess.termReadyCh = readyCh
	readyRaw, _ := json.Marshal(protocol.TerminalMessage{Type: protocol.TerminalMsgReady, ShellID: "pwsh"})
	sess.handleTerminalMessage(readyRaw)
	select {
	case <-readyCh:
	default:
		t.Fatal("expected termReadyCh closed on TerminalMsgReady")
	}
	if sess.isWindowsCmdShell("") {
		t.Fatal("expected active pwsh shell not to be treated as cmd.exe")
	}
	exitRaw, _ := json.Marshal(protocol.TerminalMessage{Type: protocol.TerminalMsgExit, Code: 1})
	sess.handleTerminalMessage(exitRaw)
	if sess.termReady {
		t.Fatal("expected termReady reset to false on TerminalMsgExit")
	}

	if normalizeRPCRequestID(json.RawMessage(` "req-1" `)) != normalizeRPCRequestID(json.RawMessage(`"req-1"`)) {
		t.Fatal("expected string RPC request IDs with whitespace to normalize identically")
	}
	if normalizeRPCRequestID(json.RawMessage(` 42 `)) != "n:42" {
		t.Fatalf("unexpected numeric RPC ID normalization: %q", normalizeRPCRequestID(json.RawMessage(` 42 `)))
	}
}
