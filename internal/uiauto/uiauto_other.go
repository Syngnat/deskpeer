//go:build !windows && !darwin && !linux

package uiauto

import (
	"context"

	"syngnat.top/deskpeer/internal/protocol"
)

func listWindowsOS(_ context.Context) ([]protocol.UIWindowInfo, error) {
	return nil, ErrUnsupported
}

func focusWindowOS(_ context.Context, _, _ string) (protocol.UIWindowInfo, error) {
	return protocol.UIWindowInfo{}, ErrUnsupported
}

func inspectTreeOS(_ context.Context, _ TreeOptions) ([]protocol.UITreeNode, error) {
	return nil, ErrUnsupported
}

func cursorPositionOS() (int, int, bool) {
	return 0, 0, false
}
