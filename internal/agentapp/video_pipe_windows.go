//go:build windows

package agentapp

import (
	"os"

	"golang.org/x/sys/windows"
)

// rawEncoderPipeBufferBytes sets a 16 MiB Windows pipe buffer for raw NV12/BGRA
// FFmpeg stdin streams instead of Go os.Pipe()'s 4 KiB default, allowing even
// 4K NV12 (12.44 MB) and 2K BGRA (14.75 MB) frames to complete in a single
// non-blocking WriteFile call without stalling the capture/pipe writer thread.
const rawEncoderPipeBufferBytes = 16 * 1024 * 1024

func newRawEncoderStdinPipe() (*os.File, *os.File, error) {
	var rHandle, wHandle windows.Handle
	if err := windows.CreatePipe(&rHandle, &wHandle, nil, rawEncoderPipeBufferBytes); err != nil {
		return nil, nil, err
	}
	return os.NewFile(uintptr(rHandle), "|0"), os.NewFile(uintptr(wHandle), "|1"), nil
}
