package agentcli

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

const (
	maxTranscriptCursorEntries       = 32
	maxCachedCompletedTranscriptMsgs = 256
	transcriptHeaderPrefixBytes      = 512
	maxSQLiteSchemaCacheEntries      = 64
	maxCodexSQLiteCursorEntries      = 32
)

type jsonlIncrementalParser interface {
	feedLine(line []byte)
	clone() jsonlIncrementalParser
	finalize(fileTruncated bool, fileMtime time.Time, priorTotalFloor int) rawTranscriptLoad
}

type transcriptCursorKey struct {
	kind string
	id   string
	path string
}

type transcriptCursorEntry struct {
	key               transcriptCursorKey
	headLen           int
	headHash          [32]byte
	offset            int64
	fileTruncated     bool
	lastTotalMessages int
	parser            jsonlIncrementalParser
}

var (
	transcriptCursorMu    sync.Mutex
	transcriptCursorOrder []transcriptCursorEntry

	// Telemetry counters for falsifiable unit/race tests verifying O(delta) reads.
	transcriptIncrementalHits       atomic.Int64
	transcriptIncrementalDeltaBytes atomic.Int64
	transcriptColdLoads             atomic.Int64
)

// ClearTranscriptCursorCache resets the in-memory JSONL and SQLite transcript
// incremental cursor caches and telemetry counters.
func ClearTranscriptCursorCache() {
	transcriptCursorMu.Lock()
	transcriptCursorOrder = nil
	transcriptCursorMu.Unlock()

	codexSQLiteCursorMu.Lock()
	codexSQLiteCursors = nil
	codexSQLiteCursorMu.Unlock()

	sqliteSchemaCacheMu.Lock()
	clear(sqliteSchemaCache)
	sqliteSchemaCacheMu.Unlock()

	transcriptIncrementalHits.Store(0)
	transcriptIncrementalDeltaBytes.Store(0)
	transcriptColdLoads.Store(0)
	sqlitePragmaTableInfoCalls.Store(0)
}

func cloneHistoryMessageSlice(in []protocol.AgentHistoryMessage) []protocol.AgentHistoryMessage {
	if len(in) == 0 {
		return nil
	}
	out := make([]protocol.AgentHistoryMessage, len(in))
	for i := range in {
		out[i] = cloneSingleHistoryMessage(in[i])
	}
	return out
}

func cloneSingleHistoryMessage(m protocol.AgentHistoryMessage) protocol.AgentHistoryMessage {
	if len(m.Tools) > 0 {
		tools := make([]protocol.AgentHistoryToolItem, len(m.Tools))
		copy(tools, m.Tools)
		m.Tools = tools
	}
	if len(m.Blocks) > 0 {
		blocks := make([]protocol.AgentHistoryBlock, len(m.Blocks))
		copy(blocks, m.Blocks)
		m.Blocks = blocks
	}
	return m
}

func cloneHistoryMessagePtr(p *protocol.AgentHistoryMessage) *protocol.AgentHistoryMessage {
	if p == nil {
		return nil
	}
	cp := cloneSingleHistoryMessage(*p)
	return &cp
}

type boundedTranscriptMsgRing struct {
	msgs          []protocol.AgentHistoryMessage
	droppedPrefix int
}

func (r *boundedTranscriptMsgRing) append(m protocol.AgentHistoryMessage) {
	r.msgs = append(r.msgs, m)
	if len(r.msgs) > maxCachedCompletedTranscriptMsgs {
		drop := len(r.msgs) - maxCachedCompletedTranscriptMsgs
		r.msgs = append([]protocol.AgentHistoryMessage(nil), r.msgs[drop:]...)
		r.droppedPrefix += drop
	}
}

func (r boundedTranscriptMsgRing) clone() boundedTranscriptMsgRing {
	return boundedTranscriptMsgRing{
		msgs:          cloneHistoryMessageSlice(r.msgs),
		droppedPrefix: r.droppedPrefix,
	}
}

func lookupTranscriptCursor(key transcriptCursorKey) (transcriptCursorEntry, bool) {
	transcriptCursorMu.Lock()
	defer transcriptCursorMu.Unlock()
	for i := len(transcriptCursorOrder) - 1; i >= 0; i-- {
		if transcriptCursorOrder[i].key == key {
			entry := transcriptCursorOrder[i]
			// Promote to MRU tail.
			if i != len(transcriptCursorOrder)-1 {
				copy(transcriptCursorOrder[i:], transcriptCursorOrder[i+1:])
				transcriptCursorOrder[len(transcriptCursorOrder)-1] = entry
			}
			entry.parser = entry.parser.clone()
			return entry, true
		}
	}
	return transcriptCursorEntry{}, false
}

func storeTranscriptCursor(entry transcriptCursorEntry) {
	entry.parser = entry.parser.clone()
	transcriptCursorMu.Lock()
	defer transcriptCursorMu.Unlock()
	for i := range transcriptCursorOrder {
		if transcriptCursorOrder[i].key == entry.key {
			copy(transcriptCursorOrder[i:], transcriptCursorOrder[i+1:])
			transcriptCursorOrder[len(transcriptCursorOrder)-1] = entry
			return
		}
	}
	if len(transcriptCursorOrder) >= maxTranscriptCursorEntries {
		copy(transcriptCursorOrder, transcriptCursorOrder[1:])
		transcriptCursorOrder[len(transcriptCursorOrder)-1] = entry
		return
	}
	transcriptCursorOrder = append(transcriptCursorOrder, entry)
}

func computeFileHeadHash(f *os.File, fileSize int64) (int, [32]byte, error) {
	headLen := int(min(fileSize, int64(transcriptHeaderPrefixBytes)))
	if headLen <= 0 {
		return 0, [32]byte{}, nil
	}
	buf := make([]byte, headLen)
	n, err := f.ReadAt(buf, 0)
	if err != nil && err != io.EOF {
		return 0, [32]byte{}, err
	}
	return n, sha256.Sum256(buf[:n]), nil
}

// feedCompleteJSONLLines feeds all newline-terminated lines in data (plus a
// trailing non-newline EOF line only when it is already complete valid JSON),
// returning the exact number of bytes consumed so half-flushed trailing JSONL
// fragments wait cleanly for the next incremental tick.
func feedCompleteJSONLLines(data []byte, allowValidTrailingEOF bool, fn func(line []byte)) int64 {
	var consumed int64
	i := 0
	n := len(data)
	for i < n {
		nlRel := bytes.IndexByte(data[i:], '\n')
		if nlRel < 0 {
			rem := data[i:]
			trimmed := bytes.TrimSpace(rem)
			if len(trimmed) == 0 {
				consumed = int64(n)
			} else if allowValidTrailingEOF && len(rem) <= maxTranscriptScanLineBytes && json.Valid(trimmed) {
				fn(trimmed)
				consumed = int64(n)
			}
			break
		}
		lineEnd := i + nlRel
		rawLine := data[i:lineEnd]
		if len(rawLine) <= maxTranscriptScanLineBytes {
			trimmed := bytes.TrimSpace(rawLine)
			if len(trimmed) > 0 {
				fn(trimmed)
			}
		}
		i = lineEnd + 1
		consumed = int64(i)
	}
	return consumed
}

func loadJSONLTranscriptIncremental(
	kind, convID, filePath string,
	factory func() jsonlIncrementalParser,
) rawTranscriptLoad {
	cleanPath := filepath.Clean(filePath)
	f, err := os.Open(cleanPath)
	if err != nil {
		return rawTranscriptLoad{}
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return rawTranscriptLoad{}
	}
	newSize := info.Size()
	mtime := info.ModTime()
	if mtime.After(transcriptNowFunc().Add(5 * time.Minute)) {
		mtime = time.Time{}
	}

	headLen, headHash, err := computeFileHeadHash(f, newSize)
	if err != nil {
		return rawTranscriptLoad{}
	}

	key := transcriptCursorKey{
		kind: strings.ToLower(strings.TrimSpace(kind)),
		id:   strings.TrimSpace(convID),
		path: cleanPath,
	}

	var priorTotalFloor int
	if cached, ok := lookupTranscriptCursor(key); ok {
		sameHeader := cached.headLen > 0 && headLen >= cached.headLen
		if sameHeader {
			if cached.headLen == headLen {
				sameHeader = cached.headHash == headHash
			} else {
				// File grew from < 512 bytes past cached.headLen: verify the first cached.headLen bytes still match.
				prefixBuf := make([]byte, cached.headLen)
				if pn, pErr := f.ReadAt(prefixBuf, 0); (pErr == nil || pErr == io.EOF) && pn == cached.headLen {
					sameHeader = sha256.Sum256(prefixBuf) == cached.headHash
				} else {
					sameHeader = false
				}
			}
		}

		if sameHeader && newSize >= cached.offset && cached.offset > 0 {
			priorTotalFloor = cached.lastTotalMessages
			deltaSize := newSize - cached.offset
			if deltaSize == 0 {
				transcriptIncrementalHits.Add(1)
				res := cached.parser.finalize(cached.fileTruncated, mtime, priorTotalFloor)
				return res
			}
			if deltaSize <= maxTranscriptTailBytes {
				if _, sErr := f.Seek(cached.offset, io.SeekStart); sErr == nil {
					deltaBuf, rErr := io.ReadAll(io.LimitReader(f, deltaSize))
					if rErr == nil {
						transcriptIncrementalHits.Add(1)
						transcriptIncrementalDeltaBytes.Add(int64(len(deltaBuf)))
						consumed := feedCompleteJSONLLines(deltaBuf, true, cached.parser.feedLine)
						newOffset := cached.offset + consumed
						fileTruncated := cached.fileTruncated || newSize > maxTranscriptTailBytes
						res := cached.parser.finalize(fileTruncated, mtime, priorTotalFloor)
						storeTranscriptCursor(transcriptCursorEntry{
							key:               key,
							headLen:           headLen,
							headHash:          headHash,
							offset:            newOffset,
							fileTruncated:     fileTruncated,
							lastTotalMessages: res.realTotalMessages,
							parser:            cached.parser,
						})
						return res
					}
				}
			}
		}
	}

	// Cold load or rotation/truncation/>4MiB jump fallback.
	transcriptColdLoads.Add(1)
	fileTruncated := newSize > maxTranscriptTailBytes
	var startOffset int64
	if fileTruncated {
		startOffset = newSize - maxTranscriptTailBytes
	}
	if _, err := f.Seek(startOffset, io.SeekStart); err != nil {
		return rawTranscriptLoad{}
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxTranscriptTailBytes))
	if err != nil || len(raw) == 0 {
		return rawTranscriptLoad{}
	}
	readStart := startOffset
	if fileTruncated {
		if nl := bytes.IndexByte(raw, '\n'); nl >= 0 && nl+1 < len(raw) {
			raw = raw[nl+1:]
			readStart += int64(nl + 1)
		}
	}

	parser := factory()
	consumed := feedCompleteJSONLLines(raw, true, parser.feedLine)
	res := parser.finalize(fileTruncated, mtime, priorTotalFloor)
	storeTranscriptCursor(transcriptCursorEntry{
		key:               key,
		headLen:           headLen,
		headHash:          headHash,
		offset:            readStart + consumed,
		fileTruncated:     fileTruncated,
		lastTotalMessages: res.realTotalMessages,
		parser:            parser,
	})
	return res
}

// --- SQLite PRAGMA table_info schema cache ---

type sqliteSchemaCacheKey struct {
	path      string
	size      int64
	mtimeNano int64
}

var (
	sqliteSchemaCacheMu        sync.Mutex
	sqliteSchemaCache          = make(map[sqliteSchemaCacheKey]map[string]map[string]bool)
	sqlitePragmaTableInfoCalls atomic.Int64
)

func sqliteTableColumnsCached(db *sql.DB, dbPath, tableName string) (map[string]bool, error) {
	cleanTable := strings.ToLower(strings.TrimSpace(tableName))
	if strings.TrimSpace(dbPath) == "" {
		sqlitePragmaTableInfoCalls.Add(1)
		return sqliteTableColumns(db, tableName)
	}
	cleanPath := filepath.Clean(dbPath)
	info, err := os.Stat(cleanPath)
	if err != nil {
		sqlitePragmaTableInfoCalls.Add(1)
		return sqliteTableColumns(db, tableName)
	}
	key := sqliteSchemaCacheKey{
		path:      cleanPath,
		size:      info.Size(),
		mtimeNano: info.ModTime().UnixNano(),
	}

	sqliteSchemaCacheMu.Lock()
	if byTable, ok := sqliteSchemaCache[key]; ok {
		if cols, hasTable := byTable[cleanTable]; hasTable {
			sqliteSchemaCacheMu.Unlock()
			return cols, nil
		}
	}
	sqliteSchemaCacheMu.Unlock()

	sqlitePragmaTableInfoCalls.Add(1)
	cols, qErr := sqliteTableColumns(db, tableName)
	if qErr != nil {
		return nil, qErr
	}
	colsCopy := make(map[string]bool, len(cols))
	for k, v := range cols {
		colsCopy[k] = v
	}

	sqliteSchemaCacheMu.Lock()
	if len(sqliteSchemaCache) >= maxSQLiteSchemaCacheEntries {
		for k := range sqliteSchemaCache {
			delete(sqliteSchemaCache, k)
			break
		}
	}
	byTable := sqliteSchemaCache[key]
	if byTable == nil {
		byTable = make(map[string]map[string]bool, 4)
		sqliteSchemaCache[key] = byTable
	}
	byTable[cleanTable] = colsCopy
	sqliteSchemaCacheMu.Unlock()

	return colsCopy, nil
}

func sqliteTableHasColumnCached(db *sql.DB, dbPath, tableName, colName string) bool {
	cols, err := sqliteTableColumnsCached(db, dbPath, tableName)
	if err != nil {
		return false
	}
	return cols[strings.ToLower(strings.TrimSpace(colName))]
}

// --- Codex SQLite ordinal cursor cache ---

type codexSQLiteCursorKey struct {
	dbPath string
	convID string
}

type codexSQLiteCursorEntry struct {
	key                  codexSQLiteCursorKey
	settledMsgs          boundedTranscriptMsgRing
	settledBeforeOrdinal int64
	lastMaxOrdinal       int64
	latestSettledSec     int64
}

var (
	codexSQLiteCursorMu sync.Mutex
	codexSQLiteCursors  []codexSQLiteCursorEntry
)

func lookupCodexSQLiteCursor(key codexSQLiteCursorKey) (codexSQLiteCursorEntry, bool) {
	codexSQLiteCursorMu.Lock()
	defer codexSQLiteCursorMu.Unlock()
	for i := len(codexSQLiteCursors) - 1; i >= 0; i-- {
		if codexSQLiteCursors[i].key == key {
			entry := codexSQLiteCursors[i]
			if i != len(codexSQLiteCursors)-1 {
				copy(codexSQLiteCursors[i:], codexSQLiteCursors[i+1:])
				codexSQLiteCursors[len(codexSQLiteCursors)-1] = entry
			}
			entry.settledMsgs = entry.settledMsgs.clone()
			return entry, true
		}
	}
	return codexSQLiteCursorEntry{}, false
}

func storeCodexSQLiteCursor(entry codexSQLiteCursorEntry) {
	entry.settledMsgs = entry.settledMsgs.clone()
	codexSQLiteCursorMu.Lock()
	defer codexSQLiteCursorMu.Unlock()
	for i := range codexSQLiteCursors {
		if codexSQLiteCursors[i].key == entry.key {
			copy(codexSQLiteCursors[i:], codexSQLiteCursors[i+1:])
			codexSQLiteCursors[len(codexSQLiteCursors)-1] = entry
			return
		}
	}
	if len(codexSQLiteCursors) >= maxCodexSQLiteCursorEntries {
		copy(codexSQLiteCursors, codexSQLiteCursors[1:])
		codexSQLiteCursors[len(codexSQLiteCursors)-1] = entry
		return
	}
	codexSQLiteCursors = append(codexSQLiteCursors, entry)
}
