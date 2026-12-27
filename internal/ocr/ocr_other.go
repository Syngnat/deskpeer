//go:build !windows && !darwin && !linux

package ocr

import (
	"context"
	"image"

	"syngnat.top/deskpeer/internal/protocol"
)

func recognizeImageOS(_ context.Context, _ image.Image, _ Options) ([]protocol.OCRTextBlock, error) {
	return nil, ErrUnsupported
}
