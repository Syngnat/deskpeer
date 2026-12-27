package agentcli

import (
	"database/sql"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

func TestDiscoverNativeAgyFiltersHiddenWorkflowSubagentsAndRespectsAnnotationsArchive(t *testing.T) {
	home := t.TempDir()
	allowedRoot := filepath.Join(home, "workspaces")
	projActive := filepath.Join(allowedRoot, "deskpeer")
	projArchivedOnly := filepath.Join(allowedRoot, "archived-only")
	for _, d := range []string{
		projActive,
		projArchivedOnly,
		filepath.Join(home, ".gemini", "antigravity", "annotations"),
		filepath.Join(home, ".gemini", "antigravity-cli", "annotations"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	clientDBPath := filepath.Join(home, ".gemini", "antigravity", "conversation_summaries.db")
	clientDB, err := sql.Open("sqlite", clientDBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer clientDB.Close()

	const fullSchema = `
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
	agent_name TEXT DEFAULT '',
	parent_conversation_id TEXT DEFAULT '',
	non_top_level INTEGER DEFAULT 0,
	spawner_conversation_id TEXT DEFAULT '',
	raw_summary BLOB
);
CREATE TABLE conversation_parents (
	conversation_id TEXT PRIMARY KEY,
	parent_id TEXT NOT NULL
);`
	if _, err := clientDB.Exec(fullSchema); err != nil {
		t.Fatalf("create client schema: %v", err)
	}

	uriActive := `["` + makeFileURIForTest(projActive) + `"]`
	uriArchOnly := `["` + makeFileURIForTest(projArchivedOnly) + `"]`
	insert := `INSERT INTO conversation_summaries
		(conversation_id, title, preview, last_modified_time, workspace_uris, nesting_depth, killed, source, app_data_dir, agent_name, parent_conversation_id, non_top_level, spawner_conversation_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	rows := [][]any{
		// Real active top-level user conversation
		{"conv-real-active", "Git Pull Latest Code", "", "2026-12-27 07:34:00+00:00", uriActive, 0, 0, "", "antigravity", "", "", 0, ""},
		// Real user conversation whose title contains "archived:true" (must NOT be falsely archived)
		{"conv-title-trick", "", "preview", "2026-12-27 07:30:00+00:00", uriActive, 0, 0, "", "antigravity", "", "", 0, ""},
		// Real archived user conversations (including one in archived-only workspace)
		{"conv-archived-1", "Old Completed Task", "", "2026-12-26 15:33:00+00:00", uriActive, 0, 0, "", "antigravity", "", "", 0, ""},
		{"conv-archived-only-ws", "Archived Workspace Chat", "", "2026-12-25 10:00:00+00:00", uriArchOnly, 0, 0, "", "antigravity", "", "", 0, ""},
		// Re-unarchived conversation: CLI annotation still stale archived:true at ts=100, Desktop unarchived at ts=200
		{"conv-unarchived", "Resumed Active Chat", "", "2026-12-27 07:20:00+00:00", uriActive, 0, 0, "", "antigravity", "", "", 0, ""},
		// Hidden run_workflow / subagent / swarm rows with nesting_depth=0 & killed=0
		{"wf-research-1", "", "You are a senior adversarial code reviewer performing...", "2026-12-27 07:33:00+00:00", uriActive, 0, 0, "", "antigravity", "research", "", 0, ""},
		{"wf-self-1", "", "You are performing an adversarial, zero-bias code review...", "2026-12-27 07:32:00+00:00", uriActive, 0, 0, "", "antigravity", "self", "", 0, ""},
		{"wf-swarm-worker", "Verifier Worker", "", "2026-12-27 07:31:00+00:00", uriActive, 0, 0, "", "antigravity", "verifier", "", 0, ""},
		{"child-parent-col", "Hidden Child Col", "", "2026-12-27 07:29:00+00:00", uriActive, 0, 0, "", "antigravity", "", "conv-real-active", 0, ""},
		{"child-non-top", "Hidden NonTopLevel", "", "2026-12-27 07:28:00+00:00", uriActive, 0, 0, "", "antigravity", "", "", 1, ""},
		{"child-spawner", "Hidden Spawner", "", "2026-12-27 07:27:00+00:00", uriActive, 0, 0, "", "antigravity", "", "", 0, "conv-real-active"},
		{"child-parents-tbl", "Hidden Parents Table", "", "2026-12-27 07:26:00+00:00", uriActive, 0, 0, "", "antigravity", "", "", 0, ""},
	}
	for _, r := range rows {
		if _, err := clientDB.Exec(insert, r...); err != nil {
			t.Fatalf("insert client row %v: %v", r[0], err)
		}
	}
	if _, err := clientDB.Exec(`INSERT INTO conversation_parents (conversation_id, parent_id) VALUES ('child-parents-tbl', 'conv-real-active')`); err != nil {
		t.Fatalf("insert conversation_parents: %v", err)
	}

	// Mirror conv-archived-1 into antigravity-cli DB (without CLI annotation) and into DeskPeer history JSON
	// to verify archived:true from ~/.gemini/antigravity/annotations/ propagates across both stores.
	cliDBPath := filepath.Join(home, ".gemini", "antigravity-cli", "conversation_summaries.db")
	cliDB, err := sql.Open("sqlite", cliDBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer cliDB.Close()
	if _, err := cliDB.Exec(fullSchema); err != nil {
		t.Fatal(err)
	}
	if _, err := cliDB.Exec(insert, "conv-archived-1", "Old Completed Task", "", "2026-12-26 15:33:00+00:00", uriActive, 0, 0, "", "antigravity", "", "", 0, ""); err != nil {
		t.Fatal(err)
	}

	// Annotations:
	writeAnn := func(store, id, body string) {
		p := filepath.Join(home, ".gemini", store, "annotations", id+".pbtxt")
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatalf("write annotation %s: %v", p, err)
		}
	}
	writeAnn("antigravity", "conv-real-active", `title:"Git Pull Latest Code"  last_user_view_time:{seconds:1798356832  nanos:627000000}  marked_as_unread:false`)
	writeAnn("antigravity", "conv-title-trick", "# archived: true\ntitle: \"Fix archived:true bug \\344\\270\\255\\346\\226\\207\"\nplan_execute: { title: \"Inner Title\" archived: true }\n")
	writeAnn("antigravity", "conv-archived-1", `title:"Old Completed Task"  archived:true  archival_status_timestamp:{seconds:1798265579  nanos:575721900}  last_user_view_time:{seconds:1798018105}`)
	writeAnn("antigravity", "conv-archived-only-ws", "title:\"Archived Workspace Chat\"\narchived: true\narchival_status_timestamp {\n  seconds: 1798200000\n}\n")
	writeAnn("antigravity-cli", "conv-unarchived", `title:"Resumed Active Chat" archived:true archival_status_timestamp:{seconds:100}`)
	writeAnn("antigravity", "conv-unarchived", `title:"Resumed Active Chat" archival_status_timestamp:{seconds:200}`)

	histPath := filepath.Join(home, "agent-cli-sessions.json")
	if _, err := RecordHistory(histPath, protocol.AgentHistoryItem{
		AgentID:        KindAgy,
		Cwd:            projActive,
		ConversationID: "conv-archived-1",
		Title:          "Old Completed Task",
		UpdatedAt:      1798265600,
	}); err != nil {
		t.Fatal(err)
	}

	policy := Policy{Enabled: true, AllowedRoots: []string{allowedRoot}}
	store := NewHistoryStoreForHome(histPath, home)

	// 1. Active catalog list must contain ONLY the 3 active top-level user conversations.
	active := store.ListActiveWithNative(policy, KindAgy, 50)
	activeByID := make(map[string]protocol.AgentHistoryItem, len(active))
	for _, it := range active {
		activeByID[it.ConversationID] = it
	}
	if len(active) != 3 {
		t.Fatalf("expected exactly 3 active agy sessions, got %d: %+v", len(active), active)
	}
	for _, wantID := range []string{"conv-real-active", "conv-title-trick", "conv-unarchived"} {
		it, ok := activeByID[wantID]
		if !ok {
			t.Fatalf("missing expected active agy session %q in %+v", wantID, active)
		}
		if it.Archived {
			t.Fatalf("expected %q active (Archived=false), got %+v", wantID, it)
		}
	}
	if got := activeByID["conv-title-trick"].Title; got != "Fix archived:true bug 中文" {
		t.Fatalf("unexpected decoded pbtxt title: got %q", got)
	}

	// 2. DiscoverActiveNativeSessions must also omit archived and hidden rows.
	directActive := DiscoverActiveNativeSessions(home, policy, KindAgy, 50)
	if len(directActive) != 3 {
		t.Fatalf("expected 3 direct active agy sessions, got %d: %+v", len(directActive), directActive)
	}

	// 3. Full history (history_list) must contain 3 active + 2 archived = 5 total, ZERO workflow/child rows.
	all := store.ListWithNative(policy, KindAgy, 50)
	if len(all) != 5 {
		t.Fatalf("expected 5 total agy sessions (3 active + 2 archived), got %d: %+v", len(all), all)
	}
	allByID := make(map[string]protocol.AgentHistoryItem, len(all))
	for _, it := range all {
		allByID[it.ConversationID] = it
	}
	for _, archID := range []string{"conv-archived-1", "conv-archived-only-ws"} {
		it, ok := allByID[archID]
		if !ok || !it.Archived {
			t.Fatalf("expected %q to appear with Archived=true in full history, got %+v (ok=%v)", archID, it, ok)
		}
	}
	for _, hiddenID := range []string{"wf-research-1", "wf-self-1", "wf-swarm-worker", "child-parent-col", "child-non-top", "child-spawner", "child-parents-tbl"} {
		if _, leaked := allByID[hiddenID]; leaked {
			t.Fatalf("hidden workflow/child conversation %q leaked into history: %+v", hiddenID, allByID[hiddenID])
		}
	}

	// 4. Discovered workspaces must NOT include archived-only workspace and must count ONLY active non-workflow sessions (3).
	workspaces := DiscoverNativeWorkspacesForHome(home, policy)
	if len(workspaces) != 1 {
		t.Fatalf("expected 1 active discovered workspace, got %d: %+v", len(workspaces), workspaces)
	}
	if !strings.HasSuffix(filepath.ToSlash(workspaces[0].Path), "/deskpeer") {
		t.Fatalf("unexpected discovered workspace path: %+v", workspaces[0])
	}
	if workspaces[0].SessionCount != 3 {
		t.Fatalf("expected SessionCount=3 (active top-level only), got %d: %+v", workspaces[0].SessionCount, workspaces[0])
	}
}

func TestAgyAnnotationPBTXTScannerAndMergeHardening(t *testing.T) {
	// 1. Malformed scalar must NOT double-consume next field or leak quoted "archived:true".
	m1 := parseAntigravityAnnotationPBTXT([]byte(`archived: invalid title: "archived:true" last_user_view_time: { seconds: 42 }`))
	if m1.archived || m1.hasArchived {
		t.Fatalf("malformed archived token falsely marked archived: %+v", m1)
	}
	if m1.title != "archived:true" {
		t.Fatalf("expected title preserved after invalid bool, got %q", m1.title)
	}
	if !m1.lastViewTS.set || m1.lastViewTS.seconds != 42 {
		t.Fatalf("expected last_user_view_time parsed, got %+v", m1.lastViewTS)
	}

	// 2. Malformed/empty field inside timestamp block must NOT swallow closing '}' and drop subsequent archived:true.
	m2 := parseAntigravityAnnotationPBTXT([]byte(`last_user_view_time: { seconds: abc } archival_status_timestamp: { foo: } archived: true`))
	if !m2.archived || !m2.hasArchived {
		t.Fatalf("closing brace swallowed before archived:true: %+v", m2)
	}

	// 3. Escapes (1-digit hex, UTF-16 surrogate pair, octal overflow boundary, control/ANSI/bidi strip, adjacent strings, angle-bracket timestamps, empty repeat).
	raw := []byte(
		`title: "Hi\x9" 'there \uD83D\uDE00 \400 \x1b[31mRed\x1b[0m\x00\u202E' ` +
			`title: "" ` +
			`archived: false ` +
			`archival_status_timestamp: < seconds: 500 nanos: 250 > ` +
			`archival_status_timestamp: {}`,
	)
	m3 := parseAntigravityAnnotationPBTXT(raw)
	if !m3.hasArchived || m3.archived {
		t.Fatalf("expected explicit archived:false, got %+v", m3)
	}
	if m3.title != "Hi there 😀 0 Red" {
		t.Fatalf("unexpected sanitized title: got %q", m3.title)
	}
	if !m3.archivalTS.set || m3.archivalTS.seconds != 500 || m3.archivalTS.nanos != 250 {
		t.Fatalf("expected angle-bracket timestamp preserved against empty repeat, got %+v", m3.archivalTS)
	}

	// 4. Merge: same-second unarchive (higher nanos) beats stale CLI archive.
	mergedNanos := mergeAntigravityAnnotations(
		agyAnnotationMeta{found: true, archived: false, archivalTS: pbtxtTimestamp{set: true, seconds: 1000, nanos: 200}, title: "Active"},
		agyAnnotationMeta{found: true, hasArchived: true, archived: true, archivalTS: pbtxtTimestamp{set: true, seconds: 1000, nanos: 100}, title: "Old"},
	)
	if mergedNanos.archived {
		t.Fatalf("expected higher nanos unarchive to win, got %+v", mergedNanos)
	}

	// 5. Merge: Desktop unarchive without archival_status_timestamp (newer modTime) beats stale CLI snapshot.
	mergedMod := mergeAntigravityAnnotations(
		agyAnnotationMeta{found: true, archived: false, modTime: 2000, lastViewTS: pbtxtTimestamp{set: true, seconds: 100}, title: "Renamed Desktop"},
		agyAnnotationMeta{found: true, hasArchived: true, archived: true, modTime: 1000, lastViewTS: pbtxtTimestamp{set: true, seconds: 150}, title: "Stale CLI"},
	)
	if mergedMod.archived || mergedMod.title != "Renamed Desktop" {
		t.Fatalf("expected newer modTime Desktop unarchive/rename to win, got %+v", mergedMod)
	}
}

func TestDiscoverNativeAgyCRHardeningNullParentsCrossDBHiddenStarvationAndOversizedAnn(t *testing.T) {
	home := t.TempDir()
	allowedRoot := filepath.Join(home, "workspaces")
	proj := filepath.Join(allowedRoot, "deskpeer")
	for _, d := range []string{
		proj,
		filepath.Join(home, ".gemini", "antigravity", "annotations"),
		filepath.Join(home, ".gemini", "antigravity-cli", "annotations"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	uri := `["` + makeFileURIForTest(proj) + `"]`

	// Client DB: includes NULL row in conversation_parents, TEXT non_top_level='0'/'false'/'true',
	// cross-DB hidden row, annotation title rename over non-empty DB title, and 410 newer archived rows
	// above an older active row (anti-starvation).
	clientDB, err := sql.Open("sqlite", filepath.Join(home, ".gemini", "antigravity", "conversation_summaries.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer clientDB.Close()
	if _, err := clientDB.Exec(`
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
	agent_name TEXT DEFAULT '',
	parent_conversation_id TEXT DEFAULT '',
	non_top_level TEXT DEFAULT '0',
	spawner_conversation_id TEXT DEFAULT '',
	raw_summary BLOB
);
CREATE TABLE conversation_parents (
	conversation_id TEXT,
	parent_id TEXT
);
INSERT INTO conversation_parents (conversation_id, parent_id) VALUES (NULL, 'orphan'), ('child-in-parents', 'conv-old-active');
`); err != nil {
		t.Fatal(err)
	}

	tx, err := clientDB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	stmt, err := tx.Prepare(`INSERT INTO conversation_summaries
		(conversation_id, title, preview, last_modified_time, workspace_uris, nesting_depth, killed, source, app_data_dir, agent_name, non_top_level)
		VALUES (?, ?, '', ?, ?, 0, 0, '', 'antigravity', ?, ?)`)
	if err != nil {
		t.Fatal(err)
	}
	baseTS := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	// 410 newer archived rows (> maxAntigravitySummaryRows=400)
	for i := 0; i < maxAntigravitySummaryRows+10; i++ {
		id := fmt.Sprintf("arch-%04d", i)
		ts := baseTS.Add(-time.Duration(i) * time.Minute).Format(time.RFC3339)
		if _, err := stmt.Exec(id, "Archived "+id, ts, uri, "", "0"); err != nil {
			t.Fatal(err)
		}
		annPath := filepath.Join(home, ".gemini", "antigravity", "annotations", id+".pbtxt")
		if err := os.WriteFile(annPath, []byte(`archived:true archival_status_timestamp:{seconds:1798300000}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Older active rows with TEXT non_top_level='0' and 'false', plus renamed title in annotation
	oldActiveTS := baseTS.Add(-24 * time.Hour)
	if _, err := stmt.Exec("conv-old-active", "Original DB Title", oldActiveTS.Format(time.RFC3339), uri, "", "false"); err != nil {
		t.Fatal(err)
	}
	if _, err := stmt.Exec("conv-text-hidden", "Text Hidden", oldActiveTS.Add(time.Minute).Format(time.RFC3339), uri, "", "true"); err != nil {
		t.Fatal(err)
	}
	if _, err := stmt.Exec("child-in-parents", "Child In Parents", oldActiveTS.Add(2*time.Minute).Format(time.RFC3339), uri, "", "0"); err != nil {
		t.Fatal(err)
	}
	if _, err := stmt.Exec("cross-db-hidden", "Hidden Workflow", oldActiveTS.Add(3*time.Minute).Format(time.RFC3339), uri, "research", "0"); err != nil {
		t.Fatal(err)
	}
	// Oversized >64 KiB annotation file must be treated as incomplete (not overriding valid peer)
	if _, err := stmt.Exec("conv-oversized-ann", "Oversized Peer", baseTS.Add(time.Minute).Format(time.RFC3339), uri, "", "0"); err != nil {
		t.Fatal(err)
	}
	if err := stmt.Close(); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	// Annotation rename overriding non-empty DB title for conv-old-active
	if err := os.WriteFile(filepath.Join(home, ".gemini", "antigravity", "annotations", "conv-old-active.pbtxt"),
		[]byte(`title:"Renamed In Annotation" archived:false`), 0o600); err != nil {
		t.Fatal(err)
	}
	// Oversized client annotation (>64KiB, archived:true at tail) paired with valid archived CLI annotation
	oversized := strings.Repeat("# padding\n", 8000) + "archived:true\n"
	if err := os.WriteFile(filepath.Join(home, ".gemini", "antigravity", "annotations", "conv-oversized-ann.pbtxt"),
		[]byte(oversized), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".gemini", "antigravity-cli", "annotations", "conv-oversized-ann.pbtxt"),
		[]byte(`archived:true archival_status_timestamp:{seconds:1798300001}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// CLI DB mirrors cross-db-hidden WITHOUT agent_name column (older schema), verifying cross-DB hiddenIDs suppression!
	cliDB, err := sql.Open("sqlite", filepath.Join(home, ".gemini", "antigravity-cli", "conversation_summaries.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer cliDB.Close()
	if _, err := cliDB.Exec(`
CREATE TABLE conversation_summaries (
	conversation_id TEXT PRIMARY KEY,
	title TEXT,
	preview TEXT,
	last_modified_time DATETIME,
	workspace_uris TEXT,
	source TEXT DEFAULT '',
	raw_summary BLOB
);
INSERT INTO conversation_summaries (conversation_id, title, preview, last_modified_time, workspace_uris, source)
VALUES ('cross-db-hidden', 'Stale Mirrored Workflow', '', '2026-12-27T11:59:00Z', ?, '');
`, uri); err != nil {
		t.Fatal(err)
	}

	// DeskPeer-only agent-cli-sessions.json rows:
	// - one archived natively via .pbtxt (not in DB)
	// - one previously archived in JSON, now unarchived natively via .pbtxt (must stay Source=deskpeer!)
	histPath := filepath.Join(home, "agent-cli-sessions.json")
	if _, err := RecordHistory(histPath, protocol.AgentHistoryItem{
		AgentID:        KindAgy,
		Cwd:            proj,
		ConversationID: "deskpeer-only-archived",
		Title:          "DeskPeer Archived Later",
		UpdatedAt:      oldActiveTS.Unix(),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := RecordHistory(histPath, protocol.AgentHistoryItem{
		AgentID:        KindAgy,
		Cwd:            proj,
		ConversationID: "deskpeer-only-unarchived",
		Title:          "DeskPeer Unarchived Later",
		UpdatedAt:      oldActiveTS.Unix() + 10,
		Archived:       true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".gemini", "antigravity", "annotations", "deskpeer-only-archived.pbtxt"),
		[]byte(`archived:true archival_status_timestamp:{seconds:1798300100}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".gemini", "antigravity", "annotations", "deskpeer-only-unarchived.pbtxt"),
		[]byte(`title:"DeskPeer Unarchived Renamed" archived:false archival_status_timestamp:{seconds:1798300200}`), 0o600); err != nil {
		t.Fatal(err)
	}

	policy := Policy{Enabled: true, AllowedRoots: []string{allowedRoot}}
	store := NewHistoryStoreForHome(histPath, home)

	// Active list: must find conv-old-active (despite >400 newer archived rows & NULL in conversation_parents!)
	// and deskpeer-only-unarchived (with Source=deskpeer!), while excluding all archived/hidden/oversized-archived rows.
	active := store.ListActiveWithNative(policy, KindAgy, 50)
	activeByID := make(map[string]protocol.AgentHistoryItem, len(active))
	for _, it := range active {
		activeByID[it.ConversationID] = it
	}
	if len(active) != 2 {
		t.Fatalf("expected exactly 2 active sessions, got %d: %+v", len(active), active)
	}
	if got := activeByID["conv-old-active"]; got.Title != "Renamed In Annotation" || got.Archived {
		t.Fatalf("unexpected conv-old-active: %+v", got)
	}
	if got := activeByID["deskpeer-only-unarchived"]; got.Source != HistorySourceDeskPeer || got.Title != "DeskPeer Unarchived Renamed" || got.Archived {
		t.Fatalf("unexpected deskpeer-only-unarchived: %+v", got)
	}

	// Workspace LastUsedAt must reflect active row timestamp, NOT newer archived rows!
	workspaces := DiscoverNativeWorkspacesForHome(home, policy)
	if len(workspaces) != 1 || workspaces[0].SessionCount != 1 {
		t.Fatalf("expected 1 active workspace with SessionCount=1, got %+v", workspaces)
	}
	if workspaces[0].LastUsedAt != oldActiveTS.Unix() {
		t.Fatalf("expected workspace LastUsedAt=%d (active only), got %d (polluted by newer archived rows)", oldActiveTS.Unix(), workspaces[0].LastUsedAt)
	}

	// Full history: cross-db-hidden, conv-text-hidden, child-in-parents must NEVER appear;
	// conv-oversized-ann & deskpeer-only-archived must appear with Archived=true.
	all := store.ListWithNative(policy, KindAgy, 500)
	allByID := make(map[string]protocol.AgentHistoryItem, len(all))
	for _, it := range all {
		allByID[it.ConversationID] = it
	}
	for _, forbidden := range []string{"cross-db-hidden", "conv-text-hidden", "child-in-parents"} {
		if _, leaked := allByID[forbidden]; leaked {
			t.Fatalf("hidden conversation %q leaked into full history: %+v", forbidden, allByID[forbidden])
		}
	}
	if got, ok := allByID["conv-oversized-ann"]; !ok || !got.Archived {
		t.Fatalf("expected conv-oversized-ann to fall back to valid archived CLI annotation, got ok=%v %+v", ok, got)
	}
	if got, ok := allByID["deskpeer-only-archived"]; !ok || !got.Archived || got.Source != HistorySourceDeskPeer {
		t.Fatalf("expected deskpeer-only-archived marked Archived=true with Source=deskpeer, got ok=%v %+v", ok, got)
	}
}
