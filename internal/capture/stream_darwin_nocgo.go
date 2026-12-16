//go:build darwin && !cgo

package capture

import (
	"context"
	"errors"
)

// DisplayStream is unavailable when CGO is disabled on macOS.
type DisplayStream struct {
	Width  int
	Height int
}

// StartDisplayStream reports that ScreenCaptureKit streaming requires CGO on macOS.
func StartDisplayStream(_ context.Context, _, _, _, _ int, _ bool) (*DisplayStream, error) {
	return nil, errors.New("ScreenCaptureKit stream requires CGO")
}

// StartDisplayStreamWithFormat reports that ScreenCaptureKit streaming requires CGO on macOS.
func StartDisplayStreamWithFormat(_ context.Context, _, _, _, _ int, _, _ bool) (*DisplayStream, error) {
	return nil, errors.New("ScreenCaptureKit stream requires CGO")
}

// StartDisplayStreamWithOptions reports that ScreenCaptureKit streaming requires CGO on macOS.
func StartDisplayStreamWithOptions(_ context.Context, _, _, _, _ int, _, _, _ bool) (*DisplayStream, error) {
	return nil, errors.New("ScreenCaptureKit stream requires CGO")
}

// StartDisplayStreamPlanarYUV420 reports that ScreenCaptureKit streaming requires CGO on macOS.
func StartDisplayStreamPlanarYUV420(_ context.Context, _, _, _, _ int, _ bool) (*DisplayStream, error) {
	return nil, errors.New("ScreenCaptureKit stream requires CGO")
}

// StartDisplayStreamZeroCopy reports that ScreenCaptureKit streaming requires CGO on macOS.
func StartDisplayStreamZeroCopy(_ context.Context, _, _, _, _ int, _, _ bool) (*DisplayStream, error) {
	return nil, errors.New("ScreenCaptureKit stream requires CGO")
}

// ReadFrame always returns an error when CGO is disabled.
func (s *DisplayStream) ReadFrame(_ []byte, _ int) (bool, error) {
	return false, errors.New("ScreenCaptureKit stream requires CGO")
}

// ReadPixelBuffer always returns an error when CGO is disabled.
func (s *DisplayStream) ReadPixelBuffer(_ int) (uintptr, bool, int, int, bool, error) {
	return 0, false, 0, 0, false, errors.New("ScreenCaptureKit stream requires CGO")
}

// ReleaseCVPixelBuffer is a no-op when CGO is disabled.
func ReleaseCVPixelBuffer(_ uintptr) {}

// CopyCVPixelBufferPlanes returns false when CGO is disabled.
func CopyCVPixelBufferPlanes(_ uintptr, _, _ int, _ []byte) (bool, bool) {
	return false, false
}

// FrameSize returns 0 when CGO is disabled.
func (s *DisplayStream) FrameSize() int { return 0 }

// Close is a no-op when CGO is disabled.
func (s *DisplayStream) Close() error { return nil }
