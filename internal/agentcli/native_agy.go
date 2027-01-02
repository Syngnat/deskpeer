package agentcli

import (
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	_ "modernc.org/sqlite"

	"syngnat.top/deskpeer/internal/protocol"
)

const (
	maxAntigravitySummaryRows     = 400
	maxAntigravitySQLScanRows     = 4000
	maxAntigravitySummaryBlob     = 4096
	maxAntigravityAnnotationBytes = 64 * 1024
)

type agyScannedCandidate struct {
	convID        string
	dirs          []string
	cleanTitle    string
	explicitTitle bool
	annHasTitle   bool
	ts            int64
	origin        string
	archived      bool
}

// scanAntigravityMetadata scans Antigravity (agy) local metadata under home:
// both CLI sessions (~/.gemini/antigravity-cli/conversation_summaries.db) and
// Antigravity Desktop/IDE Client sessions (~/.gemini/antigravity/conversation_summaries.db),
// plus legacy JSON workspace manifests when wantWorkspaces is true.
func scanAntigravityMetadata(home string, res *nativeDiscoveryResult, wantWorkspaces, wantSessions, includeArchived bool) {
	if wantWorkspaces {
		scanAntigravityGeminiWorkspaces(home, res)
	}
	annCache := make(map[string]agyAnnotationMeta)
	hiddenIDs := make(map[string]struct{})
	var candidates []agyScannedCandidate
	for _, sub := range []string{"antigravity-cli", "antigravity"} {
		rows := scanAntigravityConversationDB(home, sub, includeArchived, annCache, hiddenIDs)
		candidates = append(candidates, rows...)
	}
	if len(candidates) == 0 {
		return
	}

	type explicitTitleChoice struct {
		title     string
		fromAnn   bool
		updatedAt int64
	}
	bestTitles := make(map[string]explicitTitleChoice)
	for _, c := range candidates {
		if _, hidden := hiddenIDs[c.convID]; hidden {
			continue
		}
		if !c.explicitTitle || c.cleanTitle == "" || strings.EqualFold(c.cleanTitle, "(untitled)") {
			continue
		}
		prev, exists := bestTitles[c.convID]
		if !exists || (c.annHasTitle && !prev.fromAnn) || (c.annHasTitle == prev.fromAnn && c.ts > prev.updatedAt) {
			bestTitles[c.convID] = explicitTitleChoice{
				title:     c.cleanTitle,
				fromAnn:   c.annHasTitle,
				updatedAt: c.ts,
			}
		}
	}

	for _, c := range candidates {
		if _, hidden := hiddenIDs[c.convID]; hidden {
			continue
		}
		if wantSessions {
			if best, ok := bestTitles[c.convID]; ok {
				res.setExplicitTitle(KindAgy, c.convID, best.title)
			}
		}
		seenDirs := make(map[string]struct{}, len(c.dirs))
		for _, dir := range c.dirs {
			key := pathDedupKey(dir)
			if _, dup := seenDirs[key]; dup {
				continue
			}
			seenDirs[key] = struct{}{}
			if wantWorkspaces && !c.archived {
				res.addWorkspace(dir, KindAgy, c.convID, c.ts)
			}
			if wantSessions {
				res.sessions = append(res.sessions, protocol.AgentHistoryItem{
					AgentID:        KindAgy,
					Cwd:            dir,
					ConversationID: c.convID,
					Title:          c.cleanTitle,
					UpdatedAt:      c.ts,
					Source:         HistorySourceNative,
					Origin:         c.origin,
					Archived:       c.archived,
				})
			}
		}
	}
}

func scanAntigravityConversationDB(home, storeSubDir string, includeArchived bool, annCache map[string]agyAnnotationMeta, hiddenIDs map[string]struct{}) []agyScannedCandidate {
	storeDir, ok := verifySafeDirChainUnderHome(home, ".gemini", storeSubDir)
	if !ok {
		return nil
	}
	dbPath := filepath.Join(storeDir, "conversation_summaries.db")
	if _, ok := lstatRegularNoReparse(dbPath); !ok {
		return nil
	}
	for _, sidecar := range []string{dbPath + "-wal", dbPath + "-shm"} {
		if pathExistsLstat(sidecar) {
			if _, ok := lstatRegularNoReparse(sidecar); !ok {
				return nil
			}
		}
	}

	db, err := openReadOnlySQLite(dbPath)
	if err != nil {
		return nil
	}
	defer db.Close()

	summaryCols, err := sqliteTableColumnsCached(db, dbPath, "conversation_summaries")
	if err != nil || len(summaryCols) == 0 {
		return nil
	}
	parentCols, err := sqliteTableColumnsCached(db, dbPath, "conversation_parents")
	if err != nil {
		return nil
	}

	appDataDirExpr := `''`
	if summaryCols["app_data_dir"] {
		appDataDirExpr = `COALESCE(app_data_dir, '')`
	}

	var whereParts []string
	if summaryCols["nesting_depth"] {
		whereParts = append(whereParts, `COALESCE(nesting_depth, 0) = 0`)
	}
	if summaryCols["killed"] {
		whereParts = append(whereParts, `COALESCE(killed, 0) = 0`)
	}
	// Workflow/subagent/swarm worker conversations (e.g. run_workflow "research"/"self",
	// browser subagents, swarm workers) can have nesting_depth=0 and empty parent_conversation_id,
	// yet are hidden from Antigravity's conversation sidebar via non-empty agent_name,
	// parent/spawner links, non_top_level, or conversation_parents rows.
	if summaryCols["agent_name"] {
		whereParts = append(whereParts, `TRIM(COALESCE(agent_name, '')) = ''`)
	}
	if summaryCols["parent_conversation_id"] {
		whereParts = append(whereParts, `TRIM(COALESCE(parent_conversation_id, '')) = ''`)
	}
	if summaryCols["non_top_level"] {
		whereParts = append(whereParts, `LOWER(TRIM(COALESCE(CAST(non_top_level AS TEXT), '0'))) IN ('0', 'false', '')`)
	}
	if summaryCols["spawner_conversation_id"] {
		whereParts = append(whereParts, `TRIM(COALESCE(spawner_conversation_id, '')) = ''`)
	}
	if parentCols["conversation_id"] {
		whereParts = append(whereParts, `NOT EXISTS (SELECT 1 FROM conversation_parents cp WHERE cp.conversation_id = conversation_summaries.conversation_id)`)
	}

	visibleCond := `1 = 1`
	if len(whereParts) > 0 {
		visibleCond = strings.Join(whereParts, "\n\t\t  AND ")

		// Collect hidden conversation IDs so mirrored rows in the peer DB cannot leak them.
		hiddenQuery := `
		SELECT conversation_id
		FROM conversation_summaries
		WHERE NOT (` + visibleCond + `)
		LIMIT ?
	`
		hRows, err := db.Query(hiddenQuery, maxAntigravitySQLScanRows)
		if err != nil {
			return nil
		}
		for hRows.Next() {
			var hid string
			if err := hRows.Scan(&hid); err != nil {
				continue
			}
			if hid = strings.TrimSpace(hid); hid != "" {
				hiddenIDs[hid] = struct{}{}
			}
		}
		if err := hRows.Err(); err != nil {
			_ = hRows.Close()
			return nil
		}
		_ = hRows.Close()
	}

	query := `
		SELECT
			conversation_id,
			COALESCE(title, ''),
			COALESCE(preview, ''),
			last_modified_time,
			COALESCE(workspace_uris, ''),
			COALESCE(source, ''),
			` + appDataDirExpr + `,
			raw_summary
		FROM conversation_summaries
		WHERE ` + visibleCond + `
		ORDER BY last_modified_time DESC
		LIMIT ?
	`
	rows, err := db.Query(query, maxAntigravitySQLScanRows)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var out []agyScannedCandidate
	activeCount := 0
	archivedCount := 0
	for rows.Next() {
		var convID, title, preview, wsURIs, source, appDataDir string
		var rawTime any
		var rawSummary []byte
		if err := rows.Scan(&convID, &title, &preview, &rawTime, &wsURIs, &source, &appDataDir, &rawSummary); err != nil {
			continue
		}
		convID = strings.TrimSpace(convID)
		if convID == "" {
			continue
		}
		dirs := decodeAntigravityWorkspaceURIs(wsURIs)
		if len(dirs) == 0 {
			continue
		}
		ann, cached := annCache[convID]
		if !cached {
			ann = readAntigravityAnnotation(home, convID)
			annCache[convID] = ann
		}
		archived := ann.archived
		if archived {
			if !includeArchived || archivedCount >= maxAntigravitySummaryRows {
				continue
			}
			archivedCount++
		} else {
			if activeCount >= maxAntigravitySummaryRows {
				if !includeArchived || archivedCount >= maxAntigravitySummaryRows {
					break
				}
				continue
			}
			activeCount++
		}

		ts := parseSQLiteTimestamp(rawTime)
		origin := classifyAntigravityOrigin(home, convID, source, appDataDir)
		cleanTitle := SanitizeConversationTitle(title, convID)
		annCleanTitle := SanitizeConversationTitle(ann.title, convID)
		annHasTitle := annCleanTitle != ""
		if annHasTitle {
			cleanTitle = annCleanTitle
		}
		explicitTitle := cleanTitle != ""
		if cleanTitle == "" {
			cleanTitle = SanitizeConversationTitle(preview, convID)
		}
		if cleanTitle == "" && len(rawSummary) > 0 {
			if len(rawSummary) > maxAntigravitySummaryBlob {
				rawSummary = rawSummary[:maxAntigravitySummaryBlob]
			}
			cleanTitle = SanitizeConversationTitle(extractProtobufField1String(rawSummary), convID)
			explicitTitle = cleanTitle != ""
		}

		out = append(out, agyScannedCandidate{
			convID:        convID,
			dirs:          dirs,
			cleanTitle:    cleanTitle,
			explicitTitle: explicitTitle,
			annHasTitle:   annHasTitle,
			ts:            ts,
			origin:        origin,
			archived:      archived,
		})
		if activeCount >= maxAntigravitySummaryRows && (!includeArchived || archivedCount >= maxAntigravitySummaryRows) {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return nil
	}
	return out
}

func sqliteTableColumns(db *sql.DB, tableName string) (map[string]bool, error) {
	rows, err := db.Query("PRAGMA table_info(" + tableName + ")")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols := make(map[string]bool)
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			continue
		}
		if clean := strings.ToLower(strings.TrimSpace(name)); clean != "" {
			cols[clean] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return cols, nil
}

func sqliteTableHasColumn(db *sql.DB, tableName, colName string) bool {
	cols, err := sqliteTableColumns(db, tableName)
	if err != nil {
		return false
	}
	return cols[strings.ToLower(strings.TrimSpace(colName))]
}

func isSQLiteBusyOrLockedErr(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "database is locked") ||
		strings.Contains(lower, "database table is locked") ||
		strings.Contains(lower, "sqlite_busy") ||
		strings.Contains(lower, "sqlite_locked")
}

func openReadOnlySQLite(dbPath string) (*sql.DB, error) {
	dsn := sqliteReadOnlyDSN(dbPath, false)
	db, openErr := sql.Open("sqlite", dsn)
	if openErr == nil {
		pingErr := db.Ping()
		if pingErr == nil {
			db.SetMaxOpenConns(1)
			return db, nil
		}
		_ = db.Close()
		// Never fall back to immutable=1 on SQLITE_BUSY / SQLITE_LOCKED: reading
		// an actively-written WAL database with immutable=1 ignores -wal/-shm and
		// risks corrupt mid-checkpoint page reads or missing live turns.
		if isSQLiteBusyOrLockedErr(pingErr) {
			return nil, pingErr
		}
	} else if isSQLiteBusyOrLockedErr(openErr) {
		return nil, openErr
	}
	// Fallback to immutable=1 only when the database directory is read-only and
	// no live WAL/SHM sidecars are present.
	for _, sidecar := range []string{dbPath + "-wal", dbPath + "-shm"} {
		if pathExistsLstat(sidecar) {
			if openErr != nil {
				return nil, openErr
			}
			return nil, os.ErrPermission
		}
	}
	immDSN := sqliteReadOnlyDSN(dbPath, true)
	db, err := sql.Open("sqlite", immDSN)
	if err != nil {
		return nil, err
	}
	if pingErr := db.Ping(); pingErr != nil {
		_ = db.Close()
		return nil, pingErr
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

func sqliteReadOnlyDSN(dbPath string, immutable bool) string {
	slashed := filepath.ToSlash(filepath.Clean(dbPath))
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	u := &url.URL{
		Scheme: "file",
		Path:   slashed,
	}
	q := url.Values{}
	q.Set("mode", "ro")
	q.Add("_pragma", "busy_timeout(2000)")
	q.Add("_pragma", "query_only(ON)")
	if immutable {
		q.Set("immutable", "1")
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func classifyAntigravityOrigin(home, convID, source, appDataDir string) string {
	upper := strings.ToUpper(strings.TrimSpace(source))
	if upper == "CORTEX_TRAJECTORY_SOURCE_CLI" || strings.Contains(upper, "_CLI") || upper == "CLI" {
		return HistoryOriginCLI
	}
	appDir := strings.ToLower(strings.TrimSpace(appDataDir))
	if appDir == "antigravity-cli" {
		return HistoryOriginCLI
	}
	if appDir == "antigravity" {
		return HistoryOriginClient
	}
	if agyCLIStoreHasConversation(home, convID) {
		return HistoryOriginCLI
	}
	return HistoryOriginClient
}

func agyCLIStoreHasConversation(home, convID string) bool {
	if strings.TrimSpace(home) == "" {
		return false
	}
	safeID, err := validateSafeConversationFilename(convID)
	if err != nil {
		return false
	}
	convDir := filepath.Join(home, ".gemini", "antigravity-cli", "conversations")
	for _, ext := range []string{".db", ".pb"} {
		if info, err := os.Stat(filepath.Join(convDir, safeID+ext)); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

func decodeAntigravityWorkspaceURIs(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	var uris []string
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &uris); err != nil {
			return nil
		}
	} else if strings.HasPrefix(trimmed, `"`) {
		var single string
		if err := json.Unmarshal([]byte(trimmed), &single); err == nil && single != "" {
			uris = []string{single}
		}
	} else {
		uris = []string{trimmed}
	}

	out := make([]string, 0, len(uris))
	for _, item := range uris {
		if p, ok := decodeWorkspaceURI(item); ok {
			out = append(out, p)
		}
	}
	return out
}

// decodeWorkspaceURI converts a file:// URI (POSIX or Windows) or raw absolute
// path into a clean local filesystem path.
func decodeWorkspaceURI(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.ContainsRune(s, 0) {
		return "", false
	}
	if strings.HasPrefix(strings.ToLower(s), "file://") {
		parsed, err := url.Parse(s)
		if err != nil {
			return "", false
		}
		pathPart := parsed.Path
		if parsed.Host != "" && !strings.EqualFold(parsed.Host, "localhost") {
			// UNC share file://server/share/dir -> //server/share/dir
			pathPart = "//" + parsed.Host + pathPart
		}
		if unescaped, err := url.PathUnescape(pathPart); err == nil {
			pathPart = unescaped
		}
		// Strip leading '/' before a Windows drive letter: /C:/Users/... -> C:/Users/...
		if len(pathPart) >= 3 && pathPart[0] == '/' && isASCIIAlpha(pathPart[1]) && pathPart[2] == ':' {
			pathPart = pathPart[1:]
		}
		if runtime.GOOS == "windows" && (isWindowsDrivePath(pathPart) || strings.HasPrefix(pathPart, "//")) {
			pathPart = filepath.FromSlash(pathPart)
		}
		s = pathPart
	}
	s = stripWindowsVerbatimPrefix(strings.TrimSpace(s))
	if s == "" || !isAbsPathAnyOS(s) {
		return "", false
	}
	if runtime.GOOS == "windows" && strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "//") {
		return path.Clean(s), true
	}
	return filepath.Clean(s), true
}

func isAbsPathAnyOS(p string) bool {
	if filepath.IsAbs(p) || isWindowsDrivePath(p) {
		return true
	}
	return strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\\`)
}

func isWindowsDrivePath(p string) bool {
	return len(p) >= 3 && isASCIIAlpha(p[0]) && p[1] == ':' && (p[2] == '/' || p[2] == '\\')
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func parseSQLiteTimestamp(raw any) int64 {
	switch v := raw.(type) {
	case nil:
		return 0
	case time.Time:
		if v.IsZero() {
			return 0
		}
		return v.Unix()
	case int64:
		return normalizeUnixSeconds(v)
	case float64:
		return normalizeUnixSeconds(int64(v))
	case []byte:
		return parseTimestampString(string(v))
	case string:
		return parseTimestampString(v)
	default:
		return 0
	}
}

func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

func parseTimezoneLessTimestamp(layout, s string) (time.Time, bool) {
	tUTC, errUTC := time.Parse(layout, s)
	tLocal, errLocal := time.ParseInLocation(layout, s, time.Local)
	if errUTC != nil && errLocal != nil {
		return time.Time{}, false
	}
	if errLocal != nil {
		return tUTC, true
	}
	if errUTC != nil {
		return tLocal, true
	}
	now := transcriptNowFunc()
	maxFuture := now.Add(5 * time.Minute)
	localPlausible := !tLocal.After(maxFuture)
	utcPlausible := !tUTC.After(maxFuture)
	if localPlausible && !utcPlausible {
		return tLocal, true
	}
	if utcPlausible && !localPlausible {
		return tUTC, true
	}
	if absDuration(now.Sub(tLocal)) <= absDuration(now.Sub(tUTC)) {
		return tLocal, true
	}
	return tUTC, true
}

func parseTimestampString(raw string) int64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	zonedLayouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05Z07:00",
		"2006-01-02 15:04:05.999999999-0700",
		"2006-01-02 15:04:05-0700",
	}
	for _, layout := range zonedLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Unix()
		}
	}
	tzLessLayouts := []string{
		"2006-01-02T15:04:05.999999999",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
	}
	for _, layout := range tzLessLayouts {
		if t, ok := parseTimezoneLessTimestamp(layout, s); ok {
			return t.Unix()
		}
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return normalizeUnixSeconds(n)
	}
	return 0
}

// extractProtobufField1String safely reads top-level protobuf field 1 (wire
// type 2 = length-delimited UTF-8 string) from Antigravity's raw_summary blob
// without external proto dependencies.
func extractProtobufField1String(blob []byte) string {
	i := 0
	for i < len(blob) {
		tag, n := decodeProtoVarint(blob[i:])
		if n <= 0 {
			return ""
		}
		i += n
		fieldNum := tag >> 3
		wireType := tag & 0x7
		switch wireType {
		case 0: // varint
			_, vn := decodeProtoVarint(blob[i:])
			if vn <= 0 {
				return ""
			}
			i += vn
		case 1: // 64-bit
			if i+8 > len(blob) {
				return ""
			}
			i += 8
		case 2: // length-delimited
			l, ln := decodeProtoVarint(blob[i:])
			if ln <= 0 || l > uint64(len(blob)-i-ln) {
				return ""
			}
			i += ln
			val := blob[i : i+int(l)]
			i += int(l)
			if fieldNum == 1 {
				if utf8.Valid(val) {
					return string(val)
				}
				return ""
			}
		case 5: // 32-bit
			if i+4 > len(blob) {
				return ""
			}
			i += 4
		default:
			return ""
		}
	}
	return ""
}

func decodeProtoVarint(b []byte) (uint64, int) {
	var val uint64
	for i := 0; i < len(b) && i < 10; i++ {
		val |= uint64(b[i]&0x7f) << (7 * i)
		if b[i]&0x80 == 0 {
			return val, i + 1
		}
	}
	return 0, 0
}
