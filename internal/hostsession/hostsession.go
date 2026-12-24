package hostsession

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/winlock"
)

var commandSeq atomic.Uint64

const (
	Version                 = 1
	ActionDisconnect        = "disconnect"
	ActionSendFile          = "send_file"
	ActionPauseInput        = "pause_input"
	ActionResumeInput       = "resume_input"
	ActionUpdatePermissions = "update_permissions"
	ActionSetPrivacyCurtain = "set_privacy_curtain"
	ActionSetLocalPriority  = "set_local_priority"
	ActionAllow             = "allow"
	ActionReject            = "reject"
	staleAfter              = 10 * time.Second
)

type AuditEvent struct {
	Timestamp int64  `json:"timestamp"`
	Kind      string `json:"kind"`
	Summary   string `json:"summary"`
}

type ReceivedFile struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Path       string `json:"path"`
	Size       int64  `json:"size"`
	ReceivedAt int64  `json:"received_at"`
}

// State is the local, user-owned view of an active incoming session. It never
// contains screen, input, clipboard, or credential data.
type State struct {
	Version               int                  `json:"version"`
	Active                bool                 `json:"active"`
	SessionID             string               `json:"session_id,omitempty"`
	SessionKind           string               `json:"session_kind,omitempty"`
	ControllerID          string               `json:"controller_id,omitempty"`
	ControllerName        string               `json:"controller_name,omitempty"`
	ControllerEmail       string               `json:"controller_email,omitempty"`
	ControllerOS          string               `json:"controller_os,omitempty"`
	ControllerFingerprint string               `json:"controller_fingerprint,omitempty"`
	RemoteAddr            string               `json:"remote_addr,omitempty"`
	Transport             string               `json:"transport,omitempty"`
	Paused                bool                 `json:"paused,omitempty"`
	PrivacyCurtain        bool                 `json:"privacy_curtain,omitempty"`
	LocalInputPriority    bool                 `json:"local_input_priority,omitempty"`
	Permissions           protocol.Permissions `json:"permissions,omitempty"`
	BitrateMbps           float64              `json:"bitrate_mbps,omitempty"`
	RTTMs                 float64              `json:"rtt_ms,omitempty"`
	AuditEvents           []AuditEvent         `json:"audit_events,omitempty"`
	LastReceivedFile      *ReceivedFile        `json:"last_received_file,omitempty"`
	StartedAt             int64                `json:"started_at,omitempty"`
	UpdatedAt             int64                `json:"updated_at,omitempty"`
}

func (s State) Live(now time.Time) bool {
	if !s.Active || strings.TrimSpace(s.SessionID) == "" || s.UpdatedAt <= 0 {
		return false
	}
	updated := time.Unix(s.UpdatedAt, 0).UTC()
	delta := now.UTC().Sub(updated)
	return delta >= -5*time.Second && delta <= staleAfter
}

func (s State) IsAgentCLI() bool {
	return protocol.NormalizeSessionKind(s.SessionKind) == protocol.SessionKindAgent
}

func (s State) IsShell() bool {
	return protocol.NormalizeSessionKind(s.SessionKind) == protocol.SessionKindShell
}

func (s State) IsFiles() bool {
	return protocol.NormalizeSessionKind(s.SessionKind) == protocol.SessionKindFiles
}

func (s State) IsPortForward() bool {
	return protocol.NormalizeSessionKind(s.SessionKind) == protocol.SessionKindPortForward
}

type ApprovalState struct {
	Version               int                  `json:"version"`
	RequestKind           string               `json:"request_kind,omitempty"`
	SessionID             string               `json:"session_id,omitempty"`
	SessionKind           string               `json:"session_kind,omitempty"`
	ControllerID          string               `json:"controller_id,omitempty"`
	ControllerName        string               `json:"controller_name,omitempty"`
	ControllerEmail       string               `json:"controller_email,omitempty"`
	ControllerOS          string               `json:"controller_os,omitempty"`
	ControllerFingerprint string               `json:"controller_fingerprint,omitempty"`
	TransportHint         string               `json:"transport_hint,omitempty"`
	TargetID              string               `json:"target_id,omitempty"`
	Note                  string               `json:"note,omitempty"`
	Permissions           protocol.Permissions `json:"permissions,omitempty"`
	RequestedAt           int64                `json:"requested_at,omitempty"`
	ExpiresAt             int64                `json:"expires_at,omitempty"`
}

func (s ApprovalState) IsDeviceGrant() bool {
	return strings.EqualFold(strings.TrimSpace(s.RequestKind), "device_grant")
}

func (s ApprovalState) Live(now time.Time) bool {
	if strings.TrimSpace(s.SessionID) == "" {
		return false
	}
	if s.ExpiresAt <= 0 {
		return true
	}
	return now.UTC().Before(time.Unix(s.ExpiresAt, 0).UTC())
}

func (s ApprovalState) IsAgentCLI() bool {
	return protocol.NormalizeSessionKind(s.SessionKind) == protocol.SessionKindAgent
}

func (s ApprovalState) IsShell() bool {
	return protocol.NormalizeSessionKind(s.SessionKind) == protocol.SessionKindShell
}

func (s ApprovalState) IsFiles() bool {
	return protocol.NormalizeSessionKind(s.SessionKind) == protocol.SessionKindFiles
}

func (s ApprovalState) IsPortForward() bool {
	return protocol.NormalizeSessionKind(s.SessionKind) == protocol.SessionKindPortForward
}

func (s ApprovalState) Remaining(now time.Time) time.Duration {
	if s.ExpiresAt <= 0 {
		return 0
	}
	remaining := time.Unix(s.ExpiresAt, 0).Sub(now)
	if remaining < 0 {
		return 0
	}
	return remaining
}

type ApprovalCommand struct {
	Version         int                  `json:"version"`
	SessionID       string               `json:"session_id"`
	Action          string               `json:"action"`
	Permissions     protocol.Permissions `json:"permissions,omitempty"`
	TrustController bool                 `json:"trust_controller,omitempty"`
	GrantMode       string               `json:"grant_mode,omitempty"`
	RequestedAt     int64                `json:"requested_at"`
}

// Command asks the local Agent to update or end one exact session.
type Command struct {
	Version     int                   `json:"version"`
	SessionID   string                `json:"session_id"`
	Action      string                `json:"action"`
	Path        string                `json:"path,omitempty"`
	Permissions *protocol.Permissions `json:"permissions,omitempty"`
	Enabled     *bool                 `json:"enabled,omitempty"`
	RequestedAt int64                 `json:"requested_at"`
}

func StatePath() string {
	if path := strings.TrimSpace(os.Getenv("DESKPEER_HOST_SESSION_PATH")); path != "" {
		if absolute, err := filepath.Abs(path); err == nil {
			return absolute
		}
		return path
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "DeskPeer", "host-session.json")
}

func CommandPath() string {
	if path := strings.TrimSpace(os.Getenv("DESKPEER_HOST_SESSION_COMMAND_PATH")); path != "" {
		if absolute, err := filepath.Abs(path); err == nil {
			return absolute
		}
		return path
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "DeskPeer", "host-session-command.json")
}

func ApprovalStatePath() string {
	if path := strings.TrimSpace(os.Getenv("DESKPEER_HOST_APPROVAL_PATH")); path != "" {
		if absolute, err := filepath.Abs(path); err == nil {
			return absolute
		}
		return path
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "DeskPeer", "host-approval.json")
}

func ApprovalCommandPath() string {
	if path := strings.TrimSpace(os.Getenv("DESKPEER_HOST_APPROVAL_COMMAND_PATH")); path != "" {
		if absolute, err := filepath.Abs(path); err == nil {
			return absolute
		}
		return path
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "DeskPeer", "host-approval-command.json")
}

func SaveState(path string, state State) error {
	if path == "" {
		return errors.New("host session state path is required")
	}
	state.Version = Version
	return writeJSON(path, ".host-session-*.tmp", state)
}

func LoadState(path string) (State, error) {
	if path == "" {
		return State{}, errors.New("host session state path is required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return State{}, fmt.Errorf("read host session state: %w", err)
	}
	var state State
	if err := json.Unmarshal(data, &state); err != nil {
		return State{}, fmt.Errorf("decode host session state: %w", err)
	}
	return state, nil
}

func ClearState(path string) error {
	return removeIfPresent(path)
}

func RequestDisconnect(path, sessionID string) error {
	if path == "" {
		return errors.New("host session command path is required")
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return errors.New("host session id is required")
	}
	command := Command{
		Version:     Version,
		SessionID:   sessionID,
		Action:      ActionDisconnect,
		RequestedAt: time.Now().UTC().Unix(),
	}
	return writeJSON(path, ".host-session-command-*.tmp", command)
}

func RequestSendFile(path, sessionID, filePath string) error {
	if path == "" {
		return errors.New("host session command path is required")
	}
	sessionID = strings.TrimSpace(sessionID)
	filePath = strings.TrimSpace(filePath)
	if sessionID == "" {
		return errors.New("host session id is required")
	}
	if filePath == "" {
		return errors.New("file path is required")
	}
	absolute, err := filepath.Abs(filePath)
	if err != nil {
		return err
	}
	command := Command{
		Version:     Version,
		SessionID:   sessionID,
		Action:      ActionSendFile,
		Path:        absolute,
		RequestedAt: time.Now().UTC().Unix(),
	}
	return writeJSON(path, ".host-session-command-*.tmp", command)
}

func LoadCommand(path string) (Command, error) {
	if path == "" {
		return Command{}, errors.New("host session command path is required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Command{}, fmt.Errorf("read host session command: %w", err)
	}
	var command Command
	if err := json.Unmarshal(data, &command); err != nil {
		return Command{}, fmt.Errorf("decode host session command: %w", err)
	}
	return command, nil
}

func ClearCommand(path string) error {
	return removeIfPresent(path)
}

type QueuedCommand struct {
	Path    string
	Command Command
}

func CommandQueueDir(commandPath string) string {
	if strings.TrimSpace(commandPath) == "" {
		commandPath = CommandPath()
	}
	return filepath.Join(filepath.Dir(commandPath), "host-session-commands")
}

func EnqueueDisconnect(commandDir, sessionID string) error {
	if strings.TrimSpace(commandDir) == "" {
		return errors.New("host session command directory is required")
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return errors.New("host session id is required")
	}
	return enqueueCommand(commandDir, Command{
		Version:     Version,
		SessionID:   sessionID,
		Action:      ActionDisconnect,
		RequestedAt: time.Now().UTC().Unix(),
	})
}

func EnqueueSendFile(commandDir, sessionID, filePath string) error {
	if strings.TrimSpace(commandDir) == "" {
		return errors.New("host session command directory is required")
	}
	sessionID = strings.TrimSpace(sessionID)
	filePath = strings.TrimSpace(filePath)
	if sessionID == "" {
		return errors.New("host session id is required")
	}
	if filePath == "" {
		return errors.New("file path is required")
	}
	absolute, err := filepath.Abs(filePath)
	if err != nil {
		return err
	}
	return enqueueCommand(commandDir, Command{
		Version:     Version,
		SessionID:   sessionID,
		Action:      ActionSendFile,
		Path:        absolute,
		RequestedAt: time.Now().UTC().Unix(),
	})
}

func EnqueuePauseInput(commandDir, sessionID string, paused bool) error {
	action := ActionResumeInput
	if paused {
		action = ActionPauseInput
	}
	return EnqueueSessionToggle(commandDir, sessionID, action, paused)
}

func EnqueueSetPrivacyCurtain(commandDir, sessionID string, enabled bool) error {
	return EnqueueSessionToggle(commandDir, sessionID, ActionSetPrivacyCurtain, enabled)
}

func EnqueueSetLocalPriority(commandDir, sessionID string, enabled bool) error {
	return EnqueueSessionToggle(commandDir, sessionID, ActionSetLocalPriority, enabled)
}

func EnqueueSessionToggle(commandDir, sessionID, action string, enabled bool) error {
	if strings.TrimSpace(commandDir) == "" {
		return errors.New("host session command directory is required")
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return errors.New("host session id is required")
	}
	val := enabled
	return enqueueCommand(commandDir, Command{
		Version:     Version,
		SessionID:   sessionID,
		Action:      action,
		Enabled:     &val,
		RequestedAt: time.Now().UTC().Unix(),
	})
}

func EnqueueUpdatePermissions(commandDir, sessionID string, perms protocol.Permissions) error {
	if strings.TrimSpace(commandDir) == "" {
		return errors.New("host session command directory is required")
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return errors.New("host session id is required")
	}
	normalized := perms.Normalized()
	normalized.Screen = true
	return enqueueCommand(commandDir, Command{
		Version:     Version,
		SessionID:   sessionID,
		Action:      ActionUpdatePermissions,
		Permissions: &normalized,
		RequestedAt: time.Now().UTC().Unix(),
	})
}

func enqueueCommand(commandDir string, command Command) error {
	command.Version = Version
	name := fmt.Sprintf("%020d-%06d.json", time.Now().UTC().UnixNano(), commandSeq.Add(1))
	return writeJSON(filepath.Join(commandDir, name), ".host-cmd-*.tmp", command)
}

func LoadQueuedCommands(commandDir string) ([]QueuedCommand, error) {
	if strings.TrimSpace(commandDir) == "" {
		return nil, errors.New("host session command directory is required")
	}
	entries, err := os.ReadDir(commandDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read host command directory: %w", err)
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".json") {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	commands := make([]QueuedCommand, 0, len(names))
	for _, name := range names {
		fullPath := filepath.Join(commandDir, name)
		cmd, err := LoadCommand(fullPath)
		if err != nil {
			// Discard malformed command files so the agent poll loop does not re-parse them indefinitely.
			if !errors.Is(err, os.ErrNotExist) {
				var synErr *json.SyntaxError
				var typeErr *json.UnmarshalTypeError
				if errors.As(err, &synErr) || errors.As(err, &typeErr) {
					_ = removeIfPresent(fullPath)
				}
			}
			continue
		}
		commands = append(commands, QueuedCommand{Path: fullPath, Command: cmd})
	}
	return commands, nil
}

func RemoveQueuedCommand(path string) error {
	return removeIfPresent(path)
}

func ClearQueuedCommands(commandDir string) error {
	if strings.TrimSpace(commandDir) == "" {
		return nil
	}
	entries, err := os.ReadDir(commandDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var errs []error
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		if err := removeIfPresent(filepath.Join(commandDir, entry.Name())); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func SaveApproval(path string, state ApprovalState) error {
	if path == "" {
		return errors.New("host approval state path is required")
	}
	state.Version = Version
	return writeJSON(path, ".host-approval-*.tmp", state)
}

func LoadApproval(path string) (ApprovalState, error) {
	if path == "" {
		return ApprovalState{}, errors.New("host approval state path is required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ApprovalState{}, fmt.Errorf("read host approval state: %w", err)
	}
	var state ApprovalState
	if err := json.Unmarshal(data, &state); err != nil {
		return ApprovalState{}, fmt.Errorf("decode host approval state: %w", err)
	}
	return state, nil
}

func ClearApproval(path string) error {
	return removeIfPresent(path)
}

func ClearApprovalIfMatch(path, sessionID string) error {
	if path == "" || strings.TrimSpace(sessionID) == "" {
		return ClearApproval(path)
	}
	existing, err := LoadApproval(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return ClearApproval(path)
	}
	if existing.SessionID == "" || existing.SessionID == sessionID {
		return ClearApproval(path)
	}
	return nil
}

func RequestApprovalDecision(path, sessionID, action string) error {
	return RequestApprovalDecisionWithPermissions(path, sessionID, action, protocol.AllPermissions())
}

func RequestApprovalDecisionWithPermissions(path, sessionID, action string, permissions protocol.Permissions) error {
	return RequestApprovalDecisionFull(path, sessionID, action, permissions, false)
}

func RequestApprovalDecisionFull(path, sessionID, action string, permissions protocol.Permissions, trustController bool) error {
	if path == "" {
		return errors.New("host approval command path is required")
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return errors.New("host approval session id is required")
	}
	action = strings.TrimSpace(action)
	if action != ActionAllow && action != ActionReject {
		return errors.New("host approval action must be allow or reject")
	}
	normalized := permissions
	if normalized.AgentCLI && !normalized.Screen {
		normalized = protocol.AgentOnlyPermissions()
		trustController = false
	} else if normalized.Terminal && !normalized.Screen && !normalized.AgentCLI && !normalized.Mouse && !normalized.Keyboard && !normalized.Files {
		normalized = protocol.ShellOnlyPermissions()
		trustController = false
	} else if normalized.Files && !normalized.Screen && !normalized.AgentCLI && !normalized.Mouse && !normalized.Keyboard && !normalized.Terminal {
		normalized = protocol.FilesOnlyPermissions()
		trustController = false
	} else if normalized.PortForward && !normalized.Screen && !normalized.AgentCLI && !normalized.Mouse && !normalized.Keyboard && !normalized.Terminal && !normalized.Files {
		normalized = protocol.PortForwardOnlyPermissions()
		trustController = false
	} else {
		normalized = normalized.Normalized()
	}
	command := ApprovalCommand{
		Version:         Version,
		SessionID:       sessionID,
		Action:          action,
		Permissions:     normalized,
		TrustController: trustController,
		RequestedAt:     time.Now().UTC().Unix(),
	}
	return writeJSON(path, ".host-approval-command-*.tmp", command)
}

func RequestGrantDecision(path, requestID, action, grantMode string) error {
	if path == "" {
		return errors.New("host approval command path is required")
	}
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return errors.New("grant request id is required")
	}
	action = strings.TrimSpace(action)
	if action != ActionAllow && action != ActionReject {
		return errors.New("host approval action must be allow or reject")
	}
	command := ApprovalCommand{
		Version:     Version,
		SessionID:   requestID,
		Action:      action,
		GrantMode:   strings.TrimSpace(grantMode),
		RequestedAt: time.Now().UTC().Unix(),
	}
	return writeJSON(path, ".host-approval-command-*.tmp", command)
}

func LoadApprovalCommand(path string) (ApprovalCommand, error) {
	if path == "" {
		return ApprovalCommand{}, errors.New("host approval command path is required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ApprovalCommand{}, fmt.Errorf("read host approval command: %w", err)
	}
	var command ApprovalCommand
	if err := json.Unmarshal(data, &command); err != nil {
		return ApprovalCommand{}, fmt.Errorf("decode host approval command: %w", err)
	}
	return command, nil
}

func ClearApprovalCommand(path string) error {
	return removeIfPresent(path)
}

func removeIfPresent(path string) error {
	if path == "" {
		return errors.New("path is required")
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func writeJSON(path, pattern string, value any) error {
	return writeJSONWithOptions(path, pattern, value, false)
}

func writeJSONProtected(path, pattern string, value any) error {
	return writeJSONWithOptions(path, pattern, value, true)
}

func writeJSONWithOptions(path, pattern string, value any, rejectReparse bool) error {
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode host session file: %w", err)
	}
	if rejectReparse {
		if err := winlock.RejectReparsePointPath(path); err != nil {
			return fmt.Errorf("unsafe host session path: %w", err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create host session directory: %w", err)
	}
	if rejectReparse {
		if err := winlock.RejectReparsePointPath(path); err != nil {
			return fmt.Errorf("unsafe host session path: %w", err)
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), pattern)
	if err != nil {
		return fmt.Errorf("create host session temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod host session temp file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write host session file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync host session file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close host session file: %w", err)
	}
	if rejectReparse {
		if err := winlock.RejectReparsePointPath(path); err != nil {
			return fmt.Errorf("unsafe host session path: %w", err)
		}
	}
	var renameErr error
	for attempt := 0; attempt < 5; attempt++ {
		renameErr = os.Rename(tmpName, path)
		if renameErr == nil {
			return nil
		}
		if attempt < 4 {
			time.Sleep(25 * time.Millisecond)
		}
	}
	return fmt.Errorf("replace host session file: %w", renameErr)
}
