//go:build !linux && !darwin

package agentapp

import (
	"bufio"
	"io"
	"strings"
)

func readPasswordPrompt(_ io.Reader, reader *bufio.Reader, _ io.Writer) (string, error) {
	line, err := reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}
