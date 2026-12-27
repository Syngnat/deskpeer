package hostsession

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/winlock"
)

const (
	MCPAuditTimelineVersion = 1
	MaxMCPAuditEntries      = 200
)

// MCPAuditEntry records one AI MCP operation or guardrail block in the
// host-local persistent audit timeline (never storing PINs, secrets, or passwords).
type MCPAuditEntry struct {
	ID             string `json:"id,omitempty"`
	Timestamp      int64  `json:"timestamp"`
	SessionID      string `json:"session_id,omitempty"`
	ControllerName string `json:"controller_name,omitempty"`
	Kind           string `json:"kind"` // mcp | input | ui | ocr | file | shell | mobile | guardrail
	TargetApp      string `json:"target_app,omitempty"`
	Summary        string `json:"summary"`
	Blocked        bool   `json:"blocked,omitempty"`
	DurationMs     int64  `json:"duration_ms,omitempty"`
}

type mcpAuditFile struct {
	Version int             `json:"version"`
	Entries []MCPAuditEntry `json:"entries"`
}

var mcpAuditMu sync.Mutex

// MCPAuditTimelinePath returns the default per-user path for mcp-audit-timeline.json.
func MCPAuditTimelinePath() string {
	if path := strings.TrimSpace(os.Getenv("DESKPEER_MCP_AUDIT_PATH")); path != "" {
		if abs, err := filepath.Abs(path); err == nil {
			return abs
		}
		return path
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "DeskPeer", "mcp-audit-timeline.json")
}

// EffectiveMCPAuditTimelinePath redirects LocalSystem paths to the active
// console user's DeskPeer directory on Windows.
func EffectiveMCPAuditTimelinePath() string {
	configured := MCPAuditTimelinePath()
	if strings.TrimSpace(os.Getenv("DESKPEER_MCP_AUDIT_PATH")) != "" {
		return configured
	}
	if !winlock.IsRunningAsSystem() {
		return configured
	}
	home, _ := winlock.ActiveConsoleUserHomeDir()
	return resolveConsoleConfigPath(configured, home, true, "mcp-audit-timeline.json")
}

// LoadMCPAuditTimeline reads up to limit most recent entries (newest first).
func LoadMCPAuditTimeline(path string, limit int) ([]MCPAuditEntry, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("mcp audit path is required")
	}
	mcpAuditMu.Lock()
	defer mcpAuditMu.Unlock()
	entries, err := loadMCPAuditLocked(path)
	if err != nil {
		return nil, err
	}
	if limit > 0 && len(entries) > limit {
		entries = entries[:limit]
	}
	return entries, nil
}

// AppendMCPAuditEntry prepends an entry (newest first), caps the ring buffer at
// MaxMCPAuditEntries, and writes atomically with 0600 permissions.
func AppendMCPAuditEntry(path string, entry MCPAuditEntry) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("mcp audit path is required")
	}
	entry.Summary = normalizeAuditSummary(entry.Summary)
	if entry.Summary == "" {
		return nil
	}
	entry.Kind = strings.ToLower(strings.TrimSpace(entry.Kind))
	if entry.Kind == "" {
		entry.Kind = "mcp"
	}
	if entry.Timestamp <= 0 {
		entry.Timestamp = time.Now().UTC().Unix()
	}
	if entry.ID == "" {
		entry.ID = fmt.Sprintf("aud-%d-%d", entry.Timestamp, commandSeq.Add(1))
	}
	if len([]rune(entry.Summary)) > 240 {
		entry.Summary = string([]rune(entry.Summary)[:239]) + "…"
	}
	if len([]rune(entry.TargetApp)) > 80 {
		entry.TargetApp = string([]rune(entry.TargetApp)[:80])
	}

	mcpAuditMu.Lock()
	defer mcpAuditMu.Unlock()
	existing, _ := loadMCPAuditLocked(path)
	next := make([]MCPAuditEntry, 0, min(len(existing)+1, MaxMCPAuditEntries))
	next = append(next, entry)
	next = append(next, existing...)
	if len(next) > MaxMCPAuditEntries {
		next = next[:MaxMCPAuditEntries]
	}
	return saveMCPAuditLocked(path, next)
}

// ClearMCPAuditTimeline resets the host-local AI audit timeline.
func ClearMCPAuditTimeline(path string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("mcp audit path is required")
	}
	mcpAuditMu.Lock()
	defer mcpAuditMu.Unlock()
	return saveMCPAuditLocked(path, nil)
}

func loadMCPAuditLocked(path string) ([]MCPAuditEntry, error) {
	var data []byte
	err := winlock.WithActiveConsoleUserFS(func() error {
		var rErr error
		data, rErr = os.ReadFile(path)
		return rErr
	})
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read mcp audit timeline: %w", err)
	}
	var doc mcpAuditFile
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("decode mcp audit timeline: %w", err)
	}
	if len(doc.Entries) > MaxMCPAuditEntries {
		doc.Entries = doc.Entries[:MaxMCPAuditEntries]
	}
	return doc.Entries, nil
}

func saveMCPAuditLocked(path string, entries []MCPAuditEntry) error {
	if entries == nil {
		entries = []MCPAuditEntry{}
	}
	raw, err := json.MarshalIndent(mcpAuditFile{
		Version: MCPAuditTimelineVersion,
		Entries: entries,
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode mcp audit timeline: %w", err)
	}
	raw = append(raw, '\n')
	return winlock.WithActiveConsoleUserFS(func() error {
		dir := filepath.Dir(path)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		tmp, err := os.CreateTemp(dir, ".mcp-audit-*.tmp")
		if err != nil {
			return err
		}
		tmpName := tmp.Name()
		if _, err := tmp.Write(raw); err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
			return err
		}
		if err := tmp.Chmod(0o600); err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
			return err
		}
		if err := tmp.Close(); err != nil {
			_ = os.Remove(tmpName)
			return err
		}
		if err := os.Rename(tmpName, path); err != nil {
			_ = os.Remove(tmpName)
			return err
		}
		return nil
	})
}
