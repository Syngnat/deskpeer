package hostsession

import (
	"path/filepath"
	"testing"
	"time"
)

func TestRemoteUpdateIPCFilesRoundTripAndLiveness(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC()

	upPath := filepath.Join(dir, "desktop-updater.json")
	if err := SaveDesktopUpdaterState(upPath, DesktopUpdaterState{
		PID:        1234,
		AppVersion: "0.1.18",
		Enabled:    true,
		UpdatedAt:  now.Unix(),
	}); err != nil {
		t.Fatalf("SaveDesktopUpdaterState: %v", err)
	}
	gotUp, err := LoadDesktopUpdaterState(upPath)
	if err != nil {
		t.Fatalf("LoadDesktopUpdaterState: %v", err)
	}
	if !gotUp.Live(now) || !gotUp.Enabled || gotUp.AppVersion != "0.1.18" {
		t.Fatalf("unexpected desktop updater state: %+v", gotUp)
	}
	if gotUp.Live(now.Add(time.Minute)) {
		t.Fatal("stale desktop updater state should not be Live")
	}

	cmdPath := filepath.Join(dir, "remote-update-command.json")
	if err := SaveRemoteUpdateCommand(cmdPath, RemoteUpdateCommand{
		RequestID:     "req-42",
		TargetVersion: "0.1.19",
		RequestedAt:   now.Unix(),
	}); err != nil {
		t.Fatalf("SaveRemoteUpdateCommand: %v", err)
	}
	gotCmd, err := LoadRemoteUpdateCommand(cmdPath)
	if err != nil {
		t.Fatalf("LoadRemoteUpdateCommand: %v", err)
	}
	if !gotCmd.Live(now) || gotCmd.RequestID != "req-42" || gotCmd.TargetVersion != "0.1.19" {
		t.Fatalf("unexpected remote update command: %+v", gotCmd)
	}

	stPath := filepath.Join(dir, "remote-update-status.json")
	if err := SaveRemoteUpdateStatus(stPath, RemoteUpdateStatus{
		RequestID:      "req-42",
		Phase:          "downloading",
		CurrentVersion: "0.1.18",
		TargetVersion:  "0.1.19",
		Progress:       55,
		UpdatedAt:      now.Unix(),
	}); err != nil {
		t.Fatalf("SaveRemoteUpdateStatus: %v", err)
	}
	gotSt, err := LoadRemoteUpdateStatus(stPath)
	if err != nil {
		t.Fatalf("LoadRemoteUpdateStatus: %v", err)
	}
	if gotSt.RequestID != "req-42" || gotSt.Phase != "downloading" || gotSt.Progress != 55 {
		t.Fatalf("unexpected remote update status: %+v", gotSt)
	}
}
