package agentapp

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"sync"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

type fakeScreenshotCapture struct {
	img image.Image
}

func (f fakeScreenshotCapture) Monitors() []capture.Monitor {
	return []capture.Monitor{{ID: 1, Name: "Display 1", Bounds: f.img.Bounds(), PixelWidth: f.img.Bounds().Dx(), PixelHeight: f.img.Bounds().Dy(), Primary: true}}
}

func (f fakeScreenshotCapture) Capture(_ context.Context, _ int) (capture.Frame, error) {
	return capture.Frame{
		MonitorID: 1,
		Bounds:    f.img.Bounds(),
		Image:     f.img,
	}, nil
}

func newLoopbackControlPair(t *testing.T) (*webrtc.DataChannel, *webrtc.DataChannel, func()) {
	t.Helper()
	pc1, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("pc1: %v", err)
	}
	pc2, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("pc2: %v", err)
	}
	dc1, err := pc1.CreateDataChannel(protocol.DataChannelControl, nil)
	if err != nil {
		t.Fatalf("dc1: %v", err)
	}
	dc2Ch := make(chan *webrtc.DataChannel, 1)
	pc2.OnDataChannel(func(dc *webrtc.DataChannel) {
		dc2Ch <- dc
	})

	offer, err := pc1.CreateOffer(nil)
	if err != nil {
		t.Fatalf("offer: %v", err)
	}
	gather1 := webrtc.GatheringCompletePromise(pc1)
	if err := pc1.SetLocalDescription(offer); err != nil {
		t.Fatalf("set local1: %v", err)
	}
	<-gather1
	if err := pc2.SetRemoteDescription(*pc1.LocalDescription()); err != nil {
		t.Fatalf("set remote2: %v", err)
	}
	ans, err := pc2.CreateAnswer(nil)
	if err != nil {
		t.Fatalf("answer: %v", err)
	}
	gather2 := webrtc.GatheringCompletePromise(pc2)
	if err := pc2.SetLocalDescription(ans); err != nil {
		t.Fatalf("set local2: %v", err)
	}
	<-gather2
	if err := pc1.SetRemoteDescription(*pc2.LocalDescription()); err != nil {
		t.Fatalf("set remote1: %v", err)
	}

	dc2 := <-dc2Ch
	open1 := make(chan struct{})
	open2 := make(chan struct{})
	var once1, once2 sync.Once
	mark1 := func() { once1.Do(func() { close(open1) }) }
	mark2 := func() { once2.Do(func() { close(open2) }) }
	dc1.OnOpen(mark1)
	dc2.OnOpen(mark2)
	if dc1.ReadyState() == webrtc.DataChannelStateOpen {
		mark1()
	}
	if dc2.ReadyState() == webrtc.DataChannelStateOpen {
		mark2()
	}
	select {
	case <-open1:
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for dc1 open")
	}
	select {
	case <-open2:
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for dc2 open")
	}

	return dc1, dc2, func() {
		_ = pc1.Close()
		_ = pc2.Close()
	}
}

func TestHandleControlScreenshotRequest_SuccessAndPermissionGate(t *testing.T) {
	ctrlDC, hostDC, cleanup := newLoopbackControlPair(t)
	defer cleanup()

	// Create a high-entropy 1920x1080 test image so JPEG exceeds one 32 KiB chunk.
	img := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	for y := 0; y < 1080; y++ {
		for x := 0; x < 1920; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x*7 + y*13) & 0xff),
				G: uint8((x*17 ^ y*31) & 0xff),
				B: uint8((x*3 + y*29) & 0xff),
				A: 255,
			})
		}
	}

	recvCh := make(chan protocol.ControlMessage, 64)
	ctrlDC.OnMessage(func(msg webrtc.DataChannelMessage) {
		if len(msg.Data) > 64*1024 {
			t.Errorf("control frame exceeded 64 KiB SCTP safe limit: %d bytes", len(msg.Data))
		}
		cm, err := session.DecodeControl(msg.Data)
		if err != nil {
			t.Errorf("decode control: %v", err)
			return
		}
		recvCh <- cm
	})

	sess := &liveSession{
		id:          "test-shot-sess",
		ctx:         context.Background(),
		done:        make(chan struct{}),
		permissions: protocol.Permissions{Screen: false},
		agent: &agent{
			snapshotCaptureFn: func() capture.Backend { return fakeScreenshotCapture{img: img} },
		},
		channels: session.Channels{Control: hostDC},
	}

	// 1. Permission disabled -> must return ControlScreenshotError with screen_permission_required.
	sess.handleControlScreenshotRequest(protocol.ControlMessage{
		Type:      protocol.ControlScreenshotRequest,
		RequestID: "req-denied",
	})
	select {
	case cm := <-recvCh:
		if cm.Type != protocol.ControlScreenshotError || cm.RequestID != "req-denied" || cm.Code != protocol.ErrorCodeScreenPermission {
			t.Fatalf("unexpected denied response: %+v", cm)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for denied response")
	}

	// 2. Permission enabled -> must chunk JPEG cleanly and decode back to requested downscaled width.
	sess.permissions = protocol.Permissions{Screen: true}
	sess.handleControlScreenshotRequest(protocol.ControlMessage{
		Type:      protocol.ControlScreenshotRequest,
		RequestID: "req-ok",
		MaxWidth:  960,
		Quality:   85,
	})

	chunks := make(map[int][]byte)
	var chunkCnt, gotW, gotH int
	deadline := time.After(5 * time.Second)
	for chunkCnt == 0 || len(chunks) < chunkCnt {
		select {
		case cm := <-recvCh:
			if cm.Type != protocol.ControlScreenshotChunk || cm.RequestID != "req-ok" {
				t.Fatalf("unexpected chunk message: %+v", cm)
			}
			raw, err := base64.StdEncoding.DecodeString(cm.Data)
			if err != nil {
				t.Fatalf("base64 decode chunk %d: %v", cm.ChunkIdx, err)
			}
			chunks[cm.ChunkIdx] = raw
			chunkCnt = cm.ChunkCnt
			gotW = cm.Width
			gotH = cm.Height
		case <-deadline:
			t.Fatalf("timed out assembling chunks (%d/%d)", len(chunks), chunkCnt)
		}
	}
	if chunkCnt < 2 {
		t.Fatalf("expected multi-chunk screenshot for noisy 960px image, got %d chunk(s)", chunkCnt)
	}
	if gotW != 960 || gotH != 540 {
		t.Fatalf("expected 960x540 downscaled image, got %dx%d", gotW, gotH)
	}
	var merged []byte
	for i := 0; i < chunkCnt; i++ {
		merged = append(merged, chunks[i]...)
	}
	decoded, err := jpeg.Decode(bytes.NewReader(merged))
	if err != nil {
		t.Fatalf("decoded JPEG invalid: %v", err)
	}
	if decoded.Bounds().Dx() != 960 || decoded.Bounds().Dy() != 540 {
		t.Fatalf("JPEG bounds mismatch: %v", decoded.Bounds())
	}
}
