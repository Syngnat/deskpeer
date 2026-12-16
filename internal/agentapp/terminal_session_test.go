package agentapp

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestHeadlessAgentTerminalOverWebRTCDataChannel(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("PTY test runs on linux and darwin")
	}
	t.Setenv("DESKPEER_SHELL", "/bin/sh")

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

	lsCtx, lsCancel := context.WithCancel(context.Background())
	ls := &liveSession{
		agent:       &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		headless:    true,
		permissions: protocol.HeadlessPermissions(),
		ctx:         lsCtx,
		cancel:      lsCancel,
		done:        make(chan struct{}),
	}
	defer ls.close()

	pcAgent.OnDataChannel(func(dc *webrtc.DataChannel) {
		ls.attachDataChannel(dc)
	})

	dcTerm, err := pcCtrl.CreateDataChannel(protocol.DataChannelTerminal, nil)
	if err != nil {
		t.Fatal(err)
	}

	readyCh := make(chan protocol.TerminalMessage, 4)
	outputCh := make(chan string, 64)
	exitCh := make(chan int, 2)

	dcTerm.OnOpen(func() {
		raw, _ := json.Marshal(protocol.TerminalMessage{Type: protocol.TerminalMsgOpen, Cols: 100, Rows: 30})
		_ = dcTerm.SendText(string(raw))
	})
	dcTerm.OnMessage(func(msg webrtc.DataChannelMessage) {
		var tm protocol.TerminalMessage
		if err := json.Unmarshal(msg.Data, &tm); err != nil {
			return
		}
		switch tm.Type {
		case protocol.TerminalMsgReady:
			readyCh <- tm
		case protocol.TerminalMsgOutput:
			if decoded, err := protocol.DecodeTerminalData(tm.Data); err == nil {
				outputCh <- string(decoded)
			}
		case protocol.TerminalMsgExit:
			exitCh <- tm.Code
		}
	})

	offer, err := pcCtrl.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	gatherCtrl := webrtc.GatheringCompletePromise(pcCtrl)
	if err := pcCtrl.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	<-gatherCtrl

	if err := pcAgent.SetRemoteDescription(*pcCtrl.LocalDescription()); err != nil {
		t.Fatal(err)
	}
	answer, err := pcAgent.CreateAnswer(nil)
	if err != nil {
		t.Fatal(err)
	}
	gatherAgent := webrtc.GatheringCompletePromise(pcAgent)
	if err := pcAgent.SetLocalDescription(answer); err != nil {
		t.Fatal(err)
	}
	<-gatherAgent
	if err := pcCtrl.SetRemoteDescription(*pcAgent.LocalDescription()); err != nil {
		t.Fatal(err)
	}

	select {
	case ready := <-readyCh:
		if ready.Shell == "" || ready.Cols != 100 || ready.Rows != 30 {
			t.Fatalf("unexpected ready message: %+v", ready)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("timed out waiting for terminal ready")
	}

	inRaw, _ := json.Marshal(protocol.TerminalMessage{
		Type: protocol.TerminalMsgInput,
		Data: protocol.EncodeTerminalData([]byte("echo DESKPEER_WEBRTC_PTY_OK; exit 0\n")),
	})
	if err := dcTerm.SendText(string(inRaw)); err != nil {
		t.Fatal(err)
	}

	var buf strings.Builder
	deadline := time.After(8 * time.Second)
	gotExit := false
	for !gotExit {
		select {
		case chunk := <-outputCh:
			buf.WriteString(chunk)
		case code := <-exitCh:
			if code != 0 {
				t.Fatalf("terminal exit code = %d, want 0", code)
			}
			gotExit = true
		case <-deadline:
			t.Fatalf("timed out waiting for terminal exit; output so far:\n%s", buf.String())
		}
	}
	// Drain any buffered output chunk that raced ahead of exit.
	for len(outputCh) > 0 {
		buf.WriteString(<-outputCh)
	}
	if !strings.Contains(buf.String(), "DESKPEER_WEBRTC_PTY_OK") {
		t.Fatalf("missing expected shell output in:\n%s", buf.String())
	}
	// Graphical startVideo must remain a no-op in headless mode.
	ls.startVideo()
	if ls.videoRTP.Load() {
		t.Fatal("headless session unexpectedly started RTP video")
	}
}
