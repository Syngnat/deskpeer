package agentapp

import (
	"context"
	"image"
)

// warmCaptureKey identifies a reusable OS-native video capture stream cached
// on liveSession so ABR bitrate steps, PLI keyframe recoveries, and encoder
// speed step-downs reuse the live capture stream instead of paying 500-1500ms
// capture cold-start overhead on every FFmpeg restart.
type warmCaptureKey struct {
	monitorID   int
	bounds      image.Rectangle
	width       int
	height      int
	fps         int
	hideCursor  bool
	pixelFormat string
	bt601       bool
}

type videoCaptureCacheContextKey struct{}

func withVideoCaptureCache(ctx context.Context, cache *sessionVideoCaptureCache) context.Context {
	if cache == nil {
		return ctx
	}
	return context.WithValue(ctx, videoCaptureCacheContextKey{}, cache)
}

func videoCaptureCacheFromContext(ctx context.Context) *sessionVideoCaptureCache {
	if ctx == nil {
		return nil
	}
	cache, _ := ctx.Value(videoCaptureCacheContextKey{}).(*sessionVideoCaptureCache)
	return cache
}

func (s *liveSession) releaseCachedVideoCapture() {
	if s == nil {
		return
	}
	s.captureCache.Release()
}
