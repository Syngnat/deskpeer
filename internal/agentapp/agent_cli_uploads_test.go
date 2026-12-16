package agentapp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestAgentUploadLifecycleAndCleanup(t *testing.T) {
	wsDir := t.TempDir()
	otherWs := t.TempDir()
	policyDir := t.TempDir()
	policyPath := filepath.Join(policyDir, "agent-cli-policy.json")
	pol := agentcli.Policy{
		Enabled:      true,
		AllowedRoots: []string{wsDir, otherWs},
	}
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatalf("SavePolicy: %v", err)
	}

	var sent []protocol.AgentMessage
	ag := &agent{agentPolicyPath: policyPath}
	sess := &liveSession{
		agent:     ag,
		ctx:       context.Background(),
		done:      make(chan struct{}),
		agentOnly: true,
		permissions: protocol.AgentOnlyPermissions(),
	}

	// Drive upload handlers directly and inspect store + filesystem.
	payload := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, bytes.Repeat([]byte("imgdata"), 6000)...)
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	sess.handleAgentUploadStart(protocol.AgentMessage{
		Type:      protocol.AgentMsgUploadStart,
		RequestID: "req-start",
		UploadID:  "up-img-1",
		Cwd:       wsDir,
		FileName:  `../../evil/screen.png`,
		MimeType:  "image/png",
		Size:      int64(len(payload)),
	})

	for offset := 0; offset < len(payload); offset += protocol.AgentMaxUploadChunk {
		end := min(len(payload), offset+protocol.AgentMaxUploadChunk)
		sess.handleAgentUploadChunk(protocol.AgentMessage{
			Type:     protocol.AgentMsgUploadChunk,
			UploadID: "up-img-1",
			Offset:   int64(offset),
			Data:     protocol.EncodeAgentUploadData(payload[offset:end]),
		})
	}
	sess.handleAgentUploadFinish(protocol.AgentMessage{
		Type:      protocol.AgentMsgUploadFinish,
		RequestID: "req-fin",
		UploadID:  "up-img-1",
		Sha256:    hexSum,
	})
	_ = sent

	// Resolve for matching workspace succeeds; different workspace fails.
	resolved, err := sess.resolveStagedAttachments([]string{"up-img-1"}, wsDir)
	if err != nil {
		t.Fatalf("resolveStagedAttachments(wsDir): %v", err)
	}
	if len(resolved) != 1 || !resolved[0].IsImage || resolved[0].Name != "screen.png" {
		t.Fatalf("unexpected resolved attachment: %+v", resolved)
	}
	diskBytes, err := os.ReadFile(resolved[0].AbsPath)
	if err != nil || !bytes.Equal(diskBytes, payload) {
		t.Fatalf("staged file content mismatch: err=%v len=%d", err, len(diskBytes))
	}
	if !strings.HasPrefix(resolved[0].RelPath, agentcli.AttachmentsDirName+"/") {
		t.Fatalf("unexpected relPath: %q", resolved[0].RelPath)
	}
	if _, err := sess.resolveStagedAttachments([]string{"up-img-1"}, otherWs); err == nil {
		t.Fatal("expected error resolving attachment staged for another workspace")
	}

	// Cleanup removes staged file and empty .deskpeer-attachments directory.
	stagedPath := resolved[0].AbsPath
	attDir := filepath.Join(wsDir, agentcli.AttachmentsDirName)
	sess.stopAgentCLI()
	if _, err := os.Stat(stagedPath); !os.IsNotExist(err) {
		t.Fatalf("staged file was not cleaned up on stopAgentCLI: %v", err)
	}
	if _, err := os.Stat(attDir); !os.IsNotExist(err) {
		t.Fatalf("empty .deskpeer-attachments directory was not cleaned up: %v", err)
	}
}

func TestAgentUploadRejectsChecksumMismatchAndSymlinkDir(t *testing.T) {
	wsDir := t.TempDir()
	policyPath := filepath.Join(t.TempDir(), "agent-cli-policy.json")
	if err := agentcli.SavePolicy(policyPath, agentcli.Policy{Enabled: true, AllowedRoots: []string{wsDir}}); err != nil {
		t.Fatalf("SavePolicy: %v", err)
	}
	sess := &liveSession{
		agent:       &agent{agentPolicyPath: policyPath},
		ctx:         context.Background(),
		done:        make(chan struct{}),
		agentOnly:   true,
		permissions: protocol.AgentOnlyPermissions(),
	}

	data := []byte("hello world")
	sess.handleAgentUploadStart(protocol.AgentMessage{
		Type:     protocol.AgentMsgUploadStart,
		UploadID: "up-bad-sha",
		Cwd:      wsDir,
		FileName: "notes.txt",
		Size:     int64(len(data)),
	})
	sess.handleAgentUploadChunk(protocol.AgentMessage{
		Type:     protocol.AgentMsgUploadChunk,
		UploadID: "up-bad-sha",
		Offset:   0,
		Data:     protocol.EncodeAgentUploadData(data),
	})
	sess.handleAgentUploadFinish(protocol.AgentMessage{
		Type:     protocol.AgentMsgUploadFinish,
		UploadID: "up-bad-sha",
		Sha256:   "0000000000000000000000000000000000000000000000000000000000000000",
	})
	if _, err := sess.resolveStagedAttachments([]string{"up-bad-sha"}, wsDir); err == nil {
		t.Fatal("expected bad-checksum upload not to be staged")
	}

	if runtime.GOOS != "windows" {
		symWs := t.TempDir()
		outside := t.TempDir()
		if err := os.Symlink(outside, filepath.Join(symWs, agentcli.AttachmentsDirName)); err != nil {
			t.Fatalf("symlink: %v", err)
		}
		if err := ensureSafeAttachmentsDir(symWs, filepath.Join(symWs, agentcli.AttachmentsDirName)); err == nil {
			t.Fatal("expected symlinked .deskpeer-attachments dir to be rejected")
		}
	}
}

func TestAgentUploadErrorsIncludeUploadIDAndEnforceInFlightQuota(t *testing.T) {
	wsDir := t.TempDir()
	policyPath := filepath.Join(t.TempDir(), "agent-cli-policy.json")
	if err := agentcli.SavePolicy(policyPath, agentcli.Policy{Enabled: true, AllowedRoots: []string{wsDir}}); err != nil {
		t.Fatalf("SavePolicy: %v", err)
	}

	// Spin up a real loopback Pion DataChannel so we capture actual wire error frames.
	pcA, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection A: %v", err)
	}
	defer pcA.Close()
	pcB, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection B: %v", err)
	}
	defer pcB.Close()

	dcA, err := pcA.CreateDataChannel(protocol.DataChannelAgent, nil)
	if err != nil {
		t.Fatalf("CreateDataChannel: %v", err)
	}
	openCh := make(chan struct{})
	dcA.OnOpen(func() { close(openCh) })

	var (
		mu       sync.Mutex
		received []protocol.AgentMessage
	)
	gotErrCh := make(chan protocol.AgentMessage, 16)
	pcB.OnDataChannel(func(dc *webrtc.DataChannel) {
		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			if m, err := protocol.UnmarshalAgentMessage(msg.Data); err == nil {
				mu.Lock()
				received = append(received, m)
				mu.Unlock()
				if m.Type == protocol.AgentMsgError {
					gotErrCh <- m
				}
			}
		})
	})

	offer, err := pcA.CreateOffer(nil)
	if err != nil {
		t.Fatalf("CreateOffer: %v", err)
	}
	gatherA := webrtc.GatheringCompletePromise(pcA)
	if err := pcA.SetLocalDescription(offer); err != nil {
		t.Fatalf("SetLocalDescription A: %v", err)
	}
	<-gatherA
	if err := pcB.SetRemoteDescription(*pcA.LocalDescription()); err != nil {
		t.Fatalf("SetRemoteDescription B: %v", err)
	}
	answer, err := pcB.CreateAnswer(nil)
	if err != nil {
		t.Fatalf("CreateAnswer B: %v", err)
	}
	gatherB := webrtc.GatheringCompletePromise(pcB)
	if err := pcB.SetLocalDescription(answer); err != nil {
		t.Fatalf("SetLocalDescription B: %v", err)
	}
	<-gatherB
	if err := pcA.SetRemoteDescription(*pcB.LocalDescription()); err != nil {
		t.Fatalf("SetRemoteDescription A: %v", err)
	}
	select {
	case <-openCh:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for loopback DataChannelAgent open")
	}

	sess := &liveSession{
		agent:       &agent{agentPolicyPath: policyPath},
		ctx:         context.Background(),
		done:        make(chan struct{}),
		agentOnly:   true,
		permissions: protocol.AgentOnlyPermissions(),
	}
	sess.channelsMu.Lock()
	sess.channels.Agent = dcA
	sess.channelsMu.Unlock()
	defer sess.stopAgentCLI()

	// Start 3 concurrent 20 MiB uploads (60 MiB <= 64 MiB): all 3 should be accepted into inFlight.
	const twentyMiB = 20 * 1024 * 1024
	for _, id := range []string{"q-1", "q-2", "q-3"} {
		sess.handleAgentUploadStart(protocol.AgentMessage{
			Type:     protocol.AgentMsgUploadStart,
			UploadID: id,
			Cwd:      wsDir,
			FileName: id + ".bin",
			Size:     twentyMiB,
		})
	}
	// A 4th concurrent 20 MiB upload pushes reserved bytes to 80 MiB > 64 MiB and MUST fail with UploadID="q-4"!
	sess.handleAgentUploadStart(protocol.AgentMessage{
		Type:     protocol.AgentMsgUploadStart,
		UploadID: "q-4",
		Cwd:      wsDir,
		FileName: "q-4.bin",
		Size:     twentyMiB,
	})
	select {
	case errMsg := <-gotErrCh:
		if errMsg.UploadID != "q-4" || errMsg.ErrorCode != "attachment_limit" {
			t.Fatalf("expected attachment_limit error with upload_id=q-4, got %+v", errMsg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for quota error with upload_id=q-4")
	}
}
