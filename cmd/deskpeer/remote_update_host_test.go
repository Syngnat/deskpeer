package main

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestDesktopRemoteHostUpdateExecutesInstallAndWritesStatuses(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DESKPEER_HOST_SESSION_PATH", filepath.Join(dir, "host-session.json"))

	var restarted atomic.Bool
	a := &app{
		remoteHostCheckFn: func(ctx context.Context) (*mygo.Update, error) {
			return &mygo.Update{Version: "0.1.19"}, nil
		},
		remoteHostRestartFn: func() {
			restarted.Store(true)
		},
	}
	a.updates.dispatchUI = func(fn func()) { fn() }
	a.updates.installRelease = func(ctx context.Context, rel *mygo.Update, onProgress func(downloaded, total int64)) error {
		onProgress(50, 100)
		onProgress(100, 100)
		return nil
	}

	a.publishDesktopUpdaterState()
	upState, err := hostsession.LoadDesktopUpdaterState(hostsession.DesktopUpdaterStatePath())
	if err != nil || !upState.Enabled || !upState.Live(time.Now()) {
		t.Fatalf("unexpected desktop updater state: %+v, err=%v", upState, err)
	}

	if err := hostsession.SaveRemoteUpdateCommand(hostsession.RemoteUpdateCommandPath(), hostsession.RemoteUpdateCommand{
		RequestID:     "req-host-1",
		TargetVersion: "0.1.19",
		RequestedAt:   time.Now().UTC().Unix(),
	}); err != nil {
		t.Fatal(err)
	}

	a.pollRemoteHostUpdateCommand()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if restarted.Load() && !a.remoteHostUpdateBusy.Load() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !restarted.Load() || a.remoteHostUpdateBusy.Load() {
		t.Fatalf("expected remote host update to invoke restart callback and finish cleanly (restarted=%v busy=%v)", restarted.Load(), a.remoteHostUpdateBusy.Load())
	}
	st, err := hostsession.LoadRemoteUpdateStatus(hostsession.RemoteUpdateStatusPath())
	if err != nil {
		t.Fatalf("LoadRemoteUpdateStatus: %v", err)
	}
	if st.RequestID != "req-host-1" || st.Phase != protocol.RemoteUpdatePhaseRestarting || st.TargetVersion != "0.1.19" {
		t.Fatalf("unexpected final status: %+v", st)
	}
}
