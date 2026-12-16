//go:build windows

package agentapp

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"

	"syngnat.top/deskpeer/internal/autostart"
	"syngnat.top/deskpeer/internal/winlock"
)

func verifyAgentProcess(pid int) bool {
	if pid <= 0 || pid == os.Getpid() {
		return false
	}
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(handle)

	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(handle, 0, &buf[0], &size); err != nil || size == 0 {
		return false
	}
	exePath := windows.UTF16ToString(buf[:size])
	base := strings.ToLower(filepath.Base(exePath))
	if strings.Contains(base, "deskpeer-agent") {
		return true
	}
	if autostart.IsEmbeddedAgentExecutable(exePath) {
		cmdLine, cerr := winlock.QueryProcessCommandLine(handle)
		return cerr == nil && winlock.IsEmbeddedAgentCommandLine(cmdLine)
	}
	return false
}

func terminateAgentProcess(pid int, _ bool) error {
	if pid <= 0 {
		return nil
	}
	handle, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	return windows.TerminateProcess(handle, 1)
}
