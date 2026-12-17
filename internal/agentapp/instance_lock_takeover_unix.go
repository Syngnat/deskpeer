//go:build !windows

package agentapp

import (
	"bytes"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"syngnat.top/deskpeer/internal/autostart"
)

func verifyAgentProcess(pid int) bool {
	if pid <= 0 {
		return false
	}
	if runtime.GOOS == "linux" {
		if raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline"); err == nil && len(raw) > 0 {
			return matchesUnixAgentProcCmdline(raw)
		}
	}
	out, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "args=").Output()
	if err != nil {
		return false
	}
	return matchesUnixAgentPSLine(string(out))
}

func matchesUnixAgentProcCmdline(raw []byte) bool {
	parts := bytes.Split(raw, []byte{0})
	argv := make([]string, 0, len(parts))
	for _, p := range parts {
		if len(p) == 0 {
			continue
		}
		argv = append(argv, string(p))
	}
	return autostart.MatchesAgentProcessArgv(argv)
}

func matchesUnixAgentPSLine(out string) bool {
	return autostart.MatchesAgentProcessCommandLine(strings.TrimSpace(out))
}

func terminateAgentProcess(pid int, force bool) error {
	if pid <= 0 {
		return nil
	}
	sig := syscall.SIGTERM
	if force {
		sig = syscall.SIGKILL
	}
	return syscall.Kill(pid, sig)
}
