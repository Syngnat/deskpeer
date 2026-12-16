//go:build linux

package agentapp

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

func readPasswordPrompt(stdin io.Reader, reader *bufio.Reader, stderr io.Writer) (string, error) {
	f, ok := stdin.(*os.File)
	if ok {
		fd := int(f.Fd())
		if oldState, err := unix.IoctlGetTermios(fd, unix.TCGETS); err == nil {
			noEcho := *oldState
			noEcho.Lflag &^= unix.ECHO
			noEcho.Lflag |= unix.ICANON | unix.ISIG
			noEcho.Iflag |= unix.ICRNL
			if setErr := unix.IoctlSetTermios(fd, unix.TCSETS, &noEcho); setErr == nil {
				defer func() {
					_ = unix.IoctlSetTermios(fd, unix.TCSETS, oldState)
					fmt.Fprintln(stderr)
				}()
			}
		}
	}
	line, err := reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}
