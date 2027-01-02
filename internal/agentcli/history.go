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
	"unicode/utf8"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/winlock"
)

const (
	MaxHistoryItems        = 50
	MaxHistoryPerAgent     = 240
	MaxCatalogHistoryItems = 100
	maxHistoryTitleRunes   = 120
	HistorySourceDeskPeer  = "deskpeer"
	HistorySourceNative    = "native"
	HistoryOriginDeskPeer  = "deskpeer"
	HistoryOriginCLI       = "cli"
	HistoryOriginClient    = "client"
)

func normalizeHistoryOrigin(raw, fallback string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case HistoryOriginCLI:
		return HistoryOriginCLI
	case HistoryOriginClient:
		return HistoryOriginClient
	case HistoryOriginDeskPeer:
		return HistoryOriginDeskPeer
	default:
		return fallback
	}
}

type historyFile struct {
	Version int                         `json:"version"`
	Items   []protocol.AgentHistoryItem `json:"items"`
}

var historyMu sync.Mutex

// HistoryPath returns the local path to agent-cli-sessions.json.
func HistoryPath() string {
	if path := strings.TrimSpace(os.Getenv("DESKPEER_AGENT_CLI_HISTORY_PATH")); path != "" {
		if abs, err := filepath.Abs(path); err == nil {
			return abs
		}
		return path
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "DeskPeer", "agent-cli-sessions.json")
}

// EffectiveHistoryPath resolves the host history path, redirecting Windows
// LocalSystem service processes away from systemprofile to the active console
// user's Roaming AppData directory when no explicit env override is set.
func EffectiveHistoryPath() string {
	configured := HistoryPath()
	if strings.TrimSpace(os.Getenv("DESKPEER_AGENT_CLI_HISTORY_PATH")) != "" {
		return configured
	}
	if !winlock.IsRunningAsSystem() {
		return configured
	}
	home, _ := winlock.ActiveConsoleUserHomeDir()
	return ResolveHistoryPathForAgent(configured, home, true)
}

// ResolveHistoryPathForAgent redirects LocalSystem paths to the active console
// user's DeskPeer directory.
func ResolveHistoryPathForAgent(configuredPath, activeConsoleHome string, isSystem bool) string {
	return resolveUserConfigFileForAgent(configuredPath, activeConsoleHome, isSystem, "agent-cli-sessions.json")
}

// LoadHistory reads host-local session history from path. Missing files return
// an empty slice and nil error.
func LoadHistory(path string) ([]protocol.AgentHistoryItem, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("agent cli history path is required")
	}
	historyMu.Lock()
	defer historyMu.Unlock()
	return loadHistoryLocked(path)
}

func loadHistoryLocked(path string) ([]protocol.AgentHistoryItem, error) {
	data, err := readSafeRegularFileBounded(path, 4<<20)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read agent cli history: %w", err)
	}
	var hf historyFile
	if err := json.Unmarshal(data, &hf); err != nil {
		return nil, fmt.Errorf("decode agent cli history: %w", err)
	}
	if len(hf.Items) > MaxHistoryItems {
		hf.Items = hf.Items[:MaxHistoryItems]
	}
	return hf.Items, nil
}

// SaveHistory atomically writes items (capped at MaxHistoryItems) with 0600 permissions.
func SaveHistory(path string, items []protocol.AgentHistoryItem) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("agent cli history path is required")
	}
	historyMu.Lock()
	defer historyMu.Unlock()
	return saveHistoryLocked(path, items)
}

func saveHistoryLocked(path string, items []protocol.AgentHistoryItem) error {
	if len(items) > MaxHistoryItems {
		items = items[:MaxHistoryItems]
	}
	return writeJSONAtomic(path, ".agent-cli-sessions-*.tmp", historyFile{
		Version: PolicyVersion,
		Items:   items,
	})
}

// RecordHistory upserts one session into the local index, moves it to the top,
// enforces the MaxHistoryItems cap (50), and persists atomically with 0600 mode.
func RecordHistory(path string, item protocol.AgentHistoryItem) ([]protocol.AgentHistoryItem, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("agent cli history path is required")
	}
	item.AgentID = strings.ToLower(strings.TrimSpace(item.AgentID))
	item.ConversationID = strings.TrimSpace(item.ConversationID)
	item.Cwd = strings.TrimSpace(item.Cwd)
	item.Title = SanitizeConversationTitle(item.Title, item.ConversationID)
	if strings.TrimSpace(item.Source) == "" {
		item.Source = HistorySourceDeskPeer
	}
	if item.AgentID == "" || item.ConversationID == "" {
		return LoadHistory(path)
	}
	if item.UpdatedAt <= 0 {
		item.UpdatedAt = time.Now().UTC().Unix()
	}

	historyMu.Lock()
	defer historyMu.Unlock()

	var out []protocol.AgentHistoryItem
	if err := withConsoleUserImpersonation(func() error {
		items, err := loadHistoryLocked(path)
		if err != nil {
			items = nil
		}
		updated := make([]protocol.AgentHistoryItem, 0, min(len(items)+1, MaxHistoryItems))
		var existingTitle string
		var existingArchived bool
		for _, prev := range items {
			prev.Title = SanitizeConversationTitle(prev.Title, prev.ConversationID)
			if strings.EqualFold(prev.AgentID, item.AgentID) && prev.ConversationID == item.ConversationID {
				if existingTitle == "" && prev.Title != "" {
					existingTitle = prev.Title
				}
				if prev.Archived {
					existingArchived = true
				}
				continue
			}
			updated = append(updated, prev)
		}
		if existingTitle != "" {
			item.Title = existingTitle
		}
		if existingArchived {
			item.Archived = true
		}
		next := make([]protocol.AgentHistoryItem, 0, min(len(updated)+1, MaxHistoryItems))
		next = append(next, item)
		next = append(next, updated...)
		if len(next) > MaxHistoryItems {
			next = next[:MaxHistoryItems]
		}
		if err := saveHistoryLocked(path, next); err != nil {
			return err
		}
		out = next
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// FilterHistoryForRoots returns only history entries whose working directory
// remains inside allowedRoots.
func FilterHistoryForRoots(items []protocol.AgentHistoryItem, allowedRoots []string) []protocol.AgentHistoryItem {
	if len(items) == 0 || len(allowedRoots) == 0 {
		return nil
	}
	out := make([]protocol.AgentHistoryItem, 0, len(items))
	for _, item := range items {
		if strings.TrimSpace(item.Cwd) == "" {
			continue
		}
		if _, err := ValidateWorkspaceDir(item.Cwd, allowedRoots); err != nil {
			continue
		}
		out = append(out, item)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func sanitizeHistoryTitle(raw string) string {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return ""
	}
	joined := strings.Join(fields, " ")
	if utf8.RuneCountInString(joined) <= maxHistoryTitleRunes {
		return joined
	}
	runes := []rune(joined)
	return string(runes[:maxHistoryTitleRunes-1]) + "…"
}

// HistoryStore manages host-local DeskPeer Agent CLI session history and
// merges it with native CLI sessions discovered under policy.AllowedRoots.
type HistoryStore struct {
	path string
	home string
}

// NewHistoryStore constructs a HistoryStore backed by path (defaults to
// EffectiveHistoryPath when path is empty).
func NewHistoryStore(path string) *HistoryStore {
	return &HistoryStore{path: strings.TrimSpace(path)}
}

// NewHistoryStoreForHome constructs a HistoryStore pinned to an explicit home
// directory for deterministic native session discovery in tests.
func NewHistoryStoreForHome(path, home string) *HistoryStore {
	return &HistoryStore{
		path: strings.TrimSpace(path),
		home: strings.TrimSpace(home),
	}
}

func (s *HistoryStore) resolvedPath() string {
	if s != nil && s.path != "" {
		return s.path
	}
	return EffectiveHistoryPath()
}

// Load reads DeskPeer-recorded history items from the backing file.
func (s *HistoryStore) Load() ([]protocol.AgentHistoryItem, error) {
	return LoadHistory(s.resolvedPath())
}

// Record upserts one conversation into the backing history file.
func (s *HistoryStore) Record(item protocol.AgentHistoryItem) ([]protocol.AgentHistoryItem, error) {
	return RecordHistory(s.resolvedPath(), item)
}

// ListWithNative merges DeskPeer's agent-cli-sessions.json with native Claude
// Code, Codex, and Antigravity (CLI + Client) sessions strictly filtered to
// policy.AllowedRoots, deduplicated by (agent_id, conversation_id), sorted by
// UpdatedAt desc, and tagged with Source and Origin.
func (s *HistoryStore) ListWithNative(policy Policy, agentID string, limit int) []protocol.AgentHistoryItem {
	return s.ListWithNativeFiltered(policy, agentID, "", limit)
}

// ListWithNativeFiltered merges DeskPeer history with native sessions,
// optionally restricting results to agentID and/or cwd (equal to or under cwd).
func (s *HistoryStore) ListWithNativeFiltered(policy Policy, agentID, cwd string, limit int) []protocol.AgentHistoryItem {
	return s.listWithNativeFiltered(policy, agentID, cwd, limit, true)
}

// ListActiveWithNative returns non-archived native sessions for the catalog,
// keeping the default project tree free of archived history while history_list
// loads both active and archived rows on demand.
func (s *HistoryStore) ListActiveWithNative(policy Policy, agentID string, limit int) []protocol.AgentHistoryItem {
	return s.listWithNativeFiltered(policy, agentID, "", limit, false)
}

func (s *HistoryStore) listWithNativeFiltered(policy Policy, agentID, cwd string, limit int, includeArchived bool) []protocol.AgentHistoryItem {
	home := ""
	if s != nil {
		home = s.home
	}
	if home == "" {
		home = effectiveUserHomeDir()
	}
	return listHistoryWithNativeFilteredForHome(s.resolvedPath(), home, policy, agentID, cwd, limit, includeArchived)
}

// ListHistoryWithNative merges DeskPeer history at historyPath with native
// host CLI sessions for the current/active console user, strictly filtered to
// policy.AllowedRoots.
func ListHistoryWithNative(historyPath string, policy Policy, agentID string, limit int) []protocol.AgentHistoryItem {
	return ListHistoryWithNativeForHome(historyPath, effectiveUserHomeDir(), policy, agentID, limit)
}

// ListHistoryWithNativeForHome is the deterministic home-directory variant of
// ListHistoryWithNative.
func ListHistoryWithNativeForHome(historyPath, home string, policy Policy, agentID string, limit int) []protocol.AgentHistoryItem {
	return ListHistoryWithNativeFilteredForHome(historyPath, home, policy, agentID, "", limit)
}

// ListHistoryWithNativeFilteredForHome is the deterministic home-directory
// variant supporting optional agentID and cwd filters.
func ListHistoryWithNativeFilteredForHome(historyPath, home string, policy Policy, agentID, cwd string, limit int) []protocol.AgentHistoryItem {
	return listHistoryWithNativeFilteredForHome(historyPath, home, policy, agentID, cwd, limit, true)
}

func listHistoryWithNativeFilteredForHome(
	historyPath, home string,
	policy Policy,
	agentID, cwd string,
	limit int,
	includeArchived bool,
) []protocol.AgentHistoryItem {
	if len(policy.AllowedRoots) == 0 {
		return nil
	}
	if limit <= 0 {
		limit = MaxHistoryItems
	}
	filterAgent := strings.ToLower(strings.TrimSpace(agentID))
	var filterCwd string
	if trimmedCwd := strings.TrimSpace(cwd); trimmedCwd != "" {
		if validated, err := ValidateWorkspaceDir(trimmedCwd, policy.AllowedRoots); err == nil {
			filterCwd = validated
		} else {
			return nil
		}
	}

	matchesCwd := func(itemCwd string) bool {
		if filterCwd == "" {
			return true
		}
		return isPathWithinRoot(filterCwd, itemCwd)
	}

	merged := make(map[string]protocol.AgentHistoryItem)
	ignoredHome := canonicalNativeHome(home)
	if strings.TrimSpace(historyPath) != "" {
		if deskItems, err := LoadHistory(historyPath); err == nil {
			for _, item := range deskItems {
				item.AgentID = strings.ToLower(strings.TrimSpace(item.AgentID))
				item.ConversationID = strings.TrimSpace(item.ConversationID)
				if item.AgentID == "" || item.ConversationID == "" {
					continue
				}
				if filterAgent != "" && item.AgentID != filterAgent {
					continue
				}
				realCwd, err := ValidateWorkspaceDir(item.Cwd, policy.AllowedRoots)
				if err != nil {
					continue
				}
				if isIgnoredNativeWorkspace(ignoredHome, realCwd) {
					continue
				}
				if !matchesCwd(realCwd) {
					continue
				}
				item.Cwd = realCwd
				item.Title = SanitizeConversationTitle(item.Title, item.ConversationID)
				item.Source = HistorySourceDeskPeer
				item.Origin = normalizeHistoryOrigin(item.Origin, HistoryOriginDeskPeer)
				k := item.AgentID + "\x00" + item.ConversationID
				if prev, exists := merged[k]; !exists || item.UpdatedAt > prev.UpdatedAt {
					if exists && item.Title == "" {
						item.Title = prev.Title
					}
					merged[k] = item
				}
			}
		}
	}

	nativeLimit := max(limit*4, MaxCatalogHistoryItems*4)
	nativeItems := DiscoverNativeSessions(home, policy, filterAgent, nativeLimit)
	seenNative := make(map[string]bool, len(nativeItems))
	for _, item := range nativeItems {
		if !matchesCwd(item.Cwd) {
			continue
		}
		k := item.AgentID + "\x00" + item.ConversationID
		seenNative[k] = true
		if prev, exists := merged[k]; exists {
			// Keep DeskPeer attribution while adopting newer timestamp, real native title, or native CLI/Client origin.
			if item.UpdatedAt > prev.UpdatedAt {
				prev.UpdatedAt = item.UpdatedAt
			}
			if cleanNative := SanitizeConversationTitle(item.Title, item.ConversationID); cleanNative != "" {
				prev.Title = cleanNative
			}
			if item.Origin == HistoryOriginCLI || item.Origin == HistoryOriginClient {
				prev.Origin = item.Origin
			}
			prev.Archived = item.Archived
			merged[k] = prev
			continue
		}
		item.Source = HistorySourceNative
		item.Origin = normalizeHistoryOrigin(item.Origin, HistoryOriginCLI)
		merged[k] = item
	}

	// Reconcile DeskPeer-only Antigravity entries (e.g. older than nativeLimit)
	// directly against local annotations/*.pbtxt so archive/unarchive state never goes stale.
	if strings.TrimSpace(home) != "" {
		var agyOnlyKeys []string
		for k, item := range merged {
			if item.AgentID == KindAgy && !seenNative[k] {
				agyOnlyKeys = append(agyOnlyKeys, k)
			}
		}
		if len(agyOnlyKeys) > 0 {
			_ = withConsoleUserImpersonation(func() error {
				for _, k := range agyOnlyKeys {
					item := merged[k]
					if ann := readAntigravityAnnotation(home, item.ConversationID); ann.found {
						item.Archived = ann.archived
						if cleanAnn := SanitizeConversationTitle(ann.title, item.ConversationID); cleanAnn != "" {
							item.Title = cleanAnn
						}
						merged[k] = item
					}
				}
				return nil
			})
		}
	}

	if len(merged) == 0 {
		return nil
	}
	out := make([]protocol.AgentHistoryItem, 0, len(merged))
	for _, item := range merged {
		out = append(out, item)
	}
	if !includeArchived {
		activeOnly := out[:0]
		for _, item := range out {
			if !item.Archived {
				activeOnly = append(activeOnly, item)
			}
		}
		out = activeOnly
	}
	sortHistoryItems(out)
	if filterAgent == "" {
		out = capHistoryBalanced(out, limit)
	} else if len(out) > limit {
		out = CapHistoryPreservingArchive(out, limit)
	}
	return out
}

// CapHistoryPreservingArchive caps a recency-sorted history list while keeping
// room for archived sessions whenever both active and archived rows exist.
func CapHistoryPreservingArchive(sorted []protocol.AgentHistoryItem, limit int) []protocol.AgentHistoryItem {
	if limit <= 0 {
		return nil
	}
	if len(sorted) <= limit {
		return sorted
	}
	active := make([]protocol.AgentHistoryItem, 0, len(sorted))
	archived := make([]protocol.AgentHistoryItem, 0, len(sorted))
	for _, item := range sorted {
		if item.Archived {
			archived = append(archived, item)
		} else {
			active = append(active, item)
		}
	}
	if len(active) == 0 || len(archived) == 0 {
		return append([]protocol.AgentHistoryItem(nil), sorted[:limit]...)
	}
	half := limit / 2
	if half == 0 {
		return append([]protocol.AgentHistoryItem(nil), sorted[:limit]...)
	}
	takeActive := min(len(active), half)
	takeArchived := min(len(archived), half)
	if remaining := limit - takeActive - takeArchived; remaining > 0 {
		takeActive += min(len(active)-takeActive, remaining)
	}
	if remaining := limit - takeActive - takeArchived; remaining > 0 {
		extraArchived := min(len(archived)-takeArchived, remaining)
		takeArchived += extraArchived
	}
	out := make([]protocol.AgentHistoryItem, 0, takeActive+takeArchived)
	out = append(out, active[:takeActive]...)
	out = append(out, archived[:takeArchived]...)
	sortHistoryItems(out)
	return out
}

func interleaveHistoryByArchive(items []protocol.AgentHistoryItem) []protocol.AgentHistoryItem {
	active := make([]protocol.AgentHistoryItem, 0, len(items))
	archived := make([]protocol.AgentHistoryItem, 0, len(items))
	for _, item := range items {
		if item.Archived {
			archived = append(archived, item)
		} else {
			active = append(active, item)
		}
	}
	if len(active) == 0 || len(archived) == 0 {
		return items
	}
	out := make([]protocol.AgentHistoryItem, 0, len(items))
	for i := 0; i < len(active) || i < len(archived); i++ {
		if i < len(active) {
			out = append(out, active[i])
		}
		if i < len(archived) {
			out = append(out, archived[i])
		}
	}
	return out
}

// capHistoryBalanced prevents one chatty agent (e.g. 50 recent Codex sessions)
// from crowding out all history for other installed agents when returning an
// unfiltered catalog list.
func capHistoryBalanced(sorted []protocol.AgentHistoryItem, limit int) []protocol.AgentHistoryItem {
	if limit <= 0 || len(sorted) <= limit {
		return sorted
	}
	byAgent := make(map[string][]protocol.AgentHistoryItem)
	var agentOrder []string
	for _, item := range sorted {
		if _, seen := byAgent[item.AgentID]; !seen {
			agentOrder = append(agentOrder, item.AgentID)
		}
		byAgent[item.AgentID] = append(byAgent[item.AgentID], item)
	}
	if len(agentOrder) <= 1 {
		return CapHistoryPreservingArchive(sorted, limit)
	}
	for _, aid := range agentOrder {
		byAgent[aid] = interleaveHistoryByArchive(byAgent[aid])
	}
	out := make([]protocol.AgentHistoryItem, 0, limit)
	for round := 0; len(out) < limit; round++ {
		added := false
		for _, aid := range agentOrder {
			list := byAgent[aid]
			if round < len(list) {
				out = append(out, list[round])
				added = true
				if len(out) >= limit {
					break
				}
			}
		}
		if !added {
			break
		}
	}
	sortHistoryItems(out)
	return out
}

func sortHistoryItems(items []protocol.AgentHistoryItem) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].UpdatedAt != items[j].UpdatedAt {
			return items[i].UpdatedAt > items[j].UpdatedAt
		}
		if items[i].Source != items[j].Source {
			return items[i].Source == HistorySourceDeskPeer
		}
		if items[i].AgentID != items[j].AgentID {
			return items[i].AgentID < items[j].AgentID
		}
		return items[i].ConversationID < items[j].ConversationID
	})
}
