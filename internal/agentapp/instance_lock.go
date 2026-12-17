package agentapp

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const agentExitAlreadyRunning = 3

const (
	replaceLockModeNone  = ""
	replaceLockModeStale = "stale"
	replaceLockModeForce = "force"
)

var errAgentAlreadyRunning = errors.New("deskpeer-agent is already running for this identity")

var (
	verifyAgentProcessFn    = verifyAgentProcess
	terminateAgentProcessFn = terminateAgentProcess
	parentProcessAliveFn    = parentProcessAlive
)

type instanceLockMeta struct {
	PID       int    `json:"pid"`
	ParentPID int    `json:"parent_pid,omitempty"`
	Exe       string `json:"exe,omitempty"`
	MTimeNS   int64  `json:"mtime_ns,omitempty"`
	Size      int64  `json:"size,omitempty"`
	ShareOnly bool   `json:"share_only,omitempty"`
	IsSystem  bool   `json:"is_system,omitempty"`
	ServerURL string `json:"server_url,omitempty"`
}

func normalizedAgentServerURL() string {
	return resolveAgentServerURL(os.Getenv("DESKPEER_URL"))
}

func instanceLockPath(identityFilePath string) string {
	trimmed := strings.TrimSpace(identityFilePath)
	if trimmed == "" {
		trimmed = "identity.json"
	}
	base := filepath.Base(trimmed)
	if base == "agent-identity.json" || base == "managed-agent-identity.json" {
		return filepath.Join(filepath.Dir(trimmed), "deskpeer-agent.lock")
	}
	return trimmed + ".lock"
}

func instanceLockMetaPath(lockPath string) string {
	return lockPath + ".meta"
}

func currentExecutableMeta() instanceLockMeta {
	meta := instanceLockMeta{
		PID:       os.Getpid(),
		ShareOnly: envFlag("DESKPEER_SHARE_ONLY"),
		IsSystem:  agentIsRunningAsSystemFn(),
		ServerURL: normalizedAgentServerURL(),
	}
	if rawParent := strings.TrimSpace(os.Getenv("DESKPEER_PARENT_PID")); rawParent != "" {
		if ppid, err := strconv.Atoi(rawParent); err == nil && ppid > 0 && ppid != meta.PID {
			meta.ParentPID = ppid
		}
	}
	exe, err := os.Executable()
	if err != nil || strings.TrimSpace(exe) == "" {
		return meta
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil && resolved != "" {
		exe = resolved
	}
	meta.Exe = exe
	if info, err := os.Stat(exe); err == nil {
		meta.MTimeNS = info.ModTime().UnixNano()
		meta.Size = info.Size()
	}
	return meta
}

func readInstanceLockMeta(lockPath string) instanceLockMeta {
	if data, err := os.ReadFile(instanceLockMetaPath(lockPath)); err == nil {
		var meta instanceLockMeta
		if json.Unmarshal(data, &meta) == nil && meta.PID > 0 {
			return meta
		}
	}
	raw, err := os.ReadFile(lockPath)
	if err != nil {
		return instanceLockMeta{}
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 0 {
		return instanceLockMeta{}
	}
	return instanceLockMeta{PID: pid}
}

func shouldReplaceLockHolder(mode string, holder, self instanceLockMeta) bool {
	if holder.PID <= 0 || holder.PID == self.PID {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case replaceLockModeForce:
		if !self.IsSystem && holder.IsSystem && !holder.ShareOnly {
			// Never let a non-system user-mode agent (such as sign-in, mygo dev,
			// or a secondary DeskPeer binary) preempt a live signed-in LocalSystem
			// DeskPeerService agent via cooperative .yield or TerminateProcess.
			// Explicit service uninstall stops DeskPeerService before spawning a
			// user-mode agent, and signed-out ShareOnly service holders can still
			// be replaced.
			return false
		}
		return true
	case replaceLockModeStale:
		if self.ShareOnly && !holder.ShareOnly {
			// Never let an anonymous share-only agent preempt a live signed-in
			// account agent. Only take over if its parent DeskPeer process is dead.
			return holder.ParentPID > 0 && holder.ParentPID != self.ParentPID && !parentProcessAliveFn(holder.ParentPID)
		}
		if self.IsSystem && !self.ShareOnly && !holder.IsSystem {
			// A signed-in LocalSystem service agent must always reclaim the lock
			// from a non-system user-mode fallback agent so lock-screen/UAC/SAS work.
			return true
		}
		if !self.IsSystem && holder.IsSystem && !holder.ShareOnly {
			// Never let a user-mode agent preempt a live signed-in LocalSystem service agent.
			return false
		}
		if holder.ShareOnly && !self.ShareOnly {
			return true
		}
		if self.ServerURL != "" && holder.ServerURL != self.ServerURL {
			return true
		}
		if holder.ParentPID > 0 && holder.ParentPID != self.ParentPID && !parentProcessAliveFn(holder.ParentPID) {
			return true
		}
		return holder.Exe == "" || holder.Exe != self.Exe || holder.MTimeNS != self.MTimeNS || holder.Size != self.Size
	default:
		return false
	}
}

// probeInstanceLock performs a non-destructive check of lockPath before the
// agent makes any HTTP auth/refresh requests. If another process holds the lock
// and replacement is not eligible under mode, it returns errAgentAlreadyRunning
// immediately without touching the lock holder or burning rotating refresh tokens.
func probeInstanceLock(lockPath, mode string, self instanceLockMeta) error {
	file, err := os.OpenFile(lockPath, os.O_RDWR, 0o600)
	if err != nil {
		return nil
	}
	defer file.Close()
	if err := lockInstanceFile(file); err != nil {
		if errors.Is(err, errAgentAlreadyRunning) {
			holder := readInstanceLockMeta(lockPath)
			if !shouldReplaceLockHolder(mode, holder, self) {
				return errAgentAlreadyRunning
			}
		}
		return nil
	}
	_ = unlockInstanceFile(file)
	return nil
}

// acquireInstanceLock takes a non-blocking exclusive OS lock alongside identityFilePath
// so duplicate agent processes sharing the same device identity cannot kick each other
// off the signaling server in a loop.
func acquireInstanceLock(identityFilePath string) (func(), error) {
	return acquireInstanceLockWithLogger(identityFilePath, nil)
}

func acquireInstanceLockWithLogger(identityFilePath string, logger *slog.Logger) (func(), error) {
	mode := strings.ToLower(strings.TrimSpace(os.Getenv("DESKPEER_REPLACE_LOCK_MODE")))
	return acquireInstanceLockWithMode(identityFilePath, mode, logger)
}

func acquireInstanceLockWithMode(identityFilePath, mode string, logger *slog.Logger) (func(), error) {
	lockPath := instanceLockPath(identityFilePath)
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil {
		return nil, fmt.Errorf("create lock directory: %w", err)
	}
	file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open instance lock: %w", err)
	}
	self := currentExecutableMeta()
	if err := lockInstanceFile(file); err != nil {
		if !errors.Is(err, errAgentAlreadyRunning) {
			_ = file.Close()
			return nil, fmt.Errorf("lock instance file: %w", err)
		}
		replaced := tryReplaceLockHolder(file, lockPath, mode, self, logger)
		if !replaced {
			_ = file.Close()
			return nil, errAgentAlreadyRunning
		}
	}
	writeInstanceLockState(file, lockPath, self)
	return func() {
		_ = os.Remove(instanceLockMetaPath(lockPath))
		_ = unlockInstanceFile(file)
		_ = file.Close()
	}, nil
}

func tryReplaceLockHolder(file *os.File, lockPath, mode string, self instanceLockMeta, logger *slog.Logger) bool {
	normalizedMode := strings.ToLower(strings.TrimSpace(mode))
	if normalizedMode != replaceLockModeStale && normalizedMode != replaceLockModeForce {
		return false
	}
	holder := readInstanceLockMeta(lockPath)
	if !shouldReplaceLockHolder(normalizedMode, holder, self) {
		return false
	}
	// Write the cooperative .yield notice and poll for release BEFORE querying
	// verifyAgentProcessFn(holder.PID). Across privilege boundaries (for example
	// a non-elevated user-mode agent replacing a LocalSystem share-only holder),
	// OpenProcess returns ERROR_ACCESS_DENIED so verifyAgentProcessFn is false,
	// yet the cooperative .yield handoff still succeeds cleanly.
	writeInstanceLockYield(lockPath, holder.PID)
	defer clearInstanceLockYield(lockPath)

	deadline := time.Now().Add(2 * time.Second)
	coopUntil := time.Now().Add(400 * time.Millisecond)
	killAt := time.Now().Add(1200 * time.Millisecond)
	checkedVerify := false
	verified := false
	forced := false
	for time.Now().Before(deadline) {
		if err := lockInstanceFile(file); err == nil {
			if logger != nil {
				logger.Info("replaced previous deskpeer-agent holding identity lock", "mode", normalizedMode, "old_pid", holder.PID, "old_exe", holder.Exe)
			}
			return true
		}
		now := time.Now()
		if !checkedVerify && !now.Before(coopUntil) {
			checkedVerify = true
			verified = verifyAgentProcessFn(holder.PID)
			if verified {
				_ = terminateAgentProcessFn(holder.PID, false)
			}
		}
		if verified && !forced && !now.Before(killAt) {
			forced = true
			_ = terminateAgentProcessFn(holder.PID, true)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := lockInstanceFile(file); err == nil {
		if logger != nil {
			logger.Info("replaced previous deskpeer-agent holding identity lock", "mode", normalizedMode, "old_pid", holder.PID, "old_exe", holder.Exe)
		}
		return true
	}
	return false
}

func writeInstanceLockState(file *os.File, lockPath string, self instanceLockMeta) {
	_ = file.Truncate(0)
	_, _ = file.Seek(0, 0)
	_, _ = file.WriteString(strconv.Itoa(self.PID) + "\n")
	if data, err := json.Marshal(self); err == nil {
		_ = os.WriteFile(instanceLockMetaPath(lockPath), data, 0o600)
	}
}
