//go:build !windows

package main

import (
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"syngnat.top/deskpeer/internal/autostart"
)

const (
	managedAgentTermGrace = 500 * time.Millisecond
	managedAgentKillWait  = 500 * time.Millisecond
)

type managedProcessGuard struct {
	mu           sync.Mutex
	pid          int
	closed       bool
	terminated   bool
	terminatedAt time.Time
}

func configureManagedAgentProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
	}
}

func attachManagedAgentProcess(cmd *exec.Cmd) *managedProcessGuard {
	if cmd == nil || cmd.Process == nil {
		return &managedProcessGuard{closed: true}
	}
	return &managedProcessGuard{pid: cmd.Process.Pid}
}

func processGroupAlive(pgid int) bool {
	if pgid <= 0 {
		return false
	}
	err := syscall.Kill(-pgid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func (g *managedProcessGuard) Close() {
	if g == nil {
		return
	}
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return
	}
	pid := g.pid
	terminated := g.terminated
	terminatedAt := g.terminatedAt
	g.closed = true
	g.mu.Unlock()

	if !processGroupAlive(pid) {
		return
	}
	// The direct managed agent exited, but descendant processes (such as ffmpeg)
	// are still alive in its process group. Wait out the remaining SIGTERM grace
	// period and then SIGKILL the process group before signalling done.
	if !terminated {
		_ = syscall.Kill(-pid, syscall.SIGTERM)
		terminatedAt = time.Now()
	}
	graceDeadline := terminatedAt.Add(managedAgentTermGrace)
	for time.Now().Before(graceDeadline) && processGroupAlive(pid) {
		time.Sleep(20 * time.Millisecond)
	}
	if !processGroupAlive(pid) {
		return
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	killDeadline := time.Now().Add(managedAgentKillWait)
	for time.Now().Before(killDeadline) && processGroupAlive(pid) {
		time.Sleep(20 * time.Millisecond)
	}
}

func (g *managedProcessGuard) Terminate(cmd *exec.Cmd, done <-chan struct{}) {
	if g == nil {
		killManagedCmdProcess(cmd)
		return
	}
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return
	}
	pid := g.pid
	g.terminated = true
	if g.terminatedAt.IsZero() {
		g.terminatedAt = time.Now()
	}
	g.mu.Unlock()

	if pid > 0 {
		// Ask the agent process group to exit gracefully first so deskpeer-agent
		// can close active sessions and restore any privacy curtain.
		if err := syscall.Kill(-pid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
			_ = syscall.Kill(pid, syscall.SIGTERM)
		}
		if done != nil {
			go func() {
				timer := time.NewTimer(managedAgentTermGrace)
				defer timer.Stop()
				select {
				case <-done:
					return
				case <-timer.C:
				}
				g.mu.Lock()
				alreadyClosed := g.closed
				g.mu.Unlock()
				if alreadyClosed {
					return
				}
				if err := syscall.Kill(-pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
					_ = syscall.Kill(pid, syscall.SIGKILL)
				}
				killManagedCmdProcess(cmd)
			}()
			return
		}
		if err := syscall.Kill(-pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	}
	killManagedCmdProcess(cmd)
}

func killManagedCmdProcess(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		log.Printf("stop managed agent: %v", err)
	}
}

func shouldStageManagedAgent() bool { return false }

func verifyOrphanManagedAgentProcess(pid int, expectedExe string) bool {
	if !orphanProcessAlive(pid) {
		return false
	}
	out, err := exec.Command("ps", "-p", strconvItoa(pid), "-o", "args=").Output()
	if err != nil {
		return false
	}
	return matchesOrphanUnixAgentCommandLine(string(out), expectedExe)
}

func matchesOrphanUnixAgentCommandLine(cmdLine, expectedExe string) bool {
	cmdLine = strings.TrimSpace(cmdLine)
	if cmdLine == "" {
		return false
	}
	if autostart.MatchesAgentProcessCommandLine(cmdLine) {
		return true
	}
	// Never match a unified DeskPeer GUI process that lacks "--agent".
	if expected := strings.TrimSpace(expectedExe); expected != "" && !autostart.IsEmbeddedAgentExecutable(expected) {
		if strings.Contains(cmdLine, expected) || strings.Contains(cmdLine, filepath.Base(expected)) {
			return true
		}
	}
	return false
}

func strconvItoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func orphanProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func terminateOrphanManagedAgentProcess(pid int) error {
	if pid <= 0 {
		return nil
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		return err
	}
	deadline := time.Now().Add(400 * time.Millisecond)
	for time.Now().Before(deadline) {
		if !orphanProcessAlive(pid) {
			return nil
		}
		time.Sleep(25 * time.Millisecond)
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}
