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
	maxAntigravitySummaryRows = 400
	maxAntigravitySummaryBlob = 4096
)

// scanAntigravityMetadata scans Antigravity (agy) local metadata under home:
// both CLI sessions (~/.gemini/antigravity-cli/conversation_summaries.db) and
// Antigravity Desktop/IDE Client sessions (~/.gemini/antigravity/conversation_summaries.db),
// plus legacy JSON workspace manifests when wantWorkspaces is true.
func scanAntigravityMetadata(home string, res *nativeDiscoveryResult, wantWorkspaces, wantSessions bool) {
	if wantWorkspaces {
		scanAntigravityGeminiWorkspaces(home, res)
	}
	for _, sub := range []string{"antigravity-cli", "antigravity"} {
		dbPath := filepath.Join(home, ".gemini", sub, "conversation_summaries.db")
		scanAntigravityConversationDB(home, dbPath, res, wantWorkspaces, wantSessions)
	}
}

func scanAntigravityConversationDB(home, dbPath string, res *nativeDiscoveryResult, wantWorkspaces, wantSessions bool) {
	info, err := os.Stat(dbPath)
	if err != nil || info.IsDir() {
		return
	}

	db, err := openReadOnlySQLite(dbPath)
	if err != nil {
		return
	}
	defer db.Close()

	appDataDirExpr := `''`
	if sqliteTableHasColumn(db, "conversation_summaries", "app_data_dir") {
		appDataDirExpr = `COALESCE(app_data_dir, '')`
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
		WHERE COALESCE(nesting_depth, 0) = 0
		  AND COALESCE(killed, 0) = 0
		ORDER BY last_modified_time DESC
		LIMIT ?
	`
	rows, err := db.Query(query, maxAntigravitySummaryRows)
	if err != nil {
		return
	}
	defer rows.Close()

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
		ts := parseSQLiteTimestamp(rawTime)
		origin := classifyAntigravityOrigin(home, convID, source, appDataDir)
		cleanTitle := sanitizeHistoryTitle(title)
		explicitTitle := cleanTitle != ""
		if cleanTitle == "" {
			cleanTitle = sanitizeHistoryTitle(preview)
		}
		if cleanTitle == "" && len(rawSummary) > 0 {
			if len(rawSummary) > maxAntigravitySummaryBlob {
				rawSummary = rawSummary[:maxAntigravitySummaryBlob]
			}
			cleanTitle = sanitizeHistoryTitle(extractProtobufField1String(rawSummary))
			explicitTitle = cleanTitle != ""
		}

		dirs := decodeAntigravityWorkspaceURIs(wsURIs)
		if len(dirs) == 0 {
			continue
		}
		if wantSessions && explicitTitle && !strings.EqualFold(cleanTitle, "(untitled)") {
			res.setExplicitTitle(KindAgy, convID, cleanTitle)
		}
		seenDirs := make(map[string]struct{}, len(dirs))
		for _, dir := range dirs {
			key := pathDedupKey(dir)
			if _, dup := seenDirs[key]; dup {
				continue
			}
			seenDirs[key] = struct{}{}
			if wantWorkspaces {
				res.addWorkspace(dir, KindAgy, convID, ts)
			}
			if wantSessions {
				res.sessions = append(res.sessions, protocol.AgentHistoryItem{
					AgentID:        KindAgy,
					Cwd:            dir,
					ConversationID: convID,
					Title:          cleanTitle,
					UpdatedAt:      ts,
					Source:         HistorySourceNative,
					Origin:         origin,
				})
			}
		}
	}
}

func sqliteTableHasColumn(db *sql.DB, tableName, colName string) bool {
	rows, err := db.Query("PRAGMA table_info(" + tableName + ")")
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(name), colName) {
			return true
		}
	}
	return false
}

func openReadOnlySQLite(dbPath string) (*sql.DB, error) {
	dsn := sqliteReadOnlyDSN(dbPath, false)
	db, err := sql.Open("sqlite", dsn)
	if err == nil {
		if pingErr := db.Ping(); pingErr == nil {
			db.SetMaxOpenConns(1)
			return db, nil
		}
		_ = db.Close()
	}
	// Fallback to immutable=1 when the database directory is read-only or WAL/SHM cannot be created.
	immDSN := sqliteReadOnlyDSN(dbPath, true)
	db, err = sql.Open("sqlite", immDSN)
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

func parseTimestampString(raw string) int64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05Z07:00",
		"2006-01-02 15:04:05.999999999-0700",
		"2006-01-02 15:04:05-0700",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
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
