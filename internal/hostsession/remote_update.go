package hostsession

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	desktopUpdaterStaleAfter = 25 * time.Second
	remoteUpdateCmdMaxAge    = 120 * time.Second
)

// DesktopUpdaterState is heartbeated by the running DeskPeer desktop app so the
// local deskpeer-agent knows whether the desktop UI can execute mygo.Updater
// on its behalf when an account owner triggers a remote host update.
type DesktopUpdaterState struct {
	Version    int    `json:"version"`
	PID        int    `json:"pid"`
	AppVersion string `json:"app_version,omitempty"`
	Enabled    bool   `json:"enabled"`
	Busy       bool   `json:"busy,omitempty"`
	UpdatedAt  int64  `json:"updated_at"`
}

func (s DesktopUpdaterState) Live(now time.Time) bool {
	if s.PID <= 0 || s.UpdatedAt <= 0 {
		return false
	}
	delta := now.UTC().Sub(time.Unix(s.UpdatedAt, 0).UTC())
	return delta >= -5*time.Second && delta <= desktopUpdaterStaleAfter
}

// RemoteUpdateCommand is written by deskpeer-agent to ask the running DeskPeer
// desktop app to check, download, install, and relaunch into the latest signed update.
type RemoteUpdateCommand struct {
	Version       int    `json:"version"`
	RequestID     string `json:"request_id"`
	TargetVersion string `json:"target_version,omitempty"`
	RequestedAt   int64  `json:"requested_at"`
}

func (c RemoteUpdateCommand) Live(now time.Time) bool {
	if strings.TrimSpace(c.RequestID) == "" || c.RequestedAt <= 0 {
		return false
	}
	delta := now.UTC().Sub(time.Unix(c.RequestedAt, 0).UTC())
	return delta >= -5*time.Second && delta <= remoteUpdateCmdMaxAge
}

// RemoteUpdateStatus is written by the DeskPeer desktop app while processing a
// RemoteUpdateCommand and polled by deskpeer-agent to stream progress back over WS.
type RemoteUpdateStatus struct {
	Version        int    `json:"version"`
	RequestID      string `json:"request_id"`
	Phase          string `json:"phase"`
	CurrentVersion string `json:"current_version,omitempty"`
	TargetVersion  string `json:"target_version,omitempty"`
	Progress       int    `json:"progress,omitempty"`
	Error          string `json:"error,omitempty"`
	UpdatedAt      int64  `json:"updated_at"`
}

func DesktopUpdaterStatePath() string {
	return filepath.Join(filepath.Dir(StatePath()), "desktop-updater.json")
}

func RemoteUpdateCommandPath() string {
	return filepath.Join(filepath.Dir(StatePath()), "remote-update-command.json")
}

func RemoteUpdateStatusPath() string {
	return filepath.Join(filepath.Dir(StatePath()), "remote-update-status.json")
}

func SaveDesktopUpdaterState(path string, st DesktopUpdaterState) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("desktop updater state path is required")
	}
	st.Version = Version
	if st.UpdatedAt <= 0 {
		st.UpdatedAt = time.Now().UTC().Unix()
	}
	return writeJSON(path, ".desktop-updater-*.tmp", st)
}

func LoadDesktopUpdaterState(path string) (DesktopUpdaterState, error) {
	if strings.TrimSpace(path) == "" {
		return DesktopUpdaterState{}, errors.New("desktop updater state path is required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return DesktopUpdaterState{}, fmt.Errorf("read desktop updater state: %w", err)
	}
	var st DesktopUpdaterState
	if err := json.Unmarshal(data, &st); err != nil {
		return DesktopUpdaterState{}, fmt.Errorf("decode desktop updater state: %w", err)
	}
	return st, nil
}

func ClearDesktopUpdaterState(path string) error {
	return removeIfPresent(path)
}

func SaveRemoteUpdateCommand(path string, cmd RemoteUpdateCommand) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("remote update command path is required")
	}
	if strings.TrimSpace(cmd.RequestID) == "" {
		return errors.New("remote update request_id is required")
	}
	cmd.Version = Version
	if cmd.RequestedAt <= 0 {
		cmd.RequestedAt = time.Now().UTC().Unix()
	}
	return writeJSON(path, ".remote-update-cmd-*.tmp", cmd)
}

func LoadRemoteUpdateCommand(path string) (RemoteUpdateCommand, error) {
	if strings.TrimSpace(path) == "" {
		return RemoteUpdateCommand{}, errors.New("remote update command path is required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return RemoteUpdateCommand{}, fmt.Errorf("read remote update command: %w", err)
	}
	var cmd RemoteUpdateCommand
	if err := json.Unmarshal(data, &cmd); err != nil {
		return RemoteUpdateCommand{}, fmt.Errorf("decode remote update command: %w", err)
	}
	return cmd, nil
}

func ClearRemoteUpdateCommand(path string) error {
	return removeIfPresent(path)
}

func SaveRemoteUpdateStatus(path string, st RemoteUpdateStatus) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("remote update status path is required")
	}
	st.Version = Version
	if st.UpdatedAt <= 0 {
		st.UpdatedAt = time.Now().UTC().Unix()
	}
	return writeJSON(path, ".remote-update-status-*.tmp", st)
}

func LoadRemoteUpdateStatus(path string) (RemoteUpdateStatus, error) {
	if strings.TrimSpace(path) == "" {
		return RemoteUpdateStatus{}, errors.New("remote update status path is required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return RemoteUpdateStatus{}, fmt.Errorf("read remote update status: %w", err)
	}
	var st RemoteUpdateStatus
	if err := json.Unmarshal(data, &st); err != nil {
		return RemoteUpdateStatus{}, fmt.Errorf("decode remote update status: %w", err)
	}
	return st, nil
}

func ClearRemoteUpdateStatus(path string) error {
	return removeIfPresent(path)
}
