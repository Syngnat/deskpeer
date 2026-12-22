package agentapp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

type fakeClipboardBackend struct {
	mu      sync.Mutex
	kind    clipboard.Kind
	data    []byte
	err     error
	seq     uint64
	reads   int
	writes  []fakeClipboardWrite
	noCount bool
}

type fakeClipboardWrite struct {
	kind clipboard.Kind
	data []byte
}

func (f *fakeClipboardBackend) set(kind clipboard.Kind, data []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.kind = kind
	f.data = append([]byte(nil), data...)
	f.err = nil
	f.seq++
}

func (f *fakeClipboardBackend) ChangeCount() (uint64, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.noCount {
		return 0, false
	}
	return f.seq, true
}

func (f *fakeClipboardBackend) Read() (clipboard.Kind, []byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	if f.err != nil {
		return 0, nil, f.err
	}
	return f.kind, append([]byte(nil), f.data...), nil
}

func (f *fakeClipboardBackend) Write(kind clipboard.Kind, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes = append(f.writes, fakeClipboardWrite{kind: kind, data: append([]byte(nil), data...)})
	return nil
}

func (f *fakeClipboardBackend) readCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reads
}

func (f *fakeClipboardBackend) writeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.writes)
}

func newConnectedClipboardAndFilesPair(t *testing.T) (clipDC *webrtc.DataChannel, filesDC *webrtc.DataChannel, clipMsgs <-chan []byte, fileMsgs <-chan []byte) {
	t.Helper()
	me := &webrtc.MediaEngine{}
	api := webrtc.NewAPI(webrtc.WithMediaEngine(me))
	pc1, err := api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	pc2, err := api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		_ = pc1.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = pc1.Close()
		_ = pc2.Close()
	})

	clipCh := make(chan []byte, 16)
	fileCh := make(chan []byte, 16)
	clipOpen := make(chan struct{})
	filesOpen := make(chan struct{})
	var clipOnce, filesOnce sync.Once

	dcClip, err := pc1.CreateDataChannel(protocol.DataChannelClipboard, nil)
	if err != nil {
		t.Fatal(err)
	}
	dcClip.OnOpen(func() { clipOnce.Do(func() { close(clipOpen) }) })

	dcFiles, err := pc1.CreateDataChannel(protocol.DataChannelFiles, nil)
	if err != nil {
		t.Fatal(err)
	}
	dcFiles.OnOpen(func() { filesOnce.Do(func() { close(filesOpen) }) })

	pc2.OnDataChannel(func(dc2 *webrtc.DataChannel) {
		switch dc2.Label() {
		case protocol.DataChannelClipboard:
			dc2.OnMessage(func(msg webrtc.DataChannelMessage) {
				clipCh <- append([]byte(nil), msg.Data...)
			})
		case protocol.DataChannelFiles:
			dc2.OnMessage(func(msg webrtc.DataChannelMessage) {
				fileCh <- append([]byte(nil), msg.Data...)
			})
		}
	})

	var mux sync.Mutex
	pc1.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c != nil {
			mux.Lock()
			_ = pc2.AddICECandidate(c.ToJSON())
			mux.Unlock()
		}
	})
	pc2.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c != nil {
			mux.Lock()
			_ = pc1.AddICECandidate(c.ToJSON())
			mux.Unlock()
		}
	})

	offer, err := pc1.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := pc1.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	if err := pc2.SetRemoteDescription(offer); err != nil {
		t.Fatal(err)
	}
	answer, err := pc2.CreateAnswer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := pc2.SetLocalDescription(answer); err != nil {
		t.Fatal(err)
	}
	if err := pc1.SetRemoteDescription(answer); err != nil {
		t.Fatal(err)
	}

	deadline := time.After(5 * time.Second)
	for _, ch := range []chan struct{}{clipOpen, filesOpen} {
		select {
		case <-ch:
		case <-deadline:
			t.Fatal("data channels did not open in time")
		}
	}
	return dcClip, dcFiles, clipCh, fileCh
}

func TestClipboardLoopNeverAutoUploadsKindFiles(t *testing.T) {
	dcClip, dcFiles, clipMsgs, fileMsgs := newConnectedClipboardAndFilesPair(t)
	tmpFile := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(tmpFile, []byte("private-host-file"), 0o600); err != nil {
		t.Fatal(err)
	}
	encodedFiles, err := clipboard.EncodeFiles([]string{tmpFile})
	if err != nil {
		t.Fatal(err)
	}

	ag := &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	s := &liveSession{
		agent: ag,
		id:    "sess-clip-files-1",
		// Even with ClipboardFiles and Files enabled, background polling must NEVER auto-upload KindFiles.
		permissions: protocol.Permissions{
			Screen:         true,
			Clipboard:      true,
			Files:          true,
			ClipboardFiles: true,
		},
		channels: session.Channels{Clipboard: dcClip, Files: dcFiles},
		done:     make(chan struct{}),
	}
	s.clipboardEnabled.Store(true)
	s.filesReady.Store(true)

	backend := &fakeClipboardBackend{}
	backend.set(clipboard.KindFiles, encodedFiles)

	var lastChange uint64
	var hasLastChange bool
	// Poll multiple times with KindFiles present.
	s.pollClipboardOnce(backend, backend, true, &lastChange, &hasLastChange)
	s.pollClipboardOnce(backend, backend, true, &lastChange, &hasLastChange)

	s.clipboardFileMu.Lock()
	hasActiveUpload := s.clipboardFileCancel != nil
	s.clipboardFileMu.Unlock()
	if hasActiveUpload {
		t.Fatal("KindFiles polling must never start a background clipboard file upload")
	}
	s.clipboardMu.Lock()
	gotHash := s.clipboardHash
	s.clipboardMu.Unlock()
	if gotHash != clipboardHash(clipboard.KindFiles, encodedFiles) {
		t.Fatalf("clipboardHash was not updated for skipped KindFiles")
	}

	// Now copy normal text; receiving it on clipMsgs proves no file frame or KindFiles frame preceded it.
	backend.set(clipboard.KindText, []byte("hello safe clipboard"))
	s.pollClipboardOnce(backend, backend, true, &lastChange, &hasLastChange)

	select {
	case raw := <-clipMsgs:
		rawKind, payload, err := session.DecodeFrame(raw)
		if err != nil {
			t.Fatalf("DecodeFrame: %v", err)
		}
		if clipboard.Kind(rawKind) != clipboard.KindText || string(payload) != "hello safe clipboard" {
			t.Fatalf("unexpected clipboard frame: kind=%d payload=%q", rawKind, string(payload))
		}
	case <-time.After(3 * time.Second):
		t.Fatal("expected KindText frame on clipboard channel")
	}

	// Copy PNG image; ensure PNG still syncs normally.
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0}
	backend.set(clipboard.KindPNG, pngBytes)
	s.pollClipboardOnce(backend, backend, true, &lastChange, &hasLastChange)

	select {
	case raw := <-clipMsgs:
		rawKind, payload, err := session.DecodeFrame(raw)
		if err != nil {
			t.Fatalf("DecodeFrame PNG: %v", err)
		}
		if clipboard.Kind(rawKind) != clipboard.KindPNG || string(payload) != string(pngBytes) {
			t.Fatalf("unexpected PNG clipboard frame: kind=%d len=%d", rawKind, len(payload))
		}
	case <-time.After(3 * time.Second):
		t.Fatal("expected KindPNG frame on clipboard channel")
	}

	select {
	case raw := <-fileMsgs:
		t.Fatalf("expected ZERO frames on files channel from KindFiles clipboard polling, got %d bytes", len(raw))
	default:
	}

	// agentOnly sessions must never poll the clipboard backend at all.
	agentOnlySession := &liveSession{
		agent:       ag,
		id:          "sess-agent-only",
		agentOnly:   true,
		permissions: protocol.Permissions{Clipboard: true},
		channels:    session.Channels{Clipboard: dcClip},
		done:        make(chan struct{}),
	}
	agentOnlySession.clipboardEnabled.Store(true)
	agentBackend := &fakeClipboardBackend{}
	agentBackend.set(clipboard.KindText, []byte("should not read"))
	var agentLast uint64
	var agentHasLast bool
	agentOnlySession.pollClipboardOnce(agentBackend, agentBackend, true, &agentLast, &agentHasLast)
	if agentBackend.readCount() != 0 {
		t.Fatalf("agentOnly session polled clipboard backend %d times, want 0", agentBackend.readCount())
	}
}

func TestControlClipboardStateDisableStopsSyncAndCancelsActiveTransfer(t *testing.T) {
	dcClip, dcFiles, clipMsgs, _ := newConnectedClipboardAndFilesPair(t)
	ag := &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	s := &liveSession{
		agent: ag,
		id:    "sess-clip-toggle-1",
		permissions: protocol.Permissions{
			Screen:    true,
			Clipboard: true,
			Files:     true,
		},
		channels: session.Channels{Clipboard: dcClip, Files: dcFiles},
		done:     make(chan struct{}),
	}
	s.clipboardEnabled.Store(true)

	// Simulate an active clipboard file transfer cancellation handle.
	var transferCanceled atomic.Bool
	activeCtx, activeCancel := context.WithCancel(context.Background())
	s.clipboardFileMu.Lock()
	s.clipboardFileSeq = 1
	s.clipboardFileCancel = func() {
		transferCanceled.Store(true)
		activeCancel()
	}
	s.clipboardFileMu.Unlock()

	disabled := false
	rawDisable, err := json.Marshal(protocol.ControlMessage{
		Type:    protocol.ControlClipboardState,
		Enabled: &disabled,
	})
	if err != nil {
		t.Fatal(err)
	}
	s.handleControl(rawDisable)

	if s.clipboardEnabled.Load() {
		t.Fatal("ControlClipboardState(false) must set clipboardEnabled=false")
	}
	if !transferCanceled.Load() || activeCtx.Err() == nil {
		t.Fatal("ControlClipboardState(false) must cancel any active clipboard file transfer")
	}

	// Outbound polling must be completely skipped when disabled.
	backend := &fakeClipboardBackend{}
	backend.set(clipboard.KindText, []byte("must not sync while disabled"))
	var lastChange uint64
	var hasLastChange bool
	s.pollClipboardOnce(backend, backend, true, &lastChange, &hasLastChange)
	if backend.readCount() != 0 {
		t.Fatalf("expected 0 backend reads while clipboardEnabled=false, got %d", backend.readCount())
	}

	// Inbound clipboard writes must also be dropped while disabled.
	s.handleClipboardWithBackend(session.EncodeFrame(byte(clipboard.KindText), []byte("remote text")), backend)
	if backend.writeCount() != 0 {
		t.Fatalf("expected 0 backend writes while clipboardEnabled=false, got %d", backend.writeCount())
	}

	// Re-enabling resumes outbound and inbound clipboard sync.
	enabled := true
	rawEnable, err := json.Marshal(protocol.ControlMessage{
		Type:    protocol.ControlClipboardState,
		Enabled: &enabled,
	})
	if err != nil {
		t.Fatal(err)
	}
	s.handleControl(rawEnable)
	if !s.clipboardEnabled.Load() {
		t.Fatal("ControlClipboardState(true) should re-enable clipboardEnabled when permission allows")
	}
	s.pollClipboardOnce(backend, backend, true, &lastChange, &hasLastChange)
	select {
	case raw := <-clipMsgs:
		rawKind, payload, err := session.DecodeFrame(raw)
		if err != nil {
			t.Fatalf("DecodeFrame: %v", err)
		}
		if clipboard.Kind(rawKind) != clipboard.KindText || string(payload) != "must not sync while disabled" {
			t.Fatalf("unexpected frame after re-enable: kind=%d payload=%q", rawKind, string(payload))
		}
	case <-time.After(3 * time.Second):
		t.Fatal("expected clipboard sync to resume after ControlClipboardState(true)")
	}

	// When host revokes Clipboard permission, ControlClipboardState(true) must not escalate,
	// while ControlClipboardState(false) must still cancel any active transfer.
	s.permsMu.Lock()
	s.permissions.Clipboard = false
	s.permsMu.Unlock()
	s.clipboardEnabled.Store(false)

	var canceledWithoutPerm atomic.Bool
	s.clipboardFileMu.Lock()
	s.clipboardFileSeq++
	s.clipboardFileCancel = func() { canceledWithoutPerm.Store(true) }
	s.clipboardFileMu.Unlock()

	s.handleControl(rawEnable)
	if s.clipboardEnabled.Load() {
		t.Fatal("ControlClipboardState(true) must not escalate when Clipboard permission is false")
	}
	s.handleControl(rawDisable)
	if !canceledWithoutPerm.Load() {
		t.Fatal("ControlClipboardState(false) must cancel active clipboard file transfer even when Clipboard permission is false")
	}
}

func TestHandleFileRejectsClipboardPurposeFailClosedWithoutErrorOrProgress(t *testing.T) {
	dc, msgs := newConnectedControlPair(t)
	tmpDir := t.TempDir()
	downloadDirPath := filepath.Join(tmpDir, "downloads")
	t.Setenv("DESKPEER_DOWNLOAD_DIR", downloadDirPath)

	hostStatePath := filepath.Join(tmpDir, "host-session.json")
	ag := &agent{
		log:           slog.New(slog.NewTextHandler(io.Discard, nil)),
		hostStatePath: hostStatePath,
	}
	s := &liveSession{
		agent: ag,
		id:    "sess-file-clip-1",
		permissions: protocol.Permissions{
			Screen:         true,
			Files:          true,
			Clipboard:      true,
			ClipboardFiles: false,
		},
		channels: session.Channels{Control: dc},
		done:     make(chan struct{}),
	}
	s.videoRTP.Store(true)
	ag.current = s

	// 1. Send a full PurposeClipboard file batch (manifest + chunk + complete) while Files=true.
	clipContent := []byte("clipboard-screenshot-file-payload")
	clipSum := sha256.Sum256(clipContent)
	clipID := strings.Repeat("a", 32)
	batchID := strings.Repeat("b", 32)
	clipManifest, err := filetransfer.EncodeManifest(filetransfer.Manifest{
		ID:         clipID,
		Name:       "pixpin.png",
		Size:       int64(len(clipContent)),
		SHA256:     hex.EncodeToString(clipSum[:]),
		Purpose:    filetransfer.PurposeClipboard,
		BatchID:    batchID,
		BatchIndex: 0,
		BatchCount: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	clipChunk, err := filetransfer.EncodeChunk(clipID, 0, clipContent)
	if err != nil {
		t.Fatal(err)
	}
	clipComplete, err := filetransfer.EncodeComplete(filetransfer.Complete{ID: clipID})
	if err != nil {
		t.Fatal(err)
	}

	s.handleFile(clipManifest)
	s.handleFile(clipChunk)
	s.handleFile(clipComplete)

	// Verify downloadDir has zero files (not even .part temp files).
	entries, err := os.ReadDir(downloadDirPath)
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("ReadDir after clipboard file: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected ZERO files in downloadDir after PurposeClipboard rejection, got %d", len(entries))
	}

	// 2. Also send a PurposeClipboard sequence while Files=false — must still emit ZERO ControlError.
	s.permsMu.Lock()
	s.permissions.Files = false
	s.permsMu.Unlock()
	clipID2 := strings.Repeat("c", 32)
	clipManifest2, _ := filetransfer.EncodeManifest(filetransfer.Manifest{
		ID:         clipID2,
		Name:       "pixpin2.png",
		Size:       int64(len(clipContent)),
		SHA256:     hex.EncodeToString(clipSum[:]),
		Purpose:    filetransfer.PurposeClipboard,
		BatchID:    batchID,
		BatchIndex: 0,
		BatchCount: 1,
	})
	clipChunk2, _ := filetransfer.EncodeChunk(clipID2, 0, clipContent)
	clipComplete2, _ := filetransfer.EncodeComplete(filetransfer.Complete{ID: clipID2})
	s.handleFile(clipManifest2)
	s.handleFile(clipChunk2)
	s.handleFile(clipComplete2)

	// 3. Re-enable Files=true and send a normal file (Purpose == ""); ordered control channel
	// guarantees any stray ControlError / ControlFileProgress from steps 1-2 would arrive before this ACK.
	s.permsMu.Lock()
	s.permissions.Files = true
	s.permsMu.Unlock()

	normalContent := []byte("normal manual file transfer")
	normalSum := sha256.Sum256(normalContent)
	normalID := strings.Repeat("e", 32)
	normalManifest, _ := filetransfer.EncodeManifest(filetransfer.Manifest{
		ID:     normalID,
		Name:   "report.txt",
		Size:   int64(len(normalContent)),
		SHA256: hex.EncodeToString(normalSum[:]),
	})
	normalChunk, _ := filetransfer.EncodeChunk(normalID, 0, normalContent)
	normalComplete, _ := filetransfer.EncodeComplete(filetransfer.Complete{ID: normalID})

	s.handleFile(normalManifest)
	s.handleFile(normalChunk)
	s.handleFile(normalComplete)

	var sawNormalStart, sawNormalDone bool
	var savedPath string
	deadline := time.After(3 * time.Second)
	for !sawNormalDone {
		select {
		case msg := <-msgs:
			if msg.Type == protocol.ControlError {
				t.Fatalf("expected ZERO ControlError messages for PurposeClipboard, got: %+v", msg)
			}
			if msg.Type == protocol.ControlFileProgress {
				if msg.FileID == clipID || msg.FileID == clipID2 {
					t.Fatalf("expected ZERO ControlFileProgress messages for PurposeClipboard, got: %+v", msg)
				}
				if msg.FileID == normalID {
					if msg.FileDone {
						sawNormalDone = true
						savedPath = msg.FilePath
					} else {
						sawNormalStart = true
					}
				}
			}
		case <-deadline:
			t.Fatal("timed out waiting for normal file completion ACK")
		}
	}
	if !sawNormalStart || !sawNormalDone {
		t.Fatalf("expected start and done ControlFileProgress for normal file, got start=%v done=%v", sawNormalStart, sawNormalDone)
	}
	gotBytes, err := os.ReadFile(savedPath)
	if err != nil {
		t.Fatalf("ReadFile(%q): %v", savedPath, err)
	}
	if string(gotBytes) != string(normalContent) {
		t.Fatalf("saved normal file content = %q, want %q", string(gotBytes), string(normalContent))
	}
	entries, err = os.ReadDir(downloadDirPath)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "report.txt" {
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		t.Fatalf("expected only report.txt in downloadDir, got %v", names)
	}
}

func TestHandleFileClipboardPurposeNeverEmitsControlFileProgressEvenIfOptedIn(t *testing.T) {
	dc, msgs := newConnectedControlPair(t)
	downloadDirPath := filepath.Join(t.TempDir(), "downloads")
	t.Setenv("DESKPEER_DOWNLOAD_DIR", downloadDirPath)

	rx, err := filetransfer.NewReceiver(downloadDirPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rx.Close() }()
	rx.SetAllowClipboardFiles(true)

	ag := &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	s := &liveSession{
		agent: ag,
		id:    "sess-file-clip-optin",
		permissions: protocol.Permissions{
			Screen:         true,
			Files:          true,
			Clipboard:      true,
			ClipboardFiles: false, // avoids touching real OS clipboard in setClipboardFiles
		},
		channels: session.Channels{Control: dc},
		fileRx:   rx,
		done:     make(chan struct{}),
	}
	s.videoRTP.Store(true)

	clipContent := []byte("opt-in clipboard file content")
	clipSum := sha256.Sum256(clipContent)
	clipID := strings.Repeat("1", 32)
	batchID := strings.Repeat("2", 32)
	clipManifest, _ := filetransfer.EncodeManifest(filetransfer.Manifest{
		ID:         clipID,
		Name:       "clip.bin",
		Size:       int64(len(clipContent)),
		SHA256:     hex.EncodeToString(clipSum[:]),
		Purpose:    filetransfer.PurposeClipboard,
		BatchID:    batchID,
		BatchIndex: 0,
		BatchCount: 1,
	})
	clipChunk, _ := filetransfer.EncodeChunk(clipID, 0, clipContent)
	clipComplete, _ := filetransfer.EncodeComplete(filetransfer.Complete{ID: clipID})
	s.handleFile(clipManifest)
	s.handleFile(clipChunk)
	s.handleFile(clipComplete)

	// Send normal file as ordered sentinel on control channel.
	normalContent := []byte("sentinel")
	normalSum := sha256.Sum256(normalContent)
	normalID := strings.Repeat("3", 32)
	normalManifest, _ := filetransfer.EncodeManifest(filetransfer.Manifest{
		ID:     normalID,
		Name:   "sentinel.txt",
		Size:   int64(len(normalContent)),
		SHA256: hex.EncodeToString(normalSum[:]),
	})
	normalChunk, _ := filetransfer.EncodeChunk(normalID, 0, normalContent)
	normalComplete, _ := filetransfer.EncodeComplete(filetransfer.Complete{ID: normalID})
	s.handleFile(normalManifest)
	s.handleFile(normalChunk)
	s.handleFile(normalComplete)

	deadline := time.After(3 * time.Second)
	for {
		select {
		case msg := <-msgs:
			if msg.Type == protocol.ControlError {
				t.Fatalf("unexpected ControlError: %+v", msg)
			}
			if msg.Type == protocol.ControlFileProgress && msg.FileID == clipID {
				t.Fatalf("PurposeClipboard must NEVER emit ControlFileProgress even when receiver opted in, got: %+v", msg)
			}
			if msg.Type == protocol.ControlFileProgress && msg.FileID == normalID && msg.FileDone {
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for sentinel file ACK")
		}
	}
}

func TestHostPermissionsHygieneClipboardFiles(t *testing.T) {
	if protocol.AllPermissions().ClipboardFiles {
		t.Fatal("AllPermissions().ClipboardFiles must default to false")
	}
	if protocol.DefaultAttendedPermissions().ClipboardFiles {
		t.Fatal("DefaultAttendedPermissions().ClipboardFiles must default to false")
	}

	fullWithClipFiles := protocol.Permissions{
		Screen:         true,
		Mouse:          true,
		Keyboard:       true,
		Clipboard:      true,
		Files:          true,
		ClipboardFiles: true,
		Terminal:       true,
	}
	for _, goos := range []string{"freebsd", "android", "ios", ""} {
		got := sanitizeClipboardFilesPermissionForOS(fullWithClipFiles, goos)
		if got.ClipboardFiles {
			t.Fatalf("sanitizeClipboardFilesPermissionForOS(%q) must force ClipboardFiles=false", goos)
		}
		if !got.Clipboard || !got.Files || !got.Terminal {
			t.Fatalf("sanitizeClipboardFilesPermissionForOS(%q) altered unrelated permissions: %+v", goos, got)
		}
	}
	for _, goos := range []string{"windows", "darwin", "linux"} {
		got := sanitizeClipboardFilesPermissionForOS(fullWithClipFiles, goos)
		if !got.ClipboardFiles {
			t.Fatalf("sanitizeClipboardFilesPermissionForOS(%q) should preserve explicit ClipboardFiles=true", goos)
		}
	}

	// Default intersection must keep ClipboardFiles=false on all OSes.
	reqClipFiles := protocol.Permissions{Screen: true, Clipboard: true, Files: true, ClipboardFiles: true}
	if merged := intersectPermissions(protocol.DefaultAttendedPermissions(), &reqClipFiles); merged.ClipboardFiles {
		t.Fatalf("intersectPermissions with DefaultAttendedPermissions must keep ClipboardFiles=false: %+v", merged)
	}

	// Runtime enforcement when !clipboard.SupportsFiles().
	mergedBoth := intersectPermissions(fullWithClipFiles, &reqClipFiles)
	if !clipboard.SupportsFiles() && mergedBoth.ClipboardFiles {
		t.Fatalf("intersectPermissions must force ClipboardFiles=false when !clipboard.SupportsFiles(): %+v", mergedBoth)
	}

	dir := t.TempDir()
	ag := &agent{
		hostStatePath: filepath.Join(dir, "host-session.json"),
		pending: map[string]*pendingApproval{
			"sess-hygiene": {
				controllerID: "ctrl-1",
				permissions:  fullWithClipFiles,
				approved:     true,
			},
		},
	}
	if _, perms, ok := ag.peekPendingForOffer("sess-hygiene", "ctrl-1"); !ok || (!clipboard.SupportsFiles() && perms.ClipboardFiles) {
		t.Fatalf("peekPendingForOffer must force ClipboardFiles=false when unsupported: ok=%v perms=%+v", ok, perms)
	}
	if perms := ag.peekPendingPermissions("sess-hygiene", "ctrl-1"); !clipboard.SupportsFiles() && perms.ClipboardFiles {
		t.Fatalf("peekPendingPermissions must force ClipboardFiles=false when unsupported: %+v", perms)
	}

	s := &liveSession{
		agent:       ag,
		id:          "sess-hygiene-live",
		permissions: protocol.Permissions{Screen: true, Clipboard: true, Files: true},
		done:        make(chan struct{}),
	}
	ag.current = s
	var canceled atomic.Bool
	s.clipboardFileMu.Lock()
	s.clipboardFileSeq = 1
	s.clipboardFileCancel = func() { canceled.Store(true) }
	s.clipboardFileMu.Unlock()

	ag.updateHostPermissions("sess-hygiene-live", fullWithClipFiles)
	if !clipboard.SupportsFiles() {
		if s.currentPermissions().ClipboardFiles {
			t.Fatalf("updateHostPermissions must force ClipboardFiles=false when !clipboard.SupportsFiles(): %+v", s.currentPermissions())
		}
		if !canceled.Load() {
			t.Fatal("updateHostPermissions should cancel active clipboard file transfer when ClipboardFiles is forced false")
		}
	}
}

func TestPollClipboardRetriesSameSequenceAfterTransientErrBusy(t *testing.T) {
	clipDC, _, clipMsgs, _ := newConnectedClipboardAndFilesPair(t)
	s := &liveSession{
		id:          "sess-clip-retry-busy",
		permissions: protocol.Permissions{Screen: true, Clipboard: true},
		done:        make(chan struct{}),
	}
	s.clipboardEnabled.Store(true)
	s.channels.Clipboard = clipDC

	backend := &fakeClipboardBackend{
		kind: clipboard.KindText,
		data: []byte("admin powershell logs"),
		err:  clipboard.ErrBusy,
		seq:  7,
	}
	var lastChange uint64
	var hasLastChange bool

	// First tick hits transient ErrBusy (e.g. Windows Terminal / Clipboard History contention).
	s.pollClipboardOnce(backend, backend, true, &lastChange, &hasLastChange)
	if hasLastChange {
		t.Fatalf("transient ErrBusy must not advance lastChange (got seq=%d)", lastChange)
	}

	// Clipboard becomes readable with the SAME OS sequence number (7).
	backend.mu.Lock()
	backend.err = nil
	backend.mu.Unlock()
	s.pollClipboardOnce(backend, backend, true, &lastChange, &hasLastChange)
	if !hasLastChange || lastChange != 7 {
		t.Fatalf("expected successful read+send to record lastChange=7, got (%v, %d)", hasLastChange, lastChange)
	}
	select {
	case frame := <-clipMsgs:
		kind, payload, err := session.DecodeFrame(frame)
		if err != nil || clipboard.Kind(kind) != clipboard.KindText || string(payload) != "admin powershell logs" {
			t.Fatalf("unexpected clipboard frame: kind=%d payload=%q err=%v", kind, string(payload), err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for clipboard retry after transient ErrBusy")
	}
}

func TestHostClipboardWriteSendsAppliedAck(t *testing.T) {
	se := webrtc.SettingEngine{}
	api := webrtc.NewAPI(webrtc.WithSettingEngine(se))
	pc1, err := api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection pc1: %v", err)
	}
	pc2, err := api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		_ = pc1.Close()
		t.Fatalf("NewPeerConnection pc2: %v", err)
	}
	t.Cleanup(func() {
		_ = pc1.Close()
		_ = pc2.Close()
	})

	ctrlCh := make(chan protocol.ControlMessage, 4)
	pc2.OnDataChannel(func(dc *webrtc.DataChannel) {
		if dc.Label() != protocol.DataChannelControl {
			return
		}
		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			var cm protocol.ControlMessage
			if err := json.Unmarshal(msg.Data, &cm); err == nil {
				ctrlCh <- cm
			}
		})
	})

	ctrlDC, err := pc1.CreateDataChannel(protocol.DataChannelControl, nil)
	if err != nil {
		t.Fatalf("CreateDataChannel: %v", err)
	}
	opened := make(chan struct{})
	var openOnce sync.Once
	ctrlDC.OnOpen(func() { openOnce.Do(func() { close(opened) }) })

	var iceMu sync.Mutex
	pc1.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c != nil {
			iceMu.Lock()
			_ = pc2.AddICECandidate(c.ToJSON())
			iceMu.Unlock()
		}
	})
	pc2.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c != nil {
			iceMu.Lock()
			_ = pc1.AddICECandidate(c.ToJSON())
			iceMu.Unlock()
		}
	})

	offer, err := pc1.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := pc1.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	if err := pc2.SetRemoteDescription(offer); err != nil {
		t.Fatal(err)
	}
	answer, err := pc2.CreateAnswer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := pc2.SetLocalDescription(answer); err != nil {
		t.Fatal(err)
	}
	if err := pc1.SetRemoteDescription(answer); err != nil {
		t.Fatal(err)
	}

	select {
	case <-opened:
	case <-time.After(5 * time.Second):
		t.Fatal("control channel did not open")
	}

	s := &liveSession{
		permissions: protocol.AllPermissions(),
		channels:    session.Channels{Control: ctrlDC},
	}
	s.clipboardEnabled.Store(true)

	backend := &fakeClipboardBackend{}
	payload := []byte("fresh clipboard payload")
	s.handleClipboardWithBackend(session.EncodeFrame(byte(clipboard.KindText), payload), backend)

	wantHash := clipboardHash(clipboard.KindText, payload)
	wantHex := hex.EncodeToString(wantHash[:])
	select {
	case got := <-ctrlCh:
		if got.Type != protocol.ControlClipboardApplied || got.ClipboardHash != wantHex || got.Enabled == nil || !*got.Enabled {
			t.Fatalf("got control ack = %+v, want clipboard.applied hash=%s enabled=true", got, wantHex)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for ControlClipboardApplied after host clipboard write")
	}
}
