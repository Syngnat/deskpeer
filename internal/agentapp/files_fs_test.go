package agentapp

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/consent"
	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/guestcode"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/unattended"
)

func TestFilesOnlySessionApprovalAndPermissionsIsolation(t *testing.T) {
	target, err := identity.LoadOrCreate(filepath.Join(t.TempDir(), "id.json"))
	if err != nil {
		t.Fatal(err)
	}
	target.DeviceID = "dev-target"

	newTestAgent := func(prompter consent.Prompter) (*agent, func() (protocol.Envelope, protocol.SessionAcceptPayload), func()) {
		serverConn, signalConn, closeSrv := newTestSignalPair(t)
		a := &agent{
			identity: target,
			gate:     unattended.NewGate(),
			prompter: prompter,
			pending:  make(map[string]*pendingApproval),
			log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		}
		a.setSignalConn(signalConn)
		readReply := func() (protocol.Envelope, protocol.SessionAcceptPayload) {
			env := readAgentReplyEnvelope(t, serverConn)
			var payload protocol.SessionAcceptPayload
			if err := env.DecodePayload(&payload); err != nil {
				t.Fatal(err)
			}
			return env, payload
		}
		return a, readReply, closeSrv
	}

	// 1. Same-account trusted files session accepts with FilesOnlyPermissions & Headless=true.
	a, readReply, closeSrv := newTestAgent(nil)
	defer closeSrv()
	env, err := protocol.NewEnvelope(protocol.TypeSessionRequest, "sess-files-trusted", "ctrl-1", "dev-target", protocol.SessionRequestPayload{
		Mode:        protocol.SessionModeTrusted,
		SessionKind: protocol.SessionKindFiles,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.acceptTrustedRequestWithPayload(env, protocol.SessionModeTrusted, protocol.SessionRequestPayload{
		Mode:        protocol.SessionModeTrusted,
		SessionKind: protocol.SessionKindFiles,
	}); err != nil {
		t.Fatalf("acceptTrustedRequestWithPayload(files): %v", err)
	}
	reply, accept := readReply()
	if reply.Type != protocol.TypeSessionAccept || !accept.Accepted || !accept.Headless || accept.SessionKind != protocol.SessionKindFiles || len(accept.VideoCodecs) != 0 {
		t.Fatalf("accept = (%s, %+v), want files headless with no video codecs", reply.Type, accept)
	}
	kind, perms, ok := a.peekPendingForOffer("sess-files-trusted", "ctrl-1")
	if !ok || kind != protocol.SessionKindFiles || perms != protocol.FilesOnlyPermissions() {
		t.Fatalf("pending = (%q, %+v, %v), want files/FilesOnlyPermissions", kind, perms, ok)
	}

	// 2. View-only approval on SessionKindFiles must fail closed.
	a2, readReply2, closeSrv2 := newTestAgent(&fakeFilesPrompter{decision: consent.Decision{Allowed: true, Permissions: protocol.Permissions{Screen: true}}})
	defer closeSrv2()
	guestEnv, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "sess-files-viewonly", "guest-1", "dev-target", protocol.SessionRequestPayload{
		Mode:        protocol.SessionModeAttended,
		SessionKind: protocol.SessionKindFiles,
	})
	if err := a2.startAttendedApprovalWithPayload(guestEnv, protocol.SessionRequestPayload{
		Mode:        protocol.SessionModeAttended,
		SessionKind: protocol.SessionKindFiles,
	}); err != nil {
		t.Fatal(err)
	}
	rejReply, _ := readReply2()
	if rejReply.Type != protocol.TypeSessionReject {
		t.Fatalf("expected reject for ViewOnly on files session, got %s", rejReply.Type)
	}

	// 3. HostSession approval command preserves FilesOnlyPermissions without Screen=true.
	cmdPath := filepath.Join(t.TempDir(), "approval-cmd.json")
	if err := hostsession.RequestApprovalDecisionFull(cmdPath, "sess-files-1", hostsession.ActionAllow, protocol.FilesOnlyPermissions(), true); err != nil {
		t.Fatal(err)
	}
	gotCmd, err := hostsession.LoadApprovalCommand(cmdPath)
	if err != nil {
		t.Fatal(err)
	}
	if gotCmd.Permissions != protocol.FilesOnlyPermissions() || gotCmd.TrustController {
		t.Fatalf("approval command = %+v, want FilesOnlyPermissions + TrustController=false", gotCmd)
	}
}

type fakeFilesPrompter struct {
	decision consent.Decision
}

func (f *fakeFilesPrompter) Ask(_ context.Context, _ consent.Request) (consent.Decision, error) {
	return f.decision, nil
}

func TestAgentFSChannelEndToEndCRUDUploadAndDownload(t *testing.T) {
	remoteDir := t.TempDir()
	localSrcDir := t.TempDir()
	localDlDir := t.TempDir()
	t.Setenv("DESKPEER_DOWNLOAD_DIR", remoteDir)
	t.Setenv("DESKPEER_DEVICE_NAME", "TestMac")

	if err := os.WriteFile(filepath.Join(remoteDir, "remote-doc.txt"), []byte("from-remote-host"), 0o644); err != nil {
		t.Fatal(err)
	}
	uploadSrc := filepath.Join(localSrcDir, "upload-me.txt")
	if err := os.WriteFile(uploadSrc, []byte("from-controller-pc"), 0o644); err != nil {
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
		id:          "sess-fs-e2e",
		filesOnly:   true,
		headless:    true,
		permissions: protocol.FilesOnlyPermissions(),
		done:        make(chan struct{}),
	}
	defer ls.close()

	pcAgent.OnDataChannel(func(dc *webrtc.DataChannel) {
		ls.attachDataChannel(dc)
	})

	ctrlControl, err := pcCtrl.CreateDataChannel(protocol.DataChannelControl, nil)
	if err != nil {
		t.Fatal(err)
	}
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
	ctrlMsgCh := make(chan protocol.ControlMessage, 32)
	ctrlControl.OnMessage(func(msg webrtc.DataChannelMessage) {
		var cm protocol.ControlMessage
		if json.Unmarshal(msg.Data, &cm) == nil {
			ctrlMsgCh <- cm
		}
	})
	rxCtrl, err := filetransfer.NewReceiver(localDlDir)
	if err != nil {
		t.Fatal(err)
	}
	defer rxCtrl.Close()
	rxCtrl.SetDestResolver(func(m filetransfer.Manifest) (string, error) {
		if m.TransferID == "dl-1" {
			return localDlDir, nil
		}
		return "", nil
	})
	dlDone := make(chan string, 4)
	ctrlFiles.OnMessage(func(msg webrtc.DataChannelMessage) {
		ev, herr := rxCtrl.Handle(msg.Data)
		if herr == nil && ev.Type == "complete" {
			dlDone <- ev.Path
		}
	})

	// Connect peer connections in-memory.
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

	waitFS := func(wantType, wantReqID string) filetransfer.FSMessage {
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

	// 1. Hello automatically arrives on FS open.
	hello := waitFS(filetransfer.FSMsgHello, "")
	if !hello.OK || hello.DeviceName != "TestMac" || len(hello.Roots) == 0 {
		t.Fatalf("hello = %+v", hello)
	}

	// 2. List remoteDir -> sees remote-doc.txt.
	sendFS := func(m filetransfer.FSMessage) {
		t.Helper()
		b, err := filetransfer.EncodeFSMessage(m)
		if err != nil {
			t.Fatal(err)
		}
		if err := ctrlFS.Send(b); err != nil {
			t.Fatal(err)
		}
	}
	sendFS(filetransfer.FSMessage{Type: filetransfer.FSMsgList, RequestID: "r-list", Path: remoteDir})
	listed := waitFS(filetransfer.FSMsgList, "r-list")
	if !listed.OK || len(listed.Entries) != 1 || listed.Entries[0].Name != "remote-doc.txt" {
		t.Fatalf("list = %+v", listed)
	}

	// 3. Mkdir + Rename on remoteDir.
	sendFS(filetransfer.FSMessage{Type: filetransfer.FSMsgMkdir, RequestID: "r-mk", Path: remoteDir, Name: "inbox"})
	mk := waitFS(filetransfer.FSMsgMkdir, "r-mk")
	if !mk.OK || mk.NewPath != filepath.Join(remoteDir, "inbox") {
		t.Fatalf("mkdir = %+v", mk)
	}
	sendFS(filetransfer.FSMessage{Type: filetransfer.FSMsgRename, RequestID: "r-ren", Path: mk.NewPath, Name: "uploads"})
	ren := waitFS(filetransfer.FSMsgRename, "r-ren")
	if !ren.OK || ren.NewPath != filepath.Join(remoteDir, "uploads") {
		t.Fatalf("rename = %+v", ren)
	}

	// 4. Upload local file directly into remoteDir/uploads via DestDir + RelPath.
	if _, err := filetransfer.SendFileWithOptions(nil, uploadSrc, ctrlFiles.Send, ctrlFiles.BufferedAmount, nil, filetransfer.SendOptions{
		DestDir:    ren.NewPath,
		RelPath:    "sub/upload-me.txt",
		TransferID: "up-1",
	}); err != nil {
		t.Fatalf("upload SendFileWithOptions: %v", err)
	}
	// Wait for remote FileDone control ack.
	uploadedDeadline := time.After(5 * time.Second)
	uploadedOK := false
	for !uploadedOK {
		select {
		case cm := <-ctrlMsgCh:
			if cm.Type == protocol.ControlFileProgress && cm.FileDone && strings.HasSuffix(cm.FilePath, filepath.Join("uploads", "sub", "upload-me.txt")) {
				uploadedOK = true
			}
		case <-uploadedDeadline:
			t.Fatal("timed out waiting for uploaded file FileDone ack")
		}
	}

	// 5. Download remote-doc.txt back to localDlDir via FSMsgDownload.
	sendFS(filetransfer.FSMessage{
		Type:       filetransfer.FSMsgDownload,
		RequestID:  "r-dl",
		TransferID: "dl-1",
		Paths:      []string{filepath.Join(remoteDir, "remote-doc.txt")},
	})
	ack := waitFS(filetransfer.FSMsgDownloadAck, "r-dl")
	if !ack.OK || ack.FileCount != 1 {
		t.Fatalf("download ack = %+v", ack)
	}
	select {
	case saved := <-dlDone:
		got, err := os.ReadFile(saved)
		if err != nil || string(got) != "from-remote-host" {
			t.Fatalf("downloaded file %q = %q, err=%v", saved, string(got), err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for downloaded file")
	}

	// 6. Delete uploaded folder remotely.
	sendFS(filetransfer.FSMessage{Type: filetransfer.FSMsgDelete, RequestID: "r-del", Paths: []string{ren.NewPath}})
	del := waitFS(filetransfer.FSMsgDelete, "r-del")
	if !del.OK {
		t.Fatalf("delete = %+v", del)
	}
	if _, err := os.Stat(ren.NewPath); !os.IsNotExist(err) {
		t.Fatalf("expected remote folder %q to be deleted", ren.NewPath)
	}
	if len(del.Paths) != 0 {
		t.Fatalf("FSMsgDelete reply should omit echoing Paths to stay under SCTP limit, got %v", del.Paths)
	}
}

func TestGuestSharePolicyGatesShellAndFilesAndFilesOnlyIsolation(t *testing.T) {
	dir := t.TempDir()
	codePath := filepath.Join(dir, "guest-code.json")
	polPath := guestcode.PolicyPathFor(codePath)
	policy := guestcode.DefaultSharePolicy()
	policy.DefaultPermissions.Files = false
	policy.DefaultPermissions.Terminal = false
	if err := guestcode.SavePolicy(polPath, policy); err != nil {
		t.Fatal(err)
	}

	serverConn, signalConn, closeSrv := newTestSignalPair(t)
	defer closeSrv()
	a := &agent{
		guestCodePath: codePath,
		agentPolicyPath: filepath.Join(dir, "agent-cli-policy.json"),
		gate:          unattended.NewGate(),
		pending:       make(map[string]*pendingApproval),
		log:           slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	a.setSignalConn(signalConn)

	// 1. Share capabilities omit both files and shell when disabled in guest policy.
	shareCaps := a.agentHelloCapabilitiesForShare([]string{"screen"})
	for _, c := range shareCaps {
		if c == protocol.CapabilityFiles || c == protocol.CapabilityShell {
			t.Fatalf("share caps must omit disabled guest capability %q: %v", c, shareCaps)
		}
	}

	// 2. Guest SessionKindFiles and SessionKindShell are rejected before prompting.
	for _, kind := range []string{protocol.SessionKindFiles, protocol.SessionKindShell} {
		env, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "sess-guest-"+kind, "guest-99", "dev-1", protocol.SessionRequestPayload{
			Mode:        protocol.SessionModeAttended,
			SessionKind: kind,
		})
		if err := a.validateSessionKindRequest(env, protocol.SessionRequestPayload{SessionKind: kind}); err == nil {
			t.Fatalf("expected guest %q session to be rejected when disabled in guest-share-policy.json", kind)
		}
		reply := readAgentReplyEnvelope(t, serverConn)
		if reply.Type != protocol.TypeSessionReject {
			t.Fatalf("guest %q reply = %s, want session.reject", kind, reply.Type)
		}
	}

	// 3. filesOnly isolation: blocks input, terminal, and auto-lock on disconnect.
	hostPolicyPath := filepath.Join(dir, "host-policy.json")
	if err := hostsession.SavePolicy(hostPolicyPath, hostsession.Policy{AutoLockOnDisconnect: true}); err != nil {
		t.Fatal(err)
	}
	locked := false
	a.hostPolicyPath = hostPolicyPath
	a.lockScreen = func() error { locked = true; return nil }
	ls := &liveSession{
		agent:       a,
		id:          "sess-files-iso",
		filesOnly:   true,
		headless:    true,
		permissions: protocol.FilesOnlyPermissions(),
		done:        make(chan struct{}),
	}
	ls.hostStartedAt.Store(time.Now().Unix())
	if ls.inputAllowed("mouse") || ls.inputAllowed("key") || ls.terminalAllowed() {
		t.Fatal("filesOnly session must block desktop input and remote terminal")
	}
	ls.close()
	if locked {
		t.Fatal("filesOnly session disconnect must NOT trigger auto-lock")
	}
}
