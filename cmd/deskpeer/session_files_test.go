package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestFileTransferFourWaySelectorAndRequestIsolationClassicAndN4(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	a.user = client.User{ID: "u-1", Email: "dev@example.com"}
	a.devices = []client.Device{
		{ID: "dev-1", Name: "Workstation-01", Platform: "windows", Online: true, Role: "target"},
	}
	a.selected = "dev-1"

	// 1. N4 Devices Carousel 4-way selector
	a.accountPrefs.ThemePreset = PresetIDN4
	a.activeNav = navFleet
	a.fleetListView = false
	ttN4 := ui.NewTester(func(c *ui.Context) {
		drain()
		a.view(c)
	}, 1280, 820)
	if err := ttN4.Click("File Transfer"); err != nil {
		t.Fatalf("click File Transfer in N4 Carousel: %v", err)
	}
	ttN4.Frame()
	if a.connectSessionKind != 3 || a.selectedSessionKind() != protocol.SessionKindFiles {
		t.Fatalf("connectSessionKind=%d selectedSessionKind=%q, want 3/files", a.connectSessionKind, a.selectedSessionKind())
	}
	if !ttN4.HasText("Connect File Transfer") {
		t.Fatalf("N4 Carousel missing Connect File Transfer CTA; texts=%v", ttN4.Texts())
	}

	// 2. N4 Remote Code 4-way selector (decoupled from Devices tab)
	a.activeNav = navQuickConnect
	ttRC := ui.NewTester(func(c *ui.Context) {
		drain()
		a.view(c)
	}, 1280, 820)
	if a.selectedQuickConnectSessionKind() != protocol.SessionKindDesktop {
		t.Fatalf("Remote Code session kind must be decoupled from Devices tab, got %q", a.selectedQuickConnectSessionKind())
	}
	if err := ttRC.Click("File Transfer"); err != nil {
		t.Fatalf("click File Transfer in N4 Remote Code: %v", err)
	}
	ttRC.Frame()
	if a.quickConnectSessionKind != 3 || a.selectedQuickConnectSessionKind() != protocol.SessionKindFiles {
		t.Fatalf("quickConnectSessionKind=%d, want 3", a.quickConnectSessionKind)
	}
	if !ttRC.HasText("Connect File Transfer") {
		t.Fatalf("N4 Remote Code missing Connect File Transfer CTA; texts=%v", ttRC.Texts())
	}

	// 3. Classic Workbench hides desktop pre-connect channels for File Transfer
	a.accountPrefs.ThemePreset = "12t"
	a.activeNav = navWorkspace
	ttClassic := ui.NewTester(func(c *ui.Context) {
		drain()
		a.view(c)
	}, 1280, 820)
	if !ttClassic.HasText("Connect File Transfer") {
		t.Fatalf("Classic Workbench missing Connect File Transfer CTA; texts=%v", ttClassic.Texts())
	}
	if ttClassic.HasText("Pre-connect Channels") {
		t.Fatal("Classic Workbench must hide desktop Pre-connect Channels when File Transfer is selected")
	}

	// 4. Request isolation & legacy-host rejection
	sysP, micP := newSessionAudioPlayers(protocol.SessionKindFiles)
	if sysP != nil || micP != nil {
		t.Fatalf("File Transfer session must not allocate audio players; got (%v, %v)", sysP, micP)
	}
	cs := &controllerSession{
		app:                    a,
		targetName:             "Workstation-01",
		term:                   newSessionTerminalStateForKind(protocol.SessionKindFiles, ""),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
		done:                   make(chan struct{}),
	}
	req := protocol.SessionRequestPayload{
		VideoCodecs: []protocol.VideoCodec{protocol.VideoCodecVP8},
		VideoCodec:  protocol.VideoCodecVP8,
	}
	cs.applySessionKindToRequest(protocol.SessionKindFiles, &req)
	if req.SessionKind != protocol.SessionKindFiles || len(req.VideoCodecs) != 0 || req.VideoCodec != "" {
		t.Fatalf("unexpected files SessionRequestPayload: %+v", req)
	}
	if req.RequestedPermissions == nil || *req.RequestedPermissions != protocol.FilesOnlyPermissions() {
		t.Fatalf("expected FilesOnlyPermissions, got %+v", req.RequestedPermissions)
	}
	cs.initDesktopBitmap()
	if cs.bitmap != nil {
		t.Fatal("File Transfer session must not allocate desktop video bitmap")
	}
	if !cs.setupOfferVideoCodecs(nil) {
		t.Fatal("File Transfer must skip video codec requirement")
	}
	if cs.applySessionAcceptPayload(protocol.SessionAcceptPayload{SessionKind: protocol.SessionKindDesktop}) {
		t.Fatal("File Transfer session must reject legacy desktop-only accept payload")
	}
	if !cs.applySessionAcceptPayload(protocol.SessionAcceptPayload{SessionKind: protocol.SessionKindFiles}) {
		t.Fatal("File Transfer session must accept matching SessionKindFiles accept payload")
	}
}

func waitForFileTestCond(t *testing.T, timeout time.Duration, cond func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func TestSessionFileManagerLocalAndRemoteProtocolState(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a, _ := makeTestAppWithUpdateQueue(t, appearanceLight)
	localDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(localDir, "report.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(localDir, "alpha"), 0o755); err != nil {
		t.Fatal(err)
	}

	cs := &controllerSession{
		app:                    a,
		targetName:             "LinuxBox",
		term:                   newSessionTerminalStateForKind(protocol.SessionKindFiles, ""),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
		done:                   make(chan struct{}),
	}
	fm := cs.ensureFileManager()
	cs.navigateFilePane("local", localDir)
	waitForFileTestCond(t, 2*time.Second, func() bool {
		snap := cs.fileManagerSnapshot()
		return !snap.Local.Loading && snap.Local.CurrentPath == localDir && len(snap.Local.Entries) == 2
	}, "local pane load")

	snap := cs.fileManagerSnapshot()
	if len(snap.Local.Entries) != 2 || !snap.Local.Entries[0].IsDir || snap.Local.Entries[0].Name != "alpha" {
		t.Fatalf("unexpected local entries: %+v", snap.Local.Entries)
	}

	// Filter
	cs.setFilePaneFilter("local", "report")
	snap = cs.fileManagerSnapshot()
	if len(snap.Local.Entries) != 1 || snap.Local.Entries[0].Name != "report.txt" {
		t.Fatalf("filtered entries = %+v", snap.Local.Entries)
	}
	cs.setFilePaneFilter("local", "")

	// Local mkdir via modal state machine
	cs.openFileManagerModal("mkdir", "local")
	cs.setFileManagerModalInput("created-dir")
	cs.submitFileManagerModal()
	createdPath := filepath.Join(localDir, "created-dir")
	waitForFileTestCond(t, 2*time.Second, func() bool {
		snap := cs.fileManagerSnapshot()
		if snap.Modal.Kind != "" || snap.Local.Loading {
			return false
		}
		info, err := os.Stat(createdPath)
		return err == nil && info.IsDir()
	}, "local mkdir")

	// Local rename via selection + modal
	cs.toggleFilePaneSelect("local", createdPath)
	cs.openFileManagerModal("rename", "local")
	cs.setFileManagerModalInput("renamed-dir")
	cs.submitFileManagerModal()
	renamedPath := filepath.Join(localDir, "renamed-dir")
	waitForFileTestCond(t, 2*time.Second, func() bool {
		snap := cs.fileManagerSnapshot()
		if snap.Modal.Kind != "" || snap.Local.Loading {
			return false
		}
		_, err := os.Stat(renamedPath)
		return err == nil
	}, "local rename")

	// Local delete via selection + modal
	cs.toggleFilePaneSelect("local", renamedPath)
	cs.openFileManagerModal("delete", "local")
	cs.submitFileManagerModal()
	waitForFileTestCond(t, 2*time.Second, func() bool {
		snap := cs.fileManagerSnapshot()
		if snap.Modal.Kind != "" || snap.Local.Loading {
			return false
		}
		_, err := os.Stat(renamedPath)
		return os.IsNotExist(err)
	}, "local delete")

	// Remote hello + chunked list reassembly
	helloRaw, _ := json.Marshal(filetransfer.FSMessage{
		Type:        filetransfer.FSMsgHello,
		OK:          true,
		Platform:    "windows",
		DeviceName:  "WIN-HOST",
		Separator:   `\`,
		HomeDir:     `C:\Users\alice`,
		DownloadDir: `C:\Users\alice\Downloads`,
		Roots: []filetransfer.FSRoot{
			{ID: "desktop", Label: "Desktop", Path: `C:\Users\alice\Desktop`, Kind: "special"},
			{ID: "drive:C", Label: "C:", Path: `C:\`, Kind: "drive"},
		},
	})
	cs.handleFSMessage(helloRaw)

	entries := make([]filetransfer.FSEntry, 0, 12)
	for i := 0; i < 12; i++ {
		entries = append(entries, filetransfer.FSEntry{
			Name:    "file-" + string(rune('a'+i)) + ".bin",
			Path:    `C:\Users\alice\Desktop\file-` + string(rune('a'+i)) + `.bin`,
			Size:    int64(1024 * (i + 1)),
			ModTime: time.Now().Unix(),
		})
	}
	chunks, err := filetransfer.EncodeFSListResponses(filetransfer.FSMessage{
		RequestID: "req-1",
		OK:        true,
		Path:      `C:\Users\alice\Desktop`,
		Parent:    `C:\Users\alice`,
	}, entries)
	if err != nil {
		t.Fatalf("EncodeFSListResponses: %v", err)
	}
	for _, raw := range chunks {
		cs.handleFSMessage(raw)
	}
	snap = cs.fileManagerSnapshot()
	if !snap.FSSupported || !snap.Ready {
		t.Fatalf("expected remote FS ready, got %+v", snap)
	}
	if snap.Remote.Title != "WIN-HOST" || len(snap.Remote.Entries) != 12 {
		t.Fatalf("remote pane mismatch: title=%q count=%d", snap.Remote.Title, len(snap.Remote.Entries))
	}

	// Security: controller MUST fail closed on unapproved TransferID (never fall back to default dir or remote DestDir).
	if got, err := cs.resolveControllerDownloadDir(filetransfer.Manifest{TransferID: "forged", DestDir: "/etc"}); err == nil || got != "" {
		t.Fatalf("expected error for forged transferID, got (%q, %v)", got, err)
	}
	fm.mu.Lock()
	fm.approvedDownloadDirs["dl-ok"] = localDir
	fm.mu.Unlock()
	if got, err := cs.resolveControllerDownloadDir(filetransfer.Manifest{TransferID: "dl-ok", DestDir: "/etc"}); err != nil || got != localDir {
		t.Fatalf("expected approved localDir %q, got (%q, %v)", localDir, got, err)
	}
}

func TestDualPaneFileManagerUIModalsAndModesClassicAndN4(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a, drain := makeTestAppWithUpdateQueue(t, appearanceDark)
	localDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(localDir, "notes.md"), []byte("# hi"), 0o644)

	cs := &controllerSession{
		app:                    a,
		targetName:             "SM-X800",
		term:                   newSessionTerminalStateForKind(protocol.SessionKindFiles, ""),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
		done:                   make(chan struct{}),
	}
	cs.mediaConnected.Store(true)
	cs.enableFilesMode()
	fm := cs.ensureFileManager()
	cs.navigateFilePane("local", localDir)
	waitForFileTestCond(t, 2*time.Second, func() bool {
		snap := cs.fileManagerSnapshot()
		return !snap.Local.Loading && snap.Local.CurrentPath == localDir
	}, "local pane load")
	fm.fsSupported.Store(true)
	fm.ready.Store(true)
	fm.mu.Lock()
	fm.remote.deviceName = "SM-X800"
	fm.remote.platform = "android"
	fm.remote.currentPath = "/storage/emulated/0/Download"
	fm.remote.entries = []filetransfer.FSEntry{
		{Name: "clip.mp4", Path: "/storage/emulated/0/Download/clip.mp4", Size: 5_400_000, ModTime: time.Now().Unix()},
	}
	fm.mu.Unlock()
	a.session = cs

	// 1. N4 Standalone File Transfer window renders both panes + bottom transfer queue
	a.accountPrefs.ThemePreset = PresetIDN4
	ttN4 := ui.NewTester(func(c *ui.Context) {
		drain()
		a.sessionView(c)
	}, 1280, 780)
	for _, want := range []string{"Local", "SM-X800", "notes.md", "clip.mp4", "Transfer queue", "No tasks", "Upload", "Download"} {
		if !ttN4.HasText(want) {
			t.Fatalf("N4 standalone dual-pane missing %q; texts=%v", want, ttN4.Texts())
		}
	}

	// Expand queue & open New folder modal
	if err := ttN4.Click("Expand"); err != nil {
		t.Fatalf("click Expand queue: %v", err)
	}
	ttN4.Frame()
	if !ttN4.HasText("Collapse") {
		t.Fatalf("expected Collapse button after expanding queue; texts=%v", ttN4.Texts())
	}
	cs.openFileManagerModal("mkdir", "local")
	ttN4.Frame()
	if !ttN4.HasText("New folder") || !ttN4.HasText("Create") {
		t.Fatalf("N4 mkdir modal missing expected text; texts=%v", ttN4.Texts())
	}
	cs.closeFileManagerModal()

	// 2. N4 In-session desktop mode toggles dual-pane overlay with Back to desktop
	cs.term = newSessionTerminalStateForKind(protocol.SessionKindDesktop, "")
	cs.firstFrameReady.Store(true)
	fm.standalone.Store(false)
	fm.open.Store(false)
	cs.toggleFileManager()
	ttInSess := ui.NewTester(func(c *ui.Context) {
		drain()
		a.sessionView(c)
	}, 1280, 780)
	if !ttInSess.HasText("Dual-Pane File Transfer") || !ttInSess.HasText("Back to desktop") {
		t.Fatalf("N4 in-session file overlay missing header/back button; texts=%v", ttInSess.Texts())
	}

	// 3. Classic 12T Dual-Pane File Transfer rendering
	a.accountPrefs.ThemePreset = "12t"
	cs.term = newSessionTerminalStateForKind(protocol.SessionKindFiles, "")
	fm.standalone.Store(true)
	fm.open.Store(true)
	ttClassic := ui.NewTester(func(c *ui.Context) {
		drain()
		a.sessionView(c)
	}, 1280, 780)
	for _, want := range []string{"Local", "SM-X800", "notes.md", "clip.mp4", "Transfer queue", "Upload →", "← Download"} {
		if !ttClassic.HasText(want) {
			t.Fatalf("Classic dual-pane missing %q; texts=%v", want, ttClassic.Texts())
		}
	}
}

func TestHostApprovalIsolationForFileTransferClassicAndN4(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	cmdPath := filepath.Join(t.TempDir(), "host-approval-command.json")
	t.Setenv("DESKPEER_HOST_APPROVAL_COMMAND_PATH", cmdPath)

	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	a.applyHostApproval(hostsession.ApprovalState{
		SessionID:      "sess-files-1",
		ControllerID:   "ctrl-1",
		ControllerName: "MacBook Pro",
		SessionKind:    protocol.SessionKindFiles,
		Permissions:    protocol.FilesOnlyPermissions(),
		RequestedAt:    time.Now().Unix(),
		ExpiresAt:      time.Now().Add(time.Minute).Unix(),
	}, true)

	// 1. N4 Approval Modal shows dedicated File Transfer scope & hides desktop controls
	a.accountPrefs.ThemePreset = PresetIDN4
	ttN4 := ui.NewTester(func(c *ui.Context) {
		drain()
		a.view(c)
	}, 1280, 820)
	for _, want := range []string{"Remote File Transfer request", "Allow this device to transfer files?", "Allow File Transfer"} {
		if !ttN4.HasText(want) {
			t.Fatalf("N4 files approval modal missing %q; texts=%v", want, ttN4.Texts())
		}
	}
	for _, forbidden := range []string{"View only", "Mouse & keyboard", "Trust this device for future sessions"} {
		if ttN4.HasText(forbidden) {
			t.Fatalf("N4 files approval modal must NOT display desktop control %q", forbidden)
		}
	}

	// 2. Classic 12T Approval Modal shows dedicated File Transfer scope & writes FilesOnlyPermissions
	a.accountPrefs.ThemePreset = "12t"
	ttClassic := ui.NewTester(func(c *ui.Context) {
		drain()
		a.view(c)
	}, 1280, 820)
	if !ttClassic.HasText("Allow File Transfer") {
		t.Fatalf("Classic files approval modal missing Allow File Transfer; texts=%v", ttClassic.Texts())
	}
	if ttClassic.HasText("Allow View Only") || ttClassic.HasText("Mouse control") {
		t.Fatal("Classic files approval modal must NOT display desktop controls")
	}
	if err := ttClassic.Click("Allow File Transfer"); err != nil {
		t.Fatalf("click Allow File Transfer: %v", err)
	}
	ttClassic.Frame()

	cmd, err := hostsession.LoadApprovalCommand(cmdPath)
	if err != nil {
		t.Fatalf("LoadApprovalCommand: %v", err)
	}
	if cmd.Action != hostsession.ActionAllow || cmd.TrustController {
		t.Fatalf("unexpected approval command: %+v", cmd)
	}
	if cmd.Permissions != protocol.FilesOnlyPermissions() {
		t.Fatalf("permissions = %+v, want FilesOnlyPermissions", cmd.Permissions)
	}
	if strings.Contains(cmd.SessionID, " ") || cmd.SessionID != "sess-files-1" {
		t.Fatalf("sessionID = %q", cmd.SessionID)
	}

	// 3. Active host session banner & floating overlay hide desktop controls for SessionKindFiles
	a.applyHostApproval(hostsession.ApprovalState{}, false)
	a.showHostOverlayFn = func() {}
	a.destroyHostOverlayFn = func() {}
	a.applyHostSessionState(hostsession.State{
		Active:         true,
		SessionID:      "sess-files-1",
		ControllerID:   "ctrl-1",
		ControllerName: "MacBook Pro",
		SessionKind:    protocol.SessionKindFiles,
		Permissions:    protocol.FilesOnlyPermissions(),
		StartedAt:      time.Now().Unix(),
		UpdatedAt:      time.Now().Unix(),
	}, true)

	a.accountPrefs.ThemePreset = PresetIDN4
	ttN4Banner := ui.NewTester(a.view, 1200, 760)
	if !ttN4Banner.HasText("Remote File Transfer active") || !ttN4Banner.HasText("Kill Switch") {
		t.Fatalf("N4 active files host banner missing status/disconnect; texts=%v", ttN4Banner.Texts())
	}
	if ttN4Banner.HasText("Pause input") {
		t.Fatal("N4 active files host banner must hide Pause input")
	}
	ttN4Overlay := ui.NewTester(a.renderN4HostOverlay, 660, 82)
	if !ttN4Overlay.HasText("Remote File Transfer active") || !ttN4Overlay.HasText("Kill Switch") {
		t.Fatalf("N4 active files overlay missing status/disconnect; texts=%v", ttN4Overlay.Texts())
	}
	a.accountPrefs.ThemePreset = "12t"
	a.hostOverlayExpanded = true
	ttClassicDock := ui.NewTester(a.hostSessionOverlayView, hostSessionPanelWidth, hostSessionPanelCompactHeight)
	if !ttClassicDock.HasText("Remote File Transfer active") || !ttClassicDock.HasText("Kill Switch") {
		t.Fatalf("Classic active files dock missing status/disconnect; texts=%v", ttClassicDock.Texts())
	}
	if ttClassicDock.HasText("Pause Remote Input") || ttClassicDock.HasText("Expand Shield") {
		t.Fatal("Classic active files dock must hide desktop input/shield controls")
	}
}

func TestFileManagerCR3SecurityLifecycleAndUXRegression(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	localDir := t.TempDir()
	cs := &controllerSession{
		id:          "sess-fm-cr3",
		permissions: protocol.Permissions{Screen: true, Files: true}, // View-only + Files allowed
		filesReady:  true,
		done:        make(chan struct{}),
	}
	fm := cs.ensureFileManager()

	// 1. resolveControllerDownloadDir MUST fail closed for unknown/unapproved TransferID.
	if _, err := cs.resolveControllerDownloadDir(filetransfer.Manifest{TransferID: "unapproved-id"}); err == nil {
		t.Fatal("resolveControllerDownloadDir must reject unapproved TransferID (fail closed)")
	}

	// 2. Multi-file download completes ONLY after BOTH ackReceived AND filesDone >= fileCount, then evicts approvedDownloadDirs.
	taskID := "dl-race-1"
	fm.mu.Lock()
	fm.tasksByID[taskID] = &fileTransferTask{
		id:        taskID,
		direction: "download",
		name:      "folder",
		targetDir: localDir,
		localPath: localDir,
		status:    "active",
		cancelCh:  make(chan struct{}),
	}
	fm.tasks = append(fm.tasks, fm.tasksByID[taskID])
	fm.approvedDownloadDirs[taskID] = localDir
	fm.mu.Unlock()

	if dir, err := cs.resolveControllerDownloadDir(filetransfer.Manifest{TransferID: taskID}); err != nil || dir != localDir {
		t.Fatalf("approved download dir = (%q, %v), want (%q, nil)", dir, err, localDir)
	}
	// File 1 arrives before DownloadAck -> must NOT prematurely finish!
	cs.updateDownloadTaskFromEvent(filetransfer.Event{
		Type:     "complete",
		Manifest: filetransfer.Manifest{ID: "f1", TransferID: taskID},
		Total:    100,
	})
	fm.mu.Lock()
	if fm.tasksByID[taskID].status != "active" {
		t.Fatalf("download finalized before ackReceived: status=%q", fm.tasksByID[taskID].status)
	}
	fm.mu.Unlock()

	// DownloadAck arrives with FileCount=2 -> still active until File 2 finishes!
	cs.handleFSDownloadAck(filetransfer.FSMessage{
		Type:       filetransfer.FSMsgDownloadAck,
		TransferID: taskID,
		OK:         true,
		FileCount:  2,
		TotalBytes: 250,
	})
	fm.mu.Lock()
	if fm.tasksByID[taskID].status != "active" {
		t.Fatalf("download finalized at 1/2 files: status=%q", fm.tasksByID[taskID].status)
	}
	fm.mu.Unlock()

	// File 2 arrives -> now completes AND evicts approvedDownloadDirs!
	cs.updateDownloadTaskFromEvent(filetransfer.Event{
		Type:     "complete",
		Manifest: filetransfer.Manifest{ID: "f2", TransferID: taskID},
		Total:    150,
	})
	fm.mu.Lock()
	doneStatus := fm.tasksByID[taskID].status
	fm.mu.Unlock()
	if doneStatus != "done" {
		t.Fatalf("download status after 2/2 = %q, want done", doneStatus)
	}
	if _, err := cs.resolveControllerDownloadDir(filetransfer.Manifest{TransferID: taskID}); err == nil {
		t.Fatal("approvedDownloadDirs must be evicted immediately after download completion")
	}

	// 3. Filter prunes hidden selections & SelectedCount reflects visible entries only.
	fm.mu.Lock()
	fm.local.entries = []filetransfer.FSEntry{
		{Name: "alpha.txt", Path: filepath.Join(localDir, "alpha.txt")},
		{Name: "beta.txt", Path: filepath.Join(localDir, "beta.txt")},
	}
	fm.local.selected = map[string]bool{
		filepath.Join(localDir, "alpha.txt"): true,
		filepath.Join(localDir, "beta.txt"):  true,
	}
	fm.mu.Unlock()
	cs.setFilePaneFilter("local", "alpha")
	snap := cs.fileManagerSnapshot()
	if snap.Local.SelectedCount != 1 {
		t.Fatalf("SelectedCount after filter = %d, want 1", snap.Local.SelectedCount)
	}
	fm.mu.Lock()
	sel := selectedEntriesInOrder(&fm.local)
	fm.mu.Unlock()
	if len(sel) != 1 || sel[0].Name != "alpha.txt" {
		t.Fatalf("selectedEntriesInOrder after filter = %+v, want only alpha.txt", sel)
	}

	// 4. closeFileManagerModal is ignored while modal.busy == true.
	fm.mu.Lock()
	fm.modal = fileManagerModal{kind: "mkdir", side: "remote", busy: true}
	fm.mu.Unlock()
	cs.closeFileManagerModal()
	fm.mu.Lock()
	if fm.modal.kind != "mkdir" || !fm.modal.busy {
		t.Fatalf("closeFileManagerModal must not dismiss busy modal: %+v", fm.modal)
	}
	fm.modal = fileManagerModal{}
	fm.mu.Unlock()

	// 5. FSMsgHello{OK: false} sets fm.ready=true so standalone Waiting Overlay clears to show error banner.
	fm.standalone.Store(true)
	fm.ready.Store(false)
	rawHelloErr, _ := filetransfer.EncodeFSMessage(filetransfer.FSMessage{
		Type:  filetransfer.FSMsgHello,
		OK:    false,
		Error: "File transfer is disabled on the remote device.",
	})
	cs.handleFSMessage(rawHelloErr)
	if !fm.ready.Load() {
		t.Fatal("FSMsgHello error must set fm.ready=true so standalone Files session reveals the error banner")
	}

	// 6. canCaptureWinKey is blocked when file manager is open.
	fm.standalone.Store(false)
	fm.open.Store(true)
	cs.sessionWinFocused.Store(true)
	cs.permissions = protocol.AllPermissions()
	if cs.canCaptureWinKey() {
		t.Fatal("canCaptureWinKey must be false while dual-pane file manager overlay is open")
	}

	// 7. Live permission revocation cancels active tasks & closes non-standalone file manager.
	fm.mu.Lock()
	fm.tasksByID["dl-revoke"] = &fileTransferTask{id: "dl-revoke", direction: "download", status: "active", cancelCh: make(chan struct{})}
	fm.tasks = append(fm.tasks, fm.tasksByID["dl-revoke"])
	fm.approvedDownloadDirs["dl-revoke"] = localDir
	fm.mu.Unlock()
	cs.setPermissions(protocol.Permissions{Screen: true, Files: false})
	if fm.open.Load() {
		t.Fatal("revoking Files permission must close non-standalone file manager overlay")
	}
	if _, err := cs.resolveControllerDownloadDir(filetransfer.Manifest{TransferID: "dl-revoke"}); err == nil {
		t.Fatal("revoking Files permission must clear approvedDownloadDirs")
	}

	// 8. N4 View-Only session with Files=true keeps FilesDisabled=false (toolbar button enabled).
	a, _ := makeTestAppWithUpdateQueue(t, appearanceLight)
	csVO := &controllerSession{
		id:          "sess-vo-files",
		permissions: protocol.Permissions{Screen: true, Files: true},
		filesReady:  true,
		done:        make(chan struct{}),
	}
	csVO.channels.Files = &webrtc.DataChannel{}
	stVO := a.buildN4SessionState(&ui.Context{}, csVO, sessionStageStatus{})
	if !stVO.ViewOnly || stVO.FilesDisabled {
		t.Fatalf("View-Only with Files=true: ViewOnly=%v FilesDisabled=%v, want (true, false)", stVO.ViewOnly, stVO.FilesDisabled)
	}
}
