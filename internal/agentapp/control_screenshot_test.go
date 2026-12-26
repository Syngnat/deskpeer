package agentapp

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

type fakeScreenshotCapture struct {
	img    image.Image
	bounds image.Rectangle
}

func (f fakeScreenshotCapture) effectiveBounds() image.Rectangle {
	if !f.bounds.Empty() {
		return f.bounds
	}
	return f.img.Bounds()
}

func (f fakeScreenshotCapture) Monitors() []capture.Monitor {
	b := f.effectiveBounds()
	return []capture.Monitor{{
		ID:          1,
		Name:        "Display 1",
		Bounds:      b,
		PixelWidth:  f.img.Bounds().Dx(),
		PixelHeight: f.img.Bounds().Dy(),
		Primary:     true,
	}}
}

func (f fakeScreenshotCapture) Capture(_ context.Context, _ int) (capture.Frame, error) {
	return capture.Frame{
		MonitorID: 1,
		Bounds:    f.effectiveBounds(),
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

func collectScreenshotChunks(t *testing.T, recvCh <-chan protocol.ControlMessage, wantReqID string) (image.Image, int) {
	t.Helper()
	chunks := make(map[int][]byte)
	var chunkCnt, gotW, gotH int
	deadline := time.After(5 * time.Second)
	for chunkCnt == 0 || len(chunks) < chunkCnt {
		select {
		case cm := <-recvCh:
			if cm.Type != protocol.ControlScreenshotChunk || cm.RequestID != wantReqID {
				t.Fatalf("unexpected chunk message for %s: %+v", wantReqID, cm)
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
			t.Fatalf("timed out assembling chunks for %s (%d/%d)", wantReqID, len(chunks), chunkCnt)
		}
	}
	var merged []byte
	for i := 0; i < chunkCnt; i++ {
		merged = append(merged, chunks[i]...)
	}
	decoded, err := jpeg.Decode(bytes.NewReader(merged))
	if err != nil {
		t.Fatalf("decoded JPEG invalid: %v", err)
	}
	if decoded.Bounds().Dx() != gotW || decoded.Bounds().Dy() != gotH {
		t.Fatalf("JPEG bounds %v != chunk metadata %dx%d", decoded.Bounds(), gotW, gotH)
	}
	return decoded, chunkCnt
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

	decoded, chunkCnt := collectScreenshotChunks(t, recvCh, "req-ok")
	if chunkCnt < 2 {
		t.Fatalf("expected multi-chunk screenshot for noisy 960px image, got %d chunk(s)", chunkCnt)
	}
	if decoded.Bounds().Dx() != 960 || decoded.Bounds().Dy() != 540 {
		t.Fatalf("expected 960x540 downscaled image, got %v", decoded.Bounds())
	}
}

func TestHandleControlScreenshotRequest_NativeCropClampAndCursorReticle(t *testing.T) {
	ctrlDC, hostDC, cleanup := newLoopbackControlPair(t)
	defer cleanup()

	// Uniform dark navy 1920x1080 monitor frame positioned on a secondary monitor at origin (1920, 0).
	src := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	navy := color.RGBA{R: 12, G: 20, B: 36, A: 255}
	for y := 0; y < 1080; y++ {
		for x := 0; x < 1920; x++ {
			src.SetRGBA(x, y, navy)
		}
	}

	recvCh := make(chan protocol.ControlMessage, 32)
	ctrlDC.OnMessage(func(msg webrtc.DataChannelMessage) {
		cm, err := session.DecodeControl(msg.Data)
		if err != nil {
			t.Errorf("decode control: %v", err)
			return
		}
		recvCh <- cm
	})

	// Place global cursor at (1920+400, 300) => local pixel (400, 300) on secondary monitor.
	sess := &liveSession{
		id:             "test-shot-crop-cursor",
		controllerName: "DeskPeer MCP (workstation)",
		ctx:            context.Background(),
		done:           make(chan struct{}),
		permissions:    protocol.Permissions{Screen: true},
		agent: &agent{
			snapshotCaptureFn: func() capture.Backend {
				return fakeScreenshotCapture{
					img:    src,
					bounds: image.Rect(1920, 0, 3840, 1080),
				}
			},
			uiCursorPosFn: func() (int, int, bool) { return 1920 + 400, 300, true },
		},
		channels: session.Channels{Control: hostDC},
	}

	// 1. Native 1:1 crop around cursor (360, 260, 80, 80) with DrawCursor=true and MaxWidth=640:
	// because crop occurs BEFORE downscale, output must remain exact 80x80 (1:1 native pixels)
	// and contain high-contrast red/white reticle pixels around local center (40, 40)!
	sess.handleControlScreenshotRequest(protocol.ControlMessage{
		Type:       protocol.ControlScreenshotRequest,
		RequestID:  "req-crop-reticle",
		MaxWidth:   640,
		Quality:    95,
		CropX:      360,
		CropY:      260,
		CropW:      80,
		CropH:      80,
		DrawCursor: true,
	})
	croppedImg, _ := collectScreenshotChunks(t, recvCh, "req-crop-reticle")
	if croppedImg.Bounds().Dx() != 80 || croppedImg.Bounds().Dy() != 80 {
		t.Fatalf("expected native 1:1 80x80 crop without premature downscale, got %v", croppedImg.Bounds())
	}
	var sawBrightReticle bool
	for y := 25; y <= 55; y++ {
		for x := 25; x <= 55; x++ {
			r, g, b, _ := croppedImg.At(x, y).RGBA()
			r8, g8, b8 := r>>8, g>>8, b>>8
			if r8 > 180 || (r8 > 150 && g8 > 150 && b8 > 150) {
				sawBrightReticle = true
				break
			}
		}
	}
	if !sawBrightReticle {
		t.Fatal("expected high-contrast cursor reticle pixels inside cropped region around cursor")
	}

	// 2. Partially overflowing crop near bottom-right corner must clamp cleanly to (1800..1920, 1000..1080) = 120x80.
	sess.handleControlScreenshotRequest(protocol.ControlMessage{
		Type:      protocol.ControlScreenshotRequest,
		RequestID: "req-crop-clamp",
		CropX:     1800,
		CropY:     1000,
		CropW:     500,
		CropH:     400,
	})
	clampedImg, _ := collectScreenshotChunks(t, recvCh, "req-crop-clamp")
	if clampedImg.Bounds().Dx() != 120 || clampedImg.Bounds().Dy() != 80 {
		t.Fatalf("expected clamped 120x80 crop, got %v", clampedImg.Bounds())
	}

	// 3. Completely out-of-bounds crop must emit ControlScreenshotError.
	sess.handleControlScreenshotRequest(protocol.ControlMessage{
		Type:      protocol.ControlScreenshotRequest,
		RequestID: "req-crop-oob",
		CropX:     2500,
		CropY:     100,
		CropW:     100,
		CropH:     100,
	})
	select {
	case cm := <-recvCh:
		if cm.Type != protocol.ControlScreenshotError || cm.RequestID != "req-crop-oob" {
			t.Fatalf("expected ControlScreenshotError for out-of-bounds crop, got %+v", cm)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for out-of-bounds crop error")
	}

	// 4. Verify MCP audit log captured screenshot entries for MCP controller.
	sess.auditMu.Lock()
	auditCount := len(sess.auditEvents)
	var hasMCPKind bool
	for _, ev := range sess.auditEvents {
		if ev.Kind == "mcp" && strings.Contains(ev.Summary, "MCP") {
			hasMCPKind = true
		}
	}
	sess.auditMu.Unlock()
	if auditCount == 0 || !hasMCPKind {
		t.Fatalf("expected MCP audit event on screenshot, got %d events (%+v)", auditCount, sess.auditEvents)
	}
}
