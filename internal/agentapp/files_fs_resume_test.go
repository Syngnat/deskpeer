package agentapp

import (
	"bytes"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestAgentFSResumeEndToEndUploadAndDownload(t *testing.T) {
	remoteDir := t.TempDir()
	localSrcDir := t.TempDir()
	localDlDir := t.TempDir()
	t.Setenv("DESKPEER_DOWNLOAD_DIR", remoteDir)
	t.Setenv("DESKPEER_DEVICE_NAME", "ResumeHost")

	// Prepare payloads (~300 KiB each, spanning multiple 60 KiB chunks + >64 KiB tail window).
	uploadPayload := bytes.Repeat([]byte("UPLOAD-RESUME-0123456789abcdef\n"), 10000)
	uploadSrc := filepath.Join(localSrcDir, "big-upload.bin")
	if err := os.WriteFile(uploadSrc, uploadPayload, 0o600); err != nil {
		t.Fatal(err)
	}
	uploadFP, uploadSize, err := filetransfer.FastFingerprintFile(uploadSrc)
	if err != nil {
		t.Fatal(err)
	}

	downloadPayload := bytes.Repeat([]byte("DOWNLOAD-RESUME-fedcba9876543210\n"), 10000)
	downloadSrc := filepath.Join(remoteDir, "big-download.bin")
	if err := os.WriteFile(downloadSrc, downloadPayload, 0o600); err != nil {
		t.Fatal(err)
	}
	downloadFP, downloadSize, err := filetransfer.FastFingerprintFile(downloadSrc)
	if err != nil {
		t.Fatal(err)
	}

	connectPair := func() (*webrtc.PeerConnection, *webrtc.PeerConnection, *liveSession, *webrtc.DataChannel, *webrtc.DataChannel, chan filetransfer.FSMessage) {
		t.Helper()
		pcCtrl, err := webrtc.NewPeerConnection(webrtc.Configuration{})
		if err != nil {
			t.Fatal(err)
		}
		pcAgent, err := webrtc.NewPeerConnection(webrtc.Configuration{})
		if err != nil {
			t.Fatal(err)
		}
		ls := &liveSession{
			agent:       &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
			id:          "sess-fs-resume",
			filesOnly:   true,
			headless:    true,
			permissions: protocol.FilesOnlyPermissions(),
			done:        make(chan struct{}),
		}
		pcAgent.OnDataChannel(func(dc *webrtc.DataChannel) {
			ls.attachDataChannel(dc)
		})
		ctrlFiles, err := pcCtrl.CreateDataChannel(protocol.DataChannelFiles, nil)
		if err != nil {
			t.Fatal(err)
		}
		ctrlFS, err := pcCtrl.CreateDataChannel(protocol.DataChannelFS, nil)
		if err != nil {
			t.Fatal(err)
		}
		fsCh := make(chan filetransfer.FSMessage, 64)
		ctrlFS.OnMessage(func(msg webrtc.DataChannelMessage) {
			if decoded, derr := filetransfer.DecodeFSMessage(msg.Data); derr == nil {
				fsCh <- decoded
			}
		})

		offer, err := pcCtrl.CreateOffer(nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := pcCtrl.SetLocalDescription(offer); err != nil {
			t.Fatal(err)
		}
		<-webrtc.GatheringCompletePromise(pcCtrl)
		if err := pcAgent.SetRemoteDescription(*pcCtrl.LocalDescription()); err != nil {
			t.Fatal(err)
		}
		answer, err := pcAgent.CreateAnswer(nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := pcAgent.SetLocalDescription(answer); err != nil {
			t.Fatal(err)
		}
		<-webrtc.GatheringCompletePromise(pcAgent)
		if err := pcCtrl.SetRemoteDescription(*pcAgent.LocalDescription()); err != nil {
			t.Fatal(err)
		}
		return pcCtrl, pcAgent, ls, ctrlFiles, ctrlFS, fsCh
	}

	waitFS := func(fsCh chan filetransfer.FSMessage, wantType, wantReqID string) filetransfer.FSMessage {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			select {
			case msg := <-fsCh:
				if msg.Type == wantType && (wantReqID == "" || msg.RequestID == wantReqID) {
					return msg
				}
			case <-deadline:
				t.Fatalf("timed out waiting for FS message type=%q req=%q", wantType, wantReqID)
			}
		}
	}

	// Session 1: verify hello capabilities, upload first 180 KiB, then disconnect (close session).
	pcCtrl1, pcAgent1, ls1, ctrlFiles1, ctrlFS1, fsCh1 := connectPair()
	hello := waitFS(fsCh1, filetransfer.FSMsgHello, "")
	if !hello.OK || !filetransfer.HasCapability(hello.Capabilities, filetransfer.FSCapResumeV1) ||
		!filetransfer.HasCapability(hello.Capabilities, filetransfer.FSCapStreamingSHA256) ||
		!filetransfer.HasCapability(hello.Capabilities, filetransfer.FSCapLargeFiles) {
		t.Fatalf("hello missing expected capabilities: %+v", hello.Capabilities)
	}

	q1Raw, _ := filetransfer.EncodeFSMessage(filetransfer.FSMessage{
		Type:        filetransfer.FSMsgResumeQuery,
		RequestID:   "rq-up-1",
		TransferID:  "tx-up-1",
		Name:        "big-upload.bin",
		DestDir:     remoteDir,
		FileSize:    uploadSize,
		Fingerprint: uploadFP,
	})
	if err := ctrlFS1.Send(q1Raw); err != nil {
		t.Fatal(err)
	}
	ack1 := waitFS(fsCh1, filetransfer.FSMsgResumeAck, "rq-up-1")
	if !ack1.OK || ack1.ResumeOffset != 0 || !filetransfer.IsValidResumeKey(ack1.ResumeKey) {
		t.Fatalf("initial upload resume_ack unexpected: %+v", ack1)
	}

	// Send manifest + first 3 chunks (180 KiB), then simulate disconnect.
	const cutBytes = 3 * filetransfer.ChunkSize
	fileID := "0123456789abcdef0123456789abcdef"
	mf, _ := filetransfer.EncodeManifest(filetransfer.Manifest{
		ID:          fileID,
		Name:        "big-upload.bin",
		Size:        uploadSize,
		DestDir:     remoteDir,
		TransferID:  "tx-up-1",
		ResumeKey:   ack1.ResumeKey,
		Fingerprint: uploadFP,
	})
	if err := ctrlFiles1.Send(mf); err != nil {
		t.Fatal(err)
	}
	for off := int64(0); off < cutBytes; off += filetransfer.ChunkSize {
		end := off + filetransfer.ChunkSize
		if end > cutBytes {
			end = cutBytes
		}
		cf, _ := filetransfer.EncodeChunk(fileID, off, uploadPayload[off:end])
		if err := ctrlFiles1.Send(cf); err != nil {
			t.Fatal(err)
		}
	}
	// Wait until Agent has written the chunks, then tear down session 1.
	deadline := time.Now().Add(3 * time.Second)
	partPath := filepath.Join(remoteDir, ".deskpeer-resume-"+ack1.ResumeKey+".part")
	wroteCut := false
	for time.Now().Before(deadline) {
		if info, err := os.Stat(partPath); err == nil && info.Size() >= cutBytes {
			wroteCut = true
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !wroteCut {
		t.Fatalf("timed out waiting for %s to reach %d bytes", partPath, cutBytes)
	}
	ls1.close()
	_ = pcCtrl1.Close()
	_ = pcAgent1.Close()

	// Session 2: reconnect -> query upload resume offset -> resume upload AND verify download resume!
	pcCtrl2, pcAgent2, ls2, ctrlFiles2, ctrlFS2, fsCh2 := connectPair()
	defer func() {
		ls2.close()
		_ = pcCtrl2.Close()
		_ = pcAgent2.Close()
	}()
	_ = waitFS(fsCh2, filetransfer.FSMsgHello, "")

	// Advertise controller capabilities to Agent via hello.
	ctrlHello, _ := filetransfer.EncodeFSMessage(filetransfer.FSMessage{
		Type:         filetransfer.FSMsgHello,
		RequestID:    "ctrl-h2",
		Capabilities: filetransfer.DefaultFSCapabilities(),
	})
	if err := ctrlFS2.Send(ctrlHello); err != nil {
		t.Fatal(err)
	}
	_ = waitFS(fsCh2, filetransfer.FSMsgHello, "ctrl-h2")

	// Query upload resume checkpoint on Agent.
	q2Raw, _ := filetransfer.EncodeFSMessage(filetransfer.FSMessage{
		Type:        filetransfer.FSMsgResumeQuery,
		RequestID:   "rq-up-2",
		TransferID:  "tx-up-2",
		Name:        "big-upload.bin",
		DestDir:     remoteDir,
		FileSize:    uploadSize,
		Fingerprint: uploadFP,
	})
	if err := ctrlFS2.Send(q2Raw); err != nil {
		t.Fatal(err)
	}
	ack2 := waitFS(fsCh2, filetransfer.FSMsgResumeAck, "rq-up-2")
	if !ack2.OK || ack2.ResumeOffset != cutBytes || ack2.TailSHA256 == "" {
		t.Fatalf("post-disconnect upload resume_ack = %+v, want offset=%d", ack2, cutBytes)
	}

	// Resume upload from ack2.ResumeOffset.
	if _, err := filetransfer.SendFileWithOptions(
		make(chan struct{}),
		uploadSrc,
		ctrlFiles2.Send,
		ctrlFiles2.BufferedAmount,
		nil,
		filetransfer.SendOptions{
			DestDir:         remoteDir,
			TransferID:      "tx-up-2",
			StreamingSHA256: true,
			ResumeOffset:    ack2.ResumeOffset,
			ResumeKey:       ack2.ResumeKey,
			Fingerprint:     uploadFP,
		},
	); err != nil {
		t.Fatalf("resumed upload send failed: %v", err)
	}

	uploadedFinal := filepath.Join(remoteDir, "big-upload.bin")
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if got, err := os.ReadFile(uploadedFinal); err == nil && bytes.Equal(got, uploadPayload) {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	gotUpload, err := os.ReadFile(uploadedFinal)
	if err != nil || !bytes.Equal(gotUpload, uploadPayload) {
		t.Fatalf("uploaded final file mismatch: err=%v len=%d want=%d", err, len(gotUpload), len(uploadPayload))
	}

	// Now test download resume: seed a valid 120 KiB partial in localDlDir via rxSeed + Close().
	const dlCut = 2 * filetransfer.ChunkSize
	dlProbe0, err := filetransfer.ProbeResume(localDlDir, "big-download.bin", "big-download.bin", downloadSize, downloadFP)
	if err != nil {
		t.Fatal(err)
	}
	rxSeed, err := filetransfer.NewReceiver(localDlDir)
	if err != nil {
		t.Fatal(err)
	}
	seedID := "fedcba9876543210fedcba9876543210"
	seedM, _ := filetransfer.EncodeManifest(filetransfer.Manifest{
		ID:          seedID,
		Name:        "big-download.bin",
		Size:        downloadSize,
		RelPath:     "big-download.bin",
		TransferID:  "dl-res-1",
		ResumeKey:   dlProbe0.ResumeKey,
		Fingerprint: downloadFP,
	})
	if _, err := rxSeed.Handle(seedM); err != nil {
		t.Fatal(err)
	}
	for off := int64(0); off < dlCut; off += filetransfer.ChunkSize {
		cf, _ := filetransfer.EncodeChunk(seedID, off, downloadPayload[off:off+filetransfer.ChunkSize])
		if _, err := rxSeed.Handle(cf); err != nil {
			t.Fatal(err)
		}
	}
	if err := rxSeed.Close(); err != nil {
		t.Fatal(err)
	}

	rxCtrl, err := filetransfer.NewReceiver(localDlDir)
	if err != nil {
		t.Fatal(err)
	}
	defer rxCtrl.Close()
	rxCtrl.SetDestResolver(func(m filetransfer.Manifest) (string, error) {
		if m.TransferID == "dl-res-1" {
			return localDlDir, nil
		}
		return "", nil
	})
	var firstDlOffset int64 = -1
	dlCompleted := make(chan string, 1)
	ctrlFiles2.OnMessage(func(msg webrtc.DataChannelMessage) {
		kind, _, _, _, _, off, _, decErr := filetransfer.Decode(msg.Data)
		if decErr == nil && kind == "chunk" && firstDlOffset < 0 {
			firstDlOffset = off
		}
		ev, herr := rxCtrl.Handle(msg.Data)
		if herr == nil && ev.Type == "complete" {
			dlCompleted <- ev.Path
		}
	})

	// Request download -> Agent will send FSMsgResumeQuery to controller -> answer it with ProbeResume!
	dlReq, _ := filetransfer.EncodeFSMessage(filetransfer.FSMessage{
		Type:       filetransfer.FSMsgDownload,
		RequestID:  "dl-res-1",
		TransferID: "dl-res-1",
		Paths:      []string{downloadSrc},
	})
	if err := ctrlFS2.Send(dlReq); err != nil {
		t.Fatal(err)
	}

	dlAckSeen := false
	rqAnswered := false
	waitDeadline := time.After(5 * time.Second)
	for !(dlAckSeen && rqAnswered) {
		select {
		case msg := <-fsCh2:
			switch msg.Type {
			case filetransfer.FSMsgDownloadAck:
				if !msg.OK {
					t.Fatalf("download_ack failed: %+v", msg)
				}
				dlAckSeen = true
			case filetransfer.FSMsgResumeQuery:
				probe, perr := filetransfer.ProbeResume(localDlDir, msg.RelPath, msg.Name, msg.FileSize, msg.Fingerprint)
				if perr != nil {
					t.Fatalf("controller ProbeResume: %v", perr)
				}
				ackRaw, _ := filetransfer.EncodeFSMessage(filetransfer.FSMessage{
					Type:         filetransfer.FSMsgResumeAck,
					RequestID:    msg.RequestID,
					TransferID:   msg.TransferID,
					OK:           true,
					ResumeKey:    probe.ResumeKey,
					ResumeOffset: probe.ResumeOffset,
					TailSHA256:   probe.TailSHA256,
				})
				if err := ctrlFS2.Send(ackRaw); err != nil {
					t.Fatal(err)
				}
				rqAnswered = true
			}
		case <-waitDeadline:
			t.Fatalf("timed out waiting for download_ack (%v) and resume_query (%v)", dlAckSeen, rqAnswered)
		}
	}

	select {
	case finalPath := <-dlCompleted:
		if firstDlOffset != dlCut {
			t.Fatalf("first resumed download chunk offset = %d, want %d", firstDlOffset, dlCut)
		}
		gotDl, err := os.ReadFile(finalPath)
		if err != nil || !bytes.Equal(gotDl, downloadPayload) {
			t.Fatalf("downloaded final file mismatch: err=%v len=%d want=%d", err, len(gotDl), len(downloadPayload))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for resumed download completion")
	}
}

func TestFSDownloadReleasesFSReadSemBeforeStreamingSoResumeQueryIsNotStarved(t *testing.T) {
	remoteDir := t.TempDir()
	t.Setenv("DESKPEER_DOWNLOAD_DIR", remoteDir)
	t.Setenv("DESKPEER_DEVICE_NAME", "SemTestHost")

	dlFile := filepath.Join(remoteDir, "large.bin")
	if err := os.WriteFile(dlFile, bytes.Repeat([]byte("S"), 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	fp, size, err := filetransfer.FastFingerprintFile(dlFile)
	if err != nil {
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

	ls := &liveSession{
		agent:       &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		id:          "sess-fs-sem",
		filesOnly:   true,
		headless:    true,
		permissions: protocol.FilesOnlyPermissions(),
		done:        make(chan struct{}),
		fsReadSem:   make(chan struct{}, fsMaxConcurrentReadReqs),
	}
	defer close(ls.done)

	ackCh := make(chan filetransfer.FSMessage, 32)
	ordered := true
	ctrlFS, err := pcCtrl.CreateDataChannel(protocol.DataChannelFS, &webrtc.DataChannelInit{Ordered: &ordered})
	if err != nil {
		t.Fatal(err)
	}
	ctrlFiles, err := pcCtrl.CreateDataChannel(protocol.DataChannelFiles, &webrtc.DataChannelInit{Ordered: &ordered})
	if err != nil {
		t.Fatal(err)
	}
	ctrlFSReady := make(chan struct{})
	ctrlFilesReady := make(chan struct{})
	agentFSAttached := make(chan struct{})
	agentFilesAttached := make(chan struct{})
	ctrlFS.OnOpen(func() { close(ctrlFSReady) })
	ctrlFiles.OnOpen(func() { close(ctrlFilesReady) })
	ctrlFS.OnMessage(func(m webrtc.DataChannelMessage) {
		if msg, err := filetransfer.DecodeFSMessage(m.Data); err == nil {
			ackCh <- msg
		}
	})
	pcAgent.OnDataChannel(func(dc *webrtc.DataChannel) {
		ls.attachDataChannel(dc)
		switch dc.Label() {
		case protocol.DataChannelFS:
			close(agentFSAttached)
		case protocol.DataChannelFiles:
			close(agentFilesAttached)
		}
	})

	offer, err := pcCtrl.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	gCtrl := webrtc.GatheringCompletePromise(pcCtrl)
	if err := pcCtrl.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	<-gCtrl
	if err := pcAgent.SetRemoteDescription(*pcCtrl.LocalDescription()); err != nil {
		t.Fatal(err)
	}
	answer, err := pcAgent.CreateAnswer(nil)
	if err != nil {
		t.Fatal(err)
	}
	gAgent := webrtc.GatheringCompletePromise(pcAgent)
	if err := pcAgent.SetLocalDescription(answer); err != nil {
		t.Fatal(err)
	}
	<-gAgent
	if err := pcCtrl.SetRemoteDescription(*pcAgent.LocalDescription()); err != nil {
		t.Fatal(err)
	}

	for _, ready := range []chan struct{}{ctrlFSReady, ctrlFilesReady, agentFSAttached, agentFilesAttached} {
		select {
		case <-ready:
		case <-time.After(8 * time.Second):
			t.Fatal("fs/files channel attach timeout")
		}
	}
	filesReadyDeadline := time.Now().Add(5 * time.Second)
	for !ls.filesReady.Load() {
		if time.Now().After(filesReadyDeadline) {
			t.Fatal("agent filesReady timeout")
		}
		time.Sleep(5 * time.Millisecond)
	}

	// Block sendFilesMu so 4 concurrent download goroutines stay parked waiting to stream.
	ls.sendFilesMu.Lock()
	defer ls.sendFilesMu.Unlock()

	for i := 0; i < fsMaxConcurrentReadReqs; i++ {
		raw, _ := filetransfer.EncodeFSMessage(filetransfer.FSMessage{
			Type:       filetransfer.FSMsgDownload,
			RequestID:  protocol.NewID(),
			TransferID: protocol.NewID(),
			Paths:      []string{dlFile},
		})
		if err := ctrlFS.Send(raw); err != nil {
			t.Fatal(err)
		}
	}

	// Wait for all 4 download_acks (meaning all 4 downloads finished directory walk and are blocked on sendFilesMu).
	dlAcks := 0
	deadline := time.After(5 * time.Second)
	for dlAcks < fsMaxConcurrentReadReqs {
		select {
		case msg := <-ackCh:
			if msg.Type == filetransfer.FSMsgDownloadAck && msg.OK {
				dlAcks++
			}
		case <-deadline:
			t.Fatalf("only received %d/%d download_acks", dlAcks, fsMaxConcurrentReadReqs)
		}
	}

	// Now send FSMsgResumeQuery while all 4 downloads are blocked in streaming phase.
	// fsReadSem must NOT be starved (must succeed with OK=true, never too_many_requests).
	reqID := protocol.NewID()
	rqRaw, _ := filetransfer.EncodeFSMessage(filetransfer.FSMessage{
		Type:        filetransfer.FSMsgResumeQuery,
		RequestID:   reqID,
		TransferID:  "up-sem-1",
		Name:        "large.bin",
		DestDir:     remoteDir,
		FileSize:    size,
		Fingerprint: fp,
	})
	if err := ctrlFS.Send(rqRaw); err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case msg := <-ackCh:
			if msg.Type == filetransfer.FSMsgResumeAck && msg.RequestID == reqID {
				if !msg.OK {
					t.Fatalf("FSMsgResumeQuery starved while 4 downloads blocked: error_code=%q err=%q", msg.ErrorCode, msg.Error)
				}
				return
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for FSMsgResumeAck")
		}
	}
}

func TestFSDownloadSkipRelPathsBurstOver4AndDisabledResumeQueryAck(t *testing.T) {
	remoteDir := t.TempDir()
	localDlDir := t.TempDir()
	t.Setenv("DESKPEER_DOWNLOAD_DIR", remoteDir)
	t.Setenv("DESKPEER_DEVICE_NAME", "SkipBurstHost")

	folder := filepath.Join(remoteDir, "bundle")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	doneBytes := []byte("already-downloaded-file")
	pendingBytes := []byte("remaining-file-content")
	if err := os.WriteFile(filepath.Join(folder, "done.bin"), doneBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "pending.bin"), pendingBytes, 0o600); err != nil {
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

	ls := &liveSession{
		agent:       &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		id:          "sess-skip-burst",
		filesOnly:   true,
		headless:    true,
		permissions: protocol.FilesOnlyPermissions(),
		done:        make(chan struct{}),
		fsReadSem:   make(chan struct{}, fsMaxConcurrentReadReqs),
	}
	defer close(ls.done)

	ackCh := make(chan filetransfer.FSMessage, 64)
	receivedRelPaths := make(chan string, 16)
	rxCtrl, err := filetransfer.NewReceiver(localDlDir)
	if err != nil {
		t.Fatal(err)
	}
	defer rxCtrl.Close()
	rxCtrl.SetDestResolver(func(filetransfer.Manifest) (string, error) { return localDlDir, nil })

	ordered := true
	ctrlFS, err := pcCtrl.CreateDataChannel(protocol.DataChannelFS, &webrtc.DataChannelInit{Ordered: &ordered})
	if err != nil {
		t.Fatal(err)
	}
	ctrlFiles, err := pcCtrl.CreateDataChannel(protocol.DataChannelFiles, &webrtc.DataChannelInit{Ordered: &ordered})
	if err != nil {
		t.Fatal(err)
	}
	ctrlFSReady := make(chan struct{})
	ctrlFilesReady := make(chan struct{})
	agentFSAttached := make(chan struct{})
	agentFilesAttached := make(chan struct{})
	ctrlFS.OnOpen(func() { close(ctrlFSReady) })
	ctrlFiles.OnOpen(func() { close(ctrlFilesReady) })
	ctrlFS.OnMessage(func(m webrtc.DataChannelMessage) {
		if msg, err := filetransfer.DecodeFSMessage(m.Data); err == nil {
			ackCh <- msg
		}
	})
	ctrlFiles.OnMessage(func(m webrtc.DataChannelMessage) {
		if ev, err := rxCtrl.Handle(m.Data); err == nil && ev.Type == "complete" {
			receivedRelPaths <- ev.Manifest.RelPath
		}
	})
	pcAgent.OnDataChannel(func(dc *webrtc.DataChannel) {
		ls.attachDataChannel(dc)
		switch dc.Label() {
		case protocol.DataChannelFS:
			close(agentFSAttached)
		case protocol.DataChannelFiles:
			close(agentFilesAttached)
		}
	})
	pcCtrl.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c != nil {
			_ = pcAgent.AddICECandidate(c.ToJSON())
		}
	})
	pcAgent.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c != nil {
			_ = pcCtrl.AddICECandidate(c.ToJSON())
		}
	})
	offer, _ := pcCtrl.CreateOffer(nil)
	_ = pcCtrl.SetLocalDescription(offer)
	_ = pcAgent.SetRemoteDescription(offer)
	answer, _ := pcAgent.CreateAnswer(nil)
	_ = pcAgent.SetLocalDescription(answer)
	_ = pcCtrl.SetRemoteDescription(answer)
	for _, ready := range []chan struct{}{ctrlFSReady, ctrlFilesReady, agentFSAttached, agentFilesAttached} {
		select {
		case <-ready:
		case <-time.After(8 * time.Second):
			t.Fatal("fs/files channel attach timeout")
		}
	}
	filesReadyDeadline := time.Now().Add(5 * time.Second)
	for !ls.filesReady.Load() {
		if time.Now().After(filesReadyDeadline) {
			t.Fatal("agent filesReady timeout")
		}
		time.Sleep(5 * time.Millisecond)
	}

	// 1. Download with SkipRelPaths=["bundle/done.bin"] must skip done.bin and only send pending.bin.
	skipReq, _ := filetransfer.EncodeFSMessage(filetransfer.FSMessage{
		Type:         filetransfer.FSMsgDownload,
		RequestID:    "dl-skip-1",
		TransferID:   "dl-skip-1",
		Paths:        []string{folder},
		SkipRelPaths: []string{"bundle/done.bin"},
	})
	if err := ctrlFS.Send(skipReq); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(5 * time.Second)
	gotSkipAck := false
	for !gotSkipAck {
		select {
		case msg := <-ackCh:
			if msg.Type == filetransfer.FSMsgDownloadAck && msg.TransferID == "dl-skip-1" {
				if !msg.OK || msg.FileCount != 1 || msg.TotalBytes != int64(len(pendingBytes)) {
					t.Fatalf("skip download_ack = %+v, want OK=true FileCount=1 TotalBytes=%d", msg, len(pendingBytes))
				}
				gotSkipAck = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for skip download_ack")
		}
	}
	select {
	case rel := <-receivedRelPaths:
		if rel != "bundle/pending.bin" {
			t.Fatalf("received relPath = %q, want bundle/pending.bin", rel)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for pending.bin completion")
	}
	if _, err := os.Stat(filepath.Join(localDlDir, "bundle", "done.bin")); !os.IsNotExist(err) {
		t.Fatalf("skipped file done.bin should not have been re-sent, stat err=%v", err)
	}

	// 2. Burst of 6 concurrent FSMsgDownload requests (> fsMaxConcurrentReadReqs=4) all succeed without too_many_requests.
	const burstCount = 6
	for i := 0; i < burstCount; i++ {
		id := protocol.NewID()
		raw, _ := filetransfer.EncodeFSMessage(filetransfer.FSMessage{
			Type:       filetransfer.FSMsgDownload,
			RequestID:  id,
			TransferID: id,
			Paths:      []string{filepath.Join(folder, "pending.bin")},
		})
		if err := ctrlFS.Send(raw); err != nil {
			t.Fatal(err)
		}
	}
	burstOK := 0
	burstDeadline := time.After(6 * time.Second)
	for burstOK < burstCount {
		select {
		case msg := <-ackCh:
			if msg.Type == filetransfer.FSMsgDownloadAck {
				if !msg.OK {
					t.Fatalf("burst download failed: %+v", msg)
				}
				burstOK++
			}
		case <-burstDeadline:
			t.Fatalf("only %d/%d burst downloads succeeded", burstOK, burstCount)
		}
	}

	// 3. When Files permission is disabled, FSMsgResumeQuery must reply with FSMsgResumeAck (OK=false).
	ls.permsMu.Lock()
	ls.permissions.Files = false
	ls.permsMu.Unlock()
	disabledReq, _ := filetransfer.EncodeFSMessage(filetransfer.FSMessage{
		Type:       filetransfer.FSMsgResumeQuery,
		RequestID:  "rq-disabled-1",
		TransferID: "tx-disabled-1",
		Name:       "pending.bin",
	})
	if err := ctrlFS.Send(disabledReq); err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case msg := <-ackCh:
			if msg.RequestID == "rq-disabled-1" {
				if msg.Type != filetransfer.FSMsgResumeAck || msg.OK {
					t.Fatalf("disabled resume query reply = %+v, want Type=%q OK=false", msg, filetransfer.FSMsgResumeAck)
				}
				return
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for disabled FSMsgResumeAck")
		}
	}
}
