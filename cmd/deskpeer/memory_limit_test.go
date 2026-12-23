package main

import (
	"image"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/display"
	"syngnat.top/deskpeer/internal/media"
)

func TestApplyDefaultDesktopMemoryLimitRespectsExplicitEnv(t *testing.T) {
	var gotLimit int64
	applied, limit := applyDefaultDesktopMemoryLimit(
		func(string) string { return "" },
		func(v int64) int64 { gotLimit = v; return v },
	)
	if !applied || limit != defaultDesktopGoMemoryLimitBytes || gotLimit != defaultDesktopGoMemoryLimitBytes {
		t.Fatalf("default limit = (applied=%v, limit=%d, set=%d), want (true, %d, %d)",
			applied, limit, gotLimit, defaultDesktopGoMemoryLimitBytes, defaultDesktopGoMemoryLimitBytes)
	}

	gotLimit = 0
	applied, limit = applyDefaultDesktopMemoryLimit(
		func(k string) string {
			if k == "GOMEMLIMIT" {
				return "256MiB"
			}
			return ""
		},
		func(v int64) int64 { gotLimit = v; return v },
	)
	if applied || limit != 0 || gotLimit != 0 {
		t.Fatalf("explicit GOMEMLIMIT should skip default limit, got (applied=%v, limit=%d, set=%d)",
			applied, limit, gotLimit)
	}
}

func TestPopulateFrameFromDecodedSurfaceReusesVideoFreeBuffer(t *testing.T) {
	const w, h = 8, 4
	need := w * h * 4
	pooled := make([]byte, need)
	pooled[0] = 0xAA

	cs := &controllerSession{
		videoFree: make(chan []byte, 3),
	}
	cs.videoFree <- pooled

	surf := &r2FakeY444Surface{
		w:  w,
		h:  h,
		y:  make([]byte, w*h),
		uv: make([]byte, w*h*2),
	}
	df := &decodedVideoFrame{}
	if !cs.populateFrameFromDecodedSurface(df, surf) {
		t.Fatal("populateFrameFromDecodedSurface returned false for Y444")
	}
	if df.rgba == nil || len(df.buffer) != need {
		t.Fatalf("expected populated rgba and recyclable df.buffer of len %d, got rgba=%v bufLen=%d",
			need, df.rgba != nil, len(df.buffer))
	}
	if &df.rgba.Pix[0] != &pooled[0] || &df.buffer[0] != &pooled[0] {
		t.Fatal("populateFrameFromDecodedSurface did not reuse pooled videoFree slice")
	}
	// Recycling must return the buffer back to cs.videoFree, and drainVideoFree clears it.
	cs.recycleVideoBuffer(df)
	if got := len(cs.videoFree); got != 1 {
		t.Fatalf("videoFree len after recycle = %d, want 1", got)
	}
	cs.drainVideoFree()
	if got := len(cs.videoFree); got != 0 {
		t.Fatalf("videoFree len after drain = %d, want 0", got)
	}
}

type r2FakeY444Surface struct {
	r2FakeSurface
	w, h int
	y    []byte
	uv   []byte
}

func (f *r2FakeY444Surface) Size() (int, int)          { return f.w, f.h }
func (f *r2FakeY444Surface) Format() media.PixelFormat { return media.PixelFormatY444 }
func (f *r2FakeY444Surface) CPUPlanes() ([][]byte, []int, bool) {
	return [][]byte{f.y, f.uv}, []int{f.w, f.w * 2}, true
}

func TestSyncPresentedSurfaceToBitmapDoesNotRaceOrRecycleAliasedBuffer(t *testing.T) {
	const w, h = 8, 4
	cs := &controllerSession{
		bitmap:    ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, w, h))),
		videoFree: make(chan []byte, 3),
	}
	cs.activeTab.Store(true)
	cs.firstFrameReady.Store(true)
	cs.remoteVideoWidth.Store(w)
	cs.remoteVideoHeight.Store(h)

	pres := &r2FakePresenter{stats: display.PresenterStats{Backend: "metal-cametallayer"}}
	cs.presenterBridge.presenter = pres
	cs.presenterBridge.visible = true
	cs.presenterBridge.needsPresent = false

	makeFrame := func() *decodedVideoFrame {
		surf := &r2FakeY444Surface{
			w:  w,
			h:  h,
			y:  make([]byte, w*h),
			uv: make([]byte, w*h*2),
		}
		return &decodedVideoFrame{
			nativeSurface: surf,
			onRecycle:     surf.Release,
			sourceWidth:   w,
			sourceHeight:  h,
		}
	}

	cs.videoPresent.presented = makeFrame()

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 64; i++ {
			cs.syncPresentedSurfaceToBitmap()
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 64; i++ {
			_ = cs.tryPresentNativeFastPath(makeFrame(), "")
		}
	}()
	wg.Wait()

	if got := len(cs.videoFree); got != 0 {
		t.Fatalf("syncPresentedSurfaceToBitmap recycled %d bitmap-aliased buffers into videoFree, want 0", got)
	}
}
