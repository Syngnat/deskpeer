package agentcli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/winlock"
)

// SessionMetaEntry stores user-managed metadata overlays (pin, custom title,
// soft-delete/hide) for any DeskPeer or native AI Agent session.
type SessionMetaEntry struct {
	AgentID        string `json:"agent_id"`
	ConversationID string `json:"conversation_id"`
	Title          string `json:"title,omitempty"`
	Pinned         bool   `json:"pinned,omitempty"`
	Deleted        bool   `json:"deleted,omitempty"`
	UpdatedAt      int64  `json:"updated_at,omitempty"`
}

type sessionMetaFile struct {
	Version int                         `json:"version"`
	Entries map[string]SessionMetaEntry `json:"entries"`
}

var sessionMetaMu sync.Mutex

// EffectiveSessionMetaPath resolves agent-cli-session-meta.json alongside policy.
func EffectiveSessionMetaPath() string {
	if p := strings.TrimSpace(os.Getenv("DESKPEER_AGENT_CLI_SESSION_META_PATH")); p != "" {
		return p
	}
	dir := filepath.Dir(EffectivePolicyPath())
	if !winlock.IsRunningAsSystem() {
		return filepath.Join(dir, "agent-cli-session-meta.json")
	}
	home, _ := winlock.ActiveConsoleUserHomeDir()
	return resolveUserConfigFileForAgent(filepath.Join(dir, "agent-cli-session-meta.json"), home, true, "agent-cli-session-meta.json")
}

func sessionMetaKey(agentID, convID string) string {
	return strings.ToLower(strings.TrimSpace(agentID)) + "::" + strings.TrimSpace(convID)
}

// LoadSessionMeta reads the session metadata overlay map from path.
func LoadSessionMeta(path string) (map[string]SessionMetaEntry, error) {
	if strings.TrimSpace(path) == "" {
		return make(map[string]SessionMetaEntry), nil
	}
	var data []byte
	err := withConsoleUserImpersonation(func() error {
		var rErr error
		data, rErr = os.ReadFile(path)
		return rErr
	})
	if errors.Is(err, os.ErrNotExist) {
		return make(map[string]SessionMetaEntry), nil
	}
	if err != nil {
		return nil, err
	}
	var f sessionMetaFile
	if err := json.Unmarshal(data, &f); err != nil {
		return make(map[string]SessionMetaEntry), nil
	}
	if f.Entries == nil {
		f.Entries = make(map[string]SessionMetaEntry)
	}
	return f.Entries, nil
}

// UpdateSessionMeta atomically updates pin, title, and/or deleted flag for one
// conversation in agent-cli-session-meta.json.
func UpdateSessionMeta(path, agentID, convID string, pinned, deleted *bool, title *string) (SessionMetaEntry, error) {
	agentID = strings.ToLower(strings.TrimSpace(agentID))
	convID = strings.TrimSpace(convID)
	if agentID == "" || convID == "" {
		return SessionMetaEntry{}, errors.New("agent_id and conversation_id are required")
	}
	sessionMetaMu.Lock()
	defer sessionMetaMu.Unlock()
	entries, err := LoadSessionMeta(path)
	if err != nil {
		return SessionMetaEntry{}, err
	}
	key := sessionMetaKey(agentID, convID)
	cur := entries[key]
	cur.AgentID = agentID
	cur.ConversationID = convID
	if pinned != nil {
		cur.Pinned = *pinned
	}
	if deleted != nil {
		cur.Deleted = *deleted
	}
	if title != nil {
		cur.Title = truncateRunes(strings.TrimSpace(*title), 140)
	}
	cur.UpdatedAt = time.Now().UTC().Unix()
	entries[key] = cur

	fileObj := sessionMetaFile{Version: 1, Entries: entries}
	if err := withConsoleUserImpersonation(func() error {
		return writeJSONAtomic(path, ".agent-cli-session-meta-*.tmp", fileObj)
	}); err != nil {
		return SessionMetaEntry{}, err
	}
	return cur, nil
}

// ApplySessionMetaOverlay applies user pin/rename/delete metadata onto a list
// of history items and sorts pinned items first (descending UpdatedAt within
// each tier).
func ApplySessionMetaOverlay(items []protocol.AgentHistoryItem, meta map[string]SessionMetaEntry) []protocol.AgentHistoryItem {
	if len(items) == 0 {
		return nil
	}
	out := make([]protocol.AgentHistoryItem, 0, len(items))
	for _, it := range items {
		if m, ok := meta[sessionMetaKey(it.AgentID, it.ConversationID)]; ok {
			if m.Deleted {
				continue
			}
			it.Pinned = m.Pinned
			if strings.TrimSpace(m.Title) != "" {
				it.Title = m.Title
			}
		}
		out = append(out, it)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Pinned != out[j].Pinned {
			return out[i].Pinned
		}
		return out[i].UpdatedAt > out[j].UpdatedAt
	})
	return out
}

// FormatTranscriptMarkdown renders a conversation transcript into clean,
// portable Markdown for one-click Export.
func FormatTranscriptMarkdown(title, agentName, cwd string, messages []protocol.AgentHistoryMessage) string {
	var b strings.Builder
	if strings.TrimSpace(title) == "" {
		title = "DeskPeer Remote AI Agent Session"
	}
	b.WriteString("# " + strings.TrimSpace(title) + "\n\n")
	if strings.TrimSpace(agentName) != "" {
		b.WriteString("- **Agent**: " + strings.TrimSpace(agentName) + "\n")
	}
	if strings.TrimSpace(cwd) != "" {
		b.WriteString("- **Workspace**: `" + strings.TrimSpace(cwd) + "`\n")
	}
	b.WriteString("- **Exported**: " + time.Now().Format(time.RFC3339) + "\n\n---\n\n")
	for _, m := range messages {
		role := "Assistant"
		if strings.EqualFold(m.Role, "user") {
			role = "User"
		}
		b.WriteString("## " + role)
		if strings.TrimSpace(m.Model) != "" {
			b.WriteString(" (" + strings.TrimSpace(m.Model) + ")")
		}
		b.WriteString("\n\n")
		if strings.TrimSpace(m.Thinking) != "" {
			b.WriteString("<details><summary>Thinking</summary>\n\n" + strings.TrimSpace(m.Thinking) + "\n\n</details>\n\n")
		}
		if strings.TrimSpace(m.Text) != "" {
			b.WriteString(strings.TrimSpace(m.Text) + "\n\n")
		}
		for _, t := range m.Tools {
			b.WriteString(fmt.Sprintf("> **Tool `%s`** (%s): %s\n\n", t.Name, t.Status, strings.TrimSpace(t.Summary)))
		}
	}
	return b.String()
}
