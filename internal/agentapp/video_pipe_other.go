//go:build !windows

package agentapp

import "os"

const rawEncoderPipeBufferBytes = 0

func newRawEncoderStdinPipe() (*os.File, *os.File, error) {
	return os.Pipe()
}
