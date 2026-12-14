package agentcli

import (
	"database/sql"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"syngnat.top/deskpeer/internal/protocol"
)

func encodeTestProtoStringField1(s string) []byte {
	var out []byte
	out = append(out, 0x0a) // field 1, wire type 2 (bytes/string)
	var lenBuf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(lenBuf[:], uint64(len(s)))
	out = append(out, lenBuf[:n]...)
	out = append(out, s...)
	return out
}

func makeFileURIForTest(p string) string {
	slashed := filepath.ToSlash(p)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	return "file://" + strings.ReplaceAll(slashed, " ", "%20")
}

func createSyntheticAgySummariesDB(t *testing.T, home string) string {
	t.Helper()
	dir := filepath.Join(home, ".gemini", "antigravity")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir agy dir: %v", err)
	}
	dbPath := filepath.Join(dir, "conversation_summaries.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open synthetic sqlite db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	const schema = `
CREATE TABLE conversation_summaries (
	conversation_id TEXT PRIMARY KEY,
	title TEXT,
	preview TEXT,
	last_modified_time DATETIME,
	workspace_uris TEXT,
	nesting_depth INTEGER DEFAULT 0,
	killed INTEGER DEFAULT 0,
	source TEXT DEFAULT '',
	raw_summary BLOB
);`
	if _, err := db.Exec(schema); err != nil {
		t.Fatalf("create table: %v", err)
	}
	return dbPath
}

func TestDiscoverNativeAgyCLIAndClientSessionsAndWorkspaces(t *testing.T) {
	home := t.TempDir()
	allowedRoot := filepath.Join(home, "workspaces")
	projA := filepath.Join(allowedRoot, "proj-alpha")
	projB := filepath.Join(allowedRoot, "proj-beta")
	outside := filepath.Join(home, "outside-repo")
	for _, d := range []string{projA, projB, outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	dbPath := createSyntheticAgySummariesDB(t, home)
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("reopen db: %v", err)
	}
	defer db.Close()

	insert := `INSERT INTO conversation_summaries
		(conversation_id, title, preview, last_modified_time, workspace_uris, nesting_depth, killed, source, raw_summary)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`

	uriA := `["` + makeFileURIForTest(projA) + `"]`
	uriB := `["` + makeFileURIForTest(projB) + `"]`
	uriOut := `["` + makeFileURIForTest(outside) + `"]`

	rows := [][]any{
		{"conv-cli-1", "", "Refactor transport framing", "2026-12-13 10:00:00+00:00", uriA, 0, 0, "CORTEX_TRAJECTORY_SOURCE_CLI", nil},
		{"conv-cli-proto", "", "", "2026-12-13 09:00:00+00:00", uriA, 0, 0, "CORTEX_TRAJECTORY_SOURCE_CLI", encodeTestProtoStringField1("Proto fallback CLI title")},
		{"conv-client-1", "Desktop IDE Session", "ignored preview", "2026-12-13 11:00:00+00:00", uriA, 0, 0, "", nil},
		{"conv-client-b", "Beta Workspace Session", "", "2026-12-13 08:00:00+00:00", uriB, 0, 0, "CORTEX_TRAJECTORY_SOURCE_IDE", nil},
		{"conv-subagent", "Subagent Helper", "", "2026-12-13 12:00:00+00:00", uriA, 1, 0, "", nil},
		{"conv-killed", "Deleted Session", "", "2026-12-13 12:05:00+00:00", uriA, 0, 1, "", nil},
		{"conv-outside", "Outside Session", "", "2026-12-13 12:10:00+00:00", uriOut, 0, 0, "CORTEX_TRAJECTORY_SOURCE_CLI", nil},
	}
	for _, r := range rows {
		if _, err := db.Exec(insert, r...); err != nil {
			t.Fatalf("insert row %v: %v", r[0], err)
		}
	}

	// Seed a Claude native session to verify agent filtering and balanced multi-agent catalog cap.
	claudeDir := filepath.Join(home, ".claude")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatalf("mkdir claude: %v", err)
	}
	claudeHist := `{"project":` + `"` + filepath.ToSlash(projA) + `"` + `,"sessionId":"claude-sess-1","display":"Claude history item","timestamp":1797160000}` + "\n"
	if err := os.WriteFile(filepath.Join(claudeDir, "history.jsonl"), []byte(claudeHist), 0o600); err != nil {
		t.Fatalf("write claude history: %v", err)
	}

	policy := Policy{AllowedRoots: []string{allowedRoot}}

	workspaces := DiscoverNativeWorkspacesForHome(home, policy)
	foundA := false
	foundOutside := false
	for _, ws := range workspaces {
		if strings.HasSuffix(filepath.ToSlash(ws.Path), "/proj-alpha") {
			foundA = true
			if !ws.Allowed {
				t.Fatalf("expected proj-alpha allowed=true, got %+v", ws)
			}
			hasAgy := false
			for _, id := range ws.AgentIDs {
				if id == KindAgy {
					hasAgy = true
				}
			}
			if !hasAgy {
				t.Fatalf("expected proj-alpha to include agy agent, got %+v", ws.AgentIDs)
			}
		}
		if strings.HasSuffix(filepath.ToSlash(ws.Path), "/outside-repo") {
			foundOutside = true
			if ws.Allowed {
				t.Fatalf("expected outside-repo allowed=false, got %+v", ws)
			}
		}
	}
	if !foundA || !foundOutside {
		t.Fatalf("expected both proj-alpha and outside-repo discovered, got %+v", workspaces)
	}

	// Filtered to agy: must return BOTH CLI and Client sessions, exclude subagent/killed/outside/claude.
	agyItems := ListHistoryWithNativeFilteredForHome("", home, policy, KindAgy, "", 50)
	if len(agyItems) != 4 {
		t.Fatalf("expected 4 allowed agy sessions (2 CLI + 2 Client), got %d: %+v", len(agyItems), agyItems)
	}
	byID := make(map[string]struct {
		origin string
		title  string
	})
	for _, it := range agyItems {
		if it.AgentID != KindAgy {
			t.Fatalf("expected only agy sessions when filtered by agy, got %+v", it)
		}
		if it.Source != HistorySourceNative {
			t.Fatalf("expected Source=native for agy DB row, got %+v", it)
		}
		byID[it.ConversationID] = struct {
			origin string
			title  string
		}{origin: it.Origin, title: it.Title}
	}
	if byID["conv-cli-1"].origin != HistoryOriginCLI || byID["conv-cli-1"].title != "Refactor transport framing" {
		t.Fatalf("unexpected conv-cli-1: %+v", byID["conv-cli-1"])
	}
	if byID["conv-cli-proto"].origin != HistoryOriginCLI || byID["conv-cli-proto"].title != "Proto fallback CLI title" {
		t.Fatalf("unexpected conv-cli-proto: %+v", byID["conv-cli-proto"])
	}
	if byID["conv-client-1"].origin != HistoryOriginClient || byID["conv-client-1"].title != "Desktop IDE Session" {
		t.Fatalf("unexpected conv-client-1: %+v", byID["conv-client-1"])
	}
	if byID["conv-client-b"].origin != HistoryOriginClient {
		t.Fatalf("unexpected conv-client-b: %+v", byID["conv-client-b"])
	}

	// Filtered to agy + projA: must exclude projB.
	projAItems := ListHistoryWithNativeFilteredForHome("", home, policy, KindAgy, projA, 50)
	if len(projAItems) != 3 {
		t.Fatalf("expected 3 agy sessions in projA, got %d: %+v", len(projAItems), projAItems)
	}

	// Unfiltered with small cap=2: balanced interleaving must include BOTH agy and claude!
	balanced := ListHistoryWithNativeFilteredForHome("", home, policy, "", "", 2)
	if len(balanced) != 2 {
		t.Fatalf("expected 2 balanced sessions, got %d: %+v", len(balanced), balanced)
	}
	agentsSeen := map[string]bool{}
	for _, it := range balanced {
		agentsSeen[it.AgentID] = true
	}
	if !agentsSeen[KindAgy] || !agentsSeen[KindClaude] {
		t.Fatalf("expected balanced cap to include both agy and claude, got %+v", balanced)
	}
}

func TestDecodeWorkspaceURI(t *testing.T) {
	if got, ok := decodeWorkspaceURI("file:///tmp/my%20workspace"); !ok || got != "/tmp/my workspace" {
		t.Fatalf("unexpected POSIX URI decode: %q (ok=%v)", got, ok)
	}
	if got, ok := decodeWorkspaceURI("file:///C:/Users/dev/my%20app"); !ok || (got != `C:/Users/dev/my app` && got != `C:\Users\dev\my app`) {
		t.Fatalf("unexpected Windows URI decode: %q (ok=%v)", got, ok)
	}
	if got, ok := decodeWorkspaceURI("relative/path"); ok {
		t.Fatalf("expected relative path to be rejected, got %q", got)
	}
}

func TestDiscoverSlashCommandsForHome(t *testing.T) {
	home := t.TempDir()
	wfDir := filepath.Join(home, ".gemini", "antigravity", "global_workflows")
	if err := os.MkdirAll(wfDir, 0o755); err != nil {
		t.Fatalf("mkdir workflows: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wfDir, "deploy-check.md"), []byte("---\ndescription: Verify release readiness\n---\nBody"), 0o600); err != nil {
		t.Fatalf("write workflow: %v", err)
	}

	agyCmds := DiscoverSlashCommandsForHome(home, KindAgy)
	seen := make(map[string]string, len(agyCmds))
	for _, c := range agyCmds {
		seen[c.Command] = c.Description
	}
	if _, ok := seen["/plan"]; !ok {
		t.Fatalf("expected built-in /plan in agy commands, got %+v", agyCmds)
	}
	if _, ok := seen["/compact"]; !ok {
		t.Fatalf("expected built-in /compact in agy commands, got %+v", agyCmds)
	}
	if seen["/deploy-check"] != "Verify release readiness" {
		t.Fatalf("expected discovered custom command /deploy-check, got %+v", seen)
	}
}

func TestDiscoverNativeAgyScansBothCLIDBAndClientDBWithAppDataDir(t *testing.T) {
	home := t.TempDir()
	allowedRoot := filepath.Join(home, "workspaces")
	proj := filepath.Join(allowedRoot, "deskpeer")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatalf("mkdir proj: %v", err)
	}

	cliDir := filepath.Join(home, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(cliDir, 0o755); err != nil {
		t.Fatalf("mkdir agy-cli dir: %v", err)
	}
	cliDBPath := filepath.Join(cliDir, "conversation_summaries.db")
	cliDB, err := sql.Open("sqlite", cliDBPath)
	if err != nil {
		t.Fatalf("open cli summaries db: %v", err)
	}
	defer cliDB.Close()

	const schema = `
CREATE TABLE conversation_summaries (
	conversation_id TEXT PRIMARY KEY,
	title TEXT,
	preview TEXT,
	last_modified_time DATETIME,
	workspace_uris TEXT,
	nesting_depth INTEGER DEFAULT 0,
	killed INTEGER DEFAULT 0,
	source TEXT DEFAULT '',
	app_data_dir TEXT DEFAULT '',
	raw_summary BLOB
);`
	if _, err := cliDB.Exec(schema); err != nil {
		t.Fatalf("create cli table: %v", err)
	}
	uri := `["` + makeFileURIForTest(proj) + `"]`
	insert := `INSERT INTO conversation_summaries
		(conversation_id, title, preview, last_modified_time, workspace_uris, nesting_depth, killed, source, app_data_dir, raw_summary)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	// Modern agy CLI writes empty source and app_data_dir='antigravity-cli',
	// while mirrored client summaries have empty source and app_data_dir='antigravity'.
	if _, err := cliDB.Exec(insert, "cli-native-1", "CLI Only Session", "", "2026-12-14 10:00:00+00:00", uri, 0, 0, "", "antigravity-cli", nil); err != nil {
		t.Fatalf("insert cli-native-1: %v", err)
	}
	if _, err := cliDB.Exec(insert, "client-mirrored-1", "Pull Code And Install Deskpeer", "", "2026-12-14 09:00:00+00:00", uri, 0, 0, "", "antigravity", nil); err != nil {
		t.Fatalf("insert client-mirrored-1: %v", err)
	}

	policy := Policy{AllowedRoots: []string{allowedRoot}}
	items := ListHistoryWithNativeFilteredForHome("", home, policy, KindAgy, proj, 50)
	if len(items) != 2 {
		t.Fatalf("expected 2 agy sessions from antigravity-cli DB, got %d: %+v", len(items), items)
	}
	origins := make(map[string]string, len(items))
	for _, it := range items {
		origins[it.ConversationID] = it.Origin
	}
	if origins["cli-native-1"] != HistoryOriginCLI {
		t.Fatalf("expected cli-native-1 origin=%q, got %q", HistoryOriginCLI, origins["cli-native-1"])
	}
	if origins["client-mirrored-1"] != HistoryOriginClient {
		t.Fatalf("expected client-mirrored-1 origin=%q, got %q", HistoryOriginClient, origins["client-mirrored-1"])
	}
}

func TestEnsureAgyConversationImportedClonesLiveWALClientDBWithoutOverwritingCLI(t *testing.T) {
	home := t.TempDir()
	convID := "b659fc32-debe-49d6-8224-c9370d6d9068"

	// Reject path traversal IDs.
	for _, bad := range []string{"../evil", "a/b", `a\b`, "-flag"} {
		if err := EnsureAgyConversationImported(home, bad); err == nil {
			t.Fatalf("expected invalid convID %q to be rejected", bad)
		}
	}

	clientConvDir := filepath.Join(home, ".gemini", "antigravity", "conversations")
	clientBrainLogDir := filepath.Join(home, ".gemini", "antigravity", "brain", convID, ".system_generated", "logs")
	clientAnnDir := filepath.Join(home, ".gemini", "antigravity", "annotations")
	for _, d := range []string{clientConvDir, clientBrainLogDir, clientAnnDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	// Create a live WAL-mode SQLite Client DB with uncheckpointed WAL rows while held open.
	srcDBPath := filepath.Join(clientConvDir, convID+".db")
	srcDB, err := sql.Open("sqlite", srcDBPath)
	if err != nil {
		t.Fatalf("open src db: %v", err)
	}
	defer srcDB.Close()
	if _, err := srcDB.Exec(`PRAGMA journal_mode=WAL; PRAGMA wal_autocheckpoint=0;`); err != nil {
		t.Fatalf("enable WAL: %v", err)
	}
	if _, err := srcDB.Exec(`CREATE TABLE steps (step_index INTEGER PRIMARY KEY, body TEXT);`); err != nil {
		t.Fatalf("create steps: %v", err)
	}
	if _, err := srcDB.Exec(`INSERT INTO steps (step_index, body) VALUES (0, 'client-turn-1'), (1, 'client-turn-2');`); err != nil {
		t.Fatalf("insert steps: %v", err)
	}

	transcriptPath := filepath.Join(clientBrainLogDir, "transcript.jsonl")
	wantTranscript := "{\"type\":\"USER_INPUT\",\"content\":\"<USER_REQUEST>\\nhello\\n</USER_REQUEST>\"}\n"
	if err := os.WriteFile(transcriptPath, []byte(wantTranscript), 0o600); err != nil {
		t.Fatalf("write transcript: %v", err)
	}
	annPath := filepath.Join(clientAnnDir, convID+".pbtxt")
	if err := os.WriteFile(annPath, []byte("last_user_view_time: 123\n"), 0o600); err != nil {
		t.Fatalf("write annotation: %v", err)
	}

	// Perform import while srcDB is STILL open with live WAL frames.
	if err := EnsureAgyConversationImported(home, convID); err != nil {
		t.Fatalf("EnsureAgyConversationImported failed: %v", err)
	}

	dstDBPath := filepath.Join(home, ".gemini", "antigravity-cli", "conversations", convID+".db")
	dstDB, err := sql.Open("sqlite", dstDBPath)
	if err != nil {
		t.Fatalf("open imported dst db: %v", err)
	}
	defer dstDB.Close()

	var count int
	if err := dstDB.QueryRow(`SELECT COUNT(*) FROM steps`).Scan(&count); err != nil {
		t.Fatalf("query imported steps: %v", err)
	}
	if count != 2 {
		t.Fatalf("expected 2 WAL-committed steps in imported CLI db, got %d", count)
	}

	// Verify brain transcript and annotation were copied.
	dstTranscriptPath := filepath.Join(home, ".gemini", "antigravity-cli", "brain", convID, ".system_generated", "logs", "transcript.jsonl")
	gotTranscript, err := os.ReadFile(dstTranscriptPath)
	if err != nil || string(gotTranscript) != wantTranscript {
		t.Fatalf("imported transcript mismatch: err=%v got=%q", err, string(gotTranscript))
	}
	dstAnnPath := filepath.Join(home, ".gemini", "antigravity-cli", "annotations", convID+".pbtxt")
	if _, err := os.Stat(dstAnnPath); err != nil {
		t.Fatalf("expected imported annotation at %s: %v", dstAnnPath, err)
	}

	// Add a newer CLI turn to dstDB, then re-run import: must NOT overwrite CLI DB!
	if _, err := dstDB.Exec(`INSERT INTO steps (step_index, body) VALUES (2, 'cli-new-turn')`); err != nil {
		t.Fatalf("insert cli turn: %v", err)
	}
	if err := EnsureAgyConversationImported(home, convID); err != nil {
		t.Fatalf("second EnsureAgyConversationImported failed: %v", err)
	}
	if err := dstDB.QueryRow(`SELECT COUNT(*) FROM steps`).Scan(&count); err != nil {
		t.Fatalf("requery imported steps: %v", err)
	}
	if count != 3 {
		t.Fatalf("expected existing CLI db to preserve 3 steps without overwrite, got %d", count)
	}

	// Source Client DB must remain completely intact and writable.
	if _, err := srcDB.Exec(`INSERT INTO steps (step_index, body) VALUES (3, 'client-still-writable')`); err != nil {
		t.Fatalf("source client db should remain intact and writable: %v", err)
	}
}

func TestResumedAgySessionPreservesOriginalTitleOverFollowUpPromptAndPreview(t *testing.T) {
	home := t.TempDir()
	allowedRoot := filepath.Join(home, "workspaces")
	proj := filepath.Join(allowedRoot, "GoNavi")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	convID := "conv-preserve-title-1"
	uri := `["` + makeFileURIForTest(proj) + `"]`

	// Client DB has original explicit title at earlier timestamp.
	clientDBPath := createSyntheticAgySummariesDB(t, home)
	clientDB, err := sql.Open("sqlite", clientDBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer clientDB.Close()
	if _, err := clientDB.Exec(`INSERT INTO conversation_summaries (conversation_id, title, preview, last_modified_time, workspace_uris, nesting_depth, killed, source) VALUES (?, ?, ?, ?, ?, 0, 0, '')`,
		convID, "GoNavi 代理与延迟测试异常", "", "2026-12-14 08:00:00+00:00", uri); err != nil {
		t.Fatal(err)
	}

	// CLI DB has newer timestamp after resumed follow-up prompt, with empty title and preview="CI 好了吗".
	cliDir := filepath.Join(home, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(cliDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cliDB, err := sql.Open("sqlite", filepath.Join(cliDir, "conversation_summaries.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer cliDB.Close()
	if _, err := cliDB.Exec(`CREATE TABLE conversation_summaries (conversation_id TEXT PRIMARY KEY, title TEXT, preview TEXT, last_modified_time DATETIME, workspace_uris TEXT, nesting_depth INTEGER DEFAULT 0, killed INTEGER DEFAULT 0, source TEXT DEFAULT '', app_data_dir TEXT DEFAULT '', raw_summary BLOB)`); err != nil {
		t.Fatal(err)
	}
	if _, err := cliDB.Exec(`INSERT INTO conversation_summaries (conversation_id, title, preview, last_modified_time, workspace_uris, nesting_depth, killed, source, app_data_dir) VALUES (?, ?, ?, ?, ?, 0, 0, '', 'antigravity-cli')`,
		convID, "", "CI 好了吗", "2026-12-14 10:00:00+00:00", uri); err != nil {
		t.Fatal(err)
	}

	// DeskPeer history file even contains an older corrupted follow-up prompt title.
	histPath := filepath.Join(home, "agent-cli-sessions.json")
	if _, err := RecordHistory(histPath, protocol.AgentHistoryItem{
		AgentID:        KindAgy,
		Cwd:            proj,
		ConversationID: convID,
		Title:          "CI 好了吗",
		UpdatedAt:      1797242600,
	}); err != nil {
		t.Fatal(err)
	}

	policy := Policy{AllowedRoots: []string{allowedRoot}}
	items := ListHistoryWithNativeFilteredForHome(histPath, home, policy, KindAgy, proj, 20)
	if len(items) != 1 {
		t.Fatalf("expected 1 merged session, got %+v", items)
	}
	if items[0].Title != "GoNavi 代理与延迟测试异常" {
		t.Fatalf("expected original explicit title preserved, got %q", items[0].Title)
	}
}
