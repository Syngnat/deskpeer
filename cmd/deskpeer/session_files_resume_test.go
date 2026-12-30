package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestControllerResumeQuerySecurityBoundaryAndMultiTaskResumeAll(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a, _ := makeTestAppWithUpdateQueue(t, appearanceLight)
	approvedDir := t.TempDir()
	evilDir := t.TempDir()

	// Seed a real resumable partial inside evilDir so if handleFSResumeQuery ever
	// trusted req.DestDir, it would leak evilDir's offset!
	payload := bytes.Repeat([]byte("BOUNDARY-CHECK-0123456789\n"), 6000)
	srcFile := filepath.Join(t.TempDir(), "secret.bin")
	if err := os.WriteFile(srcFile, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	fp, size, err := filetransfer.FastFingerprintFile(srcFile)
	if err != nil {
		t.Fatal(err)
	}

	evilProbe, err := filetransfer.ProbeResume(evilDir, "secret.bin", "secret.bin", size, fp)
	if err != nil {
		t.Fatal(err)
	}
	rxEvil, err := filetransfer.NewReceiver(evilDir)
	if err != nil {
		t.Fatal(err)
	}
	mEvil, _ := filetransfer.EncodeManifest(filetransfer.Manifest{
		ID:          "11111111111111111111111111111111",
		Name:        "secret.bin",
		Size:        size,
		RelPath:     "secret.bin",
		ResumeKey:   evilProbe.ResumeKey,
		Fingerprint: fp,
	})
	if _, err := rxEvil.Handle(mEvil); err != nil {
		t.Fatal(err)
	}
	cEvil, _ := filetransfer.EncodeChunk("11111111111111111111111111111111", 0, payload[:filetransfer.ChunkSize])
	if _, err := rxEvil.Handle(cEvil); err != nil {
		t.Fatal(err)
	}
	_ = rxEvil.Close()

	// Set up in-memory WebRTC FS channel pair to capture controller's outbound FS messages.
	pcCtrl, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pcCtrl.Close()
	pcPeer, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pcPeer.Close()

	sentFS := make(chan filetransfer.FSMessage, 32)
	pcPeer.OnDataChannel(func(dc *webrtc.DataChannel) {
		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			if m, derr := filetransfer.DecodeFSMessage(msg.Data); derr == nil {
				sentFS <- m
			}
		})
	})
	dcFS, err := pcCtrl.CreateDataChannel(protocol.DataChannelFS, nil)
	if err != nil {
		t.Fatal(err)
	}
	dcFiles, err := pcCtrl.CreateDataChannel(protocol.DataChannelFiles, nil)
	if err != nil {
		t.Fatal(err)
	}
	dcOpen := make(chan struct{})
	dcFS.OnOpen(func() { close(dcOpen) })
	dcFilesOpen := make(chan struct{})
	dcFiles.OnOpen(func() { close(dcFilesOpen) })

	offer, _ := pcCtrl.CreateOffer(nil)
	_ = pcCtrl.SetLocalDescription(offer)
	<-webrtc.GatheringCompletePromise(pcCtrl)
	_ = pcPeer.SetRemoteDescription(*pcCtrl.LocalDescription())
	answer, _ := pcPeer.CreateAnswer(nil)
	_ = pcPeer.SetLocalDescription(answer)
	<-webrtc.GatheringCompletePromise(pcPeer)
	_ = pcCtrl.SetRemoteDescription(*pcPeer.LocalDescription())
	<-dcOpen
	<-dcFilesOpen

	cs := &controllerSession{
		app:                    a,
		targetName:             "RemotePC",
		permissions:            protocol.FilesOnlyPermissions(),
		term:                   newSessionTerminalStateForKind(protocol.SessionKindFiles, ""),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
		done:                   make(chan struct{}),
		filesReady:             true,
	}
	cs.channels.FS = dcFS
	cs.channels.Files = dcFiles
	cs.filesReadyAtomic.Store(true)
	fm := cs.ensureFileManager()
	fm.fsReady.Store(true)

	// 1. Unauthorized transfer_id must be rejected even if DestDir points to a valid directory.
	cs.handleFSResumeQuery(filetransfer.FSMessage{
		Type:        filetransfer.FSMsgResumeQuery,
		RequestID:   "rq-unauth",
		TransferID:  "dl-unauth",
		Name:        "secret.bin",
		RelPath:     "secret.bin",
		DestDir:     evilDir,
		FileSize:    size,
		Fingerprint: fp,
	})
	select {
	case ack := <-sentFS:
		if ack.Type != filetransfer.FSMsgResumeAck || ack.RequestID != "rq-unauth" || ack.OK {
			t.Fatalf("expected unauthorized resume_ack ok=false, got %+v", ack)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for unauthorized resume_ack")
	}

	// 2. Authorized transfer_id MUST ignore remote DestDir=evilDir and probe approvedDir (offset 0).
	fm.mu.Lock()
	fm.approvedDownloadDirs["dl-ok"] = approvedDir
	fm.mu.Unlock()
	cs.handleFSResumeQuery(filetransfer.FSMessage{
		Type:        filetransfer.FSMsgResumeQuery,
		RequestID:   "rq-ok",
		TransferID:  "dl-ok",
		Name:        "secret.bin",
		RelPath:     "secret.bin",
		DestDir:     evilDir,
		FileSize:    size,
		Fingerprint: fp,
	})
	select {
	case ack := <-sentFS:
		if !ack.OK || ack.ResumeOffset != 0 || ack.ResumeKey == evilProbe.ResumeKey {
			t.Fatalf("controller leaked evilDir instead of probing approvedDir: %+v", ack)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for authorized resume_ack")
	}

	// 3. Disconnect preserves resumable partial and marks multiple upload/download tasks resumable;
	// explicit cancel deletes partial and marks non-resumable.
	rxCtrl, err := filetransfer.NewReceiver(approvedDir)
	if err != nil {
		t.Fatal(err)
	}
	rxCtrl.SetDestResolver(cs.resolveControllerDownloadDir)
	cs.fileMu.Lock()
	cs.fileRx = rxCtrl
	cs.fileMu.Unlock()

	okProbe, _ := filetransfer.ProbeResume(approvedDir, "secret.bin", "secret.bin", size, fp)
	mOk, _ := filetransfer.EncodeManifest(filetransfer.Manifest{
		ID:          "22222222222222222222222222222222",
		Name:        "secret.bin",
		Size:        size,
		RelPath:     "secret.bin",
		TransferID:  "dl-ok",
		ResumeKey:   okProbe.ResumeKey,
		Fingerprint: fp,
	})
	if _, err := rxCtrl.Handle(mOk); err != nil {
		t.Fatal(err)
	}
	cOk, _ := filetransfer.EncodeChunk("22222222222222222222222222222222", 0, payload[:filetransfer.ChunkSize])
	if _, err := rxCtrl.Handle(cOk); err != nil {
		t.Fatal(err)
	}

	dlTask := &fileTransferTask{
		id:          "dl-ok",
		direction:   "download",
		name:        "secret.bin",
		targetDir:   approvedDir,
		localPath:   approvedDir,
		status:      "active",
		totalBytes:  size,
		cancelCh:    make(chan struct{}),
		remotePaths: []string{"/remote/secret.bin"},
		destDir:     approvedDir,
	}
	upTask := &fileTransferTask{
		id:         "up-ok",
		direction:  "upload",
		name:       "secret.bin",
		targetDir:  "/remote",
		status:     "queued",
		totalBytes: size,
		cancelCh:   make(chan struct{}),
		items:      []filetransfer.TransferItem{{LocalPath: srcFile, RelPath: "secret.bin", Size: size}},
		destDir:    "/remote",
	}
	fm.mu.Lock()
	fm.tasks = []*fileTransferTask{dlTask, upTask}
	fm.tasksByID[dlTask.id] = dlTask
	fm.tasksByID[upTask.id] = upTask
	fm.mu.Unlock()

	cs.handleFilesChannelClosed()

	// Partial file in approvedDir MUST survive disconnect!
	afterDisconnectProbe, err := filetransfer.ProbeResume(approvedDir, "secret.bin", "secret.bin", size, fp)
	if err != nil || afterDisconnectProbe.ResumeOffset != filetransfer.ChunkSize {
		t.Fatalf("expected partial preserved at %d after disconnect, got %+v err=%v", filetransfer.ChunkSize, afterDisconnectProbe, err)
	}
	fm.mu.Lock()
	if !dlTask.resumable || !upTask.resumable || dlTask.status != "failed" || upTask.status != "failed" {
		fm.mu.Unlock()
		t.Fatalf("expected both tasks failed+resumable after disconnect: dl=%+v up=%+v", dlTask, upTask)
	}
	fm.mu.Unlock()

	// While disconnected, resumeAllFileTasks() must safely no-op.
	if whileClosed := cs.resumeAllFileTasks(); whileClosed != 0 {
		t.Fatalf("resumeAllFileTasks() while disconnected = %d, want 0", whileClosed)
	}

	// 4. Reconnect + one-click resumeAllFileTasks() resumes both download & upload tasks!
	cs.mu.Lock()
	cs.filesReady = true
	cs.mu.Unlock()
	cs.filesReadyAtomic.Store(true)
	resumed := cs.resumeAllFileTasks()
	if resumed != 2 {
		t.Fatalf("resumeAllFileTasks() = %d, want 2", resumed)
	}
	// Download task re-issued FSMsgDownload and restored approvedDownloadDirs.
	select {
	case msg := <-sentFS:
		if msg.Type != filetransfer.FSMsgDownload || msg.TransferID != "dl-ok" || len(msg.Paths) != 1 || msg.Paths[0] != "/remote/secret.bin" {
			t.Fatalf("unexpected resumed download FS message: %+v", msg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for resumed download FS request")
	}
	fm.mu.Lock()
	if fm.approvedDownloadDirs["dl-ok"] != approvedDir {
		fm.mu.Unlock()
		t.Fatalf("approvedDownloadDirs not restored on download resume")
	}
	fm.mu.Unlock()

	// Calling resumeAllFileTasks() again while active/queued is idempotent (0 resumed).
	if again := cs.resumeAllFileTasks(); again != 0 {
		t.Fatalf("second resumeAllFileTasks() = %d, want 0", again)
	}

	// Explicit cancelFileTask marks non-resumable.
	cs.cancelFileTask("dl-ok")
	fm.mu.Lock()
	if dlTask.status != "canceled" || dlTask.resumable {
		fm.mu.Unlock()
		t.Fatalf("explicit cancel must clear resumable: status=%q resumable=%v", dlTask.status, dlTask.resumable)
	}
	fm.mu.Unlock()
	close(cs.done)
}

func TestDualPaneFileManagerResumeButtons12TAndN4(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	for _, preset := range []string{PresetIDN4, "12t", PresetIDMinimal} {
		t.Run(preset, func(t *testing.T) {
			a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
			a.accountPrefs.ThemePreset = preset

			localDir := t.TempDir()
			srcFile := filepath.Join(localDir, "movie.mkv")
			if err := os.WriteFile(srcFile, []byte("sample-data"), 0o600); err != nil {
				t.Fatal(err)
			}

			pcCtrl, err := webrtc.NewPeerConnection(webrtc.Configuration{})
			if err != nil {
				t.Fatal(err)
			}
			defer pcCtrl.Close()
			pcPeer, err := webrtc.NewPeerConnection(webrtc.Configuration{})
			if err != nil {
				t.Fatal(err)
			}
			defer pcPeer.Close()
			pcPeer.OnDataChannel(func(dc *webrtc.DataChannel) {
				dc.OnMessage(func(webrtc.DataChannelMessage) {})
			})

			dcFS, _ := pcCtrl.CreateDataChannel(protocol.DataChannelFS, nil)
			dcFiles, _ := pcCtrl.CreateDataChannel(protocol.DataChannelFiles, nil)
			fsOpen := make(chan struct{})
			filesOpen := make(chan struct{})
			dcFS.OnOpen(func() { close(fsOpen) })
			dcFiles.OnOpen(func() { close(filesOpen) })

			offer, _ := pcCtrl.CreateOffer(nil)
			_ = pcCtrl.SetLocalDescription(offer)
			<-webrtc.GatheringCompletePromise(pcCtrl)
			_ = pcPeer.SetRemoteDescription(*pcCtrl.LocalDescription())
			answer, _ := pcPeer.CreateAnswer(nil)
			_ = pcPeer.SetLocalDescription(answer)
			<-webrtc.GatheringCompletePromise(pcPeer)
			_ = pcCtrl.SetRemoteDescription(*pcPeer.LocalDescription())
			<-fsOpen
			<-filesOpen

			cs := &controllerSession{
				app:                    a,
				targetName:             "Workstation",
				permissions:            protocol.FilesOnlyPermissions(),
				term:                   newSessionTerminalStateForKind(protocol.SessionKindFiles, ""),
				heldKeys:               make(map[heldKey]bool),
				suppressedShortcutKeys: make(map[uint32]bool),
				done:                   make(chan struct{}),
				filesReady:             true,
			}
			defer close(cs.done)
			cs.mediaConnected.Store(true)
			cs.filesReadyAtomic.Store(true)
			cs.channels.FS = dcFS
			cs.channels.Files = dcFiles
			cs.enableFilesMode()

			fm := cs.ensureFileManager()
			fm.fsSupported.Store(true)
			fm.fsReady.Store(true)
			fm.ready.Store(true)
			fm.mu.Lock()
			fm.queueExpanded = true
			t1 := &fileTransferTask{
				id:          "dl-ui-1",
				direction:   "download",
				name:        "iso-a.bin",
				targetDir:   localDir,
				localPath:   localDir,
				status:      "failed",
				detail:      tr("File transfer channel disconnected"),
				totalBytes:  1024,
				sentBytes:   512,
				tone:        badgeDanger,
				resumable:   true,
				cancelCh:    make(chan struct{}),
				remotePaths: []string{"/remote/iso-a.bin"},
				destDir:     localDir,
			}
			t2 := &fileTransferTask{
				id:          "dl-ui-2",
				direction:   "download",
				name:        "iso-b.bin",
				targetDir:   localDir,
				localPath:   localDir,
				status:      "failed",
				detail:      tr("File transfer channel disconnected"),
				totalBytes:  2048,
				sentBytes:   1024,
				tone:        badgeDanger,
				resumable:   true,
				cancelCh:    make(chan struct{}),
				remotePaths: []string{"/remote/iso-b.bin"},
				destDir:     localDir,
			}
			fm.tasks = []*fileTransferTask{t1, t2}
			fm.tasksByID[t1.id] = t1
			fm.tasksByID[t2.id] = t2
			fm.mu.Unlock()
			a.session = cs

			tt := ui.NewTester(func(c *ui.Context) {
				drain()
				a.sessionView(c)
			}, 1280, 780)
			if !tt.HasText("Resume all") {
				t.Fatalf("preset %s missing queue header 'Resume all'; texts=%v", preset, tt.Texts())
			}
			if !tt.HasText("Resume") {
				t.Fatalf("preset %s missing per-task 'Resume'; texts=%v", preset, tt.Texts())
			}

			// Click single-row Resume first -> only 1 of 2 tasks resumes.
			if err := tt.Click("Resume"); err != nil {
				t.Fatalf("preset %s click single Resume: %v", preset, err)
			}
			tt.Frame()
			snap := cs.fileManagerSnapshot()
			if snap.ResumableCount != 1 {
				t.Fatalf("preset %s after single Resume: ResumableCount=%d, want 1; tasks=%+v", preset, snap.ResumableCount, snap.Tasks)
			}
			if !tt.HasText("Resume all") {
				t.Fatalf("preset %s should still show 'Resume all' while 1 resumable task remains", preset)
			}

			// Click queue-header Resume all -> remaining task resumes and 'Resume all' disappears.
			if err := tt.Click("Resume all"); err != nil {
				t.Fatalf("preset %s click Resume all: %v", preset, err)
			}
			tt.Frame()
			snap = cs.fileManagerSnapshot()
			if snap.ResumableCount != 0 || snap.ActiveTaskCount != 2 {
				t.Fatalf("preset %s after Resume all: ResumableCount=%d ActiveTaskCount=%d, want 0/2", preset, snap.ResumableCount, snap.ActiveTaskCount)
			}
			if tt.HasText("Resume all") {
				t.Fatalf("preset %s should hide 'Resume all' when no resumable failed tasks remain", preset)
			}
		})
	}
}

func TestQueuedUploadDisconnectDoesNotStickActiveAndPreservesResumable(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	srcDir := t.TempDir()
	srcFile := filepath.Join(srcDir, "queued.bin")
	if err := os.WriteFile(srcFile, []byte("queued-upload-data"), 0o600); err != nil {
		t.Fatal(err)
	}
	cs := &controllerSession{
		id:   "sess-queued-disc",
		done: make(chan struct{}),
	}
	defer close(cs.done)
	fm := cs.ensureFileManager()

	task := &fileTransferTask{
		id:         "up-queued-1",
		direction:  "upload",
		name:       "queued.bin",
		status:     "queued",
		runGen:     1,
		cancelCh:   make(chan struct{}),
		items:      []filetransfer.TransferItem{{LocalPath: srcFile, RelPath: "queued.bin", Size: 18}},
		destDir:    "/remote/downloads",
		totalBytes: 18,
		fileCount:  1,
	}
	fm.mu.Lock()
	fm.tasks = []*fileTransferTask{task}
	fm.tasksByID[task.id] = task
	fm.mu.Unlock()

	// Disconnect while still queued -> task becomes failed + resumable and bumps runGen.
	cs.handleFilesChannelClosed()

	// Stale queue entry with old generation popped by upload worker must be ignored,
	// never transitioning the failed task back to stuck "active".
	cs.executeUploadTask(uploadQueueItem{taskID: task.id, gen: 1})

	fm.mu.Lock()
	status := task.status
	resumable := task.resumable
	fm.mu.Unlock()
	if status != "failed" || !resumable {
		t.Fatalf("after stale queue pop: status=%q resumable=%v, want failed/true", status, resumable)
	}
}

func TestUploadResumeProbeTransientFailureNeverDowngradesToTruncate(t *testing.T) {
	srcDir := t.TempDir()
	srcFile := filepath.Join(srcDir, "probe.bin")
	if err := os.WriteFile(srcFile, bytes.Repeat([]byte("P"), 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	pcCtrl, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pcCtrl.Close()
	pcAgent, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pcAgent.Close()

	cs := &controllerSession{
		id:          "sess-probe-transient",
		done:        make(chan struct{}),
		permissions: protocol.FilesOnlyPermissions(),
	}
	defer close(cs.done)
	cs.filesReadyAtomic.Store(true)
	fm := cs.ensureFileManager()
	fm.mu.Lock()
	fm.remoteCaps = filetransfer.DefaultFSCapabilities()
	fm.mu.Unlock()

	fsOpen := make(chan struct{})
	ctrlFS, err := pcCtrl.CreateDataChannel(protocol.DataChannelFS, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctrlFS.OnOpen(func() {
		cs.channels.FS = ctrlFS
		fm.fsReady.Store(true)
		close(fsOpen)
	})
	ctrlFS.OnMessage(func(m webrtc.DataChannelMessage) {
		if msg, derr := filetransfer.DecodeFSMessage(m.Data); derr == nil && msg.Type == filetransfer.FSMsgResumeAck {
			cs.handleFSResumeAck(msg)
		}
	})
	pcAgent.OnDataChannel(func(dc *webrtc.DataChannel) {
		dc.OnMessage(func(m webrtc.DataChannelMessage) {
			if msg, derr := filetransfer.DecodeFSMessage(m.Data); derr == nil && msg.Type == filetransfer.FSMsgResumeQuery {
				raw, _ := filetransfer.EncodeFSMessage(filetransfer.FSMessage{
					Type:       filetransfer.FSMsgResumeAck,
					RequestID:  msg.RequestID,
					TransferID: msg.TransferID,
					OK:         false,
					Error:      "too many concurrent file requests",
					ErrorCode:  "too_many_requests",
				})
				_ = dc.Send(raw)
			}
		})
	})

	offer, err := pcCtrl.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = pcCtrl.SetLocalDescription(offer)
	<-webrtc.GatheringCompletePromise(pcCtrl)
	_ = pcAgent.SetRemoteDescription(*pcCtrl.LocalDescription())
	answer, err := pcAgent.CreateAnswer(nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = pcAgent.SetLocalDescription(answer)
	<-webrtc.GatheringCompletePromise(pcAgent)
	_ = pcCtrl.SetRemoteDescription(*pcAgent.LocalDescription())
	select {
	case <-fsOpen:
	case <-time.After(5 * time.Second):
		t.Fatal("fs channel open timeout")
	}

	task := &fileTransferTask{id: "up-probe-1", direction: "upload", cancelCh: make(chan struct{})}
	item := filetransfer.TransferItem{LocalPath: srcFile, RelPath: "probe.bin", Size: 4096}
	_, err = cs.prepareUploadSendOptions(cs.done, task, item, "/remote")
	if err == nil {
		t.Fatal("expected prepareUploadSendOptions to return error on transient too_many_requests ack instead of silently downgrading to Offset=0")
	}
	if !isRecoverableTransferError(err) {
		t.Fatalf("expected transient probe error to be recoverable, got %v", err)
	}
}

func TestDownloadCancelDisconnectReasonMarksResumableEvenWhileFilesReady(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	cs := &controllerSession{
		id:   "sess-dl-cancel-reason",
		done: make(chan struct{}),
	}
	defer close(cs.done)
	// Simulate fs closing/disconnect cancel arriving while filesReadyAtomic is still true.
	cs.filesReadyAtomic.Store(true)
	fm := cs.ensureFileManager()
	task := &fileTransferTask{
		id:          "dl-reason-1",
		direction:   "download",
		name:        "video.mp4",
		status:      "active",
		remotePaths: []string{"/remote/video.mp4"},
		destDir:     t.TempDir(),
		cancelCh:    make(chan struct{}),
	}
	fm.mu.Lock()
	fm.tasks = []*fileTransferTask{task}
	fm.tasksByID[task.id] = task
	fm.mu.Unlock()

	cs.updateDownloadTaskFromEvent(filetransfer.Event{
		Type:         "cancel",
		CancelReason: filetransfer.CancelReasonDisconnect,
		Manifest:     filetransfer.Manifest{TransferID: task.id, Name: "video.mp4"},
	})

	fm.mu.Lock()
	status := task.status
	resumable := task.resumable
	fm.mu.Unlock()
	if status != "failed" || !resumable {
		t.Fatalf("disconnect cancel while filesReady=true: status=%q resumable=%v, want failed/true", status, resumable)
	}
	if isRecoverableTransferError(os.ErrNotExist) || isRecoverableTransferError(filetransfer.ErrFileRejectedOrCanceled) {
		t.Fatal("permanent transfer errors must not be marked recoverable")
	}
	if !isRecoverableTransferError(filetransfer.ErrInsufficientDiskSpace) || !isRecoverableTransferError(filetransfer.ErrResumeConflict) {
		t.Fatal("transient disk/conflict errors must remain recoverable")
	}
}

func TestRound2ControllerResumeHardening(t *testing.T) {
	setupSettingsTestLocale(t, "en")

	// 1. Dynamic file size limit localization in both English and Chinese.
	if got := localizeFileTransferError(errors.New("file exceeds 64.0 GB limit")); got != "File exceeds the 64.0 GB transfer limit." {
		t.Fatalf("en localize = %q", got)
	}
	setupSettingsTestLocale(t, "zh")
	if got := localizeFileTransferError(errors.New("file exceeds 64.0 GB limit")); !strings.Contains(got, "64.0 GB") || !strings.Contains(got, "传输限制") {
		t.Fatalf("zh localize = %q", got)
	}
	setupSettingsTestLocale(t, "en")

	// 2. Recoverable download_ack preserves partial on receiver and marks task resumable.
	dlDir := t.TempDir()
	payload := bytes.Repeat([]byte("HARDEN-"), 20000)
	srcPath := filepath.Join(t.TempDir(), "part.bin")
	if err := os.WriteFile(srcPath, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	fp, size, err := filetransfer.FastFingerprintFile(srcPath)
	if err != nil {
		t.Fatal(err)
	}
	cs := &controllerSession{
		id:          "sess-round2",
		done:        make(chan struct{}),
		permissions: protocol.FilesOnlyPermissions(),
		filesReady:  true,
	}
	defer close(cs.done)
	cs.filesReadyAtomic.Store(true)
	fm := cs.ensureFileManager()

	rx, err := filetransfer.NewReceiver(dlDir)
	if err != nil {
		t.Fatal(err)
	}
	defer rx.Close()
	rx.SetDestResolver(cs.resolveControllerDownloadDir)
	cs.fileMu.Lock()
	cs.fileRx = rx
	cs.fileMu.Unlock()

	fm.mu.Lock()
	fm.approvedDownloadDirs["dl-rec"] = dlDir
	dlTask := &fileTransferTask{
		id:          "dl-rec",
		direction:   "download",
		name:        "part.bin",
		status:      "active",
		remotePaths: []string{"/remote/part.bin"},
		destDir:     dlDir,
		cancelCh:    make(chan struct{}),
	}
	fm.tasks = []*fileTransferTask{dlTask}
	fm.tasksByID[dlTask.id] = dlTask
	fm.mu.Unlock()

	probe0, _ := filetransfer.ProbeResume(dlDir, "part.bin", "part.bin", size, fp)
	mf, _ := filetransfer.EncodeManifest(filetransfer.Manifest{
		ID:          "33333333333333333333333333333333",
		Name:        "part.bin",
		Size:        size,
		RelPath:     "part.bin",
		TransferID:  "dl-rec",
		ResumeKey:   probe0.ResumeKey,
		Fingerprint: fp,
	})
	if _, err := rx.Handle(mf); err != nil {
		t.Fatal(err)
	}
	cf, _ := filetransfer.EncodeChunk("33333333333333333333333333333333", 0, payload[:filetransfer.ChunkSize])
	if _, err := rx.Handle(cf); err != nil {
		t.Fatal(err)
	}

	cs.handleFSDownloadAck(filetransfer.FSMessage{
		Type:       filetransfer.FSMsgDownloadAck,
		TransferID: "dl-rec",
		OK:         false,
		Error:      "file resume is already active",
		ErrorCode:  "resume_conflict",
	})
	fm.mu.Lock()
	if dlTask.status != "failed" || !dlTask.resumable {
		fm.mu.Unlock()
		t.Fatalf("recoverable download_ack must keep resumable=true: status=%q resumable=%v", dlTask.status, dlTask.resumable)
	}
	fm.mu.Unlock()
	if _, active := rx.ActiveResumeKeys()[probe0.ResumeKey]; !active {
		t.Fatal("recoverable download_ack must NOT call cancelReceivingTransfer and wipe active partial")
	}

	// 3. CanResumeAll must be false when filesReady=true, fsReady=false, and only downloads are resumable.
	fm.fsReady.Store(false)
	snap := cs.fileManagerSnapshot()
	if snap.CanResumeAll {
		t.Fatalf("CanResumeAll = true while fsReady=false and only download task is resumable")
	}

	// 4. Stale upload worker generation must NOT clobber a resumed task with a newer runGen.
	upTask := &fileTransferTask{
		id:        "up-gen",
		direction: "upload",
		name:      "a.bin",
		status:    "active",
		runGen:    2,
		items:     []filetransfer.TransferItem{{LocalPath: srcPath, RelPath: "a.bin", Size: size}},
		cancelCh:  make(chan struct{}),
	}
	fm.mu.Lock()
	fm.tasks = append(fm.tasks, upTask)
	fm.tasksByID[upTask.id] = upTask
	fm.mu.Unlock()
	if cs.failUploadTaskForGen("up-gen", 1, "stale failure", false) {
		t.Fatal("stale generation 1 must not modify task at runGen 2")
	}
	fm.mu.Lock()
	if upTask.status != "active" {
		fm.mu.Unlock()
		t.Fatalf("upTask status clobbered to %q by stale generation", upTask.status)
	}
	fm.mu.Unlock()

	// 5. Multi-file download resume preserves completedRelPaths, filesDone, baseSent and sends SkipRelPaths.
	multiTask := &fileTransferTask{
		id:          "dl-multi",
		direction:   "download",
		name:        "folder",
		targetDir:   dlDir,
		status:      "active",
		fileCount:   2,
		totalBytes:  300,
		ackReceived: true,
		remotePaths: []string{"/remote/folder"},
		destDir:     dlDir,
		cancelCh:    make(chan struct{}),
	}
	fm.mu.Lock()
	fm.tasks = append(fm.tasks, multiTask)
	fm.tasksByID[multiTask.id] = multiTask
	fm.mu.Unlock()

	cs.updateDownloadTaskFromEvent(filetransfer.Event{
		Type:     "complete",
		Total:    100,
		Manifest: filetransfer.Manifest{ID: "44444444444444444444444444444444", TransferID: "dl-multi", Name: "first.bin", RelPath: "folder/first.bin"},
	})
	cs.failResumableFileTask("dl-multi", "File transfer channel disconnected")
	fm.fsReady.Store(true)
	_, dlMsg, ok := cs.prepareResumeFileTask("dl-multi", false)
	if !ok || dlMsg == nil || len(dlMsg.SkipRelPaths) != 1 || dlMsg.SkipRelPaths[0] != "folder/first.bin" {
		t.Fatalf("prepareResumeFileTask SkipRelPaths = %+v, ok=%v", dlMsg, ok)
	}
	// Agent replies with only the 1 remaining file (200 bytes) AFTER File 2 already completed on DataChannelFiles!
	cs.updateDownloadTaskFromEvent(filetransfer.Event{
		Type:     "complete",
		Total:    200,
		Manifest: filetransfer.Manifest{ID: "77777777777777777777777777777777", TransferID: "dl-multi", Name: "second.bin", RelPath: "folder/second.bin"},
	})
	cs.handleFSDownloadAck(filetransfer.FSMessage{
		Type:       filetransfer.FSMsgDownloadAck,
		TransferID: "dl-multi",
		OK:         true,
		FileCount:  1,
		TotalBytes: 200,
	})
	fm.mu.Lock()
	if multiTask.status != "done" || multiTask.fileCount != 2 || multiTask.totalBytes != 300 || multiTask.filesDone != 2 || multiTask.baseSent != 300 {
		fm.mu.Unlock()
		t.Fatalf("out-of-order resumed multi-file ack wrong: status=%q count=%d total=%d done=%d base=%d", multiTask.status, multiTask.fileCount, multiTask.totalBytes, multiTask.filesDone, multiTask.baseSent)
	}
	fm.mu.Unlock()

	// 6. Late recoverable download_ack must not clobber an already-failed task's detail.
	cs.handleFSDownloadAck(filetransfer.FSMessage{
		Type:       filetransfer.FSMsgDownloadAck,
		TransferID: "dl-rec",
		OK:         false,
		Error:      "download transfer is not authorized",
		ErrorCode:  "resume_probe_transient",
	})
	fm.mu.Lock()
	if dlTask.detail != "Another transfer for this file is already active." {
		fm.mu.Unlock()
		t.Fatalf("late recoverable download_ack clobbered detail to %q", dlTask.detail)
	}
	fm.mu.Unlock()
}

func TestDownloadReceiveDiskFullEmitsCancelTransferAndStaysResumable(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	dlDir := t.TempDir()

	pcCtrl, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pcCtrl.Close()
	pcPeer, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pcPeer.Close()

	sentFS := make(chan filetransfer.FSMessage, 16)
	pcPeer.OnDataChannel(func(dc *webrtc.DataChannel) {
		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			if m, derr := filetransfer.DecodeFSMessage(msg.Data); derr == nil {
				sentFS <- m
			}
		})
	})
	dcFS, err := pcCtrl.CreateDataChannel(protocol.DataChannelFS, nil)
	if err != nil {
		t.Fatal(err)
	}
	fsOpen := make(chan struct{})
	dcFS.OnOpen(func() { close(fsOpen) })

	offer, _ := pcCtrl.CreateOffer(nil)
	_ = pcCtrl.SetLocalDescription(offer)
	<-webrtc.GatheringCompletePromise(pcCtrl)
	_ = pcPeer.SetRemoteDescription(*pcCtrl.LocalDescription())
	answer, _ := pcPeer.CreateAnswer(nil)
	_ = pcPeer.SetLocalDescription(answer)
	<-webrtc.GatheringCompletePromise(pcPeer)
	_ = pcCtrl.SetRemoteDescription(*pcPeer.LocalDescription())
	select {
	case <-fsOpen:
	case <-time.After(5 * time.Second):
		t.Fatal("fs channel open timeout")
	}

	cs := &controllerSession{
		id:          "sess-disk-full-cancel",
		done:        make(chan struct{}),
		permissions: protocol.FilesOnlyPermissions(),
		filesReady:  true,
	}
	defer close(cs.done)
	cs.channels.FS = dcFS
	cs.filesReadyAtomic.Store(true)
	fm := cs.ensureFileManager()
	fm.fsReady.Store(true)

	rx, err := filetransfer.NewReceiver(dlDir)
	if err != nil {
		t.Fatal(err)
	}
	defer rx.Close()
	rx.SetDestResolver(cs.resolveControllerDownloadDir)
	rx.SetFreeSpaceFunc(func(string) (int64, error) { return 1024, nil })
	cs.fileMu.Lock()
	cs.fileRx = rx
	cs.fileMu.Unlock()

	task := &fileTransferTask{
		id:          "dl-diskfull-1",
		direction:   "download",
		name:        "huge.iso",
		status:      "active",
		remotePaths: []string{"/remote/huge.iso"},
		destDir:     dlDir,
		cancelCh:    make(chan struct{}),
	}
	fm.mu.Lock()
	fm.approvedDownloadDirs[task.id] = dlDir
	fm.tasks = []*fileTransferTask{task}
	fm.tasksByID[task.id] = task
	fm.mu.Unlock()

	mf, err := filetransfer.EncodeManifest(filetransfer.Manifest{
		ID:          "55555555555555555555555555555555",
		Name:        "huge.iso",
		Size:        1 << 20,
		TransferID:  task.id,
		Fingerprint: filetransfer.ResumeFingerprintPrefix + strings.Repeat("a", 64),
	})
	if err != nil {
		t.Fatal(err)
	}
	cs.handleFile(mf)

	select {
	case msg := <-sentFS:
		if msg.Type != filetransfer.FSMsgCancelTransfer || msg.TransferID != task.id {
			t.Fatalf("expected FSMsgCancelTransfer for %q, got %+v", task.id, msg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for FSMsgCancelTransfer after ErrInsufficientDiskSpace")
	}

	fm.mu.Lock()
	status := task.status
	resumable := task.resumable
	detail := task.detail
	fm.mu.Unlock()
	if status != "failed" || !resumable || !strings.Contains(detail, "Insufficient disk space") {
		t.Fatalf("task state = status=%q resumable=%v detail=%q", status, resumable, detail)
	}

	// Subsequent pipelined file manifest for the same failed TransferID must not overwrite status/detail.
	mf2, _ := filetransfer.EncodeManifest(filetransfer.Manifest{
		ID:          "66666666666666666666666666666666",
		Name:        "second.iso",
		Size:        1 << 20,
		TransferID:  task.id,
		Fingerprint: filetransfer.ResumeFingerprintPrefix + strings.Repeat("b", 64),
	})
	cs.handleFile(mf2)
	fm.mu.Lock()
	detailAfter := task.detail
	fm.mu.Unlock()
	if detailAfter != detail {
		t.Fatalf("pipelined file error overwrote detail from %q to %q", detail, detailAfter)
	}
}
