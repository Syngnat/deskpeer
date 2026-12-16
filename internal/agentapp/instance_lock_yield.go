package agentapp

import (
	"context"
	"encoding/json"
	"os"
	"time"
)

type instanceLockYieldNotice struct {
	TargetPID int   `json:"target_pid"`
	TSMs      int64 `json:"ts_ms"`
}

func instanceLockYieldPath(lockPath string) string {
	return lockPath + ".yield"
}

func writeInstanceLockYield(lockPath string, targetPID int) {
	if lockPath == "" || targetPID <= 0 {
		return
	}
	payload, err := json.Marshal(instanceLockYieldNotice{
		TargetPID: targetPID,
		TSMs:      time.Now().UnixMilli(),
	})
	if err != nil {
		return
	}
	_ = os.WriteFile(instanceLockYieldPath(lockPath), payload, 0o600)
}

func clearInstanceLockYield(lockPath string) {
	if lockPath == "" {
		return
	}
	_ = os.Remove(instanceLockYieldPath(lockPath))
}

func shouldWatchInstanceLockYield(isSystem bool) bool {
	// Never let a signed-in LocalSystem service agent yield to an unprivileged
	// .yield notice written in user-writable %APPDATA%\DeskPeer. Non-system
	// user-mode fallback agents DO watch .yield so DeskPeerService can cleanly
	// take over without a harsh TerminateProcess or respawn loop.
	return !isSystem
}

func shouldYieldInstanceLock(lockPath string, selfPID int) bool {
	if lockPath == "" || selfPID <= 0 {
		return false
	}
	data, err := os.ReadFile(instanceLockYieldPath(lockPath))
	if err != nil {
		return false
	}
	var notice instanceLockYieldNotice
	if err := json.Unmarshal(data, &notice); err != nil {
		return false
	}
	if notice.TargetPID != selfPID {
		return false
	}
	ageMs := time.Now().UnixMilli() - notice.TSMs
	return ageMs >= -5_000 && ageMs < 15_000
}

func sleepAgentContext(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
