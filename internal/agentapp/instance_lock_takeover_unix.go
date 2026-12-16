//go:build !windows

package agentapp

import (
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

func verifyAgentProcess(pid int) bool {
	if pid <= 0 {
		return false
	}
	if runtime.GOOS == "linux" {
		if raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline"); err == nil && len(raw) > 0 {
			cmd := strings.ToLower(strings.ReplaceAll(string(raw), "\x00", " "))
			return strings.Contains(cmd, "deskpeer-agent")
		}
	}
	out, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "comm=,args=").Output()
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(string(out)), "deskpeer-agent")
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
