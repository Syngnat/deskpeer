package uibridge

import (
	"hash/fnv"
	"strings"
	"sync"
	"sync/atomic"
)

const (
	// MaxInitialDiffLinesPerFile caps the number of unified diff lines initially
	// rendered per file before showing a "Show all N lines" toggle.
	MaxInitialDiffLinesPerFile = 200

	maxMarkdownBlockCacheEntries = 96
	maxFileRefsCacheEntries      = 96
)

func hashTextFingerprint(s string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	return h.Sum64()
}

type markdownCacheKey struct {
	id   string
	len  int
	hash uint64
}

var (
	mdCacheMu     sync.Mutex
	mdCacheOrder  []markdownCacheKey
	mdCacheMap    = make(map[markdownCacheKey][]MarkdownBlock, maxMarkdownBlockCacheEntries)
	mdCacheHits   atomic.Uint64
	mdCacheMisses atomic.Uint64
)

// ParseAgentMarkdownBlocksCached memoizes parsed GFM Markdown blocks per
// message segment so 1 Hz elapsed ticks and streaming deltas on later turns
// never re-parse unchanged messages.
func ParseAgentMarkdownBlocksCached(cacheID, raw string) []MarkdownBlock {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	id := strings.TrimSpace(cacheID)
	if id == "" {
		return ParseAgentMarkdownBlocks(raw)
	}
	key := markdownCacheKey{
		id:   id,
		len:  len(raw),
		hash: hashTextFingerprint(raw),
	}
	mdCacheMu.Lock()
	if blocks, ok := mdCacheMap[key]; ok {
		mdCacheMu.Unlock()
		mdCacheHits.Add(1)
		return blocks
	}
	mdCacheMu.Unlock()

	parsed := ParseAgentMarkdownBlocks(raw)
	mdCacheMisses.Add(1)

	mdCacheMu.Lock()
	if _, exists := mdCacheMap[key]; !exists {
		if len(mdCacheOrder) >= maxMarkdownBlockCacheEntries {
			evict := mdCacheOrder[0]
			mdCacheOrder = mdCacheOrder[1:]
			delete(mdCacheMap, evict)
		}
		mdCacheOrder = append(mdCacheOrder, key)
		mdCacheMap[key] = parsed
	}
	mdCacheMu.Unlock()
	return parsed
}

// MarkdownParseCacheStats returns hit and miss counters for testing.
func MarkdownParseCacheStats() (hits, misses uint64) {
	return mdCacheHits.Load(), mdCacheMisses.Load()
}

// ResetMarkdownParseCacheForTest clears the Markdown block cache and counters.
func ResetMarkdownParseCacheForTest() {
	mdCacheMu.Lock()
	mdCacheOrder = nil
	mdCacheMap = make(map[markdownCacheKey][]MarkdownBlock, maxMarkdownBlockCacheEntries)
	mdCacheMu.Unlock()
	mdCacheHits.Store(0)
	mdCacheMisses.Store(0)
}

type fileRefsCacheKey struct {
	msgID     string
	cwd       string
	textLen   int
	textHash  uint64
	toolCount int
	toolsHash uint64
}

var (
	refsCacheMu     sync.Mutex
	refsCacheOrder  []fileRefsCacheKey
	refsCacheMap    = make(map[fileRefsCacheKey][]AgentFilePathRef, maxFileRefsCacheEntries)
	refsCacheHits   atomic.Uint64
	refsCacheMisses atomic.Uint64
)

func hashToolsForFileRefs(tools []AgentToolCardState) uint64 {
	h := fnv.New64a()
	for i := range tools {
		_, _ = h.Write([]byte(tools[i].Name))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(tools[i].Summary))
		_, _ = h.Write([]byte{0})
	}
	return h.Sum64()
}

// ExtractFileRefsWithContextCached memoizes workspace file-reference extraction
// per message so 1 Hz ticks and streaming deltas avoid repeated regex passes.
func ExtractFileRefsWithContextCached(msgID, text, cwd string, tools []AgentToolCardState) []AgentFilePathRef {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	id := strings.TrimSpace(msgID)
	if id == "" {
		return ExtractFileRefsWithContext(text, cwd, tools)
	}
	key := fileRefsCacheKey{
		msgID:     id,
		cwd:       strings.TrimSpace(cwd),
		textLen:   len(text),
		textHash:  hashTextFingerprint(text),
		toolCount: len(tools),
		toolsHash: hashToolsForFileRefs(tools),
	}
	refsCacheMu.Lock()
	if refs, ok := refsCacheMap[key]; ok {
		refsCacheMu.Unlock()
		refsCacheHits.Add(1)
		return refs
	}
	refsCacheMu.Unlock()

	parsed := ExtractFileRefsWithContext(text, cwd, tools)
	refsCacheMisses.Add(1)

	refsCacheMu.Lock()
	if _, exists := refsCacheMap[key]; !exists {
		if len(refsCacheOrder) >= maxFileRefsCacheEntries {
			evict := refsCacheOrder[0]
			refsCacheOrder = refsCacheOrder[1:]
			delete(refsCacheMap, evict)
		}
		refsCacheOrder = append(refsCacheOrder, key)
		refsCacheMap[key] = parsed
	}
	refsCacheMu.Unlock()
	return parsed
}

// FileRefsCacheStats returns hit and miss counters for testing.
func FileRefsCacheStats() (hits, misses uint64) {
	return refsCacheHits.Load(), refsCacheMisses.Load()
}

// ResetFileRefsCacheForTest clears the file-ref cache and counters.
func ResetFileRefsCacheForTest() {
	refsCacheMu.Lock()
	refsCacheOrder = nil
	refsCacheMap = make(map[fileRefsCacheKey][]AgentFilePathRef, maxFileRefsCacheEntries)
	refsCacheMu.Unlock()
	refsCacheHits.Store(0)
	refsCacheMisses.Store(0)
}

// CountDiffFileLines returns the total number of diff lines across all hunks of file.
func CountDiffFileLines(file AgentDiffFileState) int {
	total := 0
	for _, h := range file.Hunks {
		total += len(h.Lines)
	}
	return total
}

// ConfirmKeyRevertFile returns the canonical two-click arming key for reverting path.
func ConfirmKeyRevertFile(path string) string {
	return "revert:" + strings.TrimSpace(path)
}

// ConfirmKeyDeleteSession returns the canonical two-click arming key for deleting a session.
func ConfirmKeyDeleteSession(agentID, convID string) string {
	return "del-sess:" + strings.TrimSpace(agentID) + ":" + strings.TrimSpace(convID)
}

// ConfirmKeyUndoCheckpoint returns the canonical two-click arming key for rolling back cpID.
func ConfirmKeyUndoCheckpoint(cpID string) string {
	return "undo-cp:" + strings.TrimSpace(cpID)
}
