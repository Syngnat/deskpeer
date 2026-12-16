//go:build !windows

package agentapp

import (
	"context"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/media"
)

func supportsNativeGDICaptureFallback() bool {
	return false
}

func openNativeGDIVideoCaptureSource(_ context.Context, _ capture.Monitor, _, _, _ int, _, _ bool) (nativeVideoCaptureSource, error) {
	return nil, media.ErrNativeUnavailable
}
