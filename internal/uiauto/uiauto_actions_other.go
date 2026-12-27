//go:build !windows && !darwin && !linux

package uiauto

import (
	"context"
	"image"

	"syngnat.top/deskpeer/internal/protocol"
)

func activeForegroundWindowOS(_ context.Context) (protocol.UIWindowInfo, bool) {
	return protocol.UIWindowInfo{}, false
}

func moveWindowToMonitorOS(_ context.Context, _, _ string, _ image.Rectangle) (protocol.UIWindowInfo, error) {
	return protocol.UIWindowInfo{}, ErrUnsupported
}

func performUIActionOS(_ context.Context, _ ActionOptions) (protocol.UIActionResult, error) {
	return protocol.UIActionResult{}, ErrUnsupported
}
